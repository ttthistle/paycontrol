package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxAmountMinor int64 = 1_000_000_000_000

type obligation struct {
	ID           int64      `json:"id"`
	ClientID     int64      `json:"client_id"`
	ClientName   string     `json:"client_name"`
	Title        string     `json:"title"`
	AmountMinor  int64      `json:"amount_minor"`
	PaidMinor    int64      `json:"paid_minor"`
	BalanceMinor int64      `json:"balance_minor"`
	DueDate      string     `json:"due_date"`
	Currency     string     `json:"currency"`
	Status       string     `json:"status"`
	ArchivedAt   *time.Time `json:"archived_at"`
}

type obligationInput struct {
	ClientID    *int64  `json:"client_id"`
	Title       *string `json:"title"`
	AmountMinor *int64  `json:"amount_minor"`
	DueDate     *string `json:"due_date"`
	Currency    *string `json:"currency"`
}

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

const obligationFields = `id, client_id, client_name, title, amount_minor, paid_minor, balance_minor, due_date, currency, status, archived_at`

// Дата хранится как календарный день. Сегодняшний срок станет просроченным завтра.
func (a *app) today() string {
	return time.Now().In(a.cfg.location).Format(time.DateOnly)
}

func validDate(value string) bool {
	day, err := time.Parse(time.DateOnly, value)
	return err == nil && day.Year() >= 1 && day.Format(time.DateOnly) == value
}

func scanObligation(row scanner) (obligation, error) {
	var item obligation
	var due time.Time
	err := row.Scan(&item.ID, &item.ClientID, &item.ClientName, &item.Title, &item.AmountMinor, &item.PaidMinor,
		&item.BalanceMinor, &due, &item.Currency, &item.Status, &item.ArchivedAt)
	item.DueDate = due.Format(time.DateOnly)
	return item, err
}

