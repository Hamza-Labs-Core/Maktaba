package pluginmanifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readCase(t *testing.T, rel string) []byte {
	t.Helper()
	src, err := os.ReadFile(filepath.Join(corpus, rel))
	if err != nil {
		t.Fatal(err)
	}
	return src
}

// Story 62.01 AC: the same keys in a third party's manifest are plugin_trusted_field naming
// trusted.screen.
func TestTheTrustedKeysAreRefusedByName(t *testing.T) {
	_, errs := Validate(readCase(t, "invalid/trusted_screen_untrusted.toml"), packageFiles(t))
	if len(errs) != 1 || errs[0].Code != CodeTrustedField || errs[0].Path != "trusted/screen" {
		t.Fatalf("%v", errs)
	}
	src := strings.Replace(string(readCase(t, "valid/trusted_screens.toml")), `"tv.maktaba.review"`, `"dev.example.review"`, 1)
	_, errs = Validate([]byte(src), packageFiles(t))
	for _, k := range []string{"action", "catchup", "data", "db", "owns", "screen"} {
		found := false
		for _, e := range errs {
			found = found || e.Code == CodeTrustedField && e.Path == "trusted/"+k
		}
		if !found {
			t.Errorf("trusted/%s not named: %v", k, errs)
		}
	}
}

// Story 62.01 AC: the valid manifest normalises its screens, actions and data with their
// defaults (db "any", batch 5000).
func TestTheTrustedKeysNormalise(t *testing.T) {
	m, errs := ValidateTrusted(readCase(t, "valid/trusted_screens.toml"), packageFiles(t))
	if errs != nil {
		t.Fatal(errs)
	}
	tr := m["trusted"].(map[string]any)
	screens, actions, data := objs(tr["screen"]), objs(tr["action"]), objs(tr["data"])
	if len(screens) != 3 || len(actions) != 7 || len(data) != 2 {
		t.Fatalf("%v", tr)
	}
	if screens[0]["db"] != "any" || screens[1]["db"] != "postgres" || actions[0]["db"] != "any" ||
		data[0]["batch"] != int64(5000) || data[1]["batch"] != int64(2000) {
		t.Fatalf("defaults: %v %v %v", screens, actions, data)
	}
}

// Story 62.01 AC: a screen at /review/similar loads with the path in replaces_core, and is
// manifest_bad_screen naming the core route without it.
func TestACorePathNeedsReplacesCore(t *testing.T) {
	src := readCase(t, "valid/trusted_screens.toml")
	if _, errs := ValidateTrusted(src, packageFiles(t)); errs != nil {
		t.Fatal(errs)
	}
	saved := screenRoutes["tv.maktaba.review"]
	defer func() { screenRoutes["tv.maktaba.review"] = saved }()
	var kept []string
	for _, r := range saved.ReplacesCore {
		if r != "/review/similar" {
			kept = append(kept, r)
		}
	}
	screenRoutes["tv.maktaba.review"] = screenRoute{Prefixes: saved.Prefixes, ReplacesCore: kept}
	_, errs := ValidateTrusted(src, packageFiles(t))
	if len(errs) != 1 || errs[0].Code != CodeBadScreen || errs[0].Detail != "/review/similar" {
		t.Fatalf("%v", errs)
	}
	// a plugin with no entry in screen-routes.json has no path at all
	other := strings.Replace(string(src), `"tv.maktaba.review"`, `"tv.maktaba.other"`, 1)
	if _, errs := ValidateTrusted([]byte(other), packageFiles(t)); !errs.Has(CodeBadScreen) {
		t.Fatalf("%v", errs)
	}
}

