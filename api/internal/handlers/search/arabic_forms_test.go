package search

// On SQLite, which has no stemmed index and matches a line by a substring, a one-word Arabic
// query looks for the word's core (textnorm.Core; #1803's follow-up): الصلاة finds the lines
// saying للصلاة or صلاته, and marks those words. A query of other words is looked for as typed.

import (
	"net/http"
	"strings"
	"testing"
)

func TestSearch_SQLiteFindsArabicCliticForms(t *testing.T) {
	db := searchDB(t)
	f := &fixture{t: t, db: db}
	f.library(libA, "Lessons")
	f.video("vexact", libA, "Fajr", 60)
	f.video("vlil", libA, "Asr", 60)
	f.video("vposs", libA, "Maghrib", 60)
	f.video("vother", libA, "Fasting", 60)
	f.transcript("texact", "vexact", true, "فضل الصلاة في وقتها")
	f.transcript("tlil", "vlil", true, "قام للصلاة بعد الأذان")
	f.transcript("tposs", "vposs", true, "حافظ على صلاته", "وأمرهم بصلاتهم")
	f.transcript("tother", "vother", true, "كلام عن الصيام")

	h := router(&Handler{DB: db})
	search := func(q string) map[string]TranscriptVideo {
		t.Helper()
		resp := decode[Response](t, call(t, h, admin, http.MethodPost, "/api/search", `{"q":"`+q+`","mode":"fts","view":"list"}`), 200)
		got := map[string]TranscriptVideo{}
		for _, v := range resp.TranscriptVideos {
			got[v.VideoID] = v
		}
		return got
	}
	for _, q := range []string{"الصلاة", "للصلاة", "صلاته", "صلاتهم"} {
		got := search(q)
		if len(got) != 3 || got["vexact"].Matches != 1 || got["vlil"].Matches != 1 || got["vposs"].Matches != 2 {
			t.Fatalf("%s: %+v, want vexact, vlil and vposs (2 lines)", q, got)
		}
	}
	got := search("الصلاة")
	if s := got["vlil"].Passages[0].Snippet; !strings.Contains(s, "<mark>للصلاة</mark>") {
		t.Fatalf("الصلاة: the line saying للصلاة is marked %q", s)
	}
	// another word finds only the video saying it
	if got := search("الصيام"); len(got) != 1 || got["vother"].Matches != 1 {
		t.Fatalf("الصيام: %+v", got)
	}
}
