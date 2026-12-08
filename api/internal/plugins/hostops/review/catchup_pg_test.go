package review

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
)

// Story 62.10: the transcripts made while review was off are marked rules_skipped; the runs
// screen offers to catch them up with the automatic rules in their scope, and the marks
// nothing will catch up are cleared in batches.

const (
	spkWord, spkRight = "تيميه", "تيمية"
	noRuleWord        = "كلمه"
)

// rule adds an enabled correction rule and answers its id.
func (f *fixf) rule(t *testing.T, scope, scopeID, wrong, right, mode, action string) string {
	t.Helper()
	id := uuid.NewString()
	var sid any
	if scopeID != "" {
		sid = scopeID
	}
	f.exec(t, `INSERT INTO correction_rules (id, scope, scope_id, language, wrong, wrong_key, right_text, match_mode,
		action, enabled) VALUES ($1, $2, $3, 'ar', $4, $5, $6, $7, $8, true)`,
		id, scope, sid, wrong, FoldKey(wrong), right, mode, action)
	return id
}

// mark marks a transcript as the commit does while review is off.
func (f *fixf) mark(t *testing.T, tid string) {
	t.Helper()
	f.exec(t, `UPDATE transcripts SET metadata = metadata || '{"rules_skipped": true}'::jsonb WHERE id = $1`, tid)
}

