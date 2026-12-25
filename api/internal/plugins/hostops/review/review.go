package review

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/videotitle"
)

// LockFor is how long opening a flag holds it for the reviewer.
const LockFor = 5 * time.Minute

// ClipPad is the audio kept either side of the word; ClipMax the longest clip.
const (
	ClipPad = 1.5
	ClipMax = 12.0
)

// rtl are the languages written right to left (the sentence's direction in the apps).
var rtl = map[string]bool{"ar": true, "fa": true, "ur": true, "he": true, "ps": true, "yi": true, "ckb": true, "sd": true, "ug": true}

// Direction is a language's writing direction.
func Direction(lang string) string {
	base := strings.ToLower(strings.SplitN(strings.SplitN(lang, "-", 2)[0], "_", 2)[0])
	if rtl[base] {
		return "rtl"
	}
	return "ltr"
}

// Span is the flagged word of a sentence as a screen's transcript_line marks it.
type Span struct {
	CharStart int      `json:"char_start"`
	CharLen   int      `json:"char_len"`
	Reasons   []string `json:"reasons"`
}

// Flag is a word_flags row as the apps read it.
type Flag struct {
	ID           string          `json:"id"`
	Kind         string          `json:"kind"`
	TranscriptID string          `json:"transcript_id"`
	VideoID      string          `json:"video_id"`
	VideoTitle   string          `json:"video_title"`
	LibraryID    string          `json:"library_id"`
	SegmentSeq   int             `json:"segment_seq"`
	WordIndex    int             `json:"word_index"`
	WordCount    int             `json:"word_count"`
	CharStart    int             `json:"char_start"`
	CharLen      int             `json:"char_len"`
	StartSec     *float64        `json:"start_sec"`
	EndSec       *float64        `json:"end_sec"`
	Original     string          `json:"original"`
	Context      string          `json:"context"`
	Language     string          `json:"language"`
	Direction    string          `json:"direction"`
	Reasons      []string        `json:"reasons"`
	Scores       json.RawMessage `json:"scores"`
	Priority     float64         `json:"priority"`
	Candidates   json.RawMessage `json:"candidates"`
	Key          string          `json:"key"`
	Status       string          `json:"status"`
	Resolution   *string         `json:"resolution"`
	LockedBy     *string         `json:"locked_by"`
	LockedByName *string         `json:"locked_by_name"`
	LockedUntil  *time.Time      `json:"locked_until"`
	CreatedAt    time.Time       `json:"created_at"`
	// Span is the word in its sentence (char_start, char_len, reasons), for a screen.
	Span Span `json:"span"`
}

var flagCols = `f.id::text, f.kind, f.transcript_id::text, f.video_id::text, COALESCE(` + videotitle.SQL("v.title", "v.filename") + `, ''),
	f.library_id::text, f.segment_seq, f.word_index, f.word_count, f.char_start, f.char_len,
	f.start_sec, f.end_sec, f.original, f.context, f.language, f.reasons, f.scores, f.priority,
	f.candidates, f.key, f.status, f.resolution, f.locked_by::text, u.username, f.locked_until, f.created_at`

const flagFrom = ` FROM word_flags f LEFT JOIN videos v ON v.id = f.video_id LEFT JOIN users u ON u.id = f.locked_by`

type scanner interface{ Scan(dest ...any) error }

