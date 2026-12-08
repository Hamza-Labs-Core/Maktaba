// Package actions is the door of a first-party plugin's screens and actions (Epic 62 story
// 62.02, README §5.3 to §5.5):
//
//	GET  /api/plugin-screens                     the screens the person may open
//	GET  /api/plugins/{id}/screens/{screen}?lang= one screen@1 document with its words
//	POST /api/plugins/{id}/actions/{name}        run an action
//	POST /api/plugins/{id}/uploads               a file for the person's next action
//	GET  /api/plugins/{id}/downloads/{token}     a file an action made, once
//
// The server alone decides who may do what. Every action runs these checks, in order, and
// writes nothing before the last one passes:
//
//  1. signed in (401 auth_required);
//  2. the plugin is on: its component enabled and not held (409 plugin_off, with
//     reason component_off:<component>);
//  3. the role: an admin action needs a home admin; a reviewer action a home admin or a
//     person holding the review right (403 plugin_action_forbidden). A cloud-linked or
//     restricted sign-in that is not an admin is refused;
//  4. the input, against the action's JSON Schema (422 plugin_action_invalid);
//  5. the libraries: a reviewer who is not an admin may touch only the libraries where
//     their library_acl role is write or admin (403 plugin_action_library). A statement
//     runs with the session scope (statements.Scope.Libraries); a host op resolves its
//     libraries from ids on the server, and one with none is an admin's alone;
//  6. the run. A write (a write statement, a host op that writes) writes one audit_log row:
//     category data, action plugin.action, target the plugin, ids and counts only, in the
//     op's transaction where it has one.
//
// An action marked db = "postgres" answers 409 plugin_action_needs_postgres on a SQLite
// home (postgres.go). An old route of a feature that became a plugin's is an alias of one
// of its actions, through the same checks and audit (alias.go).
//
// Limits: a body of 64 KiB, an answer of 1 MiB, 200 rows a page, 20 actions a second per
// person (a burst of 40), 429 beyond.
package actions

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"golang.org/x/time/rate"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/authz"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/firstparty"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/statements"
)

// Problem codes (English and Arabic words: web/src/i18n plugins.error.<code>, and
// shared/api/problems.json).
const (
	CodeOff           = "plugin_off"
	CodeForbidden     = "plugin_action_forbidden"
	CodeLibrary       = "plugin_action_library"
	CodeInvalid       = "plugin_action_invalid"
	CodeUnknown       = "plugin_action_unknown"
	CodeUploadInvalid = "plugin_upload_invalid"
	CodeNeedsPostgres = "plugin_action_needs_postgres"
)

// Roles of screens and actions.
const (
	RoleAdmin    = "admin"
	RoleReviewer = "reviewer"
)

// RightReview is the right a reviewer holds (story 62.03).
const RightReview = authz.RightReview

// Limits (story 62.02 §5).
const (
	MaxBody   = 64 << 10
	MaxAnswer = 1 << 20
	PageRows  = 200
	PerSecond = 20
	Burst     = 40
)

// AuditAction is the audit_log action of every write a screen makes.
const AuditAction = "plugin.action"

// Statements is the statements executor as the door uses it.
type Statements interface {
	Lookup(pluginID, name string) *statements.Statement
	Stmt(ctx context.Context, sc statements.Scope, req statements.Request) (*statements.Response, *statements.Error)
}

// Door serves the screens and actions of the first-party plugins built into this server.
type Door struct {
	DB *sql.DB
	// Stmts runs statement actions (the plugin API's executor).
	Stmts Statements
	// Ops is the host-op registry (nil: hostops.Default()).
	Ops hostops.Registry
	// Plugins answers the first-party plugins (nil: firstparty.Plugins).
	Plugins func() ([]*firstparty.FirstParty, error)
	// Caps says which components are on (nil: every plugin is on).
	Caps *components.Capabilities
	// HasRight reports whether a person holds a right (the review right, story 62.03). nil:
	// user_rights (slot 0245) in DB.
	HasRight func(ctx context.Context, userID, right string) (bool, error)
	// Writable answers the libraries a person may change (nil: library_acl, role write or
	// admin).
	Writable func(ctx context.Context, userID string) ([]string, error)
	// SQLite reports whether the home is a SQLite one (nil: store.IsSQLite(DB)).
	SQLite func() bool
	// DataDir is <data>: uploads are kept under <data>/plugins/uploads ("": no uploads).
	DataDir string
	Logger  *slog.Logger
	Now     func() time.Time

	once     sync.Once
	regOnce  sync.Once
	files    *files
	limitsMu sync.Mutex
	limits   map[string]*rate.Limiter
	parsed   sync.Map // digest/screen -> *parsedScreen
	schemas  sync.Map // digest/input -> *schema
}

