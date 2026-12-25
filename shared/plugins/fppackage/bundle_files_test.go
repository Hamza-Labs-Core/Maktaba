package fppackage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Epic 62 story 62.01: a bundle plugin's strings serve its i18n files and its `files` serve
// the screens, action inputs and statements its trusted keys name.
func TestBundleFilesServesStringsAndFiles(t *testing.T) {
	f := BundleFiles(map[string]map[string]string{"en": {"a": "b"}}, map[string]string{"ui/screens/q.json": "{}"})
	if b, ok := f("i18n/en.json"); !ok || string(b) != `{"a":"b"}` {
		t.Fatalf("i18n/en.json: %s %v", b, ok)
	}
	if _, ok := f("i18n/ar.json"); ok {
		t.Fatal("a language it has no words for")
	}
	if b, ok := f("ui/screens/q.json"); !ok || string(b) != "{}" {
		t.Fatalf("a screen: %s %v", b, ok)
	}
	if _, ok := f("queries/x.sql"); ok {
		t.Fatal("a file it does not carry")
	}
	if _, ok := BundleFiles(nil, nil)("ui/screens/q.json"); ok {
		t.Fatal("a plugin without files")
	}
}

func TestABundlePluginWithScreensReads(t *testing.T) {
	corpus := filepath.Join("..", "testdata", "manifests")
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
		w := map[string]string{}
		if err := json.Unmarshal(raw, &w); err != nil {
			t.Fatal(err)
		}
		strs[lang] = w
	}
	files := map[string]string{}
	for _, dir := range []string{"ui/screens", "actions", "queries"} {
		l, err := os.ReadDir(filepath.Join(pkg, dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range l {
			b, err := os.ReadFile(filepath.Join(pkg, dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			files[dir+"/"+e.Name()] = string(b)
		}
	}
	bundle := func() []byte {
		raw, err := json.Marshal(map[string]any{"plugins": []map[string]any{{
			"id": "tv.maktaba.review", "folder": "review", "manifest": string(manifest), "strings": strs, "files": files,
		}}})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	l, err := parseBundle(bundle())
	if err != nil || len(l) != 1 || l[0].Component != "review.words" {
		t.Fatalf("%v %v", l, err)
	}
	delete(files, "ui/screens/queue.json")
	if _, err := parseBundle(bundle()); err == nil || !strings.Contains(err.Error(), "manifest_missing_file") {
		t.Fatalf("a bundle without a screen's file: %v", err)
	}
}

// Epic 62 story 62.07: a release package carries its manifest, strings, statements.json and
// wheel, never the queries/ files its data categories name. CheckContents reads those from
// the embedded bundle, so tv.maktaba.review's package (four data categories) is trusted, and
// a bundle that lacks one of the category's statements still fails the manifest's rules.
func TestCheckContentsReadsADataCategorysStatementsFromTheBundle(t *testing.T) {
	const review = "tv.maktaba.review"
	e := ByID(review)
	if e == nil {
		t.Fatalf("no %s in the embedded bundle", review)
	}
	const del = "queries/review.data_word_flags_delete.sql"
	if _, ok := e.Files[del]; !ok {
		t.Fatalf("the bundle carries no %s: %v", del, e.Files)
	}
	f := plugin(t, review, serverVersion)
	for p := range f {
		if strings.HasPrefix(p, "queries/") {
			t.Fatalf("the package carries %s", p)
		}
	}
	if _, err := CheckContents(f.unpacked(t), e, serverVersion, nil); err != nil {
		t.Fatalf("the review package: %v", err)
	}

	missing := *e
	missing.Files = map[string]string{}
	for p, s := range e.Files {
		if p != del {
			missing.Files[p] = s
		}
	}
	_, err := CheckContents(f.unpacked(t), &missing, serverVersion, nil)
	if err == nil || !strings.Contains(err.Error(), "manifest_bad_data") || !strings.Contains(err.Error(), "review.data_word_flags_delete") {
		t.Fatalf("a bundle without a category's delete: %v", err)
	}
}
