package plugins

// The admin routes of Epic 54 Phase 1 (stories 54.07, 54.08 §3, 54.10, 54.11):
//
//	GET    /api/plugins                      the installed plugins, and core; ?release=true: also the
//	                                         plugins Maktaba publishes, in the same list (story 54.44)
//	GET    /api/plugins/policy               the home's policy (allow_unreviewed)
//	GET    /api/plugins/graph                the home's plugin graph and its findings (54.39, 54.41)
//	GET    /api/plugins/{id}/downstream      what turning it off does: other plugins' stages that go
//	                                         idle, the components that stop with it, what needs it
//	GET    /api/plugins/{id}/flow            its flow: the whole set, each member's state, the missing (54.41)
//	PUT    /api/plugins/policy               change it
//	GET    /api/plugins/isolation            each machine's isolation level and the switch (59.07)
//	PUT    /api/plugins/isolation            {allow}: Allow plugins with container-only isolation
//	POST   /api/plugins/install              multipart: file, grants, libraries, all_libraries, enable, confirm_name
//	GET    /api/plugins/{id}                 one plugin's detail
//	PUT    /api/plugins/{id}/grants          {capabilities, libraries, all_libraries}
//	POST   /api/plugins/{id}/enable          want enabled (clears keep-off); {with_conflicts: true}
//	                                         also turns off what it cannot run with
//	POST   /api/plugins/{id}/disable         want installed (sets keep-off)
//	POST   /api/plugins/{id}/start, /stop    the Epic 51 hold
//	POST   /api/plugins/{id}/update          multipart: a new version of this plugin
//	POST   /api/plugins/{id}/rollback        ?clear_data=true with {deletion_id, token}
//	DELETE /api/plugins/{id}                 removes it, keeping its data (?purge=true: 409
//	                                         plugin_delete_itemised)
//	GET    /api/plugins/{id}/writes          ?state=revertible|changed|undone&before=&limit=
//	POST   /api/plugins/{id}/writes/revert   {ids: [...]} or {all: true}
//	…/api/plugins/store-account              linking to a store account (store.go, 54.15 §5)
//	GET    /api/plugins/catalog              the store's catalog for this server (catalog.go, 54.17)
//	GET    /api/plugins/trust                the signed lists' state (withdrawn plugins checked when)
//	POST   /api/plugins/install (JSON)       {store: {id, version}}: install from the store
//	PUT    /api/plugins/{id}/auto-update     {on}
//	POST   /api/plugins/{id}/rate, /report   to the store, signed (report.go, 54.18)
//
// Every one is admin-only: no sign-in 401; a viewer, a cloud-linked play sign-in (its
// scope clears IsAdmin) and a token without the admin scope 403. Switches go through the
// components service, so they write the rows and audit actions of /api/components/plugin.<id>
// (for a plugin Maktaba publishes: of the component whose stages it implements).

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	svc "github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	pl "github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/catalog"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/inventory"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/storelink"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components"
	"github.com/lib/pq"
)

// maxPackage is the largest package an install takes (54.01: 50 MB packed), and a margin
// for the form's fields.
const maxPackage = 50<<20 + 1<<20

// Admin serves the routes.
type Admin struct {
	L      *pl.Lifecycle
	Logger *slog.Logger
	// VerifyPassword checks the signed-in admin's password again (story 54.10 §2: turning
	// on Allow unreviewed plugins asks for it); nil: none is asked.
	VerifyPassword func(ctx context.Context, userID, password string) error
	// Store links this home to a plugin store account (story 54.15 §5; nil: 503).
	Store *storelink.Link
	// Entitlements keeps the paid plugins' entitlements (story 54.19 §6; nil: 503).
	Entitlements *pl.Entitlements
	// Catalog is the store's catalog and the kill switch (story 54.17; nil: 503).
	Catalog *catalog.Service
	// PluginLogs are a plugin's recent lines for a store report (#758; nil: the logs index's,
	// logs.PluginLines).
	PluginLogs func(ctx context.Context, id string) []json.RawMessage
	// Server and Platform are this server's version and platform (Browse's filter).
	Server   string
	Platform catalog.Platform
}

