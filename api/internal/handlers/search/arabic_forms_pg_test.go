package search

// A word's clitic forms find each other on the BM25 path (#1803's follow-up, slot 0240), on
// PostgreSQL 18 with pg_textsearch: a query for الصلاة finds a video that only says للصلاة,
// and one that only says صلاته or صلاتهم, through the documents' stem_text (the index's side)
// and maktaba_query_stem (the query's), which call one function. The video saying the word as
// typed ranks first, and each found video has its lines counted.

import (
	"net/http"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
)

func TestBM25_ArabicCliticFormsFindEachOther(t *testing.T) {
	db := bm25DB(t)
	n := 900
	next := func() string { n++; return pgUUID(n) }
	add := func(title string, lines ...string) string {
		t.Helper()
		v := next()
		tr := pgVideo(t, db, v, libA, title)
		pgTranscript(t, db, next(), v, tr, true, lines...)
		pgDoc(t, db, v)
		return v
	}
	for range 6 {
		add("درس", "الحمد لله رب العالمين", "والعلم نور يهدي به من يشاء")
	}
	exact := add("درس الفجر", "فضل الصلاة في وقتها")
	lil := add("درس العصر", "قام للصلاة بعد الأذان")
	poss := add("درس المغرب", "حافظ على صلاته", "وأمرهم بصلاتهم")
	other := add("درس آخر", "كلام عن الصيام")
	buildIndexes(t, db)

	h := &Handler{DB: db}
	srv := router(h)
	limited := &principal.Principal{UserID: userA, Libraries: []string{libA}}
	search := func(q string) []TranscriptVideo {
		t.Helper()
		return decode[Response](t, call(t, srv, limited, http.MethodPost, "/api/search",
			`{"q":"`+q+`","mode":"fts","view":"list"}`), 200).TranscriptVideos
	}
	for _, q := range []string{"الصلاة", "للصلاة", "والصلاة", "بالصلاة", "صلاته", "صلاتهم"} {
		got := search(q)
		for _, v := range []string{exact, lil, poss} {
			if indexOf(order(got), v) < 0 {
				t.Fatalf("%s: %v lacks %s", q, order(got), v)
			}
		}
		if indexOf(order(got), other) >= 0 {
			t.Fatalf("%s: %v holds %s, which says no form of it", q, order(got), other)
		}
		for _, v := range got {
			if v.Matches == 0 || len(v.Passages) == 0 {
				t.Fatalf("%s: %s has %d matches, %d passages", q, v.VideoID, v.Matches, len(v.Passages))
			}
		}
	}
	// the word as typed first: the exact index weighs more than the stemmed one
	if got := search("الصلاة"); order(got)[0] != exact {
		t.Fatalf("الصلاة: %v, want %s (the word as typed) first", order(got), exact)
	}
}
