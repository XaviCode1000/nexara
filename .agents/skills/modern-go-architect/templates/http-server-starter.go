//go:build ignore

// http-server-starter.go — production HTTP server with modern stdlib.
//
// Requires Go 1.22+ for ServeMux method routes ("GET /items/{id}").
// Verified by compiling with Go 1.27.5: go build, go vet and golangci-lint v2.16.0.
//
// What this file demonstrates (and why):
//   - explicit timeouts on http.Server: the default of ReadTimeout/WriteTimeout
//     is 0 = no limit, and a slow client can consume a worker forever;
//   - http.MaxBytesReader: cuts large bodies before they reach memory;
//   - structured log/slog wired through context, not a mutable global logger;
//   - signal.NotifyContext + Shutdown with deadline: real orderly shutdown;
//   - Server.MaxHeaderValueCount (Go 1.27, default 500) as defense in depth;
//   - middleware as a wrapping http.Handler (no framework, no magic).
//
// What this deliberately does NOT demonstrate: authentication, TLS, metrics or tracing.
// For that, see references/security-and-supply-chain.md and
// references/testing-and-observability.md.
//
// Package main implements a sample HTTP service with explicit timeouts,
// structured logging and orderly shutdown, ready to serve as a skeleton.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ---------------------------------------------------------------------------
// Configuration
// ---------------------------------------------------------------------------

// config is built once at startup and passed by value: no mutable global
// variables or init() reading the environment.
type config struct {
	Addr            string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
	MaxBodyBytes    int64
	LogLevel        slog.Level
	LogFormat       string // "json" | "text"
}

func loadConfig() (config, error) {
	cfg := config{
		Addr:            envOr("ADDR", ":8080"),
		ReadTimeout:     5 * time.Second,
		WriteTimeout:    15 * time.Second,
		IdleTimeout:     60 * time.Second,
		ShutdownTimeout: 20 * time.Second,
		MaxBodyBytes:    1 << 20, // 1 MiB
		LogLevel:        slog.LevelInfo,
		LogFormat:       envOr("LOG_FORMAT", "json"),
	}

	if raw := os.Getenv("READ_TIMEOUT"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return config{}, fmt.Errorf("READ_TIMEOUT: %w", err)
		}
		cfg.ReadTimeout = d
	}
	if raw := os.Getenv("LOG_LEVEL"); raw != "" {
		lvl, err := parseLevel(raw)
		if err != nil {
			return config{}, err
		}
		cfg.LogLevel = lvl
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func parseLevel(s string) (slog.Level, error) {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(strings.ToUpper(s))); err != nil {
		return 0, fmt.Errorf("invalid log level %q: %w", s, err)
	}
	return lvl, nil
}

func newLogger(cfg config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, opts))
}

// ---------------------------------------------------------------------------
// Minimal sample domain
// ---------------------------------------------------------------------------

// ErrNotFound is a sentinel error: callers compare it with errors.Is
// and the HTTP layer translates it to a status code. It is the pattern that keeps
// business logic from importing "net/http" just to return a 404.
var ErrNotFound = errors.New("resource not found")

type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Store is a small interface, defined by the consumer (this package).
// "Accept interfaces, return structs": the handler depends on what it needs,
// not on a 20-method repository.
type Store interface {
	Get(ctx context.Context, id string) (Item, error)
}

type memoryStore struct {
	items map[string]Item
}

func newMemoryStore() *memoryStore {
	return &memoryStore{items: map[string]Item{
		"1": {ID: "1", Name: "keyboard"},
		"2": {ID: "2", Name: "mouse"},
	}}
}

func (s *memoryStore) Get(ctx context.Context, id string) (Item, error) {
	if err := ctx.Err(); err != nil { // respects cancellation before working
		return Item{}, err
	}
	it, ok := s.items[id]
	if !ok {
		return Item{}, fmt.Errorf("item %q: %w", id, ErrNotFound)
	}
	return it, nil
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

// api groups its explicit collaborators: logger + store. Nothing is obtained from
// global variables, so tests build their own instance.
type api struct {
	log     *slog.Logger
	store   Store
	maxBody int64
}

func (a *api) routes() http.Handler {
	mux := http.NewServeMux()

	// ServeMux with methods (Go 1.22+). Avoids third-party routers for small
	// APIs; use chi when you need middleware per route group.
	mux.HandleFunc("GET /healthz", a.handleHealth)
	mux.HandleFunc("GET /items/{id}", a.handleGetItem)
	mux.HandleFunc("POST /items", a.handleCreateItem)

	// Deliberate order (outside in):
	// recoverer -> requestLogger -> limitBody -> mux
	// Recovery goes outside to also catch logger panics;
	// the body limit goes inside because it does not need to see the panic.
	return a.recoverer(a.requestLogger(a.limitBody(mux)))
}

type healthResponse struct {
	Status string `json:"status"`
}

func (a *api) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, a.log, http.StatusOK, healthResponse{Status: "ok"})
}

