package main

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"contracts"
)

func TestHelpExitsZeroAndDocumentsScenarios(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"--help"}, &out, &errOut); code != 0 {
		t.Fatalf("--help exit %d: %s", code, errOut.String())
	}
	for _, want := range []string{"-devices", "-seed", "-scenario", "-start", "-first", "door-open", "break"} {
		if !strings.Contains(errOut.String(), want) {
			t.Fatalf("help does not mention %q:\n%s", want, errOut.String())
		}
	}
}

func TestUnknownScenarioFails(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"-scenario", "nope"}, &out, &errOut); code == 0 {
		t.Fatal("unknown scenario exited 0")
	}
}

type registry struct{}

func (registry) Lookup(context.Context, string) (int64, error) { return 1, nil }

type raw struct{}

func (raw) SavePacket(context.Context, contracts.RawPacket) (int64, error) { return 1, nil }

type clock struct{}

func (clock) Now() time.Time { return time.Now().UTC() }

func startIngest(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	in := contracts.Ingest{Devices: registry{}, Raw: raw{}, Clock: clock{}, MaxFrame: 1300,
		SaveFor: 5 * time.Second, Idle: 360 * time.Second}
	ctx, stop := context.WithCancel(context.Background())
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go in.Handle(ctx, c)
		}
	}()
	t.Cleanup(func() { stop(); _ = l.Close() })
	return l.Addr().String()
}

func TestRunPrintsAcknowledgedRecords(t *testing.T) {
	addr := startIngest(t)
	var out, errOut bytes.Buffer
	code := run([]string{"-addr", addr, "-devices", "2", "-seed", "9", "-scenario", "normal", "-records", "3"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "acknowledged=6") {
		t.Fatalf("output %q does not report the acknowledged records", out.String())
	}
}

func TestStartRejectsBadTime(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"-start", "yesterday"}, &out, &errOut); code == 0 {
		t.Fatal("a bad --start exited 0")
	}
}
