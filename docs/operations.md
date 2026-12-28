# Gul host operations

## Current Dolgorae v2 Operations Baseline (v0.1.0)

Gul v0.1.0 connects to the Dolgorae v2 daemon over its local Unix domain
socket (default `~/.dolgorae/run/dolgorae.sock`). Gul checks the socket owner
and peer UID before using HTTP/1.1 with JSON, SSE for events and binary
artifact bodies. The browser and desktop shell connect to Gul's authenticated
HTTPS/ConnectRPC host. Gul stores its own state in SQLite schema v24.

With both Dolgorae switches enabled, Gul can start `dolgorae serve` detached
when absent. Stopping or restarting Gul leaves the daemon and its active Turns
running. Markdown Roles are read from
`~/.dolgorae/roles/` and `<workspace>/.dolgorae/roles/` and are available in the
`Role` tab.

The Controller, gRPC gateway and provisioning-capture procedures below
document the historical `legacy/v0.1-h4` baseline.

## Register cockpit tools

Open **설정 → 도구 등록 및 상태** in the Mac app. Choose a tool, enter its
absolute socket, root, or executable path, and set its identity pin. Select
Workspace attachments to limit the scope, or leave the selection empty for
global scope. Haepari and Gaebokchi use global scope. The remote exposure
toggle publishes only the tool name and status through Tailnet.

Gul saves one registration per tool in its private `config.json`. If another
Settings change takes the revision first, the editor keeps the draft and lets
you inspect the stored registration before saving again. Browsers can read
tool status and continue to save user defaults.

For registered tools, Gul checks the selected path's metadata. A usable path
shows **등록됨 · 호환성 확인 전** until a contract reader supplies an observation.
Dolgorae has a built-in row. The Mac app shows the active Manager's socket and
v2 probe status alongside Gul's pinned consumer OpenAPI digest. The remote
registry omits Dolgorae while it is disabled.

### Register Haepari for Resources

In Mac Settings (**설정 → 도구 등록 및 상태**), register the system-installed
Haepari read-only in global scope (D14, D52): enter the explicit absolute
state root directory (for example, the physical path of `~/.haepari` when
registering the system installation), set the `protocol-range` pin (`min: 1`,
open-ended or bounded to `[1, 2)`), and enter the controller's persisted
`installation_id`. Gul resolves the state root with `EvalSymlinks`, persists
the physical path, and requires `<root>/control.sock` to fit within macOS's
103-byte Unix socket limit both at save and at connect.

Look up `installation_id` directly from the running Haepari controller rather
than computing it from the directory path: read `data.installation_id` with
`HAEPARI_HOME="$registered_root" haepari locks list --json`, or read
`instance_id` from `GET /aquarium/v1/describe` (or `data.installation_id` from
`GET /v1/hello`) over `<root>/control.sock`. Haepari creates `installation_id`
once on first start (`local-<16 hex>` derived from the initial root path) and
persists it across restarts and relocations; after a relocation it no longer
equals the hash of the current path, so never recompute it from the path.
Wiping and recreating a store at the same path reuses the same
`installation_id` (distinguished at runtime only by an epoch change triggering
full resynchronization). Always pair the pinned `installation_id` with the
explicit state root, and use Haepari's relocation procedure rather than
copying a root directory manually.

Gul connects strictly read-only over `<root>/control.sock` and never starts,
stops, upgrades, or restarts Haepari. Upgrading or restarting the system
Haepari controller stays outside both Haepari `EPIC-011` and Gul (D33) under
separate Master authorization. All `E26` and `E27` runs — including manual
verification — use isolated temporary Haepari installations exclusively and
never connect to, query, or mutate the system Haepari installation.

### Register Sorage for Handoffs and Memos

In Mac Settings (**설정 → 도구 등록 및 상태**), register Sorage by its explicit
absolute state root (`<SORAGE_HOME>`, for example the physical path of
`~/.sorage`) and the pinned official `sorage v0.2.0` (`070db9e4`, `E36-T1`)
OpenAPI 3.1 contract digest
(`sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a`,
manifest `sha256:38292a68da635cafb1afef1d2f94f41726ad598b9e4962012638ac7abc59dae4`,
`71` ops, `39` `remote: true`, `74` static error codes; pre-filled by Mac Settings).
Gul resolves the root with `EvalSymlinks`, persists
the physical path, and requires `<physical>/run/daemon.sock` to fit within
macOS's 103-byte Unix socket limit both at save (`SaveTool`) and at connect. If
your chosen root exceeds that limit, register a shorter physical `SORAGE_HOME`
path.

Gul connects strictly over `<physical>/run/daemon.sock` (bearer-free same-UID
`client` context, verifying `0700` on `<physical>/run`, `0600` on `daemon.sock`,
Darwin `LOCAL_PEERCRED`, and `daemon.json` `installationId == describe.instance_id`),
reads zero bearer token files, and never opens `<SORAGE_HOME>/state/api-token`.
Pre-EPIC-026 `sorage v0.1.6` daemons (which lack `run/daemon.sock`,
`daemon.json` `socketPath`, and `/aquarium/v1/describe`) fail closed as
`unavailable` with zero loopback or CLI fallback. Existing Gate K6 (`EPIC-026`,
`sha256:3e2aa9ae...`), Gate K7 (`EPIC-028`, `sha256:5db6253e...`), or Gate K9
(`EPIC-027`, `sha256:1ff2e45e...`) Sorage registrations report `incompatible`
until the operator runs a post-`E36` Gul candidate/release build (pre-repin
`E32-T3` `v0.1.1` remains pinned to `EPIC-028` and predates the WebKit
`/cockpit/library` `Referrer-Policy: no-referrer` transport fix) and updates the
saved digest in Mac Settings (**설정 → 도구 등록 및 상태**) to the official
`sorage v0.2.0` digest
(`sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a`) after
upgrading Sorage. Gul never starts or stops the
Sorage daemon (D33); start or restart Sorage outside Gul, and Gul reconnects
automatically when `run/daemon.json` and `run/daemon.sock` are live. All
automated E29/E31/E33/E36 runs use isolated temporary `SORAGE_HOME` directories
under `/private/tmp` and never touch `~/.sorage`.

### Register Sanho for Docs sync

Register the absolute Sanho executable and the lower-bound version pin
(`>= v0.2.10`). Mac Settings defaults to target flag `-C` and probe arguments
`version --contract --json` for Sanho EPIC-004 (`v0.2.11+`) builds. When a
binary returns `invalid_arguments` for `--contract`, Gul falls back to
`version --json` and runs explicit-only reads in `cwd` mode (`v0.2.10`
fallback). Prerelease/dev builds and malformed contract responses are marked
`incompatible`. Background polling (`Watch`) opens only when the contract
advertises `observation_reads_hardened: true`.

Declare `PATH` with Git 2.38 or later, `HOME` or an absolute `SANHO_HOME`, and
`GIT_OPTIONAL_LOCKS=0`. Gul resolves any declared home selectors to absolute
paths and discards empty and relative entries from `PATH`. The probe and reads
use the same resolved environment. Some Sanho reads also require Git support
for `--no-lazy-fetch` and `show-ref --exists`, so the version floor alone does
not qualify a worktree.

