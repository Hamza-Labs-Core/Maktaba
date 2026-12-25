package systemstatus

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/cluster"
	"github.com/Hamza-Labs-Core/Maktaba/api/internal/handlers/queues/queuestest"
)

func storageJSON(t *testing.T, v map[string]any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The live home's NFS mount dropped and left an empty mount point: every job that
// opened a file failed for weeks while the pipeline logged it every 5 minutes. The
// check now puts it on System health, naming the machine, the path map and the cause,
// with the mount it can remount.
func TestStorageCheckNamesTheDroppedMount(t *testing.T) {
	home := storageJSON(t, map[string]any{
		"read": "error", "write": "ok", "checked_at": t0.Add(-2 * time.Minute).Format(time.RFC3339Nano),
		"detail":   "no sample of library L is readable here",
		"path_map": map[string]string{"/Volumes/Originals/": "/Users/x/nas-nfs/"},
		"diagnosis": []map[string]any{{
			"prefix": "/Volumes/Originals/", "local": "/Users/x/nas-nfs/", "cause": "empty_mount_point",
			"libraries": []string{"L"},
			"mount": map[string]any{"local": "/Users/x/nas-nfs/", "protocol": "nfs", "host": "192.168.50.94",
				"export": "/volume1/Originals", "options": "rw,nolocks", "origin": "learned"},
			"remount": map[string]any{"supported": true, "code": "ok"},
		}},
	})
	node := storageJSON(t, map[string]any{
		"read": "error", "checked_at": t0.Add(-time.Minute).Format(time.RFC3339Nano),
		"diagnosis": []map[string]any{{
			"prefix": "/Volumes/Originals/", "local": "/mnt/nas/", "cause": "mount_missing",
			"mount": map[string]any{"local": "/mnt/nas/", "protocol": "nfs", "host": "nas",
				"export": "/volume1/Originals", "options": "rw"},
			"remount": map[string]any{"supported": false, "code": "needs_root"},
		}},
	})
	old := storageJSON(t, map[string]any{"read": "error", "checked_at": t0.Add(-3 * time.Hour).Format(time.RFC3339Nano)})
	fine := storageJSON(t, map[string]any{"read": "ok", "checked_at": t0.Add(-time.Minute).Format(time.RFC3339Nano)})
	db := queuestest.New(
		&queuestest.Rule{Match: "from instance_identity", Cols: []string{"name", "storage"},
			Rows: [][]driver.Value{{"Home Mac", home}}},
		&queuestest.Rule{Match: "from cluster_nodes", Cols: []string{"id", "name", "storage"},
			Rows: [][]driver.Value{
				{"n1", "Linux box", node},
				{"n2", "Switched off", old},
				{"n3", "Fine", fine},
			}},
		&queuestest.Rule{Match: "from app_settings", Cols: []string{"key", "value"},
			Rows: [][]driver.Value{{"storage.remount.home",
				`{"id":"r1","local":"/Users/x/nas-nfs/","state":"failed","code":"mount_failed","message":"mount_nfs: can't mount","requested_by":"user:a1","requested_at":"2026-10-22T11:50:00Z"}`}}},
	)
	got := byID(checkStorage(context.Background(), newEnv(&Handler{DB: db.DB})))
	if len(got) != 2 {
		t.Fatalf("one item per machine that cannot read (an old report and a fine one say nothing): %v", got)
	}
	h := got["storage_check:home"]
	want(t, h, StatusDown, "storage_empty_mount_point")
	if h.Critical || h.Params["machine"] != "Home Mac" || h.Params["local"] != "/Users/x/nas-nfs" ||
		h.Params["prefix"] != "/Volumes/Originals/" || h.Params["home"] != true {
		t.Fatalf("home item %+v", h)
	}
	if h.Details["command"] != "mount -t nfs -o rw,nolocks,nosuid,nodev 192.168.50.94:/volume1/Originals /Users/x/nas-nfs" ||
		h.Details["remount_supported"] != true || h.Details["machine_id"] != "home" {
		t.Fatalf("home details %+v", h.Details)
	}
	if pm, _ := h.Details["path_map"].(map[string]string); pm["/Volumes/Originals/"] != "/Users/x/nas-nfs/" {
		t.Fatalf("path map %+v", h.Details["path_map"])
	}
	if h.Details["remount_request"] == nil {
		t.Fatal("the last remount's outcome is shown")
	}
	n := got["storage_check:n1"]
	want(t, n, StatusDown, "storage_mount_missing")
	// a Linux node cannot mount as its user: the page says what to run, as root
	if n.Details["remount_supported"] != false || n.Details["remount_code"] != "needs_root" ||
		n.Details["command"] != "sudo mount -t nfs -o rw,nosuid,nodev nas:/volume1/Originals /mnt/nas" {
		t.Fatalf("node details %+v", n.Details)
	}
}

func TestStorageCheckOKAndUnreadable(t *testing.T) {
	fine := storageJSON(t, map[string]any{"read": "ok", "checked_at": t0.Add(-time.Minute).Format(time.RFC3339Nano)})
	db := queuestest.New(&queuestest.Rule{Match: "from instance_identity", Cols: []string{"name", "storage"},
		Rows: [][]driver.Value{{"Home", fine}}})
	want(t, only(t, checkStorage(context.Background(), newEnv(&Handler{DB: db.DB}))), StatusOK, "storage_check_ok")

	// a report without a diagnosis (an older pipeline) still says the machine cannot read
	bare := storageJSON(t, map[string]any{"read": "error", "detail": "no sample of library L is readable here",
		"checked_at": t0.Add(-time.Minute).Format(time.RFC3339Nano)})
	db = queuestest.New(&queuestest.Rule{Match: "from instance_identity", Cols: []string{"name", "storage"},
		Rows: [][]driver.Value{{"Home", bare}}})
	want(t, only(t, checkStorage(context.Background(), newEnv(&Handler{DB: db.DB}))), StatusDown, "storage_unreadable")

	db = queuestest.New(&queuestest.Rule{Match: "from instance_identity", Err: errors.New("boom")})
	want(t, only(t, checkStorage(context.Background(), newEnv(&Handler{DB: db.DB}))), StatusDegraded,
		"storage_check_unreadable")

	if items := checkStorage(context.Background(), newEnv(&Handler{DB: queuestest.New().DB})); len(items) != 0 {
		t.Fatalf("no machine has checked yet: %v", items)
	}
}

// A machine's storage dependency row (the parked jobs' release) is not a second tile.
func TestDependenciesLeaveStorageToItsTile(t *testing.T) {
	db := queuestest.New(&queuestest.Rule{Match: "from dependency_health",
		Cols: []string{"name", "healthy", "message", "checked_at", "since"},
		Rows: [][]driver.Value{
			{"dependency:storage:home", false, "no sample", t0, t0},
			{"resource:disk", true, "enough free space", t0, t0},
		}})
	got := byID(checkDependencies(context.Background(), newEnv(&Handler{DB: db.DB})))
	if _, ok := got["dependency:dependency:storage:home"]; ok || len(got) != 1 {
		t.Fatalf("items %v", got)
	}
}

// The command is shown for copying into a shell: every argument is quoted, and a stored
// definition the API would refuse gives no command at all.
func TestMountCommandIsSafeToPaste(t *testing.T) {
	d := &cluster.MountDef{Local: "/Users/x/nas nfs/", Protocol: "nfs", Host: "nas", Export: "/v", Options: "rw"}
	if got := cluster.MountCommand(d, false); got != "mount -t nfs -o rw,nosuid,nodev nas:/v '/Users/x/nas nfs'" {
		t.Fatalf("command %q", got)
	}
	for _, bad := range []cluster.MountDef{
		{Local: "/a/", Protocol: "nfs", Host: "nas", Export: "/v$(reboot)"},
		{Local: "/a/", Protocol: "nfs", Host: "nas;reboot", Export: "/v"},
		{Local: "/a/", Protocol: "nfs", Host: "nas", Export: "/v", Options: "rw,suid"},
	} {
		if got := cluster.MountCommand(&bad, true); got != "" {
			t.Errorf("%+v gave %q", bad, got)
		}
	}
}
