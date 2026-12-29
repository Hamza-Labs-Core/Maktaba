package search

// Keyword search by video (Epic 49, story 49.7): BM25 over each video's search document
// (video_search_docs, stories 49.5 and 49.6) instead of ranking matching lines.
//
// A video's score is its BM25 score on the exact index (maktaba_search: the text as typed,
// normalised) counted twice, plus its score on the stemmed index (maktaba_stem: the word's
// other forms), so the word as typed ranks first and its forms follow. The library, the
// language and an account's limits filter the videos in the same query. For the top
// bm25PhraseTop videos, a query of more than one word that a line of the video's
// transcript says as a phrase (phraseto_tsquery on the lines' search_tsv) lifts the
// video above those whose words are scattered. A video's matching lines are counted, and
// its passages picked and marked, for the page shown only, matched as the ranking matched
// them: normalised, then by the word's forms (normalisedLines, savedVideo.L).
//
// The BM25 path is used once both indexes are valid (searchindex.Ready, on Postgres
// with pg_textsearch). Until then, and on SQLite, keyword search ranks the matching lines
// as before (runFTSVideos). While story 49.6's backfill runs, the videos with an active
// transcript and no document yet are found by their lines and fused in.

import (
	"context"
	"fmt"
	"math"
	"math/bits"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lib/pq"
	"golang.org/x/text/unicode/norm"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/safego"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/searchindex"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/searchterms"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/textnorm"
)

const (
	// bm25ExactWeight weighs the exact index's score against the stemmed one's
	bm25ExactWeight = 2.0
	// bm25PhraseTop is how many of the best videos a phrase is looked for in
	bm25PhraseTop = 100
	// bm25DocPhraseTop is how many of them the phrase is looked for in their documents'
	// normalised text, when their lines do not say it as written (a regular expression over
	// the whole document: the first ones, where a misspelt sentence's own video is)
	bm25DocPhraseTop = 30
	// bm25TopK and bm25StemTopK are how many videos each index gives: rules.search.max_videos'
	// 500. Each row's score is the one its index scan worked out (bm25LegSQL), so the depth
	// costs little: 500 rows of 5,000-word documents in about 2 ms. (Scored again from its
	// text, a row cost 0.15 to 1.8 ms by its length, and the lists were 100 and 50.)
	bm25TopK     = 500
	bm25StemTopK = 500
	// bm25StateTTL is how long the indexes' readiness and the backfill's state are kept
	bm25StateTTL = time.Minute
	// bm25StateRetry is how long a state that could not be read is kept (the line path
	// meanwhile), and bm25StateProbe how long reading it may take
	bm25StateRetry = 5 * time.Second
	bm25StateProbe = 2 * time.Second
	// bm25MissingAsk is how long the backfill's state may take when no search waits for it
	bm25MissingAsk = 2 * time.Minute
	// phraseBudget bounds the phrase boost's query: past it the list keeps its BM25 order
	// (a phrase of common words over a large library's lines), and the query its 50 ms
	phraseBudget = 20 * time.Millisecond
	// bm25TermsMax is the most content words scored one by one (two legs each, at once); a
	// longer query is scored whole, its stop words dropped
	bm25TermsMax = 4
	// bm25CoverBudget bounds asking the documents' text for a common word (bm25Covered), and
	// bm25CoverTop is how many of the best videos lacking it are asked
	bm25CoverBudget = 40 * time.Millisecond
	bm25CoverTop    = 200
	// bm25PrefixMin is the shortest word, in letters, whose longer words count as its forms
	// (termForms; the page's lines: lexemeIn), bm25FormsMax how many of them a word asks for,
	// and bm25FormsBudget how long the dictionary may take
	bm25PrefixMin   = 4
	bm25FormsMax    = 8
	bm25FormsBudget = 50 * time.Millisecond
)

// passageBudget bounds the page's normalised lines (normalisedLines): past it the page
// shows the line path's passages and counts (a variable: a test runs past it)
var passageBudget = 60 * time.Millisecond

// bm25State is what the handler knows of the BM25 path, refreshed every bm25StateTTL.
type bm25State struct {
	mu      sync.Mutex
	at      time.Time
	ttl     time.Duration
	ready   bool // both indexes valid
	missing bool // a video with an active transcript has no document yet
	asking  bool // bm25AskMissing is running
}

// bm25MissingSQL is whether a video with an active transcript has no search document.
const bm25MissingSQL = `SELECT EXISTS (
	SELECT 1 FROM transcripts t
	 WHERE t.is_active
	   AND NOT EXISTS (SELECT 1 FROM video_search_docs d WHERE d.video_id = t.video_id))`

// bm25AskMissing asks bm25MissingSQL with time to answer, one at a time; its answer stands for
// bm25StateTTL.
func (h *Handler) bm25AskMissing() {
	ctx, cancel := context.WithTimeout(context.Background(), bm25MissingAsk)
	defer cancel()
	var missing bool
	err := h.DB.QueryRowContext(ctx, bm25MissingSQL).Scan(&missing)
	st := &h.bm25
	st.mu.Lock()
	defer st.mu.Unlock()
	st.asking = false
	if err == nil {
		st.missing = missing
		if st.ready {
			st.at, st.ttl = time.Now(), bm25StateTTL
		}
	}
}

