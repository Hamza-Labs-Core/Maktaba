// Package auth implements Phase 9 (Epic 10) HTTP handlers for the
// login surface:
//
//	POST  /api/auth/login         — Story 10.2 (cookie) + Story 10.3 (JWT)
//	POST  /api/auth/refresh       — Story 10.4 (rotation + replay detect)
//	POST  /api/auth/logout        — Story 10.5 (web or native)
//	POST  /api/auth/logout-all    — Story 10.5 AC-3
//	GET   /api/security/audit     — Story 10.16 (admin-only)
//
// The handler picks the credential flow from the request:
//   - `X-Maktaba-Client` naming a native app (`native`, or
//     `player/1.3 (ios; phone)` and the like: any app but the web
//     bundle's web, desktop and mobile; Epic 44) or a JSON body that
//     includes no `accept: cookie` ⇒ JWT + opaque refresh response, no
//     cookies.
//   - Otherwise ⇒ web cookie response (`mkt_sess` + `mkt_csrf`).
//
// Login enforces a minimum 500 ms latency floor for the failure path
// (Story 10.2 AC-3) so an attacker can't time the user-not-found vs
// wrong-password branches.
package auth

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	mlog "github.com/Hamza-Labs-Core/Maktaba/shared/log/go"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/client"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/authz"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/cloudlink"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/jwt"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/keys"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/refresh"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/securityaudit"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/sessions"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/users"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/delegation"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
)

// Cookie names emitted by the web login flow.
const (
	CookieSession = "mkt_sess"
	CookieCSRF    = "mkt_csrf"
)

// Header that flips the login response into native mode.
const HeaderClient = client.Header

// FailDelay is the minimum wall-time on a failed login (Story 10.2
// AC-3). Both unknown-user and wrong-password branches sleep up to this
// to even out side-channels.
const FailDelay = 500 * time.Millisecond

// DefaultAccessTTL is the canonical access-token lifetime (15 min).
const DefaultAccessTTL = 15 * time.Minute

// Problem-type URIs surfaced by the auth handler. Aligned with the
// spec's `type:` strings so clients can branch on the URL fragment.
var (
	TypeInvalidCredentials = httperror.TypeInvalidCredentials
	TypeTokenExpired       = httperror.TypeTokenExpired
	TypeRefreshExpired     = httperror.Type("refresh-expired")
	TypeRefreshReplayed    = httperror.Type("refresh-replayed")
	TypeRefreshInvalid     = httperror.Type("refresh-invalid")
	TypeCSRFMismatch       = httperror.TypeCSRFMismatch
)

// LibraryACL is the read-side seam the token minter uses to snapshot
// the user's library grants into the JWT `lib[]` claim at issue time
// (Story 10.13 AC-5). *authz.ACLStore satisfies it; tests inject a
// fake so the mint path can be exercised without a database.
type LibraryACL interface {
	LibrariesFor(ctx context.Context, userID string) ([]string, error)
}

// Handler owns the auth surface. All dependencies are required except
// Audit (a nil writer disables audit emission, used in unit tests).
type Handler struct {
	Users         *users.Store
	Sessions      *sessions.Store
	RefreshTokens *refresh.Store
	Keys          *keys.Set
	Audit         *securityaudit.Writer
	AccessTTL     time.Duration

	// AgeCeiling gives the `ac` claim of an access token minted on refresh: the
	// age-tier limit the sign-in's device gave (Epic 57 story 57.04), nil for
	// none. An error refuses the refresh. Nil ⇒ no claim.
	AgeCeiling func(ctx context.Context, userID, family string) (*int, error)

	// DB backs the self-service surface (web-pages-batch2): the
	// open-registration settings read in Register. Nil ⇒ Register treats
	// registration as closed (safe default).
	DB *sql.DB

	// Credentials revokes every web session and refresh family of a user
	// when an admin resets their password. Nil ⇒ the Sessions and
	// RefreshTokens stores are used.
	Credentials CredentialRevoker

	// ACL snapshots the user's readable libraries into the access
	// token's `lib[]` claim at mint time. Streaming's claims guard
	// errors on an empty `lib` (streaming/internal/auth/claims.go), so
	// this must be populated for non-admin users to stream.
	ACL LibraryACL

	// FailedLogins drives the per-username brute-force counter
	// (Story 10.11). *users.Store satisfies it; a nil seam disables
	// the increment (unit tests that don't exercise lockout).
	FailedLogins FailedLogins

	// UserAdmin backs the admin user-management surface (Story 10.1
	// AC-3). *users.Store satisfies it.
	UserAdmin UserAdmin

	// Seats + SeatCount drive Epic 16 Story 16.2 seat enforcement on
	// POST /api/users — the first real premium-gate call site in the
	// codebase (the gap analysis flagged that no entitlement gate had
	// *any* caller). Both nil ⇒ the gate is inert (free build / no
	// entitlement source), so every existing call path is unaffected.
	// Wired together: Seats is a subscriptions.Store adapter, SeatCount
	// is the same *users.Store as UserAdmin.
	Seats     SeatLimiter
	SeatCount SeatCounter

	// SecureCookies controls whether the Set-Cookie response uses the
	// Secure attribute. Production should set this to true; tests and
	// localhost dev leave it false. Defaults to false; we can't infer
	// it from the request because the proxy strips HTTPS.
	SecureCookies bool

	// Cloud wires linked accounts (Epic 42 story 42.7). Nil ⇒ the cloud
	// routes answer 404 and no credential is a cloud one.
	Cloud *CloudLinking

	// HomeName is the home's name for people, in GET /api/auth/me so every
	// signed-in user's app can show it. Nil ⇒ no home_name in the answer.
	HomeName func(context.Context) string

	// Rights backs the rights routes and the session's rights (Epic 62 story 62.03,
	// user_rights). Nil ⇒ the routes answer 503 and a session holds no right but an
	// admin's.
	Rights RightsStore

	// RightsChanged sends EventUserRights on /ws/home after a right changed. Nil ⇒ nothing
	// is sent (the apps see the change at their next session read).
	RightsChanged func(ctx context.Context)

	// Now lets tests override wall time. Defaults to time.Now.UTC.
	Now func() time.Time
}

