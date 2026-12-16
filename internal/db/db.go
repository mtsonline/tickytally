// Package db opens the PostgreSQL pool, runs transactions and applies the
// schema migrations (adapted from enterpriseWiki internal/db).
package db

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var coreMigrations embed.FS

// Querier is implemented by *pgxpool.Pool and pgx.Tx.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Open connects to PostgreSQL and checks the connection.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("database url: %w", err)
	}
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for {
		if err = pool.Ping(pctx); err == nil {
			return pool, nil
		}
		select {
		case <-pctx.Done():
			pool.Close()
			return nil, fmt.Errorf("database not reachable: %w", err)
		case <-time.After(time.Second):
		}
	}
}

// Tx runs fn in a transaction; commit on nil error, rollback otherwise.
func Tx(ctx context.Context, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// IsUniqueViolation reports a unique constraint error (23505).
func IsUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// IsForeignKeyViolation reports a reference to a row that does not exist.
func IsForeignKeyViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23503"
}

// Source is a named set of migration files (core or plugin).
type Source struct {
	Name  string
	Files fs.FS
}

// CoreSource returns the migrations of the core.
func CoreSource() Source {
	sub, _ := fs.Sub(coreMigrations, "migrations")
	return Source{Name: "core", Files: sub}
}

var migName = regexp.MustCompile(`^(\d{4})_[a-z0-9_]+\.sql$`)

const migrationLock = 4711007

// Migrate applies all pending migrations, forward only, under an advisory
// lock so several instances can start at once. An applied file whose
// content changed is reported as an error instead of silently ignored.
func Migrate(ctx context.Context, pool *pgxpool.Pool, sources []Source) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrationLock); err != nil {
		return err
	}
	defer func() { _, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, migrationLock) }()
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		source text NOT NULL, version int NOT NULL, sha256 text NOT NULL,
		applied_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (source, version))`); err != nil {
		return err
	}
	for _, src := range sources {
		entries, err := fs.ReadDir(src.Files, ".")
		if err != nil {
			return fmt.Errorf("migrations %s: %w", src.Name, err)
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			m := migName.FindStringSubmatch(e.Name())
			if e.IsDir() || m == nil {
				continue
			}
			v, _ := strconv.Atoi(m[1])
			b, err := fs.ReadFile(src.Files, e.Name())
			if err != nil {
				return err
			}
			h := sha256.Sum256(b)
			sum := hex.EncodeToString(h[:])
			var was string
			err = conn.QueryRow(ctx, `SELECT sha256 FROM schema_migrations WHERE source=$1 AND version=$2`, src.Name, v).Scan(&was)
			if err == nil {
				if was != sum {
					return fmt.Errorf("migration %s/%s changed after it was applied", src.Name, e.Name())
				}
				continue
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			tx, err := conn.Begin(ctx)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(b)); err != nil {
				_ = tx.Rollback(ctx)
				return fmt.Errorf("migration %s/%s: %w", src.Name, e.Name(), err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (source, version, sha256) VALUES ($1,$2,$3)`, src.Name, v, sum); err != nil {
				_ = tx.Rollback(ctx)
				return err
			}
			if err := tx.Commit(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}
