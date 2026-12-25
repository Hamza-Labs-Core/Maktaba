package review

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/queues"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript"
)

// ---------- edit history (story 52.9) ----------

// EditRow is one transcript_edits row.
type EditRow struct {
	ID          string     `json:"id"`
	SegmentSeq  int        `json:"segment_seq"`
	CharStart   int        `json:"char_start"`
	CharLen     int        `json:"char_len"`
	Before      string     `json:"before"`
	After       string     `json:"after"`
	FlagID      *string    `json:"flag_id"`
	BatchID     *string    `json:"batch_id"`
	User        *string    `json:"user"`
	CreatedAt   time.Time  `json:"created_at"`
	UndoneAt    *time.Time `json:"undone_at"`
	CarriedFrom *string    `json:"carried_from"`
	Active      bool       `json:"active"`
}

// History is every fix of the video's transcripts, newest first (GET
// /api/videos/{id}/transcript/edits, which the core keeps).
func History(ctx context.Context, db querier, id string) (any, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, httperror.BadRequest("malformed id")
	}
	rows, err := db.QueryContext(ctx, `SELECT e.id::text, e.segment_seq, e.char_start, e.char_len,
		e.before, e.after, e.flag_id::text, e.batch_id::text, u.username, e.created_at, e.undone_at,
		e.carried_from::text, t.is_active
		FROM transcript_edits e JOIN transcripts t ON t.id = e.transcript_id
		LEFT JOIN users u ON u.id = e.user_id
		WHERE t.video_id = $1 ORDER BY e.created_at DESC, e.id DESC LIMIT 500`, id)
	if err != nil {
		return nil, httperror.Internal("edits").Wrap(err)
	}
	defer func() { _ = rows.Close() }()
	out := []EditRow{}
	for rows.Next() {
		var e EditRow
		if err := rows.Scan(&e.ID, &e.SegmentSeq, &e.CharStart, &e.CharLen, &e.Before, &e.After, &e.FlagID,
			&e.BatchID, &e.User, &e.CreatedAt, &e.UndoneAt, &e.CarriedFrom, &e.Active); err != nil {
			return nil, httperror.Internal("edits").Wrap(err)
		}
		out = append(out, e)
	}
	return map[string]any{"items": out}, nil
}

// ---------- fix a word from the transcript (story 52.12) ----------

// FixBody is POST /api/videos/{id}/transcript/words's body: a span of one sentence, in
// code points, as the reviewer saw it, and what to do with it.
type FixBody struct {
	SegmentSeq int    `json:"segment_seq"`
	CharStart  int    `json:"char_start"`
	CharLen    int    `json:"char_len"`
	Before     string `json:"before"`
	Text       string `json:"text"`
	Action     string `json:"action"` // correct (default), name, dictionary
	Language   string `json:"language"`
}

