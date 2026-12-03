package main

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
)

// SMTP включается через окружение. Соединение шифруем до отправки адреса и пароля.
func (a *app) sendSMTP(ctx context.Context, item reminderMessage) (bool, error) {
	deadline := time.Now().Add(10 * time.Second)
	dialer := net.Dialer{Deadline: deadline}
	conn, err := dialer.DialContext(ctx, "tcp", a.cfg.smtpAddress)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return false, err
	}
	client, err := smtp.NewClient(conn, a.cfg.smtpHost)
	if err != nil {
		return false, err
	}
	defer client.Close()
	if err := client.StartTLS(&tls.Config{ServerName: a.cfg.smtpHost, MinVersion: tls.VersionTLS12}); err != nil {
		return false, err
	}
	if a.cfg.smtpUser != "" {
		auth := smtp.PlainAuth("", a.cfg.smtpUser, a.cfg.smtpPassword, a.cfg.smtpHost)
		if err := client.Auth(auth); err != nil {
			return false, err
		}
	}
	if err := client.Mail(a.cfg.smtpFrom); err != nil {
		return false, err
	}
	if err := client.Rcpt(item.email); err != nil {
		return false, err
	}
	writer, err := client.Data()
	if err != nil {
		return false, err
	}
	if _, err := io.WriteString(writer, a.reminderEmail(item)); err != nil {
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

func (a *app) reminderEmail(item reminderMessage) string {
	subject := "PayControl — приближается срок оплаты"
	if item.typeName == "overdue" {
		subject = "PayControl — оплата просрочена"
	}
	title := strings.NewReplacer("\r", " ", "\n", " ").Replace(item.title)
	body := fmt.Sprintf("Обязательство: %s\r\nСрок: %s\r\nОстаток: %d.%02d ₽\r\n",
		title, item.dueDate.Format(time.DateOnly), item.balance/100, item.balance%100)
	encoded := base64.StdEncoding.EncodeToString([]byte(body))
	var lines strings.Builder
	for len(encoded) > 76 {
		lines.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	lines.WriteString(encoded + "\r\n")
	return fmt.Sprintf("From: <%s>\r\nTo: <%s>\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s",
		a.cfg.smtpFrom, item.email, mime.QEncoding.Encode("UTF-8", subject), time.Now().Format(time.RFC1123Z), lines.String())
}
