package tokenscope

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
)

func TestAReadTokenOnlyReads(t *testing.T) {
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	ask := func(scope, method, path string) int {
		req := httptest.NewRequest(method, path, http.NoBody)
		if scope != "anonymous" {
			req = req.WithContext(principal.WithPrincipal(req.Context(), &principal.Principal{UserID: "u", TokenScope: scope}))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, c := range []struct {
		scope, method, path string
		want                int
	}{
		{"read", "GET", "/api/videos", 204},
		{"read", "HEAD", "/api/videos", 204},
		{"read", "POST", "/api/search", 204},
		{"read", "POST", "/api/search/", 204},
		{"read", "POST", "/graphql", 204},
		{"read", "POST", "/api/search/save", 403},
		{"read", "PUT", "/api/search", 403},
		{"read", "POST", "/api/me/favorites", 403},
		{"read", "PATCH", "/api/videos/1", 403},
		{"read", "DELETE", "/api/me/tokens/1", 403},
		{"something else", "DELETE", "/api/me/tokens/1", 403},
		{"write", "DELETE", "/api/me/tokens/1", 204},
		{"", "POST", "/api/libraries", 204},
		{"anonymous", "POST", "/api/auth/login", 204},
	} {
		if got := ask(c.scope, c.method, c.path); got != c.want {
			t.Errorf("%s token: %s %s: %d, want %d", c.scope, c.method, c.path, got, c.want)
		}
	}
}

func TestApplyTokenScope(t *testing.T) {
	all := []string{"l1", "l2"}
	for _, c := range []struct{ scope, want string }{{"read", "read"}, {"write", "write"}, {"odd", "read"}} {
		p := &principal.Principal{IsAdmin: true, AccessAllLibraries: true}
		p.ApplyTokenScope(c.scope, all)
		if p.TokenScope != c.want || p.IsAdmin || p.AccessAllLibraries || !p.HasLibrary("l2") || !p.MintsNoCredential() {
			t.Errorf("%s: %+v", c.scope, p)
		}
	}
	p := &principal.Principal{IsAdmin: true, AccessAllLibraries: true}
	p.ApplyTokenScope("", nil)
	if !p.IsAdmin || !p.AccessAllLibraries || p.MintsNoCredential() {
		t.Errorf("no limit changed the principal: %+v", p)
	}
	member := &principal.Principal{Libraries: []string{"l1"}}
	member.ApplyTokenScope("write", all)
	if member.HasLibrary("l2") {
		t.Error("a member's token reads a library its owner does not")
	}
}
