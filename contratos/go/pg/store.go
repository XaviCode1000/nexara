// Package pg es el adaptador de PostgreSQL. El núcleo no sabe que existe.
package pg

import (
	"context"
	"errors"
	"time"

	. "contratos"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ Pool *pgxpool.Pool }

func (s Store) Lookup(ctx context.Context, imei string) (id int64, err error) {
	err = s.Pool.QueryRow(ctx, `select id from seg.equipo where imei = $1`, imei).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	// Solo el intento; ninguna telemetría. Si esto falla no cambia la respuesta.
	s.Pool.Exec(ctx, `insert into seg.imei_desconocido (imei) values ($1)
		on conflict (imei) do update set veces = seg.imei_desconocido.veces + 1, ultima = now()`, imei)
	return 0, ErrUnknownDevice
}

// SavePacket devuelve nil solo tras el COMMIT. Exige fsync y synchronous_commit activos.
func (s Store) SavePacket(ctx context.Context, p RawPacket) (id int64, err error) {
	err = s.Pool.QueryRow(ctx, `insert into seg.paquete_crudo (recibido, equipo_id, codec, n_registros, trama)
		values ($1, $2, $3, $4, $5) returning id`, p.ReceivedAt, p.DeviceID, p.Protocol, p.Records, p.Bytes).Scan(&id)
	return id, err
}

// ProcessNext decodifica un paquete pendiente. Va en su propia transacción, después del ACK:
// si falla, el paquete queda marcado y el equipo no se entera ni se bloquea.
func (s Store) ProcessNext(ctx context.Context, d Decoder) (found bool, res SaveResult, err error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, res, err
	}
	defer tx.Rollback(ctx)
	var id int64
	var p RawPacket
	err = tx.QueryRow(ctx, `select id, recibido, equipo_id, codec, n_registros, trama from seg.paquete_crudo
		where decodificado is null order by id limit 1 for update skip locked`).Scan(&id, &p.ReceivedAt, &p.DeviceID, &p.Protocol, &p.Records, &p.Bytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, res, nil
	} else if err != nil {
		return false, res, err
	}
	var fallo *string
	rs, derr := d.Decode(p)
	if derr != nil {
		t := derr.Error()
		fallo = &t
	} else if res, err = s.save(ctx, tx, id, p, rs); err != nil {
		if !permanent(err) {
			return true, res, err // la base se cayó: se reintenta el mismo paquete
		}
		// Un paquete que nunca se podrá guardar se aparta con su error; los bytes siguen en el crudo.
		tx.Rollback(ctx)
		_, err = s.Pool.Exec(ctx, `update seg.paquete_crudo set decodificado = now(), error = $3 where recibido = $1 and id = $2`, p.ReceivedAt, id, err.Error())
		return true, SaveResult{}, err
	}
	if _, err = tx.Exec(ctx, `update seg.paquete_crudo set decodificado = now(), error = $3 where recibido = $1 and id = $2`, p.ReceivedAt, id, fallo); err != nil {
		return true, res, err
	}
	return true, res, tx.Commit(ctx)
}

// permanent distingue un dato imposible (clases 22 y 23 de SQLSTATE) de una avería pasajera.
func permanent(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code[:2] == "22" || pe.Code[:2] == "23")
}

