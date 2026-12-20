package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
	"github.com/alesya-vorobyeva/paycontrol/internal/postgres"
	"golang.org/x/crypto/bcrypt"
)

const sessionDuration = 7 * 24 * time.Hour

type Session struct {
	Token     string
	ExpiresAt time.Time
}

// Сохраняем новый аккаунт и первую сессию в одной транзакции.
func (s *Service) Register(ctx context.Context, email, password, oldToken string) (model.User, Session, error) {
	email, err := validateCredentials(email, password)
	if err != nil {
		return model.User{}, Session{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return model.User{}, Session{}, err
	}
	var account model.User
	var session Session
	err = s.store.WithTx(ctx, func(tx *postgres.Store) error {
		var saveErr error
		account, saveErr = tx.InsertUser(ctx, email, string(hash))
		if errors.Is(saveErr, postgres.ErrEmailTaken) {
			return &Error{Kind: Conflict, Message: "Этот email уже зарегистрирован. Войдите с существующим паролем"}
		}
		if saveErr != nil {
			return saveErr
		}
		session, saveErr = replaceSession(ctx, tx, account.ID, oldToken)
		return saveErr
	})
	return account, session, err
}

func (s *Service) Login(ctx context.Context, email, password, oldToken string) (model.User, Session, error) {
	email, err := validateCredentials(email, password)
	if err != nil {
		return model.User{}, Session{}, err
	}
	account, hash, err := s.store.UserByEmail(ctx, email)
	if err != nil && !errors.Is(err, postgres.ErrNotFound) {
		return account, Session{}, err
	}
	if errors.Is(err, postgres.ErrNotFound) {
		// Запасной хеш нужен, чтобы проверка занимала примерно одинаковое время для разных адресов.
		hash = "$2a$10$7q/zEmuqd/c6D1c3ZkQql.0jMkTGKI15.wuY4WCIF8z/W6BuaMvQm"
	}
	passwordErr := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	if err != nil || passwordErr != nil {
		return account, Session{}, &Error{Kind: Unauthorized, Message: "Неверный email или пароль"}
	}
	var session Session
	err = s.store.WithTx(ctx, func(tx *postgres.Store) error {
		var sessionErr error
		session, sessionErr = replaceSession(ctx, tx, account.ID, oldToken)
		return sessionErr
	})
	return account, session, err
}

func validateCredentials(email, password string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !model.ValidEmail(email) || utf8.RuneCountInString(password) < 8 || len(password) > 72 {
		return "", &Error{Kind: InvalidInput, Message: "Укажите действительный email и пароль от 8 символов до 72 байт"}
	}
	return email, nil
}

// Пользователю отдаём случайный токен. В базе храним его SHA-256.
func replaceSession(ctx context.Context, tx *postgres.Store, userID int64, oldToken string) (Session, error) {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return Session{}, err
	}
	if oldHash := hashSession(oldToken); oldHash != nil {
		if err := tx.DeleteSession(ctx, oldHash); err != nil {
			return Session{}, err
		}
	}
	hash := sha256.Sum256(token)
	session := Session{Token: base64.RawURLEncoding.EncodeToString(token), ExpiresAt: time.Now().Add(sessionDuration)}
	return session, tx.InsertSession(ctx, hash[:], userID, session.ExpiresAt)
}

func hashSession(token string) []byte {
	if len(token) != 43 {
		return nil
	}
	value, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(value) != 32 {
		return nil
	}
	hash := sha256.Sum256(value)
	return hash[:]
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if hash := hashSession(token); hash != nil {
		return s.store.DeleteSession(ctx, hash)
	}
	return nil
}

func (s *Service) SessionUser(ctx context.Context, token string) (model.User, error) {
	loginRequired := &Error{Kind: Unauthorized, Message: "Сначала войдите в аккаунт"}
	hash := hashSession(token)
	if hash == nil {
		return model.User{}, loginRequired
	}
	account, err := s.store.UserBySession(ctx, hash)
	if errors.Is(err, postgres.ErrNotFound) {
		return account, loginRequired
	}
	return account, err
}

func (s *Service) UpdateProfile(ctx context.Context, userID int64, displayName *string, enabled *bool) (model.User, error) {
	if displayName == nil && enabled == nil {
		return model.User{}, &Error{Kind: InvalidInput, Message: "Укажите имя или настройку напоминаний"}
	}
	if displayName != nil {
		name := strings.TrimSpace(*displayName)
		if !validText(name, 0, 120) {
			return model.User{}, &Error{Kind: InvalidInput, Message: "Укажите имя длиной до 120 символов"}
		}
		displayName = &name
	}
	return s.store.UpdateProfile(ctx, userID, displayName, enabled)
}
