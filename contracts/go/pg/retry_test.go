package pg

import (
	"context"
	"testing"
	"time"

	"contracts/internal/simgps"

	"github.com/jackc/pgx/v5/pgconn"
)

// A server in another language still reports a missing partition as a check violation with no constraint name.
func TestMissingPartitionDoesNotReadTheMessage(t *testing.T) {
	localised := &pgconn.PgError{Code: "23514", Message: "no se encontró una partición de la relación «record» para la fila"}
	if !missingPartition(localised) || permanent(localised) {
		t.Fatal("a missing partition reported in another language must stay pending")
	}
	rejected := &pgconn.PgError{Code: "23514", ConstraintName: "record_arrival_check", Message: "new row violates check constraint"}
	if missingPartition(rejected) || !permanent(rejected) {
		t.Fatal("a rejected check constraint is impossible data, not a missing partition")
	}
}

// A packet without partition backs off instead of retrying every 30 s forever, and a decoded packet is never sent back.
func TestMissingPartitionBacksOff(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	old := now().AddDate(0, 0, -60)
	if _, err := e.adm.Exec(ctx, `drop table security.record_`+old.Format("2006_01")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.partitions(t) })
	g := &simgps.GPS{Addr: e.addr, IMEI: imei1}
	send(t, g, simgps.Packet(simgps.Record(old, 450)))
	e.drain(t)
	due := func() (int, float64) {
		t.Helper()
		var count int
		var seconds float64
		if err := e.adm.QueryRow(ctx, `select retry_count, extract(epoch from (retry_at - now())) from security.raw_packet where retry_at is not null`).Scan(&count, &seconds); err != nil {
			t.Fatal(err)
		}
		return count, seconds
	}
	if count, secs := due(); count != 1 || secs < 25 || secs > 35 {
		t.Fatalf("first pause = %d attempts, %.0f s; want 1 attempt, 30 s", count, secs)
	}
	_, _ = e.adm.Exec(ctx, `update security.raw_packet set retry_at = now() - interval '1 second' where retry_at is not null`)
	e.drain(t)
	if count, secs := due(); count != 2 || secs < 55 || secs > 65 {
		t.Fatalf("second pause = %d attempts, %.0f s; want 2 attempts, 60 s", count, secs)
	}
	_, _ = e.adm.Exec(ctx, `update security.raw_packet set retry_count = 99, retry_at = now() - interval '1 second' where retry_at is not null`)
	e.drain(t)
	if count, secs := due(); count != 100 || secs < 3590 || secs > 3605 {
		t.Fatalf("pause after many attempts = %d attempts, %.0f s; want it capped at one hour", count, secs)
	}
	if e.count(t, `select count(*) from pg_indexes where schemaname = 'security' and indexname = 'raw_packet_retry_at_idx'`) != 1 {
		t.Fatal("deferred packets have no index for retry_at")
	}
	// The retry update must not send an already decoded packet back to pending.
	tx, err := e.adm.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int64
	var at time.Time
	if err := tx.QueryRow(ctx, `update security.raw_packet set decoded_at = now() where retry_at is not null returning id, received_at`).Scan(&id, &at); err != nil {
		t.Fatal(err)
	}
	if rows, err := retryLater(ctx, tx, id, at, "late"); err != nil || rows != 0 {
		t.Fatalf("a decoded packet was touched: %d rows, %v", rows, err)
	}
}
