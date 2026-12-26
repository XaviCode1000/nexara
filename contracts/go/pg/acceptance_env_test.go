package pg

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	. "contracts"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Simulator that behaves like a GPS: if it does not receive the correct ACK, it closes,
// reconnects and resends the SAME bytes. That is what remains to be confirmed with hardware (S-06).
type gps struct {
	addr, imei string
	c          net.Conn
	acked      atomic.Int64
	resent     atomic.Int64
}

func crc(b []byte) (c uint16) {
	for _, x := range b {
		c ^= uint16(x)
		for i := 0; i < 8; i++ {
			if c&1 != 0 {
				c = c>>1 ^ 0xA001
			} else {
				c >>= 1
			}
		}
	}
	return
}

func record(at time.Time, tempCenti int16) []byte {
	b := binary.BigEndian.AppendUint64(nil, uint64(at.UnixMilli()))
	b = append(b, 0)
	b = binary.BigEndian.AppendUint32(b, 31852000)
	b = binary.BigEndian.AppendUint32(b, 367201000)
	b = append(b, 0, 100, 0, 90, 10, 0, 60, 0, 0, 0, 1, 0, 0, 0, 1) // …satellites 10, 60 km/h, 1 IO of 2 bytes
	b = binary.BigEndian.AppendUint16(b, 10800)
	b = binary.BigEndian.AppendUint16(b, uint16(tempCenti))
	return append(b, 0, 0, 0, 0, 0, 0)
}

func packet(rs ...[]byte) []byte {
	body := []byte{0x8E, byte(len(rs))}
	for _, r := range rs {
		body = append(body, r...)
	}
	body = append(body, byte(len(rs)))
	p := append(make([]byte, 4), binary.BigEndian.AppendUint32(nil, uint32(len(body)))...)
	p = append(p, body...)
	return binary.BigEndian.AppendUint32(p, uint32(crc(body)))
}

var errRejected = errors.New("0x00")

func (g *gps) login() error {
	c, err := net.DialTimeout("tcp", g.addr, time.Second)
	if err != nil {
		return err
	}
	_, _ = c.Write(append([]byte{0, 15}, g.imei...))
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var r [1]byte
	if _, err := io.ReadFull(c, r[:]); err != nil {
		_ = c.Close()
		return err
	}
	if r[0] != 1 {
		_ = c.Close()
		return errRejected
	}
	g.c = c
	return nil
}

func (g *gps) try(p []byte) bool {
	if g.c == nil && g.login() != nil {
		return false
	}
	_, _ = g.c.Write(p)
	_ = g.c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var a [4]byte
	if _, err := io.ReadFull(g.c, a[:]); err != nil || int(binary.BigEndian.Uint32(a[:])) != int(p[9]) {
		_ = g.c.Close()
		g.c = nil
		return false
	}
	g.acked.Add(int64(p[9]))
	return true
}

func (g *gps) send(t *testing.T, p []byte) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if g.try(p) {
			return
		}
		g.resent.Add(1)
		time.Sleep(100 * time.Millisecond)
	}
	t.Error("no ACK after 200 attempts")
}

type clock struct{}

func (clock) Now() time.Time { return time.Now().UTC() }

type env struct {
	st   Store
	adm  *pgxpool.Pool // superuser: prepares and checks; ingestion uses app_ingest
	addr string
}

func setup(t *testing.T) *env {
	dsn := os.Getenv("PG_DSN")
	if dsn == "" {
		t.Skip("PG_DSN not set")
	}
	_ = exec.Command("sh", "-c", os.Getenv("PG_CTL")+" status || "+os.Getenv("PG_CTL")+" start").Run() // a previous failure may have stopped it
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	sql := `alter table security.raw_packet drop constraint if exists broken;
		truncate security.raw_packet, security.record, security.quarantine, security.unlinked_slot, position, reading, reading_state, position_state, security.unknown_imei, security.slot, security.device_installation, security.sensor_installation;
		delete from security.sensor; delete from security.device;
		insert into security.device(imei) select '35630704244' || lpad(g::text, 4, '0') from generate_series(1, 200) g;
		insert into security.sensor(mac, org_id) select m, (select id from security.org where name = 'Y') from unnest(array['7CD9F4000001', '7CD9F4000002']) m;
		insert into security.device_installation select e.id, a.id, tstzrange('2026-12-01', null) from security.device e, asset a where e.imei = '356307042440001' and a.name = 'act-X';
		insert into security.sensor_installation select s.id, a.id, tstzrange('2026-12-01', null) from security.sensor s, asset a where a.name = 'act-Y';`
	if _, err := pool.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
	(&env{adm: pool}).partitions(t)
	ing, err := pgxpool.New(ctx, strings.Replace(dsn, "user=postgres", "user=app_ingest", 1))
	if err != nil {
		t.Fatal(err)
	}
	e := &env{st: Store{ing}, adm: pool}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	e.addr = l.Addr().String()
	in := Ingest{Devices: e.st, Raw: e.st, Clock: clock{}, MaxFrame: 1300, SaveFor: 2 * time.Second, Idle: 30 * time.Second,
		OnEvent: func(string, string) {}}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go in.Handle(ctx, c)
		}
	}()
	t.Cleanup(func() { _ = l.Close(); pool.Close(); ing.Close() })
	return e
}

func (e *env) drain(t *testing.T) (r SaveResult) {
	t.Helper()
	for {
		ok, x, err := e.st.ProcessNext(context.Background(), Codec8E{})
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			return r
		}
		r.New, r.Duplicate, r.Quarantined = r.New+x.New, r.Duplicate+x.Duplicate, r.Quarantined+x.Quarantined
	}
}

func (e *env) count(t *testing.T, q string, args ...any) (n int) {
	t.Helper()
	var err error
	for i := 0; i < 50; i++ {
		if err = e.adm.QueryRow(context.Background(), q, args...).Scan(&n); err == nil {
			return n
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal(err)
	return
}

func (e *env) partitions(t *testing.T) {
	t.Helper()
	if _, err := e.adm.Exec(context.Background(), `set role app_owner; select security.ensure_partitions((now() at time zone 'UTC')::date); reset role`); err != nil {
		t.Fatal(err)
	}
}

func pgctl(t *testing.T, args string) {
	t.Helper()
	if out, err := exec.Command("sh", "-c", os.Getenv("PG_CTL")+" "+args).CombinedOutput(); err != nil {
		t.Fatalf("%s: %s", err, out)
	}
}

const imei1 = "356307042440001"

func now() time.Time { return time.Now().UTC().Truncate(time.Second) }
