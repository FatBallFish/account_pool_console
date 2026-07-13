# Mikiko Pool Scheduling Workbench Implementation Plan

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** Rebuild Mikiko Pool from a manual scheduling console into a background-collected snapshot workbench for local account health and upstream supplier state.

**Architecture:** Add scheduler settings, local collection snapshots, explainable health scoring, connectivity buckets, and cached overview/account APIs. The frontend reads those snapshots and removes manual local sync/probe/balance controls from primary pages.

**Tech Stack:** Go backend, SQLite/FileStore compatibility, zero-dependency static frontend, Node test runner, Go tests.

---

### Task 1: Add Scheduler Settings Storage

**Files:**
- Modify: `backend/internal/storage/filestore.go`
- Modify: `backend/internal/storage/sqlitestore.go`
- Modify: `backend/internal/storage/filestore_test.go`
- Modify: `backend/internal/storage/sqlitestore_test.go`

**Step 1: Write failing storage tests**

Add tests that save and read scheduler settings:

```go
func TestStoreSavesSchedulerSettings(t *testing.T) {
	store := newTestStore(t)
	settings := storage.SchedulerSettings{
		LocalCollectionIntervalSeconds: 60,
		UpstreamScanIntervalSeconds:   120,
		IdleProbeAfterSeconds:         1800,
		ProbeCooldownSeconds:          600,
		ProbeConcurrency:              4,
		PassiveWindowSeconds:          300,
	}
	if err := store.SaveSchedulerSettings(context.Background(), settings); err != nil {
		t.Fatalf("SaveSchedulerSettings returned error: %v", err)
	}
	got, err := store.GetSchedulerSettings(context.Background())
	if err != nil {
		t.Fatalf("GetSchedulerSettings returned error: %v", err)
	}
	if got.LocalCollectionIntervalSeconds != 60 || got.UpstreamScanIntervalSeconds != 120 {
		t.Fatalf("unexpected settings: %+v", got)
	}
}
```

**Step 2: Run tests to verify failure**

Run:

```bash
cd backend
go test ./internal/storage -run SchedulerSettings -count=1
```

Expected: FAIL because `SchedulerSettings` and store methods do not exist.

**Step 3: Implement settings model and persistence**

Add `SchedulerSettings` with defaults:

```go
type SchedulerSettings struct {
	LocalCollectionIntervalSeconds int `json:"local_collection_interval_seconds"`
	UpstreamScanIntervalSeconds   int `json:"upstream_scan_interval_seconds"`
	IdleProbeAfterSeconds         int `json:"idle_probe_after_seconds"`
	ProbeCooldownSeconds          int `json:"probe_cooldown_seconds"`
	ProbeConcurrency              int `json:"probe_concurrency"`
	PassiveWindowSeconds          int `json:"passive_window_seconds"`
}
```

Store it in `fileState`, mirror it in SQLite's JSON state, and normalize defaults:

- local collection default: `60`
- upstream scan default: `60`
- idle probe default: `1800`
- probe cooldown default: `600`
- probe concurrency default: `4`
- passive window default: `300`

**Step 4: Run tests**

Run:

```bash
cd backend
go test ./internal/storage -run SchedulerSettings -count=1
```

Expected: PASS.

**Step 5: Commit**

```bash
git add backend/internal/storage
git commit -m "feat: store mikiko pool scheduler settings"
```

### Task 2: Add Scheduler Settings API

**Files:**
- Modify: `backend/internal/api/server.go`
- Modify: `backend/internal/api/server_test.go`

**Step 1: Write failing API tests**

Add tests for:

- `GET /api/settings/scheduler` returns defaults.
- `PUT /api/settings/scheduler` saves values.
- Invalid or too-small values are normalized.

**Step 2: Run tests to verify failure**

Run:

```bash
cd backend
go test ./internal/api -run SchedulerSettings -count=1
```

Expected: FAIL because routes do not exist.

**Step 3: Implement routes**

Add route handling:

```text
GET /api/settings/scheduler
PUT /api/settings/scheduler
```

Use store methods from Task 1. Return:

```json
{
  "local_collection_interval_seconds": 60,
  "upstream_scan_interval_seconds": 60,
  "idle_probe_after_seconds": 1800,
  "probe_cooldown_seconds": 600,
  "probe_concurrency": 4,
  "passive_window_seconds": 300
}
```

**Step 4: Run tests**

```bash
cd backend
go test ./internal/api -run SchedulerSettings -count=1
```

Expected: PASS.

**Step 5: Commit**

```bash
git add backend/internal/api/server.go backend/internal/api/server_test.go
git commit -m "feat: expose mikiko pool scheduler settings"
```

### Task 3: Make Health Scoring Explainable

**Files:**
- Modify: `backend/internal/health/scoring.go`
- Modify: `backend/internal/health/scoring_test.go`
- Modify: `backend/internal/api/server.go`
- Modify: `backend/internal/api/server_test.go`

**Step 1: Write failing health tests**

Add tests that assert passive errors, latency, TTFT, no samples, and disabled state produce score deductions.

Expected structure:

```go
type ScoreDeduction struct {
	Reason   string         `json:"reason"`
	Label    string         `json:"label"`
	Points   float64        `json:"points"`
	Evidence map[string]any `json:"evidence,omitempty"`
}
```

**Step 2: Run tests**

```bash
cd backend
go test ./internal/health -run Deduction -count=1
```

Expected: FAIL because deductions do not exist.

**Step 3: Implement deductions**

Extend `health.Result`:

```go
Deductions []ScoreDeduction `json:"deductions,omitempty"`
```

Keep the current score math stable, but record why points were removed.

**Step 4: Expose deductions in health API**

Add `deductions` to `accountHealthResponse`.

**Step 5: Run tests**

```bash
cd backend
go test ./internal/health ./internal/api -run 'Deduction|Health' -count=1
```

Expected: PASS.

**Step 6: Commit**

```bash
git add backend/internal/health backend/internal/api
git commit -m "feat: explain mikiko pool health scoring"
```

### Task 4: Add Local Collection Snapshot Models

**Files:**
- Modify: `backend/internal/storage/filestore.go`
- Modify: `backend/internal/storage/sqlitestore.go`
- Modify: `backend/internal/storage/filestore_test.go`
- Modify: `backend/internal/storage/sqlitestore_test.go`

**Step 1: Write failing snapshot tests**

Test save/read latest snapshots:

- overview snapshot
- account health snapshots
- group health snapshots

**Step 2: Run tests**

```bash
cd backend
go test ./internal/storage -run Snapshot -count=1
```

Expected: FAIL.

**Step 3: Implement snapshot records**

Add compact storage records:

```go
type OverviewSnapshotRecord struct {
	SiteID       string    `json:"site_id"`
	GeneratedAt time.Time `json:"generated_at"`
	AccountCount int      `json:"account_count"`
	ErrorRate    float64  `json:"error_rate"`
}
```

Add richer nested structs for group/account snapshots, including score deductions and connectivity buckets.

**Step 4: Run tests**

```bash
cd backend
go test ./internal/storage -run Snapshot -count=1
```

Expected: PASS.

**Step 5: Commit**

```bash
git add backend/internal/storage
git commit -m "feat: store mikiko pool collection snapshots"
```

### Task 5: Build Local Collection Service

**Files:**
- Create: `backend/internal/collector/local_collector.go`
- Create: `backend/internal/collector/local_collector_test.go`
- Modify: `backend/internal/sub2api/types.go`
- Modify: `backend/internal/sub2api/client.go`

**Step 1: Write failing collector tests**

Cover:

- filters out ungrouped accounts
- calculates overview error rate
- aggregates group auth type distribution
- carries account email when source returns it
- does not actively probe when passive samples are enough

**Step 2: Run tests**

```bash
cd backend
go test ./internal/collector -count=1
```

Expected: FAIL because package does not exist.

**Step 3: Implement collector**

