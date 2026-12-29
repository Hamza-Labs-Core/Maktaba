// Package tokenscope holds an API token with a limited scope to what the scope allows
// (story 11.13). A read token calls only the routes that read; a write token calls what a
// member of the home may, and the routes' own admin checks refuse it the rest, because its
// principal is never an admin (principal.ApplyTokenScope).
package tokenscope

import (
	"net/http"
	"strings"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
)

// Reads are the POST routes that change nothing: the question is in the body. /graphql is
// one because each of its fields runs its own request through the router, where a mutation
// is refused on its own.
var Reads = map[string]bool{
	"/graphql":                   true,
	"/api/search":                true,
	"/api/search/ai":             true,
	"/api/review/similar/search": true,
}

// Middleware refuses a read token any request that may change something: 403
// insufficient-scope. Everyone else passes.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := principal.FromContext(r.Context())
		if p != nil && p.TokenScope != "" && p.TokenScope != principal.TokenScopeWrite && !reads(r) {
			httperror.Write(w, r, Problem("this API token may only read; its scope does not allow this request"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func reads(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	case http.MethodPost:
		return Reads[strings.TrimSuffix(r.URL.Path, "/")]
	}
	return false
}

// Problem is the answer to a token asking for more than its scope.
func Problem(detail string) *httperror.Error {
	return &httperror.Error{Type: httperror.TypeInsufficientScope, Title: "insufficient scope",
		Status: http.StatusForbidden, Detail: detail}
}

// MintRefused is the answer to a principal that may not mint a credential
// (principal.MintsNoCredential): a limited token is told so, and any other sign-in gets
// the cloud's answer, with cloud as its detail.
func MintRefused(p *principal.Principal, cloud string) *httperror.Error {
	if p != nil && p.TokenScope != "" {
		return Problem("an API token with a limited scope cannot make a sign-in, a token or a password; sign in to do it")
	}
	return httperror.Forbidden(httperror.TypeCloudSession, cloud)
}
