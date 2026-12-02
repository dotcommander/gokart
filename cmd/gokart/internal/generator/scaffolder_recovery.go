package generator

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	entries, err := os.ReadDir(txDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("list scaffold journals in %s: %w", filepath.ToSlash(txDir), err)
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		if err := recoverSingleJournal(txDir, targetRoot, entry); err != nil {
			return err
		}
	}
	return nil
}

func recoverSingleJournal(journalDir, targetRoot string, entry os.DirEntry) error {
	journalPath := filepath.Join(journalDir, entry.Name())
	journal, err := loadApplyJournal(journalPath)
	if err != nil {
		return fmt.Errorf("load scaffold journal %s: %w", entry.Name(), err)
	}
	journal.State.TargetRoot = targetRoot
	if journal.State.Completed {
		if err := journal.cleanup(); err != nil {
			return fmt.Errorf("cleanup completed scaffold journal %s: %w", entry.Name(), err)
		}
		return nil
	}

	if err := journal.rollback(); err != nil {
		var mismatch *journalRecoveryMismatchError
		if errors.As(err, &mismatch) {
			return fmt.Errorf("recovery blocked for unfinished scaffold journal %s: %w (reconcile changed files before retrying)", entry.Name(), err)
		}
		return fmt.Errorf("recover unfinished scaffold journal %s: %w", entry.Name(), err)
	}
	return nil
}

func loadApplyJournal(path string) (*applyJournal, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read journal file: %w", err)
	}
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
	if strings.TrimSpace(state.TargetRoot) == "" {
		txDir := filepath.Dir(path)
		gokartDir := filepath.Dir(txDir)
		state.TargetRoot = filepath.Dir(gokartDir)
	}
	return &applyJournal{Path: path, State: state}, nil
}
