package review

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/searchindex"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript"
	tt "github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript/transcripttest"
)

// Story 62.09: Fix everywhere's runs, the ops' own SQL on Postgres: a run lists its videos
// in batches and fixes them page by page, resumes where it stopped, keeps a person's edit
// when it is undone, and refuses what is not the caller's.

const fixWord, fixRight = "البخارى", "البخاري"

// small sizes, so a few hundred videos take many batches and pages
func smallSizes(t *testing.T, list, page, undo int) {
	old := fixSizes
	fixSizes.list, fixSizes.page, fixSizes.undo = list, page, undo
	t.Cleanup(func() { fixSizes = old })
}

type fixf struct {
	*pgf
	ctx context.Context
}

func newFix(t *testing.T) *fixf {
	return &fixf{pgf: newPG(t, tt.Sentence{Start: 1, Text: "قال " + fixWord + " في صحيحه"}), ctx: context.Background()}
}

// video adds a video of lib with an active transcript of these lines; doc adds its search
// document too.
func (f *fixf) video(t *testing.T, lib string, doc bool, lines ...string) (vid, tid string) {
	t.Helper()
	vid, tid = uuid.NewString(), uuid.NewString()
	path := "/media/" + vid + ".mp4"
	f.exec(t, `INSERT INTO videos (id, library_id, path, filename, size_bytes, mtime, content_hash, title)
		VALUES ($1, $2, $3, $3, 1, now(), md5($3) || md5($3), 'درس')`, vid, lib, path)
	var track int64
	if err := f.db.QueryRowContext(f.ctx, `INSERT INTO audio_tracks (video_id, track_index, is_default)
		VALUES ($1, 0, true) RETURNING id`, vid).Scan(&track); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO transcripts (id, video_id, audio_track_id, language, backend, model, is_active)
		VALUES ($1, $2, $3, 'ar', 'test', 'm', true)`, tid, vid, track)
	for seq, s := range lines {
		f.exec(t, `INSERT INTO transcript_segments (transcript_id, seq, start_sec, end_sec, text)
			VALUES ($1, $2, $3, $4, $5)`, tid, seq, float64(seq*5), float64(seq*5+4), s)
	}
	if doc {
		f.doc(t, vid, lib, tid, strings.Join(lines, "\n"))
	}
	return vid, tid
}

func (f *fixf) doc(t *testing.T, vid, lib, tid, body string) {
	t.Helper()
	f.exec(t, `INSERT INTO video_search_docs (video_id, library_id, language, title, body, transcript_id)
		VALUES ($1, $2, 'ar', 'درس', $3, $4)
		ON CONFLICT (video_id) DO UPDATE SET body = excluded.body, built_at = now()`, vid, lib, body, tid)
}

func (f *fixf) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.db.ExecContext(f.ctx, q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func (f *fixf) library(t *testing.T) string {
	t.Helper()
	id := uuid.NewString()
	f.exec(t, `INSERT INTO libraries (id, name, roots) VALUES ($1, $2, '{/media}')`, id, "lib-"+id[:8])
	return id
}

// call runs an op in its own transaction, as the door or trusted/hostop does: committed
// when it answers, rolled back when it fails.
func (f *fixf) call(t *testing.T, c hostops.Caller, run func(c *hostops.Caller) (any, any, error)) (map[string]any, error) {
	t.Helper()
	tx, err := f.db.BeginTx(f.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	c.DB, c.Tx = f.db, tx
	res, _, err := run(&c)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out, nil
}

func (f *fixf) admin() hostops.Caller {
	return hostops.Caller{UserID: f.w.AdminID, IsAdmin: true}
}

func runner(lib string) hostops.Caller {
	return hostops.Caller{Job: &hostops.Job{ID: 1, Stage: FixStage, SubjectKind: "library", SubjectID: lib}}
}

func (f *fixf) start(t *testing.T, in FixStartIn) map[string]any {
	t.Helper()
	out, err := f.call(t, f.admin(), func(c *hostops.Caller) (any, any, error) { return svc().FixStart(f.ctx, c, &in) })
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	return out
}

// preview is one library's count of review.fix_preview (as an admin).
func (f *fixf) preview(t *testing.T, lib string) FixCount {
	t.Helper()
	out, err := svc().FixPreview(f.ctx, &hostops.Caller{IsAdmin: true, DB: f.db},
		&FixPreviewIn{FixWords: FixWords{Before: fixWord, After: fixRight}, Libraries: []string{lib}})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	m := out.(map[string]any)
	per := m["per_library"].([]FixCount)
	ex := m["examples"].([]FixExample)
	if len(per) != 1 || per[0].LibraryID != lib || len(ex) == 0 || len(ex) > 3 || ex[0].Direction != "rtl" {
		t.Fatalf("preview %+v %+v", per, ex)
	}
	return per[0]
}

func runIDOf(t *testing.T, started map[string]any, i int) string {
	t.Helper()
	runs, _ := started["runs"].([]any)
	if len(runs) <= i {
		t.Fatalf("no run %d in %v", i, started)
	}
	return runs[i].(map[string]any)["id"].(string)
}

// drain calls a page op until the run is done, as the stage does; it answers the calls made.
func (f *fixf) drain(t *testing.T, lib, run string, undo bool) (int, map[string]any) {
	t.Helper()
	for n := 1; n < 10000; n++ {
		got, err := f.call(t, runner(lib), func(c *hostops.Caller) (any, any, error) {
			if undo {
				return svc().UndoPage(f.ctx, c, &FixPageIn{RunID: run})
			}
			return svc().FixPage(f.ctx, c, &FixPageIn{RunID: run})
		})
		if err != nil {
			t.Fatalf("page %d: %v", n, err)
		}
		if got["done"] == true {
			return n, got
		}
	}
	t.Fatal("the run never finished")
	return 0, nil
}

func (f *fixf) run(t *testing.T, id string) FixRun {
	t.Helper()
	out, err := svc().FixRunGet(f.ctx, &hostops.Caller{DB: f.db, IsAdmin: true}, &FixRunGetIn{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return out.(FixRun)
}

func (f *fixf) countText(t *testing.T, lib, text string) int {
	t.Helper()
	var n int
	if err := f.db.QueryRowContext(f.ctx, `SELECT count(*) FROM transcript_segments s
		JOIN transcripts tr ON tr.id = s.transcript_id JOIN videos v ON v.id = tr.video_id
		WHERE v.library_id = $1 AND tr.is_active AND strpos(s.text, $2) > 0`, lib, text).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func refusal(err error) *hostops.Refusal {
	var r *hostops.Refusal
	if errors.As(err, &r) {
		return r
	}
	return nil
}

// Without the keyword index (CI's Postgres has no pg_textsearch), a run lists every video
// with an active transcript, fixes every exact match page by page with no cap, resumes after
// a page that never committed, and Undo run puts every line back but the one a person
// changed since; the rule it made is disabled.
func TestAFixRunFixesEveryMatchAndUndoesAsOneBatch(t *testing.T) {
	f := newFix(t)
	smallSizes(t, 30, 7, 20)
	lib := f.w.LibraryID
	for i := range 120 {
		lines := []string{"كلام عادي في الدرس"}
		if i%3 == 0 {
			lines = append(lines, "روى "+fixWord+" حديثا", "وقال "+fixWord+" أيضا")
		}
		f.video(t, lib, false, lines...)
	}
	other := f.library(t)
	f.video(t, other, false, "روى "+fixWord+" في مكتبة أخرى")
	before := f.countText(t, lib, fixWord)
	if before == 0 {
		t.Fatal("no matches seeded")
	}
	// the preview, through the sentences' own index (no keyword index here): one count per
	// library named, examples with their direction
	if p := f.preview(t, lib); p.Matches != before || p.Videos != 41 {
		t.Fatalf("preview %+v, want %d matches in 41 videos", p, before)
	}

	started := f.start(t, FixStartIn{FixWords: FixWords{Before: fixWord, After: fixRight, MatchMode: "exact"},
		Libraries: []string{lib}, Future: &FixFuture{On: true}})
	if started["rule_action"] != "auto_apply" || started["rule_id"] == nil {
		t.Fatalf("an exact run's future rule fixes automatically: %v", started)
	}
	id := runIDOf(t, started, 0)
	var jobs int
	if err := f.db.QueryRowContext(f.ctx, `SELECT count(*) FROM processing_jobs WHERE stage = 'review_fix' AND subject_id::text = $1`, lib).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 {
		t.Fatalf("the stage is enqueued for the library in the start's transaction: %d jobs", jobs)
	}

	// a page that never commits (the runner killed mid-page) changes nothing
	tx, err := f.db.BeginTx(f.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := runner(lib)
	c.DB, c.Tx = f.db, tx
	for range 6 { // the listing, then pages
		if _, _, err := svc().FixPage(f.ctx, &c, &FixPageIn{RunID: id}); err != nil {
			t.Fatal(err)
		}
	}
	_ = tx.Rollback()
	if r := f.run(t, id); r.State != RunQueued || r.Applied != 0 || r.Listed {
		t.Fatalf("a rolled-back page left %+v", r)
	}

	calls, last := f.drain(t, lib, id, false)
	r := f.run(t, id)
	if r.State != RunDone || last["done"] != true {
		t.Fatalf("the run is %s", r.State)
	}
	if r.VideosTotal == nil || *r.VideosTotal != 121 || r.VideosDone != 121 {
		t.Fatalf("listed %v, done %d: want every video with an active transcript (121)", r.VideosTotal, r.VideosDone)
	}
	if calls < 121/7+121/30 {
		t.Fatalf("%d calls: the pages are of 7 videos", calls)
	}
	if got := f.countText(t, lib, " "+fixWord+" "); got != 0 {
		t.Fatalf("%d lines still have the word alone", got)
	}
	var edits, batches int
	if err := f.db.QueryRowContext(f.ctx, `SELECT count(*), count(DISTINCT batch_seq) FROM transcript_edits WHERE batch_id = $1`,
		r.BatchID).Scan(&edits, &batches); err != nil {
		t.Fatal(err)
	}
	if edits != r.Applied || edits == 0 || batches != edits {
		t.Fatalf("%d edits (%d seqs), applied %d", edits, batches, r.Applied)
	}
	if f.countText(t, other, fixWord) != 1 {
		t.Fatal("another library was touched")
	}
	// a second drain changes nothing (the run is done)
	if _, again := f.drain(t, lib, id, false); again["applied"].(float64) != float64(r.Applied) {
		t.Fatalf("a done run fixed more: %v", again)
	}

	// a person corrects one fixed line again; Undo run keeps it
	var editID, tid string
	var seq int
	if err := f.db.QueryRowContext(f.ctx, `SELECT id::text, transcript_id::text, segment_seq FROM transcript_edits
		WHERE batch_id = $1 ORDER BY batch_seq LIMIT 1`, r.BatchID).Scan(&editID, &tid, &seq); err != nil {
		t.Fatal(err)
	}
	var text string
	if err := f.db.QueryRowContext(f.ctx, `SELECT text FROM transcript_segments WHERE transcript_id = $1 AND seq = $2`, tid, seq).Scan(&text); err != nil {
		t.Fatal(err)
	}
	at := strings.Index(text, fixRight)
	htx, _ := f.db.BeginTx(f.ctx, nil)
	if _, err := transcript.ApplyEdit(f.ctx, htx, transcript.Edit{TranscriptID: tid, SegmentSeq: seq,
		CharStart: len([]rune(text[:at])), CharLen: len([]rune(fixRight)), Before: fixRight, After: "الإمام البخاري",
		UserID: f.w.OtherAdminID}); err != nil {
		t.Fatal(err)
	}
	if err := htx.Commit(); err != nil {
		t.Fatal(err)
	}

	out, err := f.call(t, f.admin(), func(c *hostops.Caller) (any, any, error) {
		return svc().FixUndo(f.ctx, c, &FixRunIn{RunID: id})
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := out["runs"].([]any)[0].(map[string]any)["state"]; s != RunUndoQueued {
		t.Fatalf("a done run's undo waits for the stage: %v", s)
	}
	var enabled bool
	if err := f.db.QueryRowContext(f.ctx, `SELECT enabled FROM correction_rules WHERE id = $1`, started["rule_id"]).Scan(&enabled); err != nil || enabled {
		t.Fatalf("the run's rule is disabled with its undo: %v %v", enabled, err)
	}
	f.drain(t, lib, id, true)
	r = f.run(t, id)
	if r.State != RunUndone || r.Undone != r.Applied-1 || r.UndoSkipped != 1 {
		t.Fatalf("undo: %+v", r)
	}
	if f.countText(t, lib, "الإمام البخاري") != 1 {
		t.Fatal("the person's later edit was undone")
	}
	if got := f.countText(t, lib, fixWord); got != before-1 {
		t.Fatalf("%d lines have the old word, want %d (all but the one a person changed since)", got, before-1)
	}
}

// A folded run's future rule only suggests (an automatic rule needs exact matching); fuzzy
// is no run's; a reviewer fixes the line's one library, and only a library they review.
func TestAFixRunsRulesAndRefusals(t *testing.T) {
	f := newFix(t)
	lib := f.w.LibraryID
	other := f.library(t)
	started := f.start(t, FixStartIn{FixWords: FixWords{Before: fixWord, After: fixRight, MatchMode: "folded"},
		Libraries: []string{lib}, Future: &FixFuture{On: true}})
	if started["rule_action"] != "suggest" {
		t.Fatalf("a folded run's rule: %v", started["rule_action"])
	}
	var action string
	if err := f.db.QueryRowContext(f.ctx, `SELECT action FROM correction_rules WHERE id = $1`, started["rule_id"]).Scan(&action); err != nil || action != "suggest" {
		t.Fatalf("rule %q %v", action, err)
	}

	reviewer := hostops.Caller{UserID: f.w.OtherAdminID, Libraries: []string{lib}}
	for name, in := range map[string]FixStartIn{
		"fuzzy":         {FixWords: FixWords{Before: fixWord, After: fixRight, MatchMode: "fuzzy"}, Libraries: []string{lib}},
		"two libraries": {FixWords: FixWords{Before: fixWord, After: fixRight}, Libraries: []string{lib, other}},
		"none":          {FixWords: FixWords{Before: fixWord, After: fixRight}},
		"same words":    {FixWords: FixWords{Before: fixWord, After: fixWord}, Libraries: []string{lib}},
	} {
		_, err := f.call(t, reviewer, func(c *hostops.Caller) (any, any, error) { return svc().FixStart(f.ctx, c, &in) })
		if r := refusal(err); r == nil || r.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %v", name, err)
		}
	}
	in := FixStartIn{FixWords: FixWords{Before: fixWord, After: fixRight}, Libraries: []string{other}}
	_, err := f.call(t, reviewer, func(c *hostops.Caller) (any, any, error) { return svc().FixStart(f.ctx, c, &in) })
	if r := refusal(err); r == nil || r.Status != http.StatusForbidden || r.Code != codeLibrary {
		t.Errorf("another library: %v", err)
	}
	global := FixStartIn{FixWords: FixWords{Before: fixWord, After: fixRight}, Libraries: []string{lib}, Future: &FixFuture{On: true, Scope: "global"}}
	_, err = f.call(t, reviewer, func(c *hostops.Caller) (any, any, error) { return svc().FixStart(f.ctx, c, &global) })
	if r := refusal(err); r == nil || r.Status != http.StatusForbidden {
		t.Errorf("a reviewer's global rule: %v", err)
	}
	libs, err := fixStartLibraries(f.ctx, f.db, &global)
	if err != nil || len(libs) != 2 || libs[1] != AdminOnly {
		t.Errorf("a global rule is an admin's (the door refuses a reviewer): %v", libs)
	}

	// the run's pages are its library's job's only
	id := runIDOf(t, started, 0)
	for name, c := range map[string]hostops.Caller{
		"another library's job": runner(other),
		"a video job":           {Job: &hostops.Job{SubjectKind: "video", SubjectID: f.w.VideoID}},
		"no job":                {},
	} {
		_, err := f.call(t, c, func(c *hostops.Caller) (any, any, error) { return svc().FixPage(f.ctx, c, &FixPageIn{RunID: id}) })
		if r := refusal(err); r == nil || r.Status != http.StatusForbidden {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err = f.call(t, runner(lib), func(c *hostops.Caller) (any, any, error) {
		return svc().FixPage(f.ctx, c, &FixPageIn{RunID: uuid.NewString()})
	})
	if r := refusal(err); r == nil || r.Status != http.StatusNotFound {
		t.Errorf("a gone run: %v", err)
	}

	// another library's reviewer neither reads nor undoes the run
	stranger := hostops.Caller{UserID: f.w.OtherAdminID, Libraries: []string{other}, DB: f.db}
	if _, err := svc().FixRunGet(f.ctx, &stranger, &FixRunGetIn{ID: id}); refusal(err) == nil {
		t.Error("a stranger read the run")
	}
	listed, err := svc().FixRuns(f.ctx, &stranger, &FixRunsIn{})
	if err != nil || len(listed.(map[string]any)["items"].([]FixRun)) != 0 {
		t.Errorf("a stranger's list: %v %v", listed, err)
	}
	if _, err := f.call(t, stranger, func(c *hostops.Caller) (any, any, error) { return svc().FixUndo(f.ctx, c, &FixRunIn{RunID: id}) }); refusal(err) == nil {
		t.Error("a stranger undid the run")
	}

	// cancel: a waiting run is cancelled, and its page then answers done
	if _, err := f.call(t, f.admin(), func(c *hostops.Caller) (any, any, error) { return svc().FixCancel(f.ctx, c, &FixRunIn{RunID: id}) }); err != nil {
		t.Fatal(err)
	}
	if _, got := f.drain(t, lib, id, false); got["state"] != RunCancelled {
		t.Fatalf("a cancelled run's page: %v", got)
	}
	// and fix_fail marks only a live run
	fail, err := f.call(t, runner(lib), func(c *hostops.Caller) (any, any, error) {
		return svc().FixFail(f.ctx, c, &FixFailIn{RunID: id, Error: "x"})
	})
	if err != nil || fail["state"] != RunCancelled {
		t.Fatalf("fix_fail on a cancelled run: %v %v", fail, err)
	}
}

// bm25 sets up pg_textsearch for the scratch database, or skips.
func (f *fixf) bm25(t *testing.T) {
	t.Helper()
	var has bool
	if err := f.db.QueryRowContext(f.ctx, `SELECT EXISTS (SELECT FROM pg_available_extensions WHERE name = 'pg_textsearch')
		AND current_setting('shared_preload_libraries') ~ '(^|[\s,])pg_textsearch([\s,]|$)'`).Scan(&has); err != nil {
		t.Fatal(err)
	}
	if !has {
		t.Skip("no pg_textsearch on this Postgres server")
	}
	for _, q := range []string{
		`CREATE SCHEMA IF NOT EXISTS textsearch`,
		`CREATE EXTENSION IF NOT EXISTS pg_textsearch SCHEMA textsearch`,
		`DO $$ BEGIN EXECUTE format('ALTER DATABASE %I SET search_path TO "$user", public, textsearch', current_database()); END $$`,
	} {
		f.exec(t, q)
	}
	f.db.SetMaxIdleConns(0)
	f.db.SetMaxIdleConns(2)
}

// The scale test of the listing (README §8.2): 1,000 videos, the keyword index's score as
// the listing's filter, batches of 40 and pages of 7. Between the first batches the search
// documents are rewritten (some removed, some added, matching ones made not to match and
// back): no video with a match is skipped, none is listed twice, and the listing and the
// pages use their indexes.
func TestTheListingSkipsNoVideoWhenDocumentsChangeMidway(t *testing.T) {
	f := newFix(t)
	f.bm25(t)
	smallSizes(t, 40, 7, 200)
	lib := f.w.LibraryID
	type vid struct {
		id, tid string
		match   bool
	}
	var all []vid
	for i := range 1000 {
		match := i%7 == 0
		line := fmt.Sprintf("كلام عادي رقم %d عن الفقه", i)
		if match {
			line = "قال " + fixWord + " في الحديث رقم " + fmt.Sprint(i)
		}
		// a tenth of the videos have no search document yet
		id, tid := f.video(t, lib, i%10 != 3, line)
		all = append(all, vid{id, tid, match})
	}
	f.doc(t, f.w.VideoID, lib, f.w.TranscriptID, "قال "+fixWord+" في صحيحه")
	if _, _, err := searchindex.BuildOnce(f.ctx, f.db); err != nil {
		t.Fatalf("BuildOnce: %v", err)
	}
	f.exec(t, `ANALYZE video_search_docs; ANALYZE transcripts; ANALYZE videos`)
	ready, err := searchindex.Ready(f.ctx, f.db)
	if err != nil || !ready {
		t.Fatalf("the keyword index: %v %v", ready, err)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].id < all[j].id })

	// the preview counts in the best-scoring videos only: more matching videos than that
	// is "at least"
	fixSizes.preview = 50
	p := f.preview(t, lib)
	if p.Complete || p.Videos < 50 || p.Matches < p.Videos {
		t.Fatalf("a capped preview: %+v", p)
	}
	fixSizes.preview = 5000
	if p = f.preview(t, lib); !p.Complete || p.Videos != 1000/7+2 {
		t.Fatalf("a whole preview: %+v", p)
	}

	started := f.start(t, FixStartIn{FixWords: FixWords{Before: fixWord, After: fixRight, MatchMode: "exact"}, Libraries: []string{lib}})
	id := runIDOf(t, started, 0)
	page := func() map[string]any {
		got, err := f.call(t, runner(lib), func(c *hostops.Caller) (any, any, error) { return svc().FixPage(f.ctx, c, &FixPageIn{RunID: id}) })
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	page() // the first batch
	r := f.run(t, id)
	if r.Listed {
		t.Fatal("about 240 listed videos took one batch of 40")
	}
	var cursor string
	if err := f.db.QueryRowContext(f.ctx, `SELECT cursor::text FROM review_fix_runs WHERE id = $1`, id).Scan(&cursor); err != nil {
		t.Fatal(err)
	}
	// rewrite the documents past the cursor: remove some (their videos now have none),
	// build missing ones, and rewrite matching ones without and then with the word
	n := 0
	for _, v := range all {
		if v.id <= cursor {
			continue
		}
		n++
		switch n % 4 {
		case 0:
			f.exec(t, `DELETE FROM video_search_docs WHERE video_id = $1`, v.id)
		case 1:
			f.doc(t, v.id, lib, v.tid, "نص مؤقت")
			if v.match {
				f.doc(t, v.id, lib, v.tid, "قال "+fixWord+" مرة أخرى")
			}
		case 2:
			if v.match {
				f.doc(t, v.id, lib, v.tid, "قال "+fixWord)
			}
		}
	}
	batches := 1
	for page()["listed"] != true {
		batches++
	}
	if batches < 3 {
		t.Fatalf("the listing took %d batches of 40", batches)
	}

	// every video with a match is listed, once (the primary key)
	var missing int
	if err := f.db.QueryRowContext(f.ctx, `SELECT count(*) FROM transcripts t JOIN transcript_segments s ON s.transcript_id = t.id
		JOIN videos v ON v.id = t.video_id
		WHERE v.library_id = $1 AND t.is_active AND strpos(s.text, $2) > 0
		AND NOT EXISTS (SELECT 1 FROM review_fix_run_videos x WHERE x.run_id = $3 AND x.video_id = t.video_id)`,
		lib, fixWord, id).Scan(&missing); err != nil {
		t.Fatal(err)
	}
	if missing != 0 {
		t.Fatalf("%d videos with a match were not listed", missing)
	}
	r = f.run(t, id)
	if r.VideosTotal == nil || *r.VideosTotal >= 1000 {
		t.Fatalf("the listing filters by the keyword index: %v videos of 1,001", r.VideosTotal)
	}

	// EXPLAIN: the listing reads the documents by their primary key from the cursor, and a
	// page reads review_fix_run_videos by its primary key
	run := &pageRun{id: id, library: lib, language: "ar", before: fixWord}
	q, args := listSQL(run, cursor, true)
	plan := explain(t, f, q, args...)
	if !strings.Contains(plan, "video_search_docs_pkey") && !strings.Contains(plan, "video_search_docs_library_idx") {
		t.Fatalf("the listing uses no index of the documents:\n%s", plan)
	}
	plan = explain(t, f, `SELECT video_id::text FROM review_fix_run_videos
		WHERE run_id = $1 AND video_id > $2::uuid ORDER BY video_id LIMIT $3`, id, cursor, 7)
	if !strings.Contains(plan, "review_fix_run_videos_pkey") {
		t.Fatalf("a page does not read the run's videos by the primary key:\n%s", plan)
	}

	f.drain(t, lib, id, false)
	if got := f.countText(t, lib, fixWord); got != 0 {
		t.Fatalf("%d lines still have the word", got)
	}
}

func explain(t *testing.T, f *fixf, q string, args ...any) string {
	t.Helper()
	tx, err := f.db.BeginTx(f.ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(f.ctx, `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	var plan string
	if err := tx.QueryRowContext(f.ctx, "EXPLAIN (FORMAT JSON) "+q, args...).Scan(&plan); err != nil {
		t.Fatalf("EXPLAIN: %v", err)
	}
	return plan
}
