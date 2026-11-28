package logging

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestRedactAttr(t *testing.T) {
	tests := []struct {
		key    string
		groups []string
		hidden bool
	}{
		{key: "token", hidden: true},
		{key: "Password", hidden: true},
		{key: "SECRET", hidden: true},
		{key: "cookie", hidden: true},
		{key: "authorization", hidden: true},
		{key: "database_url", hidden: true},
		{key: "PGPASSWORD", hidden: true},
		{key: "session_token", hidden: true},
		{key: "db_password", hidden: true},
		{key: "client_secret", hidden: true},
		{key: "token", groups: []string{"http", "request"}, hidden: true},
		{key: "cookie_name"},
		{key: "token_expires_at"},
		{key: "user_id"},
		{key: "err"},
		{key: slog.MessageKey},
		{key: slog.LevelKey},
		{key: slog.TimeKey},
	}
	for _, tt := range tests {
		t.Run(strings.Join(append(tt.groups, tt.key), "."), func(t *testing.T) {
			var got slog.Attr
			noPanic(t, func() { got = redactAttr(tt.groups, slog.String(tt.key, "value")) })

			if got.Key != tt.key {
				t.Errorf("key = %q, want %q unchanged", got.Key, tt.key)
			}
			want := "value"
			if tt.hidden {
				want = redacted
			}
			if got.Value.String() != want {
				t.Errorf("value = %q, want %q", got.Value.String(), want)
			}
		})
	}
}

func TestNewRedactsSecrets(t *testing.T) {
	var buf bytes.Buffer
	noPanic(t, func() {
		New(&buf, "api", Config{Level: slog.LevelInfo, Format: FormatJSON}).Info("connect",
			"password", "hunter2",
			slog.Group("db", "database_url", "postgres://app:s3cret@db/news"),
			"cookie_name", "news_agg_session",
		)
	})

	out := buf.String()
	for _, secret := range []string{"hunter2", "s3cret"} {
		if strings.Contains(out, secret) {
			t.Errorf("output contains %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, "news_agg_session") {
		t.Errorf("output dropped a non-sensitive value: %s", out)
	}
}
