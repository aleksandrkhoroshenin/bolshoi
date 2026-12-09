package source

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// ProtectionKind — что именно встало на пути бота.
type ProtectionKind string

const (
	ProtectionCaptcha   ProtectionKind = "капча"
	ProtectionQueue     ProtectionKind = "виртуальная очередь"
	ProtectionAntiBot   ProtectionKind = "защита от ботов"
	ProtectionRateLimit ProtectionKind = "ограничение частоты запросов"
	ProtectionLogin     ProtectionKind = "требуется вход"
)

// ProtectionError означает, что сайт показал капчу, очередь или антибот.
// Бот такие страницы НЕ обходит: он останавливается и зовёт человека.
type ProtectionError struct {
	Kind   ProtectionKind
	URL    string
	Status int
	Detail string
}

func (e *ProtectionError) Error() string {
	return fmt.Sprintf("%s на %s (HTTP %d): %s", e.Kind, e.URL, e.Status, e.Detail)
}

// IsProtection достаёт ProtectionError из цепочки ошибок.
func IsProtection(err error) (*ProtectionError, bool) {
	var pe *ProtectionError
	ok := errors.As(err, &pe)
	return pe, ok
}

type marker struct {
	kind   ProtectionKind
	needle string
}

// Маркеры в теле ответа (сравнение без учёта регистра).
var bodyMarkers = []marker{
	{ProtectionCaptcha, "smartcaptcha"},
	{ProtectionCaptcha, "g-recaptcha"},
	{ProtectionCaptcha, "hcaptcha"},
	{ProtectionCaptcha, "cf-turnstile"},
	{ProtectionCaptcha, "captcha"},
	{ProtectionCaptcha, "капча"},
	{ProtectionCaptcha, "я не робот"},
	{ProtectionQueue, "queue-it"},
	{ProtectionQueue, "waiting room"},
	{ProtectionQueue, "waitingroom"},
	{ProtectionQueue, "виртуальная очередь"},
	{ProtectionQueue, "вы в очереди"},
	{ProtectionQueue, "место в очереди"},
	{ProtectionAntiBot, "ddos-guard"},
	{ProtectionAntiBot, "__qrator"},
	{ProtectionAntiBot, "qrator"},
	{ProtectionAntiBot, "/qrerror/"},
	{ProtectionAntiBot, "доступ к сайту"},
	{ProtectionAntiBot, "cf-chl"},
	{ProtectionAntiBot, "challenge-platform"},
	{ProtectionAntiBot, "just a moment..."},
	{ProtectionAntiBot, "checking your browser"},
	{ProtectionAntiBot, "проверка браузера"},
	{ProtectionAntiBot, "servicepipe"},
	{ProtectionAntiBot, "variti"},
}

// DetectProtection проверяет ответ сайта на признаки капчи, очереди и антибота.
// body — уже прочитанное тело ответа. Возвращает nil, если всё чисто.
func DetectProtection(resp *http.Response, body []byte) error {
	url := ""
	if resp.Request != nil && resp.Request.URL != nil {
		url = resp.Request.URL.String()
	}
	fail := func(k ProtectionKind, detail string) error {
		return &ProtectionError{Kind: k, URL: url, Status: resp.StatusCode, Detail: detail}
	}

	if resp.Header.Get("cf-mitigated") != "" {
		return fail(ProtectionAntiBot, "заголовок cf-mitigated")
	}
	server := strings.ToLower(resp.Header.Get("Server"))
	if resp.StatusCode >= 400 {
		for _, s := range []string{"ddos-guard", "cloudflare", "qrator", "servicepipe"} {
			if strings.Contains(server, s) {
				return fail(ProtectionAntiBot, "HTTP "+fmt.Sprint(resp.StatusCode)+" от "+server)
			}
		}
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return fail(ProtectionRateLimit, "HTTP 429")
	}
	if loc := strings.ToLower(resp.Header.Get("Location")); loc != "" {
		for _, m := range bodyMarkers {
			if strings.Contains(loc, m.needle) {
				return fail(m.kind, "редирект на "+loc)
			}
		}
	}

	// Ищем маркеры только в HTML/тексте: в JSON-данных слово «captcha»
	// может встретиться как обычное поле, это решим после разведки.
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if !strings.Contains(ct, "json") {
		lower := bytes.ToLower(body)
		for _, m := range bodyMarkers {
			if bytes.Contains(lower, []byte(m.needle)) {
				return fail(m.kind, "в странице найдено «"+m.needle+"»")
			}
		}
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return fail(ProtectionLogin, "HTTP 401")
	}
	return nil
}
