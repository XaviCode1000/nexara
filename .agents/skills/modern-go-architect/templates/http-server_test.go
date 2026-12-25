// http-server_test.go — tests del starter, con las herramientas de Go 1.27.
//
// Verificado con Go 1.27.5: go test ./... -race pasa.
//
// Tres ideas que este fichero demuestra:
//  1. Table-driven + t.Parallel() + t.Cleanup(): el patrón por defecto.
//  2. httptest.NewTestServer (Go 1.27): servidor con red en memoria, sin abrir
//     puertos TCP. Combinado con testing/synctest, permite probar timeouts y
//     reintentos sin esperar segundos reales.
//  3. El reloj falso del bubble solo avanza cuando todas las goroutines están
//     bloqueadas: los tests de concurrencia se vuelven deterministas.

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

// newTestAPI construye el handler con un logger que descarta la salida: los
// tests no deben ensuciar stdout ni depender del formato de los logs.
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
		{name: "existe", id: "1", wantStatus: http.StatusOK, wantName: "teclado"},
		{name: "no existe", id: "999", wantStatus: http.StatusNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// NewTestServer (Go 1.27) monta la red en memoria: no hay puerto,
			// no hay flakiness por colisiones de bind, y funciona dentro de synctest.
			srv := httptest.NewTestServer(t, newTestAPI())
			t.Cleanup(srv.Close)

			res, err := srv.Client().Get(srv.URL + "/items/" + tc.id)
			if err != nil {
				t.Fatalf("GET /items/%s: %v", tc.id, err)
			}
			t.Cleanup(func() { _ = res.Body.Close() })

			if res.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, quiero %d", res.StatusCode, tc.wantStatus)
			}
			if tc.wantName == "" {
				return
			}
			var got Item
			if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got.Name != tc.wantName {
				t.Errorf("name = %q, quiero %q", got.Name, tc.wantName)
			}
		})
	}
}

func TestCreateItemRejectsHugeBody(t *testing.T) {
	t.Parallel()

	h := (&api{
		log:     slog.New(slog.DiscardHandler),
		store:   newMemoryStore(),
		maxBody: 16, // 16 bytes: cualquier JSON real lo supera
	}).routes()

	// Cuerpo JSON válido pero grande: así el decodificador llega al límite y
	// devuelve *http.MaxBytesError (un cuerpo inválido fallaría antes, con 400).
	body := `{"id":"1","name":"` + strings.Repeat("x", 1000) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, quiero %d", rec.Code, http.StatusRequestEntityTooLarge)
	}
}

// TestRequestTimeout verifica el timeout del cliente con reloj falso:
// el test "espera" 5 segundos pero corre en microsegundos.
//
// Requiere Go 1.27+ (httptest.NewTestServer sobre red en memoria).
func TestRequestTimeout(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(5 * time.Second): // tiempo falso dentro del bubble
				w.WriteHeader(http.StatusOK)
			case <-r.Context().Done():
				return
			}
		})

		srv := httptest.NewTestServer(t, slow)

		client := srv.Client()
		client.Timeout = time.Second // deadline < 5s del handler

		_, err := client.Get(srv.URL + "/lento")
		if err == nil {
			t.Fatal("esperaba un error de timeout")
		}
		var nerr interface{ Timeout() bool }
		if !asTimeout(err, &nerr) || !nerr.Timeout() {
			t.Fatalf("error = %v, quiero un timeout de cliente", err)
		}
	})
}

// asTimeout evita importar "errors" solo para esto en el ejemplo.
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

// TestStoreCancellation comprueba que el store respeta la cancelación del
// context: un store que ignora ctx mantiene viva la petición tras el timeout.
func TestStoreCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := newMemoryStore().Get(ctx, "1"); err == nil {
		t.Fatal("esperaba context.Canceled")
	}
}
