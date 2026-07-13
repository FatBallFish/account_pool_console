package monitor

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/actuator"
	"github.com/FatBallFish/account_pool_console/backend/internal/control"
	"github.com/FatBallFish/account_pool_console/backend/internal/decision"
	"github.com/FatBallFish/account_pool_console/backend/internal/dispatchscore"
	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/health"
	"github.com/FatBallFish/account_pool_console/backend/internal/inventory"
	policyresolver "github.com/FatBallFish/account_pool_console/backend/internal/policy"
	"github.com/FatBallFish/account_pool_console/backend/internal/probe"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

type InventorySource interface {
	FetchAssetSnapshot(ctx context.Context) (domain.AssetSnapshot, error)
}

type PassiveSignalSource interface {
	FetchPassiveSignals(ctx context.Context, query health.PassiveSignalQuery) (map[int64]health.Signals, error)
}

type Store interface {
	GetSite(ctx context.Context, siteID string) (domain.Site, bool, error)
	SaveInventory(ctx context.Context, siteID string, inventory domain.Inventory) error
	GetLatestInventory(ctx context.Context, siteID string) (storage.InventoryRecord, bool, error)
	GetLatestProbeRun(ctx context.Context, siteID string, accountID int64) (storage.ProbeRunRecord, bool, error)
	SaveProbeRun(ctx context.Context, run storage.ProbeRunRecord) (storage.ProbeRunRecord, error)
	SaveAccountControlState(ctx context.Context, record storage.AccountControlStateRecord) (storage.AccountControlStateRecord, error)
	GetAccountControlState(ctx context.Context, siteID string, accountID int64) (storage.AccountControlStateRecord, bool, error)
	SaveDecisionPlan(ctx context.Context, plan storage.DecisionPlanRecord) (storage.DecisionPlanRecord, error)
	SaveEvent(ctx context.Context, event storage.EventRecord) (storage.SaveEventResult, error)
	ListUpstreamKeys(ctx context.Context, siteID string) ([]storage.UpstreamKeyRecord, error)
	ListMonitoringPolicies(ctx context.Context, siteID string) ([]storage.MonitoringPolicyRecord, error)
	actuator.RunStore
}

type localSiteStore interface {
	GetLocalSite(ctx context.Context) (domain.LocalSite, bool, error)
}

type InventorySourceFactory func(site domain.Site) InventorySource
type PassiveSignalSourceFactory func(site domain.Site) PassiveSignalSource
type ActuatorTargetFactory func(site domain.Site) actuator.Target

type Config struct {
	Store                      Store
	InventorySourceFactory     InventorySourceFactory
	PassiveSignalSourceFactory PassiveSignalSourceFactory
	ActuatorTargetFactory      ActuatorTargetFactory
	Now                        func() time.Time
}

type Service struct {
	store                      Store
	inventorySourceFactory     InventorySourceFactory
	passiveSignalSourceFactory PassiveSignalSourceFactory
	actuatorTargetFactory      ActuatorTargetFactory
	now                        func() time.Time
}

type RunRequest struct {
	SiteID         string
	SyncInventory  bool
	ApplyMode      string
	IdempotencyKey string
}

type RunSummary struct {
	SiteID             string `json:"site_id"`
	Synced             bool   `json:"synced"`
	PlanID             string `json:"plan_id,omitempty"`
	ActionCount        int    `json:"action_count"`
	ActuatorRunID      string `json:"actuator_run_id,omitempty"`
	AppliedActionCount int    `json:"applied_action_count"`
	FailedActionCount  int    `json:"failed_action_count"`
}

func NewService(cfg Config) *Service {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Service{
		store:                      cfg.Store,
		inventorySourceFactory:     cfg.InventorySourceFactory,
		passiveSignalSourceFactory: cfg.PassiveSignalSourceFactory,
		actuatorTargetFactory:      cfg.ActuatorTargetFactory,
		now:                        now,
	}
}

