// Package simgps simulates Teltonika GPS devices speaking Codec 8 Extended to
// the ingestion port. It is the device the acceptance tests already used, moved
// out of package pg so the tests and the simulator share one implementation.
package simgps

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"time"
)

// The device retries until the server acknowledges its frame.
const (
	MaxAttempts = 200
	RetryWait   = 100 * time.Millisecond
)

// ErrRejected is the 0x00 answer to an unknown IMEI.
var ErrRejected = errors.New("0x00")

// Fixed position used by the acceptance tests: 3.1852 E, 36.7201 N.
const (
	DefaultLonE7 int32 = 31852000
	DefaultLatE7 int32 = 367201000
)

// CRC is CRC16-IBM (polynomial 0xA001), the checksum Codec 8 Extended frames carry.
func CRC(b []byte) uint16 {
	var c uint16
	for _, x := range b {
		c ^= uint16(x)
		for i := 0; i < 8; i++ {
			if c&1 != 0 {
				c = c>>1 ^ 0xA001
			} else {
				c >>= 1
			}
		}
	}
	return c
}

// Point is one measurement: position in degrees x 1e7 and temperature in centi-degrees.
type Point struct {
	At        time.Time
	LonE7     int32
	LatE7     int32
	TempCenti int16
}

// Record encodes one record with the default position and a temperature.
func Record(at time.Time, tempCenti int16) []byte {
	return Point{At: at, LonE7: DefaultLonE7, LatE7: DefaultLatE7, TempCenti: tempCenti}.Encode()
}

// Encode builds one Codec 8 Extended record: temperature in AVL IO 10800.
func (p Point) Encode() []byte {
	b := binary.BigEndian.AppendUint64(nil, uint64(p.At.UnixMilli()))
	b = append(b, 0) // priority
	b = binary.BigEndian.AppendUint32(b, uint32(p.LonE7))
	b = binary.BigEndian.AppendUint32(b, uint32(p.LatE7))
	b = append(b, 0, 100, 0, 90, 10, 0, 60, 0, 0, 0, 1, 0, 0, 0, 1) // altitude 100 m, heading 90, 10 satellites, 60 km/h, event 0, one 2-byte IO
	b = binary.BigEndian.AppendUint16(b, 10800)
	b = binary.BigEndian.AppendUint16(b, uint16(p.TempCenti))
	return append(b, 0, 0, 0, 0, 0, 0) // empty 4, 8 and variable-length IO groups
}

// Packet wraps records in one Codec 8 Extended frame: preamble, length, body, CRC.
func Packet(rs ...[]byte) []byte {
	body := []byte{0x8E, byte(len(rs))}
	for _, r := range rs {
		body = append(body, r...)
	}
	body = append(body, byte(len(rs)))
	p := append(make([]byte, 4), binary.BigEndian.AppendUint32(nil, uint32(len(body)))...)
	p = append(p, body...)
	return binary.BigEndian.AppendUint32(p, uint32(CRC(body)))
}

// GPS behaves like a device: if it does not receive the correct ACK, it closes,
// reconnects and resends the SAME bytes.
type GPS struct {
	Addr, IMEI string
	C          net.Conn
	Acked      atomic.Int64
	Resent     atomic.Int64
}

// Login sends the IMEI and accepts only the 0x01 answer.
func (g *GPS) Login() error {
	c, err := net.DialTimeout("tcp", g.Addr, time.Second)
	if err != nil {
		return err
	}
	_, _ = c.Write(append([]byte{0, 15}, g.IMEI...))
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var r [1]byte
	if _, err := io.ReadFull(c, r[:]); err != nil {
		_ = c.Close()
		return err
	}
	if r[0] != 1 {
		_ = c.Close()
		return ErrRejected
	}
	g.C = c
	return nil
}

// Try writes one frame and reports whether its record-count ACK arrived.
func (g *GPS) Try(p []byte) bool {
	if g.C == nil && g.Login() != nil {
		return false
	}
	_, _ = g.C.Write(p)
	_ = g.C.SetReadDeadline(time.Now().Add(3 * time.Second))
	var a [4]byte
	if _, err := io.ReadFull(g.C, a[:]); err != nil || int(binary.BigEndian.Uint32(a[:])) != int(p[9]) {
		_ = g.C.Close()
		g.C = nil
		return false
	}
	g.Acked.Add(int64(p[9]))
	return true
}

// Send writes one frame until its ACK arrives or the attempts run out.
func (g *GPS) Send(p []byte) error {
	for i := 0; i < MaxAttempts; i++ {
		if g.Try(p) {
			return nil
		}
		g.Resent.Add(1)
		time.Sleep(RetryWait)
	}
	return fmt.Errorf("no ACK after %d attempts", MaxAttempts)
}

// Ping sends the lone 0xFF keepalive byte. It has no ACK.
func (g *GPS) Ping() error {
	if g.C == nil {
		if err := g.Login(); err != nil {
			return err
		}
	}
	_, err := g.C.Write([]byte{0xFF})
	return err
}

// Reconnect drops the connection so the next frame logs in again.
func (g *GPS) Reconnect() {
	if g.C != nil {
		_ = g.C.Close()
		g.C = nil
	}
}

// Close drops the connection.
func (g *GPS) Close() { g.Reconnect() }
