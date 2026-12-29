package apitokens

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/authz"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/pat"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/users"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/delegation"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/clusterauth"
)

// Story 11.13: a token made with a scope is held to it, on the home and in what the home
// tells a joined machine, and cannot make itself a stronger one.
func TestATokenIsHeldToItsScopes(t *testing.T) {
	db, _ := clustertest.ScratchDB(t)
	ctx := context.Background()
	admin, library := uuid.NewString(), uuid.NewString()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users (id, username, pw_hash, is_admin) VALUES ($1, 'scope-admin', 'x', true)`, []any{admin}},
		{`INSERT INTO libraries (id, name, roots) VALUES ($1, 'Films', '{}')`, []any{library}},
	} {
		if _, err := db.ExecContext(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	r := chi.NewRouter()
	r.Use(pat.Middleware(pat.New(db), users.New(db), &authz.ACLStore{DB: db}))
	New(pat.New(db)).Mount(r)
	r.Get("/who", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(principal.FromContext(r.Context()))
	})
	do := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	mint := func(scopes ...string) string {
		t.Helper()
		tok, err := pat.New(db).Create(ctx, pat.CreateInput{UserID: admin, Name: uuid.NewString(), Scopes: scopes})
		if err != nil {
			t.Fatal(err)
		}
		return tok.Plaintext
	}
	home := clusterauth.NewCopy(db, uuid.NewString()).Home
	for _, c := range []struct {
		scopes []string
		limit  string
	}{
		{nil, ""},
		{[]string{"admin"}, ""},
		{[]string{"read", "admin"}, ""},
		{[]string{"read", "write"}, "write"},
		{[]string{"read"}, "read"},
	} {
		tok := mint(c.scopes...)
		var p principal.Principal
		if err := json.Unmarshal(do(http.MethodGet, "/who", tok, "").Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		full := c.limit == ""
		if p.UserID != admin || p.TokenScope != c.limit || p.IsAdmin != full || p.AccessAllLibraries != full || !p.HasLibrary(library) {
			t.Errorf("%v on the home: %+v", c.scopes, p)
		}
		a, err := home.Resolve(ctx, delegation.IntrospectRequest{PAT: tok})
		if err != nil {
			t.Fatal(err)
		}
		if w := a.Principal; w.TokenScope != c.limit || w.IsAdmin != full || w.AccessAllLibraries != full ||
			(!full && (len(w.Libraries) != 1 || w.Libraries[0] != library)) {
			t.Errorf("%v for a joined machine: %+v", c.scopes, w)
		}
		want := http.StatusCreated
		if !full {
			want = http.StatusForbidden
		}
		rec := do(http.MethodPost, "/api/me/tokens", tok, `{"name":"another"}`)
		if rec.Code != want || (!full && !strings.Contains(rec.Body.String(), "insufficient-scope")) {
			t.Errorf("%v makes a token: %d %s, want %d", c.scopes, rec.Code, rec.Body, want)
		}
	}
	if rec := do(http.MethodPost, "/api/me/tokens", mint(), `{"name":"odd","scopes":["read","everything"]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown scope: %d, want 400", rec.Code)
	}
	odd := mint("everything")
	if got := strings.TrimSpace(do(http.MethodGet, "/who", odd, "").Body.String()); got != "null" {
		t.Errorf("a token with no known scope is signed in: %s", got)
	}
	if _, err := home.Resolve(ctx, delegation.IntrospectRequest{PAT: odd}); err == nil {
		t.Error("a joined machine takes a token with no known scope")
	}
}
