# Mikiko Pool Dispatch Control Implementation Plan

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** 将 Mikiko Pool 从“站点/上游配置工具集合”改造成“本地中转站账号智能调度平台”，支持账号托管、策略化探测、连续失败清退、连续成功恢复、监控大盘、事件审计和 SMTP 告警。

**Architecture:** 保持 `mikiko-pool/` 独立旁路控制面，不修改主 sub2api 请求热路径。新增账号控制状态机作为核心编排层：策略解析 -> 被动信号/主动探测 -> 状态流转 -> 决策动作 -> 托管账号执行器回写 -> 事件审计/告警。

**Tech Stack:** Go 1.x backend under `backend`, zero-dependency browser frontend under `frontend`, current JSON-backed SQLite/FileStore persistence, existing sub2api Admin API adapter, Go tests, frontend node tests, E2E smoke harness.

---

## Source Documents

- Product realignment: `docs/plans/2026-07-04-mikiko-pool-dispatch-control-realignment.md`
- Original design: `docs/plans/2026-06-26-mikiko-pool-design.md`
- Current checklist: `mikiko-pool/docs/completion-checklist.md`

## Non-Negotiable Contracts

These contracts must be treated as implementation invariants. If a later task needs to change them, update this plan and the realignment document first.

### Contract A: Control State Machine

```mermaid
stateDiagram-v2
    [*] --> unmanaged
    unmanaged --> observing: monitor_enabled=true, managed=false
    unmanaged --> managed_healthy: monitor_enabled=true, managed=true
    observing --> unmanaged: monitor_enabled=false
    observing --> managed_healthy: managed=true
    managed_healthy --> observing: managed=false
    managed_healthy --> suspect: round_failed && failures < failure_threshold
    suspect --> managed_healthy: round_passed
    suspect --> temp_unschedulable: failures >= failure_threshold
    temp_unschedulable --> recovering: now >= ejected_until
    recovering --> managed_healthy: successes >= recovery_success_threshold
    recovering --> temporarily_disabled: failures >= temporary_disable_after_failures
    temporarily_disabled --> recovering: now >= disabled_until
    managed_healthy --> manual_paused: manual_paused=true
    suspect --> manual_paused: manual_paused=true
    temp_unschedulable --> manual_paused: manual_paused=true
    recovering --> manual_paused: manual_paused=true
    temporarily_disabled --> manual_paused: manual_paused=true
    manual_paused --> observing: manual_paused=false, managed=false, monitor_enabled=true
    manual_paused --> managed_healthy: manual_paused=false, managed=true, monitor_enabled=true
```

State constants must live in one package and be reused by API, monitor, decision, frontend localizers, and tests.

```go
const (
    ControlStateUnmanaged            = "unmanaged"
    ControlStateObserving            = "observing"
    ControlStateManagedHealthy       = "managed_healthy"
    ControlStateSuspect              = "suspect"
    ControlStateTempUnschedulable    = "temp_unschedulable"
    ControlStateTemporarilyDisabled  = "temporarily_disabled"
    ControlStateRecovering           = "recovering"
    ControlStateRestored             = "restored"
    ControlStateManualPaused         = "manual_paused"
)
```

### Contract B: Managed Guard

No automatic actuator write is allowed unless the account is explicitly managed.

```go
func CanApplyAutomaticAction(state AccountControlState) bool {
    return state.MonitorEnabled &&
        state.Managed &&
        !state.ManualPaused &&
        state.ControlState != ControlStateUnmanaged &&
        state.ControlState != ControlStateObserving
}
```

Expected behavior:

- `monitor_enabled=false`: no probe, no passive state mutation, no action.
- `monitor_enabled=true, managed=false`: may probe and record state/events, but all actions are suggestion-only.
- `managed=true`: may apply actions only after decision/action generation passes this guard.
- `manual_paused=true`: no automatic action even if `managed=true`.

### Contract C: Policy Shape

New UI/API policy fields must map to existing `storage.MonitoringPolicyRecord` where possible. Do not expose or accept `min_success_rate` or `min_model_success_rate` in new UI/API.

```go
type ControlPolicy struct {
    ID                              string
    SiteID                          string
    Name                            string
    Scope                           string
    AccountID                       int64
    CheckIntervalSeconds            int
    RecoveryCheckIntervalSeconds    int
    FailureThreshold                int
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
```

Validation pseudocode:

```go
func ValidateControlPolicy(p ControlPolicy) error {
    require(p.CheckIntervalSeconds >= 30)
    require(p.FailureThreshold >= 1)
    require(p.RecoverySuccessThreshold >= 1)
    require(p.MaxModelsPerRound >= 1)
    require(p.MinSuccessModelCount >= 1)
    require(p.MinSuccessModelCount <= p.MaxModelsPerRound)
    if len(p.Models) > 0 {
        require(p.MaxModelsPerRound <= len(p.Models))
    }
    require(p.RequestTimeoutMS > 0)
    require(p.LatencyThresholdMS > 0)
    require(p.TemporaryDisableAfterFailures == 0 || p.TemporaryDisableAfterFailures >= p.FailureThreshold)
    rejectJSONKeys("min_success_rate", "min_model_success_rate")
}
```

### Contract D: Probe Round Aggregation

Each monitoring probe is a round containing one or more model-level results. Account state uses the round result, not a single model result.

```mermaid
flowchart TD
    A["Resolve effective policy"] --> B["Select models"]
    B --> C["Run up to max_models_per_round probes"]
    C --> D{"For each model"}
    D --> E["HTTP/network error -> failed"]
    D --> F["status code in failure list -> failed"]
    D --> G["latency > latency_threshold_ms -> failed"]
    D --> H["otherwise -> success"]
    E --> I["Aggregate result"]
    F --> I
    G --> I
    H --> I
    I --> J{"success_count >= min_success_model_count"}
    J -->|yes| K["round status = passed"]
    J -->|no| L["round status = failed"]
```

Pseudocode:

```go
func AggregateProbeRound(results []ProbeModelResult, policy ControlPolicy) ProbeRunRecord {
    successCount := 0
    failureCount := 0
    for _, result := range results {
        if result.Status == "success" && result.LatencyMS <= policy.LatencyThresholdMS {
            successCount++
        } else {
            failureCount++
        }
    }
    status := ProbeRunStatusFailed
    if successCount >= policy.MinSuccessModelCount {
        status = ProbeRunStatusPassed
    }
    return ProbeRunRecord{
        Status: status,
        SuccessCount: successCount,
        FailureCount: failureCount,
        RequiredSuccessCount: policy.MinSuccessModelCount,
    }
}
```

