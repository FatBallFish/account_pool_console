# Mikiko Pool Progress

## 2026-07-04

Started the account dispatch-control realignment from `docs/plans/2026-07-04-mikiko-pool-dispatch-control-implementation-plan.md`.

### Done: Task 1 Account Control Persistence

- Added account control state storage groundwork:
  - `monitor_enabled`
  - `managed`
  - `manual_paused`
  - `control_state`
  - consecutive failure/success counters
  - probe/passive/failure/success timestamps
  - temporary ejection/disable timers
- Added FileStore and SQLiteStore save/get/list methods for account control states.
- Added default state behavior:
  - monitor disabled -> `unmanaged`
  - monitor enabled and unmanaged -> `observing`
  - monitor enabled and managed -> `managed_healthy`
- Added `internal/control` state constants and the automatic action guard contract.

Verification:

```bash
cd backend
go test ./internal/storage -run 'AccountControlState' -count=1
go test ./internal/control -count=1
```

Result: passed.

### Done: Task 2 Control Policy Contract

- Added user-facing `ControlPolicy` adapter in `internal/control`.
- Extended persisted monitoring policies with dispatch-control fields:
  - check interval
  - recovery check interval
  - minimum successful model count
  - latency threshold
  - temporary disable threshold and duration
- Added validation for impossible strategy combinations, including `min_success_model_count > max_models_per_round`.
- Preserved existing monitoring-policy storage while allowing the new fields to flow through policy resolution.

Verification:

```bash
cd backend
go test ./internal/control -run Policy -count=1
go test ./internal/policy -count=1
go test ./internal/storage -run 'MonitoringPolicy|AccountControlState' -count=1
```

Result: passed.

### Done: Task 3 Multi-Model Probe Round Groundwork

- Added persisted probe round records with model-level results.
- Added FileStore and SQLiteStore save/latest/list methods for probe rounds.
- Added probe round aggregation contract:
  - each model result is counted independently
  - successful responses slower than the latency threshold count as failures
  - a round passes only when `success_count >= min_success_model_count`
- Kept the implementation limited to storage and aggregation; API/manual execution wiring remains a later task.

Verification:

```bash
cd backend
go test ./internal/control ./internal/storage -run 'ProbeRun|ProbeRound' -count=1
```

Result: passed.

### Done: Task 4 Account Control Reducer

- Added deterministic account control state reducer in `internal/control`.
- Covered the core state transitions:
  - monitor disabled remains `unmanaged`
  - monitor-only accounts produce suggestion-only actions
  - first failure moves managed accounts to `suspect`
  - failure threshold produces `temp_unschedulable`
  - temporary-disable threshold produces `temporarily_disabled`
  - recovery threshold produces `recover`
  - manual pause blocks automatic actions
- Kept reducer isolated from monitor/API/actuator wiring; those integrations remain later tasks.

Verification:

```bash
cd backend
go test ./internal/control -run Reducer -count=1
go test ./internal/control -count=1
```

Result: passed.

### Done: Task 5 Account Control API

- Added account-control API endpoints:
  - `GET /api/sites/{siteID}/account-controls`
  - `PUT /api/sites/{siteID}/account-controls/{accountID}`
- The list endpoint merges latest inventory accounts with persisted control state.
- Accounts with no persisted state are returned as default `unmanaged` without creating implicit store records.
- The update endpoint supports monitor, managed, manual pause, and account policy assignment fields.
- Opening or closing monitor/management flags records audit events:
  - `account_monitoring_enabled`
  - `account_monitoring_disabled`
  - `account_management_enabled`
  - `account_management_disabled`
- Response metadata now includes account name, platform, group names, priority, rate multiplier, control flags, counters, and latest probe-run status when present.

Verification:

```bash
cd backend
go test ./internal/api -run 'AccountControl' -count=1
```

Result: passed.

### Done: Task 6 User-Facing Policy API Contract

- Added API validation for the new dispatch-control policy contract.
- Rejected unsupported success-rate fields anywhere in the policy request:
  - `min_success_rate`
  - `min_model_success_rate`
- Added user-facing flat policy fields and mapped them into existing monitoring-policy storage:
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
- Added account-scope validation requiring `account_id`.
- Added frontend policy payload support for the dispatch-control fields while keeping the old compact policy payload behavior for existing forms.

Verification:

```bash
cd backend
go test ./internal/api -run 'Policy|MonitoringPolicy' -count=1

cd ../frontend
npm test
```

Result: passed.

### Done: Task 7 Probe Round Execution

- Added account-scoped manual probe round endpoint:
  - `POST /api/sites/{siteID}/accounts/{accountID}/probe`
- The endpoint resolves the effective monitoring policy for the account.
- Probe model selection now follows the agreed order:
  - request override models
  - policy models
  - account available models
- Each selected model is probed and persisted as a model-level probe result.
- Probe round status is aggregated through `internal/control.AggregateProbeRound`.
- Saved `ProbeRunRecord` includes success/failure counts, required success count, latency threshold, and model results.
- The first model result is also saved to the legacy latest-probe store so existing health/decision views remain compatible.
- Automatic scheduler use of probe rounds remains in Task 8.

Verification:

```bash
cd backend
go test ./internal/api ./internal/probe -run 'Probe' -count=1
```

Result: passed.

### Done: Task 8 Monitor Cycle Control Reducer Integration

- Integrated account control state transitions into `internal/monitor.Service`.
- Monitor cycles now load existing account control states and latest probe rounds.
- Accounts with persisted control state are governed by the control reducer for this cycle.
- Managed accounts can generate automatic control actions from reducer output.
- Observe-only accounts still update control counters/state but produce no actuator action.
- Monitor-disabled accounts are skipped without mutating counters.
- Existing score-driven decision actions are filtered for accounts that already have control state, preventing legacy score decisions from overriding control-state contracts.
- Reducer event types are persisted as account-scoped audit events.