func (f *fixf) marked(t *testing.T, where string, args ...any) int {
	t.Helper()
	var n int
	if err := f.db.QueryRowContext(f.ctx, `SELECT count(*) FROM transcripts t JOIN videos v ON v.id = t.video_id
		WHERE t.metadata->>'rules_skipped' = 'true' AND `+where, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *fixf) speaker(t *testing.T, vid string) string {
	t.Helper()
	id := uuid.NewString()
	f.exec(t, `INSERT INTO speakers (id, video_id, name) VALUES ($1, $2, $3)`, id, vid, "speaker-"+id[:8])
	return id
}

func (f *fixf) offer(t *testing.T, c hostops.Caller) map[string]int64 {
	t.Helper()
	c.DB = f.db
	out, err := svc().RulesCatchupOffer(f.ctx, &c, &CatchupOfferIn{})
	if err != nil {
		t.Fatalf("offer: %v", err)
	}
	got := map[string]int64{}
	for _, l := range out.(map[string]any)["items"].([]CatchupLibrary) {
		got[l.LibraryID] = l.Marked
	}
	return got
}

// The acceptance walk: 30 transcripts made while review was off, in two libraries, beside
// unmarked transcripts with the same words. The offer first clears the marks no automatic
// rule covers (a library with only a suggest rule, a folded automatic rule, a channel rule),
// then counts the rest per library; the catch-up starts one run per rule and library, each
// listing only the marked transcripts in its rule's scope (the library, the speaker); the
// marks stay until the last run of the group is done, then go, and no other transcript was
// visited. Undoing a catch-up run leaves its rule on.
func TestTheCatchUpFixesOnlyTheMarkedTranscriptsInEachRulesScope(t *testing.T) {
	f := newFix(t)
	smallSizes(t, 7, 4, 50)
	libA, libB, libC := f.w.LibraryID, f.library(t), f.library(t)
	libRule := f.rule(t, "library", libA, fixWord, fixRight, "exact", "auto_apply")
	f.rule(t, "library", libC, noRuleWord, "كلمة", "folded", "suggest")
	f.rule(t, "channel", uuid.NewString(), noRuleWord, "كلمة", "exact", "auto_apply")
	var markedA, plainA []string
	for i := range 20 {
		_, tid := f.video(t, libA, false, "روى "+fixWord+" حديثا")
		if i < 15 {
			f.mark(t, tid)
			markedA = append(markedA, tid)
		} else {
			plainA = append(plainA, tid)
		}
	}
	// B: a speaker rule; marked videos of that speaker and of another, and unmarked ones
	var spk string
	var markedSpk, otherSpk []string
	for i := range 12 {
		vid, tid := f.video(t, libB, false, "قال ابن "+spkWord+" في كتابه")
		if i == 0 {
			spk = f.speaker(t, vid)
		} else if i < 10 {
			f.exec(t, `INSERT INTO speakers (id, video_id, name) VALUES ($1, $2, 'same')`, uuid.NewString(), vid)
		}
		if i < 10 {
			f.mark(t, tid)
		}
		if i == 0 {
			markedSpk = append(markedSpk, tid)
		} else if i < 10 {
			otherSpk = append(otherSpk, tid)
		}
	}
	spkRule := f.rule(t, "speaker", spk, spkWord, spkRight, "exact", "auto_apply")
	// C: marked, but only a suggest rule and a channel rule: nothing to catch up
	for range 5 {
		_, tid := f.video(t, libC, false, "هذه "+noRuleWord+" عادية")
		f.mark(t, tid)
	}
	// an inactive marked transcript of a covered video: never visited, so cleared
	f.exec(t, `UPDATE transcripts SET is_active = false WHERE id = $1`, plainA[0])
	f.mark(t, plainA[0])

	got := f.offer(t, f.admin())
	if len(got) != 2 || got[libA] != 15 || got[libB] != 1 {
		t.Fatalf("offer %v: want A 15, B 1 (the speaker's), C none", got)
	}
	if n := f.marked(t, "v.library_id = $1", libC); n != 0 {
		t.Fatalf("C's marks no rule covers stay: %d", n)
	}
	if n := f.marked(t, "v.library_id = $1", libB); n != 1 {
		t.Fatalf("B's marks of the speaker's video only stay: %d", n)
	}
	if n := f.marked(t, "t.id = $1", plainA[0]); n != 0 {
		t.Fatal("an inactive transcript's mark stays")
	}
	// a reviewer of B is offered B alone
	if mine := f.offer(t, hostops.Caller{UserID: f.w.OtherAdminID, Libraries: []string{libB}}); len(mine) != 1 || mine[libB] != 1 {
		t.Fatalf("a reviewer's offer: %v", mine)
	}

	started, err := f.call(t, f.admin(), func(c *hostops.Caller) (any, any, error) {
		return svc().RulesCatchup(f.ctx, c, &CatchupIn{})
	})
	if err != nil {
		t.Fatal(err)
	}
	runs := started["runs"].([]any)
	if len(runs) != 2 {
		t.Fatalf("one run per rule and library: %v", started)
	}
	byLib := map[string]string{}
	for _, r := range runs {
		m := r.(map[string]any)
		byLib[m["library_id"].(string)] = m["id"].(string)
	}
	var only bool
	var ruleID, scope string
	if err := f.db.QueryRowContext(f.ctx, `SELECT only_rules_skipped, rule_id::text, rule_scope FROM review_fix_runs WHERE id = $1`,
		byLib[libB]).Scan(&only, &ruleID, &scope); err != nil || !only || ruleID != spkRule || scope != "speaker" {
		t.Fatalf("B's run carries its rule: %v %s %s %v", only, ruleID, scope, err)
	}
	// while a group runs, its libraries are not offered again
	if again := f.offer(t, f.admin()); len(again) != 0 {
		t.Fatalf("offered while the catch-up runs: %v", again)
	}

	// A's run: the 15 marked transcripts, not the 5 plain ones; the marks stay while B's runs
	f.drain(t, libA, byLib[libA], false)
	if r := f.run(t, byLib[libA]); r.State != RunDone || r.VideosTotal == nil || *r.VideosTotal != 15 || r.Applied != 15 {
		t.Fatalf("A's run: %+v", r)
	}
	if n := f.marked(t, "v.library_id = $1", libA); n != 15 {
		t.Fatalf("A's marks went before the group was done: %d left", n)
	}
	f.drain(t, libB, byLib[libB], false)
	if r := f.run(t, byLib[libB]); r.State != RunDone || r.VideosTotal == nil || *r.VideosTotal != 1 || r.Applied != 1 {
		t.Fatalf("B's run lists the speaker's marked video only: %+v", r)
	}
	if n := f.marked(t, "true"); n != 0 {
		t.Fatalf("%d marks left after the whole group", n)
	}
	for _, tid := range markedA {
		if n := f.countIn(t, tid, fixRight); n != 1 {
			t.Fatalf("a marked transcript was not fixed: %s", tid)
		}
	}
	for _, tid := range plainA[1:] {
		if n := f.countIn(t, tid, fixWord); n != 1 {
			t.Fatalf("an unmarked transcript was visited: %s", tid)
		}
	}
	for _, tid := range otherSpk {
		if n := f.countIn(t, tid, spkWord); n != 1 {
			t.Fatalf("another speaker's transcript was fixed: %s", tid)
		}
	}
	if f.countIn(t, markedSpk[0], spkRight) != 1 {
		t.Fatal("the speaker's transcript was not fixed")
	}
	if got := f.offer(t, f.admin()); len(got) != 0 {
		t.Fatalf("offered again: %v", got)
	}

	// undoing a catch-up run leaves the person's rule on
	if _, err := f.call(t, f.admin(), func(c *hostops.Caller) (any, any, error) {
		return svc().FixUndo(f.ctx, c, &FixRunIn{RunID: byLib[libA]})
	}); err != nil {
		t.Fatal(err)
	}
	var enabled bool
	if err := f.db.QueryRowContext(f.ctx, `SELECT enabled FROM correction_rules WHERE id = $1`, libRule).Scan(&enabled); err != nil || !enabled {
		t.Fatalf("a catch-up run's undo disabled its rule: %v %v", enabled, err)
	}
	// nothing marked: nothing to start
	_, err = f.call(t, f.admin(), func(c *hostops.Caller) (any, any, error) {
		return svc().RulesCatchup(f.ctx, c, &CatchupIn{})
	})
	if r := refusal(err); r == nil || r.Status != http.StatusUnprocessableEntity {
		t.Fatalf("a catch-up with nothing marked: %v", err)
	}
}

// A group whose run was cancelled keeps its marks: the catch-up is offered again.
func TestACancelledCatchUpKeepsItsMarks(t *testing.T) {
	f := newFix(t)
	lib := f.w.LibraryID
	f.rule(t, "global", "", fixWord, fixRight, "exact", "auto_apply")
	for range 3 {
		_, tid := f.video(t, lib, false, "روى "+fixWord)
		f.mark(t, tid)
	}
	reviewer := hostops.Caller{UserID: f.w.OtherAdminID, Libraries: []string{lib}}
	started, err := f.call(t, reviewer, func(c *hostops.Caller) (any, any, error) {
		return svc().RulesCatchup(f.ctx, c, &CatchupIn{Library: lib})
	})
	if err != nil {
		t.Fatal(err)
	}
	id := runIDOf(t, started, 0)
	if _, err := f.call(t, f.admin(), func(c *hostops.Caller) (any, any, error) {
		return svc().FixCancel(f.ctx, c, &FixRunIn{RunID: id})
	}); err != nil {
		t.Fatal(err)
	}
	f.drain(t, lib, id, false)
	if n := f.marked(t, "true"); n != 3 {
		t.Fatalf("a cancelled group cleared marks: %d left", n)
	}
	if got := f.offer(t, reviewer); got[lib] != 3 {
		t.Fatalf("offered again: %v", got)
	}
	other := f.library(t)
	_, err = f.call(t, reviewer, func(c *hostops.Caller) (any, any, error) {
		return svc().RulesCatchup(f.ctx, c, &CatchupIn{Library: other})
	})
	if r := refusal(err); r == nil || r.Status != http.StatusForbidden {
		t.Fatalf("another library's catch-up: %v", err)
	}
}

// With no enabled automatic rule, every mark goes, in batches of 5,000 and no cursor: 12,000
// marks (and a video with several marked transcripts) take three batches.
func TestEveryMarkGoesInBatchesWhenNoRuleApplies(t *testing.T) {
	f := newFix(t)
	lib := f.w.LibraryID
	f.rule(t, "global", "", fixWord, fixRight, "folded", "suggest")
	f.exec(t, `WITH v AS (
		INSERT INTO videos (id, library_id, path, filename, size_bytes, mtime, content_hash, title)
		SELECT gen_random_uuid(), $1, '/media/m' || g, '/media/m' || g, 1, now(), md5(g::text) || md5(g::text), 'درس'
		  FROM generate_series(1, 11998) g RETURNING id),
		a AS (INSERT INTO audio_tracks (video_id, track_index, is_default) SELECT id, 0, true FROM v RETURNING id, video_id)
		INSERT INTO transcripts (id, video_id, audio_track_id, language, backend, model, is_active, metadata)
		SELECT gen_random_uuid(), video_id, id, 'ar', 'test', 'm', true, '{"rules_skipped": true}' FROM a`, lib)
	// one video holds three marked transcripts (two superseded)
	vid, tid := f.video(t, lib, false, "نص")
	f.mark(t, tid)
	var track int64
	if err := f.db.QueryRowContext(f.ctx, `SELECT audio_track_id FROM transcripts WHERE id = $1`, tid).Scan(&track); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		f.exec(t, `INSERT INTO transcripts (id, video_id, audio_track_id, language, backend, model, is_active, metadata)
			VALUES ($1, $2, $3, 'ar', 'test', 'm', false, '{"rules_skipped": true}')`, uuid.NewString(), vid, track)
	}
	if n := f.marked(t, "true"); n != 12001 {
		t.Fatalf("fixture: %d marks", n)
	}
	cleared, batches, err := clearUncoveredMarks(f.ctx, f.db, MarkBatch)
	if err != nil {
		t.Fatal(err)
	}
	if cleared != 12001 || batches != 3 {
		t.Fatalf("cleared %d in %d batches, want 12,001 in 3", cleared, batches)
	}
	if n := f.marked(t, "true"); n != 0 {
		t.Fatalf("%d marks left", n)
	}
	if got := f.offer(t, f.admin()); len(got) != 0 {
		t.Fatalf("nothing to offer: %v", got)
	}
}

