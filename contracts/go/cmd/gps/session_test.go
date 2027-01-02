package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	sessionOrigin   = "http://app.example"
	sessionPassword = "correct horse battery staple"
)

func apiDSN(dsn string) string {
	return strings.Replace(dsn, "user=postgres", "user=app_api", 1)
}

// newSessionDB creates a migrated scratch database with one customer organization.
func newSessionDB(t *testing.T, bin, base string) string {
	t.Helper()
	dsn := scratchDatabase(t, base)
	if code, out := runMigrate(t, bin, contractsRoot(t), dsn); code != 0 {
		t.Fatalf("migrate: exit = %d, output: %s", code, out)
	}
	execSQL(t, dsn, `insert into security.org(kind, name) values ('platform', 'PlatformSession');
		insert into security.org(kind, name, parent_id) select 'customer', 'Clinica', id from security.org where name = 'PlatformSession'`)
	return dsn
}

// createSessionUser runs `gps user create` with the password on stdin.
func createSessionUser(t *testing.T, bin, dsn, email, org, role, password string) string {
	t.Helper()
	cmd := exec.Command(bin, "user", "create", "--email", email, "--org", org, "--role", role)
	cmd.Env = []string{"GPS_DB_MIGRATE=" + dsn}
	cmd.Stdin = strings.NewReader(password + "\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gps user create: %v: %s", err, out)
	}
	if !strings.Contains(string(out), "user id=") || strings.Contains(string(out), password) {
		t.Fatalf("user create output = %q", out)
	}
	return string(out)
}

type apiProc struct {
	cmd  *exec.Cmd
	addr string
	out  string
	err  string
}

func startAPIProcess(t *testing.T, bin, dsn string, extraEnv ...string) *apiProc {
	t.Helper()
	dir := t.TempDir()
	p := &apiProc{out: filepath.Join(dir, "out"), err: filepath.Join(dir, "err")}
	outF, err := os.Create(p.out)
	if err != nil {
		t.Fatal(err)
	}
	errF, err := os.Create(p.err)
	if err != nil {
		t.Fatal(err)
	}
	p.cmd = exec.Command(bin, "api")
	p.cmd.Env = append([]string{"GPS_DB_API=" + apiDSN(dsn), "GPS_HTTP_ADDR=127.0.0.1:0", "GPS_ORIGIN=" + sessionOrigin}, extraEnv...)
	p.cmd.Stdout, p.cmd.Stderr = outF, errF
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if p.cmd.ProcessState == nil {
			_ = p.cmd.Process.Kill()
		}
		_ = outF.Close()
		_ = errF.Close()
	})
	text := waitFor(t, p.out, 15*time.Second, "api listening line", func(s string) bool {
		return strings.Contains(s, "api listening on ")
	})
	for _, line := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "api listening on "); ok {
			p.addr = "http://" + rest
		}
	}
	if p.addr == "" {
		t.Fatalf("no address in %q", text)
	}
	return p
}

func stopAPI(t *testing.T, p *apiProc) {
	t.Helper()
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal api: %v", err)
	}
	wait := make(chan error, 1)
	go func() { wait <- p.cmd.Wait() }()
	select {
	case err := <-wait:
		if err != nil {
			eb, _ := os.ReadFile(p.err)
			t.Fatalf("api exit after SIGTERM: %v; %s", err, eb)
		}
	case <-time.After(commandTimeout):
		_ = p.cmd.Process.Kill()
		t.Fatal("api did not stop after SIGTERM")
	}
}

type apiCall struct {
	method, path, body, origin, contentType, cookie, xff string
}

