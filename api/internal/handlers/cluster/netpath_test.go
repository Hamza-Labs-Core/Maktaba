package cluster

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
)

// A machine whose connections reach the home through another device is shown so on its
// card (GET /api/cluster, and the machine's view a change answers with), to an admin only: the way a
// machine reaches the home, its addresses and the home's, are the admin's to see.
func TestMachinePathAdminOnly(t *testing.T) {
	f := newFixture(t)
	f.openJoins()
	jr := f.join()
	decode(t, f.approve(nodeCode(t, jr.HomePubkey)), http.StatusOK, nil)
	n, err := f.store.Node(context.Background(), nodeID)
	if err != nil || n.DBRole == nil {
		t.Fatalf("approved node: %+v %v", n, err)
	}
	rep, _, _ := cluster.CopyNames(*n.DBRole)
	f.h.LiveStates = func() map[string]json.RawMessage {
		return map[string]json.RawMessage{nodeID: json.RawMessage(`{"version":"1.5.0","network":{
			"addrs":[{"iface":"Ethernet","ip":"192.168.50.24"},{"iface":"Tailscale","ip":"100.101.102.103"}],
			"home_ip":"192.168.50.177","route_src":"100.101.102.103","route_iface":"Tailscale"}}`)}
	}
	reads := 0
	f.h.SeenAddrs = func(context.Context) (map[string][]string, error) {
		reads++
		return map[string][]string{*n.DBRole: {"192.168.50.94"}, rep: {"192.168.50.94"}}, nil
	}

	// a signed-in user who is not an admin sees neither the list nor the machine
	for _, p := range []struct{ method, path, body string }{
		{"GET", "/api/cluster", ""}, {"PUT", "/api/cluster/nodes/" + nodeID, `{"drain":false}`}} {
		if w := f.do(p.method, p.path, p.body, viewer()); w.Code != http.StatusForbidden {
			t.Fatalf("viewer %s %s: %d %s", p.method, p.path, w.Code, w.Body)
		}
		if w := f.do(p.method, p.path, p.body, nil); w.Code != http.StatusForbidden {
			t.Fatalf("anonymous %s %s: %d", p.method, p.path, w.Code)
		}
	}
	if reads != 0 {
		t.Fatalf("a refused request read the machines' sessions %d times", reads)
	}

	var o struct {
		Nodes []struct {
			ID   string          `json:"id"`
			Path cluster.NetPath `json:"path"`
		} `json:"nodes"`
	}
	decode(t, f.do("GET", "/api/cluster", "", admin()), http.StatusOK, &o)
	want := cluster.NetPath{State: cluster.PathTailscaleSubnet, Seen: "192.168.50.94",
		TailscaleIP: "100.101.102.103", HomeIP: "192.168.50.177"}
	if len(o.Nodes) != 1 || o.Nodes[0].Path != want {
		t.Fatalf("admin's view: %+v", o)
	}

	// the machine's own update.state saying nothing of its network: no path, not a guess
	f.h.LiveStates = func() map[string]json.RawMessage {
		return map[string]json.RawMessage{nodeID: json.RawMessage(`{"version":"1.4.0"}`)}
	}
	var one map[string]json.RawMessage
	decode(t, f.do("PUT", "/api/cluster/nodes/"+nodeID, `{"drain":false}`, admin()), http.StatusOK, &one)
	if _, has := one["path"]; has {
		t.Fatalf("an older machine was given a path: %s", one["path"])
	}

	paths, err := f.h.MachinePaths(context.Background())
	if err != nil || len(paths) != 0 {
		t.Fatalf("MachinePaths without a network: %+v %v", paths, err)
	}
}
