package actions

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
)

func code(out map[string]any) string { s, _ := out["code"].(string); return s }

// Check 1: no session is 401, for every route.
func TestNoSessionIs401(t *testing.T) {
	w := newWorld(t)
	for _, c := range [][2]string{
		{http.MethodGet, "/api/plugin-screens"},
		{http.MethodGet, "/api/plugins/" + pluginID + "/screens/queue"},
		{http.MethodPost, "/api/plugins/" + pluginID + "/actions/flags.list"},
		{http.MethodPost, "/api/plugins/" + pluginID + "/uploads"},
		{http.MethodGet, "/api/plugins/" + pluginID + "/downloads/" + strings.Repeat("a", 64)},
	} {
		if got, out, _ := w.do(t, "", c[0], c[1], nil, ""); got != http.StatusUnauthorized || code(out) != "auth_required" {
			t.Errorf("%s %s: %d %v", c[0], c[1], got, out)
		}
	}
	if w.stmts.count() != 0 {
		t.Fatal("a statement ran")
	}
}

// Check 2 (AC1): with the plugin off every action answers 409 plugin_off naming
// component_off:review.words, before the role and the input are looked at, and nothing runs.
func TestPluginOffRefusesEveryActionAndRunsNothing(t *testing.T) {
	w := newWorld(t)
	w.door.Caps = capsWith(false)
	for _, a := range fixture(t).Trusted.Actions {
		for _, as := range []string{"admin", "reviewer", "viewer"} {
			got, out := w.act(t, as, a.Name, map[string]any{"bogus": true})
			if got != http.StatusConflict || code(out) != CodeOff || out["reason"] != "component_off:review.words" {
				t.Fatalf("%s as %s: %d %v", a.Name, as, got, out)
			}
		}
	}
	if w.stmts.count() != 0 || len(w.ran) != 0 {
		t.Fatalf("ran %d statements and ops %v", w.stmts.count(), w.ran)
	}
	// the uploads and the screen too (an admin still reads the screen, marked off)
	body, ct := csvForm(t, "text/csv", []byte("a,b\n"))
	if got, out, _ := w.do(t, "reviewer", http.MethodPost, "/api/plugins/"+pluginID+"/uploads", body, ct); got != http.StatusConflict || code(out) != CodeOff {
		t.Fatalf("upload: %d %v", got, out)
	}
	if got, out, _ := w.do(t, "reviewer", http.MethodGet, "/api/plugins/"+pluginID+"/screens/queue", nil, ""); got != http.StatusConflict || code(out) != CodeOff {
		t.Fatalf("screen: %d %v", got, out)
	}
	if got, out, _ := w.do(t, "admin", http.MethodGet, "/api/plugins/"+pluginID+"/screens/queue", nil, ""); got != http.StatusOK || out["state"] != "off" {
		t.Fatalf("admin's screen: %d %v", got, out)
	}
}

// Check 3: the role, with every principal.
func TestRoles(t *testing.T) {
	w := newWorld(t)
	for _, c := range []struct {
		as, action string
		want       int
		code       string
	}{
		{"viewer", "flags.list", http.StatusForbidden, CodeForbidden},
		{"cloud", "flags.list", http.StatusForbidden, CodeForbidden},
		{"reviewer", "studio.reset", http.StatusForbidden, CodeForbidden},
		{"admin", "studio.reset", http.StatusOK, ""},
		{"reviewer", "flags.list", http.StatusOK, ""},
		{"admin", "flags.list", http.StatusOK, ""},
	} {
		got, out := w.act(t, c.as, c.action, map[string]any{"status": "open"})
		if got != c.want || code(out) != c.code {
			t.Errorf("%s by %s: %d %v", c.action, c.as, got, out)
		}
	}
	// with no rights source (no HasRight, no database), only admins review
	w.door.HasRight = nil
	if got, out := w.act(t, "reviewer", "flags.list", map[string]any{}); got != http.StatusForbidden || code(out) != CodeForbidden {
		t.Fatalf("no rights: %d %v", got, out)
	}
}

