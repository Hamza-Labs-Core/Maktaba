package actions

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/statements"
	catalog "github.com/Hamza-Labs-Core/Maktaba/shared/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

// The test plugin: the shared corpus's review screens and words, with actions of every
// kind and role, over test host ops.

const pluginID = "tv.maktaba.review"

var (
	libA     = "0b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d0a1"
	libB     = "0b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d0b2"
	videoA   = "1b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d0a1"
	videoB   = "1b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d0b2"
	adminID  = "2b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d001"
	reviewer = "2b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d002" // the review right, write on A
	outside  = "2b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d003" // the review right, write on B
	viewerID = "2b8f8a52-61a4-4d0a-9d8a-9a3f4bd2d004" // no right
)

func corpus(t testing.TB) string {
	t.Helper()
	return filepath.Join("..", "..", "..", "..", "shared", "plugins", "testdata", "manifests", "package")
}

func corpusFile(t testing.TB, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(corpus(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const (
	listInput    = `{"type": "object", "properties": {"status": {"enum": ["open", "skipped"]}, "library": {"type": ["string", "null"]}}, "additionalProperties": false, "x-args": ["status", "libraries"]}`
	resolveInput = `{"type": "object", "required": ["flag", "text"], "properties": {"flag": {"type": "string", "format": "uuid"}, "text": {"type": "string", "maxLength": 200}}, "additionalProperties": false, "x-args": ["libraries", "flag", "text"]}`
	videoInput   = `{"type": "object", "required": ["video"], "properties": {"video": {"type": "string", "format": "uuid"}, "text": {"type": "string"}}, "additionalProperties": false}`
	uploadInput  = `{"type": "object", "required": ["upload_id"], "properties": {"upload_id": {"type": "string"}}, "additionalProperties": false}`
	anyInput     = `{"type": "object"}`
)

// fixture is the test plugin's FirstParty, as the bundle would carry it.
func fixture(t testing.TB) *firstparty.FirstParty {
	t.Helper()
	words := map[string]map[string]string{}
	for _, l := range []string{"en", "ar"} {
		m := map[string]string{}
		if err := json.Unmarshal([]byte(corpusFile(t, "i18n/"+l+".json")), &m); err != nil {
			t.Fatal(err)
		}
		words[l] = m
	}
	st := func(name, input, role string) firstparty.Action {
		return firstparty.Action{Name: name, Kind: "statement", Statement: "review." + name, Role: role, Input: input, DB: "any"}
	}
	host := func(name, op, input, role string) firstparty.Action {
		return firstparty.Action{Name: name, Kind: "host", Op: op, Role: role, Input: input, DB: "any"}
	}
	resolve := st("flags.resolve", "actions/resolve.json", RoleReviewer)
	resolve.Undo, resolve.Confirm = "flags.reopen", "confirm.resolve"
	touch := host("video.touch", "test.touch", "actions/video.json", RoleReviewer)
	touch.Undo = "video.touch"
	return &firstparty.FirstParty{ID: pluginID, Version: "1.2.3", Digest: "d1", Strings: words,
		Manifest: map[string]any{"name": "plugin.name"},
		Trusted: firstparty.Trusted{Component: "review.words",
			Screens: []firstparty.Screen{
				{ID: "queue", Path: "/review", File: "ui/screens/queue.json", Role: RoleReviewer, Apps: []string{"web"}, DB: "any",
					Nav: &firstparty.Nav{Section: "manage", Label: "screen.queue.nav", Icon: "check", Order: 10}},
				{ID: "similar", Path: "/review/similar", File: "ui/screens/notice.json", Role: RoleReviewer, Apps: []string{"web"}, DB: "postgres"},
				{ID: "studio", Path: "/review/studio/:videoId", File: "ui/screens/notice.json", Role: RoleAdmin, Apps: []string{"web"}, DB: "any"},
			},
			Actions: []firstparty.Action{
				st("flags.list", "actions/list.json", RoleReviewer),
				st("flags.summary", "actions/any.json", RoleReviewer),
				st("flags.clip", "actions/any.json", RoleReviewer),
				resolve,
				st("flags.reopen", "actions/resolve.json", RoleReviewer),
				st("flags.skip", "actions/any.json", RoleReviewer),
				st("studio.reset", "actions/any.json", RoleAdmin),
				touch,
				host("video.admin", "test.admin", "actions/video.json", RoleReviewer),
				host("upload.read", "test.upload", "actions/upload.json", RoleReviewer),
				host("export.words", "test.export", "actions/any.json", RoleReviewer),
				host("refused", "test.refuse", "actions/any.json", RoleReviewer),
				host("problem", "test.problem", "actions/any.json", RoleReviewer),
			}},
		Files: map[string]string{
			"ui/screens/queue.json":  corpusFile(t, "ui/screens/queue.json"),
			"ui/screens/notice.json": corpusFile(t, "ui/screens/notice.json"),
			"actions/list.json":      listInput,
			"actions/resolve.json":   resolveInput,
			"actions/video.json":     videoInput,
			"actions/upload.json":    uploadInput,
			"actions/any.json":       anyInput,
		},
		Statements: []statements.Statement{
			{Name: "review.flags.list", Mode: "read", Scope: statements.ScopeLibraries, ScopeArg: 2,
				Text: `SELECT id, original FROM word_flags WHERE status = $1 AND library_id = ANY($2)`},
		},
	}
}

// videoLibrary is the test ops' server-side lookup of a video's library.
var videoLibrary = map[string]string{videoA: libA, videoB: libB}

type videoIn struct {
	Video string `json:"video"`
	Text  string `json:"text"`
}

type uploadIn struct {
	UploadID string `json:"upload_id"`
}

// testOps are host ops of every shape.
func testOps(ran *[]string) hostops.Registry {
	var mu sync.Mutex
	note := func(s string) {
		mu.Lock()
		*ran = append(*ran, s)
		mu.Unlock()
	}
	videoLibs := func(_ context.Context, _ *sql.DB, in any) ([]uuid.UUID, error) {
		lib, ok := videoLibrary[in.(*videoIn).Video]
		if !ok {
			return nil, nil
		}
		return []uuid.UUID{uuid.MustParse(lib)}, nil
	}
	return hostops.Registry{
		"test.touch": {Input: func() any { return &videoIn{} }, Libraries: videoLibs,
			Run: func(_ context.Context, c *hostops.Caller, in any) (any, any, error) {
				note("touch " + in.(*videoIn).Video + " by " + c.UserID)
				return map[string]any{"ok": true}, map[string]any{"video": in.(*videoIn).Video}, nil
			}},
		"test.admin": {Input: func() any { return &videoIn{} },
			Run: func(context.Context, *hostops.Caller, any) (any, any, error) {
				note("admin")
				return map[string]any{"ok": true}, nil, nil
			}},
		"test.upload": {Input: func() any { return &uploadIn{} }, Libraries: func(context.Context, *sql.DB, any) ([]uuid.UUID, error) {
			return nil, nil
		}, Run: func(_ context.Context, c *hostops.Caller, in any) (any, any, error) {
			b, err := c.Upload(in.(*uploadIn).UploadID)
			if err != nil {
				return nil, nil, err
			}
			note("upload " + string(b))
			return map[string]any{"bytes": len(b)}, nil, nil
		}},
		"test.export": {Libraries: func(context.Context, *sql.DB, any) ([]uuid.UUID, error) { return nil, nil },
			Run: func(_ context.Context, c *hostops.Caller, _ any) (any, any, error) {
				u, err := c.Download("words.csv", "text/csv", []byte("before,after\nا,ب\n"))
				return map[string]any{"url": u}, nil, err
			}},
		"test.problem": {Libraries: func(context.Context, *sql.DB, any) ([]uuid.UUID, error) { return nil, nil },
			Run: func(context.Context, *hostops.Caller, any) (any, any, error) {
				return nil, nil, httperror.BadRequest("a correction needs its text").With("code", "text_required")
			}},
		"test.refuse": {Libraries: func(context.Context, *sql.DB, any) ([]uuid.UUID, error) { return nil, nil },
			Run: func(context.Context, *hostops.Caller, any) (any, any, error) {
				return nil, nil, &hostops.Refusal{Status: http.StatusConflict, Code: "plugin_action_invalid", Detail: "not now"}
			}},
	}
}

// fakeStmts answers every statement the fixture names, and records the calls.
type fakeStmts struct {
	mu    sync.Mutex
	calls []statements.Scope
	reqs  []statements.Request
	rows  int
}

func (f *fakeStmts) Lookup(_, name string) *statements.Statement {
	mode := "read"
	if name == "review.flags.resolve" || name == "review.flags.reopen" || name == "review.flags.skip" {
		mode = "write"
	}
	return &statements.Statement{Name: name, Mode: mode, Scope: statements.ScopeLibraries, ScopeArg: 1}
}

func (f *fakeStmts) Stmt(_ context.Context, sc statements.Scope, req statements.Request) (*statements.Response, *statements.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, sc)
	f.reqs = append(f.reqs, req)
	out := &statements.Response{Columns: []string{"id", "original"}, Rows: [][]any{}}
	for i := 0; i < f.rows; i++ {
		out.Rows = append(out.Rows, []any{map[string]string{"$t": "uuid", "v": videoA}, "كلمة"})
	}
	return out, nil
}

func (f *fakeStmts) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// capsWith is a components snapshot with review.words on or off.
func capsWith(on bool) *components.Capabilities {
	caps := components.NewCapabilities(components.CapabilitiesOptions{})
	want := catalog.WantEnabled
	if !on {
		want = catalog.WantInstalled
	}
	caps.Apply(map[string]store.Desired{"review.words": {ID: "review.words", Want: want, Generation: 2}}, 7)
	return caps
}

type world struct {
	// plugin is the id act calls (the Postgres tests' own, each with its own role)
	plugin string
	door   *Door
	r      chi.Router
	stmts  *fakeStmts
	ran    []string
	now    time.Time
}

func newWorld(t testing.TB, fps ...*firstparty.FirstParty) *world {
	t.Helper()
	if len(fps) == 0 {
		fps = []*firstparty.FirstParty{fixture(t)}
	}
	w := &world{plugin: fps[0].ID, stmts: &fakeStmts{rows: 2}, now: time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)}
	w.door = &Door{Stmts: w.stmts, Ops: testOps(&w.ran), Caps: capsWith(true), DataDir: t.TempDir(),
		Plugins: func() ([]*firstparty.FirstParty, error) { return fps, nil },
		HasRight: func(_ context.Context, user, right string) (bool, error) {
			return right == RightReview && (user == reviewer || user == outside), nil
		},
		Writable: func(_ context.Context, user string) ([]string, error) {
			switch user {
			case reviewer:
				return []string{libA}, nil
			case outside:
				return []string{libB}, nil
			}
			return nil, nil
		},
		Now: func() time.Time { return w.now }}
	w.r = chi.NewRouter()
	w.door.Mount(w.r)
	return w
}

func who(name string) *principal.Principal {
	switch name {
	case "admin":
		return &principal.Principal{UserID: adminID, IsAdmin: true, AccessAllLibraries: true, Source: principal.SourceCookie}
	case "reviewer":
		return &principal.Principal{UserID: reviewer, Libraries: []string{libA}, Source: principal.SourceCookie}
	case "outside":
		return &principal.Principal{UserID: outside, Libraries: []string{libB}, Source: principal.SourceCookie}
	case "viewer":
		return &principal.Principal{UserID: viewerID, Libraries: []string{libA}, Source: principal.SourceCookie}
	case "cloud":
		return &principal.Principal{UserID: reviewer, Libraries: []string{libA}, Source: principal.SourceJWT, CloudScope: principal.CloudScopePlay}
	}
	return nil
}

// do sends a request as a principal and answers the status and the decoded body.
func (w *world) do(t testing.TB, as, method, path string, body io.Reader, ct string) (int, map[string]any, *httptest.ResponseRecorder) {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	req.RemoteAddr = "192.0.2.7:4242"
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if p := who(as); p != nil {
		req = req.WithContext(principal.WithPrincipal(req.Context(), p))
	}
	rec := httptest.NewRecorder()
	w.r.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec
}

func (w *world) act(t testing.TB, as, action string, args any) (int, map[string]any) {
	t.Helper()
	b := []byte("{}")
	if args != nil {
		b, _ = json.Marshal(args)
	}
	code, out, _ := w.do(t, as, http.MethodPost, "/api/plugins/"+w.plugin+"/actions/"+action, bytes.NewReader(b), "application/json")
	return code, out
}

// csvForm is a multipart form with one file part.
func csvForm(t testing.TB, contentType string, body []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="words.csv"`)
	h.Set("Content-Type", contentType)
	part, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, mw.FormDataContentType()
}
