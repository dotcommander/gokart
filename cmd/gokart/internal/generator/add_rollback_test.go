package generator

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAddRollbackRevertsWritesOnFailure(t *testing.T) {
	t.Parallel()
	dir := setupAddTestProject(t, setupAddTestOpts{Module: "example.com/myapp", ManifestVersion: scaffoldManifestV2, TemplateRoot: "templates/structured", Mode: modeStructured, ExtraFiles: map[string]string{"internal/existing.go": "package existing // ORIGINAL\n"}})
	journal, err := applyAddFileWrites(dir, []plannedFile{
		plannedTestWrite(t, dir, "internal/existing.go", "package existing // OVERWRITTEN\n"),
		plannedTestWrite(t, dir, "internal/new.go", "package generated\n"),
	})
	if err != nil {
		t.Fatalf("applyAddFileWrites: %v", err)
	}
	forced := &OperationError{Kind: ErrorScaffoldFailed, Err: errors.New("deliberate failure")}
	if err := journal.rollbackWithError(forced); err == nil {
		t.Fatal("expected rollback error")
	}
	if _, err := os.Stat(filepath.Join(dir, "internal/new.go")); !os.IsNotExist(err) {
		t.Fatalf("created file remains: %v", err)
	}
	content, err := os.ReadFile(filepath.Join(dir, "internal/existing.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "package existing // ORIGINAL\n" {
		t.Fatalf("file not restored: %q", content)
	}
}

func TestAddRollbackPreservesEditAndResumes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "wiring.go")
	mustWrite(t, path, "original")
	journal, err := applyAddFileWrites(dir, []plannedFile{
		plannedTestWrite(t, dir, "wiring.go", "generated"),
		plannedTestWrite(t, dir, "new.go", "new"),
	})
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, path, "user edit")
	var mismatch *journalRecoveryMismatchError
	if err := journal.rollbackWithError(errors.New("dependency failed")); !errors.As(err, &mismatch) {
		t.Fatalf("expected rollback conflict, got %v", err)
	}
	assertFileText(t, path, "user edit")
	if _, err := os.Stat(journal.Path); err != nil {
		t.Fatalf("conflict journal lost: %v", err)
	}

	// Resolve the conflict to its original state and restart recovery.
	mustWrite(t, path, "original")
	if err := recoverPendingJournals(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.go")); !os.IsNotExist(err) {
		t.Fatalf("second entry was not rolled back: %v", err)
	}
	assertFileText(t, path, "original")
}

func TestRollbackIncludesPublishedPendingIntent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	mustWrite(t, path, "original")
	journal, err := beginApplyJournal(dir)
	if err != nil {
		t.Fatal(err)
	}
	action, err := rollbackActionForPath(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("published")
	action.ExpectedExists, action.ExpectedHash = true, sha256Hex(content)
	action.ExpectedSize, action.ExpectedMode = int64(len(content)), 0644
	if _, err := journal.appendAction(action); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, path, string(content))
	syncErr := errors.New("sync directory failed after rename")
	if err := journal.rollbackWithError(syncErr); err != syncErr {
		t.Fatalf("expected original write failure, got %v", err)
	}
	assertFileText(t, path, "original")
	if _, err := os.Stat(journal.Path); !os.IsNotExist(err) {
		t.Fatalf("rollback journal still present: %v", err)
	}
}

func TestRecoverManifestWithWiring(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"add", "detach", "resume-detach"} {
		t.Run(operation, func(t *testing.T) {
			dir := t.TempDir()
			manifest := filepath.Join(dir, scaffoldManifestPath)
			wiring := filepath.Join(dir, "wiring.go")
			mustWrite(t, manifest, "previous manifest")
			mustWrite(t, wiring, "previous wiring")
			journal, err := beginApplyJournal(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := journal.writePath(wiring, []byte("changed wiring")); err != nil {
				t.Fatal(err)
			}
			if operation == "add" {
				err = journal.writePath(manifest, []byte("changed manifest"))
			} else {
				err = journal.removePath(manifest)
			}
			if err != nil {
				t.Fatal(err)
			}
			// Simulate interruption after rollback restored the manifest but
			// before it restored the wiring or completed the journal.
			if operation == "resume-detach" {
				mustWrite(t, manifest, "previous manifest")
			}
			if err := recoverPendingJournals(dir); err != nil {
				t.Fatal(err)
			}
			assertFileText(t, manifest, "previous manifest")
			assertFileText(t, wiring, "previous wiring")
		})
	}
}

func plannedTestWrite(t *testing.T, dir, path, content string) plannedFile {
	t.Helper()
	file, err := planRewrite(dir, path, []byte(content))
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func assertFileText(t *testing.T, path, want string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil || string(content) != want {
		t.Fatalf("%s = %q, %v; want %q", path, content, err, want)
	}
}
