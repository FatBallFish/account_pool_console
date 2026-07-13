package control

import (
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/decision"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

func TestReducerMonitorDisabledKeepsUnmanagedWithoutAction(t *testing.T) {
	now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)

	out := ReduceState(TransitionInput{
		Now:     now,
		Current: storage.AccountControlStateRecord{SiteID: "local", AccountID: 101},
		Policy:  ControlPolicy{FailureThreshold: 3, RecoverySuccessThreshold: 3},
		Signal:  RoundSignal{RoundPassed: false, Source: "probe"},
	})

	if out.State.ControlState != ControlStateUnmanaged || out.Action != nil || out.SuggestionOnly {
		t.Fatalf("unexpected output: %+v", out)
	}
}

func TestReducerUnmanagedObservedFailureIsSuggestionOnly(t *testing.T) {
	now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)

	out := ReduceState(TransitionInput{
		Now: now,
		Current: storage.AccountControlStateRecord{
			SiteID: "local", AccountID: 101, MonitorEnabled: true, Managed: false,
			ControlState: ControlStateObserving, ConsecutiveFailures: 2,
		},
		Policy: ControlPolicy{FailureThreshold: 3, FailureDurationSeconds: 600, RecoverySuccessThreshold: 3},
		Signal: RoundSignal{RoundPassed: false, Source: "probe"},
	})

	if out.State.ControlState != ControlStateTempUnschedulable || out.Action == nil || out.Action.ActionType != decision.ActionTempUnschedulable {
		t.Fatalf("unexpected output: %+v", out)
	}
	if !out.SuggestionOnly {
		t.Fatalf("SuggestionOnly = false, want true: %+v", out)
	}
}

func TestReducerFirstFailedRoundMovesHealthyToSuspect(t *testing.T) {
	now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)

	out := ReduceState(TransitionInput{
		Now: now,
		Current: storage.AccountControlStateRecord{
			SiteID: "local", AccountID: 101, MonitorEnabled: true, Managed: true,
			ControlState: ControlStateManagedHealthy,
		},
		Policy: ControlPolicy{FailureThreshold: 3, RecoverySuccessThreshold: 3},
		Signal: RoundSignal{RoundPassed: false, Source: "probe"},
	})

	if out.State.ControlState != ControlStateSuspect || out.Action != nil {
		t.Fatalf("unexpected output: %+v", out)
	}
	if out.State.ConsecutiveFailures != 1 || out.State.ConsecutiveSuccesses != 0 || out.State.LastFailureAt == nil {
		t.Fatalf("unexpected counters: %+v", out.State)
	}
}

func TestReducerFailureThresholdCreatesTempUnschedulableAction(t *testing.T) {
	now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)

	out := ReduceState(TransitionInput{
		Now: now,
		Current: storage.AccountControlStateRecord{
			SiteID: "local", AccountID: 101, MonitorEnabled: true, Managed: true,
			ControlState: ControlStateSuspect, ConsecutiveFailures: 2,
		},
		Policy: ControlPolicy{FailureThreshold: 3, FailureDurationSeconds: 600, RecoverySuccessThreshold: 3},
		Signal: RoundSignal{RoundPassed: false, Source: "probe"},
	})

	if out.State.ControlState != ControlStateTempUnschedulable || out.Action == nil || out.Action.ActionType != decision.ActionTempUnschedulable {
		t.Fatalf("unexpected output: %+v", out)
	}
	if out.State.ConsecutiveFailures != 3 || out.State.EjectedUntil == nil || !out.State.EjectedUntil.Equal(now.Add(600*time.Second)) {
		t.Fatalf("unexpected counters/timer: %+v", out.State)
	}
}

func TestReducerTemporaryDisableThresholdCreatesDisableAction(t *testing.T) {
	now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)

	out := ReduceState(TransitionInput{
		Now: now,
		Current: storage.AccountControlStateRecord{
			SiteID: "local", AccountID: 101, MonitorEnabled: true, Managed: true,
			ControlState: ControlStateRecovering, ConsecutiveFailures: 3,
		},
		Policy: ControlPolicy{
			FailureThreshold: 3, FailureDurationSeconds: 600,
			TemporaryDisableAfterFailures: 4, TemporaryDisableDurationSeconds: 1800,
			RecoverySuccessThreshold: 3,
		},
		Signal: RoundSignal{RoundPassed: false, Source: "probe"},
	})

	if out.State.ControlState != ControlStateTemporarilyDisabled || out.Action == nil || out.Action.ActionType != decision.ActionDisable {
		t.Fatalf("unexpected output: %+v", out)
	}
	if out.State.DisabledUntil == nil || !out.State.DisabledUntil.Equal(now.Add(1800*time.Second)) {
		t.Fatalf("unexpected disabled timer: %+v", out.State)
	}
}

func TestReducerRecoveryThresholdCreatesRecoverAction(t *testing.T) {
	now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)

	out := ReduceState(TransitionInput{
		Now: now,
		Current: storage.AccountControlStateRecord{
			SiteID: "local", AccountID: 101, MonitorEnabled: true, Managed: true,
			ControlState: ControlStateRecovering, ConsecutiveSuccesses: 2, ConsecutiveFailures: 5,
		},
		Policy: ControlPolicy{FailureThreshold: 3, FailureDurationSeconds: 600, RecoverySuccessThreshold: 3},
		Signal: RoundSignal{RoundPassed: true, Source: "probe"},
	})

	if out.State.ControlState != ControlStateManagedHealthy || out.Action == nil || out.Action.ActionType != decision.ActionRecover {
		t.Fatalf("unexpected output: %+v", out)
	}
	if out.State.ConsecutiveFailures != 0 || out.State.ConsecutiveSuccesses != 3 || out.State.LastSuccessAt == nil {
		t.Fatalf("unexpected counters: %+v", out.State)
	}
}

func TestReducerRecoveringPassedProbeBelowThresholdStaysRecovering(t *testing.T) {
	now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)

	out := ReduceState(TransitionInput{
		Now: now,
		Current: storage.AccountControlStateRecord{
			SiteID: "local", AccountID: 101, MonitorEnabled: true, Managed: true,
			ControlState: ControlStateRecovering, ConsecutiveSuccesses: 0, ConsecutiveFailures: 3,
		},
		Policy: ControlPolicy{FailureThreshold: 3, FailureDurationSeconds: 600, RecoverySuccessThreshold: 2},
		Signal: RoundSignal{RoundPassed: true, Source: "probe"},
	})

	if out.State.ControlState != ControlStateRecovering || out.State.ConsecutiveSuccesses != 1 || out.Action != nil {
		t.Fatalf("unexpected recovering output: %+v", out)
	}
}

func TestReducerManualPauseBlocksActions(t *testing.T) {
	now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)

	out := ReduceState(TransitionInput{
		Now: now,
		Current: storage.AccountControlStateRecord{
			SiteID: "local", AccountID: 101, MonitorEnabled: true, Managed: true, ManualPaused: true,
			ControlState: ControlStateSuspect, ConsecutiveFailures: 2,
		},
		Policy: ControlPolicy{FailureThreshold: 3, FailureDurationSeconds: 600, RecoverySuccessThreshold: 3},
		Signal: RoundSignal{RoundPassed: false, Source: "probe"},
	})

	if out.State.ControlState != ControlStateManualPaused || out.Action != nil || out.SuggestionOnly {
		t.Fatalf("unexpected output: %+v", out)
	}
}
