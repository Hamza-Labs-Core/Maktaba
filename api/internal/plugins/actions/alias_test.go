package actions

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
)

// mountAliases adds old routes of the test plugin's actions to the world's router.
func (w *world) mountAliases() {
	video := func(r *http.Request) (map[string]any, *httperror.Error) {
		return map[string]any{"video": r.URL.Query().Get("video")}, nil
	}
	w.r.Get("/old/touch", w.door.Alias(Alias{Plugin: pluginID, Action: "video.touch", Input: video}))
	w.r.Post("/old/touch", w.door.Alias(Alias{Plugin: pluginID, Action: "video.touch", Input: video, Status: http.StatusCreated}))
	w.r.Post("/old/upload", w.door.Alias(Alias{Plugin: pluginID, Action: "upload.read", Upload: true}))
	w.r.Get("/old/export", w.door.Alias(Alias{Plugin: pluginID, Action: "export.words", File: true}))
	w.r.Post("/old/problem", w.door.Alias(Alias{Plugin: pluginID, Action: "problem"}))
	w.r.Get("/old/admin", w.door.Alias(Alias{Plugin: pluginID, Action: "studio.reset"}))
}

// Story 62.08: an old route is its action: the same checks in the same order (signed in,
// the plugin on, the role, the libraries), the op's own answer with the old status, and the
// op's problems as they were.
func TestAnAliasIsItsAction(t *testing.T) {
	w := newWorld(t)
	w.mountAliases()
	get := func(as, path string) (int, map[string]any) {
		got, out, _ := w.do(t, as, http.MethodGet, path, nil, "")
		return got, out
	}
	if got, _ := get("", "/old/touch?video="+videoA); got != http.StatusUnauthorized {
		t.Fatalf("no session: %d", got)
	}
	if got, out := get("viewer", "/old/touch?video="+videoA); got != http.StatusForbidden || code(out) != CodeForbidden {
		t.Fatalf("a viewer: %d %v", got, out)
	}
	if got, out := get("outside", "/old/touch?video="+videoA); got != http.StatusForbidden || code(out) != CodeLibrary {
		t.Fatalf("another library's reviewer: %d %v", got, out)
	}
	if got, out := get("reviewer", "/old/touch?video="+videoA); got != http.StatusOK || out["ok"] != true {
		t.Fatalf("the library's reviewer: %d %v (the op's result, not wrapped)", got, out)
	}
	if got, _, _ := w.do(t, "reviewer", http.MethodPost, "/old/touch?video="+videoA, nil, ""); got != http.StatusCreated {
		t.Fatalf("the old status: %d", got)
	}
	if got, out := get("reviewer", "/old/admin"); got != http.StatusForbidden || code(out) != CodeForbidden {
		t.Fatalf("an admin's action: %d %v", got, out)
	}
	got, out, _ := w.do(t, "reviewer", http.MethodPost, "/old/problem", nil, "")
	if got != http.StatusBadRequest || code(out) != "text_required" {
		t.Fatalf("the op's own problem: %d %v", got, out)
	}
	// the body is the upload the op reads
	if got, out, _ := w.do(t, "reviewer", http.MethodPost, "/old/upload", strings.NewReader("term,kind\n"), "text/csv"); got != http.StatusOK || out["bytes"] != float64(10) {
		t.Fatalf("upload: %d %v", got, out)
	}
	// the op's file is streamed as the old route did
	_, _, rec := w.do(t, "reviewer", http.MethodGet, "/old/export", nil, "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/csv" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "words.csv") || !strings.HasPrefix(rec.Body.String(), "before,after") {
		t.Fatalf("export: %d %v %q", rec.Code, rec.Header(), rec.Body.String())
	}
	// the plugin off: 409, even to an admin
	w.door.Caps = capsWith(false)
	if got, out := get("admin", "/old/touch?video="+videoA); got != http.StatusConflict || code(out) != CodeOff {
		t.Fatalf("off: %d %v", got, out)
	}
}

// Story 62.08 (README §8.5): on a SQLite home a postgres screen is not listed and answers
// 409 plugin_action_needs_postgres, as a postgres action does; a fix button shows only
// where fix.start can run.
func TestPostgresOnlyOnASQLiteHome(t *testing.T) {
	fp := fixture(t)
	fp.Trusted.Actions = append(fp.Trusted.Actions,
		firstparty.Action{Name: "similar.search", Kind: "host", Op: "test.touch", Role: RoleReviewer, Input: "actions/video.json", DB: DBPostgres})
	w := newWorld(t, fp)
	sqlite := true
	w.door.SQLite = func() bool { return sqlite }

	listed := func() map[string]bool {
		_, out, _ := w.do(t, "reviewer", http.MethodGet, "/api/plugin-screens", nil, "")
		ids := map[string]bool{}
		for _, s := range out["screens"].([]any) {
			ids[s.(map[string]any)["id"].(string)] = true
		}
		return ids
	}
	if ids := listed(); ids["similar"] || !ids["queue"] {
		t.Fatalf("listed on SQLite: %v", ids)
	}
	if got, out, _ := w.do(t, "reviewer", http.MethodGet, "/api/plugins/"+pluginID+"/screens/similar", nil, ""); got != http.StatusConflict || code(out) != CodeNeedsPostgres {
		t.Fatalf("a postgres screen: %d %v", got, out)
	}
	if got, out := w.act(t, "reviewer", "similar.search", map[string]any{"video": videoA}); got != http.StatusConflict || code(out) != CodeNeedsPostgres {
		t.Fatalf("a postgres action: %d %v", got, out)
	}
	fixButtons := func(w *world) int {
		_, _, rec := w.do(t, "reviewer", http.MethodGet, "/api/plugins/"+pluginID+"/screens/queue", nil, "")
		var out struct {
			Document struct {
				Blocks []struct {
					Buttons []map[string]any `json:"buttons"`
				} `json:"blocks"`
			} `json:"document"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, b := range out.Document.Blocks {
			for _, x := range b.Buttons {
				if _, ok := x["fix"]; ok {
					n++
				}
			}
		}
		return n
	}
	// no fix.start yet (story 62.09): no fix button, on any home
	sqlite = false
	if n := fixButtons(w); n != 0 {
		t.Fatalf("a fix button without fix.start: %d", n)
	}
	if ids := listed(); !ids["similar"] {
		t.Fatalf("listed on Postgres: %v", ids)
	}
	withFix := fixture(t)
	withFix.Trusted.Actions = append(withFix.Trusted.Actions,
		firstparty.Action{Name: FixStart, Kind: "host", Op: "test.touch", Role: RoleReviewer, Input: "actions/video.json", DB: DBPostgres})
	w2 := newWorld(t, withFix)
	w2.door.SQLite = func() bool { return sqlite }
	if n := fixButtons(w2); n != 1 {
		t.Fatalf("Postgres with fix.start: %d fix buttons", n)
	}
	sqlite = true
	if n := fixButtons(w2); n != 0 {
		t.Fatalf("SQLite: %d fix buttons", n)
	}
}

// The home's database is found out from its driver (store.IsSQLite): no database is not
// a SQLite one.
func TestSQLiteIsTheDriver(t *testing.T) {
	if (&Door{}).sqlite() {
		t.Fatal("no database is not SQLite")
	}
}
