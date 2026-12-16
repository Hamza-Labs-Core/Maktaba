// Package middleware wires authentication into the HTTP request
// pipeline.
//
// Two ordered checks run in front of every protected handler:
//
//  1. AdminToken: if `MAKTABA_ADMIN_TOKEN` is set and the request
//     carries it as a bearer or cookie, the principal is the sentinel
//     admin user (Story 10.9). The DB is not touched.
//
//  2. JWTBearer: if an `Authorization: Bearer <jwt>` header is
//     present, the JWT is verified offline against the trust set
//     (Story 10.3 / 10.6) and the principal is constructed from the
//     `usr`, `lib`, and `is_admin` claims.
//
// Each middleware ATTACHES a principal to the context if it succeeds
// and leaves the request alone if no credential is present. A
// downstream `RequireAuth` handler turns "no principal" into 401.
// This split lets anonymous endpoints (health, JWKS) sit on the same
// router without per-route wiring.
package middleware

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/jwt"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/keys"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/users"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/delegation"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	mw "github.com/Hamza-Labs-Core/Maktaba/api/internal/middleware"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/secret"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/updates/dltoken"
)

type tokenExpiredKey struct{}

// WithTokenExpired marks ctx as having carried an expired access JWT so the
// downstream auth gate can emit 401 token-expired when no other credential
// authenticates the request.
func WithTokenExpired(ctx context.Context) context.Context {
	return context.WithValue(ctx, tokenExpiredKey{}, true)
}

func isTokenExpired(ctx context.Context) bool {
	v, _ := ctx.Value(tokenExpiredKey{}).(bool)
	return v
}

func writeUnauthorized(w http.ResponseWriter, r *http.Request) {
	if isTokenExpired(r.Context()) {
		writeProblem(w, http.StatusUnauthorized, httperror.TypeTokenExpired, "access token expired")
		return
	}
	writeProblem(w, http.StatusUnauthorized, "unauthorized", "authentication required")
}

// MinAdminTokenLen is Story 10.9 EC-2: refuse `MAKTABA_ADMIN_TOKEN`
// values shorter than 32 chars.
const MinAdminTokenLen = 32

// AdminCookieName is the cookie name the SPA stores the admin token
// in once the user has pasted it via the bootstrap dialog
// (Story 10.9 AC-3).
const AdminCookieName = "mkt_admin_token"

// AdminToken returns a middleware that enables the single-user
// admin-token bypass path (Story 10.9).
//
// `tok` is the configured admin token; pass an empty Value to disable
// the bypass entirely. The middleware uses constant-time comparison
// (AC-2) so a per-byte timing attack can't probe a candidate.
func AdminToken(tok secret.Value) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !tok.Present() {
				next.ServeHTTP(w, r)
				return
			}
			candidate := readBearer(r)
			if candidate == "" {
				if c, err := r.Cookie(AdminCookieName); err == nil {
					candidate = c.Value
				}
			}
			if candidate == "" {
				next.ServeHTTP(w, r)
				return
			}
			want := tok.Reveal()
			// constant-time across both length and content: pad both
			// to the same length first via subtle.ConstantTimeCompare.
			if subtle.ConstantTimeCompare([]byte(candidate), []byte(want)) != 1 {
				next.ServeHTTP(w, r)
				return
			}
			p := &principal.Principal{
				UserID:             users.SentinelAdminID,
				IsAdmin:            true,
				AccessAllLibraries: true,
				Source:             principal.SourceAdminToken,
			}
			next.ServeHTTP(w, r.WithContext(principal.WithPrincipal(r.Context(), p)))
		})
	}
}

