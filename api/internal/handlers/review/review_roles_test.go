package review

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/actions"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
	rops "github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops/review"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/transcript"
	catalog "github.com/Hamza-Labs-Core/Maktaba/shared/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

const (
	libA   = "11111111-1111-4111-8111-111111111111"
	someID = "22222222-2222-4222-8222-222222222222"
)

func path(p string) string {
	return strings.NewReplacer("{id}", someID, "{itemId}", someID, "{seq}", "0").Replace(p)
}

func isCore(method, p string) bool {
	for _, c := range Core {
		if c.Method == method && c.Path == p {
			return true
		}
	}
	return false
}

// reviewWords is a components snapshot with review.words on or off.
func reviewWords(on bool) *components.Capabilities {
	caps := components.NewCapabilities(components.CapabilitiesOptions{})
	want := catalog.WantEnabled
	if !on {
		want = catalog.WantInstalled
	}
	caps.Apply(map[string]store.Desired{"review.words": {ID: "review.words", Want: want, Generation: 2}}, 7)
	return caps
}

func serve(r http.Handler, method, p string, who *principal.Principal) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path(p), strings.NewReader(`{}`))
	if who != nil {
		req = req.WithContext(principal.WithPrincipal(req.Context(), who))
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// Every word review route, as nobody (401), as a viewer, as a user with write or the
// library admin role on the library, and as a cloud-linked sign-in with manage granted
// (403 each): none holds the review right, and only a home admin uses the core's routes.
// The aliases refuse at the door (the role check) and the core's routes at their gate, both
// before any database read, so none is needed here; the 200s are in the Postgres tests.
func TestReviewRoles(t *testing.T) {
	h := &Handler{}
	r := chi.NewRouter()
	h.Mount(r)
	callers := []struct {
		name string
		p    *principal.Principal
		want int
	}{
		{"nobody", nil, http.StatusUnauthorized},
		{"viewer", &principal.Principal{UserID: "v", Libraries: []string{libA}}, http.StatusForbidden},
		{"write on the library", &principal.Principal{UserID: "w", Libraries: []string{libA}}, http.StatusForbidden},
		{"library admin role", &principal.Principal{UserID: "la", Libraries: []string{libA}, AccessAllLibraries: true}, http.StatusForbidden},
		{"cloud play-scoped, manage granted", &principal.Principal{UserID: "c", AccessAllLibraries: true,
			CloudScope: principal.CloudScopeManage}, http.StatusForbidden},
	}
	if len(Routes) < 31 || len(Core) != 6 {
		t.Fatalf("%d routes, %d the core's", len(Routes), len(Core))
	}
	for _, rt := range Routes {
		for _, c := range callers {
			if rec := serve(r, rt.Method, rt.Path, c.p); rec.Code != c.want {
				t.Errorf("%s %s as %s: %d, want %d", rt.Method, rt.Path, c.name, rec.Code, c.want)
			}
		}
	}
}

// Story 62.08: the aliases are the plugin's actions, so they answer 409 plugin_off when
// review is off, even to an admin; the core's routes keep their own gate whatever the
// plugin's state (a non-admin is still 403, never 409). A reviewer holding the review right
// gets past the role check of an alias (the library check and the run are the Postgres
// tests').
func TestAliasesFollowThePlugin(t *testing.T) {
	admin := &principal.Principal{UserID: someID, IsAdmin: true, AccessAllLibraries: true}
	viewer := &principal.Principal{UserID: "v", Libraries: []string{libA}}
	r := chi.NewRouter()
	(&Handler{Door: &actions.Door{Caps: reviewWords(false)}}).Mount(r)
	for _, rt := range Routes {
		if isCore(rt.Method, rt.Path) {
			if rec := serve(r, rt.Method, rt.Path, viewer); rec.Code != http.StatusForbidden {
				t.Errorf("core %s %s with review off: %d, want 403", rt.Method, rt.Path, rec.Code)
			}
			continue
		}
		rec := serve(r, rt.Method, rt.Path, admin)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != http.StatusConflict || out["code"] != actions.CodeOff {
			t.Errorf("%s %s with review off: %d %v", rt.Method, rt.Path, rec.Code, out)
		}
	}
	// every alias is an action of the plugin this release bundles, with the op it was
	fps, err := firstparty.Plugins()
	if err != nil {
		t.Fatal(err)
	}
	var fp *firstparty.FirstParty
	for _, p := range fps {
		if p.ID == rops.PluginID {
			fp = p
		}
	}
	if fp == nil {
		t.Fatal("no review plugin in the bundle")
	}
	have := map[string]bool{}
	for _, a := range fp.Trusted.Actions {
		have[a.Name] = a.Kind == "host"
	}
	for _, a := range aliases {
		if !have[a.action] {
			t.Errorf("%s %s: no host action %s", a.method, a.path, a.action)
		}
	}
}

// canReview never reads library_acl: a library role can never grant the core's routes.
func TestCanReviewNeverReadsTheLibraryACL(t *testing.T) {
	src, err := os.ReadFile("access.go")
	if err != nil {
		t.Fatal(err)
	}
	var code strings.Builder
	for _, line := range strings.Split(string(src), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		code.WriteString(line + "\n")
	}
	if strings.Contains(code.String(), "library_acl") || strings.Contains(code.String(), "Libraries") {
		t.Fatal("access.go reads the library ACL")
	}
	ctx := context.Background()
	if CanReview(ctx, nil) || CanReview(ctx, &principal.Principal{AccessAllLibraries: true}) || !CanReview(ctx, &principal.Principal{IsAdmin: true}) {
		t.Fatal("CanReview is not 'a home admin'")
	}
	// story 62.03: the rule is authz.CanReview for the whole home, which the review right
	// (per library) never opens
	if !strings.Contains(code.String(), `authz.CanReview(ctx, nil, p, "")`) {
		t.Fatal("access.go does not ask authz.CanReview for the whole home")
	}
}

// Every route review.go mounts is the core's (the aliases are mounted from their list).
func TestCoreListsEveryMount(t *testing.T) {
	src, err := os.ReadFile("review.go")
	if err != nil {
		t.Fatal(err)
	}
	mounts := regexp.MustCompile(`r\.(Get|Post|Put|Delete)\("([^"]+)"`).FindAllStringSubmatch(string(src), -1)
	for _, m := range mounts {
		if !isCore(strings.ToUpper(m[1]), m[2]) {
			t.Errorf("%s %s is not in Core", m[1], m[2])
		}
	}
	if len(mounts) != len(Core) {
		t.Errorf("%d mounts, %d core routes", len(mounts), len(Core))
	}
}

// The reason, status and source codes are the pipeline's and the web's (one list each).
func TestCodesMatchThePipelineAndTheWeb(t *testing.T) {
	py, err := os.ReadFile("../../../../pipeline/src/maktaba_pipeline/word_review/settings.py")
	if err != nil {
		t.Fatal(err)
	}
	ts, err := os.ReadFile("../../../../web/src/lib/reviewApi.ts")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		codes []string
	}{{"REASONS", rops.Reasons}, {"STATUSES", rops.Statuses}, {"SOURCES", rops.Sources}} {
		for _, src := range []struct {
			file string
			re   *regexp.Regexp
		}{
			{"settings.py", regexp.MustCompile(`(?s)` + c.name + `: tuple\[str, \.\.\.\] = \((.*?)\)`)},
			{"reviewApi.ts", regexp.MustCompile(`(?s)export const ` + c.name + ` = \[(.*?)\]`)},
		} {
			body := string(py)
			if src.file == "reviewApi.ts" {
				body = string(ts)
			}
			m := src.re.FindStringSubmatch(body)
			if m == nil {
				t.Fatalf("%s: no %s", src.file, c.name)
			}
			got := regexp.MustCompile(`"([a-z_]+)"`).FindAllStringSubmatch(m[1], -1)
			var names []string
			for _, g := range got {
				names = append(names, g[1])
			}
			if strings.Join(names, ",") != strings.Join(c.codes, ",") {
				t.Errorf("%s %s = %v, Go has %v", src.file, c.name, names, c.codes)
			}
		}
	}
}

