package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
)

// fakeRights is a RightsStore in memory.
type fakeRights struct {
	held map[string]bool
	err  error
}

func (f *fakeRights) Rights(_ context.Context, u string) ([]string, error) {
	if f.held[u] {
		return []string{"review"}, f.err
	}
	return []string{}, f.err
}

func (f *fakeRights) Grant(_ context.Context, u, _, _ string) (bool, error) {
	was := f.held[u]
	f.held[u] = true
	return !was, f.err
}

func (f *fakeRights) Revoke(_ context.Context, u, _, _ string) (bool, error) {
	was := f.held[u]
	delete(f.held, u)
	return was, f.err
}

const rightsUser = "00000000-0000-4000-8000-000000000301"

func rightsCall(h *Handler, method, path string, p *principal.Principal) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	h.Mount(r)
	req := httptest.NewRequest(method, path, nil)
	if p != nil {
		req = req.WithContext(principal.WithPrincipal(req.Context(), p))
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// The rights routes are an admin's: 401 with no one, 403 for anyone else, whatever they hold;
// 503 without a store; a change sends user.rights once, a call that changes nothing none.
func TestRightsRoutesGate(t *testing.T) {
	store := &fakeRights{held: map[string]bool{"viewer": true}}
	sent := 0
	h := &Handler{Rights: store, RightsChanged: func(context.Context) { sent++ }}
	admin := &principal.Principal{UserID: "00000000-0000-4000-8000-000000000302", IsAdmin: true}
	for _, rt := range [][2]string{{"GET", "/rights"}, {"PUT", "/rights/review"}, {"DELETE", "/rights/review"}} {
		path := "/api/users/" + rightsUser + rt[1]
		if rec := rightsCall(h, rt[0], path, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s by no one: %d", rt[0], path, rec.Code)
		}
		if rec := rightsCall(h, rt[0], path, &principal.Principal{UserID: "viewer"}); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s by a reviewer: %d", rt[0], path, rec.Code)
		}
		if rec := rightsCall(&Handler{}, rt[0], path, admin); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s with no store: %d", rt[0], path, rec.Code)
		}
	}
	for i, want := range []int{1, 1, 2, 2} {
		method := "PUT"
		if i >= 2 {
			method = "DELETE"
		}
		if rec := rightsCall(h, method, "/api/users/"+rightsUser+"/rights/review", admin); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", method, rec.Code, rec.Body)
		}
		if sent != want {
			t.Fatalf("after %s #%d: %d events, want %d", method, i, sent, want)
		}
	}
	store.err = errors.New("down")
	if rec := rightsCall(h, "GET", "/api/users/"+rightsUser+"/rights", admin); rec.Code != http.StatusInternalServerError {
		t.Fatalf("a failing store: %d", rec.Code)
	}
}

// The session's rights: every right for an admin, the user's own on their own sign-in, none
// through Maktaba Cloud, on a restricted TV or a cast grant, and none when the store fails.
func TestSessionRights(t *testing.T) {
	ctx := context.Background()
	store := &fakeRights{held: map[string]bool{"r": true}}
	h := &Handler{Rights: store}
	cases := map[string]struct {
		p    *principal.Principal
		want string
	}{
		"admin":              {&principal.Principal{UserID: "a", IsAdmin: true}, "review"},
		"holder":             {&principal.Principal{UserID: "r"}, "review"},
		"no right":           {&principal.Principal{UserID: "v"}, ""},
		"cloud":              {&principal.Principal{UserID: "r", CloudScope: principal.CloudScopeManage}, ""},
		"restricted":         {&principal.Principal{UserID: "r", Restricted: true}, ""},
		"cast":               {&principal.Principal{UserID: "r", Cast: &principal.CastScope{}}, ""},
		"admin token, no id": {&principal.Principal{}, ""},
	}
	for name, c := range cases {
		got := h.sessionRights(ctx, c.p)
		if got == nil || strings.Join(got, ",") != c.want {
			t.Errorf("%s: %#v, want %q", name, got, c.want)
		}
	}
	store.err = errors.New("down")
	if got := h.sessionRights(ctx, &principal.Principal{UserID: "r"}); got == nil || len(got) != 0 {
		t.Fatalf("a failing store: %#v", got)
	}
	if got := (&Handler{}).sessionRights(ctx, &principal.Principal{UserID: "r"}); got == nil || len(got) != 0 {
		t.Fatalf("no store: %#v", got)
	}
}