Register worktrees whose Git configuration you trust. Authenticated requests
run within the registered scope at the verified worktree root (`-C <root>` from
neutral `/` on contract builds, or `cwd: <root>` on `v0.2.10` fallback). On the
`v0.2.10` fallback profile, Sanho `status` can still invoke Git clean or
process filters and fsmonitor configured for that checkout; `GIT_OPTIONAL_LOCKS=0`
suppresses optional index refreshes, and Git still applies the checkout's
configuration. Hardened `v0.2.11+` builds (`observation_reads_hardened: true`)
isolate observation reads so Gul can poll `status` safely.

### Register Gaebokchi for Usage

In Mac Settings, enter the absolute executable path and use the default
`schema-range` pin (`min: 1`, matching `gaebokchi.usage-snapshot/v1`; an exact
version pin is also accepted when the binary publishes the EPIC-016 contract).
The probe arguments are fixed (`version --json`) and require `read_schemas[]`
(`class: "read_with_effect"`, `effects: ["provider-network"]`, `target: "none"`)
plus static `errors[]` covering exits `1`, `2`, `130`, and `143`; pre-EPIC-016
`v0.1.1` builds fail closed as `incompatible`. Declare `HOME`, `PATH` and
`TMPDIR`. For GUI-launched Gul, include absolute provider CLI directories in
the declared `PATH`. Add proxy and login-session variables only if the provider
requires them. Gul passes only the declared variables to Gaebokchi.

The runner deadline defaults to 60,000 ms. Estimate it with
`ceil(N/3) × (T + 2 s)`, where `N` is the number of configured targets and
`T` is Gaebokchi's per-target budget. Six targets at the 20-second default
need an estimated 44 seconds. Sixty seconds leaves margin for that setup.
Adjust the registered value in Mac Settings for larger or slower setups.
Gul uses it as the query deadline and then gives the process at least
three seconds to finish after SIGTERM.

## Register the Haeryong K2 profile

In Mac desktop Settings, register the profile name and physical profile
directory containing `cockpit/api.sock`. The Gate K8 schema pin is
`sha256:7ed7e3a166e51951c48f0f2fc1baad0cf1d136a6343cb3525cfdf14df13cd573`.
The full physical socket path must fit in 103 bytes. An old E20 pin
shows as incompatible. Saving the K2 pin and restarting the producer, when
needed, are owner actions. Gul checks the running socket independently of
Dolgorae.

Use the Haeryong owner's CLI (`config` / `shell_origins`) to register the
shell origins for the chosen profile: `http://127.0.0.1:17425` (`local`) for
Gul.app, `http://127.0.0.1:17426` (`local`) for Gul-dev, and the configured
Tailnet `https://` origin (`remote`) for Tailnet viewers. Under I6 v2 (Gate K10
Branch B), Haeryong serves renderer bytes only on its local listener and Gul
proxies `/r/{token}/...`, `/rd/{token}/...`, and `/__haeryong/loader.js` on the
same HTTPS Tailnet port and `http://127.0.0.1:17425` shell origin without
extra renderer Tailscale Serve mappings. The **Allow remote Haeryong AI**
setting is off by default and gates remote `post-drafts-id-retry`.

During startup Gul removes the retired `haeryong_owner_pairing` config key.
For R3-15, authenticate as the Haeryong owner in the original profile, list
the retained device sessions with `GET /api/v1/sessions` and identify the
old Gul pairing. Revoke only that session with `DELETE /api/v1/sessions/{id}`.
List sessions again to confirm revocation and that other devices are still
active. Handle the retired credential file through the owner's existing
secret management procedure.

### Library lifecycle, configuration, and native files

Choose the lifecycle action in Reader or the trash list. Review the impact
returned by Haeryong and confirm the displayed plan. Inline Note deletion
has its own confirmation. A Gul password check grants five minutes of
step-up to that session, so later confirmations can reuse the grant. If a
revision or plan expires, refresh and preview it again. Use the result check
when a confirmed request loses its response.

When permanent deletion removes a document during Haeryong's GC protection
period, Gul refreshes Trash and shows that cleanup of the remaining file data
will resume when the protection period ends.

Open Haeryong settings in Gul.app to edit the retention fields. Select
`변경 영향 보기`, verify the producer impact, and apply the plan. The
settings view reloads with the producer's new revision.

Gul.app can offer the folder and save pickers when it owns the core.
Attaching a window to a headless core can leave the pickers unavailable.
To import, pick a project and title before selecting a folder. A selection
with empty directories needs adjustment before upload. Cancel an intake
before publication to abandon the upload. Once accepted, cancellation
requests go to the original Haeryong job. To save a file from the separate
viewer, close it and return to the HTTPS Reader. Use another name if the
destination exists. Tailnet readers continue to use attachment downloads.

### Single-gateway Tailnet and Branch B Desktop rendering

Configure only the main Gul Tailnet HTTPS Serve target in Tailscale; do not
add per-version `network.renderer_mappings` or secondary HTTPS renderer ports.
Register both `http://127.0.0.1:17425` (`scope: "local"`) and the Tailnet
HTTPS origin (`scope: "remote"`) in Haeryong's `shell_origins` registry with
`reader_route_template` set to `/cockpit/library/route/{document_id}/{version_id}`
(or `/cockpit/library/route/w/<workspace>/{document_id}/{version_id}` for
single-workspace registrations). In a multi-workspace installation, a raw
unscoped return prompts for workspace selection, and Gul sends the dynamic
scoped logical URL when the sandboxed renderer connects over
`LibraryViewerChannel` v3.

Gul keeps active renderer token hashes and leases in memory. After a Gul
restart, reload the Library viewer and open the version or draft again. An
unresolved Open enters bounded lease reconciliation (`lostOpenLeaseMs`) without
synthesizing a sessionless `Close`. Sign out to end the principal before
reopening if needed.

## Dolgorae runtime controls

Open **설정 → Mac 호스트** in the Mac app. **Dolgorae 사용** controls session
access and provider probing. **Dolgorae 자동 시작** controls executable discovery
and startup when the verified local socket is absent or refuses connections.
Both switches default to on and take effect when saved. Turn off only automatic
startup to connect to a daemon you start separately. An explicit socket with no
executable is also connect-only. Disabling Dolgorae leaves any existing daemon
running and displays **Dolgorae가 비활성화되어 있습니다.** on session routes.
Workspace browsing, files and changes remain available.

## Browser notifications and offline use

On a supported HTTPS browser, open Settings and allow notifications. Enable them
in a second direct tap, then select one of your sessions for a test notification.
The test requests a generic session update; its queued result does not establish
vendor delivery, task completion or approval. On iOS, add Gul to the Home Screen
and open that app before allowing notifications. Wails hides these controls.
A denied permission must be changed in the browser's own settings.

A browser whose Push endpoint is outside the server allowlist receives an
unsupported-service message. Turn off its remaining subscription and use a
supported browser. Status refresh rereads browser permission, subscription and
server registration; a failed worker activation produces retry guidance.

Turn notifications off in Gul to remove the current server registration before
removing the browser subscription. After a 410 vendor response, refresh the
notification status, turn off the remaining browser subscription and enable it
again. Signing out revokes the server session and prevents later dispatch for
that registration. Keys and subscription credentials stay in the protected Gul
SQLite directory; the browser receives only its opaque registration ID and the
public VAPID key. Back up that private directory as account-sensitive data.

Notifications contain only a version, a closed update kind and an opaque Gul
session ID. Open one to fetch the current authenticated session; the notification
cannot answer an approval. Current visible-session leases suppress dispatch.
A failed or interrupted vendor request is not automatically retried.
Deduplication is scoped to the exact Controller binding. A fresh adoption may
notify a still-pending card again after its dependent reads complete.