func (a *app) getObligation(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	item, err := scanObligation(a.db.QueryRowContext(r.Context(), obligationQuery+`SELECT `+obligationFields+` FROM calculated WHERE id = $3`, account.ID, a.today(), id))
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "Обязательство не найдено")
		return
	}
	if err != nil {
		serverError(w, "чтение обязательства", err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

type filters struct {
	clientID int64
	status   string
	dueFrom  string
	dueTo    string
}

const obligationFilter = `($3::bigint = 0 OR client_id = $3)
	AND ($4::text = '' OR status = $4)
	AND (NULLIF($5::text, '') IS NULL OR due_date >= NULLIF($5::text, '')::date)
	AND (NULLIF($6::text, '') IS NULL OR due_date <= NULLIF($6::text, '')::date)`

func readFilters(w http.ResponseWriter, r *http.Request) (filters, bool) {
	query := r.URL.Query()
	result := filters{status: query.Get("status"), dueFrom: query.Get("due_from"), dueTo: query.Get("due_to")}
	if clientID := query.Get("client_id"); clientID != "" {
		id, err := strconv.ParseInt(clientID, 10, 64)
		if err != nil || id < 1 {
			fail(w, http.StatusBadRequest, "client_id должен быть положительным целым числом")
			return result, false
		}
		result.clientID = id
	}
	if result.status != "" && result.status != "paid" && result.status != "expected" && result.status != "overdue" {
		fail(w, http.StatusBadRequest, "Допустимые статусы: paid, expected и overdue")
		return result, false
	}
	if (result.dueFrom != "" && !validDate(result.dueFrom)) || (result.dueTo != "" && !validDate(result.dueTo)) ||
		(result.dueFrom != "" && result.dueTo != "" && result.dueFrom > result.dueTo) {
		fail(w, http.StatusBadRequest, "Проверьте диапазон дат due_from и due_to в формате ГГГГ-ММ-ДД")
		return result, false
	}
	return result, true
}

func (a *app) listObligations(w http.ResponseWriter, r *http.Request, account user) {
	f, ok := readFilters(w, r)
	if !ok {
		return
	}
	archived := r.URL.Query().Get("include_archived")
	if archived != "" && archived != "true" && archived != "false" {
		fail(w, http.StatusBadRequest, "include_archived должен быть true или false")
		return
	}
	rows, err := a.db.QueryContext(r.Context(), obligationQuery+`SELECT `+obligationFields+` FROM calculated
		WHERE ($7 OR archived_at IS NULL) AND `+obligationFilter+` ORDER BY due_date, id`,
		account.ID, a.today(), f.clientID, f.status, f.dueFrom, f.dueTo, archived == "true")
	if err != nil {
		serverError(w, "список обязательств", err)
		return
	}
	defer rows.Close()
	items := []obligation{}
	for rows.Next() {
		item, err := scanObligation(rows)
		if err != nil {
			serverError(w, "чтение обязательства", err)
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		serverError(w, "список обязательств", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type totals struct {
	Currency      string `json:"currency"`
	ExpectedMinor int64  `json:"expected_minor"`
	OverdueMinor  int64  `json:"overdue_minor"`
	ReceivedMinor int64  `json:"received_minor"`
}

func (a *app) dashboard(w http.ResponseWriter, r *http.Request, account user) {
	f, ok := readFilters(w, r)
	if !ok {
		return
	}
	result := totals{Currency: "RUB"}
	err := a.db.QueryRowContext(r.Context(), obligationQuery+`SELECT
		COALESCE(SUM(balance_minor) FILTER (WHERE status = 'expected'), 0)::bigint,
		COALESCE(SUM(balance_minor) FILTER (WHERE status = 'overdue'), 0)::bigint,
		COALESCE(SUM(paid_minor), 0)::bigint FROM calculated WHERE archived_at IS NULL AND `+obligationFilter,
		account.ID, a.today(), f.clientID, f.status, f.dueFrom, f.dueTo).
		Scan(&result.ExpectedMinor, &result.OverdueMinor, &result.ReceivedMinor)
	if err != nil {
		serverError(w, "сводка", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func validateObligation(w http.ResponseWriter, input *obligationInput, creating bool) bool {
	if creating && (input.ClientID == nil || input.Title == nil || input.AmountMinor == nil || input.DueDate == nil) {
		fail(w, http.StatusBadRequest, "Укажите client_id, title, amount_minor и due_date")
		return false
	}
	if input.ClientID == nil && input.Title == nil && input.AmountMinor == nil && input.DueDate == nil && input.Currency == nil {
		fail(w, http.StatusBadRequest, "Укажите хотя бы одно поле")
		return false
	}
	if input.ClientID != nil && *input.ClientID < 1 {
		fail(w, http.StatusBadRequest, "client_id должен быть положительным целым числом")
		return false
	}
	if input.Title != nil {
		*input.Title = strings.TrimSpace(*input.Title)
		if !validText(*input.Title, 1, 160) {
			fail(w, http.StatusBadRequest, "Название должно содержать от 1 до 160 символов")
			return false
		}
	}
	if input.AmountMinor != nil && !validAmount(*input.AmountMinor) {
		fail(w, http.StatusBadRequest, "Сумма должна быть от 1 до 1000000000000 копеек")
		return false
	}
	if input.DueDate != nil && !validDate(*input.DueDate) {
		fail(w, http.StatusBadRequest, "Укажите due_date в формате ГГГГ-ММ-ДД")
		return false
	}
	if input.Currency != nil && *input.Currency != "RUB" {
		fail(w, http.StatusBadRequest, "Поддерживаемая валюта: RUB")
		return false
	}
	return true
}

func validAmount(amount int64) bool {
	return amount >= 1 && amount <= maxAmountMinor
}

// Блокируем строку активного клиента до сохранения обязательства. Так его нельзя архивировать одновременно с привязкой.
func checkClient(ctx context.Context, tx *sql.Tx, userID, clientID int64) error {
	var id int64
	return tx.QueryRowContext(ctx, `SELECT id FROM clients WHERE user_id = $1 AND id = $2 AND archived_at IS NULL FOR SHARE`, userID, clientID).Scan(&id)
}

func (a *app) createObligation(w http.ResponseWriter, r *http.Request, account user) {
	var input obligationInput
	if !readJSON(w, r, &input) || !validateObligation(w, &input, true) {
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		serverError(w, "создание обязательства", err)
		return
	}
	defer tx.Rollback()
	if err := checkClient(ctx, tx, account.ID, *input.ClientID); err != nil {
		reportClientLinkError(w, err)
		return
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO obligations (user_id, client_id, title, amount_minor, due_date)
		VALUES ($1, $2, $3, $4, $5::text::date) RETURNING id`, account.ID, input.ClientID, input.Title, input.AmountMinor, input.DueDate).Scan(&id)
	if err != nil {
		serverError(w, "создание обязательства", err)
		return
	}
	a.finishObligation(w, ctx, tx, account.ID, id, http.StatusCreated)
}

func reportClientLinkError(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "Активный клиент не найден")
		return
	}
	serverError(w, "проверка клиента", err)
}

func (a *app) updateObligation(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	var input obligationInput
	if !readJSON(w, r, &input) || !validateObligation(w, &input, false) {
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		serverError(w, "изменение обязательства", err)
		return
	}
	defer tx.Rollback()
	current, ok := lockObligation(w, ctx, tx, account.ID, id)
	if !ok {
		return
	}
	if current.archived {
		fail(w, http.StatusConflict, "Обязательство в архиве")
		return
	}
	if input.ClientID != nil && *input.ClientID != current.clientID {
		if err := checkClient(ctx, tx, account.ID, *input.ClientID); err != nil {
			reportClientLinkError(w, err)
			return
		}
	}
	if input.AmountMinor != nil && *input.AmountMinor < current.paid {
		fail(w, http.StatusConflict, "Сумма обязательства меньше уже полученных оплат")
		return
	}
	_, err = tx.ExecContext(ctx, `UPDATE obligations SET client_id = COALESCE($3, client_id), title = COALESCE($4, title),
		amount_minor = COALESCE($5, amount_minor), due_date = COALESCE($6::text::date, due_date)
		WHERE user_id = $1 AND id = $2`, account.ID, id, input.ClientID, input.Title, input.AmountMinor, input.DueDate)
	if err != nil {
		serverError(w, "изменение обязательства", err)
		return
	}
	a.finishObligation(w, ctx, tx, account.ID, id, http.StatusOK)
}

func (a *app) finishObligation(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, userID, id int64, status int) {
	item, err := scanObligation(tx.QueryRowContext(ctx, obligationQuery+`SELECT `+obligationFields+` FROM calculated WHERE id = $3`, userID, a.today(), id))
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		serverError(w, "сохранение обязательства", err)
		return
	}
	writeJSON(w, status, item)
}

func (a *app) archiveObligation(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	result, err := a.db.ExecContext(r.Context(), `UPDATE obligations SET archived_at = COALESCE(archived_at, now()) WHERE user_id = $1 AND id = $2`, account.ID, id)
	if err != nil {
		serverError(w, "архивирование обязательства", err)
		return
	}
	count, err := result.RowsAffected()
	if err != nil {
		serverError(w, "архивирование обязательства", err)
		return
	}
	if count == 0 {
		fail(w, http.StatusNotFound, "Обязательство не найдено")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
