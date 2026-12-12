// This application owns its SQL, ordering contract, and cursor format.
package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/dotcommander/gokart/sqlite"
)

const schema = `CREATE TABLE posts (id INTEGER PRIMARY KEY CHECK (id > 0), created_at INTEGER NOT NULL, title TEXT NOT NULL);
CREATE INDEX posts_created_id ON posts(created_at, id);`

type Post struct {
	ID        int64
	CreatedAt int64 // UTC Unix microseconds, immutable after insertion.
	Title     string
}

type Cursor struct {
	CreatedAt int64  `json:"created_at"`
	ID        int64  `json:"id"`
	Direction string `json:"direction"`
}

type Page struct {
	Posts    []Post
	Next     string
	Previous string
	HasMore  bool // More rows in the requested direction, from the extra row.
}

func encodeCursor(p Post, direction string) string {
	b, _ := json.Marshal(Cursor{p.CreatedAt, p.ID, direction})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(token string) (Cursor, error) {
	var c Cursor
	if len(token) > 512 {
		return c, fmt.Errorf("invalid cursor: too long")
	}
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return c, fmt.Errorf("invalid cursor: %w", err)
	}
	var fields struct {
		CreatedAt *int64 `json:"created_at"`
		ID        *int64 `json:"id"`
		Direction string `json:"direction"`
	}
	if err := json.Unmarshal(b, &fields); err != nil {
		return c, fmt.Errorf("invalid cursor: %w", err)
	}
	if fields.CreatedAt == nil || fields.ID == nil {
		return c, fmt.Errorf("invalid cursor: missing ordering key")
	}
	c = Cursor{*fields.CreatedAt, *fields.ID, fields.Direction}
	if c.ID <= 0 || (c.Direction != "forward" && c.Direction != "backward") {
		return c, fmt.Errorf("invalid cursor: missing key or direction")
	}
	return c, nil
}

func listPosts(ctx context.Context, db *sql.DB, token string, size int) (Page, error) {
	if size < 1 || size > 100 {
		return Page{}, fmt.Errorf("page size must be 1..100")
	}
	var c Cursor
	var err error
	if token != "" {
		c, err = decodeCursor(token)
		if err != nil {
			return Page{}, err
		}
	}
	// Query variants are fixed; all values, including the limit, are bound.
	query := `SELECT id, created_at, title FROM posts ORDER BY created_at, id LIMIT ?`
	args := []any{size + 1}
	if token != "" {
		query = `SELECT id, created_at, title FROM posts WHERE (created_at, id) > (?, ?) ORDER BY created_at, id LIMIT ?`
		if c.Direction == "backward" {
			query = `SELECT id, created_at, title FROM posts WHERE (created_at, id) < (?, ?) ORDER BY created_at DESC, id DESC LIMIT ?`
		}
		args = []any{c.CreatedAt, c.ID, size + 1}
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	page := Page{}
	for rows.Next() {
		var p Post
		if err := rows.Scan(&p.ID, &p.CreatedAt, &p.Title); err != nil {
			return Page{}, err
		}
		page.Posts = append(page.Posts, p)
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	page.HasMore = len(page.Posts) > size
	if page.HasMore {
		page.Posts = page.Posts[:size]
	}
	backward := c.Direction == "backward"
	if backward {
		slices.Reverse(page.Posts)
	}
	if len(page.Posts) != 0 {
		if (!backward && page.HasMore) || backward {
			page.Next = encodeCursor(page.Posts[len(page.Posts)-1], "forward")
		}
		if (backward && page.HasMore) || (!backward && token != "") {
			page.Previous = encodeCursor(page.Posts[0], "backward")
		}
	}
	return page, nil
}

func run(ctx context.Context) error {
	dir, err := os.MkdirTemp("", "gokart-pagination-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	db, err := sqlite.OpenContext(ctx, filepath.Join(dir, "demo.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return err
	}
	for i := 1; i <= 5; i++ {
		if _, err := db.ExecContext(ctx, `INSERT INTO posts VALUES (?, ?, ?)`, i, 100, fmt.Sprintf("Post %d", i)); err != nil {
			return err
		}
	}
	first, err := listPosts(ctx, db, "", 2)
	if err != nil {
		return err
	}
	second, err := listPosts(ctx, db, first.Next, 2)
	if err != nil {
		return err
	}
	back, err := listPosts(ctx, db, second.Previous, 2)
	if err != nil {
		return err
	}
	fmt.Printf("forward: %v -> %v; backward: %v\n", ids(first), ids(second), ids(back))
	return nil
}

func ids(p Page) []int64 {
	out := make([]int64, len(p.Posts))
	for i, post := range p.Posts {
		out[i] = post.ID
	}
	return out
}

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
