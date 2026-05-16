package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	ListenAddr    string
	DatabaseURL   string
	PublicBaseURL string
	RangeSize     uint64
	CodeSalt      string
	InstanceID    string
	// RedisURL is optional. When empty, the redirect path reads Postgres
	// directly; when set, a cache-aside layer is wired in front of it.
	RedisURL string
}

func Load() (Config, error) {
	c := Config{
		ListenAddr:    getEnv("LISTEN_ADDR", ":8080"),
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		PublicBaseURL: getEnv("PUBLIC_BASE_URL", "http://localhost:8080"),
		CodeSalt:      os.Getenv("CODE_SALT"),
		InstanceID:    getEnv("INSTANCE_ID", hostnameOr("unknown")),
		RedisURL:      os.Getenv("REDIS_URL"),
	}
	rangeSizeStr := getEnv("RANGE_SIZE", "1000000")
	rs, err := strconv.ParseUint(rangeSizeStr, 10, 64)
	if err != nil || rs == 0 {
		return Config{}, fmt.Errorf("RANGE_SIZE must be a positive integer, got %q", rangeSizeStr)
	}
	c.RangeSize = rs

	if c.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	if c.CodeSalt == "" {
		return Config{}, errors.New("CODE_SALT is required")
	}
	return c, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func hostnameOr(fallback string) string {
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return fallback
}