// FixWord resolves an open flag on the span, else makes a manual flag with the action's
// status; a correction edits the sentence. It answers the sentence as it now reads (POST
// /api/videos/{id}/transcript/words, which the core keeps).
func (s *Service) FixWord(ctx context.Context, tx *sql.Tx, user, vid string, body FixBody) (map[string]any, error) {
	if _, err := uuid.Parse(vid); err != nil {
		return nil, httperror.BadRequest("malformed id")
	}
	if body.Action == "" {
		body.Action = "correct"
	}
	body.Text = strings.TrimSpace(body.Text)
	if body.Action != "correct" && body.Action != "name" && body.Action != "dictionary" {
		return nil, httperror.BadRequest("unknown action").With("code", "unknown_action")
	}
	if body.Action == "correct" && body.Text == "" {
		return nil, httperror.BadRequest("a correction needs its text").With("code", "text_required")
	}
	if body.CharLen <= 0 || body.CharStart < 0 {
		return nil, httperror.BadRequest("a span of the sentence").With("code", "bad_span")
	}
	var tid, lib, lang string
	var track sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT t.id::text, v.library_id::text, COALESCE(t.language, ''), t.audio_track_id
		FROM transcripts t JOIN videos v ON v.id = t.video_id WHERE t.video_id = $1 AND t.is_active`, vid).
		Scan(&tid, &lib, &lang, &track)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httperror.NotFound("no transcript")
	}
	if err != nil {
		return nil, httperror.Internal("transcript").Wrap(err)
	}
	if body.Language != "" {
		lang = body.Language
	}
	var ctxText string
	var segStart, segEnd float64
	if err := tx.QueryRowContext(ctx, `SELECT text, start_sec, end_sec FROM transcript_segments
		WHERE transcript_id = $1 AND seq = $2`, tid, body.SegmentSeq).Scan(&ctxText, &segStart, &segEnd); err != nil {
		return nil, httperror.NotFound("sentence")
	}
	var flagID string
	err = tx.QueryRowContext(ctx, `SELECT id::text FROM word_flags WHERE transcript_id = $1 AND segment_seq = $2
		AND status = 'open' AND char_start < $4 AND char_start + char_len > $3 ORDER BY char_start LIMIT 1`,
		tid, body.SegmentSeq, body.CharStart, body.CharStart+body.CharLen).Scan(&flagID)
	now := s.now()
	if errors.Is(err, sql.ErrNoRows) {
		flagID = uuid.NewString()
		scores, _ := json.Marshal(map[string]any{"manual": true, "time_estimated": true})
		_, err = tx.ExecContext(ctx, `INSERT INTO word_flags (id, kind, transcript_id, video_id, library_id,
			audio_track_id, segment_seq, char_start, char_len, start_sec, end_sec, original, context, language,
			reasons, scores, priority, candidates, key, status)
			VALUES ($1, 'word', $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, 0, '[]', $16, 'open')
			ON CONFLICT (transcript_id, segment_seq, char_start) DO UPDATE SET status = 'open',
			char_len = excluded.char_len, original = excluded.original, reasons = excluded.reasons,
			resolved_by = NULL
			RETURNING id::text`,
			flagID, tid, vid, lib, track, body.SegmentSeq, body.CharStart, body.CharLen, segStart, segEnd,
			body.Before, ctxText, lang, pq.Array([]string{"manual"}), string(scores), Key(body.Before))
		if err == nil {
			_ = tx.QueryRowContext(ctx, `SELECT id::text FROM word_flags WHERE transcript_id = $1 AND segment_seq = $2 AND char_start = $3`,
				tid, body.SegmentSeq, body.CharStart).Scan(&flagID)
		}
	}
	if err != nil {
		return nil, httperror.Internal("flag").Wrap(err)
	}
	f, err := loadFlag(ctx, tx, flagID, true)
	if err != nil {
		return nil, httperror.Internal("flag").Wrap(err)
	}
	// the reviewer's own span, whatever span the open flag had
	f.CharStart, f.CharLen, f.Original = body.CharStart, body.CharLen, body.Before
	rb := ResolveBody{Action: body.Action, Text: body.Text}
	editID, err := s.resolveOne(ctx, tx, f, rb, user, "", now)
	if err != nil {
		return nil, EditError(err)
	}
	if err := s.learn(ctx, tx, f, rb, user, editID); err != nil {
		return nil, httperror.Internal("vocabulary").Wrap(err)
	}
	var text string
	_ = tx.QueryRowContext(ctx, `SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = $2`,
		tid, body.SegmentSeq).Scan(&text)
	return map[string]any{
		"segment_seq": body.SegmentSeq, "text": text, "flag_id": flagID, "edit_id": nullable(editID),
	}, nil
}

// ---------- a library's word review settings (story 52.14) ----------

// Settings is a library's word_review key: what it sets (absent keys take the home's
// default, rules.word_review).
type Settings struct {
	Enabled       *bool           `json:"enabled,omitempty"`
	Backfill      *bool           `json:"backfill,omitempty"`
	Sensitivity   *string         `json:"sensitivity,omitempty"`
	BudgetPerHour *int            `json:"budget_per_hour,omitempty"`
	Reasons       map[string]bool `json:"reasons,omitempty"`
	ReviewersNote *string         `json:"reviewers_note,omitempty"`
}

// Validate names the first field that cannot be stored.
func (s Settings) Validate() (string, string) {
	if s.Sensitivity != nil && !oneOf([]string{"low", "normal", "high"}, *s.Sensitivity) {
		return "sensitivity", "low, normal or high"
	}
	if s.BudgetPerHour != nil && (*s.BudgetPerHour < 10 || *s.BudgetPerHour > 200) {
		return "budget_per_hour", "from 10 to 200"
	}
	for k := range s.Reasons {
		if !oneOf(Switchable, k) {
			return "reasons." + k, "not a reason a library can turn off"
		}
	}
	if s.ReviewersNote != nil && len([]rune(*s.ReviewersNote)) > 500 {
		return "reviewers_note", "at most 500 characters"
	}
	return "", ""
}

// form is a library's settings as a screen's form holds them: one field each, a reason as
// reason_<name>.
func (s Settings) form() map[string]any {
	out := map[string]any{}
	if s.Enabled != nil {
		out["enabled"] = *s.Enabled
	}
	if s.Backfill != nil {
		out["backfill"] = *s.Backfill
	}
	if s.Sensitivity != nil {
		out["sensitivity"] = *s.Sensitivity
	}
	if s.BudgetPerHour != nil {
		out["budget_per_hour"] = *s.BudgetPerHour
	}
	if s.ReviewersNote != nil {
		out["reviewers_note"] = *s.ReviewersNote
	}
	for _, r := range Switchable {
		on := true
		if v, ok := s.Reasons[r]; ok {
			on = v
		}
		out["reason_"+r] = on
	}
	return out
}

// settingsFromForm reads a screen's form into Settings: a switch is a boolean, a number may
// come as text; an empty value is not set.
func settingsFromForm(f map[string]any) (Settings, string) {
	var s Settings
	boolOf := func(v any) *bool {
		b, ok := v.(bool)
		if !ok {
			return nil
		}
		return &b
	}
	s.Enabled, s.Backfill = boolOf(f["enabled"]), boolOf(f["backfill"])
	if v, ok := f["sensitivity"].(string); ok && v != "" {
		s.Sensitivity = &v
	}
	switch v := f["budget_per_hour"].(type) {
	case float64:
		n := int(v)
		s.BudgetPerHour = &n
	case string:
		if strings.TrimSpace(v) != "" {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil {
				return s, "budget_per_hour"
			}
			s.BudgetPerHour = &n
		}
	}
	if v, ok := f["reviewers_note"].(string); ok {
		s.ReviewersNote = &v
	}
	for _, r := range Switchable {
		if b := boolOf(f["reason_"+r]); b != nil {
			if s.Reasons == nil {
				s.Reasons = map[string]bool{}
			}
			s.Reasons[r] = *b
		}
	}
	return s, ""
}

func libSettings(ctx context.Context, db querier, lib string) (Settings, bool, error) {
	var raw []byte
	err := db.QueryRowContext(ctx, `SELECT COALESCE(settings -> 'word_review', 'null'::jsonb) FROM libraries WHERE id = $1`, lib).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Settings{}, false, nil
	}
	if err != nil {
		return Settings{}, false, err
	}
	var s Settings
	_ = json.Unmarshal(raw, &s) // a stored llm_judge key of a test build is simply not read
	return s, true, nil
}

func reviewersNote(ctx context.Context, db querier, lib string) string {
	s, _, _ := libSettings(ctx, db, lib)
	if s.ReviewersNote != nil {
		return *s.ReviewersNote
	}
	var raw []byte
	if db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = 'rules.word_review'`).Scan(&raw) == nil {
		var home struct {
			Note string `json:"reviewers_note"`
		}
		if json.Unmarshal(raw, &home) == nil {
			return home.Note
		}
	}
	return ""
}

