package mailer

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
)

type SMTP struct {
	Address  string
	Host     string
	User     string
	Password string
	From     string
}

// SMTP включается через окружение. Соединение шифруем до отправки адреса и пароля.
func (s SMTP) Send(ctx context.Context, item model.ReminderMessage) (bool, error) {
	deadline := time.Now().Add(10 * time.Second)
	dialer := net.Dialer{Deadline: deadline}
	conn, err := dialer.DialContext(ctx, "tcp", s.Address)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return false, err
	}
	client, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return false, err
	}
	defer client.Close()
	if err := client.StartTLS(&tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}); err != nil {
		return false, err
	}
	if s.User != "" {
		auth := smtp.PlainAuth("", s.User, s.Password, s.Host)
		if err := client.Auth(auth); err != nil {
			return false, err
		}
	}
	if err := client.Mail(s.From); err != nil {
		return false, err
	}
	if err := client.Rcpt(item.Email); err != nil {
		return false, err
	}
	writer, err := client.Data()
	if err != nil {
		return false, err
	}
	if _, err := io.WriteString(writer, s.reminderEmail(item)); err != nil {
		return false, err
	}
	if err := writer.Close(); err != nil {
		// Если связь оборвалась после письма, сервер мог его принять. Такой случай не повторяем.
		var smtpErr *textproto.Error
		rejected := errors.As(err, &smtpErr) && smtpErr.Code >= 400 && smtpErr.Code <= 599
		return !rejected, err
	}
	return false, nil
}

func (s SMTP) reminderEmail(item model.ReminderMessage) string {
	subject := "PayControl — приближается срок оплаты"
	if item.Type == "overdue" {
		subject = "PayControl — оплата просрочена"
	}
	title := strings.NewReplacer("\r", " ", "\n", " ").Replace(item.Title)
	body := fmt.Sprintf("Обязательство: %s\r\nСрок: %s\r\nОстаток: %d.%02d ₽\r\n",
		title, item.DueDate.Format(time.DateOnly), item.BalanceMinor/100, item.BalanceMinor%100)
	encoded := base64.StdEncoding.EncodeToString([]byte(body))
	var lines strings.Builder
	for len(encoded) > 76 {
		lines.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	lines.WriteString(encoded + "\r\n")
	return fmt.Sprintf("From: <%s>\r\nTo: <%s>\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s",
		s.From, item.Email, mime.QEncoding.Encode("UTF-8", subject), time.Now().Format(time.RFC1123Z), lines.String())
}
