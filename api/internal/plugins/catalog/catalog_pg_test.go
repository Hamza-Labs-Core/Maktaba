package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	svc "github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/shared/go/ports"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginsig"
)

// Story 54.17 on Postgres with a fake CDN serving lists signed by TEST keys (made from public
// labels; no real build trusts them): the kill switch within one poll, warn and delist,
// rollbacks and mismatched heads refused, an expired list, updates and a bad download.

func signer(label string) pluginsig.Signer {
	seed := sha256.Sum256([]byte("maktaba-plugins TEST KEY, never for production: " + label))
	return pluginsig.NewSigner(seed[:])
}

type cdn struct {
	mu    sync.Mutex
	files map[string][]byte
	gets  []string
}

func (c *cdn) Get(_ context.Context, name string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gets = append(c.gets, name)
	b, ok := c.files[name]
	if !ok {
		return nil, errors.New("404")
	}
	return b, nil
}

type kit struct {
	t     *testing.T
	db    *sql.DB
	root  pluginsig.Signer
	store pluginsig.Signer
	cdn   *cdn
	svc   *Service
	now   time.Time
	holds []string
	rev   int64
	cat   int64
	// price is the catalog's price for dev.example.p ("" is free)
	price string
}

func newKit(t *testing.T) *kit {
	t.Helper()
	db, _ := clustertest.ScratchDB(t)
	k := &kit{t: t, db: db, root: signer("root-1"), store: signer("store-1"), cdn: &cdn{files: map[string][]byte{}},
		now: time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)}
	raw, err := pluginsig.SignEnvelope(pluginsig.KindRoot, pluginsig.RootSigned{Version: 1, Threshold: 1,
		Keys: []pluginsig.RootKey{{ID: k.root.ID, Public: k.root.Public()}}}, k.root)
	if err != nil {
		t.Fatal(err)
	}
	root, err := pluginsig.ParseRoot(raw)
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := pluginsig.SignEnvelope(pluginsig.KindStoreKeys, pluginsig.StoreKeysSigned{Version: 1,
		Expires: pluginsig.FormatTime(k.now.Add(300 * 24 * time.Hour)), Keys: []pluginsig.StoreKey{{ID: k.store.ID,
			Public: k.store.Public(), Use: pluginsig.UseStore, NotBefore: pluginsig.FormatTime(k.now.Add(-30 * 24 * time.Hour)),
			NotAfter: pluginsig.FormatTime(k.now.Add(365 * 24 * time.Hour))}}}, k.root)
	k.cdn.files["store-keys.json"] = keys
	k.svc = &Service{DB: db, Store: k.cdn, StateDir: t.TempDir(), Root: root, Now: func() time.Time { return k.now },
		Hold: func(_ context.Context, id string, held bool, by string) error {
			if held {
				k.holds = append(k.holds, id+":"+by)
			}
			return nil
		}}
	return k
}

func (k *kit) install(id, version, devKey string) {
	k.t.Helper()
	if _, err := k.db.Exec(`INSERT INTO plugin_installs (plugin_id, version, digest, path, manifest, review_level, developer_key_id)
		VALUES ($1, $2, $3, '/x', '{"capabilities":{"required":[],"optional":["tags.write"]}}', 'reviewed', $4)`, id, version, strings.Repeat("d", 64), devKey); err != nil {
		k.t.Fatal(err)
	}
}