Verification:

```bash
cd backend
go test ./internal/monitor -run 'Control|Managed|Recovery' -count=1
go test ./internal/monitor ./internal/api -count=1
```

Result: passed.

### Done: Task 9 Actuator Managed Guard

- Added managed-state guard before actuator performs non-dry-run writes.
- Automatic writes are allowed only when `control.CanApplyAutomaticAction` returns true.
- Accounts without control state, monitor disabled, observe-only, or manual paused are skipped for real actuator writes.
- Skipped automatic actions record result errors and emit `actuator_action_skipped_unmanaged` audit events when the backing store supports events.
- Dry-run behavior remains preview-only and does not require managed state.
- Updated API actuator tests to explicitly seed managed control state before canary/auto writes.

Verification:

```bash
cd backend
go test ./internal/actuator -run 'Apply.*Managed|SkipsAutomatic|AllowsAutomatic|Canary' -count=1
go test ./internal/actuator ./internal/api ./internal/monitor -count=1
```

Result: passed.

### Done: Task 10 Control Dashboard API and Metrics

- Added account control dashboard endpoint:
  - `GET /api/sites/{siteID}/control-dashboard`
- Dashboard metrics include:
  - total accounts
  - monitor-enabled accounts
  - managed accounts
  - healthy accounts
  - degraded accounts
  - temp-unschedulable accounts
  - disabled-by-pool accounts
  - recovering accounts
  - unmanaged accounts
- Dashboard response also includes recent events and problem account summaries.
- Added frontend `buildControlDashboardCards` helper with Chinese card labels for the control dashboard.

Verification:

```bash
cd backend
go test ./internal/api -run 'ControlDashboard|AccountControl' -count=1

cd ../frontend
npm test
```

Result: passed.

### Done: Task 11 SMTP Alert Channel

- Added SMTP alert dispatcher support beside the existing webhook channel.
- Added SMTP channel config fields under `AlertChannelRecord.Config`.
- SMTP dispatcher builds email subjects from event level/title and body from event message.
- Alert delivery audit continues through existing `AlertDeliveryRecord` persistence.
- Alert channel API now accepts `type=smtp` with `config`.
- SMTP channel responses redact `config.password` and expose `password_configured=true`.
- Added alert channel test-send endpoint:
  - `POST /api/sites/{siteID}/alert-channels/{channelID}/test`
- Passwords are not returned by list/create responses; storage encryption remains a future hardening step if required.

Verification:

```bash
cd backend
go test ./internal/alert ./internal/api ./internal/storage -run 'SMTP|Alert|AlertChannel|AlertDelivery' -count=1
```

Result: passed.

### Done: Task 12 Frontend Account Control Workbench

- Added account control data loading:
  - `/api/sites/{siteID}/account-controls`
  - `/api/sites/{siteID}/control-dashboard`
- Added account control dashboard cards to the Accounts page.
- Added account control table with monitor toggle, managed toggle, state, platform, account, group, priority, rate multiplier, probe status, counters, policy, and manual probe action.
- Added account control action handlers:
  - update monitor/managed state through `PUT /account-controls/{accountID}`
  - run manual account probe through `POST /accounts/{accountID}/probe`
- Expanded policy form fields for dispatch-control strategy configuration.
- Added SMTP alert channel form fields and frontend payload builder support.
- Alert channel list now displays SMTP target summaries.

Verification:

```bash
cd frontend
npm test
npm run build
```

Result: passed.

### Done: Task 13 E2E Account Control Lifecycle Coverage

- Extended E2E smoke coverage for the dispatch-control lifecycle:
  - create a global control policy with failure threshold 2, recovery threshold 2, two probe models, and minimum one successful model
  - enable one account as monitored and managed
  - enable a second account as monitor-only/unmanaged
  - run failed probe rounds through the real account probe API
  - run monitor cycles with `apply_mode=auto`
  - assert only the managed account receives a real temporary-unschedulable write
  - wait for ejection TTL expiry, run successful recovery probe rounds, and assert the recover action and audit event
  - verify SMTP alert channel config redacts passwords without requiring a real SMTP server
- Added mock sub2api support for:
  - OpenAI-compatible `/v1/chat/completions` probe success/failure
  - scheduling-state update recording
  - recover/clear-error/clear-rate-limit recording
- Fixed contract gaps exposed by E2E:
  - `/api/local-site/sync`, `/api/local-site/inventory`, and `/api/local-site/health` now preserve legacy smoke compatibility
  - monitor cycles can resolve the configured local site
  - expired `temp_unschedulable` and `temporarily_disabled` states enter `recovering`
  - recovering accounts remain `recovering` until `recovery_success_threshold` is reached
  - monitoring-policy default filling no longer overwrites user-facing flat fields such as `failure_threshold`

Verification:

```bash
cd backend
go test ./internal/api -run 'LocalSite|RunMonitorCycle|AccountControl' -count=1
go test ./internal/control ./internal/monitor -run 'Recovering|ExpiredTempUnschedulable' -count=1
go test ./internal/api -run 'CreatesControlPolicyWithUserFacingFields|MonitoringPolicy' -count=1
go test ./internal/policy ./internal/control -count=1

cd ..
npm run test:e2e
```

Result: passed.

### Done: Task 14 Account Control Documentation

- Added `docs/account-control.md` with:
  - operator workflow from local-site configuration through sync, global strategy creation, monitor-only mode, managed mode, dashboard/event review, SMTP setup, pause, and rollback
  - state machine mermaid contract
  - managed automatic-write guard contract
  - multi-model probe round contract
  - E2E runtime verification command and coverage summary
- Updated `README.md` current scope with account control state, monitor-only/managed mode, multi-model probe rounds, control dashboard, and SMTP alert channels.
- Updated the README smoke-test summary to include managed ejection/recovery and unmanaged no-write protection.
- Updated `docs/completion-checklist.md` with account-control operator docs and refreshed E2E smoke evidence.