func (s *Service) RunOnce(ctx context.Context, req RunRequest) (RunSummary, error) {
	if s == nil || s.store == nil {
		return RunSummary{}, fmt.Errorf("monitor store is required")
	}
	if req.SiteID == "" {
		return RunSummary{}, fmt.Errorf("site ID is required")
	}
	site, ok, err := s.resolveSite(ctx, req.SiteID)
	if err != nil {
		return RunSummary{}, err
	}
	if !ok {
		return RunSummary{}, fmt.Errorf("site not found")
	}

	summary := RunSummary{SiteID: req.SiteID}
	if req.SyncInventory {
		if err := s.syncInventory(ctx, site); err != nil {
			return RunSummary{}, err
		}
		summary.Synced = true
	}
	record, ok, err := s.store.GetLatestInventory(ctx, req.SiteID)
	if err != nil {
		return RunSummary{}, err
	}
	if !ok {
		return RunSummary{}, fmt.Errorf("inventory not found")
	}

	healthResults := map[int64]health.Result{}
	if err := s.runDueProbeRounds(ctx, site, record.Inventory.Accounts); err != nil {
		return RunSummary{}, err
	}
	for _, account := range record.Inventory.Accounts {
		state, hasState, err := s.store.GetAccountControlState(ctx, req.SiteID, account.RemoteID)
		if err != nil {
			return RunSummary{}, err
		}
		run, hasRun, err := s.store.GetLatestProbeRun(ctx, req.SiteID, account.RemoteID)
		if err != nil {
			return RunSummary{}, err
		}
		policy, err := s.controlPolicyForAccount(ctx, req.SiteID, account)
		if err != nil {
			return RunSummary{}, err
		}
		healthResults[account.RemoteID] = dispatchscore.Evaluate(account, state, hasState, run, hasRun, policy)
	}
	controlActions, controlAccountIDs, err := s.runControlTransitions(ctx, req.SiteID, record.Inventory.Accounts)
	if err != nil {
		return RunSummary{}, err
	}

	plan := decision.NewEngine(s.decisionPolicy(ctx, req.SiteID)).BuildShadowPlanWithCosts(
		req.SiteID,
		record.Inventory.Accounts,
		healthResults,
		s.accountCostMap(ctx, req.SiteID, record.Inventory.Accounts),
	)
	plan.Actions = filterLegacyActionsForControlledAccounts(plan.Actions, controlAccountIDs)
	plan.Actions = append(plan.Actions, controlActions...)
	savedPlan, err := s.store.SaveDecisionPlan(ctx, decisionPlanToRecord(plan))
	if err != nil {
		return RunSummary{}, err
	}
	summary.PlanID = savedPlan.ID
	summary.ActionCount = len(savedPlan.Actions)

	if req.ApplyMode != "" {
		run, err := actuator.NewService(s.actuatorTarget(site), s.store).Apply(ctx, actuator.ApplyRequest{
			SiteID:         req.SiteID,
			Plan:           savedPlan,
			Mode:           req.ApplyMode,
			IdempotencyKey: req.IdempotencyKey,
			Now:            s.now(),
		})
		if err != nil {
			return RunSummary{}, err
		}
		summary.ActuatorRunID = run.ID
		for _, result := range run.Results {
			if result.Error != "" {
				summary.FailedActionCount++
			} else if result.Applied {
				summary.AppliedActionCount++
			}
		}
	}

	if _, err := s.store.SaveEvent(ctx, storage.EventRecord{
		SiteID:    req.SiteID,
		Level:     "info",
		EventType: "monitor_cycle_completed",
		Title:     "监控周期完成",
		Message:   fmt.Sprintf("已生成 %d 个调度动作", summary.ActionCount),
		Payload: map[string]any{
			"plan_id":               summary.PlanID,
			"action_count":          summary.ActionCount,
			"apply_mode":            req.ApplyMode,
			"actuator_run_id":       summary.ActuatorRunID,
			"applied_action_count":  summary.AppliedActionCount,
			"failed_action_count":   summary.FailedActionCount,
			"sync_inventory":        req.SyncInventory,
			"inventory_account_num": len(record.Inventory.Accounts),
		},
		CreatedAt: s.now(),
	}); err != nil {
		return RunSummary{}, err
	}

	return summary, nil
}

func (s *Service) resolveSite(ctx context.Context, siteID string) (domain.Site, bool, error) {
	site, ok, err := s.store.GetSite(ctx, siteID)
	if err != nil || ok || siteID != "local" {
		return site, ok, err
	}
	localStore, ok := s.store.(localSiteStore)
	if !ok {
		return domain.Site{}, false, nil
	}
	local, localOK, err := localStore.GetLocalSite(ctx)
	if err != nil || !localOK {
		return domain.Site{}, localOK, err
	}
	return domain.Site{
		ID:         local.ID,
		Name:       local.Name,
		BaseURL:    local.BaseURL,
		AdminToken: local.AdminToken,
		Role:       domain.SiteRoleLocal,
		Status:     local.Status,
		LastSyncAt: local.LastSyncAt,
		CreatedAt:  local.CreatedAt,
		UpdatedAt:  local.UpdatedAt,
	}, true, nil
}

