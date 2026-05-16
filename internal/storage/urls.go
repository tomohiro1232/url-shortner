package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a short code does not exist.
var ErrNotFound = errors.New("storage: not found")

// ErrAliasTaken is returned when a custom alias insert conflicts.
var ErrAliasTaken = errors.New("storage: alias taken")

// URL is the durable record for a single short → long mapping.
type URL struct {
	ShortCode string
	LongURL   string
	CreatedAt time.Time
	ExpiresAt *time.Time
}

// URLStore persists URL mappings to Postgres.
type URLStore struct {
	pool *pgxpool.Pool
}

func NewURLStore(pool *pgxpool.Pool) *URLStore {
	return &URLStore{pool: pool}
}

// Insert inserts a new URL. Returns ErrAliasTaken if the short_code already exists.
func (s *URLStore) Insert(ctx context.Context, u URL) error {
	tag, err := s.pool.Exec(ctx,
		`INSERT INTO urls (short_code, long_url, expires_at)
		 VALUES ($1, $2, $3)
		 ON CONFLICT (short_code) DO NOTHING`,
		u.ShortCode, u.LongURL, u.ExpiresAt,
	)
	if err != nil {
		return fmt.Errorf("storage: insert url: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrAliasTaken
	}
	return nil
}

// Get fetches a URL by short code. Returns ErrNotFound if missing.
func (s *URLStore) Get(ctx context.Context, shortCode string) (URL, error) {
	var u URL
	err := s.pool.QueryRow(ctx,
		`SELECT short_code, long_url, created_at, expires_at
		 FROM urls WHERE short_code = $1`,
		shortCode,
	).Scan(&u.ShortCode, &u.LongURL, &u.CreatedAt, &u.ExpiresAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return URL{}, ErrNotFound
		}
		return URL{}, fmt.Errorf("storage: get url: %w", err)
	}
	return u, nil
}
