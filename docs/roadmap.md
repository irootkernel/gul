# Gul: Roadmap

| Field | Value |
| --- | --- |
| Role | Sole authority for task identity, order, status, dependencies, and phase |
| Revision | 2026-11-25 E16 completed (Phase 4 EPIC-024 / TASK-098 H3/H4 full requalification) |
| Active Task | None |
| Next | Phase 5 independent verification and joint release handoff (Dolgorae EPIC-022 TASK-088/TASK-089) |
| Required provider | Dolgorae v0.1.4 public v2 and agreed consumer v2; isolated joint RCs before either release |

E14 is Completed. The published v0.1.3 artifact and immutable release source
have been qualified by E2-T0, including the release contract and admission matrix.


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

E16-T16 also tracks the optional Start reconciliation RPC, resolution of the
existing real-account attempts in their original namespaces, and qualification
of the candidate pair. The isolated candidate app selects the immutable EPIC-024 / TASK-098 H3 release
candidate (`dolgorae-gul-e16-h3-3d3355e8481e`, binary SHA-256
`3d3355e8481e08c014409b7369d0e730f885a1ee75abd96efa7e0f7e1fefd017`, archive SHA-256
`025e4756aea0fdfcb5378afbfefaaa9daeab81a37cacdbc2fe6c1138b1bcbc7d`, commit
`4d69005fee698e96d2f5a879189d8f359ed24f2f`, superseding
`dolgorae-gul-e16-h3-8fb6a3578ae3` and intermediate `819dd50c9e78` with Codex
`>=0.172.0` creation policy, `TASK-095` unclassified `config.toml` digest-only
isolation, and `TASK-096` quiescent rollover/migration) by
executable hash and uses the Start reconciliation and client contract in
[current-v2](../contract/current-v2/pin.json). The current generated
contract lock SHA-256 is
`acd95a6f7aa236bd6425ed68afad5f6942dfbac51e7f5b60680e7cabcc047360` (retaining
historical `8ce492948a40bfd67f1ebcaf3a34b9e8ad768fff823d8650084c53cbdb4c5ae6`).

## 1. Status and execution rules

Allowed executable states are `Planned`, `In Progress`, `In Review`, `Completed`,
`Blocked`, and `Deferred`. `Retired` preserves a historical non-executable ID.
At most one Task is In Progress or In Review globally. E15 and its retained T1..T4 and T21 are Completed after whole-Epic validation and Master's final acceptance. E16-T1..T16 and E16 are Completed after Profile 2 remediation, prior immutable H4 closeout (`Gul.app` `b9d1750e...` / `Gul Candidate.app` `6cd9901a...` against H3 `8fb6a357...` and Codex `0.169.0`, preserved historically), intermediate 2026-11-25 EPIC-024 requalification (`bfac15c3...` / `4e0b739c...` against `819dd50c...`, preserved historically), and final 2026-11-26 EPIC-024 / TASK-098 requalification (`Gul.app` `9175b40a...` / `Gul Candidate.app` `03d62d5d...`, pin commit `3e8b7ef3...`, against final H3 `3d3355e8...` and Codex `0.172.0`, covering serial `make test`, both-channel loopback smoke, accountless native `release-lifecycle` and 250-turn `release-history`, U1/U2 in-place upgrade checks from `8fb6a357...`, U3 unclassified `config.toml` digest-only check, Master-authorized bounded isolated real-account UI `ACCEPT_ONCE` approval verification with `effort="low"` overriding `config.toml` default `high`, independent `R-G` review `6/6 MET`, and promoted Phase 4 H4 evidence `9175b40a.../manifest.json`). Its original delegated member acceptance and first whole-product audit findings remain preserved as history. T5's packaging and bounded migration/recovery evidence retain their original failure and applicability limits. Original E15-T5..T20 are Retired.
E2-T0/T1/T2/T3 are Completed at their accepted completion checkpoints.
E14-T1 and E14 are Completed for the assembled fake-provider scope.
A Task completes only after its scoped outputs, verification, documentation,
review, and ordinary completion commit requirements pass. No status implies live
credentials, staging, commit, publication, or installation authorization.

Required State and Current State remain separate. A pre-release Task can complete
with explicit fake-provider evidence only for its designated scope. It cannot
claim the corresponding live boundary passed. E15 owns contract adoption/foundation corrections; E16 owns product implementation
and assembled actual-provider acceptance; earlier Tasks must not defer correctness within their own scope.

### 1.1 Whole-Epic execution contract

Execute one complete Epic at a time in Section 3 order. The required sequence is:

`E0 (Completed) -> E12 -> E1 -> E13 -> E3 -> E4 -> E5 -> E6 -> E7 -> E8 -> E14 -> E2 -> E15 -> E17 -> E16`

Epic numbers are permanent identities, not priority numbers. Section 4 groups
all first-release member Tasks by Epic in that same order. Within an Epic, use
Task predecessors and then displayed row order. Do not start an Epic, execute a
few Tasks from another Epic, and return to finish the first one.

Before invoking `$aquarium:epic-handler`, every earlier required Epic must be
Completed, including its member verification and Epic closeout, and the selected
Epic's external gates must be satisfied. This ordering prerequisite applies in
addition to the specific technical predecessors in the Task tables. Within an
Epic, unfinished member predecessors determine order rather than blocking entry.
An unavailable external gate leaves the Epic Planned and the active slot empty.
This planning amendment is not permission to execute or commit any member Task.

First-release Epic membership includes only non-Deferred, non-Retired Tasks.
E4-T4 is not a member of the current E4 delivery scope. Retired E12-T2/T3 are not
unfinished E12 work. An Epic can complete its current scope without activating
those historical or deferred identities; promotion needs a new approved plan.
One member Task remains one task-owned completion commit; an Epic closeout is
separate workflow bookkeeping, not permission to squash unrelated Task work.

Each pending Epic links to its implementation dossier in Section 3. Its
closeout removes only that Epic's link after durable information is promoted.
Retain the dossier while another Epic still references it. Only the last consumer
closeout may delete it under the approved workflow envelope.

### 1.2 Permanent identity registry and Active Task pointer

[task-identities.json](task-identities.json) is the canonical append-only Task ID
allocation registry. It records identity permanence and non-reuse only; this
roadmap remains the sole owner of status, phase, order, dependencies and activation.
`roadmapPresence=required` means the canonical Task row must remain, even when
Deferred or Retired. `reserved` preserves historically allocated, non-executable
IDs that must never be reused or inserted as new executable Tasks. No fixed total
Task count is an invariant. Allocate new IDs with registry entries and matching
roadmap rows in the same reviewed change; keep existing registry entries intact.

The single Active Task header equals the exact In Progress/In Review row set:
None for zero rows, the one Task ID for one row, and never multiple rows. The
validator checks registry/row coverage, immutable committed registry entries and
historical roadmap allocations at first adoption, including retired identities.
In Git checkouts an unreadable baseline is a failure, not a silent waiver. Source
exports without immutable Git evidence must report that only current structure,
not historical nondeletion, was checked. Lifecycle changes do not delete IDs or
change their registry presence classification.

Run `bash scripts/check-sot.sh` and `node scripts/test-sot.mjs`. Checks cover
pointer/identity integrity, DAG order, contiguous first-release Epic blocks,
Epic-summary order, phases, owners, duplicates and links. Passing these structural
checks is not evidence that a product Task or an external gate is complete.

## 2. External gates and phases