// SettingsGetIn is review.library_settings_get's input; Form answers the values as a
// screen's form holds them.
type SettingsGetIn struct {
	Library string `json:"library"`
	Form    bool   `json:"form"`
}

// SettingsGet is review.library_settings_get (GET /api/libraries/{id}/word-review): the
// library's own values, and the backfill's progress (transcripts checked of all).
func (s *Service) SettingsGet(ctx context.Context, c *hostops.Caller, in *SettingsGetIn) (any, error) {
	lib := in.Library
	if _, err := uuid.Parse(lib); err != nil {
		return nil, httperror.BadRequest("malformed id")
	}
	set, found, err := libSettings(ctx, c.DB, lib)
	if err != nil {
		return nil, httperror.Internal("settings").Wrap(err)
	}
	if !found {
		return nil, httperror.NotFound("library " + lib)
	}
	if in.Form {
		return set.form(), nil
	}
	var total, checked int
	var hours float64
	_ = c.DB.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(v.duration_sec), 0) / 3600.0,
		COUNT(*) FILTER (WHERE EXISTS (SELECT 1 FROM processing_done_subjects d
			WHERE d.library_id = v.library_id AND d.stage = 'word_check' AND d.subject_id = v.id))
		FROM transcripts t JOIN videos v ON v.id = t.video_id WHERE v.library_id = $1 AND t.is_active`, lib).
		Scan(&total, &hours, &checked)
	return map[string]any{
		"settings": set,
		"backfill": map[string]any{
			"transcripts": total, "checked": checked, "audio_hours": hours,
			// at 10 CPU-seconds an audio hour, the most a check costs
			"cpu_hours_left": float64(total-checked) / max(1, float64(total)) * hours * 10 / 3600,
		},
	}, nil
}

// SettingsPutIn is review.library_settings_put's input: the library and its settings (the
// old route's body), or, from a screen, its form's values.
type SettingsPutIn struct {
	Library string `json:"library"`
	Settings
	Form map[string]any `json:"form"`
}

// SettingsPut is review.library_settings_put (PUT /api/libraries/{id}/word-review):
// validated, stored as the library's word_review key, and the library's transcripts
// checked again (the fingerprint decides which have work); a backfill turned off cancels
// its pending jobs.
func (s *Service) SettingsPut(ctx context.Context, c *hostops.Caller, in *SettingsPutIn) (any, any, error) {
	lib := in.Library
	if _, err := uuid.Parse(lib); err != nil {
		return nil, nil, httperror.BadRequest("malformed id")
	}
	set := in.Settings
	if in.Form != nil {
		var bad string
		if set, bad = settingsFromForm(in.Form); bad != "" {
			return nil, nil, httperror.BadRequest(bad+": a number").With("field", bad).With("code", "invalid")
		}
	}
	if field, why := set.Validate(); field != "" {
		return nil, nil, httperror.BadRequest(field+": "+why).With("field", field).With("code", "invalid")
	}
	raw, _ := json.Marshal(set)
	tx := c.Tx
	res, err := tx.ExecContext(ctx, `UPDATE libraries SET settings = jsonb_set(COALESCE(settings, '{}'::jsonb),
		'{word_review}', $2::jsonb, true) WHERE id = $1`, lib, string(raw))
	if err != nil {
		return nil, nil, httperror.Internal("save").Wrap(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, nil, httperror.NotFound("library " + lib)
	}
	if set.Backfill != nil && !*set.Backfill {
		if _, err := tx.ExecContext(ctx, `UPDATE processing_jobs SET state = 'cancelled', finished_at = now(),
			pause_requested = false, paused_reason = NULL
			WHERE stage = 'word_check' AND library_id = $1 AND state IN ('pending', 'paused')
			  AND (payload ->> 'backfill') = 'true'`, lib); err != nil {
			return nil, nil, httperror.Internal("cancel backfill").Wrap(err)
		}
	}
	prio := 600
	if _, err := queues.Enqueue(ctx, tx, queues.EnqueueParams{
		SubjectKind: "library", SubjectID: lib, Stage: "word_check", Priority: &prio, Force: true,
		Reason: map[string]any{"why": "word_review_settings", "by": "admin"}, Payload: map[string]any{"recheck": true},
	}); err != nil {
		return nil, nil, httperror.Internal("recheck").Wrap(err)
	}
	c.Note([]string{lib}, map[string]int{"libraries": 1})
	return map[string]any{"settings": set}, nil, nil
}

// ---------- vocabulary (story 52.10) ----------

// Vocab is one vocabulary row.
type Vocab struct {
	ID        string    `json:"id"`
	Scope     string    `json:"scope"`
	LibraryID *string   `json:"library_id"`
	Language  string    `json:"language"`
	Term      string    `json:"term"`
	Key       string    `json:"key"`
	Kind      string    `json:"kind"`
	Variants  []string  `json:"variants"`
	Source    string    `json:"source"`
	Uses      int       `json:"uses"`
	CreatedAt time.Time `json:"created_at"`
}

// VocabListIn is review.vocabulary_list's input (GET /api/vocabulary's query).
type VocabListIn struct {
	Q        string `json:"q"`
	Kind     string `json:"kind"`
	Language string `json:"language"`
	Scope    string `json:"scope"`
	Library  string `json:"library"`
}

// vocabScope is the condition that keeps a reviewer's vocabulary to the home's words and
// their libraries'.
func vocabScope(c *hostops.Caller, add func(cond string, v any)) {
	if set, ok := scoped(c); ok {
		add("(library_id IS NULL OR library_id::text = ANY($%d))", set)
	}
}

// VocabList is review.vocabulary_list: a reviewer sees the home's words and their
// libraries'.
func (s *Service) VocabList(ctx context.Context, c *hostops.Caller, in *VocabListIn) (any, error) {
	where, args := []string{"true"}, []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if in.Q != "" {
		add("(term ILIKE '%%' || $%[1]d || '%%' OR key = $%[1]d)", in.Q)
	}
	for _, f := range []struct{ name, val string }{{"kind", in.Kind}, {"language", in.Language}, {"scope", in.Scope}} {
		if f.val != "" {
			add(f.name+" = $%d", f.val)
		}
	}
	if in.Library != "" {
		if _, err := uuid.Parse(in.Library); err != nil {
			return nil, httperror.InvalidQuery("library is not an id")
		}
		add("library_id = $%d", in.Library)
	}
	vocabScope(c, add)
	rows, err := c.DB.QueryContext(ctx, `SELECT id::text, scope, library_id::text, language, term, key, kind,
		variants, source, uses, created_at FROM vocabulary WHERE `+strings.Join(where, " AND ")+
		` ORDER BY uses DESC, term LIMIT 1000`, args...)
	if err != nil {
		return nil, httperror.Internal("vocabulary").Wrap(err)
	}
	defer func() { _ = rows.Close() }()
	out := []Vocab{}
	for rows.Next() {
		var v Vocab
		var variants pq.StringArray
		if err := rows.Scan(&v.ID, &v.Scope, &v.LibraryID, &v.Language, &v.Term, &v.Key, &v.Kind, &variants,
			&v.Source, &v.Uses, &v.CreatedAt); err != nil {
			return nil, httperror.Internal("vocabulary").Wrap(err)
		}
		v.Variants = append([]string{}, variants...)
		out = append(out, v)
	}
	return map[string]any{"items": out}, nil
}

// VocabBody adds or edits an entry.
type VocabBody struct {
	Scope     string   `json:"scope"`
	LibraryID string   `json:"library_id"`
	Language  string   `json:"language"`
	Term      string   `json:"term"`
	Kind      string   `json:"kind"`
	Variants  []string `json:"variants"`
}

func (b *VocabBody) check() (string, string) {
	b.Term = strings.TrimSpace(b.Term)
	if b.Scope == "" {
		b.Scope = "library"
	}
	if b.Kind == "" {
		b.Kind = "word"
	}
	switch {
	case b.Term == "":
		return "term", "required"
	case b.Language == "":
		return "language", "required"
	case !oneOf([]string{"word", "name", "term"}, b.Kind):
		return "kind", "word, name or term"
	case b.Scope != "home" && b.Scope != "library":
		return "scope", "home or library"
	case b.Scope == "library":
		if _, err := uuid.Parse(b.LibraryID); err != nil {
			return "library_id", "a library's id"
		}
	}
	return "", ""
}

func (b VocabBody) lib() any {
	if b.Scope == "home" {
		return nil
	}
	return b.LibraryID
}

// vocabLibrary is the library a vocabulary word of scope and library touches: a home word
// is an admin's.
func vocabLibrary(scope, lib string) []uuid.UUID {
	if scope == "home" {
		return []uuid.UUID{AdminOnly}
	}
	if u, err := uuid.Parse(lib); err == nil {
		return []uuid.UUID{u}
	}
	return []uuid.UUID{}
}

// VocabAdd is review.vocabulary_add (POST /api/vocabulary). Its undo deletes it.
func (s *Service) VocabAdd(ctx context.Context, c *hostops.Caller, b *VocabBody) (any, any, error) {
	if field, why := b.check(); field != "" {
		return nil, nil, httperror.BadRequest(field+": "+why).With("field", field)
	}
	tx := c.Tx
	id := uuid.NewString()
	key := Key(b.Term)
	if _, err := tx.ExecContext(ctx, "SAVEPOINT sp_vocab"); err != nil {
		return nil, nil, httperror.Internal("savepoint").Wrap(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO vocabulary (id, scope, library_id, language, term, key, kind, variants, source, added_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'manual', $9)`,
		id, b.Scope, b.lib(), b.Language, b.Term, key, b.Kind, pq.Array(nonNilStrings(b.Variants)), c.UserID); err != nil {
		_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_vocab")
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "UNIQUE constraint") {
			return nil, nil, httperror.Conflict("", "already in the vocabulary")
		}
		return nil, nil, httperror.Internal("add").Wrap(err)
	}
	if err := rescore(ctx, tx, key, b.Language); err != nil {
		return nil, nil, httperror.Internal("rescore").Wrap(err)
	}
	c.Note([]string{id}, map[string]int{"vocabulary": 1})
	return map[string]any{"id": id, "key": key}, map[string]any{"id": id}, nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// VocabEditIn is review.vocabulary_edit's input (PUT /api/vocabulary/{id}).
