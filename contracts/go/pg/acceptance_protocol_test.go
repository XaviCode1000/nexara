package pg

import (
	"encoding/binary"
	"testing"
	"time"
)

func TestLostAckDoesNotDuplicate(t *testing.T) {
	e := setup(t)
	g := &gps{addr: e.addr, imei: imei1}
	p := packet(record(now(), 450))
	if g.login() != nil {
		t.Fatal()
	}
	_, _ = g.c.Write(p)
	_ = g.c.Close() // does not read the ACK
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
