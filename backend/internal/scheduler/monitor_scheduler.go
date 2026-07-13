package scheduler

import (
	"context"
	"fmt"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/monitor"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

type MonitorRunner interface {
	RunOnce(ctx context.Context, req monitor.RunRequest) (monitor.RunSummary, error)
}

type MonitorSchedulerConfig struct {
	Store         SiteStore
	Runner        MonitorRunner
	Interval      time.Duration
	SyncInventory bool
	ApplyMode     string
}

type MonitorScheduler struct {
	store         SiteStore
	runner        MonitorRunner
	interval      time.Duration
	syncInventory bool
	applyMode     string
}

type MonitorRunSummary struct {
	SiteCount          int      `json:"site_count"`
	SuccessCount       int      `json:"success_count"`
	FailedCount        int      `json:"failed_count"`
	ActionCount        int      `json:"action_count"`
	AppliedActionCount int      `json:"applied_action_count"`
	FailedActionCount  int      `json:"failed_action_count"`
	Errors             []string `json:"errors,omitempty"`
}

func NewMonitorScheduler(cfg MonitorSchedulerConfig) *MonitorScheduler {
	interval := cfg.Interval
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	return &MonitorScheduler{
		store:         cfg.Store,
		runner:        cfg.Runner,
		interval:      interval,
		syncInventory: cfg.SyncInventory,
		applyMode:     cfg.ApplyMode,
	}
}

func (s *MonitorScheduler) RunOnce(ctx context.Context) (MonitorRunSummary, error) {
	if s == nil || s.store == nil {
		return MonitorRunSummary{}, fmt.Errorf("monitor scheduler store is required")
	}
	if s.runner == nil {
		return MonitorRunSummary{}, fmt.Errorf("monitor scheduler runner is required")
	}
	settings := schedulerSettings(ctx, s.store)
	if settings.Version > 0 && !settings.MonitorSchedulerEnabled {
		return MonitorRunSummary{}, nil
	}
	sites, err := s.store.ListSites(ctx)
	if err != nil {
		return MonitorRunSummary{}, err
	}
	if local, ok := localSite(ctx, s.store); ok {
		sites = append([]domain.Site{local}, sites...)
	}
	summary := MonitorRunSummary{SiteCount: len(sites)}
	for _, site := range sites {
		run, err := s.runner.RunOnce(ctx, monitor.RunRequest{
			SiteID:         site.ID,
			SyncInventory:  s.syncInventory,
			ApplyMode:      firstNonEmpty(s.applyMode, settings.MonitorApplyMode),
			IdempotencyKey: fmt.Sprintf("monitor:%s:%d", site.ID, time.Now().Unix()),
		})
		if err != nil {
			summary.FailedCount++
			summary.Errors = append(summary.Errors, fmt.Sprintf("%s: %v", site.ID, err))
			continue
		}
		summary.SuccessCount++
		summary.ActionCount += run.ActionCount
		summary.AppliedActionCount += run.AppliedActionCount
		summary.FailedActionCount += run.FailedActionCount
	}
	return summary, nil
}

func (s *MonitorScheduler) Start(ctx context.Context, onError func(error)) func() {
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			interval := s.interval
			if settings := schedulerSettings(runCtx, s.store); settings.MonitorIntervalSeconds > 0 {
				interval = time.Duration(settings.MonitorIntervalSeconds) * time.Second
			}
			ticker := time.NewTimer(interval)
			select {
			case <-runCtx.Done():
				ticker.Stop()
				return
			case <-ticker.C:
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

type schedulerSettingsStore interface {
	GetSchedulerSettings(ctx context.Context) (storage.SchedulerSettings, error)
}

type localSiteStore interface {
	GetLocalSite(ctx context.Context) (domain.LocalSite, bool, error)
}

func schedulerSettings(ctx context.Context, store any) storage.SchedulerSettings {
	if s, ok := store.(schedulerSettingsStore); ok {
		settings, err := s.GetSchedulerSettings(ctx)
		if err == nil {
			return settings
		}
	}
	return storage.DefaultSchedulerSettings()
}

func localSite(ctx context.Context, store any) (domain.Site, bool) {
	s, ok := store.(localSiteStore)
	if !ok {
		return domain.Site{}, false
	}
	local, found, err := s.GetLocalSite(ctx)
	if err != nil || !found {
		return domain.Site{}, false
	}
	return domain.Site{
		ID:         local.ID,
		Name:       local.Name,
		BaseURL:    local.BaseURL,
		AdminToken: local.AdminToken,
		Role:       domain.SiteRoleLocal,
		Status:     local.Status,
		LastSyncAt: local.LastSyncAt,
		CreatedAt:  local.CreatedAt,
		UpdatedAt:  local.UpdatedAt,
	}, true
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
