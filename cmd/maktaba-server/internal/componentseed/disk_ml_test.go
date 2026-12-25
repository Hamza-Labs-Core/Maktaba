package componentseed

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestTheMLRuntimeIsNotChroma: Chroma is retired (story 43.5); the search extra's
// embedder (sentence_transformers) and the transcription libraries are the ML runtime,
// and an environment that has only chromadb left in it is not.
func TestTheMLRuntimeIsNotChroma(t *testing.T) {
	if slices.Contains(mlModules, "chromadb") {
		t.Errorf("mlModules = %v: chromadb is no longer the pipeline's", mlModules)
	}
	for _, m := range []string{"sentence_transformers", "mlx_whisper", "faster_whisper"} {
		if !slices.Contains(mlModules, m) {
			t.Errorf("mlModules = %v lacks %s", mlModules, m)
		}
	}
}

// SitePackages finds an interpreter's site-packages without running it, on a POSIX and a
// Windows layout; an interpreter that is not there has none, even beside a site-packages
// (story 54.45 §3: the installed pipeline's RECORD is looked for in them).
func TestSitePackagesOfAnInterpreter(t *testing.T) {
	touch := func(p string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	folder := func(parts ...string) string {
		t.Helper()
		p := filepath.Join(parts...)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	posix, win := t.TempDir(), t.TempDir()
	py := touch(filepath.Join(posix, "bin", "python"))
	site := folder(posix, "lib", "python3.12", "site-packages")
	folder(posix, "lib", "node_modules")
	if got := SitePackages(py); !slices.Equal(got, []string{site}) {
		t.Errorf("a POSIX environment: %v, want %s", got, site)
	}
	winPy := touch(filepath.Join(win, "Scripts", "python.exe"))
	winSite := folder(win, "Lib", "site-packages")
	if got := SitePackages(winPy); !slices.Equal(got, []string{winSite}) {
		t.Errorf("a Windows environment: %v, want %s", got, winSite)
	}
	for _, none := range []string{"", filepath.Join(posix, "bin", "python-gone"), "maktaba-no-such-python"} {
		if got := SitePackages(none); len(got) != 0 {
			t.Errorf("%q has %v", none, got)
		}
	}
}
