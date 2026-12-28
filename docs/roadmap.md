# Gul: Roadmap

| Field | Value |
| --- | --- |
| Role | Sole authority for task identity, order, status, dependencies, and phase |
| Revision | 2026-12-28 Completed standalone Gul Epic `E36` (`E36-T1` `f9d94cd`, `make test` `511.1s`, `make test-deploy` `192.3s`, live UDS `3.90s`, Master accepted; §8 `Release scope:` untouched ahead of separate `Gul v0.1.1` release prep). Earlier 2026-12-28 Registered standalone Gul Epic `E36` (`E36-T1`, [Sorage v0.2.0 Re-Pin](todo/GUL-SORAGE-V020-REPIN.md)) outside Initiatives under D45 after `INIT-08` (`E33`) completion (promoting First Impact `UDT-002` against official `sorage v0.2.0` `070db9e4`: re-pin `SVC-007` `openapi-v1.json` `sha256:ffa79fec...` & 71-op / 74-error `aquarium-operations.json` `sha256:38292a68...` retiring `ARTIFACT_TOO_LARGE` and `CHN_TOO_LARGE`, plus 1-line `TIDE` cross-reference in `docs/aquarium-interfaces/README.md` §6 ahead of official `Gul v0.1.1`). Earlier 2026-12-26 Completed `E33` (`INIT-08` Web UI retirement acceptance: `E33-T1` `ae70480`, promoted `evidence/aquarium/E33-T1/manifest.json` `sha256:e7fb7d3f...`, `make test` `486.5s` + `make test-deploy` `183.5s` PASS on committed tree `c35d3aee...`, clean-tree `Gul Candidate.app` `source.dirty: false` `ebf6fbcb...`, Whole-Epic Validation PASS, Initiative CO closeout approved with `DISP-01..04` & `E33-FB-001`; Option B local closeout only, `INIT-08` archived in `docs/initiatives/README.md` §10.8). Earlier 2026-12-26 Completed `E33-T1` (`INIT-08` Web UI retirement acceptance against Gate K9 `sorage-epic027` `5fed19c5...` & headless `haeryong-epic015` `d3fa9887...`; Sorage `EPIC-027` 71-op contract re-pin `openapi-v1.json` `1ff2e45e...` & `aquarium-operations.json` `5644910b...`; isolated Scenarios 1–5 + §5.4–§5.5 + packaged `-tags release` `Gul Candidate.app` + live WKWebView Branch B & `NativeImport`/`NativeSave` without Companion; promoted `evidence/aquarium/E33-T1/manifest.json`). Earlier 2026-12-23 Completed standalone Gul Epic `E35` (`E35-T1`..`E35-T5`: `6acad8a`, `1e9113d`, `698c3ee`, `ea0e61a`, `1dfb6ac`; Whole-Epic Validation remediation `be603b4`; `make test` `549s` & `make test-deploy` `226s` informational; Opus 5.6 `herdr-review` + `EE.E35.continuous` `pass`; Master accepted). 2026-12-22 Registered standalone Gul Epic `E35` (`E35-T1`..`E35-T5`, [Test Optimization](todo/GUL-TEST-OPTIMIZATION.md)) outside Initiatives under D45 ahead of `INIT-08` (`E32`) following `INIT-07` (`E30`/`E31`) completion (`e0de99b`/`e6ca5bc`/`5013cb2`, promoted `evidence/aquarium/E31-T2/`, archived in `docs/initiatives/README.md` §10.7): failure-only diagnostic artifact retention (`0/0/0` on pass), narrow zero/nil-default production testability seams (`host.Config.BoundaryClock` separate from `SessionClock` fixing `E26-FB-010` & replacing real `600ms` mutation-budget sleeps, SQLite `version == 0` migration backup skip, `cmd/gul`/`dolgoraev2`/`anchors`/`contracts`/`files`/`auth` seams), cycle-free `internal/testutil` + `internal/testutil/hostseed` `sync.OnceValues` seeded v24/TLS/fixture snapshots, prose/recipe/source-regex test removal with 1:1 behavioral/AST conversion, exclusive 33-package 4-tier Go partition with zero external network/system access in `unit` & `int` + in-process Bun DOM suite, `e2e` (`system`/`ui`) split retiring synthetic TSX scripts, and incremental per-Task co-wired zero-duplication two-cadence `Makefile` (`make test` for routine development & Tasks vs. self-contained disjoint `make test-deploy` [`unit -> int -> e2e`] for Epic/Initiative closeout & Version Release, keeping manual `GUL_E*_*`/`GUL_LIVE_*`/`GUL_INIT0*_*` external-binary opt-ins untouched) + `.gaori/tester.yaml` alignment (zero quantitative time gates). Earlier 2026-12-21: Revised `INIT-07` (`E30`/`E31`, Gate K7) pre-execution under D56 (Interface Set Rev 1.7.0: split `E30` into `E30-T1`..`E30-T4`; accepted delivered `Podway v0.2.20` `XREFS` `session.context` into `E30` live intake alongside isolated packets for Dolgorae `2e5235a3`, Mulgae `EPIC-022`, Haeryong K10, Haepari `v0.1.2`, and Sanho `d3dca298` `application_commit` joins; defined 9-area 1-hop correlation rules, bounded selection-time reverse by-ref lookups, and §6.8 `context show` cadence; closed §12 item 16 `R5-11`; pre-decided Gaori `R4-21`/`R1-27` outcomes for `ADR-0026` and locked Sorage `R1-28`/`R3-09`/list-DTO/conditional-`SVC-007` Phase 2 Handoff rules; archived and retired completed `INIT-01`..`INIT-06` standalone plan files into `docs/initiatives/README.md` §10); Completed `E34` (Master accepted Whole-Epic Validation through `c4a3de20` [`P1-01`..`P1-04` resolved, Codex r4 `APPROVE`, Cold `Epic Evaluator` `PASS`], unified headless `make test` `5e61321`, and live Tailscale verification). 2026-12-20 Completed `E34-T5` (`evidence/aquarium/E34-T5/`). 2026-12-18 Completed `E34-T4` (Gate K10 Branch B) and registered D53–D55 / `E34`. Earlier: 2026-12-02 D50/E20-T0 (`6c33308`); 2026-11-29 E18..E33 under D31..D46 |
| Active Task | None |
| Next | None |
| Required provider | Dolgorae v2 daemon over the verified local Unix socket by default (D32); from E20-T0 onward Dolgorae is optional at runtime and can be disabled or set to manual start without blocking other cockpit areas (D50) |

The E14 assembly and E2-T0 published v0.1.3 qualification are historical. Section 6 records the cutover shipped in Gul v0.1.0.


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
`contract/current-v2/pin.json` (retired with the v0.1 contract packages and
preserved on `legacy/v0.1-h4`). The current generated
contract lock SHA-256 is
`acd95a6f7aa236bd6425ed68afad5f6942dfbac51e7f5b60680e7cabcc047360` (retaining
historical `8ce492948a40bfd67f1ebcaf3a34b9e8ad768fff823d8650084c53cbdb4c5ae6`).

## 1. Status and execution rules

Allowed executable states are `Planned`, `In Progress`, `In Review`, `Completed`,
`Blocked`, and `Deferred`. `Retired` preserves a historical non-executable ID.
At most one Task is In Progress or In Review globally. E15 and its retained T1..T4 and T21 are Completed after whole-Epic validation and Master's final acceptance. E16-T1..T16 and E16 are Completed after Profile 2 remediation, prior immutable H4 closeout (`Gul.app` `b9d1750e...` / `Gul Candidate.app` `6cd9901a...` against H3 `8fb6a357...` and Codex `0.169.0`, preserved historically), intermediate 2026-11-25 EPIC-024 requalification (`bfac15c3...` / `4e0b739c...` against `819dd50c...`, preserved historically), and final 2026-11-26 EPIC-024 / TASK-098 requalification (`Gul.app` `9175b40a...` / `Gul Candidate.app` `03d62d5d...`, pin commit `3e8b7ef3...`, against final H3 `3d3355e8...` and Codex `0.172.0`, covering serial `make test`, both-channel loopback smoke, accountless native `release-lifecycle` and 250-turn `release-history`, U1/U2 in-place upgrade checks from `8fb6a357...`, U3 unclassified `config.toml` digest-only check, Master-authorized bounded isolated real-account UI `ACCEPT_ONCE` approval verification with `effort="low"` overriding `config.toml` default `high`, independent `R-G` review `6/6 MET`, and promoted Phase 4 H4 evidence `9175b40a.../manifest.json`). Its original delegated member acceptance and first whole-product audit findings remain preserved as history. T5's packaging and bounded migration/recovery evidence retain their original failure and applicability limits. Original E15-T5..T20 are Retired.
E2-T0/T1/T2/T3 are Completed at their accepted completion checkpoints.
E14-T1 and E14 are Completed for the assembled fake-provider scope.
E18..E33 are Planned. Master accepted the cockpit direction and the
[Aquarium interface set v1](aquarium-interfaces/README.md) on 2026-11-29; that
registration started no Task and authorized no execution. The same day Master
grouped the cockpit Epics into the eight [cockpit Initiatives](initiatives/README.md)
(D40..D46), which set their execution order.
A Task completes only after its scoped outputs, verification, documentation,
review, and ordinary completion commit requirements pass. No status implies live
credentials, staging, commit, publication, or installation authorization.

Required State and Current State remain separate. A pre-release Task can complete
with explicit fake-provider evidence only for its designated scope. It cannot
claim the corresponding live boundary passed. E15 owns contract adoption/foundation corrections; E16 owns product implementation
and assembled actual-provider acceptance; earlier Tasks must not defer correctness within their own scope.

### 1.1 Whole-Epic execution contract

Execute one complete Epic at a time in Section 3 order. The required sequence is:

`E0 (Completed) -> E12 -> E1 -> E13 -> E3 -> E4 -> E5 -> E6 -> E7 -> E8 -> E14 -> E2 -> E15 -> E17 -> E16 -> E18 -> E19 -> E20 -> E21 -> E22 -> E23 -> E24 -> E25 -> E26 -> E27 -> E28 -> E29 -> E34 -> E30 -> E31 -> E35 -> E32 -> E33 -> E36`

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

The Initiative-owned cockpit Epics E18..E33 are grouped by the eight
[cockpit Initiatives](initiatives/README.md) (D43, D46). Each Initiative is one
package of whole Epics: optional Gul preparation Epics, the tool Epics it names,
and a closing Gul integration and verification Epic whose last Task is the
Initiative acceptance (D42). One Initiative is active at a time, and Initiatives
run in order (D44). Standalone Gul Epics `E34` (`E34-T1`..`E34-T5`,
[Overhaul](todo/GUL-OVERHAUL.md), D45/D53, executed between `INIT-06` [`E29`]
and `INIT-07` [`E30`]), `E35` (`E35-T1`..`E35-T5`,
[Test Optimization](todo/GUL-TEST-OPTIMIZATION.md), D45, executed between
Completed `INIT-07` [`E31`] and `INIT-08` [`E32`] with zero external
tool gate), and `E36` (`E36-T1`,
[Sorage v0.2.0 Re-Pin](todo/GUL-SORAGE-V020-REPIN.md), D45, executing after
Completed `INIT-08` [`E33`] against released `sorage v0.2.0`)
stay outside every Initiative while `Active Initiative: None`:

| Initiative | Gul preparation Epic | Tool Epics between them | Gul integration and verification Epic | Acceptance Task |
| --- | --- | --- | --- | --- |
| [INIT-01 Cockpit foundation](initiatives/README.md#101-init-01-cockpit-foundation) | E18 | Dolgorae EPIC-036 | E19 | E19-T2 |
| [INIT-02 Library](initiatives/README.md#102-init-02-library) | E20 | Haeryong EPIC-014 | E21 | E21-T5 |
| [INIT-03 Workflows and Checks](initiatives/README.md#103-init-03-workflows-and-checks) | E22 | Podway PANEL; Gaori LIVEM, OBSRV; `irootkernel/aquarium` four-host Gaori dual-read update | E23 | E23-T4 |
| [INIT-04 Docs sync and Usage](initiatives/README.md#104-init-04-docs-sync-and-usage) | E24 | Sanho EPIC-004; Gaebokchi EPIC-016 | E25 | E25-T2 |
| [INIT-05 Resources and Reviews](initiatives/README.md#105-init-05-resources-and-reviews) | E26 | Haepari EPIC-011; Mulgae EPIC-021, EPIC-022 | E27 | E27-T5 |
| [INIT-06 Handoffs and Memos](initiatives/README.md#106-init-06-handoffs-and-memos) | E28 | Sorage EPIC-026 | E29 | E29-T3 |
| [INIT-07 Cross-tool correlation](initiatives/README.md#107-init-07-cross-tool-correlation) | E30 | Podway XREFS; Gaori CTXRF; Sorage EPIC-028 | E31 | E31-T2 |
| [INIT-08 Web UI retirement](initiatives/README.md#108-init-08-web-ui-retirement) | E32 | Haeryong EPIC-015; Sorage EPIC-027 | E33 | E33-T1 |

Gates name whole Epics only (D46): a Gul integration Epic (or gated standalone
Task `E34-T4`) enters when the whole tool Epics it depends on are Completed in
their own roadmaps, with the delivered builds Gul pins (Section 2.3).
Task-level dependencies inside a tool repository stay that repository's
business. While the tool Epics of an active Initiative run, Gul has no active
cockpit Epic and the active Task slot stays empty. Inside standalone `E34`,
`K10`-independent Tasks `E34-T1`..`E34-T3` may execute before Gate `K10` closes,
`E34-T4` requires Gate `K10` satisfied before entry, and the no-interleaving
rule is unchanged: no other Gul Epic may start while `E34` is unfinished. The
Initiative files record each Initiative's tool members, entry criteria,
acceptance scenarios and Handoffs; they never own a Task's status, which stays
here. Changing the package or the Initiative order needs a recorded amendment
of the Initiative index and of this sequence together.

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
  The cockpit and standalone Epics E18..E36 also use this label; they follow released Gul v0.1.0.
- Deferred: write continuation and separate Gorae integration. Read-only Podway
  observation belongs to E22.

### 2.3 Cockpit gates, registered 2026-11-29

Master accepted the direction that makes Gul the single Aquarium cockpit and
the [Aquarium interface set v1](aquarium-interfaces/README.md), whose
Appendix A records decisions D1..D56 (with D53–D55 establishing Rev 1.6.0, I6
v2, and Gate K10, and D56 establishing Rev 1.7.0 for INIT-07). Every cockpit gate (K0..K10) names whole tool Epics being
Completed in their owning roadmaps, never a Task (D46). A
preparation Epic has no tool gate: it enters when the previous Initiative is
Completed, and it reads the tools as installed today, as D23, D27 and D28
allow. Tool Epic names are those proposed in the tools' Phase 1 replies;
each owning roadmap is the authority for its IDs and status. A gate is
satisfied by the delivered contract and build, never by a plan or a sibling
checkout. The evidence column lists what Gul consumes from each delivery.

| Cockpit gate | Whole Epics complete, and the evidence Gul consumes | Blocks |
| --- | --- | --- |
| K0: Interface set accepted | Satisfied: Master accepted interface set v1 on 2026-11-29 | E18 entry |
| K1: Dolgorae correlation context | Satisfied. Dolgorae v0.2.0, commit `2e5235a3b9d2d51cb463bee6bbe2ca145b219622`, built in release mode from an isolated clean checkout. Binary SHA-256 `92ec5a5aaf5d6a097ffdfc767faebcb3c42011bc7679d8a127d0a4bd57b0b066`. See [Initiatives §10.1](initiatives/README.md#101-init-01-cockpit-foundation). Delivery includes stored `context_refs`, the capability report, `workspace` and `context_ref` session filters, and `AQUARIUM_CONTEXT` export to provider processes | E19 |
| K2: Haeryong service profile | Satisfied. Haeryong EPIC-014 Completed (producer commit `93391dff79d65f6f696c8c6758d0d7abbe864d09`, docs-only closeout `1f612e7da5cbdeea94d9fe9283815ca9e07501f1`), built in release mode (`0.1.1-epic014`, `darwin/arm64`, `CGO_ENABLED=0`) from an isolated clean archive. Binary SHA-256 `9e9e92272a10fef2dfcb1c363b7c1a4f3c83687ab5fc18202dc9b51c5804f98d`. R1-19 machine contract digest (`schema.json`) `sha256:d1123e440f7d380ed75114e5de1ed77ecc53314c0887bd4706f9498f900af03f`; operation manifest & static error table digest (`operation-manifest.json`) `sha256:cc9dfc8a3bbbeb0c784b2165828277b5689ad09e49fe97183bebbb92c9ba996c`; consumable screen & viewer build `frontend/consumable/` (`haeryong-consumable/v1` `1.0.0`, `build_sha256` `sha256:c299906fed2f448ed40a9fbd5bdfc72de2d1f58e35a22b815caf55327fca5a03`, `interface_sha256` `sha256:3290fd084e869ff19dfd7843b3ddbd830de1a249957c45783c6bab9ad676a736`). See [Initiatives §10.2](initiatives/README.md#102-init-02-library). EPIC-014 closes on Haeryong's own deliverables (D39); Haeryong's real-Gul-shell gate, TASK-015-05, stays in EPIC-015 (INIT-08) | E21 |
| K3: Podway and Gaori observation profiles | Satisfied. Podway `PANEL` Completed (`761538118a08d7425f807f037f5bd0d38d823f88`, isolated clean release binary `v0.2.19`, SHA-256 `0526c49568071d3b82412b8e7a28937fdc6b485e765cd3cbbeb6e4d5b63bc727`, `build_identity` `sha256:eeeb756fdab4b95e5f4205863fca261b943ddd03501987b2de2c954e913f647f`, `contract_manifest_digest` `sha256:59ac63a58840bf78726d8c4b5e33318344a06b2ed09bdea00e275e797a8a90af`; plus pre-`PANEL` `v0.2.19` `669c6f86866df4141af54970b24a59c0f1ea3f55`, SHA-256 `03d8817bec6969c53c739acfefe36978d2334478b268d67897357c08c428eab4`, `contract_manifest_digest` `sha256:5adf1b330eadafaf6f5e72f3741d0289c76a6d1753fb39a88ee0fd3ccae0c5ea`). `irootkernel/aquarium` `EPIC-055` four-host Gaori dual-read Completed (`368bf071b0e92a323700f53edd1604530a1c0d99`, cross-verified `10/10` against `v0.1.20`, `v0.1.21`, and `v0.2.0`). Gaori `LIVEM` (`d40634e626e1915006259527508b0535d0fa8645`) and `OBSRV` (`5e0c36b583be151cafc02960c1df9eb833562425`, cutover `dae3131`, remediation `9b54b9d`) Completed: isolated clean `v0.2.0` binary SHA-256 `1212df7a28bcbf949410691d062966044e6c3192514945c6b1233f1380a85de1`, advertising all 9 `gaori.<document>/v1` `read_schemas[]` and the 14-code static `errors[]` table (with isolated pre-cutover `v0.1.20` `671b08e` and Stage 1 `v0.1.21` `bc7370b` binaries retained for `incompatible` checks). See [Initiatives §10.3](initiatives/README.md#103-init-03-workflows-and-checks) | E23 |
| K4: Sanho and Gaebokchi contracts | Satisfied. Sanho `EPIC-004` Completed (`d3dca29881ed547c9a4a81403863d613aa2582e2`, runtime `597bce9`, Sorage Handoff `bd5ff87b-51cf-4660-af85-f50d1566ef2b` `completed`): isolated clean release binary `v0.2.11` (`/tmp/init04-isolated-bins/sanho-epic004`, SHA-256 `06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c`) advertising `sanho version --contract --json` with `observation_reads_hardened: true`, 7 `read_schemas[]` (`sanho.<document>/v1`, Rev 1.5.0 `target`), 18 static `errors[]`, `-C <worktree>` target, and poll-safe registry/Git reads (`siblings_status`), alongside isolated `v0.2.10` (`510ac3fd`, SHA-256 `98d8a987b82a93e81b34fdc9eb25187d1fe1bf7857ef9e4fd664352280c58a27`) for fallback and `v0.2.11-dev.d3dca29` (SHA-256 `200616675c19e659b9da0e6dea7f285c99d868faab9ff4d2f83f0ddb28052405`) for `-dev` incompatibility checks. Gaebokchi `EPIC-015` Completed (`2e065c0`) and `EPIC-016` Completed (`5b81368c7124c7cdc8535f3e2eec914df79c3de1`, runtime `c0af83d`, Sorage Handoff `cbff6ce4-f12d-435d-9474-f155c458565a` `completed`): isolated clean release binary `v0.1.2` (`/tmp/init04-isolated-bins/gaebokchi-epic016`, SHA-256 `017ae27b30cfc5b9aaa2b2e9ddd8b84665408706b9001f4c66a75c79a2eb80e1`) advertising `version --json` with `read_schemas[]` (`gaebokchi.usage-snapshot/v1`, `class: "read_with_effect"`, `effects: ["provider-network"]`, `target: "none"`), 4 static `errors[]` (`1`, `2`, `130`, `143`), `period`/`reset_at` rows, and unconditional stripping of `AQUARIUM_CONTEXT` and `DOLGORAE_ACTOR_TOKEN` (R5-20), alongside isolated `v0.1.1` (`8c06acf2`, SHA-256 `9fb792b52a1de7a5de87546811911546a805f05c900a870d9ca640bac62433ff`). See [Initiatives §10.4](initiatives/README.md#104-init-04-docs-sync-and-usage) | E25 |
| K5: Haepari and Mulgae observation contracts | Satisfied. Haepari `EPIC-011` Completed (`091bf21`, Sorage Handoff `b8d2923b-92e6-44cb-ba2b-2e6c23811c8f` `completed`) and officially released as **`v0.1.2`** (commit `ddea3fcc4b15371af27aa311af45973462beb067`, tag `v0.1.2`, GitHub Release published; official archive SHA-256 `3fbaec570af75ebe572bcd4ee34e0b745aa539b1a52f634a5df1991c2ca04793`, binary SHA-256 `cfd557f6182adcc11bba7e1f132b934aa22363c0c3b37f81937d323a68db4cc5`, contract `haepari-observer.schema.json` SHA-256 `7be9c08bb512b46105698c5b6161510f1b951e8fb6f268ffc45d21f9453dd32e`, manifest `operations.json` SHA-256 `de59765f090eae3696db8a2a52d0a987f41eedf80040c460502e1a131a87caa4`; isolated `v0.1.1` `cc50d76` SHA-256 `c63794dff088d05e6236d45a42a69ba70cd1b461b315b56a1ad36d7a9bd727d1` retained for pre-`EPIC-011` `unavailable` checks). Mulgae `EPIC-021` Completed (`e29db95029840852dcfd7504a7f387709369b451`, Sorage Handoff `23640119-ec1b-4dcf-aa6a-365d98ab9a1b` `completed`; isolated clean `-trimpath` `EPIC-021`-only binary SHA-256 `56f63b4a2ff38741e0ce87f1e43ffa525172d5476465c4f05a884b17ed21adec`, 7 `read_schemas`, 14 static `errors[]`, retained for E27-T5 Scenario 6). Mulgae `EPIC-022` Completed (`f7032f490c7ca34f9421efde1ad66be18ef5f466`, Sorage Handoff `39c47b98-b3a3-4a53-abf3-f9f0c2d15578` `completed`; isolated clean `-trimpath` `v0.1.29-0.20261216012435-f7032f490c7c` binary SHA-256 `b753b681a2b0cb384d55f96877836285ebc919efef08d629211eee9702d956d0`, 7 `read_schemas`, 14 static `errors[]`, capability-gated Haepari lock attribution; alongside isolated pre-`EPIC-021` `027e31a` SHA-256 `fe52c9af7ce1bceddc2b49ec78d8909032c5d6a1e7f3d8eea4a497fc102f0e10` for `incompatible` checks). (Haepari Q7 resolved by D52 on 2026-12-09: production registers the system-installed Haepari read-only in Settings under D14; every `E26` and `E27` run uses isolated temporary installations exclusively; upgrading or restarting the system Haepari controller stays outside both Haepari `EPIC-011` and Gul (D33) under separate Master authorization.) See [Initiatives §10.5](initiatives/README.md#105-init-05-resources-and-reviews) | E27 |
| K6: Sorage service profile | Satisfied. Sorage `EPIC-026` Completed (`TASK-177` `f6a7af4` .. `TASK-183` `0b618df81d582d7a250f0e0065b1252dd816d101`, docs-only closeout `e6e8c312eab0a6a1e2418de982a38deeb0e0cb0e`, Sorage Handoff `cc390dc3-a0a5-4910-81be-fff863a47d94` `completed`; official `v0.1.7` release/tag/install stays separate per Master's 2026-12-16 decision). Isolated clean-HEAD `make package` binary `sorage-epic026/sorage` (`sorage v0.1.6`, `darwin/arm64`, signed SHA-256 `1ee60019e3ecc781985eec30134c861ffb74d916eeed920fba0f1888dc86c2e1`, `codesign --verify --strict` OK): `uds` transport (`<SORAGE_HOME>/run/daemon.sock`, `0700`/`0600`, `peer_check: "path-permissions"`, additive `socketPath` in `daemon.json`, portless `Host: localhost`, bearer-free `client` context), `GET /aquarium/v1/describe` (golden `sha256:6bdbf818ab2cbab7e89a4da9ff87e4b90d65522a7ee90aed686185cf343cafc6`), `GET /aquarium/v1/operations` (`sha256:81cd77c5fb7f7ee951e402bdc811617f009991447720c54148b55df979e84922`, 74 ops, 39 `remote: true`, static 76-code `errors[]`), OpenAPI 3.1 `docs/specs/schemas/openapi-v1.json` (`sha256:3e2aa9ae68f786d6859cb24ce8ea0a64914e5029e5bb82b0696ce6f8f7ff5c3e`), zero-write Channel reads (`channels.read`), `?disposition=attachment`, and zero-write `GET /api/v1/changes` per-domain change marker; alongside isolated pre-`EPIC-026` `sorage-v0.1.6/sorage` (`sha256:31e2a3ec197b03ce4c3f99779cd271c7482d78e1e0da3169d3ffc074b595b228`) for pre-service-profile checks. See [Initiatives §10.6](initiatives/README.md#106-init-06-handoffs-and-memos) | E29 |
| K7: Correlation context | Satisfied (2026-12-21, D56). All required whole producer Epics Completed with verified clean-archive isolated binaries under `../.producer-packets/`: Dolgorae `EPIC-036` (`v0.2.0` commit `2e5235a3b9d2d51cb463bee6bbe2ca145b219622`, `init07-bins/dolgorae-2e5235a3/dolgorae`, SHA-256 `5a6e7c780923a2cb0e7f13132ce08f526f38b9cf9d6ba0d8b7f55c2e306880d0`), Podway `XREFS` (`ADR-0046`, Completed `cba95690`, released in `Podway v0.2.20` `d323777460080b2a31f52cf3cbf589067d5f7b78`, Store gen `18`, `contract_manifest_digest` `sha256:313a71b0c85195731a364ec61b7ebc2477d6a6568a439cc8391633e979d22804`, `init07-bins/podway-v0.2.20/podway`, SHA-256 `3e4eed85e364b810c5eaefa50cf10fec0ed4919c7637ec2908309735a4451ad5`), Sanho `EPIC-004` (`d3dca29881ed547c9a4a81403863d613aa2582e2`, `v0.2.11` non-`-dev`, `init07-bins/sanho-v0.2.11/sanho`, SHA-256 `06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c`), Mulgae `EPIC-022` (`f7032f49`, K5 packet `b753b681...`), Haepari `v0.1.2` (`ddea3fcc`, K5 packet `cfd557f6...`), Haeryong Gate K10 (`431e5bab`, K10 packet `e4033111...`), **Gaori `CTXRF`** (Completed at `1f81b5d91a3baaa92924f14236fc60f7ca05575f`, `CTXRF-001` `37a74ed` + `CTXRF-002` `3b2bd07` + validation remediation `9e01850`, Sorage Handoff `e1be8b7a-cbf9-4919-8770-189a4c3d8f1c` `completed`; `init07-bins/gaori-ctxrf/gaori` SHA-256 `45a8ab7770d0b371ef14d4831b273ab0d67d836cd4cdc606fba999f7a5099d63`, `capabilities: ["context_refs"]`, 9 `read_schemas[]`, 14 `errors[]`, `status.json`/`.running.json` storage outside `status_hash` with invariant `summary_sha256` under `R4-21`, >187-byte scoped-id self-ref omission under `R1-27`/`R4-18`), and **Sorage `EPIC-028`** (Completed at `e7be1108e4bf4db96a87cc35f1584646a2562099`, `TASK-189` `7f1bf6cb` .. `TASK-193` `565fbb36`, Sorage Handoff `c23a5110-9da4-4294-8348-8311e0d40cbe` `completed`; signed `make package` binary `init07-bins/sorage-epic028/sorage` SHA-256 `285f951cc7518d8f1f98a668c5658d78b8e061ec739c0353ea8cc6ef7e1b87d4`, `codesign --verify --strict` OK; Schema 18 + Backup Format 6, `R1-28`/`SVC-009` explicit JSON/multipart request fields, list+detail DTO `context_refs`, `R3-09` verbatim return, `describe.capabilities: ["handoffs", "memos", "channels.read", "context_refs"]`, **CHANGED** `openapi-v1.json` `sha256:5db6253e93072bdc52ac40e9aabd0b8311b8a02a40d36a52bb792a1670ef940c` for `E31-T1` `SVC-007` re-pin, **UNCHANGED** `GET /aquarium/v1/operations` `sha256:81cd77c5fb7f7ee951e402bdc811617f009991447720c54148b55df979e84922`) | E31 |
| K8: Haeryong wiki manager | Satisfied (2026-12-25). Haeryong `EPIC-012` Completed (`0b7a39f`, post-closeout remediation `090b78e686329cbbeddf3a43e8ac0a5f5dc546ec`; backend API/CLI/schema/manifest only under D53, pinned local `dolgorae` bridge under Haeryong's 2026-12-24 amendment). Isolated clean-archive release binary `../.producer-packets/init08-bins/haeryong-epic012/haeryong` (`0.1.1-epic012`, `darwin/arm64`, `CGO_ENABLED=0`, `-trimpath`, SQLite rev `35`): SHA-256 `58cac8de865d04c8fbdd7d115b81adf2d0b80e5384e86c7872aa37a8e9e17c05`. Verified contract pins: `schema.json` (`298,382B`) `sha256:7ed7e3a166e51951c48f0f2fc1baad0cf1d136a6343cb3525cfdf14df13cd573`; `operation-manifest.json` (`77,744B`, `223` ops = `+20` `EPIC-012` ops all `remote: false`, `40` errors) `sha256:5d165efd4e0d42688557bfbacdb6a25afd4443282b87c16e44978f2ff91c9c90`; `response-sensitivity.json` (`34,819B`, unchanged) `sha256:0925edb704cc6ae680b008ddf93ba22c900173c50bfd1976194215d173abe288` | E32 |
| K9: Retired web UIs | Satisfied (2026-12-26). Both producer retirement Epics Completed against the adopted Gul `E32-T3` local `v0.1.1` release (`4294d861` -> rebuilt `5624be704d4825805fc2e13de70053041b1e7a0c`, `Gul.app` SHA-256 `c32a0c7a23b9386f3629fb960082cdc106345b2da7aaf02dacaef7a54ba3d610`, `package-manifest.json` SHA-256 `4545849511a5d1f39b6e27642d6fb713d8c4d0c78eb341f0c9de1b7a6d9f0092`): (1) **Sorage `EPIC-027`** Completed (`TASK-184` `4e83398a` .. `TASK-188` `62c7f270`, docs-only closeout `b5da769ab465322d44456c3324269f368de57907`, Sorage Handoff `4c6e6b41-661e-4110-bcf5-a6a108458bab` `completed`; isolated clean-archive signed binary `../.producer-packets/init08-bins/sorage-epic027/sorage` `62c7f270`, signed SHA-256 `5fed19c57521981c99f76af827336b91c1b01647ed4445dc51512804378e711e`, `codesign --verify --strict` OK, `0` embedded Web strings, `sorage web`/static routes/`POST /api/v1/session`/upload routes removed; **CHANGED** `openapi-v1.json` `sha256:1ff2e45ea03e3cd4fd45b25ff4851ca971905fad74c7dc6d1bd56f8a7ff88b3a` & **CHANGED** `GET /aquarium/v1/operations` `sha256:5644910baa010837319ebb32a2a210182fa54da79a061eba766bc9e99dbe7d27`, `71` ops [`39` `remote: true`, `76` `errors[]`] for `E33-T1` contract re-pin); (2) **Haeryong `EPIC-015`** Completed (`TASK-015-05` `777ff850`, `TASK-015-01` `894529a1`, `TASK-015-02` `30c3f669`, `TASK-015-03` `2ccda545`, `TASK-015-04` `07772043`, docs-only closeout `c70eec6d1e716e7ada4a202eb64f091534a5dc3b`, Sorage Handoff `45b59a17-7bb3-4593-bbde-10813d1d7f03` `completed`; isolated clean-archive headless binary `../.producer-packets/init08-bins/haeryong-epic015/haeryong` `0.2.0-epic015` / `077720435e8b6bbd68694443603d644e3a2c12d7`, `darwin/arm64`, `go1.27.5`, SQLite rev `36`, `ZERO_WAILS_DESKTOP_DEPS`, SHA-256 `d3fa9887ba419d8ba49bfc9bb07d060e7526e65c6a3f21a80bb2dc5902ad0adf`; trusted UI serving, Browser Connect pairing, browser-only config, `EPIC-017` Tailscale switch, Companion `desktop/`, native facade, and web screens retired under D53 with `haeryong-loader-v3` `d310fd58b634eb69cff6bde91f21d364b18e3c0cd6932a8f304c9e0b2bc7f955` retained and Option A frozen contracts `schema.json` `sha256:7ed7e3a1...`, `operation-manifest.json` `sha256:5d165efd...`, `response-sensitivity.json` `sha256:0925edb7...` byte-identical to K8) | E33 |
| K10: Haeryong single-port opaque-sandbox and remote draft contract | Satisfied. Haeryong `EPIC-017` Completed (`ff385c134b8043204b7fc3328c55bf789717b000`, `ADR-006`) and `EPIC-018` Completed (`TASK-018-01` `7bcd9ff`, `TASK-018-02` `d3c191d`, Whole-Epic Validation remediation `330c696c633edf13491a909db5b36a194826b4d3`, docs-only closeout `431e5bab2dcb943211206125bd043f21ddce2bcd`, Sorage Handoff `294e9f91-a636-4bb2-b2a2-51b74622cb67` rev 1). Isolated clean-archive release binary `../.producer-packets/k10-haeryong-epic018/haeryong` (`0.1.1-epic018`, `darwin/arm64`, `CGO_ENABLED=0`, `-trimpath`, SQLite rev `31`, embedded `use-haeryong` `1.4.1`): SHA-256 `e4033111ca409d13f8b9d29336ba590a24a3dc4e7393ac1b105b4d1175111209`. Verified contract & skill pins: `tests/contracts/schema.json` (`288,536B`) `sha256:ad0b1d769f2dbaa7bf6cb4ef92101a61f438ae9aef4d634b5ab824c7f9328b91`; `tests/contracts/operation-manifest.json` (`72,595B`, `203` ops = `193` `/api/v1` + `10` `/local/v1`, `40` error codes) `sha256:55afde5ab36f3fce476fd06111689a3a90ee921bc9456aaf115bf0857c7bb6ff`; `tests/contracts/response-sensitivity.json` (`34,819B`, `126` `read_projections` + additive `post-drafts-id-reject` `action_projections`) `sha256:0925edb704cc6ae680b008ddf93ba22c900173c50bfd1976194215d173abe288`; `skills/use-haeryong/SKILL.md` (`v1.4.1`, `23,951B`) `sha256:25370d6479f92503354f162246f2ca8338bc5103358bbfed0ba8c61e6ea0ab22` (managed-host `~/.agents/skills/` sync stays separate). Verified `431e5bab` intake note: `CanonicalShellOrigin` accepts only `http://127.0.0.1:<port>` for `local` and non-loopback `https://` for `remote` (so `E34-T4` selects Branch B on K10; see [Overhaul](todo/GUL-OVERHAUL.md) §2 `E34-T4`) (D53–D55) | E34-T4 |

Sorage's Web UI retirement (EPIC-027) waits on Master's record that Gul
ships Handoff and Memo parity, which E29-T3's parity record and E32-T2's
preflight support. Haeryong's trusted-UI and pairing retirement (EPIC-015)
waits on Gul parity, which E32-T2's preflight supplies. Those retirements are
the tools' own Epics in INIT-08 (D45); E33 is the Gul acceptance that
follows them.

Haeryong's assembled gate, which needs a real Gul shell, is the first step
of its EPIC-015 (TASK-015-05, D39). It runs inside EPIC-015 against the Gul
release that E32-T3 produces and no longer pairs with a Gul Task (D45).
Haeryong's roadmap still records the D39 pairing with a Gul Library Task of
the first draft; Gul does not change tool repositories (D41), and Haeryong
corrects its own plan ([INIT-08](initiatives/README.md#108-init-08-web-ui-retirement)).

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
| E18 | Completed | [INIT-01](initiatives/README.md#101-init-01-cockpit-foundation) Preparation: cockpit adoption record and platform foundation: registry, adapters, service client, CLI runner, step-up and device audit, router, event fan-in, Workspace anchors and cockpit shell, on fake tools | [Cockpit](todo/GUL-COCKPIT.md) |
| E19 | Completed | [INIT-01](initiatives/README.md#101-init-01-cockpit-foundation) Integration: Dolgorae correlation context consumed; INIT-01 acceptance | [Cockpit](todo/GUL-COCKPIT.md) |
| E20 | Completed | [INIT-02](initiatives/README.md#102-init-02-library) Preparation: Dolgorae-optional cockpit decoupling (D50), untrusted-content shell, viewer protocol host side, streaming proxy and Library frame on fixtures | [Cockpit](todo/GUL-COCKPIT.md) |
| E21 | Completed | [INIT-02](initiatives/README.md#102-init-02-library) Integration: Haeryong service profile, published screens, remote reading, lifecycle and intake; INIT-02 acceptance | [Cockpit](todo/GUL-COCKPIT.md) |
| E22 | Completed | [INIT-03](initiatives/README.md#103-init-03-workflows-and-checks) Preparation: Rev 1.5.0 handshake parsing, read-only Podway observation on isolated `podway v0.2.19`, shared linked-worktree inventory, and the final I4 Gaori adapter and Checks views on reusable contract fixtures (with isolated `gaori v0.1.20` fail-closed checks); promoted from Deferred-Podway | [Cockpit](todo/GUL-COCKPIT.md) |
| E23 | Completed | [INIT-03](initiatives/README.md#103-init-03-workflows-and-checks) Integration: Podway `PANEL` handshake switch and keyset archive paging, live Gaori `LIVEM` and `OBSRV` cutover; INIT-03 acceptance | [Cockpit](todo/GUL-COCKPIT.md) |
| E24 | Completed | [INIT-04](initiatives/README.md#104-init-04-docs-sync-and-usage) Preparation: read-only Sanho docs sync on v0.2.10 and Gaebokchi usage on current output | [Cockpit](todo/GUL-COCKPIT.md) |
| E25 | Completed | [INIT-04](initiatives/README.md#104-init-04-docs-sync-and-usage) Integration: Sanho and Gaebokchi handshakes, Sanho polling, period and reset; INIT-04 acceptance | [Cockpit](todo/GUL-COCKPIT.md) |
| E26 | Completed | [INIT-05](initiatives/README.md#105-init-05-resources-and-reviews) Preparation: read-only Haepari resources and Mulgae reviews on reusable contract fixtures with env- and SHA-256-gated isolated `haepari v0.1.1` and Mulgae `027e31a` checks | [Cockpit](todo/GUL-COCKPIT.md) |
| E27 | Completed | [INIT-05](initiatives/README.md#105-init-05-resources-and-reviews) Integration: Haepari observer and Mulgae observation contracts with attribution; INIT-05 acceptance with lock and resource contention | [Cockpit](todo/GUL-COCKPIT.md) |
| E28 | Completed | [INIT-06](initiatives/README.md#106-init-06-handoffs-and-memos) Preparation: Handoff and Memo views and recovery on the current Sorage API | [Cockpit](todo/GUL-COCKPIT.md) |
| E29 | Completed | [INIT-06](initiatives/README.md#106-init-06-handoffs-and-memos) Integration: Sorage service profile and Channel reads; Sorage parity gate as INIT-06 acceptance | [Cockpit](todo/GUL-COCKPIT.md) |
| E34 | Completed | Standalone Gul overhaul (outside Initiatives, D45/D53): configurable Port/Tailscale ON-OFF, `gul diagnose --json`, `http.rejected` logs & `<ErrorCard>` (`E29-FB-001`), Master-approved unified design system & 8-tool UI overhaul (`E29-FB-002`), Gate K10 `WKWebView` Branch A/B spike, single-gateway `/r/`·`/rd/`·`/__haeryong/loader.js` opaque-sandbox proxy, remote Draft routing & `ViewerChannel` v3, `vendor/haeryong-k2` retirement, Gul-native Library/Published/Draft Readers, `EPIC-012` Wiki Manager slot, and `E34-T5` acceptance (Completed 2026-12-21 after Whole-Epic Validation `c4a3de20`, unified `make test` `5e61321`, and Master Tailscale acceptance) | [Overhaul](todo/GUL-OVERHAUL.md) |
| E30 | Completed | [INIT-07](initiatives/README.md#107-init-07-cross-tool-correlation) Preparation (`E30-T1`..`E30-T4`): isolated packets, 1-hop correlation graph with bounded selection-time reverse lookup over 5 delivered ref producers + Sanho commit joins + Gaori/Sorage fixtures, unified cross-link views, and live E30 qualification (D56) | [Cockpit](todo/GUL-COCKPIT.md) |
| E31 | Completed | [INIT-07](initiatives/README.md#107-init-07-cross-tool-correlation) Integration: delivered Gaori `CTXRF` and Sorage `EPIC-028` (conditional `SVC-007` re-pin) across all participating areas; assembled cockpit and INIT-07 acceptance | [Cockpit](todo/GUL-COCKPIT.md) |
| E35 | Completed | Standalone test suite & production testability optimization (outside Initiatives, D45): failure-only diagnostic artifact retention (`0/0/0` on pass), narrow zero/nil-default production seams (`host.Config.BoundaryClock` separate from `SessionClock` fixing `E26-FB-010` & replacing real `600ms` mutation sleeps, SQLite `version == 0` backup skip, `cmd/gul`·`dolgoraev2`·`anchors`·`contracts`·`files`·`auth` seams), cycle-free `internal/testutil` + `internal/testutil/hostseed` `sync.OnceValues` snapshots, prose/recipe/source-regex test removal with 1:1 behavioral/AST conversion, exclusive 33-package 4-tier Go partition with zero external network/system access in `unit` & `int` + in-process Bun DOM suite, `e2e` (`system`/`ui`) split retiring synthetic TSX scripts, and per-Task co-wired zero-duplication two-cadence `Makefile` (`make test` for routine Tasks vs. self-contained disjoint `make test-deploy` [`unit -> int -> e2e`] for Epic/Initiative closeout & Version Release) + `.gaori/tester.yaml` alignment (zero quantitative time gates) | [Test Optimization](todo/GUL-TEST-OPTIMIZATION.md) |
| E32 | Completed | [INIT-08](initiatives/README.md#108-init-08-web-ui-retirement) Preparation: Gul-native `EPIC-012` Wiki Manager UI (D53), parity preflights and the Gul release | [Cockpit](todo/GUL-COCKPIT.md) |
| E33 | Completed | [INIT-08](initiatives/README.md#108-init-08-web-ui-retirement) Integration: INIT-08 acceptance of Gul-only use after the Sorage and Haeryong web UIs retire | [Cockpit](todo/GUL-COCKPIT.md) |
| E36 | Completed | Standalone Sorage `v0.2.0` contract re-pin and `TIDE` cross-reference (outside Initiatives, D45): re-pin embedded Sorage OpenAPI 3.1 (`sha256:ffa79fec...`) and 71-op / 74-error manifest (`sha256:38292a68...`) to official `sorage v0.2.0` (`070db9e4`), retiring `ARTIFACT_TOO_LARGE` and `CHN_TOO_LARGE`, and cross-reference `TIDE` in [Aquarium interface set v1](aquarium-interfaces/README.md) ahead of official Gul `v0.1.1` release | [Sorage v0.2.0 Re-Pin](todo/GUL-SORAGE-V020-REPIN.md) |
| Deferred-Gorae | Deferred | Separate future managed provider, not Dolgorae orchestration | None |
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

### Cockpit and standalone Epics E18..E36

Each cockpit Initiative (covering E18..E33) is one package of whole Epics (D46).
Standalone Gul Epic `E34` ran outside Initiatives under D45 and D53 between
Completed `INIT-06` (`E29`) and `INIT-07` (`E30`), standalone Gul Epic `E35`
ran outside Initiatives under D45 between Completed `INIT-07` (`E31`) and
`INIT-08` (`E32`), and standalone Gul Epic `E36` runs outside Initiatives under
D45 after Completed `INIT-08` (`E33`) while `Active Initiative: None`. Each Initiative may start
with a Gul preparation Epic, runs the tool Epics it names, and always ends
with a Gul integration and verification Epic whose last Task is the
Initiative acceptance (D42). Every cockpit Initiative here has a preparation
Epic, because Gul has real work to do before each tool delivers; the
Initiative index records that evaluation. Gul's Epics of an Initiative are
adjacent in this sequence; the tool Epics run between them in their own
repositories. The
[Initiative files](initiatives/README.md) record those tool Epics, the
scenarios and the Handoffs. Fake-tool and fixture evidence establishes no
behavior of a real tool. Across every cockpit Epic, Gul holds no domain
logic, keeps no persistent copy of tool data, and never manages another
tool's processes: it does not spawn, signal, kill or supervise a tool's
service (D33). The existing Dolgorae integration is the one exception (D32, D50): by default
(`dolgorae_enabled=true`, `dolgorae_auto_start=true`), Gul keeps executable
discovery, starting `dolgorae serve` when it is absent, and the built-in v2
client with its current operations; from E20-T0 onward the Mac desktop shell
can disable Dolgorae or auto-start live without blocking other cockpit areas.
Gul never terminates `dolgorae serve`.

### E18: Prepare the cockpit platform (INIT-01)

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Sections 2.2 and 3. Interfaces:
[Aquarium interface set v1](aquarium-interfaces/README.md). Initiative:
[INIT-01 Cockpit foundation](initiatives/README.md#101-init-01-cockpit-foundation),
preparation Epic.

Entry: gate K0 and Master's authorization to execute INIT-01. No tool Epic
is an entry or completion prerequisite. Completion: the adoption record is in
the five source-of-truth documents, and the platform members pass together
against Gul-owned fake tools on both transports with existing Dolgorae v2
flows unchanged.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E18-T1 | Post-release | Completed | None; K0: Interface set accepted | First, rebaseline the canonical documents to the current Dolgorae v2 state, including the disposition of the unregistered `EPIC-GUL-V2-001` and `EPIC-GUL-V2-002` work (D24). Then the adoption record: ADR-0058 and the ADR-0051 amendment; Required Specifications cockpit bridge and requirement families; REQ-PODWAY-001..004 rewritten for single-cursor direct CLI observation and re-owned to exact E22 Tasks; `AGENTS.md`, `docs/prepared-v2/PRODUCT.md`, rebaseline dossier Section 9 and architecture Section 15.2 corrected; release-scope rule for cockpit Tasks; Deferred-Podway row removed. No product code. The SOT validator, its release-readiness check and their fixtures change with the documents where the rebaseline and the release-scope rule require it; SOT gates |
| E18-T2 | Post-release | Completed | E18-T1 | Tool registry and Settings health: configuration set only in the desktop shell, of one instance per tool by explicit socket, root or binary path, with Dolgorae's existing executable selection and discovery kept as the recorded exception (D32), identity pinned exactly or by range, remote-exposure toggle, workspace scope, and for CLI tools the target mode, handshake argv and declared environment; unregistered, stopped or incompatible tools make only their own areas unavailable |
| E18-T3 | Post-release | Completed | E18-T2 | Describe, manifest and handshake readers; registered native-envelope mappings; static per-code error tables; digest-pinned contracts; tool-wide and per-target incompatibility; native error text never crosses the remote boundary |
| E18-T4 | Post-release | Completed | E18-T3 | Service client with peer-verified UDS or endpoint-bound loopback credentials, pinned Describe and Manifest, and tool protocol headers. Supports `sse`, `ndjson`, `poll` and `wait`, resource-scoped paths, and streaming bodies with backpressure and header allowlists. The native Dolgorae v2 client shares the UDS transport and retains executable discovery, limited auto-start and non-killing shutdown (D32) |
| E18-T5 | Post-release | Completed | E18-T3 | CLI runner: no shell, fixed argv allowlists from handshakes or registered read sets, scrubbed environment plus each tool's declared variables, target by explicit flag or exact worktree root as working directory, timeouts ending with SIGTERM and at least 3 seconds of grace, concurrency and output caps, single-flight for reads with effect, retry of retryable codes only; no artifact path passed and no raw log read |
| E18-T6 | Post-release | Completed | E18-T1 | Five-minute step-up on the existing account (D47), device session audit and revocation, SQLite v24 migration, and durable principal cleanup after logout, replacement, revocation or idle expiry |
| E18-T7 | Post-release | Completed | E18-T4, E18-T5, E18-T6 | The same-origin router dispatches pinned manifest operations within the first-release remote ceiling (D16). It enforces I2 client context, I3 operation policy and Mac-local step-up and confirmation for `admin_config` (D33). Content streams use the protected download route. Dolgorae stays on the built-in v2 client (D32), with server-side step-up for remote protected interaction answers (D48). |
| E18-T8 | Post-release | Completed | E18-T4, E18-T5 | Event fan-in: one browser stream over tool streams and polled sources, filtering snapshots, live events and replay by origin, remote exposure and handle before serialization (R2-09); visibility-gated polling with backoff and change markers; per-tool resync forwarded, never hidden, with that tool's cached state discarded; at most one in-flight `wait` per declared stream |
| E18-T9 | Post-release | Completed | E18-T5 | Workspace anchors: Git worktree discovery for registered Workspaces, project and worktree refs by the exact canonicalization rule with its conformance cases, and parsing of the shared ref grammar; the cross-tool correlation graph is E30-T1 |
| E18-T10 | Post-release | Completed | E18-T7, E18-T8, E18-T9 | Cockpit shell: Korean navigation frame for every area with unavailable, incompatible, busy and empty states and escaped untrusted-text primitives; assembled acceptance of registry, adapters, router, runner, fan-in and step-up against fake tools on both transports; serial `make test` with existing Dolgorae flows unchanged |

### E19: Integrate Dolgorae correlation context and accept INIT-01

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Sections 3 and 4.8.
Initiative: [INIT-01](initiatives/README.md#101-init-01-cockpit-foundation), integration
and verification Epic. Entry: E18 Completed and K1 satisfied by the EPIC-036 build digest recorded in the INIT-01 progress log. Completion: Gul consumes the delivered context, tolerates the new
Dolgorae fields with every existing flow unchanged, and E19-T2 passes
against the pinned real Dolgorae build in isolated homes.

E19 is Completed after assembled validation on `c482702` and Master's Checkpoint 2 acceptance of E19 and INIT-01.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E19-T1 | Post-release | Completed | E18-T10; K1: Dolgorae correlation context | Use the K1-pinned EPIC-036 build. Send explicit refs on session creation (D13), consume returned `context_refs` and apply workspace and ref filters. Resolve refs only for the default instance and tolerate additive snapshot fields |
| E19-T2 | Post-release | Completed | E19-T1 | INIT-01 acceptance (D42): the pinned Dolgorae EPIC-036 build passed the INIT-01 scenarios in isolated homes, including the existing Dolgorae flows and direct observation of the provider's `AQUARIUM_CONTEXT` under D13. [Promoted evidence](../evidence/aquarium/E19-T2/external-handoff/c4752d5b85675c5732dfdb5b2a173a47c3e31e6f3ee1e02721d102a04b810cc2/manifest.json) |

### E20: Prepare the Library shell (INIT-02)

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Section 4.3. Initiative:
[INIT-02 Library](initiatives/README.md#102-init-02-library), preparation Epic. Entry:
E19 Completed. Completion: Dolgorae is optional at runtime under D50 (initial
setup, Workspace browsing and registration, local Workspace views and other
registered tools work with Dolgorae disabled or absent), and the
untrusted-content shell, the host side of the viewer protocol, the streaming
proxy and the Library frame pass against a fixture renderer and fixture
Haeryong responses. Renderer origins never equal a Gul origin, and no
credential enters a frame, a URL or a message.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E20-T0 | Post-release | Completed | E19-T2 | Dolgorae-optional cockpit foundation (D50): adopt REQ-COCKPIT-011 and the ADR-0058 addendum (D49); decouple Workspace browsing, local directory inspection (`LocalInspector`, preserving `Attachment.ProviderID` as `"ws-" + hex.EncodeToString(sha256(canonical)[:12])` — 24 lowercase hex chars, distinct from `Attachment.ID`) and registration from Dolgorae readiness; enable the desktop setup wizard completion button (`CompleteSetup`) once `!restartRequired` and at least one visible Workspace or one enabled non-Dolgorae cockpit tool is registered, without requiring Dolgorae `READY`; add desktop-only live-applied `dolgorae_enabled` and `dolgorae_auto_start` host controls with backward-compatible config defaults, zero discovery/spawn/polling, short-circuited `Manager.Probe` (disabled error) and `Settings` (`Get`, `CompleteSetup`, `ListProfiles`, `RetryProvider`) performing zero Dolgorae I/O (empty profiles from `ListProfiles`; `SETTINGS_HEALTH_CODE_DISABLED` on responses returning or embedding `SettingsHealth`), and fail-closed session RPCs when disabled, without ever terminating `dolgorae serve`; switch `/workspaces` from `listSessions` to `workspaces.list` and show explicit disabled states on Dolgorae-only routes |
| E20-T1 | Post-release | Completed | E20-T0 | Streaming proxy for Haeryong: streamed uploads, downloads and context with backpressure and the allowed pass-through headers, against a fixture upstream; no body caps on content |
| E20-T2 | Post-release | Completed | E20-T1 | Untrusted-content shell: fixed loopback origin for Gul.app and stable Tailnet shell origin; scoped frame and form-action policy from published content origins; host side of the viewer protocol against a fixture renderer; render sessions opened only on explicit action and closed when the principal ends |
| E20-T3 | Post-release | Completed | E20-T2 | Library frame: a Gul implementation of the `HaeryongClient` interface over fixtures, the Library area frame with capability-gated areas, AI areas hidden without the capability and cost-marked operations never automatic; the interim owner-pairing transport against the installed Haeryong for registered read-only Library operations only |

### E21: Integrate the Haeryong service profile and accept INIT-02

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Section 4.3. Initiative:
[INIT-02](initiatives/README.md#102-init-02-library), integration and verification
Epic. Entry: E20 Completed and gate K2 (Haeryong EPIC-014 complete).
Completion: the Library area, the viewer protocol and remote reading pass
with Gul's shell as the parent against the delivered Haeryong, and E21-T5
passes local and remote. Haeryong's own real-Gul-shell renderer gate
(TASK-015-05) is not part of E21: it runs inside Haeryong EPIC-015 in
INIT-08, against the Gul release that E32 produces (D45).

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E21-T1 | Post-release | Completed | E20-T3; K2: Haeryong service profile | Haeryong adapter on the delivered socket: native envelope and error table, cockpit principal, epoch-scoped event cursors with forwarded resync, capability-gated areas; the streaming proxy and shell connected to the delivered Haeryong with the shell origins registered by the owner; the interim owner-pairing transport retired at this cutover |
| E21-T2 | Post-release | Completed | E21-T1 | Library console: Haeryong's published Korean screens mounted through the Gul client transport; reads, search, references, Review, Revisit, Notes, reading positions and job cancel |
| E21-T3 | Post-release | Completed | E21-T2 | Remote reading through per-version mapped origins with Gul's shell as the parent, and the attachment fallback for unmapped versions |
| E21-T4 | Post-release | Completed | E21-T3 | Lifecycle and local intake: two-step plan and commit showing Haeryong's impact, step-up for trash, purge and note delete, configuration Mac-local only, local directory import and file download in Gul.app |
| E21-T5 | Post-release | Completed | E21-T4 | INIT-02 acceptance (D42): Gul's shell against the pinned delivered real Haeryong EPIC-014 build in an isolated Haeryong profile, local and remote, through the INIT-02 scenarios; evidence retained in Gul |

### E22: Prepare Workflows and Checks (INIT-03)

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Sections 4.1 and 4.4.
Initiative: [INIT-03 Workflows and Checks](initiatives/README.md#103-init-03-workflows-and-checks),
preparation Epic. Entry: E21 Completed. Automated development, testing and
acceptance in E22 never depend on host-installed tool binaries: E22 builds
and pins an isolated clean `podway v0.2.19` (`669c6f86`) binary by exact
`contract_manifest_digest` (D23), and builds the final I4 `OBSRV`+`LIVEM`
Gaori adapter, complete Checks views and reusable non-normative contract
fixture binary and acceptance harness (`test/acceptance/checks/`, with
fail-closed handshake checks against an isolated `gaori v0.1.20` build and
unit R1-07 flat-output checks) without introducing throwaway pre-`OBSRV`
adapter code. Completion: read-only workflow observation per worktree
against isolated `podway v0.2.19` fixtures, shared linked-worktree
inventory, and complete Checks views against the reusable Gaori I4 contract
fixtures. Gul displays Podway's values and never derives, sums or resets
them. No Gul API edits an FSM, jumps, skips, force-completes or reruns a
node, or resets a count. Gul never opens a raw log, never passes `--summary
<path>`, and never starts or cancels a Gaori run.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E22-T1 | Post-release | Completed | E21-T5 | Adopt Workflows area requirements and contract updates under D49 and D51; implement Interface Set v1 Rev 1.5.0 `read_schemas[]` parsing (`target` with fixed neutral non-repo `cwd` for `"none"`, populating `target: "none"` in `interimHandshake` while preserving pre-Rev-1.5.0 omission fallbacks for Sanho/Gaebokchi; `(route, command)` uniqueness; non-empty `variants` (allowing `selector` with `variants` or informational with `schemas` while forbidding `selector` with single `schema`), normalized string, integer or `null` `selector_value`, registration-time fail-closed when a required selector value has no matching variant, and decode-time `declared ∩ registered` schema intersection; strict R1-34 checks); enforce per-tool required-read completeness validation (missing required read or empty `read_schemas: []` → `incompatible`); reconcile E18's outdated interim Podway schemas to real `podway v0.2.19` (`podway.scoped-compact-status-result/v1`, `podway.observation-result/v8`, `podway.successor-session-archive-show-result/v1`, the eight other `successor-*` families and `podway.session-archive-list-result/v2`) and pass `--contract-generation 2` across all Podway reads against an isolated `podway v0.2.19` (`669c6f86`) build with exact `contract_manifest_digest`-to-read-set binding (R5-07); add server-side remote DTO projections (R1-32) for all 11 remote-eligible reads and refine `cleanCLIRead` to redact embedded absolute-path substrings in free-text fields after allowlist projection (backed by a canary test) so escaped user text is preserved while `workspace.root`, recovery argv and `history item` stay Mac-side; joined digest-checked `history dag` paging with restart on `HISTORY_PAGE_TOKEN_STALE`; per-worktree states by code. E23-T1 switches the handshake to `PANEL` via two-step probing while preserving the recognized `v0.2.19` exact-pin fallback |
| E22-T2 | Post-release | Completed | E22-T1 | Server-side linked-worktree inventory across `anchors`, `host`, `router`, `fanin` and `clirunner` (exposing opaque `worktree_ref` `aq:git:worktree:<sha256>` after confirming I5's hash-boundary acceptance, and safe branch/head labels while keeping physical worktree paths Mac-side, reused by Gaori in E22-T5); key `clirunner` per-worktree `target_incompatible` rejection and `Health` by `(WorkspaceID, rootID)` (or `worktree_ref`) instead of `WorkspaceID` alone so a healthy sibling worktree never clears another worktree's `target_incompatible` state; per-worktree `--contract-generation 2 status --compact --timeout 250ms` change-marker polling within Podway's cadence and process caps (focused 2 s, others 10 s, 1 per worktree, 4 overall, backoff on `WORKSPACE_BUSY` and `WORKSPACE_MAINTENANCE`); current state and history fetched only when the marker moves |
| E22-T3 | Post-release | Completed | E22-T2 | Workflow views: worktree inventory, session and joined graph detail with the live `observe` cursor overlay, trace, decisions, rework, goal, blockers, item metadata (Mac-local `history item` excluded from remote) and retained sessions with the pre-`PANEL` 256-entry archive truncation notice (R2-22); guidance fields never rendered as controls; counters shown verbatim; user content escaped; paths kept on the Mac |
| E22-T4 | Post-release | Completed | E22-T3 | Podway qualification: rewritten `REQ-PODWAY-001..004` acceptance on isolated `podway v0.2.19` fixtures, architecture test proving no Podway mutation surface exists, and D50 cross-isolation proof that Podway absence never blocks Dolgorae chat/approval/close/history, Library or Workspaces, and that Workflows keeps working with Dolgorae disabled or absent |
| E22-T5 | Post-release | Completed | E22-T4 | Adopt Checks (`REQ-GAORI-*`) requirements under D49 and D51; build the final I4 `OBSRV`+`LIVEM` Gaori adapter (`PinSchemaRange`, `read_schemas` allowlist with Rev 1.5.0 `target`, required-read completeness check failing closed as `incompatible` on pre-`OBSRV` or intermediate pre-cutover Gaori releases missing required reads, retirement of E18's unused `FlatSchemas` fallback branch, exact-schema-value envelope selection per R1-07, `runs list` with `--scope`/`--run-id`/`--include-running`/`--cursor`, `runs show`, run-addressed `excerpt` with `attempt_id` binding and `excerpt_sha256` verification plus legacy-without-digest rule per R1-16/R2-24/R4-22, `config_not_found` typed empty state, non-authoritative `liveness` with Gul observation timestamp, server-side remote DTOs stripping `failure.file` and host paths per R4-19, `E22-T2` linked-worktree target reuse, production change-marker wiring, and removal of stray `--refresh`); supply a reusable Gaori I4 contract fixture binary and acceptance harness (`test/acceptance/checks/`) explicitly marked as non-normative consumer expectations with parameterized schema names for Gaori `LIVEM`/`OBSRV` handoff; verify against an isolated `gaori v0.1.20` (`671b08e`) build that pre-`OBSRV` registration fails closed at handshake as `incompatible` without affecting other areas, and verify via unit tests that flat `gaori-command-stats.v1`/`gaori-command-estimate.v1` outputs never mis-trigger envelope decoding; extend the read-only architecture guard to forbid Gaori `run`, `summarize`, `clean`, `rules`, `--output-dir` and `--summary` |
| E22-T6 | Post-release | Completed | E22-T5 | Complete Checks views verified on the E22 Gaori I4 contract fixture harness: per-worktree run list with non-authoritative `liveness` badge and Gul observation time, run detail, stats, on-demand estimates, `config_not_found` empty state, and failure excerpt expanded only on explicit user action, escaped and flagged when `redaction_configured` is false; no raw log or `--summary` path ever read |

### E23: Integrate PANEL and the Gaori observation profile and accept INIT-03

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Sections 4.1 and 4.4.
Initiative: [INIT-03](initiatives/README.md#103-init-03-workflows-and-checks),
integration and verification Epic. Entry: E22 Completed and gate K3 (Podway
`PANEL`, Gaori `LIVEM` and Gaori `OBSRV` complete, with pinned isolated
clean builds). Completion: Gul reads delivered Podway through the Rev 1.5.0
`PANEL` handshake (retaining exact-pin fallback only for recognized
pre-`PANEL` `v0.2.19`) and delivered Gaori through its envelope and running
marker against real artifacts, and E23-T4 passes.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E23-T1 | Post-release | Completed | E22-T6; K3: Podway and Gaori observation profiles | Update integration requirements under D49 and switch Gul's Podway registration, runner, contracts and Settings UI (`domain/tool_registry.go`, `clirunner/policy.go`, `contracts/documents.go`, `frontend/src/tool-registry.tsx`) to two-step probing (`--identity` first; recognized `v0.2.19` digest selects the exact-pin interim read set; other builds invoke `podway version --json --read-schemas`, `podway.read-profile-result/v1`, verifying digest parity across `--identity`, `--read-schemas` and the pin); bind Podway `(route, command)` entries to Gul read IDs with required-read fail-closed checks and malformed-handshake rejection (R5-06); add an operator-confirmed "adopt observed digest" flow in Settings UI for production release alignment under DF-057; integrate keyset-paged `archive list --limit`/`--page-token` (`podway.session-archive-list-result/v3`) and clear the pre-`PANEL` truncation notice when paged |
| E23-T2 | Post-release | Completed | E23-T1 | Reconcile Gul's E22-T5 I4 Gaori adapter, DTOs, harness and any affected E22-T6 Checks views against the delivered `LIVEM`+`OBSRV` cutover build's exact `read_schemas`, `attempt_id` wire shape, `duration_ms` representation, `excerpt_sha256` legacy rule, `git_revision`/`source.revision` marker, `failure.file` sensitivity contract and `liveness` probe; cut over Checks from fixtures to the pinned delivered real Gaori binary |
| E23-T3 | Post-release | Completed | E23-T2 | Gaori qualification on isolated real `LIVEM`+`OBSRV` cutover artifacts, including a live running check, a killed abandoned marker, verified excerpt and digest-mismatch fail-closed, scoped rerun `attempt_id` collision, `failure.file` remote canary, and unconfigured repository empty state |
| E23-T4 | Post-release | Completed | E23-T3 | INIT-03 acceptance (D42): E21-T5-aligned live acceptance campaign (`Candidate.app` SHA-256 binding, protected-tree comparisons, `evidence/aquarium/E23-T4/...` promoted evidence, isolated remote-mode browser and `Gul.app` with honest `unverified` disclosure for any unexercised physical handset) running all INIT-03 scenarios and D50 cross-isolation against pinned isolated real Podway (`PANEL` and pre-`PANEL` `v0.2.19`) and Gaori (`OBSRV-006`) builds in isolated worktrees and repositories |

### E24: Prepare Docs sync and Usage (INIT-04)

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Section 4.7. Initiative:
[INIT-04 Docs sync and Usage](initiatives/README.md#104-init-04-docs-sync-and-usage),
preparation Epic. Entry: E23 Completed. E24 reads an installed Sanho at
v0.2.10 or later (D27) and the installed Gaebokchi's current `--json` (D28).
Completion: read-only Docs sync and Usage areas. Gul never passes Sanho's
`--refresh`. Until Sanho's TASK-015 ships, Gul runs Sanho `status`, and any
other read that opens Sanho's registry, only on an explicit user request and
never polls it in the background (D34). Gul runs a Gaebokchi usage query only
on an explicit user action. A usage row that carries no `period` is labelled
as an unreported window and never assumed weekly, and no reset time is
shown. Automated tests never touch credentials or the Keychain.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E24-T1 | Post-release | Completed | E23-T4 | Sanho adapter: bare documents with the top-level error rule, lower-bound version pin compared in numeric order, registered read set run at the exact worktree root with optional Git locks disabled, registry-opening reads only on an explicit user request until Sanho's TASK-015 ships (D34), a change marker derived without the moving age field |
| E24-T2 | Post-release | Completed | E24-T1 | Gaebokchi adapter: a parsable document read as a success document on exit 0 or 1 and on an interrupted 130 or 143, declared environment, a registered runner deadline, graceful termination, one in-flight usage query |
| E24-T3 | Post-release | Completed | E24-T2 | Docs sync view per worktree, refreshed on an explicit request and not polled until Sanho's TASK-015 ships (D34): numbers shown only when their validity flags say known, paths and remote URLs kept on the Mac, untrusted text escaped. Usage view, global: last snapshot held in memory with its fetch time, refresh on explicit action only and at most once every 5 minutes from a remote origin, account label escaped, a Grok row with `ok` and 0% labelled as not a measurement (D36) |
| E24-T4 | Post-release | Completed | E24-T3 | Qualification: Sanho v0.2.10 on isolated worktrees and an isolated Sanho home; Gaebokchi on fixtures and fake provider programs, with no credential or Keychain access and no usage query used as a health probe |

### E25: Integrate the Sanho and Gaebokchi handshakes and accept INIT-04

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Sections 4.7 and 4.7a.
Initiative: [INIT-04](initiatives/README.md#104-init-04-docs-sync-and-usage),
integration and verification Epic. Entry: E24 Completed and gate K4 (Sanho
EPIC-004 and Gaebokchi EPIC-016 complete). Completion: Gul reads both tools
through their handshakes, polls Sanho only on a build that carries TASK-015,
shows `period` and `reset_at`, and E25-T2 passes.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E25-T1 | Post-release | Completed | E24-T4; K4: Sanho and Gaebokchi contracts | Switch the Sanho adapter to the `sanho version --contract --json` handshake and its `-C` target, and the Gaebokchi adapter to `read_schemas` and `errors` on `version --json`; start background polling of Sanho registry-opening reads only on a build that carries TASK-015 (D34); show Gaebokchi `period` and `reset_at` when the tool reports them |
| E25-T2 | Post-release | Completed | E25-T1 | INIT-04 acceptance (D42): E23-T4-aligned live acceptance campaign (`Candidate.app` SHA-256 binding, protected-tree comparisons, `evidence/aquarium/E25-T2/...` promoted evidence, isolated remote-mode phone-viewport browser and `Gul.app` with honest `unverified` disclosure for any unexercised physical handset) running all INIT-04 scenarios and D50 cross-isolation against the pinned delivered Sanho and Gaebokchi builds in isolated worktrees and homes, with fake provider programs and no credential or Keychain access; evidence retained in Gul |

### E26: Prepare Resources and Reviews (INIT-05)

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Sections 4.5 and 4.6.
Initiative: [INIT-05 Resources and Reviews](initiatives/README.md#105-init-05-resources-and-reviews),
preparation Epic. Entry: E25 Completed. E26 builds the final Haepari observer
adapter and Mulgae I4 adapter against reusable non-normative contract fixtures
(`test/acceptance/resources/`, `test/acceptance/reviews/`), matching E22's
Gaori fixture preparation approach, paired with env- and SHA-256-gated
isolated real-binary checks against `haepari v0.1.1` (`cc50d76`: fail-closed
`unavailable` on missing `/aquarium/v1/describe`, plus a test-only native
capture harness verifying decoder, handle stripping and NDJSON projection) and
Mulgae `027e31a` (`v0.1.28-16-g027e31a`, Makefile `RELEASE_VERSION` `v0.1.29`,
unreleased, emits `v27`: fail-closed `incompatible` handshake and rejection of
any `mulgae-command-result.*` output per interface set §2.3). Completion:
read-only Resources and Reviews areas qualified on contract fixtures and
isolated real-binary checks, with `REQ-HAEPARI-*` and `REQ-MULGAE-*` authored
under D49/D51. Every Haepari mutation stays local. A review decision is shown
as advisory, never as an approval, and Gul never starts or cancels a review.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E26-T1 | Post-release | Completed | E25-T2 | `REQ-HAEPARI-*` requirements (D49/D51), Haepari observer adapter and backend `Cockpit/Watch` Haepari admission (including new `job` selector plumbing and bounded per-job stream concurrency): `serviceclient` describe/manifest/protocol-range validation and header translation (`X-Haepari-Protocol*`), explicit state root with `EvalSymlinks`-normalized macOS 103-byte `control.sock` validation and resolved-path dialing plus pinned `installation_id`, `haepari.envelope/v1` and D52/R1-40 action-class `unavailable` mapping, single in-flight `changes/wait` invalidation and per-job NDJSON streams, closed server-side allowlist DTOs stripping handles on both local and remote browser ingresses (across Invoke and Watch, scoped to Haepari projections), Haepari read-only `archtest` guard, reusable `EPIC-011` fixture (`test/acceptance/resources/`), and env-path plus code-pinned SHA-256-gated isolated `haepari v0.1.1` (`cc50d76`) `unavailable` plus test-harness decoder/projection checks (all five Makefile locations — `Makefile` `test-unit` and `test-serial`, `scripts/validate-product-makefile.mjs` `test-serial` and `test-unit` checks, and `scripts/test-validate-product-makefile.mjs` `excludedOptins` — explicitly unset `GUL_E26_HAEPARI_BIN` and `GUL_E26_MULGAE_BIN`, with `TESTING.md` updated for direct `go test` opt-in runs) |
| E26-T2 | Post-release | Completed | E26-T1 | `REQ-MULGAE-*` requirements (D49/D51), Mulgae I4 observation adapter and backend `Cockpit/Watch` Mulgae admission: `--project-root`, `--output aquarium-json`, Rev 1.5.1 `read_schemas[]` (`target: "project"`) and static `errors[]`, complete flag policy (`--severity` in `low`, `medium`, `high`, `critical`, `blocker`, `--expected-project-binding`, pagination, continuation, `read-report` at-most-one `--role`/`--requirement`, `PurposeTerminal` excluding `read-finding`/`read-report`, declared `PATH`), server-side `.mulgae/` URI stripping on both local and remote ingresses and remote summary DTOs, Workspace `Authorize` on both polling and Invoke, 10s (`status`) and 30s (`runs list`) cadence floors across both Watch reconnects and explicit Invoke keyed per `(WorkspaceID, registrationEpoch, generation, readID, canonicalParams)` (where `canonicalParams` includes `runID`, `--cursor`, `--limit` and `--context-ref`) across all ingresses (`local`, `desktop`, `remote`) and backed by a separate bounded host-owned recent-snapshot store for `status` and `runs list` (checked with `Authorize` before hit, projected per ingress, invalidated on epoch/generation change, returning cached snapshot or `429 ActionUnavailable` within the floor, with Invoke cadence and Watch reconnect tests), host-owned (`internal/host`) `publication_receipt` cache of native bytes for `inspect`/`findings` projected per ingress (verified content reads never polled; Mac-side terminal prefetch projected for both local and remote viewers), Mulgae read-only `archtest` guard, reusable `EPIC-021` fixture (`test/acceptance/reviews/`), and env-path plus code-pinned SHA-256-gated isolated Mulgae `027e31a` (unreleased) fail-closed `incompatible` and `mulgae-command-result.*` rejection checks |
| E26-T3 | Post-release | Completed | E26-T2 | Resources views on desktop (`1440x900`) and mobile (`390x844`): resources, jobs, queue order, lock holders and waiters, read-only plain text only (no Markdown link rendering); `aq:git:repo:<sha256>` mapped to registered Workspace display names (unregistered refs shown without paths); Scenario 6 interim `mulgae:<session-id>:<run-id>` holder join fallback; `REQ-COCKPIT-010` states (`unavailable` including `installation_id` mismatch, `incompatible`, `busy`, `empty`), `REQ-COCKPIT-002` `absent` handling, epoch-resync and stale/observed-at indicators; `STORAGE_UNAVAILABLE` shown as unavailable; blocking and active-probe operations never polled |
| E26-T4 | Post-release | Completed | E26-T3 | Reviews views on desktop (`1440x900`) and mobile (`390x844`): run list with `omitted_count` unreadable-run count, `diagnostic_only` label and advisory `ci_decision`, status, inspection (`head_oid` labelled as admission HEAD per R1-39, `composite_attempts`, optional `parent_run_id`/`parent_run_ref` pending `TASK-113`/`RA-1`) and finding summaries; `REQ-COCKPIT-010` states (`unavailable`, `incompatible`, `busy`, `empty`), `REQ-COCKPIT-002` `absent` handling, epoch-resync and stale/observed-at indicators; plain-text-only rendering with provider-authored content (`read-finding`, `read-report`, `reasons[].message`) gated on verified Mac-local ingress (`ingress == local` or `ingress == desktop`, via `local_ingress`) and inert; `.mulgae/` URIs hidden on both local and remote ingresses; assembled E26 qualification covering bidirectional D50 (`dolgorae_enabled=false`) and R2-25 (Resources/Reviews mutual) isolation |

### E27: Integrate the Haepari and Mulgae observation contracts and accept INIT-05

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Sections 4.5 and 4.6.
Initiative: [INIT-05](initiatives/README.md#105-init-05-resources-and-reviews),
integration and verification Epic. Entry: E26 Completed and gate K5 (Haepari
EPIC-011, Mulgae EPIC-021 and Mulgae EPIC-022 complete; Haepari Q7 resolved by
D52 on 2026-12-09). Completion: read-only Resources and Reviews against the
delivered contracts, and E27-T5 passes.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E27-T1 | Post-release | Completed | E26-T4; K5: Haepari and Mulgae observation contracts | Haepari observer contract cutover and `REQ-HAEPARI-*` update: switch fixture pins to the delivered `EPIC-011` build, finalize `Describe`, manifest, `wait` wire format with epoch re-read, attribution, active filters and event display allowlist, and document operator Settings registration and `installation_id` lookup for the system-installed Haepari in `docs/operations.md` (read-only, D14, D52; noting upgrading or restarting the system Haepari controller stays outside both Haepari `EPIC-011` and Gul (D33) under separate Master authorization while keeping every `E26` and `E27` run strictly on isolated temporary installations) |
| E27-T2 | Post-release | Completed | E27-T1 | Mulgae observation contract cutover and `REQ-MULGAE-*` update: switch fixture pins to the delivered `EPIC-021`/`EPIC-022` build, finalize `--output aquarium-json`, `--project-root`, `runs list` opaque change marker (`source.revision`), `read_schemas`, context refs and filters, and Haepari lock attribution |
| E27-T3 | Post-release | Completed | E27-T2 | Haepari qualification against an isolated temporary Haepari installation, including R1-40 `STORAGE_UNAVAILABLE` fault-double verification |
| E27-T4 | Post-release | Completed | E27-T3 | Mulgae qualification on real Mulgae runs in isolated projects, setting `HAEPARI_HOME` explicitly to the isolated temporary Haepari installation (D52) |
| E27-T5 | Post-release | Completed | E27-T4 | INIT-05 acceptance (D42): E25-T2/E23-T4-aligned live acceptance campaign (`Gul Candidate.app` SHA-256 binding, isolated remote-mode phone-viewport Chrome `390x844` with `desktop_authority: false`, desktop Chrome `1440x900`, native `Candidate.app AX`, honest `unverified` disclosure for any unexercised physical handset, for live production shared-Haepari registration and for `STORAGE_UNAVAILABLE` if no real-tool fault mode exists, read-only metadata protected-tree comparisons covering `~/.dolgorae`, `~/Library/Application Support/Gul`, `~/.sorage`, non-test real project `.mulgae/` directories and the system Haepari state root default `~/.haepari` with concurrent-activity caveats noted, `0/0/0` cleanup, and an `aquarium.promoted-evidence/v1` package under `evidence/aquarium/E27-T5/...`) running Scenarios 1–6 (with a pinned `EPIC-021`-only Mulgae build for Scenario 6, and real Mulgae runs setting `HAEPARI_HOME` explicitly to the isolated temporary Haepari root) plus bidirectional D50 and R2-25 isolation against pinned real Haepari and Mulgae builds exclusively in an isolated temporary Haepari installation and isolated projects, with handles and `.mulgae/` URIs absent on both local and remote origins |

### E28: Prepare Handoffs and Memos (INIT-06)

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Section 4.2. Initiative:
[INIT-06 Handoffs and Memos](initiatives/README.md#106-init-06-handoffs-and-memos),
preparation Epic. Entry: E27 Completed. E28 works against Sorage's current
`/api/v1` on an isolated Sorage home. Completion: Handoff and Memo use
through Gul with the client obligations Sorage's retiring UI leaves to the
client. A stopped daemon shows as unavailable; Gul never starts it.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E28-T1 | Post-release | Completed | E27-T5 | Sorage adapter on the current `/api/v1`: native envelope and error mapping, actor on every call, per-shape entries, visibility-gated polling, list continuation, host paths and diagnostics probes kept out of remote reads and polling |
| E28-T2 | Post-release | Completed | E28-T1 | Handoff views and the first remote action set with observed-version preconditions; body only as an explicit read with effect; step-up for deletion approval, rejection and review-note removal; attachments through the download proxy; no inline HTML |
| E28-T3 | Post-release | Completed | E28-T2 | Memos: list, detail and the five mutations with keyed replay-only recovery, the unresolved-attempt gate, draft preservation and conflict handling |

### E29: Integrate the Sorage service profile and accept INIT-06

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Section 4.2. Initiative:
[INIT-06](initiatives/README.md#106-init-06-handoffs-and-memos), integration and
verification Epic. Entry: E28 Completed and gate K6 (Sorage EPIC-026
complete). Completion: Gul uses the delivered service profile, Channel reads
work, and E29-T3 delivers the parity record.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E29-T1 | Post-release | Completed | E28-T3; K6: Sorage service profile | Switch the Sorage adapter to the delivered service profile: socket or dedicated client credential, client context, describe, manifest with error table, poll mode with change markers, discovery through the daemon runtime file, attachment disposition |
| E29-T2 | Post-release | Completed | E29-T1 | Channel reads, read-only |
| E29-T3 | Post-release | Completed | E29-T2 | Sorage parity gate and INIT-06 acceptance (D42): Handoff and Memo parity qualified against the retiring Web UI's journeys on a real isolated Sorage home with the pinned delivered EPIC-026 build, through the INIT-06 scenarios, and the parity record handed to Sorage for Master's parity record that opens Sorage EPIC-027 |

### E34: Single-gateway, diagnostics, and unified UI overhaul (standalone, D53)

Detailed SOT: [Overhaul](todo/GUL-OVERHAUL.md), Sections 1–3. Scope: standalone
Gul Epic outside Initiatives (D45, D53) between Completed `INIT-06` (`E29`) and
Planned `INIT-07` (`E30`). Entry: `E29` Completed (`E34-T1`..`E34-T3` require
no Haeryong `EPIC-018` gate; `E34-T4` requires Gate K10 `Haeryong EPIC-017` +
`EPIC-018` Completed with final digests/binaries). Completion: Port/Tailscale
ON-OFF, `gul diagnose --json`, `http.rejected` host logs & `<ErrorCard>`,
Master-approved unified 9-tool design system & 8-tool UI migration
(`E29-FB-001` & `E29-FB-002` absorbed), single-gateway `/r/`·`/rd/`·`/__haeryong/loader.js`
opaque-sandbox proxy & `ViewerChannel` v3, `vendor/haeryong-k2` retirement,
Gul-native Library/Published/Draft Readers + `EPIC-012` Wiki Manager slot, and
`E34-T5` acceptance pass.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E34-T1 | Post-release | Completed | E29-T3 | Configurable Port editing, clean Tailscale ON/OFF toggle (`tailnetHost: ""`), saved vs effective vs live Serve state separation (including pending-restart and LaunchAgent flag-override precedence), structured field-level Settings validation errors, `gul diagnose --json` (5-state separation and stale-Serve / wrong-upstream detection even when `tailnet_host` is empty), `E29-FB-001` (`haeryong.go`/`transport.go`/`settings.go`/`tool-registry.tsx` structured socket-length codes preserving sentinel IDs and Korean guidance), outermost HTTP `request_id` minted ahead of each active listener's actual ingress (`protectIngress` on HTTPS and `libraryHandler` on HTTP `17425` while active; reused by `library_console.go`) with scrubbed `http.rejected` host logs (`401/403/404/409/410/429/503`), shared `<ErrorCard>` (`role="alert"`, iframe vs API separation, §2.4/§11 remote safe-reason discipline, transient `401` sign-in correlation banner) rolled out across all views with 1:1 log correlation tests, and initial `E34` requirements/ADR updates (D49, D53) |
| E34-T2 | Post-release | Completed | E34-T1 | Master-approved interactive desktop (`1440x900`, `1280x900`), tablet (`834x1194`), and mobile (`390x844`) light/dark visual prototype for the whole Gul product, followed by single-app navigation shell, `@layer` CSS and canonical breakpoint consolidation, shared primitives (`<PageHeader>`, `<SplitPane>`, `<WorkspacePicker>`, `<WorktreePicker>`, `<SubTabs>`, `<EmptyCard>`, `<Timestamp>`, `useWideLayout`, `useDocumentFocus`), keyboard navigation/focus-return management, and design-system requirements/ADR updates (D49, D53) |
| E34-T3 | Post-release | Completed | E34-T2 | Full 8 non-Haeryong tool areas migrated onto the unified shell and primitives: Settings 6-`<SubTabs>` reorganization + `ToolRegistry` readability, Dolgorae (Inbox/Sessions/Roles/Workspaces), Workflows (Podway), Checks (Gaori), Docs Sync (Sanho), Usage (Gaebokchi), Resources (Haepari), Reviews (Mulgae), and Handoffs & Memos (Sorage) with deduplicated `useWideLayout`/`useDocumentFocus` hooks and `E29-FB-002` UX polish + bounded visibility-gated Sorage daemon restart recovery absorbed, verified across desktop (`1440x900`, `1280x900`), tablet (`834x1194`), and mobile (`390x844`) light/dark (0px horizontal overflow + keyboard accessibility) |
| E34-T4 | Post-release | Completed | E34-T3; K10: Haeryong single-port opaque-sandbox and remote draft contract | Pinned Haeryong Gate K10 `schema.json` (`sha256:ad0b1d76...`), `operation-manifest.json` (`203` ops, `40` errors, `sha256:55afde5a...`), and embedded `response-sensitivity.json` (`sha256:0925edb7...`); selected and verified Gate K10 **Branch B** (`http://127.0.0.1:<libraryPort>` + main HTTPS gateway single-port proxy + grant-stripped `WKWebView` subframes in `library_darwin.m`/`library_probe_darwin.m`, verified against live isolated K10 `haeryong` in `TestBranchBWKWebViewLiveHaeryong` across `/r/`, `/rd/`, `origin === "null"`, `session_proof`, and `N1` nested hydration); removed legacy I6 v1 `renderer_mappings`/`origin_bindings.remote`/`renderer_bind_conflict`/`renderer_tailnet_first_required`/`renderer_remote_unmapped`/`/__haeryong/handoff`; implemented `internal/delivery/api/library_proxy.go` (`/r/{token}/...`, `/rd/{token}/...`, `/__haeryong/loader.js`) with live UDS peer-UID/binding checks, `RequestID` scrubbed telemetry, stripped inbound credentials, single `Aquarium-Origin` emission (`principal-end` omits `Aquarium-Origin: remote`), strict response allowlist, redirect blocking, `Sec-Fetch-Dest: document` deflection, and opaque-origin CORS; admitted remote Draft reads/`get-drafts-id-file` (attachment-only)/`/rd/` render sessions/publish/`POST .../reject`/retry (`features.ai` + `RemoteAIEnabled()`) under closed §11 DTOs while keeping `PATCH`/uploads/imports/`admin_config`/`providers`/session revocation Mac-local-only (`403`); upgraded `LibraryViewerChannel` v3 (`origin === "null"`, `session_proof`, nonce/generation, `N1` nested iframes, token-stripped `reader.open_tab`, and explicit 5-case `RenderSessionLease` recovery); updated `REQ-COCKPIT-014` & superseded `REQ-COCKPIT-015` (D49, D53–D55) |
| E34-T5 | Post-release | Completed | E34-T4 | Retire `vendor/haeryong-k2/`, migrate `library-transport.ts` types, remove `verifyHaeryongConsumable()` from `frontend/scripts/build.mjs`, delete `check-haeryong-consumable.mjs`, delete or replace `check-haeryong-consumable.test.mjs` (mandatory `make test` Bun path) and `haeryong_consumable_test.go` with retirement guards, remove `screens.css` dual chrome; deliver Gul-native Unified Library (`발행됨`/`미발행`/`전체`, dual-cursor merge, `DraftView.title`/`default_page`, `Revisit` parity, mobile cards), instant Published Reader (Files/Context/Review/**Revisit**/Notes/Lifecycle drawers, passive `"개정 초안 보기"` banner), reserved `EPIC-012` Wiki Manager slot, and Full-Page Local & Remote Draft Reader (`/cockpit/library/drafts/{draft_id}`, instant `/rd/` preview, explicit state screens, multi-page sync, stale-candidate isolation, Publish `versionDetail` resolution + `409`/`412`/lost-response/restart guards, Reject `POST .../reject`, collapsible `초안 정보·작업` drawer with local & remote `get-drafts-id-file` download and Mac-local `PATCH`/uploads/imports); converted browser & native WKWebView automated test harnesses to headless-by-default (`GUL_TEST_HEADED=1` opt-in); passed automated `E34-T5` acceptance ([Overhaul](todo/GUL-OVERHAUL.md) §3: `make test`, `make test-library-shell`, `TestNativeWailsHTTPS` and `TestBranchBWKWebViewLiveHaeryong`, consolidated headless 9-tool §3 acceptance with `390x844` TLS mobile viewport and live `410 TARGET_GONE` correlation, and promoted evidence under `evidence/aquarium/E34-T5/`; physical separate-device Tailscale phone check deferred to Master manual acceptance) |

### E30: Prepare cross-tool correlation (INIT-07)

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Section 4.8. Initiative:
[INIT-07 Cross-tool correlation](initiatives/README.md#107-init-07-cross-tool-correlation),
preparation Epic. Entry: E34 Completed (D53). Completion: the in-memory 1-hop
correlation graph and unified-design-system cross-link views pass against
isolated `../.producer-packets/` builds of the five delivered ref producers —
Dolgorae (`v0.2.0` `2e5235a3`), Podway (`v0.2.20` `d3237774` `XREFS` via 36th I4
read row `route: "session.context"` / `podway context show`), Mulgae
(`EPIC-021`/`EPIC-022` `f7032f49`), Haeryong (Gate K10 `431e5bab`, completing
document/version/capability `context_refs` projections and Documents/Jobs
`?context_ref=` filtering), and Haepari (`v0.1.2` `ddea3fcc` `EPIC-011` public
`context_refs`, keeping `aq:haepari:lock-request:*` handles out of all local and
remote browsers under §11) — plus Sanho (`EPIC-004` `d3dca298`) `log --json`
`entries[].source.application_commit` commit joins and reusable non-normative
fixtures for `Gaori CTXRF` and `Sorage EPIC-028` (D56). Graph population combines
active-view reads and Watch invalidations with bounded selection-time reverse
by-ref resolution (0 timer-driven background domain data/list/reverse-lookup
calls on inactive areas excluding `settings.listTools` health/handshake/UDS-liveness
checks, <=1 Workspace/worktree-scoped read per non-Podway inactive participating
tool per selection, <=4 uncached Podway `context show` calls per selection across
active and first-page archived sessions, §7.2 anchor click counted as 1 selection,
and 0 violations of §6.8 consumer cadence floors); a missing or unresolvable ref
is no link, never an error.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E30-T1 | Post-release | Completed | E34-T5 | Correlation requirements, ADR/architecture updates (D49), 1-hop in-memory correlation graph core keyed by tool scope, bounded selection-time reverse-lookup and §6.8 cadence/cache coordinator (`<= 1` read per non-Podway inactive tool and `<= 4` uncached Podway `context show` calls per selection), browser-wide handle-ref filtering guard (§11 `publicContextRefs`), and commit-built release-mode `../.producer-packets/` binaries (recording their newly produced SHA-256 digests in K7 and INIT-07 §9) for Dolgorae (exact commit `2e5235a3`, not tag `v0.2.0`, clean-archive release build reporting `version: "v0.2.0"` and `api_version: "v2"`), Podway (`v0.2.20` commit `d3237774`, `CARGO_INCREMENTAL=0 PODWAY_SOURCE_COMMIT=d323777460080b2a31f52cf3cbf589067d5f7b78 cargo build --release --locked -p podway-cli --bin podway` reporting `version: "v0.2.20"`), and Sanho (exact commit `d3dca298`, pinned Go `1.27.4` `go build -trimpath -ldflags "-X main.version=v0.2.11" ./cmd/sanho` reporting `version: "v0.2.11"`, non-`-dev`) |
| E30-T2 | Post-release | Completed | E30-T1 | Producer intake and reusable fixtures (D56): wire Podway `route: "session.context"` (`podway context show` in `podway.output/v4` with immutable per-session cache, `v0.2.20` tag `contract_manifest_digest` `sha256:313a71b0...`, and Store `<= 16` `LEGACY_RUNTIME_STATE_UNSUPPORTED` verification), Haeryong Gate K10 document/version/capability `context_refs` projections in `haeryong_projection.go` and Documents/Jobs `?context_ref=` router queries, Haepari Go-core graph joins, Sanho `entries[].source.application_commit` -> `aq:git:commit:<sha>` joins, and reusable non-normative contract fixtures for `Gaori CTXRF` and `Sorage EPIC-028` (list + detail DTOs and target-only `aq:sorage:channel:<uuid>`) |
| E30-T3 | Post-release | Completed | E30-T2 | Unified-design-system cross-link and filter views (D53, D56): bidirectional clickable 1-hop cross-links across Sessions, Library (documents, versions, jobs, plus Documents/Jobs `context_ref` filter UI; Drafts join via originating job or published version with zero Draft-DTO refs), Workflows, Checks (fixture), Reviews, Resources (upgrading `ContextRefList` in `resources-view.tsx` with zero `lock-request` handles on any browser), and Handoffs & Memos (fixture), target-only `aq:sorage:channel:<uuid>` navigation into read-only Channels, Docs Sync commit-join links, and Usage exclusion; lineage shown only as the owning tool returns it, verified headlessly across `1440x900`, `1280x900`, `834x1194`, and `390x844` |
| E30-T4 | Post-release | Completed | E30-T3 | Assembled `E30` qualification against isolated `../.producer-packets/` builds (commit-built Dolgorae `2e5235a3`, Podway `v0.2.20` `d3237774`, Mulgae `f7032f49`, Haepari `v0.1.2` `ddea3fcc`, Haeryong K10 `431e5bab`, release-mode Sanho `d3dca298`) plus Gaori/Sorage fixtures: live verification of cold selection-time reverse links, Scenario 5, Scenario 4's unreferenced run, Scenario 6's Dolgorae/Haeryong filters and §6.8 call-count/cadence bounds (0 inactive timer domain/list/reverse-lookup polls excluding `settings.listTools` health checks, <=1 read per non-Podway inactive tool and <=4 uncached Podway `context show` calls per selection), browser-wide handle exclusion, and D50/R2-25 isolation |

### E31: Integrate delivered refs and accept the cockpit (INIT-07)

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Section 4.8. Initiative:
[INIT-07](initiatives/README.md#107-init-07-cross-tool-correlation), integration and
verification Epic. Entry: E30 Completed and Gate K7 (`Gaori CTXRF` and `Sorage
EPIC-028` Completed alongside already-Completed `Podway XREFS` `v0.2.20` and
the D35 chain; D56). Completion: live refs returned by all participating tools
link records across areas without violating §6.8 cadence floors or browser
handle boundaries, and the assembled `E31-T2` campaign passes.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E31-T1 | Post-release | Completed | E30-T4; K7: Correlation context | Replace the `E30` Gaori and Sorage fixtures with live delivered `Gaori CTXRF` (`runs list --context-ref`, refs stored in `status.json` outside the `status_hash` inputs and in `.running.json` with invariant `summary_sha256` under `R4-21`, >187-byte scoped-id omission under §7.1 and `R1-27`/`R4-18`) and `Sorage EPIC-028` (Handoff/Memo list and detail `context_refs`, explicit JSON/multipart request-field persistence under `R1-28`/`SVC-009`, `R3-09` verbatim return filtered solely by Gul `publicContextRefs`, target-only `aq:sorage:channel:<uuid>`, and conditional `SVC-007` re-pin of `openapi-v1.json` and `/aquarium/v1/operations` SHA-256 digests if contract bytes changed), verifying live cross-links across all participating areas |
| E31-T2 | Post-release | Completed | E31-T1 | Assembled acceptance and INIT-07 acceptance (D42, D56): headless-by-default (`GUL_TEST_HEADED=1` opt-in) 4-viewport (`1440x900`, `1280x900`, `834x1194`, `390x844`) + `Gul Candidate.app` campaign against isolated `../.producer-packets/` builds of commit-built release-mode Dolgorae (`2e5235a3`, `v0.2.0`), Podway (`v0.2.20` `d3237774`), Gaori (`CTXRF`), Mulgae (`EPIC-022` `f7032f49`), Haepari (`v0.1.2` `ddea3fcc`), Sorage (`EPIC-028`), Haeryong (Gate K10 `431e5bab`), and release-mode Sanho (`d3dca298`, `v0.2.11`), verifying Scenarios 1–7, browser-wide handle omission, §6.8 cadence and per-selection call bounds, `<ErrorCard>`/`gul diagnose --json` tool-removal & D50 isolation, `0/0/0` cleanup, untouched protected trees, and promoted `evidence/aquarium/E31-T2/` bundle |

### E35: Optimize test pyramid, production testability seams, and deterministic harness (standalone, D45)

Detailed SOT: [Test Optimization](todo/GUL-TEST-OPTIMIZATION.md), Sections 1–5.
Scope: standalone Gul Epic outside Initiatives (D45) between Completed `INIT-07`
(`E31`) and Planned `INIT-08` (`E32`); requires no external producer gate.
Entry: `E31` Completed. Hard constraints: 100% external public contract and
security/migration invariance, **zero external network or external system/LLM/DB
communication in `unit` and `int`** (`unit` permits isolated local temp/loopback
`httptest` I/O while external runtime/network/LLM/test-DB boundaries belong
strictly to `e2e`), 1:1 behavioral traceability for every removed or relocated
test, failure-only diagnostic artifact retention (`0/0/0` cleanup on pass),
self-contained disjoint two-cadence verification separated by execution weight
rather than online/offline (`make test` = `test-prepare -> test-unit -> test-int -> test-e2e` [`test-e2e-system -> test-e2e-ui`] for everyday development & Tasks vs. self-contained `make test-deploy` = `test-deploy-unit -> test-deploy-int -> test-deploy-e2e` [`test-deploy-e2e-system -> test-deploy-e2e-ui`] for Epic/Initiative closeout & Version Release, keeping manual `GUL_E*_*`/`GUL_LIVE_*`/`GUL_INIT0*_*` external-binary/live-LLM campaigns separate as opt-in suites), incremental `Makefile` co-wiring so `make test` exits `0` at the end of every Task (`E35-T1`..`E35-T5`), and **zero quantitative time gates** (wall-clock measurements recorded strictly as informational observations). Completion: `E35-T1`..`E35-T5` pass full `make test`, `make test-deploy`, non-`-race` host determinism checks, and SOT/diff gates.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E35-T1 | Post-release | Completed | E31-T2 | Cycle-free stdlib-only failure-artifact & deploy-gate harness (`internal/testutil` with zero internal Gul imports + `frontend/browser/harness_artifacts.py` preserving `0700`/`0600` redacted logs, non-sensitive SQLite summary JSON, and DOM under `/private/tmp/gul-test-failures/` — excluding `localhost.pem` keys, carriers, browser profiles, and raw DB copies — on failure and `0/0/0` cleanup on pass); eight narrow zero/nil-default production testability seams (independent `host.Config.BoundaryClock` — never aliasing `SessionClock` — wired into `BrowserBoundary` as a race-safe advancing real clock with an `atomic.Int64` offset so read-polling loops never hit HTTP `429`, plus `Advance(600ms)`/`Advance(1s)` replacing real mutation-budget sleeps across `newPlatform`, `cockpit_e28_qualification_test.go`, `cockpit_mulgae_acceptance_test.go`, `library_test.go`, and `api/library_native_test.go`, fixing `E26-FB-010` without `-race`; `internal/storage/sqlite.go` skipping 24 intermediate `VACUUM INTO` backups strictly when `version == 0` while asserting `0` `.gul-migration-v*` files on fresh open and `.gul-migration-v*` creation on `version > 0` upgrade; `cmd/gul` `commandEnv`; `dolgoraev2.ManagerConfig` `LookPath`/timing/env-isolation seams; `anchors` `git` path cache; `contracts` cached cloned `SorageManifest`/`HaeryongRemoteErrorFields`; `files.Service` `watchCoalesceInterval` fixing `E6-FB-002`; and `auth.Sessions` stream-poll/lifecycle interval seams); separate `internal/testutil/hostseed` `sync.OnceValues` seeded v24 SQLite/`Argon2id`/`localhost.pem` snapshots + `checks.Build`/`reviews.Build` binary caching; ADR/architecture/spec updates (D49); `make test` passes |
| E35-T2 | Post-release | Completed | E35-T1 | Remove prose, recipe, and source-regex matching tests with 1:1 behavioral/structural conversions while co-updating `Makefile` (`test-prepare`, `test-unit`) so `make test` passes at `E35-T2` closeout: retire `scripts/validate-product-makefile.mjs` & `scripts/test-validate-product-makefile.mjs` and wire `scripts/run-hermetic-go-test.sh` (`GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off` + scrubbing all `GUL_RUN_*`, `GUL_LIVE_*`, `GUL_E*_*`, `GUL_K*_*`, `GUL_INIT0*_*`, `GUL_HAERYONG_*`, and provider API-key env vars, with unit test) and structural `Makefile`/`.gaori/tester.yaml` target-parity checks (`scripts/test-build-contracts.mjs`); remove English prose-sentence assertions in `scripts/check-sot.mjs` (retaining all structural DAG/identity/wire-table/`REQ-*`/`ADR-*`/link checks) and batch `readGitEvidence` into a single Git subprocess; convert `scripts/validate-product-package.mjs` (decouple script command strings while retaining identity/exact version pins/banned fields) and `scripts/validate-product-go-manifest.mjs` (`go mod edit -json` AST); consolidate `vendor/haeryong-k2` retirement into `internal/archtest` and frontend static security/no-`Bun.spawnSync` guards into `scripts/check-frontend-boundaries.mjs` (`test-prepare`), replacing `ko.test.ts` string-length checks and per-view/client `readFileSync` brace/JSX scanners with closed TypeScript operation unions and behavioral DOM canary/payload tests |
| E35-T3 | Post-release | Completed | E35-T2 | Exclusive 1:1 4-tier routine partition across all 33 `*_test.go`-bearing Go packages (`test-prepare` [1: `./internal/archtest`], `test-unit` [17], `test-int` [14], `test-e2e-system` [1: `./internal/desktop`], excluding the 18 zero-test packages), hermetic `scripts/run-hermetic-go-test.sh` wrapper across all `unit` and `int` runs, and self-contained disjoint `TestDeploy{Unit,Int}_*` deploy-tier classification (`DEPLOY_{UNIT,INT}_GO_PACKAGES`, `--mode routine`/`--mode deploy` split on `test-backup-gul.py` & `test-toolchain-check.sh`, keeping manual `GUL_E*_*`/`GUL_LIVE_*`/`GUL_INIT0*_*` external-binary suites untouched as opt-ins) enforced by `TestPackageTierPartitionCompleteness` and `TestDeployTierRegistryCompleteness` in `internal/archtest`, co-wiring `Makefile` (`test-unit`, `test-int`, `test-deploy-unit`, `test-deploy-int` with explicit `-timeout` ceilings, keeping `test-serial` invoking `test-int` + `check` until `T5`, and updating `test-desktop-webview` to run `./internal/desktop` once, skipping only `TestBranchBWKWebViewLiveHaeryong` and `TestInit02NativeWailsK2`, so zero tests drop between `T3` and `T4`) and `.gaori/tester.yaml` so `make test`, `make test-deploy-unit`, and `make test-deploy-int` pass in `E35-T3`; relocate misplaced unit helpers from `internal/host`, remediate `TestZeroPortSelectsFixedDefault` (`E8-FB-019`) with deterministic unit port resolution + explicit `t.Skip` on `17423` collision, adopt `internal/testutil/hostseed` snapshots in host/API fixtures and `commandEnv` in `cmd/gul`; and migrate all 13 `Bun.spawnSync` child-VM frontend test sites to in-process `dom-harness.ts` (`0` `Bun.spawnSync`, fast injected `backoffMs`) |
| E35-T4 | Post-release | Completed | E35-T3 | Split E2E and co-wire `Makefile` targets (`test-e2e-system`, `test-e2e-ui`, `test-e2e`, `test-deploy-e2e-system`, `test-deploy-e2e-ui`, `test-deploy-e2e`, `test-deploy`) + `.gaori/tester.yaml`: retire the 3 synthetic TSX-transpiling browser scripts (`verify-settings.py`, `verify-operator.py` incl. `22s` fixed wait, `verify-session-management.py`) via 1:1 migration into in-process `Bun` unit tests and real-host `verify-v2-acceptance.py` (`S1..S3, S5..S10`, keeping `S1..S10` complete in `e2e/scenarios.json` and updating `scripts/check-scenarios.mjs` `campaignScripts` to the 2 real-host scripts alongside `verify-push.py` `S4` and `verify-library-shell.py --mode routine`); move offline `decode_registered_workspace_id` checks to `e2e/test_run.py`; pre-build `./test/acceptance/v2` and `./test/acceptance/library/cmd/fixture-host` once per run (`GUL_E2E_BIN_DIR`); keep core `TestNativeWailsHTTPS` + compiled `gul` CLI smoke (isolated `HOME`/`CFFIXED_USER_HOME`/`TMPDIR`, scrubbed `DOLGORAE_*`, minimal `PATH`, pre-seeded `dolgorae_enabled: false`/`dolgorae_auto_start: false`, ephemeral `--port`, `--library-port=-1`) in `test-e2e-system`; and wire self-contained isolated `make app APP_CHANNEL=candidate` (`Gul Candidate.app`) packaging/manifest/`-tags=release`/similarly isolated `serve`/`Attach`/`diagnose --json` smoke + conditional `TestBranchBWKWebViewLiveHaeryong` (when K10 packet is present on disk), `verify-library-shell.py --mode deploy`, and the 72-case synthetic 9-area x 4-viewport x light/dark TLS `verify-correlation.py` matrix into `test-deploy-e2e`, passing both `make test` and `make test-deploy` |
| E35-T5 | Post-release | Completed | E35-T4 | Finalize zero-duplication two-cadence `Makefile` facade (`test-prepare` single `toolchain-check.sh` & no unconditional downloads; separate sequential `$(MAKE) --no-print-directory <stage>` recipe lines so `make -j` enforces ordering; thin standalone aliases `check`/`test-sot`/`test-ui`/`test-library-shell`/`test-desktop-webview`/`test-serial`; explicit hung-process `-timeout` flags on every `go test` call) and 14-command `.gaori/tester.yaml` (`timeout_sec` parent ceilings >= sequential child sums); synchronize `TESTING.md`, `AGENTS.md`, `docs/architecture.md` §17.1, `docs/implementation-memo.md` §10, and `docs/deferred-feedback.md` (`E6-FB-002`, `E8-FB-019`, `E26-FB-010` closed); and pass full `E35` Epic-closeout acceptance (`make test`, `make test-deploy`, non-`-race` host determinism, failure-artifact drill, `0/0/0` cleanup delta check, informational pre/post timing record) |

### E32: Prepare the web UI retirement and the Gul release (INIT-08)

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Section 4.9 (consumable
screen-package refresh and `R2-05`/`R3-05` handover clauses superseded by D53
and [INIT-08](initiatives/README.md#108-init-08-web-ui-retirement)). Initiative:
[INIT-08 Web UI retirement](initiatives/README.md#108-init-08-web-ui-retirement),
preparation Epic. Entry: E35 Completed (following INIT-07 E31) and gate K8 (Haeryong EPIC-012
backend API/CLI/schema/manifest complete, D53). Completion: Gul's native
`EPIC-012` Wiki Manager UI, Gul's parity preflights for Sorage and Haeryong,
non-contiguous `Release scope:` validator support, and the Gul release that
Haeryong EPIC-015 and Sorage EPIC-027 run against.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E32-T1 | Post-release | Completed | E35-T5; K8: Haeryong wiki manager | Implement Gul's native `EPIC-012` Wiki Manager UI (provider status, gate outcomes/evidence, owner approvals, persona/note management, and manager proposals) in the slots reserved by `E34-T5`, pinned to Haeryong `EPIC-012`'s delivered schema and `operation-manifest.json` digests (zero consumable screen package; specification item 11 `R2-05`/`R3-05` closed as retired under D53; remote actions strictly bounded to §10-admitted `remote: true` operations, keeping `providers` and non-admitted actions Mac-local) |
| E32-T2 | Post-release | Completed | E32-T1 | Gul parity preflights: for Haeryong, the preflight its EPIC-015 requires before TASK-015-01 (Library, search and Reader, Review, Revisit and Notes, import and download, Drafts and Maintenance, the EPIC-012 wiki-manager surfaces, Settings and Lifecycle), each Pass, Fail or Indeterminate; for Sorage, the Handoff and Memo journeys against the release candidate; records handed to both; plus extend `scripts/check-sot.mjs` and `scripts/test-sot.mjs` so Roadmap §8 `Release scope:` supports non-contiguous completed Epic sets (e.g., `E0..E31, E34, E35`) ahead of `E32-T3` |
| E32-T3 | Post-release | Completed | E32-T2 | The Gul release that Haeryong EPIC-015 and Sorage EPIC-027 run against, produced through `$aquarium:release-handler` under its own authorization; its identity recorded for both tools. At release preparation, update Roadmap §8 `Release scope:` (using the non-contiguous scope grammar delivered in `E32-T2`) to the exact completed Epics included in that release. E32-T3 itself and post-release E33 are not prerequisites for choosing that scope |

### E33: Accept Gul-only use after the web UI retirement (INIT-08)

Detailed SOT: [Cockpit](todo/GUL-COCKPIT.md), Section 4.9 (delivery/rendering
and screen-handover clauses superseded by D53–D55 and
[INIT-08](initiatives/README.md#108-init-08-web-ui-retirement)). Initiative:
[INIT-08](initiatives/README.md#108-init-08-web-ui-retirement), integration and
verification Epic. Entry: E32 Completed and gate K9 (Haeryong EPIC-015 and
Sorage EPIC-027 complete). Completion: Sorage and Haeryong are used only
through Gul, local and remote, and E33-T1 passes. Gul gains no new tool
authority.

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E33-T1 | Post-release | Completed | E32-T3; K9: Retired web UIs | INIT-08 acceptance (D42): a Gul-only walkthrough of Sorage journeys, non-superseded INIT-02 Library journeys, [Overhaul](todo/GUL-OVERHAUL.md) §3 single-gateway opaque-sandbox & Local/Remote Draft Reader journeys (superseding INIT-02 S2–S4 and separate-origin checks under D54/D55), and `EPIC-012` Wiki Manager journeys (all 20 ops `remote: false`, Mac-local only per Master 2026-12-25 & `E32-FB-001`) on Sorage `EPIC-027` (`sorage-epic027`) and headless Haeryong `EPIC-015` without its web UI or Companion, including upgrades from `sorage-epic028` / Gate K10 (`EPIC-018`) in isolated homes and profiles; the removed web routes stay absent and no journey needs them; evidence retained in Gul ([evidence/aquarium/E33-T1/manifest.json](../evidence/aquarium/E33-T1/manifest.json), with `physical_handset: unverified` and `appkit_modal_click: unverified` explicitly disclosed pending Master closeout disposition) |

### E36: Re-pin Sorage v0.2.0 contract and cross-reference TIDE (standalone, D45)

Detailed SOT: [Sorage v0.2.0 Re-Pin](todo/GUL-SORAGE-V020-REPIN.md). Initiative:
None (standalone Gul Epic outside Initiatives under D45 while `Active Initiative:
None`, executing First Impact Stage 1 `M-04` Step 3 / promoted `UDT-002` ahead of
official Gul `v0.1.1`). Entry: `E33` Completed and official `sorage v0.2.0`
(`070db9e40acc5546cb3871f2e20d577dd578fee1`) released. Completion: embedded
Sorage `SVC-007` OpenAPI 3.1 (`sha256:ffa79fec...`) and 71-operation / 74-error
manifest (`sha256:38292a68...`, retiring `ARTIFACT_TOO_LARGE` and
`CHN_TOO_LARGE`), frontend `tool-registry.tsx` + generated web bundle, historical
`E33` `EPIC-027` fail-closed constants, Current-State docs, and hermetic +
opt-in live `sorage v0.2.0` UDS verification all pass cleanly (`make test`,
`make test-deploy`, `check-sot.sh`).

| Task | Phase | Status | Predecessors | Owned result and verification |
| --- | --- | --- | --- | --- |
| E36-T1 | Post-release | Completed | E33-T1 | Re-pin Gul `SVC-007` embedded Sorage OpenAPI 3.1 (`internal/cockpit/contracts/sorage/openapi-v1.json`, `242,018`B, `sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a`) and operation manifest (`internal/cockpit/contracts/sorage/aquarium-operations.json`, `32,462`B, `sha256:38292a68da635cafb1afef1d2f94f41726ad598b9e4962012638ac7abc59dae4`, `71` ops, `39` `remote: true`, `74` static error codes with `ARTIFACT_TOO_LARGE` and `CHN_TOO_LARGE` retired) in `internal/cockpit/contracts/sorage.go` (`len(manifest.Errors) != 74`), `sorage_test.go`, `frontend/src/tool-registry.tsx` + `make generate-frontend` bundle, and `frontend/src/settings.test.tsx`; split historical `EPIC-027` digests (`1ff2e45e...` / `5644910b...`) in `internal/host/cockpit_e33_acceptance_test.go` so pre-`v0.2.0` `sorage-epic027` fails closed (`ToolIncompatible` / HTTP `409`) and add opt-in isolated live `sorage v0.2.0` UDS compatibility verification (`GUL_E36_SORAGE_BIN`); retain the 1-line `TIDE` cross-reference in [Aquarium interface set v1](aquarium-interfaces/README.md) §6 and align Current-State docs ([Operations](operations.md), [Required Specifications](required-specs.md) §5.17, [Architecture](architecture.md) §15.2.5, [Implementation Memo](implementation-memo.md), `TESTING.md`). |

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

Two off-roadmap deliveries shipped in Gul `v0.1.0` (`e50d36e`).
`EPIC-GUL-V2-001` delivered the Dolgorae v2 socket client, daemon manager,
backend and frontend cutover, and verification. `EPIC-GUL-V2-002` delivered
workspace Role management, the four-tab UI, SQLite v23, Web Push, browser
E2E and Settings parity. The implementation memo §2 records their commits.
Both retain their historical Git provenance outside the executable DAG.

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

### Deferred-Gorae and Deferred-Handoff

A separate Gorae provider does not own Dolgorae's current Orchestrated Sessions.
Future Gorae activities remain typed and independently authorized. Atomic writer
handoff remains excluded; existing Release then Acquire is not atomic. Deferred
WriteContinuation retains E4-T4 and cannot silently become a release prerequisite.

## 8. Release qualification

Release scope: E0..E31, E34, E35

The range selects registered Epics between its inclusive endpoints. Release
readiness requires all non-Deferred, non-Retired Tasks in the range and
their Epics to be Completed with phase-appropriate evidence. Requirements are in scope
when their owners belong to those Epics. Release-tier rows need explicit
promotion. Recommended-tier rows need promotion or an explicit
accepted-incomplete decision. The SOT structural checks apply to all Epics
and requirements.

Historical v0.1 rows without a release disposition remain v0.1.x release
qualification work under REQ-QA-006.

For v0.1.0, Gates C/D bind the same Dolgorae v0.1.4 / Gul candidate pair after
both complete gates and required QA. Both owners confirm readiness before
either release. Publication is separate from qualification and is not an atomic
cross-repository transaction. E16 completion is independent of Phase 5 release
verification; Gate D includes Dolgorae core/provider and Aquarium/Podway release
obligations as well as Gul. Production cutover needs E16 closeout, Gate D,
the verified compatible pair and Master's installation/backup approval.

E32-T2 extends `scripts/check-sot.mjs` and `scripts/test-sot.mjs` so this
declaration supports non-contiguous completed Epic sets (e.g.,
`E0..E31, E34, E35`), because standalone `E34` and `E35` execute ahead of
`INIT-08` (`E32`..`E33`) under D45/D53. E32-T3 updates
the declaration during release preparation to select the exact completed Epics
included in that release. Set it from the release contents at that point. E33
verifies the tool retirements after release.

E15-T21 retains the v1 dependency-lock SHA-256
`223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a`.
The combined v1/H1 generated-lock SHA-256 is
`69e6264aa8d2443a4714b22c934aaf1aa3fbe0c3334277b59226f1914f248ffd`; this adds checked v2 clients without changing
the historical v1 source pin or qualifying a v2 runtime.