Verification:

```bash
cd account_pool_console
npm run test:e2e
```

Result: passed as part of Task 13 verification before documentation update; no code changes were made in this task.

### Done: Task 15 Full Verification, Runtime Smoke, and Review Fixes

- Ran the full verification matrix after the account-control refactor:
  - root package and frontend tests
  - backend Go tests with coverage profile
  - backend command builds
  - frontend static build
  - E2E smoke harness
  - release packaging
- Ran a real local server against the provided test data:
  - configured the real local site
  - tested local site connection
  - synced real inventory
  - read health and account-control dashboard
  - created a runtime control policy
  - enabled one account in monitor-only mode
  - tested upstream login and upstream sync against the provided upstream site
- Review finding fixed:
  - monitor cycles were reprocessing the same latest probe run when no newer probe existed
  - this could artificially increase consecutive failure/success counters across repeated monitor cycles
  - added `LastProbeAt` based duplicate-probe guarding and regression coverage
- Review-adjacent API cleanup:
  - local-site sync compatibility now returns `400` for missing source factory/source instead of `500`
  - local-site inventory/health compatibility route tests now match the restored runtime behavior

Verification:

```bash
cd account_pool_console
npm test
npm run test:e2e
npm run package -- --component all

cd backend
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
go test ./internal/monitor ./internal/api -run 'DoesNotProcessSameProbeRunTwice|LocalSiteCompatibilityInventoryAndHealthRoutes|RunMonitorCycle' -count=1

cd ../frontend
npm run build
```

Result: passed.

Coverage note:

- Backend `go tool cover -func=coverage.out` reported total statement coverage of 58.8%.
- The project does not currently enforce a coverage threshold. The lower overall coverage is recorded as residual test-depth risk rather than hidden.

Runtime smoke result:

- Local connection succeeded with 50 accounts.
- Real inventory sync returned 50 accounts and 12 groups.
- Health returned 50 accounts.
- Account control dashboard returned 50 total accounts and 1 monitor-enabled account after a monitor-only toggle.
- Upstream login succeeded.
- Upstream sync returned 9 groups, 6 API keys, and available credit from the upstream API.

## 2026-06-26

Completed the first implementation slices from `docs/plans/2026-06-26-mikiko-pool-design.md`.

### Done: P0 Foundation

- Created an independent `backend` Go module.
- Added `internal/sub2api` adapter for existing sub2api Admin API:
  - `GET /api/v1/admin/accounts`
  - `GET /api/v1/admin/groups`
  - `GET /api/v1/admin/accounts/:id/models`
- Added domain inventory model and platform summaries.
- Added inventory service for converting synced snapshots into internal inventory.
- Added `cmd/mikiko-pool-sync` CLI for manual sync checks.

### Done: P0 Persistence and API

- Added `domain.Site` model for managed sub2api sites.
- Added file-backed local storage for:
  - managed sites
  - latest inventory snapshots
- Added API server:
  - `POST /api/sites`
  - `GET /api/sites`
  - `POST /api/sites/{id}/sync`
  - `GET /api/sites/{id}/inventory`
- Added `cmd/mikiko-pool-server` for local API runtime.

### Done: P1 Health Core

- Added passive-first health scoring model:
  - enough usage/error samples use passive traffic source
  - missing samples keep prior score with optional decay
  - stale accounts are marked as needing idle fallback probe
  - disabled/unschedulable accounts score as disabled
- Added OpenAI-compatible probe adapter:
  - builds `/v1/chat/completions` probe requests
  - parses successful text responses
  - parses upstream error messages
- Added health API:
  - `GET /api/sites/{id}/health`
- Added passive signal ingestion from existing sub2api Admin API:
  - `GET /api/v1/admin/usage`
  - `GET /api/v1/admin/ops/errors`
- Wired health API to account-level passive signals, so accounts with enough recent traffic are scored from real success/error samples instead of empty fallback signals.
- Ops errors are treated as optional: when Ops monitoring is unavailable, Mikiko Pool still returns usage-only health signals instead of requiring sub2api changes.
- Added probe runner for OpenAI-compatible targets:
  - executes `/v1/chat/completions` probe requests
  - parses operational and failed responses
  - records latency
- Added file-backed latest probe result storage.
- Added manual probe API:
  - `POST /api/sites/{id}/probe`
  - accepts explicit `account_id`, `platform`, `base_url`, `api_key`, and `model`
  - persists the latest result for the account
- Health API now includes `last_probe` when a probe result exists.

### Done: P1 Shadow Decisions

- Added default decision policy:
  - stability-first shadow mode
  - priority rebalance buckets
  - degraded/suspect/ejected action mapping
  - temporary unschedulable TTL recommendation
- Added decision engine that combines:
  - account inventory
  - passive health score/state
  - latest probe result
- Added shadow-mode decision API:
  - `POST /api/sites/{id}/decisions/run`
  - returns recommended actions only
  - does not write back to sub2api
- Added cost-aware decision rebalance:
  - decision engine supports `stability_first` and `cost_first`
  - `POST /api/sites/{id}/decisions/run` accepts `mode` and `healthy_priority_buckets`
  - API derives account costs from stored upstream key/group costs
  - cost-first sorts healthy accounts by lowest cost first, then stability score
  - stability-first sorts healthy accounts by stability score first, then cost

### Done: P2 Audit Groundwork

- Added file-backed decision plan persistence:
  - generated plans receive stable `plan_*` IDs
  - actions are stored with current/target priority and reason fields
- Added file-backed event audit records.
- `POST /api/sites/{id}/decisions/run` now persists the generated shadow plan and records a `decision_generated` event.
- Added event list API:
  - `GET /api/sites/{id}/events`
  - returns latest site events in reverse chronological order
