package service

import (
	"context"
	"errors"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
	"github.com/alesya-vorobyeva/paycontrol/internal/postgres"
)

const paymentMissing = "Оплата не найдена"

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
		if !validPaymentDate(paidAt) {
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

func (s *Service) UpdatePayment(ctx context.Context, userID, id, paymentID int64, input model.PaymentUpdate) (model.Payment, error) {
	if input.AmountMinor == nil && input.PaidAt == nil {
		return model.Payment{}, &Error{Kind: InvalidInput, Message: "Укажите сумму или дату поступления"}
	}
	if input.AmountMinor != nil && !validAmount(*input.AmountMinor) {
		return model.Payment{}, &Error{Kind: InvalidInput, Message: amountError}
	}
	if input.PaidAt != nil && !validPaymentDate(input.PaidAt.UTC()) {
		return model.Payment{}, &Error{Kind: InvalidInput, Message: "Неверная дата поступления"}
	}

	var item model.Payment
	err := s.store.WithTx(ctx, func(tx *postgres.Store) error {
		// Используем ту же блокировку заказа, что и при добавлении оплаты.
		current, err := tx.LockObligation(ctx, userID, id)
		if err != nil {
			return missing(err, obligationMissing)
		}
		if current.Archived {
			return &Error{Kind: Conflict, Message: obligationArchived}
		}
		item, err = tx.GetPayment(ctx, id, paymentID)
		if err != nil {
			return missing(err, paymentMissing)
		}
		if input.AmountMinor != nil {
			otherPayments := current.PaidMinor - item.AmountMinor
			if *input.AmountMinor > current.AmountMinor-otherPayments {
				return &Error{Kind: Conflict, Message: "Общая сумма оплат превышает сумму заказа"}
			}
			item.AmountMinor = *input.AmountMinor
		}
		if input.PaidAt != nil {
			item.PaidAt = input.PaidAt.UTC().Truncate(time.Microsecond)
		}
		item, err = tx.UpdatePayment(ctx, item)
		return err
	})
	return item, err
}

func (s *Service) DeletePayment(ctx context.Context, userID, id, paymentID int64) error {
	return s.store.WithTx(ctx, func(tx *postgres.Store) error {
		// Блокировка заказа не даёт одновременно менять его архив и оплаты.
		current, err := tx.LockObligation(ctx, userID, id)
		if err != nil {
			return missing(err, obligationMissing)
		}
		if current.Archived {
			return &Error{Kind: Conflict, Message: obligationArchived}
		}
		return missing(tx.DeletePayment(ctx, id, paymentID), paymentMissing)
	})
}

func validPaymentDate(paidAt time.Time) bool {
	return paidAt.Year() >= 1 && paidAt.Year() <= 9999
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
