// Command simulator drives simulated GPS devices against the ingestion port.
// It speaks the same Codec 8 Extended device as the acceptance tests
// (contracts/internal/simgps).
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"contracts/internal/simgps"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("simulator", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "127.0.0.1:5000", "ingestion TCP address")
	devices := fs.Int("devices", 1, "number of simulated devices")
	seed := fs.Int64("seed", 1, "seed of the repeatable route and temperature")
	scenario := fs.String("scenario", "normal", "scenario: normal, no-network, sensor-error, resend, ping, door-open, break or all")
	records := fs.Int("records", 10, "records per device in the steady part")
	interval := fs.Duration("interval", simgps.DefaultInterval, "device time between records")
	start := fs.String("start", "", "device time of the first record, RFC3339 (default now)")
	first := fs.Int("first", 1, "1-based number of the first device in the fleet")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: simulator [flags]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	var startAt time.Time
	if *start != "" {
		parsed, err := time.Parse(time.RFC3339, *start)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "simulator: --start must be RFC3339:", err)
			return 2
		}
		startAt = parsed.UTC()
	}
	cfg := simgps.Config{Addr: *addr, Devices: *devices, Seed: *seed, Scenario: *scenario, Records: *records, Interval: *interval, Start: startAt, First: *first}
	res, err := simgps.Run(cfg)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "simulator:", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "acknowledged=%d devices=%d resent=%d\n", res.Acked, res.Devices, res.Resent)
	return 0
}
