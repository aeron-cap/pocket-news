package main

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func setTokenRequest(remoteAddr, forwardedFor string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/set-token", nil)
	if remoteAddr != "" {
		r.RemoteAddr = remoteAddr
	}
	if forwardedFor != "" {
		r.Header.Set("X-Forwarded-For", forwardedFor)
	}
	return r
}

func TestSetTokenRateLimiter(t *testing.T) {
	limiter := newRateLimiter(setTokenRateLimit, setTokenRateWindow)
	handler := limiter.handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	const ip = "203.0.113.10:1234"
	for i := 1; i <= 10; i++ {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, setTokenRequest(ip, ""))
		if w.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200", i, w.Code)
		}
	}

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, setTokenRequest(ip, ""))
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("11th request: status = %d, want 429", w.Code)
	}
	retryAfter, err := strconv.Atoi(w.Header().Get("Retry-After"))
	if err != nil || retryAfter < 1 || retryAfter > 60 {
		t.Fatalf("Retry-After = %q (err %v), want seconds in 1..60", w.Header().Get("Retry-After"), err)
	}

	w = httptest.NewRecorder()
	handler.ServeHTTP(w, setTokenRequest("198.51.100.7:1234", ""))
	if w.Code != http.StatusOK {
		t.Fatalf("different IP: status = %d, want 200", w.Code)
	}

	w = httptest.NewRecorder()
	handler.ServeHTTP(w, setTokenRequest("10.0.0.9:1234", "203.0.113.10, 10.0.0.9"))
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("XFF first hop = limited IP: status = %d, want 429", w.Code)
	}

	w = httptest.NewRecorder()
	handler.ServeHTTP(w, setTokenRequest(ip, "198.51.100.99, 203.0.113.10"))
	if w.Code != http.StatusOK {
		t.Fatalf("XFF first hop = other IP: status = %d, want 200", w.Code)
	}
}

func TestClientIP(t *testing.T) {
	for _, tc := range []struct {
		name       string
		remoteAddr string
		forwarded  string
		want       string
	}{
		{"XFF first hop", "10.0.0.1:9999", "203.0.113.5, 10.0.0.1", "203.0.113.5"},
		{"XFF single", "10.0.0.1:9999", "203.0.113.6", "203.0.113.6"},
		{"XFF whitespace trimmed", "10.0.0.1:9999", " 203.0.113.7 , 10.0.0.1", "203.0.113.7"},
		{"RemoteAddr host fallback", "192.0.2.44:5432", "", "192.0.2.44"},
		{"RemoteAddr without port fallback", "192.0.2.45", "", "192.0.2.45"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := clientIP(setTokenRequest(tc.remoteAddr, tc.forwarded)); got != tc.want {
				t.Fatalf("clientIP() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRoutesSetTokenRateLimit(t *testing.T) {
	handler := routes(newRootTestApp())

	const ip = "203.0.113.20:1234"
	for i := 1; i <= 10; i++ {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, setTokenRequest(ip, ""))
		if w.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d: status = 429, want limiter to allow it", i)
		}
	}

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, setTokenRequest(ip, ""))
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("11th request: status = %d, want 429", w.Code)
	}
	if got := w.Header().Get("Retry-After"); got == "" {
		t.Fatal("11th request: Retry-After header is empty, want a value")
	}

	w = httptest.NewRecorder()
	handler.ServeHTTP(w, setTokenRequest("198.51.100.8:1234", ""))
	if w.Code == http.StatusTooManyRequests {
		t.Fatal("different IP: status = 429, want limiter to allow it")
	}
}