// publish signs a revocation list (version k.rev+1) and its head.
func (k *kit) publish(entries ...pluginsig.RevocationEntry) []byte {
	k.t.Helper()
	k.rev++
	if entries == nil {
		entries = []pluginsig.RevocationEntry{}
	}
	raw, err := pluginsig.SignEnvelope(pluginsig.KindRevoked, pluginsig.RevokedSigned{Version: k.rev, Issued: pluginsig.FormatTime(k.now.Add(-time.Minute)),
		Expires: pluginsig.FormatTime(k.now.Add(47 * time.Hour)), Entries: entries}, k.store)
	if err != nil {
		k.t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	head, _ := pluginsig.SignEnvelope(pluginsig.KindRevokedHead, pluginsig.RevokedHeadSigned{Version: k.rev,
		Issued: pluginsig.FormatTime(k.now.Add(-time.Minute)), SHA256: hex.EncodeToString(sum[:])}, k.store)
	k.cdn.files["revoked.json"], k.cdn.files["revoked-head.json"] = raw, head
	return raw
}

func entry(id, versions, action string) pluginsig.RevocationEntry {
	return pluginsig.RevocationEntry{PluginID: id, Versions: versions, Action: action, ReasonCode: "malware", Issued: "2026-11-06T11:00:00Z"}
}

func (k *kit) revoked(id string) (bool, string) {
	k.t.Helper()
	var r bool
	var rev sql.NullString
	if err := k.db.QueryRow(`SELECT revoked, revocation::text FROM plugin_installs WHERE plugin_id = $1`, id).Scan(&r, &rev); err != nil {
		k.t.Fatal(err)
	}
	return r, rev.String
}

// T01, T02: a disable reaches a home within one head poll (5 minutes, the edge's 60 s, the
// jitter: under 7 minutes); the plugin is held and admins told; Start is refused. The home
// talks to the CDN only: no cloud host, no store link.
func TestDisableHoldsWithinOnePoll(t *testing.T) {
	k := newKit(t)
	ctx := context.Background()
	k.install("dev.example.p", "1.2.0", "")
	k.install("dev.example.fine", "2.0.0", "")
	k.publish()
	if err := k.svc.Load(ctx); err != nil {
		t.Fatal(err)
	}
	k.svc.Tick(ctx) // the first pass fetches the list
	if r, _ := k.revoked("dev.example.p"); r {
		t.Fatal("revoked before any entry")
	}
	k.publish(entry("dev.example.p", "<1.3.0", pluginsig.ActionDisable))
	published := k.now
	k.now = k.now.Add(HeadEvery + HeadJitter + time.Minute) // the next poll, the edge cache spent
	k.svc.Tick(ctx)
	if r, _ := k.revoked("dev.example.p"); !r {
		t.Fatal("not revoked after the next poll")
	}
	if k.now.Sub(published) > 7*time.Minute {
		t.Fatalf("took %s", k.now.Sub(published))
	}
	if len(k.holds) != 1 || k.holds[0] != "dev.example.p:"+HoldRevoked {
		t.Fatalf("holds %v", k.holds)
	}
	if r, _ := k.revoked("dev.example.fine"); r {
		t.Fatal("another plugin was revoked")
	}
	var n int
	_ = k.db.QueryRow(`SELECT count(*) FROM notifications WHERE title_key = 'notify.plugins.revoked' AND subject = 'dev.example.p'`).Scan(&n)
	if n != 1 {
		t.Fatalf("%d notices", n)
	}
	// the same list again: nothing more
	k.now = k.now.Add(HeadEvery)
	k.svc.Tick(ctx)
	if len(k.holds) != 1 {
		t.Fatalf("held again: %v", k.holds)
	}
	l := &plugins.Lifecycle{DB: k.db}
	for _, ch := range []svc.Change{{ID: "plugin.dev.example.p", Want: "enabled"}, {ID: "plugin.dev.example.p", Hold: new(bool)}} {
		err := l.Check(ctx, ch)
		var p *plugins.Problem
		if !errors.As(err, &p) || p.Code != CodeRevoked || p.Status != http.StatusConflict {
			t.Fatalf("start or enable a revoked plugin: %v", err)
		}
	}
	for _, g := range k.cdn.gets {
		if strings.Contains(g, "/") {
			t.Fatalf("a request for %s", g)
		}
	}
}

// T02: the HTTP store asks only the CDN's host, with nothing identifying but the version.
func TestOnlyTheCDNIsAsked(t *testing.T) {
	var hosts []string
	var agents []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/revoked-head.json") { // a stray request: not the store's
			http.NotFound(w, r)
			return
		}
		hosts = append(hosts, r.Host)
		agents = append(agents, r.UserAgent()+"|"+r.Header.Get("Authorization")+"|"+r.Header.Get("Cookie"))
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	s := &HTTPStore{Base: srv.URL, Version: "0.7.0"}
	_, _ = s.Get(context.Background(), "revoked-head.json")
	u, _ := url.Parse(srv.URL)
	if len(hosts) != 1 || hosts[0] != u.Host || agents[0] != "Maktaba/0.7.0||" {
		t.Fatalf("hosts %v agents %v", hosts, agents)
	}
}

// T03: warn keeps it running with a warning; delist changes nothing installed; a lifted
// entry clears revoked (the hold stays for the admin) with a notice.
func TestWarnDelistAndLift(t *testing.T) {
	k := newKit(t)
	ctx := context.Background()
	k.install("dev.example.w", "1.0.0", "")
	k.install("dev.example.d", "1.0.0", "")
	k.install("dev.example.k", "1.0.0", "key-of-a-bad-dev")
	k.publish(entry("dev.example.w", "*", pluginsig.ActionWarn), entry("dev.example.d", "*", pluginsig.ActionDelist),
		pluginsig.RevocationEntry{PluginID: "dev.example.k", Versions: "*", DeveloperKeyID: "key-of-a-bad-dev", Action: pluginsig.ActionDisable, ReasonCode: "key_compromised", Issued: "2026-11-06T11:00:00Z"})
	if err := k.svc.Load(ctx); err != nil {
		t.Fatal(err)
	}
	k.svc.Tick(ctx)
	if r, rev := k.revoked("dev.example.w"); r || !strings.Contains(rev, `"warn"`) {
		t.Fatalf("warn: %v %s", r, rev)
	}
	if r, _ := k.revoked("dev.example.d"); r {
		t.Fatal("delist revoked an installed copy")
	}
	if r, _ := k.revoked("dev.example.k"); !r {
		t.Fatal("a disable by developer key did not apply")
	}
	k.publish(entry("dev.example.w", "*", pluginsig.ActionWarn))
	k.now = k.now.Add(HeadEvery)
	k.svc.Tick(ctx)
	if r, rev := k.revoked("dev.example.k"); r || rev != "" {
		t.Fatalf("lifted: %v %s", r, rev)
	}
	var n int
	_ = k.db.QueryRow(`SELECT count(*) FROM notifications WHERE title_key = 'notify.plugins.revocation_lifted'`).Scan(&n)
	if n != 1 {
		t.Fatalf("%d lifted notices", n)
	}
}

