package main

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	defaultListenAddr     = "127.0.0.1:6767"
	defaultFrontendDir    = "frontend/dist"
	hstsHeaderValue       = "max-age=31536000"
	immutableCacheControl = "public, max-age=31536000, immutable"
)

func listenAddr() string {
	if addr := os.Getenv("ADDR"); addr != "" {
		return addr
	}
	if port := os.Getenv("PORT"); port != "" {
		return ":" + port
	}
	return defaultListenAddr
}

func frontendDir() string {
	if dir := os.Getenv("FRONTEND_DIR"); dir != "" {
		return dir
	}
	return defaultFrontendDir
}

func rootHandler(a *app, dir string) http.Handler {
	if dir == "" {
		dir = frontendDir()
	}
	api := routes(a)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", hstsHeaderValue)

		switch {
		case r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/"):
			stripped := strings.TrimPrefix(r.URL.Path, "/api")
			if stripped == "" {
				stripped = "/"
			}
			req := r.Clone(r.Context())
			req.URL.Path = stripped
			req.URL.RawPath = ""
			api.ServeHTTP(w, req)
		case r.URL.Path == "/healthz" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
			api.ServeHTTP(w, r)
		default:
			serveStatic(w, r, dir)
		}
	})
}

func serveStatic(w http.ResponseWriter, r *http.Request, dir string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}

	cleaned := path.Clean("/" + r.URL.Path)
	name := strings.TrimPrefix(cleaned, "/")
	if name == "" {
		name = "index.html"
	}
	filePath := filepath.Join(dir, filepath.FromSlash(name))

	if info, err := os.Stat(filePath); err == nil && !info.IsDir() {
		serveStaticFile(w, r, filePath, cleaned)
		return
	} else if err == nil && info.IsDir() {
		indexPath := filepath.Join(filePath, "index.html")
		if info, err := os.Stat(indexPath); err == nil && !info.IsDir() {
			serveStaticFile(w, r, indexPath, cleaned)
			return
		}
	}

	if path.Ext(cleaned) != "" {
		http.NotFound(w, r)
		return
	}
	indexPath := filepath.Join(dir, "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		http.NotFound(w, r)
		return
	}
	serveStaticFile(w, r, indexPath, "/index.html")
}

func serveStaticFile(w http.ResponseWriter, r *http.Request, filePath, urlPath string) {
	if strings.HasPrefix(urlPath, "/assets/") {
		w.Header().Set("Cache-Control", immutableCacheControl)
	}
	f, err := os.Open(filePath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}
