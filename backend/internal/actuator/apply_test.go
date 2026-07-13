package actuator

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/control"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

func TestServiceDryRunDoesNotCallTargetAndReturnsDiffs(t *testing.T) {
	t.Parallel()

	target := &fakeTarget{}
	store := NewMemoryRunStore()
	plan := storage.DecisionPlanRecord{
		ID:     "plan_1",
		SiteID: "site_1",
		Mode:   "shadow",
		Actions: []storage.DecisionActionRecord{{
			AccountID:       10,
			AccountName:     "openai-01",
			ActionType:      "priority_down",
			CurrentPriority: 20,
			TargetPriority:  80,
		}},
	}

	run, err := NewService(target, store).Apply(context.Background(), ApplyRequest{
		SiteID:         "site_1",
		Plan:           plan,
		Mode:           ModeDryRun,
		IdempotencyKey: "apply-1",
	})
	if err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	if run.Mode != ModeDryRun || run.Status != StatusPreviewed || len(run.Results) != 1 {
		t.Fatalf("unexpected run: %+v", run)
	}
	if target.calls != 0 {
		t.Fatalf("target calls = %d, want 0 for dry run", target.calls)
	}
	if run.Results[0].Before.Priority != 20 || run.Results[0].After.Priority != 80 {
		t.Fatalf("unexpected diff: %+v", run.Results[0])
	}
}

func TestServiceCanaryAppliesOnlyFirstActionAndIsIdempotent(t *testing.T) {
	t.Parallel()

	target := &fakeTarget{}
	store := NewMemoryRunStore()
	plan := storage.DecisionPlanRecord{
		ID:     "plan_1",
		SiteID: "site_1",
		Actions: []storage.DecisionActionRecord{
			{AccountID: 10, AccountName: "openai-01", ActionType: "priority_down", CurrentPriority: 20, TargetPriority: 80},
			{AccountID: 11, AccountName: "openai-02", ActionType: "priority_rebalance", CurrentPriority: 50, TargetPriority: 10},
		},
	}
	svc := NewService(target, store)
	req := ApplyRequest{
		SiteID:         "site_1",
		Plan:           plan,
		Mode:           ModeCanary,
		IdempotencyKey: "apply-1",
	}

	run, err := svc.Apply(context.Background(), req)
	if err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	if run.Status != StatusApplied || len(run.Results) != 1 {
		t.Fatalf("unexpected canary run: %+v", run)
	}
	if target.calls != 1 || target.updated[10] != 80 {
		t.Fatalf("target state calls=%d updated=%+v, want one update for account 10", target.calls, target.updated)
	}

	second, err := svc.Apply(context.Background(), req)
	if err != nil {
		t.Fatalf("second Apply returned error: %v", err)
	}
	if second.ID != run.ID {
		t.Fatalf("idempotent run ID = %q, want %q", second.ID, run.ID)
	}
	if target.calls != 1 {
		t.Fatalf("target calls after duplicate = %d, want still 1", target.calls)
	}
}

func TestServiceApplySkipsAutomaticActionWhenAccountIsNotManaged(t *testing.T) {
	t.Parallel()

	target := &fakeTarget{}
	store := newControlRunStore()
	store.controls["site_1:10"] = storage.AccountControlStateRecord{
		SiteID:         "site_1",
		AccountID:      10,
		MonitorEnabled: true,
		Managed:        false,
		ControlState:   control.ControlStateObserving,
	}
	plan := storage.DecisionPlanRecord{
		ID:     "plan_1",
		SiteID: "site_1",
		Actions: []storage.DecisionActionRecord{{
			AccountID:       10,
			AccountName:     "openai-01",
			ActionType:      "temp_unschedulable",
			CurrentPriority: 20,
			TargetPriority:  90,
			TTLSeconds:      60,
		}},
	}

	run, err := NewService(target, store).Apply(context.Background(), ApplyRequest{
		SiteID: "site_1",
		Plan:   plan,
		Mode:   ModeAuto,
	})
	if err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	if run.Status != StatusFailed || len(run.Results) != 1 {
		t.Fatalf("unexpected run: %+v", run)
	}
	if run.Results[0].Applied || !strings.Contains(run.Results[0].Error, "not managed") {
		t.Fatalf("unexpected skipped result: %+v", run.Results[0])
	}
	if target.calls != 0 {
		t.Fatalf("target calls = %d, want unmanaged action skipped", target.calls)
	}
	if len(store.events) != 1 || store.events[0].EventType != "actuator_action_skipped_unmanaged" {
		t.Fatalf("events = %+v, want skipped unmanaged event", store.events)
	}
}

