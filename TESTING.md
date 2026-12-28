# Testing and developer commands

## Current Dolgorae v2 Test Contract (v0.1.0, E35 two-cadence pipeline)

Gul v0.1.0 connects to Dolgorae v2 (`v0.2.0`) over a local peer-authenticated
Unix domain socket HTTP/1.1 JSON + SSE API (`internal/dolgoraev2`). The retired
v0.1 `contract/` module, `make contract-check`, gRPC gateway, and legacy
`provisioning-input.json` captures are preserved only on branch `legacy/v0.1-h4`.

The Makefile defines a zero-duplication, two-cadence command facade aligned 1:1
with `.gaori/tester.yaml` (14 commands; parent `timeout_sec` ceilings >= sum of
children). All `unit` and `int` Go commands run through
`scripts/run-hermetic-go-test.sh` (`GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off`
with all `GUL_RUN_*`, `GUL_LIVE_*`, `GUL_E*_*`, `GUL_K*_*`, `GUL_INIT0*_*`,
`GUL_HAERYONG_*`, and external LLM API-key variables unset). All timings are
strictly informational (zero quantitative time gates).

1. **Everyday / per-Task gate — `make test` (`test-prepare -> test-unit -> test-int -> test-e2e`):**
   - `make test-prepare` runs a single full `./scripts/toolchain-check.sh`,
     verifies local `node_modules` presence (no unconditional `go mod download`
     or `bun install`), `bash -n scripts/*.sh`, `scripts/check-go.sh`,
     structured manifest/package/build-contract/frontend-config validators,
     `scripts/check-frontend-boundaries.mjs` (`--self-test` and
     `--enforce-no-spawn-sync`), `scripts/check-sot.sh`, `node scripts/test-sot.mjs`,
     `node scripts/check-scenarios.mjs`, `git --no-pager diff --check`,
     `node api/scripts/api-command.mjs check`, `bun run typecheck`,
     `bun frontend/scripts/check-bundle.mjs`, and `./internal/archtest`.
   - `make test-unit` runs routine script/runner unit tests
     (`test-toolchain-check.sh --mode routine`, `e2e/test_run.py`,
     `scripts/test-backup-gul.py --mode routine`, `scripts/test-package-app.py`,
     `frontend/browser/test_harness_artifacts.py`,
     `scripts/test-run-hermetic-go-test.sh`), in-process `bun run test`, and the
     18-package Go unit tier + `-tags release ./cmd/gul` (skipping
     `^TestDeploy(Unit|Int)_`).
   - `make test-int` runs the 15-package Go integration tier (skipping
     `^TestDeploy(Unit|Int)_`).
   - `make test-e2e` runs `test-e2e-system` (core native macOS `WKWebView` +
     compiled `gul` binary smoke via `scripts/verify-cli-smoke.py`) followed by
     `test-e2e-ui` (pre-built `GUL_E2E_BIN_DIR` real-host Headless Chromium
     campaigns: `e2e/run.py` running `verify-v2-acceptance.py`
     [`S1..S3, S5..S10`] and `verify-push.py` [`S4`], plus
     `frontend/browser/verify-library-shell.py --mode routine`; set
     `GUL_TEST_HEADED=1` for visible browser/WKWebView windows).
2. **Epic / Initiative closeout & release gate — `make test-deploy` (self-contained; no routine test-tier re-execution):**
   - `make test-deploy-unit` runs `test-toolchain-check.sh --mode deploy`,
     `scripts/test-backup-gul.py --mode deploy`, and `TestDeployUnit_*`
     (`GUL_TEST_DEPLOY=1`).
   - `make test-deploy-int` runs `TestDeployInt_*` (`GUL_TEST_DEPLOY=1`,
     `GUL_REQUIRE_APFS_ANCHOR_TEST=1`, including local macOS APFS
     canonicalization and `TestDeployInt_CockpitPlatformAcceptance`).
   - `make test-deploy-e2e` runs `test-deploy-e2e-system` (isolated
     `Gul Candidate.app` packaging + `--verify-release` CLI smoke + conditional
     K10 `TestBranchBWKWebViewLiveHaeryong` when present) followed by
     `test-deploy-e2e-ui` (`verify-library-shell.py --mode deploy` +
     `verify-correlation.py`).
     Note: `make app` invokes `scripts/package-app.sh`, which runs
     `toolchain-check.sh --go-only` and `make frontend-check` as pre-packaging
     release-bundle guards.
   - Requires zero external `.producer-packets` or live LLM accounts.
3. **Manual opt-in external-producer / live LLM / Initiative campaigns:**
   - Explicit `GUL_E*_*`, `GUL_K*_*`, `GUL_HAERYONG_*`, `GUL_INIT0*_*`, and
     `GUL_LIVE_*` suites remain standalone manual commands (scrubbed in
     `unit`/`int` by `scripts/run-hermetic-go-test.sh`).
   - Opt-in real-daemon E2E: `GUL_LIVE_DOLGORAE_E2E=1 GUL_LIVE_DOLGORAE_BIN=/path/to/dolgorae
     bash scripts/with-test-go.sh env GOTOOLCHAIN=local go test -v -race -count=1 ./internal/host -run TestLiveGulDolgoraeV2EndToEnd`.
4. **Standalone backward-compatible aliases** (never invoked by `make test` or `make test-deploy`):
   - `make check` -> `test-prepare`
   - `make test-sot` -> `scripts/check-sot.sh` + `node scripts/test-sot.mjs`
   - `make test-ui` -> `test-e2e-ui`
   - `make test-library-shell` -> `frontend/browser/verify-library-shell.py --mode all`
   - `make test-desktop-webview` -> `test-e2e-system`
   - `make test-serial` -> `test-prepare -> test-unit -> test-int -> test-e2e`

> **E35 migration note on historical sections below:** References in older
> task sections to `scripts/validate-product-makefile.mjs`,
> `scripts/test-validate-product-makefile.mjs`,
> `frontend/src/reviews-source-guard.test.ts`, and synthetic TSX browser scripts
> (`verify-settings.py`, `verify-operator.py`, `verify-session-management.py`)
> reflect the pre-`E35` suite. Those artifacts were retired in `E35-T2`/`E35-T4`
> in favor of `scripts/run-hermetic-go-test.sh`,
> `scripts/test-build-contracts.mjs`, `scripts/check-frontend-boundaries.mjs`,
> in-process Bun unit tests, and real-host `verify-v2-acceptance.py`.
> `TestCockpitPlatformAcceptance` and heavy matrix tests (`TestCockpitE24R225`,
> `TestCockpitE26D50`, `TestCockpitE26R225`, `TestCockpitE28D50`,
> `TestCockpitE28R225`, `TestCockpitPodwayD50`, `TestDarwinAPFSStoredCase`,
> `TestHaeryongProxyStreamingBackpressure`,
> `TestRotationStaysBoundedWithConcurrentWriters`) were renamed in `E35-T3` to
> `TestDeploy{Unit,Int}_*` (`make test-deploy-unit` / `make test-deploy-int`,
> requiring `GUL_TEST_DEPLOY=1`).
> `TestLibraryHostContextStreamingBackpressureAndClose` retains its name and now
> uses `host.Config.BoundaryClock` (`E26-FB-010` resolved in `E35-T1`).

### E19-T1 K1 correlation context

