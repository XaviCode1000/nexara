package pg

import (
	"context"
	"contracts/internal/simgps"
	"testing"
	"time"
)

// Network returns: new data arrives first, then 2 h of history in reverse order.
func TestOldDataDoesNotOverwriteState(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	_, _ = e.adm.Exec(ctx, `insert into security.slot select e.id, 1, s.id, tstzrange('2026-12-01', null) from security.device e, security.sensor s where e.imei = $1 and s.mac = '7CD9F4000001'`, imei1)
	g := &simgps.GPS{Addr: e.addr, IMEI: imei1}
	n := now()
	send(t, g, simgps.Packet(simgps.Record(n, 500)))
	for i := 1; i <= 24; i++ {
		var rs [][]byte
		for k := 0; k < 10; k++ {
			rs = append(rs, simgps.Record(n.Add(-time.Duration((i-1)*10+k+1)*30*time.Second), 1400))
		}
		send(t, g, simgps.Packet(rs...))
	}
	send(t, g, simgps.Packet(simgps.Record(n.Add(10*time.Minute), 9900))) // clock ahead
	send(t, g, simgps.Packet(simgps.Record(n.Add(time.Second), 25000)))   // the sensor fails afterwards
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

// A clock at 2007 (GPS week rollover) or at 2040 cannot stall the queue or lose the rest of the frame.
func TestAbsurdDateDoesNotBlockQueue(t *testing.T) {
	e := setup(t)
	g := &simgps.GPS{Addr: e.addr, IMEI: imei1}
	send(t, g, simgps.Packet(simgps.Record(time.Date(2007, 5, 8, 0, 0, 0, 0, time.UTC), 450), simgps.Record(now(), 460), simgps.Record(time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC), 470)))
	send(t, g, simgps.Packet(simgps.Record(now().Add(-10*time.Second), 480)))
	r := e.drain(t)
	if r.New != 2 || r.Quarantined != 2 || e.count(t, `select count(*) from security.quarantine`) != 2 {
		t.Fatalf("%+v", r)
	}
	// Missing partition: the packet is not impossible data. It stays pending and the queue continues.
	old := now().AddDate(0, 0, -60)
	if _, err := e.adm.Exec(context.Background(), `drop table security.record_`+old.Format("2006_01")); err != nil {
		t.Fatal(err)
	}
	send(t, g, simgps.Packet(simgps.Record(old, 450)))
	send(t, g, simgps.Packet(simgps.Record(now().Add(-20*time.Second), 490)))
	if r = e.drain(t); r.New != 1 || e.count(t, `select count(*) from security.raw_packet where decoded_at is null and retry_at is not null and error is not null`) != 1 {
		t.Fatalf("%+v", r)
	}
	// With the partition created, the same packet is retried from raw: pending is not lost.
	e.partitions(t)
	_, _ = e.adm.Exec(context.Background(), `update security.raw_packet set retry_at = now() - interval '1 second' where retry_at is not null`)
	if r = e.drain(t); r.New != 1 || e.count(t, `select count(*) from security.record where arrival = 'late' and observed_at < now() - interval '59 days'`) != 1 {
		t.Fatalf("a GPS returning after 60 days offline: %+v", r)
	}
	// Impossible data (a row the database rejects) is still set aside with its error: it does not block the queue.
	if _, err := e.adm.Exec(context.Background(), `alter table security.record add constraint broken check (arrival <> 'live') not valid`); err != nil {
		t.Fatal(err)
	}
	send(t, g, simgps.Packet(simgps.Record(now().Add(-30*time.Second), 500)))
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
	send(t, &simgps.GPS{Addr: e.addr, IMEI: imei2}, simgps.Packet(simgps.Record(h, 520)))
	send(t, &simgps.GPS{Addr: e.addr, IMEI: imei1}, simgps.Packet(simgps.Record(h.Add(-10*time.Second), 480)))
	e.drain(t)
	if e.count(t, `select count(distinct device_id) from reading`) != 2 || e.count(t, `select count(*) from reading_state`) != 1 ||
		e.count(t, `select count(*) from reading_state where value = 5.2::real`) != 1 {
		t.Fatal("the second listening overwrote the first or duplicated the state")
	}
}

// An installed sensor not registered: it is not lost or attributed to anyone, and linking it recovers it.
func TestUnlinkedSlotRecovers(t *testing.T) {
	e := setup(t)
	g := &simgps.GPS{Addr: e.addr, IMEI: imei1}
	send(t, g, simgps.Packet(simgps.Record(now().Add(-time.Minute), 500), simgps.Record(now(), 510)))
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
	g := &simgps.GPS{Addr: e.addr, IMEI: imei1}
	send(t, g, simgps.Packet(simgps.Record(now(), 500), simgps.Record(cutover.Add(-time.Minute), 1400)))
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