func TestServiceApplyAllowsAutomaticActionWhenAccountIsManaged(t *testing.T) {
	t.Parallel()

	target := &fakeTarget{}
	store := newControlRunStore()
	store.controls["site_1:10"] = storage.AccountControlStateRecord{
		SiteID:         "site_1",
		AccountID:      10,
		MonitorEnabled: true,
		Managed:        true,
		ControlState:   control.ControlStateTempUnschedulable,
	}
	plan := storage.DecisionPlanRecord{
		ID:     "plan_1",
		SiteID: "site_1",
		Actions: []storage.DecisionActionRecord{{
			AccountID:       10,
			AccountName:     "openai-01",
			ActionType:      "temp_unschedulable",
			CurrentPriority: 20,
			TargetPriority:  90,
			TTLSeconds:      60,
		}},
	}

	run, err := NewService(target, store).Apply(context.Background(), ApplyRequest{
		SiteID: "site_1",
		Plan:   plan,
		Mode:   ModeAuto,
	})
	if err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	if run.Status != StatusApplied || len(run.Results) != 1 || !run.Results[0].Applied {
		t.Fatalf("unexpected run: %+v", run)
	}
	if target.calls != 1 {
		t.Fatalf("target calls = %d, want managed action applied", target.calls)
	}
}

func TestServiceRollbackRestoresBeforePriority(t *testing.T) {
	t.Parallel()

	target := &fakeTarget{}
	store := NewMemoryRunStore()
	applied := storage.ActuatorRunRecord{
		ID:     "run_1",
		SiteID: "site_1",
		PlanID: "plan_1",
		Mode:   ModeCanary,
		Status: StatusApplied,
		Results: []storage.ActuatorActionResult{{
			AccountID:  10,
			ActionType: "priority_down",
			Before:     storage.ActuatorAccountSnapshot{Priority: 20},
			After:      storage.ActuatorAccountSnapshot{Priority: 80},
			Applied:    true,
		}},
	}
	if _, err := store.SaveActuatorRun(context.Background(), applied); err != nil {
		t.Fatalf("SaveActuatorRun returned error: %v", err)
	}

	rollback, err := NewService(target, store).Rollback(context.Background(), RollbackRequest{
		SiteID: "site_1",
		RunID:  "run_1",
	})
	if err != nil {
		t.Fatalf("Rollback returned error: %v", err)
	}
	if rollback.Status != StatusRolledBack || len(rollback.Results) != 1 {
		t.Fatalf("unexpected rollback run: %+v", rollback)
	}
	if target.calls != 1 || target.updated[10] != 20 {
		t.Fatalf("target state calls=%d updated=%+v, want restore account 10 to priority 20", target.calls, target.updated)
	}
	if !rollback.Results[0].Applied || rollback.Results[0].Before.Priority != 80 || rollback.Results[0].After.Priority != 20 {
		t.Fatalf("unexpected rollback diff: %+v", rollback.Results[0])
	}
}

