package policy

import "github.com/FatBallFish/account_pool_console/backend/internal/storage"

const (
	ScopeGlobal   = "global"
	ScopePlatform = "platform"
	ScopeGroup    = "group"
	ScopeAccount  = "account"
)

type Context struct {
	SiteID    string
	Platform  string
	GroupIDs  []int64
	AccountID int64
}

func ResolveMonitoringPolicy(policies []storage.MonitoringPolicyRecord, ctx Context) (storage.MonitoringPolicyRecord, []storage.MonitoringPolicyRecord) {
	matched := make([]storage.MonitoringPolicyRecord, 0, 4)
	for _, scope := range []string{ScopeGlobal, ScopePlatform, ScopeGroup, ScopeAccount} {
		for _, candidate := range policies {
			if !policyMatches(candidate, ctx, scope) {
				continue
			}
			matched = append(matched, candidate)
		}
	}
	var resolved storage.MonitoringPolicyRecord
	for index, candidate := range matched {
		if index == 0 || !hasConfiguredMetadata(candidate.ConfiguredFields) {
			mergePolicy(&resolved, candidate)
			continue
		}
		mergePolicyConfiguredFields(&resolved, candidate)
	}
	return resolved, matched
}

func policyMatches(policy storage.MonitoringPolicyRecord, ctx Context, scope string) bool {
	if policy.SiteID != ctx.SiteID || policy.Scope != scope {
		return false
	}
	switch scope {
	case ScopeGlobal:
		return true
	case ScopePlatform:
		return policy.Platform == ctx.Platform
	case ScopeGroup:
		return containsInt64(ctx.GroupIDs, policy.GroupID)
	case ScopeAccount:
		return policy.AccountID == ctx.AccountID
	default:
		return false
	}
}

func mergePolicy(dst *storage.MonitoringPolicyRecord, src storage.MonitoringPolicyRecord) {
	if dst.ID == "" {
		dst.ID = src.ID
	}
	if src.SiteID != "" {
		dst.SiteID = src.SiteID
	}
	if src.Name != "" {
		dst.Name = src.Name
	}
	if src.Scope != "" {
		dst.Scope = src.Scope
	}
	if src.Platform != "" {
		dst.Platform = src.Platform
	}
	if src.GroupID != 0 {
		dst.GroupID = src.GroupID
	}
	if src.AccountID != 0 {
		dst.AccountID = src.AccountID
	}
	if src.Mode != "" {
		dst.Mode = src.Mode
	}
	if src.HealthyPriorityBuckets != nil {
		dst.HealthyPriorityBuckets = append([]int(nil), src.HealthyPriorityBuckets...)
	}
	if src.CheckIntervalSeconds != 0 {
		dst.CheckIntervalSeconds = src.CheckIntervalSeconds
	}
	if src.RecoveryCheckIntervalSeconds != 0 {
		dst.RecoveryCheckIntervalSeconds = src.RecoveryCheckIntervalSeconds
	}
	if src.MinSuccessModelCount != 0 {
		dst.MinSuccessModelCount = src.MinSuccessModelCount
	}
	if src.LatencyThresholdMS != 0 {
		dst.LatencyThresholdMS = src.LatencyThresholdMS
	}
	if src.TemporaryDisableAfterFailures != 0 {
		dst.TemporaryDisableAfterFailures = src.TemporaryDisableAfterFailures
	}
	if src.TemporaryDisableDurationSeconds != 0 {
		dst.TemporaryDisableDurationSeconds = src.TemporaryDisableDurationSeconds
	}
	mergePassiveDetection(&dst.PassiveDetection, src.PassiveDetection)
	mergeProbe(&dst.Probe, src.Probe, src.ExplicitEmptyFields)
	mergeFailureConditions(&dst.FailureConditions, src.FailureConditions)
	mergeFailureAction(&dst.FailureAction, src.FailureAction)
	mergeRecoveryConditions(&dst.RecoveryConditions, src.RecoveryConditions)
	mergeRecoveryAction(&dst.RecoveryAction, src.RecoveryAction)
}