### Contract E: State Transition

State transition must be deterministic and isolated in `internal/control`.

```go
func ReduceState(input TransitionInput) TransitionOutput {
    state := input.Current
    policy := input.Policy
    signal := input.Signal

    if !state.MonitorEnabled {
        return unchangedNoAction(state, "monitor_disabled")
    }
    if state.ManualPaused {
        state.ControlState = ControlStateManualPaused
        return unchangedNoAction(state, "manual_paused")
    }
    if !state.Managed {
        state.ControlState = ControlStateObserving
    }

    if signal.RoundPassed {
        state.ConsecutiveFailures = 0
        state.ConsecutiveSuccesses++
        state.LastSuccessAt = &input.Now
        if state.ControlState == ControlStateRecovering &&
            state.ConsecutiveSuccesses >= policy.RecoverySuccessThreshold {
            state.ControlState = ControlStateManagedHealthy
            return withAction(state, ActionRecover)
        }
        if state.Managed {
            state.ControlState = ControlStateManagedHealthy
        }
        return noAction(state)
    }

    state.ConsecutiveSuccesses = 0
    state.ConsecutiveFailures++
    state.LastFailureAt = &input.Now

    if policy.TemporaryDisableAfterFailures > 0 &&
        state.ConsecutiveFailures >= policy.TemporaryDisableAfterFailures {
        state.ControlState = ControlStateTemporarilyDisabled
        state.DisabledUntil = input.Now.Add(policy.TemporaryDisableDuration)
        return withAction(state, ActionDisable)
    }
    if state.ConsecutiveFailures >= policy.FailureThreshold {
        state.ControlState = ControlStateTempUnschedulable
        state.EjectedUntil = input.Now.Add(policy.FailureDuration)
        return withAction(state, ActionTempUnschedulable)
    }
    state.ControlState = ControlStateSuspect
    return noAction(state)
}
```

### Contract F: Event Types

Every state mutation and automatic action must create one event. Required event types:

- `account_management_enabled`
- `account_management_disabled`
- `account_monitoring_enabled`
- `account_monitoring_disabled`
- `account_probe_round_failed`
- `account_probe_round_passed`
- `account_failure_threshold_reached`
- `account_temp_unschedulable_applied`
- `account_temporarily_disabled`
- `account_recovery_started`
- `account_recovery_threshold_reached`
- `account_recovered`
- `actuator_action_skipped_unmanaged`
- `actuator_action_failed`
- `smtp_alert_sent`
- `smtp_alert_failed`

## Implementation Strategy

1. Keep existing JSON-backed `FileStore`/`SQLiteStore` for this implementation pass. Add fields to `fileState` and reuse the existing single-row SQLite payload so the migration blast radius stays low.
2. Add structure and service contracts first, then wire monitor/API/frontend.
3. Keep old health score endpoints working. New control flow must not depend on health score ranges.
4. Keep Webhook alerts. Add SMTP without removing existing alert behavior.
5. Write tests before implementation for each backend behavior.

## Task 1: Add Account Control Domain and Store Methods

**Files:**

- Create: `backend/internal/control/types.go`
- Modify: `backend/internal/storage/filestore.go`
- Modify: `backend/internal/storage/sqlitestore.go`
- Test: `backend/internal/storage/filestore_test.go`
- Test: `backend/internal/storage/sqlitestore_test.go`

**Step 1: Write failing FileStore tests**

Add tests covering save/get/list and default state creation:

```go
func TestFileStoreAccountControlStateRoundTrip(t *testing.T) {
    store := newTestFileStore(t)
    now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)

    saved, err := store.SaveAccountControlState(context.Background(), storage.AccountControlStateRecord{
        SiteID: "local", AccountID: 101, MonitorEnabled: true, Managed: true,
        ControlState: "managed_healthy", ConsecutiveSuccesses: 2, CreatedAt: now,
    })
    if err != nil { t.Fatalf("SaveAccountControlState returned error: %v", err) }
    got, ok, err := store.GetAccountControlState(context.Background(), "local", 101)
    if err != nil || !ok { t.Fatalf("GetAccountControlState ok=%v err=%v", ok, err) }
    if got.ID == "" || got.ControlState != "managed_healthy" || !got.Managed {
        t.Fatalf("unexpected state: %+v", got)
    }
    listed, err := store.ListAccountControlStates(context.Background(), "local")
    if err != nil || len(listed) != 1 || listed[0].AccountID != 101 {
        t.Fatalf("unexpected list: %+v err=%v", listed, err)
    }
}
```

**Step 2: Run failing storage tests**

Run:

```bash
cd backend
go test ./internal/storage -run 'Test(FileStore|SQLiteStore)AccountControlState' -count=1
```

Expected: FAIL because `AccountControlStateRecord` and store methods do not exist.

**Step 3: Add storage record types**

In `backend/internal/storage/filestore.go`, near existing record types, add:

```go
type AccountControlStateRecord struct {
    ID                   string     `json:"id"`
    SiteID               string     `json:"site_id"`
    AccountID            int64      `json:"account_id"`
    MonitorEnabled       bool       `json:"monitor_enabled"`
    Managed              bool       `json:"managed"`
    ManualPaused         bool       `json:"manual_paused"`
    ControlState         string     `json:"control_state"`
    PolicyID             string     `json:"policy_id,omitempty"`
    ConsecutiveFailures  int        `json:"consecutive_failures"`
    ConsecutiveSuccesses int        `json:"consecutive_successes"`
    LastProbeAt          *time.Time `json:"last_probe_at,omitempty"`
    LastPassiveSeenAt    *time.Time `json:"last_passive_seen_at,omitempty"`
    LastFailureAt        *time.Time `json:"last_failure_at,omitempty"`
    LastSuccessAt        *time.Time `json:"last_success_at,omitempty"`
    EjectedUntil         *time.Time `json:"ejected_until,omitempty"`
    DisabledUntil        *time.Time `json:"disabled_until,omitempty"`
    LastActionRunID      string     `json:"last_action_run_id,omitempty"`
    CreatedAt            time.Time  `json:"created_at"`
    UpdatedAt            time.Time  `json:"updated_at"`
}
```

