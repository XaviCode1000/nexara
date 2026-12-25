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
	"sync"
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
	c.Write(append([]byte{0, 15}, g.imei...))
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var r [1]byte
	if _, err := io.ReadFull(c, r[:]); err != nil {
		c.Close()
		return err
	}
	if r[0] != 1 {
		c.Close()
		return errRejected
	}
	g.c = c
	return nil
}

func (g *gps) try(p []byte) bool {
	if g.c == nil && g.login() != nil {
		return false
	}
	g.c.Write(p)
	g.c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var a [4]byte
	if _, err := io.ReadFull(g.c, a[:]); err != nil || int(binary.BigEndian.Uint32(a[:])) != int(p[9]) {
		g.c.Close()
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
	exec.Command("sh", "-c", os.Getenv("PG_CTL")+" status || "+os.Getenv("PG_CTL")+" start").Run() // a previous failure may have stopped it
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
	t.Cleanup(func() { l.Close(); pool.Close(); ing.Close() })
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

// The two failures with which Traccar confirmed data it did not save (evidencias/2026-12-23/resultados_pruebas.md).
func TestDatabaseStopped(t *testing.T) {
	e := setup(t)
	g := &gps{addr: e.addr, imei: imei1}
	t1 := now().Add(-time.Minute)
	g.send(t, packet(record(t1, 450)))
	pgctl(t, "-m fast stop")
	done := make(chan bool)
	go func() { g.send(t, packet(record(t1.Add(10*time.Second), 460))); done <- true }()
	time.Sleep(3 * time.Second)
	if g.acked.Load() != 1 {
		t.Fatal("ACK with the database stopped")
	}
	pgctl(t, "start")
	<-done
	g.send(t, packet(record(t1.Add(20*time.Second), 470)))
	r := e.drain(t)
	if r.New != 3 || g.acked.Load() != 3 {
		t.Fatalf("%+v, acknowledged %d", r, g.acked.Load())
	}
	t.Logf("3 of 3 saved and acknowledged; %d retries during the outage", g.resent.Load())
}

func TestDatabaseRejectsWrite(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	g := &gps{addr: e.addr, imei: imei1}
	t1 := now().Add(-time.Minute)
	g.send(t, packet(record(t1, 450)))
	e.adm.Exec(ctx, `alter table security.raw_packet add constraint broken check (false) not valid`)
	if g.try(packet(record(t1.Add(10*time.Second), 460))) {
		t.Fatal("ACK for a record rejected by the database")
	}
	e.adm.Exec(ctx, `alter table security.raw_packet drop constraint broken`)
	g.send(t, packet(record(t1.Add(10*time.Second), 460)))
	g.send(t, packet(record(t1.Add(20*time.Second), 470)))
	if r := e.drain(t); r.New != 3 {
		t.Fatalf("%+v", r)
	}
}

func TestLostAckDoesNotDuplicate(t *testing.T) {
	e := setup(t)
	g := &gps{addr: e.addr, imei: imei1}
	p := packet(record(now(), 450))
	if g.login() != nil {
		t.Fatal()
	}
	g.c.Write(p)
	g.c.Close() // does not read the ACK
	g.c = nil
	for e.count(t, `select count(*) from security.raw_packet`) < 1 {
		time.Sleep(20 * time.Millisecond)
	}
	g.send(t, p)
	g.send(t, packet(record(now().Add(-10*time.Second), 440), p[10:len(p)-5])) // regrouped into another frame
	r := e.drain(t)
	if r.New != 2 || r.Duplicate != 2 || e.count(t, `select count(*) from security.raw_packet`) != 3 {
		t.Fatalf("%+v", r)
	}
}

// Kill PostgreSQL with kill -9 while 60 devices send. Nothing acknowledged may be missing.
func TestSuddenDeathUnderLoad(t *testing.T) {
	e := setup(t)
	const devices, each = 60, 40
	base := now().Add(-time.Hour)
	var wg sync.WaitGroup
	gs := make([]*gps, devices)
	for i := range gs {
		gs[i] = &gps{addr: e.addr, imei: "35630704244" + strings.Repeat("0", 4-len(itoa(i+1))) + itoa(i+1)}
		wg.Add(1)
		go func(g *gps) {
			defer wg.Done()
			for k := 0; k < each; k++ {
				g.send(t, packet(record(base.Add(time.Duration(k)*30*time.Second), 450)))
				time.Sleep(20 * time.Millisecond)
			}
		}(gs[i])
	}
	time.Sleep(400 * time.Millisecond)
	pgctl(t, "-m immediate stop")
	time.Sleep(time.Second)
	pgctl(t, "start")
	wg.Wait()
	acked, resent := 0, 0
	for _, g := range gs {
		acked, resent = acked+int(g.acked.Load()), resent+int(g.resent.Load())
	}
	r := e.drain(t)
	n := e.count(t, `select count(*) from security.record`)
	if acked != devices*each || n != acked {
		t.Fatalf("acknowledged %d, saved %d", acked, n)
	}
	t.Logf("%d acknowledged = %d saved; %d resends, %d duplicates discarded", acked, n, resent, r.Duplicate)
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func TestUnknownImeiAndDatabaseDownDiffer(t *testing.T) {
	e := setup(t)
	if err := (&gps{addr: e.addr, imei: "999999999999999"}).login(); !errors.Is(err, errRejected) {
		t.Fatal("unknown must receive 0x00:", err)
	}
	if e.count(t, `select count(*) from security.unknown_imei`) != 1 || e.count(t, `select count(*) from security.raw_packet`) != 0 {
		t.Fatal("only the attempt is saved")
	}
	pgctl(t, "-m fast stop")
	err := (&gps{addr: e.addr, imei: imei1}).login()
	pgctl(t, "start")
	if err == nil || errors.Is(err, errRejected) {
		t.Fatal("with the database down it must stay silent, not reject:", err)
	}
}

func TestCorruptFrameNoAckAndUndecodableWithAck(t *testing.T) {
	e := setup(t)
	g := &gps{addr: e.addr, imei: imei1}
	p := packet(record(now(), 450))
	bad := append([]byte(nil), p...)
	bad[20] ^= 0xFF
	if g.try(bad) {
		t.Fatal("ACK for a frame with a bad CRC")
	}
	weird := append([]byte{0, 0, 0, 0, 0, 0, 0, 5}, 0x77, 1, 9, 9, 1)
	weird = binary.BigEndian.AppendUint32(weird, uint32(crc(weird[8:])))
	g.send(t, weird)
	g.send(t, p)
	if r := e.drain(t); r.New != 1 {
		t.Fatalf("an unknown codec blocked the rest: %+v", r)
	}
	if e.count(t, `select count(*) from security.raw_packet where error is not null`) != 1 {
		t.Fatal("it was not left flagged for review")
	}
}

// Network returns: new data arrives first, then 2 h of history in reverse order.
func TestOldDataDoesNotOverwriteState(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.adm.Exec(ctx, `insert into security.slot select e.id, 1, s.id, tstzrange('2026-12-01', null) from security.device e, security.sensor s where e.imei = $1 and s.mac = '7CD9F4000001'`, imei1)
	g := &gps{addr: e.addr, imei: imei1}
	n := now()
	g.send(t, packet(record(n, 500)))
	for i := 1; i <= 24; i++ {
		var rs [][]byte
		for k := 0; k < 10; k++ {
			rs = append(rs, record(n.Add(-time.Duration((i-1)*10+k+1)*30*time.Second), 1400))
		}
		g.send(t, packet(rs...))
	}
	g.send(t, packet(record(n.Add(10*time.Minute), 9900))) // clock ahead
	g.send(t, packet(record(n.Add(time.Second), 25000)))   // the sensor fails afterwards
	r := e.drain(t)
	if r.New != 242 || r.Quarantined != 1 {
		t.Fatalf("%+v", r)
	}
	if e.count(t, `select count(*) from reading_state where value = 5 and observed_at = $1 and last_quality = 'sensor_error' and last_attempt_at = $2`, n, n.Add(time.Second)) != 1 {
		t.Fatal("state must keep the last valid value with its time and, separately, that it is now failing")
	}
	if e.count(t, `select count(*) from reading`) != 242 || e.count(t, `select count(*) from security.record where arrival = 'late'`) == 0 {
		t.Fatal("incomplete history")
	}
}

// Catching up after an outage: 20,000 records in frames of 10, a single process and 1 reading per record.
func TestCatchUpRate(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.adm.Exec(ctx, `insert into security.slot select e.id, 1, s.id, tstzrange('2026-12-01', null) from security.device e, security.sensor s where e.imei = $1 and s.mac = '7CD9F4000001'`, imei1)
	id, _ := e.st.Lookup(ctx, imei1)
	base := now().AddDate(0, 0, -8) // relative: with a fixed date, the test would expire after 180 days
	t0 := time.Now()
	for i := 0; i < 2000; i++ {
		var rs [][]byte
		for k := 0; k < 10; k++ {
			rs = append(rs, record(base.Add(time.Duration(i*10+k)*30*time.Second), 450))
		}
		if _, err := e.st.SavePacket(ctx, RawPacket{DeviceID: id, Protocol: "codec8e", Records: 10, Bytes: packet(rs...), ReceivedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	t1 := time.Now()
	if r := e.drain(t); r.New != 20000 {
		t.Fatalf("%+v", r)
	}
	t.Logf("saving raw: %.0f records/s; decoding: %.0f records/s", 20000/t1.Sub(t0).Seconds(), 20000/time.Since(t1).Seconds())
}

// A clock at 2007 (GPS week rollover) or at 2040 cannot stall the queue or lose the rest of the frame.
func TestAbsurdDateDoesNotBlockQueue(t *testing.T) {
	e := setup(t)
	g := &gps{addr: e.addr, imei: imei1}
	g.send(t, packet(record(time.Date(2007, 5, 8, 0, 0, 0, 0, time.UTC), 450), record(now(), 460), record(time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC), 470)))
	g.send(t, packet(record(now().Add(-10*time.Second), 480)))
	r := e.drain(t)
	if r.New != 2 || r.Quarantined != 2 || e.count(t, `select count(*) from security.quarantine`) != 2 {
		t.Fatalf("%+v", r)
	}
	// Missing partition: the packet is not impossible data. It stays pending and the queue continues.
	old := now().AddDate(0, 0, -60)
	if _, err := e.adm.Exec(context.Background(), `drop table security.record_`+old.Format("2006_01")); err != nil {
		t.Fatal(err)
	}
	g.send(t, packet(record(old, 450)))
	g.send(t, packet(record(now().Add(-20*time.Second), 490)))
	if r = e.drain(t); r.New != 1 || e.count(t, `select count(*) from security.raw_packet where decoded_at is null and retry_at is not null and error is not null`) != 1 {
		t.Fatalf("%+v", r)
	}
	// With the partition created, the same packet is retried from raw: pending is not lost.
	e.partitions(t)
	e.adm.Exec(context.Background(), `update security.raw_packet set retry_at = now() - interval '1 second' where retry_at is not null`)
	if r = e.drain(t); r.New != 1 || e.count(t, `select count(*) from security.record where arrival = 'late' and observed_at < now() - interval '59 days'`) != 1 {
		t.Fatalf("a GPS returning after 60 days offline: %+v", r)
	}
	// Impossible data (a row the database rejects) is still set aside with its error: it does not block the queue.
	if _, err := e.adm.Exec(context.Background(), `alter table security.record add constraint broken check (arrival <> 'live') not valid`); err != nil {
		t.Fatal(err)
	}
	g.send(t, packet(record(now().Add(-30*time.Second), 500)))
	if r = e.drain(t); r.New != 0 || e.count(t, `select count(*) from security.raw_packet where decoded_at is not null and error is not null`) != 1 {
		t.Fatalf("impossible data was not set aside: %+v", r)
	}
	if _, err := e.adm.Exec(context.Background(), `alter table security.record drop constraint broken`); err != nil {
		t.Fatal(err)
	}
}

// Tractor and trailer parked together: two GPS devices hear the same sensor. Both readings are kept with their
// provenance, there is a single state and each truck's position does not mix with the sensor's.
func TestTwoGpsHearSameSensor(t *testing.T) {
	e := setup(t)
	const imei2 = "356307042440002"
	link := func(imei string) {
		if _, err := e.adm.Exec(context.Background(), `insert into security.slot select e.id, 1, s.id, tstzrange('2026-12-01', null) from security.device e, security.sensor s where e.imei = $1 and s.mac = '7CD9F4000001'`, imei); err != nil {
			t.Fatal(err)
		}
	}
	link(imei1)
	link(imei2)
	h := now()
	(&gps{addr: e.addr, imei: imei2}).send(t, packet(record(h, 520)))
	(&gps{addr: e.addr, imei: imei1}).send(t, packet(record(h.Add(-10*time.Second), 480)))
	e.drain(t)
	if e.count(t, `select count(distinct device_id) from reading`) != 2 || e.count(t, `select count(*) from reading_state`) != 1 ||
		e.count(t, `select count(*) from reading_state where value = 5.2::real`) != 1 {
		t.Fatal("the second listening overwrote the first or duplicated the state")
	}
}

// An installed sensor not registered: it is not lost or attributed to anyone, and linking it recovers it.
func TestUnlinkedSlotRecovers(t *testing.T) {
	e := setup(t)
	g := &gps{addr: e.addr, imei: imei1}
	g.send(t, packet(record(now().Add(-time.Minute), 500), record(now(), 510)))
	e.drain(t)
	if e.count(t, `select count(*) from reading`) != 0 || e.count(t, `select occurrences from security.unlinked_slot where slot = 1`) != 2 {
		t.Fatal("the unowned reading was lost silently or attributed to someone")
	}
	if _, err := e.adm.Exec(context.Background(), `insert into security.slot select e.id, 1, s.id, tstzrange('2026-12-01', null) from security.device e, security.sensor s where e.imei = $1 and s.mac = '7CD9F4000001'`, imei1); err != nil {
		t.Fatal(err)
	}
	e.count(t, `select security.recover_unlinked_slot((select id from security.device where imei = $1), 1::smallint)`, imei1)
	e.drain(t)
	if e.count(t, `select count(*) from reading`) != 2 || e.count(t, `select count(*) from security.unlinked_slot`) != 0 || e.count(t, `select count(*) from position`) != 2 {
		t.Fatal("it was not recovered from raw")
	}
}

// The sensor in slot 1 is changed at noon. Whatever arrives late goes to the sensor for its time.
func TestSensorChangeInSameSlot(t *testing.T) {
	e := setup(t)
	cutover := now().Add(-time.Hour)
	for m, v := range map[string][2]any{"7CD9F4000001": {"2026-12-01", cutover}, "7CD9F4000002": {cutover, nil}} {
		if _, err := e.adm.Exec(context.Background(), `insert into security.slot select e.id, 1, s.id, tstzrange($3::timestamptz, $4::timestamptz) from security.device e, security.sensor s where e.imei = $1 and s.mac = $2`, imei1, m, ts(v[0]), ts(v[1])); err != nil {
			t.Fatal(err)
		}
	}
	g := &gps{addr: e.addr, imei: imei1}
	g.send(t, packet(record(now(), 500), record(cutover.Add(-time.Minute), 1400)))
	e.drain(t)
	q := `select count(*) from reading l join security.sensor s on s.id = l.sensor_id where s.mac = $1 and l.value = $2`
	if e.count(t, q, "7CD9F4000001", 14.0) != 1 || e.count(t, q, "7CD9F4000002", 5.0) != 1 || e.count(t, `select count(*) from reading`) != 2 {
		t.Fatal("reading attributed to the wrong sensor")
	}
	if e.count(t, `select count(*) from position p join asset a on a.id = p.asset_id where a.name = 'act-Y'`) != 0 {
		t.Fatal("X's truck position leaked into Y's trailer")
	}
}

func ts(v any) *time.Time {
	switch x := v.(type) {
	case time.Time:
		return &x
	case string:
		p, _ := time.Parse(time.DateOnly, x)
		return &p
	}
	return nil
}