func mergePolicyConfiguredFields(dst *storage.MonitoringPolicyRecord, src storage.MonitoringPolicyRecord) {
	if src.ConfiguredFields.Mode {
		dst.Mode = src.Mode
	}
	if src.ConfiguredFields.HealthyPriorityBuckets {
		dst.HealthyPriorityBuckets = append([]int(nil), src.HealthyPriorityBuckets...)
	}
	if src.ConfiguredFields.Probe.Enabled || src.ConfiguredFields.Probe.Strategy || src.ConfiguredFields.Probe.IdleProbeAfterSeconds ||
		src.ConfiguredFields.Probe.IdleProbeIntervalSeconds || src.ConfiguredFields.Probe.RecoveryProbeIntervalSeconds ||
		src.ConfiguredFields.Probe.JitterSeconds || src.ConfiguredFields.Probe.Adapter || src.ConfiguredFields.Probe.APIMode ||
		src.ConfiguredFields.Probe.Models || src.ConfiguredFields.Probe.TimeoutMS || src.ConfiguredFields.Probe.TTFTTimeoutMS ||
		src.ConfiguredFields.Probe.MaxModelsPerRound {
		mergeProbeConfiguredFields(&dst.Probe, src.Probe, src.ConfiguredFields.Probe, src.ExplicitEmptyFields)
	}
	mergePassiveDetectionConfiguredFields(&dst.PassiveDetection, src.PassiveDetection, src.ConfiguredFields.PassiveDetection)
	mergeFailureConditionsConfiguredFields(&dst.FailureConditions, src.FailureConditions, src.ConfiguredFields.FailureConditions)
	mergeFailureActionConfiguredFields(&dst.FailureAction, src.FailureAction, src.ConfiguredFields.FailureAction)
	mergeRecoveryConditionsConfiguredFields(&dst.RecoveryConditions, src.RecoveryConditions, src.ConfiguredFields.RecoveryConditions)
	mergeRecoveryActionConfiguredFields(&dst.RecoveryAction, src.RecoveryAction, src.ConfiguredFields.RecoveryAction)
}

func mergePassiveDetection(dst *storage.PassiveDetectionPolicy, src storage.PassiveDetectionPolicy) {
	if src.WindowSeconds != 0 {
		dst.Enabled = src.Enabled
		dst.WindowSeconds = src.WindowSeconds
	}
	if src.MinSamples != 0 {
		dst.MinSamples = src.MinSamples
	}
	if src.PreferPassiveWhenSamplesEnough {
		dst.PreferPassiveWhenSamplesEnough = true
	}
	if src.ScoreDecayWhenNoSamples {
		dst.ScoreDecayWhenNoSamples = true
	}
}

func mergeProbe(dst *storage.ProbePolicy, src storage.ProbePolicy, explicit storage.MonitoringPolicyExplicitEmpty) {
	if src.Strategy != "" {
		dst.Enabled = src.Enabled
		dst.Strategy = src.Strategy
	}
	if src.IdleProbeAfterSeconds != 0 {
		dst.IdleProbeAfterSeconds = src.IdleProbeAfterSeconds
	}
	if src.IdleProbeIntervalSeconds != 0 {
		dst.IdleProbeIntervalSeconds = src.IdleProbeIntervalSeconds
	}
	if src.RecoveryProbeIntervalSeconds != 0 {
		dst.RecoveryProbeIntervalSeconds = src.RecoveryProbeIntervalSeconds
	}
	if src.JitterSeconds != 0 {
		dst.JitterSeconds = src.JitterSeconds
	}
	if src.Adapter != "" {
		dst.Adapter = src.Adapter
	}
	if src.APIMode != "" {
		dst.APIMode = src.APIMode
	}
	if explicit.ProbeModels {
		dst.Models = []string{}
	} else if src.Models != nil {
		dst.Models = append([]string(nil), src.Models...)
	}
	if src.TimeoutMS != 0 {
		dst.TimeoutMS = src.TimeoutMS
	}
	if src.TTFTTimeoutMS != 0 {
		dst.TTFTTimeoutMS = src.TTFTTimeoutMS
	}
	if src.MaxModelsPerRound != 0 {
		dst.MaxModelsPerRound = src.MaxModelsPerRound
	}
}

func mergeFailureConditions(dst *storage.FailureConditionsPolicy, src storage.FailureConditionsPolicy) {
	if src.Operator != "" {
		dst.Operator = src.Operator
	}
	if src.ProbeConsecutiveFailures != 0 {
		dst.ProbeConsecutiveFailures = src.ProbeConsecutiveFailures
	}
	if src.ProbeFailureStatusCodes != nil {
		dst.ProbeFailureStatusCodes = append([]int(nil), src.ProbeFailureStatusCodes...)
	}
	if src.PassiveErrorWindowSeconds != 0 {
		dst.PassiveErrorWindowSeconds = src.PassiveErrorWindowSeconds
	}
	if src.PassiveErrorStatusCodes != nil {
		dst.PassiveErrorStatusCodes = append([]int(nil), src.PassiveErrorStatusCodes...)
	}
	if src.PassiveErrorThreshold != 0 {
		dst.PassiveErrorThreshold = src.PassiveErrorThreshold
	}
}

