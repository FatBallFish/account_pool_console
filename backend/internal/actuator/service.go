package actuator

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/FatBallFish/account_pool_console/backend/internal/control"
	"github.com/FatBallFish/account_pool_console/backend/internal/storage"
)

const (
	ModeDryRun = "dry_run"
	ModeCanary = "canary"
	ModeAuto   = "auto"

	StatusPreviewed  = "previewed"
	StatusApplied    = "applied"
	StatusFailed     = "failed"
	StatusRolledBack = "rolled_back"
	StatusRestored   = "restored"
)

type Target interface {
	UpdateAccountPriority(ctx context.Context, accountID int64, priority int) error
	UpdateAccountSchedulingState(ctx context.Context, accountID int64, state SchedulingState) error
	RecoverAccountState(ctx context.Context, accountID int64) error
	UpdateAccountCredentials(ctx context.Context, accountID int64, credentials map[string]any) error
}

type SnapshotTarget interface {
	CurrentAccountSnapshot(ctx context.Context, accountID int64) (storage.ActuatorAccountSnapshot, bool, error)
}

type SchedulingState struct {
	Priority    *int
	Status      *string
	Schedulable *bool
}

type RunStore interface {
	SaveActuatorRun(ctx context.Context, run storage.ActuatorRunRecord) (storage.ActuatorRunRecord, error)
	GetActuatorRun(ctx context.Context, runID string) (storage.ActuatorRunRecord, bool, error)
	GetActuatorRunByKey(ctx context.Context, siteID string, key string) (storage.ActuatorRunRecord, bool, error)
	SaveRestoreSchedule(ctx context.Context, schedule storage.RestoreScheduleRecord) (storage.RestoreScheduleRecord, error)
	ListDueRestoreSchedules(ctx context.Context, siteID string, now time.Time, limit int) ([]storage.RestoreScheduleRecord, error)
	MarkRestoreScheduleStatus(ctx context.Context, scheduleID string, status string, message string) error
}

type ControlStateStore interface {
	GetAccountControlState(ctx context.Context, siteID string, accountID int64) (storage.AccountControlStateRecord, bool, error)
}

type EventStore interface {
	SaveEvent(ctx context.Context, event storage.EventRecord) (storage.SaveEventResult, error)
}

type Service struct {
	target Target
	store  RunStore
}

func NewService(target Target, store RunStore) *Service {
	return &Service{target: target, store: store}
}

type ApplyRequest struct {
	SiteID         string
	Plan           storage.DecisionPlanRecord
	Mode           string
	IdempotencyKey string
	Now            time.Time
}

type RollbackRequest struct {
	SiteID string
	RunID  string
}

type RestoreRequest struct {
	SiteID string
	Now    time.Time
	Limit  int
}