VAPID includes RFC 8292's `sub` claim, derived from the configured HTTPS
tailnet URL when present and defaulting to `https://gul.local` otherwise; no
operator email or external address is invented. Real vendor JWT policy,
including Apple Push acceptance and OS notification display, remains unverified
until those routes are actually exercised; fixture results do not establish
vendor acceptance or OS display.

When a mounted page loses its connection, Gul keeps its current display and
input and shows an offline banner. A cold offline navigation shows a fixed
script-free page. Reconnect rechecks the host and never resends a Submit.
Unsaved input lives only in the open page; explicitly save a draft before
reloading. Gul stores no user content in service-worker caches or browser stores.

## Build an isolated app package

Run `make app` from the checkout. The command creates a new private directory
under `/tmp` and prints the app and package-manifest paths. To retain it at a
chosen new path, use `make app APP_OUTPUT=/absolute/existing-parent/new-output`.
The output must not already exist. A build failure removes only the output
created by that invocation. An interrupted invocation may retain a partial
output for inspection; an output without a package manifest is incomplete.

The package contains the release-tagged Gul desktop executable and its bundle
metadata. Packaging stamps the diagnostic Gul version from the same product
version used by Info.plist and the package manifest. An unstamped source build
retains its Go module version or reports unknown. Dolgorae remains external. The manifest distinguishes a dirty working
candidate from committed source and records file hashes. Building the package
does not install it, change a running Gul instance or qualify a provider pair.
Keep the identified package for the owning rehearsal; remove it after its last
consumer has finished.

Use `make app APP_CHANNEL=candidate` for the isolated Codex169 app.
Open `Gul Candidate.app` normally. Its
bundle identifier is `xyz.rootkernel.gul.candidate.h3`, its data and log name is
`Gul-candidate-h3`, and its loopback port is 17431. Its private
Dolgorae HOME is `~/.gul-candidate-h3`, outside Gul data and backups.
The short root keeps the private Unix socket within the macOS path limit.
An explicit provider HOME must be protected and disjoint from Gul data.
The candidate opens the setup wizard before an executable has been selected.
Choose the approved Dolgorae image in the native picker and restart. Gul saves
the selection and checks the image and public contract. The candidate refuses
production data and ports, Tailnet
configuration, and launchd/diagnose delivery. Ordinary `make app`
keeps published-provider admission and the production identity.

The default `dolgorae-gul-e16-h3-3d3355e8481e` selection pins the immutable
EPIC-024 / TASK-098 H3 release candidate (binary SHA-256 `3d3355e8481e08c014409b7369d0e730f885a1ee75abd96efa7e0f7e1fefd017`,
archive SHA-256 `025e4756aea0fdfcb5378afbfefaaa9daeab81a37cacdbc2fe6c1138b1bcbc7d`,
commit `4d69005fee698e96d2f5a879189d8f359ed24f2f`, superseding
`dolgorae-gul-e16-h3-8fb6a3578ae3` and intermediate `819dd50c9e78` with Codex
`>=0.172.0` creation policy, Profile `COMPATIBLE` registration, `TASK-095`
unclassified `config.toml` digest-only isolation, and `TASK-096` quiescent
rollover/migration)
and checks the public v2 descriptor. The candidate package also retains the
earlier explicit selectors `dolgorae-gul-e16-h3-8fb6a3578ae3`,
`dolgorae-gul-e16-startup-cb10d05f4e1b`,
`dolgorae-startup-ownership-177a42b3b695`, and
`dolgorae-startup-ancestry-profile-v4-c87bb616bdd4`.
Supply the matching absolute Dolgorae executable, a private data directory,
a separate short provider HOME and an unused loopback port. Initialize a fresh
Workspace in that provider HOME before starting Gul. The selector refuses the
existing candidate roots, which retain earlier candidate state.

Local setup requires a visible revalidated Workspace and an unchanged, validated
writable host capture. It does not require a remote connection URL. Tailnet,
authorization, TLS and background Serve proof remain separate requirements for
remote access. Saving an unapplied host change still requires restart before
setup can finish.

For explicitly authorized isolated provider qualification, the release
executable's `serve` command accepts `--development-provider-candidate` with
the fixed H3 selector, `dolgorae-codex169-28b7f743`,
`dolgorae-gul-e16-close-be172e77f689`, `dolgorae-gul-e16-startup-cb10d05f4e1b`, `dolgorae-gul-e16-h3-8fb6a3578ae3`, or `dolgorae-gul-e16-h3-3d3355e8481e`. Supply the matching absolute
`--dolgorae-executable`, a private `--provider-home`, a private data directory,
and an isolated port. Leave the Tailnet host empty. Gul checks these settings
before and after loading saved state and protects
the actual OS account's production directory even with a substituted HOME.
Only `dolgorae-codex169-28b7f743` also accepts explicit desktop ownership for authorized
private qualification. Launch the executable with the same qualification flags
and omit `serve`; `desktop` is not a subcommand. The fixed-H3 and supplemental
selectors still reject desktop ownership. Diagnose and launchd reject every
candidate selector. Supplemental selectors remain unavailable in release builds.
Attaching a window to an existing headless owner does not add native pickers or
transfer shutdown authority. A desktop-owned run supplies its own native folder
and file pickers. Both modes retain the local setup requirements above.
Historical refusals caused by a missing connection URL remain failed attempts;
they do not describe the amended local completion rule.
This opt-in path does not change default published-provider admission or
authorize production use. The Codex169 checkpoint is
`28b7f74377c31b0655468e08d238eeffb9d6dfee`, with producer binary SHA-256
`416e579b5ecbcaf51573a45a87b8a52d854ee1de47990f097356c1a3c3a20f6b`.
Its producer tests do not qualify Gul or replace formal H3.
Prepared native inputs do not substitute for a fresh managed UI check.

Keep the qualified Profile server for every Role referenced by the selected
Policy running through capture import and new Session creation, even when that
Role is disabled. Provisioning validation observes those servers and cannot
start or repair them. Starting only the Primary is insufficient: a missing Role
server can return `COMPATIBILITY_REJECTED` with `profile_observation` and
`profile_server_unavailable` in the public CLI diagnostic. Inspect that diagnostic
and the selected Policy's Profile requirements before changing capture bytes or
requesting a replacement provider. In a private qualification fixture, start only
the Profiles declared by its approved packet with their confirmed keys. After
all original Sessions are closed, stop those exact private Profiles and verify
owned-process absence.

## Development isolation and logs

Current source builds without the `release` tag use
`~/Library/Application Support/Gul-dev` and loopback port 17424. They refuse the
production Gul directory, its aliases and descendants, and port 17423 before
opening state for desktop, serve, diagnose or plist rendering. Port 0 and invalid
ports are refused too. Explicit scratch directories and isolated ports remain
available. These guards apply to newly built binaries; the preserved legacy app
is unchanged. `go build -tags release ./cmd/gul` selects the production defaults;
building it grants no installation, provider or cutover authority.

