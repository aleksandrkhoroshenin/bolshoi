// Package watcher периодически проверяет наличие мест по отслеживаемым
// спектаклям. Сама проверка (Checker) пока заглушка: реальная появится после
// разведки сайта. Корзина и оплата здесь не реализуются.
package watcher

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/aleksandrkhoroshenin/bolshoi/internal/settings"
)

// ErrNeedsHuman — на сайте капча, очередь или защита от ботов. Бот её не
// обходит, а останавливает проверку этого спектакля и зовёт владельца.
var ErrNeedsHuman = errors.New("нужно вмешательство человека (капча, очередь или защита)")

// Offer — найденные 2 подходящих места.
type Offer struct {
	ShowID   string
	Date     time.Time
	Category string
	TotalRub int
	Seats    string
	URL      string
}

// Checker ищет 2 места, подходящие под настройки. ok=false — мест нет.
type Checker interface {
	Check(ctx context.Context, w settings.Watch) (offer Offer, ok bool, err error)
}

// StubChecker никогда не находит мест.
type StubChecker struct{}

// Check реализует Checker.
func (StubChecker) Check(context.Context, settings.Watch) (Offer, bool, error) {
	return Offer{}, false, nil
}

// Store — то, что watcher берёт из хранилища.
type Store interface {
	Watches() []settings.Watch
	GetInterval() time.Duration
	HasOrder(showID string) bool
}

// Notifier отправляет сообщения владельцу.
type Notifier interface {
	Notify(text string)
}

// Watcher запускает проверки с интервалом из хранилища.
type Watcher struct {
	Store    Store
	Checker  Checker
	Notifier Notifier
	// OnOffer вызывается для найденного предложения. Здесь позже будет
	// постановка в корзину и запись заказа (Store.RecordOrder).
	OnOffer func(ctx context.Context, w settings.Watch, o Offer)
	Log     *slog.Logger

	// paused: спектакль → CreatedAt отслеживания, которое поставлено на паузу.
	// Новое отслеживание того же спектакля (другой CreatedAt) снимает паузу.
	paused map[string]time.Time
}

// Run блокируется до отмены ctx.
func (w *Watcher) Run(ctx context.Context) {
	for {
		w.Tick(ctx)
		interval := w.Store.GetInterval()
		if interval < settings.MinInterval {
			interval = settings.MinInterval
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// Tick выполняет один проход по всем отслеживаниям.
func (w *Watcher) Tick(ctx context.Context) {
	if w.paused == nil {
		w.paused = map[string]time.Time{}
	}
	active := map[string]bool{}
	for _, watch := range w.Store.Watches() {
		active[watch.ShowID] = true
		if ctx.Err() != nil {
			return
		}
		if at, ok := w.paused[watch.ShowID]; ok {
			if at.Equal(watch.CreatedAt) {
				continue
			}
			delete(w.paused, watch.ShowID)
		}
		if w.Store.HasOrder(watch.ShowID) {
			continue
		}
		offer, ok, err := w.Checker.Check(ctx, watch)
		switch {
		case errors.Is(err, ErrNeedsHuman):
			w.paused[watch.ShowID] = watch.CreatedAt
			w.Notifier.Notify("⚠️ " + watch.ShowTitle + ": " + err.Error() + ". Проверка приостановлена; когда разберётесь, задайте настройки спектакля заново через /shows.")
		case err != nil:
			w.logger().Warn("проверка не удалась", "show", watch.ShowID, "err", err)
		case ok && w.OnOffer != nil:
			w.OnOffer(ctx, watch, offer)
		}
	}
	// Удалённые или пересозданные отслеживания снимаются с паузы.
	for id := range w.paused {
		if !active[id] {
			delete(w.paused, id)
		}
	}
}

func (w *Watcher) logger() *slog.Logger {
	if w.Log != nil {
		return w.Log
	}
	return slog.Default()
}
