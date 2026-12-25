package inventory

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	_ "modernc.org/sqlite"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/statements"
)

const (
	pluginID = "tv.maktaba.toydata"
	adminA   = "2b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d0a1"
	adminB   = "2b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d0b2"
	viewer   = "2b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d0c3"
)

// toy is a first-party plugin with two categories: sets (grouped, with examples) and notes.
func toy() *firstparty.FirstParty {
	st := func(name, mode, text string) statements.Statement {
		return statements.Statement{Name: name, Mode: mode, Scope: "catalog", Text: text}
	}
	return &firstparty.FirstParty{ID: pluginID, Version: "1.0.0", Digest: "d",
		Manifest: map[string]any{"strings": map[string]any{"name": "plugin.name"}},
		Strings: map[string]map[string]string{
			"en": {"plugin.name": "Toy data", "data.sets.title": "Sets", "data.sets.what": "The sets and their items.",
				"data.sets.on_delete": "The sets are gone.", "data.notes.title": "Notes", "data.notes.what": "Notes.",
				"data.notes.on_delete": "The notes are gone."},
			"ar": {"plugin.name": "بيانات تجريبية", "data.sets.title": "المجموعات"},
		},
		Trusted: firstparty.Trusted{Component: "toy.data", Owns: []string{"toy_sets", "toy_items", "toy_notes"},
			Data: []firstparty.DataCategory{
				{ID: "sets", Label: "data.sets.title", What: "data.sets.what", OnDelete: "data.sets.on_delete",
					Tables: []string{"toy_items", "toy_sets"}, Estimate: []string{"toy_sets", "toy_items"},
					Groups: "toy.data_sets_groups", GroupKey: "toy_sets.id", Count: "toy.data_sets_count",
					Examples: "toy.data_sets_examples", Delete: []string{"toy.data_items_delete", "toy.data_sets_delete"}, Batch: 2000},
				{ID: "notes", Label: "data.notes.title", What: "data.notes.what", OnDelete: "data.notes.on_delete",
					Tables: []string{"toy_notes"}, Count: "toy.data_notes_count", Delete: []string{"toy.data_notes_delete"}},
			}},
		Statements: []statements.Statement{
			st("toy.data_sets_groups", "read", `SELECT id AS "group", name AS label FROM toy_sets ORDER BY name`),
			st("toy.data_sets_examples", "read", `SELECT name AS title, 'items' AS detail, created_at AS at FROM toy_sets ORDER BY name LIMIT 5`),
		},
	}
}

// sqliteLibrary are the few home tables the built-in categories read, as small as they can
// be (the plugin migrations' SQLite twins add the plugin tables after them).
const sqliteLibrary = `
CREATE TABLE worker_pools (pool TEXT PRIMARY KEY, label TEXT, scope TEXT, size INTEGER, default_size INTEGER);
CREATE TABLE app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT);
CREATE TABLE components (id TEXT PRIMARY KEY, want TEXT NOT NULL);
CREATE TABLE videos (id TEXT PRIMARY KEY, poster_path TEXT, description TEXT, metadata TEXT);
CREATE TABLE subtitle_files (id TEXT PRIMARY KEY, video_id TEXT NOT NULL, path TEXT NOT NULL, deleted_at TEXT);
`

const toyTables = `
CREATE TABLE toy_sets (id TEXT PRIMARY KEY, name TEXT NOT NULL, created_at TEXT NOT NULL DEFAULT '2026-12-01T00:00:00Z');
CREATE TABLE toy_items (id TEXT PRIMARY KEY, set_id TEXT NOT NULL REFERENCES toy_sets(id) ON DELETE CASCADE);
CREATE TABLE toy_notes (id TEXT PRIMARY KEY);
INSERT INTO toy_sets (id, name) VALUES ('a1', 'ar-eval-v1'), ('b2', 'en-eval-v1');
INSERT INTO toy_items (id, set_id) VALUES ('i1', 'a1'), ('i2', 'a1'), ('i3', 'b2');
`

