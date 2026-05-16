package shortcode

import (
	"encoding/binary"
	"hash/fnv"
)

// Permute applies a 4-round Feistel permutation over 42 bits using the given
// salt. The result fits in 42 bits (max uint64 representable in 7 base62 chars
// is 62^7-1 ≈ 3.52e12, ~42 bits). The mapping is bijective, so distinct inputs
// produce distinct outputs.
//
// Purpose: hide the predictability of the sequential range counter
// (spec.md §236). Inputs are restricted to the 42-bit space, which is
// sufficient for any realistic counter value.
func Permute(n uint64, salt string) uint64 {
	const halfBits = 21
	const halfMask = (uint64(1) << halfBits) - 1

	left := (n >> halfBits) & halfMask
	right := n & halfMask

	for i := 0; i < 4; i++ {
		left, right = right, left^feistelRound(right, salt, i)
	}
	return (left << halfBits) | right
}

// Unpermute is the inverse of Permute.
func Unpermute(n uint64, salt string) uint64 {
	const halfBits = 21
	const halfMask = (uint64(1) << halfBits) - 1

	left := (n >> halfBits) & halfMask
	right := n & halfMask

	for i := 3; i >= 0; i-- {
		left, right = right^feistelRound(left, salt, i), left
	}
	return (left << halfBits) | right
}

func feistelRound(half uint64, salt string, round int) uint64 {
	const halfMask = (uint64(1) << 21) - 1
	h := fnv.New64a()
	var buf [12]byte
	binary.BigEndian.PutUint64(buf[0:8], half)
	binary.BigEndian.PutUint32(buf[8:12], uint32(round))
	h.Write(buf[:])
	h.Write([]byte(salt))
	return h.Sum64() & halfMask
}
