package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/tokenscope"
)

// Story 11.13: every mounted route that may change something refuses a read token before
// its handler runs, but the ones tokenscope.Reads names, and each of those is mounted.
func TestAReadTokenChangesNothing(t *testing.T) {
	r := everyMount(t)
	seen, refused := map[string]bool{}, 0
	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		switch method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			return nil
		}
		route = strings.TrimSuffix(route, "/")
		if method == http.MethodPost && tokenscope.Reads[route] {
			seen[route] = true
			return nil
		}
		path := strings.ReplaceAll(specPath(route), "*", "x")
		req := httptest.NewRequest(method, path, strings.NewReader("{}"))
		req = req.WithContext(principal.WithPrincipal(req.Context(), &principal.Principal{
			UserID: "00000000-0000-0000-0000-0000000000a1", Source: principal.SourcePAT, TokenScope: principal.TokenScopeRead}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "insufficient-scope") {
			t.Errorf("%s %s: %d %s, want 403 insufficient-scope", method, route, rec.Code, rec.Body)
		}
		refused++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if refused < 100 {
		t.Errorf("only %d changing routes were asked", refused)
	}
	for route := range tokenscope.Reads {
		if !seen[route] {
			t.Errorf("tokenscope.Reads names POST %s, which is not mounted", route)
		}
	}
}
