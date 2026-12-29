package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func seedAlert(t *testing.T, dsn, org, assetName string) (noticeID, assetID, incidentID int64) {
	t.Helper()
	oid := orgID(t, dsn, org)
	execSQL(t, dsn, fmt.Sprintf(`insert into asset(org_id, name, kind) values (%d, '%s', 'trailer');
		insert into rule(org_id, name, channel, min) values (%d, 'Cold', 'temperature', 2);
		insert into incident(org_id, rule_id, asset_id, start, origin)
			select %d, r.id, a.id, '2026-12-20 08:00:00+00', 'live' from rule r, asset a where r.org_id = %d and a.name = '%s';
		insert into notice(org_id, rule_id, asset_id, incident_id, start, kind)
			select %d, r.id, a.id, i.id, '2026-12-20 08:00:00+00', 'opened' from rule r, asset a, incident i
			where r.org_id = %d and a.name = '%s' and i.asset_id = a.id`, oid, assetName, oid, oid, oid, assetName, oid, oid, assetName))
	assetID = dbValue[int64](t, dsn, `select id from asset where name = $1`, assetName)
	incidentID = dbValue[int64](t, dsn, `select id from incident where asset_id = $1`, assetID)
	noticeID = dbValue[int64](t, dsn, `select id from notice where asset_id = $1`, assetID)
	return noticeID, assetID, incidentID
}

func seedReading(t *testing.T, dsn, org string, assetID int64, sensorID int, observed time.Time, value float64) {
	t.Helper()
	oid := orgID(t, dsn, org)
	execSQL(t, dsn, fmt.Sprintf(`insert into reading(org_id, asset_id, sensor_id, channel, observed_at, estimated_time, received_at, value, quality, error, device_id)
		values (%d, %d, %d, 'temperature', '%s', false, '%s', %g, 'valid', null, 21)`,
		oid, assetID, sensorID, ts(observed), ts(observed.Add(2*time.Second)), value))
}

