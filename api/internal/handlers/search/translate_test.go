package search

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/perf"
)

// fakeTranslator answers from a table, counting its calls; delay and err make it late or
// failing.
type fakeTranslator struct {
	mu     sync.Mutex
	calls  int
	models []string
	table  map[string]string
	delay  time.Duration
	err    error
}

func (f *fakeTranslator) Translate(ctx context.Context, q, source, target, model string) (string, error) {
	f.mu.Lock()
	f.calls++
	f.models = append(f.models, model)
	f.mu.Unlock()
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if f.err != nil {
		return "", f.err
	}
	return f.table[source+">"+target+":"+q], nil
}

func (f *fakeTranslator) n() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// translateDB is searchDB with the shipped search_translations twin (slot 0241).
func translateDB(t *testing.T) *sql.DB {
	t.Helper()
	db := searchDB(t)
	for _, st := range migrationUp(t, "0241_search_translations.sqlite.sql") {
		if _, err := db.Exec(st); err != nil {
			t.Fatalf("0241 twin: %v\n%s", err, st)
		}
	}
	return db
}

func TestQueryLanguage(t *testing.T) {
	for q, want := range map[string]string{
		"patience":          "en",
		"Patience in Islam": "en",
		"الصبر":             "ar",
		"الصبر patience":    "en", // eight Latin letters outnumber four Arabic ones
		"2024":              "",
		"   ":               "",
		"ab صب":             "",
	} {
		if got := queryLanguage(q); got != want {
			t.Errorf("queryLanguage(%q) = %q, want %q", q, got, want)
		}
	}
	if translationTarget("ar") != "en" || translationTarget("en") != "ar" || translationTarget("") != "" {
		t.Fatal("the targets are the other library language")
	}
	if got := normaliseTranslateQuery("  Patience   IN\tIslam "); got != "patience in islam" {
		t.Fatalf("normalised %q", got)
	}
}

// The original query's matches come first, in their order; a translation's matches the
// original missed follow, scored below the last original so a sort by score keeps them
// there; duplicates are dropped and the limit holds.
func TestMergeTranslated(t *testing.T) {
	orig := []savedVideo{{V: "a", S: 9}, {V: "b", S: 3}}
	tr := []savedVideo{{V: "b", S: 50}, {V: "c", S: 40}, {V: "d", S: 1}}
	got := mergeTranslated(orig, [][]savedVideo{tr}, videoID, videoScore, 10)
	if ids := videoIDs(got, videoID); strings.Join(ids, ",") != "a,b,c,d" {
		t.Fatalf("order %v", ids)
	}
	if !(got[1].S > got[2].S && got[2].S > got[3].S) {
		t.Fatalf("a translated match must score below every original one: %+v", got)
	}
	if got[1].S != 3 || got[0].S != 9 {
		t.Fatalf("the original scores changed: %+v", got)
	}
	sortVideos(got)
	if ids := videoIDs(got, videoID); strings.Join(ids, ",") != "a,b,c,d" {
		t.Fatalf("a sort by score reordered them: %v", ids)
	}
	if got := mergeTranslated(orig, [][]savedVideo{tr}, videoID, videoScore, 3); len(got) != 3 {
		t.Fatalf("limit: %d", len(got))
	}
	// no original match: the translation's list stands, scores and all
	alone := mergeTranslated(nil, [][]savedVideo{tr}, videoID, videoScore, 10)
	if len(alone) != 3 || alone[0].S != 50 {
		t.Fatalf("alone %+v", alone)
	}
	// negative scores (a BM25 leg) still go below
	neg := mergeTranslated([]savedVideo{{V: "a", S: -2}}, [][]savedVideo{{{V: "z", S: 7}}}, videoID, videoScore, 10)
	if neg[1].S >= -2 {
		t.Fatalf("negative floor: %+v", neg)
	}
	// titles take the same merge
	titles := mergeTranslated([]savedTitle{{V: "t1", S: 0.5}}, [][]savedTitle{{{V: "t2", S: 0.9}}}, titleID, titleScore, 10)
	if titles[1].V != "t2" || titles[1].S >= 0.5 {
		t.Fatalf("titles %+v", titles)
	}
	if same := mergeTranslated(orig, nil, videoID, videoScore, 10); len(same) != 2 {
		t.Fatal("no translation: the list as it was")
	}
}

