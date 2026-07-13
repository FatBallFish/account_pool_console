package scheduler

import (
	"context"
	"fmt"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/actuator"
	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

type SiteStore interface {
	ListSites(ctx context.Context) ([]domain.Site, error)
}

type Config struct {
	Store         SiteStore
	RunStore      actuator.RunStore
	TargetFactory func(site domain.Site) actuator.Target
	Interval      time.Duration
	LimitPerSite  int
	Now           func() time.Time
}

type RestoreScheduler struct {
	store         SiteStore
	runStore      actuator.RunStore
	targetFactory func(site domain.Site) actuator.Target
	interval      time.Duration
	limitPerSite  int
	now           func() time.Time
}

type RunSummary struct {
	SiteCount     int `json:"site_count"`
	RestoredCount int `json:"restored_count"`
	FailedCount   int `json:"failed_count"`
}

func NewRestoreScheduler(cfg Config) *RestoreScheduler {
	interval := cfg.Interval
	if interval <= 0 {
		interval = time.Minute
	}
	limit := cfg.LimitPerSite
	if limit <= 0 {
		limit = 50
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &RestoreScheduler{
		store:         cfg.Store,
		runStore:      cfg.RunStore,
		targetFactory: cfg.TargetFactory,
		interval:      interval,
		limitPerSite:  limit,
		now:           now,
	}
}

func (s *RestoreScheduler) RunOnce(ctx context.Context) (RunSummary, error) {
	if s == nil || s.store == nil || s.runStore == nil {
		return RunSummary{}, fmt.Errorf("scheduler store is required")
	}
	if s.targetFactory == nil {
		return RunSummary{}, fmt.Errorf("scheduler target factory is required")
	}
	if settings, ok := restoreSchedulerSettings(ctx, s.store); ok && settings.Version > 0 && !settings.RestoreSchedulerEnabled {
		return RunSummary{}, nil
	}
	sites, err := s.store.ListSites(ctx)
	if err != nil {
		return RunSummary{}, err
	}
	summary := RunSummary{SiteCount: len(sites)}
	for _, site := range sites {
		target := s.targetFactory(site)
		if target == nil {
			summary.FailedCount++
			continue
		}
		run, err := actuator.NewService(target, s.runStore).ProcessDueRestores(ctx, actuator.RestoreRequest{
			SiteID: site.ID,
			Now:    s.now(),
			Limit:  s.limitPerSite,
		})
		if err != nil {
			summary.FailedCount++
			continue
		}
		for _, result := range run.Results {
			if result.Error != "" {
				summary.FailedCount++
			} else if result.Applied {
				summary.RestoredCount++
			}
		}
	}
	return summary, nil
}

func (s *RestoreScheduler) Start(ctx context.Context, onError func(error)) func() {
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			interval := s.interval
			if settings, ok := restoreSchedulerSettings(runCtx, s.store); ok && settings.RestoreIntervalSeconds > 0 {
				interval = time.Duration(settings.RestoreIntervalSeconds) * time.Second
			}
			timer := time.NewTimer(interval)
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

type restoreSchedulerSettingsStore interface {
	GetSchedulerSettings(ctx context.Context) (storage.SchedulerSettings, error)
}

func restoreSchedulerSettings(ctx context.Context, store any) (storage.SchedulerSettings, bool) {
	s, ok := store.(restoreSchedulerSettingsStore)
	if !ok {
		return storage.SchedulerSettings{}, false
	}
	settings, err := s.GetSchedulerSettings(ctx)
	if err != nil {
		return storage.SchedulerSettings{}, false
	}
	return settings, true
}
