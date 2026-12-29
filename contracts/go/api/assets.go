package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"contracts"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	livePollAfterS    = 15
	liveSensorCadence = 30 * time.Second
	liveTimeZoneName  = "Africa/Algiers"
	liveTimeZoneMins  = 60
)

var liveUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type liveResponse struct {
	ServerNow  string       `json:"server_now"`
	NextCursor string       `json:"next_cursor"`
	PollAfterS int          `json:"poll_after_s"`
	TimeZone   liveTimeZone `json:"time_zone"`
	Platform   livePlatform `json:"platform"`
	Assets     []liveAsset  `json:"assets"`
	Removed    []any        `json:"removed"`
}

type liveTimeZone struct {
	Name    string       `json:"name"`
	Offsets []liveOffset `json:"offsets"`
}

type liveOffset struct {
	From    string `json:"from"`
	Minutes int    `json:"minutes"`
}

type livePlatform struct {
	Status string  `json:"status"`
	Since  *string `json:"since"`
}

type liveAsset struct {
	AssetID       string        `json:"asset_id"`
	Name          string        `json:"name"`
	Plate         string        `json:"plate"`
	Kind          string        `json:"kind"`
	Position      *livePosition `json:"position"`
	PositionWhy   string        `json:"position_why"`
	PositionOwner string        `json:"position_owner"`
	Sensors       []liveSensor  `json:"sensors"`
	Alerts        liveAlerts    `json:"alerts"`
}

type livePosition struct {
	Lat        float64       `json:"lat"`
	Lon        float64       `json:"lon"`
	ObservedAt string        `json:"observed_at"`
	ReceivedAt string        `json:"received_at"`
	Freshness  liveFreshness `json:"freshness"`
}

type liveFreshness struct {
	FreshUntil *string `json:"fresh_until"`
	LostAt     *string `json:"lost_at"`
}

type liveSensor struct {
	SensorID            string        `json:"sensor_id"`
	Label               string        `json:"label"`
	Channel             string        `json:"channel"`
	Value               *float64      `json:"value"`
	Unit                string        `json:"unit"`
	ObservedAt          *string       `json:"observed_at"`
	ObservedAtEstimated bool          `json:"observed_at_estimated"`
	ReceivedAt          *string       `json:"received_at"`
	Freshness           liveFreshness `json:"freshness"`
	LastAttempt         liveAttempt   `json:"last_attempt"`
	Cause               *string       `json:"cause"`
}

type liveAttempt struct {
	At      string `json:"at"`
	Quality string `json:"quality"`
}

type liveAlerts struct {
	Open    int     `json:"open"`
	Highest *string `json:"highest"`
}

type assetEntry struct {
	id        int64
	orgID     int64
	live      liveAsset
	canSeePos bool
}

func (s *Server) assets(w http.ResponseWriter, r *http.Request) {
	offending, err := clientSuppliesOrgID(w, r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	if offending {
		writeErr(w, http.StatusBadRequest, "org_id is not accepted")
		return
	}
	cursor := r.URL.Query().Get("cursor")
	if cursor != "" && !liveUUID.MatchString(cursor) {
		writeErr(w, http.StatusBadRequest, "invalid cursor")
		return
	}
	token, tokenHash, ok := sessionToken(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "no session")
		return
	}
	// token is the cookie value: open_request and continue_request hash it
	// themselves to match security.session.token_hash, while session_org takes
	// the hash (the sha256 of the same cookie value).
	resp, status, err := s.liveAssets(r.Context(), token, tokenHash, cursor)
	if err != nil {
		s.Log("assets_error", err.Error())
		writeErr(w, http.StatusInternalServerError, "could not load assets")
		return
	}
	if status != 0 {
		msg := "no session"
		switch status {
		case http.StatusBadRequest:
			msg = "invalid cursor"
		case http.StatusForbidden:
			msg = "organization not allowed"
		}
		writeErr(w, status, msg)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func sessionToken(r *http.Request) (raw, hash []byte, ok bool) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return nil, nil, false
	}
	if _, err := base64.RawURLEncoding.DecodeString(c.Value); err != nil {
		return nil, nil, false
	}
	sum := sha256.Sum256([]byte(c.Value))
	return []byte(c.Value), sum[:], true
}

func normalizeKey(s string) string {
	s = strings.ToLower(s)
	return strings.NewReplacer("_", "", "-", "", " ", "").Replace(s)
}

