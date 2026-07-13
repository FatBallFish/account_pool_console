# Mikiko Pool Live Refresh Implementation Plan

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** Add live refresh, configuration tips, score detail tooltips, and freshness indicators to Mikiko Pool.

**Architecture:** The backend adds a lightweight SSE tick stream. The frontend keeps using existing snapshot APIs, refreshing them on SSE ticks with a polling fallback. Account rendering uses already persisted deduction/connectivity data.

**Tech Stack:** Go HTTP server, static browser JavaScript, Node test runner.

---

### Task 1: Add SSE Tick Endpoint

**Files:**
- Modify: `backend/internal/api/server.go`
- Modify: `backend/internal/api/server_test.go`

**Steps:**
1. Add a failing API test for `GET /api/stream` checking `text/event-stream` and `event: snapshot_tick`.
2. Register `/api/stream`.
3. Implement a loop that writes one tick immediately, then every 10 seconds until context cancellation.
4. Run `cd backend && go test ./internal/api -run Stream -count=1`.

### Task 2: Add Scheduler Tips

**Files:**
- Modify: `frontend/index.html`
- Modify: `frontend/src/styles.css`
- Modify: `frontend/scripts/build.test.mjs`

**Steps:**
1. Add build assertions for all six tips.
2. Add accessible `?` tooltip buttons in labels.
3. Style hover/focus tooltip content.
4. Run `cd frontend && npm test`.

### Task 3: Add Live Refresh Client

**Files:**
- Modify: `frontend/src/app.js`
- Modify: `frontend/scripts/build.test.mjs`

**Steps:**
1. Add build assertions for `EventSource`, `/api/stream`, and polling fallback.
2. Start live refresh after login and connection refresh.
3. Refresh current snapshot data on each tick without showing global loading.
4. Fall back to 15 second polling when SSE fails.
5. Run `cd frontend && npm test`.

### Task 4: Render Score Details and Freshness

**Files:**
- Modify: `frontend/src/app.js`
- Modify: `frontend/src/styles.css`
- Modify: `frontend/scripts/build.test.mjs`

**Steps:**
1. Add build assertions for score detail tooltip and freshness text.
2. Render deduction labels, points, and evidence in tooltip content.
3. Render snapshot time, latest traffic bucket time, and latest probe hint.
4. Run frontend tests and build.

### Task 5: Full Verification

Run:

```bash
cd backend && go test ./...
cd frontend && npm test && npm run build
```

Commit the finished changes.