Implement:

```go
type LocalCollector struct {
	Store Store
	InventorySourceFactory InventorySourceFactory
	PassiveSignalSourceFactory PassiveSignalSourceFactory
	Now func() time.Time
}
```

The collector should:

- resolve local site
- sync inventory
- filter group-assigned accounts for health snapshots
- fetch passive signals only for filtered accounts
- build overview, group, and account snapshots
- persist snapshots
- save Chinese events

**Step 4: Add email mapping**

Extend sub2api `accountDTO` and domain account models with `Email string` if source data contains `email`.

**Step 5: Run tests**

```bash
cd backend
go test ./internal/collector ./internal/sub2api ./internal/domain -count=1
```

Expected: PASS.

**Step 6: Commit**

```bash
git add backend/internal/collector backend/internal/sub2api backend/internal/domain
git commit -m "feat: collect mikiko pool local snapshots"
```

### Task 6: Trigger Initial Collection After Local Site Save

**Files:**
- Modify: `backend/internal/api/server.go`
- Modify: `backend/internal/api/server_test.go`

**Step 1: Write failing API test**

Test `PUT /api/local-site` triggers collector once and then `GET /api/local-site/overview` has data without manual sync.

**Step 2: Run test**

```bash
cd backend
go test ./internal/api -run LocalSiteInitialCollection -count=1
```

Expected: FAIL.

**Step 3: Implement initial collection hook**

After saving local site:

- trigger a short-timeout collection synchronously if possible
- if timeout or remote error occurs, save local site successfully and record collection status/event

**Step 4: Run test**

```bash
cd backend
go test ./internal/api -run LocalSiteInitialCollection -count=1
```

Expected: PASS.

**Step 5: Commit**

```bash
git add backend/internal/api/server.go backend/internal/api/server_test.go
git commit -m "feat: collect local site after save"
```

### Task 7: Add Snapshot APIs

**Files:**
- Modify: `backend/internal/api/server.go`
- Modify: `backend/internal/api/server_test.go`

**Step 1: Write failing API tests**

Add tests for:

- `GET /api/local-site/overview`
- `GET /api/local-site/accounts`
- `GET /api/local-site/groups`
- APIs return empty fast snapshots before first collection
- APIs do not call remote source factories

**Step 2: Run tests**

```bash
cd backend
go test ./internal/api -run 'LocalSiteOverview|LocalSiteAccounts|LocalSiteGroups' -count=1
```

Expected: FAIL.

**Step 3: Implement read-only snapshot handlers**

Handlers should read only persisted snapshots and return immediately.

**Step 4: Run tests**

```bash
cd backend
go test ./internal/api -run 'LocalSiteOverview|LocalSiteAccounts|LocalSiteGroups' -count=1
```

Expected: PASS.

**Step 5: Commit**

```bash
git add backend/internal/api/server.go backend/internal/api/server_test.go
git commit -m "feat: expose mikiko pool local snapshots"
```

### Task 8: Start Background Local Collector

**Files:**
- Create: `backend/internal/scheduler/local_collector_scheduler.go`
- Create: `backend/internal/scheduler/local_collector_scheduler_test.go`
- Modify: `backend/cmd/mikiko-pool-server/main.go`

**Step 1: Write failing scheduler tests**

Test that scheduler:

- runs collector on ticks
- uses scheduler settings interval
- does not overlap runs
- reports errors without stopping

**Step 2: Run tests**

```bash
cd backend
go test ./internal/scheduler -run LocalCollector -count=1
```

Expected: FAIL.

**Step 3: Implement scheduler**

Create a scheduler that reads settings each tick or after a scan interval and runs the local collector.

**Step 4: Wire server flags**

Add:

```text
MIKIKO_POOL_LOCAL_COLLECTOR=true
MIKIKO_POOL_LOCAL_COLLECTION_INTERVAL=60s
```

Default should be enabled for the new product behavior.

**Step 5: Run tests**

```bash
cd backend
go test ./internal/scheduler ./cmd/mikiko-pool-server -count=1
```

