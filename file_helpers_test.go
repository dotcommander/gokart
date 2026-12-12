package gokart

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAtomicWriteFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "a", "b", "f.txt")
	if err := AtomicWriteFile(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWriteFile(path, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "two" {
		t.Fatalf("got %q, %v", got, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("perm = %v", info.Mode().Perm())
		}
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("leftover temp files: %v, %v", entries, err)
	}
}

func TestAtomicWriteFileFailedRenameCleansUp(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "occupied")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWriteFile(path, []byte("new"), 0o600); err == nil {
		t.Fatal("expected rename over a directory to fail")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "occupied" || !entries[0].IsDir() {
		t.Fatalf("expected only the original directory, got %v, %v", entries, err)
	}
}

func TestPublishFileConcurrentWinner(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("winner"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Start after the initial absence check, with the winner already in place.
	if err := publishFile(path, []byte("loser"), 0o644, createOnly); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "winner" {
		t.Fatalf("config = %q, %v", got, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("expected only the winning file, got %v, %v", entries, err)
	}
}

func TestEnsureFileRejectsDirectory(t *testing.T) {
	t.Parallel()
	path := t.TempDir()
	if err := ensureFile(path, []byte("default"), 0o644); err == nil {
		t.Fatal("accepted directory as existing config")
	}
	if err := publishFile(path, []byte("default"), 0o644, createOnly); err == nil {
		t.Fatal("accepted directory as concurrent winner")
	}
}