Add `AccountControlStates map[string]AccountControlStateRecord` to `fileState`.

**Step 4: Implement FileStore and SQLiteStore methods**

Methods required:

```go
SaveAccountControlState(ctx context.Context, record AccountControlStateRecord) (AccountControlStateRecord, error)
GetAccountControlState(ctx context.Context, siteID string, accountID int64) (AccountControlStateRecord, bool, error)
ListAccountControlStates(ctx context.Context, siteID string) ([]AccountControlStateRecord, error)
```

Key function contract:

```go
func accountControlKey(siteID string, accountID int64) string {
    return fmt.Sprintf("%s:%d", siteID, accountID)
}
```

Defaulting contract:

- Missing `ID`: `account_control_<next_id>`.
- Missing `CreatedAt`: now.
- Always update `UpdatedAt`.
- Missing `ControlState`: `unmanaged` if `MonitorEnabled=false`, `observing` if monitor only, `managed_healthy` if managed.

**Step 5: Run storage tests**

Run:

```bash
cd backend
go test ./internal/storage -run 'AccountControlState' -count=1
```

Expected: PASS.

**Step 6: Commit**

```bash
git add backend/internal/storage/filestore.go backend/internal/storage/sqlitestore.go backend/internal/storage/*_test.go
git commit -m "feat: persist mikiko account control state"
```

## Task 2: Add Control Policy Adapter and Validation

**Files:**

- Create: `backend/internal/control/policy.go`
- Test: `backend/internal/control/policy_test.go`
- Modify: `backend/internal/storage/filestore.go`
- Modify: `backend/internal/policy/resolver.go`
- Test: `backend/internal/policy/resolver_test.go`

**Step 1: Write failing policy tests**

Create tests for valid mapping, invalid success count, and rejecting success-rate fields through API later.

```go
func TestControlPolicyFromMonitoringPolicyMapsUserFacingFields(t *testing.T) {
    record := storage.MonitoringPolicyRecord{
        ID: "policy_1", SiteID: "local", Name: "Default", Scope: "global",
        Probe: storage.ProbePolicy{
            Enabled: true, Models: []string{"gpt-a", "gpt-b"},
            MaxModelsPerRound: 2, TimeoutMS: 15000,
        },
        FailureConditions: storage.FailureConditionsPolicy{ProbeConsecutiveFailures: 3},
        FailureAction: storage.FailureActionPolicy{Type: "temp_unschedulable", DurationSeconds: 600, MaxRepeatedEjectionsBeforeDisable: 6},
        RecoveryConditions: storage.RecoveryConditionsPolicy{SuccessThreshold: 3, MaxLatencyMS: 10000},
        RecoveryAction: storage.RecoveryActionPolicy{SetSchedulable: true, ClearError: true, ClearRateLimit: true, RestorePriority: true},
    }
    p := control.ControlPolicyFromRecord(record)
    if p.FailureThreshold != 3 || p.MinSuccessModelCount != 1 || p.LatencyThresholdMS != 10000 {
        t.Fatalf("unexpected policy: %+v", p)
    }
}
```

**Step 2: Run failing tests**

```bash
cd backend
go test ./internal/control -run Policy -count=1
```

Expected: FAIL because package/files do not exist.

**Step 3: Add policy fields to storage records**

Add to `MonitoringPolicyRecord`:

```go
CheckIntervalSeconds            int `json:"check_interval_seconds,omitempty"`
RecoveryCheckIntervalSeconds    int `json:"recovery_check_interval_seconds,omitempty"`
MinSuccessModelCount            int `json:"min_success_model_count,omitempty"`
LatencyThresholdMS              int `json:"latency_threshold_ms,omitempty"`
TemporaryDisableAfterFailures   int `json:"temporary_disable_after_failures,omitempty"`
TemporaryDisableDurationSeconds int `json:"temporary_disable_duration_seconds,omitempty"`
```

Update configured fields only if the existing configured-field model is used by create/update code. If this adds too much churn, keep these as concrete top-level fields inherited by whole-record merge in this pass.

**Step 4: Implement `ControlPolicy` adapter**

Implement:

```go
func ControlPolicyFromRecord(record storage.MonitoringPolicyRecord) ControlPolicy
func ValidateControlPolicy(policy ControlPolicy) error
func RecordFromControlPolicy(policy ControlPolicy) storage.MonitoringPolicyRecord
```

Default contract:

- `CheckIntervalSeconds`: 300.
- `RecoveryCheckIntervalSeconds`: 600.
- `FailureThreshold`: 3.
- `MaxModelsPerRound`: 1.
- `MinSuccessModelCount`: 1.
- `RequestTimeoutMS`: 15000.
- `LatencyThresholdMS`: 10000.
- `RecoverySuccessThreshold`: 3.
- `FailureAction`: `temp_unschedulable`.
- `TemporaryDisableAfterFailures`: 0 means disabled.
- `TemporaryDisableDurationSeconds`: 1800 when temporary disable is enabled and duration is omitted.

**Step 5: Run control tests**

```bash
cd backend
go test ./internal/control -run Policy -count=1
```

Expected: PASS.

**Step 6: Run resolver regression tests**

```bash
cd backend
go test ./internal/policy -count=1
```

Expected: PASS.

**Step 7: Commit**

```bash
git add backend/internal/control backend/internal/storage/filestore.go backend/internal/policy/resolver.go backend/internal/policy/resolver_test.go
git commit -m "feat: add control policy contract"
```

## Task 3: Add Probe Round Records and Aggregation

**Files:**

- Create: `backend/internal/control/probe_round.go`
- Test: `backend/internal/control/probe_round_test.go`
- Modify: `backend/internal/storage/filestore.go`
- Modify: `backend/internal/storage/sqlitestore.go`
- Test: `backend/internal/storage/filestore_test.go`
- Test: `backend/internal/storage/sqlitestore_test.go`

**Step 1: Write failing aggregation tests**

```go
func TestAggregateProbeRoundRequiresMinimumSuccessfulModels(t *testing.T) {
    policy := control.ControlPolicy{MinSuccessModelCount: 2, LatencyThresholdMS: 1000}
    run := control.AggregateProbeRound([]storage.ProbeRunResultRecord{
        {Model: "a", Status: "success", LatencyMS: 900},
        {Model: "b", Status: "success", LatencyMS: 1200},
        {Model: "c", Status: "failed", LatencyMS: 10},
    }, policy)
    if run.Status != "failed" || run.SuccessCount != 1 || run.FailureCount != 2 {
        t.Fatalf("unexpected run: %+v", run)
    }
}
```

