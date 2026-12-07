package plugins

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	svc "github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/inventory"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
)

// snapshot is the schema (every column, index, constraint, trigger and plugin role, and
// goose's version) and every table's row count.
func snapshot(t *testing.T, db *sql.DB) (string, map[string]int64) {
	t.Helper()
	var schema string
	if err := db.QueryRow(`SELECT concat_ws(E'\n',
		(SELECT string_agg(table_schema||'.'||table_name||'.'||column_name||' '||data_type||' '||is_nullable||' '||COALESCE(column_default, ''), E'\n'
			ORDER BY table_schema, table_name, column_name) FROM information_schema.columns
			WHERE table_schema NOT IN ('pg_catalog', 'information_schema')),
		(SELECT string_agg(indexdef, E'\n' ORDER BY indexdef) FROM pg_indexes WHERE schemaname NOT IN ('pg_catalog', 'information_schema')),
		(SELECT string_agg(conrelid::regclass::text||' '||pg_get_constraintdef(oid), E'\n' ORDER BY 1) FROM pg_constraint
			WHERE connamespace = 'public'::regnamespace),
		(SELECT string_agg(tgrelid::regclass::text||' '||tgname, E'\n' ORDER BY 1) FROM pg_trigger WHERE NOT tgisinternal),
		(SELECT string_agg(rolname, ',' ORDER BY rolname) FROM pg_roles WHERE rolname LIKE 'maktaba_plugin%'),
		(SELECT max(version_id)::text FROM goose_db_version))`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT table_schema||'.'||table_name,
		(xpath('/row/c/text()', query_to_xml(format('SELECT count(*) AS c FROM %I.%I', table_schema, table_name), false, true, '')))[1]::text::bigint
		FROM information_schema.tables WHERE table_type = 'BASE TABLE' AND table_schema NOT IN ('pg_catalog', 'information_schema')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	counts := map[string]int64{}
	for rows.Next() {
		var name string
		var n int64
		if err := rows.Scan(&name, &n); err != nil {
			t.Fatal(err)
		}
		counts[name] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return schema, counts
}

// Story 62.06 §4 (acceptance): removing a plugin runs no migration and deletes nothing:
// the schema is the same after, every table keeps its rows (the audit log only gains the
// removal's), the plugin's files stay, and its component's want is absent.
func TestRemovalRunsNoMigrationAndDeletesNothing(t *testing.T) {
	f := newLC(t)
	ctx := context.Background()
	f.allowUnreviewed(t)
	if _, err := f.l.Install(ctx, InstallRequest{ConfirmName: "Lifecycle",
		Package: bytes.NewReader(lcManifest("1.0.0", nil, []string{"metadata.write"}, 1))}, admin); err != nil {
		t.Fatal(err)
	}
	v := f.video(t, "from the plugin")
	f.write(t, "videos", v, "description", "mine", "from the plugin")
	for _, q := range []string{
		`INSERT INTO plugin_data (plugin_id, subject_kind, subject_id, key, value, bytes) VALUES ($1, 'video', '` + v + `', 'score', '1', 1)`,
		`INSERT INTO plugin_suggestions (plugin_id, version, subject_kind, subject_id, field, value) VALUES ($1, '1.0.0', 'video', '` + v + `', 'title', '"T"')`,
		`INSERT INTO plugin_health (plugin_id) VALUES ($1) ON CONFLICT DO NOTHING`,
		`INSERT INTO app_settings (key, value) VALUES ('plugins.' || $1, '{"a":1}')`,
	} {
		if _, err := f.db.Exec(q, lcPlugin); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	art := filepath.Join(f.l.ArtifactsDir, lcPlugin, v)
	if err := os.MkdirAll(art, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(art, "panel.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := inventory.Installed(ctx, f.db, lcPlugin); err != nil || !ok {
		t.Fatalf("installed: %v %v", ok, err)
	}
	schema, before := snapshot(t, f.db)

	cid := components.PluginPrefix + lcPlugin
	if _, err := f.l.Components.Apply(ctx, svc.Request{Changes: []svc.Change{{ID: cid, Want: components.WantAbsent}}}, admin); err != nil {
		t.Fatal(err)
	}

	schemaAfter, after := snapshot(t, f.db)
	if schemaAfter != schema {
		t.Fatal("a removal changed the schema")
	}
	for table, n := range before {
		if table == "public.audit_log" {
			if after[table] < n {
				t.Errorf("a removal deleted audit rows: %d -> %d", n, after[table])
			}
			continue
		}
		if after[table] != n {
			t.Errorf("%s: %d rows before the removal, %d after", table, n, after[table])
		}
	}
	var want string
	if err := f.db.QueryRow(`SELECT want FROM components WHERE id = $1`, cid).Scan(&want); err != nil || want != components.WantAbsent {
		t.Fatalf("want %q %v", want, err)
	}
	if _, err := os.Stat(filepath.Join(art, "panel.json")); err != nil {
		t.Fatalf("a removal deleted the plugin's files: %v", err)
	}
	if ok, err := inventory.Installed(ctx, f.db, lcPlugin); err != nil || ok {
		t.Fatalf("removed, still installed: %v %v", ok, err)
	}
}
