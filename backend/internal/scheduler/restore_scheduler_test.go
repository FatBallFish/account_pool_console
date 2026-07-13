package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/actuator"
	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

func TestRestoreSchedulerRunOnceProcessesAllSites(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 6, 26, 12, 0, 0, 0, time.UTC)
	store := actuator.NewMemoryRunStore()
	targets := map[string]*recordingTarget{
		"site_1": {updates: map[int64][]int{}},
		"site_2": {updates: map[int64][]int{}},
	}
	if _, err := store.SaveRestoreSchedule(context.Background(), storage.RestoreScheduleRecord{
		SiteID:          "site_1",
		RunID:           "run_1",
		AccountID:       10,
		RestorePriority: 20,
		RestoreAt:       now.Add(-time.Second),
		Status:          storage.RestoreStatusPending,
	}); err != nil {
		t.Fatalf("SaveRestoreSchedule site_1 returned error: %v", err)
	}
	if _, err := store.SaveRestoreSchedule(context.Background(), storage.RestoreScheduleRecord{
		SiteID:          "site_2",
		RunID:           "run_2",
		AccountID:       11,
		RestorePriority: 30,
		RestoreAt:       now.Add(-time.Second),
		Status:          storage.RestoreStatusPending,
	}); err != nil {
		t.Fatalf("SaveRestoreSchedule site_2 returned error: %v", err)
	}

	s := NewRestoreScheduler(Config{
		Store: fixedSiteStore{
			sites: []domain.Site{
				{ID: "site_1", Name: "Local 1", BaseURL: "http://sub2api-1.local"},
				{ID: "site_2", Name: "Local 2", BaseURL: "http://sub2api-2.local"},
			},
		},
		RunStore: store,
		TargetFactory: func(site domain.Site) actuator.Target {
			return targets[site.ID]
		},
		Now: func() time.Time {
			return now
		},
		LimitPerSite: 10,
	})

	summary, err := s.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce returned error: %v", err)
	}
	if summary.SiteCount != 2 || summary.RestoredCount != 2 {
		t.Fatalf("summary = %+v, want 2 sites and 2 restored actions", summary)
	}
	if got := targets["site_1"].updates[10]; len(got) != 1 || got[0] != 20 {
		t.Fatalf("site_1 updates = %+v, want account 10 priority 20", targets["site_1"].updates)
	}
	if got := targets["site_2"].updates[11]; len(got) != 1 || got[0] != 30 {
		t.Fatalf("site_2 updates = %+v, want account 11 priority 30", targets["site_2"].updates)
	}
}

type fixedSiteStore struct {
	sites []domain.Site
}

func (s fixedSiteStore) ListSites(context.Context) ([]domain.Site, error) {
	return append([]domain.Site(nil), s.sites...), nil
}

type recordingTarget struct {
	updates map[int64][]int
}

func (t *recordingTarget) UpdateAccountPriority(_ context.Context, accountID int64, priority int) error {
	t.updates[accountID] = append(t.updates[accountID], priority)
	return nil
}

func (t *recordingTarget) RecoverAccountState(_ context.Context, accountID int64) error {
	return nil
}

func (t *recordingTarget) UpdateAccountCredentials(_ context.Context, accountID int64, credentials map[string]any) error {
	return nil
}

func (t *recordingTarget) UpdateAccountSchedulingState(_ context.Context, accountID int64, state actuator.SchedulingState) error {
	if state.Priority != nil {
		return t.UpdateAccountPriority(context.Background(), accountID, *state.Priority)
	}
	return nil
}
