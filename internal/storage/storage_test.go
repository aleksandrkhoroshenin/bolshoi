package storage

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/aleksandrkhoroshenin/bolshoi/internal/settings"
)

var now = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, settings.DefaultInterval)
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

func TestIntervalPersistsAndValidates(t *testing.T) {
	s, path := open(t)
	if got := s.GetInterval(); got != settings.DefaultInterval {
		t.Fatalf("default interval = %s", got)
	}
	if err := s.SetInterval(10 * time.Second); !errors.Is(err, settings.ErrIntervalTooShort) {
		t.Fatalf("want ErrIntervalTooShort, got %v", err)
	}
	if err := s.SetInterval(45 * time.Second); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path, settings.DefaultInterval)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.GetInterval(); got != 45*time.Second {
		t.Fatalf("reloaded interval = %s, want 45s", got)
	}
}

func TestPutWatchRejectsInvalid(t *testing.T) {
	s, _ := open(t)
	if err := s.PutWatch(settings.Watch{ShowID: "a", BudgetRub: 0}, now); !errors.Is(err, settings.ErrBudgetNotPositive) {
		t.Fatalf("want ErrBudgetNotPositive, got %v", err)
	}
	if len(s.Watches()) != 0 {
		t.Fatal("invalid watch must not be stored")
	}
}

func TestOneOrderPerShow(t *testing.T) {
	s, path := open(t)
	w := settings.Watch{ShowID: "nutcracker", ShowTitle: "Щелкунчик", BudgetRub: 40000}
	if err := s.PutWatch(w, now); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordOrder("nutcracker", "2 места, партер", now); err != nil {
		t.Fatal(err)
	}
	if len(s.Watches()) != 0 {
		t.Fatal("после заказа отслеживание должно сниматься")
	}
	if err := s.RecordOrder("nutcracker", "ещё раз", now); !errors.Is(err, ErrAlreadyOrdered) {
		t.Fatalf("второй заказ: want ErrAlreadyOrdered, got %v", err)
	}
	if err := s.PutWatch(w, now); !errors.Is(err, ErrAlreadyOrdered) {
		t.Fatalf("повторное отслеживание: want ErrAlreadyOrdered, got %v", err)
	}

	// Правило переживает перезапуск.
	s2, err := Open(path, settings.DefaultInterval)
	if err != nil {
		t.Fatal(err)
	}
	if !s2.HasOrder("nutcracker") {
		t.Fatal("заказ должен сохраниться на диске")
	}

	// После ручного снятия отметки спектакль снова можно отслеживать.
	if err := s2.ClearOrder("nutcracker"); err != nil {
		t.Fatal(err)
	}
	if err := s2.PutWatch(w, now); err != nil {
		t.Fatal(err)
	}
}
