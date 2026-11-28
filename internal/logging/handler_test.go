package logging

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"testing/slogtest"
	"time"

	"github.com/google/uuid"
)

var testUserID = uuid.MustParse("6f1c2a0e-8d4b-4f7a-9c3e-2b5d7e9f1a2c")

func newTestLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(NewContextHandler(slog.NewJSONHandler(buf, nil)))
}

func TestContextHandlerAddsRequestValues(t *testing.T) {
	var buf bytes.Buffer
	ctx := WithUserID(WithRequestID(context.Background(), "req-123"), testUserID)
	noPanic(t, func() { newTestLogger(&buf).InfoContext(ctx, "feed built") })

	line := decodeOne(t, &buf)
	if line["request_id"] != "req-123" {
		t.Errorf("request_id = %v, want req-123", line["request_id"])
	}
	if line["user_id"] != testUserID.String() {
		t.Errorf("user_id = %v, want %s", line["user_id"], testUserID)
	}
}

func TestContextHandlerWithoutRequestValues(t *testing.T) {
	var buf bytes.Buffer
	noPanic(t, func() { newTestLogger(&buf).InfoContext(context.Background(), "startup") })

	line := decodeOne(t, &buf)
	for _, key := range []string{"request_id", "user_id"} {
		if _, ok := line[key]; ok {
			t.Errorf("%s present, want it omitted when ctx has no value", key)
		}
	}
}

func TestContextHandlerSkipsZeroValues(t *testing.T) {
	var buf bytes.Buffer
	ctx := WithUserID(WithRequestID(context.Background(), ""), uuid.Nil)
	noPanic(t, func() { newTestLogger(&buf).InfoContext(ctx, "anonymous") })

	line := decodeOne(t, &buf)
	for _, key := range []string{"request_id", "user_id"} {
		if _, ok := line[key]; ok {
			t.Errorf("%s = %v, want it omitted for a zero value", key, line[key])
		}
	}
}

func TestContextHandlerNilContext(t *testing.T) {
	var buf bytes.Buffer
	h := NewContextHandler(slog.NewJSONHandler(&buf, nil))
	var ctx context.Context
	noPanic(t, func() {
		if err := h.Handle(ctx, slog.NewRecord(time.Now(), slog.LevelInfo, "no context", 0)); err != nil {
			t.Fatalf("Handle() error = %v", err)
		}
	})

	if got := decodeOne(t, &buf)["msg"]; got != "no context" {
		t.Fatalf("msg = %v, want the record written", got)
	}
}

func TestContextHandlerKeepsExplicitAttr(t *testing.T) {
	var buf bytes.Buffer
	ctx := WithUserID(context.Background(), testUserID)
	noPanic(t, func() { newTestLogger(&buf).InfoContext(ctx, "refresh user", "user_id", "explicit") })

	if n := strings.Count(buf.String(), `"user_id"`); n != 1 {
		t.Fatalf("user_id appears %d times in %s, want 1", n, buf.String())
	}
	if got := decodeOne(t, &buf)["user_id"]; got != "explicit" {
		t.Fatalf("user_id = %v, want the caller's value", got)
	}
}

func TestContextHandlerSurvivesWithAttrs(t *testing.T) {
	var buf bytes.Buffer
	ctx := WithRequestID(context.Background(), "req-456")
	noPanic(t, func() { newTestLogger(&buf).With("component", "cleanup").InfoContext(ctx, "tick") })

	line := decodeOne(t, &buf)
	if line["request_id"] != "req-456" || line["component"] != "cleanup" {
		t.Fatalf("line = %v, want request_id and component", line)
	}
}

func TestContextHandlerConformance(t *testing.T) {
	var buf bytes.Buffer
	h := NewContextHandler(slog.NewJSONHandler(&buf, nil))
	noPanic(t, func() {
		if err := slogtest.TestHandler(h, func() []map[string]any { return decodeLines(t, &buf) }); err != nil {
			t.Fatal(err)
		}
	})
}
