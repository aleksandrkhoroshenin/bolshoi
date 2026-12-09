// Package bot — управление через Telegram.
package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"

	"github.com/aleksandrkhoroshenin/bolshoi/internal/settings"
	"github.com/aleksandrkhoroshenin/bolshoi/internal/shows"
	"github.com/aleksandrkhoroshenin/bolshoi/internal/storage"
)

const helpText = `Бот ищет 2 билета в Большой театр.

/shows — выбрать спектакль и задать бюджет, даты и категории мест
/list — текущие отслеживания и интервал проверки
/interval 45s — интервал проверки (минимум 30 секунд)
/cancel — прервать ввод настроек
/help — эта справка

Корзину, оплату и обход защиты бот не делает. Если появится капча или очередь, бот остановит проверку и напишет вам.`

type step int

const (
	stepNone step = iota
	stepBudget
	stepDates
	stepCategories
	stepInterval
)

type dialog struct {
	step  step
	draft settings.Watch
}

// Bot обрабатывает команды владельца.
type Bot struct {
	api     *tgbotapi.BotAPI
	ownerID int64
	store   *storage.Store
	source  shows.Source
	loc     *time.Location
	log     *slog.Logger
	now     func() time.Time

	mu      sync.Mutex
	dialogs map[int64]*dialog
	shows   map[string]shows.Show // последний загруженный список
}

// New создаёт бота.
func New(api *tgbotapi.BotAPI, ownerID int64, store *storage.Store, source shows.Source, loc *time.Location, log *slog.Logger) *Bot {
	return &Bot{
		api: api, ownerID: ownerID, store: store, source: source, loc: loc, log: log,
		now:     time.Now,
		dialogs: map[int64]*dialog{},
		shows:   map[string]shows.Show{},
	}
}

// Notify пишет владельцу (реализует watcher.Notifier).
func (b *Bot) Notify(text string) { b.send(b.ownerID, text) }

// Run принимает обновления до отмены ctx.
func (b *Bot) Run(ctx context.Context) {
	u := tgbotapi.NewUpdate(0)
	u.Timeout = 30
	updates := b.api.GetUpdatesChan(u)
	go func() {
		<-ctx.Done()
		b.api.StopReceivingUpdates()
	}()
	for upd := range updates {
		b.handle(ctx, upd)
	}
}

func (b *Bot) handle(ctx context.Context, upd tgbotapi.Update) {
	switch {
	case upd.CallbackQuery != nil:
		q := upd.CallbackQuery
		if q.From == nil || q.From.ID != b.ownerID {
			return
		}
		_, _ = b.api.Request(tgbotapi.NewCallback(q.ID, ""))
		if q.Message != nil {
			b.onCallback(ctx, q.Message.Chat.ID, q.Data)
		}
	case upd.Message != nil:
		m := upd.Message
		if m.From == nil || m.From.ID != b.ownerID {
			b.log.Warn("сообщение от чужого пользователя проигнорировано", "from", userID(m.From))
			return
		}
		if m.IsCommand() {
			b.onCommand(ctx, m.Chat.ID, m.Command(), strings.TrimSpace(m.CommandArguments()))
			return
		}
		b.onText(m.Chat.ID, strings.TrimSpace(m.Text))
	}
}

func (b *Bot) onCommand(ctx context.Context, chatID int64, cmd, args string) {
	switch cmd {
	case "start", "help":
		b.reset(chatID)
		b.send(chatID, helpText)
	case "shows":
		b.reset(chatID)
		b.sendShows(ctx, chatID)
	case "list", "status":
		b.sendList(chatID)
	case "interval":
		if args == "" {
			b.setDialog(chatID, &dialog{step: stepInterval})
			b.send(chatID, fmt.Sprintf("Сейчас интервал %s. Напишите новый, например 45s или 2m (минимум %s).",
				b.store.GetInterval(), settings.MinInterval))
			return
		}
		b.setInterval(chatID, args)
	case "cancel":
		b.reset(chatID)
		b.send(chatID, "Ок, ввод прерван.")
	default:
		b.send(chatID, "Не знаю такой команды. /help")
	}
}

func (b *Bot) onCallback(ctx context.Context, chatID int64, data string) {
	kind, id, _ := strings.Cut(data, ":")
	switch kind {
	case "show":
		b.mu.Lock()
		show, ok := b.shows[id]
		b.mu.Unlock()
		if !ok {
			b.send(chatID, "Список устарел, открываю заново.")
			b.sendShows(ctx, chatID)
			return
		}
		if b.store.HasOrder(show.ID) {
			b.send(chatID, fmt.Sprintf("По спектаклю «%s» уже есть заказ. Второй бот делать не будет.", show.Title))
			return
		}
		b.setDialog(chatID, &dialog{step: stepBudget, draft: settings.Watch{ShowID: show.ID, ShowTitle: show.Title}})
		b.send(chatID, fmt.Sprintf("«%s».\nБюджет на 2 билета вместе, в рублях? Например: 30000 или 30к.", show.Title))
	case "del":
		if err := b.store.DeleteWatch(id); err != nil {
			b.send(chatID, "Не удалось удалить: "+err.Error())
			return
		}
		b.send(chatID, "Отслеживание удалено.")
	}
}