The following v0.1.3 gate history retains E12/E2's accepted scope. ADR-0057
replaces the former E15 release ordering with the v0.1.4 / Gul v0.1.0 gates below.
The historical canonical contract is Dolgorae `docs/specs/gul-consumer-v1.md`, contract ID
`dolgorae.gul-consumer/v1`. It is a producer authority, not a second Gul SOT.
E12-T1 imports its approved immutable lock revision into the consumer inventory.
Never use a floating sibling checkout or copied model prose as the contract pin.

| Gate | Authority and evidence | Blocks |
| --- | --- | --- |
| Contract ready | **Satisfied:** Dolgorae TASK-053 completed at `21aefe5b2a8dc6fb18a58338090348b23d2f0a4a` with checked additive wire, 27 required methods, exact descriptor/credential/policy hashes, clients, and fixtures | E12 and implementation based on the new provider contract |
| Pre-release Gul ready | E14-T1: all required mock/core/UI/auth/files/history flows pass with explicit fake provenance; E14 closes | E2 and live integration sequence |
| Provider released | Exact published Dolgorae v0.1.3 artifact and matching consumer lock after TASK-026 plus separate RC QA | E2; not pre-release Epics |
| Actual Gul accepted (former allocation) | Superseded for E15 by the joint RC gate below; retain E2's published-provider evidence | No current v0.1.4 gate |

The historical v0.1.3 producer sequence was fixed: TASK-025 was Completed
at `57e6be8`; TASK-053 was then Completed at immutable commit
`21aefe5b2a8dc6fb18a58338090348b23d2f0a4a`. The remaining producer sequence is
TASK-047, TASK-048, TASK-049, TASK-050, TASK-051, TASK-054, TASK-055, TASK-052,
TASK-056, and TASK-026. TASK-053 froze checked wire, clients, fixtures, and the
exact immutable revision. TASK-054 completes timeline, TASK-055 supplies
aggregate and result reads, TASK-052 closes the whole session, TASK-056 proves
old-client compatibility, and TASK-026 performs final provider acceptance.
Separate RC QA precedes release. E12 must pin the immutable TASK-053 commit, not
the current mutable producer worktree; later external gates require fresh evidence.

The v0.1.3 release did not wait for Gul. The v0.1.4 / Gul v0.1.0 pair requires
both owners' readiness before either publication. An unreleased checkout is
never a production substitute; isolated candidate admission binds exact hashes.
Descriptors and fakes alone do not advertise runtime support.

| Current gate | Authority and required evidence | Blocks |
| --- | --- | --- |
| P1: Contract package ready | Satisfied: completed Dolgorae EPIC-018 (TASK-067/068), H1 source `55ba623fce231192226d29ba718153e18b6644a3` and exact consumer lock pinned by E15-T21; checked contract availability only | E15 entry/T21; no TASK-069 dependency |
| A: Contract agreed | Original TASK-069/Gate A retains its original foundation scope; the checked TASK-092 Gate A addendum accepts Gul `bf6f4e7` and corrected H1 `0927cbf8`. H3 selects that same corrected H1 and exact lock in dossier Section 0.3 | Satisfied for the selected contract/foundation; not actual Gul runtime qualification |
| P3: Provider candidate ready | Completed Phase 3 Epics and the fixed runnable H3 are confirmed; exact input pins and reuse limits are in dossier Section 0.3 | E16 entry prerequisite satisfied for that selection; recheck retained inputs before execution |
| B: Early native smoke | E16-T3 actual-Gul create/send/approve/close slice against the Phase 3 candidate and pinned actual Codex app-server with loopback Responses, isolated roots | Early product validation inside Phase 4; no repository switch |
| C: Joint RC accepted | E16 closed with complete Phase 4 campaign/evidence; TASK-088 in Phase 5 independently verifies the exact pair and applicable consumer evidence | Shared release readiness; not E16 Task/Epic completion |
| D: Final pair ready | TASK-089 and separate release owners bind exact tested artifacts, both final QA, Dolgorae core/provider QA, release-scoped Aquarium and Podway compatibility/acceptance, pair campaign and account/device/soak evidence | Either publication and production cutover; not Phase 4 campaign entry or E16 closeout |

### 2.1 Five-phase execution and four handoffs

| Phase | Whole-Epic execution | Completed output |
| --- | --- | --- |
| 1 | Dolgorae EPIC-018: TASK-067/068; TASK-069 moves to EPIC-019 | Qualified immutable contract package to Gul |
| 2 | Gul E15: retained T1..T4, T21 corrections and foundation closeout | Phase 2 package to Dolgorae TASK-069; no active Gul Task remains |
| 3 | Dolgorae EPIC-019 (TASK-069 first), EPIC-020, EPIC-009, EPIC-021 | Fixed runnable provider candidate and Gate A to Gul |
| 4 | Gul E16: E16-T1..T16 and product closeout | Phase 4 tested Gul artifact and inspectable campaign package to Dolgorae |
| 5 | Dolgorae EPIC-022: TASK-088 independently verifies, TASK-089 completes release handoff | Gates C/D and separate publication workflows |

The dossier defines both Gul handoff packages. Normal scheduling has four
repository handoffs and no partial acknowledgements or concurrent cross-repository
Tasks. Dolgorae coordinates Aquarium/Podway obligations with their owners; these
later release gates do not gate Gul's campaign entry/completion. Gul gains no
Aquarium judgment, Podway progression or Podway UI scope.

Changed provider candidates require explicit impact assessment and refreshed
affected evidence. Gul source changes require recorded corrective work, a new
candidate and requalification. A defect or incomplete package stops acceptance;
record it and amend the corrective sequence explicitly. Never mark unmet work
complete or silently interleave Epics. The provider's matching membership and
handoff amendment remains an external prerequisite until its owner adopts it.

### 2.2 H1 release-proof correction, approved 2026-10-16

This amendment adds a contract handoff within Phase 3:

1. Dolgorae delivers a qualified corrected H1 with an exact source commit and
   lock checksum. Its correction Epic/Task allocation remains producer-owned.
2. Before repinning, bind the exact commit/checksum and a separately registered
   Gul correction work unit to an owner-authorized execution envelope. Record its
   owning Epic/Task, checks, acceptance, commit attribution and delta H2 delivery
   scope without reopening E15 or bypassing E16's entry gate. In that unit, compare
   original/corrected package inventories, update the mirror/pin/checks and affected
   generated outputs, and evaluate the JSON release fixtures with the dossier's
   locked contract-only validator. Complete Gul-owned work before handing back
   control; explicit broker scope governs delta H2 transmission.
3. Dolgorae independently accepts the Gate A delta before resuming EPIC-020 and
   completing the fixed runnable H3 and remaining Phase 3 obligations.
4. Gul receives complete H3, then starts E16 development and runtime qualification.

Master authorized E17-T1 implementation, checks and three-reviewer Independent
Review on 2026-10-17, explicitly excluding Podway. The selected producer commit
is `0927cbf87b0a3ba37c8509016c99f14c3f9f3c29`, with raw lock SHA-256
`5900393481ed200c6ef4eadab96b034d679f3e4cc6b0d42b764c4211c94a862a`.
Master accepted the tests, documentation and implementation and authorized the
E17/E17-T1 completion commit and Sorage delivery. On 2026-10-29, Master
reported that Dolgorae accepted TASK-092 and H3 was not yet available. This is
Master-supplied coordination evidence; the upstream acceptance artifact has not
been independently checked in this update. Confirm the exact accepted selection
against the delivered H3 before E16 entry. On 2026-11-07 the supplied H3 and
TASK-092 acceptance authority were checked and matched; Section 0.3 of the
dossier records the selected inputs and next-session execution boundaries.
E15 remains Completed and E16 remains Planned. Preserve original H1/H2 evidence. The original
Gate A acceptance and latest foundation handoff are distinguished in
[E15-H2](handoffs/E15-H2.md); neither accepts undelivered corrected bytes.
The later correction unit is the bounded exception to Phase 3's normal absence
of active Gul Tasks. No Gul Task stays active while awaiting the producer.
The adoption delta must classify locked-artifact and generated-output changes,
check descriptor admission and mutation/digest policy against the original, and
record actual schema-fixture commands/results. Checksums do not replace fixture
evaluation. Unexpected public contract or policy changes require an explicit
impact assessment and amended execution scope before adoption.