// Mount attaches the auth surface to r. Routes are anonymous (no
// auth middleware in front) so the login handler can issue
// credentials.
func (h *Handler) Mount(r chi.Router) {
	r.Post("/api/auth/login", h.Login)
	r.Post("/api/auth/refresh", h.Refresh)
	r.Post("/api/auth/logout", h.Logout)
	r.Post("/api/auth/logout-all", h.LogoutAll)
	// Epic 53 story 53.04: an admin's pass to the supervisor's recovery console
	r.Post("/api/auth/recovery-pass", h.RecoveryPass)
	// web-pages-batch2 — public self-service auth endpoints. These are
	// also added to DefaultPublicAllowlist so the global gate lets
	// anonymous callers through.
	r.Post("/api/auth/register", h.Register)
	// web-pages-batch2 — authenticated self-service (behind the gate).
	r.Get("/api/me", h.GetMe)
	r.Get("/api/me/sessions", h.MeSessions)
	r.Delete("/api/me/sessions/{id}", h.RevokeMeSession)
	r.Get("/api/me/app-sign-ins", h.MeAppSignIns)
	r.Delete("/api/me/app-sign-ins/{id}", h.RevokeMeAppSignIn)
	r.Patch("/api/me", h.UpdateMe)
	r.Post("/api/me/change-password", h.ChangePassword)
	// /api/auth/me is NOT in the public allowlist, so the global
	// RequireAuthExcept gate already 401s anonymous callers; Me
	// re-checks defensively so it stays correct if mounted standalone.
	r.Get("/api/auth/me", h.Me)
	r.Get("/api/security/audit", h.SecurityAudit)
	r.Delete("/api/users/{id}/sessions/{session_id}", h.AdminRevokeSession)
	r.Delete("/api/users/{id}/refresh-tokens/{family_id}", h.AdminRevokeRefreshFamily)
	// Admin user-management surface (Story 10.1 AC-3). The store layer
	// was complete but had no HTTP caller (HLB-391); these are
	// admin-gated in-handler and behind the global RequireAuthExcept
	// gate (not in the public allowlist).
	r.Post("/api/users", h.AdminCreateUser)
	r.Patch("/api/users/{id}", h.AdminUpdateUser)
	r.Delete("/api/users/{id}", h.AdminDeleteUser)
	r.Post("/api/users/{id}/unlock", h.AdminUnlockUser)
	// No mailer, so a forgotten password is reset by an admin.
	r.Post("/api/users/{id}/reset-password", h.AdminResetPassword)
	// Epic 62 story 62.03: the review right (rights.go), admins only
	r.Get("/api/users/{id}/rights", h.GetUserRights)
	r.Put("/api/users/{id}/rights/review", h.GrantReviewRight)
	r.Delete("/api/users/{id}/rights/review", h.RevokeReviewRight)
	// Linked accounts (Epic 42 story 42.7, cloud.go). /api/auth/cloud is
	// public (DefaultPublicAllowlist): the assertion is the credential.
	r.Post("/api/auth/cloud", h.CloudSignIn)
	r.Get("/api/me/cloud-link", h.GetCloudLink)
	r.Post("/api/me/cloud-link/start", h.StartCloudLink)
	r.Post("/api/me/cloud-link", h.CompleteCloudLink)
	r.Patch("/api/me/cloud-link", h.SetCloudLinkScope)
	r.Delete("/api/me/cloud-link", h.UnlinkCloud)
	r.Get("/api/users/{id}/cloud-link", h.AdminGetCloudLink)
	r.Delete("/api/users/{id}/cloud-link", h.AdminUnlinkCloud)
}

// loginRequest is the JSON body shape for POST /api/auth/login.
type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// nativeLoginResponse is the JSON shape sent back to native clients.
type nativeLoginResponse struct {
	AccessToken      string       `json:"access_token"`
	AccessExpiresIn  int          `json:"access_expires_in"`
	RefreshToken     string       `json:"refresh_token"`
	RefreshExpiresIn int          `json:"refresh_expires_in"`
	User             userResponse `json:"user"`
}

// webLoginResponse is the JSON shape sent back to cookie clients.
type webLoginResponse struct {
	User userResponse `json:"user"`
}

// userResponse is the public projection of a user row — never exposes
// the password hash or lockout state.
type userResponse struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	IsAdmin  bool   `json:"is_admin"`
	// MustChangePassword: an admin reset the password to a temporary one;
	// the web app shows only the change-password form until it is changed.
	MustChangePassword bool `json:"must_change_password"`
	// Rights: the session's rights beside is_admin (Epic 62 story 62.03), in the answer of
	// GET /api/auth/me only.
	Rights []string `json:"rights,omitempty"`
}

