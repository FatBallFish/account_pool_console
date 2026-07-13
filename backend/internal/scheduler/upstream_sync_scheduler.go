package scheduler

import (
	"context"
	"fmt"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
	"github.com/FatBallFish/account_pool_console/backend/internal/upstream"
)

type UpstreamSiteStore interface {
	ListUpstreamSites(ctx context.Context) ([]domain.UpstreamSite, error)
	GetSchedulerSettings(ctx context.Context) (storage.SchedulerSettings, error)
}

type UpstreamSyncRunner interface {
	SyncSite(ctx context.Context, siteID string) (upstream.SyncResult, error)
}

type UpstreamSyncSchedulerConfig struct {
	Store        UpstreamSiteStore
	Runner       UpstreamSyncRunner
	ScanInterval time.Duration
	Now          func() time.Time
}

type UpstreamSyncScheduler struct {
	store            UpstreamSiteStore
	runner           UpstreamSyncRunner
	intervalOverride time.Duration
	now              func() time.Time
}

type UpstreamSyncSchedulerSummary struct {
	SiteCount    int      `json:"site_count"`
	DueCount     int      `json:"due_count"`
	SuccessCount int      `json:"success_count"`
	FailedCount  int      `json:"failed_count"`
	Errors       []string `json:"errors,omitempty"`
}

func NewUpstreamSyncScheduler(cfg UpstreamSyncSchedulerConfig) *UpstreamSyncScheduler {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &UpstreamSyncScheduler{
		store:            cfg.Store,
		runner:           cfg.Runner,
		intervalOverride: cfg.ScanInterval,
		now:              now,
	}
}

func (s *UpstreamSyncScheduler) RunOnce(ctx context.Context) (UpstreamSyncSchedulerSummary, error) {
	if s == nil || s.store == nil {
		return UpstreamSyncSchedulerSummary{}, fmt.Errorf("upstream sync scheduler store is required")
	}
	if s.runner == nil {
		return UpstreamSyncSchedulerSummary{}, fmt.Errorf("upstream sync runner is required")
	}
	settings, err := s.store.GetSchedulerSettings(ctx)
	if err == nil && settings.Version > 0 && !settings.UpstreamSyncSchedulerEnabled {
		return UpstreamSyncSchedulerSummary{}, nil
	}
	sites, err := s.store.ListUpstreamSites(ctx)
	if err != nil {
		return UpstreamSyncSchedulerSummary{}, err
	}
	now := s.now()
	summary := UpstreamSyncSchedulerSummary{SiteCount: len(sites)}
	for _, site := range sites {
		if !site.SyncEnabled {
			continue
		}
		if site.NextSyncAt != nil && site.NextSyncAt.After(now) {
			continue
		}
		summary.DueCount++
		if _, err := s.runner.SyncSite(ctx, site.ID); err != nil {
			summary.FailedCount++
			summary.Errors = append(summary.Errors, fmt.Sprintf("%s: %v", site.ID, err))
			continue
		}
		summary.SuccessCount++
	}
	return summary, nil
}

func (s *UpstreamSyncScheduler) Start(ctx context.Context, onError func(error)) func() {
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

func (s *UpstreamSyncScheduler) interval(ctx context.Context) time.Duration {
	if s != nil && s.intervalOverride > 0 {
		return s.intervalOverride
	}
	if s != nil && s.store != nil {
		settings, err := s.store.GetSchedulerSettings(ctx)
		if err == nil && settings.UpstreamScanIntervalSeconds > 0 {
			return time.Duration(settings.UpstreamScanIntervalSeconds) * time.Second
		}
	}
	return time.Duration(storage.DefaultSchedulerSettings().UpstreamScanIntervalSeconds) * time.Second
}
