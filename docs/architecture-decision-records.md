# Gul: Architecture Decision Records

| Field | Value |
|---|---|
| Role | Durable architecture decisions and supersession history |
| Product | Gul |
| Version | 0.1.0-dolgorae-consumer-v2-target |
| Last updated | 2026-11-07 |


## E16-T16 usable-product completion amendment, approved 2026-11-17

Master approved completing local use on the existing Mac with the existing
Codex login. The remaining deterministic 24-hour/OS-sleep checkpoint is replaced
by injected-time boundary tests and a 30-minute actual-runtime, three-client
functional campaign with transport disconnection, owned gateway termination,
and restart/recovery. Record real elapsed time separately from logical time;
claim neither actual 24-hour operation nor OS sleep/wake. Performance benchmarks,
physical-device checks and Tailscale Serve changes remain outside this checkpoint.

The retained release-tagged candidate app must start without qualification CLI
flags, use the approved 28b7f743/Codex0.169 pair, and complete local setup and
actual-account create/work/approval/result/follow-up/Close. Its app identity,
data and port remain separate from production. Published-provider admission is
unchanged. Local readiness must not require a Tailnet address; remote readiness
retains its existing authorization, TLS and Serve checks. Existing validated
host captures remain the provisioning authority. Actual-account work is bounded
to two owned test Sessions, six user Turns and 45 minutes; authentication files
are used normally by Codex, never read or copied by the agent.

At approval, all other original E16 criteria remained due. Preserve historical
failures and completed members. The canonical roadmap tracks the Task and Epic
lifecycle. Broker sends, push, release and production cutover require separate
authorization.

The Start reconciliation candidate adds an optional public-v2 RPC for the
original creation key. Gul gates the action on capability negotiation and
ingests a verified key closure as a terminal, non-replayable outcome. The
current generated contract lock SHA-256 is
`acd95a6f7aa236bd6425ed68afad5f6942dfbac51e7f5b60680e7cabcc047360` (updating
historical `8ce492948a40bfd67f1ebcaf3a34b9e8ad768fff823d8650084c53cbdb4c5ae6`
with the final immutable EPIC-021 H3 client pin).
The released provider admission and historical H1 pins keep their own identities.

## 1. Status model

- `Proposed`: not yet authoritative; implementation depending on it is blocked.
- `Accepted`: authoritative Required State decision.
- `Superseded`: historical decision replaced by a named ADR; its original meaning is not rewritten.
- `Rejected`: considered and declined.

An ADR records product architecture, not Current State. Requirement promotion remains governed by ADR-0015.

ADR-0050 explicitly amends the product/child-presentation scope in ADR-0021/0022/0024/0032, the first-release continuation obligation in ADR-0033/0036/0044/0047/0049, the contract-ready gate in ADR-0037/0043, and the all-Tasks release denominator in ADR-0041. Those earlier texts remain historical rationale where superseded; unchanged authority/safety rules remain binding. ADR-0045 full timeline and ADR-0048 convergence are retained, not weakened.

ADR-0055 amends the listed rebuild targets while retaining the accepted legacy
implementation evidence. E15 inherits the former E9 qualification scope.
ADR-0056 changes its provider, recovery, observation and release-order targets.
Master confirmed the dossier's Section 3.3 network amendment on 2026-11-07:
Gul's Serve endpoint refuses Funnel and returns 403 for
`Tailscale-Funnel-Request`; other projects' ports are outside that refusal.
Tailscale must be at least 1.102.4 with matching CLI/daemon versions. This
resolves ADR-0055's pending network choice as Required State, with E16-T4
implementation and operation-time Serve approval still due. The version-range
admission proposal remains withdrawn. Historical decisions and accepted
evidence keep their original scope.

ADR-0057 supersedes the partial acknowledgement, concurrent campaign and single
rebuild-Epic allocation in ADR-0056. The original decisions and completed
execution evidence remain historical; the normal sequence has four handoffs.
The 2026-10-16 H1 correction amendment below adds a contract handoff within Phase 3.

The E17-T1 candidate retains dependency-lock SHA-256
`223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a`.
Its combined generated-lock SHA-256 is
`bcba384b932488c4bac6b59ba090d06d2606b319c42b15596956bc7b036cb625`;
only corrected H1 source-policy metadata changes. Historical hashes below keep
their original selections.

## 2. Index

| ADR | Title | Status | Replacement |
|---|---|---|---|
| ADR-0001 | Use Go and Wails v3 for the macOS host | Accepted, modified | ADR-0054 |
| ADR-0002 | Keep the core independent of Wails | Accepted | None |
| ADR-0003 | Use Protobuf and ConnectRPC | Accepted | None |
| ADR-0004 | Use one Gul-managed Codex App Server | Superseded | ADR-0022, ADR-0023 |
| ADR-0005 | Map one Gul Session to one Codex thread | Superseded | ADR-0024 |
| ADR-0006 | Use SQLite as authority for runtime and application state | Superseded | ADR-0025 |
| ADR-0007 | Use a persistent Gul-owned workspace write lock | Superseded | ADR-0026 |
| ADR-0008 | Implement Gul-owned lock takeover | Superseded | ADR-0026 |
| ADR-0009 | Do not create automatic Git worktrees | Accepted, modified | None |
| ADR-0010 | Filter raw App Server output in Gul | Superseded | ADR-0023 |
| ADR-0011 | Use a guarded Go FileService | Accepted, modified | None |
| ADR-0012 | Share one responsive React frontend | Accepted | None |
| ADR-0013 | Use Tailscale Serve plus password authentication | Accepted, modified | None |
| ADR-0014 | Use unary commands and streamed Gul events | Accepted, modified | None |
| ADR-0015 | Promote requirements only after task acceptance | Accepted | None |
| ADR-0016 | Select a Gul background-process policy | Superseded | ADR-0026 |
| ADR-0017 | Select SQLite driver and concurrency settings | Accepted | None |
| ADR-0018 | Select SVG preview policy | Accepted | None |
| ADR-0019 | Separate upstream cursors and Gul delivery sequences | Accepted, modified | None |
| ADR-0020 | Use bounded host Git for read-only artifact review | Accepted | None |
| ADR-0021 | Gul is an LLM-free remote operator interface | Accepted | None |
| ADR-0022 | Dolgorae is the sole v0.1 Direct Runtime Provider | Accepted | None |
| ADR-0023 | Gul never connects directly to Codex App Server | Accepted | None |
| ADR-0024 | A Direct Session maps to one Dolgorae Run | Accepted | None |
| ADR-0025 | SQLite owns presentation state and non-authoritative projections only | Accepted | None |
| ADR-0026 | Dolgorae owns writer, policy, assurance, and recovery authority | Accepted | None |
| ADR-0027 | Runtime Controller capabilities remain backend-only | Accepted | None |
| ADR-0028 | Runtime Providers are trusted built-in out-of-process adapters | Accepted | None |
| ADR-0029 | Use Dolgorae's public machine interface as initial transport | Superseded | ADR-0043 |
| ADR-0030 | Defer the Gorae Managed Runtime Provider from v0.1 | Accepted | None |
| ADR-0031 | Never bypass Gorae to control Gorae-owned Runs | Accepted | None |
| ADR-0032 | Model Direct and Managed runtime presentation separately | Accepted | None |
| ADR-0033 | Shared read-only work continues through a dedicated successor | Accepted | None |
| ADR-0034 | Store Controller capabilities as create-exclusive protected files | Superseded | ADR-0047 |
| ADR-0035 | Scope a Controller capability to one Run and defer atomic writer handoff | Accepted | None |
| ADR-0036 | Gate in-place write intent on provider access-policy transition support | Accepted | None |
| ADR-0037 | Decode provider responses under pinned schemas and fail closed on unknown decisive values | Accepted | None |
| ADR-0038 | Invalidate FileService from a bounded host filesystem watcher | Accepted | None |
| ADR-0039 | Separate the Wails shell from the core and loopback listener | Accepted, modified 2026-09-30 | None |
| ADR-0040 | Register workspaces from a configured root allowlist as well as the host picker | Accepted | None |
| ADR-0041 | Use release tiers and require completion within the declared release scope | Accepted, updated by E18-T1 | None |
| ADR-0042 | Record the accepted product identity and its rename history | Accepted | None |
| ADR-0043 | Use Dolgorae local gRPC over a supervised private Unix socket | Historical v0.1 consumer transport | None |
| ADR-0044 | Derive a closed Gul action set and activate threadless writing through the first write Turn | Accepted | None |
| ADR-0045 | Require provider timeline and artifact capabilities in v0.1 | Accepted | None |
| ADR-0046 | Operate one shared core in desktop and headless modes | Accepted, updated for the shipped v2 manager | None |
| ADR-0047 | Gul locally creates Dolgorae-schema Controller carriers under the Dolgorae-owned root | Retired with the v2 cutover | None |
| ADR-0048 | Converge provider aggregates with ProjectionStamp before enabling mutations | Accepted | None |
| ADR-0049 | Retain operation-class-specific replay material instead of persisting prompts or secrets | Accepted; continuation scope amended | ADR-0050 |
| ADR-0050 | Adopt the released Dolgorae consumer profile and split mock from live work | Accepted | None |
| ADR-0051 | Keep Podway visualization strictly read-only | Accepted, amended for direct public CLI observation in E22 | None |
| ADR-0052 | Execute complete Epics without cross-Epic interleaving | Accepted | None |
| ADR-0053 | Use a compatible system Buf for contract linting | Accepted, modified | ADR-0054 |
| ADR-0054 | Pin Go and separate other host minimums from project pins | Accepted, modified | None |
| ADR-0055 | Rebuild Gul around operator scenarios and per-session state | Accepted, modified; network target confirmed 2026-11-07 | ADR-0056 |
| ADR-0056 | Adopt public v2 and qualify the joint release before cutover | Accepted, modified | ADR-0057 |
| ADR-0057 | Complete whole Epics through five sequential repository phases | Accepted | None |
| ADR-0058 | Adopt the Aquarium cockpit | Accepted in E18-T1 | None |
| ADR-0059 | Adopt single-gateway overhaul diagnostics, settings validation, and 1:1 error correlation | Accepted in E34-T1 | None |
| ADR-0060 | Adopt single-app responsive navigation shell, `@layer` CSS, canonical breakpoints, and shared UI primitives | Accepted in E34-T2 | None |
| ADR-0061 | Adopt Gate K10 Branch B single-gateway opaque-sandbox proxy, remote Draft controls, and ViewerChannel v3 | Accepted in E34-T4 | None |
| ADR-0062 | Adopt 1-hop in-memory cross-tool correlation graph, bounded selection-time reverse resolution, and browser-wide handle-ref filtering | Accepted in E30-T1 | None |
| ADR-0063 | Adopt narrow zero/nil-default production testability seams, SQLite `version == 0` backup skip, and failure-only artifact retention | Accepted in E35-T1 | None |

## 3. Retained decisions

### ADR-0001: Use Go and Wails v3 for the macOS host

**Status:** Accepted, modified

Gul uses a Go application core hosted by Wails v3. Wails provides desktop lifecycle and WebView delivery, not domain authority. ADR-0054 retains an exact Go pin, uses minimum-compatible versions for other host executables, and retains exact project pins. Under ADR-0039 the core and its loopback listener are built and accepted before the shell, so the desktop framework is not a precondition for any other capability.

### ADR-0002: Keep the core independent of Wails

**Status:** Accepted

Application services depend on ports rather than Wails bindings. ConnectRPC, Wails, tests, and future transports call the same core behavior.

### ADR-0003: Use Protobuf and ConnectRPC

**Status:** Accepted

Browser-facing APIs use versioned Protobuf messages and ConnectRPC-generated Go/TypeScript clients. Raw provider responses and credentials are never public API shapes.

### ADR-0009: Do not create automatic Git worktrees

**Status:** Accepted, modified

Gul does not create worktrees. Runtime Workspace identity and writer semantics belong to the Runtime Provider. Gul registers only an already initialized workspace, invokes runtime operations with its verified canonical path, and uses the returned Runtime Workspace ID/digest only to verify identity. A mismatch requires reattachment.

### ADR-0011: Use a guarded Go FileService

**Status:** Accepted, modified

Directory, text, image, and fixed Git revision reads occur outside LLM execution. Every request uses Workspace Entry ID plus relative path, resolves symlinks, proves containment, and applies bounds. The resolved `.dolgorae/**` subtree is denied before every read, listing, status, preview, image, diff, and aggregate operation.

### ADR-0012: Share one responsive React frontend

**Status:** Accepted

Wails, desktop browser, iPad PWA, and iPhone PWA use one React/TypeScript frontend with responsive layouts, Korean IME safety, and accessible controls.

### ADR-0013: Use Tailscale Serve plus password authentication

**Status:** Accepted, modified 2026-09-30

Gul binds loopback, uses one local password-authenticated account and server-side browser sessions, and exposes tailnet-only HTTPS through Tailscale Serve. Funnel is prohibited.

