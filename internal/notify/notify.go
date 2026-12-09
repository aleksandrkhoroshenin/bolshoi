// Package notify описывает, куда бот пишет человеку.
// Реализацию (Telegram) даёт пакет бота.
package notify

import "context"

// Notifier — отправка текстового сообщения Alex.
type Notifier interface {
	Notify(ctx context.Context, text string) error
}
