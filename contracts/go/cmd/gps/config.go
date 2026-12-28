package main

import "fmt"

// requiredEnv lists the environment variables each subcommand needs.
// Names mirror .env.example; values are never logged.
var requiredEnv = map[string][]string{
	"ingest":  {"GPS_DB_INGEST", "GPS_TCP_ADDR"},
	"decode":  {"GPS_DB_INGEST"},
	"rules":   {"GPS_DB_INGEST"},
	"migrate": {"GPS_DB_MIGRATE"},
	"tasks":   {"GPS_DB_TASKS"},
	"api":     {"GPS_DB_API", "GPS_HTTP_ADDR", "GPS_ORIGIN"},
	"user":    {"GPS_DB_MIGRATE"},
}

func requireEnv(names []string, lookup func(string) (string, bool)) error {
	for _, name := range names {
		if v, ok := lookup(name); !ok || v == "" {
			return fmt.Errorf("missing required environment variable: %s", name)
		}
	}
	return nil
}
