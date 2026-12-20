package postgres

import (
	"context"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
)

const paymentFields = `id, obligation_id, amount_minor, paid_at`

func scanPayment(row scanner) (model.Payment, error) {
	var item model.Payment
	err := row.Scan(&item.ID, &item.ObligationID, &item.AmountMinor, &item.PaidAt)
	item.PaidAt = item.PaidAt.UTC()
	return item, err
}

func (s *Store) ListPayments(ctx context.Context, userID, id int64) ([]model.Payment, error) {
	var exists bool
	if err := s.queries.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM obligations WHERE user_id = $1 AND id = $2)`, userID, id).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := s.queries.QueryContext(ctx, `SELECT `+paymentFields+` FROM payments WHERE obligation_id = $1 ORDER BY paid_at, id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.Payment{}
	for rows.Next() {
		item, err := scanPayment(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) PaymentByKey(ctx context.Context, obligationID int64, key string) (model.Payment, error) {
	return scanPayment(s.queries.QueryRowContext(ctx, `SELECT `+paymentFields+` FROM payments WHERE obligation_id = $1 AND idempotency_key = $2`, obligationID, key))
}

func (s *Store) InsertPayment(ctx context.Context, obligationID, amount int64, paidAt time.Time, key string) (model.Payment, error) {
	return scanPayment(s.queries.QueryRowContext(ctx, `INSERT INTO payments (obligation_id, amount_minor, paid_at, idempotency_key)
		VALUES ($1, $2, $3, NULLIF($4, '')) RETURNING `+paymentFields, obligationID, amount, paidAt, key))
}

func (s *Store) GetPayment(ctx context.Context, obligationID, paymentID int64) (model.Payment, error) {
	return scanPayment(s.queries.QueryRowContext(ctx, `SELECT `+paymentFields+` FROM payments
		WHERE obligation_id = $1 AND id = $2`, obligationID, paymentID))
}

func (s *Store) UpdatePayment(ctx context.Context, item model.Payment) (model.Payment, error) {
	return scanPayment(s.queries.QueryRowContext(ctx, `UPDATE payments SET amount_minor = $3, paid_at = $4
		WHERE obligation_id = $1 AND id = $2 RETURNING `+paymentFields, item.ObligationID, item.ID, item.AmountMinor, item.PaidAt))
}

func (s *Store) DeletePayment(ctx context.Context, obligationID, paymentID int64) error {
	var deletedID int64
	return s.queries.QueryRowContext(ctx, `DELETE FROM payments
		WHERE obligation_id = $1 AND id = $2 RETURNING id`, obligationID, paymentID).Scan(&deletedID)
}
