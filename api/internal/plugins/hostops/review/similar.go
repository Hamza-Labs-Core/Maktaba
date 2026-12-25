package review

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/searchindex"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/textnorm"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/videotitle"
)

const (
	// MaxApplySimilarItems bounds one bulk apply request so no single request can hold locks
	// or run unbounded work.
	MaxApplySimilarItems = 500
	// similarSearchTimeout caps Postgres query runtime inside SearchSimilar (SET LOCAL).
	similarSearchTimeout = "5000ms"
	// maxSimilarVideos bounds how many candidate videos video_search_docs BM25 returns.
	maxSimilarVideos = 500
	// maxVideoSegmentScan bounds how many active segments of narrowed videos one page inspects.
	maxVideoSegmentScan = 20000
)

// SpanMatch is one matched substring within a segment, with code-point offsets.
type SpanMatch struct {
	CharStart int
	CharLen   int
	Matched   string
	Kind      string // exact | folded | fuzzy
}

type wordRun struct {
	start int // rune index
	end   int // rune index (exclusive)
}

func runeWordRuns(rs []rune) []wordRun {
	var out []wordRun
	for i := 0; i < len(rs); {
		if unicode.IsSpace(rs[i]) {
			i++
			continue
		}
		j := i
		for j < len(rs) && !unicode.IsSpace(rs[j]) {
			j++
		}
		out = append(out, wordRun{start: i, end: j})
		i = j
	}
	return out
}

func isEdgePunct(r rune) bool {
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}

// trimWordCore trims leading and trailing punctuation/symbols from rs[a:b] while keeping
// internal letters, digits, spaces, and combining marks (harakat).
func trimWordCore(rs []rune, a, b int) (int, int) {
	for a < b && isEdgePunct(rs[a]) {
		a++
	}
	for b > a && isEdgePunct(rs[b-1]) {
		b--
	}
	return a, b
}

// damerau1 reports whether a and b are at Damerau-Levenshtein distance 1 (rune level).
func damerau1(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 || len(rb) == 0 || string(ra) == string(rb) {
		return false
	}
	la, lb := len(ra), len(rb)
	if la-lb > 1 || lb-la > 1 {
		return false
	}
	if la == lb {
		var diffs []int
		for i := range ra {
			if ra[i] != rb[i] {
				diffs = append(diffs, i)
				if len(diffs) > 2 {
					return false
				}
			}
		}
		if len(diffs) == 1 {
			return true
		}
		return len(diffs) == 2 && diffs[1] == diffs[0]+1 &&
			ra[diffs[0]] == rb[diffs[1]] && ra[diffs[1]] == rb[diffs[0]]
	}
	if la > lb {
		ra, rb = rb, ra
	}
	for i := 0; i < len(rb); i++ {
		if i < len(ra) && ra[i] == rb[i] {
			continue
		}
		// deleting rb[i] must leave ra
		return string(ra[i:]) == string(rb[i+1:])
	}
	return true
}

// FindSpans finds exact, Arabic-folded, and fuzzy (Damerau-Levenshtein distance 1) whole-word
// occurrences of query inside text. Returned offsets are Unicode code points and exclude
// surrounding punctuation so replacements preserve commas, quotes, and brackets.
func FindSpans(text, query string, exact, folded, fuzzy bool) []SpanMatch {
	q := strings.TrimSpace(query)
	if q == "" || text == "" {
		return nil
	}
	qKey := FoldKey(q)
	qWords := len(strings.Fields(q))
	if qWords < 1 {
		qWords = 1
	}
	rs := []rune(text)
	runs := runeWordRuns(rs)
	if len(runs) < qWords {
		return nil
	}
	var out []SpanMatch
	for i := 0; i <= len(runs)-qWords; i++ {
		a, b := runs[i].start, runs[i+qWords-1].end
		sub := string(rs[a:b])
		ca, cb := trimWordCore(rs, a, b)
		core := ""
		if ca < cb {
			core = string(rs[ca:cb])
		}
		if exact {
			if sub == q {
				out = append(out, SpanMatch{CharStart: a, CharLen: b - a, Matched: sub, Kind: "exact"})
				continue
			}
			if core != "" && core == q {
				out = append(out, SpanMatch{CharStart: ca, CharLen: cb - ca, Matched: core, Kind: "exact"})
				continue
			}
		}
		if qKey == "" || core == "" {
			continue
		}
		coreKey := FoldKey(core)
		if folded && coreKey == qKey {
			out = append(out, SpanMatch{CharStart: ca, CharLen: cb - ca, Matched: core, Kind: "folded"})
			continue
		}
		if fuzzy && len([]rune(qKey)) >= 4 && len([]rune(coreKey)) >= 4 && damerau1(coreKey, qKey) {
			out = append(out, SpanMatch{CharStart: ca, CharLen: cb - ca, Matched: core, Kind: "fuzzy"})
		}
	}
	return out
}

// SimilarSearchBody is POST /api/review/similar/search's request body.
type SimilarSearchBody struct {
	Query      string   `json:"query"`
	Language   string   `json:"language"`
	MatchModes []string `json:"match_modes"` // exact, folded, fuzzy, word_flags
	LibraryID  string   `json:"library_id"`
	Limit      int      `json:"limit"`
	Cursor     string   `json:"cursor"`
	// BlankOK: no query answers no matches (a screen before its search), not 400.
	BlankOK bool `json:"blank_ok"`
}

type similarCursor struct {
	Phase        string  `json:"p,omitempty"`  // "f" = word_flags phase; "s" = segments phase
	FlagPriority float64 `json:"fp,omitempty"` // last returned flag priority (phase "f")
	FlagID       string  `json:"fi,omitempty"` // last returned flag UUID (phase "f")
	SegID        int64   `json:"s,omitempty"`  // segment id watermark (phase "s")
	SpanIdx      int     `json:"i,omitempty"`  // 0 = start after SegID (s.id > SegID); >0 = resume at SegID from span index SpanIdx
}

func encodeSimilarCursor(c similarCursor) *string {
	cb, _ := json.Marshal(c)
	enc := base64.RawURLEncoding.EncodeToString(cb)
	return &enc
}

// SimilarMatch is one candidate match returned for bulk review with audio.
type SimilarMatch struct {
	// ID is the match's key (matchKey), which Fix checked sends back.
	ID           string  `json:"id"`
	TranscriptID string  `json:"transcript_id"`
	VideoID      string  `json:"video_id"`
	VideoTitle   string  `json:"video_title"`
	LibraryID    string  `json:"library_id"`
	SegmentSeq   int     `json:"segment_seq"`
	CharStart    int     `json:"char_start"`
	CharLen      int     `json:"char_len"`
	MatchedText  string  `json:"matched_text"`
	Context      string  `json:"context"`
	MatchKind    string  `json:"match_kind"` // exact | folded | fuzzy | word_flag
	FlagID       *string `json:"flag_id"`
	StartSec     float64 `json:"start_sec"`
	EndSec       float64 `json:"end_sec"`
	Language     string  `json:"language"`
	Direction    string  `json:"direction"`
	ClipURL      string  `json:"clip_url"`
}

