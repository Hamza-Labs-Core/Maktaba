package search

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/perf"
)

// Story 5.8 on Postgres (tsvector, ts_rank, the search_translations table of slot 0241):
// an English query finds the Arabic passages of the libraries the caller may see through
// its translation, never library B's, the English match ranks first, and the translation
// is kept for the next process.
func TestSearch_TranslatedQueryPostgres(t *testing.T) {
	db := pgSearchDB(t)
	ven, varab, vhidden := pgUUID(51), pgUUID(52), pgUUID(53)
	tr := pgVideo(t, db, ven, libA, "On patience")
	pgTranscript(t, db, pgUUID(61), ven, tr, true, "patience is light", "nothing here")
	tr = pgVideo(t, db, varab, libA, "درس")
	pgTranscript(t, db, pgUUID(62), varab, tr, true, "الصبر ضياء", "الصبر مفتاح الفرج")
	tr = pgVideo(t, db, vhidden, libB, "مكتبة أخرى")
	pgTranscript(t, db, pgUUID(63), vhidden, tr, true, "الصبر", "الصبر", "الصبر")

	fake := &fakeTranslator{table: map[string]string{"en>ar:patience": "الصبر"}}
	h := router(&Handler{DB: db, Translator: fake, TranslateCache: perf.NewCache[string]("t", 10, time.Hour)})
	limited := &principal.Principal{UserID: userA, Libraries: []string{libA}}
	resp := decode[Response](t, call(t, h, limited, http.MethodPost, "/api/search", `{"q":"patience","mode":"fts","view":"list"}`), 200)
	ids := videoIDs(resp.TranscriptVideos, func(v TranscriptVideo) string { return v.VideoID })
	if strings.Join(ids, ",") != ven+","+varab || resp.TranscriptTotal != 2 {
		t.Fatalf("limited: %v (total %d)", ids, resp.TranscriptTotal)
	}
	if len(resp.Translations) != 1 || resp.Translations[0].Text != "الصبر" {
		t.Fatalf("translations %+v", resp.Translations)
	}
	if p := resp.TranscriptVideos[1].Passages; len(p) == 0 || !strings.Contains(p[0].Snippet, "<mark>الصبر</mark>") {
		t.Fatalf("the Arabic video's passages %+v", p)
	}
	// an admin sees library B's video too, after both of library A's
	all := decode[Response](t, call(t, h, admin, http.MethodPost, "/api/search", `{"q":"patience","mode":"fts","view":"list"}`), 200)
	ids = videoIDs(all.TranscriptVideos, func(v TranscriptVideo) string { return v.VideoID })
	if len(ids) != 3 || ids[0] != ven {
		t.Fatalf("admin: %v", ids)
	}
	if fake.n() != 1 {
		t.Fatalf("model calls %d, want 1", fake.n())
	}
	var kept string
	if err := db.QueryRow(`SELECT translation FROM search_translations WHERE query_norm = 'patience' AND source_lang = 'en' AND target_lang = 'ar'`).Scan(&kept); err != nil || kept != "الصبر" {
		t.Fatalf("kept %q, %v", kept, err)
	}
}
