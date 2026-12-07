package review

import (
	"context"
	"net/http"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/authz"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
)

// CanReview is the rule of every word review route: authz.CanReview (Epic 62 story 62.03)
// for the whole home, no one library, which only a home admin passes. These routes are not
// scoped to a library (the queue, the rules and the exports span every library), so the
// review right, which holds per library, opens none of them yet: the plugin's screens and
// actions carry it, and these routes become their library-scoped aliases in story 62.08.
// A cloud-linked sign-in is never an admin (its principal has IsAdmin cleared) unless the
// account itself is one.
func CanReview(ctx context.Context, p *principal.Principal) bool {
	ok, err := authz.CanReview(ctx, nil, p, "")
	return err == nil && ok
}

// gate answers 401 without a session and 403 for anyone but a home admin; true when the
// caller may go on.
func gate(w http.ResponseWriter, r *http.Request) (*principal.Principal, bool) {
	p := principal.FromContext(r.Context())
	if p == nil {
		httperror.Write(w, r, &httperror.Error{
			Type: httperror.TypeUnauthorized, Title: "unauthorized",
			Status: http.StatusUnauthorized, Detail: "sign in",
		})
		return nil, false
	}
	if !CanReview(r.Context(), p) {
		httperror.Write(w, r, httperror.Forbidden(httperror.Type("review-admin-only"),
			"only home admins review words"))
		return nil, false
	}
	return p, true
}