// Mount adds the routes.
func (d *Door) Mount(r chi.Router) {
	d.init()
	r.Get("/api/plugin-screens", d.listScreens)
	r.Get("/api/plugins/{id}/screens/{screen}", d.screen)
	r.Post("/api/plugins/{id}/actions/{name}", d.action)
	r.Post("/api/plugins/{id}/uploads", d.upload)
	r.Get("/api/plugins/{id}/downloads/{token}", d.download)
}

func (d *Door) init() {
	d.once.Do(func() {
		d.files = newFiles()
		d.limits = map[string]*rate.Limiter{}
	})
}

func (d *Door) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d *Door) log() *slog.Logger {
	if d.Logger != nil {
		return d.Logger
	}
	return slog.Default()
}

func (d *Door) ops() hostops.Registry {
	if d.Ops != nil {
		return d.Ops
	}
	return hostops.Default()
}

func (d *Door) plugins() []*firstparty.FirstParty {
	get := d.Plugins
	if get == nil {
		get = firstparty.Plugins
	}
	l, err := get()
	if err != nil {
		d.log().Error("plugin_firstparty_invalid", "err", err)
		return nil
	}
	return l
}

func (d *Door) plugin(id string) *firstparty.FirstParty {
	for _, fp := range d.plugins() {
		if fp.ID == id {
			return fp
		}
	}
	return nil
}

