package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"contracts"
	"contracts/pg"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Production ingestion values (DL-35, H1-06, H1-07): frame cap, save bound
// before going silent, idle close, IMEI handshake deadline, and connection
// caps (total and per IP).
const (
	ingestMaxFrame    = 1300
	ingestSaveFor     = 5 * time.Second
	ingestIdle        = 360 * time.Second
	ingestImeiTimeout = 10 * time.Second
	ingestDrain       = 5 * time.Second
	ingestMaxConns    = 1000
	ingestMaxPerIP    = 100
)

const maxPerIPEnv = "GPS_MAX_PER_IP"

func envInt(lookup func(string) (string, bool), name string, def int) (int, error) {
	v, ok := lookup(name)
	if !ok || v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("invalid %s: want a positive integer", name)
	}
	return n, nil
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now().UTC() }

// ingest serves GPS devices until SIGINT/SIGTERM: it stops accepting, lets
// in-flight saves finish (drain), then closes the live connections. Records
// are ACKed only after SavePacket commits (CC-8), so acknowledged=saved
// holds even under kill -9.
func ingest(lookup func(string) (string, bool), stdout, stderr io.Writer) error {
	dsn, _ := lookup("GPS_DB_INGEST")
	addr, _ := lookup("GPS_TCP_ADDR")
	maxPerIP, err := envInt(lookup, maxPerIPEnv, ingestMaxPerIP)
	if err != nil {
		return err
	}

	pool, err := openPool(dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	store := pg.Store{Pool: pool}

	password := poolPassword(dsn)
	logEvent := func(kind, detail string) {
		detail = scrub(detail, dsn, password)
		_, _ = fmt.Fprintf(stderr, "event kind=%s detail=%s\n", kind, detail)
	}
	tr := newTracker(
		func(imei string) { logEvent("takeover", imei) },
		func(imei string) { logEvent("possible_clone", imei) },
	)
	ing := contracts.Ingest{
		Devices: store, Raw: store, Clock: realClock{},
		MaxFrame: ingestMaxFrame, SaveFor: ingestSaveFor, Idle: ingestIdle, ImeiTimeout: ingestImeiTimeout,
		Limits:  contracts.NewConnectionLimits(ingestMaxConns, maxPerIP),
		OnEvent: logEvent,
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, errors.New(scrub(err.Error(), dsn, poolPassword(dsn))))
	}
	// The handler goes in before the ready line is printed: whoever reads it and
	// sends SIGTERM right away must get the clean drain, not the default kill.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	_, _ = fmt.Fprintf(stdout, "ingest listening on %s\n", ln.Addr().String())
	return serveIngest(ctx, ln, ing, tr, ingestDrain)
}

func poolPassword(dsn string) string {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return ""
	}
	return cfg.Password
}

func openPool(dsn string) (*pgxpool.Pool, error) {
	// Bounded startup: an unreachable database must fail fast, not hang.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, errors.New(scrub(err.Error(), dsn, poolPassword(dsn)))
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, errors.New(scrub(err.Error(), dsn, poolPassword(dsn)))
	}
	return pool, nil
}

// serveIngest accepts connections until ctx is done or the listener fails,
// then drains: in-flight saves finish within drain, after which the live
// connections are closed so their handlers exit. Partial frames stay at the
// device (it resends); nothing is ACKed unless it was saved.
func serveIngest(ctx context.Context, ln net.Listener, ing contracts.Ingest, tr *tracker, drain time.Duration) error {
	var wg sync.WaitGroup
	acceptErr := make(chan error, 1)
	acceptDone := make(chan struct{})
	go func() {
		defer close(acceptDone)
		for {
			c, err := ln.Accept()
			if err != nil {
				acceptErr <- err
				return
			}
			ip := contracts.RemoteIP(c.RemoteAddr())
			if ing.Limits != nil && !ing.Limits.Acquire(ip) {
				_ = c.Close()
				continue
			}
			wg.Add(1)
			go handleAccepted(&wg, ing, tr, c, ip)
		}
	}()

	select {
	case <-ctx.Done():
	case err := <-acceptErr:
		if !errors.Is(err, net.ErrClosed) {
			_ = ln.Close()
			<-acceptDone
			tr.closeAll()
			wg.Wait()
			return err
		}
	}
	_ = ln.Close() // stop accepting; no new saves start
	<-acceptDone   // no new wg.Add beyond this point

	drained := make(chan struct{})
	go func() {
		wg.Wait()
		close(drained)
	}()
	select {
	case <-drained:
	case <-time.After(drain):
		tr.closeAll()
		<-drained
	}
	return nil
}

// handleAccepted serves one accepted connection and frees its cap slot.
// Background on purpose: cancelling ctx must not abort a save that is already
// in flight during the drain window.
func handleAccepted(wg *sync.WaitGroup, ing contracts.Ingest, tr *tracker, c net.Conn, ip string) {
	defer wg.Done()
	if ing.Limits != nil {
		defer ing.Limits.Release(ip)
	}
	ing.Handle(context.Background(), tr.wrap(c))
}
