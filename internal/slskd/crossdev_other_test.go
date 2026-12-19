//go:build !unix

package slskd

// crossDeviceLinkError fabricates the message a unix kernel produces for
// syscall.EXDEV, which this package's syscall-free builds do not define. The
// production isCrossDevice match keys on the rendered text, so the test keeps
// proving the same actionable error on every platform.

import (
	"errors"
	"os"
)

var errCrossDevice = errors.New("invalid cross-device link")

func crossDeviceLinkError(oldname, newname string) error {
	return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: errCrossDevice}
}