- Added actuator apply groundwork:
  - `POST /api/sites/{id}/actuator/apply`
  - supports `dry_run`, `canary`, and `auto` modes
  - `dry_run` records before/after diffs without calling sub2api
  - `canary` applies only the first planned action
  - idempotency keys return the original run instead of applying twice
- Added actuator rollback groundwork:
  - `POST /api/sites/{id}/actuator/rollback`
  - restores priority from saved before snapshots
  - records `actuator_rolled_back` audit events
- Added Mikiko Pool-owned temporary ejection restore schedules:
  - `temp_unschedulable` actuator actions save a pending restore schedule with TTL
  - `POST /api/sites/{id}/actuator/restore-due` processes due schedules
  - due restores call the existing sub2api Admin API priority update adapter
  - restored and failed schedules are marked in Mikiko Pool storage
- Added lightweight restore scheduler:
  - `internal/scheduler` periodically processes due restore schedules for all managed sites
  - `cmd/mikiko-pool-server` enables it by default
  - configurable with `-restore-scheduler` / `MIKIKO_POOL_RESTORE_SCHEDULER`
  - configurable interval with `-restore-interval` / `MIKIKO_POOL_RESTORE_INTERVAL`
- Added sub2api Admin API priority update adapter:
  - `PUT /api/v1/admin/accounts/:id`
  - payload is limited to `priority`
  - no sub2api backend/frontend/deploy files were changed

### Done: P3 Upstream Cost and Balance Groundwork

- Added `internal/upstream` cost and balance calculations:
  - `key_cost_cny_per_usd = recharge_ratio_cny_per_usdt * group_rate_multiplier`
  - weighted burn rate uses 1h/6h/24h inputs with 0.5/0.3/0.2 weights
  - ETA level is `unknown`, `ok`, `warning`, `critical`, or `emergency`
- Added file-backed upstream records:
  - upstream keys
  - cost snapshots
  - balance samples
- Added site-scoped APIs:
  - `POST /api/sites/{id}/upstream-keys`
  - `GET /api/sites/{id}/upstream-keys`
  - `POST /api/sites/{id}/balance-samples`
  - `GET /api/sites/{id}/balance`
- Added existing Admin API balance sync adapter:
  - `sub2api.Client.FetchBalanceSample` calls `GET /api/v1/admin/usage/stats?period=today`
  - requires existing `remaining_balance_credits` and/or `remaining_subscription_credits` fields
  - uses `today_actual_cost` or `total_actual_cost` as a conservative burn-rate input
  - `POST /api/sites/{id}/balance/sync` stores the synced sample
  - when remaining fields are unavailable, the adapter returns a clear error and manual balance samples remain the fallback
- Added group cost config sync through existing Admin asset APIs:
  - `POST /api/sites/{id}/upstream-keys/sync-groups`
  - reuses existing `GET /api/v1/admin/groups` through the asset snapshot adapter
  - requires an operator-supplied `recharge_ratio_cny_per_usdt`
  - creates or updates one `api_group_sync` upstream cost record per group
  - records cost snapshots only when a group cost is first seen or changed
- Added monitoring policy persistence groundwork:
  - `POST /api/sites/{id}/policies`
  - `GET /api/sites/{id}/policies`
  - supports global/platform/group/account scope fields
  - fills missing fields with passive-first defaults from the design
  - preserves explicit empty probe model lists, so child policies can mean "no model restriction"
- Added monitoring policy resolver:
  - `GET /api/sites/{id}/policies/resolve?platform=...&group_id=...&account_id=...`
  - resolves policies by precedence: global, platform, group, account
  - returns the resolved policy plus matched policy IDs for operator explainability
  - stores `configured_fields` metadata so child policies override only fields explicitly submitted by operators
- Wired saved global monitoring policy into decision runs:
  - `POST /api/sites/{id}/decisions/run` uses the saved global policy by default
  - request body fields such as `mode` and `healthy_priority_buckets` remain explicit per-run overrides
  - monitoring policies now persist `healthy_priority_buckets`
- Added event suppression groundwork for alert-center behavior:
  - repeated same-site, same-account, same-type alert events within 10 minutes are merged
  - merged events expose `suppressed_count` and `last_seen_at`
  - recovery events are never suppressed, matching the design requirement that recovery broadcasts remain visible
- Added webhook alert channel groundwork:
  - `POST /api/sites/{id}/alert-channels`
  - `GET /api/sites/{id}/alert-channels`
  - `POST /api/sites/{id}/alerts/dispatch`
  - `internal/alert` delivers active webhook channels with event payloads
  - dispatch is currently manual by event ID; automatic broadcast from event creation remains a later scheduler/API integration step
- Added alert delivery audit history:
  - alert dispatch stores one delivery record per active webhook channel
  - `GET /api/sites/{id}/alert-deliveries` returns newest delivery records
  - delivery records include event ID, channel ID/name/type, success flag, HTTP status code, and error message
- Added automatic webhook dispatch for balance-low alert events:
  - `POST /api/sites/{id}/balance-samples` now broadcasts generated `balance_low` events to active webhook channels
  - automatic delivery uses the same delivery audit path as manual dispatch
  - manual `POST /api/sites/{id}/alerts/dispatch` remains available for replay and testing
- Tightened automatic dispatch and event suppression integration:
  - `SaveEvent` now returns the saved event plus whether a new record was created
  - automatic broadcast only runs for newly created events
  - duplicate events suppressed within the 10 minute window update event metadata but do not send another webhook
- Upstream key plaintext sync is intentionally still not implemented because existing Admin API coverage and key-reveal safety need to be confirmed first.
- No sub2api backend/frontend/deploy files were changed.

### Verification

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

Latest verification after P3 upstream cost, balance, and existing Admin API balance sync groundwork:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

Latest verification after P3 group cost sync:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

Latest verification after monitoring policy persistence:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

Latest verification after event suppression:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

Latest verification after monitoring policy resolver:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

Latest verification after webhook alert channel dispatch:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

Latest verification after alert delivery audit history:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

