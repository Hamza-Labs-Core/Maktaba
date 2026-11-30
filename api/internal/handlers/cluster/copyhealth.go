package cluster

import (
	"context"
	"errors"
	"net/http"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
)

// CopyKeeper is the home's side of the machines' copies of its database (cluster.Copies):
// a machine's copy as its admin sees it, and its repair.
type CopyKeeper interface {
	Health(ctx context.Context, node string) (cluster.CopyHealth, error)
	Repair(ctx context.Context, node string) (cluster.CopyHealth, error)
}

// copyOf answers for a machine's copy: the keeper, and the machine (an approved full one).
func (h *Handler) copyOf(w http.ResponseWriter, r *http.Request) (CopyKeeper, string, bool) {
	if !requireAdmin(w, r) {
		return nil, "", false
	}
	n, ok := h.node(w, r)
	if !ok {
		return nil, "", false
	}
	var k CopyKeeper
	if h.Copies != nil {
		k = h.Copies()
	}
	if k == nil {
		httperror.Write(w, r, problem(http.StatusConflict, "copies_not_kept", "no copies here",
			"this home keeps no copies of its database (it runs no Postgres the machines copy)"))
		return nil, "", false
	}
	if n.State != cluster.StateApproved || !n.FullNode {
		httperror.Write(w, r, problem(http.StatusConflict, "no_copy", "no copy",
			"only an approved full machine keeps a copy of this home's database").With("state", n.State))
		return nil, "", false
	}
	return k, n.ID, true
}

// CopyHealth answers GET /api/cluster/nodes/{id}/copy (admin): the machine's copy as it
// reported it, the slots this home keeps for it with the changes each holds, and each
// table still being copied.
func (h *Handler) CopyHealth(w http.ResponseWriter, r *http.Request) {
	k, id, ok := h.copyOf(w, r)
	if !ok {
		return
	}
	health, err := k.Health(r.Context(), id)
	if h.copyErr(w, r, err) {
		return
	}
	common.WriteJSON(w, r, http.StatusOK, health)
}

// RepairCopy answers POST /api/cluster/nodes/{id}/copy/repair (admin): what the home does
// every minute for the machines' copies, for this machine now and with a shorter bound for
// a table's COPY that stopped (cluster.RepairStallAfter): that COPY ended (its table is
// copied anew), a slot a table's copy no longer needs dropped. Its health after, with what
// was done.
func (h *Handler) RepairCopy(w http.ResponseWriter, r *http.Request) {
	k, id, ok := h.copyOf(w, r)
	if !ok {
		return
	}
	health, err := k.Repair(r.Context(), id)
	if h.copyErr(w, r, err) {
		return
	}
	h.log().Info("cluster: an admin repaired a machine's copy", "node_id", id, "actor", actor(r),
		"actions", len(health.Actions), "event", "cluster_copy_repaired")
	common.WriteJSON(w, r, http.StatusOK, health)
}

func (h *Handler) copyErr(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, cluster.ErrNoCopy):
		httperror.Write(w, r, problem(http.StatusConflict, "no_copy", "no copy",
			"only an approved full machine keeps a copy of this home's database"))
	default:
		errInternal(w, r, "copy health", err)
	}
	return true
}
