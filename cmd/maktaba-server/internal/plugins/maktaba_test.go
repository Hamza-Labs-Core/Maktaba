package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/componentpack"
	sharedplugins "github.com/Hamza-Labs-Core/Maktaba/shared/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/fppackage"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginsig"
)

// Stories 54.45 §3 and 54.46 on the home: a store package of a Maktaba plugin, made here
// from the bundle this binary embeds and signed with test keys (public labels, never a real
// key), against a pipeline installed as pip leaves it.

const (
	mkServer    = "0.9.0"
	mkSubtitles = "tv.maktaba.subtitles"
)

func recordRow(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256=" + base64.RawURLEncoding.EncodeToString(s[:])
}

func mkCode(e *fppackage.Embedded) map[string][]byte {
	return map[string][]byte{e.Dist() + "/__init__.py": []byte("X = 1\n")}
}

// mkWheel is the plugin's own wheel of code at version.
func mkWheel(t *testing.T, dist, version string, code map[string][]byte) []byte {
	t.Helper()
	info := dist + "-" + version + ".dist-info/"
	all := map[string][]byte{
		info + "METADATA": []byte("Metadata-Version: 2.1\nName: " + strings.ReplaceAll(dist, "_", "-") + "\nVersion: " + version +
			"\nRequires-Dist: maktaba-pipeline==" + version + "\n"),
		info + "WHEEL": []byte("Wheel-Version: 1.0\nRoot-Is-Purelib: true\nTag: py3-none-any\n"),
	}
	for n, b := range code {
		all[n] = b
	}
	var names []string
	for n := range all {
		names = append(names, n)
	}
	sort.Strings(names)
	var rec, buf bytes.Buffer
	w := csv.NewWriter(&rec)
	z := zip.NewWriter(&buf)
	for _, n := range names {
		_ = w.Write([]string{n, recordRow(all[n]), fmt.Sprint(len(all[n]))})
		f, _ := z.Create(n)
		_, _ = f.Write(all[n])
	}
	_ = w.Write([]string{info + "RECORD", "", ""})
	w.Flush()
	f, _ := z.Create(info + "RECORD")
	_, _ = f.Write(rec.Bytes())
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// mkFiles is the package of the embedded plugin id at version, as tools/plugins/build.py
// writes it.
func mkFiles(t *testing.T, id, version string, code map[string][]byte) map[string][]byte {
	t.Helper()
	var doc struct {
		Plugins []struct {
			ID         string                       `json:"id"`
			Manifest   string                       `json:"manifest"`
			Strings    map[string]map[string]string `json:"strings"`
			Statements json.RawMessage              `json:"statements"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(sharedplugins.FirstParty, &doc); err != nil {
		t.Fatal(err)
	}
	e := fppackage.ByID(id)
	for _, p := range doc.Plugins {
		if p.ID != id {
			continue
		}
		m := regexp.MustCompile(`(?m)^version(\s*)=(\s*)"[^"\n]*"`).ReplaceAllString(p.Manifest, `version${1}=${2}"`+version+`"`)
		m = regexp.MustCompile(`(?m)^maktaba(\s*)=(\s*)"[^"\n]*"`).ReplaceAllString(m, `maktaba${1}=${2}"=`+version+`"`)
		en, _ := json.Marshal(p.Strings["en"])
		ar, _ := json.Marshal(p.Strings["ar"])
		return map[string][]byte{"manifest.toml": []byte(m), "i18n/en.json": en, "i18n/ar.json": ar, "statements.json": p.Statements,
			"wheels/" + e.Dist() + "-" + version + "-py3-none-any.whl": mkWheel(t, e.Dist(), version, code)}
	}
	t.Fatalf("no %s in the bundle", id)
	return nil
}

// mkPackage signs files as Maktaba (dev) and, with store, as the store.
func (k trustKit) mkPackage(t *testing.T, id, version string, files map[string][]byte, dev pluginsig.Signer, store bool) []byte {
	t.Helper()
	fj := filesJSONOf(t, files)
	d, err := pluginsig.SignDeveloper(dev, id, version, fj)
	if err != nil {
		t.Fatal(err)
	}
	sigs := map[string][]byte{componentpack.PluginDeveloperSig: d}
	if store {
		sum, _ := pluginsig.FilesSHA256(fj)
		caps, _ := pluginsig.CapabilitiesSHA256(fppackage.ByID(id).Manifest["capabilities"])
		s, err := pluginsig.SignStore(k.store1, pluginsig.StoreSigned{PluginID: id, Version: version, FilesSHA256: sum,
			DeveloperKeyID: dev.ID, ReviewLevel: pluginsig.LevelReviewed, ReviewedAt: pluginsig.FormatTime(k.now.Add(-time.Hour)),
			CapabilitiesSHA256: caps})
		if err != nil {
			t.Fatal(err)
		}
		sigs[componentpack.PluginStoreSig] = s
	}
	var buf bytes.Buffer
	if _, err := componentpack.BuildPlugin(&buf, files, sigs); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// mkSite is a site-packages folder with maktaba-pipeline version installed as pip leaves it:
// the bytecode it compiled and a script outside the folder are in its RECORD too.
func mkSite(t *testing.T, version string, code map[string][]byte) string {
	t.Helper()
	site := t.TempDir()
	info := filepath.Join(site, "maktaba_pipeline-"+version+".dist-info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		t.Fatal(err)
	}
	var rec bytes.Buffer
	w := csv.NewWriter(&rec)
	_ = w.Write([]string{"../../../bin/maktaba-pipeline", recordRow([]byte("x")), "1"})
	for n, b := range code {
		_ = w.Write([]string{n, recordRow(b), fmt.Sprint(len(b))})
		_ = w.Write([]string{filepath.ToSlash(filepath.Join(filepath.Dir(n), "__pycache__", "__init__.cpython-312.pyc")), recordRow([]byte("c")), "1"})
	}
	_ = w.Write([]string{"maktaba_pipeline-" + version + ".dist-info/RECORD", "", ""})
	w.Flush()
	if err := os.WriteFile(filepath.Join(info, "RECORD"), rec.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return site
}

func mkTrust(sites ...string) *MaktabaTrust {
	return &MaktabaTrust{Version: mkServer,
		Switchable: func(id string) bool { c, ok := components.Default().Get(id); return ok && c.Switchable },
		Record:     func() (map[string]string, error) { return PipelineRecord(sites, mkServer) }}
}

func mkHome(t *testing.T, k trustKit) *Files {
	t.Helper()
	f := k.files(t, k.storeKeys(t, 3, k.store1), pluginsig.State{})
	f.Maktaba = mkTrust(mkSite(t, mkServer, mkCode(fppackage.ByID(mkSubtitles))))
	t.Cleanup(fppackage.UseMaktabaKeys(k.dev1.ID))
	return f
}

func TestAStorePackageOfAMaktabaPluginInstalls(t *testing.T) {
	k := newKit()
	f := mkHome(t, k)
	preloads := 0
	f.Preload = func(context.Context, string, string, string) *Refusal { preloads++; return nil }
	pkg := k.mkPackage(t, mkSubtitles, mkServer, mkFiles(t, mkSubtitles, mkServer, mkCode(fppackage.ByID(mkSubtitles))), k.dev1, true)

	// a package of the version before is what an update leaves: the install replaces it
	old := filepath.Join(f.Layout.Dir(mkSubtitles), "0.8.9_aaaaaaaaaaaa")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.Layout.SetCurrent(mkSubtitles, filepath.Base(old)); err != nil {
		t.Fatal(err)
	}
	in, err := f.InstallMaktaba(context.Background(), bytes.NewReader(pkg))
	if err != nil {
		t.Fatal(err)
	}
	if in.PluginID != mkSubtitles || in.Version != mkServer || in.ReviewLevel != pluginsig.LevelReviewed ||
		in.DeveloperKeyID != k.dev1.ID || in.ReviewedAt == nil || in.Already || preloads != 0 {
		t.Fatalf("installed %+v (preloads %d)", in, preloads)
	}
	if got := f.Layout.Folders(mkSubtitles); !slices.Equal(got, []string{in.Folder}) || f.Layout.Current(mkSubtitles) != in.Folder {
		t.Fatalf("folders %v, current %s", got, f.Layout.Current(mkSubtitles))
	}
	f.Maktaba.Version = "v" + mkServer // a tagged release's server
	again, err := f.InstallMaktaba(context.Background(), bytes.NewReader(pkg))
	if err != nil || !again.Already || again.Path != in.Path {
		t.Fatalf("again %+v %v", again, err)
	}
	if removed, err := f.RemoveMaktaba(context.Background(), mkSubtitles); err != nil || !removed || len(f.Layout.Folders(mkSubtitles)) != 0 {
		t.Fatalf("remove %v %v", removed, err)
	}
	if removed, err := f.RemoveMaktaba(context.Background(), mkSubtitles); err != nil || removed {
		t.Fatalf("remove again %v %v", removed, err)
	}
	for _, id := range []string{testID, "../x", "tv.maktaba.unknown"} {
		if _, err := f.RemoveMaktaba(context.Background(), id); err == nil {
			t.Fatalf("%s was taken as a Maktaba plugin", id)
		}
	}
}

func TestAMaktabaPackageThatIsNotTheServersIsRefused(t *testing.T) {
	k := newKit()
	e := fppackage.ByID(mkSubtitles)
	good := mkFiles(t, mkSubtitles, mkServer, mkCode(e))
	other := map[string][]byte{e.Dist() + "/__init__.py": []byte("X = 2\n")}
	for _, c := range []struct {
		name string
		pkg  []byte
		home func(f *Files)
		code string
	}{
		{name: "no store signature", pkg: k.mkPackage(t, mkSubtitles, mkServer, good, k.dev1, false)},
		{name: "another developer's key", pkg: k.mkPackage(t, mkSubtitles, mkServer, good, k.dev2, true)},
		{name: "other code", pkg: k.mkPackage(t, mkSubtitles, mkServer, mkFiles(t, mkSubtitles, mkServer, other), k.dev1, true)},
		{name: "another version", pkg: k.mkPackage(t, mkSubtitles, "0.8.9", mkFiles(t, mkSubtitles, "0.8.9", mkCode(e)), k.dev1, true),
			code: fppackage.CodeTrustedVersion},
		{name: "a third-party package", pkg: k.signed(t, pluginFiles("1.0.0"), pluginFiles("1.0.0"), &k.dev1, &k.store1, "reviewed")},
		{name: "no pipeline here", pkg: k.mkPackage(t, mkSubtitles, mkServer, good, k.dev1, true),
			home: func(f *Files) { f.Maktaba = mkTrust(t.TempDir()) }},
		{name: "a machine that installs none", pkg: k.mkPackage(t, mkSubtitles, mkServer, good, k.dev1, true),
			home: func(f *Files) { f.Maktaba = nil }},
	} {
		f := mkHome(t, k)
		if c.home != nil {
			c.home(f)
		}
		want := c.code
		if want == "" {
			want = fppackage.CodeTrustedUnsigned
		}
		_, err := f.InstallMaktaba(context.Background(), bytes.NewReader(c.pkg))
		var ref *Refusal
		if !errors.As(err, &ref) || ref.Code != want {
			t.Errorf("%s: %v, want %s", c.name, err, want)
		}
		entries, _ := os.ReadDir(f.Layout.Root)
		if len(entries) != 0 {
			t.Errorf("%s: left %v", c.name, entries)
		}
	}
	// the file route's rules are the third party's: it never takes a Maktaba plugin
	f := mkHome(t, k)
	if _, err := f.Install(context.Background(), bytes.NewReader(k.mkPackage(t, mkSubtitles, mkServer, good, k.dev1, true))); err == nil {
		t.Fatal("a file upload installed a Maktaba plugin")
	}
}

func TestPipelineRecord(t *testing.T) {
	code := map[string][]byte{"maktaba_fp_x/__init__.py": []byte("X = 1\n")}
	site := mkSite(t, mkServer, code)
	rec, err := PipelineRecord([]string{site}, mkServer)
	if err != nil || rec["maktaba_fp_x/__init__.py"] != recordRow(code["maktaba_fp_x/__init__.py"]) {
		t.Fatalf("%v %v", rec, err)
	}
	for p := range rec {
		if strings.HasSuffix(p, ".pyc") {
			t.Fatalf("bytecode is listed: %s", p)
		}
	}
	if _, err := PipelineRecord([]string{site}, "v"+mkServer); err != nil {
		t.Fatalf("a tagged server's own pipeline: %v", err)
	}
	editable := mkSite(t, mkServer, code)
	if err := os.WriteFile(filepath.Join(editable, "maktaba_pipeline-"+mkServer+".dist-info", "direct_url.json"),
		[]byte(`{"url":"file:///src","dir_info":{"editable":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, sites := range map[string][]string{"none": {t.TempDir()}, "two": {site, mkSite(t, mkServer, code)},
		"another version": {mkSite(t, "0.8.9", code)}, "editable": {editable}} {
		if _, err := PipelineRecord(sites, mkServer); err == nil {
			t.Errorf("%s: read", name)
		}
	}
}

func TestTheMaktabaRoutes(t *testing.T) {
	k := newKit()
	f := mkHome(t, k)
	rt := &Routes{Files: f, Token: func() string { return "tok" }}
	h := rt.Handler(http.NotFoundHandler())
	pkg := k.mkPackage(t, mkSubtitles, mkServer, mkFiles(t, mkSubtitles, mkServer, mkCode(fppackage.ByID(mkSubtitles))), k.dev1, true)
	call := func(tok, path string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if w := call("no", "/plugins/install?publisher=maktaba", pkg); w.Code != http.StatusForbidden {
		t.Fatalf("no token: %d", w.Code)
	}
	if w := call("tok", "/plugins/install?publisher=maktaba", pkg); w.Code != http.StatusOK {
		t.Fatalf("install: %d %s", w.Code, w.Body)
	}
	if w := call("tok", "/plugins/"+mkSubtitles+"/remove", nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"removed":true`) {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
	if w := call("tok", "/plugins/"+testID+"/remove", nil); w.Code != http.StatusBadRequest {
		t.Fatalf("a third-party plugin's files were removed: %d", w.Code)
	}
	rt.Off = true
	if w := call("tok", "/plugins/install?publisher=maktaba", pkg); w.Code != http.StatusConflict {
		t.Fatalf("installs off: %d", w.Code)
	}
}