func callAPI(t *testing.T, p *apiProc, c apiCall) (*http.Response, string) {
	t.Helper()
	method := c.method
	if method == "" {
		method = http.MethodPost
	}
	contentType := c.contentType
	if contentType == "" && method == http.MethodPost {
		contentType = "application/json"
	}
	origin := c.origin
	if origin == "" && c.origin != "none" {
		origin = sessionOrigin
	}
	var body io.Reader
	if c.body != "" {
		body = bytes.NewBufferString(c.body)
	}
	req, err := http.NewRequest(method, p.addr+c.path, body)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if origin != "none" {
		req.Header.Set("Origin", origin)
	}
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	if c.xff != "" {
		req.Header.Set("X-Forwarded-For", c.xff)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, c.path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp, string(raw)
}

func signInBody(email, password string) string {
	b, _ := json.Marshal(map[string]string{"email": email, "password": password})
	return string(b)
}

func sessionCount(t *testing.T, dsn string, q string) int {
	t.Helper()
	return dbValue[int](t, dsn, q)
}

// TestSession covers H1-12 against the real gps binary and scratch databases.
func TestSession(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)

	t.Run("sign in sets the cookie and sign out revokes it at once", func(t *testing.T) {
		dsn := newSessionDB(t, bin, base)
		createSessionUser(t, bin, dsn, "ana@example.com", "Clinica", "operator", sessionPassword)
		p := startAPIProcess(t, bin, dsn)
		resp, body := callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody("ana@example.com", sessionPassword)})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("sign in: status = %d, body = %s", resp.StatusCode, body)
		}
		cookies := resp.Cookies()
		if len(cookies) != 1 || cookies[0].Name != "__Host-session" || cookies[0].Value == "" {
			t.Fatalf("cookies = %+v", cookies)
		}
		raw := resp.Header.Get("Set-Cookie")
		for _, want := range []string{"Path=/", "HttpOnly", "Secure", "SameSite=Lax"} {
			if !strings.Contains(raw, want) {
				t.Errorf("Set-Cookie %q lacks %s", raw, want)
			}
		}
		if cookies[0].Domain != "" || cookies[0].SameSite != http.SameSiteLaxMode || !cookies[0].Secure || !cookies[0].HttpOnly {
			t.Errorf("cookie attributes = %+v", cookies[0])
		}
		var out struct {
			User struct{ Email, Name string }  `json:"user"`
			Orgs []struct{ Name, Role string } `json:"orgs"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatalf("response body %q: %v", body, err)
		}
		if out.User.Email != "ana@example.com" || len(out.Orgs) != 1 || out.Orgs[0].Name != "Clinica" || out.Orgs[0].Role != "operator" {
			t.Errorf("sign in response = %s", body)
		}
		if strings.Contains(body, sessionPassword) || strings.Contains(body, "argon2id") {
			t.Errorf("response leaks the password or its hash: %s", body)
		}
		sum := sha256.Sum256([]byte(cookies[0].Value))
		if n := dbValue[int](t, dsn, `select count(*)::int from security.session where token_hash = $1 and revoked_at is null`, sum[:]); n != 1 {
			t.Fatalf("sessions stored = %d, want 1", n)
		}
		cookie := cookies[0].Name + "=" + cookies[0].Value
		resp, _ = callAPI(t, p, apiCall{method: http.MethodDelete, path: "/api/v1/session", cookie: cookie})
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("sign out: status = %d", resp.StatusCode)
		}
		if n := dbValue[int](t, dsn, `select count(*)::int from security.session where token_hash = $1 and revoked_at is not null`, sum[:]); n != 1 {
			t.Fatalf("session was not revoked in the database")
		}
		resp, _ = callAPI(t, p, apiCall{method: http.MethodDelete, path: "/api/v1/session", cookie: cookie})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("second sign out with a revoked session: status = %d, want 401", resp.StatusCode)
		}
		resp, _ = callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody("ana@example.com", sessionPassword)})
		if resp.StatusCode != http.StatusOK || len(resp.Cookies()) != 1 || resp.Cookies()[0].Value == cookies[0].Value {
			t.Fatalf("signing in again failed or reused the token: %d", resp.StatusCode)
		}
		stopAPI(t, p)
	})

	t.Run("the session probe keeps a live cookie and refuses every dead one", func(t *testing.T) {
		dsn := newSessionDB(t, bin, base)
		createSessionUser(t, bin, dsn, "ana@example.com", "Clinica", "operator", sessionPassword)
		p := startAPIProcess(t, bin, dsn)

		probe := func(cookie string) (*http.Response, string) {
			return callAPI(t, p, apiCall{method: http.MethodGet, path: "/api/v1/session", cookie: cookie})
		}
		for _, cookie := range []string{"", "__Host-session=not-base64!", "__Host-session="} {
			if resp, body := probe(cookie); resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("probe with cookie %q: status = %d, want 401 (%s)", cookie, resp.StatusCode, body)
			}
		}

		cookie := mustSignIn(t, p, "ana@example.com", nil)
		resp, body := probe(cookie)
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("probe with a live session: status = %d, want 204 (%s)", resp.StatusCode, body)
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
			t.Errorf("probe Cache-Control = %q, want no-store", cc)
		}
		if body != "" {
			t.Errorf("probe body = %q, want empty", body)
		}

		execSQL(t, dsn, `update security.session set expires_at = now() - interval '1 minute' where revoked_at is null and user_id = (select id from security.app_user where email = 'ana@example.com')`)
		if resp, _ := probe(cookie); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("probe with an expired session: status = %d, want 401", resp.StatusCode)
		}

		cookie = mustSignIn(t, p, "ana@example.com", nil)
		execSQL(t, dsn, `update security.app_user set active = false where email = 'ana@example.com'`)
		if resp, _ := probe(cookie); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("probe with a disabled account: status = %d, want 401", resp.StatusCode)
		}
		execSQL(t, dsn, `update security.app_user set active = true where email = 'ana@example.com'`)

		cookie = mustSignIn(t, p, "ana@example.com", nil)
		if resp, _ := callAPI(t, p, apiCall{method: http.MethodDelete, path: "/api/v1/session", cookie: cookie}); resp.StatusCode != http.StatusNoContent {
			t.Fatalf("sign out: status = %d", resp.StatusCode)
		}
		if resp, _ := probe(cookie); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("probe with a revoked session: status = %d, want 401", resp.StatusCode)
		}

		cookie = mustSignIn(t, p, "ana@example.com", nil)
		execSQL(t, dsn, `delete from security.membership where user_id = (select id from security.app_user where email = 'ana@example.com')`)
		if resp, _ := probe(cookie); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("probe with a removed membership: status = %d, want 401", resp.StatusCode)
		}
		stopAPI(t, p)
	})

	t.Run("unknown email and wrong password look the same", func(t *testing.T) {
		dsn := newSessionDB(t, bin, base)
		createSessionUser(t, bin, dsn, "ana@example.com", "Clinica", "operator", sessionPassword)
		p := startAPIProcess(t, bin, dsn)
		wrongStart := time.Now()
		respWrong, bodyWrong := callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody("ana@example.com", "not the right password")})
		wrongTook := time.Since(wrongStart)
		unknownStart := time.Now()
		respUnknown, bodyUnknown := callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody("nobody@example.com", "not the right password")})
		unknownTook := time.Since(unknownStart)
		stopAPI(t, p)
		if respWrong.StatusCode != http.StatusUnauthorized || respUnknown.StatusCode != http.StatusUnauthorized {
			t.Fatalf("statuses = %d and %d, want 401", respWrong.StatusCode, respUnknown.StatusCode)
		}
		if bodyWrong != bodyUnknown {
			t.Errorf("bodies differ: %q vs %q", bodyWrong, bodyUnknown)
		}
		if wrongTook < 5*time.Millisecond || unknownTook < 5*time.Millisecond {
			t.Errorf("sign-in failures returned too fast to hash: %v and %v", wrongTook, unknownTook)
		}
		slow, fast := wrongTook, unknownTook
		if fast > slow {
			slow, fast = fast, slow
		}
		if slow > 4*fast {
			t.Errorf("unknown email and wrong password differ in time: %v vs %v", unknownTook, wrongTook)
		}
	})

	t.Run("five failures slow the account and the IP down", func(t *testing.T) {
		dsn := newSessionDB(t, bin, base)
		createSessionUser(t, bin, dsn, "ana@example.com", "Clinica", "operator", sessionPassword)
		createSessionUser(t, bin, dsn, "bob@example.com", "Clinica", "reader", sessionPassword)
		p := startAPIProcess(t, bin, dsn)
		for i := 0; i < 5; i++ {
			resp, _ := callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody("ana@example.com", "wrong password!!")})
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("failure %d: status = %d, want 401", i+1, resp.StatusCode)
			}
		}
		resp, _ := callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody("ana@example.com", sessionPassword)})
		if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
			t.Fatalf("sixth attempt: status = %d, Retry-After = %q, want 429 with Retry-After", resp.StatusCode, resp.Header.Get("Retry-After"))
		}
		resp, _ = callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody("bob@example.com", sessionPassword)})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("another account was slowed too: status = %d", resp.StatusCode)
		}
		for _, email := range []string{"one@example.com", "two@example.com", "three@example.com"} {
			for i := 0; i < 5; i++ {
				resp, _ := callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody(email, "wrong password!!")})
				if resp.StatusCode != http.StatusUnauthorized {
					t.Fatalf("per-IP setup %s failure %d: status = %d, want 401", email, i+1, resp.StatusCode)
				}
			}
		}
		resp, _ = callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody("four@example.com", "wrong password!!")})
		if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
			t.Fatalf("per-IP limit: status = %d, Retry-After = %q, want 429", resp.StatusCode, resp.Header.Get("Retry-After"))
		}
		stopAPI(t, p)
	})

	t.Run("a local proxy's forwarded client address gets its own IP limit", func(t *testing.T) {
		dsn := newSessionDB(t, bin, base)
		p := startAPIProcess(t, bin, dsn)
		for i := 0; i < 20; i++ {
			resp, _ := callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody(fmt.Sprintf("user%d@example.com", i%4), "wrong password!!"), xff: "203.0.113.7"})
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("attempt %d from the proxy client: status = %d, want 401", i+1, resp.StatusCode)
			}
		}
		resp, _ := callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody("other@example.com", "wrong password!!"), xff: "203.0.113.7"})
		if resp.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("the proxy client was not limited: status = %d, want 429", resp.StatusCode)
		}
		resp, _ = callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody("other@example.com", "wrong password!!"), xff: "203.0.113.99"})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("another client behind the same proxy was blocked: status = %d, want 401", resp.StatusCode)
		}
		stopAPI(t, p)
	})

	t.Run("another origin is rejected and JSON is required", func(t *testing.T) {
		dsn := newSessionDB(t, bin, base)
		createSessionUser(t, bin, dsn, "ana@example.com", "Clinica", "operator", sessionPassword)
		p := startAPIProcess(t, bin, dsn)
		for _, orig := range []string{"http://evil.example", "none"} {
			resp, _ := callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody("ana@example.com", sessionPassword), origin: orig})
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("POST with Origin %q: status = %d, want 403", orig, resp.StatusCode)
			}
		}
		resp, _ := callAPI(t, p, apiCall{method: http.MethodDelete, path: "/api/v1/session", origin: "http://evil.example", cookie: "__Host-session=x"})
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("DELETE with another Origin: status = %d, want 403", resp.StatusCode)
		}
		resp, _ = callAPI(t, p, apiCall{path: "/api/v1/session", body: signInBody("ana@example.com", sessionPassword), contentType: "text/plain"})
		if resp.StatusCode != http.StatusUnsupportedMediaType {
			t.Errorf("POST without JSON: status = %d, want 415", resp.StatusCode)
		}
		stopAPI(t, p)
		if n := sessionCount(t, dsn, `select count(*)::int from security.session`); n != 0 {
			t.Fatalf("rejected requests created %d sessions", n)
		}
	})

	t.Run("concurrent attempts cannot exceed the account limit", func(t *testing.T) {
		dsn := newSessionDB(t, bin, base)
		createSessionUser(t, bin, dsn, "ana@example.com", "Clinica", "operator", sessionPassword)
		p := startAPIProcess(t, bin, dsn)
		codes := make(chan int, 12)
		for i := 0; i < 12; i++ {
			go func() {
				req, _ := http.NewRequest(http.MethodPost, p.addr+"/api/v1/session", strings.NewReader(signInBody("ana@example.com", "wrong password!!")))
				req.Header.Set("Origin", sessionOrigin)
				req.Header.Set("Content-Type", "application/json")
				if resp, err := http.DefaultClient.Do(req); err == nil {
					_ = resp.Body.Close()
					codes <- resp.StatusCode
				} else {
					codes <- 0
				}
			}()
		}
		unauthorized := 0
		for i := 0; i < 12; i++ {
			switch code := <-codes; code {
			case http.StatusUnauthorized:
				unauthorized++
			case http.StatusTooManyRequests:
			default:
				t.Fatalf("unexpected status %d", code)
			}
		}
		stopAPI(t, p)
		if unauthorized > 5 {
			t.Fatalf("12 concurrent attempts checked %d passwords, want at most 5", unauthorized)
		}
	})

	t.Run("the user command refuses weak passwords", func(t *testing.T) {
		dsn := newSessionDB(t, bin, base)
		cmd := exec.Command(bin, "user", "create", "--email", "x@example.com", "--org", "Clinica", "--role", "reader")
		cmd.Env = []string{"GPS_DB_MIGRATE=" + dsn}
		cmd.Stdin = strings.NewReader("short\n")
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "at least 12 characters") {
			t.Fatalf("weak password: err = %v, out = %s", err, out)
		}
		if n := dbValue[int](t, dsn, `select count(*)::int from security.app_user`); n != 0 {
			t.Fatalf("a refused user left %d rows", n)
		}
	})
}