The core owner opens `gul.log` under `~/Library/Logs/Gul-dev` for the default
development directory or `~/Library/Logs/Gul` for the default release directory.
An explicit alternate data directory uses its own `logs` subdirectory. The log
directory is 0700; files and the stable writer lock are 0600. Five log files,
including the active file, each stay within 10 MiB. Unsafe symlinks, hardlinks,
permissions and oversized existing logs are refused without replacing them.
Only the core owner opens the writer; an attached desktop leaves its log owner
in place. A startup failure records its fixed failure event even if runtime
cleanup fails. The core and log locks remain held until that runtime settles;
successful cleanup and shutdown release the writer lock.

`launchd-plist` renders the build-selected default Application Support directory
and its protected stdout/stderr paths. A development agent uses the separate
`xyz.rootkernel.gul.serve.dev` label and an isolated port; release rendering keeps
the production label. Prepare the selected 0700 log directory and both 0600 log
files before rendering. Arbitrary scratch data roots are supported by desktop,
serve and diagnose, but the plist renderer accepts only the selected default
directory. Rendering creates no owner data and does not load an agent.

Logs use one JSON record per fixed lifecycle event or redacted provider stderr
line, including a final partial line. Each record contains `timestamp`, `event`,
`gul`, `provider`, `runtime_reference` and `correlation_id`. The runtime reference
identifies the local Gul process; a fresh correlation groups one log owner's
lifecycle and stderr records. Neither value grants access or identifies a
Dolgorae Run. References are generated locally, independently of authorization
secrets. Existing files may contain the earlier timestamp-and-event format;
rotation and retention do not change.

Free-form provider text is discarded without buffering it, so tokens,
carrier/socket paths, prompts and answers cannot enter the log. Caller-supplied
metadata is not accepted. This conservative policy omits the provider's message
wording. Settings offers an explicit diagnostic view and copy action.
The legacy v0.1 diagnostic summary reported bounded public versions, cached
compatibility and reachability, checkpoint and Controller health, safe errors,
and certificate/Serve state. It used local facts, preserving unknown values and
excluding paths, identities, capability material and raw errors.
E16-T14/T15 owned live-provider logging qualification for that gateway.

E8-T3 provides a deployment validator and a launchd plist renderer in
`internal/deployment`. They have no installation or Tailscale mutation side
effects. The shared host assembles the authenticated HTTPS listener and checks
its protected local certificate before applying the remote readiness gate.

## Inspect activity and workspace changes

The session's activity groups show only checked public events. A confirmed Turn
ending collapses its group; expand it to inspect the commands, exit status, token
counts and changed paths. Completed, failed and interrupted endings have distinct
labels. Missing or pruned terminal evidence reopens the group as unconfirmed.
The recent activity window can omit earlier events, so an empty list does not
prove that no work occurred. The source label is the last projection observed by
this process, separate from connectivity and freshness. A basic (MINIMAL) stream
has no command or usage detail; a new process starts with source unconfirmed.

Open Changes, then select a path to compare current HEAD and Working. Counts and
word highlights appear only for complete text previews. Wide browser views show
both sides; narrower views show a unified diff. Unavailable, binary and truncated
files keep a preview and an explanation instead of complete diff counts.
Expand revision previews to inspect rendered Markdown or switch between HEAD
and Working on a narrow screen. A coarse-comparison notice explains nonminimal
counts; no text difference does not establish byte-identical originals.
The path list comes from recent activity, not a complete Git-status scan or an
immutable snapshot of the Turn. Working files may change while work continues.

Open Files to browse the verified Workspace without editing it. The explorer
hides `.git` and refuses provider-private contents and unsafe aliases. Preview
supports source text, Markdown and checked images. A single file-status badge
summarizes the selected path; Git failure leaves ordinary file browsing available.

Do not create hard links into or out of `.dolgorae`, including an alias placed in
an otherwise allowed Workspace. FileService rejects resolved provider-private
paths and unsafe symlinks, but it cannot portably identify every other name for
an inode reached through a hard link. Keep provider-private files out of shared
or previewable trees. This is an accepted v0.1 residual boundary; a normal-looking
path does not prove the contents are public.

## Interaction and lifecycle operations

E16-T2 is Completed (and integrated with subsequent E16-T3..T16 and Profile 2
updates). The shared browser/shell interface presents
typed interaction cards and explicit Stop/Close confirmation. Ordinary errors,
unknown outcomes and external operator action have separate Korean messages.
An external-action state names local provider/Controller repair and offers no
in-product recovery mutation. Live installed-host, real-account and whole-Epic
qualification retain their separate boundaries.

All Close intents require confirmation. Active work and unverified background
execution additionally require unchecked-by-default interruption consent.
Close is one whole-session request; polling never sends another Close to advance
settlement. RecoverRun and ReconcileRun are explicit named actions. A lost Stop,
Close or recovery response remains uncertain until current authoritative reads
settle the captured request or Turn. A Stop acknowledgement means requested.
A matching answer receipt confirms acceptance, separately from Turn or Run
completion. It shows neutral acknowledgement when the decision is unavailable;
it does not claim approval, denial or action by another screen. Fixed H3 keeps
the receipt's current outcome unknown until the Turn ends. Later Interactions
may proceed after fresh authority checks; the accepted answer cannot be replayed
or reentered. Proven pre-dispatch input errors allow correction; transport and
persistence uncertainty keep the original request locked.
A later Turn gets a new explicit
request identity; a rejected Close can be followed by a separate confirmed
intent. An unresolved intent keeps its original identity.

Interaction answers are never written to SQLite, replay files, logs or browser
storage. Ordinary exact values are eligible for retry for five minutes, with
a capacity of 64 attempts. Expired entries are cleared on the next cache access;
engine shutdown clears all retained entries. Only a checked original-key absence or
retry-permitted refusal plus a current supported card permits explicit retry.
After restart or eviction, use original-key lookup; ordinary values cannot be
reconstructed. Protected values lose their owned references after transmission or failure and
are not retained for retry. A still-current pending protected request can offer
explicit value reentry under the same original key after authoritative lookup.

Migration 16 preserves applied migrations 1..15. Its sidecars contain only
authority/key/outcome metadata and meaningful close-progress observations.
Operator-state and Close observation never download history or original
artifacts. History has its own bounded worker and explicit read budget.
An aggregate Close never retires an unresolved Submit or removes material held
by it. A confirmed closed session performs no background or action-card reads.
Explicit authorized cache-miss/degraded conversation and original-artifact reads
remain available while their provider source exists.

Advancing settlement does not immediately require attention. Ten minutes with
the same phase, counters and owner action does; heartbeat and revision changes
alone do not reset this threshold. The stalled session releases its live stream.
Finite unary Run and pending-Interaction reads continue within ten seconds;
failed reads preserve unavailable/unknown state. New ordinary work remains
blocked throughout closure, including when counters are zero.

## Settings and first run

Open the Mac app without launch flags for normal first-run setup. Set the
password and sign in. Add a visible Workspace or register and enable another
cockpit tool, then choose **초기 설정 마치기**. Apply any pending host changes
by restarting Gul before completing setup. Dolgorae defaults and Markdown
Roles can be configured when you plan to use sessions. Use session navigation
to inspect existing work while setup is incomplete and Dolgorae is enabled.
Completed first-run history stays complete after ordinary edits. Saved settings
and Workspace attachments survive a restart.

Settings stores `config.json` under the selected data root, mode 0600 in a
canonical owner-only 0700 directory. Updates carry an expected revision. A
conflict preserves the browser's edits. The explicit discard-and-reload button
replaces them with current saved values; edit again before saving. Current flags are imported only when creating the file. Later explicit
flags override effective values for that process; Settings distinguishes saved
and effective values and names the overrides. Diagnose and plist rendering do
not create the config. Generated launchd arguments include only the host flags
actually supplied, so saved values remain effective after later restarts.

