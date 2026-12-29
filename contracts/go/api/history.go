package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	readingsMaxRange = 24 * time.Hour
	readingsTimeZone = liveTimeZoneName
)

type readingsResponse struct {
	ServerNow string           `json:"server_now"`
	AssetID   string           `json:"asset_id"`
	From      string           `json:"from"`
	To        string           `json:"to"`
	TimeZone  liveTimeZone     `json:"time_zone"`
	Sensors   []sensorReadings `json:"sensors"`
}

type sensorReadings struct {
	SensorID string         `json:"sensor_id"`
	Channel  string         `json:"channel"`
	Unit     string         `json:"unit"`
	Points   []readingPoint `json:"points"`
	Gaps     []readingGap   `json:"gaps"`
}

type readingPoint struct {
	ObservedAt    string   `json:"observed_at"`
	ReceivedAt    string   `json:"received_at"`
	Value         *float64 `json:"value"`
	Quality       *string  `json:"quality"`
	EstimatedTime bool     `json:"estimated_time"`
}

type readingGap struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type alertsResponse struct {
	ServerNow string      `json:"server_now"`
	Alerts    []alertJSON `json:"alerts"`
}

type alertJSON struct {
	ID         int64    `json:"id"`
	AssetID    string   `json:"asset_id"`
	RuleID     int64    `json:"rule_id"`
	SensorID   *string  `json:"sensor_id"`
	Start      string   `json:"start"`
	Kind       string   `json:"kind"`
	IncidentID *int64   `json:"incident_id"`
	Open       bool     `json:"open"`
	Extreme    *float64 `json:"extreme"`
	AckedBy    *int64   `json:"acked_by"`
	AckedAt    *string  `json:"acked_at"`
	CreatedAt  string   `json:"created_at"`
}

type ackResponse struct {
	ID      int64  `json:"id"`
	AckedBy int64  `json:"acked_by"`
	AckedAt string `json:"acked_at"`
}

func timeZone() liveTimeZone {
	return liveTimeZone{
		Name:    readingsTimeZone,
		Offsets: []liveOffset{{From: "2026-01-01T00:00:00Z", Minutes: liveTimeZoneMins}},
	}
}

// sessionOrgUser reads the chosen organization and user of a live session.
func sessionOrgUser(ctx context.Context, tx pgx.Tx, tokenHash []byte) (int64, int64, error) {
	var orgID, userID *int64
	if err := tx.QueryRow(ctx, `select security.session_org($1::bytea), security.session_user($1::bytea)`, tokenHash).Scan(&orgID, &userID); err != nil {
		return 0, 0, err
	}
	if orgID == nil || userID == nil {
		return 0, 0, pgx.ErrNoRows
	}
	return *orgID, *userID, nil
}

func mapRequestError(err error) (int, error) {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "28000":
			return http.StatusUnauthorized, nil
		case "42501":
			return http.StatusForbidden, nil
		}
	}
	return 0, err
}

