package router

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/catalog"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/runner"
	sharedplugins "github.com/Hamza-Labs-Core/Maktaba/shared/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/shared/plugins/pluginsig"
)

// 54.04 T10: the plugin API is never on the TCP router; only the invocation and breaker
// routes are (and, with the components service, /api/plugins/*).
func TestP54HasNoPluginAPIOnTCP(t *testing.T) {
	r := chi.NewRouter()
	db, _ := sql.Open("postgres", "postgres://invalid/none")
	MountP54(r, P54Deps{DB: db})
	var routes []string
	_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes = append(routes, method+" "+route)
		return nil
	})
	if len(routes) != 3 {
		t.Fatalf("routes %v", routes)
	}
	for _, rt := range routes {
		if strings.Contains(rt, "/plugin-api") || !strings.Contains(rt, "/internal/plugins/") {
			t.Fatalf("route %s on TCP", rt)
		}
	}
}

// With the components service, the admin routes are mounted too (and the components
// service has the plugins' hooks).
func TestP54MountsTheAdminRoutesWithTheComponentsService(t *testing.T) {
	r := chi.NewRouter()
	db, _ := sql.Open("postgres", "postgres://invalid/none")
	svc := components.NewService(db)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	MountP54(r, P54Deps{DB: db, Components: svc, Ctx: ctx})
	n := 0
	_ = chi.Walk(r, func(_, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(route, "/api/plugins") {
			n++
		}
		return nil
	})
	// story 54.20: the panels' routes, for every signed-in user
	panels := 0
	_ = chi.Walk(r, func(_, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(route, "/api/panels") {
			panels++
		}
		return nil
	})
	if panels != 2 {
		t.Fatalf("%d panel routes", panels)
	}
	// story 62.02: the screens and actions of the first-party plugins
	screens := map[string]bool{}
	_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if route == "/api/plugin-screens" || strings.Contains(route, "/screens/") || strings.Contains(route, "/actions/") ||
			strings.HasSuffix(route, "/uploads") || strings.Contains(route, "/downloads/") {
			screens[method+" "+route] = true
		}
		return nil
	})
	for _, want := range []string{"GET /api/plugin-screens", "GET /api/plugins/{id}/screens/{screen}",
		"POST /api/plugins/{id}/actions/{name}", "POST /api/plugins/{id}/uploads", "GET /api/plugins/{id}/downloads/{token}"} {
		if !screens[want] {
			t.Errorf("%s is not mounted: %v", want, screens)
		}
	}
	if n < 15 || svc.Plugins == nil {
		t.Fatalf("%d plugin routes, hooks %v", n, svc.Plugins)
	} // story 54.44: a plugin's problems count is wired to the failures list's own rule
	// (queues.OpenCounts): no stage reads nothing, and a stage asks the database
	l, ok := svc.Plugins.(*plugins.Lifecycle)
	if !ok || l.Problems == nil {
		t.Fatalf("the plugins' lifecycle has no problems count: %T", svc.Plugins)
	}
	// story 54.53: the plugins' part of the database's work, not known before it is measured
	if l.DBUse == nil || l.DBUse().OK {
		t.Fatal("the usage answer has no database meter")
	}
	if got, err := l.Problems(ctx, nil); err != nil || len(got) != 0 {
		t.Fatalf("no stages: %v %v", got, err)
	}
	if _, err := l.Problems(ctx, []string{"subtitle_gen"}); err == nil {
		t.Fatal("the count did not ask the database (this one cannot be reached)")
	}
}

type embedStub struct{ calls int }

func (e *embedStub) EmbedTexts(context.Context, []string) (string, [][]float32, error) {
	e.calls++
	return "m", [][]float32{{1}}, nil
}

