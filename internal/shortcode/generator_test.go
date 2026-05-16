package shortcode

import (
	"context"
	"errors"
	"sync"
	"testing"
)

type fakeAllocator struct {
	mu     sync.Mutex
	ranges []Range
	calls  int
	failOn int // 1-based call number to fail on, 0 = never
}

func (f *fakeAllocator) Claim(ctx context.Context) (Range, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failOn != 0 && f.calls == f.failOn {
		return Range{}, errors.New("allocator boom")
	}
	if len(f.ranges) == 0 {
		return Range{}, errors.New("no ranges left")
	}
	r := f.ranges[0]
	f.ranges = f.ranges[1:]
	return r, nil
}

func TestGenerator_UniquenessAcrossRanges(t *testing.T) {
	alloc := &fakeAllocator{
		ranges: []Range{
			{Start: 1, End: 5},
			{Start: 100, End: 102},
		},
	}
	g := NewGenerator(alloc, "salt")
	seen := make(map[string]struct{})
	for i := 0; i < 8; i++ {
		code, err := g.Next(context.Background())
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		if _, dup := seen[code]; dup {
			t.Fatalf("duplicate code %q at iteration %d", code, i)
		}
		seen[code] = struct{}{}
	}
	if alloc.calls != 2 {
		t.Errorf("expected 2 allocator claims, got %d", alloc.calls)
	}
}

func TestGenerator_ClaimError(t *testing.T) {
	alloc := &fakeAllocator{failOn: 1}
	g := NewGenerator(alloc, "salt")
	if _, err := g.Next(context.Background()); err == nil {
		t.Fatalf("expected error when allocator fails")
	}
}

func TestGenerator_OutOfRange(t *testing.T) {
	// Force an ID beyond the 42-bit permutation space.
	alloc := &fakeAllocator{ranges: []Range{{Start: 1 << 42, End: 1 << 42}}}
	g := NewGenerator(alloc, "salt")
	if _, err := g.Next(context.Background()); err == nil {
		t.Fatalf("expected error for id beyond 42-bit space")
	}
}
