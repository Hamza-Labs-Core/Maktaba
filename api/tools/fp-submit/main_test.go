package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/fppackage"
)

const version = "0.9.0"

func testKey(t *testing.T, label string) (string, developerKey) {
	t.Helper()
	seed := sha256.Sum256([]byte("maktaba-plugins TEST KEY, never for production: " + label))
	file := filepath.Join(t.TempDir(), "maktaba.key")
	if err := os.WriteFile(file, []byte(base64.StdEncoding.EncodeToString(seed[:])+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	k, err := readKey(file)
	if err != nil {
		t.Fatal(err)
	}
	return file, k
}

var built struct {
	sync.Once
	dir string
	err error
}

// packages is a release's packages signed with the test key, built once for all tests.
func packages(t *testing.T) (dir, keyFile string, key developerKey) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds every first-party package")
	}
	keyFile, key = testKey(t, "maktaba-developer")
	built.Do(func() {
		if built.dir, built.err = os.MkdirTemp("", "fp-submit-test-"); built.err != nil {
			return
		}
		b, err := exec.Command("python3", "../../../tools/plugins/build.py", "--version", version, "--developer-key", keyFile, "--out", built.dir).CombinedOutput()
		if err != nil {
			built.err = fmt.Errorf("build.py: %w: %s", err, b)
		}
	})
	if built.err != nil {
		t.Fatal(built.err)
	}
	return built.dir, keyFile, key
}

func TestMain(m *testing.M) {
	code := m.Run()
	if built.dir != "" {
		_ = os.RemoveAll(built.dir)
	}
	os.Exit(code)
}

// fakeStore answers as store/web/releases.ts does, and checks each signature as it does.
type fakeStore struct {
	t    *testing.T
	key  ed25519.PublicKey
	id   string
	srv  *httptest.Server
	mu   sync.Mutex
	used map[string]bool
	subs map[string]*fakeSub // by plugin id
	// after answers a submission's state once its checks end
	after func(plugin string) state
	// fault may answer a request before the store does (true: it did)
	fault func(w http.ResponseWriter, r *http.Request) bool
	calls int
}

type fakeSub struct {
	state
	body         map[string]any
	pkg, source  []byte
	polls, opens int
}

var header = regexp.MustCompile(`^MKS-Developer key=([0-9a-f]{32}), ts=(\d+), nonce=([A-Za-z0-9_-]{16,64}), sig=([A-Za-z0-9+/=]+)$`)

func newStore(t *testing.T, key developerKey) *fakeStore {
	s := &fakeStore{t: t, key: key.priv.Public().(ed25519.PublicKey), id: key.id, used: map[string]bool{}, subs: map[string]*fakeSub{},
		after: func(string) state { return state{Status: "approved"} }}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

func answer(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *fakeStore) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.fault != nil && s.fault(w, r) {
		return
	}
	body, _ := io.ReadAll(r.Body)
	if r.Method == http.MethodPut {
		if r.Header.Get("Authorization") != "" {
			s.t.Error("an upload carries the release's signature")
		}
		p := strings.Split(strings.TrimPrefix(r.URL.Path, "/up/"), "/")
		if p[1] == "package" {
			s.subs[p[0]].pkg = body
		} else {
			s.subs[p[0]].source = body
		}
		return
	}
	m := header.FindStringSubmatch(r.Header.Get("Authorization"))
	if m == nil || m[1] != s.id {
		answer(w, 401, map[string]string{"error": "developer_signature_invalid"})
		return
	}
	sum := sha256.Sum256(body)
	msg := "MKS-Developer\n" + r.Host + "\n" + r.Method + "\n" + r.URL.Path + "\n" + m[2] + "\n" + m[3] + "\n" + hex.EncodeToString(sum[:])
	sig, _ := base64.StdEncoding.DecodeString(m[4])
	ts, _ := strconv.ParseInt(m[2], 10, 64)
	switch {
	case !ed25519.Verify(s.key, []byte(msg), sig):
		answer(w, 401, map[string]string{"error": "developer_signature_invalid"})
		return
	case time.Since(time.Unix(ts, 0)).Abs() > 5*time.Minute:
		answer(w, 401, map[string]string{"error": "developer_signature_stale"})
		return
	case s.used[m[3]]:
		answer(w, 401, map[string]string{"error": "developer_signature_replayed"})
		return
	}
	s.used[m[3]] = true
	if r.URL.Path == submissionsPath {
		var b map[string]any
		_ = json.Unmarshal(body, &b)
		id := b["plugin_id"].(string)
		sub := s.subs[id]
		if sub == nil {
			sub = &fakeSub{state: state{ID: "s_" + id, Status: "uploading"}, body: b}
			s.subs[id] = sub
		} else if sub.body["package_sha256"] != b["package_sha256"] {
			answer(w, 409, map[string]string{"error": "version_exists"})
			return
		}
		sub.opens++
		st := map[string]any{"id": sub.ID, "status": sub.Status}
		if sub.Status == "uploading" {
			st["upload"] = map[string]string{"package": s.srv.URL + "/up/" + id + "/package?X-Amz-Signature=SECRET", "source": s.srv.URL + "/up/" + id + "/source?X-Amz-Signature=SECRET"}
		}
		answer(w, 200, st)
		return
	}
	rest := strings.Split(strings.TrimPrefix(r.URL.Path, submissionsPath+"/s_"), "/")
	sub := s.subs[rest[0]]
	if len(rest) == 2 {
		sum := sha256.Sum256(sub.pkg)
		if hex.EncodeToString(sum[:]) != sub.body["package_sha256"] || float64(len(sub.source)) != sub.body["source_size"] {
			answer(w, 400, map[string]string{"error": "upload_digest"})
			return
		}
		sub.Status = "checking"
	} else if sub.polls++; sub.polls >= 2 {
		st := s.after(rest[0])
		sub.Status, sub.Reasons, sub.ReviewReasons = st.Status, st.Reasons, st.ReviewReasons
	}
	answer(w, 200, map[string]any{"id": sub.ID, "status": sub.Status, "reasons": sub.Reasons, "review_reasons": sub.ReviewReasons})
}

