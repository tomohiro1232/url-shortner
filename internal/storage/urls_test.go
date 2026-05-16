//go:build integration

package storage

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestURLStore_InsertAndGet(t *testing.T) {
	pool := newTestPool(t)
	store := NewURLStore(pool)
	ctx := context.Background()

	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond)
	in := URL{ShortCode: "abc123", LongURL: "https://example.com/a", ExpiresAt: &expires}

	if err := store.Insert(ctx, in); err != nil {
		t.Fatalf("insert: %v", err)
	}

	got, err := store.Get(ctx, "abc123")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.LongURL != in.LongURL {
		t.Errorf("LongURL = %q, want %q", got.LongURL, in.LongURL)
	}
	if got.ExpiresAt == nil || !got.ExpiresAt.Equal(expires) {
		t.Errorf("ExpiresAt mismatch: got %v, want %v", got.ExpiresAt, expires)
	}
}

func TestURLStore_GetNotFound(t *testing.T) {
	pool := newTestPool(t)
	store := NewURLStore(pool)
	_, err := store.Get(context.Background(), "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestURLStore_InsertConflictReturnsAliasTaken(t *testing.T) {
	pool := newTestPool(t)
	store := NewURLStore(pool)
	ctx := context.Background()

	u := URL{ShortCode: "dup", LongURL: "https://example.com/1"}
	if err := store.Insert(ctx, u); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	err := store.Insert(ctx, URL{ShortCode: "dup", LongURL: "https://example.com/2"})
	if !errors.Is(err, ErrAliasTaken) {
		t.Errorf("expected ErrAliasTaken, got %v", err)
	}
}

func TestURLStore_InsertNoExpiration(t *testing.T) {
	pool := newTestPool(t)
	store := NewURLStore(pool)
	ctx := context.Background()

	if err := store.Insert(ctx, URL{ShortCode: "noexp", LongURL: "https://example.com"}); err != nil {
		t.Fatalf("insert: %v", err)
	}
	got, err := store.Get(ctx, "noexp")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ExpiresAt != nil {
		t.Errorf("ExpiresAt = %v, want nil", got.ExpiresAt)
	}
}
