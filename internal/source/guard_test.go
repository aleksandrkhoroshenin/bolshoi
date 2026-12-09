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
		file string
		want ProtectionKind // "" — защиты нет
	}{
		{"captcha_smartcaptcha.html", ProtectionCaptcha},
		{"queue_waiting_room.html", ProtectionQueue},
		{"ddos_guard.html", ProtectionAntiBot},
		{"clean_page.html", ""},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", "protection", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			err = DetectProtection(resp(200, nil), body)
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
