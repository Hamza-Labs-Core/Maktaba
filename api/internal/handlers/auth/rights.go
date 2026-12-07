package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/authz"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/users"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	mlog "github.com/Hamza-Labs-Core/Maktaba/shared/log/go"
)

// The rights a user holds beside is_admin (Epic 62 story 62.03, slot 0245):
//
//	GET    /api/users/{id}/rights          {"rights": ["review"]}                  admin
//	PUT    /api/users/{id}/rights/review   grant, one audit_log row when it changes admin
//	DELETE /api/users/{id}/rights/review   revoke, one audit_log row when it changes admin
//
// An admin holds every right without a row: their rights answer lists them all, and a grant
// or revoke for them writes nothing. A change sends `user.rights` on /ws/home, so the apps
// read their own rights again (GET /api/auth/me) and show or hide what they open.

// EventUserRights is the /ws/home event of a changed right. It carries nothing: each app reads
// its own session's rights again.
const EventUserRights = "user.rights"

// RightsStore is the seam the rights routes drive; *authz.RightsStore is the database's.
type RightsStore interface {
	Rights(ctx context.Context, userID string) ([]string, error)
	Grant(ctx context.Context, userID, name, by string) (bool, error)
	Revoke(ctx context.Context, userID, name, by string) (bool, error)
}

// rightsResponse is the answer of the three routes.
type rightsResponse struct {
	Rights []string `json:"rights"`
}

// allRights is a copy of every right, what an admin holds.
func allRights() []string { return append([]string{}, authz.KnownRights...) }

// GetUserRights implements GET /api/users/{id}/rights.
func (h *Handler) GetUserRights(w http.ResponseWriter, r *http.Request) {
	if h.requireAdmin(w, r) == nil {
		return
	}
	id, admin, ok := h.rightsTarget(w, r)
	if !ok {
		return
	}
	if admin {
		common.WriteJSON(w, r, http.StatusOK, rightsResponse{Rights: allRights()})
		return
	}
	got, err := h.Rights.Rights(r.Context(), id)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("user rights"))
		return
	}
	common.WriteJSON(w, r, http.StatusOK, rightsResponse{Rights: got})
}

// GrantReviewRight implements PUT /api/users/{id}/rights/review.
func (h *Handler) GrantReviewRight(w http.ResponseWriter, r *http.Request) {
	h.setRight(w, r, authz.RightReview, true)
}

// RevokeReviewRight implements DELETE /api/users/{id}/rights/review.
func (h *Handler) RevokeReviewRight(w http.ResponseWriter, r *http.Request) {
	h.setRight(w, r, authz.RightReview, false)
}

func (h *Handler) setRight(w http.ResponseWriter, r *http.Request, name string, on bool) {
	actor := h.requireAdmin(w, r)
	if actor == nil {
		return
	}
	id, admin, ok := h.rightsTarget(w, r)
	if !ok {
		return
	}
	if admin {
		common.WriteJSON(w, r, http.StatusOK, rightsResponse{Rights: allRights()})
		return
	}
	change := h.Rights.Revoke
	if on {
		change = h.Rights.Grant
	}
	changed, err := change(r.Context(), id, name, actor.UserID)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("user rights"))
		return
	}
	if changed && h.RightsChanged != nil {
		h.RightsChanged(r.Context())
	}
	got, err := h.Rights.Rights(r.Context(), id)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("user rights"))
		return
	}
	common.WriteJSON(w, r, http.StatusOK, rightsResponse{Rights: got})
}

// rightsTarget is the user the route names, and whether they are an admin; it answers 404
// for an id that is no user, 503 without a store.
func (h *Handler) rightsTarget(w http.ResponseWriter, r *http.Request) (string, bool, bool) {
	if h.Rights == nil {
		httperror.Write(w, r, httperror.Unavailable(0))
		return "", false, false
	}
	id := chi.URLParam(r, "id")
	if _, err := uuid.Parse(id); err != nil {
		httperror.Write(w, r, httperror.NotFound("user"))
		return "", false, false
	}
	if h.Users == nil {
		return id, false, true
	}
	u, err := h.Users.GetByID(r.Context(), id)
	switch {
	case errors.Is(err, users.ErrNotFound):
		httperror.Write(w, r, httperror.NotFound("user"))
		return "", false, false
	case err != nil:
		httperror.Write(w, r, httperror.Internal("load user"))
		return "", false, false
	}
	return u.ID, u.IsAdmin, true
}

// sessionRights is what the session in p may use: every right for an admin; the user's own
// rights on a sign-in of their own; none through Maktaba Cloud, on a restricted TV or a cast
// grant (the server refuses them there too, authz.MayReview). A failed read answers none: the
// apps then hide what the server would refuse anyway.
func (h *Handler) sessionRights(ctx context.Context, p *principal.Principal) []string {
	if p.IsAdmin {
		return allRights()
	}
	if h.Rights == nil || p.UserID == "" || p.ViaCloud() || p.Restricted || p.Cast != nil {
		return []string{}
	}
	got, err := h.Rights.Rights(ctx, p.UserID)
	if err != nil {
		mlog.From(ctx).Warn("session_rights_failed", "err", err)
		return []string{}
	}
	return got
}