func (s Store) save(ctx context.Context, tx pgx.Tx, packet int64, p RawPacket, rs []Record) (res SaveResult, err error) {
	var cad time.Duration
	if err = tx.QueryRow(ctx, `select cadencia from seg.equipo where id = $1`, p.DeviceID).Scan(&cad); err != nil {
		return
	}
	for _, r := range rs {
		arr := Classify(r.DeviceTime, p.ReceivedAt, cad)
		if arr == Quarantined { // guardado aparte: no toca estado, histórico visible ni alertas
			if _, err = tx.Exec(ctx, `insert into seg.cuarentena values ($1, $2, $3, $4, $5) on conflict do nothing`, p.DeviceID, r.DeviceTime, r.Hash[:], packet, p.ReceivedAt); err != nil {
				return res, err
			}
			res.Quarantined++
			continue
		}
		tag, err := tx.Exec(ctx, `insert into seg.registro values ($1, $2, $3, $4, $5, $6) on conflict do nothing`,
			p.DeviceID, r.DeviceTime, r.Hash[:], packet, p.ReceivedAt, string(arr))
		if err != nil {
			return res, err
		}
		if tag.RowsAffected() == 0 {
			res.Duplicate++
			continue
		}
		res.New++
		if r.Satellites > 0 {
			// La posición es del activo donde está montado el equipo a la hora de la medición.
			if _, err = tx.Exec(ctx, `with a as (select a.id, a.org_id from seg.montaje_equipo m join activo a on a.id = m.activo_id where m.equipo_id = $1 and m.vigencia @> $2::timestamptz),
				h as (insert into posicion select org_id, id, $1, $2, $3, $4, $5, $6 from a on conflict do nothing)
				insert into estado_posicion select org_id, id, $2, $3, $4, $5 from a
				on conflict (activo_id) do update set hora = excluded.hora, recibido = excluded.recibido, lat = excluded.lat, lon = excluded.lon, org_id = excluded.org_id
				where excluded.hora > estado_posicion.hora`,
				p.DeviceID, r.DeviceTime, p.ReceivedAt, int32(r.Lat*1e7), int32(r.Lon*1e7), int16(r.SpeedKmh)); err != nil {
				return res, err
			}
		}
		for _, m := range r.Measurements {
			if m.Slot == 0 {
				continue
			}
			var v *float64
			if m.Quality == Valid {
				v = &m.Value
			}
			// Ranura → sensor → activo, con las vigencias de la hora de medición. Sin vínculo no se guarda como de nadie.
			var linked int
			if err = tx.QueryRow(ctx, `with a as (select r.sensor_id, a.id, a.org_id from seg.ranura r join seg.montaje_sensor m on m.sensor_id = r.sensor_id and m.vigencia @> $3::timestamptz
				join activo a on a.id = m.activo_id where r.equipo_id = $1 and r.ranura = $2 and r.vigencia @> $3::timestamptz),
				h as (insert into lectura select org_id, id, sensor_id, $4, $3, true, $5, $6::real, $7, nullif($8, ''), $1 from a on conflict do nothing),
				e as (insert into estado_lectura select org_id, id, sensor_id, $4, $6::real, case when $7 = 'valid' then $3::timestamptz end, case when $7 = 'valid' then $5::timestamptz end, $3, $7 from a
				on conflict (sensor_id, canal) do update set org_id = excluded.org_id, activo_id = excluded.activo_id,
					valor = case when excluded.hora is null then estado_lectura.valor else excluded.valor end,
					hora = coalesce(excluded.hora, estado_lectura.hora), recibido = coalesce(excluded.recibido, estado_lectura.recibido),
					ultimo_intento = excluded.ultimo_intento, ultima_calidad = excluded.ultima_calidad
				where excluded.ultimo_intento > estado_lectura.ultimo_intento)
				select count(*) from a`,
				p.DeviceID, m.Slot, r.DeviceTime, m.Channel, p.ReceivedAt, v, string(m.Quality), m.ErrorCode).Scan(&linked); err != nil {
				return res, err
			}
			// Una lectura válida sin dueño es un sensor instalado y no dado de alta: se apunta, no se calla.
			if linked == 0 && m.Quality == Valid {
				if _, err = tx.Exec(ctx, `insert into seg.sin_vinculo values ($1, $2, $3, $3, 1) on conflict (equipo_id, ranura) do update
					set primera = least(seg.sin_vinculo.primera, excluded.primera), ultima = greatest(seg.sin_vinculo.ultima, excluded.ultima), veces = seg.sin_vinculo.veces + 1`, p.DeviceID, m.Slot, r.DeviceTime); err != nil {
					return res, err
				}
			}
		}
	}
	return res, nil
}