First-run setup takes place in the local Gul app. The trusted host grants a
service-bound, ten-minute, one-use setup permission; neither a remote request nor
a loopback address grants it. Setup retains the sole existing foundation subject,
or generates a random UUID when none exists, and commits that subject with its
password hash atomically. Ambiguous legacy subjects block setup. The browser
chooses no subject, username or team, and there is no second-account surface.

Passwords contain at least 15 Unicode characters and at most 1024 UTF-8 bytes.
Gul preserves their exact bytes without trimming or normalization. Hashes use
Argon2id version 19 with 19 MiB, two iterations, one lane, a random 16-byte salt
and a 32-byte key. The decoder accepts only that bounded canonical encoding;
damaged data cannot choose new hash costs. Repository calls receive hashes only.

The approved E8 delivery uses fixed seven-day server-side sessions. E8-T2 owns
cookie, revocation, CSRF, Origin and rate-limit enforcement. E8-T3 supplies a
shared loopback HTTPS listener and a protected local certificate pinned by the
native shell without installing system trust. Tailscale Serve forwards to that
authenticated listener; local shell use does not require Tailscale. The
`https+insecure` Serve backend is permitted only for the verified loopback target
using Gul's local certificate. Remote browsers use tailnet HTTPS.

E8-T2 uses random 256-bit session bearers and persists their SHA-256 digests.
Login rotates a presented session, expiry never slides, and logout revokes the
saved row before clearing the host-only cookie. All RPCs require exact configured
HTTPS Origin/Host agreement and a custom browser header; authenticated feature
calls and logout also require a session-bound, domain-separated CSRF token.
No CORS allowance or forwarded-header identity is accepted. Host bootstrap
credentials authorize setup only on the verified loopback-IP origin.

One shared boundary limits setup to five attempts per minute and login to five
failed credentials per minute. Successful logins do not consume the failure
window. E15-T3 implements ADR-0055 M1.1 with per-auth-session feature budgets:
reads refill at 30/s with a burst of 90, mutations at 2/s with a burst of two,
and three streams per auth session with twelve across the host. At most 256
hashed session budgets are retained; inactive budgets expire after one minute.
Anonymous state/logout calls retain their separate 120-per-minute control guard.
These fixed process-local budgets use no IP or browser-supplied identity key.
Password hashing retains T1's single-worker
bound. Auth request bodies are limited to 4 KiB before decoding; completed
feature requests are limited to 256 KiB. At most 128 authenticated calls are
bound concurrently. Active calls expire with their saved session; idle streams
recheck durable revocation every 250 ms and fail closed on storage failure.
Browser auth RPCs have a ten-second deadline. Sign-out removes protected content
and cancels feature calls before awaiting durable revocation; an uncertain reply
retains only the CSRF needed to retry. A denied feature call rechecks saved session
state to recover a rotated cookie/CSRF pair without replaying the failed action.

### ADR-0014: Use unary commands and streamed Gul events

**Status:** Accepted, modified

Mutations are unary, typed, and governed by each operation's accepted concurrency contract. Browser updates use server-streamed Gul client events. Runtime mutations are delegated through provider ports; upstream events are translated into safe Gul projections before delivery.

The upstream boundary uses unary gRPC for commands and snapshots, one logical server stream per live Run, and bounded artifact chunk reads. It has no universal bidirectional command bus, and stream connectivity never grants mutation authority.

### ADR-0015: Promote requirements only after task acceptance

**Status:** Accepted

Required State and Current State remain separate. Design, schema, or dependency evidence alone does not promote a requirement. At most one Roadmap task may be `In Progress` or `In Review`; zero is valid between tasks and at release closure.

### ADR-0017: Use modernc SQLite with bounded WAL concurrency

**Status:** Accepted

Gul pins `modernc.org/sqlite` `v1.57.0` so the headless core and macOS package use the same pure-Go database implementation without a CGO packaging branch. Every connection enables foreign keys, uses a 5-second busy timeout, and sets `synchronous=FULL`. The database uses WAL mode.

Writes use one writer connection and short transactions; provider calls and filesystem operations never occur while a transaction is held. Read-only work uses a separate pool capped at four connections. A busy or cancelled transaction fails visibly and is not converted into a retry of a runtime mutation.

Client delivery sequences are allocated by an `UPDATE ... RETURNING` counter inside the same `BEGIN IMMEDIATE` transaction that persists the delivery record. `MAX(sequence)+1`, process-local counters, and allocation outside the committing transaction are prohibited.

A backup checkpoints WAL, writes `VACUUM INTO` to a new file on the destination filesystem, fsyncs the new file and its parent, and publishes it by atomic rename. It never copies a live database file directly. SQLite remains authority only for the Gul-owned state allowed by ADR-0025.

### ADR-0019: Separate upstream cursors and Gul delivery sequences

**Status:** Accepted, modified

Dolgorae owns the upstream event cursor. Gul owns a monotonic client delivery sequence. Event records may contain both plus provider/runtime IDs and correlation ID, but neither value substitutes for the other. Gul validates and commits upstream projection state before allocating a delivery sequence. Retention bounds and SQLite allocation details remain part of ADR-0017, E5-T2, and E9-T2 validation.

### ADR-0020: Use bounded host Git for read-only artifact review

**Status:** Accepted

Gul may invoke the installed Git CLI directly, never through a shell, for bounded status and fixed `HEAD`/Working reads. APIs accept neither arbitrary refs nor repository paths, and a repository root outside the Workspace never expands visibility.

## 4. Superseded historical decisions

These records retain their original meaning solely to explain migration.

### ADR-0004: Use one Gul-managed Codex App Server

**Status:** Superseded

**Replacement:** ADR-0022 and ADR-0023

The former design ran one App Server child and hid it behind AppServerPool. Gul now delegates all App Server process and protocol work to Dolgorae.

### ADR-0005: Map one Gul Session to one Codex thread

**Status:** Superseded

**Replacement:** ADR-0024

The former durable identity was a Codex thread. DirectSession now references a Dolgorae Run ID; Dolgorae owns its thread.

### ADR-0006: Use SQLite as authority for runtime and application state

**Status:** Superseded

**Replacement:** ADR-0025

The former database owned Session, Turn, lock, and interaction state. Gul SQLite now owns only authentication, presentation, attachment, credential references, delivery, navigation, FileService state, and explicitly non-authoritative projections.

### ADR-0007: Use a persistent Gul-owned workspace write lock

**Status:** Superseded

**Replacement:** ADR-0026

The former WriteLock aggregate and `workspace_write_locks` table are removed. Dolgorae is authoritative.

### ADR-0008: Implement Gul-owned lock takeover

**Status:** Superseded

**Replacement:** ADR-0026

The former two-step local takeover transaction is removed. Gul may present Dolgorae's same-controller prepare/commit/cancel handoff and cannot take over from another Controller.

### ADR-0010: Filter raw App Server output in Gul

**Status:** Superseded

**Replacement:** ADR-0023

The former adapter received raw App Server traffic and filtered reasoning. Dolgorae now provides client-safe projections. Gul retains a defensive allowlist but is not the primary raw-protocol filter.

### ADR-0016: Select a Gul background-process policy

**Status:** Superseded

**Replacement:** ADR-0026

Background containment, process census, and quiescence belong to Dolgorae. Gul displays achieved assurance and blockers only.

## 5. New runtime, security, and presentation-boundary decisions

### ADR-0021: Gul is an LLM-free remote operator interface

**Status:** Accepted

Gul contains no LLM and does not own independent-agent orchestration. It owns remote interaction and presentation, not development-runtime execution. A Direct Session profile tool may use an external trusted broker, but Gul renders only the bounded result in the parent chat and creates no child RuntimeActivity, Controller binding, lifecycle, or mutation action. This limits secrets, lifecycle authority, and recovery complexity in the remotely exposed process.

### ADR-0022: Dolgorae is the sole v0.1 Direct Runtime Provider

**Status:** Accepted

All Direct Interactive Codex execution uses Dolgorae. A supported profile and compatible public protocol are prerequisites. No fallback direct-to-Codex path exists.

### ADR-0023: Gul never connects directly to Codex App Server

**Status:** Accepted

Gul does not start, supervise, connect to, parse, correlate, schema-check, recover, or diagnose App Server directly. Any safe App Server-derived information arrives through Dolgorae projections.

### ADR-0024: A Direct Session maps to one Dolgorae Run

**Status:** Accepted

`runtime_run_id` is the authoritative runtime reference. Gul may own display and navigation lifecycle, but Run/Turn lifecycle remains upstream. Codex thread and turn IDs are absent from Gul domain and public APIs.

### ADR-0025: SQLite owns presentation state and non-authoritative projections only

**Status:** Accepted

Gul persists account/session data, attachments, Workspace Entries, Direct Session presentation, credential references, navigation, delivery journal, FileService state, one observation-checkpoint store, and projection cache. Only the checkpoint store contains upstream cursors, keyed by provider, runtime object, and stream kind. It does not persist authoritative Runs, Turns, writer state, pending interactions, native subagents, or recovery state.

### ADR-0026: Dolgorae owns writer, policy, assurance, and recovery authority

**Status:** Accepted

Writer actions are typed provider commands. Gul displays `WRITE` only for active authority plus verified effective write policy. Ambiguity fails closed. Cross-controller takeover is prohibited; same-controller handoff would follow Dolgorae, but ADR-0035 defers it because no two Gul-owned Runs share a Controller, so v0.1 transfers the writer through Release then Acquire. Background and App Server recovery policy are upstream concerns.

### ADR-0027: Runtime Controller capabilities remain backend-only

**Status:** Accepted

The browser never receives capability bytes or carrier paths. Gul stores only a trusted backend binding reference and typed health in ordinary SQLite. Capability bytes are prohibited in gRPC metadata, argv, environment, stdin, URLs, cookies, prompts, workspaces, browser storage, events, logs, and diagnostics. An authorized gRPC request may carry the backend-resolved protected-file carrier path in its typed body after immediate revalidation. The store is outside every Workspace and FileService-resolvable path. Gul never possesses an Operator capability. ADR-0047 selects caller-owned create-exclusive files under the Dolgorae carrier root.

### ADR-0028: Runtime Providers are trusted built-in out-of-process adapters

**Status:** Accepted

v0.1 providers are compiled Gul adapters to trusted local processes. Arbitrary in-process plugins, JavaScript UI extensions, marketplace packages, and untyped generic actions are out of scope.

### ADR-0029: Use Dolgorae's public machine interface as initial transport

**Status:** Superseded

**Replacement:** ADR-0043

The initial target used Dolgorae's machine-oriented CLI with JSON request/response and one event-follow process per live Run. That design is retained only as history. It made subprocess lifetime, stdout framing, exit status, and process termination part of normal provider semantics. ADR-0043 replaces it with the public local gRPC server. The Machine CLI remains an explicit diagnostic and conformance surface and is never a production fallback.

### ADR-0030: Defer the Gorae Managed Runtime Provider from v0.1

**Status:** Accepted

Architecture includes a typed provider extension point, but v0.1 does not implement Gorae Mission, Task, Workflow, Finding, Evidence, Artifact, or Closure presentation.

### ADR-0031: Never bypass Gorae to control Gorae-owned Runs

**Status:** Accepted

When Gorae integration exists, Gul invokes only Gorae's public API for managed activities. Low-level Dolgorae interactions, writer release, and Run mutation remain behind Gorae policy.

### ADR-0032: Model Direct and Managed runtime presentation separately

**Status:** Accepted

DirectSession is not a universal runtime abstraction. RuntimeActivity uses closed typed variants so a future managed hierarchy is not forced into Session/Turn semantics. ControllerInteraction is available only for Direct Sessions controlled by Gul; managed activities expose summaries/escalations.

### ADR-0033: Shared read-only work continues through a dedicated successor

**Scope amendment, ADR-0050:** the continuation behavior below is retained for
deferred E4-T4, not the first-release implementation or acceptance boundary.

**Status:** Accepted

A `shared_readonly` Run is immutable in lane and cannot become writable. Gul creates a lineage-linked threadless dedicated continuation, stores its distinct Controller binding, creates a new DirectSession without initial writer authority, and keeps the source read-only. When `threadless_acquire_write=false`, writing begins with one explicit `SubmitTurn(write_intent=WRITE)`; a separate Acquire is invalid.

### ADR-0035: Scope a Controller capability to one Run and defer atomic writer handoff

**Status:** Accepted

Gul's security policy assigns one distinct Controller capability to each Direct Session/Run pair and never reuses it across Direct Sessions. This is a Gul blast-radius decision, not a claimed universal Dolgorae invariant. Consequently no two Gul-owned Runs share a Controller, and same-controller writer handoff is unreachable in v0.1.

Writer transfer between Gul Direct Sessions therefore uses provider Release followed by a separate provider Acquire. Gul presents the intervening unowned window honestly and implements no queue, reservation, or retry loop that would imply an atomic transfer. REQ-WRITER-004 keeps its ID and meaning and moves to Deferred State under owner `Deferred-Handoff`.