// JWTBearer returns a middleware that, for any `Authorization: Bearer
// <jwt>` request, verifies the JWT against `set` and attaches the
// resulting principal to the context.
//
// `expectedAud` is the audience the API expects on its own tokens
// (typically "api"). A token with the wrong audience is rejected
// silently — the request continues anonymously and a downstream
// RequireAuth turns it into 401. This split avoids leaking which step
// of validation failed.
func JWTBearer(set *keys.Set, expectedAud string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// If a previous middleware (admin-token) already set a
			// principal, leave it alone. Both paths logically agree on
			// who the caller is; we just don't waste cycles re-verifying.
			if principal.FromContext(r.Context()) != nil {
				next.ServeHTTP(w, r)
				return
			}
			tok := readBearer(r)
			if tok == "" {
				next.ServeHTTP(w, r)
				return
			}
			c, err := jwt.Verify(set, tok, expectedAud)
			if err != nil {
				if errors.Is(err, jwt.ErrExpired) {
					r = r.WithContext(WithTokenExpired(r.Context()))
				}
				next.ServeHTTP(w, r)
				return
			}
			p := &principal.Principal{
				UserID:             c.Usr,
				IsAdmin:            c.IsAdmin,
				Libraries:          c.Lib,
				AccessAllLibraries: c.IsAdmin,
				Source:             principal.SourceJWT,
				RefreshFamily:      c.Fam,
				AgeCeiling:         c.Ac,
			}
			p.ApplyRestricted(c.Rst) // a cloud code's TV: no admin, no credential of its own
			// a cloud sign-in's token: its link scope caps it (a play
			// token is no admin, whatever is_admin says)
			p.ApplyCloudScope(c.Scp, nil) // a play token lists its libraries itself
			next.ServeHTTP(w, r.WithContext(principal.WithPrincipal(r.Context(), p)))
		})
	}
}

