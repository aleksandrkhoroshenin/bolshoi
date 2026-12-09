package source

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPoliteClientSpacesRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>ok</html>"))
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	var waits []time.Duration
	c := NewPoliteClient()
	c.Gap = time.Second // ниже минимума — должен подняться до MinRequestGap
	c.now = func() time.Time { return now }
	c.wait = func(_ context.Context, d time.Duration) error { waits = append(waits, d); now = now.Add(d); return nil }

	for i := 0; i < 3; i++ {
		if _, err := c.Get(context.Background(), srv.URL, "text/html"); err != nil {
			t.Fatal(err)
		}
	}
	if len(waits) != 2 || waits[0] != MinRequestGap || waits[1] != MinRequestGap {
		t.Fatalf("ждали две паузы по %v, получили %v", MinRequestGap, waits)
	}
}

func TestPoliteClientStopsOnCaptchaRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/showcaptcha?retpath=/shows", http.StatusFound)
	}))
	defer srv.Close()
	_, err := NewPoliteClient().Get(context.Background(), srv.URL+"/shows", "")
	var pe *ProtectionError
	if !errors.As(err, &pe) || pe.Kind != ProtectionCaptcha {
		t.Fatalf("ждали ProtectionError(капча), получили %v", err)
	}
}
