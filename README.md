# Mikiko Pool

Mikiko Pool is the standalone monitoring and scheduling-control project maintained in the `account_pool_console` repository. It integrates with sub2api through its public Admin APIs and does not import or modify sub2api backend/frontend code.

## Current Scope

Implemented first P0/P1 slices and P2 actuator groundwork:

- Independent Go backend module under `backend`.
- Existing sub2api Admin API adapter for asset sync.
- Domain inventory model with platform summaries.
- Account-group health mirror, so multi-group accounts can later be evaluated without treating every group failure as whole-account failure.
- Inventory application service.
- Minimal CLI for manual sync verification.
- Passive-first health scoring with existing sub2api usage and Ops error signals.
- Low-token probe decisions:
  - enough passive samples do not trigger probes
  - idle accounts can request fallback probes
  - suspect/degraded/ejected/recovering accounts request confirmation or recovery probes when passive samples are insufficient
  - saved monitoring policy `probe.enabled=false` disables automatic probe requests
- Health API for account and platform summaries.
- Platform probe adapters for OpenAI-compatible, Anthropic/Claude, and Gemini targets.
- Low-token batch probe groundwork:
  - runs only accounts currently marked as `needs_probe`
  - can filter by platform
  - uses encrypted upstream keys linked to local accounts
  - skips accounts without linked encrypted keys instead of requiring sub2api changes
- Shadow-mode decision generation. It recommends actions but does not write back to sub2api.
- Decision rebalance can run in stability-first or cost-first mode. Cost-first uses recorded group/upstream-key costs when available.
- Monitor cycle service:
  - can sync inventory, evaluate passive health, generate a decision plan, and optionally run actuator apply in one cycle
  - exposes a manual API for operators to run a single cycle
  - includes an optional background scheduler, disabled by default, so production adoption can start in manual/shadow mode
- Account dispatch-control:
  - persists per-account control state with monitor, managed, manual pause, counters, and temporary ejection/recovery timers
  - supports monitor-only mode for observation without automatic writes
  - enforces a managed-account guard before any non-dry-run actuator write
  - runs account-scoped multi-model probe rounds and aggregates them with `min_success_model_count`
  - drives failure threshold, temporary unschedulable, recovering, and recovery threshold transitions
  - exposes account control list and control dashboard APIs for account totals, managed totals, degraded states, and problem accounts
- Decision plan persistence and event audit records.
- Reversible actuator apply groundwork:
  - dry-run mode returns before/after diffs without calling sub2api
  - canary mode applies the first planned priority update through the existing sub2api Admin API
  - idempotency keys prevent duplicate apply calls
  - rollback restores applied priority and scheduling-state changes from the saved before snapshot
  - rollback checks the current account snapshot first when the existing Admin API can provide it, and skips conflicting actions to avoid overwriting external/manual changes
  - temporary ejection actions update priority plus `schedulable=false`, then create Mikiko Pool-owned restore schedules
  - due restore schedules restore priority plus `schedulable=true`
  - disable actions update `status=disabled` and `schedulable=false`; rollback restores the saved active/schedulable snapshot
  - background restore scheduler processes due restore schedules automatically
  - recover actions call existing sub2api Admin APIs to recover account state and clear error/rate-limit state
- Upstream cost and balance groundwork:
  - upstream keys can be recorded with recharge ratio and group multiplier
  - upstream key plaintext can be accepted only when a Mikiko Pool secret key is configured; plaintext is stored as AES-GCM ciphertext with prefix/suffix metadata
  - upstream key plaintext can be explicitly revealed through an audited API when encrypted plaintext is available
  - upstream keys can be idempotently linked to one or more local account IDs as groundwork for later key push sync
  - linked accounts can be synced with encrypted upstream key plaintext through the existing sub2api Admin account update API
  - key cost is calculated as recharge ratio * group multiplier
  - cost snapshots are persisted when keys are saved
  - group cost configs can be synced from existing sub2api Admin groups without changing sub2api
  - balance samples calculate weighted burn rate, ETA, and alert level
  - balance sync can read existing sub2api Admin usage stats when remaining credit fields are available