// arabicToASCII mirrors slot 0235's search_terms.trgm transliteration so pg_trgm indexes
// Arabic words identically on --locale=C databases.
func arabicToASCII(s string) string {
	const src = "ءابتثجحخدذرزسشصضطظعغفقكلمنهوي"
	const dst = "abcdefghijklmnopqrstuvwxyz012"
	srcRunes := []rune(src)
	dstRunes := []rune(dst)
	var b strings.Builder
	for _, r := range s {
		mapped := r
		for i, sr := range srcRunes {
			if r == sr {
				mapped = dstRunes[i]
				break
			}
		}
		b.WriteRune(mapped)
	}
	return b.String()
}

// tsLexeme strips tsquery operator characters so user input is always safe in to_tsquery.
// Combining marks (such as Arabic harakat) attached to a letter are preserved so exact
// queries match raw tokens stored in search_tsv ('maktaba_search' uses unaccent+simple,
// which preserves Arabic diacritics).
func tsLexeme(s string) string {
	var b strings.Builder
	hasAlnum := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			hasAlnum = true
			b.WriteRune(r)
		} else if unicode.IsMark(r) && hasAlnum {
			b.WriteRune(r)
		}
	}
	if !hasAlnum {
		return ""
	}
	return b.String()
}

// arabicEndVariants returns simple Arabic final-letter orthographic toggles (ة<->ه, ى<->ي)
// so fallback search_tsv queries still catch common spelling variants when search_terms has
// not been populated yet.
func arabicEndVariants(word string) []string {
	rs := []rune(word)
	if len(rs) == 0 {
		return nil
	}
	var alt rune
	switch rs[len(rs)-1] {
	case 'ه':
		alt = 'ة'
	case 'ة':
		alt = 'ه'
	case 'ي':
		alt = 'ى'
	case 'ى':
		alt = 'ي'
	default:
		return nil
	}
	cp := make([]rune, len(rs))
	copy(cp, rs)
	cp[len(cp)-1] = alt
	return []string{string(cp)}
}

// buildSimilarTSQuery constructs a safe Postgres tsquery expression for narrowing segments
// through the existing transcript_segments_search_tsv_idx GIN index (used when the BM25
// index is not ready or for active transcripts without a video_search_docs row yet).
//
// Because search_tsv runs simple+unaccent on raw text (it does not natively fold ة/ه,
// أ/إ/آ/ا, ى/ي, or Arabic harakat), folded/fuzzy fallback queries expand EVERY query word
// with its folded form, corpus spellings from search_terms.shown, and simple final-letter
// variants (plus fuzzy dictionary neighbors and a 3-rune prefix fallback for single-word
// queries when search_terms has no entries yet), joining multi-word groups with <->.
func buildSimilarTSQuery(rawWords []string, wordVariants map[string][]string, extraSingleWord []string, expandFolded, allowPrefixFallback bool) string {
	type wordInfo struct {
		raw  string
		fold string
	}
	var words []wordInfo
	for _, w := range rawWords {
		rt := tsLexeme(w)
		fk := FoldKey(w)
		if rt == "" && fk == "" {
			continue
		}
		words = append(words, wordInfo{raw: rt, fold: fk})
	}
	if len(words) == 0 {
		return ""
	}
	singleWord := len(words) == 1
	var groups []string
	const maxAltsPerWord = 32
	for _, wi := range words {
		var alts []string
		seen := map[string]struct{}{}
		addTok := func(tok string) {
			if tok == "" || len(alts) >= maxAltsPerWord {
				return
			}
			if _, dup := seen[tok]; dup {
				return
			}
			seen[tok] = struct{}{}
			alts = append(alts, tok)
		}
		addTok(wi.raw)
		if expandFolded {
			normTok := tsLexeme(wi.fold)
			addTok(normTok)
			for _, v := range arabicEndVariants(wi.raw) {
				addTok(tsLexeme(v))
			}
			for _, v := range arabicEndVariants(normTok) {
				addTok(tsLexeme(v))
			}
			for _, sh := range wordVariants[wi.fold] {
				addTok(tsLexeme(sh))
			}
		}
		if singleWord {
			for _, extra := range extraSingleWord {
				addTok(tsLexeme(extra))
			}
			if allowPrefixFallback && len(wordVariants[wi.fold]) == 0 && len(extraSingleWord) == 0 {
				for _, base := range []string{tsLexeme(wi.fold), wi.raw} {
					if rn := []rune(base); len(rn) >= 3 {
						addTok(string(rn[:3]) + ":*")
					}
				}
			}
		}
		if len(alts) == 1 {
			groups = append(groups, alts[0])
		} else if len(alts) > 1 {
			groups = append(groups, "("+strings.Join(alts, " | ")+")")
		}
	}
	return strings.Join(groups, " <-> ")
}

// optionalLookup runs a lookup that only widens a search (fuzzy or folded spellings) inside
// its own savepoint. A statement timeout aborts the whole transaction in Postgres, so without
// the savepoint every later query of the search would fail with 25P02 (a 500): a timed-out
// lookup is rolled back to the savepoint and the search goes on without it (nil error).
// Any other error is returned.
func optionalLookup(ctx context.Context, tx *sql.Tx, name string, lookup func() error) error {
	if _, err := tx.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
		return err
	}
	if err := lookup(); err != nil {
		if _, rbErr := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+name); rbErr != nil {
			return rbErr
		}
		if isStatementTimeout(err) {
			return nil
		}
		return err
	}
	_, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT "+name)
	return err
}

func isStatementTimeout(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "57014"
}

