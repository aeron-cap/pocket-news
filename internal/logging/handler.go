package logging

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
)

type ContextHandler struct {
	inner slog.Handler
}

func NewContextHandler(inner slog.Handler) *ContextHandler {
	return &ContextHandler{inner: inner}
}

func (h *ContextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h *ContextHandler) Handle(ctx context.Context, r slog.Record) error {
	if ctx == nil {
		return h.inner.Handle(ctx, r)
	}

	var extra []slog.Attr

	userID, ok := UserID(ctx)
	if ok && userID != uuid.Nil && !hasAttr(r, "user_id") {
		extra = append(extra, slog.String("user_id", userID.String()))
	}

	requestID, ok := RequestID(ctx)
	if ok && requestID != "" && !hasAttr(r, "request_id") {
		extra = append(extra, slog.String("request_id", requestID))
	}

	r.AddAttrs(extra...)

	return h.inner.Handle(ctx, r)
}

func (h *ContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &ContextHandler{inner: h.inner.WithAttrs(attrs)}
}

func (h *ContextHandler) WithGroup(name string) slog.Handler {
	return &ContextHandler{inner: h.inner.WithGroup(name)}
}

func hasAttr(r slog.Record, key string) bool {
	found := false
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			found = true
			return false
		}
		return true
	})
	return found
}