- Monitoring policy groundwork:
  - site-scoped policies can be saved and listed
  - missing policy fields are filled with safe passive-first defaults
  - explicit empty probe model lists are preserved for "no model restriction" semantics
  - effective policy can be resolved for a platform/group/account context using scope precedence
  - decision runs use the saved global policy by default, with request fields as explicit overrides
- Event and alert groundwork:
  - site events are persisted and listed newest-first
  - duplicate account alert events are suppressed within a 10 minute window
  - recovery events are always recorded so operators can see restoration history
  - webhook alert channels can be saved and manually dispatched for an event
  - SMTP alert channels can be saved, tested, and redacted in API responses
  - alert delivery results are persisted for audit and troubleshooting
  - balance-low events are automatically dispatched to active webhook channels
  - automatic dispatch respects duplicate alert suppression and only broadcasts newly created events
- System protection groundwork:
  - Mikiko Pool API can require its own admin password from `MIKIKO_POOL_ADMIN_PASSWORD`
  - when no password is configured, local/dev open access is preserved
- Site model split and SQLite persistence:
  - only one local sub2api site is configured through `/api/local-site`
  - multiple upstream supplier sites are configured through `/api/upstream-sites`
  - production server defaults to SQLite at `MIKIKO_POOL_DB` / `-db`
  - deprecated JSON FileStore remains available with `-state` for compatibility and tests
  - upstream credentials and tokens stay in the backend store; frontend no longer saves site business configuration in localStorage
- Upstream supplier sync:
  - logs in with sub2api user email/password and refreshes tokens when possible
  - falls back to password login when refresh fails
  - syncs balance, available groups/rates, API Keys, and computes `CNY/USD` unit cost
  - emits events for balance low, group changes, API Key changes, auth failures, and sync failures
  - optional upstream sync scheduler scans due suppliers by `sync_enabled` and `sync_interval_seconds`
- Independent static console groundwork:
  - zero-dependency browser UI under `frontend`
  - connects to the Pool API with configurable base URL and browser-entered admin password
  - covers Dashboard, Local Site, Upstream Suppliers, Account Health, Policies, Decision Preview, Upstream Keys, Alerts, and Events
  - can add manual balance samples, sync balance through the configured Admin API, and show source/burn-rate/ETA details
  - can configure the single local site and run connection tests without exposing the local admin token
  - can add upstream supplier sites, test user login, trigger sync, and inspect balance/groups/API Keys
  - can create global/platform monitoring policies for mode, priority buckets, probe controls, and failure TTL
  - can resolve effective monitoring policies for a platform/group/account context to preview inheritance
  - can manually sync inventory, run dry-run monitor cycles, and generate decision previews
  - can apply the latest decision plan in `dry_run`, `canary`, or `auto` mode and roll back the latest applied actuator run
  - can inspect recent actuator run history with mode/status filters
  - can create upstream keys, sync group cost records, link upstream keys to local accounts, and push encrypted key plaintext to linked accounts
  - can create webhook alert channels, manually dispatch an event, and inspect alert delivery audit records
  - can configure account monitoring/management, run manual account probes, inspect control dashboard cards, and configure SMTP alert channels

## Run Tests

```bash
cd account_pool_console
npm test
npm run test:e2e

cd backend
go test ./...
go build ./cmd/mikiko-pool-sync
go build ./cmd/mikiko-pool-server
```

Run the local black-box smoke harness:

```bash
cd account_pool_console
npm run test:e2e
```

The E2E smoke harness builds the backend server, builds the static console, starts a mock standard sub2api Admin API plus OpenAI-compatible probe endpoint, starts the real Mikiko Pool API with a temporary state file, then verifies site sync, health, policy resolve, decision dry-run, managed account ejection/recovery, unmanaged no-write protection, upstream key sync/link/push, alert dispatch, SMTP redaction, delivery audit, and console build output.

## Build Release

```bash
cd account_pool_console
npm run package -- --component all --goos linux --goarch amd64
```

Release archives are written to `dist/release`. See [docs/deployment.md](docs/deployment.md) for standalone deployment, systemd, and nginx examples.

## Completion Tracking

