package pg

import (
	"context"
	"contracts/internal/simgps"
	"sync"
	"testing"
	"time"

	. "contracts"
)

// Several decoders at once: same result as one alone, without losing or repeating.
func TestMultipleDecoders(t *testing.T) {
	for _, workers := range []int{1, 2, 4} {
		e := setup(t)
		if _, err := e.adm.Exec(context.Background(), `with s as (insert into security.sensor(mac, org_id) select 'AA00000000' || upper(to_hex(g)), (select id from security.org where name = 'Y') from generate_series(16, 55) g returning id, mac),
			n as (select id, row_number() over (order by mac) k from s), q as (select id, row_number() over (order by imei) k from security.device),
			r as (insert into security.slot select q.id, 1, n.id, tstzrange('2026-12-01', null) from n join q using (k))
			insert into security.sensor_installation select n.id, a.id, tstzrange('2026-12-01', null) from n, asset a where a.name = 'act-Y'`); err != nil {
			t.Fatal(err)
		}
		first := e.count(t, `select min(id) from security.device`)
		const packets, per = 400, 10
		base := now().Add(-2 * time.Hour)
		for i := 0; i < packets; i++ { // 40 devices, one sensor each
			var rs [][]byte
			for j := 0; j < per; j++ {
				rs = append(rs, simgps.Record(base.Add(time.Duration(i*per+j)*time.Second), int16(i)))
			}
			p := simgps.Packet(rs...)
			if _, err := e.st.SavePacket(context.Background(), RawPacket{DeviceID: int64(first + i%40), Protocol: "codec8e", Records: per, Bytes: p, ReceivedAt: now()}); err != nil {
				t.Fatal(err)
			}
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		retries := 0
		start := time.Now()
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					ok, _, err := e.st.ProcessNext(context.Background(), Codec8E{})
					if err != nil {
						mu.Lock()
						retries++
						mu.Unlock()
						continue
					}
					if !ok {
						return
					}
				}
			}()
		}
		wg.Wait()
		elapsed := time.Since(start)
		if n := e.count(t, `select count(*) from reading`); n != packets*per {
			t.Fatalf("%d decoders: %d readings", workers, n)
		}
		if e.count(t, `select count(*) from security.raw_packet where decoded_at is null or error is not null`) != 0 ||
			e.count(t, `select count(*) from reading_state s where observed_at = (select max(observed_at) from reading l where l.sensor_id = s.sensor_id)`) != 40 {
			t.Fatalf("%d decoders: wrong state or unprocessed packets", workers)
		}
		t.Logf("%d decoders: %.0f records/s, %d retries", workers, float64(packets*per)/elapsed.Seconds(), retries)
	}
}
