package cluster

import (
	"errors"
	"net/http"
	"runtime"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/libpaths"
)

// The storage check's fix button (System health → a machine's library storage):
//
//	PUT  /api/cluster/storage/mounts/{machine}  admin: {local, host, export, options}
//	                                            how the machine mounts a folder (NFS)
//	POST /api/cluster/storage/remount           admin: {machine, local}
//	                                            the machine remounts it within 30 s
//	PUT  /api/cluster/storage/auto-remount      admin: {on} the machines mount their
//	                                            dropped shares again by themselves
//	POST /api/cluster/storage/network-folders   admin: {host, export, options?}
//	                                            the home mounts an NFS export as a new
//	                                            folder (the folder picker)
//	DELETE /api/cluster/storage/network-folders?local=  admin: forget one
//
// {machine} is "home" or a node's id. All are admin only, checked here, not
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
	r.Put("/api/cluster/storage/auto-remount", h.PutAutoRemount)
	r.Post("/api/cluster/storage/network-folders", h.PostNetworkFolder)
	r.Delete("/api/cluster/storage/network-folders", h.DeleteNetworkFolder)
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
	if machine == HomeMachine && strings.TrimSpace(req.Options) == "" {
		req.Options = defaultNFSOptions()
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

// PutAutoRemount implements PUT /api/cluster/storage/auto-remount.
func (h *Handler) PutAutoRemount(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !h.mountsOr404(w, r) {
		return
	}
	var req struct {
		On *bool `json:"on"`
	}
	if e := common.ReadJSON(r, &req, 0); e != nil {
		httperror.Write(w, r, e)
		return
	}
	if req.On == nil {
		httperror.Write(w, r, httperror.BadRequest("on: true or false"))
		return
	}
	if err := h.Mounts.SetAutoRemount(r.Context(), *req.On); err != nil {
		errInternal(w, r, "save the automatic reconnect", err)
		return
	}
	common.WriteJSON(w, r, http.StatusOK, map[string]any{"on": *req.On})
}

// homeMounting is what the home's worker can mount, and where its network folders go.
func (h *Handler) homeMounting(r *http.Request) (cluster.HomeMounting, error) {
	if h.Storage == nil {
		return cluster.HomeMounting{Code: cluster.CodeNotReady}, nil
	}
	report, _, err := h.Storage.HomeStorage(r.Context())
	if err != nil {
		return cluster.HomeMounting{}, err
	}
	m, _ := cluster.ParseMounting(report)
	return m, nil
}

// defaultNFSOptions: a Mac asks the NAS for file locks, which many NAS exports do
// not answer, so a file would hang as it opens.
func defaultNFSOptions() string {
	if runtime.GOOS == "darwin" {
		return "rw,nolocks"
	}
	return "rw"
}

// NetworkFolderRequest is the body of POST /api/cluster/storage/network-folders.
type NetworkFolderRequest struct {
	Host    string `json:"host"`
	Export  string `json:"export"`
	Options string `json:"options"`
}

// PostNetworkFolder implements POST /api/cluster/storage/network-folders: an NFS
// export (no credentials) becomes a folder of the home, under the one folder its
// worker mounts such shares in; the caller never names the folder. The worker mounts
// it as for Remount; where it cannot (Linux without root) remount is null and the
// picker shows the command to run. An export the home already has is asked again.
func (h *Handler) PostNetworkFolder(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !h.mountsOr404(w, r) {
		return
	}
	var req NetworkFolderRequest
	if e := common.ReadJSON(r, &req, 0); e != nil {
		httperror.Write(w, r, e)
		return
	}
	m, err := h.homeMounting(r)
	if err != nil {
		errInternal(w, r, "read the home's storage", err)
		return
	}
	if m.Root == "" {
		httperror.Write(w, r, problem(http.StatusConflict, "conflict", "a network folder cannot be added here", "").With("reason", m.Code))
		return
	}
	if strings.TrimSpace(req.Options) == "" {
		req.Options = defaultNFSOptions()
	}
	// checked under the root itself first: the folder's name comes from a clean export
	d, err := cluster.NormaliseMount(cluster.MountDef{Local: m.Root, Protocol: "nfs", Host: req.Host, Export: req.Export, Options: req.Options})
	if err != nil {
		httperror.Write(w, r, httperror.BadRequest(err.Error()))
		return
	}
	ctx := r.Context()
	prev, err := h.Mounts.Remount(ctx, HomeMachine)
	if err != nil {
		errInternal(w, r, "read the remount", err)
		return
	}
	if prev.Pending(h.now()) {
		httperror.Write(w, r, problem(http.StatusConflict, "conflict", "remount already waiting", cluster.ErrRemountPending.Error()).With("reason", "pending"))
		return
	}
	defs, err := h.Mounts.Mounts(ctx, HomeMachine)
	if err != nil {
		errInternal(w, r, "read the mounts", err)
		return
	}
	def, found := cluster.NetworkFolder(defs, m.Root, d)
	if found && cluster.IsNetworkFolder(def.Local, m.Root) {
		def.Options = d.Options
		found = false
	}
	if !found {
		if _, err := h.Mounts.PutMount(ctx, HomeMachine, def); err != nil {
			errInternal(w, r, "save the mount", err)
			return
		}
	}
	out := map[string]any{"machine": HomeMachine, "local": def.Local, "remount": nil, "code": m.Code}
	if m.Supported {
		got, err := h.Mounts.RequestRemount(ctx, HomeMachine, def.Local, actor(r), h.now())
		// another one came in between: the folder is saved, and the worker mounts it by
		// itself after it
		if err != nil && !errors.Is(err, cluster.ErrRemountPending) {
			errInternal(w, r, "request the remount", err)
			return
		}
		out["remount"] = got
	}
	common.WriteJSON(w, r, http.StatusAccepted, out)
}

// DeleteNetworkFolder implements DELETE /api/cluster/storage/network-folders?local=:
// the home forgets a network folder. Nothing is unmounted; a folder a library is in
// stays.
func (h *Handler) DeleteNetworkFolder(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !h.mountsOr404(w, r) {
		return
	}
	m, err := h.homeMounting(r)
	if err != nil {
		errInternal(w, r, "read the home's storage", err)
		return
	}
	local := strings.TrimSuffix(strings.TrimSpace(r.URL.Query().Get("local")), "/") + "/"
	if !cluster.IsNetworkFolder(local, m.Root) {
		httperror.Write(w, r, problem(http.StatusNotFound, "not_found", "no such network folder", ""))
		return
	}
	roots, err := h.Storage.LibraryAccess(r.Context())
	if err != nil {
		errInternal(w, r, "read the libraries", err)
		return
	}
	for _, root := range roots {
		if strings.HasPrefix(strings.ToLower(strings.TrimSuffix(libpaths.ToLocal(root.Path), "/")+"/"), strings.ToLower(local)) {
			httperror.Write(w, r, problem(http.StatusConflict, "conflict", "a library is in this folder", "").With("reason", "in_use"))
			return
		}
	}
	err = h.Mounts.DeleteMount(r.Context(), HomeMachine, local)
	switch {
	case errors.Is(err, cluster.ErrNoMount):
		httperror.Write(w, r, problem(http.StatusNotFound, "not_found", "no such network folder", ""))
	case err != nil:
		errInternal(w, r, "forget the mount", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
