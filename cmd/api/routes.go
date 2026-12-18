package main

import "net/http"

func routes(app *app) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health)

	setTokenLimiter := newRateLimiter(setTokenRateLimit, setTokenRateWindow)
	mux.Handle("POST /set-token", setTokenLimiter.handler(http.HandlerFunc(app.setToken)))

	mux.Handle("GET /build-feed", app.requireSession(http.HandlerFunc(app.buildFeed)))
	mux.Handle("GET /today", app.requireSession(http.HandlerFunc(app.fetchFeed)))
	mux.Handle("POST /articles/{id}/read", app.requireSession(http.HandlerFunc(app.markAsRead)))

	mux.Handle("GET /interests", app.requireSession(http.HandlerFunc(app.fetchInterests)))
	mux.Handle("POST /change-interests", app.requireSession(http.HandlerFunc(app.updateInterests)))

	mux.Handle("GET /sources", app.requireSession(http.HandlerFunc(app.fetchSources)))
	mux.Handle("POST /sources", app.requireSession(http.HandlerFunc(app.insertSources)))
	mux.Handle("POST /change-sources", app.requireSession(http.HandlerFunc(app.updateSources)))

	// No CORS headers: nginx serves the frontend and API from one origin.
	return app.logging(http.NewCrossOriginProtection().Handler(mux))
}