// migration answers a migration file's Up statements.
func migration(t testing.TB, name string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "shared", "db", "migrations", name))
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	var out []string
	for _, chunk := range strings.Split(up, "-- +goose StatementBegin") {
		body, _, ok := strings.Cut(chunk, "-- +goose StatementEnd")
		if ok && strings.TrimSpace(body) != "" {
			out = append(out, strings.TrimSpace(body))
		}
	}
	return out
}

func sqliteDB(t testing.TB) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "inv.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	var stmts []string
	stmts = append(stmts, migration(t, "0036_audit_log.sqlite.sql")...)
	stmts = append(stmts, `ALTER TABLE audit_log ADD COLUMN occurred_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))`,
		`ALTER TABLE audit_log ADD COLUMN actor_ip TEXT`, `ALTER TABLE audit_log ADD COLUMN actor_source TEXT`,
		`ALTER TABLE audit_log ADD COLUMN target_kind TEXT`)
	stmts = append(stmts, migration(t, "0059_audit_log_append_only.sqlite.sql")...)
	for _, s := range migration(t, "0246_plugin_data_deletions.sqlite.sql") {
		// the eval tables and job_stages are other slots'
		if strings.Contains(s, "eval_") || strings.Contains(s, "job_stages") {
			continue
		}
		stmts = append(stmts, s)
	}
	// the plugin tables the built-in categories read (story 62.06)
	stmts = append(stmts, sqliteLibrary)
	for _, m := range []string{"0194_plugins_api", "0195_plugins_lifecycle", "0197_plugins_compute", "0199_plugins_lineage"} {
		stmts = append(stmts, migration(t, m+".sqlite.sql")...)
	}
	stmts = append(stmts, `ALTER TABLE plugin_installs ADD COLUMN data_version INTEGER`)
	stmts = append(stmts, toyTables)
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%v\n%s", err, s)
		}
	}
	return db
}

type world struct {
	db       *sql.DB
	svc      *Service
	r        chi.Router
	now      time.Time
	enqueued atomic.Int32
}

func newWorld(t testing.TB, db *sql.DB) *world {
	t.Helper()
	w := &world{db: db, now: time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)}
	w.svc = &Service{DB: db, Plugins: func() ([]*firstparty.FirstParty, error) { return []*firstparty.FirstParty{toy()}, nil },
		Enqueue: func(context.Context, *sql.Tx) error { w.enqueued.Add(1); return nil },
		Now:     func() time.Time { return w.now }}
	w.r = chi.NewRouter()
	w.svc.Mount(w.r)
	return w
}