// Issue #1172: batch undo must return 404 (not 409) when an edit in the batch is
// missing, 409 for conflict states, and 500 for unexpected errors.
func TestEditErrorBatch(t *testing.T) {
	run := func(err error) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/review/batches/"+someID+"/undo", nil)
		httperror.Write(rec, req, rops.EditError(err))
		var body map[string]any
		if uerr := json.Unmarshal(rec.Body.Bytes(), &body); uerr != nil {
			t.Fatalf("unmarshal %q: %v", rec.Body.String(), uerr)
		}
		return rec.Code, body
	}

	status, body := run(&transcript.BatchError{EditID: someID, Err: transcript.ErrNotFound})
	if status != http.StatusNotFound || body["type"] != httperror.TypeNotFound || body["code"] != "not_found" || body["edit_id"] != someID {
		t.Fatalf("missing batch edit: status=%d body=%+v", status, body)
	}

	for _, sentinel := range []error{transcript.ErrStale, transcript.ErrNotActive, transcript.ErrChangedSince, transcript.ErrUndone} {
		status, body = run(&transcript.BatchError{EditID: someID, Err: sentinel})
		if status != http.StatusConflict || body["type"] != httperror.TypeForCode(sentinel.Error()) || body["edit_id"] != someID {
			t.Fatalf("conflict %v: status=%d body=%+v", sentinel, status, body)
		}
	}

	status, body = run(&transcript.BatchError{EditID: someID, Err: errors.New("db connection dropped")})
	if status != http.StatusInternalServerError || body["type"] != httperror.TypeInternal {
		t.Fatalf("unexpected batch error: status=%d body=%+v", status, body)
	}
}
