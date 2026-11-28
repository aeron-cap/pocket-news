package main

import (
	"net/http"
	"slices"

	"github.com/google/uuid"
)

const requestIDHeader = "X-Request-ID"

func newRequestID() string {
	return uuid.NewString()
}

func validRequestID(id string) bool {
	if len(id) < 1 || len(id) > 64 {
		return false
	}

	allowed := []byte{'-', '_', '.'}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || (slices.Contains(allowed, c))) {
			return false
		}
	}

	return true
}

func requestID(next http.Handler) http.Handler {
	// TODO(dev) #1b: Give every request an ID and put it where logs and clients can see it
	//   Goal: every log line written with r.Context() carries request_id, and the client
	//         gets the same ID back so a bug report can be matched to the logs.
	//   Steps: read the X-Request-ID header (requestIDHeader); if validRequestID rejects it,
	//          use newRequestID() instead; set it on the response header BEFORE calling next
	//          (headers can't change once the body starts); store it with logging.WithRequestID
	//          and call next with r.WithContext(ctx).
	//   Edge cases: missing header -> generate; invalid header -> generate, never echo the bad value.
	//   Tests: request_log_test.go (TestRequestID*)
	return next
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func newStatusRecorder(w http.ResponseWriter) *statusRecorder {
	return &statusRecorder{ResponseWriter: w}
}

func (rec *statusRecorder) WriteHeader(code int) {
	// TODO(dev) #2a: Remember the status code, then pass it on
	//   Goal: rec.status holds the status the client actually received.
	//   Edge cases: only the FIRST call counts (net/http ignores later ones, so should you);
	//               always forward to rec.ResponseWriter.
	//   Tests: request_log_test.go (TestStatusRecorder*)
	rec.ResponseWriter.WriteHeader(code)
}

func (rec *statusRecorder) Write(b []byte) (int, error) {
	// TODO(dev) #2b: Count the body bytes, then pass them on
	//   Goal: rec.bytes is the total body size written.
	//   Edge cases: a Write with no WriteHeader before it means status 200 (that's what net/http sends);
	//               add the n the inner Write returned, not len(b), so a short write is counted right.
	//   Tests: request_log_test.go (TestStatusRecorder*)
	return rec.ResponseWriter.Write(b)
}

func (rec *statusRecorder) Unwrap() http.ResponseWriter {
	return rec.ResponseWriter
}

func (a *app) accessLog(next http.Handler) http.Handler {
	// TODO(dev) #3: Write one log line per request after it finishes
	//   Goal: one line, message "http request", with these attributes:
	//         http.request.method (string), url.path (string), http.response.status_code (int),
	//         http.response.body.size (int), duration_ms (int64).
	//   Steps: note the start time; wrap w with newStatusRecorder; call next with the recorder;
	//          then log with r.Context() so request_id is attached.
	//   Level: status >= 500 -> Error; "/healthz" below 500 -> Debug (it's polled, it would drown the log);
	//          everything else -> Info. 4xx stays Info: client mistakes aren't our errors.
	//   Edge cases: the handler wrote nothing -> rec.status is 0, log 200;
	//               log r.URL.Path, never the full URL (query strings can carry secrets).
	//   Hint: a.logger.LogAttrs takes a level as an argument and typed slog.Attr values.
	//   Tests: request_log_test.go (TestAccessLog*)
	return next
}

func (a *app) recoverPanic(next http.Handler) http.Handler {
	// TODO(dev) #4: Turn a handler panic into a logged 500 instead of a dropped connection
	//   Goal: log message "panic recovered" at Error with attributes panic (the value as a string)
	//         and stack (the goroutine stack), then answer 500 if the response hasn't started.
	//   Steps: wrap w with newStatusRecorder so you can tell whether anything was written;
	//          defer a func that calls recover(); call next with the recorder.
	//   Edge cases: recover() == nil -> do nothing;
	//               http.ErrAbortHandler is net/http's "abort quietly" signal -> panic(it) again, don't log;
	//               the handler already wrote (rec.status != 0) -> log, but don't write a second response.
	//   Hint: fmt.Sprint turns any panic value into a string; runtime/debug has the stack.
	//   Tests: request_log_test.go (TestRecoverPanic*)
	return next
}