func submit(t *testing.T, s *fakeStore, dir, keyFile string, more ...string) (int, string) {
	t.Helper()
	t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(t.TempDir(), "summary.md"))
	var out bytes.Buffer
	code := run(context.Background(), append([]string{"-dir", dir, "-version", "v" + version, "-key", keyFile, "-store", s.srv.URL, "-repo", "../../..", "-poll", "1ms"}, more...), &out, &out)
	return code, out.String()
}

func TestAReleaseSubmitsEveryPackage(t *testing.T) {
	dir, keyFile, key := packages(t)
	defer fppackage.UseMaktabaKeys(key.id)()
	s := newStore(t, key)
	s.after = func(id string) state {
		if id == "tv.maktaba.review" {
			return state{Status: "in_review", ReviewReasons: []string{"first_version"}}
		}
		return state{Status: "approved"}
	}
	code, out := submit(t, s, dir, keyFile)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	built, _ := filepath.Glob(filepath.Join(dir, "*.mkplugin"))
	if len(built) == 0 || len(s.subs) != len(built) {
		t.Fatalf("%d submissions of %d packages", len(s.subs), len(built))
	}
	if s.subs["tv.maktaba.core-media"] != nil {
		t.Fatal("core was submitted")
	}
	for id, sub := range s.subs {
		for lang, want := range map[string]string{"notes_en": "Maktaba " + version, "notes_ar": "مكتبة " + version} {
			if n, _ := sub.body[lang].(string); !strings.Contains(n, want) {
				t.Errorf("%s %s: %q", id, lang, n)
			}
		}
	}
	if !strings.Contains(out, "::notice::tv.maktaba.review 0.9.0: waits for a reviewer (first_version)") || !strings.Contains(out, "tv.maktaba.plex 0.9.0: approved") {
		t.Fatalf("the report: %s", out)
	}
	if b, _ := os.ReadFile(os.Getenv("GITHUB_STEP_SUMMARY")); !strings.Contains(string(b), "| `tv.maktaba.plex` | approved |") {
		t.Fatalf("the job's summary: %s", b)
	}

	// the job run again: every submission is where it was, and nothing is uploaded twice
	for _, sub := range s.subs {
		sub.pkg = nil
	}
	if code, out = submit(t, s, dir, keyFile); code != 0 {
		t.Fatalf("again: exit %d: %s", code, out)
	}
	for id, sub := range s.subs {
		if sub.pkg != nil {
			t.Errorf("%s was uploaded again", id)
		}
	}
}

func TestARefusedPackageFailsTheJobAndTheOthersGoOn(t *testing.T) {
	dir, keyFile, key := packages(t)
	defer fppackage.UseMaktabaKeys(key.id)()
	s := newStore(t, key)
	s.after = func(id string) state {
		switch id {
		case "tv.maktaba.plex":
			return state{Status: "rejected", Reasons: []string{"malware"}}
		}
		return state{Status: "approved"}
	}
	code, out := submit(t, s, dir, keyFile, "-wait", "200ms")
	if code != 1 || !strings.Contains(out, "::error::tv.maktaba.plex 0.9.0: rejected: malware") {
		t.Fatalf("exit %d: %s", code, out)
	}
	if !strings.Contains(out, "tv.maktaba.youtube 0.9.0: approved") {
		t.Fatalf("the others: %s", out)
	}
}