func (h *Handler) bm25Now(ctx context.Context) (ready, missing bool) {
	if h.DB == nil || isSQLite(h.DB) {
		return false, false
	}
	st := &h.bm25
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.at.IsZero() && time.Since(st.at) < st.ttl {
		return st.ready, st.missing
	}
	// its own deadline: a request the client gave up on is no reason to drop every search
	// to the line path for a minute
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), max(h.StateProbe, bm25StateProbe))
	defer cancel()
	st.ttl = bm25StateTTL
	ready, err := searchindex.Ready(pctx, h.DB)
	if err != nil {
		ready, st.ttl = false, bm25StateRetry
	}
	missing = st.missing // not asked while the indexes are not ready: what was known stands
	if ready {
		// not known in time: what was known before stands (none missing at first). A home of
		// 150 000 videos takes a second to answer this, and past the probe's time a search
		// that assumed one missing read every transcript's lines beside the index: 25 s. It
		// is asked again with no search waiting, so a video lacking its document is found.
		was := st.missing
		if st.asking { // its answer is on the way: never the same query beside it
			st.ready, st.at, st.ttl = ready, time.Now(), bm25StateRetry
			return ready, was
		}
		if err := h.DB.QueryRowContext(pctx, bm25MissingSQL).Scan(&missing); err != nil {
			missing, st.ttl = was, bm25StateRetry
			if !st.asking {
				st.asking = true
				go h.bm25AskMissing()
			}
		}
	}
	st.ready, st.missing, st.at = ready, missing, time.Now()
	return ready, missing
}

// keywordVideos is the keyword leg of a search: BM25 by video when the indexes are
// ready, the matching lines otherwise.
func (h *Handler) keywordVideos(ctx context.Context, q string, limit int, f Filters) ([]savedVideo, error) {
	ready, missing := h.bm25Now(ctx)
	if !ready {
		return h.runFTSVideos(ctx, q, limit, f)
	}
	vs, err := h.runBM25Videos(ctx, h.withoutConjunctions(ctx, q, f.LibraryID), limit, f)
	if err != nil {
		return nil, err
	}
	if !missing {
		return vs, nil
	}
	lines, err := h.runFTSVideosWhere(ctx, q, limit, f,
		`NOT EXISTS (SELECT 1 FROM video_search_docs d WHERE d.video_id = t.video_id)`)
	if err != nil {
		return nil, err
	}
	return fuseKeyword(vs, lines, limit), nil
}

// bm25LegSQL is one index's query and its arguments: col is the document's column the
// index is on (slot 0234), fn the function that normalises the query as col was.
func bm25LegSQL(ctx context.Context, q string, limit int, f Filters, index, col, fn string) (string, []any) {
	return bm25LegSQLScored(ctx, q, limit, f, index, col, fn, false)
}

// bm25LegSQLScored is bm25LegSQL; scored selects the score worked out from each row's text
// (the operator itself), for a plan that is no BM25 index scan (bm25Leg).
func bm25LegSQLScored(ctx context.Context, q string, limit int, f Filters, index, col, fn string, scored bool) (string, []any) {
	args := []any{q}
	score := `d.` + col + ` OPERATOR(textsearch.<@>) textsearch.to_bm25query(public.` + fn + `($1), '` + index + `')`
	where := append([]string{"true"}, whereVideos(f, &args)...)
	where = append(where, limitWhere(ctx)...)
	args = append(args, limit)
	// the score is the one the index scan worked out (bm25_get_current_score), and the ORDER
	// BY is the operator alone, not in the select list: pg_textsearch's planner hook then
	// gives each row the scan's score instead of scoring its whole document again (1.8 ms
	// a row for a 5,000-word document: 180 ms a search on the home). The hook finds its
	// objects on the session's search_path: the bundle puts the extension's schema on the
	// app role's (pgbundle.textsearchSQL). Without it the order and the scores are the same,
	// only slower. A plan with no BM25 index scan has no score to give: bm25Leg checks.
	if scored {
		// ORDER BY the alias: the select list's score (one evaluation a row)
		return `
		SELECT d.video_id::text, ` + score + ` AS score
		  FROM video_search_docs d
		  JOIN videos v ON v.id = d.video_id AND v.deleted_at IS NULL
		 WHERE ` + strings.Join(where, " AND ") + `
		 ORDER BY score
		 LIMIT $` + strconv.Itoa(len(args)), args
	}
	return `
		SELECT d.video_id::text, textsearch.bm25_get_current_score() AS score
		  FROM video_search_docs d
		  JOIN videos v ON v.id = d.video_id AND v.deleted_at IS NULL
		 WHERE ` + strings.Join(where, " AND ") + `
		 ORDER BY ` + score + `
		 LIMIT $` + strconv.Itoa(len(args)), args
}

// bm25Leg is one index's top videos: (video id, score), best first.
func (h *Handler) bm25Leg(ctx context.Context, q string, limit int, f Filters, index, col, fn string) ([]savedVideo, error) {
	out, ends, err := h.bm25LegRun(ctx, q, limit, f, index, col, fn, false)
	if err != nil || len(ends) == 0 {
		return out, err
	}
	// the scores are the index scan's only when the plan has one: bm25_get_current_score is
	// the last score of the connection's last BM25 index scan, whatever query ran it (the
	// extension never clears it), so a plan without one (a table, or a library's rows, few
	// enough to read whole and sort) gives every row one score, another search's. The first
	// and last rows' scores are worked out from their text and compared (two documents, a
	// few ms at most); when they differ, or the check cannot be made, the leg asks again
	// with each row's score worked out
	ok, why := h.bm25ScoresAre(ctx, q, index, col, fn, ends)
	if ok {
		return out, nil
	}
	h.log().InfoContext(ctx, "search: BM25 scores worked out from the text", "event", "search_bm25_rescored", "index", index, "why", why)
	out, _, err = h.bm25LegRun(ctx, q, limit, f, index, col, fn, true)
	return out, err
}

