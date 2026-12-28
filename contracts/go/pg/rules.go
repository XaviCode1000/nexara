package pg

import (
	"context"
	"fmt"
	"time"

	"contracts"

	"github.com/jackc/pgx/v5"
)

// RuleResult reports what one (rule, sensor) pass processed.
type RuleResult struct {
	RuleID, SensorID  int64
	Readings, Notices int
}

// rulesLateArrival matches freshness clockTolerance (CC-7): a reading that reached
// the database later than this was stored after the fact and goes through Replay.
const rulesLateArrival = 5 * time.Minute

// ruleCursor is the highest inserting transaction id already processed. Only rows
// below the snapshot's xmin are final, so an in-progress transaction that commits
// later is never skipped.
type ruleCursor struct {
	xid int64
	set bool
}

type ruleTarget struct {
	rule            contracts.Rule
	orgID, sensorID int64
	channel         string
}

type ruleReading struct {
	sample   contracts.Sample
	assetID  int64
	deviceID int64
	received time.Time
	xid      int64
}

// RunRulesOnce applies every enabled rule to the new readings of its sensors.
// Each (rule, sensor) pass is one transaction: state, cursor, incidents and
// notices commit together, so a restart never loses or repeats a notice.
func (s Store) RunRulesOnce(ctx context.Context, now time.Time) ([]RuleResult, error) {
	targets, err := s.ruleTargets(ctx)
	if err != nil {
		return nil, err
	}
	var out []RuleResult
	for _, tg := range targets {
		res, err := s.applyRuleTarget(ctx, tg, now)
		if err != nil {
			return out, fmt.Errorf("rule %d sensor %d: %w", tg.rule.ID, tg.sensorID, err)
		}
		if res.Readings > 0 {
			out = append(out, res)
		}
	}
	return out, nil
}

