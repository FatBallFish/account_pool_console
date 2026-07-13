package control

import "github.com/FatBallFish/account_pool_console/backend/internal/storage"

const (
	ProbeRunStatusPassed  = "passed"
	ProbeRunStatusFailed  = "failed"
	ProbeRunStatusSkipped = "skipped"
)

func AggregateProbeRound(results []storage.ProbeRunResultRecord, policy ControlPolicy) storage.ProbeRunRecord {
	successCount := 0
	failureCount := 0
	latencyThreshold := policy.LatencyThresholdMS
	requiredSuccessCount := policy.MinSuccessModelCount
	if requiredSuccessCount <= 0 {
		requiredSuccessCount = DefaultMinSuccessModelCount
	}
	for _, result := range results {
		if result.Status == "success" && (latencyThreshold <= 0 || result.LatencyMS <= latencyThreshold) {
			successCount++
			continue
		}
		failureCount++
	}
	status := ProbeRunStatusFailed
	if successCount >= requiredSuccessCount {
		status = ProbeRunStatusPassed
	}
	return storage.ProbeRunRecord{
		Status:               status,
		SuccessCount:         successCount,
		FailureCount:         failureCount,
		RequiredSuccessCount: requiredSuccessCount,
		LatencyThresholdMS:   latencyThreshold,
		Results:              append([]storage.ProbeRunResultRecord(nil), results...),
	}
}