func mergeFailureAction(dst *storage.FailureActionPolicy, src storage.FailureActionPolicy) {
	if src.Type != "" {
		dst.Type = src.Type
	}
	if src.DurationSeconds != 0 {
		dst.DurationSeconds = src.DurationSeconds
	}
	if src.PriorityDelta != 0 {
		dst.PriorityDelta = src.PriorityDelta
	}
	if src.MaxRepeatedEjectionsBeforeDisable != 0 {
		dst.MaxRepeatedEjectionsBeforeDisable = src.MaxRepeatedEjectionsBeforeDisable
	}
}

func mergeRecoveryConditions(dst *storage.RecoveryConditionsPolicy, src storage.RecoveryConditionsPolicy) {
	if src.SuccessThreshold != 0 {
		dst.SuccessThreshold = src.SuccessThreshold
	}
	if src.MinSuccessModels != nil {
		dst.MinSuccessModels = append([]string(nil), src.MinSuccessModels...)
	}
	if src.MinModelSuccessRate != 0 {
		dst.MinModelSuccessRate = src.MinModelSuccessRate
	}
	if src.MaxLatencyMS != 0 {
		dst.MaxLatencyMS = src.MaxLatencyMS
	}
	if src.MaxTTFTMS != 0 {
		dst.MaxTTFTMS = src.MaxTTFTMS
	}
}

func mergeRecoveryAction(dst *storage.RecoveryActionPolicy, src storage.RecoveryActionPolicy) {
	if src.ClearError {
		dst.ClearError = true
	}
	if src.ClearRateLimit {
		dst.ClearRateLimit = true
	}
	if src.SetSchedulable {
		dst.SetSchedulable = true
	}
	if src.RestorePriority {
		dst.RestorePriority = true
	}
}

func mergePassiveDetectionConfiguredFields(dst *storage.PassiveDetectionPolicy, src storage.PassiveDetectionPolicy, fields storage.PassiveDetectionConfiguredFields) {
	if fields.Enabled {
		dst.Enabled = src.Enabled
	}
	if fields.WindowSeconds {
		dst.WindowSeconds = src.WindowSeconds
	}
	if fields.MinSamples {
		dst.MinSamples = src.MinSamples
	}
	if fields.PreferPassiveWhenSamplesEnough {
		dst.PreferPassiveWhenSamplesEnough = src.PreferPassiveWhenSamplesEnough
	}
	if fields.ScoreDecayWhenNoSamples {
		dst.ScoreDecayWhenNoSamples = src.ScoreDecayWhenNoSamples
	}
}

func mergeProbeConfiguredFields(dst *storage.ProbePolicy, src storage.ProbePolicy, fields storage.ProbeConfiguredFields, explicit storage.MonitoringPolicyExplicitEmpty) {
	if fields.Enabled {
		dst.Enabled = src.Enabled
	}
	if fields.Strategy {
		dst.Strategy = src.Strategy
	}
	if fields.IdleProbeAfterSeconds {
		dst.IdleProbeAfterSeconds = src.IdleProbeAfterSeconds
	}
	if fields.IdleProbeIntervalSeconds {
		dst.IdleProbeIntervalSeconds = src.IdleProbeIntervalSeconds
	}
	if fields.RecoveryProbeIntervalSeconds {
		dst.RecoveryProbeIntervalSeconds = src.RecoveryProbeIntervalSeconds
	}
	if fields.JitterSeconds {
		dst.JitterSeconds = src.JitterSeconds
	}
	if fields.Adapter {
		dst.Adapter = src.Adapter
	}
	if fields.APIMode {
		dst.APIMode = src.APIMode
	}
	if fields.Models {
		if explicit.ProbeModels {
			dst.Models = []string{}
		} else {
			dst.Models = append([]string(nil), src.Models...)
		}
	}
	if fields.TimeoutMS {
		dst.TimeoutMS = src.TimeoutMS
	}
	if fields.TTFTTimeoutMS {
		dst.TTFTTimeoutMS = src.TTFTTimeoutMS
	}
	if fields.MaxModelsPerRound {
		dst.MaxModelsPerRound = src.MaxModelsPerRound
	}
}

