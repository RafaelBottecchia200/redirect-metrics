package redirect

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
)

var shortCode = regexp.MustCompile(`^[A-Za-z0-9_-]{10}$`)

type Service struct {
	store    Store
	redis    *redis.Client
	log      *slog.Logger
	events   chan string
	done     chan struct{}
	registry *prometheus.Registry
	reads    *prometheus.CounterVec
	counting *prometheus.CounterVec
	latency  prometheus.Histogram
	generate func() (string, error)
}

func New(store Store, cache *redis.Client, logger *slog.Logger) *Service {
	s := &Service{store: store, redis: cache, log: logger, events: make(chan string, 8192), done: make(chan struct{}),
		registry: prometheus.NewRegistry(), generate: Code}
	s.reads = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "redirect_lookups_total", Help: "Redirect lookups by source"}, []string{"source"})
	s.counting = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "redirect_click_events_total", Help: "Click events by outcome"}, []string{"outcome"})
	s.latency = prometheus.NewHistogram(prometheus.HistogramOpts{Name: "redirect_duration_seconds", Help: "Redirect handler latency",
		Buckets: []float64{.0001, .00025, .0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2}})
	s.registry.MustRegister(s.reads, s.counting, s.latency)
	go s.aggregate()
	return s
}

// Close is called after HTTP shutdown stops all producers.
func (s *Service) Close() { close(s.events); <-s.done }

func (s *Service) aggregate() {
	defer close(s.done)
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	counts := make(map[string]int64)
	var pending int64
	flush := func() {
		if pending == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := s.store.Flush(ctx, counts); err != nil {
			outcome := "write_unconfirmed"
			s.counting.WithLabelValues(outcome).Add(float64(pending))
			s.log.Warn("analytics batch unconfirmed", "count", pending, "error", err)
		} else {
			s.counting.WithLabelValues("persisted").Add(float64(pending))
		}
		clear(counts)
		pending = 0
	}
	for {
		select {
		case code, ok := <-s.events:
			if !ok {
				flush()
				return
			}
			counts[code]++
			pending++
			if pending >= 512 {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (s *Service) Handler(static http.Handler) http.Handler {
	router := http.NewServeMux()
	router.Handle("GET /", static)
	router.HandleFunc("GET /r/{code}", s.redirect)
	router.HandleFunc("POST /api/links", s.create)
	router.HandleFunc("GET /api/links", s.recent)
	router.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if err := s.store.DB.Ping(r.Context()); err != nil {
			http.Error(w, "database unavailable", 503)
			return
		}
		w.WriteHeader(204)
	})
	router.Handle("GET /metrics", promhttp.HandlerFor(s.registry, promhttp.HandlerOpts{}))
	return router
}

func (s *Service) find(ctx context.Context, code string) (string, error) {
	if s.redis != nil {
		cacheContext, cancel := context.WithTimeout(ctx, 12*time.Millisecond)
		target, err := s.redis.Get(cacheContext, "redirect:"+code).Result()
		cancel()
		if err == nil {
			s.reads.WithLabelValues("redis_hit").Inc()
			return target, nil
		}
		if !errors.Is(err, redis.Nil) {
			s.reads.WithLabelValues("redis_error").Inc()
		}
	}
	s.reads.WithLabelValues("postgres").Inc()
	link, err := s.store.Lookup(ctx, code)
	if err == nil && s.redis != nil {
		cacheContext, cancel := context.WithTimeout(ctx, 12*time.Millisecond)
		defer cancel()
		if err := s.redis.Set(cacheContext, "redirect:"+code, link.Target, 2*time.Minute).Err(); err != nil {
			s.reads.WithLabelValues("redis_write_error").Inc()
		}
	}
	return link.Target, err
}

func (s *Service) redirect(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	defer func() { s.latency.Observe(time.Since(start).Seconds()) }()
	code := r.PathValue("code")
	if !shortCode.MatchString(code) {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 500*time.Millisecond)
	defer cancel()
	target, err := s.find(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "redirect temporarily unavailable", 503)
		return
	}
	if r.Method == http.MethodGet {
		select {
		case s.events <- code:
		default:
			s.counting.WithLabelValues("queue_full").Inc()
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target, http.StatusFound)
}

func jsonResponse(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	var request struct {
		Target string `json:"target"`
	}
	if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
		jsonResponse(w, 400, map[string]string{"error": "invalid request"})
		return
	}
	target, err := ValidateTarget(request.Target)
	if err != nil {
		jsonResponse(w, 400, map[string]string{"error": err.Error()})
		return
	}
	link, err := s.store.Create(r.Context(), target, s.generate)
	if err != nil {
		s.log.Warn("link creation failed", "error", err)
		http.Error(w, "link creation unavailable", 503)
		return
	}
	s.log.Info("link created", "code", link.Code)
	jsonResponse(w, 201, link)
}

func (s *Service) recent(w http.ResponseWriter, r *http.Request) {
	links, err := s.store.Recent(r.Context())
	if err != nil {
		http.Error(w, "analytics unavailable", 503)
		return
	}
	jsonResponse(w, 200, links)
}
