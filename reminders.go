package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"time"
)

type reminder struct {
	ID           int64      `json:"id"`
	ObligationID int64      `json:"obligation_id"`
	Type         string     `json:"type"`
	ScheduledAt  time.Time  `json:"scheduled_at"`
	Status       string     `json:"status"`
	Attempts     int        `json:"attempts"`
	DeliveryMode *string    `json:"delivery_mode"`
	SentAt       *time.Time `json:"sent_at"`
}

func (a *app) listReminders(w http.ResponseWriter, r *http.Request, account user) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT r.id, r.obligation_id, r.type, r.scheduled_at, r.status, r.attempts, r.delivery_mode, r.sent_at
		FROM reminders r JOIN obligations o ON o.id = r.obligation_id WHERE o.user_id = $1
		ORDER BY r.scheduled_at DESC, r.id DESC LIMIT 100`, account.ID)
	if err != nil {
		serverError(w, "журнал напоминаний", err)
		return
	}
	defer rows.Close()
	items := []reminder{}
	for rows.Next() {
		var item reminder
		if err := rows.Scan(&item.ID, &item.ObligationID, &item.Type, &item.ScheduledAt, &item.Status, &item.Attempts, &item.DeliveryMode, &item.SentAt); err != nil {
			serverError(w, "чтение напоминания", err)
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		serverError(w, "журнал напоминаний", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

// Первый проход делаем сразу после запуска. Дальше таймер повторяет работу в фоне.
func (a *app) runWorker(ctx context.Context) {
	ticker := time.NewTicker(a.cfg.reminderInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := a.processReminders(ctx); err != nil && ctx.Err() == nil {
			log.Printf("фоновая задача: %s", dbErrorCode(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (a *app) processReminders(ctx context.Context) error {
	if err := a.scheduleReminders(ctx); err != nil {
		return err
	}
	if a.cfg.mailMode == "off" {
		return nil
	}
	for i := 0; i < 25 && ctx.Err() == nil; i++ {
		item, err := a.claimReminder(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := a.deliverReminder(ctx, item); err != nil {
			return err
		}
	}
	return nil
}

// Уникальный ключ события не даёт создать письмо повторно для того же срока.
func (a *app) scheduleReminders(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if _, err := a.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= now()`); err != nil {
		return err
	}
	if a.cfg.mailMode == "off" {
		return nil
	}
	if _, err := a.db.ExecContext(ctx, `UPDATE reminders SET status = 'uncertain'
		WHERE status = 'sending' AND claimed_at < now() - interval '2 minutes'`); err != nil {
		return err
	}
	if _, err := a.db.ExecContext(ctx, `UPDATE reminders SET status = 'skipped' WHERE status = 'pending'
		AND type = 'before_due' AND due_date <= $1::text::date`, a.today()); err != nil {
		return err
	}
	_, err := a.db.ExecContext(ctx, `INSERT INTO reminders (obligation_id, due_date, type, scheduled_at, next_attempt_at)
		SELECT o.id, o.due_date, event.type, event.day::timestamp AT TIME ZONE $2, now()
		FROM obligations o JOIN users u ON u.id = o.user_id
		CROSS JOIN LATERAL (VALUES
			('before_due', o.due_date - 1, o.due_date = $1::text::date + 1),
			('overdue', o.due_date + 1, o.due_date < $1::text::date)
		) AS event(type, day, ready)
		WHERE event.ready AND u.reminders_enabled AND o.archived_at IS NULL
			AND o.amount_minor > COALESCE((SELECT SUM(amount_minor) FROM payments WHERE obligation_id = o.id), 0)
		ON CONFLICT (obligation_id, due_date, type) DO NOTHING`, a.today(), a.cfg.location.String())
	return err
}

type reminderMessage struct {
	id       int64
	attempts int
	email    string
	title    string
	dueDate  time.Time
	typeName string
	balance  int64
}

// Перед отправкой снова проверяем настройки, срок и остаток. SKIP LOCKED разводит два воркера по разным письмам.
func (a *app) claimReminder(ctx context.Context) (reminderMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var item reminderMessage
	err := a.db.QueryRowContext(ctx, `WITH next_reminder AS (
		SELECT r.id, u.email, o.title, (o.amount_minor - paid.total)::bigint AS balance
		FROM reminders r JOIN obligations o ON o.id = r.obligation_id JOIN users u ON u.id = o.user_id
		CROSS JOIN LATERAL (SELECT COALESCE(SUM(amount_minor), 0) AS total FROM payments WHERE obligation_id = o.id) paid
		WHERE r.status = 'pending' AND r.next_attempt_at <= now() AND r.scheduled_at <= now()
			AND o.archived_at IS NULL AND u.reminders_enabled AND o.due_date = r.due_date AND o.amount_minor > paid.total
			AND ((r.type = 'before_due' AND o.due_date = $1::text::date + 1) OR (r.type = 'overdue' AND o.due_date < $1::text::date))
		ORDER BY r.next_attempt_at, r.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED
	)
	UPDATE reminders r SET status = 'sending', delivery_mode = $2, claimed_at = now(), attempts = r.attempts + 1
	FROM next_reminder n WHERE r.id = n.id
	RETURNING r.id, r.attempts, n.email, n.title, r.due_date, r.type, n.balance`,
		a.today(), a.cfg.mailMode).Scan(&item.id, &item.attempts, &item.email, &item.title, &item.dueDate, &item.typeName, &item.balance)
	return item, err
}

func (a *app) deliverReminder(ctx context.Context, item reminderMessage) error {
	status := "sent"
	delay := 0
	if a.cfg.mailMode == "log" {
		log.Printf("тестовое напоминание #%d, событие %s", item.id, item.typeName)
	} else {
		uncertain, err := a.sendSMTP(ctx, item)
		if err != nil {
			log.Printf("SMTP, напоминание #%d: %T", item.id, err)
			switch {
			case uncertain:
				status = "uncertain"
			case item.attempts >= 3:
				status = "failed"
			default:
				status = "pending"
				delay = 5 * item.attempts
			}
		}
	}
	// Даже при остановке сервера пытаемся сохранить результат уже начатой отправки.
	save, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_, err := a.db.ExecContext(save, `UPDATE reminders SET status = $2,
		sent_at = CASE WHEN $2 = 'sent' THEN now() ELSE NULL END,
		next_attempt_at = now() + $3::int * interval '1 minute'
		WHERE id = $1 AND status = 'sending'`, item.id, status, delay)
	return err
}
