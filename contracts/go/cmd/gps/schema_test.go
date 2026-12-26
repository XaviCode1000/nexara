package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func ingestEnv(dsn string) []string {
	return []string{"GPS_DB_INGEST=" + dsn, "GPS_TCP_ADDR=127.0.0.1:5441"}
}

// TestMigrateStoresCompatibilityFlag covers DL-41: each migration records in the
// database whether it is compatible or incompatible when applied.
func TestMigrateStoresCompatibilityFlag(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	work := migrationsFixture(t, map[string]string{
		"0001_expand.sql":   "create table one (id int);\n",
		"0002_contract.sql": "-- compatibility: incompatible\ncreate table two (id int);\n",
	})
	if code, out := runMigrate(t, bin, work, dsn); code != 0 {
		t.Fatalf("migrate: exit = %d, output: %s", code, out)
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	got := map[string]bool{}
	rows, err := conn.Query(ctx, "select name, compatible from schema_migration order by version")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var compatible bool
		if err := rows.Scan(&name, &compatible); err != nil {
			t.Fatal(err)
		}
		got[name] = compatible
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !got["0001_expand.sql"] {
		t.Errorf("0001_expand.sql compatible = %v, want true (default)", got["0001_expand.sql"])
	}
	if compatible, ok := got["0002_contract.sql"]; !ok || compatible {
		t.Errorf("0002_contract.sql compatible = %v (present %v), want false", compatible, ok)
	}
}

// TestMigrateRejectsInvalidCompatibilityDirective covers DL-41: the directive only accepts the two values.
func TestMigrateRejectsInvalidCompatibilityDirective(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	work := migrationsFixture(t, map[string]string{
		"0001_bad.sql": "-- compatibility: maybe\nselect 1;\n",
	})
	code, out := runMigrate(t, bin, work, dsn)
	if code == 0 {
		t.Fatalf("migrate accepted an invalid compatibility directive; output: %s", out)
	}
	if !strings.Contains(out, "invalid compatibility") {
		t.Errorf("output does not explain the invalid directive: %s", out)
	}
}

// TestStartupRequiresMinimumSchemaVersion covers DL-41: the binary requires a
// minimum schema version before starting.
func TestStartupRequiresMinimumSchemaVersion(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	code, out := runGPS(t, bin, ingestEnv(dsn), "ingest")
	if code != 1 {
		t.Fatalf("ingest on an empty schema: exit = %d, want 1; output: %s", code, out)
	}
	if !strings.Contains(out, "older than the required minimum 2") || !strings.Contains(out, "run gps migrate") {
		t.Errorf("output does not name the required minimum schema version: %s", out)
	}
	// A database whose version table exists but has no applied migrations is refused too.
	execSQL(t, dsn, `create table schema_migration (
		version integer primary key,
		name text not null,
		sha256 bytea not null,
		compatible boolean not null default true,
		applied_at timestamptz not null default now())`)
	code, out = runGPS(t, bin, ingestEnv(dsn), "ingest")
	if code != 1 {
		t.Fatalf("ingest on version 0: exit = %d, want 1; output: %s", code, out)
	}
	if !strings.Contains(out, "older than the required minimum 2") {
		t.Errorf("output does not name the required minimum on version 0: %s", out)
	}
	// A database with the required migration starts.
	work := migrationsFixture(t, map[string]string{"0001_ok.sql": "create table one (id int);\n", "0002_ok.sql": "create table two (id int);\n"})
	if code, out := runMigrate(t, bin, work, dsn); code != 0 {
		t.Fatalf("migrate: exit = %d, output: %s", code, out)
	}
	if code, out := runGPS(t, bin, ingestEnv(dsn), "ingest"); code != 1 || !strings.Contains(out, "not implemented yet") {
		t.Errorf("ingest after minimum schema: exit = %d, output: %s", code, out)
	}
}

// TestStartupToleratesLaterCompatibleMigration covers DL-41: a later migration
// marked compatible does not stop the binary.
func TestStartupToleratesLaterCompatibleMigration(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	work := migrationsFixture(t, map[string]string{
		"0001_one.sql":   "create table one (id int);\n",
		"0002_two.sql":   "create table two (id int);\n",
		"0003_later.sql": "-- compatibility: compatible\ncreate table three (id int);\n",
	})
	if code, out := runMigrate(t, bin, work, dsn); code != 0 {
		t.Fatalf("migrate: exit = %d, output: %s", code, out)
	}
	code, out := runGPS(t, bin, ingestEnv(dsn), "ingest")
	if strings.Contains(out, "incompatible") || strings.Contains(out, "required minimum") {
		t.Errorf("binary refused a later compatible migration: exit = %d, output: %s", code, out)
	}
	if !strings.Contains(out, "not implemented yet") {
		t.Errorf("ingest did not pass the schema check: exit = %d, output: %s", code, out)
	}
}

// TestStartupRefusesLaterIncompatibleMigration covers DL-41: a later migration
// marked incompatible stops startup.
func TestStartupRefusesLaterIncompatibleMigration(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	work := migrationsFixture(t, map[string]string{
		"0001_one.sql":      "create table one (id int);\n",
		"0002_two.sql":      "create table two (id int);\n",
		"0003_contract.sql": "-- compatibility: incompatible\ncreate table three (id int);\n",
	})
	if code, out := runMigrate(t, bin, work, dsn); code != 0 {
		t.Fatalf("migrate: exit = %d, output: %s", code, out)
	}
	code, out := runGPS(t, bin, ingestEnv(dsn), "ingest")
	if code != 1 {
		t.Fatalf("ingest after an incompatible migration: exit = %d, want 1; output: %s", code, out)
	}
	for _, want := range []string{"incompatible migration", "0003_contract.sql", "refusing to start"} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not mention %q: %s", want, out)
		}
	}
	if strings.Contains(out, "not implemented yet") {
		t.Errorf("binary started despite a later incompatible migration: %s", out)
	}
}

