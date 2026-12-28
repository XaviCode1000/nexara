package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func tasksDSN(dsn string) string { return strings.Replace(dsn, "user=postgres", "user=app_tasks", 1) }

// monthOf returns the YYYY_MM name delta months away from t (UTC).
func monthOf(t time.Time, delta int) string {
	y, m, _ := t.UTC().Date()
	return time.Date(y, m+time.Month(delta), 1, 0, 0, 0, 0, time.UTC).Format("2006_01")
}

// boundsOf returns the partition bounds of a YYYY_MM month as SQL literals.
func boundsOf(month string) (string, string) {
	start, err := time.Parse("2006_01", month)
	if err != nil {
		panic(err)
	}
	return start.Format("2006-01-02 00:00:00+00"), start.AddDate(0, 1, 0).Format("2006-01-02 00:00:00+00")
}

// monthsBetween lists the YYYY_MM months from from's month to to's month inclusive.
func monthsBetween(from, to time.Time) []string {
	var out []string
	start, err := time.Parse("2006_01", monthOf(from, 0))
	if err != nil {
		panic(err)
	}
	last := monthOf(to, 0)
	for ; start.Format("2006_01") <= last; start = start.AddDate(0, 1, 0) {
		out = append(out, start.Format("2006_01"))
	}
	return out
}

func createRawPartition(t *testing.T, dsn, month string) {
	t.Helper()
	from, to := boundsOf(month)
	execSQL(t, dsn, `set role app_owner;
		create table security.raw_packet_`+month+` partition of security.raw_packet for values from ('`+from+`') to ('`+to+`'); reset role`)
}

func partitionsOf(t *testing.T, dsn, table string) int {
	t.Helper()
	return dbValue[int](t, dsn, `select count(*)::int from pg_inherits i join pg_class c on c.oid = i.inhrelid where i.inhparent = $1::regclass`, table)
}

