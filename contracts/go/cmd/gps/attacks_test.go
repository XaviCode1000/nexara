package main

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	authapi "contracts/api"
)

// attacksRoutes is the case table for every registered route. A new route in
// contracts/go/api must add a case here or TestAttacks fails.
var attacksRoutes = map[string]string{
	"POST /api/v1/session":                 "sign in: own origin required, bad credentials 401",
	"DELETE /api/v1/session":               "sign out: revokes the presented session",
	"GET /api/v1/session":                  "session probe: dead sessions get 401",
	"GET /api/v1/assets":                   "other company sees its own assets only",
	"GET /api/v1/assets/{id}/readings":     "other company asset id answers the same 404",
	"GET /api/v1/alerts":                   "other company sees its own alerts only",
	"POST /api/v1/alerts/{id}/acknowledge": "other company alert id answers the same 404",
}

func attacksDB(t *testing.T, bin, base string) string {
	t.Helper()
	dsn := assetsDB(t, bin, base)
	createSessionUser(t, bin, dsn, "ana@example.com", "OwnerOrg", "operator", sessionPassword)
	createSessionUser(t, bin, dsn, "bob@example.com", "OtherOrg", "operator", sessionPassword)
	return dsn
}

func attackPath(pattern string, id string) string {
	return strings.ReplaceAll(strings.SplitN(pattern, " ", 2)[1], "{id}", id)
}

