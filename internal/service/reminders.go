package service

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
	"github.com/alesya-vorobyeva/paycontrol/internal/postgres"
)

func (s *Service) ListReminders(ctx context.Context, userID int64) ([]model.Reminder, error) {
	return s.store.ListReminders(ctx, userID)
}

type ReminderSender interface {
	Send(context.Context, model.ReminderMessage) (bool, error)
}

type ReminderWorker struct {
	store    *postgres.Store
	location *time.Location
	interval time.Duration
	mode     string
	sender   ReminderSender
}

func NewReminderWorker(store *postgres.Store, location *time.Location, interval time.Duration, mode string, sender ReminderSender) *ReminderWorker {
	return &ReminderWorker{store: store, location: location, interval: interval, mode: mode, sender: sender}
}

// Первый проход выполняем сразу после запуска. Дальше работу повторяет таймер.
func (w *ReminderWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := w.RunOnce(ctx); err != nil && ctx.Err() == nil {
			log.Printf("фоновая задача: %s", postgres.ErrorCode(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// За один проход обновляем очередь и обрабатываем до 25 напоминаний.
func (w *ReminderWorker) RunOnce(ctx context.Context) error {
	if err := w.schedule(ctx); err != nil {
		return err
	}
	if w.mode == "off" {
		return nil
	}
	for i := 0; i < 25 && ctx.Err() == nil; i++ {
		claim, cancel := context.WithTimeout(ctx, 8*time.Second)
		item, err := w.store.ClaimReminder(claim, time.Now().In(w.location).Format(time.DateOnly), w.mode)
		cancel()
		if errors.Is(err, postgres.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := w.deliver(ctx, item); err != nil {
			return err
		}
	}
	return nil
}

func (w *ReminderWorker) schedule(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := w.store.DeleteExpiredSessions(ctx); err != nil {
		return err
	}
	if w.mode == "off" {
		return nil
	}
	return w.store.ScheduleReminders(ctx, time.Now().In(w.location).Format(time.DateOnly), w.location.String())
}

func (w *ReminderWorker) deliver(ctx context.Context, item model.ReminderMessage) error {
	status := "sent"
	delay := 0
	if w.mode == "log" {
		log.Printf("тестовое напоминание #%d, событие %s", item.ID, item.Type)
	} else {
		uncertain, err := w.sender.Send(ctx, item)
		if err != nil {
			log.Printf("SMTP, напоминание #%d: %T", item.ID, err)
			switch {
			case uncertain:
				status = "uncertain"
			case item.Attempts >= 3:
				status = "failed"
			default:
				status = "pending"
				delay = 5 * item.Attempts
			}
		}
	}
	// Сохраняем результат уже начатой отправки даже при остановке сервера.
	save, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	return w.store.FinishReminder(save, item.ID, status, delay)
}
