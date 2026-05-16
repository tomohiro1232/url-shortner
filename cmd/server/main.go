package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/tomohirosaito/url-shortner/internal/cache"
	"github.com/tomohirosaito/url-shortner/internal/config"
	internalhttp "github.com/tomohirosaito/url-shortner/internal/http"
	"github.com/tomohirosaito/url-shortner/internal/shortcode"
	"github.com/tomohirosaito/url-shortner/internal/storage"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		logger.Error("config load failed", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := storage.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("postgres connect failed", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	ranges := storage.NewRangeStore(pool, cfg.RangeSize, cfg.InstanceID)
	gen := shortcode.NewGenerator(ranges, cfg.CodeSalt)

	var urlStore internalhttp.URLStore = storage.NewURLStore(pool)
	if cfg.RedisURL != "" {
		opt, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			logger.Error("invalid REDIS_URL", "err", err)
			os.Exit(1)
		}
		rdb := redis.NewClient(opt)
		if err := rdb.Ping(ctx).Err(); err != nil {
			logger.Error("redis connect failed", "err", err)
			os.Exit(1)
		}
		defer rdb.Close()
		urlStore = cache.NewURLCache(urlStore, rdb, logger)
		logger.Info("redis cache enabled")
	} else {
		logger.Info("redis cache disabled", "reason", "REDIS_URL not set")
	}

	handlers := &internalhttp.Handlers{
		Store:         urlStore,
		Generator:     gen,
		PublicBaseURL: cfg.PublicBaseURL,
		Now:           time.Now,
		Logger:        logger,
	}

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           internalhttp.NewRouter(handlers),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("server starting", "addr", cfg.ListenAddr, "instance", cfg.InstanceID)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-serverErr:
		if err != nil {
			logger.Error("server failed", "err", err)
			os.Exit(1)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "err", err)
		os.Exit(1)
	}
	logger.Info("server stopped")
}
