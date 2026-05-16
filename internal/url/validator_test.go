package url

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateLongURL(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want error
	}{
		{"empty", "", ErrEmpty},
		{"http ok", "http://example.com", nil},
		{"https ok", "https://example.com/path?q=1", nil},
		{"javascript scheme", "javascript:alert(1)", ErrUnsupportedScheme},
		{"data scheme", "data:text/plain,hello", ErrUnsupportedScheme},
		{"ftp scheme", "ftp://example.com", ErrUnsupportedScheme},
		{"no scheme", "example.com", ErrUnsupportedScheme},
		{"no host", "http://", ErrMissingHost},
		{"too long", "https://example.com/" + strings.Repeat("a", MaxLongURLLength), ErrTooLong},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ValidateLongURL(c.in)
			if !errors.Is(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestValidateCustomAlias(t *testing.T) {
	ok := []string{"abc", "my-brand", "user_42", "ABCdef123", strings.Repeat("a", 32)}
	for _, a := range ok {
		if err := ValidateCustomAlias(a); err != nil {
			t.Errorf("alias %q unexpected error: %v", a, err)
		}
	}
	bad := []string{"", "ab", "has space", "has/slash", "dot.dot", strings.Repeat("a", 33), "emoji😀"}
	for _, a := range bad {
		if err := ValidateCustomAlias(a); err == nil {
			t.Errorf("alias %q expected error, got nil", a)
		}
	}
}
