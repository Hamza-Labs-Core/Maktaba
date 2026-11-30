package router

import (
	"context"
	"database/sql"
	"testing"

	"github.com/go-chi/chi/v5"
)

// System health's machine paths follow the cluster handler MountP31 mounted (the Machines
// page's own view): none before it is mounted, or on a home without one, and the handler's
// answer once it is.
func TestStatusMachinePathsFollowTheCluster(t *testing.T) {
	ctx := context.Background()
	prev := dashboardMachines.Load()
	t.Cleanup(func() { dashboardMachines.Store(prev) })
	dashboardMachines.Store(nil)
	h := MountStatus(chi.NewRouter(), StatusDeps{})
	if h.MachinePaths == nil {
		t.Fatal("MountStatus gave the status handler no machine paths")
	}
	if paths, err := h.MachinePaths(ctx); err != nil || paths != nil {
		t.Fatalf("no cluster: %v %v, want none", paths, err)
	}
	MountP31(chi.NewRouter(), P31Deps{Driver: "sqlite"})
	if paths, err := h.MachinePaths(ctx); err != nil || len(paths) != 0 {
		t.Fatalf("a cluster with no machines: %v %v, want none", paths, err)
	}
}

// Where the database sees each machine's sessions come from is read from Postgres's own
// session list, so it is wired on a Postgres home only; there it asks the database.
func TestP31SeesMachineAddrsOnPostgresOnly(t *testing.T) {
	prev := dashboardMachines.Load()
	t.Cleanup(func() { dashboardMachines.Store(prev) })
	if h := MountP31(chi.NewRouter(), P31Deps{Driver: "sqlite"}); h.SeenAddrs != nil {
		t.Fatal("sqlite: SeenAddrs wired, but there is no session list to read")
	}
	db, err := sql.Open("postgres", "postgres://x:x@127.0.0.1:1/x?sslmode=disable&connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	h := MountP31(chi.NewRouter(), P31Deps{DB: db, Driver: "postgres"})
	if h.SeenAddrs == nil {
		t.Fatal("postgres: SeenAddrs not wired")
	}
	if _, err := h.SeenAddrs(context.Background()); err == nil {
		t.Fatal("postgres: SeenAddrs answered without asking the (unreachable) database")
	}
}
