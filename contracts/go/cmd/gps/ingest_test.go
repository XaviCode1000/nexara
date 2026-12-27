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
		case err := <-done:
			if err != nil {
				t.Errorf("serveIngest: %v", err)
			}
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

// H1-06: a normal stop finishes the save it has in hand (ACK arrives) and the
// process exits well within 10s; acknowledged=saved. The stop runs in its own
// goroutine so the ACK read never waits behind it.
func TestIngestGracefulStopFinishesSave(t *testing.T) {
	imei := simgps.IMEI(7)
	st := &fakeStore{known: map[string]int64{imei: 7}, saveDelay: 300 * time.Millisecond}
	addr, stop := startTestServer(t, st, 30*time.Second, 5*time.Second, 2*time.Second, nil)

	c := dialGPS(t, addr, imei)
	defer func() { _ = c.Close() }()
	frame := simgps.Packet(simgps.Record(time.Now().UTC(), 2100))
	if _, err := c.Write(frame); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // the save is in flight now

	stopped := make(chan time.Time, 1)
	start := time.Now()
	go func() {
		stop()
		stopped <- time.Now()
	}()

	_ = c.SetReadDeadline(time.Now().Add(9 * time.Second))
	var ack [4]byte
	if _, err := io.ReadFull(c, ack[:]); err != nil {
		t.Fatalf("no ACK after stop: %v", err)
	}
	if got := binary.BigEndian.Uint32(ack[:]); got != 1 || st.savedCount() != 1 {
		t.Fatalf("ack=%d saved=%d, want 1/1 (acknowledged=saved)", got, st.savedCount())
	}
	select {
	case at := <-stopped:
		if elapsed := at.Sub(start); elapsed > 9*time.Second {
			t.Fatalf("stop took %v, want < 10s (ACK already received)", elapsed)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server did not stop within 10s")
	}
}

// H1-06 / CC-8: the same IMEI on a second connection wins; the old connection
// is closed, the takeover is recorded and both frames end up saved.
func TestIngestSameImeiTakeover(t *testing.T) {
	imei := simgps.IMEI(9)
	st := &fakeStore{known: map[string]int64{imei: 9}}
	var mu sync.Mutex
	var takeovers []string
	addr, stop := startTestServer(t, st, 30*time.Second, 5*time.Second, 2*time.Second, func(s string) {
		mu.Lock()
		takeovers = append(takeovers, s)
		mu.Unlock()
	})
	defer stop()

	c1 := dialGPS(t, addr, imei)
	defer func() { _ = c1.Close() }()
	sendFrame(t, c1)

	c2 := dialGPS(t, addr, imei)
	defer func() { _ = c2.Close() }()
	sendFrame(t, c2)

	_ = c1.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := c1.Read(make([]byte, 1)); err == nil {
		t.Fatal("old connection still open after takeover")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(takeovers) != 1 || takeovers[0] != imei {
		t.Fatalf("takeovers=%v, want [%s]", takeovers, imei)
	}
	if st.savedCount() != 2 {
		t.Fatalf("saved=%d, want 2", st.savedCount())
	}
}

// H1-06: a device that only sends pings stays connected past Idle (each ping
// renews the deadline) and can still send a real frame afterwards. Scaled
// down: Idle=250ms, 8 pings 75ms apart (600ms without a frame).
func TestIngestPingKeepsAlive(t *testing.T) {
	imei := simgps.IMEI(11)
	st := &fakeStore{known: map[string]int64{imei: 11}}
	addr, stop := startTestServer(t, st, 250*time.Millisecond, 2*time.Second, time.Second, nil)
	defer stop()

	c := dialGPS(t, addr, imei)
	defer func() { _ = c.Close() }()
	for i := 0; i < 8; i++ {
		if _, err := c.Write([]byte{0xFF}); err != nil {
			t.Fatalf("ping %d: %v", i, err)
		}
		time.Sleep(75 * time.Millisecond)
	}
	sendFrame(t, c)
}