// Story 54.21: the plugin API asks the pipeline's embedder, never while search.semantic is
// off; a client without EmbedTexts leaves compute.embed unavailable.
func TestP54ComputeFollowsTheComponents(t *testing.T) {
	stub := &embedStub{}
	k := computeOf(P54Deps{Embedder: stub})
	if _, _, err := k.Embedder.EmbedTexts(context.Background(), []string{"a"}); err != nil || stub.calls != 1 {
		t.Fatalf("embed = %v (%d calls)", err, stub.calls)
	}
	if k.LLMOn != nil {
		t.Fatal("no capabilities: the language model is taken as on")
	}
	if computeOf(P54Deps{Embedder: struct{}{}}).Embedder != nil {
		t.Fatal("a client without EmbedTexts is no embedder")
	}
	caps := components.NewCapabilities(components.CapabilitiesOptions{})
	k = computeOf(P54Deps{Embedder: stub, Capabilities: caps})
	_, offSemantic := caps.Snapshot().ComponentOff("search.semantic")
	_, _, err := k.Embedder.EmbedTexts(context.Background(), []string{"a"})
	if offSemantic != errors.Is(err, plugins.ErrComputeOff) {
		t.Fatalf("search.semantic off %v, embed err %v", offSemantic, err)
	}
	_, offLLM := caps.Snapshot().ComponentOff("llm")
	if k.LLMOn(context.Background()) == offLLM {
		t.Fatalf("llm off %v, LLMOn %v", offLLM, k.LLMOn(context.Background()))
	}
}

// 54.09 §4 (#711): mounting the plugins on the home puts their job numbers on /metrics,
// read from plugin_health at the scrape.
func TestP54ExportsThePluginsJobMetrics(t *testing.T) {
	db, _ := clustertest.ScratchDB(t)
	if _, err := db.Exec(`INSERT INTO plugin_health (plugin_id, recent, jobs_done, jobs_failed)
		VALUES ('dev.example.metered', '[{"at":1,"cause":"","ms":500,"memory":2048}]', 4, 2)`); err != nil {
		t.Fatal(err)
	}
	MountP54(chi.NewRouter(), P54Deps{DB: db})
	fams, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]float64{}
	for _, f := range fams {
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "plugin" && l.GetValue() == "dev.example.metered" {
					v := m.GetGauge().GetValue()
					if m.GetCounter() != nil {
						v = m.GetCounter().GetValue()
					}
					found[f.GetName()] += v
				}
			}
		}
	}
	if found["maktaba_plugin_jobs_total"] != 6 || found["maktaba_plugin_memory_peak_bytes"] != 2048 ||
		found["maktaba_plugin_job_seconds"] != 1 {
		t.Fatalf("metrics: %v", found)
	}
}

// Story 62.03: the door the home mounts reads the review right from user_rights.
func TestP54DoorReadsTheReviewRight(t *testing.T) {
	db, _ := clustertest.ScratchDB(t)
	const u = "00000000-0000-4000-8000-000000062003"
	if _, err := db.Exec(`INSERT INTO users (id, username, pw_hash) VALUES ($1, 'reviewer', 'x')`, u); err != nil {
		t.Fatal(err)
	}
	door := pluginDoor(db, nil, nil, "", nil)
	if door.HasRight == nil {
		t.Fatal("the door has no rights source")
	}
	if ok, err := door.HasRight(context.Background(), u, "review"); err != nil || ok {
		t.Fatalf("before the grant: %v %v", ok, err)
	}
	if _, err := db.Exec(`INSERT INTO user_rights (user_id, name) VALUES ($1, 'review')`, u); err != nil {
		t.Fatal(err)
	}
	if ok, err := door.HasRight(context.Background(), u, "review"); err != nil || !ok {
		t.Fatalf("after the grant: %v %v", ok, err)
	}
}

// p54Signer is a TEST key made from a public label; no real build trusts it.
func p54Signer(label string) pluginsig.Signer {
	seed := sha256.Sum256([]byte("maktaba-plugins TEST KEY, never for production: " + label))
	return pluginsig.NewSigner(seed[:])
}

func p54Sign(kind string, signed any, by pluginsig.Signer) []byte {
	raw, err := pluginsig.SignEnvelope(kind, signed, by)
	if err != nil {
		panic(err)
	}
	return raw
}

// This test binary trusts the test root, as a build trusts its embedded one: set before any
// test runs, since the plugins' loops of every mounted router read it.
func init() {
	root := p54Signer("root-1")
	sharedplugins.PluginsRoot = p54Sign(pluginsig.KindRoot, pluginsig.RootSigned{Version: 1, Threshold: 1,
		Keys: []pluginsig.RootKey{{ID: root.ID, Public: root.Public()}}}, root)
}

