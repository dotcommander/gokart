package testutil_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/example/demo/internal/app"
	"github.com/example/demo/internal/testutil"
)

func TestSQLiteLiteralFilename(t *testing.T) {
	name := "data # percent%.db"
	if runtime.GOOS != "windows" {
		name = "data ?# percent%.db"
	}
	path := filepath.Join(t.TempDir(), name)
	db, err := app.OpenSQLite(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), "CREATE TABLE items (id INTEGER PRIMARY KEY)"); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database missing at literal path %q: %v", path, err)
	}
}

func TestSQLiteIsolation(t *testing.T) {
	for _, value := range []string{"first", "second"} {
		t.Run(value, func(t *testing.T) {
			t.Parallel()
			db := testutil.SQLite(t)
			ctx := t.Context()
			if _, err := db.ExecContext(ctx, "CREATE TABLE items (id INTEGER PRIMARY KEY, value TEXT)"); err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, "INSERT INTO items (id, value) VALUES (1, ?)", value); err != nil {
				t.Fatal(err)
			}
			var got string
			if err := db.QueryRowContext(ctx, "SELECT value FROM items WHERE id = 1").Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != value {
				t.Fatalf("got %q, want %q", got, value)
			}
		})
	}
}
