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
