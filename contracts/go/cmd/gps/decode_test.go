package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"contracts/internal/simgps"
)

func decodeDSN(dsn string) string {
	return strings.Replace(dsn, "user=postgres", "user=app_ingest", 1)
}

const imeiDecode = "356307042440099"

// seedDecode creates one org, asset, device and EYE sensor linked on slot 1.
func seedDecode(t *testing.T, dsn string) {
	t.Helper()
	execSQL(t, dsn, `insert into security.org(kind, name) values ('platform', 'PlatformDecode');
		insert into security.org(kind, name, parent_id) select 'customer', 'OrgDecode', id from security.org where name = 'PlatformDecode';
		insert into asset(org_id, name, kind) select id, 'truck', 'truck' from security.org where name = 'OrgDecode';
		insert into security.device(imei) values ('`+imeiDecode+`');
		insert into security.sensor(mac, org_id) select '7CD9F4000099', id from security.org where name = 'OrgDecode';
		insert into security.slot select (select id from security.device where imei = '`+imeiDecode+`'), 1, (select id from security.sensor where mac = '7CD9F4000099'), tstzrange('2026-01-01', null);
		insert into security.device_installation select (select id from security.device where imei = '`+imeiDecode+`'), (select id from asset where name = 'truck'), tstzrange('2026-01-01', null);
		insert into security.sensor_installation select (select id from security.sensor where mac = '7CD9F4000099'), (select id from asset where name = 'truck'), tstzrange('2026-01-01', null)`)
}

// addPackets inserts count Codec 8 Extended packets of per records each, all received at receivedAt.
func addPackets(t *testing.T, dsn string, count, per int, receivedAt time.Time) {
	t.Helper()
	base := receivedAt.Add(-time.Hour)
	var b strings.Builder
	for i := 0; i < count; i++ {
		var rs [][]byte
		for j := 0; j < per; j++ {
			rs = append(rs, simgps.Record(base.Add(time.Duration(i*per+j)*time.Second), int16(200+j)))
		}
		fmt.Fprintf(&b, `insert into security.raw_packet(received_at, device_id, codec, record_count, frame)
			values ('%s', (select id from security.device where imei = '%s'), 'codec8e', %d, '\x%x'::bytea);`,
			receivedAt.UTC().Format("2006-01-02 15:04:05+00"), imeiDecode, per, simgps.Packet(rs...))
	}
	execSQL(t, dsn, b.String())
}

type decoderProc struct {
	cmd      *exec.Cmd
	out, err string
}

func startDecode(t *testing.T, bin, dsn string) *decoderProc {
	t.Helper()
	dir := t.TempDir()
	p := &decoderProc{out: filepath.Join(dir, "out"), err: filepath.Join(dir, "err")}
	outF, err := os.Create(p.out)
	if err != nil {
		t.Fatal(err)
	}
	errF, err := os.Create(p.err)
	if err != nil {
		t.Fatal(err)
	}
	p.cmd = exec.Command(bin, "decode")
	p.cmd.Env = []string{"GPS_DB_INGEST=" + decodeDSN(dsn)}
	p.cmd.Stdout, p.cmd.Stderr = outF, errF
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if p.cmd.ProcessState == nil {
			_ = p.cmd.Process.Kill()
		}
		_ = outF.Close()
		_ = errF.Close()
	})
	return p
}

// waitFor polls path until cond is true or the timeout expires, and returns the whole file.
func waitFor(t *testing.T, path string, timeout time.Duration, what string, cond func(string) bool) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		b, _ := os.ReadFile(path)
		if cond(string(b)) {
			return string(b)
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen within %v; file: %s", what, timeout, b)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// stopDecode sends SIGTERM and expects a clean exit.
func stopDecode(t *testing.T, p *decoderProc) {
	t.Helper()
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal decode: %v", err)
	}
	wait := make(chan error, 1)
	go func() { wait <- p.cmd.Wait() }()
	select {
	case err := <-wait:
		if err != nil {
			t.Fatalf("decode exit after SIGTERM: %v", err)
		}
	case <-time.After(commandTimeout):
		_ = p.cmd.Process.Kill()
		t.Fatal("decode did not stop within the timeout after SIGTERM")
	}
}

