package health

import (
	"math"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
)

const (
	SourcePassiveTraffic = "passive_traffic"
	SourceNoSamples      = "no_samples"
	SourceAccountState   = "account_state"

	ProbeReasonIdleFallback           = "idle_account_fallback"
	ProbeReasonConfirmStateOrRecovery = "confirm_state_or_recovery"
)

type Policy struct {
	MinPassiveSamples      int
	MaxLatencyMS           int
	MaxTTFTMS              int
	IdleProbeAfter         time.Duration
	ScoreDecayWhenNoSample bool
	ProbeEnabled           bool
}

type Signals struct {
	SuccessCount int
	ErrorCount   int
	P95LatencyMS int
	P95TTFTMS    int
	LastSeenAt   *time.Time
}

type PassiveSignalQuery struct {
	AccountIDs []int64
	StartTime  time.Time
	EndTime    time.Time
}

type Result struct {
	AccountID   int64            `json:"account_id"`
	Score       float64          `json:"score"`
	HealthState string           `json:"health_state"`
	Source      string           `json:"source"`
	NeedsProbe  bool             `json:"needs_probe"`
	ProbeReason string           `json:"probe_reason,omitempty"`
	Deductions  []ScoreDeduction `json:"deductions,omitempty"`
}

type ScoreDeduction struct {
	Reason   string         `json:"reason"`
	Label    string         `json:"label"`
	Points   float64        `json:"points"`
	Evidence map[string]any `json:"evidence,omitempty"`
}

func EvaluateAccount(account domain.AccountMirror, signals Signals, policy Policy) Result {
	if account.Status != "active" || !account.Schedulable {
		return Result{
			AccountID:   account.RemoteID,
			Score:       0,
			HealthState: "disabled",
			Source:      SourceAccountState,
			Deductions: []ScoreDeduction{{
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

	total := signals.SuccessCount + signals.ErrorCount
	if total >= minPassiveSamples(policy) {
		score, deductions := scoreFromPassive(signals, policy)
		return Result{
			AccountID:   account.RemoteID,
			Score:       score,
			HealthState: stateFromScore(score),
			Source:      SourcePassiveTraffic,
			Deductions:  deductions,
		}
	}

	score := account.StabilityScore
	if score == 0 {
		score = domain.DefaultStabilityScore
	}
	deductions := []ScoreDeduction{}
	if policy.ScoreDecayWhenNoSample {
		score = math.Max(0, score-5)
		deductions = append(deductions, ScoreDeduction{
			Reason: "no_passive_samples",
			Label:  "近期被动样本不足",
			Points: 5,
			Evidence: map[string]any{
				"success_count":       signals.SuccessCount,
				"error_count":         signals.ErrorCount,
				"min_passive_samples": minPassiveSamples(policy),
			},
		})
	}
	result := Result{
		AccountID:   account.RemoteID,
		Score:       score,
		HealthState: stateFromScore(score),
		Source:      SourceNoSamples,
		Deductions:  deductions,
	}
	if !policy.ProbeEnabled {
		return result
	}
	if needsConfirmProbe(account.HealthState) {
		result.NeedsProbe = true
		result.ProbeReason = ProbeReasonConfirmStateOrRecovery
		return result
	}
	if shouldProbeIdle(signals.LastSeenAt, policy.IdleProbeAfter) {
		result.NeedsProbe = true
		result.ProbeReason = ProbeReasonIdleFallback
	}
	return result
}

func scoreFromPassive(signals Signals, policy Policy) (float64, []ScoreDeduction) {
	total := signals.SuccessCount + signals.ErrorCount
	errorRate := 0.0
	if total > 0 {
		errorRate = float64(signals.ErrorCount) / float64(total)
	}
	errorPenalty := math.Min(40, errorRate*140)
	latencyPenalty := thresholdPenalty(signals.P95LatencyMS, policy.MaxLatencyMS, 15)
	ttftPenalty := thresholdPenalty(signals.P95TTFTMS, policy.MaxTTFTMS, 10)
	deductions := []ScoreDeduction{}
	if errorPenalty > 0 {
		deductions = append(deductions, ScoreDeduction{
			Reason: "passive_error_rate",
			Label:  "近期请求错误率扣分",
			Points: errorPenalty,
			Evidence: map[string]any{
				"success_count": signals.SuccessCount,
				"error_count":   signals.ErrorCount,
				"error_rate":    errorRate,
			},
		})
	}
	if latencyPenalty > 0 {
		deductions = append(deductions, ScoreDeduction{
			Reason: "latency_p95",
			Label:  "P95 延迟超过阈值",
			Points: latencyPenalty,
			Evidence: map[string]any{
				"p95_latency_ms": signals.P95LatencyMS,
				"threshold_ms":   policy.MaxLatencyMS,
			},
		})
	}
	if ttftPenalty > 0 {
		deductions = append(deductions, ScoreDeduction{
			Reason: "ttft_p95",
			Label:  "P95 首 token 时间超过阈值",
			Points: ttftPenalty,
			Evidence: map[string]any{
				"p95_ttft_ms":  signals.P95TTFTMS,
				"threshold_ms": policy.MaxTTFTMS,
			},
		})
	}
	return clamp(100-errorPenalty-latencyPenalty-ttftPenalty, 0, 100), deductions
}

func thresholdPenalty(value, threshold int, maxPenalty float64) float64 {
	if value <= 0 || threshold <= 0 || value <= threshold {
		return 0
	}
	ratio := float64(value-threshold) / float64(threshold)
	return math.Min(maxPenalty, ratio*maxPenalty)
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

func minPassiveSamples(policy Policy) int {
	if policy.MinPassiveSamples <= 0 {
		return 10
	}
	return policy.MinPassiveSamples
}

func shouldProbeIdle(lastSeen *time.Time, idleAfter time.Duration) bool {
	if idleAfter <= 0 {
		return false
	}
	if lastSeen == nil {
		return true
	}
	return time.Since(*lastSeen) >= idleAfter
}

func needsConfirmProbe(healthState string) bool {
	switch healthState {
	case "suspect", "degraded", "ejected", "recovering":
		return true
	default:
		return false
	}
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
