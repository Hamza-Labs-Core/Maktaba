package systemstatus

import (
	"context"
	"strings"
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/system"
)

func disks(ds ...Disk) func() []Disk { return func() []Disk { return ds } }

func disk(which string, freeGB, totalGB float64) Disk {
	return Disk{Which: which, DiskUsage: system.DiskUsage{Path: "/x", Free: uint64(freeGB * gib), Total: uint64(totalGB * gib)}}
}

// The data disk and the startup disk: ok with their free space, degraded when low, down when
// full, each saying why it matters and what to clear, linked to Manage → Storage.
func TestDiskSpace(t *testing.T) {
	ctx := context.Background()
	run := func(ds ...Disk) []Item { return checkDiskSpace(ctx, newEnv(&Handler{Disks: disks(ds...)})) }

	// the live home on 2026-11-30: a 1.8 TB data disk with 426 GB free, a 926 GB startup
	// disk that had filled (swap could not grow)
	items := run(disk(DiskData, 426, 1843), disk(DiskBoot, 1.2, 926))
	if len(items) != 2 {
		t.Fatalf("%+v", items)
	}
	data, boot := items[0], items[1]
	want(t, data, StatusOK, "disk_space_ok")
	if data.ID != "disk_space:data" || data.Kind != KindDiskSpace || data.Group != GroupServices ||
		data.Params["free_gb"] != 426.0 || data.Link != "/settings/storage" || data.Details["disk"] != DiskData {
		t.Fatalf("data: %+v", data)
	}
	want(t, boot, StatusDown, "disk_boot_full")
	if boot.ID != "disk_space:boot" || boot.Critical || !strings.Contains(boot.Reason, "swap") ||
		!strings.Contains(boot.Reason, "Trash") || !strings.Contains(boot.Reason, "1.2 GB free of 926.0 GB") {
		t.Fatalf("boot: %+v", boot)
	}

	// low: under a tenth, capped at 50 GB, at least 10 GB
	want(t, only(t, run(disk(DiskData, 40, 1843))), StatusDegraded, "disk_data_low")
	want(t, only(t, run(disk(DiskData, 60, 1843))), StatusOK, "disk_space_ok")
	want(t, only(t, run(disk(DiskBoot, 20, 250))), StatusDegraded, "disk_boot_low")
	want(t, only(t, run(disk(DiskBoot, 30, 250))), StatusOK, "disk_space_ok")
	want(t, only(t, run(disk(DiskBoot, 9, 64))), StatusDegraded, "disk_boot_low") // the 10 GB floor
	// full: under 3%, between 3 and 15 GB
	want(t, only(t, run(disk(DiskData, 14, 1843))), StatusDown, "disk_data_full")
	want(t, only(t, run(disk(DiskData, 2.5, 64))), StatusDown, "disk_data_full")
	low := only(t, run(disk(DiskData, 20, 1843)))
	want(t, low, StatusDegraded, "disk_data_low")
	if !strings.Contains(low.Reason, "backups") || strings.Contains(low.Reason, "swap") {
		t.Fatalf("data low: %s", low.Reason)
	}
	// one disk for both: both reasons, both lists of what to clear
	both := only(t, run(disk(DiskDataBoot, 30, 500)))
	want(t, both, StatusDegraded, "disk_data_boot_low")
	if both.ID != "disk_space:data_boot" || !strings.Contains(both.Reason, "swap") || !strings.Contains(both.Reason, "backups") ||
		strings.Count(both.Reason, "Free space") != 1 || !strings.Contains(both.Reason, "Trash") || !strings.Contains(both.Reason, "(Manage → Storage)") {
		t.Fatalf("data and boot: %+v", both)
	}

	// an unread size, or no reader: no item
	if items := run(Disk{Which: DiskData}); len(items) != 0 {
		t.Fatalf("an item with no size: %+v", items)
	}
	if items := checkDiskSpace(ctx, newEnv(&Handler{})); len(items) != 0 {
		t.Fatalf("an item with no reader: %+v", items)
	}
	has := false
	for _, c := range (&Handler{Disks: disks()}).checks() {
		has = has || (c.Name == "disk_space" && c.Fallback.Help == KindDiskSpace)
	}
	if !has {
		t.Fatal("the round has no disk_space check")
	}
}

// Disks reads this machine: the data folder's disk and the startup disk, one entry when
// they are the same disk.
func TestDisksOfThisMachine(t *testing.T) {
	ds := Disks(t.TempDir())
	if len(ds) == 0 || len(ds) > 2 {
		t.Fatalf("%+v", ds)
	}
	for _, d := range ds {
		if d.Total == 0 || d.Free > d.Total || diskNames[d.Which] == "" {
			t.Fatalf("%+v", d)
		}
	}
	if only := Disks(""); len(only) != 1 || only[0].Which != DiskBoot {
		t.Fatalf("no data folder: %+v", only)
	}
}
