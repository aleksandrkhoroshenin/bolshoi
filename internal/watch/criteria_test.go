package watch

import (
	"testing"
	"time"

	"github.com/aleksandrkhoroshenin/bolshoi/internal/model"
)

var perf = model.Performance{
	ID: "p1", ShowID: "s1", Title: "Тестовый балет",
	Start: time.Date(2026, 12, 30, 19, 0, 0, 0, Moscow),
}

func seat(cat, row string, n, price int) model.Seat {
	return model.Seat{Category: cat, Sector: cat, Row: row, Number: n, Price: price}
}

func avail(seats ...model.Seat) model.Availability {
	return model.Availability{PerformanceID: "p1", Seats: seats}
}

func TestFindPrefersCheapestAdjacentPair(t *testing.T) {
	a := avail(
		seat("Партер", "3", 10, 15000), seat("Партер", "3", 11, 15000),
		seat("Амфитеатр", "1", 5, 8000), seat("Амфитеатр", "1", 6, 8000),
		seat("Ярус 3", "2", 1, 3000), seat("Ярус 3", "2", 7, 3000), // не рядом
	)
	m, ok := Criteria{Budget: 20000}.Find(perf, a)
	if !ok || !m.Adjacent || m.Total != 16000 || m.Seats[0].Category != "Амфитеатр" {
		t.Fatalf("ждали Амфитеатр рядом за 16000, получили %+v ok=%v", m, ok)
	}
}

func TestFindFallsBackToNonAdjacentWhenAllowed(t *testing.T) {
	a := avail(seat("Ярус 3", "2", 1, 3000), seat("Ярус 3", "2", 7, 3500))
	m, ok := Criteria{Budget: 7000}.Find(perf, a)
	if !ok || m.Adjacent || m.Total != 6500 {
		t.Fatalf("ждали 2 места не рядом за 6500, получили %+v ok=%v", m, ok)
	}
	if _, ok := (Criteria{Budget: 7000, RequireAdjacent: true}).Find(perf, a); ok {
		t.Fatal("с RequireAdjacent места не рядом не подходят")
	}
}

func TestFindRespectsBudgetForBothSeats(t *testing.T) {
	a := avail(seat("Партер", "1", 1, 10000), seat("Партер", "1", 2, 10001))
	if _, ok := (Criteria{Budget: 20000}).Find(perf, a); ok {
		t.Fatal("20001 ₽ за пару не укладывается в бюджет 20000")
	}
	if _, ok := (Criteria{Budget: 20001}).Find(perf, a); !ok {
		t.Fatal("20001 ₽ укладывается в бюджет 20001")
	}
	if _, ok := (Criteria{}).Find(perf, a); !ok {
		t.Fatal("без бюджета любая пара подходит")
	}
}

func TestFindFiltersCategories(t *testing.T) {
	a := avail(
		seat("Партер", "1", 1, 10000), seat("Партер", "1", 2, 10000),
		seat("Ярус 4", "1", 1, 2000), seat("Ярус 4", "1", 2, 2000),
	)
	m, ok := Criteria{Categories: []string{" партер "}}.Find(perf, a)
	if !ok || m.Seats[0].Category != "Партер" {
		t.Fatalf("ждали Партер, получили %+v", m)
	}
	if _, ok := (Criteria{Categories: []string{"Ложа"}}).Find(perf, a); ok {
		t.Fatal("мест в ложе нет")
	}
}

func TestFindNeedsTwoSeats(t *testing.T) {
	if _, ok := (Criteria{}).Find(perf, avail(seat("Партер", "1", 1, 100))); ok {
		t.Fatal("одного места мало")
	}
}

func TestDateMatchesUsesMoscowDay(t *testing.T) {
	late := perf
	late.Start = time.Date(2026, 12, 30, 22, 30, 0, 0, time.UTC) // 31.12 01:30 МСК
	c := Criteria{Dates: []time.Time{time.Date(2026, 12, 31, 0, 0, 0, 0, Moscow)}}
	if !c.DateMatches(late) {
		t.Fatal("показ 31.12 по Москве должен подойти")
	}
	if c.DateMatches(perf) {
		t.Fatal("показ 30.12 не должен подойти")
	}
	if !(Criteria{}).DateMatches(perf) {
		t.Fatal("без дат подходит любой показ")
	}
}
