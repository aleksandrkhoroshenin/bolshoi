// Package monitor периодически проверяет наличие мест и пишет в Telegram.
package monitor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"github.com/aleksandrkhoroshenin/bolshoi/internal/model"
	"github.com/aleksandrkhoroshenin/bolshoi/internal/notify"
	"github.com/aleksandrkhoroshenin/bolshoi/internal/source"
	"github.com/aleksandrkhoroshenin/bolshoi/internal/watch"
)

// MinInterval — не чаще одной проверки в 30 секунд, чтобы не нагружать сайт.
const MinInterval = 30 * time.Second

// ErrStoppedByProtection — сайт показал капчу/очередь/антибот; нужен человек.
var ErrStoppedByProtection = errors.New("остановлено: сайт требует участия человека")

// errorAlertAfter — после стольких сбоев подряд бот предупреждает Alex.
const errorAlertAfter = 5

type Monitor struct {
	Source   source.Source
	Notifier notify.Notifier
	Criteria watch.Criteria
	Interval time.Duration
	Log      *slog.Logger

	// Для тестов.
	Sleep  func(ctx context.Context, d time.Duration) error
	Jitter func(max time.Duration) time.Duration
}

// EffectiveInterval — интервал с учётом нижней границы.
func (m *Monitor) EffectiveInterval() time.Duration {
	if m.Interval < MinInterval {
		return MinInterval
	}
	return m.Interval
}

// Run проверяет места, пока не найдёт подходящую пару (возвращает её),
// пока сайт не потребует человека (ErrStoppedByProtection) или пока не отменят ctx.
// После находки мониторинг этого спектакля заканчивается: один заказ на спектакль.
func (m *Monitor) Run(ctx context.Context) (watch.Match, error) {
	log := m.logger()
	failures := 0
	for {
		match, found, err := m.CheckOnce(ctx)
		switch {
		case err == nil:
			failures = 0
			if found {
				if nerr := m.Notifier.Notify(ctx, FormatMatch(match)); nerr != nil {
					log.Error("не удалось отправить уведомление о местах", "err", nerr)
				}
				return match, nil
			}
		case ctx.Err() != nil:
			return watch.Match{}, ctx.Err()
		default:
			if pe, ok := source.IsProtection(err); ok {
				log.Warn("сайт включил защиту, останавливаюсь", "kind", pe.Kind, "url", pe.URL)
				if nerr := m.Notifier.Notify(ctx, FormatProtection(pe)); nerr != nil {
					log.Error("не удалось отправить уведомление о защите", "err", nerr)
				}
				return watch.Match{}, fmt.Errorf("%w: %v", ErrStoppedByProtection, pe)
			}
			failures++
			log.Warn("проверка не удалась", "err", err, "подряд", failures)
			if failures == errorAlertAfter {
				_ = m.Notifier.Notify(ctx, fmt.Sprintf(
					"⚠️ Проверка мест не удаётся %d раз подряд. Последняя ошибка: %v", failures, err))
			}
		}
		if err := m.sleep(ctx, m.nextDelay(failures)); err != nil {
			return watch.Match{}, err
		}
	}
}

// CheckOnce делает один проход: показы спектакля → места на подходящие даты.
func (m *Monitor) CheckOnce(ctx context.Context) (watch.Match, bool, error) {
	perfs, err := m.Source.Performances(ctx, m.Criteria.ShowID)
	if err != nil {
		return watch.Match{}, false, fmt.Errorf("список показов: %w", err)
	}
	perfs = append([]model.Performance(nil), perfs...) // не меняем чужой срез
	sort.SliceStable(perfs, func(i, j int) bool { return perfs[i].Start.Before(perfs[j].Start) })
	for _, p := range perfs {
		if !m.Criteria.DateMatches(p) {
			continue
		}
		a, err := m.Source.Availability(ctx, p)
		if err != nil {
			return watch.Match{}, false, fmt.Errorf("места на %s: %w", p.ID, err)
		}
		if match, ok := m.Criteria.Find(p, a); ok {
			return match, true, nil
		}
	}
	return watch.Match{}, false, nil
}

// nextDelay — интервал плюс небольшой случайный разброс; при сбоях — дольше.
func (m *Monitor) nextDelay(failures int) time.Duration {
	base := m.EffectiveInterval()
	if failures > 0 {
		shift := min(failures, 4)
		base *= time.Duration(1 << shift) // 2x, 4x, 8x, 16x
		if base > 30*time.Minute {
			base = 30 * time.Minute
		}
	}
	jitter := m.Jitter
	if jitter == nil {
		jitter = func(max time.Duration) time.Duration { return rand.N(max + 1) }
	}
	return base + jitter(base/10)
}

func (m *Monitor) sleep(ctx context.Context, d time.Duration) error {
	if m.Sleep != nil {
		return m.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (m *Monitor) logger() *slog.Logger {
	if m.Log != nil {
		return m.Log
	}
	return slog.Default()
}

// FormatMatch — текст уведомления о найденных местах.
func FormatMatch(m watch.Match) string {
	var b strings.Builder
	fmt.Fprintf(&b, "🎭 Есть %d места: %s\n", len(m.Seats), m.Performance.Title)
	fmt.Fprintf(&b, "📅 %s (МСК)", m.Performance.Start.In(watch.Moscow).Format("02.01.2006 15:04"))
	if m.Performance.Stage != "" {
		fmt.Fprintf(&b, ", %s", m.Performance.Stage)
	}
	b.WriteString("\n")
	for _, s := range m.Seats {
		place := s.Category
		if s.Sector != "" && s.Sector != s.Category {
			place += ", " + s.Sector
		}
		if s.Row != "" {
			place += ", ряд " + s.Row
		}
		if s.Number > 0 {
			place += fmt.Sprintf(", место %d", s.Number)
		}
		fmt.Fprintf(&b, "💺 %s — %s ₽\n", place, rub(s.Price))
	}
	fmt.Fprintf(&b, "Итого: %s ₽", rub(m.Total))
	if m.Adjacent {
		b.WriteString(" (рядом)")
	}
	b.WriteString("\n")
	if m.Performance.URL != "" {
		fmt.Fprintf(&b, "👉 %s\n", m.Performance.URL)
	}
	b.WriteString("Места не забронированы: успейте оформить заказ сами.")
	return b.String()
}

// FormatProtection — текст уведомления, когда сайт требует человека.
func FormatProtection(pe *source.ProtectionError) string {
	return fmt.Sprintf("🛑 Сайт показал: %s. Бот остановил проверки и ничего не обходит.\n"+
		"Откройте сайт сами: %s\nЧтобы продолжить мониторинг, перезапустите его.", pe.Kind, pe.URL)
}

func rub(n int) string {
	s := fmt.Sprint(n)
	var out []byte
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ' ')
		}
		out = append(out, s[i])
	}
	return string(out)
}
