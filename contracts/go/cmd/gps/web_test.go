package main

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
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
				"img-src 'self' data:", "connect-src 'self'", "base-uri 'none'",
				"frame-ancestors 'none'", "object-src 'none'",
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