// bm25ScoresAre reports whether each of rows (a leg's rows, scores as the query returned
// them) has the score the operator works out for its video's document, within 1e-3 of it: a
// score of another search is another document's, far from it, and a write between the two
// statements moves every score by about one part in the library's size. why says what
// differed.
func (h *Handler) bm25ScoresAre(ctx context.Context, q, index, col, fn string, rows []savedVideo) (bool, string) {
	args := []any{q}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.V
	}
	got, err := h.DB.QueryContext(ctx, `SELECT d.video_id::text, d.`+col+` OPERATOR(textsearch.<@>) textsearch.to_bm25query(public.`+fn+`($1), '`+index+`')
		  FROM video_search_docs d WHERE d.video_id IN (`+placeholders(ids, &args)+`)`, args...)
	if err != nil {
		return false, "the check failed: " + err.Error()
	}
	defer got.Close()
	want := map[string]float64{}
	for got.Next() {
		var id string
		var sc float64
		if err := got.Scan(&id, &sc); err != nil {
			return false, "the check failed: " + err.Error()
		}
		want[id] = sc
	}
	if err := got.Err(); err != nil {
		return false, "the check failed: " + err.Error()
	}
	for _, r := range rows {
		w, ok := want[r.V]
		if !ok {
			return false, "a row's document is gone"
		}
		if math.Abs(r.S-w) > 1e-9+1e-3*math.Abs(w) {
			return false, fmt.Sprintf("a row's score %v, its document's %v", r.S, w)
		}
	}
	return true, ""
}

// bm25LegRun runs one leg; ends are its first and last rows as returned (none, one or two),
// the ones bm25Leg checks the scores by.
func (h *Handler) bm25LegRun(ctx context.Context, q string, limit int, f Filters, index, col, fn string, scored bool) (out []savedVideo, ends []savedVideo, err error) {
	sqlText, args := bm25LegSQLScored(ctx, q, limit, f, index, col, fn, scored)
	rows, err := h.DB.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("bm25 %s: %w", index, err)
	}
	defer rows.Close()
	var last savedVideo
	n := 0
	for rows.Next() {
		var v savedVideo
		if err := rows.Scan(&v.V, &v.S); err != nil {
			return nil, nil, err
		}
		if n == 0 {
			ends = append(ends, v)
		}
		last = v
		n++
		v.S = -v.S   // <@> is a distance: the BM25 score negated
		if v.S > 0 { // a document none of whose words is the query's
			out = append(out, v)
		}
	}
	if n > 1 {
		ends = append(ends, last)
	}
	return out, ends, rows.Err()
}

// runBM25Videos ranks the videos by their documents (see the file's words), on the query's
// content words (contentWords: its stop words carry no weight). With two content words or
// more each is scored on its own, and a video holding more of them ranks above one holding
// fewer (bm25ByTerm); the phrase boost still looks for the query as typed.
func (h *Handler) runBM25Videos(ctx context.Context, q string, limit int, f Filters) ([]savedVideo, error) {
	var out []savedVideo
	var err error
	terms := contentWords(q)
	if len(terms) >= 2 && len(terms) <= bm25TermsMax {
		out, err = h.bm25ByTerm(ctx, terms, h.termForms(ctx, terms, f.LibraryID), limit, f)
	} else {
		cq := contentQuery(q)
		if len(terms) == 1 {
			cq = h.termForms(ctx, terms, f.LibraryID)[0]
		}
		out, err = h.bm25Legs(ctx, cq, limit, f)
	}
	if err != nil {
		return nil, err
	}
	if len(out) > limit {
		out = out[:limit]
	}
	if err := h.phraseBoost(ctx, q, out); err != nil {
		return nil, err
	}
	return out, nil
}

// bm25Scored is one video's score over both indexes, and the query words its document holds.
type bm25Scored struct {
	s     float64
	terms uint64 // bit i: the i-th content word
}

// bm25Pair runs one query on both indexes at once: the exact leg's rows and the stemmed one's.
func (h *Handler) bm25Pair(ctx context.Context, q string, limit int, f Filters) (exact, stem []savedVideo, err error) {
	var (
		wg     sync.WaitGroup
		e1, e2 error
	)
	leg, stemLeg := min(limit, bm25TopK), min(limit, bm25StemTopK)
	wg.Add(2)
	go func() {
		defer wg.Done()
		defer safego.Recover(nil, "search_bm25_exact")
		e1 = errSearchPanicked
		exact, e1 = h.bm25Leg(ctx, q, leg, f, "video_search_docs_bm25_text", "search_text", "maktaba_normalize")
	}()
	go func() {
		defer wg.Done()
		defer safego.Recover(nil, "search_bm25_stem")
		e2 = errSearchPanicked
		stem, e2 = h.bm25Leg(ctx, q, stemLeg, f, "video_search_docs_bm25_stem_text", "stem_text", "maktaba_stem_prepare")
	}()
	wg.Wait()
	if e1 != nil {
		return nil, nil, e1
	}
	if e2 != nil {
		return nil, nil, e2
	}
	return exact, stem, nil
}

// bm25Legs is q's videos by their exact score counted bm25ExactWeight times plus their
// stemmed one, best first.
func (h *Handler) bm25Legs(ctx context.Context, q string, limit int, f Filters) ([]savedVideo, error) {
	exact, stem, err := h.bm25Pair(ctx, q, limit, f)
	if err != nil {
		return nil, err
	}
	by := map[string]*bm25Scored{}
	var order []string
	add := func(vs []savedVideo, w float64) {
		for _, v := range vs {
			s, ok := by[v.V]
			if !ok {
				s = &bm25Scored{}
				by[v.V] = s
				order = append(order, v.V)
			}
			s.s += w * v.S
		}
	}
	add(exact, bm25ExactWeight)
	add(stem, 1)
	return bm25Ranked(order, by, 0), nil
}

