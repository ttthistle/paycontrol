package model

import "time"

type User struct {
	ID               int64  `json:"id"`
	Email            string `json:"email"`
	DisplayName      string `json:"display_name"`
	RemindersEnabled bool   `json:"reminders_enabled"`
}

type Client struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Contacts   string     `json:"contacts"`
	Phone      string     `json:"phone"`
	Email      string     `json:"email"`
	Notes      string     `json:"notes"`
	ArchivedAt *time.Time `json:"archived_at"`
}

type ClientInput struct {
	Name     *string `json:"name"`
	Contacts *string `json:"contacts"`
	Phone    *string `json:"phone"`
	Email    *string `json:"email"`
	Notes    *string `json:"notes"`
	Archived *bool   `json:"archived"`
}

type Obligation struct {
	ID           int64      `json:"id"`
	ClientID     int64      `json:"client_id"`
	ClientName   string     `json:"client_name"`
	Title        string     `json:"title"`
	Notes        string     `json:"notes"`
	AmountMinor  int64      `json:"amount_minor"`
	PaidMinor    int64      `json:"paid_minor"`
	BalanceMinor int64      `json:"balance_minor"`
	DueDate      string     `json:"due_date"`
	Currency     string     `json:"currency"`
	Status       string     `json:"status"`
	ArchivedAt   *time.Time `json:"archived_at"`
}

type ObligationInput struct {
	ClientID    *int64  `json:"client_id"`
	Title       *string `json:"title"`
	Notes       *string `json:"notes"`
	AmountMinor *int64  `json:"amount_minor"`
	DueDate     *string `json:"due_date"`
	Currency    *string `json:"currency"`
}

type Dashboard struct {
	Currency      string `json:"currency"`
	ExpectedMinor int64  `json:"expected_minor"`
	OverdueMinor  int64  `json:"overdue_minor"`
	ReceivedMinor int64  `json:"received_minor"`
}

type Payment struct {
	ID           int64     `json:"id"`
	ObligationID int64     `json:"obligation_id"`
	AmountMinor  int64     `json:"amount_minor"`
	PaidAt       time.Time `json:"paid_at"`
}

type PaymentInput struct {
	AmountMinor int64      `json:"amount_minor"`
	PaidAt      *time.Time `json:"paid_at"`
}

type PaymentUpdate struct {
	AmountMinor *int64     `json:"amount_minor"`
	PaidAt      *time.Time `json:"paid_at"`
}

type Reminder struct {
	ID           int64      `json:"id"`
	ObligationID int64      `json:"obligation_id"`
	Type         string     `json:"type"`
	ScheduledAt  time.Time  `json:"scheduled_at"`
	Status       string     `json:"status"`
	Attempts     int        `json:"attempts"`
	DeliveryMode *string    `json:"delivery_mode"`
	SentAt       *time.Time `json:"sent_at"`
}

type ObligationFilter struct {
	ClientID int64
	Status   string
	DueFrom  string
	DueTo    string
}

type ReminderMessage struct {
	ID           int64
	Attempts     int
	Email        string
	Title        string
	DueDate      time.Time
	Type         string
	BalanceMinor int64
}
