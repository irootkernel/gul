# Gul: Required Specifications

| Field | Value |
|---|---|
| Document role | Normative product and system requirements |
| Authority | Product requirements source of truth |
| Product | Gul (굴) |
| Subtitle | Remote operator interface and Aquarium cockpit |
| Version | 0.1.0-dolgorae-consumer-v2-target |
| Status | Shipped Dolgorae v2 baseline and approved cockpit Required State |
| Last updated | 2026-12-02 |
| Target | macOS host; modern desktop, iPad, and iPhone browsers |

## 1. Purpose, authority, and lifecycle

Gul separates **Required State**, approved target behavior without accepted implementation evidence, from **Current State**, behavior implemented, reviewed, and accepted with evidence. Deferred requirements are recorded separately and are not part of v0.1 release acceptance.

E2-T3 is Completed against unchanged published Dolgorae v0.1.3 with permitted
native fakes. Its declared
UNKNOWN/UNVERIFIED policy is distinct from missing or malformed facts. Explicit
requests with requested and achieved BEST_EFFORT_PERSONAL_ALPHA may be eligible
under the closed evaluator without claiming verified access. Published-artifact
Go and full Chrome qualification and corrected-target independent review pass.
The scoped Current State ledger below records that legacy acceptance. E2 whole-Epic
audit and independent review confirm all 29 E2-owned requirements and their
integration seams. E16 retains live execution, broader provider/Worker faults,
security and device/deployment qualification.

The source-of-truth order is:

1. `required-specs.md`
2. `architecture-decision-records.md`
3. `architecture.md`
4. `roadmap.md`
5. `implementation-memo.md`

A requirement ID is permanent and MUST NOT be reused for another meaning. IDs inherited from the former baseline retain their historical family and meaning; any superseded ID disappears from the active ledger. New IDs in an existing family MUST be greater than the highest number ever used in that family. `RUNTIME`, `DIRECT`, `CTRL`, `INTERACT`, `WRITER`, `PROJ`, and `GORAE` are rebaseline families with no earlier product meaning.

A Required State requirement moves to Current State only after its owning task reaches `Completed`, every acceptance criterion passes, Current Architecture and ADRs agree, and evidence is recorded in the implementation memo. Partial work remains Required State. At most one Roadmap task may be `In Progress` or `In Review` globally; zero is valid.

### Current development directive, amended 2026-11-11

Master directs EPIC-016 development to prioritize working features. Do not run
performance benchmarks, latency measurement campaigns, profiling, or quantitative
performance acceptance checks unless Master separately requests them. Existing
timing targets remain reference material, not current Task/Epic exit gates;
retain prior measurements without converting their outcomes to passes.
Functional coverage still includes creation, drafts, Submit identity/recovery,
current approvals, close/recovery, history paging, session isolation and bounded
stream ownership. Do not extend these checks into timed load campaigns.

For the current web verification, open Gul on this machine and check its actual
browser UI. Physical iPhone testing and Tailscale Serve changes are not required
for this development checkpoint and must not block its progress. They remain
separate operations if Master later requests them. This directive supersedes
conflicting performance and device-checkpoint wording in the rebuild dossier
and roadmap; it does not mark unverified functionality as complete.

Master also directed Gul-owned packaging and offline migration/restore work to
continue while Dolgorae resolved its reported failure. That bounded sequencing
exception preserved native qualification and the final compatible-pair rehearsal.
On 2026-11-11 Master resumed work after the corrected frozen H3 delivery. Gul
selected that image and completed the focused worker-loss, cross-build and
mixed-workspace functional checks. E16-T4 is Completed under delegated member
acceptance. T5 subsequently completed its bounded packaging and recovery
rehearsal. The implementation memo records the subsequent actual browser check
against an isolated H3-backed instance. The roadmap owns current member states;
these observations do not settle preserved failed namespaces or complete the
Epic.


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

### E16-T16 creation-policy amendment, approved 2026-11-17

Master approved the separate Dolgorae checkpoint
`28b7f74377c31b0655468e08d238eeffb9d6dfee` for isolated Gul qualification.
It does not replace the formal H3 handoff or qualify Gul through producer tests.
New sessions require a blocker-free public Profile with the dedicated lane and
a numeric three-component Codex version at least `0.172.0` (raised from `0.169.0` on 2026-11-25, dropping lower versions). Both Compatible and
Unverified projections may meet this creation policy; Unverified must remain
visible as such. There is no upper version ceiling or per-Codex-hash registry.
Unavailable, incompatible, unknown and malformed projections fail closed.
Model and effort must come from the current selected Profile catalog; the
fixture's chosen model is not a product default.

The new-session preflight applies equally to managed defaults and host-prepared
captures before Controller allocation, persistence or StartRun. It preserves
the exact selected Profile, server context, admitted capture and blocker checks.
Accepted original-key attempts, replay, recovery, writer release and Close keep
their original bindings; the new-creation floor does not retrospectively gate
them. A verified existing Controller may refresh a Compatible or Unverified
Profile without applying that floor.

The optional public-v2 Start reconciliation action requires the selected
descriptor, method advertisement and the original Controller, Workspace,
generation and operation key. A status check is read-only. The explicit
recovery action may bind an already accepted Run or permanently close the
original key after validating the producer's closure receipt. Gul preserves
the original typed failure details and any first prompt. A verified closure
ends replay eligibility. Unverified or unresolved outcomes remain blocked.

The isolated no-flags candidate channel (`make app APP_CHANNEL=candidate` → `Gul Candidate.app`, bundle identifier `xyz.rootkernel.gul.candidate.h3`, loopback port 17431, private provider HOME `~/.gul-candidate-h3`) defaults to `dolgorae-gul-e16-h3-3d3355e8481e` (pinning the immutable EPIC-024 / TASK-098 H3 release candidate, binary SHA-256 `3d3355e8481e08c014409b7369d0e730f885a1ee75abd96efa7e0f7e1fefd017`, archive SHA-256 `025e4756aea0fdfcb5378afbfefaaa9daeab81a37cacdbc2fe6c1138b1bcbc7d`, commit `4d69005fee698e96d2f5a879189d8f359ed24f2f`) and retains the earlier explicit selectors `dolgorae-gul-e16-h3-8fb6a3578ae3`, `dolgorae-gul-e16-startup-cb10d05f4e1b`, `dolgorae-startup-ownership-177a42b3b695`, and `dolgorae-startup-ancestry-profile-v4-c87bb616bdd4`. For explicitly authorized isolated `serve` qualification, the release executable accepts `--development-provider-candidate` with fixed H3, `dolgorae-codex169-28b7f743` (producer binary SHA-256 `416e579b5ecbcaf51573a45a87b8a52d854ee1de47990f097356c1a3c3a20f6b`), `dolgorae-gul-e16-close-be172e77f689`, `dolgorae-gul-e16-startup-cb10d05f4e1b`, `dolgorae-gul-e16-h3-8fb6a3578ae3`, or `dolgorae-gul-e16-h3-3d3355e8481e`, aligned with `docs/operations.md`.
Master separately approved explicit private desktop ownership for `dolgorae-codex169-28b7f743`
on the current Mac. All candidate paths retain both configuration-pass guards, private provider
HOME, exact producer identity, production data/port isolation and no Tailnet host;
other selectors still refuse desktop ownership and `diagnose`/`launchd` refuse all
candidate selectors. Published-provider admission remains unchanged. Final combined-source
H3/H4 verification, bounded real-account acceptance, final Epic acceptance,
installation and publication retain their existing boundaries.

### 1.1 E15/E16 rebuild bridge, amended 2026-10-10

ADR-0055 accepts the [Gul rebuild dossier](todo/GUL-REBUILD.md). For E15/E16 work,
the invariant keep/rewrite/drop list and requirement amendments in its Section
5.4 supersede the corresponding earlier target text. All unchanged requirements,
provider authority, Controller/protected-input secrecy and file containment
remain binding. ADR-0056 adopts the Dolgorae v0.1.4 / Gul v0.1.0 alignment,
including modern public-v2 behavior, operation lookup, typed effects/recovery,
bounded observation and joint unpublished-candidate qualification. These targets
supersede earlier v0.1.3-only E15 and first-release requirements, including
REQ-CONSUMER-003 and Section 10. Master confirmed Section 3.3's network amendment
on 2026-11-07: REQ-NET-004 scopes Funnel refusal to Gul's Serve endpoint,
returns 403 for `Tailscale-Funnel-Request`, and requires Tailscale 1.102.4 or
newer with matching CLI/daemon versions. Other projects may use Funnel on other
ports. E16-T4 owns implementation and verification; actual Serve configuration
changes retain separate approval. The version-range admission proposal remains
withdrawn.

Version-scope synchronization on 2026-11-09 follows that existing adoption.
REQ-RUNTIME-014 and ADR-0037 retain protocol-zero bootstrap for frozen public-v1;
the adopted public-v2 contract uses protocol 2 from its first capability query,
with minimum and maximum both 2. REQ-REC-007's verification detail follows the
existing authoritative-resolution requirement and the adopted modern terminal
cleanup contract; an unavailable census alone supplies no settlement proof.

The older tables and Current State entries retain their accepted scope and
implementation evidence. An amended target remains Required State until its
current E15/E16 owner verifies it and promotes its evidence. In particular, memory-only
Submit replay and prompt-free SQLite tests describe the legacy implementation;
the rebuild uses Section 5.1 storage classes and user-initiated, digest-checked
same-key replay after authoritative operation lookup. No prompt-text matching
proves acceptance. User annotations cannot resolve a modern uncertain operation
or authorize a new-key resend. Legacy manual decisions retain their historical,
non-authoritative meaning where no supported lookup identity exists.

Master approved these planning corrections as Required State. E16-T1 MUST
provide non-reused draft revisions, `expected_revision` CAS saves with explicit
conflicts, consumed-version binding on submission, separate immutable replay
material and acceptance cleanup conditional on that version still being current.
Resolution MUST preserve newer drafts and attachments referenced by either the
current draft or an unresolved attempt. Section 5.1 of the dossier owns the five
required late-acceptance/restart/concurrent-save/lookup/attachment regressions.

E15-T21 MUST prioritize viewed sessions within the six-provider-stream cap, reclaim
background slots on focus changes and provide deterministic priority/fairness
with bounded overflow observation. E16-T3 tests saturation and sustained foreground
use; E16-T4/E16-T16 measure the declared three-client/ten-session workload for ten minutes
after warm-up, with at most six distinct viewed sessions. Foreground answers and
approvals MUST appear within 1 s of checked public availability; M4 command
start/completion has a separate 2 s bound. Excess foreground demand and unavailable
sources remain explicit. TASK-069 records the original H2 agreement on timing
origin/clock correlation and watch cancellation/resume; acceptance of later
foundation or contract changes requires its own evidence. E15-T21 also owns direct
subject-scoped per-session storage reads and query-bounded previews;
E16-T3/E16-T4/E16-T16 verify repeated
actor reads with accumulated closed history as well as ten active sessions.

REQ-DATA-002 retains its upgrade requirements and adds append-only statements
and digests for applied migrations. Migration 13 MUST remain unchanged; features
append additive migrations, and E16-T12 assigns final destructive cleanup after
those additions, without reserving version 14. Upgrade/restore checks MUST cover
legacy v12 and already-created v13, preserving backups, accepted identities,
unresolved attempts and carrier invariants.

ADR-0057 adopts the five-phase whole-Epic sequence in dossier Section 0.2.
Phase 1 Dolgorae EPIC-018 MUST close with TASK-067/068 before E15 entry. E15
retains completed T1..T4 and MUST complete T21's pin, generated public gRPC
surfaces, fixtures, corrections, scoped acceptance ownership and foundation
closeout without waiting for TASK-069 or provider runtime. Its completed Phase 2
package supplies TASK-069 at the beginning of EPIC-019. Phase 3 then completes
EPIC-019, EPIC-020, EPIC-009 and EPIC-021 and supplies the fixed provider candidate.

The approved 2026-10-16 H1 correction plan adds an explicit contract handoff
within Phase 3: Dolgorae delivers corrected H1; Gul selects and verifies that
exact package and returns delta H2; Dolgorae independently accepts the Gate A
delta before resuming EPIC-020 and completing H3. E16 then implements against
the completed H3. The corrected JSON release branch MUST use Dolgorae's settled
member-release proof, preserving S lifecycle semantics and existing K receipts.
Dolgorae owns proof validation and projection; this correction requires no Gul
RPC or UI change. Dossier Section 0.2 defines the affected contract checks.
Before any repin, the owner-authorized execution envelope MUST select the exact
commit/checksum and register the Gul correction work unit, its owning Epic/Task,
verification and commit attribution. Keep completed E15 history and E16's entry
gate; finish the bounded Gul exchange before waiting for Dolgorae's delta result.
Package adoption MUST compare original and corrected locked artifacts and local
generated outputs, including descriptor admission and mutation/digest policies.
Unexpected changes require impact assessment and an amended execution scope.
Gul MUST evaluate the release-branch JSON fixtures with a contract-only Python
JSON Schema check using locked dependencies, integrated into `make contract-check`.
Checksums alone do not establish fixture validity. Dossier Section 0.2 specifies
the required branches and evidence; dynamic proof validity remains Dolgorae-owned.
E17-T1 selects corrected H1 `0927cbf87b0a3ba37c8509016c99f14c3f9f3c29`
under Master's 2026-10-17 execution approval. The correction remains contract-only;
its acceptance and commit do not substitute for the independent Gate A delta.
Preserve the original pin in its historical evidence;
retain E15 completion and Planned E16 state at this planning checkpoint.
Original Gate A accepts the original H2 only; neither the later foundation nor
corrected H1 inherits that acceptance. This amendment changes planning only.

E16 MUST enter only after E15 closeout, Gate A and the complete Phase 3 handoff.
The registry retains every E15 ID; original unstarted E15-T5..T20 are Historical/
Retired and E16-T1..T16 explicitly own their unchanged product scope. E9's retired
qualification transfers now map to E16-T14/T15/T16. Section 6.1 preserves the
scope/predecessor mapping. E16-T3 owns early native Gate B. E16-T5 rehearses early
packaging/recovery; E16-T16 requalifies the exact final pair after security work.

E16-T16 MUST build intended Gul v0.1.0 before final QA, retain tested bytes and
execute its complete campaign without TASK-088/089 or Gates C/D as completion
conditions. Include actual Gul, actual Dolgorae and pinned actual Codex app-server
with scripted loopback Responses, deterministic faults/24 h soak, separately
authorized bounded real-account creation/work/approval/result/follow-up/close,
and required device/network/reconnect/recovery/performance evidence. Scripted
Responses do not make the actual app-server fake; no paid-model 24 h run is
required. E16 completes its own audit/acceptance/closeout and publishes the Phase 4
package with exact revisions/artifact checksums/contract/runtime/harness pins,
scenario outcomes, execution conditions and inspectable provider observations.

TASK-088 independently verifies that completed output in Phase 5; Gate C remains
pending until it accepts the pair campaign. TASK-089/Gate D also require Dolgorae
core/provider QA, release-scoped Aquarium and Podway compatibility/acceptance
and both products' final QA/artifact checks. Those release obligations MUST NOT
be entry/completion gates for E16. Gul gains no Aquarium orchestration/judgment,
Podway progression or Podway UI. A changed provider candidate requires explicit
impact assessment and refreshed affected evidence; Gul changes require recorded
corrective work, a new candidate and requalification. Acceptance blockers require
an explicit sequence amendment, never incomplete completion or silent interleaving.

These targets amend REQ-QA-003/006 without promoting Current State or granting
execution approval. Original E15 allocations and evidence retain their historical
meaning; current qualification ownership is E16. The matching Dolgorae membership
and sequential-verification amendment remains its owner's prerequisite.

Production admission requires the exact released version and
contract, with strict executable-hash mode retained. A separate isolated RC
profile binds candidate checksums. M7.4 prepares a replacement document set;
current lifecycle authorities remain until final E16 audit and closeout; E15
contract closeout alone does not authorize their removal.

## 2. Product definition and identity

Gul v0.1.0 is a single-user, LLM-free operator interface on macOS. Its sole
execution provider is the independent Dolgorae v2 daemon. Dolgorae owns
sessions, turns, Specialist execution, interactions, writer leases, history
and closure. Gul owns the authenticated HTTPS delivery boundary, Workspace
registration, drafts, presentation and contained FileService reads.

The cockpit target in ADR-0058 extends this interface to the registered
Aquarium tools over their versioned public APIs. Each tool owns its data,
rules and effects. Gul authenticates the user, routes permitted operations
and projects tool state. Sections 5.11 through 5.13 record the shared
cockpit, Podway and Gaori requirements.

| Item | Value |
|---|---|
| Product | Gul |
| Application | `Gul.app` |
| Executable/helper | `gul` |
| Repository identity | `gul` |
| Bundle identifier | `xyz.rootkernel.gul` |
| Application data | `~/Library/Application Support/Gul/` |
| Logs | `~/Library/Logs/Gul/` |
| Cache | `~/Library/Caches/Gul/` |

This identity and its two historical predecessors are recorded in ADR-0042. Historical names carry no authority and do not appear in active normative text. `prompt.md` is user-owned, excluded from version control, and an incoming revision request rather than a contract authority; accepted changes are promoted into these five documents, which then govern implementation.

## 3. Definitions

| Term | Definition |
|---|---|
| Runtime Provider | A trusted, built-in Gul adapter to an out-of-process local runtime, never an arbitrary library, JavaScript extension, or marketplace plugin. |
| Runtime Attachment | Gul configuration identifying provider kind, accepted executable, expected RPC/API versions, binary identity, health, and capability snapshot. The supervised socket is ephemeral runtime state, not attachment data. |
| Workspace Entry | Gul presentation metadata linked to a provider-owned Runtime Workspace ID/digest and a verified canonical root. |
| Direct Session | Retained internal Primary Run binding for a Gul Orchestrated Session; not authority over its Specialists. |
| Orchestrated Session | Provider aggregate created by explicit launch intent; one Primary plus optional Broker-owned Specialists. |
| Prompt History | User-only view of accepted Primary timeline input, preserving original text and provider order. |
| Runtime Activity | Closed provider-defined navigation projection, such as a Direct Session or a future Gorae Mission. |
| Controller Binding | Backend-only association between a Direct Session and its Dolgorae Controller capability. |
| Provider reference | Opaque provider-scoped Run, Turn, interaction, handoff, or artifact identifier. Possession conveys no authority. |
| Runtime Projection | Non-authoritative cached/UI representation of provider-owned state. |
| Observation checkpoint | Gul reconnect metadata containing validated and projection-committed upstream cursors, keyed by provider, runtime object, and stream kind. |
| Client Delivery Sequence | Gul-owned monotonic sequence used to replay browser-facing events. |
| Interaction Summary | Redacted observer-safe pending-interaction description. |
| Controller Interaction | Full normalized interaction fields available only through the bound Controller backend. |
| Interaction Card | Gul-owned browser-facing contract for one interaction kind, populated from a Controller Interaction under a per-kind allowlist. |
| Protected interaction input | A user-supplied secret answer to an interaction the provider marks protected. |
| Access policy transition | Provider-reported support state for changing an existing runtime thread's effective access policy in place. |
| Threadless Run | A Run with no accepted first Turn and therefore no writer authority; when `threadless_acquire_write=false`, its first write is activated only by `SubmitTurn(write_intent=WRITE)`. |
| Live subscription window | The deterministic bounded set of at most eight Runs holding logical `WatchRunEvents` streams over the shared gRPC channel. |
| Runtime operation attempt | Gul-owned, non-authoritative record of a provider mutation identity, pending state, timeout, replay availability, and reconciliation status. It contains no credential or protected input. |
| Projection stamp | Dolgorae-provided complete revision tuple containing captured head cursor plus Run, Writer, and Interaction revisions for compatibility and invalidation checks. |
| Projection convergence state | Gul-owned cache metadata recording per-aggregate stamps, timeline captured head, freshness, and invalidated aggregates; it never grants authority. |
| Provider replay envelope | Owner-only bounded canonical request material retained for crash-safe `StartRun` exact replay in the first release. Continuation replay is deferred with E4-T4. It contains no capability bytes, protected input, SubmitTurn prompt, or image bytes. |
| Runtime timeline | Dolgorae-owned Controller-safe chronology used as the authoritative source for conversation reconstruction. |
| Provider action class | Closed Gul classification of a provider outcome as retryable, operator-action-required, user-choice-required, ambiguous-outcome, or blocked. |
| Presentation action | Gul-local rename, favorite, archive/hide, or navigation operation. |
| Runtime action | Provider-delegated Run, Turn, interaction, writer, or recovery operation. |

## 4. Product invariants

Controller and legacy Run transport rules refer to the historical consumer. Invariant 31 governs the shipped v2 runtime.

1. Gul does not contain or invoke an LLM.
2. Gul does not start or connect directly to Codex App Server.
3. Every Direct Session is backed by exactly one Dolgorae Run.
4. Gul never treats a Codex-owned thread or Turn ID as runtime authority.
5. Dolgorae is authoritative for Run, thread, Turn, interaction, writer, policy, assurance, and recovery state.
6. Gul SQLite is authoritative only for Gul-owned state.
7. A cached projection never overrides a provider snapshot.
8. Controller capability bytes never enter a browser, prompt, workspace, log, event, diagnostics, URL, cookie, ordinary SQLite field, process argv, environment, or stdin.
9. Gul displays `WRITE` only when upstream writer authority is active and effective write policy is verified; a write operation additionally requires explicit write intent.
10. A `shared_readonly` Direct Session cannot be promoted in place.
11. The first release never promotes `shared_readonly` in place or offers write continuation. A later accepted continuation must use a distinct Controller and a threadless dedicated successor.
12. Gul does not directly take writer authority from another Controller.
13. Gorae-managed state is mutated only through a future Gorae Provider.
14. Gul never bypasses Gorae to mutate Gorae-owned Dolgorae Runs.
15. Reasoning and hidden chain-of-thought are never displayed or persisted by Gul.
16. Browser clients never receive unrestricted local paths or runtime capabilities.
17. Browser reconnect never duplicates a runtime mutation.
18. File browsing is independent of LLM execution.
19. Provider failure never causes Gul to invent success or release writer authority.
20. v0.1 supports only explicitly trusted, built-in Runtime Provider adapters.
21. FileService never exposes the reserved provider-private `.dolgorae/**` subtree through any browsing, preview, Git, Markdown-asset, or Submit-image surface.
22. Controller credential storage is outside every Workspace and every path FileService can resolve.
23. Gul never creates, reads, stores, presents, or uses a Dolgorae Operator capability and never invokes an operator-gated operation.
24. Runtime workspace addressing uses the verified canonical path; the returned Runtime Workspace ID/digest verifies identity and never replaces path verification.
25. Gul's security policy binds one distinct Controller credential to each Direct Session/Run pair and never reuses it across Direct Sessions; this is not asserted as a universal Dolgorae invariant.
26. Gul never offers an in-place read/write access change unless the provider reports access-policy transition as supported.
27. An unmapped provider error code or an unknown value in a decision-critical closed enum fails closed as a typed blocker.
28. Protected interaction input is never journaled, cached, logged, returned to a browser, or stored outside the single provider hand-off.
29. A required user action is never withheld because a Run falls outside the live subscription window.
30. Workspace registration never resolves or reveals a path outside the host-configured workspace-root allowlist.
31. Production Dolgorae runtime operations use only the Dolgorae v2 API over the daemon's local Unix domain socket. Gul verifies the socket owner and peer UID before sending requests. The transport is HTTP/1.1 with JSON, SSE for session events, and binary artifact bodies. Socket, peer-verification, or API compatibility failures fail closed without a Machine CLI, TCP, or gRPC fallback.
32. Browser clients never receive a Dolgorae socket path, Controller carrier path, private worker identifier, raw upstream event, or App Server transport detail.
33. A successful event-stream connection grants no mutation authority, and a slow event consumer cannot block unary mutations.
34. A threadless Run never acquires writer authority through a separate Acquire action when `threadless_acquire_write=false`; its first write is one explicit write Turn.
35. Dolgorae timeline is authoritative for runtime conversation history and the mandatory user-only Prompt History section; Gul caches are presentation-only.
36. Artifact references are opaque provider references, not local filesystem paths, unless an accepted contract explicitly states otherwise.
37. Gul never performs lossy conversion of a non-UTF8 provider path or exposes its raw bytes to a browser or log.
38. Gul creates its own Controller credential carriers locally; Dolgorae verifies and binds them but does not create them for Gul.
39. Dolgorae owns RPC gateway socket bind, mode, stale cleanup, and unlink; Gul never unlinks the socket node.
40. Gul never derives decision-critical provider state by parsing human-readable or weakly typed strings.
41. Protected Interaction input is sent only in one bounded `ResolveInteraction` request body and is never materialized as a carrier file.
42. An upstream event invalidation is a mandatory minimum; Gul may add local invalidation but never omit a provider-required aggregate refresh.
43. A partial event may disable a mutation immediately but never enables one until every required Run, Writer, Interaction, and timeline input is fresh and stamp-compatible.
44. Crash-safe exact replay is limited to operations whose canonical non-secret request material was retained before transmission; SubmitTurn prompts and protected Interaction input are never durably retained for replay.
45. Replayable allocation operations retain only role-tagged logical Controller references and expected public Controller IDs; they never persist an absolute carrier path or capability, and StartRun does not pretend that a destination binding already exists.
46. An unresolved replay envelope has a fixed 72-hour v0.1 maximum retention configurable only downward; expiry removes replay material and preserves the non-secret attempt as `OutcomeUnknown` until authoritative reconciliation or explicit operator handling.
47. No fresh ordinary prompt is queued, auto-sent, auto-interrupted, or injected into an active Primary Turn; drafts wait for explicit send after eligibility. Current Interaction answers remain available.
48. Session Close targets the whole owned aggregate through the root and Broker. Gul never loops over child mutations or claims final closure while effects remain unknown.
49. Podway observation is strictly read-only. No Gul UI, backend, or API may edit the FSM, jump, skip, force-complete, or rerun a node, or reset counts. A user may request changes only in an ordinary prompt judged by the executing LLM under Podway rules. Only actual Podway state updates the view.

## 5. Required State ledger

The release gate applies the tiers below to requirements whose owning Tasks belong to the registered Epics selected by `Release scope:` in Roadmap §8. The SOT structural checks apply across the full roadmap and ledgers.

- **Release tier** is the default. A Release-tier requirement must reach Current State with evidence before an in-scope release qualifies.
- **Recommended tier** is a named exception. A Recommended-tier requirement is still Required State and is still implemented under its owning Task. An explicit accepted-incomplete decision may qualify the release when it records the remaining scope and fallback.

A requirement is Release tier unless it appears in the Recommended list below. Moving any requirement into or out of that list needs an accepted ADR and Roadmap change in the same reviewable change; a task may never silently demote its own requirement. Deferred State in Section 6 is outside release qualification.

The initial Recommended list is limited to workspace-review presentation extras whose absence removes convenience without weakening safety, authority, containment, or the core operate-a-Run loop, and each already has a Release-tier degradation path:

| ID | Recommended because | Release-tier fallback | v0.1 exception |
|---|---|---|---|
| REQ-FILE-011 | Per-file Git status is review convenience, not a safety property. | REQ-FILE-014 requires browsing to stay usable without Git. | |
| REQ-FILE-012 | Rendered Markdown is presentation over the same guarded bytes. | REQ-FILE-005 source rendering. | |
| REQ-FILE-013 | Fixed-revision comparison is review convenience. | REQ-FILE-014 typed degradation. | |
| REQ-FILE-016 | The watcher is an enhancement over explicit invalidation. | REQ-FILE-009 is satisfiable by explicit refresh alone. | |

Every other requirement, including all authority, credential, path-containment, interaction, writer, recovery, authentication, network, and qualification requirements, is Release tier.

### 5.0 Consumer release profile and phase rules

Gul v0.1.0 ships the Dolgorae v2 socket API described in Architecture §§3 and 6.4. The E0..E17 gRPC and Controller rows document the historical gRPC consumer preserved on `legacy/v0.1-h4`.

The historical gRPC profile required 27 methods, including complete
`ListRunTimelineItems` and two read-only `OrchestrationService` queries.
The descriptor also included methods outside that supported set.

