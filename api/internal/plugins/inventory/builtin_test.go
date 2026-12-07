package inventory

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const thirdParty = "vendor.thirdparty"

// builtinOf is the built-in category id of a data answer.
func builtinOf(out map[string]any, id string) map[string]any {
	list, _ := out["builtin"].([]any)
	for _, x := range list {
		if b, _ := x.(map[string]any); b["id"] == id {
			return b
		}
	}
	return nil
}

func exec(t *testing.T, w *world, q string, args ...any) {
	t.Helper()
	if _, err := w.db.Exec(q, args...); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

// videoRow adds a video with this poster path and answers its id.
func videoRow(t *testing.T, w *world, sqlite bool, poster string) string {
	t.Helper()
	id := uuid.NewString()
	if sqlite {
		exec(t, w, `INSERT INTO videos (id, poster_path) VALUES ($1, $2)`, id, poster)
		return id
	}
	var lib string
	if err := w.db.QueryRow(`INSERT INTO libraries (name, roots) VALUES ($1, '{}') RETURNING id::text`, "L"+id).Scan(&lib); err != nil {
		t.Fatal(err)
	}
	hash := strings.ReplaceAll(id+uuid.NewString(), "-", "")[:64]
	exec(t, w, `INSERT INTO videos (id, library_id, content_hash, path, filename, size_bytes, mtime, title, duration_sec, poster_path)
		VALUES ($1, $2, $3, '/x/'||$3, 'a.mp4', 1, now(), 'T', 60, $4)`, id, lib, hash, poster)
	return id
}

// Epic 62 story 62.06 §2: every plugin's data page lists the built-in categories with what
// they hold: stored data by subject kind and key, files and their bytes (a file a live row
// uses apart), suggestions by status, writes by state, health, settings one by one with
// their values, and the grants.
func TestTheBuiltinCategoriesOfAnyPlugin(t *testing.T) {
	for name, db := range backends(t) {
		t.Run(name, func(t *testing.T) {
			sqlite := name == "sqlite"
			w := newWorld(t, db)
			w.svc.ArtifactsDir = t.TempDir()
			v1, v2 := uuid.NewString(), uuid.NewString()
			for _, r := range [][3]string{{"video", v1, "score"}, {"video", v2, "score"}, {"channel", v1, "tag"}} {
				exec(t, w, `INSERT INTO plugin_data (plugin_id, subject_kind, subject_id, key, value, bytes, updated_at)
					VALUES ($1, $2, $3, $4, '1', 10, '2026-12-01T00:00:00Z')`, thirdParty, r[0], r[1], r[2])
			}
			for _, st := range []string{"open", "open", "accepted"} {
				exec(t, w, `INSERT INTO plugin_suggestions (plugin_id, version, subject_kind, subject_id, field, value, status)
					VALUES ($1, '1.0.0', 'video', $2, 'title', '"T"', $3)`, thirdParty, v1, st)
			}
			exec(t, w, `INSERT INTO plugin_writes (plugin_id, version, target, subject_id, field, before, after, reverted_at)
				VALUES ($1, '1.0.0', 'videos', $2, 'description', '"a"', '"b"', '2026-12-02T00:00:00Z')`, thirdParty, v1)
			exec(t, w, `INSERT INTO plugin_health (plugin_id) VALUES ($1)`, thirdParty)
			exec(t, w, `INSERT INTO app_settings (key, value) VALUES ($1, $2)`, "plugins."+thirdParty, `{"b":"x","a":1}`)
			if sqlite {
				exec(t, w, `INSERT INTO plugin_grants (plugin_id, capabilities, libraries) VALUES ($1, '["read.videos"]', '[]')`, thirdParty)
			} else {
				exec(t, w, `INSERT INTO plugin_grants (plugin_id, capabilities) VALUES ($1, '{read.videos}')`, thirdParty)
			}
			// files: one a live video row uses as its poster, one no row uses
			video := videoRow(t, w, sqlite, "")
			dir := filepath.Join(w.svc.ArtifactsDir, thirdParty, video)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			poster, extra := filepath.Join(dir, "poster.jpg"), filepath.Join(dir, "extra.srt")
			for p, size := range map[string]int{poster: 7, extra: 5} {
				if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			exec(t, w, `UPDATE videos SET poster_path = $1 WHERE id = $2`, poster, video)

			code, out := w.do(t, "admin", "GET", "/api/plugins/"+thirdParty+"/data", nil)
			if code != http.StatusOK || out["state"] != "absent" {
				t.Fatalf("GET = %d %v", code, out)
			}
			var ids []string
			for _, x := range out["builtin"].([]any) {
				ids = append(ids, x.(map[string]any)["id"].(string))
			}
			if !slices.Equal(ids, BuiltinOrder) {
				t.Fatalf("builtin ids = %v", ids)
			}

			sd := builtinOf(out, StoredData)
			var groups []string
			for _, g := range sd["groups"].([]any) {
				groups = append(groups, g.(map[string]any)["group"].(string))
			}
			if sd["rows"] != float64(3) || sd["bytes"] != float64(30) || sd["deletable"] != true || len(sd["examples"].([]any)) != 3 ||
				!slices.Equal(groups, []string{"kind:channel", "kind:video", "key:channel:tag", "key:video:score"}) {
				t.Errorf("stored data = %v (groups %v)", sd, groups)
			}

			fl := builtinOf(out, Files)
			used := fl["used_files"].([]any)
			unused := fl["groups"].([]any)[0].(map[string]any)
			if fl["rows"] != float64(2) || fl["bytes"] != float64(12) || len(used) != 1 ||
				used[0].(map[string]any)["path"] != video+"/poster.jpg" || used[0].(map[string]any)["target"] != "videos" ||
				unused["group"] != GroupUnused || unused["rows"] != float64(1) || unused["bytes"] != float64(5) || fl["deletable"] != true {
				t.Errorf("files = %v", fl)
			}

			sg := builtinOf(out, Suggestions)
			g := sg["groups"].([]any)
			if sg["rows"] != float64(3) || g[0].(map[string]any)["rows"] != float64(2) || g[1].(map[string]any)["rows"] != float64(1) {
				t.Errorf("suggestions = %v", sg)
			}

			wr := builtinOf(out, Writes)
			if c := wr["writes"].(map[string]any); c["undone"] != float64(1) || c["revertible"] != float64(0) || wr["deletable"] != true {
				t.Errorf("writes = %v", wr)
			}

			if h := builtinOf(out, Health); h["rows"] != float64(1) || h["deletable"] != true {
				t.Errorf("health = %v", h)
			}

			st := builtinOf(out, Settings)
			ss := st["settings"].([]any)
			if st["rows"] != float64(2) || len(ss) != 2 || ss[0].(map[string]any)["name"] != "a" ||
				ss[0].(map[string]any)["value"] != float64(1) || ss[1].(map[string]any)["value"] != "x" ||
				ss[0].(map[string]any)["key"] != "plugins."+thirdParty {
				t.Errorf("settings = %v", st)
			}

			gr := builtinOf(out, Grants)
			if gv := gr["grants"].(map[string]any); gr["rows"] != float64(1) || gr["deletable"] != true ||
				len(gv["capabilities"].([]any)) != 1 || gv["capabilities"].([]any)[0] != "read.videos" {
				t.Errorf("grants = %v", gr)
			}

			// removed with data: listed as kept; installed again: not, and its grants stay
			_, kept := w.do(t, "admin", "GET", "/api/plugins/data-kept", nil)
			if ps := kept["plugins"].([]any); len(ps) != 1 || ps[0].(map[string]any)["id"] != thirdParty {
				t.Errorf("kept = %v", kept)
			}
			exec(t, w, `INSERT INTO plugin_installs (plugin_id, version, digest, path, manifest) VALUES ($1, '1.0.0', 'd', '/p', '{}')`, thirdParty)
			_, kept = w.do(t, "admin", "GET", "/api/plugins/data-kept", nil)
			if ps := kept["plugins"].([]any); len(ps) != 0 {
				t.Errorf("kept while installed = %v", kept)
			}
			_, out = w.do(t, "admin", "GET", "/api/plugins/"+thirdParty+"/data", nil)
			if gr := builtinOf(out, Grants); gr["deletable"] != false || gr["note"] != "installed" {
				t.Errorf("grants while installed = %v", gr)
			}
			base := "/api/plugins/" + thirdParty + "/data/deletions"
			if code, got := w.do(t, "admin", "POST", base, map[string]any{"items": []any{map[string]any{"category": Grants}}}); code != http.StatusUnprocessableEntity {
				t.Errorf("delete the grants of an installed plugin = %d %v", code, got)
			}
			// a removal sets the want to absent and keeps the plugin_installs row: removed
			if sqlite {
				exec(t, w, `INSERT INTO components (id, want) VALUES ($1, 'absent')`, "plugin."+thirdParty)
			} else {
				exec(t, w, `INSERT INTO components (id, want, updated_by) VALUES ($1, 'absent', 'test')`, "plugin."+thirdParty)
			}
			_, kept = w.do(t, "admin", "GET", "/api/plugins/data-kept", nil)
			if ps := kept["plugins"].([]any); len(ps) != 1 {
				t.Errorf("kept once removed = %v", kept)
			}
			_, out = w.do(t, "admin", "GET", "/api/plugins/"+thirdParty+"/data", nil)
			if gr := builtinOf(out, Grants); out["state"] != "absent" || gr["deletable"] != true {
				t.Errorf("grants once removed = %v (state %v)", gr, out["state"])
			}
		})
	}
}

// A deletion names a built-in category whole or one of its groups; any other group is
// refused before anything is written.
func TestABuiltinDeletionNamesAKnownGroup(t *testing.T) {
	for name, db := range backends(t) {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, db)
			base := "/api/plugins/" + thirdParty + "/data/deletions"
			for _, bad := range []map[string]any{
				{"category": StoredData, "group": "kind:Bad Kind"},
				{"category": StoredData, "group": "key:video"},
				{"category": Suggestions, "group": "accepted"},
				{"category": Writes, "group": WriteRevertible},
				{"category": Files, "group": "used"},
				{"category": Health, "group": "plugin_health"},
				{"category": Settings, "group": "plugins." + thirdParty},
			} {
				if code, got := w.do(t, "admin", "POST", base, map[string]any{"items": []any{bad}}); code != http.StatusUnprocessableEntity {
					t.Errorf("POST %v = %d %v", bad, code, got)
				}
			}
			if w.enqueued.Load() != 0 {
				t.Fatalf("a refused deletion was enqueued")
			}
			for _, good := range []map[string]any{
				{"category": StoredData, "group": "key:video:score"},
				{"category": Writes, "group": GroupChanged},
				{"category": Files, "group": GroupUnused},
				{"category": Settings},
			} {
				code, got := w.do(t, "admin", "POST", base, map[string]any{"items": []any{good}})
				if code != http.StatusAccepted {
					t.Fatalf("POST %v = %d %v", good, code, got)
				}
				_, _ = w.do(t, "admin", "POST", base+"/"+got["deletion_id"].(string)+"/cancel", nil)
			}
		})
	}
}
