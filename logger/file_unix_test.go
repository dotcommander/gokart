//go:build unix

package logger

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenLogRejectsUnsafeDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "app.log")
	if f, err := openLog(path); err == nil {
		_ = f.Close()
		t.Fatal("accepted public directory")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("expected no log file, got %v", err)
	}
}

func TestOpenLogRejectsForeignOwner(t *testing.T) {
	t.Parallel()
	if os.Geteuid() != 0 {
		t.Skip("changing ownership requires root")
	}
	dir := filepath.Join(t.TempDir(), "logs")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "app.log")
	if err := os.WriteFile(path, nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(path, 1, -1); err != nil {
		t.Skipf("cannot change owner: %v", err)
	}
	if f, err := openLog(path); err == nil {
		_ = f.Close()
		t.Fatal("accepted foreign log file")
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0644 {
		t.Fatalf("foreign file changed or unavailable: %v", err)
	}
}
