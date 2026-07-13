# Mikiko Pool Completion Checklist

This checklist maps `docs/plans/2026-06-26-mikiko-pool-design.md` to the standalone implementation in this repository.

Status values:

- `Done`: implemented and covered by focused tests or E2E smoke.
- `Partial`: implemented with explicit limits, usually because Mikiko Pool must not modify sub2api and can only use existing Admin APIs.
- `Pending`: still requires implementation or final review.

## Non-Negotiable Boundaries

| Requirement | Status | Evidence |
| --- | --- | --- |
| Keep Mikiko Pool independent and movable out of sub2api. | Done | Separate Go module at `backend/go.mod`, frontend package, root package scripts, `docs/deployment.md`. |
| Do not modify original sub2api backend/frontend/deploy code. | Done | The project is maintained in the independent `account_pool_console` repository and communicates with sub2api through APIs. |
| Use only existing sub2api Admin APIs. | Done | Adapter lives in `backend/internal/sub2api`; no sub2api routes or DB fields were added. |
| Avoid request-hot-path integration. | Done | All scheduling changes are via sidecar decisions and Admin API actuator writes. |

## P0: Read-Only Assets and Observability

| Requirement | Status | Evidence |
| --- | --- | --- |
| Project skeleton. | Done | `backend/cmd/*`, `frontend/*`, root package scripts. |
| Site management. | Done | `POST/GET /api/sites`, console Sites panel, connection test. |
| Account/group sync. | Done | `POST /api/sites/{id}/sync`, inventory service, sub2api paginated adapters. |
| Usage/Ops sync for passive signals. | Done | `FetchPassiveSignals`, health API, optional Ops 404 fallback. |
| Account health list. | Done | `GET /api/sites/{id}/health`, console Account Health by platform. |
| Basic stability score. | Done | `internal/health` scoring tests. |
| Basic cost calculation. | Done | `internal/upstream` cost tests, group sync, upstream key costs. |

## P1: Probe, Passive Cluster, Policy, Shadow Decision

| Requirement | Status | Evidence |
| --- | --- | --- |
| Probe Engine. | Done | OpenAI-compatible, Claude/Anthropic, Gemini adapters and tests. |
| Platform-specific probe grouping. | Done | Batch probe supports platform filter; console exposes platform selector. |
| Passive-first failure detection to reduce token cost. | Done | Health scoring and batch probe only probe `needs_probe` accounts. |
| Monitoring policies global/platform/group/account. | Done | Policy persistence/resolver, console policy create and resolve preview. |
| State machine / health states. | Done | Health states and decision action mapping in `internal/decision`. |
| Shadow mode decisions. | Done | `POST /api/sites/{id}/decisions/run`, persisted decision plans/events. |

## P2: Actuator, Recovery, Rollback, Alerts

| Requirement | Status | Evidence |
| --- | --- | --- |
| Actuator apply. | Done | Dry-run/canary/auto apply through existing Admin API target. |
| Priority rebalance. | Done | Decision engine and actuator tests. |
| Temporary unschedulable. | Done | Applies priority + `schedulable=false`; due restore scheduler restores state. |
| Disable action. | Done | Applies `status=disabled` + `schedulable=false`; rollback restores snapshot. |
| Recovery action. | Done | Calls existing recover/clear-error/clear-rate-limit APIs. |
| Rollback. | Done | Before/after snapshots, rollback API, console rollback. |
| Rollback conflict guard. | Done | Optional current account snapshot check before overwriting fields. |
| Alert events. | Done | Event store, duplicate suppression, recovery visibility. |
| Alert channels and delivery audit. | Done | Webhook channels, manual dispatch, balance-low auto dispatch, console Alerts. |

## P3: Upstream, Cost, Balance

| Requirement | Status | Evidence |
| --- | --- | --- |
| Upstream group/rate sync. | Done | `POST /upstream-keys/sync-groups`, console action. |
| Upstream key encrypted storage. | Done | AES-GCM secret sealer, key prefix/suffix metadata, no plaintext in list responses. |
| Audited plaintext reveal. | Done | Reveal API writes `upstream_key_revealed` event. |
| Link upstream key to local accounts. | Done | Link API and console linked-account UI. |
| Push key to linked local accounts. | Done | Existing Admin API `credentials.api_key` sync; E2E verifies mock update. |
| Create key through upstream sub2api API. | Partial | Operator-supplied plaintext and existing-key records are supported. Direct remote key creation depends on upstream Admin API availability and remains a safe-fallback/manual path. |
| Available concurrency read. | Partial | Not currently exposed by existing adapter; marked unavailable/manual rather than requiring sub2api changes. |
| Balance monitor and ETA. | Done | Manual samples, API stats sync where fields exist, weighted burn/ETA, console controls. |
| Deeper balance sync. | Partial | Uses existing usage stats fields when available; other sources remain manual/derived per design fallback. |

## P4: Console

| Requirement | Status | Evidence |
| --- | --- | --- |
| Dashboard. | Done | Metrics, stable accounts, balance monitor, recent events. |
| Sites. | Done | Create/test/sync/list. |
| Accounts. | Done | Platform grouped health and batch probe. |
| Policies. | Done | Create/list and resolve preview. |
| Decisions and actuator. | Done | Decision preview, apply, rollback, actuator run history filters. |
| Upstream management. | Done | Create key, sync groups, link accounts, sync linked accounts. |
| Alerts. | Done | Channels, manual dispatch, delivery audit. |