// T04 and the ACs: a head naming another list keeps the current one; an older list is
// refused and the newer kept.
func TestHeadMismatchAndRollbackAreRefused(t *testing.T) {
	k := newKit(t)
	ctx := context.Background()
	k.install("dev.example.p", "1.0.0", "")
	k.publish(entry("dev.example.p", "*", pluginsig.ActionDisable))
	_ = k.svc.Load(ctx)
	k.svc.Tick(ctx)
	newer := k.cdn.files["revoked.json"]
	// a new head, but the CDN still serves the old list under it
	k.publish()
	k.cdn.files["revoked.json"] = newer
	k.now = k.now.Add(HeadEvery)
	if err := k.svc.PollHead(ctx); err == nil {
		t.Fatal("a head naming another list was accepted")
	} else if code, _ := pluginsig.CodeOf(err); code != pluginsig.CodeRevocationHead {
		t.Fatalf("got %v", err)
	}
	if r, _ := k.revoked("dev.example.p"); !r {
		t.Fatal("the current list was dropped")
	}
	// an older list, validly signed
	old, _ := pluginsig.SignEnvelope(pluginsig.KindRevoked, pluginsig.RevokedSigned{Version: 1, Issued: pluginsig.FormatTime(k.now.Add(-time.Hour)),
		Expires: pluginsig.FormatTime(k.now.Add(40 * time.Hour)), Entries: []pluginsig.RevocationEntry{}}, k.store)
	k.cdn.files["revoked.json"] = old
	if err := k.svc.FetchRevoked(ctx, nil); err == nil {
		t.Fatal("an older list was accepted")
	} else if code, _ := pluginsig.CodeOf(err); code != pluginsig.CodeRevocationRollback {
		t.Fatalf("got %v", err)
	}
	if r, _ := k.revoked("dev.example.p"); !r {
		t.Fatal("the rollback lifted the revocation")
	}
	// the state survives a restart from the database even when the file is lost
	k.svc.StateDir = t.TempDir()
	if st := k.svc.State(ctx); st.RevokedVersion != 1 {
		t.Fatalf("state from Postgres: %+v", st)
	}
}

type installer struct {
	calls     []string
	published []plugins.InstallRequest
	err       error
}

func (f *installer) Install(_ context.Context, req plugins.InstallRequest, _ svc.Actor) (*plugins.InstallResult, error) {
	f.calls = append(f.calls, req.ExpectID)
	return &plugins.InstallResult{PluginID: req.ExpectID}, f.err
}

func (f *installer) InstallPublished(_ context.Context, req plugins.InstallRequest, _ svc.Actor) (*plugins.InstallResult, error) {
	f.published = append(f.published, req)
	return &plugins.InstallResult{PluginID: req.ExpectID}, f.err
}

func (k *kit) catalog(versions ...pluginsig.CatalogVersion) {
	k.t.Helper()
	k.catalogOf("dev.example.p", versions...)
}

func (k *kit) catalogOf(id string, versions ...pluginsig.CatalogVersion) {
	k.t.Helper()
	k.cat++
	raw, err := pluginsig.SignEnvelope(pluginsig.KindCatalog, pluginsig.CatalogSigned{Version: k.cat, Issued: pluginsig.FormatTime(k.now.Add(-time.Minute)),
		Expires: pluginsig.FormatTime(k.now.Add(6 * 24 * time.Hour)), APIMajor: 1, Plugins: []pluginsig.CatalogPlugin{{
			ID: id, Developer: "Dev", Names: map[string]string{"en": "P", "ar": "ب"}, Summaries: map[string]string{"en": "", "ar": ""},
			Tags: []string{}, Price: k.priceOr(), Machine: []string{}, Versions: versions}}}, k.store)
	if err != nil {
		k.t.Fatal(err)
	}
	k.cdn.files["catalog-1.json"] = raw
}