type VocabEditIn struct {
	ID string `json:"id"`
	VocabBody
}

// vocabIDLibrary is the library an op on a vocabulary word touches.
func vocabIDLibrary(ctx context.Context, db *sql.DB, id string) ([]uuid.UUID, error) {
	if _, err := uuid.Parse(id); err != nil {
		return []uuid.UUID{}, nil
	}
	var scope string
	var lib sql.NullString
	err := db.QueryRowContext(ctx, `SELECT scope, library_id::text FROM vocabulary WHERE id = $1`, id).Scan(&scope, &lib)
	if errors.Is(err, sql.ErrNoRows) {
		return []uuid.UUID{}, nil
	}
	if err != nil {
		return nil, err
	}
	return vocabLibrary(scope, lib.String), nil
}

// VocabEdit is review.vocabulary_edit: term, kind and variants.
func (s *Service) VocabEdit(ctx context.Context, c *hostops.Caller, b *VocabEditIn) (any, any, error) {
	id := b.ID
	if _, err := uuid.Parse(id); err != nil {
		return nil, nil, httperror.NotFound("entry")
	}
	b.Term = strings.TrimSpace(b.Term)
	if b.Term == "" || (b.Kind != "" && !oneOf([]string{"word", "name", "term"}, b.Kind)) {
		return nil, nil, httperror.BadRequest("term, and kind word, name or term").With("field", "term")
	}
	res, err := c.Tx.ExecContext(ctx, `UPDATE vocabulary SET term = $2, key = $3,
		kind = COALESCE(NULLIF($4, ''), kind), variants = $5 WHERE id = $1`,
		id, b.Term, Key(b.Term), b.Kind, pq.Array(nonNilStrings(b.Variants)))
	if err != nil {
		return nil, nil, httperror.Internal("edit").Wrap(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, nil, httperror.NotFound("entry")
	}
	c.Note([]string{id}, map[string]int{"vocabulary": 1})
	return map[string]any{"id": id}, nil, nil
}

// VocabDelete is review.vocabulary_delete (DELETE /api/vocabulary/{id}): the transcripts
// whose flags the word had accepted are checked again, so they open again.
func (s *Service) VocabDelete(ctx context.Context, c *hostops.Caller, in *IDIn) (any, any, error) {
	id := in.ID
	if _, err := uuid.Parse(id); err != nil {
		return nil, nil, httperror.NotFound("entry")
	}
	var key, lang string
	err := c.Tx.QueryRowContext(ctx, `DELETE FROM vocabulary WHERE id = $1 RETURNING key, language`, id).Scan(&key, &lang)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, EditError(transcript.ErrNotFound)
	}
	if err != nil {
		return nil, nil, EditError(err)
	}
	if err := rescore(ctx, c.Tx, key, lang); err != nil {
		return nil, nil, EditError(err)
	}
	c.Note([]string{id}, map[string]int{"vocabulary": 1})
	return map[string]any{"deleted": id}, nil, nil
}