// Login is the single endpoint shared between web and native flows.
// The `X-Maktaba-Client: native` header (Story 10.3 AC-1) flips the
// response shape; otherwise the response sets cookies.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	started := h.now()

	var req loginRequest
	if err := common.ReadJSON(r, &req, 4*1024); err != nil {
		httperror.Write(w, r, err)
		return
	}
	if req.Username == "" || req.Password == "" {
		httperror.Write(w, r, h.invalidCreds())
		return
	}

	u, err := h.Users.GetByUsername(r.Context(), req.Username)
	if err != nil {
		if errors.Is(err, users.ErrNotFound) {
			h.logFailedLogin(r, req.Username, "")
			h.padFailDelay(started)
			httperror.Write(w, r, h.invalidCreds())
			return
		}
		httperror.Write(w, r, httperror.Internal(""))
		return
	}
	if u.IsLocked(h.now()) {
		h.logFailedLogin(r, req.Username, u.ID)
		h.audit(r.Context(), securityaudit.Entry{
			Event:       securityaudit.EventLockoutUsername,
			ActorUserID: u.ID,
			TargetID:    u.ID,
			Payload:     map[string]any{"username": req.Username, "ip": remoteIP(r)},
		})
		h.padFailDelay(started)
		// 423 (not the generic 401) so the client can surface
		// "locked, try later" — Story 10.11 AC-1. Timing parity is
		// preserved by padFailDelay above.
		h.writeLockedOut(w, r)
		return
	}
	if err := u.VerifyPassword(req.Password); err != nil {
		h.logFailedLogin(r, req.Username, u.ID)
		// Drive the per-username brute-force counter (HLB-398/388:
		// previously dead — the store method existed but nothing
		// called it, so lockout never engaged).
		h.recordFailedLogin(r.Context(), u.ID)
		h.padFailDelay(started)
		httperror.Write(w, r, h.invalidCreds())
		return
	}

	// Past auth — a successful credential check must zero the
	// brute-force counter and drop any (now irrelevant) lockout window.
	// Otherwise a user who once tripped the threshold stays pinned at
	// the cap and the next isolated typo lands at cap+1 >= threshold,
	// re-locking them for the full window with admin Unlock the only
	// recovery (HLB-398 correctness). Best-effort, like recordFailedLogin.
	h.resetFailedLogin(r.Context(), u.ID)

	// Past auth — emit login.success.
	h.audit(r.Context(), securityaudit.Entry{
		Event:       securityaudit.EventLoginSuccess,
		ActorUserID: u.ID,
		TargetID:    u.ID,
		Payload:     map[string]any{"ip": remoteIP(r), "ua": r.UserAgent()},
	})

	if isNativeClient(r) {
		if u.MustChangePassword {
			// An app cannot show the change-password form: the temporary
			// password only opens it in the web app.
			httperror.Write(w, r, passwordChangeRequired())
			return
		}
		h.respondNative(w, r, u)
		return
	}
	h.respondWeb(w, r, u)
}

// respondNative issues an access JWT + opaque refresh and returns the
// JSON shape from Story 10.3.
func (h *Handler) respondNative(w http.ResponseWriter, r *http.Request, u *users.User) {
	accessTTL := h.AccessTTL
	if accessTTL == 0 {
		accessTTL = DefaultAccessTTL
	}
	now := h.now()
	libs, err := h.librariesFor(r.Context(), u)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("resolve library acl").Wrap(err))
		return
	}
	// the refresh token first: the access token names its family (`fam`), the
	// sign-in a device's age signal is kept under (Epic 57 story 57.04)
	rt, err := h.RefreshTokens.Issue(r.Context(), refresh.IssueInput{
		UserID:     u.ID,
		ClientMeta: map[string]any{"ip": remoteIP(r), "ua": r.UserAgent()},
	})
	if err != nil {
		httperror.Write(w, r, httperror.Internal("issue refresh token").Wrap(err))
		return
	}
	claims := accessClaims(u, libs, now, accessTTL)
	claims.Fam = rt.FamilyID
	access, err := jwt.Sign(h.Keys, claims)
	if err != nil {
		_ = h.RefreshTokens.RevokeFamily(r.Context(), rt.FamilyID)
		httperror.Write(w, r, httperror.Internal("sign access token").Wrap(err))
		return
	}
	resp := nativeLoginResponse{
		AccessToken:      access,
		AccessExpiresIn:  int(accessTTL.Seconds()),
		RefreshToken:     rt.Plaintext,
		RefreshExpiresIn: int(time.Until(rt.ExpiresAt).Seconds()),
		User:             toUserResponse(u),
	}
	common.WriteJSON(w, r, http.StatusOK, resp)
}

// respondWeb issues a web_sessions row and sets the SPA cookies.
func (h *Handler) respondWeb(w http.ResponseWriter, r *http.Request, u *users.User) {
	sess, err := h.Sessions.Create(r.Context(), sessions.CreateInput{
		UserID:    u.ID,
		IP:        remoteIP(r),
		UserAgent: r.UserAgent(),
		// a sign-in through a full node (its signed proxy, Epic 35 story 35.9 AC5) is a
		// sign-in on the home tagged with the node; the cookie (no Domain) is the node's
		OriginNodeID: delegation.NodeFrom(r.Context()),
	})
	if err != nil {
		httperror.Write(w, r, httperror.Internal("create session").Wrap(err))
		return
	}
	h.setSessionCookies(w, sess)
	common.WriteJSON(w, r, http.StatusOK, webLoginResponse{User: toUserResponse(u)})
}