func (k *kit) priceOr() string {
	if k.price == "" {
		return "free"
	}
	return k.price
}

func (k *kit) version(v string, body []byte, caps ...string) pluginsig.CatalogVersion {
	sum := sha256.Sum256(body)
	h := hex.EncodeToString(sum[:])
	k.cdn.files[h+".mkplugin"] = body
	if caps == nil {
		caps = []string{"tags.write"}
	}
	return pluginsig.CatalogVersion{Version: v, SHA256: h, Size: int64(len(body)), URL: "https://plugins-cdn.maktaba.tv/" + h + ".mkplugin",
		Maktaba: ">=0.6.0, <0.9.0", PluginAPI: "1.0", Platforms: []string{"any"}, Capabilities: caps, ReviewLevel: "reviewed", Released: "2026-11-01T00:00:00Z"}
}

// T05: auto-update applies a version that adds nothing at night; one that adds a capability
// waits for the admin ("Needs your approval"); T07: a package whose sha256 is not the
// catalog's is refused and never installed.
func TestUpdatesAndDownloads(t *testing.T) {
	k := newKit(t)
	ctx := context.Background()
	k.install("dev.example.p", "1.0.0", "")
	k.publish()
	_ = k.svc.Load(ctx)
	k.svc.Tick(ctx)
	f := &installer{}
	k.svc.SetAuto(&Auto{L: f, Server: "0.7.0", Platform: "darwin-arm64"})
	k.catalog(k.version("1.0.0", []byte("one")), k.version("1.1.0", []byte("one-one"), "tags.write", "transcript.read"))
	if err := k.svc.FetchCatalog(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := k.db.Exec(`UPDATE plugin_installs SET auto_update = true`); err != nil {
		t.Fatal(err)
	}
	k.now = time.Date(2026, 11, 7, 3, 0, 0, 0, time.UTC)
	k.svc.NightlyUpdates(ctx)
	if len(f.calls) != 0 || k.svc.NeedsApproval(ctx, "dev.example.p") != "1.1.0" {
		t.Fatalf("an update adding a capability: calls %v, needs %q", f.calls, k.svc.NeedsApproval(ctx, "dev.example.p"))
	}
	k.publish() // a fresh list for the night
	_ = k.svc.FetchRevoked(ctx, nil)
	k.catalog(k.version("1.0.0", []byte("one")), k.version("1.2.0", []byte("one-two")))
	if err := k.svc.FetchCatalog(ctx); err != nil {
		t.Fatal(err)
	}
	k.svc.NightlyUpdates(ctx)
	if len(f.calls) != 1 {
		t.Fatalf("a plain update at night: %v", f.calls)
	}
	// by day nothing applies
	k.now = time.Date(2026, 11, 7, 13, 0, 0, 0, time.UTC)
	k.svc.NightlyUpdates(ctx)
	if len(f.calls) != 1 {
		t.Fatalf("by day: %v", f.calls)
	}
	// a CDN serving the wrong bytes under a sha256
	v := k.version("1.3.0", []byte("good"))
	k.catalog(v)
	_ = k.svc.FetchCatalog(ctx)
	k.cdn.files[v.SHA256+".mkplugin"] = []byte("evil")
	_, err := k.svc.InstallFromStore(ctx, f, "dev.example.p", "1.3.0", nil, svc.Actor{By: "owner"})
	var p *Problem
	if !errors.As(err, &p) || p.Code != "package_digest_mismatch" || len(f.calls) != 1 {
		t.Fatalf("a bad download: %v (calls %v)", err, f.calls)
	}
}

// home is what Browse asks of this home's Maktaba plugins.
type home struct {
	in      map[string]string
	bundled bool
}

func (h home) PublishedInstalled(context.Context) (map[string]string, error) { return h.in, nil }
func (h home) IsBundled(string) bool                                         { return h.bundled }

// Stories 54.45 and 54.46: a Maktaba plugin in the catalog is marked as Maktaba's, installed
// by its own component's state, never offered an update of its own, and installs by the
// Maktaba rule with no grant sent; the package it came in keeps the lists fetched.
func TestAMaktabaPluginInTheCatalog(t *testing.T) {
	const id = "tv.maktaba.subtitles"
	k := newKit(t)
	ctx := context.Background()
	k.publish()
	_ = k.svc.Load(ctx)
	_ = k.svc.FetchRevoked(ctx, nil)
	k.catalogOf(id, k.version("0.7.0", []byte("sub")), k.version("0.7.1", []byte("next")))
	_ = k.svc.FetchCatalog(ctx)
	one := func() Entry {
		t.Helper()
		v, err := k.svc.Browse(ctx, "0.7.0", "darwin-arm64", false)
		if err != nil || len(v.Plugins) != 1 {
			t.Fatalf("browse: %+v %v", v, err)
		}
		return v.Plugins[0]
	}
	k.svc.Published = home{in: map[string]string{}, bundled: true}
	if e := one(); !e.Maktaba || !e.Bundled || e.Installed != "" {
		t.Fatalf("removed, and carried by the release: %+v", e)
	}
	k.svc.Published = home{in: map[string]string{id: "0.7.0"}}
	if e := one(); !e.Maktaba || e.Bundled || e.Installed != "0.7.0" || e.Update != "" {
		t.Fatalf("installed from the store: %+v", e)
	}
	f := &installer{}
	if _, err := k.svc.InstallFromStore(ctx, f, id, "0.7.0", &plugins.InstallRequest{Enable: true, GrantsSet: true,
		Grants: []string{"tags.write"}}, svc.Actor{By: "owner"}); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 0 || len(f.published) != 1 || !f.published[0].Enable || f.published[0].ExpectID != id || f.published[0].Grants != nil {
		t.Fatalf("installs %v, published %+v", f.calls, f.published)
	}
	// the loop runs while a store package is here, though no third-party plugin is
	if _, err := k.db.Exec(`DELETE FROM app_settings WHERE key = 'plugins.browse_opened_at'`); err != nil {
		t.Fatal(err)
	}
	if k.svc.Active(ctx) {
		t.Fatal("active with nothing installed")
	}
	if _, err := k.db.Exec(`INSERT INTO app_settings (key, value) VALUES ($1, '{}')`, plugins.StorePackageKey+id); err != nil {
		t.Fatal(err)
	}
	if !k.svc.Active(ctx) {
		t.Fatal("not active with a store package installed")
	}
}

// Story 54.45: a tagged release's server says v0.7.0 and its packages 0.7.0: they are the same
// version.
func TestATaggedServerInstallsItsOwnVersion(t *testing.T) {
	const id = "tv.maktaba.subtitles"
	k := newKit(t)
	ctx := context.Background()
	k.publish()
	_ = k.svc.FetchRevoked(ctx, nil)
	k.catalogOf(id, k.version("0.7.0", []byte("sub")))
	_ = k.svc.FetchCatalog(ctx)
	f := &installer{}
	if _, err := k.svc.InstallFromStore(ctx, f, id, "v0.7.0", nil, svc.Actor{By: "owner"}); err != nil || len(f.published) != 1 {
		t.Fatalf("install on v0.7.0: %v, published %+v", err, f.published)
	}
	k.svc.Published = home{in: map[string]string{}}
	if v, err := k.svc.Browse(ctx, "v0.7.0", "darwin-arm64", false); err != nil || len(v.Plugins) != 1 || v.Plugins[0].Newest == nil {
		t.Fatalf("browse on v0.7.0: %+v %v", v, err)
	}
	if cmpVersion("v0.7.0", "0.7.0") != 0 || cmpVersion("0.7.1", "v0.7.0") != 1 || cmpVersion("v0.7.0", "0.7.1") != -1 {
		t.Fatal("a version with its v is not compared as the version")
	}
}

// Stories 54.17 §1 and 54.45: the first install of a home that never opened Browse fetches the
// lists it is checked against, and wakes the idle loop, which then keeps fetching them.
func TestAFirstInstallFetchesTheListsAndWakesTheLoop(t *testing.T) {
	const id = "tv.maktaba.subtitles"
	k := newKit(t)
	ctx, stop := context.WithCancel(context.Background())
	k.publish()
	k.catalogOf(id, k.version("0.7.0", []byte("sub")))
	heads := func() int {
		k.cdn.mu.Lock()
		defer k.cdn.mu.Unlock()
		n := 0
		for _, g := range k.cdn.gets {
			if g == "revoked-head.json" {
				n++
			}
		}
		return n
	}
	done := make(chan struct{})
	go func() { defer close(done); k.svc.Run(ctx) }()
	defer func() { stop(); <-done }()
	time.Sleep(200 * time.Millisecond) // the loop looked once, and is idle
	k.cdn.mu.Lock()
	if len(k.cdn.gets) != 0 {
		t.Errorf("an idle home fetched %v", k.cdn.gets)
	}
	k.cdn.mu.Unlock()

	f := &installer{}
	if _, err := k.svc.InstallFromStore(ctx, f, id, "0.7.0", nil, svc.Actor{By: "owner"}); err != nil || len(f.published) != 1 {
		t.Fatalf("a first install: %v, published %+v", err, f.published)
	}
	if !k.svc.Active(ctx) {
		t.Fatal("the loop is not active after an install from the store")
	}
	for end := time.Now().Add(10 * time.Second); heads() == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the idle loop did not wake")
		}
	}
}

