package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"
)

func TestDefaultConfigMaxOpenConns(t *testing.T) {
	cfg := DefaultConfig("test.db")
	if cfg.MaxOpenConns != 1 {
		t.Errorf("expected MaxOpenConns=1, got %d", cfg.MaxOpenConns)
	}
}

func TestBuildDSN(t *testing.T) {
	tests := []struct {
		name     string
		cfg      Config
		wantSubs []string
		wantNot  []string
	}{
		{
			name: "file db with defaults",
			cfg: Config{
				Path:        "app.db",
				WALMode:     true,
				BusyTimeout: 5 * time.Second,
				ForeignKeys: true,
			},
			wantSubs: []string{
				"_txlock=immediate",
				"_pragma=busy_timeout(5000)",
				"_pragma=foreign_keys(1)",
				"_pragma=journal_mode(WAL)",
				"_pragma=synchronous(NORMAL)",
				"_pragma=cache_size(-2000)",
				"_pragma=temp_store(MEMORY)",
			},
		},
		{
			name: "no WAL no foreign keys",
			cfg: Config{
				Path:        "plain.db",
				WALMode:     false,
				ForeignKeys: false,
			},
			wantSubs: []string{
				"_txlock=immediate",
				"_pragma=cache_size(-2000)",
				"_pragma=temp_store(MEMORY)",
			},
			wantNot: []string{
				"_pragma=journal_mode(WAL)",
				"_pragma=foreign_keys(1)",
			},
		},
		{
			name: "memory db skips txlock",
			cfg: Config{
				Path:        ":memory:",
				WALMode:     false,
				ForeignKeys: true,
			},
			wantSubs: []string{
				"_pragma=foreign_keys(1)",
				"_pragma=cache_size(-2000)",
			},
			wantNot: []string{
				"_txlock=immediate",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dsn := buildDSN(tt.cfg)
			for _, sub := range tt.wantSubs {
				if !strings.Contains(dsn, sub) {
					t.Errorf("DSN %q missing %q", dsn, sub)
				}
			}
			for _, sub := range tt.wantNot {
				if strings.Contains(dsn, sub) {
					t.Errorf("DSN %q should not contain %q", dsn, sub)
				}
			}
		})
	}
}

func TestPerConnectionPragmas(t *testing.T) {
	cfg := DefaultConfig("file:pragma-test?mode=memory&cache=shared")
	cfg.WALMode = false
	cfg.ForeignKeys = true
	// Use 2 connections so the pool can issue separate physical connections.
	cfg.MaxOpenConns = 2
	cfg.MaxIdleConns = 2

	db, err := OpenWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	ctx := context.Background()

	conn1, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("conn1: %v", err)
	}
	defer conn1.Close()

	conn2, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("conn2: %v", err)
	}
	defer conn2.Close()

	var fk1 int
	if err := conn1.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk1); err != nil {
		t.Fatalf("conn1 pragma scan: %v", err)
	}
	if fk1 != 1 {
		t.Errorf("conn1: expected foreign_keys=1, got %d", fk1)
	}

	var fk2 int
	if err := conn2.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk2); err != nil {
		t.Fatalf("conn2 pragma scan: %v", err)
	}
	if fk2 != 1 {
		t.Errorf("conn2: expected foreign_keys=1, got %d", fk2)
	}
}

func TestResolveConfigProfilesAndValidation(t *testing.T) {
	t.Run("read heavy", func(t *testing.T) {
		cfg := ReadHeavyConfig("app.db")
		effective, err := ResolveConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if effective.CacheSizeKB != ReadHeavyCacheSizeKB || effective.MmapSizeBytes != ReadHeavyMmapSizeBytes {
			t.Fatalf("unexpected read-heavy settings: %+v", effective)
		}
	})

	t.Run("reject invalid pool", func(t *testing.T) {
		cfg := DefaultConfig("app.db")
		cfg.MaxOpenConns = 1
		cfg.MaxIdleConns = 2
		if _, err := ResolveConfig(cfg); err == nil {
			t.Fatal("expected MaxIdleConns validation error")
		}
	})

	t.Run("reject wal in memory", func(t *testing.T) {
		cfg := DefaultConfig(":memory:")
		cfg.WALMode = true
		if _, err := ResolveConfig(cfg); err == nil {
			t.Fatal("expected memory WAL validation error")
		}
	})
}

func TestReadOnlyAndImmutableDSN(t *testing.T) {
	readOnlyConfig := ReadOnlyConfig()
	readOnlyConfig.Path = "snapshot.db"
	readOnly := buildDSN(readOnlyConfig)
	for _, want := range []string{"mode=ro", "_pragma=cache_size(-2000)"} {
		if !strings.Contains(readOnly, want) {
			t.Errorf("read-only DSN %q missing %q", readOnly, want)
		}
	}
	if strings.Contains(readOnly, "_txlock=immediate") || strings.Contains(readOnly, "journal_mode") {
		t.Errorf("read-only DSN contains write settings: %q", readOnly)
	}

	immutableConfig := ImmutableConfig()
	immutableConfig.Path = "snapshot.db"
	immutable := buildDSN(immutableConfig)
	if !strings.Contains(immutable, "mode=ro") || !strings.Contains(immutable, "immutable=1") {
		t.Errorf("immutable DSN missing flags: %q", immutable)
	}
}

func TestDSNEscapesPathWithoutEscapingSeparators(t *testing.T) {
	dsn := buildDSN(DefaultConfig("dir with space/data%set.db"))
	if !strings.HasPrefix(dsn, "file:dir%20with%20space/data%25set.db?") {
		t.Fatalf("unexpected escaped DSN: %q", dsn)
	}
}

func TestTransactionWithOptionsRejectsNilInputs(t *testing.T) {
	if err := TransactionWithOptions(context.Background(), nil, nil, func(*sql.Tx) error { return nil }); err == nil {
		t.Fatal("expected nil db error")
	}
	db, err := InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := TransactionWithOptions(context.Background(), db, nil, nil); err == nil {
		t.Fatal("expected nil callback error")
	}
}

func TestMemoryConnectionLifetime(t *testing.T) {
	for _, path := range []string{":memory:", "file:lifetime-test?mode=memory&cache=shared"} {
		t.Run(path, func(t *testing.T) {
			cfg := DefaultConfig(path)
			if cfg.ConnMaxLifetime != 0 {
				t.Fatalf("memory lifetime = %v, want zero", cfg.ConnMaxLifetime)
			}
			if _, err := ResolveConfig(cfg); err != nil {
				t.Fatalf("resolve default: %v", err)
			}
			cfg.ConnMaxLifetime = time.Nanosecond
			if _, err := ResolveConfig(cfg); err == nil {
				t.Fatal("expected positive memory lifetime to be rejected")
			}
		})
	}
	if got := DefaultConfig("app.db").ConnMaxLifetime; got != time.Hour {
		t.Fatalf("file lifetime = %v, want one hour", got)
	}
}
