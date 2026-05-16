package shortcode

import (
	"errors"
	"strings"
)

const base62Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

var ErrInvalidBase62 = errors.New("invalid base62 input")

// EncodeBase62 encodes a non-negative integer to a base62 string.
// Zero encodes to "0".
func EncodeBase62(n uint64) string {
	if n == 0 {
		return "0"
	}
	var b strings.Builder
	for n > 0 {
		b.WriteByte(base62Alphabet[n%62])
		n /= 62
	}
	// reverse
	s := b.String()
	runes := []byte(s)
	for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
		runes[i], runes[j] = runes[j], runes[i]
	}
	return string(runes)
}

// DecodeBase62 decodes a base62 string back to an integer.
func DecodeBase62(s string) (uint64, error) {
	if s == "" {
		return 0, ErrInvalidBase62
	}
	var n uint64
	for i := 0; i < len(s); i++ {
		idx := strings.IndexByte(base62Alphabet, s[i])
		if idx < 0 {
			return 0, ErrInvalidBase62
		}
		n = n*62 + uint64(idx)
	}
	return n, nil
}
