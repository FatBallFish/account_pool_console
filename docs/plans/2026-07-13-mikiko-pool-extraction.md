# Mikiko Pool Extraction Implementation Plan

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** Move the standalone Mikiko Pool project from sub2api into account_pool_console, remove it from sub2api, and squash custom_main into one downstream commit.

**Architecture:** Promote the existing nested standalone project to the target repository root, mechanically rewrite only repository/module paths, and preserve the Mikiko Pool product identity. Treat the two repositories as an ordered migration: import and verify the destination before deleting the source, then rewrite only the explicitly authorized custom_main history.

**Tech Stack:** Go 1.26, modernc SQLite, Node.js built-in test runner, static JavaScript frontend, Git/GitHub.

---

### Task 1: Establish Baseline

**Files:**
- Read: `sub2api/mikiko-pool/**`
- Read: `account_pool_console/**`

1. Run the current Mikiko Pool Node, Go, frontend build, backend build, and smoke E2E commands.
2. Record any pre-existing failure before moving files.
3. Confirm the target repository is clean at `841b119`.

### Task 2: Import Project Into account_pool_console

**Files:**
- Create: `backend/**`
- Create: `frontend/**`
- Create: `scripts/**`
- Create: `e2e/**`
- Create/modify: `docs/**`, `.gitignore`, `README.md`, `package.json`

1. Copy only tracked Mikiko Pool files into the target repository root.
2. Copy the Mikiko Pool plan documents from sub2api into `docs/plans/`.
3. Rewrite the Go module and imports to `github.com/FatBallFish/account_pool_console/backend`.
4. Rewrite repository-relative README commands from `cd account_pool_console` to target-root commands.
5. Ensure runtime outputs and sensitive local test data remain ignored and untracked.

### Task 3: Verify And Publish Target

**Files:**
- Test: `backend/**/*_test.go`
- Test: `frontend/**/*.test.js`
- Test: `scripts/*.test.mjs`
- Test: `e2e/smoke.mjs`

1. Run `npm test`.
2. Run `go test ./...` and build both Go commands.
3. Run the frontend production build.
4. Run `npm run test:e2e`.
5. Inspect `git diff --check` and staged files.
6. Commit and push `account_pool_console/main`.

### Task 4: Remove Mikiko Pool From sub2api

**Files:**
- Delete: `mikiko-pool/**` tracked files
- Delete: `docs/plans/*mikiko-pool*`
- Modify: `.gitignore`

1. Remove tracked project files and migrated plan documents.
2. Add `/mikiko-pool/` to the root ignore rules so local credentials and runtime files remain untracked.
3. Confirm no non-Mikiko code was removed.
4. Run sub2api backend and both frontend test/build commands.
5. Commit and push the normal extraction commit to `custom_main`.

### Task 5: Squash custom_main

**Files:**
- Git refs only

1. Fetch `origin` and record the current remote `custom_main` OID.
2. Create `backup/custom_main-before-account-pool-extract-<timestamp>`.
3. Record the final tree OID before rewriting.
4. Soft-reset to `git merge-base custom_main origin/main`.
5. Create one commit containing the complete downstream customization.
6. Assert the new tree OID equals the pre-squash tree OID.
7. Assert `git rev-list --count origin/main..custom_main` equals `1`.
8. Re-run representative backend/frontend verification on the rewritten commit.
9. Push with `--force-with-lease=<branch>:<recorded-old-oid>`.
