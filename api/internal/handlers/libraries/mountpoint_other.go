//go:build !unix

package libraries

import "os"

// isMountPoint: a Windows share is a drive or a \\server path, there or not.
func isMountPoint(string, os.FileInfo) bool { return false }
