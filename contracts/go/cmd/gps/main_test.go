package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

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
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), string(out)
	}
	t.Fatalf("running gps: %v\n%s", err, out)
	return -1, ""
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