// Mount adds the routes to r.
func (h *Admin) Mount(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(adminOnly)
		r.Get("/api/plugins", h.list)
		r.Get("/api/plugins/usage", h.usage)
		r.Get("/api/plugins/run-when", h.getRunWhen)
		r.Put("/api/plugins/run-when", h.putRunWhen)
		r.Get("/api/plugins/policy", h.getPolicy)
		r.Get("/api/plugins/graph", h.graph)
		r.Put("/api/plugins/policy", h.putPolicy)
		r.Get("/api/plugins/isolation", h.getIsolation)
		r.Put("/api/plugins/isolation", h.putIsolation)
		r.Post("/api/plugins/install", h.install)
		r.Get("/api/plugins/panel-order", h.getPanelOrder)
		r.Put("/api/plugins/panel-order", h.putPanelOrder)
		r.Get("/api/plugins/catalog", h.catalogView)
		r.Get("/api/plugins/trust", h.trust)
		r.With(h.notWithRelease).Put("/api/plugins/{id}/auto-update", h.autoUpdate)
		r.With(h.notWithRelease).Post("/api/plugins/{id}/rate", h.rate)
		r.With(h.notWithRelease).Post("/api/plugins/{id}/report", h.reportPlugin)
		r.Get("/api/plugins/store-account", h.storeStatus)
		r.Post("/api/plugins/store-account/link", h.storeLink)
		r.Post("/api/plugins/store-account/poll", h.storePoll)
		r.Delete("/api/plugins/store-account", h.storeUnlink)
		r.Get("/api/plugins/store-account/entitlements", h.entitlements)
		r.Post("/api/plugins/store-account/entitlements/refresh", h.refreshEntitlements)
		r.Post("/api/plugins/store-account/buy", h.buy)
		r.Get("/api/plugins/{id}", h.show)
		r.With(h.notWithRelease).Put("/api/plugins/{id}/grants", h.grants)
		r.With(h.notWithRelease).Put("/api/plugins/{id}/report-logs", h.reportLogs)
		r.Post("/api/plugins/{id}/enable", h.switchTo(components.WantEnabled))
		r.Post("/api/plugins/{id}/disable", h.switchTo(components.WantInstalled))
		r.Post("/api/plugins/{id}/start", h.hold(false))
		r.Post("/api/plugins/{id}/stop", h.hold(true))
		r.With(h.notWithRelease).Post("/api/plugins/{id}/update", h.update)
		r.With(h.notWithRelease).Post("/api/plugins/{id}/rollback", h.rollback)
		r.Delete("/api/plugins/{id}", h.remove)
		r.Post("/api/plugins/{id}/install", h.installPublished)
		r.With(h.notWithRelease).Get("/api/plugins/{id}/writes", h.writes)
		r.Get("/api/plugins/{id}/downstream", h.downstream)
		r.Get("/api/plugins/{id}/flow", h.flow)
		r.With(h.notWithRelease).Get("/api/plugins/{id}/settings", h.getSettings)
		r.With(h.notWithRelease).Put("/api/plugins/{id}/settings", h.putSettings)
		r.With(h.notWithRelease).Post("/api/plugins/{id}/writes/revert", h.revert)
	})
}

func adminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := principal.FromContext(r.Context())
		if p == nil {
			httperror.Write(w, r, problem(http.StatusUnauthorized, "auth_required", "sign in as an admin"))
			return
		}
		if !p.IsAdmin {
			httperror.Write(w, r, httperror.Forbidden("", "admin-only"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func problem(status int, code, detail string) *httperror.Error {
	return (&httperror.Error{
		Type:   httperror.TypeForCode(code),
		Title:  strings.ReplaceAll(code, "_", " "),
		Status: status,
		Detail: detail,
	}).With("code", code)
}

func (h *Admin) log() *slog.Logger {
	if h.Logger != nil {
		return h.Logger
	}
	return slog.Default()
}

// fail writes err: a lifecycle or components refusal as its problem, else 500.
func (h *Admin) fail(w http.ResponseWriter, r *http.Request, err error) {
	var p *pl.Problem
	if errors.As(err, &p) {
		e := problem(p.Status, p.Code, p.Detail)
		for k, v := range p.Params {
			e = e.With(k, v)
		}
		httperror.Write(w, r, e)
		return
	}
	if ref, ok := svc.AsRefusal(err); ok {
		e := problem(ref.Status, ref.Code, ref.Detail)
		if ref.RequiredBy != nil {
			e = e.With("required_by", ref.RequiredBy)
		}
		if ref.ID != "" {
			e = e.With("id", ref.ID)
		}
		if len(ref.Conflicts) > 0 {
			e = e.With("conflicts", h.conflicts(ref.Conflicts))
		}
		httperror.Write(w, r, e)
		return
	}
	h.log().ErrorContext(r.Context(), "plugins: request failed", "err", err, "event", "plugins_error")
	httperror.Write(w, r, httperror.Internal("plugins"))
}

// conflicts names each component in the way of an enable: its id, its title's key and the
// plugin whose component it is, when it has one.
func (h *Admin) conflicts(ids []string) []pl.AlsoOff {
	out := make([]pl.AlsoOff, 0, len(ids))
	for _, id := range ids {
		out = append(out, pl.NameComponent(id, ""))
	}
	return out
}

// actor is who asks, as the components routes name them.
func (h *Admin) actor(r *http.Request) svc.Actor {
	p := principal.FromContext(r.Context())
	a := svc.Actor{By: "admin", Source: "web"}
	if p == nil {
		return a
	}
	if p.ViaCloud() {
		a.Source = "remote"
	}
	a.UserID = p.UserID
	if p.UserID != "" {
		a.By = "user:" + p.UserID
		var name string
		if err := h.L.DB.QueryRowContext(r.Context(), `SELECT username FROM users WHERE id::text = $1`, p.UserID).Scan(&name); err == nil && name != "" {
			a.By = name
		}
	}
	return a
}

func (h *Admin) list(w http.ResponseWriter, r *http.Request) {
	// ?release=true: also the plugins Maktaba publishes that came with this release (the
	// Plugins page sends it). Without it the list is the installed plugins only, as every
	// earlier client reads it (the parental rule pickers of shipped apps among them).
	v, core, err := h.L.ListAll(r.Context(), r.URL.Query().Get("release") == "true")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	pol, err := pl.LoadPolicy(r.Context(), h.L.DB)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"plugins": v, "policy": pol, "core": core})
}

// usage is what every plugin and process uses now, and the plugins' part of the database's
// work (story 54.53).
func (h *Admin) usage(w http.ResponseWriter, r *http.Request) {
	u, err := h.L.Usage(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, u)
}

func (h *Admin) getRunWhen(w http.ResponseWriter, r *http.Request) {
	out, err := h.L.RunWhen(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, out)
}

// PUT /api/plugins/run-when {"part": component id, "" for all, "choice": any | quiet | all}.
func (h *Admin) putRunWhen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Part   string `json:"part"`
		Choice string `json:"choice"`
	}
	if e := common.ReadJSON(r, &body, 4<<10); e != nil {
		httperror.Write(w, r, e)
		return
	}
	if err := h.L.SetRunWhen(r.Context(), body.Part, body.Choice, h.actor(r)); err != nil {
		h.fail(w, r, err)
		return
	}
	h.getRunWhen(w, r)
}

