package scheduler

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/monitor"
)

func TestMonitorSchedulerRunOnceProcessesSitesAndKeepsGoingAfterSiteFailure(t *testing.T) {
	t.Parallel()

	runner := &recordingMonitorRunner{
		summaries: map[string]monitor.RunSummary{
			"site_1": {SiteID: "site_1", PlanID: "plan_1", ActionCount: 2, ActuatorRunID: "run_1", AppliedActionCount: 2},
			"site_3": {SiteID: "site_3", PlanID: "plan_3", ActionCount: 1},
		},
		failures: map[string]error{
			"site_2": fmt.Errorf("inventory unavailable"),
		},
	}
	s := NewMonitorScheduler(MonitorSchedulerConfig{
		Store: fixedSiteStore{
			sites: []domain.Site{
				{ID: "site_1", Name: "Local 1"},
				{ID: "site_2", Name: "Local 2"},
				{ID: "site_3", Name: "Local 3"},
			},
		},
		Runner:        runner,
		SyncInventory: true,
		ApplyMode:     "dry_run",
		Interval:      time.Minute,
	})

	summary, err := s.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce returned error: %v", err)
	}
	if summary.SiteCount != 3 || summary.SuccessCount != 2 || summary.FailedCount != 1 {
		t.Fatalf("summary = %+v, want 3 sites, 2 success, 1 failed", summary)
	}
	if summary.ActionCount != 3 || summary.AppliedActionCount != 2 {
		t.Fatalf("summary = %+v, want aggregated action counts", summary)
	}
	if got := runner.requests["site_1"]; !got.SyncInventory || got.ApplyMode != "dry_run" {
		t.Fatalf("site_1 request = %+v, want configured sync/apply settings", got)
	}
	if _, ok := runner.requests["site_3"]; !ok {
		t.Fatalf("runner requests = %+v, want site_3 still processed after site_2 failure", runner.requests)
	}
}

type recordingMonitorRunner struct {
	summaries map[string]monitor.RunSummary
	failures  map[string]error
	requests  map[string]monitor.RunRequest
}

func (r *recordingMonitorRunner) RunOnce(_ context.Context, req monitor.RunRequest) (monitor.RunSummary, error) {
	if r.requests == nil {
		r.requests = map[string]monitor.RunRequest{}
	}
	r.requests[req.SiteID] = req
	if err := r.failures[req.SiteID]; err != nil {
		return monitor.RunSummary{}, err
	}
	return r.summaries[req.SiteID], nil
}
