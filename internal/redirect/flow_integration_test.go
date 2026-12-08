//go:build integration

package redirect

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestCollisionCacheFallbackAndAnalytics(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	database, redisURL := os.Getenv("TEST_DATABASE_URL"), os.Getenv("TEST_REDIS_URL")
	if database == "" || redisURL == "" {
		pg, err := postgres.Run(ctx, "postgres:17-alpine", postgres.WithDatabase("links"),
			postgres.WithUsername("links"), postgres.WithPassword("links"), postgres.BasicWaitStrategies())
		if err != nil {
			t.Fatal(err)
		}
		testcontainers.CleanupContainer(t, pg)
		database, err = pg.ConnectionString(ctx, "sslmode=disable")
		if err != nil {
			t.Fatal(err)
		}
		container, err := testcontainers.Run(ctx, "redis:8-alpine", testcontainers.WithExposedPorts("6379/tcp"),
			testcontainers.WithWaitStrategy(wait.ForLog("Ready to accept connections")))
		if err != nil {
			t.Fatal(err)
		}
		testcontainers.CleanupContainer(t, container)
		endpoint, err := container.PortEndpoint(ctx, "6379/tcp", "redis")
		if err != nil {
			t.Fatal(err)
		}
		redisURL = endpoint
	}
	db, err := pgxpool.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := Store{DB: db}
	if err := store.Init(ctx); err != nil {
		t.Fatal(err)
	}
	options, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	options.MaxRetries = -1
	cache := redis.NewClient(options)
	defer cache.Close()
	prefix, err := Code()
	if err != nil {
		t.Fatal(err)
	}
	other := prefix[:9] + "A"
	if other == prefix {
		other = prefix[:9] + "B"
	}
	original, err := store.Create(ctx, "https://example.org/original", func() (string, error) { return prefix, nil })
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	successor, err := store.Create(ctx, "https://example.org/new", func() (string, error) {
		calls++
		if calls == 1 {
			return prefix, nil
		}
		return other, nil
	})
	if err != nil || calls != 2 || successor.Code != other {
		t.Fatalf("collision retry failed: %+v %v", successor, err)
	}
	service := New(store, cache, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	handler := service.Handler(http.NotFoundHandler())
	server := httptest.NewServer(handler)
	defer func() { server.Close(); service.Close() }()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	lookup := func() {
		t.Helper()
		response, err := client.Get(server.URL + "/r/" + prefix)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != 302 || response.Header.Get("Location") != original.Target {
			t.Fatalf("wrong redirect: %d %s", response.StatusCode, response.Header.Get("Location"))
		}
	}
	lookup()
	lookup()
	if err := cache.Close(); err != nil {
		t.Fatal(err)
	}
	lookup()
	deadline := time.Now().Add(4 * time.Second)
	for {
		link, err := store.Lookup(ctx, prefix)
		if err != nil {
			t.Fatal(err)
		}
		if link.Clicks == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(fmt.Sprintf("expected 3 clicks, got %d", link.Clicks))
		}
		time.Sleep(25 * time.Millisecond)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	for _, sample := range []string{`redirect_lookups_total{source="redis_hit"} 1`, `redirect_lookups_total{source="redis_error"} 1`, `redirect_lookups_total{source="postgres"} 2`} {
		if !strings.Contains(rec.Body.String(), sample) {
			t.Errorf("missing %s", sample)
		}
	}
}
