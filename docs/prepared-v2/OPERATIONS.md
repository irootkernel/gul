# Gul operations

Status: INACTIVE PREPARATION until final E16 audit, Master acceptance and closeout permit promotion.
Base: fcf6e5fd6f061ee1222a2280ca8e27e22a4ac894 (E16-T16 remediation plus Profile 2 audit fixes).
Sources: docs/operations.md; docs/required-specs.md; docs/implementation-memo.md; docs/todo/GUL-REBUILD.md Sections 3.3 and 7.
Current docs/operations.md and canonical authorities remain in force. Described commands are guidance, not authorization or evidence that they were run.

## Build selection and protected state

Source builds without the release tag use Gul-dev state/logs and port 17424. They refuse the production data directory, aliases/descendants and port 17423 before opening state. Invalid ports and port zero are refused.
The release build selects production defaults. Building release-tagged bytes does not authorize installation or use against production data.
Use `make app APP_CHANNEL=candidate` for the isolated `Gul Candidate.app` channel: bundle identifier `xyz.rootkernel.gul.candidate.h3`, data/log name `Gul-candidate-h3`, loopback port 17431 and private Dolgorae HOME `~/.gul-candidate-h3` (keeping the Unix socket within macOS path bounds and disjoint from Gul data/backups). It launches without qualification CLI flags, opens the setup wizard for native executable selection, and refuses production data/ports, Tailnet configuration and launchd/diagnose delivery.
Use explicit isolated directories and ports for authorized development/rehearsal. Replay/image roots must not overlap allowed Workspaces, including reverse containment, aliases or future-child ancestors.
Data/log directories are private; secret-bearing files are owner-only. Never move carriers into a Workspace or a FileService-readable location.

## Shared core, settings and launch

Running gul without a subcommand opens the desktop and either starts the shared core or attaches to its verified owner. Attachment preserves the existing owner's configuration.
A production headless invocation has the form:

    gul serve --data-directory <private-absolute-directory> --port <approved-port>

Trusted flags may select `--dolgorae-executable <qualified-absolute-path>`, repeated `--workspace-root <approved-root>` and repeated `--policy <approved-name>` for a newly owned core. They do not reconfigure an attached owner.
Managed Settings stores revisioned `config.json` (mode 0600 in a 0700 directory) including approved `policies`, `defaults.theme` (`system`, `light` or `dark`), `defaults.enter_to_send` and `conversation_retention_days` (default 30, positive whole days fitting a Go duration, applied at core startup). Modern public-v2 session creation validates the selected Policy against host-approved policies and the exact host-prepared capture (`gul.v2.provisioning-inputs/v1`); missing or unapproved policies produce setup-required rather than fallback allocation.
New session creation requires Codex ≥0.169.0, a blocker-free dedicated-lane Profile in `Compatible` or `Unverified` status (displayed explicitly), and exact catalog∩capture validation (`expected_profile`). Keep every Role's Profile server referenced by the selected Policy running through capture import and creation.
Local Mac setup completes with a visible revalidated Workspace and an unchanged validated writable capture; no Tailnet URL is required for local readiness. Saving an unapplied host change still requires restart before setup can finish.

No `--tailnet-host` means no remote-origin admission. Add the exact configured tailnet host only for a separately approved Serve setup.
Gul binds authenticated loopback HTTPS. A foreign or unverified port owner is a blocker; do not silently choose another port or attach to an unknown core.
Closing an attached desktop does not stop a headless owner. SIGINT/SIGTERM drain only the core owned by that process. Failed stop retains ownership/locks for retry.

## Provider startup and recovery

Transient initial failure leaves local presentation/files available with runtime actions blocked. The same bounded supervisor handles initial and later failure.
Missing executables retry every 60 seconds; five starts in a rolling minute exhaust the budget and start a five-minute cooldown. Other transient failures use bounded jittered backoff.
Protocol, identity, socket and ownership incompatibility stop automatic restart. Check the selected executable and protected configuration before restarting an authorized owner.
Gul inspects only its protected gateway ownership records and verifies process generation, UID, pinned image and exact arguments before signaling an owned orphan. Unverifiable or active owners remain untouched.
Never delete a leftover provider socket to force recovery. Dolgorae owns socket-node cleanup; an unavailable health/census result is not terminal or ownership-release proof.
A changed provider/Gul candidate requires impact assessment and affected requalification. Matching version text is not build identity.