func TestServiceRollbackFailsWhenCurrentStateDiffersFromAppliedSnapshot(t *testing.T) {
	t.Parallel()

	target := &fakeTarget{snapshots: map[int64]storage.ActuatorAccountSnapshot{
		10: {Priority: 70},
	}}
	store := NewMemoryRunStore()
	applied := storage.ActuatorRunRecord{
		ID:     "run_1",
		SiteID: "site_1",
		PlanID: "plan_1",
		Mode:   ModeCanary,
		Status: StatusApplied,
		Results: []storage.ActuatorActionResult{{
			AccountID:  10,
			ActionType: "priority_down",
			Before:     storage.ActuatorAccountSnapshot{Priority: 20},
			After:      storage.ActuatorAccountSnapshot{Priority: 80},
			Applied:    true,
		}},
	}
	if _, err := store.SaveActuatorRun(context.Background(), applied); err != nil {
		t.Fatalf("SaveActuatorRun returned error: %v", err)
	}

	rollback, err := NewService(target, store).Rollback(context.Background(), RollbackRequest{
		SiteID: "site_1",
		RunID:  "run_1",
	})
	if err != nil {
		t.Fatalf("Rollback returned error: %v", err)
	}
	if rollback.Status != StatusFailed || len(rollback.Results) != 1 {
		t.Fatalf("unexpected rollback run: %+v", rollback)
	}
	if target.calls != 0 || target.updated[10] != 0 {
		t.Fatalf("target calls=%d updated=%+v, want no overwrite on conflict", target.calls, target.updated)
	}
	if rollback.Results[0].Error == "" {
		t.Fatalf("rollback result missing conflict error: %+v", rollback.Results[0])
	}
}

func TestServiceApplyRecoverActionClearsAccountState(t *testing.T) {
	t.Parallel()

	target := &fakeTarget{}
	store := NewMemoryRunStore()
	plan := storage.DecisionPlanRecord{
		ID:     "plan_1",
		SiteID: "site_1",
		Actions: []storage.DecisionActionRecord{{
			AccountID:       10,
			AccountName:     "openai-01",
			ActionType:      "recover",
			CurrentPriority: 80,
			TargetPriority:  20,
		}},
	}

	run, err := NewService(target, store).Apply(context.Background(), ApplyRequest{
		SiteID: "site_1",
		Plan:   plan,
		Mode:   ModeAuto,
	})
	if err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	if run.Status != StatusApplied || len(run.Results) != 1 {
		t.Fatalf("unexpected run: %+v", run)
	}
	if target.calls != 0 {
		t.Fatalf("priority calls = %d, want recover action to avoid priority update", target.calls)
	}
	if len(target.recovered) != 1 || target.recovered[0] != 10 {
		t.Fatalf("recovered accounts = %+v, want account 10", target.recovered)
	}
	if !run.Results[0].Applied || run.Results[0].ActionType != "recover" {
		t.Fatalf("unexpected recover result: %+v", run.Results[0])
	}
}

func TestServiceRollbackDoesNotReplayRecoverActions(t *testing.T) {
	t.Parallel()

	target := &fakeTarget{}
	store := NewMemoryRunStore()
	applied := storage.ActuatorRunRecord{
		ID:     "run_1",
		SiteID: "site_1",
		PlanID: "plan_1",
		Mode:   ModeAuto,
		Status: StatusApplied,
		Results: []storage.ActuatorActionResult{{
			AccountID:  10,
			ActionType: "recover",
			Before:     storage.ActuatorAccountSnapshot{Priority: 80},
			After:      storage.ActuatorAccountSnapshot{Priority: 20},
			Applied:    true,
		}},
	}
	if _, err := store.SaveActuatorRun(context.Background(), applied); err != nil {
		t.Fatalf("SaveActuatorRun returned error: %v", err)
	}

	rollback, err := NewService(target, store).Rollback(context.Background(), RollbackRequest{
		SiteID: "site_1",
		RunID:  "run_1",
	})
	if err != nil {
		t.Fatalf("Rollback returned error: %v", err)
	}
	if rollback.Status != StatusRolledBack {
		t.Fatalf("rollback status = %s, want rolled_back", rollback.Status)
	}
	if len(rollback.Results) != 0 {
		t.Fatalf("rollback results = %+v, want recover action skipped", rollback.Results)
	}
	if target.calls != 0 || len(target.recovered) != 0 {
		t.Fatalf("target calls=%d recovered=%+v, want no side effects", target.calls, target.recovered)
	}
}

