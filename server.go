package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

type app struct {
	db    *sql.DB
	cfg   config
	limit attemptLimiter
}

func newApp(db *sql.DB, cfg config) *app {
	return &app{db: db, cfg: cfg, limit: attemptLimiter{counts: make(map[string]int)}}
}

// Маршруты REST API. Если нужен вход, перед обработчиком стоит a.private.
func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.about)
	mux.HandleFunc("GET /health", a.health)
	mux.HandleFunc("POST /api/auth/register", a.register)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	mux.HandleFunc("GET /api/me", a.private(a.me))
	mux.HandleFunc("PATCH /api/me", a.private(a.updateMe))
	mux.HandleFunc("GET /api/clients", a.private(a.listClients))
	mux.HandleFunc("POST /api/clients", a.private(a.createClient))
	mux.HandleFunc("GET /api/clients/{id}", a.private(a.getClient))
	mux.HandleFunc("PATCH /api/clients/{id}", a.private(a.updateClient))
	mux.HandleFunc("GET /api/obligations", a.private(a.listObligations))
	mux.HandleFunc("POST /api/obligations", a.private(a.createObligation))
	mux.HandleFunc("GET /api/obligations/{id}", a.private(a.getObligation))
	mux.HandleFunc("PATCH /api/obligations/{id}", a.private(a.updateObligation))
	mux.HandleFunc("DELETE /api/obligations/{id}", a.private(a.archiveObligation))
	mux.HandleFunc("GET /api/obligations/{id}/payments", a.private(a.listPayments))
	mux.HandleFunc("POST /api/obligations/{id}/payments", a.private(a.createPayment))
	mux.HandleFunc("GET /api/dashboard", a.private(a.dashboard))
	mux.HandleFunc("GET /api/reminders", a.private(a.listReminders))

	// Браузер не может добавить этот заголовок через обычную HTML-форму.
	// Для запросов с другой страницы Go также проверит источник запроса.
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fail(w, http.StatusForbidden, "Источник запроса не разрешён")
	}))
	protected := csrf.Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions && r.Header.Get("X-CSRF-Protection") != "1" {
			fail(w, http.StatusForbidden, "Нужен заголовок X-CSRF-Protection: 1")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		protected.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *app) about(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"service": "PayControl API", "health": "/health"})
}

func (a *app) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.db.PingContext(ctx); err != nil {
		fail(w, http.StatusServiceUnavailable, "База данных недоступна")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// Ограничиваем размер JSON и отклоняем опечатки в названиях полей.
func readJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	err := decoder.Decode(target)
	if err == nil && decoder.Decode(new(json.RawMessage)) == io.EOF {
		return true
	}
	fail(w, http.StatusBadRequest, "Проверьте JSON, типы и названия полей")
	return false
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("ошибка записи HTTP-ответа: %T", err)
	}
}

func fail(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func serverError(w http.ResponseWriter, operation string, err error) {
	// Пишем название операции и код ошибки. Значения полей запроса в лог не попадают.
	log.Printf("%s: %s", operation, dbErrorCode(err))
	fail(w, http.StatusInternalServerError, "Внутренняя ошибка сервера")
}

func dbErrorCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return "SQLSTATE " + pgErr.Code
	}
	return fmt.Sprintf("%T", err)
}

func isUniqueError(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func readID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		fail(w, http.StatusBadRequest, "ID должен быть положительным целым числом")
		return 0, false
	}
	return id, true
}

// Scan есть и у *sql.Row, и у *sql.Rows, поэтому для обоих подходит одна функция чтения полей.
type scanner interface {
	Scan(...any) error
}
