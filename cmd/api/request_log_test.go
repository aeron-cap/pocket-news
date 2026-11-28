package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aeron-cap/news-aggregator/internal/logging"
)

func jsonLogApp(buf *bytes.Buffer) *app {
	return &app{logger: logging.New(buf, "api", logging.Config{Level: slog.LevelDebug, Format: logging.FormatJSON})}
}

func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(buf.Bytes()))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var line map[string]any
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			t.Fatalf("log line is not JSON: %v\n%s", err, sc.Text())
		}
		lines = append(lines, line)
	}
	return lines
}

func oneLogLine(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	lines := logLines(t, buf)
	if len(lines) != 1 {
		t.Fatalf("got %d log lines, want 1:\n%s", len(lines), buf.String())
	}
	return lines[0]
}

func serveCatchingPanic(t *testing.T, h http.Handler, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	defer func() {
		if v := recover(); v != nil {
			t.Fatalf("panic escaped the middleware: %v", v)
		}
	}()
	h.ServeHTTP(w, r)
}

func TestValidRequestID(t *testing.T) {
	tests := []struct {
		name string
		id   string
		want bool
	}{
		{"nginx", "0123456789abcdef0123456789abcdef", true},
		{"uuid", "3f2b8c1e-9d4a-4e6b-8c2d-1a2b3c4d5e6f", true},
		{"mixed", "Req_1.A-b", true},
		{"64 bytes", strings.Repeat("a", 64), true},
		{"empty", "", false},
		{"65 bytes", strings.Repeat("a", 65), false},
		{"space", "abc def", false},
		{"newline", "abc\ndef", false},
		{"quote", `abc"def`, false},
		{"slash", "abc/def", false},
		{"non-ascii", "abcé", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validRequestID(tt.id); got != tt.want {
				t.Errorf("validRequestID(%q) = %v, want %v", tt.id, got, tt.want)
			}
		})
	}
}

func serveRequestID(t *testing.T, incoming string) (ctxID string, w *httptest.ResponseRecorder) {
	t.Helper()
	h := requestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ctxID, _ = logging.RequestID(r.Context())
	}))
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if incoming != "" {
		r.Header.Set(requestIDHeader, incoming)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return ctxID, w
}

func TestRequestIDReusesValidHeader(t *testing.T) {
	const incoming = "0123456789abcdef0123456789abcdef"
	ctxID, w := serveRequestID(t, incoming)

	if ctxID != incoming {
		t.Errorf("context request ID = %q, want %q", ctxID, incoming)
	}
	if got := w.Header().Get(requestIDHeader); got != incoming {
		t.Errorf("response %s = %q, want %q", requestIDHeader, got, incoming)
	}
}

func TestRequestIDGeneratesWhenMissingOrInvalid(t *testing.T) {
	for name, incoming := range map[string]string{
		"missing":  "",
		"newline":  "abc\ninjected",
		"too long": strings.Repeat("a", 65),
	} {
		t.Run(name, func(t *testing.T) {
			ctxID, w := serveRequestID(t, incoming)

			if ctxID == "" || ctxID == incoming {
				t.Fatalf("context request ID = %q, want a newly generated ID", ctxID)
			}
			if !validRequestID(ctxID) {
				t.Errorf("generated ID %q fails validRequestID", ctxID)
			}
			if got := w.Header().Get(requestIDHeader); got != ctxID {
				t.Errorf("response %s = %q, want %q", requestIDHeader, got, ctxID)
			}
		})
	}
}

func TestRequestIDIsUniquePerRequest(t *testing.T) {
	first, _ := serveRequestID(t, "")
	second, _ := serveRequestID(t, "")
	if first == "" || first == second {
		t.Fatalf("request IDs = %q and %q, want two different IDs", first, second)
	}
}

func TestStatusRecorderDefaultsTo200OnWrite(t *testing.T) {
	rec := newStatusRecorder(httptest.NewRecorder())
	if _, err := rec.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if rec.status != http.StatusOK || rec.bytes != 5 {
		t.Fatalf("status=%d bytes=%d, want 200 and 5", rec.status, rec.bytes)
	}
}

func TestStatusRecorderKeepsFirstStatus(t *testing.T) {
	inner := httptest.NewRecorder()
	rec := newStatusRecorder(inner)
	rec.WriteHeader(http.StatusNotFound)
	rec.WriteHeader(http.StatusInternalServerError)
	rec.Write([]byte("ab"))
	rec.Write([]byte("cde"))

	if rec.status != http.StatusNotFound || rec.bytes != 5 {
		t.Fatalf("status=%d bytes=%d, want 404 and 5", rec.status, rec.bytes)
	}
	if inner.Code != http.StatusNotFound || inner.Body.String() != "abcde" {
		t.Fatalf("inner writer got status=%d body=%q, want 404 and %q", inner.Code, inner.Body.String(), "abcde")
	}
}

func TestStatusRecorderUnwrapReachesFlusher(t *testing.T) {
	inner := httptest.NewRecorder()
	if err := http.NewResponseController(newStatusRecorder(inner)).Flush(); err != nil {
		t.Fatalf("Flush through the recorder: %v", err)
	}
	if !inner.Flushed {
		t.Fatal("inner writer was not flushed")
	}
}

