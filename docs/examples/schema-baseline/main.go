// A reviewed baseline is a normal versioned migration, never an implicit stamp.
package main

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"

	"github.com/dotcommander/gokart/sqlite"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrations embed.FS

func provider(db *sql.DB) (*goose.Provider, error) {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectSQLite3, db, files)
}

// schemaSnapshot includes tables, indexes, triggers and views, including the
// tracking table. Comparing reviewed SQL deliberately rejects custom drift.
func schemaSnapshot(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT type, name, tbl_name, coalesce(sql, '') FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*' ORDER BY type, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var kind, name, table, ddl string
		if err := rows.Scan(&kind, &name, &table, &ddl); err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("%s|%s|%s|%s", kind, name, table, ddl))
	}
	return out, rows.Err()
}

// preflight never calls Goose against the target: even status calls can create
// a history table. Only empty, exact baseline, or exact final states are allowed.
func preflight(ctx context.Context, db *sql.DB) error {
	actual, err := schemaSnapshot(ctx, db)
	if err != nil {
		return err
	}
	if len(actual) == 0 {
		return nil
	}
	rows, err := db.QueryContext(ctx, `SELECT version_id, is_applied FROM goose_db_version ORDER BY id`)
	if err != nil {
		return fmt.Errorf("unrecognized history: %w", err)
	}
	var versions []int64
	for rows.Next() {
		var version int64
		var applied bool
		if err := rows.Scan(&version, &applied); err != nil {
			rows.Close()
			return fmt.Errorf("malformed history: %w", err)
		}
		if !applied {
			rows.Close()
			return fmt.Errorf("unrecognized rollback history")
		}
		versions = append(versions, version)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(versions, []int64{0, 1}) && !reflect.DeepEqual(versions, []int64{0, 1, 2}) {
		return fmt.Errorf("partial or unrecognized history: %v", versions)
	}
	// Build the expected schema in a separate disposable database; this keeps
	// the reviewed SQL and Goose's own history-table definition authoritative.
	reference, err := sqlite.InMemoryContext(ctx)
	if err != nil {
		return err
	}
	defer reference.Close()
	p, err := provider(reference)
	if err != nil {
		return err
	}
	if _, err := p.UpTo(ctx, versions[len(versions)-1]); err != nil {
		return err
	}
	expected, err := schemaSnapshot(ctx, reference)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(actual, expected) {
		return fmt.Errorf("schema does not match reviewed history")
	}
	return nil
}

func upgrade(ctx context.Context, db *sql.DB) error {
	if err := preflight(ctx, db); err != nil {
		return err
	}
	p, err := provider(db)
	if err != nil {
		return err
	}
	_, err = p.Up(ctx)
	return err
}

// createExisting models the database left by the previous application release.
// The connection is closed so the upgrade must use persisted schema and history.
func createExisting(ctx context.Context, path string) error {
	db, err := sqlite.OpenContext(ctx, path)
	if err != nil {
		return err
	}
	defer db.Close()
	p, err := provider(db)
	if err != nil {
		return err
	}
	if _, err := p.UpTo(ctx, 1); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO contacts(id, name) VALUES (42, 'Ada')`)
	return err
}

func run(ctx context.Context) error {
	dir, err := os.MkdirTemp("", "gokart-baseline-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	existingPath := filepath.Join(dir, "existing.db")
	if err := createExisting(ctx, existingPath); err != nil {
		return err
	}
	var schemas [][]string
	for _, name := range []string{"empty", "existing"} {
		db, err := sqlite.OpenContext(ctx, filepath.Join(dir, name+".db"))
		if err != nil {
			return err
		}
		err = func() error {
			if err := upgrade(ctx, db); err != nil {
				return err
			}
			if err := upgrade(ctx, db); err != nil {
				return err
			}
			snapshot, err := schemaSnapshot(ctx, db)
			if err != nil {
				return err
			}
			schemas = append(schemas, snapshot)
			if name == "existing" {
				var person, email string
				if err := db.QueryRowContext(ctx, `SELECT name, email FROM contacts WHERE id = 42`).Scan(&person, &email); err != nil {
					return err
				}
				fmt.Printf("existing row: 42 %s email=%q\n", person, email)
			}
			fmt.Printf("%s: upgraded to version 2; rerun unchanged\n", name)
			return nil
		}()
		db.Close()
		if err != nil {
			return err
		}
	}
	if !reflect.DeepEqual(schemas[0], schemas[1]) {
		return fmt.Errorf("final schemas differ")
	}
	fmt.Println("final schemas match")
	return nil
}

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