// Check 4: the input, against the action's schema; nothing runs.
func TestInputIsChecked(t *testing.T) {
	w := newWorld(t)
	for name, c := range map[string]struct {
		action string
		body   string
	}{
		"not an object":       {"flags.list", `[1]`},
		"not JSON":            {"flags.list", `{`},
		"a value not allowed": {"flags.list", `{"status": "gone"}`},
		"a field not allowed": {"flags.list", `{"cursor": "x"}`},
		"a missing field":     {"flags.resolve", `{"flag": "` + videoA + `"}`},
		"not a uuid":          {"flags.resolve", `{"flag": "x", "text": "a"}`},
		"too long":            {"flags.resolve", `{"flag": "` + videoA + `", "text": "` + strings.Repeat("ع", 201) + `"}`},
		"an op's own field":   {"video.touch", `{"video": "` + videoA + `", "extra": 1}`},
	} {
		got, out, _ := w.do(t, "admin", http.MethodPost, "/api/plugins/"+pluginID+"/actions/"+c.action, strings.NewReader(c.body), "application/json")
		if got != http.StatusUnprocessableEntity || code(out) != CodeInvalid {
			t.Errorf("%s: %d %v", name, got, out)
		}
	}
	big := `{"status": "open", "pad": "` + strings.Repeat("x", MaxBody) + `"}`
	if got, out, _ := w.do(t, "admin", http.MethodPost, "/api/plugins/"+pluginID+"/actions/flags.list", strings.NewReader(big), ""); got != http.StatusRequestEntityTooLarge || code(out) != CodeInvalid {
		t.Fatalf("64 KiB: %d %v", got, out)
	}
	if w.stmts.count() != 0 || len(w.ran) != 0 {
		t.Fatalf("ran %d statements and ops %v", w.stmts.count(), w.ran)
	}
	if got, out := w.act(t, "admin", "nope", nil); got != http.StatusNotFound || code(out) != CodeUnknown {
		t.Fatalf("unknown action: %d %v", got, out)
	}
	got, out, _ := w.do(t, "admin", http.MethodPost, "/api/plugins/tv.maktaba.none/actions/flags.list", nil, "")
	if got != http.StatusNotFound || code(out) != CodeUnknown {
		t.Fatalf("unknown plugin: %d %v", got, out)
	}
}

// Checks 5 and 6 for a statement: the session scope carries the person's libraries (nil for
// an admin), the arguments follow x-args, a read answers rows as objects, 200 a page.
func TestAStatementRunsWithTheSessionScope(t *testing.T) {
	w := newWorld(t)
	w.stmts.rows = 201
	got, out := w.act(t, "reviewer", "flags.list", map[string]any{"status": "open"})
	if got != http.StatusOK {
		t.Fatalf("%d %v", got, out)
	}
	res := out["result"].(map[string]any)
	rows := res["rows"].([]any)
	if len(rows) != PageRows || res["more"] != true {
		t.Fatalf("%d rows, more %v", len(rows), res["more"])
	}
	if row := rows[0].(map[string]any); row["id"] != videoA || row["original"] != "كلمة" {
		t.Fatalf("row %v", row)
	}
	sc, req := w.stmts.calls[0], w.stmts.reqs[0]
	if sc.Invocation != "session:"+reviewer || !sc.Session() || len(sc.Libraries) != 1 || sc.Libraries[0] != libA ||
		sc.PluginID != pluginID || sc.Version != "1.2.3" || sc.SubjectKind != "" || sc.LibraryID != "" {
		t.Fatalf("scope %+v", sc)
	}
	if req.Op != "fetch" || req.Limit != PageRows+1 || len(req.Args) != 2 || string(req.Args[0]) != `"open"` || string(req.Args[1]) != "null" {
		t.Fatalf("request %+v", req)
	}
	if _, out := w.act(t, "admin", "flags.list", map[string]any{}); out["result"] == nil || w.stmts.calls[1].Libraries != nil {
		t.Fatalf("an admin's scope: %+v %v", w.stmts.calls[1], out)
	}
	// a reviewer who may change no library still runs it, over none (an empty set, never
	// nil, which would be every library)
	w.door.Writable = func(context.Context, string) ([]string, error) { return nil, nil }
	if got, _ := w.act(t, "reviewer", "flags.list", map[string]any{}); got != http.StatusOK {
		t.Fatalf("no libraries: %d", got)
	}
	if l := w.stmts.calls[2].Libraries; l == nil || len(l) != 0 {
		t.Fatalf("no libraries: %#v", l)
	}
}

