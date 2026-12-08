package review

// The correction rules while review was off (Epic 62 story 62.10, README §12).
//
// The transcription plugin's commit applies the correction rules only while review is on at
// the home; off, it applies none and marks the new transcript rules_skipped (Postgres only: a
// SQLite home has no fix runs, so nothing to catch up with). Here:
//
//	review.rules_catchup_offer  the runs screen's offer: first the marks nothing will ever
//	                            catch up are cleared (clearUncoveredMarks), then the marked
//	                            active transcripts counted per library
//	review.rules_catchup        one group of catch-up runs: one per enabled automatic rule and
//	                            library in its scope with marked transcripts, each listing only
//	                            those (only_rules_skipped, rule_id, rule_scope, rule_scope_id);
//	                            when every run of the group is done, the stage's next page
//	                            calls clear the group's marks (clearGroupMarks)
//	review.rule_apply           the rules screen's "Apply to existing transcripts": a fix run
//	                            of the rule's words and mode in its library (a global rule's in
//	                            every library, an admin's)
//
// A rule covers a transcript as the commit would have applied it: enabled, auto_apply with
// exact matching (a folded automatic rule only suggests, pipeline transcript/rules.py), the
// transcript's language, and global, its video's library or one of its video's speakers. A
// channel rule covers nothing: the commit resolves no channel. suggest rules are not caught
// up: they only propose flags, and word_check still checks those transcripts.

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sort"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
)

// MarkBatch is how many rules_skipped marks one clearing batch clears, each batch its own
// transaction (no long lock on transcripts).
const MarkBatch = 5000

// coversSQL is true when an enabled automatic rule covers the marked transcript t of video v.
const coversSQL = `EXISTS (
	SELECT 1 FROM correction_rules r
	 WHERE r.enabled AND r.action = 'auto_apply' AND r.match_mode = 'exact'
	   AND r.language = t.language
	   AND (r.scope = 'global'
	        OR (r.scope = 'library' AND r.scope_id = v.library_id)
	        OR (r.scope = 'speaker' AND r.scope_id IN (
	              SELECT s.id FROM speakers s WHERE s.video_id = t.video_id))))`

// clearUncoveredSQL is one batch of the marks nothing will ever catch up: no rule covers the
// transcript, or a catch-up never visits it (no longer active, or its video deleted). No
// cursor: each batch takes the next marks still there, since a cleared row leaves the partial
// index transcripts_rules_skipped_idx (slot 0248), so none is skipped when a video holds
// several transcripts. The same statement as the pipeline's (transcript/rules.py), which runs
// it when review.words opens again (component_catchup).
const clearUncoveredSQL = `UPDATE transcripts SET metadata = metadata - 'rules_skipped'
 WHERE id IN (
   SELECT t.id FROM transcripts t JOIN videos v ON v.id = t.video_id
    WHERE t.metadata->>'rules_skipped' = 'true'
      AND (NOT t.is_active OR v.deleted_at IS NOT NULL OR NOT ` + coversSQL + `)
    LIMIT $1)`

// clearUncoveredMarks clears the marks no catch-up would ever clear (with no enabled automatic
// rule at all: every mark), a batch a statement, each statement its own transaction (no
// transaction around them: no long lock on transcripts). It answers how many, in how many
// batches.
func clearUncoveredMarks(ctx context.Context, db *sql.DB, batch int) (int64, int, error) {
	var cleared int64
	batches := 0
	for {
		res, err := db.ExecContext(ctx, clearUncoveredSQL, batch)
		if err != nil {
			return cleared, batches, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return cleared, batches, err
		}
		cleared += n
		batches++
		if n < int64(batch) {
			return cleared, batches, nil
		}
	}
}