// problem is a refusal with its code; its type is the code's registry entry, else the
// status's generic one.
func problem(status int, code, detail string) *httperror.Error {
	typ := httperror.TypeForCode(code)
	if !httperror.Registered(typ) {
		typ = httperror.GenericType(status)
	}
	return (&httperror.Error{Type: typ, Title: strings.ReplaceAll(code, "_", " "), Status: status, Detail: detail}).
		With("code", code)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// ---- the checks ---------------------------------------------------------------------

// signedIn is check 1.
func signedIn(w http.ResponseWriter, r *http.Request) *principal.Principal {
	p := principal.FromContext(r.Context())
	if p == nil {
		httperror.Write(w, r, problem(http.StatusUnauthorized, "auth_required", "sign in"))
	}
	return p
}

// off is check 2: the reason the plugin is off ("" when it is on).
func (d *Door) off(fp *firstparty.FirstParty) string {
	if d.Caps == nil || fp.Trusted.Component == "" {
		return ""
	}
	if _, off := d.Caps.Snapshot().ComponentOff(fp.Trusted.Component); off {
		return "component_off:" + fp.Trusted.Component
	}
	return ""
}

func offProblem(fp *firstparty.FirstParty, reason string) *httperror.Error {
	return problem(http.StatusConflict, CodeOff, fp.ID+" is off on this home").With("reason", reason).
		With("component", fp.Trusted.Component)
}

// mayReview is check 3 for a reviewer: authz.MayReview, the review rule's role half (a home
// admin, or a person holding the review right on a sign-in of their own).
func (d *Door) mayReview(ctx context.Context, p *principal.Principal) (bool, error) {
	return authz.MayReview(ctx, d.review(), p)
}

// hasRole is check 3.
func (d *Door) hasRole(ctx context.Context, p *principal.Principal, role string) (bool, error) {
	switch role {
	case RoleAdmin:
		return p.IsAdmin, nil
	case RoleReviewer:
		return d.mayReview(ctx, p)
	}
	return false, nil
}

// writable is a reviewer's set for check 5: authz.ReviewLibraries (nil for an admin: every
// library; empty for a person without the review right). A library is in it exactly when
// authz.CanReview allows it.
func (d *Door) writable(ctx context.Context, p *principal.Principal) ([]string, error) {
	return authz.ReviewLibraries(ctx, d.review(), p)
}

// review is the review rule's source: HasRight and Writable where given, else user_rights
// (no HasRight and no database: no one holds the right) and library_acl.
func (d *Door) review() authz.ReviewSource {
	return doorReview{d}
}

type doorReview struct{ d *Door }

func (r doorReview) HasRight(ctx context.Context, userID, name string) (bool, error) {
	if r.d.HasRight != nil {
		return r.d.HasRight(ctx, userID, name)
	}
	if r.d.DB == nil {
		return false, nil
	}
	return (&authz.RightsStore{DB: r.d.DB}).HasRight(ctx, userID, name)
}

func (r doorReview) WritableLibraries(ctx context.Context, userID string) ([]string, error) {
	if r.d.Writable != nil {
		return r.d.Writable(ctx, userID)
	}
	return (&authz.RightsStore{DB: r.d.DB}).WritableLibraries(ctx, userID)
}

func contains(set []string, id string) bool {
	for _, s := range set {
		if a, err := uuid.Parse(s); err == nil && a.String() == id {
			return true
		}
	}
	return false
}

// allow is the per-person rate limit.
func (d *Door) allow(p *principal.Principal) bool {
	key := p.UserID
	if key == "" {
		key = "source:" + string(p.Source)
	}
	d.limitsMu.Lock()
	l := d.limits[key]
	if l == nil {
		l = rate.NewLimiter(PerSecond, Burst)
		d.limits[key] = l
	}
	d.limitsMu.Unlock()
	return l.AllowN(d.now(), 1)
}

// ---- actions -------------------------------------------------------------------------

// Answer is what an action answers.
type Answer struct {
	Result   any `json:"result"`
	UndoArgs any `json:"undo_args,omitempty"`
}

func actionOf(fp *firstparty.FirstParty, name string) *firstparty.Action {
	for i := range fp.Trusted.Actions {
		if fp.Trusted.Actions[i].Name == name {
			return &fp.Trusted.Actions[i]
		}
	}
	return nil
}

// inputSchema is an action's parsed input schema (cached by the bundle's digest).
func (d *Door) inputSchema(fp *firstparty.FirstParty, a *firstparty.Action) (*schema, error) {
	key := fp.ID + "@" + fp.Digest + "/" + a.Input
	if s, ok := d.schemas.Load(key); ok {
		return s.(*schema), nil
	}
	raw, ok := fp.Files[a.Input]
	if !ok {
		return nil, errors.New(a.Input + " is not in the bundle")
	}
	s, err := parseSchema([]byte(raw))
	if err != nil {
		return nil, err
	}
	d.schemas.Store(key, s)
	return s, nil
}

func (d *Door) action(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := signedIn(w, r)
	if p == nil {
		return
	}
	if !d.allow(p) {
		w.Header().Set("Retry-After", "1")
		httperror.Write(w, r, (&httperror.Error{Type: httperror.TypeRateLimited, Title: "rate limited",
			Status: http.StatusTooManyRequests, Detail: "at most 20 actions a second"}).With("code", "rate_limited"))
		return
	}
	id, name := chi.URLParam(r, "id"), chi.URLParam(r, "name")
	fp := d.plugin(id)
	var a *firstparty.Action
	if fp != nil {
		a = actionOf(fp, name)
	}
	if a == nil {
		httperror.Write(w, r, problem(http.StatusNotFound, CodeUnknown, "no action "+name+" of "+id))
		return
	}
	if reason := d.off(fp); reason != "" {
		httperror.Write(w, r, offProblem(fp, reason))
		return
	}
	if ref := d.allowed(ctx, p, a); ref != nil {
		httperror.Write(w, r, ref)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
	if err != nil {
		httperror.Write(w, r, problem(http.StatusRequestEntityTooLarge, CodeInvalid, "the body is larger than 64 KiB"))
		return
	}
	ans, ref := d.run(r, p, fp, a, body, nil)
	if ref != nil {
		httperror.Write(w, r, ref)
		return
	}
	out, err := json.Marshal(ans)
	if err != nil {
		httperror.Write(w, r, httperror.Internal("the answer").Wrap(err))
		return
	}
	if len(out) > MaxAnswer {
		httperror.Write(w, r, (&httperror.Error{Type: httperror.TypeBodyTooLarge, Title: "answer too large",
			Status: http.StatusRequestEntityTooLarge, Detail: "the answer is larger than 1 MiB: ask for a smaller page"}).
			With("code", "answer_too_large"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}

// allowed is check 3, and an action a SQLite home cannot run.
func (d *Door) allowed(ctx context.Context, p *principal.Principal, a *firstparty.Action) *httperror.Error {
	if ok, err := d.hasRole(ctx, p, a.Role); err != nil {
		return httperror.Internal("rights").Wrap(err)
	} else if !ok {
		return problem(http.StatusForbidden, CodeForbidden, a.Name+" needs the "+a.Role+" role")
	}
	if a.DB == DBPostgres && d.sqlite() {
		return problem(http.StatusConflict, CodeNeedsPostgres, a.Name+" needs a Postgres home")
	}
	return nil
}

// run is checks 4 to 6 of an action whose body is read: the input, the libraries, the run.
// al is an alias's call (nil for an action).
func (d *Door) run(r *http.Request, p *principal.Principal, fp *firstparty.FirstParty, a *firstparty.Action,
	body []byte, al *aliasCall) (*Answer, *httperror.Error) {
	if len(bytes.TrimSpace(body)) == 0 {
		body = []byte("{}")
	}
	var input map[string]any
	if err := json.Unmarshal(body, &input); err != nil || input == nil {
		return nil, problem(http.StatusUnprocessableEntity, CodeInvalid, "the body is a JSON object")
	}
	sch, err := d.inputSchema(fp, a)
	if err != nil {
		return nil, httperror.Internal("the action's input schema").Wrap(err)
	}
	if msg := sch.check(input, ""); msg != "" {
		return nil, problem(http.StatusUnprocessableEntity, CodeInvalid, msg)
	}
	libs, err := d.writable(r.Context(), p)
	if err != nil {
		return nil, httperror.Internal("libraries").Wrap(err)
	}
	switch a.Kind {
	case "statement":
		return d.runStatement(r, p, fp, a, sch, input, body, libs)
	case "host":
		return d.runHost(r, p, fp, a, body, libs, al)
	}
	return nil, problem(http.StatusNotFound, CodeUnknown, "action kind "+a.Kind)
}

// runStatement runs a statement action with the person's session scope.
func (d *Door) runStatement(r *http.Request, p *principal.Principal, fp *firstparty.FirstParty, a *firstparty.Action,
	sch *schema, input map[string]any, body []byte, libs []string) (*Answer, *httperror.Error) {
	if d.Stmts == nil {
		return nil, httperror.Internal("no statements executor")
	}
	d.register()
	st := d.Stmts.Lookup(fp.ID, a.Statement)
	if st == nil {
		return nil, httperror.Internal("statement " + a.Statement + " is not registered")
	}
	args := make([]json.RawMessage, len(sch.Args))
	for i, name := range sch.Args {
		raw, _ := json.Marshal(input[name])
		args[i] = raw
	}
	req := statements.Request{Name: a.Statement, Op: "execute", Args: args}
	if st.Mode == "read" {
		req.Op, req.Limit = "fetch", PageRows+1
	}
	sc := statements.Scope{Invocation: statements.SessionInvocation(p.UserID), PluginID: fp.ID, Version: fp.Version,
		Libraries: libs, Settings: fp.Trusted.Settings}
	resp, serr := d.Stmts.Stmt(r.Context(), sc, req)
	if serr != nil {
		return nil, stmtProblem(serr)
	}
	ans := &Answer{}
	if a.Undo != "" {
		ans.UndoArgs = json.RawMessage(body)
	}
	if st.Mode == "read" {
		rows := make([]map[string]any, 0, len(resp.Rows))
		for _, row := range resp.Rows {
			obj := map[string]any{}
			for i, c := range resp.Columns {
				obj[c] = plain(row[i])
			}
			rows = append(rows, obj)
		}
		more := len(rows) > PageRows
		if more {
			rows = rows[:PageRows]
		}
		ans.Result = map[string]any{"rows": rows, "more": more}
		return ans, nil
	}
	n := affected(resp.Status)
	ans.Result = map[string]any{"count": n}
	rec := hostops.Record{IDs: idsOf(input), Counts: map[string]int{"rows": n}}
	if err := d.audit(r.Context(), d.DB, r, p, fp, a.Name, rec); err != nil {
		// the statement ran under the plugin's role, outside any transaction of the door's
		d.log().Error("plugin_action_audit_failed", "plugin", fp.ID, "action", a.Name, "err", err)
	}
	return ans, nil
}

// register gives the executor the first-party plugins' statements, as the plugin API does
// on its first call (the same statements, from the same bundle: registering twice is the
// same set).
func (d *Door) register() {
	d.regOnce.Do(func() {
		reg, ok := d.Stmts.(interface {
			Register(pluginID string, sts []statements.Statement) error
		})
		if !ok {
			return
		}
		for _, fp := range d.plugins() {
			if err := reg.Register(fp.ID, fp.Statements); err != nil {
				d.log().Error("plugin_firstparty_statements_invalid", "plugin", fp.ID, "err", err)
			}
		}
	})
}

// stmtProblem maps the executor's refusal: a scope refusal (a row of another library) is
// the library check's.
func stmtProblem(e *statements.Error) *httperror.Error {
	switch {
	case e.Code == statements.CodeScope:
		return problem(http.StatusForbidden, CodeLibrary, e.Detail)
	case e.Status == http.StatusBadRequest:
		return problem(http.StatusUnprocessableEntity, CodeInvalid, e.Detail)
	case e.Status >= 500:
		return (&httperror.Error{Type: httperror.TypeUnavailable, Title: "unavailable", Status: http.StatusServiceUnavailable,
			Detail: "the database is not answering"}).With("code", e.Code)
	}
	return problem(e.Status, e.Code, e.Detail)
}

// plain is a value as a screen shows it: the executor's tagged values ({"$t", "v"}) as
// their text.
func plain(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var t struct {
		T *string `json:"$t"`
		V string  `json:"v"`
	}
	if json.Unmarshal(b, &t) == nil && t.T != nil {
		return t.V
	}
	return v
}

// affected reads the count of a command tag ("UPDATE 3", "INSERT 0 1").
func affected(tag string) int {
	f := strings.Fields(tag)
	if len(f) == 0 {
		return 0
	}
	n := 0
	for _, c := range f[len(f)-1] {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// idsOf are the ids an action's input names: its values that are uuids, at the top level or
// in an array. Never text.
func idsOf(input map[string]any) []string {
	var out []string
	add := func(v any) {
		if s, ok := v.(string); ok {
			if u, err := uuid.Parse(s); err == nil {
				out = append(out, u.String())
			}
		}
	}
	keys := make([]string, 0, len(input))
	for k := range input {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if l, ok := input[k].([]any); ok {
			for _, x := range l {
				add(x)
			}
			continue
		}
		add(input[k])
	}
	return out
}

// runHost runs a host op.
func (d *Door) runHost(r *http.Request, p *principal.Principal, fp *firstparty.FirstParty, a *firstparty.Action,
	body []byte, libs []string, al *aliasCall) (*Answer, *httperror.Error) {
	ctx := r.Context()
	op, ok := d.ops()[a.Op]
	if !ok {
		return nil, problem(http.StatusNotFound, CodeUnknown, "no host op "+a.Op)
	}
	var in any
	if op.Input != nil {
		in = op.Input()
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.DisallowUnknownFields()
		if err := dec.Decode(in); err != nil {
			return nil, problem(http.StatusUnprocessableEntity, CodeInvalid, err.Error())
		}
	}
	if !p.IsAdmin {
		if op.Libraries == nil {
			return nil, problem(http.StatusForbidden, CodeForbidden, a.Op+" is an admin's")
		}
		touched, err := op.Libraries(ctx, d.DB, in)
		if err != nil {
			return nil, httperror.Internal("the op's libraries").Wrap(err)
		}
		for _, l := range touched {
			if !contains(libs, l.String()) {
				return nil, problem(http.StatusForbidden, CodeLibrary, "library "+l.String()+" is not one you may change")
			}
		}
	}
	c := &hostops.Caller{UserID: p.UserID, IsAdmin: p.IsAdmin, PluginID: fp.ID, Action: a.Name, Libraries: libs, DB: d.DB,
		Upload: func(id string) ([]byte, error) {
			if al != nil && al.upload != nil {
				return al.upload, nil
			}
			return d.files.take(id, p.UserID, fp.ID, d.now())
		},
		Download: func(name, contentType string, b []byte) (string, error) {
			if al != nil && al.stream {
				al.file = &download{name: name, contentType: contentType, body: b}
				return "", nil
			}
			t, err := d.files.offer(p.UserID, fp.ID, name, contentType, b, d.now())
			if err != nil {
				return "", err
			}
			return "/api/plugins/" + fp.ID + "/downloads/" + t, nil
		}}
	var tx *sql.Tx
	if op.Writes {
		var err error
		if tx, err = d.DB.BeginTx(ctx, nil); err != nil {
			return nil, httperror.Internal("begin").Wrap(err)
		}
		defer func() { _ = tx.Rollback() }()
		c.Tx = tx
	}
	res, undo, err := op.Run(ctx, c, in)
	if err != nil {
		var ref *hostops.Refusal
		var herr *httperror.Error
		switch {
		case errors.Is(err, hostops.ErrUpload):
			return nil, problem(http.StatusUnprocessableEntity, CodeUploadInvalid, "no such upload for you: it expired, was used, or is another person's")
		case errors.As(err, &ref):
			return nil, problem(ref.Status, ref.Code, ref.Detail)
		case errors.As(err, &herr):
			// the op's own problem (the review ops keep the answers of the routes they were)
			return nil, herr
		}
		return nil, httperror.Internal("the op failed").Wrap(err)
	}
	if op.Writes {
		if err := d.audit(ctx, tx, r, p, fp, a.Name, c.Recorded()); err != nil {
			return nil, httperror.Internal("audit").Wrap(err)
		}
		if err := tx.Commit(); err != nil {
			return nil, httperror.Internal("commit").Wrap(err)
		}
	}
	ans := &Answer{Result: res}
	if a.Undo != "" && undo != nil {
		ans.UndoArgs = undo
	}
	return ans, nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// audit writes a write's audit_log row: ids and counts, never text.
func (d *Door) audit(ctx context.Context, q execer, r *http.Request, p *principal.Principal, fp *firstparty.FirstParty,
	action string, rec hostops.Record) error {
	if db, ok := q.(*sql.DB); ok && db == nil {
		return errors.New("actions: no database for the audit row")
	}
	payload := map[string]any{"action": action, "ids": rec.IDs, "counts": rec.Counts}
	if rec.IDs == nil {
		payload["ids"] = []string{}
	}
	if rec.Counts == nil {
		payload["counts"] = map[string]int{}
	}
	if rec.UndoOf != "" {
		payload["undo_of"] = rec.UndoOf
	}
	if rec.RunID != "" {
		payload["run_id"] = rec.RunID
	}
	b, _ := json.Marshal(payload)
	var actor, ip any
	if _, err := uuid.Parse(p.UserID); err == nil {
		actor = p.UserID
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if net.ParseIP(host) != nil {
		ip = host
	}
	_, err = q.ExecContext(ctx, `INSERT INTO audit_log (category, action, actor_user_id, actor_ip, actor_source,
		target_kind, target_id, payload) VALUES ('data', $1, $2, $3, 'screen', 'plugin', $4, $5)`,
		AuditAction, actor, ip, fp.ID, string(b))
	return err
}
