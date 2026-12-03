package service

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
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

func validateClient(input *model.ClientInput, creating bool) error {
	if creating && (input.Name == nil || input.Archived != nil) {
		return &Error{Kind: InvalidInput, Message: "При создании укажите name и при необходимости contacts"}
	}
	if input.Name == nil && input.Contacts == nil && input.Archived == nil {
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
	return nil
}

func validText(s string, min, max int) bool {
	length := utf8.RuneCountInString(s)
	return length >= min && length <= max && !strings.ContainsRune(s, 0)
}