**Step 2: Run failing tests**

```bash
cd backend
go test ./internal/control -run ProbeRound -count=1
```

Expected: FAIL.

**Step 3: Add storage records**

Add:

```go
type ProbeRunRecord struct {
    ID                   string                 `json:"id"`
    SiteID               string                 `json:"site_id"`
    AccountID            int64                  `json:"account_id"`
    PolicyID             string                 `json:"policy_id,omitempty"`
    Status               string                 `json:"status"`
    SuccessCount         int                    `json:"success_count"`
    FailureCount         int                    `json:"failure_count"`
    RequiredSuccessCount int                    `json:"required_success_count"`
    LatencyThresholdMS   int                    `json:"latency_threshold_ms"`
    Results              []ProbeRunResultRecord `json:"results"`
    StartedAt            time.Time              `json:"started_at"`
    FinishedAt           time.Time              `json:"finished_at"`
}

type ProbeRunResultRecord struct {
    ID          string    `json:"id,omitempty"`
    ProbeRunID  string    `json:"probe_run_id,omitempty"`
    Model       string    `json:"model"`
    Status      string    `json:"status"`
    StatusCode  int       `json:"status_code,omitempty"`
    LatencyMS   int       `json:"latency_ms"`
    TTFTMS      int       `json:"ttft_ms,omitempty"`
    Message     string    `json:"message,omitempty"`
    CreatedAt   time.Time `json:"created_at"`
}
```

Add `ProbeRuns map[string]ProbeRunRecord` to `fileState`.

**Step 4: Implement store methods**

Methods:

```go
SaveProbeRun(ctx context.Context, run ProbeRunRecord) (ProbeRunRecord, error)
GetLatestProbeRun(ctx context.Context, siteID string, accountID int64) (ProbeRunRecord, bool, error)
ListProbeRuns(ctx context.Context, siteID string, accountID int64, limit int) ([]ProbeRunRecord, error)
```

Ordering contract: latest first by `FinishedAt`, fallback `StartedAt`, fallback `CreatedAt` if added.

**Step 5: Implement aggregation**

Statuses:

```go
const (
    ProbeRunStatusPassed  = "passed"
    ProbeRunStatusFailed  = "failed"
    ProbeRunStatusSkipped = "skipped"
)
```

Result is success only when `Status=="success"` and `LatencyMS <= policy.LatencyThresholdMS`.

**Step 6: Run tests**

```bash
cd backend
go test ./internal/control ./internal/storage -run 'ProbeRun|ProbeRound' -count=1
```

Expected: PASS.

**Step 7: Commit**

```bash
git add backend/internal/control backend/internal/storage/filestore.go backend/internal/storage/sqlitestore.go backend/internal/storage/*_test.go
git commit -m "feat: aggregate multi-model probe rounds"
```

## Task 4: Implement Account Control State Reducer

**Files:**

- Create: `backend/internal/control/reducer.go`
- Test: `backend/internal/control/reducer_test.go`

**Step 1: Write reducer tests**

Required tests:

1. `monitor_enabled=false` keeps `unmanaged` and returns no action.
2. `managed=false` records observing state but returns suggestion-only action.
3. First failed round moves healthy to suspect.
4. Failure threshold moves suspect to `temp_unschedulable` and emits `temp_unschedulable` action.
5. Temporary disable threshold moves to `temporarily_disabled`.
6. Recovery success threshold moves recovering to managed healthy and emits recover action.
7. Manual pause blocks all automatic actions.

Example:

```go
func TestReducerFailureThresholdCreatesTempUnschedulableAction(t *testing.T) {
    now := time.Date(2026, 7, 4, 10, 0, 0, 0, time.UTC)
    out := control.ReduceState(control.TransitionInput{
        Now: now,
        Current: storage.AccountControlStateRecord{
            SiteID: "local", AccountID: 101, MonitorEnabled: true, Managed: true,
            ControlState: control.ControlStateSuspect, ConsecutiveFailures: 2,
        },
        Policy: control.ControlPolicy{FailureThreshold: 3, FailureDurationSeconds: 600, RecoverySuccessThreshold: 3},
        Signal: control.RoundSignal{RoundPassed: false, Source: "probe"},
    })
    if out.State.ControlState != control.ControlStateTempUnschedulable || out.Action.ActionType != decision.ActionTempUnschedulable {
        t.Fatalf("unexpected output: %+v", out)
    }
    if out.State.ConsecutiveFailures != 3 || out.State.EjectedUntil == nil {
        t.Fatalf("unexpected counters: %+v", out.State)
    }
}
```

**Step 2: Run failing reducer tests**

```bash
cd backend
go test ./internal/control -run Reducer -count=1
```

Expected: FAIL.

**Step 3: Implement reducer types and function**

Types:

```go
type RoundSignal struct {
    RoundPassed bool
    Source      string
    Message     string
    ProbeRunID  string
}

type TransitionInput struct {
    Now     time.Time
    Current storage.AccountControlStateRecord
    Policy  ControlPolicy
    Signal  RoundSignal
}

type TransitionOutput struct {
    State          storage.AccountControlStateRecord
    Action         *decision.Action
    EventTypes     []string
    SuggestionOnly bool
    Reason         string
}
```

Implement exactly per Contract E.

**Step 4: Run reducer tests**

```bash
cd backend
go test ./internal/control -run Reducer -count=1
```

Expected: PASS.

**Step 5: Commit**

```bash
git add backend/internal/control
git commit -m "feat: add account control state reducer"
```

## Task 5: Add Account Control API

**Files:**

- Modify: `backend/internal/api/server.go`
- Test: `backend/internal/api/server_test.go`

**Step 1: Write failing API tests**

Add tests:

1. `GET /api/sites/local/account-controls` returns inventory accounts merged with default unmanaged state.
2. `PUT /api/sites/local/account-controls/101` enables monitor/managed and writes event.
3. Setting `managed=false` keeps monitor-only observing.
4. Invalid account ID returns 400.

Expected response field contract:

```json
{
  "account_id": 101,
  "account_name": "openai-a",
  "platform": "openai",
  "group_names": ["vip"],
  "priority": 20,
  "rate_multiplier": 1.2,
  "monitor_enabled": true,
  "managed": true,
  "manual_paused": false,
  "control_state": "managed_healthy",
  "policy_id": "",
  "consecutive_failures": 0,
  "consecutive_successes": 0
}
```

**Step 2: Run failing API tests**

```bash
cd backend
go test ./internal/api -run 'AccountControl' -count=1
```

Expected: FAIL because route is missing.

**Step 3: Extend API Store interface**

Add to `api.Store`:

```go
SaveAccountControlState(...)
GetAccountControlState(...)
ListAccountControlStates(...)
GetLatestProbeRun(...)
```

**Step 4: Add routes**

In `routes()` add handling under existing `/api/sites/` action router. Implement:

- `GET /api/sites/{siteID}/account-controls`
- `PUT /api/sites/{siteID}/account-controls/{accountID}`

Routing rule: add cases before generic unmatched site actions.

**Step 5: Implement merge logic**

Pseudocode:

```go
for _, account := range inventory.Accounts {
    state, ok := controlByAccount[account.RemoteID]
    if !ok {
        state = control.DefaultState(siteID, account.RemoteID)
    }
    groupNames := namesFromInventory(account.GroupIDs, inventory.Groups)
    lastProbeRun := latestProbeRunOrNil(siteID, account.RemoteID)
    response = append(response, accountControlResponse{...})
}
```

**Step 6: Event contract**

PUT must create:

- `account_monitoring_enabled` or `account_monitoring_disabled` when monitor flag changes.
- `account_management_enabled` or `account_management_disabled` when managed flag changes.

**Step 7: Run API tests**

```bash
cd backend
go test ./internal/api -run 'AccountControl' -count=1
```

Expected: PASS.

**Step 8: Commit**

```bash
git add backend/internal/api/server.go backend/internal/api/server_test.go
git commit -m "feat: expose account control API"
```

## Task 6: Add User-Facing Policy API Contract

**Files:**

- Modify: `backend/internal/api/server.go`
- Test: `backend/internal/api/server_test.go`
- Modify: `frontend/src/metrics.js`
- Test: `frontend/src/metrics.test.js`

**Step 1: Write failing backend tests**

Add tests:

1. Creating policy with new fields persists and returns them.
2. Creating policy with `min_success_rate` returns 400.
3. Creating policy with `min_success_model_count > max_models_per_round` returns 400.
4. Account-scoped policy requires `account_id`.

**Step 2: Run failing backend tests**

```bash
cd backend
go test ./internal/api -run 'Policy.*Control|MonitoringPolicy.*Validation' -count=1
```

Expected: FAIL.

**Step 3: Update policy request parsing**

In the policy create/update handler, reject raw JSON keys before decoding:

```go
raw, _ := io.ReadAll(r.Body)
if hasJSONKey(raw, "min_success_rate") || hasJSONKey(raw, "min_model_success_rate") {
    writeError(w, http.StatusBadRequest, "minimum success rate is not supported; use min_success_model_count")
    return
}
```

Map fields to `storage.MonitoringPolicyRecord` and validate through `control.ValidateControlPolicy`.

**Step 4: Update frontend payload builder tests**

In `frontend/src/metrics.test.js`, assert `policyPayload` emits:

- `check_interval_seconds`
- `recovery_check_interval_seconds`
- `failure_threshold`
- `temporary_disable_after_failures`
- `temporary_disable_duration_seconds`
- `models`
- `max_models_per_round`
- `min_success_model_count`
- `request_timeout_ms`
- `latency_threshold_ms`
- `recovery_success_threshold`

Assert it never emits `min_success_rate` or `min_model_success_rate`.

**Step 5: Update `policyPayload`**

Modify `frontend/src/metrics.js` to build the new shape while preserving old fields as internal compatibility if needed.

**Step 6: Run tests**

```bash
cd backend
go test ./internal/api -run 'Policy|MonitoringPolicy' -count=1

cd ../frontend
npm test -- --runInBand
```

If the frontend test runner does not support `--runInBand`, run:

```bash
cd frontend
npm test
```

Expected: PASS.

**Step 7: Commit**

```bash
git add backend/internal/api/server.go backend/internal/api/server_test.go frontend/src/metrics.js frontend/src/metrics.test.js
git commit -m "feat: align monitoring policy API with control strategy"
```

## Task 7: Wire Probe Round Execution

**Files:**

- Modify: `backend/internal/api/server.go`
- Modify: `backend/internal/probe/runner.go`
- Test: `backend/internal/api/server_test.go`
- Test: `backend/internal/probe/runner_test.go`

**Step 1: Write failing manual probe API test**

Test `POST /api/sites/local/accounts/101/probe`:

1. Resolves effective policy.
2. Runs two model probes against mock server.
3. Saves `ProbeRunRecord` with `success_count`, `failure_count`, `required_success_count`.
4. Returns status `passed` only when success count meets threshold.

**Step 2: Run failing test**

```bash
cd backend
go test ./internal/api -run 'ManualProbe|ProbeRound' -count=1
```

Expected: FAIL.

**Step 3: Add route**

Implement:

- `POST /api/sites/{siteID}/accounts/{accountID}/probe`

Request:

```json
{
  "models": ["optional-override"],
  "dry_run": false
}
```

Response: saved `ProbeRunRecord`.

**Step 4: Implement model selection**

Pseudocode:

```go
func selectProbeModels(policy ControlPolicy, account domain.AccountMirror, override []string) []string {
    models := override
    if len(models) == 0 { models = policy.Models }
    if len(models) == 0 { models = account.AvailableModels }
    sort.Strings(models)
    return models[:min(policy.MaxModelsPerRound, len(models))]
}
```

Empty model list contract: if no policy models and no account models, return 400 for manual probe and skip for scheduler probe.

**Step 5: Save old `ProbeRecord` for compatibility**

After saving `ProbeRunRecord`, also save the first model-level result into existing `SaveProbeResult` so old health/decision UI does not break during transition.

**Step 6: Run tests**

```bash
cd backend
go test ./internal/api ./internal/probe -run 'Probe' -count=1
```

Expected: PASS.

**Step 7: Commit**

