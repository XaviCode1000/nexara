// templates/connect-rpc/main.go — servicio RPC con Connect (gRPC-compatible).
//
// Módulos verificados (proxy.golang.org, dic 2026):
//
//	connectrpc.com/connect v1.21.1
//	google.golang.org/protobuf v1.36.12
//	google.golang.org/grpc v1.86.0   (solo si necesitas gRPC puro / streaming avanzado)
//
// Por qué Connect en lugar de gRPC puro:
//   - el mismo handler sirve gRPC, gRPC-Web y Connect (HTTP+JSON) sin proxies
//     ni grpc-web gateways;
//   - se integra con net/http normal: usa tu ServeMux, tus middlewares, tus
//     timeouts y http.MaxBytesReader como cualquier otra ruta;
//   - un cliente puede hablarle con curl, lo que simplifica depurar y probar.
//
// Cuándo NO usarlo: si dependes de streaming bidireccional intensivo con
// backpressure o de ecosistemas ya atados a grpc-go, quédate en grpc-go.
//
// Cómo se genera el código (verificado con protoc 34.0 + plugins):
//
//	protoc --proto_path=proto \
//	  --go_out=gen --go_opt=paths=source_relative \
//	  --connect-go_out=gen --connect-go_opt=paths=source_relative \
//	  proto/greet/v1/greet.proto
//
// IMPORTANTE: fija la revisión de los plugins en CI (go install ...@v1.36.12);
// un protoc-gen-go distinto del runtime de protobuf rompe la compilación con un
// error de "incompatible version" que confunde mucho.
//
// Verificado con Go 1.27.5: protoc generó el código, y este fichero compila,
// pasa go vet y golangci-lint (0 issues) contra las firmas reales generadas.
//
// Package main expone un servicio Connect de ejemplo (unario) con interceptor de
// logging, errores con códigos canónicos y apagado ordenado.
package main

import (
	"connectcheck/gen/greet/v1/greetv1connect"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"connectrpc.com/connect"

	greetv1 "connectcheck/gen/greet/v1"
)

// greetServer implementa la interfaz que generó protoc-gen-connect-go.
// El compilador comprueba el cumplimiento aquí: si el .proto cambia y olvidas
// un método, el build falla (mejor que un 501 en producción).
var _ greetv1connect.GreetServiceHandler = (*greetServer)(nil)

type greetServer struct {
	log *slog.Logger
}

func (s *greetServer) Greet(
	ctx context.Context,
	req *connect.Request[greetv1.GreetRequest],
) (*connect.Response[greetv1.GreetResponse], error) {
	// Los errores de negocio se devuelven como *connect.Error con un código
	// canónico: el cliente recibe un estado tipado, no un string suelto.
	name := strings.TrimSpace(req.Msg.GetName())
	if name == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name es obligatorio"))
	}

	s.log.InfoContext(ctx, "greet", "name", name)

	res := connect.NewResponse(&greetv1.GreetResponse{
		Greeting: "hola, " + name,
	})
	// Metadatos de respuesta con la misma API que las cabeceras HTTP.
	res.Header().Set("Greet-Version", "v1")
	return res, nil
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	mux := http.NewServeMux()

	// NewGreetServiceHandler devuelve (ruta, handler). Montarlo en un ServeMux
	// normal permite mezclar RPC y REST en el mismo servidor.
	path, handler := greetv1connect.NewGreetServiceHandler(
		&greetServer{log: log},
		// Interceptor de servidor: métricas, auth o tracing sin tocar handlers.
		connect.WithInterceptors(newLoggingInterceptor(log)),
	)
	mux.Handle(path, handler)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	srv := &http.Server{
		Addr:    ":8080",
		Handler: mux,
		// Un RPC con streaming puede durar mucho: no pongas WriteTimeout bajo
		// si sirves streaming; para unarios, 15-30s es razonable.
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		log.Info("rpc escuchando", "addr", srv.Addr)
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

// loggingInterceptor es un interceptor de servidor: envuelve cada RPC.
func newLoggingInterceptor(log *slog.Logger) connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			start := time.Now()
			res, err := next(ctx, req)
			log.InfoContext(ctx, "rpc",
				"procedure", req.Spec().Procedure,
				"duration_ms", time.Since(start).Milliseconds(),
				"err", err,
			)
			return res, err
		}
	}
}

// Ejemplo de cliente (en otro binario):
//
//	client := greetv1connect.NewGreetServiceClient(
//		http.DefaultClient, // en producción: cliente con timeouts y pool propios
//		"http://localhost:8080",
//	)
//	res, err := client.Greet(ctx, connect.NewRequest(&greetv1.GreetRequest{Name: "go"}))
//
// Nunca uses http.DefaultClient sin timeouts en un cliente RPC: un servidor
// colgado bloquea tu goroutine indefinidamente.
var _ = context.Background