Latest verification after automatic balance-low alert dispatch:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

Latest verification after duplicate alert suppression dispatch guard:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

Latest verification after cost-first/stability-first decision rebalance:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

Latest verification after saved global policy decision integration:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

Runtime smoke test:

```bash
./mikiko-pool-server -addr 127.0.0.1:18090 -state /tmp/mikiko-pool-state-test.json
curl -sS http://127.0.0.1:18090/api/sites
curl -sS -X POST http://127.0.0.1:18090/api/sites \
  -H 'Content-Type: application/json' \
  --data '{"name":"Local","base_url":"http://localhost:3000","admin_token":"secret","role":"local"}'
```

Result: passed; API response does not expose `admin_token`.

### Done: System Protection Groundwork

- Added optional Mikiko Pool API admin token protection:
  - `cmd/mikiko-pool-server` accepts `-admin-token`
  - `MIKIKO_POOL_ADMIN_TOKEN` can provide the same value
  - when configured, every API request must include `Authorization: Bearer <token>`
  - when empty, local/dev open access remains unchanged
- Added API regression coverage for:
  - missing token returns 401
  - wrong token returns 401
  - unsupported auth scheme returns 401
  - correct bearer token allows the request
  - empty token keeps open access

### Done: Recover Actuator Groundwork

- Added recover-action execution to the actuator service:
  - `recover` actions call a dedicated target recovery method instead of changing account priority
  - rollback skips already-applied recover actions because there is no safe inverse operation
- Added existing sub2api Admin API adapter support for account recovery:
  - `POST /api/v1/admin/accounts/:id/recover-state`
  - `POST /api/v1/admin/accounts/:id/clear-error`
  - `POST /api/v1/admin/accounts/:id/clear-rate-limit`
- Added API coverage to ensure `/actuator/apply` can apply recover plans through the actuator target.

Latest verification after system protection and recover actuator groundwork:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

### Done: Platform Probe Adapter Groundwork

- Added a common probe adapter interface and generic runner path.
- Kept the existing OpenAI-compatible probe behavior through the generic runner.
- Added Anthropic/Claude probe support:
  - builds `POST /v1/messages`
  - sends `x-api-key` and `anthropic-version`
  - parses `content[].text`
- Added Gemini probe support:
  - builds `POST /v1beta/models/{model}:generateContent`
  - sends API key through `x-goog-api-key`
  - parses candidate content parts
- Wired manual probe API platform routing for:
  - `openai`
  - `openai_compatible`
  - `anthropic`
  - `claude`
  - `gemini`

Latest verification after platform probe adapter groundwork:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

### Done: Low-Token Probe Decision Groundwork

- Extended health evaluation to keep the passive-first behavior explicit:
  - enough real usage/error samples use passive scoring and do not request probes
  - missing samples keep prior/default score with optional decay
  - idle accounts request low-frequency fallback probes when probe policy is enabled
  - `suspect`, `degraded`, `ejected`, and `recovering` accounts request confirmation/recovery probes when passive samples are insufficient
- Added `probe.enabled` handling to the health policy path:
  - saved global monitoring policy now feeds the health API
  - `probe.enabled=false` disables automatic probe requests
- Preserved the existing decision path while making it use the same site health policy as the health API.

Latest verification after low-token probe decision groundwork:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

### Done: Account-Group Health Mirror Groundwork

- Added account-group health records to the inventory model:
  - account ID/name
  - group ID/name
  - platform
  - score and health state
  - group-rate cost placeholder
  - recent success/error counters
  - probe success-rate placeholder
- `BuildInventory` now creates one account-group health mirror per account/group relation.
- Health API now returns `account_groups` alongside account and platform health.
- Health API refreshes account-group score, health state, and recent passive success/error counters from the current account health calculation.
- This keeps the first version account-level for actions while exposing the group dimension required by the design.

Latest verification after account-group health mirror groundwork:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

### Done: Upstream Key Secret Storage Groundwork

- Added `internal/secret` AES-GCM sealer:
  - master key must be 16, 24, or 32 bytes
  - encrypted values use an explicit `aesgcm:v1:` prefix
  - helper derives key prefix/suffix for display without keeping plaintext visible
- Added optional runtime secret configuration:
  - `cmd/mikiko-pool-server -secret-key`
  - `MIKIKO_POOL_SECRET_KEY`
- Extended upstream key records with:
  - `key_suffix`
  - `key_plaintext_encrypted`
- `POST /api/sites/{id}/upstream-keys` can now accept `key_plaintext` only when a sealer is configured.
- Plaintext is never returned in API responses or stored directly in the file state.
- Existing manual cost records without plaintext still work using `key_prefix`.
- Full upstream key create/reveal/push sync remains a later slice because it depends on confirming safe existing sub2api Admin API coverage.

Latest verification after upstream key secret storage groundwork:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

### Done: Audited Upstream Key Reveal Groundwork

- Added store lookup for a single upstream key by ID.
- Added `POST /api/sites/{site_id}/upstream-keys/{key_id}/reveal`.
- Reveal requires:
  - key belongs to the requested site
  - encrypted plaintext exists
  - Mikiko Pool secret sealer is configured
- Reveal decrypts and returns plaintext only in the explicit reveal response.
- Reveal writes an `upstream_key_revealed` warning-level audit event with key metadata but without plaintext.
- This satisfies the security model's "explicit reveal only" groundwork while leaving cross-site key creation/push sync for a later Admin API integration slice.

Latest verification after audited upstream key reveal groundwork:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

### Done: Upstream Key Account Link Groundwork

- Added upstream key to local account link records:
  - site ID
  - upstream key ID
  - local account ID/name
  - link status
  - timestamps
- Link persistence is idempotent for the same `site_id + upstream_key_id + account_id`.
- Added APIs:
  - `POST /api/sites/{site_id}/upstream-keys/{key_id}/links`
  - `GET /api/sites/{site_id}/upstream-keys/{key_id}/links`
