//go:build integration

package storage

import (
	"context"
	"testing"
)

func TestRangeStore_ClaimAllocatesSequentialRanges(t *testing.T) {
	pool := newTestPool(t)
	store := NewRangeStore(pool, 100, "test-instance")
	ctx := context.Background()

	r1, err := store.Claim(ctx)
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if r1.Start != 1 || r1.End != 100 {
		t.Errorf("first range = [%d,%d], want [1,100]", r1.Start, r1.End)
	}

	r2, err := store.Claim(ctx)
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if r2.Start != 101 || r2.End != 200 {
		t.Errorf("second range = [%d,%d], want [101,200]", r2.Start, r2.End)
	}
}

func TestRangeStore_ClaimDifferentInstances(t *testing.T) {
	pool := newTestPool(t)
	s1 := NewRangeStore(pool, 50, "instance-a")
	s2 := NewRangeStore(pool, 50, "instance-b")
	ctx := context.Background()

	r1, err := s1.Claim(ctx)
	if err != nil {
		t.Fatalf("s1 claim: %v", err)
	}
	r2, err := s2.Claim(ctx)
	if err != nil {
		t.Fatalf("s2 claim: %v", err)
	}
	if r1.End >= r2.Start {
		t.Errorf("ranges overlap: r1=%+v r2=%+v", r1, r2)
	}
}
