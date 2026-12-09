package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestFromEnvOK(t *testing.T) {
	c, err := FromEnv(env(map[string]string{
		"TELEGRAM_BOT_TOKEN":       "123:abc",
		"TELEGRAM_ALLOWED_USER_ID": "42",
		"CHECK_INTERVAL":           "45s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.AllowedUserID != 42 || c.DefaultInterval != 45*time.Second || c.DataPath != "data/state.json" {
		t.Fatalf("unexpected config: %+v", c)
	}
	if c.Location.String() != "Europe/Moscow" {
		t.Fatalf("location = %s", c.Location)
	}
}

func TestFromEnvErrors(t *testing.T) {
	_, err := FromEnv(env(map[string]string{
		"TELEGRAM_ALLOWED_USER_ID": "abc",
		"CHECK_INTERVAL":           "10s",
	}))
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{"TELEGRAM_BOT_TOKEN", "TELEGRAM_ALLOWED_USER_ID", "CHECK_INTERVAL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %s", err, want)
		}
	}
}