func (b *Bot) onText(chatID int64, text string) {
	d := b.getDialog(chatID)
	if d == nil {
		b.send(chatID, "Чтобы начать, выберите спектакль: /shows")
		return
	}
	switch d.step {
	case stepBudget:
		rub, err := settings.ParseBudget(text)
		if err != nil {
			b.send(chatID, err.Error())
			return
		}
		d.draft.BudgetRub = rub
		d.step = stepDates
		b.send(chatID, "Даты через запятую в формате ДД.ММ.ГГГГ, или «любые».")
	case stepDates:
		dates, err := settings.ParseDates(text, b.now(), b.loc)
		if err != nil {
			b.send(chatID, err.Error())
			return
		}
		d.draft.Dates = dates
		d.step = stepCategories
		b.send(chatID, "Категории мест через запятую (например: Партер, Бельэтаж), или «любые».")
	case stepCategories:
		cats, err := settings.ParseCategories(text)
		if err != nil {
			b.send(chatID, err.Error())
			return
		}
		d.draft.Categories = cats
		d.draft.CreatedAt = b.now()
		if err := b.store.PutWatch(d.draft, b.now()); err != nil {
			if errors.Is(err, storage.ErrAlreadyOrdered) {
				b.reset(chatID)
			}
			b.send(chatID, "Не сохранил: "+err.Error())
			return
		}
		b.reset(chatID)
		b.send(chatID, "Сохранено ✅\n"+describe(d.draft)+fmt.Sprintf("\nПроверка раз в %s.", b.store.GetInterval()))
	case stepInterval:
		b.setInterval(chatID, text)
	}
}

func (b *Bot) setInterval(chatID int64, raw string) {
	d, err := settings.ParseInterval(raw)
	if err == nil {
		err = b.store.SetInterval(d)
	}
	if err != nil {
		b.send(chatID, err.Error())
		return
	}
	b.reset(chatID)
	b.send(chatID, fmt.Sprintf("Интервал проверки: %s.", d))
}

func (b *Bot) sendShows(ctx context.Context, chatID int64) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	list, err := b.source.List(ctx)
	if err != nil {
		b.send(chatID, "Не удалось получить список спектаклей: "+err.Error())
		return
	}
	if len(list) == 0 {
		b.send(chatID, "Сейчас в продаже ничего не нашлось.")
		return
	}
	b.mu.Lock()
	b.shows = map[string]shows.Show{}
	for _, s := range list {
		b.shows[s.ID] = s
	}
	b.mu.Unlock()

	var rows [][]tgbotapi.InlineKeyboardButton
	for _, s := range list {
		data := "show:" + s.ID
		if len(data) > 64 { // лимит Telegram на callback_data
			b.log.Warn("слишком длинный id спектакля", "id", s.ID)
			continue
		}
		title := s.Title
		if b.store.HasOrder(s.ID) {
			title = "✔︎ " + title
		}
		rows = append(rows, tgbotapi.NewInlineKeyboardRow(tgbotapi.NewInlineKeyboardButtonData(title, data)))
	}
	msg := tgbotapi.NewMessage(chatID, "Выберите спектакль:")
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(rows...)
	b.sendMsg(msg)
}

func (b *Bot) sendList(chatID int64) {
	watches := b.store.Watches()
	header := fmt.Sprintf("Интервал проверки: %s.", b.store.GetInterval())
	if len(watches) == 0 {
		b.send(chatID, header+"\nОтслеживаний нет. /shows")
		return
	}
	var sb strings.Builder
	sb.WriteString(header)
	var rows [][]tgbotapi.InlineKeyboardButton
	for _, w := range watches {
		sb.WriteString("\n\n")
		sb.WriteString(describe(w))
		rows = append(rows, tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("Удалить «"+w.ShowTitle+"»", "del:"+w.ShowID)))
	}
	msg := tgbotapi.NewMessage(chatID, sb.String())
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(rows...)
	b.sendMsg(msg)
}

func describe(w settings.Watch) string {
	return fmt.Sprintf("🎭 %s\nБюджет на 2 билета: %d ₽\nДаты: %s\nКатегории: %s",
		w.ShowTitle, w.BudgetRub, settings.FormatDates(w.Dates), settings.FormatCategories(w.Categories))
}

func (b *Bot) getDialog(chatID int64) *dialog {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dialogs[chatID]
}

func (b *Bot) setDialog(chatID int64, d *dialog) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dialogs[chatID] = d
}

func (b *Bot) reset(chatID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.dialogs, chatID)
}

func (b *Bot) send(chatID int64, text string) {
	b.sendMsg(tgbotapi.NewMessage(chatID, text))
}

func (b *Bot) sendMsg(msg tgbotapi.MessageConfig) {
	if _, err := b.api.Send(msg); err != nil {
		b.log.Error("не удалось отправить сообщение", "err", err)
	}
}

func userID(u *tgbotapi.User) int64 {
	if u == nil {
		return 0
	}
	return u.ID
}
