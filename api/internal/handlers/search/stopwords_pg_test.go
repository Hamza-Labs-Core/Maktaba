package search

// A keyword search's stop words carry no weight (stopwords.go), on PostgreSQL 18 with
// pg_textsearch: in a library mostly in Arabic, "how" and "to" are in few documents, and
// BM25 weighed them above "pray". The videos saying the content word, or a form of it, rank
// above those saying only the stop words; a video holding every content word ranks above one
// holding one of them often; and the first videos have their lines counted.

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
)

func TestBM25_StopWordsCarryNoWeight(t *testing.T) {
	db := bm25DB(t)
	n := 700
	next := func() string { n++; return pgUUID(n) }
	add := func(title string, lines ...string) string {
		t.Helper()
		v := next()
		tr := pgVideo(t, db, v, libA, title)
		pgTranscript(t, db, next(), v, tr, true, lines...)
		pgDoc(t, db, v)
		return v
	}
	// the library: mostly Arabic, none of the query's words
	for i := range 12 {
		add(fmt.Sprintf("درس %d", i), "الحمد لله رب العالمين", "قال العلماء في هذا الباب كلاما كثيرا",
			"والعلم نور يهدي به من يشاء")
	}
	// English: "how" and "to", often, no pray
	stopEn := []string{
		add("How to cook rice", "how to cook rice", "how to wash it first", "this is how to do it"),
		add("How to fix a bike", "how to fix a bike", "how to change a tyre", "and how to ride"),
	}
	// "pray" once in a long video, a form Snowball stems as pray (praying), and one it does
	// not (prayers: prayer), found as a word starting with pray (the dictionary's)
	prayEn := []string{
		add("Dawn", "we wake before the sun", "we pray at dawn", "then we read and sit together for a long while"),
		add("Night", "the night is long", "praying alone at home"),
		add("Five", "the prayers are five", "each at its time"),
	}
	// Arabic: كيف (how) and في (in), often, no الصلاة or المسجد
	stopAr := []string{
		add("كيف تطبخ", "كيف تطبخ الأرز في البيت", "كيف تغسله في الماء", "هكذا كيف تفعل ذلك"),
		add("كيف تصلح", "كيف تصلح الدراجة في الشارع", "كيف تغير العجلة"),
	}
	// الصيام alone, often; الصيام and المسجد each once, on lines of their own; forms of each
	// the stemmer joins (وصيامه, صيامكم: صيام; بالمسجد, مسجدنا: مسجد)
	arOne := add("الصيام", "الصيام الصيام", "فضل الصيام", "الصيام جنة", "آداب الصيام")
	arBoth := add("درس رمضان", "تكلمنا عن الصيام طويلا", "ثم جلسنا", "وخرجنا من المسجد")
	arForms := add("في الحي", "وصيامه بالمسجد", "صيامكم في مسجدنا")
	// the libraries' dictionary, as the keyword_index stage counts it (story 49.8)
	if _, err := db.Exec(`INSERT INTO search_terms (library_id, term, shown, df) VALUES
		($1, 'pray', 'pray', 1), ($1, 'prayers', 'prayers', 1), ($1, 'praying', 'praying', 1)`, libA); err != nil {
		t.Fatal(err)
	}
	buildIndexes(t, db)

	h := &Handler{DB: db}
	srv := router(h)
	limited := &principal.Principal{UserID: userA, Libraries: []string{libA}}
	search := func(q string) []TranscriptVideo {
		t.Helper()
		return decode[Response](t, call(t, srv, limited, http.MethodPost, "/api/search",
			`{"q":"`+q+`","mode":"fts","view":"list"}`), 200).TranscriptVideos
	}
	pos := func(got []TranscriptVideo, id string) int { return indexOf(order(got), id) }
	// below reports whether every video of first ranks above every video of then (one of
	// then absent counts as below)
	below := func(q string, got []TranscriptVideo, first, then []string) {
		t.Helper()
		for _, a := range first {
			if pos(got, a) < 0 {
				t.Fatalf("%s: %v lacks %s, which says the content word", q, order(got), a)
			}
			for _, b := range then {
				if p := pos(got, b); p >= 0 && p < pos(got, a) {
					t.Fatalf("%s: %v ranks %s (stop words only) above %s (the content word)", q, order(got), b, a)
				}
			}
		}
	}

	got := search("how to pray")
	below("how to pray", got, prayEn, stopEn)
	// each video saying pray or a form of it, ranked by its document, has its lines counted
	// (the page's own count, by the same words)
	for _, v := range got[:len(prayEn)] {
		if v.Matches == 0 || len(v.Passages) == 0 {
			t.Fatalf("how to pray: %s has %d matches, %d passages", v.VideoID, v.Matches, len(v.Passages))
		}
	}

	got = search("كيف الصيام في المسجد")
	below("كيف الصيام في المسجد", got, []string{arBoth, arForms, arOne}, stopAr)
	// every content word (or a form of it) above one of them said often
	if pos(got, arBoth) > pos(got, arOne) || pos(got, arForms) > pos(got, arOne) {
		t.Fatalf("كيف الصيام في المسجد: %v, want %s and %s (both words) above %s (الصيام often)", order(got), arBoth, arForms, arOne)
	}
	for _, v := range got[:2] {
		if v.Matches == 0 {
			t.Fatalf("كيف الصيام في المسجد: %s has no lines counted", v.VideoID)
		}
	}

	// a query of stop words only still finds the videos saying them
	for q, want := range map[string][]string{"how to": stopEn, "كيف": stopAr} {
		got := search(q)
		for _, v := range want {
			if pos(got, v) < 0 {
				t.Fatalf("%s: %v lacks %s", q, order(got), v)
			}
		}
	}
}

// bm25Covered finds, in the documents' text, a word a video's legs left out (a common word,
// past its legs' depth): by a word starting with its stem in English, by its stem inside the
// words in Arabic.
func TestBM25_CoveredAsksTheText(t *testing.T) {
	db := bm25DB(t)
	va, vb := pgUUID(801), pgUUID(802)
	tr := pgVideo(t, db, va, libA, "one")
	pgTranscript(t, db, pgUUID(811), va, tr, true, "the prayers of the night", "وخرجنا بالمسجد")
	tr = pgVideo(t, db, vb, libA, "two")
	pgTranscript(t, db, pgUUID(812), vb, tr, true, "nothing of either word here", "كلام آخر")
	pgDoc(t, db, va)
	pgDoc(t, db, vb)
	h := &Handler{DB: db}
	terms := []string{"night", "praying", "المسجد"}
	by := map[string]*bm25Scored{va: {s: 2, terms: 1}, vb: {s: 1, terms: 1}}
	h.bm25Covered(context.Background(), terms, 0b110, []string{va, vb}, by)
	if by[va].terms != 0b111 {
		t.Fatalf("%s holds praying (prayers) and المسجد (بالمسجد): terms %03b", va, by[va].terms)
	}
	if by[vb].terms != 0b001 {
		t.Fatalf("%s holds neither: terms %03b", vb, by[vb].terms)
	}
}
