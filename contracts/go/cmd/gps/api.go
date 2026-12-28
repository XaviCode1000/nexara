package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	authapi "contracts/api"
)

// api runs the HTTP interface (H1-12). It listens on GPS_HTTP_ADDR and rejects
// unsafe requests whose Origin is not GPS_ORIGIN.
func api(lookup func(string) (string, bool), stdout, stderr io.Writer) error {
	dsn, _ := lookup("GPS_DB_API")
	addr, _ := lookup("GPS_HTTP_ADDR")
	origin, _ := lookup("GPS_ORIGIN")
	pool, err := openPool(dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	password := poolPassword(dsn)
	log := func(kind, detail string) {
		_, _ = fmt.Fprintf(stderr, "event kind=%s detail=%s\n", kind, scrub(detail, dsn, password))
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, errors.New(scrub(err.Error(), dsn, password)))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := &http.Server{
		Handler:           authapi.New(pool, origin, realClock{}.Now, log).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	_, _ = fmt.Fprintf(stdout, "api listening on %s\n", ln.Addr().String())
	errs := make(chan error, 1)
	go func() { errs <- server.Serve(ln) }()
	select {
	case <-ctx.Done():
	case err := <-errs:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return server.Shutdown(shutdown)
}
