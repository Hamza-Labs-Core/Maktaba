package review

// Fix everywhere and fix runs (Epic 62 story 62.09, README §8.2 and §8.3).
//
// A person corrects a line, then Fix everywhere applies the same change to every matching
// line of a library (or, for an admin, of several), as one run per library:
//
//	review.fix_preview  counts the matches with FindSpans over the best-scoring 2,000 videos
//	                    of the keyword index (BM25), for at most 3 s (complete: false when
//	                    there may be more); the run itself has no cap
//	review.fix_start    one review_fix_runs row per library under one group_id, state queued,
//	                    each with its own batch_id, and the stage review_fix enqueued for each
//	                    library in the same transaction; with "also fix future transcripts",
//	                    a correction rule (auto_apply for exact, suggest for folded: an
//	                    automatic rule needs exact matching, rules.go)
//	review.fix_undo     undo a run or a group: queued -> cancelled, running -> undo_queued
//	                    (after its page), finished -> undo_queued; the rule it made disabled
//	review.fix_cancel   cancel a waiting or running run (after its page)
//	review.fix_runs     the runs screen's list (and review.fix_run one run, for its progress)
//
// and the runner ops the stage review_fix calls through trusted/hostop, page by page, each one
// transaction that moves the run's cursor (so a killed runner resumes there, and no match is
// edited twice):
//
//	review.fix_page     while the run is not listed, one batch of its videos into
//	                    review_fix_run_videos; then the next 50 videos, each match applied with
//	                    ApplyEdit under the run's batch_id (a stale one skipped and counted)
//	review.undo_page    200 of the run's edits undone, newest first (UndoBatch's logic; an edit
//	                    changed since is skipped and counted)
//	review.fix_fail     a run the stage gave up on
//
// Postgres only (README §8.5): the listing's filter is the keyword index's BM25 score.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/queues"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/searchindex"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/textnorm"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript"
)

// The sizes of a fix run's work.
const (
	// FixListBatch is how many videos one listing call adds, per pass, at most.
	FixListBatch = 5000
	// FixPageVideos is how many listed videos one page fixes.
	FixPageVideos = 50
	// FixUndoPage is how many edits one undo page undoes.
	FixUndoPage = 200
	// FixPreviewVideos is how many of the best-scoring videos a preview counts in.
	FixPreviewVideos = 2000
	// FixPreviewTime is how long a preview counts, at most.
	FixPreviewTime = 3 * time.Second
	// FixStage is the stage that drains a library's runs.
	FixStage = "review_fix"
	// maxFixWords bounds the words of a fix (code points).
	maxFixWords = 200
	// maxFixLibraries bounds the libraries one start or preview names.
	maxFixLibraries = 100
)

// fixSizes are the sizes the ops use (tests make them small).
var fixSizes = struct{ list, page, undo, preview, marks int }{FixListBatch, FixPageVideos, FixUndoPage,
	FixPreviewVideos, MarkBatch}

// The states of a run.
const (
	RunQueued     = "queued"
	RunRunning    = "running"
	RunDone       = "done"
	RunFailed     = "failed"
	RunCancelled  = "cancelled"
	RunUndoQueued = "undo_queued"
	RunUndoing    = "undoing"
	RunUndone     = "undone"
)

// codeInvalid and codeLibrary are the door's problem codes (actions.CodeInvalid,
// actions.CodeLibrary), which an op answers as a hostops.Refusal.
const (
	codeInvalid  = "plugin_action_invalid"
	codeLibrary  = "plugin_action_library"
	codeNotFound = "not_found"
)

func invalid(detail string) error {
	return &hostops.Refusal{Status: http.StatusUnprocessableEntity, Code: codeInvalid, Detail: detail}
}

func notYours(detail string) error {
	return &hostops.Refusal{Status: http.StatusForbidden, Code: codeLibrary, Detail: detail}
}

// FixWords are a fix's words and matching, as the dialog sends them.
type FixWords struct {
	Before    string `json:"before"`
	After     string `json:"after"`
	MatchMode string `json:"match_mode"`
	// Language is the transcripts' language ("" from the dialog: Arabic when the words are
	// Arabic, else every language).
	Language string `json:"language"`
}

// norm checks the words: both given and different, at most 200 code points, exact or folded
// (fuzzy needs a person to look at each match, on the similar screen).
func (w *FixWords) norm() error {
	w.Before, w.After = strings.TrimSpace(w.Before), strings.TrimSpace(w.After)
	switch {
	case w.Before == "":
		return invalid("before: required")
	case w.After == "":
		return invalid("after: required")
	case w.Before == w.After:
		return invalid("after: the same as before")
	case len([]rune(w.Before)) > maxFixWords || len([]rune(w.After)) > maxFixWords:
		return invalid("before, after: at most 200 characters")
	case FoldKey(w.Before) == "":
		return invalid("before: needs a letter or a digit")
	}
	if w.MatchMode == "" {
		w.MatchMode = "exact"
	}
	switch w.MatchMode {
	case "exact", "folded":
	case "fuzzy":
		return invalid("match_mode: fuzzy needs a person to check each match (Find Similar); a run is exact or folded")
	default:
		return invalid("match_mode: exact or folded")
	}
	w.Language = strings.TrimSpace(w.Language)
	if w.Language == "" && arabic(w.Before) {
		w.Language = "ar"
	}
	return nil
}

// ruleLanguage is the language of the rule a run makes: its own, else English.
func (w *FixWords) ruleLanguage() string {
	if w.Language != "" {
		return w.Language
	}
	return "en"
}

func arabic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Arabic, r) {
			return true
		}
	}
	return false
}

// fixSpans are the spans of text a run changes: the matches of before (exact, or exact and
// folded), right to left, none that already reads after, none overlapping another.
func fixSpans(text, before, after, mode string) []SpanMatch {
	all := FindSpans(text, before, true, mode == "folded", false)
	out := make([]SpanMatch, 0, len(all))
	for _, sp := range all {
		if sp.Matched != after {
			out = append(out, sp)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CharStart > out[j].CharStart })
	kept := out[:0]
	left := -1
	for _, sp := range out {
		if left >= 0 && sp.CharStart+sp.CharLen > left {
			continue
		}
		kept = append(kept, sp)
		left = sp.CharStart
	}
	return kept
}