// Stories 54.45 and 54.46: Browse on the mounted home knows this home's own Maktaba plugins:
// one the release carries and the home has is shown installed at the server's version, one
// that was removed is not, and both can be taken back from the release (bundled), so nothing
// offers to download what is here.
func TestP54BrowseKnowsTheHomesOwnPlugins(t *testing.T) {
	const (
		here    = "tv.maktaba.subtitles"
		removed = "tv.maktaba.livetv-slots"
		other   = "dev.example.p"
		version = "0.7.0"
	)
	now := time.Now()
	at := func(d time.Duration) string { return pluginsig.FormatTime(now.Add(d)) }
	rootKey, storeKey := p54Signer("root-1"), p54Signer("store-1")
	var listed []pluginsig.CatalogPlugin
	for _, id := range []string{here, removed, other} {
		listed = append(listed, pluginsig.CatalogPlugin{ID: id, Developer: "Test",
			Names: map[string]string{"en": "P", "ar": "ب"}, Summaries: map[string]string{"en": "", "ar": ""}, Tags: []string{},
			Price: "free", Machine: []string{}, Versions: []pluginsig.CatalogVersion{{Version: version, SHA256: strings.Repeat("a", 64),
				Size: 1, URL: "https://plugins-cdn.maktaba.tv/" + strings.Repeat("a", 64) + ".mkplugin", Maktaba: "=" + version,
				PluginAPI: "1.0", Platforms: []string{"any"}, Capabilities: []string{}, ReviewLevel: "reviewed", Released: at(-time.Hour)}}})
	}
	files := map[string][]byte{
		"/store-keys.json": p54Sign(pluginsig.KindStoreKeys, pluginsig.StoreKeysSigned{Version: 1, Expires: at(300 * 24 * time.Hour),
			Keys: []pluginsig.StoreKey{{ID: storeKey.ID, Public: storeKey.Public(), Use: pluginsig.UseStore,
				NotBefore: at(-24 * time.Hour), NotAfter: at(300 * 24 * time.Hour)}}}, rootKey),
		"/revoked.json": p54Sign(pluginsig.KindRevoked, pluginsig.RevokedSigned{Version: 1, Issued: at(-time.Minute),
			Expires: at(47 * time.Hour), Entries: []pluginsig.RevocationEntry{}}, storeKey),
		"/catalog-1.json": p54Sign(pluginsig.KindCatalog, pluginsig.CatalogSigned{Version: 1, Issued: at(-time.Minute),
			Expires: at(6 * 24 * time.Hour), APIMajor: 1, Plugins: listed}, storeKey),
	}
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(cdn.Close)
	t.Setenv("MAKTABA_PLUGIN_CDN_URL", cdn.URL)
	t.Setenv("MAKTABA_STATE_DIR", t.TempDir())

	db, _ := clustertest.ScratchDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	loops := runner.New(runner.Options{Host: "api"})
	stopped := make(chan struct{})
	go func() { defer close(stopped); loops.Run(ctx, runner.Source{}) }()
	t.Cleanup(func() { cancel(); <-stopped }) // before the database and the store go
	svc := components.NewService(db)
	r := chi.NewRouter()
	MountP54(r, P54Deps{DB: db, Components: svc, Ctx: ctx, Loops: loops, Version: "v" + version})
	for id, want := range map[string]string{"subtitles": "installed", "livetv.slots": "absent"} {
		if _, err := svc.Apply(ctx, components.Request{Changes: []components.Change{{ID: id, Want: want}}},
			components.Actor{By: "owner", Source: "web"}); err != nil {
			t.Fatal(err)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/plugins/catalog", nil)
	req = req.WithContext(principal.WithPrincipal(req.Context(), &principal.Principal{IsAdmin: true}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var view catalog.View
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || rec.Code != http.StatusOK || len(view.Plugins) != 3 {
		t.Fatalf("browse: %d %v %s", rec.Code, err, rec.Body)
	}
	got := map[string]catalog.Entry{}
	for _, e := range view.Plugins {
		got[e.ID] = e
	}
	if e := got[here]; !e.Maktaba || !e.Bundled || e.Installed != version || e.Update != "" {
		t.Errorf("a plugin this home has: maktaba %v, bundled %v, installed %q, update %q", e.Maktaba, e.Bundled, e.Installed, e.Update)
	}
	if e := got[removed]; !e.Maktaba || !e.Bundled || e.Installed != "" {
		t.Errorf("a plugin that was removed: maktaba %v, bundled %v, installed %q", e.Maktaba, e.Bundled, e.Installed)
	}
	if e := got[other]; e.Maktaba || e.Bundled || e.Installed != "" {
		t.Errorf("another developer's plugin: maktaba %v, bundled %v, installed %q", e.Maktaba, e.Bundled, e.Installed)
	}
}