// bm25ByTerm ranks the videos holding the content words: by how many of the words their
// documents hold (each word as typed or in another form: pray, prayer, praying; الصلاة,
// صلاته), then by the sum of each word's score, the exact one counted bm25ExactWeight
// times. BM25 is a sum over the query's words, so the sum is the score the whole query
// would have.
//
// Each word's legs give its bm25TopK best videos. A word in more documents than that (a
// common word: its stemmed leg full) may be in a video none of its legs gave; for the
// videos that lack only such words, the documents' text is asked (bm25Covered).
// forms are the words each term's legs ask for (termForms: the term and the dictionary's
// words starting with it); the text check asks for the term as typed.
func (h *Handler) bm25ByTerm(ctx context.Context, terms, forms []string, limit int, f Filters) ([]savedVideo, error) {
	type legs struct{ exact, stem []savedVideo }
	got := make([]legs, len(terms))
	errs := make([]error, len(terms))
	var wg sync.WaitGroup
	for i := range terms {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safego.Recover(nil, "search_bm25_term")
			errs[i] = errSearchPanicked
			got[i].exact, got[i].stem, errs[i] = h.bm25Pair(ctx, forms[i], limit, f)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	by := map[string]*bm25Scored{}
	var order []string
	var partial uint64 // bit i: the i-th word's legs may have left out a video holding it
	for i, g := range got {
		bit := uint64(1) << i
		if len(g.stem) >= min(limit, bm25StemTopK) || len(g.exact) >= min(limit, bm25TopK) {
			partial |= bit
		}
		for _, l := range []struct {
			vs []savedVideo
			w  float64
		}{{g.exact, bm25ExactWeight}, {g.stem, 1}} {
			for _, v := range l.vs {
				s, ok := by[v.V]
				if !ok {
					s = &bm25Scored{}
					by[v.V] = s
					order = append(order, v.V)
				}
				s.s += l.w * v.S
				s.terms |= bit
			}
		}
	}
	all := uint64(1)<<len(terms) - 1
	if partial != 0 {
		h.bm25Covered(ctx, terms, partial, order, by)
	}
	return bm25Ranked(order, by, all), nil
}

// termForms is, for each of the query's words, the word with the libraries' dictionary words
// (search_terms) that start with it, the bm25FormsMax most common, joined by spaces: "pray"
// asks for pray, prayer, prayers and praying (Snowball stems prayer as prayer, not pray). A
// word shorter than bm25PrefixMin letters asks for itself (art is no prefix of article). On
// an error, or past bm25FormsBudget, each word asks for itself.
func (h *Handler) termForms(ctx context.Context, terms, libs []string) []string {
	out := append([]string(nil), terms...)
	var keys []string
	idx := map[string][]int{}
	for i, t := range terms {
		k := searchterms.Key(strings.TrimFunc(t, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }))
		if utf8.RuneCountInString(k) < bm25PrefixMin {
			continue
		}
		if _, ok := idx[k]; !ok {
			keys = append(keys, k)
		}
		idx[k] = append(idx[k], i)
	}
	if len(keys) == 0 {
		return out
	}
	pctx, cancel := context.WithTimeout(ctx, bm25FormsBudget)
	defer cancel()
	// the words starting with the key: those from it up to it followed by the last code point,
	// in byte order (text_pattern_ops' operators, search_terms_term_prefix's: a LIKE pattern of
	// each row's key is no index condition, and read the dictionary whole, 10 s on the home)
	args := []any{pq.Array(keys)}
	rows, err := h.DB.QueryContext(pctx, `
		SELECT k.key, f.term FROM unnest($1::text[]) AS k(key)
		CROSS JOIN LATERAL (
			SELECT term FROM search_terms
			 WHERE term ~>=~ k.key AND term ~<~ (k.key || U&'\+10FFFF') AND term <> k.key
			   AND `+libraryWhere("library_id", libs, &args)+`
			 GROUP BY term ORDER BY sum(df) DESC, term LIMIT `+strconv.Itoa(bm25FormsMax)+`) f`, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	more := map[string][]string{}
	for rows.Next() {
		var k, term string
		if err := rows.Scan(&k, &term); err != nil {
			return out
		}
		more[k] = append(more[k], term)
	}
	if rows.Err() != nil {
		return out
	}
	for k, is := range idx {
		for _, i := range is {
			if len(more[k]) > 0 {
				out[i] = terms[i] + " " + strings.Join(more[k], " ")
			}
		}
	}
	return out
}

// bm25Covered asks the documents' text, within bm25CoverBudget, which of the best
// bm25CoverTop videos lacking a word of partial hold it after all: a word of the Arabic script
// by its stem (maktaba_tsv_stem) inside the document's stem_text, another by a word starting
// with its stem (pray: prayer, praying) in its search_text. Past the budget, or on an
// error, the words the legs gave stand.
func (h *Handler) bm25Covered(ctx context.Context, terms []string, partial uint64, order []string, by map[string]*bm25Scored) {
	cands := append([]string(nil), order...)
	sort.SliceStable(cands, func(i, j int) bool { return by[cands[i]].s > by[cands[j]].s })
	pctx, cancel := context.WithTimeout(ctx, bm25CoverBudget)
	defer cancel()
	for i, t := range terms {
		bit := uint64(1) << i
		if partial&bit == 0 {
			continue
		}
		var ids []string
		for _, id := range cands {
			if s := by[id]; s.terms&bit == 0 && s.terms != 0 {
				ids = append(ids, id)
				if len(ids) == bm25CoverTop {
					break
				}
			}
		}
		if len(ids) == 0 {
			continue
		}
		args := []any{t}
		rows, err := h.DB.QueryContext(pctx, `
			WITH w AS (SELECT public.maktaba_normalize(lower($1)) AS word,
			                  (tsvector_to_array(public.maktaba_tsv_stem($1)))[1] AS stem)
			SELECT d.video_id::text FROM video_search_docs d, w
			 WHERE d.video_id IN (`+placeholders(ids, &args)+`)
			   AND CASE WHEN w.word ~ '[ء-ي]'
			            THEN strpos(d.stem_text, coalesce(w.stem, w.word)) > 0
			            ELSE d.search_text ~* ('\m' || regexp_replace(
			                     CASE WHEN w.stem IS NOT NULL AND left(w.word, length(w.stem)) = w.stem
			                          THEN w.stem ELSE w.word END,
			                     '([^[:alnum:]])', '\\\1', 'g')) END`, args...)
		if err != nil {
			if pctx.Err() == nil && ctx.Err() == nil {
				h.log().InfoContext(ctx, "search: a word's documents not asked", "event", "search_bm25_cover_failed", "err", err.Error())
			}
			return
		}
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				if s := by[id]; s != nil {
					s.terms |= bit
				}
			}
		}
		_ = rows.Close()
		if pctx.Err() != nil {
			return
		}
	}
}