func (w *world) do(t testing.TB, as, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	req.RemoteAddr = "192.0.2.7:4242"
	switch as {
	case "admin":
		req = req.WithContext(principal.WithPrincipal(req.Context(), &principal.Principal{UserID: adminA, IsAdmin: true, Source: principal.SourceCookie}))
	case "admin2":
		req = req.WithContext(principal.WithPrincipal(req.Context(), &principal.Principal{UserID: adminB, IsAdmin: true, Source: principal.SourceCookie}))
	case "viewer":
		req = req.WithContext(principal.WithPrincipal(req.Context(), &principal.Principal{UserID: viewer, Source: principal.SourceCookie}))
	}
	rec := httptest.NewRecorder()
	w.r.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// backends are SQLite and, with MAKTABA_TEST_PG_URL, a scratch migrated Postgres with the
// toy tables.
func backends(t *testing.T) map[string]*sql.DB {
	t.Helper()
	out := map[string]*sql.DB{"sqlite": sqliteDB(t)}
	if os.Getenv("MAKTABA_TEST_PG_URL") != "" {
		db, _ := clustertest.ScratchDB(t)
		for _, s := range strings.Split(strings.ReplaceAll(toyTables, "TEXT NOT NULL DEFAULT '2026-12-01T00:00:00Z'",
			"TIMESTAMPTZ NOT NULL DEFAULT '2026-12-01T00:00:00Z'"), ";") {
			if strings.TrimSpace(s) == "" {
				continue
			}
			if _, err := db.Exec(s); err != nil {
				t.Fatalf("%v\n%s", err, s)
			}
		}
		if _, err := db.Exec(`ANALYZE toy_sets; ANALYZE toy_items; ANALYZE toy_notes`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO users (id, username, pw_hash, is_admin) VALUES ($1, 'a', 'x', true), ($2, 'b', 'x', true)`,
			adminA, adminB); err != nil {
			t.Fatal(err)
		}
		out["postgres"] = db
	}
	return out
}

func TestTheInventoryIsAdminsOnly(t *testing.T) {
	w := newWorld(t, sqliteDB(t))
	for _, c := range [][2]string{{"GET", "/data"}, {"POST", "/data/deletions"}, {"GET", "/data/deletions"}} {
		if code, _ := w.do(t, "viewer", c[0], "/api/plugins/"+pluginID+c[1], map[string]any{}); code != http.StatusForbidden {
			t.Errorf("%s %s as a viewer = %d", c[0], c[1], code)
		}
		if code, _ := w.do(t, "", c[0], "/api/plugins/"+pluginID+c[1], map[string]any{}); code != http.StatusUnauthorized {
			t.Errorf("%s %s signed out = %d", c[0], c[1], code)
		}
	}
}

func TestTheInventoryIsEstimatedWithExamplesAndGroups(t *testing.T) {
	for name, db := range backends(t) {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, db)
			if strings.HasPrefix(name, "postgres") {
				// the plugin's role, which may read its tables only
				for _, s := range []string{`DROP ROLE IF EXISTS maktaba_fp_toydata`, `CREATE ROLE maktaba_fp_toydata NOLOGIN NOINHERIT`,
					`GRANT SELECT ON toy_sets TO maktaba_fp_toydata`} {
					if _, err := db.Exec(s); err != nil {
						t.Fatal(err)
					}
				}
				t.Cleanup(func() {
					_, _ = db.Exec(`REVOKE ALL ON toy_sets FROM maktaba_fp_toydata`)
					_, _ = db.Exec(`DROP ROLE IF EXISTS maktaba_fp_toydata`)
				})
			}
			if _, err := db.Exec(`INSERT INTO audit_log (category, action, target_kind, target_id, payload) VALUES
				('data', 'plugin.action', 'plugin', $1, '{}'), ('data', 'plugin.action', 'plugin', $1, '{}'),
				('data', 'plugin.action', 'plugin', 'tv.maktaba.other', '{}')`, pluginID); err != nil {
				t.Fatal(err)
			}
			code, out := w.do(t, "admin", "GET", "/api/plugins/"+pluginID+"/data?lang=ar", nil)
			if code != http.StatusOK {
				t.Fatalf("GET data = %d %v", code, out)
			}
			if out["label"] != "بيانات تجريبية" || out["state"] != "enabled" {
				t.Errorf("label/state = %v %v", out["label"], out["state"])
			}
			cats := out["categories"].([]any)
			sets := cats[0].(map[string]any)
			if sets["label"] != "المجموعات" || sets["what"] != "The sets and their items." {
				t.Errorf("words = %v / %v", sets["label"], sets["what"])
			}
			if sets["rows_about"] != float64(5) {
				t.Errorf("rows_about = %v, want 5 (2 sets + 3 items)", sets["rows_about"])
			}
			if len(sets["tables"].([]any)) != 2 {
				t.Errorf("tables = %v", sets["tables"])
			}
			groups := sets["groups"].([]any)
			if len(groups) != 2 || groups[0].(map[string]any)["label"] != "ar-eval-v1" || groups[0].(map[string]any)["group"] != "a1" {
				t.Errorf("groups = %v", groups)
			}
			ex := sets["examples"].([]any)
			if len(ex) != 2 || ex[0].(map[string]any)["title"] != "ar-eval-v1" || sets["examples_complete"] != true {
				t.Errorf("examples = %v complete %v", ex, sets["examples_complete"])
			}
			b := builtinOf(out, ActionRecords)
			if b["id"] != ActionRecords || b["rows"] != float64(2) || b["oldest"] == nil {
				t.Errorf("action records = %v", b)
			}
		})
	}
}

// A role this login may not take: no examples or groups, never read with wider rights.
func TestARoleNotUsableReadsNothing(t *testing.T) {
	if os.Getenv("MAKTABA_TEST_PG_URL") == "" {
		t.Skip("Postgres only: SQLite has no roles")
	}
	db := backends(t)["postgres"]
	w := newWorld(t, db)
	w.svc.RoleUsable = func(context.Context, string) bool { return false }
	_, out := w.do(t, "admin", "GET", "/api/plugins/"+pluginID+"/data", nil)
	sets := out["categories"].([]any)[0].(map[string]any)
	if sets["examples_complete"] != false || len(sets["examples"].([]any)) != 0 || sets["groups_complete"] != false {
		t.Errorf("examples with the role unusable = %v", sets)
	}
}

func TestADeletionIsPreviewedConfirmedOnceAndExpires(t *testing.T) {
	for name, db := range backends(t) {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, db)
			base := "/api/plugins/" + pluginID + "/data/deletions"
			for _, bad := range []any{
				map[string]any{"items": []any{}},
				map[string]any{"items": []any{map[string]any{"category": "nope"}}},
				map[string]any{"items": []any{map[string]any{"category": "notes", "group": "x"}}},
				map[string]any{"items": []any{map[string]any{"category": "notes"}, map[string]any{"category": "notes"}}},
			} {
				if code, _ := w.do(t, "admin", "POST", base, bad); code != http.StatusUnprocessableEntity {
					t.Errorf("POST %v = %d", bad, code)
				}
			}
			code, out := w.do(t, "admin", "POST", base, map[string]any{"items": []any{
				map[string]any{"category": "sets", "group": "a1"}, map[string]any{"category": ActionRecords}}})
			if code != http.StatusAccepted {
				t.Fatalf("POST = %d %v", code, out)
			}
			did := out["deletion_id"].(string)
			if w.enqueued.Load() != 1 {
				t.Errorf("enqueued %d", w.enqueued.Load())
			}
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'plugin.data_delete.requested' AND target_id = $1`, pluginID).Scan(&n); err != nil || n != 1 {
				t.Errorf("requested audit rows = %d %v", n, err)
			}
			_, rec := w.do(t, "admin", "GET", base+"/"+did, nil)
			if rec["state"] != StateCounting || rec["token"] != nil || rec["waiting"] != false {
				t.Errorf("counting = %v", rec)
			}
			// the stage counted it
			if _, err := db.Exec(`UPDATE plugin_data_deletions SET state = 'previewed', previewed_at = $2,
				counted = '{"sets:a1": {"toy_items": 2, "toy_sets": 1}, "action_records": {"audit_log": 0}}' WHERE id = $1`,
				did, w.svc.ts(w.now)); err != nil {
				t.Fatal(err)
			}
			if code, _ := w.do(t, "admin", "POST", base+"/"+did+"/confirm", map[string]any{"token": "x"}); code != http.StatusConflict {
				t.Errorf("confirm before the token was read = %d", code)
			}
			_, other := w.do(t, "admin2", "GET", base+"/"+did, nil)
			if other["token"] != nil {
				t.Errorf("another admin got the token")
			}
			_, rec = w.do(t, "admin", "GET", base+"/"+did, nil)
			tok, _ := rec["token"].(string)
			if tok == "" || rec["counted"].(map[string]any)["sets:a1"].(map[string]any)["toy_items"] != float64(2) {
				t.Fatalf("previewed = %v", rec)
			}
			if _, again := w.do(t, "admin", "GET", base+"/"+did, nil); again["token"] != nil {
				t.Errorf("the token twice")
			}
			if code, out := w.do(t, "admin", "POST", base+"/"+did+"/confirm", map[string]any{"token": tok + "0"}); code != http.StatusConflict || out["code"] != CodeToken {
				t.Errorf("a wrong token = %d %v", code, out)
			}
			w.now = w.now.Add(9 * time.Minute)
			code, rec = w.do(t, "admin", "POST", base+"/"+did+"/confirm", map[string]any{"token": tok})
			if code != http.StatusOK || rec["state"] != StateQueued || rec["confirmed_at"] == nil || w.enqueued.Load() != 2 {
				t.Fatalf("confirm = %d %v (enqueued %d)", code, rec, w.enqueued.Load())
			}
			if code, _ := w.do(t, "admin", "POST", base+"/"+did+"/confirm", map[string]any{"token": tok}); code != http.StatusConflict {
				t.Errorf("a second confirm = %d", code)
			}

			// a second preview whose token is too old
			_, out = w.do(t, "admin", "POST", base, map[string]any{"items": []any{map[string]any{"category": "notes"}}})
			did2 := out["deletion_id"].(string)
			if _, err := db.Exec(`UPDATE plugin_data_deletions SET state = 'previewed', previewed_at = $2 WHERE id = $1`, did2, w.svc.ts(w.now)); err != nil {
				t.Fatal(err)
			}
			_, rec = w.do(t, "admin", "GET", base+"/"+did2, nil)
			tok2, _ := rec["token"].(string)
			// the first deletion is queued ahead of it: waiting is for counting/queued rows only
			w.now = w.now.Add(11 * time.Minute)
			if code, out := w.do(t, "admin", "POST", base+"/"+did2+"/confirm", map[string]any{"token": tok2}); code != http.StatusConflict || out["code"] != CodeToken {
				t.Errorf("an expired token = %d %v", code, out)
			}
			_, rec = w.do(t, "admin", "GET", base+"/"+did2, nil)
			if rec["state"] != StateExpired {
				t.Errorf("state after expiry = %v", rec["state"])
			}
		})
	}
}

