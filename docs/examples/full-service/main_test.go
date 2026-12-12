//go:build ignore

package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dotcommander/gokart/cache"
	"github.com/jackc/pgx/v5"
)

func TestListenAddr(t *testing.T) {
	t.Parallel()
	if got := listenAddr(9123); got != "127.0.0.1:9123" {
		t.Fatalf("listen address = %q", got)
	}
}

func TestListRequiresDatabaseEvenWithCache(t *testing.T) {
	t.Parallel()
	app := App{cache: new(cache.Cache)} // No Redis client: list must not use it.
	w := httptest.NewRecorder()
	app.listUsersHandler(w, httptest.NewRequest(http.MethodGet, "/api/users", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", w.Code)
	}
}

type pageRows struct {
	pgx.Rows
	id     int
	closed bool
	err    error
}

func (r *pageRows) Next() bool { return r.id != 0 }
func (r *pageRows) Close()     { r.closed = true }
func (r *pageRows) Err() error { return r.err }
func (r *pageRows) Scan(dest ...any) error {
	*dest[0].(*int) = r.id
	*dest[1].(*string) = "Ada"
	*dest[2].(*string) = "ada@example.org"
	*dest[3].(*time.Time) = time.Unix(1, 0).UTC()
	r.id = 0
	return nil
}

func TestUserPage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		params           string
		after, limit, id int
	}{
		{"", 0, 100, 1},
		{"?after=7&limit=2", 7, 2, 11},
		{"?after=11&limit=999", 11, 100, 0},
	} {
		t.Run("users"+tc.params, func(t *testing.T) {
			t.Parallel()
			r := httptest.NewRequest(http.MethodGet, "/api/users"+tc.params, nil)
			w := httptest.NewRecorder()
			rows := &pageRows{id: tc.id}
			query := func(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
				if ctx != r.Context() || !strings.Contains(sql, "WHERE id > $1 ORDER BY id LIMIT $2") || len(args) != 2 || args[0] != tc.after || args[1] != tc.limit {
					t.Fatalf("unexpected page query: %s %v", sql, args)
				}
				return rows, nil
			}
			serveUserPage(w, r, query, slog.Default())
			var users []User
			if w.Code != http.StatusOK || !rows.closed || json.Unmarshal(w.Body.Bytes(), &users) != nil || users == nil {
				t.Fatalf("status=%d closed=%v body=%s", w.Code, rows.closed, w.Body)
			}
			if tc.id == 0 {
				if len(users) != 0 {
					t.Fatalf("expected empty page, got %v", users)
				}
			} else if len(users) != 1 || users[0].ID != tc.id || users[0].Name != "Ada" {
				t.Fatalf("unexpected page: %v", users)
			}
		})
	}
}

func TestInvalidUserPage(t *testing.T) {
	t.Parallel()
	for _, params := range []string{"after=-1", "after=2147483648", "after=bad", "limit=", "limit=0", "limit=-1", "limit=bad"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/api/users?"+params, nil)
		serveUserPage(w, r, nil, slog.Default()) // Invalid input must not query PostgreSQL.
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d", params, w.Code)
		}
	}
}

func TestUserPageRejectsPartialResults(t *testing.T) {
	t.Parallel()
	rows := &pageRows{id: 1, err: errors.New("read failed")}
	query := func(context.Context, string, ...any) (pgx.Rows, error) { return rows, nil }
	w := httptest.NewRecorder()
	serveUserPage(w, httptest.NewRequest(http.MethodGet, "/api/users", nil), query, slog.Default())
	if w.Code != http.StatusInternalServerError || !rows.closed || strings.Contains(w.Body.String(), "Ada") {
		t.Fatalf("status=%d closed=%v body=%s", w.Code, rows.closed, w.Body)
	}
}