// bm25Ranked is the videos best first: by how many of all's words they hold, then by score.
// Each one's S is its score above every video holding fewer words (the word count's tier
// over the best score), so an order by S (the phrase boost, the fusion) keeps it.
func bm25Ranked(order []string, by map[string]*bm25Scored, all uint64) []savedVideo {
	tier := func(s *bm25Scored) int { return bits.OnesCount64(s.terms & all) }
	span := 0.0
	for _, id := range order {
		span = max(span, by[id].s)
	}
	span++
	out := make([]savedVideo, 0, len(order))
	for _, id := range order {
		s := by[id]
		out = append(out, savedVideo{V: id, S: s.s + float64(tier(s))*span, L: true})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].S != out[j].S {
			return out[i].S > out[j].S
		}
		return out[i].V < out[j].V
	})
	return out
}

// phraseBoost lifts, among the first bm25PhraseTop videos, those a line of whose active
// transcript says the query's words together (a query of one word has no phrase): each
// gains the best score of the list, so it ranks above every video without the phrase and
// in its BM25 order among those with it.
func (h *Handler) phraseBoost(ctx context.Context, q string, vs []savedVideo) error {
	if len(strings.Fields(q)) < 2 || len(vs) == 0 {
		return nil
	}
	top := vs
	if len(top) > bm25PhraseTop {
		top = top[:bm25PhraseTop]
	}
	ids := make([]string, len(top))
	for i, v := range top {
		ids[i] = v.V
	}
	args := []any{q}
	pctx, cancel := context.WithTimeout(ctx, phraseBudget)
	defer cancel()
	rows, err := h.DB.QueryContext(pctx, `
		SELECT DISTINCT t.video_id::text FROM transcripts t
		  JOIN transcript_segments s ON s.transcript_id = t.id
		 WHERE t.is_active AND t.video_id IN (`+placeholders(ids, &args)+`)
		   AND s.search_tsv @@ phraseto_tsquery('maktaba_search', $1)`, args...)
	if err != nil {
		if pctx.Err() != nil && ctx.Err() == nil {
			h.phraseAbandoned.Add(1)
			return nil // over its budget: the BM25 order stands
		}
		return fmt.Errorf("phrase: %w", err)
	}
	defer rows.Close()
	phrase := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		phrase[id] = true
	}
	if err := rows.Err(); err != nil {
		if pctx.Err() != nil && ctx.Err() == nil {
			h.phraseAbandoned.Add(1)
			return nil // over its budget while reading: the BM25 order stands
		}
		return err
	}
	// story 49.9: the lines' search_tsv is not normalised (49.4 left the 23 M lines as they
	// were), so a query spelled otherwise than its line (اسلام for إسلام, harakat in the line)
	// says no phrase there. The documents' search_text is the same lines normalised: the
	// videos left are looked for there, the words together within one line.
	var rest []string
	for _, v := range top {
		if !phrase[v.V] && len(rest) < bm25DocPhraseTop {
			rest = append(rest, v.V)
		}
	}
	if pat := phrasePattern(q); pat != "" && len(rest) > 0 {
		// a document an hour long is some 200 KB: strpos of the query's longest Arabic word
		// (a memory search, no copy) passes over the documents that cannot hold the phrase
		// before the regular expression reads one; ~* folds ASCII case as lower() would,
		// without copying the text
		dargs := []any{pat, phraseProbe(q)}
		drows, err := h.DB.QueryContext(pctx, `SELECT d.video_id::text FROM video_search_docs d
			 WHERE d.video_id IN (`+placeholders(rest, &dargs)+`)
			   AND ($2 = '' OR strpos(d.search_text, $2) > 0) AND d.search_text ~* $1`, dargs...)
		if err != nil {
			if pctx.Err() != nil && ctx.Err() == nil {
				h.phraseAbandoned.Add(1)
				return nil
			}
			return fmt.Errorf("phrase (documents): %w", err)
		}
		for drows.Next() {
			var id string
			if err := drows.Scan(&id); err != nil {
				_ = drows.Close()
				return err
			}
			phrase[id] = true
		}
		if err := drows.Close(); err != nil {
			return err
		}
		if err := drows.Err(); err != nil {
			if pctx.Err() != nil && ctx.Err() == nil {
				h.phraseAbandoned.Add(1)
				return nil
			}
			return err
		}
	}
	if len(phrase) == 0 {
		return nil
	}
	lift := vs[0].S
	for i := range top {
		if phrase[vs[i].V] {
			vs[i].S += lift
		}
	}
	sort.SliceStable(vs, func(i, j int) bool { return vs[i].S > vs[j].S })
	return nil
}

