package service

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
	"github.com/alesya-vorobyeva/paycontrol/internal/postgres"
)

func (s *Service) ListClients(ctx context.Context, userID int64, includeArchived bool) ([]model.Client, error) {
	return s.store.ListClients(ctx, userID, includeArchived)
}

func (s *Service) GetClient(ctx context.Context, userID, id int64) (model.Client, error) {
	item, err := s.store.GetClient(ctx, userID, id)
	return item, missing(err, "Клиент не найден")
}

func (s *Service) CreateClient(ctx context.Context, userID int64, input model.ClientInput) (model.Client, error) {
	if err := validateClient(&input, true); err != nil {
		return model.Client{}, err
	}
	return s.store.InsertClient(ctx, userID, input)
}

func (s *Service) UpdateClient(ctx context.Context, userID, id int64, input model.ClientInput) (model.Client, error) {
	if err := validateClient(&input, false); err != nil {
		return model.Client{}, err
	}
	item, err := s.store.UpdateClient(ctx, userID, id, input)
	return item, missing(err, "Клиент не найден")
}

func (s *Service) DeleteClient(ctx context.Context, userID, id int64) error {
	err := s.store.DeleteClient(ctx, userID, id)
	if errors.Is(err, postgres.ErrClientHasOrders) {
		return &Error{Kind: Conflict, Message: "У клиента есть заказы. Архив сохраняет их историю"}
	}
	return missing(err, "Клиент не найден")
}

func validateClient(input *model.ClientInput, creating bool) error {
	if creating && (input.Name == nil || input.Archived != nil) {
		return &Error{Kind: InvalidInput, Message: "При создании укажите имя клиента"}
	}
	if input.Name == nil && input.Contacts == nil && input.Phone == nil && input.Email == nil && input.Notes == nil && input.Archived == nil {
		return &Error{Kind: InvalidInput, Message: "Укажите хотя бы одно поле"}
	}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if !validText(name, 1, 120) {
			return &Error{Kind: InvalidInput, Message: "Имя клиента должно содержать от 1 до 120 символов"}
		}
		input.Name = &name
	}
	if input.Contacts != nil {
		contacts := strings.TrimSpace(*input.Contacts)
		if !validText(contacts, 0, 500) {
			return &Error{Kind: InvalidInput, Message: "Укажите до 500 символов в поле contacts"}
		}
		input.Contacts = &contacts
	}
	if input.Phone != nil {
		phone := strings.TrimSpace(*input.Phone)
		if !validText(phone, 0, 50) {
			return &Error{Kind: InvalidInput, Message: "Укажите номер телефона длиной до 50 символов"}
		}
		input.Phone = &phone
	}
	if input.Email != nil {
		email := strings.TrimSpace(*input.Email)
		if email != "" && !model.ValidEmail(email) {
			return &Error{Kind: InvalidInput, Message: "Укажите действительный адрес электронной почты"}
		}
		input.Email = &email
	}
	return validateNotes(input.Notes)
}

func validateNotes(notes *string) error {
	if notes == nil {
		return nil
	}
	*notes = strings.TrimSpace(*notes)
	if !validText(*notes, 0, 2000) {
		return &Error{Kind: InvalidInput, Message: "Примечания должны содержать до 2000 символов"}
	}
	return nil
}

func validText(s string, min, max int) bool {
	length := utf8.RuneCountInString(s)
	return length >= min && length <= max && !strings.ContainsRune(s, 0)
}