```bash
git add backend/internal/api/server.go backend/internal/api/server_test.go backend/internal/probe/runner.go backend/internal/probe/runner_test.go
git commit -m "feat: run and persist multi-model probe rounds"
```

## Task 8: Integrate Control Reducer into Monitor Cycle

**Files:**

- Modify: `backend/internal/monitor/service.go`
- Test: `backend/internal/monitor/service_test.go`

**Step 1: Write failing monitor tests**

Required tests:

1. Managed account with failed probe increments failures and creates temp-unschedulable action at threshold.
2. Unmanaged account with failed probe records event but returns no actuator action.
3. Recovering account with enough passed rounds emits recover action.
4. Monitor-disabled account is skipped.

**Step 2: Run failing monitor tests**

```bash
cd backend
go test ./internal/monitor -run 'Control|Managed|Recovery' -count=1
```

Expected: FAIL.

**Step 3: Extend monitor Store interface**

Add:

```go
GetAccountControlState(...)
SaveAccountControlState(...)
ListAccountControlStates(...)
SaveProbeRun(...)
GetLatestProbeRun(...)
```

**Step 4: Replace score-driven action generation for control-managed accounts**

Do not delete existing health score generation. Add control reducer before decision plan creation:

```go
for _, account := range inventory.Accounts {
    state := loadOrDefaultControlState(account)
    if !state.MonitorEnabled { continue }
    policy := resolveControlPolicy(account, state.PolicyID)
    signal := buildRoundSignal(passiveSignals[account.RemoteID], latestProbeRun, policy)
    transition := control.ReduceState(...)
    save state
    save events
    if transition.Action != nil && !transition.SuggestionOnly {
        actions = append(actions, *transition.Action)
    }
}
```

Signal precedence contract:

1. If latest probe run exists within applicable interval, use probe round.
2. Else if passive signals have enough samples and clear error threshold, use passive signal.
3. Else if account requires probe but probe cannot run in this cycle, no state mutation except optional `needs_probe` event.

**Step 5: Keep decision rebalance as P1**

For this pass, only append legacy rebalance actions for accounts not in abnormal control states. Do not let score-based `ejected` override control state.

**Step 6: Run monitor tests**

```bash
cd backend
go test ./internal/monitor -count=1
```

Expected: PASS.

**Step 7: Commit**

```bash
git add backend/internal/monitor/service.go backend/internal/monitor/service_test.go
git commit -m "feat: drive monitor actions from account control state"
```

## Task 9: Enforce Managed Guard in Actuator

**Files:**

- Modify: `backend/internal/actuator/service.go`
- Test: `backend/internal/actuator/apply_test.go`

**Step 1: Write failing actuator tests**

Add tests:

1. Action with unmanaged account is skipped and target is not called.
2. Action with manual-paused account is skipped.
3. Managed temp-unschedulable action still updates schedulable and restore schedule.

**Step 2: Run failing actuator tests**

```bash
cd backend
go test ./internal/actuator -run 'Managed|Unmanaged|ManualPaused' -count=1
```

Expected: FAIL.

**Step 3: Extend actuator RunStore**

Add optional account control state lookup:

```go
GetAccountControlState(ctx context.Context, siteID string, accountID int64) (storage.AccountControlStateRecord, bool, error)
```

**Step 4: Guard before target writes**

Before `UpdateSchedulingState`, `RecoverAccount`, or other target calls:

```go
state, ok, err := s.store.GetAccountControlState(ctx, req.SiteID, action.AccountID)
if err != nil { record failed result }
if !ok || !control.CanApplyAutomaticAction(state) {
    append skipped result with Error: "account is not managed by Mikiko Pool"
    save event through caller or return skipped result marker
    continue
}
```

Action result contract:

- `Applied=false`
- `Error=""` for dry-run skip? No. For managed guard skip use `Error="skipped: account is not managed"` so UI sees it.
- Do not create restore schedule when skipped.

**Step 5: Run actuator tests**

```bash
cd backend
go test ./internal/actuator -count=1
```

Expected: PASS.

**Step 6: Commit**

```bash
git add backend/internal/actuator/service.go backend/internal/actuator/apply_test.go
git commit -m "fix: guard actuator writes by account management state"
```

## Task 10: Add Control Dashboard API and Metrics

**Files:**

- Modify: `backend/internal/api/server.go`
- Test: `backend/internal/api/server_test.go`
- Modify: `frontend/src/metrics.js`
- Test: `frontend/src/metrics.test.js`

**Step 1: Write failing dashboard API test**

For `GET /api/sites/local/control-dashboard`, seed inventory and control states, assert:

```json
{
  "total_accounts": 4,
  "monitor_enabled_accounts": 3,
  "managed_accounts": 2,
  "healthy_accounts": 1,
  "degraded_accounts": 1,
  "temp_unschedulable_accounts": 1,
  "disabled_by_pool_accounts": 1,
  "recovering_accounts": 1,
  "unmanaged_accounts": 1
}
```

Use exact status mapping:

- healthy: `managed_healthy`, `restored`
- degraded: `suspect`
- temp unschedulable: `temp_unschedulable`
- disabled by pool: `temporarily_disabled`
- recovering: `recovering`
- unmanaged: `unmanaged`, plus any inventory account without state and `monitor_enabled=false`

**Step 2: Run failing tests**

```bash
cd backend
go test ./internal/api -run 'ControlDashboard' -count=1
```

Expected: FAIL.

**Step 3: Implement API**

Add route:

- `GET /api/sites/{siteID}/control-dashboard`

Response includes metric counts, recent events, and top problem accounts.

**Step 4: Add frontend metric builder tests**

In `metrics.test.js`, add tests for `buildControlDashboardCards(data)`.

**Step 5: Implement frontend metric builder**

In `metrics.js`, return cards labeled:

- 全部账号
- 已托管
- 正常
- 降级
- 临时不可调度
- 平台停用
- 恢复中
- 未托管

**Step 6: Run tests**

```bash
cd backend
go test ./internal/api -run 'ControlDashboard' -count=1

cd ../frontend
npm test
```

Expected: PASS.

**Step 7: Commit**

```bash
git add backend/internal/api/server.go backend/internal/api/server_test.go frontend/src/metrics.js frontend/src/metrics.test.js
git commit -m "feat: expose account control dashboard metrics"
```

## Task 11: Add SMTP Alert Channel

**Files:**