Only a verified native attachment carries the additional in-memory desktop
credential. A regular browser session, including one on this Mac, cannot edit
provider paths, roots, Role/policy setup or native selections by forging headers.
Remote views show defaults and Workspace metadata without native absolute paths.
A headless host has no native dialog; an attached window does not add one to
that owner. Use its approved roots, or arrange the normal authorized shutdown
and reopen the owner in desktop mode when native selection is needed.

A native folder selection authorizes that safe root for later remote browsing.
The remote browser sends only a root ID and relative path. With one approved
root, the common child-folder path takes five taps from desktop or tablet
navigation (Settings, Workspaces tab, Workspace add, open the child, register), or six taps on
mobile viewports (More, Settings, Workspaces tab, Workspace add, open the child, register).
Deeper or multiple-root selections can need more steps. Renaming and hiding are local presentation changes. Explicit
removal never deletes the original directory and refuses live or unresolved work.

Historical `legacy/v0.1-h4` setup follows. For shipped v2, choose a Markdown Role from the public catalog in New Session.

Choose a creation-eligible Profile before importing a capture when several
Profiles are available. New creation requires Codex >=0.172.0 (raised from 0.169.0 on 2026-11-25), Compatible or
Unverified status, no Profile blockers and the dedicated lane. Settings and
New Session display an Unverified runtime explicitly. A newer version is not
blocked solely because it lacks a per-version registration. Missing, malformed,
incompatible or unavailable versions remain blocked; an empty eligible catalog
requires host setup. Use the actual advertised model/effort, not a fixture default.
Creation refreshes that selected Profile and validates the exact prepared
capture before allocating a Controller. Existing accepted requests and sessions
retain their original bindings for lookup, recovery, release and Close.

The host prerequisite is the producer's admitted modern Role/policy/Profile setup and its exact `gul.v2.provisioning-inputs/v1` capture
for the chosen Workspace, modes, model and effort. The schema below describes
that input. Gul's native picker imports and validates the prepared file; it
does not author missing digests, convert legacy JSON Roles, run a provider CLI
fallback or install provider configuration implicitly. Supply both requested
modes when both will be used. A new default cannot change an existing pending
creation or its original-key recovery.

Executable, port and tailnet changes apply after closing and reopening the
owner. Safe root/default selection changes do not replace a live provider or
Controller. Copy the Mac's DNS name from Tailscale into the native Settings page
when no address is configured. A bare name uses HTTPS port 443; an explicit
supported port is retained. Invalid endpoint values are refused before saving.
A saved address pending restart is identified separately. The displayed HTTPS
URL and local QR contain only
that address. They do not alter Serve/trust or establish reachability. Use
Settings sign-out to revoke the browser session. If revocation cannot be
confirmed, use the login page's sign-out retry action.

## Session management and Controller adoption

Historical `legacy/v0.1-h4` procedure.

Open a Direct Session's session-management panel to rename it. The name is Gul
metadata and does not rename a provider Run. The creation choice remains visible
when observed access or writer ownership changes. Stale observations cannot
confirm current write access or autonomous execution.

On the Mac, select a prepared Controller file through the native action when a
qualified public-v2 connection is available. The
file must already be inside this Gul installation's private carrier directory
under the configured provider home. Gul does not import or copy an arbitrary
file from a browser path. Selection requires the separate native desktop
credential as well as the signed-in session and CSRF protection. Local validation
checks account, installation, exact file identity, regular-file ownership and
0600/0700 modes before side-effect-free provider verification. External reset or
provisioning remains an operator responsibility outside Gul.

Binding replacement drains old observation workers and fences mutations. Old
credential references and uncertain operations remain bound to their original
identity. The replacement becomes usable after fresh Run/recovery/configuration,
Profile, Writer, Interaction summaries/details and timeline reads. A failed
refresh remains blocked and survives a restart; selecting the same file again
rechecks it. Restarted observation can complete the same durable refresh after
the provider reads succeed. Adoption does not settle, retarget or resend an old
uncertain operation. A refusal before replacement resumes the unchanged binding
once its old workers have stopped. After replacement, failed dependent reads
keep the durable refresh fence. Unknown requests from an older Controller show
that their original authority is unavailable; use the external management
procedure on this Mac to inspect that authority and request state. Gul preserves
the records and hides recovery controls that the new Controller cannot use.

### Lost Controller or Gul database

A missing, replaced or unsafe carrier blocks its original Session's provider
operations. Preserve the Gul database, accepted receipts, unresolved operations
and provider namespace. A lost database beside retained carrier directories is
also a blocker: restore the verified Gul data first. Do not delete the carrier
tree, create another installation or create a replacement Session to hide the
loss. Gul has no in-product Controller reset.

An authorized operator can prepare and reset a Controller in a local terminal,
using the exact qualified Dolgorae executable and its existing Operator file.
The following command shape is checked against the approved successor's Machine
CLI. It is guidance, not permission to reset a live Run. Resolve the original
Run, Workspace, account subject, installation and policy before execution;
never substitute a fresh identity for an unknown one. Select a new leaf inside
that installation's protected carrier directory; existing output is refused.
Keep the directory mode 0700 and the resulting file mode 0600.

```sh
"$DOLGORAE" controller credential create \
  --kind interactive-client --instance-id "$INSTALLATION_ID" \
  --subject-id "$SUBJECT_ID" --orchestration-policy "$POLICY" \
  --output "$NEW_CARRIER"
"$DOLGORAE" run controller reset "$RUN_ID" \
  --workspace "$WORKSPACE" --operator-file "$OPERATOR_FILE" \
  --new-controller-file "$NEW_CARRIER" --confirm "$RUN_ID"
```

Use the same provider HOME as the original Run. Check the complete public
response before proceeding. Busy work, pending interactions, unresolved writer
authority or an unverifiable worker generation can refuse reset; preserve the
blocker and follow that producer version's recovery procedure. Never print or
paste carrier contents, supply capability bytes in arguments, initialize a new
Operator to bypass a lost one, or make the file available through FileService.

After a confirmed external reset, open the original Session in the native Mac
owner and select that prepared file for verified adoption. Local checks and
side-effect-free `VerifyController` must succeed before replacement; the
dependent refresh must complete before the new binding is usable. Headless
attachment has no native picker. An authorized owner shutdown and reopen in
desktop mode is needed for this UI procedure. Old uncertain operations retain
their original Controller and cannot be retargeted by adoption. A failure stays
blocked; repeated selection never grants permission to repeat reset or resend
an unknown operation. Fixture dry runs cannot establish a live external reset
and native adoption result.

### Writer release

Writer release is offered only for the current owned, quiescent modern writer
with no unresolved operation or cleanup/recovery blocker. Confirmation reserves
one local attempt before the tokenless RPC. A lost response stays unknown and
prevents another release. Other actions remain available when their own fresh
provider observations, revisions and retained-operation guards permit them.
Use result checking to observe current ownership; Gul never automatically retries
or looks up this RPC as a keyed operation. A newer Writer revision with this
Run's authority NONE can establish current release, even without a generation
increase. Same-Run reacquisition, RELEASING and BLOCKED_UNKNOWN remain unresolved.
Current-state observation does not prove that the original RPC succeeded.