func TestHistory(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	t.Run("validates session, org selector and interval before touching the log", func(t *testing.T) {
		dsn := assetsDB(t, bin, base)
		createSessionUser(t, bin, dsn, "ana@example.com", "OwnerOrg", "operator", sessionPassword)
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		cookie := mustSignIn(t, p, "ana@example.com", nil)
		now := time.Now().UTC().Truncate(time.Second)
		from, to := now.Add(-time.Hour), now.Add(23*time.Hour)
		q := fmt.Sprintf("/api/v1/assets/1/readings?from=%s&to=%s", from.Format(time.RFC3339), to.Format(time.RFC3339))
		before := dbValue[int](t, dsn, `select count(*)::int from security.access_log`)
		if resp, _ := fetchAssets(t, p, q, "", "", nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("no session: status = %d, want 401", resp.StatusCode)
		}
		for _, path := range []string{
			"/api/v1/assets/1/readings",
			fmt.Sprintf("/api/v1/assets/1/readings?from=%s&to=%s", from.Format(time.RFC3339), from.Add(25*time.Hour).Format(time.RFC3339)),
			fmt.Sprintf("/api/v1/assets/1/readings?from=nope&to=%s", to.Format(time.RFC3339)),
			fmt.Sprintf("/api/v1/assets/1/readings?org_id=1&from=%s&to=%s", from.Format(time.RFC3339), to.Format(time.RFC3339)),
		} {
			if resp, _ := fetchAssets(t, p, path, cookie, "", nil); resp.StatusCode != http.StatusBadRequest {
				t.Errorf("%s: status = %d, want 400", path, resp.StatusCode)
			}
		}
		if resp, _ := fetchAssets(t, p, q, cookie, "", map[string]string{"Organization-Id": "1"}); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("org header: status = %d, want 400", resp.StatusCode)
		}
		if resp, _ := fetchAssets(t, p, "/api/v1/assets/abc/readings", cookie, "", nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("bad asset id: status = %d, want 404", resp.StatusCode)
		}
		if after := dbValue[int](t, dsn, `select count(*)::int from security.access_log`); after != before {
			t.Fatalf("rejected requests wrote %d access log rows", after-before)
		}
	})

	t.Run("returns readings with gaps marked and logs asset and interval", func(t *testing.T) {
		dsn := assetsDB(t, bin, base)
		createSessionUser(t, bin, dsn, "ana@example.com", "OwnerOrg", "operator", sessionPassword)
		oid := orgID(t, dsn, "OwnerOrg")
		execSQL(t, dsn, fmt.Sprintf(`insert into asset(org_id, name, kind) values (%d, 'truck-h', 'trailer')`, oid))
		assetID := dbValue[int64](t, dsn, `select id from asset where name = 'truck-h'`)
		now := time.Now().UTC().Truncate(time.Second)
		execSQL(t, dsn, fmt.Sprintf(`select security.ensure_partitions('%s')`, now.Format("2006-01-02")))
		from := now.Add(-2 * time.Hour)
		seedReading(t, dsn, "OwnerOrg", assetID, 11, from.Add(10*time.Second), 4.1)
		seedReading(t, dsn, "OwnerOrg", assetID, 11, from.Add(20*time.Second), 4.2)
		seedReading(t, dsn, "OwnerOrg", assetID, 11, from.Add(320*time.Second), 4.3)
		execSQL(t, dsn, fmt.Sprintf(`insert into reading_state(org_id, asset_id, sensor_id, channel, value, observed_at, received_at, last_attempt_at, last_quality)
			values (%d, %d, 12, 'temperature', 5.0, '%s', '%s', '%s', 'sensor_error')`, oid, assetID, ts(now.Add(-48*time.Hour)), ts(now.Add(-48*time.Hour)), ts(now.Add(-48*time.Hour))))
		to := from.Add(24 * time.Hour)
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		cookie := mustSignIn(t, p, "ana@example.com", nil)
		path := fmt.Sprintf("/api/v1/assets/%d/readings?from=%s&to=%s", assetID, from.Format(time.RFC3339), to.Format(time.RFC3339))
		resp, body := fetchAssets(t, p, path, cookie, "", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("readings: status = %d, body = %s", resp.StatusCode, body)
		}
		var out struct {
			AssetID string `json:"asset_id"`
			From    string `json:"from"`
			To      string `json:"to"`
			Sensors []struct {
				SensorID string `json:"sensor_id"`
				Channel  string `json:"channel"`
				Unit     string `json:"unit"`
				Points   []struct {
					ObservedAt string   `json:"observed_at"`
					Value      *float64 `json:"value"`
					Quality    *string  `json:"quality"`
				} `json:"points"`
				Gaps []struct {
					From string `json:"from"`
					To   string `json:"to"`
				} `json:"gaps"`
			} `json:"sensors"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatalf("decode: %v; body = %s", err, body)
		}
		if out.AssetID != fmt.Sprint(assetID) || out.From != from.Format(time.RFC3339) || out.To != to.Format(time.RFC3339) {
			t.Errorf("envelope = %+v", out)
		}
		if len(out.Sensors) != 2 || out.Sensors[0].SensorID != "11" || out.Sensors[0].Channel != "temperature" || out.Sensors[0].Unit != "Cel" {
			t.Fatalf("sensors = %+v", out.Sensors)
		}
		s := out.Sensors[0]
		if len(s.Points) != 3 || s.Points[2].Value == nil || math.Abs(*s.Points[2].Value-4.3) > 0.01 || s.Points[0].Quality == nil || *s.Points[0].Quality != "valid" {
			t.Errorf("points = %+v", s.Points)
		}
		if len(s.Gaps) != 2 || s.Gaps[0].From != from.Add(20*time.Second).Format(time.RFC3339) || s.Gaps[0].To != from.Add(320*time.Second).Format(time.RFC3339) || s.Gaps[1].To != to.Format(time.RFC3339) {
			t.Errorf("gaps = %+v", s.Gaps)
		}
		if out.Sensors[1].SensorID != "12" || out.Sensors[0].SensorID != "11" || len(out.Sensors[1].Points) != 0 || len(out.Sensors[1].Gaps) != 1 || out.Sensors[1].Gaps[0].From != from.Format(time.RFC3339) || out.Sensors[1].Gaps[0].To != to.Format(time.RFC3339) {
			t.Errorf("offline sensor is not shown as a whole-interval gap: %+v", out.Sensors)
		}
		userID := dbValue[int64](t, dsn, `select id from security.app_user where email = 'ana@example.com'`)
		if got := dbValue[int](t, dsn, `select count(*)::int from security.access_log where action = 'asset.history' and asset_id = $1 and valid_from = $2::timestamptz and valid_to = $3::timestamptz and user_id = $4 and org_id = $5`, assetID, ts(from), ts(to), userID, oid); got != 1 {
			t.Fatalf("asset.history log rows = %d, want 1 with asset and interval", got)
		}
	})

	t.Run("unknown and other-company assets answer the same 404", func(t *testing.T) {
		dsn := assetsDB(t, bin, base)
		createSessionUser(t, bin, dsn, "ana@example.com", "OwnerOrg", "operator", sessionPassword)
		other := orgID(t, dsn, "OtherOrg")
		execSQL(t, dsn, fmt.Sprintf(`insert into asset(org_id, name, kind) values (%d, 'secret', 'trailer')`, other))
		otherID := dbValue[int64](t, dsn, `select id from asset where name = 'secret'`)
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		cookie := mustSignIn(t, p, "ana@example.com", nil)
		now := time.Now().UTC().Truncate(time.Second)
		q := fmt.Sprintf("readings?from=%s&to=%s", now.Add(-time.Hour).Format(time.RFC3339), now.Format(time.RFC3339))
		resp1, body1 := fetchAssets(t, p, fmt.Sprintf("/api/v1/assets/%d/%s", otherID, q), cookie, "", nil)
		resp2, body2 := fetchAssets(t, p, fmt.Sprintf("/api/v1/assets/%d/%s", 999999, q), cookie, "", nil)
		if resp1.StatusCode != http.StatusNotFound || resp2.StatusCode != http.StatusNotFound {
			t.Fatalf("statuses = %d and %d, want 404", resp1.StatusCode, resp2.StatusCode)
		}
		if body := strings.TrimSpace(body1); body != strings.TrimSpace(body2) {
			t.Errorf("other-company body %q differs from unknown %q", body1, body2)
		}
	})
}

func TestAlerts(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	t.Run("lists only own org alerts and logs alert.read", func(t *testing.T) {
		dsn := assetsDB(t, bin, base)
		createSessionUser(t, bin, dsn, "ana@example.com", "OwnerOrg", "operator", sessionPassword)
		createSessionUser(t, bin, dsn, "bob@example.com", "OtherOrg", "operator", sessionPassword)
		noticeA, _, _ := seedAlert(t, dsn, "OwnerOrg", "truck-a")
		noticeB, _, _ := seedAlert(t, dsn, "OtherOrg", "truck-b")
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		cookieA := mustSignIn(t, p, "ana@example.com", nil)
		resp, body := fetchAssets(t, p, "/api/v1/alerts", cookieA, "", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("alerts: status = %d, body = %s", resp.StatusCode, body)
		}
		var out struct {
			Alerts []struct {
				ID      int64  `json:"id"`
				AssetID string `json:"asset_id"`
				Kind    string `json:"kind"`
				Open    bool   `json:"open"`
				AckedBy *int64 `json:"acked_by"`
			} `json:"alerts"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatalf("decode: %v; body = %s", err, body)
		}
		if len(out.Alerts) != 1 || out.Alerts[0].ID != noticeA || out.Alerts[0].AssetID != fmt.Sprint(dbValue[int64](t, dsn, `select id from asset where name = 'truck-a'`)) || out.Alerts[0].Kind != "opened" || !out.Alerts[0].Open || out.Alerts[0].AckedBy != nil {
			t.Errorf("alerts for OwnerOrg = %s", body)
		}
		if noticeA == noticeB {
			t.Fatal("seeded notices share id")
		}
		if got := dbValue[int](t, dsn, `select count(*)::int from security.access_log where action = 'alert.read' and org_id = $1`, orgID(t, dsn, "OwnerOrg")); got != 1 {
			t.Fatalf("alert.read log rows = %d, want 1", got)
		}
		cookieB := mustSignIn(t, p, "bob@example.com", nil)
		_, bodyB := fetchAssets(t, p, "/api/v1/alerts", cookieB, "", nil)
		if !strings.Contains(bodyB, fmt.Sprintf(`"id":%d`, noticeB)) || strings.Contains(bodyB, fmt.Sprintf(`"id":%d`, noticeA)) {
			t.Errorf("alerts for OtherOrg = %s", bodyB)
		}
		if resp, _ := fetchAssets(t, p, "/api/v1/alerts", "", "", nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("no session: status = %d, want 401", resp.StatusCode)
		}
	})

	t.Run("I'm on it saves who and when, does not close, and reader cannot use it", func(t *testing.T) {
		dsn := assetsDB(t, bin, base)
		createSessionUser(t, bin, dsn, "ana@example.com", "OwnerOrg", "operator", sessionPassword)
		createSessionUser(t, bin, dsn, "rita@example.com", "OwnerOrg", "reader", sessionPassword)
		createSessionUser(t, bin, dsn, "bob@example.com", "OtherOrg", "operator", sessionPassword)
		noticeA, _, incidentA := seedAlert(t, dsn, "OwnerOrg", "truck-a")
		noticeB, _, _ := seedAlert(t, dsn, "OtherOrg", "truck-b")
		anaID := dbValue[int64](t, dsn, `select id from security.app_user where email = 'ana@example.com'`)
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		cookieA := mustSignIn(t, p, "ana@example.com", nil)
		resp, body := callAPI(t, p, apiCall{method: http.MethodPost, path: fmt.Sprintf("/api/v1/alerts/%d/acknowledge", noticeA), cookie: cookieA})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("acknowledge: status = %d, body = %s", resp.StatusCode, body)
		}
		var ack struct {
			ID      int64  `json:"id"`
			AckedBy int64  `json:"acked_by"`
			AckedAt string `json:"acked_at"`
		}
		if err := json.Unmarshal([]byte(body), &ack); err != nil {
			t.Fatalf("decode: %v; body = %s", err, body)
		}
		at, err := time.Parse(time.RFC3339, ack.AckedAt)
		if err != nil || ack.ID != noticeA || ack.AckedBy != anaID || time.Since(at).Abs() > time.Minute {
			t.Errorf("ack response = %s (ana id %d)", body, anaID)
		}
		if got := dbValue[int](t, dsn, `select count(*)::int from notice where id = $1 and acked_by = $2 and acked_at is not null`, noticeA, anaID); got != 1 {
			t.Errorf("database did not save who and when")
		}
		if got := dbValue[int](t, dsn, `select count(*)::int from incident where id = $1 and end_at is null`, incidentA); got != 1 {
			t.Errorf("acknowledging closed the incident")
		}
		if got := dbValue[int](t, dsn, `select count(*)::int from security.access_log where action = 'write' and org_id = $1 and user_id = $2`, orgID(t, dsn, "OwnerOrg"), anaID); got != 1 {
			t.Errorf("write log rows = %d, want 1", got)
		}
		resp, again := callAPI(t, p, apiCall{method: http.MethodPost, path: fmt.Sprintf("/api/v1/alerts/%d/acknowledge", noticeA), cookie: cookieA})
		if resp.StatusCode != http.StatusOK || again != body {
			t.Errorf("second acknowledge changed the answer: %d %s", resp.StatusCode, again)
		}
		cookieR := mustSignIn(t, p, "rita@example.com", nil)
		resp, _ = callAPI(t, p, apiCall{method: http.MethodPost, path: fmt.Sprintf("/api/v1/alerts/%d/acknowledge", noticeA), cookie: cookieR})
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("reader acknowledge: status = %d, want 403", resp.StatusCode)
		}
		if got := dbValue[int](t, dsn, `select count(*)::int from notice where id = $1 and acked_by = $2`, noticeA, anaID); got != 1 {
			t.Errorf("reader changed the acknowledgement")
		}
		mustSignIn(t, p, "bob@example.com", nil)
		resp1, body1 := callAPI(t, p, apiCall{method: http.MethodPost, path: fmt.Sprintf("/api/v1/alerts/%d/acknowledge", noticeB), cookie: cookieA})
		resp2, body2 := callAPI(t, p, apiCall{method: http.MethodPost, path: "/api/v1/alerts/999999/acknowledge", cookie: cookieA})
		if resp1.StatusCode != http.StatusNotFound || resp2.StatusCode != http.StatusNotFound || body1 != body2 {
			t.Errorf("other-company and unknown ids differ: %d %q vs %d %q", resp1.StatusCode, body1, resp2.StatusCode, body2)
		}
		if got := dbValue[int](t, dsn, `select count(*)::int from notice where id = $1 and acked_by is null`, noticeB); got != 1 {
			t.Errorf("other-company notice was changed")
		}
		if resp, _ := callAPI(t, p, apiCall{method: http.MethodPost, path: fmt.Sprintf("/api/v1/alerts/%d/acknowledge?org_id=1", noticeA), cookie: cookieA}); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("client org_id: status = %d, want 400", resp.StatusCode)
		}
		if resp, _ := callAPI(t, p, apiCall{method: http.MethodPost, path: fmt.Sprintf("/api/v1/alerts/%d/acknowledge", noticeA), cookie: cookieA, origin: "http://evil.example"}); resp.StatusCode != http.StatusForbidden {
			t.Errorf("foreign origin: status = %d, want 403", resp.StatusCode)
		}
		if resp, _ := callAPI(t, p, apiCall{method: http.MethodPost, path: fmt.Sprintf("/api/v1/alerts/%d/acknowledge", noticeA)}); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("no session: status = %d, want 401", resp.StatusCode)
		}
	})
}
