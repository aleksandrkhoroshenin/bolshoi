// Package source получает афишу и наличие мест с ticket.bolshoi.ru.
//
// Конкретный способ (HTML или JSON API) выбирается по итогам разведки сайта;
// остальной код работает через интерфейс Source.
package source

import (
	"context"

	"github.com/aleksandrkhoroshenin/bolshoi/internal/model"
)

// Source — только чтение публичных данных. Корзину и личный кабинет не трогает.
type Source interface {
	Shows(ctx context.Context) ([]model.Show, error)
	Performances(ctx context.Context, showID string) ([]model.Performance, error)
	Availability(ctx context.Context, p model.Performance) (model.Availability, error)
}
