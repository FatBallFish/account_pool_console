package monitor

import (
	"context"
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/actuator"
	"github.com/FatBallFish/account_pool_console/backend/internal/control"
	"github.com/FatBallFish/account_pool_console/backend/internal/decision"
	"github.com/FatBallFish/account_pool_console/backend/internal/domain"
	"github.com/FatBallFish/account_pool_console/backend/internal/health"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

func TestServiceRunOnceSyncsInventoryGeneratesPlanAndAppliesDryRun(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store, err := storage.NewFileStore(t.TempDir() + "/state.json")
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	site, err := store.CreateSite(ctx, domain.Site{
		Name:       "Local",
		BaseURL:    "http://sub2api.local",
		AdminToken: "admin-token",
		Role:       "local",
		Status:     "active",
	})
	if err != nil {
		t.Fatalf("CreateSite returned error: %v", err)
	}
	source := &recordingInventorySource{
		snapshot: domain.AssetSnapshot{
			Accounts: []domain.AccountAsset{
				{RemoteID: 10, Name: "unstable", Platform: "openai", Status: "active", Schedulable: true, Priority: 10, GroupIDs: []int64{1}},
			},
			Groups: []domain.GroupAsset{
				{RemoteID: 1, Name: "OpenAI", Platform: "openai", RateMultiplier: 1, Status: "active"},
			},
		},
	}
	signals := &fixedPassiveSignalSource{
		signals: map[int64]health.Signals{
			10: {SuccessCount: 1, ErrorCount: 19},
		},
	}
	target := &recordingTarget{}

	service := NewService(Config{
		Store: store,
		InventorySourceFactory: func(domain.Site) InventorySource {
			return source
		},
		PassiveSignalSourceFactory: func(domain.Site) PassiveSignalSource {
			return signals
		},
		ActuatorTargetFactory: func(domain.Site) actuator.Target {
			return target
		},
		Now: func() time.Time {
			return time.Date(2026, 6, 26, 12, 0, 0, 0, time.UTC)
		},
	})

	summary, err := service.RunOnce(ctx, RunRequest{
		SiteID:        site.ID,
		ApplyMode:     actuator.ModeDryRun,
		SyncInventory: true,
	})
	if err != nil {
		t.Fatalf("RunOnce returned error: %v", err)
	}
	if summary.PlanID == "" {
		t.Fatalf("summary = %+v, want persisted decision plan", summary)
	}
	if summary.ActionCount == 0 {
		t.Fatalf("summary = %+v, want at least one action from passive failures", summary)
	}
	if summary.ActuatorRunID == "" || summary.AppliedActionCount != 0 {
		t.Fatalf("summary = %+v, want dry-run actuator preview without applied actions", summary)
	}
	if source.calls != 1 {
		t.Fatalf("inventory source calls = %d, want 1", source.calls)
	}
	if target.priorityUpdates != 0 {
		t.Fatalf("priority updates = %d, want 0 in dry-run mode", target.priorityUpdates)
	}

	events, err := store.ListEvents(ctx, site.ID, 10)
	if err != nil {
		t.Fatalf("ListEvents returned error: %v", err)
	}
	found := false
	for _, event := range events {
		if event.EventType == "monitor_cycle_completed" && event.Payload["plan_id"] == summary.PlanID {
			if event.Title != "监控周期完成" {
				t.Fatalf("monitor event title = %q, want Chinese title", event.Title)
			}
			if event.Message != "已生成 1 个调度动作" {
				t.Fatalf("monitor event message = %q, want Chinese message", event.Message)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("events = %+v, want monitor_cycle_completed event", events)
	}
}

func TestServiceControlManagedFailedProbeCreatesTempUnschedulableAction(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store, site := newMonitorControlFixture(t, ctx)
	saveMonitorControlPolicy(t, ctx, store, site.ID)
	saveMonitorControlAccount(t, ctx, store, site.ID, storage.AccountControlStateRecord{
		MonitorEnabled:      true,
		Managed:             true,
		ControlState:        control.ControlStateSuspect,
		ConsecutiveFailures: 2,
	})
	saveMonitorProbeRun(t, ctx, store, site.ID, "failed")

	summary, err := newMonitorControlService(store).RunOnce(ctx, RunRequest{SiteID: site.ID})
	if err != nil {
		t.Fatalf("RunOnce returned error: %v", err)
	}
	if summary.ActionCount != 1 {
		t.Fatalf("summary action count = %d, want 1", summary.ActionCount)
	}
	plan, ok, err := store.GetDecisionPlan(ctx, summary.PlanID)
	if err != nil || !ok {
		t.Fatalf("GetDecisionPlan ok=%v err=%v", ok, err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].ActionType != decision.ActionTempUnschedulable {
		t.Fatalf("plan actions = %+v, want temp unschedulable action", plan.Actions)
	}
	state, ok, err := store.GetAccountControlState(ctx, site.ID, 101)
	if err != nil || !ok {
		t.Fatalf("GetAccountControlState ok=%v err=%v", ok, err)
	}
	if state.ControlState != control.ControlStateTempUnschedulable || state.ConsecutiveFailures != 3 || state.EjectedUntil == nil {
		t.Fatalf("unexpected control state after failed probe: %+v", state)
	}
}

func TestServiceControlUnmanagedFailedProbeRecordsStateWithoutAction(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store, site := newMonitorControlFixture(t, ctx)
	saveMonitorControlPolicy(t, ctx, store, site.ID)
	saveMonitorControlAccount(t, ctx, store, site.ID, storage.AccountControlStateRecord{
		MonitorEnabled: true,
		Managed:        false,
		ControlState:   control.ControlStateObserving,
	})
	saveMonitorProbeRun(t, ctx, store, site.ID, "failed")

	summary, err := newMonitorControlService(store).RunOnce(ctx, RunRequest{SiteID: site.ID})
	if err != nil {
		t.Fatalf("RunOnce returned error: %v", err)
	}
	if summary.ActionCount != 0 {
		t.Fatalf("summary action count = %d, want suggestion-only without actuator action", summary.ActionCount)
	}
	state, ok, err := store.GetAccountControlState(ctx, site.ID, 101)
	if err != nil || !ok {
		t.Fatalf("GetAccountControlState ok=%v err=%v", ok, err)
	}
	if state.ControlState != control.ControlStateObserving || state.ConsecutiveFailures != 1 {
		t.Fatalf("unexpected observing state after failed probe: %+v", state)
	}
}

func TestServiceControlRecoveringPassedProbeCreatesRecoverAction(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store, site := newMonitorControlFixture(t, ctx)
	saveMonitorControlPolicy(t, ctx, store, site.ID)
	saveMonitorControlAccount(t, ctx, store, site.ID, storage.AccountControlStateRecord{
		MonitorEnabled:       true,
		Managed:              true,
		ControlState:         control.ControlStateRecovering,
		ConsecutiveSuccesses: 2,
		ConsecutiveFailures:  4,
	})
	saveMonitorProbeRun(t, ctx, store, site.ID, "passed")

	summary, err := newMonitorControlService(store).RunOnce(ctx, RunRequest{SiteID: site.ID})
	if err != nil {
		t.Fatalf("RunOnce returned error: %v", err)
	}
	plan, ok, err := store.GetDecisionPlan(ctx, summary.PlanID)
	if err != nil || !ok {
		t.Fatalf("GetDecisionPlan ok=%v err=%v", ok, err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].ActionType != decision.ActionRecover {
		t.Fatalf("plan actions = %+v, want recover action", plan.Actions)
	}
	state, ok, err := store.GetAccountControlState(ctx, site.ID, 101)
	if err != nil || !ok {
		t.Fatalf("GetAccountControlState ok=%v err=%v", ok, err)
	}
	if state.ControlState != control.ControlStateManagedHealthy || state.ConsecutiveSuccesses != 3 || state.ConsecutiveFailures != 0 {
		t.Fatalf("unexpected recovered state: %+v", state)
	}
}

func TestServiceExpiredTempUnschedulableStartsRecoveryBeforeCountingSuccess(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store, site := newMonitorControlFixture(t, ctx)
	saveMonitorControlPolicy(t, ctx, store, site.ID)
	ejectedUntil := time.Date(2026, 7, 4, 9, 59, 0, 0, time.UTC)
	saveMonitorControlAccount(t, ctx, store, site.ID, storage.AccountControlStateRecord{
		MonitorEnabled:       true,
		Managed:              true,
		ControlState:         control.ControlStateTempUnschedulable,
		ConsecutiveFailures:  3,
		ConsecutiveSuccesses: 0,
		EjectedUntil:         &ejectedUntil,
	})
	saveMonitorProbeRun(t, ctx, store, site.ID, "passed")

	summary, err := newMonitorControlService(store).RunOnce(ctx, RunRequest{SiteID: site.ID})
	if err != nil {
		t.Fatalf("RunOnce returned error: %v", err)
	}
	if summary.ActionCount != 0 {
		t.Fatalf("summary action count = %d, want no recover action before threshold", summary.ActionCount)
	}
	state, ok, err := store.GetAccountControlState(ctx, site.ID, 101)
	if err != nil || !ok {
		t.Fatalf("GetAccountControlState ok=%v err=%v", ok, err)
	}
	if state.ControlState != control.ControlStateRecovering || state.ConsecutiveSuccesses != 1 || state.ConsecutiveFailures != 0 {
		t.Fatalf("unexpected recovering state: %+v", state)
	}
}

func TestServiceControlMonitorDisabledSkipsProbeSignalMutation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store, site := newMonitorControlFixture(t, ctx)
	saveMonitorControlPolicy(t, ctx, store, site.ID)
	saveMonitorControlAccount(t, ctx, store, site.ID, storage.AccountControlStateRecord{
		MonitorEnabled:      false,
		Managed:             true,
		ControlState:        control.ControlStateUnmanaged,
		ConsecutiveFailures: 2,
	})
	saveMonitorProbeRun(t, ctx, store, site.ID, "failed")

	summary, err := newMonitorControlService(store).RunOnce(ctx, RunRequest{SiteID: site.ID})
	if err != nil {
		t.Fatalf("RunOnce returned error: %v", err)
	}
	if summary.ActionCount != 0 {
		t.Fatalf("summary action count = %d, want monitor-disabled account skipped", summary.ActionCount)
	}
	state, ok, err := store.GetAccountControlState(ctx, site.ID, 101)
	if err != nil || !ok {
		t.Fatalf("GetAccountControlState ok=%v err=%v", ok, err)
	}
	if state.ConsecutiveFailures != 2 || state.ControlState != control.ControlStateUnmanaged {
		t.Fatalf("monitor disabled state mutated unexpectedly: %+v", state)
	}
}

func TestServiceControlDoesNotProcessSameProbeRunTwice(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store, site := newMonitorControlFixture(t, ctx)
	saveMonitorControlPolicy(t, ctx, store, site.ID)
	saveMonitorControlAccount(t, ctx, store, site.ID, storage.AccountControlStateRecord{
		MonitorEnabled: true,
		Managed:        true,
		ControlState:   control.ControlStateManagedHealthy,
	})
	saveMonitorProbeRun(t, ctx, store, site.ID, "failed")

	service := newMonitorControlService(store)
	if _, err := service.RunOnce(ctx, RunRequest{SiteID: site.ID}); err != nil {
		t.Fatalf("first RunOnce returned error: %v", err)
	}
	if _, err := service.RunOnce(ctx, RunRequest{SiteID: site.ID}); err != nil {
		t.Fatalf("second RunOnce returned error: %v", err)
	}
	state, ok, err := store.GetAccountControlState(ctx, site.ID, 101)
	if err != nil || !ok {
		t.Fatalf("GetAccountControlState ok=%v err=%v", ok, err)
	}
	if state.ConsecutiveFailures != 1 || state.ControlState != control.ControlStateSuspect {
		t.Fatalf("same probe run was processed twice: %+v", state)
	}
}

func newMonitorControlFixture(t *testing.T, ctx context.Context) (*storage.FileStore, domain.Site) {
	t.Helper()
	store, err := storage.NewFileStore(t.TempDir() + "/state.json")
	if err != nil {
		t.Fatalf("NewFileStore returned error: %v", err)
	}
	site, err := store.CreateSite(ctx, domain.Site{
		Name:       "Local",
		BaseURL:    "http://sub2api.local",
		AdminToken: "admin-token",
		Role:       "local",
		Status:     "active",
	})
	if err != nil {
		t.Fatalf("CreateSite returned error: %v", err)
	}
	if err := store.SaveInventory(ctx, site.ID, domain.Inventory{
		Accounts: []domain.AccountMirror{{
			RemoteID:    101,
			Name:        "openai-a",
			Platform:    "openai",
			Schedulable: true,
			Priority:    20,
		}},
	}); err != nil {
		t.Fatalf("SaveInventory returned error: %v", err)
	}
	return store, site
}

func newMonitorControlService(store *storage.FileStore) *Service {
	return NewService(Config{
		Store: store,
		Now: func() time.Time {
			return time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)
		},
	})
}

func saveMonitorControlPolicy(t *testing.T, ctx context.Context, store *storage.FileStore, siteID string) {
	t.Helper()
	if _, err := store.SaveMonitoringPolicy(ctx, storage.MonitoringPolicyRecord{
		SiteID:               siteID,
		Name:                 "Control",
		Scope:                "global",
		MinSuccessModelCount: 1,
		LatencyThresholdMS:   10000,
		Probe: storage.ProbePolicy{
			MaxModelsPerRound: 1,
			TimeoutMS:         15000,
		},
		FailureConditions: storage.FailureConditionsPolicy{ProbeConsecutiveFailures: 3},
		FailureAction:     storage.FailureActionPolicy{Type: decision.ActionTempUnschedulable, DurationSeconds: 600},
		RecoveryConditions: storage.RecoveryConditionsPolicy{
			SuccessThreshold: 3,
			MaxLatencyMS:     10000,
		},
	}); err != nil {
		t.Fatalf("SaveMonitoringPolicy returned error: %v", err)
	}
}

func saveMonitorControlAccount(t *testing.T, ctx context.Context, store *storage.FileStore, siteID string, record storage.AccountControlStateRecord) {
	t.Helper()
	record.SiteID = siteID
	record.AccountID = 101
	if _, err := store.SaveAccountControlState(ctx, record); err != nil {
		t.Fatalf("SaveAccountControlState returned error: %v", err)
	}
}

func saveMonitorProbeRun(t *testing.T, ctx context.Context, store *storage.FileStore, siteID string, status string) {
	t.Helper()
	resultStatus := "failed"
	successCount := 0
	failureCount := 1
	if status == "passed" {
		resultStatus = "success"
		successCount = 1
		failureCount = 0
	}
	if _, err := store.SaveProbeRun(ctx, storage.ProbeRunRecord{
		SiteID:               siteID,
		AccountID:            101,
		Status:               status,
		SuccessCount:         successCount,
		FailureCount:         failureCount,
		RequiredSuccessCount: 1,
		LatencyThresholdMS:   10000,
		Results: []storage.ProbeRunResultRecord{{
			Model:     "gpt-a",
			Status:    resultStatus,
			LatencyMS: 100,
		}},
		StartedAt:  time.Date(2026, 7, 4, 9, 59, 0, 0, time.UTC),
		FinishedAt: time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("SaveProbeRun returned error: %v", err)
	}
}

type recordingInventorySource struct {
	calls    int
	snapshot domain.AssetSnapshot
}

func (s *recordingInventorySource) FetchAssetSnapshot(context.Context) (domain.AssetSnapshot, error) {
	s.calls++
	return s.snapshot, nil
}

type fixedPassiveSignalSource struct {
	signals map[int64]health.Signals
}

func (s *fixedPassiveSignalSource) FetchPassiveSignals(context.Context, health.PassiveSignalQuery) (map[int64]health.Signals, error) {
	return s.signals, nil
}

type recordingTarget struct {
	priorityUpdates int
}

func (t *recordingTarget) UpdateAccountPriority(context.Context, int64, int) error {
	t.priorityUpdates++
	return nil
}

func (t *recordingTarget) RecoverAccountState(context.Context, int64) error {
	return nil
}

func (t *recordingTarget) UpdateAccountCredentials(context.Context, int64, map[string]any) error {
	return nil
}

func (t *recordingTarget) UpdateAccountSchedulingState(_ context.Context, accountID int64, state actuator.SchedulingState) error {
	if state.Priority != nil {
		t.priorityUpdates++
	}
	return nil
}