func scanFlag(s scanner) (Flag, error) {
	var f Flag
	var start, end sql.NullFloat64
	var reasons pq.StringArray
	var scores, cands []byte
	err := s.Scan(&f.ID, &f.Kind, &f.TranscriptID, &f.VideoID, &f.VideoTitle, &f.LibraryID,
		&f.SegmentSeq, &f.WordIndex, &f.WordCount, &f.CharStart, &f.CharLen, &start, &end,
		&f.Original, &f.Context, &f.Language, &reasons, &scores, &f.Priority, &cands, &f.Key,
		&f.Status, &f.Resolution, &f.LockedBy, &f.LockedByName, &f.LockedUntil, &f.CreatedAt)
	if err != nil {
		return f, err
	}
	if start.Valid {
		f.StartSec = &start.Float64
	}
	if end.Valid {
		f.EndSec = &end.Float64
	}
	f.Reasons = []string(reasons)
	if f.Reasons == nil {
		f.Reasons = []string{}
	}
	f.Scores, f.Candidates = json.RawMessage(nonEmpty(scores, "{}")), json.RawMessage(nonEmpty(cands, "[]"))
	f.Direction = Direction(f.Language)
	f.Span = Span{CharStart: f.CharStart, CharLen: f.CharLen, Reasons: f.Reasons}
	return f, nil
}

func nonEmpty(b []byte, def string) []byte {
	if len(b) == 0 {
		return []byte(def)
	}
	return b
}

type cursor struct {
	P  float64 `json:"p"`
	ID string  `json:"id"`
}

// FlagsIn is review.flags's input (GET /api/review/flags's query).
type FlagsIn struct {
	Status     string `json:"status"`
	Library    string `json:"library"`
	Video      string `json:"video"`
	Language   string `json:"language"`
	Reason     string `json:"reason"`
	Kind       string `json:"kind"`
	ShowLocked bool   `json:"show_locked"`
	Limit      int    `json:"limit"`
	Cursor     string `json:"cursor"`
}

// Flags is review.flags: the suspect words by priority, cursor paged; a reviewer's only of
// their libraries.
func (s *Service) Flags(ctx context.Context, c *hostops.Caller, in *FlagsIn) (any, error) {
	status := in.Status
	if status == "" {
		status = "open"
	}
	if !oneOf(Statuses, status) {
		return nil, httperror.InvalidQuery("unknown status").With("code", "unknown_status")
	}
	limit := in.Limit
	if limit == 0 {
		limit = 50
	}
	limit = max(1, min(limit, 100))
	where := []string{"f.status = $1"}
	args := []any{status}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	for _, f := range []struct{ name, val, cond string }{
		{"library", in.Library, "f.library_id = $%d"}, {"video", in.Video, "f.video_id = $%d"}, {"language", in.Language, "f.language = $%d"},
	} {
		if f.val != "" {
			if f.name != "language" {
				if _, err := uuid.Parse(f.val); err != nil {
					return nil, httperror.InvalidQuery(f.name + " is not an id")
				}
			}
			add(f.cond, f.val)
		}
	}
	if set, ok := scoped(c); ok {
		add("f.library_id::text = ANY($%d)", set)
	}
	if in.Reason != "" {
		if !oneOf(Reasons, in.Reason) {
			return nil, httperror.InvalidQuery("unknown reason").With("code", "unknown_reason")
		}
		add("$%d = ANY(f.reasons)", in.Reason)
	}
	if in.Kind != "" {
		add("f.kind = $%d", in.Kind)
	}
	if !in.ShowLocked {
		args = append(args, s.now(), c.UserID)
		where = append(where, fmt.Sprintf("(f.locked_until IS NULL OR f.locked_until <= $%d OR f.locked_by::text = $%d)", len(args)-1, len(args)))
	}
	if in.Cursor != "" {
		var cur cursor
		raw, err := base64.RawURLEncoding.DecodeString(in.Cursor)
		if err != nil || json.Unmarshal(raw, &cur) != nil {
			return nil, httperror.InvalidQuery("bad cursor")
		}
		args = append(args, cur.P, cur.ID)
		where = append(where, fmt.Sprintf("(f.priority < $%d OR (f.priority = $%d AND f.id::text > $%d))", len(args)-1, len(args)-1, len(args)))
	}
	args = append(args, limit+1)
	rows, err := c.DB.QueryContext(ctx, `SELECT `+flagCols+flagFrom+` WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY f.priority DESC, f.id ASC LIMIT $%d`, len(args)), args...)
	if err != nil {
		return nil, httperror.Internal("list flags").Wrap(err)
	}
	defer func() { _ = rows.Close() }()
	items := []Flag{}
	for rows.Next() {
		f, err := scanFlag(rows)
		if err != nil {
			return nil, httperror.Internal("scan flag").Wrap(err)
		}
		items = append(items, f)
	}
	if err := rows.Err(); err != nil {
		return nil, httperror.Internal("list flags").Wrap(err)
	}
	out := map[string]any{"items": items, "next_cursor": nil}
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		b, _ := json.Marshal(cursor{P: last.Priority, ID: last.ID})
		out["items"], out["next_cursor"] = items, base64.RawURLEncoding.EncodeToString(b)
	}
	return out, nil
}