- Create: `backend/internal/alert/smtp.go`
- Test: `backend/internal/alert/smtp_test.go`
- Modify: `backend/internal/storage/filestore.go`
- Modify: `backend/internal/api/server.go`
- Test: `backend/internal/api/server_test.go`

**Step 1: Write failing SMTP unit tests**

Use a fake sender interface rather than real network:

```go
type SMTPSender interface {
    Send(ctx context.Context, cfg SMTPConfig, msg EmailMessage) error
}
```

Tests:

1. Builds subject with level and event title.
2. Redacts password in API responses.
3. Saves delivery success.
4. Saves delivery failure.

**Step 2: Run failing tests**

```bash
cd backend
go test ./internal/alert -run SMTP -count=1
```

Expected: FAIL.

**Step 3: Extend alert channel storage**

Minimal compatible change:

```go
type AlertChannelRecord struct {
    ...
    Config map[string]any `json:"config,omitempty"`
}
```

Keep `EndpointURL` for webhook compatibility.

**Step 4: Implement SMTP dispatcher**

Config:

```go
type SMTPConfig struct {
    Host      string
    Port      int
    Security  string // none, starttls, ssl
    Username  string
    Password  string
    From      string
    To        []string
    CC        []string
    EventLevels []string
}
```

Delivery contract:

- `type=webhook`: existing path.
- `type=smtp`: send email.
- inactive channel: skip, no delivery row.
- unsupported channel type: save failed delivery.

**Step 5: Add API support**

`POST /api/sites/{siteID}/alert-channels` accepts `type=smtp` and `config`.

`GET /api/sites/{siteID}/alert-channels` returns config with password redacted:

```json
"password_configured": true
```

No plaintext or encrypted password in response.

**Step 6: Add test-send endpoint**

Add:

- `POST /api/sites/{siteID}/alert-channels/{channelID}/test`

Expected: sends synthetic event, records delivery.

**Step 7: Run tests**

```bash
cd backend
go test ./internal/alert ./internal/api -run 'SMTP|AlertChannel' -count=1
```

Expected: PASS.

**Step 8: Commit**

```bash
git add backend/internal/alert backend/internal/storage/filestore.go backend/internal/api/server.go backend/internal/api/server_test.go
git commit -m "feat: add smtp alert channel"
```

## Task 12: Update Frontend Account Control Workbench

**Files:**

- Modify: `frontend/src/app.js`
- Modify: `frontend/src/styles.css`
- Modify: `frontend/src/metrics.js`
- Test: `frontend/src/metrics.test.js`

**Step 1: Add frontend data loading**

Load in `refreshSiteData`:

- `/api/sites/${siteID}/account-controls`
- `/api/sites/${siteID}/control-dashboard`

State keys:

```js
accountControls: [],
controlDashboard: null
```

**Step 2: Add account table rendering contract**

Columns:

1. 监控
2. 托管
3. 状态
4. 平台
5. 账号名称
6. 分组
7. 优先级
8. 倍率
9. 成本
10. 最近时延
11. 连续失败
12. 连续成功
13. 当前策略
14. 操作

Control buttons:

- Toggle monitor.
- Toggle managed.
- Manual probe.
- View events.

**Step 3: Add PUT handlers**

Pseudocode:

```js
async function updateAccountControl(accountID, patch) {
  await putJSON(`/api/sites/${state.selectedSiteID}/account-controls/${accountID}`, patch);
  await refreshSiteData({ render: false });
  render();
}
```

**Step 4: Add dashboard cards**

Use `buildControlDashboardCards` from Task 10.

**Step 5: Update policy form**

Add inputs:

- `policyCheckInterval`
- `policyRecoveryCheckInterval`
- `policyFailureThreshold`
- `policyTemporaryDisableAfterFailures`
- `policyTemporaryDisableDuration`
- `policyModels`
- `policyMaxModels`
- `policyMinSuccessModels`
- `policyRequestTimeout`
- `policyLatencyThreshold`
- `policyRecoverySuccessThreshold`

Remove or hide any success-rate input if present.

**Step 6: Update alerts page**

Add SMTP form fields:

- host
- port
- security
- username
- password
- from
- to
- event levels
- test send

**Step 7: Run frontend tests and build**

```bash
cd frontend
npm test
npm run build
```

Expected: PASS and build output generated.

**Step 8: Commit**

```bash
git add frontend/src/app.js frontend/src/styles.css frontend/src/metrics.js frontend/src/metrics.test.js
git commit -m "feat: add account control workbench UI"
```

## Task 13: Extend E2E Smoke Coverage

**Files:**

- Modify: `mikiko-pool/e2e/smoke.mjs`
- Modify: `backend/internal/api/server_test.go` if E2E mock helpers need alignment.

**Step 1: Add E2E scenario**

Append a scenario:

1. Configure local site.
2. Sync inventory with at least two accounts.
3. Create global control policy:
   - failure threshold 2
   - recovery threshold 2
   - max models per round 2
   - min success model count 1
4. Enable monitor and managed for one account.
5. Leave second account unmanaged.
6. Simulate failed probe rounds.
7. Run monitor cycle.
8. Assert managed account gets temp-unschedulable action.
9. Assert unmanaged account produces no actuator write.
10. Simulate passed probe rounds.
11. Run monitor cycle.
12. Assert recovery action and event.
13. Create SMTP channel against fake sender or API test double if full SMTP server is too much for smoke.

**Step 2: Run E2E smoke**

```bash
cd account_pool_console
npm run test:e2e
```

Expected: PASS.

**Step 3: Commit**

```bash
git add mikiko-pool/e2e/smoke.mjs
git commit -m "test: cover account control lifecycle in e2e"
```

## Task 14: Documentation and Completion Checklist

**Files:**

- Modify: `mikiko-pool/README.md`
- Modify: `mikiko-pool/docs/completion-checklist.md`
- Create: `mikiko-pool/docs/account-control.md`

**Step 1: Document operator workflow**

`account-control.md` must include:

1. Configure local site.
2. Sync accounts.
3. Create global strategy.
4. Enable monitor-only for accounts.
5. Enable managed for selected accounts.
6. Read dashboard.
7. Inspect events.
8. Configure SMTP.
9. Roll back/pause account management.

**Step 2: Document state machine**

Include Contract A mermaid diagram and Contract B guard.

**Step 3: Update README current scope**