func (s *Service) syncInventory(ctx context.Context, site domain.Site) error {
	if s.inventorySourceFactory == nil {
		return fmt.Errorf("inventory source factory is not configured")
	}
	source := s.inventorySourceFactory(site)
	if source == nil {
		return fmt.Errorf("inventory source is not configured")
	}
	result, err := inventory.NewService(source).Sync(ctx)
	if err != nil {
		return err
	}
	return s.store.SaveInventory(ctx, site.ID, result.Inventory)
}

func (s *Service) fetchPassiveSignals(ctx context.Context, site domain.Site, accounts []domain.AccountMirror, policy health.Policy) map[int64]health.Signals {
	if s.passiveSignalSourceFactory == nil {
		return map[int64]health.Signals{}
	}
	source := s.passiveSignalSourceFactory(site)
	if source == nil {
		return map[int64]health.Signals{}
	}
	accountIDs := make([]int64, 0, len(accounts))
	for _, account := range accounts {
		accountIDs = append(accountIDs, account.RemoteID)
	}
	now := s.now()
	signals, err := source.FetchPassiveSignals(ctx, health.PassiveSignalQuery{
		AccountIDs: accountIDs,
		StartTime:  now.Add(-passiveWindow(ctx, s.store, site.ID)),
		EndTime:    now,
	})
	if err != nil || signals == nil {
		return map[int64]health.Signals{}
	}
	return signals
}

func (s *Service) runControlTransitions(ctx context.Context, siteID string, accounts []domain.AccountMirror) ([]decision.Action, map[int64]bool, error) {
	actions := []decision.Action{}
	controlledAccountIDs := map[int64]bool{}
	for _, account := range accounts {
		state, ok, err := s.store.GetAccountControlState(ctx, siteID, account.RemoteID)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		controlledAccountIDs[account.RemoteID] = true
		if !state.MonitorEnabled {
			continue
		}
		now := s.now()
		state, preEvents := advanceTimedControlState(state, now)
		probeRun, hasProbeRun, err := s.store.GetLatestProbeRun(ctx, siteID, account.RemoteID)
		if err != nil {
			return nil, nil, err
		}
		if !hasProbeRun {
			if len(preEvents) > 0 {
				if _, err := s.store.SaveAccountControlState(ctx, state); err != nil {
					return nil, nil, err
				}
				if err := s.saveControlEvents(ctx, siteID, account.RemoteID, preEvents, "timer_elapsed", ""); err != nil {
					return nil, nil, err
				}
			}
			continue
		}
		if probeRunAlreadyProcessed(state, probeRun) {
			if len(preEvents) > 0 {
				if _, err := s.store.SaveAccountControlState(ctx, state); err != nil {
					return nil, nil, err
				}
				if err := s.saveControlEvents(ctx, siteID, account.RemoteID, preEvents, "timer_elapsed", probeRun.ID); err != nil {
					return nil, nil, err
				}
			}
			continue
		}
		policy, err := s.controlPolicyForAccount(ctx, siteID, account)
		if err != nil {
			return nil, nil, err
		}
		out := control.ReduceState(control.TransitionInput{
			Now:     now,
			Current: state,
			Policy:  policy,
			Signal: control.RoundSignal{
				RoundPassed: probeRun.Status == control.ProbeRunStatusPassed,
				Source:      "probe",
				Message:     probeRun.Status,
				ProbeRunID:  probeRun.ID,
			},
		})
		if _, err := s.store.SaveAccountControlState(ctx, out.State); err != nil {
			return nil, nil, err
		}
		eventTypes := append(preEvents, out.EventTypes...)
		if err := s.saveControlEvents(ctx, siteID, account.RemoteID, eventTypes, out.Reason, probeRun.ID); err != nil {
			return nil, nil, err
		}
		if out.Action != nil && !out.SuggestionOnly {
			action := *out.Action
			action.AccountName = account.Name
			action.Platform = account.Platform
			action.CurrentPriority = account.Priority
			action.TargetPriority = account.Priority
			actions = append(actions, action)
		}
	}
	return actions, controlledAccountIDs, nil
}

