package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestWeb covers H1-17 against the real gps binary: static app, CSP and immutable assets.
func TestWeb(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	dist := filepath.Join(contractsRoot(t), "web", "dist")
	indexHTML, err := os.ReadFile(filepath.Join(dist, "index.html"))
	if err != nil {
		t.Skip("contracts/web/dist is not built; run pnpm run build in contracts/web")
	}
	bin := buildGPS(t)
	dsn := newSessionDB(t, bin, base)
	p := startAPIProcess(t, bin, dsn)
	defer stopAPI(t, p)

	t.Run("root and SPA fallback serve index.html with CSP and no unsafe-inline", func(t *testing.T) {
		for _, path := range []string{"/", "/fleet/42"} {
			resp, body := fetchAssets(t, p, path, "", "", nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET %s: status = %d, want 200", path, resp.StatusCode)
			}
			if ct := resp.Header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
				t.Errorf("GET %s: Content-Type = %q", path, ct)
			}
			csp := resp.Header.Get("Content-Security-Policy")
			for _, want := range []string{
				"default-src 'self'", "script-src 'self'", "style-src 'self'",
				"img-src 'self' data: blob:", "connect-src 'self'", "worker-src 'self' blob:",
				"base-uri 'none'", "frame-ancestors 'none'", "object-src 'none'",
			} {
				if !strings.Contains(csp, want) {
					t.Errorf("GET %s: CSP %q lacks %q", path, csp, want)
				}
			}
			if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
				t.Errorf("GET %s: CSP %q allows unsafe code", path, csp)
			}
			if body != string(indexHTML) {
				t.Errorf("GET %s: body does not match built index.html", path)
			}
		}
	})

	t.Run("hashed assets are served with content type and immutable cache", func(t *testing.T) {
		assetRefs := regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`).FindAllStringSubmatch(string(indexHTML), -1)
		var jsPath, cssPath string
		for _, m := range assetRefs {
			if strings.HasSuffix(m[1], ".js") {
				jsPath = m[1]
			}
			if strings.HasSuffix(m[1], ".css") {
				cssPath = m[1]
			}
		}
		if jsPath == "" || cssPath == "" {
			t.Fatalf("built index.html does not reference hashed JS and CSS: %v", assetRefs)
		}
		for _, tc := range []struct{ path, contentType string }{
			{jsPath, "text/javascript; charset=utf-8"},
			{cssPath, "text/css; charset=utf-8"},
		} {
			resp, body := fetchAssets(t, p, tc.path, "", "", nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET %s: status = %d, want 200", tc.path, resp.StatusCode)
			}
			if ct := resp.Header.Get("Content-Type"); ct != tc.contentType {
				t.Errorf("GET %s: Content-Type = %q, want %q", tc.path, ct, tc.contentType)
			}
			if cc := resp.Header.Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
				t.Errorf("GET %s: Cache-Control = %q", tc.path, cc)
			}
			want, err := os.ReadFile(filepath.Join(dist, strings.TrimPrefix(tc.path, "/")))
			if err != nil {
				t.Fatal(err)
			}
			if body != string(want) {
				t.Errorf("GET %s: body does not match built file", tc.path)
			}
		}
	})

	t.Run("a missing asset returns 404 instead of the SPA", func(t *testing.T) {
		resp, body := fetchAssets(t, p, "/assets/does-not-exist-123456.js", "", "", nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("missing asset: status = %d, want 404", resp.StatusCode)
		}
		if body == string(indexHTML) || strings.Contains(body, `id="root"`) {
			t.Errorf("missing asset fell back to index.html")
		}
	})

	t.Run("denied backslash asset path returns 404", func(t *testing.T) {
		resp, body := fetchAssets(t, p, "/assets/..%5C..%5Cindex.html", "", "", nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("backslash asset path: status = %d, want 404", resp.StatusCode)
		}
		if body == string(indexHTML) || strings.Contains(body, `id="root"`) {
			t.Errorf("backslash asset path escaped the assets directory")
		}
	})

	t.Run("map file is served with Range support and other map paths are 404", func(t *testing.T) {
		dir := t.TempDir()
		mapPath := filepath.Join(dir, "algeria.pmtiles")
		payload := make([]byte, 4096)
		for i := range payload {
			payload[i] = byte(i)
		}
		if err := os.WriteFile(mapPath, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		pm := startAPIProcess(t, bin, dsn, "GPS_MAP_FILE="+mapPath)
		defer stopAPI(t, pm)
		full := mapGet(t, pm, "/map/algeria.pmtiles", "")
		if full.StatusCode != http.StatusOK || len(full.Body) != len(payload) {
			t.Fatalf("GET map: status = %d, bytes = %d, want 200 and %d", full.StatusCode, len(full.Body), len(payload))
		}
		if string(full.Body) != string(payload) {
			t.Fatalf("GET map: body does not match the fixture file")
		}
		if ct := full.Header.Get("Content-Type"); ct != "application/octet-stream" {
			t.Errorf("GET map: Content-Type = %q", ct)
		}
		if ar := full.Header.Get("Accept-Ranges"); ar != "bytes" {
			t.Errorf("GET map: Accept-Ranges = %q, want bytes", ar)
		}
		part := mapGet(t, pm, "/map/algeria.pmtiles", "bytes=10-19")
		if part.StatusCode != http.StatusPartialContent {
			t.Fatalf("Range map: status = %d, want 206", part.StatusCode)
		}
		if cr := part.Header.Get("Content-Range"); cr != "bytes 10-19/4096" {
			t.Errorf("Range map: Content-Range = %q", cr)
		}
		if string(part.Body) != string(payload[10:20]) {
			t.Errorf("Range map: body = %v, want %v", part.Body, payload[10:20])
		}
		for _, path := range []string{"/map/other.pmtiles", "/map/"} {
			resp := mapGet(t, pm, path, "")
			if resp.StatusCode != http.StatusNotFound {
				t.Errorf("GET %s: status = %d, want 404", path, resp.StatusCode)
			}
			if strings.Contains(string(resp.Body), `id="root"`) {
				t.Errorf("GET %s fell back to index.html", path)
			}
		}
		missing := startAPIProcess(t, bin, dsn, "GPS_MAP_FILE="+filepath.Join(dir, "absent.pmtiles"))
		defer stopAPI(t, missing)
		resp := mapGet(t, missing, "/map/algeria.pmtiles", "")
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("GET map without file: status = %d, want 404", resp.StatusCode)
		}
		if strings.Contains(string(resp.Body), `id="root"`) {
			t.Errorf("map without file fell back to index.html")
		}
		// A file that exists but cannot be read is an operational fault, not a
		// silent 404: the answer is a 500 and the API log names the reason.
		if os.Geteuid() != 0 {
			unreadable := filepath.Join(dir, "unreadable.pmtiles")
			if err := os.WriteFile(unreadable, []byte("x"), 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(unreadable, 0o600) })
			blocked := startAPIProcess(t, bin, dsn, "GPS_MAP_FILE="+unreadable)
			defer stopAPI(t, blocked)
			resp = mapGet(t, blocked, "/map/algeria.pmtiles", "")
			if resp.StatusCode != http.StatusInternalServerError {
				t.Errorf("GET unreadable map: status = %d, want 500", resp.StatusCode)
			}
			logBytes, err := os.ReadFile(blocked.err)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(logBytes), "map_unreadable") {
				t.Errorf("unreadable map file was not logged: %q", string(logBytes))
			}
		}
		// A directory named as the map file is not a map: startup says so.
		dirPath := filepath.Join(dir, "dir.pmtiles")
		if err := os.Mkdir(dirPath, 0o700); err != nil {
			t.Fatal(err)
		}
		blocked := startAPIProcess(t, bin, dsn, "GPS_MAP_FILE="+dirPath)
		defer stopAPI(t, blocked)
		resp = mapGet(t, blocked, "/map/algeria.pmtiles", "")
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET map directory: status = %d, want 404", resp.StatusCode)
		}
		logBytes, err := os.ReadFile(blocked.err)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(logBytes), "map_unavailable") {
			t.Errorf("unusable GPS_MAP_FILE was not logged: %q", string(logBytes))
		}
	})

	t.Run("api routes are untouched", func(t *testing.T) {
		resp, body := fetchAssets(t, p, "/api/v1/assets", "", "", nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("GET /api/v1/assets without session: status = %d, want 401", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("GET /api/v1/assets: Content-Type = %q, want application/json", ct)
		}
		if !strings.Contains(body, `"error":"no session"`) {
			t.Errorf("GET /api/v1/assets body = %q", body)
		}
		resp, body = fetchAssets(t, p, "/api/v1/not-a-route", "", "", nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("GET /api/v1/not-a-route: status = %d, want 404", resp.StatusCode)
		}
		if body == string(indexHTML) || strings.Contains(body, `id="root"`) {
			t.Errorf("/api/v1/not-a-route fell back to index.html")
		}
	})
}

type mapResponse struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

func mapGet(t *testing.T, p *apiProc, path, rangeHeader string) mapResponse {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, p.addr+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return mapResponse{StatusCode: resp.StatusCode, Header: resp.Header, Body: body}
}