func (s *Service) Apply(ctx context.Context, req ApplyRequest) (storage.ActuatorRunRecord, error) {
	if s == nil || s.store == nil {
		return storage.ActuatorRunRecord{}, fmt.Errorf("actuator store is required")
	}
	if req.SiteID == "" {
		return storage.ActuatorRunRecord{}, fmt.Errorf("site ID is required")
	}
	if req.Plan.ID == "" {
		return storage.ActuatorRunRecord{}, fmt.Errorf("plan ID is required")
	}
	mode := req.Mode
	if mode == "" {
		mode = ModeDryRun
	}
	if req.IdempotencyKey != "" {
		if existing, ok, err := s.store.GetActuatorRunByKey(ctx, req.SiteID, req.IdempotencyKey); err != nil {
			return storage.ActuatorRunRecord{}, err
		} else if ok {
			return existing, nil
		}
	}

	actions := req.Plan.Actions
	if mode == ModeCanary && len(actions) > 1 {
		actions = actions[:1]
	}
	run := storage.ActuatorRunRecord{
		SiteID:         req.SiteID,
		PlanID:         req.Plan.ID,
		Mode:           mode,
		IdempotencyKey: req.IdempotencyKey,
		CreatedAt:      requestTime(req.Now),
		Results:        make([]storage.ActuatorActionResult, 0, len(actions)),
	}
	switch mode {
	case ModeDryRun:
		run.Status = StatusPreviewed
	case ModeCanary, ModeAuto:
		run.Status = StatusApplied
	default:
		return storage.ActuatorRunRecord{}, fmt.Errorf("unsupported actuator mode")
	}

	for _, action := range actions {
		result := storage.ActuatorActionResult{
			AccountID:  action.AccountID,
			ActionType: action.ActionType,
			Before:     beforeSnapshot(action),
			After:      afterSnapshot(action),
			Applied:    mode != ModeDryRun,
		}
		if mode != ModeDryRun {
			if ok, err := s.canApplyAutomaticAction(ctx, req.SiteID, action); err != nil {
				result.Applied = false
				result.Error = err.Error()
				run.Status = StatusFailed
			} else if !ok {
				result.Applied = false
				result.Error = "automatic action skipped: account is not managed"
				run.Status = StatusFailed
				_ = s.saveSkippedUnmanagedEvent(ctx, req.SiteID, action)
			} else if s.target == nil {
				result.Error = "actuator target is not configured"
				run.Status = StatusFailed
			} else if action.ActionType == "recover" {
				if err := s.target.RecoverAccountState(ctx, action.AccountID); err != nil {
					result.Error = err.Error()
					run.Status = StatusFailed
				}
			} else if state, ok := schedulingStateForAction(action); ok {
				if err := s.target.UpdateAccountSchedulingState(ctx, action.AccountID, state); err != nil {
					result.Error = err.Error()
					run.Status = StatusFailed
				}
			} else if err := s.target.UpdateAccountPriority(ctx, action.AccountID, action.TargetPriority); err != nil {
				result.Error = err.Error()
				run.Status = StatusFailed
			}
		}
		run.Results = append(run.Results, result)
	}
	if run.Status == StatusFailed {
		run.ErrorMessage = "one or more actions failed"
	}
	savedRun, err := s.store.SaveActuatorRun(ctx, run)
	if err != nil {
		return storage.ActuatorRunRecord{}, err
	}
	if savedRun.Status != StatusFailed {
		for _, action := range actions {
			if action.ActionType != "temp_unschedulable" || action.TTLSeconds <= 0 || mode == ModeDryRun {
				continue
			}
			restoreStatus := statusActive()
			restoreSchedulable := boolPtr(true)
			if _, err := s.store.SaveRestoreSchedule(ctx, storage.RestoreScheduleRecord{
				SiteID:             req.SiteID,
				RunID:              savedRun.ID,
				AccountID:          action.AccountID,
				RestorePriority:    action.CurrentPriority,
				RestoreStatus:      restoreStatus,
				RestoreSchedulable: restoreSchedulable,
				RestoreAt:          requestTime(req.Now).Add(time.Duration(action.TTLSeconds) * time.Second),
				Status:             storage.RestoreStatusPending,
			}); err != nil {
				return storage.ActuatorRunRecord{}, err
			}
		}
	}
	return savedRun, nil
}

func (s *Service) canApplyAutomaticAction(ctx context.Context, siteID string, action storage.DecisionActionRecord) (bool, error) {
	store, ok := s.store.(ControlStateStore)
	if !ok {
		return true, nil
	}
	state, found, err := store.GetAccountControlState(ctx, siteID, action.AccountID)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	return control.CanApplyAutomaticAction(state), nil
}

