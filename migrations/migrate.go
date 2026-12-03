package migrations

import (
	"context"
	"database/sql"
	"embed"
)

//go:embed *.sql
var scripts embed.FS

// Каждый SQL-файл выполняется один раз. Блокировка защищает от запуска двух миграций сразу.
func Apply(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(75914302)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (name text PRIMARY KEY)`); err != nil {
		return err
	}
	files, err := scripts.ReadDir(".")
	if err != nil {
		return err
	}
	for _, file := range files {
		var exists bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, file.Name()).Scan(&exists)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		body, err := scripts.ReadFile(file.Name())
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, file.Name()); err != nil {
			return err
		}
	}
	return tx.Commit()
}
