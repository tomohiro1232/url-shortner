package shortcode

import "testing"

func TestPermuteRoundTrip(t *testing.T) {
	salt := "test-salt"
	values := []uint64{0, 1, 2, 1000, 1_000_000, (1 << 42) - 1}
	for _, v := range values {
		p := Permute(v, salt)
		if p >= (1 << 42) {
			t.Errorf("Permute(%d) = %d exceeds 42-bit space", v, p)
		}
		u := Unpermute(p, salt)
		if u != v {
			t.Errorf("roundtrip %d: got %d (via %d)", v, u, p)
		}
	}
}

func TestPermuteBijection(t *testing.T) {
	salt := "bijection-test"
	seen := make(map[uint64]uint64, 5000)
	for i := uint64(0); i < 5000; i++ {
		p := Permute(i, salt)
		if prev, ok := seen[p]; ok {
			t.Fatalf("collision: Permute(%d) and Permute(%d) both = %d", prev, i, p)
		}
		seen[p] = i
	}
}

func TestPermuteSaltSensitive(t *testing.T) {
	a := Permute(42, "salt-a")
	b := Permute(42, "salt-b")
	if a == b {
		t.Errorf("expected different outputs for different salts, both = %d", a)
	}
}
