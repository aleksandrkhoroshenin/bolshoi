// Package config читает настройки бота из переменных окружения.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // часовые пояса внутри бинарника: контейнер может быть без tzdata

	"github.com/aleksandrkhoroshenin/bolshoi/internal/settings"
)

// Config — настройки процесса.
type Config struct {
	TelegramToken   string
	AllowedUserID   int64
	DataPath        string
	DefaultInterval time.Duration
	Location        *time.Location
	Debug           bool
}

// FromEnv читает конфиг из окружения через getenv (os.Getenv в проде).
func FromEnv(getenv func(string) string) (Config, error) {
	var errs []error
	c := Config{
		TelegramToken: strings.TrimSpace(getenv("TELEGRAM_BOT_TOKEN")),
		DataPath:      orDefault(getenv("DATA_PATH"), "data/state.json"),
		Debug:         getenv("DEBUG") == "1" || strings.EqualFold(getenv("DEBUG"), "true"),
	}
	if c.TelegramToken == "" {
		errs = append(errs, errors.New("TELEGRAM_BOT_TOKEN не задан"))
	}

	if raw := strings.TrimSpace(getenv("TELEGRAM_ALLOWED_USER_ID")); raw == "" {
		errs = append(errs, errors.New("TELEGRAM_ALLOWED_USER_ID не задан: бот личный и отвечает только владельцу"))
	} else if id, err := strconv.ParseInt(raw, 10, 64); err != nil || id <= 0 {
		errs = append(errs, fmt.Errorf("TELEGRAM_ALLOWED_USER_ID=%q: нужен числовой id пользователя", raw))
	} else {
		c.AllowedUserID = id
	}

	c.DefaultInterval = settings.DefaultInterval
	if raw := strings.TrimSpace(getenv("CHECK_INTERVAL")); raw != "" {
		d, err := settings.ParseInterval(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("CHECK_INTERVAL: %w", err))
		} else {
			c.DefaultInterval = d
		}
	}

	tz := orDefault(getenv("BOT_TIMEZONE"), "Europe/Moscow")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		errs = append(errs, fmt.Errorf("BOT_TIMEZONE=%q: %w", tz, err))
	}
	c.Location = loc

	return c, errors.Join(errs...)
}

// Load — FromEnv(os.Getenv).
func Load() (Config, error) { return FromEnv(os.Getenv) }

func orDefault(v, def string) string {
	if v = strings.TrimSpace(v); v == "" {
		return def
	}
	return v
}
