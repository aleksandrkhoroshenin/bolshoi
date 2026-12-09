// Package settings описывает настройки отслеживания спектакля и их валидацию.
package settings

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// MinInterval — минимальный интервал проверки, чтобы не нагружать сайт.
	MinInterval = 30 * time.Second
	// MaxInterval — разумный верхний предел интервала.
	MaxInterval = 24 * time.Hour
	// DefaultInterval — интервал по умолчанию.
	DefaultInterval = time.Minute
	// TicketsCount — бот всегда ищет ровно 2 билета.
	TicketsCount = 2
	// MaxBudgetRub — защита от опечаток при вводе бюджета (на 2 билета).
	MaxBudgetRub = 10_000_000

	dateLayout = "02.01.2006"
)

// Ошибки валидации.
var (
	ErrNoShow            = errors.New("не выбран спектакль")
	ErrBudgetNotPositive = errors.New("бюджет должен быть больше нуля")
	ErrBudgetTooLarge    = fmt.Errorf("бюджет не может превышать %d ₽", MaxBudgetRub)
	ErrIntervalTooShort  = fmt.Errorf("интервал не может быть меньше %s", MinInterval)
	ErrIntervalTooLong   = fmt.Errorf("интервал не может быть больше %s", MaxInterval)
	ErrDateInPast        = errors.New("дата уже прошла")
	ErrEmptyCategory     = errors.New("пустая категория мест")
)

// Watch — настройки отслеживания одного спектакля.
type Watch struct {
	ShowID    string `json:"show_id"`
	ShowTitle string `json:"show_title"`
	// BudgetRub — максимальная сумма за 2 билета вместе, в рублях.
	BudgetRub int `json:"budget_rub"`
	// Dates — допустимые даты (только день, в МСК). Пусто — любые.
	Dates []time.Time `json:"dates,omitempty"`
	// Categories — допустимые категории мест. Пусто — любые.
	Categories []string  `json:"categories,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// AnyDate сообщает, подходят ли любые даты.
func (w Watch) AnyDate() bool { return len(w.Dates) == 0 }

// AnyCategory сообщает, подходят ли любые категории.
func (w Watch) AnyCategory() bool { return len(w.Categories) == 0 }

// Validate проверяет настройки. now нужен для проверки, что даты не в прошлом.
func (w Watch) Validate(now time.Time) error {
	if strings.TrimSpace(w.ShowID) == "" {
		return ErrNoShow
	}
	if err := ValidateBudget(w.BudgetRub); err != nil {
		return err
	}
	today := truncateDay(now)
	for _, d := range w.Dates {
		if truncateDay(d).Before(today) {
			return fmt.Errorf("%s: %w", d.Format(dateLayout), ErrDateInPast)
		}
	}
	for _, c := range w.Categories {
		if strings.TrimSpace(c) == "" {
			return ErrEmptyCategory
		}
	}
	return nil
}

// ValidateBudget проверяет бюджет на 2 билета.
func ValidateBudget(rub int) error {
	switch {
	case rub <= 0:
		return ErrBudgetNotPositive
	case rub > MaxBudgetRub:
		return ErrBudgetTooLarge
	}
	return nil
}

// ValidateInterval проверяет интервал проверки.
func ValidateInterval(d time.Duration) error {
	switch {
	case d < MinInterval:
		return ErrIntervalTooShort
	case d > MaxInterval:
		return ErrIntervalTooLong
	}
	return nil
}

// ParseBudget разбирает бюджет вида «30000», «30 000», «30000 ₽», «30к».
func ParseBudget(s string) (int, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer(" ", "", " ", "", "₽", "", "руб.", "", "руб", "", "р.", "").Replace(s)
	mult := 1
	if strings.HasSuffix(s, "к") || strings.HasSuffix(s, "k") {
		mult = 1000
		s = strings.TrimSuffix(strings.TrimSuffix(s, "к"), "k")
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("не понял сумму %q: укажите число рублей, например 30000", s)
	}
	rub := n * mult
	if err := ValidateBudget(rub); err != nil {
		return 0, err
	}
	return rub, nil
}

// ParseInterval разбирает интервал: «45s», «2m», «90» (секунды), «1м», «30с».
func ParseInterval(s string) (time.Duration, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("сек", "s", "с", "s", "мин", "m", "м", "m", "ч", "h", " ", "").Replace(s)
	var d time.Duration
	if n, err := strconv.Atoi(s); err == nil {
		d = time.Duration(n) * time.Second
	} else {
		d, err = time.ParseDuration(s)
		if err != nil {
			return 0, fmt.Errorf("не понял интервал %q: например 45s, 2m или 90", s)
		}
	}
	if err := ValidateInterval(d); err != nil {
		return 0, err
	}
	return d, nil
}

// IsAny сообщает, означает ли ввод «любые».
func IsAny(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "любые", "любая", "любой", "все", "any", "-", "*":
		return true
	}
	return false
}

// ParseDates разбирает даты через запятую в формате ДД.ММ.ГГГГ или «любые».
// Возвращает nil для «любые». Даты нормализуются к началу дня в loc,
// сортируются и очищаются от повторов; даты в прошлом отклоняются.
func ParseDates(s string, now time.Time, loc *time.Location) ([]time.Time, error) {
	if IsAny(s) {
		return nil, nil
	}
	today := truncateDay(now.In(loc))
	seen := map[time.Time]bool{}
	var out []time.Time
	for _, part := range splitList(s) {
		d, err := time.ParseInLocation(dateLayout, part, loc)
		if err != nil {
			return nil, fmt.Errorf("не понял дату %q: нужен формат ДД.ММ.ГГГГ", part)
		}
		if d.Before(today) {
			return nil, fmt.Errorf("%s: %w", part, ErrDateInPast)
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("не указано ни одной даты; напишите даты или «любые»")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return out, nil
}

// ParseCategories разбирает категории мест через запятую или «любые».
func ParseCategories(s string) ([]string, error) {
	if IsAny(s) {
		return nil, nil
	}
	seen := map[string]bool{}
	var out []string
	for _, part := range splitList(s) {
		key := strings.ToLower(part)
		if !seen[key] {
			seen[key] = true
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return nil, ErrEmptyCategory
	}
	return out, nil
}

// FormatDates возвращает даты для показа пользователю.
func FormatDates(ds []time.Time) string {
	if len(ds) == 0 {
		return "любые"
	}
	parts := make([]string, len(ds))
	for i, d := range ds {
		parts[i] = d.Format(dateLayout)
	}
	return strings.Join(parts, ", ")
}

// FormatCategories возвращает категории для показа пользователю.
func FormatCategories(cs []string) string {
	if len(cs) == 0 {
		return "любые"
	}
	return strings.Join(cs, ", ")
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func truncateDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}