func mergeFailureConditionsConfiguredFields(dst *storage.FailureConditionsPolicy, src storage.FailureConditionsPolicy, fields storage.FailureConditionsConfiguredFields) {
	if fields.Operator {
		dst.Operator = src.Operator
	}
	if fields.ProbeConsecutiveFailures {
		dst.ProbeConsecutiveFailures = src.ProbeConsecutiveFailures
	}
	if fields.ProbeFailureStatusCodes {
		dst.ProbeFailureStatusCodes = append([]int(nil), src.ProbeFailureStatusCodes...)
	}
	if fields.PassiveErrorWindowSeconds {
		dst.PassiveErrorWindowSeconds = src.PassiveErrorWindowSeconds
	}
	if fields.PassiveErrorStatusCodes {
		dst.PassiveErrorStatusCodes = append([]int(nil), src.PassiveErrorStatusCodes...)
	}
	if fields.PassiveErrorThreshold {
		dst.PassiveErrorThreshold = src.PassiveErrorThreshold
	}
}

func mergeFailureActionConfiguredFields(dst *storage.FailureActionPolicy, src storage.FailureActionPolicy, fields storage.FailureActionConfiguredFields) {
	if fields.Type {
		dst.Type = src.Type
	}
	if fields.DurationSeconds {
		dst.DurationSeconds = src.DurationSeconds
	}
	if fields.PriorityDelta {
		dst.PriorityDelta = src.PriorityDelta
	}
	if fields.MaxRepeatedEjectionsBeforeDisable {
		dst.MaxRepeatedEjectionsBeforeDisable = src.MaxRepeatedEjectionsBeforeDisable
	}
}

func mergeRecoveryConditionsConfiguredFields(dst *storage.RecoveryConditionsPolicy, src storage.RecoveryConditionsPolicy, fields storage.RecoveryConditionsConfiguredFields) {
	if fields.SuccessThreshold {
		dst.SuccessThreshold = src.SuccessThreshold
	}
	if fields.MinSuccessModels {
		dst.MinSuccessModels = append([]string(nil), src.MinSuccessModels...)
	}
	if fields.MinModelSuccessRate {
		dst.MinModelSuccessRate = src.MinModelSuccessRate
	}
	if fields.MaxLatencyMS {
		dst.MaxLatencyMS = src.MaxLatencyMS
	}
	if fields.MaxTTFTMS {
		dst.MaxTTFTMS = src.MaxTTFTMS
	}
}

func mergeRecoveryActionConfiguredFields(dst *storage.RecoveryActionPolicy, src storage.RecoveryActionPolicy, fields storage.RecoveryActionConfiguredFields) {
	if fields.ClearError {
		dst.ClearError = src.ClearError
	}
	if fields.ClearRateLimit {
		dst.ClearRateLimit = src.ClearRateLimit
	}
	if fields.SetSchedulable {
		dst.SetSchedulable = src.SetSchedulable
	}
	if fields.RestorePriority {
		dst.RestorePriority = src.RestorePriority
	}
}

func hasConfiguredMetadata(fields storage.MonitoringPolicyConfigured) bool {
	return fields.Mode ||
		fields.HealthyPriorityBuckets ||
		fields.PassiveDetection.Enabled || fields.PassiveDetection.WindowSeconds || fields.PassiveDetection.MinSamples ||
		fields.PassiveDetection.PreferPassiveWhenSamplesEnough || fields.PassiveDetection.ScoreDecayWhenNoSamples ||
		fields.Probe.Enabled || fields.Probe.Strategy || fields.Probe.IdleProbeAfterSeconds ||
		fields.Probe.IdleProbeIntervalSeconds || fields.Probe.RecoveryProbeIntervalSeconds || fields.Probe.JitterSeconds ||
		fields.Probe.Adapter || fields.Probe.APIMode || fields.Probe.Models || fields.Probe.TimeoutMS ||
		fields.Probe.TTFTTimeoutMS || fields.Probe.MaxModelsPerRound ||
		fields.FailureConditions.Operator || fields.FailureConditions.ProbeConsecutiveFailures ||
		fields.FailureConditions.ProbeFailureStatusCodes || fields.FailureConditions.PassiveErrorWindowSeconds ||
		fields.FailureConditions.PassiveErrorStatusCodes || fields.FailureConditions.PassiveErrorThreshold ||
		fields.FailureAction.Type || fields.FailureAction.DurationSeconds || fields.FailureAction.PriorityDelta ||
		fields.FailureAction.MaxRepeatedEjectionsBeforeDisable ||
		fields.RecoveryConditions.SuccessThreshold || fields.RecoveryConditions.MinSuccessModels ||
		fields.RecoveryConditions.MinModelSuccessRate || fields.RecoveryConditions.MaxLatencyMS ||
		fields.RecoveryConditions.MaxTTFTMS ||
		fields.RecoveryAction.ClearError || fields.RecoveryAction.ClearRateLimit ||
		fields.RecoveryAction.SetSchedulable || fields.RecoveryAction.RestorePriority
}

func containsInt64(values []int64, target int64) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