func (s *Service) saveSkippedUnmanagedEvent(ctx context.Context, siteID string, action storage.DecisionActionRecord) error {
	store, ok := s.store.(EventStore)
	if !ok {
		return nil
	}
	_, err := store.SaveEvent(ctx, storage.EventRecord{
		SiteID:    siteID,
		AccountID: action.AccountID,
		Level:     "warning",
		EventType: "actuator_action_skipped_unmanaged",
		Title:     "自动动作因未托管被跳过",
		Message:   "账号未开启托管或处于手动暂停状态，执行器未回写",
		Payload: map[string]any{
			"action_type": action.ActionType,
		},
		CreatedAt: time.Now(),
	})
	return err
}

func (s *Service) Rollback(ctx context.Context, req RollbackRequest) (storage.ActuatorRunRecord, error) {
	if s == nil || s.store == nil {
		return storage.ActuatorRunRecord{}, fmt.Errorf("actuator store is required")
	}
	if s.target == nil {
		return storage.ActuatorRunRecord{}, fmt.Errorf("actuator target is not configured")
	}
	if req.SiteID == "" {
		return storage.ActuatorRunRecord{}, fmt.Errorf("site ID is required")
	}
	if req.RunID == "" {
		return storage.ActuatorRunRecord{}, fmt.Errorf("run ID is required")
	}
	original, ok, err := s.store.GetActuatorRun(ctx, req.RunID)
	if err != nil {
		return storage.ActuatorRunRecord{}, err
	}
	if !ok || original.SiteID != req.SiteID {
		return storage.ActuatorRunRecord{}, fmt.Errorf("actuator run not found")
	}
	run := storage.ActuatorRunRecord{
		SiteID:    req.SiteID,
		PlanID:    original.PlanID,
		Mode:      "rollback",
		Status:    StatusRolledBack,
		CreatedAt: time.Now(),
		Results:   make([]storage.ActuatorActionResult, 0, len(original.Results)),
	}
	for _, originalResult := range original.Results {
		if !originalResult.Applied {
			continue
		}
		if originalResult.ActionType == "recover" {
			continue
		}
		result := storage.ActuatorActionResult{
			AccountID:  originalResult.AccountID,
			ActionType: originalResult.ActionType,
			Before:     originalResult.After,
			After:      originalResult.Before,
			Applied:    true,
		}
		if ok, err := s.rollbackStateStillMatches(ctx, originalResult); err != nil {
			result.Error = err.Error()
			run.Status = StatusFailed
			run.Results = append(run.Results, result)
			continue
		} else if !ok {
			result.Error = "current account state differs from applied snapshot; rollback skipped to avoid overwriting external changes"
			run.Status = StatusFailed
			run.Results = append(run.Results, result)
			continue
		}
		if state, ok := snapshotToSchedulingState(originalResult.Before); ok {
			if err := s.target.UpdateAccountSchedulingState(ctx, originalResult.AccountID, state); err != nil {
				result.Error = err.Error()
				run.Status = StatusFailed
			}
		} else if err := s.target.UpdateAccountPriority(ctx, originalResult.AccountID, originalResult.Before.Priority); err != nil {
			result.Error = err.Error()
			run.Status = StatusFailed
		}
		run.Results = append(run.Results, result)
	}
	if run.Status == StatusFailed {
		run.ErrorMessage = "one or more rollback actions failed"
	}
	return s.store.SaveActuatorRun(ctx, run)
}

func (s *Service) rollbackStateStillMatches(ctx context.Context, originalResult storage.ActuatorActionResult) (bool, error) {
	target, ok := s.target.(SnapshotTarget)
	if !ok {
		return true, nil
	}
	current, found, err := target.CurrentAccountSnapshot(ctx, originalResult.AccountID)
	if err != nil {
		return false, err
	}
	if !found {
		return true, nil
	}
	return snapshotsEqual(current, originalResult.After), nil
}

