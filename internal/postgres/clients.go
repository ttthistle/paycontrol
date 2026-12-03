package postgres

import (
	"context"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
)

const clientFields = `id, name, contacts, archived_at`

func scanClient(row scanner) (model.Client, error) {
	var item model.Client
	err := row.Scan(&item.ID, &item.Name, &item.Contacts, &item.ArchivedAt)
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
	return scanClient(s.queries.QueryRowContext(ctx, `INSERT INTO clients (user_id, name, contacts)
		VALUES ($1, $2, COALESCE($3, '')) RETURNING `+clientFields, userID, input.Name, input.Contacts))
}

// Если поле не передали, запрос сохраняет старое значение.
func (s *Store) UpdateClient(ctx context.Context, userID, id int64, input model.ClientInput) (model.Client, error) {
	return scanClient(s.queries.QueryRowContext(ctx, `UPDATE clients SET
		name = COALESCE($3, name), contacts = COALESCE($4, contacts),
		archived_at = CASE
			WHEN $5::boolean THEN COALESCE(archived_at, now())
			WHEN NOT $5::boolean THEN NULL
			ELSE archived_at END
		WHERE user_id = $1 AND id = $2 RETURNING `+clientFields,
		userID, id, input.Name, input.Contacts, input.Archived))
}

// Пока добавляется обязательство, этого клиента нельзя одновременно архивировать.
func (s *Store) LockActiveClient(ctx context.Context, userID, clientID int64) error {
	var id int64
	return s.queries.QueryRowContext(ctx, `SELECT id FROM clients WHERE user_id = $1 AND id = $2 AND archived_at IS NULL FOR SHARE`, userID, clientID).Scan(&id)
}
