package review

import (
	"context"
	"database/sql"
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

// SegmentClipMax is the longest clip signed for segment studio playback (Epic 61, story 61.02).
const (
	SegmentClipPad = 0.25
	SegmentClipMax = 30.0
)

// SegmentClipWindow returns the [start, end] playback window for a transcript segment (or
// an explicit word sub-range when reqStart/reqEnd are provided), padded slightly and capped
// at SegmentClipMax seconds.
func SegmentClipWindow(segStart, segEnd float64, reqStart, reqEnd *float64) (float64, float64) {
	a, b := segStart-SegmentClipPad, segEnd+SegmentClipPad
	if reqStart != nil && reqEnd != nil && *reqEnd > *reqStart {
		a, b = *reqStart-SegmentClipPad, *reqEnd+SegmentClipPad
	}
	a = math.Max(0, a)
	if b <= a {
		b = a + 1.0
	}
	if b-a > SegmentClipMax {
		b = a + SegmentClipMax
	}
	return a, b
}

// SegmentClipIn is clip.segment's input (GET /api/videos/{id}/transcript/segments/{seq}/clip,
// which the core keeps): the video, the sentence and an optional word range.
type SegmentClipIn struct {
	Video string   `json:"video"`
	Seq   int      `json:"seq"`
	Start *float64 `json:"start"`
	End   *float64 `json:"end"`
}

// SegmentClip signs a streaming clip URL (up to 30 s, mode=segment) for a transcript
// segment or an optional word range on the transcript's own audio track.
func (s *Service) SegmentClip(ctx context.Context, db querier, user string, in *SegmentClipIn) (any, error) {
	vid := in.Video
	if _, err := uuid.Parse(vid); err != nil {
		return nil, httperror.BadRequest("malformed id")
	}
	if in.Seq < 0 {
		return nil, httperror.BadRequest("malformed seq")
	}
	var libID string
	var segStart, segEnd float64
	var track int
	err := db.QueryRowContext(ctx, `SELECT v.library_id::text, s.start_sec, s.end_sec, COALESCE(a.track_index, 0)
		FROM transcripts t
		JOIN videos v ON v.id = t.video_id
		JOIN transcript_segments s ON s.transcript_id = t.id AND s.seq = $2
		LEFT JOIN audio_tracks a ON a.id = t.audio_track_id
		WHERE t.video_id = $1 AND t.is_active`, vid, in.Seq).
		Scan(&libID, &segStart, &segEnd, &track)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httperror.NotFound("segment")
	}
	if err != nil {
		return nil, httperror.Internal("segment clip").Wrap(err)
	}
	if s.Signer == nil {
		return nil, httperror.Unavailable(30)
	}
	a, b := SegmentClipWindow(segStart, segEnd, in.Start, in.End)
	raw := fmt.Sprintf("/stream/clip/%s?track=%d&start=%s&end=%s&mode=segment", vid, track,
		strconv.FormatFloat(a, 'f', 2, 64), strconv.FormatFloat(b, 'f', 2, 64))
	url, exp, err := s.Signer.SignStreamURL(raw, vid, user, libID, ClipTTL)
	if err != nil {
		return nil, httperror.Unavailable(30).Wrap(err)
	}
	return map[string]any{"url": url, "start": a, "end": b, "expires_at": exp}, nil
}

// SegmentRow is one sentence of a video's active transcript, as the Studio lists it.
type SegmentRow struct {
	ID        int     `json:"id"`
	Seq       int     `json:"seq"`
	StartSec  float64 `json:"start_sec"`
	EndSec    float64 `json:"end_sec"`
	Text      string  `json:"text"`
	Before    string  `json:"before"`
	After     string  `json:"after"`
	Language  string  `json:"language"`
	Direction string  `json:"direction"`
	VideoID   string  `json:"video_id"`
	LibraryID string  `json:"library_id"`
}

// VideoIn is the input of an op on one video.
type VideoIn struct {
	Video string `json:"video"`
}

