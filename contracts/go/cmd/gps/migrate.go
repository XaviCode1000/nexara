package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// migrationsDir is resolved from the working directory, so gps migrate runs from
// the directory that holds sql/migrations (contracts/ in this repository).
const migrationsDir = "sql/migrations"

var migrationName = regexp.MustCompile(`^(\d{4})_[a-z0-9_]+\.sql$`)

// compatibilityDirective lets a migration declare itself incompatible with older binaries (DL-41).
var compatibilityDirective = regexp.MustCompile(`(?i)^--\s*compatibility:\s*(\S+)\s*$`)

type migration struct {
	version    int
	name       string
	sql        string
	hash       [sha256.Size]byte
	compatible bool
}

type appliedMigration struct {
	version    int
	name       string
	hash       []byte
	compatible bool
}

func loadMigrations(dir string) ([]migration, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	seen := map[int]string{}
	var out []migration
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		parts := migrationName.FindStringSubmatch(e.Name())
		if parts == nil {
			return nil, fmt.Errorf("invalid migration file name: %s", e.Name())
		}
		v, err := strconv.Atoi(parts[1])
		if err != nil || v == 0 {
			return nil, fmt.Errorf("invalid migration version in %s", e.Name())
		}
		if prev, dup := seen[v]; dup {
			return nil, fmt.Errorf("duplicate migration version %d: %s and %s", v, prev, e.Name())
		}
		seen[v] = e.Name()
		body, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		compatible, err := parseCompatibility(e.Name(), string(body))
		if err != nil {
			return nil, err
		}
		out = append(out, migration{version: v, name: e.Name(), sql: string(body), hash: sha256.Sum256(body), compatible: compatible})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no migrations in %s", dir)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

// parseCompatibility reads the optional `-- compatibility: compatible|incompatible`
// directive. Migrations are compatible unless they declare otherwise.
func parseCompatibility(name, body string) (bool, error) {
	compatible, seen := true, false
	for _, line := range strings.Split(body, "\n") {
		m := compatibilityDirective.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		var v bool
		switch strings.ToLower(m[1]) {
		case "compatible":
			v = true
		case "incompatible":
			v = false
		default:
			return false, fmt.Errorf("%s: invalid compatibility %q (want compatible or incompatible)", name, m[1])
		}
		if seen && v != compatible {
			return false, fmt.Errorf("%s: conflicting compatibility directives", name)
		}
		compatible, seen = v, true
	}
	return compatible, nil
}

// migrate applies pending forward-only migrations, waiting on a session advisory
// lock if another migrate is running, and rolling back any file that fails.
func migrate(lookup func(string) (string, bool), stdout io.Writer) (err error) {
	dsn, _ := lookup("GPS_DB_MIGRATE")
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return errors.New("invalid GPS_DB_MIGRATE value")
	}
	defer func() {
		if err != nil {
			err = errors.New(scrub(err.Error(), dsn, cfg.Password))
		}
	}()
	files, err := loadMigrations(migrationsDir)
	if err != nil {
		return err
	}
	ctx := context.Background()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	if err := prepareMigrator(ctx, conn); err != nil {
		return err
	}
	applied, err := readApplied(ctx, conn)
	if err != nil {
		return err
	}
	if err := checkApplied(applied, files); err != nil {
		return err
	}
	appliedNow, err := applyPending(ctx, conn, files, applied, stdout)
	if err != nil {
		return err
	}
	if appliedNow == 0 {
		_, _ = fmt.Fprintln(stdout, "schema up to date")
	}
	return nil
}

// prepareMigrator serializes migrators and ensures the version table exists.
func prepareMigrator(ctx context.Context, conn *pgx.Conn) error {
	// One migrator at a time: a second process waits here.
	if _, err := conn.Exec(ctx, "select pg_advisory_lock(hashtextextended('nexara.migrate', 0))"); err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}
	if _, err := conn.Exec(ctx, `create table if not exists schema_migration (
		version integer primary key,
		name text not null,
		sha256 bytea not null,
		compatible boolean not null default true,
		applied_at timestamptz not null default now());
	alter table schema_migration add column if not exists compatible boolean not null default true`); err != nil {
		return fmt.Errorf("create schema_migration: %w", err)
	}
	return nil
}

// checkApplied refuses modified or missing applied files and incompatible later migrations.
func checkApplied(applied []appliedMigration, files []migration) error {
	fileByVersion := map[int]migration{}
	for _, f := range files {
		fileByVersion[f.version] = f
	}
	for _, a := range applied {
		f, ok := fileByVersion[a.version]
		if !ok {
			if a.version > knownSchemaVersion {
				if !a.compatible {
					return fmt.Errorf("database has an incompatible migration %s (version %d) later than this binary's schema version %d; refusing to start", a.name, a.version, knownSchemaVersion)
				}
				continue
			}
			return fmt.Errorf("applied migration %s is missing from %s", a.name, migrationsDir)
		}
		if f.name != a.name || !bytes.Equal(f.hash[:], a.hash) {
			return fmt.Errorf("migration %s was modified after it was applied", a.name)
		}
	}
	return nil
}

// applyPending runs every unapplied file in order and reports how many it applied.
func applyPending(ctx context.Context, conn *pgx.Conn, files []migration, applied []appliedMigration, stdout io.Writer) (int, error) {
	byVersion := map[int]appliedMigration{}
	for _, a := range applied {
		byVersion[a.version] = a
	}
	appliedNow := 0
	for _, f := range files {
		if _, ok := byVersion[f.version]; ok {
			continue
		}
		if len(applied) > 0 && f.version < applied[len(applied)-1].version {
			return appliedNow, fmt.Errorf("migration %s sorts before already applied %s", f.name, applied[len(applied)-1].name)
		}
		if err := applyMigration(ctx, conn, f); err != nil {
			return appliedNow, err
		}
		_, _ = fmt.Fprintf(stdout, "applied %s\n", f.name)
		appliedNow++
	}
	return appliedNow, nil
}

func readApplied(ctx context.Context, conn *pgx.Conn) ([]appliedMigration, error) {
	rows, err := conn.Query(ctx, "select version, name, sha256, compatible from schema_migration order by version")
	if err != nil {
		return nil, fmt.Errorf("read schema_migration: %w", err)
	}
	defer rows.Close()
	var out []appliedMigration
	for rows.Next() {
		var a appliedMigration
		if err := rows.Scan(&a.version, &a.name, &a.hash, &a.compatible); err != nil {
			return nil, fmt.Errorf("read schema_migration: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read schema_migration: %w", err)
	}
	return out, nil
}

// applyMigration runs one file in its own transaction: a failure leaves nothing half-applied.
func applyMigration(ctx context.Context, conn *pgx.Conn, f migration) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", f.name, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, f.sql); err != nil {
		return fmt.Errorf("%s: %w", f.name, err)
	}
	if _, err := tx.Exec(ctx, "insert into schema_migration(version, name, sha256, compatible) values ($1, $2, $3, $4)", f.version, f.name, f.hash[:], f.compatible); err != nil {
		return fmt.Errorf("%s: %w", f.name, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("%s: %w", f.name, err)
	}
	return nil
}

// scrub keeps credentials out of error messages.
func scrub(msg, dsn, password string) string {
	if password != "" {
		msg = strings.ReplaceAll(msg, password, "***")
	}
	if dsn != "" {
		msg = strings.ReplaceAll(msg, dsn, "GPS_DB_MIGRATE")
	}
	return msg
}
