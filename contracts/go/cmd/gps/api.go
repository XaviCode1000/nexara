package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	authapi "contracts/api"
)

// api runs the HTTP interface (H1-12). It listens on GPS_HTTP_ADDR and rejects
// unsafe requests whose Origin is not GPS_ORIGIN.
func api(lookup func(string) (string, bool), stdout, stderr io.Writer) error {
	dsn, _ := lookup("GPS_DB_API")
	addr, _ := lookup("GPS_HTTP_ADDR")
	origin, _ := lookup("GPS_ORIGIN")
	pool, err := openPool(dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	password := poolPassword(dsn)
	log := func(kind, detail string) {
		_, _ = fmt.Fprintf(stderr, "event kind=%s detail=%s\n", kind, scrub(detail, dsn, password))
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, errors.New(scrub(err.Error(), dsn, password)))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	apiServer := authapi.New(pool, origin, realClock{}.Now, log, webDistDir())
	apiServer.MapFile = mapDataFile(lookup, log)
	server := &http.Server{
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	_, _ = fmt.Fprintf(stdout, "api listening on %s\n", ln.Addr().String())
	errs := make(chan error, 1)
	go func() { errs <- server.Serve(ln) }()
	select {
	case <-ctx.Done():
	case err := <-errs:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return server.Shutdown(shutdown)
}

// mapDataFile finds the local PMTiles extract of Algeria (H1-19): GPS_MAP_FILE
// when set, otherwise map/algeria.pmtiles from the working directory or the
// executable, walking up a few parents like webDistDir. Without it the API
// starts and the map answers 404, so the asset list keeps working.
func mapDataFile(lookup func(string) (string, bool), log func(kind, detail string)) string {
	if path, ok := lookup("GPS_MAP_FILE"); ok && path != "" {
		reason, err := usableMapFile(path)
		if err != nil {
			log("map_unavailable", reason+" "+path+": "+err.Error())
			return ""
		}
		return path
	}
	if path, err := findMapFile(); err != nil {
		log("map_unavailable", "discover map/algeria.pmtiles: "+err.Error())
		return ""
	} else if path != "" {
		return path
	}
	log("map_unavailable", "map/algeria.pmtiles not found; the map tab shows an error and the asset list keeps working")
	return ""
}

// usableMapFile reports whether path can be served and, when it cannot, the
// short reason (missing, directory, unreadable) for the startup log.
func usableMapFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "missing", err
		}
		return "unreadable", err
	}
	if info.IsDir() {
		return "directory", errors.New("is a directory")
	}
	return "", nil
}

// findMapFile walks up from the working directory and the executable looking
// for map/algeria.pmtiles. An absent file is not an error (empty path); any
// other stat failure is returned so it can be logged.
func findMapFile() (string, error) {
	var roots []string
	if wd, err := os.Getwd(); err == nil {
		roots = append(roots, wd)
	}
	if exe, err := os.Executable(); err == nil {
		roots = append(roots, filepath.Dir(exe))
	}
	for _, root := range roots {
		dir := root
		for i := 0; i < 7; i++ {
			candidate := filepath.Join(dir, "map", "algeria.pmtiles")
			info, err := os.Stat(candidate)
			if err == nil && !info.IsDir() {
				return candidate, nil
			}
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return "", err
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "", nil
}

// webDistDir finds the built web app without a new required environment variable:
// it looks for web/dist or contracts/web/dist from the working directory or the
// executable, walking up a few parents. Without a build it returns "", so the
// API still starts and only the static pages are unavailable.
func webDistDir() string {
	var roots []string
	if wd, err := os.Getwd(); err == nil {
		roots = append(roots, wd)
	}
	if exe, err := os.Executable(); err == nil {
		roots = append(roots, filepath.Dir(exe))
	}
	for _, root := range roots {
		dir := root
		for i := 0; i < 7; i++ {
			for _, rel := range []string{"web/dist", "contracts/web/dist"} {
				candidate := filepath.Join(dir, rel)
				if info, err := os.Stat(filepath.Join(candidate, "index.html")); err == nil && !info.IsDir() {
					return candidate
				}
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return ""
}
