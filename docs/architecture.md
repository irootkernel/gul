# Gul: Architecture

| Field | Value |
|---|---|
| Role | Target and Current Architecture source of truth |
| Product | Gul |
| Version | 0.1.0-dolgorae-consumer-v2-target |
| Status | Shipped Dolgorae v2 baseline and approved cockpit target. Historical acceptance retains its original scope |
| Last updated | 2026-12-03 |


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

## 1. Purpose and change control

This document translates `required-specs.md` and accepted ADRs into component, trust, data, API, event, recovery, and deployment boundaries. Part B records the shipped topology and the evidence accepted at earlier milestones.

The shipped producer boundary is the Dolgorae v2 socket API in Sections 3 and 6.4. The historical E12 producer contract was Dolgorae `docs/specs/gul-consumer-v1.md`, ID `dolgorae.gul-consumer/v1`. E12-T1 pins immutable TASK-053 commit `21aefe5b2a8dc6fb18a58338090348b23d2f0a4a`. Its first-release profile requires 27 methods, including full timeline and two read-only aggregate queries, from a 36-method descriptor; nine descriptor methods remain unavailable to first-release Gul actions. The pre-release Go 1.27.1 toolchain rebaseline used dependency-lock SHA-256 `8f52ae66e126f37013d7842b2113fc509d21af4e4fc465cecdbeef7e21619f01` and generated-lock SHA-256 `96da1b0a5caeffac1bc9d387c4c4e4ee4159daf47e3877ed748d291be9bb5bc0`. E2-T0's current released consumer pin is recorded in Section 6.2. E12-T1's original generated-lock digest was `6284064e720e2220d6960c42faef6a4c13292ce1327f44e00388dc52b2e17d4a`. This is contract/tooling evidence only, not product runtime or live-provider acceptance. Continuation and Delete remain optional future functions.

The v1 inventory records E12/E2's accepted package. ADR-0056 targets
Dolgorae v0.1.4 public v2 and Gul consumer v2 for the rebuilt v0.1.0 product.
TASK-068 publishes the exact package; TASK-069 records agreement. Dolgorae EPIC-018 published that historical descriptor and lock at `55ba623fce231192226d29ba718153e18b6644a3`. The v0.1.0 cutover later shipped the independent daemon and socket API recorded in Section 6.4.

### 1.1 Approved rebuild target

ADR-0055, amended by ADR-0056/0057, and the Required Specifications bridge accept
E15/E16's target design in
[GUL-REBUILD.md](todo/GUL-REBUILD.md) Sections 5.1..5.4: a Korean phone-first
frontend, per-session actors, versioned v2 session/conversation APIs, typed
incremental delivery and separate user-content/attempt storage. Keep the
protected auth, Controller, FileService, host and generated provider boundaries.
Provider revisions and idempotency remain authoritative. Master confirmed
Section 3.3's network target on 2026-11-07: deny Funnel only on Gul's Serve
endpoint, return 403 for `Tailscale-Funnel-Request`, and require matching
Tailscale CLI/daemon versions at least 1.102.4. E16-T4 implementation and local
functional verification are complete; operation-time Serve approval remains separate. Exact production version/contract admission
and an isolated checksum-bound RC profile replace the proposed version range.

These targets supersede the listed legacy architecture decisions for E15/E16 work.
Part B retains accepted implementation evidence. E15-T21 precedes mutations and
adopts the checked v2 package while correcting committed-T4 observation.
Persist creation mode separately from requested/effective access and writer
state. Operation lookup precedes file-dependent exact-key replay; classify
effects per method and attempt context. Close observes its retained operation
and follows typed recovery. Snapshots/cards/aggregate commit independently of
history, with refresh masks, advisory heartbeat heads and bounded opaque
latest/forward paging. Safe activity requires canaries; individual/group/merged
results require complete length/SHA-256 and provenance/gap verification.

E16-T3 owns an actual-Gul native harness and isolated candidate admission. E16-T10
owns production admission. Final joint QA uses unpublished candidate artifacts
and exact contract/runtime/harness pins. E16-T6 retains isolated deployment/use;
production cutover follows E16-T16, Epic closeout and Gate D under separate approval.
The final destructive migration and legacy code removal are rehearsed on isolated
data before production installation; retained v1 provider data remains supported
as agreed. The current lifecycle and workflow tools remain through final E16 audit/closeout;
E15 contract closeout retains them and the shared dossier.

These approved corrections remain target architecture. Part B and T1..T4
evidence keep their accepted scope.

- E16-T1 stores one revisioned editable draft per session. `SaveDraft` uses
  `expected_revision` CAS and explicit conflict handling. Submit transactionally
  verifies the consumed version/content binding and freezes separate immutable
  material with the attempt identity. Dispatch/replay use that material.
  Acceptance, including original-key lookup after restart, clears only the
  consumed version if still current. Saves and clears never reuse revisions;
  attachment reclamation respects both current-draft and unresolved-attempt
  references. Conflict UX retains edits and requires explicit reconciliation.
- E15-T21 allocates at most six provider watches with viewed sessions first,
  reclaiming background slots on focus changes. Approval-needing, active and
  other unresolved background work follow in that order, with deterministic
  fairness and ten-second overflow observation. Dossier Section 5.1 defines
  foreground leases, excess demand and timing: public availability to browser
  paint within 1 s for answers/approvals and 2 s for commands, measured for ten
  minutes after warm-up in the three-client/ten-session workload with at most
  six viewed sessions. E16-T3 owns regressions; E16-T4/E16-T16 qualify native behavior.
- E15-T21 replaces all-session `Get` work with a subject-scoped direct query and
  limits preview projection at the query boundary. E16-T3/E16-T4/E16-T16 measure repeated
  actor reads against accumulated closed history and ten active sessions;
  provider polling counters alone cannot establish bounded storage cost.
- Applied migration statements/digests remain append-only, including migration
  13. Feature owners append additive migrations; E16-T12 assigns final destructive
  cleanup after them. Isolated v12/v13 upgrades and restore retain backups,
  accepted identities, unresolved attempts and carrier invariants.
- E16-T5 owns early isolated rehearsal against the complete Phase 3 candidate;
  E16-T16 requalifies the final Gul pair, produces inspectable evidence and
  completes without TASK-088/089 or Gates C/D. Phase 5 TASK-088 independently
  verifies that finished artifact and evidence, then TASK-089 completes release
  handoff. E16-T16 adds a separately approved bounded real-account flow using
  final artifacts/contract: create, work/approval, result, follow-up and close.
  Its evidence stays separate from deterministic fault/24 h soak and device use.

Start reconciliation uses a generated, optional public-v2 RPC on the negotiated
gateway connection. It shares the creation-attempt lock and original Controller
checks with status lookup. The store retains the validated closure digest and
watermark in the creation attempt's namespace fence. Closing a key leaves the
first prompt available for explicit restoration to the creation form. Recovering
an accepted Run restores its draft without submitting a Turn.
The current generated contract lock SHA-256 is
`acd95a6f7aa236bd6425ed68afad5f6942dfbac51e7f5b60680e7cabcc047360` (updating
historical `8ce492948a40bfd67f1ebcaf3a34b9e8ad768fff823d8650084c53cbdb4c5ae6`
with the final immutable EPIC-021 H3 client pin).

Original TASK-069 acceptance records event timing origin/clock correlation and
watch cancellation/resume agreement. Actual runtime qualification and the
TASK-088/TASK-089 account-evidence handoff remain downstream obligations.
Gul draft revisions, storage queries and migrations add no provider wire
fields. The actual-Gul/actual-Dolgorae/pinned-native-Codex loopback Responses
harness remains the deterministic authority; a paid-model 24 h run is unnecessary.

ADR-0057 separates the contract/foundation Epic E15 (retained completed T1..T4
and T21) from the product Epic E16 (new T1..T16 replacing retired E15-T5..T20).
Phase 1 EPIC-018 closes with TASK-067/068; Phase 2 E15 adopts the package,
finishes fixture-qualified corrections and foundation closeout, then supplies
the completed acknowledgement to TASK-069. E15 never waits for TASK-069 or later
runtime behavior. Phase 3 starts TASK-069 in EPIC-019 and closes EPIC-019,
EPIC-020, EPIC-009 and EPIC-021 with Gate A and a fixed runnable candidate.
Only that complete handoff admits E16; early Gate B remains inside E16-T3.

The 2026-10-16 correction plan adds a contract handoff within Phase 3:
corrected H1 delivery, Gul package selection/checks and delta H2, then independent
Gate A delta acceptance before Dolgorae resumes EPIC-020 and completes H3.
Gul then develops E16 against the delivered provider. Dolgorae owns the new
settled member-release proof and projects the existing public-v2 disposition.
Gul adds no product/runtime JSON proof reader, RPC field or UI for this correction.
A separate contract-only Python JSON Schema check with locked dependencies must
evaluate the supplied release fixtures under `make contract-check` during adoption.
It validates shapes and declared branches; Dolgorae still validates dynamic proof
bindings and settled runtime facts.

Before any repin, authorize the exact package and register the bounded Gul
correction work unit, its owning Epic/Task, checks and commit attribution.
Compare the original and corrected lock inventories and local generated outputs;
confirm public-v2 proto/descriptor/manifest identity, `H1Descriptor` admission,
keyed-method policy, S releases, digest domains and outer envelopes remain as
agreed. A descriptor can change with source comments as well as wire fields;
unexpected changes require impact assessment before changing admission constants
or adopting new bytes. E17-T1 selects corrected source
`0927cbf87b0a3ba37c8509016c99f14c3f9f3c29` under Master's 2026-10-17
execution approval. Its source-policy metadata changes while checked wire and
binding bytes retain their identities. Original Gate A covers the original H2;
acceptance of the later foundation and corrected contract remains separate.
See dossier Section 0.2 for package adoption and affected verification.

The E17-T1 candidate retains dependency-lock SHA-256
`223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a`.
Its combined generated-lock SHA-256 is
`bcba384b932488c4bac6b59ba090d06d2606b319c42b15596956bc7b036cb625`.
Only H1 source-policy metadata changes; original generation hashes remain
historical evidence. The isolated Python validator is verification tooling and
does not enter the Gul application or runtime adapter.

E16 builds intended v0.1.0 bytes before final campaign and closes with all
Gul-owned obligations and the Phase 4 package satisfied. The shared Gate C
remains pending until Phase 5 TASK-088 independent verification; Gate D includes
TASK-089, core/provider QA and Aquarium/Podway release-scoped obligations before
either publication. No Gul Task remains active across the four normal repository
handoffs. Dossier Section 0.2 specifies exact package identities, generated
contract evidence, scenario ownership, runtime/harness pins, inspectable provider
observations and execution conditions. Preserve evidence across consolidation.
Changed candidates require explicit impact/corrective work and requalification;
no silent Epic interleaving or reopening completed Tasks for artifact reuse.
Part B's E15 qualification references retain historical allocation; current
product qualification ownership is E16. This split changes no runtime authority
and grants no execution, installation or publication permission.

# Part A. Target Architecture

## 2. Architectural goals

Gul is LLM-free. It provides one responsive local/remote interface for trusted local development runtimes; keeps the Go core independent from Wails; delegates all Codex runtime authority to Dolgorae; protects backend runtime capabilities; survives browser and provider reconnects without duplicate operations; and provides secure read-only workspace inspection without requiring an LLM Turn.

## 3. System topology and authority

```text
Wails WebView / desktop browser / mobile browser or PWA
    │ Gul HTTPS + authenticated ConnectRPC
    ▼
Shared Gul Go core
    ├─ Checked React bundle, auth, FileService and Gul SQLite
    └─ Dolgorae v2 manager and engine
         │ Local Unix domain socket, owner and peer UID verified
         │ HTTP/1.1 JSON, SSE for events, binary artifact bodies
         ▼
Independent dolgorae serve daemon
    └─ Dolgorae-managed providers
```

The v2 manager discovers and probes Dolgorae and can start `dolgorae serve`
detached when absent. Gul shutdown stops its own polling and closes idle
client connections. The daemon keeps serving active Turns across Gul restarts.
Dolgorae owns session and turn state, writer leases, interactions and Specialist
execution. Gul projects those facts through its engine and serves them through
its own authenticated API. Gul uses only the verified socket for runtime
operations and fails closed on transport or compatibility failure.

The supervised public gRPC gateway and Controller carriers described in the
E12/E2 records belong to the historical v0.1 consumer.

## 4. Layered component model

```text
Delivery
  Wails bindings, ConnectRPC handlers, authentication middleware,
  client-event streaming, frontend delivery

Application
  RuntimeService, WorkspacePresentationService, DirectSessionService,
  InteractionPresentationService, WriterActionService, FileService,
  ClientEventService, DiagnosticsService

Domain and ports
  RuntimeAttachment, WorkspaceEntry, DirectSession, RuntimeActivity,
  RuntimeProjection, ProviderReferences, ObservationCheckpoint,
  ControllerBindingReference, ProjectionConvergenceState,
  provider capability ports, credential-store port, replay-material port,
  clock, idempotency, and delivery ports

Infrastructure
  Dolgorae v2 socket client and daemon manager, SQLite repositories,
  filesystem guard, bounded Git adapter, Tailscale inspection, structured logs
```

Dependencies point inward. Provider adapters implement typed capability interfaces; they do not inject provider-specific wire payloads into browser or domain models. No unbounded `Execute(action, json)` interface is permitted.

## 5. Runtime Provider port

The runtime-neutral port expresses semantic responsibilities rather than CLI commands, REST endpoints, or generated RPC services:

```text
RuntimeCapability
  GetCapabilities
  InspectWorkspace
  ListProfiles, GetProfile

DirectRunCapability
  StartRun, ListRuns, GetRun, SubmitTurn, InterruptTurn
  PauseRun, ResumeRun, CloseRun

ObservationCapability
  WatchRunEvents, RefreshRunSnapshot

ControllerCapability
  VerifyController

ControllerInteractionCapability
  ListPendingInteractions, GetControllerInteraction, ResolveInteraction

WriterCapability
  GetWorkspaceWriterStatus, AcquireWriter, ReleaseWriter

RecoveryCapability
  RecoverRun, ReconcileRun

ArtifactCapability
  GetArtifact, ReadArtifactChunk

TimelineCapability
  ListRunTimelineItems

OrchestrationObservationCapability
  GetOrchestratedSession, ListOrchestratedSessionResults
```

Generated Protobuf messages exist only inside the adapter. Each accepted-version decoder performs strict message, identifier, enum, and typed-error validation and maps into Gul domain types. No generic `Execute(action, json)`, stdout envelope, exit-status semantic channel, or process-shaped event follower exists in the production port.

`RefreshRunSnapshot` is the semantic adapter operation for the accepted `RunService.GetRun` RPC; semantic names never imply an additional upstream endpoint. Observation remains available without mutation authority where the negotiated contract permits it. Controller-sensitive Interaction detail, Controller verification, and authorized mutations use their explicit capabilities. Artifact, complete Timeline, and the two Orchestration observation methods are required by the v0.1 consumer profile. Recovery operations appear only when advertised. DeleteRun and CreateWriteContinuation remain upstream future capabilities, not first-release Gul ports or routes.

Controller credential creation is not a Runtime Provider operation. Gul owns a local port:

```text
DolgoraeControllerCredentialStore
  Create
  Validate
  ResolveCarrierReference
  RemoveUnused
```

The store emits the accepted Dolgorae credential schema, while Dolgorae remains authoritative for credential meaning, binding, and authorization and verifies a supplied carrier before use.

Crash-safe exact replay for allocation operations is not a Runtime Provider responsibility. Gul owns a second local port:

```text
ProviderReplayStore
  PutCanonicalRequest
  GetCanonicalRequest
  DeleteResolved
  PurgeExpired
```

The first-release replay store retains bounded non-secret canonical StartRun material only, with a logical credential key and expected Controller ID. It excludes capability bytes, protected Interaction input, SubmitTurn prompts, image bytes and socket/carrier paths. Same-principal successor creation and continuation replay are deferred with E4-T4, not required local-store operations.

## 6. Dolgorae Provider

### 6.1 Supervised server lifecycle

Shipped v2 uses the independent `dolgorae serve` daemon. `Manager.Stop()`
stops Gul's health polling and closes idle client sockets. It never terminates
the daemon.

The lifecycle below records the historical v0.1 RPC gateway. Under that
consumer, Gul managed the owned RPC child, including termination at shutdown.

The configured Dolgorae executable is resolved and identity-checked before use. Gul acquires its user/data-directory singleton lock, creates and validates the current-user-owned `0700` parent below `~/Library/Caches/Gul/runtime/`, chooses an unused absolute non-symlink socket pathname outside every Workspace, and starts the public RPC server without a shell. Dolgorae owns its gateway singleton record/lock, socket bind and chmod, stale-socket proof and unlink, and graceful socket cleanup. Gul never creates, chmods, or unlinks the socket node itself. The socket is never selected by a browser, stored in ordinary SQLite, exposed through Tailscale Serve, or replaced by TCP.

Startup has a 15-second overall deadline containing a 5-second readiness handshake. Readiness is semantic: after Dolgorae binds the socket, Gul verifies the resulting node's owner, socket type, restrictive mode, and non-symlink path; the channel connects; the server declares its API version and capabilities; and Gul accepts only a pinned supported version with all required capabilities. A collision or a reported active gateway fails closed. Without an accepted attach contract Gul does not connect to, replace, signal, or take over that gateway and maps the result to `RpcServerAlreadyRunning`.

After handshake Gul establishes one reusable channel, restores Direct Session bindings, refreshes Run, Writer, Interaction, Recovery, and timeline state, resumes event streams, then enables mutations. A replaced binary does not invalidate the already verified running child, but every later child start re-verifies the new file before execution.

On crash, restart delay is 1, 2, 4, 8, then 16 seconds with ±20 percent jitter and a 30-second cap. At most five starts are allowed per rolling 60 seconds; five stable minutes reset the budget. Protocol, identity, ownership and socket incompatibility stop retry. Initial transient failures use the same supervisor; exhaustion waits through a five-minute cooldown before another bounded attempt. Runs remain durable upstream. Projections become stale and in-flight mutations become outcome-unknown until reconciliation.

Shutdown stops accepting mutations, cancels Run streams, drains unary operations for at most five seconds, closes the channel, requests graceful termination of the owned RPC child, and uses the remainder of the 10-second total budget before terminating that exact PID. Dolgorae performs socket cleanup; Gul verifies post-exit state and reports an unsafe or stale result without unlinking it. E15-T3 writes a private `owner.json` for each owned gateway. On later startup it verifies the former host generation, child PID/start generation/UID, pinned executable digest and exact serve argv before sending SIGTERM and, after grace, SIGKILL. A live host or unverified identity fails closed; no socket is unlinked.

E2-T1 implements this lifecycle in `internal/gateway` and the ordinary
`internal/host` assembly shared by desktop and `gul serve`. The host accepts
`--dolgorae-executable`, repeated `--workspace-root` and repeated `--policy` as
trusted startup inputs; launchd rendering preserves them. PATH discovery remains
subject to the embedded published executable digest. The provider's preprovisioned
home generation and Profiles must already exist; Gul does not initialize them.
A missing or unqualified provider leaves authenticated local routes available.
Once the gateway accepts a handshake, service construction uses an isolated copy
of that contract without another network startup gate. Provider loss during
construction keeps the local host running; live probes still close runtime gates.
Transient restart transport or readiness failures continue the same bounded
backoff sequence. Identity, socket, collision and semantic incompatibility
failures stop automatic restart. E15-T3 keeps supervision after the first transient failure and waits through a five-minute cooldown when the rolling start budget is exhausted. A one-second host initializer constructs the runtime from accepted capabilities once available, then replaces the checked authenticated routes while preserving the browser boundary. Missing Workspace selections are skipped; invalid or private roots still disable registration browsing.

The generated transport has eight read workers, four mutation slots and six
logical stream slots. The 16/s window and 250 ms per-key floor are removed;
identical concurrent reads still share one operation, with at most 256 pending
keys and no retained result cache. Product and creation gates read cached
provider health. The supervisor probes every three seconds with a one-second
deadline; background synchronization retains its bounded compatibility checks.
Caller cancellation and caller-owned timeout errors end that read without
invalidating accepted provider health. The supervisor's own failed health probe
still invalidates readiness, including when its one-second deadline expires.
A missing executable is retried every 60 seconds.

Authenticated feature budgets are per browser auth session: reads refill at
30/s with a burst of 90, mutations at 2/s with a burst of two, and streams are
limited to three per auth session and twelve across the host. Only hashed auth
session keys are retained, with at most 256 budgets; inactive budgets expire
after one minute. Unary and initial server-stream reads share the read budget.
Login counts five failed credentials per minute; successful logins do not consume
that window. Setup and anonymous/control limits retain their separate guards.
Concurrent callers share a read and receive isolated protobuf copies; results
are not cached. Reads have a five-second deadline. Mutation and stream slots are separate from the read workers. Unary operation
deadlines remain those in §6.3. Each restart creates one shared channel for the
new server instance and accepts no response from the preceding instance.
Messages are bounded to 8 MiB; domain adapters apply smaller negotiated artifact,
Interaction and projection bounds. Admission requires advertised `MINIMAL`
event projection support before the observation adapter can select it.
Unknown optional wire bytes are discarded
and unknown typed enums reject the response. Mutation bodies cannot be replayed
by the HTTP transport. Diagnostics expose bounded health, release/protocol,
restart allowance, channel availability, unsafe post-exit socket cleanup and
independent capability flags.

### 6.2 Compatibility and schema policy

E2-T0 records the published v0.1.3 identity in `contract/dependency-lock.json`
and derives operation admission from `contract/admission-policy.json`.
Credential compatibility compares the advertised schema ID with the pinned
schema's actual `$id`, version 1 and exact digest. The release retains
`reader_writer_access=false`; dedicated first-write admission depends on lane
writer support, `first_write_via_submit_turn`, durable writer authority and
fresh typed state. Existing-reader acquisition requires verified Profile
transition support; the global release summary is unverified. A same-Run ACTIVE writer can submit explicit requests and release authority
without a new transition claim. For declared UNKNOWN/UNVERIFIED policy, requested
and achieved assurance must both be BEST_EFFORT_PERSONAL_ALPHA. READ admission
also requires fresh compatible authenticated owned idle state and no active Turn,
pending Interaction, unresolved mutation, recovery, background execution or close.
The public UNVERIFIED presentation mode preserves unknown effective access;
submission flags do not claim verified READ or WRITE. READ may retain the held
writer and its workspaceWrite sandbox. Missing or unrecognized enum values,
failed/transitioning/unsupported policy and higher unverified assurance remain
closed. Acquire still requires verified policy and transition support.
Neither a
handshake nor a successful read proves a write action safe. E2-T1
applies this policy in the production probe and action inputs. Actual action
qualification is E2-T3-owned.

The handshake selects an explicitly supported public API version and verifies the required Runtime, Run, Observation, Controller verification/interaction, Writer, Recovery where used, Artifact, Timeline, and OrchestrationObservation capabilities using the pinned consumer profile, not equality with the server's entire supported-method set. Generated decoders for that version are necessary but not sufficient evidence of semantic compatibility. Unknown required enum values, missing typed error details, and missing capabilities are blockers. Unknown optional data is retained only when the accepted version policy permits it; otherwise it is discarded at the adapter boundary and never persisted or forwarded.

Historical E0 evidence: the old Dolgorae contract at revision `85a8862f784cc57701751d81a9e03bf7c5722818` supplied its then-accepted service/method inventory and the typed Run, Turn, writer, policy, assurance, recovery, lineage, profile, event, Controller Interaction, Run configuration, required-action, Interaction-limit, path, timeline, and artifact projections required by Gul. Gate A is closed: its checked Protobuf source, descriptor, capabilities, mutation policy, error/action mapping, client policy, and conformance artifacts are internally consistent. The descriptor reproduces byte-for-byte with protoc 35.1 and the pinned Protobuf v32.1 `timestamp.proto` source-info input. Gate B pins the same source through dependency-lock SHA-256 `c4f91aa3e2add1093880684e5c96fdbb6239aef6a85261a0adf6b585e2db8863` and generated-lock SHA-256 `8a6a614a3a08c585f9a62f74095a0237d47feefba802e2dfa3ce13be5fbe0bf6`; the checked generator reproduces the descriptor, typed clients, exhaustive inventory/maps, policy fixtures, and descriptor-derived fake server.

Every decision input remains independent even when another projection appears to imply it. Gul never parses `effective_access`, `writer_state`, `recovery_status`, `writer_policy_confirmation`, `compatibility`, or `action` strings to reconstruct typed semantics. New Interaction Card mapping and action evaluation require E12-T1's TASK-053 contract pin; historical Gate B does not supply the new consumer contract. Gul never infers compatibility from the Codex binary, and the Machine CLI keeps a separate exact closed-schema conformance contract that cannot be selected by production dependency injection.


E2-T0 release qualification (2026-10-02): the published v0.1.3 source is
`07dc31331d03aae9ed7c0c862a0cbe8a5184024e`. The current dependency-lock SHA-256
is `223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a` and generated-lock SHA-256 is
`912c2e1b530efe176fdc5f953217f55c1812a77cbe5425ccb25965fb1130fbd6`. The earlier E12 pin remains historical evidence.
E2-T1 supplies production gateway/host assembly. E2-T2 implements protected
carriers and verified adoption; actual session actions remain E2-T3-owned.

### 6.3 RPC use and mutation policy

Commands and snapshots are unary; Run events are server streaming; artifacts use the unary `ArtifactService.ReadArtifactChunk` RPC. There is no client-streaming or bidirectional command bus. Stream health is not authorization, and event backpressure is isolated from unary requests.

Transparent gRPC retries, retry middleware, and hedging are disabled for every mutation. Before transmission Gul persists a non-secret `ProviderOperationAttempt` carrying operation kind, target reference, idempotency identity where defined, deadline, state, reconciliation route, normalized-request digest, replay availability, and an optional logical replay-material reference. First-release deadlines are: StartRun 30 seconds; SubmitTurn and ResolveInteraction 20; Interrupt/Pause/Resume/Close 10; Acquire/Release 15; Recover/Reconcile 60. Deferred operations have no active route or deadline policy. Local credential and replay-material operations are not RPCs and use bounded protected-filesystem policies. Cancellation or a lost response does not prove failure.

| Semantic mutation | Deadline | Retry eligibility and reconciliation |
|---|---:|---|
| StartRun | 30s | Primary recovery is application-level replay of the exact canonical request from the protected replay store with the persisted key, Controller identity, and carrier. `ListRuns` matched by Controller ID is secondary; `GetRun`/`ReconcileRun` apply only after a Run ID is known. |
| SubmitTurn | 20s | No transparent retry. Exact replay is allowed only while the original normalized request bytes remain available in the same process and the accepted mutation policy permits it. After process restart Gul reconciles through `GetRun` and timeline; if acceptance cannot be proved or disproved, the operation remains `OutcomeUnknown` and is not automatically resubmitted. |
| InterruptTurn, PauseRun, ResumeRun | 10s | No automatic replay; reconcile Primary state through `GetRun`. |
| CloseRun | 10s | Whole-session close through the root; no automatic replay. Reconcile aggregate close intent through GetOrchestratedSession plus required Run/Writer/Interaction reads. |
| ResolveInteraction | 20s | Persist the Interaction ID, key, attempt state, and non-secret metadata, never the response body. Exclude the RPC from automatic retry; refresh pending/full Interaction state and require the protected value again only if it remains unresolved. |
| AcquireWriter, ReleaseWriter | 15s | No automatic replay; reconcile through `GetWorkspaceWriterStatus` plus `GetRun` when policy-derived actions are affected. |
| RecoverRun, ReconcileRun | 60s | No transparent replay. Root recovery accounts for retained aggregate-close intent; use returned Run plus fresh Session/Writer/Interaction/timeline reads as required. Do not interpret Primary recovery as proof that all owned work is settled. |

Every row also defines context cancellation, a browser-visible pending state before transmission, `OutcomeUnknown` after an ambiguous response, conflict blocking, and a final projection supplied only by a validated event, snapshot, timeline, or reconciliation result.

`StartRun` is the only first-release operation whose complete replay material is retained across a Gul restart. Before the first call, Gul canonicalizes the accepted semantic request, stores it in an exclusive owner-only replay file below `~/Library/Application Support/Gul/provider-replay/`, fsyncs the file and parent, stores its SHA-256 plus logical reference in `ProviderOperationAttempt`, and persists the operation attempt before network transmission. The canonical material includes every field in the provider idempotency identity but excludes Controller capability bytes and absolute carrier paths. It records the destination credential-store key and expected Controller ID. The fixed v0.1 maximum retention is 72 hours and host configuration may only shorten it. Gul purges expired envelopes at startup and at least once every six hours. A terminal authoritative result deletes the envelope immediately; expiry deletes only canonical request material, marks `replay_availability = expired`, preserves the non-secret attempt as `OutcomeUnknown`, attempts only documented secondary authoritative reconciliation, and never mints a new key or silently repeats the mutation. Deferred E4-T4 retains separate exact-replay requirements for a future `CreateWriteContinuation` implementation.

`SubmitTurn` deliberately has a different privacy and replay policy. Its prompt, ordered image material, and Turn body are not durably retained by the replay store. Same-process application replay may reuse the in-memory original request and the same key. The first-release in-memory cache holds at most four exact requests for at most ten minutes, clearing evicted or expired bytes without changing unresolved attempt state. After a Gul crash or restart, Gul first reconciles from `GetRun` and the provider timeline. If provider evidence does not prove whether the Turn was accepted, the attempt stays `OutcomeUnknown`, conflicting mutations remain blocked, and a new submit requires an explicit user action after non-acceptance is established. `ResolveInteraction` is stricter still: its protected body is never retained or replayed under any circumstance.

A lost response never mints a new idempotency key, credential, or Controller for the same semantic attempt. Tokenless mutations are never replayed merely because transport failed. An unresolved operation remains browser-visible and blocks conflicts until authoritative provider evidence supplies its final state.

### 6.4 Provider operation map

The E12 checked operation map described the historical gRPC consumer on
`legacy/v0.1-h4`. Gul v0.1.0 ships the following Dolgorae v2 wire operations.
`ReadArtifactAll` and `InspectWorkspace` are composite helpers.

`scripts/check-sot.mjs` pins this 23-tuple Dolgorae v2 wire map and must be updated alongside wire changes in `internal/dolgoraev2/client.go`.

<!-- contract-operation-map:start -->
| Client method | HTTP method | Path template | Wire profile |
| --- | --- | --- | --- |
| `Health` | `GET` | `/v2/health` | JSON |
| `Capabilities` | `GET` | `/v2/capabilities` | JSON |
| `ListRoles` | `GET` | `/v2/roles` | JSON |
| `GetRole` | `GET` | `/v2/roles/{name}` | JSON |
| `ListSessions` | `GET` | `/v2/sessions` | JSON |
| `CreateSession` | `POST` | `/v2/sessions` | JSON |
| `GetSession` | `GET` | `/v2/sessions/{session_id}` | JSON |
| `CloseSession` | `DELETE` | `/v2/sessions/{session_id}` | JSON |
| `ResumeSession` | `POST` | `/v2/sessions/{session_id}/resume` | JSON |
| `SubmitTurn` | `POST` | `/v2/sessions/{session_id}/turns` | JSON |
| `InterruptTurn` | `POST` | `/v2/sessions/{session_id}/turns/{turn_id}/interrupt` | JSON |
| `GetTimeline` | `GET` | `/v2/sessions/{session_id}/timeline` | JSON |
| `ListInteractions` | `GET` | `/v2/sessions/{session_id}/interactions` | JSON |
| `AnswerInteraction` | `POST` | `/v2/sessions/{session_id}/interactions/{interaction_id}/answer` | JSON |
| `ListMailbox` | `GET` | `/v2/sessions/{session_id}/mailbox` | JSON |
| `PostMailbox` | `POST` | `/v2/sessions/{session_id}/mailbox` | JSON |
| `WaitSessions` | `POST` | `/v2/sessions/wait` | JSON |
| `AcquireWriterLease` | `POST` | `/v2/workspaces/lease` | JSON |
| `ReleaseWriterLease` | `DELETE` | `/v2/workspaces/lease` | JSON |
| `TransferWriterLease` | `POST` | `/v2/workspaces/lease/transfer` | JSON |
| `CreateArtifact` | `POST` | `/v2/artifacts` | application/octet-stream request, JSON response |
| `GetArtifact` | `GET` | `/v2/artifacts/{artifact_id}` | Binary response |
| `StreamEvents` | `GET` | `/v2/sessions/{session_id}/events` | text/event-stream |
<!-- contract-operation-map:end -->

K1 pins `docs/protocol/openapi-v2.yaml` at Dolgorae commit
`2e5235a3b9d2d51cb463bee6bbe2ca145b219622` with SHA-256
`363c88c838db8cecaa8a4e03cf20d4af2a582ae31c86670ebccde241be36e4a6`.
Desktop Settings shows both values. Gul uses the manager's cached
`context_refs.supported` for discovery and checks the primary socket again
before sending refs or filters. `POST /v2/sessions` carries refs in the JSON
body only. `GET /v2/sessions` combines `workspace` and `context_ref` with AND.
Dolgorae canonicalizes workspace paths, including deleted paths. Gul checks
Workspace membership and both predicates before sorting and paging the results.