func (s *Service) runDueProbeRounds(ctx context.Context, site domain.Site, accounts []domain.AccountMirror) error {
	now := s.now()
	for _, account := range accounts {
		state, ok, err := s.store.GetAccountControlState(ctx, site.ID, account.RemoteID)
		if err != nil {
			return err
		}
		if !ok || !state.MonitorEnabled || state.ManualPaused {
			continue
		}
		policy, err := s.controlPolicyForAccount(ctx, site.ID, account)
		if err != nil {
			return err
		}
		latest, hasLatest, err := s.store.GetLatestProbeRun(ctx, site.ID, account.RemoteID)
		if err != nil {
			return err
		}
		if hasLatest && !probeDue(state, latest, policy, now) {
			continue
		}
		models := selectProbeModels(policy, account)
		if len(models) == 0 {
			continue
		}
		platform := strings.ToLower(strings.TrimSpace(firstNonEmpty(account.Platform, "openai_compatible")))
		adapter, ok := probeAdapterForPlatform(platform)
		if !ok {
			continue
		}
		baseURL := strings.TrimSpace(site.BaseURL)
		apiKey := strings.TrimSpace(site.AdminToken)
		if baseURL == "" || apiKey == "" {
			continue
		}
		startedAt := now
		results := make([]storage.ProbeRunResultRecord, 0, len(models))
		runner := probe.NewRunner(http.DefaultClient, time.Duration(policy.RequestTimeoutMS)*time.Millisecond)
		for _, model := range models {
			result, err := runner.Run(ctx, adapter, probe.Target{BaseURL: baseURL, APIKey: apiKey, Model: model})
			if err != nil {
				result = probe.Result{Status: probe.StatusFailed, Message: err.Error()}
			}
			results = append(results, probeRunResultFromProbe(model, result))
		}
		run := control.AggregateProbeRound(results, policy)
		run.SiteID = site.ID
		run.AccountID = account.RemoteID
		run.PolicyID = policy.ID
		run.StartedAt = startedAt
		run.FinishedAt = s.now()
		if _, err := s.store.SaveProbeRun(ctx, run); err != nil {
			return err
		}
	}
	return nil
}

func probeDue(state storage.AccountControlStateRecord, latest storage.ProbeRunRecord, policy control.ControlPolicy, now time.Time) bool {
	observedAt := probeRunObservedAt(latest)
	if observedAt.IsZero() {
		return true
	}
	intervalSeconds := policy.CheckIntervalSeconds
	if state.ControlState == control.ControlStateRecovering ||
		state.ControlState == control.ControlStateTempUnschedulable ||
		state.ControlState == control.ControlStateTemporarilyDisabled {
		intervalSeconds = policy.RecoveryCheckIntervalSeconds
	}
	if intervalSeconds <= 0 {
		intervalSeconds = control.DefaultCheckIntervalSeconds
	}
	return !observedAt.Add(time.Duration(intervalSeconds) * time.Second).After(now)
}

func selectProbeModels(policy control.ControlPolicy, account domain.AccountMirror) []string {
	models := cleanStringList(policy.Models)
	if len(models) == 0 {
		models = cleanStringList(account.AvailableModels)
	}
	if len(models) == 0 {
		return nil
	}
	maxModels := policy.MaxModelsPerRound
	if maxModels <= 0 {
		maxModels = control.DefaultMaxModelsPerRound
	}
	if maxModels > len(models) {
		maxModels = len(models)
	}
	return append([]string(nil), models[:maxModels]...)
}

