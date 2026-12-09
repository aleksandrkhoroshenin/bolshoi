package source

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// MinRequestGap — минимальная пауза между любыми двумя запросами к сайту.
const MinRequestGap = 2 * time.Second

const maxBody = 8 << 20

// PoliteClient делает GET-запросы по одному, с паузой между ними,
// и проверяет каждый ответ на капчу/очередь/антибот.
// Он не ставит куки обхода, не решает капчи и не подменяет браузерный отпечаток.
type PoliteClient struct {
	HTTP      *http.Client
	UserAgent string
	Gap       time.Duration

	mu   sync.Mutex
	last time.Time
	now  func() time.Time
	wait func(ctx context.Context, d time.Duration) error
}

// NewPoliteClient создаёт клиент с таймаутом и честным User-Agent.
func NewPoliteClient() *PoliteClient {
	return &PoliteClient{
		HTTP: &http.Client{
			Timeout: 20 * time.Second,
			// Редиректы не проходим молча: редирект на капчу или очередь
			// должен попасть в DetectProtection.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		UserAgent: "bolshoi-watch/0.1 (personal seat monitor)",
		Gap:       MinRequestGap,
	}
}

// Get возвращает тело ответа или ошибку (*ProtectionError, если сайт защищается).
func (c *PoliteClient) Get(ctx context.Context, url, accept string) ([]byte, error) {
	if err := c.throttle(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, err
	}
	if err := DetectProtection(resp, body); err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, fmt.Errorf("GET %s: неожиданный редирект %d на %s", url, resp.StatusCode, resp.Header.Get("Location"))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	return body, nil
}

func (c *PoliteClient) throttle(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now, wait := c.now, c.wait
	if now == nil {
		now = time.Now
	}
	if wait == nil {
		wait = sleepCtx
	}
	gap := c.Gap
	if gap < MinRequestGap {
		gap = MinRequestGap
	}
	if !c.last.IsZero() {
		if d := gap - now().Sub(c.last); d > 0 {
			if err := wait(ctx, d); err != nil {
				return err
			}
		}
	}
	c.last = now()
	return nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
