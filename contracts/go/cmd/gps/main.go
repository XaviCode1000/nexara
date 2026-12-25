// Command gps is the single Nexara binary (DL-32). Configuration comes only
// from environment variables; no file or default secret is read.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
)

func main() {
	os.Exit(run(os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr))
}

func run(args []string, lookup func(string) (string, bool), stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: gps <ingest|decode|rules|migrate|tasks|api|version>")
		return 2
	}
	cmd := args[0]
	if cmd == "version" {
		fmt.Fprintf(stdout, "version=%s commit=%s build-date=%s\n", version, commit, buildDate)
		return 0
	}
	names, known := requiredEnv[cmd]
	if !known {
		fmt.Fprintf(stderr, "unknown subcommand: %s\n", cmd)
		fmt.Fprintln(stderr, "usage: gps <ingest|decode|rules|migrate|tasks|api|version>")
		return 2
	}
	if err := requireEnv(names, lookup); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if cmd == "migrate" {
		if err := migrate(lookup, stdout); err != nil {
			fmt.Fprintln(stderr, "migrate:", err)
			return 1
		}
		return 0
	}
	dsn, _ := lookup(names[0])
	if err := checkStartupSchema(context.Background(), dsn); err != nil {
		fmt.Fprintln(stderr, cmd+":", err)
		return 1
	}
	fmt.Fprintf(stderr, "%s: not implemented yet\n", cmd)
	return 1
}
