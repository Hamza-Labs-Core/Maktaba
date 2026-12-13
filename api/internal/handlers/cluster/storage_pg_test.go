package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster/clustertest"
)

// TestPGStorageServers runs the story 31.3 store on a real, migrated
// Postgres (MAKTABA_TEST_PG_URL): servers by name, the home's report.
func TestPGStorageServers(t *testing.T) {
	db, _ := clustertest.ScratchDB(t)
	ctx := context.Background()
	st := &cluster.PGStorage{DB: db}
	s, err := st.PutServer(ctx, cluster.StorageServer{Name: "Home-NAS", Addresses: []string{"192.168.50.94"}})
	if err != nil || s.Name != "home-nas" || s.ID == "" {
		t.Fatalf("put: %+v %v", s, err)
	}
	if _, err := st.PutServer(ctx, cluster.StorageServer{Name: "home-nas", Addresses: []string{"192.168.50.10"}, CharMap: "fullwidth"}); err != nil {
		t.Fatal(err)
	}
	list, err := st.Servers(ctx)
	if err != nil || len(list) != 1 || list[0].Addresses[0] != "192.168.50.10" || list[0].CharMap != "fullwidth" || list[0].ID != s.ID {
		t.Fatalf("list %+v %v", list, err)
	}
	h := &Handler{Store: &cluster.PGStore{DB: db}, Roles: &cluster.PGRoles{DB: db}}
	if _, err := h.Bootstrap(ctx, "home-test"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetHomePathMap(ctx, json.RawMessage(`{"smb://home-nas/Originals/": "/Volumes/O/"}`)); err != nil {
		t.Fatal(err)
	}
	_, pm, err := st.HomeStorage(ctx)
	if err != nil || len(pm) == 0 {
		t.Fatalf("home map %s %v", pm, err)
	}
	if err := st.SetHomePathMap(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, pm, _ = st.HomeStorage(ctx); pm != nil {
		t.Fatalf("not cleared: %s", pm)
	}
	if err := st.DeleteServer(ctx, "HOME-NAS"); err != nil {
		t.Fatal(err)
	}
}

// TestPGCanonicalize: the storage_canonicalize row (slot 0131) as the API
// reads it and the admin's request it writes.
func TestPGCanonicalize(t *testing.T) {
	db, _ := clustertest.ScratchDB(t)
	ctx := context.Background()
	st := &cluster.PGStorage{DB: db}
	c, err := st.Canonicalize(ctx)
	if err != nil || c == nil || string(c.State) != "{}" || c.Request != nil {
		t.Fatalf("seeded row: %+v %v", c, err)
	}
	if err := st.RequestCanonicalize(ctx, "bogus", "user:u1"); err != cluster.ErrBadAction {
		t.Fatalf("bad action: %v", err)
	}
	if err := st.RequestCanonicalize(ctx, "run", "user:u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE storage_canonicalize SET state = '{"phase":"done"}'::jsonb`); err != nil {
		t.Fatal(err)
	}
	c, err = st.Canonicalize(ctx)
	if err != nil || *c.Request != "run" || *c.RequestedBy != "user:u1" || c.RequestedAt == nil {
		t.Fatalf("after request: %+v %v", c, err)
	}
	var state map[string]any
	if err := json.Unmarshal(c.State, &state); err != nil || state["phase"] != "done" {
		t.Fatalf("state %s %v", c.State, err)
	}
}

// TestPGMounts: the mount definitions and the Remount request in app_settings, as the
// pipeline reads and writes them (cluster/remount.py).
func TestPGMounts(t *testing.T) {
	db, _ := clustertest.ScratchDB(t)
	ctx := context.Background()
	st := &cluster.PGMounts{DB: db}
	defs, err := st.Mounts(ctx, "home")
	if err != nil || len(defs) != 0 {
		t.Fatalf("none yet: %+v %v", defs, err)
	}
	// the pipeline learnt one while it was mounted
	if _, err := db.ExecContext(ctx, `INSERT INTO app_settings (key, value) VALUES ('storage.mounts.home',
		'{"mounts":[{"local":"/Users/x/nas-nfs/","protocol":"nfs","host":"192.168.50.94","export":"/volume1/Originals","options":"rw,nolocks","origin":"learned"}]}')`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := st.RequestRemount(ctx, "home", "/Volumes/Gone", "user:a", now); !errors.Is(err, cluster.ErrNoMount) {
		t.Fatalf("no definition: %v", err)
	}
	r, err := st.RequestRemount(ctx, "home", "/Users/x/nas-nfs", "user:a", now)
	if err != nil || r.State != "requested" || r.Local != "/Users/x/nas-nfs/" {
		t.Fatalf("request %+v %v", r, err)
	}
	if _, err := st.RequestRemount(ctx, "home", "/Users/x/nas-nfs", "user:a", now); !errors.Is(err, cluster.ErrRemountPending) {
		t.Fatalf("pending: %v", err)
	}
	// the machine took it and finished
	if _, err := db.ExecContext(ctx, `UPDATE app_settings SET value = jsonb_set(jsonb_set(value, '{state}', '"done"'),
		'{finished_at}', to_jsonb('2026-11-29T10:00:00.123456Z'::text)) WHERE key = 'storage.remount.home'`); err != nil {
		t.Fatal(err)
	}
	got, err := st.Remount(ctx, "home")
	if err != nil || got == nil || got.State != "done" || got.ID != r.ID || got.FinishedAt == nil {
		t.Fatalf("read back %+v %v", got, err)
	}
	if _, err := st.RequestRemount(ctx, "home", "/Users/x/nas-nfs", "user:a", now); err != nil {
		t.Fatalf("again once done: %v", err)
	}
	defs, err = st.PutMount(ctx, "home", cluster.MountDef{Local: "/Users/x/nas-nfs", Host: "nas.local",
		Export: "/volume1/Originals", Options: "rw,nolocks,soft"})
	if err != nil || len(defs) != 1 || defs[0].Origin != "admin" || defs[0].Host != "nas.local" {
		t.Fatalf("put %+v %v", defs, err)
	}

	// the picker reads them at once, with the automatic reconnect's switch
	sh, err := cluster.ReadShares(ctx, db, "home")
	if err != nil || len(sh.Mounts) != 1 || sh.Request == nil || !sh.Auto {
		t.Fatalf("shares %+v %v", sh, err)
	}
	if err := st.SetAutoRemount(ctx, false); err != nil {
		t.Fatal(err)
	}
	if sh, err = cluster.ReadShares(ctx, db, "home"); err != nil || sh.Auto {
		t.Fatalf("switched off: %+v %v", sh, err)
	}
	if err := st.DeleteMount(ctx, "home", "/Volumes/Gone"); !errors.Is(err, cluster.ErrNoMount) {
		t.Fatalf("delete an unknown one: %v", err)
	}
	if err := st.DeleteMount(ctx, "home", "/Users/x/nas-nfs"); err != nil {
		t.Fatal(err)
	}
	if defs, err = st.Mounts(ctx, "home"); err != nil || len(defs) != 0 {
		t.Fatalf("after delete %+v %v", defs, err)
	}
}
