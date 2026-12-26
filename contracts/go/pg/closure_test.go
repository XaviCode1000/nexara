package pg

import (
	"context"
	"contracts/internal/simgps"
	"encoding/binary"
	"testing"
)

// A coordinate survives the trip through float64 unchanged: what is stored is rounded, not truncated (H1-04).
func TestPositionIsRoundedNotTruncated(t *testing.T) {
	e := setup(t)
	g := &simgps.GPS{Addr: e.addr, IMEI: imei1}
	r := simgps.Record(now(), 450)
	raw := int32(-8041801) // -8.041801: truncating would store -8041800
	binary.BigEndian.PutUint32(r[9:13], uint32(raw))
	send(t, g, simgps.Packet(r))
	if res := e.drain(t); res.New != 1 {
		t.Fatalf("%+v", res)
	}
	var lon int32
	if err := e.adm.QueryRow(context.Background(), `select lon from position`).Scan(&lon); err != nil {
		t.Fatal(err)
	}
	if lon != -8041801 {
		t.Fatalf("lon = %d, want -8041801", lon)
	}
}
