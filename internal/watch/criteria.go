// Package watch решает, подходят ли найденные места под условия Alex.
package watch

import (
	"sort"
	"strings"
	"time"

	"github.com/aleksandrkhoroshenin/bolshoi/internal/model"
)

// SeatsWanted — сколько мест ищем: ровно два, на себя и спутника.
const SeatsWanted = 2

// Criteria — условия поиска, которые задаются в боте вместе со спектаклем.
type Criteria struct {
	ShowID string

	// Budget — максимум рублей за ОБА места вместе. 0 — без ограничения.
	Budget int

	// Dates — подходящие календарные дни (по московскому времени). Пусто — любые.
	Dates []time.Time

	// Categories — подходящие категории мест (без учёта регистра). Пусто — любые.
	Categories []string

	// RequireAdjacent — только два места рядом (один сектор, один ряд, соседние номера).
	RequireAdjacent bool
}

// Moscow — часовой пояс, в котором сравниваются даты показов.
var Moscow = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		return time.FixedZone("MSK", 3*60*60)
	}
	return loc
}()

// DateMatches сообщает, проходит ли показ по датам.
func (c Criteria) DateMatches(p model.Performance) bool {
	if len(c.Dates) == 0 {
		return true
	}
	y, m, d := p.Start.In(Moscow).Date()
	for _, want := range c.Dates {
		wy, wm, wd := want.In(Moscow).Date()
		if y == wy && m == wm && d == wd {
			return true
		}
	}
	return false
}

func (c Criteria) categoryMatches(s model.Seat) bool {
	if len(c.Categories) == 0 {
		return true
	}
	got := normalize(s.Category)
	for _, want := range c.Categories {
		if normalize(want) == got {
			return true
		}
	}
	return false
}

func normalize(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// Match — найденная подходящая пара мест.
type Match struct {
	Performance model.Performance
	Seats       []model.Seat
	Total       int
	Adjacent    bool
}

// Find выбирает лучшую пару мест на показ или возвращает false.
// Сначала ищет соседние места (самую дешёвую такую пару), затем,
// если соседство не обязательно, — просто два самых дешёвых места.
func (c Criteria) Find(p model.Performance, a model.Availability) (Match, bool) {
	if !c.DateMatches(p) {
		return Match{}, false
	}
	var seats []model.Seat
	for _, s := range a.Seats {
		if s.Price > 0 && c.categoryMatches(s) {
			seats = append(seats, s)
		}
	}
	if len(seats) < SeatsWanted {
		return Match{}, false
	}
	if pair, ok := cheapestAdjacent(seats); ok && c.withinBudget(pair) {
		return Match{Performance: p, Seats: pair, Total: total(pair), Adjacent: true}, true
	}
	if c.RequireAdjacent {
		return Match{}, false
	}
	sort.SliceStable(seats, func(i, j int) bool { return seats[i].Price < seats[j].Price })
	pair := seats[:SeatsWanted]
	if !c.withinBudget(pair) {
		return Match{}, false
	}
	return Match{Performance: p, Seats: append([]model.Seat(nil), pair...), Total: total(pair)}, true
}

func (c Criteria) withinBudget(pair []model.Seat) bool {
	return c.Budget <= 0 || total(pair) <= c.Budget
}

func total(seats []model.Seat) int {
	sum := 0
	for _, s := range seats {
		sum += s.Price
	}
	return sum
}

type rowKey struct{ category, sector, row string }

func cheapestAdjacent(seats []model.Seat) ([]model.Seat, bool) {
	rows := map[rowKey][]model.Seat{}
	for _, s := range seats {
		if s.Row == "" || s.Number <= 0 {
			continue
		}
		k := rowKey{normalize(s.Category), normalize(s.Sector), normalize(s.Row)}
		rows[k] = append(rows[k], s)
	}
	var best []model.Seat
	for _, row := range rows {
		sort.Slice(row, func(i, j int) bool { return row[i].Number < row[j].Number })
		for i := 0; i+1 < len(row); i++ {
			if row[i+1].Number != row[i].Number+1 {
				continue
			}
			pair := []model.Seat{row[i], row[i+1]}
			if best == nil || total(pair) < total(best) ||
				(total(pair) == total(best) && less(pair[0], best[0])) {
				best = pair
			}
		}
	}
	return best, best != nil
}

// less делает выбор детерминированным при равной цене.
func less(a, b model.Seat) bool {
	if a.Category != b.Category {
		return a.Category < b.Category
	}
	if a.Sector != b.Sector {
		return a.Sector < b.Sector
	}
	if a.Row != b.Row {
		return a.Row < b.Row
	}
	return a.Number < b.Number
}
