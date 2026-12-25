package contracts

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"time"
)

var ErrUnknownDevice = errors.New("unknown imei")

const maxPings = 64 // between two frames

type Ingest struct {
	Devices  DeviceRegistry
	Raw      RawStore
	Clock    Clock
	MaxFrame int           // memory limit per frame
	SaveFor  time.Duration // time allowed to save before going silent and closing
	Idle     time.Duration
	OnEvent  func(kind, detail string) // metrics; never blocks
}

func (s Ingest) event(k, d string) {
	if s.OnEvent != nil {
		s.OnEvent(k, d)
	}
}

// Handle serves a connection. Fixed order: read → validate → save → acknowledge.
func (s Ingest) Handle(ctx context.Context, c net.Conn) {
	defer c.Close()
	var l [2]byte
	c.SetDeadline(time.Now().Add(s.Idle))
	if _, err := io.ReadFull(c, l[:]); err != nil {
		return
	}
	n := binary.BigEndian.Uint16(l[:])
	if n != 15 {
		s.event("invalid_imei", c.RemoteAddr().String())
		return
	}
	imei := make([]byte, n)
	if _, err := io.ReadFull(c, imei); err != nil {
		return
	}
	for _, x := range imei {
		if x < '0' || x > '9' {
			s.event("invalid_imei", c.RemoteAddr().String())
			return
		}
	}
	lctx, stop := context.WithTimeout(ctx, s.SaveFor)
	dev, err := s.Devices.Lookup(lctx, string(imei))
	stop()
	if errors.Is(err, ErrUnknownDevice) {
		s.event("unknown_imei", string(imei))
		c.Write([]byte{0x00})
		return
	}
	if err != nil { // the database does not respond: this is not a rejection
		s.event("database_down", err.Error())
		return
	}
	c.Write([]byte{0x01})
	bad := 0
	for {
		c.SetDeadline(time.Now().Add(s.Idle))
		b, err := s.readFrame(c)
		if err != nil {
			if errors.Is(err, ErrTooLong) {
				s.event("frame_too_long", string(imei))
			}
			return
		}
		recs, codec, err := CheckFrame(b)
		if err != nil {
			s.event("invalid_frame", err.Error())
			if bad++; bad >= 3 {
				return
			}
			continue // no ACK: the device keeps the data
		}
		bad = 0
		sctx, stop := context.WithTimeout(ctx, s.SaveFor)
		_, err = s.Raw.SavePacket(sctx, RawPacket{DeviceID: dev, Protocol: codec, Records: recs, Bytes: b, ReceivedAt: s.Clock.Now()})
		stop()
		if err != nil {
			s.event("database_down", err.Error())
			return // silence: neither 0 nor partial ACK
		}
		var ack [4]byte
		binary.BigEndian.PutUint32(ack[:], uint32(recs))
		if _, err := c.Write(ack[:]); err != nil {
			return // saved without acknowledging: the resend is discarded by hash
		}
	}
}

func (s Ingest) readFrame(c net.Conn) ([]byte, error) {
	h := make([]byte, 8)
	// With «Network ping» enabled, the device sends a lone 0xFF between frames to keep the link alive.
	// It does not renew the connection deadline, and the cap stops anyone from occupying it with pings alone.
	for i := 0; ; i++ {
		if _, err := io.ReadFull(c, h[:1]); err != nil {
			return nil, err
		}
		if h[0] != 0xFF {
			break
		}
		if i == maxPings {
			return nil, ErrTooLong
		}
	}
	if _, err := io.ReadFull(c, h[1:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint32(h[4:]))
	if binary.BigEndian.Uint32(h) != 0 || n < 3 || n > s.MaxFrame {
		return nil, ErrTooLong
	}
	b := make([]byte, 8+n+4)
	copy(b, h)
	_, err := io.ReadFull(c, b[8:])
	return b, err
}
