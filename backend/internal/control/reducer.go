package control

import (
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/decision"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

type RoundSignal struct {
	RoundPassed bool
	Source      string
	Message     string
	ProbeRunID  string
}

type TransitionInput struct {
	Now     time.Time
	Current storage.AccountControlStateRecord
	Policy  ControlPolicy
	Signal  RoundSignal
}

type TransitionOutput struct {
	State          storage.AccountControlStateRecord
	Action         *decision.Action
	EventTypes     []string
	SuggestionOnly bool
	Reason         string
}

func ReduceState(input TransitionInput) TransitionOutput {
	now := input.Now
	if now.IsZero() {
		now = time.Now()
	}
	state := input.Current
	policy := withPolicyDefaults(input.Policy)

	if !state.MonitorEnabled {
		state.ControlState = ControlStateUnmanaged
		return TransitionOutput{State: state, Reason: "monitor_disabled"}
	}
	if state.ManualPaused {
		state.ControlState = ControlStateManualPaused
		return TransitionOutput{State: state, Reason: "manual_paused"}
	}

	suggestionOnly := !state.Managed
	if !state.Managed && state.ControlState == "" {
		state.ControlState = ControlStateObserving
	}
	if state.Managed && state.ControlState == "" {
		state.ControlState = ControlStateManagedHealthy
	}

	if input.Signal.RoundPassed {
		state.ConsecutiveFailures = 0
		state.ConsecutiveSuccesses++
		state.LastSuccessAt = &now
		state.LastProbeAt = probeTime(input.Signal, now)
		if state.ControlState == ControlStateRecovering && state.ConsecutiveSuccesses >= policy.RecoverySuccessThreshold {
			state.ControlState = ControlStateManagedHealthy
			state.EjectedUntil = nil
			state.DisabledUntil = nil
			return TransitionOutput{
				State:          state,
				Action:         actionForState(state, decision.ActionRecover, "recovery threshold reached", policy),
				EventTypes:     []string{"account_recovery_threshold_reached", "account_recovered"},
				SuggestionOnly: suggestionOnly,
				Reason:         "recovery_threshold_reached",
			}
		}
		if state.ControlState == ControlStateRecovering {
			return TransitionOutput{
				State:          state,
				EventTypes:     []string{"account_probe_round_passed"},
				SuggestionOnly: suggestionOnly,
				Reason:         "recovery_probe_passed",
			}
		}
		if state.Managed {
			state.ControlState = ControlStateManagedHealthy
		} else {
			state.ControlState = ControlStateObserving
		}
		return TransitionOutput{
			State:          state,
			EventTypes:     []string{"account_probe_round_passed"},
			SuggestionOnly: suggestionOnly,
			Reason:         "round_passed",
		}
	}

	state.ConsecutiveSuccesses = 0
	state.ConsecutiveFailures++
	state.LastFailureAt = &now
	state.LastProbeAt = probeTime(input.Signal, now)

	if policy.TemporaryDisableAfterFailures > 0 && state.ConsecutiveFailures >= policy.TemporaryDisableAfterFailures {
		state.ControlState = ControlStateTemporarilyDisabled
		disabledUntil := now.Add(time.Duration(policy.TemporaryDisableDurationSeconds) * time.Second)
		state.DisabledUntil = &disabledUntil
		return TransitionOutput{
			State:          state,
			Action:         actionForState(state, decision.ActionDisable, "temporary disable threshold reached", policy),
			EventTypes:     []string{"account_temporarily_disabled"},
			SuggestionOnly: suggestionOnly,
			Reason:         "temporary_disable_threshold_reached",
		}
	}
	if state.ConsecutiveFailures >= policy.FailureThreshold {
		state.ControlState = ControlStateTempUnschedulable
		ejectedUntil := now.Add(time.Duration(policy.FailureDurationSeconds) * time.Second)
		state.EjectedUntil = &ejectedUntil
		return TransitionOutput{
			State:          state,
			Action:         actionForState(state, decision.ActionTempUnschedulable, "failure threshold reached", policy),
			EventTypes:     []string{"account_failure_threshold_reached"},
			SuggestionOnly: suggestionOnly,
			Reason:         "failure_threshold_reached",
		}
	}

	if state.Managed {
		state.ControlState = ControlStateSuspect
	} else {
		state.ControlState = ControlStateObserving
	}
	return TransitionOutput{
		State:          state,
		EventTypes:     []string{"account_probe_round_failed"},
		SuggestionOnly: suggestionOnly,
		Reason:         "round_failed",
	}
}

func actionForState(state storage.AccountControlStateRecord, actionType string, reason string, policy ControlPolicy) *decision.Action {
	return &decision.Action{
		AccountID:  state.AccountID,
		ActionType: actionType,
		Reason:     reason,
		TTLSeconds: actionTTLSeconds(actionType, policy),
		Signals:    []string{"account_control"},
	}
}

func actionTTLSeconds(actionType string, policy ControlPolicy) int {
	switch actionType {
	case decision.ActionTempUnschedulable:
		return policy.FailureDurationSeconds
	case decision.ActionDisable:
		return policy.TemporaryDisableDurationSeconds
	default:
		return 0
	}
}

func withPolicyDefaults(policy ControlPolicy) ControlPolicy {
	if policy.FailureThreshold <= 0 {
		policy.FailureThreshold = DefaultFailureThreshold
	}
	if policy.FailureDurationSeconds <= 0 {
		policy.FailureDurationSeconds = DefaultFailureDurationSeconds
	}
	if policy.RecoverySuccessThreshold <= 0 {
		policy.RecoverySuccessThreshold = DefaultRecoverySuccessThreshold
	}
	if policy.TemporaryDisableAfterFailures > 0 && policy.TemporaryDisableDurationSeconds <= 0 {
		policy.TemporaryDisableDurationSeconds = DefaultTemporaryDisableDurationSeconds
	}
	return policy
}

func probeTime(signal RoundSignal, now time.Time) *time.Time {
	if signal.Source == "" && signal.ProbeRunID == "" {
		return nil
	}
	return &now
}
