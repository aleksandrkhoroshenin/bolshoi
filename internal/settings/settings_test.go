package settings

import (
	"errors"
	"testing"
	"time"
)

var msk = time.FixedZone("MSK", 3*60*60)

func fixedNow() time.Time { return time.Date(2026, 12, 9, 15, 0, 0, 0, msk) }

func TestParseBudget(t *testing.T) {
	cases := []struct {
		in      string
		want    int
		wantErr error
		anyErr  bool
	}{
		{in: "30000", want: 30000},
		{in: "30 000", want: 30000},
		{in: "30 000 ₽", want: 30000},
		{in: "30000 руб", want: 30000},
		{in: "30к", want: 30000},
		{in: "30k", want: 30000},
		{in: "0", wantErr: ErrBudgetNotPositive},
		{in: "-100", wantErr: ErrBudgetNotPositive},
		{in: "100000000", wantErr: ErrBudgetTooLarge},
		{in: "много", anyErr: true},
		{in: "", anyErr: true},
	}
	for _, c := range cases {
		got, err := ParseBudget(c.in)
		switch {
		case c.wantErr != nil:
			if !errors.Is(err, c.wantErr) {
				t.Errorf("ParseBudget(%q) err = %v, want %v", c.in, err, c.wantErr)
			}
		case c.anyErr:
			if err == nil {
				t.Errorf("ParseBudget(%q) = %d, want error", c.in, got)
			}
		default:
			if err != nil || got != c.want {
				t.Errorf("ParseBudget(%q) = %d, %v; want %d", c.in, got, err, c.want)
			}
		}
	}
}

func TestParseInterval(t *testing.T) {
	cases := []struct {
		in      string
		want    time.Duration
		wantErr error
		anyErr  bool
	}{
		{in: "30s", want: 30 * time.Second},
		{in: "30", want: 30 * time.Second},
		{in: "90", want: 90 * time.Second},
		{in: "2m", want: 2 * time.Minute},
		{in: "1m30s", want: 90 * time.Second},
		{in: "45 сек", want: 45 * time.Second},
		{in: "45с", want: 45 * time.Second},
		{in: "5 мин", want: 5 * time.Minute},
		{in: "1ч", want: time.Hour},
		{in: "29s", wantErr: ErrIntervalTooShort},
		{in: "10", wantErr: ErrIntervalTooShort},
		{in: "0", wantErr: ErrIntervalTooShort},
		{in: "-1m", wantErr: ErrIntervalTooShort},
		{in: "25h", wantErr: ErrIntervalTooLong},
		{in: "часто", anyErr: true},
	}
	for _, c := range cases {
		got, err := ParseInterval(c.in)
		switch {
		case c.wantErr != nil:
			if !errors.Is(err, c.wantErr) {
				t.Errorf("ParseInterval(%q) err = %v, want %v", c.in, err, c.wantErr)
			}
		case c.anyErr:
			if err == nil {
				t.Errorf("ParseInterval(%q) = %s, want error", c.in, got)
			}
		default:
			if err != nil || got != c.want {
				t.Errorf("ParseInterval(%q) = %s, %v; want %s", c.in, got, err, c.want)
			}
		}
	}
}

func TestValidateIntervalBoundary(t *testing.T) {
	if err := ValidateInterval(MinInterval); err != nil {
		t.Fatalf("ровно минимум должен проходить: %v", err)
	}
	if err := ValidateInterval(MinInterval - time.Nanosecond); !errors.Is(err, ErrIntervalTooShort) {
		t.Fatalf("меньше минимума должно отклоняться, got %v", err)
	}
}

func TestParseDates(t *testing.T) {
	now := fixedNow()

	got, err := ParseDates("любые", now, msk)
	if err != nil || got != nil {
		t.Fatalf("«любые» => %v, %v; want nil, nil", got, err)
	}

	got, err = ParseDates("31.12.2026, 09.12.2026; 31.12.2026", now, msk)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 unique dates, got %v", got)
	}
	if !got[0].Equal(time.Date(2026, 12, 9, 0, 0, 0, 0, msk)) || !got[1].Equal(time.Date(2026, 12, 31, 0, 0, 0, 0, msk)) {
		t.Fatalf("dates not sorted/normalized: %v", got)
	}

	if _, err := ParseDates("08.12.2026", now, msk); !errors.Is(err, ErrDateInPast) {
		t.Fatalf("past date: want ErrDateInPast, got %v", err)
	}
	for _, bad := range []string{"2026-12-31", "32.12.2026", "завтра", ", ,"} {
		if _, err := ParseDates(bad, now, msk); err == nil {
			t.Errorf("ParseDates(%q) want error", bad)
		}
	}
}

func TestParseCategories(t *testing.T) {
	got, err := ParseCategories("Любые")
	if err != nil || got != nil {
		t.Fatalf("«Любые» => %v, %v; want nil, nil", got, err)
	}
	got, err = ParseCategories("Партер, бельэтаж, партер ,Амфитеатр")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Партер", "бельэтаж", "Амфитеатр"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if _, err := ParseCategories(" , "); !errors.Is(err, ErrEmptyCategory) {
		t.Fatalf("empty: want ErrEmptyCategory, got %v", err)
	}
}

func TestWatchValidate(t *testing.T) {
	now := fixedNow()
	valid := Watch{ShowID: "123", ShowTitle: "Щелкунчик", BudgetRub: 30000}

	if err := valid.Validate(now); err != nil {
		t.Fatalf("valid watch: %v", err)
	}
	if !valid.AnyDate() || !valid.AnyCategory() {
		t.Fatal("пустые даты и категории означают «любые»")
	}

	w := valid
	w.ShowID = " "
	if err := w.Validate(now); !errors.Is(err, ErrNoShow) {
		t.Errorf("no show: got %v", err)
	}

	w = valid
	w.BudgetRub = 0
	if err := w.Validate(now); !errors.Is(err, ErrBudgetNotPositive) {
		t.Errorf("zero budget: got %v", err)
	}

	w = valid
	w.Dates = []time.Time{time.Date(2026, 12, 1, 0, 0, 0, 0, msk)}
	if err := w.Validate(now); !errors.Is(err, ErrDateInPast) {
		t.Errorf("past date: got %v", err)
	}

	w = valid
	w.Dates = []time.Time{time.Date(2026, 12, 9, 0, 0, 0, 0, msk)}
	if err := w.Validate(now); err != nil {
		t.Errorf("today must be allowed: %v", err)
	}

	w = valid
	w.Categories = []string{"Партер", ""}
	if err := w.Validate(now); !errors.Is(err, ErrEmptyCategory) {
		t.Errorf("empty category: got %v", err)
	}
}