Rejected alternative: sharing one Controller per Workspace to unlock handoff. It would widen the blast radius of a leaked or lost capability from one Run to every session in that Workspace, and the atomicity it buys is worth little in a single-operator product.

### ADR-0036: Gate in-place write intent on provider access-policy transition support

**Scope amendment, ADR-0050:** first-release unsupported transitions produce a
typed blocker without offering continuation. The successor branch below applies
only after deferred E4-T4 is adopted; in-place safety remains required now.

**E2-T3 clarification:** this transition requirement applies to reader promotion.
A matching same-Run ACTIVE writer can accept explicit READ or WRITE under the
bounded best-effort admission rules below without acquiring new authority or
claiming verified effective access. READ does not release its writer.

**Status:** Accepted

Per-submission `write_intent` assumes one Run can serve both read and write turns. That depends on the provider's access-policy transition support, which is reported per profile as supported, unsupported, or unverified and which the provider may refuse for an existing thread.

Gul reads that state and branches: when it is supported for an existing thread, per-submission write intent stands; otherwise the session's access character is fixed after its first Turn and write continuation uses `CreateWriteContinuation`. A new destination is threadless and activates writing through its first `SubmitTurn(WRITE)`, not Acquire. An upstream transition rejection is a typed blocker naming continuation, never a retryable error.

### ADR-0037: Decode provider responses under pinned schemas and fail closed on unknown decisive values

**Status:** Accepted

Under the accepted ADR-0056 version scope, frozen public-v1 starts `GetCapabilities` with `RequestContext.protocol_version=0` and its minimum/maximum accepted range. Adopted public-v2 starts with protocol 2 and minimum/maximum both 2, including its first capability query. Gul selects only the explicitly supported version and required capability set and sends that admitted version in every later request. This version-scope synchronization preserves the frozen-v1 bootstrap and the already-adopted public-v2 contract. It validates the Dolgorae and protocol versions, descriptor and credential-schema digests, supported-method inventory, required features, event projection version, Interaction payload contract, and artifact/Interaction bounds before using the generated decoder. Successful wire decoding is not semantic compatibility. Unknown required enum values and malformed typed error details fail closed. Unknown optional data may survive only when the accepted Protobuf compatibility policy explicitly permits it; because Gul is not a transparent proxy, unrecognized data is otherwise discarded at the adapter boundary and never persisted or forwarded.

Run events follow the exact accepted v1 typed Protobuf contract. Each durable-event `oneof` is decoded with generated messages, validated projection stamp and identities, exhaustive variant handling, and an explicit full-update/partial-update/invalidate/follow-up/action-safety rule. Generated envelope decoding alone does not establish binding, monotonicity, or action safety.

Controller Interaction payloads follow the same fail-closed rule. The candidate typed `ControllerInteraction.payload` oneof is mapped exhaustively across command approval, file-change approval, user input, and unsupported variants; envelope/stamp, kind/variant, provider/local size, and per-kind allowlist validation precede every Interaction Card. Production card mapping remains blocked until Gate A publishes that exact form in a clean regenerated artifact set and Gate B pins it for Gul.

The operation, identifier, enum, error, and projection inventory is generated from the accepted upstream contract artifacts rather than transcribed, and a drift check fails when upstream changes. Every provider outcome maps to a stable Gul error code plus a closed provider action class of retryable, operator-action-required, user-choice-required, ambiguous-outcome, or blocked, so clients branch on classification instead of provider text. `SLOW_CONSUMER` is a typed gRPC stream error, not a `RunEventStreamEnd` enum value; `RUN_TERMINAL`, `SERVER_SHUTDOWN`, slow-consumer error, and other transport failure have distinct recovery rules.

### ADR-0038: Invalidate FileService from a bounded host filesystem watcher

**Status:** Accepted

**Replaces the open decision:** file-change refresh

FileService invalidation uses a bounded host filesystem watcher scoped to the verified canonical root, with explicit refresh retained as the fallback. Gul already holds direct read access to that root, so file freshness never requires the broader upstream operational event projection, and `minimal` remains the default projection with no Gul feature depending on `operational`.

The watcher is bounded in watched-node count, queue depth, and coalescing interval; events whose fully resolved real path lies within `.dolgorae/**` are discarded before any listing, status, or preview effect. Invalidation continues to work while the provider is unavailable, preserving FileService independence from LLM execution.

### ADR-0034: Store Controller capabilities as create-exclusive protected files

**Status:** Superseded

Controller capabilities live in create-exclusive owner-only files under a credential root inside application support, outside every Workspace root and every path FileService can resolve. That root is created owner-only, and startup refuses to run if it resolves inside a Workspace or under a FileService-reachable path.

This matches the provider carrier contract exactly. Gul prepares a protected destination, asks Dolgorae to create a new carrier there, verifies the returned location and public metadata, and supplies that carrier in the subsequent Run or continuation request. Every authorized call revalidates the carrier immediately before using it. Credential bytes and carrier paths never appear in browser payloads or gRPC metadata.

Rules the mechanism must satisfy: creation is exclusive and fails on an existing path; replacement is atomic within the same directory; the path is revalidated for owner, mode, file type, and containment immediately before each invocation; a symlinked, foreign-owned, or non-regular path fails closed; loss produces a typed blocker recoverable only through external reset plus verified adoption; successor and lineage runs receive their own file; buffers holding capability bytes are zeroized after use where practical; and diagnostics report only binding health.

Backup and restore are the operator's responsibility over that credential root, documented with the release notes. The accepted residual risk is that a capability sits at rest on disk protected by file ownership, file mode, and full-disk encryption rather than by the system keychain.

Rejected alternatives. Keychain as the primary store was rejected because every carrier-based provider call would have to re-materialize the secret into a temporary file, adding a disk-landing and cleanup-failure path, and because a freshly minted credential arrives in the protected carrier first. Plaintext ordinary SQLite and any location inside a Workspace or FileService-resolvable path were never options.

This decision is retained as history. Its protected-file direction remains, but its claims that Dolgorae creates Gul's credential and that Gul chooses a generic application-support root are replaced by ADR-0047.

### ADR-0039: Separate the Wails shell from the core and loopback listener

**Status:** Accepted, modified 2026-09-30

The Go core, ports, configuration, lifecycle, persistence, authenticated loopback HTTPS/ConnectRPC listener, Dolgorae supervisor, event aggregation, and FileService run as production `gul serve` without Wails. ADR-0013 governs the local certificate and native trust. The desktop shell is a separate task that either starts the same core in-process or attaches to the verified existing user-wide core, then adds WebView delivery and host-native affordances.

One core per user and data directory owns the singleton lock, loopback port, supervised Dolgorae child, and socket runtime. A second `gul serve` exits with an already-running result. Gul.app verifies and attaches to a healthy existing core instead of starting a second runtime. A loopback port occupied by an unverified process is a blocker, never an invitation to choose another port silently.

### ADR-0040: Register workspaces from a configured root allowlist as well as the host picker

**Status:** Accepted

Workspace registration accepts two paths: the host-controlled directory picker, and bounded server-side browsing restricted to a host-configured workspace-root allowlist. A remote client can therefore register a workspace without physical host access.

The original guarantee is unchanged: a browser still cannot submit an arbitrary absolute path. The allowlist is host-configured rather than client-supplied, is canonically resolved when loaded, and bounds every browse. No listing, existence answer, or error may reveal or resolve a path outside it, outside-root probes fail closed with an indistinguishable typed error, and the reserved provider-private subtree stays denied. An empty or unresolvable allowlist disables server-side browsing while leaving the host picker available.

This also removes registration's dependency on the desktop shell, which is what makes ADR-0039 useful rather than merely a reordering.

### ADR-0041: Use release tiers and require completion within the declared release scope

**Status:** Accepted, updated by E18-T1

Roadmap §8 declares the release scope. Every non-Deferred, non-Retired Task
in that range and its parent Epic must be Completed. An in-scope Release-tier
requirement needs an explicit promotion with evidence. An in-scope
Recommended-tier item needs a promotion or an explicit accepted-incomplete
decision. The Recommended set covers workspace-review extras with a
Release-tier fallback. A tier change requires an accepted ADR and Roadmap
change in the same review.

This rule scopes the release gate by requirement owner. DAG, row, owner and
uniqueness checks cover the entire roadmap and ledgers. At most one Task may
be active across the roadmap.

### ADR-0042: Record the accepted product identity and its rename history

**Status:** Accepted

The accepted product identity is Gul, with application `Gul.app`, helper `gul`, repository `gul`, bundle identifier `xyz.rootkernel.gul`, and the `Gul` application-support, log, and cache directories named in Required Specifications. This record exists because the identity changed twice without a decision record, which left the source-of-truth set unable to explain its own name.

The rename chain, recorded here as history only:

| Identity | Role | Disposition |
|---|---|---|
| Kkotge (꽃게) | Working identity of the superseded direct-Codex documentation baseline | Historical |
| Garibi (가리비) | Interim identity used by the originating rebaseline brief | Historical |
| Gul (굴) | Identity accepted for the 0.1-rebaseline | Current |

The identity was set by the product owner. Historical names carry no authority and MUST NOT appear in active normative text; this ADR and explicit provenance notes in the implementation memo are the only places they may appear, and only as history. The terminology gate is therefore refined rather than relaxed: a historical-name scan must return zero hits outside this ADR and those provenance notes.

`prompt.md` is user-owned input, is excluded from version control, and is not itself a contract authority. It may be revised with product-owner corrections; accepted effects must be promoted into all five source-of-truth documents, which then govern implementation.

Scope limit, decided deliberately: this record covers the Gul repository only. The upstream Dolgorae contract still refers to this class of interactive client by an obsolete name. No upstream change is requested as part of Gul's rebaseline. The E0-T7 contract inventory carries that as an annotation, and the annotation must never be treated as current identity evidence.

### ADR-0043: Use Dolgorae local gRPC over a supervised private Unix socket

The decision below describes the historical v0.1 transport. Gul v0.1.0 ships the verified Dolgorae v2 socket API described in Architecture §3.

**Status:** Accepted target; executable pin blocked

Gul supervises one process conceptually equivalent to `dolgorae serve --socket <private-path>`, connects through one reusable standard gRPC channel over that socket, uses unary RPCs for commands and snapshots, and maintains one logical server stream per live Run. No TCP, REST, remote, or production CLI fallback exists. Generated upstream messages stop at the adapter boundary.

The socket pathname lives below `~/Library/Caches/Gul/runtime/` in `0700` current-user-owned non-symlink directories outside every Workspace. Gul creates and validates the parent and chooses an unused absolute pathname. Dolgorae owns its gateway singleton record/lock, bind and `0600` chmod, stale proof and unlink, and graceful cleanup. Gul verifies the resulting socket but never creates, chmods, or unlinks the node. An active gateway without an accepted attach contract fails as `RpcServerAlreadyRunning`; Gul never takes over or silently attaches. The path is never stored in ordinary SQLite or exposed through ConnectRPC or Tailscale Serve.

Startup has a 15-second total budget and a 5-second readiness budget. Shutdown has a 10-second total budget with at most five seconds of unary drain. Crash restart uses 1/2/4/8/16-second exponential delay, a 30-second cap, ±20% jitter, and at most five starts per rolling 60 seconds; five stable minutes reset the budget. Protocol, identity, socket or ownership incompatibility stops retry. ADR-0055 M1.1, implemented by E15-T3, also supervises initial transient failure and waits through a five-minute cooldown before resuming restarts. Restarting the RPC gateway does not destroy Runs; Gul re-handshakes, refreshes authoritative state, resumes streams, and marks in-flight mutations outcome-unknown.

The Machine CLI remains available through an explicit diagnostic/conformance adapter only. Its supported schema is validated as a closed exact contract. It is not registered as a production Runtime Provider and is never invoked automatically after gRPC failure.

The accepted contract at Dolgorae revision `85a8862f784cc57701751d81a9e03bf7c5722818` provides the concrete Runtime, Run, Observation, Interaction, Writer, Controller, and Artifact method inventory, including unary artifact chunks and typed Run streams. Gate A closes publication and deterministic descriptor reproduction. Gate B pins that source and checked generated fixtures through dependency-lock SHA-256 `c4f91aa3e2add1093880684e5c96fdbb6239aef6a85261a0adf6b585e2db8863` and generated-lock SHA-256 `8a6a614a3a08c585f9a62f74095a0237d47feefba802e2dfa3ce13be5fbe0bf6`. At this historical acceptance, E2-T0 remained blocked until an executable, API version, capability set, typed-error contract, and live smoke evidence are pinned; this ADR is not evidence that runtime software is accepted or implemented.

E12-T1 supersedes that historical consumer pin for new implementation with immutable TASK-053 commit `21aefe5b2a8dc6fb18a58338090348b23d2f0a4a`, dependency-lock SHA-256 `8f52ae66e126f37013d7842b2113fc509d21af4e4fc465cecdbeef7e21619f01`, and generated-lock SHA-256 `6284064e720e2220d6960c42faef6a4c13292ce1327f44e00388dc52b2e17d4a`. The checked profile distinguishes 27 required methods from nine unavailable descriptor methods and retains the Machine CLI as diagnostic-only. This decision accepts reproducible contract tooling, not runtime implementation, executable qualification, or live compatibility.