// notWithRelease refuses the routes a plugin that comes with the Maktaba release has no
// part in yet (story 54.44): it is updated with Maktaba, is not removed on its own, has no
// grants to change and no schema settings or recorded writes (409 plugin_with_release).
func (h *Admin) notWithRelease(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := pl.RefuseWithRelease(chi.URLParam(r, "id")); err != nil {
			h.fail(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Admin) graph(w http.ResponseWriter, r *http.Request) {
	g, err := h.L.Graph(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, g)
}

func (h *Admin) downstream(w http.ResponseWriter, r *http.Request) {
	d, err := h.L.Effect(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, d)
}

func (h *Admin) flow(w http.ResponseWriter, r *http.Request) {
	v, err := h.L.Flow(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, v)
}

func (h *Admin) show(w http.ResponseWriter, r *http.Request) {
	d, err := h.L.Show(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, d)
}

func (h *Admin) getPolicy(w http.ResponseWriter, r *http.Request) {
	p, err := pl.LoadPolicy(r.Context(), h.L.DB)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, p)
}

func (h *Admin) putPolicy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		pl.Policy
		Password string `json:"password"`
	}
	if e := common.ReadJSON(r, &body, 4<<10); e != nil {
		httperror.Write(w, r, e)
		return
	}
	p := body.Policy
	if p.AllowUnreviewed && h.VerifyPassword != nil {
		// a sensitive change: the admin's password again (401 reauth_required)
		cur, err := pl.LoadPolicy(r.Context(), h.L.DB)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if !cur.AllowUnreviewed {
			pr := principal.FromContext(r.Context())
			if body.Password == "" || pr == nil || h.VerifyPassword(r.Context(), pr.UserID, body.Password) != nil {
				httperror.Write(w, r, problem(http.StatusUnauthorized, "reauth_required", "type your password again to allow unreviewed plugins"))
				return
			}
		}
	}
	out, err := h.L.SetPolicy(r.Context(), p, h.actor(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, out)
}

// getIsolation answers each machine's plugin isolation level and the home's switch
// (Epic 59 story 59.07).
func (h *Admin) getIsolation(w http.ResponseWriter, r *http.Request) {
	iso, err := pl.LoadIsolation(r.Context(), h.L.DB)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, iso)
}

// putIsolation turns Allow plugins with container-only isolation on this home on or off
// ({"allow": true, "password": "…"}), audited. Turning it on is a sensitive change, as
// Allow unreviewed plugins is: the admin's password again (401 reauth_required).
func (h *Admin) putIsolation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Allow    *bool  `json:"allow"`
		Password string `json:"password"`
	}
	if e := common.ReadJSON(r, &body, 1<<10); e != nil {
		httperror.Write(w, r, e)
		return
	}
	if body.Allow == nil {
		httperror.Write(w, r, problem(http.StatusBadRequest, "isolation_allow_missing", "send {\"allow\": true} or {\"allow\": false}"))
		return
	}
	if *body.Allow && h.VerifyPassword != nil {
		cur, err := pl.LoadPolicy(r.Context(), h.L.DB)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if !cur.AllowContainerIsolation {
			pr := principal.FromContext(r.Context())
			if body.Password == "" || pr == nil || h.VerifyPassword(r.Context(), pr.UserID, body.Password) != nil {
				httperror.Write(w, r, problem(http.StatusUnauthorized, "reauth_required",
					"type your password again to allow plugins with container-only isolation"))
				return
			}
		}
	}
	out, err := h.L.SetContainerIsolation(r.Context(), *body.Allow, h.actor(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, out)
}

// installForm reads a multipart install: the package's part streams to the supervisor.
func (h *Admin) installForm(w http.ResponseWriter, r *http.Request, expect string) (*pl.InstallRequest, func(), bool) {
	ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || ct != "multipart/form-data" {
		httperror.Write(w, r, problem(http.StatusBadRequest, "plugin_install_form", "a multipart form with the package as file"))
		return nil, nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPackage)
	mr, err := r.MultipartReader()
	if err != nil {
		httperror.Write(w, r, problem(http.StatusBadRequest, "plugin_install_form", err.Error()))
		return nil, nil, false
	}
	req := &pl.InstallRequest{ExpectID: expect}
	// the fields come before the file: the file's part is the stream the supervisor reads
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			httperror.Write(w, r, problem(http.StatusBadRequest, "plugin_install_form", err.Error()))
			return nil, nil, false
		}
		if part.FormName() == "file" {
			req.Package = part
			return req, func() { _ = part.Close() }, true
		}
		b, _ := io.ReadAll(io.LimitReader(part, 64<<10))
		v := strings.TrimSpace(string(b))
		switch part.FormName() {
		case "grants":
			req.GrantsSet = true
			if err := json.Unmarshal([]byte(v), &req.Grants); err != nil && v != "" {
				httperror.Write(w, r, problem(http.StatusBadRequest, "plugin_install_form", "grants is a JSON array"))
				return nil, nil, false
			}
		case "libraries":
			req.GrantsSet = true
			if err := json.Unmarshal([]byte(v), &req.Libraries); err != nil && v != "" {
				httperror.Write(w, r, problem(http.StatusBadRequest, "plugin_install_form", "libraries is a JSON array"))
				return nil, nil, false
			}
		case "all_libraries":
			req.GrantsSet = true
			req.AllLibraries, _ = strconv.ParseBool(v)
		case "enable":
			req.Enable, _ = strconv.ParseBool(v)
		case "confirm_name":
			req.ConfirmName = v
		case "development":
			// `mkp run --home` (story 54.12): marked Development, an unreviewed level, so
			// the home's Allow unreviewed plugins gates it as any unreviewed file
			if dev, _ := strconv.ParseBool(v); dev {
				req.ReviewLevel = "development"
			}
		}
		_ = part.Close()
	}
	httperror.Write(w, r, problem(http.StatusBadRequest, "plugin_install_form", "no file part (send the fields first, the file last)"))
	return nil, nil, false
}