// setSessionCookies sets the SPA's session and CSRF cookies.
func (h *Handler) setSessionCookies(w http.ResponseWriter, sess *sessions.Session) {
	maxAge := int(time.Until(sess.ExpiresAt).Seconds())
	http.SetCookie(w, &http.Cookie{
		Name:     CookieSession,
		Value:    sess.ID,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.SecureCookies,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     CookieCSRF,
		Value:    sess.CSRFToken,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: false, // the SPA reads this
		Secure:   h.SecureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

// refreshRequest is the JSON body for POST /api/auth/refresh.
type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// Refresh implements Story 10.4 AC-1 (rotate) and AC-2 (replay detect).
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := common.ReadJSON(r, &req, 4*1024); err != nil {
		httperror.Write(w, r, err)
		return
	}
	if req.RefreshToken == "" {
		httperror.Write(w, r, h.refreshInvalid("missing refresh_token"))
		return
	}
	next, err := h.RefreshTokens.Rotate(r.Context(), req.RefreshToken,
		map[string]any{"ip": remoteIP(r), "ua": r.UserAgent()})
	if err != nil {
		switch {
		case errors.Is(err, refresh.ErrReplay):
			// The Rotate path already revoked the family; emit audit.
			fam := ""
			if next != nil {
				fam = next.FamilyID
			}
			h.audit(r.Context(), securityaudit.Entry{
				Event:    securityaudit.EventRefreshReplay,
				TargetID: fam,
				Payload:  map[string]any{"ip": remoteIP(r)},
			})
			httperror.Write(w, r, h.refreshReplayed())
			return
		case errors.Is(err, refresh.ErrExpired):
			httperror.Write(w, r, h.refreshExpired())
			return
		case errors.Is(err, refresh.ErrRevoked), errors.Is(err, refresh.ErrNotFound), errors.Is(err, refresh.ErrMalformed):
			httperror.Write(w, r, h.refreshInvalid("invalid refresh token"))
			return
		}
		httperror.Write(w, r, httperror.Internal("refresh"))
		return
	}

	u, err := h.Users.GetByID(r.Context(), next.UserID)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("load user").Wrap(err))
		return
	}
	if u.MustChangePassword {
		// An admin reset revokes every refresh family; a family that
		// still turns up (a reset racing a rotation) ends here too: an
		// app cannot change the password, the web app must.
		_ = h.RefreshTokens.RevokeFamily(r.Context(), next.FamilyID)
		httperror.Write(w, r, passwordChangeRequired())
		return
	}

	// a cloud sign-in's family keeps its scope, capped by the link now;
	// its link gone, the family ends
	scope, err := h.cloudScopeOfRefresh(r.Context(), next.FamilyID, u.ID)
	if errors.Is(err, errNoLink) {
		_ = h.RefreshTokens.RevokeFamily(r.Context(), next.FamilyID)
		httperror.Write(w, r, h.refreshInvalid("the cloud link was removed"))
		return
	}
	if err != nil {
		httperror.Write(w, r, httperror.Internal("load cloud link").Wrap(err))
		return
	}

	accessTTL := h.AccessTTL
	if accessTTL == 0 {
		accessTTL = DefaultAccessTTL
	}
	now := h.now()
	var claims jwt.Claims
	if scope != "" {
		accessTTL = h.cloudAccessTTL()
		claims, err = h.cloudAccessClaims(r.Context(), u, scope, now, accessTTL)
	} else {
		var libs []string
		libs, err = h.librariesFor(r.Context(), u)
		claims = accessClaims(u, libs, now, accessTTL)
	}
	if err != nil {
		httperror.Write(w, r, httperror.Internal("resolve library acl").Wrap(err))
		return
	}
	// a TV that came by a cloud code stays restricted: it never acts as an admin and mints no
	// credential of its own (Epic 58 story 58.03). One approved on maktaba.tv is also a cloud
	// sign-in (scope play, which caps it already): it stays restricted as well.
	noAdmin := false
	restricted, err := h.cloudCodeFamily(r.Context(), next.FamilyID)
	if err == nil && restricted {
		claims.Rst = true
		if scope == "" && u.IsAdmin {
			noAdmin, claims.IsAdmin = true, false
			claims.Lib, err = h.everyLibrary(r.Context())
		}
	}
	if err != nil {
		httperror.Write(w, r, httperror.Internal("resolve a cloud code's sign-in").Wrap(err))
		return
	}
	// the sign-in and its device's age limit ride in the token (`fam`, `ac`): a
	// limit that cannot be read mints no token (Epic 57 story 57.04)
	claims.Fam = next.FamilyID
	if h.AgeCeiling != nil {
		if claims.Ac, err = h.AgeCeiling(r.Context(), u.ID, next.FamilyID); err != nil {
			httperror.Write(w, r, httperror.Internal("load the device's age limit").Wrap(err))
			return
		}
	}
	access, err := jwt.Sign(h.Keys, claims)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("sign access token").Wrap(err))
		return
	}
	user := toUserResponse(u)
	if scope != "" {
		user = cloudUser(u, scope)
	}
	if noAdmin {
		user.IsAdmin = false
	}
	common.WriteJSON(w, r, http.StatusOK, nativeLoginResponse{
		AccessToken:      access,
		AccessExpiresIn:  int(accessTTL.Seconds()),
		RefreshToken:     next.Plaintext,
		RefreshExpiresIn: int(time.Until(next.ExpiresAt).Seconds()),
		User:             user,
	})
}

