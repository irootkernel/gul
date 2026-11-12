# Testing and developer commands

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
changed-binary refusal, actual host profiles/diagnostics and transport-loss
isolation. Their fixture bootstrap initializes only a temporary provider
HOME/workspace. Production starts `serve` and uses generated public gRPC;
it does not bootstrap a user's provider configuration.

The E2-T2 carrier/adoption check additionally requires
`GUL_E2_DOLGORAE_SOURCE=/absolute/path/to/exported-v0.1.3-source` for the matching
upstream native fake app-server fixture. Run
`GOTOOLCHAIN=local go test -race -count=1 ./test/provider` with all three artifact
and source variables. `fixtures/prepare_controller.py` creates a private
HOME/workspace, preprovisions the test Profile and Policy through public CLI
bootstrap commands, and uses the installed exact Codex 0.158.0 only for version
and schema inspection. Protocol/model traffic uses the native fake. The
published Dolgorae executable handles real files and generated public gRPC.
No Operator or child credential is used. Checks cover trusted principal/schema,
StartRun, verification, atomic matching adoption, foreign Controller/capability
and generation refusal, and local mode, replacement and symlink rejection.
Owned Run cleanup uses public CloseRun; fixture app-servers stop themselves when
the private fixture directory disappears. This qualifies the T2 carrier boundary;
T3 owns the ordinary authenticated host session-action scenario.
Focused controller tests also reject case-varied property aliases in
unregistered candidates. Composition and aggregate-refresh regressions verify
that Card failures block repeated reconnect and runtime reassembly until a
checked Card read succeeds; the focused composition test stubs observation
acknowledgement.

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
| `make test` | Run `test-prepare`, `test-unit`, `test-int`, and `test-e2e` serially. |

Go is fixed at exactly `1.27.1` until an explicit toolchain upgrade. Other host
executables use minimum-compatible versions: `wails3` `>=3.0.0-beta.8`, Node
`>=26.7.0`, Bun `>=1.4.2`, Buf `>=1.66.1`, protoc
`>=35.1`, Git `>=2.39.0`, and macOS `>=14.0.0` on arm64. A `wails` v2
installation is not a substitute. Newer non-Go host tools are accepted, but they still
must pass the build, test, and byte-for-byte descriptor checks. Language-client
generators and project dependencies remain exactly pinned in the project Go and
Bun manifests. PATH copies of those generators are not part of the host check.

`make test-prepare` checks the Bun minimum before dependency materialization.
The root Go module hosts the shared core; both Go modules use
`toolchain go1.27.1`, and Go commands run with `GOTOOLCHAIN=local` after the
live manifests and host compiler are checked. The root Bun manifest owns the
React bundle and uses only exact dependency versions; the nested contract Bun
graph remains separate. Later Tasks may extend the tests but must keep the
serial facade, deterministic generation, one-bundle delivery, and fail-closed
prerequisites.

The selected E4-T3/T5 browser check is `python3 frontend/browser/verify-actions.py`.
It requires existing Bun, `playwright-cli` and Chrome, builds an isolated component
fixture in a temporary directory, serves it on a loopback ephemeral port, and
closes its browser session and server afterward. It covers six Interaction
outcomes, writer changes and prompt/consent behavior against explicit fakes,
including typed WRITE-submit rejection and unknown outcomes with retained drafts.
It also checks inert artifact Markdown, path-shaped reference text, and the absence
of executable elements and external resource loads.
It installs nothing and remains separate from `make test` and live-provider
acceptance. The fixture is typechecked with the frontend test sources.

The E7-T1 browser check is `python3 frontend/browser/verify-files.py`. It
requires existing Bun, `playwright-cli`, and Chrome. The check builds the
responsive operator component against explicit typed clients in a temporary
loopback fixture and exercises desktop panes, iPhone-size
navigation, session selection, file browsing, preview, degraded Git status,
pagination and retry, comparison, workspace return, navigation-write isolation,
explicit refresh, delayed compare and refresh failures after navigation, and
representative client failures. It is separate from
`make test` and does not qualify authenticated delivery or a live provider.

The E7-T2 browser check is `python3 frontend/browser/verify-activity.py`.
It requires existing Bun, `playwright-cli`, and Chrome.
It builds an isolated typed-client fixture and checks mobile navigation status,
pending Interaction priority, chronological conversation across refresh and
pagination, accepted-user Prompt History with inline and artifact originals,
linked Turns outside the loaded page, close receipts and transport failure,
read degradation, bounded pending-card fan-out, same-session status retention,
typed external blockers, per-entry original-response errors, suppression of
superseded original success and failure, and successful retry after a visible
original error in real Chrome.
`make test` typechecks the fixture and runs focused artifact integrity,
provider page limit and typed blocker unit tests. The browser check remains
separate from `make test`
and does not qualify authenticated delivery or a live provider.

