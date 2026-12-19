//go:build unix

package torrentqueue

// allocatedBlocks reports the disk blocks a file occupies, in 512-byte units,
// the way st_blocks counts them on unix. The limit tests measure data actually
// landing on disk this way; file length is useless because the library
// allocates each file at its full size up front.
//
// ok is false when the platform's FileInfo does not carry a Stat_t, which the
// caller turns into a skip rather than a wrong measurement.

import (
	"os"
	"syscall"
)

func allocatedBlocks(info os.FileInfo) (blocks int64, ok bool) {
	st, isStat := info.Sys().(*syscall.Stat_t)
	if !isStat {
		return 0, false
	}
	return st.Blocks * 512, true
}
