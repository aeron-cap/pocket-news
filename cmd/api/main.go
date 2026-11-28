package main

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/aeron-cap/news-aggregator/internal/config"
	"github.com/aeron-cap/news-aggregator/internal/database"
	"github.com/aeron-cap/news-aggregator/internal/logging"
)

type app struct {
	store       *database.Store
	logger      *slog.Logger
	databaseURL string
}

const (
	_shutdownPeriod      = 15 * time.Second
	_shutdownHardPeriod  = 3 * time.Second
	_readinessDrainDelay = 5 * time.Second
)

var isShuttingDown atomic.Bool

func main() {
	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	envErr := config.LoadEnv(".env")
	logCfg, logCfgErr := logging.ConfigFromEnv(os.Getenv)
	logger := logging.New(os.Stdout, "api", logCfg)
	slog.SetDefault(logger)

	if err := errors.Join(envErr, logCfgErr); err != nil {
		logger.Error("load configuration failed", "err", err)
		os.Exit(1)
	}

	addr := cmp.Or(os.Getenv("ADDR"), "127.0.0.1:6767")
	if _, _, err := net.SplitHostPort(addr); err != nil {
		logger.Error("Invalid ADDR, expected host:port", "addr", addr, "err", err)
		os.Exit(1)
	}

	databaseURL := database.ConnectionURL()
	db, err := database.Open(sigCtx, databaseURL)
	if err != nil {
		logger.Error("Failed to open database", "err", err)
		os.Exit(1)
	}
	defer db.Close()

	app := &app{
		store:       database.NewStore(db),
		logger:      logger,
		databaseURL: databaseURL,
	}

	go app.cleanupExpiredSessions(sigCtx, _sessionCleanupInterval)

	mux := routes(app)

	ongoingCtx, stopOngoingGracefully := context.WithCancel(sigCtx)

	srv := &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 40 * time.Second,
		IdleTimeout:  60 * time.Second,
		BaseContext: func(_ net.Listener) context.Context {
			return ongoingCtx
		},
		ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		logger.Error("listen failed", "addr", addr, "err", err)
		os.Exit(1)
	}

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.Serve(ln)
	}()
	logger.Info("server listening", "addr", ln.Addr().String())

	select {
	case err := <-serveErr:
		logger.Error("serve failed", "err", err)
		os.Exit(1)
	case <-sigCtx.Done():
	}
	stop()
	isShuttingDown.Store(true)
	logger.Info("Received shutdown signal, shutting down.")

	time.Sleep(_readinessDrainDelay)
	logger.Info("Readiness check propagated, now waiting for ongoing requests to finish.")

	shutdownCtx, cancel := context.WithTimeout(ongoingCtx, _shutdownPeriod)
	defer cancel()
	err = srv.Shutdown(shutdownCtx)
	stopOngoingGracefully()
	if err != nil {
		logger.Warn("graceful shutdown timed out, cancelling remaining requests", "err", err)
		time.Sleep(_shutdownHardPeriod)
	}

	logger.Info("Server shut down gracefully.")
}