## Session recovery and closure

Use the visible original-operation Check again action for uncertain creation or Submit. Lookup uses the captured operation and Controller scope before any file-dependent replay.
For an uncertain creation whose provider advertises optional `ReconcileStartOperation`, explicit `RECONCILE_START` can bind an accepted Run or permanently close the original key after verifying the closure receipt digest and watermark, leaving any first prompt available for restoration.
A permitted retry is explicit and preserves original key/digest/material. Editing a draft, changing defaults or recreating paths does not resolve old uncertainty or permit a new key.
Legacy records without supported operation identity allow non-authoritative manual review only. Preserve unresolved facts and recovery material.

StartRun and CloseRun use 75-second RPC timeouts aligned with Dolgorae's 70-second budget.
Stop acknowledges a request, not termination. Close always requires confirmation and requires unchecked-by-default interruption consent for active/unverified work.
Observe the retained aggregate-close operation; do not repeatedly send Close or issue child mutations. Follow the provider's named Recover/Reconcile action when required.
A confirmed Close does not resolve an uncertain Submit or delete its held material. Closed sessions stop background polling; explicit supported reads remain separate.
If progress stops, keep the named blocker and attention state. Zero counters, heartbeat changes or a failed census alone do not prove settlement.

## Diagnostics and logs

Settings provides an explicit bounded diagnostic view and copy action. If clipboard writing fails, select the identical safe text from the fallback field.
The summary contains public versions, database version (schema v21), cached compatibility/reachability/checkpoint/Controller health, certificate/Serve status, capabilities and fixed safe errors. Unknown facts remain unknown.
It reads held/local facts and probes neither provider nor Serve. Paths, private identities, capabilities, prompts, answers and raw errors are excluded. Closed persistence returns fixed Unavailable without a provider probe.
The local CLI form is:

    gul diagnose --data-directory <private-directory> --tailnet-host <configured-tailnet-host>

CLI diagnosis verifies the local owner and may refresh node/Serve diagnostics; it creates no setup grant and makes no Serve configuration change. Candidate channels refuse diagnose and launchd delivery.

The owner writes fixed structured JSON redacted events (`timestamp`, `event`, `gul`, `provider`, `runtime_reference`, `correlation_id`) to protected logs. Local references and correlations are independent of auth secrets and Run IDs. Five files, including the active log, remain within 10 MiB each. Symlink/hardlink/owner/mode violations fail closed.
Provider stderr is discarded linewise into fixed redacted markers, including its final partial line. No free-form provider wording or prompt/capability/path content is retained.
An attached desktop does not open a second log writer. Failed runtime cleanup retains the relevant ownership until settled.

## Remote readiness

Gul's endpoint rejects Tailscale-Funnel-Request with 403 before cached readiness is consulted. Other projects may use Funnel on other ports.
Require Tailscale CLI/daemon versions to match and be at least 1.102.4. Validate the approved Serve route targets Gul's authenticated loopback listener, not its provider socket.
Startup takes one bounded probe; an owned background worker refreshes Serve status every 30 seconds and request handlers read only the cached proof. Transient fetch failures retain last-good proof for less than two minutes on both monotonic and wall clocks; known unsafe proof invalidates immediately.
Remote Host/Origin must match the configured HTTPS endpoint. Forwarded headers restrict routing and never grant identity or permit remote access to local-only origin capabilities.
Unsafe/unverified Serve state blocks remote admission without stopping local HTTPS.
Established-stream revalidation policy retains E8-FB-021's limits. Session expiry/revocation remain independently enforced.
No Serve mutation, public exposure, trust installation or physical-device test is authorized by this prepared guide.

## Certificate lifecycle

At startup, the singleton owner renews an intact localhost.pem below 30 days remaining, including intact expiry, for 825 days. Atomic save failure preserves the previous leaf and auth state.
The native shell must attach again to pin the exact replacement DER. Cookies, CSRF and revocations remain in SQLite; renewal installs no system trust.
Damaged, future-dated, wrong-host, mismatched-key or unsafe files fail closed.
For separately approved repair: stop the verified owner, unload an installed KeepAlive agent first, and confirm process exit/ownership release. A failed health probe alone is insufficient.
Move only the damaged leaf to a new private backup name without overwrite; retain gul.sqlite and ownership records. Restart the verified owner, reattach the shell and separately check deployment certificate configuration. Never delete account state to repair a certificate.