The pre-release Go 1.27.1 toolchain rebaseline preserved that historical E12-T1 digest and
used generated-lock SHA-256
`96da1b0a5caeffac1bc9d387c4c4e4ee4159daf47e3877ed748d291be9bb5bc0`.
The generated Go header now records host protoc 36.2; the descriptor and
dependency lock remain unchanged.

### ADR-0044: Derive a closed Gul action set and activate threadless writing through the first write Turn

**Scope amendment, ADR-0050:** the first-release closed set is REQ-WRITER-008,
including Primary lifecycle and whole-session-close request/confirmation
eligibility, without a continuation action. Session revision/freshness is an
independent input; requesting close never proves closure. The earlier decision
below retains its original context rather than adding a second current set.

**Status:** Accepted

Dolgorae projections are authoritative state inputs, but they do not provide one Gul-authoritative `allowed_actions` list because they cannot know Gul session ownership, local credential health, browser operation state, or upstream compatibility. A single domain evaluator consumes those inputs and emits only the closed Gul action and blocker variants. Every button and mutation endpoint invokes the same evaluator immediately before action.

The evaluator's explicit typed input contract contains Run lifecycle, thread presence, active Turn, pending Interaction, control mode, execution lane, writer authority/generation, effective access and policy verification, profile capabilities and compatibility, access-policy transition support, background execution, requested/achieved assurance, recovery state and required recovery action, lineage, Controller binding health, Gul Direct Session ownership, unresolved mutation state, and provider compatibility state. Each is independently required even when another aggregate appears to imply it. It does not parse decision-critical strings; a missing, unrecognized enum, malformed, or string-only input produces `BlockedByProviderCompatibility`. Under ADR-0050 the first release has no successor or continuation action.

Under ADR-0050, `REQUIRED_CLIENT_ACTION_CREATE_WRITE_CONTINUATION` maps to a typed unsupported blocker in the first release. A shared-readonly write or unsupported access transition offers neither another source write nor continuation. A threadless dedicated Run requiring its first write offers `SubmitTurn(WRITE)`; valid existing-thread acquisition offers `AcquireWriter`; outcome unknown and recovery-required states block conflicts and offer only their typed reconciliation or recovery actions. E4-T4 owns any later continuation action.

For a threadless dedicated Run with `threadless_acquire_write=false`, `AcquireWriter` is unavailable. `SubmitTurn(write_intent=WRITE)` performs the first-write activation and only the accepted projection may confirm effective write policy and writer authority. Acquire remains meaningful only for an eligible existing-thread Run whose current projections and capabilities permit the transition.

### ADR-0045: Require provider timeline and artifact capabilities in v0.1

**Status:** Accepted

The Controller-safe Dolgorae timeline is the authoritative source for runtime conversation reconstruction. Gul may cache approved items for presentation but always reopens from a Run snapshot and timeline cursor, validates Run and Turn identity, merges provider chronology, and publishes one coalesced browser snapshot. Missing timeline capability is a compatibility blocker.

ArtifactCapability is required for large final responses, approval diffs, Controller-only review artifacts, and reconnect. Dolgorae's inline response and maximum-artifact bounds are provider wire capabilities; Gul's 256 KiB browser-inline threshold, preferred 256 KiB unary chunk size, and 64 MiB artifact cap are local presentation/safety limits. Effective download size is the smaller provider/Gul maximum. A provider-inline response above 256 KiB is not a protocol error and may be converted into a bounded browser presentation object. Every artifact still receives expected-length and SHA-256 verification, cancellation, authorization-sensitive classification, and inert safe rendering; its reference is opaque and never treated as a local path by shape alone.

### ADR-0046: Operate one shared core in desktop and headless modes

**Status:** Accepted

`gul serve` starts the same Go core, authenticated HTTPS/ConnectRPC service, Dolgorae v2 manager and engine, event aggregation, persistence, and FileService used by Gul.app. The manager can start the independent `dolgorae serve` daemon when absent and leaves it running on Gul shutdown. A user `launchd` agent may own it at login. Gul.app attaches to an already running verified core; otherwise it may start that core in-process while holding the same singleton lock.

Tailscale Serve is verified to target only the authenticated loopback listener, Funnel is prohibited, and the Dolgorae socket is never remotely exposed. Sleep/wake, browser reconnect, graceful upgrade, log ownership, and port collision share one lifecycle in both modes.

### ADR-0047: Gul locally creates Dolgorae-schema Controller carriers under the Dolgorae-owned root

**Scope amendment, ADR-0050:** use the advertised fixed-home carrier root and
validate its actual schema digest. First-release creation is for StartRun;
same-principal successor creation below belongs only to deferred E4-T4.

**Status:** Retired with the Dolgorae v2 cutover in Gul v0.1.0. This decision records the historical Controller-carrier contract.

The public Dolgorae API verifies Controller carriers but does not create them for Gul. Gul therefore owns `DolgoraeControllerCredentialStore` with `Create`, `Validate`, `ResolveCarrierReference`, `RemoveUnused`, and a same-principal successor operation. Dolgorae remains authoritative for credential meaning, binding, and authorization and verifies the supplied carrier before StartRun, CreateWriteContinuation, or another authorized call.

The store writes schema version 1 beneath `~/.dolgorae/controller-carriers/gul/<installation-id>/`. A credential contains a UUIDv7 Controller ID, `interactive_client` kind, stable trusted-local installation ID, stable trusted-local account subject ID, and 32 cryptographically random bytes encoded as unpadded base64url. Files are exclusive-create `0600`, parents are `0700`, no overwrite or symlink is permitted, file and parent are fsynced, and secret buffers are cleared where practical. Ordinary SQLite stores only a logical relative key; every authorized call derives and revalidates the absolute carrier for containment, owner, type, mode, and symlink absence.

A continuation receives a distinct Controller ID and capability at generation 1 while preserving the source `kind`, `subject_id`, and stable Gul `instance_id` individually. It also preserves the normalized principal `(kind, subject_id)` when subject ID exists, otherwise `(kind, instance_id)`; a matching subject never permits a different installation identity. Its credential identity and idempotency key are persisted before the first call and retained across ambiguous responses. One credential per Direct Session/Run remains a Gul security policy rather than a universal Dolgorae invariant. Operator capabilities remain prohibited. External Controller adoption is a Gul application workflow, not a credential-store capability. It requires host-controlled selection, local carrier validation/resolution, side-effect-free provider `VerifyController`, atomic binding replacement, and fresh Run including recovery/configuration, Writer, Interaction, and timeline reads as needed.

Rejected alternatives are a provider `CreateControllerCredential` RPC that does not exist, browser-selected carrier paths, generic Gul application-support storage, plaintext SQLite, workspace storage, and creating a fresh destination credential after an ambiguous continuation response.

### ADR-0048: Converge provider aggregates with ProjectionStamp before enabling mutations

**Status:** Accepted

Dolgorae Run events are notifications or partial projections, not replacements for every affected aggregate. Gul therefore treats the upstream event invalidation matrix as a mandatory minimum. Gul may add local presentation invalidations, but it may not remove a provider-required Run, Writer, Interaction, or timeline invalidation or required refresh.

Every cached Run, Writer, and Interaction aggregate retains the complete provider `ProjectionStamp`; timeline pages retain `captured_head_cursor`. An event records the minimum stamp or captured head that a later read must satisfy. A later stamp supersedes an earlier invalidation, equal complete stamps are compatible, and continually advancing state keeps the affected action disabled instead of combining revisions. A partial event may disable an action immediately but may never enable one until all required aggregates are fresh and compatible.

`RuntimeProjection` is therefore a Gul-composed presentation over independently validated aggregates. The action evaluator consumes the aggregate stamps, timeline head, and invalidation set in addition to the semantic provider state. On Gul or gateway restart all provider aggregates become stale until refreshed. Upstream cursor checkpoints remain separate from aggregate stamps and from Gul delivery sequences.

### ADR-0049: Retain operation-class-specific replay material instead of persisting prompts or secrets

**Scope amendment, ADR-0050:** StartRun is the sole first-release durable replay
operation. The continuation branch below is historical target context for E4-T4,
not a current replay-store requirement. Accepted prompt history remains separate
from all replay material.

**Status:** Accepted

Gul must survive a lost allocation response without minting a second Run, but it must not turn every user request into durable retry data. `StartRun` and `CreateWriteContinuation` therefore receive crash-safe exact replay. Before transmission Gul stores their bounded canonical non-secret request material in an exclusive owner-only `ProviderReplayStore`, persists its digest and logical reference with the operation attempt, and reuses the same idempotency key and Controller identity after restart. Exact carrier reconstruction uses role-tagged logical references rather than a single binding: StartRun records its destination credential-store key and expected Controller ID; continuation records the source Direct Session binding/source Controller ID plus the destination credential-store key/expected destination Controller ID. No absolute carrier path or capability is persisted. The replay file is removed immediately after authoritative terminal resolution. An unresolved replay file has a fixed v0.1 maximum retention of 72 hours, configurable only downward. Startup and at-least-six-hourly purges delete expired canonical material, mark replay unavailable, preserve the non-secret operation attempt as `OutcomeUnknown`, and use only the documented secondary authoritative reconciliation without minting a replacement key or silently repeating the mutation.

The replay store may contain bounded Controller instructions or handoff text that is part of the provider idempotency identity. It never contains Controller capability bytes, carrier or socket paths, protected Interaction input, a `SubmitTurn` prompt, or image bytes. It is outside every Workspace and browser/file-service surface and is absent from logs, metrics, traces, diagnostics, and the client event journal.

`SubmitTurn` supports application replay only while the original normalized request remains available in the same process. Gul does not durably retain prompts or images for replay. After process restart it reconciles through `GetRun` and the provider timeline and preserves `OutcomeUnknown` if acceptance cannot be proved. `ResolveInteraction` response bytes are never retained or replayed. Tokenless mutations are reconciled through authoritative reads rather than transport retry. Replay expiry never fabricates success, failure, or permission to issue a semantically new allocation request.

### ADR-0050: Adopt the released Dolgorae consumer profile and split mock from live work

**Status:** Accepted, 2026-09-20

**Producer authority:** Dolgorae `docs/specs/gul-consumer-v1.md`, contract ID
`dolgorae.gul-consumer/v1`. TASK-053 freezes its checked artifact revision; E12-T1
pins it in Gul without creating another independently editable source of truth.
The required profile has 27 methods: original 24, complete Timeline, and two
read-only aggregate/result queries. The full extended descriptor contains 36;
known methods are not automatically implemented methods. Historical E0 fixtures
are retained as old-pin evidence and do not satisfy this new contract.

Build core/UI/auth/persistence/files/history/approval/recovery against explicit
stateful fakes before release. Only E2/E9 depend on the exact released v0.1.3
artifact. Fakes can complete scoped Tasks but never count as live provider QA
or become production fallback. Real Gul acceptance does not gate Dolgorae release.
The roadmap now excludes Deferred Tasks from first-release completion.

The product session is a Dolgorae Orchestrated Session, with one retained Primary
Run binding and optional provider-owned Specialists. Creation uses explicit
orchestration_launch and a preprovisioned Policy. Profiles are global; carriers
use the advertised fixed-home root. Gul may observe children but holds no child
Controller and infers no membership authority. Typed aggregate reads provide
actual status/revision/counts and publicly discoverable Primary-owned results.
Do not replace those reads with private stores or model-generated text.

Prompt History is a mandatory separate user-only section over the full safe
provider timeline. Preserve original accepted text, stable identity/order,
expandable bodies, and Turn navigation through page/restart/close boundaries.
Identical text submitted separately remains distinct. Pending/rejected/unknown
attempts are not accepted history. History caches do not authorize automatic
mutation replay and do not relax protected-input or reasoning exclusions.

The product does not queue or steer ordinary input while the Primary Turn is active. Drafts
wait for an explicit send after terminal evidence and fresh eligibility; no
auto-send or auto-interrupt occurs. Current Interaction answers remain usable.
Whole-session closure uses root CloseRun to instruct the Broker to
settle owned Specialists. Gul confirms active interruption, shows closing until
confirmed, and preserves unknown outcomes. It does not loop over child commands,
roll back files, delete history, or stop unrelated/shared execution. Primary
Pause/Interrupt is not an aggregate-pause feature. Root Recover/Reconcile follows
provider-owned aggregate recovery when retained close intent requires it, with
fresh separate observations; it does not auto-resume paused work.

When owned work is active or typed background execution is UNVERIFIED, close
requires explicit interrupt intent and rejects `interrupt=false`. The Broker
settles those effects through the authorized root call. Background uncertainty
still blocks ordinary Submit, Acquire and Release; unknown mutation or owned-task
outcomes, stale observations and required recovery remain independent Close
blockers. A successful root call is not final closure until the fresh
aggregate read accounts for all owned work. Browser close and hide remain local.