func loadFlag(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string, forUpdate bool) (Flag, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Flag{}, sql.ErrNoRows
	}
	sqlText := `SELECT ` + flagCols + flagFrom + ` WHERE f.id = $1`
	if forUpdate {
		sqlText += ` FOR UPDATE OF f`
	}
	return scanFlag(q.QueryRowContext(ctx, sqlText, id))
}

// Detail is a flag with its context.
type Detail struct {
	Flag
	Before         string        `json:"before"`
	After          string        `json:"after"`
	SameKeyOpen    int           `json:"same_key_open"`
	SameKeyPreview []SamePreview `json:"same_key_preview"`
	Verse          any           `json:"verse"`
	ReviewersNote  string        `json:"reviewers_note"`
}

// SamePreview is one of the other places a word is flagged.
type SamePreview struct {
	FlagID     string   `json:"flag_id"`
	VideoID    string   `json:"video_id"`
	VideoTitle string   `json:"video_title"`
	Context    string   `json:"context"`
	StartSec   *float64 `json:"start_sec"`
}

// IDIn is the input of an op on one row.
type IDIn struct {
	ID string `json:"id"`
}

// flagLibrary is the Libraries of an op on one flag.
func flagLibrary(ctx context.Context, db *sql.DB, in *IDIn) ([]uuid.UUID, error) {
	if _, err := uuid.Parse(in.ID); err != nil {
		return []uuid.UUID{}, nil
	}
	return libraryOf(ctx, db, `SELECT library_id::text FROM word_flags WHERE id = $1`, in.ID)
}

// sameKeyScope is the condition and argument that keep the other places of a word to the
// caller's libraries.
func sameKeyScope(c *hostops.Caller, n int) (string, []any) {
	if set, ok := scoped(c); ok {
		return fmt.Sprintf(" AND f.library_id::text = ANY($%d)", n), []any{set}
	}
	return "", nil
}

// Flag is review.flag: the flag with the sentence before and after, the other places of its
// word, and a 5-minute soft lock for the caller (unless someone else holds it). The lock is
// not a change of data, so the op is a read.
func (s *Service) Flag(ctx context.Context, c *hostops.Caller, in *IDIn) (any, error) {
	id := in.ID
	now := s.now()
	_, _ = c.DB.ExecContext(ctx, `UPDATE word_flags SET locked_by = $2, locked_until = $3
		WHERE id = $1 AND (locked_until IS NULL OR locked_until <= $4 OR locked_by = $2)`,
		id, c.UserID, now.Add(LockFor), now)
	f, err := loadFlag(ctx, c.DB, id, false)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httperror.NotFound("flag " + id)
	}
	if err != nil {
		return nil, httperror.Internal("load flag").Wrap(err)
	}
	d := Detail{Flag: f, SameKeyPreview: []SamePreview{}}
	_ = c.DB.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = $2 - 1), ''),
		COALESCE((SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = $2 + 1), '')`,
		f.TranscriptID, f.SegmentSeq).Scan(&d.Before, &d.After)
	if f.Key != "" {
		cond, extra := sameKeyScope(c, 4)
		args := append([]any{f.Key, f.Language, f.ID}, extra...)
		_ = c.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM word_flags f
			WHERE f.key = $1 AND f.language = $2 AND f.status = 'open' AND f.id <> $3`+cond, args...).Scan(&d.SameKeyOpen)
		rows, err := c.DB.QueryContext(ctx, `SELECT f.id::text, f.video_id::text, COALESCE(`+videotitle.SQL("v.title", "v.filename")+`, ''),
			f.context, f.start_sec FROM word_flags f LEFT JOIN videos v ON v.id = f.video_id
			WHERE f.key = $1 AND f.language = $2 AND f.status = 'open' AND f.id <> $3`+cond+`
			ORDER BY f.priority DESC, f.id LIMIT 5`, args...)
		if err == nil {
			for rows.Next() {
				var sp SamePreview
				var start sql.NullFloat64
				if rows.Scan(&sp.FlagID, &sp.VideoID, &sp.VideoTitle, &sp.Context, &start) == nil {
					if start.Valid {
						sp.StartSec = &start.Float64
					}
					d.SameKeyPreview = append(d.SameKeyPreview, sp)
				}
			}
			_ = rows.Close()
		}
	}
	var scores map[string]any
	if json.Unmarshal(f.Scores, &scores) == nil {
		d.Verse = scores["quran"]
	}
	d.ReviewersNote = reviewersNote(ctx, c.DB, f.LibraryID)
	return d, nil
}

