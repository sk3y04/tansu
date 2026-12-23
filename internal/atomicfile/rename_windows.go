//go:build windows

package atomicfile

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func replaceFile(oldpath, newpath string) error {
	for attempt := 0; ; attempt++ {
		err := os.Rename(oldpath, newpath)
		if err == nil || !transientWindowsReplaceError(err) || attempt >= 250 {
			return err
		}
		time.Sleep(4 * time.Millisecond)
	}
}

func transientWindowsReplaceError(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
