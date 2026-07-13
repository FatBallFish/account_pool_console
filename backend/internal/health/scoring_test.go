package health

import (
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
)

func TestEvaluateUsesPassiveTrafficWhenSamplesAreEnough(t *testing.T) {
	t.Parallel()

	account := domain.AccountMirror{
		RemoteID:       10,
		Name:           "openai-01",
		Platform:       "openai",
		Status:         "active",
		Schedulable:    true,
		StabilityScore: domain.DefaultStabilityScore,
		HealthState:    "healthy",
	}

	result := EvaluateAccount(account, Signals{
		SuccessCount: 80,
		ErrorCount:   20,
		P95LatencyMS: 11_000,
		P95TTFTMS:    2_000,
	}, Policy{
		MinPassiveSamples: 10,
		MaxLatencyMS:      10_000,
		MaxTTFTMS:         10_000,
	})

	if result.Source != SourcePassiveTraffic {
		t.Fatalf("source = %q, want passive traffic", result.Source)
	}
	if result.NeedsProbe {
		t.Fatal("NeedsProbe = true, want false when passive samples are enough")
	}
	if result.Score >= 90 || result.Score <= 60 {
		t.Fatalf("score = %.2f, want degraded but not ejected range", result.Score)
	}
	if result.HealthState != "degraded" {
		t.Fatalf("health state = %q, want degraded", result.HealthState)
	}
}

func TestEvaluateIncludesPassiveDeductionDetails(t *testing.T) {
	t.Parallel()

	result := EvaluateAccount(domain.AccountMirror{
		RemoteID:    10,
		Name:        "openai-01",
		Platform:    "openai",
		Status:      "active",
		Schedulable: true,
		HealthState: "healthy",
	}, Signals{
		SuccessCount: 80,
		ErrorCount:   20,
		P95LatencyMS: 12_000,
		P95TTFTMS:    15_000,
	}, Policy{
		MinPassiveSamples: 10,
		MaxLatencyMS:      10_000,
		MaxTTFTMS:         10_000,
	})

	if !hasDeduction(result.Deductions, "passive_error_rate") ||
		!hasDeduction(result.Deductions, "latency_p95") ||
		!hasDeduction(result.Deductions, "ttft_p95") {
		t.Fatalf("deductions = %+v, want error rate, latency and ttft details", result.Deductions)
	}
}

func TestEvaluateRequestsIdleProbeWhenSamplesAreMissingAndAccountIsStale(t *testing.T) {
	t.Parallel()

	lastSeen := time.Now().Add(-2 * time.Hour)
	account := domain.AccountMirror{
		RemoteID:       10,
		Name:           "openai-01",
		Platform:       "openai",
		Status:         "active",
		Schedulable:    true,
		StabilityScore: domain.DefaultStabilityScore,
		HealthState:    "healthy",
	}

	result := EvaluateAccount(account, Signals{
		LastSeenAt: &lastSeen,
	}, Policy{
		MinPassiveSamples:      10,
		IdleProbeAfter:         time.Hour,
		ScoreDecayWhenNoSample: true,
		ProbeEnabled:           true,
	})

	if result.Source != SourceNoSamples {
		t.Fatalf("source = %q, want no_samples", result.Source)
	}
	if !result.NeedsProbe || result.ProbeReason != ProbeReasonIdleFallback {
		t.Fatalf("probe = %v reason=%q, want idle fallback", result.NeedsProbe, result.ProbeReason)
	}
	if result.Score >= domain.DefaultStabilityScore {
		t.Fatalf("score = %.2f, want slight decay below default", result.Score)
	}
	if !hasDeduction(result.Deductions, "no_passive_samples") {
		t.Fatalf("deductions = %+v, want no passive samples detail", result.Deductions)
	}
}

func TestEvaluateRequestsProbeForUnhealthyAccountWhenSamplesAreMissing(t *testing.T) {
	t.Parallel()

	for _, state := range []string{"suspect", "degraded", "ejected", "recovering"} {
		t.Run(state, func(t *testing.T) {
			account := domain.AccountMirror{
				RemoteID:       10,
				Name:           "openai-01",
				Platform:       "openai",
				Status:         "active",
				Schedulable:    true,
				StabilityScore: 45,
				HealthState:    state,
			}

			result := EvaluateAccount(account, Signals{}, Policy{
				MinPassiveSamples: 10,
				ProbeEnabled:      true,
			})

			if !result.NeedsProbe || result.ProbeReason != ProbeReasonConfirmStateOrRecovery {
				t.Fatalf("state=%s probe=%v reason=%q, want confirm/recovery probe", state, result.NeedsProbe, result.ProbeReason)
			}
		})
	}
}

func TestEvaluateDoesNotRequestProbeWhenProbePolicyDisabled(t *testing.T) {
	t.Parallel()

	result := EvaluateAccount(domain.AccountMirror{
		RemoteID:       10,
		Name:           "openai-01",
		Platform:       "openai",
		Status:         "active",
		Schedulable:    true,
		StabilityScore: 45,
		HealthState:    "ejected",
	}, Signals{}, Policy{
		MinPassiveSamples: 10,
		ProbeEnabled:      false,
		IdleProbeAfter:    time.Nanosecond,
	})

	if result.NeedsProbe || result.ProbeReason != "" {
		t.Fatalf("probe=%v reason=%q, want no probe when disabled", result.NeedsProbe, result.ProbeReason)
	}
}

func TestEvaluateKeepsDisabledAccountsAtZero(t *testing.T) {
	t.Parallel()

	result := EvaluateAccount(domain.AccountMirror{
		RemoteID:    11,
		Name:        "bad-account",
		Platform:    "openai",
		Status:      "error",
		Schedulable: false,
	}, Signals{}, Policy{MinPassiveSamples: 10})

	if result.Score != 0 || result.HealthState != "disabled" {
		t.Fatalf("result = %+v, want disabled zero score", result)
	}
	if !hasDeduction(result.Deductions, "account_not_schedulable") {
		t.Fatalf("deductions = %+v, want disabled account detail", result.Deductions)
	}
}

func hasDeduction(deductions []ScoreDeduction, reason string) bool {
	for _, deduction := range deductions {
		if deduction.Reason == reason && deduction.Points > 0 && deduction.Label != "" {
			return true
		}
	}
	return false
}
