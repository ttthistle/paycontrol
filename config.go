package main

import (
	"errors"
	"net"
	"net/mail"
	"os"
	"strconv"
	"time"
	_ "time/tzdata" // Добавляем данные часовых поясов, чтобы они были доступны и на Windows.
)

type config struct {
	address          string
	databaseURL      string
	location         *time.Location
	secureCookies    bool
	mailMode         string
	reminderInterval time.Duration
	smtpAddress      string
	smtpHost         string
	smtpUser         string
	smtpPassword     string
	smtpFrom         string
}

// Настройки берём из окружения. Секреты в исходниках не храним.
func loadConfig() (config, error) {
	cfg := config{
		address:     envOr("APP_ADDR", "127.0.0.1:8080"),
		databaseURL: os.Getenv("DATABASE_URL"),
		mailMode:    envOr("MAIL_MODE", "log"),
	}
	if cfg.databaseURL == "" {
		return cfg, errors.New("задайте DATABASE_URL")
	}
	var err error
	cfg.location, err = time.LoadLocation(envOr("APP_TIMEZONE", "Europe/Moscow"))
	if err != nil || cfg.location == time.Local {
		return cfg, errors.New("APP_TIMEZONE должен содержать IANA-имя, например Europe/Moscow")
	}
	cfg.secureCookies, err = strconv.ParseBool(envOr("COOKIE_SECURE", "true"))
	if err != nil {
		return cfg, errors.New("COOKIE_SECURE должен быть true или false")
	}
	cfg.reminderInterval, err = time.ParseDuration(envOr("REMINDER_INTERVAL", "1m"))
	if err != nil || cfg.reminderInterval < time.Second || cfg.reminderInterval > time.Hour {
		return cfg, errors.New("REMINDER_INTERVAL должен быть от 1s до 1h")
	}
	switch cfg.mailMode {
	case "off", "log":
	case "smtp":
		cfg.smtpAddress = os.Getenv("SMTP_ADDR")
		cfg.smtpHost, _, err = net.SplitHostPort(cfg.smtpAddress)
		if err != nil || cfg.smtpHost == "" {
			return cfg, errors.New("SMTP_ADDR должен быть в формате хост:порт для SMTP с STARTTLS")
		}
		cfg.smtpUser = os.Getenv("SMTP_USER")
		cfg.smtpPassword = os.Getenv("SMTP_PASSWORD")
		if (cfg.smtpUser == "") != (cfg.smtpPassword == "") {
			return cfg, errors.New("SMTP_USER и SMTP_PASSWORD задаются вместе")
		}
		cfg.smtpFrom = os.Getenv("SMTP_FROM")
		if !validEmail(cfg.smtpFrom) {
			return cfg, errors.New("задайте адрес отправителя SMTP_FROM")
		}
	default:
		return cfg, errors.New("MAIL_MODE должен быть off, log или smtp")
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func validEmail(email string) bool {
	if len(email) > 254 {
		return false
	}
	// SMTP-подключение использует обычные ASCII-адреса. Домен можно передать в Punycode.
	for _, char := range email {
		if char < 33 || char > 126 {
			return false
		}
	}
	address, err := mail.ParseAddress(email)
	return err == nil && address.Address == email && address.Name == ""
}