func (a *api) handleGetItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id") // Go 1.22+: without parsing the URL by hand
	it, err := a.store.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, a.log, http.StatusNotFound, "item does not exist")
			return
		}
		// The error detail is logged, not returned to the client.
		a.log.ErrorContext(r.Context(), "get item", "err", err, "item_id", id)
		writeError(w, a.log, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, a.log, http.StatusOK, it)
}

func (a *api) handleCreateItem(w http.ResponseWriter, r *http.Request) {
	var in Item
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields() // in internal APIs, better to fail fast
	if err := dec.Decode(&in); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, a.log, http.StatusRequestEntityTooLarge, "body too large")
			return
		}
		writeError(w, a.log, http.StatusBadRequest, "invalid JSON")
		return
	}
	if in.Name == "" {
		writeError(w, a.log, http.StatusUnprocessableEntity, "name is required")
		return
	}
	if in.ID == "" {
		in.ID = strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	writeJSON(w, a.log, http.StatusCreated, in)
}

// ---------------------------------------------------------------------------
// Middleware
// ---------------------------------------------------------------------------

type ctxKey int

const ctxKeyRequestID ctxKey = iota

// limitBody wraps the Body with http.MaxBytesReader. Without this, a 2 GB POST
// is materialized in RAM (or on temporary disk) before your code sees it.
// When exceeding the limit, the read returns *http.MaxBytesError and the handler
// can respond 413 instead of 400.
func (a *api) limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, a.maxBody)
		}
		next.ServeHTTP(w, r)
	})
}

func (a *api) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := r.Header.Get("X-Request-Id")
		if reqID == "" {
			reqID = strconv.FormatInt(start.UnixNano(), 10)
		}
		ctx := context.WithValue(r.Context(), ctxKeyRequestID, reqID)
		r = r.WithContext(ctx)
		// Child goroutines inherit the already-enriched logger.
		log := a.log.With("request_id", reqID, "method", r.Method, "path", r.URL.Path)
		ctx = withLogger(ctx, log)
		r = r.WithContext(ctx)

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			log.InfoContext(ctx, "http request",
				"status", rec.status,
				"bytes", rec.written,
				"duration_ms", time.Since(start).Milliseconds(),
			)
		}()
		next.ServeHTTP(rec, r)
	})
}

func (a *api) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			// http.ErrAbortHandler is a deliberate abort signal: it propagates.
			if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(rec)
			}
			loggerFrom(ctx, a.log).ErrorContext(ctx, "recovered panic", "panic", rec)
			writeError(w, a.log, http.StatusInternalServerError, "internal error")
		}()
		next.ServeHTTP(w, r)
	})
}

// statusRecorder captures the status for the access log.
type statusRecorder struct {
	http.ResponseWriter
	status  int
	written int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	n, err := r.ResponseWriter.Write(b)
	r.written += n
	return n, err
}

type loggerKey struct{}

func withLogger(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, l)
}

func loggerFrom(ctx context.Context, fallback *slog.Logger) *slog.Logger {
	if l, ok := ctx.Value(loggerKey{}).(*slog.Logger); ok {
		return l
	}
	return fallback
}

// ---------------------------------------------------------------------------
// Responses
// ---------------------------------------------------------------------------

type errorResponse struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, log *slog.Logger, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// If Headers were already sent, there is no way to change the status:
		// all that remains is to log it.
		log.Error("encode response", "err", err)
	}
}

func writeError(w http.ResponseWriter, log *slog.Logger, status int, msg string) {
	writeJSON(w, log, status, errorResponse{Error: msg})
}

// ---------------------------------------------------------------------------
// main
// ---------------------------------------------------------------------------

func main() {
	if err := run(); err != nil {
		// Fatal with stderr direct: main does not have a configured logger yet.
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	log := newLogger(cfg)
	slog.SetDefault(log) // useful for libraries that use slog.Default()

	// NotifyContext: the context is canceled with SIGINT/SIGTERM. It is the correct
	// pattern versus signal.Notify + manual channel (avoids leaks and races).
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	a := &api{log: log, store: newMemoryStore(), maxBody: cfg.MaxBodyBytes}

	srv := &http.Server{
		Addr:    cfg.Addr,
		Handler: a.routes(),
		// Without ReadHeaderTimeout, Slowloris is trivial: the attacker opens
		// connections and sends headers byte by byte.
		ReadHeaderTimeout: cfg.ReadTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    1 << 20,
		// Go 1.27: limit of values per header (default 500). Lowering it is
		// defense in depth against maliciously fragmented headers.
		MaxHeaderValueCount: 200,
		ErrorLog:            slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("server listening", "addr", cfg.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("listen: %w", err)
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Info("signal received, shutting down")
	}

	// Shutdown waits for in-flight requests. With its own deadline:
	// if a handler hangs, we do not block the pod until the orchestrator kills it.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	log.Info("closed cleanly")
	return nil
}