The implementation-to-design mapping is maintained in [docs/completion-checklist.md](docs/completion-checklist.md). Account control operator workflow and contracts are documented in [docs/account-control.md](docs/account-control.md). These docs are intentionally separate from the progress log so final E2E and code review can audit remaining gaps against the original design.

## Manual Sync

```bash
cd backend
go run ./cmd/mikiko-pool-sync \
  -base-url http://localhost:3000 \
  -admin-token "$SUB2API_ADMIN_TOKEN"
```

The command prints a JSON summary containing synced account count, group count, and platform-level account health summary.

## Run API Server

```bash
cd backend
go run ./cmd/mikiko-pool-server \
  -addr 127.0.0.1:8090 \
  -db data/mikiko-pool.db \
  -secret-key "$MIKIKO_POOL_SECRET_KEY" \
  -restore-scheduler=true \
  -restore-interval=1m \
  -monitor-scheduler=false \
  -monitor-interval=5m \
  -monitor-apply-mode= \
  -upstream-sync-scheduler=true
```

Set `MIKIKO_POOL_ADMIN_PASSWORD` before starting the server to protect Mikiko Pool itself:

```bash
MIKIKO_POOL_ADMIN_PASSWORD="change-me" go run ./cmd/mikiko-pool-server \
  -addr 127.0.0.1:8090 \
  -db data/mikiko-pool.db
```

When the password is set, every API request must include `X-Admin-Password: <password>`. When it is empty, the API remains open for local development. This is separate from each managed sub2api site's `admin_token`, which is still used only to connect to that site.

`-secret-key` can also be provided through `MIKIKO_POOL_SECRET_KEY`. It must be 16, 24, or 32 bytes. When set, `POST /api/sites/{id}/upstream-keys` may accept `key_plaintext`; the API stores only AES-GCM ciphertext plus key prefix/suffix metadata.

`-monitor-scheduler` can also be provided through `MIKIKO_POOL_MONITOR_SCHEDULER`. It is disabled by default. When enabled, Mikiko Pool periodically syncs inventory, evaluates passive health, generates a decision plan, and optionally applies it with `-monitor-apply-mode` (`dry_run`, `canary`, or `auto`). Leave apply mode empty for plan/audit only.

## Run Console

The first console slice is a zero-dependency static frontend:

```bash
cd frontend
npm test
npm run build
```

For local use, open `frontend/index.html` in a browser, enter the Mikiko Pool admin password, then set the Pool API base URL in system settings if needed. A production deployment can serve `frontend/dist` as a static site.

### Local Site And Upstream Supplier API

Configure the single local site:

```bash
curl -X PUT http://127.0.0.1:8090/api/local-site \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD" \
  -H 'Content-Type: application/json' \
  --data '{"name":"Local","base_url":"http://localhost:3000","admin_token":"<admin-token>"}'
```

Test and sync the local site:

```bash
curl -X POST http://127.0.0.1:8090/api/local-site/test-connection \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD"

curl -X POST http://127.0.0.1:8090/api/local-site/sync \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD"
```

Create an upstream supplier:

```bash
curl -X POST http://127.0.0.1:8090/api/upstream-sites \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD" \
  -H 'Content-Type: application/json' \
  --data '{"name":"Vendor","base_url":"https://vendor.example.com","username":"user@example.com","password":"password","recharge_ratio_cny_per_usd":7.2,"sync_enabled":true,"sync_interval_seconds":600}'
```

Test and sync the upstream supplier:

```bash
curl -X POST http://127.0.0.1:8090/api/upstream-sites/upstream_1/test-login \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD"

curl -X POST http://127.0.0.1:8090/api/upstream-sites/upstream_1/sync \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD"
```

Responses report configured/masked credential state only. They never return local admin tokens, upstream passwords, or upstream access/refresh tokens.

Read latest inventory:

```bash
curl http://127.0.0.1:8090/api/local-site/inventory \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD"
```

Read passive-first health summary:

```bash
curl http://127.0.0.1:8090/api/local-site/health \
  -H "X-Admin-Password: $MIKIKO_POOL_ADMIN_PASSWORD"
```

The health response includes account-level health, account-group health mirrors, and platform summaries. Account-group health currently inherits account-level passive/probe health while preserving group identity and group-rate cost for later group-aware decisions.

