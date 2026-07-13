package dispatchscore

import (
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/control"
	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/health"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

func TestEvaluateScoresUnmanagedAccountWithDispatchSource(t *testing.T) {
	t.Parallel()

	result := Evaluate(activeAccount(), storage.AccountControlStateRecord{}, false, storage.ProbeRunRecord{}, false, control.ControlPolicy{SiteID: "local"})
	if result.Score != 70 || result.HealthState != "degraded" || result.Source != SourceDispatchStrategy {
		t.Fatalf("result = %+v, want unmanaged dispatch score", result)
	}
	if result.NeedsProbe {
		t.Fatalf("NeedsProbe = true, want unmanaged account outside automatic probe cycle")
	}
}

func TestEvaluateMonitoredAccountWithoutProbeNeedsProbeAndDeducts(t *testing.T) {
	t.Parallel()

	state := storage.AccountControlStateRecord{
		SiteID:         "local",
		AccountID:      10,
		MonitorEnabled: true,
		ControlState:   control.ControlStateObserving,
	}
	result := Evaluate(activeAccount(), state, true, storage.ProbeRunRecord{}, false, control.ControlPolicy{SiteID: "local"})
	if result.Score != 70 || !result.NeedsProbe || result.ProbeReason != "dispatch_control" {
		t.Fatalf("result = %+v, want monitored observing score with probe candidate", result)
	}
	if !hasDeduction(result.Deductions, "no_probe_run") {
		t.Fatalf("deductions = %+v, want no_probe_run", result.Deductions)
	}
}

func TestEvaluateFailedProbeAndConsecutiveFailuresLowerScore(t *testing.T) {
	t.Parallel()

	state := storage.AccountControlStateRecord{
		SiteID:              "local",
		AccountID:           10,
		MonitorEnabled:      true,
		Managed:             true,
		ControlState:        control.ControlStateSuspect,
		ConsecutiveFailures: 2,
	}
	run := storage.ProbeRunRecord{
		SiteID:               "local",
		AccountID:            10,
		Status:               control.ProbeRunStatusFailed,
		FailureCount:         1,
		RequiredSuccessCount: 1,
		FinishedAt:           time.Now(),
		Results: []storage.ProbeRunResultRecord{{
			Model:     "gpt-test",
			Status:    "failed",
			LatencyMS: 12_000,
		}},
	}
	result := Evaluate(activeAccount(), state, true, run, true, control.ControlPolicy{
		SiteID:             "local",
		LatencyThresholdMS: 10_000,
	})
	if result.Score > 30 || (result.HealthState != "ejected" && result.HealthState != "disabled") {
		t.Fatalf("result = %+v, want failed probe to reach ejected or disabled range", result)
	}
	for _, reason := range []string{"latest_probe_failed", "probe_latency", "consecutive_failures"} {
		if !hasDeduction(result.Deductions, reason) {
			t.Fatalf("deductions = %+v, want %s", result.Deductions, reason)
		}
	}
}

func TestEvaluateDisabledAccountScoresZero(t *testing.T) {
	t.Parallel()

	account := activeAccount()
	account.Schedulable = false
	result := Evaluate(account, storage.AccountControlStateRecord{}, false, storage.ProbeRunRecord{}, false, control.ControlPolicy{SiteID: "local"})
	if result.Score != 0 || result.HealthState != "disabled" {
		t.Fatalf("result = %+v, want disabled score", result)
	}
}

func activeAccount() domain.AccountMirror {
	return domain.AccountMirror{
		RemoteID:    10,
		Name:        "openai",
		Platform:    "openai",
		Status:      "active",
		Schedulable: true,
	}
}

func hasDeduction(deductions []health.ScoreDeduction, reason string) bool {
	for _, deduction := range deductions {
		if deduction.Reason == reason {
			return true
		}
	}
	return false
}