// libraryIDs reads a list of library ids, refusing what is not one, without repeats.
func libraryIDs(list []string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range list {
		u, err := uuid.Parse(strings.TrimSpace(s))
		if err != nil {
			return nil, invalid("libraries: " + clip(s, 40) + " is not a library id")
		}
		if !seen[u.String()] {
			seen[u.String()] = true
			out = append(out, u.String())
		}
	}
	if len(out) > maxFixLibraries {
		return nil, invalid(fmt.Sprintf("libraries: at most %d", maxFixLibraries))
	}
	return out, nil
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// allLibraries are every library of the home (an admin's "all").
func allLibraries(ctx context.Context, q querier) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT id::text FROM libraries ORDER BY name, id LIMIT $1`, maxFixLibraries)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// clipURL is a signed clip of one line (empty without a signer).
func (s *Service) clipURL(c *hostops.Caller, vid, lib string, track int, start, end float64) string {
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

// ---- preview -------------------------------------------------------------------------

// FixPreviewIn is review.fix_preview's input.
type FixPreviewIn struct {
	FixWords
	Libraries []string `json:"libraries"`
}

// FixCount is one library's count in a preview.
type FixCount struct {
	LibraryID string `json:"library_id"`
	Matches   int    `json:"matches"`
	Videos    int    `json:"videos"`
	Complete  bool   `json:"complete"`
}

// FixExample is one line a fix would change, with its clip.
type FixExample struct {
	Text       string  `json:"text"`
	VideoID    string  `json:"video_id"`
	VideoTitle string  `json:"video_title"`
	LibraryID  string  `json:"library_id"`
	SegmentSeq int     `json:"segment_seq"`
	StartSec   float64 `json:"start_sec"`
	EndSec     float64 `json:"end_sec"`
	Direction  string  `json:"direction"`
	ClipURL    string  `json:"clip_url,omitempty"`
}

// fixPreviewLibraries are the libraries a preview or a start names (Libraries of the op):
// those it names; none is an admin's "all" (or a reviewer's own, read by the op).
func fixPreviewLibraries(_ context.Context, _ *sql.DB, in *FixPreviewIn) ([]uuid.UUID, error) {
	return ids(in.Libraries...), nil
}

// FixPreview is review.fix_preview: per library, the matches and their videos among the
// best-scoring 2,000 videos (and the videos the keyword index has no document for, found
// through the sentences' own index), counted for at most 3 s; complete is false when there
// may be more. Three example lines.
func (s *Service) FixPreview(ctx context.Context, c *hostops.Caller, in *FixPreviewIn) (any, error) {
	if err := in.norm(); err != nil {
		return nil, err
	}
	libs, err := libraryIDs(in.Libraries)
	if err != nil {
		return nil, err
	}
	if len(libs) == 0 {
		if c.Libraries != nil {
			libs, err = libraryIDs(c.Libraries)
		} else {
			libs, err = allLibraries(ctx, c.DB)
		}
		if err != nil {
			return nil, err
		}
	}
	for _, l := range libs {
		if !mayTouch(c, l) {
			return nil, notYours("library " + l + " is not one you review")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, FixPreviewTime+2*time.Second)
	defer cancel()
	tx, err := c.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("SET LOCAL statement_timeout = '%dms'", FixPreviewTime.Milliseconds())); err != nil {
		return nil, err
	}
	ready, err := searchindex.Ready(ctx, tx)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(FixPreviewTime)
	out := []FixCount{}
	examples := []FixExample{}
	for i, lib := range libs {
		n := FixCount{LibraryID: lib, Complete: true}
		if time.Now().After(deadline) {
			n.Complete = false
			out = append(out, n)
			continue
		}
		sp := fmt.Sprintf("fix_preview_%d", i)
		if _, err := tx.ExecContext(ctx, "SAVEPOINT "+sp); err != nil {
			return nil, err
		}
		err := s.countLibrary(ctx, c, tx, &in.FixWords, lib, ready, deadline, &n, &examples)
		if err != nil {
			if !isStatementTimeout(err) && !errors.Is(err, context.DeadlineExceeded) {
				return nil, err
			}
			if _, rerr := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+sp); rerr != nil {
				return nil, rerr
			}
			n.Complete = false
		}
		_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT "+sp)
		out = append(out, n)
	}
	return map[string]any{"per_library": out, "examples": examples, "mode": in.MatchMode,
		"rule_action": ruleAction(in.MatchMode)}, nil
}

// countLibrary counts one library's matches into n (and the first examples).
func (s *Service) countLibrary(ctx context.Context, c *hostops.Caller, tx *sql.Tx, w *FixWords, lib string,
	ready bool, deadline time.Time, n *FixCount, examples *[]FixExample) error {
	var videoIDs []string
	missing := false
	if ready {
		var err error
		videoIDs, missing, err = lookupSimilarVideoIDs(ctx, tx, textnorm.Normalize(w.Before), lib, w.Language, fixSizes.preview)
		if err != nil {
			return err
		}
		if len(videoIDs) >= fixSizes.preview {
			n.Complete = false
		}
	}
	var tsq string
	if !ready || missing {
		var variants map[string][]string
		if w.MatchMode == "folded" {
			var keys []string
			for _, word := range strings.Fields(w.Before) {
				if k := FoldKey(word); k != "" {
					keys = append(keys, k)
				}
			}
			if err := optionalLookup(ctx, tx, "fix_preview_folded", func() error {
				var lerr error
				variants, lerr = lookupShownTermsByKeys(ctx, tx, keys, lib)
				return lerr
			}); err != nil {
				return err
			}
		}
		tsq = buildSimilarTSQuery(strings.Fields(w.Before), variants, nil, w.MatchMode == "folded", false)
	}
	q, args := buildSimilarSegmentsSQL(similarSegQueryOpts{Language: w.Language, LibraryID: lib, BM25Ready: ready,
		HasMissingDocs: missing, VideoIDs: videoIDs, FallbackTSQ: tsq, Limit: maxVideoSegmentScan + 1})
	if q == "" {
		return nil
	}
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	videos := map[string]bool{}
	scanned := 0
	for rows.Next() {
		var segID int64
		var tid, vid, title, rlib, text, lang string
		var seq, track int
		var st, en float64
		if err := rows.Scan(&segID, &tid, &vid, &title, &rlib, &seq, &text, &st, &en, &lang, &track); err != nil {
			return err
		}
		scanned++
		if scanned > maxVideoSegmentScan || time.Now().After(deadline) {
			n.Complete = false
			break
		}
		spans := fixSpans(text, w.Before, w.After, w.MatchMode)
		if len(spans) == 0 {
			continue
		}
		n.Matches += len(spans)
		videos[vid] = true
		if len(*examples) < 3 {
			*examples = append(*examples, FixExample{Text: text, VideoID: vid, VideoTitle: title, LibraryID: rlib,
				SegmentSeq: seq, StartSec: st, EndSec: en, Direction: Direction(lang),
				ClipURL: s.clipURL(c, vid, rlib, track, st, en)})
		}
	}
	n.Videos = len(videos)
	return rows.Err()
}

// ruleAction is what the rule "also fix future transcripts" makes does: an automatic fix needs
// exact matching (rules.go), so a folded run's rule only suggests.
func ruleAction(mode string) string {
	if mode == "exact" {
		return "auto_apply"
	}
	return "suggest"
}

// ---- start ---------------------------------------------------------------------------

// FixFuture is the dialog's "also fix future transcripts".
type FixFuture struct {
	On    bool   `json:"on"`
	Scope string `json:"scope"` // library (default) | global (an admin's)
}

// FixStartIn is review.fix_start's input.
type FixStartIn struct {
	FixWords
	Libraries  []string   `json:"libraries"`
	SourceEdit string     `json:"source_edit"`
	Future     *FixFuture `json:"future"`
}

// fixStartLibraries are the libraries a start touches: each it names, and AdminOnly for a
// global rule.
func fixStartLibraries(_ context.Context, _ *sql.DB, in *FixStartIn) ([]uuid.UUID, error) {
	out := ids(in.Libraries...)
	if in.Future != nil && in.Future.On && in.Future.Scope == "global" {
		out = append(out, AdminOnly)
	}
	return out, nil
}

// FixRunRef is a run a start or an undo answers.
type FixRunRef struct {
	ID        string `json:"id"`
	LibraryID string `json:"library_id"`
	State     string `json:"state"`
}

// FixStart is review.fix_start.
func (s *Service) FixStart(ctx context.Context, c *hostops.Caller, in *FixStartIn) (any, any, error) {
	if err := in.norm(); err != nil {
		return nil, nil, err
	}
	libs, err := libraryIDs(in.Libraries)
	if err != nil {
		return nil, nil, err
	}
	if c.Libraries != nil {
		// a reviewer fixes the line's library alone, which the door checked is theirs
		if len(libs) != 1 {
			return nil, nil, invalid("libraries: a reviewer names exactly one library, the line's")
		}
	} else if len(libs) == 0 {
		if libs, err = allLibraries(ctx, c.Tx); err != nil {
			return nil, nil, err
		}
	}
	for _, l := range libs {
		if !mayTouch(c, l) {
			return nil, nil, notYours("library " + l + " is not one you review")
		}
	}
	if len(libs) == 0 {
		return nil, nil, invalid("libraries: none to fix")
	}
	future := in.Future != nil && in.Future.On
	scope := "library"
	if future && in.Future.Scope != "" {
		scope = in.Future.Scope
	}
	if future && scope != "library" && scope != "global" {
		return nil, nil, invalid("future.scope: library or global")
	}
	if future && scope == "global" && !c.IsAdmin {
		return nil, nil, notYours("a rule for every library is an admin's")
	}
	var source any
	if in.SourceEdit != "" {
		u, err := uuid.Parse(in.SourceEdit)
		if err != nil {
			return nil, nil, invalid("source_edit: not an edit id")
		}
		source = u.String()
	}
	creator := creatorOf(c)
	group := uuid.NewString()
	rules := map[string]string{} // library ("" for the global rule) -> rule id
	if future {
		targets := libs
		if scope == "global" {
			targets = []string{""}
		}
		for _, l := range targets {
			b := RuleBody{Scope: scope, ScopeID: l, Language: in.ruleLanguage(), Wrong: in.Before,
				RightText: in.After, MatchMode: in.MatchMode, Action: ruleAction(in.MatchMode)}
			if field, why := b.validate(); field != "" {
				return nil, nil, invalid(field + ": " + why)
			}
			id, err := saveRule(ctx, c.Tx, &b, c.UserID)
			if err != nil {
				return nil, nil, err
			}
			rules[l] = id
		}
	}
	runs := []FixRunRef{}
	runIDs := []string{}
	for _, l := range libs {
		var exists bool
		if err := c.Tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM libraries WHERE id = $1)`, l).Scan(&exists); err != nil {
			return nil, nil, err
		}
		if !exists {
			return nil, nil, &hostops.Refusal{Status: http.StatusNotFound, Code: codeNotFound, Detail: "no library " + l}
		}
		rule := rules[l]
		if scope == "global" {
			rule = rules[""]
		}
		id, err := queueRun(ctx, c.Tx, runSpec{group: group, library: l, words: &in.FixWords, source: source,
			rule: rule, creator: creator})
		if err != nil {
			return nil, nil, err
		}
		runs = append(runs, FixRunRef{ID: id, LibraryID: l, State: RunQueued})
		runIDs = append(runIDs, id)
	}
	ruleIDs := make([]string, 0, len(rules))
	for _, id := range rules {
		ruleIDs = append(ruleIDs, id)
	}
	sort.Strings(ruleIDs)
	c.Note(append(runIDs, ruleIDs...), map[string]int{"runs": len(runs), "rules": len(ruleIDs)})
	c.NoteRun(group, "")
	var ruleID any
	if len(ruleIDs) > 0 {
		ruleID = ruleIDs[0]
	}
	res := map[string]any{"group_id": group, "runs": runs, "rule_id": ruleID, "rule_ids": ruleIDs}
	if future {
		res["rule_action"] = ruleAction(in.MatchMode)
	}
	return res, map[string]any{"group_id": group}, nil
}