WriteContinuation and Delete remain optional future capabilities. Existing
continuation safety constraints remain normative when that feature is later
implemented, but E4-T4 and continuation-only requirements are Deferred now.
Missing continuation never justifies in-place privilege promotion. Full Timeline
and typed required aggregate observations may not be deferred from this release.
A fresh session is always a new explicit orchestration launch and is never
presented as lineage continuation. The first-release action evaluator exposes no
Delete or WriteContinuation action even when those optional methods are present.

Browser APIs remain Gul-owned. DirectSessionService explicitly declares
ListPromptHistory, GetPromptHistoryItem, GetExecutionState and
ListSpecialistResults. Their page tokens, snapshot/item/operation references and
DTOs do not expose provider cursors or private identifiers. E1-T3 owns their
contract fixtures; E3-T3 implements passive state reads; E4-T5 implements
history/results. E4-T3 supplies the shared evaluator before E5-T1 enables the
complete CloseRuntime coordinator. Typed in-progress closure is never successful
termination; transport ambiguity is not proof of failure. E2/E9 retain real-
provider acceptance. REQ-RUNTIME-022's historical E0 evidence does not satisfy
REQ-CONSUMER-001's new E12-T1 pinning obligation.

The roadmap owns current lifecycle/order and its Active Task pointer must equal
the active row set. A canonical append-only permanent-ID registry preserves
retired/reserved identities without becoming a second status authority or fixing
the total task count. Negative tests must reject a mismatched pointer and removed
retired IDs, including removal from the current registry against retained history.

Rejected alternatives: browser-only history; redefining a partial timeline as
complete; private-provider access; implicit prompt queue; per-child close loops;
and coupling all Gul development or provider release to actual integration.

### ADR-0051: Keep Podway visualization strictly read-only

**Status:** Accepted, amended for E22

Gul observes Podway through public CLI JSON on an exact contract pin. Podway
owns the pinned FSM and its execution facts. Its single cursor has one active
attempt and at most one selected group execution. Gul keeps execution
identity, change markers and freshness distinct from session identity.
Duplicates and reconnect preserve the observed values.

The v0.2.19 manifest digest binds the twelve generation-2 read schemas and
the static error table. For `history dag`, the CLI runner checks each page
against the selected session, session revision, scope and definition digest.
It joins the original UTF-8 fragments and checks their projection digest
before parsing. A stale page token starts the same query again from its
first page within the original deadline. Failed reads retain the previous
complete snapshot.

Invoke and SSE use the same eleven remote DTOs, which keep native page
tokens, private refs and item values on the Mac. Both browser origins omit
mutation templates, allowed actions, recovery and guidance operations.
Allowed remote Podway display text retains its surrounding text when Gul
redacts an absolute path.

Gul's UI, backend and API forbid FSM editing, jumping, skipping,
force-completing, rerunning and count resets. A user may request changes in an
ordinary prompt judged by the executing LLM under Podway rules. Actual Podway
state alone updates the view. Chat, history, approval and close remain
available when Podway is absent. REQ-PODWAY-001..004 belong to E22-T1..T4.

### ADR-0052: Execute complete Epics without cross-Epic interleaving

**Status:** Accepted, 2026-09-21

Master requested a roadmap that can be delivered through one Aquarium
`epic-handler` invocation per Epic. The previous Task DAG was acyclic, but E12
spanned contract pinning, later stateful fakes and final application acceptance.
E1 needed E12-T1 while E12-T2/T3 needed E1 and later feature Epics. Contracting
that Task DAG to whole Epics created a cycle. E8 also appeared in separate early
and late passes. Reordering the summary alone would not fix execution.

Keep E12-T1 as the contract-pinning Epic. Retire unstarted E12-T2/T3 without
removing or reusing their identities. Allocate E13-T1 for stateful provider
scenario fakes and E14-T1 for assembled pre-release application acceptance.
E1 closes on its core/port/schema/persistence/bundle/shell foundation without
requiring E13 or later features. E13 closes on independently driven provider
scenarios, not application flows that do not yet exist. E8 delivers authentication
and packaging together after the UI. The roadmap owns the exact current order,
Task membership, external entry gates and completion rules.

This changes evidence ownership, not product scope. Full authenticated host and
bundle acceptance belongs to E14, shell singleton/verified attach and installed
PWA behavior to E8, and actual headless provider assembly to E2. Complete API
assembly belongs to E14; no-duplicate-mutation behavior belongs to E5. E1 still
implements its reusable foundation and contract tests. A contributor Task cannot
promote another Task's complete requirement by citing its partial implementation.
REQ-CONSUMER-002 covers the provider fake harness; REQ-CONSUMER-004 explicitly
owns the application acceptance formerly bundled into its fake requirement.

Before authentication is implemented, production product access remains denied.
Isolated test principals are never a bypass, and fakes remain explicit test
injections rather than automatic production fallback. No remote deployment or
real-provider readiness is inferred from a foundation or feature test.

Every first-release Epic closes before the next begins, including its own audit
and required evidence. Deferred E4-T4 and Retired IDs are excluded from current
Epic membership and release completion. Current E4 may complete without future
continuation work. Shared dossier links are owned per Epic; a closeout removes
only its own reference and retains the file until the final consumer closes.

Structural validation must reject interleaved first-release Epic blocks and a
summary order that disagrees with the Task blocks, in addition to existing
Task-DAG, lifecycle, identity and requirement-owner checks. This does not claim
semantic acceptance or verify producer release status.

Rejected alternatives: asking the operator to suspend/resume partially completed
Epics; changing only the summary order; deleting or reusing old Task IDs;
combining the entire application into one oversized Epic; or weakening security
and actual-provider acceptance to make an earlier Epic appear complete.

### ADR-0053: Use a compatible system Buf for contract checks

**Status:** Accepted, modified, 2026-09-21

Resolve Buf from the system `PATH` for linting, descriptor-set construction, and
additive breaking checks. ADR-0054 replaces this decision's former `<2.0.0`
ceiling with a `>=1.66.1` host minimum and treats protoc `35.1` as a host minimum.
Language-client generators remain exactly pinned in project manifests.

The checked descriptor was reproduced with Buf 1.69.0 and remains subject to a
byte-for-byte comparison. Every Buf check remains mandatory, and a different
descriptor fails closed regardless of the accepted host version. The Gate A
record that Buf 1.66.1 passed is evidence of that completed run, not a current
exact-host requirement.

### ADR-0054: Pin Go and separate other host minimums from project pins

**Status:** Accepted, modified 2026-09-24

Go remains exactly pinned at `1.27.1` until an explicit toolchain upgrade. Other
host executables use minimum versions with no upper bound: Wails
`3.0.0-beta.8`, Node `26.7.0`, Bun `1.4.2`, Buf `1.66.1`, protoc `35.1`, Git
`2.39.0`, and macOS `14.0.0` on arm64. Newer non-Go host versions do not fail
the host check solely because their version differs.

The Go pin changed from `1.26.6` to `1.27.1` on 2026-09-24. Both Go modules,
the host check, fixtures, and checked generation outputs use the new pin.

Project Go and Bun manifests retain exact dependency and code-generator pins.
Contract generation invokes those project-owned generators instead of unrelated
PATH copies. Every newer host tool must still pass compilation, tests, schema
validation, and byte-for-byte generated-output checks. This preserves reproducible
project output without making a developer install an older compatible host tool.

This decision amends ADR-0001 and ADR-0053. Historical completed-run evidence and
the exact versions recorded for those runs remain unchanged.

### ADR-0055: Rebuild Gul around operator scenarios and per-session state

**Status:** Accepted on 2026-10-09; network and executable-admission relaxations
remain pending the separate confirmations in dossier Section 3.3.

**Context:** Master's hands-on use and the revised rebuild dossier identify
unusable flows despite legacy component/fake acceptance. Existing completion
evidence retains its original scope. It does not qualify the rebuilt product.

**Decision:** Register one E15 with twenty sequential members and use
[GUL-REBUILD.md](todo/GUL-REBUILD.md) as its implementation dossier. The roadmap
owns identities, dependencies, status and the active slot; M checklists record
technical progress. Retire E9 without declaring it complete. Its integration,
security and device/release requirement owners move to E15-T18/T19/T20.

Rewrite the frontend for Korean phone-first use and replace the global session
reconciler with per-session actors and typed incremental v2 delivery. Preserve
authentication, protected Controller carriers, FileService containment, host
and generated public-gRPC provider boundaries. Dolgorae v0.1.3 remains unchanged.
The provider's revisions, capability checks and same-key request identity fence
mutations; failures block the affected action/session. OPERATIONAL events may
supply allowlisted commands/changes/usage, with MINIMAL fallback and no reasoning.

Persist user drafts and bounded conversation content under the storage classes
in dossier Section 5.1. Attempt records retain non-secret identity/digest only.
Unknown Submit recovery after restart is user-initiated, uses the original key
and digest-checked material, and never matches prompt text to timeline entries.
A manual resolution is the user's decision, not provider-confirmed acceptance.
Protected Interaction input is never stored or automatically replayed. StartRun
keeps its bounded owner-only replay store and expiry policy.

**Supersession:** Required Specifications Section 1.1 adopts dossier Section
5.4's complete invariant and requirement amendment lists for E15. This amends
the relevant presentation/storage/event/recovery targets in ADR-0013/0014/0019,
ADR-0025, ADR-0044, ADR-0048 and ADR-0049, including per-session rate limits,
checkpoint identities and advisory eligibility. Unchanged security/provider
constraints remain binding. Pending network/binary changes do not relax the
current Serve or released-artifact admission rules before confirmation.

**Delivery and acceptance:** Preserve/restore and isolate first, grow engine
and minimal UI together, prove S7/S9 before cutover, check the iPhone and real
binary, rehearse rollback, obtain live cutover approval, then expand features.
Migration 13 is additive; migration 14 removes legacy storage only later.
The T4 read candidate keeps v1 routes mounted while adding v2 reads to the
checked bundle. Each version upgrade first publishes a private no-overwrite
VACUUM INTO backup. Legacy unknown submits have no reconstructable replay
identity and enter manual resolution. Carrier/socket paths remain memory-only;
accepted conversation content and redacted activity have separate tables.
Rollback restores Gul-owned data only, leaves provider state in place and
requires pre-cutover carriers to retain their digest, owner and permissions.
Tags, commits, installation, Serve, real-gateway use and live cutover retain
the dossier's approval boundaries.

Prepare consolidated documents/tests in E15-T17. Retain the five SOT documents,
registry, deferred-feedback owner, checks and Podway Procedures until the final
whole-Epic audit, Master acceptance and closeout record are complete. Then
promote the replacement authorities with retained history and feedback before
removing obsolete management files. Qualification and release declaration remain
separate; release guards include E15 completion without making T20 require its
own Epic's prior closeout. Unchanged Deferred work stays outside the denominator.

E16-T12 implementation note: the final destructive migration is 20, after
feature migrations 15..19. Applied migration bytes and transforms remain fixed.
Browser v1 and the replaced service packages are removed in the candidate;
supported frozen-provider reads and accepted legacy records retain their own
validators. This implements the accepted rebuild without changing lifecycle
authorities, qualifying a deployed pair or authorizing production cutover.

### ADR-0056: Adopt public v2 and qualify the joint release before cutover

**Status:** Accepted on 2026-10-10 by Master for the documentation amendment;
Task execution remains stopped after E15-T4.

**Context:** Dolgorae's 2026-10-10 alignment request targets v0.1.4 with Gul
v0.1.0. Its provider baseline is `c1edeb17b9046a75bd8d31f67e9de934d89ed05a`;
Gul's committed T4 baseline is `2db9c4f12f88d5ee36810377248efcaf9bf4110c`.
TASK-068 has not published the successor package. This approval establishes
required behavior and ownership. The checked contract, runtime support and
joint QA remain pending.

**Decision:** Consume modern caller-workspace Runs/Sessions, Markdown Role and
policy provisioning through generated public v2. Keep provider `public.v2`
separate from browser `gul.v2`. TASK-068 owns exact schemas, clients, policies,
effect/error tables, limits, fixtures and lock digests; TASK-069 owns agreement.
Preserve frozen v1 artifacts and supported accepted legacy records. No CLI or
private-registry production fallback is allowed.

Store creation choice separately from observed access. Persist immutable
creation/submit intent before effects; use authorized original-key operation
lookup before replay dependent on current files. A replay receipt proves
acceptance, not completion. Per-method and attempt-context effect classification
distinguishes Rejected, RetrySameKey, Unknown and RecoveryNeeded. User decisions,
changed payloads and identity conflicts cannot resolve an earlier uncertainty.
Legacy annotations remain non-authoritative where no supported lookup exists.

The follow-up planning review binds submission cleanup to a non-reused draft
revision. T5 owns `expected_revision` CAS saves, explicit conflict UX, atomic
consumed-version binding, separate immutable replay material and acceptance
cleanup only if that version is still current. Newer drafts and attachments
referenced by current drafts or unresolved attempts survive delayed acceptance,
lookup and restart. Edits cannot resolve provider uncertainty or authorize a new
key. T5/T7/T18 verify the five draft regressions in dossier Section 5.1.