- Link API validates the upstream key belongs to the requested site.
- Link API writes an `upstream_key_linked` audit event.
- This is groundwork for later credential push sync; it records the relationship without modifying sub2api accounts yet.

Latest verification after upstream key account link groundwork:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

### Done: Linked Account Key Push Sync Groundwork

- Added sub2api Admin API adapter support for credentials update:
  - `PUT /api/v1/admin/accounts/:id`
  - payload is limited to `credentials`
- Extended actuator target contract with `UpdateAccountCredentials`.
- Added `POST /api/sites/{site_id}/upstream-keys/{key_id}/sync-linked-accounts`.
- Sync behavior:
  - validates key belongs to site
  - requires encrypted plaintext and configured secret sealer
  - decrypts plaintext only in memory
  - pushes `credentials.api_key` to each linked account through the existing Admin API target
  - marks successful links as `synced` with `last_synced_at`
  - records an `upstream_key_synced` audit event
- This implements push-sync groundwork without adding or changing any sub2api endpoint.

Latest verification after linked account key push sync groundwork:

```bash
cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Result: passed.

### Done: Monitor Cycle and Scheduler Groundwork

- Added `internal/monitor` service for one complete passive-first monitor cycle:
  - optional inventory sync through the existing sub2api Admin API adapter
  - passive signal fetch from existing usage/Ops sources
  - health evaluation using saved monitoring policy defaults
  - decision plan generation with saved cost data
  - optional actuator apply using existing dry-run/canary/auto modes
  - `monitor_cycle_completed` audit event with plan/apply summary
- Added manual API:
  - `POST /api/sites/{site_id}/monitor/run`
  - accepts `sync_inventory`, optional `apply_mode`, and optional `idempotency_key`
- Added optional background monitor scheduler:
  - iterates all managed sites
  - continues processing remaining sites if one site fails
  - aggregates site/action/apply/failure counts
  - wired into `cmd/mikiko-pool-server`
  - disabled by default with `MIKIKO_POOL_MONITOR_SCHEDULER=false`
  - configurable interval and apply mode through flags/env
- This keeps Mikiko Pool independent: it uses existing sub2api admin APIs only and does not add any sub2api endpoint, hot-path hook, or database field.

Latest verification after monitor cycle and scheduler groundwork:

```bash
cd backend
go test ./internal/monitor ./internal/scheduler ./internal/api
go build ./cmd/mikiko-pool-server
```

Result: passed.

### Done: Reversible Scheduling-State Actuator Actions

- Extended actuator snapshots beyond priority:
  - `status`
  - `schedulable`
  - `priority`
- Added scheduling-state updates to the actuator target contract.
- Added existing sub2api Admin API adapter support for account scheduling-state updates:
  - `PUT /api/v1/admin/accounts/:id`
  - payload can include `priority`, `status`, and `schedulable`
- `temp_unschedulable` actions now:
  - update target priority
  - set `schedulable=false`
  - keep `status=active`
  - save a restore schedule with priority plus active/schedulable restore state
- due restore processing now restores both priority and `schedulable=true`.
- `disable` actions now set `status=disabled` and `schedulable=false`.
- rollback restores the saved active/schedulable/priority snapshot for reversible scheduling-state actions.
- This still respects the independence boundary: no sub2api endpoint or database field was added.

Latest verification after reversible scheduling-state actuator actions:

```bash
cd backend
go test ./...
```

Result: passed.

### Done: Independent Static Console Groundwork

- Added `frontend` as an independent zero-dependency static console.
- Added frontend data helpers and tests for:
  - API URL joining
  - admin bearer token header generation
  - dashboard summary aggregation
  - platform account grouping
- Added console pages/sections matching the design's first management needs:
  - Dashboard
  - Sites
  - Account Health grouped by platform
  - Decision Preview
  - Upstream Keys
  - Recent Events
- Added operator actions wired to existing Pool API endpoints:
  - save API base URL/admin token locally
  - refresh all data
  - sync inventory
  - run dry-run monitor cycle
  - run decision preview
- Added a tiny static build script that copies `index.html` and `src` into `frontend/dist`.
- This keeps the console movable with Mikiko Pool and avoids adding dependencies to the original sub2api frontend projects.

Latest verification after independent static console groundwork:

```bash
cd frontend
npm test
npm run build
```

Result: passed.

### Done: Low-Token Batch Probe API and Console Action

- Added `POST /api/sites/{site_id}/probe/batch`.
- Batch probe behavior:
  - reads latest inventory
  - evaluates passive-first health using the saved site policy
  - probes only accounts currently marked `needs_probe`
  - supports optional platform filtering
  - requires encrypted upstream key plaintext linked to the local account
  - skips accounts with enough passive samples
  - skips accounts without linked encrypted keys and reports skip reasons
  - persists latest probe results per account
  - writes `batch_probe_completed` audit events
- Added console controls in Account Health:
  - platform selector
  - probe base URL input
  - Batch Probe button
  - last batch probe summary
- This follows the design's cost-control rule: real traffic remains primary, and active probes are used only as fallback for idle/recovery confirmation candidates.

Latest verification after low-token batch probe API and console action:

```bash
cd backend
go test ./internal/api -run TestServerBatchProbeRunsOnlyAccountsNeedingProbeWithLinkedEncryptedKeys
```

Result: passed.

### Done: Site Management Connection Test and Console Create Flow

- Fixed managed site admin token persistence in Mikiko Pool's own file store while keeping API responses redacted.
- `siteResponse` now exposes only `admin_token_configured`.
- Added `POST /api/sites/{site_id}/test-connection`:
  - calls the configured asset source
  - returns success/failure, discovered account count, group count, checked time, and token configured flag
  - does not persist inventory
  - writes a `site_connection_tested` audit event on successful checks
- Added console site management controls:
  - create site form with name/base URL/admin token/role
  - selected-site connection test button
  - site table token configured flag
  - last in-browser connection test result
- This completes the basic "from zero configure a site, verify it, then sync" operator path required by the console plan.

Latest verification after site management connection test and console create flow:

```bash
cd backend
go test ./internal/api -run 'TestServerSiteLifecycleAndManualSync|TestServerTestsSiteConnectionWithoutSavingInventory'

