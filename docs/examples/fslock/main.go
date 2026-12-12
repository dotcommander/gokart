//go:build ignore

// Run with: go run docs/examples/fslock/main.go
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/dotcommander/gokart/fslock"
)

// scheduled runs job once if this process can acquire the host-local lock.
// Leave the file in place so all invocations continue to lock the same inode.
func scheduled(dir string, job func() error) (skipped bool, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	lock, err := fslock.Acquire(filepath.Join(dir, "scheduled.lock"), true)
	if errors.Is(err, fslock.ErrLocked) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, lock.Unlock()) }()
	return false, job()
}

func run() error {
	dir := os.Getenv("GOKART_JOB_DIR")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(base, "gokart-scheduled-example")
	}
	if !filepath.IsAbs(dir) {
		return errors.New("GOKART_JOB_DIR must be an absolute directory")
	}
	skipped, err := scheduled(dir, func() error {
		_, err := fmt.Println("running scheduled job")
		return err
	})
	if err == nil && skipped {
		_, err = fmt.Println("skipped: job already running")
	}
	return err
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
