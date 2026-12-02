//go:build !aix

package generator

import (
	"errors"
	"os"
)

func acquireApplyGuard(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockApplyGuard(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func releaseApplyGuard(file *os.File) error {
	return errors.Join(unlockApplyGuard(file), file.Close())
}
