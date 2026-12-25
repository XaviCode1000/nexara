package contracts

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"time"
)

var (
	ErrCRC         = errors.New("bad crc")
	ErrCount       = errors.New("inconsistent record count")
	ErrTooLong     = errors.New("frame too long")
	ErrUnsupported = errors.New("unsupported codec")
)

func crc16IBM(b []byte) uint16 {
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

// Codec8E decodes Codec 8 Extended. The AVL → channel mapping is configuration,
// not code: another GPS model uses another table.
type Codec8E struct {
	SensorMAC func(deviceID int64, slot int) string
}

func (Codec8E) Version() string { return "1.0.0" }

type reader struct {
	b   []byte
	i   int
	err error
}

func (r *reader) n(k int) uint64 {
	if r.err != nil {
		return 0
	}
	if r.i+k > len(r.b) {
		r.err = errors.New("truncated record")
		return 0
	}
	var v uint64
	for _, x := range r.b[r.i : r.i+k] {
		v = v<<8 | uint64(x)
	}
	r.i += k
	return v
}

func (d Codec8E) Decode(p RawPacket) (out []Record, err error) {
	b := p.Bytes
	if len(b) < 15 || b[8] != 0x8E {
		return nil, ErrUnsupported
	}
	r := &reader{b: b[:len(b)-5], i: 10} // without the trailing counter or CRC
	for k := 0; k < int(b[9]); k++ {
		start := r.i
		rec := Record{DeviceID: p.DeviceID, DeviceTime: time.UnixMilli(int64(r.n(8))).UTC()}
		r.n(1) // priority
		rec.Lon = float64(int32(r.n(4))) / 1e7
		rec.Lat = float64(int32(r.n(4))) / 1e7
		r.n(2) // altitude
		r.n(2) // heading
		rec.Satellites = int(r.n(1))
		rec.SpeedKmh = int(r.n(2))
		r.n(2) // event
		r.n(2) // IO total
		for _, size := range []int{1, 2, 4, 8, 0} {
			for c := r.n(2); c > 0 && r.err == nil; c-- {
				id, sz := int(r.n(2)), size
				if sz == 0 { // variable length
					r.i += int(r.n(2))
					continue
				}
				v := r.n(sz)
				if m, ok := d.channel(id, v); ok {
					rec.Measurements = append(rec.Measurements, m)
				}
			}
		}
		if r.err != nil || r.i > len(r.b) {
			return nil, fmt.Errorf("record %d: %w", k, errors.Join(r.err, errors.New("length")))
		}
		h := sha256.Sum256(b[start:r.i])
		copy(rec.Hash[:], h[:16])
		out = append(out, rec)
	}
	return out, nil
}

func (d Codec8E) channel(id int, v uint64) (Measurement, bool) {
	switch {
	case id >= 10800 && id <= 10803: // EYE temperature, x0.01 °C signed
		m := Measurement{Channel: "temperature", Slot: id - 10799, Quality: Valid, Value: float64(int16(v)) / 100}
		if raw := int16(v); raw == 25000 || raw == 25001 { // error codes, not 250 °C
			m.Value, m.Quality, m.ErrorCode = 0, SensorError, strconv.Itoa(int(raw))
		}
		return m, true
	case id == 239:
		return Measurement{Channel: "ignition", Value: float64(v), Quality: Valid}, true
	}
	return Measurement{}, false
}

// CheckFrame validates the CRC and counters. It does not decode: that happens after the ACK.
func CheckFrame(b []byte) (records int, codec string, err error) {
	body := b[8 : len(b)-4]
	if uint32(crc16IBM(body)) != binary.BigEndian.Uint32(b[len(b)-4:]) {
		return 0, "", ErrCRC
	}
	if body[1] != body[len(body)-1] {
		return 0, "", ErrCount
	}
	switch body[0] {
	case 0x08:
		codec = "codec8"
	case 0x8E:
		codec = "codec8e"
	default: // correct CRC: it is saved and acknowledged, or the device would resend it forever
		codec = fmt.Sprintf("unknown_0x%02x", body[0])
	}
	return int(body[1]), codec, nil
}