// Checks that did not finish while the job waited fail it, so that it can be run again; that
// run goes on with the submission.
func TestChecksThatDoNotFinishFailTheJob(t *testing.T) {
	dir, keyFile, key := packages(t)
	defer fppackage.UseMaktabaKeys(key.id)()
	s := newStore(t, key)
	stuck := "checking"
	s.after = func(id string) state {
		if id == "tv.maktaba.dedup" {
			return state{Status: stuck}
		}
		return state{Status: "approved"}
	}
	code, out := submit(t, s, dir, keyFile, "-wait", "200ms")
	if code != 1 || !strings.Contains(out, "::error::tv.maktaba.dedup 0.9.0: its checks have not finished") || strings.Count(out, "::error::") != 1 {
		t.Fatalf("exit %d: %s", code, out)
	}
	stuck = "approved"
	if code, out = submit(t, s, dir, keyFile, "-wait", "200ms"); code != 0 || s.subs["tv.maktaba.dedup"].opens != 2 {
		t.Fatalf("run again: exit %d: %s", code, out)
	}
}

// Before the first request: a refused version can never be sent again.
func TestABadPackageSendsNothing(t *testing.T) {
	dir, keyFile, key := packages(t)
	s := newStore(t, key)
	want := func(what, dir, keyFile, says string, trusted ...string) {
		t.Helper()
		restore := fppackage.UseMaktabaKeys(trusted...)
		defer restore()
		code, out := submit(t, s, dir, keyFile)
		if code != 1 || !strings.Contains(out, says) || s.calls != 0 {
			t.Fatalf("%s: exit %d, %d requests: %s", what, code, s.calls, out)
		}
	}
	otherFile, other := testKey(t, "another-developer")
	want("a key no server trusts", dir, keyFile, "is not in shared/plugins/maktaba-keys.json")
	want("packages signed by another key", dir, otherFile, "not by the key of this run", other.id)
	want("a missing package", t.TempDir(), keyFile, "no such file", key.id)

	unsigned := t.TempDir()
	if b, err := exec.Command("python3", "../../../tools/plugins/build.py", "--version", version, "--out", unsigned).CombinedOutput(); err != nil {
		t.Fatalf("build.py: %v: %s", err, b)
	}
	want("unsigned packages", unsigned, keyFile, "the package is not signed", key.id)

	bad := filepath.Join(t.TempDir(), "bad.key")
	if err := os.WriteFile(bad, []byte("c2hvcnQ="), 0o600); err != nil {
		t.Fatal(err)
	}
	want("a key that is no seed", dir, bad, "not a 32-byte seed", key.id)
}

func TestAPreReleaseSubmitsNothing(t *testing.T) {
	keyFile, _ := testKey(t, "maktaba-developer")
	var out bytes.Buffer
	if code := run(context.Background(), []string{"-dir", t.TempDir(), "-version", "v1.0.0-rc.1", "-key", keyFile}, &out, &out); code != 0 || !strings.Contains(out.String(), "::notice::") {
		t.Fatalf("exit %d: %s", code, out.String())
	}
}

func onePack() pack {
	return pack{id: "tv.maktaba.plex", version: version, folder: "plex", data: []byte("package"), source: []byte("source")}
}

func quick(t *testing.T, s *fakeStore, key developerKey) *client {
	t.Helper()
	c, err := newClient(s.srv.URL, key)
	if err != nil {
		t.Fatal(err)
	}
	c.pause = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	return c
}

func TestAFaultOfTheLineIsTriedAgain(t *testing.T) {
	_, key := testKey(t, "maktaba-developer")
	s := newStore(t, key)
	seen := map[string]int{}
	// the first request of each kind fails, one after the store took it in
	s.fault = func(w http.ResponseWriter, r *http.Request) bool {
		k := r.Method + r.URL.Path
		if seen[k]++; seen[k] > 1 {
			return false
		}
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusForbidden) // an upload URL whose hour is over
		} else {
			w.WriteHeader(http.StatusBadGateway)
		}
		return true
	}
	st, err := quick(t, s, key).submit(context.Background(), onePack(), time.Minute, 0)
	if err != nil || st.Status != "approved" {
		t.Fatalf("%+v %v", st, err)
	}
	if n := s.subs["tv.maktaba.plex"].opens; n != 3 {
		t.Fatalf("asked for upload URLs %d times, want 3: each failed upload asks for fresh ones", n)
	}
}

