package main

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// commandTimeout bounds every `gps` invocation a test starts: a subcommand
// that never exits (an unimplemented expectation, a blocked save) must fail
// its own test, not burn the whole package's ten-minute budget.
const commandTimeout = 30 * time.Second

func buildGPS(t *testing.T, ldflags ...string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "gps")
	args := []string{"build", "-o", bin}
	if len(ldflags) > 0 {
		args = append(args, "-ldflags", strings.Join(ldflags, " "))
	}
	args = append(args, ".")
	cmd := exec.Command("go", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

func runGPS(t *testing.T, bin string, env []string, args ...string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("gps %v did not exit within %v: %s", args, commandTimeout, out)
	}
	if err == nil {
		return 0, string(out)
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), string(out)
	}
	t.Fatalf("running gps: %v\n%s", err, out)
	return -1, ""
}

// startIngest runs `gps ingest` and waits until it reports it is listening.
// The returned stop sends SIGTERM and waits for a clean exit, so a server
// that never comes back fails the test instead of hanging the package.
func startIngest(t *testing.T, bin string, env []string) (stop func()) {
	t.Helper()
	_, stop = startIngestAddr(t, bin, env)
	return stop
}

// startIngestAddr is startIngest plus the address the server is listening on.
func startIngestAddr(t *testing.T, bin string, env []string) (string, func()) {
	t.Helper()
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "ingest")
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = pw.Close()

	lines := make(chan string, 1024)
	go func() {
		defer close(lines)
		defer func() { _ = pr.Close() }()
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()

	var seen []string
	deadline := time.After(commandTimeout)
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("ingest exited before listening: %s", strings.Join(seen, "\n"))
			}
			seen = append(seen, line)
			if strings.Contains(line, "ingest listening on") {
				addr := strings.TrimSpace(strings.SplitN(line, "ingest listening on ", 2)[1])
				stop := func() {
					if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
						t.Fatalf("signal ingest: %v", err)
					}
					wait := make(chan error, 1)
					go func() { wait <- cmd.Wait() }()
					select {
					case err := <-wait:
						if err != nil {
							t.Errorf("ingest exit after SIGTERM: %v", err)
						}
					case <-time.After(commandTimeout):
						_ = cmd.Process.Kill()
						t.Error("ingest did not stop within the timeout after SIGTERM")
					}
				}
				return addr, stop
			}
		case <-deadline:
			_ = cmd.Process.Kill()
			t.Fatalf("ingest did not listen within %v: %s", commandTimeout, strings.Join(seen, "\n"))
		}
	}
}

func TestMissingRequiredVariable(t *testing.T) {
	bin := buildGPS(t)
	cases := []struct {
		command string
		missing string
	}{
		{"ingest", "GPS_DB_INGEST"},
		{"decode", "GPS_DB_INGEST"},
		{"rules", "GPS_DB_INGEST"},
		{"migrate", "GPS_DB_MIGRATE"},
		{"tasks", "GPS_DB_TASKS"},
		{"api", "GPS_DB_API"},
	}
	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			code, out := runGPS(t, bin, []string{}, tc.command)
			if code != 2 {
				t.Fatalf("exit = %d, want 2; output: %s", code, out)
			}
			if !strings.Contains(out, tc.missing) {
				t.Fatalf("output does not name %s: %s", tc.missing, out)
			}
		})
	}

	// Partial configuration still names the next missing variable.
	code, out := runGPS(t, bin, []string{"GPS_DB_INGEST=postgres://app:FAKE_MARKER@127.0.0.1:5440/nexara"}, "ingest")
	if code != 2 || !strings.Contains(out, "GPS_TCP_ADDR") {
		t.Fatalf("partial config: exit = %d, output: %s", code, out)
	}
	if strings.Contains(out, "FAKE_MARKER") {
		t.Fatalf("DSN leaked in output: %s", out)
	}
}

func TestNoSecretLeak(t *testing.T) {
	bin := buildGPS(t)
	// Synthetic DSN only: no real credentials.
	const fakeDSN = "postgres://app:FAKE_MARKER@127.0.0.1:5440/nexara"
	env := []string{
		"GPS_DB_INGEST=" + fakeDSN,
		"GPS_TCP_ADDR=127.0.0.1:5441",
	}
	_, out := runGPS(t, bin, env, "ingest")
	if strings.Contains(out, "FAKE_MARKER") || strings.Contains(out, fakeDSN) {
		t.Fatalf("log or error contains a secret or DSN: %s", out)
	}
}

func TestVersionReportsBuildIdentity(t *testing.T) {
	bin := buildGPS(t,
		"-X main.version=v0.1.0-test",
		"-X main.commit=abc1234",
		"-X main.buildDate=2026-12-25T00:00:00Z",
	)
	code, out := runGPS(t, bin, []string{}, "version")
	if code != 0 {
		t.Fatalf("exit = %d, want 0: %s", code, out)
	}
	for _, want := range []string{"v0.1.0-test", "abc1234", "2026-12-25T00:00:00Z"} {
		if !strings.Contains(out, want) {
			t.Fatalf("version output missing %q: %s", want, out)
		}
	}
}

func TestBinariesAreStandalone(t *testing.T) {
	// Env must be the only configuration source: no .env file is read.
	bin := buildGPS(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("GPS_DB_INGEST=from-file\nGPS_TCP_ADDR=127.0.0.1:5441\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "ingest")
	cmd.Dir = dir
	cmd.Env = []string{}
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else {
			t.Fatalf("running gps: %v\n%s", err, out)
		}
	}
	if code != 2 || !strings.Contains(string(out), "GPS_DB_INGEST") {
		t.Fatalf(".env should not be read: exit = %d, output: %s", code, out)
	}
}