### 6.5 Live subscription window

Historical E12/E2 gRPC profile.

One shared channel carries at most eight logical `WatchRunEvents` streams. Admission order is pending Interaction/recovery or active Turn, user-visible Run, recent activity, then stable Run ID. Safety-relevant candidates preempt immediately; ordinary demotion uses 30-second hysteresis. Non-live Runs receive snapshot and pending-Interaction polling with a hard 10-second maximum discovery delay.

Each `RunSubscriptionState` tracks `run_id`, `last_validated_upstream_cursor`, `last_committed_projection_cursor`, `stream_generation`, connection state, last heartbeat, last snapshot refresh, and reconnect attempts. Stream loss never changes Run lifecycle. If the validated cursor is ahead of the committed cursor, Gul first refreshes authoritative snapshots, then resumes from the accepted cursor boundary. Rejected, rewound, or unresolvable cursors also force snapshot refresh. Per-stream bounded queues and projection coalescing turn overflow into `SlowConsumer` for that stream without delaying mutations or other Runs.

Stream termination is classified by wire form. A `RunEventStreamEnd(RUN_TERMINAL)` triggers final Run/timeline/artifact refresh as needed and closes without reconnecting indefinitely. `RunEventStreamEnd(SERVER_SHUTDOWN)` marks the provider unavailable or restarting without failing the Run, reconnects the gateway, and resumes each live Run from its last committed upstream cursor. `SLOW_CONSUMER` is not a `RunEventStreamEnd` enum value in v1: the server closes only that stream with gRPC `RESOURCE_EXHAUSTED` plus typed `SLOW_CONSUMER`; Gul refreshes the required snapshots and resumes from its committed cursor without affecting unary mutations or other Run streams. Other transport failure produces stale/disconnected presentation state, never `RunFailed`, and follows the bounded connection policy.

Dolgorae's event invalidation contract is a mandatory minimum. Gul may add local presentation invalidations, such as FileService or profile refresh, but may never remove an upstream-required aggregate invalidation or required read. Each typed event uses the following exhaustive rule. “Disable only” means the event may remove an unsafe action immediately but cannot enable a mutation until every upstream-required aggregate is fresh at or beyond the event's `ProjectionStamp` and the complete stamps are compatible.

<!-- contract-event-map:start -->
| Envelope/variant | Complete update | Upstream invalidation and required refresh | Gul-local additional effect | Action-evaluator safety |
|---|---|---|---|---|
| `RunStateChanged` | None | Invalidate Run; also invalidate Writer when lifecycle can affect authority. Fetch `GetRun` and conditionally `GetWorkspaceWriterStatus`. | Refresh profile only when a separate generation/capability signal requires it. | Disable affected Run actions until Run/Writer stamps converge. |
| `TurnStateChanged` | Turn status only | Invalidate Run and timeline. Fetch `GetRun` and page timeline to a compatible captured head. | Update transient Turn presentation from the event hint. | Never enables a mutation by itself. |
| `FinalResponseAvailable` | Final-response value | Invalidate Run and timeline. Fetch `GetRun` and page timeline. | Resolve inline data or verified artifact chunks. | No writer action; final state comes from refreshed aggregates. |
| `InteractionOpened` | Interaction identity and kind only | Invalidate Interaction and Run pending count. Fetch `ListPendingInteractions`, `GetRun`, and Controller detail only with a healthy binding. | Raise Interaction priority in the live-window scheduler. | Disable conflicting actions until summary/detail and Run stamps converge. |
| `InteractionResolved` | Interaction outcome only | Invalidate Interaction, Run pending count, and timeline. Fetch `ListPendingInteractions`, `GetRun`, and timeline. | Remove or update the browser card only after authoritative reads. | Disable response action until refreshed. |
| `WriterStateChanged` | Writer generation hint only | Invalidate Writer and Run. Fetch `GetWorkspaceWriterStatus` and `GetRun`. | None. | Disable all writer actions until both refresh and stamps converge. |
| `RecoveryRequired` | Recovery notification only | Invalidate Run and Writer. Fetch `GetRun` and `GetWorkspaceWriterStatus`. | Raise unresolved/recovery presentation priority. | Immediately block conflicting mutations. |
| `RuntimeErrorOccurred` | Diagnostic only | Invalidate Run when the event's Run revision advances beyond the cached stamp; fetch `GetRun` in that case. | Append bounded safe error presentation. | Never marks the Run failed or enables an action by itself. |
| `GenerationChanged` | Generation or epoch only | Invalidate Run, Writer, and Interaction. Fetch `GetRun`, `GetWorkspaceWriterStatus`, and `ListPendingInteractions` plus authorized detail as required. | Re-handshake and refresh Profile when server/profile generation may have changed. | Block affected mutations until every required aggregate refreshes. |
| `WorkspaceChanges` | Workspace-change observation | Invalidate timeline and page it to a compatible captured head. | Invalidate affected FileService/Git presentation paths and perform bounded local refresh. | No authority change. |
| `CommandStarted` | Command observation | Invalidate timeline and page it. | Update bounded operational presentation. | No authority change. |
| `CommandCompleted` | Command observation | Invalidate timeline and page it. | Complete bounded operational presentation. | No authority change. |
| `UsageReported` | Usage observation | Invalidate timeline and page it. | Update bounded usage presentation. | No authority change. |
| `DiagnosticReported` | Diagnostic observation | Invalidate timeline and page it. | Append bounded safe diagnostic presentation. | No authority change. |
| `ReasoningSuppressed` | Suppression metadata | Invalidate timeline and page it. | Record only bounded suppression metadata, never content. | No authority change. |
| `RunEventHeartbeat` | Connection health and advisory durable head only | No semantic aggregate update; fetch snapshots only on gap, rewind, or commit uncertainty. | Update connection health. | No action change. |
| `RunEventStreamEnd(RUN_TERMINAL)` | Subscription terminal marker only | Fetch final Run and required timeline/artifact state. | Close the subscription without endless reconnect. | Use refreshed final state only. |
| `RunEventStreamEnd(SERVER_SHUTDOWN)` | Provider connection interruption only | Reconnect, re-handshake, refresh snapshots, and resume from the committed cursor. | Mark provider unavailable/restarting. | Block mutations while unavailable. |
| typed gRPC `SLOW_CONSUMER` | No semantic update | Refresh the affected Run's required aggregates and resume from its committed cursor. | Terminate only that subscription. | No cross-Run or unary effect. |
| other transport failure | No semantic update | Apply bounded reconnect and snapshot policy. | Mark connection stale/disconnected only. | Block only actions requiring freshness. |
<!-- contract-event-map:end -->

Run, Writer, and Interaction compatibility is established by the complete provider `ProjectionStamp`; timeline compatibility is established by `captured_head_cursor`. A snapshot with a later stamp supersedes an earlier invalidation. Equal stamps are mutually compatible. If state continues to advance while Gul is refreshing, the relevant action remains disabled rather than combining revisions. No partial event enables a mutation while any required aggregate is stale or incompatible.

The frozen-public-v1 capability handshake starts with `GetCapabilities.context.protocol_version = 0` plus Gul's minimum and maximum protocol versions. Under accepted ADR-0056, public-v2 uses protocol 2 from the initial capability query with minimum and maximum both 2. The operation inventory above retains its historical E12/frozen-v1 meaning. It validates Dolgorae and protocol versions, descriptor and credential-schema digests, supported methods, required features, event projection version, Interaction payload contract, client policy, and artifact/Interaction bounds. Every later `RequestContext.protocol_version` equals the negotiated version. A missing or incompatible required field fails closed.

The public descriptor also contains `RuntimeService.ListProfileDiagnostics`, `RunService.SetDefaultEffort`, `RunService.ForkRun`, `RunService.VerifyRun`, and `WriterService.PrepareWriterHandoff`, `CommitWriterHandoff`, and `CancelWriterHandoff`. Gul v0.1 intentionally calls none of them. Their presence does not block compatibility, they are never exposed through a generic passthrough, and future use requires a separate Gul ADR and typed provider-port extension.

### 6.6 Direct Interactive defaults

Run creation requests these semantic values unless the user explicitly selects a supported alternative:

```text
control_mode       = direct_interactive
purpose            = interactive
execution_lane     = dedicated
required_assurance = best_effort_personal_alpha
```

Before StartRun, Gul locally creates and validates a credential carrier under the Dolgorae-owned Gul carrier root, then supplies its derived carrier reference to Dolgorae. Dolgorae verifies and binds the carrier; it does not create the credential or implicitly invent a Gul binding.

E3-T4 provides the launch selector and typed browser handler mounted by E8-T3 over
the user-global Profile registry. It displays compatibility, runtime version,
models and efforts, supported lanes, maximum assurance, and capability summary.
The selected model, effort, lane and assurance are checked against a fresh
`GetProfile` projection. The Policy name is checked against trusted local
preprovisioning; Dolgorae confirms its validity at StartRun. The resulting
prospective configuration includes both choices. The shared read-only lane
requires a separate choice and acknowledgement of its permanent effect.
E2-T3 owns revalidation and the
actual carrier and StartRun mutation; the E8-T3 host mounts the Runtime route.

`shared_readonly` is permanent. The first release blocks a later write request with a typed unsupported-transition result and preserves the source. E4-T4 owns any future `CreateWriteContinuation` flow. Starting a fresh Orchestrated Session is a new launch and is never labeled or recorded as lineage continuation.

Promoting an existing-thread `dedicated` reader to a writer requires verified
Profile transition support. An unsupported or unverified transition blocks that
promotion without offering continuation. A matching same-Run ACTIVE writer may
submit explicit READ or WRITE under the bounded admission rules in Section 6;
it does not acquire new authority or claim a policy transition. An upstream
transition rejection is a typed blocker, never a retryable failure.

## 7. Domain model

### 7.1 RuntimeAttachment

```text
RuntimeAttachment
  id
  provider_kind
  accepted_executable_reference
  expected_version_range
  supported_rpc_api_versions
  binary_identity
  health
  capability_snapshot
  last_compatible_at
```

Health and capabilities are cached projections. A fresh handshake overrides them. The socket path and channel are supervisor-owned ephemeral state and never attachment fields.

### 7.2 WorkspaceEntry

```text
WorkspaceEntry
  id
  display_name
  favorite
  recent_order
  runtime_attachment_id
  runtime_workspace_id
  verified_canonical_root_snapshot
  selected_runtime_profile
  navigation_state
  file_explorer_state
```

`verified_canonical_root_snapshot` is the runtime workspace address and the FileService root. `runtime_workspace_id` verifies provider identity but never replaces the canonical path; a missing, moved, non-UTF8, or mismatched root fails closed and requires reattachment or the typed unsupported-path presentation.

### 7.3 DirectSession

```text
DirectSession
  gul_session_id
  workspace_entry_id
  runtime_provider_id
  runtime_run_id
  controller_binding_reference
  display_name
  presentation_lifecycle
  local_navigation_state
  predecessor_session_id?
```

There is no `codex_thread_id`, `codex_turn_id`, or Gul-owned Turn state machine. Runtime lifecycle shown in the UI is a RuntimeProjection.

The accepted `RunConfigurationProjection` is authoritative for profile, purpose and purpose label, model, current default effort, required capabilities, parent provenance, and instructions identity. Gul updates Direct Session presentation from it after `StartRun`, every `GetRun`/snapshot refresh, Gul restart, and Dolgorae restart. Any local copy is only a cache; the original request never becomes reconnect authority.

`runtime_run_id`, `runtime_turn_id`, `interaction_request_id`, `handoff_id`, and `artifact_id` are typed opaque provider references that convey no authority. Optional references travel in a closed `ProviderReferences` group on validated projections and operation inputs.

### 7.4 RuntimeActivity

`RuntimeActivity` is a discriminated navigation projection. The initial kind is `dolgorae_orchestrated_session`, with one retained DirectSession Primary binding and observer-only child views. SessionProjection records the authorized provider's aggregate revision/status/policy/counts independently of Run ProjectionStamp. A local cache is not membership authority. Future Gorae and Podway variants remain optional; workflow execution identity must not be equated with Session or Run identity.

An independently brokered subagent used by a profile tool is not a
`RuntimeActivity`. Its bounded result appears only inside the owning Direct
Session's parent-Turn chat projection. Child identity does not create a Gul
Controller binding or mutation surface.

### 7.5 ControllerBinding

The database stores only a reference and health metadata:

```text
ControllerBindingReference
  id
  direct_session_id
  credential_store_key
  controller_public_metadata
  binding_health
```

Secret capability bytes reside in create-exclusive files below the capability-advertised `~/.dolgorae/controller-carriers/gul/<installation-id>/` root, outside every Workspace root and every FileService-resolvable path (ADR-0047). SQLite stores only a logical relative key. The store derives the absolute path and immediately before every authorized RPC proves root containment, current-user ownership, `0700` parent modes, `0600` regular-file mode, and absence of symlinks in every relevant component.

`Create` writes credential schema version 1 with a UUIDv7 `controller_id`, `kind=interactive_client`, stable trusted-local `instance_id` and `subject_id`, 32 crypto-random bytes encoded as unpadded base64url, and explicit orchestration_launch with the selected preprovisioned Policy name. It validates the actual advertised schema digest and the `~/.dolgorae/controller-carriers/gul/<installation-id>/` root policy. Creation is exclusive with no overwrite, fsyncs the file and parent, and clears capability buffers where practical. Installation and account identifiers originate in trusted local setup, never a browser field. Gul supplies the validated carrier to StartRun and Dolgorae verifies it before binding. Same-principal successor creation is deferred with E4-T4 and REQ-CTRL-013; it is not a first-release credential-store operation. Neither bytes nor path enter gRPC metadata or ConnectRPC. One distinct credential per Direct Session/Run is Gul policy, not a universal Dolgorae invariant.

Controller adoption is a Gul application workflow, not a credential-store capability. A host-controlled selector supplies a protected carrier reference; the application calls the store's existing validation/resolution operations, invokes side-effect-free provider `VerifyController` against the session's `runtime_run_id`, atomically replaces the binding, and refreshes the Run including its RecoveryProjection, Writer status, pending Interactions, and timeline as needed. It never accepts capability bytes or an arbitrary absolute path through a browser/API message.

E2-T2 implements this boundary in `internal/controller`,
`internal/storage/controller.go` and the historical `internal/composition/controller.go`
(retired by E16-T12; current assembly is in `internal/host/runtime_controller.go`).
The accepted carrier locator is `home/.dolgorae/controller-carriers` with
`<client>/<installation-id>/` descendants; Gul derives its fixed `gul` subtree.
Directory descriptors reject symlinks. Directory identity comparisons keep
Workspace aliases, including macOS case aliases, outside the store; registered
file identity prevents silent retargeting. The 4096-byte limit follows the released capability.
Generation is public binding metadata and stays outside the credential JSON.
The gateway validates each carrier after acquiring transport capacity and
before invoking the generated client. The first StartRun pins its workspace and idempotency key; only that allocation
can retry with the same credential. Durable allocation attempts and binding
transactions exclude unused-carrier removal. Removal moves an entry to a
private temporary name and verifies its pinned identity before unlinking.

`Host.AdoptController` derives the account subject locally and accepts a logical
filename under that protected root. It exposes no browser route. The application
compares the public Run/Controller principal, invokes `VerifyController`,
revalidates the selected file and atomically replaces the exact prior binding.
The readiness gate closes before replacement. Fresh Run/configuration/recovery,
Writer, pending and Controller Interaction, timeline and artifact reads follow;
the common aggregate refresher reads each pending Controller Interaction Card
before completing Interaction freshness, including after reconnect or restart.
The reconnect loop restores readiness only after full convergence. An ambiguous
verification or refresh leaves mutations blocked. Protected files are never
reset or rotated by Gul. E2-T2 is complete for this carrier/adoption scope.


### 7.6 RuntimeProjection

`RuntimeProjection` is a composed Gul presentation view over independently validated provider aggregates. It is not one upstream snapshot and is never treated as an authorization token.

```text
RuntimeProjection
  provider_id
  runtime_object_id
  observed_at
  freshness
  observation_mode
  run_lifecycle
  thread_presence
  active_turn
  pending_interaction
  control_mode
  execution_lane
  final_response
  interaction_summary
  writer_authority
  writer_generation
  effective_policy
  policy_verification
  profile_capabilities
  profile_compatibility
  access_policy_transition_support
  background_execution
  requested_assurance
  achieved_assurance
  recovery_state
  required_recovery_action
  lineage
  run_configuration
  run_projection_stamp
  writer_projection_stamp
  interaction_projection_stamp
  timeline_captured_head_cursor
  invalidated_aggregates
  gul_action_set
```

Each independently fetched provider aggregate is stored as a cache record with explicit convergence metadata:

```text
ValidatedAggregate<T>
  value
  projection_stamp
  observed_at
  freshness
  invalidated_by_cursor?
  required_at_least_stamp?

ProjectionConvergenceState
  run_stamp?
  writer_stamp?
  interaction_stamp?
  timeline_captured_head_cursor?
  invalidated_aggregates
  last_invalidation_cursor?
```

`ProjectionStamp` retains the provider's `captured_head_cursor`, `run_state_revision`, `writer_state_revision`, and `interaction_state_revision`. An event invalidation records the minimum stamp that a later snapshot must satisfy. A later stamp supersedes the invalidation, equal complete stamps are mutually compatible, and continuously advancing stamps keep the affected action disabled. Timeline freshness is checked separately through `captured_head_cursor`. On Gul or gateway restart every provider aggregate is marked stale until refreshed, even when cached stamps are retained for diagnostics and safe replay positioning.

`gul_action_set` is derived locally from fresh typed inputs and is reevaluated at every mutation endpoint. It may disable an action from a partial event immediately, but it may enable one only when all required aggregates are fresh and their complete stamps are compatible under the provider contract. Upstream cursors live only in `ObservationCheckpoint(provider_id, runtime_object_id, stream_kind, last_validated_cursor, last_committed_cursor)`; DirectSession records contain no cursor.

Additional infrastructure-facing domain records are:

```text
RunSubscriptionState
  run_id, last_validated_upstream_cursor, last_committed_projection_cursor
  stream_generation, connection_state, last_heartbeat_at
  last_snapshot_refresh_at, reconnect_attempt_count

ProviderOperationAttempt
  operation_id, semantic_operation, target_reference
  idempotency_key?, controller_reference_set?
  normalized_request_sha256?
  replay_material_reference?, replay_availability
  deadline, state, reconciliation_operation, created_at, updated_at

ProviderReplayEnvelope
  operation_id, operation_kind
  canonical_request_schema_version
  canonical_request_sha256
  canonical_request_material
  controller_references
  created_at, expires_at

ReplayControllerReference
  role
  expected_controller_id
  credential_store_key?
  direct_session_binding_id?
```

`ProviderOperationAttempt` and `ProviderReplayEnvelope` are Gul coordination state, not runtime authority. The first-release replay envelope is allowed only for `StartRun`, is stored outside SQLite as an exclusive owner-only bounded file, and contains no Controller capability bytes, protected Interaction input, `SubmitTurn` prompt, image bytes, carrier path, or socket path. Its role-tagged Controller references contain only expected public Controller IDs and logical credential-store or Direct Session binding keys. The operation row stores only the replay envelope's logical reference, digest, and equivalent non-secret reference metadata. A resolved envelope is deleted immediately. An unresolved envelope expires after at most 72 hours in v0.1, may be configured to expire sooner, and is purged at startup and at least every six hours; expiry removes canonical material and replay availability while the non-secret attempt remains visible as `OutcomeUnknown` until authoritative evidence or explicit operator handling resolves it.

The single closed evaluator consumes an `ActionEvaluationInput` composed of typed provider state plus Gul-owned state:

```text
ActionEvaluationInput
  run_lifecycle, thread_presence, active_turn, pending_interaction
  control_mode, execution_lane
  writer_authority, writer_generation
  effective_policy, policy_verification
  profile_capabilities, profile_compatibility
  access_policy_transition_support
  background_execution, requested_assurance, achieved_assurance
  recovery_state, required_recovery_action, lineage
  run_projection_stamp, writer_projection_stamp, interaction_projection_stamp
  timeline_captured_head_cursor, invalidated_aggregates
  controller_binding_health
  direct_session_ownership
  unresolved_mutation_state
  provider_compatibility_state
  orchestrated_session_projection, session_revision, session_freshness
  aggregate_close_intent, owned_work_counts, explicit_interrupt_consent
```

Every field is independently required even when another aggregate appears to imply it. Missing, unknown, string-only, stale, or stamp-incompatible decision input yields `BlockedByProviderCompatibility` or `RequiresFreshSnapshot`; it is never inferred from writer, policy, lifecycle, or diagnostic text. Both UI rendering and every mutation endpoint evaluate this same structure. Aggregate revision has its own domain and is not compared for equality with Run stamps. Session-wide action eligibility requires a fresh authorized aggregate observation; the provider still rechecks actual state at mutation admission.

The historical E4-T3 implementation used `internal/action.Input` and the pure
`Evaluate` function for this contract; E16-T12 retires that service. Current v2
eligibility belongs to engine and the checked public contract. The checked adapter reads Run, workspace Writer,
Profile, pending Interaction, timeline head and authorized root aggregate facts.
Ownerless workspace-status Writer stamps contain only the workspace Writer revision; another
owner's Run and Interaction revisions remain in that owner's domain. The local
repository adds Controller health, subject ownership, invalidation floor and
unresolved operation metadata. Aggregate required actions remain independent
from its recovery classification.

`WriterActionService` exposes the shared result and performs guarded Acquire or
Release once with a freshly read Run revision. Accepted responses display the
provider projection and require a new complete snapshot before further actions.
The published Release response is the ownerless workspace Writer projection:
UNKNOWN/UNVERIFIED access, no Run lane or assurance, and only the workspace
Writer revision. Gul refreshes the Run independently after Release.
The initial threadless Unknown/Unverified policy permits the first eligible Turn
without claiming verified WRITE before its accepted provider response.
The Interaction service uses the same evaluator before response admission.
`RequireSubmit` is the admission port for later Submit assembly. Primary
lifecycle, Controller adoption and session-close flags are classifications;
E2/E5 own their execution, and E8 owns authenticated product route assembly.
The isolated Writer panel, prompt draft and Interaction components consume only
these Gul flags and typed blockers. They do not mount a runtime route.

## 8. Direct Session flows

### 8.1 Workspace registration

1. An existing path is selected either through the Wails directory picker on the host or through bounded server-side browsing restricted to the host-configured workspace-root allowlist. The allowlist is canonically resolved when configuration loads; a browse request carries an allowlist entry plus a relative path, never an absolute path.
2. Gul validates the path locally and proves containment beneath the selected allowlist root when the request came from browsing.
3. On first attachment Gul calls `InspectWorkspace` with that host-controlled absolute path and no expected Runtime Workspace ID. The provider inspects an already initialized workspace with a provisioned compatible Runtime Profile and returns its canonical root and Runtime Workspace ID/digest.
4. Gul verifies the returned root and identity, stores WorkspaceEntry metadata, and supplies the stored canonical path plus expected Runtime Workspace ID on every later revalidation. Every later workspace-scoped call uses a `WorkspaceRef` built from that attachment. It returns typed `workspace_not_provisioned`, `profile_missing`, or identity-mismatch blockers as applicable. Gul never invokes `init`, provisions a profile, or trusts a browser-supplied provider path or workspace ID.
5. FileService uses that verified snapshot for subsequent relative-path access.

Remote clients cannot supply an absolute path. Registration browsing never resolves or reveals anything outside the allowlist: outside-root, traversal, and symlink-escape probes return one indistinguishable typed error. Case-variant provider-private paths stay denied; in-root case aliases resolve under REQ-WS-010. An empty allowlist or one containing only missing selections disables server-side browsing while leaving the host picker available. Missing selections do not block valid roots or startup; invalid, unsafe and provider-private roots still disable the entire registration allowlist.

### 8.2 Submit

The browser sends Gul Session ID, prompt, an explicit closed `write_intent` of `READ` or `WRITE`, optional image references, and optional effort override. The backend authenticates and applies CSRF/Origin checks, resolves DirectSession, refreshes the closed action evaluation, derives a subject-bound operation identity from the client attempt label and persists/reuses that backend-owned identity, revalidates the Controller carrier, validates local images through the same resolved-path private-root guard, and invokes typed `SubmitTurn`. A write intent never substitutes for provider writer authority, except that the provider-defined first write Turn is the activation mechanism for an eligible threadless Run.

The normalized Turn request remains in memory only for the lifetime of the active operation. If the response is lost while the same Gul process still holds the exact bytes, application replay may use the original idempotency key under the accepted provider policy. Gul does not persist the prompt or image bytes for crash-safe replay. After process restart it reconciles through `GetRun` and timeline, preserves `OutcomeUnknown` when acceptance cannot be proved, and never automatically submits a reconstructed or new Turn.

### 8.2.1 Human prompt admission and history

While a Primary Turn is active, the composer keeps a draft without creating a
provider queue item. Explicit send requires authoritative terminal evidence and
fresh action/session eligibility. No automatic send on idle, auto-interrupt, or
steering is allowed. The backend and provider recheck busy admission to prevent
multi-client races. Exact replay of an accepted identity is not a fresh submit.
Explicit interruption has its own confirmation/unknown-outcome path. Current
Interaction answers remain possible while the Turn is waiting.

Prompt History is a separate projection of Primary USER_INPUT_ACCEPTED timeline
items. Stable Run/item/cursor/Turn identity drives ordering and deduplication;
matching text does not. Show ordinal, provider time, original preview/full body,
and Turn navigation. Inline prompt previews appear in the history list. When a
prompt contains only an artifact reference, opening that item reads the
authorized original and verifies its length, digest and UTF-8 before showing
the preview and full text. Collapsing the original keeps the verified preview
visible for that item. Rejected,
pending, draft, and unknown attempts are not silently inserted into accepted
history. Full pagination and restart/close restore the same original history.
The timeline cache is not a resend queue and never authorizes mutation replay.

### 8.3 Interaction

```text
Dolgorae interaction summary            observer-safe; carries no decision context
  → Gul Controller-only fetch of ControllerInteraction
  → per-kind allowlist projection into an Interaction Card
  → Gul event bridge
  → browser card and user response
  → Gul Controller-only resolve
  → Dolgorae authoritative result
```

The stream event is only a notification. The observer summary carries only the accepted safe fields: interaction/request ID, created time, nullable expiry and resolution times, kind, status, Controller kind, protected-input marker, and the final typed user-escalation boolean. It may not contain Controller-sensitive decision material. Any human-readable escalation explanation is a non-authoritative Gul presentation derived from typed state, never a substitute for that boolean. The backend fetches `ControllerInteraction` through the session's binding, merges both shapes by interaction/request ID, and projects a Gul-owned **Interaction Card** typed per kind under a strict allowlist. `expires_at=null` means no upstream expiry. The browser never receives either upstream message directly.

New card mapping uses the E12-T1-pinned TASK-053 typed Protobuf `ControllerInteraction.payload` oneof and client policy. Generated `CommandApprovalInteraction`, `FileChangeApprovalInteraction`, `UserInputInteraction`, and `UnsupportedInteraction` variants are mapped exhaustively; unknown required variants and kind/variant mismatches fail closed. The Protobuf envelope, projection stamp, maximum safe payload size, and per-kind field allowlist are validated before domain mapping. Gul never parses arbitrary JSON based only on `summary.kind`, and each card exposes only fields allowed for that kind.

Codex 0.169 can emit a command as one string with a system shell followed by
`-lc`. Gul displays the known `/bin/bash`, `/bin/sh`, and `/bin/zsh` prefixes
and checks the script and all other arguments for private paths.

Only the bound backend may fetch `ControllerInteraction`. Advertised kinds are classified supported or unsupported; unknown or unclassified kinds fail closed as visible blockers and are never dropped or auto-resolved. For Gorae-managed work, Gul receives only Gorae-level escalation and cannot resolve the internal Dolgorae interaction.

An interaction the provider marks protected requests secret material from the user. That answer is a second secret class alongside Controller capabilities: it is size-checked in memory before parsing and before forwarding, then travels browser → backend → one `ResolveInteraction` RPC body bounded by `min(maximum_response_bytes, Gul's 64 KiB cap)`, never through a file carrier or gRPC metadata. Safe payload decoding is independently bounded by `min(maximum_safe_payload_bytes, GUL_MAX_SAFE_INTERACTION_PAYLOAD_BYTES)`, where the Gul v0.1 local cap is exactly 8 MiB. Rejected or accepted values never enter SQLite, a retry queue, the client event journal, projection cache, logs, metrics, traces, diagnostics, error text, or browser storage; transient buffers are cleared where practical. The Interaction ID, idempotency key, attempt state, and non-secret metadata may be persisted, but response JSON and secret-derived values may not. Protected-response RPCs are excluded from automatic gRPC retries. After a lost response Gul refreshes summary and authorized full Interaction state; if resolved it finishes locally, if pending it asks the user for the value again, and if neither can be proven it preserves unresolved state.

### 8.4 Writer

Writer display includes authority state/generation, effective access/verification, lane, requested/achieved assurance, owner reference, blocker, and Gul-derived actions. `WRITE` is derived only from:

```text
writer_authority.state = active
AND effective_policy.access = write
AND effective_policy.verification = verified
```

Acquire and release are upstream commands. Writer status is an observation read, so writer state stays visible even when a Controller binding is missing or unhealthy. Acquire is offered only for an eligible existing-thread Run; it is absent for a threadless Run when `threadless_acquire_write=false`.

The first-release closed evaluator emits only `CanSubmitRead`, `CanSubmitWrite`, `CanAcquireWriter`, `CanReleaseWriter`, `CanInterrupt`, `CanResolveInteraction`, `CanRecover`, `CanReconcile`, `CanAdoptController`, `CanPausePrimary`, `CanResumePrimary`, `CanRequestSessionClose`, `RequiresCloseConfirmation`, `RequiresOperatorAction`, `RequiresFreshSnapshot`, `BlockedByOutcomeUnknown`, `BlockedByCredentialState`, `BlockedByBackgroundExecution`, and `BlockedByProviderCompatibility`. These are Gul-owned decisions, not upstream RPC enums. Close request eligibility never asserts that closure is already complete; active owned work or typed UNVERIFIED background requires explicit interrupt confirmation. Root Close can then ask the Broker to settle owned effects under the independent freshness, authentication, ownership, capability, outcome and recovery guards. Background uncertainty still blocks ordinary Submit, Acquire and Release. A continuation-required state maps to a typed unsupported blocker, not a successor action. Inputs are the typed Run projection, workspace-writer projection, profile capabilities/compatibility, effective access and verification, transition support, lane, writer authority and generation, requested/achieved assurance, background execution, recovery/action state, lineage, Controller-binding health, Gul session ownership, and unresolved operation state. Missing, unrecognized enum, malformed or string-only decision state fails closed. Declared UNKNOWN/UNVERIFIED values follow their explicit per-action rules.

Because every Gul Direct Session holds its own Controller (ADR-0035), any other session that owns the writer is a different Controller upstream, and the provider's same-controller handoff precondition never holds. Writer transfer is therefore Release in the owning session followed by a separate Acquire in the target session. Gul presents the intervening unowned window, keeps no queue or reservation, and reports a competing acquisition from the provider result. When the owning Controller is one of Gul's own sessions, Gul may offer navigation to it where the provider allows Release from there; when the owner is outside Gul, no mutation action is offered.

### 8.5 Presentation versus runtime lifecycle

Rename, favorite, archive/hide, panel state, browser close, and navigation are local. Pause, resume, and interrupt are Primary-scoped provider operations. Close is a root provider operation over the whole owned aggregate. Delete and successor are absent from the first release. Hiding or removing a presentation record never implicitly mutates the Run.

Recover and Reconcile are provider operations exposed only through an advertised RecoveryCapability.

### 8.5.1 Whole-session close and read-only results

The E5-T1 close coordinator uses the Primary Controller and root CloseRun only,
after E4-T3 supplies eligibility/confirmation and E3-T3 supplies aggregate reads.
A declared browser route is unavailable until that coordinator is complete.
Without interrupt intent,
active owned work is a typed busy rejection. With explicit confirmation, the
Broker records closing intent, stops new admissions, and handles all owned
Specialist work. Gul displays closing/pending until GetOrchestratedSession and
fresh Run projections prove closure. Unknown work is not reported closed.
Never loop over children or stop shared Profile Servers. History/results/files
are retained; hide/navigation/browser exit is not close. Pause/Interrupt is
Primary-scoped and is not presented as an aggregate-wide pause.

ListOrchestratedSessionResults provides typed stable publication records and
permitted Primary-owned ArtifactRef values, using bounded captured-head pages.
GetArtifact/ReadArtifactChunk use that Primary RunRef and its Controller. Do not
parse model links, read private stores, or fabricate a Primary final response
for a Specialist result. Reads do not acknowledge Primary delivery or reexecute
work. Session revision and Run stamps are independent observations; neither
is synthesized from the other's counter.