// RequireAuth is the gate for protected routes: 401 unless an upstream
// middleware put a principal on the context.
func RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if principal.FromContext(r.Context()) == nil {
			writeUnauthorized(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// DefaultPublicAllowlist is the exact set of paths that stay reachable
// without authentication. Everything else served by the public mux is
// gated by RequireAuthExcept.
//
// Justification per route:
//
//   - /healthz, /api/system/health, /api/system/version — liveness /
//     readiness / build probes the orchestrator polls with no creds.
//   - /api/.well-known/jwks.json — JWKS publication; clients and the
//     streaming service fetch it to *verify* tokens, so gating it would
//     be circular.
//   - /.well-known/security.txt — RFC 9116 mandates unauthenticated
//     reachability.
//   - /api/auth/login — issues the first credential; the caller has
//     none yet by definition.
//   - /api/auth/refresh — rotates a refresh token; the caller's access
//     token may already be expired, so it cannot be required here.
//   - /api/cluster/join and /api/cluster/join/{node_id} (Epic 31) — a
//     machine on the LAN asks to join and polls for the answer before it
//     holds any credential. The handler answers joins only while the
//     admin has switched them on, rate-limits per IP, and the poll needs
//     the machine's own public key.
//   - /api/cluster/agent (Epic 31 phase 2) — the cluster channel of every
//     process: it proves possession of its pairing key (or the home agent
//     key) inside the WebSocket handshake, and attempts are rate-limited
//     per IP.
//   - /api/cluster/link and /api/cluster/link/stream (Epic 35 story 35.16) — a
//     machine's mutual-TLS link: the handler requires the machine's current
//     certificate from the home's cluster CA (and a single-use ticket for a
//     stream); /api/cluster/ca.crt is the CA's public certificate, and
//     /api/cluster/ca.json (story 35.17) its fingerprint and the home's code.
//   - /api/cluster/link/pull (35.16) — the home's front door on loopback; the
//     handler refuses any request without this machine's local token.
//   - /api/cluster/link/local/* (35.16) — a full node's own processes on
//     loopback (its machine agent, its pipeline, its updater); the handlers
//     refuse any other caller.
//   - /api/tv/remote/webhook (Epic 32.7) — Cloudflare Notifications cannot
//     sign in; the handler checks the cf-webhook-auth secret and only
//     asks the remote controller for a reconcile.
//
// Deliberately NOT public: /api/telemetry/* (Epic 16.5's usage data: only a
// signed-in app's batch is forwarded, though the user is never kept), /api/system/sbom (internal artifact;
// only security.txt is mandated public), /api/auth/logout[-all]
// (operate on an authenticated identity), and every /api/stream/*
// route (each already enforces a principal in-handler). The api
// service serves no signed-URL playback endpoint — those live in the
// separate streaming service with its own auth.
func DefaultPublicAllowlist() map[string]struct{} {
	return map[string]struct{}{
		"/healthz":                   {},
		"/api/system/health":         {},
		"/api/system/version":        {},
		"/api/.well-known/jwks.json": {},
		"/.well-known/security.txt":  {},
		"/api/auth/login":            {},
		"/api/auth/refresh":          {},
		// Epic 42 story 42.7 — a sign-in with a Maktaba Cloud assertion: the
		// assertion (signed by the cloud's pinned key, one use) is the
		// credential.
		"/api/auth/cloud": {},
		// web-pages-batch2 — self-service entry points the caller reaches
		// before holding any credential.
		"/api/auth/register": {},
		// Epic 14 — a TV asks for a sign-in code and polls for its approval before it
		// holds any credential; the poll needs the TV's own device code, and both are
		// rate-limited per IP (handlers/discovery/device.go).
		"/api/pairing/device":       {},
		"/api/pairing/device/token": {},
		// Epic 58 story 58.03 — a TV's cloud code approved on maktaba.tv: the cloud's assertion
		// (signed by its pinned key, for this home and that code, one use) is the credential.
		"/api/pairing/cloud-assertion": {},
		// Epic 42 story 42.2 — the home's identity for the apps' home picker: its id,
		// name, version and its own addresses, never a user or a library; rate-limited
		// per IP (handlers/discovery/home.go).
		"/api/discovery/home": {},
		// Epic 31 — a machine's join request and its poll.
		"/api/cluster/join":   {},
		"/api/cluster/join/*": {},
		// Epic 31 phase 2 — every process's channel to the home; it
		// authenticates in the protocol (pairing key or home agent key).
		"/api/cluster/agent": {},
		// Epic 35 story 35.16 — the cluster link: mutual TLS + tickets, the CA's
		// public certificate, the front door's loopback pulls (local token), a
		// node's loopback routes for its own processes.
		"/api/cluster/link":        {},
		"/api/cluster/link/stream": {},
		"/api/cluster/ca.crt":      {},
		// story 35.17: the CA's fingerprint and the home's code, which an app's person
		// compares before the app pins the CA
		"/api/cluster/ca.json":      {},
		"/api/cluster/link/pull":    {},
		"/api/cluster/link/local/*": {},
		// Epic 57 story 57.10 — the streaming service's parental question about a
		// live channel; the handler takes this machine's local token only.
		"/api/tv/parental/verdict": {},
		// Epic 32 story 32.7 — Cloudflare Notifications for the live inputs;
		// the handler refuses any request without the webhook secret header.
		"/api/tv/remote/webhook": {},
		// Epic 35 story 35.11 — every machine's identity (never a library or
		// user name): the apps and a typed address recognise the cluster.
		"/api/cluster/self": {},
		// Epic 37 — a switch's notice of the new home for a machine that was off; it is
		// sealed to that machine (only it opens it).
		"/api/cluster/moved/*": {},
		// Epic 37 — an old home's report of what it wrote after an emergency took the
		// home from it: sealed by its key to the cluster's (the handler refuses any other).
		"/api/cluster/kept-aside/report": {},
		// Epic 37 — a standby home's claim on an emergency's term: sealed from its key to
		// the machine it asks (that machine's supervisor refuses any other).
		"/api/cluster/term-claim": {},
		// Epic 35 story 35.9 — a node's calls to the home: the handlers refuse any
		// request without a verified node signature.
		"/api/cluster/delegate/introspect": {},
		"/api/cluster/delegate/signout":    {},
		// the cluster sign-in's routes, removed (clusterauth.RemovedRoutes): every
		// machine answers them 404, to anyone, not 401
		"/api/cluster/sso/authorize": {},
		"/api/cluster/sso/start":     {},
		"/api/cluster/sso/callback":  {},
		"/api/cluster/sso/exchange":  {},
		// Epic 35 story 35.5 — this machine's supervisor records a restore the command
		// line asked for: the handler refuses any request without its per-boot local token.
		"/internal/updates/restored": {},
		// Epic 54 story 54.04 — a plugin job's token, minted for this machine's own
		// pipeline: the handler refuses any request without the per-boot local token
		// (403 to a signed-in user, 401 to no one).
		"/internal/plugins/invocations":   {},
		"/internal/plugins/invocations/*": {},
		// Epic 54 story 54.09 — the pipeline's circuit breaker asks the API to hold a
		// plugin: the same per-boot local token only
		"/internal/plugins/breaker": {},
		// Epic 54 story 54.42 — a joined machine's dispatcher reports a job's outcome, sent
		// on to the home's breaker: the same per-boot local token only
		"/internal/plugins/outcome": {},
	}
}

// RequireAuthExcept is the global gate for the public mux: it behaves
// like RequireAuth (401 unless an upstream middleware attached a
// principal) for every request whose exact path is NOT in `public`.
// Allowlisted paths pass straight through anonymously.
//
// Exact-match only (not prefix): `/api/auth/login` being public must
// not make `/api/auth/login-as-admin` public too. The one wildcard form
// is a key ending in "/*", which matches exactly one more non-empty path
// segment (`/api/cluster/join/*` matches `/api/cluster/join/<id>`, not
// `/api/cluster/join/<id>/x`).
func RequireAuthExcept(public map[string]struct{}) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// A session whose password an admin reset may only change it
			// (passwordchange.go); checked before the public allowlist so
			// it holds on every path, as on the home's cookie path before.
			if PasswordChangeBlocked(r) {
				WritePasswordChangeRequired(w)
				return
			}
			if isPublic(public, r.URL.Path) || IsPublicChannelArt(r) || machineRoute(r) || supervisorRoute(r) {
				next.ServeHTTP(w, r)
				return
			}
			if principal.FromContext(r.Context()) == nil {
				writeUnauthorized(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// machineRoutes are the home's routes for its machines alone (Epic 35 story 35.12: the
// release mirror, the wheelhouse, the TUF repository passed on): a request the home's
// delegation middleware verified as a machine's (it runs first) passes the gate without a
// user, and each handler refuses any other.
// The artifact route is first (machineRoute).
var machineRoutes = []string{"/api/cluster/updates/artifacts/", "/api/cluster/updates/wheelhouse/",
	"/api/cluster/updates/tuf/",
	// Epic 54 story 54.42: a joined machine's plugin jobs (tokens, forwarded writes,
	// outcomes, package files); every handler refuses a request no machine signed
	"/internal/cluster/plugins/", "/internal/cluster/plugin-api/"}

func machineRoute(r *http.Request) bool {
	if delegation.NodeFrom(r.Context()) == "" {
		// a worker-only machine converting has no delegation key: its download token
		// (story 35.8 AC8) reaches the artifact route alone, whose handler verifies it
		return dltoken.FromRequest(r) != "" && strings.HasPrefix(r.URL.Path, machineRoutes[0])
	}
	for _, p := range machineRoutes {
		if strings.HasPrefix(r.URL.Path, p) {
			return true
		}
	}
	return false
}

// supervisorPrefix is this machine's own supervisor's routes on its API (Epic 35 story
// 35.6: the update's TV change, POST /internal/updates/tv-change, GET …/{run}, POST
// …/{run}/withdraw): its per-boot local token passes the gate without a user, on these
// alone, and each handler checks the token again.
const supervisorPrefix = "/internal/updates/tv-change"

func supervisorRoute(r *http.Request) bool {
	p := r.URL.Path
	if p != supervisorPrefix && !strings.HasPrefix(p, supervisorPrefix+"/") {
		return false
	}
	return mw.FromSupervisor(r)
}

func isPublic(public map[string]struct{}, path string) bool {
	if _, ok := public[path]; ok {
		return true
	}
	i := strings.LastIndexByte(path, '/')
	if i < 0 || i == len(path)-1 {
		return false
	}
	_, ok := public[path[:i+1]+"*"]
	return ok
}

// RequireAdmin gates routes that must be admin-only. Returns 403 for
// non-admin authenticated users; falls through to RequireAuth for the
// not-authenticated case.
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := principal.FromContext(r.Context())
		if p == nil {
			writeUnauthorized(w, r)
			return
		}
		if !p.IsAdmin {
			writeProblem(w, http.StatusForbidden, "forbidden", "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// readBearer extracts the token from `Authorization: Bearer <tok>`.
// Returns the empty string when the header is absent or malformed.
func readBearer(r *http.Request) string {
	v := r.Header.Get("Authorization")
	if v == "" {
		return ""
	}
	const prefix = "Bearer "
	if !strings.HasPrefix(v, prefix) {
		return ""
	}
	return strings.TrimSpace(v[len(prefix):])
}

// IsPublicChannelArt reports whether r reads a channel's art image:
// GET/HEAD /api/channels/{id}/logo or /api/channels/{id}/art/{logo|
// watermark|loading}. Those stay anonymous: a channel picture is not
// sensitive, and the players that load it (Plex reading the XMLTV icon,
// an <img> on another origin) carry no session. Only that exact shape is
// public (one id segment, a known kind), never any other channel route.
func IsPublicChannelArt(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/channels/")
	if !ok {
		return false
	}
	parts := strings.Split(rest, "/")
	if len(parts) < 2 || parts[0] == "" {
		return false
	}
	switch {
	case len(parts) == 2:
		return parts[1] == "logo"
	case len(parts) == 3 && parts[1] == "art":
		return parts[2] == "logo" || parts[2] == "watermark" || parts[2] == "loading"
	}
	return false
}