// cpuTicks returns user+system CPU ticks of a running process from /proc.
func cpuTicks(t *testing.T, pid int) int64 {
	t.Helper()
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		t.Fatalf("read process stat: %v", err)
	}
	s := string(b)
	f := strings.Fields(s[strings.LastIndex(s, ")")+2:])
	u, err := strconv.ParseInt(f[11], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	st, err := strconv.ParseInt(f[12], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return u + st
}

func pgCtl(t *testing.T, args string) {
	t.Helper()
	ctl := os.Getenv("PG_CTL")
	if ctl == "" {
		t.Skip("PG_CTL not set")
	}
	if out, err := exec.Command("sh", "-c", ctl+" "+args).CombinedOutput(); err != nil {
		t.Fatalf("PG_CTL %s: %v: %s", args, err, out)
	}
}

// TestDecode covers H1-09 against the real gps binary and scratch databases.
func TestDecode(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	migrated := func(t *testing.T) string {
		t.Helper()
		dsn := scratchDatabase(t, base)
		if code, out := runMigrate(t, bin, contractsRoot(t), dsn); code != 0 {
			t.Fatalf("migrate: exit = %d, output: %s", code, out)
		}
		seedDecode(t, dsn)
		return dsn
	}

	t.Run("drains the backlog and exposes the lag", func(t *testing.T) {
		dsn := migrated(t)
		addPackets(t, dsn, 2, 2, time.Now().Add(-2*time.Minute))
		p := startDecode(t, bin, dsn)
		out := waitFor(t, p.out, 10*time.Second, "pending lag with two packets", func(s string) bool {
			m := regexp.MustCompile(`decode_lag pending=2 oldest_age_s=(\d+)`).FindStringSubmatch(s)
			if m == nil {
				return false
			}
			age, _ := strconv.Atoi(m[1])
			return age >= 60
		})
		if !strings.Contains(out, "decode_lag") {
			t.Fatalf("no lag line: %q", out)
		}
		waitFor(t, p.out, 10*time.Second, "lag zero after draining", func(s string) bool {
			return strings.Contains(s, "decode_lag pending=0 oldest_age_s=0")
		})
		if n := dbValue[int](t, dsn, `select count(*)::int from reading`); n != 4 {
			t.Fatalf("readings = %d, want 4", n)
		}
		stopDecode(t, p)
		if n := dbValue[int](t, dsn, `select count(*)::int from security.record`); n != 4 {
			t.Fatalf("records = %d, want 4", n)
		}
		if n := dbValue[int](t, dsn, `select count(*)::int from security.raw_packet where decoded_at is null`); n != 0 {
			t.Fatalf("pending packets = %d, want 0", n)
		}
		again := startDecode(t, bin, dsn)
		waitFor(t, again.out, 10*time.Second, "idle lag on a drained queue", func(s string) bool {
			return strings.Contains(s, "decode_lag pending=0 oldest_age_s=0")
		})
		stopDecode(t, again)
		if n := dbValue[int](t, dsn, `select count(*)::int from reading`); n != 4 {
			t.Fatalf("a second run repeated records: readings = %d, want 4", n)
		}
	})

	t.Run("killing it midway loses or repeats no records", func(t *testing.T) {
		dsn := migrated(t)
		const packets, per = 60, 25
		addPackets(t, dsn, packets, per, time.Now())
		p := startDecode(t, bin, dsn)
		waitFor(t, p.out, 20*time.Second, "the first decoded packet", func(s string) bool {
			return strings.Contains(s, "decode packet")
		})
		if err := p.cmd.Process.Kill(); err != nil {
			t.Fatalf("kill decode: %v", err)
		}
		_ = p.cmd.Wait()
		done := dbValue[int](t, dsn, `select count(*)::int from security.record`)
		t.Logf("killed with %d of %d records saved", done, packets*per)
		restarted := startDecode(t, bin, dsn)
		waitFor(t, restarted.out, 30*time.Second, "the rest of the queue decoded", func(s string) bool {
			return strings.Contains(s, "decode_lag pending=0 oldest_age_s=0")
		})
		stopDecode(t, restarted)
		if n := dbValue[int](t, dsn, `select count(*)::int from security.record`); n != packets*per {
			t.Fatalf("records = %d, want %d", n, packets*per)
		}
		if n := dbValue[int](t, dsn, `select count(*)::int from reading`); n != packets*per {
			t.Fatalf("readings = %d, want %d", n, packets*per)
		}
		if n := dbValue[int](t, dsn, `select count(*)::int from security.raw_packet where decoded_at is null`); n != 0 {
			t.Fatalf("pending packets = %d, want 0", n)
		}
	})

	t.Run("with the database down it waits, keeps CPU low and continues", func(t *testing.T) {
		dsn := migrated(t)
		pgCtl(t, "status")
		dbUp := true
		t.Cleanup(func() {
			if !dbUp {
				_ = exec.Command("sh", "-c", os.Getenv("PG_CTL")+" start").Run()
			}
		})
		p := startDecode(t, bin, dsn)
		waitFor(t, p.out, 15*time.Second, "idle lag with the database up", func(s string) bool {
			return strings.Contains(s, "decode_lag pending=0 oldest_age_s=0")
		})
		pgCtl(t, "-m fast stop")
		dbUp = false
		waitFor(t, p.err, 15*time.Second, "the database error logged", func(s string) bool {
			return strings.Contains(s, "event kind=decode_error")
		})
		before := cpuTicks(t, p.cmd.Process.Pid)
		time.Sleep(2500 * time.Millisecond)
		burned := cpuTicks(t, p.cmd.Process.Pid) - before
		if burned > 20 {
			t.Fatalf("decode burned %d CPU ticks in 2.5 s with the database down", burned)
		}
		if p.cmd.ProcessState != nil {
			t.Fatal("decode exited while the database was down")
		}
		pgCtl(t, "start")
		dbUp = true
		waitFor(t, p.out, 20*time.Second, "decode recovering after the database returned", func(s string) bool {
			return strings.Count(s, "decode_lag pending=0") >= 2
		})
		addPackets(t, dsn, 1, 1, time.Now())
		waitFor(t, p.out, 20*time.Second, "the packet saved after the outage decoded", func(s string) bool {
			return dbValue[int](t, dsn, `select count(*)::int from security.record`) == 1
		})
		stopDecode(t, p)
		if n := dbValue[int](t, dsn, `select count(*)::int from security.raw_packet where decoded_at is null`); n != 0 {
			t.Fatalf("pending packets = %d, want 0", n)
		}
	})
}