// creatorOf is who starts a run: the caller, or no one (uuid.Nil) when not a user.
func creatorOf(c *hostops.Caller) string {
	if u, err := uuid.Parse(c.UserID); err == nil {
		return u.String()
	}
	return uuid.Nil.String()
}

// runSpec is one run to queue.
type runSpec struct {
	group, library string
	words          *FixWords
	source         any
	// rule is the rule a start's "also fix future transcripts" made, or the rule a catch-up
	// run applies (story 62.10); empty for none
	rule string
	// onlySkipped: a catch-up run (story 62.10), over the transcripts marked rules_skipped
	onlySkipped bool
	// scope and scopeID are the rule's scope a run's listing keeps to (a catch-up run's, or
	// a speaker rule's "Apply to existing transcripts")
	scope, scopeID string
	creator        string
}

// queueRun inserts a queued run and enqueues the stage review_fix for its library, in the
// caller's transaction: a drainer that is finishing gets rerun_requested, and the engine runs
// one follow-up job when it ends (no lost wake-up, no schedule).
func queueRun(ctx context.Context, tx *sql.Tx, s runSpec) (string, error) {
	id := uuid.NewString()
	if _, err := tx.ExecContext(ctx, `INSERT INTO review_fix_runs
		(id, group_id, library_id, language, before_text, after_text, match_mode, source_edit, rule_id,
		 only_rules_skipped, rule_scope, rule_scope_id, batch_id, state, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, 'queued', $14)`,
		id, s.group, s.library, s.words.Language, s.words.Before, s.words.After, s.words.MatchMode, s.source,
		nullable(s.rule), s.onlySkipped, nullable(s.scope), nullable(s.scopeID), uuid.NewString(), s.creator); err != nil {
		return "", err
	}
	if _, err := queues.Enqueue(ctx, tx, queues.EnqueueParams{SubjectKind: "library", SubjectID: s.library, Stage: FixStage,
		Reason: queues.ReasonFor(ctx, "fix_run", map[string]any{"group_id": s.group})}); err != nil {
		return "", fmt.Errorf("enqueue %s: %w", FixStage, err)
	}
	return id, nil
}