func (s *Service) ProcessDueRestores(ctx context.Context, req RestoreRequest) (storage.ActuatorRunRecord, error) {
	if s == nil || s.store == nil {
		return storage.ActuatorRunRecord{}, fmt.Errorf("actuator store is required")
	}
	if s.target == nil {
		return storage.ActuatorRunRecord{}, fmt.Errorf("actuator target is not configured")
	}
	if req.SiteID == "" {
		return storage.ActuatorRunRecord{}, fmt.Errorf("site ID is required")
	}
	now := requestTime(req.Now)
	limit := req.Limit
	if limit <= 0 {
		limit = 50
	}
	due, err := s.store.ListDueRestoreSchedules(ctx, req.SiteID, now, limit)
	if err != nil {
		return storage.ActuatorRunRecord{}, err
	}
	run := storage.ActuatorRunRecord{
		SiteID:    req.SiteID,
		Mode:      "restore",
		Status:    StatusRestored,
		CreatedAt: now,
		Results:   make([]storage.ActuatorActionResult, 0, len(due)),
	}
	for _, schedule := range due {
		result := storage.ActuatorActionResult{
			AccountID:  schedule.AccountID,
			ActionType: "restore_priority",
			Before:     storage.ActuatorAccountSnapshot{},
			After:      storage.ActuatorAccountSnapshot{Priority: schedule.RestorePriority, Status: schedule.RestoreStatus, Schedulable: schedule.RestoreSchedulable},
			Applied:    true,
		}
		state := SchedulingState{Priority: &schedule.RestorePriority, Status: schedule.RestoreStatus, Schedulable: schedule.RestoreSchedulable}
		if err := s.target.UpdateAccountSchedulingState(ctx, schedule.AccountID, state); err != nil {
			result.Error = err.Error()
			run.Status = StatusFailed
			_ = s.store.MarkRestoreScheduleStatus(ctx, schedule.ID, storage.RestoreStatusFailed, err.Error())
		} else {
			_ = s.store.MarkRestoreScheduleStatus(ctx, schedule.ID, storage.RestoreStatusRestored, "restored")
		}
		run.Results = append(run.Results, result)
	}
	if run.Status == StatusFailed {
		run.ErrorMessage = "one or more restore actions failed"
	}
	return s.store.SaveActuatorRun(ctx, run)
}

func beforeSnapshot(action storage.DecisionActionRecord) storage.ActuatorAccountSnapshot {
	active := "active"
	schedulable := true
	return storage.ActuatorAccountSnapshot{
		Priority:    action.CurrentPriority,
		Status:      &active,
		Schedulable: &schedulable,
	}
}

func afterSnapshot(action storage.DecisionActionRecord) storage.ActuatorAccountSnapshot {
	snapshot := storage.ActuatorAccountSnapshot{Priority: action.TargetPriority}
	switch action.ActionType {
	case "temp_unschedulable":
		active := "active"
		schedulable := false
		snapshot.Status = &active
		snapshot.Schedulable = &schedulable
	case "disable":
		disabled := "disabled"
		schedulable := false
		snapshot.Status = &disabled
		snapshot.Schedulable = &schedulable
	default:
		active := "active"
		schedulable := true
		snapshot.Status = &active
		snapshot.Schedulable = &schedulable
	}
	return snapshot
}

func schedulingStateForAction(action storage.DecisionActionRecord) (SchedulingState, bool) {
	switch action.ActionType {
	case "temp_unschedulable":
		active := "active"
		schedulable := false
		return SchedulingState{Priority: &action.TargetPriority, Status: &active, Schedulable: &schedulable}, true
	case "disable":
		disabled := "disabled"
		schedulable := false
		return SchedulingState{Priority: &action.TargetPriority, Status: &disabled, Schedulable: &schedulable}, true
	default:
		return SchedulingState{}, false
	}
}

func snapshotToSchedulingState(snapshot storage.ActuatorAccountSnapshot) (SchedulingState, bool) {
	if snapshot.Status == nil && snapshot.Schedulable == nil {
		return SchedulingState{}, false
	}
	return SchedulingState{
		Priority:    &snapshot.Priority,
		Status:      snapshot.Status,
		Schedulable: snapshot.Schedulable,
	}, true
}

