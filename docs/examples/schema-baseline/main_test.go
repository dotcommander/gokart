package main

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dotcommander/gokart/sqlite"
)

func openTest(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestPersistedBaselineAndEmptyHaveEquivalentUpgrade(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "existing.db")
	if err := createExisting(ctx, path); err != nil {
		t.Fatal(err)
	}
	existing := openTest(t, path) // createExisting closed its previous connection.
	empty := openTest(t, filepath.Join(t.TempDir(), "empty.db"))
	var before int
	if err := existing.QueryRow(`SELECT count(*) FROM goose_db_version WHERE version_id = 1 AND is_applied = 1`).Scan(&before); err != nil || before != 1 {
		t.Fatalf("persisted baseline history: count=%d err=%v", before, err)
	}
	for _, db := range []*sql.DB{empty, existing} {
		if err := upgrade(ctx, db); err != nil {
			t.Fatal(err)
		}
		snapshot := dump(t, db)
		if err := upgrade(ctx, db); err != nil {
			t.Fatal(err)
		}
		if got := dump(t, db); got != snapshot {
			t.Fatal("rerun changed schema, rows or history")
		}
	}
	a, err := schemaSnapshot(ctx, existing)
	if err != nil {
		t.Fatal(err)
	}
	b, err := schemaSnapshot(ctx, empty)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("final schemas differ:\n%v\n%v", a, b)
	}
	var name, email string
	if err := existing.QueryRow(`SELECT name, email FROM contacts WHERE id = 42`).Scan(&name, &email); err != nil {
		t.Fatal(err)
	}
	if name != "Ada" || email != "" {
		t.Fatalf("existing row changed: %q %q", name, email)
	}
	var version int
	if err := existing.QueryRow(`SELECT max(version_id) FROM goose_db_version`).Scan(&version); err != nil || version != 2 {
		t.Fatalf("final version=%d err=%v", version, err)
	}
}

func TestRejectHistoryBeforeMutation(t *testing.T) {
	cases := []struct {
		name, change string
		baseline     bool
	}{
		{"untracked_schema", `CREATE TABLE sqlitecatalog (id INTEGER)`, false},
		{"malformed_table", `CREATE TABLE goose_db_version (oops TEXT); INSERT INTO goose_db_version VALUES ('broken')`, false},
		{"missing_baseline", `DELETE FROM goose_db_version WHERE version_id = 1`, true},
		{"missing_zero", `DELETE FROM goose_db_version WHERE version_id = 0`, true},
		{"unknown_version", `UPDATE goose_db_version SET version_id = 99 WHERE version_id = 1`, true},
		{"rollback", `UPDATE goose_db_version SET is_applied = 0 WHERE version_id = 1`, true},
		{"duplicate", `INSERT INTO goose_db_version(version_id, is_applied) VALUES (1, 1)`, true},
		{"schema_drift", `ALTER TABLE contacts ADD COLUMN unexpected TEXT`, true},
		{"partial_schema", `DROP TABLE contacts`, true},
		{"missing_tracking", `DROP TABLE goose_db_version`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "database.db")
			if tc.baseline {
				if err := createExisting(context.Background(), path); err != nil {
					t.Fatal(err)
				}
			}
			db := openTest(t, path)
			if _, err := db.Exec(tc.change); err != nil {
				t.Fatal(err)
			}
			before := dump(t, db)
			if err := upgrade(context.Background(), db); err == nil {
				t.Fatal("accepted invalid history/schema")
			}
			if after := dump(t, db); after != before {
				t.Fatalf("rejection mutated database:\nbefore: %s\nafter: %s", before, after)
			}
		})
	}
}

// Capture every user table and row, including malformed history, so rejection
// tests detect data changes as well as schema or version-table mutations.
func dump(t *testing.T, db *sql.DB) string {
	t.Helper()
	schema, err := schemaSnapshot(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	out := fmt.Sprint(schema)
	rows, err := db.Query(`SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT GLOB 'sqlite_*' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	for _, table := range tables {
		rows, err := db.Query(`SELECT * FROM "` + strings.ReplaceAll(table, `"`, `""`) + `" ORDER BY rowid`)
		if err != nil {
			t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if err := rows.Scan(pointers...); err != nil {
				t.Fatal(err)
			}
			out += fmt.Sprint(table, values)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
	return out
}