Production public-v2 admission requires the exact published v0.1.4 executable
hash and release-bound contract identity, plus instance-scoped required methods,
features and compatible bounds. The current published dependency ledger remains
v0.1.3 and cannot qualify public v2. A different v2 executable first fails the
strict v1 executable hash check as incompatible. If runtime capability admission
is reached without a matching released-v2 identity, its refusal is
`release_identity_missing`. Production activation requires the separate matching
released-identity handoff; strict executable hashing remains in force. The explicitly isolated development
H3 and historical released-v1 path retain their existing boundaries.

## Session creation and recovery

The Controller and capture procedures here describe `legacy/v0.1-h4`.

Modern public-v2 creation, original-key recovery (including optional
`RECONCILE_START`), and stored-revision submission are implemented across
E16-T1..T16 and Profile 2 updates. Source and fixture verification do not
qualify an installed host or authorize an account, provider or deployment run.

Managed Settings imports a validated private capture copy referenced by
`config.json`. Until a managed capture or explicit Profile/Role/policy selection
exists, an explicitly host-prepared `<DataRoot>/provisioning-input.json` remains
supported for existing isolated hosts and harnesses. Managed selection never
falls back to that file after its own prerequisites fail.
Its parent must be a canonical, current-user-owned 0700 directory; the file must
be a regular, current-user-owned 0600 file without symlinks. The whole file is
limited to 1 MiB. Its only top-level fields are `schema`, with value
`gul.v2.provisioning-inputs/v1`, and `inputs`, an array of 1..64 exact H1
`ProvisioningInput` messages. Unknown fields, invalid enums or encoding,
missing input and ambiguous matches return setup-required before intent
persistence or provider mutation.

Provide separate admitted snapshots for writable and read-only creation.
Each contains the expected provider workspace ID, its canonical absolute path,
the admitted selection and captured instructions for a dedicated interactive
Run. Gul selects the unique workspace/mode/model/effort match and calls
`ValidateProvisioning`; the returned captured input must equal the selected
snapshot. Omitted model/effort use that unique snapshot's values. Gul does not
rewrite its policy, Role, configuration digest or instructions. Trusted host
code may supply the same selection through the existing host hook; managed
Settings uses the same exact-capture selection and validation boundary.

New Session proposes the most recently used attached and visible Workspace.
If there is no recorded use, it proposes a favorite or the first available
Workspace. If the recency lookup fails, choose a Workspace or use the retry
button. If the Workspace list is unavailable, use the retry button to load it.
Open the collapsed advanced settings to choose an admitted model and effort for
the selected Workspace and mode. The choices must appear in both the host
capture and the current Profile catalog. If the combination you need is missing,
prepare and import the matching capture on the Mac.

Fix an invalid session name or first instruction directly in the form. Gul
checks these fields before sending the request. When the host explicitly
confirms that it rejected creation before dispatch, the form refreshes its
options and lets you edit. If the result is unknown, use the original request's
recovery controls. A recovery action on another creation leaves the pending
form intact.

The browser chooses an authorized workspace and either file-editing or
read-only creation. It submits the saved draft revision, with a fresh browser
attempt identity, rather than a second prompt or attachment payload. A CAS
conflict preserves local edits until explicit reconciliation. The composer
remains editable while an earlier submission is unresolved; overlapping sends
stay blocked for that session. Initial creation may send its saved first draft.
Recovering creation restores that draft and never sends it automatically. If
its saved material is missing or corrupt, Gul still binds a valid accepted Run
and displays a persistent initial-input-unavailable notice. It neither invents
the original text nor replaces a newer draft.

Use the visible result-check action for an unresolved request. Exact replay
first checks the original operation, retains its key and frozen content, and
refreshes only the current Run revision precondition after authoritative
non-acceptance. Active Runs wait without consuming the retry budget. A closed
or incompatible Run releases the lock only with original non-admission proof.
Editing a draft does not settle uncertainty or authorize a new-key resend.
Startup converts interrupted pending attempts to unknown and sends nothing.
Unsupported legacy requests offer a clearly non-authoritative manual review.
Recording that review changes only local bookkeeping and preserves the original
identity; it neither proves acceptance nor dispatches or retries the old request.
After review, a separate new task may be saved and explicitly submitted through
normal admission. Modern unknown requests cannot use this dismissal path.
When migration identifies the owning Session of an old unknown Submit, only
that Session stays fenced for manual review; independent Sessions can proceed.
The original provider uncertainty remains unchanged. Requests without a verified
Session mapping continue to block conservatively.
A definitive refusal permits exact replay only when the provider explicitly
allows it, and the one-retry budget survives restart. Recovery-required results
show the named safe action without offering replay or dismissal. Writer-busy
results may show bounded holder Run and Profile identifiers; private paths and
raw diagnostics are never used as display text.

Replay and initial-draft files use private 0700 directories and exclusive 0600
files. Attempt tables contain logical references and checksums, not prompts,
capabilities or absolute carrier/socket paths. Current drafts and unresolved
attempts both retain their attachments. Reclamation marks unreferenced files
inside the reference transaction and unlinks them after commit.

## Remote readiness

The host reads `tailscale version --daemon --json`, requiring a canonical
version at least 1.102.4, a coherent commit/build identity and identical CLI/daemon
versions. The admitted long identity is `<version>-t<9 commit hex>-g<9 build hex>`;
custom builds without that identity remain unqualified. It then checks
`tailscale status --json` against the selected node DNS name and addresses and
validates `tailscale serve status --json` as a closed ServeConfig.
Startup makes one bounded probe. An owned worker refreshes every 30 seconds;
request handlers use only the cached proof. A transient status-fetch failure may
retain the last good result for less than two minutes. Known invalid version,
node, route or completeness evidence invalidates it immediately and remains
blocked until a fresh successful probe. Output over 1 MiB is unsafe evidence,
including through the process-output copy path. Both monotonic and wall-clock
age must stay below two minutes, including after system sleep. Shutdown cancels
and joins that worker.

Gul must have a root/background exclusive HTTPS endpoint at the exact
`*.ts.net:port`, with one root proxy to
`https+insecure://127.0.0.1:<Gul HTTPS port>` and a verified local certificate.
Gul's port cannot have another host alias or foreground exposure. Other routes
must not forward to Gul's listener or any Unix socket. They also cannot proxy
back to Gul's Serve port using this node's FQDN, short DNS name or verified
Tailscale IPs: a second local Serve hop clears the original
Funnel marker. External HTTPS services on other nodes remain allowed. Unrelated Foreground
routes, including Funnel, are allowed only after complete closed route proof;
malformed, unknown or nested configurations and Services are refused.
Inspection compares configured names and the node addresses in the status snapshot.
It does not resolve arbitrary DNS aliases or inspect another application's
forwarding rules; the snapshot alone cannot prove absence of every indirect route.
Other projects may use Funnel on disjoint ports. Any
`Tailscale-Funnel-Request` header, including an empty value, receives 403 before
cached readiness is considered. Failed remote proof does not disable local use.