Phases:

- Historical: E0 accepted tooling and old contract fixtures; retained retired IDs.
- Pre-release: E12, E1, E13, E3, E4, E5, E6, E7, E8, E14, in that order, using
  the new pin and explicit test dependencies; no real Dolgorae lifecycle or
  Controller operations.
- Post-release: E2, E15, E17 and E16 retain this label relative to released v0.1.3.
  The rebuild uses unpublished v0.1.4/Gul candidates through Gates A..D;
  the label neither requires v0.1.4 publication first nor grants live approval.
- Deferred: write continuation, separate Gorae integration, and read-only Podway.

## 3. Epic summary in execution order

Every row below is one complete `epic-handler` target except historical E0,
Retired E9 and explicitly Deferred rows. Dossiers supply execution details;
the roadmap owns membership, order and status.

| Epic | Status | Scope | Dossier |
| --- | --- | --- | --- |
| E0 | Completed | Historical rebaseline, bootstrap toolchain, and old generated contract fixtures | None |
| E12 | Completed | Immutable consumer contract pin only; E12-T1 | [Roadmap](#e12-pin-the-immutable-consumer-contract); [Memo](implementation-memo.md#15-e12-epic-closeout-2026-09-22) |
| E1 | Completed | Core, typed APIs, persistence, one frontend and desktop-shell foundation | [Roadmap](#e1-build-the-application-foundation); [Memo](implementation-memo.md#111-e1-epic-closeout-2026-09-23) |
| E13 | Completed | Stateful consumer fake provider and reusable scenario harness; E13-T1 | [Roadmap](#e13-supply-stateful-consumer-fakes); [Memo](implementation-memo.md#113-e13-epic-closeout-2026-09-25) |
| E3 | Completed | Workspace/session presentation and global Profile selection | [Roadmap](#e3-complete-workspace-and-session-presentation); [Memo](implementation-memo.md#118-e3-epic-closeout-2026-09-26) |
| E4 | Completed | Events, interactions, writer evaluator, complete timeline and artifacts; excludes E4-T4 | [Roadmap](#e4-complete-events-interactions-history-and-action-evaluation); [Memo](implementation-memo.md#e4-epic-closeout-2026-09-27) |
| E5 | Completed | Safe whole-session close, projection convergence and ambiguous-outcome handling | [Roadmap](#e5-complete-safe-close-and-recovery); [Memo](implementation-memo.md#e5-epic-closeout-2026-09-28) |
| E6 | Completed | Read-only FileService and bounded preview/review | [Roadmap](#e6-complete-read-only-files-and-review); [Memo](implementation-memo.md#e6-epic-closeout-2026-09-29) |
| E7 | Completed | Responsive UI, mandatory Prompt History, accessibility and IME | [Roadmap](#e7-complete-the-usable-responsive-interface); [Memo](implementation-memo.md#e7-epic-closeout-2026-09-30) |
| E8 | Completed | Authentication, browser protection and headless/PWA/tailnet packaging together | [Roadmap](#e8-complete-authentication-and-deployment-packaging); [Memo](implementation-memo.md#e8-epic-closeout-2026-10-01) |
| E14 | Completed | Assembled pre-release application acceptance and live handoff; E14-T1 | [Roadmap](#e14-accept-the-assembled-pre-release-application); [Memo](implementation-memo.md#e14-epic-closeout-2026-10-01) |
| E2 | Completed | Released provider qualification and real integration | [Roadmap](#e2-integrate-the-released-provider); [Memo](implementation-memo.md#e2-epic-closeout-2026-10-04) |
| E9 | Retired | Historical qualification allocation; originally E15-T18..T20, now E16-T14..T16 | None |
| E15 | Completed | Contract adoption and foundation closeout; retained completed T1..T4 and T21; product allocations preserved Retired | None |
| E17 | Completed | Corrected H1 contract adoption and Gul delta H2; bounded Phase 3 correction | None |
| E16 | Completed | Complete phone-first product and Gul-owned candidate campaign; E16-T1..T16; Phase 4 H4 closeout precedes provider final verification | [Memo](implementation-memo.md#e16-profile-2-remediation-and-final-h3-candidate-binding-2026-11-23) |
| Deferred-Gorae | Deferred | Separate future managed provider, not Dolgorae orchestration | None |
| Deferred-Podway | Deferred | Read-only FSM graph/execution visualization after v0.1.3 | None |
| Deferred-Handoff | Deferred | Atomic writer handoff; no implicit current scope | None |

## 4. Epic execution units and complete predecessor DAG

All technical predecessors in the tables must complete, in addition to the
whole-Epic ordering rule in Section 1.1. Each Epic below states the result that
can be verified using completed earlier Epics and its own members. Later Epic
features are not hidden completion prerequisites. Unimplemented routes remain
unavailable rather than returning placeholder success.

### E0: Historical foundation, already Completed

No new execution. Preserve accepted evidence and historical identities.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E0-T4 | Historical | Completed | None | Original five-document rebaseline; historical evidence retained |
| E0-T8 | Historical | Completed | E0-T4 | Pinned bootstrap toolchain and read-only checks |
| E0-T7 | Historical | Completed | E0-T8 | Old contract pin/generated clients/maps/fakes; not the new consumer profile |
| E0-T5 | Historical | Retired | None | Historical identity retained; never executable and never reusable |
| E0-T6 | Historical | Retired | None | Historical identity retained; never executable and never reusable |
| E0-T9 | Historical | Retired | None | Historical executable-pin identity retained; responsibility moved to E2-T0 |

### E12: Pin the immutable consumer contract

Entry: E0 Completed and Contract ready. Completion: the new lock, generated
clients, inventories and contract fixtures reproduce exactly. No Gul application,
stateful domain fake or assembled browser flow is required to finish E12.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E12-T1 | Pre-release | Completed | E0-T7; Contract ready | Pinned immutable TASK-053 lock, regenerated sources/clients/maps, and passed reproducibility plus schema/hash checks |

### E1: Build the application foundation

Entry: E12 Completed. Completion: the shared core, browser contracts, SQLite,
bundle and shell compile and pass foundation tests. Use isolated injected ports
and test principals; unavailable product routes fail closed. E1 does not require
E13's scenario fake, E3..E8's features, or actual provider processes. An injected
test principal is never a production authentication bypass. Product access stays
denied until E8 installs real authentication. Full authenticated host/bundle/API
assembly is owned by E14; actual headless provider integration is owned by E2.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E1-T1 | Pre-release | Completed | E12-T1 | Shared headless-capable core, lifecycle/provider/persistence/authorization ports and deny-by-default composition; isolated bootstrap tests without real provider startup |
| E1-T2 | Pre-release | Completed | E1-T1 | One React bundle and delivery path for shell/browser; foundation build and delivery tests, not completed feature flows |
| E1-T3 | Pre-release | Completed | E1-T1, E12-T1 | Typed ConnectRPC/domain ports, explicit browser history/item/state/result reads and CloseOutcome, Gul-owned pagination/references, operation/error fixtures; no generic passthrough or premature coordinator |
| E1-T4 | Pre-release | Completed | E1-T1 | Gul-only SQLite, auth/presentation/cache/attempt repositories; migration and transaction tests |
| E1-T5 | Pre-release | Completed | E1-T2, E1-T3, E1-T4 | Wails shell reuses the core/bundle/API; isolated shell smoke and lifecycle ports, no second authority; authenticated singleton/attach qualification belongs to E8-T3 |

### E13: Supply stateful consumer fakes

Entry: E1 Completed. Completion: a deterministic provider scenario harness over
the frozen ports, independently testable without future application features.
Model provider behavior, not Gul UI or coordinators. Feature Epics consume the
harness; E14 later proves their assembled application. This replaces retired
E12-T2 without changing that historical ID's meaning.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E13-T1 | Pre-release | Completed | E1-T3, E1-T4, E12-T1 | Stateful scenario fakes for all 27 methods and failure/recovery boundaries, with deterministic driver assertions and reusable reset/clock/fault controls; never production fallback |

### E3: Complete workspace and session presentation

Entry: E13 Completed. Completion: canonical workspace attachment, local metadata,
passive aggregate reads and explicit launch configuration against fakes. Session
creation/submit is not a real-provider claim, and close remains unavailable until
E5. Result/history implementation is owned by E4, not an E3 audit prerequisite.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E3-T1 | Pre-release | Completed | E1-T3, E13-T1 | Host/allowlisted Workspace selection and canonical attachment via fake provider; containment/identity tests |
| E3-T2 | Pre-release | Completed | E3-T1, E1-T4 | Workspace and Direct Session rename/favorite/hide/archive/navigation presentation without runtime mutations |
| E3-T3 | Pre-release | Completed | E3-T1, E13-T1 | Passive Orchestrated Session model, Primary binding, GetExecutionState implementation and observer-only member status; no close coordinator or executable placeholder |
| E3-T4 | Pre-release | Completed | E3-T1, E13-T1 | Global Profile/model/lane selection, preprovisioned Policy name and explicit launch configuration |

### E4: Complete events, interactions, history and action evaluation

Entry: E3 Completed. Completion: typed event/projection paths, safe Interaction
handling, shared eligibility evaluator, complete prompt/history/result/artifact
reads against fakes. Close eligibility is testable without implementing E5's
coordinator. Current membership is T1, T2, T3, T5 only; T4 remains Deferred.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E4-T1 | Pre-release | Completed | E3-T3, E1-T4, E13-T1 | Event bridge, separate cursors, coalescing, all typed invalidation variants and duplicate/slow-consumer fixtures |
| E4-T2 | Pre-release | Completed | E4-T1, E13-T1 | Controller interaction cards, safe fetch, approval/denial, protected-response absence and competing clients |
| E4-T3 | Pre-release | Completed | E4-T1, E3-T4, E13-T1 | Shared evaluator including aggregate-close eligibility and explicit interrupt confirmation, writer projection, no active-Turn queue/steering and unavailable-continuation blockers; coordinator remains E5-T1 |
| E4-T5 | Pre-release | Completed | E4-T1, E4-T2, E13-T1 | ListPromptHistory/GetPromptHistoryItem/ListSpecialistResults implementation, bounded Gul paging and full timeline, stable identity/ordinal coverage, public result discovery and verified artifacts |

### E5: Complete safe close and recovery

Entry: E4 Completed. Completion: whole-session CloseRuntime, typed ambiguous
outcomes, reconnect/convergence and operation-specific replay policy against
fakes. All close reads and eligibility inputs already exist; no child commands,
optimistic closure or history-authorized resend is permitted.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E5-T1 | Pre-release | Completed | E4-T1, E4-T3, E4-T5, E13-T1 | Complete CloseRuntime coordinator using prior evaluator and aggregate reads, provider-to-Gul operation correlation, pending/confirmed/unknown/recovery behavior and typed blockers; no blind retry |
| E5-T2 | Pre-release | Completed | E5-T1, E4-T5, E1-T4 | Provider/browser reconnect and stamp convergence using controlled fakes, no success inferred from disconnect |
| E5-T3 | Pre-release | Completed | E5-T2, E13-T1 | Mutation-attempt/replay policy fault tests; history cache never authorizes resend |

### E6: Complete read-only files and review

Entry: E5 Completed. Completion: contained FileService, bounded previews and
refresh/Git review, independently of a live provider. Use isolated filesystem
roots. Source-only SVG is the safe default; no new policy decision is required
unless the implementation proposes a different accepted rendering policy.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E6-T1 | Pre-release | Completed | E3-T1 | Verified-root FileService guards and all private-subtree/escape denial tests using isolated roots |
| E6-T2 | Pre-release | Completed | E6-T1 | Bounded directory/text/raster/Markdown preview and SVG-safe fallback |
| E6-T3 | Pre-release | Completed | E6-T2 | Refresh, bounded Git review, typed degradation without runtime dependency |

### E7: Complete the usable responsive interface

Entry: E6 Completed. Completion: responsive layouts, separate user-only Prompt
History, conversation/approval/status integration, Korean IME and accessibility.
Use completed domain features and the explicit test harness. Authentication and
remote/PWA installation packaging belong to E8, not E7's scoped UI acceptance.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E7-T1 | Pre-release | Completed | E1-T2, E3-T3, E6-T3 | Desktop panes/mobile navigation, actual file-pane integration with the writer-active preview warning, and preserved presentation context |
| E7-T2 | Pre-release | Completed | E7-T1, E4-T2, E4-T3, E4-T5, E5-T1 | Separate user-only Prompt History section, full original, Turn navigation, current status and approval priority |
| E7-T3 | Pre-release | Completed | E7-T2 | Korean IME, keyboard and accessibility on supported layouts |

### E8: Complete authentication and deployment packaging

Entry: E7 Completed. Execute T1, T2 and T3 together, not in separate early/late
passes. Completion: actual account/cookie/CSRF protection gates the assembled
application, with shell/headless singleton, verified attachment, PWA and tailnet
packaging tests. No remote-ready claim is made before those protections pass.
Deployment tests use isolated fixtures. The opt-in installed-PWA check requires
separate approval for temporary macOS app registration and removal; launchd
installation and live Tailscale changes remain excluded. Actual-provider deployment qualification belongs to E16-T16.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E8-T1 | Pre-release | Completed | E1-T4 | One-account setup and protected password storage |
| E8-T2 | Pre-release | Completed | E8-T1, E1-T3 | Cookie sessions, revocation, CSRF/Origin and rate-limit tests across completed feature routes |
| E8-T3 | Pre-release | Completed | E8-T2, E1-T5, E7-T3 | Authenticated shell/headless singleton and verified attach, launchd/PWA/Serve packaging and negative deployment fixtures, no real provider-ready claim |

### E14: Accept the assembled pre-release application

Entry: E8 Completed. Completion: actual Gul core, shell/browser delivery and all
first-release feature routes pass together with explicit fakes, authentication,
files and restart behavior. This is application integration acceptance, not just
fake-harness tests or screenshots. List every remaining live boundary for E2/E16.
This replaces retired E12-T3 and does not require a released provider to complete.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E14-T1 | Pre-release | Completed | E1-T5, E13-T1, E5-T3, E6-T3, E7-T3, E8-T3 | End-to-end fake-provider readiness across authenticated core/bundle/APIs, workspace/session/history/approval/result/close/files/reconnect; all unverified live boundaries listed |

### E2: Integrate the released provider

Entry: E14 Completed and Provider released. Completion: released executable
qualification, real gateway/UDS/carriers, and the full actual-provider vertical
slice. This includes production headless assembly using the already completed
core, authentication, files and UI; it does not rebuild those Epics.
The accepted plan covers release contract drift and capability admission,
production wiring, and actual read/write behavior. A source-tag test build may
help diagnose these boundaries, but cannot satisfy the published-artifact gate
or complete a Task. The published artifact and matching source identity have
been qualified; E2-T0/T1/T2 are Completed. E2-T1's lifecycle-boundary and
local-list-after-loss correction passes fresh verification and independent
review and is committed as `dc090a3` before the complete whole-Epic re-audit.
E2-T3 completed against its committed predecessors before this correction.
Published v0.1.3 reports UNKNOWN effective access and UNVERIFIED policy after Thread binding while accepting explicit best-effort requests.
Gul separates request eligibility from verified access presentation. Same-Run
ACTIVE Writer submissions and release retain their independent guards; an
unverified reader-to-writer transition remains unavailable. E2-T3 acceptance
and corrected-target review pass against the unchanged published artifact with
permitted native fakes. All four member completion commits and the owning T1
correction are present. The complete audit and second independent native review
confirm the committed E2 scope. E2 is Completed; E16 retains live execution, broader provider/Worker
faults, security, devices and deployment qualification.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E2-T0 | Post-release | Completed | E14-T1; Provider released | Pin the published v0.1.3 artifact and matching immutable consumer inputs; regenerate release drift and document schema/capability admission; no silent installation or replaced production binary |
| E2-T1 | Post-release | Completed | E2-T0, E1-T3 | Real gateway supervision, private UDS, shared generated gRPC transport, negotiated request contexts and contract checks; wire the accepted runtime into production host startup and diagnostics |
| E2-T2 | Post-release | Completed | E2-T1, E1-T4 | Actual exclusive carriers under the advertised fixed-home root, exact credential schema, verification, adoption and authorization; no Operator or child credential |
| E2-T3 | Post-release | Completed | E2-T2, E3-T4, E4-T5, E8-T3, E14-T1 | Authenticated production-host session creation and sequential read/write, guarded image handoff, approval, complete history/results/artifacts and aggregate close; separate request eligibility from truthful UNKNOWN/UNVERIFIED presentation against published v0.1.3 |

### E9: Historical qualification allocation, Retired

Master approved integrating this scope into E15 on 2026-10-09. E9-T1, T2 and
T3 retain their identities; their work was not completed. Their original
predecessors were E2-T3/E5-T3/E6-T3/E8-T3 for T1, T1 for T2, and T2/E7-T3
for T3. Retired rows have no executable dependencies. E15-T18, T19 and T20
respectively inherit integration, security and device/release responsibilities
and requirement ownership. ADR-0057 preserves that original transfer and assigns
its current scope to E16-T14/T15/T16; the retired rows below retain the historical
allocation.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E9-T1 | Historical | Retired | None | Integration and fault qualification transferred to E15-T18 |
| E9-T2 | Historical | Retired | None | Security qualification transferred to E15-T19 |
| E9-T3 | Historical | Retired | None | Device and release qualification transferred to E15-T20 |

### E15: Adopt the contract and correct the rebuild foundation

Entry: E2 Completed and Phase 1 Dolgorae EPIC-018 closed with the qualified,
immutable TASK-067/068 package. TASK-069, provider implementation and later
campaigns are not entry or completion prerequisites. E15 retains completed
T1..T4 and T21 with their accepted history.
The former product allocations T5..T20 remain required historical Retired rows.

Acceptance: validate/pin the exact revision/digests; reproduce generated public
gRPC surfaces and checked fixtures; complete G4-1..7, foreground allocation/
fairness, bounded direct reads and additive-migration corrections with scoped
tests; record consumer scenario owners and the Phase 2 handoff package. Fixture
passes establish no unexercised actual-runtime behavior. Audit the retained
foundation and corrections under the current workflow, preserve existing review
history, obtain Master acceptance and complete E15 closeout. No partial-Task
acknowledgement substitutes for this completed Epic handoff.

ADR-0057 governs the completed split. The [H2 handoff](handoffs/E15-H2.md)
returns the contract/foundation result to Dolgorae TASK-069. E15 closeout removes
only its dossier links. E16 retains the shared dossier, current lifecycle sources
and Procedures; no document-authority transition occurs here.
Master approved E15 execution on 2026-10-12 against H1 source
`55ba623fce231192226d29ba718153e18b6644a3`. E15-T21 is Completed; retained
backup/preservation approvals keep their scope. Runtime qualification remains E16-owned.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E15-T1 | Post-release | Completed | E2-T3 | Preserve legacy app and launch identity; add backup with carrier manifest and scratch restore drill (M0.2..M0.4); no provider-state restoration during rollback |
| E15-T2 | Post-release | Completed | E15-T1 | Isolated Gul-dev data/port guard and bounded redacted logging (M0.5); refuse production data and preserve live processes |
| E15-T3 | Post-release | Completed | E15-T2 | Gateway retry/cooldown, assembly after failed handshake, bounded probes and per-session rate limits; missing-root and orphan handling (M1.1) |
| E15-T4 | Post-release | Completed | E15-T3 | Per-session engine reads/events, newest-first cache, migration 13 with backup and v12 golden fixture, generated v2 reads/watch/originals and minimal read UI (M1.2, M1.7; read portions of M1.4/M1.5) |
| E15-T21 | Post-release | Completed | E15-T4; P1: Contract package ready | Validate/pin TASK-068 package and retain v1 support; prepare Phase 2 evidence for E15 closeout and later TASK-069; correct G4-1..7, foreground preemption/fairness within six streams and subject-scoped direct Get/query-bounded previews with focused regressions; append migrations as needed, preserving migration 13 |

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E15-T5 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T1. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T6 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T2. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T7 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T3. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T8 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T4. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T9 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T5. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T10 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T6. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T11 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T7. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T12 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T8. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T13 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T9. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T14 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T10. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T15 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T11. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T16 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T12. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T17 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T13. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T18 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T14. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T19 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T15. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |
| E15-T20 | Historical | Retired | None | Unstarted original allocation retained; scope superseded by E16-T16. Original scope and predecessor allocation remain in the dossier mapping and permanent history. |

### E17: Adopt corrected H1 and prepare delta H2

Detailed SOT: [Rebuild](todo/GUL-REBUILD.md), Section 0.2's H1 correction.
This is the approved bounded exception within Phase 3, after completed E15 and
before E16. It does not reopen E15 or qualify provider runtime behavior.

Entry: completed Dolgorae TASK-091 and its exact committed package at
`0927cbf87b0a3ba37c8509016c99f14c3f9f3c29`. Master confirms the producer's
`make test` success; Gul runs its own checks against the selected package.

The candidate retains dependency-lock SHA-256
`223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a`;
its combined generated-lock SHA-256 is
`bcba384b932488c4bac6b59ba090d06d2606b319c42b15596956bc7b036cb625`.

Acceptance: compare original/corrected artifact and generated inventories;
adopt the exact source and lock; execute the pinned JSON Schema positive/refusal
cases through contract-check; preserve wire, descriptor, K/S and digest contracts;
verify affected foundation behavior and serial make test; complete three-reviewer
Independent Review; prepare a reproducible delta H2 for Dolgorae TASK-092.
Master accepted the complete E17 result after the required checks and three
clean independent reviews, and authorized completion and Sorage delivery.
Master reports TASK-092 accepted; no Gul Task remains active while awaiting H3.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E17-T1 | Post-release | Completed | E15-T21 | Corrected H1 mirror/pin, generated identities, locked contract-only JSON fixture checks, affected foundation regressions, serial make test, Independent Review and delta H2 including post-33a0910 foundation changes; no RPC/UI/runtime activation |

### E16: Implement and qualify the complete Gul product

Entry: E15 Completed including its Epic closeout; Gate A agreed; Phase 3 provider
EPIC-019, EPIC-020, EPIC-009 and EPIC-021 closed in order, with the fixed runnable
v0.1.4 candidate. All required provider capabilities are available at entry.
For the corrected release-proof package, Section 2.2's delta H2/Gate A must also
be complete and H3 must identify that accepted selection.
E16-T1..T16 explicitly replace retired E15-T5..T20;
the registry preserves every original identity and appends the new allocations.

Acceptance: implement the unchanged M1..M7 product scope and S1..S10, all safety,
integration/fault, recovery, security, performance, device/network and soak
requirements. Gate B is early native verification inside E16-T3, after create/
send/approve/close exist. E16-T5's packaging/recovery rehearsal is early evidence;
E16-T16 repeats affected checks on the intended final Gul artifact and the fixed
provider candidate. Use actual Gul, actual Dolgorae and pinned actual Codex
app-server with scripted loopback Responses, and separately authorized bounded
real-account and device checks. No paid-model 24-hour run is required.

E16-T16 completes and publishes its campaign evidence without waiting for TASK-088,
TASK-089 or shared Gates C/D. E16 closeout adds Epic audit/disposition to the final
Phase 4 package. Member Task completion does not wait for Epic closeout.
Audit the entire product, obtain Master acceptance
and close E16 with its complete Gul-owned campaign obligations satisfied. Gate C
remains pending until Phase 5 independent verification; Gate D/publication remain
pending until the three-consumer release handoff. Release readiness is not an
Epic completion prerequisite. Subsequent QA reuses tested bytes; corrections
require explicit owned work, a new candidate identity and affected requalification.

E16-T13 prepares the document/tool transition. Only final E16 audit, Master
acceptance and closeout permit promotion/removal of the old lifecycle authorities.
Retain permanent history, feedback and Phase 2/4 evidence for Phase 5 consumers.
The split grants no execution or commit authority; bind the applicable workflow
envelope when execution is separately resumed. Real gateway/account/device,
Serve, tags, installation and release boundaries remain separate. Production
cutover follows E16 closeout and Gate D under separate approval; E16-T6 retains
isolated deployment/use. Master confirmed the network requirement on 2026-11-07;
actual Serve changes and device use still require operation-time approval.
Master's 2026-11-11 [current development directive](required-specs.md#current-development-directive-amended-2026-11-11)
replaces the current physical-device checkpoint with local browser functional
verification and suspends performance measurements and performance exit gates.
Dossier Section 0.3 owns the Epic Squad brief. E16-T1..T16 are Completed.
The first whole-product audit identified an approval card privacy defect, missing
S2 creation controls and unverified parts of the functional campaign. Master
approved reopening E16-T16 for scoped corrections and affected verification.
The original member acceptance and its exact Phase 4 evidence remain historical.
The T16 correction passed the required scoped checks and was accepted.
Reassess the corrected product before final Epic acceptance. T4's corrected-H3
functional evidence, independent member assessments and verified local document
corrections support delegated acceptance. Original failed campaigns remain failed.
Master's same-day direction to continue Gul-owned work permits independent
M3.1 and offline M3.2 before T4's external qualification and completion commit.
T5 subsequently completed the bounded compatible-pair recovery rehearsal after
T4 qualification. The implementation memo retains its composed evidence and
negative aggregate. This sequencing exception supplied no completion by itself.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E16-T1 | Post-release | Completed | E15-T21; E17-T1; A: Contract agreed; P3: Provider candidate ready | Modern create/recover/submit; revision/CAS drafts and conflict UX, consumed-version binding, conditional cleanup and separate immutable material with shared attachment protection; five late-acceptance/restart/CAS/lookup/attachment regressions; original-key lookup/explicit replay cannot retire unknown identity (M1.3..M1.5); TASK-070/076/078 |
| E16-T2 | Post-release | Completed | E16-T1 | Typed permission/MCP/command/file/protected cards; ambiguous interrupt refresh; one retained close operation with named recovery and non-progress attention (M1.3..M1.5); runtime dependencies TASK-071/079 |
| E16-T3 | Post-release | Completed | E16-T2 | Checked v2 fixture/make test-ui; S2/S3 conversation/S4 approval/S5/S7..S10 plus draft-version, saturated-pool focus/background fairness and accumulated-history actor-read regressions; opt-in make test-live actual-Gul harness with checksum-bound RC admission and agreed command/environment/output/native smoke (M1.6); TASK-070/071/078/079 |
| E16-T4 | Post-release | Completed | E16-T3 | Implement confirmed network amendment; local-browser functional UI verification and isolated unpublished-RC M2.3; worker/admission/build replacement, mixed workspace and large-history paging/degradation; functional focus/background convergence, session isolation and bounded stream ownership; slice corrections; TASK-075/079 and exact candidate; performance measurements and physical-device/Serve checkpoint suspended by Master's 2026-11-11 directive |
| E16-T5 | Post-release | Completed | E16-T4 | Early packaging and isolated candidate-pair/contract migration/recovery rehearsal; verify versions/checksums and Gul-owned backup/restore without provider downgrade promises (M3.1/M3.2); the fixed Phase 3 candidate; E16-T16 requalifies the final Gul pair |
| E16-T6 | Post-release | Completed | E16-T5 | Isolated deployment and local-browser use against test-mode candidates under Master's 2026-11-11 directive; retain rehearsal for later Tasks (M3.3/M3.4); production cutover is a separate release handoff after E16-T16, E16 closeout and Gate D |
| E16-T7 | Post-release | Completed | E16-T6 | Checked TASK-079 activity/safe-command events, status/timing and availability; changes/diff/read-only files with S3/S6 and path/reasoning canaries (M4.1..M4.3) |
| E16-T8 | Post-release | Completed | E16-T7 | Individual/group/merged artifacts with full length/SHA-256, source identities/conflicts/coverage/gaps; immutable unresolved attachments with resize/paste/camera/discard rules (M4.4/M4.5); TASK-084/085 |
| E16-T9 | Post-release | Completed | E16-T8 | Modern policy/Markdown Role setup, compatible cached Profile/default discovery, path/version checks, settings/workspaces/native-picker S1 and phone workspace-add (M5.1..M5.3/M5.5); TASK-075/076/078 |
| E16-T10 | Post-release | Completed | E16-T9 | Exact release/contract admission with strict-hash mode and required-subset negotiation; safe writer holder/current access separate from stable creation mode; host-only adoption, Gul-local UpdateSession and guarded ReleaseWriter (M5.4/M5.6); TASK-068/078/087 |
| E16-T11 | Post-release | Completed | E16-T10 | Minimal encrypted PWA/Push for TASK-079-qualified interaction kinds, viewed-session suppression, protected-payload absence, onboarding/mobile and full S4/offline budgets (M6) |
| E16-T12 | Post-release | Completed | E16-T11 | V2 operations/rotation/diagnostics/Serve; final destructive migration numbered after feature additions, immutable applied digests and isolated v12/v13 upgrade/restore checks preserving backups/identities/unresolved attempts/carriers; legacy Gul API cleanup and supported provider-v1 data; archtest (M7.1..M7.3) |
| E16-T13 | Post-release | Completed | E16-T12 | Prepare v2 consolidated documents/test facade with retained history/feedback; preserve current lifecycle authorities and Procedures through audit/closeout (M7.4) |
| E16-T14 | Post-release | Completed | E16-T13 | Inherit E9-T1 on agreed v2/implemented provider Tasks: actual-Gul loss/deadline/lookup/recovery, newer-draft/shared-attachment preservation across restart, stream priority/fairness/history/results, build changes and candidate provenance (M7.5 integration) |
| E16-T15 | Post-release | Completed | E16-T14 | Inherit E9-T2 on v2: credential/path/secret/diagnostic/multi-client checks; safe activity, protected answers, Push/storage/carrier canaries and exact candidate admission (M7.5 security) |
| E16-T16 | Post-release | Completed | E16-T15 | Final amended S1..S10 and macOS Wails/headless qualification, injected-time regression, 30-minute actual-runtime three-client fault campaign, final-pair v12/v13 restore, bounded real-account work and Close, and [Phase 4 member evidence](../evidence/aquarium/E16-T16/external-handoff/8904e66c1fb8178022d9970b0527b0e31f39b4eddffc2f829946cba0e50bcf2f/manifest.json) (M7.5). The approved amendment defines the exercised scope. |

## 5. Task acceptance details

The linked dossiers supply scenario checklists and cross-team handoff. The
roadmap tables and Required Specifications own scope and acceptance, respectively.
E1 builds reusable foundations; E13 tests provider behavior independently;
feature Epics prove their own complete scoped behaviors; E14 verifies assembly.
A later integration Epic is not permission to defer a current feature defect.

### E12-T1: Pin the approved consumer boundary

Use the immutable TASK-053 producer revision and lock, not merely a version
string. Re-pin protocol source/descriptor, credential schema, method and feature
profile, errors, mutation policies, and fixtures. Update the generator's former
34-method assumption for the extended descriptor while separating 27 required
runtime methods from the known full inventory. Verify Profile reads have no
WorkspaceRef and the carrier root is the advertised fixed Dolgorae home. Do not
hand-edit generated files. Regenerate and run drift checks with the approved
existing toolchain or a separately justified pin update. A changed dependency
must not silently reinstall tools or alter a user runtime.

### E13-T1: Build consumer-realistic fakes

The fake provider must model durable accepted identity, repeated same-text new
submissions, pagination/captured head, actual versus unresolved closure, pending
approval, public result publication, and wrong-controller/foreign-cursor errors.
Include all known event variants, slow consumers, optional later methods and
unknown required values. Test these through the frozen ports with deterministic
scenario drivers; do not require E3..E8 implementation or duplicate their domain
logic inside the fake. Explicit test/development injection cannot become an
automatic production fallback when the real provider fails.

### Session reads and closure ownership

E1-T3 freezes the Gul browser contracts and schema fixtures; it does not claim a
live provider or completed application coordinator. E3-T3 implements passive
session state and GetExecutionState against the explicit fake. E4-T3 completes
the shared action evaluator. E4-T5 implements paginated history, original-content
and result reads. E5-T1 then completes REQ-SESSION-002 and enables CloseRuntime
with typed pending/confirmed/unknown outcomes. Required post-close reads already
exist. No earlier Task provides an unsafe temporary close path. E7-T2 integrates
the UI; E2/E16 retain all actual-provider proof.

### E14-T1: Prove the pre-release application

Exercise actual Gul core/browser code against fakes, not screenshot-only UI.
Verify a session's prompt sequence and original bodies after refresh and Gul
restart; submit while busy must stay a draft or typed rejection, never a queued
accepted entry. Confirm an Interaction can be answered while the Turn waits.
Close shows pending until authoritative aggregate confirmation, never calls
children, and retains history. Missing provider permits authenticated
presentation/file work where safe but blocks runtime mutations. Prove real
account/session protection on every assembled API and verify test-only injection
is absent from production fallback. Inventory remaining live boundaries for
E2/E16 and do not label them passed by inference.

### E2-T0: Qualify the release and resolve consumer drift

Verify the exact published Dolgorae v0.1.3 artifact, its immutable source and
consumer lock, binary digest, version and runtime capabilities. Keep installed,
source-built and published identities separate. Reconcile the TASK-053 pin with
the release's proto, descriptor metadata, credential schema, feature profile,
error/action mapping, mutation policy and verification inventory. Include the
release's `RunService.SubmitTurn` mapping for `SESSION_CLOSE_IN_PROGRESS`.
Change contract authorities and regenerate through `make generate-contract`;
require `make contract-check` reproducibility and the existing consumer checks.
Historical E12 completion remains intact.

Record an admission matrix for transport compatibility and each runtime action,
with support established by the release contract. Compare the credential
`schema_id` with the pinned schema's
actual `$id`, including `https://dolgorae.local/schema/controller-credential/v1`,
and require its exact version and digest. Distinguish the output capability
`reader_writer_access` from the inputs `StartRun.execution_lane` and
`SubmitTurn.write_intent`. Resolve its relationship to lane writer support,
`first_write_via_submit_turn`, durable writer authority and typed Run/Profile
state before changing the probe or evaluator. Never replace an advertised false
value with true or infer write support from a successful handshake/read. If the
release contract cannot justify a required operation, report the provider
blocker and leave acceptance incomplete. Qualification must identify both
supported behavior and the expected refusal for unsupported behavior.


E2-T0 release qualification (2026-10-02): the published v0.1.3 source is
`07dc31331d03aae9ed7c0c862a0cbe8a5184024e`. The current dependency-lock SHA-256
is `223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a` and generated-lock SHA-256 is
`912c2e1b530efe176fdc5f953217f55c1812a77cbe5425ccb25965fb1130fbd6`. The earlier E12 pin remains historical evidence.
Actual production assembly, credentials and session actions remain E2-T1/T2/T3.

### E2-T1: Connect the production host to the real gateway

Implement the generated public local-gRPC adapter behind the existing typed
ports, with no Machine CLI fallback. Supply protocol-zero negotiation and a
fresh request UUID with the negotiated protocol for later calls. Apply E2-T0's
admission matrix to the compatibility probe and action inputs; test the actual
release response and altered required fields independently. Map typed errors,
including the release-specific Submit close outcome, without parsing prose.

Supervise the exact qualified executable and one shared channel within the
existing startup, shutdown, read-budget and restart bounds. Validate private
socket parents; only Dolgorae binds, chmods and unlinks its socket. Verify startup
readiness, ownership, collision refusal, cancellation and gateway restart.
Wire this adapter and lifecycle into ordinary headless/native host startup,
runtime choices and diagnostics. A configured qualified provider must reach the
completed feature handlers without a test-only `Config.Assemble` injection.
Missing or incompatible providers leave safe authenticated local presentation
and files available while runtime mutations remain blocked. Test missing,
replaced and incompatible executables and transport loss through that host.

### E2-T2: Use real protected Controller carriers

Create credentials locally through `DolgoraeControllerCredentialStore` under
the advertised fixed-home root, using the pinned schema and logical SQLite
references. Verify exclusive creation, UUID/generation/principal provenance,
owner-only modes, durability and buffer handling. Enforce the exact root/launch
schema, refusing case-varied property aliases. Resolve and revalidate the
carrier immediately before each protected RPC, then use public
`VerifyController` and fresh projections for adoption. Test replacement,
traversal, symlinks, wrong owner/mode/generation and foreign Controller refusal
against actual carrier semantics. Card refresh failures must block repeated
reconnect and runtime reassembly until the common refresher succeeds.
No credential bytes or carrier paths reach the browser, ordinary SQLite or
logs; Gul owns neither an Operator capability
nor a Specialist Controller.

### E2-T3: Prove the actual-provider session through Gul

Use the ordinary authenticated host and checked browser bundle with a
preinitialized workspace, preprovisioned Profile/Policy and qualified provider.
Create a parentless Primary with explicit orchestration launch intent and its
root Controller; require the public Orchestrated Session aggregate. Reuse the
completed domain services and action evaluator. Verify sequential READ on an
admitted lane and the first WRITE on a threadless dedicated Run through
`SubmitTurn(write_intent=WRITE)`, without a preceding Acquire. Check the actual
writer projection, resulting workspace change, later READ/WRITE eligibility,
shared-readonly WRITE refusal and competing-writer refusal. A passed read or
capability probe does not complete write acceptance.

Cover guarded image submission, an Interaction reply while the Primary waits,
busy input retained as a draft or rejected without automatic sending, exact
accepted Prompt History across pages and restart, public Specialist results and
digest/length-verified large artifacts. Close through root `CloseRun` and retain
pending/unknown state until the aggregate confirms settlement; preserve history
and unrelated sessions. Test exact StartRun reconciliation and uncertain Submit
without duplicate allocation or blind replay. Require browser-visible behavior
and provider-authoritative outcomes through the assembled Gul application;
direct generated-client calls alone cannot complete acceptance.

Run isolated permitted upstream fakes through the actual Dolgorae executable
and real UDS/carriers, and label that provenance. Live Codex execution requires
separate explicit authorization and distinct evidence; any unverified live
requirement remains open. Required session behavior cannot be deferred to the rebuild.

### E16-T14..T16: Qualify faults, security and deployment

These members inherit the broader gateway/Worker/Gul/browser restart and mutation-loss
campaign, bounded streams/artifacts/history, aggregate-close races, credential
and secret canaries, supported devices and deployed headless/native behavior.
Use the agreed v2 package, actual Gul assembly and exact isolated candidate pair.
E2's v0.1.3 evidence remains historical. Neither a producer-only
campaign nor source-build diagnostics completes actual Gul release acceptance.

## 6. Historical evidence and Task migration

E0-T7 pinned Dolgorae revision `85a8862f784cc57701751d81a9e03bf7c5722818` and the
old 34-method descriptor/fake-server fixtures. That remains accepted historical
Current State for its original scope. It does not prove the new 27-method
consumer profile, two new observer methods, fixed-home credential semantics,
Prompt History UI, or any product runtime. E12-T1 owns replacement consumer
artifacts; do not reset E0 to incomplete or count old success as new pinning.
The accepted E12 consumer boundary pins TASK-053 commit
`21aefe5b2a8dc6fb18a58338090348b23d2f0a4a` with dependency-lock SHA-256
`8f52ae66e126f37013d7842b2113fc509d21af4e4fc465cecdbeef7e21619f01` and
generated-lock SHA-256
`6284064e720e2220d6960c42faef6a4c13292ce1327f44e00388dc52b2e17d4a`.
Before the E2-T0 release pin, the Go 1.27.1 toolchain rebaseline generated-lock SHA-256 was
`96da1b0a5caeffac1bc9d387c4c4e4ee4159daf47e3877ed748d291be9bb5bc0`;
the E12-T1 completion digest above remains historical.
The E12 scope is contract/tooling Current State only; product runtime and live-provider
evidence remain with their later owners.
The historical pin remains bound to dependency-lock SHA-256
`c4f91aa3e2add1093880684e5c96fdbb6239aef6a85261a0adf6b585e2db8863` and
generated-lock SHA-256
`8a6a614a3a08c585f9a62f74095a0237d47feefba802e2dfa3ce13be5fbe0bf6`.

E0-T9's executable qualification responsibility remains E2-T0. Retired E0-T5,
E0-T6, E0-T9 and superseded E0-T1..T3 must never be reused. Former E10/E11 Task
identities remain reserved even though their functions moved to E4/E5/E9.

The 2026-09-21 reorganization moves two unstarted responsibilities out of E12.
Keep both old IDs and registry entries permanently; neither old Task is marked
Completed and neither is an executable predecessor or current requirement owner.
New E13-T1 and E14-T1 retain the respective deliverables under new Epic ownership.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E12-T2 | Historical | Retired | None | Former consumer-realistic fake task; unimplemented responsibility moved intact to E13-T1 |
| E12-T3 | Historical | Retired | None | Former assembled pre-release readiness task; unimplemented responsibility moved intact to E14-T1 |

## 7. Deferred work

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E4-T4 | Deferred | Deferred | E4-T3; separately accepted future WriteContinuation capability | Lineage continuation with exact replay and distinct same-principal Controller; not a member of current E4 or required by the first release |

### Deferred-Podway: Read-only FSM observation

After v0.1.3, inspect the accepted Podway-to-Dolgorae contract before allocating
implementation IDs. Dolgorae supplies a pinned full graph and workflow execution
snapshot, active node set, per-loop iteration and stable node execution counts.
Gul renders source revisions/freshness and never computes authoritative counts
by incrementing on event arrival. Multiple workflows in one session are distinct.

No frontend or backend API edits the FSM, moves/jumps/skips a node, force-completes
or reruns a node, or resets counts. Only ordinary prompts can request such
changes, and the running LLM decides under Podway rules. Actual Podway state,
not LLM consent, updates the diagram. Feature absence cannot block ordinary
chat, approval, close, or prompt history. This future work is outside first-release
acceptance and has no assigned provider/Gul version yet.

### Deferred-Gorae and Deferred-Handoff

A separate Gorae provider does not own Dolgorae's current Orchestrated Sessions.
Future Gorae activities remain typed and independently authorized. Atomic writer
handoff remains excluded; existing Release then Acquire is not atomic. Deferred
WriteContinuation retains E4-T4 and cannot silently become a release prerequisite.

## 8. Release qualification

The first Gul release requires all non-Deferred, non-Retired executable rows
above and their Epics to be Completed with phase-appropriate evidence and E16's
actual-provider acceptance. Every Release-tier requirement must pass; Recommended
items retain explicit accepted-incomplete treatment. Deferred and Retired Tasks
are excluded from the completion denominator. No Task remains active in the
released scope. Actual Gul evidence is identified separately from historical
fixtures, pre-release mock evidence, Dolgorae provider acceptance and publication.
For v0.1.0, Gates C/D bind the same Dolgorae v0.1.4 / Gul candidate pair after
both complete gates and required QA. Both owners confirm readiness before
either release. Publication is separate from qualification and is not an atomic
cross-repository transaction. E16 completion is independent of Phase 5 release
verification; Gate D includes Dolgorae core/provider and Aquarium/Podway release
obligations as well as Gul. Production cutover needs E16 closeout, Gate D,
the verified compatible pair and Master's installation/backup approval.

E15-T21 retains the v1 dependency-lock SHA-256
`223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a`.
The combined v1/H1 generated-lock SHA-256 is
`69e6264aa8d2443a4714b22c934aaf1aa3fbe0c3334277b59226f1914f248ffd`; this adds checked v2 clients without changing
the historical v1 source pin or qualifying a v2 runtime.