func TestServiceSchedulesAndProcessesTempUnschedulableRestore(t *testing.T) {
	t.Parallel()

	target := &fakeTarget{}
	store := NewMemoryRunStore()
	plan := storage.DecisionPlanRecord{
		ID:     "plan_1",
		SiteID: "site_1",
		Actions: []storage.DecisionActionRecord{{
			AccountID:       10,
			AccountName:     "openai-01",
			ActionType:      "temp_unschedulable",
			CurrentPriority: 20,
			TargetPriority:  90,
			TTLSeconds:      60,
		}},
	}

	run, err := NewService(target, store).Apply(context.Background(), ApplyRequest{
		SiteID: "site_1",
		Plan:   plan,
		Mode:   ModeCanary,
		Now:    time.Date(2026, 6, 26, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	dueEarly, err := store.ListDueRestoreSchedules(context.Background(), "site_1", time.Date(2026, 6, 26, 12, 0, 30, 0, time.UTC), 10)
	if err != nil {
		t.Fatalf("ListDueRestoreSchedules early returned error: %v", err)
	}
	if len(dueEarly) != 0 {
		t.Fatalf("early due schedules = %+v, want none", dueEarly)
	}
	due, err := store.ListDueRestoreSchedules(context.Background(), "site_1", time.Date(2026, 6, 26, 12, 1, 0, 0, time.UTC), 10)
	if err != nil {
		t.Fatalf("ListDueRestoreSchedules returned error: %v", err)
	}
	if len(due) != 1 || due[0].RunID != run.ID || due[0].RestorePriority != 20 {
		t.Fatalf("due schedules = %+v, want restore to priority 20 for run %s", due, run.ID)
	}

	restoreRun, err := NewService(target, store).ProcessDueRestores(context.Background(), RestoreRequest{
		SiteID: "site_1",
		Now:    time.Date(2026, 6, 26, 12, 1, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("ProcessDueRestores returned error: %v", err)
	}
	if restoreRun.Status != StatusRestored || target.updated[10] != 20 {
		t.Fatalf("restore run=%+v target=%+v, want restored priority 20", restoreRun, target.updated)
	}
	due, err = store.ListDueRestoreSchedules(context.Background(), "site_1", time.Date(2026, 6, 26, 12, 2, 0, 0, time.UTC), 10)
	if err != nil {
		t.Fatalf("ListDueRestoreSchedules after restore returned error: %v", err)
	}
	if len(due) != 0 {
		t.Fatalf("due after restore = %+v, want none", due)
	}
}

func TestServiceTempUnschedulableUpdatesSchedulingStateAndRestoresIt(t *testing.T) {
	t.Parallel()

	target := &fakeTarget{}
	store := NewMemoryRunStore()
	plan := storage.DecisionPlanRecord{
		ID:     "plan_1",
		SiteID: "site_1",
		Actions: []storage.DecisionActionRecord{{
			AccountID:       10,
			AccountName:     "openai-01",
			ActionType:      "temp_unschedulable",
			CurrentPriority: 20,
			TargetPriority:  90,
			TTLSeconds:      30,
		}},
	}

	run, err := NewService(target, store).Apply(context.Background(), ApplyRequest{
		SiteID: "site_1",
		Plan:   plan,
		Mode:   ModeAuto,
		Now:    time.Date(2026, 6, 26, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	if run.Status != StatusApplied {
		t.Fatalf("run status = %s, want applied", run.Status)
	}
	if got := target.states[10]; got.Priority == nil || *got.Priority != 90 || got.Schedulable == nil || *got.Schedulable {
		t.Fatalf("target scheduling state = %+v, want priority 90 and schedulable=false", got)
	}
	if run.Results[0].Before.Schedulable == nil || !*run.Results[0].Before.Schedulable {
		t.Fatalf("before snapshot = %+v, want schedulable=true default", run.Results[0].Before)
	}
	if run.Results[0].After.Schedulable == nil || *run.Results[0].After.Schedulable {
		t.Fatalf("after snapshot = %+v, want schedulable=false", run.Results[0].After)
	}

	restoreRun, err := NewService(target, store).ProcessDueRestores(context.Background(), RestoreRequest{
		SiteID: "site_1",
		Now:    time.Date(2026, 6, 26, 12, 0, 30, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("ProcessDueRestores returned error: %v", err)
	}
	if restoreRun.Status != StatusRestored {
		t.Fatalf("restore status = %s, want restored", restoreRun.Status)
	}
	if got := target.states[10]; got.Priority == nil || *got.Priority != 20 || got.Schedulable == nil || !*got.Schedulable {
		t.Fatalf("target restored scheduling state = %+v, want priority 20 and schedulable=true", got)
	}
}

func TestServiceDisableActionUpdatesStatusAndRollbackRestoresState(t *testing.T) {
	t.Parallel()

	target := &fakeTarget{}
	store := NewMemoryRunStore()
	plan := storage.DecisionPlanRecord{
		ID:     "plan_1",
		SiteID: "site_1",
		Actions: []storage.DecisionActionRecord{{
			AccountID:       10,
			AccountName:     "openai-01",
			ActionType:      "disable",
			CurrentPriority: 20,
			TargetPriority:  20,
		}},
	}

	run, err := NewService(target, store).Apply(context.Background(), ApplyRequest{
		SiteID: "site_1",
		Plan:   plan,
		Mode:   ModeAuto,
	})
	if err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	if got := target.states[10]; got.Status == nil || *got.Status != "disabled" || got.Schedulable == nil || *got.Schedulable {
		t.Fatalf("target scheduling state = %+v, want disabled and schedulable=false", got)
	}

	rollback, err := NewService(target, store).Rollback(context.Background(), RollbackRequest{
		SiteID: "site_1",
		RunID:  run.ID,
	})
	if err != nil {
		t.Fatalf("Rollback returned error: %v", err)
	}
	if rollback.Status != StatusRolledBack {
		t.Fatalf("rollback status = %s, want rolled_back", rollback.Status)
	}
	if got := target.states[10]; got.Status == nil || *got.Status != "active" || got.Schedulable == nil || !*got.Schedulable {
		t.Fatalf("target restored state = %+v, want active and schedulable=true", got)
	}
}

type fakeTarget struct {
	calls     int
	updated   map[int64]int
	recovered []int64
	states    map[int64]SchedulingState
	snapshots map[int64]storage.ActuatorAccountSnapshot
}

func (f *fakeTarget) UpdateAccountPriority(_ context.Context, accountID int64, priority int) error {
	f.calls++
	if f.updated == nil {
		f.updated = map[int64]int{}
	}
	f.updated[accountID] = priority
	return nil
}

func (f *fakeTarget) RecoverAccountState(_ context.Context, accountID int64) error {
	f.recovered = append(f.recovered, accountID)
	return nil
}

func (f *fakeTarget) UpdateAccountCredentials(_ context.Context, accountID int64, credentials map[string]any) error {
	return nil
}

func (f *fakeTarget) UpdateAccountSchedulingState(_ context.Context, accountID int64, state SchedulingState) error {
	if f.states == nil {
		f.states = map[int64]SchedulingState{}
	}
	f.states[accountID] = state
	if state.Priority != nil {
		f.UpdateAccountPriority(context.Background(), accountID, *state.Priority)
	}
	return nil
}

func (f *fakeTarget) CurrentAccountSnapshot(_ context.Context, accountID int64) (storage.ActuatorAccountSnapshot, bool, error) {
	snapshot, ok := f.snapshots[accountID]
	return snapshot, ok, nil
}

type controlRunStore struct {
	*MemoryRunStore
	controls map[string]storage.AccountControlStateRecord
	events   []storage.EventRecord
}

func newControlRunStore() *controlRunStore {
	return &controlRunStore{
		MemoryRunStore: NewMemoryRunStore(),
		controls:       map[string]storage.AccountControlStateRecord{},
		events:         []storage.EventRecord{},
	}
}

func (s *controlRunStore) GetAccountControlState(_ context.Context, siteID string, accountID int64) (storage.AccountControlStateRecord, bool, error) {
	state, ok := s.controls[controlKey(siteID, accountID)]
	return state, ok, nil
}

func (s *controlRunStore) SaveEvent(_ context.Context, event storage.EventRecord) (storage.SaveEventResult, error) {
	s.events = append(s.events, event)
	return storage.SaveEventResult{Event: event, Created: true}, nil
}

func controlKey(siteID string, accountID int64) string {
	return siteID + ":" + strconv.FormatInt(accountID, 10)
}