Heartbeat heads are advisory. Preserve refresh masks, commit each timeline page
under an independent bounded budget and retain snapshots/cards/aggregate during
history degradation. Use checked opaque latest/forward cursors and byte bounds.
Persist safe activity only after canaries; keep protected answers out of storage,
replay and push. Results require complete length/digest and provenance/gap checks.
Close observes one retained operation and follows named recovery. Interrupt is
an acknowledgement; non-progress creates attention without invented completion.

Register E15-T21 after T4 and before T5 for package adoption and owned G4
corrections, foreground watch allocation and bounded local storage queries.
Viewed sessions preempt background watches within the six-stream cap; background
priority/fairness retains bounded observation under sustained foreground use.
T7 tests full-pool focus changes and T8/T20 measure ten minutes after warm-up:
public-event availability to visible paint within 1 s for foreground answers/
approvals and 2 s for command start/completion, with three clients, ten sessions
and at most six distinct viewed sessions. Excess demand has explicit degraded
freshness. TASK-069 must agree event timing origin/clock correlation and qualified
watch cancellation/resume. Direct subject-scoped Get and query-bounded previews
also require accumulated closed-history measurements; current query structure
is an observation, not a measured latency failure.

Applied migrations, including migration 13, keep their statements and digests.
Feature owners append additive changes; T16 assigns destructive cleanup after
them, without reserving version 14. Upgrade/restore checks cover v12 and v13,
preserving backups, accepted identities, unresolved attempts and carriers.
T4 remains Completed. T10 retains isolated deployment/use checks;
production cutover moves to a separately approved release handoff after T20,
Epic audit/closeout and Gate D. The active slot remains empty. Existing
Post-release labels refer to the v0.1.3 predecessor, not a v0.1.4 release gate.

Production admission requires the exact released version/contract and retains
strict executable-hash mode. Early native tests use a distinct checksum-bound
isolated RC profile. T7 owns the actual-Gul native harness; T14 owns production
admission. After contract agreement, both teams develop independently. Early
smoke follows TASK-079; TASK-088 runs the complete pair; TASK-089 and Gul's
release owner bind final artifacts, contract/runtime/harness pins and QA.
Both owners confirm readiness before either publication. Changed source,
configuration, contract or artifact bytes invalidate affected evidence.

T9 performs early isolated packaging/recovery rehearsal. T20 requires TASK-087
and the exact final candidate, requalifies that rehearsal and jointly qualifies
with TASK-088, providing results to TASK-089. TASK-089 completion is not a T20
entry prerequisite. Final T20 acceptance includes a separately approved bounded
real-account creation/work/approval/result/follow-up/normal-close flow using the
exact final artifacts and contract. TASK-088/TASK-089 coordinate its evidence;
account, deterministic native fault/24 h soak and device usability remain separate.
The actual-Gul/actual-Dolgorae/pinned-native-Codex loopback Responses harness is
retained, and a 24 h paid-model run is unnecessary. Agreement on provider timing,
watch behavior and final account-evidence handoff remains pending; Gul draft CAS,
query shape and migrations add no provider wire fields.

**Supersession:** Amend ADR-0055's v0.1.3 retention, creation/replay, draft
ownership, migration numbering, observation, twenty-member order and pre-expansion
cutover decisions, and the provider-first release targets in ADR-0041/0043/0050.
Keep completed history and unchanged
authority, secrecy, containment and review requirements. The amended dossier
and Required Specifications bridge govern E15 Required State. Network, native
execution, account, device, installation and publication approvals remain
separate. Gul-owned restore never restores provider state or promises provider
downgrade or old-binary readability of successor state.

### ADR-0057: Complete whole Epics through five sequential repository phases

**Status:** Accepted on 2026-10-10 by Master for planning/documentation only;
Task execution remains stopped after E15-T4.

**Context:** E15 combines completed foundations, T21 adoption/corrections and
future product qualification. Partial T21 acknowledgement and concurrent T20/
TASK-088 execution prevent a whole-Epic handoff. ADR-0052's complete-Epic rule
requires distinct locally completable scopes and immutable identity allocation.

**Decision:** Retain E15 with completed T1..T4 and Planned T21. Preserve every
registry entry and required original row. Retire unstarted E15-T5..T20 as
Historical records, explicitly map their unchanged scope/predecessor allocation
and append E16-T1..T16 for the complete product. E15 retains foundation audit/
acceptance/closeout; E16 owns all product, integration/security, recovery,
performance, device and soak obligations. No ID is renamed or reused.

Execute five phases with four repository handoffs: Dolgorae EPIC-018 closes
TASK-067/068; Gul E15 adopts/pins/generated-gRPC/fixtures/corrections and closes;
Dolgorae EPIC-019 starts TASK-069 from E15's completed package, then EPIC-020,
EPIC-009 and EPIC-021 close with a fixed runnable candidate; Gul E16 implements
and completes its campaign/closeout; Dolgorae EPIC-022 independently verifies
through TASK-088 and completes release handoff through TASK-089. E15 does not
wait for TASK-069, runtime implementation or final campaign. E16 enters only
after E15 closeout, Gate A and the complete Phase 3 candidate/capabilities.
Gate B is early native validation inside E16-T3, with no repository switch.

Preserve G4-1..7, draft revision/CAS and conditional consumption/cleanup,
immutable replay and original-key lookup, both attachment reference classes,
foreground preemption/fairness within six streams, direct bounded queries and
append-only migrations including unchanged migration 13 and v12/v13 upgrades.
E15 proves its corrections against qualified fixtures; E16 supplies actual-runtime
proof. Completion never advertises a capability exercised only by a fixture.

Build intended Gul v0.1.0 before E16-T16, retain the exact tested bytes and run
all Gul-owned final QA against the fixed Phase 3 provider. Use actual Gul,
actual Dolgorae and pinned actual Codex app-server backed by scripted loopback
Responses, separately authorized bounded real-account create/work/approval/
result/follow-up/normal-close, and separate device/network/reconnect/recovery/
performance/24 h soak evidence. Scripted Responses do not make Codex fake;
a full paid-model soak is unnecessary. E16-T16 and E16 close without waiting
for TASK-088/089 or Gates C/D.

The completed Phase 2 handoff binds exact package/source/generated-client/
fixture digests, scoped tests/reviews and scenario owners for TASK-069. Phase 4
binds exact provider/Gul source revisions and artifact/package checksums,
contract/runtime/harness pins, scenario/final QA results, execution conditions
and independently inspectable redacted provider observations for TASK-088.
Dossier Section 0.2 owns both manifests and tracked promoted-evidence retention.
No partial receipt or active Gul Task substitutes for these completed outputs.

Gate C remains pending until Phase 5 TASK-088 accepts independent exact-pair
verification. Gate D requires TASK-089 and both release owners, Dolgorae
core/provider QA, release-scoped Aquarium and Podway compatibility/acceptance,
the pair campaign and remaining final QA/artifact checks. Unresolved later
release gates do not block E16 campaign entry or closeout. Gul gains no Aquarium
orchestration/judgment, Podway progression authority or Podway UI.

Changed provider candidates require explicit impact assessment and affected
integration requalification. Gul changes require recorded corrective work, new
candidate identity and requalification. Explicitly amend a defect's corrective
sequence; never mark unmet work complete or silently interleave Epics. Phase 5
normally reuses the completed Gul artifact without reopening its final Task.
E15 closeout keeps the shared dossier and lifecycle authorities for E16; the
prepared M7 transition occurs only after final E16 audit/Master acceptance/
closeout, retaining history and both handoff packages. Isolated deployment and
post-closeout/Gate-D production cutover remain separate approved operations.

**Supersession:** Amend ADR-0056's partial-acknowledgement/concurrent-campaign
schedule and single E15 allocation, retaining its functionality, corrections,
verification and identity safeguards and ADR-0052's whole-Epic principle.
The matching Dolgorae membership/sequential-verification amendment and qualified
package/candidate remain external prerequisites, not evidence supplied by this
Gul plan. Existing execution/review history is unchanged; the active slot is None.
This amendment authorizes no product execution, commit, native/account/device
run, installation, release or publication.

#### 2026-10-16 H1 correction amendment

Master approved planning for Dolgorae's separate release-proof correction.
Within Phase 3, corrected H1 delivery precedes Gul's exact package selection,
affected contract/foundation checks and delta H2. Dolgorae independently accepts
the Gate A delta before returning to EPIC-020 and completing H3. Gul starts E16
development after that complete provider handoff. The correction is an explicit
exception to the four normal handoffs and requires no concurrent active Tasks.

Before repinning, bind the exact package and a registered Gul correction unit
with its owning Epic/Task, verification and commit attribution to an authorized
execution envelope. This plans later registration; it allocates no ID now and
does not reopen E15 or bypass E16's entry gate. Complete the bounded Gul work
before waiting for the producer; delta H2 transmission needs explicit broker scope.

Keep release as S and use Dolgorae's settled member-release proof for the changed
JSON branch. Public-v2 RPC/wire shapes and Gul UI remain unchanged by this
correction; Dolgorae owns durable release state and proof validation/projection.
Confirm that premise by comparing original/corrected lock inventories and local
generated outputs, including descriptor admission, keyed-method policy and digest
domains. Unexpected changes require impact assessment before adopting them.
Evaluate JSON fixtures with a Gul contract-only Python JSON Schema check and
locked dependencies under `make contract-check`; no product/runtime proof reader
is introduced. Dossier Section 0.2 owns its branch coverage and result evidence.
Retain the original H1/H2 and completed E15 history. Keep the current pin until
corrected H1 is delivered and selected. Original Gate A and acceptance of later
foundation or contract bytes remain distinct. Dossier Section 0.2 owns the
delivery checklist.
This approval changes documents only; corrected package bytes remain pending.

The 2026-10-17 execution approval registers E17-T1 for the separately delivered
corrected source `0927cbf87b0a3ba37c8509016c99f14c3f9f3c29` and lock
`5900393481ed200c6ef4eadab96b034d679f3e4cc6b0d42b764c4211c94a862a`.
This applies the correction amendment without reopening E15. It authorizes Gul
adoption, checks, Independent Review and delta H2 preparation without Podway;
Master subsequently accepted the tests, documentation and implementation and
authorized completion and broker transmission. No product wire or UI change is
introduced. TASK-092 and complete H3 still precede E16.

## 6. SVG preview decision

### ADR-0018: Select SVG preview policy

**Status:** Accepted

**Deadline:** E6-T2

Gul renders SVG as escaped source text only. It never passes SVG bytes to an
image element, document frame, or same-origin active renderer. This keeps
script, external resources, and active links inert without a sanitizer or host
rasterizer. A different policy requires a new accepted decision and security
fixtures. Direct same-origin rendering is rejected.

## 7. ADR migration matrix

| Old area | New disposition |
|---|---|
| ADR-0001..0003, 0012, 0013, 0015, 0017, 0018, 0020 | Retained with Gul naming or minor boundary clarification. |
| ADR-0004..0008, 0010, 0016 | Explicitly superseded; historical meaning preserved. |
| ADR-0009, 0011, 0014, 0019 | Modified for provider-owned workspace identity, private-root denial, writer state, and two event layers. |
| ADR-0021..0028, 0030..0033 | Accepted runtime-boundary decisions; ADR-0029 is superseded by ADR-0043. |
| ADR-0034 | Superseded by ADR-0047; the protected-file direction remains but credential creation and root ownership changed. |
| ADR-0035..0038 | Rebaseline-review decisions closing gaps found against the upstream public contract: Controller scope and deferred handoff, access-transition gating, forward-compatible decoding, and watcher-based file invalidation. ADR-0038 resolves the former file-change-refresh open decision. |
| ADR-0039..0041 | Rebaseline-review decisions on delivery order and governance: the shell is separated from the core and listener, workspace registration gains a configured root allowlist, and release tiers plus a complete-task release gate replace the former all-or-nothing ledger with a gate that `Planned` cannot pass. |
| ADR-0042 | New record for a change that had none: the product identity and its two prior names. Scoped to this repository; the upstream contract's obsolete client name stays an inventory annotation. |
| ADR-0043..0046 | Accepted local-gRPC transport, closed action evaluation, required timeline/artifact, and shared headless/desktop lifecycle decisions. Exact upstream executable/release qualification remains E2-T0. |
| ADR-0047..0049 | Accepted caller-owned Controller carrier, per-aggregate projection convergence, and operation-class-specific replay-material decisions. |

### E2-T0 released contract qualification

