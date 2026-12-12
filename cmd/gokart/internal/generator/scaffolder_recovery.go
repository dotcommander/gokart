package generator

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

func beginApplyJournal(targetRoot string) (*applyJournal, error) {
	journalDir := filepath.Join(targetRoot, ".gokart", "tx")
	if err := ensureNoSymlinkFromRoot(targetRoot, journalDir); err != nil {
		return nil, fmt.Errorf("prepare journal directory: %w", err)
	}
	if err := os.MkdirAll(journalDir, 0755); err != nil {
		return nil, fmt.Errorf("create journal directory %s: %w", filepath.ToSlash(journalDir), err)
	}
	id := fmt.Sprintf("apply-%d-%d", time.Now().UnixNano(), os.Getpid())
	path := filepath.Join(journalDir, id+".json")
	journal := &applyJournal{
		Path: path,
		State: applyJournalState{
			Version: applyJournalVersion, ID: id, TargetRoot: targetRoot,
			CreatedAt: time.Now().UTC(), Completed: false,
		},
	}
	if err := journal.save(); err != nil {
		return nil, fmt.Errorf("initialize scaffold journal: %w", err)
	}
	return journal, nil
}

func recoverPendingJournals(targetRoot string) error {
	txDir := filepath.Join(targetRoot, ".gokart", "tx")
	if err := ensureNoSymlinkFromRoot(targetRoot, txDir); err != nil {
		return fmt.Errorf("unsafe journal directory: %w", err)
	}
	root, err := os.OpenRoot(targetRoot)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	dir, err := root.OpenRoot(filepath.Join(".gokart", "tx"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open journal directory: %w", err)
	}
	defer func() { _ = dir.Close() }()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return fmt.Errorf("list scaffold journals: %w", err)
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		if err := recoverSingleJournal(dir, targetRoot, entry.Name()); err != nil {
			return err
		}
	}
	return nil
}

func recoverSingleJournal(dir *os.Root, targetRoot, name string) error {
	info, err := dir.Lstat(name)
	if err != nil {
		return fmt.Errorf("inspect journal %s: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("journal %s is not a regular file", name)
	}
	data, err := dir.ReadFile(name)
	if err != nil {
		return fmt.Errorf("read journal %s: %w", name, err)
	}
	journal, err := decodeApplyJournal(data, targetRoot)
	if err != nil {
		return fmt.Errorf("load scaffold journal %s: %w", name, err)
	}
	// Restoration is idempotent. A crash before unlink simply rechecks the
	// original state. Never reopen the journal by its unpinned absolute path.
	if !journal.State.Completed {
		if err := journal.restoreOriginals(); err != nil {
			var mismatch *journalRecoveryMismatchError
			if errors.As(err, &mismatch) {
				return fmt.Errorf("recovery blocked for unfinished scaffold journal %s: %w (reconcile changed files before retrying)", name, err)
			}
			return fmt.Errorf("recover unfinished scaffold journal %s: %w", name, err)
		}
	}
	if err := dir.Remove(name); err != nil {
		return fmt.Errorf("remove recovered journal %s: %w", name, err)
	}
	return nil
}

func decodeApplyJournal(data []byte, targetRoot string) (*applyJournal, error) {
	var state applyJournalState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("decode journal file: %w", err)
	}
	if state.Version == 1 {
		for i := range state.Actions {
			state.Actions[i].Applied = true
		}
		state.Version = applyJournalVersion
	}
	if state.Version == 2 {
		// V2 dependency actions marked applied after observing a missing file.
		for i := range state.Actions {
			entry := &state.Actions[i]
			if entry.Applied && !entry.ExpectedExists && (entry.RelPath == "go.sum" || entry.RelPath == goModName) {
				entry.ExpectedAbsent = true
			}
		}
		state.Version = applyJournalVersion
	}
	if state.Version != applyJournalVersion {
		return nil, fmt.Errorf("unsupported journal version %d", state.Version)
	}
	state.TargetRoot = targetRoot
	return &applyJournal{State: state}, nil
}