REQ-DIRECT-010, REQ-DIRECT-017 and REQ-CTRL-013 are defined only in the Deferred
State ledger, owned by E4-T4. Shared safety requirements remain in the active
ledger and describe the first release without requiring continuation work. Do not offer a successor action when its RPC is absent;
show a typed unsupported transition and preserve the source. REQ-DIRECT-014
still prohibits unsafe in-place write conversion. No blanket safety waiver is
created. DeleteRun is optional and not a first-release acceptance action;
presentation hiding and provider deletion remain distinct.

Owner IDs identify responsibility, while the roadmap's phase determines whether
completion evidence is mock-scoped or live. Pre-release completion cannot claim
real credentials, gateway, or provider acceptance; E2/E16 qualify those boundaries.
Historical E0 evidence is retained only for its old pin. New contract pinning,
provider scenario fakes, and assembled pre-release readiness belong to E12-T1,
E13-T1, and E14-T1, respectively. Former E12-T2/T3 are Retired, not incomplete
members of E12. The roadmap orders complete Epics; no pre-release Epic requires
a later Epic's implementation to satisfy its own acceptance.

Foundation Tasks prove their named ports, schemas, repositories, bundle and shell
against isolated test dependencies. They do not promote a requirement whose
acceptance needs the assembled application. The complete requirements retain
these explicit acceptance owners:

E1-T1/T2 are task evidence, not partial promotion of E14-owned REQ-HOST-001/002.

| Required outcome | Foundation or feature contribution | Complete requirement owner |
| --- | --- | --- |
| Authenticated runtime-independent core and shared bundle | E1-T1/T2 foundation and E8 authentication | REQ-HOST-001/002: E14-T1 |
| Authenticated Wails singleton/verified attach | E1-T5 shell and E8 packaging | REQ-HOST-007: E8-T3 |
| Production headless runtime assembly | E1 core, E6 files, E8 authentication/packaging, E2 adapter | REQ-HOST-008: E2-T3 |
| Complete declared application services | E1-T3 contracts and each feature's service implementation | REQ-API-001: E14-T1 |
| No duplicate state-changing operation on browser retry | E1-T3 concurrency contract and E5 attempt/replay implementation | REQ-API-002: E5-T3 |
| Installed PWA navigation across refresh | E7-T1 navigation and E8 PWA packaging | REQ-UI-007: E8-T3 |

Until E8 supplies real account/session protection, production product access MUST
remain denied. Test principals and fake dependencies are explicit isolated test
injections, never production bypasses. E13-T1 proves provider scenario behavior
without requiring Gul feature implementations; E14-T1 proves those completed
features together. This splits evidence ownership, not product safety or release
scope. E2 qualifies the released-provider integration with permitted native
fakes; E16 retains live, device, fault/security and deployment proof.

### 5.1 Host, authentication, and network

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-HOST-001 | Gul MUST provide a Go core, loopback delivery, and persistence that run without Wails and without an LLM runtime. | The assembled core, listener, and persistence serve an authenticated client with no Wails process or real provider present; E1 supplies the foundation and E8 supplies authentication. | E14-T1 |
| REQ-HOST-002 | One frontend bundle MUST serve both authenticated remote clients and the desktop shell. | The bundle is served over the authenticated listener and the shell reuses it with no second bundle or API surface. | E14-T1 |
| REQ-HOST-007 | Gul MUST ship a macOS Wails v3 desktop shell that starts the shared core in-process when absent or attaches to the verified existing `gul serve`, adding no domain authority or second runtime path. | Authenticated desktop and singleton/verified-attach tests pass against the same API; E1-T5 supplies the shell foundation. Capability inventory shows only WebView delivery and host-native affordances. | E8-T3 |
| REQ-HOST-008 | Gul MUST provide production `gul serve` headless mode that starts the shared core, authenticated HTTPS/ConnectRPC service, the Dolgorae v2 manager and engine, event aggregation, and FileService without a Wails window. | Headless browser E2E passes with the released provider and no Wails process; E1's foundation or E14's fake evidence alone cannot promote this requirement. | E2-T3 |
| REQ-HOST-009 | Exactly one Gul core per user and data directory MUST own the runtime lock. Gul.app MUST attach to a verified healthy existing `gul serve`; a second headless invocation MUST exit without starting another core or Dolgorae server. | Desktop/headless contention and spoofed-owner tests pass. | E8-T3 |
| REQ-HOST-010 | Headless packaging MUST include user `launchd` operation, graceful upgrade/restart, host sleep/wake recovery, owned-process and protected-log locations, and actionable port-collision behavior. | Login, upgrade, sleep/wake, collision, and log-permission drills pass. | E8-T3 |
| REQ-HOST-003 | Gul APIs MUST use Protobuf-defined ConnectRPC services. | Generated Go and TypeScript clients compile without handwritten feature REST APIs. | E1-T3 |
| REQ-HOST-005 | Gul MUST pin Go, project dependencies, and active generators exactly; enforce minimum versions without upper bounds for other host executables; and report target Runtime Provider compatibility. | `toolchain/versions.env` is the single bootstrap authority; `make toolchain-check` enforces the exact Go version and minimum versions for other host executables while project manifests pin dependencies and active generators exactly. Missing and incompatible host fixtures, project-pin validation, and generated-output drift checks pass without installing or rewriting tools. | E0-T8 |
| REQ-HOST-006 | Runtime diagnostics MUST fail closed or display a blocker for unsupported or unverifiable dependencies. | Missing, changed, and incompatible dependency fixtures never enable runtime mutations. | E16-T15 |
| REQ-AUTH-001 | Gul MUST support exactly one local password-authenticated account. | Host-authorized local first-run setup atomically retains or creates one stable subject; remote, expired, foreign and reused setup grants are denied. No username, team, or second-account creation surface exists. | E8-T1 |
| REQ-AUTH-002 | Password material MUST use an approved salted password hash and never be persisted or logged in plaintext. | ADR-0013 pins bounded Argon2id costs and exact UTF-8 password policy. Independent salts, malformed-record refusal, rollback, reopen/backup, password clearing and sanitized-error tests pass with source review. | E8-T1 |
| REQ-AUTH-003 | Login MUST create a revocable server-side session represented by a `Secure`, `HttpOnly`, `SameSite=Strict` cookie. | Cookie, expiry, logout, and revocation tests pass. | E8-T2 |
| REQ-AUTH-004 | Login and mutations MUST resist brute force, CSRF, and cross-origin abuse. | Rate-limit, Origin, CSRF, and negative tests pass. Approved ADR-0055 M1.1 uses per-auth-session reads at 30/s with burst 90, mutations at 2/s, three streams per auth session/twelve total, and five failed logins per minute. | E8-T2 |
| REQ-NET-001 | Gul remote access MUST remain tailnet-only through Tailscale Serve; Gul's own endpoint MUST refuse Funnel. Other projects may use Funnel on other ports. | No Gul public exposure; any `Tailscale-Funnel-Request` header receives 403. E16-T4 owns implementation and qualification of the accepted amendment. | E8-T3 |
| REQ-NET-002 | The shared HTTPS/ConnectRPC listener MUST bind to loopback by default. | Tests reject accidental non-loopback binding. | E8-T3 |
| REQ-NET-003 | Remote browser access MUST use HTTPS. | PWA and ConnectRPC operate without mixed content through Tailscale Serve. | E8-T3 |
| REQ-NET-004 | Startup, background inspection and diagnostics MUST verify that Gul's root/background Serve endpoint targets its authenticated loopback listener and refuses Funnel. Require matching Tailscale CLI/daemon versions at least 1.102.4. Refresh every 30 s; retain last-good proof for less than 2 min after transient fetch failure, invalidating known unsafe proof immediately. The Dolgorae Unix socket MUST never be a Serve target. | Misrouted, overlapping, Funnel and unknown-route fixtures block remote readiness; disjoint foreign Foreground/Funnel routes remain allowed. Request handling invokes no native inspector. E16-T4 owns amendment verification. | E8-T3 |

### 5.2 Runtime Provider and attachment

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-RUNTIME-001 | v0.1 MUST support the released Dolgorae Orchestrated Session consumer profile as its sole execution provider. | No direct App Server path or production fake/CLI fallback exists; actual qualification follows release pinning. | E2-T1 |
| REQ-RUNTIME-002 | Providers MUST be trusted, built-in, typed, and out-of-process. | No dynamic library, arbitrary JavaScript extension, or generic `Execute(action,json)` port exists. | E1-T3 |
| REQ-RUNTIME-003 | Gul MUST discover the configured Dolgorae executable and validate binary identity, version, public RPC API version, and required capabilities before enabling runtime mutations. | Compatible, incompatible, missing, replaced, and changed-binary fixtures pass. | E2-T1 |
| REQ-RUNTIME-004 | Gul MUST expose provider health, compatibility, capabilities, profiles, lanes, assurance, models, and relevant native-subagent summaries without reinterpreting Codex. | UI values match provider projections. | E2-T1 |
| REQ-RUNTIME-005 | Production runtime operations MUST use the Dolgorae v2 socket transport in invariant 31. | Socket owner and peer UID checks precede HTTP/1.1 requests. An unverified or incompatible peer cannot trigger an alternative transport. | E2-T1 |
| REQ-RUNTIME-006 | Gul MUST probe the independent Dolgorae v2 daemon, bound its own requests and health polling, and preserve the daemon across Gul shutdown. | The manager discovers the executable, can start `dolgorae serve` detached, and stops only Gul-owned observation and idle connections. | E2-T1 |
| REQ-RUNTIME-007 | Every mutation MUST follow its provider operation's concurrency contract. | Idempotency keys are used only where accepted; generation fencing is used where required; tokenless operations are never blindly retried after an ambiguous result. | E2-T3 |
| REQ-RUNTIME-008 | Protocol operations and wire shapes MUST be enabled only after an accepted executable/release contract is verified. | The dependency ledger identifies the published release, immutable source/consumer lock, binary, schema, and probe evidence; source-built diagnostics remain separate. Release drift is regenerated and checked, and the admission matrix records contract-backed support and refusal for each required operation. | E2-T0 |
| REQ-RUNTIME-009 | Gul MUST display disconnected, incompatible, busy, and degraded provider states without fabricating runtime state. | Failure fixtures preserve the last projection as explicitly stale. | E5-T1 |
| REQ-RUNTIME-011 | A versioned gRPC service, operation, identifier, enum, typed-error detail, projection, carrier, timeline, artifact, and capability inventory plus fake-server fixtures MUST exist before production provider work. It MUST map every semantic port operation to an exact RPC request/response type, a local credential-store operation, or a Gul-only projection operation; record Controller/workspace prerequisites, idempotency, timeout class, retry, lost-response reconciliation, projection update/invalidation, and capability requirement; and retain the exact Machine CLI schema separately. | Every operation has exactly one accepted owner/mapping, all RPC rows resolve to the pinned descriptor, supported-version and required-capability matrices are complete, mutation policies are exhaustive, and generated drift checks fail on upstream change. | E0-T7 |
| REQ-RUNTIME-012 | Recover and Reconcile MAY be exposed only through a typed RecoveryCapability advertised by the provider. | Unsupported operations are absent; supported actions use provider authorization and results. | E5-T1 |
| REQ-RUNTIME-013 | Gul MUST read and surface the provider's access-policy-transition support state per selected Runtime Profile. | Supported, unsupported, and unverified fixtures produce distinct projections; no state is inferred from a successful read turn. | E2-T1 |
| REQ-RUNTIME-014 | The gRPC adapter MUST follow its accepted versioned capability bootstrap: frozen public-v1 uses `RequestContext.protocol_version=0` with Gul's minimum/maximum range; adopted public-v2 uses protocol 2 from the initial `GetCapabilities` query with minimum and maximum both 2. Every later request MUST use the admitted version. It MUST validate versions, descriptor and credential digests, supported methods, required features, event projection, Interaction payload contract, and artifact/Interaction bounds; use generated decoders; reject unknown required enum values; and preserve unknown optional data only when the accepted policy permits it. Successful wire decoding alone MUST NOT imply semantic compatibility. | Frozen-v1 protocol-zero and public-v2 protocol-two bootstrap, accepted/rejected range, digest drift, missing method/feature/bound, unknown-required-enum, allowed-optional-data, and disallowed-optional-data fixtures produce the specified result. The ordinary host supplies valid request UUIDs, checks the credential schema ID against its pinned `$id`, and applies the accepted operation-specific capability matrix without rewriting advertised values or confusing execution inputs with capability outputs. | E2-T1 |
| REQ-RUNTIME-015 | Provider reads MUST be coalesced and rate-bounded through single-flight per operation key plus per-provider concurrency and refresh budgets; mutation RPCs MUST remain independent from event-stream consumer speed. | Startup, reconnect, foreground-resume, multi-client, and slow-consumer bursts remain within budgets and do not delay unrelated unary mutations. | E2-T1 |
| REQ-RUNTIME-016 | The supervised socket pathname MUST be absolute under `~/Library/Caches/Gul/runtime/`, beneath owner-only non-symlink directories outside every Workspace, and MUST never be selected by a browser or remote caller. Gul owns parent creation/validation and unused-path selection; Dolgorae owns gateway singleton state, bind/chmod, stale proof/unlink, and graceful cleanup. Gul MUST never unlink the socket. | Wrong-owner, permissive-mode, symlink, workspace-contained, stale, live-collision, TCP-fallback, browser-supplied path, and attempted Gul-unlink fixtures fail closed; an active gateway without an accepted attach contract yields `RpcServerAlreadyRunning`. | E2-T1 |
| REQ-RUNTIME-017 | Startup MUST complete within 15 seconds, including a 5-second readiness handshake; graceful shutdown MUST complete within 10 seconds and drain unary operations for at most 5 seconds. | Boundary-time fixtures prove mutation remains disabled before readiness and only the owned child can be terminated after grace expiry. | E2-T1 |
| REQ-RUNTIME-018 | Crash restart MUST use jittered exponential backoff of 1, 2, 4, 8, and 16 seconds, capped at 30 seconds and five starts per rolling 60 seconds; five stable minutes reset the budget. Protocol, identity, socket and ownership incompatibility MUST stop automatic restart. Under approved ADR-0055 M1.1, initial transient failures MUST remain supervised and budget exhaustion MUST wait through a five-minute cooldown before retry. | Restart fixtures verify rate, jitter bounds, reset, initial retry, cooldown cancellation/recovery, and terminal blockers; E15-T3 implements the approved M1.1 change. | E5-T1 |
| REQ-RUNTIME-019 | A public RPC server restart MUST NOT mark a durable Dolgorae Run failed. Gul MUST re-handshake, refresh snapshots and timeline, and resume Run streams; mutations in flight at disconnect become unresolved until reconciled. | Gateway-restart fixtures preserve Run identity and recover projections without duplicate mutations. | E5-T2 |
| REQ-RUNTIME-020 | Production dependency injection MUST register only the gRPC provider. The Machine CLI adapter MAY be used only by explicit diagnostics, operator procedures, development fixtures, emergency inspection, and CLI-versus-gRPC conformance tests. | Removing or breaking gRPC produces a compatibility blocker and never invokes a CLI mutation or event follower. | E16-T14 |
| REQ-RUNTIME-021 | gRPC status messages MUST NOT be parsed. gRPC status codes plus accepted typed Dolgorae error details MUST map exhaustively into Gul domain errors, and missing or malformed details MUST fail closed. | Mapping coverage includes transport, deadline, protocol, Controller, writer, threadless, interaction, recovery, outcome, slow-consumer, artifact, path, Run-conflict, and operator-action cases. | E1-T3 |
| REQ-RUNTIME-022 | The accepted Dolgorae contract's typed Run, Turn, writer, policy, assurance, recovery, lineage, profile, configuration, Interaction, and event projections MUST remain independent decision inputs and MUST NOT be inferred from another aggregate or free-form field. E0-T7 owns only the historical typed-state contract and fixture invariant at its original pin. New producer-contract publication, repinning and regenerated evidence are owned exclusively by REQ-CONSUMER-001/E12-T1; this historical requirement does not certify the new contract. | Contract fixtures reject each missing, unknown, stale, stamp-incompatible, or string-only decisive field independently and prove that `effective_access`, `writer_state`, `recovery_status`, `writer_policy_confirmation`, `compatibility`, and `action` strings are never parsed for semantics. | E0-T7 |
| REQ-RUNTIME-023 | Gul v0.1 MUST NOT call or expose `ListProfileDiagnostics`, `SetDefaultEffort`, `ForkRun`, `VerifyRun`, or the Prepare/Commit/Cancel WriterHandoff RPCs. Their presence in the public descriptor MUST NOT block compatibility; future use requires a separate ADR and typed provider-port extension. | API and provider inventories contain no generic passthrough and no route to any intentionally unsupported RPC. | E1-T3 |

### 5.3 Workspace Entries

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-WS-001 | Multiple local Workspace Entries MUST be registrable through either a host-controlled directory picker or bounded server-side browsing restricted to the configured workspace-root allowlist. | Both paths register the same verified canonical root; a browser cannot submit an arbitrary absolute path through either one, and registration is possible from a remote client without host access. | E3-T1 |
| REQ-WS-003 | Every Workspace Entry MUST have a user-visible display name independent of its directory basename. | Rename affects presentation only. | E3-T2 |
| REQ-WS-004 | Multiple provider workspaces and Direct Sessions in different workspaces MUST be usable concurrently. | Concurrent fixtures do not create Gul-owned writer arbitration. | E3-T3 |
| REQ-WS-006 | Runtime calls and FileService MUST use the Workspace Entry's verified canonical root; the provider ID/digest verifies it. | Missing, moved, or mismatched roots fail closed and require reattachment. | E3-T1 |
| REQ-WS-007 | Registration MUST inspect an already initialized Dolgorae workspace by passing the host-controlled absolute path with no expected Runtime Workspace ID, then store the returned verified canonical root and Runtime Workspace ID/digest. Every later revalidation MUST send the stored canonical path and expected ID, and every other workspace-scoped RPC MUST use a `WorkspaceRef` from that verified attachment. | Gul never invokes `init`; bootstrap omits the ID; subsequent workspace reads include `WorkspaceRef`, while user-global ListProfiles/GetProfile requests do not; revalidation and identity-mismatch fixtures pass; neither browser path nor browser workspace ID is authoritative. | E3-T1 |
| REQ-WS-008 | Removing a Workspace Entry presentation MUST NOT close, delete, or otherwise mutate runtime activities. | UI removal and provider deletion remain distinct confirmed operations. | E3-T3 |
| REQ-WS-009 | v0.1 MUST accept pre-initialized workspaces with a compatible user-global Profile and preprovisioned named Specialist Policy. | Missing workspace/profile/policy or unavailable Profile Server produces typed provider blockers; Gul does not provision or repair them. | E3-T1 |
| REQ-WS-010 | Canonicalization MUST collapse symlink, `..`, case-alias, and alternate-spelling paths into one verified workspace identity where the host filesystem does so. | Duplicate and move/mismatch tests fail closed or resolve to the same identity. | E3-T1 |
| REQ-WS-011 | Gul MUST NOT create an automatic Git worktree. | Inspection and tests show no worktree-creation operation. | E3-T1 |
| REQ-WS-012 | The workspace-root allowlist MUST be host-configured, canonically resolved at load, and MUST bound every registration browse; no listing, existence answer, or error MUST reveal or resolve a path outside it, and the reserved provider-private subtree MUST stay denied. | Absolute, traversal, symlink-escape, case-variant private-subtree, and outside-root probes fail closed with an indistinguishable typed error; an empty allowlist or one containing only missing roots disables server-side browsing without disabling the host picker. Under approved ADR-0055 M1.1, missing configured roots do not block startup or other valid selections; invalid, unsafe and private roots still disable registration browsing. In-root case aliases resolve under REQ-WS-010. | E3-T1 |

### 5.4 Direct Sessions and provider references

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-DIRECT-001 | A workspace MUST support multiple Direct Sessions, each mapped one-to-one to a Dolgorae Run ID. | Three independent Runs can be listed and reopened without a Codex thread field. | E3-T3 |
| REQ-DIRECT-002 | Orchestrated Session creation MUST use a parentless `direct_interactive` Primary root with a protected `interactive_client` carrier and explicit `orchestration_launch(use_case=dolgorae_orchestrated_session,specialist_policy_name)`. A low-level `direct_interactive` Run without accepted launch intent is not a Gul session. | Outbound semantic request and accepted projection match every required field; missing or invalid launch intent fails without creating or labeling a session. | E2-T3 |
| REQ-DIRECT-003 | Permanent `shared_readonly` creation MUST require an explicit user choice and warning. | UI and API tests prevent accidental selection. | E3-T4 |
| REQ-DIRECT-004 | Submit MUST include Direct Session ID, prompt, an explicit closed `write_intent` enum of `READ` or `WRITE`, optional validated image references, optional effort override, and the persisted idempotency identity required by the accepted operation policy. | Read/write routing and duplicate handling match the provider contract; unknown intent values fail before provider invocation. | E2-T3 |
| REQ-DIRECT-005 | Submit and Interrupt MUST delegate acceptance and lifecycle authority to Dolgorae. | Gul never advances a Turn state independently. Protected busy-Turn Interrupt retains the session; uncertain tokenless attempts are observed without replay. | E2-T3 |
| REQ-DIRECT-006 | The shared action evaluator MUST distinguish Primary Pause/Resume/Interrupt, aggregate-aware root Recover/Reconcile and whole-session Close. Every action requires advertised capability and fresh typed eligibility; active owned work or typed UNVERIFIED background requires explicit interrupt confirmation. A fresh compatible owned root may request Close with that consent so the Broker can settle its effects; unresolved mutation outcomes and required recovery still block Close. DeleteRun and CreateWriteContinuation are absent from the first-release action set. | E4-T3 classifies all actions and blockers without executing unsafe placeholders. Close coordination belongs to REQ-SESSION-002/E5-T1; browser close/hide is local, and Primary Pause/Interrupt is never aggregate pause. | E4-T3 |
| REQ-DIRECT-007 | Rename, favorite, hide/archive, and navigation changes MUST remain Gul-local presentation actions. | Provider state is unchanged. | E3-T2 |
| REQ-DIRECT-008 | Runtime conversation history MUST be reconstructed from the Controller-safe Dolgorae timeline and current Run snapshot and MAY be cached only as a non-authoritative presentation projection. | Open, reconnect, provider restart, and Gul restart merge timeline items by validated identity and chronology without duplication. | E4-T5 |
| REQ-DIRECT-009 | Runtime Profile selection MUST display compatibility, models, lanes, maximum assurance, capability summary, and runtime version. | Selection is blocked when the requested configuration is unsupported. | E3-T4 |
| REQ-DIRECT-011 | Each image reference MUST contain Workspace Entry ID, normalized relative path, and a closed detail token. | Absolute, traversal, symlink-escape, oversized, unsupported, and `.dolgorae/**` references fail before provider invocation. | E2-T3 |
| REQ-DIRECT-012 | `runtime_run_id`, `runtime_turn_id`, `interaction_request_id`, `handoff_id`, and `artifact_id` MUST be typed opaque provider references, never Codex-owned authority fields. | Required operation identifiers exist; serialization proves that possessing an ID grants no authorization. | E2-T3 |
| REQ-DIRECT-013 | A write-intent submission rejected for upstream writer conflict MUST produce a distinct typed `writer_busy` presentation. | UI names safe owner/blocker information and never reports write acceptance. | E4-T3 |
| REQ-DIRECT-014 | Where access-policy transition is unavailable or unverified, a Direct Session's access character MUST be fixed after its first Turn. The first release MUST surface a typed unsupported-transition blocker and preserve the source without offering continuation. | Unsupported and unverified fixtures offer neither source promotion nor continuation; supported existing-thread fixtures retain per-submission intent. Future continuation belongs to deferred E4-T4. | E4-T3 |
| REQ-DIRECT-015 | Gul MAY show provider-owned Specialists as observer-only projections beneath a session using public Run parent references and authorized aggregate reads. It MUST NOT create child Controllers, mutate children, or reconstruct authoritative membership from parent links. | E3-T3 displays observable member status without child controls and uses GetOrchestratedSession for aggregate facts. Result discovery/rendering is separately owned by REQ-SESSION-004/E4-T5 and is not an E3-T3 acceptance prerequisite. | E3-T3 |
| REQ-DIRECT-016 | A threadless dedicated Run with `threadless_acquire_write=false` MUST activate its first writer only through `SubmitTurn(write_intent=WRITE)`; Gul MUST NOT expose or invoke `AcquireWriter` first. | First-write acceptance confirms effective policy and writer state; an explicit threadless Acquire attempt is rejected before provider invocation. | E4-T3 |
| REQ-DIRECT-018 | Every provider mutation MUST have a persisted local policy defining deadline, cancellation, retry eligibility, ambiguous-response handling, reconciliation, browser pending state, and final projection source. | The operation-policy inventory is exhaustive and transparent gRPC mutation retries are disabled. | E5-T3 |
| REQ-DIRECT-019 | `RunConfigurationProjection` MUST be authoritative for profile, purpose/label, model, current default effort, required capabilities, parent provenance, and instructions identity. Gul MUST refresh Direct Session presentation from it after StartRun, GetRun/snapshot refresh, Gul restart, and Dolgorae restart; the original request and local cache MUST NOT override it. | Reconnect and restart fixtures replace stale local values with the provider configuration and never require the original request as authority. | E3-T3 |
| REQ-DIRECT-020 | Before `StartRun`, Gul MUST persist its idempotency key, Controller ID, credential-store reference, Workspace ID, normalized semantic request identity, and attempt state. A lost response MUST first replay the exact request with the same key, Controller, and carrier; Controller-matched `ListRuns` is secondary, and `GetRun`/`ReconcileRun` apply only after a Run ID is known. | Fault injection returns the original Run and never mints a new key or credential or requires an unknown Run ID. | E5-T3 |

