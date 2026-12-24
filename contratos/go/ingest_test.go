package contratos

import (
	"bytes"
	"context"
	"encoding/hex"
	"io"
	"net"
	"testing"
	"time"
)

type registro struct{}

func (registro) Lookup(context.Context, string) (int64, error) { return 1, nil }

type crudo struct{ tramas [][]byte }

func (c *crudo) SavePacket(_ context.Context, p RawPacket) (int64, error) {
	c.tramas = append(c.tramas, p.Bytes)
	return 1, nil
}

type reloj struct{}

func (reloj) Now() time.Time { return time.Now().UTC() }

// Un GPS con «Network ping» manda 0xFF entre tramas. No es una trama ni debe costar la conexión.
func TestPingNoRompeLaTrama(t *testing.T) {
	for _, c := range []struct {
		pings int
		ok    bool
	}{{0, true}, {1, true}, {5, true}, {1000, false}} {
		gps, srv := net.Pipe()
		st := &crudo{}
		fin := make(chan struct{})
		go func() {
			Ingest{Devices: registro{}, Raw: st, Clock: reloj{}, MaxFrame: 1300, SaveFor: time.Second, Idle: 2 * time.Second}.Handle(context.Background(), srv)
			close(fin)
		}()
		gps.SetDeadline(time.Now().Add(3 * time.Second))
		gps.Write(append([]byte{0, 15}, "356307042441013"...))
		io.ReadFull(gps, make([]byte, 1))
		trama, _ := hex.DecodeString(oficial8E)
		for vuelta := 0; vuelta < 2; vuelta++ { // antes de la primera trama y entre dos
			gps.Write(bytes.Repeat([]byte{0xFF}, c.pings))
			gps.Write(trama)
			ack := make([]byte, 4)
			_, err := io.ReadFull(gps, ack)
			if ok := err == nil && ack[3] == 1; ok != c.ok {
				t.Fatalf("%d pings, trama %d: ack %v, error %v", c.pings, vuelta, ack, err)
			}
		}
		gps.Close()
		<-fin
		if c.ok && (len(st.tramas) != 2 || !bytes.Equal(st.tramas[1], trama)) {
			t.Fatalf("%d pings: %d tramas guardadas", c.pings, len(st.tramas))
		}
	}
}