Refresh aggregate and result snapshots on opening/reconnect, relevant Run
notifications, and a coalesced bounded schedule while owned work or closure is
in progress. Aggregate-only changes need not emit a Primary Run event; event-only
refresh would miss them. Stale aggregate state disables affected actions and
never becomes an empty count. Root Recover/Reconcile accounts for retained
aggregate-close intent under the provider contract, followed by fresh separate
Run/Session/Writer/Interaction reads. It does not auto-resume paused work.

### 8.6 Externally reset Controller adoption

An operator uses a local terminal outside Gul to reset/provision a Controller capability into an approved protected carrier. A browser may request adoption mode but cannot submit a path. Gul.app uses the host-controlled picker; headless mode requires an explicit host-local console workflow that supplies the selection directly to the core and is unavailable through ConnectRPC. Gul validates path, owner, mode, regular-file type, symlink absence, and credential-root policy, calls side-effect-free `VerifyController`, atomically replaces the binding, then refreshes the Run including recovery state, Writer status, pending Interactions, and timeline as needed. Malformed carriers, mismatched Runs, and ambiguous verification fail closed; Gul never receives or uses the Operator capability.

### 8.7 Timeline reconstruction

Opening or reconnecting a Direct Session performs `GetRun`, then `ListRunTimelineItems` after the stored timeline checkpoint, validates Run and Turn identities, merges provider chronology into a non-authoritative presentation cache, and publishes one coalesced browser snapshot. Unknown or non-approved timeline kinds are rejected or redacted according to the accepted safe-timeline inventory. Missing TimelineCapability is a compatibility blocker.

The E4-T5 reader also exposes bounded `ListConversation` pages and
`GetConversationEntry` originals through the DirectSession handler mounted by E8-T3.
Conversation entries use Gul IDs and closed kinds/statuses for accepted human
input, final responses, Interaction openings/resolutions and Turn termination.
A fresh traversal rebuilds the validated prefix; stable metadata-derived IDs let
reconnect reads merge without text-based deduplication. A timeline older than
the authorized Run snapshot is unavailable rather than fresh.

### 8.8 Artifact presentation

Artifact references remain opaque. Dolgorae's inline-final-response and maximum-artifact values are provider wire capabilities; Gul's 256 KiB inline-browser threshold, preferred 256 KiB chunk size, and 64 MiB artifact cap are local presentation/safety limits. A 300 KiB inline provider response is therefore not a protocol violation: Gul may turn it into a bounded browser presentation object. Effective artifact size is `min(provider maximum, 64 MiB)` and each unary chunk request is no larger than both the advertised maximum and Gul's preferred size. Gul verifies exact total length plus SHA-256 before presentation. Safe Markdown is rendered under the Gul allowlist; content is never executed, automatically opened, or interpreted as a local filesystem path.

## 9. Application API

The inventory below is the Required State design target; planned operations are
not necessarily declared today. `api/proto/gul/v2/gul.proto` now owns the
implemented browser wire surface. The checked bundle and server ship together;
AuthService retains its cookie, Origin and CSRF boundary. FileService owns both
attachment staging and contained file reads. Browser v1 is unmounted and its
proto/generated outputs are removed. Frozen provider-v1 contracts remain separate.
Section 19 retains the historical E14 assembly and later member outcomes.

All browser APIs are Protobuf-defined ConnectRPC. Mutations are unary, authenticated, CSRF/Origin protected, typed, and governed by each operation's accepted concurrency contract. Client events are server streamed.

```text
AuthService
  FirstRunSetup, Login, Logout, GetSession

RuntimeService
  ListProviders, GetProviderHealth, GetProviderCapabilities,
  ListRuntimeProfiles, CheckCompatibility

WorkspacePresentationService
  ListWorkspaces, RenameWorkspace, SetWorkspaceFavorite,
  SetWorkspaceHidden, GetNavigation, SetNavigation,
  RegisterFromHostSelection,
  ListRegistrableRoots, BrowseRegistrableRoot, RegisterFromAllowlistPath,
  RevalidateWorkspace, RemoveWorkspaceEntry; Get is planned

DirectSessionService
  GetDirectSessionPresentation, ListDirectSessions, RenameDirectSession,
  SetDirectSessionFavorite, SetDirectSessionArchived,
  ListPromptHistory, GetPromptHistoryItem, GetExecutionState,
  ListSpecialistResults,
  Submit, Interrupt, PauseRuntime, ResumeRuntime, CloseRuntime,
  Recover, Reconcile, BeginControllerAdoption; Create is planned

InteractionPresentationService
  ListPending, GetCard, Resolve

WriterActionService
  GetActionState, AcquireWriter, ReleaseWriter

ArtifactPresentationService
  GetMetadata, ReadChunk

FileService
  InspectPath, ListDirectory, ReadPreview, RefreshFiles,
  GetGitStatus, CompareFixedRevisions, WatchFileChanges

ClientEventService
  Subscribe(after_delivery_sequence)

DiagnosticsService
  GetSummary
```

No API returns raw Dolgorae messages, socket or carrier paths, Controller capabilities, private worker identifiers, App Server transport details, arbitrary absolute paths, unclassified artifacts, or arbitrary Git revisions. `BeginControllerAdoption` creates a host-local selection workflow; the browser never submits a carrier path or capability bytes.

`ListRegistrableRoots` and `BrowseRegistrableRoot` expose only allowlist entry identifiers plus relative names, never absolute paths, and `RegisterFromAllowlistPath` accepts an allowlist entry identifier plus a relative path. `InteractionPresentationService.GetCard` returns the allowlisted card, never `ControllerInteraction`. Delete and WriteContinuation routes are absent in the first release. Artifact endpoints return only validated chunks. Writer handoff RPCs are absent.

Every error response carries a stable Gul code and closed action class. The domain distinguishes `TransportUnavailable`, `DeadlineExceeded`, `ProtocolIncompatible`, `ControllerMismatch`, `ControllerCarrierInvalid`, `WriteContinuationControllerInvalid`, `WriterConflict`, `ThreadlessRequiresWriteTurn`, `InteractionStale`, `InteractionAlreadyResolved`, `RecoveryRequired`, `OutcomeUnknown`, `SlowConsumer`, `ArtifactUnavailable`, `UnsupportedPathEncoding`, `RunStateConflict`, `RpcServerAlreadyRunning`, `OperatorActionRequired`, `InvalidPageToken`, and `PageTokenExpired`. Mapping uses gRPC status plus typed Dolgorae details and a typed provider-required-action enum; it never parses a human-readable status message or action string.

### 9.1 Browser read contracts

E1-T3 declares these Protobuf-defined Gul application types and their contract
fixtures. They are not aliases for generated Dolgorae messages. Session/item/view
IDs below are Gul-owned opaque references backed by presentation mappings, not
raw provider IDs or credentials. Get remains presentation metadata; it does not
implicitly return complete history or all results.

| Operation | Gul request | Gul response and implementation owner |
| --- | --- | --- |
| DirectSessionService.ListPromptHistory | session_id, optional page_token, page_size | snapshot_id, ordered PromptHistoryItem summaries, optional next_page_token, traversal_complete, freshness and observed_at. E4-T5. |
| DirectSessionService.GetPromptHistoryItem | session_id, prompt_item_id | Stable item identity, ordinal, accepted_at, conversation_entry_id and a typed original-content value: exact inline UTF-8 or authorized Gul artifact reference. E4-T5. |
| DirectSessionService.GetExecutionState | session_id | Gul ExecutionState containing mapped lifecycle/composition/approval policy, safe policy identity, named counts, optional bounded observer-only member status with synthetic Gul references and a truncation flag, close progress and recovery classification, optional Gul close_operation_ref, typed provider_state, state_version, freshness and observed_at. E3-T3 and E5-T1. |
| DirectSessionService.ListDirectSessions | workspace_id | Subject-scoped Gul Direct Session presentation references for locally bound Primary Runs. E3-T3. |
| DirectSessionService.ListSpecialistResults | session_id, optional page_token, page_size | snapshot_id, ordered SpecialistResult summaries, optional next_page_token, traversal_complete, freshness and observed_at. E4-T5. |

PromptHistoryItem contains prompt_item_id, one-based ordinal, accepted_at,
exact-original preview, preview_truncated and conversation_entry_id. A
reference-only prompt obtains its preview when the user opens that item. Prompt
History contains only accepted human input. Ordinals count validated accepted human items from the
start of the retained history, not ledger gaps, local send attempts or timestamps.
The backend tracks validated prefix coverage with its checkpoint. It must not
assign an ordinal from a partial suffix or deduplicate by text. Stable mappings
survive ordinary reconnect and cache rebuild; loss of a valid mapping requires
explicit reattachment or unavailable state, not reassignment to another item.

SpecialistResult contains a Gul result_id and specialist_view_id, safe role label,
publication time/order, typed format, byte_length, SHA-256 and a Gul artifact
reference. Its provider task/result identity and Primary artifact owner remain
backend mappings. GetMetadata/ReadChunk in ArtifactPresentationService revalidate
those mappings, current authorization, size and integrity; a browser must never
supply a raw provider RunRef or artifact path to obtain bytes. Reading never
acknowledges private result delivery.

Pages default to 50 items and accept 1..100, with at most 256 KiB of encoded Gul
metadata per page. A preview is at most 1 KiB of a complete UTF-8 prefix, marked
truncated when shorter than the original. Full originals use the existing 256 KiB
browser-inline threshold and verified artifact reads for larger bodies; previews
are never substituted for full content. All provider and local size limits still
apply independently. An item that cannot fit the metadata contract is a typed
limit error, never silently omitted.

### 9.2 Paging, freshness and authorization boundary

This retained v1 boundary describes the replaced DirectSessionService contract.
The adopted E16 bridge replaces REQ-API-009..011 with the v2 Session and
Conversation services. The current v2 result path described below uses checked
opaque provider pages and revalidates current Root/Controller authority; this
does not make a cursor an artifact-access credential.

A Gul page_token is a bounded opaque handle (maximum 4 KiB), bound to the current
Gul account, session, query kind, projection version, captured snapshot scope and
scan position. The backend retains or authenticates its mapping to provider
cursors. It never forwards the raw provider cursor, publication head, Run stamp,
Controller generation or private identity as a browser token. Each page request
rechecks the authenticated session, binding and applicable provider authority;
the token itself grants no access. Cross-session/query substitution is rejected.

The first history page starts from the validated history prefix and captures an
upper head. Later provider pages can report later heads; Gul keeps the original
upper watermark for that browser traversal and leaves new items for a fresh
traversal. The result list uses the provider's fixed publication-head traversal.
The snapshot_id is a Gul handle for this scope, not a provider cursor in disguise.
The backend may read at most four provider pages per browser request, within the
existing deadline/concurrency budget. A filtered page with no human items may
return an empty items array and a continuation token; it is not end of history.
traversal_complete is true only when the captured scope was fully scanned.

Expired, evicted or restart-invalidated token mappings return PageTokenExpired
and require a fresh traversal. Malformed or wrong-query tokens return
InvalidPageToken; neither case silently restarts pagination or asserts empty
history. Gul may retain valid mappings across restart, but provider-backed
reconstruction and stable item identity do not depend on token survival.
Unknown timeline types and source corruption follow the pinned fail-closed
policy; they are not skipped to fabricate a complete page.

GetExecutionState performs a bounded coalesced authoritative refresh. It returns
an explicit FRESH, STALE or UNAVAILABLE classification; cached authorized data
may accompany STALE but cannot enable a mutation. Unavailable counts are absent,
not zero. state_version is Gul-owned change metadata and cannot replace or be
numerically compared with the independent backend aggregate revision and Run
ProjectionStamps. Every mutation re-evaluates fresh decision inputs regardless
of a browser's displayed state_version. On provider reconnect, refresh execution
state and start or continue valid history/result traversals separately.

ClientEventService supplies Gul-owned invalidation or presentation notifications.
It is not a replacement for paginated reads and must not imply that the complete
history or result collection is present in one delivery replay.

### 9.3 Whole-session close application contract and ownership

CloseRuntime accepts the Gul session_id and explicit interrupt choice under the
existing authenticated mutation-attempt contract. E1-T3 defines CloseOutcome
and its fixture shapes. E4-T3 supplies the shared eligibility/confirmation
classification; E5-T1 owns the complete coordinator and enables the route only
when both that evaluator and E3-T3's execution-state read are available.
E3-T3 may render passive state but cannot install a temporary direct close route.

CloseOutcome distinguishes REJECTED, IN_PROGRESS, CONFIRMED, OUTCOME_UNKNOWN and
RECOVERY_REQUIRED. It carries a Gul close_attempt_id allocated before dispatch,
an optional close_operation_ref when the provider's durable operation is known,
and typed next-observation/recovery information. REJECTED must additionally carry
a Gul-owned rejection object with the existing stable domain error code and
closed action classification, distinguishing authorization, stale revision, busy
and invalid-target outcomes without exposing provider text or private reasons.
The v2 RunActionResponse carries this closed DomainError in its rejection
field only for REJECTED. The code is mapped once before persistence; duplicate
and reopened attempts retain it. The response action derives from the same
closed rejection action. Permanent or unsupported lifecycle actions require
external repair rather than a new-key refresh. Requests rejected before Gul
authentication or session authorization use the existing typed ConnectRPC error
and disclose no close attempt or session state.
The reference maps to the
provider operation_id only in the backend; a local attempt ID is not proof of
provider acceptance. GetExecutionState exposes the same Gul close operation
reference after it is discovered through the root query, including response loss.

SESSION_CLOSE_IN_PROGRESS maps to IN_PROGRESS, not a generic error or CONFIRMED.
Only provider-confirmed whole-session settlement permits CONFIRMED. A fresh,
authenticated, correctly scoped modern aggregate with the original close identity,
matching terminal intent/progress, Closed root, zero active/pending/unknown work,
no recovery obligation and no retained Writer is authoritative settlement.
Under the adopted TASK-094 Close contract (dossier Section 0.2), post-close
background UNVERIFIED is an unavailable census rather than that proof; it does
not invalidate the independent terminal settlement. ACTIVE or missing/unknown
background state remains blocking. Gul never relabels UNVERIFIED as verified
absence. Local confirmation follows the corresponding snapshot commit. If a concurrent actor
has stored a newer revision, the original request remains pending for fresh
observation; no additional lifecycle RPC follows that conflict. Snapshot-only
close commits preserve the consumed Watch checkpoint and existing history
metadata. Transport loss without accepted evidence is OUTCOME_UNKNOWN. No automatic tokenless retry
or repeated child commands follow either case. Read GetOrchestratedSession via
the adapter, then required Run/Writer/Interaction projections; use authorized
root recovery only when indicated. E5-T2/T3 test reconnect and fault behavior,
E7-T2 integrates the UI, and E2/E15 supply actual released-provider proof.

## 10. Event and reconnect architecture

### 10.1 Upstream events

Dolgorae owns upstream cursors and events such as Run/Turn state, final response reference, interaction-open notification, writer state, recovery blocker, and runtime error. Gul stores last validated and last projection-committed cursors solely as reconnect metadata. Each v1 typed-Protobuf event uses the accepted generated decoder, validates its projection stamp and identities, and exhaustively maps the closed `oneof` under the Section 6.5 invalidation matrix. Run/Direct Session binding validation, authorization-sensitive enrichment, and safe projection commit precede every Gul delivery allocation; successful envelope decoding alone is insufficient.

### 10.2 Client events

Gul owns browser-facing events such as presentation changes, projection updates, interaction card changes, file invalidation, and runtime disconnect. Each browser record has a global monotonic `delivery_sequence`, Gul-owned session/item/operation references when applicable, correlation ID, allowed payload kind and creation time. Provider/runtime IDs and upstream cursors needed for correlation remain in backend checkpoint metadata and are not serialized into the browser record.

### 10.3 Reconnect

On browser reconnect, Gul authenticates, returns fresh Gul presentation state plus the latest validated provider snapshot, replays retained client events after the supplied delivery sequence, or requests a full snapshot when retention is insufficient. Event replay never invokes a provider mutation.

On provider reconnect, Gul re-establishes the supervised channel, handshakes compatibility, marks every provider aggregate stale, loads authoritative Run, Writer, Interaction, and timeline snapshots with their stamps, converges them under Section 6.5, resumes each Run from its safe cursor boundary, then emits coalesced Gul events. One Run stream may reconnect without disturbing other streams. No mutation is re-enabled until every required aggregate has a compatible fresh stamp.

The upstream cursor uses the accepted Protobuf representation and never becomes a Gul delivery number. A filtered sequence gap is not by itself a fault. A provider-rejected, rewound, unresolvable, or validated-but-uncommitted cursor triggers authoritative snapshot refresh before resumption. Stream transport failure is presented as stale/disconnected observation, not `RunFailed`.

## 11. Persistence

The global-cache/journal details below retain the earlier implementation history.
E16-T12 retires those objects; dossier Section 5.1 and the current T12 note own
per-session storage and migration 20.

The current versioned schema contains these Gul-owned logical tables:

```text
app_account
password_account
web_sessions
runtime_attachments
workspace_entries
workspace_attachments
workspace_favorites
direct_session_presentations
direct_session_favorites
primary_session_bindings
controller_binding_references
navigation_state
client_delivery_counter
client_event_journal
file_explorer_state
runtime_projection_cache
runtime_timeline_cache
observation_checkpoints
observation_checkpoint_stamps
observation_refreshes
client_projection_notifications
provider_operation_attempts
session_close_attempts
session_close_operations
mutation_attempt_details
writer_attempt_details
schema_migrations
```

`workspace_attachments` was added by migration 2. Migration 3 adds the two
favorite tables, and migration 4 adds `primary_session_bindings`. Migration 5
adds `observation_checkpoint_stamps`, `observation_refreshes`, and
`client_projection_notifications`. Migration 6 adds `session_close_attempts`
and `session_close_operations`. Migration 7 adds `mutation_attempt_details`,
and migration 8 adds `writer_attempt_details` with pre-call Writer revision,
generation and dispatch completion. Migration 9 adds `password_account`.
The remaining tables were created by the initial migration.

Prohibited authoritative tables/aggregates include Codex threads, Turns, workspace writer locks, writer generations, pending runtime interactions, native subagents, background processes, and runtime recovery state. A projection table is named and documented as a cache.

Database transactions cover Gul-owned presentation, auth, delivery, non-authoritative projection/timeline cache, projection-stamp and invalidation metadata, and mutation-attempt coordination only. Provider calls never occur while a SQLite transaction is held. `provider_operation_attempts` contains operation identity, normalized-request digest, replay availability, logical replay-material reference, role-tagged logical Controller references, and reconciliation state, not authoritative provider outcome, prompt, protected input, credential bytes, carrier path, socket path, or canonical request bytes.

ADR-0017 pins modernc SQLite `1.57.0`. Every connection enables foreign keys, sets `synchronous=FULL`, and uses a 5-second busy timeout; the database uses WAL mode. One writer connection serializes short write transactions; a separate read-only pool is capped at four connections. Delivery sequence allocation uses `UPDATE ... RETURNING` inside the same `BEGIN IMMEDIATE` transaction as the journal insert. Backup checkpoints WAL, uses `VACUUM INTO` on the destination filesystem, fsyncs the new file and parent, and publishes by atomic no-replace rename; direct copying of the live database is prohibited. Under ADR-0063 (`E35-T1`), pre-step migration rollback backups run for every upgrade from an existing database (`version > 0`), while fresh empty initialization (`version == 0`) skips intermediate `.gul-migration-v*` backups and still runs all 24 migrations, SHA-256 digests, and `verifyDatabaseVersion(24)`.

First-release crash-safe canonical request material for unresolved `StartRun` attempts lives in a separate protected `ProviderReplayStore` below `~/Library/Application Support/Gul/provider-replay/`. Its parent is `0700`, files are exclusive `0600`, all path components are non-symlinked and current-user-owned, material is bounded and versioned, file and parent are fsynced, and files are deleted on terminal resolution or after the fixed 72-hour v0.1 maximum retention, configurable only downward. `PurgeExpired` runs at startup and at least every six hours. Expiry removes replay availability but does not convert an unresolved operation into success or failure. The store never accepts `SubmitTurn` prompts/images or `ResolveInteraction` response bytes, and it never stores an absolute credential path or capability; exact carrier resolution uses the role-tagged logical Controller references.

`runtime_projection_cache` stores each aggregate's complete `ProjectionStamp`, freshness, and invalidation floor; its rows are marked stale at startup before mutation enablement. `runtime_timeline_cache` stores `captured_head_cursor` as non-authoritative metadata; timeline freshness is checked separately through that cursor.

`client_event_journal` stores interaction-card change notifications, never protected interaction input and never a `ControllerInteraction` payload. A protected interaction is re-presented from a fresh provider snapshot on reconnect rather than replayed from the journal.

## 12. FileService and Git boundary

FileService remains a Gul-owned read-only boundary and does not route ordinary reads through Dolgorae. It resolves Workspace Entry, loads its verified root, normalizes a relative path, safely resolves symlinks, proves containment, denies any fully resolved path within `.dolgorae/**`, applies MIME/size/line/image bounds, and performs no mutation or arbitrary command. `.dolgorae` appears only as one non-expandable provider-managed node. Missing, moved, or unverifiable roots fail closed. A provider path containing opaque non-UTF8 bytes yields `ERROR_CODE_UNSUPPORTED_PATH_ENCODING`; Gul neither performs lossy conversion nor logs raw bytes or exposes a manipulable browser path. The UI warns that previews may observe intermediate state while a writer is active.

The bounded host Git adapter may provide status and compare only fixed `HEAD` and Working revisions. It is shell-free and cannot accept arbitrary refs, object IDs, repository paths, or absolute paths. A repository root outside the Workspace never expands visibility. Non-Git workspaces retain normal browsing.

ADR-0018 selects escaped source-only SVG preview. SVG never enters an image or
document renderer in the application origin.

File invalidation uses the ADR-0038 bounded host filesystem watcher scoped to the verified canonical root, with explicit refresh retained as the fallback. The watcher is bounded in watched-node count, queue depth, and coalescing interval, and it discards any event whose fully resolved real path lies within `.dolgorae/**` before that event can affect listing, status, preview, or aggregate state. Because Gul reads the workspace directly, file freshness never requires the upstream operational event projection, so `minimal` stays the default and FileService keeps working while the provider is unavailable.

## 13. Authentication and security

Gul has one local account, server-side browser sessions, password hashing, rate limiting, Origin/CSRF protection, loopback HTTPS/ConnectRPC, and Tailscale Serve HTTPS. Gul's endpoint refuses Funnel; other projects may use it on disjoint ports. Any `Tailscale-Funnel-Request` header receives 403. The host refreshes its closed Serve proof every 30 seconds in an owned background worker. Requests read only the cached result; transient fetch failure may retain last-good proof for less than two minutes, while known unsafe evidence invalidates it immediately. Gul requires a root/background HTTPS route; foreign Foreground routes are allowed only after complete separation proof, with Services and unknown/nested shapes refused. Matching canonical Tailscale CLI/daemon versions must be at least 1.102.4. E16-T4 owns current verification and device/native qualification. The browser never connects directly to Dolgorae and never receives its Unix socket, Controller carrier, private worker identifier, or App Server detail.

ADR-0013 defines host-authorized setup in the local Gul app, bounded Argon2id
hashing, exact UTF-8 password policy and fixed seven-day sessions. The native
shell pins Gul's protected local certificate without adding system trust; remote
browsers use Tailscale Serve's tailnet certificate. Neither network origin nor a
loopback source authorizes first setup. A native setup grant is distinct from a
browser session and from every Dolgorae Controller capability.

The RPC socket root is `~/Library/Caches/Gul/runtime/`, owner-only and outside Workspaces. Every relevant component must be absolute, current-user-owned, restrictive, and non-symlinked. The path is supervisor state, not a user-controlled SQLite field. No TCP fallback or Tailscale exposure exists.

Controller capability rules are stricter than ordinary application secrets:

- never browser-visible or cookie/URL-addressable;
- never stored as plaintext in ordinary SQLite;
- never included in prompt, workspace, event, log, diagnostics, argv, environment, stdin, browser storage, URL, or cookie;
- loaded only for the owning Direct Session and required operation;
- passed only as a path to an owner-only regular protected file outside every Workspace and FileService-resolvable path, revalidated immediately before each authorized RPC and never included in gRPC metadata;
- replaced with a distinct protected capability on successor creation;
- represented in diagnostics only by safe binding health.

Protected interaction input is a second secret class with its own rules:

- accepted from the browser only for one pending protected interaction;
- never written to the client event journal, projection cache, SQLite, logs, metrics, traces, diagnostics, error text, or browser storage;
- forwarded only in one bounded `ResolveInteraction` request body, never a file carrier, gRPC metadata, retry queue, argv, environment, or ordinary stdin;
- discarded after the resolve attempt, whatever the provider result;
- never replayed; a reconnect re-presents the pending card instead.

Canonical replay material is a separate short-lived sensitive class, not a credential or protected Interaction secret. In the first release it is permitted only for `StartRun`, is stored in the owner-only replay store outside every Workspace, is referenced only by a logical key, and is absent from browser APIs, logs, metrics, traces, diagnostics, and the delivery journal. It may contain bounded Controller instructions or handoff text required by the provider idempotency identity, but it never contains capability bytes, carrier/socket paths, a `SubmitTurn` prompt or image, or a protected Interaction answer. Role-tagged Controller references contain only expected Controller IDs and trusted logical store/binding keys. Material is removed immediately on authoritative terminal resolution or by the 72-hour maximum-retention purge; expiry leaves the non-secret attempt unresolved and fail-closed.

Gul never stores or uses an Operator capability and never invokes operator-gated reset. If a Controller is lost, mutations remain blocked until an operator uses the explicit local Machine CLI procedure outside Gul and a host-controlled picker starts verified adoption. The browser cannot provide an arbitrary path.

The credential-storage mechanism is accepted in ADR-0047. Its residual risk is explicit: a capability sits at rest on disk protected by file ownership, file mode, and full-disk encryption rather than by the system keychain, and backup and restore of the credential root are the operator's responsibility.

## 14. Diagnostics and observability

The earlier diagnostic inventory below is historical. E16-T12 implements the
bounded REQ-OBS-003 projection described in the current T12 note; omitted private
host details are not part of the browser or copied summary.

Diagnostics include Gul mode/owner, Wails, Go, frontend, database migration, singleton lock, loopback listener, Tailscale state, supervised RPC child health/restart budget, accepted binary identity, API compatibility, capabilities, channel reachability, per-Run observation mode/checkpoint state, safe errors, and Controller binding health. They do not include socket/carrier paths, App Server process health unless exposed safely, raw stderr, unrestricted paths, capability material, prompts, or reasoning.

Logs are structured, bounded, retained by policy, and keyed by Gul/provider/runtime references plus correlation IDs under `~/Library/Logs/Gul/`. A supervised-server stream is accepted only if it can be bounded and redacted under the pinned contract; otherwise the release is incompatible. Provider raw payloads and opaque path bytes are not ordinary log fields.

### Single-gateway diagnostics, Serve separation, and 1:1 rejection correlation (`E34-T1`)

Each active listener (`protectIngress` on the main HTTPS listener and `libraryHandler` on the loopback HTTP Library listener) wraps ingress with `api.ObserveHTTP`, minting one outermost `X-Gul-Request-Id` UUID reused across ConnectRPC (`requestObservationInterceptor`), Cockpit, and Library handlers (`api.RequestID(ctx)` replaces `library_console.go`'s standalone UUID). HTTP rejections (`401/403/404/409/410/429/503`) emit safe `X-Gul-Error-Code` and `X-Gul-Error-Reason` headers alongside one scrubbed `http.rejected` host log entry containing only `{status, code, reason, request_id, route_pattern, ingress_class}` (dropping arbitrary Host headers, URL paths, queries, cookies, and tokens). Browser views and `auth-client.ts` (which captures transient `401` metadata before clearing session state on sign-in transitions) surface observed metadata through `<ErrorCard>` (`role="alert"`) while keeping iframe handshake errors (`source: "iframe"`) distinct from server API errors (`source: "api"`) and enforcing interface §2.4/§11 sanitization.

In Settings and `gul diagnose --json` (`gul.diagnose/v1`), saved host configuration (`config.json`), effective running state (queried from the verified running owner, including LaunchAgent `flag_overrides` and `restart_required`), and live `TailscaleInspector` status (`serve_health`, `serve_reason`) remain separated across five states (`configured`, `bound`, `local_delivery`, `remote_verified`, `not_tested`). Even when `tailnet_host` is empty (`""`), Serve inspection verifies no foreground, Service, or stale Serve rule still targets Gul's loopback port (`not_tested` prior to first inspection or when the Tailscale CLI is unavailable, then `disabled_clean` or blocked). Invalid host settings (including dev-build `reserved_port`) and oversized tool UDS roots (`E29-FB-001` resolved cleanly alongside `ErrUnixSocketPathLength`) emit structured `SettingsValidationError` (`field`, `code`) details on `InvalidArgument`.

### Haeryong K2 adapter and Library frame

Settings registers the physical Haeryong profile root. The service client
connects to `<profile>/cockpit/api.sock` over peer-UID-verified HTTP/1.1 and
checks the macOS 103-byte socket limit at registration and dial. Discovery
verifies the API declaration, the schema digest, the raw operation manifest
digest and the bound operation index. The client checks the socket generation
before and after dial and at the write boundary. If the socket changes, the
new listener receives business requests after its own discovery. Its event
stream begins without the old listener's cursor.

Gul projects registered Library reads into operation-specific DTOs and
validates their logical paths. Configuration GET and HEAD require the verified
Mac desktop. Remote downloads use `library-file`, an attachment name set by
Gul and `nosniff`. Gul reports Haeryong authentication failures as upstream
unavailability. The browser's Gul session stays active.

Library viewers subscribe to shared fan-in. The broker validates K2 resync
epoch, head and cursor, discards the old replay position and sends a resync and
a fresh snapshot. The viewer checks the current principal and render handle
before forwarding an invalidation. The host journal binds a render to the
producer instance and socket generation. Logout, revocation and expiry queue
`POST /api/v1/render-delivery/principal-end` for that binding. The lost-open
lease is 30 minutes. Mac-local Context staging records the principal, render
session, page and digest in memory. Freshness proof can return 304 or 412
without a body. Remote staging and proof remain closed.

The Mac desktop can change `haeryong_remote_ai_enabled` by revision CAS.
It defaults to false. The router checks the current value at the dispatch
boundary alongside the pinned `features.ai` capability, remote exposure
and Gul's operation policy. The five provider-cost operations have no
production binding in E21-T1.

The Library console mounts the pinned K2 Home, Library, Projects, Versions,
and Reader on Gul's authenticated HTTPS app. Gul hosts Search, Notes and jobs
beside the mount. It clears the K2 Search and annotation feature flags and
keeps Search criteria in a POST body. Library entry strips legacy `q` before
auth starts. Note bodies, excerpts and history are text nodes. An inline
edit checks the native Note and its strong ETag before dispatch. Replaying
a successful edit also checks the live outcome and verifies that the current
Note is still editable at the confirmed ETag. A create with an uncertain
response keeps its draft and original key for reconciliation.

The `Console` endpoint admits the catalog, Reader bootstrap, references,
backlinks, Review, Revisit, inline Notes, preferences, reading-position
reads, jobs and bound write outcomes. Private Search uses the same endpoint.
Each GET carries the server's passive-read marker. The router reserves a
write key and compares its principal, workspace, target, body and CAS before
resolution. It binds an admitted write to the verified producer registration,
instance and socket generation. Responses preserve the declared status and
use `data` and a Gul request ID. Errors carry `code`, `class` and `retryable`.
The browser adapter translates `CURSOR_MISMATCH` and `METADATA_NOT_SUPPLIED`
into the two compatibility reasons expected by K2.

`ConsoleIdentity` returns domain-separated account and journal identifiers
bound to the Library and workspace, along with `local_ingress` (`true` for
Mac-local `Desktop` and loopback `Local` ingresses, `false` for `Remote`) so
Mac-local-only surfaces do not conflate loopback browser access with Tailnet
remote access. `ConsoleEvents` uses one subscription
per mount on the shared broker. It discards producer payloads and forwards a
broker position after the Jobs panel refreshes for resync. An ordinary
invalidation also waits for pending cancellation outcomes and authoritative
job reads. A job refresh failure closes the stream before K2 can advance
its cursor. A Note refresh failure stays in the Notes panel. A readable
busy Library keeps its Jobs panel mounted. The five
provider-cost rows stay outside the console table across both ingresses.

### Library confirmation and native transfer

`/gul.v2.LibraryPanel/` is mounted on the authenticated HTTPS application.
The panel API verifies same-origin Fetch Metadata, session and CSRF, then
charges the operation budget. Only verified Desktop or Tailnet ingress can
reach the panel router. Configuration, configuration outcomes, and native
file operations require Desktop at both boundaries. The dedicated HTTP
Library viewer has no panel routes.

A confirmation moves from pending to in flight when reserved. Before UDS
handoff, Gul revalidates the Workspace attachment, registration and socket
binding. The session gate serializes the final D47 check and the transition
to consumed with revocation. A pre-handoff failure releases the reservation.
After handoff Gul looks up the original plan ID or Note key when an outcome
is uncertain. Raw K2 impact is retained as an `impact_json` string. The
browser displays the original JSON tokens as text.

Native import and save use revocation-bound streaming leases. The I/O timer
starts after the picker and advances with accepted bytes or chunk
acknowledgments. Import walks directory descriptors with `O_NOFOLLOW` and
streams relative file paths with offsets and digests. Save walks and
revalidates the selected parent from its descriptor. A complete stream with
matching length and validator is published exclusively in that directory.
The temporary file is removed on failure.

### Library Wiki Manager (Gate K8, EPIC-012)

Gul pins Haeryong's Gate K8 contract (`internal/cockpit/contracts/haeryong_k2.go`:
`schema.json` `sha256:7ed7e3a1...`, `operation-manifest.json` `sha256:5d165efd...`,
223 operations and 40 error codes including 20 `remote: false` `EPIC-012`
operations) and accepts both 4-field error objects and EPIC-012 3-field error
envelopes (`{code, message, retryable}` without `details`).

