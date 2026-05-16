package cache

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/tomohirosaito/url-shortner/internal/storage"
)

// fakeBackend is an in-memory Backend that counts calls, so tests can assert
// whether a request was served from cache or fell through.
type fakeBackend struct {
	urls      map[string]storage.URL
	getCalls  int
	insertErr error
}

func (f *fakeBackend) Get(_ context.Context, shortCode string) (storage.URL, error) {
	f.getCalls++
	u, ok := f.urls[shortCode]
	if !ok {
		return storage.URL{}, storage.ErrNotFound
	}
	return u, nil
}

func (f *fakeBackend) Insert(_ context.Context, u storage.URL) error {
	if f.insertErr != nil {
		return f.insertErr
	}
	f.urls[u.ShortCode] = u
	return nil
}

func newTestCache(t *testing.T) (*URLCache, *fakeBackend, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	backend := &fakeBackend{urls: map[string]storage.URL{}}
	c := NewURLCache(backend, rdb, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return c, backend, mr
}

func TestGet_MissThenHitServedFromCache(t *testing.T) {
	c, backend, _ := newTestCache(t)
	backend.urls["abc"] = storage.URL{ShortCode: "abc", LongURL: "https://example.com"}
	ctx := context.Background()

	// First read: cache miss, falls through to the backend.
	got, err := c.Get(ctx, "abc")
	if err != nil {
		t.Fatalf("first Get: %v", err)
	}
	if got.LongURL != "https://example.com" {
		t.Fatalf("first Get: longURL = %q", got.LongURL)
	}

	// Second read: must be served from cache, not the backend.
	got, err = c.Get(ctx, "abc")
	if err != nil {
		t.Fatalf("second Get: %v", err)
	}
	if got.LongURL != "https://example.com" {
		t.Fatalf("second Get: longURL = %q", got.LongURL)
	}
	if backend.getCalls != 1 {
		t.Fatalf("backend.getCalls = %d, want 1 (second read should hit cache)", backend.getCalls)
	}
}

func TestGet_ExpiresAtRoundTrips(t *testing.T) {
	c, backend, _ := newTestCache(t)
	exp := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	backend.urls["abc"] = storage.URL{ShortCode: "abc", LongURL: "https://example.com", ExpiresAt: &exp}
	ctx := context.Background()

	if _, err := c.Get(ctx, "abc"); err != nil { // populate cache
		t.Fatalf("populate: %v", err)
	}
	got, err := c.Get(ctx, "abc") // from cache
	if err != nil {
		t.Fatalf("cached Get: %v", err)
	}
	if got.ExpiresAt == nil || !got.ExpiresAt.Equal(exp) {
		t.Fatalf("ExpiresAt = %v, want %v", got.ExpiresAt, exp)
	}
}

func TestGet_NotFoundIsNegativelyCached(t *testing.T) {
	c, backend, _ := newTestCache(t)
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		if _, err := c.Get(ctx, "missing"); err != storage.ErrNotFound {
			t.Fatalf("Get %d: err = %v, want ErrNotFound", i, err)
		}
	}
	if backend.getCalls != 1 {
		t.Fatalf("backend.getCalls = %d, want 1 (misses should be negatively cached)", backend.getCalls)
	}
}

func TestInsert_ClearsNegativeCache(t *testing.T) {
	c, _, _ := newTestCache(t)
	ctx := context.Background()

	// A lookup before creation negatively caches the code.
	if _, err := c.Get(ctx, "brand"); err != storage.ErrNotFound {
		t.Fatalf("pre-insert Get: err = %v, want ErrNotFound", err)
	}

	if err := c.Insert(ctx, storage.URL{ShortCode: "brand", LongURL: "https://example.com"}); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	// The mapping must be visible immediately, not shadowed by the sentinel.
	got, err := c.Get(ctx, "brand")
	if err != nil {
		t.Fatalf("post-insert Get: %v", err)
	}
	if got.LongURL != "https://example.com" {
		t.Fatalf("post-insert Get: longURL = %q", got.LongURL)
	}
}

func TestGet_RedisDownDegradesToBackend(t *testing.T) {
	c, backend, mr := newTestCache(t)
	backend.urls["abc"] = storage.URL{ShortCode: "abc", LongURL: "https://example.com"}
	mr.Close() // simulate Redis being unavailable

	got, err := c.Get(context.Background(), "abc")
	if err != nil {
		t.Fatalf("Get with Redis down: %v", err)
	}
	if got.LongURL != "https://example.com" {
		t.Fatalf("Get with Redis down: longURL = %q", got.LongURL)
	}
}
