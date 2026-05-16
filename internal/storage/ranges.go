package storage

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tomohirosaito/url-shortner/internal/shortcode"
)

// RangeStore allocates exclusive ID ranges from the code_ranges table.
type RangeStore struct {
	pool       *pgxpool.Pool
	rangeSize  uint64
	instanceID string
}

func NewRangeStore(pool *pgxpool.Pool, rangeSize uint64, instanceID string) *RangeStore {
	return &RangeStore{pool: pool, rangeSize: rangeSize, instanceID: instanceID}
}

// Claim allocates the next range by taking an advisory lock, computing
// the next [start, end] based on the current max, and inserting a row.
// The advisory lock + transaction together prevent two instances from
// claiming overlapping ranges.
func (s *RangeStore) Claim(ctx context.Context) (shortcode.Range, error) {
	if s.rangeSize == 0 {
		return shortcode.Range{}, errors.New("storage: range size must be > 0")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return shortcode.Range{}, fmt.Errorf("storage: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	// Advisory lock — single key, serializes all range claims cluster-wide.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", int64(0xC0DEC0DE)); err != nil {
		return shortcode.Range{}, fmt.Errorf("storage: advisory lock: %w", err)
	}

	var maxEnd *int64
	err = tx.QueryRow(ctx, "SELECT MAX(range_end) FROM code_ranges").Scan(&maxEnd)
	if err != nil {
		return shortcode.Range{}, fmt.Errorf("storage: query max range_end: %w", err)
	}

	var start uint64 = 1
	if maxEnd != nil {
		start = uint64(*maxEnd) + 1
	}
	end := start + s.rangeSize - 1

	_, err = tx.Exec(ctx,
		`INSERT INTO code_ranges (range_start, range_end, assigned_to) VALUES ($1, $2, $3)`,
		int64(start), int64(end), s.instanceID,
	)
	if err != nil {
		return shortcode.Range{}, fmt.Errorf("storage: insert range: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return shortcode.Range{}, fmt.Errorf("storage: commit: %w", err)
	}

	return shortcode.Range{Start: start, End: end}, nil
}
