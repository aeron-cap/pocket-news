package logging

import (
	"log/slog"
	"strings"
)

const redacted = "[REDACTED]"

var redactedKeys = []string{
	"token",
	"password",
	"secret",
	"cookie",
	"authorization",
	"database_url",
	"pgpassword",
}
var redactedSuffixes = []string{
	"_token",
	"_password",
	"_secret",
}

func redactAttr(_ []string, a slog.Attr) slog.Attr {
	return replaceWithRedacted(a)
}

func replaceWithRedacted(a slog.Attr) slog.Attr {
	for _, key := range redactedKeys {
		if strings.EqualFold(a.Key, key) {
			return slog.String(a.Key, redacted)
		}
	}
	for _, suffix := range redactedSuffixes {
		if strings.HasSuffix(strings.ToLower(a.Key), suffix) {
			return slog.String(a.Key, redacted)
		}
	}

	return a
}