func (h *Admin) install(w http.ResponseWriter, r *http.Request) {
	h.installAs(w, r, "")
}

func (h *Admin) update(w http.ResponseWriter, r *http.Request) {
	h.installAs(w, r, chi.URLParam(r, "id"))
}

func (h *Admin) installAs(w http.ResponseWriter, r *http.Request, expect string) {
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct == "application/json" {
		// {store: {id, version}, grants…}: install or update from the store (54.17 §5)
		h.installFromStore(w, r, expect)
		return
	}
	req, done, ok := h.installForm(w, r, expect)
	if !ok {
		return
	}
	defer done()
	res, err := h.L.Install(r.Context(), *req, h.actor(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	d, err := h.L.Show(r.Context(), res.PluginID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if res.Already || res.Updated {
		status = http.StatusOK
	}
	common.WriteJSON(w, r, status, map[string]any{"result": res, "plugin": d})
}

// reportLogs is PUT /api/plugins/{id}/report-logs {include}: whether problem reports carry
// the plugin's log lines (story 54.09 §3).
func (h *Admin) reportLogs(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Include *bool `json:"include"`
	}
	if e := common.ReadJSON(r, &body, 1<<10); e != nil {
		httperror.Write(w, r, e)
		return
	}
	if body.Include == nil {
		httperror.Write(w, r, problem(http.StatusBadRequest, "plugin_invalid", "include is required"))
		return
	}
	id := chi.URLParam(r, "id")
	if err := h.L.SetReportLogs(r.Context(), id, *body.Include, h.actor(r)); err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"plugin_id": id, "report_logs": *body.Include})
}

