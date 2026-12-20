package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
	"github.com/jackc/pgx/v5/pgconn"
)

func (s *Store) InsertUser(ctx context.Context, email, passwordHash string) (model.User, error) {
	account := model.User{Email: email}
	err := s.queries.QueryRowContext(ctx, `INSERT INTO users (email, password_hash) VALUES ($1, $2) RETURNING id`, email, passwordHash).Scan(&account.ID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return account, ErrEmailTaken
	}
	return account, err
}

func (s *Store) UserByEmail(ctx context.Context, email string) (model.User, string, error) {
	var account model.User
	var passwordHash string
	err := s.queries.QueryRowContext(ctx, `SELECT id, email, display_name, reminders_enabled, password_hash FROM users WHERE email = $1`, email).
		Scan(&account.ID, &account.Email, &account.DisplayName, &account.RemindersEnabled, &passwordHash)
	return account, passwordHash, err
}

func (s *Store) InsertSession(ctx context.Context, hash []byte, userID int64, expiresAt time.Time) error {
	_, err := s.queries.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`, hash, userID, expiresAt)
	return err
}

func (s *Store) DeleteSession(ctx context.Context, hash []byte) error {
	_, err := s.queries.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hash)
	return err
}

func (s *Store) UserBySession(ctx context.Context, hash []byte) (model.User, error) {
	var account model.User
	err := s.queries.QueryRowContext(ctx, `SELECT u.id, u.email, u.display_name, u.reminders_enabled FROM sessions s
		JOIN users u ON u.id = s.user_id WHERE s.token_hash = $1 AND s.expires_at > now()`, hash).
		Scan(&account.ID, &account.Email, &account.DisplayName, &account.RemindersEnabled)
	return account, err
}

func (s *Store) UpdateProfile(ctx context.Context, userID int64, displayName *string, enabled *bool) (model.User, error) {
	var account model.User
	err := s.queries.QueryRowContext(ctx, `UPDATE users SET
		display_name = COALESCE($2, display_name), reminders_enabled = COALESCE($3, reminders_enabled)
		WHERE id = $1 RETURNING id, email, display_name, reminders_enabled`, userID, displayName, enabled).
		Scan(&account.ID, &account.Email, &account.DisplayName, &account.RemindersEnabled)
	return account, err
}
