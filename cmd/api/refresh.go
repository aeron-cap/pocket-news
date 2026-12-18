package main

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/aeron-cap/news-aggregator/internal/feed"
	"github.com/google/uuid"
)

const (
	_feedRefreshInterval       = time.Hour
	_feedRefreshPerUserTimeout = time.Minute
	_feedRefreshHour           = 6
	_feedRefreshCronEnv        = "FEED_REFRESH_CRON"
)

func feedRefreshCronEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(_feedRefreshCronEnv))) {
	case "true", "1", "on":
		return true
	default:
		return false
	}
}

func refreshDue(now, lastRun time.Time) bool {
	dueAt := time.Date(now.Year(), now.Month(), now.Day(), _feedRefreshHour, 0, 0, 0, now.Location())
	if now.Before(dueAt) {
		return false
	}
	return lastRun.IsZero() || lastRun.Before(dueAt)
}

func (a *app) scheduleFeedRefresh(ctx context.Context) {
	runFeedRefreshScheduler(ctx, a.logger, _feedRefreshInterval, time.Now, func(ctx context.Context) error {
		return feed.RefreshAllUsers(ctx, a.logger, a.store, func(ctx context.Context, userID uuid.UUID) (bool, error) {
			return feed.CreateFeed(ctx, a.store, userID)
		}, _feedRefreshPerUserTimeout)
	})
}

func runFeedRefreshScheduler(ctx context.Context, logger *slog.Logger, interval time.Duration, now func() time.Time, refresh func(ctx context.Context) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var lastRun time.Time
	for {
		if ctx.Err() != nil {
			return
		}
		if refreshDue(now(), lastRun) {
			logger.InfoContext(ctx, "Starting scheduled feed refresh")
			err := refresh(ctx)
			lastRun = now()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				logger.ErrorContext(ctx, "Scheduled feed refresh failed", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
