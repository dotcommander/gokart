package gokart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// AtomicWriteFile publishes data to path atomically via a synced temporary
// file in the same directory plus rename. It creates parent directories (0755)
// and sets perm on the temporary file (typically 0600). Errors are wrapped.
func AtomicWriteFile(path string, data []byte, perm os.FileMode) error {
	return publishFile(path, data, perm, replaceFile)
}

func ensureFile(path string, defaultContent []byte, perm os.FileMode) error {
	if err := checkReadableFile(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read file: %w", err)
	}
	return publishFile(path, defaultContent, perm, createOnly)
}

// Check readability without loading the config. Reject special files before
// opening (a FIFO may block), then check the actual handle in case of replacement.
func checkReadableFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a regular file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	info, err = file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%q is not a regular file", path)
	}
	return errors.Join(err, file.Close())
}

type publicationMode uint8

const (
	createOnly publicationMode = iota
	replaceFile
)

func publishFile(path string, data []byte, perm os.FileMode, mode publicationMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".gokart-write-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		return closeTemporaryFile(tmp, fmt.Errorf("set temporary file permissions: %w", err))
	}
	if _, err := tmp.Write(data); err != nil {
		return closeTemporaryFile(tmp, fmt.Errorf("write temporary file: %w", err))
	}
	if err := tmp.Sync(); err != nil {
		return closeTemporaryFile(tmp, fmt.Errorf("sync temporary file: %w", err))
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temporary file: %w", err)
	}

	if mode == replaceFile {
		if err := os.Rename(tmpPath, path); err != nil {
			return fmt.Errorf("publish file: %w", err)
		}
		tmpPath = "" // Rename consumed the name. It may now belong to another writer.
	} else if err := os.Link(tmpPath, path); err != nil {
		return resolveLinkError(path, err)
	}
	if err := syncDirectory(dir); err != nil {
		return fmt.Errorf("sync directory: %w", err)
	}
	return nil
}

func resolveLinkError(path string, err error) error {
	if !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("publish file: %w", err)
	}
	if err := checkReadableFile(path); err != nil {
		return fmt.Errorf("read concurrently created file: %w", err)
	}
	return nil
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func closeTemporaryFile(file *os.File, operationErr error) error {
	if err := file.Close(); err != nil {
		return errors.Join(operationErr, fmt.Errorf("close temporary file: %w", err))
	}
	return operationErr
}