func snapshotsEqual(left, right storage.ActuatorAccountSnapshot) bool {
	return left.Priority == right.Priority &&
		stringPtrEqual(left.Status, right.Status) &&
		boolPtrEqual(left.Schedulable, right.Schedulable)
}

func stringPtrEqual(left, right *string) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func boolPtrEqual(left, right *bool) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func statusActive() *string {
	value := "active"
	return &value
}

func boolPtr(value bool) *bool {
	return &value
}

func requestTime(value time.Time) time.Time {
	if value.IsZero() {
		return time.Now()
	}
	return value
}

type MemoryRunStore struct {
	mu        sync.Mutex
	nextID    int
	runs      map[string]storage.ActuatorRunRecord
	keys      map[string]string
	schedules map[string]storage.RestoreScheduleRecord
}

func NewMemoryRunStore() *MemoryRunStore {
	return &MemoryRunStore{
		nextID:    1,
		runs:      map[string]storage.ActuatorRunRecord{},
		keys:      map[string]string{},
		schedules: map[string]storage.RestoreScheduleRecord{},
	}
}

func (s *MemoryRunStore) SaveActuatorRun(_ context.Context, run storage.ActuatorRunRecord) (storage.ActuatorRunRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run.ID == "" {
		run.ID = fmt.Sprintf("run_%d", s.nextID)
		s.nextID++
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now()
	}
	s.runs[run.ID] = run
	if run.IdempotencyKey != "" {
		s.keys[idempotencyKey(run.SiteID, run.IdempotencyKey)] = run.ID
	}
	return run, nil
}

func (s *MemoryRunStore) GetActuatorRunByKey(_ context.Context, siteID string, key string) (storage.ActuatorRunRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	runID, ok := s.keys[idempotencyKey(siteID, key)]
	if !ok {
		return storage.ActuatorRunRecord{}, false, nil
	}
	run, ok := s.runs[runID]
	return run, ok, nil
}

func (s *MemoryRunStore) GetActuatorRun(_ context.Context, runID string) (storage.ActuatorRunRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[runID]
	return run, ok, nil
}

func (s *MemoryRunStore) SaveRestoreSchedule(_ context.Context, schedule storage.RestoreScheduleRecord) (storage.RestoreScheduleRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if schedule.ID == "" {
		schedule.ID = fmt.Sprintf("restore_%d", s.nextID)
		s.nextID++
	}
	if schedule.Status == "" {
		schedule.Status = storage.RestoreStatusPending
	}
	if schedule.CreatedAt.IsZero() {
		schedule.CreatedAt = time.Now()
	}
	schedule.UpdatedAt = time.Now()
	s.schedules[schedule.ID] = schedule
	return schedule, nil
}

func (s *MemoryRunStore) ListDueRestoreSchedules(_ context.Context, siteID string, now time.Time, limit int) ([]storage.RestoreScheduleRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 {
		limit = 50
	}
	out := make([]storage.RestoreScheduleRecord, 0, limit)
	for _, schedule := range s.schedules {
		if len(out) >= limit {
			break
		}
		if siteID != "" && schedule.SiteID != siteID {
			continue
		}
		if schedule.Status != storage.RestoreStatusPending || schedule.RestoreAt.After(now) {
			continue
		}
		out = append(out, schedule)
	}
	return out, nil
}

func (s *MemoryRunStore) MarkRestoreScheduleStatus(_ context.Context, scheduleID string, status string, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	schedule, ok := s.schedules[scheduleID]
	if !ok {
		return fmt.Errorf("restore schedule not found")
	}
	schedule.Status = status
	schedule.Message = message
	schedule.UpdatedAt = time.Now()
	s.schedules[scheduleID] = schedule
	return nil
}

func idempotencyKey(siteID string, key string) string {
	return siteID + ":" + key
}
