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
)

// Rules processing (H1-11): runs Rule.Step and Replay per sensor and in order,
// saving state, incidents and notices as app_ingest. Tick ("no data") belongs
// to the pilot.
const (
	rulesIdleWait = 2 * time.Second
	rulesDBWait   = 5 * time.Second
)

// rules runs until SIGINT/SIGTERM. Each (rule, sensor) pass commits its state,
// cursor, incidents and notices in one transaction, so a kill or restart
// midway neither loses nor repeats a notice.
func rules(lookup func(string) (string, bool), stdout, stderr io.Writer) error {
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
	return rulesLoop(ctx, pg.Store{Pool: pool}, realClock{}, rulesIdleWait, rulesDBWait, log, stdout)
}

func rulesLoop(ctx context.Context, store pg.Store, clock contracts.Clock, idle, dbWait time.Duration, log func(kind, detail string), stdout io.Writer) error {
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
	for {
		if ctx.Err() != nil {
			return nil
		}
		results, err := store.RunRulesOnce(ctx, clock.Now().UTC())
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log("rules_error", err.Error())
			if !pause(dbWait) {
				return nil
			}
			continue
		}
		if len(results) == 0 {
			if !pause(idle) {
				return nil
			}
			continue
		}
		for _, r := range results {
			_, _ = fmt.Fprintf(stdout, "rules rule=%d sensor=%d readings=%d notices=%d\n",
				r.RuleID, r.SensorID, r.Readings, r.Notices)
		}
	}
}
