package plugins

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	svc "github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/queues"
	pl "github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/inventory"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

type pubFixture struct {
	t     *testing.T
	r     chi.Router
	s     *svc.Service
	admin *principal.Principal
}

func newPub(t *testing.T) *pubFixture {
	t.Helper()
	db, _ := clustertest.ScratchDB(t)
	adminID := "00000000-0000-0000-0000-0000000000a1"
	if _, err := db.Exec(`INSERT INTO users (id, username, pw_hash, is_admin) VALUES ($1, 'owner', 'x', true)`, adminID); err != nil {
		t.Fatal(err)
	}
	s := svc.NewService(db)
	l := &pl.Lifecycle{DB: db, Components: s, Version: "0.3.90", Problems: func(ctx context.Context, stages []string) (map[string]int, error) {
		return queues.OpenCounts(ctx, db, stages)
	}}
	s.Plugins = l
	r := chi.NewRouter()
	(&Admin{L: l}).Mount(r)
	return &pubFixture{t: t, r: r, s: s, admin: &principal.Principal{UserID: adminID, IsAdmin: true, AccessAllLibraries: true}}
}

func (f *pubFixture) call(p *principal.Principal, method, path string) (int, map[string]any) {
	f.t.Helper()
	return f.send(p, method, path, "{}")
}

