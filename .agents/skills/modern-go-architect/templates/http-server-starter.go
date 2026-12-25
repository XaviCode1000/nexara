// http-server-starter.go — servidor HTTP de producción con stdlib moderna.
//
// Requiere Go 1.22+ para las rutas con método de ServeMux ("GET /items/{id}").
// Verificado compilando con Go 1.27.5: go build, go vet y golangci-lint v2.16.0.
//
// Qué demuestra este fichero (y por qué):
//   - timeouts explícitos en http.Server: el default de ReadTimeout/WriteTimeout
//     es 0 = sin límite, y un cliente lento puede consumir un worker para siempre;
//   - http.MaxBytesReader: corta cuerpos grandes antes de que lleguen a memoria;
//   - log/slog estructurado y cableado por context, no un logger global mutable;
//   - signal.NotifyContext + Shutdown con deadline: cierre ordenado real;
//   - Server.MaxHeaderValueCount (Go 1.27, default 500) como defensa en profundidad;
//   - middleware como http.Handler envolvente (sin framework, sin magia).
//
// Lo que NO demuestra a propósito: autenticación, TLS, métricas ni tracing.
// Para eso, ver references/security-and-supply-chain.md y
// references/testing-and-observability.md.
//
// Package main implementa un servicio HTTP de ejemplo con timeouts explícitos,
// logging estructurado y cierre ordenado, listo para servir de esqueleto.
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
// Configuración
// ---------------------------------------------------------------------------

// config se construye una sola vez al arrancar y se pasa por valor: nada de
// variables globales mutables ni init() con lectura de entorno.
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
		return 0, fmt.Errorf("nivel de log inválido %q: %w", s, err)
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
// Dominio mínimo de ejemplo
// ---------------------------------------------------------------------------

// ErrNotFound es un error centinela: los llamadores lo comparan con errors.Is
// y la capa HTTP lo traduce a un status code. Es el patrón que evita que la
// lógica de negocio importe "net/http" solo para devolver un 404.
var ErrNotFound = errors.New("recurso no encontrado")

type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Store es una interfaz pequeña, definida por el consumidor (este paquete).
// "Accept interfaces, return structs": el handler depende de lo que necesita,
// no de un repositorio de 20 métodos.
type Store interface {
	Get(ctx context.Context, id string) (Item, error)
}

type memoryStore struct {
	items map[string]Item
}

func newMemoryStore() *memoryStore {
	return &memoryStore{items: map[string]Item{
		"1": {ID: "1", Name: "teclado"},
		"2": {ID: "2", Name: "ratón"},
	}}
}

func (s *memoryStore) Get(ctx context.Context, id string) (Item, error) {
	if err := ctx.Err(); err != nil { // respeta la cancelación antes de trabajar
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

// api agrupa sus colaboradores explícitos: logger + store. Nada se obtiene de
// variables globales, así que los tests construyen su propia instancia.
type api struct {
	log     *slog.Logger
	store   Store
	maxBody int64
}

func (a *api) routes() http.Handler {
	mux := http.NewServeMux()

	// ServeMux con métodos (Go 1.22+). Evita routers de terceros para APIs
	// pequeñas; usa chi cuando necesites middleware por grupo de rutas.
	mux.HandleFunc("GET /healthz", a.handleHealth)
	mux.HandleFunc("GET /items/{id}", a.handleGetItem)
	mux.HandleFunc("POST /items", a.handleCreateItem)

	// Orden deliberado (de fuera hacia dentro):
	// recoverer -> requestLogger -> limitBody -> mux
	// El recovery va por fuera para capturar también los panics del logger;
	// el límite de cuerpo va por dentro porque no necesita ver el panic.
	return a.recoverer(a.requestLogger(a.limitBody(mux)))
}

type healthResponse struct {
	Status string `json:"status"`
}

func (a *api) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, a.log, http.StatusOK, healthResponse{Status: "ok"})
}

func (a *api) handleGetItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id") // Go 1.22+: sin parsear la URL a mano
	it, err := a.store.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, a.log, http.StatusNotFound, "no existe el item")
			return
		}
		// El detalle del error se registra, no se devuelve al cliente.
		a.log.ErrorContext(r.Context(), "get item", "err", err, "item_id", id)
		writeError(w, a.log, http.StatusInternalServerError, "error interno")
		return
	}
	writeJSON(w, a.log, http.StatusOK, it)
}

func (a *api) handleCreateItem(w http.ResponseWriter, r *http.Request) {
	var in Item
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields() // en APIs internas, mejor fallar rápido
	if err := dec.Decode(&in); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, a.log, http.StatusRequestEntityTooLarge, "cuerpo demasiado grande")
			return
		}
		writeError(w, a.log, http.StatusBadRequest, "JSON inválido")
		return
	}
	if in.Name == "" {
		writeError(w, a.log, http.StatusUnprocessableEntity, "name es obligatorio")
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

// limitBody envuelve el Body con http.MaxBytesReader. Sin esto, un POST de 2 GB
// se materializa en RAM (o en disco temporal) antes de que tu código lo vea.
// Al superar el límite, la lectura devuelve *http.MaxBytesError y el handler
// puede responder 413 en lugar de 400.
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
		// Las goroutines hijas heredan el logger ya enriquecido.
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
			// http.ErrAbortHandler es una señal de aborto deliberada: se propaga.
			if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(rec)
			}
			loggerFrom(ctx, a.log).ErrorContext(ctx, "panic recuperado", "panic", rec)
			writeError(w, a.log, http.StatusInternalServerError, "error interno")
		}()
		next.ServeHTTP(w, r)
	})
}

// statusRecorder captura el status para el log de acceso.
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
// Respuestas
// ---------------------------------------------------------------------------

type errorResponse struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, log *slog.Logger, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// Si Headers ya se enviaron, no hay forma de cambiar el status:
		// solo queda registrarlo.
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
		// Fatal con stderr directo: main aún no tiene logger configurado.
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
	slog.SetDefault(log) // útil para librerías que usan slog.Default()

	// NotifyContext: el contexto se cancela con SIGINT/SIGTERM. Es el patrón
	// correcto frente a signal.Notify + canal manual (evita fugas y carreras).
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	a := &api{log: log, store: newMemoryStore(), maxBody: cfg.MaxBodyBytes}

	srv := &http.Server{
		Addr:    cfg.Addr,
		Handler: a.routes(),
		// Sin ReadHeaderTimeout, Slowloris es trivial: el atacante abre
		// conexiones y envía cabeceras byte a byte.
		ReadHeaderTimeout: cfg.ReadTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    1 << 20,
		// Go 1.27: límite de valores por cabecera (default 500). Bajarlo es
		// defensa en profundidad frente a cabeceras fragmentadas maliciosas.
		MaxHeaderValueCount: 200,
		ErrorLog:            slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("servidor escuchando", "addr", cfg.Addr)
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
		log.Info("señal recibida, cerrando")
	}

	// Shutdown espera a las peticiones en vuelo. Con un deadline propio:
	// si un handler se cuelga, no bloqueamos el pod hasta que lo mate el orquestador.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	log.Info("cerrado limpiamente")
	return nil
}