// videoLibrary is the Libraries of an op on one video.
func videoLibrary(ctx context.Context, db *sql.DB, video string) ([]uuid.UUID, error) {
	if _, err := uuid.Parse(video); err != nil {
		return []uuid.UUID{}, nil
	}
	return libraryOf(ctx, db, `SELECT library_id::text FROM videos WHERE id = $1`, video)
}

// Segments is transcript.segments: the sentences of a video's active transcript in order,
// each with the one before and after (the Studio's queue of a video, which the web read
// from the core's GET /api/videos/{id}/segments).
func Segments(ctx context.Context, db querier, in *VideoIn) (any, error) {
	if _, err := uuid.Parse(in.Video); err != nil {
		return nil, httperror.BadRequest("malformed id")
	}
	rows, err := db.QueryContext(ctx, `SELECT s.seq, s.start_sec, s.end_sec, s.text,
		COALESCE(NULLIF(t.language, ''), 'ar'), v.library_id::text
		FROM transcripts t JOIN videos v ON v.id = t.video_id
		JOIN transcript_segments s ON s.transcript_id = t.id
		WHERE t.video_id = $1 AND t.is_active ORDER BY s.seq LIMIT 5000`, in.Video)
	if err != nil {
		return nil, httperror.Internal("segments").Wrap(err)
	}
	defer func() { _ = rows.Close() }()
	out := []SegmentRow{}
	for rows.Next() {
		var r SegmentRow
		if err := rows.Scan(&r.Seq, &r.StartSec, &r.EndSec, &r.Text, &r.Language, &r.LibraryID); err != nil {
			return nil, httperror.Internal("segments").Wrap(err)
		}
		r.ID, r.VideoID, r.Direction = r.Seq, in.Video, Direction(r.Language)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, httperror.Internal("segments").Wrap(err)
	}
	for i := range out {
		if i > 0 {
			out[i].Before = out[i-1].Text
		}
		if i+1 < len(out) {
			out[i].After = out[i+1].Text
		}
	}
	return map[string]any{"items": out}, nil
}

// ---------- eval sets & listen-and-correct verification (story 61.02) ----------

// EvalSetRow is one eval_sets summary row returned by GET /api/review/eval-sets.
type EvalSetRow struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Kind          string     `json:"kind"`
	Language      string     `json:"language"`
	Status        string     `json:"status"`
	TotalItems    int        `json:"total_items"`
	VerifiedItems int        `json:"verified_items"`
	SkippedItems  int        `json:"skipped_items"`
	PendingItems  int        `json:"pending_items"`
	TotalSec      float64    `json:"total_sec"`
	VerifiedSec   float64    `json:"verified_sec"`
	CreatedAt     time.Time  `json:"created_at"`
	FrozenAt      *time.Time `json:"frozen_at"`
}

// EvalSetsIn is review.eval_sets's input: every set, or (open) the one to open, answered
// as the eval screen's parameter (setId).
type EvalSetsIn struct {
	Open string `json:"open"`
}