// runTasksProcess starts `gps tasks`, waits for its first pass summary, sends
// SIGTERM and returns the process output.
func runTasksProcess(t *testing.T, bin, dsn string) (stdout, stderr string) {
	t.Helper()
	dir := t.TempDir()
	outPath, errPath := filepath.Join(dir, "out"), filepath.Join(dir, "err")
	outF, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	errF, err := os.Create(errPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "tasks")
	cmd.Env = []string{"GPS_DB_TASKS=" + dsn}
	cmd.Stdout, cmd.Stderr = outF, errF
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(commandTimeout)
	for {
		b, _ := os.ReadFile(outPath)
		if strings.Contains(string(b), "tasks day=") {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			eb, _ := os.ReadFile(errPath)
			t.Fatalf("tasks did not log its pass within %v: stderr=%s", commandTimeout, eb)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal tasks: %v", err)
	}
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	select {
	case err := <-wait:
		if err != nil {
			t.Fatalf("tasks exit after SIGTERM: %v", err)
		}
	case <-time.After(commandTimeout):
		_ = cmd.Process.Kill()
		t.Fatal("tasks did not stop within the timeout after SIGTERM")
	}
	_ = outF.Close()
	_ = errF.Close()
	o, _ := os.ReadFile(outPath)
	e, _ := os.ReadFile(errPath)
	return string(o), string(e)
}

// TestTasks covers H1-08: the daily maintenance role and command. It runs
// against the real gps binary and scratch databases migrated from sql/migrations.
func TestTasks(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	if code, out := runMigrate(t, bin, contractsRoot(t), dsn); code != 0 {
		t.Fatalf("migrate: exit = %d, output: %s", code, out)
	}
	execSQL(t, dsn, `insert into security.device(imei) values ('356307042441013')`)

	t.Run("app_tasks cannot read telemetry, sessions or the log", func(t *testing.T) {
		ctx := context.Background()
		conn, err := pgx.Connect(ctx, tasksDSN(dsn))
		if err != nil {
			t.Fatalf("connect as app_tasks: %v", err)
		}
		defer func() { _ = conn.Close(ctx) }()
		month := monthOf(time.Now(), 0)
		for _, q := range []string{
			`select * from security.session`, `select * from security.app_user`,
			`select * from security.access_log`, `select * from security.raw_packet`,
			`select * from security.raw_packet_` + month, `select * from security.record`,
			`select * from public.position`, `select * from public.reading`,
			`select * from asset`, `select * from asset_permission`,
			`delete from security.raw_packet`, `drop table security.raw_packet_` + month,
		} {
			_, err := conn.Exec(ctx, q)
			denied := err != nil && (strings.Contains(err.Error(), "permission denied") || strings.Contains(err.Error(), "must be owner"))
			if !denied {
				t.Errorf("%s as app_tasks: err = %v, want denied", q, err)
			}
		}
		if _, err := conn.Exec(ctx, `select security.ensure_partitions('2026-12-24')`); err != nil {
			t.Errorf("app_tasks cannot run ensure_partitions: %v", err)
		}
		if _, err := conn.Exec(ctx, `select * from security.retire_raw('2026-12-24')`); err != nil {
			t.Errorf("app_tasks cannot run retire_raw: %v", err)
		}
	})

	t.Run("running it twice changes nothing", func(t *testing.T) {
		before := partitionsOf(t, dsn, "security.raw_packet")
		out, errOut := runTasksProcess(t, bin, tasksDSN(dsn))
		if !strings.Contains(out, "created=0 retired=0") || !strings.Contains(out, "tasks day=") {
			t.Errorf("first run output = %q, want created=0 retired=0", out)
		}
		if strings.Contains(errOut, "event kind=") {
			t.Errorf("first run logged events on a healthy database: %q", errOut)
		}
		afterFirst := partitionsOf(t, dsn, "security.raw_packet")
		out, errOut = runTasksProcess(t, bin, tasksDSN(dsn))
		if !strings.Contains(out, "created=0 retired=0") {
			t.Errorf("second run output = %q, want created=0 retired=0", out)
		}
		if after := partitionsOf(t, dsn, "security.raw_packet"); after != afterFirst || after != before {
			t.Errorf("second run changed partitions: before %d, after first %d, after second %d", before, afterFirst, after)
		}
		if strings.Contains(errOut, "event kind=") {
			t.Errorf("second run logged events on a healthy database: %q", errOut)
		}
	})

	t.Run("fewer than 40 days of partitions remain is a visible error", func(t *testing.T) {
		execSQL(t, dsn, `drop table if exists security.raw_packet_`+monthOf(time.Now(), 1)+
			`; drop table if exists security.raw_packet_`+monthOf(time.Now(), 2))
		_, errOut := runTasksProcess(t, bin, tasksDSN(dsn))
		if !strings.Contains(errOut, "event kind=tasks_short_partitions") {
			t.Errorf("stderr = %q, want tasks_short_partitions", errOut)
		}
		if got := dbValue[bool](t, dsn, `select to_regclass($1) is not null`, "security.raw_packet_"+monthOf(time.Now(), 2)); !got {
			t.Errorf("tasks did not recreate the missing future partition")
		}
	})

	t.Run("a month that cannot be retired is a visible error; an empty one is retired", func(t *testing.T) {
		blocked, empty := monthOf(time.Now(), -4), monthOf(time.Now(), -5)
		createRawPartition(t, dsn, blocked)
		createRawPartition(t, dsn, empty)
		from, _ := boundsOf(blocked)
		day := strings.Split(from, " ")[0]
		execSQL(t, dsn, `insert into security.raw_packet(received_at, device_id, codec, record_count, frame)
			values ('`+day+` 00:00:00+00', (select id from security.device where imei = '356307042441013'), '8e', 1, 'x')`)
		out, errOut := runTasksProcess(t, bin, tasksDSN(dsn))
		if !strings.Contains(out, "created=0 retired=1") {
			t.Errorf("output = %q, want created=0 retired=1 (the empty month dropped)", out)
		}
		want := "event kind=tasks_retire_blocked detail=partition=raw_packet_" + blocked + " pending=1 with_error=0"
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr = %q, want %q", errOut, want)
		}
		if got := dbValue[bool](t, dsn, `select to_regclass($1) is not null`, "security.raw_packet_"+blocked); !got {
			t.Errorf("the month with a pending packet was retired")
		}
		if got := dbValue[bool](t, dsn, `select to_regclass($1) is not null`, "security.raw_packet_"+empty); got {
			t.Errorf("the empty expired month was not retired")
		}
		out, errOut = runTasksProcess(t, bin, tasksDSN(dsn))
		if !strings.Contains(out, "created=0 retired=0") || !strings.Contains(errOut, want) {
			t.Errorf("second run: output = %q, stderr = %q; want created=0 retired=0 and the same blocked alarm", out, errOut)
		}
	})

	t.Run("with the clock 40 days ahead, ingestion keeps saving", func(t *testing.T) {
		ahead := scratchDatabase(t, base)
		if code, out := runMigrate(t, bin, contractsRoot(t), ahead); code != 0 {
			t.Fatalf("migrate: exit = %d, output: %s", code, out)
		}
		execSQL(t, ahead, `insert into security.device(imei) values ('356307042441013')`)
		now := time.Now()
		premature := monthOf(now, -2)
		createRawPartition(t, ahead, premature)
		execSQL(t, ahead, `drop table if exists security.raw_packet_`+monthOf(now, 1)+
			`; drop table if exists security.raw_packet_`+monthOf(now, 2))
		ctx := context.Background()
		pool, err := pgxpool.New(ctx, tasksDSN(ahead))
		if err != nil {
			t.Fatalf("pool as app_tasks: %v", err)
		}
		if _, _, err := tasksOnce(ctx, pool, now.AddDate(0, 0, 40), func(string, string) {}); err != nil {
			pool.Close()
			t.Fatalf("tasksOnce with the clock 40 days ahead: %v", err)
		}
		pool.Close()
		if got := dbValue[bool](t, ahead, `select to_regclass($1) is not null`, "security.raw_packet_"+premature); !got {
			t.Fatalf("the clock 40 days ahead retired raw_packet_%s before its 90 days", premature)
		}
		for _, month := range monthsBetween(now, now.AddDate(0, 0, 40)) {
			name := "security.raw_packet_" + month
			if got := dbValue[bool](t, ahead, `select to_regclass($1) is not null`, name); !got {
				t.Fatalf("partition %s missing after tasks ran with the clock 40 days ahead", name)
			}
		}
		addr, stop := startIngestAddr(t, bin, ingestEnv(ahead))
		defer stop()
		c := loginFrom(t, addr, "127.0.0.1", "356307042441013")
		ackFrame(t, c)
		defer func() { _ = c.Close() }()
		if n := dbValue[int](t, ahead, `select count(*)::int from security.raw_packet`); n != 1 {
			t.Fatalf("raw_packet rows = %d, want 1: ingestion did not save with the clock skewed", n)
		}
	})
}
