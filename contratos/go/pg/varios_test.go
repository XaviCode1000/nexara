package pg

import (
	"context"
	"sync"
	"testing"
	"time"

	. "contratos"
)

// Varios decodificadores a la vez: mismo resultado que uno solo, sin perder ni repetir.
func TestVariosDecodificadores(t *testing.T) {
	for _, workers := range []int{1, 2, 4} {
		e := setup(t)
		if _, err := e.adm.Exec(context.Background(), `with s as (insert into seg.sensor(mac, org_id) select 'AA00000000' || upper(to_hex(g)), (select id from seg.org where nombre = 'Y') from generate_series(16, 55) g returning id, mac),
			n as (select id, row_number() over (order by mac) k from s), q as (select id, row_number() over (order by imei) k from seg.equipo),
			r as (insert into seg.ranura select q.id, 1, n.id, tstzrange('2026-12-01', null) from n join q using (k))
			insert into seg.montaje_sensor select n.id, a.id, tstzrange('2026-12-01', null) from n, activo a where a.nombre = 'act-Y'`); err != nil {
			t.Fatal(err)
		}
		first := e.count(t, `select min(id) from seg.equipo`)
		const packets, per = 400, 10
		base := now().Add(-2 * time.Hour)
		for i := 0; i < packets; i++ { // 40 equipos, un sensor cada uno
			var rs [][]byte
			for j := 0; j < per; j++ {
				rs = append(rs, record(base.Add(time.Duration(i*per+j)*time.Second), int16(i)))
			}
			p := packet(rs...)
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
		el := time.Since(start)
		if n := e.count(t, `select count(*) from lectura`); n != packets*per {
			t.Fatalf("%d decodificadores: %d lecturas", workers, n)
		}
		if e.count(t, `select count(*) from seg.paquete_crudo where decodificado is null or error is not null`) != 0 ||
			e.count(t, `select count(*) from estado_lectura s where hora = (select max(hora) from lectura l where l.sensor_id = s.sensor_id)`) != 40 {
			t.Fatalf("%d decodificadores: estado incorrecto o paquetes sin procesar", workers)
		}
		t.Logf("%d decodificadores: %.0f registros/s, %d reintentos", workers, float64(packets*per)/el.Seconds(), retries)
	}
}
