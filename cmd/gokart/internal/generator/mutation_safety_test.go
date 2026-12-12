package generator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type lockCheckingRunner struct{ t *testing.T }

func (r lockCheckingRunner) Run(_ context.Context, cmd Command) error {
	r.t.Helper()
	release, err := acquireApplyLock(cmd.Dir)
	if err == nil {
		_ = release()
		r.t.Fatalf("target unlocked during %v", cmd.Args)
	}
	var locked *ApplyLockError
	if !errors.As(err, &locked) {
		r.t.Fatalf("unexpected lock error: %v", err)
	}
	return nil
}

func TestModuleWritersHoldTargetLock(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "demo")
	svc := New(Dependencies{Runner: lockCheckingRunner{t}})
	for _, verifyOnly := range []bool{false, true} {
		result, err := svc.Create(t.Context(), CreateRequest{
			Args: []string{dir}, VerifyOnly: verifyOnly, ConfigScope: configScopeAuto,
		}, Runtime{})
		if err != nil || !result.VerifyPassed || len(result.Checks) < 3 {
			t.Fatalf("verifyOnly=%t: %+v, %v", verifyOnly, result, err)
		}
	}
}

func TestRecoverRefusesLinkedJournals(t *testing.T) {
	t.Parallel()
	for _, component := range []string{".gokart", ".gokart/tx", ".gokart/tx/apply.json"} {
		t.Run(component, func(t *testing.T) {
			t.Parallel()
			dir, outside := t.TempDir(), t.TempDir()
			path := ".gokart/tx/apply.json"
			data, err := json.Marshal(applyJournalState{Version: applyJournalVersion, Completed: true})
			if err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, outside, path, string(data))
			link := filepath.Join(dir, component)
			if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(outside, component), link); err != nil {
				t.Skipf("cannot create link: %v", err)
			}
			if err := recoverPendingJournals(dir); err == nil {
				t.Fatal("accepted linked journal")
			}
			assertFileText(t, filepath.Join(outside, path), string(data))
			if _, err := os.Lstat(link); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSkippedWiringIsNotOwned(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const userRoot = "package commands\nimport _ \"github.com/dotcommander/gokart\"\n"
	writeTestFile(t, dir, commandsRootPath, userRoot)
	if _, err := ScaffoldStructured(dir, "demo", "example.com/demo", false, false, false, false, false, false,
		ApplyOptions{ExistingFilePolicy: ExistingFilePolicySkip}); err != nil {
		t.Fatal(err)
	}
	svc := New(Dependencies{Runner: noopRunner{}})
	_, addErr := svc.Add(t.Context(), AddRequest{Dir: dir, Integrations: []string{"sqlite"}}, Runtime{})
	_, detachErr := svc.Detach(t.Context(), DetachRequest{Dir: dir}, Runtime{})
	for _, err := range []error{addErr, detachErr} {
		var op *OperationError
		if !errors.As(err, &op) || op.Kind != ErrorExistingFileConflict {
			t.Fatalf("expected ownership conflict, got %v", err)
		}
	}
	assertFileText(t, filepath.Join(dir, commandsRootPath), userRoot)
}

func TestRewriteRejectsChangesAfterPlanning(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"add", "detach"} {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()
			dir := legacyProject(t)
			var writes []plannedFile
			if operation == "detach" {
				plan, err := planDetach(DetachRequest{Dir: dir}, &DetachResult{})
				if err != nil {
					t.Fatal(err)
				}
				writes = plan.Writes
			} else {
				plan, err := planAddChanges(addRequest{Dir: dir, Integrations: []string{"redis"}, Force: true}, &AddResult{})
				if err != nil {
					t.Fatal(err)
				}
				writes = plan.Writes
			}
			path := filepath.Join(dir, appContextPath)
			mustWrite(t, path, "late edit")
			if _, err := applyAddFileWrites(dir, writes); err == nil || !strings.Contains(err.Error(), "after planning") {
				t.Fatalf("expected planning conflict, got %v", err)
			}
			assertFileText(t, path, "late edit")
		})
	}
}

func TestAddPreservesProjectNameAndFixtures(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"current", "legacy"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if _, err := ScaffoldStructured(dir, "notes", "example.com/company/storage", false, false, false, false, false, false, ApplyOptions{}); err != nil {
				t.Fatal(err)
			}
			m := mustReadManifest(t, dir)
			if m.ProjectName != "notes" {
				t.Fatalf("initial name = %q", m.ProjectName)
			}
			if version == "legacy" {
				m.ProjectName = ""
				data, err := json.Marshal(m)
				if err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, dir, scaffoldManifestPath, string(data))
			}
			const fixture = "internal/testutil/sqlite.go"
			writeTestFile(t, dir, fixture, "package testutil // user-owned")
			svc := New(Dependencies{Runner: noopRunner{}})
			if _, err := svc.Add(t.Context(), AddRequest{Dir: dir, Integrations: []string{"sqlite"}}, Runtime{}); err != nil {
				t.Fatal(err)
			}
			assertFileText(t, filepath.Join(dir, fixture), "package testutil // user-owned")
			root, err := os.ReadFile(filepath.Join(dir, commandsRootPath))
			if err != nil || !bytes.Contains(root, []byte(`kong.Name("notes")`)) || mustReadManifest(t, dir).ProjectName != "notes" {
				t.Fatalf("application identity lost: %v\n%s", err, root)
			}
		})
	}
}