func TestASecondDeletionWaitsAndCancel(t *testing.T) {
	for name, db := range backends(t) {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, db)
			base := "/api/plugins/" + pluginID + "/data/deletions"
			_, a := w.do(t, "admin", "POST", base, map[string]any{"items": []any{map[string]any{"category": "notes"}}})
			w.now = w.now.Add(time.Second)
			_, b := w.do(t, "admin", "POST", base, map[string]any{"items": []any{map[string]any{"category": "sets"}}})
			_, list := w.do(t, "admin", "GET", base, nil)
			recs := list["deletions"].([]any)
			if len(recs) != 2 {
				t.Fatalf("list = %v", list)
			}
			// newest first: b waits behind a
			if recs[0].(map[string]any)["id"] != b["deletion_id"] || recs[0].(map[string]any)["waiting"] != true ||
				recs[1].(map[string]any)["waiting"] != false {
				t.Errorf("waiting = %v", recs)
			}
			code, rec := w.do(t, "admin", "POST", base+"/"+a["deletion_id"].(string)+"/cancel", nil)
			if code != http.StatusOK || rec["state"] != StateCancelled || rec["finished_at"] == nil {
				t.Errorf("cancel = %d %v", code, rec)
			}
			_, rec = w.do(t, "admin", "GET", base+"/"+b["deletion_id"].(string), nil)
			if rec["waiting"] != false {
				t.Errorf("b still waiting after a was cancelled")
			}
			if code, _ := w.do(t, "admin", "POST", base+"/"+a["deletion_id"].(string)+"/cancel", nil); code != http.StatusConflict {
				t.Errorf("cancel twice = %d", code)
			}
			if code, _ := w.do(t, "admin", "GET", base+"/00000000-0000-0000-0000-000000000000", nil); code != http.StatusNotFound {
				t.Errorf("unknown deletion = %d", code)
			}
			if code, _ := w.do(t, "admin", "GET", "/api/plugins/tv.maktaba.other/data/deletions/"+b["deletion_id"].(string), nil); code != http.StatusNotFound {
				t.Errorf("another plugin's deletion = %d", code)
			}
		})
	}
}

