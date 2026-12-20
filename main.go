package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/config"
	"github.com/alesya-vorobyeva/paycontrol/internal/httpapi"
	"github.com/alesya-vorobyeva/paycontrol/internal/mailer"
	"github.com/alesya-vorobyeva/paycontrol/internal/postgres"
	"github.com/alesya-vorobyeva/paycontrol/internal/service"
	"github.com/alesya-vorobyeva/paycontrol/migrations"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// Здесь открываем БД, поднимаем сервер и запускаем фоновую задачу.
func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := postgres.Open(cfg.DatabaseURL)
	if err != nil {
		return errors.New("не удалось настроить подключение к PostgreSQL")
	}
	defer db.Close()
	startup, cancelStartup := context.WithTimeout(ctx, 20*time.Second)
	defer cancelStartup()
	if err := db.PingContext(startup); err != nil {
		return errors.New("PostgreSQL недоступен. Проверьте DATABASE_URL и запущена ли база")
	}
	if err := migrations.Apply(startup, db); err != nil {
		return fmt.Errorf("миграции БД: %s", postgres.ErrorCode(err))
	}
	// Собираем слои: PostgreSQL, правила приложения, HTTP и фоновую задачу.
	store := postgres.New(db)
	svc := service.New(store, cfg.Location)
	handler := httpapi.New(svc, cfg.SecureCookies).Routes()
	if cfg.WebDir != "" {
		handler, err = httpapi.WithWebApp(handler, cfg.WebDir)
		if err != nil {
			return err
		}
	}
	sender := mailer.SMTP{
		Address:  cfg.SMTPAddress,
		Host:     cfg.SMTPHost,
		User:     cfg.SMTPUser,
		Password: cfg.SMTPPassword,
		From:     cfg.SMTPFrom,
	}
	worker := service.NewReminderWorker(store, cfg.Location, cfg.ReminderInterval, cfg.MailMode, sender)
	server := &http.Server{
		Addr:              cfg.Address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       time.Minute,
	}
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Run(ctx)
	}()
	serveError := make(chan error, 1)
	go func() {
		log.Printf("PayControl API: %s. Режим почты: %s", cfg.Address, cfg.MailMode)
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
