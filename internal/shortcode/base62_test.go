package shortcode

import "testing"

func TestEncodeBase62(t *testing.T) {
	cases := []struct {
		in   uint64
		want string
	}{
		{0, "0"},
		{1, "1"},
		{9, "9"},
		{10, "A"},
		{35, "Z"},
		{36, "a"},
		{61, "z"},
		{62, "10"},
		{3843, "zz"},
		{3844, "100"},
	}
	for _, c := range cases {
		got := EncodeBase62(c.in)
		if got != c.want {
			t.Errorf("EncodeBase62(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestDecodeBase62(t *testing.T) {
	cases := []struct {
		in   string
		want uint64
	}{
		{"0", 0},
		{"1", 1},
		{"A", 10},
		{"Z", 35},
		{"a", 36},
		{"z", 61},
		{"10", 62},
		{"100", 3844},
	}
	for _, c := range cases {
		got, err := DecodeBase62(c.in)
		if err != nil {
			t.Errorf("DecodeBase62(%q) error: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("DecodeBase62(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestDecodeBase62Invalid(t *testing.T) {
	bad := []string{"", "!", "abc_", "@@", " "}
	for _, s := range bad {
		if _, err := DecodeBase62(s); err == nil {
			t.Errorf("DecodeBase62(%q) expected error, got nil", s)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	values := []uint64{0, 1, 61, 62, 1000, 1_000_000, 1 << 40, ^uint64(0)}
	for _, v := range values {
		encoded := EncodeBase62(v)
		decoded, err := DecodeBase62(encoded)
		if err != nil {
			t.Errorf("roundtrip %d: decode error: %v", v, err)
			continue
		}
		if decoded != v {
			t.Errorf("roundtrip %d: got %d (via %q)", v, decoded, encoded)
		}
	}
}
