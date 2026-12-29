package discovery

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
)

// Story 11.13: an API token with a limited scope signs in no device: the device's tokens
// would hold its owner's full role.
func TestALimitedTokenSignsInNoDevice(t *testing.T) {
	h := &Handler{}
	for name, serve := range map[string]http.HandlerFunc{
		"pairing": h.Request, "device code": h.Approve,
		"cloud code": func(w http.ResponseWriter, r *http.Request) {
			if cloudCaller(w, r) != nil {
				t.Error("a limited token approves a cloud code")
			}
		},
	} {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`))
		req = req.WithContext(principal.WithPrincipal(req.Context(),
			&principal.Principal{UserID: "admin-1", TokenScope: principal.TokenScopeWrite}))
		rec := httptest.NewRecorder()
		serve(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "insufficient-scope") {
			t.Errorf("%s: %d %s, want 403 insufficient-scope", name, rec.Code, rec.Body)
		}
	}
}
