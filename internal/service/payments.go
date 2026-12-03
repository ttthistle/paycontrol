package service

import (
	"context"
	"errors"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
	"github.com/alesya-vorobyeva/paycontrol/internal/postgres"
)

func (s *Service) ListPayments(ctx context.Context, userID, id int64) ([]model.Payment, error) {
	items, err := s.store.ListPayments(ctx, userID, id)
	return items, missing(err, obligationMissing)
}

// Сохранение и проверка остатка проходят в одной транзакции.
// Второе значение сообщает, была ли оплата уже записана с этим ключом.
func (s *Service) CreatePayment(ctx context.Context, userID, id int64, key string, input model.PaymentInput) (model.Payment, bool, error) {
	if !validAmount(input.AmountMinor) {
		return model.Payment{}, false, &Error{Kind: InvalidInput, Message: amountError}
	}
	paidAt := time.Now().UTC()
	if input.PaidAt != nil {
		paidAt = input.PaidAt.UTC()
		if paidAt.Year() < 1 || paidAt.Year() > 9999 {
			return model.Payment{}, false, &Error{Kind: InvalidInput, Message: "Неверная дата поступления"}
		}
	}
	paidAt = paidAt.Truncate(time.Microsecond)
	if !validPaymentKey(key) {
		return model.Payment{}, false, &Error{Kind: InvalidInput, Message: "Idempotency-Key: до 100 символов, латинские буквы, цифры, точка, дефис или подчёркивание"}
	}

	var item model.Payment
	replayed := false
	err := s.store.WithTx(ctx, func(tx *postgres.Store) error {
		current, err := tx.LockObligation(ctx, userID, id)
		if err != nil {
			return missing(err, obligationMissing)
		}
		// При повторе запроса возвращаем уже записанную оплату с тем же ключом.
		if key != "" {
			item, err = tx.PaymentByKey(ctx, id, key)
			if err == nil {
				if item.AmountMinor != input.AmountMinor || (input.PaidAt != nil && !item.PaidAt.Equal(paidAt)) {
					return &Error{Kind: Conflict, Message: "Этот ключ уже используется для другого платежа"}
				}
				replayed = true
				return nil
			}
			if !errors.Is(err, postgres.ErrNotFound) {
				return err
			}
		}
		if current.Archived {
			return &Error{Kind: Conflict, Message: obligationArchived}
		}
		if input.AmountMinor > current.AmountMinor-current.PaidMinor {
			return &Error{Kind: Conflict, Message: "Оплата превышает остаток"}
		}
		item, err = tx.InsertPayment(ctx, id, input.AmountMinor, paidAt, key)
		return err
	})
	return item, replayed, err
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
