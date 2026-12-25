// Package store contiene el acceso a PostgreSQL con pgx v5: pool configurado
// de forma explícita, consultas parametrizadas y traducción de errores del
// driver a errores de dominio.
//
// Módulos verificados (proxy.golang.org, dic 2026):
//
//	github.com/jackc/pgx/v5 v5.13.0   (incluye pgxpool y pgx/v5/pgxpool)
//
// Cuándo usar pgx nativo en lugar de database/sql:
//   - quieres COPY, LISTEN/NOTIFY, batch, tipos ricos (jsonb, arrays, rangos),
//     o control fino de pooling;
//   - necesitas rendimiento: pgx evita la capa reflect de database/sql.
//
// Cuándo usar database/sql + pgx stdlib: cuando tu código ya depende de la
// interfaz estándar (sqlx, sqlc con driver estándar, herramientas de terceros).
//
// Cuándo NO usar un ORM: si el esquema es el corazón del negocio, SQL explícito
// + sqlc (ver templates/pgx-postgres/sqlc.yaml) da consultas tipadas, revisables
// en code review y sin queries generadas en runtime.
//
// Verificado con Go 1.27.5: go build + go vet + golangci-lint (0 issues).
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

// ErrNotFound desacopla la capa de datos del driver: el llamador compara con
// errors.Is(err, ErrNotFound) y no necesita importar pgx.
var ErrNotFound = errors.New("registro no encontrado")

// ErrConflict envuelve violaciones de unicidad, para mapear a 409 en HTTP.
var ErrConflict = errors.New("conflicto de unicidad")

type Item struct {
	ID        int64     `json:"id" db:"id"`
	Name      string    `json:"name" db:"name"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
}

type Store struct {
	pool *pgxpool.Pool
}

// NewPool construye el pool leyendo una DSN. Los valores por defecto de pgx
// (MaxConns = max(4, GOMAXPROCS)) no siempre encajan con el límite del servidor:
// ajusta MaxConns al max_connections de Postgres dividido entre réplicas.
func NewPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parsear DSN: %w", err)
	}
	cfg.MaxConns = 10
	cfg.MinConns = 2
	cfg.MaxConnLifetime = time.Hour // evita conexiones que sobreviven a un failover
	cfg.MaxConnIdleTime = 15 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("crear pool: %w", err)
	}

	// NewWithConfig no conecta de inmediato: compruébalo antes de declarar
	// el servicio "listo", o los errores de credenciales aparecerán en la
	// primera petición de un usuario en lugar de en el arranque.
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping inicial: %w", err)
	}
	return pool, nil
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) Close() { s.pool.Close() }

// GetByID consulta una fila. Nótese QueryRow + Scan, no Query: ahorra el
// Rows y el cierre manual.
func (s *Store) GetByID(ctx context.Context, id int64) (Item, error) {
	const q = `SELECT id, name, created_at FROM items WHERE id = $1`

	var it Item
	err := s.pool.QueryRow(ctx, q, id).Scan(&it.ID, &it.Name, &it.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, fmt.Errorf("item %d: %w", id, ErrNotFound)
	}
	if err != nil {
		return Item{}, fmt.Errorf("consultar item %d: %w", id, err)
	}
	return it, nil
}

// ListByIDs usa pgx.CollectRows + RowToStructByName (mapeo por etiqueta db).
// Es la forma compacta de recorrer Results sin escribir el bucle de Scan.
func (s *Store) ListByIDs(ctx context.Context, ids []int64) ([]Item, error) {
	const q = `SELECT id, name, created_at FROM items WHERE id = ANY($1) ORDER BY id`

	rows, err := s.pool.Query(ctx, q, ids)
	if err != nil {
		return nil, fmt.Errorf("listar items: %w", err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByName[Item])
	if err != nil {
		return nil, fmt.Errorf("recolectar items: %w", err)
	}
	return items, nil
}

// Create inserta y devuelve la fila creada en una sola ida y vuelta.
// Traduce el error de unicidad de Postgres (SQLSTATE 23505) a ErrConflict.
func (s *Store) Create(ctx context.Context, name string) (Item, error) {
	const q = `INSERT INTO items (name) VALUES ($1) RETURNING id, name, created_at`

	var it Item
	err := s.pool.QueryRow(ctx, q, name).Scan(&it.ID, &it.Name, &it.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Item{}, fmt.Errorf("crear item %q: %w", name, ErrConflict)
		}
		return Item{}, fmt.Errorf("crear item %q: %w", name, err)
	}
	return it, nil
}

// WithinTx ejecuta fn dentro de una transacción y hace commit o rollback.
// pgx.BeginFunc propaga el rollback ante panic y contexto cancelado.
func (s *Store) WithinTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	if err := pgx.BeginFunc(ctx, s.pool, fn); err != nil {
		return fmt.Errorf("transacción: %w", err)
	}
	return nil
}

// Batch demuestra varias sentencias en un único round-trip.
// Cuidado: un Batch no es atómico por defecto; usa WithinTx si lo necesitas.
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
