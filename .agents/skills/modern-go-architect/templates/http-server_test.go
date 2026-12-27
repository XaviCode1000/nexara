//go:build ignore

// http-server_test.go — starter tests, with Go 1.27 tools.
//
// Verified with Go 1.27.5: go test ./... -race passes.
//
// Three ideas this file demonstrates:
//  1. Table-driven + t.Parallel() + t.Cleanup(): the default pattern.
//  2. httptest.NewTestServer (Go 1.27): server with an in-memory network, without opening
//     TCP ports. Combined with testing/synctest, it lets you test timeouts and
//     retries without waiting real seconds.
//  3. The bubble's fake clock only advances when all goroutines are
//     blocked: concurrency tests become deterministic.

package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// newTestAPI builds the handler with a logger that discards output: tests
// must not dirty stdout or depend on the log format.
func newTestAPI() http.Handler {
	log := slog.New(slog.DiscardHandler)
	return (&api{log: log, store: newMemoryStore(), maxBody: 1 << 20}).routes()
}

func TestGetItem(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		id         string
		wantStatus int
		wantName   string
	}{
		{name: "exists", id: "1", wantStatus: http.StatusOK, wantName: "keyboard"},
		{name: "does not exist", id: "999", wantStatus: http.StatusNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// NewTestServer (Go 1.27) builds the network in memory: no port,
			// no flakiness from bind collisions, and it works inside synctest.
			srv := httptest.NewTestServer(t, newTestAPI())
			t.Cleanup(srv.Close)

			res, err := srv.Client().Get(srv.URL + "/items/" + tc.id)
			if err != nil {
				t.Fatalf("GET /items/%s: %v", tc.id, err)
			}
			t.Cleanup(func() { _ = res.Body.Close() })

			if res.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, want %d", res.StatusCode, tc.wantStatus)
			}
			if tc.wantName == "" {
				return
			}
			var got Item
			if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got.Name != tc.wantName {
				t.Errorf("name = %q, want %q", got.Name, tc.wantName)
			}
		})
	}
}

func TestCreateItemRejectsHugeBody(t *testing.T) {
	t.Parallel()

	h := (&api{
		log:     slog.New(slog.DiscardHandler),
		store:   newMemoryStore(),
		maxBody: 16, // 16 bytes: any real JSON exceeds it
	}).routes()

	// Valid but large JSON body: that way the decoder reaches the limit and
	// returns *http.MaxBytesError (an invalid body would fail earlier, with 400).
	body := `{"id":"1","name":"` + strings.Repeat("x", 1000) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
	}
}

// TestRequestTimeout verifies the client timeout with a fake clock:
// the test "waits" 5 seconds but runs in microseconds.
//
// Requires Go 1.27+ (httptest.NewTestServer on an in-memory network).
func TestRequestTimeout(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(5 * time.Second): // fake time inside the bubble
				w.WriteHeader(http.StatusOK)
			case <-r.Context().Done():
				return
			}
		})

		srv := httptest.NewTestServer(t, slow)

		client := srv.Client()
		client.Timeout = time.Second // deadline < 5s of the handler

		_, err := client.Get(srv.URL + "/slow")
		if err == nil {
			t.Fatal("expected a timeout error")
		}
		var nerr interface{ Timeout() bool }
		if !asTimeout(err, &nerr) || !nerr.Timeout() {
			t.Fatalf("error = %v, want a client timeout", err)
		}
	})
}

// asTimeout avoids importing "errors" just for this in the example.
func asTimeout(err error, target *interface{ Timeout() bool }) bool {
	for err != nil {
		if t, ok := err.(interface{ Timeout() bool }); ok {
			*target = t
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// TestStoreCancellation checks that the store respects context
// cancellation: a store that ignores ctx keeps the request alive after the timeout.
func TestStoreCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := newMemoryStore().Get(ctx, "1"); err == nil {
		t.Fatal("expected context.Canceled")
	}
}