// EvalSets is review.eval_sets (GET /api/review/eval-sets). A set spans libraries: a
// reviewer who is not an admin counts only the items of their libraries, and sees a set
// only when it has some.
func (s *Service) EvalSets(ctx context.Context, c *hostops.Caller, in *EvalSetsIn) (any, error) {
	if in.Open != "" {
		if _, err := uuid.Parse(in.Open); err != nil {
			return nil, httperror.NotFound("eval set")
		}
		return map[string]any{"setId": in.Open}, nil
	}
	join, having, args := "LEFT JOIN eval_items i ON i.eval_set_id = e.id", "", []any{}
	if set, ok := scoped(c); ok {
		join = "JOIN eval_items i ON i.eval_set_id = e.id AND i.library_id::text = ANY($1)"
		args = append(args, set)
		having = " HAVING COUNT(i.id) > 0"
	}
	rows, err := c.DB.QueryContext(ctx, `SELECT e.id::text, e.name, e.kind, e.language, e.status,
		COUNT(i.id),
		COUNT(i.id) FILTER (WHERE i.status = 'verified'),
		COUNT(i.id) FILTER (WHERE i.status = 'skipped'),
		COUNT(i.id) FILTER (WHERE i.status = 'pending'),
		COALESCE(SUM(GREATEST(i.end_sec - i.start_sec, 0)), 0),
		COALESCE(SUM(GREATEST(i.end_sec - i.start_sec, 0)) FILTER (WHERE i.status = 'verified'), 0),
		e.created_at, e.frozen_at
		FROM eval_sets e
		`+join+`
		GROUP BY e.id`+having+`
		ORDER BY e.created_at DESC`, args...)
	if err != nil {
		return nil, httperror.Internal("eval sets").Wrap(err)
	}
	defer func() { _ = rows.Close() }()
	out := []EvalSetRow{}
	for rows.Next() {
		var row EvalSetRow
		if err := rows.Scan(&row.ID, &row.Name, &row.Kind, &row.Language, &row.Status,
			&row.TotalItems, &row.VerifiedItems, &row.SkippedItems, &row.PendingItems,
			&row.TotalSec, &row.VerifiedSec, &row.CreatedAt, &row.FrozenAt); err != nil {
			return nil, httperror.Internal("eval sets").Wrap(err)
		}
		out = append(out, row)
	}
	return map[string]any{"items": out}, nil
}

