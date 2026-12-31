package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
)

// Story 54.55: only an admin chooses who transcribes. The light Arabic listener's switch, its
// pack and its setting refuse a viewer and a caller who is not signed in, whatever the page
// shows; an admin's request goes on to its handler.
func TestLightArabicTranscriptionIsTheAdminsChoice(t *testing.T) {
	r := everyMountWith(t, nil)
	for _, c := range []struct{ method, path, body string }{
		{"PUT", "/api/components/transcription.tinyasr", `{"want":"enabled"}`},
		{"POST", "/api/components/transcription.tinyasr/install", `{}`},
		{"POST", "/api/components/tool.tinyasr/install", `{}`},
		{"POST", "/api/components/apply", `{"changes":[{"id":"transcription.tinyasr","want":"enabled"}]}`},
		{"PATCH", "/api/rules/tinyasr", `{"set":{"use":"all"}}`},
	} {
		for _, who := range []struct {
			name string
			p    *principal.Principal
			want int
		}{{"no one", nil, http.StatusUnauthorized}, {"viewer", viewerP(), http.StatusForbidden}, {"admin", adminP(), 0}} {
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, as(httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)), who.p))
			switch {
			case who.want != 0 && rec.Code != who.want:
				t.Errorf("%s %s as %s: %d, want %d", c.method, c.path, who.name, rec.Code, who.want)
			case who.want == 0 && (rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden ||
				rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed):
				t.Errorf("%s %s as an admin: %d %s", c.method, c.path, rec.Code, rec.Body)
			}
		}
	}
}
