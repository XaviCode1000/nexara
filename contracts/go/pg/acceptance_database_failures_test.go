package pg

import (
	"context"
	"contracts/internal/simgps"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// The two failures with which Traccar confirmed data it did not save (evidencias/2026-12-23/resultados_pruebas.md).
func TestDatabaseStopped(t *testing.T) {
	e := setup(t)
	g := &simgps.GPS{Addr: e.addr, IMEI: imei1}
	t1 := now().Add(-time.Minute)
	send(t, g, simgps.Packet(simgps.Record(t1, 450)))
	pgctl(t, "-m fast stop")
	done := make(chan bool)
	go func() { send(t, g, simgps.Packet(simgps.Record(t1.Add(10*time.Second), 460))); done <- true }()
	time.Sleep(3 * time.Second)
	if g.Acked.Load() != 1 {
		t.Fatal("ACK with the database stopped")
	}
	pgctl(t, "start")
	<-done
	send(t, g, simgps.Packet(simgps.Record(t1.Add(20*time.Second), 470)))
	r := e.drain(t)
	if r.New != 3 || g.Acked.Load() != 3 {
		t.Fatalf("%+v, acknowledged %d", r, g.Acked.Load())
	}
	t.Logf("3 of 3 saved and acknowledged; %d retries during the outage", g.Resent.Load())
}

func TestDatabaseRejectsWrite(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	g := &simgps.GPS{Addr: e.addr, IMEI: imei1}
	t1 := now().Add(-time.Minute)
	send(t, g, simgps.Packet(simgps.Record(t1, 450)))
	_, _ = e.adm.Exec(ctx, `alter table security.raw_packet add constraint broken check (false) not valid`)
	if g.Try(simgps.Packet(simgps.Record(t1.Add(10*time.Second), 460))) {
		t.Fatal("ACK for a record rejected by the database")
	}
	_, _ = e.adm.Exec(ctx, `alter table security.raw_packet drop constraint broken`)
	send(t, g, simgps.Packet(simgps.Record(t1.Add(10*time.Second), 460)))
	send(t, g, simgps.Packet(simgps.Record(t1.Add(20*time.Second), 470)))
	if r := e.drain(t); r.New != 3 {
		t.Fatalf("%+v", r)
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// Kill PostgreSQL with kill -9 while 60 devices send. Nothing acknowledged may be missing.
func TestSuddenDeathUnderLoad(t *testing.T) {
	e := setup(t)
	const devices, each = 60, 40
	base := now().Add(-time.Hour)
	var wg sync.WaitGroup
	gs := make([]*simgps.GPS, devices)
	for i := range gs {
		gs[i] = &simgps.GPS{Addr: e.addr, IMEI: "35630704244" + strings.Repeat("0", 4-len(itoa(i+1))) + itoa(i+1)}
		wg.Add(1)
		go func(g *simgps.GPS) {
			defer wg.Done()
			for k := 0; k < each; k++ {
				send(t, g, simgps.Packet(simgps.Record(base.Add(time.Duration(k)*30*time.Second), 450)))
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
		acked, resent = acked+int(g.Acked.Load()), resent+int(g.Resent.Load())
	}
	r := e.drain(t)
	n := e.count(t, `select count(*) from security.record`)
	if acked != devices*each || n != acked {
		t.Fatalf("acknowledged %d, saved %d", acked, n)
	}
	t.Logf("%d acknowledged = %d saved; %d resends, %d duplicates discarded", acked, n, resent, r.Duplicate)
}

func TestUnknownImeiAndDatabaseDownDiffer(t *testing.T) {
	e := setup(t)
	if err := (&simgps.GPS{Addr: e.addr, IMEI: "999999999999999"}).Login(); !errors.Is(err, simgps.ErrRejected) {
		t.Fatal("unknown must receive 0x00:", err)
	}
	if e.count(t, `select count(*) from security.unknown_imei`) != 1 || e.count(t, `select count(*) from security.raw_packet`) != 0 {
		t.Fatal("only the attempt is saved")
	}
	pgctl(t, "-m fast stop")
	err := (&simgps.GPS{Addr: e.addr, IMEI: imei1}).Login()
	pgctl(t, "start")
	if err == nil || errors.Is(err, simgps.ErrRejected) {
		t.Fatal("with the database down it must stay silent, not reject:", err)
	}
}