// One model call per query: the in-process cache answers a repeat, search_translations
// answers a new process, and another model id is another key.
func TestTranslateQuery_CachesAndKeysByModel(t *testing.T) {
	db := translateDB(t)
	fake := &fakeTranslator{table: map[string]string{"en>ar:patience": "الصبر"}}
	h := &Handler{DB: db, Translator: fake, TranslateCache: perf.NewCache[string]("t", 10, time.Hour)}
	ctx := context.Background()

	trs, skip := h.translateQuery(ctx, "  Patience ")
	if skip != "" || len(trs) != 1 || trs[0] != (Translation{Source: "en", Target: "ar", Text: "الصبر"}) {
		t.Fatalf("first: %+v %q", trs, skip)
	}
	if fake.n() != 1 || fake.models[0] != translateModels[[2]string{"en", "ar"}] {
		t.Fatalf("calls %d models %v", fake.n(), fake.models)
	}
	// LRU hit: no call
	if trs, _ := h.translateQuery(ctx, "patience"); len(trs) != 1 || fake.n() != 1 {
		t.Fatalf("the in-process cache must answer: %+v, %d calls", trs, fake.n())
	}
	// a new process (no LRU): search_translations answers, and fills its LRU
	h2 := &Handler{DB: db, Translator: fake, TranslateCache: perf.NewCache[string]("t2", 10, time.Hour)}
	if trs, _ := h2.translateQuery(ctx, "PATIENCE"); len(trs) != 1 || trs[0].Text != "الصبر" || fake.n() != 1 {
		t.Fatalf("search_translations must answer: %+v, %d calls", trs, fake.n())
	}
	if _, ok := h2.TranslateCache.Get(translateKey("patience", "en", "ar", translateModels[[2]string{"en", "ar"}])); !ok {
		t.Fatal("a stored translation fills the LRU")
	}
	// another model id: neither cache holds it, the model is asked
	old := translateModels[[2]string{"en", "ar"}]
	translateModels[[2]string{"en", "ar"}] = "another-model"
	t.Cleanup(func() { translateModels[[2]string{"en", "ar"}] = old })
	if _, _ = h2.translateQuery(ctx, "patience"); fake.n() != 2 {
		t.Fatalf("a new model id must miss both caches: %d calls", fake.n())
	}
	var rows int
	if err := db.QueryRow(`SELECT count(*) FROM search_translations WHERE query_norm = 'patience'`).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("one row per model: %d, %v", rows, err)
	}
}

// Nothing to translate, or a model that gives the query back: no translation, no skip.
func TestTranslateQuery_NothingToSearch(t *testing.T) {
	fake := &fakeTranslator{table: map[string]string{"en>ar:maktaba": "Maktaba"}}
	h := &Handler{DB: translateDB(t), Translator: fake}
	for _, q := range []string{"2024", strings.Repeat("a", maxTranslateRunes+1)} {
		if trs, skip := h.translateQuery(context.Background(), q); trs != nil || skip != "" {
			t.Fatalf("%q: %+v %q", q, trs, skip)
		}
	}
	if fake.n() != 0 {
		t.Fatalf("no call for those: %d", fake.n())
	}
	if trs, skip := h.translateQuery(context.Background(), "Maktaba"); trs != nil || skip != "" {
		t.Fatalf("the query given back: %+v %q", trs, skip)
	}
	if trs, skip := (&Handler{}).translateQuery(context.Background(), "patience"); trs != nil || skip != "" {
		t.Fatalf("no translator: %+v %q", trs, skip)
	}
}

