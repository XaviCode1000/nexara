// Command gps is the single Nexara binary (DL-32). Configuration comes only
// from environment variables; no file or default secret is read.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"
)

func main() {
	os.Exit(run(os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr))
}

func run(args []string, lookup func(string) (string, bool), stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: gps <ingest|decode|rules|migrate|tasks|api|version>")
		return 2
	}
	cmd := args[0]
	if cmd == "version" {
		_, _ = fmt.Fprintf(stdout, "version=%s commit=%s build-date=%s\n", version, commit, buildDate)
		return 0
	}
	names, known := requiredEnv[cmd]
	if !known {
		_, _ = fmt.Fprintf(stderr, "unknown subcommand: %s\n", cmd)
		_, _ = fmt.Fprintln(stderr, "usage: gps <ingest|decode|rules|migrate|tasks|api|version>")
		return 2
	}
	if err := requireEnv(names, lookup); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	if cmd == "migrate" {
		if err := migrate(lookup, stdout); err != nil {
			_, _ = fmt.Fprintln(stderr, "migrate:", err)
			return 1
		}
		return 0
	}
	dsn, _ := lookup(names[0])
	// Bounded: an unreachable database must fail startup fast, not hang it.
	schemaCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := checkStartupSchema(schemaCtx, dsn); err != nil {
		_, _ = fmt.Fprintln(stderr, cmd+":", err)
		return 1
	}
	if cmd == "ingest" {
		if err := ingest(lookup, stdout, stderr); err != nil {
			_, _ = fmt.Fprintln(stderr, "ingest:", err)
			return 1
		}
		return 0
	}
	if cmd == "decode" {
		if err := decode(lookup, stdout, stderr); err != nil {
			_, _ = fmt.Fprintln(stderr, "decode:", err)
			return 1
		}
		return 0
	}
	if cmd == "tasks" {
		if err := tasks(lookup, stdout, stderr); err != nil {
			_, _ = fmt.Fprintln(stderr, "tasks:", err)
			return 1
		}
		return 0
	}
	if cmd == "rules" {
		if err := rules(lookup, stdout, stderr); err != nil {
			_, _ = fmt.Fprintln(stderr, "rules:", err)
			return 1
		}
		return 0
	}
	_, _ = fmt.Fprintf(stderr, "%s: not implemented yet\n", cmd)
	return 1
}
