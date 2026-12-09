package watcher

import (
	"context"
	"testing"
	"time"

	"github.com/aleksandrkhoroshenin/bolshoi/internal/settings"
)

type fakeStore struct {
	watches []settings.Watch
	orders  map[string]bool
}

func (f *fakeStore) Watches() []settings.Watch  { return f.watches }
func (f *fakeStore) GetInterval() time.Duration { return settings.MinInterval }
func (f *fakeStore) HasOrder(id string) bool    { return f.orders[id] }

type countingChecker struct {
	calls map[string]int
	err   error
}

func (c *countingChecker) Check(_ context.Context, w settings.Watch) (Offer, bool, error) {
	c.calls[w.ShowID]++
	return Offer{}, false, c.err
}

type notes struct{ msgs []string }

func (n *notes) Notify(t string) { n.msgs = append(n.msgs, t) }

func TestTickSkipsOrderedAndPausesOnProtection(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	st := &fakeStore{
		watches: []settings.Watch{{ShowID: "a", CreatedAt: t0}, {ShowID: "b", CreatedAt: t0}},
		orders:  map[string]bool{"b": true},
	}
	ch := &countingChecker{calls: map[string]int{}, err: ErrNeedsHuman}
	n := &notes{}
	w := &Watcher{Store: st, Checker: ch, Notifier: n}

	w.Tick(context.Background())
	w.Tick(context.Background())

	if ch.calls["b"] != 0 {
		t.Fatal("спектакль с заказом не должен проверяться")
	}
	if ch.calls["a"] != 1 || len(n.msgs) != 1 {
		t.Fatalf("после защиты проверка должна встать на паузу: calls=%d msgs=%d", ch.calls["a"], len(n.msgs))
	}

	// Новые настройки того же спектакля снимают паузу.
	st.watches[0].CreatedAt = t0.Add(time.Minute)
	ch.err = nil
	w.Tick(context.Background())
	if ch.calls["a"] != 2 {
		t.Fatalf("после пересоздания проверка должна возобновиться, calls=%d", ch.calls["a"])
	}
}
