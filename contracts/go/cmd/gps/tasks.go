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

	"github.com/jackc/pgx/v5/pgxpool"
)

// Daily maintenance (H1-08, DL-38): one pass at startup and then every 24 h;
// alarm when fewer than 40 days of partitions remain or a month cannot be
// retired.
const (
	tasksInterval       = 24 * time.Hour
	tasksMinHorizonDays = 40
)

// tasks runs until SIGINT/SIGTERM: security.ensure_partitions and
// security.retire_raw as app_tasks. A failing pass is logged and the loop
// waits for the next one.
func tasks(lookup func(string) (string, bool), stdout, stderr io.Writer) error {
	dsn, _ := lookup("GPS_DB_TASKS")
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
	return tasksLoop(ctx, pool, realClock{}, tasksInterval, log, stdout)
}

func tasksLoop(ctx context.Context, pool *pgxpool.Pool, clock contracts.Clock, interval time.Duration, log func(kind, detail string), stdout io.Writer) error {
	run := func() {
		now := clock.Now().UTC()
		created, retired, err := tasksOnce(ctx, pool, now, log)
		if err != nil {
			log("tasks_error", err.Error())
			return
		}
		_, _ = fmt.Fprintf(stdout, "tasks day=%s created=%d retired=%d\n", now.Format("2006-01-02"), created, retired)
	}
	run()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			run()
		}
	}
}

// tasksOnce runs one maintenance pass for the UTC date of now: alarm on a
// short partition horizon, create missing partitions, retire expired raw
// months and alarm on every month that cannot be retired.
func tasksOnce(ctx context.Context, pool *pgxpool.Pool, now time.Time, log func(kind, detail string)) (int, int, error) {
	days, ok, err := partitionHorizonDays(ctx, pool, now)
	if err != nil {
		return 0, 0, err
	}
	if !ok || days < tasksMinHorizonDays {
		log("tasks_short_partitions", fmt.Sprintf("days=%d want=%d", days, tasksMinHorizonDays))
	}
	day := now.UTC().Format("2006-01-02")
	var dbDay string
	if err := pool.QueryRow(ctx, `select (now() at time zone 'UTC')::date::text`).Scan(&dbDay); err != nil {
		return 0, 0, err
	}
	created := 0
	// Cover the database's UTC date too: a clock ahead of it must not leave
	// the months between the previous coverage and the skewed month missing.
	for _, d := range []string{day, dbDay} {
		var n int
		if err := pool.QueryRow(ctx, `select security.ensure_partitions($1::date)`, d).Scan(&n); err != nil {
			return 0, 0, err
		}
		created += n
	}
	retired, err := retireExpired(ctx, pool, day, log)
	if err != nil {
		return 0, 0, err
	}
	return created, retired, nil
}

// retireExpired drops the expired raw months that hold no pending or errored
// packets and logs a visible error for every month that cannot be retired.
func retireExpired(ctx context.Context, pool *pgxpool.Pool, day string, log func(kind, detail string)) (int, error) {
	// The retirement date never runs ahead of the database's UTC date: a
	// forward clock skew must not shorten the 90-day raw retention.
	rows, err := pool.Query(ctx, `select partition, pending, with_error, retired
		from security.retire_raw(least($1::date, (now() at time zone 'UTC')::date))`, day)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	retired := 0
	for rows.Next() {
		var partition string
		var pending, withError int64
		var dropped bool
		if err := rows.Scan(&partition, &pending, &withError, &dropped); err != nil {
			return 0, err
		}
		if !dropped {
			log("tasks_retire_blocked", fmt.Sprintf("partition=%s pending=%d with_error=%d", partition, pending, withError))
			continue
		}
		retired++
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return retired, nil
}

// partitionHorizonDays returns how many days of partitions remain: the
// earliest furthest end among the partitioned tables, counted from now.
func partitionHorizonDays(ctx context.Context, pool *pgxpool.Pool, now time.Time) (int, bool, error) {
	var end *time.Time
	err := pool.QueryRow(ctx, `select min((
			select max(to_date(right(c.relname, 7), 'YYYY_MM') + interval '1 month')
			from pg_inherits i join pg_class c on c.oid = i.inhrelid where i.inhparent = t))
		from unnest(array['security.raw_packet', 'security.access_log', 'security.record',
			'public.position', 'public.reading']::regclass[]) as t`).Scan(&end)
	if err != nil || end == nil {
		return 0, false, err
	}
	return int(end.Sub(now.UTC()).Hours() / 24), true, nil
}
