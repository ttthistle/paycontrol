package config

import (
	"errors"
	"net"
	"os"
	"strconv"
	"time"
	_ "time/tzdata" // Добавляем данные часовых поясов, чтобы они были доступны и на Windows.

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
)

type Config struct {
	Address          string
	DatabaseURL      string
	WebDir           string
	Location         *time.Location
	SecureCookies    bool
	MailMode         string
	ReminderInterval time.Duration
	SMTPAddress      string
	SMTPHost         string
	SMTPUser         string
	SMTPPassword     string
	SMTPFrom         string
}

// Настройки берём из окружения. Секреты в исходниках не храним.
func Load() (Config, error) {
	cfg := Config{
		Address:     envOr("APP_ADDR", "127.0.0.1:8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		WebDir:      os.Getenv("WEB_DIR"),
		MailMode:    envOr("MAIL_MODE", "log"),
	}
	if cfg.DatabaseURL == "" {
		return cfg, errors.New("задайте DATABASE_URL")
	}
	var err error
	cfg.Location, err = time.LoadLocation(envOr("APP_TIMEZONE", "Europe/Moscow"))
	if err != nil || cfg.Location == time.Local {
		return cfg, errors.New("APP_TIMEZONE должен содержать IANA-имя, например Europe/Moscow")
	}
	cfg.SecureCookies, err = strconv.ParseBool(envOr("COOKIE_SECURE", "true"))
	if err != nil {
		return cfg, errors.New("COOKIE_SECURE должен быть true или false")
	}
	cfg.ReminderInterval, err = time.ParseDuration(envOr("REMINDER_INTERVAL", "1m"))
	if err != nil || cfg.ReminderInterval < time.Second || cfg.ReminderInterval > time.Hour {
		return cfg, errors.New("REMINDER_INTERVAL должен быть от 1s до 1h")
	}
	switch cfg.MailMode {
	case "off", "log":
	case "smtp":
		cfg.SMTPAddress = os.Getenv("SMTP_ADDR")
		cfg.SMTPHost, _, err = net.SplitHostPort(cfg.SMTPAddress)
		if err != nil || cfg.SMTPHost == "" {
			return cfg, errors.New("SMTP_ADDR должен быть в формате хост:порт для SMTP с STARTTLS")
		}
		cfg.SMTPUser = os.Getenv("SMTP_USER")
		cfg.SMTPPassword = os.Getenv("SMTP_PASSWORD")
		if (cfg.SMTPUser == "") != (cfg.SMTPPassword == "") {
			return cfg, errors.New("SMTP_USER и SMTP_PASSWORD задаются вместе")
		}
		cfg.SMTPFrom = os.Getenv("SMTP_FROM")
		if !model.ValidEmail(cfg.SMTPFrom) {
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