// FlagClip is review.flag_clip: a signed URL to the streaming service for the audio around
// the word, on the transcript's own track.
func (s *Service) FlagClip(ctx context.Context, c *hostops.Caller, in *IDIn) (any, error) {
	id := in.ID
	if _, err := uuid.Parse(id); err != nil {
		return nil, httperror.NotFound("flag " + id)
	}
	var videoID, libID string
	var start, end, segStart, segEnd sql.NullFloat64
	var track int
	var scores []byte
	err := c.DB.QueryRowContext(ctx, `SELECT f.video_id::text, f.library_id::text, f.start_sec, f.end_sec,
		s.start_sec, s.end_sec, COALESCE(a.track_index, 0), f.scores
		FROM word_flags f
		LEFT JOIN transcript_segments s ON s.transcript_id = f.transcript_id AND s.seq = f.segment_seq
		LEFT JOIN transcripts t ON t.id = f.transcript_id
		LEFT JOIN audio_tracks a ON a.id = t.audio_track_id
		WHERE f.id = $1`, id).Scan(&videoID, &libID, &start, &end, &segStart, &segEnd, &track, &scores)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httperror.NotFound("flag " + id)
	}
	if err != nil {
		return nil, httperror.Internal("load flag").Wrap(err)
	}
	a, b := ClipWindow(start, end, segStart, segEnd, strings.Contains(string(scores), `"time_estimated": true`) ||
		strings.Contains(string(scores), `"time_estimated":true`))
	if s.Signer == nil {
		return nil, httperror.Unavailable(30)
	}
	raw := fmt.Sprintf("/stream/clip/%s?track=%d&start=%s&end=%s", videoID, track,
		strconv.FormatFloat(a, 'f', 2, 64), strconv.FormatFloat(b, 'f', 2, 64))
	url, exp, err := s.Signer.SignStreamURL(raw, videoID, c.UserID, libID, ClipTTL)
	if err != nil {
		return nil, httperror.Unavailable(30).Wrap(err)
	}
	return map[string]any{"url": url, "start": a, "end": b, "expires_at": exp}, nil
}

// ClipWindow is the clip of a word: 1.5 s either side, at most 12 s; the whole sentence
// (as much of it) when the word's time is only estimated.
func ClipWindow(start, end, segStart, segEnd sql.NullFloat64, estimated bool) (float64, float64) {
	if (estimated || !start.Valid) && segStart.Valid && segEnd.Valid {
		a := math.Max(0, segStart.Float64)
		return a, math.Min(segEnd.Float64, a+ClipMax)
	}
	a := math.Max(0, start.Float64-ClipPad)
	b := end.Float64 + ClipPad
	if b-a > ClipMax {
		mid := (start.Float64 + end.Float64) / 2
		a = math.Max(0, mid-ClipMax/2)
		b = a + ClipMax
	}
	return a, b
}

