package mailer

import (
	"encoding/base64"
	"io"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
)

func TestReminderEmail(t *testing.T) {
	sender := SMTP{From: "paycontrol@example.test"}
	message := sender.reminderEmail(model.ReminderMessage{
		Title: "Дизайн\r\nлендинга", Email: "demo@example.test", BalanceMinor: 15005,
		Type: "overdue", DueDate: time.Date(2027, 2, 10, 0, 0, 0, 0, time.UTC),
	})
	parsed, err := mail.ReadMessage(strings.NewReader(message))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, parsed.Body))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Header.Get("To") != "<demo@example.test>" ||
		!strings.Contains(string(body), "Дизайн  лендинга") ||
		!strings.Contains(string(body), "150.05 ₽") {
		t.Fatalf("неверное письмо: %s", body)
	}
}