// The first time Browse opens, the plugins it shows can be installed: it does not wait for the
// loop to fetch the withdrawn list.
func TestAFirstBrowseCanInstall(t *testing.T) {
	k := newKit(t)
	k.publish()
	k.catalog(k.version("0.7.0", []byte("x")))
	v, err := k.svc.Browse(context.Background(), "0.7.0", "darwin-arm64", false)
	if err != nil || !v.Trust.StoreInstallsOK || len(v.Plugins) != 1 {
		t.Fatalf("a first Browse: %+v %v", v, err)
	}
}

// A version published since this home last looked is fetched for its install; a catalog that
// cannot be reached is said to be so, and is not a plugin the store does not list.
func TestAnInstallLooksAgainForAVersionItLacks(t *testing.T) {
	k := newKit(t)
	ctx := context.Background()
	k.publish()
	_ = k.svc.FetchRevoked(ctx, nil)
	k.catalog(k.version("1.0.0", []byte("old")))
	_ = k.svc.FetchCatalog(ctx)
	code := func(version string) string {
		t.Helper()
		_, err := k.svc.InstallFromStore(ctx, &installer{}, "dev.example.p", version, nil, svc.Actor{By: "owner"})
		var p *Problem
		if errors.As(err, &p) {
			return p.Code
		}
		if err != nil {
			t.Fatal(err)
		}
		return ""
	}
	k.catalog(k.version("1.0.0", []byte("old")), k.version("1.1.0", []byte("new")))
	if c := code("1.1.0"); c != "" {
		t.Fatalf("a version published since: %s", c)
	}
	if c := code("9.9.9"); c != CodeDelisted {
		t.Fatalf("a version the store never had: %s", c)
	}
	delete(k.cdn.files, "catalog-1.json")
	if c := code("1.2.0"); c != CodeDownloadFailed {
		t.Fatalf("the catalog cannot be reached: %s", c)
	}
	// what is kept still installs while the store's list is out of reach
	if c := code("1.0.0"); c != "" {
		t.Fatalf("a version the kept catalog has: %s", c)
	}
}

