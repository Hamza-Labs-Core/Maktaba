package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// A verse is shown in the Quran's own words to every player, and marked for one that asks
// (quran=1) and in an HLS rendition.
func TestSubtitleHandler_QuranShownAndMarkedWhenAsked(t *testing.T) {
	const said = "الحمد لله رب العالمين"
	// Tanzil's order of a letter's marks: the doubling first
	const verse = "ال\u0652ح\u064eم\u0652د\u064f ل\u0650ل\u0651\u064eه\u0650 ر\u064eب\u0651\u0650 ال\u0652ع\u064eال\u064eم\u0650ين\u064e"
	h := &SubtitleHandler{
		Transcripts: &fakeTranscript{all: []TranscriptSegment{{StartSec: 1, EndSec: 2, Text: said}}},
		SidecarReader: func(context.Context, string) ([]byte, error) {
			return []byte("WEBVTT\n\n00:01.000 --> 00:02.000\n" + said + "\n"), nil
		},
	}
	r := chi.NewRouter()
	r.Get("/auto.vtt", func(w http.ResponseWriter, req *http.Request) {
		h.ServeAuto(w, req.WithContext(WithVideoID(req.Context(), "v")))
	})
	r.Get("/sidecar/{lang}.vtt", h.ServeSidecar)
	for path, want := range map[string]string{
		"/auto.vtt":               "\n" + verse + "\n",
		"/auto.vtt?quran=1":       "\n<c.quran>" + verse + "</c>\n",
		"/sidecar/ar.vtt":         "\n" + verse + "\n",
		"/sidecar/ar.vtt?quran=0": "\n" + verse + "\n",
		"/sidecar/ar.vtt?quran=1": "\n<c.quran>" + verse + "</c>\n",
		"/sidecar/ar.vtt?hls=1":   "\n<c.quran>" + verse + "</c>\n",
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %q", path, w.Code, w.Body)
		}
	}
}