// saveRule writes a correction rule (one for the scope, owner, language, words and mode: the
// same again updates it and turns it on), as Find Similar's rule does.
func saveRule(ctx context.Context, tx *sql.Tx, b *RuleBody, userID string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `INSERT INTO correction_rules
		(id, scope, scope_id, language, wrong, wrong_key, right_text, match_mode, action, enabled, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, true, $10)
		ON CONFLICT (scope, owner, language, wrong_key, match_mode)
		DO UPDATE SET right_text = excluded.right_text, action = excluded.action, enabled = true, updated_at = now()
		RETURNING id::text`,
		uuid.NewString(), b.Scope, b.scopeIDParam(), b.Language, b.Wrong, FoldKey(b.Wrong), b.RightText,
		b.MatchMode, b.Action, nullable(userID)).Scan(&id)
	return id, err
}

// ---- undo and cancel -------------------------------------------------------------------

// FixRunIn names a run or a group of runs.
type FixRunIn struct {
	RunID   string `json:"run_id"`
	GroupID string `json:"group_id"`
}

func (in *FixRunIn) check() error {
	if (in.RunID == "") == (in.GroupID == "") {
		return invalid("run_id or group_id, one of them")
	}
	for _, v := range []string{in.RunID, in.GroupID} {
		if _, err := uuid.Parse(v); v != "" && err != nil {
			return invalid("not a run id: " + clip(v, 40))
		}
	}
	return nil
}

// fixRunLibraries are the libraries of the runs named.
func fixRunLibraries(ctx context.Context, db *sql.DB, in *FixRunIn) ([]uuid.UUID, error) {
	if in.check() != nil {
		return []uuid.UUID{}, nil
	}
	return librariesOf(ctx, db, `SELECT DISTINCT library_id::text FROM review_fix_runs
		WHERE ($1 <> '' AND id::text = $1) OR ($2 <> '' AND group_id::text = $2)`, in.RunID, in.GroupID)
}

type lockedRun struct {
	id, library, state, rule string
	// catchUp: a catch-up run (story 62.10), whose rule it applied but did not make
	catchUp bool
}