Run a manual OpenAI-compatible probe and persist the latest result:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/probe \
  -H 'Content-Type: application/json' \
  --data '{"account_id":10,"platform":"openai_compatible","base_url":"https://upstream.example.com","api_key":"sk-...","model":"gpt-4.1-mini"}'
```

The same endpoint supports `platform` values `openai`, `openai_compatible`, `anthropic`, `claude`, and `gemini`.

Run a low-token batch probe for accounts that currently need fallback probing:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/probe/batch \
  -H 'Content-Type: application/json' \
  --data '{"platform":"openai","base_url":"https://upstream.example.com","max_accounts":10}'
```

Batch probing uses the latest inventory, passive health policy, and encrypted upstream keys linked to local account IDs. Accounts with enough passive samples are not probed; accounts without linked encrypted keys are skipped and reported.

Generate a shadow-mode decision plan:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/decisions/run \
  -H 'Content-Type: application/json' \
  --data '{"mode":"cost_first","healthy_priority_buckets":[10,20,40,60]}'
```

Run a full monitor cycle manually:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/monitor/run \
  -H 'Content-Type: application/json' \
  --data '{"sync_inventory":true,"apply_mode":"dry_run","idempotency_key":"manual-cycle-1"}'
```

The monitor cycle syncs inventory when requested, evaluates passive health from existing usage/Ops signals, persists a decision plan, writes a `monitor_cycle_completed` audit event, and optionally runs actuator apply.

Preview or apply a generated decision plan:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/actuator/apply \
  -H 'Content-Type: application/json' \
  --data '{"plan_id":"plan_1","mode":"dry_run","idempotency_key":"preview-1"}'
```

Rollback an applied actuator run:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/actuator/rollback \
  -H 'Content-Type: application/json' \
  --data '{"run_id":"run_1"}'
```

List recent actuator runs:

```bash
curl 'http://127.0.0.1:8090/api/sites/site_1/actuator/runs?limit=50'
```

Process due temporary ejection restores:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/actuator/restore-due \
  -H 'Content-Type: application/json' \
  --data '{"limit":50}'
```

Record an upstream key and calculated cost:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/upstream-keys \
  -H 'Content-Type: application/json' \
  --data '{"name":"OpenAI cheap key","platform":"openai","group_id":1,"group_name":"OpenAI Fast","group_rate_multiplier":0.18,"recharge_ratio_cny_per_usdt":7.2,"key_prefix":"sk-...","source":"manual"}'
```

When `MIKIKO_POOL_SECRET_KEY` is configured, `key_plaintext` can be submitted instead of `key_prefix`; the response and stored record expose only encrypted plaintext plus prefix/suffix metadata.

Reveal an encrypted upstream key plaintext for an explicit operator action:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/upstream-keys/ukey_1/reveal
```

The reveal response contains plaintext once and writes an `upstream_key_revealed` audit event.

Link an upstream key to local account IDs:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/upstream-keys/ukey_1/links \
  -H 'Content-Type: application/json' \
  --data '{"accounts":[{"account_id":10,"account_name":"openai-01"}]}'

curl http://127.0.0.1:8090/api/sites/site_1/upstream-keys/ukey_1/links
```

Repeated link requests are idempotent for the same site/key/account tuple.

Push the encrypted upstream key plaintext to linked local accounts:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/upstream-keys/ukey_1/sync-linked-accounts
```

The sync path decrypts the stored key, updates linked account `credentials.api_key` through the existing sub2api Admin API, marks successful links as synced, and writes an `upstream_key_synced` audit event.

Sync group-level cost configs from existing sub2api Admin groups:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/upstream-keys/sync-groups \
  -H 'Content-Type: application/json' \
  --data '{"recharge_ratio_cny_per_usdt":7.2}'
```

This uses the existing `GET /api/v1/admin/groups` adapter through the asset snapshot flow. It creates or updates one `api_group_sync` upstream cost record per group and writes a cost snapshot when a group cost is first seen or changed.

Record and read a balance sample:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/balance-samples \
  -H 'Content-Type: application/json' \
  --data '{"available_credit":100,"source":"manual","burn_rate_1h":10,"burn_rate_6h":6,"burn_rate_24h":2}'

