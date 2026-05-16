package url

import (
	"errors"
	"net/url"
	"regexp"
)

const MaxLongURLLength = 2048

var (
	ErrEmpty             = errors.New("longUrl is empty")
	ErrTooLong           = errors.New("longUrl exceeds maximum length")
	ErrMalformed         = errors.New("longUrl is malformed")
	ErrUnsupportedScheme = errors.New("longUrl scheme must be http or https")
	ErrMissingHost       = errors.New("longUrl must have a host")
	ErrBadAlias          = errors.New("customAlias must match ^[a-zA-Z0-9_-]{3,32}$")
)

var aliasRE = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,32}$`)

// ValidateLongURL enforces scheme allowlist, length, and structural rules
// per spec.md §83.
func ValidateLongURL(raw string) error {
	if raw == "" {
		return ErrEmpty
	}
	if len(raw) > MaxLongURLLength {
		return ErrTooLong
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ErrMalformed
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ErrUnsupportedScheme
	}
	if u.Host == "" {
		return ErrMissingHost
	}
	return nil
}

// ValidateCustomAlias enforces the alias character set and length rules.
func ValidateCustomAlias(alias string) error {
	if !aliasRE.MatchString(alias) {
		return ErrBadAlias
	}
	return nil
}
