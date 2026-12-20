package service

import (
	"context"
	"strings"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
	"github.com/alesya-vorobyeva/paycontrol/internal/postgres"
)

const (
	maxAmountMinor     int64 = 1_000_000_000_000
	amountError              = "Сумма должна быть от 1 до 1000000000000 копеек"
	obligationMissing        = "Обязательство не найдено"
	obligationArchived       = "Обязательство в архиве"
)

func (s *Service) GetObligation(ctx context.Context, userID, id int64) (model.Obligation, error) {
	item, err := s.store.GetObligation(ctx, userID, id, s.today())
	return item, missing(err, obligationMissing)
}

func (s *Service) ListObligations(ctx context.Context, userID int64, f model.ObligationFilter, includeArchived bool) ([]model.Obligation, error) {
	if err := validateFilter(f); err != nil {
		return nil, err
	}
	return s.store.ListObligations(ctx, userID, s.today(), f, includeArchived)
}

func (s *Service) Dashboard(ctx context.Context, userID int64, f model.ObligationFilter) (model.Dashboard, error) {
	if err := validateFilter(f); err != nil {
		return model.Dashboard{}, err
	}
	return s.store.Dashboard(ctx, userID, s.today(), f)
}

func validateFilter(f model.ObligationFilter) error {
	if f.Status != "" && f.Status != "paid" && f.Status != "expected" && f.Status != "overdue" {
		return &Error{Kind: InvalidInput, Message: "Допустимые статусы: paid, expected и overdue"}
	}
	if (f.DueFrom != "" && !validDate(f.DueFrom)) || (f.DueTo != "" && !validDate(f.DueTo)) ||
		(f.DueFrom != "" && f.DueTo != "" && f.DueFrom > f.DueTo) {
		return &Error{Kind: InvalidInput, Message: "Проверьте диапазон дат due_from и due_to в формате ГГГГ-ММ-ДД"}
	}
	return nil
}

func (s *Service) CreateObligation(ctx context.Context, userID int64, input model.ObligationInput) (model.Obligation, error) {
	if err := validateObligation(&input, true); err != nil {
		return model.Obligation{}, err
	}
	var item model.Obligation
	err := s.store.WithTx(ctx, func(tx *postgres.Store) error {
		if err := tx.LockActiveClient(ctx, userID, *input.ClientID); err != nil {
			return missing(err, "Активный клиент не найден")
		}
		id, err := tx.InsertObligation(ctx, userID, input)
		if err != nil {
			return err
		}
		item, err = tx.GetObligation(ctx, userID, id, s.today())
		return err
	})
	return item, err
}

func (s *Service) UpdateObligation(ctx context.Context, userID, id int64, input model.ObligationInput) (model.Obligation, error) {
	if err := validateObligation(&input, false); err != nil {
		return model.Obligation{}, err
	}
	var item model.Obligation
	err := s.store.WithTx(ctx, func(tx *postgres.Store) error {
		current, err := tx.LockObligation(ctx, userID, id)
		if err != nil {
			return missing(err, obligationMissing)
		}
		if current.Archived {
			return &Error{Kind: Conflict, Message: obligationArchived}
		}
		if input.ClientID != nil && *input.ClientID != current.ClientID {
			if err := tx.LockActiveClient(ctx, userID, *input.ClientID); err != nil {
				return missing(err, "Активный клиент не найден")
			}
		}
		if input.AmountMinor != nil && *input.AmountMinor < current.PaidMinor {
			return &Error{Kind: Conflict, Message: "Сумма обязательства меньше уже полученных оплат"}
		}
		if err := tx.UpdateObligation(ctx, userID, id, input); err != nil {
			return err
		}
		item, err = tx.GetObligation(ctx, userID, id, s.today())
		return err
	})
	return item, err
}

func (s *Service) SetObligationArchived(ctx context.Context, userID, id int64, archived bool) error {
	return missing(s.store.SetObligationArchived(ctx, userID, id, archived), obligationMissing)
}

func (s *Service) DeleteObligation(ctx context.Context, userID, id int64) error {
	return missing(s.store.DeleteObligation(ctx, userID, id), obligationMissing)
}

func validDate(value string) bool {
	day, err := time.Parse(time.DateOnly, value)
	return err == nil && day.Year() >= 1 && day.Format(time.DateOnly) == value
}

func validateObligation(input *model.ObligationInput, creating bool) error {
	if creating && (input.ClientID == nil || input.Title == nil || input.AmountMinor == nil || input.DueDate == nil) {
		return &Error{Kind: InvalidInput, Message: "Укажите client_id, title, amount_minor и due_date"}
	}
	if input.ClientID == nil && input.Title == nil && input.AmountMinor == nil && input.DueDate == nil && input.Currency == nil && input.Notes == nil {
		return &Error{Kind: InvalidInput, Message: "Укажите хотя бы одно поле"}
	}
	if input.ClientID != nil && *input.ClientID < 1 {
		return &Error{Kind: InvalidInput, Message: "client_id должен быть положительным целым числом"}
	}
	if input.Title != nil {
		title := strings.TrimSpace(*input.Title)
		if !validText(title, 1, 160) {
			return &Error{Kind: InvalidInput, Message: "Название должно содержать от 1 до 160 символов"}
		}
		input.Title = &title
	}
	if input.AmountMinor != nil && !validAmount(*input.AmountMinor) {
		return &Error{Kind: InvalidInput, Message: amountError}
	}
	if input.DueDate != nil && !validDate(*input.DueDate) {
		return &Error{Kind: InvalidInput, Message: "Укажите due_date в формате ГГГГ-ММ-ДД"}
	}
	if input.Currency != nil && *input.Currency != "RUB" {
		return &Error{Kind: InvalidInput, Message: "Поддерживаемая валюта: RUB"}
	}
	return validateNotes(input.Notes)
}

func validAmount(amount int64) bool {
	return amount >= 1 && amount <= maxAmountMinor
}