// Check 5 for a host op: its libraries are resolved on the server; a reviewer may touch only
// their own; an op with none is an admin's.
func TestAHostOpsLibrariesAreChecked(t *testing.T) {
	w := newWorld(t)
	if got, out := w.act(t, "reviewer", "video.touch", map[string]any{"video": videoB}); got != http.StatusForbidden || code(out) != CodeLibrary {
		t.Fatalf("B's video: %d %v", got, out)
	}
	if got, out := w.act(t, "outside", "video.touch", map[string]any{"video": videoA}); got != http.StatusForbidden || code(out) != CodeLibrary {
		t.Fatalf("A's video by B's reviewer: %d %v", got, out)
	}
	if got, out := w.act(t, "reviewer", "video.admin", map[string]any{"video": videoA}); got != http.StatusForbidden || code(out) != CodeForbidden {
		t.Fatalf("an op with no libraries: %d %v", got, out)
	}
	if len(w.ran) != 0 {
		t.Fatalf("ran %v", w.ran)
	}
	got, out := w.act(t, "reviewer", "video.touch", map[string]any{"video": videoA})
	if got != http.StatusOK || out["undo_args"].(map[string]any)["video"] != videoA {
		t.Fatalf("A's video: %d %v", got, out)
	}
	if got, _ := w.act(t, "admin", "video.touch", map[string]any{"video": videoB}); got != http.StatusOK {
		t.Fatalf("an admin: %d", got)
	}
	if got, _ := w.act(t, "admin", "video.admin", map[string]any{"video": videoB}); got != http.StatusOK {
		t.Fatalf("an admin's op: %d", got)
	}
	if strings.Join(w.ran, "|") != "touch "+videoA+" by "+reviewer+"|touch "+videoB+" by "+adminID+"|admin" {
		t.Fatalf("ran %v", w.ran)
	}
	if got, out := w.act(t, "admin", "refused", nil); got != http.StatusConflict || code(out) != CodeInvalid {
		t.Fatalf("an op's refusal: %d %v", got, out)
	}
}

// Limits: 20 actions a second per person, a burst of 40.
func TestActionsAreRateLimited(t *testing.T) {
	w := newWorld(t)
	for i := 0; i < Burst; i++ {
		if got, out := w.act(t, "reviewer", "flags.list", map[string]any{}); got != http.StatusOK {
			t.Fatalf("call %d: %d %v", i, got, out)
		}
	}
	got, out, rec := w.do(t, "reviewer", http.MethodPost, "/api/plugins/"+pluginID+"/actions/flags.list", nil, "")
	if got != http.StatusTooManyRequests || code(out) != "rate_limited" || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("the 41st: %d %v", got, out)
	}
	// another person is not held back, and a second later there is room again
	if got, _ := w.act(t, "admin", "flags.list", map[string]any{}); got != http.StatusOK {
		t.Fatalf("another person: %d", got)
	}
	w.now = w.now.Add(time.Second)
	if got, _ := w.act(t, "reviewer", "flags.list", map[string]any{}); got != http.StatusOK {
		t.Fatalf("a second later: %d", got)
	}
}

// An answer larger than 1 MiB is refused.
func TestAnAnswerOver1MiBIsRefused(t *testing.T) {
	fp := fixture(t)
	fp.Trusted.Actions = append(fp.Trusted.Actions, firstparty.Action{Name: "big", Kind: "host", Op: "test.big",
		Role: RoleReviewer, Input: "actions/any.json"})
	w := newWorld(t, fp)
	w.door.Ops["test.big"] = hostops.Op{Libraries: w.door.Ops["test.export"].Libraries,
		Run: func(context.Context, *hostops.Caller, any) (any, any, error) {
			return strings.Repeat("x", MaxAnswer), nil, nil
		}}
	if got, out := w.act(t, "reviewer", "big", nil); got != http.StatusRequestEntityTooLarge || code(out) != "answer_too_large" {
		t.Fatalf("%d %v", got, out)
	}
}

