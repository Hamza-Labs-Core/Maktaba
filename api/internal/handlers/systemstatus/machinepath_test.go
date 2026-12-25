package systemstatus

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
)

// Each joined machine's way to the home is an item: OK straight (or over the relay, as set
// up), Degraded through another device, with the address the home sees; a machine whose
// way is not known has none.
func TestCheckMachinePaths(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	h := &Handler{MachinePaths: func(context.Context) ([]cluster.MachinePath, error) {
		return []cluster.MachinePath{
			{ID: "a", Name: "studio", Path: cluster.NetPath{State: cluster.PathDirect}},
			{ID: "b", Name: "windows-pc", Path: cluster.NetPath{State: cluster.PathIndirect, Seen: "192.168.50.94"}},
			{ID: "c", Name: "laptop", Path: cluster.NetPath{State: cluster.PathTailscaleSubnet,
				Seen: "192.168.50.94", TailscaleIP: "100.101.102.103", HomeIP: "192.168.50.177"}},
			{ID: "d", Name: "cloud", Path: cluster.NetPath{State: cluster.PathRemote, HomeIP: "203.0.113.7"}},
			{ID: "e", Name: "old", Path: cluster.NetPath{State: cluster.PathUnknown}},
		}, nil
	}}
	items := checkMachinePaths(context.Background(), &env{h: h, now: now})
	want := map[string][2]string{
		"machine_path:a": {StatusOK, "machine_path_direct"},
		"machine_path:b": {StatusDegraded, "machine_path_indirect"},
		"machine_path:c": {StatusDegraded, "machine_path_tailscale_subnet"},
		"machine_path:d": {StatusOK, "machine_path_remote"},
	}
	if len(items) != len(want) {
		t.Fatalf("items: %+v", items)
	}
	for _, it := range items {
		w, ok := want[it.ID]
		if !ok || it.Status != w[0] || it.Code != w[1] || it.Kind != KindMachinePath || it.Link != "/admin/machines" {
			t.Fatalf("item %s: %+v", it.ID, it)
		}
	}
	if items[1].Reason != "windows-pc reaches the home through 192.168.50.94, not directly." ||
		items[1].Params["seen"] != "192.168.50.94" || items[1].Params["machine"] != "windows-pc" {
		t.Fatalf("indirect: %+v", items[1])
	}

	h.MachinePaths = func(context.Context) ([]cluster.MachinePath, error) { return nil, errors.New("boom") }
	if items := checkMachinePaths(context.Background(), &env{h: h, now: now}); len(items) != 1 ||
		items[0].Code != "machine_path_unreadable" || items[0].Status != StatusDegraded {
		t.Fatalf("unreadable: %+v", items)
	}
	if items := checkMachinePaths(context.Background(), &env{h: &Handler{}, now: now}); items != nil {
		t.Fatalf("not wired: %+v", items)
	}
}
