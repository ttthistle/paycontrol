package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

type client struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Contacts   string     `json:"contacts"`
	ArchivedAt *time.Time `json:"archived_at"`
}

type clientInput struct {
	Name     *string `json:"name"`
	Contacts *string `json:"contacts"`
	Archived *bool   `json:"archived"`
}

const clientFields = `id, name, contacts, archived_at`

func scanClient(row scanner) (client, error) {
	var item client
	err := row.Scan(&item.ID, &item.Name, &item.Contacts, &item.ArchivedAt)
	return item, err
}

// Во всех запросах к клиентам указываем ID владельца из сессии.
func (a *app) listClients(w http.ResponseWriter, r *http.Request, account user) {
	archived := r.URL.Query().Get("include_archived")
	if archived != "" && archived != "true" && archived != "false" {
		fail(w, http.StatusBadRequest, "include_archived должен быть true или false")
		return
	}
	rows, err := a.db.QueryContext(r.Context(), `SELECT `+clientFields+` FROM clients
		WHERE user_id = $1 AND ($2 OR archived_at IS NULL) ORDER BY id DESC`, account.ID, archived == "true")
	if err != nil {
		serverError(w, "список клиентов", err)
		return
	}
	defer rows.Close()
	items := []client{}
	for rows.Next() {
		item, err := scanClient(rows)
		if err != nil {
			serverError(w, "чтение клиента", err)
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		serverError(w, "список клиентов", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *app) getClient(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	item, err := scanClient(a.db.QueryRowContext(r.Context(), `SELECT `+clientFields+` FROM clients WHERE user_id = $1 AND id = $2`, account.ID, id))
	respondClient(w, http.StatusOK, item, err)
}

func (a *app) createClient(w http.ResponseWriter, r *http.Request, account user) {
	var input clientInput
	if !readJSON(w, r, &input) || !validateClient(w, &input, true) {
		return
	}
	item, err := scanClient(a.db.QueryRowContext(r.Context(), `INSERT INTO clients (user_id, name, contacts)
		VALUES ($1, $2, COALESCE($3, '')) RETURNING `+clientFields, account.ID, input.Name, input.Contacts))
	respondClient(w, http.StatusCreated, item, err)
}

func (a *app) updateClient(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	var input clientInput
	if !readJSON(w, r, &input) || !validateClient(w, &input, false) {
		return
	}
	// PATCH меняет только переданные поля. Архив хранит историю оплат клиента.
	item, err := scanClient(a.db.QueryRowContext(r.Context(), `UPDATE clients SET
		name = COALESCE($3, name), contacts = COALESCE($4, contacts),
		archived_at = CASE
			WHEN $5::boolean THEN COALESCE(archived_at, now())
			WHEN NOT $5::boolean THEN NULL
			ELSE archived_at END
		WHERE user_id = $1 AND id = $2 RETURNING `+clientFields,
		account.ID, id, input.Name, input.Contacts, input.Archived))
	respondClient(w, http.StatusOK, item, err)
}

func validateClient(w http.ResponseWriter, input *clientInput, creating bool) bool {
	if creating && (input.Name == nil || input.Archived != nil) {
		fail(w, http.StatusBadRequest, "При создании укажите name и при необходимости contacts")
		return false
	}
	if input.Name == nil && input.Contacts == nil && input.Archived == nil {
		fail(w, http.StatusBadRequest, "Укажите хотя бы одно поле")
		return false
	}
	if input.Name != nil {
		*input.Name = strings.TrimSpace(*input.Name)
		if !validText(*input.Name, 1, 120) {
			fail(w, http.StatusBadRequest, "Имя клиента должно содержать от 1 до 120 символов")
			return false
		}
	}
	if input.Contacts != nil {
		*input.Contacts = strings.TrimSpace(*input.Contacts)
		if !validText(*input.Contacts, 0, 500) {
			fail(w, http.StatusBadRequest, "Укажите до 500 символов в поле contacts")
			return false
		}
	}
	return true
}

func validText(s string, min, max int) bool {
	length := utf8.RuneCountInString(s)
	return length >= min && length <= max && !strings.ContainsRune(s, 0)
}

func respondClient(w http.ResponseWriter, status int, item client, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "Клиент не найден")
		return
	}
	if err != nil {
		serverError(w, "операция с клиентом", err)
		return
	}
	writeJSON(w, status, item)
}
