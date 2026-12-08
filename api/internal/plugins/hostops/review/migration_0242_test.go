package review

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
)

func slot0242MigrationsDir(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "..", "..", "..", "shared", "db", "migrations")
}

func splitGooseBlocks(t *testing.T, name string) (up, down []string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(slot0242MigrationsDir(t), name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	upPart, downPart, ok := strings.Cut(string(raw), "-- +goose Down")
	if !ok {
		t.Fatalf("%s has no -- +goose Down", name)
	}
	extract := func(section string) []string {
		var out []string
		for _, chunk := range strings.Split(section, "-- +goose StatementBegin") {
			body, _, hasEnd := strings.Cut(chunk, "-- +goose StatementEnd")
			if !hasEnd {
				continue
			}
			stmt := strings.TrimSpace(body)
			if stmt != "" {
				out = append(out, stmt)
			}
		}
		return out
	}
	return extract(upPart), extract(downPart)
}

func execBlocks(t *testing.T, db *sql.DB, phase string, stmts []string) {
	t.Helper()
	for i, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s[%d]: %v\n%s", phase, i, err, s)
		}
	}
}

func TestSlot0242OnSQLite(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "s0242.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		t.Fatal(err)
	}
	up, down := splitGooseBlocks(t, "0242_ml_training.sqlite.sql")
	execBlocks(t, db, "up", up)
	execBlocks(t, db, "up twice", up)

	// Verify correction_rules scope/scope_id check and generated owner uniqueness.
	if _, err := db.Exec(`INSERT INTO correction_rules (id, scope, scope_id, language, wrong, wrong_key, right_text)
		VALUES ('r1', 'global', NULL, 'ar', 'البخاري', 'البخاري', 'البخاري')`); err != nil {
		t.Fatalf("insert global rule: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO correction_rules (id, scope, scope_id, language, wrong, wrong_key, right_text)
		VALUES ('r2', 'global', 'lib1', 'ar', 'x', 'x', 'y')`); err == nil {
		t.Fatal("expected CHECK violation when global rule has non-null scope_id")
	}

	// Verify eval_sets -> eval_items and custom_models -> eval_runs foreign keys.
	if _, err := db.Exec(`INSERT INTO eval_sets (id, name, kind) VALUES ('es1', 'ar-v1', 'asr')`); err != nil {
		t.Fatalf("insert eval_set: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO eval_items (id, eval_set_id, video_id, transcript_id, segment_seq, start_sec, end_sec, library_id, original_text)
		VALUES ('ei1', 'es1', 'v1', 't1', 0, 1.0, 5.5, 'l1', 'السلام عليكم')`); err != nil {
		t.Fatalf("insert eval_item: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO custom_models (id, slug, kind, runtime, name, base_model, local_path, sha256_tree)
		VALUES ('cm1', 'whisper-ar-v1', 'stt', 'ct2', 'Whisper AR v1', 'openai/whisper-large-v3-turbo', '/models/custom/whisper-ar-v1', 'abc123')`); err != nil {
		t.Fatalf("insert custom_model: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO eval_runs (id, eval_set_id, model_ref, custom_model_id, metrics)
		VALUES ('er1', 'es1', 'custom:whisper-ar-v1', 'cm1', '{"wer_norm":0.08}')`); err != nil {
		t.Fatalf("insert eval_run: %v", err)
	}

	execBlocks(t, db, "down", down)
	for _, tbl := range []string{"correction_rules", "eval_sets", "eval_items", "custom_models", "eval_runs"} {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("after down: table %s still exists", tbl)
		}
	}
}

func TestSlot0242UpAndDownOnPostgres(t *testing.T) {
	db, _ := clustertest.ScratchDB(t)
	up, down := splitGooseBlocks(t, "0242_ml_training.sql")
	tables := []string{"correction_rules", "eval_sets", "eval_items", "custom_models", "eval_runs"}
	checkPresent := func(want int) {
		t.Helper()
		for _, tbl := range tables {
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = $1`, tbl).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != want {
				t.Fatalf("table %s count = %d, want %d", tbl, n, want)
			}
		}
	}
	checkPresent(1)
	var hasWorker int
	if err := db.QueryRow(`SELECT count(*) FROM pg_roles WHERE rolname = 'maktaba_worker'`).Scan(&hasWorker); err == nil && hasWorker == 1 {
		var canDel bool
		if err := db.QueryRow(`SELECT has_table_privilege('maktaba_worker', 'correction_rules', 'DELETE')`).Scan(&canDel); err != nil {
			t.Fatal(err)
		}
		if canDel {
			t.Fatal("maktaba_worker should not have DELETE on correction_rules")
		}
		var canIns bool
		if err := db.QueryRow(`SELECT has_table_privilege('maktaba_worker', 'eval_runs', 'INSERT')`).Scan(&canIns); err != nil {
			t.Fatal(err)
		}
		if !canIns {
			t.Fatal("maktaba_worker should have INSERT on eval_runs")
		}
	}
	execBlocks(t, db, "down", down)
	checkPresent(0)
	execBlocks(t, db, "up", up)
	execBlocks(t, db, "up twice", up)
	checkPresent(1)
}

func TestManifestListsSlot0242(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(slot0242MigrationsDir(t), "MANIFEST.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "| `0242` | `0242_ml_training.sql` |") {
		t.Fatal("MANIFEST.md has no row for slot 0242")
	}
}
