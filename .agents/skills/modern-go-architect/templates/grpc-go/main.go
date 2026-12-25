// Package main implementa un servidor gRPC mínimo pero de producción: health
// checking, reflection y apagado ordenado.
//
// Módulos verificados (proxy.golang.org, dic 2026):
//
//	google.golang.org/grpc v1.86.0
//	google.golang.org/protobuf v1.36.12
//
// Cuándo grpc-go en lugar de Connect: necesitas streaming bidireccional
// intensivo, interop con un ecosistema ya atado a grpc-go, o capacidades
// avanzadas (xDS, balanceo L7 propio). Para APIs unarias nuevas, Connect te da
// el mismo contrato con menos infraestructura (ver connect-rpc/main.go).
//
// Lo que este fichero demuestra y por qué importa:
//   - health checking real (health.Server) para que Kubernetes no envíe tráfico
//     a un proceso que aún no está listo;
//   - reflection: permite usar grpcurl/grpcui en desarrollo sin los .proto;
//   - GracefulStop con deadline: deja terminar los RPC en vuelo, con red de
//     seguridad por si alguno no suelta.
//
// Verificado con Go 1.27.5: go build + go vet + golangci-lint (0 issues).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// ListenConfig.Listen acepta context (noctx): si la señal llega durante el
	// arranque, el listen se cancela en vez de bloquear.
	// Escuchar en todas las interfaces es lo correcto en un contenedor: el
	// aislamiento lo da la red del pod, no el bind (gosec G102 deliberado).
	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", ":9090") //nolint:gosec // G102: bind deliberado en contenedor
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	// Sin opciones de credenciales, este servidor es texto plano: en producción
	// añade grpc.Creds(credentials.NewTLS(...)) o termina TLS en el mesh/proxy.
	srv := grpc.NewServer()

	hs := health.NewServer()
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(srv, hs)
	reflection.Register(srv) // quitar en producción si no quieres exponer el esquema

	// Aquí registrarías tus servicios con pb.RegisterXServiceServer(srv, impl).

	serveErr := make(chan error, 1)
	go func() {
		log.Info("grpc escuchando", "addr", ":9090")
		if err := srv.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			serveErr <- fmt.Errorf("serve: %w", err)
			return
		}
		serveErr <- nil
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		log.Info("señal recibida, drenando RPC en vuelo")
	}

	// GracefulStop bloquea hasta que no queda ningún RPC: si uno se cuelga,
	// el pod se queda vivo hasta que lo mate el orquestador. Deadline explícito.
	done := make(chan struct{})
	go func() {
		hs.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
		srv.GracefulStop()
		close(done)
	}()

	select {
	case <-done:
		log.Info("cerrado limpiamente")
	case <-time.After(20 * time.Second):
		log.Warn("GracefulStop excedió el deadline: forzando Stop")
		srv.Stop()
	}
	return nil
}
