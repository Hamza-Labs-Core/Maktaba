//go:build unix

package system

import (
	"os"
	"strconv"
	"syscall"
)

// diskFreeBytes returns the bytes available to an unprivileged process
// on the filesystem holding path. Bavail (not Bfree) is the right field
// — it excludes the root-reserved blocks the operator can't actually
// use. Bsize is the fundamental block size; both casts to uint64 are
// safe across the darwin (uint32 Bsize) and linux (int64 Bsize)
// Statfs_t shapes.
func diskFreeBytes(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// diskUsage is the free and total bytes of the filesystem holding path, and its device
// (os.Stat's st_dev) as the key.
func diskUsage(path string) (free, total uint64, key string, err error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, "", err
	}
	var s syscall.Stat_t
	if err := syscall.Stat(path, &s); err == nil {
		key = strconv.FormatUint(uint64(s.Dev), 10)
	}
	return uint64(st.Bavail) * uint64(st.Bsize), uint64(st.Blocks) * uint64(st.Bsize), key, nil
}

func bootDiskPath(goos string) string {
	if goos == "darwin" {
		if _, err := os.Stat("/System/Volumes/VM"); err == nil {
			return "/System/Volumes/VM"
		}
	}
	return "/"
}