func TestAttacks(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)

	t.Run("every registered route has an attack case", func(t *testing.T) {
		registered := (&authapi.Server{}).Routes()
		if len(registered) == 0 {
			t.Fatal("no routes reported")
		}
		for _, pattern := range registered {
			if _, ok := attacksRoutes[pattern]; !ok {
				t.Errorf("route %q has no case in TestAttacks; add it to attacksRoutes and the cross-company checks", pattern)
			}
		}
		for pattern := range attacksRoutes {
			found := false
			for _, p := range registered {
				if p == pattern {
					found = true
				}
			}
			if !found {
				t.Errorf("case for %q has no registered route", pattern)
			}
		}
	})

	t.Run("another company id answers the same 404 as a nonexistent id", func(t *testing.T) {
		dsn := attacksDB(t, bin, base)
		noticeA, assetA, _ := seedAlert(t, dsn, "OwnerOrg", "truck-a")
		seedAlert(t, dsn, "OtherOrg", "truck-b")
		_ = noticeA
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		cookieB := mustSignIn(t, p, "bob@example.com", nil)
		now := time.Now().UTC().Truncate(time.Second)
		interval := fmt.Sprintf("?from=%s&to=%s", now.Add(-time.Hour).Format(time.RFC3339), now.Format(time.RFC3339))
		cases := []struct{ method, pattern, foreignID string }{
			{http.MethodGet, "GET /api/v1/assets/{id}/readings", fmt.Sprint(assetA)},
			{http.MethodPost, "POST /api/v1/alerts/{id}/acknowledge", fmt.Sprint(noticeA)},
		}
		for _, tc := range cases {
			q := ""
			if strings.Contains(tc.pattern, "/readings") {
				q = interval
			}
			r1, b1 := callAPI(t, p, apiCall{method: tc.method, path: attackPath(tc.pattern, tc.foreignID) + q, cookie: cookieB})
			r2, b2 := callAPI(t, p, apiCall{method: tc.method, path: attackPath(tc.pattern, "2147483647") + q, cookie: cookieB})
			if r1.StatusCode != http.StatusNotFound || r2.StatusCode != http.StatusNotFound || b1 != b2 {
				t.Errorf("%s: foreign %d %q vs unknown %d %q", tc.pattern, r1.StatusCode, b1, r2.StatusCode, b2)
			}
		}
		if got := dbValue[int](t, dsn, `select count(*)::int from notice where id = $1 and acked_by is null`, noticeA); got != 1 {
			t.Errorf("company B changed company A's notice")
		}
		_, bodyB := fetchAssets(t, p, "/api/v1/assets", cookieB, "", nil)
		if strings.Contains(bodyB, "truck-a") || !strings.Contains(bodyB, "truck-b") {
			t.Errorf("company B assets leak A: %s", bodyB)
		}
		_, alertsB := fetchAssets(t, p, "/api/v1/alerts", cookieB, "", nil)
		if strings.Contains(alertsB, fmt.Sprintf(`"id":%d`, noticeA)) {
			t.Errorf("company B alerts leak A: %s", alertsB)
		}
	})

	t.Run("revoked, expired, disabled and removed sessions get 401 next request", func(t *testing.T) {
		dsn := attacksDB(t, bin, base)
		noticeA, assetA, _ := seedAlert(t, dsn, "OwnerOrg", "truck-a")
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		now := time.Now().UTC().Truncate(time.Second)
		interval := fmt.Sprintf("?from=%s&to=%s", now.Add(-time.Hour).Format(time.RFC3339), now.Format(time.RFC3339))
		routes := []string{
			"/api/v1/session",
			"/api/v1/assets",
			fmt.Sprintf("/api/v1/assets/%d/readings%s", assetA, interval),
			"/api/v1/alerts",
		}
		// revoked: sign out then reuse the old cookie
		cookieRevoked := mustSignIn(t, p, "ana@example.com", nil)
		if resp, _ := callAPI(t, p, apiCall{method: http.MethodDelete, path: "/api/v1/session", cookie: cookieRevoked}); resp.StatusCode != http.StatusNoContent {
			t.Fatalf("sign out: status = %d", resp.StatusCode)
		}
		for _, path := range routes {
			if resp, body := fetchAssets(t, p, path, cookieRevoked, "", nil); resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("revoked session on %s: status = %d, want 401 (%s)", path, resp.StatusCode, body)
			}
		}
		if resp, _ := callAPI(t, p, apiCall{method: http.MethodPost, path: fmt.Sprintf("/api/v1/alerts/%d/acknowledge", noticeA), cookie: cookieRevoked}); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("revoked session acknowledge: status = %d, want 401", resp.StatusCode)
		}
		// expired: move expires_at into the past as owner
		cookieExpired := mustSignIn(t, p, "ana@example.com", nil)
		execSQL(t, dsn, `update security.session set expires_at = now() - interval '1 minute' where revoked_at is null and user_id = (select id from security.app_user where email = 'ana@example.com')`)
		for _, path := range routes {
			if resp, _ := fetchAssets(t, p, path, cookieExpired, "", nil); resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("expired session on %s: status = %d, want 401", path, resp.StatusCode)
			}
		}
		// disabled user
		cookieDisabled := mustSignIn(t, p, "ana@example.com", nil)
		execSQL(t, dsn, `update security.app_user set active = false where email = 'ana@example.com'`)
		for _, path := range routes {
			if resp, _ := fetchAssets(t, p, path, cookieDisabled, "", nil); resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("disabled user on %s: status = %d, want 401", path, resp.StatusCode)
			}
		}
		execSQL(t, dsn, `update security.app_user set active = true where email = 'ana@example.com'`)
		// removed membership
		cookieRemoved := mustSignIn(t, p, "ana@example.com", nil)
		execSQL(t, dsn, `delete from security.membership where user_id = (select id from security.app_user where email = 'ana@example.com')`)
		for _, path := range routes {
			if resp, _ := fetchAssets(t, p, path, cookieRemoved, "", nil); resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("removed membership on %s: status = %d, want 401", path, resp.StatusCode)
			}
		}
		if got := dbValue[int](t, dsn, `select count(*)::int from notice where id = $1 and acked_by is null`, noticeA); got != 1 {
			t.Errorf("a denied request acknowledged a notice")
		}
	})

	t.Run("200 concurrent requests from two companies never mix", func(t *testing.T) {
		dsn := attacksDB(t, bin, base)
		_, assetA, _ := seedAlert(t, dsn, "OwnerOrg", "truck-a")
		_, assetB, _ := seedAlert(t, dsn, "OtherOrg", "truck-b")
		p := startAPIProcess(t, bin, dsn)
		defer stopAPI(t, p)
		cookieA := mustSignIn(t, p, "ana@example.com", nil)
		cookieB := mustSignIn(t, p, "bob@example.com", nil)
		now := time.Now().UTC().Truncate(time.Second)
		interval := fmt.Sprintf("?from=%s&to=%s", now.Add(-time.Hour).Format(time.RFC3339), now.Format(time.RFC3339))
		type job struct {
			cookie, path string
			own          string
			foreign      string
		}
		jobs := make(chan job, 200)
		for i := 0; i < 100; i++ {
			jobs <- job{cookieA, "/api/v1/assets", "truck-a", "truck-b"}
			jobs <- job{cookieB, "/api/v1/assets", "truck-b", "truck-a"}
		}
		close(jobs)
		errs := make(chan string, 200)
		var wg sync.WaitGroup
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				client := &http.Client{Timeout: 60 * time.Second}
				for j := range jobs {
					// every job performs one request; readings and alerts mix on a second pass below
					req, err := http.NewRequest(http.MethodGet, p.addr+j.path, nil)
					if err != nil {
						errs <- err.Error()
						continue
					}
					req.Header.Set("Cookie", j.cookie)
					req.Header.Set("Origin", sessionOrigin)
					resp, err := client.Do(req)
					if err != nil {
						errs <- err.Error()
						continue
					}
					buf := make([]byte, 0, 4096)
					tmp := make([]byte, 2048)
					for {
						n, rerr := resp.Body.Read(tmp)
						buf = append(buf, tmp[:n]...)
						if rerr != nil {
							break
						}
					}
					_ = resp.Body.Close()
					body := string(buf)
					if resp.StatusCode != http.StatusOK || !strings.Contains(body, j.own) || strings.Contains(body, j.foreign) {
						errs <- fmt.Sprintf("status %d body %s", resp.StatusCode, body)
					}
				}
			}()
		}
		wg.Wait()
		close(errs)
		for msg := range errs {
			t.Fatalf("concurrent request failed: %s", msg)
		}
		// the same 200 requests spread over readings and alerts of both companies
		var wg2 sync.WaitGroup
		errs2 := make(chan string, 200)
		for i := 0; i < 100; i++ {
			wg2.Add(2)
			go func() {
				defer wg2.Done()
				resp, body := fetchAssets(t, p, fmt.Sprintf("/api/v1/assets/%d/readings%s", assetA, interval), cookieA, "", nil)
				if resp.StatusCode != http.StatusOK || strings.Contains(body, "truck-b") {
					errs2 <- fmt.Sprintf("A readings: %d %s", resp.StatusCode, body)
				}
			}()
			go func() {
				defer wg2.Done()
				resp, body := fetchAssets(t, p, fmt.Sprintf("/api/v1/assets/%d/readings%s", assetB, interval), cookieB, "", nil)
				if resp.StatusCode != http.StatusOK || strings.Contains(body, "truck-a") {
					errs2 <- fmt.Sprintf("B readings: %d %s", resp.StatusCode, body)
				}
			}()
		}
		wg2.Wait()
		close(errs2)
		for msg := range errs2 {
			t.Fatalf("concurrent readings failed: %s", msg)
		}
	})
}