// Uploads (AC5): 8 MiB of text/csv for the uploader's next action, once; a larger file, another
// type, another person's upload_id are refused.
func TestUploads(t *testing.T) {
	w := newWorld(t)
	post := func(as, ct string, body []byte) (int, map[string]any) {
		form, fct := csvForm(t, ct, body)
		got, out, _ := w.do(t, as, http.MethodPost, "/api/plugins/"+pluginID+"/uploads", form, fct)
		return got, out
	}
	if got, out := post("reviewer", "text/csv", bytes.Repeat([]byte("a"), 9<<20)); got != http.StatusUnprocessableEntity || code(out) != CodeUploadInvalid {
		t.Fatalf("9 MiB: %d %v", got, out)
	}
	if got, out := post("reviewer", "application/pdf", []byte("%PDF")); got != http.StatusUnprocessableEntity || code(out) != CodeUploadInvalid {
		t.Fatalf("a pdf: %d %v", got, out)
	}
	if got, out := post("viewer", "text/csv", []byte("a")); got != http.StatusForbidden || code(out) != CodeForbidden {
		t.Fatalf("a viewer: %d %v", got, out)
	}
	got, out := post("reviewer", "text/csv", []byte("before,after\nا,ب\n"))
	id, _ := out["upload_id"].(string)
	if got != http.StatusOK || !idRe.MatchString(id) {
		t.Fatalf("upload: %d %v", got, out)
	}
	// another person's next action cannot read it
	if got, out := w.act(t, "outside", "upload.read", map[string]any{"upload_id": id}); got != http.StatusUnprocessableEntity || code(out) != CodeUploadInvalid {
		t.Fatalf("another person: %d %v", got, out)
	}
	if got, out := w.act(t, "reviewer", "upload.read", map[string]any{"upload_id": id}); got != http.StatusOK || out["result"].(map[string]any)["bytes"] != float64(len("before,after\nا,ب\n")) {
		t.Fatalf("the uploader: %d %v", got, out)
	}
	if got, out := w.act(t, "reviewer", "upload.read", map[string]any{"upload_id": id}); got != http.StatusUnprocessableEntity || code(out) != CodeUploadInvalid {
		t.Fatalf("read twice: %d %v", got, out)
	}
	// ten minutes on, an upload is gone
	_, out = post("reviewer", "text/csv", []byte("a,b\n"))
	id = out["upload_id"].(string)
	w.now = w.now.Add(UploadTTL + time.Second)
	if got, out := w.act(t, "reviewer", "upload.read", map[string]any{"upload_id": id}); got != http.StatusUnprocessableEntity || code(out) != CodeUploadInvalid {
		t.Fatalf("expired: %d %v", got, out)
	}
	w.door.DataDir = ""
	if got, _ := post("reviewer", "text/csv", []byte("a")); got != http.StatusServiceUnavailable {
		t.Fatalf("no data directory: %d", got)
	}
}

// Downloads (AC6): an op's file, for its person, once, within 5 minutes; 404 otherwise.
func TestDownloads(t *testing.T) {
	w := newWorld(t)
	url := func() string {
		got, out := w.act(t, "reviewer", "export.words", nil)
		if got != http.StatusOK {
			t.Fatalf("export: %d %v", got, out)
		}
		return out["result"].(map[string]any)["url"].(string)
	}
	u := url()
	if !strings.HasPrefix(u, "/api/plugins/"+pluginID+"/downloads/") {
		t.Fatalf("url %s", u)
	}
	if got, _, _ := w.do(t, "outside", http.MethodGet, u, nil, ""); got != http.StatusNotFound {
		t.Fatalf("another person: %d", got)
	}
	got, _, rec := w.do(t, "reviewer", http.MethodGet, u, nil, "")
	if got != http.StatusOK || rec.Body.String() != "before,after\nا,ب\n" || rec.Header().Get("Content-Type") != "text/csv" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "words.csv") {
		t.Fatalf("download: %d %q %v", got, rec.Body.String(), rec.Header())
	}
	if got, _, _ := w.do(t, "reviewer", http.MethodGet, u, nil, ""); got != http.StatusNotFound {
		t.Fatalf("used twice: %d", got)
	}
	u = url()
	w.now = w.now.Add(DownloadTTL + time.Second)
	if got, _, _ := w.do(t, "reviewer", http.MethodGet, u, nil, ""); got != http.StatusNotFound {
		t.Fatalf("after 5 minutes: %d", got)
	}
	if got, _, _ := w.do(t, "reviewer", http.MethodGet, "/api/plugins/"+pluginID+"/downloads/not-a-token", nil, ""); got != http.StatusNotFound {
		t.Fatalf("a bad token: %d", got)
	}
}

