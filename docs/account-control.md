# Account Control Operations

Mikiko Pool account control turns the project from a site/upstream configuration console into a sidecar dispatch-control plane for a local sub2api station. It monitors local accounts, probes idle or failing accounts, records state transitions, and only writes automatic scheduling changes for accounts explicitly marked as managed.

## Operator Workflow

1. Configure the local site.

```bash
curl -X PUT http://127.0.0.1:8090/api/local-site \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD" \
  -H "Content-Type: application/json" \
  --data '{"name":"Local","base_url":"http://localhost:3000","admin_token":"<sub2api-admin-token>"}'
```

2. Sync local accounts and groups.

```bash
curl -X POST http://127.0.0.1:8090/api/local-site/sync \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD"
```

3. Create a global control strategy.

```bash
curl -X POST http://127.0.0.1:8090/api/sites/local/policies \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD" \
  -H "Content-Type: application/json" \
  --data '{
    "name":"Global control",
    "scope":"global",
    "check_interval_seconds":300,
    "recovery_check_interval_seconds":300,
    "failure_threshold":2,
    "recovery_success_threshold":2,
    "models":["gpt-4o-mini","gpt-4.1-mini"],
    "max_models_per_round":2,
    "min_success_model_count":1,
    "request_timeout_ms":15000,
    "latency_threshold_ms":10000,
    "failure_action":{"type":"temp_unschedulable","duration_seconds":300}
  }'
```

Do not send `min_success_rate` or `min_model_success_rate`. The control contract uses `min_success_model_count` so model-round pass/fail rules are deterministic.

4. Enable monitor-only mode for accounts that should be observed but not changed automatically.

```bash
curl -X PUT http://127.0.0.1:8090/api/sites/local/account-controls/11 \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD" \
  -H "Content-Type: application/json" \
  --data '{"monitor_enabled":true,"managed":false}'
```

5. Enable managed mode only for accounts that Mikiko Pool may automatically clear, disable, or recover through existing sub2api Admin APIs.

```bash
curl -X PUT http://127.0.0.1:8090/api/sites/local/account-controls/10 \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD" \
  -H "Content-Type: application/json" \
  --data '{"monitor_enabled":true,"managed":true}'
```

6. Run probes and monitor cycles.

```bash
curl -X POST http://127.0.0.1:8090/api/sites/local/accounts/10/probe \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD" \
  -H "Content-Type: application/json" \
  --data '{}'

curl -X POST http://127.0.0.1:8090/api/sites/local/monitor/run \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD" \
  -H "Content-Type: application/json" \
  --data '{"sync_inventory":false,"apply_mode":"dry_run","idempotency_key":"manual-cycle-1"}'
```

Use `dry_run` first. Switch to `auto` only after the dashboard, event audit, and actuator preview match expectations.

7. Read the control dashboard and account table.

```bash
curl http://127.0.0.1:8090/api/sites/local/control-dashboard \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD"

curl http://127.0.0.1:8090/api/sites/local/account-controls \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD"
```

The dashboard reports total accounts, monitored accounts, managed accounts, healthy accounts, degraded accounts, temp-unschedulable accounts, disabled accounts, recovering accounts, unmanaged accounts, recent events, and problem account summaries.

8. Inspect events and actuator history.

```bash
curl http://127.0.0.1:8090/api/sites/local/events \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD"

curl "http://127.0.0.1:8090/api/sites/local/actuator/runs?limit=20" \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD"
```

Every control-state mutation and automatic action should have an audit event. Key event types include `account_probe_round_failed`, `account_failure_threshold_reached`, `account_recovery_started`, `account_recovered`, `actuator_action_skipped_unmanaged`, `smtp_alert_sent`, and `smtp_alert_failed`.

9. Configure SMTP alerting.

```bash
curl -X POST http://127.0.0.1:8090/api/sites/local/alert-channels \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD" \
  -H "Content-Type: application/json" \
  --data '{
    "name":"Ops Mail",
    "type":"smtp",
    "status":"active",
    "config":{
      "host":"smtp.example.com",
      "port":587,
      "username":"ops",
      "password":"<smtp-password>",
      "from":"ops@example.com",
      "to":["dev@example.com"]
    }
  }'
```

API responses redact `config.password` and expose `password_configured=true`. Storage-level password encryption is not implemented in this pass.

10. Pause, roll back, or disable management.

Use manual pause when an operator is investigating an account and no automatic action should run.

```bash
curl -X PUT http://127.0.0.1:8090/api/sites/local/account-controls/10 \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD" \
  -H "Content-Type: application/json" \
  --data '{"manual_paused":true}'
```

Disable management but continue monitoring:

```bash
curl -X PUT http://127.0.0.1:8090/api/sites/local/account-controls/10 \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD" \
  -H "Content-Type: application/json" \
  --data '{"monitor_enabled":true,"managed":false,"manual_paused":false}'
```

Rollback a previously applied actuator run:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/local/actuator/rollback \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD" \
  -H "Content-Type: application/json" \
  --data '{"run_id":"run_1"}'
```

## State Machine Contract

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

State constants live in `backend/internal/control` and are reused by API, monitor, actuator guard, frontend display code, and tests.

## Managed Guard Contract

Automatic writes must pass this guard:

```go
func CanApplyAutomaticAction(state storage.AccountControlStateRecord) bool {
    return state.MonitorEnabled &&
        state.Managed &&
        !state.ManualPaused &&
        state.ControlState != ControlStateUnmanaged &&
        state.ControlState != ControlStateObserving
}
```

Expected behavior:

- `monitor_enabled=false`: no probe-driven mutation and no action.
- `monitor_enabled=true, managed=false`: state/events can be recorded, but actuator actions are suggestion-only.
- `managed=true`: automatic actions may apply only after the guard passes.
- `manual_paused=true`: no automatic action even if the account is managed.

## Probe Round Contract

Each account probe is a round with one or more model-level results.

```mermaid
flowchart TD
    A["Resolve effective policy"] --> B["Select request, policy, or account models"]
    B --> C["Run up to max_models_per_round probes"]
    C --> D["Classify each model result"]
    D --> E["HTTP or network error -> failed"]
    D --> F["Latency over latency_threshold_ms -> failed"]
    D --> G["Otherwise -> success"]
    E --> H["Aggregate result"]
    F --> H
    G --> H
    H --> I{"success_count >= min_success_model_count"}
    I -->|yes| J["round status = passed"]
    I -->|no| K["round status = failed"]
```

The reducer consumes the round status, not an individual model result.

## Runtime Verification

The smoke harness exercises the full account-control lifecycle:

```bash
cd account_pool_console
npm run test:e2e
```

It builds the backend and console, starts a real Mikiko Pool server, starts a mock sub2api Admin/OpenAI-compatible upstream, configures the local site, syncs inventory, creates a control policy, enables managed and monitor-only accounts, forces failed probes, verifies managed-only ejection writes, forces recovery probes, verifies recovery action/event creation, checks SMTP password redaction, and replays webhook alert delivery.