// fuseKeyword merges the BM25 videos with the videos found by their lines that have no
// document yet (story 49.6's backfill running): each scores 1/(60+rank) in its list, a
// video found by its lines half a place lower.
func fuseKeyword(bm25, lines []savedVideo, limit int) []savedVideo {
	const k = 60
	type scored struct {
		v savedVideo
		r float64
	}
	var all []scored
	for i, v := range bm25 {
		all = append(all, scored{v, 1 / float64(k+i+1)})
	}
	// half a place behind the BM25 video of the same rank: a tie goes to the document
	for i, v := range lines {
		all = append(all, scored{v, 1 / (float64(k+i+1) + 0.5)})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].r > all[j].r })
	out := make([]savedVideo, 0, len(all))
	for _, s := range all {
		v := s.v
		v.S = s.r
		out = append(out, v)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// normalisedLines reads the videos' matching lines the way the BM25 ranking matches
// (story 49.7): normalised (slot 0231's folding, api/internal/textnorm: إسلام is اسلام,
// هدى هدي, مدرسة مدرسه) or, failing that, by the word's other forms (maktaba_stem). For
// each video it returns the best perVideo lines and how many lines match, and for each line
// returned the line's words that matched, to mark (as they are written).
//
// No index holds the normalised lines, and working maktaba_tsv out line by line in SQL
// costs about 40 µs a line (a page of 20 videos is some 6,000 lines). So the lines are read
// once and matched here: a line whose normalised words hold every one of the query's exact
// lexemes matches (the exact configuration is simple: its lexemes are the normalised,
// lowercased words). Only the lines that fail that and yet contain every stemmed lexeme are
// asked of Postgres's stemmer. All of it runs within passageBudget. Past it, ok is false
// and the caller keeps the line path's passages.
func (h *Handler) normalisedLines(ctx context.Context, q string, videoIDs []string, perVideo int) (
	hits map[string][]Hit, counts map[string]int, marks map[int64][]string, ok bool, err error) {
	hits, counts, marks = map[string][]Hit{}, map[string]int{}, map[int64][]string{}
	if len(videoIDs) == 0 {
		return hits, counts, marks, true, nil
	}
	pctx, cancel := context.WithTimeout(ctx, passageBudget)
	defer cancel()
	late := func(err error) (map[string][]Hit, map[string]int, map[int64][]string, bool, error) {
		if passageBudgetExpired(ctx, pctx) {
			return nil, nil, nil, false, nil // over the budget: the line path's passages
		}
		return nil, nil, nil, false, fmt.Errorf("normalised lines: %w", err)
	}
	// websearch's operators (a quoted phrase, -word, OR) are not a list of words: such a
	// query keeps the line path's passages
	if queryHasOperators(q) {
		return nil, nil, nil, false, nil
	}
	var exact, stems []string
	if err := h.DB.QueryRowContext(pctx, `SELECT tsvector_to_array(public.maktaba_tsv($1)),
		tsvector_to_array(public.maktaba_tsv_stem($1))`, q).Scan(pq.Array(&exact), pq.Array(&stems)); err != nil {
		return late(err)
	}
	if len(exact) == 0 && len(stems) == 0 {
		return hits, counts, marks, true, nil
	}
	loose := looseStems(stems)
	// a query with a content word: a line saying any of its words is one of the video's
	// matches (its document was ranked by each word anywhere in it); one of stop words only:
	// a line saying every word
	anyWord := !stopOnly(q)
	contains := func(s string, lexemes []string) bool {
		if anyWord {
			return containsAny(s, lexemes)
		}
		return containsAll(s, lexemes)
	}
	has := func(words, lexemes []string) (n, d int) {
		if anyWord {
			return hasAny(words, lexemes)
		}
		n = hasAll(words, lexemes)
		if n > 0 {
			d = len(lexemes)
		}
		return n, d
	}
	args := []any{}
	rows, err := h.DB.QueryContext(pctx, `
		SELECT s.id, t.video_id::text, s.start_sec, s.end_sec, s.text
		  FROM transcripts t JOIN transcript_segments s ON s.transcript_id = t.id
		 WHERE t.is_active AND t.video_id IN (`+placeholders(videoIDs, &args)+`)
		 ORDER BY t.video_id, s.seq`, args...) // in order: maybeCap keeps the earliest lines
	if err != nil {
		return late(err)
	}
	type line struct {
		hit   Hit
		words []string // its words as written
		norm  []string // the same words, normalised and lowercased
	}
	var matched []line
	var maybe []line // Postgres decides: they hold the query's letters but not its words as split here
	for rows.Next() {
		var l line
		if err := rows.Scan(&l.hit.SegmentID, &l.hit.VideoID, &l.hit.StartSec, &l.hit.EndSec, &l.hit.Snippet); err != nil {
			_ = rows.Close()
			return late(err)
		}
		// most lines say none of it: a substring test on the folded line skips them before
		// any word is split
		folded := foldWord(l.hit.Snippet)
		inExact := len(exact) > 0 && contains(folded, exact)
		if !inExact && (len(loose) == 0 || !contains(folded, loose)) {
			continue
		}
		l.words, l.norm = lineWords(l.hit.Snippet)
		if n, d := has(l.norm, exact); inExact && n > 0 {
			// the more of the query's words a line says, the higher; then the more often
			l.hit.Score = exactLine*float64(d) + float64(n)
			matched = append(matched, l)
		} else {
			// a word with punctuation in it (Qur'an, well-known, 2.0: one lexeme to the
			// parser), or another form of the word
			maybe = append(maybe, l)
		}
	}
	if err := rows.Close(); err != nil {
		return late(err)
	}
	if err := rows.Err(); err != nil {
		return late(err)
	}
	isExact := func(w string) bool {
		for _, e := range exact {
			if lexemeIn(w, e) {
				return true
			}
		}
		return false
	}
	for i := range matched {
		for j, w := range matched[i].norm {
			if isExact(w) {
				marks[matched[i].hit.SegmentID] = append(marks[matched[i].hit.SegmentID], matched[i].words[j])
			}
		}
	}
	// lines for Postgres: within maybeCap (a common word inside others, والله for الله,
	// sends many), and within the budget's rest; past either, the lines matched here stand
	if len(maybe) > maybeCap {
		maybe = maybe[:maybeCap]
	}
	if len(maybe) > 0 {
		ids := make([]int64, len(maybe))
		byID := map[int64]*line{}
		for i := range maybe {
			ids[i] = maybe[i].hit.SegmentID
			byID[ids[i]] = &maybe[i]
		}
		args := []any{q}
		// the line's match: every word (e, st), or, with a content word, any (eo, so)
		e, st := "q.e", "q.st"
		if anyWord {
			e, st = "q.eo", "q.so"
		}
		rows, err := h.DB.QueryContext(pctx, `
			WITH q AS (SELECT public.maktaba_query($1) AS e, public.maktaba_query_stem($1) AS st,
			                  NULLIF(array_to_string(ARRAY(SELECT quote_literal(l)
			                      FROM unnest(tsvector_to_array(public.maktaba_tsv($1))) l), ' | '), '')::tsquery AS eo,
			                  NULLIF(array_to_string(ARRAY(SELECT quote_literal(l)
			                      FROM unnest(tsvector_to_array(public.maktaba_tsv_stem($1))) l), ' | '), '')::tsquery AS so)
			SELECT s.id,
			       CASE WHEN public.maktaba_tsv(s.text) @@ `+e+`
			            THEN `+strconv.Itoa(exactLine)+` + ts_rank(public.maktaba_tsv(s.text), `+e+`)
			            ELSE ts_rank(public.maktaba_tsv_stem(s.text), `+st+`) END,
			       ARRAY(SELECT w FROM regexp_split_to_table(s.text, '\s+') w
			              WHERE w <> '' AND (public.maktaba_tsv(w) @@ q.eo OR public.maktaba_tsv_stem(w) @@ q.so))
			  FROM q, transcript_segments s
			 WHERE s.id IN (`+placeholders(ids, &args)+`)
			   AND (public.maktaba_tsv(s.text) @@ `+e+` OR public.maktaba_tsv_stem(s.text) @@ `+st+`)`, args...)
		if err != nil {
			if !passageBudgetExpired(ctx, pctx) {
				return late(err)
			}
			rows = nil // out of time: the lines matched here stand
		}
		for rows != nil && rows.Next() {
			var id int64
			var score float64
			var words []string
			if err := rows.Scan(&id, &score, pq.Array(&words)); err != nil {
				_ = rows.Close()
				if !passageBudgetExpired(ctx, pctx) {
					return late(err)
				}
				break
			}
			if l := byID[id]; l != nil {
				l.hit.Score = score
				matched = append(matched, *l)
				marks[id] = words
			}
		}
		if rows != nil {
			cerr, rerr := rows.Close(), rows.Err()
			for _, err := range []error{cerr, rerr} {
				if err != nil && !passageBudgetExpired(ctx, pctx) {
					return late(err)
				}
			}
		}
	}
	// each video's lines, best first (the exact ones above the word forms), then in order
	sort.SliceStable(matched, func(i, j int) bool {
		a, b := matched[i].hit, matched[j].hit
		if a.VideoID != b.VideoID {
			return a.VideoID < b.VideoID
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		return a.SegmentID < b.SegmentID
	})
	for _, l := range matched {
		counts[l.hit.VideoID]++
		if len(hits[l.hit.VideoID]) < perVideo {
			hits[l.hit.VideoID] = append(hits[l.hit.VideoID], l.hit)
		} else {
			delete(marks, l.hit.SegmentID)
		}
	}
	return hits, counts, marks, true, nil
}

// passageBudgetExpired distinguishes the passage deadline from cancellation of the search.
func passageBudgetExpired(ctx, pctx context.Context) bool {
	return pctx.Err() != nil && ctx.Err() == nil
}

// maybeCap bounds the lines normalisedLines asks Postgres about. Each costs it some 40 µs
// twice (maktaba_tsv and its stemmed pair): 300 fit in the budget with the rest of it.
var maybeCap = 300

// exactLine lifts a line that says the query's words as typed (normalised) above every
// line that says another form of them (a form's ts_rank stays far below it).
const exactLine = 1000

// queryHasOperators reports whether q uses websearch_to_tsquery's operators: a quoted
// phrase, a word negated with -, or OR between words.
func queryHasOperators(q string) bool {
	if strings.Contains(q, `"`) {
		return true
	}
	for _, w := range strings.Fields(q) {
		// - negates a word it starts (well-known is one word, not a negation)
		if strings.EqualFold(w, "or") || strings.HasPrefix(w, "-") {
			return true
		}
	}
	return false
}

// looseStems are the stems as the line test looks for them: an English stem that Snowball
// ended with an e it added (come from coming, hope from hoping) is looked for without it.
// The test only lets lines through to Postgres's stemmer, which decides.
func looseStems(stems []string) []string {
	out := make([]string, len(stems))
	for i, st := range stems {
		if len(st) > 3 && strings.HasSuffix(st, "e") && st == strings.ToLower(st) && isASCII(st) {
			st = st[:len(st)-1]
		}
		out[i] = st
	}
	return out
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// lineWords splits a line into its words (letters and digits; anything else ends a word,
// as Postgres's text search parser splits) and their normalised, lowercased forms.
func lineWords(s string) (words, norm []string) {
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.Is(unicode.Mn, r) }) {
		words = append(words, w)
		norm = append(norm, foldWord(w))
	}
	return words, norm
}

// foldWord is a word as the exact configuration's lexeme spells it: slot 0231's folding,
// its accents off (the configuration's unaccent: café is cafe), lowercased.
func foldWord(w string) string {
	return foldAccents(textnorm.Normalize(w))
}

// These letters survive canonical decomposition. The replacements are the lowercase
// forms of the corresponding PostgreSQL unaccent.rules entries.
var latinAccentReplacements = strings.NewReplacer("ø", "o", "ł", "l", "æ", "ae", "œ", "oe", "ß", "ss")

func foldAccents(w string) string {
	for _, r := range w {
		if r >= 0x00C0 && (r < 0x0590 || unicode.Is(unicode.Latin, r)) {
			w = norm.NFD.String(w)
			w = strings.Map(func(r rune) rune {
				if unicode.Is(unicode.Mn, r) {
					return -1
				}
				return unicode.ToLower(r)
			}, w)
			return latinAccentReplacements.Replace(norm.NFC.String(w))
		}
	}
	return strings.ToLower(w)
}

// lexemeIn reports whether the line's normalised word w is the query's lexeme l, or one of
// its longer forms: a word starting with it, for a lexeme of bm25PrefixMin letters or more
// (pray: prayer, praying), as the documents were ranked (termForms).
func lexemeIn(w, l string) bool {
	return w == l || (strings.HasPrefix(w, l) && utf8.RuneCountInString(l) >= bm25PrefixMin)
}

// hasAll counts the occurrences of the lexemes in words (lexemeIn) when each lexeme is among
// them, and is 0 otherwise.
func hasAll(words, lexemes []string) int {
	if len(lexemes) == 0 {
		return 0
	}
	n := 0
	for _, l := range lexemes {
		c := 0
		for _, w := range words {
			if lexemeIn(w, l) {
				c++
			}
		}
		if c == 0 {
			return 0
		}
		n += c
	}
	return n
}

// hasAny counts the occurrences of the lexemes in words (lexemeIn), n, and how many of the
// lexemes are among them, d.
func hasAny(words, lexemes []string) (n, d int) {
	for _, l := range lexemes {
		c := 0
		for _, w := range words {
			if lexemeIn(w, l) {
				c++
			}
		}
		if c > 0 {
			n += c
			d++
		}
	}
	return n, d
}

// containsAny reports whether a lexeme is a substring of s.
func containsAny(s string, lexemes []string) bool {
	for _, l := range lexemes {
		if strings.Contains(s, l) {
			return true
		}
	}
	return false
}

// containsAll reports whether every lexeme is a substring of s (a stem is inside each of
// its forms' normalised words).
func containsAll(s string, lexemes []string) bool {
	for _, l := range lexemes {
		if !strings.Contains(s, l) {
			return false
		}
	}
	return true
}

// phraseSep is what lies between two words of a line in a document's search_text: no
// letter or digit (the Arabic letters spelled out: the C locale's [:alnum:] is ASCII), and
// no line break. phraseEdge is what lies before the first word and after the last: the
// same, or a line break.
const (
	phraseSep  = `[^[:alnum:]` + phraseLetters + `\n]`
	phraseEdge = `[^[:alnum:]` + phraseLetters + `]`
	// phraseLetters are the Arabic script's letters: Arabic's, and Persian's and Urdu's
	// (پ چ ژ گ ی ے), not its punctuation (، ؛ ؟)
	phraseLetters = `\u0621-\u064a\u066e-\u06d3\u06fa-\u06ff`
)

// phrasePattern is the regular expression of q's words together in one line of a document's
// search_text, matched without regard to case (~*): the words folded as maktaba_normalize
// folds, in lower case ("" for fewer than two words, or a query with operators).
func phrasePattern(q string) string {
	if queryHasOperators(q) {
		return "" // a quoted phrase, -word or OR: not a phrase of every word
	}
	words := strings.Fields(strings.ToLower(textnorm.Normalize(q)))
	var parts []string
	for _, w := range words {
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if w != "" {
			parts = append(parts, regexp.QuoteMeta(w))
		}
	}
	if len(parts) < 2 {
		return ""
	}
	return `(^|` + phraseEdge + `)` + strings.Join(parts, phraseSep+`+`) + `($|` + phraseEdge + `)`
}

// conjunctions are the one-letter prefixes withoutConjunctions takes off a word.
var conjunctions = []string{"و", "ف"}

// withoutConjunctions is q with each word that no document of the libraries holds, prefixed
// by و or ف, written without that letter when documents hold the rest (story 49.9's
// relevance check: Snowball keeps the و of a word it does not know, so وغفران found
// neither index's غفران). A word some documents hold as written is left as it is: والصبر
// and وقت are words. q is unchanged when the dictionary cannot be read, or holds nothing.
func (h *Handler) withoutConjunctions(ctx context.Context, q string, libs []string) string {
	if queryHasOperators(q) {
		return q
	}
	words := strings.Fields(q)
	type cand struct {
		i          int
		key, short string
		cut        int // bytes of the prefix in the word as written
	}
	var cands []cand
	var keys []string
	for i, w := range words {
		// the word without punctuation around it (وغفران، is the word وغفران)
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.Is(unicode.Mn, r) })
		k := searchterms.Key(w)
		for _, c := range conjunctions {
			if strings.HasPrefix(k, c) && utf8.RuneCountInString(k) >= 5 && strings.HasPrefix(words[i], c) {
				cands = append(cands, cand{i: i, key: k, short: strings.TrimPrefix(k, c), cut: len(c)})
				keys = append(keys, k, strings.TrimPrefix(k, c))
			}
		}
	}
	if len(cands) == 0 {
		return q
	}
	df, err := h.dfOf(ctx, keys, libs)
	if err != nil || len(df) == 0 {
		return q
	}
	for _, c := range cands {
		if df[c.key] == 0 && df[c.short] > 0 {
			words[c.i] = words[c.i][c.cut:]
		}
	}
	return strings.Join(words, " ")
}

// phraseProbe is the query's longest word of the Arabic script (and digits), folded as
// search_text is: a document whose text does not hold it holds no phrase of the query ("" none).
// A word of a script with case (Latin, Greek, Cyrillic) is no probe: strpos minds case, and
// the expression does not.
func phraseProbe(q string) string {
	best := ""
	for _, w := range strings.Fields(textnorm.Normalize(q)) {
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if w == "" || strings.IndexFunc(w, func(r rune) bool { return unicode.IsLetter(r) && !unicode.Is(unicode.Arabic, r) }) >= 0 {
			continue
		}
		if utf8.RuneCountInString(w) > utf8.RuneCountInString(best) {
			best = w
		}
	}
	return best
}

// PhraseAbandoned is how many phrase boosts ran out of their budget (phraseBudget) since
// the handler started: the list kept its BM25 order (story 49.9's check reports it).
func (h *Handler) PhraseAbandoned() int64 { return h.phraseAbandoned.Load() }
