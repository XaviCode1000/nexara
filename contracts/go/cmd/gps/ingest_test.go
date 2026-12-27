package main

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"contracts"
	"contracts/internal/simgps"
)

// fakeStore is an in-memory DeviceRegistry+RawStore for the process tests.
type fakeStore struct {
	mu        sync.Mutex
	known     map[string]int64
	saved     int
	saveDelay time.Duration
}

func (s *fakeStore) Lookup(_ context.Context, imei string) (int64, error) {
	if id, ok := s.known[imei]; ok {
		return id, nil
	}
	return 0, contracts.ErrUnknownDevice
}

func (s *fakeStore) SavePacket(ctx context.Context, _ contracts.RawPacket) (int64, error) {
	if s.saveDelay > 0 {
		select {
		case <-time.After(s.saveDelay):
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	s.mu.Lock()
	s.saved++
	s.mu.Unlock()
	return 1, nil
}

func (s *fakeStore) savedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saved
}

func startTestServer(t *testing.T, st *fakeStore, idle, imeiTimeout, drain time.Duration, onTakeover func(string)) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ing := contracts.Ingest{
		Devices: st, Raw: st, Clock: realClock{},
		MaxFrame: 1300, SaveFor: 5 * time.Second, Idle: idle, ImeiTimeout: imeiTimeout,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveIngest(ctx, ln, ing, newTracker(onTakeover, nil), drain) }()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("server did not stop within 10s")
		}
	}
	return ln.Addr().String(), stop
}

func dialGPS(t *testing.T, addr, imei string) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(append([]byte{0, 15}, imei...)); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	var r [1]byte
	if _, err := io.ReadFull(c, r[:]); err != nil || r[0] != 1 {
		t.Fatalf("login for %s: reply=%v err=%v", imei, r[0], err)
	}
	_ = c.SetReadDeadline(time.Time{})
	return c
}

func sendFrame(t *testing.T, c net.Conn) {
	t.Helper()
	frame := simgps.Packet(simgps.Record(time.Now().UTC(), 2100))
	_ = c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, err := c.Write(frame); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	var ack [4]byte
	if _, err := io.ReadFull(c, ack[:]); err != nil {
		t.Fatal(err)
	}
	if got := binary.BigEndian.Uint32(ack[:]); got != 1 {
		t.Fatalf("ack=%d want 1", got)
	}
	_ = c.SetReadDeadline(time.Time{})
}
