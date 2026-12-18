package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestRefreshDue(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*60*60)
	at := func(day, hour, min int) time.Time {
		return time.Date(2026, 12, day, hour, min, 0, 0, loc)
	}

	tests := []struct {
		name    string
		now     time.Time
		lastRun time.Time
		want    bool
	}{
		{name: "before 06:00 with no run yet", now: at(16, 5, 59), lastRun: time.Time{}, want: false},
		{name: "before 06:00 after running yesterday", now: at(16, 5, 59), lastRun: at(15, 6, 30), want: false},
		{name: "at 06:00 with no run yet catches up", now: at(16, 6, 0), lastRun: time.Time{}, want: true},
		{name: "after 06:00 with no run yet catches up", now: at(16, 7, 0), lastRun: time.Time{}, want: true},
		{name: "after 06:00 run yesterday before slot", now: at(16, 7, 0), lastRun: at(15, 5, 0), want: true},
		{name: "already ran today at slot", now: at(16, 6, 0), lastRun: at(16, 6, 0), want: false},
		{name: "already ran today after slot", now: at(16, 18, 0), lastRun: at(16, 6, 30), want: false},
		{name: "next day due after today run", now: at(17, 7, 0), lastRun: at(16, 6, 30), want: true},
		{name: "next day before slot not yet due", now: at(17, 5, 0), lastRun: at(16, 6, 30), want: false},
		{name: "missed while asleep for a day", now: at(16, 9, 0), lastRun: at(14, 6, 5), want: true},
		{name: "missed while asleep before slot", now: at(16, 5, 0), lastRun: at(14, 6, 5), want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := refreshDue(tc.now, tc.lastRun); got != tc.want {
				t.Fatalf("refreshDue(%v, %v) = %v, want %v", tc.now, tc.lastRun, got, tc.want)
			}
		})
	}
}

func TestFeedRefreshCronEnabled(t *testing.T) {
	tests := []struct {
		value string
		want  bool
	}{
		{value: "", want: false},
		{value: "true", want: true},
		{value: "TRUE", want: true},
		{value: "1", want: true},
		{value: "on", want: true},
		{value: " On ", want: true},
		{value: "false", want: false},
		{value: "0", want: false},
		{value: "off", want: false},
		{value: "yes", want: false},
	}
	for _, tc := range tests {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv(_feedRefreshCronEnv, tc.value)
			if got := feedRefreshCronEnabled(); got != tc.want {
				t.Fatalf("feedRefreshCronEnabled() with %q = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}

func startFeedRefreshScheduler(now time.Time, interval time.Duration, refresh func(ctx context.Context) error) (context.CancelFunc, chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runFeedRefreshScheduler(ctx, discardLogger(), interval, func() time.Time { return now }, refresh)
		close(done)
	}()
	return cancel, done
}

func waitForSchedulerStop(t *testing.T, done chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("feed refresh scheduler did not stop")
	}
}

func TestFeedRefreshSchedulerRunsOnceWhenDue(t *testing.T) {
	now := time.Date(2026, 12, 16, 7, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	called := make(chan struct{}, 1)
	cancel, done := startFeedRefreshScheduler(now, 5*time.Millisecond, func(context.Context) error {
		calls.Add(1)
		select {
		case called <- struct{}{}:
		default:
		}
		return nil
	})
	t.Cleanup(cancel)

	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatal("refresh was not called when due")
	}
	time.Sleep(50 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("refresh called %d times, want 1", got)
	}
	cancel()
	waitForSchedulerStop(t, done)
}

func TestFeedRefreshSchedulerRunsOnceWhenDueDespiteError(t *testing.T) {
	now := time.Date(2026, 12, 16, 7, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	cancel, done := startFeedRefreshScheduler(now, 5*time.Millisecond, func(context.Context) error {
		calls.Add(1)
		return errors.New("refresh failed")
	})
	t.Cleanup(cancel)

	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if calls.Load() == 0 {
		t.Fatal("refresh was not called when due")
	}
	time.Sleep(50 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("refresh called %d times after error, want 1 (lastRun set on attempt)", got)
	}
	cancel()
	waitForSchedulerStop(t, done)
}

func TestFeedRefreshSchedulerDoesNotRunBefore0600(t *testing.T) {
	now := time.Date(2026, 12, 16, 5, 59, 0, 0, time.UTC)
	var calls atomic.Int32
	cancel, done := startFeedRefreshScheduler(now, 5*time.Millisecond, func(context.Context) error {
		calls.Add(1)
		return nil
	})
	t.Cleanup(cancel)

	time.Sleep(50 * time.Millisecond)
	if got := calls.Load(); got != 0 {
		t.Fatalf("refresh called %d times before 06:00, want 0", got)
	}
	cancel()
	waitForSchedulerStop(t, done)
}

func TestFeedRefreshSchedulerStopsOnCancel(t *testing.T) {
	now := time.Date(2026, 12, 16, 5, 0, 0, 0, time.UTC)
	cancel, done := startFeedRefreshScheduler(now, time.Hour, func(context.Context) error {
		t.Error("refresh called after cancel test setup")
		return nil
	})

	cancel()
	waitForSchedulerStop(t, done)
}

func TestFeedRefreshSchedulerReturnsWhenCancelledDuringRefresh(t *testing.T) {
	now := time.Date(2026, 12, 16, 7, 0, 0, 0, time.UTC)
	started := make(chan struct{}, 1)
	cancel, done := startFeedRefreshScheduler(now, time.Hour, func(ctx context.Context) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ctx.Err()
	})
	t.Cleanup(cancel)

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("refresh did not start when due")
	}
	cancel()
	waitForSchedulerStop(t, done)
}
