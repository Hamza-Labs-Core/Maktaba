package cluster

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
)

// The storage check's fix button (System health → a machine's library storage):
//
//	PUT  /api/cluster/storage/mounts/{machine}  admin: {local, host, export, options}
//	                                            how the machine mounts a folder (NFS)
//	POST /api/cluster/storage/remount           admin: {machine, local}
//	                                            the machine remounts it within 30 s
//
// {machine} is "home" or a node's id. Both are admin only, checked here, not
// by the page: a remount runs mount on the machine.

// MountRequest is the body of PUT /api/cluster/storage/mounts/{machine}.
type MountRequest struct {
	Local   string `json:"local"`
	Host    string `json:"host"`
	Export  string `json:"export"`
	Options string `json:"options"`
}

// RemountBody is the body of POST /api/cluster/storage/remount.
type RemountBody struct {
	Machine string `json:"machine"`
	Local   string `json:"local"`
}

func (h *Handler) mountMounts(r chi.Router) {
	r.Put("/api/cluster/storage/mounts/{machine}", h.PutMount)
	r.Post("/api/cluster/storage/remount", h.PostRemount)
}

func (h *Handler) mountsOr404(w http.ResponseWriter, r *http.Request) bool {
	if h.Mounts == nil {
		httperror.Write(w, r, problem(http.StatusNotFound, "not_found", "mounts unavailable", ""))
		return false
	}
	return true
}

// machineOr404 accepts "home" or the id of a machine the home knows.
func (h *Handler) machineOr404(w http.ResponseWriter, r *http.Request, machine string) (string, bool) {
	machine = strings.TrimSpace(machine)
	if machine == HomeMachine {
		return machine, true
	}
	if machine != "" && h.Store != nil {
		if _, err := h.Store.Node(r.Context(), machine); err == nil {
			return machine, true
		} else if !errors.Is(err, cluster.ErrNotFound) {
			errInternal(w, r, "read the machine", err)
			return "", false
		}
	}
	httperror.Write(w, r, problem(http.StatusNotFound, "not_found", "no such machine", ""))
	return "", false
}

// PutMount implements PUT /api/cluster/storage/mounts/{machine}: the admin
// says how a folder of the machine's path map is mounted (an NFS export, no
// credentials). It replaces the definition the machine learnt for it.
func (h *Handler) PutMount(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !h.mountsOr404(w, r) {
		return
	}
	machine, ok := h.machineOr404(w, r, chi.URLParam(r, "machine"))
	if !ok {
		return
	}
	var req MountRequest
	if e := common.ReadJSON(r, &req, 0); e != nil {
		httperror.Write(w, r, e)
		return
	}
	defs, err := h.Mounts.PutMount(r.Context(), machine, cluster.MountDef{
		Local: req.Local, Protocol: "nfs", Host: req.Host, Export: req.Export, Options: req.Options,
	})
	if errors.Is(err, cluster.ErrBadMount) {
		httperror.Write(w, r, httperror.BadRequest(err.Error()))
		return
	}
	if err != nil {
		errInternal(w, r, "save the mount", err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"machine": machine, "mounts": defs})
}

// PostRemount implements POST /api/cluster/storage/remount: the machine's
// worker that checks the storage mounts the folder again with its stored
// definition and checks the storage at once; System health shows the outcome.
func (h *Handler) PostRemount(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !h.mountsOr404(w, r) {
		return
	}
	var req RemountBody
	if e := common.ReadJSON(r, &req, 0); e != nil {
		httperror.Write(w, r, e)
		return
	}
	machine, ok := h.machineOr404(w, r, req.Machine)
	if !ok {
		return
	}
	if !strings.HasPrefix(strings.TrimSpace(req.Local), "/") {
		httperror.Write(w, r, httperror.BadRequest("local: the folder to remount, an absolute path"))
		return
	}
	got, err := h.Mounts.RequestRemount(r.Context(), machine, req.Local, actor(r), h.now())
	switch {
	case errors.Is(err, cluster.ErrNoMount):
		httperror.Write(w, r, problem(http.StatusNotFound, "not_found", "no mount defined", err.Error()))
	case errors.Is(err, cluster.ErrRemountPending):
		httperror.Write(w, r, problem(http.StatusConflict, "conflict", "remount already waiting", err.Error()))
	case err != nil:
		errInternal(w, r, "request the remount", err)
	default:
		common.WriteJSON(w, r, http.StatusAccepted, map[string]any{"machine": machine, "remount": got})
	}
}
