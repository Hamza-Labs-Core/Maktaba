package firstparty

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// corpusBundle builds a bundle the way tools/plugins/bundle.py does from the shared
// corpus's trusted manifest with screens, actions and data (Epic 62 story 62.01), its
// strings and the files those keys name.
func corpusBundle(t *testing.T, edit func(files map[string]string)) []byte {
	t.Helper()
	corpus := filepath.Join("..", "..", "..", "..", "shared", "plugins", "testdata", "manifests")
	manifest, err := os.ReadFile(filepath.Join(corpus, "valid", "trusted_screens.toml"))
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(corpus, "package")
	strs := map[string]map[string]string{}
	for _, lang := range []string{"en", "ar"} {
		raw, err := os.ReadFile(filepath.Join(pkg, "i18n", lang+".json"))
		if err != nil {
			t.Fatal(err)
		}
		words := map[string]string{}
		if err := json.Unmarshal(raw, &words); err != nil {
			t.Fatal(err)
		}
		strs[lang] = words
	}
	files := map[string]string{}
	err = filepath.WalkDir(pkg, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(pkg, path)
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "ui/screens/") || strings.HasPrefix(rel, "actions/") || strings.HasPrefix(rel, "queries/") {
			b, err := os.ReadFile(path)
			files[rel] = string(b)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(files)
	}
	doc := map[string]any{"schema": 1, "digest": "d", "plugins": []map[string]any{{
		"id": "tv.maktaba.review", "folder": "review", "manifest": string(manifest),
		"strings": strs, "statements": []any{}, "digest": "p", "files": files,
	}}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestABundleWithScreensListsThem(t *testing.T) {
	restore := UseBundle(corpusBundle(t, nil))
	defer restore()
	l, err := Plugins()
	if err != nil || len(l) != 1 {
		t.Fatalf("%v %v", l, err)
	}
	tr := l[0].Trusted
	ids := []string{}
	for _, s := range tr.Screens {
		ids = append(ids, s.ID+"="+s.Path+"@"+s.DB)
	}
	if strings.Join(ids, " ") != "queue=/review@any similar=/review/similar@postgres studio=/review/studio/:videoId@any" {
		t.Fatalf("screens: %v", ids)
	}
	if tr.Screens[0].Nav == nil || tr.Screens[0].Nav.Order != 10 || tr.Screens[2].Nav != nil ||
		strings.Join(tr.Screens[2].Apps, ",") != "web,remote-apple" {
		t.Fatalf("screens: %+v", tr.Screens)
	}
	if len(tr.Actions) != 7 || tr.Actions[3].Name != "flags.resolve" || tr.Actions[3].Undo != "flags.reopen" ||
		tr.Actions[0].DB != "any" || tr.Actions[6].DB != "postgres" {
		t.Fatalf("actions: %+v", tr.Actions)
	}
	if len(tr.Data) != 2 || tr.Data[0].Batch != 5000 || tr.Data[1].Batch != 2000 || tr.Data[1].GroupKey != "eval_sets.id" ||
		len(tr.Data[1].Delete) != 3 {
		t.Fatalf("data: %+v", tr.Data)
	}
	// story 62.02: the files the screens API serves and the action inputs it checks
	if !strings.Contains(l[0].Files["ui/screens/queue.json"], `"screen"`) || l[0].Files["actions/args.json"] == "" {
		t.Fatalf("files: %v", l[0].Files)
	}
	if strings.Join(tr.Owns, ",") != "word_flags,eval_sets,eval_items,eval_runs" ||
		tr.Catchup["word_check"] != "review.fix_catchup_libraries" {
		t.Fatalf("owns %v catchup %v", tr.Owns, tr.Catchup)
	}
}

func TestABundleWhoseScreenFailsIsRefused(t *testing.T) {
	for name, edit := range map[string]func(map[string]string){
		"a screen missing": func(f map[string]string) { delete(f, "ui/screens/studio.json") },
		"a screen that fails": func(f map[string]string) {
			f["ui/screens/queue.json"] = strings.Replace(f["ui/screens/queue.json"], `"layout"`, `"html":"x","layout"`, 1)
		},
		"a statement missing": func(f map[string]string) { delete(f, "queries/review.flags_skip.sql") },
	} {
		if _, _, err := parseBundle(corpusBundle(t, edit)); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}