The E7-T3 browser check is `python3 frontend/browser/verify-accessibility.py`.
It requires existing Bun, `playwright-cli`, and Chrome. It builds isolated
typed-client fixtures and checks Korean composition in both commit event
orders, explicit pointer and keyboard submission after lost keyup or composition
end, keyboard focus after session, Turn, and file navigation, distinct accessible controls,
and visible focus at desktop,
tablet, and phone sizes. It is separate from
`make test`; actual supported-device and assembled-product acceptance remain
with E9.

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
and graceful restart. They also reject expired or damaged persisted certificates
without rewriting them and require a qualified CLI/daemon version before using
Tailscale snapshot completeness. CLI tests cover dispatch, read-only diagnostics,
headless cancellation and both owned and attached desktop close paths without
opening a native window. Deployment fixtures validate Serve/Funnel configurations
and render a user launchd agent without loading it. The opt-in native check
`GUL_RUN_NATIVE_WAILS_TEST=1 GOTOOLCHAIN=local go test -race ./internal/desktop -count=1`
opens a real Wails/WebKit window against an isolated HTTPS probe to test the
pin and document-start bootstrap across same-origin navigation. It does not
qualify live-provider behavior. The assembled native check also opens the checked operator bundle against the real isolated host with an explicitly injected fake and verifies login, session selection, exact prompt original and safe local files.
`python3 frontend/browser/verify-delivery.py` builds the real isolated host and
opens the checked entry in Chrome, with a temporary profile and a fixture-scoped
certificate pin. The default run checks login, refresh, offline refusal and
reconnect, then closes Chrome and the host. It skips actual PWA installation.
`GUL_RUN_INSTALLED_PWA_TEST=1 python3 frontend/browser/verify-delivery.py`
additionally uses a temporary persistent Chrome profile and privileged CDP pipe
to install, launch and uninstall the PWA. On macOS this can create an app shim
outside the temporary profile and requires explicit approval for those host
effects before execution. That installed-PWA gate must pass before E8-T3 is
accepted; manifest and service-worker readiness alone do not satisfy it.
Both checks are separate from `make test`; live Tailscale, launchd installation,
system trust and actual-provider qualification remain outside these checks.

FileService Connect transport tests inject canceled watcher setup and unavailable
setup/stream failures and check status plus DomainError presence. The real service
also receives an already-canceled context. The Chrome file fixture returns an
overlapping continuation after a retry and verifies unique rows while retaining
stale-page and Workspace-context tests. These isolated checks settle the mounted
FileService re-entry obligations without claiming live provider qualification.

## Assembled application acceptance

`go test -race ./test/acceptance/fixture` runs the real TLS/core/SQLite and
checked-adapter flows without a native window or real provider. It covers
sequential read and first-write admission, busy rejection, long/duplicate prompt
history and originals, waiting approval, Specialist results, root-only close,
restart, all declared feature-service guards, offline local presentation and blocked Submit/
writer/close requests. Provider-call counters prove WRITE intent and no Submit
replay after restart; a blocked offline Submit creates no durable attempt. Direct fake-port checks pin unknown/unverified startup, stable thread identity across WRITE then READ, retained WRITE policy, unsupported-lane refusal and cross-run writer conflict. Other fixture assertions cover ambiguous binding lookup, typed pre-dispatch persistence failure and both Diagnostics availability branches. The production-composition Submit refusal is asserted by `go test -race ./internal/host`. Additional assembled checks verify offline startup releases its listener and singleton lock, the maximum escaped-text JSON request is accepted, and an oversized wire request is refused before provider dispatch. The Submit race suites, `go test -race ./internal/mutation ./internal/mutation/contractprovider`, cover no-effect gate closure, durable rejection across restart, retained unknown replay and typed rejection-persistence failure. Fixture setup uses the protected native permission flow.

`python3 frontend/browser/verify-acceptance.py` builds the explicit acceptance
driver and uses Chrome with a temporary profile and that fixture's certificate
pin. It exercises runtime-profile/model/effort/lane/policy compatibility selection through the checked bundle, busy draft preservation, original/result
integrity, restart, provider/stream loss, offline files and aggregate close. It
also faults one browser event connection, holds rejoin while a real result is published, and asserts automatic reconnection plus content-panel catch-up,
keeps close pending across a polling interval, and checks an isolated unknown-
outcome session for draft retention, size guidance and no replay. The
driver refuses to run without `GUL_RUN_ASSEMBLED_ACCEPTANCE=1`; controls use stdin,
never a product HTTP endpoint. The script sets the opt-in for its own child only.