// The screens list: what each person may open; an admin also sees an off plugin's screens.
func TestTheScreensList(t *testing.T) {
	w := newWorld(t)
	ids := func(as string) string {
		got, out, _ := w.do(t, as, http.MethodGet, "/api/plugin-screens?lang=ar", nil, "")
		if got != http.StatusOK {
			t.Fatalf("%s: %d %v", as, got, out)
		}
		var l []string
		for _, s := range out["screens"].([]any) {
			m := s.(map[string]any)
			l = append(l, m["id"].(string)+":"+m["state"].(string))
			if nav, ok := m["nav"].(map[string]any); ok && nav["text"] != "المراجعة" {
				t.Fatalf("nav %v", nav)
			}
			if m["name"] != "فصول الصمت" {
				t.Fatalf("name %v", m["name"])
			}
		}
		return strings.Join(l, ",")
	}
	for as, want := range map[string]string{"admin": "queue:on,similar:on,studio:on", "reviewer": "queue:on,similar:on", "viewer": "", "cloud": ""} {
		if got := ids(as); got != want {
			t.Errorf("%s sees %q, want %q", as, got, want)
		}
	}
	w.door.Caps = capsWith(false)
	if got := ids("admin"); got != "queue:off,similar:off,studio:off" {
		t.Fatalf("admin, off: %s", got)
	}
	if got := ids("reviewer"); got != "" {
		t.Fatalf("reviewer, off: %s", got)
	}
}

// A screen of the review plugin itself is sent with the words of the values its blocks show
// (states, reasons, sources) and of its fields, which its document names no key for: without
// them the app has only the identifier to show.
func TestAScreensValuesHaveTheirWords(t *testing.T) {
	fp := firstparty.ByID("tv.maktaba.review")
	if fp == nil {
		t.Fatal("the bundle has no review plugin")
	}
	w := newWorld(t, fp)
	for _, l := range []string{"en", "ar"} {
		got, out, _ := w.do(t, "admin", http.MethodGet, "/api/plugins/"+fp.ID+"/screens/queue?lang="+l, nil, "")
		if got != http.StatusOK {
			t.Fatalf("%d %v", got, out)
		}
		words := out["strings"].(map[string]any)
		for _, k := range []string{"header.open", "badge.auto_apply", "kv.state.running", "reason.over_budget",
			"source.dictionary", "source.vocabulary", "verse.expected"} {
			if want := fp.Strings[l][k]; want == "" || words[k] != want {
				t.Errorf("%s %s: %v, want %q", l, k, words[k], want)
			}
		}
		// the words of another screen's keys stay out
		if _, ok := words["notice.runs"]; ok {
			t.Errorf("%s: another screen's words are sent", l)
		}
	}
}