// ResolveBody is POST /api/review/flags/{id}/resolve's body.
type ResolveBody struct {
	Action         string `json:"action"`
	Text           string `json:"text"`
	ApplyToSameKey bool   `json:"apply_to_same_key"`
	Force          bool   `json:"force"`
	// Scope of a name or dictionary word: "library" (default) or "home"
	Scope string `json:"scope"`
}

// ResolveIn is review.resolve_flag's input: the flag and the body of the old route; or, from
// a screen, the sentence as the reviewer left it (line), which is the action: unchanged it
// accepts the word, changed it corrects the words that changed (with the flagged word).
type ResolveIn struct {
	ID string `json:"id"`
	ResolveBody
	Line *string `json:"line"`
}

// EditError is the problem of a transcript edit that failed: a conflict (stale, changed
// since, not active, undone) is 409 with its code, a missing edit 404.
func EditError(err error) *httperror.Error {
	var be *transcript.BatchError
	if errors.As(err, &be) {
		switch {
		case errors.Is(be.Err, transcript.ErrStale), errors.Is(be.Err, transcript.ErrNotActive),
			errors.Is(be.Err, transcript.ErrChangedSince), errors.Is(be.Err, transcript.ErrUndone):
			return httperror.Conflict(httperror.TypeForCode(be.Err.Error()),
				"an edit of the batch cannot be undone").With("code", be.Err.Error()).With("edit_id", be.EditID)
		case errors.Is(be.Err, transcript.ErrNotFound):
			return httperror.NotFound("an edit of the batch was not found").
				With("code", be.Err.Error()).With("edit_id", be.EditID)
		default:
			return httperror.Internal("edit").Wrap(err)
		}
	}
	switch {
	case errors.Is(err, transcript.ErrStale), errors.Is(err, transcript.ErrNotActive),
		errors.Is(err, transcript.ErrChangedSince), errors.Is(err, transcript.ErrUndone):
		return httperror.Conflict(httperror.TypeForCode(err.Error()), err.Error()).With("code", err.Error())
	case errors.Is(err, transcript.ErrNotFound):
		return httperror.NotFound("edit or sentence")
	default:
		var he *httperror.Error
		if errors.As(err, &he) {
			return he
		}
		return httperror.Internal("edit").Wrap(err)
	}
}

// lineChange is what a screen's edited sentence changes: the span of the source sentence
// from the first to the last code point that differs, widened to cover the flagged word,
// and the text that takes its place. ok is false when the sentence is unchanged.
func lineChange(source, line string, flagStart, flagLen int) (start, n int, before, after string, ok bool) {
	a, b := []rune(source), []rune(line)
	if string(a) == string(b) {
		return 0, 0, "", "", false
	}
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	sfx := 0
	for sfx < len(a)-p && sfx < len(b)-p && a[len(a)-1-sfx] == b[len(b)-1-sfx] {
		sfx++
	}
	from, to := p, len(a)-sfx // the changed part of the source
	if flagLen > 0 && flagStart >= 0 && flagStart+flagLen <= len(a) {
		from, to = min(from, flagStart), max(to, flagStart+flagLen)
	}
	// the same part of the new sentence: what precedes from and follows to is unchanged
	newTo := len(b) - (len(a) - to)
	if newTo < from {
		newTo = from
	}
	return from, to - from, string(a[from:to]), string(b[from:newTo]), true
}

