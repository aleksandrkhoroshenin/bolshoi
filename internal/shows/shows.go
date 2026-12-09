// Package shows — источник списка спектаклей.
//
// Реальная реализация (ticket.bolshoi.ru) появится после разведки сайта;
// пока бот работает со StubSource.
package shows

import "context"

// Show — спектакль, доступный для выбора.
type Show struct {
	ID    string
	Title string
	Stage string // сцена, если известна
}

// Source отдаёт список спектаклей, которые можно отслеживать.
type Source interface {
	List(ctx context.Context) ([]Show, error)
}

// StubSource — заглушка с фиксированным списком.
type StubSource struct {
	Shows []Show
}

// NewStubSource возвращает заглушку с несколькими примерами.
func NewStubSource() *StubSource {
	return &StubSource{Shows: []Show{
		{ID: "stub-nutcracker", Title: "Щелкунчик (заглушка)", Stage: "Историческая сцена"},
		{ID: "stub-swan-lake", Title: "Лебединое озеро (заглушка)", Stage: "Историческая сцена"},
		{ID: "stub-boris", Title: "Борис Годунов (заглушка)", Stage: "Новая сцена"},
	}}
}

// List возвращает копию списка.
func (s *StubSource) List(context.Context) ([]Show, error) {
	return append([]Show(nil), s.Shows...), nil
}

// Find ищет спектакль по ID в списке.
func Find(list []Show, id string) (Show, bool) {
	for _, s := range list {
		if s.ID == id {
			return s, true
		}
	}
	return Show{}, false
}