`/gul.v2.LibraryManager/` (`internal/delivery/api/library_manager.go` and
`internal/cockpit/router/library_manager.go`) exposes the 11 HTTP `EPIC-012`
Wiki Manager operations plus `operation-outcome` reconciliation strictly on
Mac-local ingresses (`Desktop` and loopback `Local`). `Remote` ingress fails
closed with HTTP `403` at both the HTTP boundary and the router with zero
upstream UDS calls (`E32-FB-001`), and `post-local-v1-manager-mcp-tool`
(`local_only`) is never routed on any ingress. Destructive
`approve-manager-proposal` (`If-Match` CAS + `Idempotency-Key` + outcome lookup)
and `delete-manager-notes-id` enforce Gul Step-Up (`hasStepUp()`) and explicit
confirmation at the UDS handoff boundary; `admit-manager-run` (`cost: "provider"`,
`requires: "features.ai"`) fails closed with `503 FEATURE_NOT_READY` when
`features.ai` is absent and requires explicit user confirmation. All responses
flow through closed server-side projections (`internal/cockpit/contracts/haeryong_manager.go`)
that strip host binary paths and redact host paths/credentials before reaching
the Gul-native `/wiki` slot (`frontend/src/library/wiki-manager.tsx`).

### Library viewer delivery

Under Gate K10 (I6 v2, D54, **Branch B**), Gul serves both published and draft
renders through one streaming reverse proxy (`internal/delivery/api/library_proxy.go`)
mounted at `/r/{token}/...`, `/rd/{token}/...`, and `/__haeryong/loader.js` on
**both** the main HTTPS Tailnet/local gateway and the desktop Library HTTP
loopback listener (`http://127.0.0.1:17425`). The native Library shell runs in
a nonpersistent `WKWebView` at `http://127.0.0.1:<libraryPort>` while the
Tailnet viewer stays on the admitted Serve HTTPS origin, so parent and opaque
sandboxed renderer (`sandbox="allow-scripts allow-forms allow-popups"`,
`frame-src 'self'`, `frame-ancestors 'self'`) always share the parent shell's
origin.

In `internal/desktop/library_darwin.m`, top-level desktop navigation still
injects `X-Gul-Library-Grant` only on main frames for `libraryOrigin`, whereas
child frames (`!action.targetFrame.isMainFrame`) are permitted solely on
`self.origin` for `/r/`, `/rd/`, `/__haeryong/loader.js` (plus `about:blank` /
`about:srcdoc` nested frames) with `X-Gul-Library-Grant` never sent to child
frames and non-renderer shell/HTTPS subframes blocked.

Every reverse-proxy request verifies live UDS peer UID and active Haeryong
registration/workspace/render-token/cleanup-ownership bindings over UDS before
forwarding strictly to Haeryong's UDS-attested `127.0.0.1` content listener,
emits `http.rejected` telemetry with `RequestID` scrubbing,
strips inbound `Cookie`, `Authorization`, `Aquarium-*`, `X-Gul-*`, and
`X-Forwarded-*` headers, injects server-owned `Aquarium-Shell-Origin` and a
single `Aquarium-Origin` (`local` or `remote`; omitted on
`render-delivery/principal-end`), disables upstream redirect following,
enforces a strict response-header allowlist (blocking `Set-Cookie`, `Location`,
`Refresh`, `Clear-Site-Data`, `Link`, `Alt-Svc`, `Access-Control-*`, and
`Content-Security-Policy-Report-Only`), sets `Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self'`,
`Cache-Control: no-store`, and `X-Content-Type-Options: nosniff` (plus
`Access-Control-Allow-Origin: *` only for 200/206/304 responses with `Origin: null`),
and deflects direct top-level document navigations (`Sec-Fetch-Dest: document`).

`LibraryViewerChannel` v3 (`frontend/src/library-viewer.ts`) drops
`allow-same-origin` and `allow-top-navigation-by-user-activation`, validates
`event.origin === "null"` and exact `frameWindow` source along with `session_id`,
SHA-256 `session_proof` (`sha256("haeryong.viewer.session.v1:" + token)`),
one-time `announcement_id`, and generation binding, supports `N1` nested
relative iframe hydration and capability-token-free `reader.open_tab` handling,
and implements all 5 `RenderSessionLease` recovery cases without synthesizing a
sessionless `Close`. Remote Draft reads, `get-drafts-id-file` (attachment-only),
`/rd/` render sessions, publish, `POST /api/v1/drafts/{id}/reject`, and retry
(when `RemoteAIEnabled()` + `features.ai`) work on both local and remote origins
under §11 closed DTO projections, while `PATCH /api/v1/drafts/{id}`, uploads,
imports, `admin_config`, `providers`, and session revocation remain `403`
Mac-local-only.

Tailnet attachments use the existing authenticated `Cockpit/Download` POST.
The Service Worker claims a top-level navigation by its private, random,
one-use transfer ID. It verifies the registering client is alive and checks
the replacing client when the browser supplies it. The tab then starts the
POST and transfers the response stream. The worker receives bytes and
attachment headers.
The application server returns 404 for the synthetic URL. Blob preparation
uses a separate click and a 16 MiB memory ceiling.
An automatic K2 PUT for a null page receives the authoritative GET as a
compatibility response. Explicit saves and validated location changes within
a user-opened native viewer store page path, query and fragment using CAS.
Scroll capture and restore belong to the subsequent renderer integration.

The fixture producer and renderer exercise this boundary through the checked
bundle. Fixture context objects are temporary and tied to the active render
session and page. Haeryong EPIC-014 can reuse the
[Library fixture harness](../TESTING.md#e20-t2-library-shell).

## 15. Recovery and failure policy

Startup order is: acquire the singleton lock; load configuration and validate the Dolgorae-owned Gul credential subtree; open/migrate SQLite; start the authenticated loopback listener; discover and verify Dolgorae; allocate and validate the private socket parent and unused pathname; start the RPC server; verify the Dolgorae-created socket; complete readiness and compatibility handshake; establish the shared channel; load Workspace/Direct Session presentation; verify Controller bindings; fetch authoritative Runs including recovery/configuration, Writer status, pending/Controller Interactions, and timeline; resume Run observation; then enable runtime mutations only for compatible healthy bindings.

Dolgorae sets the socket to `0600` after binding it inside the private parent.
During startup, Gul waits for that mode within the existing deadline before
connecting. A different owner or node type fails the check immediately.

RPC gateway exit marks every provider aggregate stale/disconnected but does not change Run, Turn, interaction, writer, or policy state. Gul applies its bounded restart policy, re-handshakes, reconstructs Run/Writer/Interaction/timeline aggregates with complete stamps, and converges them before re-enabling mutations. Ambiguous `StartRun` results use the persisted replay envelope and exact operation identity; ambiguous `SubmitTurn` after process loss reconciles without prompt replay; protected Interaction input is never replayed. Tokenless operations use fresh authoritative reads. Browser/Tailscale loss affects only delivery. Gul never restarts or reconciles App Server. Controller loss is not reset in product; verified adoption after an external terminal reset is the only recovery path.

Two failure classes are presented distinctly from ordinary errors:

- **Unresolved outcome.** When the provider reports an unknown turn outcome, writer authority blocked as unknown, a required recovery, or unverified background execution, Gul shows an unresolved state until an authoritative snapshot resolves it. It never renders success, failure, or writer release for an unresolved outcome, and dependent mutations stay blocked. An already Closed root with independently confirmed whole-session terminal settlement follows the post-close rule above: an unavailable census is not the closure proof and is not presented as verified absence.
- **Operator action required.** Provider-side migration, an unavailable or unverifiable provider server, and Controller reset are operator-gated upstream. Gul cannot perform them, so it names the documented external procedure and offers no in-product retry.

Migrated legacy unknown Submit attempts use the exact migration-13 mapping
through the original mutation target, primary Run binding and manual/retired
Session attempt. Generic guards exclude only those mapped historical rows;
the owning Session's manual fence remains in Submit, Interaction, Writer,
action evaluation and Close admission. Local retirement permits distinct new
work without changing the provider outcome or replaying the old request.
Unmapped, pending and modern unknown effects retain their existing fences.

## 15.1 Pre-release and actual-provider development

ADR-0052 organizes development into complete Epics in roadmap order. E12-T1 pins
the new producer lock. E1 builds the shared core, typed ports, SQLite, bundle and
shell foundation, using isolated test dependencies without requiring later
features. E13-T1 then supplies stateful deterministic provider fakes over those
ports. Its scenario drivers verify provider behavior without requiring Gul UI or
coordinators; it does not duplicate their application logic.

Workspace/session, event/history/approval, close/recovery, files and UI Epics
complete their own scoped behaviors using that harness. E8 delivers account and
cookie protection together with shell/headless/PWA/tailnet packaging. Product
access stays denied before real Gul authentication is installed; test principals
are isolated injections, never production bypasses.

E14-T1 verifies the assembled authenticated core/bundle/API and feature flows
against explicit fakes, then records the unverified live boundaries. E12-T2/T3
are retained as Retired identities, replaced by E13-T1/E14-T1. Tests exercise
actual application code, not screenshots or universal-success stubs. Fakes are
unavailable to production dependency fallback. E2-T0 then pins the released
v0.1.3 artifact; E2/E15 qualify real gateway, carrier, RPC, production headless
assembly, multi-browser and restart/close boundaries through the same ports.
A foundation Task never claims complete authenticated or live assembly evidence.

## 15.2 Read-only Podway observations

The CLI runner probes `version --json --identity` in `/` after confirming
`/.git` is absent. The exact pre-PANEL v0.2.19 version and digest identify the
interim read set, error table and flagless archive list. For other identities,
`version --json --read-schemas` uses the same binary path, scrubbed environment
and deadline. The runner checks both Output v4 results for product, version,
manifest schema and digest parity. It binds twelve generation-2 reads from the
closed PANEL rows by exact route and command, worktree target and schema
intersection. Remote calls also need the producer's remote flag and Gul's
registration and read policy. Workspace-attached reads receive the physical
checkout through `--worktree`.

A tool is incompatible until its saved pin matches the verified identity.
The authenticated Mac desktop registry can display the observed digest when
the pin alone differs. Settings shows both digests and requires confirmation
before saving the replacement value through the existing `SaveTool` revision
check. The host invalidates the cached registration and probes again as it
builds the save response. A Store writer mismatch marks the affected worktree.
Native Podway errors map through the admitted static table after the subprocess,
body and table exit codes agree. The table controls retries. Unknown codes or
classes map to `UNKNOWN_TOOL_ERROR`.

PANEL `archive list` calls `archive list --limit` with a default of 32 and a
maximum of 64. The reader verifies the v3 route, limit and continuation framing.
The router holds the native token in `domain.PageTokens` and returns an opaque
ten-minute `page.next_cursor` scoped to the principal, ingress, Workspace,
physical worktree and manifest pin. Workflows displays the producer's total and
offers a restart from page one after a continuation error. The v0.2.19 v2
window keeps its count and cap notices.

The runner binds DAG pages to the requested session, location, definition
and scope and checks their session revision, scalar offsets and total. It
checks the digest of the joined UTF-8 graph before parsing. A stale token
restarts the query once within the original deadline. Other failures leave
the last complete snapshot available.

Authenticated `POST /gul.v2.Cockpit/ListWorktrees` takes `tool: "podway"`
and a registered `workspace`. Gul checks the tool's exposure and Workspace
scope before Git discovery. The response has `workspace`, `repo_ref`,
`current_worktree_ref` and `worktrees`. The HTTP response also includes
`local_ingress`, which is true for a verified Mac-local browser or desktop
session. Workflows offers item details only after receiving an explicit
true. Invoke verifies ingress again for each `history item` request. Each
row carries `worktree_ref`, `branch` and `head_oid` (nullable), `detached`
and `primary`. Gul keeps
Git's order and omits bare, prunable, missing and private checkouts and paths
with CR or LF. The current checkout is the one containing the attachment.
The project and worktree refs hash the physical Git common directory and
checkout paths under I5. The list operation starts no Podway process.

Watch and ListWorktrees refresh the shared inventory. Invoke accepts an
optional `worktree_ref` from the authorized inventory and defaults to the
current checkout. After an app restart, Invoke returns `invalid_request` for a
sibling `worktree_ref` until ListWorktrees or Watch rebuilds the inventory, so
the E22-T3 UI refreshes the worktree list before using a saved sibling ref.
Before each spawn, the runner rechecks the captured device
and inode and reads `.git` and `commondir` to confirm Git membership. Background
reads require active authorized demand at that point. CLI target rejection
and health use the Workspace ID and the physical directory identity.
Only a fully assembled and digest-verified DAG counts as a successful DAG
read for target health.

A Podway Watch can send `worktree_refs` with the visible rows and
`worktree_ref` with the focused row. The list lets Gul keep sibling rows
current while giving the focused row a 2-second cadence. Other visible rows
poll every 10 seconds. With just `worktree_ref`, the Watch follows that one
row. Omitting both fields follows the attachment's checkout. Focus controls
visibility and focus. Changing the selected row reconnects Watch with its
cursor. A tool-level `resync` has no worktree ref. Workflows marks the
subscribed rows as resyncing, refreshes `ListWorktrees` and starts from a
fresh baseline. If a selected sibling disappears, Workflows falls back to
the verified attachment checkout. A Watch conflict displays the reconnect
status while the inventory is checked. The poll interval starts when the
prior attempt completes. Busy doubles the delay up to 30 seconds.
Maintenance waits 30 seconds and then
60 seconds on repeated failures. The runner shares the one-process-per-worktree
and four-process Podway limits across poll, marker and explicit reads.

A changed compact-status marker (workspace UUID and exact sequence) triggers
`observe` and the current `history dag`. Gul publishes the joined observation
when the workspace, session, revision and selected graph scope agree. The
`podway.status` NDJSON snapshot includes `type: "snapshot"`, `tool: "podway"`,
`source: "podway.status"`, `worktree_ref` and `state`. `cursor` is the
broker's replay position and may be omitted on a baseline or during resync.
`data` holds the compact-status DTO directly. `observe` holds the observation
DTO, and `dag` holds the assembled DAG DTO with its `graph`. These three
fields and the RFC 3339 `observed_at` appear only when a complete observation
is available. `state` is `unknown`, `current`, `stale`, `empty`,
`target_missing` or `target_incompatible`. On failure, `error` contains
only `code`, `class` and `retryable`. Both origins receive projected Watch
data without native mutation guidance or physical paths.

A stale read can retain the last completed observation. Recovery on the same
marker keeps its counters and `observed_at`. A missing target, a missing
session, an uninitialized workspace or a new workspace UUID clears that
observation. Gul retains bounded snapshots for reconnects, keyed by worktree
ref, registration generation and directory identity. It replays frames after
the cursor first, then supplies a baseline for each selected row whose latest
snapshot was absent from replay. Workflows highlights the active attempt
only when `observe.cursor` matches the DAG's session, revision, scope and
definition. It uses history from the same revision for node status and
preserves Podway's exact JSON integers when displaying counters and revisions.

Gul's UI, backend and API expose no FSM edit, jump, skip, force-complete, rerun
or count reset. Users may ask through ordinary prompts judged by the
executing LLM under Podway rules. Only observed Podway state updates the view.
Podway absence leaves chat, history, approval and close available.

### 15.2.1 Checks HTTP contract

Checks uses four authenticated JSON POST operations under
`/gul.v2.Cockpit/`. The Gaori adapter probes `version --json` from `/` and
binds the five public reads plus server-only `config check` by exact command
and envelope schema. The probe requires repository targeting or an omitted
target and `remote: true` for each required read. Each success envelope
carries a non-empty `source.revision`. The pinned OBSRV-006 binary computes
this as SHA-256 over the encoded data and, for list pages, a newline and the
encoded page. The runtime uses the revision as an opaque value.
Gaori defaults to `version --json`, and any saved `--contract` argument
must be removed before switching to `OBSRV-006`.

| Operation | Request | Response |
| --- | --- | --- |
| `ListWorktrees` | `tool: "gaori"` and `workspace` | `workspace`, `repo_ref`, `current_worktree_ref`, `worktrees` and `local_ingress`, with the shared inventory row fields above |
| `Invoke` | `tool: "gaori"`, `workspace`, optional `worktree_ref`, `operation` and `cli` | List and detail carry the DTO and Gul's RFC 3339 `observed_at`. A successful list also carries the native continuation or null as `page.next_cursor`. An unconfigured checkout returns HTTP 200 with `state: "empty"`. |
| `Watch` | `tool: "gaori"`, `workspace`, optional `worktree_refs` and `worktree_ref`, optional `after` and `focus` | NDJSON `ready` with `subscription`, then `snapshot` frames with `tool: "gaori"`, `source: "gaori.runs"`, `worktree_ref`, `state`, `observed_at` and optional broker `cursor`. `current` includes the list DTO in `data`. `empty` omits `data`. A tool-level `resync` asks the browser to refresh inventory and reconnect. |
| `Focus` | `subscription` from Watch and `focus` of `focused`, `visible` or `hidden` | HTTP 204. A hidden Watch pauses its reads. |

| Invoke operation | Selectors |
| --- | --- |
| `runs list` | Optional `Scope` (`standalone`, `scoped` or `all`), `RunID` in explicit `scoped` or `all`, `IncludeRunning`, `Limit` (1–50, default 20) and `Cursor` copied from the prior `page.next_cursor` |
| `runs show` | `RunID` from the row's `native_id` and optional `AttemptID` from its `attempt_id` |
| `excerpt` | `RunID`, `FindingID` from the detail's `failures[].id`, and the selected `AttemptID` |
| `runs stats` | `CommandID` and optional `Limit` (1–50) |
| `runs estimate` | `CommandID`, `ElapsedMillis` (1–86400000) and optional `Limit` (1–50) |

Each read uses `--repo` with a verified physical checkout. The browser
uses the selected worktree for list, detail and excerpt and the attached
checkout for stats and estimate. Runs are identified by `worktree_ref` and
`native_id`. Use `attempt_id` to distinguish scoped reruns. `run_ref` is
present only when the ID fits I5. A commit join requires the producer's
full nonzero `git_revision` and boolean `git_dirty`.

Lists include `data.runs` and `skipped_runs`. Terminal rows show `status`.
Marker rows carry `status: null` and show the producer's advisory
`liveness`. Detail includes the allowlisted failures, nullable
`duration_ms` and optional `redaction_configured`. OBSRV-006 omits
`command_argv` from run detail. Stats and estimate retain their document
schema in `data.schema`. Estimate includes `conditional_remaining`.

Gul passes the optional `--attempt-id` to `runs show` and checks that the
response identifies the requested run and attempt. An explicit excerpt
request first reads detail with the selected attempt. If the selected
failure has a digest, Gul calls `excerpt` with the same checkout, run and
attempt. The result must identify the same run, attempt and failure, report
`digest_status: "verified"` and carry the same `sha256:<64 lowercase hex>`
digest as the detail and the decoded text bytes. Gul then redacts paths
and JSON-encodes the text. Both browser ingresses omit `failure.file`,
host paths and artifact locators. Missing digests and
`excerpt_unverified_legacy` yield `digest_status: "legacy_unverified"`
without content. `attempt_mismatch` and `excerpt_evidence_changed` return
HTTP 409 and prompt the view to discard the excerpt and reload detail
without an attempt selector.

Each visible Watch polls `runs list --scope all --include-running --limit 50`
once and compares the revision of that bounded page. Matching markers retain
the snapshot and Gul observation time. This includes liveness changes in
later rows of the page when the producer revises the page. Watch and
unfiltered first-page Invoke run an internal `config check --json --repo ROOT`
only when both the run count and `skipped_runs` are zero. This precedes Watch
deduplication so adding or removing config can change the state without
changing the list revision. Only `config_not_found` produces `empty`.
`config_invalid` leaves Watch at an empty `current` snapshot and reports
`operator_repair` on Invoke. Browser Invoke rejects `config check` on both
ingresses.

The Checks view resumes Watch with a broker cursor only for the same visible
worktree set. A Gaori resync refreshes inventory and starts a cursorless
Watch. Watch 400 refreshes inventory and falls back to the attached checkout
if the selected sibling disappeared. Watch 409 requires attachment
reconnection. On Invoke, `cursor_invalid` returns HTTP 400 with a refresh
action. The list can then reload page one using the same worktree and
filters. Excerpts and estimates each require a button activation.

### 15.2.2 Docs sync and Usage HTTP contracts

Docs sync (`sanho`) and Usage (`gaebokchi`) reuse `/gul.v2.Cockpit/`:

- **Sanho (`Docs sync`)**: Probes `sanho version --contract --json` from `/`
  and binds Rev 1.5.0 `read_schemas[]` and `errors[]` (`status`, `log`,
  `preview`, `sync --inspect`, `version`, and Mac-only `state --all`, keeping
  `show` excluded and `--refresh`/`--path`/`--workspace` forbidden). Delivered
  EPIC-004 builds run worktree reads with `-C <worktree-root>` from neutral
  `/` and set `ToolRow.polling_enabled = true` only when
  `observation_reads_hardened === true`. When `--contract` returns
  `invalid_arguments`, Gul falls back to `version --json` (`>= v0.2.10`
  numeric) in `cwd` mode with `polling_enabled = false` (explicit-only; `Watch`
  for `tool: "sanho"` returns HTTP 400 and wildcard `Watch` starts no Sanho
  source). On poll-safe builds, `Watch` streams `source: "sanho.status"`
  snapshots (15 s focused worktree / 60 s other listed worktrees, 1
  process/worktree & 2 overall, paused when `Focus` is `hidden`, change marker
  excluding `canonical.data_age_seconds`, backoff on `registry_lock_timeout`
  and `siblings_status.known == false`). Both local and remote `Invoke` and
  `Watch` responses pass through the same allowlisted DTO projection including
  `siblings_status` (`known` + `reason`) while keeping `workspace_id`,
  `actor_email`, host paths, and remote URLs Mac-side.
- **Gaebokchi (`Usage`)**: Probes `gaebokchi version --json` from `/` and
  requires `read_schemas[]` (`gaebokchi.usage-snapshot/v1`, `class:
  "read_with_effect"`, `effects: ["provider-network"]`, `target: "none"`) and
  static `errors[]` covering exits `1`, `2`, `130`, and `143` (pre-EPIC-016
  `v0.1.1` builds fail closed as `incompatible`). `Invoke` supports global
  cache read `operation: "snapshot"` and explicit refresh `operation: ""`
  (single-flight, 5-minute remote cooldown, R2-23 SIGTERM grace, stdout
  document first on exits `0/1/130/143`). Browser DTOs expose reported
  `period` and non-null `reset_at` (omitting null or path-bearing values),
  retain D36 Grok `not_measured` labelling, and redact/escape account labels.

### 15.2.3 Resources (Haepari) observer contract

Resources (`haepari`) is a Mac-local, read-only observer (D16, D33). Gul pins
the released Haepari `v0.1.2` (`EPIC-011`) observer contract embedded in
`internal/cockpit/contracts/haepariobserver/`:
`contract.json` (`haepari-observer.schema.json`,
`sha256:7be9c08bb512b46105698c5b6161510f1b951e8fb6f268ffc45d21f9453dd32e`) and
`operation-manifest.json` (`operations.json`,
`sha256:de59765f090eae3696db8a2a52d0a987f41eedf80040c460502e1a131a87caa4`).

- **Binding.** A registration names an explicit absolute state root and pins
  `installation_id` with a `protocol-range` pin. Save and connect both resolve
  the root with `EvalSymlinks`, require `<root>/control.sock` to fit 103 bytes,
  and persist or compare the physical root; a root that later becomes a
  symlink is `unavailable`. Gul dials the resolved socket through the verified
  peer binding (`peer_check: "uid"` on darwin, `"path-permissions"` elsewhere)
  and never reads `/v1/hello`. Describe must match the pinned installation
  (`instance_id`, read directly and never recomputed after relocation), the
  pinned manifest and contract digests, `content_origins: []`, and the
  protocol range (`protocol_version: 1` at the Describe root).
- **Headers.** Every request, Describe and operations included, carries
  `X-Haepari-Protocol-Min`, `X-Haepari-Protocol-Max` (the inclusive pinned
  range intersected with protocol 1), `X-Haepari-Protocol:
  managed-execution/v1`, and `Host: localhost`. Invoke adds the advisory I2
  audit headers (D9); they never advance the change marker (R4-14). The
  parent-context and lock-grant carriers are reserved and never sent. Gul
  unsets `HAEPARI_PARENT_CONTEXT` and `HAEPARI_LOCK_GRANT` from its own
  process environment as the first step of `runCommand`, before it starts any
  child, and `clirunner` strips them again from every child environment.
- **Request guard.** The 29-entry v0.1.2 manifest admits 7 remote reads and
  marks all other 22 operations `local_only` (`remote: false`), including
  `wait` (`blocking: true`), `lock.wait` (`blocking: true`), `doctor`
  (`effects: ["active-probe"]`), `hello`, `logs`, `artifacts`,
  `operator.projection`, and every mutation. The client admits only `GET`
  Describe, the manifest, the six non-blocking observer reads, and
  `changes.wait`; every other route is refused before dispatch.
- **Invoke operations, arguments, and capability gating.** `resources.list`,
  `resource.inspect`, `jobs.list`, `inspect`, `events`, and `locks.list` are
  reads on every ingress. Arguments are a closed table: list operations take
  `limit` (1–100) and `cursor`; `jobs.list` also takes `resource`, `state`,
  `active=1` (covering every non-finished state, rejected if combined with
  non-empty `state`), and `attribution=1`; `locks.list` takes `lock`,
  `active=1` (matching `queued` and `granted`; draft `state` enum removed),
  and `attribution=1`; `inspect` takes `id` and `attribution=1`;
  `resource.inspect` takes only `id`; `events` takes `id`, decimal `after`,
  and `limit` (1–1000). Headers, bodies, `workspace`, and `worktree_ref` are
  rejected with 400. `changes.wait` is never invocable. Because browsers never
  see Describe capabilities, Gul gates `attribution=1` (`jobs.list`,
  `inspect`, `locks.list`) and `active=1` (`jobs.list`, `locks.list`)
  server-side on `HasCapability("observer-reads/v1")` **before**
  `haepariPageBinding` so Gul page tokens bind to the actual upstream query
  and neither parameter is ever sent without `observer-reads/v1`.
- **Page tokens.** List cursors are replaced by Gul page tokens from a
  Haepari-only store (`domain.MaximumLivePageTokens`). A token binds the
  ingress, installation, operation, gated upstream query without `cursor`,
  account, and principal, and expires after 10 minutes. A stale, foreign, or
  expired token is 400 `refresh`; `more: true` without a non-empty string
  `next_cursor` is `incompatible`. When the live store is full (`E26-FB-007`),
  Gul still returns HTTP 200 with `more: true` and omitted `page`
  (`next_cursor` absent), and the Resources client preserves `more` and
  surfaces the `cursorUnavailable` notice when `more && !next`. `events` keeps
  its integer `after` and `next_cursor`.
- **DTOs and sensitivity allowlist.** Every read is projected to a closed
  allowlist on local, desktop, and remote alike, so handles, paths, recovery
  payloads, `error.message`, manual observer labels, and evidence references
  never reach a browser. Resources keep `resource_id kind availability reason
  capacity occupancy config_revision availability_revision lease_generation
  advisory_grants advisory_queued idle_since`. A job (`jobs.list` item or
  `inspect`) keeps the receipt fields `job_id job_revision job_state
  result_status resource_id slot verdict resource_availability event_cursor`,
  `admission.{sequence, admitted_at}`, `queue_position`, `suite`, and filtered
  `context_refs`. Locks keep `lock_id holder state sequence generation slot
  queued_at queue_deadline granted_at liveness_deadline max_hold_deadline
  liveness_seconds max_hold_seconds ended_at reason forced`, filtered
  `context_refs`, and page `now`. Scalars carrying an absolute path or a
  private ref (percent-encoded forms included) are dropped. `context_refs`
  applies Haepari's element rule — stripping every `aq:haepari:lock-request:*`
  element while retaining other valid I5 refs without paths or duplicates, up
  to 16 (D10, D37). Gul never computes refs for Haepari and never derives them
  from row content (R1-37). Event payloads follow Haepari's published 54-kind
  allowlist (`observer.md#sensitivity-classification-and-event-allowlist`),
  keeping exact field names (including PascalCase `NoOwnedEffect` and nested
  allowlisted subsets for `preparation_stopped`, `interrupted`,
  `queue_blocked`, `awaiting_manual`, `manual_completed`, and
  `manual_preparation_stopped`), omitting empty projected payloads, and
  denying every unlisted kind or field. `holder`, `reason`, and allowlisted
  event strings render as escaped plain text. Successful reads carry
  `observed_at`.
- **Watch sources.** `tool: "haepari"` takes no Workspace, review, or worktree
  selector. `source: "haepari.changes"` is one in-flight `changes.wait` per
  tool for every ingress: requests send only `after` and `timeout`, unwrap
  `haepari.envelope/v1` (`#/$defs/changes_wait_response`, `operation ==
  "changes.wait"`, `ok == true`) on the Haepari path while preserving exact
  uint64 `generation` and validating 32-lowercase-hex `epoch` (keeping
  `DecodeChangeMarker` strictly bare for non-Haepari callers). Its frames
  carry no data and `state: "current"`, and the client re-reads the three
  lists through Invoke. An epoch change is a tool resync. A controller fault
  is reported once per outage as `unavailable` and retried in place after 1 s,
  2 s, then every 5 s. While an outage is reported (`E26-FB-001`), the first
  post-fault `changes.wait` uses a short positive `1 s` timeout (`WaitRecovery`)
  while keeping `waitRetry` escalated and preserving the rule that only a
  successful wait (and recovery snapshot) ends the outage, so an idle
  controller recovers promptly without flapping and subsequent waits return to
  `25 s`. Any other classified wait failure quarantines the source as
  `incompatible`. Losing the binding on refresh sends one `unavailable` or
  `incompatible` frame on `haepari.changes` with `error.code: "binding_lost"`
  (`fanin.BindingLost`, a tool-neutral code), after which the subscription
  holds no Haepari source; the client re-subscribes with backoff to recover.
  The code is the only signal that tells a live loss from an in-place outage.
  `sanitizedFailure` maps a native code equal to `binding_lost` to the
  fallback code, so outage, job-stream, and quarantine frames never carry it.
- **Job streams.** A Watch with `job: "<id>"` adds `source:
  "haepari.job-events"`. Gul reads the events page without `follow`, then
  opens `follow=1` with `after` set to the page's `next_cursor`. A `resync`
  record replaces that source's snapshot only, even at the cursor the follower
  already holds, and `end` stops the stream. At most four job streams run per
  tool, started in first-demand order; a waiting stream reports `busy` until
  it starts. `NOT_FOUND` stops with `target_missing`, `RESULT_UNAVAILABLE`
  stops with `empty`, a stale `after` drops the resume cursor once and
  re-reads, and `unavailable` backs off from 250 ms to 5 s. Any other contract
  failure of one job, classified or not, stops that job with `incompatible`
  and never resyncs the tool. `busy` and terminal states are replayed to late
  viewers, including after a Watch rebuild; `unavailable` is not cached.
- **Job-stream backfill.** Every fresh viewer of a job stream, whether the
  job is running or ended, receives the stream's current snapshot (or its
  replacement) and then live records only; records delivered between that
  snapshot and the viewer's arrival are not replayed. The client therefore
  backfills with Invoke `events` from the snapshot `next_cursor` and
  deduplicates records by cursor.
- **States and errors.** `haepari.changes` reports `current`, `unavailable`,
  and `incompatible`; `haepari.job-events` reports `busy`, `unavailable`,
  `empty`, `target_missing`, and `incompatible`. An explicit `tool: "haepari"`
  Watch returns 503 or 409 when the registration is unavailable or
  incompatible; a wildcard Watch skips Haepari instead of failing. The 6-entry
  error table maps `INVALID_REQUEST` (400 `fix_request`),
  `PROTOCOL_UNSUPPORTED` (400 `incompatible`), `NOT_FOUND` (404
  `target_missing`), `RESULT_UNAVAILABLE` (400 `empty`), `RECOVERY_BLOCKED`
  (409 `operator_repair`), and `STORAGE_UNAVAILABLE` (503 `unavailable`), all
  with `retryable: false`; unknown codes fail closed to `operator_repair`. A
  read failure whose error entry is `unavailable` with `retry: "reconcile"` is
  `unavailable` with `retryable: false` (D52, R1-40).