func isOrgKey(k string) bool {
	n := normalizeKey(k)
	return n == "org" || strings.HasPrefix(n, "orgid") || strings.HasPrefix(n, "organization")
}

func isOrgHeader(h string) bool {
	n := normalizeKey(h)
	return n != "origin" && (isOrgKey(h) || strings.Contains(n, "org"))
}

func containsOrgField(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if isOrgKey(k) || containsOrgField(child) {
				return true
			}
		}
	case []any:
		for _, child := range x {
			if containsOrgField(child) {
				return true
			}
		}
	}
	return false
}

// clientSuppliesOrgID rejects any attempt to choose the organization from the
// request: query parameter, JSON body or header. It runs before any database work.
func clientSuppliesOrgID(w http.ResponseWriter, r *http.Request) (bool, error) {
	for key := range r.URL.Query() {
		if isOrgKey(key) {
			return true, nil
		}
	}
	for name := range r.Header {
		if isOrgHeader(name) {
			return true, nil
		}
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		return false, err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return false, nil
	}
	var parsed any
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return false, err
	}
	return containsOrgField(parsed), nil
}

func (s *Server) liveAssets(ctx context.Context, token, tokenHash []byte, cursor string) (liveResponse, int, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return liveResponse{}, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var orgID *int64
	err = tx.QueryRow(ctx, `select security.session_org($1::bytea)`, tokenHash).Scan(&orgID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && orgID == nil) {
		return liveResponse{}, http.StatusUnauthorized, nil
	}
	if err != nil {
		return liveResponse{}, 0, err
	}
	requestID, status, err := openLiveRequest(ctx, tx, token, *orgID, cursor)
	if err != nil || status != 0 {
		return liveResponse{}, status, err
	}
	assets, err := loadLiveAssets(ctx, tx)
	if err != nil {
		return liveResponse{}, 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return liveResponse{}, 0, err
	}
	now := s.Now().UTC().Format(time.RFC3339)
	return liveResponse{
		ServerNow:  now,
		NextCursor: requestID,
		PollAfterS: livePollAfterS,
		TimeZone: liveTimeZone{
			Name:    liveTimeZoneName,
			Offsets: []liveOffset{{From: "2026-01-01T00:00:00Z", Minutes: liveTimeZoneMins}},
		},
		Platform: livePlatform{Status: "ok"},
		Assets:   assets,
		Removed:  []any{},
	}, 0, nil
}

func openLiveRequest(ctx context.Context, tx pgx.Tx, token []byte, orgID int64, cursor string) (string, int, error) {
	if cursor != "" {
		var continued bool
		if err := tx.QueryRow(ctx, `select security.continue_request($1::bytea, $2::uuid)`, token, cursor).Scan(&continued); err != nil {
			return "", 0, err
		}
		if !continued {
			return "", http.StatusBadRequest, nil
		}
		return cursor, 0, nil
	}
	var requestID string
	err := tx.QueryRow(ctx, `select security.open_request($1::bytea, $2::bigint, 'asset.live')::text`, token, orgID).Scan(&requestID)
	if err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "28000" {
			return "", http.StatusUnauthorized, nil
		}
		if errors.As(err, &pe) && pe.Code == "42501" {
			return "", http.StatusForbidden, nil
		}
		return "", 0, err
	}
	return requestID, 0, nil
}