// The ACs on an expired list: plugins keep running, the warning shows, store installs wait.
func TestAnExpiredListWarnsAndStoreInstallsWait(t *testing.T) {
	k := newKit(t)
	ctx := context.Background()
	k.install("dev.example.p", "1.0.0", "")
	k.publish()
	_ = k.svc.Load(ctx)
	k.svc.Tick(ctx)
	k.catalog(k.version("1.1.0", []byte("x")))
	_ = k.svc.FetchCatalog(ctx)
	k.now = k.now.Add(5 * 24 * time.Hour) // the list expired 3 days ago; no network
	k.cdn.files = map[string][]byte{}
	k.svc.Tick(ctx)
	tr := k.svc.Trust(ctx)
	if !tr.RevokedExpired || tr.StoreInstallsOK {
		t.Fatalf("trust %+v", tr)
	}
	if r, _ := k.revoked("dev.example.p"); r {
		t.Fatal("an expired list stopped a plugin")
	}
	_, err := k.svc.InstallFromStore(ctx, &installer{}, "dev.example.p", "1.1.0", nil, svc.Actor{By: "owner"})
	var p *Problem
	if !errors.As(err, &p) || p.Code != CodeListExpired {
		t.Fatalf("a store install with an expired list: %v", err)
	}
}

func TestMatchVersions(t *testing.T) {
	for _, c := range []struct {
		rng, v string
		want   bool
	}{{"*", "9.9.9", true}, {"<1.3.0", "1.2.0", true}, {"<1.3.0", "1.3.0", false}, {">=1.0.0, <2.0.0", "1.5.1", true}, {"1.2.0", "1.2.0", true}, {"1.2.0", "1.2.1", false}} {
		if MatchVersions(c.rng, c.v) != c.want {
			t.Errorf("%s %s", c.rng, c.v)
		}
	}
}

// 54.15 §10: a linked home reports its installed plugins once a day (the hook is nil for an
// unlinked home or with telemetry off).
func TestSeenOnceADay(t *testing.T) {
	k := newKit(t)
	ctx := context.Background()
	k.install("dev.example.p", "1.0.0", "")
	k.publish()
	var sent [][]SeenPlugin
	k.svc.Seen = func(_ context.Context, l []SeenPlugin) error { sent = append(sent, l); return nil }
	_ = k.svc.Load(ctx)
	k.svc.Tick(ctx)
	k.now = k.now.Add(HeadEvery)
	k.svc.Tick(ctx)
	if len(sent) != 1 || len(sent[0]) != 1 || sent[0][0].ID != "dev.example.p" {
		t.Fatalf("sent %v", sent)
	}
	k.now = k.now.Add(SeenEvery)
	k.svc.Tick(ctx)
	if len(sent) != 2 {
		t.Fatalf("sent %d times", len(sent))
	}
}

