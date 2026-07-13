package control

import (
	"fmt"

	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

const (
	DefaultCheckIntervalSeconds            = 300
	DefaultRecoveryCheckIntervalSeconds    = 600
	DefaultFailureThreshold                = 3
	DefaultFailureDurationSeconds          = 300
	DefaultMaxModelsPerRound               = 1
	DefaultMinSuccessModelCount            = 1
	DefaultRequestTimeoutMS                = 15000
	DefaultLatencyThresholdMS              = 10000
	DefaultRecoverySuccessThreshold        = 3
	DefaultTemporaryDisableDurationSeconds = 1800
	DefaultFailureAction                   = "temp_unschedulable"
)

type ControlPolicy struct {
	ID                              string
	SiteID                          string
	Name                            string
	Scope                           string
	AccountID                       int64
	CheckIntervalSeconds            int
	RecoveryCheckIntervalSeconds    int
	FailureThreshold                int
	FailureDurationSeconds          int
	TemporaryDisableAfterFailures   int
	TemporaryDisableDurationSeconds int
	Models                          []string
	MaxModelsPerRound               int
	MinSuccessModelCount            int
	RequestTimeoutMS                int
	LatencyThresholdMS              int
	RecoverySuccessThreshold        int
	FailureAction                   string
	RecoveryAction                  storage.RecoveryActionPolicy
}

func ControlPolicyFromRecord(record storage.MonitoringPolicyRecord) ControlPolicy {
	policy := ControlPolicy{
		ID:                              record.ID,
		SiteID:                          record.SiteID,
		Name:                            record.Name,
		Scope:                           record.Scope,
		AccountID:                       record.AccountID,
		CheckIntervalSeconds:            firstPositive(record.CheckIntervalSeconds, record.Probe.IdleProbeIntervalSeconds, DefaultCheckIntervalSeconds),
		RecoveryCheckIntervalSeconds:    firstPositive(record.RecoveryCheckIntervalSeconds, record.Probe.RecoveryProbeIntervalSeconds, DefaultRecoveryCheckIntervalSeconds),
		FailureThreshold:                firstPositive(record.FailureConditions.ProbeConsecutiveFailures, DefaultFailureThreshold),
		FailureDurationSeconds:          firstPositive(record.FailureAction.DurationSeconds, DefaultFailureDurationSeconds),
		TemporaryDisableAfterFailures:   firstPositive(record.TemporaryDisableAfterFailures, record.FailureAction.MaxRepeatedEjectionsBeforeDisable),
		TemporaryDisableDurationSeconds: record.TemporaryDisableDurationSeconds,
		Models:                          append([]string(nil), record.Probe.Models...),
		MaxModelsPerRound:               firstPositive(record.Probe.MaxModelsPerRound, DefaultMaxModelsPerRound),
		MinSuccessModelCount:            firstPositive(record.MinSuccessModelCount, DefaultMinSuccessModelCount),
		RequestTimeoutMS:                firstPositive(record.Probe.TimeoutMS, DefaultRequestTimeoutMS),
		LatencyThresholdMS:              firstPositive(record.LatencyThresholdMS, record.RecoveryConditions.MaxLatencyMS, DefaultLatencyThresholdMS),
		RecoverySuccessThreshold:        firstPositive(record.RecoveryConditions.SuccessThreshold, DefaultRecoverySuccessThreshold),
		FailureAction:                   firstNonEmpty(record.FailureAction.Type, DefaultFailureAction),
		RecoveryAction:                  record.RecoveryAction,
	}
	if policy.TemporaryDisableAfterFailures > 0 && policy.TemporaryDisableDurationSeconds <= 0 {
		policy.TemporaryDisableDurationSeconds = DefaultTemporaryDisableDurationSeconds
	}
	return policy
}

func RecordFromControlPolicy(policy ControlPolicy) storage.MonitoringPolicyRecord {
	return storage.MonitoringPolicyRecord{
		ID:                              policy.ID,
		SiteID:                          policy.SiteID,
		Name:                            policy.Name,
		Scope:                           policy.Scope,
		AccountID:                       policy.AccountID,
		CheckIntervalSeconds:            policy.CheckIntervalSeconds,
		RecoveryCheckIntervalSeconds:    policy.RecoveryCheckIntervalSeconds,
		MinSuccessModelCount:            policy.MinSuccessModelCount,
		LatencyThresholdMS:              policy.LatencyThresholdMS,
		TemporaryDisableAfterFailures:   policy.TemporaryDisableAfterFailures,
		TemporaryDisableDurationSeconds: policy.TemporaryDisableDurationSeconds,
		Probe: storage.ProbePolicy{
			Enabled:                      true,
			Strategy:                     "passive_first",
			IdleProbeIntervalSeconds:     policy.CheckIntervalSeconds,
			RecoveryProbeIntervalSeconds: policy.RecoveryCheckIntervalSeconds,
			Models:                       append([]string(nil), policy.Models...),
			TimeoutMS:                    policy.RequestTimeoutMS,
			MaxModelsPerRound:            policy.MaxModelsPerRound,
		},
		FailureConditions: storage.FailureConditionsPolicy{
			Operator:                 "or",
			ProbeConsecutiveFailures: policy.FailureThreshold,
		},
		FailureAction: storage.FailureActionPolicy{
			Type:                              firstNonEmpty(policy.FailureAction, DefaultFailureAction),
			DurationSeconds:                   policy.FailureDurationSeconds,
			MaxRepeatedEjectionsBeforeDisable: policy.TemporaryDisableAfterFailures,
		},
		RecoveryConditions: storage.RecoveryConditionsPolicy{
			SuccessThreshold: policy.RecoverySuccessThreshold,
			MaxLatencyMS:     policy.LatencyThresholdMS,
		},
		RecoveryAction: policy.RecoveryAction,
	}
}

func ValidateControlPolicy(policy ControlPolicy) error {
	if policy.CheckIntervalSeconds < 30 {
		return fmt.Errorf("check_interval_seconds must be at least 30")
	}
	if policy.FailureThreshold < 1 {
		return fmt.Errorf("failure_threshold must be at least 1")
	}
	if policy.RecoverySuccessThreshold < 1 {
		return fmt.Errorf("recovery_success_threshold must be at least 1")
	}
	if policy.MaxModelsPerRound < 1 {
		return fmt.Errorf("max_models_per_round must be at least 1")
	}
	if policy.MinSuccessModelCount < 1 {
		return fmt.Errorf("min_success_model_count must be at least 1")
	}
	if policy.MinSuccessModelCount > policy.MaxModelsPerRound {
		return fmt.Errorf("min_success_model_count cannot exceed max_models_per_round")
	}
	if len(policy.Models) > 0 && policy.MaxModelsPerRound > len(policy.Models) {
		return fmt.Errorf("max_models_per_round cannot exceed model list length")
	}
	if policy.RequestTimeoutMS <= 0 {
		return fmt.Errorf("request_timeout_ms must be positive")
	}
	if policy.LatencyThresholdMS <= 0 {
		return fmt.Errorf("latency_threshold_ms must be positive")
	}
	if policy.TemporaryDisableAfterFailures > 0 && policy.TemporaryDisableAfterFailures < policy.FailureThreshold {
		return fmt.Errorf("temporary_disable_after_failures cannot be lower than failure_threshold")
	}
	return nil
}

func firstPositive(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
