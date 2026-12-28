package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"contracts"
	"contracts/pg"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Decoding (H1-09): drains security.raw_packet through Store.ProcessNext and
// exposes the lag. While idle or while the database is down it sleeps instead
// of polling in a tight loop.
const (
	decodeIdleWait = 2 * time.Second
	decodeDBWait   = 5 * time.Second
)

// decode runs until SIGINT/SIGTERM. Each packet is decoded and saved in one
// transaction by ProcessNext, so a kill midway neither loses nor repeats.
func decode(lookup func(string) (string, bool), stdout, stderr io.Writer) error {
	dsn, _ := lookup("GPS_DB_INGEST")
	pool, err := openPool(dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	password := poolPassword(dsn)
	log := func(kind, detail string) {
		_, _ = fmt.Fprintf(stderr, "event kind=%s detail=%s\n", kind, scrub(detail, dsn, password))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return decodeLoop(ctx, pool, contracts.Codec8E{}, decodeIdleWait, decodeDBWait, log, stdout)
}

func decodeLoop(ctx context.Context, pool *pgxpool.Pool, decoder contracts.Decoder, idle, dbWait time.Duration, log func(kind, detail string), stdout io.Writer) error {
	store := pg.Store{Pool: pool}
	pause := func(d time.Duration) bool {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		}
	}
	reportLag := func() {
		pending, age, err := decodeLag(ctx, pool)
		if err != nil {
			log("decode_error", err.Error())
			return
		}
		_, _ = fmt.Fprintf(stdout, "decode_lag pending=%d oldest_age_s=%d\n", pending, int64(age/time.Second))
	}
	reportLag()
	for {
		if ctx.Err() != nil {
			return nil
		}
		found, res, err := store.ProcessNext(ctx, decoder)
		if err != nil {
			log("decode_error", err.Error())
			if !pause(dbWait) {
				return nil
			}
			continue
		}
		if found {
			_, _ = fmt.Fprintf(stdout, "decode packet new=%d duplicate=%d quarantined=%d\n", res.New, res.Duplicate, res.Quarantined)
			continue
		}
		reportLag()
		if !pause(idle) {
			return nil
		}
	}
}

// decodeLag counts pending packets (decoded_at is null) and the age in seconds
// of the oldest one, measured with the database clock.
func decodeLag(ctx context.Context, pool *pgxpool.Pool) (pending int, age time.Duration, err error) {
	var secs float64
	if err = pool.QueryRow(ctx, `select count(*)::int, coalesce(extract(epoch from now() - min(received_at)), 0)::float8
		from security.raw_packet where decoded_at is null`).Scan(&pending, &secs); err != nil {
		return 0, 0, err
	}
	return pending, time.Duration(secs * float64(time.Second)), nil
}
