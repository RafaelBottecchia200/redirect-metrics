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

	"github.com/RafaelBottecchia200/redirect-metrics/internal/redirect"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("service stopped", "error", err)
		os.Exit(1)
	}
}

func value(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, err := pgxpool.ParseConfig(value("DATABASE_URL", "postgres://redirect:redirect@127.0.0.1:5432/redirect?sslmode=disable"))
	if err != nil {
		return err
	}
	cfg.MaxConns = 24
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	store := redirect.Store{DB: db}
	bootstrap, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = store.Init(bootstrap)
	cancel()
	if err != nil {
		return err
	}
	var cache *redis.Client
	if os.Getenv("CACHE_DISABLED") != "1" {
		options, err := redis.ParseURL(value("REDIS_URL", "redis://127.0.0.1:6379"))
		if err != nil {
			return err
		}
		options.DialTimeout = 12 * time.Millisecond
		options.ReadTimeout = 12 * time.Millisecond
		options.WriteTimeout = 12 * time.Millisecond
		options.PoolTimeout = 12 * time.Millisecond
		options.ContextTimeoutEnabled = true
		options.MaxRetries = -1
		options.DialerRetries = 1
		cache = redis.NewClient(options)
		defer cache.Close()
	}
	service := redirect.New(store, cache, logger)
	server := &http.Server{Addr: value("ADDR", "127.0.0.1:8080"), Handler: service.Handler(http.FileServer(http.Dir("web"))),
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	completed := make(chan error, 1)
	go func() {
		logger.Info("redirect listener started", "address", server.Addr)
		completed <- server.ListenAndServe()
	}()
	select {
	case err := <-completed:
		service.Close()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		finish, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if err := server.Shutdown(finish); err != nil {
			return err
		}
		service.Close()
		return nil
	}
}