cd ../frontend
npm test
```

Result: passed.

### Done: Console Monitoring Policy Configuration Groundwork

- Added frontend `policyPayload` helper with tests:
  - trims name/scope/platform fields
  - includes platform only for platform-scoped policies
  - parses comma-separated healthy priority buckets into numbers
  - preserves explicit `probe.enabled=false`
  - maps idle probe threshold, max probe models, and failure TTL into backend policy fields
- Console now fetches `GET /api/sites/{site_id}/policies` with the rest of site-scoped data.
- Added Policies section to the static console:
  - policy list table
  - global/platform scope selector
  - mode selector (`stability_first` / `cost_first`)
  - healthy priority buckets
  - probe enabled toggle
  - idle probe threshold
  - max models per probe round
  - failure TTL
  - save button calling `POST /api/sites/{site_id}/policies`
- This makes the existing backend policy resolver usable from the operator console and supports the Shadow/Canary/Auto rollout path.

Latest verification after console monitoring policy configuration groundwork:

```bash
cd frontend
npm test
npm run build
```

Result: passed.

### Done: Console Actuator Apply and Rollback Controls

- Added tested frontend request helpers:
  - `actuatorApplyPayload` builds `plan_id`, `mode`, and idempotency key payloads for `POST /api/sites/{site_id}/actuator/apply`
  - `actuatorRollbackPayload` builds `run_id` payloads for `POST /api/sites/{site_id}/actuator/rollback`
- Extended Decision Preview into an execution panel:
  - shows the latest generated plan ID and action count
  - supports `dry_run`, `canary`, and `auto` apply modes
  - disables Apply until a decision plan exists
  - disables Rollback until the latest actuator run was actually applied
  - renders actuator run status, mode, action count, per-account applied flag, priority diff, and error details
- The console now covers the full operator loop for the current backend actuator surface: preview a plan, dry-run/canary/auto apply it, inspect results, and roll back the latest applied run.

Latest verification after console actuator apply and rollback controls:

```bash
cd frontend
npm test
npm run build
```

Result: passed.

### Done: Console Upstream Management UI

- Added tested frontend request helpers:
  - `upstreamKeyPayload` builds typed key create requests and prefers plaintext over prefix when provided
  - `upstreamGroupSyncPayload` builds group cost sync requests with numeric recharge ratio
  - `upstreamKeyLinkPayload` parses newline account links in `account_id, account name` format
- Extended the Upstream console section:
  - create upstream key form for platform, group, group rate, recharge ratio, prefix, and optional plaintext
  - group cost sync form using existing `POST /api/sites/{site_id}/upstream-keys/sync-groups`
  - selected upstream key picker
  - account-link textarea and link action for `POST /api/sites/{site_id}/upstream-keys/{key_id}/links`
  - linked account table with account ID, name, link status, and last sync time
  - sync linked accounts action for `POST /api/sites/{site_id}/upstream-keys/{key_id}/sync-linked-accounts`
- Plaintext reveal is intentionally not exposed in the console to reduce accidental key disclosure; the audited API remains available for explicit operator use.

Latest verification after console upstream management UI:

```bash
cd frontend
npm test
npm run build
```

Result: passed.

### Done: Console Alert Channel and Delivery Audit UI

- Added tested frontend request helpers:
  - `alertChannelPayload` builds webhook channel create requests with safe `webhook`/`active` defaults
  - `alertDispatchPayload` trims event IDs for manual dispatch
- Console now fetches alert data with the selected site:
  - `GET /api/sites/{site_id}/alert-channels`
  - `GET /api/sites/{site_id}/alert-deliveries`
- Added Alerts section:
  - create webhook alert channel form
  - alert channel table with endpoint, status, and updated time
  - manual event dispatch by event ID through `POST /api/sites/{site_id}/alerts/dispatch`
  - delivery audit table with event ID, channel, success/failure, HTTP status, error, and created time
- Recent Events now shows the event ID so operators can copy it into manual dispatch.

Latest verification after console alert channel and delivery audit UI:

```bash
cd frontend
npm test
npm run build
```

Result: passed.

### Done: Console Policy Resolve Preview

- Added tested `policyResolvePath` frontend helper:
  - builds `GET /api/sites/{site_id}/policies/resolve`
  - encodes optional `platform`, `group_ids`, and `account_id`
  - omits empty context fields
- Extended the Policies console section:
  - platform/group/account context inputs
  - Resolve action calling the existing backend resolver endpoint
  - effective policy preview showing matched policy IDs, scope, mode, priority buckets, probe settings, failure action, and recovery action summary
- This gives operators a quick way to verify global/platform/group/account inheritance before enabling canary or auto apply.

Latest verification after console policy resolve preview:

```bash
cd frontend
npm test
npm run build
```

Result: passed.

### Done: Local E2E Smoke Harness

- Added root `mikiko-pool/package.json` with `npm run test:e2e`.
- Added `mikiko-pool/e2e/smoke.mjs`.
- The harness runs as a black-box local integration check:
  - builds `cmd/mikiko-pool-server`
  - builds the static console and verifies expected output files/content
  - starts a mock standard sub2api Admin API
  - starts the real Mikiko Pool API with a temporary state file, admin token, and secret sealer
  - creates a managed site and tests connection
  - syncs inventory and checks health
  - creates and resolves a monitoring policy
  - generates a decision plan and dry-runs actuator apply
  - syncs group cost records
  - creates encrypted upstream key plaintext, links it to a local account, and syncs credentials through the mock Admin API
  - creates a webhook alert channel, manually dispatches an event, and verifies delivery audit
- This gives the project a repeatable end-to-end smoke gate before the later full E2E/review pass.

Latest verification after local E2E smoke harness:

```bash
cd account_pool_console
npm run test:e2e
```

Result: passed.

### Done: Actuator Run History API and Console

- Added file-store actuator run listing:
  - `ListActuatorRuns(site_id, limit)`
  - returns site-scoped runs newest-first by `created_at`
  - supports limit trimming
- Added API endpoint:
  - `GET /api/sites/{site_id}/actuator/runs?limit=50`
  - returns saved actuator run records with before/after snapshots and per-action errors
- Extended the console Decisions section:
  - fetches recent actuator runs with selected-site data
  - shows run ID, plan ID, mode, status, action count, error count, and created time
  - supports mode/status filters
- Extended E2E smoke to verify the actuator run history endpoint after dry-run apply.

Latest verification after actuator run history API and console:

```bash
cd backend
go test ./internal/storage -run TestFileStoreListsActuatorRunsNewestFirst
go test ./internal/api -run TestServerRunDecisionsReturnsShadowPlan