func TestAccessLogFields(t *testing.T) {
	var buf bytes.Buffer
	a := jsonLogApp(&buf)
	h := a.accessLog(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte("hello"))
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/sources?token=abc", nil))

	line := oneLogLine(t, &buf)
	for key, want := range map[string]any{
		"msg":                       "http request",
		"level":                     "INFO",
		"http.request.method":       "POST",
		"url.path":                  "/sources",
		"http.response.status_code": float64(201),
		"http.response.body.size":   float64(5),
	} {
		if line[key] != want {
			t.Errorf("%s = %v, want %v", key, line[key], want)
		}
	}
	if _, ok := line["duration_ms"].(float64); !ok {
		t.Errorf("duration_ms = %v, want a number", line["duration_ms"])
	}
	if strings.Contains(buf.String(), "token=abc") {
		t.Errorf("access log contains the query string: %s", buf.String())
	}
}

func TestAccessLogDefaultsTo200WhenNothingWritten(t *testing.T) {
	var buf bytes.Buffer
	a := jsonLogApp(&buf)
	a.accessLog(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/today", nil))

	if got := oneLogLine(t, &buf)["http.response.status_code"]; got != float64(200) {
		t.Fatalf("http.response.status_code = %v, want 200", got)
	}
}

func TestAccessLogLevels(t *testing.T) {
	tests := []struct {
		path   string
		status int
		level  string
	}{
		{"/today", http.StatusOK, "INFO"},
		{"/today", http.StatusNotFound, "INFO"},
		{"/today", http.StatusInternalServerError, "ERROR"},
		{"/healthz", http.StatusOK, "DEBUG"},
		{"/healthz", http.StatusServiceUnavailable, "ERROR"},
	}
	for _, tt := range tests {
		t.Run(tt.path+" "+http.StatusText(tt.status), func(t *testing.T) {
			var buf bytes.Buffer
			a := jsonLogApp(&buf)
			a.accessLog(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
			})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, tt.path, nil))

			if got := oneLogLine(t, &buf)["level"]; got != tt.level {
				t.Fatalf("level = %v, want %s", got, tt.level)
			}
		})
	}
}

func TestRecoverPanicReturns500(t *testing.T) {
	var buf bytes.Buffer
	a := jsonLogApp(&buf)
	h := a.recoverPanic(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	w := httptest.NewRecorder()
	serveCatchingPanic(t, h, w, httptest.NewRequest(http.MethodGet, "/today", nil))

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
	line := oneLogLine(t, &buf)
	if line["level"] != "ERROR" || line["msg"] != "panic recovered" || line["panic"] != "boom" {
		t.Errorf("log line = %v, want level ERROR, msg %q, panic %q", line, "panic recovered", "boom")
	}
	if stack, _ := line["stack"].(string); !strings.Contains(stack, "goroutine ") {
		t.Errorf("stack = %q, want a goroutine stack trace", stack)
	}
}

func TestRecoverPanicAfterResponseStarted(t *testing.T) {
	var buf bytes.Buffer
	a := jsonLogApp(&buf)
	h := a.recoverPanic(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("partial"))
		panic("late boom")
	}))
	w := httptest.NewRecorder()
	serveCatchingPanic(t, h, w, httptest.NewRequest(http.MethodGet, "/today", nil))

	if w.Code != http.StatusOK || w.Body.String() != "partial" {
		t.Errorf("status=%d body=%q, want the original 200 %q with nothing appended", w.Code, w.Body.String(), "partial")
	}
	if got := oneLogLine(t, &buf)["panic"]; got != "late boom" {
		t.Errorf("panic = %v, want %q", got, "late boom")
	}
}

func TestRecoverPanicRepanicsAbortHandler(t *testing.T) {
	var buf bytes.Buffer
	a := jsonLogApp(&buf)
	h := a.recoverPanic(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))

	func() {
		defer func() {
			v := recover()
			if err, _ := v.(error); !errors.Is(err, http.ErrAbortHandler) {
				t.Errorf("recovered %v, want http.ErrAbortHandler to be re-panicked", v)
			}
		}()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/today", nil))
	}()

	if buf.Len() != 0 {
		t.Errorf("logged an intentional abort: %s", buf.String())
	}
}

func TestRecoverPanicPassesThrough(t *testing.T) {
	var buf bytes.Buffer
	a := jsonLogApp(&buf)
	h := a.recoverPanic(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("ok"))
	}))
	w := httptest.NewRecorder()
	serveCatchingPanic(t, h, w, httptest.NewRequest(http.MethodGet, "/today", nil))

	if w.Code != http.StatusOK || w.Body.String() != "ok" || buf.Len() != 0 {
		t.Fatalf("status=%d body=%q logs=%q, want an untouched 200 and no logs", w.Code, w.Body.String(), buf.String())
	}
}

func TestRoutesLogRequestWithRequestID(t *testing.T) {
	const incoming = "0123456789abcdef0123456789abcdef"
	var buf bytes.Buffer
	a := jsonLogApp(&buf)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/no-such-route", nil)
	r.Header.Set(requestIDHeader, incoming)
	routes(a).ServeHTTP(w, r)

	if got := w.Header().Get(requestIDHeader); got != incoming {
		t.Errorf("response %s = %q, want %q", requestIDHeader, got, incoming)
	}
	line := oneLogLine(t, &buf)
	if line["msg"] != "http request" || line["request_id"] != incoming || line["http.response.status_code"] != float64(404) {
		t.Errorf("log line = %v, want msg %q, request_id %q, status 404", line, "http request", incoming)
	}
}
