package control

import (
	"testing"

	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

func TestAggregateProbeRoundRequiresMinimumSuccessfulModels(t *testing.T) {
	policy := ControlPolicy{MinSuccessModelCount: 2, LatencyThresholdMS: 1000}

	run := AggregateProbeRound([]storage.ProbeRunResultRecord{
		{Model: "a", Status: "success", LatencyMS: 900},
		{Model: "b", Status: "success", LatencyMS: 1200},
		{Model: "c", Status: "failed", LatencyMS: 10},
	}, policy)

	if run.Status != ProbeRunStatusFailed || run.SuccessCount != 1 || run.FailureCount != 2 {
		t.Fatalf("unexpected run: %+v", run)
	}
	if run.RequiredSuccessCount != 2 || run.LatencyThresholdMS != 1000 {
		t.Fatalf("unexpected run thresholds: %+v", run)
	}
}

func TestAggregateProbeRoundPassesWhenEnoughModelsSucceed(t *testing.T) {
	policy := ControlPolicy{MinSuccessModelCount: 2, LatencyThresholdMS: 1000}

	run := AggregateProbeRound([]storage.ProbeRunResultRecord{
		{Model: "a", Status: "success", LatencyMS: 900},
		{Model: "b", Status: "success", LatencyMS: 1000},
		{Model: "c", Status: "failed", LatencyMS: 10},
	}, policy)

	if run.Status != ProbeRunStatusPassed || run.SuccessCount != 2 || run.FailureCount != 1 {
		t.Fatalf("unexpected run: %+v", run)
	}
}
