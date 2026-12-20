package postgres

import (
	"context"
	"errors"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrClientHasOrders = errors.New("у клиента есть заказы")

const clientFields = `id, name, contacts, phone, email, notes, archived_at`

func scanClient(row scanner) (model.Client, error) {
	var item model.Client
	err := row.Scan(&item.ID, &item.Name, &item.Contacts, &item.Phone, &item.Email, &item.Notes, &item.ArchivedAt)
	return item, err
}

// userID ограничивает запрос данными владельца аккаунта.
func (s *Store) ListClients(ctx context.Context, userID int64, includeArchived bool) ([]model.Client, error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT `+clientFields+` FROM clients
		WHERE user_id = $1 AND ($2 OR archived_at IS NULL) ORDER BY id DESC`, userID, includeArchived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.Client{}
	for rows.Next() {
		item, err := scanClient(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) GetClient(ctx context.Context, userID, id int64) (model.Client, error) {
	return scanClient(s.queries.QueryRowContext(ctx, `SELECT `+clientFields+` FROM clients WHERE user_id = $1 AND id = $2`, userID, id))
}

func (s *Store) InsertClient(ctx context.Context, userID int64, input model.ClientInput) (model.Client, error) {
	return scanClient(s.queries.QueryRowContext(ctx, `INSERT INTO clients (user_id, name, contacts, phone, email, notes)
		VALUES ($1, $2, COALESCE($3, ''), COALESCE($4, ''), COALESCE($5, ''), COALESCE($6, '')) RETURNING `+clientFields,
		userID, input.Name, input.Contacts, input.Phone, input.Email, input.Notes))
}

// Если поле не передали, запрос сохраняет старое значение.
func (s *Store) UpdateClient(ctx context.Context, userID, id int64, input model.ClientInput) (model.Client, error) {
	return scanClient(s.queries.QueryRowContext(ctx, `UPDATE clients SET
		name = COALESCE($3, name), contacts = COALESCE($4, contacts),
		phone = COALESCE($5, phone), email = COALESCE($6, email), notes = COALESCE($7, notes),
		archived_at = CASE
			WHEN $8::boolean THEN COALESCE(archived_at, now())
			WHEN NOT $8::boolean THEN NULL
			ELSE archived_at END
		WHERE user_id = $1 AND id = $2 RETURNING `+clientFields,
		userID, id, input.Name, input.Contacts, input.Phone, input.Email, input.Notes, input.Archived))
}

// Внешний ключ защищает заказы и их оплаты даже при одновременных запросах.
func (s *Store) DeleteClient(ctx context.Context, userID, id int64) error {
	var deletedID int64
	err := s.queries.QueryRowContext(ctx, `DELETE FROM clients
		WHERE user_id = $1 AND id = $2 RETURNING id`, userID, id).Scan(&deletedID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return ErrClientHasOrders
	}
	return err
}

// Пока добавляется обязательство, этого клиента нельзя одновременно архивировать.
func (s *Store) LockActiveClient(ctx context.Context, userID, clientID int64) error {
	var id int64
	return s.queries.QueryRowContext(ctx, `SELECT id FROM clients WHERE user_id = $1 AND id = $2 AND archived_at IS NULL FOR SHARE`, userID, clientID).Scan(&id)
}
