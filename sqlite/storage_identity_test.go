package sqlite

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBackupProtectsLiveFiles(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	main := filepath.Join(dir, "main.db")
	attached := filepath.Join(dir, "attached.db")
	db, err := OpenContext(ctx, main)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.ExecContext(ctx, "ATTACH DATABASE ? AS other", attached); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"main", "attached", "hardlink", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			// The single-connection pool serializes use of the attachment.
			dest := filepath.Join(dir, kind+".db")
			switch kind {
			case "hardlink":
				if err := os.Link(main, dest); err != nil {
					t.Skipf("hard links unavailable: %v", err)
				}
			case "symlink":
				if err := os.Symlink(main, dest); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			}
			before, err := os.Lstat(dest)
			if err != nil {
				t.Fatal(err)
			}
			if err := Backup(ctx, db, dest, BackupOptions{Overwrite: true}); err == nil {
				t.Fatal("accepted live backup destination")
			}
			after, err := os.Lstat(dest)
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("destination replaced or missing: %v", err)
			}
		})
	}
	copyPath := filepath.Join(dir, "copy.db")
	if err := Backup(ctx, db, copyPath, BackupOptions{Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(copyPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatalf("backup permissions: %v", info.Mode())
	}
}

func TestSharedMemoryAcrossConnections(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := OpenWithConfig(ctx, ReadHeavyConfig("file:gokart-pool-test?mode=memory&cache=shared"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	first, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	if _, err := first.ExecContext(ctx, "CREATE TABLE shared_test(value INTEGER)"); err != nil {
		t.Fatal(err)
	}
	// Holding first forces the pool to use a different connection.
	if _, err := db.ExecContext(ctx, "INSERT INTO shared_test VALUES (1)"); err != nil {
		t.Fatal(err)
	}
}

func TestResolveStorageIdentity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		path    string
		mode    Mode
		private bool
	}{
		{":memory:", ModeMemory, true},
		{"file::memory:", ModeMemory, true},
		{"file:private?mode=memory", ModeMemory, true},
		{"file:private?cache=private&mode=memory", ModeMemory, true},
		{"file:private?mode=memory&notcache=shared", ModeMemory, true},
		{"file:private?mode=memory#&cache=shared", ModeMemory, true},
		{"file:shared?cache=shared&mode=mem%6fry", ModeMemory, false},
		{"file::memory:?cache=shared", ModeMemory, false},
		{"file:mode=memory?xmode=memory", ModeReadWrite, false},
		{"file:disk?mode=memory2", ModeReadWrite, false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			cfg := DefaultConfig(tc.path)
			effective, err := ResolveConfig(cfg)
			if err != nil || effective.Mode != tc.mode {
				t.Fatalf("mode = %q, want %q; error: %v", effective.Mode, tc.mode, err)
			}
			cfg.MaxOpenConns = 2
			if _, err := ResolveConfig(cfg); (err != nil) != tc.private {
				t.Fatalf("private = %t, two-connection error: %v", tc.private, err)
			}
		})
	}
}
