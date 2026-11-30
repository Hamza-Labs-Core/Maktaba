package systemstatus

// This machine's disks: the disk with Maktaba's data and the disk the operating system
// keeps its swap on, each low or full. A full data disk stops the database's writes; a full
// startup disk leaves macOS no room for swap, so the Mac runs out of memory and the
// database can crash (the live home, 2026-11-30: its startup disk was full, swap could not
// grow, and the bundled Postgres PANICked twice). Each item says what to clear.

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/system"
)

// Which disk an item is.
const (
	DiskData     = "data"      // Maktaba's data folder (the database, backups, models, caches)
	DiskBoot     = "boot"      // the startup disk: the operating system and its swap
	DiskDataBoot = "data_boot" // both on one disk
)

// Disk is one disk to check: which it is and its space.
type Disk struct {
	Which string
	system.DiskUsage
}

const gib = 1 << 30

// diskLow and diskFull: below these a disk is degraded (low) or down (full). A tenth of the
// disk, but never more than 50 GB nor less than 10 GB, for low; 3%, between 3 and 15 GB, for
// full. The floors are what swap and the database's write-ahead log need to keep going on a
// small disk; the caps keep a large disk from warning with hundreds of GB free.
func diskLow(total uint64) uint64  { return clampU(total/10, 10*gib, 50*gib) }
func diskFull(total uint64) uint64 { return clampU(total*3/100, 3*gib, 15*gib) }

func clampU(v, lo, hi uint64) uint64 { return max(lo, min(v, hi)) }

func gb(b uint64) float64 { return math.Round(float64(b)/gib*10) / 10 }

// Disks lists the data disk and the startup disk, one entry when they are the same disk
// (dataDir "": the startup disk alone). A disk that cannot be read is left out.
func Disks(dataDir string) []Disk {
	var out []Disk
	var data *system.DiskUsage
	if dataDir != "" {
		if u, err := system.DiskUsageOf(dataDir); err == nil {
			data = &u
		}
	}
	boot, bootErr := system.DiskUsageOf(system.BootDiskPath())
	switch {
	case data != nil && bootErr == nil && data.Key != "" && data.Key == boot.Key:
		out = append(out, Disk{Which: DiskDataBoot, DiskUsage: *data})
	default:
		if data != nil {
			out = append(out, Disk{Which: DiskData, DiskUsage: *data})
		}
		if bootErr == nil {
			out = append(out, Disk{Which: DiskBoot, DiskUsage: boot})
		}
	}
	return out
}

// diskNames are the items' English names (the web catalog has health.item.disk_space_<which>).
var diskNames = map[string]string{
	DiskData:     "Data disk",
	DiskBoot:     "Startup disk",
	DiskDataBoot: "Data and startup disk",
}

// What to clear, in English (the web catalog words the same per code).
const (
	clearData = "Free space: keep fewer backups, clear Maktaba's caches, or move Maktaba's data to a larger disk (Settings → Storage & discovery)."
	clearBoot = "Free space: empty the Trash, clear Downloads and other apps' caches (on a Mac also old iOS simulators, Xcode's DerivedData and Time Machine's local snapshots)."
)

// checkDiskSpace is one item per disk: ok with its free space, degraded when low, down when
// full, each with what to clear. No item where no disk can be read.
func checkDiskSpace(_ context.Context, e *env) []Item {
	if e.h.Disks == nil {
		return nil
	}
	var out []Item
	for _, d := range e.h.Disks() {
		if d.Total == 0 {
			continue
		}
		it := base("disk_space:"+d.Which, GroupServices, KindDiskSpace, diskNames[d.Which])
		it.Link = "/settings/storage"
		p := map[string]any{"free_gb": gb(d.Free), "total_gb": gb(d.Total)}
		it.Details = map[string]any{"disk": d.Which, "path": d.Path, "free_bytes": d.Free, "total_bytes": d.Total,
			"low_bytes": diskLow(d.Total), "full_bytes": diskFull(d.Total)}
		state, status := "", StatusOK
		switch {
		case d.Free < diskFull(d.Total):
			state, status = "full", StatusDown
		case d.Free < diskLow(d.Total):
			state, status = "low", StatusDegraded
		}
		if state == "" {
			it.set(StatusOK, "disk_space_ok", p, fmt.Sprintf("%.1f GB free of %.1f GB.", p["free_gb"], p["total_gb"]))
			out = append(out, it)
			continue
		}
		var why, clear string
		switch d.Which {
		case DiskData:
			why, clear = "The database stops writing when this disk fills.", clearData
		case DiskBoot:
			why, clear = "The operating system keeps its swap here: when it fills, the machine runs out of memory and the database can crash.", clearBoot
		default:
			why, clear = "The database stops writing when this disk fills, and the operating system keeps its swap here: the machine runs out of memory and the database can crash.",
				strings.TrimSuffix(clearData, ".")+"; empty the Trash and clear Downloads and other apps' caches."
		}
		it.set(status, "disk_"+d.Which+"_"+state, p,
			fmt.Sprintf("Only %.1f GB free of %.1f GB. %s %s", p["free_gb"], p["total_gb"], why, clear))
		out = append(out, it)
	}
	return out
}
