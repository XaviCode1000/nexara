package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"contracts/internal/simgps"
)

// TestLimits covers H1-07: the acceptance lines against the real gps ingest
// binary and a scratch database migrated with sql/migrations.
func TestLimits(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	if code, out := runMigrate(t, bin, contractsRoot(t), dsn); code != 0 {
		t.Fatalf("migrate: exit = %d, output: %s", code, out)
	}
	execSQL(t, dsn, `insert into security.device(imei)
		select '35630704244' || lpad(g::text, 4, '0') from generate_series(1, 200) g`)

	t.Run("silent connections from one IP leave room for a good GPS", func(t *testing.T) {
		addr, stop := startIngestAddr(t, bin, ingestEnv(dsn))
		var conns []net.Conn
		defer func() {
			closeConns(conns)
			stop()
		}()
		for i := 0; i < 5000; i++ {
			conns = append(conns, dialFrom(t, addr, "127.0.0.2"))
		}
		if !isClosed(t, conns[len(conns)-1]) {
			t.Fatal("the 5,000th silent connection from one IP is still open: no per-IP cap")
		}
		good := loginFrom(t, addr, "127.0.0.1", "356307042440001")
		defer func() { _ = good.Close() }()
		ackFrame(t, good)
		if n := dbValue[int](t, dsn, `select count(*) from security.raw_packet`); n != 1 {
			t.Fatalf("raw_packet rows = %d, want 1 after the good GPS ACK", n)
		}
	})

	t.Run("total connection cap rejects new connections and releases slots", func(t *testing.T) {
		addr, stop := startIngestAddr(t, bin, ingestEnv(dsn))
		var conns []net.Conn
		defer func() {
			closeConns(conns)
			stop()
		}()
		for i := 2; i <= 11; i++ {
			ip := fmt.Sprintf("127.0.0.%d", i)
			for k := 0; k < 100; k++ {
				conns = append(conns, dialFrom(t, addr, ip))
			}
		}
		extra := dialFrom(t, addr, "127.0.0.12")
		if !isClosed(t, extra) {
			_ = extra.Close()
			t.Fatal("connection 1,001 is still open: no total connection cap")
		}
		_ = extra.Close()
		_ = conns[0].Close()
		if c := retryLogin(t, addr, "127.0.0.12", "356307042440002", 2*time.Second); c == nil {
			t.Fatal("closing one connection did not free a total slot")
		} else {
			_ = c.Close()
		}
	})

	t.Run("per-IP cap is configurable", func(t *testing.T) {
		func() {
			addr, stop := startIngestAddr(t, bin, ingestEnv(dsn))
			var conns []net.Conn
			defer func() {
				closeConns(conns)
				stop()
			}()
			for i := 0; i < 100; i++ {
				conns = append(conns, dialFrom(t, addr, "127.0.0.2"))
			}
			over := dialFrom(t, addr, "127.0.0.2")
			if !isClosed(t, over) {
				_ = over.Close()
				t.Fatal("the 101st connection from one IP is open with the default cap of 100")
			}
			_ = over.Close()
		}()

		env := append(ingestEnv(dsn), "GPS_MAX_PER_IP=150")
		addr, stop := startIngestAddr(t, bin, env)
		var held []net.Conn
		defer func() {
			closeConns(held)
			stop()
		}()
		for i := 1; i <= 150; i++ {
			imei := fmt.Sprintf("35630704244%04d", i)
			c := loginFrom(t, addr, "127.0.0.2", imei)
			ackFrame(t, c)
			held = append(held, c)
		}
	})

	t.Run("invented IMEIs are capped per IP and hour", func(t *testing.T) {
		execSQL(t, dsn, `truncate security.unknown_imei`)
		addr, stop := startIngestAddr(t, bin, ingestEnv(dsn))
		defer stop()
		for i := 0; i < 2000; i++ {
			unknownAttempt(t, addr, "127.0.0.20", fmt.Sprintf("999999999%06d", i))
		}
		maxRows := dbValue[int](t, dsn, `select coalesce(max(n), 0) from (
			select count(*) n from security.unknown_imei where ip = '127.0.0.20'::inet
			group by date_trunc('hour', first_seen)) s`)
		total := dbValue[int](t, dsn, `select count(*) from security.unknown_imei where ip = '127.0.0.20'::inet`)
		if total == 0 || maxRows > 100 {
			t.Fatalf("invented IMEIs from one IP: %d rows, max %d in an hour; want 1..100 per hour", total, maxRows)
		}
		for i := 0; i < 5; i++ {
			unknownAttempt(t, addr, "127.0.0.21", fmt.Sprintf("777777777%06d", i))
		}
		if n := dbValue[int](t, dsn, `select count(*) from security.unknown_imei where ip = '127.0.0.21'::inet`); n != 5 {
			t.Fatalf("another IP got %d rows, want 5: the cap is not per IP", n)
		}
		execSQL(t, dsn, `insert into security.unknown_imei (imei, attempts, first_seen, last_seen, ip)
			select '888888888' || lpad(g::text, 6, '0'), 1, now() - interval '2 hours', now() - interval '2 hours', '127.0.0.22'::inet
			from generate_series(0, 99) g`)
		unknownAttempt(t, addr, "127.0.0.22", "777777777999999")
		if n := dbValue[int](t, dsn, `select count(*) from security.unknown_imei
			where ip = '127.0.0.22'::inet and first_seen > now() - interval '1 hour'`); n != 1 {
			t.Fatalf("an IP with 100 rows in a past hour got %d rows now, want 1: the cap is not hourly", n)
		}
	})

	t.Run("unknown IMEI stores only IMEI, IP, time and counter", func(t *testing.T) {
		execSQL(t, dsn, `truncate security.unknown_imei`)
		addr, stop := startIngestAddr(t, bin, ingestEnv(dsn))
		defer stop()
		beforeRaw := dbValue[int](t, dsn, `select count(*) from security.raw_packet`)
		beforeRecords := dbValue[int](t, dsn, `select count(*) from security.record`)
		for i := 0; i < 2; i++ {
			unknownAttempt(t, addr, "127.0.0.23", "999999999999991")
		}
		if n := dbValue[int](t, dsn, `select count(*) from security.unknown_imei`); n != 1 {
			t.Fatalf("unknown_imei rows = %d, want 1", n)
		}
		if ip := dbValue[string](t, dsn, `select host(ip) from security.unknown_imei where imei = '999999999999991'`); ip != "127.0.0.23" {
			t.Fatalf("unknown_imei ip = %q, want 127.0.0.23", ip)
		}
		if n := dbValue[int](t, dsn, `select attempts from security.unknown_imei where imei = '999999999999991'`); n != 2 {
			t.Fatalf("attempts = %d, want 2", n)
		}
		if n := dbValue[int](t, dsn, `select count(*) from security.unknown_imei
			where imei = '999999999999991' and first_seen is not null and last_seen is not null`); n != 1 {
			t.Fatal("unknown_imei must store first_seen and last_seen")
		}
		if after := dbValue[int](t, dsn, `select count(*) from security.raw_packet`); after != beforeRaw {
			t.Fatalf("raw_packet rows changed from %d to %d on an unknown IMEI", beforeRaw, after)
		}
		if after := dbValue[int](t, dsn, `select count(*) from security.record`); after != beforeRecords {
			t.Fatalf("record rows changed from %d to %d on an unknown IMEI", beforeRecords, after)
		}
	})

	t.Run("invalid per-IP cap fails startup", func(t *testing.T) {
		env := append(ingestEnv(dsn), "GPS_MAX_PER_IP=zero")
		code, out := runGPS(t, bin, env, "ingest")
		if code != 1 || !strings.Contains(out, "invalid GPS_MAX_PER_IP") {
			t.Fatalf("exit = %d, output = %s; want 1 naming GPS_MAX_PER_IP", code, out)
		}
	})
}

