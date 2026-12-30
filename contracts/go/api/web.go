package api

import (
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// ContentSecurityPolicy allows only same-origin code and styles: no inline script or style.
const ContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; connect-src 'self'; worker-src 'self' blob:; base-uri 'none'; frame-ancestors 'none'; object-src 'none'"

const assetCacheControl = "public, max-age=31536000, immutable"

// staticWeb serves the built single-page application and the map data file.
type staticWeb struct {
	dir     string
	mapFile string
	log     func(kind, detail string)
}

func newStaticWeb(dir, mapFile string, log func(kind, detail string)) http.Handler {
	if log == nil {
		log = func(string, string) {}
	}
	return &staticWeb{dir: dir, mapFile: mapFile, log: log}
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
	if strings.HasPrefix(r.URL.Path, "/map/") {
		s.serveMap(w, r)
		return
	}
	s.serveIndex(w, r)
}

func (s *staticWeb) serveIndex(w http.ResponseWriter, r *http.Request) {
	if s.dir == "" {
		http.NotFound(w, r)
		return
	}
	body, err := os.ReadFile(filepath.Join(s.dir, "index.html"))
	if err != nil {
		http.NotFound(w, r)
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

// serveMap serves the local PMTiles file of Algeria with Range support so the
// browser reads only the header and the tiles it needs. Anything else under
// /map/ is a 404 and never the SPA index (H1-19).
func (s *staticWeb) serveMap(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != mapMountPath || s.mapFile == "" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(s.mapFile)
	if err != nil {
		// Only a genuinely absent file is an ordinary 404; a file that exists
		// but cannot be read is an operational fault and must be visible.
		if errors.Is(err, fs.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		s.log("map_unreadable", "open "+s.mapFile+": "+err.Error())
		http.Error(w, "map unavailable", http.StatusInternalServerError)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		s.log("map_unreadable", "stat "+s.mapFile+": "+err.Error())
		http.Error(w, "map unavailable", http.StatusInternalServerError)
		return
	}
	if info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", mapCacheControl)
	http.ServeContent(w, r, "algeria.pmtiles", info.ModTime(), f)
}

const mapMountPath = "/map/algeria.pmtiles"

const mapCacheControl = "public, max-age=86400"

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
