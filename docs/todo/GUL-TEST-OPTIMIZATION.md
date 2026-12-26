# Gul: Test Suite & Production Testability Optimization Dossier (`E35`)

| Field | Value |
| --- | --- |
| Role | Implementation and acceptance dossier for standalone Gul Epic `E35` (`E35-T1`..`E35-T5`) |
| Initiative | Outside Initiatives under D45 (executes between Completed `INIT-07` [`E31`] and Planned `INIT-08` [`E32`]; preserves `INIT-01`..`INIT-08` and requires no external producer gate) |
| Roadmap | [Roadmap](../roadmap.md) (`E31` → `E35` [`E35-T1`..`E35-T5`] → `E32` [Gate K8]) |
| Authorities | [Roadmap](../roadmap.md), [Task Identities](../task-identities.json), [Cockpit Initiatives](../initiatives/README.md), [INIT-08](../initiatives/README.md#108-init-08-web-ui-retirement), [Architecture](../architecture.md), [ADRs](../architecture-decision-records.md), [Required Specifications](../required-specs.md), [Deferred Feedback](../deferred-feedback.md), [TESTING.md](../../TESTING.md), `AGENTS.md` |
| Hard invariants | **Zero quantitative time gates** (no `p95`/`p50`, hard second budgets, or `%` reduction assertions anywhere); **zero external network or external system/LLM/DB communication in `unit` and `int`** (across both `make test` and `make test-deploy`); **self-contained `make test` and `make test-deploy`** (requiring zero external `.producer-packets` or live LLM accounts, with every Task `E35-T1`..`E35-T5` leaving `make test` green); **100% external public contract & security boundary invariance**; **1:1 behavioral traceability** for every removed/relocated test; **failure-only diagnostic artifact retention** with strict `0/0/0` cleanup on pass |

This dossier is the single detailed execution authority for standalone Gul Epic
`E35` (`E35-T1`..`E35-T5`). Master locked six architectural decisions ahead of
`INIT-08`:

1. **Decision 1 (`A` — Standalone Epic `E35`):** Register standalone Gul Epic
   `E35` (`E35-T1`..`E35-T5`) outside Initiatives under D45 (following `E34`'s
   precedent) immediately ahead of `INIT-08` (`E32`).
2. **Decision 2 (`B1` — Narrow Production Seams + `version == 0` Migration Backup Skip):**
   Open narrow, zero/nil-default production Testability Seams without altering
   any public contract or security parameter (including a dedicated
   `host.Config.BoundaryClock` separate from `SessionClock` as a race-safe
   advancing real clock with an `atomic.Int64` offset so existing
   frozen-session-clock fixtures and read-polling loops stay intact while `600ms`
   real-time mutation sleeps across host tests are replaced by `Advance()`
   calls); skip
   the 24 intermediate `.gul-migration-v0..v23-*.sqlite` `VACUUM INTO` backups
   **only** when initializing a brand-new empty SQLite database
   (`version == 0`), keeping all `version > 0` upgrade backups,
   `schema_migrations` SHA-256 digests, `verifyDatabaseVersion`, `Argon2id`
   parameters, and TLS certificate pins 100% intact (using `sync.OnceValues`
   seeded snapshots in `internal/testutil/hostseed`).
3. **Decision 3 (`A` — Exclusive 1:1 Go Package Partition):** Partition all 33
   `*_test.go`-bearing Go packages exclusively across `test-prepare` (1),
   `test-unit` (17), `test-int` (14), and `test-e2e-system` (1) with zero
   `//go:build` dual-compilation splits, exclude the 18 zero-test Go packages
   from `go test` invocations, move misplaced pure unit helpers down to unit
   packages, and guard 1:1 package completeness in `internal/archtest`.
4. **Decision 4 (`A` — Split E2E & Retire Synthetic TSX Browser Harnesses):**
   Split `test-e2e` into `test-e2e-system` (real macOS `WKWebView` + compiled
   CLI boundary smoke) and `test-e2e-ui` (real Go HTTPS host + checked
   production bundle in Headless Chromium), retire the three synthetic
   TSX-transpiling browser scripts (`verify-settings.py`, `verify-operator.py`,
   `verify-session-management.py`) via a 1:1 migration into in-process `Bun`
   unit tests and real-host `verify-v2-acceptance.py` (`S1..S3, S5..S10`), and
   move offline helper checks in `verify-v2-acceptance.py` down to
   `e2e/test_run.py`.
5. **Decision 5 (`A` — Zero-Duplication Pipeline, Layer Network Boundary & Incremental `Makefile` Wiring):**
   Eliminate all duplicate stage invocations across `make test`
   (`test-prepare -> test-unit -> test-int -> test-e2e`), keep `unit` and `int`
   strictly internal (zero external network, live LLMs, external test DBs, or
   external producer binaries; offline vs. online is a layer boundary of
   `unit`/`int` vs. `e2e`, never a split between `make test` and
   `make test-deploy`, so no separate offline Make target exists), co-wire
   `Makefile` and `.gaori/tester.yaml` incrementally in each Task (`E35-T2`..`E35-T5`)
   so `make test` exits `0` after every Task, keep legacy targets (`check`,
   `test-sot`, `test-ui`, `test-library-shell`, `test-desktop-webview`,
   `test-serial`) as thin standalone aliases never re-invoked inside `make test`,
   and retain diagnostic artifacts on failure only.
6. **Decision 6 (`make test-deploy` Self-Contained Heavy / Closeout & Release Gate):**
   Separate tests across `unit`, `int`, and `e2e` that are too heavy,
   long-running, or impractical to execute on every routine edit out of
   `make test` into **`make test-deploy`** (strictly disjoint from `make test`
   — zero duplicate execution). `make test-deploy` executes sequentially in
   **`unit -> int -> e2e`** order (`test-deploy-unit` -> `test-deploy-int` ->
   `test-deploy-e2e` [`test-deploy-e2e-system` -> `test-deploy-e2e-ui`]) and
   stays **self-contained within the Gul repository** (requiring zero external
   `.producer-packets` or live LLM accounts, while keeping historical/live
   `GUL_E*_*` / `GUL_LIVE_*` / `GUL_INIT0*_*` producer qualification campaigns
   as explicit manual opt-in runs). Everyday development and individual Task
   completion run `make test`; **Epic closeout, Initiative closeout, and
   Version Release** final verification run `make test` followed by
   `make test-deploy`.

## 1. Baseline Diagnosis, Bottlenecks & Flaky/Diagnostic Audit

### 1.1 Structural Bottlenecks & Redundant Work Inventory

1. **Duplicate `Makefile` Stage Execution in `make test` (`Makefile`):**
   `make test` delegates to `test-serial`, which executes `test-prepare`,
   `check`, `test-sot`, `test-unit`, `test-e2e`, `test-library-shell`, and
   `test-desktop-webview`. Within a single `make test` run:
   - `./scripts/toolchain-check.sh` runs **8+ times** across sub-targets.
   - `bun install --frozen-lockfile --ignore-scripts` runs **3 times**
     (`test-prepare`, `check -> frontend-check`, `test-e2e -> frontend-check`),
     and `GOTOOLCHAIN=local go mod download` runs unconditionally in
     `test-prepare` even when local module caches already satisfy `go.sum`.
   - The four `scripts/test-validate-*.mjs` validators run **twice**
     (`test-prepare` and `test-unit`).
   - `bun run typecheck` runs **twice** (`check` and `test-unit`).
   - `make frontend-check` (rebuilding and diffing the entire production React
     bundle) runs **twice** (`check` and `test-e2e`).
   - `go test ./internal/archtest` runs **twice** (standalone in `test-prepare`
     and again with `-race` inside `go test -race ./...` in `test-unit`).
   - `test-int` is currently miswired to `make check` (static lint/bundle checks)
     instead of executing integration tests, while `test-unit` runs
     `go test -race ./...` across all 51 Go packages.
2. **Go Package Link Waste & Repeated Heavy Test Setup (51 Go Packages Total):**
   - Of the **51** Go package directories in the module, **33** contain
     `*_test.go` files and **18** contain zero tests (`api/generated/go/gul/v2`,
     `api/generated/go/gul/v2/gulv2connect`, `test/acceptance/{v2,podwayfixture,sanhofixture,gaebokchifixture}`,
     and 12 `test/acceptance/*/cmd/*` main packages). `go test -race ./...`
     traverses and links all 51 packages, and `./internal/desktop` is compiled
     up to **3 separate times** with `-race` (once in `test-unit` and twice in
     `test-desktop-webview` via separate `-run` invocations).
   - **`internal/storage/sqlite.go` (`migrate`):** Every `storage.Open` or
     `Host.Start` on a brand-new empty database (`PRAGMA user_version == 0`)
     iterates `next = 1..24` and calls `Store.Backup` (`VACUUM INTO`) before
     each migration step, creating **24** `.gul-migration-v0..v23-*.sqlite`
     files per fresh test DB (`internal/host` alone has 50 `*_test.go` files /
     159 test functions).
   - **Per-test Argon2id, ECDSA P-256 TLS & Real `600ms` Rate-Limit Sleeps:**
     Every authenticated host/API test hashes a fresh password with
     `argon2.IDKey(..., t=2, m=19456)` (`internal/auth/password.go`) and
     generates a fresh ECDSA certificate (`localhost.pem`) rather than copying a
     `sync.OnceValues`-seeded v24 SQLite + `localhost.pem` snapshot when
     setup/rotation itself is not under test. Furthermore, shared host fixtures
     (`platformBrowser.request` in `internal/host/cockpit_platform_acceptance_test.go`,
     `cockpit_e28_qualification_test.go`, `cockpit_mulgae_acceptance_test.go`,
     `library_test.go`, and `internal/delivery/api/library_native_test.go`) pace
     every consecutive mutation with real `600ms` wall-clock sleeps to wait out
     `BrowserBoundary`'s `2/s` mutation budget.
   - **Uncached Subprocess Fixture Builds:** `checks.Build`
     (`test/acceptance/checks/fixture.go`) and `reviews.Build`
     (`test/acceptance/reviews/fixture.go`) invoke `go build` on every test call
     without `sync.OnceValues` caching.
3. **SOT Validator Subprocess Fan-Out (`scripts/check-sot.mjs` `readGitEvidence`):**
   `readGitEvidence` executes `git rev-list HEAD -- docs/roadmap.md` and then
   spawns a separate synchronous `git show <revision>:docs/roadmap.md` child
   process for **every historical commit** touching `docs/roadmap.md` (~193
   sequential Git subprocess spawns per run, multiplied by `test-sot.mjs`). A
   single batched `git log` / `git cat-file --batch` subprocess extracts
   identical historical Task ID evidence in one spawn.
4. **Frontend Bun Child-VM Spawns & Real-Clock Backoff Sleeps:**
   - **13 `Bun.spawnSync` wrapper sites** across 12 test files
     (`channels-view.test.tsx`, `checks-view.test.tsx`, `handoffs-view.test.tsx`,
     `library-frame.test.tsx`, `library/library-native.test.tsx`,
     `library/panels.test.ts`, `memos-view.test.tsx`, `mount-entry.test.ts`,
     `read-operator.test.tsx`, `reviews-view.test.tsx` [2], `settings.test.tsx`,
     `workflows-view.test.tsx`) spawn fresh `bun --eval` child processes per
     interactive test case merely to isolate globals (`window`, `document`),
     re-parsing React, TanStack Query, and application TSX dozens of times.
   - `frontend/src/handoffs-view.test.tsx` and `frontend/src/memos-view.test.tsx`
     sleep on real wall-clock `setTimeout(..., 2200)` and `setTimeout(..., 4400)`
     (~11s total) against `RECOVERY_BACKOFF_MS = [2000, 4000, 8000]` even though
     `useUnavailableToolRecovery` (`frontend/src/tool-health.ts`) already
     accepts an injectable `backoffMs` parameter.
5. **Browser E2E Duplication, Synthetic TSX Bundles & Fixed Sleeps:**
   - `e2e/scenarios.json` launches 5 separate Playwright/Chromium campaigns, plus
     `verify-library-shell.py` in `test-library-shell`:
     - `verify-settings.py`, `verify-operator.py`, and
       `verify-session-management.py` do **not** test the real Go host or the
       checked production bundle; they invoke `Bun.build` on inline TSX harnesses
       against mocked browser `fetch` handlers, and `verify-operator.py`
       executes `page.waitForTimeout(5500)` twice per viewport across 2 viewports
       (**22 seconds** of hardcoded idle sleep) just to wait out a 5-second UI
       poll timer.
     - `verify-v2-acceptance.py` and `verify-push.py` both re-run
       `go build ./test/acceptance/v2` independently into temporary directories.

### 1.2 Strict Ban on Quantitative Time Gates

- **Policy:** Wall-clock observations (such as archived `E27` package timings or
  `E31`'s `15m 36s` full-suite reference in `docs/initiatives/README.md` §10.7)
  are **strictly informational pre/post reference observations**.
- **Prohibition:** Never encode `p95`/`p50` latencies, maximum elapsed-second
  budgets, or `%` speedup targets as assertions, CI/Make gates, test failure
  conditions, or Epic completion criteria. Explicit `go test -timeout` flags
  and `.gaori/tester.yaml` `timeout_sec` values exist solely as generous
  hung-process safety ceilings, never as performance budgets.

### 1.3 Sporadic / Flaky Defects & Failure-Diagnostic Blind Spots

1. **`E26-FB-010` — Missing `BrowserBoundary` Clock Seam & Real-Time `600ms` Sleeps
   (`internal/host/host.go`, `internal/delivery/api/auth.go`):**
   `api.NewBrowserBoundary` hardcodes `now: time.Now` (which drives
   `sessionBudget` `2/s` mutation rate limiting in `auth_budget.go` and
   login/control windows). Note that `host.Config.SessionClock` cannot be wired
   directly into `BrowserBoundary` because existing fixtures (`newPlatform` in
   `cockpit_platform_acceptance_test.go`, `principal_test.go`, `init02-host`,
   and `init01/cmd/demo-host`) intentionally freeze `SessionClock` unless
   `sessionAge`/`elapsed` is manually bumped. Because `BrowserBoundary` lacks
   its own clock seam (`BoundaryClock`):
   - `TestLibraryHostContextStreamingBackpressureAndClose`
     (`internal/host/library_test.go`) fails 100% of the time without `-race`
     with `HTTP 429` (`closed render could stage or prove Context: 429`) and
     relies on `time.Sleep(600 * time.Millisecond)` and `time.Sleep(time.Second)`,
     while `platformBrowser.request` and sibling host fixtures wait `600ms` of
     real wall-clock time on every consecutive mutation.
2. **`E8-FB-019` — Silent Port-Collision Bypass in `TestZeroPortSelectsFixedDefault`
   (`internal/host/host_test.go`):**
   When `127.0.0.1:17423` is occupied on the developer Mac (e.g., a running
   local Gul instance), `TestZeroPortSelectsFixedDefault` returns early without
   `t.Skip` or testing the `port == 0 -> DefaultPort` mapping unit-wise, making
   a bypassed assertion indistinguishable from a verified pass.
3. **`E6-FB-002` — Unverified `100ms` Watcher Coalescing Window
   (`internal/files/watch.go`):**
   `WatchCoalesceInterval = 100 * time.Millisecond` is hardcoded in `Service.Watch`,
   leaving burst-event coalescing without a deterministic fast-interval test.
4. **Immediate Scratch & Log Destruction on Failure (Diagnostic Blind Spot):**
   - Go integration/host/desktop tests use `t.TempDir()` or
     `os.MkdirTemp("/tmp", ...)` paired with unconditional
     `t.Cleanup(func() { _ = os.RemoveAll(scratch) })`.
   - Python browser harnesses (`frontend/browser/verify-*.py`) wrap scratch
     state in unconditional `tempfile.TemporaryDirectory` / `shutil.rmtree`
     `finally` blocks without preserving `gul.log`, fixture stdout/stderr,
     console errors, or DOM state when an assertion fails.
   - **Required Remediation (`Artifact-on-Failure`, `0/0/0` on Pass):**
     Introduce a stdlib-only Go helper package `internal/testutil`
     (`TempDir(t, prefix)` supporting short `/tmp` paths for macOS 103-byte UDS
     sockets, plus `RetainOnFailure`) and a shared Python E2E context manager
     `frontend/browser/harness_artifacts.py`:
     - **On Pass (`!t.Failed()` / exit `0`):** Remove 100% of temporary files,
       sockets, and child process groups (`0/0/0` cleanup invariant preserved).
     - **On Failure (`t.Failed()` / uncaught exception):** Copy or preserve
       sanitized diagnostic artifacts (`gul.log`, non-sensitive SQLite summary
       JSON [`user_version`, migration versions, table row counts], fixture/daemon
       logs, failure summary JSON, and for browser E2E the last URL, console/page
       errors, HTTP rejection trace, and DOM/screenshot snapshot) under
       `/private/tmp/gul-test-failures/<run-id>/<sanitized-test-name>/`
       (overridable via `GUL_TEST_FAILURE_DIR`, creating directories with `0700`
       and files with `0600`), **excluding** `localhost.pem` private keys,
       carrier files, browser profile directories, and raw SQLite DB copies,
       redacting any auth cookie/token headers in `gul.log`, and print one
       explicit `FAILURE_ARTIFACTS=<path>` line to test
       output.

## 2. Design Options & Production Testability Seam Scope (`Decision 2 = B1`)

### 2.1 Option Comparison & Scope Boundary

| Dimension | Option A: Test-Only Edits (Rejected) | Option B1: Narrow Zero/Nil-Default Production Seams + Pyramid Restructuring (Selected) |
| --- | --- | --- |
| Public CLI / RPC / Wire / SQLite v24 / Security Contracts | Unchanged | **100% Unchanged** (enforced by `api-check`, `frontend-check`, `archtest`, and SQLite migration/backup tests) |
| `E26-FB-010` (`BrowserBoundary` `2/s` rate-limit flakes & host `600ms`–`1s` sleeps) | Must keep or lengthen real `time.Sleep` calls across Go & Python tests | Separate `host.Config.BoundaryClock` (nil -> `time.Now`) keeps frozen `SessionClock` fixtures intact while advancing mutation budgets deterministically in `0ms`, passing with and without `-race` |
| SQLite `Open` cost on fresh empty test DBs (`version == 0`) | Copies snapshot DBs where possible, but `Host.Start` on fresh dirs still runs 24 `VACUUM INTO` backups | Skipping `Backup` strictly when `version == 0` eliminates 24 redundant `VACUUM INTO` files per fresh `Host.Start` while keeping `version > 0` upgrade backups 100% intact |
| `cmd/gul` CLI & `dolgoraev2.Manager` host-env isolation | Forced to spawn subprocess binaries or risk leaking developer `$HOME`/`PATH`/`DOLGORAE_SOCKET` | Narrow unexported `commandEnv` & `ManagerConfig` seams allow fast in-process unit testing with zero host leakage |
| `E6-FB-002` watcher coalescing & `auth` revocation/sweeper intervals | Real-time sleeps (`100ms`–`1.5s`) susceptible to Mac load jitter | Zero-default interval fields keep production timings identical while making burst/revocation tests deterministic |

**Explicitly Out of Scope / Deferred (Large Refactors Excluded from `E35`):**
- Splitting `internal/host` into multiple production subpackages.
- Altering `Argon2id` cost (`m=19456, t=2, p=1`), session cookie/CSRF width,
  TLS self-signed certificate generation rules, or macOS Wails/AppKit main-thread
  window ownership.
- Modifying any external producer binary or Aquarium Interface Set v1 contract,
  or inventing new browser-engine matrices (such as Playwright WebKit, which is
  absent from current code while macOS WebKit coverage is already owned by
  `internal/desktop`'s native `WKWebView` tests).

### 2.2 Exact Production Seam Specification & Contract Guards

Every production modification in `E35-T1` is restricted to the eight narrow
seams below. When a seam field is `nil` or `0`, runtime behavior MUST be
bit-for-bit identical to current production behavior.

| # | Production File & Symbol | Narrow Seam Change | Protected Invariant & Verification Guard |
| --- | --- | --- | --- |
| 1 | `internal/delivery/api/auth.go` (`BrowserBoundary`, `NewBrowserBoundaryWithClock`) & `internal/host/host.go` (`Config.BoundaryClock`, `Host.Start`) | Allow injecting `now func() time.Time` (defaulting to `time.Now` when `nil`) into `BrowserBoundary`; add an independent `BoundaryClock func() time.Time` on `host.Config` (defaulting to `time.Now` when `nil`, **never** implicitly reusing `SessionClock`) and pass `h.config.BoundaryClock` to `BrowserBoundary` in `Host.Start`. In tests, implement `BoundaryClock` as a race-safe advancing real clock with an `atomic.Int64` offset (`time.Now().Add(time.Duration(offsetNanos.Load()))`), never a frozen clock, so read-polling loops (`e28WaitDolgoraeHealth`) never starve with HTTP `429` (`90`, `+30/s` read bucket vs `2`, `+2/s` mutation bucket). | Frozen `SessionClock` callers (`newPlatform`, `principal_test.go`, `init02-host`, `init01/cmd/demo-host`) never starve mutation or read budgets; `newPlatform` and `library_test.go` call `Advance(600ms)`/`Advance(1s)` instead of sleeping, fixing `E26-FB-010` without `-race`. |
| 2 | `internal/storage/sqlite.go` (`migrate`) | Guard pre-step rollback backup creation with `if version > 0 { ... Backup(ctx, destination) ... }` so opening an empty `version == 0` file executes all 24 `applyMigration` DDL/data transactions, records all 24 `schema_migrations` SHA-256 digests, sets `PRAGMA user_version = 24`, and runs `verifyDatabaseVersion(ctx, db, 24)` without writing 24 empty `.gul-migration-v0..v23-*.sqlite` `VACUUM INTO` files. | `verifyDatabaseVersion(24)` and `Store.Backup` invariants (`sqlite_test.go`) remain unchanged; `sqlite_test.go` asserts `0` `.gul-migration-v*` files on `version == 0` fresh open and `.gul-migration-v*` backup file creation when upgrading an existing `version > 0` database. |
| 3 | `cmd/gul/main_darwin.go` (`runCommand`, `runDiagnose`) | Extract an unexported `commandEnv` struct (`userHomeDir`, `executablePath`, `lookPath`, `stdout`, `stderr`, `clearCarriers`, `checkTailnetState`) initialized to `os.UserHomeDir`, `os.Executable`, `exec.LookPath`, `os.Stdout`, `os.Stderr`, `host.ClearHaepariCarriers`, and `host.CheckTailnetState` in `run()`. | CLI flags, usage string, exit codes, `gul.diagnose/v1` JSON schema, `guardDevelopment` production-data refusal, and `host.ClearHaepariCarriers()` on real `run()` entry remain 100% unchanged. |
| 4 | `internal/dolgoraev2/manager.go` (`ManagerConfig`, `DefaultSocketPath`, `initializerLocked`, `autoStartOnce`) | Add optional zero-default fields on `ManagerConfig`: `LookPath func(string) (string, error)` (nil -> `exec.LookPath`), `ReadinessWindow time.Duration` (`<=0` -> `8 * time.Second`), `AutoStartRetryInterval time.Duration` (`<=0` -> `150 * time.Millisecond`), and `DisableEnvFallback bool` (false -> existing `DOLGORAE_SOCKET`/`DOLGORAE_HOME`/`os.UserHomeDir` resolution; true -> require explicit `SocketPath` or `HomeDir` in hermetic tests). | Production D32/D50 behavior (`dolgorae_enabled`, `dolgorae_auto_start`, detached `Setsid` spawn, non-killing `Stop`) stays identical when fields are zero/false. |
| 5 | `internal/cockpit/anchors/git_command.go` (`newGitCommand`) | Cache resolved `git` executable path keyed by `os.Getenv("PATH")` (re-verifying `os.Stat` + `unix.X_OK` or invalidating if path disappears) plus an unexported test lookup seam, keeping `gitEnvironment(os.Environ())` scrubbing per call. | Scrubbing of `GIT_*`, `DOLGORAE_*`, `AQUARIUM_*`, and `LC_ALL=C` / `GIT_OPTIONAL_LOCKS=0` flags stays identical. |
| 6 | `internal/cockpit/contracts/sorage.go` (`SorageManifest`) & `internal/cockpit/contracts/haeryong_k2.go` (`HaeryongRemoteErrorFields`) | Make `SorageManifest()` clone the already-verified `Manifest` from `readSorageManifest()` instead of re-running `json.Unmarshal([]byte(sorageManifest), ...)` on every call; cache `haeryongSensitivityDoc` via `sync.OnceValues` in `haeryong_k2.go` and return `slices.Clone(doc.RemoteErrorFields)`. | Returned values remain freshly cloned so caller mutation cannot corrupt cached contract metadata; SHA-256 pin validation stays fail-closed. |
| 7 | `internal/files/watch.go` (`Service`, `Watch`) | Add optional `watchCoalesceInterval time.Duration` on `files.Service` (or functional option `WithWatchCoalesceInterval`), defaulting to `WatchCoalesceInterval` (`100 * time.Millisecond`) when `<= 0`. | Production `100ms` coalescing window and `MaxWatchNodes`/`MaxWorkspaceWatchers`/`O_NOFOLLOW` descriptor checks stay unchanged; enables deterministic `E6-FB-002` regression test. |
| 8 | `internal/auth/session.go` (`Sessions.bind`) & `internal/auth/principal.go` (`Sessions.RunLifecycle`) | Add optional zero-default fields/options on `Sessions`: `streamPollInterval time.Duration` (`<=0` -> `250 * time.Millisecond`) and `lifecycleInterval time.Duration` (`<=0` -> `time.Second`). | Production `250ms` stream revocation detection and `1s` lifecycle sweeper cadence remain unchanged. |

### 2.3 Layer Isolation, Opt-In Producer Campaigns & Parallelism Rules

- **Internal-Only Rule in `unit` & `int` (Across Both `make test` and `make test-deploy`):**
  - **`unit` (`test-unit`, `test-deploy-unit`)** verifies single-package domain,
    contract, router, fan-in, engine, CLI-flag, and HTTP boundary logic with
    **zero external network access and zero external producer/daemon
    dependencies** (in-memory first; isolated local temp directories, SQLite,
    local `git`, or loopback `httptest` listeners are permitted where a
    single-package boundary unit test exercises them locally).
  - **`int` (`test-int`, `test-deploy-int`)** verifies multi-component internal
    composition (SQLite WAL, `files` watcher, `anchors` worktrees, `clirunner`
    local shims, `serviceclient` local UDS, `dolgoraev2` local fake daemon, and
    assembled `Host` HTTPS/TLS + Cockpit on Gul-owned local contract fixtures)
    with **zero external network access, zero live LLM calls, zero external test
    DBs, and zero external producer binaries/daemons**.
  - **Hermetic Runner Wrapper (`scripts/run-hermetic-go-test.sh`):** Executes
    all `unit` and `int` Go test commands with `GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off` and
    `env -u` scrubbing of all external opt-in and provider variables
    (`GUL_RUN_*`, `GUL_LIVE_*`, `GUL_E*_*`, `GUL_K*_*`, `GUL_INIT0*_*`,
    `GUL_HAERYONG_*`, `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `XAI_API_KEY`,
    `GEMINI_API_KEY`) without adding OS sandbox wrappers or intrusive per-package
    `TestMain` boilerplate.
  - **`e2e` (`test-e2e`, `test-deploy-e2e`)** is the **only** tier that exercises
    built deliverables (`gul` binary, `Gul Candidate.app`), real browsers /
    native `WKWebView`, or external runtime boundaries.
  - **Manual Opt-In External Producer & Live-Account Campaigns Stay Opt-In:**
    Historical and Initiative-gate real-binary/live-account Go tests gated on
    explicit `GUL_E22_*`..`GUL_E31_*`, `GUL_K1_*`, `GUL_HAERYONG_K2_ROOT`,
    `GUL_INIT01_*`, `GUL_INIT02_*`, and `GUL_LIVE_DOLGORAE_*` variables remain
    standalone manual opt-in qualification/acceptance tests as documented in
    `TESTING.md` (`t.Skip` when unset during `unit`/`int`, and not forced into
    `make test-deploy`), keeping `make test-deploy` 100% self-contained without
    requiring `/tmp/init0*` archives or 8 external producer daemons on every
    Gul Epic closeout.
- **Hermetic Host-State Rule:** No test in any tier may mutate `~/.dolgorae`,
  `~/Library/Application Support/Gul`, `~/.sorage`, `~/.haepari`, Haeryong
  profiles, or sibling repositories.
- **`t.Parallel()` Admission Boundary:**
  - **Permitted:** Pure in-memory `test-unit` tests and isolated-directory /
    ephemeral-port (`127.0.0.1:0`, `-1` `LibraryPort`, private `/tmp` UDS)
    `test-int` tests that never call `os.Chdir`, never mutate process-wide
    environment variables, and never bind fixed default ports (`17423`, `17425`).
  - **Forbidden (Must Stay Serial):** Any test using `t.Setenv`, process-level
    signal/stdio hooks, `internal/desktop` AppKit `LockOSThread` / `WKWebView`
    probes, or browser E2E campaigns.

## 3. 4-Tier Pyramid, Prose-Test Conversion, Fakes & Make/Gaori Design

### 3.1 Exclusive 1:1 Go Package Partition & Disjoint `TestDeploy{Unit,Int}_*` Selectors (`Decision 3 = A`, `Decision 6`)

All **33** Go packages containing `*_test.go` are partitioned 1:1 across four
routine tiers (`1 + 17 + 14 + 1 = 33`). The **18** Go packages with zero
`*_test.go` files are excluded from `go test` package lists (their compilation
continues to be verified by `check-go.sh`, importing test packages, and E2E
fixture builds).

Heavy self-contained Go tests stay compiled and `go vet`-checked on every
routine run without `//go:build` tags (preventing compile-rot) and declare both
their **cadence (`Deploy`)** and their **pyramid layer (`Unit` / `Int`)** via
explicit function prefixes paired with `testutil.RequireDeploy(t)`:
- **`func TestDeployUnit_<Name>(t *testing.T)`** -> executed only in
  `test-deploy-unit` (`-run '^TestDeployUnit_'` on `DEPLOY_UNIT_GO_PACKAGES`:
  `./internal/delivery/api`, `./internal/logging`).
- **`func TestDeployInt_<Name>(t *testing.T)`** -> executed only in
  `test-deploy-int` (`-run '^TestDeployInt_'` on `DEPLOY_INT_GO_PACKAGES`:
  `./internal/cockpit/anchors`, `./internal/host`).
- **Routine `make test` (`test-unit`, `test-int`)** passes
  `-skip '^TestDeploy(Unit|Int)_'`, guaranteeing **zero duplicate execution**
  between `make test` and `make test-deploy` and zero collision with domain
  names such as `TestDeployment*`.
- **`internal/archtest` (`TestPackageTierPartitionCompleteness` &
  `TestDeployTierRegistryCompleteness`)** AST-scans every `*_test.go` file and
  fails closed if (a) any `*_test.go` package is unassigned, duplicated across
  routine tiers, or zero-test, (b) any `TestDeployUnit*` / `TestDeployInt*`
  function fails to match `^TestDeploy(Unit|Int)_` or appears in
  `./internal/archtest`, or (c) any package defining `TestDeployUnit_*` or
  `TestDeployInt_*` is missing from `DEPLOY_{UNIT,INT}_GO_PACKAGES`.

| Tier (`Makefile` Target) | Count | Exact Go Packages (`1 routine package = 1 tier`) | Boundary Contract (Happy Path + Edge/Fail-Closed) |
| --- | --- | --- | --- |
| **Prepare (`test-prepare`)** | **1** | `./internal/archtest` | Static Go AST/import graph boundaries, read-only tool guards, browser handle-canary AST guards, `TestSpawnObserverTestOnly`, `TestPackageTierPartitionCompleteness`, and `TestDeployTierRegistryCompleteness`. Zero external network fetches when cached lockfiles are already satisfied. |
| **Unit (`test-unit` / `test-deploy-unit`)** | **17** | `./cmd/gul` (default + `-tags release`), `./internal/app`, `./internal/auth`, `./internal/cockpit/contracts`, `./internal/cockpit/correlation`, `./internal/cockpit/fanin`, `./internal/cockpit/router`, `./internal/config`, `./internal/delivery/api`, `./internal/delivery/web`, `./internal/deployment`, `./internal/domain`, `./internal/engine`, `./internal/logging`, `./internal/push`, `./internal/settings`, `./internal/workspace` | **Zero external network / zero external producers.** Single-package domain invariants, parsers, contract pin/projection schemas, correlation graph & §6.8 cadence math, fan-in filtering, router policy enforcement, ConnectRPC/HTTP boundary protections (in-memory first; isolated local temp/loopback `httptest` allowed), CLI flag/diagnose/plist logic via `commandEnv` seam. Heavy `>8 MiB` multi-route streaming & multi-MiB log-rotation stress run as `TestDeployUnit_*` in `test-deploy-unit`. |
| **Integration (`test-int` / `test-deploy-int`)** | **14** | `./internal/cockpit/anchors`, `./internal/cockpit/clirunner`, `./internal/cockpit/serviceclient`, `./internal/dolgoraev2`, `./internal/files`, `./internal/storage`, `./internal/host`, `./test/acceptance/checks`, `./test/acceptance/handoffs`, `./test/acceptance/library/cmd/init02-host`, `./test/acceptance/library/fixture-renderer`, `./test/acceptance/resources`, `./test/acceptance/reviews`, `./test/acceptance/v2/mockdolgorae` | **Zero external network / zero live LLMs / zero external producer binaries.** Routine `test-int`: local SQLite v24 WAL (`v0->v24` & `version > 0` upgrade backup checks), local `O_NOFOLLOW` file watcher & `git` worktrees, local shim `clirunner`, Darwin `LOCAL_PEERCRED` UDS sockets, `dolgoraev2` supervision against local fake daemon, and assembled `Host` HTTPS/TLS + Cockpit composition on local contract fixtures. Heavy local macOS `hdiutil` APFS volume canonicalization and 10-way multi-host local-fixture `D50`/`R2-25`/`PlatformAcceptance` matrices run as `TestDeployInt_*` in `test-deploy-int`. |
| **E2E System (`test-e2e-system` / `test-deploy-e2e-system`)** | **1** | `./internal/desktop` + compiled CLI (`test-e2e-system`) / `Gul Candidate.app` packaging (`test-deploy-e2e-system`) | **Real built artifacts & native macOS runtime.** Routine `test-e2e-system`: `TestNativeWailsHTTPS`, desktop shell lifecycle, and compiled `gul` CLI binary smoke (isolated `HOME`/`CFFIXED_USER_HOME`/`TMPDIR`, scrubbed `DOLGORAE_*`, minimal `PATH`, pre-seeded `dolgorae_enabled: false`/`dolgorae_auto_start: false`, ephemeral `--port`, `--library-port=-1`). Final `test-deploy-e2e-system`: real `make app APP_CHANNEL=candidate` (`Gul Candidate.app`) packaging, manifest SHA-256 & `-tags=release` audit, similarly isolated `serve`/`Attach`/`diagnose --json` smoke, plus conditional `TestBranchBWKWebViewLiveHaeryong` when `../.producer-packets/k10-haeryong-epic018/haeryong` is present. |

**Downward Unit Relocations & Specific Go Test Classifications (`E35-T3`):**
- Move pure URL/query parser tests out of `internal/host/library_test.go`
  (`TestLibraryLogicalRedirect` and `TestValidLibraryViewQueryAllowsDraftIDExclusive`)
  into unit-level coverage (`internal/cockpit/contracts` or
  `internal/delivery/api`) so `internal/host` focuses on assembled host
  integration.
- Remediate `E8-FB-019` (`TestZeroPortSelectsFixedDefault` in
  `internal/host/host_test.go`): extract pure default-port resolution
  (`resolveListenPort(0) == DefaultPort`) into a deterministic unit assertion
  that always runs regardless of host port `17423` occupancy, and make the live
  bind check call `t.Skip("127.0.0.1:17423 occupied by active local Gul owner")`
  rather than silently returning `PASS` when `ErrPortCollision` occurs, while
  keeping explicit `ErrPortCollision` verification on an ephemeral occupied
  listener.
- In `cmd/gul`, keep all flag, `guardDevelopment`, `launchd-plist`, and
  `diagnose --json` report-formatting tests fast and in-process via `commandEnv`
  in `test-unit`; verify actual compiled `gul` binary invocation once in
  `test-e2e-system` and full `Gul Candidate.app` bundle packaging once in
  `test-deploy-e2e-system`.
- Rename only the **self-contained heavy internal tests** to `TestDeployUnit_*` /
  `TestDeployInt_*` (`testutil.RequireDeploy(t)`):
  - `TestDeployUnit_*`: `>8 MiB` multi-route streaming backpressure in
    `internal/delivery/api/cockpit_test.go` and multi-MiB concurrent log-rotation
    stress in `internal/logging/logging_test.go`.
  - `TestDeployInt_*`: `hdiutil` APFS case-insensitive volume mount test in
    `internal/cockpit/anchors/canonical_darwin_test.go`
    (`GUL_REQUIRE_APFS_ANCHOR_TEST=1`), `TestCockpitPodwayD50`
    (`cockpit_podway_qualification_test.go`), `TestCockpitE24R225`
    (`cockpit_docs_sync_usage_qualification_test.go`), `TestCockpitE26D50` &
    `TestCockpitE26R225` (`cockpit_e26_qualification_test.go`),
    `TestCockpitE28D50` & `TestCockpitE28R225`
    (`cockpit_e28_qualification_test.go`), and `TestCockpitPlatformAcceptance`
    (`cockpit_platform_acceptance_test.go`, keeping lighter single-concern tests
    in that file such as `TestCockpitWorkspaceScopeWithDolgoraeStopped`,
    `TestCockpitWatchOmitsServiceReadsWithoutWorkspaceScope`, and
    `TestCockpitPodwayWorktreeInventoryAndInvoke` in routine `test-int`).
  - Leave all `GUL_E*_*` / `GUL_K*_*` / `GUL_INIT0*_*` / `GUL_LIVE_*` opt-in
    external-binary tests untouched as explicit manual opt-in tests (unset by
    `scripts/run-hermetic-go-test.sh` so they skip cleanly in `0ms`).

### 3.2 Prose / Recipe / Source-Text Matching Audit & 1:1 Conversion Matrix

Every test that matches prose sentences in `docs/`, recipe strings in
`Makefile`, script strings in `package.json`, or raw `.ts`/`.tsx` source lines
via regex/brace-counting is dispositioned 1:1 below so zero product contracts
are silently dropped.

| Existing File & Test / Check | Fragile Prose / Text-Matching Pattern | Disposition | Replacement Behavioral / Structural Test Location & Rationale |
| --- | --- | --- | --- |
| `scripts/validate-product-makefile.mjs` + `scripts/test-validate-product-makefile.mjs` | Exact line-by-line `JSON.stringify(recipe) !== JSON.stringify(expected)` string comparison of `Makefile` recipes (`expectedRecipes`). Breaks on any benign flag, variable, or target refactor while proving zero runtime behavior. | **Remove** both files & convert underlying safety invariants (updating `Makefile` in `E35-T2`) | **Behavioral replacements:** (1) Required `Makefile` targets & `.gaori/tester.yaml` target parity checked structurally via `make -n <target>` dry-run & YAML/Make target-set parity test in `scripts/test-build-contracts.mjs` (`test-prepare`); (2) Opt-in live-env variable scrubbing (`GUL_RUN_*`, `GUL_LIVE_*`, `GUL_E*_*`, `GUL_K*_*`, `GUL_INIT0*_*`, `GUL_HAERYONG_*`, external API keys, `GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off`) moved into `scripts/run-hermetic-go-test.sh` unit-tested behaviorally by `scripts/test-run-hermetic-go-test.sh` (`test-unit`). |
| `scripts/check-sot.mjs` prose assertions + matching prose-mutation cases in `scripts/test-sot.mjs` | Exact English prose sentence matching (`currentTopology.split('\n').includes(sentence)`, `.includes('No Wails host exists.')`, `.includes('frontend bundle drift')`, `.includes('not partial promotion of E14-owned REQ-HOST-001/002')`) across `docs/architecture.md`, `docs/required-specs.md`, and `docs/implementation-memo.md`. | **Remove** prose-sentence checks; **Retain & Optimize** structural SOT checks | **Retained structural checks in `scripts/check-sot.mjs` (`test-prepare`):** Task ID append-only registry (`task-identities.json`), single batched Git history Task-ID non-deletion check (1 `git log` / `git cat-file --batch` subprocess instead of ~193 `git show` spawns), Roadmap §3/§4 Epic block order, DAG cycle/phase/predecessor integrity, `Active Task` / `Next` pointer rules, `<!-- contract-operation-map -->` 23-row Dolgorae v2 wire table, `REQ-*` ledger ID uniqueness & owner Task existence, `ADR-*` index/heading 1:1 parity, and relative Markdown file/heading anchor existence. |
| `scripts/validate-product-package.mjs` + `scripts/test-validate-product-package.mjs` | `JSON.stringify(manifest.scripts) !== JSON.stringify(expectedScripts)` exact command-string matching on `package.json` `"scripts"`. | **Convert** to structural manifest validator | Keep package identity (`@rootkernel/gul`, `private: true`, `type: "module"`), exact semver pins against `toolchain/versions.env`, banned fields (`trustedDependencies`, `overrides`, `resolutions`), and required script **keys** (`build`, `check:bundle`, `test`, `typecheck`, `dev`) without locking exact shell command strings. |
| `scripts/validate-product-go-manifest.mjs` + `scripts/test-validate-product-go-manifest.mjs` | Raw `goManifest.split("\n")` whitespace/line-order string matching on `go.mod`. | **Convert** to structured `go mod edit -json` AST validation | Parse `go.mod` via `go mod edit -json` (or structured JSON fixture input in unit tests) to assert `Module.Path`, `Go`, `Toolchain`, exact required dependency versions from `toolchain/versions.env`, zero `Replace`/`Exclude` entries, and zero retired `contract` or `google.golang.org/grpc` dependencies. |
| `frontend/scripts/check-haeryong-consumable.test.mjs` | Recursively reads every `frontend/src/**/*.{ts,tsx,css,mjs}` file as raw text on every `bun test` run to check `vendor/haeryong-k2` / `mountHaeryongScreens` / `consumable/screens.css` substrings. | **Remove** duplicate `bun test` file scan | Already enforced in Go by `internal/cockpit/contracts/haeryong_consumable_test.go` (relocate retirement guard into `internal/archtest` in `test-prepare` so static retirement checks run once in `test-prepare`). |
| `frontend/src/i18n/ko.test.ts` | `expect(ko[key].length).toBeGreaterThan(3)` arbitrary prose character-length check on 8 selected keys. | **Convert** to structural catalog completeness test | Assert every generated Protobuf enum value and every exported `ko` / `cockpitCopy` key is non-empty UTF-8 containing Korean Hangul (or approved brand identifiers `Gul`, `v0.2`, tool proper nouns) with zero leaked `UNSPECIFIED`/`STATE_`/`MODE_` enum tokens. |
| `frontend/src/resources-client.test.ts` & `frontend/src/reviews-client.test.ts` | Regex + brace-counting text parser (`haepariObjects`, `mulgaeObjects`, `expect(checked).toBe(14)`) reading `.ts`/`.tsx` source text to count literal `{tool: "haepari"\|"mulgae", operation: ...}` call sites. | **Remove** regex brace-scanners; **Convert** to TypeScript closed union types + behavioral client unit tests | Tighten `HaepariOperation` and `MulgaeOperation` in `frontend/src/resources-client.ts` / `frontend/src/reviews-client.ts` to closed TypeScript string-literal unions (`tsc --noEmit` rejects any non-admitted operation at compile time), and verify every client method's emitted `{tool, operation, params}` wire payload behaviorally against an in-memory capture transport. |
| `frontend/src/{channels,handoffs,memos,resources}-view.test.tsx` & `frontend/src/reviews-source-guard.test.ts` | Multiple ad hoc per-view `readFileSync` regex scanners asserting file lists (`expect(files).toEqual([...])`), element/attribute counts (`elements > 80`), and banned DOM/storage/route identifiers during `bun test`. | **Consolidate & Convert** | (1) Drop brittle file-count / JSX-element-count assertions. (2) Consolidate frontend security boundary static checks (`dangerouslySetInnerHTML`/`innerHTML`, `sessionStorage` confined strictly to `memos-storage.ts`, banned Sorage/Channel write routes, and `0` `Bun.spawnSync` in `frontend/src`) into one static guard `scripts/check-frontend-boundaries.mjs` executed once in **`test-prepare`** (+ positive/negative unit fixtures). (3) Verify inert plain-text rendering behaviorally in each view test by rendering XSS/Markdown link/HTML/URI canaries and asserting zero `<a>`, `<img>`, `<iframe>`, or leaked attributes in DOM. |

### 3.3 Frontend Bun In-Process Harness & Browser E2E Split (`Decision 4 = A`)

1. **Eliminate 13 `Bun.spawnSync` Child-VM Sites in `frontend/src/**/*.test.*`:**
   - Build a shared in-process DOM test harness `frontend/src/test-support/dom-harness.ts`
     that installs a clean per-test DOM/window environment, resets TanStack
     `QueryClient`, fake `sessionStorage`, `history`, timers, and mounted React
     roots in `afterEach`, and runs all interactive component tests directly
     inside the single `bun test` worker process (`0` `Bun.spawnSync` calls).
   - Replace the real-clock `2200ms`/`4400ms` sleeps in
     `frontend/src/handoffs-view.test.tsx` and `frontend/src/memos-view.test.tsx`
     by passing fast deterministic intervals (`backoffMs: [15, 30, 60]` or fake
     timers) into `useUnavailableToolRecovery` while asserting identical
     recovery and terminal-stop invariants.
2. **1:1 Migration of the 3 Synthetic TSX Browser Scripts:**
   `verify-settings.py`, `verify-operator.py`, and `verify-session-management.py`
   are retired from `e2e/scenarios.json`. Every product contract they exercised
   is preserved 1:1 at the proper layer:

| Retired Synthetic Browser Script (`e2e/scenarios.json`) | Scenarios / Assertions Previously Covered | New Authoritative Owner (`Bun Unit` vs. Real-Host `test-e2e-ui`) |
| --- | --- | --- |
| `frontend/browser/verify-settings.py` (`S1`) | Setup wizard enablement rules (Dolgorae-optional D50 setup completion, workspace/tool registration prerequisite), 6 Settings `<SubTabs>`, Port & Tailscale ON/OFF validation/pending-restart state, Podway DF-057 observed-digest adoption, Korean diagnostic copy, desktop vs mobile (`390x844`) responsive layout | **Component & state branch matrix -> `frontend/src/settings.test.tsx` & `frontend/src/tool-registry.test.tsx` (`test-unit`, in-process DOM)**; **End-to-end `S1` browser journey -> `frontend/browser/verify-v2-acceptance.py` (`test-e2e-ui`)**: add `S1` against the real Go HTTPS host + checked production bundle (first-run setup, Settings save/reload persistence, desktop + `390x844` layout overflow `0px`). |
| `frontend/browser/verify-operator.py` (`S3`, incl. `22s` `waitForTimeout(5500)`) | Typed permission/MCP/command/file/protected approval cards, `5s` `GetInteraction` poll recovery on revision conflict, protected-answer step-up/absence, bounded conversation turn progress | **Card matrix & `5s` poll timer -> `frontend/src/read-operator.test.tsx` (`test-unit`, deterministic fake/injected poll timer — `0ms` fixed sleep)**; **Real-host `S3` conversation & interaction E2E -> already covered and retained in `frontend/browser/verify-v2-acceptance.py` (`S3`) & `frontend/browser/verify-push.py` (`S4`)**. |
| `frontend/browser/verify-session-management.py` (`S7`) | Session rename/favorite/archive presentation, writer holder/release controls, retained `Close` pending/confirmed/named-recovery states | **Branch & error matrix -> `frontend/src/read-operator.test.tsx` & session-control unit tests (`test-unit`)**; **Real-host `S7` retained close & recovery E2E -> already covered and retained in `frontend/browser/verify-v2-acceptance.py` (`S7`)**. |
| `decode_registered_workspace_id` offline checks inside `frontend/browser/verify-v2-acceptance.py` | Pure offline Python parser/validation cases embedded inside the E2E script | **Move down to `e2e/test_run.py` (`test-unit`)** so `test-e2e-ui` executes only real browser-to-host journeys. |

3. **Resulting Split of Routine `test-e2e` (`test-e2e-system` -> `test-e2e-ui`) vs. Final `test-deploy-e2e` (`test-deploy-e2e-system` -> `test-deploy-e2e-ui`):**
   - **Routine `test-e2e-system` (`make test`):** Single-compile native macOS
     `WKWebView` core boundary pass
     (`GUL_RUN_NATIVE_WAILS_TEST=1 go test -race -timeout=10m -tags gul_test_probe -count=1 -run '^TestNativeWailsHTTPS$' ./internal/desktop`
     plus non-probe `./internal/desktop` shell lifecycle tests in one invocation
     where compatible, or single probe compile skipping `TestBranchBWKWebViewLiveHaeryong`
     and `TestInit02NativeWailsK2`) plus a fast compiled `gul` binary CLI
     boundary smoke (`gul serve`, `gul launchd-plist`, `gul diagnose --json`,
     and production-path development-guard refusal under isolated `HOME`,
     `CFFIXED_USER_HOME`, and `TMPDIR`, scrubbed `DOLGORAE_*` env vars, minimal
     `PATH`, temporary `0700` `--data-directory` pre-seeded with
     `dolgorae_enabled: false` / `dolgorae_auto_start: false`, free ephemeral
     `--port`, and `--library-port=-1`).
   - **Routine `test-e2e-ui` (`make test`):** Builds `./test/acceptance/v2` and
     `./test/acceptance/library/cmd/fixture-host` **once** per run into a
     run-scoped temp directory (`GUL_E2E_BIN_DIR`), verifies the checked
     frontend bundle is present without re-running `bun install`, and runs the
     3 essential lightweight real-host Headless Chromium E2E campaigns
     (`GUL_TEST_HEADED=1` opt-in):
     1. `frontend/browser/verify-v2-acceptance.py` (`S1, S2, S3, S5, S6, S7, S8, S9, S10` on Chromium)
     2. `frontend/browser/verify-push.py` (`S4`)
     3. `frontend/browser/verify-library-shell.py --mode routine` (core I6 v2 single-gateway `/r/`·`/rd/` opaque-sandbox Published & Draft Reader journey + remote credential-strip & `<ErrorCard>` correlation smoke)
   - **Deploy `test-deploy-e2e-system` (`make test-deploy`):** Packages a real
     isolated `Gul Candidate.app` (`make app APP_OUTPUT=<isolated-tmp>/app APP_CHANNEL=candidate`),
     verifies `package-manifest.json` SHA-256 digests and `go version -m`
     `-tags=release`, runs isolated `Gul Candidate.app/Contents/MacOS/gul`
     `serve` + `Attach` + `diagnose --json` smoke (isolated `HOME`,
     `CFFIXED_USER_HOME`, and `TMPDIR`, scrubbed `DOLGORAE_*` env vars, minimal
     `PATH`, temporary `--data-directory` pre-seeded with
     `dolgorae_enabled: false` / `dolgorae_auto_start: false` or an isolated
     fake socket path, free ephemeral `--port`, and `--library-port=-1`), and
     preserves the existing
     conditional `TestBranchBWKWebViewLiveHaeryong` run when
     `../.producer-packets/k10-haeryong-epic018/haeryong` is present on disk
     (logging an explicit `SKIP` notice when absent, matching current
     `Makefile` behavior without blocking self-contained Epic closeouts).
   - **Deploy `test-deploy-e2e-ui` (`make test-deploy`):** Runs disjoint heavy
     browser matrices:
     1. `frontend/browser/verify-library-shell.py --mode deploy` (remaining
        extended Library console, two-step lifecycle impact, worker-blocked Blob
        fallback, and multi-tab stream sharing scenarios against the real Go
        HTTPS host + checked bundle).
     2. `frontend/browser/verify-correlation.py` (intentional synthetic 9-area
        `correlation-setup.tsx` TLS matrix verifying all 72 combinations of 9
        cockpit areas x 4 viewports `1440x900`/`1280x900`/`834x1194`/`390x844` x
        light/dark themes, keyboard/Escape focus return, `0px` overflow, and `0`
        handle leaks without spinning up 9 real producer daemons; real-host
        cross-tool correlation remains verified by `E31`'s opt-in acceptance
        campaign).

### 3.4 Mock / Stub / Fake Policy & Cycle-Free `internal/testutil` Layout

1. **Test Double Policy:**
   - **No Fragile Interaction Mocks:** Do not introduce mock frameworks or
     assertions coupled to internal helper call counts/ordering when observable
     state, returned DTOs, persisted SQLite records, or emitted wire requests
     prove the contract.
   - **Consumer-Owned Stateful Fakes First:** Use deterministic in-memory or
     local-UDS/CLI Fakes that enforce domain/protocol invariants (`mockdolgorae`,
     `test/acceptance/{checks,handoffs,resources,reviews,library/fixture-renderer}`,
     fake `SessionClock` / `BoundaryClock` / `fanin.Clock`).
   - **Minimal Fault-Injection Stubs:** Use narrow stubs strictly to inject
     external hazards that real local dependencies cannot trigger
     deterministically (`stopLifecycle` stop failure, `ServeInspector` unsafe
     Tailnet states, truncated/stalled `io.Pipe` streams, `STORAGE_UNAVAILABLE`
     error envelopes, clock expiry).
2. **Import-Cycle-Free Helper Split (`internal/testutil` vs. `internal/testutil/hostseed`):**
   - **`internal/testutil` (stdlib-only — zero internal Gul imports):** Owns
     `TempDir(t testing.TB, prefix string) string`,
     `RetainOnFailure(t testing.TB, label string, paths ...string)`, and
     `RequireDeploy(t testing.TB)` so same-package unit/integration tests inside
     `internal/storage` and `internal/auth` can import `internal/testutil`
     without creating an import cycle.
   - **`internal/testutil/hostseed` (imports `internal/storage` & `internal/auth`):**
     Owns immutable `sync.OnceValues` baseline templates for higher-level
     consumers (`internal/host`, `internal/delivery/api`):
     - **Seeded SQLite v24 Snapshot:** Initializes one clean `schemaVersion = 24`
       SQLite database (and one variant with a pre-configured `Argon2id`
       password account using real production `auth.FirstRunSetup` cost) once
       per test binary, checkpoints WAL (`PRAGMA wal_checkpoint(TRUNCATE)`), and
       copies the `.sqlite` bytes into each test's isolated `0700` directory
       whenever migration/FirstRunSetup itself is not under test.
     - **Seeded Loopback TLS Certificate (`localhost.pem`):** Generates one
       valid ECDSA P-256 `127.0.0.1` SAN certificate/key PEM once per test
       binary and copies `0600` bytes into isolated `Host` `DataDirectory`
       fixtures whenever certificate generation/rotation itself is not under
       test.
   - **Cached Fixture Executables:** Wrap `checks.Build`
     (`test/acceptance/checks/fixture.go`) and `reviews.Build`
     (`test/acceptance/reviews/fixture.go`) with package-level `sync.OnceValues`
     compiling once per test binary and copying/hardlinking into per-test `dir`
     so per-test `<binary>.json` and `<binary>.calls` sidecars remain 100%
     isolated.

### 3.5 Two-Cadence `Makefile` (`make test` vs. `make test-deploy`) & `.gaori/tester.yaml` Architecture (`Decision 5 = A`, `Decision 6`)

#### Orthogonal Layer vs. Cadence Principle

- **Pyramid Layer Axis (`unit` -> `int` -> `e2e`) Governs External Boundaries:**
  - `unit` (`test-unit`, `test-deploy-unit`) and `int` (`test-int`, `test-deploy-int`)
    never touch external networks, live LLMs, external test DBs, or external
    producer binaries.
  - `e2e` (`test-e2e`, `test-deploy-e2e`) is the only layer that exercises
    compiled deliverables (`gul`, `Gul Candidate.app`), browsers, and native
    `WKWebView`.
- **Cadence Axis (`make test` vs. `make test-deploy`) Governs Execution Weight & Frequency:**
  - **Everyday Development & Per-Task Gate (`make test`):** Executes sequentially
    `test-prepare` -> `test-unit` -> `test-int` -> `test-e2e`
    (`test-e2e-system` -> `test-e2e-ui`). Must exit `0` at the completion of
    every Task (`E35-T1`..`E35-T5` and all subsequent Gul Tasks).
  - **Epic Closeout, Initiative Closeout & Version Release Gate (`make test-deploy`):**
    Executes sequentially in **`unit -> int -> e2e`** order: `test-deploy-unit`
    -> `test-deploy-int` -> `test-deploy-e2e` (`test-deploy-e2e-system` ->
    `test-deploy-e2e-ui`). Runs strictly the heavy self-contained suites
    excluded from `make test` (**zero duplicate execution with `make test`**).
    Initiative acceptance and Version Release additionally run their dedicated
    opt-in external-producer acceptance campaigns as specified in `TESTING.md`
    and the active Initiative dossier.

#### Target DAG, Hung-Process Safety Timeouts & Zero-Duplication Contract (13 Primary Targets)

| Target | Cadence & Layer Rule | Exact Responsibilities & Safety `-timeout` |
| --- | --- | --- |
| `test-prepare` | Routine (`make test`) — local static/AST only | 1. `./scripts/toolchain-check.sh` (single invocation; checks satisfied local caches without unconditional downloads); 2. `bash -n scripts/*.sh` & `bash scripts/check-go.sh`; 3. Structured validators (`validate-product-go-manifest.mjs`, `validate-product-package.mjs`, `validate-frontend-config.mjs`, `check-frontend-boundaries.mjs`, `test-build-contracts.mjs`) + unit tests; 4. `./scripts/check-sot.sh`, `node scripts/test-sot.mjs`, `node scripts/check-scenarios.mjs`, `git --no-pager diff --check`; 5. `node api/scripts/api-command.mjs check`, `bun run typecheck`, `bun frontend/scripts/check-bundle.mjs`; 6. `GOTOOLCHAIN=local go test -timeout=5m ./internal/archtest`. |
| `test-unit` | Routine (`make test`) — internal `unit` | 1. Fast script/runner unit tests: `./scripts/test-toolchain-check.sh --mode routine`, `scripts/test-run-hermetic-go-test.sh`, `python3 -B e2e/test_run.py`, `python3 scripts/test-backup-gul.py --mode routine`, `python3 -B scripts/test-package-app.py`; 2. `bun run test` (in-process DOM, `0` `Bun.spawnSync`, `0` multi-second sleeps); 3. Go unit tier (**17 packages**): `scripts/run-hermetic-go-test.sh go test -race -timeout=10m -skip '^TestDeploy(Unit\|Int)_' $(UNIT_GO_PACKAGES)` + `scripts/run-hermetic-go-test.sh go test -race -timeout=5m -tags release -skip '^TestDeploy(Unit\|Int)_' ./cmd/gul`. |
| `test-int` | Routine (`make test`) — internal `int` | Go integration tier (**14 packages**): `scripts/run-hermetic-go-test.sh go test -race -timeout=15m -skip '^TestDeploy(Unit\|Int)_' $(INT_GO_PACKAGES)`. |
| `test-e2e-system` | Routine (`make test`) — lightweight system E2E | Native `WKWebView` core boundary + shell lifecycle (`GUL_RUN_NATIVE_WAILS_TEST=1 go test -race -timeout=10m -tags gul_test_probe -count=1 -skip '^(TestBranchBWKWebViewLiveHaeryong\|TestInit02NativeWailsK2)$' ./internal/desktop`) + compiled `gul` binary (`serve` / `diagnose --json` / `launchd-plist` / development-guard refusal) smoke (`scripts/verify-cli-smoke.py` with isolated `HOME`/`CFFIXED_USER_HOME`/`TMPDIR`, scrubbed `DOLGORAE_*`, minimal `PATH`, pre-seeded `dolgorae_enabled: false`/`dolgorae_auto_start: false`, ephemeral `--port`, `--library-port=-1`). |
| `test-e2e-ui` | Routine (`make test`) — lightweight browser E2E | Pre-builds `./test/acceptance/v2` and `./test/acceptance/library/cmd/fixture-host` once into `GUL_E2E_BIN_DIR`, then runs `python3 -B e2e/run.py` (`verify-v2-acceptance.py` [`S1..S3, S5..S10`] + `verify-push.py` [`S4`]) and `python3 -B frontend/browser/verify-library-shell.py --mode routine`. |
| `test-e2e` | Routine (`make test`) — E2E orchestrator | Runs separate sequential `$(MAKE) --no-print-directory test-e2e-system` then `$(MAKE) --no-print-directory test-e2e-ui` recipe lines (safe under `make -j`). |
| `test` | Routine full gate (`prepare -> unit -> int -> e2e`) | Separate sequential recipe lines (or `.NOTPARALLEL:`) invoking `bash scripts/with-test-go.sh $(MAKE) --no-print-directory <stage>` for `test-prepare`, `test-unit`, `test-int`, and `test-e2e` so `make -j` preserves strict stage ordering. |
| `test-deploy-unit` | Closeout / Release (`make test-deploy`) — heavy internal `unit` | `python3 scripts/test-backup-gul.py --mode deploy`, `./scripts/test-toolchain-check.sh --mode deploy`, and `GUL_TEST_DEPLOY=1 scripts/run-hermetic-go-test.sh go test -race -timeout=15m -count=1 -run '^TestDeployUnit_' $(DEPLOY_UNIT_GO_PACKAGES)` (`>8 MiB` multi-route streaming backpressure & multi-MiB concurrent log-rotation stress). |
| `test-deploy-int` | Closeout / Release (`make test-deploy`) — heavy internal `int` | `GUL_TEST_DEPLOY=1 GUL_REQUIRE_APFS_ANCHOR_TEST=1 scripts/run-hermetic-go-test.sh go test -race -timeout=25m -count=1 -run '^TestDeployInt_' $(DEPLOY_INT_GO_PACKAGES)` (local macOS `hdiutil` APFS case-insensitive volume canonicalization and 10-way multi-host `D50`/`R2-25` & `TestDeployInt_CockpitPlatformAcceptance` internal-fixture matrices). |
| `test-deploy-e2e-system` | Closeout / Release (`make test-deploy`) — heavy system E2E | 1. Real `make app APP_OUTPUT=<isolated-tmp>/app APP_CHANNEL=candidate` (`Gul Candidate.app`), `package-manifest.json` SHA-256 & `go version -m` `-tags=release` verification, and isolated `serve`/`Attach`/`diagnose --json` smoke (isolated `HOME`/`CFFIXED_USER_HOME`/`TMPDIR`, scrubbed `DOLGORAE_*`, minimal `PATH`, pre-seeded `dolgorae_enabled: false`/`dolgorae_auto_start: false` or isolated fake socket path, ephemeral `--port`, `--library-port=-1`); 2. Conditional live K10 `WKWebView` check (`TestBranchBWKWebViewLiveHaeryong`, `-timeout=15m`) when `../.producer-packets/k10-haeryong-epic018/haeryong` is present on disk (explicit `SKIP` log when absent). |
| `test-deploy-e2e-ui` | Closeout / Release (`make test-deploy`) — heavy browser E2E | 1. `python3 -B frontend/browser/verify-library-shell.py --mode deploy` (real Go HTTPS host extended Library console, lifecycle impact, worker-blocked Blob fallback, multi-tab stream sharing); 2. `python3 -B frontend/browser/verify-correlation.py` (72-case 9-area x 4-viewport x light/dark synthetic correlation layout & focus matrix). |
| `test-deploy-e2e` | Closeout / Release (`make test-deploy`) — deploy E2E orchestrator | Runs separate sequential `$(MAKE) --no-print-directory test-deploy-e2e-system` then `$(MAKE) --no-print-directory test-deploy-e2e-ui` recipe lines (safe under `make -j`). |
| `test-deploy` | Closeout / Release final gate (`unit -> int -> e2e`) | Separate sequential recipe lines (or `.NOTPARALLEL:`) invoking `bash scripts/with-test-go.sh $(MAKE) --no-print-directory <stage>` for `test-deploy-unit`, `test-deploy-int`, and `test-deploy-e2e` (zero overlap with `make test`, safe under `make -j`). |

**Standalone Backward-Compatible Aliases (Never Invoked by `make test` or `make test-deploy`):**
- `check` -> `$(MAKE) --no-print-directory test-prepare`
- `test-sot` -> `./scripts/check-sot.sh && node scripts/test-sot.mjs`
- `test-ui` -> `$(MAKE) --no-print-directory test-e2e-ui`
- `test-library-shell` -> standalone wrapper running full `frontend/browser/verify-library-shell.py` (`routine` + `deploy`)
- `test-desktop-webview` -> `$(MAKE) --no-print-directory test-e2e-system`
- `test-serial` -> retained alias invoking `test-prepare`, `test-unit`, `test-int`, and `test-e2e` on separate sequential `$(MAKE) --no-print-directory <stage>` recipe lines (safe under `make -j`)

#### `.gaori/tester.yaml` v2 Alignment (14 Commands; Parent Ceilings >= Child Sums)

```yaml
version: 2
commands:
  toolchain-check:
    command: ["make", "toolchain-check"]
    tags: [toolchain, check]
    parser: generic
    timeout_sec: 300
  test-prepare:
    command: ["make", "test-prepare"]
    tags: [prepare, static, test]
    parser: generic
    timeout_sec: 900
  test-unit:
    command: ["make", "test-unit"]
    tags: [unit, test]
    parser: generic
    timeout_sec: 1200
  test-int:
    command: ["make", "test-int"]
    tags: [integration, test]
    parser: generic
    timeout_sec: 1800
  test-e2e-system:
    command: ["make", "test-e2e-system"]
    tags: [e2e, system, desktop, test]
    parser: generic
    timeout_sec: 1200
  test-e2e-ui:
    command: ["make", "test-e2e-ui"]
    tags: [e2e, ui, test]
    parser: generic
    timeout_sec: 1800
  test-e2e:
    command: ["make", "test-e2e"]
    tags: [e2e, test]
    parser: generic
    timeout_sec: 3000
  test:
    command: ["make", "test"]
    tags: [full, routine, test]
    parser: generic
    timeout_sec: 7200
  test-deploy-unit:
    command: ["make", "test-deploy-unit"]
    tags: [deploy, unit]
    parser: generic
    timeout_sec: 1200
  test-deploy-int:
    command: ["make", "test-deploy-int"]
    tags: [deploy, integration]
    parser: generic
    timeout_sec: 2400
  test-deploy-e2e-system:
    command: ["make", "test-deploy-e2e-system"]
    tags: [deploy, e2e, system, desktop]
    parser: generic
    timeout_sec: 2400
  test-deploy-e2e-ui:
    command: ["make", "test-deploy-e2e-ui"]
    tags: [deploy, e2e, ui]
    parser: generic
    timeout_sec: 2400
  test-deploy-e2e:
    command: ["make", "test-deploy-e2e"]
    tags: [deploy, e2e]
    parser: generic
    timeout_sec: 4800
  test-deploy:
    command: ["make", "test-deploy"]
    tags: [deploy, release, closeout]
    parser: generic
    timeout_sec: 8400
```
*(Note: `timeout_sec` values in `.gaori/tester.yaml` and `-timeout` flags on
`go test` are hung-process safety ceilings only, never performance gates.)*

## 4. Epic `E35` Sequential Task Breakdown (`E35-T1`..`E35-T5`)

Every Task MUST leave `make test` green (`exit 0`) at its completion commit.

### `E35-T1`: Failure-Only Artifact Harness, Narrow Production Seams (`BoundaryClock` + `600ms` Sleep Removal) & Seeded Snapshots
- **Predecessors:** `E31-T2`
- **Owned Deliverables:**
  1. **Cycle-Free Failure-Only Artifact Retention (`internal/testutil` & Python E2E helper):**
     - Create stdlib-only `internal/testutil` (`TempDir`, `RetainOnFailure`,
       `RequireDeploy`) emitting redacted failure diagnostics to
       `/private/tmp/gul-test-failures/<run-id>/<sanitized-test>/`
       (`GUL_TEST_FAILURE_DIR` override; `0700` dirs / `0600` files, **excluding**
       `localhost.pem` private keys, carrier files, browser profile directories,
       and raw SQLite DB copies; writing only non-sensitive SQLite summary JSON
       with `user_version`, migration versions, and table row counts; redacting
       auth cookie/token headers in `gul.log`) with `FAILURE_ARTIFACTS=<path>`
       strictly when `t.Failed()` is true, and enforcing `0/0/0` removal when
       `!t.Failed()`.
     - Create `frontend/browser/harness_artifacts.py` with equivalent
       failure-only retention (`gul.log`, daemon logs, console/page errors, last
       URL, DOM/screenshot dump; same `0700`/`0600` & secret-exclusion rules)
       and strict `0/0/0` cleanup on pass.
     - Add unit tests verifying both branches (pass -> `0` retained files;
       simulated failure -> redacted diagnostics + `FAILURE_ARTIFACTS=`).
  2. **Open the 8 Narrow Zero/Nil-Default Production Testability Seams (§2.2):**
     - `internal/delivery/api/auth.go` & `internal/host/host.go`: add independent
       `host.Config.BoundaryClock` (nil -> `time.Now`, never aliasing
       `SessionClock`) wired into `BrowserBoundary`, implemented in tests as a
       race-safe advancing real clock with an `atomic.Int64` offset
       (`time.Now().Add(time.Duration(offsetNanos.Load()))`, never frozen) so
       read-polling loops (`e28WaitDolgoraeHealth`) never hit HTTP `429`; convert
       the real-clock `600ms` and `1s` mutation-budget delays across
       `newPlatform` (`cockpit_platform_acceptance_test.go`),
       `cockpit_e28_qualification_test.go`, `cockpit_mulgae_acceptance_test.go`,
       `library_test.go`, and `internal/delivery/api/library_native_test.go` to
       `BoundaryClock.Advance(600ms)` / `Advance(1s)` and verify
       `TestLibraryHostContextStreamingBackpressureAndClose` passes **both with
       and without `-race`** (`E26-FB-010`).
     - `internal/storage/sqlite.go`: guard pre-step `Backup` in `migrate` with
       `if version > 0` so empty `version == 0` initialization skips the 24
       `.gul-migration-v0..v23-*.sqlite` `VACUUM INTO` files while preserving all
       24 `schema_migrations` digests and `verifyDatabaseVersion(24)`; assert in
       `internal/storage/sqlite_test.go` that `version == 0` leaves `0`
       `.gul-migration-v*` files while upgrading an existing `version > 0` DB
       creates a `.gul-migration-v*` backup file.
     - `cmd/gul/main_darwin.go`: extract unexported `commandEnv` seam with
       production defaults.
     - `internal/dolgoraev2/manager.go`: add zero-default `LookPath`,
       `ReadinessWindow`, `AutoStartRetryInterval`, and `DisableEnvFallback`
       fields on `ManagerConfig`.
     - `internal/cockpit/anchors/git_command.go`: cache resolved `git` binary
       path per `PATH` string.
     - `internal/cockpit/contracts/{sorage.go,haeryong_k2.go}`: reuse
       `readSorageManifest()` with cloned return data and `sync.OnceValues` for
       `HaeryongRemoteErrorFields()`.
     - `internal/files/watch.go`: add zero-default `watchCoalesceInterval` seam
       and deterministic burst-coalescing regression test (`E6-FB-002`).
     - `internal/auth/{session.go,principal.go}`: add zero-default stream-poll
       and lifecycle-tick interval seams.
  3. **`sync.OnceValues` Seeded Fixture Templates (`internal/testutil/hostseed`):**
     - Create `internal/testutil/hostseed` providing `sync.OnceValues` seeded
       v24 SQLite snapshots (empty + pre-hashed `Argon2id` account) and seeded
       `localhost.pem` copy helpers, plus `sync.OnceValues` binary caching in
       `test/acceptance/checks/fixture.go` and
       `test/acceptance/reviews/fixture.go` (preserving per-test `.json`/`.calls`
       sidecar isolation).
  4. **Canonical Docs (D49):** Record ADR and architecture/spec notes for `E35`
     testability seams and SQLite `version == 0` initialization behavior, and
     record informational post-`T1` Go package timings.
- **Verification:** `go test -count=3 -timeout=30m ./internal/host` (without `-race`, proving
  `E26-FB-010` closure), `make test`, `bash scripts/check-sot.sh`,
  `node scripts/test-sot.mjs`, `git diff --check`.

### `E35-T2`: Eliminate Prose/Recipe/Source-Regex Tests & Co-Update `Makefile` Validators
- **Predecessors:** `E35-T1`
- **Owned Deliverables:**
  1. Retire `scripts/validate-product-makefile.mjs` and
     `scripts/test-validate-product-makefile.mjs`, **updating `Makefile`
     (`test-prepare` and `test-unit`) in the same Task** to replace those calls
     with `scripts/run-hermetic-go-test.sh` (centralizing `GOTOOLCHAIN=local
     GOPROXY=off GOSUMDB=off` and all `env -u` external opt-in / API-key
     scrubbing) +
     `scripts/test-run-hermetic-go-test.sh` and structural Makefile/Gaori
     target-parity check `scripts/test-build-contracts.mjs`.
  2. Remove literal English prose-sentence checks in `scripts/check-sot.mjs`
     (and matching prose-mutation cases in `scripts/test-sot.mjs`) while
     retaining all structural DAG, Task-ID registry, wire-table, `REQ-*`,
     `ADR-*`, and relative-link/anchor checks; batch `readGitEvidence` into a
     single `git log` / `git cat-file --batch` subprocess.
  3. Convert `scripts/validate-product-package.mjs` (drop exact `scripts`
     command-string matching; keep identity, exact version pins, required script
     keys, and banned override fields) and
     `scripts/validate-product-go-manifest.mjs` (`go mod edit -json` structured
     inspection instead of raw line splitting).
  4. Remove `frontend/scripts/check-haeryong-consumable.test.mjs` and consolidate
     the `vendor/haeryong-k2` retirement guard into `internal/archtest`.
  5. Convert `frontend/src/i18n/ko.test.ts` away from arbitrary string-length
     checks, replace regex brace-counters in `frontend/src/resources-client.test.ts`
     and `frontend/src/reviews-client.test.ts` with closed TypeScript operation
     literal unions + behavioral payload tests, and replace per-view
     `readFileSync` JSX/regex source scanners (`channels-view.test.tsx`,
     `handoffs-view.test.tsx`, `memos-view.test.tsx`, `resources-view.test.tsx`,
     `reviews-source-guard.test.ts`) with `scripts/check-frontend-boundaries.mjs`
     (wired into `Makefile` `test-prepare` + unit fixtures) paired with
     behavioral DOM canary rendering tests in each view test file.
- **Verification:** `make test`, `bash scripts/check-sot.sh`,
  `node scripts/test-sot.mjs`, `git diff --check`.

### `E35-T3`: Exclusive 33-Package `unit`/`int` Partition, `TestDeploy{Unit,Int}_*` Wiring & In-Process Frontend Bun Suite
- **Predecessors:** `E35-T2`
- **Owned Deliverables:**
  1. **Go 33-Package Exclusive Partition, `TestDeploy{Unit,Int}_*` Split & Incremental `Makefile` Wiring (§2.3, §3.1, §3.5):**
     - Define canonical routine package lists (`PREPARE_GO_PACKAGES` [1],
       `UNIT_GO_PACKAGES` [17], `INT_GO_PACKAGES` [14],
       `E2E_SYSTEM_GO_PACKAGES` [1]) and deploy lists (`DEPLOY_UNIT_GO_PACKAGES`,
       `DEPLOY_INT_GO_PACKAGES`) in `scripts/go-test-tiers.sh`.
     - Add `TestPackageTierPartitionCompleteness` and
       `TestDeployTierRegistryCompleteness` in `internal/archtest`.
     - Classify self-contained heavy internal tests under `TestDeployUnit_*` and
       `TestDeployInt_*` (`testutil.RequireDeploy(t)`) and disjoint
       `--mode routine` / `--mode deploy` flags on `scripts/test-backup-gul.py`
       and `scripts/test-toolchain-check.sh` (keeping manual `GUL_E*_*` /
       `GUL_LIVE_*` / `GUL_INIT0*_*` external-binary suites untouched as manual
       opt-in tests).
     - Co-update `Makefile` targets `test-unit`, `test-int`, `test-deploy-unit`,
       and `test-deploy-int` (with explicit `-timeout` ceilings and
       `.gaori/tester.yaml` entries) in `E35-T3` **and** update the transitional
       targets so zero tests drop between `T3` and `T4`: (1) `test-serial`
       invokes `test-int` (keeping `check` until `T5` finalization), and
       (2) `test-desktop-webview` (or the Go part of `test-e2e-system`) runs
       `-skip '^(TestBranchBWKWebViewLiveHaeryong|TestInit02NativeWailsK2)$' ./internal/desktop`
       in a single invocation so all non-unit `internal/desktop` and
       `INT_GO_PACKAGES` tests stay covered when `test-unit` narrows to 17
       packages.
     - Relocate misplaced pure unit tests out of `internal/host`
       (`TestLibraryLogicalRedirect`, `TestValidLibraryViewQueryAllowsDraftIDExclusive`),
       fix `TestZeroPortSelectsFixedDefault` (`E8-FB-019`) with deterministic
       unit port resolution + explicit `t.Skip` on live `17423` occupancy, adopt
       `internal/testutil/hostseed` snapshots across host/API tests where
       migration/cert-gen is not under test, and migrate `cmd/gul` unit tests to
       `commandEnv`.
  2. **Frontend Bun In-Process Migration (§3.3):**
     - Add `frontend/src/test-support/dom-harness.ts` and refactor all 13
       `Bun.spawnSync` sites across the 12 frontend test files to execute
       in-process with deterministic `afterEach` cleanup (`0` `Bun.spawnSync`
       calls remaining in `frontend/src`, enforced by
       `scripts/check-frontend-boundaries.mjs`).
     - Replace `2200ms`/`4400ms` real-clock sleeps in
       `frontend/src/handoffs-view.test.tsx` and
       `frontend/src/memos-view.test.tsx` with injected fast `backoffMs`
       intervals.
- **Verification:** `make test`, `make test-deploy-unit`, `make test-deploy-int`,
  `bash scripts/check-sot.sh`, `node scripts/test-sot.mjs`, `git diff --check`.

### `E35-T4`: E2E Split (`test-e2e` vs. `test-deploy-e2e`, `system` & `ui`), Synthetic TSX Harness Retirement & E2E `Makefile` Wiring
- **Predecessors:** `E35-T3`
- **Owned Deliverables:**
  1. **1:1 Migration & Removal of Synthetic TSX Browser Scripts (§3.3):**
     - Migrate remaining component/timer branch assertions from
       `verify-settings.py`, `verify-operator.py` (eliminating `22s` of
       `waitForTimeout(5500)`), and `verify-session-management.py` into
       `frontend/src/settings.test.tsx`, `frontend/src/tool-registry.test.tsx`,
       and `frontend/src/read-operator.test.tsx`.
     - Extend `frontend/browser/verify-v2-acceptance.py` with real-host `S1`
       (first-run setup, Settings persistence, desktop + `390x844` layout
       checks), update both `e2e/scenarios.json` and `scripts/check-scenarios.mjs`
       (`campaignScripts` reduced from 5 entries to the 2 real-host scripts
       `verify-v2-acceptance.py` and `verify-push.py`) so all `S1..S10`
       scenarios remain registered across `verify-v2-acceptance.py`
       (`S1..S3, S5..S10`) and `verify-push.py` (`S4`), and delete
       `verify-settings.py`,
       `verify-operator.py`, and `verify-session-management.py`.
     - Move offline `decode_registered_workspace_id` unit tests into
       `e2e/test_run.py` (`test-unit`).
  2. **Disjoint Routine `test-e2e` vs. Final `test-deploy-e2e` & `Makefile` Wiring (§3.3, §3.5):**
     - Split `frontend/browser/verify-library-shell.py` into disjoint
       `--mode routine` (`test-e2e-ui`) and `--mode deploy`
       (`test-deploy-e2e-ui`), sharing pre-built `GUL_E2E_BIN_DIR` binaries and
       `harness_artifacts.py` failure-only retention (`0/0/0` on pass).
     - Wire `test-e2e-system` (core `WKWebView` + `scripts/verify-cli-smoke.py`
       with isolated `HOME`/`CFFIXED_USER_HOME`/`TMPDIR`, scrubbed `DOLGORAE_*`,
       minimal `PATH`, pre-seeded `dolgorae_enabled: false`/`dolgorae_auto_start: false`,
       ephemeral `--port`, `--library-port=-1`), `test-e2e-ui`, `test-e2e`,
       `test-deploy-e2e-system` (isolated `Gul Candidate.app` packaging +
       manifest/`-tags=release`/similarly isolated `serve`/`Attach`/`diagnose --json`
       smoke + conditional `TestBranchBWKWebViewLiveHaeryong` when K10 packet is
       present), `test-deploy-e2e-ui` (`verify-library-shell.py --mode deploy` +
       72-case `verify-correlation.py`), `test-deploy-e2e`, and `test-deploy`
       directly in `Makefile`.
- **Verification:** `make test`, `make test-deploy`, `node scripts/check-scenarios.mjs`,
  `bash scripts/check-sot.sh`, `node scripts/test-sot.mjs`, `git diff --check`.

### `E35-T5`: Pipeline Deduplication Audit, `.gaori/tester.yaml` Finalization, Docs Sync & Full `E35` Closeout Acceptance
- **Predecessors:** `E35-T4`
- **Owned Deliverables:**
  1. **Finalize Zero-Duplication `Makefile` Facade & `.gaori/tester.yaml` (§3.5):**
     - Audit and finalize `test-prepare` (single `toolchain-check.sh` call, zero
       unconditional network downloads when lockfiles are satisfied, zero
       duplicate checks across `make test` and `make test-deploy`) and thin
       standalone backward-compatible aliases (`check`, `test-sot`, `test-ui`,
       `test-library-shell`, `test-desktop-webview`, `test-serial`).
     - Finalize `.gaori/tester.yaml` to the 14 aligned v2 commands (§3.5, parent
       `timeout_sec` ceilings >= sequential child sums) and verify 1:1 target
       parity via `scripts/test-build-contracts.mjs`.
  2. **Canonical Documentation Synchronization:**
     - Update `TESTING.md` (documenting `make test` vs. self-contained
       `make test-deploy` vs. manual opt-in producer/Initiative campaigns),
       `AGENTS.md` (Project Configuration command facade list),
       `docs/architecture.md` (§17.1 command facade),
       `docs/implementation-memo.md` (§10 command contract & `E35` closeout
       summary), and `docs/deferred-feedback.md` (marking `E6-FB-002`,
       `E8-FB-019`, and `E26-FB-010` implemented in `E35`).
  3. **Full `E35` Epic-Closeout Structural Acceptance Campaign (§5):**
     - Execute **both** `make test` **and** `make test-deploy` on the clean
       closeout candidate, record pre/post wall-clock observations strictly as
       informational notes in `docs/implementation-memo.md` (zero time
       assertions), and verify `0/0/0` post-run process/socket/temp-file cleanup
       and untouched protected user directories.

## 5. Epic `E35` Structural Acceptance Gates (Zero Quantitative Time Thresholds)

`E35` closes only when all structural gates below pass on a clean working tree:

1. **Zero Duplicate Execution & Layer Isolation Across Both Cadences (`make test` & `make test-deploy`):**
   - `TestPackageTierPartitionCompleteness` and
     `TestDeployTierRegistryCompleteness` (`internal/archtest`) pass: all 33
     `*_test.go`-bearing Go packages map 1:1 to routine `{prepare, unit, int, e2e-system}`
     with 0 overlaps and 0 zero-test packages, and every
     `func TestDeploy{Unit,Int}_*` package is registered 1:1 in
     `DEPLOY_{UNIT,INT}_GO_PACKAGES`.
   - `unit` (`test-unit`, `test-deploy-unit`) and `int` (`test-int`,
     `test-deploy-int`) pass under `scripts/run-hermetic-go-test.sh`
     (`GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off` and all live/producer opt-in env vars scrubbed),
     and `make test-deploy` completes cleanly without requiring external
     `.producer-packets` or live LLM accounts.
   - `make -n test` confirms sequential `test-prepare -> test-unit -> test-int -> test-e2e`
     (`test-e2e-system -> test-e2e-ui`) with every static check and package tier
     executed at most once.
   - `make -n test-deploy` confirms sequential `test-deploy-unit -> test-deploy-int -> test-deploy-e2e`
     (`test-deploy-e2e-system -> test-deploy-e2e-ui`) with zero re-execution of
     routine `make test` cases.
2. **Zero Prose/Recipe/Source-Regex Tests & 100% Behavioral Coverage Parity:**
   - `scripts/validate-product-makefile.mjs`,
     `scripts/test-validate-product-makefile.mjs`,
     `frontend/scripts/check-haeryong-consumable.test.mjs`,
     `frontend/src/reviews-source-guard.test.ts`, and the 3 synthetic TSX
     browser scripts (`verify-settings.py`, `verify-operator.py`,
     `verify-session-management.py`) are absent.
   - `node scripts/check-scenarios.mjs` confirms `S1..S10` remain registered and
     exercised across real-host `test-e2e-ui` campaigns, and `0` `Bun.spawnSync`
     calls remain in `frontend/src/**/*.test.*`.
3. **Flake Remediation & Determinism Without `-race`:**
   - `go test -count=5 -timeout=15m ./internal/host -run 'TestLibraryHostContextStreamingBackpressureAndClose|TestLibraryHostRenderLifecycle|TestZeroPortSelectsFixedDefault'`
     passes **without `-race`** and with `-race` (`E26-FB-010`, `E8-FB-019`
     closed), with real `600ms` mutation sleeps replaced by `BoundaryClock`
     advancement.
   - `go test -race -count=5 -timeout=15m ./internal/files -run 'TestWatch'` passes
     deterministically (`E6-FB-002` closed).
4. **Public Contract & Migration Safety Invariance:**
   - `make api-check` and `make frontend-check` report zero generated wire or
     bundle drift.
   - Storage and auth tests pass all `v0 -> v24` (`0` `.gul-migration-v*`
     files, all 24 `schema_migrations` digests verified) and `version > 0`
     upgrade backup checks plus `Argon2id` hash-prefix checks.
5. **Failure-Only Artifact Retention & Pass Cleanup (`0/0/0`):**
   - Dedicated unit/harness tests verify that a simulated failing test writes
     redacted diagnostics under `GUL_TEST_FAILURE_DIR` and prints
     `FAILURE_ARTIFACTS=`, while comparing pre/post run snapshots for full
     passing `make test` and `make test-deploy` shows **0 newly leaked**
     `/tmp/gul-*` directories (never deleting pre-existing `/tmp/gul-*` dirs),
     **0** orphan sockets, **0** leaked child processes, and **0** mutations in
     `~/.dolgorae`,
     `~/Library/Application Support/Gul`, `~/.sorage`, `~/.haepari`, or sibling
     tool repositories.
6. **Full Routine & Deploy Pipelines, Gaori Config & SOT Integrity:**
   - `make test` exits `0`.
   - `make test-deploy` (`test-deploy-unit -> test-deploy-int -> test-deploy-e2e`)
     exits `0`.
   - `.gaori/tester.yaml` (14 commands) validates cleanly and matches `Makefile`
     targets 1:1.
   - `bash scripts/check-sot.sh`, `node scripts/test-sot.mjs`, and
     `git --no-pager diff --check` exit `0`.