- **Browser budget.** Library reads, the Usage snapshot, admitted Haepari
  observer reads and admitted Mulgae reads (`router.ObserverReadInvoke`)
  charge the read bucket and hold no stream slot. An admitted Haepari read
  names one of the six observer reads with no Workspace, worktree, CLI, plan,
  key, body, header or stream; it runs under a 10 s deadline. An admitted
  Mulgae read names a `MulgaeReadIDs()` operation with a Workspace and keeps
  the runner deadline. Each admitted observer read also holds an
  observer-read reservation: at most 2 per session and 4 per tool across the
  process. Overflow returns `429 resource_exhausted` at once, and a window
  that holds a reservation survives the idle sweep. Every other Invoke
  charges the mutation bucket and holds a stream slot.
- **Workspace refs route.** `POST /gul.v2.Cockpit/ListWorkspaceRefs` is
  tool-independent; Reviews reuses it. The body is exactly `{}`. The answer is
  `{workspaces: [{workspace, display_name, repo_ref}], unresolved_count,
  observed_at}` for the caller's own subject only (A14), hidden Workspaces
  included, in list order. It serves local, desktop and remote ingress and
  needs neither Dolgorae (D50) nor a tool registration. `repo_ref` is the
  attachment's `anchors.Discover` `aq:git:repo` ref (D12), so Workspaces that
  share a repository share a ref. A non-Git root is omitted without being
  counted. A root that needs reattachment, a discovery error, a timeout, a
  congested slot, a request deadline and every attachment past the first 64
  are omitted and counted in `unresolved_count`. No path, root, device or
  inode leaves the host. Discovery runs in caller-independent flights, one
  per `subject|ID|CanonicalRoot|FileDevice|FileInode` key, with an 8 s flight
  deadline and at most 4 discoveries across the process. A slot is released
  only when the discovery call returns, and the key keeps its in-flight
  marker until then, so a hung root holds one slot at most and a re-request
  for it reports `timeout` without a new discovery; a late result is
  dropped. The request answers within 10 s. A 256-entry cache keeps each
  flight's own outcome (ref, non-Git, reattach, error or `timeout`) for 60 s;
  `congested`, caller cancellation and request deadlines are never cached.
  The cache is separate from the worktree-tool inventory (D50, R2-25). The
  route returns the refs of all the caller's own attachments to any
  authenticated ingress: the caller is the same principal, Workspace names
  are already remote-visible, a ref only confirms a guessed path, and the
  Scenario 6 and Reviews groupings need the whole mapping. A request-scoped
  variant that answers only presented refs was not adopted because it cannot
  supply that grouping without an equivalent disclosure.
- **Resources view.** The area is global: one Watch per tab with
  `{tool: "haepari", focus}`, plus `job` while a job is selected, and never
  `after`. A `resync` before the subscription's first `current` is its
  baseline and shows nothing; a `resync` after a `current` is a tool resync
  and shows a banner until the next full re-read. Frames only trigger
  re-reads: the three lists go through Invoke, plus `inspect` of the selected
  job. The browser never polls and never calls `changes.wait`. At most one
  batch runs plus one pending, and invalidation batches start at least 2 s
  apart through a single trailing timer, the browser half of R4-14. Reads go
  through one Invoke queue per tab (`cockpit-invoke-queue.ts`): list, then
  inspect, then backfill, then join, FIFO within a class. It keeps one
  request in flight while a Watch is open, otherwise two. Gul's own
  `resource_exhausted` is retried after 250 ms, 500 ms and 1 s; a tool 429
  passes through. At most 64 entries wait. Page tokens stay in memory and
  "더 보기" resends the same query with `cursor`, up to 5 appended pages; a
  re-read closes appended pages with a notice. A job snapshot, replacement or
  rebuild snapshot starts a backfill of up to 4 `events` pages from its
  `next_cursor`; a gap row marks where it stopped. A live loss with class
  `unavailable` reopens after 1 s, 2 s, 5 s, then every 15 s; class
  `incompatible`, a 409 or a quarantine wait for a refresh, a health fetch or
  a visibility return. A visibility return during an outage or quarantine
  reopens fresh instead of sending Focus, because a rebuild re-reads
  `locks.list` (requesting `active=1`, gated server-side on
  `observer-reads/v1`) and would report a false `current`. `ResourcesWatch.stopAll`
  aborts queued and in-flight reads before calling `closeStream()` so releasing
  the Watch slot cannot start a queued read during teardown (`E26-FB-003`).
  Every tool string renders as plain text. A lock without an `aq:git:repo` ref
  whose holder parses as a Mulgae run is attributed provisionally by an interim
  join (Scenario 6): it searches at most 16 Workspaces, only the newest 20 runs
  in each, reads each Workspace at most once per 30 s, aborts each read at 5 s
  and retries a pair at most 3 times. A failure leaves the row unattributed and
  never raises a banner.
- **Shared view seams.** Resources and Reviews share the Invoke queue,
  `toolHealthState`, `cockpit-observation.tsx`, `workspace-refs.ts` and the
  observer-read reservation, and both tell a live loss by the
  `binding_lost` code (§15.2.4). The reservation's two side effects on the
  views, a slow Mulgae read and two tabs of one session, are stated in
  §15.2.4 under the Reviews view.
- **E27-T1 settlement.** E27-T1 pinned the released Haepari `v0.1.2`
  observer contract and manifest, finalized enveloped `changes.wait`
  (`#/$defs/changes_wait_response`), server-side `observer-reads/v1` gating,
  the 54-kind event allowlist, `doctor` naming, `RECOVERY_BLOCKED`, and
  `E26-FB-001`/`E26-FB-003`/`E26-FB-007`. Live qualification against an
  isolated temporary `v0.1.2` installation remains owned by E27-T3.

### 15.2.4 Reviews (Mulgae) observation contract

Reviews (`mulgae`) is a read-only I4 CLI observer bound to one Workspace
project root (D16, D33, D49, D51). E27-T2 cut Gul over to the delivered
Mulgae `EPIC-021`/`EPIC-022` contract (`v0.1.29-0.20261216012435-f7032f490c7c`,
7 `read_schemas`, 14 static `errors[]`): `test/acceptance/reviews/`,
`internal/cockpit/contracts/mulgae.go`, and `frontend/src/reviews-*.ts(x)`.

- **Admission.** Settings refuses to save a Mulgae row without a declared
  `PATH` or with a handshake other than `version --json`. A stored row that
  breaks either rule still loads, but the runner reports it as
  `incompatible`, so Settings, Invoke and Watch show one state and no other
  tool is affected. The probe runs from `/`. The handshake must declare
  the six Gul reads (`runs list`, `status`, `inspect`, `findings`,
  `read-finding`, `read-report`) with `class: "read"`, `target: "project"`,
  the exact schemas, `remote: true` on `runs list`, `status`, `inspect` and
  `findings`, `remote: false` on `read-finding` and `read-report`,
  `local_effects` only from `cache` and `lock` (delivered builds declare
  `["lock"]` on all six), and a non-empty static `errors[]` (delivered builds
  declare 14 codes). Additional non-bound reads such as `context`
  (`mulgae.project-context/v1`) pass handshake validation and are skipped
  during read registration so they stay outside Gul's read allowlist. Error
  entries are classified by code, so codes may share an exit code. The
  parent-context and lock-grant carriers are stripped from every child
  environment.
- **Flags and the canonical argv.** Every read is
  `<command> <flags in a fixed order> --output aquarium-json --project-root
  <physical root>`. Gul always sends its defaults, so each distinct native
  request has one argv: `runs list --limit 20`, `inspect --severity low
  --limit 100`, and `findings --limit 100` with a required `--severity`.
  `inspect`, `findings`, `read-finding` and `read-report` require
  `--expected-publication-receipt`; a continuation (`--offset`) requires
  `--expected-content-sha256` of the first part; `read-report` takes at most
  one of `--role` and `--requirement`; `--context-ref` must be a public I5
  ref. `clirunner.MulgaeKeyArgs` returns that argv without `--output` and
  `--project-root`; the store and the fixture key on it. The browser type
  `MulgaeReads` (`frontend/src/platform/library-transport.ts`) keys the six
  reads with the `clirunner.ReadParams` fields each accepts; Reviews UI
  callers import it. `PurposeTerminal`
  admits only `inspect` and `findings`. A request must name a `workspace` and
  must not name a `worktree_ref`. Every refusal is a 400 with zero calls.
- **Rejection and decode validation.** Any document with `schema_version` or a
  `mulgae-command-result.*` schema is `ErrMulgaeCommandResult`: Invoke
  returns 409 `incompatible` and the registration is marked incompatible. A
  success document must carry the read's exact schema, `tool_version`,
  `source.revision` and the read's required members: exact exit-0 `kind`
  allowlists (`runs list` rows and `status`: `status_read` or
  `diagnostic_status_read`; `inspect`: `review_inspected` with `findings[]`
  or status-shaped `status_read`/`diagnostic_status_read` without
  `findings[]`; `findings`: `findings_listed`; content reads: no `kind`),
  nullable `run_state` (`string` or `null`) on `runs list` rows, `status` and
  `inspect`, and mandatory content fields on `read-finding`/`read-report`
  (`content`, `offset`, `total_bytes`, `returned_bytes`, `next_offset` key
  present as `null` or a positive integer, per-read `media_type`—`application/json`
  for `read-finding` and requirement reports, `text/markdown` for role/final
  reports, rejecting simultaneous `requirement_id` and `role`, `encoding: "utf8"`,
  `content_sha256`, and `reasons[]`). Failures are `mulgae.error/v1` documents
  classified through the handshake `errors[]`. A malformed document, an error
  document with exit 0 or an empty stdout is `incompatible`.
- **DTOs and redaction.** One projection per read, parameterized by ingress,
  gives closed DTOs on Invoke and Watch. Fields that hold a `.mulgae/` or
  `mulgae://` locator (in any case, percent-encoded included) and
  `reasons[].artifact_uri` are removed on every ingress, and a finding title
  that holds a locator is dropped. Scalars that carry an absolute path or a
  private ref are dropped. Lineage carries `head_oid`, `head_state`
  (`resolved|unborn|not_applicable|unknown`), `base_oid`, `parent_run_id`,
  `parent_run_ref`, and `context_refs` (public I5 refs, in order and without
  duplicates, up to 16, through the filter Haepari shares,
  `publicContextRefs`). Document-level `reasons[]` are projected on all six
  reads (`runs list` omits row-level `reasons`), with `reasons[].message`
  kept only on local and desktop. The status DTO drops the native
  `publication_receipt` and sets the verified `source.revision` as
  `publication_receipt` only when `kind == "status_read"`, `run_state` is
  terminal, `publication_status == "committed"`, `diagnostic_only` is omitted
  or `false` (explicit `null` or `true` fails closed), and `source.revision`
  does not equal Mulgae's computed fallback SHA-256 observation revision
  (emitted when project binding is unavailable or unstable). `read-finding`
  and `read-report` are local only, expose `total_bytes`, `returned_bytes`,
  `requirement_id`, `media_type`, `encoding`, `offset`, `next_offset`,
  `content_sha256`, `publication_receipt`, `reasons`, and `content`, and
  replace each bearer credential (the keyword and its token), locator,
  absolute path and private ref in `content` with `[redacted]` while keeping
  the surrounding prose. All text is plain.
- **Cursors.** A `next_cursor` must be a bounded string token that holds no
  path and names no private ref. A cursor of the known `<base64url>.<hex>`
  form must decode as strict base64url to a JSON payload; the payload text
  and every string in it are checked too, and any other payload is unsafe.
  A non-string or unsafe cursor makes the document `incompatible`; an unsafe
  cursor in a request is a 400.
- **Authorize.** Polls, terminal fetches and Invoke check Workspace
  `Authorize` immediately before the child starts. A shared flight starts
  only if one of its live waiters authorizes, and every waiter authorizes
  again after the flight before it receives the result.
- **Store, single flight and lock order.** `internal/host/cockpit_mulgae.go`
  owns one host store keyed by scope (Workspace, attachment root, registration
  epoch, generation), read ID and canonical argv. `status` has a 10 s floor
  and `runs list` a 30 s floor, across Watch reconnects and Invoke on every
  ingress. Inside a floor the caller receives the cached success; a failed
  attempt, or a receipt-addressed miss that failed, holds its argv for 10 s.
  A flight whose subprocess started counts against the floor even if every
  waiter cancels, and it stays joinable so a cancel-and-retry loop cannot
  start a second child. A live caller that joins such an abandoned flight
  never receives its cancellation: it looks the key up again and gets the
  floored result, a 429, or a new flight if no child had started.
  A changed Workspace attachment is a different key.
  Reverification, a health change, an explicit invalidation or an
  incompatible observation purges the store; any in-flight read started before
  the purge fails with a retryable scope change (`clirunner.ErrScopeChanged`,
  502) and an empty result, even when its child already spawned and succeeded
  (`E26-FB-009`), and nothing from that flight is stored or counted against
  the floor.
  The store mutex is a leaf: it is never held while taking a registry entry
  lock or calling `Authorize`.
- **429.** A read inside its floor with no cached success returns
  `429 mulgae_cadence` with action `unavailable` and `Retry-After` in whole
  seconds, at least 1.
- **Receipt cache, prefetch and late viewers.** Receipt-addressed reads are
  cached per receipt and argv (at most 64 documents and 16 MiB), and only a
  result whose revision equals the requested receipt is admitted. When a
  watched run reaches a terminal state with a verified receipt, Gul fetches
  `inspect` and `findings` once (`--severity low --limit 100`) and emits them
  as terminal `event` frames on `mulgae.inspect` and `mulgae.findings`.
  Later viewers, refreshed sources and viewers leaving `hidden` receive the
  cached results without a new read, projected for their ingress. An Invoke
  with the same parameters is a cache hit. Content is never polled.
- **Watch.** `{tool: "mulgae", workspace, review?}` gives `source:
  "mulgae.runs"` and, with a `review` run ID, `source: "mulgae.status"`.
  `review` requires `tool: "mulgae"` and a valid `r_<UUIDv7>`; `worktree_ref`
  and `worktree_refs` are rejected. One review is polled at a time; a Watch
  on another review receives a data-free `busy` state on `mulgae.status`
  until the gate admits it. An explicit `tool: "mulgae"` Watch returns 503
  when unavailable, or a structured JSON 409 distinguishing Workspace
  reattachment (`{"code":"reattach_required","class":"target_missing","retryable":false}`,
  `E26-FB-008`) from contract incompatibility
  (`{"code":"incompatible","class":"incompatible","retryable":false}`); a
  wildcard Watch skips Mulgae. Losing the registration on refresh sends one `unavailable`
  or `incompatible` frame on `mulgae.runs` with `error.code:
  "binding_lost"` (`fanin.BindingLost`, as in §15.2.3). Poll failures and
  `stale` frames never carry that code: a native code equal to it is replaced
  by the frame's state name. A read that completed before
  its viewers left still records its poll time, so on reconnect inside the
  floor the source reads the store once before waiting. A store scope change
  emits nothing and keeps the source's cadence.
- **States.** `current` frames carry data. State frames carry only the error
  code, class and `retryable`. On `status`, an error of class
  `target_missing` or `target_incompatible` stops the node with that state,
  and `refresh`, `fix_request` or `denied` stops it as `unavailable`; on
  `runs list` the same classes back off instead. A missing project root is
  `target_missing` with backoff. An `unavailable` or `retry` failure keeps the
  previous data as `stale`, or is `unavailable` without data. The `empty`
  class is `empty`. `operator_repair` is `unavailable` and backs off up to
  60 s. A malformed document quarantines the tool as `incompatible`. A
  per-run failure never invalidates the tool.
- **`local_ingress` and `observed_at`.** Invoke results carry `local_ingress`
  (true on local and desktop) and `observed_at`, the UTC time the store
  fetched the document; Watch frames carry the same `observed_at`.
- **Reviews view.** The area is per Workspace
  (`/cockpit/reviews?workspace=<id>`); the selected run lives only in
  component state. Each tab holds one Watch, `{tool: "mulgae", workspace,
  focus}` plus `review` while a run is selected, never with `after`: every
  open is fresh, and a Workspace change, a selection, a deselection or
  "다시 읽기" closes it and opens a new one. A `resync` before the
  subscription's first runs `current` is its baseline and shows nothing; a
  later `resync` shows a banner and drops appended pages and content. Only a
  runs snapshot whose `error.code` is `binding_lost` is a live loss: class
  `unavailable` closes the stream and reopens after 1 s, 2 s, 5 s, then every
  15 s, and a sliding limiter allows at most 4 automatic reopens in any 60 s
  (opens at 1, 3, 8, 23, 61, 76, 91 and 106 s); class `incompatible` closes
  it until a health fetch or a visibility return reports the tool usable.
  Every other failure frame keeps the stream. Open refusals map by status:
  503 waits with the same backoff, 409 inspects the JSON `code` and maps
  `reattach_required` to Workspace `targetMissing` (`idle`, no backoff) while
  other 409 bodies close as `incompatible`, 429 is `busy` and
  reopens after 5 s, then 15 s, and 400, 401 and 403 stop. No timer calls
  Invoke, and no timer fetches health: the area reads it on open and on
  "다시 읽기", and otherwise at most once per failure episode or visibility
  return, and no more than once per 10 s.
  Invoke runs only on a user action or a terminal receipt, through the
  shared queue (`cockpit-invoke-queue.ts`): `status` on selection and
  `inspect` once per receipt and selection, both class `inspect`; the first
  runs "더 보기" after page 1 changed re-reads page 1 (`list`) to learn its
  cursor, then appends up to 5 pages (`backfill`); findings "더 보기" pages
  up to 10 times (`backfill`); content reads are `inspect`. A terminal
  `event` frame on `mulgae.inspect` or `mulgae.findings` is only a trigger
  for that same `inspect`. A failed or aborted `inspect` keeps its failure
  on the panel, and "다시 읽기" or the next terminal trigger reads that
  receipt once more. A runs page that was still loading when page 1 changed
  is dropped with the `pagesClosed` notice. A selection change, a stop state
  and leaving the Workspace or the area (each Workspace mounts its own
  view state) abort the area's queued and in-flight Invokes, before the
  Watch's queue handle is released. Scenario 5 relies on the receipt cache: a reload
  after the run turned terminal reads `inspect` from the cache, so the
  native `inspect` and `findings` counts for the receipt do not grow. Status
  from Invoke and from the Watch merges by `observed_at`. One
  `runPanelState` maps a declared `error.class` to the run panel state for
  Watch frames and Invoke results alike; a per-run failure never changes the
  area. While another review holds the status gate the panel shows `busy`.
  The finding and report content controls render only when the last Mulgae
  Invoke for the Workspace reported `local_ingress: true`, and the state
  resets on a Workspace change, so the gate fails closed; it is a
  convenience, because the host refuses remote content reads with 403.
  Content is split into lines, filtered, then bounded at 256 KiB or 4,000
  lines; multi-chunk continuation is driven strictly by `next_offset !== null`
  and a continuation whose `content_sha256` differs from the first part
  asks for a refresh. Status-shaped `inspect` documents (`status_read` /
  `diagnostic_status_read`) render their status fields and reasons inside the
  Inspection section without rendering Findings or Content sections. The
  client hides a `.mulgae/` or `mulgae://` locator
  matched on an NFKC copy without format characters: a field value becomes
  "(숨김)" and a free-text token "[숨김]". Every tool string renders as a
  plain text node. `scripts/check-frontend-boundaries.mjs` (run in
  `test-prepare`) rejects in `reviews-*.ts(x)` any Markdown or highlighting
  import, `<a>`/`<area>` element, `createElement("a")` call, or `href=`/`src=`
  attribute alongside the repo-wide frontend DOM-sink, storage, and route
  boundary guards, while `reviews-view.test.tsx` verifies `inert()` DOM
  rendering behaviorally. CI and content
  decisions are advisory labels. The run's `head_oid` is labelled as the
  admission-time HEAD for `stage` (and `workspace` if ever populated, while
  delivered `workspace` runs report `head_oid: null`, `head_state:
  "not_applicable"`) and as target HEAD for `head`, `commit` and `diff`;
  `head_state` renders beside it. A Workspace that the registration's
  `WorkspaceIDs` exclude is `outOfScope`. A tab renders one area, so it holds
  at most two of its session's three streams (the shell Events stream and
  one area Watch); a second tab can push a Watch to 429, which shows `busy`.
  The observer-read reservation has two side effects. A Mulgae read keeps
  its reservation while it waits for the runner, up to the runner deadline
  (30 s by default), and Reviews reads have no 5 s abort like the interim
  join's, so a slow Mulgae can push other tabs and sessions to `busy`, after
  the queue's three retries, for that long. Without an open Watch a tab
  keeps two Invokes in flight, in Resources as in Reviews, so two tabs of
  one session can briefly exceed the per-session cap of 2; the excess is
  retried and may surface as `busy`.
- **Assembled isolation.** `TestDeployInt_CockpitE26D50` keeps Resources and Reviews
  working with Dolgorae disabled or offline and keeps Gul's own surfaces
  working with both tools stopped, disabled, unregistered or incompatible.
  `TestDeployInt_CockpitE26R225` removes one tool at a time in ten ways and checks that
  the other tool's projection, Watch and native read count do not change.
- **Delivered cutover (E27-T2).** The handshake, schema names, documents,
  14-code `errors[]`, required-member table, content DTO fields
  (`total_bytes`, `returned_bytes`, `requirement_id`, `media_type`,
  `encoding`, `next_offset`), `head_state`, document-level `reasons[]`,
  `publication_status == "committed"` receipt gating, `E26-FB-008`,
  `E26-FB-009` and Haepari lock attribution (`[project_ref,
  aq:mulgae:run:<run-id>, ...]`, with Scenario 6 interim join fallback when
  absent) are cut over to the delivered `EPIC-021`/`EPIC-022` contract.
  Live isolated-project qualification runs in E27-T4 and E27-T5.

### 15.2.5 Handoffs and Memos (Sorage Gate K6/K7/K9 + E36-T1 `sorage v0.2.0` UDS contract)

E29-T1 switches Gul's Sorage adapter (`internal/cockpit/contracts/sorage/`,
`internal/cockpit/contracts/sorage.go`, `sorage_projection.go`,
`internal/cockpit/serviceclient/sorage.go`, `internal/cockpit/router/sorage.go`,
`internal/host/cockpit_sorage.go`) from the retired E28 loopback interim client
to the delivered Gate K6 (`Sorage EPIC-026`) Unix domain socket service profile
with live `/aquarium/v1/describe` and `/aquarium/v1/operations` discovery,
re-pinned in Gate K7 (`E31-T1`, `Sorage EPIC-028`), Gate K9 (`E33-T1`,
`Sorage EPIC-027` Web UI retirement), and Current State standalone `E36` /
`E36-T1` ([Sorage v0.2.0 Re-Pin](todo/GUL-SORAGE-V020-REPIN.md)), which re-pins
`SVC-007` to official `sorage v0.2.0` (`070db9e4`) — `openapi-v1.json`
`sha256:ffa79fec...` and 71-op / 74-error `aquarium-operations.json`
`sha256:38292a68...` — ahead of official Gul `v0.1.1`.

- **Discovery, liveness, and binding (`D33`).** Sorage is registered by its
  explicit `<SORAGE_HOME>` root (`LocatorRoot`) and pinned OpenAPI 3.1
  `PinDigest` (`contracts.SorageContractPin`, re-pinned in `E36-T1` to official
  `sorage v0.2.0`
  `sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a`,
  with `contracts.SorageManifestPin`
  `sha256:38292a68da635cafb1afef1d2f94f41726ad598b9e4962012638ac7abc59dae4`).
  `SaveTool` (`internal/settings/tool_registry.go`) and
  `serviceclient.SorageSocketPath` resolve the physical root with `EvalSymlinks`
  and enforce `<physical>/run/daemon.sock <= 103` bytes (macOS `sun_path`
  limit). `serviceclient.Connect` reads `<physical>/run/daemon.json`
  (`O_NOFOLLOW`, regular file, same UID, non-empty `installationId`/`version`,
  `pid > 0`, canonical `socketPath == <physical>/run/daemon.sock`), verifies
  `0700` on `<physical>/run` and `0600` on `daemon.sock` (`peer_check:
  "path-permissions"`) plus Darwin `LOCAL_PEERCRED` peer-UID check, and runs
  live `/aquarium/v1/describe` and `/aquarium/v1/operations` discovery over UDS
  (`Host: localhost`, resolving API-relative manifest paths against base
  `/api/v1`). Discovery verifies `daemon.json` `installationId ==
  describe.instance_id` and exact embedded OpenAPI 3.1 + 71-op manifest SHA-256
  pins without hardcoding `tool_version`. Both the UDS socket binding
  (`bindSocket`) and `daemon.json`/permission binding (`bindSorageDaemonFile`)
  are checked in `VerifyBinding()`, and `host/cockpit.go` runs fresh UDS
  `health()` dials, so stopped, crashed (stale `daemon.json`), or permission-
  tampered daemons transition immediately to `unavailable`, pre-EPIC-026
  `sorage v0.1.6` fails closed with zero loopback or CLI fallback, and daemon
  restarts reconnect cleanly without Gul starting or stopping Sorage.
- **Bearer-free UDS transport (`R2-12` settled).** E29-T1 retires
  `ConnectSorageV1`, `Config.SorageCredentialPath`, and E28's interim bearer
  token files (`sorageInodePins`). Gul connects strictly over Sorage's
  same-UID UDS `client` context with zero `Authorization` headers and zero
  reads of `<SORAGE_HOME>/state/api-token` (§11).
- **Operation set, disjoint shapes, closed DTOs, and pagination (`R3-09`,
  `R1-41`).** The embedded `E36-T1` / `sorage v0.2.0` `openapi-v1.json` and
  `aquarium-operations.json`
  declare 71 operations (39 `remote: true`, 74 static error codes with
  `ARTIFACT_TOO_LARGE` and `CHN_TOO_LARGE` retired in `v0.2.0`; Sorage
  `EPIC-027` removed `session.exchange`, `handoff.upload`, and
  `handoff.revise.upload` under Sorage ADR-0043 / Item 14 Option A) validated
  against OpenAPI 3.1 mutual-exclusion constraints (`not.required` /
  `not.anyOf` in `contracts/manifest.go` covering `handoff.revise.path` vs
  `handoff.revise.no_change`). Gul enforces the D16 remote ceiling independent
  of manifest flags: 14 remote `read` operations (`runtime.identity`,
  `runtime.changes`, `project.list`, `project.get`, `handoff.list`,
  `handoff.get`, `handoff.artifact`, `handoff.review_note.get`,
  `handoff.events`, `memo.list`, `memo.get`, plus E29-T2 read-only
  `channel.list`, `channel.get`, `channel.messages` gated explicitly on
  `HasCapability("channels.read")` via `Policy.Requires`), 1 remote
  `read_with_effect` download (`handoff.content`), 7 remote Handoff `action`
  operations, 5 remote Memo `action` operations (`key-replay-only`), 3 remote
  `destructive` Handoff operations (step-up + confirmation), and 7 Mac-local
  `admin_config` operations (`remote: false`, step-up + confirmation). Item 14
  Option A retired operations (`handoff.upload`, `handoff.import_path`,
  `handoff.revise.upload`, `handoff.revise.path`, `handoff.revise.no_change`,
  `diagnostics.get`, etc.) remain unbound, and Channel write/ack IDs
  (`channel.create`, `channel.add`, `channel.remove`, `channel.post`,
  `channel.ack`, `channel.close` — absent from the K6 service profile) along
  with `wait`/`timeout`/`interval` queries are refused with zero upstream calls. `ToolSorage` is excluded
  from flat `RemoteFields` fallback; `sorage_projection.go` applies closed
  recursive allowlists on every ingress (including `runtime.changes` `{epoch,
  marker, domains: {handoffs, memos, channels}}` and read-only Channels,
  unconditionally stripping `bodyPath` on both local and remote ingresses,
  preserving `body` / `bodyPending`, and redacting embedded host paths on
  `name`/`title`/`main`/`handle`/`from`/`to`/`ref`/`body`/`handleNote`),
  stripping host paths, internal handles, and native error text.
  `router/router.go` checks `contracts.SorageAdmittedOperation` before
  resolving, and `router/dispatch.go` extracts camelCase `data.nextCursor`
  (`string` or explicit `null`, stripping unsafe values) into
  `Result.Page.NextCursor` exclusively for `handoff.list`, `memo.list`, and
  `channel.list` (`channel.messages` uses integer `after` sequence continuation
  with `Page == nil`).
- **Router headers, K6 preconditions, download proxy, and budgets.**
  `delivery/api/cockpit.go` routes the 14 admitted Sorage reads onto the
  browser read budget and raises the JSON control body cap to `576 KiB`
  exclusively for `memo.add` / `memo.update` (keeping other cockpit controls at
  `256 KiB`). `Aquarium-Passive-Read: 1` is sent strictly on background
  `GET`/`HEAD` `read` calls (never `handoff.content` or mutations).
  `handoff.content` is served strictly on `Cockpit/Download` with server-
  injected `?disposition=attachment` (non-attachment values rejected with 400),
  `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`,
  `Cache-Control: no-store`, sandbox CSP, `ETag`, `Range`/`206`, and `416`
  translation with `Content-Range: bytes */<size>`. `router/input.go` injects
  `asUser: true` into Handoff JSON bodies while honoring K6 mandatory
  `expectedRowVersion` (`pin`, `unpin`, `archive`, `unarchive`,
  `deletion_request`, `deletion_reject`) and `If-Match` + `expectedRevision`
  (`config.update`), and keeping Memo schemas strictly closed without `asUser`.
  `Idempotency-Mode` stays reserved and is emitted as `replay-only` only when
  `Recover == true` on `key-replay-only` operations.
- **Visibility-gated `runtime.changes` Watch (`R3-11`) and policy guards.**
  `host/cockpit_sorage.go` binds `sorage.changes` (`tool: "sorage"`) to
  `contracts.SorageChangesPollEvent` (`runtime.changes`, `GET /api/v1/changes`,
  zero query parameters, marker `data.marker`, `Aquarium-Passive-Read: 1`).
  `fanin` extracts dotted `data.marker`, triggers `fanin.ErrResync` on
  `data.epoch` rotation (emitting a `resync` frame followed immediately by a
  fresh snapshot), and tags live loss with `binding_lost` on source
  `sorage.changes`. `internal/archtest/sorage_policy_test.go` enforces that
  `SorageEvents()` polls only `runtime.changes`, forbids Sorage CLI `os/exec`
  fallbacks, retired compose/upload/revise routing, `diagnostics` polling, and
  `state/api-token` references in production code.
- **Handoffs, Memos, and read-only Channels views and `R2-20` persistence
  boundary (E28-T2/T3, E29-T1/T2).** `HandoffsMemosArea`
  (`frontend/src/handoffs-view.tsx`) hosts three sub-views (`HandoffsView`,
  `MemosView`, and E29-T2 read-only `ChannelsView` in
  `frontend/src/channels-{model,client,view}.ts(x)`): `SorageWatchedArea` shares
  one single `HandoffsWatch` (`sorage.changes`) stream per tab across Handoffs
  (`domains.handoffs`) and Channels (`domains.channels`) with zero second Watch
  stream per tab, while Memos remains Watch-free. `HandoffsWatch`
  (`frontend/src/handoffs-watch.ts`) subscribes to `sorage.changes`, `resync`,
  and `binding_lost` to trigger domain-scoped `handoff.list` and `channel.list`
  Invoke refreshes while preserving non-clobbering `newUpdates` notices on
  filtered/paginated views, and `ChannelsView` renders read-only Channel
  metadata, participant rosters, `all=false`/`all=true` + `kind` + `from`
  filters, integer `after` sequence continuation, escaped/text-only bodies,
  honest `bodyPending`/`body: null` states, zero write/wait/ack controls, and
  zero browser storage (`REQ-SORAGE-008`). `handoffs-view.tsx` rechecks the
  confirmed `rowVersion` inside `handleStepUp` rejection handling (`E28-FB-002`).
  Memos (`frontend/src/memos-*.ts(x)`) uses
  explicit reads only (no Watch/polling) through `CockpitInvokeQueue` and direct
  (unqueued) `Invoke` calls for the five `key-replay-only` mutations (unversioned
  `memo.add` plus four `expectedRowVersion`-checked mutations `memo.update`,
  `memo.done`, `memo.dismiss`, `memo.reopen`). Under `R2-20` (`REQ-SORAGE-007`),
  Sorage domain data (Memo lists, Memo details/bodies, Project lists) stays
  strictly memory-only across Gul SQLite and browser web storage. All browser
  `sessionStorage` access is confined to `frontend/src/memos-storage.ts`
  (enforced by `internal/archtest/boundaries_test.go`) and ONLY holds three
  client-side recovery/editing artifacts: (1) `<= 1` active pending-attempt
  record bound to Sorage `installationId` and a lowercase UUID `key`
  (`gul.sorage.memo.recovery.v1`), persisted with readback verification
  **fail-closed after `runtime.identity` and before first mutation dispatch**
  (storage errors abort before any mutation network request), gating all Memo
  writes tab-wide across project switches, sub-view switches, and reloads,
  recovering strictly through `recover: true` (`Idempotency-Mode: replay-only`)
  with `installationId` verification, redaction-aware receipt matching,
  late-callback fencing, and fresh `memo.get` refresh before re-enabling detail
  actions; missing/expired replay keys return `409 MEMO_REPLAY_UNAVAILABLE`
  (unknown outcome), keeping the gate locked until explicit user abandonment
  (only definitive first-dispatch refusals or a
  conditional forward-compat confirmed-miss code settle without execution);
  (2) `<= 32` metadata-only passive abandoned notices (omitting Memo
  body/payload, NO silent eviction at capacity—explicit inspection/copy/removal
  required before another abandon); and (3) one unsaved in-progress create draft
  or sparse edit draft (`gul.sorage.memo.draft.v1`, storing only user-modified
  field(s) plus `baseRowVersion`, deleted immediately when reverted clean,
  cleared upon confirmed commit or explicit discard, preserved on `409`
  conflicts, and requiring explicit reconciliation whenever `baseRowVersion`
  diverges from refreshed server state). `TestDeployInt_CockpitE28D50` and
  `TestDeployInt_CockpitE28R225` qualify assembled bidirectional Dolgorae D50 and R2-25
  isolation.

