package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/service"
)

type Handler struct {
	service       *service.Service
	secureCookies bool
	limit         attemptLimiter
}

func New(svc *service.Service, secureCookies bool) *Handler {
	return &Handler{service: svc, secureCookies: secureCookies, limit: attemptLimiter{counts: make(map[string]int)}}
}

// Маршруты REST API. Если нужен вход, перед обработчиком стоит a.private.
func (a *Handler) Routes() http.Handler {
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
	mux.HandleFunc("DELETE /api/clients/{id}", a.private(a.deleteClient))
	mux.HandleFunc("GET /api/obligations", a.private(a.listObligations))
	mux.HandleFunc("POST /api/obligations", a.private(a.createObligation))
	mux.HandleFunc("GET /api/obligations/{id}", a.private(a.getObligation))
	mux.HandleFunc("PATCH /api/obligations/{id}", a.private(a.updateObligation))
	mux.HandleFunc("DELETE /api/obligations/{id}", a.private(a.archiveObligation))
	mux.HandleFunc("POST /api/obligations/{id}/restore", a.private(a.restoreObligation))
	mux.HandleFunc("DELETE /api/obligations/{id}/permanent", a.private(a.deleteObligation))
	mux.HandleFunc("GET /api/obligations/{id}/payments", a.private(a.listPayments))
	mux.HandleFunc("POST /api/obligations/{id}/payments", a.private(a.createPayment))
	mux.HandleFunc("PATCH /api/obligations/{id}/payments/{payment_id}", a.private(a.updatePayment))
	mux.HandleFunc("DELETE /api/obligations/{id}/payments/{payment_id}", a.private(a.deletePayment))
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

func (a *Handler) about(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"service": "PayControl API", "health": "/health"})
}

func (a *Handler) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.service.Ping(ctx); err != nil {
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

// Обработчики передают ошибки сервисного слоя сюда, чтобы ответы имели одинаковый формат.
func respond(w http.ResponseWriter, status int, data any, err error) {
	if err != nil {
		respondError(w, err)
		return
	}
	writeJSON(w, status, data)
}

func respondError(w http.ResponseWriter, err error) {
	var problem *service.Error
	if errors.As(err, &problem) {
		switch problem.Kind {
		case service.InvalidInput:
			fail(w, http.StatusBadRequest, problem.Message)
			return
		case service.Unauthorized:
			fail(w, http.StatusUnauthorized, problem.Message)
			return
		case service.NotFound:
			fail(w, http.StatusNotFound, problem.Message)
			return
		case service.Conflict:
			fail(w, http.StatusConflict, problem.Message)
			return
		}
	}
	// В журнал пишем только тип ошибки.
	log.Printf("ошибка HTTP API: %T", err)
	fail(w, http.StatusInternalServerError, "Внутренняя ошибка сервера")
}

func readID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return readPathID(w, r, "id")
}

func readPathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id < 1 {
		fail(w, http.StatusBadRequest, "ID должен быть положительным целым числом")
		return 0, false
	}
	return id, true
}

func readIncludeArchived(w http.ResponseWriter, r *http.Request) (bool, bool) {
	value := r.URL.Query().Get("include_archived")
	if value != "" && value != "true" && value != "false" {
		fail(w, http.StatusBadRequest, "include_archived должен быть true или false")
		return false, false
	}
	return value == "true", true
}