func (h *Admin) grants(w http.ResponseWriter, r *http.Request) {
	var g pl.GrantSet
	if e := common.ReadJSON(r, &g, 64<<10); e != nil {
		httperror.Write(w, r, e)
		return
	}
	out, err := h.L.SetGrants(r.Context(), chi.URLParam(r, "id"), g, h.actor(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, out)
}

// apply applies one change of the plugin's component through the components service and answers the
// plugin as it now is.
func (h *Admin) apply(w http.ResponseWriter, r *http.Request, ch svc.Change) {
	id := chi.URLParam(r, "id")
	// a Maktaba-published plugin's switch is its component's desired row (story 54.44)
	ch.ID = pl.ComponentOf(id)
	if err := h.L.Exists(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	// {"with_conflicts": true}: turning it on also turns off what it cannot run with, in
	// the same transaction (the answer to a 409 component_conflicts, which names them)
	var body struct {
		WithConflicts bool `json:"with_conflicts"`
	}
	if r.ContentLength != 0 {
		if e := common.ReadJSON(r, &body, 1<<10); e != nil {
			httperror.Write(w, r, e)
			return
		}
	}
	req := svc.Request{Changes: []svc.Change{ch}, WithConflicts: body.WithConflicts}
	if _, err := h.L.Components.Apply(r.Context(), req, h.actor(r)); err != nil {
		h.fail(w, r, err)
		return
	}
	h.show(w, r)
}

// removePublished is a Maktaba plugin's removal (story 54.46 §3): its component's want is
// absent. Its running jobs drain and its queued ones wait, parked with component_off, never
// dropped; a plugin other components on need is refused with what needs it
// (component_required_by). The data it wrote stays (the remove route refuses purge), and the
// answer names its data page, where each part is seen and may be deleted on its own (Epic 62
// story 62.11), as a third-party plugin's removal does.
func (h *Admin) removePublished(w http.ResponseWriter, r *http.Request, id string) {
	fp := pl.Published(id)
	req := svc.Request{Changes: []svc.Change{{ID: fp.Trusted.Component, Want: components.WantAbsent}}}
	parked := 0
	_ = h.L.DB.QueryRowContext(r.Context(), `SELECT count(*) FROM processing_jobs WHERE stage = ANY($1) AND state = 'pending'`,
		pq.Array(fp.Stages)).Scan(&parked)
	if _, err := h.L.Components.Apply(r.Context(), req, h.actor(r)); err != nil {
		h.fail(w, r, err)
		return
	}
	// a plugin that came from the store leaves no package behind (its code is never run
	// from there)
	if err := h.L.DropStorePackage(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusAccepted, map[string]any{"id": id, "want": components.WantAbsent,
		"queued_jobs_parked": parked, "data_page": inventory.DataPage(id)})
}

// installPublished installs a Maktaba plugin (story 54.46 §2), from this release when it
// carries the plugin: its component's want installed (off until turned on; "enable": true
// turns it on at once), and nothing is downloaded. A plugin this release does not carry
// (story 54.50) comes from the store, at this server's version. Its parked jobs run again
// once it is on. The answer is the plugin's page with the install's result: a plugin that
// could not be turned on is installed and off, and the result says why. Any other plugin installs from a file or the store (POST
// /api/plugins/install).
func (h *Admin) installPublished(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !pl.IsPublished(id) {
		httperror.Write(w, r, problem(http.StatusNotFound, "plugin_not_installed",
			id+" is not one of Maktaba's plugins: install it from a file or the store"))
		return
	}
	var body struct {
		Enable bool `json:"enable"`
	}
	if r.ContentLength != 0 {
		if e := common.ReadJSON(r, &body, 1<<10); e != nil {
			httperror.Write(w, r, e)
			return
		}
	}
	if !h.L.IsBundled(id) {
		if !h.catalogReady(w, r) {
			return
		}
		res, err := h.Catalog.InstallFromStore(r.Context(), h.L, id, h.L.Version, &pl.InstallRequest{Enable: body.Enable}, h.actor(r))
		if err != nil {
			h.catalogFail(w, r, err)
			return
		}
		h.showInstalled(w, r, res)
		return
	}
	want := components.WantInstalled
	if body.Enable {
		want = components.WantEnabled
	}
	req := svc.Request{Changes: []svc.Change{{ID: pl.ComponentOf(id), Want: want}}}
	if _, err := h.L.Components.Apply(r.Context(), req, h.actor(r)); err != nil {
		h.fail(w, r, err)
		return
	}
	// it is the release's now, whatever package it came in before
	if err := h.L.DropStorePackage(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	h.showInstalled(w, r, &pl.InstallResult{PluginID: id, Version: components.CleanVersion(h.L.Version), Enabled: body.Enable})
}

// showInstalled answers a Maktaba plugin's page as it is now, and what its install did.
func (h *Admin) showInstalled(w http.ResponseWriter, r *http.Request, res *pl.InstallResult) {
	d, err := h.L.Show(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, struct {
		*pl.Detail
		Result *pl.InstallResult `json:"result"`
	}{d, res})
}

func (h *Admin) switchTo(want string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { h.apply(w, r, svc.Change{Want: want}) }
}

func (h *Admin) hold(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		held := on
		h.apply(w, r, svc.Change{Hold: &held})
	}
}

// rollback switches to the kept version. clear_data=true, for a kept version that cannot
// read the data (409 plugin_data_newer), carries the confirm of a preview of the plugin's
// stored data in its body ({deletion_id, token}, Epic 62 story 62.06 §4): without it, 409
// plugin_delete_token.
func (h *Admin) rollback(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var clearReq *inventory.ClearData
	if r.URL.Query().Get("clear_data") == "true" {
		clearReq = &inventory.ClearData{}
		if r.ContentLength != 0 {
			if e := common.ReadJSON(r, clearReq, 1<<10); e != nil {
				httperror.Write(w, r, e)
				return
			}
		}
	}
	if err := h.L.Rollback(r.Context(), id, clearReq, h.actor(r)); err != nil {
		h.fail(w, r, err)
		return
	}
	h.show(w, r)
}

// remove is want absent (the supervisor removes the files once the jobs drained). It never
// deletes the plugin's data: purge=true is 409 plugin_delete_itemised, naming the data page
// where each part is seen and deleted alone (Epic 62 story 62.06 §4), and nothing changes. A
// Maktaba plugin's removal is its component's (story 54.46 §3).
func (h *Admin) remove(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if r.URL.Query().Get("purge") == "true" {
		httperror.Write(w, r, inventory.ItemisedRefusal(id))
		return
	}
	if pl.IsPublished(id) {
		h.removePublished(w, r, id)
		return
	}
	cid := components.PluginPrefix + id
	if _, err := h.L.Show(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	queued := 0
	_ = h.L.DB.QueryRowContext(r.Context(), `SELECT count(*) FROM processing_jobs j JOIN job_stages s ON s.stage = j.stage
		WHERE s.extension = $1 AND j.state = 'pending'`, "plugin:"+id).Scan(&queued)
	actor := h.actor(r)
	if _, err := h.L.Components.Apply(r.Context(), svc.Request{Changes: []svc.Change{{ID: cid, Want: components.WantAbsent}}}, actor); err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusAccepted, map[string]any{"id": id, "want": components.WantAbsent,
		"queued_jobs_dropped": queued, "data_page": inventory.DataPage(id)})
}

// writes are the plugin's writes, newest first; ?state=revertible|changed|undone keeps
// those (story 62.06 §2). A removed plugin's are listed too.
func (h *Admin) writes(w http.ResponseWriter, r *http.Request) {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	out, err := h.L.Writes(r.Context(), chi.URLParam(r, "id"), r.URL.Query().Get("state"), before, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"writes": out})
}

// revert undoes the named writes ({"ids": […]}), or every revertible one ({"all": true}:
// Undo its changes on the data page). Each only where its target still holds the plugin's
// value: a write someone changed since is never touched.
func (h *Admin) revert(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
		All bool    `json:"all"`
	}
	if e := common.ReadJSON(r, &in, 64<<10); e != nil {
		httperror.Write(w, r, e)
		return
	}
	if len(in.IDs) == 0 && !in.All {
		httperror.Write(w, r, problem(http.StatusBadRequest, "plugin_invalid", "name the writes to revert, or all"))
		return
	}
	ids := in.IDs
	if in.All {
		ids = nil
	}
	n, err := h.L.Revert(r.Context(), chi.URLParam(r, "id"), ids, h.actor(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"reverted": n})
}

func (h *Admin) getSettings(w http.ResponseWriter, r *http.Request) {
	out, err := h.L.GetSettings(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, out)
}

func (h *Admin) putSettings(w http.ResponseWriter, r *http.Request) {
	var values map[string]any
	if e := common.ReadJSON(r, &values, 256<<10); e != nil {
		httperror.Write(w, r, e)
		return
	}
	out, err := h.L.PutSettings(r.Context(), chi.URLParam(r, "id"), values, h.actor(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, out)
}

// GET /api/plugins/panel-order: the plugins with panels, in the order pages show them
// (story 54.20 §1), and the stored order.
func (h *Admin) getPanelOrder(w http.ResponseWriter, r *http.Request) {
	list, order, err := h.L.PanelPlugins(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"plugins": list, "order": order})
}

// PUT /api/plugins/panel-order {"order": [plugin ids]}.
func (h *Admin) putPanelOrder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Order []string `json:"order"`
	}
	if e := common.ReadJSON(r, &body, 16<<10); e != nil {
		httperror.Write(w, r, e)
		return
	}
	order, err := h.L.SetPanelOrder(r.Context(), body.Order, h.actor(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"order": order})
}
