package review

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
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

// SegmentClip implements GET /api/videos/{id}/transcript/segments/{seq}/clip: signs a
// streaming clip URL (up to 30 s, mode=segment) for a transcript segment or optional
// ?start=&end= word range on the transcript's own audio track.
func (h *Handler) SegmentClip(w http.ResponseWriter, r *http.Request) {
	p, ok := gate(w, r)
	if !ok {
		return
	}
	vid := chi.URLParam(r, "id")
	if _, err := uuid.Parse(vid); err != nil {
		httperror.Write(w, r, httperror.BadRequest("malformed id"))
		return
	}
	seq, err := strconv.Atoi(chi.URLParam(r, "seq"))
	if err != nil || seq < 0 {
		httperror.Write(w, r, httperror.BadRequest("malformed seq"))
		return
	}
	var reqStart, reqEnd *float64
	if raw := r.URL.Query().Get("start"); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			httperror.Write(w, r, httperror.InvalidQuery("start must be a non-negative number"))
			return
		}
		reqStart = &v
	}
	if raw := r.URL.Query().Get("end"); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			httperror.Write(w, r, httperror.InvalidQuery("end must be a non-negative number"))
			return
		}
		reqEnd = &v
	}
	var libID string
	var segStart, segEnd float64
	var track int
	err = h.DB.QueryRowContext(r.Context(), `SELECT v.library_id::text, s.start_sec, s.end_sec, COALESCE(a.track_index, 0)
		FROM transcripts t
		JOIN videos v ON v.id = t.video_id
		JOIN transcript_segments s ON s.transcript_id = t.id AND s.seq = $2
		LEFT JOIN audio_tracks a ON a.id = t.audio_track_id
		WHERE t.video_id = $1 AND t.is_active`, vid, seq).
		Scan(&libID, &segStart, &segEnd, &track)
	if errors.Is(err, sql.ErrNoRows) {
		httperror.Write(w, r, httperror.NotFound("segment"))
		return
	}
	if err != nil {
		httperror.Write(w, r, httperror.Internal("segment clip").Wrap(err))
		return
	}
	if h.Signer == nil {
		httperror.Write(w, r, httperror.Unavailable(30))
		return
	}
	a, b := SegmentClipWindow(segStart, segEnd, reqStart, reqEnd)
	raw := fmt.Sprintf("/stream/clip/%s?track=%d&start=%s&end=%s&mode=segment", vid, track,
		strconv.FormatFloat(a, 'f', 2, 64), strconv.FormatFloat(b, 'f', 2, 64))
	url, exp, err := h.Signer.SignStreamURL(raw, vid, p.UserID, libID, ClipTTL)
	if err != nil {
		httperror.Write(w, r, httperror.Unavailable(30).Wrap(err))
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"url": url, "start": a, "end": b, "expires_at": exp})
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

// ListEvalSets implements GET /api/review/eval-sets.
func (h *Handler) ListEvalSets(w http.ResponseWriter, r *http.Request) {
	if _, ok := gate(w, r); !ok {
		return
	}
	rows, err := h.DB.QueryContext(r.Context(), `SELECT e.id::text, e.name, e.kind, e.language, e.status,
		COUNT(i.id),
		COUNT(i.id) FILTER (WHERE i.status = 'verified'),
		COUNT(i.id) FILTER (WHERE i.status = 'skipped'),
		COUNT(i.id) FILTER (WHERE i.status = 'pending'),
		COALESCE(SUM(GREATEST(i.end_sec - i.start_sec, 0)), 0),
		COALESCE(SUM(GREATEST(i.end_sec - i.start_sec, 0)) FILTER (WHERE i.status = 'verified'), 0),
		e.created_at, e.frozen_at
		FROM eval_sets e
		LEFT JOIN eval_items i ON i.eval_set_id = e.id
		GROUP BY e.id
		ORDER BY e.created_at DESC`)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("eval sets").Wrap(err))
		return
	}
	defer func() { _ = rows.Close() }()
	out := []EvalSetRow{}
	for rows.Next() {
		var row EvalSetRow
		if err := rows.Scan(&row.ID, &row.Name, &row.Kind, &row.Language, &row.Status,
			&row.TotalItems, &row.VerifiedItems, &row.SkippedItems, &row.PendingItems,
			&row.TotalSec, &row.VerifiedSec, &row.CreatedAt, &row.FrozenAt); err != nil {
			httperror.Write(w, r, httperror.Internal("eval sets").Wrap(err))
			return
		}
		out = append(out, row)
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"items": out})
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

