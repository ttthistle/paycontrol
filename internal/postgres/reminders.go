package postgres

import (
	"context"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
)

func (s *Store) ListReminders(ctx context.Context, userID int64) ([]model.Reminder, error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT r.id, r.obligation_id, r.type, r.scheduled_at, r.status, r.attempts, r.delivery_mode, r.sent_at
		FROM reminders r JOIN obligations o ON o.id = r.obligation_id WHERE o.user_id = $1
		ORDER BY r.scheduled_at DESC, r.id DESC LIMIT 100`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.Reminder{}
	for rows.Next() {
		var item model.Reminder
		if err := rows.Scan(&item.ID, &item.ObligationID, &item.Type, &item.ScheduledAt, &item.Status, &item.Attempts, &item.DeliveryMode, &item.SentAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) DeleteExpiredSessions(ctx context.Context) error {
	_, err := s.queries.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	return err
}

// Уникальный ключ события не даёт создать письмо повторно для того же срока.
func (s *Store) ScheduleReminders(ctx context.Context, today, timezone string) error {
	if _, err := s.queries.ExecContext(ctx, `UPDATE reminders SET status = 'uncertain'
		WHERE status = 'sending' AND claimed_at < now() - interval '2 minutes'`); err != nil {
		return err
	}
	if _, err := s.queries.ExecContext(ctx, `UPDATE reminders SET status = 'skipped' WHERE status = 'pending'
		AND type = 'before_due' AND due_date <= $1::text::date`, today); err != nil {
		return err
	}
	_, err := s.queries.ExecContext(ctx, `INSERT INTO reminders (obligation_id, due_date, type, scheduled_at, next_attempt_at)
		SELECT o.id, o.due_date, event.type, event.day::timestamp AT TIME ZONE $2, now()
		FROM obligations o JOIN users u ON u.id = o.user_id
		CROSS JOIN LATERAL (VALUES
			('before_due', o.due_date - 1, o.due_date = $1::text::date + 1),
			('overdue', o.due_date + 1, o.due_date < $1::text::date)
		) AS event(type, day, ready)
		WHERE event.ready AND u.reminders_enabled AND o.archived_at IS NULL
			AND o.amount_minor > COALESCE((SELECT SUM(amount_minor) FROM payments WHERE obligation_id = o.id), 0)
		ON CONFLICT (obligation_id, due_date, type) DO NOTHING`, today, timezone)
	return err
}

// Перед отправкой снова проверяем настройки, срок и остаток.
// SKIP LOCKED позволяет двум фоновым задачам брать разные записи.
func (s *Store) ClaimReminder(ctx context.Context, today, mode string) (model.ReminderMessage, error) {
	var item model.ReminderMessage
	err := s.queries.QueryRowContext(ctx, `WITH next_reminder AS (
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
		today, mode).Scan(&item.ID, &item.Attempts, &item.Email, &item.Title, &item.DueDate, &item.Type, &item.BalanceMinor)
	return item, err
}

func (s *Store) FinishReminder(ctx context.Context, id int64, status string, delayMinutes int) error {
	_, err := s.queries.ExecContext(ctx, `UPDATE reminders SET status = $2,
		sent_at = CASE WHEN $2 = 'sent' THEN now() ELSE NULL END,
		next_attempt_at = now() + $3::int * interval '1 minute'
		WHERE id = $1 AND status = 'sending'`, id, status, delayMinutes)
	return err
}
