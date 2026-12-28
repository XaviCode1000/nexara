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
	Devices     DeviceRegistry
	Raw         RawStore
	Clock       Clock
	MaxFrame    int           // memory limit per frame
	SaveFor     time.Duration // time allowed to save before going silent and closing
	Idle        time.Duration
	ImeiTimeout time.Duration             // handshake deadline; 0 falls back to Idle (production: 10s, DL-35)
	Limits      *ConnectionLimits         // accept-time connection caps; nil means no cap
	OnEvent     func(kind, detail string) // metrics; never blocks
}

func (s Ingest) event(k, d string) {
	if s.OnEvent != nil {
		s.OnEvent(k, d)
	}
}

// Handle serves a connection. Fixed order: read → validate → save → acknowledge.
func (s Ingest) Handle(ctx context.Context, c net.Conn) {
	defer func() { _ = c.Close() }()
	imei, ok := s.readImei(c)
	if !ok {
		return
	}
	dev, ok := s.lookupDevice(ctx, c, imei)
	if !ok {
		return
	}
	s.serveFrames(ctx, c, dev, imei)
}

func (s Ingest) readImei(c net.Conn) (string, bool) {
	var l [2]byte
	timeout := s.ImeiTimeout
	if timeout == 0 {
		timeout = s.Idle
	}
	_ = c.SetDeadline(time.Now().Add(timeout))
	if _, err := io.ReadFull(c, l[:]); err != nil {
		return "", false
	}
	n := binary.BigEndian.Uint16(l[:])
	if n != 15 {
		s.event("invalid_imei", c.RemoteAddr().String())
		return "", false
	}
	imei := make([]byte, n)
	if _, err := io.ReadFull(c, imei); err != nil {
		return "", false
	}
	if !ValidImei(string(imei)) {
		s.event("invalid_imei", c.RemoteAddr().String())
		return "", false
	}
	return string(imei), true
}

// ValidImei reports whether s is the 15-digit IMEI the Teltonika handshake
// carries. The reader uses it, and so does the tracker that peeks at the
// handshake before the handler sees it.
func ValidImei(s string) bool {
	if len(s) != 15 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (s Ingest) lookupDevice(ctx context.Context, c net.Conn, imei string) (int64, bool) {
	lctx, stop := context.WithTimeout(ctx, s.SaveFor)
	dev, err := s.Devices.Lookup(lctx, imei)
	stop()
	if errors.Is(err, ErrUnknownDevice) {
		s.event("unknown_imei", imei)
		s.recordUnknown(ctx, c, imei)
		_, _ = c.Write([]byte{0x00})
		return 0, false
	}
	if err != nil { // the database does not respond: this is not a rejection
		s.event("database_down", err.Error())
		return 0, false
	}
	_, _ = c.Write([]byte{0x01})
	return dev, true
}

// recordUnknown stores the attempt (IMEI, IP, time, counter; no telemetry)
// when the registry supports it. A failure does not change the response. The
// caller context may already be canceled (lookup timeout, drain window): the
// attempt is still recorded, bounded by SaveFor.
func (s Ingest) recordUnknown(ctx context.Context, c net.Conn, imei string) {
	rec, ok := s.Devices.(UnknownImeiRecorder)
	if !ok {
		return
	}
	rctx, stop := context.WithTimeout(context.WithoutCancel(ctx), s.SaveFor)
	defer stop()
	_ = rec.RecordUnknown(rctx, imei, RemoteIP(c.RemoteAddr()), s.Clock.Now())
}

func (s Ingest) serveFrames(ctx context.Context, c net.Conn, dev int64, imei string) {
	bad := 0
	for {
		_ = c.SetDeadline(time.Now().Add(s.Idle))
		b, err := s.readFrame(c)
		if err != nil {
			if errors.Is(err, ErrTooLong) {
				s.event("frame_too_long", imei)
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
		if !s.saveFrame(ctx, c, dev, b, recs, codec) {
			return
		}
	}
}

func (s Ingest) saveFrame(ctx context.Context, c net.Conn, dev int64, b []byte, recs int, codec string) bool {
	sctx, stop := context.WithTimeout(ctx, s.SaveFor)
	_, err := s.Raw.SavePacket(sctx, RawPacket{DeviceID: dev, Protocol: codec, Records: recs, Bytes: b, ReceivedAt: s.Clock.Now()})
	stop()
	if err != nil {
		s.event("database_down", err.Error())
		return false // silence: neither 0 nor partial ACK
	}
	var ack [4]byte
	binary.BigEndian.PutUint32(ack[:], uint32(recs))
	if _, err := c.Write(ack[:]); err != nil {
		return false // saved without acknowledging: the resend is discarded by hash
	}
	return true
}

func (s Ingest) readFrame(c net.Conn) ([]byte, error) {
	h := make([]byte, 8)
	// With «Network ping» enabled, the device sends a lone 0xFF between frames to keep the link alive.
	// Each ping renews the connection deadline (a device may ping for 30+ minutes
	// between frames); the cap stops anyone from occupying it with pings alone forever.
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
		_ = c.SetDeadline(time.Now().Add(s.Idle)) // a ping is a sign of life: renew (H1-06)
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