// One screen: its document and the words of its keys in the person's language.
func TestAScreenWithItsWords(t *testing.T) {
	w := newWorld(t)
	got, out, _ := w.do(t, "reviewer", http.MethodGet, "/api/plugins/"+pluginID+"/screens/queue?lang=ar", nil, "")
	if got != http.StatusOK || out["dir"] != "rtl" || out["state"] != "on" {
		t.Fatalf("%d %v", got, out)
	}
	words := out["strings"].(map[string]any)
	if words["screen.queue.title"] == "" || words["confirm.resolve"] != "أتحفظ هذا التصحيح؟" {
		t.Fatalf("words %v", words)
	}
	if doc := out["document"].(map[string]any); doc["layout"] != "workbench" {
		t.Fatalf("document %v", doc)
	}
	// story 62.04: the plugin's name, and the undo and confirm of the actions the screen calls
	if out["name"] != "فصول الصمت" {
		t.Fatalf("name %v", out["name"])
	}
	acts := out["actions"].(map[string]any)
	if r, _ := acts["flags.resolve"].(map[string]any); r["undo"] != "flags.reopen" || r["confirm"] != "confirm.resolve" {
		t.Fatalf("actions %v", acts)
	}
	if _, ok := acts["flags.skip"]; ok {
		t.Fatalf("an action with neither: %v", acts)
	}
	// a screen with a fix button also learns what undoes fix.start (the dialog calls it)
	fp := fixture(t)
	fp.Trusted.Actions = append(fp.Trusted.Actions, firstparty.Action{Name: FixStart, Kind: "host", Op: "test.touch",
		Role: RoleReviewer, Input: "actions/any.json", DB: "any", Undo: "fix.undo_run"})
	if _, out, _ := newWorld(t, fp).do(t, "reviewer", http.MethodGet, "/api/plugins/"+pluginID+"/screens/queue", nil, ""); out["actions"].(map[string]any)[FixStart].(map[string]any)["undo"] != "fix.undo_run" {
		t.Fatalf("fix.start: %v", out["actions"])
	}
	if _, out, _ := newWorld(t, fp).do(t, "admin", http.MethodGet, "/api/plugins/"+pluginID+"/screens/similar", nil, ""); out["actions"].(map[string]any)[FixStart] != nil {
		t.Fatalf("a screen with no fix button: %v", out["actions"])
	}
	if got, out, _ := w.do(t, "reviewer", http.MethodGet, "/api/plugins/"+pluginID+"/screens/studio", nil, ""); got != http.StatusForbidden || code(out) != CodeForbidden {
		t.Fatalf("an admin's screen: %d %v", got, out)
	}
	if got, _, _ := w.do(t, "admin", http.MethodGet, "/api/plugins/"+pluginID+"/screens/studio", nil, ""); got != http.StatusOK {
		t.Fatalf("an admin: %d", got)
	}
	if got, _, _ := w.do(t, "admin", http.MethodGet, "/api/plugins/"+pluginID+"/screens/nope", nil, ""); got != http.StatusNotFound {
		t.Fatalf("no screen: %d", got)
	}
}

// The role matrix: every action of every embedded first-party plugin, and of the test
// plugin, as an admin, a reviewer in and out of scope, a viewer and no one.
func TestRoleMatrixOverEveryFirstPartyAction(t *testing.T) {
	embedded, err := firstparty.Plugins()
	if err != nil {
		t.Fatal(err)
	}
	fps := append([]*firstparty.FirstParty{fixture(t)}, embedded...)
	w := newWorld(t, fps...)
	w.door.Caps = nil // every plugin on
	n := 0
	for i, fp := range fps {
		if i > 0 && fp.ID == fps[0].ID {
			// the test plugin stands in for the review plugin (its own matrix is below)
			continue
		}
		for _, a := range fp.Trusted.Actions {
			n++
			for _, as := range []string{"", "viewer", "reviewer", "outside", "admin"} {
				w.now = w.now.Add(time.Minute) // the rate limit is not what is asked here
				body := `{}`
				if a.Op == "test.touch" || a.Op == "test.admin" {
					body = `{"video": "` + videoA + `"}`
				}
				got, out, _ := w.do(t, as, http.MethodPost, "/api/plugins/"+fp.ID+"/actions/"+a.Name, strings.NewReader(body), "")
				c := code(out)
				switch {
				case as == "":
					if got != http.StatusUnauthorized {
						t.Errorf("%s/%s, no session: %d", fp.ID, a.Name, got)
					}
				case as == "viewer" || as != "admin" && a.Role == RoleAdmin:
					if got != http.StatusForbidden || c != CodeForbidden {
						t.Errorf("%s/%s as %s: %d %v", fp.ID, a.Name, as, got, out)
					}
				case as == "admin":
					if got == http.StatusUnauthorized || got == http.StatusForbidden {
						t.Errorf("%s/%s as admin: %d %v", fp.ID, a.Name, got, out)
					}
				case a.Op == "test.touch" && as == "outside":
					if got != http.StatusForbidden || c != CodeLibrary {
						t.Errorf("%s/%s out of scope: %d %v", fp.ID, a.Name, got, out)
					}
				case a.Op == "test.admin":
					if got != http.StatusForbidden || c != CodeForbidden {
						t.Errorf("%s/%s, an admin's op, as %s: %d %v", fp.ID, a.Name, as, got, out)
					}
				default:
					if got == http.StatusUnauthorized || c == CodeForbidden || c == CodeLibrary {
						t.Errorf("%s/%s as %s: %d %v", fp.ID, a.Name, as, got, out)
					}
				}
			}
		}
	}
	if n < len(fixture(t).Trusted.Actions) {
		t.Fatalf("only %d actions", n)
	}
}