// catalogBy signs a one-plugin catalog of the given version with the given key.
func (k *kit) catalogBy(by pluginsig.Signer, version int64, name string) []byte {
	k.t.Helper()
	raw, err := pluginsig.SignEnvelope(pluginsig.KindCatalog, pluginsig.CatalogSigned{Version: version, Issued: pluginsig.FormatTime(k.now.Add(-time.Minute)),
		Expires: pluginsig.FormatTime(k.now.Add(6 * 24 * time.Hour)), APIMajor: 1, Plugins: []pluginsig.CatalogPlugin{{
			ID: "dev.example.p", Developer: "Dev", Names: map[string]string{"en": name, "ar": name}, Summaries: map[string]string{"en": "", "ar": ""},
			Tags: []string{}, Price: "free", Machine: []string{}, Versions: []pluginsig.CatalogVersion{}}}}, by)
	if err != nil {
		k.t.Fatal(err)
	}
	return raw
}

// The hostile catalogs (54.14's list, through the home's loop): unsigned, signed by a key the
// store never had, signed by a store key the root has since removed, an older version and the
// same version with other content are each refused; the kept catalog stays the good one.
func TestHostileCatalogsAreRefused(t *testing.T) {
	k := newKit(t)
	ctx := context.Background()
	k.install("dev.example.p", "1.0.0", "")
	k.publish()
	_ = k.svc.Load(ctx)
	k.svc.Tick(ctx)
	k.cdn.files["catalog-1.json"] = k.catalogBy(k.store, 5, "good")
	if err := k.svc.FetchCatalog(ctx); err != nil {
		t.Fatal(err)
	}
	kept := func() {
		t.Helper()
		if c := k.svc.Catalog(); c == nil || c.Version != 5 || c.Plugins[0].Names["en"] != "good" {
			t.Fatalf("the kept catalog changed: %+v", c)
		}
		if st := k.svc.State(ctx); st.CatalogVersion(1) != 5 {
			t.Fatalf("the newest-seen catalog moved: %+v", st)
		}
	}
	refused := func(what string, raw []byte, want string) {
		t.Helper()
		k.cdn.files["catalog-1.json"] = raw
		err := k.svc.FetchCatalog(ctx)
		if err == nil {
			t.Fatalf("%s: accepted", what)
		}
		if code, _ := pluginsig.CodeOf(err); want != "" && code != want {
			t.Fatalf("%s: %v", what, err)
		}
		kept()
	}

	var env map[string]any
	if err := json.Unmarshal(k.catalogBy(k.store, 6, "unsigned"), &env); err != nil {
		t.Fatal(err)
	}
	env["signatures"] = []any{}
	unsigned, _ := json.Marshal(env)
	refused("an unsigned catalog", unsigned, pluginsig.CodeSignatureInvalid)
	refused("a catalog signed by a stranger", k.catalogBy(signer("evil"), 6, "evil"), pluginsig.CodeSignatureInvalid)
	refused("an older catalog", k.catalogBy(k.store, 4, "old"), pluginsig.CodeCatalogRollback)
	refused("the same version, other content", k.catalogBy(k.store, 5, "swapped"), pluginsig.CodeCatalogRollback)

	// the root rotates the store's key: store-1 is gone, store-2 signs
	s2 := signer("store-2")
	keys, _ := pluginsig.SignEnvelope(pluginsig.KindStoreKeys, pluginsig.StoreKeysSigned{Version: 2,
		Expires: pluginsig.FormatTime(k.now.Add(300 * 24 * time.Hour)), Keys: []pluginsig.StoreKey{{ID: s2.ID,
			Public: s2.Public(), Use: pluginsig.UseStore, NotBefore: pluginsig.FormatTime(k.now.Add(-time.Hour)),
			NotAfter: pluginsig.FormatTime(k.now.Add(365 * 24 * time.Hour))}}}, k.root)
	k.cdn.files["store-keys.json"] = keys
	refused("a catalog signed by the removed store key", k.catalogBy(k.store, 7, "removed"), pluginsig.CodeSignatureInvalid)
	k.cdn.files["catalog-1.json"] = k.catalogBy(s2, 7, "rotated")
	if err := k.svc.FetchCatalog(ctx); err != nil {
		t.Fatalf("the new key's catalog: %v", err)
	}
}

