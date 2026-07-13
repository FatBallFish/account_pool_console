package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/collector"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

func TestLocalCollectorSchedulerRunOnce(t *testing.T) {
	t.Parallel()

	runner := &recordingLocalCollectorRunner{}
	scheduler := NewLocalCollectorScheduler(LocalCollectorSchedulerConfig{
		Store:  staticSchedulerSettingsStore{settings: storage.SchedulerSettings{LocalCollectionIntervalSeconds: 30}},
		Runner: runner,
	})

	summary, err := scheduler.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce returned error: %v", err)
	}
	if !runner.called {
		t.Fatal("collector was not called")
	}
	if summary.SuccessCount != 1 || summary.FailedCount != 0 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if scheduler.interval(context.Background()) != 30*time.Second {
		t.Fatalf("interval = %s, want 30s", scheduler.interval(context.Background()))
	}
}

func TestLocalCollectorSchedulerRunOnceReportsCollectorError(t *testing.T) {
	t.Parallel()

	scheduler := NewLocalCollectorScheduler(LocalCollectorSchedulerConfig{
		Store:  staticSchedulerSettingsStore{settings: storage.DefaultSchedulerSettings()},
		Runner: &recordingLocalCollectorRunner{err: errors.New("boom")},
	})

	summary, err := scheduler.RunOnce(context.Background())
	if err == nil {
		t.Fatal("RunOnce error = nil, want collector error")
	}
	if summary.SuccessCount != 0 || summary.FailedCount != 1 || len(summary.Errors) != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

type staticSchedulerSettingsStore struct {
	settings storage.SchedulerSettings
}

func (s staticSchedulerSettingsStore) GetSchedulerSettings(context.Context) (storage.SchedulerSettings, error) {
	return s.settings, nil
}

type recordingLocalCollectorRunner struct {
	called bool
	err    error
}

func (r *recordingLocalCollectorRunner) Collect(context.Context) (collector.Summary, error) {
	r.called = true
	if r.err != nil {
		return collector.Summary{}, r.err
	}
	return collector.Summary{SiteID: "local", AccountCount: 1}, nil
}