// clearGroupMarks clears one batch of the marks of the transcripts a catch-up group listed,
// once every run of the group is done (a cancelled or failed run keeps them: the catch-up is
// offered again). No cursor, as clearUncoveredSQL. It answers whether there may be more.
func clearGroupMarks(ctx context.Context, tx *sql.Tx, group string, batch int) (bool, error) {
	var all bool
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(bool_and(state = 'done'), false) FROM review_fix_runs
		WHERE group_id = $1`, group).Scan(&all); err != nil {
		return false, err
	}
	if !all {
		return false, nil
	}
	res, err := tx.ExecContext(ctx, `UPDATE transcripts SET metadata = metadata - 'rules_skipped'
		WHERE id IN (SELECT t.id FROM review_fix_runs r
			JOIN review_fix_run_videos x ON x.run_id = r.id
			JOIN transcripts t ON t.video_id = x.video_id
			WHERE r.group_id = $1 AND r.only_rules_skipped AND t.metadata->>'rules_skipped' = 'true'
			LIMIT $2)`, group, batch)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n >= int64(batch), nil
}

// ---- the offer ----------------------------------------------------------------------------

// CatchupOfferIn is review.rules_catchup_offer's input (none).
type CatchupOfferIn struct{}

// CatchupLibrary is one library of the offer: its marked active transcripts.
type CatchupLibrary struct {
	LibraryID string `json:"library_id"`
	Library   string `json:"library"`
	Marked    int64  `json:"marked"`
}

// RulesCatchupOffer is review.rules_catchup_offer: the marks no catch-up would clear are
// cleared first (in batches), then the caller's libraries with marked active transcripts are
// listed with their count, except a library whose catch-up group is still running.
func (s *Service) RulesCatchupOffer(ctx context.Context, c *hostops.Caller, _ *CatchupOfferIn) (any, error) {
	if _, _, err := clearUncoveredMarks(ctx, c.DB, fixSizes.marks); err != nil {
		return nil, err
	}
	q := `WITH marked AS (
		SELECT v.library_id, count(*) AS n FROM transcripts t JOIN videos v ON v.id = t.video_id
		 WHERE t.metadata->>'rules_skipped' = 'true' AND t.is_active AND v.deleted_at IS NULL
		 GROUP BY v.library_id)
		SELECT m.library_id::text, COALESCE(l.name, ''), m.n FROM marked m LEFT JOIN libraries l ON l.id = m.library_id
		 WHERE NOT EXISTS (SELECT 1 FROM review_fix_runs r JOIN review_fix_runs g ON g.group_id = r.group_id
		       WHERE r.library_id = m.library_id AND r.only_rules_skipped AND g.state IN ('queued', 'running'))`
	args := []any{}
	if set, ok := scoped(c); ok {
		q += ` AND m.library_id::text = ANY($1)`
		args = append(args, set)
	}
	rows, err := c.DB.QueryContext(ctx, q+` ORDER BY 2, 1`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []CatchupLibrary{}
	for rows.Next() {
		var l CatchupLibrary
		if err := rows.Scan(&l.LibraryID, &l.Library, &l.Marked); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return map[string]any{"items": out}, rows.Err()
}

// ---- the catch-up -------------------------------------------------------------------------

// CatchupIn is review.rules_catchup's input: the library to catch up ("" every one the caller
// may change).
type CatchupIn struct {
	Library string `json:"library"`
}

// catchupRule is a rule a catch-up applies in a library.
type catchupRule struct {
	id, library, scope, scopeID, language, wrong, right, mode string
}

// RulesCatchup is review.rules_catchup: one group of catch-up runs, one per enabled automatic
// rule and library in the rule's scope that has a marked active transcript the rule covers
// (a library whose catch-up is still running is left out). Each run carries its rule and lists
// only the marked transcripts in the rule's scope.
func (s *Service) RulesCatchup(ctx context.Context, c *hostops.Caller, in *CatchupIn) (any, any, error) {
	var libs []string
	if in.Library != "" {
		u, err := uuid.Parse(in.Library)
		if err != nil {
			return nil, nil, invalid("library: not a library id")
		}
		if !mayTouch(c, u.String()) {
			return nil, nil, notYours("library " + u.String() + " is not one you review")
		}
		libs = []string{u.String()}
	} else if c.Libraries != nil {
		libs = append([]string{}, c.Libraries...)
	}
	q := `SELECT DISTINCT r.id::text, v.library_id::text, r.scope, COALESCE(r.scope_id::text, ''), r.language,
		r.wrong, r.right_text, r.match_mode
		FROM transcripts t JOIN videos v ON v.id = t.video_id
		JOIN correction_rules r ON r.enabled AND r.action = 'auto_apply' AND r.match_mode = 'exact'
		 AND r.language = t.language
		 AND (r.scope = 'global' OR (r.scope = 'library' AND r.scope_id = v.library_id)
		      OR (r.scope = 'speaker' AND r.scope_id IN (SELECT s.id FROM speakers s WHERE s.video_id = t.video_id)))
		WHERE t.metadata->>'rules_skipped' = 'true' AND t.is_active AND v.deleted_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM review_fix_runs x JOIN review_fix_runs g ON g.group_id = x.group_id
		      WHERE x.library_id = v.library_id AND x.only_rules_skipped AND g.state IN ('queued', 'running'))`
	args := []any{}
	if libs != nil {
		q += ` AND v.library_id::text = ANY($1)`
		args = append(args, libraryArray(libs))
	}
	rows, err := c.Tx.QueryContext(ctx, q+` ORDER BY 2, 1`, args...)
	if err != nil {
		return nil, nil, err
	}
	var plan []catchupRule
	for rows.Next() {
		var r catchupRule
		if err := rows.Scan(&r.id, &r.library, &r.scope, &r.scopeID, &r.language, &r.wrong, &r.right, &r.mode); err != nil {
			_ = rows.Close()
			return nil, nil, err
		}
		plan = append(plan, r)
	}
	if err := rows.Close(); err != nil {
		return nil, nil, err
	}
	group := uuid.NewString()
	creator := creatorOf(c)
	runs := []FixRunRef{}
	runIDs := []string{}
	rules := map[string]bool{}
	for _, r := range plan {
		if !mayTouch(c, r.library) {
			continue
		}
		w := FixWords{Before: r.wrong, After: r.right, MatchMode: r.mode, Language: r.language}
		if w.norm() != nil {
			continue // a rule no run could apply (its words the same, say): nothing to catch up
		}
		id, err := queueRun(ctx, c.Tx, runSpec{group: group, library: r.library, words: &w, rule: r.id,
			onlySkipped: true, scope: r.scope, scopeID: r.scopeID, creator: creator})
		if err != nil {
			return nil, nil, err
		}
		runs = append(runs, FixRunRef{ID: id, LibraryID: r.library, State: RunQueued})
		runIDs = append(runIDs, id)
		rules[r.id] = true
	}
	if len(runs) == 0 {
		return nil, nil, invalid("nothing to apply: no transcript made while review was off has an automatic rule to apply")
	}
	ruleIDs := make([]string, 0, len(rules))
	for id := range rules {
		ruleIDs = append(ruleIDs, id)
	}
	sort.Strings(ruleIDs)
	c.Note(append(runIDs, ruleIDs...), map[string]int{"runs": len(runs), "rules": len(ruleIDs)})
	c.NoteRun(group, "")
	return map[string]any{"group_id": group, "runs": runs, "rule_ids": ruleIDs}, map[string]any{"group_id": group}, nil
}

// libraryArray is a list of library ids as a Postgres text array.
func libraryArray(l []string) pq.StringArray {
	out := pq.StringArray{}
	for _, s := range l {
		if u, err := uuid.Parse(s); err == nil {
			out = append(out, u.String())
		}
	}
	return out
}

// ---- Apply to existing transcripts ------------------------------------------------------------

// RuleApplyIn is review.rule_apply's input: the rule.
type RuleApplyIn struct {
	ID string `json:"id"`
}

// RuleApply is review.rule_apply, the rules screen's "Apply to existing transcripts": a fix
// run of the rule's wrong and right text, its mode and its language, in its library; a global
// rule's in every library (one run each, one group), a speaker rule's in the speaker's video's
// library over that speaker's videos only. Global and speaker rules are an admin's (the door
// checks: ruleIDLibrary). The run did not make the rule, so undoing it leaves the rule on.
func (s *Service) RuleApply(ctx context.Context, c *hostops.Caller, in *RuleApplyIn) (any, any, error) {
	if _, err := uuid.Parse(in.ID); err != nil {
		return nil, nil, invalid("id: not a rule id")
	}
	var scope, scopeID, lang, wrong, right, mode string
	err := c.Tx.QueryRowContext(ctx, `SELECT scope, COALESCE(scope_id::text, ''), language, wrong, right_text, match_mode
		FROM correction_rules WHERE id = $1`, in.ID).Scan(&scope, &scopeID, &lang, &wrong, &right, &mode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, &hostops.Refusal{Status: http.StatusNotFound, Code: codeNotFound, Detail: "no such rule"}
	}
	if err != nil {
		return nil, nil, err
	}
	w := FixWords{Before: wrong, After: right, MatchMode: mode, Language: lang}
	if err := w.norm(); err != nil {
		return nil, nil, err
	}
	var libs []string
	runScope, runScopeID := "", ""
	switch scope {
	case "library":
		var exists bool
		if err := c.Tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM libraries WHERE id::text = $1)`, scopeID).Scan(&exists); err != nil {
			return nil, nil, err
		}
		if !exists {
			return nil, nil, &hostops.Refusal{Status: http.StatusNotFound, Code: codeNotFound, Detail: "the rule's library is gone"}
		}
		libs = []string{scopeID}
	case "global":
		if !c.IsAdmin {
			return nil, nil, notYours("a rule for every library is an admin's")
		}
		if libs, err = allLibraries(ctx, c.Tx); err != nil {
			return nil, nil, err
		}
	case "speaker":
		var lib sql.NullString
		if err := c.Tx.QueryRowContext(ctx, `SELECT v.library_id::text FROM speakers s JOIN videos v ON v.id = s.video_id
			WHERE s.id = $1`, scopeID).Scan(&lib); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, err
		}
		if !lib.Valid {
			return nil, nil, invalid("scope: the rule's speaker is gone")
		}
		libs, runScope, runScopeID = []string{lib.String}, scope, scopeID
	default:
		return nil, nil, invalid("scope: a " + scope + " rule names no videos to apply it to")
	}
	if len(libs) == 0 {
		return nil, nil, invalid("libraries: none to fix")
	}
	group := uuid.NewString()
	creator := creatorOf(c)
	runs := []FixRunRef{}
	runIDs := []string{}
	for _, l := range libs {
		if !mayTouch(c, l) {
			return nil, nil, notYours("library " + l + " is not one you review")
		}
		id, err := queueRun(ctx, c.Tx, runSpec{group: group, library: l, words: &w, scope: runScope,
			scopeID: runScopeID, creator: creator})
		if err != nil {
			return nil, nil, err
		}
		runs = append(runs, FixRunRef{ID: id, LibraryID: l, State: RunQueued})
		runIDs = append(runIDs, id)
	}
	c.Note(append(runIDs, in.ID), map[string]int{"runs": len(runs)})
	c.NoteRun(group, "")
	return map[string]any{"group_id": group, "runs": runs}, map[string]any{"group_id": group}, nil
}
