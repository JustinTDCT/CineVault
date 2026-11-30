//go:build !windows

package scan

import (
	"io/fs"
	"syscall"
)

// inodeOf is a file's inode: the same for every path to one file (hard
// links, symlinked or bind-mounted folders, and, with the server's inode
// numbers, the same share mounted twice). 0 when the system doesn't say.
func inodeOf(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Ino)
	}
	return 0
}
