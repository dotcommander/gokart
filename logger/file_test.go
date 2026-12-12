package logger

import (
	"os"
	"path/filepath"
	"testing"
)

// Serial: isolateLogs changes process-wide directory settings.
func TestNewFileRejectsLinks(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "directory symlink"} {
		t.Run(kind, func(t *testing.T) {
			base := isolateLogs(t)
			path := Path("linked")
			target := filepath.Join(base, filepath.Base(path))
			if err := os.WriteFile(target, []byte("untouched"), 0644); err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "directory symlink" {
				err = os.Symlink(base, filepath.Dir(path))
			} else {
				if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if kind == "hardlink" {
					err = os.Link(target, path)
				} else {
					err = os.Symlink(target, path)
				}
			}
			if err != nil {
				t.Skipf("cannot create %s: %v", kind, err)
			}
			log, cleanup, err := NewFile("linked")
			t.Cleanup(cleanup)
			if err == nil || log != nil {
				t.Error("accepted linked log")
			}
			after, err := os.Stat(target)
			if err != nil || after.Mode() != before.Mode() {
				t.Fatalf("target permissions changed or unavailable: %v", err)
			}
			if data, err := os.ReadFile(target); err != nil || string(data) != "untouched" {
				t.Fatalf("target contents = %q, err = %v", data, err)
			}
		})
	}
}

func TestOpenLogRejectsDirectoryAsFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "logs", "app.log")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if f, err := openLog(path); err == nil {
		_ = f.Close()
		t.Fatal("accepted directory as a log file")
	}
}
