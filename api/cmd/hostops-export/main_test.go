package main

import (
	"os"
	"path/filepath"
	"testing"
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
