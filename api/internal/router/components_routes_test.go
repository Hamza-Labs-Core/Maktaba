package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/review"
	catalog "github.com/Hamza-Labs-Core/Maktaba/shared/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

// T08 (story 51.09): every mounted route needs a component or is core; every mapped route
// is mounted and names a switchable catalog component.
func TestEveryRouteHasComponent(t *testing.T) {
	r := everyMount(t)
	var missing []string
	mounted := map[string]bool{}
	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		mounted[method+" "+route] = true
		if _, ok := ComponentOf(method, route); !ok {
			missing = append(missing, method+" "+route)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("%d route(s) neither mapped to a component nor core (add them to router/components_routes.go):\n  %s",
			len(missing), strings.Join(missing, "\n  "))
	}
	for _, rule := range ComponentRoutes {
		if rule.Exact == "" || !mounted[rule.Exact] {
			t.Errorf("ComponentRoutes names %q, which is not mounted", rule.Exact)
		}
		if c, ok := catalog.Default().Get(rule.Component); !ok || !c.Switchable {
			t.Errorf("%s: %q is not a switchable component", rule.Exact, rule.Component)
		}
	}
}

// gated is a router with the component_off check over caps, every route answering 200.
func gated(caps *components.Capabilities, routes ...string) chi.Router {
	r := chi.NewRouter()
	r.Use(ComponentOff(caps))
	for _, rt := range routes {
		m, p, _ := strings.Cut(rt, " ")
		r.Method(m, p, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	}
	return r
}

func livetvOff() *components.Capabilities {
	caps := components.NewCapabilities(components.CapabilitiesOptions{})
	caps.Apply(map[string]store.Desired{"livetv": {ID: "livetv", Want: catalog.WantInstalled, Generation: 2}}, 9)
	return caps
}

// T09: with livetv off, what is on now answers 409 component_off naming livetv and live_tv.
func TestComponentOffAnswer(t *testing.T) {
	r := gated(livetvOff(), "GET /api/channels/now", "GET /api/channels/{id}/guide")
	for _, path := range []string{"/api/channels/now", "/api/channels/abc/guide"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, as(httptest.NewRequest("GET", path, nil), viewerP()))
		var b map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &b)
		if rec.Code != http.StatusConflict || b["code"] != "component_off" || b["component"] != "livetv" ||
			b["feature"] != "live_tv" || b["type"] != httperror.Type("component-off") || b["status"] != float64(409) {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	// livetv on again: 200
	caps := livetvOff()
	caps.Apply(nil, 10)
	rec := httptest.NewRecorder()
	gated(caps, "GET /api/channels/now").ServeHTTP(rec, as(httptest.NewRequest("GET", "/api/channels/now", nil), viewerP()))
	if rec.Code != http.StatusOK {
		t.Fatalf("on: %d", rec.Code)
	}
}

// Epic 53 story 53.16: an admin's send of a report to Maktaba needs reports.share (off by
// default); a viewer gets 403 before anything names the component; the report routes
// themselves stay core.
func TestReportsShareRouteNeedsItsComponent(t *testing.T) {
	if c, ok := ComponentOf("POST", "/api/reports/{id}/share"); !ok || c != "reports.share" {
		t.Fatalf("POST /api/reports/{id}/share: %q %v", c, ok)
	}
	for _, rt := range [][2]string{{"POST", "/api/reports"}, {"GET", "/api/reports/maktaba"}, {"PUT", "/api/reports/maktaba"}} {
		if c, ok := ComponentOf(rt[0], rt[1]); !ok || c != "" {
			t.Errorf("%s %s should be core: %q %v", rt[0], rt[1], c, ok)
		}
	}
	caps := components.NewCapabilities(components.CapabilitiesOptions{})
	caps.Apply(map[string]store.Desired{"reports.share": {ID: "reports.share", Want: catalog.WantInstalled, Generation: 2}}, 9)
	r := gated(caps, "POST /api/reports/{id}/share")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, as(httptest.NewRequest("POST", "/api/reports/3/share", nil), adminP()))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"component":"reports.share"`) {
		t.Fatalf("an admin, off: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, as(httptest.NewRequest("POST", "/api/reports/3/share", nil), viewerP()))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a viewer: %d", rec.Code)
	}
}

// T10: with livetv off, its settings stay reachable: the TV rules and the channel list.
func TestComponentOffLeavesSettings(t *testing.T) {
	r := gated(livetvOff(), "PATCH /api/rules/{section}", "GET /api/channels", "PATCH /api/channels/{id}")
	for _, c := range [][2]string{{"PATCH", "/api/rules/tv"}, {"GET", "/api/channels"}, {"PATCH", "/api/channels/x"}} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(c[0], c[1], nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", c[0], c[1], rec.Code, rec.Body)
		}
	}
}

// The kill switch and a nil snapshot leave every route as it is.
func TestComponentOffKillSwitch(t *testing.T) {
	caps := components.NewCapabilities(components.CapabilitiesOptions{AllOn: true})
	caps.Apply(map[string]store.Desired{"livetv": {ID: "livetv", Want: catalog.WantInstalled}}, 9)
	for _, c := range []*components.Capabilities{caps, nil} {
		rec := httptest.NewRecorder()
		gated(c, "GET /api/channels/now").ServeHTTP(rec, httptest.NewRequest("GET", "/api/channels/now", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%d", rec.Code)
		}
	}
}

// Story 50.28: who watches a broadcast is part of livetv.broadcast and only admins may ask, so
// with broadcasting off a viewer still gets 403 and an admin the 409 naming the component.
func TestBroadcastAnalyticsRouteIsBroadcastAndAdminOnly(t *testing.T) {
	const route = "GET /api/tv/broadcast/analytics"
	if c, ok := ComponentOf("GET", "/api/tv/broadcast/analytics"); !ok || c != "livetv.broadcast" {
		t.Fatalf("%s: component %q %v, want livetv.broadcast", route, c, ok)
	}
	var rule *componentRule
	for i := range ComponentRoutes {
		if ComponentRoutes[i].Exact == route {
			rule = &ComponentRoutes[i]
		}
	}
	if rule == nil || !rule.Admin {
		t.Fatalf("%s is not an admin-only rule: %+v", route, rule)
	}
	r := gated(off("livetv.broadcast"), route)
	for _, c := range []struct {
		who  string
		p    func() *principal.Principal
		want int
	}{{"viewer", viewerP, http.StatusForbidden}, {"admin", adminP, http.StatusConflict}} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, as(httptest.NewRequest("GET", "/api/tv/broadcast/analytics", nil), c.p()))
		if rec.Code != c.want {
			t.Errorf("broadcasting off, %s: %d %s, want %d", c.who, rec.Code, rec.Body, c.want)
		}
	}
}

// Story 62.08: the routes the core keeps of word review (the video page's fix, undo and
// history, the segment clip, the language packs) never answer component_off: they work
// with the review plugin off. Its other routes, the plugin's aliases, are exempt from the
// middleware too, because the plugin's door answers 409 plugin_off itself.
func TestReviewsCoreRoutesStayExempt(t *testing.T) {
	for _, rt := range review.Routes {
		comp, listed := ComponentOf(rt.Method, rt.Path)
		if !listed || comp != "" {
			t.Errorf("%s %s: component %q, listed %v", rt.Method, rt.Path, comp, listed)
		}
	}
	if len(review.Core) != 6 {
		t.Fatalf("%d core routes", len(review.Core))
	}
}
