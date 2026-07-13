package control

import (
	"testing"

	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

func TestControlPolicyFromMonitoringPolicyMapsUserFacingFields(t *testing.T) {
	record := storage.MonitoringPolicyRecord{
		ID:                              "policy_1",
		SiteID:                          "local",
		Name:                            "Default",
		Scope:                           "global",
		CheckIntervalSeconds:            120,
		RecoveryCheckIntervalSeconds:    600,
		MinSuccessModelCount:            2,
		LatencyThresholdMS:              9000,
		TemporaryDisableAfterFailures:   6,
		TemporaryDisableDurationSeconds: 1800,
		Probe: storage.ProbePolicy{
			Enabled:           true,
			Models:            []string{"gpt-a", "gpt-b"},
			MaxModelsPerRound: 2,
			TimeoutMS:         15000,
		},
		FailureConditions: storage.FailureConditionsPolicy{ProbeConsecutiveFailures: 3},
		FailureAction:     storage.FailureActionPolicy{Type: "temp_unschedulable", DurationSeconds: 600},
		RecoveryConditions: storage.RecoveryConditionsPolicy{
			SuccessThreshold: 3,
			MaxLatencyMS:     10000,
		},
		RecoveryAction: storage.RecoveryActionPolicy{SetSchedulable: true, ClearError: true},
	}

	policy := ControlPolicyFromRecord(record)
	if policy.ID != "policy_1" || policy.CheckIntervalSeconds != 120 || policy.RecoveryCheckIntervalSeconds != 600 {
		t.Fatalf("unexpected policy identity/timing fields: %+v", policy)
	}
	if policy.FailureThreshold != 3 || policy.TemporaryDisableAfterFailures != 6 || policy.TemporaryDisableDurationSeconds != 1800 {
		t.Fatalf("unexpected failure fields: %+v", policy)
	}
	if policy.MaxModelsPerRound != 2 || policy.MinSuccessModelCount != 2 || policy.RequestTimeoutMS != 15000 || policy.LatencyThresholdMS != 9000 {
		t.Fatalf("unexpected probe fields: %+v", policy)
	}
	if policy.RecoverySuccessThreshold != 3 || !policy.RecoveryAction.SetSchedulable || !policy.RecoveryAction.ClearError {
		t.Fatalf("unexpected recovery fields: %+v", policy)
	}
}

func TestValidateControlPolicyRejectsImpossibleSuccessCount(t *testing.T) {
	err := ValidateControlPolicy(ControlPolicy{
		CheckIntervalSeconds:          300,
		FailureThreshold:              3,
		RecoverySuccessThreshold:      3,
		MaxModelsPerRound:             1,
		MinSuccessModelCount:          2,
		RequestTimeoutMS:              15000,
		LatencyThresholdMS:            10000,
		TemporaryDisableAfterFailures: 0,
	})
	if err == nil {
		t.Fatal("ValidateControlPolicy returned nil, want error")
	}
}

func TestRecordFromControlPolicyPreservesAccountScopeFields(t *testing.T) {
	record := RecordFromControlPolicy(ControlPolicy{
		SiteID:                          "local",
		Name:                            "Low frequency account",
		Scope:                           "account",
		AccountID:                       101,
		CheckIntervalSeconds:            1800,
		RecoveryCheckIntervalSeconds:    3600,
		FailureThreshold:                2,
		TemporaryDisableAfterFailures:   4,
		TemporaryDisableDurationSeconds: 1800,
		Models:                          []string{"gpt-a"},
		MaxModelsPerRound:               1,
		MinSuccessModelCount:            1,
		RequestTimeoutMS:                20000,
		LatencyThresholdMS:              15000,
		RecoverySuccessThreshold:        2,
		FailureAction:                   "temp_unschedulable",
		RecoveryAction:                  storage.RecoveryActionPolicy{SetSchedulable: true, RestorePriority: true},
	})

	if record.Scope != "account" || record.AccountID != 101 || record.CheckIntervalSeconds != 1800 {
		t.Fatalf("unexpected record scope/timing: %+v", record)
	}
	if record.Probe.MaxModelsPerRound != 1 || record.MinSuccessModelCount != 1 || record.Probe.TimeoutMS != 20000 {
		t.Fatalf("unexpected record probe fields: %+v", record)
	}
	if record.FailureConditions.ProbeConsecutiveFailures != 2 || record.FailureAction.MaxRepeatedEjectionsBeforeDisable != 4 {
		t.Fatalf("unexpected record failure fields: %+v", record)
	}
	if record.RecoveryConditions.SuccessThreshold != 2 || !record.RecoveryAction.RestorePriority {
		t.Fatalf("unexpected record recovery fields: %+v", record)
	}
}
