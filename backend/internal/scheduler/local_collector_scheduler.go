package scheduler

import (
	"context"
	"fmt"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/collector"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

type LocalCollectorRunner interface {
	Collect(ctx context.Context) (collector.Summary, error)
}

type LocalCollectorSettingsStore interface {
	GetSchedulerSettings(ctx context.Context) (storage.SchedulerSettings, error)
}

type LocalCollectorSchedulerConfig struct {
	Store    LocalCollectorSettingsStore
	Runner   LocalCollectorRunner
	Interval time.Duration
}

type LocalCollectorScheduler struct {
	store            LocalCollectorSettingsStore
	runner           LocalCollectorRunner
	intervalOverride time.Duration
}

type LocalCollectorSchedulerSummary struct {
	SuccessCount int      `json:"success_count"`
	FailedCount  int      `json:"failed_count"`
	Errors       []string `json:"errors,omitempty"`
}

func NewLocalCollectorScheduler(cfg LocalCollectorSchedulerConfig) *LocalCollectorScheduler {
	return &LocalCollectorScheduler{
		store:            cfg.Store,
		runner:           cfg.Runner,
		intervalOverride: cfg.Interval,
	}
}

func (s *LocalCollectorScheduler) RunOnce(ctx context.Context) (LocalCollectorSchedulerSummary, error) {
	if s == nil || s.runner == nil {
		return LocalCollectorSchedulerSummary{}, fmt.Errorf("local collector runner is required")
	}
	if s.store != nil {
		settings, err := s.store.GetSchedulerSettings(ctx)
		if err == nil && settings.Version > 0 && !settings.LocalCollectionEnabled {
			return LocalCollectorSchedulerSummary{}, nil
		}
	}
	summary := LocalCollectorSchedulerSummary{}
	if _, err := s.runner.Collect(ctx); err != nil {
		summary.FailedCount = 1
		summary.Errors = []string{err.Error()}
		return summary, err
	}
	summary.SuccessCount = 1
	return summary, nil
}

func (s *LocalCollectorScheduler) Start(ctx context.Context, onError func(error)) func() {
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			timer := time.NewTimer(s.interval(runCtx))
			select {
			case <-runCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
				if _, err := s.RunOnce(runCtx); err != nil && onError != nil {
					onError(err)
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (s *LocalCollectorScheduler) interval(ctx context.Context) time.Duration {
	if s != nil && s.intervalOverride > 0 {
		return s.intervalOverride
	}
	if s != nil && s.store != nil {
		settings, err := s.store.GetSchedulerSettings(ctx)
		if err == nil && settings.LocalCollectionIntervalSeconds > 0 {
			return time.Duration(settings.LocalCollectionIntervalSeconds) * time.Second
		}
	}
	return time.Duration(storage.DefaultSchedulerSettings().LocalCollectionIntervalSeconds) * time.Second
}