## 15.3 Cockpit target

ADR-0058 adopts the [Aquarium interface set](aquarium-interfaces/README.md).
The shared Gul host authenticates the user and applies origin, capability,
step-up and remote-scope checks before routing to typed service or CLI
adapters. The browser receives Gul projections and allowlisted errors and
events. Event fan-in filters origin, remote exposure and handle before
serializing snapshots, live events and replay. Tools retain state and
operation authority. The Dolgorae v2 manager and client keep the shipped
transport under D32. Under D50 the Mac desktop can change the live mode through
Settings. The saved revision and Manager application are serialized. Port,
Tailnet host, executable, and socket changes still take effect at startup
subject to explicit CLI overrides.

Automatic mode probes the verified Unix socket before resolving an executable
and checks it again before spawning. Manual mode keeps socket probes active.
Disablement and Manager shutdown close the current generation. They cancel
probes, event readers and pending auto-start work. New session calls and
follow-up transmissions from an old generation fail closed. A unary mutation
already admitted to the transport keeps its request context and original
response. Only the current enabled generation can register watchers and
publish session events. Global health and heartbeats continue while Dolgorae
is disabled.

The Haeryong fixture proxy sends upload and direct context bodies through the
verified service transport with their parsed length when available. An empty
chunk uses zero-length framing. Gul flushes attachment headers before copying
download bytes. Reads and writes apply backpressure without spooling or a
content size limit. Upstream control JSON remains capped at 8 MiB.

When Haeryong returns a final response or the upstream connection drops before
responding, Gul interrupts the unfinished browser upload before closing its
body. The read deadline leaves the response writable so Gul can return the
captured receipt or a safe 502 and release the stream slot. An error during
attachment copying aborts the response after its headers have been sent.

The router checks the registered operation, workspace, capability and ingress.
The service client keeps the verified K2 socket generation for the
call. Gul creates
the I2 headers from its session and ingress, strips reserved and
Connection-nominated fields, and terminates upstream redirects. Attachments
carry a sanitized filename, `application/octet-stream`, `nosniff`,
`no-store` and a sandbox CSP.

Workspace registration uses the local inspector behind the existing root,
relative-path and identity checks. It identifies the canonical directory as
`ws-` followed by the first 12 SHA-256 bytes encoded as lowercase hex.
Existing attachment IDs and stored provider IDs are retained. Settings and the
Workspace view share the local Workspace inventory. The Workspace view requests
session-derived writer badges only after Settings confirms Dolgorae is enabled.

Session creation looks up the registered Workspace once. Gul derives Git
anchors from the opened canonical directory after checking its recorded device
and inode, when present. If Git anchors cannot be read, Gul records a static
diagnostic and allows ordinary creation. An explicit Task or Epic anchor
requires valid IDs and a readable Git worktree. Explicit refs come first, then
repo, worktree, HEAD, Task and Epic. The combined record keeps the first
occurrence of each ref and reserves space for a requested roadmap anchor and
its repo ref before adding optional Git refs.

The browser API rejects private and credential-bearing refs in creation and
filter requests and omits them from session summaries. The Sessions tree owns
the two filters. Inbox and attention badges use unfiltered data. Session refs
are inert text. Gul unlocks the first creation intent only on a deterministic
pre-POST rejection. If Dolgorae returns a successful creation with different
refs, Gul returns that session ID and the stored refs and logs the mismatch.

### Unified frontend design system, single-app shell, and shared primitives (`E34-T2`)

