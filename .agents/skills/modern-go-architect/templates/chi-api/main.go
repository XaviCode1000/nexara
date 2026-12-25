// templates/chi-api/main.go — API REST con chi, sin magia.
//
// Módulos verificados (proxy.golang.org, dic 2026):
//
//	github.com/go-chi/chi/v5 v5.5.0
//
// Cuándo elegir chi frente a net/http puro: cuando necesitas middleware por
// grupo de rutas (r.Route + r.Group), sub-routers montados y plantillas de URL
// con parámetros, sin el peso de un framework completo. Si tu API tiene menos
// de ~10 rutas, ServeMux de Go 1.22+ basta y ahorra una librería externa.
//
// Por qué NO Gin/Echo aquí: ver references/web-frameworks.md (matriz de decisión).
//
// Verificado con Go 1.27.5: go build + go vet + golangci-lint (0 issues).
//
// Package main expone una API REST de ejemplo sobre chi con middleware por
// subárbol, paginación acotada y apagado ordenado.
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

	// Orden importa: RequestID primero genera el id que usarán los demás,
	// Recoverer envuelve todo para que un panic no tumbe el proceso.
	// NO uses middleware.RealIP: está deprecado en chi v5.5.0 por vulnerabilidad
	// de suplantación de IP (GHSA-3fxj-6jh8-hvhx y relacionados). Reescribe
	// r.RemoteAddr solo si tu servicio está detrás de un proxy propio y validas
	// la cabecera contra la lista de proxies de confianza.
	r.Use(middleware.RequestID)
	r.Use(s.logMiddleware)                      // sustituye a middleware.Logger (usa slog)
	r.Use(middleware.Recoverer)                 // captura panics y responde 500
	r.Use(middleware.Timeout(10 * time.Second)) // cancela el ctx del handler
	r.Use(middleware.AllowContentType("application/json"))

	r.Get("/healthz", s.handleHealth)
	r.Get("/readyz", s.handleHealth)

	// Versionado por prefijo: /api/v1. Montar sub-routers por recurso mantiene
	// los ficheros de rutas legibles cuando el servicio crece.
	r.Route("/api/v1", func(r chi.Router) {
		r.Route("/items", func(r chi.Router) {
			r.Get("/", s.handleListItems)
			r.Post("/", s.handleCreateItem)
			r.Route("/{itemID}", func(r chi.Router) {
				// Middleware solo para este subárbol: carga el recurso una vez
				// en lugar de repetir la consulta en cada handler.
				r.Use(s.loadItemCtx)
				r.Get("/", s.handleGetItem)
				r.Delete("/", s.handleDeleteItem)
			})
		})
	})

	// 404/405 consistentes en JSON: r.NotFound / r.MethodNotAllowed.
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "ruta no encontrada")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "método no permitido")
	})

	return r
}

// --- Dominio -----------------------------------------------------------------

var ErrNotFound = errors.New("item no encontrado")

type Item struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// itemCtxKey es un tipo propio: evita colisiones con claves de otros paquetes.
type itemCtxKey struct{}

func (s *Server) loadItemCtx(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "itemID"), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "itemID inválido")
			return
		}
		// Un recorte de ejemplo: aquí iría s.store.Get(r.Context(), id).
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
	// Paginación con límites duros: nunca aceptes limit/offset sin tope.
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
		writeError(w, http.StatusInternalServerError, "item ausente del contexto")
		return
	}
	writeJSON(w, s.log, http.StatusOK, it)
}

func (s *Server) handleCreateItem(w http.ResponseWriter, r *http.Request) {
	var in Item
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if in.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "name es obligatorio")
		return
	}
	in.ID = time.Now().UnixNano()
	writeJSON(w, s.log, http.StatusCreated, in)
}

func (s *Server) handleDeleteItem(w http.ResponseWriter, r *http.Request) {
	it, ok := itemFrom(r.Context())
	if !ok {
		writeError(w, http.StatusInternalServerError, "item ausente del contexto")
		return
	}
	s.log.InfoContext(r.Context(), "item borrado", "item_id", it.ID)
	w.WriteHeader(http.StatusNoContent)
}

// --- Middleware + helpers ----------------------------------------------------

func (s *Server) logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		// El logger viaja en el context: los handlers no reciben un logger extra.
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
	return min(max(v, minV), maxV) // min/max integrados desde Go 1.21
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
	// Si el encode falla, las cabeceras ya se enviaron: no hay status que
	// cambiar. El error se descarta a propósito, pero de forma explícita y
	// con un motivo escrito (no un `_ =` silencioso).
	if err := json.NewEncoder(w).Encode(map[string]string{"error": msg}); err != nil {
		return
	}
}
