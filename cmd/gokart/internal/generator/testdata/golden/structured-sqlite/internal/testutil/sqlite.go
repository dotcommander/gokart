// Package testutil provides fixtures for application tests.
package testutil

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/example/demo/internal/app"
)

// SQLite opens a fresh database for this test and closes it before its directory is removed.
func SQLite(t testing.TB) *sql.DB {
	t.Helper()
	db, err := app.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	return db
}