func (f *pubFixture) send(p *principal.Principal, method, path, body string) (int, map[string]any) {
	f.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if p != nil {
		req = req.WithContext(principal.WithPrincipal(req.Context(), p))
	}
	rec := httptest.NewRecorder()
	f.r.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func byID(list any, id string) map[string]any {
	l, _ := list.([]any)
	for _, x := range l {
		if m, _ := x.(map[string]any); m["id"] == id {
			return m
		}
	}
	return nil
}

// Story 54.44 T01: GET /api/plugins lists the plugins Maktaba publishes in the same list
// and shape as any plugin, each with its publisher, where it came from and its own state;
// what must always run is core, not a plugin: it is not in the list and has no page.
func TestListHasMaktabaPluginsAndNoCore(t *testing.T) {
	f := newPub(t)
	// the default answer is what every earlier client reads: the installed plugins only
	// (the parental rule pickers of the web and of shipped apps list them as rule subjects)
	code, got := f.call(f.admin, http.MethodGet, "/api/plugins")
	if code != http.StatusOK {
		t.Fatalf("list: %d %v", code, got)
	}
	if l, _ := got["plugins"].([]any); len(l) != 0 {
		t.Fatalf("the default list has plugins no one installed: %v", got["plugins"])
	}
	if code, got = f.call(f.admin, http.MethodGet, "/api/plugins?release=true"); code != http.StatusOK {
		t.Fatalf("list with the release's plugins: %d %v", code, got)
	}
	if _, old := got["built_in"]; old {
		t.Fatal("the list still has a built_in class")
	}
	sub := byID(got["plugins"], "tv.maktaba.subtitles")
	if sub == nil {
		t.Fatalf("tv.maktaba.subtitles is not listed: %v", got["plugins"])
	}
	pub, _ := sub["publisher"].(map[string]any)
	names, _ := sub["names"].(map[string]any)
	name, _ := names["name"].(map[string]any)
	if pub["id"] != "maktaba" || pub["verified"] != true || sub["source"] != "release" || sub["component"] != "subtitles" ||
		sub["version"] != "0.3.90" || sub["want"] != "enabled" || name["en"] == "" || name["ar"] == "" {
		t.Fatalf("subtitles: %v", sub)
	}
	if byID(got["plugins"], "tv.maktaba.core-media") != nil {
		t.Fatal("core is listed as a plugin")
	}
	core, _ := got["core"].([]any)
	if len(core) != 1 || core[0].(map[string]any)["component"] != "core.pipeline" {
		t.Fatalf("core: %v", got["core"])
	}
	if code, _ := f.call(f.admin, http.MethodGet, "/api/plugins/tv.maktaba.core-media"); code != http.StatusNotFound {
		t.Fatalf("core has a plugin page: %d", code)
	}
	if code, _ := f.call(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.core-media/disable"); code != http.StatusNotFound {
		t.Fatalf("core has a plugin switch: %d", code)
	}
	// a viewer and no one are refused before anything is read
	if code, _ := f.call(&principal.Principal{UserID: "00000000-0000-0000-0000-0000000000c1"}, http.MethodGet, "/api/plugins/tv.maktaba.subtitles"); code != http.StatusForbidden {
		t.Fatalf("a viewer reads a plugin's page: %d", code)
	}
	if code, _ := f.call(nil, http.MethodPost, "/api/plugins/tv.maktaba.subtitles/disable"); code != http.StatusUnauthorized {
		t.Fatalf("no one switches a plugin: %d", code)
	}
}

// Story 54.44 T02: a Maktaba plugin's switch on the plugin routes writes its component's
// desired row (one source of truth: the Components page shows the same), and only an
// admin's; a switch something on still needs is refused with what needs it.
func TestAMaktabaPluginIsSwitchedOnItsOwnRoutes(t *testing.T) {
	f := newPub(t)
	ctx := context.Background()
	viewer := &principal.Principal{UserID: "00000000-0000-0000-0000-0000000000c1"}
	if code, _ := f.call(viewer, http.MethodPost, "/api/plugins/tv.maktaba.subtitles/disable"); code != http.StatusForbidden {
		t.Fatalf("a viewer switches a plugin: %d", code)
	}
	if d, _ := f.s.Show(ctx, "subtitles"); d.Want != "enabled" {
		t.Fatalf("the viewer's refused switch changed the row: %q", d.Want)
	}
	code, got := f.call(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.subtitles/disable")
	if code != http.StatusOK || got["want"] != "installed" || got["id"] != "tv.maktaba.subtitles" {
		t.Fatalf("disable: %d %v", code, got)
	}
	d, err := f.s.Show(ctx, "subtitles")
	if err != nil || d.Want != "installed" || d.Plugin != "tv.maktaba.subtitles" {
		t.Fatalf("the component's row after the plugin's switch: %+v %v", d.Want, err)
	}
	if code, got = f.call(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.subtitles/enable"); code != http.StatusOK || got["want"] != "enabled" {
		t.Fatalf("enable: %d %v", code, got)
	}
	// stop and start are the Epic 51 hold; a stopped plugin's switch is locked, with why
	if code, got = f.call(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.subtitles/stop"); code != http.StatusOK ||
		got["held_by"] != "owner" || got["switch_locked"] != "held" {
		t.Fatalf("stop: %d %v", code, got)
	}
	if code, got = f.call(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.subtitles/start"); code != http.StatusOK || got["switch_locked"] != nil {
		t.Fatalf("start: %d %v", code, got)
	}
	// the switch through the plugin's route is audited as the component's change is
	var audits int
	if err := f.s.Store.DB.QueryRow(`SELECT count(*) FROM audit_log WHERE target_id = 'subtitles' AND action LIKE 'component.%'`).Scan(&audits); err != nil || audits < 4 {
		t.Fatalf("audit rows of the plugin's switches: %d %v", audits, err)
	}
	// a lock stops turning on only: a stopped plugin that is on can still be turned off
	if code, got = f.call(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.subtitles/stop"); code != http.StatusOK || got["switch_locked"] != "held" {
		t.Fatalf("stop: %d %v", code, got)
	}
	if code, got = f.call(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.subtitles/disable"); code != http.StatusOK || got["want"] != "installed" {
		t.Fatalf("turning off a stopped plugin: %d %v", code, got)
	}
	f.call(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.subtitles/start")
	f.call(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.subtitles/enable")
	// turning off a plugin others need is allowed (Epic 51: they wait); the dialog named them
	if code, got = f.call(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.transcription/disable"); code != http.StatusOK || got["want"] != "installed" {
		t.Fatalf("disable transcription: %d %v", code, got)
	}
	// a core component is not a plugin on the Components list either
	if d, _ := f.s.Show(ctx, "core.pipeline"); d.Plugin != "" {
		t.Fatalf("core.pipeline names a plugin: %q", d.Plugin)
	}
}

// Story 54.44 T03: what turning a plugin off does is named before it is done: the
// components that need it (with the plugin each belongs to), and its component's own
// loops and processes that stop with it.
func TestSwitchEffectNamesWhatElseTurnsOff(t *testing.T) {
	f := newPub(t)
	code, got := f.call(f.admin, http.MethodGet, "/api/plugins/tv.maktaba.transcription/downstream")
	if code != http.StatusOK {
		t.Fatalf("effect: %d %v", code, got)
	}
	sub := byComponent(got["also"], "subtitles")
	if sub == nil || sub["plugin"] != "tv.maktaba.subtitles" || sub["title_key"] == "" || sub["to"] != "waiting" {
		t.Fatalf("transcription's switch does not name subtitles: %v", got)
	}
	// a part of Maktaba that runs with less is named as a component, not as a plugin
	if pd := byComponent(got["also"], "parental.detect"); pd == nil || pd["plugin"] != nil || pd["to"] != "degraded" {
		t.Fatalf("transcription's switch does not name parental.detect: %v", got)
	}
	procs, _ := got["processes"].([]any)
	if len(procs) == 0 {
		t.Fatalf("transcription's processes are not named: %v", got)
	}
	_, got = f.call(f.admin, http.MethodGet, "/api/plugins/tv.maktaba.livetv/downstream")
	loops, _ := got["loops"].([]any)
	feats, _ := got["features"].([]any)
	if len(loops) == 0 || len(feats) != 1 || feats[0] != "live_tv" || byComponent(got["also"], "livetv.slots") == nil {
		t.Fatalf("livetv's switch: %v", got)
	}
	// a leaf plugin touches nothing else
	_, got = f.call(f.admin, http.MethodGet, "/api/plugins/tv.maktaba.subtitles/downstream")
	if also, _ := got["also"].([]any); len(also) != 0 {
		t.Fatalf("subtitles' switch touches others: %v", got)
	}
	if code, _ := f.call(f.admin, http.MethodGet, "/api/plugins/dev.example.none/downstream"); code != http.StatusNotFound {
		t.Fatalf("an unknown plugin's effect: %d", code)
	}
}

func byComponent(list any, id string) map[string]any {
	l, _ := list.([]any)
	for _, x := range l {
		if m, _ := x.(map[string]any); m["component"] == id {
			return m
		}
	}
	return nil
}

// Story 54.44 T04: a plugin's jobs and what it uses. The jobs are its stages' (waiting,
// running, done and failed in the last day, the failed ones open now, the mean and p95
// time). A stage runs in its runner group's process once it is flipped, else in the
// pipeline worker; either is shared, so the process's own memory is shown with the other
// plugins it runs, never a share of it.
func TestActivityAndSharedProcesses(t *testing.T) {
	f := newPub(t)
	db := f.s.Store.DB
	var vid string
	if err := db.QueryRow(`WITH l AS (INSERT INTO libraries (name, roots) VALUES ('Films', '{}') RETURNING id)
		INSERT INTO videos (library_id, content_hash, path, filename, size_bytes, mtime, title, duration_sec)
		SELECT id, repeat('a', 64), '/x/a.mp4', 'a.mp4', 1, now(), 'A', 60 FROM l RETURNING id::text`).Scan(&vid); err != nil {
		t.Fatal(err)
	}
	job := func(stage, state, timing string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO processing_jobs (video_id, subject_kind, subject_id, stage, state, started_at, finished_at)
			SELECT $1::uuid, 'video', $1::uuid, $2, $3, t.s, t.f FROM (SELECT `+timing+`) t`, vid, stage, state); err != nil {
			t.Fatalf("%s %s: %v", stage, state, err)
		}
	}
	job("subtitle_gen", "done", "now() - interval '10 minutes' AS s, now() - interval '10 minutes' + interval '2 seconds' AS f")
	job("subtitle_gen", "done", "now() - interval '9 minutes' AS s, now() - interval '9 minutes' + interval '4 seconds' AS f")
	job("subtitle_gen", "done", "now() - interval '3 days' AS s, now() - interval '3 days' + interval '90 seconds' AS f")
	job("subtitle_gen", "failed", "now() - interval '5 minutes' AS s, now() - interval '4 minutes' AS f")
	// the newest job of the subject failed: one open problem, though two jobs failed
	job("subtitle_gen", "failed", "now() - interval '4 days' AS s, now() - interval '4 days' AS f")
	// subtitles is flipped to its runner; thumbnails (the same group) too
	if _, err := db.Exec(`UPDATE job_stages SET impl = 'plugin' WHERE stage IN ('subtitle_gen', 'thumbnail', 'thumb_small', 'chapter_thumbs')`); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Store.ReportStatus(context.Background(), store.Home, "supervisor", []store.Status{{ID: "core.plugin_runners", Phase: "running",
		Detail: map[string]any{"rss_mb": 900, "rss_parts": map[string]any{"plugin-runner/light": 310, "plugin-runner/files": 590},
			// story 54.52: the processor use, reported beside the memory
			"cpu_pct": 75, "cpu_parts": map[string]any{"plugin-runner/light": 25, "plugin-runner/files": 50}}}}); err != nil {
		t.Fatal(err)
	}
	code, got := f.call(f.admin, http.MethodGet, "/api/plugins/tv.maktaba.subtitles")
	if code != http.StatusOK {
		t.Fatalf("show: %d %v", code, got)
	}
	act, _ := got["activity"].(map[string]any)
	if act["done_24h"] != float64(2) || act["failed_24h"] != float64(1) || act["problems"] != float64(1) ||
		act["avg_ms"] != float64(3000) || act["p95_ms"] == nil {
		t.Fatalf("activity: %v", act)
	}
	stages, _ := got["stages"].([]any)
	if len(stages) != 1 || stages[0].(map[string]any)["runs_in"] != "light" || stages[0].(map[string]any)["queue"] != "subtitle_gen" {
		t.Fatalf("stages: %v", stages)
	}
	res, _ := got["resources"].(map[string]any)
	procs, _ := res["processes"].([]any)
	if len(procs) != 1 || res["shared"] != true {
		t.Fatalf("resources: %v", res)
	}
	p := procs[0].(map[string]any)
	shared, _ := json.Marshal(p["shared_with"])
	// the shared group's whole process, for memory and processor alike (story 54.52)
	if p["process"] != "plugin-runner/light" || p["rss_mb"] != float64(310) || p["cpu_pct"] != float64(25) || p["scope"] != "process" ||
		p["component"] != "core.plugin_runners" || !strings.Contains(string(shared), "tv.maktaba.thumbnails") ||
		strings.Contains(string(shared), "core-media") {
		t.Fatalf("the runner group's process: %v", p)
	}
	// a plugin whose stages are not flipped runs in the pipeline worker, with Maktaba itself
	_, got = f.call(f.admin, http.MethodGet, "/api/plugins/tv.maktaba.dedup")
	res, _ = got["resources"].(map[string]any)
	procs, _ = res["processes"].([]any)
	if len(procs) != 1 || procs[0].(map[string]any)["process"] != "pipeline/" || procs[0].(map[string]any)["shared_core"] != true {
		t.Fatalf("dedup's process: %v", res)
	}
	// the list carries the same numbers for the cards
	_, list := f.call(f.admin, http.MethodGet, "/api/plugins?release=true")
	card := byID(list["plugins"], "tv.maktaba.subtitles")
	if a, _ := card["activity"].(map[string]any); a["problems"] != float64(1) {
		t.Fatalf("the card's activity: %v", card)
	}
}

// Story 54.44 T05: what a plugin that comes with the release cannot do yet is refused in
// words, not offered: it is updated and rolled back with Maktaba only (removing it is its
// component's since story 54.46).
func TestWithReleaseRefusals(t *testing.T) {
	f := newPub(t)
	for _, rt := range []string{
		"POST /api/plugins/tv.maktaba.subtitles/rollback",
		"POST /api/plugins/tv.maktaba.subtitles/update",
		"PUT /api/plugins/tv.maktaba.subtitles/grants",
		"PUT /api/plugins/tv.maktaba.subtitles/settings",
		"POST /api/plugins/tv.maktaba.subtitles/writes/revert",
		"PUT /api/plugins/tv.maktaba.subtitles/auto-update",
	} {
		method, path, _ := strings.Cut(rt, " ")
		if code, got := f.call(f.admin, method, path); code != http.StatusConflict || got["code"] != "plugin_with_release" {
			t.Errorf("%s: %d %v", rt, code, got)
		}
	}
	if d, _ := f.s.Show(context.Background(), "subtitles"); d.Want != "enabled" {
		t.Fatalf("a refused change changed the row: %q", d.Want)
	}
	// its flow is its stages and the ones they hand work to, core drawn as core
	code, got := f.call(f.admin, http.MethodGet, "/api/plugins/tv.maktaba.thumbnails/flow")
	g, _ := got["graph"].(map[string]any)
	nodes, _ := json.Marshal(g["nodes"])
	if code != http.StatusOK || !strings.Contains(string(nodes), `"stage:tv.maktaba.thumbnails/thumb_small"`) ||
		strings.Contains(string(nodes), "tv.maktaba.core-media") {
		t.Fatalf("flow: %d %s", code, nodes)
	}
}

// Story 54.44 (review): a plugin's problems count is the failures list's own number. The
// list counts a subject whose newest job of the stage failed, is parked or is pending with
// an error, and leaves out an ignored item; a failed job a later run replaced is not open.
// (A video that is gone takes its jobs with it, and a plugin has no retired stage: the
// list's two other exclusions are the shared rule's and need no fixture here.)
func TestProblemsCountIsTheFailuresListsRule(t *testing.T) {
	f := newPub(t)
	db := f.s.Store.DB
	var lib string
	if err := db.QueryRow(`INSERT INTO libraries (name, roots) VALUES ('Films', '{}') RETURNING id::text`).Scan(&lib); err != nil {
		t.Fatal(err)
	}
	video := func(n int) string {
		t.Helper()
		var id string
		if err := db.QueryRow(`INSERT INTO videos (library_id, content_hash, path, filename, size_bytes, mtime, title, duration_sec)
			VALUES ($1::uuid, repeat($2, 64), '/x/' || $2 || '.mp4', 'a.mp4', 1, now(), 'A', 60) RETURNING id::text`, lib, string(rune('a'+n))).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	job := func(vid, subject, state, extra string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO processing_jobs (video_id, subject_kind, subject_id, stage, state, finished_at, parked_on, error)
			SELECT $1::uuid, 'video', $2::uuid, 'subtitle_gen', $3, CASE WHEN $3 IN ('failed', 'done') THEN now() - interval '1 hour' END, x.p, x.e
			FROM (SELECT `+extra+`) x`, vid, subject, state); err != nil {
			t.Fatalf("%s: %v", state, err)
		}
	}
	none := "NULL::text AS p, NULL::text AS e"
	v := []string{video(0), video(1), video(2), video(3), video(4), video(5)}
	job(v[0], v[0], "failed", none)                                        // open: its newest job failed
	job(v[1], v[1], "failed", none)                                        // not open: a later run did it
	job(v[1], v[1], "done", none)                                          //
	job(v[2], v[2], "pending", "'dependency:share' AS p, NULL::text AS e") // open: parked
	job(v[3], v[3], "pending", "NULL::text AS p, 'boom' AS e")             // open: being retried after an error
	job(v[4], v[4], "failed", none)                                        // not counted: ignored
	if _, err := db.Exec(`INSERT INTO failure_ignores (subject_kind, subject_id, stage) VALUES ('video', $1::uuid, 'subtitle_gen')`, v[4]); err != nil {
		t.Fatal(err)
	}
	job(v[5], v[5], "pending", none) // not open: plainly waiting its turn
	want, err := queues.OpenCounts(context.Background(), db, []string{"subtitle_gen"})
	if err != nil || want["subtitle_gen"] != 3 {
		t.Fatalf("the failures list's count: %v %v", want, err)
	}
	_, got := f.call(f.admin, http.MethodGet, "/api/plugins/tv.maktaba.subtitles")
	act, _ := got["activity"].(map[string]any)
	if act["problems"] != float64(3) || act["failed_24h"] != float64(3) {
		t.Fatalf("the plugin's problems (3 open) and the day's failures (3 jobs): %v", act)
	}
	_, list := f.call(f.admin, http.MethodGet, "/api/plugins?release=true")
	if a, _ := byID(list["plugins"], "tv.maktaba.subtitles")["activity"].(map[string]any); a["problems"] != float64(3) {
		t.Fatalf("the card's problems: %v", a)
	}
}

// Story 54.44 (review): turning on a plugin that cannot run with something that is on is
// refused naming what is in the way, and {"with_conflicts": true} turns that off in the
// same change, as the Components page offers.
func TestEnableNamesAConflictAndCanSwitch(t *testing.T) {
	f := newPub(t)
	ctx := context.Background()
	owner := svc.Actor{By: "owner", Source: "web"}
	// the home runs Live TV in process: slots off, in-process on
	if _, err := f.s.Apply(ctx, svc.Request{Changes: []svc.Change{{ID: "livetv.slots", Want: "installed"}}}, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Apply(ctx, svc.Request{Changes: []svc.Change{{ID: "livetv.inprocess", Want: "enabled"}}}, owner); err != nil {
		t.Fatal(err)
	}
	if d, _ := f.s.Show(ctx, "livetv.slots"); d.Want == "enabled" {
		t.Fatalf("slots is still on beside in-process: %q", d.Want)
	}
	code, got := f.send(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.livetv-slots/enable", "")
	inWay := byComponent(got["conflicts"], "livetv.inprocess")
	if code != http.StatusConflict || got["code"] != "component_conflicts" || inWay == nil || inWay["title_key"] == "" {
		t.Fatalf("enable against a conflict: %d %v", code, got)
	}
	if d, _ := f.s.Show(ctx, "livetv.slots"); d.Want == "enabled" {
		t.Fatal("the refused enable turned it on")
	}
	code, got = f.send(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.livetv-slots/enable", `{"with_conflicts": true}`)
	if code != http.StatusOK || got["want"] != "enabled" {
		t.Fatalf("enable with its conflicts turned off: %d %v", code, got)
	}
	if d, _ := f.s.Show(ctx, "livetv.inprocess"); d.Want == "enabled" {
		t.Fatalf("in-process is still on beside slots: %q", d.Want)
	}
	// a viewer cannot use the conflict path either
	if code, _ := f.send(&principal.Principal{UserID: "00000000-0000-0000-0000-0000000000c1"}, http.MethodPost,
		"/api/plugins/tv.maktaba.livetv-slots/disable", `{"with_conflicts": true}`); code != http.StatusForbidden {
		t.Fatalf("a viewer: %d", code)
	}
}

// Story 54.46 §3, §2: a Maktaba plugin is removed through its component (want absent): its
// queued jobs are parked, never dropped, and run again once it is installed again from the
// release; one that others on need is refused with what needs it; its data is kept, so a
// purge is refused; only Maktaba's plugins install from the release.
func TestAMaktabaPluginIsRemovedAndInstalledAgain(t *testing.T) {
	f := newPub(t)
	ctx := context.Background()
	db := f.s.Store.DB
	var vid string
	if err := db.QueryRow(`WITH l AS (INSERT INTO libraries (name, roots) VALUES ('Films', '{}') RETURNING id)
		INSERT INTO videos (library_id, content_hash, path, filename, size_bytes, mtime, title, duration_sec)
		SELECT id, repeat('a', 64), '/x/a.mp4', 'a.mp4', 1, now(), 'A', 60 FROM l RETURNING id::text`).Scan(&vid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO processing_jobs (video_id, subject_kind, subject_id, stage, state) VALUES ($1, 'video', $1, 'thumb_small', 'pending')`, vid); err != nil {
		t.Fatal(err)
	}
	// a purge is refused for every plugin: its data is deleted item by item (story 62.06)
	if code, got := f.call(f.admin, http.MethodDelete, "/api/plugins/tv.maktaba.thumbnails?purge=true"); code != http.StatusConflict || got["code"] != inventory.CodeItemised {
		t.Fatalf("purge: %d %v", code, got)
	}
	code, got := f.call(f.admin, http.MethodDelete, "/api/plugins/tv.maktaba.thumbnails")
	if code != http.StatusAccepted || got["want"] != "absent" || got["queued_jobs_parked"] != float64(1) {
		t.Fatalf("remove: %d %v", code, got)
	}
	if d, _ := f.s.Show(ctx, "media.thumbnails"); d.Want != "absent" {
		t.Fatalf("the component after a removal: %q", d.Want)
	}
	var pending int
	if err := db.QueryRow(`SELECT count(*) FROM processing_jobs WHERE stage = 'thumb_small' AND state = 'pending'`).Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("the queued job after a removal: %d %v (parked, not dropped)", pending, err)
	}
	// its page says it is not installed
	_, page := f.call(f.admin, http.MethodGet, "/api/plugins/tv.maktaba.thumbnails")
	if page["want"] != "absent" {
		t.Fatalf("page: %v", page["want"])
	}
	// installed again from the release, on at once
	code, got = f.send(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.thumbnails/install", `{"enable": true}`)
	if code != http.StatusOK || got["want"] != "enabled" {
		t.Fatalf("install again: %d %v", code, got)
	}
	if err := db.QueryRow(`SELECT count(*) FROM processing_jobs WHERE stage = 'thumb_small' AND state = 'pending'`).Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("the parked job after the install: %d %v", pending, err)
	}
	// without enable it is installed and off
	if _, _ = f.call(f.admin, http.MethodDelete, "/api/plugins/tv.maktaba.thumbnails"); true {
		code, got = f.call(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.thumbnails/install")
		if code != http.StatusOK || got["want"] != "installed" {
			t.Fatalf("install, off: %d %v", code, got)
		}
	}
	// another plugin is installed from a file or the store
	if code, got := f.call(f.admin, http.MethodPost, "/api/plugins/dev.example.x/install"); code != http.StatusNotFound {
		t.Fatalf("a third-party id from the release: %d %v", code, got)
	}
}

// Story 54.46 §3: a Maktaba plugin that components still on need is not removed; once
// they are off it is. ?purge=true is refused for every plugin (plugin_delete_itemised,
// Epic 62 story 62.06) and removes nothing.
func TestRemovingAMaktabaPluginOthersNeedIsRefused(t *testing.T) {
	f := newPub(t)
	ctx := context.Background()
	// subtitles requires transcription; both on
	for _, c := range []string{"transcription", "subtitles"} {
		if _, err := f.s.Apply(ctx, svc.Request{Changes: []svc.Change{{ID: c, Want: "enabled"}}}, svc.Actor{By: "owner", Source: "web"}); err != nil {
			t.Fatalf("enable %s: %v", c, err)
		}
	}
	// as a home's seed leaves it: a plugin nobody turned on needs nothing (story 54.55)
	if _, err := f.s.Apply(ctx, svc.Request{Changes: []svc.Change{{ID: "transcription.tinyasr", Want: "installed"}}}, svc.Actor{By: "owner", Source: "web"}); err != nil {
		t.Fatalf("light Arabic transcription off: %v", err)
	}
	// ?purge=true never removes anything (story 62.06)
	if code, got := f.call(f.admin, http.MethodDelete, "/api/plugins/tv.maktaba.transcription?purge=true"); code != http.StatusConflict || got["code"] != inventory.CodeItemised {
		t.Fatalf("purging what subtitles needs: %d %v", code, got)
	}
	code, got := f.call(f.admin, http.MethodDelete, "/api/plugins/tv.maktaba.transcription")
	if code != http.StatusConflict || got["code"] != "component_required_by" {
		t.Fatalf("removing what subtitles needs: %d %v", code, got)
	}
	if d, _ := f.s.Show(ctx, "transcription"); d.Want != "enabled" {
		t.Fatalf("a refused removal changed the row: %q", d.Want)
	}
	if code, got := f.call(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.subtitles/disable"); code != http.StatusOK {
		t.Fatalf("subtitles off: %d %v", code, got)
	}
	// Once subtitles is off, ?purge=true is still refused (plugin_delete_itemised), removing nothing.
	if code, got := f.call(f.admin, http.MethodDelete, "/api/plugins/tv.maktaba.transcription?purge=true"); code != http.StatusConflict || got["code"] != inventory.CodeItemised {
		t.Fatalf("purging unrequired transcription: %d %v", code, got)
	}
	if code, got := f.call(f.admin, http.MethodDelete, "/api/plugins/tv.maktaba.transcription"); code != http.StatusAccepted {
		t.Fatalf("removing it once subtitles is off: %d %v", code, got)
	}
}

// Story 54.46 (#1463 item 1): removing a Maktaba plugin while a job is queued parks it so
// the queue view shows component_off and no worker claims it; installing the plugin again
// lets a worker claim and complete the parked job exactly once.
func TestRemovedMaktabaPluginQueueViewAndReinstallClaim(t *testing.T) {
	f := newPub(t)
	db := f.s.Store.DB
	qh := &queues.Handler{DB: db}
	qh.Mount(f.r)

	if _, err := db.Exec(`INSERT INTO job_stages (stage, label, subject_kinds, pool, lane, lane_order, enabled, disabled_reason)
		VALUES ('thumb_small', 'Small thumbnails', '{video}', 'cpu', 'media', 1, true, NULL)
		ON CONFLICT (stage) DO UPDATE SET enabled = true, disabled_reason = NULL`); err != nil {
		t.Fatal(err)
	}
	var vid string
	if err := db.QueryRow(`WITH l AS (INSERT INTO libraries (name, roots) VALUES ('Films', '{}') RETURNING id)
		INSERT INTO videos (library_id, content_hash, path, filename, size_bytes, mtime, title, duration_sec)
		SELECT id, repeat('b', 64), '/x/b.mp4', 'b.mp4', 1, now(), 'B', 60 FROM l RETURNING id::text`).Scan(&vid); err != nil {
		t.Fatal(err)
	}
	var jobID int64
	if err := db.QueryRow(`INSERT INTO processing_jobs (video_id, subject_kind, subject_id, stage, state)
		VALUES ($1, 'video', $1, 'thumb_small', 'pending') RETURNING id`, vid).Scan(&jobID); err != nil {
		t.Fatal(err)
	}

	// Remove the plugin while the job is queued.
	if code, got := f.call(f.admin, http.MethodDelete, "/api/plugins/tv.maktaba.thumbnails"); code != http.StatusAccepted || got["want"] != "absent" || got["queued_jobs_parked"] != float64(1) {
		t.Fatalf("remove: %d %v", code, got)
	}
	// Apply the pipeline runner's stage gate for want=absent (verified end-to-end in pipeline/tests/components/test_runner.py).
	if _, err := db.Exec(`UPDATE job_stages SET enabled = false, disabled_reason = 'component_off' WHERE stage = 'thumb_small'`); err != nil {
		t.Fatal(err)
	}
	qh.InvalidateReads()

	// The queue view reports the parked job with waiting_reason = component_off.
	code, snap := f.call(f.admin, http.MethodGet, "/api/queues")
	if code != http.StatusOK {
		t.Fatalf("GET /api/queues: %d %v", code, snap)
	}
	var thumbQ map[string]any
	for _, x := range snap["queues"].([]any) {
		if m, _ := x.(map[string]any); m["stage"] == "thumb_small" {
			thumbQ = m
			break
		}
	}
	if thumbQ == nil {
		t.Fatalf("thumb_small missing from /api/queues: %v", snap["queues"])
	}
	counts, _ := thumbQ["counts"].(map[string]any)
	if counts["pending"] != float64(1) || thumbQ["waiting_reason"] != string(queues.WaitComponentOff) || thumbQ["component"] != "media.thumbnails" {
		t.Fatalf("parked queue summary = %v, want pending=1 waiting_reason=component_off component=media.thumbnails", thumbQ)
	}

	// Worker claim SQL must claim nothing while the stage is disabled by component_off.
	claimOnce := func() (int64, bool) {
		t.Helper()
		var id int64
		err := db.QueryRow(`
			WITH pick AS (
				SELECT j.id FROM processing_jobs j
				JOIN job_stages s ON s.stage = j.stage
				WHERE s.stage = 'thumb_small' AND s.enabled AND NOT s.paused
				  AND j.state IN ('pending', 'paused')
				ORDER BY j.priority, j.id LIMIT 1
			)
			UPDATE processing_jobs pj
			   SET state = 'claimed', claimed_by = 'w-test', attempts = pj.attempts + 1
			  FROM pick WHERE pj.id = pick.id
			RETURNING pj.id`).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false
		}
		if err != nil {
			t.Fatalf("claimOnce: %v", err)
		}
		return id, true
	}
	if id, ok := claimOnce(); ok {
		t.Fatalf("worker claimed job %d while plugin was removed", id)
	}

	// Install the plugin again and re-open its stage gate.
	if code, got := f.send(f.admin, http.MethodPost, "/api/plugins/tv.maktaba.thumbnails/install", `{"enable": true}`); code != http.StatusOK || got["want"] != "enabled" {
		t.Fatalf("reinstall: %d %v", code, got)
	}
	if _, err := db.Exec(`UPDATE job_stages SET enabled = true, disabled_reason = NULL WHERE stage = 'thumb_small'`); err != nil {
		t.Fatal(err)
	}
	qh.InvalidateReads()

	// The parked job is claimed once, completes, and is never claimed a second time.
	claimedID, ok := claimOnce()
	if !ok || claimedID != jobID {
		t.Fatalf("reinstall claim = (%d, %v), want (%d, true)", claimedID, ok, jobID)
	}
	if _, err := db.Exec(`UPDATE processing_jobs SET state = 'done', finished_at = now() WHERE id = $1`, claimedID); err != nil {
		t.Fatal(err)
	}
	if secondID, ok := claimOnce(); ok {
		t.Fatalf("parked job claimed twice: %d", secondID)
	}
	var state string
	var attempts int
	if err := db.QueryRow(`SELECT state, attempts FROM processing_jobs WHERE id = $1`, jobID).Scan(&state, &attempts); err != nil || state != "done" || attempts != 1 {
		t.Fatalf("job after run: state=%q attempts=%d err=%v", state, attempts, err)
	}
}

// packages is a supervisor that only deletes store packages.
type packages struct {
	pl.Supervisor
	removed []string
}

func (p *packages) RemoveMaktaba(_ context.Context, id string) error {
	p.removed = append(p.removed, id)
	return nil
}

// Stories 54.46 and 54.50: a plugin installed from the store leaves no package behind when it
// is removed, or taken back from the release; one this release does not carry is asked of the
// store.
func TestAStorePackageGoesWithItsPlugin(t *testing.T) {
	const id = "tv.maktaba.thumbnails"
	db, _ := clustertest.ScratchDB(t)
	s := svc.NewService(db)
	sup := &packages{}
	l := &pl.Lifecycle{DB: db, Components: s, Sup: sup, Version: "0.3.90"}
	s.Plugins = l
	r := chi.NewRouter()
	(&Admin{L: l}).Mount(r)
	f := &pubFixture{t: t, r: r, s: s, admin: &principal.Principal{IsAdmin: true}}
	from := func() any {
		t.Helper()
		_, page := f.call(f.admin, http.MethodGet, "/api/plugins/"+id)
		return page["source"]
	}
	keep := func() {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO app_settings (key, value) VALUES ($1, '{"version": "0.3.90"}')`, pl.StorePackageKey+id); err != nil {
			t.Fatal(err)
		}
	}
	keep()
	if from() != "store" {
		t.Fatalf("source: %v", from())
	}
	if code, got := f.call(f.admin, http.MethodDelete, "/api/plugins/"+id); code != http.StatusAccepted || len(sup.removed) != 1 {
		t.Fatalf("remove: %d %v, packages deleted %v", code, got, sup.removed)
	}
	keep()
	if code, got := f.call(f.admin, http.MethodPost, "/api/plugins/"+id+"/install"); code != http.StatusOK || got["source"] != "release" || len(sup.removed) != 2 {
		t.Fatalf("back from the release: %d %v, packages deleted %v", code, got["source"], sup.removed)
	}
	l.Bundled = func(string) bool { return false }
	if code, got := f.call(f.admin, http.MethodPost, "/api/plugins/"+id+"/install"); code != http.StatusServiceUnavailable || got["code"] != "catalog_unavailable" {
		t.Fatalf("a plugin this release does not carry, with no catalog: %d %v", code, got)
	}
}
