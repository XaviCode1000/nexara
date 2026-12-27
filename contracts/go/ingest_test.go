package contracts

import (
	"bytes"
	"context"
	"encoding/hex"
	"io"
	"net"
	"testing"
	"time"
)

type registry struct{}

func (registry) Lookup(context.Context, string) (int64, error) { return 1, nil }

type rawStore struct{ frames [][]byte }

func (c *rawStore) SavePacket(_ context.Context, p RawPacket) (int64, error) {
	c.frames = append(c.frames, p.Bytes)
	return 1, nil
}

type clock struct{}

func (clock) Now() time.Time { return time.Now().UTC() }

// A GPS with «Network ping» sends 0xFF between frames. It is not a frame and must not cost the connection.
func TestPingDoesNotBreakFrame(t *testing.T) {
	for _, c := range []struct {
		pings int
		ok    bool
	}{{0, true}, {1, true}, {5, true}, {1000, false}} {
		gps, srv := net.Pipe()
		st := &rawStore{}
		done := make(chan struct{})
		go func() {
			Ingest{Devices: registry{}, Raw: st, Clock: clock{}, MaxFrame: 1300, SaveFor: time.Second, Idle: 2 * time.Second}.Handle(context.Background(), srv)
			close(done)
		}()
		_ = gps.SetDeadline(time.Now().Add(3 * time.Second))
		_, _ = gps.Write(append([]byte{0, 15}, "356307042441013"...))
		_, _ = io.ReadFull(gps, make([]byte, 1))
		frame, _ := hex.DecodeString(official8E)
		for round := 0; round < 2; round++ { // before the first frame and between two
			_, _ = gps.Write(bytes.Repeat([]byte{0xFF}, c.pings))
			_, _ = gps.Write(frame)
			ack := make([]byte, 4)
			_, err := io.ReadFull(gps, ack)
			if ok := err == nil && ack[3] == 1; ok != c.ok {
				t.Fatalf("%d pings, frame %d: ack %v, error %v", c.pings, round, ack, err)
			}
		}
		_ = gps.Close()
		<-done
		if c.ok && (len(st.frames) != 2 || !bytes.Equal(st.frames[1], frame)) {
			t.Fatalf("%d pings: %d frames saved", c.pings, len(st.frames))
		}
	}
}

// A device that only pings (every minute on real hardware, «Network ping») must
// stay connected past Idle: each ping renews the deadline. Scaled down here:
// Idle=300ms, 8 pings 80ms apart (640ms total), then a real frame is ACKed.
func TestPingRenewsIdleDeadline(t *testing.T) {
	gps, srv := net.Pipe()
	st := &rawStore{}
	done := make(chan struct{})
	go func() {
		Ingest{Devices: registry{}, Raw: st, Clock: clock{}, MaxFrame: 1300, SaveFor: time.Second, Idle: 300 * time.Millisecond}.Handle(context.Background(), srv)
		close(done)
	}()
	_ = gps.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = gps.Write(append([]byte{0, 15}, "356307042441013"...))
	_, _ = io.ReadFull(gps, make([]byte, 1))
	for i := 0; i < 8; i++ {
		_, _ = gps.Write([]byte{0xFF})
		time.Sleep(80 * time.Millisecond)
	}
	frame, _ := hex.DecodeString(official8E)
	_, _ = gps.Write(frame)
	ack := make([]byte, 4)
	if _, err := io.ReadFull(gps, ack); err != nil || ack[3] != 1 {
		t.Fatalf("after ping-only period: ack=%v err=%v", ack, err)
	}
	_ = gps.Close()
	<-done
	if len(st.frames) != 1 {
		t.Fatalf("frames saved = %d, want 1", len(st.frames))
	}
}

// DL-35: whoever does not send their IMEI within ImeiTimeout is closed, even
// with a long Idle. Zero ImeiTimeout keeps the old Idle behaviour.
func TestImeiTimeoutSeparateFromIdle(t *testing.T) {
	gps, srv := net.Pipe()
	done := make(chan struct{})
	go func() {
		Ingest{Devices: registry{}, Raw: &rawStore{}, Clock: clock{}, MaxFrame: 1300, SaveFor: time.Second, Idle: 30 * time.Second, ImeiTimeout: 120 * time.Millisecond}.Handle(context.Background(), srv)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("handler did not close after the IMEI timeout")
	}
	_ = gps.Close()
}