// Fail open: a late, failing or missing model leaves the search to the query alone, says
// why, and a missing model is not asked again for a while.
func TestTranslateQuery_FailsOpen(t *testing.T) {
	ctx := context.Background()
	late := &fakeTranslator{delay: time.Second}
	h := &Handler{DB: translateDB(t), Translator: late, TranslateBudget: 30 * time.Millisecond}
	start := time.Now()
	if trs, skip := h.translateQuery(ctx, "patience"); trs != nil || skip != TranslationTimeout {
		t.Fatalf("late: %+v %q", trs, skip)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatalf("the budget must bound the wait: %v", time.Since(start))
	}

	failing := &fakeTranslator{err: errors.New("pipeline: boom")}
	h = &Handler{DB: translateDB(t), Translator: failing}
	if _, skip := h.translateQuery(ctx, "patience"); skip != TranslationError {
		t.Fatalf("failing: %q", skip)
	}
	loading := &fakeTranslator{err: errors.New("pipeline: translation model loading")}
	h = &Handler{DB: translateDB(t), Translator: loading}
	if _, skip := h.translateQuery(ctx, "patience"); skip != TranslationLoading {
		t.Fatalf("loading: %q", skip)
	}

	c := &clock{t: time.Now()}
	missing := &fakeTranslator{err: errors.New("pipeline: translation backend not configured (search extra not installed)")}
	h = &Handler{DB: translateDB(t), Translator: missing, NowFunc: c.now}
	if _, skip := h.translateQuery(ctx, "patience"); skip != TranslationUnavailable {
		t.Fatalf("missing: %q", skip)
	}
	if _, skip := h.translateQuery(ctx, "kindness"); skip != TranslationUnavailable || missing.n() != 1 {
		t.Fatalf("a missing model is not asked again at once: %q, %d calls", skip, missing.n())
	}
	c.t = c.t.Add(translateOffBackoff + time.Second)
	if _, _ = h.translateQuery(ctx, "kindness"); missing.n() != 2 {
		t.Fatalf("asked again after the backoff: %d calls", missing.n())
	}
}

// translationFixture: an English video that says "patience", an Arabic one in the same
// library that says الصبر, and an Arabic one in library B that says it too.
func translationFixture(t *testing.T) *sql.DB {
	t.Helper()
	db := translateDB(t)
	f := &fixture{t: t, db: db}
	f.library(libA, "Lessons")
	f.library(libB, "Hidden")
	f.video("ven", libA, "On patience", 600)
	f.transcript("ten", "ven", true, "patience is light", "nothing here")
	f.video("var", libA, "درس الصبر", 600)
	f.transcript("tar", "var", true, "الصبر ضياء", "الصبر مفتاح الفرج")
	f.video("vhidden", libB, "الصبر في مكتبة أخرى", 600)
	f.transcript("thidden", "vhidden", true, "الصبر", "الصبر", "الصبر")
	return db
}

// Story 5.8: an English query finds the Arabic passage through its translation; the
// English match ranks first; the passages and the title are marked by the translation;
// the response and the kept search name the translation.
func TestSearch_TranslatedQueryFindsTheOtherLanguage(t *testing.T) {
	db := translationFixture(t)
	fake := &fakeTranslator{table: map[string]string{"en>ar:patience": "الصبر"}}
	h := router(&Handler{DB: db, Translator: fake, TranslateCache: perf.NewCache[string]("t", 10, time.Hour)})
	resp := decode[Response](t, call(t, h, admin, http.MethodPost, "/api/search", `{"q":"patience","mode":"fts","view":"list"}`), 200)
	if len(resp.Translations) != 1 || resp.Translations[0].Text != "الصبر" || resp.TranslationSkipped != "" {
		t.Fatalf("translations %+v skipped %q", resp.Translations, resp.TranslationSkipped)
	}
	ids := videoIDs(resp.TranscriptVideos, func(v TranscriptVideo) string { return v.VideoID })
	if len(ids) != 3 || ids[0] != "ven" {
		t.Fatalf("the original-language match first, then the translation's: %v", ids)
	}
	for _, v := range resp.TranscriptVideos {
		if len(v.Passages) == 0 {
			t.Fatalf("%s has no passages", v.VideoID)
		}
		want := "<mark>الصبر</mark>"
		if v.VideoID == "ven" {
			want = "<mark>patience</mark>"
		}
		if !strings.Contains(v.Passages[0].Snippet, want) {
			t.Fatalf("%s's passage %q, want %s", v.VideoID, v.Passages[0].Snippet, want)
		}
	}
	titles := videoIDs(resp.Videos, func(v TitleVideo) string { return v.VideoID })
	if len(titles) != 3 || titles[0] != "ven" {
		t.Fatalf("titles %v", titles)
	}
	for _, v := range resp.Videos {
		if !strings.Contains(v.TitleSnippet, "<mark>") {
			t.Fatalf("title %q not marked", v.TitleSnippet)
		}
	}
	// the kept search names its translation, and its pages read the translated passages
	page := decode[ResultsPage](t, call(t, h, admin, http.MethodGet, "/api/search/results/"+resp.SearchID+"?list=transcripts", ""), 200)
	if len(page.Translations) != 1 || page.Translations[0].Text != "الصبر" || page.Total != 3 {
		t.Fatalf("results page %+v", page)
	}
	// one model call for the whole search, and none for its repeat
	decode[Response](t, call(t, h, admin, http.MethodPost, "/api/search", `{"q":"Patience","mode":"fts"}`), 200)
	if fake.n() != 1 {
		t.Fatalf("model calls %d, want 1", fake.n())
	}
}