Expected: PASS or `cmd` package compiles successfully.

**Step 6: Commit**

```bash
git add backend/internal/scheduler backend/cmd/mikiko-pool-server/main.go
git commit -m "feat: run mikiko pool local collector in background"
```

### Task 9: Add Connectivity Buckets and Probe Candidates

**Files:**
- Modify: `backend/internal/collector/local_collector.go`
- Modify: `backend/internal/collector/local_collector_test.go`
- Modify: `backend/internal/probe/runner.go`
- Modify: `backend/internal/storage/filestore.go`
- Modify: `backend/internal/storage/sqlitestore.go`

**Step 1: Write failing tests**

Cover:

- passive usage/errors produce 30 one-minute buckets
- active probe candidate is created only for grouped idle accounts
- OAuth accounts are excluded from probe candidates
- probe cooldown is respected

**Step 2: Run tests**

```bash
cd backend
go test ./internal/collector -run 'Connectivity|ProbeCandidate' -count=1
```

Expected: FAIL.

**Step 3: Implement bucket aggregation**

Create rolling 30-minute buckets from passive signals where possible.

**Step 4: Implement low-frequency probe candidate selection**

Do not run broad manual probes from the account page. Background selection should only enqueue or execute limited probes for idle grouped accounts.

**Step 5: Run tests**

```bash
cd backend
go test ./internal/collector ./internal/probe ./internal/storage -run 'Connectivity|ProbeCandidate|Probe' -count=1
```

Expected: PASS.

**Step 6: Commit**

```bash
git add backend/internal/collector backend/internal/probe backend/internal/storage
git commit -m "feat: track mikiko pool account connectivity"
```

### Task 10: Rework Frontend Data Loading

**Files:**
- Modify: `frontend/src/app.js`
- Modify: `frontend/src/metrics.js`
- Modify: `frontend/src/metrics.test.js`
- Modify: `frontend/scripts/build.test.mjs`

**Step 1: Write failing frontend tests**

Add tests for:

- overview summary uses snapshot data
- OAuth accounts are excluded from stability ranking
- account grouping is platform vertical + auth type horizontal
- local sync inventory button is absent
- balance sample form is absent from dashboard

**Step 2: Run tests**

```bash
cd frontend
npm test
```

Expected: FAIL.

**Step 3: Update API loading**

Change `refreshSiteData()` to load:

```text
/api/local-site/overview
/api/local-site/accounts
/api/local-site/groups
```

Remove legacy local inventory/health data loads; frontend pages should read the snapshot endpoints only.

**Step 4: Run tests**

```bash
cd frontend
npm test
```

Expected: PASS after UI updates in later tasks, or only the not-yet-updated DOM assertions remain failing.

**Step 5: Commit**

```bash
git add frontend/src frontend/scripts
git commit -m "feat: load mikiko pool snapshots in console"
```

### Task 11: Rebuild Dashboard UI

**Files:**
- Modify: `frontend/index.html`
- Modify: `frontend/src/app.js`
- Modify: `frontend/src/metrics.js`
- Modify: `frontend/src/styles.css`
- Modify: `frontend/scripts/build.test.mjs`

**Step 1: Write failing build tests**

Assert:

- dashboard does not include `syncSite`
- dashboard does not include balance sample inputs
- dashboard includes group health and upstream stability containers

**Step 2: Run tests**

```bash
cd frontend
npm test
```

Expected: FAIL.

**Step 3: Update dashboard markup**

Dashboard should show:

- total local account count
- local overall error rate
- group health table/cards
- upstream stability ranking
- upstream balance alert summary
- recent Chinese events

**Step 4: Update renderer**

Use snapshot data. Do not render local balance sample form.

**Step 5: Run tests**

```bash
cd frontend
npm test
```

Expected: PASS.

**Step 6: Commit**

```bash
git add frontend
git commit -m "feat: rebuild mikiko pool dashboard"
```

### Task 12: Rebuild Accounts UI

