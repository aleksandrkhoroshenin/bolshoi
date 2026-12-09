package monitor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aleksandrkhoroshenin/bolshoi/internal/model"
	"github.com/aleksandrkhoroshenin/bolshoi/internal/source"
	"github.com/aleksandrkhoroshenin/bolshoi/internal/watch"
)

type fakeSource struct {
	perfs  []model.Performance
	rounds [][]model.Seat // места на каждый проход
	errs   []error        // ошибка на каждый проход (nil — нет)
	round  int
	asked  []string
}

func (f *fakeSource) Shows(context.Context) ([]model.Show, error) { return nil, nil }

func (f *fakeSource) Performances(context.Context, string) ([]model.Performance, error) {
	defer func() { f.round++ }()
	if f.round < len(f.errs) && f.errs[f.round] != nil {
		return nil, f.errs[f.round]
	}
	return f.perfs, nil
}

func (f *fakeSource) Availability(_ context.Context, p model.Performance) (model.Availability, error) {
	f.asked = append(f.asked, p.ID)
	r := f.round - 1
	if r >= len(f.rounds) {
		r = len(f.rounds) - 1
	}
	return model.Availability{PerformanceID: p.ID, Seats: f.rounds[r]}, nil
}

type fakeNotifier struct{ msgs []string }

func (n *fakeNotifier) Notify(_ context.Context, text string) error {
	n.msgs = append(n.msgs, text)
	return nil
}

func newMonitor(src *fakeSource, c watch.Criteria) (*Monitor, *fakeNotifier, *[]time.Duration) {
	n := &fakeNotifier{}
	var sleeps []time.Duration
	m := &Monitor{
		Source: src, Notifier: n, Criteria: c, Interval: 5 * time.Second,
		Sleep:  func(_ context.Context, d time.Duration) error { sleeps = append(sleeps, d); return nil },
		Jitter: func(time.Duration) time.Duration { return 0 },
	}
	return m, n, &sleeps
}

var perfs = []model.Performance{
	{ID: "dec31", Title: "Балет", Start: time.Date(2026, 12, 31, 19, 0, 0, 0, watch.Moscow), URL: "https://example.test/p/dec31"},
	{ID: "dec30", Title: "Балет", Start: time.Date(2026, 12, 30, 19, 0, 0, 0, watch.Moscow), URL: "https://example.test/p/dec30"},
}

func pair(price int) []model.Seat {
	return []model.Seat{
		{Category: "Партер", Row: "5", Number: 11, Price: price},
		{Category: "Партер", Row: "5", Number: 12, Price: price},
	}
}

func TestRunWaitsUntilSeatsAppearThenNotifiesOnce(t *testing.T) {
	src := &fakeSource{perfs: perfs, rounds: [][]model.Seat{nil, pair(50000), pair(9000)}}
	m, n, sleeps := newMonitor(src, watch.Criteria{Budget: 20000})

	match, err := m.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if match.Performance.ID != "dec30" || match.Total != 18000 {
		t.Fatalf("ждали ближайший показ 30.12 за 18000, получили %+v", match)
	}
	if len(n.msgs) != 1 || !strings.Contains(n.msgs[0], "https://example.test/p/dec30") ||
		!strings.Contains(n.msgs[0], "18 000 ₽") {
		t.Fatalf("неверное уведомление: %q", n.msgs)
	}
	// Интервал 5 с поднят до минимума 30 с; два прохода без мест → две паузы.
	if len(*sleeps) != 2 || (*sleeps)[0] != MinInterval {
		t.Fatalf("ждали 2 паузы по 30 с, получили %v", *sleeps)
	}
}

func TestRunStopsAndAlertsOnProtection(t *testing.T) {
	pe := &source.ProtectionError{Kind: source.ProtectionCaptcha, URL: "https://ticket.bolshoi.ru/shows", Status: 200}
	src := &fakeSource{perfs: perfs, rounds: [][]model.Seat{nil}, errs: []error{nil, pe}}
	m, n, _ := newMonitor(src, watch.Criteria{})

	_, err := m.Run(context.Background())
	if !errors.Is(err, ErrStoppedByProtection) {
		t.Fatalf("ждали остановку из-за защиты, получили %v", err)
	}
	if src.round != 2 {
		t.Fatalf("после капчи запросов быть не должно, проходов: %d", src.round)
	}
	if len(n.msgs) != 1 || !strings.Contains(n.msgs[0], "капча") {
		t.Fatalf("ждали уведомление о капче, получили %q", n.msgs)
	}
}

func TestRunBacksOffAndAlertsOnRepeatedErrors(t *testing.T) {
	boom := errors.New("сеть недоступна")
	src := &fakeSource{perfs: perfs, rounds: [][]model.Seat{pair(1000)},
		errs: []error{boom, boom, boom, boom, boom, nil}}
	m, n, sleeps := newMonitor(src, watch.Criteria{})

	if _, err := m.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []time.Duration{60 * time.Second, 120 * time.Second, 240 * time.Second, 480 * time.Second, 480 * time.Second}
	for i, d := range want {
		if (*sleeps)[i] != d {
			t.Fatalf("пауза %d: ждали %v, получили %v", i, d, (*sleeps)[i])
		}
	}
	if len(n.msgs) != 2 || !strings.Contains(n.msgs[0], "5 раз подряд") {
		t.Fatalf("ждали предупреждение о сбоях и уведомление о местах, получили %q", n.msgs)
	}
}

func TestCheckOnceSkipsDatesOutsideCriteria(t *testing.T) {
	src := &fakeSource{perfs: perfs, rounds: [][]model.Seat{pair(1000)}}
	m, _, _ := newMonitor(src, watch.Criteria{Dates: []time.Time{perfs[0].Start}})
	match, ok, err := m.CheckOnce(context.Background())
	if err != nil || !ok || match.Performance.ID != "dec31" {
		t.Fatalf("ждали показ 31.12, получили %+v ok=%v err=%v", match, ok, err)
	}
	if len(src.asked) != 1 || src.asked[0] != "dec31" {
		t.Fatalf("места надо спрашивать только на подходящие даты, спросили %v", src.asked)
	}
}

func TestRunRespectsCancel(t *testing.T) {
	src := &fakeSource{perfs: perfs, rounds: [][]model.Seat{nil}}
	m, _, _ := newMonitor(src, watch.Criteria{})
	ctx, cancel := context.WithCancel(context.Background())
	m.Sleep = func(ctx context.Context, d time.Duration) error { cancel(); return ctx.Err() }
	if _, err := m.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("ждали context.Canceled, получили %v", err)
	}
}
