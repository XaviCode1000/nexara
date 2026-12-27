//go:build ignore

// Package main implements a minimal but production-grade gRPC server: health
// checking, reflection and orderly shutdown.
//
// Verified modules (proxy.golang.org, Dec 2026):
//
//	google.golang.org/grpc v1.86.0
//	google.golang.org/protobuf v1.36.12
//
// When grpc-go instead of Connect: you need intensive bidirectional streaming,
// interop with an ecosystem already tied to grpc-go, or advanced capabilities
// (xDS, own L7 balancing). For new unary APIs, Connect gives you
// the same contract with less infrastructure (see connect-rpc/main.go).
//
// What this file demonstrates and why it matters:
//   - real health checking (health.Server) so Kubernetes does not send traffic
//     to a process that is not ready yet;
//   - reflection: lets you use grpcurl/grpcui in development without the .proto files;
//   - GracefulStop with a deadline: lets in-flight RPCs finish, with a safety net
//     in case one does not let go.
//
// Verified with Go 1.27.5: go build + go vet + golangci-lint (0 issues).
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

	// ListenConfig.Listen accepts a context (noctx): if the signal arrives during
	// startup, the listen is canceled instead of blocking.
	// Listening on all interfaces is correct in a container: isolation comes from
	// the pod network, not the bind (deliberate gosec G102).
	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", ":9090") //nolint:gosec // G102: deliberate bind in container
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	// Without credential options, this server is plaintext: in production
	// add grpc.Creds(credentials.NewTLS(...)) or terminate TLS in the mesh/proxy.
	srv := grpc.NewServer()

	hs := health.NewServer()
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(srv, hs)
	reflection.Register(srv) // remove in production if you do not want to expose the schema

	// Here you would register your services with pb.RegisterXServiceServer(srv, impl).

	serveErr := make(chan error, 1)
	go func() {
		log.Info("grpc listening", "addr", ":9090")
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
		log.Info("signal received, draining in-flight RPCs")
	}

	// GracefulStop blocks until no RPC remains: if one hangs,
	// the pod stays alive until the orchestrator kills it. Explicit deadline.
	done := make(chan struct{})
	go func() {
		hs.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
		srv.GracefulStop()
		close(done)
	}()

	select {
	case <-done:
		log.Info("closed cleanly")
	case <-time.After(20 * time.Second):
		log.Warn("GracefulStop exceeded the deadline: forcing Stop")
		srv.Stop()
	}
	return nil
}
