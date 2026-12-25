package system

import (
	"runtime"
	"testing"
)

// DiskUsageOf reads a real folder's filesystem: its size, what is free of it, and a key two
// folders on one disk share; BootDiskPath is a folder that exists on this machine.
func TestDiskUsageOf(t *testing.T) {
	dir := t.TempDir()
	u, err := DiskUsageOf(dir)
	if err != nil {
		t.Fatal(err)
	}
	if u.Path != dir || u.Total == 0 || u.Free > u.Total || u.Key == "" {
		t.Fatalf("%+v", u)
	}
	same, err := DiskUsageOf(t.TempDir())
	if err != nil || same.Key != u.Key {
		t.Fatalf("two folders of one temp dir on different disks: %+v %+v (%v)", u, same, err)
	}
	if free, err := DiskFreeBytes(dir); err != nil || free == 0 {
		t.Fatalf("DiskFreeBytes: %d, %v", free, err)
	}
	boot, err := DiskUsageOf(BootDiskPath())
	if err != nil || boot.Total == 0 {
		t.Fatalf("the startup disk %s: %+v, %v", BootDiskPath(), boot, err)
	}
	if runtime.GOOS == "darwin" && BootDiskPath() != "/System/Volumes/VM" {
		t.Fatalf("macOS's swap volume: %s", BootDiskPath())
	}
	if _, err := DiskUsageOf(dir + "/missing/x"); err == nil {
		t.Fatal("a missing path read")
	}
}
