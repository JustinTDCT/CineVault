package scan

import "io/fs"

// inodeOf: Windows doesn't give one here, so space used counts each path.
func inodeOf(fs.FileInfo) uint64 { return 0 }