// TestMigrateToleratesLaterCompatibleMigration covers DL-41 for migrate: an
// older binary with only its own migration still runs when the database has a
// later compatible migration.
func TestMigrateToleratesLaterCompatibleMigration(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	newer := migrationsFixture(t, map[string]string{
		"0001_one.sql":   "create table one (id int);\n",
		"0002_two.sql":   "create table two (id int);\n",
		"0003_later.sql": "-- compatibility: compatible\ncreate table three (id int);\n",
	})
	if code, out := runMigrate(t, bin, newer, dsn); code != 0 {
		t.Fatalf("newer migrate: exit = %d, output: %s", code, out)
	}
	older := migrationsFixture(t, map[string]string{"0001_one.sql": "create table one (id int);\n", "0002_two.sql": "create table two (id int);\n"})
	code, out := runMigrate(t, bin, older, dsn)
	if code != 0 {
		t.Fatalf("older migrate refused a later compatible migration: exit = %d, output: %s", code, out)
	}
	if !strings.Contains(out, "schema up to date") {
		t.Errorf("older migrate output = %s, want schema up to date", out)
	}
}

// TestMigrateRefusesLaterIncompatibleMigration covers DL-41 for migrate: an
// older binary stops when the database records a later incompatible migration.
func TestMigrateRefusesLaterIncompatibleMigration(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	newer := migrationsFixture(t, map[string]string{
		"0001_one.sql":      "create table one (id int);\n",
		"0002_two.sql":      "create table two (id int);\n",
		"0003_contract.sql": "-- compatibility: incompatible\ncreate table three (id int);\n",
	})
	if code, out := runMigrate(t, bin, newer, dsn); code != 0 {
		t.Fatalf("newer migrate: exit = %d, output: %s", code, out)
	}
	older := migrationsFixture(t, map[string]string{"0001_one.sql": "create table one (id int);\n", "0002_two.sql": "create table two (id int);\n"})
	code, out := runMigrate(t, bin, older, dsn)
	if code == 0 {
		t.Fatalf("older migrate accepted a later incompatible migration; output: %s", out)
	}
	for _, want := range []string{"incompatible migration", "0003_contract.sql", "refusing to start"} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not mention %q: %s", want, out)
		}
	}
}
