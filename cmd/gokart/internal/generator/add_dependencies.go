package generator

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const goModName = "go.mod"

// Dependency commands choose their own output. Record originals before
// starting and fingerprint their resulting files before any rollback.
func (journal *applyJournal) withDependencyFiles(run func() error) error {
	start := len(journal.State.Actions)
	for _, name := range []string{goModName, "go.sum"} {
		path := filepath.Join(journal.State.TargetRoot, name)
		action, err := rollbackActionForPath(journal.State.TargetRoot, path)
		if err != nil {
			return err
		}
		if _, err := journal.appendAction(action); err != nil {
			return err
		}
	}
	commandErr := run()
	for index := start; index < len(journal.State.Actions); index++ {
		if err := updateJournalExpectedState(journal, index); err != nil {
			return errors.Join(commandErr, err)
		}
	}
	return commandErr
}

func updateJournalExpectedState(journal *applyJournal, index int) error {
	if journal == nil {
		return nil
	}
	if index < 0 || index >= len(journal.State.Actions) {
		return fmt.Errorf("journal action index %d out of range", index)
	}
	entry := &journal.State.Actions[index]
	path := filepath.Join(journal.State.TargetRoot, filepath.FromSlash(entry.RelPath))
	info, err := assertRegularFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			entry.ExpectedAbsent = true
			entry.ExpectedExists = false
			entry.ExpectedSHA256 = ""
			entry.ExpectedSize = 0
			entry.ExpectedMode = 0
			return journal.save()
		}
		return fmt.Errorf("inspect dependency file %s: %w", entry.RelPath, err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read dependency file %s: %w", entry.RelPath, err)
	}
	entry.ExpectedExists = true
	entry.ExpectedSHA256 = sha256Hex(content)
	entry.ExpectedSize = int64(len(content))
	entry.ExpectedMode = uint32(info.Mode().Perm())
	return journal.save()
}