cd ../frontend
npm test
npm run build

cd ..
npm run test:e2e
```

Result: passed.

### Done: Console Balance Monitor Controls

- Added tested `balanceSamplePayload` frontend helper:
  - parses available credit and 1h/6h/24h burn-rate values as numbers
  - defaults source to `manual`
- Extended Dashboard with Balance Monitor controls:
  - manual available credit and burn-rate sample form
  - source selector (`manual`, `api`, `derived`)
  - `Save Sample` action calling `POST /api/sites/{site_id}/balance-samples`
  - `Sync API Balance` action calling `POST /api/sites/{site_id}/balance/sync`
  - latest sample details for source, level, weighted burn per hour, ETA, and sample time
- Extended E2E smoke to create a manual balance sample and verify latest-balance retrieval.

Latest verification after console balance monitor controls:

```bash
cd frontend
npm test
npm run build

cd ..
npm run test:e2e
```

Result: passed.

### Done: Rollback Current-State Conflict Guard

- Added optional actuator target snapshot interface:
  - `CurrentAccountSnapshot(ctx, account_id)`
  - rollback uses it only when the configured target supports it
  - if no current snapshot is available, rollback keeps the previous best-effort behavior
- Rollback now checks that the current account state still matches the actuator run's applied `after` snapshot before writing the saved `before` snapshot back.
- If current state differs, rollback records a failed action with a conflict message and does not overwrite the account.
- Added sub2api adapter support for reading current account snapshots through existing `GET /api/v1/admin/accounts/{id}` when available.
- Extended E2E mock sub2api to support the single-account read endpoint.

Latest verification after rollback current-state conflict guard:

```bash
cd backend
go test ./internal/actuator ./internal/sub2api ./internal/api ./internal/storage

cd ..
npm run test:e2e
```

Result: passed.

### Done: Standalone Release Packaging and Deployment Docs

- Added root package scripts:
  - `npm test` runs root script tests plus frontend tests
  - `npm run package` builds release artifacts
- Added release utility tests for target normalization, artifact naming, and release layout.
- Added `scripts/package-release.mjs`:
  - supports `--component backend`, `--component console`, or `--component all`
  - supports explicit `--goos` and `--goarch`
  - builds `mikiko-pool-server` and `mikiko-pool-sync`
  - builds the static console
  - writes archives into `dist/release`
  - keeps backend and console artifacts independent for separate deployment
- Added `docs/deployment.md`:
  - standalone build commands
  - backend directory layout
  - runtime environment variables
  - systemd unit example
  - nginx static console/reverse proxy example
  - upgrade notes
  - migration note for copying only `mikiko-pool/` into a future standalone repository
- Updated README progress checklist and release instructions.

Latest verification after standalone release packaging and deployment docs:

```bash
cd account_pool_console
npm test
npm run package -- --component all
```

Result: passed.

### Done: Design Completion Checklist

- Added `docs/completion-checklist.md`.
- The checklist maps the original design to implementation status:
  - hard independence boundaries
  - P0 read-only observability
  - P1 probe/passive/policy/shadow decisions
  - P2 actuator/recovery/rollback/alerts
  - P3 upstream/cost/balance
  - P4 console
  - runtime, packaging, and verification
- It explicitly marks partial items constrained by existing sub2api Admin API availability, such as direct remote API key creation and deeper balance/concurrency reads.
- It defines the final exit work: full verification, structured code review, fix all Block/P1/P2 findings, repeat review, and confirm no non-`mikiko-pool/` files changed.

### Next

Continue with the next independent implementation slices:

1. Fill any checklist gaps that are still practical through existing sub2api Admin APIs.
2. Run a structured code review pass once feature surface is closer to complete.
3. Fix all Block/P1/P2 review findings before final completion.

### Done: Review Fixes for Policy Semantics

- Fixed console policy payload semantics:
  - `policyPayload` no longer sends `probe.enabled` unless the caller marks the probe switch as explicitly configured.
  - The current console form still marks its probe switch as explicit, so user changes remain effective.
  - Added frontend regression coverage for omitted versus explicit probe-enabled fields.
- Fixed API-side passive signal query windows:
  - health, decision, and batch probe paths now use the resolved `passive_detection.window_seconds` value.
  - this makes manual console previews consistent with scheduled monitor cycles.
  - Added backend regression coverage for a configured 900-second passive window.

Focused verification:

```bash
cd account_pool_console
node --test frontend/src/metrics.test.js

cd backend
go test ./internal/api -run 'TestServerHealthUsesConfiguredPassiveDetectionWindow|TestServerHealthDoesNotDisableProbeWhenPolicyLeavesProbeEnabledUnconfigured|TestServerHealthUsesSavedGlobalProbePolicy' -count=1
```

Result: passed.
