package feed

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

var ErrAllFailed = errors.New("every user feed refresh failed")

type UserLister interface {
	ListActiveUserIDs(ctx context.Context, now time.Time) ([]uuid.UUID, error)
}

type RefreshFunc func(ctx context.Context, userID uuid.UUID) (bool, error)

func RefreshAllUsers(ctx context.Context, logger *slog.Logger, users UserLister, refresh RefreshFunc, perUserTimeout time.Duration) error {
	userIDs, err := users.ListActiveUserIDs(ctx, time.Now())
	if err != nil {
		return fmt.Errorf("list users: %w", err)
	}

	var refreshed, upToDate, failed int
	for _, userID := range userIDs {
		if err := ctx.Err(); err != nil {
			return err
		}
		userCtx, cancel := context.WithTimeout(ctx, perUserTimeout)
		changed, err := refresh(userCtx, userID)
		cancel()
		switch {
		case err != nil:
			failed++
			logger.Error("Refresh user feed failed", "user_id", userID, "err", err)
		case changed:
			refreshed++
		default:
			upToDate++
		}
	}

	logger.Info("Feed refresh finished", "users", len(userIDs), "refreshed", refreshed, "up_to_date", upToDate, "failed", failed)
	if len(userIDs) > 0 && failed == len(userIDs) {
		return ErrAllFailed
	}
	return nil
}