// logoutRequest is the optional body for POST /api/auth/logout — native
// clients send `refresh_token`; web clients send nothing (cookie carries
// the session id).
type logoutRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// Logout supports both surfaces (Story 10.5 AC-1, AC-2).
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	var req logoutRequest
	// Body is optional — ignore parse errors when empty.
	if r.ContentLength > 0 {
		_ = common.ReadJSON(r, &req, 4*1024)
	}

	if req.RefreshToken != "" {
		if err := h.RefreshTokens.RevokeByPlaintext(r.Context(), req.RefreshToken); err == nil {
			h.audit(r.Context(), securityaudit.Entry{
				Event:   securityaudit.EventRefreshRevoked,
				Payload: map[string]any{"reason": "logout"},
			})
		}
	}

	if c, err := r.Cookie(CookieSession); err == nil && c.Value != "" {
		if err := h.Sessions.Revoke(r.Context(), c.Value); err == nil {
			h.audit(r.Context(), securityaudit.Entry{
				Event:    securityaudit.EventLogout,
				TargetID: c.Value,
			})
		}
		clearCookie(w, CookieSession, h.SecureCookies)
		clearCookie(w, CookieCSRF, h.SecureCookies)
	}
	h.clearRecoveryCookie(w)

	common.WriteNoContent(w)
}

// LogoutAll implements Story 10.5 AC-3 — revokes every web session
// AND every refresh family for the authenticated user.
func (h *Handler) LogoutAll(w http.ResponseWriter, r *http.Request) {
	p := principal.FromContext(r.Context())
	// Also accept a session cookie-only request: look up the session if
	// no principal is on context (the route is not gated by RequireAuth
	// upstream so this handler enforces).
	userID := ""
	if p != nil {
		userID = p.UserID
	} else if c, err := r.Cookie(CookieSession); err == nil && c.Value != "" {
		if sess, err := h.Sessions.Lookup(r.Context(), c.Value); err == nil {
			userID = sess.UserID
		}
	}
	if userID == "" {
		httperror.Write(w, r, &httperror.Error{
			Type:   httperror.TypeUnauthorized,
			Title:  "unauthorized",
			Status: http.StatusUnauthorized,
			Detail: "authentication required",
		})
		return
	}
	_, _ = h.Sessions.RevokeAllForUser(r.Context(), userID)
	_, _ = h.RefreshTokens.RevokeAllForUser(r.Context(), userID)
	// and their recovery passes, which the supervisor checks without Postgres
	_ = RevokeRecoveryPasses(userID, h.now())
	h.clearRecoveryCookie(w)

	h.audit(r.Context(), securityaudit.Entry{
		Event:       securityaudit.EventLogoutAll,
		ActorUserID: userID,
		TargetID:    userID,
		Payload:     map[string]any{"ip": remoteIP(r)},
	})
	clearCookie(w, CookieSession, h.SecureCookies)
	clearCookie(w, CookieCSRF, h.SecureCookies)
	common.WriteNoContent(w)
}

// meResponse is the public projection of the request principal.
// libraries is `omitempty`-free so it serializes as [] not null,
// letting clients iterate without a nil guard.
//
// Clients read it in three shapes, all served: the principal fields
// (user_id, is_admin, libraries); the flat user the Android TV app
// decodes (id, username, is_admin); and {user: …}, the login response's
// shape, which the web app's session restore reads. Without `user` a
// page reload signed the web app out.
type meResponse struct {
	UserID    string       `json:"user_id"`
	IsAdmin   bool         `json:"is_admin"`
	Libraries []string     `json:"libraries"`
	ID        string       `json:"id"`
	Username  string       `json:"username"`
	User      userResponse `json:"user"`
	// HomeName is the home's name for people (an admin renames it in Settings).
	HomeName string `json:"home_name,omitempty"`
	// CloudScope: this sign-in came through Maktaba Cloud, with this link
	// scope (play: watch only); absent for a sign-in on the home.
	CloudScope string `json:"cloud_scope,omitempty"`
	// SignIn and AgeCeiling are the sign-in this request came through (Epic 57
	// stories 57.04 and 57.10): the family of its refresh token, and the age limit
	// its device gave (-1 nothing, 0, 9, 13, 16, 18). The web port's stream gate
	// passes them to the streaming service, so a channel it serves there is held to
	// the device's limit as well as the account's. Absent for a sign-in with none.
	SignIn     string `json:"sign_in,omitempty"`
	AgeCeiling *int   `json:"age_ceiling,omitempty"`
	// Rights are what this session may use beside is_admin (Epic 62 story 62.03): every
	// right for an admin, the user's own on a sign-in of their own, none through Maktaba
	// Cloud. Also in user.rights. The apps show the review entry for "review".
	Rights []string `json:"rights"`
}