// MaxImport is the largest vocabulary CSV (the uploads' limit, story 62.02).
const MaxImport = 8 << 20

// VocabImportIn is review.vocabulary_import's input: the CSV sent first as an upload, and
// the scope and library its rows go to.
type VocabImportIn struct {
	UploadID string `json:"upload_id"`
	Scope    string `json:"scope"`
	Library  string `json:"library"`
	// Form is the screen's import form: the file's upload and the library its words go to
	// (none: the whole home's).
	Form *struct {
		UploadID string `json:"upload_id"`
		Library  string `json:"library"`
	} `json:"form"`
}

// norm reads the screen's form into the input.
func (in *VocabImportIn) norm() *VocabImportIn {
	if f := in.Form; f != nil {
		in.UploadID, in.Library, in.Scope, in.Form = f.UploadID, f.Library, "home", nil
		if in.Library != "" {
			in.Scope = "library"
		}
	}
	return in
}

// VocabImport is review.vocabulary_import (POST /api/vocabulary/import): a CSV of term,
// kind, language, variants (separated by |). Good rows go in; the answer lists the bad ones
// with why.
func (s *Service) VocabImport(ctx context.Context, c *hostops.Caller, in *VocabImportIn) (any, any, error) {
	in.norm()
	if c.Upload == nil {
		return nil, nil, hostops.ErrUpload
	}
	body, err := c.Upload(in.UploadID)
	if err != nil {
		return nil, nil, err
	}
	if len(body) > MaxImport {
		body = body[:MaxImport]
	}
	rd := csv.NewReader(io.LimitReader(bytes.NewReader(body), MaxImport))
	rd.FieldsPerRecord = -1
	type bad struct {
		Line   int    `json:"line"`
		Reason string `json:"reason"`
	}
	var bads []bad
	added := 0
	tx := c.Tx
	if in.Scope != "home" && in.Library != "" {
		// the library is there (a row naming another would fail the whole import)
		var n int
		if _, err := uuid.Parse(in.Library); err == nil {
			_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM libraries WHERE id = $1`, in.Library).Scan(&n)
		}
		if n == 0 {
			return nil, nil, httperror.BadRequest("library_id: a library's id").With("field", "library_id")
		}
	}
	// good rows go in 500 at a time; a row already there is left as it is
	var batch []VocabBody
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		var sb strings.Builder
		args := make([]any, 0, len(batch)*9)
		sb.WriteString(`INSERT INTO vocabulary (id, scope, library_id, language, term, key, kind, variants, source, added_by) VALUES `)
		for i, b := range batch {
			if i > 0 {
				sb.WriteString(", ")
			}
			n := i * 9
			fmt.Fprintf(&sb, "($%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, 'import', $%d)", n+1, n+2, n+3, n+4, n+5, n+6, n+7, n+8, n+9)
			args = append(args, uuid.NewString(), b.Scope, b.lib(), b.Language, b.Term, Key(b.Term), b.Kind,
				pq.Array(nonNilStrings(b.Variants)), c.UserID)
		}
		sb.WriteString(` ON CONFLICT (scope, owner, language, key, term) DO NOTHING`)
		res, err := tx.ExecContext(ctx, sb.String(), args...)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		added += int(n)
		batch = batch[:0]
		return nil
	}
	for line := 1; ; line++ {
		rec, err := rd.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			bads = append(bads, bad{line, "not CSV"})
			break
		}
		if line == 1 && len(rec) > 0 && strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(rec[0], "\ufeff")), "term") {
			continue
		}
		if len(rec) < 3 {
			bads = append(bads, bad{line, "term, kind and language are needed"})
			continue
		}
		b := VocabBody{Scope: in.Scope, LibraryID: in.Library, Term: rec[0], Kind: strings.TrimSpace(rec[1]), Language: strings.TrimSpace(rec[2])}
		if len(rec) > 3 && strings.TrimSpace(rec[3]) != "" {
			b.Variants = strings.Split(rec[3], "|")
		}
		if field, why := b.check(); field != "" {
			bads = append(bads, bad{line, field + ": " + why})
			continue
		}
		if batch = append(batch, b); len(batch) == 500 {
			if err := flush(); err != nil {
				return nil, nil, httperror.Internal("import").Wrap(err)
			}
		}
	}
	if err := flush(); err != nil {
		return nil, nil, httperror.Internal("import").Wrap(err)
	}
	if bads == nil {
		bads = []bad{}
	}
	c.Note(nil, map[string]int{"added": added, "bad": len(bads)})
	return map[string]any{"added": added, "bad": bads}, nil, nil
}

// File is a CSV an op made: the old routes stream it, a screen downloads it once.
type File struct {
	Name string
	Body []byte
}

// download answers a file: its one-use URL for a screen.
func download(c *hostops.Caller, f File) (any, error) {
	if c.Download == nil {
		return nil, errors.New("review: no download for this call")
	}
	url, err := c.Download(f.Name, "text/csv; charset=utf-8", f.Body)
	if err != nil {
		return nil, err
	}
	return map[string]any{"url": url}, nil
}

// VocabCSV is the vocabulary as CSV: a reviewer's of the home's words and their libraries'.
func VocabCSV(ctx context.Context, c *hostops.Caller) (File, error) {
	where, args := "true", []any{}
	if set, ok := scoped(c); ok {
		where, args = "(library_id IS NULL OR library_id::text = ANY($1))", []any{set}
	}
	rows, err := c.DB.QueryContext(ctx, `SELECT term, kind, language, array_to_string(variants, '|'),
		scope, COALESCE(library_id::text, ''), uses FROM vocabulary WHERE `+where+` ORDER BY language, term`, args...)
	if err != nil {
		return File{}, httperror.Internal("export").Wrap(err)
	}
	defer func() { _ = rows.Close() }()
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{"term", "kind", "language", "variants", "scope", "library_id", "uses"})
	for rows.Next() {
		var rec [6]string
		var uses int
		if rows.Scan(&rec[0], &rec[1], &rec[2], &rec[3], &rec[4], &rec[5], &uses) == nil {
			_ = cw.Write(append(rec[:], fmt.Sprint(uses)))
		}
	}
	cw.Flush()
	return File{Name: "vocabulary.csv", Body: buf.Bytes()}, nil
}

// Empty is the input of an op that takes none.
type Empty struct{}

// CorrectionsIn is review.corrections_export's input.
type CorrectionsIn struct {
	Library string `json:"library"`
}

// CorrectionsCSV is every live correction with its audio span and a clip URL that works
// for 24 hours (for whoever later fine-tunes a model; nothing is trained here); a
// reviewer's of their libraries.
func (s *Service) CorrectionsCSV(ctx context.Context, c *hostops.Caller, in *CorrectionsIn) (File, error) {
	args := []any{}
	where := "e.undone_at IS NULL"
	if lib := in.Library; lib != "" {
		if _, err := uuid.Parse(lib); err != nil {
			return File{}, httperror.InvalidQuery("library is not an id")
		}
		args = append(args, lib)
		where += fmt.Sprintf(" AND v.library_id = $%d", len(args))
	}
	if set, ok := scoped(c); ok {
		args = append(args, set)
		where += fmt.Sprintf(" AND v.library_id::text = ANY($%d)", len(args))
	}
	rows, err := c.DB.QueryContext(ctx, `SELECT t.video_id::text, v.library_id::text, COALESCE(a.track_index, 0),
		COALESCE(f.start_sec, s.start_sec), COALESCE(f.end_sec, s.end_sec), e.before, e.after,
		COALESCE(t.language, ''), COALESCE(u.username, ''), e.created_at
		FROM transcript_edits e JOIN transcripts t ON t.id = e.transcript_id JOIN videos v ON v.id = t.video_id
		LEFT JOIN transcript_segments s ON s.transcript_id = e.transcript_id AND s.seq = e.segment_seq
		LEFT JOIN word_flags f ON f.id = e.flag_id LEFT JOIN audio_tracks a ON a.id = t.audio_track_id
		LEFT JOIN users u ON u.id = e.user_id WHERE `+where+` ORDER BY e.created_at`, args...)
	if err != nil {
		return File{}, httperror.Internal("export").Wrap(err)
	}
	defer func() { _ = rows.Close() }()
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	_ = cw.Write([]string{"video", "track", "start", "end", "heard", "meant", "language", "user", "time", "clip"})
	for rows.Next() {
		var vid, lib, before, after, lang, user string
		var track int
		var start, end sql.NullFloat64
		var at time.Time
		if rows.Scan(&vid, &lib, &track, &start, &end, &before, &after, &lang, &user, &at) != nil {
			continue
		}
		a, b := ClipWindow(start, end, start, end, false)
		clip := ""
		if s.Signer != nil {
			raw := fmt.Sprintf("/stream/clip/%s?track=%d&start=%.2f&end=%.2f", vid, track, a, b)
			if u, _, err := s.Signer.SignStreamURL(raw, vid, c.UserID, lib, 24*time.Hour); err == nil {
				clip = u
			}
		}
		_ = cw.Write([]string{vid, fmt.Sprint(track), fmt.Sprintf("%.2f", a), fmt.Sprintf("%.2f", b), before, after,
			lang, user, at.UTC().Format(time.RFC3339), clip})
	}
	cw.Flush()
	return File{Name: "corrections.csv", Body: buf.Bytes()}, nil
}
