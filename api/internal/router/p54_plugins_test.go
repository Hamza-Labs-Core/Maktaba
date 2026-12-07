package router

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins"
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
