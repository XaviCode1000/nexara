//go:build ignore

// Package store contains PostgreSQL access with pgx v5: explicitly configured
// pool, parameterized queries and translation of driver errors
// to domain errors.
//
// Verified modules (proxy.golang.org, Dec 2026):
//
//	github.com/jackc/pgx/v5 v5.13.0   (includes pgxpool and pgx/v5/pgxpool)
//
// When to use native pgx instead of database/sql:
//   - you want COPY, LISTEN/NOTIFY, batch, rich types (jsonb, arrays, ranges),
//     or fine pooling control;
//   - you need performance: pgx avoids the database/sql reflect layer.
//
// When to use database/sql + pgx stdlib: when your code already depends on the
// standard interface (sqlx, sqlc with standard driver, third-party tools).
//
// When NOT to use an ORM: if the schema is the heart of the business, explicit SQL
// + sqlc (see templates/pgx-postgres/sqlc.yaml) gives typed queries, reviewable
// in code review and with no queries generated at runtime.
//
// Verified with Go 1.27.5: go build + go vet + golangci-lint (0 issues).
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound decouples the data layer from the driver: the caller compares with
// errors.Is(err, ErrNotFound) and does not need to import pgx.
var ErrNotFound = errors.New("record not found")

// ErrConflict wraps uniqueness violations, to map to 409 in HTTP.
var ErrConflict = errors.New("uniqueness conflict")

type Item struct {
	ID        int64     `json:"id" db:"id"`
	Name      string    `json:"name" db:"name"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
}

type Store struct {
	pool *pgxpool.Pool
}

// NewPool builds the pool from a DSN. pgx defaults
// (MaxConns = max(4, GOMAXPROCS)) do not always fit the server limit:
// adjust MaxConns to Postgres max_connections divided by replicas.
func NewPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse DSN: %w", err)
	}
	cfg.MaxConns = 10
	cfg.MinConns = 2
	cfg.MaxConnLifetime = time.Hour // avoids connections that survive a failover
	cfg.MaxConnIdleTime = 15 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	// NewWithConfig does not connect immediately: check it before declaring
	// the service "ready", or credential errors will appear on a user's
	// first request instead of at startup.
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("initial ping: %w", err)
	}
	return pool, nil
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) Close() { s.pool.Close() }

// GetByID queries one row. Note QueryRow + Scan, not Query: it saves the
// Rows and the manual close.
func (s *Store) GetByID(ctx context.Context, id int64) (Item, error) {
	const q = `SELECT id, name, created_at FROM items WHERE id = $1`

	var it Item
	err := s.pool.QueryRow(ctx, q, id).Scan(&it.ID, &it.Name, &it.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, fmt.Errorf("item %d: %w", id, ErrNotFound)
	}
	if err != nil {
		return Item{}, fmt.Errorf("query item %d: %w", id, err)
	}
	return it, nil
}

// ListByIDs uses pgx.CollectRows + RowToStructByName (mapping by db tag).
// It is the compact way to walk Results without writing the Scan loop.
func (s *Store) ListByIDs(ctx context.Context, ids []int64) ([]Item, error) {
	const q = `SELECT id, name, created_at FROM items WHERE id = ANY($1) ORDER BY id`

	rows, err := s.pool.Query(ctx, q, ids)
	if err != nil {
		return nil, fmt.Errorf("list items: %w", err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByName[Item])
	if err != nil {
		return nil, fmt.Errorf("collect items: %w", err)
	}
	return items, nil
}

// Create inserts and returns the created row in a single round trip.
// It translates Postgres uniqueness error (SQLSTATE 23505) to ErrConflict.
func (s *Store) Create(ctx context.Context, name string) (Item, error) {
	const q = `INSERT INTO items (name) VALUES ($1) RETURNING id, name, created_at`

	var it Item
	err := s.pool.QueryRow(ctx, q, name).Scan(&it.ID, &it.Name, &it.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Item{}, fmt.Errorf("create item %q: %w", name, ErrConflict)
		}
		return Item{}, fmt.Errorf("create item %q: %w", name, err)
	}
	return it, nil
}

// WithinTx runs fn inside a transaction and commits or rolls back.
// pgx.BeginFunc propagates rollback on panic and canceled context.
func (s *Store) WithinTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	if err := pgx.BeginFunc(ctx, s.pool, fn); err != nil {
		return fmt.Errorf("transaction: %w", err)
	}
	return nil
}

// Batch demonstrates several statements in a single round-trip.
// Beware: a Batch is not atomic by default; use WithinTx if you need it.
func (s *Store) Batch(ctx context.Context, names []string) error {
	if len(names) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for _, n := range names {
		b.Queue(`INSERT INTO items (name) VALUES ($1)`, n)
	}
	br := s.pool.SendBatch(ctx, b)
	defer func() { _ = br.Close() }()

	for range names {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("batch insert: %w", err)
		}
	}
	return br.Close()
}
