package cluster

import (
	"context"
	"net/http"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/auth/principal"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
)

// fakeCopies is the home's side of the copies as the handler sees it.
type fakeCopies struct{ health, repairs []string }

func (f *fakeCopies) Health(_ context.Context, node string) (cluster.CopyHealth, error) {
	f.health = append(f.health, node)
	return cluster.CopyHealth{Node: node, CapBytes: 20 << 30, Slots: []cluster.SlotHealth{}, Tables: []cluster.TableHealth{
		{Table: "events", State: "stuck", Received: 1 << 20, Sent: 2 << 20, IdleS: 3600, HeldBytes: 10 << 30}}}, nil
}

func (f *fakeCopies) Repair(_ context.Context, node string) (cluster.CopyHealth, error) {
	f.repairs = append(f.repairs, node)
	return cluster.CopyHealth{Node: node, Actions: []cluster.SyncAction{{Kind: "ended_stalled", Node: node, Table: "events"}}}, nil
}

// fullMachine is an approved full machine with a copy.
func (f *fixture) fullMachine() *fakeCopies {
	f.t.Helper()
	f.openJoins()
	jr := f.join()
	decode(f.t, f.approve(nodeCode(f.t, jr.HomePubkey)), 200, nil)
	f.store.SetFullCapable(nodeID, true)
	decode(f.t, f.do("PUT", "/api/cluster/nodes/"+nodeID, `{"full_allowed":true}`, admin()), 200, nil)
	k := &fakeCopies{}
	f.h.Copies = func() CopyKeeper { return k }
	return k
}

// A machine's copy, and its repair, are the admin's alone: no one else reads it or runs
// the repair, and the repair is never run by a read.
func TestACopysHealthAndRepairAreTheAdmins(t *testing.T) {
	f := newFixture(t)
	k := f.fullMachine()
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/cluster/nodes/" + nodeID + "/copy"},
		{"POST", "/api/cluster/nodes/" + nodeID + "/copy/repair"},
	} {
		for _, p := range []*principal.Principal{nil, viewer()} {
			if rec := f.do(c.method, c.path, "", p); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s as %v: %d", c.method, c.path, p, rec.Code)
			}
		}
	}
	if len(k.health)+len(k.repairs) != 0 {
		t.Fatalf("non-admin calls reached the copies: %v %v", k.health, k.repairs)
	}
	var h cluster.CopyHealth
	decode(t, f.do("GET", "/api/cluster/nodes/"+nodeID+"/copy", "", admin()), 200, &h)
	if h.Node != nodeID || len(h.Tables) != 1 || h.Tables[0].State != "stuck" || len(k.repairs) != 0 {
		t.Fatalf("health: %+v, repairs %v", h, k.repairs)
	}
	decode(t, f.do("POST", "/api/cluster/nodes/"+nodeID+"/copy/repair", "", admin()), 200, &h)
	if len(k.repairs) != 1 || k.repairs[0] != nodeID || len(h.Actions) != 1 || h.Actions[0].Kind != "ended_stalled" {
		t.Fatalf("repair: %+v, repairs %v", h, k.repairs)
	}
}

// A machine without a copy, an unknown one, and a home that keeps no copies say so.
func TestACopyThatIsNotThere(t *testing.T) {
	f := newFixture(t)
	if rec := f.do("GET", "/api/cluster/nodes/"+nodeID+"/copy", "", admin()); rec.Code != http.StatusNotFound {
		t.Fatalf("an unknown machine: %d", rec.Code)
	}
	f.openJoins()
	jr := f.join()
	decode(t, f.approve(nodeCode(t, jr.HomePubkey)), 200, nil)
	k := &fakeCopies{}
	f.h.Copies = func() CopyKeeper { return k }
	// approved, not full
	problemOf(t, f.do("POST", "/api/cluster/nodes/"+nodeID+"/copy/repair", "", admin()), 409, "no_copy")
	f.h.Copies = func() CopyKeeper { return nil }
	problemOf(t, f.do("GET", "/api/cluster/nodes/"+nodeID+"/copy", "", admin()), 409, "copies_not_kept")
	if len(k.repairs) != 0 {
		t.Fatal("a repair ran for a machine without a copy")
	}
}