// lookupFuzzyTerms uses search_terms_trgm (slot 0235 GIN index on ASCII-mapped trigrams) to
// find distinct folded dictionary terms within Damerau-Levenshtein distance 1 of qKey.
func lookupFuzzyTerms(ctx context.Context, tx *sql.Tx, qKey, libraryID string) ([]string, []string, error) {
	if len([]rune(qKey)) < 4 {
		return nil, nil, nil
	}
	trgmKey := arabicToASCII(qKey)
	where := []string{"trgm % $1"}
	args := []any{trgmKey}
	if libraryID != "" {
		args = append(args, libraryID)
		where = append(where, fmt.Sprintf("library_id = $%d", len(args)))
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT DISTINCT term, shown FROM search_terms WHERE `+strings.Join(where, " AND ")+` LIMIT 200`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	var terms, showns []string
	seenTerm, seenShown := map[string]struct{}{}, map[string]struct{}{}
	for rows.Next() {
		var term, shown string
		if err := rows.Scan(&term, &shown); err != nil {
			return nil, nil, err
		}
		if term == qKey || damerau1(term, qKey) {
			if _, ok := seenTerm[term]; !ok {
				seenTerm[term] = struct{}{}
				terms = append(terms, term)
			}
			if shown != "" {
				if _, ok := seenShown[shown]; !ok {
					seenShown[shown] = struct{}{}
					showns = append(showns, shown)
				}
			}
		}
	}
	return terms, showns, rows.Err()
}

// lookupSimilarVideoIDs narrows candidate videos through the existing per-video BM25 index
// on video_search_docs (slots 0232/0234, story 49.7) instead of scanning all 53M segments.
// It also reports whether any active transcripts lack a video_search_docs row yet.
func lookupSimilarVideoIDs(ctx context.Context, tx *sql.Tx, bm25Query, libraryID, language string, maxVideos int) (videoIDs []string, hasMissingDocs bool, err error) {
	missingWhere := []string{
		"t.is_active",
		"v.deleted_at IS NULL",
		"NOT EXISTS (SELECT 1 FROM video_search_docs d WHERE d.video_id = t.video_id)",
	}
	var missingArgs []any
	if language != "" {
		missingArgs = append(missingArgs, language)
		missingWhere = append(missingWhere, fmt.Sprintf("t.language = $%d", len(missingArgs)))
	}
	if libraryID != "" {
		missingArgs = append(missingArgs, libraryID)
		missingWhere = append(missingWhere, fmt.Sprintf("v.library_id = $%d", len(missingArgs)))
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM transcripts t JOIN videos v ON v.id = t.video_id
		WHERE `+strings.Join(missingWhere, " AND ")+`)`, missingArgs...).Scan(&hasMissingDocs); err != nil {
		return nil, false, err
	}

	if strings.TrimSpace(bm25Query) == "" {
		return nil, hasMissingDocs, nil
	}
	docWhere := []string{"v.deleted_at IS NULL"}
	docArgs := []any{bm25Query}
	if libraryID != "" {
		docArgs = append(docArgs, libraryID)
		docWhere = append(docWhere, fmt.Sprintf("d.library_id = $%d", len(docArgs)))
	}
	if language != "" {
		docArgs = append(docArgs, language)
		docWhere = append(docWhere, fmt.Sprintf("(d.language = $%d OR d.language IS NULL)", len(docArgs)))
	}
	docArgs = append(docArgs, maxVideos)
	scoreExpr := `d.search_text OPERATOR(textsearch.<@>) textsearch.to_bm25query(public.maktaba_normalize($1), 'video_search_docs_bm25_text')`
	rows, err := tx.QueryContext(ctx, `SELECT d.video_id::text, `+scoreExpr+` AS score
		FROM video_search_docs d
		JOIN videos v ON v.id = d.video_id
		WHERE `+strings.Join(docWhere, " AND ")+`
		ORDER BY `+scoreExpr+`
		LIMIT $`+strconv.Itoa(len(docArgs)), docArgs...)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var vid string
		var score float64
		if err := rows.Scan(&vid, &score); err != nil {
			return nil, false, err
		}
		if score < 0 { // pg_textsearch <@> returns negated BM25 score; 0 means no query term matched
			videoIDs = append(videoIDs, vid)
		}
	}
	return videoIDs, hasMissingDocs, rows.Err()
}

