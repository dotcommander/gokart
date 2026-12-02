//go:build unix && !aix

package generator

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockApplyGuard(file *os.File) error {
	for {
		err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if errors.Is(err, unix.EWOULDBLOCK) {
			return errApplyGuardLocked
		}
		return err
	}
}

func unlockApplyGuard(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_UN)
}
