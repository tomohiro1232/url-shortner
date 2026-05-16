// Package cache provides a Redis cache-aside layer over the URL storage.
//
// It is wired in front of storage.URLStore in cmd/server when REDIS_URL is
// set. The redirect path reads through the cache; the create path only writes
// to the backend (cache-aside), since most newly created URLs are never
// clicked and would otherwise pollute the cache with cold entries.
package cache

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"

	"github.com/tomohirosaito/url-shortner/internal/storage"
)

const (
	keyPrefix = "url:"
	// missSentinel marks a known-absent short code so repeated lookups of a
	// nonexistent code do not all fall through to Postgres.
	missSentinel = "__MISS__"
	// defaultTTL bounds how long a mapping stays cached. Mappings are
	// immutable in Phase 1, so this only governs memory reclamation.
	defaultTTL = 24 * time.Hour
	// negativeTTL is intentionally short: a code absent now may be created
	// moments later, and Insert also clears the sentinel proactively.
	negativeTTL = time.Minute
)

// Backend is the storage behavior the cache decorates — satisfied by
// *storage.URLStore.
type Backend interface {
	Insert(ctx context.Context, u storage.URL) error
	Get(ctx context.Context, shortCode string) (storage.URL, error)
}

// URLCache is a cache-aside decorator over a Backend. It satisfies the same
// shape as http.URLStore, so it can be injected in place of storage.URLStore.
type URLCache struct {
	backend Backend
	rdb     *redis.Client
	ttl     time.Duration
	logger  *slog.Logger
	// sf collapses concurrent misses for the same code into one backend call,
	// preventing a cache stampede on a hot key (PLAN.md §273).
	sf singleflight.Group
}

// NewURLCache returns a cache layer over backend, using rdb for storage.
func NewURLCache(backend Backend, rdb *redis.Client, logger *slog.Logger) *URLCache {
	return &URLCache{
		backend: backend,
		rdb:     rdb,
		ttl:     defaultTTL,
		logger:  logger,
	}
}

// cachedURL is the JSON value stored under a url:{code} key. It carries
// everything Redirect needs, including ExpiresAt for the expiry check.
type cachedURL struct {
	LongURL   string     `json:"long"`
	CreatedAt time.Time  `json:"created"`
	ExpiresAt *time.Time `json:"exp,omitempty"`
}

// Insert delegates to the backend (cache-aside: no write-through). On success
// it drops any cache entry for the code so a freshly created mapping is not
// shadowed by a stale negative-cache sentinel.
func (c *URLCache) Insert(ctx context.Context, u storage.URL) error {
	if err := c.backend.Insert(ctx, u); err != nil {
		return err
	}
	if err := c.rdb.Del(ctx, keyPrefix+u.ShortCode).Err(); err != nil {
		c.logger.Warn("cache: del failed", "err", err, "shortCode", u.ShortCode)
	}
	return nil
}

// Get returns the mapping for shortCode, reading through Redis. Redis failures
// degrade gracefully: the request falls through to the backend rather than
// erroring.
func (c *URLCache) Get(ctx context.Context, shortCode string) (storage.URL, error) {
	key := keyPrefix + shortCode

	switch val, err := c.rdb.Get(ctx, key).Result(); {
	case err == nil:
		if val == missSentinel {
			return storage.URL{}, storage.ErrNotFound
		}
		var cu cachedURL
		if jsonErr := json.Unmarshal([]byte(val), &cu); jsonErr == nil {
			return cu.toURL(shortCode), nil
		}
		// Corrupt entry — log and refetch from the backend.
		c.logger.Warn("cache: corrupt entry, refetching", "shortCode", shortCode)
	case errors.Is(err, redis.Nil):
		// Cache miss — fall through.
	default:
		// Redis unavailable — degrade to a direct backend read.
		c.logger.Warn("cache: get failed", "err", err, "shortCode", shortCode)
	}

	res, err, _ := c.sf.Do(shortCode, func() (any, error) {
		return c.fetchAndCache(ctx, shortCode, key)
	})
	if err != nil {
		return storage.URL{}, err
	}
	return res.(storage.URL), nil
}

// fetchAndCache reads from the backend and populates Redis. A missing code is
// cached as a sentinel; transient backend errors are not cached.
func (c *URLCache) fetchAndCache(ctx context.Context, shortCode, key string) (storage.URL, error) {
	u, err := c.backend.Get(ctx, shortCode)
	if errors.Is(err, storage.ErrNotFound) {
		c.set(ctx, key, missSentinel, negativeTTL)
		return storage.URL{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.URL{}, err
	}
	if payload, mErr := json.Marshal(fromURL(u)); mErr == nil {
		c.set(ctx, key, string(payload), c.jitteredTTL())
	}
	return u, nil
}

// set writes to Redis best-effort: a failure is logged, never propagated.
func (c *URLCache) set(ctx context.Context, key, val string, ttl time.Duration) {
	if err := c.rdb.Set(ctx, key, val, ttl).Err(); err != nil {
		c.logger.Warn("cache: set failed", "err", err, "key", key)
	}
}

// jitteredTTL spreads expirations over a window so hot keys created together
// do not expire simultaneously and stampede the backend.
func (c *URLCache) jitteredTTL() time.Duration {
	return c.ttl + rand.N(c.ttl/4)
}

func fromURL(u storage.URL) cachedURL {
	return cachedURL{LongURL: u.LongURL, CreatedAt: u.CreatedAt, ExpiresAt: u.ExpiresAt}
}

func (cu cachedURL) toURL(shortCode string) storage.URL {
	return storage.URL{
		ShortCode: shortCode,
		LongURL:   cu.LongURL,
		CreatedAt: cu.CreatedAt,
		ExpiresAt: cu.ExpiresAt,
	}
}
