package postgres

import (
	"context"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
)

// Сначала считаем поступления, затем остаток и статус. Список и панель используют один расчёт.
const obligationQuery = `WITH amounts AS (
	SELECT o.*, c.name AS client_name,
		COALESCE((SELECT SUM(p.amount_minor) FROM payments p WHERE p.obligation_id = o.id), 0)::bigint AS paid_minor
	FROM obligations o JOIN clients c ON c.user_id = o.user_id AND c.id = o.client_id
	WHERE o.user_id = $1
), calculated AS (
	SELECT *, amount_minor - paid_minor AS balance_minor,
		CASE WHEN paid_minor = amount_minor THEN 'paid'
			 WHEN due_date < $2::text::date THEN 'overdue'
			 ELSE 'expected' END AS status
	FROM amounts
) `

const obligationFields = `id, client_id, client_name, title, notes, amount_minor, paid_minor, balance_minor, due_date, currency, status, archived_at`

const obligationFilter = `($3::bigint = 0 OR client_id = $3)
	AND ($4::text = '' OR status = $4)
	AND (NULLIF($5::text, '') IS NULL OR due_date >= NULLIF($5::text, '')::date)
	AND (NULLIF($6::text, '') IS NULL OR due_date <= NULLIF($6::text, '')::date)`

func scanObligation(row scanner) (model.Obligation, error) {
	var item model.Obligation
	var due time.Time
	err := row.Scan(&item.ID, &item.ClientID, &item.ClientName, &item.Title, &item.Notes, &item.AmountMinor, &item.PaidMinor,
		&item.BalanceMinor, &due, &item.Currency, &item.Status, &item.ArchivedAt)
	item.DueDate = due.Format(time.DateOnly)
	return item, err
}

func (s *Store) GetObligation(ctx context.Context, userID, id int64, today string) (model.Obligation, error) {
	return scanObligation(s.queries.QueryRowContext(ctx, obligationQuery+`SELECT `+obligationFields+` FROM calculated WHERE id = $3`, userID, today, id))
}

func (s *Store) ListObligations(ctx context.Context, userID int64, today string, f model.ObligationFilter, includeArchived bool) ([]model.Obligation, error) {
	rows, err := s.queries.QueryContext(ctx, obligationQuery+`SELECT `+obligationFields+` FROM calculated
		WHERE ($7 OR archived_at IS NULL) AND `+obligationFilter+` ORDER BY due_date, id`,
		userID, today, f.ClientID, f.Status, f.DueFrom, f.DueTo, includeArchived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.Obligation{}
	for rows.Next() {
		item, err := scanObligation(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) Dashboard(ctx context.Context, userID int64, today string, f model.ObligationFilter) (model.Dashboard, error) {
	result := model.Dashboard{Currency: "RUB"}
	err := s.queries.QueryRowContext(ctx, obligationQuery+`SELECT
		COALESCE(SUM(balance_minor) FILTER (WHERE status = 'expected'), 0)::bigint,
		COALESCE(SUM(balance_minor) FILTER (WHERE status = 'overdue'), 0)::bigint,
		COALESCE(SUM(paid_minor), 0)::bigint FROM calculated WHERE archived_at IS NULL AND `+obligationFilter,
		userID, today, f.ClientID, f.Status, f.DueFrom, f.DueTo).
		Scan(&result.ExpectedMinor, &result.OverdueMinor, &result.ReceivedMinor)
	return result, err
}

func (s *Store) InsertObligation(ctx context.Context, userID int64, input model.ObligationInput) (int64, error) {
	var id int64
	err := s.queries.QueryRowContext(ctx, `INSERT INTO obligations (user_id, client_id, title, amount_minor, due_date, notes)
		VALUES ($1, $2, $3, $4, $5::text::date, COALESCE($6, '')) RETURNING id`,
		userID, input.ClientID, input.Title, input.AmountMinor, input.DueDate, input.Notes).Scan(&id)
	return id, err
}

func (s *Store) UpdateObligation(ctx context.Context, userID, id int64, input model.ObligationInput) error {
	_, err := s.queries.ExecContext(ctx, `UPDATE obligations SET client_id = COALESCE($3, client_id), title = COALESCE($4, title),
		amount_minor = COALESCE($5, amount_minor), due_date = COALESCE($6::text::date, due_date), notes = COALESCE($7, notes)
		WHERE user_id = $1 AND id = $2`, userID, id, input.ClientID, input.Title, input.AmountMinor, input.DueDate, input.Notes)
	return err
}

func (s *Store) SetObligationArchived(ctx context.Context, userID, id int64, archived bool) error {
	var savedID int64
	// Архив меняет только отметку заказа. Оплаты остаются привязанными к нему.
	return s.queries.QueryRowContext(ctx, `UPDATE obligations
		SET archived_at = CASE WHEN $3::boolean THEN COALESCE(archived_at, now()) ELSE NULL END
		WHERE user_id = $1 AND id = $2 RETURNING id`, userID, id, archived).Scan(&savedID)
}

func (s *Store) DeleteObligation(ctx context.Context, userID, id int64) error {
	var deletedID int64
	return s.queries.QueryRowContext(ctx, `DELETE FROM obligations
		WHERE user_id = $1 AND id = $2 RETURNING id`, userID, id).Scan(&deletedID)
}

type LockedObligation struct {
	ClientID    int64
	AmountMinor int64
	PaidMinor   int64
	Archived    bool
}

// Оплата и изменение суммы берут одну блокировку. После ожидания снова читаем сумму оплат.
func (s *Store) LockObligation(ctx context.Context, userID, id int64) (LockedObligation, error) {
	var item LockedObligation
	err := s.queries.QueryRowContext(ctx, `SELECT client_id, amount_minor, archived_at IS NOT NULL FROM obligations
		WHERE user_id = $1 AND id = $2 FOR UPDATE`, userID, id).Scan(&item.ClientID, &item.AmountMinor, &item.Archived)
	if err != nil {
		return item, err
	}
	err = s.queries.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_minor), 0)::bigint FROM payments WHERE obligation_id = $1`, id).Scan(&item.PaidMinor)
	return item, err
}
