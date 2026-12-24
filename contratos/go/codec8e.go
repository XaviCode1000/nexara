package contratos

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"time"
)

var (
	ErrCRC         = errors.New("crc incorrecto")
	ErrCount       = errors.New("número de registros incoherente")
	ErrTooLong     = errors.New("trama demasiado larga")
	ErrUnsupported = errors.New("códec no admitido")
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

// Codec8E decodifica Codec 8 Extended. La correspondencia AVL → canal es configuración,
// no código: otro modelo de GPS usa otra tabla.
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
		r.err = errors.New("registro truncado")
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
	r := &reader{b: b[:len(b)-5], i: 10} // sin contador final ni CRC
	for k := 0; k < int(b[9]); k++ {
		start := r.i
		rec := Record{DeviceID: p.DeviceID, DeviceTime: time.UnixMilli(int64(r.n(8))).UTC()}
		r.n(1) // prioridad
		rec.Lon = float64(int32(r.n(4))) / 1e7
		rec.Lat = float64(int32(r.n(4))) / 1e7
		r.n(2) // altitud
		r.n(2) // rumbo
		rec.Satellites = int(r.n(1))
		rec.SpeedKmh = int(r.n(2))
		r.n(2) // evento
		r.n(2) // total de IO
		for _, size := range []int{1, 2, 4, 8, 0} {
			for c := r.n(2); c > 0 && r.err == nil; c-- {
				id, sz := int(r.n(2)), size
				if sz == 0 { // longitud variable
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
			return nil, fmt.Errorf("registro %d: %w", k, errors.Join(r.err, errors.New("longitud")))
		}
		h := sha256.Sum256(b[start:r.i])
		copy(rec.Hash[:], h[:16])
		out = append(out, rec)
	}
	return out, nil
}

func (d Codec8E) channel(id int, v uint64) (Measurement, bool) {
	switch {
	case id >= 10800 && id <= 10803: // temperatura EYE, x0,01 °C con signo
		m := Measurement{Channel: "temperature", Slot: id - 10799, Quality: Valid, Value: float64(int16(v)) / 100}
		if raw := int16(v); raw == 25000 || raw == 25001 { // códigos de error, no 250 °C
			m.Value, m.Quality, m.ErrorCode = 0, SensorError, strconv.Itoa(int(raw))
		}
		return m, true
	case id == 239:
		return Measurement{Channel: "ignition", Value: float64(v), Quality: Valid}, true
	}
	return Measurement{}, false
}

// CheckFrame valida CRC y contadores. No decodifica: eso va después del ACK.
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
	default: // CRC correcto: se guarda y se confirma, o el equipo lo reenviaría sin fin
		codec = fmt.Sprintf("unknown_0x%02x", body[0])
	}
	return int(body[1]), codec, nil
}