curl http://127.0.0.1:8090/api/sites/site_1/balance
```

Sync balance from an existing sub2api Admin API when supported:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/balance/sync
```

Create and list monitoring policies:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/policies \
  -H 'Content-Type: application/json' \
  --data '{"name":"OpenAI default","scope":"platform","platform":"openai"}'

curl http://127.0.0.1:8090/api/sites/site_1/policies
```

Resolve the effective policy for a target account context:

```bash
curl 'http://127.0.0.1:8090/api/sites/site_1/policies/resolve?platform=openai&group_id=20&account_id=100'
```

List site events:

```bash
curl http://127.0.0.1:8090/api/sites/site_1/events
```

Create a webhook alert channel and dispatch an event:

```bash
curl -X POST http://127.0.0.1:8090/api/sites/site_1/alert-channels \
  -H 'Content-Type: application/json' \
  --data '{"name":"Ops Webhook","type":"webhook","endpoint_url":"https://ops.example.com/webhook"}'

curl -X POST http://127.0.0.1:8090/api/sites/site_1/alerts/dispatch \
  -H 'Content-Type: application/json' \
  --data '{"event_id":"event_1"}'

curl http://127.0.0.1:8090/api/sites/site_1/alert-deliveries
```

## Progress

- [x] P0 foundation: backend module, sub2api asset adapter, inventory model, tests.
- [x] P0 persistence: file-backed local repository.
- [x] P0 HTTP API: sites and inventory endpoints.
- [x] P0 site connection test endpoint without token exposure.
- [x] P1 passive-first health scoring core and platform probe adapters.
- [x] P1 account-group health mirror for multi-group account visibility.
- [x] P1 usage/error signal ingestion from sub2api.
- [x] P1 probe runner and persisted probe results.
- [x] P1 low-token batch probe for accounts needing fallback probing.
- [x] P1 policy-driven state transitions and shadow-mode decisions.
- [x] P1/P3 cost-first and stability-first decision rebalance modes.
- [x] P2/P3 monitor cycle service and manual monitor run API.
- [x] P2/P3 optional background monitor scheduler, disabled by default.
- [x] P2 decision plan persistence and event audit records.
- [x] P2 actuator dry-run/canary priority apply through existing Admin API.
- [x] P2 priority and scheduling-state rollback from saved before snapshots.
- [x] P2 temporary ejection restore schedules managed by Mikiko Pool.
- [x] P2 temp ejection and disable actions update existing sub2api account status/schedulable fields where available.
- [x] P2 lightweight restore scheduler for due temporary ejections.
- [x] P2 rollback current-state conflict guard when the existing Admin API can provide account snapshots.
- [ ] P2 broader reversible account operations beyond status/schedulable/priority, only where existing Admin APIs expose safe fields.
- [x] P3 upstream key cost and balance ETA groundwork.
- [x] P3 group multiplier config sync from existing Admin groups.
- [x] P3 monitoring policy persistence API with passive-first defaults.
- [x] P3 monitoring policy resolver for global/platform/group/account precedence.
- [x] P3 decision runs use saved global monitoring policy by default.
- [x] P3 event suppression for duplicate account alerts.
- [x] P3 webhook alert channel persistence and manual dispatch.
- [x] P3 alert delivery audit history.
- [x] P3 automatic webhook dispatch for balance-low alert events.
- [x] P3 automatic dispatch respects duplicate alert suppression windows.
- [x] P3 upstream key plaintext encryption groundwork.
- [x] P3 audited upstream key reveal groundwork.
- [x] P3 upstream key to local account link groundwork.
- [x] P3 linked account key push sync groundwork.
- [x] P3 upstream key creation/reveal/sync through existing Admin APIs where safely available or operator-supplied plaintext.
- [ ] P3 deeper balance sync where existing APIs allow it.
- [x] P4 independent static console groundwork for Dashboard/Sites/Accounts/Decisions/Upstream/Events.
- [x] P4 console site creation and connection test controls.
- [x] P4 console batch probe action for platform-scoped low-token probing.
- [x] P4 console policy resolve preview, actuator apply/rollback/history, upstream management, alerts, and balance monitor controls.
- [x] Release packaging script and standalone deployment documentation.