// Me returns the authenticated principal's projection. The global
// RequireAuthExcept gate already rejects anonymous callers (the route
// is not allowlisted); the nil-principal check here is defence in
// depth so the handler is correct even if mounted without the gate.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	p := principal.FromContext(r.Context())
	if p == nil {
		httperror.Write(w, r, &httperror.Error{
			Type:   httperror.TypeUnauthorized,
			Title:  "unauthorized",
			Status: http.StatusUnauthorized,
			Detail: "authentication required",
		})
		return
	}
	libs := p.Libraries
	if libs == nil {
		libs = []string{}
	}
	// A principal with no user row (the admin-token bypass) has no
	// username; any other lookup failure is a server error.
	username := ""
	mustChange := false
	if h.Users != nil {
		u, err := h.Users.GetByID(r.Context(), p.UserID)
		switch {
		case err == nil:
			username = u.Username
			mustChange = u.MustChangePassword
		case !errors.Is(err, users.ErrNotFound):
			httperror.Write(w, r, httperror.Internal("load user"))
			return
		}
	}
	homeName := ""
	if h.HomeName != nil {
		homeName = h.HomeName(r.Context())
	}
	rights := h.sessionRights(r.Context(), p)
	common.WriteJSON(w, r, http.StatusOK, meResponse{
		Rights:     rights,
		HomeName:   homeName,
		CloudScope: p.CloudScope,
		SignIn:     p.RefreshFamily,
		AgeCeiling: p.AgeCeiling,
		UserID:     p.UserID,
		IsAdmin:    p.IsAdmin,
		Libraries:  libs,
		ID:         p.UserID,
		Username:   username,
		User: userResponse{
			ID: p.UserID, Username: username, IsAdmin: p.IsAdmin, MustChangePassword: mustChange,
			Rights: rights,
		},
	})
}

// SecurityAudit implements Story 10.16 AC-3. Admin-only; non-admins
// get 403 (the middleware stack normally enforces this; we re-check
// here so the handler can be mounted without depending on chi
// middleware ordering).
func (h *Handler) SecurityAudit(w http.ResponseWriter, r *http.Request) {
	p := principal.FromContext(r.Context())
	if p == nil {
		httperror.Write(w, r, &httperror.Error{
			Type:   httperror.TypeUnauthorized,
			Title:  "unauthorized",
			Status: http.StatusUnauthorized,
		})
		return
	}
	if !p.IsAdmin {
		httperror.Write(w, r, httperror.Forbidden("", "admin only"))
		return
	}
	limit, ee := common.QueryInt(r, "limit", 50)
	if ee != nil {
		httperror.Write(w, r, ee)
		return
	}
	var cursor time.Time
	if v := r.URL.Query().Get("cursor"); v != "" {
		if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
			cursor = t
		}
	}
	rows, err := h.Audit.ListRecent(r.Context(), cursor, limit)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("audit list").Wrap(err))
		return
	}
	type envelope struct {
		Items []securityaudit.ListEntry `json:"items"`
	}
	common.WriteJSON(w, r, http.StatusOK, envelope{Items: rows})
}

// AdminRevokeSession implements the admin endpoint described in
// Story 10.5 AC-4: DELETE /api/users/{id}/sessions/{session_id}.
func (h *Handler) AdminRevokeSession(w http.ResponseWriter, r *http.Request) {
	p := principal.FromContext(r.Context())
	if p == nil || !p.IsAdmin {
		writeAdminGate(w, r, p)
		return
	}
	userID := chi.URLParam(r, "id")
	sessID := chi.URLParam(r, "session_id")
	if userID == "" || sessID == "" {
		httperror.Write(w, r, httperror.BadRequest("missing id"))
		return
	}
	// Cheap sanity: the session must belong to the user. Without this
	// an admin could mistype the user_id and silently revoke a stranger's
	// session.
	sess, err := h.Sessions.Lookup(r.Context(), sessID)
	if err != nil {
		httperror.Write(w, r, httperror.NotFound("session"))
		return
	}
	if sess.UserID != userID {
		httperror.Write(w, r, httperror.NotFound("session for user"))
		return
	}
	if err := h.Sessions.Revoke(r.Context(), sessID); err != nil {
		httperror.Write(w, r, httperror.Internal("revoke").Wrap(err))
		return
	}
	h.audit(r.Context(), securityaudit.Entry{
		Event:       securityaudit.EventSessionRevoked,
		ActorUserID: p.UserID,
		TargetID:    userID,
		Payload:     map[string]any{"session_id": sessID},
	})
	common.WriteNoContent(w)
}

// AdminRevokeRefreshFamily implements DELETE
// /api/users/{id}/refresh-tokens/{family_id} (Story 10.5 AC-4).
func (h *Handler) AdminRevokeRefreshFamily(w http.ResponseWriter, r *http.Request) {
	p := principal.FromContext(r.Context())
	if p == nil || !p.IsAdmin {
		writeAdminGate(w, r, p)
		return
	}
	userID := chi.URLParam(r, "id")
	fam := chi.URLParam(r, "family_id")
	if userID == "" || fam == "" {
		httperror.Write(w, r, httperror.BadRequest("missing id"))
		return
	}
	// The family must be this user's (as AdminRevokeSession checks the
	// session's owner): another user's or an unknown family is 404.
	var one int
	if err := h.RefreshTokens.DB.QueryRowContext(r.Context(),
		`SELECT 1 FROM refresh_tokens WHERE family_id = $1 AND user_id = $2 LIMIT 1`, fam, userID).Scan(&one); err != nil {
		// no rows, or ids that are not uuids
		httperror.Write(w, r, httperror.NotFound("refresh token family "+fam))
		return
	}
	if err := h.RefreshTokens.RevokeFamily(r.Context(), fam); err != nil {
		httperror.Write(w, r, httperror.Internal("revoke").Wrap(err))
		return
	}
	h.audit(r.Context(), securityaudit.Entry{
		Event:       securityaudit.EventRefreshRevoked,
		ActorUserID: p.UserID,
		TargetID:    userID,
		Payload:     map[string]any{"family_id": fam, "reason": "admin"},
	})
	common.WriteNoContent(w)
}