func (s *Server) readings(w http.ResponseWriter, r *http.Request) {
	offending, err := clientSuppliesOrgID(w, r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if offending {
		writeErr(w, http.StatusBadRequest, "org_id is not accepted")
		return
	}
	assetID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || assetID <= 0 {
		writeErr(w, http.StatusNotFound, "asset not found")
		return
	}
	from, fromErr := parseQueryTime(r.URL.Query().Get("from"))
	to, toErr := parseQueryTime(r.URL.Query().Get("to"))
	if fromErr != nil || toErr != nil || !to.After(from) || to.Sub(from) > readingsMaxRange {
		writeErr(w, http.StatusBadRequest, "interval must be at most 24 h")
		return
	}
	token, tokenHash, ok := sessionToken(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "no session")
		return
	}
	resp, status, err := s.loadReadings(r.Context(), token, tokenHash, assetID, from, to)
	if status != 0 && err == nil {
		msg := "asset not found"
		switch status {
		case http.StatusUnauthorized:
			msg = "no session"
		case http.StatusForbidden:
			msg = "not allowed"
		}
		writeErr(w, status, msg)
		return
	}
	if err != nil {
		s.Log("history_error", err.Error())
		writeErr(w, http.StatusInternalServerError, "could not load readings")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func parseQueryTime(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, errors.New("missing time")
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

func (s *Server) loadReadings(ctx context.Context, token, tokenHash []byte, assetID int64, from, to time.Time) (readingsResponse, int, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return readingsResponse{}, 0, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	orgID, _, err := sessionOrgUser(ctx, tx, tokenHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return readingsResponse{}, http.StatusUnauthorized, nil
	}
	if err != nil {
		return readingsResponse{}, 0, err
	}
	if _, err := tx.Exec(ctx, `select security.open_request($1::bytea, $2::bigint, 'asset.history', $3::bigint, $4::timestamptz, $5::timestamptz)`,
		token, orgID, assetID, from, to); err != nil {
		status, perr := mapRequestError(err)
		return readingsResponse{}, status, perr
	}
	var visible bool
	if err := tx.QueryRow(ctx, `select exists (select 1 from asset a where a.id = $1 and
		(a.org_id = $2 or exists (select 1 from security.shared_assets('sensor', false) s where s.asset_id = a.id)))`, assetID, orgID).Scan(&visible); err != nil {
		return readingsResponse{}, 0, err
	}
	if !visible {
		return readingsResponse{}, http.StatusNotFound, nil
	}
	rows, err := tx.Query(ctx, `select sensor_id, channel, observed_at, received_at, value::float8, quality, estimated_time
		from reading where asset_id = $1 and observed_at >= $2 and observed_at <= $3
		order by sensor_id, channel, observed_at`, assetID, from, to)
	if err != nil {
		return readingsResponse{}, 0, err
	}
	defer rows.Close()
	groups, err := collectReadings(rows)
	if err != nil {
		return readingsResponse{}, 0, err
	}
	if err := addKnownSensors(ctx, tx, assetID, groups); err != nil {
		return readingsResponse{}, 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return readingsResponse{}, 0, err
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := readingsResponse{
		ServerNow: s.Now().UTC().Format(time.RFC3339),
		AssetID:   strconv.FormatInt(assetID, 10),
		From:      formatTime(from), To: formatTime(to), TimeZone: timeZone(),
		Sensors: make([]sensorReadings, 0, len(keys)),
	}
	for _, k := range keys {
		g := groups[k]
		g.Gaps = markGaps(from, to, g.Points)
		out.Sensors = append(out.Sensors, *g)
	}
	return out, 0, nil
}

func collectReadings(rows pgx.Rows) (map[string]*sensorReadings, error) {
	groups := map[string]*sensorReadings{}
	for rows.Next() {
		var sensorID int64
		var channel string
		var quality *string
		var observed, received time.Time
		var value *float64
		var estimated bool
		if err := rows.Scan(&sensorID, &channel, &observed, &received, &value, &quality, &estimated); err != nil {
			return nil, err
		}
		key := strconv.FormatInt(sensorID, 10) + "/" + channel
		g, ok := groups[key]
		if !ok {
			g = &sensorReadings{SensorID: strconv.FormatInt(sensorID, 10), Channel: channel, Unit: liveUnit(channel), Points: []readingPoint{}, Gaps: []readingGap{}}
			groups[key] = g
		}
		g.Points = append(g.Points, readingPoint{
			ObservedAt: formatTime(observed), ReceivedAt: formatTime(received),
			Value: value, Quality: quality, EstimatedTime: estimated,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return groups, nil
}

// addKnownSensors includes sensors that sent nothing inside the interval, so
// a full outage shows as a whole-interval gap instead of disappearing.
func addKnownSensors(ctx context.Context, tx pgx.Tx, assetID int64, groups map[string]*sensorReadings) error {
	rows, err := tx.Query(ctx, `select distinct sensor_id, channel from reading_state where asset_id = $1`, assetID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var sensorID int64
		var channel string
		if err := rows.Scan(&sensorID, &channel); err != nil {
			return err
		}
		key := strconv.FormatInt(sensorID, 10) + "/" + channel
		if _, ok := groups[key]; !ok {
			groups[key] = &sensorReadings{SensorID: strconv.FormatInt(sensorID, 10), Channel: channel, Unit: liveUnit(channel), Points: []readingPoint{}, Gaps: []readingGap{}}
		}
	}
	return rows.Err()
}

// markGaps returns the intervals inside [from, to] longer than two default
// cadences without any reading, using the H1-04 continuity rule.
func markGaps(from, to time.Time, points []readingPoint) []readingGap {
	limit := 2 * liveSensorCadence
	gaps := []readingGap{}
	cursor := from
	for _, p := range points {
		at, err := time.Parse(time.RFC3339, p.ObservedAt)
		if err != nil {
			continue
		}
		if at.Sub(cursor) > limit {
			gaps = append(gaps, readingGap{From: formatTime(cursor), To: formatTime(at)})
		}
		if at.After(cursor) {
			cursor = at
		}
	}
	if to.Sub(cursor) > limit {
		gaps = append(gaps, readingGap{From: formatTime(cursor), To: formatTime(to)})
	}
	return gaps
}

func (s *Server) alerts(w http.ResponseWriter, r *http.Request) {
	offending, err := clientSuppliesOrgID(w, r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if offending {
		writeErr(w, http.StatusBadRequest, "org_id is not accepted")
		return
	}
	token, tokenHash, ok := sessionToken(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "no session")
		return
	}
	resp, status, err := s.loadAlerts(r.Context(), token, tokenHash)
	if status != 0 && err == nil {
		writeErr(w, status, "no session")
		return
	}
	if err != nil {
		s.Log("alerts_error", err.Error())
		writeErr(w, http.StatusInternalServerError, "could not load alerts")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) loadAlerts(ctx context.Context, token, tokenHash []byte) (alertsResponse, int, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return alertsResponse{}, 0, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	orgID, _, err := sessionOrgUser(ctx, tx, tokenHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return alertsResponse{}, http.StatusUnauthorized, nil
	}
	if err != nil {
		return alertsResponse{}, 0, err
	}
	if _, err := tx.Exec(ctx, `select security.open_request($1::bytea, $2::bigint, 'alert.read')`, token, orgID); err != nil {
		status, perr := mapRequestError(err)
		return alertsResponse{}, status, perr
	}
	rows, err := tx.Query(ctx, `select n.id, n.asset_id, n.rule_id, n.sensor_id, n.start, n.kind,
		n.incident_id, coalesce(i.end_at is null, false), i.extreme, n.acked_by, n.acked_at, n.created_at
		from notice n left join incident i on i.id = n.incident_id
		order by n.start desc, n.id desc`)
	if err != nil {
		return alertsResponse{}, 0, err
	}
	defer rows.Close()
	out := alertsResponse{ServerNow: s.Now().UTC().Format(time.RFC3339), Alerts: []alertJSON{}}
	for rows.Next() {
		var a alertJSON
		var assetID int64
		var sensorID *int64
		var start, created time.Time
		var incidentID *int64
		var open bool
		var extreme *float64
		var ackedBy *int64
		var ackedAt *time.Time
		if err := rows.Scan(&a.ID, &assetID, &a.RuleID, &sensorID, &start, &a.Kind,
			&incidentID, &open, &extreme, &ackedBy, &ackedAt, &created); err != nil {
			return alertsResponse{}, 0, err
		}
		a.AssetID = strconv.FormatInt(assetID, 10)
		a.Start = formatTime(start)
		a.CreatedAt = formatTime(created)
		a.Open = open
		a.Extreme = extreme
		a.AckedBy = ackedBy
		a.AckedAt = formatTimePtr(ackedAt)
		if sensorID != nil {
			v := strconv.FormatInt(*sensorID, 10)
			a.SensorID = &v
		}
		out.Alerts = append(out.Alerts, a)
	}
	if err := rows.Err(); err != nil {
		return alertsResponse{}, 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return alertsResponse{}, 0, err
	}
	return out, 0, nil
}

func (s *Server) acknowledge(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	offending, err := clientSuppliesOrgID(w, r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if offending {
		writeErr(w, http.StatusBadRequest, "org_id is not accepted")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusNotFound, "alert not found")
		return
	}
	token, tokenHash, ok := sessionToken(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "no session")
		return
	}
	resp, status, err := s.ackAlert(r.Context(), token, tokenHash, id)
	if status != 0 && err == nil {
		msg := "no session"
		switch status {
		case http.StatusForbidden:
			msg = "not allowed"
		case http.StatusNotFound:
			msg = "alert not found"
		}
		writeErr(w, status, msg)
		return
	}
	if err != nil {
		s.Log("alert_ack_error", err.Error())
		writeErr(w, http.StatusInternalServerError, "could not acknowledge")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) ackAlert(ctx context.Context, token, tokenHash []byte, id int64) (ackResponse, int, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return ackResponse{}, 0, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	orgID, userID, err := sessionOrgUser(ctx, tx, tokenHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return ackResponse{}, http.StatusUnauthorized, nil
	}
	if err != nil {
		return ackResponse{}, 0, err
	}
	rows, err := tx.Query(ctx, `select role from security.session_orgs($1::bytea) where org_id = $2`, tokenHash, orgID)
	if err != nil {
		return ackResponse{}, 0, err
	}
	var role string
	if rows.Next() {
		if err := rows.Scan(&role); err != nil {
			rows.Close()
			return ackResponse{}, 0, err
		}
	}
	rows.Close()
	if role != "admin" && role != "operator" {
		return ackResponse{}, http.StatusForbidden, nil
	}
	if _, err := tx.Exec(ctx, `select security.open_request($1::bytea, $2::bigint, 'write')`, token, orgID); err != nil {
		status, perr := mapRequestError(err)
		return ackResponse{}, status, perr
	}
	var out ackResponse
	var ackedBy *int64
	var ackedAt *time.Time
	err = tx.QueryRow(ctx, `update notice set acked_by = $1, acked_at = now()
		where id = $2 and acked_by is null returning id, acked_by, acked_at`, userID, id).Scan(&out.ID, &ackedBy, &ackedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `select id, acked_by, acked_at from notice where id = $1`, id).Scan(&out.ID, &ackedBy, &ackedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ackResponse{}, http.StatusNotFound, nil
		}
	}
	if err != nil {
		return ackResponse{}, 0, err
	}
	if ackedBy == nil || ackedAt == nil {
		return ackResponse{}, 0, errors.New("notice has no acknowledgement")
	}
	if err := tx.Commit(ctx); err != nil {
		return ackResponse{}, 0, err
	}
	out.AckedBy = *ackedBy
	out.AckedAt = formatTime(*ackedAt)
	return out, 0, nil
}
