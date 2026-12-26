package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Schema contract between the database and this binary (DL-41).
// The binary needs at least minSchemaVersion applied, tolerates later
// compatible migrations applied by a newer binary, and refuses to start if a
// later migration is marked incompatible. Bump both constants when a new
// migration is added to sql/migrations.
const (
	minSchemaVersion   = 2
	knownSchemaVersion = 2
)

// checkStartupSchema runs the DL-41 schema check for commands that use the database.
func checkStartupSchema(ctx context.Context, dsn string) (err error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return errors.New("invalid database URL value")
	}
	defer func() {
		if err != nil {
			err = errors.New(scrub(err.Error(), dsn, cfg.Password))
		}
	}()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	return checkSchema(ctx, conn)
}

func checkSchema(ctx context.Context, conn *pgx.Conn) error {
	var exists bool
	if err := conn.QueryRow(ctx, "select to_regclass('schema_migration') is not null").Scan(&exists); err != nil {
		return fmt.Errorf("check schema version: %w", err)
	}
	if !exists {
		return fmt.Errorf("database schema version 0 is older than the required minimum %d; run gps migrate", minSchemaVersion)
	}
	applied, err := readApplied(ctx, conn)
	if err != nil {
		return err
	}
	maxVersion := 0
	for _, a := range applied {
		if a.version > maxVersion {
			maxVersion = a.version
		}
		if a.version > knownSchemaVersion && !a.compatible {
			return fmt.Errorf("database has an incompatible migration %s (version %d) later than this binary's schema version %d; refusing to start", a.name, a.version, knownSchemaVersion)
		}
	}
	if maxVersion < minSchemaVersion {
		return fmt.Errorf("database schema version %d is older than the required minimum %d; run gps migrate", maxVersion, minSchemaVersion)
	}
	return nil
}
