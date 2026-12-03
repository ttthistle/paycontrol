package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"
)

type payment struct {
	ID           int64     `json:"id"`
	ObligationID int64     `json:"obligation_id"`
	AmountMinor  int64     `json:"amount_minor"`
	PaidAt       time.Time `json:"paid_at"`
}

type paymentInput struct {
	AmountMinor int64      `json:"amount_minor"`
	PaidAt      *time.Time `json:"paid_at"`
}

const paymentFields = `id, obligation_id, amount_minor, paid_at`

func scanPayment(row scanner) (payment, error) {
	var item payment
	err := row.Scan(&item.ID, &item.ObligationID, &item.AmountMinor, &item.PaidAt)
	item.PaidAt = item.PaidAt.UTC()
	return item, err
}

func (a *app) listPayments(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	var exists bool
	err := a.db.QueryRowContext(r.Context(), `SELECT EXISTS (SELECT 1 FROM obligations WHERE user_id = $1 AND id = $2)`, account.ID, id).Scan(&exists)
	if err != nil {
		serverError(w, "проверка обязательства", err)
		return
	}
	if !exists {
		fail(w, http.StatusNotFound, "Обязательство не найдено")
		return
	}
	rows, err := a.db.QueryContext(r.Context(), `SELECT `+paymentFields+` FROM payments WHERE obligation_id = $1 ORDER BY paid_at, id`, id)
	if err != nil {
		serverError(w, "список оплат", err)
		return
	}
	defer rows.Close()
	items := []payment{}
	for rows.Next() {
		item, err := scanPayment(rows)
		if err != nil {
			serverError(w, "чтение оплаты", err)
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		serverError(w, "список оплат", err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type lockedObligation struct {
	clientID int64
	amount   int64
	paid     int64
	archived bool
}

// Оплата и изменение суммы берут одну блокировку. После ожидания заново читаем все оплаты.
func lockObligation(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, userID, id int64) (lockedObligation, bool) {
	var item lockedObligation
	err := tx.QueryRowContext(ctx, `SELECT client_id, amount_minor, archived_at IS NOT NULL FROM obligations
		WHERE user_id = $1 AND id = $2 FOR UPDATE`, userID, id).Scan(&item.clientID, &item.amount, &item.archived)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, http.StatusNotFound, "Обязательство не найдено")
		return item, false
	}
	if err == nil {
		err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_minor), 0)::bigint FROM payments WHERE obligation_id = $1`, id).Scan(&item.paid)
	}
	if err != nil {
		serverError(w, "проверка обязательства", err)
		return item, false
	}
	return item, true
}

func (a *app) createPayment(w http.ResponseWriter, r *http.Request, account user) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	var input paymentInput
	if !readJSON(w, r, &input) {
		return
	}
	if !validAmount(input.AmountMinor) {
		fail(w, http.StatusBadRequest, "Сумма должна быть от 1 до 1000000000000 копеек")
		return
	}
	paidAt := time.Now().UTC()
	if input.PaidAt != nil {
		paidAt = input.PaidAt.UTC()
		if paidAt.Year() < 1 || paidAt.Year() > 9999 {
			fail(w, http.StatusBadRequest, "Неверная дата поступления")
			return
		}
	}
	paidAt = paidAt.Truncate(time.Microsecond)
	key := r.Header.Get("Idempotency-Key")
	if !validPaymentKey(key) {
		fail(w, http.StatusBadRequest, "Idempotency-Key: до 100 символов, латинские буквы, цифры, точка, дефис или подчёркивание")
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		serverError(w, "сохранение оплаты", err)
		return
	}
	defer tx.Rollback()
	current, ok := lockObligation(w, ctx, tx, account.ID, id)
	if !ok {
		return
	}
	if key != "" {
		item, err := scanPayment(tx.QueryRowContext(ctx, `SELECT `+paymentFields+` FROM payments WHERE obligation_id = $1 AND idempotency_key = $2`, id, key))
		if err == nil {
			if item.AmountMinor != input.AmountMinor || (input.PaidAt != nil && !item.PaidAt.Equal(paidAt)) {
				fail(w, http.StatusConflict, "Этот ключ уже используется для другого платежа")
				return
			}
			writeJSON(w, http.StatusOK, item)
			return
		}
		if !errors.Is(err, sql.ErrNoRows) {
			serverError(w, "поиск повторной оплаты", err)
			return
		}
	}
	if current.archived {
		fail(w, http.StatusConflict, "Обязательство в архиве")
		return
	}
	if input.AmountMinor > current.amount-current.paid {
		fail(w, http.StatusConflict, "Оплата превышает остаток")
		return
	}
	item, err := scanPayment(tx.QueryRowContext(ctx, `INSERT INTO payments (obligation_id, amount_minor, paid_at, idempotency_key)
		VALUES ($1, $2, $3, NULLIF($4, '')) RETURNING `+paymentFields, id, input.AmountMinor, paidAt, key))
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		serverError(w, "сохранение оплаты", err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func validPaymentKey(key string) bool {
	if len(key) > 100 {
		return false
	}
	for _, char := range key {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '.' || char == '_' || char == '-' {
			continue
		}
		return false
	}
	return true
}
