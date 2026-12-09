package source

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func resp(status int, hdr map[string]string) *http.Response {
	u, _ := url.Parse("https://ticket.bolshoi.ru/shows")
	r := &http.Response{StatusCode: status, Header: http.Header{}, Request: &http.Request{URL: u}}
	r.Header.Set("Content-Type", "text/html; charset=utf-8")
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	return r
}

func TestDetectProtectionFixtures(t *testing.T) {
	cases := []struct {
		file   string
		status int
		want   ProtectionKind // "" — защиты нет
	}{
		{"captcha_smartcaptcha.html", 200, ProtectionCaptcha},
		{"queue_waiting_room.html", 200, ProtectionQueue},
		{"ddos_guard.html", 200, ProtectionAntiBot},
		// Как отвечал ticket.bolshoi.ru при разведке 2026-12-09.
		{"qrator_challenge.html", 401, ProtectionAntiBot},
		{"qrator_forbidden.html", 403, ProtectionAntiBot},
		{"clean_page.html", 200, ""},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", "protection", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			err = DetectProtection(resp(tc.status, nil), body)
			pe, ok := IsProtection(err)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("ждали чистую страницу, получили %v", err)
				}
				return
			}
			if !ok || pe.Kind != tc.want {
				t.Fatalf("ждали %q, получили %v", tc.want, err)
			}
		})
	}
}

func TestDetectProtectionHeaders(t *testing.T) {
	cases := []struct {
		name   string
		status int
		hdr    map[string]string
		want   ProtectionKind
	}{
		{"429", 429, nil, ProtectionRateLimit},
		{"401 без маркеров", 401, nil, ProtectionLogin},
		{"qrator 401", 401, map[string]string{"Server": "QRATOR"}, ProtectionAntiBot},
		{"cloudflare challenge", 403, map[string]string{"cf-mitigated": "challenge"}, ProtectionAntiBot},
		{"ddos-guard 403", 403, map[string]string{"Server": "ddos-guard"}, ProtectionAntiBot},
		{"redirect to queue", 302, map[string]string{"Location": "https://queue-it.net/?c=bolshoi"}, ProtectionQueue},
		{"redirect to captcha", 302, map[string]string{"Location": "/showcaptcha?retpath=x"}, ProtectionCaptcha},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pe, ok := IsProtection(DetectProtection(resp(tc.status, tc.hdr), nil))
			if !ok || pe.Kind != tc.want {
				t.Fatalf("ждали %q, получили %+v", tc.want, pe)
			}
		})
	}
}

func TestDetectProtectionIgnoresJSONFields(t *testing.T) {
	r := resp(200, map[string]string{"Content-Type": "application/json"})
	if err := DetectProtection(r, []byte(`{"captchaEnabled":false,"seats":[]}`)); err != nil {
		t.Fatalf("JSON с полем captcha не должен считаться капчей: %v", err)
	}
}