// CreateEvalSet implements POST /api/review/eval-sets.
func (h *Handler) CreateEvalSet(w http.ResponseWriter, r *http.Request) {
	p, ok := gate(w, r)
	if !ok {
		return
	}
	var b CreateEvalSetBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		httperror.Write(w, r, httperror.BadRequest("a JSON body").With("code", "bad_body"))
		return
	}
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		httperror.Write(w, r, httperror.BadRequest("name is required").With("code", "invalid").With("field", "name"))
		return
	}
	if b.Kind == "" {
		b.Kind = "asr"
	}
	if b.Kind != "asr" && b.Kind != "retrieval" {
		httperror.Write(w, r, httperror.BadRequest("kind must be asr or retrieval").With("code", "invalid").With("field", "kind"))
		return
	}
	if b.Language == "" {
		b.Language = "ar"
	}
	videoSet := map[string]struct{}{}
	videos := []string{}
	for _, it := range b.Items {
		if _, err := uuid.Parse(it.VideoID); err != nil {
			httperror.Write(w, r, httperror.BadRequest("item video_id must be a UUID"))
			return
		}
		if _, err := uuid.Parse(it.TranscriptID); err != nil {
			httperror.Write(w, r, httperror.BadRequest("item transcript_id must be a UUID"))
			return
		}
		if _, err := uuid.Parse(it.LibraryID); err != nil {
			httperror.Write(w, r, httperror.BadRequest("item library_id must be a UUID"))
			return
		}
		if _, seen := videoSet[it.VideoID]; !seen {
			videoSet[it.VideoID] = struct{}{}
			videos = append(videos, it.VideoID)
		}
	}
	ctx := r.Context()
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("begin").Wrap(err))
		return
	}
	defer func() { _ = tx.Rollback() }()
	setID := uuid.NewString()
	if _, err := tx.ExecContext(ctx, `INSERT INTO eval_sets (id, name, kind, language, status, video_ids, created_by)
		VALUES ($1, $2, $3, $4, 'active', $5::uuid[], $6)`,
		setID, b.Name, b.Kind, b.Language, pq.Array(videos), nullable(p.UserID)); err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			httperror.Write(w, r, httperror.Conflict("", "eval set name already exists"))
			return
		}
		httperror.Write(w, r, httperror.Internal("create eval set").Wrap(err))
		return
	}
	for _, it := range b.Items {
		var spk any
		if it.SpeakerID != "" {
			if _, err := uuid.Parse(it.SpeakerID); err == nil {
				spk = it.SpeakerID
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO eval_items
			(id, eval_set_id, video_id, transcript_id, segment_seq, start_sec, end_sec, speaker_id, library_id, original_text)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			ON CONFLICT (eval_set_id, transcript_id, segment_seq) DO NOTHING`,
			uuid.NewString(), setID, it.VideoID, it.TranscriptID, it.SegmentSeq,
			it.StartSec, it.EndSec, spk, it.LibraryID, it.OriginalText); err != nil {
			httperror.Write(w, r, httperror.Internal("insert eval item").Wrap(err))
			return
		}
	}
	if err := tx.Commit(); err != nil {
		httperror.Write(w, r, httperror.Internal("commit").Wrap(err))
		return
	}
	common.WriteJSON(w, r, http.StatusCreated, map[string]any{"id": setID, "items": len(b.Items)})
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
}

// ListEvalItems implements GET /api/review/eval-sets/{id}/items.
func (h *Handler) ListEvalItems(w http.ResponseWriter, r *http.Request) {
	if _, ok := gate(w, r); !ok {
		return
	}
	setID := chi.URLParam(r, "id")
	if _, err := uuid.Parse(setID); err != nil {
		httperror.Write(w, r, httperror.NotFound("eval set"))
		return
	}
	limit, e := common.QueryInt(r, "limit", 100)
	if e != nil {
		httperror.Write(w, r, e)
		return
	}
	limit = max(1, min(limit, 500))
	where := []string{"i.eval_set_id = $1"}
	args := []any{setID}
	if st := r.URL.Query().Get("status"); st != "" {
		if !in([]string{"pending", "verified", "skipped"}, st) {
			httperror.Write(w, r, httperror.InvalidQuery("unknown status"))
			return
		}
		args = append(args, st)
		where = append(where, fmt.Sprintf("i.status = $%d", len(args)))
	}
	args = append(args, limit)
	rows, err := h.DB.QueryContext(r.Context(), `SELECT i.id::text, i.eval_set_id::text, i.video_id::text,
		COALESCE(`+videotitle.SQL("v.title", "v.filename")+`, ''),
		i.transcript_id::text, i.segment_seq, i.start_sec, i.end_sec, i.speaker_id::text, i.library_id::text,
		COALESCE(NULLIF(t.language, ''), e.language, 'ar'),
		i.original_text, COALESCE(s.text, i.original_text), i.ref_text,
		COALESCE((SELECT text FROM transcript_segments WHERE transcript_id = i.transcript_id AND seq = i.segment_seq - 1), ''),
		COALESCE((SELECT text FROM transcript_segments WHERE transcript_id = i.transcript_id AND seq = i.segment_seq + 1), ''),
		i.status, i.edit_count, i.verified_at
		FROM eval_items i
		JOIN eval_sets e ON e.id = i.eval_set_id
		LEFT JOIN videos v ON v.id = i.video_id
		LEFT JOIN transcripts t ON t.id = i.transcript_id
		LEFT JOIN transcript_segments s ON s.transcript_id = i.transcript_id AND s.seq = i.segment_seq
		WHERE `+strings.Join(where, " AND ")+fmt.Sprintf(` ORDER BY i.video_id, i.segment_seq LIMIT $%d`, len(args)), args...)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("eval items").Wrap(err))
		return
	}
	defer func() { _ = rows.Close() }()
	out := []EvalItemRow{}
	for rows.Next() {
		var row EvalItemRow
		if err := rows.Scan(&row.ID, &row.EvalSetID, &row.VideoID, &row.VideoTitle,
			&row.TranscriptID, &row.SegmentSeq, &row.StartSec, &row.EndSec, &row.SpeakerID, &row.LibraryID,
			&row.Language, &row.OriginalText, &row.CurrentText, &row.RefText,
			&row.Before, &row.After, &row.Status, &row.EditCount, &row.VerifiedAt); err != nil {
			httperror.Write(w, r, httperror.Internal("eval items").Wrap(err))
			return
		}
		row.Direction = Direction(row.Language)
		out = append(out, row)
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"items": out})
}

// VerifyEvalItemBody is POST /api/review/eval-sets/{id}/items/{itemId}/verify's body.
type VerifyEvalItemBody struct {
	Action string `json:"action"` // verify (default) | skip
	Text   string `json:"text"`
	Before string `json:"before"`
}

// VerifyEvalItem implements POST /api/review/eval-sets/{id}/items/{itemId}/verify.
func (h *Handler) VerifyEvalItem(w http.ResponseWriter, r *http.Request) {
	p, ok := gate(w, r)
	if !ok {
		return
	}
	setID := chi.URLParam(r, "id")
	itemID := chi.URLParam(r, "itemId")
	if _, err := uuid.Parse(setID); err != nil {
		httperror.Write(w, r, httperror.NotFound("eval set"))
		return
	}
	if _, err := uuid.Parse(itemID); err != nil {
		httperror.Write(w, r, httperror.NotFound("eval item"))
		return
	}
	var b VerifyEvalItemBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		httperror.Write(w, r, httperror.BadRequest("a JSON body").With("code", "bad_body"))
		return
	}
	if b.Action == "" {
		b.Action = "verify"
	}
	if b.Action != "verify" && b.Action != "skip" {
		httperror.Write(w, r, httperror.BadRequest("action must be verify or skip").With("code", "unknown_action"))
		return
	}
	b.Text = strings.TrimSpace(b.Text)
	ctx := r.Context()
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("begin").Wrap(err))
		return
	}
	defer func() { _ = tx.Rollback() }()
	var tid, origText, curText string
	var seq int
	err = tx.QueryRowContext(ctx, `SELECT i.transcript_id::text, i.segment_seq, i.original_text, COALESCE(s.text, i.original_text)
		FROM eval_items i
		LEFT JOIN transcript_segments s ON s.transcript_id = i.transcript_id AND s.seq = i.segment_seq
		WHERE i.id = $1 AND i.eval_set_id = $2 FOR UPDATE OF i`, itemID, setID).
		Scan(&tid, &seq, &origText, &curText)
	if errors.Is(err, sql.ErrNoRows) {
		httperror.Write(w, r, httperror.NotFound("eval item"))
		return
	}
	if err != nil {
		httperror.Write(w, r, httperror.Internal("load eval item").Wrap(err))
		return
	}
	now := h.now()
	if b.Action == "skip" {
		if _, err := tx.ExecContext(ctx, `UPDATE eval_items SET status = 'skipped', verified_by = $2, verified_at = $3 WHERE id = $1`,
			itemID, nullable(p.UserID), now); err != nil {
			httperror.Write(w, r, httperror.Internal("skip eval item").Wrap(err))
			return
		}
		if err := tx.Commit(); err != nil {
			httperror.Write(w, r, httperror.Internal("commit").Wrap(err))
			return
		}
		common.WriteJSON(w, r, http.StatusOK, map[string]any{"status": "skipped", "edit_id": nil, "text": curText})
		return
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
	if finalText != curText {
		res, err := transcript.ApplyEdit(ctx, tx, transcript.Edit{
			TranscriptID: tid,
			SegmentSeq:   seq,
			CharStart:    0,
			CharLen:      len([]rune(before)),
			Before:       before,
			After:        finalText,
			UserID:       p.UserID,
		})
		if err != nil {
			writeEditErr(w, r, err)
			return
		}
		editID = res.EditID
		finalText = res.Text
		editDelta = 1
	}
	if _, err := tx.ExecContext(ctx, `UPDATE eval_items
		SET status = 'verified', ref_text = $2, verified_by = $3, verified_at = $4, edit_count = edit_count + $5
		WHERE id = $1`, itemID, finalText, nullable(p.UserID), now, editDelta); err != nil {
		httperror.Write(w, r, httperror.Internal("verify eval item").Wrap(err))
		return
	}
	if err := tx.Commit(); err != nil {
		httperror.Write(w, r, httperror.Internal("commit").Wrap(err))
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{
		"status":  "verified",
		"edit_id": nullable(editID),
		"text":    finalText,
	})
}
