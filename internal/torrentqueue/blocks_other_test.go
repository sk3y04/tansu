//go:build !unix

package torrentqueue

// allocatedBlocks is unavailable without st_blocks: the payload measurement
// reports unsupported and the callers skip, which is the same verdict the unix
// implementation reaches when FileInfo.Sys() is not a *syscall.Stat_t.

import (
	"os"
)

func allocatedBlocks(info os.FileInfo) (blocks int64, ok bool) {
	return 0, false
}