func TestTheStoresNoIsNotTriedAgain(t *testing.T) {
	_, key := testKey(t, "maktaba-developer")
	s := newStore(t, key)
	s.fault = func(w http.ResponseWriter, _ *http.Request) bool {
		answer(w, http.StatusForbidden, map[string]string{"error": "not_maktaba_publisher"})
		return true
	}
	_, err := quick(t, s, key).submit(context.Background(), onePack(), time.Minute, 0)
	if err == nil || !strings.Contains(err.Error(), "not the tv.maktaba publisher") || s.calls != 1 {
		t.Fatalf("%d requests: %v", s.calls, err)
	}
	// another package under the same version
	s = newStore(t, key)
	c := quick(t, s, key)
	if _, err := c.submit(context.Background(), onePack(), time.Minute, 0); err != nil {
		t.Fatal(err)
	}
	p := onePack()
	p.data = []byte("another package")
	if _, err := c.submit(context.Background(), p, time.Minute, 0); err == nil || !strings.Contains(err.Error(), "version_exists") {
		t.Fatalf("another package: %v", err)
	}
}

// An upload URL is a secret while it lives: no failure may print it.
func TestAFailedUploadDoesNotPrintItsURL(t *testing.T) {
	_, key := testKey(t, "maktaba-developer")
	s := newStore(t, key)
	s.fault = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPut {
			return false
		}
		c, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = c.Close()
		}
		return true
	}
	_, err := quick(t, s, key).submit(context.Background(), onePack(), time.Minute, 0)
	if err == nil || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "/up/") {
		t.Fatalf("%v", err)
	}
}

func TestTheRequestGoesToOneHTTPSOrigin(t *testing.T) {
	_, key := testKey(t, "maktaba-developer")
	for _, bad := range []string{"http://plugins.maktaba.tv", "https://plugins.maktaba.tv/x", "plugins.maktaba.tv", ""} {
		if _, err := newClient(bad, key); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if _, err := newClient(StoreURL, key); err != nil {
		t.Fatal(err)
	}
	s := newStore(t, key)
	s.fault = func(w http.ResponseWriter, r *http.Request) bool {
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
		return true
	}
	if _, err := quick(t, s, key).submit(context.Background(), onePack(), time.Minute, 0); err == nil || s.calls != 1 {
		t.Fatalf("%d requests: %v", s.calls, err)
	}
}

// The store reads the same vector (store/test/workers/releases.test.ts): the two write and
// check one format.
func TestTheSignedRequestIsTheStoresFormat(t *testing.T) {
	raw, err := os.ReadFile("../../../shared/plugins/testdata/developer-request.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Label, Store, Method, Path, Nonce, Body, Authorization string
		TS                                                     int64
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	_, key := testKey(t, v.Label)
	c, err := newClient(v.Store, key)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.authorization(v.Method, v.Path, []byte(v.Body), time.Unix(v.TS, 0), v.Nonce); got != v.Authorization {
		t.Fatalf("got  %s\nwant %s", got, v.Authorization)
	}
}

// A reviewer can build the package from the archive the release sends with it.
func TestTheSourceArchiveBuildsThePackage(t *testing.T) {
	dir, keyFile, _ := packages(t)
	// the packages are the working tree's and the archive a commit's
	if b, err := exec.Command("git", append([]string{"-C", "../../..", "status", "--porcelain", "--", "plugins/first-party"}, sourcePaths...)...).Output(); err != nil || len(b) > 0 {
		t.Skipf("the plugins' source has changes not committed: %v %s", err, b)
	}
	for _, id := range []string{"tv.maktaba.review", "tv.maktaba.livetv-slots"} {
		fp := firstparty.ByID(id)
		b, err := sourceArchive(context.Background(), "../../..", "HEAD", fp.Folder)
		if err != nil {
			t.Fatal(err)
		}
		if len(b) > 5<<20 {
			t.Errorf("%s: a source archive of %d bytes", id, len(b))
		}
		dec, err := zstd.NewReader(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		src := t.TempDir()
		tar := exec.Command("tar", "-x", "-C", src)
		tar.Stdin = dec
		if o, err := tar.CombinedOutput(); err != nil {
			t.Fatalf("tar: %v: %s", err, o)
		}
		dec.Close()
		out := t.TempDir()
		if o, err := exec.Command("python3", filepath.Join(src, "tools/plugins/build.py"), "--version", version, "--developer-key", keyFile, "--out", out).CombinedOutput(); err != nil {
			t.Fatalf("%s: build.py in the archive: %v: %s", id, err, o)
		}
		name := firstparty.PackageName(id, version)
		want, _ := os.ReadFile(filepath.Join(dir, name))
		got, _ := os.ReadFile(filepath.Join(out, name))
		if len(got) == 0 || !bytes.Equal(got, want) {
			t.Fatalf("%s: the archive builds another package", name)
		}
	}
}
