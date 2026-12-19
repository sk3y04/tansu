//go:build unix

package slskd

// crossDeviceLinkError is the error the kernel returns from link(2) when the two
// paths live on different filesystems: syscall.EXDEV, rendered by os.LinkError
// as "invalid cross-device link" — the exact text the production isCrossDevice
// match looks for.

import (
	"os"
	"syscall"
)

func crossDeviceLinkError(oldname, newname string) error {
	return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: syscall.EXDEV}
}