E2-T0 release qualification (2026-10-02): the published v0.1.3 source is
`07dc31331d03aae9ed7c0c862a0cbe8a5184024e`. The current dependency-lock SHA-256
is `223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a` and generated-lock SHA-256 is
`912c2e1b530efe176fdc5f953217f55c1812a77cbe5425ccb25965fb1130fbd6`. The earlier E12 pin remains historical evidence.
E2-T1 applies the accepted public-gRPC boundary to ordinary host
startup and implements supervised gateway, read budgets and safe diagnostics.
E2-T2 implements ADR-0047/0050 in the protected local store, per-call transport
validator and trusted host adoption workflow. SQLite schema 10 records public
identity and generation separately from the exact schema-v1 credential.
The local parser requires exact root and optional launch property names.
Controller Interaction Card checks belong to the common aggregate refresher
so adoption failures remain blocking through reconnect and runtime reassembly.
The fixed Gul subtree is derived from the released home-root locator and client
pattern. Local identity checks supplement public `VerifyController`; they do
not grant provider authority. E2-T2 is complete for its carrier/adoption scope. Actual
session-action acceptance remains E2-T3-owned.

E2-T3 corrects consumer admission against unchanged published v0.1.3.
Declared UNKNOWN/UNVERIFIED policy with requested and achieved
BEST_EFFORT_PERSONAL_ALPHA permits explicit READ under fresh idle owned state,
threadless first WRITE through SubmitTurn, and subsequent explicit WRITE with
matching same-Run ACTIVE Writer authority. Existing-reader acquisition still
requires verified transition support. Release retains matching authority and
quiescence without requiring verified access. Gul displays `Policy unverified`
and preserves all provider stamps, generations and policy facts; READ neither
releases a Writer nor promises a read-only sandbox. Missing or unrecognized
facts, failed policy and higher-assurance unverified requests remain closed.
Root Close uses explicit interrupt consent for typed UNVERIFIED background under
fresh aggregate, Controller, capability, outcome and recovery guards. It does not
relax ordinary Submit, Acquire or Release eligibility and confirms closure only
from subsequent whole-aggregate observations. A Writer recovery blocker owned
by this root remains independent of background consent; another Run's Writer
recovery does not block an unrelated root Close. Primary Interrupt retains the
session and dispatches one revision-fenced public RPC after explicit consent.
Its durable attempt has no replay authority; matching terminal evidence may
settle observed state without asserting success of a lost receipt.
The first T3 review requested these admission/execution corrections and
post-close/restart public result/artifact qualification. The corrected candidate
passes the related-package race checks, serial facade, published Go suite and
complete published-provider Chrome campaign. Corrected-target independent review
confirms all original T3 criteria and the three corrections, with no remaining
finding. T3 Current State is accepted within the published-provider/native-fake
scope. The audit of the committed E2 target and independent native review confirm
E2-T0 through E2-T3 against these accepted boundaries. E9 retains live execution,
broader provider/Worker faults, security and device/deployment qualification.


The 2026-10-04 whole-E2 review reopened E2-T1's REQ-RUNTIME-017
acceptance for missing delayed-readiness and termination-grace fixtures.
The implemented lifecycle policy remains unchanged. Deliberate boundary
fixtures and the local-list-after-provider-loss correction pass fresh race,
serial and published Go checks and independent review. E2-T1 is Completed
at this correction checkpoint; the implementation memo records its scope.
The owning correction is committed as `dc090a3`. Complete whole-Epic re-audit
and second independent review confirm all E2 requirements and seams; E2 is
Completed after its separately authorized documentation closeout.

E15-T21 implementation note under ADR-0056/0057: completed EPIC-018 supplies
H1 source `55ba623fce231192226d29ba718153e18b6644a3` and lock SHA-256
`4af0ff5ee310d25564541004a4a45ffd600e4a1ca1c0bacfa986ba8cac80f049`.
The [H2 handoff](handoffs/E15-H2.md) preserves frozen v1 contracts and all
three-consumer acceptance owners. Append migration 14 for foundation state and
query indexes; preserve migration 13 bytes/digests. Contract availability grants
no runtime support; TASK-069/Gate A, H3 and the E16 runtime campaign remain separate.

E15-T21 retains the v1 dependency-lock SHA-256
`223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a`.
The combined v1/H1 generated-lock SHA-256 is
`69e6264aa8d2443a4714b22c934aaf1aa3fbe0c3334277b59226f1914f248ffd`; this adds checked v2 clients without changing
the historical v1 source pin or qualifying a v2 runtime.

E16-T16 amendment under ADR-0056/0057, approved 2026-11-17: adopt producer
checkpoint `28b7f74377c31b0655468e08d238eeffb9d6dfee` as a distinct isolated
qualification selection, preserving original H3 and the published ledger.
New creation accepts public Compatible or Unverified Profiles meeting the
producer's Codex >=0.169.0 floor, dedicated lane, current catalog and unchanged
capture/blocker checks. Expose Unverified without a new consent checkbox or
per-version/hash runtime registration. Existing accepted bindings keep recovery
and Close authority independently of this creation floor. Producer success is
adoption input; actual new-pair Gul/browser evidence and all unsuspended
original campaign duties remain due. No Task/Epic completion, formal H3
replacement, H4, account/24h authority, install or release follows from adoption.
Commitments from 2026-11-17 remain preserved historically; on 2026-11-25 Master
approved raising the new-creation numeric floor to Codex `>=0.172.0` (dropping
lower versions for new creation while retaining accepted bindings' recovery and
Close authority) and re-pinning the default H3 candidate selector to EPIC-024 /
TASK-098 `dolgorae-gul-e16-h3-3d3355e8481e` (`3d3355e8...`, commit `4d69005f...`,
superseding intermediate `819dd50c...` and retaining
`dolgorae-gul-e16-h3-8fb6a3578ae3` as the prior H3 baseline).

Master separately approved current-Mac private desktop qualification for this
successor selector alone. Preserve all identity/isolation guards and other-mode
refusals. Verify the new owning desktop's native pickers on a fresh identified
app and bounded packet; attached-headless evidence cannot substitute. Retain
CompleteSetup's connection-URL requirement and the ordinary no-flag S1 gap.

### ADR-0058: Adopt the Aquarium cockpit

**Status:** Accepted in E18-T1

Gul is the single Aquarium frontend and login. It routes operations and
projects observations over registered, versioned public tool contracts.
Tools own their data, rules and effects. Gul uses public CLI JSON for
CLI-only tools, same-user service transports where declared, and typed refs
for cross-tool links. Tool snapshots remain in memory. One tool's absence
makes its own area unavailable.

Gul enforces the allowlist, verified origin and remote scope at the server.
Untrusted content runs outside Gul's origin. Step-up expires after five
minutes on a test-injectable clock (D47). Gul checks it before dispatching
remote Dolgorae `protected` interaction answers (D48). The Mac-local path
follows its existing policy.

D32 preserves Dolgorae executable discovery, detached startup when absent and
the built-in v2 client. Gul never terminates `dolgorae serve`. Dolgorae
EPIC-037 (describe and manifest) is optional. Under D33, Gul never spawns,
signals, kills or supervises another tool's service or uses a LaunchAgent to
manage it. It may forward a confirmed, stepped-up Mac-local `admin_config`
request for the tool to carry out.

D24 puts the shipped v2 baseline first. Under D49, E18-T1 owns the shared
bridge, E18/E19 requirements and the four Podway requirement transfers. Each
E20–E33 Epic's first Task owns its detailed area requirements and contract
changes. The [interface set](aquarium-interfaces/README.md) and
[Initiatives](initiatives/README.md) define the shared contracts and
cross-tool acceptance.

#### D51 addendum, CLI handshake policy

Interface Set Rev 1.5.0 specifies per-read targets, unique `(route, command)`
bindings and closed schema variants. Gul intersects the selected declaration
with its registered schema policy and requires the tool's full required read
set. Target-less commands and the handshake probe run in `/`, after checking
the absence of `/.git`. Invoke and SSE retain the requested Workspace for
access checks and event scope.

Gaori Checks requires `runs list`, `runs show`, `excerpt`, `runs stats`
and `runs estimate`. A producer may declare `stats` or `estimate` as
the native command. Each required read must declare `remote: true` and
match both `PinSchemaRange` and an exact Gul envelope schema with a DTO.
`runs list`, `runs show` and `excerpt` require `target: "repo"` or
omission. Stats and estimate may also declare `"none"`. Targeted reads
take `--repo` with the verified physical checkout and use worktree
identity for caching and health. An absent or incompatible read
makes the registration incompatible. Gaori's flat stats and estimate
schema values are valid only inside their matching I4 envelopes.

Mulgae Watch requires `runs list`, `status`, `inspect` and `findings`
under the registered schema range.

#### D50 addendum, Dolgorae runtime opt-out

Each omitted Dolgorae switch defaults to true.
Only the verified Mac desktop shell can save the two switches. Gul applies the
new mode after a successful configuration revision check. Manual mode probes
the verified local socket and leaves daemon startup to the operator. An
explicit socket with no executable stays connect-only. Disabled mode leaves
the daemon running and stops discovery, startup, polling and new session
requests. Gul accepts the original response to an already dispatched mutation
and fences its follow-up requests to the generation that admitted it.

Gul owns Workspace inspection and registration. The local inspector keeps the
existing canonical path-derived provider ID and the separate public attachment
ID. The desktop setup wizard enables its completion button when there is a
visible Workspace or an enabled non-Dolgorae registration and no restart is
pending. The `CompleteSetup` RPC retains its desktop authority and revision
check. The browser loads Workspace files
and changes through Gul while Dolgorae is disabled, and the remote tool list
omits the disabled Dolgorae entry.


#### E21-T1 addendum, Haeryong K2 socket cutover

Retire the D18 owner bearer and use the K2 service profile. Gul pins the
delivered schema and operation manifest independently and derives one
operation index for Library and the forthcoming HostTransport. The adapter
binds a physical profile, socket generation and producer instance. The
service client verifies the peer UID before sending HTTP. Startup removes the
old top-level pairing object while preserving the tool registration so I7
can report the prior digest as incompatible.

Use one upstream SSE connection per current binding through the shared
broker. Project read DTOs and content-free invalidations before remote
delivery. Verify Mac-local context freshness against the issuing principal,
render session, page and digest. Keep provider spending off by default and
require explicit remote Invoke with the current Mac setting and independently
approved policy. D33 still leaves Haeryong lifecycle with its owner.

### ADR-0059: Adopt single-gateway overhaul diagnostics, settings validation, and 1:1 error correlation

**Status:** Accepted in E34-T1

**Context:** Saved desktop settings previously lacked loopback port editing and clean
Tailscale disablement (`tailnetHost: ""`), returned a generic `"invalid settings"`
error on invalid inputs (`E29-FB-001` also exposed a Haeryong-specific UDS path
message from generic `bindSocket`), masked live vs. saved vs. effective Serve
precedence under LaunchAgent flag overrides, had no machine-readable multi-state
CLI output, and omitted browser-visible `request_id` / host-log correlation on
HTTP rejections.

**Decision:** Keep saved (`config.json`), effective (running process + explicit CLI
flags, queried from the live verified owner in `gul diagnose --json`), and live
Tailscale Serve states distinct across the Settings API, UI, and
`gul diagnose --json` (`configured`, `bound`, `local_delivery`,
`remote_verified`, `not_tested`), continue Serve inspection even when
`tailnet_host` is empty to flag stale Serve or `Services` exposure (`not_tested`
until first observed), enforce dev-build `reserved_port` checks on save, return
typed `SettingsValidationError` (`field`, `code`) details (plus
`ErrUnixSocketPathLength` preserving existing sentinels), mint one outermost
`X-Gul-Request-Id` per listener ingress (`protectIngress` and `libraryHandler`,
reused by `library_console.go`), emit scrubbed `http.rejected` host log records
on `401/403/404/409/410/429/503`, and roll out shared `<ErrorCard>` displays
(only showing actually observed HTTP status codes, keeping `iframe` handshake
failures distinct from server API errors, and keeping §2.4/§11 remote error
DTOs strictly free of upstream `message`/`details`/`recovery`).

**Consequences:** Remote rejection failures retain 1:1 host-log correlation on
mobile and desktop without loosening secret redaction or host-path bounds. E34
proceeds cleanly to shell consolidation (`E34-T2`) and opaque-sandbox gateway cutover
(`E34-T4`) without reworking error contracts.

### ADR-0060: Adopt single-app responsive navigation shell, `@layer` CSS, canonical breakpoints, and shared UI primitives

**Status:** Accepted in E34-T2

**Context:** Prior to `E34-T2`, Gul's browser/desktop UI split navigation between a
Dolgorae-only 2-row `124px` mobile bottom bar, a separate `"도구"` popover
(`CockpitNav`), and a squeezed `96px` tablet rail (`768–1023px`), mixed
inconsistent breakpoints (`480/520/640/720/760/900px` and `42rem`), placed
tool-view rules outside `@layer`, and duplicated `matchMedia` / `visibilityState`
listeners across individual tool views.