// ruleTargets reads enabled rules joined to their organization's sensors through
// the slot, sensor installation and asset links (S6).
func (s Store) ruleTargets(ctx context.Context) ([]ruleTarget, error) {
	rows, err := s.Pool.Query(ctx, `select distinct r.id, r.org_id, r.channel, r.min, r.max, r.hysteresis,
			r.enter_for, r.exit_for, r.max_gap, r.lost_after, r.remind, s.id
		from rule r
		join security.sensor s on s.org_id = r.org_id
		join security.slot sl on sl.sensor_id = s.id
		join security.sensor_installation si on si.sensor_id = s.id
		join asset a on a.id = si.asset_id and a.org_id = r.org_id
		where r.enabled
		order by r.id, s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ruleTarget
	for rows.Next() {
		var tg ruleTarget
		var min, max *float64
		var remind time.Duration
		if err := rows.Scan(&tg.rule.ID, &tg.orgID, &tg.channel, &min, &max, &tg.rule.Hysteresis,
			&tg.rule.EnterFor, &tg.rule.ExitFor, &tg.rule.MaxGap, &tg.rule.LostAfter, &remind, &tg.sensorID); err != nil {
			return nil, err
		}
		tg.rule.Min, tg.rule.Max, tg.rule.Remind = min, max, remind
		out = append(out, tg)
	}
	return out, rows.Err()
}

func (s Store) applyRuleTarget(ctx context.Context, tg ruleTarget, now time.Time) (res RuleResult, err error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	res.RuleID, res.SensorID = tg.rule.ID, tg.sensorID
	if _, err := tx.Exec(ctx, `insert into rule_state(org_id, rule_id, sensor_id, cond)
		values ($1, $2, $3, 'normal') on conflict (rule_id, sensor_id) do nothing`, tg.orgID, tg.rule.ID, tg.sensorID); err != nil {
		return res, err
	}
	st, cur, err := loadRuleState(ctx, tx, tg.rule.ID, tg.sensorID)
	if err != nil {
		return res, err
	}
	readings, err := loadNewReadings(ctx, tx, tg, cur)
	if err != nil {
		return res, err
	}
	if len(readings) == 0 {
		return res, nil
	}
	res.Readings = len(readings)
	newCursor := ruleCursor{set: true}
	replay := false
	for _, rd := range readings {
		newCursor.xid = max(newCursor.xid, rd.xid)
		if !rd.sample.At.After(st.LastAt) || rd.received.Sub(rd.sample.At) > rulesLateArrival {
			replay = true
		}
	}
	// A batch with late or archived readings never runs Step first: Replay over
	// everything stored is the authority and Merge keeps what was already notified.
	if replay {
		if st, err = applyLate(ctx, tx, tg, st, readings[len(readings)-1].assetID, now, &res); err != nil {
			return res, err
		}
	} else if err := applyLive(ctx, tx, tg, &st, readings, now, &res); err != nil {
		return res, err
	}
	if err := saveRuleState(ctx, tx, tg, st, newCursor); err != nil {
		return res, err
	}
	return res, tx.Commit(ctx)
}

func loadRuleState(ctx context.Context, tx pgx.Tx, ruleID, sensorID int64) (contracts.State, ruleCursor, error) {
	var st contracts.State
	var cur ruleCursor
	var cond string
	var since, lastAt, lastSeen, epStart, epEnd, silencedUntil, lastNotice *time.Time
	var lastBad, origin *string
	var extreme *float64
	var ackedBy, curXID *int64
	err := tx.QueryRow(ctx, `select cond, since, last_at, last_seen, last_bad, no_data,
			episode_start, episode_end, extreme, origin, acked_by, silenced_until, last_notice, held, cursor_xid
		from rule_state where rule_id = $1 and sensor_id = $2 for update`, ruleID, sensorID).Scan(
		&cond, &since, &lastAt, &lastSeen, &lastBad, &st.NoData,
		&epStart, &epEnd, &extreme, &origin, &ackedBy, &silencedUntil, &lastNotice, &st.Held, &curXID)
	if err != nil {
		return st, cur, err
	}
	st.Cond = contracts.Condition(cond)
	if since != nil {
		st.Since = since.UTC()
	}
	if lastAt != nil {
		st.LastAt = lastAt.UTC()
	}
	if lastSeen != nil {
		st.LastSeen = lastSeen.UTC()
	}
	if lastBad != nil {
		st.LastBad = contracts.Quality(*lastBad)
	}
	if epStart != nil {
		e := &contracts.Episode{Start: epStart.UTC()}
		if epEnd != nil {
			e.End = epEnd.UTC()
		}
		if extreme != nil {
			e.Extreme = *extreme
		}
		if origin != nil {
			e.Origin = contracts.Origin(*origin)
		}
		st.Episode = e
	}
	if ackedBy != nil {
		st.AckedBy = *ackedBy
	}
	if silencedUntil != nil {
		st.SilencedUntil = silencedUntil.UTC()
	}
	if lastNotice != nil {
		st.LastNotice = lastNotice.UTC()
	}
	if curXID != nil {
		cur = ruleCursor{xid: *curXID, set: true}
	}
	return st, cur, nil
}

func loadNewReadings(ctx context.Context, tx pgx.Tx, tg ruleTarget, cur ruleCursor) ([]ruleReading, error) {
	var cx *int64
	if cur.set {
		x := cur.xid
		cx = &x
	}
	rows, err := tx.Query(ctx, `select observed_at, received_at, coalesce(value, 0)::float8, quality, asset_id, device_id, xmin::text::bigint
		from reading
		where sensor_id = $1 and channel = $2 and org_id = $3
			and ($4::bigint is null or xmin::text::bigint > $4)
			and xmin::text::bigint < pg_snapshot_xmin(pg_current_snapshot())::text::bigint
		order by observed_at, device_id, received_at`, tg.sensorID, tg.channel, tg.orgID, cx)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ruleReading
	for rows.Next() {
		var rd ruleReading
		var at, received time.Time
		var value float64
		var quality string
		if err := rows.Scan(&at, &received, &value, &quality, &rd.assetID, &rd.deviceID, &rd.xid); err != nil {
			return nil, err
		}
		rd.received = received.UTC()
		rd.sample = contracts.Sample{At: at.UTC(), Received: received.UTC(), Value: value, Quality: contracts.Quality(quality)}
		out = append(out, rd)
	}
	return out, rows.Err()
}

func applyLive(ctx context.Context, tx pgx.Tx, tg ruleTarget, st *contracts.State, live []ruleReading, now time.Time, res *RuleResult) error {
	for _, rd := range live {
		var kinds []contracts.NoticeKind
		*st, kinds = tg.rule.Step(*st, rd.sample)
		incidentID, err := liveIncidentID(ctx, tx, tg, rd.assetID, *st, kinds)
		if err != nil {
			return err
		}
		for _, kind := range kinds {
			if err := applyLiveNotice(ctx, tx, tg, rd, st, incidentID, kind, now, res); err != nil {
				return err
			}
		}
	}
	return nil
}

func liveIncidentID(ctx context.Context, tx pgx.Tx, tg ruleTarget, assetID int64, st contracts.State, kinds []contracts.NoticeKind) (*int64, error) {
	if st.Episode == nil || st.Cond != contracts.Active && st.Cond != contracts.Recovering &&
		!hasKind(kinds, contracts.Opened) && !hasKind(kinds, contracts.Closed) {
		return nil, nil
	}
	id, err := syncLiveIncident(ctx, tx, tg, assetID, st.Episode)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func applyLiveNotice(ctx context.Context, tx pgx.Tx, tg ruleTarget, rd ruleReading, st *contracts.State, incidentID *int64, kind contracts.NoticeKind, now time.Time, res *RuleResult) error {
	start := rd.sample.At
	if st.Episode != nil && (kind == contracts.Opened || kind == contracts.Closed || kind == contracts.Reminder) {
		start = st.Episode.Start
	}
	var ok bool
	*st, ok = contracts.Notify(*st, kind, now)
	if !ok {
		return nil
	}
	n, err := insertRuleNotice(ctx, tx, tg, rd.assetID, incidentID, start, kind)
	if err != nil {
		return err
	}
	res.Notices += n
	return nil
}

func applyLate(ctx context.Context, tx pgx.Tx, tg ruleTarget, st contracts.State, fallbackAsset int64, now time.Time, res *RuleResult) (contracts.State, error) {
	samples, assetsByTime, err := loadAllSamples(ctx, tx, tg)
	if err != nil {
		return st, err
	}
	episodes, finalState := tg.rule.Replay(samples)
	knownRows, known, err := loadIncidents(ctx, tx, tg)
	if err != nil {
		return st, err
	}
	all, _ := tg.rule.Merge(known, episodes)
	for i := range knownRows {
		if i < len(all) {
			if err := updateIncident(ctx, tx, knownRows[i].id, all[i]); err != nil {
				return st, err
			}
		}
	}
	for i := len(knownRows); i < len(all); i++ {
		e := all[i]
		assetID := fallbackAsset
		if id, ok := assetsByTime[e.Start.UnixNano()]; ok {
			assetID = id
		}
		id, err := insertIncident(ctx, tx, tg, assetID, e)
		if err != nil {
			return st, err
		}
		kind := contracts.Opened
		if !e.End.IsZero() {
			kind = contracts.LaterFind
		}
		var ok bool
		st, ok = contracts.Notify(st, kind, now)
		if !ok {
			continue
		}
		n, err := insertRuleNotice(ctx, tx, tg, assetID, &id, e.Start, kind)
		if err != nil {
			return st, err
		}
		res.Notices += n
	}
	finalState.AckedBy, finalState.SilencedUntil = st.AckedBy, st.SilencedUntil
	finalState.LastNotice, finalState.Held = st.LastNotice, st.Held
	return finalState, nil
}

func loadAllSamples(ctx context.Context, tx pgx.Tx, tg ruleTarget) ([]contracts.Sample, map[int64]int64, error) {
	rows, err := tx.Query(ctx, `select observed_at, received_at, coalesce(value, 0)::float8, quality, asset_id
		from reading where sensor_id = $1 and channel = $2 and org_id = $3
		order by observed_at, device_id, received_at`, tg.sensorID, tg.channel, tg.orgID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var samples []contracts.Sample
	assets := map[int64]int64{}
	for rows.Next() {
		var at, received time.Time
		var value float64
		var quality string
		var assetID int64
		if err := rows.Scan(&at, &received, &value, &quality, &assetID); err != nil {
			return nil, nil, err
		}
		samples = append(samples, contracts.Sample{At: at.UTC(), Received: received.UTC(), Value: value, Quality: contracts.Quality(quality)})
		assets[at.UTC().UnixNano()] = assetID
	}
	return samples, assets, rows.Err()
}

type incidentRow struct {
	id      int64
	assetID int64
}

func loadIncidents(ctx context.Context, tx pgx.Tx, tg ruleTarget) ([]incidentRow, []contracts.Episode, error) {
	rows, err := tx.Query(ctx, `select id, asset_id, start, end_at, coalesce(extreme, 0), origin
		from incident where rule_id = $1 and sensor_id = $2 order by start, id`, tg.rule.ID, tg.sensorID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []incidentRow
	var eps []contracts.Episode
	for rows.Next() {
		var row incidentRow
		var e contracts.Episode
		var start time.Time
		var end *time.Time
		var origin string
		if err := rows.Scan(&row.id, &row.assetID, &start, &end, &e.Extreme, &origin); err != nil {
			return nil, nil, err
		}
		e.Start, e.Origin = start.UTC(), contracts.Origin(origin)
		if end != nil {
			e.End = end.UTC()
		}
		out = append(out, row)
		eps = append(eps, e)
	}
	return out, eps, rows.Err()
}

func syncLiveIncident(ctx context.Context, tx pgx.Tx, tg ruleTarget, assetID int64, e *contracts.Episode) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `select id from incident where rule_id = $1 and sensor_id = $2 and asset_id = $3 and start = $4
		order by id limit 1`, tg.rule.ID, tg.sensorID, assetID, e.Start).Scan(&id)
	if err == pgx.ErrNoRows {
		id, err = insertIncident(ctx, tx, tg, assetID, *e)
		return id, err
	}
	if err != nil {
		return 0, err
	}
	return id, updateIncident(ctx, tx, id, *e)
}

func insertIncident(ctx context.Context, tx pgx.Tx, tg ruleTarget, assetID int64, e contracts.Episode) (int64, error) {
	var end *time.Time
	if !e.End.IsZero() {
		t := e.End
		end = &t
	}
	var id int64
	err := tx.QueryRow(ctx, `insert into incident(org_id, rule_id, asset_id, sensor_id, start, end_at, extreme, origin)
		values ($1, $2, $3, $4, $5, $6, $7, $8) returning id`,
		tg.orgID, tg.rule.ID, assetID, tg.sensorID, e.Start, end, e.Extreme, string(e.Origin)).Scan(&id)
	return id, err
}

func updateIncident(ctx context.Context, tx pgx.Tx, id int64, e contracts.Episode) error {
	var end *time.Time
	if !e.End.IsZero() {
		t := e.End
		end = &t
	}
	_, err := tx.Exec(ctx, `update incident set start = $2, end_at = $3, extreme = $4, origin = $5 where id = $1`,
		id, e.Start, end, e.Extreme, string(e.Origin))
	return err
}

func insertRuleNotice(ctx context.Context, tx pgx.Tx, tg ruleTarget, assetID int64, incidentID *int64, start time.Time, kind contracts.NoticeKind) (int, error) {
	tag, err := tx.Exec(ctx, `insert into notice(org_id, rule_id, asset_id, sensor_id, incident_id, start, kind)
		values ($1, $2, $3, $4, $5, $6, $7) on conflict (rule_id, asset_id, sensor_id, start, kind) do nothing`,
		tg.orgID, tg.rule.ID, assetID, tg.sensorID, incidentID, start, string(kind))
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func hasKind(ks []contracts.NoticeKind, want contracts.NoticeKind) bool {
	for _, k := range ks {
		if k == want {
			return true
		}
	}
	return false
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func saveRuleState(ctx context.Context, tx pgx.Tx, tg ruleTarget, st contracts.State, cur ruleCursor) error {
	since, lastAt, lastSeen := timePtr(st.Since), timePtr(st.LastAt), timePtr(st.LastSeen)
	silencedUntil, lastNotice := timePtr(st.SilencedUntil), timePtr(st.LastNotice)
	var epStart, epEnd *time.Time
	var extreme *float64
	var origin, lastBad *string
	var ackedBy *int64
	if st.AckedBy != 0 {
		v := st.AckedBy
		ackedBy = &v
	}
	if st.LastBad != "" {
		s := string(st.LastBad)
		lastBad = &s
	}
	if st.Episode != nil {
		epStart, epEnd = timePtr(st.Episode.Start), timePtr(st.Episode.End)
		v := st.Episode.Extreme
		extreme = &v
		o := string(st.Episode.Origin)
		origin = &o
	}
	var cx *int64
	if cur.set {
		x := cur.xid
		cx = &x
	}
	_, err := tx.Exec(ctx, `update rule_state set cond = $3, since = $4, last_at = $5, last_seen = $6,
			last_bad = $7, no_data = $8, episode_start = $9, episode_end = $10, extreme = $11, origin = $12,
			acked_by = $13, silenced_until = $14, last_notice = $15, held = $16, cursor_xid = $17
		where rule_id = $1 and sensor_id = $2`,
		tg.rule.ID, tg.sensorID, string(st.Cond), since, lastAt, lastSeen,
		lastBad, st.NoData, epStart, epEnd, extreme, origin,
		ackedBy, silencedUntil, lastNotice, st.Held, cx)
	return err
}