// lookupShownTermsByKeys finds corpus spellings in search_terms grouped by folded key for
// all query words in one indexed lookup, used when narrowing via the un-normalized search_tsv
// GIN index (either when BM25 is not ready or for the missing-docs branch).
func lookupShownTermsByKeys(ctx context.Context, tx *sql.Tx, keys []string, libraryID string) (map[string][]string, error) {
	uniq := make([]string, 0, len(keys))
	seen := map[string]struct{}{}
	for _, k := range keys {
		if k == "" {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		uniq = append(uniq, k)
		if len(uniq) >= 16 {
			break
		}
	}
	if len(uniq) == 0 {
		return nil, nil
	}
	where := []string{"term = ANY($1::text[])"}
	args := []any{pq.Array(uniq)}
	if libraryID != "" {
		args = append(args, libraryID)
		where = append(where, fmt.Sprintf("library_id = $%d", len(args)))
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT term, shown FROM search_terms WHERE `+strings.Join(where, " AND ")+` ORDER BY df DESC LIMIT 400`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	seenShown := map[string]map[string]struct{}{}
	for rows.Next() {
		var term, shown string
		if err := rows.Scan(&term, &shown); err != nil {
			return nil, err
		}
		if shown == "" {
			continue
		}
		if seenShown[term] == nil {
			seenShown[term] = map[string]struct{}{}
		}
		if _, dup := seenShown[term][shown]; dup {
			continue
		}
		seenShown[term][shown] = struct{}{}
		out[term] = append(out[term], shown)
	}
	return out, rows.Err()
}

type similarSegQueryOpts struct {
	Language       string
	LibraryID      string
	CurSegID       int64
	CurSpanIdx     int
	BM25Ready      bool
	HasMissingDocs bool
	VideoIDs       []string
	FallbackTSQ    string
	Limit          int
}

// buildSimilarSegmentsSQL builds the indexed candidate-segment query for SearchSimilar.
//
// Each narrowing path lives in its own MATERIALIZED CTE so Postgres plans the BM25 video-list
// join (transcripts -> transcript_segments by transcript_id) and the GIN search_tsv scan
// (transcript_segments_search_tsv_idx) independently and combines them with UNION ALL before
// the outer ORDER BY id ASC LIMIT. Separating the branches eliminates cross-table ORs and
// prevents Postgres from choosing a seq scan or transcript_segments_pkey id-order walk over
// the full table.
func buildSimilarSegmentsSQL(opts similarSegQueryOpts) (string, []any) {
	useVideos := opts.BM25Ready && len(opts.VideoIDs) > 0
	useGIN := opts.FallbackTSQ != "" && (!opts.BM25Ready || opts.HasMissingDocs)
	if !useVideos && !useGIN {
		return "", nil
	}

	baseWhere := []string{"t.is_active", "v.deleted_at IS NULL"}
	var args []any
	if opts.Language != "" {
		args = append(args, opts.Language)
		baseWhere = append(baseWhere, fmt.Sprintf("t.language = $%d", len(args)))
	}
	if opts.LibraryID != "" {
		args = append(args, opts.LibraryID)
		baseWhere = append(baseWhere, fmt.Sprintf("v.library_id = $%d", len(args)))
	}
	if opts.CurSegID > 0 {
		args = append(args, opts.CurSegID)
		if opts.CurSpanIdx > 0 {
			baseWhere = append(baseWhere, fmt.Sprintf("s.id >= $%d", len(args)))
		} else {
			baseWhere = append(baseWhere, fmt.Sprintf("s.id > $%d", len(args)))
		}
	}

	selectCols := `SELECT s.id, t.id::text AS transcript_id, t.video_id::text AS video_id,
		COALESCE(` + videotitle.SQL("v.title", "v.filename") + `, '') AS video_title,
		v.library_id::text AS library_id,
		s.seq, s.text, s.start_sec, s.end_sec,
		COALESCE(t.language, 'ar') AS language,
		COALESCE(a.track_index, 0) AS track_index`
	outerCols := `id, transcript_id, video_id, video_title, library_id, seq, text, start_sec, end_sec, language, track_index`

	var ctes []string
	var branches []string

	if useVideos {
		args = append(args, pq.Array(opts.VideoIDs))
		w := append(append([]string(nil), baseWhere...), fmt.Sprintf("t.video_id = ANY($%d::uuid[])", len(args)))
		ctes = append(ctes, `bm25_segments AS MATERIALIZED (`+selectCols+`
			FROM transcripts t
			JOIN videos v ON v.id = t.video_id
			JOIN transcript_segments s ON s.transcript_id = t.id
			LEFT JOIN audio_tracks a ON a.id = t.audio_track_id
			WHERE `+strings.Join(w, " AND ")+`)`)
		branches = append(branches, `SELECT `+outerCols+` FROM bm25_segments`)
	}

	if useGIN {
		args = append(args, opts.FallbackTSQ)
		ginWhere := []string{fmt.Sprintf("s.search_tsv @@ to_tsquery('maktaba_search', $%d)", len(args))}
		if opts.CurSegID > 0 {
			args = append(args, opts.CurSegID)
			if opts.CurSpanIdx > 0 {
				ginWhere = append(ginWhere, fmt.Sprintf("s.id >= $%d", len(args)))
			} else {
				ginWhere = append(ginWhere, fmt.Sprintf("s.id > $%d", len(args)))
			}
		}
		// Materialize the GIN search_tsv scan on transcript_segments alone before joining
		// transcripts/videos so Postgres always uses transcript_segments_search_tsv_idx
		// instead of a Merge Join or full scan of transcript_segments_time_idx / pkey.
		ctes = append(ctes, `gin_hits AS MATERIALIZED (
			SELECT s.id, s.transcript_id, s.seq, s.text, s.start_sec, s.end_sec
			FROM transcript_segments s
			WHERE `+strings.Join(ginWhere, " AND ")+`)`)
		w := append([]string(nil), baseWhere...)
		if opts.BM25Ready {
			w = append(w, `NOT EXISTS (SELECT 1 FROM video_search_docs d WHERE d.video_id = t.video_id)`)
		}
		ctes = append(ctes, `gin_segments AS MATERIALIZED (`+selectCols+`
			FROM gin_hits s
			JOIN transcripts t ON t.id = s.transcript_id
			JOIN videos v ON v.id = t.video_id
			LEFT JOIN audio_tracks a ON a.id = t.audio_track_id
			WHERE `+strings.Join(w, " AND ")+`)`)
		branches = append(branches, `SELECT `+outerCols+` FROM gin_segments`)
	}

	args = append(args, opts.Limit)
	limitParam := len(args)
	if len(branches) == 1 {
		return `WITH ` + strings.Join(ctes, ", ") + ` ` + branches[0] + fmt.Sprintf(` ORDER BY id ASC LIMIT $%d`, limitParam), args
	}
	return `WITH ` + strings.Join(ctes, ", ") + ` SELECT ` + outerCols + ` FROM (` +
		strings.Join(branches, " UNION ALL ") +
		fmt.Sprintf(`) u ORDER BY u.id ASC LIMIT $%d`, limitParam), args
}

// SearchSimilar is review.similar_search (POST /api/review/similar/search), with indexed candidate narrowing,
// phased (word_flags -> segments) keyset pagination, and SET LOCAL statement_timeout.
func (s *Service) SearchSimilar(ctx context.Context, c *hostops.Caller, b *SimilarSearchBody) (any, error) {
	b.Query = strings.TrimSpace(b.Query)
	if b.Query == "" && b.BlankOK {
		return map[string]any{"items": []SimilarMatch{}, "total": 0, "next_cursor": nil}, nil
	}
	if b.Query == "" {
		return nil, httperror.BadRequest("query is required").With("code", "invalid").With("field", "query")
	}
	qKey := FoldKey(b.Query)
	if qKey == "" {
		return nil, httperror.BadRequest("query must contain at least one letter or digit").With("code", "invalid").With("field", "query")
	}
	if b.LibraryID != "" {
		if _, err := uuid.Parse(b.LibraryID); err != nil {
			return nil, httperror.BadRequest("library_id must be a UUID")
		}
	}
	// a reviewer searches one library of theirs (theirs alone, when they have one)
	if c.Libraries != nil {
		if b.LibraryID == "" && len(c.Libraries) == 1 {
			b.LibraryID = c.Libraries[0]
		}
		if b.LibraryID == "" {
			return nil, httperror.BadRequest("library_id is required").With("code", "invalid").With("field", "library_id")
		}
		if !mayTouch(c, b.LibraryID) {
			return nil, &hostops.Refusal{Status: http.StatusForbidden, Code: "plugin_action_library",
				Detail: "this library is not one you review"}
		}
	}
	var cur similarCursor
	if b.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(b.Cursor)
		if err != nil || json.Unmarshal(raw, &cur) != nil {
			return nil, httperror.BadRequest("bad cursor").With("code", "invalid").With("field", "cursor")
		}
		switch cur.Phase {
		case "f":
			if _, err := uuid.Parse(cur.FlagID); err != nil || cur.SegID != 0 || cur.SpanIdx != 0 {
				return nil, httperror.BadRequest("bad cursor").With("code", "invalid").With("field", "cursor")
			}
		case "s", "":
			cur.Phase = "s"
			if cur.SegID < 0 || cur.SpanIdx < 0 || (cur.SpanIdx > 0 && cur.SegID == 0) {
				return nil, httperror.BadRequest("bad cursor").With("code", "invalid").With("field", "cursor")
			}
		default:
			return nil, httperror.BadRequest("bad cursor").With("code", "invalid").With("field", "cursor")
		}
	}
	limit := b.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)

	wantExact, wantFolded, wantFuzzy, wantFlags := false, false, false, false
	if len(b.MatchModes) == 0 {
		wantExact, wantFolded, wantFuzzy, wantFlags = true, true, true, true
	} else {
		for _, m := range b.MatchModes {
			switch m {
			case "exact":
				wantExact = true
			case "folded":
				wantFolded = true
			case "fuzzy":
				wantFuzzy = true
			case "word_flags":
				wantFlags = true
			}
		}
	}

	tx, err := c.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, httperror.Internal("begin similar search").Wrap(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "SET LOCAL statement_timeout = '"+similarSearchTimeout+"'"); err != nil {
		return nil, httperror.Internal("set timeout").Wrap(err)
	}

	// Match word_flags by FoldKey (Arabic pack) as well as legacy punctuation-preserving Key
	// (English hyphenated/apostrophe pack) when they differ.
	flagKeys := []string{qKey}
	if legacyKey := Key(b.Query); legacyKey != "" && legacyKey != qKey {
		flagKeys = append(flagKeys, legacyKey)
	}
	flagWhereBase := func() ([]string, []any) {
		where := []string{"f.status = 'open'", "f.kind = 'word'"}
		var args []any
		if len(flagKeys) == 1 {
			args = append(args, flagKeys[0])
			where = append(where, "f.key = $1")
		} else {
			args = append(args, pq.Array(flagKeys))
			where = append(where, "f.key = ANY($1::text[])")
		}
		if b.Language != "" {
			args = append(args, b.Language)
			where = append(where, fmt.Sprintf("f.language = $%d", len(args)))
		}
		if b.LibraryID != "" {
			args = append(args, b.LibraryID)
			where = append(where, fmt.Sprintf("f.library_id = $%d", len(args)))
		}
		return where, args
	}

	seen := map[string]struct{}{}
	out := []SimilarMatch{}
	var nextCursor *string
	wantSegments := wantExact || wantFolded || wantFuzzy
	flagsAllLoadedInSeen := false

	signClip := func(vid, lib string, track int, start, end float64) string {
		if s.Signer == nil {
			return ""
		}
		a, z := SegmentClipWindow(start, end, nil, nil)
		raw := fmt.Sprintf("/stream/clip/%s?track=%d&start=%s&end=%s&mode=segment", vid, track,
			strconv.FormatFloat(a, 'f', 2, 64), strconv.FormatFloat(z, 'f', 2, 64))
		u, _, err := s.Signer.SignStreamURL(raw, vid, c.UserID, lib, ClipTTL)
		if err != nil {
			return ""
		}
		return u
	}

	// 1. Phase "f": open word_flags matching the key (indexed by word_flags_key_idx).
	// Pages through flags via (priority DESC, id ASC), then transitions to phase "s"
	// (transcript segments) without dropping remaining flags or segment matches.
	if wantFlags && (b.Cursor == "" || cur.Phase == "f") && len(out) < limit {
		where, args := flagWhereBase()
		if cur.Phase == "f" {
			args = append(args, cur.FlagPriority, cur.FlagID)
			where = append(where, fmt.Sprintf("(f.priority < $%d::real OR (f.priority = $%d::real AND f.id > $%d::uuid))",
				len(args)-1, len(args)-1, len(args)))
		}
		args = append(args, limit+1)
		rows, err := tx.QueryContext(ctx, `SELECT f.id::text, f.priority, f.transcript_id::text, f.video_id::text,
			COALESCE(`+videotitle.SQL("v.title", "v.filename")+`, ''), f.library_id::text,
			f.segment_seq, f.char_start, f.char_len, f.original, f.context,
			COALESCE(f.start_sec, s.start_sec, 0), COALESCE(f.end_sec, s.end_sec, 0),
			f.language, COALESCE(a.track_index, 0)
			FROM word_flags f
			LEFT JOIN videos v ON v.id = f.video_id
			LEFT JOIN transcripts t ON t.id = f.transcript_id
			LEFT JOIN transcript_segments s ON s.transcript_id = f.transcript_id AND s.seq = f.segment_seq
			LEFT JOIN audio_tracks a ON a.id = t.audio_track_id
			WHERE `+strings.Join(where, " AND ")+fmt.Sprintf(` ORDER BY f.priority DESC, f.id ASC LIMIT $%d`, len(args)), args...)
		if err != nil {
			if isStatementTimeout(err) {
				return nil, httperror.Unavailable(5).With("code", "timeout")
			}
			return nil, httperror.Internal("similar word flags").Wrap(err)
		}
		hasMoreFlags := false
		var lastFlagID string
		var lastFlagPriority float64
		for rows.Next() {
			var fid, tid, vid, title, lib, orig, ctxText, lang string
			var prio float64
			var seq, cs, cl, track int
			var st, en float64
			if err := rows.Scan(&fid, &prio, &tid, &vid, &title, &lib, &seq, &cs, &cl, &orig, &ctxText, &st, &en, &lang, &track); err != nil {
				_ = rows.Close()
				return nil, httperror.Internal("scan similar word flag").Wrap(err)
			}
			k := fmt.Sprintf("%s:%d:%d", tid, seq, cs)
			if _, dup := seen[k]; dup {
				continue
			}
			if len(out) >= limit {
				hasMoreFlags = true
				break
			}
			seen[k] = struct{}{}
			lastFlagID = fid
			lastFlagPriority = prio
			fidCopy := fid
			out = append(out, SimilarMatch{
				TranscriptID: tid, VideoID: vid, VideoTitle: title, LibraryID: lib,
				SegmentSeq: seq, CharStart: cs, CharLen: cl, MatchedText: orig,
				Context: ctxText, MatchKind: "word_flag", FlagID: &fidCopy,
				StartSec: st, EndSec: en, Language: lang, Direction: Direction(lang),
				ClipURL: signClip(vid, lib, track, st, en),
			})
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			if isStatementTimeout(err) {
				return nil, httperror.Unavailable(5).With("code", "timeout")
			}
			return nil, httperror.Internal("similar word flags").Wrap(err)
		}
		_ = rows.Close()
		if hasMoreFlags {
			nextCursor = encodeSimilarCursor(similarCursor{
				Phase:        "f",
				FlagPriority: lastFlagPriority,
				FlagID:       lastFlagID,
			})
		} else {
			if b.Cursor == "" {
				flagsAllLoadedInSeen = true
			}
			if len(out) >= limit && wantSegments {
				nextCursor = encodeSimilarCursor(similarCursor{Phase: "s"})
			}
		}
	}

	// 2. Phase "s": indexed active transcript_segments candidate narrowing with
	// (segment_id, span_index) keyset pagination. Narrow via existing per-video BM25 index
	// (video_search_docs, slots 0232/0234) when ready, and UNION ALL with the existing
	// transcript_segments.search_tsv GIN index for videos without a doc yet.
	if wantSegments && nextCursor == nil && len(out) < limit {
		// Cross-page dedupe: if word_flags are enabled and earlier pages returned flags that
		// aren't in this request's seen set yet, preload open flag spans via word_flags_key_idx
		// so phase "s" never repeats a span already shown as a word_flag.
		if wantFlags && !flagsAllLoadedInSeen {
			fWhere, fArgs := flagWhereBase()
			fRows, err := tx.QueryContext(ctx, `SELECT f.transcript_id::text, f.segment_seq, f.char_start
				FROM word_flags f WHERE `+strings.Join(fWhere, " AND "), fArgs...)
			if err != nil {
				if isStatementTimeout(err) {
					return nil, httperror.Unavailable(5).With("code", "timeout")
				}
				return nil, httperror.Internal("similar flag dedupe").Wrap(err)
			}
			for fRows.Next() {
				var tid string
				var seq, cs int
				if err := fRows.Scan(&tid, &seq, &cs); err != nil {
					_ = fRows.Close()
					return nil, httperror.Internal("scan similar flag dedupe").Wrap(err)
				}
				seen[fmt.Sprintf("%s:%d:%d", tid, seq, cs)] = struct{}{}
			}
			if err := fRows.Err(); err != nil {
				_ = fRows.Close()
				if isStatementTimeout(err) {
					return nil, httperror.Unavailable(5).With("code", "timeout")
				}
				return nil, httperror.Internal("similar flag dedupe").Wrap(err)
			}
			_ = fRows.Close()
		}

		bm25Ready, err := searchindex.Ready(ctx, tx)
		if err != nil {
			return nil, httperror.Internal("similar index check").Wrap(err)
		}
		rawWords := strings.Fields(b.Query)
		normWords := strings.Fields(textnorm.Normalize(b.Query))
		var fuzzyTerms, fuzzyShown []string
		if wantFuzzy && len(normWords) == 1 && len([]rune(qKey)) >= 4 {
			err = optionalLookup(ctx, tx, "similar_fuzzy", func() error {
				var lerr error
				fuzzyTerms, fuzzyShown, lerr = lookupFuzzyTerms(ctx, tx, qKey, b.LibraryID)
				return lerr
			})
			if err != nil {
				return nil, httperror.Internal("similar fuzzy terms").Wrap(err)
			}
		}

		var videoIDs []string
		hasMissingDocs := false
		candCap := max(limit*4, 200)
		if bm25Ready {
			bm25Terms := append([]string(nil), normWords...)
			bm25Terms = append(bm25Terms, fuzzyTerms...)
			videoIDs, hasMissingDocs, err = lookupSimilarVideoIDs(ctx, tx, strings.Join(bm25Terms, " "), b.LibraryID, b.Language, maxSimilarVideos)
			if err != nil {
				if isStatementTimeout(err) {
					return nil, httperror.Unavailable(5).With("code", "timeout")
				}
				return nil, httperror.Internal("similar video search").Wrap(err)
			}
			candCap = maxVideoSegmentScan
		}

		// Build fallback tsquery whenever the GIN branch will be used (!bm25Ready or hasMissingDocs).
		var fallbackTSQ string
		if !bm25Ready || hasMissingDocs {
			var wordVariants map[string][]string
			if wantFolded || wantFuzzy {
				wordKeys := make([]string, 0, len(rawWords))
				for _, w := range rawWords {
					if fk := FoldKey(w); fk != "" {
						wordKeys = append(wordKeys, fk)
					}
				}
				err = optionalLookup(ctx, tx, "similar_folded", func() error {
					var lerr error
					wordVariants, lerr = lookupShownTermsByKeys(ctx, tx, wordKeys, b.LibraryID)
					return lerr
				})
				if err != nil {
					return nil, httperror.Internal("similar folded terms").Wrap(err)
				}
			}
			expandFolded := wantFolded || wantFuzzy
			fallbackTSQ = buildSimilarTSQuery(rawWords, wordVariants, fuzzyShown, expandFolded, expandFolded)
		}

		segSQL, segArgs := buildSimilarSegmentsSQL(similarSegQueryOpts{
			Language:       b.Language,
			LibraryID:      b.LibraryID,
			CurSegID:       cur.SegID,
			CurSpanIdx:     cur.SpanIdx,
			BM25Ready:      bm25Ready,
			HasMissingDocs: hasMissingDocs,
			VideoIDs:       videoIDs,
			FallbackTSQ:    fallbackTSQ,
			Limit:          candCap + 1,
		})

		if segSQL != "" {
			rows, err := tx.QueryContext(ctx, segSQL, segArgs...)
			if err != nil {
				if isStatementTimeout(err) {
					return nil, httperror.Unavailable(5).With("code", "timeout")
				}
				return nil, httperror.Internal("similar search").Wrap(err)
			}
			var lastCompletedSegID int64
			var nextCur similarCursor
			scanned := 0
			moreRows := false
			for rows.Next() {
				var segID int64
				var tid, vid, title, lib, text, lang string
				var seq, track int
				var st, en float64
				if err := rows.Scan(&segID, &tid, &vid, &title, &lib, &seq, &text, &st, &en, &lang, &track); err != nil {
					_ = rows.Close()
					return nil, httperror.Internal("scan similar segment").Wrap(err)
				}
				scanned++
				if scanned > candCap || len(out) >= limit {
					moreRows = true
					if lastCompletedSegID > 0 {
						nextCur = similarCursor{Phase: "s", SegID: lastCompletedSegID}
					}
					break
				}
				spans := FindSpans(text, b.Query, wantExact, wantFolded, wantFuzzy)
				startIdx := 0
				if cur.SpanIdx > 0 && segID == cur.SegID {
					startIdx = cur.SpanIdx
				}
				midStopped := false
				for idx := startIdx; idx < len(spans); idx++ {
					sp := spans[idx]
					k := fmt.Sprintf("%s:%d:%d", tid, seq, sp.CharStart)
					if _, dup := seen[k]; dup {
						continue
					}
					if len(out) >= limit {
						moreRows = true
						nextCur = similarCursor{Phase: "s", SegID: segID, SpanIdx: idx}
						midStopped = true
						break
					}
					seen[k] = struct{}{}
					out = append(out, SimilarMatch{
						TranscriptID: tid, VideoID: vid, VideoTitle: title, LibraryID: lib,
						SegmentSeq: seq, CharStart: sp.CharStart, CharLen: sp.CharLen,
						MatchedText: sp.Matched, Context: text, MatchKind: sp.Kind,
						StartSec: st, EndSec: en, Language: lang, Direction: Direction(lang),
						ClipURL: signClip(vid, lib, track, st, en),
					})
				}
				if midStopped {
					break
				}
				lastCompletedSegID = segID
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				if isStatementTimeout(err) {
					return nil, httperror.Unavailable(5).With("code", "timeout")
				}
				return nil, httperror.Internal("similar search").Wrap(err)
			}
			_ = rows.Close()
			if moreRows && nextCur.SegID > 0 {
				nextCursor = encodeSimilarCursor(nextCur)
			}
		}
	}

	for i := range out {
		out[i].ID = matchKey(out[i])
	}
	return map[string]any{
		"items":       out,
		"total":       len(out),
		"next_cursor": nextCursor,
	}, nil
}

// matchKey is a match's key on a screen: where it is (transcript, sentence, span) and its
// flag, which Fix checked reads back (SimilarApplyIn.Keys).
func matchKey(m SimilarMatch) string {
	k := fmt.Sprintf("%s:%d:%d:%d", m.TranscriptID, m.SegmentSeq, m.CharStart, m.CharLen)
	if m.FlagID != nil {
		k += ":" + *m.FlagID
	}
	return k
}

// ApplySimilarItem is one selected span in ApplySimilarBody.
type ApplySimilarItem struct {
	TranscriptID string `json:"transcript_id"`
	SegmentSeq   int    `json:"segment_seq"`
	CharStart    int    `json:"char_start"`
	CharLen      int    `json:"char_len"`
	Before       string `json:"before"`
	FlagID       string `json:"flag_id"`
}

// ApplySimilarBody is POST /api/review/similar/apply's request body.
type ApplySimilarBody struct {
	Replacement string             `json:"replacement"`
	Items       []ApplySimilarItem `json:"items"`
	CreateRule  *RuleBody          `json:"create_rule"`
}

// SimilarFix is the similar screen's fix form: the replacement, and whether to save the
// search as a rule too (suggested in review, for the library searched, else the home).
type SimilarFix struct {
	Replacement string `json:"replacement"`
	SaveRule    bool   `json:"save_rule"`
}

// SimilarApplyIn is review.similar_apply's input: the old route's body, or, from the similar
// screen (Fix checked), the keys of the checked matches with the search they came from.
type SimilarApplyIn struct {
	ApplySimilarBody
	Keys     []string    `json:"keys"`
	Query    string      `json:"query"`
	Library  string      `json:"library"`
	Language string      `json:"language"`
	Fix      *SimilarFix `json:"fix"`
}

// similarApplyLibraries are the libraries of the transcripts a Fix checked touches, and the
// library of the rule it saves.
func similarApplyLibraries(ctx context.Context, db *sql.DB, in *SimilarApplyIn) ([]uuid.UUID, error) {
	var tids []string
	for _, it := range in.Items {
		if _, err := uuid.Parse(it.TranscriptID); err == nil {
			tids = append(tids, it.TranscriptID)
		}
	}
	for _, k := range in.Keys {
		if it, ok := itemOfKey(k); ok {
			tids = append(tids, it.TranscriptID)
		}
	}
	out := []uuid.UUID{}
	if len(tids) > 0 {
		libs, err := librariesOf(ctx, db, `SELECT DISTINCT v.library_id::text FROM transcripts t
			JOIN videos v ON v.id = t.video_id WHERE t.id::text = ANY($1)`, pq.StringArray(tids))
		if err != nil {
			return nil, err
		}
		out = append(out, libs...)
	}
	if r := in.CreateRule; r != nil {
		out = append(out, ruleLibrary(r.Scope, r.ScopeID)...)
	}
	if in.Fix != nil && in.Fix.SaveRule {
		out = append(out, ruleLibrary(screenRuleScope(in.Library), in.Library)...)
	}
	return out, nil
}

// screenRuleScope is the scope of the rule the similar screen saves: the library searched,
// else the home.
func screenRuleScope(lib string) string {
	if lib != "" {
		return "library"
	}
	return "global"
}

// itemOfKey reads a match's key back.
func itemOfKey(k string) (ApplySimilarItem, bool) {
	parts := strings.Split(k, ":")
	if len(parts) != 4 && len(parts) != 5 {
		return ApplySimilarItem{}, false
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		return ApplySimilarItem{}, false
	}
	seq, e1 := strconv.Atoi(parts[1])
	cs, e2 := strconv.Atoi(parts[2])
	cl, e3 := strconv.Atoi(parts[3])
	if e1 != nil || e2 != nil || e3 != nil || seq < 0 || cs < 0 || cl <= 0 {
		return ApplySimilarItem{}, false
	}
	it := ApplySimilarItem{TranscriptID: parts[0], SegmentSeq: seq, CharStart: cs, CharLen: cl}
	if len(parts) == 5 {
		if _, err := uuid.Parse(parts[4]); err != nil {
			return ApplySimilarItem{}, false
		}
		it.FlagID = parts[4]
	}
	return it, true
}

// itemsOfKeys reads the checked matches back: each one's words as the sentence has them
// now, and, when the search no longer finds them there, stale (skipped, as an edit whose
// words changed is).
func itemsOfKeys(ctx context.Context, tx *sql.Tx, keys []string, query string) ([]ApplySimilarItem, int, error) {
	var out []ApplySimilarItem
	stale := 0
	for _, k := range keys {
		it, ok := itemOfKey(k)
		if !ok {
			stale++
			continue
		}
		var text string
		err := tx.QueryRowContext(ctx, `SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = $2`,
			it.TranscriptID, it.SegmentSeq).Scan(&text)
		if errors.Is(err, sql.ErrNoRows) {
			stale++
			continue
		}
		if err != nil {
			return nil, 0, err
		}
		rs := []rune(text)
		if it.CharStart+it.CharLen > len(rs) {
			stale++
			continue
		}
		it.Before = string(rs[it.CharStart : it.CharStart+it.CharLen])
		found := it.FlagID != ""
		for _, sp := range FindSpans(text, query, true, true, true) {
			found = found || sp.CharStart == it.CharStart && sp.CharLen == it.CharLen
		}
		if !found {
			stale++
			continue
		}
		out = append(out, it)
	}
	return out, stale, nil
}

// ApplySimilar is review.similar_apply (POST /api/review/similar/apply), Find Similar's Fix
// checked: at most 500 matches, applied in one transaction as one batch (one batch_id,
// monotonic batch_seq) with the op's audit row, sorted by (transcript_id ASC, segment_seq
// ASC, char_start DESC) for deadlock-free locking and safe multi-match segment edits. A
// match whose words changed meanwhile is skipped (skipped_stale); any flag_id must belong
// to the target segment. Its undo reverses the batch.
func (s *Service) ApplySimilar(ctx context.Context, c *hostops.Caller, in *SimilarApplyIn) (any, any, error) {
	b := in.ApplySimilarBody
	tx := c.Tx
	stale := 0
	if in.Fix != nil {
		b.Replacement = in.Fix.Replacement
		if in.Fix.SaveRule {
			b.CreateRule = &RuleBody{Scope: screenRuleScope(in.Library), ScopeID: in.Library, Language: in.Language,
				Wrong: in.Query, RightText: in.Fix.Replacement, MatchMode: "folded", Action: "suggest"}
		}
	}
	if len(in.Keys) > MaxApplySimilarItems {
		return nil, nil, httperror.BadRequest(fmt.Sprintf("at most %d items per request", MaxApplySimilarItems)).
			With("code", "invalid").With("field", "items")
	}
	if len(in.Keys) > 0 {
		if strings.TrimSpace(in.Query) == "" {
			return nil, nil, httperror.BadRequest("query is required").With("code", "invalid").With("field", "query")
		}
		items, n, err := itemsOfKeys(ctx, tx, in.Keys, strings.TrimSpace(in.Query))
		if err != nil {
			return nil, nil, httperror.Internal("checked matches").Wrap(err)
		}
		b.Items, stale = append(b.Items, items...), n
		if len(b.Items) == 0 && stale > 0 {
			return map[string]any{"batch_id": nil, "applied": 0, "skipped_stale": stale, "failed": 0, "rule_id": nil}, nil, nil
		}
	}
	b.Replacement = strings.TrimSpace(b.Replacement)
	if b.Replacement == "" {
		return nil, nil, httperror.BadRequest("replacement is required").With("code", "text_required")
	}
	if len(b.Items) == 0 {
		return nil, nil, httperror.BadRequest("items cannot be empty").With("code", "invalid").With("field", "items")
	}
	if len(b.Items) > MaxApplySimilarItems {
		return nil, nil, httperror.BadRequest(fmt.Sprintf("at most %d items per request", MaxApplySimilarItems)).
			With("code", "invalid").With("field", "items")
	}
	if b.CreateRule != nil {
		if b.CreateRule.RightText == "" {
			b.CreateRule.RightText = b.Replacement
		}
		if field, why := b.CreateRule.validate(); field != "" {
			return nil, nil, httperror.BadRequest(field+": "+why).With("code", "invalid").With("field", field)
		}
	}

	// Deterministic lock order + right-to-left within each segment so multiple matches in one
	// segment all succeed without shifting earlier offsets.
	items := make([]ApplySimilarItem, len(b.Items))
	copy(items, b.Items)
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].TranscriptID != items[j].TranscriptID {
			return items[i].TranscriptID < items[j].TranscriptID
		}
		if items[i].SegmentSeq != items[j].SegmentSeq {
			return items[i].SegmentSeq < items[j].SegmentSeq
		}
		if items[i].CharStart != items[j].CharStart {
			return items[i].CharStart > items[j].CharStart
		}
		return items[i].CharLen > items[j].CharLen
	})

	batchID := uuid.NewString()
	batchSeq := 0
	applied, skipped := 0, stale
	now := s.now()
	var prevSegKey string
	lastStart := -1
	// each match in a savepoint: a stale one is skipped, the rest go on
	for i, it := range items {
		if ctx.Err() != nil {
			return nil, nil, httperror.Internal("cancelled").Wrap(ctx.Err())
		}
		if _, err := uuid.Parse(it.TranscriptID); err != nil || it.CharStart < 0 || it.CharLen <= 0 {
			skipped++
			continue
		}
		if it.FlagID != "" {
			if _, err := uuid.Parse(it.FlagID); err != nil {
				skipped++
				continue
			}
		}
		segKey := fmt.Sprintf("%s:%d", it.TranscriptID, it.SegmentSeq)
		if segKey == prevSegKey && lastStart >= 0 && it.CharStart+it.CharLen > lastStart {
			// Overlapping or duplicate span within the same segment (iterating right-to-left).
			skipped++
			continue
		}
		sp := fmt.Sprintf("sp_sim_%d", i)
		if _, err := tx.ExecContext(ctx, "SAVEPOINT "+sp); err != nil {
			return nil, nil, httperror.Internal("savepoint").Wrap(err)
		}
		undo := func() {
			_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+sp)
			_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT "+sp)
			skipped++
		}
		if it.FlagID != "" {
			var belongs bool
			err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM word_flags
				WHERE id = $1 AND transcript_id = $2 AND segment_seq = $3 AND status IN ('open', 'skipped'))`,
				it.FlagID, it.TranscriptID, it.SegmentSeq).Scan(&belongs)
			if err != nil || !belongs {
				undo()
				continue
			}
		}
		_, err := transcript.ApplyEdit(ctx, tx, transcript.Edit{
			TranscriptID: it.TranscriptID,
			SegmentSeq:   it.SegmentSeq,
			CharStart:    it.CharStart,
			CharLen:      it.CharLen,
			Before:       it.Before,
			After:        b.Replacement,
			FlagID:       it.FlagID,
			UserID:       c.UserID,
			BatchID:      batchID,
			BatchSeq:     batchSeq + 1,
		})
		if err != nil {
			undo()
			continue
		}
		if it.FlagID != "" {
			res, err := tx.ExecContext(ctx, `UPDATE word_flags SET status = 'corrected', resolution = $2,
				resolved_by = $3, resolved_at = $4, locked_by = NULL, locked_until = NULL
				WHERE id = $1 AND transcript_id = $5 AND segment_seq = $6`,
				it.FlagID, b.Replacement, nullable(c.UserID), now, it.TranscriptID, it.SegmentSeq)
			var n int64
			if err == nil {
				n, err = res.RowsAffected()
			}
			if err != nil || n != 1 {
				undo()
				continue
			}
		}
		if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT "+sp); err != nil {
			return nil, nil, httperror.Internal("savepoint").Wrap(err)
		}
		batchSeq++
		prevSegKey = segKey
		lastStart = it.CharStart
		applied++
	}

	var ruleID any
	if b.CreateRule != nil {
		var savedID string
		if err := tx.QueryRowContext(ctx, `INSERT INTO correction_rules
			(id, scope, scope_id, language, wrong, wrong_key, right_text, match_mode, action, enabled, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, true, $10)
			ON CONFLICT (scope, owner, language, wrong_key, match_mode)
			DO UPDATE SET right_text = excluded.right_text, action = excluded.action, enabled = true, updated_at = now()
			RETURNING id::text`,
			uuid.NewString(), b.CreateRule.Scope, b.CreateRule.scopeIDParam(), b.CreateRule.Language,
			b.CreateRule.Wrong, FoldKey(b.CreateRule.Wrong), b.CreateRule.RightText,
			b.CreateRule.MatchMode, b.CreateRule.Action, nullable(c.UserID)).Scan(&savedID); err != nil {
			// one transaction: nothing of the fix is kept
			return nil, nil, httperror.Internal("save rule").Wrap(err).With("rule_failed", true)
		}
		ruleID = savedID
	}
	c.Note([]string{batchID}, map[string]int{"applied": applied, "skipped": skipped})
	var undo any
	if applied > 0 {
		undo = map[string]any{"batch_id": batchID}
	}
	return map[string]any{
		"batch_id":      batchID,
		"applied":       applied,
		"skipped_stale": skipped,
		"failed":        0,
		"rule_id":       ruleID,
	}, undo, nil
}
