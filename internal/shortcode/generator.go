package shortcode

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Range is a half-open ID range [Start, End].
type Range struct {
	Start uint64
	End   uint64
}

// RangeAllocator hands out exclusive ID ranges to a single instance.
type RangeAllocator interface {
	Claim(ctx context.Context) (Range, error)
}

// Generator produces unique short codes by drawing IDs from pre-allocated
// ranges, applying a Feistel permutation for non-enumerability, then Base62
// encoding the result.
type Generator struct {
	alloc RangeAllocator
	salt  string

	mu      sync.Mutex
	current Range
	next    uint64
}

// NewGenerator returns a generator. The first range is lazily claimed on the
// first call to Next.
func NewGenerator(alloc RangeAllocator, salt string) *Generator {
	return &Generator{alloc: alloc, salt: salt}
}

// Next returns the next short code, claiming a new range from the allocator
// if the current one is exhausted.
func (g *Generator) Next(ctx context.Context) (string, error) {
	id, err := g.nextID(ctx)
	if err != nil {
		return "", err
	}
	const maxID = (uint64(1) << 42) - 1
	if id > maxID {
		return "", fmt.Errorf("shortcode: id %d exceeds 42-bit permutation space", id)
	}
	return EncodeBase62(Permute(id, g.salt)), nil
}

func (g *Generator) nextID(ctx context.Context) (uint64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.current.End == 0 || g.next > g.current.End {
		r, err := g.alloc.Claim(ctx)
		if err != nil {
			return 0, fmt.Errorf("shortcode: claim range: %w", err)
		}
		if r.End < r.Start {
			return 0, errors.New("shortcode: allocator returned invalid range")
		}
		g.current = r
		g.next = r.Start
	}
	id := g.next
	g.next++
	return id, nil
}