// lockRuns locks the runs named, oldest first.
func lockRuns(ctx context.Context, c *hostops.Caller, in *FixRunIn) ([]lockedRun, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	rows, err := c.Tx.QueryContext(ctx, `SELECT id::text, library_id::text, state, COALESCE(rule_id::text, ''),
		only_rules_skipped
		FROM review_fix_runs WHERE ($1 <> '' AND id::text = $1) OR ($2 <> '' AND group_id::text = $2)
		ORDER BY created_at, id FOR UPDATE`, in.RunID, in.GroupID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []lockedRun
	for rows.Next() {
		var r lockedRun
		if err := rows.Scan(&r.id, &r.library, &r.state, &r.rule, &r.catchUp); err != nil {
			return nil, err
		}
		if !mayTouch(c, r.library) {
			return nil, notYours("a run of a library you do not review")
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, &hostops.Refusal{Status: http.StatusNotFound, Code: codeNotFound, Detail: "no such run"}
	}
	return out, nil
}

func setState(ctx context.Context, tx *sql.Tx, id, state string, finished bool) error {
	q := `UPDATE review_fix_runs SET state = $2 WHERE id = $1`
	if finished {
		q = `UPDATE review_fix_runs SET state = $2, finished_at = now() WHERE id = $1`
	}
	_, err := tx.ExecContext(ctx, q, id, state)
	return err
}

func enqueueFix(ctx context.Context, tx *sql.Tx, lib, why string) error {
	if _, err := queues.Enqueue(ctx, tx, queues.EnqueueParams{SubjectKind: "library", SubjectID: lib, Stage: FixStage,
		Reason: queues.ReasonFor(ctx, why, nil)}); err != nil {
		return fmt.Errorf("enqueue %s: %w", FixStage, err)
	}
	return nil
}

// FixUndo is review.fix_undo: a finished run (done, failed or cancelled) is undone by the
// stage, a waiting one is simply cancelled, a running one is undone after its page (the
// page holds the run's row; the stage then takes it as undo_queued). The rule it made is
// disabled at once (not a catch-up run's: it applied a rule a person made, story 62.10).
func (s *Service) FixUndo(ctx context.Context, c *hostops.Caller, in *FixRunIn) (any, any, error) {
	runs, err := lockRuns(ctx, c, in)
	if err != nil {
		return nil, nil, err
	}
	out := []FixRunRef{}
	n := 0
	for _, r := range runs {
		state := r.state
		switch r.state {
		case RunQueued:
			state = RunCancelled
			if err := setState(ctx, c.Tx, r.id, state, true); err != nil {
				return nil, nil, err
			}
		case RunRunning, RunDone, RunFailed, RunCancelled:
			state = RunUndoQueued
			if err := setState(ctx, c.Tx, r.id, state, false); err != nil {
				return nil, nil, err
			}
			if err := enqueueFix(ctx, c.Tx, r.library, "fix_undo"); err != nil {
				return nil, nil, err
			}
		}
		if state != r.state {
			n++
		}
		if r.rule != "" && !r.catchUp {
			if _, err := c.Tx.ExecContext(ctx, `UPDATE correction_rules SET enabled = false, updated_at = now()
				WHERE id = $1 AND enabled`, r.rule); err != nil {
				return nil, nil, err
			}
		}
		out = append(out, FixRunRef{ID: r.id, LibraryID: r.library, State: state})
	}
	c.Note(refIDs(out), map[string]int{"undone": n})
	c.NoteRun(firstNonEmpty(in.GroupID, in.RunID), firstNonEmpty(in.GroupID, in.RunID))
	return map[string]any{"runs": out}, nil, nil
}

// FixCancel is review.fix_cancel: a waiting run is cancelled, a running one after its page.
// What it already fixed stays (Undo run undoes it).
func (s *Service) FixCancel(ctx context.Context, c *hostops.Caller, in *FixRunIn) (any, any, error) {
	runs, err := lockRuns(ctx, c, in)
	if err != nil {
		return nil, nil, err
	}
	out := []FixRunRef{}
	n := 0
	for _, r := range runs {
		state := r.state
		if r.state == RunQueued || r.state == RunRunning {
			state = RunCancelled
			n++
			if err := setState(ctx, c.Tx, r.id, state, true); err != nil {
				return nil, nil, err
			}
		}
		out = append(out, FixRunRef{ID: r.id, LibraryID: r.library, State: state})
	}
	c.Note(refIDs(out), map[string]int{"cancelled": n})
	return map[string]any{"runs": out}, nil, nil
}

func refIDs(l []FixRunRef) []string {
	out := make([]string, 0, len(l))
	for _, r := range l {
		out = append(out, r.ID)
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ---- the runs screen --------------------------------------------------------------------

// FixRun is one run as the runs screen shows it.
type FixRun struct {
	ID           string     `json:"id"`
	GroupID      string     `json:"group_id"`
	LibraryID    string     `json:"library_id"`
	Library      string     `json:"library"`
	Language     string     `json:"language"`
	Before       string     `json:"before"`
	After        string     `json:"after"`
	Change       string     `json:"change"`
	MatchMode    string     `json:"match_mode"`
	State        string     `json:"state"`
	Active       bool       `json:"active"`
	Listed       bool       `json:"listed"`
	VideosDone   int        `json:"videos_done"`
	VideosTotal  *int       `json:"videos_total"`
	Applied      int        `json:"applied"`
	SkippedStale int        `json:"skipped_stale"`
	Undone       int        `json:"undone"`
	UndoSkipped  int        `json:"undo_skipped"`
	RuleID       *string    `json:"rule_id"`
	BatchID      string     `json:"batch_id"`
	CreatedBy    string     `json:"created_by"`
	CreatedAt    time.Time  `json:"created_at"`
	FinishedAt   *time.Time `json:"finished_at"`
	Error        string     `json:"error"`
	Direction    string     `json:"direction"`
	// Filters open Find Similar on the run's new words in its library (the runs screen's
	// "Show lines": runs.get, then navigate:similar).
	Filters map[string]string `json:"filters"`
}

const fixRunCols = `r.id::text, r.group_id::text, r.library_id::text, COALESCE(l.name, ''), r.language,
	r.before_text, r.after_text, r.match_mode, r.state, r.listed, r.videos_done, r.videos_total, r.applied,
	r.skipped_stale, r.undone, r.undo_skipped, r.rule_id::text, r.batch_id::text, COALESCE(u.username, ''),
	r.created_at, r.finished_at, COALESCE(r.error, '')
	FROM review_fix_runs r LEFT JOIN libraries l ON l.id = r.library_id LEFT JOIN users u ON u.id = r.created_by`

func scanRun(sc interface{ Scan(...any) error }) (FixRun, error) {
	var r FixRun
	var total sql.NullInt64
	var rule sql.NullString
	var fin sql.NullTime
	if err := sc.Scan(&r.ID, &r.GroupID, &r.LibraryID, &r.Library, &r.Language, &r.Before, &r.After, &r.MatchMode,
		&r.State, &r.Listed, &r.VideosDone, &total, &r.Applied, &r.SkippedStale, &r.Undone, &r.UndoSkipped, &rule,
		&r.BatchID, &r.CreatedBy, &r.CreatedAt, &fin, &r.Error); err != nil {
		return r, err
	}
	if total.Valid && total.Int64 >= 0 && total.Int64 <= 1<<31-1 {
		v := int(total.Int64)
		r.VideosTotal = &v
	}
	if rule.Valid {
		r.RuleID = &rule.String
	}
	if fin.Valid {
		r.FinishedAt = &fin.Time
	}
	r.Change = r.Before + " → " + r.After
	r.Active = r.State == RunQueued || r.State == RunRunning || r.State == RunUndoQueued || r.State == RunUndoing
	r.Direction = "auto"
	if arabic(r.Before) || arabic(r.After) {
		r.Direction = "rtl"
	}
	r.Filters = map[string]string{"q": r.After, "library": r.LibraryID}
	return r, nil
}

// FixRunsIn is review.fix_runs's input: a library and a group to narrow to, and the page.
type FixRunsIn struct {
	Library string `json:"library"`
	Group   string `json:"group"`
	Cursor  string `json:"cursor"`
	Limit   int    `json:"limit"`
}

// FixRuns is review.fix_runs: the runs, newest first, of the caller's libraries (an admin's:
// every library), 50 a page.
func (s *Service) FixRuns(ctx context.Context, c *hostops.Caller, in *FixRunsIn) (any, error) {
	where, args := []string{"true"}, []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if set, ok := scoped(c); ok {
		add("r.library_id::text = ANY($%d)", set)
	}
	if in.Library != "" {
		if _, err := uuid.Parse(in.Library); err != nil {
			return nil, invalid("library: not a library id")
		}
		add("r.library_id = $%d", in.Library)
	}
	if in.Group != "" {
		if _, err := uuid.Parse(in.Group); err != nil {
			return nil, invalid("group: not a group id")
		}
		add("r.group_id = $%d", in.Group)
	}
	if in.Cursor != "" {
		at, id, ok := strings.Cut(in.Cursor, "|")
		t, err := time.Parse(time.RFC3339Nano, at)
		if _, uerr := uuid.Parse(id); !ok || err != nil || uerr != nil {
			return nil, invalid("cursor")
		}
		args = append(args, t, id)
		where = append(where, fmt.Sprintf("(r.created_at, r.id) < ($%d, $%d::uuid)", len(args)-1, len(args)))
	}
	limit := in.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	args = append(args, limit+1)
	rows, err := c.DB.QueryContext(ctx, `SELECT `+fixRunCols+` WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY r.created_at DESC, r.id DESC LIMIT $%d`, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []FixRun{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var next any
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = last.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + last.ID
	}
	return map[string]any{"items": out, "next_cursor": next}, nil
}

// FixRunGetIn names one run.
type FixRunGetIn struct {
	ID string `json:"id"`
	// BlankOK: no run answers nothing (a screen before a run is chosen), not 422.
	BlankOK bool `json:"blank_ok"`
}

// FixRunGet is review.fix_run: one run, for its progress.
func (s *Service) FixRunGet(ctx context.Context, c *hostops.Caller, in *FixRunGetIn) (any, error) {
	if in.ID == "" && in.BlankOK {
		return map[string]any{}, nil
	}
	if _, err := uuid.Parse(in.ID); err != nil {
		return nil, invalid("id: not a run id")
	}
	r, err := scanRun(c.DB.QueryRowContext(ctx, `SELECT `+fixRunCols+` WHERE r.id = $1`, in.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &hostops.Refusal{Status: http.StatusNotFound, Code: codeNotFound, Detail: "no such run"}
	}
	if err != nil {
		return nil, err
	}
	if !mayTouch(c, r.LibraryID) {
		return nil, notYours("a run of a library you do not review")
	}
	return r, nil
}

// ---- the stage's pages (runner ops) --------------------------------------------------------

// FixPageIn is review.fix_page's and review.undo_page's input.
type FixPageIn struct {
	RunID string `json:"run_id"`
}

// FixFailIn is review.fix_fail's input.
type FixFailIn struct {
	RunID string `json:"run_id"`
	Error string `json:"error"`
}

// pageRun is a run as a page reads it, locked.
type pageRun struct {
	id, library, language, before, after, mode, batch, state string
	group, scope, scopeID                                    string
	listed, onlySkipped                                      bool
	cursor                                                   sql.NullString
	videosDone, applied, stale, undone, undoSkipped          int
	total                                                    sql.NullInt64
}

// lockPageRun locks the run of a runner's call: it must be of the job's library.
func lockPageRun(ctx context.Context, c *hostops.Caller, id string) (*pageRun, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, invalid("run_id: not a run id")
	}
	if c.Job == nil || c.Job.SubjectKind != "library" {
		return nil, notYours("a fix run's page is its library's job's")
	}
	var r pageRun
	err := c.Tx.QueryRowContext(ctx, `SELECT id::text, library_id::text, language, before_text, after_text,
		match_mode, batch_id::text, state, group_id::text, COALESCE(rule_scope, ''), COALESCE(rule_scope_id::text, ''),
		listed, only_rules_skipped, cursor::text, videos_done, videos_total, applied, skipped_stale, undone, undo_skipped
		FROM review_fix_runs WHERE id = $1 FOR UPDATE`, id).Scan(&r.id, &r.library, &r.language, &r.before,
		&r.after, &r.mode, &r.batch, &r.state, &r.group, &r.scope, &r.scopeID, &r.listed, &r.onlySkipped, &r.cursor,
		&r.videosDone, &r.total, &r.applied, &r.stale, &r.undone, &r.undoSkipped)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &hostops.Refusal{Status: http.StatusNotFound, Code: codeNotFound, Detail: "no such run (deleted?)"}
	}
	if err != nil {
		return nil, err
	}
	if s, err := uuid.Parse(c.Job.SubjectID); err != nil || s.String() != r.library {
		return nil, notYours("the run is another library's than the job's")
	}
	return &r, nil
}

// answer is what a page answers: the run's state and counts, and whether the stage is done
// with it.
func (r *pageRun) answer(done bool) map[string]any {
	var total any
	if r.total.Valid {
		total = r.total.Int64
	}
	return map[string]any{"run_id": r.id, "state": r.state, "done": done, "listed": r.listed,
		"videos_done": r.videosDone, "videos_total": total, "applied": r.applied, "skipped_stale": r.stale,
		"undone": r.undone, "undo_skipped": r.undoSkipped}
}

// FixPage is review.fix_page: one listing batch while the run is not listed, else one page of
// fixes. A run that is no longer waiting or running (cancelled, or to be undone) answers done.
// A catch-up run (story 62.10) answers not done when it finishes: the next calls clear, a
// batch a call, the marks of the transcripts its group listed once every run of the group is
// done (clearGroupMarks).
func (s *Service) FixPage(ctx context.Context, c *hostops.Caller, in *FixPageIn) (any, any, error) {
	r, err := lockPageRun(ctx, c, in.RunID)
	if err != nil {
		return nil, nil, err
	}
	switch r.state {
	case RunQueued:
		r.state = RunRunning
		if err := setState(ctx, c.Tx, r.id, r.state, false); err != nil {
			return nil, nil, err
		}
	case RunRunning:
	case RunDone:
		if !r.onlySkipped {
			return r.answer(true), nil, nil
		}
		more, err := clearGroupMarks(ctx, c.Tx, r.group, fixSizes.marks)
		if err != nil {
			return nil, nil, err
		}
		return r.answer(!more), nil, nil
	default:
		return r.answer(true), nil, nil
	}
	if !r.listed {
		if err := listBatch(ctx, c.Tx, r); err != nil {
			return nil, nil, err
		}
		return r.answer(false), nil, nil
	}
	if err := s.fixVideos(ctx, c, r); err != nil {
		return nil, nil, err
	}
	// a catch-up run that just finished is called once more, to clear its group's marks
	return r.answer(r.state != RunRunning && (r.state != RunDone || !r.onlySkipped)), nil, nil
}

// minUUID starts a keyset walk.
const minUUID = "00000000-0000-0000-0000-000000000000"

// listBatch adds one batch of the run's videos: in one statement (one snapshot), the next
// videos of the library whose search document matches (the BM25 score as a filter, keyset by
// video id on the document's primary key, so no batch rescans what an earlier one passed) and
// the next videos with an active transcript and no document, which BM25 cannot see; the
// batch ends at the lower of the two passes' last ids, so both cover the same range of ids and
// a document written, rewritten or removed meanwhile never hides a video. Without the BM25
// index (still building, or not on this server) every video with an active transcript is
// listed; a catch-up run (62.10) lists the active transcripts marked rules_skipped in its
// rule's scope, and a speaker rule's "Apply to existing transcripts" the speaker's videos.
func listBatch(ctx context.Context, tx *sql.Tx, r *pageRun) error {
	cursor := minUUID
	if r.cursor.Valid {
		cursor = r.cursor.String
	}
	ready, err := searchindex.Ready(ctx, tx)
	if err != nil {
		return err
	}
	q, args := listSQL(r, cursor, ready)
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	var docs, bare []string
	for rows.Next() {
		var pass int
		var vid string
		if err := rows.Scan(&pass, &vid); err != nil {
			_ = rows.Close()
			return err
		}
		if pass == 1 {
			docs = append(docs, vid)
		} else {
			bare = append(bare, vid)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	// each pass is in id order; a full pass may have more past its last id
	hi := ""
	for _, pass := range [][]string{docs, bare} {
		if len(pass) >= fixSizes.list && (hi == "" || pass[len(pass)-1] < hi) {
			hi = pass[len(pass)-1]
		}
	}
	batch := make([]string, 0, len(docs)+len(bare))
	for _, v := range append(docs, bare...) {
		if hi == "" || v <= hi {
			batch = append(batch, v)
		}
	}
	if len(batch) > 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO review_fix_run_videos (run_id, video_id)
			SELECT $1, v FROM unnest($2::uuid[]) v ON CONFLICT DO NOTHING`, r.id, pq.Array(batch)); err != nil {
			return err
		}
	}
	if hi != "" {
		r.cursor = sql.NullString{String: hi, Valid: true}
		_, err := tx.ExecContext(ctx, `UPDATE review_fix_runs SET cursor = $2 WHERE id = $1`, r.id, hi)
		return err
	}
	// listed: the pages start from the first video
	var total int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM review_fix_run_videos WHERE run_id = $1`, r.id).Scan(&total); err != nil {
		return err
	}
	r.listed, r.cursor, r.total = true, sql.NullString{}, sql.NullInt64{Int64: total, Valid: true}
	_, err = tx.ExecContext(ctx, `UPDATE review_fix_runs SET listed = true, cursor = NULL, videos_total = $2
		WHERE id = $1`, r.id, total)
	return err
}

// bm25Score is lookupSimilarVideoIDs's score expression (similar.go), over $4: below 0 when a
// word of the query is in the document.
const bm25Score = `d.search_text OPERATOR(textsearch.<@>) textsearch.to_bm25query(public.maktaba_normalize($4), 'video_search_docs_bm25_text')`

// listSQL is one listing batch's statement: (pass, video_id) rows, pass 1 the documents that
// match, pass 2 the videos with no document; $1 the library, $2 the language ("" every one),
// $3 the cursor, $4 the words, $5 the batch ($6 a speaker rule's speaker).
//
// A catch-up run (story 62.10) lists only the videos whose active transcript is marked
// rules_skipped (the partial index of slot 0248), and a run that keeps to a rule's scope only
// that scope's videos: the library's (the run's own), the speaker's (speakers are a video's),
// or, for a channel rule, none: the transcript commit resolves no channel, so a channel rule
// never applied to a new transcript, and no video can be found by one.
func listSQL(r *pageRun, cursor string, ready bool) (string, []any) {
	args := []any{r.library, r.language, cursor, textnorm.Normalize(r.before), fixSizes.list}
	lang := `($2 = '' OR t.language = $2)`
	if r.onlySkipped || r.scope == "speaker" || r.scope == "channel" {
		q := `SELECT DISTINCT 2, t.video_id::text FROM transcripts t JOIN videos v ON v.id = t.video_id
			WHERE t.is_active AND v.library_id = $1 AND ` + lang + `
			AND v.deleted_at IS NULL AND t.video_id > $3::uuid AND $4 <> ''`
		if r.onlySkipped {
			q += ` AND t.metadata->>'rules_skipped' = 'true'`
		}
		switch r.scope {
		case "speaker":
			args = append(args, r.scopeID)
			q += ` AND EXISTS (SELECT 1 FROM speakers s WHERE s.video_id = t.video_id AND s.id = $6::uuid)`
		case "channel":
			q += ` AND false`
		}
		return q + ` ORDER BY 2 LIMIT $5`, args
	}
	bare := `p2 AS MATERIALIZED (SELECT DISTINCT t.video_id FROM transcripts t JOIN videos v ON v.id = t.video_id
			WHERE t.is_active AND v.library_id = $1 AND ` + lang + ` AND v.deleted_at IS NULL
			AND t.video_id > $3::uuid`
	if !ready {
		return `WITH ` + bare + ` AND $4 <> '' ORDER BY t.video_id LIMIT $5)
			SELECT 2, video_id::text FROM p2`, args
	}
	return `WITH p1 AS MATERIALIZED (SELECT d.video_id FROM video_search_docs d JOIN videos v ON v.id = d.video_id
			WHERE d.library_id = $1 AND ($2 = '' OR d.language = $2 OR d.language IS NULL)
			AND v.deleted_at IS NULL AND d.video_id > $3::uuid AND ` + bm25Score + ` < 0
			ORDER BY d.video_id LIMIT $5),
		` + bare + ` AND NOT EXISTS (SELECT 1 FROM video_search_docs x WHERE x.video_id = t.video_id)
			ORDER BY t.video_id LIMIT $5)
		SELECT 1, video_id::text FROM p1 UNION ALL SELECT 2, video_id::text FROM p2`, args
}

// fixVideos fixes the run's next page of videos: every match in their active transcripts,
// applied with ApplyEdit under the run's batch_id and the next batch_seq, each in its own
// savepoint (a span that changed meanwhile is counted in skipped_stale), then the cursor and
// the counts. A short page is the last: the run is done.
func (s *Service) fixVideos(ctx context.Context, c *hostops.Caller, r *pageRun) error {
	tx := c.Tx
	cursor := minUUID
	if r.cursor.Valid {
		cursor = r.cursor.String
	}
	rows, err := tx.QueryContext(ctx, `SELECT video_id::text FROM review_fix_run_videos
		WHERE run_id = $1 AND video_id > $2::uuid ORDER BY video_id LIMIT $3`, r.id, cursor, fixSizes.page)
	if err != nil {
		return err
	}
	var videos []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			_ = rows.Close()
			return err
		}
		videos = append(videos, v)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	applied, stale := 0, 0
	if len(videos) > 0 {
		var seq int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(batch_seq), 0) FROM transcript_edits WHERE batch_id = $1`,
			r.batch).Scan(&seq); err != nil {
			return err
		}
		type line struct {
			tid  string
			seq  int
			text string
		}
		var lines []line
		lrows, err := tx.QueryContext(ctx, `SELECT t.id::text, s.seq, s.text FROM transcripts t
			JOIN transcript_segments s ON s.transcript_id = t.id
			WHERE t.video_id = ANY($1::uuid[]) AND t.is_active AND ($2 = '' OR t.language = $2)
			ORDER BY t.id, s.seq`, pq.Array(videos), r.language)
		if err != nil {
			return err
		}
		for lrows.Next() {
			var l line
			if err := lrows.Scan(&l.tid, &l.seq, &l.text); err != nil {
				_ = lrows.Close()
				return err
			}
			if strings.Contains(l.text, r.before) || r.mode == "folded" {
				lines = append(lines, l)
			}
		}
		if err := lrows.Close(); err != nil {
			return err
		}
		// the edits are the person's who started the run, while they are a user (a removed
		// user's run goes on, its edits by no one)
		user := ""
		err = tx.QueryRowContext(ctx, `SELECT u.id::text FROM review_fix_runs r JOIN users u ON u.id = r.created_by
			WHERE r.id = $1`, r.id).Scan(&user)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		n := 0
		for _, l := range lines {
			for _, sp := range fixSpans(l.text, r.before, r.after, r.mode) {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				n++
				name := fmt.Sprintf("fix_page_%d", n)
				if _, err := tx.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
					return err
				}
				_, err := transcript.ApplyEdit(ctx, tx, transcript.Edit{TranscriptID: l.tid, SegmentSeq: l.seq,
					CharStart: sp.CharStart, CharLen: sp.CharLen, Before: sp.Matched, After: r.after,
					UserID: user, BatchID: r.batch, BatchSeq: seq + 1})
				if err != nil {
					if !errors.Is(err, transcript.ErrStale) && !errors.Is(err, transcript.ErrNotActive) &&
						!errors.Is(err, transcript.ErrNotFound) {
						return err
					}
					if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+name); err != nil {
						return err
					}
					stale++
				} else {
					seq++
					applied++
				}
				if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT "+name); err != nil {
					return err
				}
			}
		}
	}
	r.videosDone += len(videos)
	r.applied += applied
	r.stale += stale
	var cur any
	if len(videos) > 0 {
		cur = videos[len(videos)-1]
		r.cursor = sql.NullString{String: videos[len(videos)-1], Valid: true}
	} else if r.cursor.Valid {
		cur = r.cursor.String
	}
	finished := len(videos) < fixSizes.page
	if finished {
		r.state = RunDone
	}
	_, err = tx.ExecContext(ctx, `UPDATE review_fix_runs SET cursor = $2, videos_done = $3, applied = $4,
		skipped_stale = $5, state = $6, finished_at = CASE WHEN $7 THEN now() ELSE finished_at END WHERE id = $1`,
		r.id, cur, r.videosDone, r.applied, r.stale, r.state, finished)
	return err
}

// UndoPage is review.undo_page: the run's next 200 edits undone, newest first (UndoBatch's
// order: batch_seq, then id); an edit someone changed since is kept and counted in
// undo_skipped. The cursor is the last edit looked at, so a killed runner resumes after it.
func (s *Service) UndoPage(ctx context.Context, c *hostops.Caller, in *FixPageIn) (any, any, error) {
	r, err := lockPageRun(ctx, c, in.RunID)
	if err != nil {
		return nil, nil, err
	}
	tx := c.Tx
	switch r.state {
	case RunUndoQueued:
		r.state, r.cursor = RunUndoing, sql.NullString{}
		if _, err := tx.ExecContext(ctx, `UPDATE review_fix_runs SET state = $2, cursor = NULL WHERE id = $1`,
			r.id, r.state); err != nil {
			return nil, nil, err
		}
	case RunUndoing:
	default:
		return r.answer(true), nil, nil
	}
	q := `SELECT e.id::text FROM transcript_edits e WHERE e.batch_id = $1 AND e.undone_at IS NULL
		ORDER BY e.batch_seq DESC, e.id DESC LIMIT $2`
	args := []any{r.batch, fixSizes.undo}
	if r.cursor.Valid {
		q = `SELECT e.id::text FROM transcript_edits e, transcript_edits k WHERE k.id = $3::uuid
			AND e.batch_id = $1 AND e.undone_at IS NULL AND (e.batch_seq, e.id) < (k.batch_seq, k.id)
			ORDER BY e.batch_seq DESC, e.id DESC LIMIT $2`
		args = append(args, r.cursor.String)
	}
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, nil, err
	}
	var edits []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, nil, err
		}
		edits = append(edits, id)
	}
	if err := rows.Close(); err != nil {
		return nil, nil, err
	}
	for i, id := range edits {
		name := fmt.Sprintf("undo_page_%d", i)
		if _, err := tx.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
			return nil, nil, err
		}
		err := transcript.Undo(ctx, tx, id)
		switch {
		case err == nil:
			r.undone++
		case errors.Is(err, transcript.ErrChangedSince), errors.Is(err, transcript.ErrNotActive),
			errors.Is(err, transcript.ErrStale), errors.Is(err, transcript.ErrUndone), errors.Is(err, transcript.ErrNotFound):
			if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+name); err != nil {
				return nil, nil, err
			}
			r.undoSkipped++
		default:
			return nil, nil, err
		}
		if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT "+name); err != nil {
			return nil, nil, err
		}
	}
	var cur any
	if len(edits) > 0 {
		cur = edits[len(edits)-1]
	} else if r.cursor.Valid {
		cur = r.cursor.String
	}
	finished := len(edits) < fixSizes.undo
	if finished {
		r.state = RunUndone
	}
	if _, err := tx.ExecContext(ctx, `UPDATE review_fix_runs SET cursor = $2, undone = $3, undo_skipped = $4,
		state = $5, finished_at = CASE WHEN $6 THEN now() ELSE finished_at END WHERE id = $1`,
		r.id, cur, r.undone, r.undoSkipped, r.state, finished); err != nil {
		return nil, nil, err
	}
	return r.answer(finished), nil, nil
}

// FixFail is review.fix_fail: the stage gave up on a run (refused, or its job's last attempt
// failed); what it fixed stays, and Undo run undoes it.
func (s *Service) FixFail(ctx context.Context, c *hostops.Caller, in *FixFailIn) (any, any, error) {
	r, err := lockPageRun(ctx, c, in.RunID)
	if err != nil {
		return nil, nil, err
	}
	if r.state == RunQueued || r.state == RunRunning || r.state == RunUndoQueued || r.state == RunUndoing {
		r.state = RunFailed
		if _, err := c.Tx.ExecContext(ctx, `UPDATE review_fix_runs SET state = 'failed', error = $2,
			finished_at = now() WHERE id = $1`, r.id, nullable(clip(strings.TrimSpace(in.Error), 500))); err != nil {
			return nil, nil, err
		}
	}
	return r.answer(true), nil, nil
}