// Resolve is review.resolve_flag (POST /api/review/flags/{id}/resolve).
func (s *Service) Resolve(ctx context.Context, c *hostops.Caller, in *ResolveIn) (any, any, error) {
	body := in.ResolveBody
	if in.Line != nil && body.Action == "" {
		body.Action = "accept"
	}
	body.Text = strings.TrimSpace(body.Text)
	if !oneOf(Actions, body.Action) {
		return nil, nil, httperror.BadRequest("unknown action").With("code", "unknown_action")
	}
	if body.Action == "correct" && body.Text == "" && in.Line == nil {
		return nil, nil, httperror.BadRequest("a correction needs its text").With("code", "text_required")
	}
	if body.Scope != "" && body.Scope != "library" && body.Scope != "home" {
		return nil, nil, httperror.BadRequest("scope is library or home").With("code", "bad_scope")
	}
	if body.Scope == "home" && c.Libraries != nil {
		return nil, nil, &hostops.Refusal{Status: 403, Code: "plugin_action_library", Detail: "a home-wide word is an admin's"}
	}
	tx := c.Tx
	f, err := loadFlag(ctx, tx, in.ID, true)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, httperror.NotFound("flag")
	}
	if err != nil {
		return nil, nil, httperror.Internal("load flag").Wrap(err)
	}
	now := s.now()
	if f.LockedBy != nil && *f.LockedBy != c.UserID && f.LockedUntil != nil && f.LockedUntil.After(now) && !body.Force {
		name := ""
		if f.LockedByName != nil {
			name = *f.LockedByName
		}
		return nil, nil, httperror.Conflict(httperror.Type("locked"), "being reviewed by "+name).
			With("code", "locked").With("locked_by_name", name)
	}
	if f.Status == "stale" {
		return nil, nil, httperror.Conflict(httperror.Type("stale"), "the sentence changed: open it again").With("code", "stale")
	}
	if f.Status != "open" && f.Status != "skipped" {
		return nil, nil, httperror.Conflict(httperror.Type("resolved"), "already resolved").With("code", "resolved")
	}
	if in.Line != nil && body.Action == "accept" {
		// the sentence as the reviewer left it: what changed is the correction
		if start, n, before, after, changed := lineChange(f.Context, *in.Line, f.CharStart, f.CharLen); changed {
			after = strings.TrimSpace(after)
			if after == "" {
				return nil, nil, httperror.BadRequest("a correction needs its text").With("code", "text_required")
			}
			body.Action, body.Text = "correct", after
			f.CharStart, f.CharLen, f.Original = start, n, before
		}
	}
	batch := ""
	if body.ApplyToSameKey {
		batch = uuid.NewString()
	}
	editID, err := s.resolveOne(ctx, tx, f, body, c.UserID, batch, now)
	if err != nil {
		return nil, nil, EditError(err)
	}
	changed := 1
	if body.ApplyToSameKey && f.Key != "" {
		cond, extra := sameKeyScope(c, 4)
		rows, err := tx.QueryContext(ctx, `SELECT f.id::text FROM word_flags f WHERE f.key = $1 AND f.language = $2
			AND f.status = 'open' AND f.kind = 'word' AND f.id <> $3`+cond+` ORDER BY f.id`,
			append([]any{f.Key, f.Language, f.ID}, extra...)...)
		if err != nil {
			return nil, nil, httperror.Internal("same key").Wrap(err)
		}
		var others []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				others = append(others, id)
			}
		}
		_ = rows.Close()
		for _, id := range others {
			other, err := loadFlag(ctx, tx, id, true)
			if err != nil {
				continue
			}
			// a sentence that changed meanwhile is skipped (its flag goes stale), the rest go on
			sp := "sp" + strings.ReplaceAll(id, "-", "")
			if _, err := tx.ExecContext(ctx, "SAVEPOINT "+sp); err != nil {
				return nil, nil, httperror.Internal("savepoint").Wrap(err)
			}
			if _, err := s.resolveOne(ctx, tx, other, body, c.UserID, batch, now); err != nil {
				_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+sp)
				continue
			}
			_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT "+sp)
			changed++
		}
	}
	if err := s.learn(ctx, tx, f, body, c.UserID, editID); err != nil {
		return nil, nil, httperror.Internal("vocabulary").Wrap(err)
	}
	c.Note([]string{f.ID}, map[string]int{"flags": changed})
	out := map[string]any{"status": statusOf(body.Action), "changed": changed, "edit_id": nil, "batch_id": nil}
	var undo any
	if editID != "" {
		out["edit_id"] = editID
		undo = map[string]any{"edit_id": editID}
	}
	if batch != "" {
		out["batch_id"] = batch
		undo = map[string]any{"batch_id": batch}
	}
	return out, undo, nil
}