func loadLiveAssets(ctx context.Context, tx pgx.Tx) ([]liveAsset, error) {
	entries, order, err := loadAssetEntries(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err := loadPositions(ctx, tx, entries); err != nil {
		return nil, err
	}
	if err := loadSensors(ctx, tx, entries); err != nil {
		return nil, err
	}
	if err := loadOpenAlerts(ctx, tx, entries); err != nil {
		return nil, err
	}
	out := make([]liveAsset, 0, len(order))
	for _, id := range order {
		e := entries[id]
		if !e.canSeePos {
			e.live.Position = nil
			e.live.PositionWhy = "no_permission"
		} else if e.live.Position == nil {
			e.live.PositionWhy = "no_fix"
		} else {
			e.live.PositionWhy = ""
		}
		if e.live.Sensors == nil {
			e.live.Sensors = []liveSensor{}
		}
		out = append(out, e.live)
	}
	return out, nil
}

func loadAssetEntries(ctx context.Context, tx pgx.Tx) (map[int64]*assetEntry, []int64, error) {
	rows, err := tx.Query(ctx, `select a.id, a.org_id, a.name, a.kind,
		(a.org_id = any(security.visible_orgs(true))
		 or exists (select 1 from security.shared_assets('position', true) sp where sp.asset_id = a.id)) as position_allowed
		from asset a order by a.id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	entries := map[int64]*assetEntry{}
	var order []int64
	for rows.Next() {
		var id, orgID int64
		var name, kind string
		var allowed bool
		if err := rows.Scan(&id, &orgID, &name, &kind, &allowed); err != nil {
			return nil, nil, err
		}
		entries[id] = &assetEntry{
			id: id, orgID: orgID, canSeePos: allowed,
			live: liveAsset{
				AssetID:       strconv.FormatInt(id, 10),
				Name:          name,
				Plate:         "",
				Kind:          kind,
				PositionOwner: fmt.Sprintf("org_%d", orgID),
				Sensors:       []liveSensor{},
			},
		}
		order = append(order, id)
	}
	return entries, order, rows.Err()
}

func loadPositions(ctx context.Context, tx pgx.Tx, entries map[int64]*assetEntry) error {
	rows, err := tx.Query(ctx, `select asset_id, observed_at, received_at, lat, lon from position_state`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var assetID int64
		var observed, received time.Time
		var lat, lon int32
		if err := rows.Scan(&assetID, &observed, &received, &lat, &lon); err != nil {
			return err
		}
		e, ok := entries[assetID]
		if !ok {
			continue
		}
		fresh := contracts.NewFreshness(observed, liveSensorCadence)
		freshUntil, lostAt := formatTime(fresh.FreshUntil), formatTime(fresh.LostAt)
		e.live.Position = &livePosition{
			Lat:        float64(lat) / 1e7,
			Lon:        float64(lon) / 1e7,
			ObservedAt: formatTime(observed),
			ReceivedAt: formatTime(received),
			Freshness:  liveFreshness{FreshUntil: &freshUntil, LostAt: &lostAt},
		}
	}
	return rows.Err()
}

func loadSensors(ctx context.Context, tx pgx.Tx, entries map[int64]*assetEntry) error {
	rows, err := tx.Query(ctx, `select asset_id, sensor_id, channel, coalesce(value, 0)::float8, value is not null,
		observed_at, received_at, last_attempt_at, last_quality
		from reading_state order by asset_id, sensor_id, channel`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var assetID, sensorID int64
		var channel string
		var value float64
		var hasValue bool
		var observed, received *time.Time
		var attempt time.Time
		var quality string
		if err := rows.Scan(&assetID, &sensorID, &channel, &value, &hasValue,
			&observed, &received, &attempt, &quality); err != nil {
			return err
		}
		e, ok := entries[assetID]
		if !ok {
			continue
		}
		e.live.Sensors = append(e.live.Sensors, buildLiveSensor(sensorID, channel, value, hasValue, observed, received, attempt, quality))
	}
	return rows.Err()
}

func buildLiveSensor(sensorID int64, channel string, value float64, hasValue bool, observed, received *time.Time, attempt time.Time, quality string) liveSensor {
	s := liveSensor{
		SensorID:    strconv.FormatInt(sensorID, 10),
		Label:       "",
		Channel:     channel,
		Unit:        liveUnit(channel),
		ObservedAt:  formatTimePtr(observed),
		ReceivedAt:  formatTimePtr(received),
		LastAttempt: liveAttempt{At: formatTime(attempt), Quality: quality},
	}
	if hasValue {
		s.Value = &value
	}
	if observed != nil {
		s.ObservedAtEstimated = true
		fresh := contracts.NewFreshness(*observed, liveSensorCadence)
		freshUntil, lostAt := formatTime(fresh.FreshUntil), formatTime(fresh.LostAt)
		s.Freshness = liveFreshness{FreshUntil: &freshUntil, LostAt: &lostAt}
	}
	if quality != string(contracts.Valid) {
		s.Cause = &quality
	}
	return s
}

func liveUnit(channel string) string {
	switch channel {
	case "temperature":
		return "Cel"
	case "humidity":
		return "%"
	default:
		return ""
	}
}

func loadOpenAlerts(ctx context.Context, tx pgx.Tx, entries map[int64]*assetEntry) error {
	rows, err := tx.Query(ctx, `select asset_id, count(*)::int from incident where end_at is null group by asset_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var assetID int64
		var open int
		if err := rows.Scan(&assetID, &open); err != nil {
			return err
		}
		if e, ok := entries[assetID]; ok {
			e.live.Alerts.Open = open
		}
	}
	return rows.Err()
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func formatTimePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := formatTime(*t)
	return &s
}