// CookieAuth returns a middleware that, for any request carrying a
// valid `mkt_sess` cookie AND no upstream principal, loads the
// session, bumps last_seen_at, and attaches the cookie-source
// principal. CSRF guard is layered separately for mutating verbs
// (Story 10.10).
func (h *Handler) CookieAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if principal.FromContext(r.Context()) != nil {
			next.ServeHTTP(w, r)
			return
		}
		c, err := r.Cookie(CookieSession)
		if err != nil || c.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		sess, err := h.Sessions.Lookup(r.Context(), c.Value)
		if err != nil {
			// Clear an invalid cookie so the browser stops sending it.
			clearCookie(w, CookieSession, h.SecureCookies)
			clearCookie(w, CookieCSRF, h.SecureCookies)
			next.ServeHTTP(w, r)
			return
		}
		u, err := h.Users.GetByID(r.Context(), sess.UserID)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		_ = h.Sessions.TouchLastSeen(r.Context(), sess.ID, h.now())

		// After an admin reset to a temporary password the session may
		// only choose a new password (and see who it is, or sign out).
		// The auth gate (middleware.RequireAuthExcept) enforces it, the
		// same gate a full node runs over the home's introspection answer.
		p := &principal.Principal{
			UserID:             u.ID,
			IsAdmin:            u.IsAdmin,
			AccessAllLibraries: u.IsAdmin,
			Source:             principal.SourceCookie,
			MustChangePassword: u.MustChangePassword,
		}
		// a viewer's session reads the libraries they are granted now, as a
		// token's lib[] does at its mint (without it the web showed a viewer
		// no library at all); when they cannot be read the session counts for
		// nothing
		libs, err := h.librariesFor(r.Context(), u)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		p.Libraries = libs
		if h.Cloud != nil && h.Cloud.Store != nil {
			// a session a cloud sign-in made carries its link's scope; when
			// that cannot be read the session counts for nothing
			scope, err := h.Cloud.Store.ScopeOf(r.Context(), cloudlink.KindSession, sess.ID)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			if scope == principal.CloudScopePlay {
				if err := h.Cloud.Store.CapPlay(r.Context(), p); err != nil {
					next.ServeHTTP(w, r)
					return
				}
			} else {
				p.ApplyCloudScope(scope, nil)
			}
		}
		next.ServeHTTP(w, r.WithContext(principal.WithPrincipal(r.Context(), p)))
	})
}

// ---------- internal helpers ----------

// cloudCodeFamily reports whether a refresh family is a TV that came by a cloud code
// (discovery.ViaCloudCode on its first token): such a sign-in never acts as an admin.
func (h *Handler) cloudCodeFamily(ctx context.Context, familyID string) (bool, error) {
	via, err := h.RefreshTokens.FamilyVia(ctx, familyID)
	return via == viaCloudCode, err
}

// viaCloudCode is discovery.ViaCloudCode (this package cannot import the handler's).
const viaCloudCode = "cloud_code"

// everyLibrary names every library: what an admin's sign-in that may not act as an admin reads.
func (h *Handler) everyLibrary(ctx context.Context) ([]string, error) {
	all, ok := h.ACL.(interface {
		AllLibraries(ctx context.Context) ([]string, error)
	})
	if !ok {
		return nil, errors.New("auth: no library list")
	}
	return all.AllLibraries(ctx)
}

