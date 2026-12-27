package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// The Quran's cues are marked only for a player that asks (quran=1), in both subtitle files.
func TestSubtitleHandler_QuranMarkedWhenAsked(t *testing.T) {
	const verse = "الحمد لله رب العالمين"
	h := &SubtitleHandler{
		Transcripts: &fakeTranscript{all: []TranscriptSegment{{StartSec: 1, EndSec: 2, Text: verse}}},
		SidecarReader: func(context.Context, string) ([]byte, error) {
			return []byte("WEBVTT\n\n00:01.000 --> 00:02.000\n" + verse + "\n"), nil
		},
	}
	r := chi.NewRouter()
	r.Get("/auto.vtt", func(w http.ResponseWriter, req *http.Request) {
		h.ServeAuto(w, req.WithContext(WithVideoID(req.Context(), "v")))
	})
	r.Get("/sidecar/{lang}.vtt", h.ServeSidecar)
	for path, want := range map[string]string{
		"/auto.vtt":                      "\n" + verse + "\n",
		"/auto.vtt?quran=1":              "\n<c.quran>" + verse + "</c>\n",
		"/sidecar/ar.vtt":                "\n" + verse + "\n",
		"/sidecar/ar.vtt?quran=0":        "\n" + verse + "\n",
		"/sidecar/ar.vtt?quran=1":        "\n<c.quran>" + verse + "</c>\n",
		"/sidecar/ar.vtt?quran=1&hls=ts": "\n<c.quran>" + verse + "</c>\n",
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %q", path, w.Code, w.Body)
		}
	}
}