// CreateEvalSetBody is POST /api/review/eval-sets's request body.
type CreateEvalSetBody struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`     // asr (default) | retrieval
	Language string `json:"language"` // ar (default)
	Items    []struct {
		VideoID      string  `json:"video_id"`
		TranscriptID string  `json:"transcript_id"`
		SegmentSeq   int     `json:"segment_seq"`
		StartSec     float64 `json:"start_sec"`
		EndSec       float64 `json:"end_sec"`
		SpeakerID    string  `json:"speaker_id"`
		LibraryID    string  `json:"library_id"`
		OriginalText string  `json:"original_text"`
	} `json:"items"`
}

// EvalSetCreate is review.eval_set_create (POST /api/review/eval-sets): a set spans
// libraries, so it is an admin's.
func (s *Service) EvalSetCreate(ctx context.Context, c *hostops.Caller, b *CreateEvalSetBody) (any, any, error) {
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		return nil, nil, httperror.BadRequest("name is required").With("code", "invalid").With("field", "name")
	}
	if b.Kind == "" {
		b.Kind = "asr"
	}
	if b.Kind != "asr" && b.Kind != "retrieval" {
		return nil, nil, httperror.BadRequest("kind must be asr or retrieval").With("code", "invalid").With("field", "kind")
	}
	if b.Language == "" {
		b.Language = "ar"
	}
	videoSet := map[string]struct{}{}
	videos := []string{}
	for _, it := range b.Items {
		if _, err := uuid.Parse(it.VideoID); err != nil {
			return nil, nil, httperror.BadRequest("item video_id must be a UUID")
		}
		if it.TranscriptID != "" {
			if _, err := uuid.Parse(it.TranscriptID); err != nil {
				return nil, nil, httperror.BadRequest("item transcript_id must be a UUID")
			}
		}
		if it.LibraryID != "" {
			if _, err := uuid.Parse(it.LibraryID); err != nil {
				return nil, nil, httperror.BadRequest("item library_id must be a UUID")
			}
		}
		if it.SpeakerID != "" {
			if _, err := uuid.Parse(it.SpeakerID); err != nil {
				return nil, nil, httperror.BadRequest("item speaker_id must be a UUID")
			}
		}
		if it.SegmentSeq < 0 {
			return nil, nil, httperror.BadRequest("item segment_seq must be non-negative")
		}
		if _, seen := videoSet[it.VideoID]; !seen {
			videoSet[it.VideoID] = struct{}{}
			videos = append(videos, it.VideoID)
		}
	}
	tx := c.Tx
	setID := uuid.NewString()
	if _, err := tx.ExecContext(ctx, "SAVEPOINT sp_eval_set"); err != nil {
		return nil, nil, httperror.Internal("savepoint").Wrap(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO eval_sets (id, name, kind, language, status, video_ids, created_by)
		VALUES ($1, $2, $3, $4, 'active', $5::uuid[], $6)`,
		setID, b.Name, b.Kind, b.Language, pq.Array(videos), nullable(c.UserID)); err != nil {
		_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_eval_set")
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, nil, httperror.Conflict("", "eval set name already exists")
		}
		return nil, nil, httperror.Internal("create eval set").Wrap(err)
	}
	inserted := 0
	for _, it := range b.Items {
		var dbLibID, dbTID, dbText string
		var dbStart, dbEnd float64
		err := tx.QueryRowContext(ctx, `SELECT v.library_id::text, t.id::text, s.start_sec, s.end_sec, s.text
			FROM transcripts t
			JOIN videos v ON v.id = t.video_id
			JOIN transcript_segments s ON s.transcript_id = t.id AND s.seq = $3
			WHERE t.video_id = $1
			  AND (($2 = '' AND t.is_active) OR t.id::text = $2)
			ORDER BY t.is_active DESC, t.created_at DESC
			LIMIT 1`, it.VideoID, it.TranscriptID, it.SegmentSeq).
			Scan(&dbLibID, &dbTID, &dbStart, &dbEnd, &dbText)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, httperror.BadRequest("transcript segment not found for video").With("code", "invalid").With("field", "items")
		}
		if err != nil {
			return nil, nil, httperror.Internal("validate eval item").Wrap(err)
		}
		if it.LibraryID != "" && it.LibraryID != dbLibID {
			return nil, nil, httperror.BadRequest("item library_id does not match video").With("code", "invalid").With("field", "library_id")
		}
		if it.OriginalText != "" && it.OriginalText != dbText {
			return nil, nil, httperror.BadRequest("item original_text does not match transcript segment").With("code", "invalid").With("field", "original_text")
		}
		if (it.StartSec != 0 || it.EndSec != 0) && (math.Abs(it.StartSec-dbStart) > 0.5 || math.Abs(it.EndSec-dbEnd) > 0.5) {
			return nil, nil, httperror.BadRequest("item timing does not match transcript segment").With("code", "invalid").With("field", "start_sec")
		}
		var spk any
		if it.SpeakerID != "" {
			spk = it.SpeakerID
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO eval_items
			(id, eval_set_id, video_id, transcript_id, segment_seq, start_sec, end_sec, speaker_id, library_id, original_text)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			ON CONFLICT (eval_set_id, transcript_id, segment_seq) DO NOTHING`,
			uuid.NewString(), setID, it.VideoID, dbTID, it.SegmentSeq,
			dbStart, dbEnd, spk, dbLibID, dbText)
		if err != nil {
			return nil, nil, httperror.Internal("insert eval item").Wrap(err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			inserted++
		}
	}
	c.Note([]string{setID}, map[string]int{"items": inserted})
	return map[string]any{"id": setID, "items": inserted}, nil, nil
}

// EvalItemRow is one segment in GET /api/review/eval-sets/{id}/items.
type EvalItemRow struct {
	ID           string     `json:"id"`
	EvalSetID    string     `json:"eval_set_id"`
	VideoID      string     `json:"video_id"`
	VideoTitle   string     `json:"video_title"`
	TranscriptID string     `json:"transcript_id"`
	SegmentSeq   int        `json:"segment_seq"`
	StartSec     float64    `json:"start_sec"`
	EndSec       float64    `json:"end_sec"`
	SpeakerID    *string    `json:"speaker_id"`
	LibraryID    string     `json:"library_id"`
	Language     string     `json:"language"`
	Direction    string     `json:"direction"`
	OriginalText string     `json:"original_text"`
	CurrentText  string     `json:"current_text"`
	RefText      *string    `json:"ref_text"`
	Before       string     `json:"before"`
	After        string     `json:"after"`
	Status       string     `json:"status"`
	EditCount    int        `json:"edit_count"`
	VerifiedAt   *time.Time `json:"verified_at"`
	Stale        bool       `json:"stale"`
}

type activeEvalSeg struct {
	transcriptID string
	seq          int
	text         string
	before       string
	after        string
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// resolveActiveEvalSegment looks up an aligned segment on the video's current active
// transcript when an eval item's pinned transcript_id has been superseded by
// re-transcription.
func resolveActiveEvalSegment(ctx context.Context, q rowQuerier, videoID string, startSec, endSec float64) (*activeEvalSeg, error) {
	var seg activeEvalSeg
	err := q.QueryRowContext(ctx, `SELECT t.id::text, s.seq, s.text,
		COALESCE((SELECT text FROM transcript_segments WHERE transcript_id = t.id AND seq = s.seq - 1), ''),
		COALESCE((SELECT text FROM transcript_segments WHERE transcript_id = t.id AND seq = s.seq + 1), '')
		FROM transcripts t
		JOIN transcript_segments s ON s.transcript_id = t.id
		WHERE t.video_id = $1 AND t.is_active
		  AND s.start_sec <= $3 AND s.end_sec >= $2
		  AND ABS(s.start_sec - $2) <= 2.0 AND ABS(s.end_sec - $3) <= 2.0
		  AND (LEAST(s.end_sec, $3) - GREATEST(s.start_sec, $2)) >= 0.5 * GREATEST($3 - $2, 0.1)
		ORDER BY (LEAST(s.end_sec, $3) - GREATEST(s.start_sec, $2)) DESC, s.seq ASC
		LIMIT 1`, videoID, startSec, endSec).
		Scan(&seg.transcriptID, &seg.seq, &seg.text, &seg.before, &seg.after)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &seg, nil
}

// EvalItemsIn is review.eval_items's input (GET /api/review/eval-sets/{id}/items); a screen
// asks for the pending items first, so it opens on the first pending clip.
type EvalItemsIn struct {
	Set          string `json:"set"`
	Status       string `json:"status"`
	Limit        int    `json:"limit"`
	PendingFirst bool   `json:"pending_first"`
}

// EvalItems is review.eval_items: a reviewer's only of their libraries.
func (s *Service) EvalItems(ctx context.Context, c *hostops.Caller, in *EvalItemsIn) (any, error) {
	setID := in.Set
	if _, err := uuid.Parse(setID); err != nil {
		return nil, httperror.NotFound("eval set")
	}
	limit := in.Limit
	if limit == 0 {
		limit = 100
	}
	limit = max(1, min(limit, 500))
	where := []string{"i.eval_set_id = $1"}
	args := []any{setID}
	if st := in.Status; st != "" {
		if !oneOf([]string{"pending", "verified", "skipped"}, st) {
			return nil, httperror.InvalidQuery("unknown status")
		}
		args = append(args, st)
		where = append(where, fmt.Sprintf("i.status = $%d", len(args)))
	}
	if set, ok := scoped(c); ok {
		args = append(args, set)
		where = append(where, fmt.Sprintf("i.library_id::text = ANY($%d)", len(args)))
	}
	order := "i.video_id, i.segment_seq"
	if in.PendingFirst {
		order = "(i.status <> 'pending'), " + order
	}
	args = append(args, limit)
	rows, err := c.DB.QueryContext(ctx, `SELECT i.id::text, i.eval_set_id::text, i.video_id::text,
		COALESCE(`+videotitle.SQL("v.title", "v.filename")+`, ''),
		i.transcript_id::text, i.segment_seq, i.start_sec, i.end_sec, i.speaker_id::text, i.library_id::text,
		COALESCE(NULLIF(t.language, ''), e.language, 'ar'),
		i.original_text, COALESCE(s.text, i.original_text), i.ref_text,
		COALESCE((SELECT text FROM transcript_segments WHERE transcript_id = i.transcript_id AND seq = i.segment_seq - 1), ''),
		COALESCE((SELECT text FROM transcript_segments WHERE transcript_id = i.transcript_id AND seq = i.segment_seq + 1), ''),
		i.status, i.edit_count, i.verified_at, COALESCE(t.is_active, false)
		FROM eval_items i
		JOIN eval_sets e ON e.id = i.eval_set_id
		LEFT JOIN videos v ON v.id = i.video_id
		LEFT JOIN transcripts t ON t.id = i.transcript_id
		LEFT JOIN transcript_segments s ON s.transcript_id = i.transcript_id AND s.seq = i.segment_seq
		WHERE `+strings.Join(where, " AND ")+` ORDER BY `+order+fmt.Sprintf(` LIMIT $%d`, len(args)), args...)
	if err != nil {
		return nil, httperror.Internal("eval items").Wrap(err)
	}
	defer func() { _ = rows.Close() }()
	out := []EvalItemRow{}
	for rows.Next() {
		var row EvalItemRow
		var active bool
		if err := rows.Scan(&row.ID, &row.EvalSetID, &row.VideoID, &row.VideoTitle,
			&row.TranscriptID, &row.SegmentSeq, &row.StartSec, &row.EndSec, &row.SpeakerID, &row.LibraryID,
			&row.Language, &row.OriginalText, &row.CurrentText, &row.RefText,
			&row.Before, &row.After, &row.Status, &row.EditCount, &row.VerifiedAt, &active); err != nil {
			return nil, httperror.Internal("eval items").Wrap(err)
		}
		if !active {
			seg, err := resolveActiveEvalSegment(ctx, c.DB, row.VideoID, row.StartSec, row.EndSec)
			if err != nil {
				return nil, httperror.Internal("resolve active segment").Wrap(err)
			}
			if seg != nil {
				row.TranscriptID = seg.transcriptID
				row.SegmentSeq = seg.seq
				row.CurrentText = seg.text
				row.Before = seg.before
				row.After = seg.after
			} else {
				row.Stale = true
			}
		}
		row.Direction = Direction(row.Language)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, httperror.Internal("eval items").Wrap(err)
	}
	return map[string]any{"items": out}, nil
}

// EvalItemIn names one item of a set.
type EvalItemIn struct {
	Set  string `json:"set"`
	Item string `json:"item"`
}

// evalItemLibrary is the Libraries of an op on one eval item.
func evalItemLibrary(ctx context.Context, db *sql.DB, item string) ([]uuid.UUID, error) {
	if _, err := uuid.Parse(item); err != nil {
		return []uuid.UUID{}, nil
	}
	return libraryOf(ctx, db, `SELECT library_id::text FROM eval_items WHERE id = $1`, item)
}

// VerifyEvalItemBody is POST /api/review/eval-sets/{id}/items/{itemId}/verify's body.
type VerifyEvalItemBody struct {
	Action string `json:"action"` // verify (default) | skip
	Text   string `json:"text"`
	Before string `json:"before"`
}

// EvalVerifyIn is review.eval_verify's input.
type EvalVerifyIn struct {
	EvalItemIn
	VerifyEvalItemBody
}

// EvalVerify is review.eval_verify (POST /api/review/eval-sets/{id}/items/{itemId}/verify);
// its undo puts the item back to pending.
func (s *Service) EvalVerify(ctx context.Context, c *hostops.Caller, in *EvalVerifyIn) (any, any, error) {
	setID, itemID := in.Set, in.Item
	if _, err := uuid.Parse(setID); err != nil {
		return nil, nil, httperror.NotFound("eval set")
	}
	if _, err := uuid.Parse(itemID); err != nil {
		return nil, nil, httperror.NotFound("eval item")
	}
	b := in.VerifyEvalItemBody
	if b.Action == "" {
		b.Action = "verify"
	}
	if b.Action != "verify" && b.Action != "skip" {
		return nil, nil, httperror.BadRequest("action must be verify or skip").With("code", "unknown_action")
	}
	b.Text = strings.TrimSpace(b.Text)
	tx := c.Tx
	undo := map[string]any{"set": setID, "item": itemID}
	var videoID, tid, origText, curText, setStatus string
	var seq int
	var startSec, endSec float64
	var active bool
	err := tx.QueryRowContext(ctx, `SELECT i.video_id::text, i.transcript_id::text, i.segment_seq, i.start_sec, i.end_sec,
		i.original_text, COALESCE(s.text, i.original_text), e.status, COALESCE(t.is_active, false)
		FROM eval_items i
		JOIN eval_sets e ON e.id = i.eval_set_id
		LEFT JOIN transcripts t ON t.id = i.transcript_id
		LEFT JOIN transcript_segments s ON s.transcript_id = i.transcript_id AND s.seq = i.segment_seq
		WHERE i.id = $1 AND i.eval_set_id = $2 FOR UPDATE OF i`, itemID, setID).
		Scan(&videoID, &tid, &seq, &startSec, &endSec, &origText, &curText, &setStatus, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, httperror.NotFound("eval item")
	}
	if err != nil {
		return nil, nil, httperror.Internal("load eval item").Wrap(err)
	}
	if setStatus == "frozen" {
		return nil, nil, httperror.Conflict("", "eval set is frozen").With("code", "frozen")
	}
	now := s.now()
	c.Note([]string{itemID}, map[string]int{"items": 1})
	if b.Action == "skip" {
		if _, err := tx.ExecContext(ctx, `UPDATE eval_items
			SET status = 'skipped', ref_text = NULL, verified_by = $2, verified_at = $3,
				metadata = COALESCE(metadata, '{}'::jsonb) - 'last_edit_id'
			WHERE id = $1`,
			itemID, nullable(c.UserID), now); err != nil {
			return nil, nil, httperror.Internal("skip eval item").Wrap(err)
		}
		return map[string]any{"status": "skipped", "edit_id": nil, "text": curText, "stale": !active}, undo, nil
	}
	stale := false
	canEdit := active
	if !active {
		seg, err := resolveActiveEvalSegment(ctx, tx, videoID, startSec, endSec)
		if err != nil {
			return nil, nil, httperror.Internal("resolve active segment").Wrap(err)
		}
		if seg != nil {
			tid = seg.transcriptID
			seq = seg.seq
			curText = seg.text
			canEdit = true
			// Follow the video's active transcript unless another item in the set already claims that segment.
			var taken bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM eval_items
				WHERE eval_set_id = $1 AND transcript_id = $2 AND segment_seq = $3 AND id <> $4)`,
				setID, tid, seq, itemID).Scan(&taken); err != nil {
				return nil, nil, httperror.Internal("check eval target").Wrap(err)
			}
			if !taken {
				if _, err := tx.ExecContext(ctx, `UPDATE eval_items SET transcript_id = $2, segment_seq = $3 WHERE id = $1`,
					itemID, tid, seq); err != nil {
					return nil, nil, httperror.Internal("rebind eval item").Wrap(err)
				}
			}
		} else {
			stale = true
		}
	}
	finalText := b.Text
	if finalText == "" {
		finalText = curText
	}
	before := b.Before
	if before == "" {
		before = curText
	}
	editID := ""
	editDelta := 0
	if canEdit && finalText != curText {
		res, err := transcript.ApplyEdit(ctx, tx, transcript.Edit{
			TranscriptID: tid,
			SegmentSeq:   seq,
			CharStart:    0,
			CharLen:      len([]rune(before)),
			Before:       before,
			After:        finalText,
			UserID:       c.UserID,
		})
		if err != nil {
			return nil, nil, EditError(err)
		}
		editID = res.EditID
		finalText = res.Text
		editDelta = 1
	}
	if editID != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE eval_items
			SET status = 'verified', ref_text = $2, verified_by = $3, verified_at = $4, edit_count = edit_count + $5,
				metadata = (COALESCE(metadata, '{}'::jsonb) - 'stale') || jsonb_build_object('last_edit_id', $6::text)
			WHERE id = $1`, itemID, finalText, nullable(c.UserID), now, editDelta, editID); err != nil {
			return nil, nil, httperror.Internal("verify eval item").Wrap(err)
		}
	} else if stale {
		if _, err := tx.ExecContext(ctx, `UPDATE eval_items
			SET status = 'verified', ref_text = $2, verified_by = $3, verified_at = $4,
				metadata = (COALESCE(metadata, '{}'::jsonb) - 'last_edit_id') || '{"stale": true}'::jsonb
			WHERE id = $1`, itemID, finalText, nullable(c.UserID), now); err != nil {
			return nil, nil, httperror.Internal("verify eval item").Wrap(err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE eval_items
			SET status = 'verified', ref_text = $2, verified_by = $3, verified_at = $4,
				metadata = COALESCE(metadata, '{}'::jsonb) - 'last_edit_id' - 'stale'
			WHERE id = $1`, itemID, finalText, nullable(c.UserID), now); err != nil {
			return nil, nil, httperror.Internal("verify eval item").Wrap(err)
		}
	}
	return map[string]any{
		"status":  "verified",
		"edit_id": nullable(editID),
		"text":    finalText,
		"stale":   stale,
	}, undo, nil
}