func TestCoreRouteOf(t *testing.T) {
	for path, want := range map[string]string{
		"/review":                 "/review",
		"/review/studio/:id":      "/review/studio/:videoId",
		"/review/runs":            "",
		"/settings":               "/settings/*",
		"/settings/review":        "/settings/*",
		"/settingsx":              "",
		"/admin/libraries/:other": "/admin/libraries/:id",
	} {
		if got := coreRouteOf(path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

// T1, T2: a host action's op must be declared and in hostops.json; then it loads.
func TestAHostActionNeedsARegisteredOp(t *testing.T) {
	src := readCase(t, "invalid/trusted_action_unknown_op.toml")
	if _, errs := ValidateTrusted(src, packageFiles(t)); !errs.Has(CodeBadAction) {
		t.Fatalf("%v", errs)
	}
	hostOps["review.nothing"] = true
	defer delete(hostOps, "review.nothing")
	if !HostOpKnown("review.nothing") {
		t.Fatal("HostOpKnown")
	}
	if _, errs := ValidateTrusted(src, packageFiles(t)); errs != nil {
		t.Fatal(errs)
	}
	undeclared := strings.Replace(string(src), `host_ops = ["review.nothing"]`, `host_ops = []`, 1)
	if _, errs := ValidateTrusted([]byte(undeclared), packageFiles(t)); !errs.Has(CodeBadAction) {
		t.Fatalf("an op not in host_ops: %v", errs)
	}
}

// T2, T4, T5, T8: the rest of the trusted checks, each on a change to the valid manifest.
func TestTrustedRefusals(t *testing.T) {
	src := string(readCase(t, "valid/trusted_screens.toml"))
	for name, c := range map[string]struct{ old, new, code string }{
		"undo of no action":      {`undo = "flags.reopen"`, `undo = "flags.nothing"`, CodeBadAction},
		"undo of itself":         {`undo = "flags.reopen"`, `undo = "flags.resolve"`, CodeBadAction},
		"action twice":           {`name = "flags.reopen"`, `name = "flags.skip"`, CodeBadAction},
		"statement with no file": {`statement = "review.flags_skip"`, `statement = "review.flags_nothing"`, CodeBadAction},
		"statement action op":    {`statement = "review.flags_skip"`, `statement = "review.flags_skip"` + "\nop = \"review.x\"", CodeBadAction},
		"host action no op":      {`kind = "statement"` + "\nstatement = \"review.flags_skip\"", `kind = "host"`, CodeBadAction},
		"input missing":          {`input = "actions/args.json"` + "\nundo", `input = "actions/none.json"` + "\nundo", CodeMissingFile},
		"input not a schema":     {`input = "actions/args.json"` + "\nundo", `input = "ui/screens/queue.json"` + "\nundo", CodeBadAction},
		"confirm not a word":     {`confirm = "confirm.resolve"`, `confirm = "confirm.nothing"`, CodeMissingString},
		"screen id twice":        {`id = "studio"`, `id = "queue"`, CodeBadScreen},
		"screen file missing":    {`file = "ui/screens/studio.json"`, `file = "ui/screens/none.json"`, CodeMissingFile},
		"screen a role":          {`role = "admin"`, `role = "owner"`, CodeBadScreen},
		"screen an app":          {`apps = ["web", "remote-apple"]`, `apps = ["tv"]`, CodeBadScreen},
		"screen a path":          {`path = "/review/studio/:videoId"`, `path = "/Review"`, CodeBadScreen},
		"catchup not a stage":    {`catchup = { word_check`, `catchup = { other`, CodeInvalid},
		"catchup a write":        {`"review.fix_catchup_libraries"`, `"review.flags_skip"`, CodeInvalid},
		"catchup not a name":     {`"review.fix_catchup_libraries"`, `"review/fix"`, CodeInvalid},
		"owns not written":       {`db.write = ["word_flags", "eval_sets", "eval_items", "eval_runs"]`, `db.write = ["word_flags", "eval_sets", "eval_items"]`, CodeBadData},
		"table not owned":        {`owns = ["word_flags", "eval_sets", "eval_items", "eval_runs"]`, `owns = ["word_flags", "eval_sets", "eval_items"]`, CodeBadData},
		"table twice":            {`tables = ["word_flags"]`, `tables = ["word_flags", "eval_runs"]`, CodeBadData},
		"estimate elsewhere":     {`estimate = ["word_flags"]`, `estimate = ["eval_runs"]`, CodeBadData},
		"groups with no key":     {`group_key = "eval_sets.id"`, ``, CodeBadData},
		"group key elsewhere":    {`group_key = "eval_sets.id"`, `group_key = "word_flags.id"`, CodeBadData},
		"count a write":          {`count = "review.data_word_flags_count"`, `count = "review.flags_skip"`, CodeBadData},
		"delete a read":          {`delete = ["review.data_word_flags_delete"]`, `delete = ["review.data_word_flags_count"]`, CodeBadData},
		"delete not inventory":   {`delete = ["review.data_word_flags_delete"]`, `delete = ["review.flags_skip"]`, CodeBadData},
		"a table not deleted":    {`"review.data_eval_runs_delete", `, ``, CodeBadData},
		"batch under 100":        {`batch = 2000`, `batch = 10`, CodeBadData},
		"category twice":         {`id = "eval_sets"`, `id = "word_flags"`, CodeBadData},
		"nav a word missing":     {`label = "screen.queue.nav"`, `label = "screen.nothing"`, CodeMissingString},
		"data a word missing":    {`what = "data.eval_sets.what"`, `what = "data.nothing"`, CodeMissingString},
		"unknown screen key":     {`db = "postgres"` + "\n\n[[trusted.screen]]", `db = "postgres"` + "\nhtml = true\n\n[[trusted.screen]]", CodeUnknownKey},
	} {
		changed := strings.Replace(src, c.old, c.new, 1)
		if changed == src {
			t.Errorf("%s: the change did not apply", name)
			continue
		}
		if _, errs := ValidateTrusted([]byte(changed), packageFiles(t)); !errs.Has(c.code) {
			t.Errorf("%s: want %s, got %v", name, c.code, errs)
		}
	}
}

func TestPagedDelete(t *testing.T) {
	// the range form (story 62.05): the IN form plans a full scan on Postgres 17
	page := func(cond, inner, ret string) string {
		return "DELETE FROM a WHERE " + cond + " AND id <= ( SELECT id FROM (SELECT id FROM " + inner +
			" ORDER BY id LIMIT $1 ) page ORDER BY id DESC LIMIT 1) RETURNING " + ret
	}
	for text, want := range map[string]string{
		page("id > $2", "a WHERE id > $2", "id"):                                                       "a",
		strings.Replace(page("id > $2", "a WHERE id > $2", "id"), ") page", ") AS pg", 1):              "a",
		page("id > $2", "b WHERE id > $2", "id"):                                                       "",
		page("pk > $2", "a WHERE id > $2", "id"):                                                       "",
		page("id > $2", "a WHERE id > $2", "pk"):                                                       "",
		page("id > $2", "a WHERE $2 IS NULL OR id > $2", "id"):                                         "",
		page("id > $2", "a", "id"):                                                                     "",
		"DELETE FROM a WHERE id IN (SELECT id FROM a WHERE id > $2 ORDER BY id LIMIT $1) RETURNING id": "",
		"DELETE FROM a WHERE true":                                                                     "",
	} {
		if got := pagedDelete(text, false); got != want {
			t.Errorf("%s: %q", text, got)
		}
	}
	grouped := page("set_id = $3 AND id > $2", "a WHERE set_id = $3 AND id > $2", "id")
	if pagedDelete(grouped, true) != "a" || pagedDelete(grouped, false) != "" {
		t.Fatal("grouped")
	}
	if pagedDelete(page("set_id = $3 AND id > $2", "a WHERE kind = $3 AND id > $2", "id"), true) != "" {
		t.Fatal("a page that selects another group")
	}
}

// A screen file is checked with its own path's parameters: $param.videoId only on a
// screen whose path has :videoId.
func TestAScreenReadsOnlyItsOwnParams(t *testing.T) {
	src := strings.Replace(string(readCase(t, "valid/trusted_screens.toml")), `path = "/review/studio/:videoId"`, `path = "/review/studio"`, 1)
	if _, errs := ValidateTrusted([]byte(src), packageFiles(t)); !errs.Has(CodeBadScreen) {
		t.Fatalf("%v", errs)
	}
}

// Story 54.55: a plugin of Maktaba's with a speech engine needs no stage; without the engine
// it is missing one, and a third party's may not name one.
func TestOnlyASpeechEngineNeedsNoStage(t *testing.T) {
	src := string(readCase(t, "valid/trusted_speech.toml"))
	m, errs := ValidateTrusted([]byte(src), packageFiles(t))
	if errs != nil {
		t.Fatal(errs)
	}
	if stages := m["stage"].([]any); len(stages) != 0 || !hasSpeech(m) {
		t.Fatalf("%v", m)
	}
	_, errs = ValidateTrusted(readCase(t, "invalid/trusted_no_stage_no_speech.toml"), packageFiles(t))
	if len(errs) != 1 || errs[0].Code != CodeMissingKey || errs[0].Path != "stage" {
		t.Fatalf("%v", errs)
	}
	_, errs = Validate([]byte(src), packageFiles(t))
	found := false
	for _, e := range errs {
		found = found || e.Code == CodeTrustedField && e.Path == "trusted/speech"
	}
	if !found {
		t.Fatalf("%v", errs)
	}
}