### 5.5 Controller credentials and interactions

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-CTRL-001 | Every Direct Session MUST reference exactly one backend-only Controller Binding to its Run; its capability material MAY be in a typed unhealthy state. | Browser contracts contain health and references, never capability bytes. | E2-T2 |
| REQ-CTRL-002 | Gul-owned Controller capabilities MUST be stored as create-exclusive owner-only files below the capability-advertised `~/.dolgorae/controller-carriers/gul/<installation-id>/`, outside ordinary plaintext SQLite and every Workspace/FileService path. Parent directories MUST be `0700`, files `0600`, and every relevant component non-symlinked and current-user-owned. | Exclusive-create, wrong-mode/owner/type, symlink, containment, fsync, and replacement-race fixtures fail closed; loss produces a typed blocker and reset remains provider-external. | E2-T2 |
| REQ-CTRL-003 | Controller capability bytes MUST reach Dolgorae only through the accepted protected capability file carrier in an authorized RPC request. Credentials MUST NOT appear in gRPC metadata; the carrier path is backend-only and revalidated immediately before every authorized call. | Bytes and carrier paths never appear in browser payloads, metadata, argv, environment, or stdin; owner, mode, type, symlink, and containment checks precede each call. | E2-T2 |
| REQ-CTRL-004 | Logs, errors, diagnostics, events, prompts, workspaces, cookies, URLs, and browser storage MUST exclude capability bytes and digests. | Redaction and canary-secret tests pass. | E16-T15 |
| REQ-CTRL-005 | Before StartRun, Gul MUST locally create and validate a new credential carrier through `DolgoraeControllerCredentialStore`, then supply its derived carrier reference for Dolgorae verification and binding. `CreateControllerCredential` MUST NOT exist in the Runtime Provider port. | Provider inventory contains only `VerifyController`; local-store and provider fakes prove that Dolgorae neither creates nor implicitly invents a Gul credential and the source credential cannot authorize the destination. | E2-T2 |
| REQ-CTRL-006 | Controller credential storage MUST be outside every Workspace root and every path FileService can resolve. | Startup refuses an unsafe store location and path-replacement tests fail closed. | E2-T2 |
| REQ-CTRL-007 | Gul MUST never create, read, store, present, or use Dolgorae Operator capability material or invoke an operator-gated operation. | API, process, storage, and diagnostics inventories contain no Operator carrier or operation. | E16-T15 |
| REQ-CTRL-008 | A missing or invalid Controller capability MUST be a typed blocker that persists until an externally provisioned capability is adopted under REQ-CTRL-009. | No in-product reset is claimed; affected mutations fail closed before verified adoption. | E5-T1 |
| REQ-CTRL-009 | Gul MUST support adopting an externally provisioned Controller capability for an existing Direct Session only through host-controlled selection, local path/owner/mode/type validation, side-effect-free `VerifyController`, and atomic binding replacement followed by a fresh Run including recovery/configuration, Writer status, pending/Controller Interactions, and timeline as needed. | Adoption succeeds for a matching Run and fails closed for arbitrary browser paths, mismatched Runs, malformed carriers, symlinks, and ambiguous verification without an Operator capability. | E2-T2 |
| REQ-CTRL-010 | Gul security policy MUST bind one distinct Controller capability to each Direct Session/Run pair and MUST NOT reuse it across Direct Sessions. | Storage and StartRun fixtures prove distinct bindings; continuation-specific checks remain deferred with E4-T4. The documentation does not claim this as a universal Dolgorae invariant. | E2-T2 |
| REQ-CTRL-011 | Ordinary SQLite MUST store only a logical relative credential key, protected binding reference, public metadata, and health, never credential bytes, an absolute/unvalidated carrier path, or the supervised RPC socket path. Absolute carrier paths MUST be derived under the trusted root and fully revalidated immediately before every authorized RPC. | Schema and canary inspection pass; traversal, alternate-root, symlink, owner, type, and mode replacement fixtures fail closed. | E1-T4 |
| REQ-CTRL-012 | The local credential store MUST emit schema version 1 with a UUIDv7 `controller_id`, `kind=interactive_client`, stable trusted-local Gul installation ID, stable trusted-local account `subject_id`, and 32 `crypto/rand` bytes encoded as unpadded base64url; it MUST use exclusive create with no overwrite, fsync the file and parent, and clear capability buffers where practical. | Exact-schema and negative fixtures verify UUID version, 32-byte decoding, encoding, trusted ID provenance, durability ordering, collision refusal, and secret absence from logs and SQLite. | E2-T2 |
| REQ-INTERACT-001 | Direct Run Interaction Summaries MUST be delivered through Gul client events as pending-state notifications; the actionable payload is the Interaction Card defined by REQ-INTERACT-009. | Reconnect restores the current summary and card without duplicating resolution. | E4-T2 |
| REQ-INTERACT-002 | The backend MAY fetch a Controller Interaction only through the Direct Session's valid Controller Binding. | Observer, lost-binding, and wrong-controller attempts fail closed regardless of known IDs. | E4-T2 |
| REQ-INTERACT-003 | The browser MUST receive only fields required to answer or approve an interaction. | Contract allowlist excludes secrets, unrestricted paths, and raw runtime payloads. | E4-T2 |
| REQ-INTERACT-004 | Resolve MUST forward a normalized response using the provider's concurrency contract; its immediate response is a resolution status/receipt, not a complete refreshed Interaction. Gul MUST refresh the summary, authorized detail, or Run snapshot when required, and Dolgorae determines stale, resolved, or invalid state. | Concurrent clients converge on the provider receipt and subsequent authoritative reads without treating the receipt as a full Interaction. | E4-T2 |
| REQ-INTERACT-005 | Approval, denial, answer, expiration, cancellation, and provider failure MUST be visually distinct. | Component and browser tests cover every state. | E4-T3 |
| REQ-INTERACT-006 | Multiple connected clients MUST converge without Gul claiming authoritative exactly-once resolution. | The first upstream-accepted response wins and later clients receive the provider result. | E4-T2 |
| REQ-INTERACT-007 | Each interaction presented for user action MUST carry the provider-supplied minimum decision context for its kind, including affected command or path, reason, scope, and risk where supplied. | Per-kind contract fixtures fail when a required decision-context field is absent. | E4-T2 |
| REQ-INTERACT-008 | Every advertised provider interaction kind MUST be explicitly classified as supported or unsupported; an unclassified or unknown kind MUST fail closed and surface a blocker, never be dropped or auto-resolved. | Coverage fixtures fail on an unclassified advertised kind, and injected unknown kinds produce a typed blocker. | E4-T2 |
| REQ-INTERACT-009 | The browser-facing Interaction Card MUST be a distinct Gul-owned typed contract per interaction kind, derived by merging the observer summary and Controller Interaction with the same ID under a per-kind allowlist. The typed `ControllerInteraction.payload` oneof MUST map command approval, file-change approval, user input, and unsupported variants exhaustively after envelope/stamp, kind/variant, and effective size-limit validation. Arbitrary JSON selected only by `summary.kind` is forbidden. | Per-kind fixtures reject unknown variants, stamp drift, kind mismatch, oversize payloads, and fields outside the card allowlist; the stream summary alone never satisfies a Controller-sensitive card. | E4-T2 |
| REQ-INTERACT-010 | Protected interaction input MUST be validated in memory and sent only in one `ResolveInteraction` RPC body bounded by `min(maximum_response_bytes, 64 KiB)`, never a file carrier or metadata. Gul MAY persist only Interaction ID, idempotency key, attempt state, and non-secret metadata; response JSON, protected input, and secret-derived values MUST be excluded from delivery records, retry queues, cache, SQLite, logs, metrics, traces, diagnostics, error text, and browser storage. Protected-response RPCs MUST be excluded from automatic gRPC retries and protected input MUST never be automatically replayed. | Canary-secret tests prove absence from every store/surface; oversize values fail before parsing and invocation; lost-response tests refresh summary/full state, finish if resolved, request the value again only if pending, and otherwise preserve unresolved state. | E4-T2 |
| REQ-INTERACT-011 | A Run event MAY notify Gul that an Interaction opened but MUST NOT be treated as the complete Controller-scoped payload. | Tests require a Controller-authorized fetch before presenting protected or decision-sensitive fields. | E4-T2 |
| REQ-INTERACT-012 | Incoming Controller payloads and outgoing responses MUST each use the smaller of the provider-advertised and Gul-local byte limit, validated before parsing and before forwarding without including rejected bytes in diagnostics. Gul v0.1 MUST set `GUL_MAX_SAFE_INTERACTION_PAYLOAD_BYTES` to 8 MiB and the local protected-response cap to 64 KiB. | Boundary and oversize fixtures independently exercise `maximum_safe_payload_bytes`, the exact 8 MiB local safe-payload cap, `maximum_response_bytes`, and the 64 KiB local response cap. | E4-T2 |

### 5.6 Writer-state presentation and actions

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-WRITER-001 | Writer UI MUST use provider projections for authority state, generation, effective access/verification, lane, assurance, owner, and blocker, while Gul derives actions through its closed action evaluator. | No Gul writer-lock row, provider-supplied authoritative `allowed_actions`, or local authority state machine exists. | E4-T3 |
| REQ-WRITER-002 | `WRITE` MUST be displayed only for active writer authority plus verified effective write policy; an individual write operation also requires `write_intent=write`. | Declared UNKNOWN/UNVERIFIED displays `Policy unverified`. With requested and achieved BEST_EFFORT_PERSONAL_ALPHA, fresh compatible owned idle state may admit READ, threadless first WRITE, or explicit WRITE with matching same-Run ACTIVE authority. Request eligibility does not verify effective access; READ does not release an existing writer. Missing, malformed, failed, transitioning, unsupported or higher-assurance policy remains closed. | E4-T1 |
| REQ-WRITER-003 | Acquire and Release MUST delegate to Dolgorae only when the closed evaluator permits them and MUST display its accepted projection. Acquire is invalid for a threadless Run when `threadless_acquire_write=false`. | Local transactions do not grant or release authority; threadless acquisition is rejected before RPC. | E4-T3 |
| REQ-WRITER-005 | When another Controller owns the writer, Gul MUST show external management and MUST NOT offer direct takeover; when that Controller belongs to another Gul Direct Session, Gul MAY offer navigation to that session where the provider allows Release from it. | Only provider-allowed inspect, open, or request-release actions appear; a Controller outside Gul yields no mutation action. | E4-T3 |
| REQ-WRITER-006 | Provider failure, missing or malformed policy MUST fail closed without altering cached owner or generation. A declared UNKNOWN/UNVERIFIED best-effort policy follows the bounded request admission in REQ-WRITER-002 and never implies verified access. | Recovery fixtures never invent release or write access. | E5-T1 |
| REQ-WRITER-007 | Writer transfer between Gul Direct Sessions MUST use provider Release followed by a separate provider Acquire; Gul MUST present the intervening unowned window and MUST NOT describe the pair as an atomic transfer. | Release/acquire fixtures show an explicit unowned state, a competing acquisition is reported from the provider result, and no Gul-side queue or reservation exists. | E4-T3 |
| REQ-WRITER-008 | The first-release action evaluator MUST return only `CanSubmitRead`, `CanSubmitWrite`, `CanAcquireWriter`, `CanReleaseWriter`, `CanInterrupt`, `CanResolveInteraction`, `CanRecover`, `CanReconcile`, `CanAdoptController`, `CanPausePrimary`, `CanResumePrimary`, `CanRequestSessionClose`, `RequiresCloseConfirmation`, `RequiresOperatorAction`, `RequiresFreshSnapshot`, `BlockedByOutcomeUnknown`, `BlockedByCredentialState`, `BlockedByBackgroundExecution`, and `BlockedByProviderCompatibility`. Session actions require fresh aggregate state and its independent revision; active owned work or typed UNVERIFIED background requires explicit interrupt confirmation. Root Close may proceed with that consent under independent credential, ownership, capability, outcome and recovery guards. Background uncertainty still blocks ordinary Submit, Acquire and Release. These Gul-owned decisions do not grant authority or prove closure. A continuation-required provider state maps to a typed unsupported blocker, not an action. Threadless first write maps to `CanSubmitWrite`, valid existing-thread acquisition to `CanAcquireWriter`, and outcome/recovery states block conflicts. The evaluator's typed inputs remain exhaustive and missing, unrecognized enum, malformed, or string-only values fail closed. Declared UNKNOWN/UNVERIFIED best-effort values follow REQ-WRITER-002. Same-Run ACTIVE Release is independent of verified access presentation and retains quiescence, generation, revision, authentication and recovery guards. | State-matrix tests cover every provider condition and prove every button and endpoint uses the same result; no successor or continuation action is rendered. | E4-T3 |

### 5.7 Events, persistence, and recovery

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-PROJ-001 | Provider snapshots are authoritative; cached Runtime Projections MUST be marked stale and replaced on reconnect. | Conflicting cache never overrides upstream. | E5-T2 |
| REQ-PROJ-002 | Dolgorae Cursor and Gul Client Delivery Sequence MUST be independent typed sequencing domains. Upstream cursor wire/storage representation MUST follow the accepted gRPC contract without conversion into a Gul delivery number. | Serialization and migration tests reject ambiguous use and prove that reconnect in either domain does not advance the other. | E4-T1 |
| REQ-PROJ-003 | Event bridges MUST preserve provider ID, runtime object ID, upstream cursor, delivery sequence, and correlation ID. | Reconnect tests preserve identity and order. | E4-T1 |
| REQ-PROJ-004 | Gul client events MUST use a monotonic replay sequence and snapshot fallback. | Suspended clients converge without replaying mutations. | E5-T2 |
| REQ-PROJ-005 | Gul SQLite MAY own accounts/sessions, attachments, Workspace Entries, Direct Session presentation, credential references, navigation, client delivery, FileService state, observation checkpoints, and projection cache. | No authoritative Run, Turn, interaction, writer, policy, or recovery aggregate exists. | E1-T4 |
| REQ-PROJ-009 | The observation-checkpoint store MUST be the sole durable upstream-cursor location, keyed by provider, runtime object, and stream kind, and MUST distinguish last validated from last projection-committed cursor. | Direct Session records and projection cache contain no upstream cursor; crash tests never skip an uncommitted event. | E4-T1 |
| REQ-PROJ-011 | `minimal` MUST be the default upstream event projection; broader operational projection requires an accepted capability and explicit need. | Reasoning and provider-private fields remain absent under every projection; no Gul feature requires the operational projection for v0.1. | E4-T1 |
| REQ-PROJ-012 | Gul MUST maintain at most eight logical `WatchRunEvents` streams over one reusable channel and MUST expose each Run's observation mode. Admission priority is pending Interaction/recovery or active Turn, then user-visible Run, then recent activity, with stable Run-ID tie-breaking and 30-second ordinary demotion hysteresis. | Cap-saturation fixtures admit, preempt, demote, and promote deterministically; stream count never exceeds eight. | E4-T1 |
| REQ-PROJ-013 | Runs outside the live window MUST be polled through bounded unary snapshots and pending-Interaction reads with a maximum discovery delay of 10 seconds. | Every non-live Run is checked within 10 seconds; polling needs no mutation authority and cannot indefinitely hide an Interaction. | E4-T2 |
| REQ-PROJ-014 | Stream termination MUST be reason-specific. `RUN_TERMINAL` performs required final Run/timeline/artifact work and closes without endless reconnect; `SERVER_SHUTDOWN` marks provider connectivity unavailable/restarting and resumes live Runs from committed cursors; typed gRPC `SLOW_CONSUMER` refreshes/resumes only that Run; other transport failure produces stale/disconnected state. None alone marks the Run failed. | Independent terminal, shutdown, slow-consumer, transport, heartbeat, cursor, and snapshot fixtures produce the correct state without affecting unrelated streams or mutations. | E5-T2 |
| REQ-PROJ-015 | Each live subscription MUST track Run ID, last validated cursor, last committed projection cursor, stream generation, connection state, last heartbeat, last snapshot refresh, and reconnect attempts. | Lifecycle tests assert every field across connect, event, cancellation, reconnect, snapshot replacement, and demotion. | E4-T1 |
| REQ-PROJ-016 | Every upstream event MUST pass the accepted typed Protobuf `oneof` contract through generated decoding, projection-stamp and identity validation, exhaustive variants, Run/Direct Session binding, domain mapping, authorization-sensitive enrichment, and safe projection commit before Gul delivery allocation. | Malformed, mismatched, unknown, non-monotonic, and unbound event fixtures fail; no browser event is emitted before projection commit and no raw upstream message is forwarded. | E4-T1 |
| REQ-PROJ-017 | A bounded event consumer MUST coalesce projection notifications and isolate a slow Run or browser consumer from unary mutation RPCs. Upstream `SLOW_CONSUMER` is a typed `RESOURCE_EXHAUSTED` stream error, not a `RunEventStreamEnd` enum. | Queue saturation terminates/refreshes only the affected stream from its committed cursor and preserves other stream and mutation latency budgets. | E4-T1 |
| REQ-PROJ-018 | Every event variant, heartbeat, and stream-end form MUST implement the accepted Dolgorae aggregate semantics exactly. The provider's invalidation and required-refresh set is a mandatory minimum; Gul MAY add local presentation refreshes but MUST NOT omit an upstream-required Run, Writer, Interaction, or timeline refresh. A partial event MUST NOT enable mutation while another required projection is stale or stamp-incompatible. | Descriptor/client-policy-driven coverage fails on an unclassified or weakened variant; every Dolgorae matrix row is reproduced exactly and Gul-only FileService/profile effects are proven additive. | E4-T1 |
| REQ-PROJ-019 | Gul MUST retain the complete `ProjectionStamp` separately for Run, Writer, and Interaction caches plus `captured_head_cursor` for timeline, record event invalidation floors, and converge all aggregates before action enablement. A later stamp supersedes an earlier invalidation, equal complete stamps are compatible, and continuously advancing state keeps the action disabled. | Persistence, restart, race, and fault fixtures prove no action combines incompatible revisions; stale aggregate and timeline metadata survive long enough to force refresh and never become authority. | E5-T2 |
| REQ-DATA-002 | Database migrations MUST be ordered, transactional where possible, and tested from empty state and every retained version. | Migration-up, failure-recovery, and schema-drift tests pass. | E1-T4 |
| REQ-DATA-004 | Sensitive and cached content retention MUST be minimized and configurable. Provider replay material MUST be bounded, owner-only, excluded from ordinary SQLite/logging/browser surfaces, deleted immediately after terminal resolution, and retained unresolved for at most 72 hours in v0.1 with configuration permitted only to shorten that limit. `PurgeExpired` MUST run at startup and at least every six hours. Expiry MUST mark replay unavailable without coercing the operation to success or failure. | Startup and periodic-purge tests remove resolved and expired replay files, preserve the non-secret unresolved attempt as `OutcomeUnknown`, and prove that credentials, absolute carrier paths, protected input, SubmitTurn prompts/images, and hidden reasoning are absent. | E16-T15 |
| REQ-REC-002 | Browser reconnect MUST recover presentation and fresh provider projections without duplicate runtime operations. | Network interruption tests show no duplicate submit or resolution. | E5-T2 |
| REQ-REC-003 | macOS sleep/wake and temporary tailnet loss MUST not corrupt Gul-owned state. | Reconnection tests distinguish transient, stale, and terminal conditions. | E5-T2 |
| REQ-REC-005 | Gul MUST fail closed when provider compatibility, identity or credential binding is uncertain, or decision-critical policy/state facts are missing, malformed or unrecognized. Declared UNKNOWN/UNVERIFIED values permit only the bounded actions in REQ-WRITER-002 and REQ-SESSION-002. | Unsafe operations remain blocked until provider-authoritative recovery or external remediation succeeds. Request admission never invents verified policy or settled outcomes. | E5-T1 |
| REQ-REC-006 | Startup MUST probe provider compatibility, load authoritative snapshots, resume observation, and display blockers before enabling any runtime mutation. | Ordering tests prove no mutation becomes available before the startup gate completes successfully. | E5-T2 |
| REQ-REC-007 | An ambiguous mutation outcome MUST be presented as an unresolved outcome until an authoritative snapshot resolves it; Gul MUST NOT display success, failure, or writer release for an unresolved outcome. | Outcome-unknown, blocked-unknown, recovery-required, and unverified-background fixtures render a distinct unresolved state and block dependent mutations. Typed UNVERIFIED background alone does not block a fresh authorized root Close with explicit interrupt consent; it never proves closure or enables ordinary Submit, Acquire or Release. Independently authenticated, correctly scoped, original-close-correlated modern whole-session terminal settlement can resolve closure after teardown despite an unavailable census. It requires a Closed root, matching terminal intent/progress, no active Turn/cards or root/aggregate pending or unknown work, no recovery/action and no retained Writer. Legacy records cannot use this unavailable-census exception; they retain their supported verified-census closure path. ACTIVE, missing or unknown background, nonterminal aggregates and missing close identity still block completion. | E5-T1 |
| REQ-REC-008 | Absence of duplicate runtime mutation MUST be proven by fault injection across process exit, lost response, stale cursor, event gap, browser retry, and version drift, reconciling through each operation's accepted concurrency contract rather than blind replay. | Every injected failure yields exactly one upstream effect or a recorded unresolved outcome; idempotent operations reuse their key and tokenless operations are reconciled from an authoritative snapshot instead of retried. | E5-T3 |
| REQ-REC-009 | Gul MUST persist non-secret runtime-operation attempts before transmission, including normalized-request digest, replay availability, and an optional logical replay-material reference, show browser-visible pending or outcome-unknown state, and block conflicting mutations until provider evidence resolves them. | Restart and lost-response tests preserve the same operation identity and replay classification; final projection comes only from event, snapshot, timeline, exact provider replay, or reconciliation evidence. | E5-T3 |
| REQ-REC-010 | `RecoverRun` and `ReconcileRun` MUST consume the `RunProjection` in `RunMutationResponse` and perform explicit follow-up reads for Writer, Interaction, timeline, artifacts and Orchestrated Session state when required; root recovery follows the provider's aggregate-close semantics and MUST NOT be modeled as atomically returning all projections. | Recovery fixtures prove the immediate response updates only the Run and each other aggregate remains stale until its authoritative read succeeds. | E5-T1 |
| REQ-REC-011 | In the first release Gul MUST retain crash-safe canonical request material only for `StartRun` in an owner-only bounded replay store outside every Workspace. The attempt MUST reference it by logical key and retain the destination credential-store key and expected Controller ID. Continuation-specific material and exact replay belong to deferred E4-T4. No absolute carrier path or capability may be persisted. Material MUST be deleted after authoritative terminal resolution or the 72-hour maximum retention, with startup and at-least-six-hourly expiry purge. On expiry Gul MUST mark replay unavailable, preserve the non-secret attempt as `OutcomeUnknown`, use only documented secondary reconciliation, and MUST NOT mint a replacement key or silently repeat the mutation. `SubmitTurn` MAY replay only while its exact request remains in process memory; after restart it MUST reconcile without prompt/image replay and preserve `OutcomeUnknown` when acceptance cannot be proved. `ResolveInteraction` protected bytes and tokenless mutations MUST never be automatically replayed. | Crash, restart, retention, canary, role-reference, and lost-response tests prove exact allocation replay, exact StartRun carrier reconstruction, absence of path/capability/prompt/image/secret persistence in replay material, no duplicate mutation, and fail-closed unresolved behavior when replay material is unavailable or expired. | E5-T3 |

