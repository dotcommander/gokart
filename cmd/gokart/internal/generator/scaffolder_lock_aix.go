package generator

import (
	"errors"
	"os"
	"sync"

	"golang.org/x/sys/unix"
)

type applyGuardIdentity struct {
	device uint64
	inode  uint64
}

// AIX record locks belong to the process. Closing any descriptor for the
// locked inode releases its locks, so reject local contenders before opening.
var applyGuards = struct {
	sync.Mutex
	owners map[applyGuardIdentity]*os.File
}{owners: make(map[applyGuardIdentity]*os.File)}

func acquireApplyGuard(path string) (*os.File, error) {
	applyGuards.Lock()
	defer applyGuards.Unlock()

	var stat unix.Stat_t
	if err := unix.Stat(path, &stat); err == nil {
		identity := applyGuardIdentity{device: uint64(stat.Dev), inode: uint64(stat.Ino)}
		if applyGuards.owners[identity] != nil {
			return nil, errApplyGuardLocked
		}
	} else if !errors.Is(err, unix.ENOENT) {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Fstat(int(file.Fd()), &stat); err != nil {
		_ = file.Close()
		return nil, err
	}
	lock := unix.Flock_t{Type: unix.F_WRLCK, Whence: 0, Start: 0, Len: 0}
	for {
		err = unix.FcntlFlock(file.Fd(), unix.F_SETLK, &lock)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if err != nil {
		_ = file.Close()
		if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EAGAIN) {
			return nil, errApplyGuardLocked
		}
		return nil, err
	}
	identity := applyGuardIdentity{device: uint64(stat.Dev), inode: uint64(stat.Ino)}
	applyGuards.owners[identity] = file
	return file, nil
}

func releaseApplyGuard(file *os.File) error {
	applyGuards.Lock()
	defer applyGuards.Unlock()

	lock := unix.Flock_t{Type: unix.F_UNLCK, Whence: 0, Start: 0, Len: 0}
	err := unix.FcntlFlock(file.Fd(), unix.F_SETLK, &lock)
	closeErr := file.Close()
	for identity, owner := range applyGuards.owners {
		if owner == file {
			delete(applyGuards.owners, identity)
			break
		}
	}
	return errors.Join(err, closeErr)
}
