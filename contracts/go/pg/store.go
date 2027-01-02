// Package pg is the PostgreSQL adapter. The core does not know it exists.
package pg

import (
	"context"
	"errors"
	"math"
	"time"

	"contracts"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ Pool *pgxpool.Pool }

func (s Store) Lookup(ctx context.Context, imei string) (id int64, err error) {
	err = s.Pool.QueryRow(ctx, `select id from security.device where imei = $1`, imei).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, contracts.ErrUnknownDevice
	}
	return id, err
}

const unknownImeiPerIPHour = 100

// RecordUnknown stores one attempt for an unknown IMEI: IMEI, IP, time and
// counter only. At most unknownImeiPerIPHour new rows are created per IP and
// hour; repeating an IMEI still counts its attempts.
func (s Store) RecordUnknown(ctx context.Context, imei, ip string, at time.Time) error {
	at = at.UTC()
	hour := at.Truncate(time.Hour)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1, 0))`, "unknown_imei:"+ip+":"+hour.Format(time.RFC3339)); err != nil {
		return err
	}
	updated, err := tx.Exec(ctx, `update security.unknown_imei set attempts = attempts + 1, last_seen = greatest(last_seen, $2) where imei = $1`, imei, at)
	if err != nil {
		return err
	}
	if updated.RowsAffected() == 0 {
		var rows int
		if err := tx.QueryRow(ctx, `select count(*) from security.unknown_imei where ip = $1::inet and first_seen >= $2 and first_seen < $3`, ip, hour, hour.Add(time.Hour)).Scan(&rows); err != nil {
			return err
		}
		if rows < unknownImeiPerIPHour {
			if _, err := tx.Exec(ctx, `insert into security.unknown_imei (imei, attempts, first_seen, last_seen, ip) values ($1, 1, $2, $2, $3::inet)
				on conflict (imei) do update set attempts = security.unknown_imei.attempts + 1, last_seen = greatest(security.unknown_imei.last_seen, excluded.last_seen)`, imei, at, ip); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

// SavePacket returns nil only after COMMIT. Requires fsync and synchronous_commit enabled.
func (s Store) SavePacket(ctx context.Context, p contracts.RawPacket) (id int64, err error) {
	err = s.Pool.QueryRow(ctx, `insert into security.raw_packet (received_at, device_id, codec, record_count, frame)
		values ($1, $2, $3, $4, $5) returning id`, p.ReceivedAt, p.DeviceID, p.Protocol, p.Records, p.Bytes).Scan(&id)
	return id, err
}

// ProcessNext decodes a pending packet. It runs in its own transaction, after the ACK:
// if it fails, the packet is left flagged and the device never knows or blocks.
func (s Store) ProcessNext(ctx context.Context, d contracts.Decoder) (found bool, res contracts.SaveResult, err error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, res, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int64
	var p contracts.RawPacket
	err = tx.QueryRow(ctx, `select id, received_at, device_id, codec, record_count, frame from security.raw_packet
		where decoded_at is null and (retry_at is null or retry_at <= now()) order by id limit 1 for update skip locked`).Scan(&id, &p.ReceivedAt, &p.DeviceID, &p.Protocol, &p.Records, &p.Bytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, res, nil
	} else if err != nil {
		return false, res, err
	}
	rs, derr := d.Decode(p)
	if derr != nil {
		t := derr.Error()
		return s.finish(ctx, tx, id, p, res, &t)
	}
	if _, err = tx.Exec(ctx, "savepoint save_packet"); err != nil {
		return true, res, err
	}
	if res, err = s.save(ctx, tx, id, p, rs); err != nil {
		return s.saveFailed(ctx, tx, id, p, res, err)
	}
	return s.finish(ctx, tx, id, p, res, nil)
}

// saveFailed decides what happens to a packet the save rejected: a missing partition keeps it pending with a
// growing pause, a transient failure returns the error for a retry, and impossible data is set aside with its
// error. Both updates run inside the transaction, so the row lock is never released in between.
func (s Store) saveFailed(ctx context.Context, tx pgx.Tx, id int64, p contracts.RawPacket, res contracts.SaveResult, err error) (bool, contracts.SaveResult, error) {
	if _, rerr := tx.Exec(ctx, "rollback to savepoint save_packet"); rerr != nil {
		return true, res, rerr
	}
	if missingPartition(err) {
		// The partition for that date does not exist yet. Not impossible data: the packet stays pending
		// with its error and is tried again after a pause, so the rest of the queue continues.
		if _, uerr := retryLater(ctx, tx, id, p.ReceivedAt, err.Error()); uerr != nil {
			return true, res, uerr
		}
		return true, contracts.SaveResult{}, tx.Commit(ctx)
	}
	if !permanent(err) {
		return true, res, err // the database went down: retry the same packet
	}
	// A packet that can never be saved is set aside with its error; the bytes remain in raw.
	if _, uerr := tx.Exec(ctx, `update security.raw_packet set decoded_at = now(), error = $3 where received_at = $1 and id = $2 and decoded_at is null`, p.ReceivedAt, id, err.Error()); uerr != nil {
		return true, res, uerr
	}
	return true, contracts.SaveResult{}, tx.Commit(ctx)
}

// retryLater leaves a packet pending with a growing pause: 30 s, 60 s, 120 s... capped at one hour. It never
// touches a packet another decoder already finished, and the caller keeps the row lock while it runs.
func retryLater(ctx context.Context, tx pgx.Tx, id int64, receivedAt time.Time, message string) (int64, error) {
	tag, err := tx.Exec(ctx, `update security.raw_packet set error = $3, retry_count = retry_count + 1,
		retry_at = now() + make_interval(secs => least(30 * power(2, retry_count), 3600))
		where received_at = $1 and id = $2 and decoded_at is null`, receivedAt, id, message)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// finish marks the packet decoded with the given error (nil on success) and commits.
func (s Store) finish(ctx context.Context, tx pgx.Tx, id int64, p contracts.RawPacket, res contracts.SaveResult, failure *string) (bool, contracts.SaveResult, error) {
	if _, err := tx.Exec(ctx, `update security.raw_packet set decoded_at = now(), error = $3 where received_at = $1 and id = $2`, p.ReceivedAt, id, failure); err != nil {
		return true, res, err
	}
	return true, res, tx.Commit(ctx)
}

// missingPartition tells a row whose date has no partition yet (SQLSTATE 23514 with no constraint name)
// from a rejected check constraint, which always names the constraint. The message is localised by the
// server, so it is never read. The partition can be created later, so the packet is retried instead.
func missingPartition(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23514" && pe.ConstraintName == ""
}

// permanent distinguishes impossible data (SQLSTATE classes 22 and 23) from a transient failure.
func permanent(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && !missingPartition(err) && (pe.Code[:2] == "22" || pe.Code[:2] == "23")
}

func (s Store) save(ctx context.Context, tx pgx.Tx, packet int64, p contracts.RawPacket, rs []contracts.Record) (res contracts.SaveResult, err error) {
	cadence, err := deviceCadence(ctx, tx, p.DeviceID)
	if err != nil {
		return res, err
	}
	for _, r := range rs {
		if err := s.saveRecord(ctx, tx, packet, p, r, cadence, &res); err != nil {
			return res, err
		}
	}
	return res, nil
}

func deviceCadence(ctx context.Context, tx pgx.Tx, deviceID int64) (time.Duration, error) {
	var cadence time.Duration
	err := tx.QueryRow(ctx, `select cadence from security.device where id = $1`, deviceID).Scan(&cadence)
	return cadence, err
}

func (s Store) saveRecord(ctx context.Context, tx pgx.Tx, packet int64, p contracts.RawPacket, r contracts.Record, cadence time.Duration, res *contracts.SaveResult) error {
	arr := contracts.Classify(r.DeviceTime, p.ReceivedAt, cadence)
	if arr == contracts.Quarantined { // stored apart: does not touch state, visible history or alerts
		if _, err := tx.Exec(ctx, `insert into security.quarantine values ($1, $2, $3, $4, $5) on conflict do nothing`, p.DeviceID, r.DeviceTime, r.Hash[:], packet, p.ReceivedAt); err != nil {
			return err
		}
		res.Quarantined++
		return nil
	}
	tag, err := tx.Exec(ctx, `insert into security.record values ($1, $2, $3, $4, $5, $6) on conflict do nothing`,
		p.DeviceID, r.DeviceTime, r.Hash[:], packet, p.ReceivedAt, string(arr))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		res.Duplicate++
		return nil
	}
	res.New++
	if r.Satellites > 0 {
		if err := savePosition(ctx, tx, p, r); err != nil {
			return err
		}
	}
	for _, m := range r.Measurements {
		if m.Slot == 0 {
			continue
		}
		if err := saveMeasurement(ctx, tx, p, r, m); err != nil {
			return err
		}
	}
	return nil
}

// savePosition stores the record's position for the asset where the device was installed at measurement time.
func savePosition(ctx context.Context, tx pgx.Tx, p contracts.RawPacket, r contracts.Record) error {
	_, err := tx.Exec(ctx, `with a as (select a.id, a.org_id from security.device_installation m join asset a on a.id = m.asset_id where m.device_id = $1 and m.validity @> $2::timestamptz),
		h as (insert into position select org_id, id, $1, $2, $3, $4, $5, $6 from a on conflict do nothing)
		insert into position_state select org_id, id, $2, $3, $4, $5 from a
		on conflict (asset_id) do update set observed_at = excluded.observed_at, received_at = excluded.received_at, lat = excluded.lat, lon = excluded.lon, org_id = excluded.org_id
		where excluded.observed_at > position_state.observed_at`,
		p.DeviceID, r.DeviceTime, p.ReceivedAt, int32(math.Round(r.Lat*1e7)), int32(math.Round(r.Lon*1e7)), int16(r.SpeedKmh))
	return err
}

func saveMeasurement(ctx context.Context, tx pgx.Tx, p contracts.RawPacket, r contracts.Record, m contracts.Measurement) error {
	var v *float64
	if m.Quality == contracts.Valid {
		v = &m.Value
	}
	linked, err := linkMeasurement(ctx, tx, p, r, m, v)
	if err != nil {
		return err
	}
	// A valid reading without an owner is an installed sensor not registered: it is noted, not kept quiet.
	if linked == 0 && m.Quality == contracts.Valid {
		if _, err := tx.Exec(ctx, `insert into security.unlinked_slot values ($1, $2, $3, $3, 1) on conflict (device_id, slot) do update
			set first_seen = least(security.unlinked_slot.first_seen, excluded.first_seen), last_seen = greatest(security.unlinked_slot.last_seen, excluded.last_seen), occurrences = security.unlinked_slot.occurrences + 1`, p.DeviceID, m.Slot, r.DeviceTime); err != nil {
			return err
		}
	}
	return nil
}

// linkMeasurement resolves slot → sensor → asset with the validity ranges of the measurement time.
// Without a link it is not stored as anyone's.
func linkMeasurement(ctx context.Context, tx pgx.Tx, p contracts.RawPacket, r contracts.Record, m contracts.Measurement, v *float64) (int, error) {
	var linked int
	err := tx.QueryRow(ctx, `with a as (select r.sensor_id, a.id, a.org_id from security.slot r join security.sensor_installation m on m.sensor_id = r.sensor_id and m.validity @> $3::timestamptz
		join asset a on a.id = m.asset_id where r.device_id = $1 and r.slot = $2 and r.validity @> $3::timestamptz),
		h as (insert into reading select org_id, id, sensor_id, $4, $3, true, $5, $6::real, $7, nullif($8, ''), $1 from a on conflict do nothing),
		e as (insert into reading_state select org_id, id, sensor_id, $4, $6::real, case when $7 = 'valid' then $3::timestamptz end, case when $7 = 'valid' then $5::timestamptz end, $3, $7 from a
		on conflict (sensor_id, channel) do update set org_id = excluded.org_id, asset_id = excluded.asset_id,
			value = case when excluded.observed_at is null then reading_state.value else excluded.value end,
			observed_at = coalesce(excluded.observed_at, reading_state.observed_at), received_at = coalesce(excluded.received_at, reading_state.received_at),
			last_attempt_at = excluded.last_attempt_at, last_quality = excluded.last_quality
		where excluded.last_attempt_at > reading_state.last_attempt_at)
		select count(*) from a`,
		p.DeviceID, m.Slot, r.DeviceTime, m.Channel, p.ReceivedAt, v, string(m.Quality), m.ErrorCode).Scan(&linked)
	return linked, err
}