// SkipIn is review.skip_flag's input.
type SkipIn struct {
	ID    string `json:"id"`
	Force bool   `json:"force"`
}

// Skip is review.skip_flag: the flag is left for later.
func (s *Service) Skip(ctx context.Context, c *hostops.Caller, in *SkipIn) (any, any, error) {
	return s.Resolve(ctx, c, &ResolveIn{ID: in.ID, ResolveBody: ResolveBody{Action: "skip", Force: in.Force}})
}

// resolveOne resolves one flag in tx: a correction edits the transcript.
func (s *Service) resolveOne(ctx context.Context, tx *sql.Tx, f Flag, body ResolveBody, user, batch string, now time.Time) (string, error) {
	editID := ""
	resolution := sql.NullString{}
	if body.Action == "correct" {
		res, err := transcript.ApplyEdit(ctx, tx, transcript.Edit{
			TranscriptID: f.TranscriptID, SegmentSeq: f.SegmentSeq, CharStart: f.CharStart,
			CharLen: f.CharLen, Before: f.Original, After: body.Text, FlagID: f.ID, UserID: user, BatchID: batch,
		})
		if err != nil {
			return "", err
		}
		editID = res.EditID
		resolution = sql.NullString{String: body.Text, Valid: true}
	} else if body.Text != "" {
		resolution = sql.NullString{String: body.Text, Valid: true}
	}
	scoreBatch := "{}"
	if batch != "" && body.Action != "correct" {
		b, _ := json.Marshal(map[string]string{"batch": batch})
		scoreBatch = string(b)
	}
	_, err := tx.ExecContext(ctx, `UPDATE word_flags SET status = $2, resolution = $3, resolved_by = $4,
		resolved_at = $5, locked_by = NULL, locked_until = NULL, scores = scores || $6::jsonb WHERE id = $1`,
		f.ID, statusOf(body.Action), resolution, user, now, scoreBatch)
	return editID, err
}