// Roles: a translated query goes through the same library filter as the query; a library
// the caller may not see stays hidden whatever language finds it.
func TestSearch_TranslatedQueryKeepsTheLibraryFilter(t *testing.T) {
	db := translationFixture(t)
	fake := &fakeTranslator{table: map[string]string{"en>ar:patience": "الصبر"}}
	h := router(&Handler{DB: db, Translator: fake})
	limited := &principal.Principal{UserID: userA, Libraries: []string{libA}}
	for _, body := range []string{
		`{"q":"patience","mode":"fts"}`,
		`{"q":"patience","mode":"fts","filters":{"library_id":["` + libB + `"]}}`, // asked for B: not allowed
		`{"q":"patience","mode":"hybrid"}`,
	} {
		resp := decode[Response](t, call(t, h, limited, http.MethodPost, "/api/search", body), 200)
		// the kept set itself holds no hidden video: its totals (and pages) count only
		// what the caller may see, not only the rendered cards
		if resp.TranscriptTotal > 2 || resp.VideosTotal > 2 {
			t.Fatalf("%s: totals %d/%d count a hidden library's video", body, resp.TranscriptTotal, resp.VideosTotal)
		}
		if resp.Facets != nil {
			for _, b := range resp.Facets.Library {
				if b.Value == libB {
					t.Fatalf("%s: the facets count a hidden library", body)
				}
			}
		}
		for _, v := range resp.TranscriptVideos {
			if v.VideoID == "vhidden" || v.LibraryID == libB {
				t.Fatalf("%s: a library the caller cannot see surfaced: %+v", body, v)
			}
		}
		for _, v := range resp.Videos {
			if v.VideoID == "vhidden" {
				t.Fatalf("%s: a hidden library's title surfaced", body)
			}
		}
		for _, hit := range resp.Hits {
			if hit.VideoID == "vhidden" {
				t.Fatalf("%s: a hidden library's passage surfaced", body)
			}
		}
	}
	// the translation did run, and found the allowed Arabic video
	resp := decode[Response](t, call(t, h, limited, http.MethodPost, "/api/search", `{"q":"patience","mode":"fts"}`), 200)
	ids := videoIDs(resp.TranscriptVideos, func(v TranscriptVideo) string { return v.VideoID })
	if strings.Join(ids, ",") != "ven,var" {
		t.Fatalf("limited: %v", ids)
	}
}

// Fail open end to end: a translator that never answers costs the search at most its
// budget, the results are the query's own, and the response says the translation was
// skipped.
func TestSearch_TranslationTimeoutFailsOpen(t *testing.T) {
	db := translationFixture(t)
	fake := &fakeTranslator{delay: 5 * time.Second}
	h := router(&Handler{DB: db, Translator: fake, TranslateBudget: 50 * time.Millisecond})
	start := time.Now()
	resp := decode[Response](t, call(t, h, admin, http.MethodPost, "/api/search", `{"q":"patience","mode":"fts"}`), 200)
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("the search waited %v", took)
	}
	if resp.TranslationSkipped != TranslationTimeout || len(resp.Translations) != 0 {
		t.Fatalf("skipped %q translations %+v", resp.TranslationSkipped, resp.Translations)
	}
	ids := videoIDs(resp.TranscriptVideos, func(v TranscriptVideo) string { return v.VideoID })
	if strings.Join(ids, ",") != "ven" {
		t.Fatalf("the query's own results: %v", ids)
	}
	// semantic mode searches meaning across languages already: no translation
	sem := decode[Response](t, call(t, h, admin, http.MethodPost, "/api/search", `{"q":"patience","mode":"semantic"}`), 200)
	if sem.TranslationSkipped != "" || len(sem.Translations) != 0 || fake.n() != 1 {
		t.Fatalf("semantic: %q %+v, %d calls", sem.TranslationSkipped, sem.Translations, fake.n())
	}
}
