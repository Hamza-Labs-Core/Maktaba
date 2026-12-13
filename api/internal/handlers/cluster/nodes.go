package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/common"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/httperror"
)

// NodeWorker is one of a machine's workers.
type NodeWorker struct {
	ID         string          `json:"id"`
	Host       string          `json:"host"`
	Online     bool            `json:"online"`
	LastSeenAt time.Time       `json:"last_seen_at"`
	Stages     []string        `json:"stages"`
	StagesOff  json.RawMessage `json:"stages_off"`
}

// Node is a machine as the admin sees it: the row without keys or
// secrets, its workers and its stage switches.
type Node struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	State          string          `json:"state"`
	Expired        bool            `json:"expired"`
	OS             *string         `json:"os"`
	Arch           *string         `json:"arch"`
	Versions       json.RawMessage `json:"versions"`
	Capabilities   json.RawMessage `json:"capabilities"`
	Storage        json.RawMessage `json:"storage"`
	PathMap        json.RawMessage `json:"path_map"`
	PathMapSource  *string         `json:"path_map_source"`
	Drain          bool            `json:"drain"`
	CodeAttempts   int             `json:"code_attempts"`
	AttemptsLeft   int             `json:"attempts_left"`
	ExpiresAt      *time.Time      `json:"expires_at"`
	DBRole         *string         `json:"db_role"`
	RemoteAddr     *string         `json:"remote_addr"`
	CreatedAt      time.Time       `json:"created_at"`
	ApprovedAt     *time.Time      `json:"approved_at"`
	ApprovedBy     *string         `json:"approved_by"`
	RevokedAt      *time.Time      `json:"revoked_at"`
	LastSeenAt     *time.Time      `json:"last_seen_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
	Online         bool            `json:"online"`
	Workers        []NodeWorker    `json:"workers"`
	StageOverrides map[string]bool `json:"stage_overrides"`
	// Epic 35 (stories 35.8, 35.11): a full node's release, platform and own web
	// address (the Machines page links to it); full_node false = worker-only (the
	// pipeline alone; it converts on its next update or installer run); vod is the
	// VOD fallback when the machine cannot read the share (design §11.5).
	Version  *string `json:"version"`
	Platform *string `json:"platform"`
	WebURL   *string `json:"web_url"`
	FullNode bool    `json:"full_node"`
	// FullCapable: the machine says it can be full; FullAllowed: an admin allowed it.
	FullCapable bool `json:"full_capable"`
	FullAllowed bool `json:"full_allowed"`
	// WorkerConvert is what becomes of a worker-only machine: next_update (its next
	// update makes it a full node) or installer (its pipeline is too old for that: re-run
	// the installer once); "" when not known.
	WorkerConvert string          `json:"worker_convert,omitempty"`
	VOD           json.RawMessage `json:"vod"`
	UpdateState   json.RawMessage `json:"update_state"`
	// Copy: the full node's copy of this database (Epic 37): its state, how far
	// behind, when it last applied the home's changes; copy_reported_at when it said so.
	Copy           json.RawMessage `json:"copy"`
	CopyReportedAt *time.Time      `json:"copy_reported_at"`
	// Path is the machine's way to the home (cluster.ClassifyPath): straight, or through
	// another device the home sees its connections come from; absent while it is not
	// connected, or on a home that cannot see its database's sessions.
	Path *cluster.NetPath `json:"path,omitempty"`
}

// liveStates are the machine agents' last update.state (nil without the hub).
func (h *Handler) liveStates() map[string]json.RawMessage {
	if h.LiveStates == nil {
		return nil
	}
	return h.LiveStates()
}

// live is a node's view with its machine agent's last update.state, when it is connected.
func (h *Handler) live(v Node, states map[string]json.RawMessage) Node {
	if st, ok := states[v.ID]; ok && len(st) > 0 {
		v.UpdateState = st
	}
	return v
}

func view(n cluster.Node, workers []cluster.NodeWorker, stages map[string]bool, now time.Time) Node {
	out := Node{
		ID: n.ID, Name: n.Name, State: n.State, Expired: expired(n, now),
		OS: n.OS, Arch: n.Arch,
		Versions: n.Versions, Capabilities: n.Capabilities, Storage: n.Storage,
		PathMap: n.PathMap, PathMapSource: n.PathMapSource, Drain: n.Drain,
		CodeAttempts: n.CodeAttempts, ExpiresAt: n.ExpiresAt, DBRole: n.DBRole, RemoteAddr: n.RemoteAddr,
		CreatedAt: n.CreatedAt, ApprovedAt: n.ApprovedAt, ApprovedBy: n.ApprovedBy, RevokedAt: n.RevokedAt,
		LastSeenAt: n.LastSeenAt, UpdatedAt: n.UpdatedAt,
		Workers: []NodeWorker{}, StageOverrides: map[string]bool{},
		Version: n.Version, Platform: n.Platform, WebURL: n.WebURL, FullNode: n.FullNode,
		FullCapable: n.FullCapable, FullAllowed: n.FullAllowed,
		VOD: n.VOD, UpdateState: n.UpdateState, Copy: n.Copy, CopyReportedAt: n.CopyReportedAt,
	}
	if out.Copy == nil {
		out.Copy = json.RawMessage("{}")
	}
	if out.VOD == nil {
		out.VOD = json.RawMessage("{}")
	}
	if out.UpdateState == nil {
		out.UpdateState = json.RawMessage("{}")
	}
	if out.PathMap == nil {
		out.PathMap = json.RawMessage("null")
	}
	if n.State == cluster.StatePending {
		out.AttemptsLeft = max(MaxCodeAttempts-n.CodeAttempts, 0)
	}
	live := func(t time.Time) bool { return now.Sub(t) <= OnlineWindow }
	if n.LastSeenAt != nil && live(*n.LastSeenAt) {
		out.Online = true
	}
	for _, w := range workers {
		nw := NodeWorker{ID: w.ID, Host: w.Host, Online: live(w.LastSeenAt), LastSeenAt: w.LastSeenAt,
			Stages: w.Stages, StagesOff: w.StagesOff}
		if nw.Stages == nil {
			nw.Stages = []string{}
		}
		if nw.StagesOff == nil {
			nw.StagesOff = json.RawMessage("{}")
		}
		if nw.Online {
			out.Online = true
		}
		if out.LastSeenAt == nil || w.LastSeenAt.After(*out.LastSeenAt) {
			t := w.LastSeenAt
			out.LastSeenAt = &t
		}
		out.Workers = append(out.Workers, nw)
	}
	for s, on := range stages {
		out.StageOverrides[s] = on
	}
	return out
}

func (h *Handler) views(ctx context.Context, now time.Time) ([]Node, error) {
	nodes, err := h.Store.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	stages, err := h.Store.Stages(ctx)
	if err != nil {
		return nil, err
	}
	workers, err := h.Store.Workers(ctx)
	if err != nil {
		return nil, err
	}
	byNode := map[string][]cluster.NodeWorker{}
	for _, w := range workers {
		byNode[w.NodeID] = append(byNode[w.NodeID], w)
	}
	out := make([]Node, 0, len(nodes))
	live := h.liveStates()
	var convert map[string]string
	if h.WorkerConvert != nil {
		convert = h.WorkerConvert(ctx)
	}
	for _, n := range nodes {
		v := h.live(view(n, byNode[n.ID], stages[n.ID], now), live)
		if !v.FullNode {
			v.WorkerConvert = convert[n.ID]
		}
		out = append(out, v)
	}
	h.paths(ctx, out, live)
	return out, nil
}

// paths gives each connected machine its way to the home: what its machine agent says of
// its network (its live update.state) against where the home's database sees its sessions
// come from. A home that cannot read those sees none, and says nothing.
func (h *Handler) paths(ctx context.Context, nodes []Node, live map[string]json.RawMessage) {
	if h.SeenAddrs == nil || len(live) == 0 {
		return
	}
	var seen map[string][]string
	read := false
	for i := range nodes {
		n := &nodes[i]
		nw := cluster.NetworkOf(live[n.ID])
		if n.State != cluster.StateApproved || nw == nil {
			continue
		}
		if !read {
			read = true
			s, err := h.SeenAddrs(ctx)
			if err != nil {
				h.log().DebugContext(ctx, "cluster: the machines' sessions could not be read", "err", err)
			}
			seen = s
		}
		role := ""
		if n.DBRole != nil {
			role = *n.DBRole
		}
		p := cluster.ClassifyPath(cluster.NodeSeen(seen, role), nw)
		n.Path = &p
	}
}

// MachinePaths are the approved machines' ways to the home, by name (System health).
func (h *Handler) MachinePaths(ctx context.Context) ([]cluster.MachinePath, error) {
	views, err := h.views(ctx, h.now())
	if err != nil {
		return nil, err
	}
	out := []cluster.MachinePath{}
	for _, v := range views {
		if v.Path != nil {
			out = append(out, cluster.MachinePath{ID: v.ID, Name: v.Name, Path: *v.Path})
		}
	}
	return out, nil
}

// writeNode answers with the machine's current view.
func (h *Handler) writeNode(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	now := h.now()
	n, err := h.Store.Node(ctx, id)
	if errors.Is(err, cluster.ErrNotFound) {
		httperror.Write(w, r, httperror.NotFound("machine"))
		return
	} else if err != nil {
		errInternal(w, r, "read node", err)
		return
	}
	stages, err := h.Store.Stages(ctx)
	if err != nil {
		errInternal(w, r, "read stage switches", err)
		return
	}
	workers, err := h.Store.Workers(ctx)
	if err != nil {
		errInternal(w, r, "read workers", err)
		return
	}
	var mine []cluster.NodeWorker
	for _, wk := range workers {
		if wk.NodeID == id {
			mine = append(mine, wk)
		}
	}
	live := h.liveStates()
	v := []Node{h.live(view(n, mine, stages[id], now), live)}
	h.paths(ctx, v, live)
	common.WriteJSON(w, r, http.StatusOK, v[0])
}

// OfflineMachines are the approved machines that are not online now, by the Machines page's
// own rule (neither the machine nor any of its workers seen within OnlineWindow), sorted:
// the dashboards' Overview ranks them first (story 53.12).
func (h *Handler) OfflineMachines(ctx context.Context) ([]string, error) {
	nodes, err := h.Store.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	workers, err := h.Store.Workers(ctx)
	if err != nil {
		return nil, err
	}
	byNode := map[string][]cluster.NodeWorker{}
	for _, w := range workers {
		byNode[w.NodeID] = append(byNode[w.NodeID], w)
	}
	now := h.now()
	out := []string{}
	for _, n := range nodes {
		if n.State == cluster.StateApproved && !view(n, byNode[n.ID], nil, now).Online {
			out = append(out, n.ID)
		}
	}
	sort.Strings(out)
	return out, nil
}

// HomeMachine is the machine id the home's own lines carry on the dashboards
// (shared/components/store.Home).
const HomeMachine = cluster.HomeMachine

// MachineNames are the names the Machines page shows for the machine ids asked (the home's
// own name for HomeMachine, each joined machine's name for its node id); an id it has no
// name for is left out. The dashboards' Overview names its machines with them (story
// 53.12). The names are the user's text: the caller bounds them for display.
func (h *Handler) MachineNames(ctx context.Context, ids []string) (map[string]string, error) {
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	out := map[string]string{}
	if len(want) == 0 {
		return out, nil
	}
	nodes, err := h.Store.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	for _, n := range nodes {
		if want[n.ID] && n.Name != "" {
			out[n.ID] = n.Name
		}
	}
	if want[HomeMachine] && out[HomeMachine] == "" {
		if id, err := h.Store.Identity(ctx); err == nil && id.Name != "" {
			out[HomeMachine] = id.Name
		}
	}
	return out, nil
}
