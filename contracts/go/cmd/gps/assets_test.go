package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

func assetsDB(t *testing.T, bin, base string) string {
	t.Helper()
	dsn := scratchDatabase(t, base)
	if code, out := runMigrate(t, bin, contractsRoot(t), dsn); code != 0 {
		t.Fatalf("migrate: exit = %d, output: %s", code, out)
	}
	execSQL(t, dsn, `insert into security.org(kind, name) values ('platform', 'PlatformAssets');
		insert into security.org(kind, name, parent_id) select 'customer', 'OwnerOrg', id from security.org where name = 'PlatformAssets';
		insert into security.org(kind, name, parent_id) select 'customer', 'OtherOrg', id from security.org where name = 'PlatformAssets'`)
	return dsn
}

func assetsSignInBody(email string, orgID *int64) string {
	m := map[string]any{"email": email, "password": sessionPassword}
	if orgID != nil {
		m["org_id"] = *orgID
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func assetsSignIn(t *testing.T, p *apiProc, email string, orgID *int64) (int, string) {
	t.Helper()
	resp, body := callAPI(t, p, apiCall{path: "/api/v1/session", body: assetsSignInBody(email, orgID)})
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, body
	}
	for _, c := range resp.Cookies() {
		if c.Name == "__Host-session" && c.Value != "" {
			return resp.StatusCode, c.Name + "=" + c.Value
		}
	}
	t.Fatalf("sign in returned no session cookie: %s", body)
	return resp.StatusCode, ""
}

func mustSignIn(t *testing.T, p *apiProc, email string, orgID *int64) string {
	t.Helper()
	code, out := assetsSignIn(t, p, email, orgID)
	if code != http.StatusOK {
		t.Fatalf("sign in %s: status = %d, body = %s", email, code, out)
	}
	return out
}

func fetchAssets(t *testing.T, p *apiProc, path, cookie, body string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(http.MethodGet, p.addr+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Origin", sessionOrigin)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp, string(raw)
}

func getAssets(t *testing.T, p *apiProc, cookie, path string) map[string]any {
	t.Helper()
	resp, raw := fetchAssets(t, p, path, cookie, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status = %d, body = %s", path, resp.StatusCode, raw)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("response is not JSON: %v: %s", err, raw)
	}
	return m
}

func requireShape(t *testing.T, name string, obj map[string]any, want map[string]string) {
	t.Helper()
	if len(obj) != len(want) {
		got := make([]string, 0, len(obj))
		for k := range obj {
			got = append(got, k)
		}
		sort.Strings(got)
		t.Fatalf("%s keys = %v, want %d keys", name, got, len(want))
	}
	for k, typ := range want {
		v, present := obj[k]
		if !present {
			t.Errorf("%s.%s is missing", name, k)
			continue
		}
		ok := false
		switch typ {
		case "string":
			_, ok = v.(string)
		case "string|null":
			_, isStr := v.(string)
			ok = isStr || v == nil
		case "number":
			_, ok = v.(float64)
		case "bool":
			_, ok = v.(bool)
		case "array":
			_, ok = v.([]any)
		case "object":
			_, ok = v.(map[string]any)
		case "null":
			ok = v == nil
		}
		if !ok {
			t.Errorf("%s.%s = %T %v, want %s", name, k, v, v, typ)
		}
	}
}

func utcTimer(t *testing.T, v any) time.Time {
	t.Helper()
	s, ok := v.(string)
	if !ok {
		t.Fatalf("time = %T %v, want RFC3339 string", v, v)
	}
	tm, err := time.Parse(time.RFC3339, s)
	_, offset := tm.Zone()
	if err != nil || offset != 0 {
		t.Fatalf("time = %q, want UTC RFC3339", s)
	}
	return tm
}

func orgID(t *testing.T, dsn, name string) int64 {
	t.Helper()
	return dbValue[int64](t, dsn, `select id from security.org where name = $1`, name)
}

func ts(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05+00")
}

func assetNamesFrom(t *testing.T, m map[string]any) []string {
	t.Helper()
	raw, ok := m["assets"].([]any)
	if !ok {
		t.Fatalf("assets = %T, want array", m["assets"])
	}
	var names []string
	for _, item := range raw {
		names = append(names, item.(map[string]any)["name"].(string))
	}
	sort.Strings(names)
	return names
}

func seedOwnerAsset(t *testing.T, dsn string) (int64, time.Time) {
	t.Helper()
	owner := orgID(t, dsn, "OwnerOrg")
	execSQL(t, dsn, fmt.Sprintf(`insert into asset(org_id, name, kind) values (%d, 'truck-1', 'trailer');
		insert into security.sensor(mac, org_id, label) values ('7CD9F4000201', %d, 'Fond'), ('7CD9F4000202', %d, 'Porte')`, owner, owner, owner))
	assetID := dbValue[int64](t, dsn, `select id from asset where name = 'truck-1'`)
	s1 := dbValue[int64](t, dsn, `select id from security.sensor where mac = '7CD9F4000201'`)
	s2 := dbValue[int64](t, dsn, `select id from security.sensor where mac = '7CD9F4000202'`)
	now := time.Now().UTC().Truncate(time.Second)
	validObs, oldObs := now.Add(-20*time.Second), now.Add(-32*time.Minute)
	execSQL(t, dsn, fmt.Sprintf(`insert into reading_state(org_id, asset_id, sensor_id, channel, value, observed_at, received_at, last_attempt_at, last_quality) values
		(%d, %d, %d, 'temperature', 4.8, '%s', '%s', '%s', 'valid'),
		(%d, %d, %d, 'temperature', 5.1, '%s', '%s', '%s', 'sensor_error');
		insert into position_state(org_id, asset_id, observed_at, received_at, lat, lon) values
		(%d, %d, '%s', '%s', 367538000, 30588000)`,
		owner, assetID, s1, ts(validObs), ts(validObs.Add(2*time.Second)), ts(validObs),
		owner, assetID, s2, ts(oldObs), ts(oldObs.Add(2*time.Second)), ts(now),
		owner, assetID, ts(now.Add(-5*time.Second)), ts(now.Add(-3*time.Second))))
	return assetID, now
}

// TestAssets covers H1-13 against the real gps binary and scratch databases.
func TestAssets(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	t.Run("requires a session and rejects org_id before the database", func(t *testing.T) {
		dsn := assetsDB(t, bin, base)
		createSessionUser(t, bin, dsn, "ana@example.com", "OwnerOrg", "operator", sessionPassword)
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		if resp, _ := fetchAssets(t, p, "/api/v1/assets", "", "", nil); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("no cookie: status = %d, want 401", resp.StatusCode)
		}
		if resp, _ := fetchAssets(t, p, "/api/v1/assets", "__Host-session=not-base64!", "", nil); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("bad cookie: status = %d, want 401", resp.StatusCode)
		}
		if resp, _ := fetchAssets(t, p, "/api/v1/assets?org_id=1", "", "", nil); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("org_id without a session: status = %d, want 400", resp.StatusCode)
		}
		cookie := mustSignIn(t, p, "ana@example.com", nil)
		cases := []struct {
			name, path, body string
			headers          map[string]string
		}{
			{"query", "/api/v1/assets?org_id=1", "", nil}, {"body", "/api/v1/assets", `{"org_id":1}`, nil},
			{"header X-Org-Id", "/api/v1/assets", "", map[string]string{"X-Org-Id": "1"}}, {"header X-Organization-Id", "/api/v1/assets", "", map[string]string{"X-Organization-Id": "1"}},
			{"header Organization", "/api/v1/assets", "", map[string]string{"Organization": "1"}},
			{"query organization_id", "/api/v1/assets?organization_id=1", "", nil}, {"body organization_id", "/api/v1/assets", `{"organization_id":1}`, nil},
			{"header Organization-Id", "/api/v1/assets", "", map[string]string{"Organization-Id": "1"}},
			{"header X-Org", "/api/v1/assets", "", map[string]string{"X-Org": "1"}},
		}
		before := dbValue[int](t, dsn, `select count(*)::int from security.access_log`)
		for _, tc := range cases {
			if resp, _ := fetchAssets(t, p, tc.path, cookie, tc.body, tc.headers); resp.StatusCode != http.StatusBadRequest {
				t.Errorf("%s: status = %d, want 400", tc.name, resp.StatusCode)
			}
		}
		if after := dbValue[int](t, dsn, `select count(*)::int from security.access_log`); after != before {
			t.Fatalf("rejected org_id requests wrote %d access log rows", after-before)
		}
	})
	t.Run("single and multi organization sign-in chooses the organization", func(t *testing.T) {
		dsn := assetsDB(t, bin, base)
		owner, other := orgID(t, dsn, "OwnerOrg"), orgID(t, dsn, "OtherOrg")
		execSQL(t, dsn, fmt.Sprintf(`insert into asset(org_id, name, kind) values (%d, 'owner-asset', 'truck'), (%d, 'other-asset', 'trailer')`, owner, other))
		createSessionUser(t, bin, dsn, "multi@example.com", "OwnerOrg", "operator", sessionPassword)
		execSQL(t, dsn, `insert into security.membership(user_id, org_id, role)
			select u.id, o.id, 'reader' from security.app_user u, security.org o
			where u.email = 'multi@example.com' and o.name = 'OtherOrg'`)
		createSessionUser(t, bin, dsn, "single@example.com", "OtherOrg", "reader", sessionPassword)
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		for _, tc := range []struct {
			org  *int64
			want int
		}{{nil, 0}, {func() *int64 { x := int64(999999); return &x }(), 0}} {
			code, _ := assetsSignIn(t, p, "multi@example.com", tc.org)
			if code != http.StatusUnauthorized && code != http.StatusForbidden {
				t.Fatalf("multi-org bad choice %v: status = %d, want 401 or 403", tc.org, code)
			}
			if n := dbValue[int](t, dsn, `select count(*)::int from security.session s join security.app_user u on u.id = s.user_id where u.email = 'multi@example.com'`); n != tc.want {
				t.Fatalf("rejected multi-org sign-in created %d sessions, want %d", n, tc.want)
			}
		}
		for _, tc := range []struct {
			org         int64
			name, other string
		}{
			{owner, "owner-asset", "other-asset"}, {other, "other-asset", "owner-asset"},
		} {
			org := tc.org
			cookie := mustSignIn(t, p, "multi@example.com", &org)
			if got := dbValue[int](t, dsn, `select count(*)::int from security.session s join security.app_user u on u.id = s.user_id
				where u.email = 'multi@example.com' and s.org_id = $1 and s.revoked_at is null`, org); got != 1 {
				t.Fatalf("sessions for org %d = %d, want 1", org, got)
			}
			names := assetNamesFrom(t, getAssets(t, p, cookie, "/api/v1/assets"))
			if len(names) != 1 || names[0] != tc.name {
				t.Fatalf("assets for org %d = %v, want [%s] only (not %s)", org, names, tc.name, tc.other)
			}
		}
		cookie := mustSignIn(t, p, "single@example.com", nil)
		if names := assetNamesFrom(t, getAssets(t, p, cookie, "/api/v1/assets")); len(names) != 1 || names[0] != "other-asset" {
			t.Fatalf("single-org assets = %v, want [other-asset]", names)
		}
	})
	t.Run("shape, freshness, units and UTC times match live.example.json", func(t *testing.T) {
		dsn := assetsDB(t, bin, base)
		_, now := seedOwnerAsset(t, dsn)
		createSessionUser(t, bin, dsn, "ana@example.com", "OwnerOrg", "operator", sessionPassword)
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		cookie := mustSignIn(t, p, "ana@example.com", nil)
		before := time.Now().UTC().Add(-5 * time.Second)
		m := getAssets(t, p, cookie, "/api/v1/assets")
		requireShape(t, "root", m, map[string]string{"server_now": "string", "next_cursor": "string", "poll_after_s": "number", "time_zone": "object", "platform": "object", "assets": "array", "removed": "array"})
		if sn := utcTimer(t, m["server_now"]); sn.Before(before) || sn.After(time.Now().UTC().Add(5*time.Second)) {
			t.Errorf("server_now = %v is not server time", sn)
		}
		if m["next_cursor"] == "" {
			t.Errorf("next_cursor is empty")
		}
		tz := m["time_zone"].(map[string]any)
		requireShape(t, "time_zone", tz, map[string]string{"name": "string", "offsets": "array"})
		offsets := tz["offsets"].([]any)
		if len(offsets) == 0 {
			t.Fatalf("time_zone.offsets is empty")
		}
		off := offsets[0].(map[string]any)
		requireShape(t, "time_zone.offsets[0]", off, map[string]string{"from": "string", "minutes": "number"})
		utcTimer(t, off["from"])
		platform := m["platform"].(map[string]any)
		requireShape(t, "platform", platform, map[string]string{"status": "string", "since": "null"})
		if removed := m["removed"].([]any); len(removed) != 0 {
			t.Errorf("removed = %v, want []", removed)
		}
		assets := m["assets"].([]any)
		if len(assets) != 1 {
			t.Fatalf("assets = %d, want 1", len(assets))
		}
		a := assets[0].(map[string]any)
		requireShape(t, "asset", a, map[string]string{"asset_id": "string", "name": "string", "plate": "string", "kind": "string", "position": "object", "position_why": "string", "position_owner": "string", "sensors": "array", "alerts": "object"})
		if a["position_why"] != "" || a["position_owner"] == "" {
			t.Errorf("position_why = %v, position_owner = %v", a["position_why"], a["position_owner"])
		}
		pos := a["position"].(map[string]any)
		requireShape(t, "position", pos, map[string]string{"lat": "number", "lon": "number", "observed_at": "string", "received_at": "string", "freshness": "object"})
		utcTimer(t, pos["observed_at"])
		utcTimer(t, pos["received_at"])
		pf := pos["freshness"].(map[string]any)
		requireShape(t, "position.freshness", pf, map[string]string{"fresh_until": "string", "lost_at": "string"})
		utcTimer(t, pf["fresh_until"])
		utcTimer(t, pf["lost_at"])
		alerts := a["alerts"].(map[string]any)
		requireShape(t, "alerts", alerts, map[string]string{"open": "number", "highest": "string|null"})
		sensors := a["sensors"].([]any)
		if len(sensors) != 2 {
			t.Fatalf("sensors = %d, want 2", len(sensors))
		}
		for _, item := range sensors {
			s := item.(map[string]any)
			requireShape(t, "sensor", s, map[string]string{"sensor_id": "string", "label": "string", "channel": "string", "value": "number", "unit": "string", "observed_at": "string", "observed_at_estimated": "bool", "received_at": "string", "freshness": "object", "last_attempt": "object", "cause": "string|null"})
			if s["channel"] != "temperature" || s["unit"] != "Cel" {
				t.Errorf("channel/unit = %v/%v, want temperature/Cel", s["channel"], s["unit"])
			}
			obs := utcTimer(t, s["observed_at"])
			utcTimer(t, s["received_at"])
			f := s["freshness"].(map[string]any)
			fresh, lost := utcTimer(t, f["fresh_until"]), utcTimer(t, f["lost_at"])
			if fresh.Sub(obs) != 60*time.Second || lost.Sub(obs) != 5*time.Minute {
				t.Errorf("freshness = fresh +%v lost +%v from observed, want +1m and +5m", fresh.Sub(obs), lost.Sub(obs))
			}
			la := s["last_attempt"].(map[string]any)
			requireShape(t, "last_attempt", la, map[string]string{"at": "string", "quality": "string"})
			utcTimer(t, la["at"])
			switch la["quality"] {
			case "valid":
				if s["cause"] != nil {
					t.Errorf("valid sensor cause = %v, want null", s["cause"])
				}
			case "sensor_error":
				if s["cause"] != "sensor_error" {
					t.Errorf("sensor_error cause = %v, want sensor_error", s["cause"])
				}
				if !obs.Before(now.Add(-30 * time.Minute)) {
					t.Errorf("sensor error observed_at = %v, want the old valid reading", obs)
				}
			default:
				t.Errorf("unexpected quality %v", la["quality"])
			}
		}
	})
	t.Run("position is null without permission and present with it", func(t *testing.T) {
		dsn := assetsDB(t, bin, base)
		assetID, _ := seedOwnerAsset(t, dsn)
		owner, other := orgID(t, dsn, "OwnerOrg"), orgID(t, dsn, "OtherOrg")
		createSessionUser(t, bin, dsn, "reader@example.com", "OtherOrg", "reader", sessionPassword)
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		cookie := mustSignIn(t, p, "reader@example.com", nil)
		execSQL(t, dsn, fmt.Sprintf(`insert into asset_permission(org_id, grantee_org_id, asset_id, data_kind, valid_from)
			values (%d, %d, %d, 'sensor', '2020-01-01')`, owner, other, assetID))
		m := getAssets(t, p, cookie, "/api/v1/assets")
		assets := m["assets"].([]any)
		if len(assets) != 1 {
			t.Fatalf("shared assets = %d, want 1", len(assets))
		}
		a := assets[0].(map[string]any)
		if a["position"] != nil || a["position_why"] != "no_permission" {
			t.Fatalf("without position permission: position = %v, why = %v", a["position"], a["position_why"])
		}
		if len(a["sensors"].([]any)) == 0 {
			t.Fatalf("temperature sensor disappeared without position permission")
		}
		execSQL(t, dsn, fmt.Sprintf(`insert into asset_permission(org_id, grantee_org_id, asset_id, data_kind, valid_from)
			values (%d, %d, %d, 'position', '2020-01-01')`, owner, other, assetID))
		a = getAssets(t, p, cookie, "/api/v1/assets")["assets"].([]any)[0].(map[string]any)
		pos, ok := a["position"].(map[string]any)
		if !ok {
			t.Fatalf("position with permission = %v, want object", a["position"])
		}
		if lat, _ := pos["lat"].(float64); math.Abs(lat-36.7538) > 1e-6 {
			t.Errorf("position lat = %v, want 36.7538", pos["lat"])
		}
	})
	t.Run("cursor round-trips through continue_request", func(t *testing.T) {
		dsn := assetsDB(t, bin, base)
		seedOwnerAsset(t, dsn)
		createSessionUser(t, bin, dsn, "ana@example.com", "OwnerOrg", "operator", sessionPassword)
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		cookie := mustSignIn(t, p, "ana@example.com", nil)
		first := getAssets(t, p, cookie, "/api/v1/assets")
		cursor, _ := first["next_cursor"].(string)
		if cursor == "" {
			t.Fatalf("first response has no next_cursor")
		}
		if n := dbValue[int](t, dsn, `select count(*)::int from security.access_log where action = 'asset.live'`); n != 1 {
			t.Fatalf("live requests logged = %d, want 1", n)
		}
		second := getAssets(t, p, cookie, "/api/v1/assets?cursor="+url.QueryEscape(cursor))
		if second["next_cursor"] != cursor {
			t.Errorf("continued next_cursor = %v, want %v", second["next_cursor"], cursor)
		}
		if got := assetNamesFrom(t, second); len(got) != 1 || got[0] != "truck-1" {
			t.Errorf("continued assets = %v, want [truck-1]", got)
		}
		if n := dbValue[int](t, dsn, `select count(*)::int from security.access_log where action = 'asset.live'`); n != 1 {
			t.Fatalf("continuing logged a second request: %d rows, want 1", n)
		}
	})

	t.Run("100 assets answer under 300 ms at p95", func(t *testing.T) {
		dsn := assetsDB(t, bin, base)
		execSQL(t, dsn, `insert into security.org(kind, name, parent_id) select 'customer', 'PerfOrg', id from security.org where name = 'PlatformAssets';
			insert into asset(org_id, name, kind)
			select o.id, 'asset_' || g, 'truck' from security.org o, generate_series(1, 100) g where o.name = 'PerfOrg';
			insert into reading_state(org_id, asset_id, sensor_id, channel, value, observed_at, received_at, last_attempt_at, last_quality)
			select a.org_id, a.id, a.id * 10 + g, 'temperature', 4.5, now() - interval '10 seconds', now() - interval '8 seconds', now(), 'valid'
			from asset a, generate_series(1, 2) g where a.org_id = (select id from security.org where name = 'PerfOrg');
			insert into reading(org_id, asset_id, sensor_id, channel, observed_at, estimated_time, received_at, value, quality, error, device_id)
			select a.org_id, a.id, a.id * 10 + 1, 'temperature', now() - interval '10 seconds', true, now() - interval '8 seconds', 4.5, 'valid', null, 1
			from asset a where a.org_id = (select id from security.org where name = 'PerfOrg');
			insert into position_state(org_id, asset_id, observed_at, received_at, lat, lon)
			select a.org_id, a.id, now() - interval '5 seconds', now() - interval '3 seconds', 367538000, 30588000
			from asset a where a.org_id = (select id from security.org where name = 'PerfOrg')`)
		createSessionUser(t, bin, dsn, "perf@example.com", "PerfOrg", "operator", sessionPassword)
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		cookie := mustSignIn(t, p, "perf@example.com", nil)
		client := &http.Client{Timeout: 10 * time.Second}
		get := func() (int, []byte) {
			req, err := http.NewRequest(http.MethodGet, p.addr+"/api/v1/assets", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Cookie", cookie)
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			raw, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, raw
		}
		for i := 0; i < 2; i++ {
			if status, raw := get(); status != http.StatusOK {
				t.Fatalf("warm-up %d: status = %d, body = %s", i, status, raw)
			}
		}
		durations := make([]time.Duration, 0, 20)
		var last []byte
		for i := 0; i < 20; i++ {
			start := time.Now()
			status, raw := get()
			elapsed := time.Since(start)
			if status != http.StatusOK {
				t.Fatalf("request %d: status = %d, body = %s", i, status, raw)
			}
			durations = append(durations, elapsed)
			last = raw
		}
		var parsed map[string]any
		if err := json.Unmarshal(last, &parsed); err != nil {
			t.Fatal(err)
		}
		if got := len(parsed["assets"].([]any)); got != 100 {
			t.Fatalf("assets = %d, want 100", got)
		}
		sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
		p95 := durations[int(math.Ceil(0.95*float64(len(durations))))-1]
		t.Logf("100 assets p95 = %v over 20 requests", p95)
		if p95 >= 300*time.Millisecond {
			t.Fatalf("p95 = %v, want under 300 ms", p95)
		}
	})
}
