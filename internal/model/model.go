// Package model описывает данные, которые бот получает с сайта театра.
package model

import "time"

// Show — спектакль из афиши (без привязки к дате).
type Show struct {
	ID    string
	Title string
	URL   string
}

// Performance — конкретный показ спектакля в конкретную дату и время.
type Performance struct {
	ID     string
	ShowID string
	Title  string
	Start  time.Time
	Stage  string
	URL    string // страница выбора мест; её бот присылает в Telegram
}

// Seat — одно свободное место.
type Seat struct {
	ID       string
	Category string // категория/зона зала: «Партер», «Амфитеатр», «Ярус 1» и т.п.
	Sector   string
	Row      string
	Number   int
	Price    int // цена в рублях за одно место
}

// Availability — свободные места на показ в момент проверки.
type Availability struct {
	PerformanceID string
	Seats         []Seat
	CheckedAt     time.Time
}
