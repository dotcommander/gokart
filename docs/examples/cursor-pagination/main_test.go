package main

import (
	"context"
	"encoding/base64"
	"reflect"
	"testing"

	"github.com/dotcommander/gokart/sqlite"
)

func TestNavigationAndInsert(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.ExecContext(ctx, schema); err != nil {
		t.Fatal(err)
	}
	// IDs 1..4 share a timestamp, so the second key must break ties.
	for i := 1; i <= 5; i++ {
		if _, err := db.ExecContext(ctx, `INSERT INTO posts VALUES (?, ?, 'post')`, i, 100+i/5); err != nil {
			t.Fatal(err)
		}
	}
	page := func(token string) Page {
		t.Helper()
		p, err := listPosts(ctx, db, token, 2)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	assertIDs := func(p Page, want ...int64) {
		t.Helper()
		if !reflect.DeepEqual(ids(p), want) {
			t.Fatalf("IDs = %v, want %v", ids(p), want)
		}
	}
	first := page("")
	assertIDs(first, 1, 2)
	if !first.HasMore || first.Next == "" || first.Previous != "" {
		t.Fatalf("first page cursors: %+v", first)
	}
	// Insert after the anchor but before the next original timestamp.
	if _, err := db.ExecContext(ctx, `INSERT INTO posts VALUES (6, 100, 'new')`); err != nil {
		t.Fatal(err)
	}
	second := page(first.Next)
	assertIDs(second, 3, 4)
	third := page(second.Next)
	assertIDs(third, 6, 5)
	if third.HasMore || third.Next != "" {
		t.Fatalf("last page: %+v", third)
	}
	back := page(third.Previous)
	assertIDs(back, 3, 4)
	if !back.HasMore {
		t.Fatal("backward extra row not detected")
	}
	back = page(back.Previous)
	assertIDs(back, 1, 2)
	if back.HasMore || back.Previous != "" {
		t.Fatalf("first backward page: %+v", back)
	}
	assertIDs(page(back.Next), 3, 4)
}

func TestRejectCursorAndSize(t *testing.T) {
	malformed := []string{
		`{"id":1,"direction":"forward"}`,
		`{"created_at":null,"id":1,"direction":"forward"}`,
		`{"created_at":100,"id":null,"direction":"forward"}`,
		`{"created_at":100,"id":1}`,
		`{"created_at":100,"id":1,"direction":"sideways"}`,
		`{"created_at":100,"id":0,"direction":"forward"}`,
		`{"created_at":100,"id":-1,"direction":"forward"}`,
		`{"created_at":"100","id":1,"direction":"forward"}`,
		`null`,
	}
	for _, body := range malformed {
		token := base64.RawURLEncoding.EncodeToString([]byte(body))
		// A nil DB proves invalid input is rejected before querying.
		if _, err := listPosts(context.Background(), nil, token, 2); err == nil {
			t.Fatalf("accepted %q", body)
		}
	}
	if _, err := listPosts(context.Background(), nil, "!", 2); err == nil {
		t.Fatal("accepted malformed base64")
	}
	if _, err := decodeCursor(encodeCursor(Post{ID: 1, CreatedAt: 0}, "forward")); err != nil {
		t.Fatalf("Unix zero is a valid timestamp: %v", err)
	}
	for _, size := range []int{0, 101} {
		if _, err := listPosts(context.Background(), nil, "", size); err == nil {
			t.Fatalf("accepted size %d", size)
		}
	}
}
