package serversettings

// Connecting this home to Maktaba Cloud (Epic 25), for the web's Manage → System → Cloud
// status:
//
//	GET  /api/server/cloud          the supervisor's /config/cloud: whether this home is
//	                                connected or can be, its subdomain and name; never the
//	                                claim code ({available: false} without a supervisor)
//	POST /api/server/cloud/connect  {"claim_code", "slug", "name"?}: saved for the relay
//	                                agent, which redeems the code once the server has started
//	                                again (202); 422 {errors: [{field, message}]}; 409 when
//	                                this home is connected already or cannot be
//
// They proxy the supervisor. Admins only (403 before the supervisor is called); a connect is
// audited (category 'server') with its subdomain and name, never the claim code.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/components"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	comps "github.com/Hamza-Labs-Core/Maktaba/shared/components"
	"github.com/Hamza-Labs-Core/Maktaba/shared/components/store"
)

// ActionCloudConnect is the audit action of a connect to Maktaba Cloud asked for.
const ActionCloudConnect = "cloud-connect-requested"

// cloudComponents are turned on with a connect: a home seeded before it was connected has
// them off, and the desired state wins over server.toml, so the relay agent would never
// start. cloud.direct, which opens a port on the router, stays as the admin has it.
var cloudComponents = []string{"cloud.link", "cloud.relay"}

func (h *Handler) mountCloud(r chi.Router) {
	r.Get("/api/server/cloud", h.admin(h.storageGet("cloud")))
	r.Post("/api/server/cloud/connect", h.admin(h.cloudConnect))
}

func (h *Handler) cloudConnect(w http.ResponseWriter, r *http.Request) {
	if h.Supervisor == nil {
		httperror.Write(w, r, httperror.Conflict("no-supervisor", errNoSupervisor.Error()))
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, common.MaxBodyBytes))
	if err != nil {
		httperror.Write(w, r, httperror.BadRequest("body too large"))
		return
	}
	var in struct {
		ClaimCode string `json:"claim_code"`
		Slug      string `json:"slug"`
		Name      string `json:"name,omitempty"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		httperror.Write(w, r, httperror.BadRequest("the connection is not a JSON object"))
		return
	}
	fwd, _ := json.Marshal(in)
	// the components are written first and kept only when the supervisor takes the connect:
	// neither half is ever left without the other
	commit, undo, err := h.cloudComponentsOn(r.Context())
	if err != nil {
		httperror.Write(w, r, httperror.Internal("turn on the cloud link").Wrap(err))
		return
	}
	defer undo()
	code, resp, err := h.Supervisor.call(r.Context(), http.MethodPost, "cloud/connect", fwd)
	if err != nil {
		httperror.Write(w, r, httperror.BadGateway("the server's supervisor did not answer").Wrap(err))
		return
	}
	if code == http.StatusAccepted {
		if err := commit(); err != nil {
			httperror.Write(w, r, httperror.Internal("turn on the cloud link").Wrap(err))
			return
		}
		h.audit(r, ActionCloudConnect, map[string]any{"slug": in.Slug, "name": in.Name})
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(resp)
}

// cloudComponentsOn turns cloudComponents on (a stop on them cleared: the admin asks for
// them now) in a transaction commit keeps and undo drops (nothing after a commit).
func (h *Handler) cloudComponentsOn(ctx context.Context) (commit func() error, undo func(), err error) {
	if h.DB == nil {
		return func() error { return nil }, func() {}, nil
	}
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	undo = func() { _ = tx.Rollback() }
	a := components.AdminAudit(ctx, tx)
	a.Action = "component.enable"
	st := store.New(h.DB)
	for _, id := range cloudComponents {
		if _, err := components.SetDesiredTx(ctx, st, tx, store.Desired{ID: id, Want: comps.WantEnabled}, a); err != nil {
			undo()
			return nil, nil, err
		}
	}
	return tx.Commit, undo, nil
}