// Apply to existing transcripts: a library rule's run in its library, a global rule's in
// every library (an admin's), a speaker rule's over that speaker's videos only; a channel rule
// has no videos. The run did not make the rule: its undo leaves the rule on.
func TestApplyToExistingTranscripts(t *testing.T) {
	f := newFix(t)
	lib := f.w.LibraryID
	f.library(t) // a second library: a global rule runs in both
	vid, _ := f.video(t, lib, false, "قال ابن "+spkWord)
	_, otherTid := f.video(t, lib, false, "قال ابن "+spkWord)
	spk := f.speaker(t, vid)
	libRule := f.rule(t, "library", lib, fixWord, fixRight, "folded", "suggest")
	global := f.rule(t, "global", "", fixWord, fixRight, "exact", "auto_apply")
	spkRule := f.rule(t, "speaker", spk, spkWord, spkRight, "exact", "auto_apply")
	chanRule := f.rule(t, "channel", uuid.NewString(), fixWord, fixRight, "exact", "auto_apply")

	apply := func(c hostops.Caller, id string) (map[string]any, error) {
		return f.call(t, c, func(c *hostops.Caller) (any, any, error) {
			return svc().RuleApply(f.ctx, c, &RuleApplyIn{ID: id})
		})
	}
	reviewer := hostops.Caller{UserID: f.w.OtherAdminID, Libraries: []string{lib}}
	out, err := apply(reviewer, libRule)
	if err != nil {
		t.Fatal(err)
	}
	id := runIDOf(t, out, 0)
	var mode, rule string
	if err := f.db.QueryRowContext(f.ctx, `SELECT match_mode, COALESCE(rule_id::text, '') FROM review_fix_runs WHERE id = $1`,
		id).Scan(&mode, &rule); err != nil || mode != "folded" || rule != "" {
		t.Fatalf("the run is the rule's words and mode, and made no rule: %s %q %v", mode, rule, err)
	}
	f.drain(t, lib, id, false)
	if f.countText(t, lib, fixWord) != 0 {
		t.Fatal("the library rule's run left matches")
	}

	if _, err := apply(reviewer, global); refusal(err) == nil || refusal(err).Status != http.StatusForbidden {
		t.Fatalf("a reviewer's global rule: %v", err)
	}
	if libs, err := ruleIDLibrary(f.ctx, f.db, global); err != nil || len(libs) != 1 || libs[0] != AdminOnly {
		t.Fatalf("the door refuses a reviewer a global rule: %v %v", libs, err)
	}
	out, err = apply(f.admin(), global)
	if err != nil {
		t.Fatal(err)
	}
	if runs := out["runs"].([]any); len(runs) != 2 {
		t.Fatalf("a global rule runs in every library: %v", out)
	}

	out, err = apply(f.admin(), spkRule)
	if err != nil {
		t.Fatal(err)
	}
	id = runIDOf(t, out, 0)
	f.drain(t, lib, id, false)
	if r := f.run(t, id); r.VideosTotal == nil || *r.VideosTotal != 1 || r.Applied != 1 {
		t.Fatalf("the speaker rule's run: %+v", r)
	}
	if f.countIn(t, otherTid, spkWord) != 1 {
		t.Fatal("another speaker's video was fixed")
	}
	if _, err := apply(f.admin(), chanRule); refusal(err) == nil || refusal(err).Status != http.StatusUnprocessableEntity {
		t.Fatalf("a channel rule: %v", err)
	}
	if _, err := apply(f.admin(), uuid.NewString()); refusal(err) == nil || refusal(err).Status != http.StatusNotFound {
		t.Fatalf("no such rule: %v", err)
	}
}

func (f *fixf) countIn(t *testing.T, tid, text string) int {
	t.Helper()
	var n int
	if err := f.db.QueryRowContext(f.ctx, `SELECT count(*) FROM transcript_segments WHERE transcript_id = $1
		AND strpos(text, $2) > 0`, tid, text).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
