package logging

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func envFrom(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestConfigFromEnvDefaults(t *testing.T) {
	cfg, err := ConfigFromEnv(envFrom(nil))
	if err != nil {
		t.Fatalf("ConfigFromEnv() error = %v", err)
	}
	want := Config{Level: slog.LevelInfo, Format: FormatJSON}
	if cfg != want {
		t.Fatalf("ConfigFromEnv() = %+v, want %+v", cfg, want)
	}
}

func TestConfigFromEnvParsesValues(t *testing.T) {
	cfg, err := ConfigFromEnv(envFrom(map[string]string{
		"LOG_LEVEL":  " DEBUG ",
		"LOG_FORMAT": "Text",
		"APP_ENV":    " production ",
	}))
	if err != nil {
		t.Fatalf("ConfigFromEnv() error = %v", err)
	}
	want := Config{Level: slog.LevelDebug, Format: FormatText, Env: "production"}
	if cfg != want {
		t.Fatalf("ConfigFromEnv() = %+v, want %+v", cfg, want)
	}
}

func TestConfigFromEnvRejectsInvalidValues(t *testing.T) {
	cfg, err := ConfigFromEnv(envFrom(map[string]string{
		"LOG_LEVEL":  "verbose",
		"LOG_FORMAT": "xml",
	}))
	if err == nil {
		t.Fatal("ConfigFromEnv() error = nil, want an error")
	}
	for _, want := range []string{"LOG_LEVEL", "LOG_FORMAT"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
	if cfg.Level != slog.LevelInfo || cfg.Format != FormatJSON {
		t.Fatalf("ConfigFromEnv() = %+v, want defaults when values are invalid", cfg)
	}
}

func TestNewAddsServiceAttrs(t *testing.T) {
	var buf bytes.Buffer
	noPanic(t, func() {
		New(&buf, "api", Config{Level: slog.LevelInfo, Format: FormatJSON, Env: "production"}).Info("server started")
	})

	line := decodeOne(t, &buf)
	for key, want := range map[string]string{
		"msg":     "server started",
		"service": "api",
		"version": Version,
		"env":     "production",
	} {
		if line[key] != want {
			t.Errorf("%s = %v, want %q", key, line[key], want)
		}
	}
}

func TestNewOmitsEmptyEnv(t *testing.T) {
	var buf bytes.Buffer
	noPanic(t, func() {
		New(&buf, "refresh", Config{Level: slog.LevelInfo, Format: FormatJSON}).Info("run finished")
	})

	if _, ok := decodeOne(t, &buf)["env"]; ok {
		t.Fatal("env key present, want it omitted when APP_ENV is empty")
	}
}

func TestNewFiltersByLevel(t *testing.T) {
	var buf bytes.Buffer
	noPanic(t, func() {
		logger := New(&buf, "api", Config{Level: slog.LevelWarn, Format: FormatJSON})
		logger.Info("dropped")
		logger.Warn("kept")
	})

	if got := decodeOne(t, &buf)["msg"]; got != "kept" {
		t.Fatalf("msg = %v, want only the warn line", got)
	}
}

func TestNewTextFormat(t *testing.T) {
	var buf bytes.Buffer
	noPanic(t, func() {
		New(&buf, "api", Config{Level: slog.LevelInfo, Format: FormatText}).Info("server started")
	})

	out := buf.String()
	if !strings.HasPrefix(out, "time=") || !strings.Contains(out, "service=api") {
		t.Fatalf("text output = %q, want key=value format with service=api", out)
	}
}