// The review plugin's own actions (story 62.08): each refuses no session, a viewer, and a
// reviewer for an admin's action, before its op runs.
func TestRoleMatrixOfTheReviewPlugin(t *testing.T) {
	embedded, err := firstparty.Plugins()
	if err != nil {
		t.Fatal(err)
	}
	var review *firstparty.FirstParty
	for _, fp := range embedded {
		if fp.ID == pluginID {
			review = fp
		}
	}
	if review == nil || len(review.Trusted.Actions) < 30 {
		t.Fatal("the bundle has no review actions")
	}
	w := newWorld(t, review)
	w.door.Caps = nil
	for _, a := range review.Trusted.Actions {
		if a.Kind != "host" || a.Op == "" {
			t.Errorf("%s: not a host op", a.Name)
		}
		for _, as := range []string{"", "viewer", "reviewer"} {
			if as == "reviewer" && a.Role != RoleAdmin {
				continue
			}
			w.now = w.now.Add(time.Minute)
			got, out, _ := w.do(t, as, http.MethodPost, "/api/plugins/"+pluginID+"/actions/"+a.Name, strings.NewReader(`{}`), "")
			want := http.StatusForbidden
			if as == "" {
				want = http.StatusUnauthorized
			}
			if got != want || (as != "" && code(out) != CodeForbidden) {
				t.Errorf("%s as %q: %d %v", a.Name, as, got, out)
			}
		}
	}
}

// Story 62.09: the review plugin's Fix everywhere needs Postgres. On a SQLite home its runs
// screen is not listed, its fix actions answer 409 plugin_action_needs_postgres before any op
// runs, and the queue shows no fix button; on Postgres the runs screen is listed and the
// queue's fix button shows.
func TestTheReviewPluginsFixRunsArePostgresOnly(t *testing.T) {
	embedded, err := firstparty.Plugins()
	if err != nil {
		t.Fatal(err)
	}
	var review *firstparty.FirstParty
	for _, fp := range embedded {
		if fp.ID == pluginID {
			review = fp
		}
	}
	if review == nil {
		t.Fatal("no review plugin in the bundle")
	}
	w := newWorld(t, review)
	w.door.Caps = nil
	sqlite := true
	w.door.SQLite = func() bool { return sqlite }
	listed := func() map[string]bool {
		_, out, _ := w.do(t, "admin", http.MethodGet, "/api/plugin-screens", nil, "")
		ids := map[string]bool{}
		for _, s := range out["screens"].([]any) {
			ids[s.(map[string]any)["id"].(string)] = true
		}
		return ids
	}
	fixButtons := func() int {
		_, _, rec := w.do(t, "admin", http.MethodGet, "/api/plugins/"+pluginID+"/screens/queue", nil, "")
		return strings.Count(rec.Body.String(), `"fix":{`)
	}
	if ids := listed(); ids["runs"] || ids["similar"] || !ids["queue"] {
		t.Fatalf("listed on SQLite: %v", ids)
	}
	if n := fixButtons(); n != 0 {
		t.Fatalf("SQLite: %d fix buttons", n)
	}
	for _, name := range []string{FixPreview, FixStart, "fix.undo_run", "fix.cancel", "runs.list", "runs.get"} {
		w.now = w.now.Add(time.Minute)
		if got, out := w.act(t, "admin", name, map[string]any{}); got != http.StatusConflict || code(out) != CodeNeedsPostgres {
			t.Errorf("%s on SQLite: %d %v", name, got, out)
		}
	}
	sqlite = false
	if ids := listed(); !ids["runs"] || !ids["similar"] {
		t.Fatalf("listed on Postgres: %v", ids)
	}
	if n := fixButtons(); n == 0 {
		t.Fatal("Postgres: no fix button on the queue")
	}
}

func TestIDsOfAnInputAreItsUUIDsOnly(t *testing.T) {
	got := idsOf(map[string]any{"text": "كلمة " + videoA, "flag": strings.ToUpper(videoA), "many": []any{videoB, "x", 3.0}, "n": 2.0})
	if strings.Join(got, ",") != videoA+","+videoB {
		t.Fatalf("ids %v", got)
	}
	if affected("UPDATE 3") != 3 || affected("INSERT 0 12") != 12 || affected("") != 0 || affected("UPDATE x") != 0 {
		t.Fatal("affected")
	}
}
