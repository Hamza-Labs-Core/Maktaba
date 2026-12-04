package review

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/videotitle"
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
// occurrences of query inside text. Returned offsets are Unicode code points.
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
		trimmed := strings.TrimFunc(sub, func(r rune) bool { return unicode.IsPunct(r) })
		if exact && (sub == q || trimmed == q) {
			out = append(out, SpanMatch{CharStart: a, CharLen: b - a, Matched: sub, Kind: "exact"})
			continue
		}
		if qKey == "" {
			continue
		}
		subKey := Key(sub)
		if folded && subKey == qKey {
			out = append(out, SpanMatch{CharStart: a, CharLen: b - a, Matched: sub, Kind: "folded"})
			continue
		}
		if fuzzy && len([]rune(qKey)) >= 4 && len([]rune(subKey)) >= 4 && damerau1(subKey, qKey) {
			out = append(out, SpanMatch{CharStart: a, CharLen: b - a, Matched: sub, Kind: "fuzzy"})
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

// SearchSimilar implements POST /api/review/similar/search.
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

	// 1. Open word_flags matching the folded key (fast indexed lookup).
	if wantFlags && qKey != "" && len(out) < limit {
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
		rows, err := h.DB.QueryContext(ctx, `SELECT f.id::text, f.transcript_id::text, f.video_id::text,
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
		if err == nil {
			for rows.Next() && len(out) < limit {
				var fid, tid, vid, title, lib, orig, ctxText, lang string
				var seq, cs, cl, track int
				var st, en float64
				if rows.Scan(&fid, &tid, &vid, &title, &lib, &seq, &cs, &cl, &orig, &ctxText, &st, &en, &lang, &track) != nil {
					continue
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
			_ = rows.Close()
		}
	}

	// 2. Active transcript segments scan (bounded), matched in Go with exact/folded/fuzzy
	// Arabic span extraction so it works identically on --locale=C databases.
	if (wantExact || wantFolded || wantFuzzy) && len(out) < limit {
		where := []string{"t.is_active"}
		args := []any{}
		if b.Language != "" {
			args = append(args, b.Language)
			where = append(where, fmt.Sprintf("t.language = $%d", len(args)))
		}
		if b.LibraryID != "" {
			args = append(args, b.LibraryID)
			where = append(where, fmt.Sprintf("v.library_id = $%d", len(args)))
		}
		// Narrow candidates with a safe SQL pre-filter when only exact matching is asked.
		if wantExact && !wantFolded && !wantFuzzy {
			args = append(args, b.Query)
			where = append(where, fmt.Sprintf("s.text LIKE '%%' || $%d || '%%'", len(args)))
		}
		scanCap := max(limit*20, 2000)
		args = append(args, scanCap)
		rows, err := h.DB.QueryContext(ctx, `SELECT t.id::text, t.video_id::text,
			COALESCE(`+videotitle.SQL("v.title", "v.filename")+`, ''), v.library_id::text,
			s.seq, s.text, s.start_sec, s.end_sec, COALESCE(t.language, 'ar'), COALESCE(a.track_index, 0)
			FROM transcript_segments s
			JOIN transcripts t ON t.id = s.transcript_id
			JOIN videos v ON v.id = t.video_id
			LEFT JOIN audio_tracks a ON a.id = t.audio_track_id
			WHERE `+strings.Join(where, " AND ")+fmt.Sprintf(` ORDER BY t.video_id, s.seq LIMIT $%d`, len(args)), args...)
		if err != nil {
			httperror.Write(w, r, httperror.Internal("similar search").Wrap(err))
			return
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() && len(out) < limit {
			var tid, vid, title, lib, text, lang string
			var seq, track int
			var st, en float64
			if rows.Scan(&tid, &vid, &title, &lib, &seq, &text, &st, &en, &lang, &track) != nil {
				continue
			}
			for _, sp := range FindSpans(text, b.Query, wantExact, wantFolded, wantFuzzy) {
				if len(out) >= limit {
					break
				}
				k := fmt.Sprintf("%s:%d:%d", tid, seq, sp.CharStart)
				if _, dup := seen[k]; dup {
					continue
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
		}
	}

	common.WriteJSON(w, r, http.StatusOK, map[string]any{"items": out, "total": len(out)})
}

// ApplySimilarBody is POST /api/review/similar/apply's request body.
type ApplySimilarBody struct {
	Replacement string `json:"replacement"`
	Items       []struct {
		TranscriptID string `json:"transcript_id"`
		SegmentSeq   int    `json:"segment_seq"`
		CharStart    int    `json:"char_start"`
		CharLen      int    `json:"char_len"`
		Before       string `json:"before"`
		FlagID       string `json:"flag_id"`
	} `json:"items"`
	CreateRule *RuleBody `json:"create_rule"`
}

// ApplySimilar implements POST /api/review/similar/apply: applies all selected matches
// under one undoable batch_id, skipping stale segments via savepoints, and optionally
// saves a learned correction rule.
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
		httperror.Write(w, r, httperror.BadRequest("items cannot be empty").With("code", "invalid"))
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
	ctx := r.Context()
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("begin").Wrap(err))
		return
	}
	defer func() { _ = tx.Rollback() }()

	batchID := uuid.NewString()
	applied, skipped := 0, 0
	now := h.now()
	for i, it := range b.Items {
		if _, err := uuid.Parse(it.TranscriptID); err != nil || it.CharStart < 0 || it.CharLen <= 0 {
			skipped++
			continue
		}
		sp := fmt.Sprintf("sp_sim_%d", i)
		if _, err := tx.ExecContext(ctx, "SAVEPOINT "+sp); err != nil {
			httperror.Write(w, r, httperror.Internal("savepoint").Wrap(err))
			return
		}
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
		})
		if err != nil {
			_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+sp)
			skipped++
			continue
		}
		if it.FlagID != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE word_flags SET status = 'corrected', resolution = $2,
				resolved_by = $3, resolved_at = $4, locked_by = NULL, locked_until = NULL
				WHERE id = $1`, it.FlagID, b.Replacement, nullable(p.UserID), now); err != nil {
				_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+sp)
				skipped++
				continue
			}
		}
		_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT "+sp)
		applied++
	}

	var ruleID any
	if b.CreateRule != nil {
		id := uuid.NewString()
		if _, err := tx.ExecContext(ctx, `INSERT INTO correction_rules
			(id, scope, scope_id, language, wrong, wrong_key, right_text, match_mode, action, enabled, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, true, $10)
			ON CONFLICT (scope, owner, language, wrong_key, match_mode)
			DO UPDATE SET right_text = excluded.right_text, action = excluded.action, enabled = true, updated_at = now()`,
			id, b.CreateRule.Scope, b.CreateRule.scopeIDParam(), b.CreateRule.Language,
			b.CreateRule.Wrong, Key(b.CreateRule.Wrong), b.CreateRule.RightText,
			b.CreateRule.MatchMode, b.CreateRule.Action, nullable(p.UserID)); err != nil {
			httperror.Write(w, r, httperror.Internal("save rule").Wrap(err))
			return
		}
		ruleID = id
	}
	if err := tx.Commit(); err != nil {
		httperror.Write(w, r, httperror.Internal("commit").Wrap(err))
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{
		"batch_id":      batchID,
		"applied":       applied,
		"skipped_stale": skipped,
		"rule_id":       ruleID,
	})
}

// Nullable helper for sql scans in rules/similar when needed.
var _ = sql.ErrNoRows
