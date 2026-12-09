// Команда bot — личный Telegram-бот для отслеживания билетов в Большой театр.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"

	"github.com/aleksandrkhoroshenin/bolshoi/internal/bot"
	"github.com/aleksandrkhoroshenin/bolshoi/internal/config"
	"github.com/aleksandrkhoroshenin/bolshoi/internal/settings"
	"github.com/aleksandrkhoroshenin/bolshoi/internal/shows"
	"github.com/aleksandrkhoroshenin/bolshoi/internal/storage"
	"github.com/aleksandrkhoroshenin/bolshoi/internal/watcher"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	level := slog.LevelInfo
	if cfg.Debug {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	store, err := storage.Open(cfg.DataPath, cfg.DefaultInterval)
	if err != nil {
		return err
	}

	api, err := tgbotapi.NewBotAPI(cfg.TelegramToken)
	if err != nil {
		return fmt.Errorf("подключение к Telegram: %w", err)
	}
	api.Debug = cfg.Debug
	log.Info("бот запущен", "username", api.Self.UserName, "interval", store.GetInterval())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	b := bot.New(api, cfg.AllowedUserID, store, shows.NewStubSource(), cfg.Location, log)

	w := &watcher.Watcher{
		Store:    store,
		Checker:  watcher.StubChecker{},
		Notifier: b,
		Log:      log,
		OnOffer: func(_ context.Context, ws settings.Watch, o watcher.Offer) {
			// Корзина пока не реализована: только уведомление.
			b.Notify(fmt.Sprintf("Найдены 2 места на «%s»: %s, %d ₽. %s", ws.ShowTitle, o.Seats, o.TotalRub, o.URL))
		},
	}
	go w.Run(ctx)

	b.Run(ctx)
	log.Info("бот остановлен")
	return nil
}
