package main

import (
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestReminderEmail(t *testing.T) {
	a := app{cfg: config{smtpFrom: "paycontrol@example.test"}}
	message := a.reminderEmail(reminderMessage{
		title: "Дизайн\r\nлендинга", email: "demo@example.test", balance: 15005,
		typeName: "overdue", dueDate: time.Date(2027, 2, 10, 0, 0, 0, 0, time.UTC),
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

// Тестовый сервер на localhost имитирует отказ. Он не принимает и не доставляет письма.
func TestSMTPRetryWithPostgres(t *testing.T) {
	db := testDatabase(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.SetWriteDeadline(time.Now().Add(time.Second))
			io.WriteString(conn, "421 4.3.2 Example SMTP failure\r\n")
			conn.Close()
		}
	}()
	a := newApp(db, config{location: time.UTC, mailMode: "smtp", smtpHost: "localhost", smtpAddress: listener.Addr().String()})
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	_, err = db.ExecContext(ctx, `WITH demo_user AS (
		INSERT INTO users (email, password_hash, reminders_enabled) VALUES ('demo@example.test', 'unused', true) RETURNING id
	), demo_client AS (
		INSERT INTO clients (user_id, name) SELECT id, 'Demo' FROM demo_user RETURNING id, user_id
	)
	INSERT INTO obligations (user_id, client_id, title, amount_minor, due_date)
	SELECT user_id, id, 'Demo', 1000, $1::text::date - 1 FROM demo_client`, a.today())
	if err != nil {
		t.Fatal(err)
	}
	for i, wantStatus := range []string{"pending", "pending", "failed"} {
		if err := a.processReminders(ctx); err != nil {
			t.Fatal(err)
		}
		var status string
		var attempts int
		var hasDelay bool
		err := db.QueryRowContext(ctx, `SELECT status, attempts, next_attempt_at > now() FROM reminders`).Scan(&status, &attempts, &hasDelay)
		if err != nil || status != wantStatus || attempts != i+1 || (status == "pending" && !hasDelay) {
			t.Fatalf("попытка %d: статус %s, число попыток %d, задержка %t, ошибка %v", i+1, status, attempts, hasDelay, err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE reminders SET next_attempt_at = now()`); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.processReminders(ctx); err != nil {
		t.Fatal(err)
	}
	var attempts int
	if err := db.QueryRowContext(ctx, `SELECT attempts FROM reminders`).Scan(&attempts); err != nil || attempts != 3 {
		t.Fatalf("после исчерпания попыток: %d, ошибка %v", attempts, err)
	}
}