func cleanStringList(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func probeRunResultFromProbe(model string, result probe.Result) storage.ProbeRunResultRecord {
	status := "failed"
	if result.Status == probe.StatusOperational {
		status = "success"
	}
	return storage.ProbeRunResultRecord{
		Model:      model,
		Status:     status,
		StatusCode: result.StatusCode,
		LatencyMS:  result.LatencyMS,
		TTFTMS:     result.TTFTMS,
		Message:    result.Message,
	}
}

func probeAdapterForPlatform(platform string) (probe.Adapter, bool) {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "", "openai", "openai_compatible", "openai-compatible":
		return probe.OpenAICompatibleAdapter{}, true
	case "anthropic", "claude":
		return probe.AnthropicAdapter{}, true
	case "gemini", "google":
		return probe.GeminiAdapter{}, true
	default:
		return nil, false
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func advanceTimedControlState(state storage.AccountControlStateRecord, now time.Time) (storage.AccountControlStateRecord, []string) {
	if !state.MonitorEnabled || state.ManualPaused {
		return state, nil
	}
	if state.ControlState == control.ControlStateTempUnschedulable &&
		state.EjectedUntil != nil &&
		!now.Before(*state.EjectedUntil) {
		state.ControlState = control.ControlStateRecovering
		state.ConsecutiveSuccesses = 0
		state.EjectedUntil = nil
		return state, []string{"account_recovery_started"}
	}
	if state.ControlState == control.ControlStateTemporarilyDisabled &&
		state.DisabledUntil != nil &&
		!now.Before(*state.DisabledUntil) {
		state.ControlState = control.ControlStateRecovering
		state.ConsecutiveSuccesses = 0
		state.DisabledUntil = nil
		return state, []string{"account_recovery_started"}
	}
	return state, nil
}

func probeRunAlreadyProcessed(state storage.AccountControlStateRecord, probeRun storage.ProbeRunRecord) bool {
	if state.LastProbeAt == nil {
		return false
	}
	return !probeRunObservedAt(probeRun).After(*state.LastProbeAt)
}

func probeRunObservedAt(probeRun storage.ProbeRunRecord) time.Time {
	if !probeRun.FinishedAt.IsZero() {
		return probeRun.FinishedAt
	}
	if !probeRun.StartedAt.IsZero() {
		return probeRun.StartedAt
	}
	return probeRun.CreatedAt
}

func (s *Service) controlPolicyForAccount(ctx context.Context, siteID string, account domain.AccountMirror) (control.ControlPolicy, error) {
	policies, err := s.store.ListMonitoringPolicies(ctx, siteID)
	if err != nil {
		return control.ControlPolicy{}, err
	}
	resolved, _ := policyresolver.ResolveMonitoringPolicy(policies, policyresolver.Context{
		SiteID:    siteID,
		Platform:  account.Platform,
		GroupIDs:  append([]int64(nil), account.GroupIDs...),
		AccountID: account.RemoteID,
	})
	policy := control.ControlPolicyFromRecord(resolved)
	policy.SiteID = siteID
	policy.AccountID = account.RemoteID
	return policy, nil
}

func (s *Service) saveControlEvents(ctx context.Context, siteID string, accountID int64, eventTypes []string, reason string, probeRunID string) error {
	for _, eventType := range eventTypes {
		if _, err := s.store.SaveEvent(ctx, storage.EventRecord{
			SiteID:    siteID,
			AccountID: accountID,
			Level:     controlEventLevel(eventType),
			EventType: eventType,
			Title:     eventType,
			Message:   reason,
			Payload: map[string]any{
				"probe_run_id": probeRunID,
				"reason":       reason,
			},
			CreatedAt: s.now(),
		}); err != nil {
			return err
		}
	}
	return nil
}

func controlEventLevel(eventType string) string {
	switch eventType {
	case "account_probe_round_failed", "account_failure_threshold_reached", "account_temporarily_disabled":
		return "warning"
	default:
		return "info"
	}
}

func filterLegacyActionsForControlledAccounts(actions []decision.Action, controlledAccountIDs map[int64]bool) []decision.Action {
	if len(actions) == 0 || len(controlledAccountIDs) == 0 {
		return actions
	}
	out := make([]decision.Action, 0, len(actions))
	for _, action := range actions {
		if controlledAccountIDs[action.AccountID] {
			continue
		}
		out = append(out, action)
	}
	return out
}

func (s *Service) actuatorTarget(site domain.Site) actuator.Target {
	if s.actuatorTargetFactory == nil {
		return nil
	}
	return s.actuatorTargetFactory(site)
}

func (s *Service) healthPolicy(ctx context.Context, siteID string) health.Policy {
	out := defaultHealthPolicy()
	policies, err := s.store.ListMonitoringPolicies(ctx, siteID)
	if err != nil {
		return out
	}
	resolved, matched := policyresolver.ResolveMonitoringPolicy(policies, policyresolver.Context{SiteID: siteID})
	if len(matched) == 0 {
		return out
	}
	if resolved.PassiveDetection.MinSamples > 0 {
		out.MinPassiveSamples = resolved.PassiveDetection.MinSamples
	}
	out.ScoreDecayWhenNoSample = resolved.PassiveDetection.ScoreDecayWhenNoSamples
	out.ProbeEnabled = resolved.Probe.Enabled
	if resolved.Probe.IdleProbeAfterSeconds > 0 {
		out.IdleProbeAfter = time.Duration(resolved.Probe.IdleProbeAfterSeconds) * time.Second
	}
	if resolved.RecoveryConditions.MaxLatencyMS > 0 {
		out.MaxLatencyMS = resolved.RecoveryConditions.MaxLatencyMS
	}
	if resolved.RecoveryConditions.MaxTTFTMS > 0 {
		out.MaxTTFTMS = resolved.RecoveryConditions.MaxTTFTMS
	}
	return out
}

func (s *Service) decisionPolicy(ctx context.Context, siteID string) decision.Policy {
	out := decision.DefaultPolicy()
	policies, err := s.store.ListMonitoringPolicies(ctx, siteID)
	if err != nil {
		return out
	}
	resolved, matched := policyresolver.ResolveMonitoringPolicy(policies, policyresolver.Context{SiteID: siteID})
	if len(matched) == 0 {
		return out
	}
	if resolved.Mode != "" {
		out.Mode = resolved.Mode
	}
	if len(resolved.HealthyPriorityBuckets) > 0 {
		out.HealthyPriorityBuckets = append([]int(nil), resolved.HealthyPriorityBuckets...)
	}
	if len(resolved.FailureConditions.ProbeFailureStatusCodes) > 0 {
		out.ProbeFailureStatusCodes = append([]int(nil), resolved.FailureConditions.ProbeFailureStatusCodes...)
	}
	if resolved.FailureAction.DurationSeconds > 0 {
		out.TempUnschedulableTTL = time.Duration(resolved.FailureAction.DurationSeconds) * time.Second
	}
	return out
}

func (s *Service) accountCostMap(ctx context.Context, siteID string, accounts []domain.AccountMirror) map[int64]float64 {
	keys, err := s.store.ListUpstreamKeys(ctx, siteID)
	if err != nil || len(keys) == 0 {
		return nil
	}
	costByGroup := map[int64]float64{}
	for _, key := range keys {
		if key.GroupID <= 0 || key.CostCNYPerUSD <= 0 {
			continue
		}
		current, ok := costByGroup[key.GroupID]
		if !ok || key.CostCNYPerUSD < current {
			costByGroup[key.GroupID] = key.CostCNYPerUSD
		}
	}
	out := map[int64]float64{}
	for _, account := range accounts {
		for _, groupID := range account.GroupIDs {
			cost, ok := costByGroup[groupID]
			if !ok {
				continue
			}
			current, exists := out[account.RemoteID]
			if !exists || cost < current {
				out[account.RemoteID] = cost
			}
		}
	}
	return out
}

func defaultHealthPolicy() health.Policy {
	return health.Policy{
		MinPassiveSamples:      10,
		MaxLatencyMS:           10000,
		MaxTTFTMS:              10000,
		IdleProbeAfter:         30 * time.Minute,
		ScoreDecayWhenNoSample: true,
		ProbeEnabled:           true,
	}
}

func passiveWindow(ctx context.Context, store Store, siteID string) time.Duration {
	policies, err := store.ListMonitoringPolicies(ctx, siteID)
	if err != nil {
		return 5 * time.Minute
	}
	resolved, matched := policyresolver.ResolveMonitoringPolicy(policies, policyresolver.Context{SiteID: siteID})
	if len(matched) == 0 || resolved.PassiveDetection.WindowSeconds <= 0 {
		return 5 * time.Minute
	}
	return time.Duration(resolved.PassiveDetection.WindowSeconds) * time.Second
}

func decisionPlanToRecord(plan decision.Plan) storage.DecisionPlanRecord {
	actions := make([]storage.DecisionActionRecord, 0, len(plan.Actions))
	for _, action := range plan.Actions {
		actions = append(actions, storage.DecisionActionRecord{
			AccountID:       action.AccountID,
			AccountName:     action.AccountName,
			Platform:        action.Platform,
			ActionType:      action.ActionType,
			Reason:          action.Reason,
			CurrentPriority: action.CurrentPriority,
			TargetPriority:  action.TargetPriority,
			TTLSeconds:      action.TTLSeconds,
			Signals:         append([]string(nil), action.Signals...),
		})
	}
	return storage.DecisionPlanRecord{
		SiteID:    plan.SiteID,
		Mode:      plan.Mode,
		CreatedAt: plan.CreatedAt,
		Actions:   actions,
	}
}
