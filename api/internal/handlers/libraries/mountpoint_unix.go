//go:build unix

package libraries

import (
	"os"
	"path/filepath"
	"syscall"
)

// isMountPoint says the folder is on another file system than the one holding it.
func isMountPoint(local string, fi os.FileInfo) bool {
	up, err := os.Stat(filepath.Dir(local))
	if err != nil {
		return false
	}
	a, ok := fi.Sys().(*syscall.Stat_t)
	b, ok2 := up.Sys().(*syscall.Stat_t)
	return ok && ok2 && (a.Dev != b.Dev || a.Ino == b.Ino)
}