These checks supplement `make test`. The native opt-in above includes
`TestNativeAssembledCheckedApplication`; it drives the real WebKit DOM through a
test-only native probe and reports over child stdout. It adds no Wails API bridge.
The fixtures close their temporary hosts, windows and browser profiles.
Released executable/UDS integration, real Controller/carrier creation, image
handoff, live runtimes, launchd/Serve deployment and supported devices need E2/E9
qualification.

## Released-provider session qualification

`python3 frontend/browser/verify-provider.py` is an opt-in Chrome check of the
ordinary production host and checked bundle against the published Dolgorae
v0.1.3 binary. Set `GUL_E2_DOLGORAE_EXECUTABLE`, `GUL_E2_DOLGORAE_ARCHIVE` and
`GUL_E2_DOLGORAE_SOURCE` to the published executable/archive and exact exported
tag source. Both release artifact hashes must match. Set
`DOLGORAE_TEST_CODEX_BIN` to the installed Codex 0.158.0 executable used only for
version/schema inspection. Provider protocol behavior uses the matching
upstream native fake in an isolated HOME/workspace; Chrome uses its own profile
and the fixture certificate pin. The driver injects no provider or host assembly.

`go test ./test/provider -run TestPublishedAuthenticatedSessionCreation -count=1`
with the same environment verifies protected creation and stable retries,
threadless first WRITE without Acquire, subsequent explicit READ/WRITE on the
same Thread and writer generation, exact native dispatch counts, paged original
history with preserved CRLF and distinct IDs for separate same-text requests,
guarded input refusals, explicit quiescent Release, lost allocation
receipt recovery and owned close settlement with unrelated-session retention.
Declared UNKNOWN/UNVERIFIED remains visible
throughout; READ may retain workspaceWrite authority. The browser campaign adds
Interaction, private image/effort, busy Primary interruption, public result/artifact,
restart and settlement checks. Primary interruption requires consent, targets the
fresh active Turn and retains the whole session; lost receipt and restart checks
verify that neither the tokenless request nor the retained draft is replayed. It records paged prompt originals before Specialist publication, then
reads the large public result. Gul requests root close with the Specialist still
resident; typed UNVERIFIED background requires explicit interrupt consent and
the provider Broker owns settlement. Independent fresh aggregate, Controller,
capability, unknown-outcome and recovery guards remain blocking. The host restarts after
confirmed close to rediscover the same public result identity and reread its
complete digest/length-verified artifact, alongside retained history without
mutation replay. This
sequence does not qualify submitting after restart while background execution
remains unverified.
These opt-in checks supplement `make test` and do not qualify live Codex
or devices. Agent scratch uses the mounted writable RootKernel volume when
available, otherwise the system temporary directory.

## E15-T4 read slice

`go test -race ./internal/provider ./internal/engine ./internal/storage ./internal/delivery/api ./internal/controller ./internal/host ./internal/composition ./internal/delivery/web`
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

Run `python3 -B frontend/browser/verify-settings.py` for the bounded Settings
campaign alone. It builds the mounted product fixture in a unique physical
`/tmp` directory and opens local HTTPS with an ephemeral certificate. It installs
nothing and changes no trust, Serve or provider state. The checks cover S1,
four-tap remote Workspace addition, completed-edit history, original-key recovery
while setup is incomplete, logout failure/retry, CAS draft preservation and
explicit discard, and narrow/wide layout. Auth, provider and native callbacks
are typed fixtures; real Go route/provisioning checks remain separate. The
runner closes its browser/server and removes only its own disposable artifacts.

Run `python3 -B frontend/browser/verify-session-management.py` for the T10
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
  runs generated v2 Connect traffic over an isolated Unix socket. It checks
  protocol/server/context admission, carrier revalidation after capacity,
  cancellation, no automatic mutation retry and v2 workspace routing when a
  legacy lifecycle port is also present. It starts no Dolgorae executable.
- `bun test frontend/src/read.test.tsx frontend/src/read-write.test.tsx frontend/src/read-recovery.test.tsx frontend/src/ime-submit.test.ts`
  covers delayed save/acceptance, retained local edits, explicit conflict
  resolution, attachment metadata and unsupported recovery values.
- `python3 -B frontend/browser/verify-write.py` reuses the offline read fixture at
  390x844 and 1440x900. It checks zero-session workspace selection, two creation
  modes, stored-revision Submit, A/B late acceptance, conditional clear and
  creation recovery without auto-send. It also checks lost responses, creation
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
  passed for the assembled core candidate. Later affected changes receive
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

Keep deterministic fault/24-hour soak through actual Gul, actual Dolgorae and
pinned native Codex with scripted loopback Responses, actual-account behavior,
and iPhone/iPad/desktop usability as separate evidence. All remain required in
their assigned scope. A full 24-hour paid-model run is unnecessary. E16-T6 stays
isolated; production cutover follows E16-T16, Epic closeout and Gate D under separate
approval.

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
