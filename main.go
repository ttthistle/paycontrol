package main

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // Регистрируем драйвер PostgreSQL в database/sql.
)

//go:embed migrations/*.sql
var migrations embed.FS

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// Здесь открываем БД, поднимаем сервер и запускаем фоновую задачу.
func run() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := sql.Open("pgx", cfg.databaseURL)
	if err != nil {
		return errors.New("не удалось настроить подключение к PostgreSQL")
	}
	defer db.Close()
	db.SetMaxOpenConns(12)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	startup, cancelStartup := context.WithTimeout(ctx, 20*time.Second)
	defer cancelStartup()
	if err := db.PingContext(startup); err != nil {
		return errors.New("PostgreSQL недоступен. Проверьте DATABASE_URL и запущена ли база")
	}
	if err := migrate(startup, db); err != nil {
		return fmt.Errorf("миграции БД: %s", dbErrorCode(err))
	}
	app := newApp(db, cfg)
	server := &http.Server{
		Addr:              cfg.address,
		Handler:           app.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       time.Minute,
	}
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		app.runWorker(ctx)
	}()
	serveError := make(chan error, 1)
	go func() {
		log.Printf("PayControl API: %s. Режим почты: %s", cfg.address, cfg.mailMode)
		serveError <- server.ListenAndServe()
	}()
	select {
	case err := <-serveError:
		stop()
		<-workerDone
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := server.Shutdown(shutdown)
		<-workerDone
		return err
	}
	return nil
}

// Каждый SQL-файл выполняется один раз. Блокировка защищает от запуска двух миграций сразу.
func migrate(ctx context.Context, db *sql.DB) error {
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
	files, err := migrations.ReadDir("migrations")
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
		body, err := migrations.ReadFile("migrations/" + file.Name())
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