### 5.8 Output, files, and responsive UI

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-OUT-001 | The UI MUST show execution progress based on provider projection. | Spinner never claims locally inferred execution. | E7-T2 |
| REQ-OUT-002 | Gul MUST deliver and safely cache final assistant responses from provider projections. | A completed response renders after refresh without becoming authoritative local runtime state. | E7-T2 |
| REQ-OUT-003 | Reasoning, thinking, hidden chain-of-thought, and reasoning summaries MUST NOT be delivered, persisted, or logged. | Provider fixtures and Gul allowlists reject these fields. | E16-T15 |
| REQ-OUT-004 | Normal conversation MUST omit command streams and raw diffs except fields needed for an interaction. | File review remains available only through FileService. | E7-T2 |
| REQ-OUT-005 | Errors MUST be bounded, redacted, and free of unrestricted paths or runtime secrets. | Security fixtures pass. | E16-T15 |
| REQ-OUT-006 | Prompt input MUST be Korean IME-safe. | E7-T3 browser fixtures pass Korean composition tests at macOS, iPad, and iPhone layout sizes; E16-T16 verifies native composition on actual supported devices. | E7-T3 |
| REQ-OUT-007 | Browser-visible prompts and final responses MUST appear in chronological provider order. | Snapshot/reconnect tests preserve order without duplication. | E7-T2 |
| REQ-OUT-008 | ArtifactCapability MUST be a required v0.1 capability for oversized final responses, large approval diffs, Controller-only review material, and replay. | Missing capability is a compatibility blocker rather than a truncated-success presentation. | E4-T5 |
| REQ-OUT-009 | Artifact reads MUST use unary chunks bounded by both the provider maximum and Gul's preferred 256 KiB size, enforce `min(provider maximum artifact size, Gul's 64 MiB cap)`, and validate metadata, authorization, exact byte length, and SHA-256. The 256 KiB inline threshold is Gul browser presentation policy, not a provider wire limit; a larger provider-inline response MAY be converted to a bounded presentation object. | Provider/Gul bound combinations, 300 KiB inline input, truncation, digest mismatch, oversize, cancellation, stale reference, and authorization fixtures produce the specified behavior. | E4-T5 |
| REQ-OUT-010 | Artifact content MUST use safe Markdown rendering where applicable and MUST never be executed or treated as a local path merely because its reference resembles one. | Script, external-resource, path-shaped-ID, and active-content fixtures remain inert. | E4-T5 |
| REQ-FILE-001 | FileService MUST browse independently of any LLM Turn. | Browse operations emit no runtime mutation. | E6-T1 |
| REQ-FILE-002 | File APIs MUST accept only Workspace Entry ID and normalized relative path. | Absolute and traversal paths are rejected. | E6-T1 |
| REQ-FILE-003 | Every access MUST resolve symlinks safely and prove containment beneath the verified root. | Symlink escape, nested symlink, replacement-race, and missing-target tests pass. | E6-T1 |
| REQ-FILE-004 | Directory listing MUST be lazy and bounded. | Large-tree tests remain responsive. | E6-T2 |
| REQ-FILE-005 | Text and source files MUST render read-only with syntax highlighting where identifiable. A provider path containing non-UTF8 bytes MUST produce the typed domain code `ERROR_CODE_UNSUPPORTED_PATH_ENCODING` without lossy conversion, manipulable browser path, or raw-byte logging. | UTF-8 renders; binary and unsupported encodings use a controlled fallback; invalid-byte path fixtures expose no replacement-character alias. | E6-T2 |
| REQ-FILE-006 | Large text MUST be bounded or paged with truncation indicated. | Byte/line limits prevent server or browser exhaustion. | E6-T2 |
| REQ-FILE-007 | Supported raster images MUST render only after MIME and size validation. | PNG, JPEG, WebP, and GIF fixtures pass. | E6-T2 |
| REQ-FILE-008 | SVG MUST NOT execute active content in the application origin. | ADR-0018 selects escaped source-only rendering; script, external resources, and active links remain inert. | E6-T2 |
| REQ-FILE-009 | File changes MUST be reflected without a full application reload. | Explicit refresh invalidates affected nodes and previews and satisfies this requirement on its own; the REQ-FILE-016 watcher is the Recommended-tier enhancement over it. | E6-T3 |
| REQ-FILE-010 | File preview MUST remain read-only. | No save, rename, delete, upload, or drag-and-drop mutation exists. | E6-T3 |
| REQ-FILE-011 | FileService MUST expose Git status per file and accessible aggregate status for ancestors. | `MODIFIED`, `ADDED`, `UNTRACKED`, `DELETED`, `RENAMED`, `CONFLICTED`, and `CLEAN`, including combined staged/unstaged state, use color plus a non-color indicator; provider-private paths contribute neither direct nor aggregate status. | E6-T3 |
| REQ-FILE-012 | Markdown MUST support a safe rendered view with contained workspace-relative raster images from the selected fixed revision. | Raw HTML and automatic external loads are blocked; image paths pass all FileService and private-root guards. | E6-T2 |
| REQ-FILE-013 | Changed text, Markdown, and supported raster images MUST support fixed `HEAD` versus Working comparison. | Desktop uses side-by-side and small screens use an explicit revision switch; added, deleted, renamed, and missing-asset cases are represented without fabrication. | E6-T3 |
| REQ-FILE-014 | Browsing MUST remain usable when Git comparison is unavailable. | Non-Git, unborn `HEAD`, and unavailable Git return typed degradation without breaking current preview. | E6-T3 |
| REQ-FILE-015 | `.dolgorae` MUST appear only as one non-expandable provider-managed denied node; denial MUST be evaluated on the fully resolved real path after symlink resolution and before any read, listing, status, or provider hand-off. | Descendants and symlink or nested-symlink aliases resolving into them are unavailable to listing, preview, Markdown assets, Submit images, Git status/diff, and all ancestor aggregates. | E2-T3 |
| REQ-FILE-016 | File invalidation MUST use a bounded host filesystem watcher scoped to the verified canonical root and MUST NOT depend on any upstream event projection. | The watcher is bounded in queue depth, coalescing interval, and watched-node count; `.dolgorae/**` events are discarded at the resolved path; FileService invalidation works while the provider is unavailable. | E6-T3 |
| REQ-UI-001 | Desktop and wide-tablet layout MUST use workspace/activity, conversation, and file panes. | Responsive layout tests pass. | E7-T1 |
| REQ-UI-002 | Small screens MUST use Sessions, Chat, and Files top-level navigation. | iPhone tests preserve context. | E7-T1 |
| REQ-UI-003 | Navigation MUST display provider connectivity, activity, writer, policy, assurance, and interaction state without implying local authority. | State combinations remain unambiguous. | E7-T2 |
| REQ-UI-004 | The file pane MUST switch between explorer and preview while retaining navigation context. | Back navigation restores directory and selection. | E7-T1 |
| REQ-UI-006 | Interaction cards MUST take visual priority over passive progress. | Required action is reachable without hidden scrolling on supported mobile layouts. | E7-T2 |
| REQ-UI-007 | The PWA MUST preserve safe presentation navigation across ordinary refresh. | The installed PWA preserves E7-T1's navigation state; runtime state is revalidated and stale projection is never promoted. | E8-T3 |
| REQ-UI-008 | Primary flows MUST be keyboard accessible and use semantic controls. | Automated and manual accessibility checks pass. | E7-T3 |
| REQ-UI-009 | Typed blockers including unprovisioned workspace, missing profile, lost Controller, denied provider root, and incompatible provider MUST be presented distinctly. | Every blocker has a safe explanation and allowed next action. | E7-T2 |
| REQ-UI-010 | Blockers requiring action outside Gul, including provider-side migration, an unavailable or unverifiable provider server, and Controller reset, MUST be a distinct operator-action-required class naming the external procedure, and unresolved-outcome states MUST be visually distinct from ordinary errors. | Fixtures for each condition present no in-product retry, name the documented external step, and never render as a transient failure. | E7-T2 |

### 5.9 APIs, diagnostics, quality, and release

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-API-001 | Application services MUST be declared in Protobuf and implemented with ConnectRPC. | Auth, Runtime, WorkspacePresentation, DirectSession, ArtifactPresentation, InteractionPresentation, WriterAction, File, ClientEvent, and Diagnostics clients are generated and versioned. E1-T3 proves the declarations and transport contracts; E14 verifies first-release service wiring across completed features with fake-provider diagnostics, while E16-T15 owns actual-provider diagnostic/security qualification. | E14-T1 |
| REQ-API-002 | Retryable state-changing operations MUST use unary RPCs with typed provider-aware concurrency semantics. | Browser retry fault tests prove no duplicate provider effect using the E1-T3 contract and completed attempt/replay implementation. E2 adds released-provider proof with permitted native fakes; E16 retains live and broader fault qualification. | E5-T3 |
| REQ-API-003 | Client updates MUST use server-streaming RPCs with a Gul delivery sequence distinct from upstream cursors. | Replay and snapshot fallback converge in order. | E4-T1 |
| REQ-API-004 | Unknown, expired, stale, unauthorized, conflict, unavailable, and recovery-required conditions MUST have stable Gul error codes. | Clients never parse human text or raw provider errors. | E1-T3 |
| REQ-API-005 | Public APIs MUST NOT expose raw provider envelopes, capability material, unrestricted absolute paths, unvalidated or unauthorized artifact content, or arbitrary Git revisions. | Contract scans and negative serialization tests pass. | E1-T3 |
| REQ-API-006 | Every provider outcome MUST map to a stable Gul error code plus a closed provider action class; an unmapped provider error code or required-action enum MUST fail closed as a typed blocker rather than a generic failure. | The mapping is generated from the accepted upstream error/action contract, coverage fixtures fail on an unmapped value, and clients never parse provider message or action text. | E1-T3 |
| REQ-API-007 | The public domain error set MUST distinguish `TransportUnavailable`, `DeadlineExceeded`, `ProtocolIncompatible`, `ControllerMismatch`, `ControllerCarrierInvalid`, `WriteContinuationControllerInvalid`, `WriterConflict`, `ThreadlessRequiresWriteTurn`, `InteractionStale`, `InteractionAlreadyResolved`, `RecoveryRequired`, `OutcomeUnknown`, `SlowConsumer`, `ArtifactUnavailable`, `UnsupportedPathEncoding`, `RunStateConflict`, `RpcServerAlreadyRunning`, `OperatorActionRequired`, `InvalidPageToken`, and `PageTokenExpired`. | Generated ConnectRPC contracts and mapping tests cover every value and expose no human-message or action-string parsing. | E1-T3 |
| REQ-API-008 | Browser contracts MUST expose neither Dolgorae socket/carrier paths nor private worker IDs, raw Controller credentials, App Server transport details, raw upstream events, or generated upstream messages. | Descriptor inspection and negative serialization fixtures prove absence. | E1-T3 |
| REQ-OBS-001 | Structured logs MUST use Gul/provider/runtime-reference/correlation fields and exclude secrets and hidden content. | Canary-secret and bounded-output tests pass. | E16-T15 |
| REQ-OBS-002 | Diagnostic output MUST be bounded and redacted. | Oversized provider output, secret canaries, prompts, and local sensitive paths remain absent. | E16-T15 |
| REQ-OBS-003 | The user MUST be able to view a diagnostic summary reporting Gul/toolchain/database/Tailscale/provider version, compatibility, capabilities, reachability, checkpoint state, safe errors, and Controller binding health. | No App Server process ownership, capability material, or Operator-gated diagnostic operation is present. | E16-T15 |
| REQ-QA-001 | Core presentation, path, projection, cursor, and adapter behavior MUST have deterministic unit tests. | Tests require no real LLM. | E16-T14 |
| REQ-QA-003 | Browser E2E MUST cover auth, inspection, Direct Session, read/write submit, final response, interaction, writer actions, unsupported-continuation rejection, reconnect, and files. | The first-release flow matrix passes; actual successor creation remains Deferred with E4-T4. | E16-T16 |
| REQ-QA-004 | Manual checks MUST cover Wails, macOS browser, iPhone Safari/PWA, and iPad Safari/PWA. | Results and suspension limitations are recorded. | E16-T16 |
| REQ-QA-005 | Release docs MUST cover installation, Dolgorae compatibility, Tailscale Serve, backup, fail-closed Controller loss, external terminal reset followed by verified adoption, and the prohibition on hard links into `.dolgorae`. | Clean-host and credential-loss documentation dry runs succeed without claiming in-product reset and deployment guidance covers the hard-link residual. | E16-T16 |
| REQ-QA-006 | Release qualification MUST require every non-Deferred, non-Retired Task in Roadmap §8 `Release scope:` and its parent Epic to be `Completed`. For requirements owned within that scope, every Release-tier row MUST have an explicit promotion with evidence and every Recommended-tier row MUST have a promotion or an explicit accepted-incomplete decision. | E16-T16 owns the original guard criteria. Readiness fixtures require in-scope completion and dispositions while later Epics can remain Planned. Structural checks cover the full DAG and ledgers. Final release qualification follows the applicable release gates and authorization. | E16-T16 |
| REQ-QA-007 | Dolgorae integration MUST have a fake public gRPC server plus opt-in smoke tests against an accepted compatible executable, and a separate exact-schema Machine CLI conformance harness. | Private interfaces are never used; production DI contains no CLI fallback; live smoke tests remain blocked until E2-T0 completes. | E16-T14 |
| REQ-QA-008 | Provider conformance MUST map every port/API operation, required identifier, enum, error/action detail, projection, event form, and carrier schema to the accepted public contract. | Checked inventories and positive/negative fixtures cover every mapping and are regenerated from the accepted descriptor/schema digests. | E16-T14 |
| REQ-QA-009 | Security tests MUST cover `.dolgorae/**` across every surface, Controller-capability and protected-interaction-input canaries across process/browser/storage paths, and Controller-loss recovery without Operator possession. | All escape and recovery drills fail closed. | E16-T15 |
| REQ-QA-010 | Integration qualification MUST cover the canonical first-release local-gRPC matrix, including local credential ownership/schema, Workspace bootstrap, socket ownership, typed projection blocking, protected-input recovery, event schema modes, error additions, whole-session closure, complete Prompt History, aggregate/result reads, and no CLI fallback. Historical continuation cases remain traceable to deferred E4-T4 and are excluded from first-release acceptance. | Every applicable scenario is individually traceable to an automated or explicitly manual owner and recorded evidence; deferred cases are named rather than silently treated as passed. | E16-T14 |

### 5.10 Accepted prompt and session requirements

Browser API contracts are explicit Gul-owned types. E1-T3 owns declaration and
schema-level fixtures; E3-T3 implements execution-state reads, E4-T5 implements
history/result reads, E4-T3 provides the action evaluator, and E5-T1 owns the
safe close coordinator. A declared route may remain explicitly unavailable until
its owner and predecessors complete. It must never use placeholder mutation
success. Pre-release acceptance is fake-scoped; E2/E16 own real-provider proof.

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-CONSUMER-001 | Pin TASK-053's immutable producer contract before new contract-based implementation, including exact wire, credential-schema digest, 27 required methods, error and close-outcome mappings, client/mutation policies, bounds, field-sourceability fixtures and independent typed-state inputs. | Regenerated consumer artifacts reproduce the new lock and required fixtures; old E0 evidence is not new pinning or implementation acceptance. | E12-T1 |
| REQ-CONSUMER-002 | Pre-release implementation MUST use explicit stateful contract-derived fakes and MUST never enable a fake as production failure fallback. | Deterministic scenario drivers prove the 27-method provider behavior, failure/recovery boundaries and explicit injection over frozen ports without depending on future Gul features. REQ-CONSUMER-004 owns assembled application acceptance. | E13-T1 |
| REQ-CONSUMER-003 | Actual adapter qualification MUST use the exact released Dolgorae v0.1.3 artifact and matching consumer lock. | E2-T0 records released build identity, hashes, capabilities, and real gateway evidence; no unreleased substitution. | E2-T0 |
| REQ-CONSUMER-004 | Before released-provider integration, the actual Gul core/browser MUST pass the assembled first-release scenarios against the explicit stateful fake, with real Gul account/session protection and no production fake fallback. | Authentication, workspace/session flows, history/originals, approvals, results, close, files and restart/reconnect pass together. Remaining real-provider, credential, UDS and deployment evidence is listed for E2/E16, not inferred passed. | E14-T1 |
| REQ-PROMPT-001 | Each session MUST expose a separate user-only Prompt History section from accepted Primary timeline items. | UI displays ordered original previews, ordinal, provider time, expandable full original, and linked Turn/chat; AI/internal Specialist prompts are excluded. | E7-T2 |
| REQ-PROMPT-002 | Original accepted prompt history MUST survive pagination, browser/Gul/provider restart and session closure. | Complete timeline and long-input artifact fixtures reconstruct exact Unicode/line endings without text-based deduplication. | E4-T5 |
| REQ-PROMPT-003 | Distinct accepted submissions with identical text MUST remain distinct; exact replay/reconnect MUST not duplicate one submission. | Identity/cursor tests, multi-client races, failed/interrupted Turn history retention, and append-during-pagination tests pass. | E4-T5 |
| REQ-PROMPT-004 | Fresh ordinary prompts during an active Turn MUST remain drafts or receive a typed pre-acceptance rejection, with no queue/steering/auto-send/auto-interrupt. | Explicit send only after terminal evidence and fresh eligibility; exact accepted replay and current Interaction answers remain distinct. | E4-T3 |
| REQ-PROMPT-005 | Pending/rejected/unknown attempts MUST be distinct from accepted history; history is never automatic replay authority. | Loss and crash tests do not infer non-acceptance from one missing page or match an attempt by prompt text alone. | E5-T3 |
| REQ-SESSION-001 | Creation MUST use an interactive-client carrier with explicit orchestration_launch and named Policy, plus parentless direct_interactive StartRun and explicit settings. | Missing/invalid launch intent never silently falls back to an unrelated low-level Run. | E2-T3 |
| REQ-SESSION-002 | Session Close MUST coordinate whole-aggregate closure through root CloseRun using the completed E4-T3 evaluator, explicit interrupt confirmation and E3-T3 aggregate reads. Typed UNVERIFIED background requires interrupt consent rather than blanket refusal; unknown owned-task or mutation outcomes and required recovery remain blocking. Map SESSION_CLOSE_IN_PROGRESS to pending, correlate retained provider operation identity through Gul-owned references, and never retry an ambiguous tokenless close automatically. | Fake-backed pending/closing/confirmed/unknown/recovery cases preserve all owned-effect distinctions, history and unrelated execution without child calls. E3-T3 builds passive session/read models only; E5-T1 enables the complete safe coordinator. E7-T2 integrates UI and E2/E16 supply actual-provider proof. | E5-T1 |
| REQ-SESSION-003 | GetOrchestratedSession MUST be the authority for aggregate status/revision/policy/counts/recovery, not reconstructed Run links. | Wrong Controller and non-session roots fail; absent/stale evidence never becomes a fabricated empty or completed session. | E3-T3 |
| REQ-SESSION-004 | Specialist results MUST be discovered through ListOrchestratedSessionResults before metadata/chunk reads under its explicit Primary owner. | Stable bounded pages survive restart and close; no private ID injection, child credential, model-text parsing, or fabricated Primary response. | E4-T5 |
| REQ-API-009 | DirectSessionService MUST declare typed ListPromptHistory and GetPromptHistoryItem operations over Gul session/item IDs, bounded pages and Gul-owned opaque tokens. Preserve accepted-input identity/order and lossless full content or a validated ArtifactPresentation reference. | Contract fixtures define empty-but-continuable pages, snapshot scope, explicit expiration, duplicate/new-same-text inputs, ordinal coverage, long input and authorization. E4-T5 implements reads and E7-T2 presents them. | E1-T3 |
| REQ-API-010 | DirectSessionService MUST declare GetExecutionState and a typed CloseRuntime outcome boundary, with Gul-owned state/operation references, freshness and distinct pending/confirmed/unknown/recovery classifications. | Browser types contain no raw provider projection/cursor/operation ID. Contract fixtures preserve producer close semantics, include stable typed rejection code/action for REJECTED, and reject optimistic closure or pre-auth state disclosure; E3-T3 implements reads and E5-T1 coordinates closure. | E1-T3 |
| REQ-API-011 | DirectSessionService MUST declare ListSpecialistResults with bounded snapshot-scoped Gul pagination, result/view IDs and validated ArtifactPresentation references. | Foreign-session/query tokens and raw provider cursor injection fail. Collected results remain discoverable; source-unavailable is distinct from an empty page. E4-T5 implements the read path. | E1-T3 |

### 5.11 Cockpit and Dolgorae context

Gul remains LLM-free and uses one login across the cockpit. It acts as the
remote boundary for registered tools under the [Aquarium interface set](aquarium-interfaces/README.md).
Tools retain operation and data authority. Gul keeps tool snapshots in memory
and uses typed refs for cross-tool links. A missing tool affects its own
area. D32 preserves the built-in Dolgorae v2 path. D33 restricts administration
to tool-performed actions requested by a confirmed, stepped-up Mac-local user.

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-COCKPIT-002 | Register one instance per tool from the Mac desktop shell. Settings MUST show health and compatibility, the identity pin, Workspace scope and remote-exposure setting. | Mac-local registration selects a socket, root, or binary and the CLI declaration when applicable. Remote registration is refused. A missing, stopped or incompatible tool leaves other areas usable. Dolgorae retains D32 executable discovery. | E18-T2 |
| REQ-COCKPIT-003 | Parse the declared versioned describe, manifest and handshake contracts, with digest pins, native-envelope mappings and static per-code errors. | Unknown schemas and routing-policy fields fail closed at tool or target scope. Additive data fields are tolerated. Remote responses exclude native error message, details and recovery text. | E18-T3 |
| REQ-COCKPIT-004 | Use a verified same-user service transport with endpoint-scoped credentials, session-independent tool health, bounded streams and backpressure. Preserve the shipped Dolgorae v2 client behavior under D32. | Check peer UID and any declared credential fallback. Exercise resource-scoped streams, polling and wait modes. A failed transport cannot downgrade a write. Gul never terminates the Dolgorae daemon or manages another tool's processes. | E18-T4 |
| REQ-COCKPIT-005 | Run public CLI JSON reads with fixed argv, a scrubbed environment and the registered target. Bound time, concurrency and output. | No shell or private file reads. Observe the minimum three-second termination grace, single-flight reads with effect, retry only for retryable codes, and retain the prior complete snapshot on unpaged output overflow. | E18-T5 |
| REQ-COCKPIT-006 | Use the existing Gul account for step-up and device audit. Step-up is valid for five minutes and MUST use a clock injectable by tests (D47). Issue principal refs and the principal-ended signal without forwarding Gul secrets. | Refuse missing step-up and a grant at exact expiry. Accept a grant just before expiry. Verify per-device audit and principal-ended invalidation and cleanup. | E18-T6 |
| REQ-COCKPIT-007 | Route same-origin operations within the manifest allowlist and interface §10 ceiling, using verified ingress, client context and operation policy. Before dispatching a Dolgorae `protected` interaction answer from `remote`, the Gul server MUST verify valid step-up (D48). Mac-local answers follow existing policy. | The server refuses missing or expired step-up before dispatch. Verify declared classes, preconditions, idempotency, protected header and redirect handling, and confirmed stepped-up Mac-local `admin_config` forwarding. | E18-T7 |
| REQ-COCKPIT-008 | Merge tool events into one browser stream. Before serializing snapshots, live events or replay, filter by verified origin, remote-exposure toggle and the subscriber's access to each handle. Strip private handles or block the payload before serialization (R2-09). | Verify each filter and private-handle exclusion on all three delivery paths. Forward per-tool resync, invalidate that tool's snapshot, gate polling by view visibility and allow only one in-flight wait per declared stream. | E18-T8 |
| REQ-COCKPIT-009 | Derive project and worktree refs for registered Workspaces under interface §7.3 and validate the shared ref grammar. | Linked worktree, case-alias, symlink and ref-bound cases produce the canonical refs without exposing filesystem paths as refs. Supply valid commit and Task anchors for session creation when available. | E18-T9 |
| REQ-COCKPIT-010 | Deliver the Korean cockpit shell with typed navigation and explicit unavailable, incompatible, busy and empty states. | The assembled shell exercises the platform on fake service and CLI tools, with untrusted text rendered inert and the existing Dolgorae flows covered. | E18-T10 |
| REQ-COCKPIT-011 | Keep initial setup, Workspace browsing and registration, Workspace files and changes, and other registered tools usable when Dolgorae is disabled, stopped, or absent (D50). The Mac desktop shell MUST apply `dolgorae_enabled` and `dolgorae_auto_start` live. Both default to true for existing installations. | Complete setup with a visible Workspace or an enabled non-Dolgorae tool, subject to the restart check. Register and revalidate a Workspace locally while Dolgorae is stopped. Disabled mode skips discovery, spawn, polling and Settings provider I/O, returns `DISABLED` health and empty profiles, and blocks new session RPCs. Manual mode connects to a verified running daemon. An external daemon survives disablement. Open remote browsers refresh Settings on health, resync and reconnection, and disabled Workspace views make zero session requests. E21-T5 owns the Haeryong Library checks in INIT-02 scenario 12. | E20-T0 |
| REQ-COCKPIT-012 | Haeryong MUST use the pinned K2 Unix socket service profile. Verify the physical path, peer UID, instance, schema, manifest and socket generation. Retire the persisted D18 pairing field during Store.Open and retain the registration. | Check both immutable digests, the 202 operations and all 40 errors. Swap the listener after discovery and observe zero stale business requests and zero stale Last-Event-ID headers. Check the legacy TCP and credential canaries and I7 incompatibility. | E21-T1 |
| REQ-COCKPIT-013 | The verified Mac desktop MUST control remote Haeryong provider spending by revision CAS. The default is false. Enabling the switch requires explicit Invoke, producer capability, remote exposure and independent D16 operation policy before dispatch. | Exercise all five provider-cost rows with live off/on/off policy injection. Reject explicit remote true and false updates. | E21-T1 |
| REQ-COCKPIT-014 | Haeryong remote reads MUST use reviewed §11 DTOs (`DraftView` including `title` and `default_page`, draft files/history, jobs/outcomes), logical paths and a content-free shared event stream. Only `library-file` and `get-drafts-id-file` (D55, forced `Content-Disposition: attachment` + `X-Content-Type-Options: nosniff`) may stream bytes remotely; renderer bytes flow exclusively through Gul's single-gateway opaque-sandbox proxy (`/r/{token}/...`, `/rd/{token}/...`, `/__haeryong/loader.js`) under strict header allowlists and zero redirect following. `PATCH /api/v1/drafts/{id}`, uploads, imports, configuration, session revocation, and principal-bound Context proof require Mac-local authority; `render-delivery/principal-end` omits `Aquarium-Origin: remote`. External session termination MUST clean up the original render principal through K10. | Check §11 field filtering, attachment-only `get-drafts-id-file`, remote Draft read/preview/publish/reject vs Mac-local `403`, single-gateway proxy header allowlist & redirect blocking, `principal-end` transport, and `LibraryViewerChannel` v3 (`origin === "null"`, `session_proof`, 5-case lease recovery) against pinned K10 contracts and real `WKWebView` Branch B + isolated K10 binary. | E34-T4 |
| REQ-COCKPIT-015 | **Superseded** (D53 consumable verification retirement notice; actual deletion of `vendor/haeryong-k2/` and `check-haeryong-consumable*` runs in `E34-T5`): while `E34-T4` retains `vendor/haeryong-k2/` transiently until `E34-T5` delivers Gul-native Haeryong screens, runtime rendering and contract pins no longer depend on K2 consumable multi-origin delivery, and consumable verification retires upon `E34-T5` cutover. | Transitional bundle check remains valid until `E34-T5` removes `vendor/haeryong-k2/` and replaces consumable tests with retirement guards. | E34-T4 |
| REQ-COCKPIT-016 | Console operations MUST match the verified K2 manifest and Gul's closed D16 operation table. Session-bound identity and a shared broker stream govern all mounted screens and panels. | Check both passive flag values on admitted GETs, rejection before dispatch, identity projection, strict result envelopes, and cursor replay after both resync and ordinary invalidation fail a pending job refresh. | E21-T2 |
| REQ-COCKPIT-017 | Gul MUST render inline Notes as plain text, preserve protected Notes, and carry Search terms in authenticated POST bodies. R3-09 applies to console responses and navigation. | Save and reopen literal HTML and Markdown. Refuse protected PATCH before mutation and preserve the atomic producer CAS on accepted edits. Restart Search once on cursor mismatch. Exercise encoded privacy inputs in responses, history, storage and SSE. | E21-T2 |
| REQ-COCKPIT-018 | Gul MUST save a validated logical reading location only on explicit save or after a validated change in an already user-opened native viewer. The dedicated listener admits only the two console reading-position operations. | Resume a saved location without an automatic position PUT. Compare the workspace grant on viewer entry and logical return. Reject mismatched workspace, unsupported loopback calls and all 20 combinations of provider operation, ingress and toggle state before business dispatch. | E21-T2 |
| REQ-CONTEXT-001 | Under D13, send up to 16 refs of at most 256 bytes in the Dolgorae creation JSON body. Keep explicit refs first and add live Git and optional repository-scoped Task/Epic anchors. Require advertised support for explicit refs, explicit anchors and filters. Preserve ordinary creation when correlation is unavailable. | Created and read-back refs follow I5 bounds and order. The Sessions tree combines authorized Workspace and exact ref filters. Inbox and badges use the unfiltered list. Reject private or credential-bearing input and omit those refs from browser responses. Both filters select the correct sessions. Refs to other Dolgorae instances remain unresolved. Render returned refs as inert text. | E19-T1 |
| REQ-CONTEXT-002 | Verify INIT-01 against the delivered Dolgorae EPIC-036 build pinned by commit and binary digest. Observe Dolgorae's `AQUARIUM_CONTEXT` in the provider process environment under D13. | E19-T2 passed INIT-01 scenario 11 in Go and through the dashboard. Both observed the session and root-session refs and the bounded explicit refs in stored order in the same provider process environment. The campaign preserved baseline Dolgorae flows and recorded the pin and scenario results. [Promoted evidence](../evidence/aquarium/E19-T2/external-handoff/c4752d5b85675c5732dfdb5b2a173a47c3e31e6f3ee1e02721d102a04b810cc2/manifest.json) | E19-T2 |

E21-T4 extends REQ-COCKPIT-006 and REQ-COCKPIT-007 with step-up at the
handoff for a single consumed, principal-bound Library confirmation.
REQ-COCKPIT-013 keeps provider-cost operations outside the panel allowlist.
REQ-COCKPIT-014 covers the panel's three-field public errors, Desktop-only
settings and outcome, descriptor-only intake, and exclusive save after byte
and validator checks. Acceptance uses the [Library panel checks](../TESTING.md#e21-t4-library-panels).

### 5.12 Podway observations

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-PODWAY-001 | Observe Podway through public CLI JSON using the exact pre-PANEL v0.2.19 mapping or the verified PANEL profile in REQ-PODWAY-005. Consume the retained graph and the single cursor with one active attempt and at most one selected group execution. | Require the admitted manifest digest to match the saved pin and bind Gul's twelve generation-2 reads. Enforce Rev 1.5.0 read policy and schema intersection before dispatch. Run target-less reads from `/` after Workspace admission. Bind DAG pages to one session revision and query, verify Unicode scalar offsets and the projection digest, and restart once on a stale token. Keep the last complete snapshot on failure. Use the admitted static error table and exact-schema projections for eleven remote reads. Keep item values Mac-local and remove mutation guidance from browser output. The live overlay belongs to E22-T3. | E22-T1 |
| REQ-PODWAY-002 | Preserve observation identity, change markers and freshness per worktree. Keep workflow execution identity distinct from Gul and Dolgorae session identities. | List and select authorized linked checkouts by opaque Git ref. Recheck directory identity and Git membership before each CLI spawn, and isolate target health by Workspace and directory identity. Marker-driven reads obey the per-row cadence and process caps. Reconnect replays changed rows and supplies cached baselines for other selected rows. Duplicate markers and stale recovery preserve counts and freshness. Empty, missing, incompatible and stale observations stay distinct from zero and completed states. | E22-T2 |
| REQ-PODWAY-003 | Display the graph and live overlay as observations under invariant 49. Gul UI, backend, and API MUST prohibit FSM edits, jumping, skipping, force-completing, rerunning nodes, and resetting counts. Users may request changes only through ordinary prompts judged by the executing LLM under Podway rules. | Guidance is inert in the UI. Prompt requests and model consent do not move the cursor or change counts. Only fresh observed Podway state updates the graph. | E22-T3 |
| REQ-PODWAY-004 | Keep chat, history, approval and close usable without Podway and verify the absence of a Podway mutation surface. | Exercise Workflows on the pinned Podway v0.2.19 binary, including per-worktree health, live observations, retained history and Mac-local item values. For each Podway failure mode (unregistered, missing binary, digest mismatch and worktree writer mismatch), verify Dolgorae create, draft and submit, approval, close and closed history, plus Library bootstrap and Workspace listing. Verify Workflows inventory, Invoke, Watch, Focus and live updates both with Dolgorae disabled and with its socket absent while enabled. Guard the HTTP routes, router operations, CLI commands and flags, and frontend calls and guidance fields. See [E22-T4 Podway qualification](../TESTING.md#e22-t4-podway-qualification). | E22-T4 |
| REQ-PODWAY-005 | Admit PANEL through identity and the published read profile (R5-06). Bind the twelve Gul reads by exact route and command, generation, schema and target. Classify errors from the verified static table (R5-01). | Probe from `/` with fixed argv, one environment and one deadline. Require identity, profile and saved manifest pin parity. Use the interim read set and error table only for the exact pre-PANEL v0.2.19 identity and pin. Missing or malformed policy blocks reads. PANEL error mapping requires the subprocess exit, body exit and static exit to agree. Test with both isolated binaries and malformed profiles. | E23-T1 |
| REQ-PODWAY-006 | Let an authenticated Mac desktop operator adopt a verified observed Podway manifest digest (DF-057). | Expose the candidate only when the manifest pin is the sole incompatibility. Show both digests, require explicit confirmation, and save only the pin value through the revision-checked registry write. Recheck tool health after saving. A Store writer mismatch remains a worktree-level state. | E23-T1 |
| REQ-PODWAY-007 | Page PANEL retained sessions with the v3 archive keyset while preserving the interim v2 window (R2-22). | Validate v3 framing at the effective page size, display the producer's total, and issue an opaque Gul cursor scoped to principal, ingress, Workspace, physical checkout and pin. Keep native page tokens on the host. Exercise two retained sessions in one worktree, foreign cursor rejection, end of traversal and recovery from page errors. Show the existing cap notices only for the v2 window. See [E23-T1 PANEL integration](../TESTING.md#e23-t1-panel-integration). | E23-T1 |

### 5.13 Gaori observations

E23-T2 reconciles these requirements with the delivered OBSRV-006 contract.

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-GAORI-001 | Observe Checks through the OBSRV-006 I4 CLI under Interface Set Rev 1.5.0. | Probe with `version --json` from `/`. Require the five public Checks reads and internal `config check` by exact command and schema within `PinSchemaRange`, with `remote: true` and `target: "repo"` or omission. Send the verified physical checkout via `--repo`. Classify errors by the published code and table, with retry disabled on a retryability mismatch. The pinned v0.2.0 handshake has nine reads and fourteen errors. Verify that v0.1.21 and v0.1.20 fail registration and that Workflows, Library, Dolgorae and Workspaces remain usable. | E22-T5 |
| REQ-GAORI-002 | Preserve per-worktree run identity, observed liveness and pagination. | Check Git membership and directory identity before each read. Each Watch poll uses `runs list --scope all --include-running --limit 50` and compares the revision of that page. Duplicate markers retain the snapshot and Gul's `observed_at`. When the page has zero runs and zero skipped runs, Watch and unfiltered first-page Invoke check configuration internally. Only `config_not_found` yields `empty`. Invalid config yields an empty `current` Watch baseline and an operator-repair error on Invoke. Pass through `page.next_cursor` and restart at page one on `cursor_invalid` using the same filters. Keep valid native IDs usable beyond the I5 bound. A commit join requires a full nonzero producer `git_revision` and boolean `git_dirty`. | E22-T5 |
| REQ-GAORI-003 | Bind explicit excerpt reads to the selected attempt and expose only the approved DTO. | Pass the expected `--attempt-id` to both producer reads and check the checkout, native ID, attempt and failure. Verify that the selected detail digest, the verified excerpt digest and SHA-256 of the decoded bytes agree. Legacy evidence yields `legacy_unverified` without content. A changed attempt or excerpt evidence yields an HTTP 409 refresh. Omit `failure.file`, host paths and artifact locators from both browser ingresses. Redact paths from verified excerpts and render the text escaped. Preserve nullable detail duration and the producer's redaction flag. Guard the HTTP operations, CLI arguments and direct raw log opens. | E22-T5 |

### 5.14 Sanho and Gaebokchi observations

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-SANHO-001 | Observe Docs sync via `sanho version --contract --json` and `-C <worktree-root>` on delivered EPIC-004 builds while retaining explicit-only `v0.2.10` fallback (`version --json` and `cwd` mode). Gate background polling strictly on `observation_reads_hardened: true` (D34). | Reject prerelease/dev builds, malformed policies, unknown action classes, missing required reads, and empty error tables as `incompatible`. Keep `show` outside the read allowlist and forbid `--refresh`, `--path`, and `--workspace`. Open visibility-gated `Watch` polling (15 s focused / 60 s unfocused, 1 process/worktree, 2 overall, change marker ignoring `canonical.data_age_seconds`, backoff on `registry_lock_timeout` and `siblings_status.known: false`) only when `observation_reads_hardened: true`. Surface all four `siblings_status` shapes (`known` + `reason`) on both browser ingresses while keeping host paths, emails, and remote URLs on the Mac and leaving `SANHO_HOME` byte-for-byte unchanged on poll-safe reads. | E25-T1 |
| REQ-GAEBOKCHI-001 | Observe Usage via Gaebokchi EPIC-016 `version --json` `read_schemas[]` and `errors[]` and surface reported `period` and non-null `reset_at`. | Require `gaebokchi.usage-snapshot/v1` with `class: "read_with_effect"`, `effects: ["provider-network"]`, `target: "none"`, and static `errors[]` covering exits `1`, `2`, `130`, and `143`; reject pre-EPIC-016 `v0.1.1` builds as `incompatible`. Retain stdout-document-first decoding on exits `0/1/130/143`, 5-minute remote cooldown, single-flight concurrency, R2-23 SIGTERM deadline grace, D36 Grok `not_measured` labelling, path redaction/escaping, and stripped `DOLGORAE_ACTOR_TOKEN`/`AQUARIUM_CONTEXT` in provider child environments. Display unreported-window copy when `period` is absent and show `reset_at` only when non-null. | E25-T1 |

### 5.15 Haepari observations

E27-T1 reconciled these rows with the delivered Haepari `v0.1.2` (`EPIC-011`)
observer contract (`haepari-observer.schema.json`
`sha256:7be9c08bb512b46105698c5b6161510f1b951e8fb6f268ffc45d21f9453dd32e`,
`operations.json`
`sha256:de59765f090eae3696db8a2a52d0a987f41eedf80040c460502e1a131a87caa4`)
without re-owning them.

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-HAEPARI-001 | Bind one Haepari installation by an explicit absolute root. Resolve the root with `EvalSymlinks` and apply the 103-byte `control.sock` limit at save and at connect, requiring the saved root to stay physical. Dial the resolved socket through a verified binding and pin `installation_id` (read from Describe `instance_id`, hello, or `locks list`; never recomputed from the path). Translate `PinProtocolRange` (open-ended or bounded) to the inclusive `X-Haepari-Protocol-Min`/`-Max` headers plus `X-Haepari-Protocol: managed-execution/v1` on every request with `Host: localhost`, with no `/v1/hello` bypass. Gate `attribution=1` (`jobs.list`, `inspect`, `locks.list`) and `active=1` (`jobs.list`, `locks.list`) server-side on Describe's `observer-reads/v1` capability before page-token binding. | A mismatched or missing `installation_id`, a root that became a symlink, a missing root, or a missing Describe is `unavailable`. Describe `PROTOCOL_UNSUPPORTED` or an empty protocol range is `incompatible`. A 104-byte socket path is rejected at save with Haepari wording. The isolated `haepari v0.1.1` (`cc50d76`) build is `unavailable`. Without `observer-reads/v1`, Gul sends neither `attribution=1` nor `active=1` and binds page tokens to the actual upstream query. | E26-T1 |
| REQ-HAEPARI-002 | Decode `haepari.envelope/v1` and `haepari.observer/v1` and classify failures against the 6-entry v0.1.2 error table (`INVALID_REQUEST` 400 `fix_request`, `PROTOCOL_UNSUPPORTED` 400 `incompatible`, `NOT_FOUND` 404 `target_missing`, `RESULT_UNAVAILABLE` 400 `empty`, `RECOVERY_BLOCKED` 409 `operator_repair`, `STORAGE_UNAVAILABLE` 503 `unavailable`; all `retryable: false`, unknown codes fail closed to `operator_repair`). An observer read whose error entry is `unavailable` with native `retry: "reconcile"` maps to `unavailable` with `retryable: false` (D52/R1-40) on Invoke, the snapshot read, the wait and NDJSON `error` records. | The fault double on every path never yields `reconcile` or `UNKNOWN_TOOL_ERROR`. `RECOVERY_BLOCKED` 409 maps to `operator_repair` (`retryable: false`), and removed/unknown codes (`WAIT_TIMEOUT`, `binding_lost`, `UNSUPPORTED`, `RESOURCE_BUSY`) fail closed to `operator_repair`. Watch carries a typed `unavailable` state. The same mismatch on a non-read operation stays `UNKNOWN_TOOL_ERROR`. | E26-T1 |
| REQ-HAEPARI-003 | One in-flight `changes.wait` invalidation covers resources, jobs and locks on every ingress: send only `after` and `timeout`, unwrap `haepari.envelope/v1` (`operation == "changes.wait"`, `ok == true`, `#/$defs/changes_wait_response`) on the Haepari wait path while preserving exact uint64 `generation` and validating 32-lowercase-hex `epoch`, resync on epoch change, and retry faults in place with a short positive (`1 s`) first post-fault wait timeout while keeping `waitRetry` escalated until a wait succeeds. Per-job NDJSON streams use a validated `job` Watch selector, a non-follow snapshot read, per-source resync, `end`, terminal stop and a FIFO bound of four streams. | One wait feeds the local, desktop and remote ingresses. Audited Invoke re-reads cause no invalidation storm, and the fixture `AuditAdvances` negative control shows the check fires. A persistent fault stays at one request per 5 s or fewer, with no resync frames, and a wait-only fault reports `unavailable` once until a wait succeeds; an idle recovered controller returns to `current` via the `1 s` recovery wait and then resumes `25 s` waits. Over the bound a stream reports `busy`, and late viewers receive the replayed state. A fixture purge, also at the follower's current cursor, gives exactly one replacement snapshot and no tool resync. Any per-job contract failure stays with that job. Stream-open errors after a reconnect stop, free or re-snapshot by class. Nothing is polled for data the wait or stream already covers. | E26-T1 |
| REQ-HAEPARI-004 | Handles never reach a browser. Closed allowlist DTOs apply on the local, desktop and remote ingresses for both Invoke and Watch, with `error.message` local-only, `IsPrivateRef` stripping, per-element `aq:haepari:lock-request:*` removal from `context_refs` while keeping other valid refs (up to 16), Gul page tokens for list cursors (returning the page with `more: true` and omitted `next_cursor` when the Haepari page-token store is full), the 54-kind per-event payload allowlist, and plain text only. | Canaries are absent from every response (handles, plan and page tokens, percent-encoded private refs, paths, recovery payloads, manual observer labels, evidence references). Real `v0.1.1` bytes project cleanly through the full host path, including a purged job's real `RESULT_UNAVAILABLE` as `empty`. A `more: true` page without a non-empty string cursor is `incompatible`. Haepari page tokens use their own store, and saturation degrades to `more: true` with omitted `page` so the UI keeps the page and shows `cursorUnavailable`. | E26-T1 |
| REQ-HAEPARI-005 | Stay read-only (D16, D33): only the 7 remote reads of the 29-entry v0.1.2 manifest (`resources.list`, `resource.inspect`, `jobs.list`, `inspect`, `events`, `locks.list`, and Watch-only `changes.wait`), no mutation, no blocking read except the declared wait, no active probe, and no logs, artifacts, recovery plans, operator projection, `wait`, `lock.wait`, or `doctor`. Never pass parent-context or lock-grant carriers by header or environment; Gul clears both from its own process environment at startup, before it starts any child. | The `archtest` static, behavior and fixture guards pass, keeping the protective `.haepari` denials in `internal/files/library_native.go` as the named exception. The runtime request guard admits only Describe, the manifest, the six reads and `changes.wait`. Carrier stripping, startup-clear and config-load rejection tests pass. | E26-T1 |

### 5.16 Mulgae observations

E27-T2 cut these requirements over to the delivered Mulgae `EPIC-021`/`EPIC-022`
observation contract (`v0.1.29-0.20261216012435-f7032f490c7c`, 7 `read_schemas`,
14 static `errors[]`) without re-owning them.

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-MULGAE-001 | Admit Mulgae through the I4 CLI profile. Probe only with `version --json` from `/`, and require Rev 1.5.1 `read_schemas[]` entries for the six Gul reads (`runs list`, `status`, `inspect`, `findings`, `read-finding`, `read-report`, each with `class: "read"`, `target: "project"`, the exact schema, `remote: true` for the four summary reads, `remote: false` for the two content reads, and `local_effects` only from `cache` and `lock`; extra non-bound reads such as `context` are ignored and stay outside Gul's read set) plus a non-empty static `errors[]` (the delivered 14-code table). Send `--project-root` with the verified physical root and `--output aquarium-json`. Require a declared `PATH` and the `version --json` handshake at save and at runtime without failing the settings load. Never pass carriers, and never consume `mulgae-command-result.*` documents. | Admission negatives are `incompatible` or a save rejection, with zero reads. Delivered 7-read (`local_effects: ["lock"]` + `context`) / 14-error handshakes register the 6 Gul reads and refuse `context` (`ErrRead`). A stored PATH-less or `--contract` row still loads and only Mulgae fails: it is `incompatible` in Settings, on Invoke and on an explicit Watch, while the wildcard Watch keeps serving the other tools. The isolated `027e31a` build is `incompatible` on Invoke (409) and on an explicit Watch (409), and its real v27 bytes are rejected at decode. | E26-T2 |
| REQ-MULGAE-002 | Apply the complete flag policy: severity, project binding, publication receipt and content digests, with the receipt required for `inspect`, `findings`, `read-finding` and `read-report`; bounded paging with explicit defaults; safe cursors; offset continuation driven by `next_offset != null` with the first part's digest; at most one of `--role` or `--requirement`; and one public `--context-ref`. `PurposeTerminal` admits only `inspect` and `findings`. `workspace` is required and `worktree_ref` is rejected. | The per-read argv table holds. Each invalid input is a 400 with zero calls, on Invoke and on the Watch selector. | E26-T2 |
| REQ-MULGAE-003 | Validate documents and cursors at decode: enforce exact exit-0 `kind` allowlists (`runs list` rows and `status`: `status_read` or `diagnostic_status_read`; `inspect`: `review_inspected` with `findings[]`, or status-shaped `status_read`/`diagnostic_status_read` without `findings[]`; `findings`: `findings_listed`; content reads: no `kind`), admit nullable `run_state` on `runs list` rows, `status` and `inspect`, and require delivered content fields (`content`, `offset`, `total_bytes`, `returned_bytes`, `next_offset` key present as positive integer or `null`, per-read `media_type`, `encoding: "utf8"`, `content_sha256`, and `reasons[]`, with `requirement_id` present on requirement reports). One ingress-parameterized projection gives closed local and remote DTOs on Invoke and Watch, with a strict fallback: `head_state` (`resolved\|unborn\|not_applicable\|unknown`) is preserved on lineage; document-level `reasons[]` are projected on every read (`runs list` omits row-level `reasons`) with `reasons[].message` local-only and `reasons[].artifact_uri` plus `.mulgae/` and `mulgae://` locators removed on every ingress. Status sets verified `publication_receipt` from `source.revision` strictly when `kind == "status_read"`, `publication_status == "committed"`, terminal `run_state`, `diagnostic_only` is omitted or `false` (explicit `null` or `true` fails closed), and `source.revision` is not Mulgae's computed fallback SHA-256 revision (unstable/missing project binding). Content reads are local only and redacted in place. Scalars are filtered for private refs and paths, `context_refs` are bounded at 16, and all text is plain. | A canary sweep covers every Invoke response and every Watch data, state and terminal frame on the local, desktop and remote ingresses. Unit tests cover `publication_status == "committed"` vs `not_published`/empty/missing, computed-revision rejection on unstable project binding, explicit `diagnostic_only: null`, exact exit-0 `kind` allowlists, nullable `run_state`, status-shaped `inspect`, `head_state`, document-level `reasons[]` isolation, and mandatory delivered content fields. A malformed document is a 409 and quarantines the tool. `local_ingress` is true only for local and desktop. | E26-T2 |
| REQ-MULGAE-004 | Check Workspace `Authorize` on polls, terminal fetches and Invoke, including after every shared flight. Hold the 10 s `status` and 30 s `runs list` floors across Watch reconnects and Invoke on every ingress through one bounded host store, keyed by scope (Workspace, attachment root, registration epoch, generation), read ID and exact native argv. Inside a floor the caller gets the authorized cached success, or `429 mulgae_cadence` with `Retry-After` when there is none. A started subprocess counts against the floor even if it is cancelled. Any flight started before a store purge fails with `ErrScopeChanged` and returns an empty result even when its subprocess already spawned and succeeded (`E26-FB-009`). Receipt-addressed reads are cached per receipt and argv. `inspect` and `findings` are fetched once per receipt, kept in the host cache for late viewers and projected per ingress. Content is never polled. | Invoke cadence, Watch reconnect, single flight, cancellation after spawn, revocation, cross-ingress, unspawned and spawned-flight store purge, late-viewer and once-per-receipt tests run on one fake clock. A receipt-addressed Invoke without a receipt is a 400 with zero calls. | E26-T2 |
| REQ-MULGAE-005 | Report Watch failures explicitly. An explicit `tool: "mulgae"` Watch returns 503 or structured JSON 409 (`{"code":"reattach_required","class":"target_missing","retryable":false}` for Workspace reattach vs `{"code":"incompatible","class":"incompatible","retryable":false}` for contract incompatibility; `E26-FB-008`), and a live loss sends one frame on `mulgae.runs`. Reviews Watch maps `reattach_required` to Workspace `targetMissing` instead of Mulgae `incompatible`. Poll failures become the `stale`, `unavailable`, `target_missing`, `target_incompatible`, `empty` or `incompatible` state. A status node held back by the single-review gate shows `busy`. A per-run outcome stops only that run's status node, and the wildcard Watch stays isolated. | Explicit, wildcard, 409 `reattach_required` vs `incompatible`, and live-loss tests, state-frame tests on three ingresses, a test that a per-run failure invalidates nothing tool-wide, and a gated-review `busy` test pass. | E26-T2 |
| REQ-MULGAE-006 | Stay read-only (D16, D33): only the six admitted reads and the `version --json` probe. No other Mulgae command (including `context`), no mutating flag and no `.mulgae/` file access. | `TestMulgaeReadOnly` and `TestMulgaeReadOnlyFixtures` pass, and the runner refuses everything else with zero calls. | E26-T2 |

### 5.17 Sorage Handoffs and Memos (Gate K6/K7/K9 + E36-T1 `sorage v0.2.0` UDS adapter)

E29-T1 switches Gul's Sorage adapter from the interim E28 `v0.1.6` loopback
binding to the delivered Gate K6 (`Sorage EPIC-026`) Unix domain socket service
profile — re-pinned in Gate K7 / `E31-T1` under `SVC-007` to `Sorage EPIC-028`,
in Gate K9 / `E33-T1` to `Sorage EPIC-027` (`session.exchange`,
`handoff.upload`, and `handoff.revise.upload` removed under Sorage ADR-0043 /
Item 14 Option A), and in Current State standalone `E36` / `E36-T1`
([Sorage v0.2.0 Re-Pin](todo/GUL-SORAGE-V020-REPIN.md)) ahead of official Gul
`v0.1.1` to released `sorage v0.2.0` (`070db9e4`, `openapi-v1.json`
`sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a`,
`aquarium-operations.json`
`sha256:38292a68da635cafb1afef1d2f94f41726ad598b9e4962012638ac7abc59dae4`, 71
operations, 39 `remote: true`, 74 static error codes retiring
`ARTIFACT_TOO_LARGE` and `CHN_TOO_LARGE`) with live `/aquarium/v1/describe` and
`/aquarium/v1/operations` discovery, bearer-free same-UID UDS transport,
`runtime.changes` Watch polling, and read-only Channels (`E29-T2`,
`REQ-SORAGE-008`).

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-SORAGE-001 | Bind one Sorage installation by its explicit root (`<SORAGE_HOME>`) and pinned OpenAPI 3.1 `PinDigest` (`SorageContractPin`), resolving the physical root with `EvalSymlinks` and requiring `<physical>/run/daemon.sock <= 103` bytes both at Settings save (`SaveTool`) and connect. Read `<physical>/run/daemon.json` (`O_NOFOLLOW`, regular file, same UID, non-empty `installationId`/`version`, `pid > 0`, canonical `socketPath == <physical>/run/daemon.sock`), enforce `0700` on `<physical>/run` and `0600` on `daemon.sock` (`peer_check: "path-permissions"`) plus Darwin `LOCAL_PEERCRED` peer-UID verification, and run live `/aquarium/v1/describe` and `/aquarium/v1/operations` discovery over UDS (`Host: localhost`) verifying `daemon.json` `installationId == describe.instance_id` and exact OpenAPI + manifest SHA-256 pins without hardcoding `tool_version`. Bind both the socket and `daemon.json`/permissions so daemon stop/restart immediately invalidates cached clients and fresh UDS `health()` dials detect stopped listeners without starting or stopping Sorage (D33). | Missing/stale `daemon.json`, stopped listener, unsafe `0755`/`0644` permissions, or `installationId` mismatch reports `unavailable` (never serving stale data); wrong contract pin reports `incompatible`; pre-EPIC-026 `sorage v0.1.6` fails closed (`unavailable`, zero loopback/CLI fallback); daemon restart reconnects cleanly; `> 103`-byte roots are rejected at `SaveTool` with a clear validation error. | E29-T1 |
| REQ-SORAGE-002 | Connect to Sorage over its bearer-free UDS `client` context (`R2-12` settled): send zero `Authorization` headers, retire `Config.SorageCredentialPath` and interim loopback token files, and never open or read `<SORAGE_HOME>/state/api-token` (§11). | Fixture, contract-admission, and live `sorage v0.2.0` UDS tests (`TestCockpitE36SorageV020ContractAdmissionAndPreV020FailClosed` and opt-in `TestCockpitE36SorageV020LiveUDS`, superseding historical Gate K9 `TestCockpitE33INIT08Acceptance`, E31 `TestCockpitE31SorageEPIC028`, and E29 `TestSorageEPIC026RealUDSAdapter`) confirm zero `Authorization` headers, `Aquarium-Actor: user` / `Aquarium-Actor-Via: gul` on `/api/v1/` UDS calls, zero reads of `state/api-token` (`chmod 0000`), and `archtest` forbids `state/api-token` references and Sorage CLI `os/exec` fallbacks in production code. | E29-T1 |
| REQ-SORAGE-003 | Enforce closed recursive server-side DTO projections on every ingress for all 29 remote-admitted Sorage reads and JSON-returning mutations (including `runtime.changes` `{epoch, marker, domains: {handoffs, memos, channels}}` and read-only `channel.list`/`channel.get`/`channel.messages`) plus all 7 Mac-local `admin_config` operations, excluding `ToolSorage` from flat `RemoteFields` fallback (`R3-09`, `R1-32`). Strip Project `bindings[].directory`/`physicalPath`/`installationId`, unregistered `senderPathSnapshot`/`senderWorkspaceKey`/`sender.workspacePath`, artifact `storageKey`/`localPath`, Channel message `bodyPath`, Vault/config/backup host paths, and native error `message`/`details`/`recovery`. Extract camelCase `data.nextCursor` (`string` or explicit `null`) into `Result.Page.NextCursor` (`R1-41`) for `handoff.list`, `memo.list`, and `channel.list` (never `channel.messages`). | Canary sweeps across local, desktop, and remote Invoke, Watch, and error responses carry zero host-path, `bodyPath`, internal-handle, or native-error canaries. Paged `handoff.list`, `memo.list`, and `channel.list` expose typed `page.next_cursor` (string and explicit `null`) in both fixture and opt-in live `sorage v0.2.0` UDS tests (`TestCockpitE36SorageV020LiveUDS`, superseding historical Gate K9 `TestCockpitE33INIT08Acceptance`). | E29-T1 |
| REQ-SORAGE-004 | Enforce D16 routing, K6 preconditions, headers, and budgets: route the 14 admitted Sorage reads onto the browser read budget; send `Aquarium-Passive-Read: 1` strictly on background `GET`/`HEAD` `read` calls (never `handoff.content` or mutations); route `handoff.content` (`read_with_effect`, `response: "stream"`) strictly through `Cockpit/Download` with server-injected `?disposition=attachment` (rejecting non-attachment values), `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, `Cache-Control: no-store`, sandbox CSP, `ETag`, `Range`/`206`, and `416` (`Content-Range: bytes */<size>`); inject `asUser: true` on Handoff JSON mutations and require K6 `expectedRowVersion` on `pin`/`unpin`/`archive`/`unarchive`/`deletion_request`/`deletion_reject` and both `If-Match` + `expectedRevision` on `config.update`; keep Memo query/body schemas strictly closed (no `asUser`), reserve `Idempotency-Mode` so browsers cannot forge it, emit `Idempotency-Mode: replay-only` only when `Recover == true` on `key-replay-only` operations, and allow up to `576 KiB` JSON bodies only for `memo.add`/`memo.update` while keeping other cockpit controls at `256 KiB`. | `handoff.content` is denied on `Invoke` without triggering first-fetch, rejects non-attachment `disposition`, and succeeds on `Download` with `?disposition=attachment` (full, `206`, `416`); K6 preconditions (`expectedRowVersion`, `If-Match` + `expectedRevision`) are enforced; destructive Handoff ops require step-up + confirmation; `admin_config` ops are denied on remote ingress and require step-up + confirmation locally; browser-forged `Idempotency-Mode` is `400`; `Recover: true` replays cached Memo responses; >256 KiB Memo body succeeds while >256 KiB non-Memo fails `413`; >10 unpaced Sorage reads succeed without hitting the 2/s mutation limit. | E29-T1 |
| REQ-SORAGE-005 | Bind visibility-gated `Watch` polling (`tool: "sorage"`) strictly to `runtime.changes` (`GET /api/v1/changes`, `sorage.changes`, marker `data.marker`) with zero query parameters, `Aquarium-Passive-Read: 1`, `data.epoch` rotation -> `fanin.ErrResync` (`resync` frame + fresh snapshot), and `binding_lost` on source `sorage.changes`. `HandoffsWatch` triggers domain-scoped `handoff.list` Invoke refreshes when `domains.handoffs` changes and shares the single `sorage.changes` Watch stream with Channels (`domains.channels`) while preserving non-clobbering `newUpdates` notices during filtered/paginated views. Never poll `handoff.content`, `channel.*`, or `GET /api/v1/diagnostics` (`R3-11`). | Watch delivers clean `sorage.changes` snapshots with zero query params, emits `resync` + fresh snapshot on epoch rotation, refreshes Handoffs on `domains.handoffs` changes and Channels on `domains.channels` changes over one Watch stream per tab, pauses when hidden, and makes zero calls to `/artifact/content` or `/diagnostics`; stopping Sorage transitions health to `unavailable`. | E29-T1 |
| REQ-SORAGE-006 | Enforce the D16 remote ceiling regardless of manifest `remote` flags: keep retired/local-only operations (`handoff.upload`, `handoff.import_path`, `handoff.revise.upload`, `handoff.revise.path`, `handoff.revise.no_change`, `handoff.artifact.reveal`, `vault.move`, `token.rotate`, `project.create`, `project.bind`, `diagnostics.get`) unbound and refused with zero upstream calls, refuse Channel write/ack IDs (`channel.create`, `channel.add`, `channel.remove`, `channel.post`, `channel.ack`, `channel.close` — absent from the K6 service profile) and `wait`/`timeout`/`interval` queries with zero upstream calls, and forbid Sorage CLI subprocess fallback or `state/api-token` reads in production code (`R2-10`, `R3-03`, `R3-11`, `D33`). | `TestSoragePolicyStatic`, `TestSoragePoliciesAndEvents`, `TestSoragePolicyFixtures`, and runtime refusal tests pass with zero upstream calls. | E29-T1 |
| REQ-SORAGE-007 | Enforce the `R2-20` persistence and recovery boundary for Sorage Memos: keep all Sorage domain data (Memo lists, Memo bodies/details, Project lists) strictly memory-only with zero persistence in Gul SQLite, `localStorage`, `sessionStorage`, or `IndexedDB`; confine browser `sessionStorage` access strictly to `frontend/src/memos-storage.ts` storing ONLY client-side unresolved recovery material (`<= 1` active pending-attempt record per browser tab bound to Sorage `installationId` and UUID `key`, persisted fail-closed with readback verification after `runtime.identity` and BEFORE first `execute` mutation dispatch), passive abandoned notices (`<= 32` per tab, metadata-only omitting Memo body/payload, NO silent eviction at capacity), and unsaved in-progress create drafts or sparse edit drafts (modified field(s) + `baseRowVersion` only, deleted when reverted clean, never persisting untouched server Memo bodies). Gate all Memo writes tab-wide across project switches, sub-view switches, and reloads while an active pending attempt or storage error exists; recover strictly via `recover: true` (`Idempotency-Mode: replay-only`, installation-checked, late-callback-fenced, never auto-re-executing, fetching fresh `memo.get` before re-enabling detail actions); keep missing/expired replay keys (`409 MEMO_REPLAY_UNAVAILABLE` in pinned `sorage v0.1.6`) locked as unknown outcome until explicit user abandonment, settling without execution only on definitive first-dispatch validation/conflict/permission/paused rejections (or a conditional forward-compat producer-declared confirmed-miss code such as `IDEMPOTENCY_NOT_FOUND`, not emitted by `sorage v0.1.6`); clear settled pending attempts and matching drafts upon confirmed outcome; preserve sparse edit drafts on `409` conflicts and require explicit reconciliation when `baseRowVersion` diverges from refreshed server state. | `frontend/src/memos-storage.test.ts`, `frontend/src/memos-client.test.ts`, `frontend/src/memos-view.test.tsx`, unfiltered `internal/archtest` (`TestProductionBoundaries`, `TestToolReadOnly`, `TestSoragePolicyStatic`), and `TestDeployInt_CockpitE28D50` / `TestDeployInt_CockpitE28R225` pass. | E28-T3 |
| REQ-SORAGE-008 | Admit strictly read-only Sorage Channels (`channel.list`, `channel.get`, `channel.messages`) on the browser read budget with `Aquarium-Actor: user` and explicit Gul-side `channels.read` capability gating (`HasCapability("channels.read")`, failing closed with `403` and zero upstream calls when absent in `describe.capabilities`). Enforce exact K6 OpenAPI query allowlists (`channel.list`: `state`, `limit`, `cursor` with `Result.Page.NextCursor`; `channel.get`: no query params; `channel.messages`: `all`, `after`, `from`, `kind`, `limit` preserving Sorage's `all=false` default vs explicit `all=true` and integer `after` sequence continuation with `Page == nil` — strictly refusing `wait`, `timeout`, `interval`, `asUser`, and all Channel write/ack routes with zero upstream calls). Apply closed server-side DTO projections on BOTH local and remote ingresses that strip `bodyPath` (`mac_only`) unconditionally, preserve `body` (`string \| null`) and `bodyPending` (`boolean`) honestly, and redact embedded host paths on all untrusted free-text fields (`name`, `title`, `main`, `handle`, `from`, `to`, `ref`, `body`, `handleNote`). Present the read-only **"채널"** (`channels`) sub-view inside `"handoffs-memos"` alongside **"핸드오프"** and **"메모"** sharing the existing single `sorage.changes` Watch stream per tab (`domains.channels` invalidation + `resync`, non-clobbering `newUpdates` notice when filtered/paginated, zero second Watch stream), rendering escaped/text-only untrusted content, honest `bodyPending: true` / `body: null` states, zero write/wait/ack controls, zero raw HTML sinks, and zero browser storage. | `TestSoragePoliciesAndEvents`, `TestSorageProjectionsStripCanariesAndForbidRemoteFieldsFallback`, `TestCockpitSorageChannelsReadOnlyAndCapabilityGate`, `TestCockpitE36SorageV020ContractAdmissionAndPreV020FailClosed` and opt-in `TestCockpitE36SorageV020LiveUDS` (superseding historical Gate K9 `TestCockpitE33INIT08Acceptance`, E31 `TestCockpitE31SorageEPIC028`, and E29 `TestSorageEPIC026RealUDSAdapter`), `frontend/src/channels-client.test.ts`, and `frontend/src/channels-view.test.tsx` pass with zero `bodyPath`/host-path leaks, zero write/wait/ack routes, and strictly one `sorage.changes` Watch stream per tab. | E29-T2 |

### 5.18 Overhaul diagnostics, remote-access settings, and error unmasking

E34-T1 introduces configurable loopback Port editing, clean Tailscale ON/OFF
disablement, explicit separation of saved vs. effective vs. live Tailscale Serve
health, structured validation errors, machine-readable `gul diagnose --json`,
outermost `request_id` correlation with scrubbed `http.rejected` host logs, and
full-app `<ErrorCard>` rendering without fabricating unobserved fields or breaking
§2.4/§11 remote error projections (D49, D53).

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-OVERHAUL-001 | Allow Mac desktop Settings to edit loopback `port` (1..65535 with restart guidance) and toggle Tailscale remote access cleanly ON/OFF (`tailnetHost: ""`), return structured field-level `SettingsValidationError` (`field`, `code`) details on `config.ErrInvalid` and tool UDS length/registration failures (resolving `E29-FB-001` via tool-neutral `ErrUnixSocketPathLength` while preserving `ErrSocketPathLength`/`ErrHaepariSocketPathLength`/`ErrSorageSocketPathLength` sentinels and per-tool Korean guidance), explicitly distinguish saved vs. effective (running + LaunchAgent flag overrides) vs. live Serve (`serve_health`, `serve_reason`) state including `tailscale serve --bg` persistent-vs-foreground guidance, and provide `gul diagnose --json` separating `configured`, `bound`, `local_delivery`, `remote_verified`, and `not_tested` while still inspecting active Tailscale Serve when `tailnet_host` is empty to detect stale/wrong-upstream Serve exposure. | `internal/settings`, `internal/delivery/api` (`TestSettingsValidationErrorDetails`), `internal/host` (`TestTailscaleInspectorCatchesStaleServeWhenDisabled`), `internal/cockpit/serviceclient` (`TestHaeryongK2PathBytesAndResync`), `cmd/gul` (`TestRunDiagnoseJSONFiveStateSeparation`), and `frontend/src/settings.test.tsx` / `diagnostic-copy.test.tsx` verify structured validation, clean disablement, 5-state JSON output, and stale-Serve detection. | E34-T1 |
| REQ-OVERHAUL-002 | Mint one outermost HTTP `request_id` (`X-Gul-Request-Id`) ahead of every active listener ingress (`protectIngress` on main HTTPS and `libraryHandler` on HTTP `17425`), reuse it across ingress, auth, ConnectRPC (`requestObservationInterceptor`), Cockpit, and Library (replacing `library_console.go`'s standalone UUID via `RequestID(ctx)`), emit `X-Gul-Error-Code` / `X-Gul-Error-Reason` headers, and record scrubbed `http.rejected` host logs (`status`, `code`, `reason`, `request_id`, allowlisted `route_pattern`, closed `ingress_class`) for `401/403/404/409/410/429/503` rejections with zero tokens, cookies, capability secrets, or raw Host/path/query strings persisted. | `TestRecordHTTPRejectedScrubsSensitiveInputs` (`internal/logging`) and `TestObserveHTTPMintingAndHTTPRejectedCorrelation` (`internal/delivery/api`) verify nested wrapper preservation, canary exclusion across all 7 rejection statuses, and 1:1 `X-Gul-Request-Id` correlation with `http.rejected` log records. | E34-T1 |
| REQ-OVERHAUL-003 | Provide a shared `<ErrorCard>` (`role="alert"`) rendering only observed `(operation, status, code, reason, request_id)` metadata, keeping client/iframe handshake errors (`source: "iframe"`) explicitly distinct from server API errors (`source: "api"`), preserving interface §2.4/§11 remote error discipline (`{code, class, retryable}`, Gul-defined safe reason tokens, zero raw upstream `message`/`details`/`recovery`), capturing transient `401` correlation metadata before clearing auth state on sign-in transitions (`auth-client.ts`/`auth-app.tsx`), and rolling out `<ErrorCard>` across all views. | `frontend/src/components/error-card.test.tsx`, `auth-client.test.ts`, `auth-app.test.tsx`, and all rolled-out view/client tests verify zero fabricated fields, iframe vs. API distinction, §11 sanitization, and 1:1 `request_id` correlation across `401/403/404/409/410/429/503`. | E34-T1 |
| REQ-OVERHAUL-004 | Present Gul as one cohesive single-app shell (`frontend/src/components/app-shell.tsx` and `command-palette.tsx`) branded `"Gul"` with UI version `"v0.2"` (preserving `gul.v2` wire identifiers) and direct tool names (`Podway`, `Gaori`, `Mulgae` in `cockpitCopy.areas` and grouped navigation), providing a persistent `248px` desktop (`>=1024px`) sidebar (`세션·실행`, `품질·관측`, `지식·협업`, `시스템`, global `<WorkspacePicker>`, `⌘K` Command Palette trigger, unified connection and tool-health summary linking to `/settings/tools`), a `68px` tablet (`768–1023px`) icon rail with slide-over modal drawer, a single-row `56px` (+ `env(safe-area-inset-bottom)`) mobile (`<768px`) bottom bar with `"더보기"` modal sheet, and `Cmd+K`/`Ctrl+K` Command Palette (`Escape`/backdrop close with deterministic focus return to the opener, `ArrowUp`/`ArrowDown`/`Enter` keyboard navigation, and D50 hidden session routes when Dolgorae is disabled). | `frontend/src/components/app-shell.test.tsx`, `frontend/src/cockpit-area.test.tsx`, `frontend/src/i18n/ko.test.ts`, and synced `frontend/browser/*.py` verification scripts verify single-app navigation, `"Gul"` `v0.2` branding, `Podway`/`Gaori`/`Mulgae` direct labels, keyboard/focus-return behavior, and D50 isolation. | E34-T2 |
| REQ-OVERHAUL-005 | Consolidate frontend stylesheets (`frontend/src/styles.css`, `frontend/src/read-styles.css`) under `@layer reset, tokens, base, layout, components, utilities;` with one canonical responsive breakpoint system (mobile `<768px`, tablet `768–1023px`, desktop `>=1024px`, retiring `720/760/900px`/`42rem` splits), semantic light/dark WCAG AA tokens, `tabular-nums` alignment, `>=44px` touch targets, `0px` horizontal overflow, and shared UI primitives/hooks (`<PageHeader>`, `<SplitPane>`, `<WorkspacePicker>`, `<WorktreePicker>`, `<SubTabs>` with WAI-ARIA roving `tabIndex` and `ArrowLeft`/`ArrowRight`/`Home`/`End`, `<EmptyCard>`, `<Timestamp>` avoiding raw ISO dumps, `useWideLayout` synced to `1024px`, and `useDocumentFocus`). | `frontend/src/components/primitives.test.tsx`, `frontend/src/hooks/hooks.test.tsx`, `bun run typecheck`, `make frontend-check`, and `go test ./internal/delivery/web ./internal/archtest` verify `@layer` CSS, canonical breakpoints, hook cleanup, keyboard roving tabs, and checked bundle parity. | E34-T2 |

### 5.19 Cross-tool correlation (INIT-07, D56)

E30-T1 introduces Gul's memory-only 1-hop cross-tool correlation graph, bounded
selection-time reverse-lookup coordinator delegating §6.8 concurrency and
cadence floors to `clirunner.Runner` and `host.mulgaeReads`, single browser-wide
`PublicContextRefs` handle-ref filtering guard, and commit-pinned isolated
release packets under Interface Set Rev 1.7.0 (D49, D56).

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-COCKPIT-019 | Maintain a strictly memory-only, concurrency-safe (`sync.Mutex`) 1-hop bidirectional correlation graph (`internal/cockpit/correlation/`) keyed by §7.8 tool scopes (Dolgorae default instance, Podway `workspace.uuid`, Gaori worktree, Mulgae project root, Haeryong profile, Haepari `installation_id`, Sorage home, Sanho worktree) and repo-scoped §7.2 anchor nodes (`aq:git:commit`, `aq:git:repo`, `aq:git:worktree`, `aq:aquarium:epic`, `aq:aquarium:task`), excluding Gaebokchi. Separate Go-core structural joins (`Record.JoinRefs`: Sanho `application_commit` -> `aq:git:commit:<sha>`, Haeryong Draft -> originating job/published version, Haepari lock -> `aq:haepari:lock-request:<id>`) from stored `ContextRefs`, match Dolgorae `root-session` ↔ `session` reciprocally, auto-evict stale `ScopePodwayWorkspace(oldUUID)` records when a worktree reports a new `workspace.uuid`, keep >187B Gaori scoped runs observable by `RecordID` with empty `SelfRef` (`R1-27`), require established `WorktreeRef` for Gaori, enforce two-direction repo scoping for roadmap anchors (outgoing `LinksForRecord` anchors strictly require verified `rec.RepoRef != ""` and stay `StatusUnresolved` / `ReasonForeignScope` when empty, while reverse `LinksForRef` admits global-tool records with `rec.RepoRef == ""` carrying an explicit matching strict 64-hex `aq:git:repo:<sha256>` in `ContextRefs` and matches workspace-scoped records strictly on `rec.RepoRef == repoFilter`), and return missing, foreign-instance, ambiguous-worktree, or unsupported (`aq:sorage:exchange:*`) refs as normal `StatusUnresolved` entries rather than errors. | `internal/cockpit/correlation` `-race` tests verify all 9 cockpit areas, scope isolation, Dolgorae reciprocal matching, Podway UUID reset eviction, `R1-27` >187B Gaori runs, empty `RepoRef`/Gaori worktree guards, complete replacement/eviction cleanup, defensive slice cloning, and `archtest` enforces zero `internal/storage` or third-party dependencies. | E30-T1 |
| REQ-COCKPIT-020 | Coordinate demand-driven selection-time reverse by-ref resolution (`correlation.Coordinator`) with zero background timers, tickers, or duplicate §6.8 semaphores/floor tables. Enforce per-selection hard budgets (with §7.2 anchor clicks counted as 1 selection and empty `TargetRef` incurring 0 lookups): `<= 1` read per inactive non-Podway participating tool (Haeryong cold lookup fixed to Documents `?context_ref=`; Jobs/Drafts join via Library/Jobs viewing, filtering, or record selection; `WorktreeRefs` bounded with no empty worktree key) and `<= 4` uncached Podway `context show` calls over active + first-page archived sessions (allowed even when `ActiveTool == ToolPodway`) backed by a bounded LRU immutable `(workspace.uuid, session)` `Record` cache (verified successes only, re-`Upsert`ing into `Graph` on hit, never caching errors/cancellations), waiter-safe stdlib singleflight, and `ClearTool`/`ClearPodwayWorkspace` epoch fencing. Delegate §6.8 process concurrency (Podway 4 overall / 1 per worktree; Sanho 2 overall / 1 per worktree) and Mulgae 10 s `status` / 30 s `runs list` cadence floors to the existing single authorities (`clirunner.Runner`, `host.mulgaeReads`), mapping `CadenceError` to `CadenceSkipped: true` with `0` §6.8 violations. | `internal/cockpit/correlation` `-race` tests verify per-selection/anchor budgets, empty `TargetRef` = 0 calls, `ActiveTool == ToolPodway` allowance, waiter-safe singleflight, epoch fencing, and UUID-reset cache eviction; `internal/host/cockpit_correlation_cadence_test.go` verifies 0 extra Mulgae spawns inside the shared 30 s floor and overall `<= 4` / per-worktree `<= 1` Podway concurrency across concurrent `fanin` polls + `Coordinator` lookups; `archtest` forbids timers, `time.Sleep`, and background loops in `internal/cockpit/correlation/`. | E30-T1 |
| REQ-COCKPIT-021 | Enforce one single browser-wide handle-ref filtering guard (`contracts.PublicContextRefs` / `contracts.PublicWireContextRefs` / `contracts.ValidPublicContextRef` in `internal/cockpit/contracts/private_ref.go`) across every local and remote browser DTO (Haepari, Mulgae, Haeryong library/console, Dolgorae `summaryProto`, and `correlation.BrowserLinkSet`) so `aq:haepari:lock-request:*` (raw and double-percent-encoded), other private handles (`grant-id`, `mutation-key`, `request-key`, `plan-token`, `page-token`, `credential`, `token`, `local-path`), bare `request_id`/`grant_id`/`mutation_key` sentinels, `"lock_request"` kinds, and host paths never reach any browser while allowing Go-core-only `aq:haepari:lock-request:*` graph joins to resolve to public Haepari `lock_id`/`job_id` targets with `Ref` omitted (§11, R2-09, R3-09, R5-05). | `internal/cockpit/contracts/private_ref_test.go`, `internal/cockpit/correlation/graph_test.go`, and `internal/archtest/correlation_guard_test.go` pass key-based AST guard checks across `internal/cockpit/contracts/` and `internal/delivery/` plus local/remote handle/sentinel canary sweeps with zero leaks. | E30-T1 |

### 5.20 Gul-native EPIC-012 Wiki Manager and Gate K8 contract (INIT-08)

E32-T1 re-pins Gul's embedded Haeryong contract to Gate K8 (`haeryong-epic012`)
and delivers the Mac-local-only Gul-native `EPIC-012` Wiki Manager backend
proxy, closed projections, and `/wiki` UI slot (D49, D53).

| ID | Requirement | Acceptance | Owner |
|---|---|---|---|
| REQ-COCKPIT-022 | Pin Gul's embedded Haeryong contract to Gate K8 (`schema.json` `sha256:7ed7e3a1...`, `operation-manifest.json` `sha256:5d165efd...` with 223 ops / 40 errors including all 20 `remote: false` `EPIC-012` ops, `response-sensitivity.json` `sha256:0925edb7...`), classify both 4-field and 3-field EPIC-012 error envelopes without relaxing malformed-error rejection, and route the 11 HTTP Wiki Manager operations plus `operation-outcome` through `/gul.v2.LibraryManager/` strictly on Mac-local ingresses (`Desktop` and `Local` loopback) with closed server-side projections that strip host filesystem paths (`daemon_binary.path`, `driver_binary.path`) and credentials. Fail closed with HTTP `403` and zero upstream UDS calls on `Remote` ingress, never route `post-local-v1-manager-mcp-tool` (`local_only`) on any ingress, enforce Gul Step-Up + explicit confirmation on destructive `approve-manager-proposal` (plus `If-Match` CAS, `Idempotency-Key`, and `outcome_lookup`) and `delete-manager-notes-id`, and gate `admit-manager-run` (`cost: "provider"`, `requires: "features.ai"`, `key-required`, `outcome_lookup`) on `features.ai` and explicit user confirmation. | `internal/cockpit/contracts`, `internal/cockpit/serviceclient`, `internal/cockpit/router`, `internal/delivery/api`, and live isolated Gate K8 `TestHaeryongK8WikiManagerLive` (`internal/host`) verify Gate K8 pins, 3-field error classification, closed projections, `local_only` denial, Step-Up/CAS/AI-gate contracts, and zero-upstream `403` remote fail-closed behavior. | E32-T1 |
| REQ-COCKPIT-023 | Wire Gul-native `EPIC-012` Wiki Manager UI into the `E34-T5` `/wiki` slot (`data-library-slot="epic-012-wiki-manager"`) using Gul `v0.2` primitives (`<SubTabs>`, `<EmptyCard>`, `<ErrorCard>`, `<Timestamp>`, `<UntrustedText>`) and server-reported `ConsoleIdentity.local_ingress`. On `Remote` ingress, render an explicit Mac-local-only notice referencing `E32-FB-001` with zero Manager requests or mutation controls. On Mac-local (`Desktop` and `Local` loopback), expose all five `<SubTabs>` (Providers & Dolgorae readiness, Runs & Gate Audit with AI-disabled run-admission gating and explicit submit, Proposals & Owner Approvals with Step-Up + confirmation + `If-Match` + draft link, Personas & role contracts with configuration-plan guidance, and Manager Notes with escaped body rendering + Step-Up destructive delete). | `frontend/src/library/wiki-manager.test.tsx`, `bun run typecheck`, `make generate-frontend`, `make frontend-check`, and `make test-prepare` verify remote Mac-local-only blocking, `Local` loopback vs `Remote` separation, all 5 tabs, AI-disabled gating, Step-Up flows, and inert untrusted text rendering. | E32-T1 |

## 6. Deferred State ledger

Deferred requirements do not participate in v0.1 acceptance unless explicitly promoted through an ADR and Roadmap change.

| ID | Deferred requirement | Owner |
|---|---|---|
| REQ-GORAE-001 | A future Gorae Provider remains a trusted built-in out-of-process adapter. | Deferred-Gorae |
| REQ-GORAE-002 | Gul calls only Gorae public operations and never mutates Gorae-owned Dolgorae Runs directly. | Deferred-Gorae |
| REQ-GORAE-003 | Managed interactions expose only Gorae-defined summaries or escalations; Gul never resolves low-level Dolgorae interactions. | Deferred-Gorae |
| REQ-WRITER-004 | Same-controller handoff MAY be offered only when Dolgorae reports eligibility and MUST use its prepare/commit/cancel protocol. | Deferred-Handoff |
| REQ-DIRECT-010 | A supported write continuation from shared-readonly or an unsupported-transition reader MUST create a distinct threadless dedicated Run and Controller without changing the source. Preserve immutable lineage to the exact current terminal source Turn; no separate Acquire before its first write. | E4-T4 |
| REQ-DIRECT-017 | Before CreateWriteContinuation persist the exact key, source Run/terminal Turn, destination Controller/key, reason and normalized identity. Lost-response recovery replays that same request; Controller-matched ListRuns is secondary and Reconcile applies only after the destination Run is known. Never mint a replacement credential/key or mutate the source. | E4-T4 |
| REQ-CTRL-013 | A successor uses a fresh Controller/capability and generation 1, preserving source kind, subject_id and installation instance_id individually and the normalized principal. Reject cross-principal or changed-installation transfer and retain destination identity across retries. | E4-T4 |

REQ-WRITER-004 retains its original ID and meaning and is deferred, not superseded. Under ADR-0035 Gul policy binds a distinct Controller to every Direct Session/Run pair, so no two Gul-owned Runs share a Controller and the same-controller handoff precondition is unreachable in v0.1. Reactivation requires an accepted Controller-scope change. `Deferred-Handoff` is a deferred owner label, not a Roadmap task.

## 7. Current State ledger

Roadmap §8 `Release scope:` determines which owners need a release disposition. Earlier ledger entries retain the exact evidence scope of their original builds.

E16-T1..T16 are Completed at their recorded member scopes (including E16-T12's
bounded v2 diagnostics, startup leaf renewal, destructive migration 20 and
browser-v1/package retirement; E16-T13's prepared-v2 documentation and functional
check facade; E16-T14's actual-Gul integration/faults and lifecycle read-error
classification; E16-T15's structured diagnostic references, production
`conversation_retention_days` enforcement and security canaries; E16-T16's
amended usable-product qualification and remediation `fcf6e5f`; and Profile 2
audit fixes including schema v21 `pruned_workspace_usage`, `ListChangedFiles`,
`theme`, server-side Prompt History, 75 s `StartRun`/`CloseRun` timeouts,
30-day idle draft pruning and `EventProjectionVersion = 1` + 64/65-method
production admission). E16 is Completed at Phase 4 H4 closeout and requalified
on 2026-11-26 against final immutable EPIC-024 / TASK-098 H3 (`3d3355e8...`,
commit `4d69005f...`), final H4 (`9175b40a...` / `03d62d5d...`, pin commit
`3e8b7ef3...`), and Codex `0.172.0` (`>=0.172.0` creation floor) for
deterministic accountless native campaigns (`release-lifecycle`, 250-turn
`release-history`), U1/U2 in-place upgrade checks (`8fb6a357...` →
`3d3355e8...`), U3 unclassified `config.toml` digest-only isolation, and
bounded isolated real-account interactive approval verification (`effort="low"`
override vs `config.toml` default `high`, UI `ACCEPT_ONCE` command approval
HTTP 200, restart/reconnect, follow-up, normal UI Close, 40-record audit chain,
0 processes) (`docs/implementation-memo.md` and the promoted H4 evidence package
`9175b40a.../manifest.json`; prior `8fb6a357...` / `b9d1750e...` and
intermediate `819dd50c...` / `bfac15c3...` evidence remain preserved
historically). Dolgorae Gate C (`EPIC-024` `TASK-098`), Gate D handoff,
authority promotion, publication/installation, and suspended
performance/physical-device checkpoints remain separate.

E15 and retained T1..T4/T21 are Completed for the contract/foundation scope.
The [H2 handoff](handoffs/E15-H2.md) records the accepted package and its limits.
Under ADR-0057, E16 owns the remaining product and live/device/fault/security/
deployment qualification. Earlier component entries retain their accepted
verification scope and historical E15 allocations; the bridge in Section 1.1
and the canonical roadmap govern current ownership.

E2-T0 pins the qualified published v0.1.3 artifact and matching immutable
consumer inputs in `contract/dependency-lock.json`. Its isolated gateway check,
regenerated release drift and admission policy establish Current State for
REQ-CONSUMER-003 and REQ-RUNTIME-008 within the release identity and contract
boundary. E2-T1 adds the generated production transport and ordinary host
assembly described below. E2-T2 implements protected carrier storage and
verified adoption; actual session-action acceptance remains E2-T3-owned.

E2-T1 supplies a verified executable copy, a private supervised
Unix gateway, protocol-zero negotiation, fresh request UUIDs and one shared
gRPC channel for the 27-method consumer port. Published-artifact checks cover
restart, collision refusal, changed selection rejection and ordinary authenticated
host profile/diagnostic reads. Missing or incompatible providers and transport
loss preserve local presentation/files while Submit remains rejected. Transport
fixtures check read single-flight, cancellation, typed close errors and enum/
optional-data handling. The gateway and host are implemented. End-to-end
session action acceptance remains E2-T3-owned.
E15 retains supported-device, fault/security and deployment qualification.
E2-T1's correction verifies REQ-RUNTIME-017 through delayed public readiness,
stalled published startup, bounded unary drain and owned-child grace-expiry
fixtures. The published-host loss checks also confirm that subject-scoped
local session and pending-creation lists remain readable without a provider
probe. Actual creation and recovery mutations keep their live gates.
Fresh race, serial and published Go checks and independent correction review
accept this scope. The complete E2 re-audit and second independent review
confirm its integration seams.

E2-T2 implements `internal/controller` beneath the advertised home-root/client
layout. Schema-v1 files have trusted installation/account identity and fresh
32-byte capabilities; SQLite schema 10 retains public identity, generation,
file identity and allocation/removal state. Every protected generated RPC
revalidates its carrier after acquiring transport capacity. A trusted host hook
verifies an existing Run before atomic adoption and refreshes its dependent
projections. Exact root/launch property names are required. The common refresh
path checks pending Controller Interaction Cards before marking them fresh,
including after reconnect or runtime reassembly.
Published v0.1.3 checks use an upstream native fake app-server and
real files/public gRPC for StartRun, verification, matching adoption and
foreign-Controller/capability/generation refusal. Local race, containment,
mode/type/schema, migration and persistence checks cover the storage boundary.
E2-T2 is complete for its carrier/adoption scope. E2-T3 accepts the ordinary
authenticated host's published-provider session actions with permitted native
fakes: explicit creation and sequential access, guarded image/effort input,
Interaction, separate Primary Interrupt, paged history, public results/artifacts
and aggregate Close with retained reads after host restart. Tokenless ambiguity
never authorizes replay. E15 retains live and broader fault/device/deployment
qualification. The complete E2 audit and second independent review confirm
this accepted published-provider/native-fake scope.

Earlier component entries retain the verification scope accepted at their task
completion. Their "unmounted" and "disabled" route labels describe that earlier
scope, not the current host route inventory. References to later work in those
component entries also describe their task-completion checkpoint; current status
follows this opening summary and the roadmap. The E8-T3 host now mounts AuthService
and all eight completed feature handlers behind shared authentication, with
runtime ports unavailable by default. E14-T1 adds Diagnostics as
the ninth feature route, checked-port assembly, and authenticated core/browser/
native acceptance with stateful fakes. E2 completes released-provider integration
with permitted native fakes; E15 retains live, device, fault/security and deployment
qualification. Architecture Section 19 and
`internal/host/composition.go` describe the current host composition.

The injected provider remains a contract-derived stateful fake. Production
commands do not import acceptance fixtures and keep runtime ports unavailable
unless the configured E2 runtime supplies the released provider. E2-T0/T1/T2/T3
qualify that published-provider transport, carriers and assembled session actions
with permitted native fakes. E15 retains live, deployment and device qualification.
E14-T1 and E14 are Completed for this assembled fake-provider scope.

E1-T1 through E1-T5 establish the delivery-independent Go core, one checked
React bundle, declared but disabled browser API, isolated SQLite repositories,
and a Wails shell foundation using the shared asset-delivery boundary. They do
not promote E14-owned REQ-HOST-001/002 or implement a listener, enabled browser
API, production persistence lifecycle, provider adapter, product route, or
production authentication. Those E1 component limits are historical;
the E8-T3 host provides verified authenticated Wails attachment; its isolated host and delivery scope is accepted.
E12-T1 has accepted the immutable consumer contract and generated tooling
boundary; later Tasks still own the remaining product behavior. Former
E12-T2/T3 are Retired without implementation evidence.
E13-T1 adds an independently tested scenario provider over the frozen port;
assembled application behavior and a live provider remain future work.
E3-T1 adds fake-scoped Workspace registration and revalidation through an
unmounted authenticated handler; it does not enable a product route or qualify
the released provider.
E3-T2 adds subject-scoped Workspace and Direct Session display metadata and
navigation with local-only mutations. Its typed handlers remain unmounted.
E3-T3 adds fake-scoped Primary bindings and passive aggregate reads. It does
not create Runs, register a product route, or enable whole-session close.
E3-T4 adds fake-scoped global Profile launch selection, unmounted catalog and
configuration handlers, and the shared read-only consent boundary. It creates
no Run or Controller carrier.
E4 adds typed event delivery, Controller Interaction handling, shared action
eligibility and bounded history/result/artifact reads. Its 41 requirements are
accepted against checked provider fakes and isolated browser components; live
provider qualification and authenticated product assembly remain with
their named later owners. E5-T1 adds whole-session close, explicit recovery,
typed provider health and bounded restart policy against injected components.
Its nine requirements are accepted at the same fake/component boundary.
E5-T2 adds provider and browser reconnect coordination, startup convergence,
and stamp gating against controlled fakes. E5-T3 adds operation-specific replay
and uncertainty handling against checked provider fakes. Both remain unmounted;
assembled UI and live-provider qualification remain future work.
E6-T1 adds a local, read-only FileService guard over subject-scoped verified
Workspace attachments and one unmounted typed inspection handler. Its accepted
scope is isolated root access; preview, Git, watcher and assembled product
surfaces remain with E6-T2/T3 and later integration owners.
E6-T2 adds bounded listing, text and raster preview, safe Markdown image
embedding, and source-only SVG at the same unmounted component boundary.
Working-tree reads may observe intermediate writer state. E6-T3 supplies fixed
`HEAD` comparison and invalidation; E7 supplies injected-client file-pane
navigation. Authenticated application assembly remains with E8/E14.
E6-T3 adds explicit refresh, a bounded host watcher, and fixed `HEAD` versus
Working Git review through unmounted FileService handlers. Git status, private
path denial, and typed degradation are accepted at this component boundary;
E7 supplies the injected-client pane; E8/E14 own authenticated delivery and
assembled application acceptance. E6-T1 established
the guard used by E6-T2/T3. E2-T3 completes the Submit-image handoff and scoped
cross-surface promotion of REQ-FILE-015 against the published provider with
permitted native fakes.
E7-T1 adds the responsive workspace, conversation and file panes with mobile
Sessions/Chat/Files navigation. The pane uses typed FileService reads, review
and explicit refresh. It preserves the directory and selected file while
switching panes and Workspaces. This is fake-client browser acceptance;
authenticated delivery remains with E8/E14.
E7-T2 adds provider-projected activity, pending Interaction cards, chronological
conversation, and a separate accepted-user Prompt History through injected typed
clients. Full originals use inline content or checked artifact reads. Close
requires fresh eligibility and explicit interruption consent; an ambiguous
response disables another request in the current view. External-action blockers
name the provider-side step and suppress an in-product retry. This is fake-client
browser acceptance, with no authenticated route or live provider.
E7-T3 guards the prompt draft and user-input card against composition-time
submission. The operator view keeps keyboard focus on the selected session,
linked Turn, and file navigation destination. Its controls have accessible
names and visible keyboard focus. These checks exercise injected clients and
browser fixtures; actual supported-device and assembled-product acceptance
remain with E15.

E8-T1 adds isolated host-authorized first-run setup, one stable password account,
bounded Argon2id storage and an injected setup form. Its accepted scope is the
account service, SQLite repository and browser component. E8-T2 supplies cookie
sessions and authenticated route assembly; native bootstrap and shared HTTPS
delivery are accepted within the isolated E8-T3 host and delivery scope.
Assembled-product and live-provider acceptance remain with E14 and E2/E15.

E8-T2 adds AuthService, durable browser sessions and shared Origin/CSRF/rate
protection for completed feature routes. Its accepted scope is the isolated
route assembly, checked browser auth mount and TLS/SQLite/component fixtures.
The ledger records REQ-AUTH-003/004 and transport-scoped REQ-AUTH-002 within that scope.
E8-T3 accepts native bootstrap and HTTPS host mounting; E14 and E2/E15 retain
assembled-product and live-provider acceptance.

Completed E15-T4 implements the read portions of ADR-0055 M1.2/M1.4/M1.5
and additive M1.7: isolated session actors, committed newest-first conversation
reads, typed resumable v2 events, verified originals, private migration backups
and a Korean read screen. The accepted Task keeps the shared authentication
and provider authority boundaries. Focused offline checks, the mandatory serial
gate and corrected-target Independent Review support this bounded Current State.
Mutation and live/device requirements remain with their later Task owners.

The optional final column records whole-v0.1 acceptance after the promotion rules and the Roadmap §8 release-scope rule are satisfied. Use `promoted: [decision](implementation-memo.md#anchor)`
for an accepted whole requirement. Historical three-column rows keep their
original component scope and have no whole-v0.1 disposition. In the Recommended
table, an approved exception uses
`accepted-incomplete: [decision](implementation-memo.md#anchor)`; its decision
records the remaining scope and Release-tier fallback. Empty cells grant no
acceptance. The release-readiness checker verifies these recorded prerequisites,
not the substantive decision or later Gates C/D and publication authority.

| Requirement | Accepted Current State | Evidence | v0.1 acceptance |
|---|---|---|---|
| REQ-HOST-001 | Authenticated delivery-independent core, shared TLS listener and SQLite run without Wails or a real provider | E14-T1; isolated assembled host, Chrome and serial checks; explicit stateful fake provenance |
| REQ-HOST-002 | One checked bundle serves authenticated Chrome and the native Wails/WebKit shell | E14-T1; real Chrome campaign and isolated native assembled check |
| REQ-API-001 | Generated application services share authentication, bounded Direct Session Submit and availability-only Diagnostics | E14-T1; assembled route, authentication, failure-path and serial drift checks; released-provider diagnostics remain E15-T19 |
| REQ-CONSUMER-004 | Real Gul core/browser pass assembled authentication, history/originals, approvals, results, close, files and restart/reconnect scenarios | E14-T1; checked stateful fakes and prebound Run; remaining live transport, credentials, session creation and deployment remain E2/E15 |
| REQ-HOST-005 | Exact Go toolchain with minimum-compatible non-Go host tools, exact project dependency and generator pins, and read-only host reporting | E0-T8; ADR-0054; `toolchain/versions.env`; checker fixtures; serial `make test` |
| REQ-AUTH-001 | Host-authorized one-use setup atomically retains or creates one stable subject, denies invalid grants and ambiguous data, and provides a username-free injected local setup form; account/service/component scope only | E8-T1; `internal/auth` and `internal/storage` race, grant, rollback and retained-identity tests; `frontend/browser/verify-setup.py`; completion source review |
| REQ-AUTH-002 | ADR-0013 bounded salted Argon2id, exact UTF-8 bounds, strict record decoding, constant-time verification, hashes-only persistence, input clearing and sanitized component errors; E8-T2 adds bounded UTF-8 transport buffers cleared on every exit and fixed typed delivery errors in isolated protected routes | E8-T1/T2; independent hash-cost vectors and malformed-record tests; reopen/backup plaintext scans; real Chrome component checks; serial `make test` and completion source review |
| REQ-AUTH-003 | Fixed seven-day digest-only server sessions, saved-subject login rotation and host-only Secure/HttpOnly/SameSite=Strict cookie; expiry, logout and revocation remove access and terminate idle streams in isolated authenticated delivery | E8-T2; auth/storage/API race tests, actual TLS stream and reopen fixtures, Bun expiry/logout/stream tests, Chrome component checks, serial `make test` and completion/correction source reviews |
| REQ-AUTH-004 | Exact HTTPS Origin/Host/custom-header and session-bound CSRF across completed feature routes, native-only setup permission, fixed process-local rate windows and body/concurrency bounds; E8-T3 mounts this boundary in the shared HTTPS host without live deployment qualification | E8-T2/T3; generated-route negative matrix, brute-force/window/body/loopback tests, malformed/duplicate cookie and missing/duplicate CSRF tests, serial `make test` and completion/correction source reviews |
| REQ-HOST-007 | Authenticated Wails starts the shared core or verifies an existing headless owner through protected state, pinned HTTPS and a fresh challenge; the real native probe adds no domain authority | E8-T3; singleton/attach and CLI lifecycle race fixtures; real Wails/WebKit pin, SIGTERM, trust-failure, initial-load deadline and popup checks; isolated native probe, full application acceptance remains E14 |
| REQ-HOST-009 | One protected stable lock per data directory, fixed listener port, verified existing owner and retained ownership/persistence until uncertain stop succeeds | E8-T3 historical fixtures; E16-T4 `internal/host/remote_stop_test.go` checks Core stop before inspection join, retained lock/SQLite on timeout and retry; prepare/unit and integration/end-to-end serial stages passed, with their original aggregate outcomes retained |
| REQ-HOST-010 | Render-only user launchd packaging, protected process/log locations, graceful isolated shutdown/restart, certificate recovery and actionable collision runbooks | E8-T3; launchd/log-permission and host/CLI restart/collision fixtures; `docs/operations.md`; actual login, upgrade and sleep/wake drills remain E15 qualification |
| REQ-NET-001 | Accepted E8-T3 host boundary; E16-T4 candidate scopes Funnel/Foreground proof to Gul and rejects any Funnel header with 403. Local use remains available when remote proof fails | E8-T3 historical fixtures; E16-T4 source checks and local browser functional verification completed under Master's current directive; live Serve/iPhone qualification remains unverified |
| REQ-NET-002 | Shared fixed-port HTTPS listener binds only IPv4 loopback and refuses collision without fallback | E8-T3; actual TLS host, collision, port and second-owner fixtures |
| REQ-NET-003 | Same checked browser/PWA bundle and protected Connect clients use HTTPS without mixed-content fallback | E8-T3; isolated actual Chrome HTTPS host and installed standalone PWA checks; live Tailscale/supported-device qualification remains E15 |
| REQ-NET-004 | E16-T4 admits matching canonical CLI/daemon versions >=1.102.4, validates Gul's root/background proxy and disjoint foreign routes including self-Serve reentry through verified node addresses, and uses 30 s background inspection with transient-only last-good proof <2 min on both monotonic and wall clocks. Inspected 1.102.4/1.104.2 sources serialize complete ServeConfig; closed decoding rejects new shapes, but cannot detect fields omitted by an uninspected future implementation; arbitrary DNS aliases and other applications' forwarding rules are not inspected | E8-T3 historical fixtures retained; E16-T4 source/checks and local browser functional verification completed under Master's directive; live Serve configuration and physical-device qualification remain unverified |
| REQ-UI-007 | Installed PWA refresh preserves only a safe presentation tab and re-reads authentication and navigation; service worker stores no responses and offline access fails closed | E8-T3; actual Chrome temporary installation, standalone refresh, fresh auth/navigation, logout and uninstall checks; full operator assembly remains E14 |
| REQ-RUNTIME-011 | Versioned public gRPC inventory, exact semantic-operation ownership, generated clients, descriptor-derived fake server, exhaustive maps, and separate Machine CLI fixture | E0-T7 historical digests recorded in the implementation memo; current live lock paths are E12-T1 evidence; contract validator; fake-server tests |
| REQ-RUNTIME-022 | Independently typed projection inputs, public enum/event inventory, convergence and fail-closed compatibility fixtures | E0-T7 historical digests recorded in the implementation memo; current live policy maps are E12-T1 evidence; conformance pin |
| REQ-CONSUMER-001 | Immutable TASK-053 consumer source, 36-method descriptor inventory, explicit 27-required/9-unavailable profile, generated clients/maps/fake transport, and close/sourceability fixtures; no runtime-support claim | E12-T1; dependency/generated locks; additive descriptor check; contract validator |
| REQ-CONSUMER-002 | Explicit deterministic stateful provider implementing all 27 required port methods with reset, clock, fault and stream controls; no production injection or fallback | E13-T1; `contract/scenario` port assertions and scenario tests; `make test` |
| REQ-WS-001 | Host picker and allowlist-relative remote registration reach one canonical attachment; no browser absolute-path input | E3-T1; `internal/workspace` and `internal/delivery/api` tests; `make test` |
| REQ-WS-003 | Attached Workspaces retain editable display names independent of directory basenames; favorite and hidden state persist locally | E3-T2; `internal/storage` and `internal/delivery/api` presentation tests; `make test` |
| REQ-WS-004 | Three independent Primary Runs remain separately bound and readable across two Workspaces without a Gul writer arbiter | E3-T3 scenario-backed concurrent session test; `make test` |
| REQ-WS-006 | Attachment revalidation verifies stored canonical root, inode, and provider identity before scoped use | E3-T1; moved-root and changed-ID fixtures; `make test` |
| REQ-WS-007 | Bootstrap inspection omits expected provider ID; subsequent revalidation sends the stored path and ID; no initialization call | E3-T1; recording fake provider fixture; `make test` |
| REQ-WS-008 | Removing a Workspace Entry deletes only Gul presentation, navigation and local bindings; provider Runs remain untouched | E3-T3 local removal and API tests; `make test` |
| REQ-WS-009 | Registration accepts a compatible inspected workspace and returns typed unavailable-workspace, profile, and Profile Server blockers without provisioning | E3-T1 fake-scoped blocker fixtures; E3-T4 fake-scoped launch Policy selection; `make test` |
| REQ-WS-010 | Symlink aliases collapse to one attachment; moved or replaced identity fails closed | E3-T1 canonicalization and revalidation fixtures; `make test` |
| REQ-WS-011 | Registration invokes inspection only and creates no Git worktree | E3-T1; inspected provider port and registration call graph; workspace and Git-metadata non-mutation fixture; `make test` |
| REQ-WS-012 | Host-loaded canonical allowlist bounds browsing; outside, traversal, symlink, and private-subtree probes fail with one typed selection error | E3-T1 containment fixtures; `make test` |
| REQ-FILE-001 | Local FileService inspection reads a saved verified Workspace root without a Turn or provider call; component scope, unmounted | E6-T1; isolated filesystem and API tests; serial `make test`; implementation memo |
| REQ-FILE-002 | The typed inspection API accepts only a Workspace Entry ID and normalized relative path, with no browser absolute path or provider identity; component scope, unmounted | E6-T1; generated API drift and negative request tests; serial `make test`; implementation memo |
| REQ-FILE-003 | The shared guarded accessor rechecks the root identity, resolves in-root symlinks through anchored descriptors, and rejects escape or replacement before reading; component scope, unmounted | E6-T1; isolated root, nested symlink, alias, replacement and API tests; serial `make test`; implementation memo |
| REQ-FILE-004 | Directory listing reads one bounded page and exposes continuation without materializing the tree; component scope, unmounted | E6-T2; large-directory page fixture; serial `make test`; implementation memo |
| REQ-FILE-005 | UTF-8 source preview is inert and highlights known keywords; binary text falls back and invalid-byte directory names return a typed error without an alias; component scope, unmounted | E6-T2; Go and React preview fixtures; serial `make test`; implementation memo |
| REQ-FILE-006 | Text preview caps bytes at 256 KiB and lines at 4,000 with a visible truncation marker; component scope, unmounted | E6-T2; over-limit fixtures; serial `make test`; implementation memo |
| REQ-FILE-007 | PNG, JPEG, WebP and GIF previews pass MIME, byte and dimension checks before inert data-image rendering; component scope, unmounted | E6-T2; image fixtures and oversize fallback; serial `make test`; implementation memo |
| REQ-FILE-008 | ADR-0018 source-only SVG is escaped in the preview component; component scope, unmounted | E6-T2; active SVG fixture; serial `make test`; implementation memo |
| REQ-FILE-012 | Markdown is rendered through an HTML-free allowlist; at most eight same-working-revision raster assets pass the guarded FileService accessor and external or private references remain literal; component scope, unmounted | E6-T2; Markdown asset and external/private fixtures; serial `make test`; implementation memo |
| REQ-FILE-009 | Explicit refresh invalidates retained directory pages and increments a Workspace revision without a provider call; component scope, unmounted | E6-T3; cursor invalidation test; serial `make test`; implementation memo |
| REQ-FILE-010 | FileService review APIs expose reads and invalidation only; no file mutation API exists; component scope, unmounted | E6-T3; API surface review; serial `make test`; implementation memo |
| REQ-FILE-011 | Contained Git status reports direct and ancestor changes, staged/unstaged flags, and color plus text labels; private paths are filtered; component scope, unmounted | E6-T3; Git fixture and React status test; serial `make test`; implementation memo |
| REQ-FILE-013 | Fixed `HEAD` and Working text, Markdown, and raster revisions render side by side or through an explicit narrow-screen switch, including missing and rename cases; component scope, unmounted | E6-T3; revision fixture and React comparison test; serial `make test`; implementation memo |
| REQ-FILE-014 | Non-Git, unborn `HEAD`, and unavailable Git return typed degradation while retaining Working preview; component scope, unmounted | E6-T3; degradation fixture; serial `make test`; implementation memo |
| REQ-FILE-016 | Root-scoped host watcher bounds node count, scan count, queue depth, and coalescing interval; private events do not invalidate; component scope, unmounted | E6-T3; watcher isolation and limit tests; serial `make test`; implementation memo |
| REQ-UI-001 | Three responsive workspace/session, conversation and file panes render from injected typed clients; authenticated product route remains disabled | E7-T1/T2; Chrome layout and activity fixtures; iPhone Safari layout observation; `make test`; implementation memo |
| REQ-UI-002 | Small screens expose Sessions, Chat and Files top-level controls and preserve workspace/file navigation context | E7-T1; Chrome iPhone-size navigation fixture; iPhone Safari layout observation; implementation memo |
| REQ-UI-003 | Selected-session navigation shows typed provider, activity, writer, policy, assurance and pending-request state, including the mobile header | E7-T2; integrated Chrome mobile activity fixture; `make test` typecheck; implementation memo |
| REQ-UI-004 | Explorer, preview and fixed-revision comparison retain the current directory and selected file across pane and Workspace changes | E7-T1; Chrome file navigation and degradation fixture; `make test` typecheck and bundle drift only; implementation memo |
| REQ-UI-006 | Pending Interaction cards precede passive activity and conversation, with the card visible in the checked mobile viewport | E7-T2; Chrome mobile priority fixture; implementation memo |
| REQ-UI-008 | Primary injected-client flows use semantic controls, named actions, visible focus, and destination focus after session, Turn, and file navigation | E7-T3; real Chrome desktop/tablet/phone keyboard and accessibility fixture; macOS Safari accessibility observation; implementation memo |
| REQ-UI-009 | Typed workspace, Profile, Controller, provider-root, and incompatibility blockers have distinct safe explanations | E7-T2; typed-error unit and Chrome fixtures; implementation memo |
| REQ-UI-010 | External-action blockers name the provider-side repair and suppress in-product retry; ambiguous close is distinct and cannot be resubmitted in the same view | E7-T2; typed-error and Chrome negative fixtures; implementation memo |
| REQ-OUT-001 | Current activity and aggregate pending approvals come from GetExecutionState; navigation request count comes from ListPending and shows Unavailable when that read fails | E7-T2; Chrome activity and degradation fixtures; implementation memo |
| REQ-OUT-002 | Final assistant content is fetched from the provider-backed history projection and reloaded after refresh; browser memory holds presentation only | E7-T2; Chrome original-and-refresh fixture; artifact digest test; implementation memo |
| REQ-OUT-004 | Normal conversation renders bounded human/assistant previews and interaction titles; command arguments appear only in the separate Interaction card | E7-T2; Chrome conversation and card fixture; implementation memo |
| REQ-OUT-006 | Prompt draft and user-input card retain Korean text and block submission during composition or a suspected commit Enter; a button action after input blur can recover a missing composition-end event. A deliberate Enter within 250 ms of a non-Enter commit may require a second Enter; explicit button submission sends once | E7-T3; real Chrome synthetic composition fixture for both commit orders at desktop size and Chrome order at tablet/phone sizes; serial guard state tests; implementation memo. Native Safari composition remains for E15-T20 |
| REQ-OUT-007 | Chronological provider page order survives refresh and continuation without identity duplication | E7-T2; Chrome refresh and pagination fixture; implementation memo |
| REQ-PROMPT-001 | Accepted user-only Prompt History shows distinct IDs for same-text inputs, ordinals, provider times, full originals and linked Turn navigation | E7-T2; Chrome history fixture; artifact digest test; implementation memo |
| REQ-DIRECT-001 | Each locally accepted Primary Run has one persisted subject-scoped Direct Session binding; three Runs list and reopen without a Codex thread field | E3-T3 scenario-backed binding and SQLite reopen test; `make test` |
| REQ-DIRECT-003 | Permanent shared read-only launch requires an explicit lane choice, visible warning and acknowledgement before configuration check | E3-T4 React selection, authenticated handler and domain tests; `make test` |
| REQ-DIRECT-007 | Direct Session name, favorite, archive and last navigation selection are subject-scoped SQLite presentation; offline actions invoke no provider method | E3-T2; restart, isolation and offline handler tests; `make test` |
| REQ-DIRECT-009 | Global Profile catalog projects compatibility, models, lanes, maximum assurance, capability summary and runtime version; unsupported choices are blocked | E3-T4 pinned-contract adapter, browser validator and UI tests; `make test` |
| REQ-DIRECT-015 | Specialist parent links provide typed observer-only status; aggregate counts and state come only from authorized GetOrchestratedSession | E3-T3 scenario Specialist and wrong-Controller fixtures; `make test` |
| REQ-DIRECT-019 | Checked GetRun configuration refreshes the local Primary projection on bind, rediscovery and reopen, including profile, purpose, model, effort, capabilities and instruction identity | E3-T3 provider-overrides-cache and reopen fixtures; `make test` |
| REQ-SESSION-003 | Authorized GetOrchestratedSession supplies aggregate identity, revision, policy, counts and recovery; non-session roots and unavailable reads cannot become an empty or completed aggregate | E3-T3 scenario-backed provider adapter and browser read tests; `make test` |
| REQ-DIRECT-006 | Shared typed Pause, Resume, Interrupt, Recover, Reconcile and aggregate Close eligibility with explicit owned-work interruption consent; fake/component scope, unmounted | E4-T3; `internal/action`, storage/API and React tests; serial `make test`; Chrome action fixture; implementation memo |
| REQ-DIRECT-013 | First WRITE admission and typed writer conflict remain distinct from ambiguous outcomes; fake/component scope, unmounted | E4-T3; `internal/action`, storage/API and React tests; serial `make test`; Chrome action fixture; implementation memo |
| REQ-DIRECT-014 | Unsupported or unverified transitions preserve fixed source access and return an unsupported blocker; fake/component scope, unmounted | E4-T3; `internal/action`, storage/API and React tests; serial `make test`; Chrome action fixture; implementation memo |
| REQ-DIRECT-016 | Threadless direct Acquire is rejected before RPC; the exact initial policy admits an eligible first SubmitTurn WRITE; fake/component scope, unmounted | E4-T3; `internal/action`, storage/API and React tests; serial `make test`; Chrome action fixture; implementation memo |
| REQ-WRITER-001 | Writer presentation uses checked provider authority, generation, policy, lane, assurance, owner and blocker projections; fake/component scope, unmounted | E4-T3; `internal/action`, storage/API and React tests; serial `make test`; Chrome action fixture; implementation memo |
| REQ-WRITER-003 | Acquire and Release re-evaluate shared backend eligibility, invoke once and display the accepted projection behind a fresh-read barrier; fake/component scope, unmounted | E4-T3; `internal/action`, storage/API and React tests; serial `make test`; Chrome action fixture; implementation memo |
| REQ-WRITER-005 | External ownership is visible with no takeover or local authority transfer; fake/component scope, unmounted | E4-T3; `internal/action`, storage/API and React tests; serial `make test`; Chrome action fixture; implementation memo |
| REQ-WRITER-007 | Release and later Acquire remain separate with an explicit unowned window and provider-reported competition; fake/component scope, unmounted | E4-T3; `internal/action`, storage/API and React tests; serial `make test`; Chrome action fixture; implementation memo |
| REQ-WRITER-008 | Exactly 19 flags use fresh typed facts and independent aggregate state; pending local calls block recovery even alongside unknown attempts; fake/component scope, unmounted | E4-T3; `internal/action`, storage/API and React tests; serial `make test`; Chrome action fixture; implementation memo |
| REQ-INTERACT-005 | Six Interaction outcomes have distinct component and browser presentations; fake/component scope, unmounted | E4-T3; `internal/action`, storage/API and React tests; serial `make test`; Chrome action fixture; implementation memo |
| REQ-PROMPT-004 | Active-Turn prompts remain drafts and require explicit submission after fresh eligibility; interruption consent begins unchecked; fake/component scope, unmounted | E4-T3; `internal/action`, storage/API and React tests; serial `make test`; Chrome action fixture; implementation memo |
| REQ-DIRECT-008 | Controller-authorized timeline and fresh Run snapshots reconstruct all five kinds with stable Gul identities and a bounded non-authoritative metadata cache; fake/component scope, unmounted | E4-T5; `internal/history`, checked provider/API and renderer tests; serial `make test`; Chrome artifact fixture; implementation memo |
| REQ-OUT-008 | Required timeline and artifact capabilities reject missing or incompatible negotiation before history reads; fake/component scope, unmounted | E4-T5; `internal/history`, checked provider/API and renderer tests; serial `make test`; Chrome artifact fixture; implementation memo |
| REQ-OUT-009 | Negotiated and local artifact bounds, exact metadata/chunk/length/SHA-256 verification and authorized rereads precede byte delivery; fake/component scope, unmounted | E4-T5; `internal/history`, checked provider/API and renderer tests; serial `make test`; Chrome artifact fixture; implementation memo |
| REQ-OUT-010 | Allowlisted Markdown renders active syntax and path-shaped strings as inert text without external resource loads; fake/component scope, unmounted | E4-T5; `internal/history`, checked provider/API and renderer tests; serial `make test`; Chrome artifact fixture; implementation memo |
| REQ-PROMPT-002 | Accepted human originals retain Unicode and line endings across bounded pages, replaced service instances, SQLite reopen and session closure; fake/component scope, unmounted | E4-T5; `internal/history`, checked provider/API and renderer tests; serial `make test`; Chrome artifact fixture; implementation memo |
| REQ-PROMPT-003 | Separate identical submissions retain distinct stable IDs; exact replay and concurrent reconstruction preserve one entry per accepted item; fake/component scope, unmounted | E4-T5; `internal/history`, checked provider/API and renderer tests; serial `make test`; Chrome artifact fixture; implementation memo |
| REQ-SESSION-004 | Public result discovery preserves fixed publication scope, Primary artifact ownership and stable result/artifact references after reopen and closure; fake/component scope, unmounted | E4-T5; `internal/history`, checked provider/API and renderer tests; serial `make test`; Chrome artifact fixture; implementation memo |
| REQ-WRITER-002 | WRITE presentation requires active authority and verified effective write policy; each write requires explicit intent; fake/component scope, unmounted | E4-T1; observation, storage, event API and writer presentation behavior and race tests; serial `make test`; implementation memo |
| REQ-PROJ-002 | Provider cursors and Gul delivery sequences use separate types and independent replay boundaries; fake/component scope, unmounted | E4-T1; observation, storage, event API and writer presentation behavior and race tests; serial `make test`; implementation memo |
| REQ-PROJ-003 | Bound provider/Run identity, cursor, delivery sequence and correlation survive event commit and replay; fake/component scope, unmounted | E4-T1; observation, storage, event API and writer presentation behavior and race tests; serial `make test`; implementation memo |
| REQ-PROJ-009 | Observation checkpoints distinguish validated and projection-committed cursors; rollback and reopen preserve replay safety; fake/component scope, unmounted | E4-T1; observation, storage, event API and writer presentation behavior and race tests; serial `make test`; implementation memo |
| REQ-PROJ-011 | The checked event adapter requests minimal projection and emits payload-free allowlisted invalidations; fake/component scope, unmounted | E4-T1; observation, storage, event API and writer presentation behavior and race tests; serial `make test`; implementation memo |
| REQ-PROJ-012 | One shared provider admits at most eight streams with deterministic priority, stable ties and demotion hysteresis; fake/component scope, unmounted | E4-T1; observation, storage, event API and writer presentation behavior and race tests; serial `make test`; implementation memo |
| REQ-PROJ-015 | Subscription metadata tracks generation, connection, heartbeat, snapshot refresh and reconnect attempts across lifecycle changes; fake/component scope, unmounted | E4-T1; observation, storage, event API and writer presentation behavior and race tests; serial `make test`; implementation memo |
| REQ-PROJ-016 | Generated typed envelopes pass identity, stamp, variant and binding checks before transactional invalidation and delivery allocation; fake/component scope, unmounted | E4-T1; observation, storage, event API and writer presentation behavior and race tests; serial `make test`; implementation memo |
| REQ-PROJ-017 | Bounded per-Run queues, coalescing and typed slow-consumer handling isolate streams and unary mutations; fake/component scope, unmounted | E4-T1; observation, storage, event API and writer presentation behavior and race tests; serial `make test`; implementation memo |
| REQ-PROJ-018 | Exhaustive generated event mapping preserves every mandatory aggregate invalidation and refresh; stale projections cannot grant actions; fake/component scope, unmounted | E4-T1; observation, storage, event API and writer presentation behavior and race tests; serial `make test`; implementation memo |
| REQ-API-003 | Unmounted authenticated ConnectRPC streaming uses independent Gul delivery replay and bounded snapshot fallback; fake/component scope, unmounted | E4-T1; observation, storage, event API and writer presentation behavior and race tests; serial `make test`; implementation memo |
| REQ-INTERACT-001 | Observer pending summaries become payload-free client invalidations; fresh authorized reads supply actionable cards; fake/component scope, unmounted | E4-T2; interaction, checked provider, storage, API and React behavior and race tests; serial `make test`; implementation memo |
| REQ-INTERACT-002 | Current subject/session/Workspace and Controller identity/generation guard every sensitive card read; fake/component scope, unmounted | E4-T2; interaction, checked provider, storage, API and React behavior and race tests; serial `make test`; implementation memo |
| REQ-INTERACT-003 | Typed card allowlists exclude raw provider payloads, private paths and unrelated sensitive fields; fake/component scope, unmounted | E4-T2; interaction, checked provider, storage, API and React behavior and race tests; serial `make test`; implementation memo |
| REQ-INTERACT-004 | Normalized one-shot resolution treats receipts as status and refreshes authoritative state before presenting the outcome; fake/component scope, unmounted | E4-T2; interaction, checked provider, storage, API and React behavior and race tests; serial `make test`; implementation memo |
| REQ-INTERACT-006 | Competing clients converge through provider acceptance and subsequent reads without local exactly-once claims; fake/component scope, unmounted | E4-T2; interaction, checked provider, storage, API and React behavior and race tests; serial `make test`; implementation memo |
| REQ-INTERACT-007 | Each supported card requires its typed command/path, reason, scope and decision context; fake/component scope, unmounted | E4-T2; interaction, checked provider, storage, API and React behavior and race tests; serial `make test`; implementation memo |
| REQ-INTERACT-008 | Every advertised Interaction kind is classified; unknown or mismatched variants fail closed; fake/component scope, unmounted | E4-T2; interaction, checked provider, storage, API and React behavior and race tests; serial `make test`; implementation memo |
| REQ-INTERACT-009 | Gul cards merge matching observer and Controller projections after typed payload, stamp and size validation; fake/component scope, unmounted | E4-T2; interaction, checked provider, storage, API and React behavior and race tests; serial `make test`; implementation memo |
| REQ-INTERACT-010 | Protected responses remain bounded in-memory one-shot bodies; response loss triggers fresh reads and explicit re-entry, with no persistence or replay; fake/component scope, unmounted | E4-T2; interaction, checked provider, storage, API and React behavior and race tests; serial `make test`; implementation memo |
| REQ-INTERACT-011 | Event summaries never substitute for a fresh Controller-authorized decision payload; fake/component scope, unmounted | E4-T2; interaction, checked provider, storage, API and React behavior and race tests; serial `make test`; implementation memo |
| REQ-INTERACT-012 | Selected payloads and outgoing responses honor negotiated limits plus exact local 8 MiB and 64 KiB caps; fake/component scope, unmounted | E4-T2; interaction, checked provider, storage, API and React behavior and race tests; serial `make test`; implementation memo |
| REQ-PROJ-013 | Independent bounded observer polling covers every non-live Run and publishes invalidations without advancing event checkpoints; fake/component scope, unmounted | E4-T2; interaction, checked provider, storage, API and React behavior and race tests; serial `make test`; implementation memo |
| REQ-RUNTIME-009 | Typed provider health preserves disconnected, incompatible, busy and degraded states with explicit stale snapshots; fake/component scope, unmounted | E5-T1; session, checked provider, API and ProviderStatus tests; serial `make test`; implementation memo |
| REQ-RUNTIME-012 | Recover/Reconcile require advertised methods and a matching typed provider instruction; fake/component scope, unmounted | E5-T1; capability, evaluator and close-coordinator tests; serial `make test`; implementation memo |
| REQ-RUNTIME-018 | Injected supervisor enforces jittered backoff, rolling start budget, stable reset and terminal blockers; fake/component scope, unmounted | E5-T1; fake-clock restart tests; serial `make test`; implementation memo |
| REQ-CTRL-008 | Missing or invalid backend Controller binding remains a typed blocker before dispatch; fake/component scope, unmounted | E5-T1; credential and authorization tests; serial `make test`; implementation memo |
| REQ-WRITER-006 | Independent Writer refresh preserves retained owner/generation and native stamp on uncertainty; fake/component scope, unmounted | E5-T1; Writer adapter and refresh-cache failure tests; serial `make test`; implementation memo |
| REQ-REC-005 | Uncertain compatibility, identity, credential, policy or state blocks mutation admission; fake/component scope, unmounted | E5-T1; checked adapter and evaluator failure tests; serial `make test`; implementation memo |
| REQ-REC-007 | Retained unknown attempts resolve only through agreeing authoritative observations without retransmission; fake/component scope, unmounted | E5-T1; loss, cancellation, persistence-failure and reopen tests; serial `make test`; implementation memo |
| REQ-REC-010 | Recovery consumes only the immediate Run; each dependent aggregate requires its own read and bounded artifact verification; fake/component scope, unmounted | E5-T1; refresh, transaction rollback and invalidation-race tests; serial `make test`; implementation memo |
| REQ-SESSION-002 | Root-only whole-session close requires interrupt consent, stable opaque correlation and whole-aggregate confirmation; fake/component scope, unmounted | E5-T1; checked scenario, concurrent attempt, storage and API tests; serial `make test`; implementation memo |
| REQ-RUNTIME-019 | Reconnect keeps durable Run identity, resumes from committed cursors and leaves in-flight mutations unresolved; fake/component scope, unmounted | E5-T2; controlled restart, stream, storage and convergence tests; serial `make test`; implementation memo |
| REQ-PROJ-001 | Provider aggregate caches become stale on reopen or loss and require fresh independent reads; fake/component scope, unmounted | E5-T2; storage reopen and reconnect tests; serial `make test`; implementation memo |
| REQ-PROJ-004 | Browser delivery replay or snapshot fallback follows current state reads without invoking provider mutations; fake/component scope, unmounted | E5-T2; browser replay and snapshot tests; serial `make test`; implementation memo |
| REQ-PROJ-014 | Terminal, shutdown, slow-consumer and transport stream ends retain distinct recovery paths; fake/component scope, unmounted | E5-T2; stream lifecycle and sibling-isolation tests; serial `make test`; implementation memo |
| REQ-PROJ-019 | Persisted aggregate stamps, invalidation floors and verified timeline heads gate action convergence; fake/component scope, unmounted | E5-T2; persistence, race and rollback tests; serial `make test`; implementation memo |
| REQ-REC-002 | Browser reconnection refreshes presentation and bounded delivery without replaying a provider mutation; fake/component scope, unmounted | E5-T2; reconnect and delivery tests; serial `make test`; implementation memo |
| REQ-REC-003 | Transient connectivity loss keeps Run identity and distinguishes stale from terminal state; fake/component scope, unmounted | E5-T2; startup and recovery fixtures; serial `make test`; implementation memo |
| REQ-REC-006 | Startup mutation gate requires compatibility, snapshots, convergence and observation admission; fake/component scope, unmounted | E5-T2; failure-path and admission tests; serial `make test`; implementation memo |
| REQ-DIRECT-018 | Mutation policy inventory defines deadlines, retry, uncertainty, reconciliation and final projection; fake/component scope, unmounted | E5-T3; architecture Section 6.3, checked adapter and mutation fault tests; serial `make test`; implementation memo |
| REQ-DIRECT-020 | StartRun persists its key, Controller and credential reference, Workspace and semantic identity before dispatch; exact replay and Controller-matched secondary reconciliation; fake/component scope, unmounted | E5-T3; orphan-file, response-loss, restart and checked adapter tests; serial `make test`; implementation memo |
| REQ-REC-008 | Faulted mutation paths preserve one upstream effect or an unresolved attempt across loss, restart, browser retry, event gaps and compatibility drift; fake/component scope, unmounted | E5-T3; mutation, storage and API fault tests; serial `make test`; implementation memo |
| REQ-REC-009 | Non-secret attempts persist before provider calls and block conflicting effects until verified resolution; fake/component scope, unmounted | E5-T3; migration, atomic Begin, reopen and protected-response tests; serial `make test`; implementation memo |
| REQ-REC-011 | StartRun uses bounded owner-only exact replay, expiry and Controller-matched reconciliation; SubmitTurn remains memory-only and protected/tokenless operations do not replay; fake/component scope, unmounted | E5-T3; replay, adapter, retention, canary and restart tests; serial `make test`; implementation memo |
| REQ-API-002 | Unary Writer browser retry cannot send again after an uncertain tokenless response; fake/component scope, unmounted | E5-T3; browser API loss and retry test; serial `make test`; implementation memo |
| REQ-PROMPT-005 | Pending and unknown SubmitTurn attempts remain separate from accepted history; missing pages and matching text never authorize resend; fake/component scope, unmounted | E5-T3; checked adapter and process-exit tests; serial `make test`; implementation memo |
| REQ-HOST-008 | Ordinary authenticated headless host composes the checked browser, released Dolgorae gateway, projections and guarded FileService without Wails; published-provider/native-fake scope | E2-T3; published Go and complete Chrome campaigns, shared CLI/host lifecycle checks, serial `make test`; combined command invocation remains unqualified under [E2-FB-001](deferred-feedback.md); implementation memo |
| REQ-RUNTIME-007 | Mutations retain operation-specific idempotency, revision/generation fences and durable tokenless no-replay handling; published-provider/native-fake scope | E2-T3; checked adapters, durable attempt/reopen/concurrency race tests and published receipt-loss campaigns; implementation memo |
| REQ-DIRECT-002 | Explicit orchestration launch and named Policy create a parentless Primary with protected interactive-client carrier and a required public aggregate | E2-T3; ordinary host creation and exact Start recovery through published Go/browser campaigns; implementation memo |
| REQ-DIRECT-004 | Explicit READ/WRITE, checked image detail/effort and durable operation labels reach the published provider under fresh authority; unsupported requests fail closed | E2-T3; published sequential access, image/effort and refusal checks; serial and race checks; implementation memo |
| REQ-DIRECT-005 | Protected Submit and separate consented Primary Interrupt delegate Turn acceptance/lifecycle to Dolgorae; uncertainty retains drafts/session and never replays a tokenless attempt | E2-T3; captured-Turn persistence/reopen/terminal-correlation tests and complete published Chrome campaign; implementation memo |
| REQ-DIRECT-011 | Workspace-relative image references pass resolved-path, format/detail/size and current Workspace checks before owner-only provider handoff | E2-T3; filesystem/API refusal fixtures and published image/detail/effort acceptance; implementation memo |
| REQ-DIRECT-012 | Browser labels carry no provider authority; trusted backend bindings reconstruct typed Run/Turn/Controller/revision references for each protected call | E2-T3; authenticated handlers, checked adapter authority/refusal tests and published protected-call campaigns; implementation memo |
| REQ-FILE-015 | Listing, preview, Markdown, Submit images and Git review deny resolved provider-private descendants and aliases; only the non-expandable denied node is presented | E6 guarded-accessor/consumer fixtures and E2-T3 image handoff, nested-alias refusal and published acceptance; serial `make test`; implementation memo |
| REQ-SESSION-001 | Interactive-client creation requires parentless direct-interactive StartRun, explicit settings, orchestration launch and named Policy; no low-level fallback | E2-T3; published creation/aggregate checks, exact reconciliation and duplicate-allocation refusal; implementation memo |

## 8. Explicit v0.1 non-goals and limitations

Gul v0.1 does not provide an LLM; direct App Server integration; Codex thread/Turn authority; a local writer lock; background-process containment; Gul-owned independent-agent orchestration; Gorae Mission/Task/Workflow semantics; arbitrary plugins; a marketplace; a generic multi-provider LLM abstraction; public internet exposure; multi-user accounts; native mobile apps; automatic Git worktrees; browser file editing; a browser PTY; reasoning display; atomic writer handoff between Direct Sessions; a Gul-side writer queue or reservation; or parallel writers in one Workspace. A brokered child remains provider-owned and observer-only in Gul under REQ-DIRECT-015. Human prompt queue/steering, direct Podway manipulation, and first-release write continuation/delete are excluded.

Gul leaves Dolgorae execution and provider configuration to Dolgorae. The historical Controller recovery procedure under REQ-CTRL-009 applies to the retired consumer. The `.dolgorae` provider-private subtree, including user-tracked provider policy files, is intentionally unavailable through Gul FileService and Git review.

The cockpit scope excludes a generic proxy, a shared tool database, a central
ID authority and direct access to private tool state. Gul cannot edit or
advance Podway, start or cancel Gaori runs or Mulgae reviews remotely, or
expose an operation outside interface §10.

## 9. Requirement migration and supersession appendix

Each former requirement has exactly one disposition. `Modify` retains its stable ID and user-visible intent. `Supersede` retires the ID and names a fresh replacement or external owner.

| Old ID | Disposition | Destination or owner |
|---|---|---|
| REQ-HOST-001 | Modify | REQ-HOST-001 |
| REQ-HOST-002 | Keep | REQ-HOST-002 |
| REQ-HOST-003 | Keep | REQ-HOST-003 |
| REQ-HOST-004 | Supersede | Dolgorae; REQ-RUNTIME-005 |
| REQ-HOST-005 | Modify | REQ-HOST-005 and REQ-HOST-006 |
| REQ-AUTH-001 | Keep | REQ-AUTH-001 |
| REQ-AUTH-002 | Keep | REQ-AUTH-002 |
| REQ-AUTH-003 | Keep | REQ-AUTH-003 |
| REQ-AUTH-004 | Keep | REQ-AUTH-004 |
| REQ-NET-001 | Keep | REQ-NET-001 |
| REQ-NET-002 | Keep | REQ-NET-002 |
| REQ-NET-003 | Keep | REQ-NET-003 |
| REQ-WS-001 | Modify | REQ-WS-001 and REQ-WS-007 |
| REQ-WS-002 | Supersede | REQ-WS-006, REQ-WS-007, REQ-WS-010 |
| REQ-WS-003 | Modify | REQ-WS-003 |
| REQ-WS-004 | Modify | REQ-WS-004 |
| REQ-WS-005 | Supersede | REQ-WS-008 |
| REQ-SES-001 | Supersede | REQ-DIRECT-001 |
| REQ-SES-002 | Supersede | REQ-DIRECT-001; Dolgorae owns the thread |
| REQ-SES-003 | Supersede | REQ-DIRECT-008, REQ-OUT-002, REQ-OUT-007 |
| REQ-SES-004 | Supersede | Dolgorae; REQ-DIRECT-005 |
| REQ-SES-005 | Supersede | REQ-DIRECT-006 and REQ-DIRECT-007 |
| REQ-SES-006 | Supersede | Dolgorae; REQ-WRITER-001 |
| REQ-TURN-001 | Supersede | Dolgorae; REQ-DIRECT-004 |
| REQ-TURN-002 | Supersede | Dolgorae; REQ-DIRECT-004 and REQ-WRITER-002 |
| REQ-TURN-003 | Supersede | Dolgorae; REQ-WRITER-001 and REQ-WRITER-003 |
| REQ-TURN-004 | Supersede | Dolgorae; REQ-DIRECT-010 |
| REQ-TURN-005 | Supersede | Dolgorae; REQ-DIRECT-005 |
| REQ-TURN-006 | Supersede | Dolgorae; REQ-PROJ-001 |
| REQ-TURN-007 | Supersede | Dolgorae assurance; REQ-RUNTIME-004 |
| REQ-LOCK-001 | Supersede | Dolgorae; REQ-WRITER-001 |
| REQ-LOCK-002 | Supersede | Dolgorae; REQ-WRITER-001 |
| REQ-LOCK-003 | Supersede | Dolgorae; REQ-WRITER-006 |
| REQ-LOCK-004 | Supersede | Dolgorae; REQ-WRITER-003 |
| REQ-LOCK-005 | Supersede | Dolgorae; REQ-WRITER-003 |
| REQ-LOCK-006 | Supersede | Dolgorae; REQ-DIRECT-013 |
| REQ-LOCK-007 | Supersede | Dolgorae; REQ-WRITER-004 |
| REQ-LOCK-008 | Supersede | Dolgorae; REQ-WRITER-004 |
| REQ-LOCK-009 | Supersede | Dolgorae; REQ-WRITER-004 |
| REQ-LOCK-010 | Supersede | Dolgorae; REQ-WRITER-004 |
| REQ-LOCK-011 | Supersede | Dolgorae; REQ-WRITER-004 |
| REQ-LOCK-012 | Supersede | REQ-WS-011 |
| REQ-CODEX-001 | Supersede | Dolgorae; REQ-RUNTIME-001 and REQ-RUNTIME-005 |
| REQ-CODEX-002 | Supersede | Dolgorae; REQ-RUNTIME-008 and REQ-QA-008 |
| REQ-CODEX-003 | Supersede | Dolgorae; REQ-RUNTIME-005 |
| REQ-CODEX-004 | Supersede | Dolgorae; REQ-RUNTIME-005 |
| REQ-CODEX-005 | Supersede | Dolgorae; REQ-DIRECT-005 and REQ-INTERACT-004 |
| REQ-CODEX-006 | Supersede | Dolgorae; REQ-WRITER-006 |
| REQ-INT-001 | Supersede | REQ-INTERACT-001 and REQ-INTERACT-004 |
| REQ-INT-002 | Supersede | REQ-INTERACT-002 through REQ-INTERACT-004 |
| REQ-INT-003 | Supersede | REQ-INTERACT-002 through REQ-INTERACT-004 |
| REQ-INT-004 | Supersede | REQ-INTERACT-002 through REQ-INTERACT-004 |
| REQ-INT-005 | Supersede | REQ-PROJ-001 and REQ-INTERACT-001 |
| REQ-INT-006 | Supersede | REQ-INTERACT-006 |
| REQ-INT-007 | Supersede | Dolgorae; REQ-WRITER-001 |
| REQ-INT-008 | Supersede | REQ-INTERACT-005 |
| REQ-OUT-001 | Modify | REQ-OUT-001 |
| REQ-OUT-002 | Modify | REQ-OUT-002 |
| REQ-OUT-003 | Modify | REQ-OUT-003 |
| REQ-OUT-004 | Keep | REQ-OUT-004 |
| REQ-OUT-005 | Keep | REQ-OUT-005 |
| REQ-OUT-006 | Keep | REQ-OUT-006 |
| REQ-OUT-007 | Modify | REQ-OUT-007 |
| REQ-FILE-001 | Modify | REQ-FILE-001 |
| REQ-FILE-002 | Modify | REQ-FILE-002 |
| REQ-FILE-003 | Modify | REQ-FILE-003 |
| REQ-FILE-004 | Keep | REQ-FILE-004 |
| REQ-FILE-005 | Keep | REQ-FILE-005 |
| REQ-FILE-006 | Keep | REQ-FILE-006 |
| REQ-FILE-007 | Keep | REQ-FILE-007 |
| REQ-FILE-008 | Keep | REQ-FILE-008 |
| REQ-FILE-009 | Keep | REQ-FILE-009 |
| REQ-FILE-010 | Keep | REQ-FILE-010 |
| REQ-FILE-011 | Modify | REQ-FILE-011 and REQ-FILE-015 |
| REQ-FILE-012 | Modify | REQ-FILE-012 and REQ-FILE-015 |
| REQ-FILE-013 | Modify | REQ-FILE-013 and REQ-FILE-015 |
| REQ-FILE-014 | Keep | REQ-FILE-014 |
| REQ-UI-001 | Modify | REQ-UI-001 |
| REQ-UI-002 | Keep | REQ-UI-002 |
| REQ-UI-003 | Modify | REQ-UI-003 |
| REQ-UI-004 | Keep | REQ-UI-004 |
| REQ-UI-005 | Supersede | REQ-UI-009 and REQ-WRITER-003 through REQ-WRITER-005 |
| REQ-UI-006 | Keep | REQ-UI-006 |
| REQ-UI-007 | Modify | REQ-UI-007 |
| REQ-UI-008 | Keep | REQ-UI-008 |
| REQ-API-001 | Modify | REQ-API-001 and REQ-API-005 |
| REQ-API-002 | Modify | REQ-API-002 |
| REQ-API-003 | Modify | REQ-API-003 |
| REQ-API-004 | Modify | REQ-API-004 |
| REQ-DATA-001 | Supersede | REQ-PROJ-005 |
| REQ-DATA-002 | Keep | REQ-DATA-002 |
| REQ-DATA-003 | Supersede | Dolgorae; REQ-RUNTIME-007 |
| REQ-DATA-004 | Modify | REQ-DATA-004 |
| REQ-REC-001 | Supersede | REQ-REC-005, REQ-REC-006, REQ-PROJ-001, REQ-RUNTIME-012 |
| REQ-REC-002 | Modify | REQ-REC-002 |
| REQ-REC-003 | Modify | REQ-REC-003 |
| REQ-REC-004 | Supersede | Dolgorae; REQ-WRITER-006 |
| REQ-REC-005 | Modify | REQ-REC-005 |
| REQ-OBS-001 | Modify | REQ-OBS-001 |
| REQ-OBS-002 | Modify | REQ-OBS-002 |
| REQ-OBS-003 | Modify | REQ-OBS-003 |
| REQ-QA-001 | Modify | REQ-QA-001 |
| REQ-QA-002 | Supersede | REQ-QA-007 and REQ-QA-008 |
| REQ-QA-003 | Modify | REQ-QA-003 |
| REQ-QA-004 | Keep | REQ-QA-004 |
| REQ-QA-005 | Modify | REQ-QA-005 |
| REQ-QA-006 | Modify | REQ-QA-006 |

### 9.1 Retired-to-new family summary

| Retired family/ID | Fresh replacement |
|---|---|
| REQ-SES-* | REQ-DIRECT-* |
| REQ-TURN-* | REQ-DIRECT-*, REQ-WRITER-*, REQ-PROJ-* |
| REQ-LOCK-001..012 | REQ-WRITER-* and REQ-WS-011 |
| REQ-CODEX-* | REQ-RUNTIME-*, REQ-DIRECT-*, REQ-INTERACT-* |
| REQ-INT-* | REQ-INTERACT-* |
| REQ-WS-002/005 | REQ-WS-006..010 |
| REQ-UI-005 | REQ-UI-009 and REQ-WRITER-* |
| REQ-QA-002 | REQ-QA-007/008 |

Draft-only IDs `REQ-RUNTIME-010`, `REQ-PROJ-006..008`, and `REQ-PROJ-010` are intentionally vacated and MUST NOT be reused. Hard links whose inode is also reachable beneath `.dolgorae` cannot be identified portably from an alternate allowed path and are an accepted v0.1 residual limitation governed by REQ-QA-005.

## 10. Global acceptance

Gul v0.1.0 qualifies only when all non-deferred first-release Tasks, including E15-T21, and Release-tier requirements pass with phase-appropriate evidence, Recommended exceptions are explicit, and Deferred work is excluded from the completion denominator. All five SOT documents must agree. E16-T14..T16 verify actual Gul against the exact unpublished Dolgorae v0.1.4 / Gul v0.1.0 candidate pair and agreed consumer-v2 package: modern setup/creation, requested/effective access and mixed legacy records, original-key operation lookup/replay, typed interactions, authoritative aggregate close/recovery, bounded latest/forward history and streams, complete verified results with provenance/gaps, authentication/privacy, restart, headless operation and read-only files. Both repositories' complete gates, joint E2E, final QA and Gul's required device/soak obligations must pass before either release. Final Epic acceptance, publication and production installation retain separate authority. No fake-only or producer-only campaign establishes actual Gul acceptance. Missing WriteContinuation/Delete/Podway functionality does not block this release; missing prompt history or required session semantics does.

### E15-T21 scoped foundation evidence

The [H2 contract/foundation handoff](handoffs/E15-H2.md) records adoption of H1
source `55ba623fce231192226d29ba718153e18b6644a3` and raw lock SHA-256
`4af0ff5ee310d25564541004a4a45ffd600e4a1ca1c0bacfa986ba8cac80f049`.
The implemented correction scope covers G4-1..7, six-stream allocation/fairness,
direct bounded storage reads and additive migration 14. Its fixture evidence
promotes only those foundation behaviors. Every mandatory Aquarium, Podway and
Gul scenario and the later E16 actual-runtime obligations remain Required State
until their assigned owner supplies accepted evidence. H1 descriptor publication
is independent of production runtime availability and TASK-069 Gate A acceptance.


### E21-T1 Haeryong adapter evidence

The K2 adapter evidence and outstanding INIT-02 verification are recorded in
the [implementation memo](implementation-memo.md#e21-t1-haeryong-k2-adapter).
E21-T2 mounts the pinned consumable screens and supplies the Gul console
transport, plain-text Notes, private Search, job reconciliation and logical
positions. Its [implementation evidence](implementation-memo.md#e21-t2-k2-library-console)
covers the checked-bundle fixtures and the profile-only producer smoke.
E21-T3 verifies the typed renderer origins from fresh K2 discovery. A Tailnet
viewer admits only the exact mapped origin for its selected version, on the
same hostname and a different HTTPS origin from Gul. Both `frame-src` and
`form-action` use that origin. Gul.app uses the verified Describe `local` set and
requires the opened origin to be in that set. E21-T5 observed that policy
against the pinned K2 renderer in Chrome and WKWebView. The same campaign
confirmed the Tailnet singleton policy and replayed the renderer's previously
valid delivery cookie after logout to verify revocation.
See the [E21-T5 live acceptance evidence](../evidence/aquarium/E21-T5/external-handoff/9c3a9ebcf6bd3d1cf182fd03f357f0357e7a7035b9d1308d6d4b28d308c37613/manifest.json).

A fresh mapped version requires its first Open on Tailnet. Once K2 publishes
its sticky upstream in `local`, Gul.app may reuse it. Entry, bootstrap and
reload dispatch zero Open requests. The explicit page, personal default and
K2 default selection take precedence in that order. Reading position is used
on explicit resume. A mapped or local viewer may explicitly open a verified
regular file, including a non-HTML file.

Tailnet viewers without a usable mapping offer regular-file attachments
without mounting a frame. A controlled browser streams the selected file
through a single-use navigation registered by the initiating browser tab.
The worker verifies the tab is alive and checks the replacing client ID
when present. A browser without this path can prepare a Blob of at most
16 MiB. Gul-controlled same-window navigation requires a Close acknowledgement for the exact
principal, workspace, ingress, producer, version and session. Scroll writes
use the same active session binding and a page-specific CAS.
E21-T4 supplies lifecycle controls, step-up and native intake. In §5.3 of
E21-T5, both remote `library-annotations` reads (`Cockpit.Invoke` and
`Library.Console`) passed the R3-09 canary and clean-value checks. S8 covered
import and save with WKWebView injected pickers. The remote download API
supplied the `Range` and `ETag` observations. AppKit dialog clicks and
physical handset checks remain unverified. E32-T1 through E32-T3 own
release parity.

### E35-T1 testability seams and migration-backup invariance

Under ADR-0063, zero/nil-default testability seams in `E35-T1` MUST preserve
exact existing production behavior, public CLI/RPC/wire shapes, `Argon2id`
parameters, TLS pinning, and security boundaries:
- Initializing a brand-new empty SQLite database (`PRAGMA user_version == 0`)
  executes all 24 `applyMigration` steps, writes all 24 `schema_migrations`
  SHA-256 digests, sets `user_version = 24`, and passes
  `verifyDatabaseVersion(ctx, db, 24)` while creating zero intermediate
  `.gul-migration-v*` backup files.
- Upgrading any existing database (`PRAGMA user_version > 0`) MUST continue to
  create a consistent pre-step `VACUUM INTO` `.gul-migration-v*` rollback image
  before each migration step.
- `host.Config.BoundaryClock` (nil -> `time.Now`) stays independent of
  `host.Config.SessionClock`; tests advance `BoundaryClock` via an atomic
  offset on real time rather than freezing it so read-polling loops never hit
  HTTP `429`.
- Test failure retention (`internal/testutil` and
  `frontend/browser/harness_artifacts.py`) MUST remove 100% of temporary state
  on pass and emit redacted `0700`/`0600` diagnostics on failure (excluding
  `localhost.pem`, private keys, carrier files, browser profile directories, and
  raw SQLite copies, emitting only non-sensitive SQLite summary JSON) with one
  `FAILURE_ARTIFACTS=<path>` line.
