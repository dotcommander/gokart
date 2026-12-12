//go:build unix

package logger

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const logOpenFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

func logDirectory() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("gokart-logs-%d", os.Geteuid()))
}

func safeMetadata(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || uint64(stat.Uid) != uint64(os.Geteuid()) {
		return false
	}
	if info.IsDir() {
		return info.Mode().Perm() == 0700
	}
	return stat.Nlink == 1
}

func secureLog(file *os.File) error {
	return file.Chmod(0600)
}