**Decision:** Consolidate Gul into one cohesive single-app navigation shell
(`frontend/src/components/app-shell.tsx` and `command-palette.tsx`) branded `"Gul"`
with UI label `"v0.2"` (retaining `gul.v2` wire identifiers) and direct tool
names (`Podway`, `Gaori`, `Mulgae`). Enforce three canonical responsive tiers:
desktop (`>=1024px`, `248px` persistent sidebar with grouped nav, global
`<WorkspacePicker>`, `⌘K` Command Palette trigger, and unified connection/tool-health
indicator linking to `/settings/tools`), tablet (`768–1023px`, `68px` icon rail +
modal slide-over drawer), and mobile (`<768px`, single-row `56px` bottom bar +
accessible modal bottom sheet), with deterministic `Escape`/backdrop close and
focus return to the opener element. Organize stylesheets under
`@layer reset, tokens, base, layout, components, utilities;` with semantic
light/dark WCAG AA tokens, `tabular-nums`, and shared primitives/hooks
(`<PageHeader>`, `<SplitPane>`, `<WorkspacePicker>`, `<WorktreePicker>`,
`<SubTabs>`, `<EmptyCard>`, `<Timestamp>`, `useWideLayout` at `1024px`,
`useDocumentFocus`), keeping `@import "../vendor/haeryong-k2/consumable/screens.css";`
scoped until `E34-T5` retires it.

**Consequences:** Mobile (`390x844`), tablet (`834x1194`), and desktop
(`1280x900`, `1440x900`) share one predictable cascade, keyboard model, and
primitive library so `E34-T3` can migrate all 8 non-Haeryong tool views and
Settings sub-tabs onto a uniform foundation.

### ADR-0061: Adopt Gate K10 Branch B single-gateway opaque-sandbox proxy, remote Draft controls, and ViewerChannel v3

**Status:** Accepted in E34-T4

**Context:** Haeryong Gate K10 (`EPIC-018`) retired cross-origin multi-port
render delivery (`/__haeryong/handoff`, `renderer_mappings`, per-origin bindings)
in favor of single-port opaque-sandbox rendering (`/r/{token}/...`,
`/rd/{token}/...`, `/__haeryong/loader.js`) where upstream Haeryong serves
renderer assets from loopback (`http://127.0.0.1:<port>`) and expects Gul's
gateway to proxy capability-token routes without leaking cookies, grants, or
forged `Aquarium-*` headers. Under D54–D55 (`I6 v2`), desktop shells must also
isolate the Haeryong viewer from sibling shell storage while satisfying
Haeryong's strict `http://127.0.0.1:<port>` canonical shell origin rule, and
remote browsers gain Draft inspection, `publish`/`reject`, and §11
sensitivity-filtered console views.

**Decision:** Implement Gate K10 **Branch B**: serve Gul's gateway renderer
proxy (`LibraryRenderProxy` in `internal/delivery/api/library_proxy.go`) on
both the verified HTTPS listener and a dedicated desktop Library loopback origin
(`http://127.0.0.1:17425`), enforce `frame-src 'self'` with strict
`Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups;
frame-ancestors 'self'`, verify live UDS peer UID, registration/instance
binding, and session ownership over UDS before dialing Haeryong's
UDS-attested `127.0.0.1` content listener, strip inbound credentials and block
upstream redirects, and restrict macOS `WKWebView`
subframes (`internal/desktop/library_darwin.m`) to `/r/`, `/rd/`, and
`/__haeryong/loader.js` on `self.origin` (plus `about:blank`/`about:srcdoc`)
while stripping `X-Gul-Library-Grant` from subframe requests. Upgrade
`LibraryViewerChannel` (`frontend/src/library-viewer.ts`) to v3 (`"null"` origin
with exact `frameWindow` matching, cryptographic `session_proof`, one-time
announcement replay defense, `N1` nested iframe support, and all five
`RenderSessionLease` recovery cases) and admit remote Draft reading, file
downloads (`get-drafts-id-file`), and `publish`/`reject` while blocking Mac-local
mutations with `403`.

**Consequences:** Both remote Tailscale Serve and macOS Wails desktop views
render published and draft Haeryong artifacts inside opaque sandboxes with zero
cookie or grant exposure to renderer scripts, setting the clean platform boundary
for `E34-T5` to retire `frontend/vendor/haeryong-k2/`.

### ADR-0062: Adopt 1-hop in-memory cross-tool correlation graph, bounded selection-time reverse resolution, and browser-wide handle-ref filtering

**Status:** Accepted in E30-T1

**Context:** Under D56 (Interface Set Rev 1.7.0), Gul links work across all nine
completed cockpit areas without introducing a central ID authority or persisting
tool data in SQLite. Because later records point at earlier ones (§7.7),
selecting a Dolgorae session on a cold view requires bounded reverse by-ref
discovery across inactive tools without violating §6.8 consumer cadence floors
or concurrency limits, while §11 (`R2-09`, `R3-09`, `R5-05`) forbids exposing
handle-bearing refs (`aq:haepari:lock-request:*`, `grant-id`, `mutation-key`,
etc.) to any local or remote browser.

**Decision:**
1. **Pure In-Memory 1-Hop Leaf Graph (`internal/cockpit/correlation/`):** Store
   direct 1-hop bidirectional edges strictly in memory (`sync.Mutex`, bounded
   LRU eviction, defensive slice cloning), allowing only Go stdlib plus
   `internal/domain`, `internal/cockpit/anchors`, and `internal/cockpit/contracts`
   (enforced before the generic `internal/cockpit` rule in `archtest`, blocking
   `internal/storage` and third-party packages). Separate Go-core structural
   joins (`Record.JoinRefs`: Sanho `application_commit` -> `aq:git:commit:<sha>`,
   Haeryong Draft -> originating job/published version, Haepari lock ->
   `aq:haepari:lock-request:<id>`) from producer-stored `ContextRefs`, match
   Dolgorae `root-session` ↔ `session` reciprocally, auto-evict stale
   `ScopePodwayWorkspace(oldUUID)` state on worktree `workspace.uuid` resets,
   keep >187B Gaori scoped runs observable by `RecordID` with empty `SelfRef`
   (`R1-27`), and return missing/foreign/ambiguous/unsupported refs as normal
   `StatusUnresolved` states.
2. **Single Authority for §6.8 Cadence & Concurrency:** `correlation.Coordinator`
   owns zero background timers, zero duplicate semaphores, and zero duplicate
   §6.8 floor tables. Process concurrency (Podway 4 overall / 1 per worktree;
   Sanho 2 overall / 1 per worktree) and Mulgae 10 s `status` / 30 s `runs list`
   cadence floors stay exclusively in `clirunner.Runner` and `host.mulgaeReads`.
   `Coordinator` enforces only per-selection budgets (single selection and §7.2
   anchor click = 1 selection; empty `TargetRef` = 0 calls; `<= 1` read per
   inactive non-Podway participating tool; `<= 4` uncached Podway `context show`
   calls active even when `ActiveTool == ToolPodway`), a bounded LRU immutable
   `(workspace.uuid, session)` `Record` cache (verified successes only,
   re-`Upsert`ing into `Graph` on hit), waiter-safe stdlib singleflight, and
   `ClearTool`/`ClearPodwayWorkspace` epoch fencing.
3. **Haeryong Cold 1-Read Slot & Remote DTO Boundary:** Haeryong's single cold
   reverse-lookup slot (`<= 1` read per selection) is fixed to **Documents
   (`GET /api/v1/documents?context_ref=...`)**; Jobs (`?context_ref=`) and Drafts
   join the graph when opening or filtering Library/Jobs or selecting those
   records. `E30-T2` exposes `BrowserLinkSet` strictly behind Gul's §11 remote
   allowlist DTO.
4. **Single Browser-Wide Handle Guard:** Consolidate all browser `context_refs`
   filtering onto `contracts.PublicContextRefs` / `contracts.PublicWireContextRefs`
   / `contracts.ValidPublicContextRef` (`internal/cockpit/contracts/private_ref.go`),
   stripping `aq:haepari:lock-request:*` and all private/credential/path refs on
   both local and remote ingresses while retaining Go-core-only lock-request
   joins that emit only public Haepari `lock_id`/`job_id` targets with `Ref`
   omitted. Enforced by unit tests and `internal/archtest/correlation_guard_test.go`.
5. **Isolated Release Packets:** Build and pin commit-exact clean-archive
   release binaries under `../.producer-packets/init07-bins/` (Dolgorae
   `2e5235a3`, Podway `v0.2.20` `d3237774` with `PODWAY_SOURCE_COMMIT`, and
   Sanho `d3dca298` `v0.2.11` with pinned Go `1.27.4`) while reusing verified K5
   and K10 packets.

**Consequences:** `E30-T2`, `E30-T3`, `E30-T4`, and `E31-T1` share one audited
correlation core, single §6.8 cadence/concurrency enforcement, and uniform §11
browser handle exclusion without SQLite persistence or split-brain caches.
Under the two-direction roadmap-anchor scoping rule, outgoing `LinksForRecord`
`aq:aquarium:task:*`/`epic:*` anchors strictly require verified `rec.RepoRef != ""`
(`StatusUnresolved` / `ReasonForeignScope` when empty, preventing cross-repo
conflation from other workspaces or workspace-less views), while reverse
`LinksForRef` lookup admits global-tool records (`rec.RepoRef == ""`) carrying
an explicit matching strict 64-hex `aq:git:repo:<sha256>` in `ContextRefs` and
matches workspace-scoped records strictly on `rec.RepoRef == repoFilter`.

### ADR-0063: Adopt narrow zero/nil-default production testability seams, SQLite `version == 0` backup skip, and failure-only artifact retention

**Status:** Accepted in E35-T1

**Context:** Standalone test-suite optimization (`E35`, [GUL-TEST-OPTIMIZATION.md](todo/GUL-TEST-OPTIMIZATION.md))
identified recurring flakiness (`E26-FB-010`, `E6-FB-002`), redundant work during
test setup (24 intermediate `.gul-migration-v0..v23-*.sqlite` `VACUUM INTO`
files on fresh empty databases, repeated Argon2id setup, repeated ECDSA cert
generation, uncached fixture binary builds, and real `600ms`–`1s` mutation-budget
sleeps), and blind spots where failing tests unconditionally deleted scratch logs.
Production behavior, public CLI/wire/SQLite v24 contracts, and security
parameters must remain completely unchanged.

**Decision:**
1. **Eight Zero/Nil-Default Production Seams:** Add only narrow seams whose
   zero/nil values preserve exact existing production behavior:
   - `api.NewBrowserBoundaryWithClock` and independent `host.Config.BoundaryClock`
     (nil defaults to `time.Now`; never aliases `SessionClock`). Tests supply a
     race-safe advancing real clock (`atomic.Int64` offset) rather than a frozen
     clock so read-polling loops never hit HTTP `429`.
   - `internal/storage/sqlite.go` (`migrate`): guard pre-step `Store.Backup` with
     `if version > 0` so fresh empty `version == 0` initialization skips writing
     24 empty `.gul-migration-v*` files while still running all 24
     `applyMigration` transactions, recording all 24 `schema_migrations` SHA-256
     digests, setting `PRAGMA user_version = 24`, and calling
     `verifyDatabaseVersion(ctx, db, 24)`. All `version > 0` upgrades retain
     pre-step rollback backups.
   - `cmd/gul/main_darwin.go`: unexported `commandEnv` struct defaulting to real
     OS/host callbacks in `run()`.
   - `internal/dolgoraev2/manager.go`: zero-default `LookPath`,
     `ReadinessWindow`, `AutoStartRetryInterval`, and `DisableEnvFallback` on
     `ManagerConfig`.
   - `internal/cockpit/anchors/git_command.go`: `PATH`-keyed cached `git`
     executable lookup (re-verified with `os.Stat` + `unix.X_OK`) with per-call
     `gitEnvironment` scrubbing.
   - `internal/cockpit/contracts/{sorage.go,haeryong_k2.go}`: clone cached
     verified `Manifest` in `SorageManifest()` and cache
     `haeryongSensitivityDoc` via `sync.OnceValues` returning cloned
     `RemoteErrorFields`.
   - `internal/files/watch.go`: zero-default `watchCoalesceInterval` on
     `files.Service` (default `WatchCoalesceInterval = 100ms`).
   - `internal/auth/{session.go,principal.go}`: zero-default
     `streamPollInterval` (`250ms`) and `lifecycleInterval` (`1s`) on
     `Sessions`.
2. **Failure-Only Artifact Retention (`0/0/0` on Pass):** Introduce stdlib-only
   `internal/testutil` (`TempDir`, `RetainOnFailure`, `RequireDeploy`),
   `internal/testutil/hostseed` (in-memory `sync.OnceValues` v24 SQLite &
   `localhost.pem` snapshots), and `frontend/browser/harness_artifacts.py`.
   Passing tests remove 100% of temporary state; failing tests emit redacted
   diagnostics (`0700`/`0600`), excluding keys, carriers, browser profiles, and
   raw SQLite DBs (emitting non-sensitive SQLite summary JSON instead), and log
   one `FAILURE_ARTIFACTS=<path>` line.

**Consequences:** Everyday tests run deterministically without `-race`-sensitive
`600ms` mutation sleeps or 24 redundant empty migration backups, while
preserving 100% of public contracts, `Argon2id` parameters, TLS pinning, and
`version > 0` upgrade rollback safety. No quantitative time gates are encoded.