// UndoEdit reverses one transcript edit in tx, and puts the eval item it verified (when
// its set is not frozen) back to pending (POST /api/review/edits/{id}/undo, which the core
// keeps).
func UndoEdit(ctx context.Context, tx *sql.Tx, id string) (any, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, httperror.NotFound("edit " + id)
	}
	if err := transcript.Undo(ctx, tx, id); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE eval_items i
		SET status = 'pending',
			ref_text = NULL,
			verified_by = NULL,
			verified_at = NULL,
			edit_count = GREATEST(i.edit_count - 1, 0),
			metadata = COALESCE(i.metadata, '{}'::jsonb) - 'last_edit_id'
		FROM eval_sets e
		WHERE e.id = i.eval_set_id
		  AND e.status <> 'frozen'
		  AND i.metadata->>'last_edit_id' = $1`, id); err != nil {
		return nil, err
	}
	return map[string]any{"undone": 1}, nil
}

// UndoBatch reverses a batch's live edits in reverse batch_seq order and reports per-edit
// skips instead of failing the whole batch (POST /api/review/batches/{id}/undo, which the
// core keeps).
func UndoBatch(ctx context.Context, tx *sql.Tx, id string) (any, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, httperror.NotFound("batch " + id)
	}
	res, err := transcript.UndoBatch(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"undone": res.Undone, "skipped": res.Skipped}, nil
}

// SummaryIn is review.summary's input.
type SummaryIn struct {
	Library string `json:"library"`
}

// Summary is review.summary: open counts per library, language and reason, flags and fixes
// this week, and the share accepted as is (the live precision); a reviewer's of their
// libraries.
func (s *Service) Summary(ctx context.Context, c *hostops.Caller, in *SummaryIn) (any, error) {
	type lib struct {
		LibraryID     string  `json:"library_id"`
		Name          string  `json:"name"`
		Open          int     `json:"open"`
		FlagsWeek     int     `json:"flags_week"`
		FixesWeek     int     `json:"fixes_week"`
		Resolved      int     `json:"resolved"`
		AcceptedShare float64 `json:"accepted_share"`
	}
	// the libraries counted: the caller's set, and the one a screen's filter names
	cond, args := "", []any{}
	if set, ok := scoped(c); ok {
		args = append(args, set)
		cond += fmt.Sprintf(" AND f.library_id::text = ANY($%d)", len(args))
	}
	if in.Library != "" {
		if _, err := uuid.Parse(in.Library); err != nil {
			return nil, httperror.InvalidQuery("library is not an id")
		}
		args = append(args, in.Library)
		cond += fmt.Sprintf(" AND f.library_id = $%d", len(args))
	}
	libs := []lib{}
	week := s.now().Add(-7 * 24 * time.Hour)
	rows, err := c.DB.QueryContext(ctx, `SELECT f.library_id::text, COALESCE(l.name, ''),
		COUNT(*) FILTER (WHERE f.status = 'open' AND f.kind = 'word'),
		COUNT(*) FILTER (WHERE f.created_at >= $`+strconv.Itoa(len(args)+1)+`),
		COUNT(*) FILTER (WHERE f.status = 'corrected' AND f.resolved_at >= $`+strconv.Itoa(len(args)+1)+`),
		COUNT(*) FILTER (WHERE f.resolved_by IS NOT NULL AND f.status <> 'skipped'),
		COUNT(*) FILTER (WHERE f.resolved_by IS NOT NULL AND f.status = 'accepted')
		FROM word_flags f LEFT JOIN libraries l ON l.id = f.library_id
		WHERE true`+cond+`
		GROUP BY f.library_id, l.name ORDER BY l.name`, append(args, week)...)
	if err != nil {
		return nil, httperror.Internal("summary").Wrap(err)
	}
	total := 0
	for rows.Next() {
		var x lib
		var accepted int
		if err := rows.Scan(&x.LibraryID, &x.Name, &x.Open, &x.FlagsWeek, &x.FixesWeek, &x.Resolved, &accepted); err != nil {
			_ = rows.Close()
			return nil, httperror.Internal("summary").Wrap(err)
		}
		if x.Resolved > 0 {
			x.AcceptedShare = math.Round(float64(accepted)/float64(x.Resolved)*1000) / 1000
		}
		total += x.Open
		libs = append(libs, x)
	}
	_ = rows.Close()
	count := func(sqlText string) map[string]int {
		out := map[string]int{}
		rs, err := c.DB.QueryContext(ctx, sqlText+cond+` GROUP BY 1`, args...)
		if err != nil {
			return out
		}
		defer func() { _ = rs.Close() }()
		for rs.Next() {
			var k string
			var n int
			if rs.Scan(&k, &n) == nil {
				out[k] = n
			}
		}
		return out
	}
	var last *time.Time
	_ = c.DB.QueryRowContext(ctx, `SELECT MAX(finished_at) FROM processing_jobs WHERE stage = 'word_check' AND state = 'done'`).Scan(&last)
	return map[string]any{
		"open":       total,
		"libraries":  libs,
		"languages":  count(`SELECT f.language, COUNT(*) FROM word_flags f WHERE f.status = 'open' AND f.kind = 'word'`),
		"reasons":    count(`SELECT reason, COUNT(*) FROM word_flags f, unnest(f.reasons) AS reason WHERE f.status = 'open' AND f.kind = 'word'`),
		"last_check": last,
	}, nil
}