Add bullets:

- Account control state.
- Managed/monitor-only mode.
- Multi-model probe rounds.
- Control dashboard.
- SMTP alert channel.

**Step 4: Update completion checklist**

Add a new section:

```markdown
## 2026-07-04 Realignment: Account Dispatch Control
```

Mark implemented items as Done/Partial/Pending.

**Step 5: Commit**

```bash
git add mikiko-pool/README.md mikiko-pool/docs/completion-checklist.md mikiko-pool/docs/account-control.md
git commit -m "docs: describe account control operations"
```

## Task 15: Full Verification

**Files:** no source changes expected.

**Step 1: Run backend tests**

```bash
cd backend
go test ./...
```

Expected: PASS.

**Step 2: Build backend binaries**

```bash
cd backend
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Expected: PASS.

**Step 3: Run frontend tests and build**

```bash
cd frontend
npm test
npm run build
```

Expected: PASS.

**Step 4: Run root tests**

```bash
cd account_pool_console
npm test
npm run test:e2e
```

Expected: PASS.

**Step 5: Package release**

```bash
cd account_pool_console
npm run package -- --component all
```

Expected: PASS and release archives in `mikiko-pool/dist/release`.

**Step 6: Inspect changed files**

```bash
git status --short
git diff --stat HEAD
```

Expected:

- Only intended `mikiko-pool/` files and docs are changed.
- No main sub2api backend/frontend/deploy source changes.

## Acceptance Checklist

- [ ] Accounts default to unmanaged.
- [ ] Monitor-only accounts can be probed and audited but never actuator-written.
- [ ] Managed accounts can be temp-unschedulable only after consecutive failure threshold.
- [ ] Temporary disable is gated by a higher threshold or explicit config.
- [ ] Recovery requires consecutive success threshold.
- [ ] New policy API rejects success-rate fields.
- [ ] Probe round supports multiple models and required success count.
- [ ] Dashboard shows total, monitored, managed, healthy, degraded, temp-unschedulable, disabled, recovering, unmanaged counts.
- [ ] Account list shows group, platform, name, priority, latency, multiplier, cost, managed state.
- [ ] Every automatic action creates an event.
- [ ] SMTP alert channel sends test event and records delivery.
- [ ] Existing Webhook alert tests still pass.
- [ ] Existing upstream supplier/key/cost flows still pass.
- [ ] Full backend, frontend, E2E, and packaging checks pass.

## 2026-07-05 Implementation Progress

### Completed in this refactor pass

- [x] Unified account scoring entrypoint as `dispatchscore.Evaluate`; API health, local account snapshots, monitor decisions now use dispatch strategy scoring instead of passive health scoring.
- [x] Removed old local collector active probing from runtime flow; local collector only builds snapshots from inventory, overview passive signals, control state, cost, and latest `ProbeRun`.
- [x] Stopped API and monitor runtime paths from writing/reading legacy `ProbeRecord`; manual probe, account probe, batch probe, health display, and decision generation now use `ProbeRun`.
- [x] Moved scheduler feature switches into DB-backed scheduler settings: restore scheduler, monitor scheduler, local collection, upstream sync scan, monitor apply mode, intervals, and health signal timeout.
- [x] Scheduler loops always start with the process and no-op according to DB settings, so runtime behavior can be changed from system settings without restarting for feature toggles.
- [x] Account workbench now shows scheduler/policy status hints and clarifies whether monitored accounts are entering periodic processing.
- [x] System settings UI now edits the new DB scheduler fields.
- [x] Backend tests and frontend build/test updated for the new contracts.

### Contract locked by implementation

```mermaid
flowchart TD
  A["Account monitor toggle enabled"] --> B["AccountControlState.MonitorEnabled=true"]
  B --> C["MonitorScheduler reads DB switch and interval"]
  C --> D{"monitor_scheduler_enabled?"}
  D -- "false" --> E["Cycle no-op"]
  D -- "true" --> F["MonitorService scans inventory accounts"]
  F --> G{"state exists and MonitorEnabled and not ManualPaused?"}
  G -- "no" --> H["Skip automatic probe"]
  G -- "yes" --> I{"ProbeRun due by policy interval?"}
  I -- "no" --> H
  I -- "yes" --> J["Run policy models and save ProbeRun"]
  J --> K["Control reducer consumes latest unprocessed ProbeRun"]
  K --> L["dispatchscore.Evaluate computes unified score"]
  L --> M["Decision engine receives score/state only"]
```

```go
// Unified account score contract.
func score(account, controlState, latestProbeRun, policy) Result {
    if account.disabledOrUnschedulable() {
        return Result{Score: 0, State: "disabled", Source: "dispatch_strategy"}
    }
    base := baseScoreFromControlState(controlState)
    base -= latestProbeRunFailurePenalty(latestProbeRun)
    base -= latencyPenalty(latestProbeRun, policy.LatencyThresholdMS)
    base -= min(45, controlState.ConsecutiveFailures * 15)
    return Result{
        Score: clamp(base, 0, 100),
        Source: "dispatch_strategy",
        NeedsProbe: controlState.MonitorEnabled && !controlState.ManualPaused,
    }
}
```

### Notes for remaining validation

- Legacy `ProbeRecord` storage methods remain only for historical state compatibility and storage-level tests; no control-plane runtime path should depend on them.
- `addr`, `db`, `state`, and `secret-key` remain as low-level process/data parameters. Feature-control startup parameters have been moved into DB settings.

### Validation run on 2026-07-05

- [x] `cd backend && go test ./... -coverprofile=/tmp/mikiko-pool-backend-coverage.out`
- [x] `go tool cover -func=/tmp/mikiko-pool-backend-coverage.out` reported total statement coverage `57.5%`; new `internal/dispatchscore` package coverage `74.6%`.
- [x] `cd backend && go build ./cmd/mikiko-pool-server ./cmd/mikiko-pool-sync`
- [x] `cd account_pool_console && npm test`
- [x] `cd account_pool_console && npm run test:e2e`
- [x] `cd account_pool_console && npm run package -- --component all`
- [x] Real local run verified with backend `127.0.0.1:18090`, frontend `127.0.0.1:15173`, admin password `mikiko-local`.
- [x] Browser verification confirmed system settings can save scheduler DB settings, including `monitor_scheduler_enabled=false`, and account workbench shows `来源 调度策略`.