// EvalUndo is review.eval_undo (POST /api/review/eval-sets/{id}/items/{itemId}/undo):
// reverses any linked transcript edit and resets the eval item to pending.
func (s *Service) EvalUndo(ctx context.Context, c *hostops.Caller, in *EvalItemIn) (any, any, error) {
	setID, itemID := in.Set, in.Item
	if _, err := uuid.Parse(setID); err != nil {
		return nil, nil, httperror.NotFound("eval set")
	}
	if _, err := uuid.Parse(itemID); err != nil {
		return nil, nil, httperror.NotFound("eval item")
	}
	tx := c.Tx
	var setStatus, itemStatus string
	var lastEditID sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT e.status, i.status, i.metadata->>'last_edit_id'
		FROM eval_items i
		JOIN eval_sets e ON e.id = i.eval_set_id
		WHERE i.id = $1 AND i.eval_set_id = $2 FOR UPDATE OF i`, itemID, setID).
		Scan(&setStatus, &itemStatus, &lastEditID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, httperror.NotFound("eval item")
	}
	if err != nil {
		return nil, nil, httperror.Internal("load eval item").Wrap(err)
	}
	if setStatus == "frozen" {
		return nil, nil, httperror.Conflict("", "eval set is frozen").With("code", "frozen")
	}
	if itemStatus == "pending" {
		return nil, nil, httperror.Conflict(httperror.TypeForCode("already_undone"), "eval item is already pending").With("code", "already_undone")
	}
	editDelta := 0
	undoneEditID := ""
	editUndoSkipped := ""
	if lastEditID.Valid && lastEditID.String != "" {
		if _, err := tx.ExecContext(ctx, "SAVEPOINT sp_eval_undo"); err != nil {
			return nil, nil, httperror.Internal("savepoint").Wrap(err)
		}
		if err := transcript.Undo(ctx, tx, lastEditID.String); err != nil {
			if errors.Is(err, transcript.ErrNotActive) ||
				errors.Is(err, transcript.ErrChangedSince) ||
				errors.Is(err, transcript.ErrStale) ||
				errors.Is(err, transcript.ErrUndone) ||
				errors.Is(err, transcript.ErrNotFound) {
				if _, rbErr := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_eval_undo"); rbErr != nil {
					return nil, nil, httperror.Internal("rollback savepoint").Wrap(rbErr)
				}
				_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_eval_undo")
				editUndoSkipped = err.Error()
			} else {
				return nil, nil, EditError(err)
			}
		} else {
			_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_eval_undo")
			editDelta = 1
			undoneEditID = lastEditID.String
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE eval_items
		SET status = 'pending',
			ref_text = NULL,
			verified_by = NULL,
			verified_at = NULL,
			edit_count = GREATEST(edit_count - $2, 0),
			metadata = COALESCE(metadata, '{}'::jsonb) - 'last_edit_id'
		WHERE id = $1`, itemID, editDelta); err != nil {
		return nil, nil, httperror.Internal("undo eval item").Wrap(err)
	}
	c.Note([]string{itemID}, map[string]int{"items": 1})
	c.NoteRun("", itemID)
	resp := map[string]any{
		"status":         "pending",
		"undone_edit_id": nullable(undoneEditID),
	}
	if editUndoSkipped != "" {
		resp["skipped_edit_undo"] = editUndoSkipped
	}
	return resp, nil, nil
}
