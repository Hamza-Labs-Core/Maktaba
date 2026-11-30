package system

import "runtime"

// DiskUsage is the space of the filesystem holding Path: Free is what an unprivileged
// process may still write (Bavail), Total its size, Key names the filesystem (two paths
// with the same Key are on one disk; "" when it cannot be told).
type DiskUsage struct {
	Path  string
	Free  uint64
	Total uint64
	Key   string
}

// DiskUsageOf reads the filesystem holding path.
func DiskUsageOf(path string) (DiskUsage, error) {
	free, total, key, err := diskUsage(path)
	if err != nil {
		return DiskUsage{}, err
	}
	return DiskUsage{Path: path, Free: free, Total: total, Key: key}, nil
}

// BootDiskPath is the path on the disk the operating system runs from and keeps its swap
// on: macOS's swap volume (/System/Volumes/VM, which shares its APFS container's free space
// with the system volume), the root elsewhere on unix, the system drive on Windows.
func BootDiskPath() string { return bootDiskPath(runtime.GOOS) }
