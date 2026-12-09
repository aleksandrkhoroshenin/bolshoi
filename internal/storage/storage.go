// Package storage хранит настройки бота в JSON-файле.
package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/aleksandrkhoroshenin/bolshoi/internal/settings"
)

// ErrAlreadyOrdered — по спектаклю уже сделан заказ; второй делать нельзя.
var ErrAlreadyOrdered = errors.New("по этому спектаклю уже есть заказ")

// ErrNotFound — отслеживание не найдено.
var ErrNotFound = errors.New("отслеживание не найдено")

// Order фиксирует, что по спектаклю сделан заказ (билеты в корзине).
type Order struct {
	ShowID    string    `json:"show_id"`
	CreatedAt time.Time `json:"created_at"`
	Note      string    `json:"note,omitempty"`
}

type state struct {
	IntervalSec int                       `json:"interval_sec"`
	Watches     map[string]settings.Watch `json:"watches"`
	Orders      map[string]Order          `json:"orders"`
}

// Store — потокобезопасное хранилище с атомарной записью на диск.
type Store struct {
	mu   sync.Mutex
	path string
	st   state
}

// Open загружает хранилище из path или создаёт пустое.
func Open(path string, defaultInterval time.Duration) (*Store, error) {
	s := &Store{path: path, st: state{
		IntervalSec: int(defaultInterval / time.Second),
		Watches:     map[string]settings.Watch{},
		Orders:      map[string]Order{},
	}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("чтение %s: %w", path, err)
	}
	if err := json.Unmarshal(data, &s.st); err != nil {
		return nil, fmt.Errorf("разбор %s: %w", path, err)
	}
	if s.st.Watches == nil {
		s.st.Watches = map[string]settings.Watch{}
	}
	if s.st.Orders == nil {
		s.st.Orders = map[string]Order{}
	}
	if settings.ValidateInterval(s.Interval()) != nil {
		s.st.IntervalSec = int(defaultInterval / time.Second)
	}
	return s, nil
}

// Interval возвращает текущий интервал проверки.
func (s *Store) Interval() time.Duration {
	return time.Duration(s.st.IntervalSec) * time.Second
}

// GetInterval — потокобезопасная версия Interval.
func (s *Store) GetInterval() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Interval()
}

// SetInterval сохраняет интервал после валидации (минимум 30 секунд).
func (s *Store) SetInterval(d time.Duration) error {
	if err := settings.ValidateInterval(d); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.st.IntervalSec
	s.st.IntervalSec = int(d / time.Second)
	if err := s.saveLocked(); err != nil {
		s.st.IntervalSec = prev
		return err
	}
	return nil
}

// PutWatch сохраняет настройки спектакля. Отклоняет спектакль, по которому
// уже есть заказ, и невалидные настройки.
func (s *Store) PutWatch(w settings.Watch, now time.Time) error {
	if err := w.Validate(now); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Orders[w.ShowID]; ok {
		return ErrAlreadyOrdered
	}
	prev, had := s.st.Watches[w.ShowID]
	s.st.Watches[w.ShowID] = w
	if err := s.saveLocked(); err != nil {
		if had {
			s.st.Watches[w.ShowID] = prev
		} else {
			delete(s.st.Watches, w.ShowID)
		}
		return err
	}
	return nil
}

// DeleteWatch удаляет отслеживание.
func (s *Store) DeleteWatch(showID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, ok := s.st.Watches[showID]
	if !ok {
		return ErrNotFound
	}
	delete(s.st.Watches, showID)
	if err := s.saveLocked(); err != nil {
		s.st.Watches[showID] = prev
		return err
	}
	return nil
}

// Watches возвращает активные отслеживания, отсортированные по названию.
func (s *Store) Watches() []settings.Watch {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]settings.Watch, 0, len(s.st.Watches))
	for _, w := range s.st.Watches {
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ShowTitle < out[j].ShowTitle })
	return out
}

// HasOrder сообщает, есть ли заказ по спектаклю.
func (s *Store) HasOrder(showID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.st.Orders[showID]
	return ok
}

// RecordOrder атомарно фиксирует заказ по спектаклю и снимает его с
// отслеживания. Повторный вызов для того же спектакля возвращает
// ErrAlreadyOrdered: так соблюдается правило «один заказ на спектакль».
func (s *Store) RecordOrder(showID, note string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Orders[showID]; ok {
		return ErrAlreadyOrdered
	}
	prevWatch, hadWatch := s.st.Watches[showID]
	s.st.Orders[showID] = Order{ShowID: showID, CreatedAt: now, Note: note}
	delete(s.st.Watches, showID)
	if err := s.saveLocked(); err != nil {
		delete(s.st.Orders, showID)
		if hadWatch {
			s.st.Watches[showID] = prevWatch
		}
		return err
	}
	return nil
}

// ClearOrder снимает отметку о заказе (например, заказ аннулирован вручную).
func (s *Store) ClearOrder(showID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, ok := s.st.Orders[showID]
	if !ok {
		return ErrNotFound
	}
	delete(s.st.Orders, showID)
	if err := s.saveLocked(); err != nil {
		s.st.Orders[showID] = prev
		return err
	}
	return nil
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".state-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}
