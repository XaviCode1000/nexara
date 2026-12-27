package main

import (
	"net"
	"testing"

	"contracts/internal/simgps"
)

func handshake(imei string) []byte {
	return append([]byte{0, 15}, imei...)
}

// A 15-byte handshake that is not all digits never reaches the tracker: the
// handler rejects it, so it must not create a takeover or a clone alert.
func TestTrackerIgnoresNonDigitImei(t *testing.T) {
	var takeovers []string
	tr := newTracker(func(imei string) { takeovers = append(takeovers, imei) }, nil)

	bad := handshake("12345678901234X")
	var conns []*trackedConn
	for i := 0; i < 2; i++ {
		c, s := net.Pipe()
		t.Cleanup(func() { _ = c.Close(); _ = s.Close() })
		conns = append(conns, tr.wrap(c).(*trackedConn))
		conns[i].observe(bad)
	}
	if len(takeovers) != 0 {
		t.Fatalf("takeovers=%v, want none for a non-digit handshake", takeovers)
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if len(tr.byIMEI) != 0 || len(tr.takeovers) != 0 {
		t.Fatalf("byIMEI=%d takeovers=%d, want both empty", len(tr.byIMEI), len(tr.takeovers))
	}
}

// CC-8: three takeovers of the same IMEI within a minute raise the clone
// alert and drop the counter, so the table does not keep an empty key.
func TestTrackerTakeoverAlertDropsKey(t *testing.T) {
	imei := simgps.IMEI(7)
	var takeovers, alerts int
	tr := newTracker(func(string) { takeovers++ }, func(string) { alerts++ })

	for i := 0; i < 4; i++ {
		c, s := net.Pipe()
		t.Cleanup(func() { _ = c.Close(); _ = s.Close() })
		tr.wrap(c).(*trackedConn).observe(handshake(imei))
	}
	if takeovers != 3 || alerts != 1 {
		t.Fatalf("takeovers=%d alerts=%d, want 3/1", takeovers, alerts)
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if _, ok := tr.takeovers[imei]; ok {
		t.Fatal("takeover table kept the key after the alert")
	}
}