**Files:**
- Modify: `frontend/index.html`
- Modify: `frontend/src/app.js`
- Modify: `frontend/src/metrics.js`
- Modify: `frontend/src/styles.css`
- Modify: `frontend/src/metrics.test.js`

**Step 1: Write failing tests**

Test:

- platform tabs are generated
- auth type tabs are generated inside platform
- grouped accounts only
- score deductions are exposed to renderer
- connectivity bucket HTML is generated

**Step 2: Run tests**

```bash
cd frontend
npm test
```

Expected: FAIL.

**Step 3: Remove manual batch probe primary UI**

Remove the regular batch probe panel from accounts page.

**Step 4: Implement account grouping**

Group by:

1. `platform`
2. `auth_type`

**Step 5: Implement account row**

Render:

- name/email
- groups
- state
- score with hover details
- cost
- connectivity bars
- latest sample/probe result

**Step 6: Run tests**

```bash
cd frontend
npm test
```

Expected: PASS.

**Step 7: Commit**

```bash
git add frontend
git commit -m "feat: rebuild mikiko pool account health view"
```

### Task 13: Add Scheduler Settings UI

**Files:**
- Modify: `frontend/index.html`
- Modify: `frontend/src/app.js`
- Modify: `frontend/src/metrics.js`
- Modify: `frontend/src/metrics.test.js`
- Modify: `frontend/scripts/build.test.mjs`

**Step 1: Write failing tests**

Assert settings UI contains:

- local collection interval
- upstream scan interval
- passive window
- idle probe threshold
- probe cooldown
- probe concurrency

**Step 2: Run tests**

```bash
cd frontend
npm test
```

Expected: FAIL.

**Step 3: Implement settings form**

Load from `GET /api/settings/scheduler`, save with `PUT /api/settings/scheduler`.

**Step 4: Run tests**

```bash
cd frontend
npm test
```

Expected: PASS.

**Step 5: Commit**

```bash
git add frontend
git commit -m "feat: configure mikiko pool collection intervals"
```

### Task 14: Chinese Event Presentation

**Files:**
- Modify: `backend/internal/monitor/service.go`
- Modify: `backend/internal/upstream/sync.go`
- Modify: `backend/internal/collector/local_collector.go`
- Modify: `frontend/src/app.js`
- Modify: `backend/internal/api/server_test.go`

**Step 1: Write failing tests**

Assert common events have Chinese title/message:

- local collection completed
- local collection failed
- upstream sync completed
- upstream sync failed
- monitor cycle completed

**Step 2: Run tests**

```bash
cd backend
go test ./internal/api ./internal/upstream ./internal/collector -run Event -count=1
```

Expected: FAIL for English event strings.

**Step 3: Implement event label helper**

Keep machine-readable `event_type`, but write Chinese `title` and `message`.

**Step 4: Run tests**

```bash
cd backend
go test ./internal/api ./internal/upstream ./internal/collector -run Event -count=1
```

Expected: PASS.

**Step 5: Commit**

```bash
git add backend frontend/src/app.js
git commit -m "feat: localize mikiko pool events"
```

### Task 15: Full Verification and Packaging

**Files:**
- Modify as needed only for test failures.

**Step 1: Run backend tests**

```bash
cd backend
go test ./...
```

Expected: PASS.

**Step 2: Run frontend tests**

```bash
cd frontend
npm test
```

Expected: PASS.

**Step 3: Run Mikiko Pool package**

```bash
cd account_pool_console
npm run package -- --component all --goos linux --goarch amd64
```

Expected: release archives are created under `mikiko-pool/dist/release`.

**Step 4: Run repository release smoke for old frontend**

```bash
./package-release.sh old-frontend
```

Expected: packaging succeeds.

**Step 5: Commit any final fixes**

```bash
git status --short
git add <changed-files>
git commit -m "fix: stabilize mikiko pool scheduling workbench"
```

**Step 6: Final status**

Report:

- commits created
- tests run
- package artifacts
- any remaining limitations
