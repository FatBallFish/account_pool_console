package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
	"github.com/FatBallFish/account_pool_console/backend/internal/upstream"
)

func TestUpstreamSyncSchedulerRunsOnlyDueEnabledSites(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 7, 2, 10, 0, 0, 0, time.UTC)
	past := now.Add(-time.Minute)
	future := now.Add(time.Minute)
	store := fakeUpstreamStore{sites: []domain.UpstreamSite{
		{ID: "due", SyncEnabled: true, NextSyncAt: &past},
		{ID: "future", SyncEnabled: true, NextSyncAt: &future},
		{ID: "disabled", SyncEnabled: false, NextSyncAt: &past},
	}}
	runner := &fakeUpstreamRunner{}
	scheduler := NewUpstreamSyncScheduler(UpstreamSyncSchedulerConfig{
		Store:  store,
		Runner: runner,
		Now:    func() time.Time { return now },
	})

	summary, err := scheduler.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce returned error: %v", err)
	}
	if summary.SiteCount != 3 || summary.DueCount != 1 || summary.SuccessCount != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	if len(runner.ids) != 1 || runner.ids[0] != "due" {
		t.Fatalf("synced ids = %+v, want [due]", runner.ids)
	}
}

func TestUpstreamSyncSchedulerUsesSettingsIntervalWhenNoOverride(t *testing.T) {
	t.Parallel()

	store := fakeUpstreamStore{settings: storage.SchedulerSettings{UpstreamScanIntervalSeconds: 45}}
	scheduler := NewUpstreamSyncScheduler(UpstreamSyncSchedulerConfig{
		Store:  store,
		Runner: &fakeUpstreamRunner{},
	})

	if got := scheduler.interval(context.Background()); got != 45*time.Second {
		t.Fatalf("scan interval = %s, want settings interval", got)
	}
}

type fakeUpstreamStore struct {
	sites    []domain.UpstreamSite
	settings storage.SchedulerSettings
}

func (s fakeUpstreamStore) ListUpstreamSites(context.Context) ([]domain.UpstreamSite, error) {
	return s.sites, nil
}

func (s fakeUpstreamStore) GetSchedulerSettings(context.Context) (storage.SchedulerSettings, error) {
	if s.settings.UpstreamScanIntervalSeconds == 0 {
		return storage.DefaultSchedulerSettings(), nil
	}
	return s.settings, nil
}

type fakeUpstreamRunner struct {
	ids []string
}

func (r *fakeUpstreamRunner) SyncSite(_ context.Context, siteID string) (upstream.SyncResult, error) {
	r.ids = append(r.ids, siteID)
	return upstream.SyncResult{UpstreamSiteID: siteID}, nil
}