## Backup and Gul-only restoration

Approve the exact live sources and destination before backup; keep Gul/provider idle during the copy. Treat the entire backup as secret data.
Use scripts/backup-gul.sh backup with --data-directory, --provider-home, every --workspace-root and a new --destination under a protected parent.
The helper requires Python ≥3.10 and native SQLite. It refuses unsafe carriers, overlapping destinations, source changes, unsupported entries and damaged/missing Gul SQLite headers.
Source ownership/modes are validated without repairing them. Package directories are 0700 and files 0600. User startup SQL is excluded from SQLite subprocesses.
SQLite files become verified logical snapshots, not direct live-database copies. The package retains Gul data, provider/workspace private subtrees, file checksums and carrier identity/hash/mode/owner facts; sockets and live owner records are excluded.
An error removes only that invocation's owned partial output. Checksums detect accidental changes, not malicious replacement by someone with package access.

    scripts/backup-gul.sh verify --backup <absolute-package>
    scripts/backup-gul.sh restore-data --backup <absolute-package> --destination <new-private-scratch-directory>

Restoration refuses existing/overlapping destinations and restores only Gul-owned data. It never rolls back provider HOME, workspace state or carriers, and promises no provider downgrade or old-binary readability of new state.
Verify the preserved legacy build only with an isolated data directory/port and disabled provider when that drill is authorized. Fixture results do not establish installed-data restoration.

Applied migrations 1..20 and their transforms/digests remain fixed; migration 20 is the destructive 11-table cleanup and schema v21 appends `pruned_workspace_usage` so closed-conversation pruning preserves workspace recency atomically. Upgrade/restore obligations include legacy v12 and already-created v13, backups, accepted identities, unresolved attempts, drafts/attachments, auth/Push and carrier invariants.
Before any production cutover, retain the accepted legacy build, verified backup and protected carrier manifest. Production cutover follows E16 closeout/Gate D and separate approval. Restore only Gul data under an approved recovery envelope; preserve provider state and all retained carrier identities.

## Packaging and login agents

`make app` builds the release-tagged macOS arm64 Gul.app into a new private temporary output and prints app/manifest paths (`APP_CHANNEL=candidate` builds `Gul Candidate.app`). `APP_OUTPUT` selects a new output beneath an existing parent; existing destinations and symlinks are refused.
The manifest identifies source/diff/untracked state, toolchain/frontend inputs and file hashes. Dirty bytes are an identified candidate, not a committed release. An output without a package manifest is incomplete.
Building does not install, start a provider or change a running instance.
Gul uses bundle identifier xyz.rootkernel.gul and intended version 0.1.0. The provider remains external.

gul launchd-plist renders XML to stdout after protected log-path validation. Rendering does not load an agent. Development and release labels/state/ports stay separate.
Loading/unloading an agent, signaling an existing process and changing live deployment each need their own authority.

## Notifications and offline behavior

Enable notifications through an explicit supported-browser tap and choose a session for a generic test. On iOS use Add to Home Screen first; Wails hides setup. Denied permission is changed in browser settings.
Only allowlisted Apple/FCM/Mozilla endpoint policy is supported. A 410 response prunes server registration; refresh/disable/re-enable the browser subscription as guided. Sign-out revokes its server session.
Payloads contain no prompt, command, path or answer. Opening a notification fetches current authenticated state; it cannot answer an approval. Visible-session leases suppress dispatch and a failed vendor request is not automatically retried.
VAPID sets RFC 8292 `sub` from the configured HTTPS tailnet URL when present and defaults to `https://gul.local` otherwise. Real vendor acceptance (including Apple Push) and OS notification display remain unverified until exercised.
Mounted disconnection preserves current content/input with an offline banner. Cold offline navigation is script-free. Save drafts before reload; reconnect performs reads and never duplicates Submit.

## Current limits

E16-T1..T16 member scopes (including T14 native integration, T15 security/retention/diagnostic refs, T16 remediation `fcf6e5f` and Profile 2 audit fixes) are recorded under their exact exercised conditions in docs/implementation-memo.md.
Final successor whole-Epic validation (H3/H4 and bounded real-account verification on the combined source), vendor Push delivery, live Tailscale Serve/device checks and production cutover retain separate authority.
