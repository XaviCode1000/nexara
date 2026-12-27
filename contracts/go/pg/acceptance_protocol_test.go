package pg

import (
	"contracts/internal/simgps"
	"encoding/binary"
	"testing"
	"time"
)

func TestLostAckDoesNotDuplicate(t *testing.T) {
	e := setup(t)
	g := &simgps.GPS{Addr: e.addr, IMEI: imei1}
	p := simgps.Packet(simgps.Record(now(), 450))
	if g.Login() != nil {
		t.Fatal()
	}
	_, _ = g.C.Write(p)
	_ = g.C.Close() // does not read the ACK
	g.C = nil
	for e.count(t, `select count(*) from security.raw_packet`) < 1 {
		time.Sleep(20 * time.Millisecond)
	}
	send(t, g, p)
	send(t, g, simgps.Packet(simgps.Record(now().Add(-10*time.Second), 440), p[10:len(p)-5])) // regrouped into another frame
	r := e.drain(t)
	if r.New != 2 || r.Duplicate != 2 || e.count(t, `select count(*) from security.raw_packet`) != 3 {
		t.Fatalf("%+v", r)
	}
}

func TestCorruptFrameNoAckAndUndecodableWithAck(t *testing.T) {
	e := setup(t)
	g := &simgps.GPS{Addr: e.addr, IMEI: imei1}
	p := simgps.Packet(simgps.Record(now(), 450))
	bad := append([]byte(nil), p...)
	bad[20] ^= 0xFF
	if g.Try(bad) {
		t.Fatal("ACK for a frame with a bad CRC")
	}
	weird := append([]byte{0, 0, 0, 0, 0, 0, 0, 5}, 0x77, 1, 9, 9, 1)
	weird = binary.BigEndian.AppendUint32(weird, uint32(simgps.CRC(weird[8:])))
	send(t, g, weird)
	send(t, g, p)
	if r := e.drain(t); r.New != 1 {
		t.Fatalf("an unknown codec blocked the rest: %+v", r)
	}
	if e.count(t, `select count(*) from security.raw_packet where error is not null`) != 1 {
		t.Fatal("it was not left flagged for review")
	}
}
