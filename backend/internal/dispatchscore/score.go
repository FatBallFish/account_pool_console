package dispatchscore

import (
	"math"

	"github.com/FatBallFish/account_pool_console/backend/internal/control"
	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/health"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

const SourceDispatchStrategy = "dispatch_strategy"

func Evaluate(account domain.AccountMirror, state storage.AccountControlStateRecord, hasState bool, run storage.ProbeRunRecord, hasRun bool, policy control.ControlPolicy) health.Result {
	if account.Status != "active" || !account.Schedulable {
		return health.Result{
			AccountID:   account.RemoteID,
			Score:       0,
			HealthState: "disabled",
			Source:      SourceDispatchStrategy,
			Deductions: []health.ScoreDeduction{{
				Reason: "account_not_schedulable",
				Label:  "账号未启用或不可调度",
				Points: 100,
				Evidence: map[string]any{
					"status":      account.Status,
					"schedulable": account.Schedulable,
				},
			}},
		}
	}
	if !hasState {
		state = storage.AccountControlStateRecord{SiteID: policy.SiteID, AccountID: account.RemoteID, ControlState: control.ControlStateUnmanaged}
	}
	score, deductions := baseScore(state)
	if state.MonitorEnabled && !hasRun {
		score -= 10
		deductions = append(deductions, health.ScoreDeduction{
			Reason: "no_probe_run",
			Label:  "监控已开启但暂无探测轮次",
			Points: 10,
		})
	}
	if hasRun {
		if run.Status == control.ProbeRunStatusPassed {
			score += math.Min(10, float64(run.SuccessCount)*3)
		} else {
			score -= 30
			deductions = append(deductions, health.ScoreDeduction{
				Reason: "latest_probe_failed",
				Label:  "最近探测轮次未通过",
				Points: 30,
				Evidence: map[string]any{
					"probe_run_id": run.ID,
					"status":       run.Status,
					"success":      run.SuccessCount,
					"failure":      run.FailureCount,
					"required":     run.RequiredSuccessCount,
				},
			})
		}
		if penalty := latencyPenalty(run, policy); penalty > 0 {
			score -= penalty
			deductions = append(deductions, health.ScoreDeduction{
				Reason: "probe_latency",
				Label:  "最近探测时延超过策略阈值",
				Points: penalty,
				Evidence: map[string]any{
					"probe_run_id":         run.ID,
					"latency_threshold_ms": effectiveLatencyThreshold(run, policy),
					"max_latency_ms":       maxRunLatency(run),
				},
			})
		}
	}
	if state.ConsecutiveFailures > 0 {
		points := math.Min(45, float64(state.ConsecutiveFailures)*15)
		score -= points
		deductions = append(deductions, health.ScoreDeduction{
			Reason: "consecutive_failures",
			Label:  "连续探测失败",
			Points: points,
			Evidence: map[string]any{
				"consecutive_failures": state.ConsecutiveFailures,
			},
		})
	}
	score = clamp(score, 0, 100)
	return health.Result{
		AccountID:   account.RemoteID,
		Score:       score,
		HealthState: stateFromScore(score),
		Source:      SourceDispatchStrategy,
		NeedsProbe:  hasState && state.MonitorEnabled && !state.ManualPaused,
		ProbeReason: probeReason(state, hasState),
		Deductions:  deductions,
	}
}

func baseScore(state storage.AccountControlStateRecord) (float64, []health.ScoreDeduction) {
	stateName := state.ControlState
	if stateName == "" {
		switch {
		case !state.MonitorEnabled:
			stateName = control.ControlStateUnmanaged
		case state.Managed:
			stateName = control.ControlStateManagedHealthy
		default:
			stateName = control.ControlStateObserving
		}
	}
	switch stateName {
	case control.ControlStateManagedHealthy, control.ControlStateRestored:
		return 90, nil
	case control.ControlStateObserving:
		return 80, nil
	case control.ControlStateRecovering:
		return 60, []health.ScoreDeduction{{Reason: "control_recovering", Label: "账号处于恢复检测中", Points: 20}}
	case control.ControlStateSuspect:
		return 55, []health.ScoreDeduction{{Reason: "control_suspect", Label: "账号处于疑似异常状态", Points: 35}}
	case control.ControlStateTempUnschedulable:
		return 30, []health.ScoreDeduction{{Reason: "control_temp_unschedulable", Label: "账号已临时不可调度", Points: 60}}
	case control.ControlStateTemporarilyDisabled:
		return 0, []health.ScoreDeduction{{Reason: "control_temporarily_disabled", Label: "账号已被平台临时停用", Points: 100}}
	case control.ControlStateManualPaused:
		return 0, []health.ScoreDeduction{{Reason: "control_manual_paused", Label: "账号已手动暂停", Points: 100}}
	default:
		return 70, []health.ScoreDeduction{{Reason: "control_unmanaged", Label: "账号未纳入监控托管", Points: 20}}
	}
}

func latencyPenalty(run storage.ProbeRunRecord, policy control.ControlPolicy) float64 {
	threshold := effectiveLatencyThreshold(run, policy)
	maxLatency := maxRunLatency(run)
	if threshold <= 0 || maxLatency <= threshold {
		return 0
	}
	ratio := float64(maxLatency-threshold) / float64(threshold)
	return math.Min(15, ratio*15)
}

func effectiveLatencyThreshold(run storage.ProbeRunRecord, policy control.ControlPolicy) int {
	if run.LatencyThresholdMS > 0 {
		return run.LatencyThresholdMS
	}
	if policy.LatencyThresholdMS > 0 {
		return policy.LatencyThresholdMS
	}
	return control.DefaultLatencyThresholdMS
}

func maxRunLatency(run storage.ProbeRunRecord) int {
	maxLatency := 0
	for _, result := range run.Results {
		if result.LatencyMS > maxLatency {
			maxLatency = result.LatencyMS
		}
	}
	return maxLatency
}

func stateFromScore(score float64) string {
	switch {
	case score <= 0:
		return "disabled"
	case score < 40:
		return "ejected"
	case score < 60:
		return "suspect"
	case score < 75:
		return "degraded"
	default:
		return "healthy"
	}
}

func probeReason(state storage.AccountControlStateRecord, hasState bool) string {
	if !hasState || !state.MonitorEnabled || state.ManualPaused {
		return ""
	}
	return "dispatch_control"
}

func clamp(value, minValue, maxValue float64) float64 {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}
