package service

import (
	"context"
	"errors"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/postgres"
)

type Service struct {
	store    *postgres.Store
	location *time.Location
}

func New(store *postgres.Store, location *time.Location) *Service {
	return &Service{store: store, location: location}
}

func (s *Service) Ping(ctx context.Context) error {
	return s.store.Ping(ctx)
}

// Для сроков сравниваем дни в часовом поясе приложения.
func (s *Service) today() string {
	return time.Now().In(s.location).Format(time.DateOnly)
}

type ErrorKind int

const (
	InvalidInput ErrorKind = iota
	Unauthorized
	NotFound
	Conflict
)

// HTTP-слой использует тип ошибки, чтобы выбрать код ответа.
type Error struct {
	Kind    ErrorKind
	Message string
}

func (e *Error) Error() string {
	return e.Message
}

func missing(err error, message string) error {
	if errors.Is(err, postgres.ErrNotFound) {
		return &Error{Kind: NotFound, Message: message}
	}
	return err
}
