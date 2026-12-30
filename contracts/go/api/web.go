package api

import (
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// ContentSecurityPolicy allows only same-origin code and styles: no inline script or style.
const ContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'"

const assetCacheControl = "public, max-age=31536000, immutable"

// staticWeb serves the built single-page application from a directory at runtime.
type staticWeb struct {
	dir string
}

func newStaticWeb(dir string) http.Handler {
	return &staticWeb{dir: dir}
}

func (s *staticWeb) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Security-Policy", ContentSecurityPolicy)
	if strings.HasPrefix(r.URL.Path, "/assets/") {
		s.serveAsset(w, r)
		return
	}
	s.serveIndex(w)
}

func (s *staticWeb) serveIndex(w http.ResponseWriter) {
	if s.dir == "" {
		http.NotFound(w, &http.Request{})
		return
	}
	body, err := os.ReadFile(filepath.Join(s.dir, "index.html"))
	if err != nil {
		http.NotFound(w, &http.Request{})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(body)
}

func (s *staticWeb) serveAsset(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/assets/")
	if s.dir == "" || rel == "" || !fs.ValidPath(rel) || strings.Contains(rel, `\`) {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(filepath.Join(s.dir, "assets"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = root.Close() }()
	body, err := fs.ReadFile(root.FS(), rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", webContentType(filepath.Ext(rel)))
	w.Header().Set("Cache-Control", assetCacheControl)
	_, _ = w.Write(body)
}

func webContentType(ext string) string {
	switch strings.ToLower(ext) {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".json":
		return "application/json"
	case ".svg":
		return "image/svg+xml"
	case ".woff2":
		return "font/woff2"
	case ".png":
		return "image/png"
	default:
		if ct := mime.TypeByExtension(ext); ct != "" {
			return ct
		}
		return "application/octet-stream"
	}
}
