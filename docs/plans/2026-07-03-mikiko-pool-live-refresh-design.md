# Mikiko Pool Live Refresh Design

> Status: confirmed
> Date: 2026-07-03

## Goal

Make the Mikiko Pool console explain scheduler settings, refresh snapshot data automatically, expose health score deductions clearly, and show account data freshness.

## Design

The backend exposes a small SSE endpoint at `/api/stream`. It sends a `snapshot_tick` event every 10 seconds and relies on the existing admin password middleware. The event payload is intentionally compact: event type and server time. The frontend uses this as a refresh signal rather than moving all data through SSE, so existing snapshot APIs remain the source of truth.

The frontend starts the stream after login or connection refresh. When a tick arrives, it refreshes local/upstream metadata and the current page data without blocking the UI. If SSE is unavailable, a 15 second polling fallback runs the same refresh path.

Scheduler setting labels gain hover/focus tips. Account rows render score deductions in a visible tooltip attached to the score and progress bar, and show freshness using snapshot generation time plus the latest connectivity bucket with traffic. This gives operators enough context to know why a score changed and how stale the sample is.

## Verification

- Backend API test for `/api/stream` returning SSE headers and a `snapshot_tick` event.
- Frontend build tests for scheduler tips, SSE setup, score detail tooltip, and freshness text.
- Existing frontend unit tests and Go tests must remain green.