Use the Dolgorae v0.2.0 release-mode binary identified by the commit and
SHA-256 in [Initiatives §10.1](docs/initiatives/README.md#101-init-01-cockpit-foundation).

```sh
GUL_K1_DOLGORAE_E2E=1 GUL_K1_DOLGORAE_BIN=/path/to/pinned/dolgorae \
  bash scripts/with-test-go.sh go test -v -race -count=1 ./internal/host -run '^TestK1DolgoraeContext$'
```

The test checks the binary digest and runs the pinned Dolgorae fake Codex
fixture from the sibling checkout. It creates private HOME, daemon and Gul
data directories and connects Gul to the test socket with auto-start disabled.
The smoke checks creation, detail readback, each filter and their intersection
and verifies that stopping Gul leaves the same daemon serving. Cleanup closes
the test sessions, verifies the child identity and reaps the child. Use
`lsof` for the process and socket checks. E19-T2 owns provider environment
observation and the complete INIT-01 campaign.

### E19-T2 INIT-01 acceptance

Run these commands on interactive, unsandboxed macOS arm64 with the pinned Go
toolchain, Python 3.11 or newer, `lsof`, Chrome and `playwright-cli`. Use a
case-insensitive volume for `/tmp`. Set `K1` to the absolute path of the
Dolgorae v0.2.0 binary from commit
`2e5235a3b9d2d51cb463bee6bbe2ca145b219622`, with SHA-256
`92ec5a5aaf5d6a097ffdfc767faebcb3c42011bc7679d8a127d0a4bd57b0b066`.
Keep the pinned `fake_codex.py` available in the sibling Dolgorae checkout.

```sh
report_dir=$(mktemp -d /tmp/gul-init01-reports.XXXXXX)
report_dir=$(cd "$report_dir" && pwd -P)
GUL_INIT01_ACCEPTANCE=1 GUL_INIT01_DOLGORAE_BIN="$K1" \
  GUL_INIT01_REPORT_OUT="$report_dir/acceptance.json" \
  bash scripts/with-test-go.sh env GOTOOLCHAIN=local go test -v -race -count=1 \
  ./internal/host -run '^TestINIT01Acceptance$'

GUL_RUN_NATIVE_WAILS_TEST=1 \
  bash scripts/with-test-go.sh env GOTOOLCHAIN=local go test -v -race -count=1 ./internal/desktop

python3 -B test/acceptance/init01/run.py \
  --dolgorae-bin "$K1" --codex-bin "$CODEX_BIN" --codex-sha256 "$CODEX_SHA256" \
  --report-out "$report_dir/phase4.json"
```

Run Phase 4 from the clean candidate commit. Supply the approved Codex
binary and its SHA-256 in `CODEX_BIN` and `CODEX_SHA256`. The server check
runs this binary against accountless loopback Responses and uses a pinned
stdio fixture for the deterministic protected-answer sequence. The app check
packages `Gul Candidate.app` and runs the native window test. Chrome uses
separate profiles for Mac-local and loopback-Serve remote origins.

Both opt-in campaigns write their reports atomically and audit their isolated
processes and sockets before removing scratch. The reports contain observed
check outcomes and artifact digests. Provider environment captures and tool
traffic are private scratch inputs. The Coordinator records the fresh test,
SOT, live-account and campaign results in the promoted evidence package after
verification.

```sh
env -u GUL_INIT01_ACCEPTANCE -u GUL_RUN_NATIVE_WAILS_TEST make test
bash scripts/check-sot.sh
node scripts/test-sot.mjs
git diff --check
```

The live-account smoke at the top of this file requires separate approval.
Retain its Codex CLI version and SHA-256 with its results. The two E19-T2
opt-in tests skip during the default suite.

### E20-T2 Library shell

The default Go and Bun suites cover the HTTP grant boundary, discovery and
CSP, typed render-session responses, principal cleanup and the page channel.
Run the checked bundle against the Gul-owned renderer on interactive,
unsandboxed macOS with Chrome and `playwright-cli`.

```sh
bash scripts/with-test-go.sh make frontend-check
bash scripts/with-test-go.sh make test-library-shell
GUL_RUN_NATIVE_WAILS_TEST=1 \
  bash scripts/with-test-go.sh go test -v -race -count=1 ./internal/desktop -run '^TestNativeWailsHTTPS$'
```

The standalone browser target keeps the default scenario registry intact.
The [fixture README](test/acceptance/library/README.md) lists the EPIC-014
reuse paths and the separate shared Tailnet cookie-header observation.
The native probe exercises the WKWebView document grant, reload, revocation
and child-frame isolation. Socket-capable Go and browser runs require an
environment that permits private loopback and Unix-socket binds.

### E21-T3 Library Reader and attachments

Run focused Go race, Bun and TypeScript checks during iteration. Rebuild the
embedded bundle with `make generate-frontend` before freezing. Freeze from
`git status --porcelain=v1 -uall -z`. Sort changed paths by bytes and hash
each path, NUL, the hex SHA-256 of its file bytes, and newline into the
candidate digest. Record the count and digest in the local E21-T3 candidate
manifest.

Run these gates once in order on the frozen candidate and compare the
manifest before and after the campaign.

```sh
go test ./internal/archtest
make frontend-check
env GUL_HAERYONG_K2_ROOT="$K2_ROOT" bash scripts/with-test-go.sh env GOTOOLCHAIN=local go test -race -count=1 -timeout=3m ./internal/host -run '^TestHaeryongK2UDSSmoke$' -v
env GUL_RUN_NATIVE_WAILS_TEST=1 bash scripts/with-test-go.sh env GOTOOLCHAIN=local go test -race -count=1 -timeout=3m ./internal/desktop -run '^TestNativeWailsHTTPS$' -v
bash scripts/with-test-go.sh make test-library-shell
env -u GUL_HAERYONG_K2_ROOT make test
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git diff --check
```

The K2 smoke checks the delivered artifacts and runs only against an owned
short scratch profile. The CLI pairs through the profile's loopback daemon.
It uses a separate client directory and credential under that profile. The
smoke reads the current configuration revision, applies shell registration
and renderer mapping through separate plan/apply calls, and checks a fresh
Describe on the verified socket. A renderer mapping plan or apply refusal
fails the smoke with its stage and public code. The smoke dispatches zero
render Open calls and compares the real origin-state metadata excluding
access time.

The browser target uses the actual Gul Serve admission, HTTPS auth and
Library routes with a disposable UDS producer. Check the attachment's
download event, filename and bytes in Chromium and use a worker-blocked
context for the bounded Blob path. The worker tests reject a mismatched
replacing client ID and consumed, expired and dead-client transfers. A K2
file error after claim keeps the viewer URL, shows the Korean download
alert and leaves the render Open count unchanged. Tailnet admission tests
cover duplicate security headers, a revoked session and routes assigned to
E21-T4. The local synthetic save route returns 404. The
native Wails gate covers the main-frame grant on entry, raw return, reload
and position requests.
Record the engine and scope of each executed test. Live renderer and
physical phone acceptance belong to E21-T5.
The browser reports whether its worker exposes `FetchEvent.replacesClientId`
and verifies top-level streaming even when the field is absent. The second
tab tries an unregistered guess when the browser omits that field and tries
the live ID when it supplies the field. Both cases exercise expiry and a
replay of the consumed URL. The worker-blocked context checks the server's
404 and Blob size ceiling. In Chrome 158, the private ID and live registering
client are required. If an unused ID is disclosed, a same-origin tab can
present it because Chrome omits the replacing client ID.

### E21-T1 Haeryong K2 adapter

Run `bash scripts/with-test-go.sh make test-library-shell` on a host that
permits sockets and Playwright. The checked Gul bundle uses an isolated K2
wire fixture for Open, renewal, session and CSP checks and Mac-local Context
proof. It verifies remote Context denial and attachment delivery. Go fixtures
cover shared fan-in, resync, socket swap and principal-end retry.

Run the opt-in smoke against the immutable K2 delivery root.

```sh
GUL_HAERYONG_K2_ROOT="$K2_ROOT" \
  bash scripts/with-test-go.sh env GOTOOLCHAIN=local go test -race -count=1 -timeout=3m \
  ./internal/host -run '^TestHaeryongK2UDSSmoke$' -v
```

The smoke verifies the three artifact hashes and starts the delivered daemon
on a short owned profile under `/tmp`. It exercises the UDS adapter, profile
reads, text intake, byte range, events and principal-end without an open
render. Cleanup stops the owned daemon, removes the profile and compares
real origin-state metadata before and after. Live Open, renew and Close
belong in an isolated macOS account or VM for E21-T5. The opt-in D18
source-build test is historical and was removed with the pairing adapter.

### E22-T1 Podway CLI contract

Run the affected Go race suite with the isolated Podway v0.2.19 binary, then
check the source-of-truth documents.

```bash
GUL_E22_PODWAY_BIN=/tmp/gul-e22-isolated-builds/bin/podway bash scripts/with-test-go.sh go test -race -count=1 ./internal/domain ./internal/cockpit/... ./internal/host
bash scripts/check-sot.sh && node scripts/test-sot.mjs
```

`TestPodwayV0219Contract` checks the binary SHA-256 and manifest digest,
creates a disposable Git repository with isolated HOME, TMPDIR and XDG
directories, and reads all twelve results through Gul. The real-binary test
skips when `GUL_E22_PODWAY_BIN` is unset.

### E22-T2 linked worktrees and Podway Watch

Run the Go race suite outside the sandbox so the host and delivery API
fixtures can bind sockets. Use the isolated Podway v0.2.19 binary and check
the source-of-truth documents.

```bash
GUL_E22_PODWAY_BIN=/tmp/gul-e22-isolated-builds/bin/podway bash scripts/with-test-go.sh go test -race -count=1 ./internal/cockpit/... ./internal/workspace ./internal/host ./internal/delivery/api
bash scripts/check-sot.sh && node scripts/test-sot.mjs
git diff --check
```

### E22-T3 Workflow views

Run the Bun suite, rebuild the embedded bundle and compare it to a fresh build.

```bash
bun run typecheck
bun test frontend
make generate-frontend
make frontend-check
bash scripts/check-sot.sh && node scripts/test-sot.mjs
git diff --check
```

The Workflow fixtures check the four authenticated Cockpit POSTs, Watch
replay and inventory refresh on resync, revision-bound graph overlays, and
exact integers beyond the JavaScript safe range. They cover the archive cap,
one Invoke per archive detail click, and escaped structured values in the
Mac-local item detail. The item detail control requires `local_ingress`.
`TestCockpitListWorktreesReturnsVerifiedLocalIngress` checks the HTTP response
for a local browser, the desktop and verified remote ingress.

### E22-T4 Podway qualification

Run outside the sandbox so the host fixtures can bind loopback and Unix
sockets. Run the unit gate with and without the isolated Podway executable.

```bash
env -u GUL_E22_PODWAY_BIN bash scripts/with-test-go.sh make test-deploy-int
GUL_E22_PODWAY_BIN=/tmp/gul-e22-isolated-builds/bin/podway \
  GUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh go test -race -count=1 ./internal/host -run '^TestDeployInt_CockpitPodwayD50$'
```

Both runs include `TestDeployInt_CockpitPodwayD50` (renamed from `TestCockpitPodwayD50` in `E35-T3`; requires `GUL_TEST_DEPLOY=1`). Its fixtures cover an unregistered
Podway, a missing binary, a mismatched identity digest and an incompatible
worktree writer. Each case exercises the Dolgorae session lifecycle, Library
bootstrap and Workspace listing on the same host. Separate cases exercise
Workflows with Dolgorae disabled and with Dolgorae enabled and its socket absent.

The opt-in run also includes `TestPodwayV0219Contract` and
`TestCockpitPodwayV0219Qualification`. Run them directly to see each result.

```bash
GUL_E22_PODWAY_BIN=/tmp/gul-e22-isolated-builds/bin/podway \
  bash scripts/with-test-go.sh go test -v -race -count=1 \
  ./internal/cockpit/clirunner ./internal/host \
  -run '^(TestPodwayV0219Contract|TestCockpitPodwayV0219Qualification)$'
```

The opt-in tests require an absolute path to the pinned v0.2.19 build from
`669c6f86`. They verify its SHA-256
`03d8817bec6969c53c739acfefe36978d2334478b268d67897357c08c428eab4`
and compare the reported manifest digest to Gul's pin. They create disposable
Git worktrees and isolated HOME, XDG and TMPDIR directories under `/tmp`.
An unset variable skips the two real-binary tests. A set but empty, relative
or incorrect path fails them.

```bash
bash scripts/with-test-go.sh go test -count=1 ./internal/archtest
bash scripts/check-sot.sh && node scripts/test-sot.mjs
git diff --check
```

### E23-T1 PANEL integration

Use the two isolated K3 executables below. The fixtures verify each SHA-256
and version/manifest identity before seeding a disposable repository and Store
with physical temporary paths and isolated HOME, XDG and TMPDIR. The PANEL
fixture also verifies the published profile against its identity.

| Executable | SHA-256 | Contract manifest digest |
|---|---|---|
| `/tmp/init03-isolated-bins/podway-panel` | `0526c49568071d3b82412b8e7a28937fdc6b485e765cd3cbbeb6e4d5b63bc727` | `sha256:59ac63a58840bf78726d8c4b5e33318344a06b2ed09bdea00e275e797a8a90af` |
| `/tmp/init03-isolated-bins/podway-v0.2.19` | `03d8817bec6969c53c739acfefe36978d2334478b268d67897357c08c428eab4` | `sha256:5adf1b330eadafaf6f5e72f3741d0289c76a6d1753fb39a88ee0fd3ccae0c5ea` |

After updating generated API and frontend artifacts, run the integrated
checks in an environment that permits loopback, Unix sockets and Chrome.

```bash
make generate-api
make generate-frontend
make api-check
make frontend-check
bun run typecheck
bun run test
GUL_E22_PODWAY_BIN=/tmp/init03-isolated-bins/podway-v0.2.19 \
GUL_E23_PODWAY_PANEL_BIN=/tmp/init03-isolated-bins/podway-panel \
  bash scripts/with-test-go.sh go test -race -count=1 ./internal/domain ./internal/cockpit/... ./internal/settings ./internal/delivery/api ./internal/host ./internal/archtest
python3 -B frontend/browser/verify-v2-acceptance.py # historical E23-T1 ran retired verify-settings.py
make check
bash scripts/check-sot.sh
node scripts/test-sot.mjs
git diff --check
```

The CLI fixtures cover malformed probes, missing required reads, pin mismatch
and the static error table's exit matching. The two legacy qualification tests
cover the interim twelve reads and flagless v2 archive list.
`TestCockpitPodwayPanelArchive` covers desktop adoption, PANEL observation and
two real archive pages on one worktree, including foreign cursor rejection and
native token redaction. The Settings browser fixture exercises cancellation,
explicit confirmation and stale revision recovery.

### E22-T5 Gaori Checks contract

`TestCockpitGaoriChecks` builds the scripted [Checks fixture](test/acceptance/checks/README.md)
and drives ListWorktrees, Invoke, Watch and Focus over the authenticated
host with two linked worktrees. The E23-T2 commands below exercise the
same fixture with the OBSRV-006 wire shapes.

### E22-T6 Checks views

Run `bun run typecheck` and `bun run test` from the repository root.
Regenerate and verify the checked bundle with `make generate-frontend` and
`make frontend-check`.

### E23-T2 Gaori cutover

Run the Go suite below outside the sandbox for the HTTPS and Unix socket
cases. The three opt-in tests skip when their individual variables are
unset. The qualification command sets all three. Set variables to
absolute paths of the pinned executables. A missing file, wrong hash or
relative path fails the corresponding test.

| Variable | Build | SHA-256 |
| --- | --- | --- |
| `GUL_E23_GAORI_BIN` | gaori-obsrv006 v0.2.0 | `1212df7a28bcbf949410691d062966044e6c3192514945c6b1233f1380a85de1` |
| `GUL_E23_GAORI_OBSRV005_BIN` | gaori-obsrv005 v0.1.21 | `4583d287b8892aa68ed2482cace76d13d036f711933d7d90dd2767c45b5e6392` |
| `GUL_E22_GAORI_BIN` | K3 gaori-v0.1.20 | `6f9b60e12d8903b971e9e75ea9ab6a8aea695dae955c35bd2801080e82023360` |

```sh
bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/domain ./internal/cockpit/... ./internal/archtest ./test/acceptance/checks/...

GUL_E23_GAORI_BIN=/tmp/init03-isolated-bins/gaori-obsrv006 \
GUL_E23_GAORI_OBSRV005_BIN=/tmp/init03-isolated-bins/gaori-obsrv005 \
GUL_E22_GAORI_BIN=/tmp/init03-isolated-bins/gaori-v0.1.20 \
  GUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh go test -v -race -count=1 ./internal/host \
    -run '^(TestCockpitGaori.*|TestDeployInt_CockpitPlatformAcceptance)$'
bash scripts/with-test-go.sh make check
bash scripts/check-sot.sh
node scripts/test-sot.mjs
git diff --check
```

`TestCockpitGaoriOBSRV006` checks the exact nine reads and fourteen errors,
then seeds one successful and one failing terminal run in an isolated
checkout. The host test verifies two keyset pages, terminal Watch, the
attempt and excerpt digest chain, stats, estimate and an unconfigured
sibling. The v0.1.21 and v0.1.20 tests verify incompatible registration
and zero producer reads after the probe.

### E23-T3 Gaori qualification

Run this command outside the sandbox for the HTTPS and Unix socket fixtures.
It uses the OBSRV-006 pin from the table above and skips when
`GUL_E23_GAORI_BIN` is unset. The held checks use `python3` from `PATH`.

```sh
GUL_E23_GAORI_BIN=/tmp/init03-isolated-bins/gaori-obsrv006 \
  bash scripts/with-test-go.sh go test -v -race -count=1 ./internal/host \
    -run '^TestCockpitGaoriOBSRV006Qualification$'
```

Each subtest uses its own checkout, host and Gaori environment.

- `RunningToPassed` holds a real check while CLI list and Gul list and Watch
  report it as running. Releasing it changes the same attempt to passed.
- `KilledToAbandoned` kills Gaori and verifies the producer's abandoned
  classification in Gul list and Watch while the check is still held.
- `ExcerptIntegrity` compares the producer digests with the excerpt bytes,
  checks path redaction and markup escaping, and expects a content-free
  HTTP 502 after tampering with the excerpt file.
- `ScopedRerunCollision` replaces a scoped slot. Its stale attempt returns
  HTTP 409 for detail and excerpt, and the latest attempt returns the new
  verified excerpt.
- `FailureFilePrivacy` checks for two absolute-path canaries in both browser
  ingresses across worktree inventory, Watch, list, detail and excerpt.
- `UnconfiguredToConfiguredEmpty` adds valid configuration to the same
  checkout and checks that its open Watch changes from empty to current
  with zero runs and a later observation time.

### E29-T1 Sorage Gate K6 UDS adapter and contract (live suite superseded by E31-T1)

> **Superseded live suite (`E31-T1`, `SVC-007`):** After `E31-T1` re-pinned
> `contracts.SorageContractPin` to Sorage `EPIC-028` (`sha256:5db6253e...`),
> `GUL_E29_SORAGE_BIN` (`sorage-epic026`) exercises the pre-`EPIC-028`
> pin-mismatch fail-closed refusal (`TestSorageEPIC026PreEPIC028PinMismatchFailClosed`),
> while the full live UDS compatibility + Channels + correlation suite moved to
> `TestCockpitE31SorageEPIC028` under [E31-T1](#e31-t1-live-gaori-ctxrf-and-sorage-epic-028-integration).

Run from the Gul repository root with prepared dependency caches, loopback and
Unix domain sockets enabled, and external network access blocked. Default
fixture-only runs need no Sorage binary: `test/acceptance/handoffs/` serves the
non-normative Sorage Gate K6 UDS fixture on `<Root>/run/daemon.sock` (`0700`
directory, `0600` socket) with live `/aquarium/v1/describe`,
`/aquarium/v1/operations`, `/api/v1/changes`, `?disposition=attachment`, K6
preconditions, and `E28-FB-001` deletion lifecycle guards, removing all
temporary directories on cleanup.

| Opt-in variable | Binary path | Producer version | SHA-256 |
| --- | --- | --- | --- |
| `GUL_E29_SORAGE_BIN` | `/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init06-bins/sorage-epic026/sorage` | `sorage-epic026` (Gate K6, runtime `0.1.6`) | `1ee60019e3ecc781985eec30134c861ffb74d916eeed920fba0f1888dc86c2e1` |
| `GUL_E29_SORAGE_V016_BIN` | `/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init06-bins/sorage-v0.1.6/sorage` | `sorage v0.1.6` (pre-EPIC-026 fail-closed check) | `31e2a3ec197b03ce4c3f99779cd271c7482d78e1e0da3169d3ffc074b595b228` |

`scripts/run-hermetic-go-test.sh` (used by `test-unit`, `test-int`,
`test-deploy-unit`, and `test-deploy-int`; verified by
`scripts/test-run-hermetic-go-test.sh` and `scripts/test-build-contracts.mjs`)
unsets both `GUL_E29_SORAGE_BIN` and `GUL_E29_SORAGE_V016_BIN`, so real-binary
tests run only when opted in explicitly. Unset skips cleanly; a relative path,
missing file, or SHA-256 mismatch fails closed.

Isolation rules for the real-binary runs (`TestSorageEPIC026RealUDSAdapter` and
`TestSorageV016RealFailClosed`):

- Copies each pinned binary into a short `0700` `/private/tmp/e29-*` directory
  (keeping `<SORAGE_HOME>/run/daemon.sock <= 103` bytes), re-hashes the copy
  against the pinned SHA-256, and executes only the copy.
- Sets a clean environment (`HOME`, `TMPDIR`, `SORAGE_HOME` inside the temp
  directory, `SORAGE_WEB_SUPPRESS_OPEN=1`, `PATH=/usr/bin:/bin`) and initializes
  Sorage on a free loopback port (`sorage init --non-interactive --port <port> --json`).
  Never reads or mutates `~/.sorage`, `~/.dolgorae`, or
  `~/Library/Application Support/Gul`.
- Starts the isolated daemon via `sorage daemon start --json`, connects Gul
  solely over bearer-free UDS `<SORAGE_HOME>/run/daemon.sock` (zero token
  files, zero `Authorization` headers), exercises live Describe/Manifest,
  `runtime.changes` Watch polling, Handoffs/Memos CRUD + pagination +
  `Idempotency-Mode: replay-only`, `?disposition=attachment` downloads,
  Mac-local `admin_config` (`runtime.reload`, `config.update` with `If-Match` +
  `expectedRevision`), and daemon stop -> `unavailable` + restart recovery;
  `TestSorageV016RealFailClosed` verifies pre-EPIC-026 `sorage v0.1.6` fails
  closed (`unavailable`, HTTP `502`, zero fallback).
- Cleanup runs `sorage daemon stop --json`, verifies the recorded PID exits, and
  removes the `/private/tmp/e29-*` directory.

Focused fixture, policy, frontend, and Makefile checks:

```sh
env -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/cockpit/... ./internal/settings ./internal/delivery/api ./internal/delivery/web \
  ./internal/archtest ./test/acceptance/handoffs
env -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN GUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/host -run 'TestCockpitSorage|TestSorage|TestDeployInt_CockpitE28|TestDeployInt_CockpitPlatformAcceptance'
bun run typecheck && bun test && bash scripts/with-test-go.sh make frontend-check
node scripts/test-build-contracts.mjs
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

Opt-in real Gate K6 `sorage-epic026` + pre-EPIC-026 `sorage v0.1.6` tests (must
report zero skips):

```sh
GUL_E29_SORAGE_BIN=/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init06-bins/sorage-epic026/sorage \
GUL_E29_SORAGE_V016_BIN=/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init06-bins/sorage-v0.1.6/sorage \
  bash scripts/with-test-go.sh go test -v -race -count=1 -timeout=5m \
  ./internal/host -run 'TestSorageEPIC026|TestSorageV016'
```

### E29-T2 Read-only Sorage Channels (live suite superseded by E31-T1)

> **Superseded live suite (`E31-T1`):** Live Channel UDS verification
> (`channel.list`, `channel.get`, `channel.messages`, `domains.channels` Watch
> bumps, header audits) now runs in `TestCockpitE31SorageEPIC028` under
> [E31-T1](#e31-t1-live-gaori-ctxrf-and-sorage-epic-028-integration).

E29-T2 admits strictly read-only Sorage Channels (`channel.list`,
`channel.get`, `channel.messages` under `REQ-SORAGE-008`) gated explicitly on
`describe.capabilities` containing `"channels.read"`, strips `bodyPath`
(`mac_only`) on both local and remote ingresses, and adds the read-only
**"채널"** (`channels`) sub-view inside `"handoffs-memos"` sharing the single
`sorage.changes` Watch stream per tab (`domains.channels` invalidation +
`resync`, zero second Watch stream, zero write/wait/ack controls).

Focused verification commands:

```sh
bash scripts/with-test-go.sh make generate-frontend && bash scripts/with-test-go.sh make frontend-check
bun run typecheck && bun test
env -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/cockpit/... ./internal/delivery/web ./internal/archtest ./test/acceptance/handoffs
env -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN GUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/host -run 'TestCockpitSorage|TestSorage|TestDeployInt_CockpitE28'
GUL_E29_SORAGE_BIN=/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init06-bins/sorage-epic026/sorage \
GUL_E29_SORAGE_V016_BIN=/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init06-bins/sorage-v0.1.6/sorage \
  bash scripts/with-test-go.sh go test -race -count=1 -v ./internal/host -run 'TestSorageEPIC026|TestSorageV016'
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git diff --check
```

`TestSorageEPIC026RealUDSAdapter` seeds open and closed Channels, participants,
and handled/unhandled messages via the isolated `sorage-epic026` copy under
`/private/tmp/e29-*` and verifies live UDS `channel.list` (`state`,
`nextCursor`), `channel.get`, `channel.messages` (`all=false` default,
`all=true`, `after`, `limit`, `kind`, `from`), `domains.channels` Watch marker
bumps, zero `bodyPath`/host-path leaks, zero `Authorization` headers, and
`Aquarium-Actor: user`.

### E29-T3 INIT-06 Sorage parity gate and acceptance campaign

Run from the Gul repository root on interactive macOS arm64 with the pinned Go
toolchain (`bash scripts/with-test-go.sh`), Python 3.11+, Chrome, and
`playwright-cli`. The runner in `test/acceptance/init06/` verifies all five
pinned Gate K6 artifacts in `../.producer-packets/init06-bins/` before
execution (`sorage-epic026/sorage` `1ee60019…`, `openapi-v1.json` `3e2aa9ae…`,
`aquarium-operations.json` `81cd77c5…`, `aquarium-describe.json` `6bdbf818…`,
and pre-EPIC-026 `sorage-v0.1.6/sorage` `31e2a3ec…`), builds one release-tagged
`Gul Candidate.app`, runs Scenarios 1–7, §5.3 security/privacy/D16/D33 checks,
and §5.4 absence/incompatibility/bidirectional D50 checks across headed remote
Chrome (`390x844`, `desktop_authority: false`), desktop Chrome (`1440x900`,
`local_ingress: true`), native `Candidate.app AX` (`Settings`, `Handoffs`,
`Memos`, `Channels`), and Sorage's live retiring Web UI on the same isolated
`sorage-epic026` daemon, enforces Seatbelt write-denial on `~/.dolgorae`,
`~/Library/Application Support/Gul`, `~/.sorage`, `~/.haepari`,
`~/.haepari-release`, and `<repo>/.mulgae` (verified by a preflight write-denial
canary probe) with short `/private/tmp/e29s*` Sorage roots (`daemon.sock <=
103B`, `0700`/`0600`) and `state/api-token` `chmod 0000`, records `0/0/0`
cleanup, and promotes an `aquarium.promoted-evidence/v1` package (including
`parity-record.json` and `parity-record.md`) under
`evidence/aquarium/E29-T3/external-handoff/<candidate_sha256>/`.

```sh
bash scripts/with-test-go.sh python3 -B test/acceptance/init06/run.py --preflight

receipt_dir=$(mktemp -d /tmp/gul-init06-receipt.XXXXXX)
bash scripts/with-test-go.sh python3 -B test/acceptance/init06/run.py \
  --bins-dir "$PWD/../.producer-packets/init06-bins" \
  --receipt "$receipt_dir/receipt.json" \
  --expected-head "$(git rev-parse HEAD)" \
  --promote-dir "$PWD/evidence/aquarium/E29-T3"

python3 -B test/acceptance/init06/run.py \
  --verify evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/manifest.json
```

### E28-T1 Sorage `/api/v1` adapter and contract (superseded by E29-T1)

Historical E28 Phase 1 record: E28-T1 ran against the interim `sorage v0.1.6`
loopback adapter (`GUL_E28_SORAGE_BIN`, retired and superseded in E29-T1 by
`GUL_E29_SORAGE_BIN` and `GUL_E29_SORAGE_V016_BIN` above).

### E28-T2 Handoff views

Run from the Gul repository root with prepared dependency caches and loopback
and Unix domain sockets enabled. No Sorage binary is required: Bun
component/unit tests cover the Handoffs model, client, visibility-gated Watch
(`sorage.changes` via `runtime.changes` domain markers), inert text-only
Markdown rendering, click-only `handoff.content` SHA-256/`ETag` verified
downloads, all ten remote actions, version-bound destructive confirmation +
`stepUp` (including `E28-FB-002`), and zero-HTML/zero-storage source guards.

```sh
bun run typecheck && bun test frontend/src/handoffs-*.test.*
bash scripts/with-test-go.sh make generate-frontend && bash scripts/with-test-go.sh make frontend-check
env -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/cockpit/fanin ./internal/cockpit/router ./internal/archtest ./internal/delivery/web \
  ./test/acceptance/handoffs/...
```

### E28-T3 Memos and R2-20 recovery

Run from the Gul repository root with prepared dependency caches and loopback
and Unix domain sockets enabled. Covers the Memos client, `R2-20` per-tab
`sessionStorage` persistence/recovery boundary confined to
`frontend/src/memos-storage.ts`
(fail-closed pre-mutation persistence after `runtime.identity`, tab-wide write
gate across Handoffs↔Memos switches and reloads, strictly `replay-only`
recovery with `installationId` guard, redaction-aware receipt verification,
late-callback fencing, and fresh `memo.get` before re-enabling detail actions;
missing/expired replay keys return `409 MEMO_REPLAY_UNAVAILABLE` keeping the
gate locked until explicit abandon, while a synthetic `404 IDEMPOTENCY_NOT_FOUND`
unit test exercises only the conditional forward-compat branch; `<= 32`
metadata-only abandoned notices with no silent eviction; sparse edit drafts
storing only modified field(s) + `baseRowVersion`, deleted when clean,
reconciled explicitly on version divergence, and cleared on confirmed commit;
zero `localStorage`/`IndexedDB`/domain-data persistence), Memos UI
(project-scoped `open` default, `allProjects`, literal case-sensitive `query`,
`nextCursor`, text-only Markdown, closed read-only until reopen, unversioned
`memo.add` plus four `expectedRowVersion`-checked mutations
`memo.update`/`memo.done`/`memo.dismiss`/`memo.reopen`, 512 KiB JSON byte cap
and Korean IME guard), unfiltered `internal/archtest`, and assembled E28
isolation (`TestCockpitE28D50`, `TestCockpitE28R225`). Check the submitted
bundle with `make frontend-check` before regenerating (`make generate-frontend`).

```sh
bun run typecheck && bun run test
bash scripts/with-test-go.sh make frontend-check
env -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/archtest ./internal/delivery/web ./test/acceptance/handoffs/...
env -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN GUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/host -run 'TestDeployInt_CockpitE28|TestCockpitSorage|TestSorage'
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

### E26-T1 Haepari observer contract

Run from the Gul repository root with prepared dependency caches, loopback and
Unix sockets enabled, and external network access blocked. The fixture-only
checks need no Haepari binary: `test/acceptance/resources/` serves the
non-normative EPIC-011 draft on a `/tmp/e26f.*` socket and removes it on
cleanup.

| Opt-in variable | Binary path | Producer commit | SHA-256 |
| --- | --- | --- | --- |
| `GUL_E26_HAEPARI_BIN` | `/tmp/init05-isolated-bins/haepari-v0.1.1/haepari` | `cc50d76a3fd1632f985f1c5fc375bc92d99c679a` | `68bfb770540a51721d4890501a0caeae8a4b3f219a40cb68f6e097c497e7bd3d` |

`make test-unit` and `make test-serial` unset `GUL_E26_HAEPARI_BIN` and
`GUL_E26_MULGAE_BIN`, so the real-binary tests run only from the direct command
below. An unset variable skips them; a relative path, a non-executable file or
a hash mismatch fails them.

Isolation rules for the real-binary run:

- The harness copies the pinned binary into a 0700 `/tmp/e26hh.*` home,
  re-hashes the copy and executes only the copy.
- The controller runs in the foreground as `daemon run --backend local --root
  /tmp/e26h.*` with an environment built from scratch: `HOME` and `TMPDIR` set
  to the isolated home, `HAEPARI_HOME` set to the same short root as `--root`,
  and `PATH=/usr/bin:/bin`. The physical root must sit under `/private/tmp/`
  and its `control.sock` must fit 103 bytes.
- Every dial targets the isolated socket. The harness never runs `service`,
  never contacts the system controller or its socket, and never reads or
  changes the system LaunchAgent.
- Cleanup cancels unfinished jobs, stops the controller (SIGTERM, then SIGKILL
  after 10 s), kills and reports any process that still references the
  isolated home, root or copied binary, and removes both directories.

For evidence only, record `stat -f '%N %Sp %z %m' ~/.haepari* 2>/dev/null`
before and after the real command. Drift there is unrelated system activity
(INIT-05 §5.5) and is reported, not asserted. Never read LaunchAgent plist
contents.

The real command must report zero skips:

```sh
GOPROXY=off GOSUMDB=off GUL_E26_HAEPARI_BIN=/tmp/init05-isolated-bins/haepari-v0.1.1/haepari \
  bash scripts/with-test-go.sh go test -v -race -count=1 -timeout=10m ./internal/host \
  -run '^(TestHaepariV011Unavailable|TestHaepariV011CaptureProjection)$'
```

Fixture-only checks and source-of-truth gates:

```sh
env -u GUL_E26_HAEPARI_BIN -u GUL_E26_MULGAE_BIN bash scripts/with-test-go.sh env GOTOOLCHAIN=local \
  go test -race -count=1 -timeout=20m ./internal/cockpit/... ./internal/host ./internal/settings ./internal/delivery/api \
  ./internal/domain ./internal/config ./internal/archtest ./cmd/gul ./test/acceptance/resources
node scripts/test-build-contracts.mjs
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

### E27-T3 Haepari v0.1.2 qualification

Run from the Gul repository root with loopback and Unix sockets enabled. The
qualification test is env- and SHA-256-gated on `GUL_E27_HAEPARI_BIN` (unset in
`make test-unit` and `make test-serial` so the default suite remains
self-contained; fails closed on a missing/relative path or SHA-256 mismatch).

| Opt-in variable | Binary | Producer commit | SHA-256 |
| --- | --- | --- | --- |
| `GUL_E27_HAEPARI_BIN` | Released `haepari v0.1.2` | `ddea3fcc4b15371af27aa311af45973462beb067` | `cfd557f6182adcc11bba7e1f132b934aa22363c0c3b37f81937d323a68db4cc5` |

Isolation rules (D52): each subtest allocates short `0700`
`/private/tmp/gul-e27-hp-*` (`HAEPARI_HOME`, `<realpath(root)>/control.sock <=
103` bytes) and `/private/tmp/gul-e27-hph-*` (`HOME`/`TMPDIR`) directories,
copies and re-hashes the pinned binary into `<home>/bin/haepari`, prepends that
directory to `PATH`, sets `HAEPARI_HOME` explicitly, omits `HAEPARI_LOCK_GRANT`,
`HAEPARI_PARENT_CONTEXT` and `AQUARIUM_CONTEXT`, never touches `~/.haepari*`,
`~/.local/bin/haepari`, `~/.dolgorae` or `~/.sorage`, and stops/cleans up every
isolated controller in `t.Cleanup`.

The real-binary command must pass with zero skips:

```sh
GUL_E27_HAEPARI_BIN=/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init05-bins/haepari-v0.1.2/haepari \
  bash scripts/with-test-go.sh go test -v -race -count=1 -timeout=10m ./internal/host \
  -run 'TestCockpitE27Haepari'
```

Unset opt-in skips cleanly:

```sh
env -u GUL_E27_HAEPARI_BIN bash scripts/with-test-go.sh go test -v -count=1 ./internal/host \
  -run 'TestCockpitE27Haepari'
```

- `BootstrapReadsAttributionAndHandleStripping`: reads `installation_id` from
  `haepari locks list --json`, registers the isolated `v0.1.2` controller,
  submits attributed auto/manual Jobs and acquires attributed `mulgae-review`
  locks via real `haepari v0.1.2` CLI, and verifies `resources.list`,
  `resource.inspect`, `jobs.list` (`active=1&attribution=1`), `inspect`
  (`attribution=1`), `locks.list` (`active=1&attribution=1`), `events`, and
  per-job Watch across local and remote ingresses preserve `aq:git:repo:*` and
  `aq:mulgae:run:*`, strip `aq:haepari:lock-request:*`, and expose zero handles
  (`grant_id`, `request_id`, `request_key`, `mutation_key`, host paths, or
  `installation_id`).
- `LiveChangesWaitEpochResyncAndFastRecovery`: verifies live `changes.wait`
  generation advance on lock state changes, stop/restart at the same root (same
  `installation_id`, new epoch) with fast recovery and tool-wide `resync` +
  `current`, and real-wall-clock `E26-FB-001` (`G-17`) `WaitRecovery` (`1s`)
  in-place outage recovery well under the old `25s` wait timeout.
- `MismatchedInstallationIDFailsClosedAsUnavailable`: registers the isolated
  root with a wrong `installation_id` and verifies `unavailable` (distinct from
  `incompatible` and `absent`).
- `StorageUnavailableFaultDoubleAndRealK54SQLiteFault`: verifies R1-40
  `STORAGE_UNAVAILABLE` -> `unavailable` on both the fault double and a separate
  disposable `v0.1.2` root corrupted per K5-4 (`sqlite3` corrupting
  `managed_jobs.result_json`) where `jobs.list` and `inspect` return HTTP 503
  `STORAGE_UNAVAILABLE` (`unavailable`) while `Describe` and `changes.wait` stay
  HTTP 200.
- `NoStormAuditReads`: keeps the fixture `AuditAdvances` negative control intact
  and verifies repeated observer reads through Gul (with D9 client headers) on
  real `haepari v0.1.2` do not trigger `changes.wait` marker storms (allowing
  bounded `G-16` startup advances).
- `G-24` disclosure: per-Job `resync` (`Ledger.PurgeEventsThrough`) remains
  fixture-only / `unverified` on real `haepari v0.1.2` because no public
  `v0.1.2` trigger calls `Ledger.PurgeEventsThrough` (covered on fixtures by
  `TestCockpitHaepariJobStreamFaults` and
  `TestHaepariPurgedJobIsPerSourceReplacement`). The public path for a purged
  Job on real `v0.1.2` is `RESULT_UNAVAILABLE`.

### E27-T4 Mulgae EPIC-022 qualification

Run from the Gul repository root with loopback and Unix sockets enabled. The
qualification test is env- and SHA-256-gated on `GUL_E27_MULGAE_BIN` and
`GUL_E27_HAEPARI_BIN` (both unset in `make test-unit` and `make test-serial` so
the default suite stays self-contained). It skips cleanly when
`GUL_E27_MULGAE_BIN` is unset and fails closed on a missing/relative path, a
SHA-256 mismatch, or a missing/wrong `GUL_E27_HAEPARI_BIN` when
`GUL_E27_MULGAE_BIN` is set.

| Opt-in variable | Binary | Producer commit | SHA-256 |
| --- | --- | --- | --- |
| `GUL_E27_MULGAE_BIN` | Delivered Mulgae `EPIC-022` (`v0.1.29-0.20261216012435-f7032f490c7c`) | `f7032f490c7ca34f9421efde1ad66be18ef5f466` | `b753b681a2b0cb384d55f96877836285ebc919efef08d629211eee9702d956d0` |
| `GUL_E27_HAEPARI_BIN` | Released `haepari v0.1.2` | `ddea3fcc4b15371af27aa311af45973462beb067` | `cfd557f6182adcc11bba7e1f132b934aa22363c0c3b37f81937d323a68db4cc5` |

Isolation rules (D52): each subtest allocates short `0700`
`/private/tmp/gul-e27-mg-*` roots (Git project workspaces, `HOME`, `XDG_*`,
`TMPDIR`, copied & re-hashed `mulgae`) and `/private/tmp/gul-e27-hp-*` roots
(`HAEPARI_HOME`, `<realpath(root)>/control.sock <= 103` bytes), runs real
`mulgae review` with `HAEPARI_HOME` set explicitly to the isolated Haepari
`v0.1.2` root and the isolated Haepari binary directory first on `PATH` using
deterministic offline fake provider/herdr-core fixtures (no live LLM APIs),
registers Gul's Mulgae reader with `PATH` only, never touches `~/.haepari*`,
`~/.local/bin/haepari`, `~/.dolgorae` or `~/.sorage`, and stops/verifies
process cleanup via owned handles and read-only `ps` leak scans.

The real-binary command must pass with zero skips:

```sh
GUL_E27_MULGAE_BIN=/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init05-bins/mulgae-epic022/mulgae \
GUL_E27_HAEPARI_BIN=/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init05-bins/haepari-v0.1.2/haepari \
  bash scripts/with-test-go.sh go test -v -race -count=1 -timeout=10m ./internal/host \
  -run 'TestCockpitE27Mulgae'
```

Unset opt-in skips cleanly:

```sh
env -u GUL_E27_MULGAE_BIN bash scripts/with-test-go.sh go test -v -count=1 ./internal/host \
  -run 'TestCockpitE27Mulgae'
```

- `HandshakeRegistrationAndContextRefusal`: registers the copied real
  `mulgae-epic022` binary directly in Gul Settings (`PATH`-only environment),
  verifies `compatible` with 6 registered reads across local/desktop/remote,
  and confirms the advertised 7th `context` read is refused (`clirunner.ErrRead`
  / HTTP 400).
- `LiveLockContentionAttributionAndReviewsObservation`: runs real `mulgae
  review` in two isolated Git workspaces A and B with explicit `--context-ref`
  against isolated Haepari `v0.1.2`; verifies live `mulgae-review` lock
  contention (`granted` for A, `queued` for B) with ordered `context_refs`
  (`[project_ref, aq:mulgae:run:<run>, ...]`) and zero handles leaked on both
  local and remote ingresses; releases the barrier so both runs commit cleanly,
  then verifies `runs list`, `status` (genuine committed `publication_receipt`),
  `inspect` & `findings` (receipt-keyed cache serves reloads with zero extra
  Mulgae invocations), verified `read-finding`/`read-report` matching
  `content_sha256` on Mac-local (`local`/`desktop`) and refused (HTTP 403) on
  remote, and zero `.mulgae/`, `mulgae://`, or host-path leakage.
- `DiagnosticOnlyUnreadableAndLocalOnlyReasons`: produces a real uncommitted
  diagnostic-only run alongside planted unreadable/corrupt `.mulgae/` entries
  and verifies `omitted_count >= 1`, `diagnostic_only: true` with no
  `publication_receipt`, and `reasons[].message` shown only on Mac-local
  ingresses (`local`/`desktop`) and stripped on remote.
- `CadenceFloorAndR225Isolation`: verifies Gul's 30s `runs list` and 10s
  `status` cadence floors across rapid `Invoke` and `Watch` reconnects against
  the real Mulgae binary, then stops the isolated Haepari `v0.1.2` controller
  and verifies Mulgae Reviews continues serving fresh live reads cleanly on
  both local and remote ingresses (`R2-25`).

### E27-T5 INIT-05 acceptance campaign

Run from the Gul repository root on interactive macOS arm64 with the pinned Go
toolchain (`bash scripts/with-test-go.sh`), Python 3.11+, `/usr/bin/sqlite3`,
Chrome, and `playwright-cli`. The runner in `test/acceptance/init05/` verifies
all five pinned Gate K5 executables in `../.producer-packets/init05-bins/`
before execution (`haepari-v0.1.2` `cfd557f6…`, `haepari-v0.1.1` `c63794df…`,
`mulgae-epic022` `b753b681…`, `mulgae-epic021` `56f63b4a…`, and `mulgae-027e31a`
`fe52c9af…`), builds one release-tagged `Gul Candidate.app`, runs Scenarios 1–6,
§5.3 security/privacy/cadence checks, and §5.4 R2-25/`E26-FB-002`/D50/incompatibility/real
K5-4 SQLite `STORAGE_UNAVAILABLE` checks across headed remote Chrome (`390x844`,
`desktop_authority: false`), desktop Chrome (`1440x900`, `local_ingress: true`),
and native `Candidate.app AX`, enforces D52/D33 isolation (`sandbox-exec`
write-denial on `~/.dolgorae`, `~/Library/Application Support/Gul`, `~/.sorage`,
`~/.haepari*`, and non-test project `.mulgae/` directories; short
`/private/tmp/e27h*` Haepari roots; explicit `HAEPARI_HOME` on every real Mulgae
write run), records `0/0/0` post-run cleanup (`E26-FB-004`), and promotes an
`aquarium.promoted-evidence/v1` package under
`evidence/aquarium/E27-T5/external-handoff/<candidate_sha256>/` (including both
`E26-FB-005` open-panel PNG screenshots).

```sh
bash scripts/with-test-go.sh python3 -B test/acceptance/init05/run.py --preflight

receipt_dir=$(mktemp -d /tmp/gul-init05-receipt.XXXXXX)
bash scripts/with-test-go.sh python3 -B test/acceptance/init05/run.py \
  --bins-dir "$PWD/../.producer-packets/init05-bins" \
  --receipt "$receipt_dir/receipt.json" \
  --allow-dirty \
  --expected-head 163ae103c35420143d8c892b9ad39a3de71cd669 \
  --promote-dir "$PWD/evidence/aquarium/E27-T5"

python3 -B test/acceptance/init05/run.py \
  --verify evidence/aquarium/E27-T5/external-handoff/89a160a5a352c8726fd3416dac9b1049808ac0e8640b148d0c0d8eb4059f9ee6/manifest.json
```

See [test/acceptance/init05/README.md](test/acceptance/init05/README.md) for
fixture details and honest `unverified` disclosures (`physical_handset`,
`shared_system_haepari_registration`).

### E26-T2 / E27-T2 Mulgae observation contract

Run from the Gul repository root with prepared dependency caches, loopback and
Unix sockets enabled, and external network access blocked.

- **E27-T2 delivered fixture cutover (no Mulgae binary required):**
  `test/acceptance/reviews/` builds a fake executable that serves the delivered
  Mulgae `EPIC-021`/`EPIC-022` observation contract (`v0.1.29-0.20261216012435-f7032f490c7c`,
  7 `read_schemas`, 14 static `errors[]`) from a JSON configuration and never
  writes into the project.
- **Historical E26-T2 negative compatibility checks (`GUL_E26_MULGAE_BIN`):**
  the opt-in real-binary tests below pin the unreleased pre-EPIC-021 build
  (`mulgae-027e31a`) solely to verify fail-closed `incompatible` handling and
  v27 native command-result rejection.
- **E27-T4 real-binary qualification:** live verification against the delivered
  `EPIC-021`/`EPIC-022` binaries below on isolated temporary Mulgae runs (with
  `HAEPARI_HOME` pointed explicitly at an isolated temporary Haepari home) is
  owned by E27-T4.

| Pin / variable | Binary path | Producer commit | SHA-256 | Role |
| --- | --- | --- | --- | --- |
| `GUL_E26_MULGAE_BIN` (opt-in) | `/tmp/init05-isolated-bins/mulgae-027e31a/mulgae` | `027e31ac1ee256d3ebfedda0ca6de9a030236e3e` (`v0.1.28-16-g027e31a`, unreleased, prints v27 command results) | `053a3aefa474ac0de0220041451bfbb30dfcee6b661914a7bfb24d36c37370d1` | E26-T2 historical negative compatibility check |
| E27-T2 delivered `EPIC-022` pin (E27-T4 live) | `.producer-packets/init05-bins/mulgae-epic022/mulgae` | `f7032f490c7c` (`v0.1.29-0.20261216012435-f7032f490c7c`, 7 `read_schemas`, 14 `errors[]`) | `b753b681a2b0cb384d55f96877836285ebc919efef08d629211eee9702d956d0` | Delivered `EPIC-021`/`EPIC-022` contract & lock attribution |
| E27-T2 delivered `EPIC-021`-only pin (E27-T4 Scenario 6) | `.producer-packets/init05-bins/mulgae-epic021/mulgae` | `e29db95` (`EPIC-021` observation without `EPIC-022` lock attribution) | `56f63b4a2ff38741e0ce87f1e43ffa525172d5476465c4f05a884b17ed21adec` | Scenario 6 interim holder-join qualification |

`make test-unit` and `make test-serial` unset `GUL_E26_MULGAE_BIN`, so the
real-binary tests run only from the direct command below. An unset variable
skips them; a relative path, a non-executable file or a hash mismatch fails
them.

Isolation rules for the real-binary run:

- The harness copies the pinned binary into a 0700 `/tmp/e26m.*` root,
  re-hashes the copy and executes only the copy.
- The environment is built from scratch: `HOME`, `XDG_CONFIG_HOME`,
  `XDG_DATA_HOME`, `XDG_CACHE_HOME` and `TMPDIR` under the isolated root,
  `HAEPARI_HOME=<root>/haepari`, `PATH=/usr/bin:/bin`,
  `GIT_CONFIG_NOSYSTEM=1` and `GIT_CONFIG_GLOBAL=/dev/null`. No other
  `HAEPARI_*` variable or carrier is present, and every path sits under
  `/private/tmp/`.
- Direct runs are limited to `version --json` and the two `--output json`
  captures. Gul reaches the copy only through test-owned `#!/bin/sh` wrappers
  that trace each argv.
- Cleanup runs after the host closes: it waits about 3 s, kills and reports
  any process that still references the copy or either spelling of the root,
  checks that the direct-capture project, `HOME` and `HAEPARI_HOME` gained no
  files, and removes the root. The Gul-side runs spawn the copy with the
  fixture Workspace as `--project-root` (the translation shim also as its
  working directory); each test lists that Workspace outside `.git` before
  its first Mulgae spawn and asserts the same listing after its last read.
  No test contacts a socket.

For evidence only, record `stat -f '%N %Sp %z %m' ~/.haepari* ~/.mulgae*
2>/dev/null` before and after the real command. Drift there is unrelated
system activity (INIT-05 §5.5) and is reported, not asserted. Never read
LaunchAgent plist contents.

The real command must report zero skips:

```sh
GOPROXY=off GOSUMDB=off GUL_E26_MULGAE_BIN=/tmp/init05-isolated-bins/mulgae-027e31a/mulgae \
  bash scripts/with-test-go.sh go test -v -race -count=1 -timeout=10m ./internal/host \
  -run '^(TestMulgae027e31aIncompatible|TestMulgae027e31aCommandResultRejected)$'
```

- `TestMulgae027e31aIncompatible` checks that the build answers `version
  --json` with exactly `{"name":"mulgae","version":"v0.1.29"}`, fails
  registration as `incompatible`, returns 409 on Invoke `runs list` and
  `status` and on an explicit Watch, keeps the wildcard Watch serving Sorage,
  and was executed only with `version --json`.
- `TestMulgae027e31aCommandResultRejected` captures the build's v27
  `status` and `inspect` documents and checks that the decoder rejects them.
  With a wrapper that serves the draft handshake and translates Gul's argv to
  `--output json`, Invoke `status` returns 409 and the tool becomes
  `incompatible`; the trace shows Gul's argv ending in `--output aquarium-json
  --project-root <Workspace>`. Without translation the build exits 2 with
  empty stdout, which is also 409 `incompatible`.

Fixture-only checks and source-of-truth gates:

```sh
env -u GUL_E26_HAEPARI_BIN -u GUL_E26_MULGAE_BIN bash scripts/with-test-go.sh env GOTOOLCHAIN=local \
  go test -race -count=1 -timeout=20m ./internal/cockpit/... ./internal/host ./internal/settings ./internal/config \
  ./internal/delivery/api ./internal/domain ./internal/archtest ./test/acceptance/reviews/... ./test/acceptance/checks/...
node scripts/test-build-contracts.mjs
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

`TestCockpitMulgaeReviews` drives the fixture through Settings, Invoke and
Watch on the local, desktop and remote ingresses with one fake clock: canary
sweeps, cadence floors and the 429, receipt reads, terminal frames, late
viewers, the single-review `busy` gate, `stale` and per-run states, and
quarantine. `TestCockpitMulgaeLegacyRowsIncompatible` covers stored PATH-less
and `--contract` rows.

### E26-T3 Resources views

Run from the Gul repository root with prepared dependency caches, loopback and
Unix sockets enabled, and external network access blocked. No Haepari or
Mulgae binary is needed: the fixture checks use `test/acceptance/resources/`
and `test/acceptance/reviews/`.

```sh
bun run typecheck && bun run test
make generate-frontend && make frontend-check
env -u GUL_E26_HAEPARI_BIN -u GUL_E26_MULGAE_BIN GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
  bash scripts/with-test-go.sh go test -race -count=1 ./internal/cockpit/router ./internal/cockpit/fanin \
  ./internal/delivery/api ./internal/delivery/web ./internal/archtest ./test/acceptance/resources/...
env -u GUL_E26_HAEPARI_BIN -u GUL_E26_MULGAE_BIN GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
  bash scripts/with-test-go.sh go test -race -count=1 ./internal/host \
  -run 'TestCockpitWorkspaceRefs|TestWorkspaceRefIndex|TestCockpitResources|TestCockpitHaepari' -v
bash scripts/with-test-go.sh make check
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

- `TestCockpitResourcesWatchFrames` records the normalized Watch frame
  sequences through the host, fan-in and fixture and compares them with
  `test/acceptance/resources/testdata/watch-frames.json`. The Bun Watch tests
  replay the same file. Regenerate it with `go test ./internal/host -run
  TestCockpitResourcesWatchFrames -update-resources-frames` and review the
  diff.
- `TestCockpitResourcesRefEquality` checks on every ingress that the
  `aq:git:repo` refs in `locks.list` and `jobs.list` are exactly the refs
  `ListWorkspaceRefs` returns for the attached projects.
  `TestCockpitResourcesMulgaeSeam` checks the Scenario 6 join input and the
  Mulgae `binding_lost` frame.
- `TestWorkspaceRefIndex` drives the discovery flights with an injected,
  blockable discovery and millisecond timeouts; nothing sleeps for seconds.

**Isolated Gul Candidate campaign.** UI checks run only against an isolated
Gul Candidate, never the live install. The driver lives in a scratch
directory and is not committed.

- Scratch root `S` with `HOME=$S/home` and `GIT_CONFIG_NOSYSTEM=1`. The
  Haepari fixture host serves on a `/tmp/e26f.*` root so `control.sock` fits
  103 bytes. No real tool binary runs.
- Build the candidate with `bash scripts/package-app.sh "$S/app" candidate`,
  and build `test/acceptance/resources/cmd/haepari-fixture` into `$S/bin`.
  Create repositories A, B and C under `$S/ws`, each with one commit and
  repository-local configuration.
- Start the fixture host with `--project-a`, `--project-b`, `--project-c` and
  `--scenario t3`. It prints one JSON line with the root, socket,
  installation ID, the three refs and the Scenario 6 holder, then takes one
  command per stdin line (`advance`, `rotate-epoch`, `fail <op> [CODE]`,
  `handover`, `empty`, `restore`, `installation <id>`, `describe-status
  <status> <code>`, `stop`, `serve`, `restart`, `remove-root`,
  `audit-advances on|off`, `counts`, `quit`).
- Run the candidate's `serve` with its own `--data-directory "$S/gul"`, a
  free port that no live install uses, and an absent Dolgorae socket. Attach
  A and B (C stays unregistered), and save Haepari and Mulgae registrations
  that point at the fixtures.
- Open `/cockpit/resources` at 1440x900 and 390x844. Check the Scenario 1, 2
  and 6 rows, the unregistered ref C, plain-text holders, no horizontal
  scroll, and a canary sweep over DOM text and captured response bodies.
  Then drive the fixture: hand-over, epoch rotation, a per-section failure,
  an in-place outage with a visibility return, an installation mismatch, an
  incompatible Describe, a stop and serve, root removal, the stream limit,
  65 s of idle (no Invoke), audit advances, a Gul restart and empty lists.
  Save screenshots and the report in the scratch `evidence/` directory.
- Teardown stops every process, checks that no process, socket or
  `/tmp/e26f.*` root remains, and compares read-only metadata snapshots of
  `~/.haepari*`, `~/.dolgorae`, `~/.sorage` and the live Gul data taken before
  and after.

Not exercised by the campaign: the job-stream `busy` order (Bun and T1 host
tests cover it), native accessibility (E27-T5) and the delivered Haepari
(E27).

### E26-T4 Reviews views and assembled E26 qualification

Run from the Gul repository root with prepared dependency caches, loopback and
Unix sockets enabled, and external network access blocked. No Haepari or
Mulgae binary is needed: the fixture checks use `test/acceptance/resources/`
and `test/acceptance/reviews/`.

```sh
bun run typecheck && bun run test
make generate-frontend && make frontend-check
env -u GUL_E26_HAEPARI_BIN -u GUL_E26_MULGAE_BIN GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
  bash scripts/with-test-go.sh go test -race -count=1 ./internal/cockpit/... ./internal/delivery/... \
  ./internal/archtest ./test/acceptance/...
env -u GUL_E26_HAEPARI_BIN -u GUL_E26_MULGAE_BIN GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
  GUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh go test -race -count=1 ./internal/host -v \
  -run 'TestCockpitE26|TestDeployInt_CockpitE26|TestCockpitReviews|TestCockpitMulgae|TestCockpitResources|TestCockpitHaepari|TestCockpitWorkspaceRefs|TestDeployInt_CockpitE24R225|TestDeployInt_CockpitPodwayD50'
env -u GUL_E26_HAEPARI_BIN -u GUL_E26_MULGAE_BIN GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
  GUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh go test -race -count=10 -timeout=30m ./internal/host \
  -run '^(TestCockpitReviewsWatchFrames|TestCockpitReviewsViewSeams|TestDeployInt_CockpitE26R225)$'
env -u GUL_E26_HAEPARI_BIN -u GUL_E26_MULGAE_BIN GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
  GUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh go test -race -count=3 -timeout=30m ./internal/host -run '^TestDeployInt_CockpitE26D50$'
bash scripts/with-test-go.sh make api-check
bash scripts/with-test-go.sh make check
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

The repeat runs must report zero failures. They take `-timeout=30m` so that
ten `-race` passes on a loaded machine stay clear of the default 10 m. Compare the summed
`./internal/host` time of one pass with the 15 m integration timeout that
`make test-int` applies (or 25 m for `make test-deploy-int`).
Then run both real-binary commands from
[E26-T1](#e26-t1-haepari-observer-contract) and
[E26-T2](#e26-t2-mulgae-observation-contract) unchanged, with zero skips.

- `TestCockpitReviewsWatchFrames` records the normalized Reviews Watch frame
  sequences on the local, desktop and remote ingresses and compares them with
  `test/acceptance/reviews/testdata/watch-frames.json`; the Bun
  `reviews-watch.test.ts` replays the same file. Regenerate it with `go test
  ./internal/host -run TestCockpitReviewsWatchFrames -update-reviews-frames`
  and review the diff. Only a live-loss frame records `cursor_present:
  false`.
- `TestCockpitReviewsViewSeams` replays every body in
  `test/acceptance/reviews/testdata/view-requests.json`, the bodies the Bun
  builders produce byte for byte, on each ingress and checks the native read
  counts: one native read per distinct argv, none on a later replay.
- `TestCockpitE26D50` keeps Haepari and Mulgae working with Dolgorae disabled
  or offline, and keeps Gul's own surfaces (bootstrap, Workspace list,
  Dolgorae lifecycle, wildcard Watch) working with both tools stopped,
  disabled, unregistered or incompatible.
- `TestCockpitE26R225` takes one tool out of use in ten ways (Haepari
  stopped, disabled, unregistered or remote off; Mulgae at a never-verified
  missing path, with its verified binary removed, disabled, unregistered,
  remote off or out of scope) and checks that the other tool's projection,
  Watch and native read count stay the same, then checks the three-stream
  session limit. A verified binary that disappears reads `unavailable` only
  until the next verification attempt, then `absent` (platform health), so
  the test asserts the first read after removal; E27 reconsiders this.
- (Historical pre-`E35-T2` note: `reviews-source-guard.test.ts` previously
  rejected, in non-test `reviews-*` sources, Markdown and highlighting imports,
  link elements, spread attributes and any attribute value other than a literal,
  a copy entry, `reviewsAttr(…)`, a handler or a boolean state. Those static
  boundary checks now live in `scripts/check-frontend-boundaries.mjs` and
  behavioral DOM assertions in `reviews-view.test.tsx`.)

**Reviews fixture host.** `test/acceptance/reviews/cmd/reviews-fixture` drives
a built `mulgae-fixture` outside `go test`. It writes only `<binary>.json` and
reads `<binary>.calls`.

```sh
go build -o "$S/bin/mulgae" ./test/acceptance/reviews/cmd/mulgae-fixture
go build -o "$S/bin/reviews-fixture" ./test/acceptance/reviews/cmd/reviews-fixture
"$S/bin/reviews-fixture" --binary "$S/bin/mulgae" --project-a "$S/ws/A" --project-b "$S/ws/B" --scenario t4
```

It installs the t4 scenario for both projects (advisory `ci_decision` and
`content_verdict` on run (b), and a `read-report` answer for requirement
`REQ-1`), prints one JSON line `{binary, projects, runs, receipts, holder}`,
then answers one command per stdin line: `running-a`, `complete-a`, `fail
<a|b> runs list <code>`, `fail <a|b> status <run> <code>`, `empty <a|b>`,
`negative <a|b> <kind>`, `restore`, `handshake draft|legacy`, `calls` (counts
per project, command, read and receipt), `commands` (the distinct command set)
and `quit`.

**Isolated Gul Candidate campaign.** UI checks run only against an isolated
Gul Candidate, never the live install. The scratch driver extends the E26-T3
driver and is not committed; its SHA-256 goes into the report.

- Record the candidate identity first: HEAD, the SHA-256 of `git diff
  --binary HEAD`, a SHA-256 per untracked file, the bundle manifest digest,
  the candidate executable, every fixture binary and the driver. If
  production code changes afterwards, re-run the affected steps and record
  both identities.
- `S=$(mktemp -d /tmp/e26c.XXXXXX); S=$(cd "$S" && pwd -P)` gives a 0700
  `/private/tmp/e26c.*` root. Use `HOME=$S/home`, `GIT_CONFIG_NOSYSTEM=1` and
  the Gul data directory `$S/gul`. The Haepari fixture keeps its own
  `/private/tmp/e26f.*` root, which is the explicit `HAEPARI_HOME` of the
  Mulgae registration. Every declared tool environment value is explicit and
  absolute.
- Build the candidate with `bash scripts/package-app.sh "$S/app" candidate`,
  and build `haepari-fixture`, `mulgae-fixture`, `reviews-fixture` and the
  init04 `fixture` into `$S/bin`. Repositories A, B and C live under `$S/ws`.
  Start `haepari-fixture --scenario t3`, `reviews-fixture --scenario t4` and
  the init04 Dolgorae role, then `serve --data-directory "$S/gul"` on a free
  port with `--library-port=-1`, `--workspace-root "$S/ws"` and the init04
  tailnet stub. Attach A and B, save Haepari and Mulgae (remote on), and keep
  C unregistered.
- Drive Chrome at 1440x900 on the Mac-local origin and at 390x844 through the
  remote path. Every page fails a step on a dialog or a
  `securitypolicyviolation` event. Check Scenario 4 and the selected run on
  both, content reads only on the Mac, the canary sweep over DOM text,
  response bodies and captured Watch chunks, and no horizontal scroll.
- Reviews dynamics: Scenario 5 with unchanged receipt read counts after a
  reload; the status gate; failure, empty, negative and legacy-handshake
  states; `absent`, binary removed, `enabled=false`, remote off and
  `outOfScope`; live loss with the reopen limiter; resync; two-tab stream
  co-existence; 65 s idle without Invoke; and a `serve` restart. Check the
  cadence from a 1 Hz `calls` timeline: `status` at most once per 10 s per
  run and `runs list` at most once per 30 s per project, except the first
  read after a registration change, a store purge or a `serve` restart.
- Repeat the E26-T3 Resources steps on the assembled candidate, then the
  R2-25 steps (each tool removed while the other keeps working) and the D50
  steps (Dolgorae absent, disabled, and both tools stopped).
- Budget: no `resource_exhausted` Invoke response per viewer outside the
  two-tab step, and at most one Invoke per tab between fetch start and
  response headers.
- Producer-side read-only evidence: the `reviews-fixture commands` set stays
  within `version --json`, `runs list`, `status`, `inspect`, `findings`,
  `read-finding` and `read-report`, and the Haepari fixture `counts` stay
  within the observer allowlist.
- Teardown stops every process, checks that no process, socket or
  `/private/tmp/e26c.*` or `/private/tmp/e26f.*` root remains, and compares
  read-only metadata snapshots of `~/.haepari*`, `~/.mulgae*`, `~/.dolgorae`,
  `~/.sorage` and the live Gul data.

Not exercised by the campaign: native accessibility (E27-T5), content under
the `desktop` ingress (`TestCockpitReviewsViewSeams` and the identical bundle
cover it), a physical handset, the delivered Haepari and Mulgae builds (E27),
a real-tool `STORAGE_UNAVAILABLE` fault (E27-T5) and Mulgae lock attribution
for Scenario 1 (EPIC-022, E27).

#### Phase 2 coordinates

| Item | Haepari EPIC-011 | Mulgae EPIC-021 |
| --- | --- | --- |
| Contract fixture package and README | `test/acceptance/resources/` (README `#phase-2-coordinates`) | `test/acceptance/reviews/` (README `#phase-2-coordinates`) |
| Fake producer and campaign host | `resources.Serve`/`Start`; `cmd/haepari-fixture` | `cmd/mulgae-fixture`; `cmd/reviews-fixture` |
| Isolated real-binary harness | `resources.StartIsolated`, `Isolated.Seed` (`real.go`) | `reviews.IsolatedEnvironment`, `reviews.Unchanged` (`real.go`) |
| Pinned isolated build | `haepari v0.1.1`, `cc50d76a3fd1632f985f1c5fc375bc92d99c679a`, SHA-256 `68bfb770540a51721d4890501a0caeae8a4b3f219a40cb68f6e097c497e7bd3d`, `GUL_E26_HAEPARI_BIN` | `027e31ac1ee256d3ebfedda0ca6de9a030236e3e` (`v0.1.28-16-g027e31a`, unreleased), SHA-256 `053a3aefa474ac0de0220041451bfbb30dfcee6b661914a7bfb24d36c37370d1`, `GUL_E26_MULGAE_BIN` |
| Real-binary command and outcome | [E26-T1](#e26-t1-haepari-observer-contract); `unavailable` (no Describe) | [E26-T2](#e26-t2-mulgae-observation-contract); `incompatible` (no `read_schemas`; v27 rejected) |
| Gul consumer tests | `TestCockpitHaepari*`, `TestCockpitResources*`, `TestCockpitWorkspaceRefs` | `TestCockpitMulgae*`, `TestCockpitReviews*` |
| Assembled isolation | `TestCockpitE26D50`, `TestCockpitE26R225` | same |
| INIT-05 scenarios | §5.2 Scenarios 1–3 and 6 (holder side) | §5.2 Scenarios 1 (attribution), 4, 5 and 6 (row side) |
| Cadence Gul obeys | No polling of blocking or active-probe operations; change-wait invalidation; browser 2 s guard (R4-14) | `status` at most once per 10 s and `runs list` at most once per 30 s per project; receipt reads once per receipt (Interface Set §6.8) |
| Open producer seams | Resources README "Provisional proposals": Describe `protocol_version` and R1-19 within R1-30/R4-13; wait format; R4-09; R4-01; R1-26; R1-28; R4-02; R4-14; R1-37 | Reviews README "Consumer requirements" and "Review items": `read_schemas` `target:"project"`; static `errors[]`; R1-32; R4-03; R4-16; R4-23; RA-1; RA-3; TASK-112 row and holder stability; R1-39 (TASK-113); D37; declared `PATH` (D52) |
| Open producer seam R1-40/R4-12 | Observer-read `STORAGE_UNAVAILABLE` → class `unavailable` (D52) | — |
| Open producer seam D52 Q7 boundary | Production read-only registration of the system Haepari (D14); every E26/E27 run uses isolated installations; a system controller upgrade or restart is outside EPIC-011 and Gul | — |
| Gul proposals | — | R4-02 + RA-2 (GUL-COCKPIT §10); the Initiative coordinator decides |
| Requests | The delivered EPIC-011 identity (commit, tag, digest) and the `installation_id` rules | The delivered EPIC-021/EPIC-022 identity; D46 order; the Haepari `v0.1.2` boundary before EPIC-022 |
| Gul cutover | Resources README "E27-T1 cutover" | Reviews README "E27-T2 cutover" |
| Consumer views | Resources; live-loss `binding_lost` | Reviews; live-loss `binding_lost`; advisory and scope-conditional admission-HEAD labels |

### E25-T1 Sanho EPIC-004 and Gaebokchi EPIC-016 contract switch

Run from the Gul repository root with prepared dependency caches, loopback and
Unix sockets enabled, and external network access blocked. Every real-binary
test uses disposable homes and child processes and leaves `/tmp/init04-isolated-bins/`
untouched.

| Opt-in variable | Binary path | Producer commit | SHA-256 |
| --- | --- | --- | --- |
| `GUL_E25_SANHO_BIN` | `/tmp/init04-isolated-bins/sanho-epic004` | `d3dca29881ed547c9a4a81403863d613aa2582e2` | `06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c` |
| `GUL_E24_SANHO_BIN` | `/tmp/init04-isolated-bins/sanho-v0.2.10` | `510ac3fd3c200c6bc3402f80ed1914ec931eabd1` | `98d8a987b82a93e81b34fdc9eb25187d1fe1bf7857ef9e4fd664352280c58a27` |
| `GUL_E25_SANHO_DEV_BIN` | `/tmp/init04-isolated-bins/sanho-dev` | `d3dca29881ed547c9a4a81403863d613aa2582e2` | `200616675c19e659b9da0e6dea7f285c99d868faab9ff4d2f83f0ddb28052405` |
| `GUL_E25_GAEBOKCHI_BIN` | `/tmp/init04-isolated-bins/gaebokchi-epic016` | `5b81368c7124c7cdc8535f3e2eec914df79c3de1` | `017ae27b30cfc5b9aaa2b2e9ddd8b84665408706b9001f4c66a75c79a2eb80e1` |
| `GUL_E24_GAEBOKCHI_BIN` | `/tmp/init04-isolated-bins/gaebokchi-v0.1.1` | `8c06acf2ea8c22afd977fef103a4d582330b9a7c` | `9fb792b52a1de7a5de87546811911546a805f05c900a870d9ca640bac62433ff` |

The pinned command exercises all five K4 binaries with zero skips: `sanho-epic004`
(`-C`, `polling_enabled: true`, live `Watch` cadence/hidden pause, `siblings_status`
healthy/`registry_backup`/`registry_unreadable`, byte-for-byte unchanged `SANHO_HOME`),
`sanho-v0.2.10` (two-step probe fallback, `polling_enabled: false`, explicit-only
`cwd` reads), `sanho-dev` (409 `incompatible`), `gaebokchi-epic016` (`version --json`
`read_schemas`/`errors`, `period` and non-null/null `reset_at`, exits `0/1/2/130/143`,
D36 Grok `not_measured`, 5-minute cooldown, R2-23 deadline grace, stripped
`DOLGORAE_ACTOR_TOKEN`/`AQUARIUM_CONTEXT`, R2-25 mutual isolation), and
`gaebokchi-v0.1.1` (409 `incompatible` with zero provider calls).

```sh
GOPROXY=off GOSUMDB=off \
  GUL_E25_SANHO_BIN=/tmp/init04-isolated-bins/sanho-epic004 \
  GUL_E24_SANHO_BIN=/tmp/init04-isolated-bins/sanho-v0.2.10 \
  GUL_E25_SANHO_DEV_BIN=/tmp/init04-isolated-bins/sanho-dev \
  GUL_E25_GAEBOKCHI_BIN=/tmp/init04-isolated-bins/gaebokchi-epic016 \
  GUL_E24_GAEBOKCHI_BIN=/tmp/init04-isolated-bins/gaebokchi-v0.1.1 \
  GUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh go test -v -race -count=1 -timeout=10m \
  ./internal/cockpit/clirunner ./internal/host \
  -run '^(TestSanhoV0210Contract|TestSanhoEPIC004ContractAndPollSafety|TestSanhoDevIncompatible|TestGaebokchiV011Incompatible|TestGaebokchiEPIC016Contract|TestCockpitSanhoV0210Qualification|TestCockpitSanhoEPIC004Qualification|TestCockpitSanhoDevIncompatible|TestCockpitGaebokchiV011Incompatible|TestCockpitGaebokchiEPIC016Qualification|TestDeployInt_CockpitE24R225)$'
bash scripts/with-test-go.sh make api-check
make frontend-check && bun run typecheck && bun test frontend
bash scripts/with-test-go.sh bash scripts/check-go.sh
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

### E24-T3 Docs sync and Usage views

The frontend fixtures verify explicit Sanho reads, worktree changes, Usage
snapshot ordering and interruption, and isolation between the two views. The
Go tests exercise the embedded bundle and authenticated fixture endpoints.
Run with prepared dependency caches and external network access blocked.

```sh
bun run typecheck && bun test frontend
make generate-frontend && make frontend-check
GOPROXY=off GOSUMDB=off bash scripts/with-test-go.sh go test -race ./internal/delivery/web
GOPROXY=off GOSUMDB=off bash scripts/with-test-go.sh go test -race ./internal/delivery/api -run 'TestUsageInvokeWithAuthenticatedSession|TestCockpitListWorktreesReturnsVerifiedLocalIngress'
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

### E24-T4 Sanho and Gaebokchi qualification

> Historical E24 baseline (`ad3985d`): E25-T1 switched Sanho to `version --contract --json` (`-C`) and Gaebokchi to EPIC-016 `version --json` (`read_schemas`/`errors`), superseding `TestGaebokchiV011Contract` and `TestCockpitGaebokchiV011Qualification` with the active K4 five-binary tests in [E25-T1](#e25-t1-sanho-epic-004-and-gaebokchi-epic-016-contract-switch). The commands below preserve the E24-T4 baseline record at `ad3985d`.

Use the existing binaries and dependency cache from the Gul repository root.
The test environment must permit loopback and Unix sockets and block external
network access. The fixtures use disposable homes and child processes. Sanho
Git transport is file-only. Gaebokchi's provider PATH contains only the fake
`codex` and `grok` executables.

| Phase 2 Handoff | Reusable fixture and test entry points |
| --- | --- |
| Sanho EPIC-004 | [`test/acceptance/sanhofixture/fixture.go`](test/acceptance/sanhofixture/fixture.go) exports `RequireBinary(t)`, `Open(t)` and `Fixture.NewRepository(t, parent)`. The fixture builds the C0 → C1 → C2 history, linked worktrees, a standalone empty cache and a Git shim. Run `TestSanhoV0210Contract` and `TestCockpitSanhoV0210Qualification`. |
| Gaebokchi EPIC-016 | [`test/acceptance/gaebokchifixture/fixture.go`](test/acceptance/gaebokchifixture/fixture.go) exports `New(t, scenario)`, `Fixture.Registration`, `Fixture.SetScenario(t, scenario)` and `Fixture.Calls(t)`. Its `codexScript` and `grokScript` exchange local JSONL. `BlockedForBusy` and `HangNoOutput` expose the quota gate through `WaitForQuota(t)` and `ReleaseQuota(t)`. Run `TestGaebokchiV011Contract` and `TestCockpitGaebokchiV011Qualification`. |
| R2-25 | [`internal/host/cockpit_docs_sync_usage_qualification_test.go`](internal/host/cockpit_docs_sync_usage_qualification_test.go) contains both authenticated HTTP tests and `TestCockpitE24R225`. The mutual-isolation test deletes and disables each registration in turn and exercises the remaining tool on the same Host. |

| Opt-in variable | Binary path | Producer commit | SHA-256 |
| --- | --- | --- | --- |
| `GUL_E24_SANHO_BIN` | `/tmp/init04-isolated-bins/sanho-v0.2.10` | `510ac3fd3c200c6bc3402f80ed1914ec931eabd1` | `98d8a987b82a93e81b34fdc9eb25187d1fe1bf7857ef9e4fd664352280c58a27` |
| `GUL_E24_GAEBOKCHI_BIN` | `/tmp/init04-isolated-bins/gaebokchi-v0.1.1` | `8c06acf2ea8c22afd977fef103a4d582330b9a7c` | `9fb792b52a1de7a5de87546811911546a805f05c900a870d9ca640bac62433ff` |

An unset variable skips its pinned cases. A set variable requires the exact
executable and digest. The pinned command should pass all five named tests
with zero skips. `SyntheticUnknownStatus` supplies a future status in a
test-only wire document because the v0.1.1 binary emits a closed status set.

```sh
GOPROXY=off GOSUMDB=off GUL_TEST_DEPLOY=1 GUL_E24_SANHO_BIN=/tmp/init04-isolated-bins/sanho-v0.2.10 GUL_E24_GAEBOKCHI_BIN=/tmp/init04-isolated-bins/gaebokchi-v0.1.1 bash scripts/with-test-go.sh go test -v -race -count=1 -timeout=5m ./internal/cockpit/clirunner ./internal/host -run '^(TestSanhoV0210Contract|TestGaebokchiV011Contract|TestCockpitSanhoV0210Qualification|TestCockpitGaebokchiV011Qualification|TestDeployInt_CockpitE24R225)$'
env -u GUL_E24_SANHO_BIN -u GUL_E24_GAEBOKCHI_BIN GOPROXY=off GOSUMDB=off bash scripts/with-test-go.sh make test-unit && GOPROXY=off GOSUMDB=off bash scripts/with-test-go.sh bash scripts/check-go.sh && make frontend-check && bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

The assembled E24 gate is the full serial `make test`, including
`make test-e2e`. The E25-T2 gate uses the delivered Phase 2 binaries.

### E24-T2 Gaebokchi v0.1.1 contract

> Historical E24 baseline (`ad3985d`): Superseded in E25-T1 by `TestGaebokchiEPIC016Contract` and `TestGaebokchiV011Incompatible`; see [E25-T1](#e25-t1-sanho-epic-004-and-gaebokchi-epic-016-contract-switch) for the active K4 commands.

`TestGaebokchiV011Contract` uses `/tmp/init04-isolated-bins/gaebokchi-v0.1.1`
from Gaebokchi commit `8c06acf2ea8c22afd977fef103a4d582330b9a7c`, SHA-256
`9fb792b52a1de7a5de87546811911546a805f05c900a870d9ca640bac62433ff`. It skips
only when `GUL_E24_GAEBOKCHI_BIN` is unset. A missing or mismatched pin fails
the test.

The reusable fixture in `test/acceptance/gaebokchifixture/fixture.go` gives
each test a disposable `HOME`, `TMPDIR` and fake-provider-only `PATH` in physical
temporary directories. It writes the fixture configuration and records
provider calls. The real-binary test checks zero provider calls on probing,
exit 0/1/2 and a native 143 with both completed and cancelled rows. The
fixture Codex and Grok programs exchange the pinned producer's JSONL
responses locally. The [E24-T4 HTTP harness](#e24-t4-sanho-and-gaebokchi-qualification) uses the same fixture.

Run in order with prepared dependency caches and external network blocked.

```sh
bun run typecheck && bun test frontend && make generate-frontend && make frontend-check
GUL_E24_GAEBOKCHI_BIN=/tmp/init04-isolated-bins/gaebokchi-v0.1.1 \
  bash scripts/with-test-go.sh go test -race -count=1 -timeout=5m \
  ./internal/domain ./internal/config ./internal/settings ./internal/cockpit/... \
  ./internal/delivery/api ./internal/host ./internal/archtest
bash scripts/with-test-go.sh bash scripts/check-go.sh
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

### E24-T1 Sanho v0.2.10 contract

`TestSanhoV0210Contract` uses the isolated
`/tmp/init04-isolated-bins/sanho-v0.2.10` executable from Sanho commit
`510ac3fd3c200c6bc3402f80ed1914ec931eabd1`. It verifies SHA-256
`98d8a987b82a93e81b34fdc9eb25187d1fe1bf7857ef9e4fd664352280c58a27`
and checks `version --json` through the registration decoder. The test
skips when `GUL_E24_SANHO_BIN` is unset.

```sh
GUL_E24_SANHO_BIN=/tmp/init04-isolated-bins/sanho-v0.2.10 \
  bash scripts/with-test-go.sh go test -race -count=1 -timeout=5m \
  ./internal/config ./internal/settings ./internal/domain ./internal/cockpit/... \
  ./internal/delivery/api ./internal/host ./internal/archtest
bash scripts/check-go.sh
env -u GUL_E24_SANHO_BIN bash scripts/with-test-go.sh make test-unit
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

The real binary uses a disposable physical test directory with its own
`HOME`, `SANHO_HOME`, local bare docs origin and app worktrees. The test
checks the four worktree reads, Mac-internal `state --all` from a neutral
directory, and the native `not_in_workspace` error. Git children must
receive `GIT_OPTIONAL_LOCKS=0` and leave the fixture index unchanged. Only
local file transport is enabled for Git. Go removes the fixture directory
on test completion.

The task gate passes when the pinned test runs without a skip and all four
commands pass. The assembled Epic runs the full serial `make test`,
including browser E2E.

For E23-T4, reuse `checks.StartGatedRun` or invoke
`test/acceptance/checks/testdata/ready-release.py` with an owned gate directory
as its argument. The check publishes `ready` atomically with its PID and PGID,
waits for `release`, and exits if the directory disappears or 30 seconds
elapse. The Go fixture verifies ESRCH for both process groups and their leaders,
then checks that each physical fixture root was removed after subtest cleanup.

### E18-T2 registry checks

The domain, config, settings, Dolgorae client, host and API suites cover I7 pin
comparison, I4 declarations, private config CAS, ConnectRPC round trips,
metadata-only health, and verified desktop and Tailnet ingress. Use a private
temporary directory and `GUL_LIVE_DOLGORAE_E2E=0`. The Dolgorae test uses a
fixture socket and verifies it remains reachable after Manager shutdown.

(Historical `E23-T1` note: retired `verify-settings.py` covered these synthetic
CAS scenarios; post-`E35-T4` they live in in-process `frontend/src/settings.test.tsx`
and `frontend/src/tool-registry.test.tsx`.) Retained description of the original
fixture: browser defaults
CAS scenario and covers tool-state reads with the Provider offline, retry after
ListTools failure, and retention of desktop registration input on a CAS
conflict. The mounted browser fixture requires a loopback listener and Chrome.

### E20-T0 Dolgorae opt-out

The Go suites cover compatibility of saved mode flags, Settings authority and
CAS, generation cancellation, the accepted-mutation response, manual and
automatic startup, and Workspace registration after the provider stops. Spawn
fixtures use an isolated PATH, `DOLGORAE_HOME` and `DOLGORAE_SOCKET`.
D50 opt-out checks (Workspace-only and tool-only completion, both desktop
switches, zero session requests from disabled `WorkspacesView`, and
`health`/`resync`/reconnect plus Settings-error gating in `ReadApp`) run in
`frontend/src/settings.test.tsx` (`make test-unit`); real-host `S1` runs in
`make test-e2e` on a host with loopback and Chrome. INIT-02 scenario
12's Library reads and rendering are owned by E21-T5.

### E21-T2 K2 Library console

During implementation, run the console contract and race tests under
`internal/cockpit/...`, `internal/delivery/api`, `internal/delivery/web`,
`internal/host` and `internal/archtest`, plus `bun run typecheck` and
`bun run test`. Generate the checked assets with `make generate-frontend`.
Freeze all paths from `git status --porcelain=v1 -uall -z` before running
the six final commands. Sort the changed paths bytewise, then hash the
concatenation of each path, a NUL byte, the file's lowercase SHA-256 and
a newline. Compare the path count and digest before and after the gates.

```sh
go test ./internal/archtest
make frontend-check
env GUL_HAERYONG_K2_ROOT="$K2_ROOT" \
  bash scripts/with-test-go.sh env GOTOOLCHAIN=local go test -race -count=1 -timeout=3m \
  ./internal/host -run '^TestHaeryongK2UDSSmoke$' -v
bash scripts/with-test-go.sh make test-library-shell
env -u GUL_HAERYONG_K2_ROOT make test
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git diff --check
```

The Library fixture uses UUIDs on the published screens. Search sends its term
only in the POST body. A second-page cursor mismatch starts a fresh first
page. Notes remain literal when reopened or edited, and an uncertain create
reconciles its original key without repeating the write. Protected Notes
retain their contents and references. An intervening write fails CAS, and
a Note that becomes protected cannot be recovered from a previous edit
receipt. Check storage, punctuation-adjacent absolute paths and the first
request's Referrer on Library entry. A missing
supplied-metadata record uses the Reader's metadata-absent state.

The browser campaign enters a busy Library and checks 200 and 202 cancels,
including a failed cancel that leaves its job running. A job refresh
failure holds the exact acknowledged cursor, and replay delivers the
terminal state without another producer invalidation. A Note refresh error
leaves the stream open. A second tab shares the producer stream. A Reader
reload preserves both its anchor and region. The viewer fixture checks
same-window Close, rejects a forged workspace and exercises the loopback
grant. The Go provider-cost matrix
covers all five IDs, both ingresses and both toggle states.

The pinned-binary smoke uses a short physical directory under `/tmp` and
profile-only calls. Compare origin-state metadata before and after, and stop
only the fixture daemon. The fixture covers deterministic cancellation when
the binary's disposable profile has no eligible job. E21-T5 covers production
renderer, lifecycle and principal-end integration in a separate account.

### E20-T1 Haeryong streaming proxy

The authenticated HTTPS and verified Unix-socket fixture in
`internal/delivery/api/cockpit_test.go` transfers over 8 MiB through each
content route. It checks known and unknown length framing, incremental
digests, and backpressure by pausing the upstream upload reader or the browser
download reader. It also holds the browser upload open across a final response
or upstream disconnect and verifies that the stream slots are returned.

The API and router cases cover Range and If-Range, an empty final chunk,
directory and link metadata, context proofs, header stripping, redirect
termination and operation-policy refusals before upstream dispatch. Run the
race suite for `./internal/cockpit/...` and `./internal/delivery/api/...`
on macOS with loopback and Unix-socket binds available. The repository gate is
`make test`, followed by `bash scripts/check-sot.sh` and `git diff --check`.

> Historical E16/v0.1 notes below are retained for `legacy/v0.1-h4` provenance.

## Usable candidate checks (E16-T16)

`make app APP_CHANNEL=candidate` builds the isolated no-flags desktop channel;
ordinary `make app` retains the production package. Command tests cover offline
first launch, separate defaults and refusal of unsafe candidate inputs. The
Settings route and mounted Chrome checks cover local completion without Tailnet
and refusal while host edits await restart. Missing or changed writable captures
remain blocking.

Engine tests inject the logical clock at focus expiry, polling and stream-lease
rotation boundaries. Storage checks retain closed conversation just before and
at the retention cutoff, then prune it just after without removing its binding.
These checks accompany the approved 30-minute actual three-client campaign;
they do not claim actual 24-hour operation or OS sleep/wake. Keep actual account
work within two Sessions, six user Turns and 45 real minutes, with normal Codex
authentication and no agent reads or copies of authentication material.

## Current M7 functional facade (E16-T13)

`make check` runs toolchain, Go formatting/vet/tidy in both modules, TypeScript,
contract/API/frontend drift, current SOT checks, scenario registration and
`git diff --check`. It does not rewrite checked generation outputs.
Run `make test-prepare` once on a fresh checkout before standalone checks.
`make contract-check` retains full contract drift and Go race verification.
The explicit `check-drift` delegate omits that embedded race run so the ordinary
unit stage can run both modules' race suites once.

`make test` runs prepare → check → unit → e2e serially. The unit stage retains
the existing Go/Bun/Python/shell, release/native-tag fixture, backup, migration,
schema, packaging and safety checks. The former toolchain-only e2e script moves
to unit. Default Go unit execution clears the real Wails-window and timed
fixture-campaign and published-provider executable/archive/source opt-ins.
`make check` aliases `test-prepare`; `make test-ui` aliases `test-e2e-ui`;
`make test-desktop-webview` aliases `test-e2e-system`. Do not run an
alias again to repeat a completed campaign.

`make test-e2e` calls `e2e/run.py`: settings, operator, session management,
checked-v2 acceptance and Push, once each in that order. Its private child
environment clears inherited installed-PWA, Wails-window and timed fixture
campaign and published-provider executable/archive/source opt-ins. Live,
installed, native, device, timed-load and performance campaigns remain separate.
`python3 -B e2e/run.py --list` validates and prints dispatch without opening a
browser. `scripts/check-scenarios.mjs` validates S1..S10 registration; an ID/title
is not behavior evidence.

The local browser scope is explicit headed Mac Chrome at 390×844 and 1440×900.
Both checked-v2 and Push preload the local axe checks. The checked-v2 host
campaign adds changed-file/colored-diff navigation,
two-session isolation/focus, DOM composition/commit-Enter orders and local
axe-core WCAG 2/2.1 A/AA checks. The second session uses read-only mode while
the first holds the writer; this does not bypass writer conflict refusal.
A separate qualification invocation runs the same checked-v2 fixture in
WebKit at 390×844 and 820×1180 and Chrome at 1440×900. With the matching
Playwright WebKit build available, run
`GUL_UI_BROWSER_MATRIX=1 python3 -B frontend/browser/verify-v2-acceptance.py`.
WebKit uses an isolated browser profile with the fixture's loopback TLS
exception. The campaign validates recent-workspace selection, per-session
Profile overrides, and rejection of private command approval paths at the
authenticated application boundary.
Axe is a pinned development dependency preloaded through the private browser
context, without external fetch or a CSP override. Common checks retain empty
content stores, request/CSP/path/enum/overflow guards, touch/input dimensions and
the visible conversation composer; inactive inspect tabs deliberately hide it.
DOM composition events do not qualify an OS IME or native input method.

Settings/operator/session-management use constructed inputs; the checked-v2 and
Push campaigns use the real local Go HTTPS host and checked product bundle.
Push/vendor/platform and clipboard substitutes keep their stated limits below.
The complete actual provider, final pair, native/PWA installation, account,
vendor, Serve and device scopes remain distinct. No performance/load/soak
measurement is part of the current directive.

The inactive replacement documents are in `docs/prepared-v2/`. Their 49-invariant,
57-ADR and complete 53-feedback maps retain source ownership and history.
Root AGENTS, the current five authorities, permanent registry, feedback owner,
dossier, lifecycle checks and Procedures remain authoritative through true
Epic audit, Master acceptance and closeout.

## E16-T16 packaged candidate qualification

The command candidate tests also run with `release` and `release,native_gate_b`.
They check the original fixed-H3 and approved Codex169 release selections,
unchanged published admission, pre/post-settings isolation, real-account production paths under substituted
HOME, aliases, descendants and invalid ports. A saved tailnet refusal leaves
configuration, owner/data/log entries and provider preparation unchanged. Explicit
safe flag overrides are checked separately. Ordinary and release fault hooks
stay inert. These deterministic checks do not establish a new native result.
The existing build-replacement case can consume an exact copy of the packaged
executable with its SHA-256 and retained build receipt; it injects no compiled
fault. API provisioning, managed UI creation and Wails remain separate evidence.
The T16 package checkpoint passes actual upgrade/history/draft preservation,
a new follow-up Turn and final Closed after one retained consented Close.
The Close passes through recovery/attention states; fixture termination is a
separate cleanup action, not an uninterrupted happy-path Close result. Its original public result and package
receipts distinguish the native_gate_b driver from the release Gul executable.
Actual headed Chrome then reads the retained closed Session and diagnostics.
At that checkpoint the local form could not create a Session because compatible
defaults were absent. That failed creation check remains recorded alongside
its separate cookie/profile and process cleanup. See the implementation memo for the
exact executable hash, source base and unqualified final campaign criteria.

The approved successor correction uses a separate `fresh-session` browser
selection on the intended release artifact and exact 28b7f743/Codex 0.169.0
tuple. It seeds only private host setup and Workspace metadata. Headed Chrome
must create the Session and first Turn, save/reload and send the second input,
read both responses and Close. The sealed `primary_profile_server_key` binds
explicit preparation before catalog reads and exact identity-bound cleanup.
Unverified status, version floor, refusal-before-allocation, catalog selection
and original-binding recovery have focused tests. This source/offline coverage
does not establish a new native/browser, Wails or full T16 result.

Private desktop qualification is separately approved for that successor selector
only. Command tests cover desktop admission and other selector/mode refusals,
unsafe path/default/tailnet inputs and saved-settings refusal without owner or
provider effects. Existing real-OS HOME, symlink, data and port tests remain due
in the affected build combinations. Actual native folder/capture/Controller
picker results need a fresh desktop-owned app and bounded execution packet;
attached-headless evidence does not prove them. Keep CompleteSetup's safe-URL
requirement and the ordinary no-flag S1 limit. See the native README.

The separate intended-release legacy restore entrypoint is
`test/native/recovery_live.py`. Its closed request admits only a private v12 or
v13 seed, the exact documented backup script/Python identities and the approved
successor tuple. It retains empty-root guards, performs paired backup/verify
and Gul-only restore, checks actual release migration and reopens the restored
data with the same provider namespace. Schema/row, original binding/creation,
draft, migration-image and live-carrier checks precede the follow-up Turn and
original Close. Its two ordered scripted Responses permit no tool/WRITE or
provider restore. See the native README for the explicit request and approval
boundary; offline harness checks do not establish actual restore qualification.

Run `node scripts/check-sot.mjs . --release-readiness` to check the recorded
v0.1 release prerequisites separately from the default development SOT gate.
It requires explicit whole-requirement promotion or a Recommended exception
with an existing implementation-memo decision anchor, and Completed required
Tasks/Epics. Historical component rows alone do not qualify. Deferred/Retired
Tasks remain excluded. Synthetic positive/negative fixtures run in the normal
SOT test suite; they never alter the real lifecycle or promote a requirement.
A passing guard supplies no substantive acceptance, Gates C/D or publication
permission. The current E16 candidate is expected to fail this release mode.

## E16-T15 security qualification

`TestStructuredRecordsKeepSafeReferencesAcrossLifecycleAndStderr` checks actual
JSON records, independent log-owner correlations, process references and raw,
digest and base64 canaries. `TestHostOwnsLogsOnlyUnderItsCoreLock` checks real
host start/stop records and excludes the host's authorization identities and
derivatives. Existing process-stderr, oversized-line, rotation and unsafe-file
regressions retain their coverage. These checks qualify the changed logger and
host boundary; they do not establish a fresh native provider or final-pair run.
`TestProductionConversationRetentionUsesSavedPolicyAndPreservesOtherContent`
loads the saved policy through the actual production assembly and checks default
and shorter cutoffs, the exact boundary, active rows and drafts with an explicit
clock. Config tests cover legacy defaults, subsequent settings updates and
invalid/overflow values. Engine tests enforce configuration before first start.
The opt-in `diagnostics` native case checks unauthenticated refusal followed by
an authenticated, bounded GetSummary from the fixed H3, without a Run or Turn.
Its offline tests check field bounds and raw, digest and base64 canaries.
The implementation memo records the remaining security evidence composition.

## Retained task records and earlier command guidance

The following records keep their original Task/candidate scope. The current
facade above supersedes earlier command wiring; historical commands and outcomes
are not rewritten as new passes.

E16-T12 keeps `make test` and `make test-ui` as the final functional gates.
The latter uses local headed Chrome at 390 and 1440 px. Its actual-v2-host
campaign views and copies diagnostics, substitutes the clipboard in the private
page, checks the identical selection fallback, and leaves OS clipboard content
untouched. It asserts schema 20, the public field allowlist and no private
paths/material. The installed-PWA and native harnesses remain opt-in source
consumers; source/build checks establish no fresh installed or native result.

`go test ./internal/archtest` replaces the removed JavaScript directory scanner.
It consumes `go list -deps`, inspects tag-excluded Go sources, and discovers new
subpackages. SQL, shell/Wails, wire, fixture, listener and service-assembly rules
remain enforced. Recursive browser and HTML checks retain the network, dynamic
import, content-storage and HTML injection bans; PWA calls stay in platform.
Positive and negative fixtures exercise a real added Go package, an indirect
helper edge, a new browser directory and each forbidden browser/HTML API.

Migration tests retain exact SQL/transform digests for 1..19 and verify the final
eleven-table retirement at 20. Empty and every historical version, deep
v12/v13/v15 records, consistent pre-DROP backups, Gul-only restore, v19 auth/Push,
middle-DROP rollback and backup refusal are covered. Existing replay/carrier
files, drafts and both attachment reference classes must survive. Historical
fixture setup uses its actual schema rather than reverse-dropping a version-20
database.

Removed-test properties are reviewed at function scope against the original
42-file, 242-function inventory and 43 additional removed or renamed Go
functions outside the original 42-file inventory (285 entries), plus one
same-name local-access test adapted to the current handlers (286 path-qualified
entries). Each has an explicit retained-assertion or retired-context disposition.
The local-access adaptation preserves its four failure-class/no-probe cases;
removed v1 handler names are retired context. The concise map is:

| Retained property | Current tests |
| --- | --- |
| Controller adoption, worker drain, original attempts, picker and refresh fences | `internal/host/runtime_controller*_test.go` and `runtime_v2_controller_policy_test.go`; original assertions moved with owner/type changes |
| Reader capability delegation and accepted legacy behavior | `runtime_latest_reader_test.go`, `provider/legacy/*_test.go`, `test/acceptance/v2fixture/legacy_test.go`, `engine/v2_legacy_submit_test.go` |
| Commit/checkpoint ordering, stream isolation and in-memory ring resume | `engine/engine_test.go`, `foundation_test.go`, activity and lifecycle regressions |
| Unknown identity, explicit lookup/replay, immutable material, draft/attachment CAS | engine and storage `v2_write*`, `v2_recovery*`, `v2_creation*` and public-v2 fixture tests |
| Typed/protected interactions, exact terminal observation and lifecycle settlement | provider/engine `v2_interaction*`, `v2_actions*`, `v2_close*`, storage interrupt/close and lifecycle tests |
| Authenticated transport, namespace, metadata, files and safe diagnostics | API auth/budget/v2/workspace/file/retirement/diagnostics tests and actual host tests |
| Frozen-provider capability, pagination and artifact validation | `provider/capabilities_v1_test.go`, `provider/legacy/*_test.go` and gateway contract/admission tests |

Global eligibility flags/Manager, SQLite delivery journal and dual checkpoints,
legacy projection-cache convergence, old automatic/list-based replay, browser-v1
wire/services and unused v1 card-detail parsers are retired by dossier Sections
5.1/5.4 and M7.3. Their API-specific assertions are removed; retained security,
identity, privacy and unknown-outcome properties use the current owners above.
Direct current-owner regressions also cover failed attempt lookup without new
work, escaped maximum v2 drafts/oversize wire, private replay/image root overlap
including Workspace symlink/case aliases and reverse containment, saved-root
policy, preserved file-request budgets, diagnostic storage failure, and exclusive
replay bytes under mode, digest and symlink refusal.
The complete function dispositions and review applicability remain Task evidence;
these groups alone do not establish that every original assertion passed.

The existing native actor-meter unit is now additionally gated by
`performance`; the default functional facade does not execute that measurement.
No numeric/load/soak campaign is part of the current development directive.
This gate change does not turn the deferred measurement into a pass.


`make test-ui` includes `python3 -B frontend/browser/verify-push.py`. This
campaign opens the actual Go HTTPS host and checked product bundle in local
headed Chrome at narrow and wide widths. Its Notification, PushManager, badge,
activation-gated window creation/focus and vendor transport are explicit fixtures. The Go sender
encrypts actual requests; an independent receiver decrypts their minimal payload.
The actual service worker displays generic fixture notifications and validates
the opening route. Trusted window creation/focus uses a dedicated read-only test
window, with actual WindowClient navigation and fresh host/card reads. The campaign also checks viewed-session
suppression, 410 pruning, permission/Home Screen/unsupported guidance, mounted
and cold offline presentation, empty browser content stores and reconnect
without a duplicate Submit. It creates and removes only private fixture state.
This establishes no real vendor subscription, OS notification, installed-PWA,
device, latency or throughput result.

The default unit gate covers RFC 8291's fixed vector, an independent receiver,
VAPID signature/audience/expiry, exact request headers, endpoint/DNS restrictions,
subscription ownership/revocation, atomic enqueue/deduplication, independent
cursor baselines, consumed-claim restart behavior, schema upgrade/key retention,
worker shutdown and network isolation from actor/SQLite writers. Existing auth
tests retain confirmed-revocation and expiry checks; an offline regression
preserves the current view when the readback fails before either condition.

`make app` checks the pinned Go toolchain and checked frontend, then builds the
real macOS arm64 desktop entry with the `release` tag. It creates a private,
unique output directory under `/tmp` and prints the physical app and manifest
paths. `make app APP_OUTPUT=/absolute/existing-parent/new-output` selects a new
output directory; existing files, directories and symlinks are refused.
The command builds `Gul.app` with bundle identifier `xyz.rootkernel.gul`,
intended version `0.1.0` and minimum macOS `14.0.0`. It does not install the app.

`package-manifest.json` records the source HEAD, working-diff and untracked-file
digests, dirty state, build tag, toolchain/frontend manifest digests and app-file
hashes. A source change during the build fails packaging and removes only the
new output. A dirty package is an identified working candidate, not a committed
release. Inspect the executable with `go version -m` to check its embedded
`-tags=release` setting independently of the package manifest.

`python3 -B scripts/test-package-app.py`, included in `make test-unit`, uses
compiler/frontend CLI stubs to check existing-output and symlink refusal,
cleared caller build flags and cleanup after a partial failed build. An actual
`make app` verifies the real build. Packaged command checks use `diagnose` with
explicit private scratch data/provider paths and a non-default port, keeping
the actual OS HOME unchanged. They do not open a desktop or start a core.


`go test -race ./cmd/gul ./internal/logging ./internal/host ./internal/gateway ./internal/deployment`
is the focused E15-T2 check; the same packages are covered by `make test-unit`.
Fixtures verify non-release defaults, production directory aliases and
descendants, reserved and invalid ports, refusal before an existing owner is
touched, private log ownership, rotation and failure cleanup. Stderr canaries
include tokens, paths, prompts and answers; a subprocess fixture also checks
line boundaries and the final partial line. Tests start no real provider.
`make test-unit` also runs `go test -race -tags release ./cmd/gul` to check the
release build selection under isolated fixtures. It installs no release.

`python3 scripts/test-backup-gul.py`, included in `make test-unit`, checks
E15-T1 backup and scratch restoration with isolated synthetic SQLite/provider
fixtures. It covers open and closed WAL databases, WAL without SHM, source
preservation, pending-attempt preservation, carrier manifests, private modes,
corruption, symlinks, sockets, source changes, control-character database names,
private-directory refusal, SQLite startup-file isolation, ordinary `*-shm`
file changes, package changes during restoration, a missing or damaged required
Gul database, missing fixture-parent preparation and failure cleanup. These checks
do not establish restoration of the installed app's two original sessions.
The backup helper requires Python 3.10 or newer and native `/usr/bin/sqlite3`.
`toolchain/versions.env` owns the Python minimum; `toolchain-check.sh --backup-only`
checks both prerequisites before `test-prepare` and `test-unit`.
Backup fixtures use a unique directory under `/Volumes/RootKernel/tmp` when
that volume is mounted and writable, otherwise the system temporary directory.
They create the mounted volume's `tmp` parent if it is missing and retain it.
They remove only their own fixtures.

E15-T3 offline checks cover initial supervision, a 60-second missing-executable
retry, five-minute cooldown, cached gates, authenticated runtime assembly after
recovery, eight/four/six provider concurrency limits, and immediate sequential
reads. Browser boundary fixtures check auth-session reads at 30/s with burst 90,
mutations at 2/s, three streams per auth session/twelve total, budget expiry,
failed-only login counting under concurrent queued requests, cancellable login
admission, and unchanged Origin/CSRF/revocation guards. Host fixtures verify that
failed Core.Start and failed production settlement retain ownership until a
subsequent Stop succeeds. Domain
acceptance scenarios pace explicit mutations within that budget, without retrying
HTTP requests. Native orphan fixtures use an explicitly supplied test-image
digest; the production entry always selects the published digest. They exercise
private owner records, kernel process generations, exact image/argv checks,
graceful and post-grace termination, and preservation of unverified processes
and provider socket nodes. An early reaped child is transient only after safe
cleanup; a leftover provider node remains terminal and untouched. Actual
Gateway.Stop fixtures verify repeated failed settlement and cleanup, followed
by recovery only after the owned child and provider node are settled. These checks
do not authorize live orphan repair.

The E2-T0 opt-in release gate is
`GUL_E2_DOLGORAE_ARCHIVE=/absolute/path/to/published/archive.tar.gz GUL_E2_DOLGORAE_EXECUTABLE=/absolute/path/to/published/dolgorae GOTOOLCHAIN=local go test -race -count=1 -v ./test/provider`.
It requires the published archive and pinned darwin/arm64 executable digests,
copies the executable into its private directory before verifying and running
it, and creates a private
temporary HOME and workspace, starts that gateway over its owned Unix socket,
and checks generated gRPC version negotiation, required methods, feature
parity, exact credential schema, lane writer support and typed protocol refusal.
The child receives an explicit minimal environment. The gate terminates only
its own child. Without the explicit executable it skips;
`make test` alone therefore does not establish this release qualification.
Offline fixture tests require digest or I/O failure to return no executable
path, without launching a provider.
`node contract/scripts/test-release-policy.mjs`, also part of `make test-unit`,
covers admission and release drift independently of a running provider.

The E2-T1 published gateway and ordinary host checks use the same two artifact
environment variables with
`GOTOOLCHAIN=local go test -race -count=1 ./internal/gateway ./internal/host ./test/provider`.
They cover collision refusal, private socket admission, crash re-handshake,
changed-binary refusal, actual host diagnostics and transport-loss
isolation. Their fixture bootstrap initializes only a temporary provider
HOME/workspace. Production starts `serve` and uses generated public gRPC;
it does not bootstrap a user's provider configuration.

The retained frozen-provider E2-T2 carrier check additionally requires
`GUL_E2_DOLGORAE_SOURCE=/absolute/path/to/exported-v0.1.3-source` for the matching
upstream native fake app-server fixture. Run
`GOTOOLCHAIN=local go test -race -count=1 ./test/provider` with all three artifact
and source variables. `fixtures/prepare_controller.py` creates a private
HOME/workspace, preprovisions the test Profile and Policy through public CLI
bootstrap commands, and uses the installed exact Codex 0.158.0 only for version
and schema inspection. Protocol/model traffic uses the native fake. The
published Dolgorae executable handles real files and generated public gRPC.
No Operator or child credential is used. Checks cover trusted principal/schema,
StartRun, verification, foreign Controller/capability
and generation refusal, and local mode, replacement and symlink rejection.
Owned Run cleanup uses public CloseRun; fixture app-servers stop themselves when
the private fixture directory disappears. This qualifies the T2 carrier boundary;
Modern session actions and adoption use the v2 harness and host tests.
Focused controller tests also reject case-varied property aliases in
unregistered candidates. Modern host adoption regressions retain the original attempt, drain,
picker, refresh-failure and policy assertions. The removed global Card refresh
and composition observer are no longer a second runtime authority.

Supplemental source testing exports the exact v0.1.3 tag into a separate
temporary tree and runs `rustup run 1.97.1 cargo build --locked --bin dolgorae`
with an isolated HOME, Cargo home and target directory. The installed Rust
toolchain may be selected through an explicit `RUSTUP_HOME`. The source-built
binary is diagnostic evidence; the published artifact remains the release gate
and final-qualification executable. Neither check uses a neighboring working
tree or a user runtime.

E0-T8 defines a serial command facade, E1-T1 extends it with the root Go product
module, E1-T2 adds the exact-pinned React bundle, and E1-T3 adds checked Gul
ConnectRPC declarations and the typed consumer-port error catalog. E1-T4 adds
isolated SQLite migration and repository fixtures. E1-T5 adds isolated Wails
shell lifecycle and shared-bundle tests without claiming authenticated attach.
The facade does not install host tools or claim assembled runtime readiness.
`make test-prepare` downloads only
declared Go and locked Bun dependencies. Generation targets rewrite only their
named checked outputs.

| Command | Contract |
|---|---|
| `make toolchain-check` | Compare the host with `toolchain/versions.env`; report an exact Go mismatch and every missing or below-minimum non-Go executable, then exit nonzero. |
| `make generate-contract` | Reproduce the pinned descriptor and deterministically rewrite only checked contract outputs. |
| `make contract-check` | Regenerate into a temporary directory; reject source/generated drift; race-test Go clients, the fake gRPC server, and the stateful `contract/scenario` provider; then check TypeScript clients, maps, and fixtures. |
| `make generate-frontend` | Install the frozen root Bun graph without lifecycle scripts, then build the exact-pinned React source into the checked shared browser/shell bundle. |
| `make frontend-check` | Install the frozen root Bun graph without lifecycle scripts, rebuild the frontend in a temporary directory, and reject any checked bundle drift. |
| `make generate-api` | Check the exact Go toolchain and available `gofmt`, then generate checked Gul Protobuf/ConnectRPC Go and TypeScript clients and the accepted provider-error catalog from pinned authorities. |
| `make api-check` | Regenerate Gul clients temporarily and reject schema, byte, inventory, or provider-error catalog drift. |
| `make test-prepare` | Validate both Go manifests, the root Bun manifest, exact Go, Bun, and shell syntax, then materialize the root and locked contract dependencies with Bun lifecycle scripts disabled. |
| `make test-unit` | Validate product manifests, typecheck and test the React foundation and generated Gul API clients, run browser-contract fixtures and race-enabled root and contract Go tests including `contract/scenario`, and run contract/facade fixtures. |
| `make test-int` | Recheck exact Go 1.27.1, product-module tidiness, frontend/API reproducibility, and SOT integrity, then run contract drift/schema/policy fixtures and whitespace checks. |
| `make test-e2e` | Run the complete checker fixture through its public command boundary. |
| `make test` | Run `test-prepare`, `check`, `test-unit`, and `test-e2e` serially. |

Go is fixed at exactly `1.27.1` until an explicit toolchain upgrade. Other host
executables use minimum-compatible versions: `wails3` `>=3.0.0-beta.8`, Node
`>=26.7.0`, Bun `>=1.4.2`, Buf `>=1.66.1`, protoc
`>=35.1`, Git `>=2.39.0`, and macOS `>=14.0.0` on arm64. A `wails` v2
installation is not a substitute. Newer non-Go host tools are accepted, but they still
must pass the build, test, and byte-for-byte descriptor checks. Language-client
generators and project dependencies remain exactly pinned in the project Go and
Bun manifests. PATH copies of those generators are not part of the host check.

`make test-prepare` checks the Bun minimum before dependency materialization.
`make test` uses the Go on `PATH` if it matches the pin. If it differs and
`mise` can locate the installed pinned version, all serial stages use that
installation. Each Go check still requires the exact version. The standalone
`make toolchain-check` checks the Go on the caller's `PATH`.

The root Go module hosts the shared core. Both Go modules use
`toolchain go1.27.1`, and Go commands run with `GOTOOLCHAIN=local` after the
live manifests and compiler are checked. The root Go race suite allows up to
20 minutes per package for the SQLite-backed tests on a busy host. The root
Bun manifest owns the React bundle and uses only exact dependency versions; the nested contract Bun
graph remains separate. Later Tasks may extend the tests but must keep the
serial facade, deterministic generation, one-bundle delivery, and fail-closed
prerequisites.

The earlier E4/E7 component campaigns used browser-v1 operator, action,
activity, file and static-markup fixtures. Those drivers are removed with the
legacy UI. Current interaction/unknown/consent, Markdown/file, history/original,
navigation/focus and responsive behavior are checked by the retained Bun tests
and the settings/operator/session-management/v2-acceptance campaigns in
`make test-ui`. Their local Chrome results retain their own fixture scope;
they establish no live provider or physical-device result.

The E8-T1 component check is `python3 frontend/browser/verify-setup.py`. It uses
existing Bun, `playwright-cli`, and Chrome in an isolated temporary loopback
fixture. It checks remote setup refusal, exact Unicode input, password bounds,
clearing before a pending request, duplicate suppression, sanitized failures and
keyboard focus recovery,
Korean composition, and absence of browser storage. It uses a fake callback,
creates no real account, and closes its browser and server. Run it separately
from `make test`; the serial facade covers the auth service and SQLite race,
rollback, migration, reopen and backup tests. Authenticated transport and native
bootstrap are E8-T2/T3 checks.

The E8-T2 component check is `python3 frontend/browser/verify-auth.py`. It
checks setup-to-login, sanitized login and rate-limit failures, password
clearing, pending duplicate suppression, focus/IME, removal of product content
on expiry/logout and retry after uncertain logout. It uses injected auth in
Chrome and creates no account or deployment. Bun transport tests separately
exercise typed Protobuf encoding, CSRF headers, setup-response reconciliation
and cancellation. The serial Go checks use real isolated TLS ConnectRPC and
SQLite fixtures for cookies, all declared feature-route guards, durable sessions,
rate bounds and active event/file stream revocation. Host/native/Serve assembly
remains E8-T3-owned and assembled application acceptance remains E14-owned.

The E8-T3 host tests use isolated protected directories, actual loopback TLS,
SQLite and the shared Connect routes. They check contention, verified native
attachment, bootstrap refusal, certificate mismatch, unsafe state, port collision
and graceful restart. Intact certificates below 30 days, including expired
leaves, renew atomically for 825 days under the owner lock; malformed/unsafe
inputs and failed persistence refuse startup. Auth state survives renewal and
a fresh native attach must use the new exact leaf. Tests require a qualified CLI/daemon version before using
Tailscale snapshot completeness. CLI tests cover dispatch, read-only diagnostics,
headless cancellation and both owned and attached desktop close paths without
opening a native window. Deployment fixtures validate Serve/Funnel configurations
and render a user launchd agent without loading it. The opt-in native check
`GUL_RUN_NATIVE_WAILS_TEST=1 GOTOOLCHAIN=local go test -race ./internal/desktop -count=1`
opens a real Wails/WebKit window against an isolated HTTPS probe to test the
pin and document-start bootstrap across same-origin navigation. It does not
qualify live-provider behavior. The assembled native opt-in opens the checked v2 bundle against the real
isolated host and injected v2 fixture, verifying login and contained local files.
It uses a test-only DOM probe, with no product HTTP control endpoint or Wails
API bridge. Its source migration is not fresh WebKit qualification.

`make test-ui` runs the current v2 delivery checks in a temporary browser profile
with a fixture-scoped SPKI pin. The retained installed harness is
`frontend/browser/verify-installed-pwa.mjs`. After separate approval,
`GUL_RUN_INSTALLED_PWA_TEST=1 python3 -B frontend/browser/verify-v2-acceptance.py`
starts its isolated v2 host and private profile instead of the ordinary two-width
campaign. It resolves global Playwright through the original npm/NODE_PATH setup.
On macOS, installation can create app shims outside the temporary profile.
It retains the explicit opt-in
guard and install/uninstall cleanup; it is outside ordinary UI checks. Do not run it merely to check a
namespace or selector change. Live Tailscale, launchd installation, system trust
and actual-provider qualification remain separate.

FileService Connect transport tests inject canceled watcher setup and unavailable
setup/stream failures and check status plus DomainError presence. The real service
also receives an already-canceled context. The Chrome file fixture returns an
overlapping continuation after a retry and verifies unique rows while retaining
stale-page and Workspace-context tests. These isolated checks settle the mounted
FileService re-entry obligations without claiming live provider qualification.

## Assembled application acceptance

`go test -race ./test/acceptance/v2fixture` uses the real TLS/core/SQLite and
checked modern adapters with an explicitly injected provider. Its driver accepts
control on stdin only. `frontend/browser/verify-v2-acceptance.py`, included in
`make test-ui`, drives the checked bundle through create, protected/typed
decisions, draft/attachment unknown recovery across restart, original/result
reads and aggregate close. Chrome, host and private profiles are closed after
the campaign. Provider call counters distinguish actual fixture dispatch from
local display or unconfirmed effects.

The old `test/acceptance/fixture`, browser-v1 acceptance/delivery/provider
drivers and published-v1 browser session campaign are retired with their API.
Frozen provider-v1 generated transport, capability admission, carrier-contract
and accepted-record read validators remain. Actual modern native qualification
belongs to E16-T14..T16 and `test/native`; deleting the old campaign establishes
no new qualification.

## E15-T4 read slice

`go test -race ./internal/provider ./internal/engine ./internal/storage ./internal/delivery/api ./internal/controller ./internal/host ./internal/delivery/web`
is the focused read-slice check. The mandatory `make test` includes these
packages, the frontend reducer/router/Markdown/page tests, typechecking and API
and bundle reproducibility.

The version-12 golden SQLite fixture is synthetic and contains no user data.
Migration checks preserve its session and controller identities, retain a
private version-12 rollback image and map unknown SubmitTurn records to manual
resolution without a replay key or digest. Repository tests cover numeric
newest-first cursors, foreign-subject refusal, late transaction rollback,
conversation/storage canaries and separate activity/closed retention.

Actor fixtures check sibling failure isolation, GetRun/timeline/cards/aggregate
resync order, no publish before commit, unchanged-stamp commits, bounded large
histories and heartbeat gaps without skipped events, original integrity and
cache isolation/clearing, six provider
streams with ten-second overflow polling, zero closed-session provider calls,
subject-scoped resume and ring overflow. Corrected fixtures also check idle
stream release, deadline-based overflow polls, explicit closed-cache rereads and
absence of duplicate legacy background reads. Provider checks cover all fifteen
variants, unknown fields/enums, typed classification and operational projection
fallback, including real generated-gRPC first-Receive refusal. A large admitted
workspace event must commit under the storage projection budget and advance its
durable checkpoint. Retained v1 checks cover
sessions bound before and after engine startup, checked action eligibility,
provider loss/recovery, transactional event notification and foreign-subject
refusal. Delayed overflow failures must meet the same polling deadline as
successful reads. A retained v1-only client must observe accepted idle-to-active
Submit, completion and approval without v2 Focus. Unknown Submit wakes
observation without another provider mutation. Authenticated v1 stream leases
must be refused before authentication and released on revocation.
Authenticated original-read failures distinguish source
corruption from invalid caller bounds. Authenticated v2 fixtures check the
unchanged auth wire messages,
Origin/CSRF, bounded pages, unread marks, originals and idle-stream revocation.

`python3 frontend/browser/verify-read.py` is an additional offline Chrome
fixture using the existing `playwright-cli`. It checks 390x844 and 1440x900
navigation, inert Markdown, latest anchoring, older-page scroll preservation,
detached entry navigation, production base CSS, history retained during new
conversation events and 44px controls. It owns a unique browser session
and temporary directory; no real provider, credential, installed app or iPhone
is used. E16-T3 owns the broader scripted multi-client UI gate.

## E16-T3 candidate fixture and native checks

`make test-ui` checks the existing bundle without regenerating it, runs the
Settings, operator and session-management regressions, and drives the checked bundle through the
explicit stateful v2 HTTPS fixture at 390x844 and 1440x900. Master's current
development directive suspends the old five-minute load/performance campaign;
its historical script and evidence remain, but it is no longer a UI gate.
The current campaign uses installed Chrome and makes no WebKit, iPhone or
installation claim.

(Historical `E23-T1` note: retired `verify-settings.py` ran this synthetic
Settings campaign; post-`E35-T4`, Profile retry, logout failure/retry, CAS draft
preservation, and original-key recovery live in `frontend/src/settings.test.tsx`,
while real-host `S1` first-run setup & persistence run in
`python3 -B frontend/browser/verify-v2-acceptance.py`.) Original scope: the bounded Settings
campaign alone. It builds the mounted product fixture in a unique physical
`/tmp` directory and opens local HTTPS with an ephemeral certificate. It installs
nothing and changes no trust, Serve or provider state. The checks cover S1,
four-tap remote Workspace addition, completed-edit history, original-key recovery
while setup is incomplete, delayed or failed Profile reads that block only fresh
creation until the runtime label is ready, Profile retry, logout failure/retry,
CAS draft preservation and explicit discard, and narrow/wide layout. Auth, provider and native callbacks
are typed fixtures; real Go route/provisioning checks remain separate. The
runner closes its browser/server and removes only its own disposable artifacts.

(Historical note: retired `verify-session-management.py` ran the T10 session
controls; post-`E35-T4`, rename Escape/save, adopt cancel, writer release lock,
and foreign-holder checks live in `frontend/src/read-operator.test.tsx`, and
real-browser rename/close dialog focus & close run in
`frontend/browser/verify-v2-acceptance.py`.) Original scope: the T10
session controls. Local Chrome checks narrow/wide rename and keyboard focus,
neutral native-selection cancellation, one tokenless writer release after response
loss, read-only outcome checks, foreign holder display, stable creation mode and
stale/unverified access, with a positive fresh-authority control.
Provider and native callbacks are constructed inputs. Real Go tests separately
cover native credential/CSRF guards, private file validation, atomic replacement,
retained original request material, old-authority recovery guidance, stale
read-commit rejection and durable refresh blocking across SQLite close/reopen.
Started-engine tests drain both watch and history workers and resume a proven
pre-replacement refusal. Release uncertainty tests retain its original record
while allowing independently guarded actions. This campaign checks function and
gesture counts; it does not measure latency or impose performance thresholds. Optional `GUL_UI_EVIDENCE_DIR` retains only
the campaign's viewport screenshots; browser/server cleanup still runs on failure.

`go test -race -count=1 ./test/acceptance/v2fixture` exercises real host/core/
SQLite/generated-client integration, typed decisions, original-key lookup,
draft conflicts, history/original reads and pool handoff. The optional
`GUL_RUN_V2_CAMPAIGN=1` Go campaign is an additional HTTP-client workload;
it does not replace the browser campaign. Private controls stay on stdin.
The fixture accepts an optional fifth positional value after its four required
values: `v2-acceptance DATA WORKSPACE PROVIDER_HOME PORT [TAILNET_HOST]`, with
`GUL_RUN_V2_ACCEPTANCE=1`. A nonempty `TAILNET_HOST` selects the real read-only
Tailscale inspector and the shared authenticated HTTPS boundary. Prepare a free
Serve port and obtain operation-time approval before changing its route; preserve
other projects' routes and roll back only the owned entry. Initialize locally
through stdin. Omitting the value preserves the loopback-only browser campaign.
`go test -race -count=1 -run TestActorDirectQueriesStayBounded ./internal/storage`
measures queries and returned rows/values with ten active and 500 closed sessions.
Those returned byte counts do not measure physical disk I/O.

The browser scenarios apply storage, CSP, external-request, private-path/enum,
overflow, composer, target-size and input-size checks to the owned states.
The native driver has offline build/admission/framing checks, included in the
normal unit facade. Its actual public-interface Gate B uses the approved current
account with private per-run state and requires the exact effect-packet approval in
[test/native/README.md](test/native/README.md).
The unit facade also runs native cleanup safety tests and race-enabled gateway
replay tests with `native_gate_b` and `release,native_gate_b` separately.
The exact Codex169 successor is included in the one-shot presend material and
original-key lookup checks. Cross-candidate material and unsafe receipts are
rejected; ordinary and release builds keep those hooks inert.
The lifecycle rejection regressions exercise Close, Recover and Reconcile through
the core and SQLite, preserve distinct mapped codes/actions across reopen, and
count mutation calls independently of observations. Interleaved Close tests
advance both the consumed cursor and Run revision before the snapshot commit;
confirmation waits for a fresh original-key observation. API and component
checks cover the closed rejection object and external-repair presentation.

`make test-live` is outside both default and UI suites. No default command
starts the real H3 gateway or a paid/account-backed task.

Until M7, `make test` and `make test-e2e` retain their existing serial shape.
The v1 fixture/probes and E8-T3 PWA history retain their original scope.
The native23 checkpoint completed Gate B; native24 requalified migration 17
and the permanent-rejection fence. The final serial gate, affected browser and
real-HTTPS regression passed after finite local corrections. T3 is Completed
under delegated member acceptance. Unchanged load/native coverage is reused
with its source and scope limits; E16-T4..T16 and whole-Epic acceptance remain due.

## E16-T14 functional native preparation

`python3 -B test/native/m2_live.py --functional` selects one closed functional
case from `GUL_FUNCTIONAL_LIVE_REQUEST`. Its default mode only prints the
effect packet. The fixed H3/Codex/companion inputs, private roots, accountless
configuration and exact execution approval remain required.

The branch prepares current API lifecycle, accepted-response loss with newer
draft/shared attachment preservation, the existing local Submit deadline and
owned-worker recovery. It reuses existing transport and settlement helpers.
The deadline diagnostic records the local context expiring after actual
acceptance; it does not report an upstream timeout or elapsed-time measurement.

`make test-unit` includes the offline functional selection, evidence-binding
and privacy checks. These checks establish no fresh native or browser result.
Bounded actual browser, result, build-replacement and collaboration contributions
and their original failures are recorded in the implementation memo. Its T14
evidence map separates reused fixture coverage from native smoke and final-pair
qualification. The corrected candidate passes the mandatory serial gate;
independent technical and member assessments accept this scope. Final-pair and
whole-Epic qualification remain separate. See [the native guide](test/native/README.md#t14-functional-cases)
for case boundaries and the execution interlock.

## E16-T4 M2 native campaign

`make test-live-m2` runs the opt-in `test/native/m2_live.py` entrypoint.
Its default preflight reads the closed `gul.native-m2-request/v1` request
and prints a concrete `gul.native-m2-effect-packet/v1` without executing it.
Execution requires operation-time approval and the matching
`GUL_LIVE_EXECUTE=1` / `GUL_LIVE_APPROVAL_SHA256` values.

`make test-unit` includes the pure M2 preflight, provisioning, cleanup,
clock-correlation and receipt checks, plus native-tag fault and telemetry tests. These checks prove
harness behavior only. Actual H3/Codex execution, the 600-second three-browser
campaign and physical iPhone verification remain separate evidence. See
[test/native/README.md](test/native/README.md) for the runtime boundary.

## Planned E15 contract and E16 actual-runtime qualification

ADR-0057 assigns `make test-live` as E16-T3 work. Its current candidate implements
a read-only preflight and separately interlocked native execution path. The
2026-11-09 private-state campaign completed Gate B against the fixed TASK-094
H3 and pinned actual Codex with scripted loopback Responses/MCP. Its macOS
`native_gate_b` image injects only the separate pre-forward Submit-loss case;
normal and release images keep that fault inert. The result includes both
Sessions' authoritative Close and separate owned-process absence. It establishes
no account-backed, device, final-pair or release qualification. TASK-069 agreement
freezes the opt-in command/environment,
isolated HOME/CODEX_HOME/workspace/Gul data, exact candidate artifacts and
checksums, contract/runtime/harness revision, scenario selection and output
schema. Run actual Gul and Dolgorae through their supported public interfaces
with the pinned actual Codex app-server backed by scripted loopback Responses.
Scripted Responses do not make this actual runtime a fake app-server.
A provider client alone cannot establish Gul acceptance.

Keep native execution, account-backed execution and device evidence separately
authorized and labelled; deterministic native runs use no account credentials.
Normal `make test` remains deterministic. E15 finishes contract/foundation
fixture acceptance and closeout before TASK-069; E16 enters only after Gate A
and the completed Phase 3 fixed runnable provider handoff. Gate B is early
native smoke inside E16-T3. E16-T16 executes the full Gul-owned campaign and
E16 closes before Phase 5 TASK-088 independently verifies its completed artifact/
evidence; TASK-089/Gul release owner bind Gate D before either publication.
Gates C/D and TASK-088/089 are not E16 completion prerequisites. E2's commands above
retain their historical v0.1.3 scope and cannot substitute for this campaign.

### E16-T1 candidate checks

The create/recover/submit implementation is accepted for the T1 source and
fixture scope. Its focused commands use isolated fixtures and do not establish
Gate B or live provider, account, device or release qualification:

- `go test -race ./internal/engine/... ./internal/delivery/api/...` checks both
  creation modes, original-key recovery, refusal/retry, draft CAS and API wiring.
  `TestEngineRegressionsR2RestartR3CASR5AttachmentsAndExhaustion` closes and
  reopens the real store, checks lookup acceptance against newer draft B,
  preserves attachment bytes across restart/concurrent cleanup, and rejects
  exhausted revisions before dispatch.
- `go test -race -run 'TestV2|TestLatestHistory' ./internal/provider ./internal/engine`
  checks the fixed-H3 principal identity, v2 refresh masks and private-content
  boundary, opaque forward tokens, latest-first paint, bounded pages and
  retained page progress after history failure. The composition regression
  `TestRetainedReaderPreservesLatestPageCapability` checks that the retained-input
  wrapper preserves latest-page support without adding it to legacy readers.
  Artifact tests verify complete
  chunk length/digest and explicit failure for missing, corrupted or truncated
  originals. Existing engine tests cover independent authority refresh,
  aggregate cadence and global versus session-scoped failure.
- `go test -race -run TestV2UpgradeRestores ./internal/storage` uses the actual
  v12 golden database and its applied v13 schema. It invokes the existing backup
  and Gul-only restore CLI on synthetic private roots, then upgrades the restored
  copy to schema 15 at T1 acceptance. The maintained T2 campaign also includes
  v15 and upgrades to the current additive schema. It compares old table SQL/digests, accepted Run and resolved
  operation identities, unresolved attempts, drafts, runtime/workspace/carrier
  bindings and legacy attachment bytes. Original databases, backups and
  synthetic carrier files remain unchanged. This is not the later provider-pair
  restore campaign.
- `go test -race -run 'TestEngineMutationFailure|TestEngineLookupRefusal|TestEngineExactReplay|TestEngineSendEligibility|TestEngineWriteCanaries|TestEngineAcceptedCreation|TestEngineSafeWriterHolder|TestEngineLegacyManual|TestEngineLateV2Attachment' ./internal/engine`
  exercises creation and submit failure classes, exact retry exhaustion, permitted
  and forbidden refusal recovery, the send matrix, metadata/log canaries,
  accepted-Run identity checks, persisted safe holder fields, and legacy manual
  review that preserves identity without provider calls and admits only separately
  submitted new work. It also checks cleanup after attaching v2 material to an
  already-running engine.
  Draft content is allowed in the draft store; these canaries check its absence
  from attempt metadata and captured logs, not from all physical database bytes.
- `go test -race -run 'TestV2ProductionTransport|TestQualifiedV2Uses' ./internal/gateway ./internal/composition`
  was the T1 command for generated v2 Connect traffic over an isolated Unix socket. It checks
  protocol/server/context admission, carrier revalidation after capacity,
  cancellation, no automatic mutation retry and v2 workspace routing when a
  legacy lifecycle port is also present. It started no Dolgorae executable.
  This historical command retains its original package list. E16-T12 retires
  composition; current explicit v2 assembly and shared workspace/draft checks
  belong to host/runtime and test/acceptance/v2fixture.
- `bun test frontend/src/read.test.tsx frontend/src/read-write.test.tsx frontend/src/read-recovery.test.tsx frontend/src/ime-submit.test.ts`
  covers delayed save/acceptance, retained local edits, explicit conflict
  resolution, attachment metadata and unsupported recovery values.
- `python3 -B frontend/browser/verify-write.py` reuses the offline read fixture at
  390x844 and 1440x900. It checks zero-session workspace selection, two creation
  modes, stored-revision Submit, A/B late acceptance, conditional clear and
  creation recovery without auto-send. It checks original-key closure, explicit
  draft restoration and new-key creation. It also checks lost responses, creation
  intent retention, named recovery, bounded writer-holder display, explicit CAS
  reconciliation, a fresh send after settlement, missing-initial-input notices,
  and explicit non-authoritative legacy review followed by separate new work.
  It applies the production CSP and checks
  external-request absence, empty web storage/CacheStorage, native-path/raw-enum
  absence, overflow, first-viewport composer placement, 44 px targets and 16 px
  inputs. `python3 -B frontend/browser/verify-read.py` retains the existing
  paging/anchoring/Markdown regressions. Both use owned canonical `/tmp` roots
  and close their browser sessions and servers.

Changed API/frontend outputs were regenerated. The final full serial facade and
both offline browser campaigns passed. The first independent result panel and
Epic contribution required correction; affected product confirmations and the
Coordinator's procedural checks resolved the current T1 gaps. The Coordinator
accepted this member under Master's delegation. Focused evidence remains usable
only while its inputs and coverage apply; later native qualification is separate.

### E16-T2 source/fixture completion checks

The Coordinator accepted T2 after independent correction confirmations and the
required source/fixture checks. No live provider, account, device or
installed-host run is implied.

- `go test -race ./internal/provider ./internal/gateway ./internal/composition ./internal/storage ./internal/engine ./internal/delivery/api`
  passed for the assembled core candidate. This is the original historical
  command; E16-T12 retires composition and current assembly lives in host.
  Later affected changes receive
  focused checks and the final serial facade before result freeze.
- `TestV2Interaction*` checks typed schemas and bounds, current authority
  fences, original-key admission/recovery, restart without ordinary answer
  material, protected explicit reentry, SQLite/backup canary absence, duplicate
  handling and preservation of the current draft. A known receipt resolves an
  Interaction attempt and does not prove the final Run result. New cases keep
  defensive failed/expired/cancelled outcomes distinct from neutral acceptance.
  Fixed-H3 accepted receipts with unknown current outcome release only their
  answer lock, allowing a second Interaction in the same nonterminal Turn.
  Contradictory absence, changed receipts and lookup failure cannot undo known
  acceptance or authorize retry or protected reentry. Receipt subjects from a
  different captured Turn are rejected. Pre-dispatch answer validation creates
  no attempt; post-dispatch storage errors never become correctable validation.
  The browser checks blank-answer correction and preserves the uncertainty lock
  for untyped transport failures. A held card refetch verifies that a known
  accepted answer is acknowledged and disabled immediately, while a different
  Interaction remains available. A definitive refusal remains correctable.
- `TestV2Tokenless*` checks confirmation and active/unverified consent,
  wrong-build refusal, unknown owned tasks, one Stop/Close/named recovery call,
  restart observation, matching close correlation, and whole-aggregate terminal
  evidence. A closed Run alone does not confirm the whole session.
- `TestV2CloseProgress*` checks persisted meaningful progress through revision
  noise and restart, the ten-minute threshold and subsequent progress.
  `TestV2StalledCloseReleasesStreamAndDiscoversNewInteraction` exercises the
  real store and running engine with an injected clock: stale settlement releases
  the stream, then a newly opened Interaction must appear through unary polling
  within ten seconds without an event or explicit wake.
- `TestV2UpgradeRestoresActualV12V13V15SchemaDataAndPrivateCarrierBackup`
  uses the actual v12 golden database with applied historical v13/v15 schemas.
  It checks unchanged original SQL/digests and records, accepted/unresolved T1
  attempts and shared attachment references, private carrier/attachment bytes,
  the existing backup/Gul-only restore CLI, and upgraded VACUUM INTO restoration.
- `TestV2Operator*` checks the mounted v2 Operator service's account/session,
  CSRF, nested unknown-field refusal and owned input clearing. A deadline-exhausting
  history fixture verifies that ordinary controls and the terminal Close commit
  perform no history/original download. Closing and named-recovery states fence
  the answer endpoint as well as the button.
- Local-cap fixtures advertise provider limits above Gul's own caps, exercise
  valid encoded payloads below/at/above 8 MiB, and submit native answers
  below/at/above 64 KiB. Lower provider bounds remain independently covered.
- `bun test frontend/src/read-operator.test.tsx` covers every named card state,
  disabled terminal/stale controls and closed-enum rejection.
- `python3 -B frontend/browser/verify-operator.py` passed at 390x844 and
  1440x900 against the shared ReadApp and generated v2 fixture. It checks ordinary
  answer preservation during updates, Stop/Close confirmation, initially
  unchecked consent, unknown versus terminal messages, distinct answer/denial/
  cancellation/elsewhere states, approval, expiry, provider failure, stale and
  unsupported cards, protected clearing/reentry, settlement attention
  and external repair without an in-product mutation. Production CSP, empty
  web storage/CacheStorage, no external requests/private paths/raw enums,
  horizontal overflow, 44 px buttons and 16 px inputs are asserted.
  The original polling-boundary and mutable-fixture failures remain recorded;
  every mock response now models an independent wire snapshot.
- Required final commands are one serial `make test`, the operator campaign
  and the existing `verify-read.py`/`verify-write.py` campaigns on the final
  applicable source. API/frontend outputs must be regenerated before that gate.
  Typed decision/question/permission and native JSON response boundaries,
  two-client first-provider acceptance, completion persistence failure/restart,
  authority-instance mismatch and stale Turn/thread/revision cases have focused
  coverage. Final result assessment must still reconcile every due clause.

### Planned regression and measurement ownership

These are Required State checks; the completed T4 read-slice evidence above
does not establish draft CAS, foreground allocation or v2 runtime support.

- E16-T1 verifies non-reused draft revisions, `expected_revision` CAS, explicit
  conflict UX, consumed-version binding and separate immutable replay material.
  Required cases are submit A/save B/late acceptance, the same sequence across
  restart, two clients saving from the same base revision, acceptance discovered
  through original-key operation lookup, and cleanup with attachments referenced
  by B. A conflict has no write effect; acceptance never deletes a newer draft.
  Edits cannot resolve an unknown operation or authorize a new-key resend.
  E16-T3 tests browser behavior; E16-T8 preserves ownership in expanded attachment UI;
  E16-T14 repeats the assembled loss/restart/lookup cases.
- E15-T21 implements foreground watch reclamation within the six-stream cap,
  deterministic priority/fairness and bounded polling. E16-T3 covers six active
  background watches plus a seventh foreground session, three clients viewing
  distinct sessions with a full pool, focus changes followed by answer/approval
  events, and background observation under sustained foreground use. Verify the
  cap during cancellation/reassignment, including more-than-six viewed demand
  and focus lease expiry. E16-T4 measures native behavior; E16-T14/E16-T16 repeat applicable
  faults and final-pair measurements.
- Use a ten-minute window after warm-up in the declared three-client/ten-session
  workload, including focus transitions and at most six distinct viewed sessions.
  Measure public event availability to visible paint: foreground answers and
  approval cards within 1 s, command start/completion within 2 s. Record event
  origin/clock correlation, Gul commit/delivery and browser paint timing;
  TASK-069 must agree the observable origin and watch cancellation/resume with
  TASK-075/079. Excess foreground demand has explicit degraded freshness and
  fair allocation; disconnected/unsupported observations cannot count as a pass
  for healthy supported latency. Background sessions outside the allocation
  complete an observation attempt within 10 s even under sustained foreground.
- E15-T21 verifies direct subject-scoped per-session Get and query-bounded Unicode
  previews. E16-T3 runs repeated actor-read fixtures with ten active sessions plus
  accumulated closed historical sessions; E16-T4/E16-T16 report dataset sizes, query
  counts, rows/bytes read and latency, alongside foreground timings. Zero provider
  calls for closed sessions cannot prove bounded local query cost. The current
  all-session Get pattern has not established a measured latency failure.
- Applied migration statements/digests, including migration 13, stay immutable.
  Persisted feature changes use additive migrations. E16-T12 numbers final destructive
  cleanup after those additions; version 14 is not reserved. Verify both v12 and
  already-created v13 upgrade paths, actual schema/prior digests, backups, accepted
  identities, unresolved attempts, attachments and unchanged carriers, with
  Gul-owned restore drills. E16-T5 owns early rehearsal against the fixed Phase 3 candidate;
  E16-T16 requalifies the final Gul pair against the fixed Phase 3 candidate,
  completing without TASK-088/089; the Phase 4 package feeds their later checks.

### Planned final real-account acceptance

E16-T16 executes a short, separately authorized actual-account run
on the exact final artifacts and contract: create a session, perform bounded
actual work with an approval, display the result, send a follow-up instruction
and close normally. Obtain Master's approval before credentials, paid work or
the real gateway are used; this planning amendment grants none of those actions.

Retain redacted scenario outcomes and exact artifact/contract/runtime identities
in the completed Phase 4 package for subsequent TASK-088 verification and
TASK-089/Gate D handoff.

Run the 30-minute three-client fault campaign through actual Gul, actual
Dolgorae and pinned native Codex with scripted loopback Responses. Disconnect
transport, terminate the owned gateway, then verify restart and recovery. Record
wall-clock duration separately from injected-time boundary results. The
real-account flow has its own evidence. The approved checkpoint leaves physical
devices, performance measurements and Tailscale Serve outside its scope.
E16-T6 stays isolated. Production cutover follows E16-T16, Epic closeout and
Gate D under separate approval.

### Planned whole-Epic handoff checks

E15 entry requires completed Phase 1 EPIC-018 (TASK-067/068). E15-T21 verifies
exact package/source/descriptor/client/fixture digests, generated gRPC surface
reproducibility, G4 corrections, foreground/fairness and bounded direct-query
fixtures, additive migrations and explicit consumer scenario ownership. Complete
foundation audit/acceptance/closeout and the Phase 2 acknowledgement before
TASK-069 in EPIC-019. No provider implementation or TASK-069 completion is an
E15 acceptance condition. Record fixture scope and unexercised runtime boundaries.

Phase 3 must close EPIC-019, EPIC-020, EPIC-009 and EPIC-021 with Gate A and
all required provider capabilities before E16 entry. Early native slice,
later features, packaging/recovery rehearsal, integration/fault, security and
final qualification run consecutively inside E16. Build intended Gul v0.1.0
before final qualification and retain the exact tested bytes; an earlier
packaging pass cannot qualify different Gul bytes.

Dossier Section 0.2 defines the Phase 2/4 manifests. Phase 4 includes exact
provider/Gul source revisions and artifact/package checksums, contract digests,
Codex runtime/harness pins, scenario/final QA outcomes, execution conditions
and redacted independently inspectable provider observations. E16-T16 and Epic
closeout satisfy all Gul-owned acceptance before publishing that package. Phase 5
normally reuses the completed artifact; no active or reopened Gul Task is needed.
Gate C remains pending until TASK-088 independent acceptance, Gate D until
TASK-089 and both release owners accept core/provider, Aquarium, Podway, exact-pair
and remaining final QA. Aquarium/Podway release obligations never gate E16 entry
or completion and add no Gul orchestration, progression or UI scope.

Changed provider bytes require impact assessment and affected integration reruns.
Gul changes require recorded corrective work, new candidate identity and
requalification. Explicitly amend the sequence when a defect blocks acceptance;
never silently interleave Epics or mark unmet work complete. Keep durable packages
under the tracked promoted-evidence policy and preserve them across consolidation.
This amendment runs none of the planned runtime checks or release operations.

## E15-T21 H1 and foundation correction checks

This section records the original H1 selection. E17-T1 below owns the corrected
selection; historical E15 evidence retains its original scope.

`make generate-contract` and `make contract-check` validate all 154 pinned H1
artifacts and 23 frozen v1 artifacts, reproduce local Go/gRPC/Connect/TypeScript
outputs and check producer digest vectors. Contract Go tests decode and round-trip
the 94 positive wire fixtures, five refusal fixtures and all 28 new-method
request/response/material-error cases, together with original-key lookup and
typed effect helpers. H1 is contract-only evidence.

Focused foundation verification uses:

```sh
go test -race ./internal/provider ./internal/engine ./internal/storage ./internal/history/contractprovider ./internal/delivery/api ./internal/controller ./internal/host ./internal/composition ./internal/delivery/web
```

This historical command retains its original owners. E16-T12 retires those
history/composition paths; current checks use the facade at the start of this
document, with frozen-reader assertions in provider/legacy and assembly in host.

This includes advisory heartbeats, independent history degradation/page commits,
selective usage refresh, mutation method/attempt effects, full-pool preemption,
fair lease rotation, direct subject-bounded Unicode previews, safe activity and
v12/v13 upgrades with unchanged migration-13 digests and Gul-only rollback images.
Run the required serial `make test` after generation. These checks use fixtures,
not real gateway/account/device or soak qualification. E16-T3 still owns opt-in
`make test-live`; E16-T14/T15/T16 and the H3/H4 gates retain actual-runtime scope.

After the validated E15 commit, `python3 scripts/export-e15-h2.py --output <path>`
exports a bounded native identity. `--verify <path>` recomputes the exact committed
Git archive SHA-256, H1 inputs and handoff/generation checksums. The exporter does
not infer review approval, user acceptance or production runtime availability.

## E17-T1 corrected H1 adoption

`make test-prepare` creates the ignored `contract/.venv-h1` environment using
Gul's Python prerequisite and the selected H1 `tools/validation/requirements.txt`:
jsonschema 4.26.0, referencing 0.37.0 and protobuf 6.31.1. `make contract-check`
requires those exact installed versions and executes the mirrored portable
validator with Python isolation and bytecode writes disabled. The validator
resolves schema references from verified local inputs without a network resolver.
Dependency installation belongs to preparation, not contract checking.

The corrected selection has 271 artifact entries and 23 frozen v1 entries.
The schema check exercises 112 fixed release cases, including external and
managed idle/null and released/proof examples, malformed/wrong-kind/wrong-scope
proofs, K-receipt substitution, unsettled counters and retained-operation states.
It checks intended repairs as well as negative outcomes. Dynamic settlement,
authority/result joins, response loss and restart remain provider-runtime work.

`make test-unit` also checks the Gul integration's refusal boundaries in isolated
copies: changed bytes, missing required cases, invalid positives and accepted
negatives. Export tests check corrected and historical committed selections,
worktree independence and refusal of a changed native target. Fixture Git commits
are test inputs, not the accepted Gul candidate.

Run the focused foundation command above, `make generate-contract`,
`make contract-check`, `bash scripts/check-sot.sh`, `node scripts/test-sot.mjs`
and the required serial `make test`. The full gate reaches the schema validator
through `test-int`'s existing contract-check delegation. Code-generation changes
must be limited to H1 source-policy metadata and the generated lock; unchanged
Proto/descriptor inputs must preserve checked wire and client bytes.

[E17-H2](docs/handoffs/E17-H2.md) is the correction handoff to Dolgorae TASK-092.
After its accepted commit, the existing exporter emits
`gul.h2-correction-export/v1`; `--revision <Gul-commit>` selects an immutable
historical or corrected candidate, and `--verify <path>` checks the entire export.
The export binds committed bytes only and cannot establish tests, review or
Gate A acceptance by itself.

### E21-T4 Library panels

Freeze candidate bytes before these eight gates and run them in order.

```sh
go test ./internal/archtest
make frontend-check
bun run typecheck && bun run test
env GUL_HAERYONG_K2_ROOT="$K2_ROOT" bash scripts/with-test-go.sh env GOTOOLCHAIN=local go test -race -count=1 -timeout=3m ./internal/host -run '^TestHaeryongK2UDSSmoke$' -v
env GUL_RUN_NATIVE_WAILS_TEST=1 bash scripts/with-test-go.sh env GOTOOLCHAIN=local go test -race -count=1 -timeout=3m ./internal/desktop -run '^TestNativeWailsHTTPS$' -v
bash scripts/with-test-go.sh make test-library-shell
env -u GUL_HAERYONG_K2_ROOT make test
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git diff --check
```

`TestHaeryongK2UDSSmoke` verifies the binary, schema, and manifest pins before
launching a disposable profile. Enforce the UID check, a physical socket
path of at most 103 bytes, and zero render Opens. After stopping the child,
compare the real user's origin-state entry set, device, inode, UID, GID,
mode, size, mtime, and ctime. Exclude atime.

The smoke transport admits these two discovery reads
(`GET /aquarium/v1/describe` and `GET /aquarium/v1/operations`) and these
manifest operation IDs.

| Area | Operations |
|---|---|
| Lifecycle and Notes | `get-trash`, `lifecycle-plan-create`, `get-lifecycle-plans-id`, `lifecycle-plan-commit`, `post-versions-id-annotations`, `get-annotations-id`, `patch-annotations-id`, `get-annotations-id-history`, `library-annotations`, `delete-annotations-id` |
| Configuration and outcomes | `get-configuration`, `head-configuration`, `configuration-plan-create`, `configuration-plan-commit`, `operation-outcome` |
| Intake and files | `post-uploads`, `upload-entry-put`, `get-uploads-id`, `get-uploads-id-ranges`, `post-uploads-id-complete`, `post-uploads-id-abandon`, `post-imports`, `library-files`, `library-file` |
| Catalog and Reader | `library-capabilities`, `library-status`, `library-projects`, `library-documents`, `library-document`, `library-versions`, `library-version`, `get-versions-id-render-bootstrap`, `get-versions-id-metadata`, `get-versions-id-references`, `get-versions-id-backlinks` |
| Review, Revisit and position | `library-review`, `put-versions-id-review`, `get-versions-id-review-history`, `library-revisit`, `put-documents-id-revisit`, `get-versions-id-reader-preference`, `get-versions-id-reading-position`, `put-versions-id-reading-position`, `get-versions-id-page-position` |
| Jobs and events | `get-jobs`, `get-jobs-id`, `post-jobs-id-cancel`, `events` |

CO-K2-Q1 records the manifest's JSON declaration for annotation DELETE and
K2's rejection of `{}` with `400 INVALID_REQUEST` / `invalid_body`. The
positive case sends no body with the exact ETag and key. CO-K2-Q2 records
the two extra purge impact kinds, `annotation_value` and
`annotation_revision`. The validator tests keep extra properties and
other enum values closed. Both tests use the original embedded pins.

The Chrome 158 fixture covers Tailnet confirmation and reuse of a Gul
step-up grant, Desktop-only configuration, and the injected Desktop import
and save flow. Gate 5 loads the authenticated HTTPS app in WKWebView with
injected picker results. Real AppKit `NSOpenPanel` and `NSSavePanel` selection
and cancellation remain `unverified` pending Master's manual verification in
an isolated Gul.app.

### E21-T5 INIT-02 acceptance

Run on interactive macOS arm64 with the pinned Go toolchain, Python 3.11 or
newer, Chrome 158, `playwright-cli`, and `lsof`. Set `K2_ROOT` and
`DOLGORAE_BIN` to absolute paths for the approved artifacts. The runner
checks the executable digests and requires Dolgorae's version response
to advertise `api_version` as `v2`.

Use Dolgorae `v0.2.0` (`b11095c2dc` prefix) for S12c. The approved binary
serves v2 HTTP over the local socket. The original `v0.1.3` pin offered
the v1 machine CLI and local gRPC interfaces. The runner builds the
WKWebView test with `gul_test_probe`, records its executable digest, and
checks that Candidate.app has no probe sources or probe markers.

```sh
receipt_dir=$(mktemp -d /tmp/gul-init02-receipt.XXXXXX)
bash scripts/with-test-go.sh env GOTOOLCHAIN=local \
  python3 -B test/acceptance/library/run-init02.py \
  --k2-root "$K2_ROOT" --dolgorae-bin "$DOLGORAE_BIN" \
  --receipt "$receipt_dir/receipt.json" --allow-dirty
```

Use `--allow-dirty` for a pre-commit candidate. Use `--preflight` with the
two artifact arguments to check pins, ports and the real renderer ledger
before starting the campaign. The full run compares the protected directory
trees before and after each track. It keeps private diagnostics in scratch.
Promote the six-file package only after the campaign succeeds. The package
directory name is the SHA-256 of the exercised Candidate.app executable.
The [E21-T5 acceptance package](evidence/aquarium/E21-T5/external-handoff/9c3a9ebcf6bd3d1cf182fd03f357f0357e7a7035b9d1308d6d4b28d308c37613/manifest.json) records the live S1–S12, §5.3 and §5.4 results.
In §5.3, K2 returns six host-path canaries in a Note. The remote
`Cockpit.Invoke` and `Library.Console` `library-annotations` reads both remove
the canaries and preserve the clean Note's text and page location fields.
S8 uses injected pickers in WKWebView for import and save. The remote
download API verifies `Range` and `ETag` against direct K2 reads. AppKit
dialog clicks and physical handset checks remain unverified.

Place the package and its INIT-02 evidence link before freezing the changed
path inventory and file digests. Run these commands in order from Gul's root
against the frozen bytes. Launch Chrome directly for Gates 5 and 6 so its
own sandbox can initialize. Record each gate's exit code for the frozen
candidate.

```sh
go test ./internal/archtest
make frontend-check
bun run typecheck && bun run test
env GUL_RUN_NATIVE_WAILS_TEST=1 bash scripts/with-test-go.sh env GOTOOLCHAIN=local \
  go test -race -count=1 -timeout=3m ./internal/desktop -run '^TestNativeWailsHTTPS$' -v
bash scripts/with-test-go.sh make test-library-shell
env -u GUL_HAERYONG_K2_ROOT -u HAERYONG_TEST_STATE_DIR make test
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git diff --check
python3 -B test/acceptance/library/run-init02.py --verify "$placed_package"
```

### E23-T4 INIT-03 acceptance

Run on an interactive macOS arm64 host that can start the packaged desktop
window, bind loopback and Unix sockets, and launch Chrome 158 directly.
Use the Gate K3 binaries and grant the runner macOS Accessibility access.
The [INIT-03 runner guide](test/acceptance/init03/README.md) lists the
fixture and evidence boundaries.

```sh
bash scripts/with-test-go.sh python3 -B test/acceptance/init03/run.py --preflight

receipt_dir=$(mktemp -d /tmp/gul-init03-receipt.XXXXXX)
bash scripts/with-test-go.sh python3 -B test/acceptance/init03/run.py \
  --bins-dir /tmp/init03-isolated-bins \
  --receipt "$receipt_dir/receipt.json" --allow-dirty \
  --expected-head 4be26955e03853aeb933de1ab77d7103d02dfda5 \
  --promote-dir "$PWD/evidence/aquarium/E23-T4"

python3 -B test/acceptance/init03/run.py \
  --verify "evidence/aquarium/E23-T4/external-handoff/$candidate_sha256" \
  --expected-head 4be26955e03853aeb933de1ab77d7103d02dfda5
```

Set `candidate_sha256` from the successful receipt and omit the `sha256:`
prefix. The live watchdog stops the campaign at 600 seconds and starts
teardown. A passing campaign includes teardown in its measured time.
App packaging and repository gates have separate time limits.

### E25-T2 INIT-04 acceptance

Run on an interactive macOS arm64 host that can start the packaged desktop
window, bind loopback and Unix sockets, and launch Chrome 158 directly.
Use the five Gate K4 binaries in `/tmp/init04-isolated-bins` and grant the
runner macOS Accessibility access (or allow the `gul_test_probe` WKWebView
fallback, which records `candidate_ax: "unverified"`). The
[INIT-04 runner guide](test/acceptance/init04/README.md) lists the fixture,
redaction, and evidence boundaries.

```sh
bash scripts/with-test-go.sh python3 -B test/acceptance/init04/run.py --preflight

receipt_dir=$(mktemp -d /tmp/gul-init04-receipt.XXXXXX)
bash scripts/with-test-go.sh python3 -B test/acceptance/init04/run.py \
  --bins-dir /tmp/init04-isolated-bins \
  --receipt "$receipt_dir/receipt.json" --allow-dirty \
  --expected-head ecb1abfaddf6f2d397ec07040909b8d704721800 \
  --promote-dir "$PWD/evidence/aquarium/E25-T2"

python3 -B test/acceptance/init04/run.py \
  --verify "evidence/aquarium/E25-T2/external-handoff/$candidate_sha256" \
  --expected-head ecb1abfaddf6f2d397ec07040909b8d704721800
```

Set `candidate_sha256` from the successful receipt and omit the `sha256:`
prefix. The live campaign executes INIT-04 §5.2–§5.4 primarily through the
isolated host API and headed Chrome 158 `390x844` (remote Serve path,
`desktop_authority: false`), plus area rendering checks across packaged
`Gul Candidate.app` (AX or `gul_test_probe` WKWebView) and headed Chrome 158
`1440x900` (desktop viewport). It checks byte-for-byte `SANHO_HOME` tree
invariance across all five poll-safe states, checks before/after snapshots of
all five protected user directories, and enforces `0/0/0` teardown cleanup
within the 600-second live campaign timer (enforced by a live watchdog alarm
and recorded `live_seconds <= 600`). App packaging and repository gates run
outside the live timer.

### E30-T1: Correlation graph, handle guard, and isolated packets

`E30-T1` verifies the memory-only 1-hop correlation graph and selection-time
coordinator (`internal/cockpit/correlation/`), the single browser-wide
`PublicContextRefs` handle guard (`internal/cockpit/contracts/private_ref.go`
and `internal/delivery/api/v2.go`), cross-path §6.8 single-authority cadence
and concurrency tests against the real shared `clirunner.Runner` and
`host.mulgaeReads` (`internal/host/cockpit_correlation_cadence_test.go`), and
static/canary `internal/archtest/` guards (`boundaries_test.go`,
`correlation_guard_test.go`):

```sh
bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/cockpit/correlation/... \
  ./internal/cockpit/contracts/... \
  ./internal/delivery/api/... \
  ./internal/archtest/...

bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/host -run 'TestCockpitCorrelation'

bash scripts/check-sot.sh && node scripts/test-sot.mjs && git diff --check
bash scripts/with-test-go.sh make check
```

Isolated release-mode producer packets for `E30` live outside the repository
under `../.producer-packets/init07-bins/` (built from clean `git archive`
extractions without mutating sibling working trees or `~/.dolgorae`):

- Dolgorae `2e5235a3`: `../.producer-packets/init07-bins/dolgorae-2e5235a3/dolgorae` (`5a6e7c780923a2cb0e7f13132ce08f526f38b9cf9d6ba0d8b7f55c2e306880d0`)
- Podway `v0.2.20` (`d3237774`): `../.producer-packets/init07-bins/podway-v0.2.20/podway` (`3e4eed85e364b810c5eaefa50cf10fec0ed4919c7637ec2908309735a4451ad5`)
- Sanho `v0.2.11` (`d3dca298`, pinned `go1.27.4`): `../.producer-packets/init07-bins/sanho-v0.2.11/sanho` (`06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c`)
- Reused K5/K10 packets: Haepari `v0.1.2` (`cfd557f6...`), Mulgae `EPIC-022` (`b753b681...`), Haeryong K10 (`e4033111...`).

### E30-T2: Podway `v0.2.20`, Haeryong K10, host correlation API, and Phase 2 fixtures

`E30-T2` verifies Podway `v0.2.20` (`XREFS` `session.context` / `podway context show` and Store `<= 16` `LEGACY_RUNTIME_STATE_UNSUPPORTED`), Haeryong Gate K10 `context_refs` projections and `?context_ref=` fail-closed queries, host-wide 8-tool correlation integration + hardened `POST /gul.v2.Cockpit/GetCorrelationLinks` (public keys only, server-derived `SubjectScope`, post-query ingress/workspace/D50 filtering, 3-axis pre-read epoch fencing), and reusable non-normative Phase 2 fixtures (`test/acceptance/checks/` `Gaori CTXRF` and `test/acceptance/handoffs/` `Sorage EPIC-028`):

```sh
bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/cockpit/... \
  ./internal/delivery/api/... \
  ./internal/archtest/... \
  ./test/acceptance/checks/... \
  ./test/acceptance/handoffs/... \
  ./test/acceptance/podwayfixture/...

GUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/host \
  -run 'TestCockpitCorrelation|TestCockpitPodway|TestCockpitGaori|TestCockpitSorage|TestCockpitHaepari|TestCockpitMulgae|TestCockpitSanho|TestDeployInt_CockpitPlatformAcceptance'

# Opt-in isolated live-binary verification against Podway v0.2.20 (stripped from default Makefile test-unit/test-serial):
GUL_E30_PODWAY_BIN="$(pwd)/../.producer-packets/init07-bins/podway-v0.2.20/podway" \
  bash scripts/with-test-go.sh go test -race -count=1 -v \
  ./internal/host -run 'TestCockpitPodwayV0220'

bash scripts/with-test-go.sh make check && make api-check && \
  node scripts/test-build-contracts.mjs && \
  bash scripts/check-sot.sh && node scripts/test-sot.mjs && git diff --check
```

### E30-T3: Cross-tool correlation UI and 4-viewport browser verification

`E30-T3` verifies the shared `<CorrelationLinks>` / `<AnchorCorrelationTrigger>`
UI primitives, canonical-key memoization and refcounted in-flight deduplication,
strict vs wire `context_ref` validation, 9-area correlation wiring (7
bidirectional areas, target-only Channels and Draft Reader, Docs Sync
`application_commit` commit-join, and excluded Usage), and headless 4-viewport
(`1440x900`, `1280x900`, `834x1194`, `390x844`) browser fidelity across light
and dark themes:

```sh
bun run typecheck
bun test frontend/src/correlation-client.test.tsx frontend/src/resources-view.test.tsx frontend/src/reviews-view.test.tsx
node scripts/check-frontend-boundaries.mjs --self-test
make generate-frontend && make frontend-check
env -u GUL_TEST_HEADED python3 -B frontend/browser/verify-correlation.py
GOTOOLCHAIN=local bash scripts/with-test-go.sh go test -count=1 ./internal/archtest
bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

`frontend/browser/verify-correlation.py` runs headless by default (unset
`GUL_TEST_HEADED`; set `GUL_TEST_HEADED=1` to inspect interactively) against an
isolated HTTPS fixture mounting the real `ReadApp` (`frontend/browser/correlation-setup.tsx`)
and asserts zero horizontal overflow across all four viewports in light and dark
themes, Back/Forward `popstate`, workspace-switch deep-link cleanup, active-view
refresh memoization (0 extra `GetCorrelationLinks` calls), post-detail gating,
keyboard/Escape focus return on anchor disclosures, normal unresolved/foreign
badges with 0 `<ErrorCard>`, 0 private `lock-request`/`request_id`/`request_key`
handles in DOM or request payloads, and 0 correlation calls on Usage.

### E30-T4: Assembled live E30 qualification

`E30-T4` qualifies the assembled `E30` correlation stack (`TestCockpitE30LiveQualification`
in `internal/host/cockpit_e30_live_qualification_test.go` +
`frontend/browser/verify-e30-live.py`) against **all 6 isolated producer packets**
under `../.producer-packets/` (default `GUL_E30_PACKETS_DIR=../../../.producer-packets`,
fail-closed on missing or SHA-256 mismatch), the **2 reusable Phase 1 fixtures**
(`test/acceptance/checks/ctxrf.go` `Gaori CTXRF` and
`test/acceptance/handoffs/epic028.go` `Sorage EPIC-028`), and real headless
`HeadlessChrome/159.0.0.0` against the live assembled Gul HTTPS server on both
Mac-local (`https://127.0.0.1:<port>`, `local_ingress: true`) and simulated
Tailnet remote ingress (`https://gul.tail123.ts.net:<port>` via `fixtureServe`
`ServeInspector` + loopback `--host-resolver-rules` MAP exercising Gul's
`router.Remote` / `local_ingress: false` / `desktop_authority: false` path;
`physical_handset: unverified`):

| Producer / Fixture | Pin / Source | SHA-256 / Mode |
| --- | --- | --- |
| Dolgorae `2e5235a3` | `../.producer-packets/init07-bins/dolgorae-2e5235a3/dolgorae` | `5a6e7c780923a2cb0e7f13132ce08f526f38b9cf9d6ba0d8b7f55c2e306880d0` |
| Podway `v0.2.20` (`d3237774`) | `../.producer-packets/init07-bins/podway-v0.2.20/podway` | `3e4eed85e364b810c5eaefa50cf10fec0ed4919c7637ec2908309735a4451ad5` |
| Sanho `v0.2.11` (`d3dca298`) | `../.producer-packets/init07-bins/sanho-v0.2.11/sanho` | `06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c` |
| Mulgae `EPIC-022` (`f7032f49`) | `../.producer-packets/init05-bins/mulgae-epic022/mulgae` | `b753b681a2b0cb384d55f96877836285ebc919efef08d629211eee9702d956d0` |
| Haepari `v0.1.2` (`ddea3fcc`) | `../.producer-packets/init05-bins/haepari-v0.1.2/haepari` | `cfd557f6182adcc11bba7e1f132b934aa22363c0c3b37f81937d323a68db4cc5` |
| Haeryong K10 (`431e5bab`) | `../.producer-packets/k10-haeryong-epic018/haeryong` | `e4033111ca409d13f8b9d29336ba590a24a3dc4e7393ac1b105b4d1175111209` |
| Gaori `CTXRF` fixture | `test/acceptance/checks/ctxrf.go` | Phase 1 fixture pending `E31-T1`/`E31-T2` live Gaori cutover |
| Sorage `EPIC-028` fixture | `test/acceptance/handoffs/epic028.go` | Phase 1 fixture pending `E31-T1`/`E31-T2` live Sorage cutover |

Run the opt-in live qualification campaign (0 skips; stripped from default
`make test-unit` / `make test-serial` via `GUL_E30_LIVE_QUALIFICATION` so default
`make test` stays deterministic and hermetic), followed by full serial `make test`
and static guards:

```sh
# 1. Opt-in assembled live E30 qualification (headless; fail-closed if GUL_TEST_HEADED=1):
env -u GUL_TEST_HEADED GUL_E30_LIVE_QUALIFICATION=1 \
  GUL_E30_EVIDENCE_OUT="$PWD/evidence/aquarium/E30-T4" \
  bash scripts/with-test-go.sh go test -v -race -count=1 -timeout=20m \
  ./internal/host -run '^TestCockpitE30LiveQualification$'

# 2. Full serial make test (opt-in unset):
env -u GUL_TEST_HEADED -u GUL_E30_LIVE_QUALIFICATION \
  bash scripts/with-test-go.sh make test

# 3. Static build-contract, SOT, diff, and archtest guards:
node scripts/test-build-contracts.mjs && \
  bash scripts/check-sot.sh && node scripts/test-sot.mjs && \
  git --no-pager diff --check && \
  bash scripts/with-test-go.sh go test -count=1 ./internal/archtest
```

Scope and isolation guarantees verified by the suite (bounded evidence in
[evidence/aquarium/E30-T4/manifest.json](evidence/aquarium/E30-T4/manifest.json)):

- **Cold selection-time reverse links & §7.2 anchors:** Dolgorae `2e5235a3` ↔
  Podway `v0.2.20` (exact 6-session oracle: `sel1=4` uncached `context show` +
  `truncated=true`, `sel2=2` + `4` cache hits, `sel3=0`, Watch resync `0`
  `context show` + `1` `status --compact` + `1` `archive list`) ↔ Mulgae
  `EPIC-022` ↔ Haeryong K10 (`features.context_refs` live describe,
  Documents/Versions/Jobs + 0-ref Draft DTO) ↔ Haepari `v0.1.2` (Go-core
  `JoinRefs` lock-request resolution with `0` leaked handles across live DOM +
  HTTP JSON responses — 186 local + 184 remote RPC responses + Go HTTP sweep —
  complemented by `internal/archtest` `TestBrowserContextRefsHandleCanarySweep`
  covering `PublicContextRefs`, `PublicWireContextRefs`, `BrowserLinkSet`,
  `ProjectCLIRead` (Podway `session.context` & Gaori `runs list`), and
  `ProjectRemote` (Haeryong document & Sorage `handoff.get`), plus
  `internal/cockpit/fanin` `TestPathWithoutRemoteDTOAndLocalHaepariProjection`
  covering Haepari Watch/event frames; Podway Watch frames have no dedicated
  handle canary test yet) ↔ Sanho
  `v0.2.11` (live `pre-push` `application_commit` with byte-for-byte invariant
  `SANHO_HOME`) + Gaori `CTXRF` and Sorage `EPIC-028` fixtures.
- **Scenario 4 (explicit Phase 1 fixture disclosure):** verifies live unreferenced
  Dolgorae `2e5235a3` and Podway `v0.2.20` sessions (0 links) alongside unreferenced
  and `200`-byte (`>187B` `R1-27`) scoped runs on the Phase 1 `Gaori CTXRF` fixture
  (pending `E31-T1`/`E31-T2` live Gaori cutover).
- **Scenario 5 & fail-closed boundaries:** foreign Dolgorae `not_indexed`,
  repo-less roadmap anchor `foreign_scope`, D50 disabled Dolgorae
  `tool_unavailable`, short SHA HTTP `200` (0 spawns) on `GetCorrelationLinks` vs
  HTTP `400` (0 spawns) on Library Console, unregistered worktree HTTP `403`, and
  `scope_id`/`installation_id`/`lock-request` HTTP `400` (0 upstream calls) on
  both local and remote ingresses.
- **Scenario 6 (filters, §6.8 caps, 62s idle window, and live Chrome):** live
  Dolgorae and Haeryong K10 Documents/Jobs `?context_ref=` filters + Gaori
  fixture `--context-ref`; with 2 registered live worktrees (`Runner.acquire`
  enforces global per-root exclusivity), live observed peak interval concurrency
  measured via test-only `clirunner.SetSpawnObserver` was Podway `1/1`
  (`<=4/<=1`) and Sanho `2/1` (`<=2/<=1`), while overall `4`/`2` cap queuing
  under `>4`/`>2` distinct roots is covered by hermetic
  `internal/cockpit/clirunner` tests and Mulgae 10s/30s cadence floor queuing
  was exercised live (`2` reads -> `1` spawn each: `1` per 30s `runs list`, `1`
  per 10s `status`); 62s idle window with active Podway Watch positive control
  (`6` domain reads) and `0` domain/reverse polls across all 7 inactive tools;
  real headless Chrome 159 across Mac-local (`186` RPC responses) and simulated
  Tailnet remote ingress (`184` RPC responses, `fixtureServe` + loopback MAP;
  `physical_handset: unverified`) with `0` `<ErrorCard>`, `0` handle leaks
  across live DOM + HTTP JSON responses (complemented by `internal/archtest`
  `TestBrowserContextRefsHandleCanarySweep` covering `PublicContextRefs`,
  `PublicWireContextRefs`, `BrowserLinkSet`, `ProjectCLIRead` Podway
  `session.context` & Gaori `runs list`, and `ProjectRemote` Haeryong document
  & Sorage `handoff.get`, plus `internal/cockpit/fanin`
  `TestPathWithoutRemoteDTOAndLocalHaepariProjection` covering Haepari
  Watch/event frames; Podway Watch frames have no dedicated handle canary test
  yet), `0` active-view refresh/S5-idle/Usage correlation calls, and `1` reload
  correlation call.
- **D50, R2-25, D33, protected trees & cleanup:** D50 disabled Dolgorae emits `0`
  Dolgorae UDS requests while other areas and cross-links keep working; stopped
  Haepari isolates cleanly; detached workspaces return `403`; isolated
  `dolgorae serve` survives `Host.Stop()` before explicit test teardown; 13
  immutable protected host trees and 8 sibling repos record `0` violations;
  cleanup audit records `0/0/0` across all 11 tracked scratch roots.


### E31-T1: Live Gaori CTXRF and Sorage EPIC-028 integration

`E31-T1` re-pins `internal/cockpit/contracts/sorage/openapi-v1.json` under
`SVC-007` to Sorage `EPIC-028` (`e7be1108e4bf4db96a87cc35f1584646a2562099`,
`sha256:5db6253e93072bdc52ac40e9aabd0b8311b8a02a40d36a52bb792a1670ef940c`) while
keeping `aquarium-operations.json` unchanged
(`sha256:81cd77c5fb7f7ee951e402bdc811617f009991447720c54148b55df979e84922`),
adds strict public `ContextRef` filtering to Checks (`ChecksRuns` ->
`runs list --context-ref`), and integrates env- and SHA-256-gated live tests
in `internal/host/cockpit_e31_live_test.go` and
`internal/host/cockpit_sorage_real_test.go`.

| Opt-in variable | Binary path | Producer identity | SHA-256 |
| --- | --- | --- | --- |
| `GUL_E31_GAORI_BIN` | `../.producer-packets/init07-bins/gaori-ctxrf/gaori` | Gaori `CTXRF` (`1f81b5d9`, reports `version: "v0.1.20"` with `capabilities: ["context_refs"]`, 9 `read_schemas[]`, 14 `errors[]`) | `45a8ab7770d0b371ef14d4831b273ab0d67d836cd4cdc606fba999f7a5099d63` |
| `GUL_E31_SORAGE_BIN` | `../.producer-packets/init07-bins/sorage-epic028/sorage` | Sorage `EPIC-028` (`e7be1108`, OpenAPI `5db6253e...`, manifest `81cd77c5...`, `describe.capabilities` includes `"context_refs"`) | `285f951cc7518d8f1f98a668c5658d78b8e061ec739c0353ea8cc6ef7e1b87d4` |
| `GUL_E29_SORAGE_BIN` | `../.producer-packets/init06-bins/sorage-epic026/sorage` | Sorage `EPIC-026` (pre-`EPIC-028` pin-mismatch fail-closed: `ToolIncompatible` / HTTP `409` / zero fallback) | `1ee60019e3ecc781985eec30134c861ffb74d916eeed920fba0f1888dc86c2e1` |
| `GUL_E29_SORAGE_V016_BIN` | `../.producer-packets/init06-bins/sorage-v0.1.6/sorage` | Sorage `v0.1.6` (pre-service-profile fail-closed: `ToolUnavailable` / HTTP `502` / zero fallback) | `31e2a3ec197b03ce4c3f99779cd271c7482d78e1e0da3169d3ffc074b595b228` |

`scripts/run-hermetic-go-test.sh` (used by `test-unit`, `test-int`,
`test-deploy-unit`, and `test-deploy-int`; verified by
`scripts/test-run-hermetic-go-test.sh`) unsets `GUL_E31_GAORI_BIN` and
`GUL_E31_SORAGE_BIN` alongside `GUL_E29_SORAGE_BIN` and `GUL_E29_SORAGE_V016_BIN`,
so default unit/int/deploy runs stay self-contained.

Focused default & frontend verification:

```sh
bun run typecheck && bun test
bash scripts/with-test-go.sh make generate-frontend && bash scripts/with-test-go.sh make frontend-check
env -u GUL_E31_GAORI_BIN -u GUL_E31_SORAGE_BIN -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN \
  bash scripts/with-test-go.sh go test -race -count=1 \
  ./internal/cockpit/... ./internal/settings ./internal/delivery/api ./internal/delivery/web \
  ./internal/archtest ./test/acceptance/checks/... ./test/acceptance/handoffs/...
env -u GUL_E31_GAORI_BIN -u GUL_E31_SORAGE_BIN -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN \
  GUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh go test -race -count=1 ./internal/host \
  -run 'TestCockpitCorrelation|TestCockpitGaori|TestCockpitSorage|TestSorage|TestDeployInt_CockpitE28|TestCockpitE31|TestDeployInt_CockpitPlatformAcceptance'
```

Opt-in live 0-skip integration verification (copies Sorage binaries into short
`0700` `/private/tmp/e31-*` roots keeping `<root>/run/daemon.sock <= 103` bytes,
re-hashes copies, leaves zero protected-tree mutations and `0/0/0` leftovers):

```sh
GUL_E31_GAORI_BIN=/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init07-bins/gaori-ctxrf/gaori \
GUL_E31_SORAGE_BIN=/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init07-bins/sorage-epic028/sorage \
GUL_E29_SORAGE_BIN=/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init06-bins/sorage-epic026/sorage \
GUL_E29_SORAGE_V016_BIN=/Volumes/RootKernel/RootKernel/aquarium-tools/.producer-packets/init06-bins/sorage-v0.1.6/sorage \
  bash scripts/with-test-go.sh go test -v -race -count=1 -timeout=5m ./internal/host \
  -run 'TestCockpitE31|TestSorageEPIC026|TestSorageV016'
```

- `TestCockpitE31GaoriPreCTXRFFailClosed` verifies non-CTXRF handshakes refuse
  `runs list --context-ref` fail-closed (`HTTP 400`, zero spawn).
- `TestCockpitE31GaoriCTXRF` verifies live `gaori-ctxrf` registration
  (`capabilities: ["context_refs"]`, 9 `read_schemas[]`, 14 `errors[]`),
  `R4-21` invariant `summary.json` (zero `context_refs` field; identical
  normalized content modulo per-run execution metadata `attempt_id`, timestamps,
  `duration_ms`, and `raw_log`; `summary_sha256` matching exact raw
  `summary.json` bytes) with `context_refs` stored in `status.json` (verified by
  recomputing Gaori's exact 10-input `status_hash` excluding `context_refs`) and
  live `.running.json`, `runs list --context-ref` + cold reverse lookup via
  `GetCorrelationLinks`, `>187`-byte scoped runs (`R1-27`/`R4-18`) observable
  with caller refs and omitted `run_ref`, unreferenced runs (0 links, 0 errors),
  `aq:haepari:lock-request:*` handle stripping on local & remote DTOs, and
  fail-closed `>16` explicit refs before domain record creation.
- `TestCockpitE31SorageEPIC028` (historical `E31-T1` 74-op `sorage-epic028`
  suite; after the Gate K9 `E33-T1` and `E36-T1` `sorage v0.2.0` contract
  re-pins, `sorage-epic028` fails closed as `incompatible` / HTTP `409` while
  current live `sorage v0.2.0` UDS verification runs in
  `TestCockpitE36SorageV020LiveUDS`).
- `TestCockpitE31CrossToolLiveLinks` (historical `E31-T1` cross-link suite;
  after the Gate K9 `E33-T1` contract re-pin, verifies fail-closed
  `ToolIncompatible` / HTTP `409` on `sorage-epic028` and skips the superseded
  74-op cross-link assertions cleanly).
- `TestSorageEPIC026PreEPIC028PinMismatchFailClosed` and
  `TestSorageV016RealFailClosed` verify pre-`EPIC-028` (`409` / `incompatible`)
  and pre-service-profile (`502` / `unavailable`) fail-closed refusals.

### E31-T2: Assembled 8-producer INIT-07 acceptance

`E31-T2` runs the full assembled `INIT-07` acceptance campaign
(`TestCockpitE31LiveAcceptance` in
`internal/host/cockpit_e31_acceptance_test.go` +
`frontend/browser/verify-e31-live.py`) against **all 8 pinned isolated
clean-archive producer binaries** under `../.producer-packets/` (zero Phase 1
fixtures), real headless Chrome across all four unified-shell viewports
(`1440x900` and `1280x900` local ingress; `834x1194` and `390x844` simulated
Tailnet remote ingress; `physical_handset: "unverified"`), and packaged
`Gul Candidate.app` (`gul serve` + desktop `Attach` + real `gul diagnose --json`
samples):

| Producer | Pin path (under `../.producer-packets/`) | SHA-256 |
| --- | --- | --- |
| Dolgorae `2e5235a3` (`v0.2.0` api v2) | `init07-bins/dolgorae-2e5235a3/dolgorae` | `5a6e7c780923a2cb0e7f13132ce08f526f38b9cf9d6ba0d8b7f55c2e306880d0` |
| Podway `v0.2.20` (`d3237774`) | `init07-bins/podway-v0.2.20/podway` | `3e4eed85e364b810c5eaefa50cf10fec0ed4919c7637ec2908309735a4451ad5` |
| Gaori `CTXRF` (`1f81b5d9`) | `init07-bins/gaori-ctxrf/gaori` | `45a8ab7770d0b371ef14d4831b273ab0d67d836cd4cdc606fba999f7a5099d63` |
| Sorage `EPIC-028` (`e7be1108`) | `init07-bins/sorage-epic028/sorage` | `285f951cc7518d8f1f98a668c5658d78b8e061ec739c0353ea8cc6ef7e1b87d4` |
| Sanho `v0.2.11` (`d3dca298`) | `init07-bins/sanho-v0.2.11/sanho` | `06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c` |
| Mulgae `EPIC-022` (`f7032f49`) | `init05-bins/mulgae-epic022/mulgae` | `b753b681a2b0cb384d55f96877836285ebc919efef08d629211eee9702d956d0` |
| Haepari `v0.1.2` (`ddea3fcc`) | `init05-bins/haepari-v0.1.2/haepari` | `cfd557f6182adcc11bba7e1f132b934aa22363c0c3b37f81937d323a68db4cc5` |
| Haeryong Gate K10 (`431e5bab`) | `k10-haeryong-epic018/haeryong` | `e4033111ca409d13f8b9d29336ba590a24a3dc4e7393ac1b105b4d1175111209` |

`GUL_E31_LIVE_ACCEPTANCE` and `GUL_E31_EXTERNAL_CONCURRENT_SIBLINGS` are unset
by `scripts/run-hermetic-go-test.sh` (verified by
`scripts/test-run-hermetic-go-test.sh` and `scripts/test-build-contracts.mjs`)
so default `make test` and `make test-deploy` stay hermetic and all 8 sibling
repositories remain strict fail-closed by default;
the test skips cleanly when unset and fails closed if `GUL_TEST_HEADED=1` or if
any binary SHA-256 mismatches. When an unrelated concurrent session edits a
named sibling checkout on the same host, setting
`GUL_E31_EXTERNAL_CONCURRENT_SIBLINGS=<comma-separated-repo-names>` records that
external change transparently under `concurrent_external_sibling_notes` in
`scenarios.json` while keeping all remaining sibling repos and all 13 immutable
protected host trees strictly fail-closed (`0` violations).

```sh
# 1. Package isolated Gul Candidate.app (outside the repository):
cand_out=$(mktemp -d /tmp/gul-e31-cand.XXXXXX)/app
bash scripts/with-test-go.sh make app APP_OUTPUT="$cand_out" APP_CHANNEL=candidate

# 2. Run opt-in 8-producer headless E31-T2 acceptance campaign (0 skips):
env -u GUL_TEST_HEADED \
  GUL_E31_LIVE_ACCEPTANCE=1 \
  GUL_E31_CANDIDATE_APP="$cand_out/Gul Candidate.app" \
  GUL_E31_EVIDENCE_OUT="$PWD/evidence/aquarium/E31-T2" \
  bash scripts/with-test-go.sh go test -v -race -count=1 -timeout=20m \
  ./internal/host -run '^TestCockpitE31LiveAcceptance$'

# 3. Focused handle-canary, Makefile, SOT, and repository checks:
bash scripts/with-test-go.sh go test -race -count=1 ./internal/cockpit/contracts ./internal/archtest
bash scripts/with-test-go.sh make check && \
  node scripts/test-build-contracts.mjs && \
  bash scripts/check-sot.sh && node scripts/test-sot.mjs && git --no-pager diff --check
```

Closes `E30-FB-001` (`TestProjectPodwayWatchHandleCanary` + `archtest`
`ProjectPodwayWatch` sweep + live Chromium `addInitScript` Watch/SSE streaming
chunk scanning on both local and remote ingresses), `E30-FB-002` (fail-closed
`trigger_diffs`, producer-level `browser_idle_35s` / `browser_tab_switch` /
`browser_reload` windows, proto3 JSON `desktop` check, strict SQLite-only
`~/.sorage` diff tolerance, harness-`TMPDIR` Playwright temp dirs, and
harness-emitted disclosure metadata + `manifest.json`), and `E30-FB-003` (5
distinct live Git worktrees proving Podway overall cap `4` / per-worktree `1`
and Sanho overall cap `2` / per-worktree `1` through real `clirunner.Runner`),
plus all INIT-07 Scenarios 1–7, §5.3 I1 creation checks, §5.4 all-8-tool
removal/incompatibility & bidirectional D50 isolation, `0/0/0` cleanup, and
untouched protected host trees.

### E32-T1 Gate K8 Haeryong Wiki Manager Live Integration

`TestHaeryongK8WikiManagerLive` (`internal/host/haeryong_k8_manager_live_test.go`)
is opt-in (`GUL_E32_LIVE_HAERYONG=1`, optional `GUL_E32_HAERYONG_BIN` defaulting
to `../.producer-packets/init08-bins/haeryong-epic012/haeryong`) so default
`make test` and `make test-int` remain 100% hermetic. It boots the pinned Gate
K8 `haeryong-epic012` binary (`sha256:58cac8de...`) in a private `/tmp` profile,
verifies the UDS handshake against `HaeryongSchemaPin` (`7ed7e3a1...`) and
`HaeryongManifestPin` (`5d165efd...`), checks `ConsoleIdentity.local_ingress`,
exercises Mac-local (`Local` and `Desktop`) Wiki Manager reads, 3-field
`NOT_FOUND` classification, AI-disabled `503 FEATURE_NOT_READY`, and fail-closed
`Remote` HTTP `403` denial, while confirming real user Haeryong `origin-state`
stays untouched.

```sh
GUL_E32_LIVE_HAERYONG=1 \
  bash scripts/with-test-go.sh go test -race -count=1 -v \
  -run '^TestHaeryongK8WikiManagerLive$' ./internal/host
```

### E32-T2 Non-Contiguous Release Scope & Isolated-Home Haeryong/Sorage Parity Preflights

`scripts/check-sot.mjs` (`readReleaseScope`) accepts comma-separated contiguous
ranges (`E<n>..E<m>`) and standalone Epics (`E<n>`), such as
`Release scope: E0..E31, E34, E35`, while failing closed on malformed tokens,
reversed sub-ranges, unregistered endpoints/items, duplicate or overlapping
Epics, retired-only selections, and fenced/duplicate declarations.
`scripts/test-sot.mjs` normalizes `Release scope:` inside `releaseFixture()`
and covers both positive and negative non-contiguous scope cases.

`TestCockpitE32ParityPreflight` (`internal/host/cockpit_e32_preflight_live_test.go`)
is opt-in (`GUL_E32_PARITY_PREFLIGHT=1`, scrubbed by
`scripts/run-hermetic-go-test.sh` so routine `make test` and `make test-int`
stay 100% hermetic). Optional overrides:
- `GUL_E32_HAERYONG_BIN` (defaults to `../.producer-packets/init08-bins/haeryong-epic012/haeryong`, `sha256:58cac8de...`)
- `GUL_E32_SORAGE_BIN` (defaults to `../.producer-packets/init07-bins/sorage-epic028/sorage`, `sha256:285f951c...`)
- `GUL_E32_EVIDENCE_OUT` (emits bounded redacted `aquarium.promoted-evidence/v1` artifacts under `evidence/aquarium/E32-T2/`)

```sh
bash scripts/check-sot.sh && node scripts/test-sot.mjs

GUL_E32_PARITY_PREFLIGHT=1 \
  GUL_E32_EVIDENCE_OUT="$PWD/evidence/aquarium/E32-T2" \
  bash scripts/with-test-go.sh go test -race -count=1 -v -timeout=5m \
  -run '^TestCockpitE32ParityPreflight$' ./internal/host
```

The preflight boots isolated Gate K8 `haeryong-epic012` and `sorage-epic028`
daemons in private `/private/tmp` roots (with `<SORAGE_HOME>/state/api-token`
locked `chmod 0000`), mounts UDS auditing proxies through Gul's real `Host`,
`BrowserBoundary`, and `Router` stack (Mac-local + verified Remote ingress),
scores all 7 Haeryong `EPIC-015` categories and all 5 Sorage `INIT-06` journeys
individually (`Pass`/`Fail`/`Indeterminate`), verifies zero real user-state
mutation across protected host trees (`~/.dolgorae`, `~/.sorage`,
`~/Library/Application Support/Gul`, `~/Library/Application Support/Haeryong/{origin-state,clients}`)
and `0/0/0` scratch cleanup, and promotes redacted evidence to
[evidence/aquarium/E32-T2/manifest.json](evidence/aquarium/E32-T2/manifest.json).

### E33-T1 INIT-08 Web UI Retirement Acceptance & Sorage EPIC-027 Re-Pin

> **Post-`E36-T1` note:** After `E36-T1` re-pinned `contracts.SorageContractPin`
> to official `sorage v0.2.0` (`sha256:ffa79fec...`),
> `TestCockpitE33INIT08Acceptance` verifies fail-closed `ToolIncompatible` /
> HTTP `409` on historical Gate K9 `sorage-epic027` and exits cleanly via
> `t.Skipf` before Scenarios 1B/2–7 and evidence output. Current live
> `sorage v0.2.0` UDS verification runs in `TestCockpitE36SorageV020LiveUDS`
> below.

`E33-T1` re-pins `internal/cockpit/contracts/sorage/` (`openapi-v1.json`
`sha256:1ff2e45e...`, `aquarium-operations.json` `sha256:5644910b...`, `71`
operations [`39` `remote: true`, `76` static error codes]; `session.exchange`,
`handoff.upload`, and `handoff.revise.upload` removed under Sorage `EPIC-027` /
Sorage ADR-0043) and adds two opt-in isolated acceptance suites (`GUL_E33_*`
vars are scrubbed by `scripts/run-hermetic-go-test.sh` for unit/int tiers, and
`TestInit08WKWebViewLiveHaeryongEPIC015` additionally requires BOTH
`GUL_E33_WAILS_ACCEPTANCE=1` AND `GUL_RUN_NATIVE_WAILS_TEST=1` so
`make test-e2e-system` — which invokes `go test` directly rather than
`run-hermetic-go-test.sh` — skips it cleanly):

1. `TestCockpitE33INIT08Acceptance` (`internal/host/cockpit_e33_acceptance_test.go`,
   opt-in via `GUL_E33_INIT08_ACCEPTANCE=1`): boots isolated `sorage-epic028` ->
   `sorage-epic027` (`5fed19c5...`) and `k10-haeryong-epic018` rev 31 ->
   `haeryong-epic015` rev 36 (`d3fa9887...`) upgrades, exercises Scenarios 1–5
   and §5.4–§5.5 (including headless Chrome `frontend/browser/verify-e33-init08.py`
   on `1440x900` Mac-local Desktop Library Published Reader & `390x844`
   simulated Tailnet remote Published/Draft Readers with exact `loader.js`
   SHA-256 verification and zero browser `pageerror`/`console.error` outside
   the intentional `<ErrorCard>` 404 probe, `get-drafts-id-file` attachment-only
   download, packaged `-tags release` `Gul Candidate.app` desktop
   `WailsLibraryPicker` bootstrap + `gul diagnose --json`, real macOS Wails
   WKWebView real Gul React UI full-page `/cockpit/library` load,
   `NativeImport`/`NativeSave` with injected picker & Branch B `/r/`·`/rd/`
   without Companion, Overhaul §3.3 render-proxy header-stripping &
   upstream-`Access-Control-*` hygiene audit, INIT-02 S10 logout `principal-end`
   invalidation, INIT-02 S11 AI-disabled `503 FEATURE_NOT_READY` vs non-AI
   Library, INIT-02 S12 D50 Dolgorae-disabled, active K10 legacy owner bearer
   rejection, Sorage TCP+UDS+multipart-revise `422 CONFIG_INVALID` JSON probes,
   pre-upgrade pins/binaries [`sorage-v0.1.6` `502` `unavailable`,
   `sorage-epic028` & `k10-haeryong-epic018` `409` `incompatible`], busy `429`,
   and D50 isolation), verifies symmetric protected host trees & pre-teardown
   socket + real-PID `0/0/0` cleanup, discloses unverified items honestly
   (`physical_handset`, `appkit_modal_click`, `init06_mid_stream_tcp_uds_drop`,
   `init02_s12_dolgorae_uninstalled_and_live_toggle`), and emits bounded
   redacted evidence to `GUL_E33_EVIDENCE_OUT`.
2. `TestInit08WKWebViewLiveHaeryongEPIC015` (`internal/desktop/init08_wails_darwin_test.go`,
   opt-in via BOTH `GUL_E33_WAILS_ACCEPTANCE=1` AND `GUL_RUN_NATIVE_WAILS_TEST=1`
   with `-tags gul_test_probe`): standalone real macOS Wails WKWebView
   verification loading Gul's real React frontend bundle for full-page
   `/cockpit/library` load under `Referrer-Policy: no-referrer`, live
   `LibraryPanel/GetBootstrap`, `NativeImport` & `NativeSave` (injected picker),
   and first-open Branch B `/r/` & `/rd/` against live headless
   `haeryong-epic015` without Companion (`appkit_modal_click: unverified`).

Optional binary overrides: `GUL_E33_SORAGE_BIN`, `GUL_E33_SORAGE_PREV_BIN`,
`GUL_E33_SORAGE_V016_BIN`, `GUL_E33_HAERYONG_BIN`, `GUL_E33_HAERYONG_K10_BIN`,
`GUL_E33_EVIDENCE_OUT`.

```sh
GUL_E33_INIT08_ACCEPTANCE=1 \
  GUL_E33_EVIDENCE_OUT="$PWD/evidence/aquarium/E33-T1" \
  bash scripts/with-test-go.sh go test -race -count=1 -v -timeout=15m \
  -run '^TestCockpitE33INIT08Acceptance$' ./internal/host

GUL_E33_WAILS_ACCEPTANCE=1 GUL_RUN_NATIVE_WAILS_TEST=1 \
  bash scripts/with-test-go.sh go test -race -tags gul_test_probe -count=1 -v \
  -timeout=5m -run '^TestInit08WKWebViewLiveHaeryongEPIC015$' ./internal/desktop
```

Promoted redacted evidence: [evidence/aquarium/E33-T1/manifest.json](evidence/aquarium/E33-T1/manifest.json).

### E36-T1 Sorage v0.2.0 contract re-pin

`E36-T1` re-pins Gul's embedded `SVC-007` Sorage contract (`internal/cockpit/contracts/sorage/`)
to official `sorage v0.2.0` (`070db9e4`: `openapi-v1.json` `242,018` bytes,
`sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a`;
`aquarium-operations.json` `32,462` bytes,
`sha256:38292a68da635cafb1afef1d2f94f41726ad598b9e4962012638ac7abc59dae4`,
`71` ops, `39` `remote: true`, `74` static error codes with `ARTIFACT_TOO_LARGE`
and `CHN_TOO_LARGE` retired). `GUL_E36_SORAGE_BIN` is explicitly scrubbed by
`scripts/run-hermetic-go-test.sh`.

1. `TestCockpitE36SorageV020ContractAdmissionAndPreV020FailClosed`
   (`internal/host/cockpit_e36_sorage_v020_test.go`, hermetic, runs inside
   `make test-int`): verifies `v0.2.0` admission (`ToolCompatible` / `200`) and
   fail-closed `ToolIncompatible` / HTTP `409` rejection for Gate K7 `EPIC-028`,
   Gate K9 `EPIC-027`, OpenAPI-only mismatch, and manifest-only mismatch.
2. `TestCockpitE36SorageV020LiveUDS`
   (`internal/host/cockpit_e36_sorage_v020_test.go`, opt-in via
   `GUL_E36_SORAGE_BIN`, expected SHA-256
   `613ec442042baae5345d7363f4306e643be551b2d021f1cfd8f93446e4b7059a`): starts an
   isolated `sorage v0.2.0` daemon under `/private/tmp/e36-*`, locks
   `state/api-token` to `0000`, verifies live `/aquarium/v1/describe` and
   `/aquarium/v1/operations`, exercises `runtime.changes`, `handoff.list` /
   `memo.list` / `channel.list` cursor pagination (`limit=1` -> `null`),
   `handoff.events`, `channel.messages`, and `memo.add` `replay-only`, audits
   `0` `Authorization` headers + `Aquarium-Actor: user` /
   `Aquarium-Actor-Via: gul` on `/api/v1/` UDS calls, sweeps local/remote DTOs
   for `bodyPath` and host-path leaks, and verifies zero mutations to
   protected host trees (`~/.sorage`, `~/.dolgorae`,
   `~/Library/Application Support/Gul`).

```sh
GUL_E36_SORAGE_BIN=/abs/path/to/sorage-v0.2.0 \
  bash scripts/with-test-go.sh go test -race -count=1 -v \
  -run '^TestCockpitE36SorageV020LiveUDS$' ./internal/host
```
