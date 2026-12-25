package push

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/cloud/internal/middleware"
	pushpkg "github.com/Hamza-Labs-Core/Maktaba/cloud/internal/push"
)

type fakeSender struct {
	sent []pushpkg.Notification
	err  error
}

func (f *fakeSender) Send(_ context.Context, n pushpkg.Notification) error {
	f.sent = append(f.sent, n)
	return f.err
}

// A signed-in user pushes to their own devices only: whoever the body names.
func TestDispatchSendsToTheCallerOnly(t *testing.T) {
	for _, tc := range []struct {
		name, caller, body string
		sendErr            error
		want               int
		sentTo             string
	}{
		{"no user_id is the caller", "alice", `{"title":"t"}`, nil, http.StatusAccepted, "alice"},
		{"the caller's own user_id", "alice", `{"user_id":"alice"}`, nil, http.StatusAccepted, "alice"},
		{"another account is refused", "alice", `{"user_id":"bob"}`, nil, http.StatusForbidden, ""},
		{"nobody signed in", "", `{"user_id":"bob"}`, nil, http.StatusUnauthorized, ""},
		{"no device is not a failure", "alice", `{}`, pushpkg.ErrNoDevices, http.StatusAccepted, "alice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &fakeSender{err: tc.sendErr}
			d := &Deps{Dispatcher: s}
			r := httptest.NewRequest(http.MethodPost, "/v1/push/dispatch", strings.NewReader(tc.body))
			if tc.caller != "" {
				r = r.WithContext(middleware.WithUserID(r.Context(), tc.caller))
			}
			w := httptest.NewRecorder()
			d.Dispatch(w, r)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.want, w.Body)
			}
			var got string
			for _, n := range s.sent {
				got += n.UserID
			}
			if got != tc.sentTo {
				t.Fatalf("sent to %q, want %q", got, tc.sentTo)
			}
		})
	}
}
