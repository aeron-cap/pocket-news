package logging

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
)

var Version = "dev"

type Format string

const (
	FormatJSON Format = "json"
	FormatText Format = "text"
)

type Config struct {
	Level  slog.Level
	Format Format
	Env    string
}

func ConfigFromEnv(getenv func(string) string) (Config, error) {
	cfg := Config{
		Level:  slog.LevelInfo,
		Format: FormatJSON,
		Env:    strings.TrimSpace(getenv("APP_ENV")),
	}

	var errs []error
	if raw := strings.TrimSpace(getenv("LOG_LEVEL")); raw != "" {
		var level slog.Level
		if err := level.UnmarshalText([]byte(raw)); err != nil {
			errs = append(errs, fmt.Errorf("LOG_LEVEL %q: want debug, info, warn or error", raw))
		} else {
			cfg.Level = level
		}
	}

	switch format := Format(strings.ToLower(strings.TrimSpace(getenv("LOG_FORMAT")))); format {
	case "":
	case FormatJSON, FormatText:
		cfg.Format = format
	default:
		errs = append(errs, fmt.Errorf("LOG_FORMAT %q: want json or text", format))
	}

	return cfg, errors.Join(errs...)
}

func New(w io.Writer, service string, cfg Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.Level, ReplaceAttr: redactAttr}

	var handler slog.Handler
	if cfg.Format == FormatText {
		handler = slog.NewTextHandler(w, opts)
	} else {
		handler = slog.NewJSONHandler(w, opts)
	}

	attrs := []slog.Attr{
		slog.String("service", service),
		slog.String("version", Version),
	}
	if cfg.Env != "" {
		attrs = append(attrs, slog.String("env", cfg.Env))
	}

	return slog.New(NewContextHandler(handler.WithAttrs(attrs)))
}
