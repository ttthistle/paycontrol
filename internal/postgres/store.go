package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib" // Регистрируем драйвер PostgreSQL в database/sql.
)

var (
	ErrNotFound   = sql.ErrNoRows
	ErrEmailTaken = errors.New("адрес уже зарегистрирован")
)

// Эти методы есть и у пула соединений, и у открытой транзакции.
type queryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type scanner interface {
	Scan(...any) error
}

type Store struct {
	db      *sql.DB
	queries queryer
}

func Open(databaseURL string) (*sql.DB, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(12)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	return db, nil
}

func New(db *sql.DB) *Store {
	return &Store{db: db, queries: db}
}

func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// Все запросы внутри work используют одну транзакцию. При ошибке изменения откатываются.
func (s *Store) WithTx(ctx context.Context, work func(*Store) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := work(&Store{db: s.db, queries: tx}); err != nil {
		return err
	}
	return tx.Commit()
}

// Для журналов возвращаем код PostgreSQL без текста запроса и его данных.
func ErrorCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return "SQLSTATE " + pgErr.Code
	}
	return fmt.Sprintf("%T", err)
}
