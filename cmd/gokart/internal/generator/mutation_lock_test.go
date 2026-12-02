package generator

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTargetMutationLockRecoversPendingJournalBeforeMutation(t *testing.T) {
	t.Parallel()
	targetDir := t.TempDir()
	createdPath := filepath.Join(targetDir, "created.txt")
	if err := os.WriteFile(createdPath, []byte("unfinished"), 0644); err != nil {
		t.Fatalf("seed unfinished write: %v", err)
	}

	journal, err := beginApplyJournal(targetDir)
	if err != nil {
		t.Fatalf("begin journal: %v", err)
	}
	index, err := journal.appendAction(rollbackAction{
		Kind:           rollbackRemove,
		Root:           targetDir,
		Path:           createdPath,
		ExpectedExists: true,
		ExpectedHash:   sha256Hex([]byte("unfinished")),
		ExpectedSize:   int64(len("unfinished")),
		ExpectedMode:   0644,
	})
	if err != nil {
		t.Fatalf("append journal action: %v", err)
	}
	if err := journal.markActionApplied(index); err != nil {
		t.Fatalf("mark journal action applied: %v", err)
	}

	err = withTargetMutationLock(targetDir, func() error {
		if _, statErr := os.Stat(createdPath); !os.IsNotExist(statErr) {
			t.Fatalf("pending journal was not recovered before mutation: %v", statErr)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("withTargetMutationLock: %v", err)
	}
}

func TestConcurrentTargetMutationsCannotEnterTogether(t *testing.T) {
	t.Parallel()
	targetDir := t.TempDir()
	entered := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan error, 1)

	go func() {
		firstDone <- withTargetMutationLock(targetDir, func() error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered

	secondEntered := false
	err := withTargetMutationLock(targetDir, func() error {
		secondEntered = true
		return nil
	})
	var lockErr *ApplyLockError
	if !errors.As(err, &lockErr) {
		t.Fatalf("second mutation error = %v, want ApplyLockError", err)
	}
	if secondEntered {
		t.Fatal("second mutation entered while the first held the target lock")
	}

	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first mutation: %v", err)
	}
}

func TestApplyGuardRetainsOwnershipAfterLegacyMetadataRemoval(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	metadataPath := filepath.Join(dir, ".gokart.lock")
	if err := os.WriteFile(metadataPath, []byte("pid=999999\n"), 0600); err != nil {
		t.Fatal(err)
	}
	release, err := acquireApplyLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = release() })
	// Even a contender that observed the old metadata before its replacement
	// cannot enter after that pathname is removed.
	if err := os.Remove(metadataPath); err != nil {
		t.Fatal(err)
	}
	secondRelease, err := acquireApplyLock(dir)
	if secondRelease != nil {
		_ = secondRelease()
	}
	var lockErr *ApplyLockError
	if !errors.As(err, &lockErr) {
		t.Fatalf("second acquire = %v, want ApplyLockError", err)
	}
}

func TestApplyGuardPersistsAcrossOwners(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	release, err := acquireApplyLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	guardPath := filepath.Join(dir, applyLockGuardName)
	before, err := os.Stat(guardPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	release, err = acquireApplyLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = release() }()
	after, err := os.Stat(guardPath)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("guard inode changed between owners")
	}
}

func TestValidateTargetDirAllowsOnlyPersistentGuard(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, applyLockGuardName), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateTargetDir(dir, ExistingFilePolicyFail); err != nil {
		t.Fatalf("target containing only guard: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "user.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateTargetDir(dir, ExistingFilePolicyFail); err == nil {
		t.Fatal("target with user file accepted as empty")
	}
}

func TestApplyGuardAcrossProcesses(t *testing.T) {
	const envKey = "GOKART_TEST_GUARD_HELPER_DIR"
	if dir := os.Getenv(envKey); dir != "" {
		_, err := acquireApplyLock(dir)
		var locked *ApplyLockError
		if errors.As(err, &locked) {
			os.Exit(42)
		}
		if err != nil {
			t.Fatal(err)
		}
		// Exit without releasing the guard or deleting the PID record.
		os.Exit(0)
	}
	t.Parallel()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runChild := func(dir string, want int) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), executable, "-test.run=^TestApplyGuardAcrossProcesses$")
		cmd.Env = append(os.Environ(), envKey+"="+dir)
		out, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
			t.Fatalf("guard helper: %v, want exit %d: %s", err, want, out)
		}
	}
	dir := t.TempDir()
	release, err := acquireApplyLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, ".gokart.lock")); err != nil {
		t.Fatal(err)
	}
	runChild(dir, 42)
	if err := release(); err != nil {
		t.Fatal(err)
	}
	runChild(dir, 0)
	release, err = acquireApplyLock(dir)
	if err != nil {
		t.Fatalf("acquire after holder exited: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}
