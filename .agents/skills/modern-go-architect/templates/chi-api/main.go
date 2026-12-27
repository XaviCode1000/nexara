//go:build ignore

// templates/chi-api/main.go — REST API with chi, no magic.
//
// Verified modules (proxy.golang.org, Dec 2026):
//
//	github.com/go-chi/chi/v5 v5.5.0
//
// When to choose chi over plain net/http: when you need middleware per
// route group (r.Route + r.Group), mounted sub-routers and URL templates
// with parameters, without the weight of a full framework. If your API has fewer
// than ~10 routes, Go 1.22+'s ServeMux is enough and saves an external library.
//
// Why NOT Gin/Echo here: see references/web-frameworks.md (decision matrix).
//
// Verified with Go 1.27.5: go build + go vet + golangci-lint (0 issues).
//
// Package main exposes a sample REST API over chi with per-subtree
// middleware, bounded pagination and orderly shutdown.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type Server struct {
	log *slog.Logger
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	s := &Server{log: log}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	srv := &http.Server{
		Addr:              ":8080",
		Handler:           s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func (s *Server) routes() http.Handler {
	r := chi.NewRouter()

	// Order matters: RequestID first generates the id the others will use,
	// Recoverer wraps everything so a panic does not bring down the process.
	// DO NOT use middleware.RealIP: it is deprecated in chi v5.5.0 for an IP
	// spoofing vulnerability (GHSA-3fxj-6jh8-hvhx and related). It rewrites
	// r.RemoteAddr only if your service is behind your own proxy and you validate
	// the header against the trusted proxy list.
	r.Use(middleware.RequestID)
	r.Use(s.logMiddleware)                      // replaces middleware.Logger (uses slog)
	r.Use(middleware.Recoverer)                 // catches panics and responds 500
	r.Use(middleware.Timeout(10 * time.Second)) // cancels the handler's ctx
	r.Use(middleware.AllowContentType("application/json"))

	r.Get("/healthz", s.handleHealth)
	r.Get("/readyz", s.handleHealth)

	// Prefix versioning: /api/v1. Mounting sub-routers per resource keeps
	// route files readable as the service grows.
	r.Route("/api/v1", func(r chi.Router) {
		r.Route("/items", func(r chi.Router) {
			r.Get("/", s.handleListItems)
			r.Post("/", s.handleCreateItem)
			r.Route("/{itemID}", func(r chi.Router) {
				// Middleware only for this subtree: loads the resource once
				// instead of repeating the query in every handler.
				r.Use(s.loadItemCtx)
				r.Get("/", s.handleGetItem)
				r.Delete("/", s.handleDeleteItem)
			})
		})
	})

	// Consistent 404/405 in JSON: r.NotFound / r.MethodNotAllowed.
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "route not found")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	})

	return r
}

// --- Domain -----------------------------------------------------------------

var ErrNotFound = errors.New("item not found")

type Item struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// itemCtxKey is its own type: avoids collisions with keys from other packages.
type itemCtxKey struct{}

func (s *Server) loadItemCtx(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "itemID"), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "invalid itemID")
			return
		}
		// A sample shortcut: here s.store.Get(r.Context(), id) would go.
		item := Item{ID: id, Name: "item-" + strconv.FormatInt(id, 10)}
		ctx := context.WithValue(r.Context(), itemCtxKey{}, item)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func itemFrom(ctx context.Context) (Item, bool) {
	it, ok := ctx.Value(itemCtxKey{}).(Item)
	return it, ok
}

// --- Handlers ----------------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, s.log, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleListItems(w http.ResponseWriter, r *http.Request) {
	// Pagination with hard limits: never accept limit/offset without a cap.
	limit := intParam(r, "limit", 20, 1, 100)
	offset := intParam(r, "offset", 0, 0, 10_000)
	writeJSON(w, s.log, http.StatusOK, map[string]any{
		"items":  []Item{},
		"limit":  limit,
		"offset": offset,
	})
}

func (s *Server) handleGetItem(w http.ResponseWriter, r *http.Request) {
	it, ok := itemFrom(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "item missing from context")
		return
	}
	writeJSON(w, s.log, http.StatusOK, it)
}

func (s *Server) handleCreateItem(w http.ResponseWriter, r *http.Request) {
	var in Item
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if in.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "name is required")
		return
	}
	in.ID = time.Now().UnixNano()
	writeJSON(w, s.log, http.StatusCreated, in)
}

func (s *Server) handleDeleteItem(w http.ResponseWriter, r *http.Request) {
	it, ok := itemFrom(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "item missing from context")
		return
	}
	s.log.InfoContext(r.Context(), "item deleted", "item_id", it.ID)
	w.WriteHeader(http.StatusNoContent)
}

// --- Middleware + helpers ----------------------------------------------------

func (s *Server) logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		// The logger travels in the context: handlers do not receive an extra logger.
		log := s.log.With(
			"request_id", middleware.GetReqID(ctx),
			"method", r.Method,
			"path", r.URL.Path,
			"remote_addr", r.RemoteAddr,
		)
		defer func() {
			log.InfoContext(ctx, "http request",
				"status", ww.Status(),
				"bytes", ww.BytesWritten(),
				"duration_ms", time.Since(start).Milliseconds(),
			)
		}()
		next.ServeHTTP(ww, r.WithContext(withLogger(ctx, log)))
	})
}

type loggerKey struct{}

func withLogger(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, l)
}

func intParam(r *http.Request, name string, def, minV, maxV int) int {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return min(max(v, minV), maxV) // built-in min/max since Go 1.21
}

func writeJSON(w http.ResponseWriter, log *slog.Logger, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Error("encode", "err", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// If encode fails, the headers were already sent: there is no status to
	// change. The error is discarded on purpose, but explicitly and
	// with a written reason (not a silent `_ =`).
	if err := json.NewEncoder(w).Encode(map[string]string{"error": msg}); err != nil {
		return
	}
}
