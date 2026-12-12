package logger

import (
	"errors"
	"os"
	"path/filepath"
)

func openLog(path string) (*os.File, error) {
	dir, name := filepath.Split(path)
	dir = filepath.Clean(dir) // A trailing separator would dereference a directory link.
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	before, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() || !safeMetadata(before) {
		return nil, errors.New("unsafe log directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil {
		return nil, err
	}
	if !os.SameFile(before, opened) || !safeMetadata(opened) {
		return nil, errors.New("unsafe opened log directory")
	}

	flags := os.O_WRONLY | os.O_APPEND | logOpenFlags
	var prior os.FileInfo
	file, err := root.OpenFile(name, flags|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		prior, err = root.Lstat(name)
		if err != nil {
			return nil, err
		}
		if !prior.Mode().IsRegular() || !safeMetadata(prior) {
			return nil, errors.New("unsafe existing log file")
		}
		file, err = root.OpenFile(name, flags, 0)
	}
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil && (!info.Mode().IsRegular() || !safeMetadata(info) || (prior != nil && !os.SameFile(prior, info))) {
		err = errors.New("unsafe opened log file")
	}
	if err == nil {
		err = secureLog(file)
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}
