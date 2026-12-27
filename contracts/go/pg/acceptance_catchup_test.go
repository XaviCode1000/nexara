package pg

import (
	"context"
	"contracts/internal/simgps"
	"testing"
	"time"

	. "contracts"
)

// Catching up after an outage: 20,000 records in frames of 10, a single process and 1 reading per record.
func TestCatchUpRate(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	_, _ = e.adm.Exec(ctx, `insert into security.slot select e.id, 1, s.id, tstzrange('2026-12-01', null) from security.device e, security.sensor s where e.imei = $1 and s.mac = '7CD9F4000001'`, imei1)
	id, _ := e.st.Lookup(ctx, imei1)
	base := now().AddDate(0, 0, -8) // relative: with a fixed date, the test would expire after 180 days
	t0 := time.Now()
	for i := 0; i < 2000; i++ {
		var rs [][]byte
		for k := 0; k < 10; k++ {
			rs = append(rs, simgps.Record(base.Add(time.Duration(i*10+k)*30*time.Second), 450))
		}
		if _, err := e.st.SavePacket(ctx, RawPacket{DeviceID: id, Protocol: "codec8e", Records: 10, Bytes: simgps.Packet(rs...), ReceivedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	t1 := time.Now()
	if r := e.drain(t); r.New != 20000 {
		t.Fatalf("%+v", r)
	}
	t.Logf("saving raw: %.0f records/s; decoding: %.0f records/s", 20000/t1.Sub(t0).Seconds(), 20000/time.Since(t1).Seconds())
}