func dialFrom(t *testing.T, addr, localIP string) net.Conn {
	t.Helper()
	d := net.Dialer{Timeout: 2 * time.Second}
	if localIP != "" {
		d.LocalAddr = &net.TCPAddr{IP: net.ParseIP(localIP)}
	}
	c, err := d.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial %s from %s: %v", addr, localIP, err)
	}
	return c
}

func closeConns(conns []net.Conn) {
	for _, c := range conns {
		if c != nil {
			_ = c.Close()
		}
	}
}

func loginFrom(t *testing.T, addr, localIP, imei string) net.Conn {
	t.Helper()
	c := dialFrom(t, addr, localIP)
	if _, err := c.Write(append([]byte{0, 15}, imei...)); err != nil {
		_ = c.Close()
		t.Fatalf("handshake %s: %v", imei, err)
	}
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var r [1]byte
	if _, err := io.ReadFull(c, r[:]); err != nil || r[0] != 1 {
		_ = c.Close()
		t.Fatalf("login %s from %s: reply=%v err=%v", imei, localIP, r[0], err)
	}
	_ = c.SetReadDeadline(time.Time{})
	return c
}

func ackFrame(t *testing.T, c net.Conn) {
	t.Helper()
	frame := simgps.Packet(simgps.Record(time.Now().UTC(), 2100))
	_ = c.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Write(frame); err != nil {
		t.Fatalf("write frame: %v", err)
	}
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var ack [4]byte
	if _, err := io.ReadFull(c, ack[:]); err != nil {
		t.Fatalf("no ACK: %v", err)
	}
	if got := binary.BigEndian.Uint32(ack[:]); got != 1 {
		t.Fatalf("ack=%d, want 1", got)
	}
	_ = c.SetReadDeadline(time.Time{})
}

func unknownAttempt(t *testing.T, addr, localIP, imei string) {
	t.Helper()
	c := dialFrom(t, addr, localIP)
	defer func() { _ = c.Close() }()
	if _, err := c.Write(append([]byte{0, 15}, imei...)); err != nil {
		t.Fatalf("handshake %s: %v", imei, err)
	}
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var r [1]byte
	if _, err := io.ReadFull(c, r[:]); err != nil {
		t.Fatalf("unknown %s reply: %v", imei, err)
	}
	if r[0] != 0 {
		t.Fatalf("unknown %s reply = %d, want 0", imei, r[0])
	}
}

func isClosed(t *testing.T, c net.Conn) bool {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
	var b [1]byte
	_, err := c.Read(b[:])
	if err == nil {
		return false
	}
	if ne, ok := err.(net.Error); ok && ne.Timeout() {
		return false
	}
	return true
}

func retryLogin(t *testing.T, addr, localIP, imei string, wait time.Duration) net.Conn {
	t.Helper()
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		d := net.Dialer{Timeout: time.Second}
		if localIP != "" {
			d.LocalAddr = &net.TCPAddr{IP: net.ParseIP(localIP)}
		}
		c, err := d.Dial("tcp", addr)
		if err == nil {
			_, werr := c.Write(append([]byte{0, 15}, imei...))
			if werr == nil {
				_ = c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
				var r [1]byte
				if _, rerr := io.ReadFull(c, r[:]); rerr == nil && r[0] == 1 {
					_ = c.SetReadDeadline(time.Time{})
					return c
				}
			}
			_ = c.Close()
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}
