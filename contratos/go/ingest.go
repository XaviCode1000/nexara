package contratos

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"time"
)

var ErrUnknownDevice = errors.New("imei desconocido")

const maxPings = 64 // entre dos tramas

type Ingest struct {
	Devices  DeviceRegistry
	Raw      RawStore
	Clock    Clock
	MaxFrame int           // tope de memoria por trama
	SaveFor  time.Duration // plazo para guardar antes de callar y cerrar
	Idle     time.Duration
	OnEvent  func(kind, detail string) // métricas; nunca bloquea
}

func (s Ingest) event(k, d string) {
	if s.OnEvent != nil {
		s.OnEvent(k, d)
	}
}

// Handle atiende una conexión. Orden fijo: leer → validar → guardar → confirmar.
func (s Ingest) Handle(ctx context.Context, c net.Conn) {
	defer c.Close()
	var l [2]byte
	c.SetDeadline(time.Now().Add(s.Idle))
	if _, err := io.ReadFull(c, l[:]); err != nil {
		return
	}
	n := binary.BigEndian.Uint16(l[:])
	if n != 15 {
		s.event("imei_invalido", c.RemoteAddr().String())
		return
	}
	imei := make([]byte, n)
	if _, err := io.ReadFull(c, imei); err != nil {
		return
	}
	for _, x := range imei {
		if x < '0' || x > '9' {
			s.event("imei_invalido", c.RemoteAddr().String())
			return
		}
	}
	lctx, stop := context.WithTimeout(ctx, s.SaveFor)
	dev, err := s.Devices.Lookup(lctx, string(imei))
	stop()
	if errors.Is(err, ErrUnknownDevice) {
		s.event("imei_desconocido", string(imei))
		c.Write([]byte{0x00})
		return
	}
	if err != nil { // la base no responde: no es un rechazo
		s.event("base_caida", err.Error())
		return
	}
	c.Write([]byte{0x01})
	bad := 0
	for {
		c.SetDeadline(time.Now().Add(s.Idle))
		b, err := s.readFrame(c)
		if err != nil {
			if errors.Is(err, ErrTooLong) {
				s.event("trama_larga", string(imei))
			}
			return
		}
		recs, codec, err := CheckFrame(b)
		if err != nil {
			s.event("trama_invalida", err.Error())
			if bad++; bad >= 3 {
				return
			}
			continue // sin ACK: el equipo conserva el dato
		}
		bad = 0
		sctx, stop := context.WithTimeout(ctx, s.SaveFor)
		_, err = s.Raw.SavePacket(sctx, RawPacket{DeviceID: dev, Protocol: codec, Records: recs, Bytes: b, ReceivedAt: s.Clock.Now()})
		stop()
		if err != nil {
			s.event("base_caida", err.Error())
			return // silencio: ni 0 ni ACK parcial
		}
		var ack [4]byte
		binary.BigEndian.PutUint32(ack[:], uint32(recs))
		if _, err := c.Write(ack[:]); err != nil {
			return // guardado sin confirmar: el reenvío se descarta por huella
		}
	}
}

func (s Ingest) readFrame(c net.Conn) ([]byte, error) {
	h := make([]byte, 8)
	// Con «Network ping» activo, el equipo manda un 0xFF suelto entre tramas para mantener el enlace.
	// No renueva el plazo de la conexión, y el tope evita que alguien la ocupe solo con pings.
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