// Offline (serve --offline, MAKTABA_OFFLINE=1, #668): the loop asks the CDN nothing and sends
// no seen report; the kept list ages into the expired warning and stops no plugin (N10, H10);
// a store install and the nightly update wait (store_offline); the CDN client refuses too.
func TestOfflineFetchesNothing(t *testing.T) {
	k := newKit(t)
	ctx := context.Background()
	k.install("dev.example.p", "1.0.0", "")
	k.publish()
	_ = k.svc.Load(ctx)
	k.svc.Tick(ctx)
	k.catalog(k.version("1.1.0", []byte("x")))
	_ = k.svc.FetchCatalog(ctx)
	seen := 0
	k.svc.Seen = func(context.Context, []SeenPlugin) error { seen++; return nil }
	off := true
	k.svc.Offline = func() bool { return off }
	before := len(k.cdn.gets)
	for i := 0; i < 12; i++ {
		k.now = k.now.Add(HeadEvery)
		k.svc.Tick(ctx)
	}
	k.now = k.now.Add(5 * 24 * time.Hour)
	k.svc.Tick(ctx)
	k.svc.NightlyUpdates(ctx)
	if n := len(k.cdn.gets) - before; n != 0 || seen != 0 {
		t.Fatalf("offline: %d CDN request(s), %d seen report(s)", n, seen)
	}
	tr := k.svc.Trust(ctx)
	if !tr.Offline || !tr.RevokedExpired || tr.StoreInstallsOK || strings.Contains(tr.LastError, CodeOffline) {
		t.Fatalf("offline trust %+v", tr)
	}
	if r, _ := k.revoked("dev.example.p"); r {
		t.Fatal("offline, an expired list stopped a plugin")
	}
	_, err := k.svc.InstallFromStore(ctx, &installer{}, "dev.example.p", "1.1.0", nil, svc.Actor{By: "owner"})
	var p *Problem
	if !errors.As(err, &p) || p.Code != CodeOffline {
		t.Fatalf("a store install offline: %v", err)
	}
	t.Setenv(ports.EnvOffline, "1")
	if _, err := (&HTTPStore{Base: "http://127.0.0.1:1"}).Get(ctx, "revoked-head.json"); err == nil || !strings.HasPrefix(err.Error(), CodeOffline) {
		t.Fatalf("the CDN client offline: %v", err)
	}
	// back online, the loop fetches again
	off = false
	k.publish()
	k.svc.Tick(ctx)
	if len(k.cdn.gets) == before {
		t.Fatal("back online, nothing fetched")
	}
}

// Story 54.19 §6: a paid plugin's package comes through Paid (a URL the store signs against
// this home's entitlement), never from the public CDN; without Paid it cannot be installed,
// the store's refusal (entitlement_missing) is the answer, and the digest is still checked.
func TestAPaidPluginDownloadsThroughItsEntitlement(t *testing.T) {
	k := newKit(t)
	ctx := context.Background()
	k.publish()
	_ = k.svc.Load(ctx)
	k.svc.Tick(ctx)
	_ = k.svc.FetchRevoked(ctx, nil)
	k.price = "one_time"
	v := k.version("2.0.0", []byte("paid-bytes"))
	delete(k.cdn.files, v.SHA256+".mkplugin") // not on the public CDN
	k.catalog(v)
	if err := k.svc.FetchCatalog(ctx); err != nil {
		t.Fatal(err)
	}
	f := &installer{}
	var p *Problem
	if _, err := k.svc.InstallFromStore(ctx, f, "dev.example.p", "2.0.0", nil, svc.Actor{By: "owner"}); !errors.As(err, &p) || p.Code != CodePaidUnavailable {
		t.Fatalf("no Paid: %v", err)
	}
	var asked []string
	k.svc.Paid = func(_ context.Context, id, sha string) ([]byte, error) {
		asked = append(asked, id+"@"+sha)
		return nil, &Problem{Status: http.StatusForbidden, Code: "entitlement_missing", Msg: "buy it first"}
	}
	if _, err := k.svc.InstallFromStore(ctx, f, "dev.example.p", "2.0.0", nil, svc.Actor{By: "owner"}); !errors.As(err, &p) || p.Code != "entitlement_missing" || p.Status != http.StatusForbidden {
		t.Fatalf("not bought: %v", err)
	}
	k.svc.Paid = func(_ context.Context, id, sha string) ([]byte, error) {
		asked = append(asked, id+"@"+sha)
		return []byte("paid-bytes"), nil
	}
	if _, err := k.svc.InstallFromStore(ctx, f, "dev.example.p", "2.0.0", nil, svc.Actor{By: "owner"}); err != nil || len(f.calls) != 1 {
		t.Fatalf("bought: %v (calls %v)", err, f.calls)
	}
	if len(asked) != 2 || asked[1] != "dev.example.p@"+v.SHA256 {
		t.Fatalf("asked %v", asked)
	}
	// the wrong bytes are refused as from the CDN
	k.svc.Paid = func(context.Context, string, string) ([]byte, error) { return []byte("evil"), nil }
	if _, err := k.svc.InstallFromStore(ctx, f, "dev.example.p", "2.0.0", nil, svc.Actor{By: "owner"}); !errors.As(err, &p) || p.Code != "package_digest_mismatch" {
		t.Fatalf("bad bytes: %v", err)
	}
}
