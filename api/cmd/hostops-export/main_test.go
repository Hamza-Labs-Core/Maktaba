package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
)

// The command writes the registry's file, and -check passes on it and fails on any other.
func TestHostOpsExportWritesAndChecks(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "shared", "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := run(root, true); err == nil {
		t.Fatal("-check passed with no file")
	}
	if err := run(root, false); err != nil {
		t.Fatal(err)
	}
	if err := run(root, true); err != nil {
		t.Fatalf("-check after a write: %v", err)
	}
	path := filepath.Join(root, "shared", "plugins", "hostops.json")
	if err := os.WriteFile(path, []byte(`{"schema":1,"ops":[{"name":"x.y"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(root, true); err == nil {
		t.Fatal("-check passed on a file the registry did not write")
	}
}

// The repository's own file is the registry's (CI: a new op needs the file rewritten).
func TestTheRepositorysHostOpsJSONIsCurrent(t *testing.T) {
	if err := run(filepath.Join("..", "..", ".."), true); err != nil {
		t.Fatal(err)
	}
}

// The command exports the review plugin's ops (story 62.08, and 62.09's Fix everywhere): it
// imports their package, so the file the validators read lists them, the writes and the
// runner's ops marked.
func TestTheExportHasTheReviewOps(t *testing.T) {
	var doc struct {
		Ops []struct {
			Name   string `json:"name"`
			Writes bool   `json:"writes"`
			Runner bool   `json:"runner"`
		} `json:"ops"`
	}
	if err := json.Unmarshal(hostops.Default().JSON(), &doc); err != nil {
		t.Fatal(err)
	}
	writes, runner := map[string]bool{}, map[string]bool{}
	for _, o := range doc.Ops {
		writes[o.Name] = o.Writes
		runner[o.Name] = o.Runner
	}
	for name, w := range map[string]bool{
		"review.flags": false, "review.similar_apply": true, "review.rule_create": true,
		"review.vocabulary_import": true, "transcript.fix_word": true, "clip.segment": false,
	} {
		got, ok := writes[name]
		if !ok || got != w {
			t.Errorf("%s: listed %v, writes %v (want %v)", name, ok, got, w)
		}
	}
	for name, want := range map[string]bool{
		"review.fix_page": true, "review.undo_page": true, "review.fix_fail": true,
		"review.fix_start": false, "review.fix_preview": false, "review.similar_apply": false,
		// story 62.10: a person's, never a runner's
		"review.rules_catchup": false, "review.rules_catchup_offer": false, "review.rule_apply": false,
	} {
		if runner[name] != want {
			t.Errorf("%s: runner %v, want %v", name, runner[name], want)
		}
	}
	if len(doc.Ops) != 44 {
		t.Errorf("%d ops exported, want the review plugin's 44", len(doc.Ops))
	}
}
