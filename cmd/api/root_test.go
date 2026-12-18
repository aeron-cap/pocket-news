package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListenAddrPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name string
		addr string
		port string
		want string
	}{
		{"ADDR wins over PORT", "127.0.0.1:9999", "8080", "127.0.0.1:9999"},
		{"ADDR only", "0.0.0.0:1234", "", "0.0.0.0:1234"},
		{"PORT only", "", "8080", ":8080"},
		{"default when both unset", "", "", "127.0.0.1:6767"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ADDR", tc.addr)
			t.Setenv("PORT", tc.port)
			if got := listenAddr(); got != tc.want {
				t.Fatalf("listenAddr() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFrontendDir(t *testing.T) {
	t.Run("FRONTEND_DIR set", func(t *testing.T) {
		t.Setenv("FRONTEND_DIR", "/srv/frontend")
		if got := frontendDir(); got != "/srv/frontend" {
			t.Fatalf("frontendDir() = %q, want /srv/frontend", got)
		}
	})
	t.Run("default when unset", func(t *testing.T) {
		t.Setenv("FRONTEND_DIR", "")
		if got := frontendDir(); got != "frontend/dist" {
			t.Fatalf("frontendDir() = %q, want frontend/dist", got)
		}
	})
}

func newRootTestApp() *app {
	return &app{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

const rootTestIndexHTML = "<!doctype html><html><title>pocket-news test app</title></html>"

func writeRootTestFrontend(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(rootTestIndexHTML), 0o644); err != nil {
		t.Fatal(err)
	}
	assets := filepath.Join(dir, "assets")
	if err := os.MkdirAll(assets, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assets, "app-abc123.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func serveRootRequest(handler http.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestRootHandlerServesFrontendAndAPI(t *testing.T) {
	handler := rootHandler(newRootTestApp(), writeRootTestFrontend(t))

	t.Run("GET / serves index.html", func(t *testing.T) {
		w := serveRootRequest(handler, http.MethodGet, "/")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "pocket-news test app") {
			t.Fatalf("body = %q, want index.html content", w.Body.String())
		}
	})

	t.Run("asset serves file with immutable cache header", func(t *testing.T) {
		w := serveRootRequest(handler, http.MethodGet, "/assets/app-abc123.js")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "console.log(1)") {
			t.Fatalf("body = %q, want asset content", w.Body.String())
		}
		if got := w.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
			t.Fatalf("Cache-Control = %q, want immutable", got)
		}
	})

	t.Run("SPA fallback serves index.html for non-file paths", func(t *testing.T) {
		w := serveRootRequest(handler, http.MethodGet, "/some/spa/route")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "pocket-news test app") {
			t.Fatalf("body = %q, want index.html content", w.Body.String())
		}
	})

	t.Run("GET /healthz at root", func(t *testing.T) {
		w := serveRootRequest(handler, http.MethodGet, "/healthz")
		if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "OK" {
			t.Fatalf("status = %d body = %q, want 200 OK", w.Code, w.Body.String())
		}
	})

	t.Run("GET /api/healthz via prefix strip", func(t *testing.T) {
		w := serveRootRequest(handler, http.MethodGet, "/api/healthz")
		if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "OK" {
			t.Fatalf("status = %d body = %q, want 200 OK", w.Code, w.Body.String())
		}
	})

	t.Run("GET /api/sources without session is 401", func(t *testing.T) {
		w := serveRootRequest(handler, http.MethodGet, "/api/sources")
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401; body: %s", w.Code, w.Body.String())
		}
	})

	t.Run("unknown /api/* is 404 from API mux, not HTML", func(t *testing.T) {
		w := serveRootRequest(handler, http.MethodGet, "/api/unknown")
		if w.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404; body: %s", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "pocket-news test app") {
			t.Fatalf("body = %q, must not be index.html fallback", w.Body.String())
		}
		if ct := w.Header().Get("Content-Type"); strings.Contains(ct, "text/html") {
			t.Fatalf("Content-Type = %q, want non-HTML 404", ct)
		}
	})

	t.Run("POST / is 404", func(t *testing.T) {
		w := serveRootRequest(handler, http.MethodPost, "/")
		if w.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404; body: %s", w.Code, w.Body.String())
		}
	})

	t.Run("HEAD / serves headers without body", func(t *testing.T) {
		w := serveRootRequest(handler, http.MethodHead, "/")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
		}
		if w.Body.Len() != 0 {
			t.Fatalf("body = %q, want empty for HEAD", w.Body.String())
		}
	})

	t.Run("missing asset file is 404, not HTML", func(t *testing.T) {
		w := serveRootRequest(handler, http.MethodGet, "/assets/missing-xyz.js")
		if w.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404; body: %s", w.Code, w.Body.String())
		}
	})

	t.Run("HSTS header on root handler responses", func(t *testing.T) {
		for _, path := range []string{"/", "/healthz", "/api/healthz", "/api/unknown"} {
			w := serveRootRequest(handler, http.MethodGet, path)
			if got := w.Header().Get("Strict-Transport-Security"); got != "max-age=31536000" {
				t.Fatalf("GET %s: Strict-Transport-Security = %q, want max-age=31536000", path, got)
			}
		}
	})
}

func TestRootHandlerWithMissingStaticDirStillServesAPI(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	handler := rootHandler(newRootTestApp(), missing)

	for _, tc := range []struct {
		path string
		want int
	}{
		{"/healthz", http.StatusOK},
		{"/api/healthz", http.StatusOK},
		{"/api/sources", http.StatusUnauthorized},
		{"/", http.StatusNotFound},
		{"/some/spa/route", http.StatusNotFound},
	} {
		w := serveRootRequest(handler, http.MethodGet, tc.path)
		if w.Code != tc.want {
			t.Fatalf("GET %s status = %d, want %d; body: %s", tc.path, w.Code, tc.want, w.Body.String())
		}
	}
}
