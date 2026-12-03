package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const sessionDuration = 7 * 24 * time.Hour

type user struct {
	ID               int64  `json:"id"`
	Email            string `json:"email"`
	RemindersEnabled bool   `json:"reminders_enabled"`
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// В течение минуты разрешаем до 10 попыток входа с одного IP.
// Общий лимит также сдерживает нагрузку, если попытки идут с разных адресов.
type attemptLimiter struct {
	mu          sync.Mutex
	windowStart time.Time
	counts      map[string]int
	total       int
}

func (l *attemptLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.windowStart) >= time.Minute {
		clear(l.counts)
		l.total = 0
		l.windowStart = now
	}
	if l.total >= 120 || l.counts[key] >= 10 {
		return false
	}
	l.total++
	l.counts[key]++
	return true
}

func (a *app) readCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	var input credentials
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if !a.limit.allow(ip, time.Now()) {
		w.Header().Set("Retry-After", "60")
		fail(w, http.StatusTooManyRequests, "Слишком много попыток. Подождите минуту")
		return input, false
	}
	if !readJSON(w, r, &input) {
		return input, false
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	if !validEmail(input.Email) || utf8.RuneCountInString(input.Password) < 8 || len(input.Password) > 72 {
		fail(w, http.StatusBadRequest, "Укажите действительный email и пароль от 8 символов до 72 байт")
		return input, false
	}
	return input, true
}

// Регистрация и создание первой сессии проходят в одной транзакции.
func (a *app) register(w http.ResponseWriter, r *http.Request) {
	input, ok := a.readCredentials(w, r)
	if !ok {
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		serverError(w, "хеширование пароля", err)
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, "регистрация", err)
		return
	}
	defer tx.Rollback()
	account := user{Email: input.Email}
	err = tx.QueryRowContext(r.Context(), `INSERT INTO users (email, password_hash) VALUES ($1, $2) RETURNING id`, input.Email, string(hash)).Scan(&account.ID)
	if isUniqueError(err) {
		fail(w, http.StatusConflict, "Этот email уже зарегистрирован")
		return
	}
	if err != nil {
		serverError(w, "регистрация", err)
		return
	}
	cookie, err := a.replaceSession(r, tx, account.ID)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		serverError(w, "создание сессии", err)
		return
	}
	http.SetCookie(w, cookie)
	writeJSON(w, http.StatusCreated, account)
}

func (a *app) login(w http.ResponseWriter, r *http.Request) {
	input, ok := a.readCredentials(w, r)
	if !ok {
		return
	}
	var account user
	var hash string
	err := a.db.QueryRowContext(r.Context(), `SELECT id, email, reminders_enabled, password_hash FROM users WHERE email = $1`, input.Email).
		Scan(&account.ID, &account.Email, &account.RemindersEnabled, &hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		serverError(w, "вход", err)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		// Проверка запасного хеша занимает примерно столько же времени, сколько проверка настоящего.
		hash = "$2a$10$7q/zEmuqd/c6D1c3ZkQql.0jMkTGKI15.wuY4WCIF8z/W6BuaMvQm"
	}
	passwordErr := bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.Password))
	if err != nil || passwordErr != nil {
		fail(w, http.StatusUnauthorized, "Неверный email или пароль")
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, "создание сессии", err)
		return
	}
	defer tx.Rollback()
	cookie, err := a.replaceSession(r, tx, account.ID)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		serverError(w, "создание сессии", err)
		return
	}
	http.SetCookie(w, cookie)
	writeJSON(w, http.StatusOK, account)
}

// В браузере хранится случайный токен, а в БД остаётся только его SHA-256.
func (a *app) replaceSession(r *http.Request, tx *sql.Tx, userID int64) (*http.Cookie, error) {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return nil, err
	}
	if oldHash := a.sessionHash(r); oldHash != nil {
		if _, err := tx.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_hash = $1`, oldHash); err != nil {
			return nil, err
		}
	}
	hash := sha256.Sum256(token)
	expires := time.Now().Add(sessionDuration)
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`, hash[:], userID, expires); err != nil {
		return nil, err
	}
	cookie := a.sessionCookie(base64.RawURLEncoding.EncodeToString(token))
	cookie.Expires = expires
	return cookie, nil
}

func (a *app) sessionCookie(value string) *http.Cookie {
	name := "paycontrol_session"
	if a.cfg.secureCookies {
		name = "__Host-paycontrol_session"
	}
	return &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: a.cfg.secureCookies, SameSite: http.SameSiteLaxMode}
}

func (a *app) sessionHash(r *http.Request) []byte {
	cookie, err := r.Cookie(a.sessionCookie("").Name)
	if err != nil || len(cookie.Value) != 43 {
		return nil
	}
	token, err := base64.RawURLEncoding.Strict().DecodeString(cookie.Value)
	if err != nil || len(token) != 32 {
		return nil
	}
	hash := sha256.Sum256(token)
	return hash[:]
}

func (a *app) logout(w http.ResponseWriter, r *http.Request) {
	if hash := a.sessionHash(r); hash != nil {
		if _, err := a.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_hash = $1`, hash); err != nil {
			serverError(w, "выход", err)
			return
		}
	}
	cookie := a.sessionCookie("")
	cookie.MaxAge = -1
	cookie.Expires = time.Unix(1, 0)
	http.SetCookie(w, cookie)
	w.WriteHeader(http.StatusNoContent)
}

// Обработчики закрытых маршрутов получают владельца из сессии, а не из JSON.
func (a *app) private(next func(http.ResponseWriter, *http.Request, user)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hash := a.sessionHash(r)
		if hash == nil {
			fail(w, http.StatusUnauthorized, "Сначала войдите в аккаунт")
			return
		}
		account, err := a.sessionUser(r.Context(), hash)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, http.StatusUnauthorized, "Сначала войдите в аккаунт")
			return
		}
		if err != nil {
			serverError(w, "проверка сессии", err)
			return
		}
		next(w, r, account)
	}
}

func (a *app) sessionUser(ctx context.Context, hash []byte) (user, error) {
	var account user
	err := a.db.QueryRowContext(ctx, `SELECT u.id, u.email, u.reminders_enabled FROM sessions s
		JOIN users u ON u.id = s.user_id WHERE s.token_hash = $1 AND s.expires_at > now()`, hash).
		Scan(&account.ID, &account.Email, &account.RemindersEnabled)
	return account, err
}

func (a *app) me(w http.ResponseWriter, r *http.Request, account user) {
	writeJSON(w, http.StatusOK, account)
}

func (a *app) updateMe(w http.ResponseWriter, r *http.Request, account user) {
	var input struct {
		RemindersEnabled *bool `json:"reminders_enabled"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if input.RemindersEnabled == nil {
		fail(w, http.StatusBadRequest, "Укажите reminders_enabled")
		return
	}
	err := a.db.QueryRowContext(r.Context(), `UPDATE users SET reminders_enabled = $1 WHERE id = $2 RETURNING reminders_enabled`, *input.RemindersEnabled, account.ID).
		Scan(&account.RemindersEnabled)
	if err != nil {
		serverError(w, "настройка напоминаний", err)
		return
	}
	writeJSON(w, http.StatusOK, account)
}