## Runtime, Packaging, Verification

| Requirement | Status | Evidence |
| --- | --- | --- |
| API server. | Done | `cmd/mikiko-pool-server`. |
| Manual sync CLI. | Done | `cmd/mikiko-pool-sync`. |
| Static console build. | Done | `frontend/scripts/build.mjs`. |
| E2E smoke harness. | Done | `e2e/smoke.mjs` covers site sync, health, policy resolve, decision dry-run, account-control ejection/recovery, unmanaged no-write protection, upstream sync/link/push, alerts, SMTP redaction, delivery audit, balance, console build. |
| Release packaging. | Done | `npm run package -- --component all --goos linux --goarch amd64`. |
| Standalone deployment docs. | Done | `docs/deployment.md`. |
| Account control operator docs. | Done | `docs/account-control.md` documents workflow, state machine, managed guard, probe rounds, SMTP alerts, pause, rollback, and E2E verification. |

## 2026-07-04 Realignment: Account Dispatch Control

| Requirement | Status | Evidence |
| --- | --- | --- |
| Account control state persistence. | Done | `AccountControlStateRecord`, FileStore/SQLiteStore save/get/list methods, `go test ./internal/storage -run 'AccountControlState' -count=1`. |
| Shared account control constants and managed-write guard. | Done | `internal/control/types.go`, reducer, monitor integration, actuator enforcement, `go test ./internal/control ./internal/monitor ./internal/actuator -count=1`. |
| User-facing control policy contract. | Done | `internal/control/policy.go`, monitoring-policy dispatch-control fields, API rejects success-rate fields, frontend emits flat control payload, `go test ./internal/api -run 'Policy|MonitoringPolicy' -count=1`, `npm test`. |
| Multi-model probe round aggregation. | Done | `ProbeRunRecord`, FileStore/SQLiteStore probe run methods, `internal/control/probe_round.go`, `go test ./internal/control ./internal/storage -run 'ProbeRun|ProbeRound' -count=1`. |
| Account-scoped probe round execution. | Done | `POST /api/sites/{id}/accounts/{accountID}/probe`, policy/account model selection, legacy latest-probe compatibility, `go test ./internal/api ./internal/probe -run 'Probe' -count=1`. |
| Account control reducer/state machine. | Done | `internal/control/reducer.go`, `go test ./internal/control -run Reducer -count=1`. |
| Account control API. | Done | `GET/PUT /api/sites/{id}/account-controls`, inventory/state merge, toggle audit events, `go test ./internal/api -run 'AccountControl' -count=1`. |
| Account control dashboard metrics. | Done | `GET /api/sites/{id}/control-dashboard`, frontend `buildControlDashboardCards`, `go test ./internal/api -run 'ControlDashboard|AccountControl' -count=1`, `npm test`. |
| Monitor-cycle control reducer integration. | Done | Monitor uses latest probe rounds and account control state, filters legacy actions for controlled accounts, `go test ./internal/monitor ./internal/api -count=1`. |
| Actuator managed guard. | Done | Non-dry-run actuator writes check `control.CanApplyAutomaticAction`; skipped writes emit `actuator_action_skipped_unmanaged`, `go test ./internal/actuator ./internal/api ./internal/monitor -count=1`. |
| SMTP alert channel. | Done | SMTP dispatcher, SMTP channel config with password redaction, channel test-send endpoint, `go test ./internal/alert ./internal/api ./internal/storage -run 'SMTP|Alert|AlertChannel|AlertDelivery' -count=1`. |
| Account control console workflow. | Done | Accounts page loads control APIs, renders control metrics/table, toggles monitor/managed, runs manual probes, policy/SMTP forms updated, `npm test`, `npm run build`. |
| E2E lifecycle coverage and real runtime verification. | Done | Task 13 E2E smoke covers managed failure ejection, unmanaged no-write protection, recovery action/event, local-site runtime path, and SMTP password redaction. Task 15 real runtime smoke connected to the provided local/upstream sites and verified inventory, health, dashboard, monitor-only toggle, upstream login, and upstream sync. |

## Final Exit Work Still Required

Final exit work completed on 2026-07-04:

1. Full verification ran:
   - `cd account_pool_console && npm test`
   - `cd backend && go test ./... -coverprofile=coverage.out`
   - `cd backend && go build ./cmd/mikiko-pool-sync && go build ./cmd/mikiko-pool-server`
   - `cd frontend && npm run build`
   - `cd account_pool_console && npm run test:e2e`
   - `cd account_pool_console && npm run package -- --component all`
2. Structured code review found one P1 issue: monitor cycles could reprocess the same latest probe run and inflate consecutive counters.
3. The P1 issue was fixed with `LastProbeAt` duplicate-probe guarding and regression coverage.
4. Review repeated after the fix; no remaining Block/P1/P2 findings were identified.
5. No non-`mikiko-pool/` source files were modified.

Residual risk:

- Backend total statement coverage is 58.8% from `go tool cover -func=coverage.out`; the project does not currently enforce a coverage threshold.
