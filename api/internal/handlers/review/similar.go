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

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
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

// applySimilarChunkSize bounds how many edits run in a single DB transaction; all chunks
// share one batch_id and monotonic batch_seq. (A var so tests can exercise multi-chunk errors.)
var applySimilarChunkSize = 50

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
	qKey := Key(q)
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
		coreKey := Key(core)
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
}

type similarCursor struct {
	SegID   int64 `json:"s"`
	SpanIdx int   `json:"i,omitempty"` // 0 = start after SegID (s.id > SegID); >0 = resume at SegID from span index SpanIdx
}

// SimilarMatch is one candidate match returned for bulk review with audio.
type SimilarMatch struct {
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
func tsLexeme(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// buildSimilarTSQuery constructs a safe Postgres tsquery expression for narrowing segments
// through a GIN index. Multi-word queries join tokens with <-> (phrase adjacency); fuzzy
// single-word terms OR in dictionary neighbors (and a 3-rune prefix fallback when search_terms
// has no entries yet).
func buildSimilarTSQuery(words []string, extraTerms []string, prefixFallback string) string {
	var branches []string
	var clean []string
	for _, w := range words {
		if tok := tsLexeme(w); tok != "" {
			clean = append(clean, tok)
		}
	}
	if len(clean) == 1 {
		branches = append(branches, clean[0])
	} else if len(clean) > 1 {
		branches = append(branches, "("+strings.Join(clean, " <-> ")+")")
	}
	seen := map[string]struct{}{}
	for _, b := range branches {
		seen[b] = struct{}{}
	}
	for _, t := range extraTerms {
		tok := tsLexeme(t)
		if tok == "" {
			continue
		}
		if _, dup := seen[tok]; dup {
			continue
		}
		seen[tok] = struct{}{}
		branches = append(branches, tok)
	}
	if prefixFallback != "" {
		if tok := tsLexeme(prefixFallback); len([]rune(tok)) >= 3 {
			br := tok + ":*"
			if _, dup := seen[br]; !dup {
				branches = append(branches, br)
			}
		}
	}
	return strings.Join(branches, " | ")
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

// lookupShownTerms finds corpus spellings in search_terms for exact folded key matches when
// falling back to the un-normalized search_tsv index.
func lookupShownTerms(ctx context.Context, tx *sql.Tx, qKey, libraryID string) ([]string, error) {
	if qKey == "" {
		return nil, nil
	}
	where := []string{"term = $1"}
	args := []any{qKey}
	if libraryID != "" {
		args = append(args, libraryID)
		where = append(where, fmt.Sprintf("library_id = $%d", len(args)))
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT DISTINCT shown FROM search_terms WHERE `+strings.Join(where, " AND ")+` LIMIT 100`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var showns []string
	for rows.Next() {
		var shown string
		if err := rows.Scan(&shown); err != nil {
			return nil, err
		}
		if shown != "" {
			showns = append(showns, shown)
		}
	}
	return showns, rows.Err()
}

// SearchSimilar implements POST /api/review/similar/search with indexed candidate narrowing,
// keyset pagination, and SET LOCAL statement_timeout.
func (h *Handler) SearchSimilar(w http.ResponseWriter, r *http.Request) {
	p, ok := gate(w, r)
	if !ok {
		return
	}
	var b SimilarSearchBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		httperror.Write(w, r, httperror.BadRequest("a JSON body").With("code", "bad_body"))
		return
	}
	b.Query = strings.TrimSpace(b.Query)
	if b.Query == "" {
		httperror.Write(w, r, httperror.BadRequest("query is required").With("code", "invalid").With("field", "query"))
		return
	}
	if b.LibraryID != "" {
		if _, err := uuid.Parse(b.LibraryID); err != nil {
			httperror.Write(w, r, httperror.BadRequest("library_id must be a UUID"))
			return
		}
	}
	var cur similarCursor
	if b.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(b.Cursor)
		if err != nil || json.Unmarshal(raw, &cur) != nil || cur.SegID < 0 || cur.SpanIdx < 0 || (cur.SpanIdx > 0 && cur.SegID == 0) {
			httperror.Write(w, r, httperror.BadRequest("bad cursor").With("code", "invalid").With("field", "cursor"))
			return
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

	ctx := r.Context()
	tx, err := h.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		httperror.Write(w, r, httperror.Internal("begin similar search").Wrap(err))
		return
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "SET LOCAL statement_timeout = '"+similarSearchTimeout+"'"); err != nil {
		httperror.Write(w, r, httperror.Internal("set timeout").Wrap(err))
		return
	}

	qKey := Key(b.Query)
	seen := map[string]struct{}{}
	out := []SimilarMatch{}

	signClip := func(vid, lib string, track int, start, end float64) string {
		if h.Signer == nil {
			return ""
		}
		a, c := SegmentClipWindow(start, end, nil, nil)
		raw := fmt.Sprintf("/stream/clip/%s?track=%d&start=%s&end=%s&mode=segment", vid, track,
			strconv.FormatFloat(a, 'f', 2, 64), strconv.FormatFloat(c, 'f', 2, 64))
		u, _, err := h.Signer.SignStreamURL(raw, vid, p.UserID, lib, ClipTTL)
		if err != nil {
			return ""
		}
		return u
	}

	// 1. Open word_flags matching the folded key (fast indexed lookup on first page).
	if wantFlags && cur.SegID == 0 && cur.SpanIdx == 0 && qKey != "" && len(out) < limit {
		where := []string{"f.status = 'open'", "f.kind = 'word'", "f.key = $1"}
		args := []any{qKey}
		if b.Language != "" {
			args = append(args, b.Language)
			where = append(where, fmt.Sprintf("f.language = $%d", len(args)))
		}
		if b.LibraryID != "" {
			args = append(args, b.LibraryID)
			where = append(where, fmt.Sprintf("f.library_id = $%d", len(args)))
		}
		args = append(args, limit)
		rows, err := tx.QueryContext(ctx, `SELECT f.id::text, f.transcript_id::text, f.video_id::text,
			COALESCE(`+videotitle.SQL("v.title", "v.filename")+`, ''), f.library_id::text,
			f.segment_seq, f.char_start, f.char_len, f.original, f.context,
			COALESCE(f.start_sec, s.start_sec, 0), COALESCE(f.end_sec, s.end_sec, 0),
			f.language, COALESCE(a.track_index, 0)
			FROM word_flags f
			LEFT JOIN videos v ON v.id = f.video_id
			LEFT JOIN transcripts t ON t.id = f.transcript_id
			LEFT JOIN transcript_segments s ON s.transcript_id = f.transcript_id AND s.seq = f.segment_seq
			LEFT JOIN audio_tracks a ON a.id = t.audio_track_id
			WHERE `+strings.Join(where, " AND ")+fmt.Sprintf(` ORDER BY f.priority DESC, f.id LIMIT $%d`, len(args)), args...)
		if err != nil {
			if isStatementTimeout(err) {
				httperror.Write(w, r, httperror.Unavailable(5).With("code", "timeout"))
				return
			}
			httperror.Write(w, r, httperror.Internal("similar word flags").Wrap(err))
			return
		}
		for rows.Next() && len(out) < limit {
			var fid, tid, vid, title, lib, orig, ctxText, lang string
			var seq, cs, cl, track int
			var st, en float64
			if err := rows.Scan(&fid, &tid, &vid, &title, &lib, &seq, &cs, &cl, &orig, &ctxText, &st, &en, &lang, &track); err != nil {
				_ = rows.Close()
				httperror.Write(w, r, httperror.Internal("scan similar word flag").Wrap(err))
				return
			}
			k := fmt.Sprintf("%s:%d:%d", tid, seq, cs)
			if _, dup := seen[k]; dup {
				continue
			}
			seen[k] = struct{}{}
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
				httperror.Write(w, r, httperror.Unavailable(5).With("code", "timeout"))
				return
			}
			httperror.Write(w, r, httperror.Internal("similar word flags").Wrap(err))
			return
		}
		_ = rows.Close()
	}

	// 2. Indexed active transcript_segments candidate narrowing with (segment_id, span_index)
	// keyset pagination. Narrow via existing per-video BM25 index (video_search_docs, slots
	// 0232/0234) when ready, or fall back to existing transcript_segments.search_tsv GIN.
	var nextCursor *string
	if (wantExact || wantFolded || wantFuzzy) && len(out) < limit {
		bm25Ready, err := searchindex.Ready(ctx, tx)
		if err != nil {
			httperror.Write(w, r, httperror.Internal("similar index check").Wrap(err))
			return
		}
		normWords := strings.Fields(textnorm.Normalize(b.Query))
		var fuzzyTerms, fuzzyShown []string
		if wantFuzzy && len(normWords) == 1 && len([]rune(qKey)) >= 4 {
			fuzzyTerms, fuzzyShown, err = lookupFuzzyTerms(ctx, tx, qKey, b.LibraryID)
			if err != nil && !isStatementTimeout(err) {
				httperror.Write(w, r, httperror.Internal("similar fuzzy terms").Wrap(err))
				return
			}
		} else if !bm25Ready && wantFolded && len(normWords) == 1 && qKey != "" {
			fuzzyShown, err = lookupShownTerms(ctx, tx, qKey, b.LibraryID)
			if err != nil && !isStatementTimeout(err) {
				httperror.Write(w, r, httperror.Internal("similar folded terms").Wrap(err))
				return
			}
		}

		// Build fallback tsquery for the existing search_tsv GIN index.
		var fallbackTSQ string
		if wantExact && !wantFolded && !wantFuzzy {
			fallbackTSQ = buildSimilarTSQuery(strings.Fields(b.Query), nil, "")
		} else if len(fuzzyShown) > 0 {
			fallbackTSQ = buildSimilarTSQuery(strings.Fields(b.Query), fuzzyShown, "")
		} else {
			var hints []string
			hints = append(hints, strings.Fields(b.Query)...)
			hints = append(hints, normWords...)
			prefixFallback := ""
			if (wantFolded || wantFuzzy) && len(normWords) == 1 {
				if rn := []rune(tsLexeme(normWords[0])); len(rn) >= 3 {
					prefixFallback = string(rn[:min(3, len(rn))])
				}
			}
			fallbackTSQ = buildSimilarTSQuery(nil, hints, prefixFallback)
		}

		where := []string{"t.is_active", "v.deleted_at IS NULL"}
		args := []any{}
		if b.Language != "" {
			args = append(args, b.Language)
			where = append(where, fmt.Sprintf("t.language = $%d", len(args)))
		}
		if b.LibraryID != "" {
			args = append(args, b.LibraryID)
			where = append(where, fmt.Sprintf("v.library_id = $%d", len(args)))
		}
		if cur.SegID > 0 {
			args = append(args, cur.SegID)
			if cur.SpanIdx > 0 {
				where = append(where, fmt.Sprintf("s.id >= $%d", len(args)))
			} else {
				where = append(where, fmt.Sprintf("s.id > $%d", len(args)))
			}
		}

		skipScan := false
		candCap := max(limit*4, 200)
		if bm25Ready {
			bm25Terms := append([]string(nil), normWords...)
			bm25Terms = append(bm25Terms, fuzzyTerms...)
			videoIDs, hasMissingDocs, err := lookupSimilarVideoIDs(ctx, tx, strings.Join(bm25Terms, " "), b.LibraryID, b.Language, maxSimilarVideos)
			if err != nil {
				if isStatementTimeout(err) {
					httperror.Write(w, r, httperror.Unavailable(5).With("code", "timeout"))
					return
				}
				httperror.Write(w, r, httperror.Internal("similar video search").Wrap(err))
				return
			}
			candCap = maxVideoSegmentScan
			switch {
			case !hasMissingDocs && len(videoIDs) == 0:
				skipScan = true
			case !hasMissingDocs:
				args = append(args, pq.Array(videoIDs))
				where = append(where, fmt.Sprintf("t.video_id = ANY($%d::uuid[])", len(args)))
			case len(videoIDs) > 0 && fallbackTSQ != "":
				args = append(args, pq.Array(videoIDs), fallbackTSQ)
				where = append(where, fmt.Sprintf("(t.video_id = ANY($%d::uuid[]) OR (NOT EXISTS (SELECT 1 FROM video_search_docs d WHERE d.video_id = t.video_id) AND s.search_tsv @@ to_tsquery('maktaba_search', $%d)))", len(args)-1, len(args)))
			case len(videoIDs) > 0:
				args = append(args, pq.Array(videoIDs))
				where = append(where, fmt.Sprintf("t.video_id = ANY($%d::uuid[])", len(args)))
			case fallbackTSQ != "":
				args = append(args, fallbackTSQ)
				where = append(where, fmt.Sprintf("NOT EXISTS (SELECT 1 FROM video_search_docs d WHERE d.video_id = t.video_id) AND s.search_tsv @@ to_tsquery('maktaba_search', $%d)", len(args)))
			default:
				skipScan = true
			}
		} else if fallbackTSQ != "" {
			args = append(args, fallbackTSQ)
			where = append(where, fmt.Sprintf("s.search_tsv @@ to_tsquery('maktaba_search', $%d)", len(args)))
		}

		if !skipScan {
			args = append(args, candCap+1)
			rows, err := tx.QueryContext(ctx, `SELECT s.id, t.id::text, t.video_id::text,
				COALESCE(`+videotitle.SQL("v.title", "v.filename")+`, ''), v.library_id::text,
				s.seq, s.text, s.start_sec, s.end_sec, COALESCE(t.language, 'ar'), COALESCE(a.track_index, 0)
				FROM transcript_segments s
				JOIN transcripts t ON t.id = s.transcript_id
				JOIN videos v ON v.id = t.video_id
				LEFT JOIN audio_tracks a ON a.id = t.audio_track_id
				WHERE `+strings.Join(where, " AND ")+fmt.Sprintf(` ORDER BY s.id ASC LIMIT $%d`, len(args)), args...)
			if err != nil {
				if isStatementTimeout(err) {
					httperror.Write(w, r, httperror.Unavailable(5).With("code", "timeout"))
					return
				}
				httperror.Write(w, r, httperror.Internal("similar search").Wrap(err))
				return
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
					httperror.Write(w, r, httperror.Internal("scan similar segment").Wrap(err))
					return
				}
				scanned++
				if scanned > candCap || len(out) >= limit {
					moreRows = true
					if lastCompletedSegID > 0 {
						nextCur = similarCursor{SegID: lastCompletedSegID}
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
						nextCur = similarCursor{SegID: segID, SpanIdx: idx}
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
					httperror.Write(w, r, httperror.Unavailable(5).With("code", "timeout"))
					return
				}
				httperror.Write(w, r, httperror.Internal("similar search").Wrap(err))
				return
			}
			_ = rows.Close()
			if moreRows && nextCur.SegID > 0 {
				cb, _ := json.Marshal(nextCur)
				enc := base64.RawURLEncoding.EncodeToString(cb)
				nextCursor = &enc
			}
		}
	}

	common.WriteJSON(w, r, http.StatusOK, map[string]any{
		"items":       out,
		"total":       len(out),
		"next_cursor": nextCursor,
	})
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

// ApplySimilar implements POST /api/review/similar/apply: bounds item count, sorts by
// (transcript_id ASC, segment_seq ASC, char_start DESC) for deadlock-free locking and safe
// multi-match segment edits, commits in chunks sharing one batch_id and monotonic batch_seq,
// verifies any flag_id belongs to the target segment, and returns the real rule_id on upsert.
func (h *Handler) ApplySimilar(w http.ResponseWriter, r *http.Request) {
	p, ok := gate(w, r)
	if !ok {
		return
	}
	var b ApplySimilarBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		httperror.Write(w, r, httperror.BadRequest("a JSON body").With("code", "bad_body"))
		return
	}
	b.Replacement = strings.TrimSpace(b.Replacement)
	if b.Replacement == "" {
		httperror.Write(w, r, httperror.BadRequest("replacement is required").With("code", "text_required"))
		return
	}
	if len(b.Items) == 0 {
		httperror.Write(w, r, httperror.BadRequest("items cannot be empty").With("code", "invalid").With("field", "items"))
		return
	}
	if len(b.Items) > MaxApplySimilarItems {
		httperror.Write(w, r, httperror.BadRequest(fmt.Sprintf("at most %d items per request", MaxApplySimilarItems)).
			With("code", "invalid").With("field", "items"))
		return
	}
	if b.CreateRule != nil {
		if b.CreateRule.RightText == "" {
			b.CreateRule.RightText = b.Replacement
		}
		if field, why := b.CreateRule.validate(); field != "" {
			httperror.Write(w, r, httperror.BadRequest(field+": "+why).With("code", "invalid").With("field", field))
			return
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

	// Split into chunks without breaking up items that belong to the same (transcript, segment).
	var chunks [][]ApplySimilarItem
	for i := 0; i < len(items); {
		end := min(i+applySimilarChunkSize, len(items))
		for end < len(items) &&
			items[end].TranscriptID == items[end-1].TranscriptID &&
			items[end].SegmentSeq == items[end-1].SegmentSeq {
			end++
		}
		chunks = append(chunks, items[i:end])
		i = end
	}

	ctx := r.Context()
	batchID := uuid.NewString()
	batchSeq := 0
	applied, skipped := 0, 0
	now := h.now()

	runChunk := func(chunkIdx int, chunk []ApplySimilarItem) (chunkApplied, chunkSkipped, nextSeq int, op string, err error) {
		tx, err := h.DB.BeginTx(ctx, nil)
		if err != nil {
			return 0, 0, batchSeq, "begin", err
		}
		defer func() { _ = tx.Rollback() }()
		nextSeq = batchSeq
		var prevSegKey string
		lastStart := -1
		for i, it := range chunk {
			if ctx.Err() != nil {
				return 0, 0, batchSeq, "cancelled", ctx.Err()
			}
			if _, err := uuid.Parse(it.TranscriptID); err != nil || it.CharStart < 0 || it.CharLen <= 0 {
				chunkSkipped++
				continue
			}
			if it.FlagID != "" {
				if _, err := uuid.Parse(it.FlagID); err != nil {
					chunkSkipped++
					continue
				}
			}
			segKey := fmt.Sprintf("%s:%d", it.TranscriptID, it.SegmentSeq)
			if segKey == prevSegKey && lastStart >= 0 && it.CharStart+it.CharLen > lastStart {
				// Overlapping or duplicate span within the same segment (iterating right-to-left).
				chunkSkipped++
				continue
			}
			sp := fmt.Sprintf("sp_sim_%d_%d", chunkIdx, i)
			if _, err := tx.ExecContext(ctx, "SAVEPOINT "+sp); err != nil {
				return 0, 0, batchSeq, "savepoint", err
			}
			if it.FlagID != "" {
				var belongs bool
				err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM word_flags
					WHERE id = $1 AND transcript_id = $2 AND segment_seq = $3 AND status IN ('open', 'skipped'))`,
					it.FlagID, it.TranscriptID, it.SegmentSeq).Scan(&belongs)
				if ctx.Err() != nil {
					return 0, 0, batchSeq, "cancelled", ctx.Err()
				}
				if err != nil || !belongs {
					_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+sp)
					_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT "+sp)
					chunkSkipped++
					continue
				}
			}
			nextSeq++
			_, err := transcript.ApplyEdit(ctx, tx, transcript.Edit{
				TranscriptID: it.TranscriptID,
				SegmentSeq:   it.SegmentSeq,
				CharStart:    it.CharStart,
				CharLen:      it.CharLen,
				Before:       it.Before,
				After:        b.Replacement,
				FlagID:       it.FlagID,
				UserID:       p.UserID,
				BatchID:      batchID,
				BatchSeq:     nextSeq,
			})
			if err != nil {
				if ctx.Err() != nil {
					return 0, 0, batchSeq, "cancelled", ctx.Err()
				}
				_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+sp)
				_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT "+sp)
				nextSeq--
				chunkSkipped++
				continue
			}
			if it.FlagID != "" {
				res, err := tx.ExecContext(ctx, `UPDATE word_flags SET status = 'corrected', resolution = $2,
					resolved_by = $3, resolved_at = $4, locked_by = NULL, locked_until = NULL
					WHERE id = $1 AND transcript_id = $5 AND segment_seq = $6`,
					it.FlagID, b.Replacement, nullable(p.UserID), now, it.TranscriptID, it.SegmentSeq)
				if ctx.Err() != nil {
					return 0, 0, batchSeq, "cancelled", ctx.Err()
				}
				var n int64
				if err == nil {
					n, err = res.RowsAffected()
				}
				if err != nil || n != 1 {
					_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+sp)
					_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT "+sp)
					nextSeq--
					chunkSkipped++
					continue
				}
			}
			if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT "+sp); err != nil {
				return 0, 0, batchSeq, "savepoint", err
			}
			prevSegKey = segKey
			lastStart = it.CharStart
			chunkApplied++
		}
		if err := tx.Commit(); err != nil {
			return 0, 0, batchSeq, "commit", err
		}
		return chunkApplied, chunkSkipped, nextSeq, "", nil
	}

	for chunkIdx, chunk := range chunks {
		ca, cs, nextSeq, op, err := runChunk(chunkIdx, chunk)
		if err != nil {
			failed := len(items) - applied - skipped
			httperror.Write(w, r, httperror.Internal(op).Wrap(err).
				With("batch_id", batchID).
				With("applied", applied).
				With("skipped_stale", skipped).
				With("failed", failed))
			return
		}
		applied += ca
		skipped += cs
		batchSeq = nextSeq
	}

	var ruleID any
	if b.CreateRule != nil {
		var savedID string
		if err := h.DB.QueryRowContext(ctx, `INSERT INTO correction_rules
			(id, scope, scope_id, language, wrong, wrong_key, right_text, match_mode, action, enabled, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, true, $10)
			ON CONFLICT (scope, owner, language, wrong_key, match_mode)
			DO UPDATE SET right_text = excluded.right_text, action = excluded.action, enabled = true, updated_at = now()
			RETURNING id::text`,
			uuid.NewString(), b.CreateRule.Scope, b.CreateRule.scopeIDParam(), b.CreateRule.Language,
			b.CreateRule.Wrong, Key(b.CreateRule.Wrong), b.CreateRule.RightText,
			b.CreateRule.MatchMode, b.CreateRule.Action, nullable(p.UserID)).Scan(&savedID); err != nil {
			httperror.Write(w, r, httperror.Internal("save rule").Wrap(err).
				With("batch_id", batchID).
				With("applied", applied).
				With("skipped_stale", skipped).
				With("failed", 0).
				With("rule_failed", true))
			return
		}
		ruleID = savedID
	}

	common.WriteJSON(w, r, http.StatusOK, map[string]any{
		"batch_id":      batchID,
		"applied":       applied,
		"skipped_stale": skipped,
		"failed":        0,
		"rule_id":       ruleID,
	})
}