// librariesFor snapshots the libraries this user can read for the JWT
// `lib[]` claim. Admins read everything, so we skip the ACL lookup and
// return an empty slice (the verifier sets AccessAllLibraries from
// is_admin). A nil ACL (older callers / unit tests that don't exercise
// the mint path) yields an empty slice rather than a panic.
func (h *Handler) librariesFor(ctx context.Context, u *users.User) ([]string, error) {
	if u.IsAdmin || h.ACL == nil {
		return []string{}, nil
	}
	libs, err := h.ACL.LibrariesFor(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if libs == nil {
		libs = []string{}
	}
	return libs, nil
}

// accessClaims builds the access-token claim set. Kept as a pure
// function so the lib[] snapshot can be unit-tested without standing
// up the DB-backed Login/Refresh path.
func accessClaims(u *users.User, libs []string, now time.Time, ttl time.Duration) jwt.Claims {
	return jwt.Claims{
		Iss:     "maktaba",
		Aud:     "api",
		Sub:     u.ID,
		Iat:     now.Unix(),
		Exp:     now.Add(ttl).Unix(),
		Usr:     u.ID,
		Lib:     libs,
		IsAdmin: u.IsAdmin,
	}
}

func (h *Handler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now().UTC()
}

func (h *Handler) padFailDelay(started time.Time) {
	elapsed := h.now().Sub(started)
	if elapsed < FailDelay {
		time.Sleep(FailDelay - elapsed)
	}
}

func (h *Handler) audit(ctx context.Context, e securityaudit.Entry) {
	if h.Audit == nil {
		return
	}
	_ = h.Audit.Write(ctx, e)
}

func (h *Handler) logFailedLogin(r *http.Request, username, userID string) {
	if h.Audit == nil {
		return
	}
	_ = h.Audit.Write(r.Context(), securityaudit.Entry{
		Event:       securityaudit.EventLoginFailed,
		ActorUserID: userID,
		Payload: map[string]any{
			"username": username,
			"ip":       remoteIP(r),
			"ua":       r.UserAgent(),
		},
	})
}

func (h *Handler) invalidCreds() *httperror.Error {
	return &httperror.Error{
		Type:   TypeInvalidCredentials,
		Title:  "invalid credentials",
		Status: http.StatusUnauthorized,
		Detail: "username or password is incorrect",
	}
}

func (h *Handler) refreshInvalid(detail string) *httperror.Error {
	return &httperror.Error{
		Type:   TypeRefreshInvalid,
		Title:  "invalid refresh token",
		Status: http.StatusUnauthorized,
		Detail: detail,
	}
}

func (h *Handler) refreshExpired() *httperror.Error {
	return &httperror.Error{
		Type:   TypeRefreshExpired,
		Title:  "refresh token expired",
		Status: http.StatusUnauthorized,
	}
}

func (h *Handler) refreshReplayed() *httperror.Error {
	return &httperror.Error{
		Type:   TypeRefreshReplayed,
		Title:  "refresh token replayed",
		Status: http.StatusUnauthorized,
		Detail: "the refresh family has been revoked; please log in again",
	}
}

func writeAdminGate(w http.ResponseWriter, r *http.Request, p *principal.Principal) {
	if p == nil {
		httperror.Write(w, r, &httperror.Error{
			Type:   httperror.TypeUnauthorized,
			Title:  "unauthorized",
			Status: http.StatusUnauthorized,
		})
		return
	}
	httperror.Write(w, r, httperror.Forbidden("", "admin only"))
}

func toUserResponse(u *users.User) userResponse {
	return userResponse{
		ID:                 u.ID,
		Username:           u.Username,
		IsAdmin:            u.IsAdmin,
		MustChangePassword: u.MustChangePassword,
	}
}

// isNativeClient reports whether the request prefers the JWT response.
func isNativeClient(r *http.Request) bool {
	// a native app: `native` (an old build) or any app but the web bundle's
	if client.Parse(r.Header.Get(HeaderClient)).IsNative() {
		return true
	}
	// Fallback: presence of `Authorization` header is enough to assume
	// the client is doing bearer-flow.
	if r.Header.Get("Authorization") != "" {
		return true
	}
	return false
}

func remoteIP(r *http.Request) string {
	// The router resolves the client address (shared/go/clientip: X-Forwarded-For
	// from loopback or a trusted proxy only), so RemoteAddr already reflects the
	// client-side address. Strip the port.
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func clearCookie(w http.ResponseWriter, name string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: name == CookieSession,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// Deps bundles the wiring needed by the router so callers don't have
// to construct stores directly.
type Deps struct {
	DB            *sql.DB
	Keys          *keys.Set
	SecureCookies bool
	AccessTTL     time.Duration

	// Seats is the live entitlement seat-cap source (Epic 16 Story
	// 16.2). Nil ⇒ the user-create seat gate is inert. SeatCount is
	// derived from the same *users.Store as UserAdmin.
	Seats SeatLimiter
}

// NewHandler builds the canonical handler from Deps. Used by the
// router's MountP9 (api/internal/router/p9.go).
func NewHandler(d Deps) *Handler {
	us := users.New(d.DB)
	// Epic 53 story 53.04: what the recovery console did while the API was down goes
	// into audit_log now that it is up
	if path := os.Getenv(EnvRecoveryActions); path != "" && d.DB != nil {
		go func() {
			if _, err := ImportRecoveryActions(context.Background(), securityaudit.NewWriter(d.DB), path); err != nil {
				mlog.From(context.Background()).Warn("recovery_actions_import_failed", "err", err)
			}
		}()
	}
	return &Handler{
		Users:         us,
		Sessions:      sessions.New(d.DB),
		RefreshTokens: refresh.New(d.DB),
		Keys:          d.Keys,
		Audit:         securityaudit.NewWriter(d.DB),
		AccessTTL:     d.AccessTTL,
		SecureCookies: d.SecureCookies,
		ACL:           &authz.ACLStore{DB: d.DB},
		// web-pages-batch2 self-service: DB powers the open-registration
		// settings read.
		DB: d.DB,
		// Same store instance backs the brute-force counter so the
		// (previously dead) IncrementFailedAttempt is driven live.
		FailedLogins: us,
		// ...and the admin user-management surface (Story 10.1 AC-3).
		UserAdmin: us,
		// Epic 16 Story 16.2 seat enforcement: the cap comes from the
		// shared entitlement Store (d.Seats); the current count from
		// the same *users.Store. Both nil-safe — gate inert if d.Seats
		// is nil.
		Seats:     d.Seats,
		SeatCount: us,
		// Epic 62 story 62.03: the rights beside is_admin
		Rights: &authz.RightsStore{DB: d.DB},
	}
}

// envIntSec is a tiny helper to expose `MAKTABA_AUTH_ACCESS_TTL_SEC` as
// a duration. Exported so main.go can call it without re-implementing
// the env-int dance.
func EnvAccessTTL(getenv func(string) string) time.Duration {
	v := getenv("MAKTABA_AUTH_ACCESS_TTL_SEC")
	if v == "" {
		return DefaultAccessTTL
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return DefaultAccessTTL
	}
	return time.Duration(n) * time.Second
}