`frontend/src/components/app-shell.tsx` and `command-palette.tsx` wrap the
authenticated browser and Wails shell in one unified `"Gul"` (`v0.2`)
navigation shell (preserving `gul.v2` wire protocol names and D50 Dolgorae-disabled
route hiding) using direct tool names (`Podway`, `Gaori`, `Mulgae`) across
grouped navigation (`세션·실행`, `품질·관측`, `지식·협업`, `시스템`). Layout and
component styles in `frontend/src/styles.css` and `frontend/src/read-styles.css`
use `@layer reset, tokens, base, layout, components, utilities;` (preserving
scoped `vendor/haeryong-k2/consumable/screens.css` until `E34-T5`) with three
canonical breakpoints (`<768px` 1-row `56px` mobile bottom bar + modal bottom
sheet; `768–1023px` `68px` tablet icon rail + modal drawer; `>=1024px` `248px`
persistent desktop sidebar) and semantic light/dark WCAG AA design tokens. All
modal drawers, sheets, and the `Cmd+K`/`Ctrl+K` Command Palette close on
`Escape` or backdrop click and restore focus deterministically to the opener.
Shared primitives in `frontend/src/components/` (`<PageHeader>`, `<SplitPane>`,
`<WorkspacePicker>`, `<WorktreePicker>`, `<SubTabs>`, `<EmptyCard>`,
`<Timestamp>`, alongside `E34-T1`'s `<ErrorCard>`) and hooks in
`frontend/src/hooks/` (`useWideLayout` at `1024px`, `useDocumentFocus`) supply
the uniform baseline for `E34-T3` tool-view migrations.

### Cross-tool correlation graph, bounded reverse lookup, and §6.8 cadence (`E30-T1`, D56)

`ADR-0062` adds the pure memory-only leaf package `internal/cockpit/correlation/`
(allowed imports strictly Go stdlib plus `internal/domain`,
`internal/cockpit/anchors`, and `internal/cockpit/contracts`; zero
`internal/storage`, `database/sql`, or third-party dependencies, verified by
`internal/archtest/boundaries_test.go`).

- **Tool-scope keying & §7.2 anchor scoping:** Every primary record is keyed by
  `(ScopeKey, RecordID)` using opaque §7.8 tool scopes (`ScopeDolgoraeInstance`,
  `ScopePodwayWorkspace` by `workspace.uuid`, `ScopeGaoriWorktree` by
  `aq:git:worktree:<sha256>`, `ScopeMulgaeProject` by `aq:git:repo:<sha256>`,
  `ScopeHaeryongProfile`, `ScopeHaepariInstall` by `installation_id`,
  `ScopeSorageHome`, `ScopeSanhoWorktree` by `aq:git:worktree:<sha256>`).
  `aq:aquarium:task:*` and `aq:aquarium:epic:*` obey a strict two-direction
  scoping rule: outgoing roadmap anchors on `LinksForRecord` strictly require a
  verified non-empty `rec.RepoRef` (empty `RepoRef` never binds to
  `ScopeAnchorRepo("")` and stays `StatusUnresolved` / `ReasonForeignScope`
  even when a global record carries `aq:git:repo:*` in `ContextRefs`, preventing
  cross-repo conflation from another workspace or workspace-less views);
  reverse lookup (`LinksForRef`) admits global-tool records (`rec.RepoRef == ""`)
  carrying an explicit matching strict 64-hex `aq:git:repo:<sha256>` in
  `ContextRefs`, while workspace-scoped records (`rec.RepoRef != ""`) match
  strictly on `rec.RepoRef == repoFilter`. Gaori never matches by
  `RepoRef` alone (missing worktree returns `ReasonAmbiguousWorktree`); >187B
  Gaori scoped runs remain indexed by `RecordID` with `SelfRef == ""` (`R1-27`).
  Dolgorae `aq:dolgorae:root-session:<id>` and `aq:dolgorae:session:<id>` match
  reciprocally in both outgoing and incoming lookups. Observing a new Podway
  `workspace.uuid` for an existing `WorktreeRef` automatically evicts prior
  `ScopePodwayWorkspace(oldUUID)` records and cached `(oldUUID, *)` sessions.
- **1-hop graph & `JoinRefs` separation:** `Graph` uses a single `sync.Mutex`,
  bounded LRU eviction, complete edge/index cleanup on replacement or eviction,
  and defensive slice cloning. Go-core structural joins (`Record.JoinRefs`:
  Sanho `entries[].source.application_commit` -> `aq:git:commit:<sha>`, Haeryong
  Draft -> originating job/published version, Haepari lock ->
  `aq:haepari:lock-request:<request-id>`) stay distinct from producer-stored
  `ContextRefs`. At indexing time, every `IsPrivateRef` other than
  `aq:haepari:lock-request:*` and every host path (`ContainsAbsolutePath` raw
  and double-percent-decoded) is rejected; `"lock_request"` is forbidden as a
  browser `Record.Kind` and Haepari locks use public `lock_id` (`request_id`
  never enters `RecordID` or `BrowserLink`).
- **Bounded selection-time reverse lookup & single §6.8 authorities:**
  `Coordinator` runs strictly on demand with zero background timers, tickers,
  `time.Sleep`, or duplicate §6.8 semaphores/floor tables (`archtest` guarded).
  Each selection (including a §7.2 anchor click; empty `TargetRef` performs 0
  lookups) bounds inactive non-Podway participating tools to `<= 1` read per
  tool (`WorktreeRefs` bounded with no empty worktree key; Haeryong's single
  cold reverse-lookup slot is fixed to **Documents**
  `GET /api/v1/documents?context_ref=...`, while Jobs `?context_ref=` and Drafts
  join on Library/Jobs viewing, filtering, or record selection) and bounds
  Podway to `<= 4` uncached `context show` calls across active + first-page
  archived sessions (active even when `ActiveTool == ToolPodway`) backed by a
  bounded LRU immutable `(workspace.uuid, session)` `Record` cache (verified
  successes only, re-`Upsert`ing into `Graph` on hit), waiter-safe stdlib
  singleflight, and `ClearTool`/`ClearPodwayWorkspace` epoch fencing. Process
  concurrency (Podway 4 overall / 1 per worktree; Sanho 2 overall / 1 per
  worktree) and Mulgae 10 s `status` / 30 s `runs list` floors remain owned
  solely by `clirunner.Runner` and `host.mulgaeReads` (fetchers map
  `CadenceError` to `ToolReadOutcome{CadenceSkipped: true}`).
- **Browser-wide `PublicContextRefs` handle guard (§11):**
  `internal/cockpit/contracts/private_ref.go` provides the single guard
  (`PublicContextRefs`, `PublicWireContextRefs`, `ValidPublicContextRef`,
  `ValidPublicWireContextRef`) shared across Haepari, Mulgae, Haeryong
  library/console, Dolgorae `summaryProto`, and `correlation.BrowserLinkSet`
  (which `E30-T2` exposes behind Gul's §11 remote allowlist DTO). Go-core
  `aq:haepari:lock-request:*` joins resolve to public Haepari targets with
  `Ref` omitted, and unresolved handle refs are dropped completely.

#### Nine-area correlation matrix (`INIT-07`, D56)

| Area | Tool | Tool scope key (§7.8) | Participation & direction | Selection-time reverse lookup (`<= 1` non-Podway / `<= 4` Podway) | Browser §11 / special rules |
| --- | --- | --- | --- | --- | --- |
| Sessions | Dolgorae | Default instance (`ScopeDolgoraeInstance`) | Bidirectional 1-hop `context_refs`; `root-session` ↔ `session` reciprocal | `?context_ref=` (1 read when inactive; skipped if disabled) | Other instances stay `StatusUnresolved`; `PublicWireContextRefs` strips handles/paths |
| Library | Haeryong | Registered profile (`ScopeHaeryongProfile`) | Bidirectional 1-hop on Documents, Versions, Jobs; Drafts join via `JoinRefs` (originating job / published version) & resolve target-only | Cold 1-read slot fixed to **Documents** (`?context_ref=`); Jobs (`?context_ref=`) & Drafts join on view/filter/selection | Draft read DTOs expose zero `context_refs`; `PublicContextRefs` strips handles |
| Workflows | Podway | `workspace.uuid` (`ScopePodwayWorkspace`, auto-evicted on reset) | Bidirectional 1-hop via `route: "session.context"` (`podway context show`) | Active + first-page archived candidates, `<= 4` uncached `context show` calls (runs even when `ActiveTool == ToolPodway`), immutable `(workspace.uuid, session)` cache, shared `clirunner.Runner` 1/4 cap | Zero timer polls on `context show`; older archived sessions join on Workflows pagination |
| Checks | Gaori | Worktree (`ScopeGaoriWorktree`, never repo-only) | Bidirectional 1-hop (`E30-T2` fixture -> `E31-T1` live `CTXRF`) | `runs list --context-ref` (1 read when worktree established) | >187B scoped run keeps `SelfRef == ""` (`R1-27`) and caller `ContextRefs`; missing worktree -> `ReasonAmbiguousWorktree` |
| Reviews | Mulgae | Project root / `repo_ref` (`ScopeMulgaeProject`) | Bidirectional 1-hop (`runs list`, `status`, `inspect`) | Reuses shared `host.mulgaeReads` cache / §6.8 30 s `runs list` floor (`CadenceError` -> `CadenceSkipped: true`, 0 violations) | `.mulgae/` URIs & handles stripped on both ingresses |
| Resources | Haepari | `installation_id` (`ScopeHaepariInstall`) | Bidirectional 1-hop on `jobs.list`, `inspect`, `locks.list` (`attribution=1`) | Cached / §6.8-admitted first-page list (1 read when inactive) | `aq:haepari:lock-request:*` Go-core `JoinRefs` only; never emitted to any browser (`lock_id`/`job_id` only, `"lock_request"` Kind forbidden) |
| Handoffs & Memos | Sorage | Sorage home (`ScopeSorageHome`) | Bidirectional 1-hop on Handoff/Memo list & detail (`E30-T2` fixture -> `E31-T1` live `EPIC-028`) | Cached / admitted first-page list (1 read when inactive) | Sorage returns verbatim refs (`R3-09`); Gul `PublicContextRefs` is the single browser handle filter |
| Channels | Sorage | Sorage home (`ScopeSorageHome`) | Target-only resolution for `aq:sorage:channel:<uuid>` (`TargetOnly: true`) | None (`aq:sorage:exchange:<uuid>` -> `ReasonUnsupportedSurface`) | Read-only Channels view (`E29-T2`) |
| Docs Sync | Sanho | Worktree (`ScopeSanhoWorktree`) | Commit-join only via `JoinRefs` (`log --json` `entries[].source.application_commit` -> `aq:git:commit:<sha>`) | Commit-scoped cached / admitted read (`<= 1`, shared `clirunner.Runner` 1/2 cap, never `--refresh`) | Records zero `context_refs` (§7.8) |
| Usage | Gaebokchi | None (global aggregate) | Excluded | `0` calls always | Excluded from correlation graph (§7.8) |

#### Host integration, browser API, and invalidation (`E30-T2`, D56)

- **Browser correlation route (`POST /gul.v2.Cockpit/GetCorrelationLinks`):**
  Exposed behind the authenticated browser boundary (`internal/delivery/api/cockpit_correlation.go`, registered in `routes.go`, `auth.go`, `auth_budget.go` read bucket, and `request_id.go` `knownStaticRoutes`). Accepts public keys only (`tool`, `kind`, `record_id`, `workspace_id`, `worktree_ref`, `target_ref`, `active_tool`, `is_anchor`); Mac-only scope IDs (`scope_id`, `installation_id`, `library_id`, `workspace.uuid`) and unknown fields fail closed with HTTP `400`. `workspace_id` is verified through `VerifyLocalIdentity`, `worktree_ref` is verified against the server's `worktreeInventory`, and `SubjectScope` is derived exclusively server-side. Wire-valid non-strict refs emitted by Dolgorae (such as short commit SHAs) return HTTP `200` `StatusUnresolved` (`ReasonNotIndexed`) rather than HTTP `400`, while private/path/malformed refs fail closed with HTTP `400`. Local, desktop, and remote ingresses share the identical §11 closed allowlist `CorrelationLinksResponse` DTO (`subject_ref`, `links[]`, `truncated`, `observed_at`).
- **Post-query caller ingress, workspace, and D50 filtering:** Because the in-memory `Graph` is shared across ingresses in one Gul core, `ResolveCorrelation` filters every `BrowserLinkSet` immediately before returning it to the browser: unexposed subject tools are rejected (`403`), incoming links from disabled, `Remote: false` (on remote ingress), D50-disabled Dolgorae, or non-owned/foreign workspaces are dropped, and outgoing links pointing to unexposed targets are downgraded to `StatusUnresolved` / `ReasonToolUnavailable` with cleared metadata.
- **Pre-read 3-axis epoch fencing & invalidation matrix:** Every passive indexing path (`Router` `readCLI`/`execute`/`library_console`, `fanin` CLI Watch closures, and `Engine` Dolgorae session reads) captures a value-type pre-read `ReadFence` (`BeginRead(tool, workspaceID)`) before upstream I/O begins and commits via `Coordinator.UpsertPassive`, atomically verifying `(toolEpoch, workspaceEpoch, podwayResetEpoch)` plus worktree-UUID ownership and record normalization under `c.mu -> g.mu`. `fanin.Broker` invokes `OnResync` and `OnObservation` strictly outside `b.mu`.
  - **General Watch resync (`fanin`):** Non-Podway tools call `ClearTool`; Podway calls `ClearToolGraph` (clears `Graph` records and candidate timestamps while preserving immutable `(workspace.uuid, session)` cache entries).
  - **Tool registration / contract change / `ObserveIncompatible` / D50 Dolgorae toggle (`SettingsHandler.Update`):** Calls `ClearTool` (clearing `Graph`, bumping `toolEpoch`, and evicting Podway's immutable cache when `tool == ToolPodway`).
  - **Podway `workspace.uuid` reset:** Calls `ClearPodwayWorkspace(oldUUID)` (evicting stale scope records and `(oldUUID, *)` cache entries).
  - **Workspace detach (`WorkspaceV2Handler.Remove`):** Calls `ClearWorkspace(workspaceID)` (bumping `workspaceEpoch`, evicting workspace-owned Podway cache entries and `podwayWorktreeUUID` mappings, and clearing `Graph` records for `workspaceID`).
- **Producer-specific intake & gating (`E30-T2`):**
  - **Podway `v0.2.20` (`XREFS`):** Binds the 36th I4 read row `route: "session.context"` (`podway context show [--session <UUID> [--archived]] --json` -> `podway.session-context-result/v1`, `local_effects: ["lock"]`, `remote: true`, `target: "worktree"`) under `PodwayV0220Digest` while preserving `v0.2.19` / `PANEL` and user `Remote: false` compatibility. Passive `status --compact`, `observe`, and `archive list` reads only refresh Podway's candidate cache and detect `workspace.uuid` resets; they never overwrite `context show` records in `Graph`. Store `<= 16` rejects with `LEGACY_RUNTIME_STATE_UNSUPPORTED` (`target_incompatible`, code-only).
  - **Haeryong Gate K10:** Projects `features.context_refs` in capabilities and `context_refs` on `libraryDocument`/`libraryVersion` (Draft read DTOs emit zero `context_refs`); Documents and Jobs accept strict `?context_ref=`, and cold reverse lookup uses cached `HasCapability("features.context_refs")` against Documents only with zero extra `/capabilities` requests.
  - **Gaori (`OBSRV` vs `CTXRF`) & Sorage (`EPIC-028`):** Gaori `--context-ref` is capability-gated via `Handshake.Capabilities` (`SupportsContextRefFilter()`, Gaori-only), causing live `OBSRV` builds without `"context_refs"` to perform zero spawns (`ToolReadOutcome{Skipped: true}`). Haepari and Sorage short-TTL (5 s) first-page caches return `CacheHit: true` (0 upstream reads) while Watch observations invalidate them immediately. Non-normative Phase 2 handoff fixtures live in `test/acceptance/checks/` (`Gaori CTXRF`) and `test/acceptance/handoffs/` (`Sorage EPIC-028`, opt-in `EnableEPIC028: true`).

## 16. Test architecture

The first-release integration matrix covers the 27-method consumer profile: protocol-zero handshake; workspace bootstrap and global Profile reads; authoritative Run and Session observations; exact StartRun replay; process-local SubmitTurn retry without history-based resend; complete Timeline and original prompt history; public result discovery then verified artifact reads; sequential input and current Interaction replies; whole-session close and retained-intent recovery; independent revisions, event cursors, reconnect and slow consumers; typed secret-safe errors; and no production fake/CLI fallback. E13-T1 verifies the provider scenario harness independently; E14-T1 executes assembled authenticated core/browser flows with those explicit fakes. E2/E15 verify the real released provider. Delete, continuation and same-principal successor tests are deferred, not hidden first-release gates. Historical 2026-08-19 cases apply only when consistent with this scope.

Supporting suites include deterministic domain/action-matrix/error-mapping/serialization tests; SQLite migration, operation-attempt, checkpoint, timeline-cache, and delivery replay tests; generated fake gRPC server fixtures; exact closed-schema Machine CLI conformance; socket ownership/symlink/collision/process tests; compatibility and optional-field policy fixtures; Controller and protected-input canaries; and manual Wails/macOS/Tailscale/launchd qualification. Real Dolgorae smoke tests remain opt-in. E2-T0 pins the compatible published release; E2 qualifies its released-provider integration with permitted native fakes, while E15 owns live runtime, fault/security, device and deployment qualification.

No test requires Gul to parse raw App Server events or own runtime state.

## 17. Packaging

The package identity is `Gul.app`, bundle identifier `xyz.rootkernel.gul`, and helper `gul` with production `gul serve`. Application Support, Logs, and Cache use the `Gul` directories defined in Required Specifications. A user `launchd` agent may own the headless core at login. Gul.app attaches to that verified core or starts the same core in-process while holding the same lock. A Gul upgrade drains the Gul core, replaces Gul binaries externally, and re-verifies the Dolgorae v2 socket on restart. The independent `dolgorae serve` daemon keeps serving active Turns across the upgrade. D32 and D33 preserve that lifecycle and leave other tools' services under their own control. Dolgorae remains an external dependency distributed separately from Gul.

The packaging command is `make app`, implemented by
`scripts/package-app.sh`. It checks the shared frontend and builds the real
desktop entry with the release tag. Output is a new private directory under
`/tmp`, or the new absolute `APP_OUTPUT` directory. Existing outputs are never
replaced. The bundle contains Gul only; `package-manifest.json` binds its file
hashes to the source HEAD, working changes, toolchain and checked frontend.
Packaging neither selects a provider candidate nor installs or publishes an app.
The native compatible-pair rehearsal remains a separate acceptance boundary.

### 17.1 Bootstrap toolchain and command contract

`toolchain/versions.env` is the single E0-T8 bootstrap authority. The supported host is macOS `>=14.0.0` on `arm64`, with Go exactly `1.27.1`, Wails `>=3.0.0-beta.8` through `wails3`, Node `>=26.7.0`, Bun `>=1.4.2`, Buf `>=1.66.1`, protoc `>=35.1`, and Git `>=2.39.0`. Non-Go host checks do not impose upper bounds. Project manifests pin protoc-gen-go `1.36.12`, protoc-gen-connect-go `1.20.0`, and protoc-gen-es `2.14.0` exactly. Protobuf-ES v2 emits the TypeScript message schemas and Connect service descriptors together; the incompatible Connect-ES v1 generator is not part of the toolchain. Buf lints, constructs the byte-compared descriptor, and checks additive compatibility. A newer accepted host tool that changes generated or descriptor bytes fails the reproducibility checks. PATH copies of language-client generators are not used as project evidence.

Project dependency manifests must match TypeScript `7.0.2`, React/React DOM `19.2.7`, React/React DOM types `19.3.0`, Bun types `1.4.2`, protobuf-go `1.36.12`, connect-go `1.20.0`, Connect-ES/Connect-Web `2.1.2`, Protobuf-ES `2.14.0`, modernc SQLite `1.57.0`, and the Wails Go module `v3.0.0-beta.24`. The Wails module pin is separate from the `wails3` host CLI minimum. The read-only `make toolchain-check` reports a Go pin mismatch and missing or below-minimum host tools; it never installs or substitutes a dependency. Project validation reports dependency or generator pin drift. Wails v2 does not satisfy the Wails v3 beta minimum.

The Makefile provides a two-cadence, zero-duplication command facade: `toolchain-check`, `generate-frontend`, `frontend-check`, `generate-api`, `api-check`, the everyday routine gate `test` (`test-prepare` -> `test-unit` -> `test-int` -> `test-e2e` [`test-e2e-system` -> `test-e2e-ui`]), the disjoint self-contained closeout/release gate `test-deploy` (`test-deploy-unit` -> `test-deploy-int` -> `test-deploy-e2e` [`test-deploy-e2e-system` -> `test-deploy-e2e-ui`]), and standalone aliases (`check`, `test-sot`, `test-ui`, `test-library-shell`, `test-desktop-webview`, `test-serial`). Section 10 of the implementation memo records the sequential order, layer isolation, and drift checks.

## 18. Artifact migration matrix

| Former artifact | Disposition | Replacement/owner |
|---|---|---|
| App Server supervisor / AppServerPool / JSON-RPC adapter | Remove | Dolgorae; Gul supervises only its public local gRPC gateway. |
| Per-request CLI process / per-Run event follower process | Supersede | One supervised Dolgorae RPC server, one reusable channel, unary calls, and logical per-Run streams. |
| Workspace aggregate as canonical runtime identity | Modify | WorkspaceEntry verified canonical path as runtime address, with provider ID/digest as identity verifier. |
| Session with `codex_thread_id` | Supersede | DirectSession with `runtime_run_id`. |
| Turn aggregate/state machine | Remove | RuntimeProjection of Dolgorae state. |
| WriteLock / WriteLockTakeoverRequest | Remove | Writer projection and WriterActionService delegation. |
| InteractiveRequest authoritative aggregate | Remove | InteractionSummary/ControllerInteraction projections. |
| ApplicationEvent as sole authority | Modify | Upstream event plus Gul client event layers. |
| `workspace_write_locks`, `turns`, `interactive_requests` tables | Remove | Dolgorae authority; no equivalent authoritative Gul table. |
| Session/Turn/WriteLock/InteractiveRequest RPCs | Replace | DirectSession, InteractionPresentation, and WriterAction services. |
| App Server recovery/process diagnostics | Remove | Provider compatibility, snapshot recovery, and safe provider diagnostics. |
| Background-process census/policy | Remove | Dolgorae assurance and blocker projection. |
| Writer handoff prepare/commit/cancel port and RPCs | Defer | ADR-0035; eligible existing-thread transfer uses Release then Acquire, while threadless first write never Acquires. |
| Public `GetControllerInteraction` RPC | Replace | `InteractionPresentationService.GetCard` returning a per-kind allowlisted Interaction Card. |
| Provider `allowed_actions` as Gul authority | Remove | Closed Gul action evaluator over provider and local state. |
| Local prompt/final cache as runtime history | Modify | Provider timeline is authoritative; cache is presentation-only. |

# Part B. Current Architecture

## 19. Current snapshot

**E16-T3 candidate, 2026-11-08:** The explicit generated-v2 fixture composes the
protected host, real engine/SQLite and shared checked bundle. It is test-only;
private stdin controls are never product routes or production fallback.
The six-stream allocator keeps bounded pending selections stable across actor
refresh, preventing over-capacity foreground admission livelock.

The development-only CLI selects the original fixed H3, de8a7fe qualification
input or d1de667 public Primary specialist input through distinct compiled
candidate names. Runtime admission does not enable replay fault injection:
that seam retains its separate original-H3/de8a7fe allowlist.
Development startup verifies the physical source path and exact bytes before
prior-child retirement, restart accounting, cache creation or orphan settlement.
It preserves the published image, owner, copy, UDS and capability checks and is
unavailable in release builds and installation delivery. The opt-in native
harness checks private per-run roots under the current OS account. Master
approved this execution choice on 2026-11-08. Driver and Dolgorae HOME stay
private; native Codex retains the actual account HOME and platform TMPDIR,
which are captured separately from its mandatory private CODEX_HOME. Closed
shell/config controls avoid user login startup files. Unsafe roots or inherited
credentials fail before process start; a VM is the fallback for unbounded state. `make test-live` is preflight by default and needs
separate operation-time approval for actual execution. These are candidate
source boundaries, not Task acceptance or native qualification.

Gateway socket/cwd/TMPDIR directories remain private and per-start. Executable
images live separately at `runtime/i-<digest-prefix>/dolgorae`, where the prefix
is ten hex characters and every admission checks the full SHA-256. Each start
validates the selected source and the cached image; cache admission requires a
physical private parent and a regular 0700 current-user single-link file.
A verified, synced temporary copy is published with Darwin's atomic no-replace
rename. An existing image is checked and reused, never overwritten or repaired.
Gateway Stop retains its path and inode for persistent Run/Profile workers.

Gul removes the gateway owner only after the provider-owned socket is absent.
A stale socket preserves the owner and image and reports unsafe cleanup,
including after orphan settlement. Existing owner records recognize only their
exact legacy image path or the derived stable image path, with the same digest,
PID-birth and four-argument checks. There is one image directory per admitted
digest; the existing 128-entry runtime-root limit includes image and gateway
directories and fails closed. Interrupted copies and provider temporary entries
are never collected by guessing ownership. Retirement requires verified
settlement of their persistent consumers; the native gate still owes complete
cleanup of its owned private root. This prospective fix cannot restore a
previously unlinked image.

The v2 creation adapter requires one explicit approved host launch policy and
passes that name into Controller creation, preserving the required
`orchestration_launch` use case. Missing or ambiguous host selection fails before
credential or Run creation. The acceptance fixture checks the actual carrier
launch intent before creating an aggregate. Native evidence checks the accepted
aggregate Policy and Primary binding separately from Gul's functional HTTPS
flow. The earlier empty-policy path incorrectly created plain Runs and remains
a recorded integration failure; mandatory aggregate reads are retained.

**E16-T1 completed, 2026-11-08:** E16-T1 is accepted under the delegated member
authority. E16-T2 and E16-T3 are Completed. Current task lifecycle is owned by
the roadmap. T1 added public-v2
creation,
original-key recovery and stored-revision submission through the existing
authenticated `gul.v2` host. Migration 15 adds draft/attachment/attempt sidecars
without rewriting migrations 1..14. The engine retains immutable replay material,
conditional draft cleanup and separate attachment ownership. Its v2 Reader paints
a checked latest page before independent forward backfill; a history failure
retains committed pages and fresh authority. The shared browser/shell UI connects
two creation modes, CAS reconciliation and unresolved-request controls.
These are accepted T1 source and fixture facts. Actual-runtime qualification
and the remaining T3..T16 product outputs remain unverified. Host prerequisites are in
[operations](operations.md#session-creation-and-recovery); fixture coverage and
remaining gates are in [TESTING.md](../TESTING.md#e16-t1-candidate-checks).

**E16-T2 source/fixture completion, 2026-11-08:** The shared `gul.v2.OperatorService`
connects typed command/file/input/permission/MCP cards, tokenless Interrupt and
one retained root Close with explicit named recovery. Provider identities and
Controller carriers stay behind subject/session-scoped Gul references. Every
answer uses a fresh full card and matching Run/pending stamps; unsupported
schemas and decisions remain disabled.

Migration 16 adds non-secret interaction identity and close-progress sidecars.
Migration 17 adds a lifecycle-attempt authority digest without changing applied
migrations 1..16 or inventing context for old attempts. A permanent no-effect
lifecycle rejection is retained for the same checked Run/writer/Interaction and
close-action context. New-key admission checks that digest atomically before
persistence or dispatch; reload, another client and capture-only heartbeat
changes cannot clear it. Fresh provider authority permits re-evaluation, while
an original-key duplicate keeps its recorded result. This lifecycle guard does
not replace the independent permission for an Interaction response.
Interaction response values remain in bounded process memory. Only a checked
original-operation proof permits an explicit same-key retry from retained
ordinary values; restart discards those values. Protected input requires fresh
explicit reentry for a still-pending original request. Lost tokenless calls are
observed without retransmission. Acknowledgement does not prove a stopped Turn
or completed aggregate. A matching original-key receipt settles answer acceptance
and maps to neutral acknowledgement without persisting or reconstructing its
response decision. In fixed H3, the receipt's current outcome remains unknown
until the enclosing Turn terminates; it does not block later Interactions in
that Turn. Fresh authority and independent mutation locks still apply.
Accepted receipts cannot become retry proofs after contradictory absence or a
failed lookup. Only explicitly classified pre-dispatch input validation returns
a correctable error; repository failures preserve outcome uncertainty.

Close observations retain their first upstream correlation, independently read
Run/aggregate/Controller/Writer/Interaction authority, and confirm
only whole-session terminal facts. Meaningful phase/counter/action changes reset
the ten-minute attention threshold; observation revisions and heartbeats do not.
History ingestion keeps its own worker and deadline; operator polling and Close
observation fetch no timeline or original artifacts. Closing and required-recovery
states fence both answer buttons and the answer endpoint. The operator API exposes
a scoped opaque Turn reference so a later Turn gets a separate explicit Stop
identity while unresolved requests retain their original identity.
Closing eligibility stays separate from attention. A stalled session releases
its live stream while bounded unary snapshots and pending-card discovery
continue within ten seconds. Drafts and unresolved T1 ownership remain intact.

The Coordinator accepted this source and isolated-fixture result under Master's
delegation after independent correction confirmations and the required checks.
Original negatives remain retained. Fixed-H3 lookup semantics were checked
against the pinned source; actual runtime qualification, installation, accounts
and devices remain separate.

**E15 execution (closed 2026-10-12):** E15 and its retained Tasks T1..T4 and
T21 are `Completed`; no Task is active. Original E15-T5..T20 are Historical/Retired
and map to Planned E16-T1..T16. T21 adopts the checked H1 package and corrects
the foundation with scoped fixture evidence. The [H2 handoff](handoffs/E15-H2.md)
returns the accepted result to TASK-069; Gate A and the complete Phase 3 provider
candidate remain E16 entry requirements. The shared dossier and lifecycle
authorities remain in place for E16.
E9 is Retired. M0.1 registers the
rebuild and synchronizes authorities. T1 adds paired backup and Gul-only scratch
restoration; legacy preservation and the provider-disabled installed-data drill
have coordinator evidence. Independent Review confirmed the corrected backup
candidate with every scoped criterion met; the completion commit records T1.
T2 implements non-release CLI defaults for `Gul-dev` and port 17424, refusal of
production data aliases/descendants and the production port before state access,
and host-owned bounded diagnostic logging. Private logs retain fixed events;
provider stderr text is discarded line by line. Focused race checks and the
mandatory serial gate pass. Three-reviewer Independent Review confirms every
T2 criterion; the ordinary completion commit records its accepted candidate.
T3 implements initial retry/cooldown, recovery-time runtime assembly, cached
request gates, the approved auth-session/provider budgets, missing-root tolerance
and verified orphan settlement. Focused race checks support the fixture scope;
the mandatory serial gate passes with degraded extraction. Three fresh static
reviewers confirm all five T3 criteria and the login, early-exit and Stop recovery
corrections, with no remaining findings. The completed Task projection is accepted
under the Epic delegation. T4 adds a typed provider adapter,
per-session actors, a newest-first conversation cache, an in-memory event hub,
additive schema 13 and a Korean read UI. It mounts v2 reads beside the retained
v1 routes; the engine is present before provider negotiation and receives
qualified ports before recovered route construction. The engine owns background
reads. Retained v1 readiness uses the committed engine health and the cached
gateway handshake; explicit v1 action reads still refresh and validate their
dependent legacy projections. Engine commits also notify the retained v1 event
surface in the same transaction. A v1 event stream renews its bounded viewed
lease and releases it on exit; an accepted or unknown v1 Submit wakes the sole
actor without replaying the mutation. Expired closed
content can be reread explicitly without reinsertion into SQLite. Each migration has a private VACUUM INTO
rollback image. The v12 golden fixture preserves session/controller identities
and makes legacy unknown submits manual-only. Content stays in the conversation
cache; activity retains redacted metadata and reasoning counts. Originals are
length/digest-verified with a 64 MiB memory cache. Oversized provider-inline
conversation text is retained with its authorized conversation row under the
same retention policy. Retained lists and closed-session reloads return a
bounded preview of oversized inline text. An explicit original read can verify
and return the retained bytes after restart during a history outage.
Provider-owned artifact bodies use a separate read path. A Run snapshot refresh
preserves a known history outage until the history worker reports recovery.
Closed-session reloads follow opaque provider page tokens and use numeric item
cursors only to identify and order entries. Browser assets use manifest
ETags and checked gzip with manifest hash/size verification. Master's 2026-11-11
directive suspends compressed-size performance limits. The mandatory serial gate
and focused checks pass. Three-reviewer confirmation resolves the final wake-loss
boundary after last-view removal or expiry; all six criteria are met, including
unchanged criteria carried from the third whole-unit review. The exact Task
completion projection is accepted under the Epic delegation. Mutations, full
cards, live installation and provider or device qualification belong to E16. Earlier records below remain
scoped evidence for the legacy application.


**Snapshot date:** 2026-10-04 (E2 epic closeout)

**Roadmap point:** E0 is `Completed`, E12 is `Completed`, E1 is `Completed`, and E13 is `Completed`; E1-T1 is `Completed` and E1-T2/T3/T4/T5 are `Completed`. E3 and E3-T1/T2/T3/T4 are `Completed`. E4 and E4-T1/T2/T3/T5 are `Completed`. E4-T4 remains Deferred outside its epic. E5 and E5-T1/T2/T3 are `Completed`. E6 and E6-T1/T2/T3 are `Completed`. E7 and E7-T1/T2/T3 are `Completed`. E8 is `Completed`; E8-T1/T2/T3 are `Completed`. Former E12-T2/T3 remain Retired. E14-T1 and E14 are Completed for the assembled fake-provider scope. E2-T0 is Completed for released contract qualification; E2-T1 is Completed after lifecycle-boundary and host-loss local-list correction verification and independent review; E2-T2 is Completed for protected carriers and verified adoption; E2-T3 is Completed for published v0.1.3 admission and ordinary authenticated host acceptance with permitted native fakes. E2 is Completed after the audit of the committed E2 target and independent native review. Live execution, broader provider/Worker faults and device/deployment qualification remain E15-owned.

**Maturity:** delivery-independent Go core, shared React bundle, authenticated Gul API mounted by the E8-T3 host, typed provider ports and explicit scenario harness, host-opened Gul SQLite repositories with fake-scoped runtime attachment, local presentation and passive session reads, and a Wails shell foundation. E4 adds typed observation, Interaction cards, action eligibility and bounded history/result/artifact reads. E5 adds whole-session close, reconnect convergence and operation-specific recovery against fakes. E6 adds verified-root local FileService inspection, bounded previews, refresh, watcher and Git review through component-tested typed APIs mounted by E8-T3. E7-T1 adds three responsive panes, workspace/session navigation and read-only FileService presentation through injected typed clients. E7-T2 adds provider-projected activity, prioritized Interaction cards, conversation and accepted-user Prompt History, and guarded whole-session close to that injected-client view. E7-T3 adds composition-safe input and keyboard focus behavior to the same component scope. E8-T1 adds isolated local account setup, bounded password hashing and the injected first-run form. E8-T2 adds protected session routes and the checked auth entry within isolated delivery scope. E8-T3 accepts the shared authenticated host, verified native attachment, isolated deployment fixtures and installed PWA delivery. E14-T1 adds checked adapter assembly and real authenticated browser/native acceptance with explicit fakes. E2-T1 supplies published gateway/ordinary-host transport qualification. E2-T2 implements protected local Controller files, public-only SQLite credential metadata, per-call generated-RPC validation and provider-verified atomic adoption with checked dependent projections. E2-T3 accepts ordinary authenticated host session actions against the same published provider with permitted native fakes, including separate Primary Interrupt and retained reads after confirmed Close and host restart. E15 retains live/device/fault/security/deployment qualification.

The E2 snapshot and component entries below retain the implementation and
verification scope accepted when each task completed. Their E15 qualification
allocations are historical; ADR-0057 assigns current product qualification to
E16. Sections 19.4 and 19.5 describe the shipped v2 assembly.

### 19.1 Implemented components

This section preserves the pre-rebuild implementation history. E16-T12 retires
the replaced service packages and global tables; their descriptions below do
not describe the current v2 assembly.

`internal/auth` implements the E8-T1 local setup permission, bounded Argon2id
hashing and saved-subject password verification. SQLite migration 9 adds the
singleton password record. Setup commits the account and hash atomically,
retains the sole foundation subject, refuses ambiguous data, and cannot add a
second password account. Password hashing runs before the write transaction;
the service serializes hash work and sanitizes repository failures.

`frontend/src/first-run-setup.tsx` supplies an injected local setup form with
no username. Remote views have no setup controls. The password stays out of
React state and browser storage, clears before submission, and is never shown
in an error. The E7 composition guard protects this form too. These components
are exercised by isolated Go/SQLite and Chrome checks. The checked entry starts same-origin authentication and typed protected clients.
E8-T3 supplies protected native bootstrap and shared HTTPS delivery.

E8-T2 supplies checked AuthService declarations, hash-only durable browser
sessions, one shared HTTP/ConnectRPC protection boundary, and explicit route
assembly for all eight completed feature services. Route construction replaces
every injected principal resolver with the same server-session resolver. The
core authorization port accepts only a matching bound request context. Login
sets a host-only Secure/HttpOnly/SameSite=Strict cookie for seven days; logout,
rotation, expiry and durable revocation remove access, including idle event and
file streams. ADR-0013 records the fixed rate, request and concurrency bounds.

The checked bundle exports the authentication mount and same-origin typed
transport. It shows setup only with a host-delivered permission, checks saved
setup state after an uncertain response, clears password buffers and fields,
and removes the operator view on expiry or logout. Feature calls share in-memory
CSRF and cancellation. Server cancellation or denial rechecks saved session
state without replaying a failed action. Auth RPCs have a ten-second deadline;
logout removes protected content and active requests before awaiting revocation.
An uncertain logout keeps only the CSRF needed for a retry. E8-T3 selects the loopback HTTPS origin, transfers native setup permission
privately and mounts the shared routes and bundle. T2 component tests do not
qualify native delivery or a live provider; T3 adds isolated host acceptance.

`internal/app` implements the shared delivery-independent core lifecycle and
explicit lifecycle, provider, persistence and authorization ports. Missing
dependencies are composed with fail-closed defaults: startup performs no
external provider work, product access is denied, and provider/persistence
availability is not implied. The core does not import Wails; the desktop
foundation hosts it, while the E8-T3 host owns shared HTTPS and SQLite lifecycle. Released
provider wiring remains E2-owned. E14-T1 accepts checked-port assembly and
application behavior against explicit fakes.

`api/proto` declares Gul-owned Auth, Runtime, WorkspacePresentation, DirectSession,
ClientEventService, Interaction, Writer, ArtifactPresentation, FileService and
Diagnostics browser contracts, including bounded text submission through DirectSession. Its `bounds.json` is the shared authority for generated Go and
TypeScript page/content limits. Generated clients are checked for drift. The
declarations are registered by the isolated E8-T2 protected route assembly;
the shared E8-T3 host mounts its eight feature handlers behind the same session boundary.
E14-T1 adds Diagnostics as the ninth feature handler. `contract/port` defines the exact
27-method typed consumer interface and a closed provider-error translation
catalog; the root Go module consumes this checked local module through one
explicit local replacement. `contract/scenario` supplies a stateful test
provider over that port without production wiring. `internal/domain` maps
provider dispositions to browser enums and holds bounded
account/session/query-bound opaque page tokens.
Accepted runtime and socket path errors map to `RUNTIME_PATH_UNAVAILABLE` with
their typed recovery action; `UNSUPPORTED_PATH_ENCODING` remains a distinct
Gul path-encoding error, not a label for an unsafe provider socket.

`frontend` builds one exact-pinned React/TypeScript source tree into the checked
`internal/delivery/web/dist` bundle. `internal/delivery/web` exposes that one
embedded filesystem to browser delivery and the Wails shell, preventing a
second frontend build or delivery-specific domain surface.

`internal/workspace` accepts a trusted host directory selection or a relative
path beneath a host-loaded canonical allowlist. It rejects symlink traversal,
outside roots, and provider-private paths before inspection, then stores the
provider's verified canonical path and ID with local presentation metadata.
Revalidation checks the original filesystem identity and expected provider ID.
An explicit registration can reattach a moved or replaced workspace after
inspection while retaining its Gul presentation ID and metadata. The pinned
inspection adapter lives in `internal/workspace/contractprovider`, keeping the
Workspace service and SQLite adapter independent of generated provider types.
`internal/delivery/api` exposes typed Runtime, Workspace and Direct Session presentation
handlers mounted by the shared E8-T3 host behind authentication. Their
authentication and authorization rejections preserve the
ConnectRPC status and include `UNAUTHORIZED` with the closed `ABORT` action.
The macOS shell
has a directory-picker adapter, but no attached product binding. Dismissing the
host picker returns a typed cancelled registration result with no Workspace.

`internal/files` reads a subject-scoped saved Workspace attachment without
calling the provider. It checks the canonical root's stored filesystem identity
on each request, then walks relative paths through root-anchored descriptors.
It rechecks the opened node's current location before returning its descriptor.
Symlinks resolving outside the root and every resolved `.dolgorae/**` path fail
with the same unavailable-path result as a missing target. The typed
`InspectPath`, `ListDirectory`, and `ReadPreview` handlers use the local access
gate. Directory pages return at most 100 entries and retain at most 128
short-lived directory cursors. Invalid tokens receive `ERROR_CODE_INVALID_PAGE_TOKEN`;
expired or refresh-invalidated tokens receive `ERROR_CODE_PAGE_TOKEN_EXPIRED` and
must restart from the first page. Unsupported
byte encodings return a typed error without an alias. Text is bounded to
256 KiB and 4,000 lines. Raster previews require checked dimensions, a known
MIME type, and a 4 MiB limit. Markdown embeds at most eight contained raster
assets through the same guarded accessor. SVG is escaped source only. Explicit
refresh closes retained pages and advances a Workspace revision. A bounded host
watcher tracks verified nodes and coalesces public changes independently of the
provider. Direct Git commands report contained direct and ancestor status and
compare fixed `HEAD` with current Working previews. Typed Git degradation
preserves Working preview. The authenticated host mounts FileService routes.
E7 supplies the file pane; E8 owns authenticated delivery, and E14 retains full
assembled application acceptance.

`internal/presentation` changes only subject-scoped Gul metadata. Attached
Workspace names, favorites and hidden state are independent of their directory
paths. Direct Session names, favorites and archive state retain the existing
provider reference without invoking it. Navigation points only to a visible
attached Workspace and, when selected, its visible Direct Session. Hiding a
Workspace clears its selection; archiving a session clears that session from
navigation. The typed handlers use the core's local access gate, so an offline
provider does not block authenticated presentation edits. The shared host mounts these presentation handlers behind authentication.

`internal/session` persists one Gul Direct Session binding per accepted provider
Primary Run. Its trusted bind hook requires a revalidated Workspace and a
backend-resolved Controller carrier. The checked adapter reads `GetRun`,
authorized `GetOrchestratedSession`, and optional `ListRuns` parent links. It
rejects a wrong Controller or non-session root and refreshes provider-owned
configuration on bind and reopen. Public
Run parent links yield optional Specialist status observations only; they do
not supply aggregate membership or counts. The browser read caps observations
at 256 and reports truncation; the service retains at most 256 stale snapshots.
The stale cache is process-local; after a restart an offline provider yields
unavailable state until a new authoritative observation succeeds.
Oversized provider snapshots fail validation before persistence. A coalesced
refresh is bounded independently of any one caller, so cancelling one browser
read does not cancel another caller's read of the same session.
The mounted Direct Session handler
lists local bindings and maps aggregate reads to Gul-owned browser types.
Unavailable reads omit counts and close references. Workspace removal clears
only local presentation, navigation and binding rows.

`internal/launch` reads the global Profile catalog through the pinned
ListProfiles/GetProfile adapter and checks explicit launch choices against a
fresh selected Profile. It checks the Policy name against trusted local
preprovisioning. The mounted Runtime handler returns a bounded browser
catalog and prospective configuration, including the shared read-only warning.
Accepted semantic errors from GetProfile retain `FIX_REQUEST` or
`USE_SUPPORTED_PROFILE`. Other semantic errors require operator repair.
It creates no Run or Controller carrier.

`internal/observation` translates the pinned typed event envelopes into
payload-free invalidations. Its per-Run bridge keeps validated and committed
provider cursors separate from browser delivery sequences, coalesces updates,
and calls a required refresh port with the complete invalidation set. SQLite
commits invalidation floors and the checkpoint before allocating delivery in the
same `BEGIN IMMEDIATE` transaction, which revalidates the binding under the
writer lock. A checkpoint companion retains the committed comparison stamp;
a failed transaction leaves both stamp and cursor unchanged.
The shared manager admits at most eight streams with safety priority and
30-second ordinary demotion hysteresis. Browser notifications retain only Gul
session/correlation references; slow clients receive the latest invalidation.
The mounted ClientEvent handler uses generated ConnectRPC server streaming,
bounded journal replay, and snapshot-required notifications when replay exceeds
256 entries. It checks the subject and session on each read. The shared writer
rule displays WRITE only for fresh active owner authority with verified write
policy; only an explicit write intent sets the upstream write flag. The writer
status component renders the backend mode in `SessionDetail`'s injected-client
presentation. These paths are tested against explicit fakes; the ClientEvent
handler is mounted behind shared authentication. E14-T1 accepts full
authenticated assembly against fakes; live event-source qualification remains E2/E15.
E5 owns reconnect coordination and fresh aggregate convergence.

`internal/interaction` provides observer summaries, Controller-authorized typed
cards and one-shot response handling. The adapter checks current Controller
identity/generation, matching complete stamps, the selected typed payload size,
kind/variant agreement and per-kind decision context. Card paths are relative
to the bound Workspace; opaque or escaping paths block the card. File-change
artifacts require negotiated retrieval support, Controller visibility and integrity
capabilities. Reads honor the smaller provider/card total bound and the minimum
negotiated, artifact-specific and 256 KiB chunk bound before becoming actionable.
Response bytes use the smaller negotiated limit and 64 KiB, are normalized only
in memory, sent once and cleared where practical. A fresh authorized read after
every submission distinguishes resolved, stale, pending re-entry and unknown
outcomes. No response body or content-derived value enters persistence.

`internal/action` evaluates the closed 19-action set from typed provider facts,
local coordination metadata and a fresh independent session aggregate. Recovery
and Close share the same owned-work consent rule, including background work,
member Runs, Spawns, pending approvals and accepted unfinished tasks. Root Close
also requires interrupt consent for typed UNVERIFIED background, so the Broker
can settle those effects; ordinary Submit, Acquire and Release remain blocked. A pending
local call blocks recovery even when another matching attempt has an unknown
outcome. Backend Acquire and Release re-evaluate these facts before one provider
call; accepted projections require a fresh read before another mutation.
The shared host mounts the generated WriterAction handler behind authentication.
E7 composes the writer
panel and interrupt consent into the injected-client operator view and verifies
the separate prompt draft component in browser fixtures. E2 owns Submit/Interrupt
execution and E5 supplies Close coordination at their checked adapter boundaries.
E8 supplies authenticated delivery; E14 retains full application acceptance.

The observer connects live-window selection to per-session unary polling at a
five-second interval with a five-second total deadline. Independent workers
prevent a slow Run from starving other Runs. Polling needs no Controller; it
reads Run and pending Interaction snapshots and emits coalesced invalidations
through the existing Gul journal without moving provider event checkpoints.
Read failures invalidate the visible projection rather than enabling actions.
The shared host mounts the generated InteractionPresentation handler behind
authentication. E7 supplies the React cards in the operator view; E14 retains
full application acceptance, and E2/E15 own live transport qualification.

`internal/history` supplies Controller-authorized conversation, prompt and public
Specialist-result reads through the checked contract adapter. Page tokens bind
subject, session, source binding, query and captured scope. History scans at most
four provider pages per request; an empty page can still carry a continuation.
Result traversals retain the provider publication head, revision and capture time.
Validated human-prefix counts supply one-based ordinals. Stable IDs derive from
non-secret source identity and chronology, never from the text.

The bounded metadata cache stores no original bodies. Each original read fetches
its source again; each artifact read checks authorization, negotiated bounds,
length and SHA-256 before returning bytes. The service permits two concurrent
reads with a five-second deadline. Tokens expire after fifteen minutes and on
restart. Missing item mappings return unavailable until an authorized traversal
rebuilds them; reconstruction preserves the same item IDs. SQLite stores only
the existing subject-scoped session binding. The shared host mounts conversation
and history reads through DirectSession and ArtifactPresentation handlers behind
authentication. The shared Markdown renderer
allows paragraphs, headings and fenced code; HTML, links and images stay literal.
E5 supplies reconnect scheduling and E7 supplies the integrated conversation
and history UI through typed clients. E8 supplies authenticated delivery;
E14 retains full application acceptance.
These components use explicit fake evidence, not live RPCs.

`internal/storage` requires an owner-only database directory and file, then
opens the pinned SQLite driver with one writer and at most four read-only
connections. Versioned migration creates only Gul-owned records;
auth sessions retain token digests, Controller bindings retain logical keys,
and operation attempts retain non-secret references. A credential-path helper
revalidates those keys under a selected owner-only root immediately before its
caller uses them; no provider RPC is wired yet. Cache stamps become stale
on reopen. Delivery sequence allocation and journal insertion share one
immediate transaction. Backup checkpoints WAL and publishes an owner-only
`VACUUM INTO` image without copying the live file. The shared E8-T3 host opens
these repositories during production startup and closes them after shutdown.
Its second migration adds a subject-scoped Workspace attachment record; local
presentation and verified provider reference commit in one transaction.
Migration 3 adds subject-scoped favorite tables. Direct Session discovery
inserts require a bounded display name and preserve existing display metadata,
so later provider refreshes cannot undo a local rename or archive choice.
Migration 4 adds one-to-one subject-scoped Primary bindings and a local copy of
the latest provider Run configuration. The copy is presentation data; GetRun
remains authoritative on every fresh read and after a restart.
Migration 5 adds checkpoint stamps, pending refresh metadata, and Gul-only
notification references. Projection updates, checkpoint advancement, and
notification delivery commit in one immediate transaction.

E5-T1 adds `internal/sessionclose` and migration 6. A Close request
passes the shared action evaluator and records its attempt atomically before
the checked adapter sends one root mutation. Duplicate requests share a stable
attempt; opaque operation references survive a database reopen. The coordinator
distinguishes rejection, progress, uncertainty, required recovery and confirmed
whole-session closure. Independent reads must agree on the Run and aggregate
revision, all owned work must be settled, and the Primary must hold no Writer
authority before closure is confirmed. Completed Specialist history remains
available. State reads never resend a mutation.

Explicit Recover/Reconcile use the provider's advertised methods and typed
eligibility. A recovery response supplies only the Run. `AggregateRefresher`
invalidates dependent caches, reads Session/Writer/Interaction/timeline
independently and verifies referenced final and timeline artifacts within the
existing bounds. A failed artifact read retains the prior timeline head so a
later refresh cannot skip it. Recovering an idle session resolves that recovery
attempt without claiming that the session closed or resolving an older close.

Provider health is a separate typed `GetExecutionState` field. Disconnected,
incompatible, busy and degraded observations retain the last snapshot as stale;
identity and credential failures remain blocked. The isolated `ProviderStatus`
component displays health and snapshot freshness without deriving actions.
`internal/recovery.Supervisor` uses an injected gateway lifecycle, clock and
random source for the bounded restart policy. The shared E8-T3 host mounts
product routes; provider process startup and live-provider evidence remain
with E2/E15.

E5-T2 adds `internal/reconnect` with a checked compatibility
probe, a process-local action gate, independent per-Run refresh and convergence,
and live or unary-poll observation admission. SQLite keeps Run, Writer,
Interaction, timeline and delivery state separate; provider loss marks
projections stale and retains the committed cursor and unresolved attempts.
The reconnect snapshot reader uses the direct provider read port before the
action gate opens; routing those reads through gated action admission would
prevent startup convergence.
An in-flight recovery cannot publish readiness after a newer provider-loss
notification revokes its gate; a replacement recovery waits for disconnect
invalidation to finish.
Only `internal/sessionclose.AggregateRefresher` advances the artifact-verified timeline
head. Browser reconnect reads presentation, execution state and bounded Gul
delivery without sending a provider mutation. The shared host mounts Close
and browser delivery handlers. E14-T1 assembles provider reconnect, observation
admission and runtime startup against checked fakes; released-provider startup
remains E2-owned.

E5-T3 adds a non-secret mutation-attempt detail table in migration 7 and a
StartRun-only protected replay store. StartRun stores a bounded canonical
semantic request under a logical key in an owner-only file before recording
the matching attempt and dispatching the checked gRPC request. Workspace and
carrier paths are resolved again for each call. A repeated browser request
reads its existing attempt; an unresolved exact-key replay uses the retained
file, while an expired or missing file permits only Controller-matched ListRuns
reconciliation. The coordinator deletes resolved or expired files and exposes
startup and six-hourly purge operations. The host must provide an error
reporter, handle an initial purge failure before mutation admission, and keep
periodic maintenance running through reported errors with one-minute retries
when it assembles the product.

SubmitTurn retains its exact request only in process memory. Its checked
adapter reads Run and timeline on uncertainty, but their current projections
do not identify a SubmitTurn idempotency key; an absent page or matching text
therefore leaves the attempt unknown after restart. Writer Acquire/Release and
protected Interaction Resolve now persist non-secret attempt metadata before
their existing single provider call. Unknown attempts block conflicts. A
later fresh, converged Run/Writer read can settle a completed Writer call only
when its revision and generation advanced beyond the recorded pre-call state
and its owner matches the requested effect. Reconciliation rechecks the cache
and attempt under one transaction; old attempts without a pre-call baseline
remain unknown. A later fresh Interaction card can settle a matching protected-response attempt.
Database reopen also turns unfinished Close and other pending attempts into
observable uncertainty. The shared E8 host mounts the completed handlers with
runtime ports unavailable by default. E8 owns
authenticated product routes and startup assembly, E14 owns assembled application
acceptance, and E2/E15 own live provider evidence.

The production `internal/desktop` Wails view opens the shared HTTPS host after
verifying its protected owner and local leaf. It serves no separate asset handler
and registers no Wails product services. `cmd/gul` starts the core when absent or
attaches to its verified headless owner. Window close drains only a desktop-owned
core; it leaves a headless owner running. Isolated configuration probes and the
opt-in real WebKit probe verify origin/leaf pinning and native bootstrap. The
older injected shell lifecycle fixtures remain component evidence.

### 19.2 Verified runtime behavior

Isolated tests verify headless core startup/shutdown, injected lifecycle and
access ordering, denial before availability probes, typed unavailable states,
and failed-start behavior. Frontend tests, package checks, the bundle drift check,
and Go delivery tests verify fail-closed markup, exact dependency pins,
byte-reproducible checked output, manifest hashes, SPA fallback, and identical
browser/shell bytes. Gul schema and port fixtures verify generated client drift,
the 27-method inventory, provider error/action coverage, page-token scope,
bounded metadata, and CloseOutcome distinctions. The stateful `contract/scenario`
tests verify deterministic replay, captured pages, faults, streams, and close
recovery through the frozen port. These component checks start no real provider
and do not establish live compatibility or full application acceptance. E8-T3
adds isolated authenticated HTTPS, mounted API and SQLite lifecycle checks, plus
an opt-in real Wails/WebKit probe. Isolated SQLite tests
exercise migration, schema drift, connection settings, typed records, rollback,
sequence allocation, cache staleness, and backup publication.
Workspace tests cover picker and remote registration, canonical aliases, denied
private/escaping paths, typed provider blockers, moved roots, and changed IDs.
Session tests cover three Runs across two Workspaces, wrong-Controller and
non-session rejection, provider configuration refresh, typed Specialist status,
coalesced passive reads, stale/unavailable state, subject isolation and reopen.
Launch tests cover the scenario Profile catalog, unsupported choices, malformed
projections, consent, browser errors and UI readiness.

### 19.3 Existing artifacts

The root Go and Bun manifests, `internal/app` core, React source, checked bundle,
and shared delivery adapter now accompany the five SOT documents, E0-T8
toolchain authority, and E12-T1 TASK-053 contract artifacts. The serial Make
facade validates both Go manifests, the root package pins, exact Go 1.27.1, and
the Bun minimum before running frontend, core, contract, SOT and drift gates.
Historical E0-T7 facts remain scoped to their original digests. E8-T3 supplies
authenticated attachment and mounted product routes against one SQLite lifecycle.
E14-T1 accepts explicit checked-port application assembly against fakes. E2
accepts the configured released-provider assembly with permitted native fakes;
E15 retains live, device, fault/security and deployment qualification.

### 19.4 Current topology and data

The shared Go core serves the authenticated HTTPS host.
One checked React bundle and shared browser/shell asset delivery exist.
The Wails shell uses the shared authenticated HTTPS host and verified attachment.
Gul ConnectRPC services are generated and mounted behind the shared authentication boundary.
The shared host opens the Gul-owned SQLite v24 database.
Each browser login has its own session ID and opaque Aquarium principal ref.
Step-up grants belong to that login and expire five minutes after password
verification. The shared auth service cancels the device's bindings after the
database commits revocation and deletes its push subscriptions. An open for a
principal-bound resource journals its target before dispatch and checks the
same session again before publishing a handle. The host runs the expiry
sweeper and resumes durable cleanup for the original pinned tool instance.
Production commands assemble the Dolgorae v2 manager and engine.
The engine uses the daemon's verified local Unix domain socket over HTTP/1.1 with JSON, SSE and binary artifact bodies.

### 19.5 Security posture

Gul protects account setup, session cookies and feature routes at the HTTPS
host. The v2 client verifies socket ownership and peer UID before sending
requests. A failed provider probe leaves Dolgorae operations unavailable.
Building the repository installs or exposes no service.

## 20. Promotion format

Each completed task records date, implemented components/types/APIs, security and recovery boundaries, verification evidence, accepted limitations, promoted requirement IDs, and ADRs. Required behavior is never described as Current merely because its design or dependency contract exists.

### E8-T3 authenticated host acceptance (2026-10-01)

Accepted Current State covers REQ-HOST-007/009/010, REQ-NET-001..004 and
REQ-UI-007 within the isolated host and delivery scope recorded in the Required
Specifications ledger. Existing ADRs remain applicable; no new decision or live
qualification is implied.

`internal/host` owns the private state directory, stable owner lock, persisted
loopback certificate, SQLite lifecycle and the authenticated HTTPS listener.
It binds only 127.0.0.1 at the selected fixed port and refuses a collision.
A second headless invocation exits; a desktop invocation can attach only after
checking protected state, lock contention, certificate trust and a fresh private
nonce exchange. It never signals an unverified process or unlinks a lock inode.
The shell keeps no lifecycle authority over a pre-existing headless owner.

The Wails WebView pins the protected leaf for its exact local HTTPS origin,
blocks foreign navigation and new windows, and adds setup permission at document
start only in that origin. The frontend consumes and deletes this in-memory
field. Ordinary browser requests cannot mint the permission. Local use needs
no Tailscale or system trust installation.

The checked bundle starts authentication and shares its protected Connect
transport across typed operator clients. PWA metadata and icons use the same
bundle. Its service worker stores no responses; API, account and runtime data
remain online-only. Refresh restores only the presentation tab, then reads
current authentication and navigation from the server.

Missing runtime dependencies stay unavailable; no fake or diagnostic CLI is
selected by production composition. E14-T1 supplies explicit checked-port assembly; released provider and actual deployment qualification remain E2/E15.

The [host operations guide](operations.md) describes commands, protected logs,
certificate recovery and the read-only Tailscale gate. It is subordinate to the
five source-of-truth documents.

### 19.9 E14-T1 assembled application

`internal/composition` connects the checked PublicContractPort adapters to the
host-opened SQLite store. `Host.Config.Assemble` constructs the provider,
lifecycle and feature services before core startup and supplies handlers afterward; the host owns stream/poller
shutdown before persistence closes. Composition reconstructs backend bindings and carriers. Compatibility and workspace checks precede aggregate refresh and per-session mutation admission. Provider
loss revokes admission while authenticated local presentation and files remain
available. Recovery reads current authority and never resubmits an unknown Turn.

The E14-T1 DirectSessionService.Submit subset accepts a Gul session ID, client
attempt label, read/write intent and at most 1 MiB of UTF-8 text. Image references
and effort override in REQ-DIRECT-004 remain E2-T3-owned additive extensions.
The backend derives the durable operation identity from the subject and attempt
label, so the browser cannot supply provider idempotency authority. The backend reconstructs Run, carrier,
generation and revision from trusted state. It dispatches once through the
existing durable mutation-attempt service. The response distinguishes accepted,
rejected and unknown effects; a busy rejection creates no queue. Drafts remain
in browser memory on rejection or uncertainty and clear only after acceptance.
The checked bundle refreshes state and content panels from ClientEvent invalidations, including the snapshot-required marker on rejoin. It reads pending close projections periodically without repeating CloseRun. A pre-attempt persistence failure returns the typed persistence-unavailable error; it does not claim an unknown provider effect.

Runtime choices check Profile/model/effort/lane/assurance and preprovisioned
policy compatibility. Session creation stays E2-owned. Specialist discovery
keeps bounded pages and snapshot identity, then verifies complete artifact bytes
before inert text rendering. Diagnostics exposes availability booleans only.
All clients use the authentication transport and its CSRF/session guards.

`test/acceptance/fixture` explicitly injects the stateful scenario provider into
the real host. Its executable requires `GUL_RUN_ASSEMBLED_ACCEPTANCE=1` and accepts
control over stdin only. Browser and native checks use isolated data directories,
TLS certificates and client state. Production commands neither import these
fixtures nor select them when dependencies fail. These checks qualify the fake
assembly; real UDS, carrier issuance, live execution, deployment and supported
devices remain E2/E15 boundaries.

### E2-T3 published-provider session acceptance

The ordinary protected host now composes public session creation and submission
with the generated Dolgorae adapter. Creation uses a preprovisioned Profile and
Policy, explicit parentless orchestration launch and an exclusive root Controller
carrier. Durable Gul retry labels retain the exact StartRun request for recovery;
unknown allocation blocks another creation until authoritative reconciliation.

Submit accepts Workspace-relative image references and a checked effort override.
The guarded FileService accessor revalidates the Workspace and resolves private
path aliases before copying image bytes to owner-only submission storage. Known
refusal and authoritative settlement remove those copies, including after restart.
Provider image ordinals are zero-based; accepted Prompt History remains one-based.

The checked UI exposes creation/recovery and displays declared best-effort policy
as `Policy unverified`. Explicit READ and bounded WRITE admission follow section
6.2 without inferring verified access or a read-only sandbox. A matching writer
Release uses the workspace Writer projection and a separate fresh Run read. Root
Close requires interrupt consent when background execution is UNVERIFIED and
retains all independent outcome, credential, capability, freshness and recovery
guards, including recovery on the Writer owned by this root. Another Run's
Writer recovery does not block an unrelated root Close. A receipt is not confirmed closure; subsequent whole-aggregate reads
remain authoritative.

Primary Interrupt is a separate protected action that retains the whole session.
Its admission uses fresh active-Turn, Controller, revision and explicit consent.
The host records the exact backend Turn and observation floor before one
`InterruptTurn` call. Durable client-attempt labels read the existing receipt;
they never retransmit the tokenless RPC. A lost receipt stays unknown until a
fresh matching timeline records that captured Turn's terminal state. Current
state observation does not claim that the original Interrupt RPC succeeded.

The initial published Go suite, serial facade and full Chrome campaign passed,
but the first independent T3 review requested three corrections: owned Writer
recovery admission for Close, the original Primary Interrupt execution path,
and post-close/restart result and artifact retention qualification. Those
corrections pass related-package race checks, the serial facade, the published
Go suite and the complete published-provider Chrome campaign. That campaign
checks 54 accepted Primary prompts, one Specialist native input, protected
Primary interruption, and fresh public result and verified artifact reads after
confirmed Close and host restart. Corrected-target independent review confirms
the complete original T3 scope and all three corrections, with no remaining
finding or unmet/unverified criterion. T3 Current State is accepted for this
published-provider/native-fake scope. The audit of the committed E2 target and
independent review also confirm the gateway/carrier/action integration seams.
E15 retains live Codex, broader provider/Worker faults, security, devices and
deployment qualification.

### E16-T7 safe activity and file inspection

The mounted v2 ReadApp projects checked safe command start/completion, exit
status, workspace paths, usage counts, fixed runtime-error codes and typed Turn
states. Each Turn's activity collapses only after its exact COMPLETED, FAILED or
INTERRUPTED event. Unknown, missing, pruned and older state-less records remain
open with an unknown-state label; final responses and snapshot attention are
not terminal proof. Losing that terminal evidence reopens a mounted group;
manual expansion is preserved while the evidence is unchanged. Unknown enum
numbers remain rejected by the existing pinned-contract validator.
The UI discloses the recent-30-Turn/100-event cache limit.
Reasoning text is excluded; its internal suppression count is not presented.

The actor retains only the last validated stream projection in process memory.
Typed v2 projection refusal selects MINIMAL; both immediate and first-receive
fallbacks are checked. Durable events must match that selected projection.
MINIMAL also rejects event kinds outside its qualified eight-kind inventory.
A changed source publishes an activity invalidation, including heartbeat-only
observations, without advancing the durable cursor or changing eligibility.
The browser labels OPERATIONAL, MINIMAL and unknown separately from Health and
freshness. Restart or actor removal returns unknown; cached activity remains
historical evidence, not proof of current availability.

Changes uses the authenticated Gul-owned FileService with the Session's local
Workspace ID. Selecting an observed path reads fixed HEAD/Working revisions,
then renders a colored unified diff or side-by-side view at 1024 px and wider,
with changed words and line counts. The observed path list is partial; comparison
reads current revisions rather than reconstructing a historical Turn snapshot.
Binary, unavailable and truncated previews retain their explicit fallback and
provide no complete diff counts. The text algorithm bounds its comparison table
and can produce a coarser replacement without omitting either projected text
revision. A notice explains that coarse counts may exceed a minimal edit count.
A zero text diff does not assert original-byte identity: the retained binary
FileService string codec can normalize a leading UTF-8 BOM. Expandable fixed
revision previews retain rendered Markdown and the narrow-screen revision switch.
Unavailable revision previews do not imply confirmed file absence. Line-ending
changes remain visible. Each split revision has one focusable horizontal scroll
area; narrow panels retain their own bounded width. Inspection uses the available
center width. Comparison responses are bound to their Workspace and path.

The authenticated Files adapter normalizes the empty UI root to `.`.
Files mounts the existing bounded, read-only explorer, syntax/Markdown/image
preview and status handling. Listings hide `.git`; private provider contents and
aliases retain their existing refusal. One effective status badge replaces the
previous direct/aggregate pair. The v1 Gul FileService is a retained local API,
not a fallback to the diagnostic provider CLI. No storage migration or external
Dolgorae contract change is needed.

### E16-T8 results and attachments

The v2 ConversationService reads published Specialist metadata, complete
individual results, existing groups and existing merged artifacts through the
generated public-v2 gateway. The isolated candidate's shared handshake requires
the T2 baseline. Result reads additionally require their selected operation:
ListOrchestratedSessionResults for listing, CollectSpecialistTask for individual
results, and CollectGroup for groups. Merged artifact reads retain T2's artifact
methods. A missing selected method returns a typed source-unavailable repair
error for that operation. The complete T8 method union and published-production
admission remain unchanged. These are read operations; Gul adds no Assign,
Merge or Synthesis call.

A published list item is distinct from a successor CompleteResult. Selecting a
publication retains that item's original page cursor and normalized limit.
The publication byte path re-reads exactly that authorized page, selects its
immutable result ID and derives the content reference from its Root-owned UTF-8
final artifact. Missing, foreign, duplicated or changed references fail closed;
there is no page scan or Broker fallback. The browser displays the actual
publication IDs, role, order, length and hash without inventing a CompleteResult
identity or terminal outcome. Empty-cursor reads may observe a later publication
head; the selected immutable artifact and expected complete length/hash remain
the content authority. Publication pagination fields are rejected for other
result kinds.

Each result request carries its admitted server instance through authorization
and dependent reads. The transport refuses a different instance before dispatch.
Current capabilities are checked again before cache access and successful
return; that final current-channel check is the read's linearization point.
A replacement before that point discards the payload and requires refresh.
A stale capability response or failure cannot change the replacement's health.
Root Controller and Workspace checks precede reads and cache access. A cache
hit must also match the current content reference's byte length. Cache keys
also retain the artifact owner; a hit cannot bypass its Workspace check. Artifact
reads retain the provider's returned owner rather than substituting the root Run.
Inline and chunked bodies bind complete length and SHA-256 before presentation.
Content uses the existing shared 64 MiB in-memory original cache; it is not
written to browser persistent storage or added to SQLite.

Complete-result projections retain source/task/configuration identities and
terminal outcomes. Group pages retain their assignment digest and source
revision, coverage and failed/expired/unknown/missing sources. Large component
manifests bind identity chunks and exact component selectors before their
contents become available. Artifact chunks are bounded by the provider maximum
and Gul's 256 KiB preference. The browser refuses to splice changed snapshots,
shows the opened reference IDs and translates source/outcome state labels.
Unavailable orchestration or content is distinct from an empty available list;
other failures remain explicit errors. An unqualified Session-root read error
retains its failure instead of reporting an empty successful list.

Public reads do not enumerate group or merge IDs. The operator can open an
existing group ID or root-authorized artifact ID provided by the Primary.
Merged artifacts are recognized only after complete byte verification and strict
validation of the pinned `dolgorae.merged-findings-output/v1` body. The distinct
merged semantic identity is not inferred from that body hash. An unrecognized
artifact remains a generic verified artifact; inline-only Primary responses
cannot be recovered through artifact lookup. Provenance, conflicts and coverage
are displayed without recomputing the provider's merge.

The v2 FileService stages a browser-converted JPEG and atomically links it to
the current draft under its expected revision. Stage and Discard share the
existing draft revision high-water mark. Stage preserves text, enforces eight
current attachments and the 4 MiB per-image limit, and validates JPEG pixels and
dimensions of at most 2048 px. File, composer paste and capture-capable image
inputs share the same client resize path. No physical-camera use is implied.

Files are written exclusively with the existing private storage checks before
the database transaction. Known CAS rejection removes only the newly written
file; an unclassified storage error retains it for authoritative reconciliation
and startup orphan recovery. Discard removes only a current editable reference;
a nonmember request leaves the revision unchanged.
The existing transactional sweep still protects both current-draft and open
attempt references, including their stable replay paths. Empty text alone no
longer implies attachment discard; replacement must be explicit. The browser
serializes attachment mutations with text saves and drains a queued save after
known completion. Busy or uncertain draft mutations block text saves and new Submit.
A synchronous form-level fence blocks new Submit from image-processing start,
including decoding, JPEG conversion and the subsequent CAS preparation;
existing-attempt recovery keeps its original identity. A current readback with
the operation's unchanged baseline text adopts attachment revisions while
preserving newer local edits. Different stored text remains an explicit conflict. Only a
read started for the current attachment operation can clear that uncertainty;
older or ordinary background reads cannot unlock another mutation.
No migration or provider contract change is required.

### E16-T9 settings and host setup

`internal/config` owns a bounded, revisioned `config.json` in the private Gul
data directory. Reads reject unsafe ownership, modes, links, duplicate keys and
unknown fields. A private lock serializes writers across Store instances;
expected-revision updates use a synced temporary file, atomic rename and
directory sync. First creation imports the selected host flags. Explicit flags
retain process precedence without rewriting saved settings. Development
candidate paths, provider HOME and credentials are not saved as browser settings.
Diagnose verifies native ownership before classifying saved state.

Settings and Workspace services share the existing session, CSRF, Origin and
request-budget boundary. Settings remain available through local authorization
when the provider is offline. Desktop authority additionally requires a separate
per-host memory credential delivered by the challenge-bound, certificate-pinned
native attachment. Wails injects it only into the exact loopback main frame; the
browser consumes the bootstrap and keeps the credential in its transport closure.
No RPC returns it. Origin, Host, source address and a valid remote cookie alone
cannot grant desktop authority.

Remote settings omit native paths and reject host-only fields. Native file
selection and capture import require desktop authority on every request. The
headless owner advertises unavailable native dialogs even when a Mac window is
attached. Directory selection rejects overlap with Gul data and provider-private
stores. Allowlisted browse/register uses root IDs and relative paths. A
request-local allowlist view can admit a newly selected safe root without
changing a running gateway, Controller or Session. Executable, port and tailnet
changes remain pending until restart; explicit root/policy flags retain their
precedence. Rename, hide and removal affect Gul metadata. Removal refuses live
bindings or unresolved creation/submission material before any cascade.

The settings service caches creation-eligible public-v2 Profile projections by
accepted server instance and config revision. Failed refreshes remain stale.
The shared provider predicate requires Compatible or Unverified, a dedicated
lane, no blockers and a numeric Codex version at least 0.172.0 (raised from 0.169.0 on 2026-11-25). It preserves the
producer's three-u64 parsing semantics and imposes no upper version bound.
A saved eligible Profile wins; only a sole eligible Profile may be chosen
automatically. Model and effort use eligible saved or advertised defaults.
The additive Gul `runtime_unverified` field exposes the actual projection status
alongside its version in Settings and New Session; stale display is not authority.

New Session offers the catalog combinations with a unique prepared capture for
the selected Workspace and mode. The options response contains the Profile,
model and effort. The first create request carries the expected Profile, which
the host compares with its validated capture before Controller allocation.
Original-key lookup still takes precedence. The browser validates the name and
first instruction before assigning a request key. It unlocks the form when
an explicit preflight refusal confirms the attempt had no effect. Uncertain
results retain the exact input and key. Recovery of a separate attempt leaves
that input intact.

Workspace recency combines accepted creation receipts and user conversation
timestamps for the signed-in subject. At prune time, Gul saves the latest user
timestamp per attached Workspace in schema v21 and deletes the expired
conversation in the same transaction. A recency read failure asks the user to
select a Workspace or retry. An empty result uses an eligible favorite or the
first eligible Workspace.

Every new creation, including a direct host-prepared capture, reads the exact
Profile again and checks name, nonempty server context and requested catalog
model/effort before Controller allocation or persistence. ValidateProvisioning
must return the same server context, no blockers and unchanged captured input.
Original attempt lookup precedes this gate. Existing Controller adoption retains
typed Run, server, Profile and file identity checks while permitting Unverified
without imposing the new-creation floor.
Role/policy setup imports exact host-prepared Markdown captures through a native
file picker. It neither reads private registries nor invents instruction,
configuration or policy digests. A rejected import removes only its new,
unreferenced copy after authoritative config readback. Each copy has a unique
hash-prefixed filename and becomes referenced only after complete file sync and
config CAS, so an interrupted copy cannot poison a later import. Unknown config
outcomes retain material conservatively.

New Controllers receive the policy from the validated selection, limited by the
host's approved policies. Defaults affect new intents only. Existing creation
lookup and recovery use their captured inputs before current default selection.
The Korean first-run view resumes saved settings, selects a native Workspace and
prepared Role/policy capture, and shows the configured tailnet URL and a locally
generated QR. The QR carries no credential; address configuration does not prove
remote reachability. Completed first-run history survives ordinary settings edits;
initial guidance leaves session navigation and original-key recovery accessible.
Settings sign-out uses the existing authentication failure/retry owner. Saved
Enter-to-send remains shared, with the initial command default set to true.
Bare Tailnet names normalize to the shared host endpoint contract on save.
Explicit flags appear as overrides, rather than unresolved restart requests;
launchd rendering preserves only flags the operator actually supplied.
T10 adds Gul-local session renaming and tokenless writer release.
Release eligibility uses current modern Run/aggregate/Writer observations and
retained operation guards, separately from the stable creation choice. One
durable local attempt precedes the RPC. Unknown outcomes have no keyed retry;
only fresh exact-binding Run authority NONE and a newer safe Writer projection
can establish current release. Same-Run reacquisition remains unknown. Finished
unknown release dispatches prevent another release while separately guarded
Submit, Interaction and lifecycle actions remain usable.

Native Controller selection accepts only a file already in this installation's
protected carrier root. Account/installation/file validation and side-effect-free
VerifyController precede atomic binding replacement. The sole engine drains old
workers, fences mutations and rejects commits carrying an old binding ID.
A proven refusal before replacement resumes the unchanged binding after drain.
Original credentials and unresolved attempts retain their original references.
Typed original-scope-unavailable projections preserve unknown requests and hide
recovery actions that the replacement Controller cannot authorize.
Schema 18 adds separate writer Run-revision context and a durable adoption
refresh obligation. Fresh Run, Profile, Writer, Interaction details and timeline
reads must finish before the replacement permits writes, including after restart.

Production-v2 admission checks exact release/contract identity and the current
instance's required method subset, features, credential security and bounds.
The unchanged published ledger is v0.1.3. A different v2 image fails its strict
executable hash first; a capability admission reached without a released-v2
identity reports release_identity_missing. A matching released identity is
required for production activation; constructed positive policy tests supply no
publication proof. Strict hash checks, released-v1 admission and isolated H3
boundaries remain. Source/fixture results do not establish final-pair or native
qualification.

### E16-T16: packaged fixed-H3 qualification checkpoint (2026-11-16)

The release-tagged artifact can explicitly select the existing fixed H3 profile
for isolated `serve` qualification. Its exact executable digest, private provider
HOME and public-v2 admission remain checked. Supplemental candidate selectors
remain unavailable in release builds, and no-selector production admission keeps
the published ledger. Candidate selection still refuses desktop, launchd and
diagnose delivery. Data and port isolation apply before and after saved settings,
including aliases, descendants and the real OS account production directory when
HOME is substituted. Qualification does not establish publication or cutover.
Normal and release builds retain inert native fault hooks. At this historical
checkpoint, Compatible-only defaults blocked fresh managed UI creation;
prepared native API evidence did not prove that flow.

The approved 2026-11-17 continuation additionally admits only the explicit
`dolgorae-codex169-28b7f743` selector in release serve. Its producer checkpoint is
`28b7f74377c31b0655468e08d238eeffb9d6dfee`, binary SHA-256
`416e579b5ecbcaf51573a45a87b8a52d854ee1de47990f097356c1a3c3a20f6b`.
A separately approved extension permits explicit private desktop ownership only
for this successor selector. Its owner installs the native folder and file
pickers; a window attached to a headless owner does not retrofit those ports.
The original selectors and no-selector published ledger are unchanged. Other
selectors refuse desktop ownership; launchd/diagnose refuse every candidate.
Both settings passes retain exact provider/HOME, no-tailnet and actual-OS
production data/port guards. Private flags do not prove ordinary no-flag S1.
The new catalog policy above addresses creation; actual successor-pair
qualification remains separate from this implementation and producer evidence.

### E16-T16 remediation and Profile 2 audit synchronization (2026-11-23)

Combined E16-T16 remediation (`fcf6e5f`) and Profile 2 audit fixes extend the
authenticated `gul.v2` surface and runtime bounds while preserving all existing
authority and isolation invariants:

- **`FileService.ListChangedFiles`**: invokes bounded installed Git directly
  (no shell) over the verified Workspace root to list staged/unstaged changed
  files, renames, binary indicators and line-count summaries for the Changes tab.
- **`SettingsDefaults.theme`**: persists revisioned UI theme preference
  (`""`, `"system"`, `"light"`, `"dark"`) in `config.json` and exposes it through
  `SettingsService.Get` and `SettingsService.Update`.
- **Server-side Prompt History and conversation queries**:
  `ConversationService.ListConversation` supports `filter_kind` (`USER` /
  `ASSISTANT`) and `around` cursor windowing for jump-to-turn views.
  `ConversationItem.prompt_ordinal` reports the one-based accepted Primary user
  prompt position only when verified prefix coverage reaches that item (and `0`
  while earlier prefix backfill is incomplete). `ListConversationResponse.retained_while_unavailable`
  signals retained SQLite rows served during a history outage, and Run snapshot
  refreshes preserve a known history outage until the history worker recovers.
- **Closed-session opaque paging and retained inline originals**: closed-session
  reloads walk opaque provider tokens (`walkClosedTimeline`) with a bounded page
  count and strictly increasing numeric cursors, returning bounded previews for
  oversized inline text in lists while `ReadOriginal` verifies and returns the
  complete bytes.
- **Aligned mutation timeouts and transient lookup resilience**: `StartRun` and
  `CloseRun` use 75-second RPC timeouts aligned with Dolgorae's 70-second budget.
  Post-acceptance Submit `LookupOperation` retries bounded transient transport
  errors (`100 ms`, `200 ms`) before preserving uncertainty.
- **Idle polling and 30-day idle draft expiration**: unseen idle sessions poll on
  a 10-minute cadence (closed sessions make zero background calls). Hourly engine
  maintenance runs `PruneMaintenance` alongside `PruneConversation`, expiring idle
  editable drafts untouched for 30 days when no open submission or creation
  attempt holds them, advancing draft revisions, sweeping unreferenced attachments
  and purging expired legacy `provider_replay_material`. Closed-conversation
  pruning atomically preserves per-workspace recency in schema v21
  `pruned_workspace_usage`.
- **Production admission and approval sanitization**: production public-v2
  admission verifies `EventProjectionVersion = 1` and admits both the 64-method
  H1 descriptor (`H1Descriptor`) and the 65-method Start-reconciliation descriptor
  (`StartReconciliationDescriptorSHA256`). Approval-card decoding rewrites
  workspace roots to `[workspace]` and fails closed on `.dolgorae`,
  out-of-workspace/host-root/parent-root paths (including inside unified diff
  headers/bodies) and shell-quote/wrapper path smuggling.
- **Delivery and Push**: staged image previews use CSP-safe base64 `data:image/...`
  URLs (never `blob:` URLs under strict `img-src 'self' data:`), SPA fallback
  routing admits dotted `/s/...` and `/w/...` routes while blocking asset
  overrides and `..` traversal, and Web Push VAPID `sub` uses the configured
  HTTPS tailnet URL or defaults to `https://gul.local`.

Final combined-source H3/H4 and bounded real-account verification remain separate
from these source and fixture updates.

### E16-T15: diagnostic references and conversation retention

The existing owner-only rotating logger emits bounded JSON records with fixed
Gul/provider labels, the local Gul process reference and a fresh per-owner
correlation. Lifecycle events and discarded stderr share that correlation.
These references are generated independently of host authorization and
Controller material; they identify neither an upstream Run nor RPC authority.
There is no free-form metadata or provider-text field. Existing log files may
retain the earlier text records until ordinary rotation removes them.

The retained production read engine receives `conversation_retention_days` from
the existing effective host configuration before its first start. Omitted or zero
values retain the 30-day default; positive whole days must fit a Go duration.
The policy stays fixed for that engine's lifetime, including provider attachment
and retry. Hourly maintenance uses the same closed-conversation pruning path;
drafts and active sessions are outside that deletion predicate.

Security qualification retains the accepted storage-class amendments: modern
open-attempt material and shared attachment paths survive TTL, close and draft
discard until their owners release them. Historical legacy StartRun expiry
remains version-qualified. The implementation memo maps current security
behavior to its actual fixture/native evidence and remaining qualification.

### E16-T14: lifecycle read error classification

Lifecycle binding and OperatorView failures retain a closed read-stage label and
the original cause through Unwrap. Their safe error text omits raw provider
messages, paths and Controller material. The browser receives existing
DomainError/status/action fields with closed stage and recognized source-code
tokens in diagnostic text; no new wire fields or provider-message parsing are
introduced.

A retry-looking transport status is usable only when semantic detail is absent.
Typed read conflicts and transport errors require the exact public-v2 read
OperationKind, no-effect rejected envelope and permitted action/recovery pair.
Any supplied Run identity must match the bound read scope. Foreign, malformed,
duplicate, unknown or contradictory details remain repair/abort outcomes.
Joined invalid/incompatible or local authority blockers take precedence over
transport status; multiple RPC causes remain closed. Shared Interaction
preflight paths retain the same staged cause through browser translation.
The public-v2 error catalogue, rather than the Machine CLI catalogue, bounds
accepted source codes.

A failed preflight creates no lifecycle attempt and sends no Close, Recover or
Reconcile request. Duplicate-original-key handling remains first. Existing
consent, deadlines, terminal proof and post-dispatch uncertainty are unchanged;
a later observation failure cannot turn an already sent operation into a
pre-dispatch refusal. No local revision classifier, observation retry or new
eligibility rule is added. Current verification and remaining native limits are
recorded in the implementation memo.

### E16-T13: documentation and functional check preparation

The inactive documents in docs/prepared-v2 prepare the adopted consolidation
without replacing the current authorities, feedback, permanent identities or
Procedures. The current functional facade separates static/drift checks,
retained offline unit/race checks and the five existing local browser campaigns.
Scenario registration is not execution evidence. Native/live/install and
performance/device campaigns remain outside default functional execution.
The provider's projection fallback clones protobuf requests rather than copying
their internal message state; checked wire fields and authority are unchanged.
T13 is accepted at its source/fixture member scope. Original failed execution and
review outcomes, corrected Push dependency and qualified current evidence remain
recorded; no actual-provider or final-pair qualification follows from this step.

### E16-T12: operations and legacy retirement

The host assembles one modern engine and retains it across provider absence and
attachment. Passive binding records live in controller/model; cursor/stamp and
frozen-v1 read validation live under provider. Workspace metadata remains local.
The fifteen replaced service packages are removed, without a renamed parallel
stack. Accepted legacy records remain readable through v2, including checked
result bytes and named recovery/close, while fresh modern Submit and replay
require modern record compatibility.

Migration 20 drops only the eleven obsolete global projection, checkpoint,
journal, delivery-counter, mode-cache, file-explorer and runtime-attachment
tables. Migrations 1..19 and their data transforms retain their original digests.
Each upgrade publishes a private no-overwrite backup before its transaction.
Modern snapshots/cursors, publish-after-commit delivery, authentication, Push,
controller identities, immutable replay files, unresolved linkage, drafts and
both attachment-reference classes remain intact. Gul-only restore changes no
provider runtime state.

Diagnostics uses a bounded v2 projection of held/local facts. Startup certificate
renewal runs under the singleton lock, renews intact leaves below 30 days for 825
days, and preserves the old PEM on atomic-save failure. Malformed or unsafe input
fails closed. Existing auth state survives renewal; native attach pins the new
exact leaf. Serve checks continue to use cached proof, qualified versions and
immediate unsafe-proof invalidation without a request-time inspector.

Private replay/image roots may not overlap an allowed Workspace. The current
candidate composes the passing C3 serial gate with later focused corrections and
record-integrity checks. The v2 and Push campaigns passed after correction;
unchanged earlier UI campaigns remain applicable within their original scope.
This is not a fresh complete final gate on the current candidate. Original failures and unexecuted branches remain recorded. Independent
result assessments and delegated Task acceptance remain pending. No live provider, actual Serve,
installed PWA, device or performance qualification is claimed.

### E16-T11 candidate: minimal encrypted notifications

T11's M6 candidate adds an authenticated public-v2 PushService to every host
route assembly. The existing HTTPS Origin, cookie, CSRF and request-budget
guards bind subscriptions to the current account and login digest. Public
responses expose the VAPID public key and an opaque registration ID. Schema 19
appends VAPID, subscription, baseline, source-deduplication and delivery tables;
migrations 1..18 remain unchanged. Private signing and receiver material stays
inside the protected Gul database and never enters diagnostics or event payloads.

Approvals come only from freshly fetched pending cards of the five supported
TASK-079 decision kinds. Event metadata alone cannot qualify an approval;
connector, unsupported and future kinds produce none. Typed
completed/failed Turns generate updates; interruption, unknown outcomes, runtime
errors, heartbeat and safe activity alone do not. The projection transaction
commits a minimal source identity and delivery together. Initial Watch and
timeline baselines suppress old history in their separate cursor namespaces;
a hashed source identity deduplicates later Watch, history and poll observations
within the exact binding. Adoption creates a new authority scope; a still-pending
card may notify once again after its required fresh reads. This never replays a
provider operation or reuses an old binding's delivery.

One host-owned worker durably claims each job before HTTP. It rechecks current
authentication, subscription version, binding and adoption-refresh fence, then
suppresses currently viewed sessions using expiring visible Focus leases.
HTTP never holds the SQLite writer or an actor lock. Claimed unknown deliveries
are not automatically resent after an error or restart. A 410 response prunes
only the exact claimed registration, preserving a later replacement.

The standard-library sender encrypts only `{"v":1,"k":"approval|done|failed","s":id}`
under RFC 8291 and signs VAPID under RFC 8292 with a distinct persistent key.
HTTPS is restricted to the exact Apple, FCM and Mozilla hosts. Every resolved
address must be public; the checked address is pinned for dialing while TLS
validates the original host. Environment proxies and redirects are disabled.
Bounded requests use TTL, aes128gcm and VAPID headers. Vendor 201 records
acceptance by the vendor, with device display unverified.

Browser permission, subscription and badge APIs live under
`frontend/src/platform/`. The Korean Settings view separates permission from
subscription gestures, supports explicit unsubscribe/status recovery and requires
an owned session for SendTest. Wails hides these controls. The service worker
accepts only the minimal schema, displays generic copy and asks the browser to
open the same-origin session route for fresh authenticated reads. It never
navigates an existing WindowClient, which could hold unsaved work. It cannot answer a decision.
Manifest metadata includes Korean language, stable identity, a new-session
shortcut, a 180 px icon and a checked maskable icon.

The worker caches no responses. Only failed same-origin navigations synthesize
fixed script-free offline HTML with strict CSP and no-store headers. API
responses and authorization failures retain their original meaning. Mounted
pages retain display/input on network loss; a transport-class auth read failure
does not revoke the last presentation. Definitive server refusals do. Confirmed rejection and the existing expiry still
clear access. Reconnect wakes observation without automatically sending work.
Candidate checks and remaining acceptance limits are in the implementation memo.

### E15-T21 contract and foundation correction

The [H2 handoff](handoffs/E15-H2.md) binds the exact H1 source, artifact inventory,
version-qualified generation and consumer/runtime boundaries. `contract/h1/`
preserves producer bytes; `generated/go/clientv2` retains conservative typed
admission/lookup/effect helpers. Product composition still attaches only qualified
ports and does not infer public-v2 runtime support from H1 availability.

The read engine uses separate authority and history workers per session.
Decoded masks select authoritative reads; usage-only activity does not trigger
Run/cards/history resync. Aggregate refresh has a ten-second cadence. History
uses separate five-second page budgets and ten-second retry spacing, with one
atomic page/checkpoint commit and an opaque token separate from delivered events.
History-only commits cannot overwrite snapshot authority or the event cursor.
A fresh Run snapshot head and the consumed Watch checkpoint are independent
coordinates. Submit records the captured head without requiring checkpoint
equality. Snapshot-only refreshes preserve the latest stored Watch checkpoint
inside the writer transaction and reject older Run revisions.
Frozen v1 history reads reduce the requested item count at the same cursor when
the encoded page exceeds 4 MiB or the receive ceiling, within the caller's original
deadline. A single oversized item remains unavailable.

The qualified v1 read adapter settles staged image inputs from checked Run
snapshots. Idle releases only inputs accepted before the observation began;
confirmed closure or start failure also clears inputs retained by an earlier
host. Unknown submissions remain staged while idle.

Migration 14 appends `session_foundation` and indexed latest-content/activity
lookups without rewriting migration 13. Immutable creation choice remains unknown
without trusted provenance. The browser read API preserves this state as `UNKNOWN`,
displayed as "모드 확인 필요". Requested/effective access and SETTLING attention are
observations. Direct Get binds subject and session in SQL; previews are bounded
there to 200 Unicode code points. The stream allocator uses six joined watch
leases with foreground preemption, peer rotation and visible overflow freshness.
Safe command/status/occurrence time crosses the checked decoder, storage and
additive authenticated v2 read UI. Full product/runtime qualification remains E16.

### E35-T1 testability seams and failure-only artifacts

Under ADR-0063, eight narrow zero/nil-default seams keep production behavior
identical while enabling deterministic hermetic testing without real-time
mutation-budget sleeps or host-env leakage: `api.NewBrowserBoundaryWithClock` /
independent `host.Config.BoundaryClock` (never aliasing `SessionClock`),
SQLite `version > 0` migration backup guard, unexported `cmd/gul` `commandEnv`,
`dolgoraev2.ManagerConfig` lookup/interval/`DisableEnvFallback` fields,
`PATH`-keyed cached `git` resolution in `internal/cockpit/anchors`, cloned
cached `SorageManifest()` / `HaeryongRemoteErrorFields()` in
`internal/cockpit/contracts`, `files.Service.watchCoalesceInterval`, and
`auth.Sessions` `streamPollInterval`/`lifecycleInterval`. Stdlib-only
`internal/testutil` and `frontend/browser/harness_artifacts.py` enforce `0/0/0`
cleanup on pass and redacted failure-only diagnostic retention (`0700`/`0600`,
excluding keys/carriers/profiles/raw SQLite DBs) under `GUL_TEST_FAILURE_DIR`
with one `FAILURE_ARTIFACTS=<path>` line. `internal/testutil/hostseed` caches
in-memory `sync.OnceValues` v24 SQLite and `localhost.pem` templates without
leaking temporary directories.

E15-T21 retains the v1 dependency-lock SHA-256
`223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a`.
The combined v1/H1 generated-lock SHA-256 is
`69e6264aa8d2443a4714b22c934aaf1aa3fbe0c3334277b59226f1914f248ffd`; this adds checked v2 clients without changing
the historical v1 source pin or qualifying a v2 runtime.