// The data page works for a plugin that is removed: its categories are the release's.
func TestTheStateOfAPlugin(t *testing.T) {
	for name, db := range backends(t) {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, db)
			if _, err := db.Exec(`INSERT INTO components (id, want, updated_by) VALUES ('toy.data', 'absent', 'test')`); err != nil {
				if _, err := db.Exec(`INSERT INTO components (id, want) VALUES ('toy.data', 'absent')`); err != nil {
					t.Fatal(err)
				}
			}
			_, out := w.do(t, "admin", "GET", "/api/plugins/"+pluginID+"/data", nil)
			if out["state"] != "absent" || len(out["categories"].([]any)) != 2 {
				t.Errorf("a removed plugin = %v", out)
			}
			_, out = w.do(t, "admin", "GET", "/api/plugins/vendor.thirdparty/data", nil)
			if out["state"] != "absent" || len(out["categories"].([]any)) != 0 || len(out["builtin"].([]any)) != len(BuiltinOrder) {
				t.Errorf("another plugin = %v", out)
			}
		})
	}
}

// On Postgres the default enqueue is processing_jobs_enqueue: one live job, a request
// while it runs asks for a follow-up.
func TestTheStageIsEnqueuedOnce(t *testing.T) {
	if os.Getenv("MAKTABA_TEST_PG_URL") == "" {
		t.Skip("MAKTABA_TEST_PG_URL unset")
	}
	db := backends(t)["postgres"]
	w := newWorld(t, db)
	w.svc.Enqueue = nil
	base := "/api/plugins/" + pluginID + "/data/deletions"
	for i := 0; i < 2; i++ {
		if code, out := w.do(t, "admin", "POST", base, map[string]any{"items": []any{map[string]any{"category": "notes"}}}); code != http.StatusAccepted {
			t.Fatalf("POST = %d %v", code, out)
		}
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM processing_jobs WHERE stage = $1 AND subject_kind = 'catalog'`, Stage).Scan(&n); err != nil || n != 1 {
		t.Fatalf("jobs = %d %v", n, err)
	}
	if _, err := db.Exec(`UPDATE processing_jobs SET state = 'running', claimed_at = now(), started_at = now() WHERE stage = $1`, Stage); err != nil {
		t.Fatal(err)
	}
	if code, _ := w.do(t, "admin", "POST", base, map[string]any{"items": []any{map[string]any{"category": "notes"}}}); code != http.StatusAccepted {
		t.Fatal(code)
	}
	var rerun bool
	if err := db.QueryRow(`SELECT rerun_requested FROM processing_jobs WHERE stage = $1`, Stage).Scan(&rerun); err != nil || !rerun {
		t.Errorf("rerun_requested = %v %v", rerun, err)
	}
}

// On SQLite the stand-in for processing_jobs_enqueue keeps the same rule.
func TestTheSQLiteEnqueue(t *testing.T) {
	db := sqliteDB(t)
	if _, err := db.Exec(`CREATE TABLE processing_jobs (id INTEGER PRIMARY KEY AUTOINCREMENT, subject_kind TEXT NOT NULL,
		subject_id TEXT, stage TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'pending', priority INTEGER NOT NULL DEFAULT 100,
		max_attempts INTEGER NOT NULL DEFAULT 3, reasons TEXT NOT NULL DEFAULT '[]', rerun_requested INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	run := func() {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := enqueueSQLite(ctx, tx); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	run()
	run()
	var n, rerun int
	if err := db.QueryRow(`SELECT count(*), max(rerun_requested) FROM processing_jobs`).Scan(&n, &rerun); err != nil || n != 1 || rerun != 0 {
		t.Fatalf("pending twice: %d jobs, rerun %d, %v", n, rerun, err)
	}
	if _, err := db.Exec(`UPDATE processing_jobs SET state = 'running'`); err != nil {
		t.Fatal(err)
	}
	run()
	if err := db.QueryRow(`SELECT count(*), max(rerun_requested) FROM processing_jobs`).Scan(&n, &rerun); err != nil || n != 1 || rerun != 1 {
		t.Fatalf("while running: %d jobs, rerun %d, %v", n, rerun, err)
	}
}