`ServeExpectation.Authenticated` and `LocalCertificateVerified` are host proofs.
The inspected [1.102.4 ServeConfig source](https://github.com/tailscale/tailscale/blob/3caf7d9e7dcaba589cfc58beda596929733e4fea/ipn/serve.go)
and [1.104.2 source](https://github.com/tailscale/tailscale/blob/c3430f0d2b8a1d646ad3ae867e3470bac07f1fe0/ipn/serve.go)
include Foreground and Services; the
[1.104.2 status command](https://github.com/tailscale/tailscale/blob/c3430f0d2b8a1d646ad3ae867e3470bac07f1fe0/cmd/tailscale/cli/serve_legacy.go)
serializes the complete config. Closed decoding refuses unknown shapes, but
cannot detect fields omitted by an uninspected future version. Admission has no maximum host version. `NoServiceRoutesVerified` requires
the version gate and both status reads. A `funnel` capability in
`.Self.CapMap` is not enabled exposure; inspect each Serve `AllowFunnel` route.

Actual Serve changes still require the exact operation-time approval. Choose a
port verified absent from both configuration and listeners; never overwrite an
existing project's route or reset node Funnel. Record the prior snapshot and
rollback only Gul's owned entry. Master replaced E16-T4's current Serve/iPhone
campaign with functional verification in this machine's browser. Focused native
checks and the local browser flow have completed; live Serve reachability and
physical-device qualification remain unverified.

These checks inspect configuration snapshots. They do not establish live
reachability, authenticated browser behavior, certificate pinning, or actual
provider compatibility. Local shell access may continue when remote readiness
is blocked.

Migration 17 adds a non-secret authority digest for newly dispatched v2
lifecycle attempts, preserving applied migrations 1..16 and existing outcomes.
A permanent no-effect lifecycle refusal blocks another request in the same
checked context across reload and core restart. After local repair changes the
provider's authoritative state, refresh to evaluate the new context. A browser
reload alone does not clear that refusal, and original-key requests keep their
recorded result.

## User launchd agent

`RenderLaunchdPlist` accepts the current user's verified home, an absolute Gul
binary path, and the exact data directory
`~/Library/Application Support/Gul`. It renders `gul serve --data-directory`
with that path and any selected `--port`, `--tailnet-host`,
`--dolgorae-executable`, repeated `--workspace-root` and the selected `--policy`,
using the `xyz.rootkernel.gul.serve` label. The agent starts at
login, restarts after exit with a 30-second throttle, and uses a `077` umask.
The shared host owns the singleton lock, reports port collisions, and drains on
SIGINT/SIGTERM. After wake or reconnect, refresh the browser to read current
authentication and navigation. Verify the replacement binary before loading the
agent; E16-T14..T16 own live provider wake/recovery qualification. Verify that the agent
can resolve the qualified `tailscale` executable in its own environment. Select
the Dolgorae v2 executable with an absolute `--dolgorae-executable` path,
or verify its lookup in the agent environment; launchd does not inherit an
interactive shell PATH.

Before rendering, create `~/Library/Logs/Gul` as the current user with mode
`0700`. Create `stdout.log` and `stderr.log` inside it as regular, single-link,
current-user-owned files with mode `0600`. The renderer checks those paths and
their parent directories, then returns plist bytes. Installation, loading,
unloading, upgrades, and log rotation belong to the host operation that uses
those bytes; the renderer performs none of them. For an upgrade, unload the
agent so `KeepAlive` cannot restart the old binary, wait for the owner to shut
down gracefully, replace and verify the binary, then load the agent again. This LaunchAgent runs the Gul host. It leaves the
Dolgorae daemon running across Gul upgrades.

## Gul commands

`gul` with no subcommand opens the native desktop, starting the shared core if
needed or attaching to its verified headless owner. Host flags configure only a
new owned core; attaching leaves the existing owner's port and tailnet
configuration in effect. Initial HTTPS loading is
bounded to 30 seconds; a failed load exits with an actionable error. Trusted
`--dolgorae-executable <qualified absolute path>`, repeated
`--workspace-root <approved absolute root>` and repeated `--policy <name>`
select the released provider and its allowed launch inputs for a newly owned
core. These flags also apply to `serve` and `launchd-plist`; they do not
reconfigure an attached owner. For the shipped v2 daemon, select a Role from the public v2 catalog when creating a session. Historical provisioning captures apply to the retired consumer.

`gul serve --data-directory <protected absolute directory> --port 17423` starts
the shared HTTPS host in headless mode. With no `--tailnet-host`, remote origins are absent;
local Gul.app use remains available. Add `--tailnet-host <node.ts.net:443>` only
after preparing the matching Serve configuration. Startup takes one bounded
read-only snapshot and an owned background worker refreshes Serve status every
30 seconds; remote request handlers evaluate only the cached proof (retaining
last-good proof for less than two minutes on transient fetch failures and
invalidating known unsafe proof immediately, as detailed under Remote readiness).
Unknown Hosts are refused. Requests bearing proxy forwarding headers cannot use
the local-only Host, even if their Host and Origin claim loopback. Those headers
only restrict routing and never grant identity. A failed or unverified snapshot blocks remote access
without stopping local HTTPS. Forwarded identity is never used for authorization.

If Dolgorae is unavailable, Gul continues to serve local presentation and
files while blocking runtime operations. The v2 manager probes for readiness
and compatibility. Check the selected executable, socket ownership and
daemon health before retrying. Gul shutdown leaves the Dolgorae process and
socket under Dolgorae's ownership.

`gul diagnose --data-directory <directory> --tailnet-host <node.ts.net:443>`
verifies the private local owner with a fresh nonce and certificate pin, then
refreshes node and Serve diagnostics. It mints no setup grant and makes no Serve
change. `gul launchd-plist` writes only the rendered XML to stdout after checking
the protected log paths; loading that file is a separate host operation.

SIGINT or SIGTERM closes the desktop and drains a core owned by that process,
or drains a headless host. A failed owned
lifecycle stop retains its lock for retry. After wake or connection loss, browser refresh performs fresh
session and navigation reads; production provider
wake/recovery qualification belongs to E16-T14..T16. An attached Gul.app window does not
stop the headless owner when it closes.

The [Tailscale 1.102.4 proxy source](https://github.com/tailscale/tailscale/blob/v1.102.4/ipn/ipnlocal/serve.go)
retains Host for TCP/HTTPS backends and overwrites `X-Forwarded-Host`,
`X-Forwarded-Proto`, and the source-address `X-Forwarded-For` headers. Its [status implementation](https://github.com/tailscale/tailscale/blob/v1.102.4/cmd/tailscale/cli/serve_legacy.go)
serializes ServeConfig, including the Service routes checked here. These source
checks explain the transport contract; they do not qualify a live deployment.

## Expired or damaged local certificate

At startup, the singleton owner renews an intact `localhost.pem` when fewer than
30 days remain, including an intact expired leaf. The replacement lasts 825 days.
A failed atomic save preserves the old PEM and authentication data. The native
shell must attach again to pin the new exact DER; the old leaf no longer passes
that pin. Login cookies, CSRF state and revocations remain in SQLite.

Damaged, future-dated, wrong-host, mismatched-key or unsafe files still fail
closed. For those cases, stop Gul.app and the verified `gul serve` owner. If a user
agent is installed, unload it first so KeepAlive cannot restart the owner. Confirm
the owning process has exited before touching certificate state; a failed health
probe alone does not prove that the ownership lock has been released.

In the protected data directory, move `localhost.pem` to a unique private backup
name without replacing an existing backup. Keep the directory at `0700` and the
backup at `0600`. Start the verified Gul binary again: with no certificate file,
the sole owner creates a new private key and loopback leaf under its lock. Keep
`gul.sqlite`, `core.lock` and the owner record in place. Reopen the native shell
so it pins the new leaf; refresh browser connections and requalify any deployment
certificate configuration separately. This procedure does not install system
trust or alter Tailscale configuration.

## Paired backup and scratch data restoration

Obtain approval for the exact live sources and destination before running a
backup. Keep Gul and the provider idle for the whole copy. Create a private
`~/Backups/gul` directory with mode `0700`, then use explicit absolute paths:

```sh
scripts/backup-gul.sh backup \
  --data-directory "$HOME/Library/Application Support/Gul" \
  --provider-home "$HOME" \
  --workspace-root /absolute/path/to/workspace \
  --destination "$HOME/Backups/gul"
```

Repeat `--workspace-root` for every workspace represented by the installation.
The command prints its new timestamped package path. Provider and workspace
source directories must belong to the current user and must not be writable
by another user; `0755` sources are copied without changing their permissions.
The Gul source, backup parent and scratch parent require `0700`.
Every source carrier must belong to the current user with mode `0600`; the
helper rejects unsafe carriers before copying and never repairs their permissions.
The helper requires Python 3.10 or newer and native `/usr/bin/sqlite3`.
All output directories are `0700` and
files are `0600`. It copies SQLite files and WAL into private temporary files
before running `.backup`; the live databases never pass through Gul's `Open`
or a SQLite connection. SQLite subprocesses use a private HOME/configuration
environment and an empty initialization file, so user startup SQL cannot open
another database. An idle-window content/identity check spans all sources,
including the contents of every regular file and SQLite SHM files.
Changed sources, unsafe entries or failed integrity checks reject and remove
only the package created by that invocation. Sockets, SQLite sidecars and Gul's
`core.json`/`core.lock` are omitted from the finished package.
Every SQLite-format file in Gul, provider or workspace data becomes a standalone
logical snapshot. Its journal mode and byte layout can differ from the source.
The Gul source and a verified package must contain a regular `gul.sqlite` with
the SQLite header. A missing or damaged header fails backup, verification and
restoration; the required database always passes through the snapshot integrity
check during backup and restoration.
The snapshot uses a fixed private filename, then copies to the original leaf
name. It has no fixed time limit; interrupting it removes its owned partial output.

The package contains Gul data, the provider HOME's `.dolgorae/` subtree and each
workspace's `.dolgorae/` subtree, a carrier ID/hash/mode/owner manifest, a
regular-file manifest and its checksum. Empty directories are copied but their
membership is not sealed by the file manifest.
Provider copies are for disaster recovery only. Treat the entire package as
secret data. Its checksums detect accidental changes; they cannot authenticate
a package replaced by someone with access to it.
Keep package ownership and modes intact during transport, and verify it as the
original user. Cross-user or mode-stripping transfers are not supported by this
helper. Run the repository script directly; file-symlink invocation is refused.

```sh
scripts/backup-gul.sh verify --backup /absolute/path/to/package
scripts/backup-gul.sh restore-data \
  --backup /absolute/path/to/package \
  --destination /absolute/path/to/private-scratch/restored-gul
```

The scratch parent must exist with mode `0700`. Restoration creates a new
directory, refuses existing or overlapping destinations and restores only Gul
data. It revalidates the package after copying before reporting success; failure
removes only its newly created restoration directory. It never restores provider
HOME, workspace state or carriers. Run the
preserved legacy build with an explicit scratch data directory, separate port
and nonexistent absolute `--dolgorae-executable` path to disable the provider.
Verify both original sessions through that build and compare the carrier
manifest without launching the real gateway. Fixture checks alone do not
complete this installed-data drill.

## Retained native browser rehearsal

The current development checkpoint uses this machine's browser against an
isolated test-mode Gul/H3 instance. Keep its source/image digests, private
configuration and provisioning, effect packet, browser observations and cleanup
receipts so later work can reproduce the rehearsal. Retention does not mean
keeping a runtime alive: close owned Sessions, verify Writer release, stop owned
processes and confirm physical absence. Never reopen a disposed fixture root.
Changed source or runtime inputs require the affected checks and new bindings.
An accountless scripted-loopback result proves the exercised integration path,
not live model behavior. Production installation and cutover remain separate.

## Isolated assembled verification

Shipped `gul` and `gul serve` assemble the Dolgorae v2 manager and engine
over the verified local socket, the authenticated HTTPS/ConnectRPC host and
Gul SQLite v24. Dolgorae operations stay unavailable until the daemon passes
the v2 readiness and compatibility checks.

The released-provider gateway and protected Controller store belong to the
historical v0.1 consumer. The E14 fixture in
[TESTING.md](../TESTING.md#assembled-application-acceptance) exercised that host
and checked bundle with isolated stateful fakes. E2 qualified its gateway
against the published Dolgorae release with permitted native fakes.
E16-T14..T16 owned legacy live, device, fault/security and deployment
qualification.

## Migration backups, retention and development UI

Browser `gul.v1` and the fifteen replaced legacy service packages were removed
in E16-T12; the shared checked bundle serves the authenticated `gul.v2` product
interface directly while keeping frozen provider-v1 read/recovery/close support
separate. Building the checked bundle changes no installed app or live provider
state.

The shipped v2 assembly uses SQLite schema v24. The v23 upgrade preserves
active browser cookies and their push subscriptions. Previously revoked or
expired sessions appear as ended in device audit. On startup and while idle,
Gul ends expired sessions and retries outstanding principal cleanup against
the original tool registration.

Before each schema upgrade, Gul writes a private 0600 SQLite image named
`.gul-migration-v<previous-version>-<unique-value>.sqlite` beside the
database. A failed backup prevents the upgrade. Preserve the images for
rollback with the matching Gul binary. Gul's backup covers only Gul data.

The historical v0.1 consumer introduced `pruned_workspace_usage` in schema
v21 after E16-T12's migration 20. Its carrier-directory startup guard and
carrier recovery apply to that legacy assembly.

In the legacy v0.1 assembly, closed-session conversation retention defaulted
to 30 days. On the trusted host,
set the positive whole-day `conversation_retention_days` property in the existing
private `config.json`, preserve the other properties and owner-only permissions,
and increment its `revision`. Restart the core to apply the setting. Omitted or
zero values use 30 days; values that overflow Go's duration are refused. This
setting prunes only closed conversation cache rows (atomically preserving per-workspace
recency in schema v21 `pruned_workspace_usage`). Separately, hourly maintenance
expires idle editable drafts untouched for 30 days when no open submission or
creation attempt holds them, advancing draft revisions, sweeping unreferenced
attachments and purging expired legacy `provider_replay_material`; active
sessions and unresolved replay/attachment material remain exempt. After closed-conversation pruning, an explicit conversation or original read can
read the retained Run through Dolgorae without repopulating the expired SQLite
cache. Closed sessions have no background provider reads. Reasoning text, protected answers and credentials are never added
to the conversation cache or activity tables. Gul verifies large originals by
length and SHA-256 before adding them to the bounded in-memory cache. When a
timeline page already contains an oversized original, Gul caches it as it
commits the page. The first original read can then use the cached bytes during
a timeline outage. A read after eviction or restart may need Dolgorae again.

`bun run dev` serves the development UI on loopback HTTPS port 17425 with HMR
and proxies typed RPCs to Gul-dev at 17424. Supply explicit `GUL_DEV_CERT`,
`GUL_DEV_KEY` and `GUL_DEV_CA` files. The proxy verifies TLS; it starts no host
or provider and cannot target the production port.
