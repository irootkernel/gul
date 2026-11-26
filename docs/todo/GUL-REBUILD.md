# Gul Rebuild: Findings and Plan

| Field | Value |
| --- | --- |
| Role | Shared implementation dossier for roadmap Epics E15 (original foundation), E17 (corrected H1) and E16 (product) |
| Status | Approved by Master on 2026-10-09; Epic execution authorized. E15-T1 is Completed after M0.2..M0.4 verification and corrected-target Independent Review. E15-T2 is Completed after correcting and verifying the first M0.5 findings and the second Independent Review. E15-T3 is Completed after M1.1 verification, all three review corrections and the third Independent Review. E15-T4 is Completed after read-engine, migration and UI verification, all corrections and the final restricted Independent Review. Master stopped execution after the T4 completion commit and approved E15 continuation on 2026-10-12 against the completed H1 package. E15-T21 is Completed after contract/foundation checks and corrected-target Independent Review under delegated task acceptance. E15 is Completed after the retained-member whole-Epic audit, Independent Review and final Master acceptance; H2 returns the accepted contract/foundation scope to Dolgorae. |
| Authority | Design and acceptance reference under ADR-0055, amended by ADR-0056/0057 and the Required Specifications bridge. The roadmap owns IDs, order, status and activation. Current lifecycle authorities remain through final E16 audit/closeout. |
| Alignment | Approved by Master on 2026-10-10 for Dolgorae v0.1.4 / Gul v0.1.0; E15 execution resumed on 2026-10-12 under the approved contract/foundation plan |
| Planning corrections | Approved by Master on 2026-10-10; draft-version ownership, foreground allocation, rendezvous order, append-only migrations, local query cost and final real-account acceptance are Required State |
| Contract | E17-T1 selects corrected H1 at 0927cbf87b0a3ba37c8509016c99f14c3f9f3c29; original H1/H2 and Gate A remain historical. TASK-092 Gate A delta and the matching fixed H3 are confirmed; Section 0.3 binds the selected inputs. Section 0.3 records the selected inputs and their applicability. |
| Active task | None. E15, E17 and E16-T1..T16 are Completed. E16-T16 completed its scoped corrections after the first whole-product audit. Successor E16 validation remains due. The [Phase 4 member evidence](../../evidence/aquarium/E16-T16/external-handoff/8904e66c1fb8178022d9970b0527b0e31f39b4eddffc2f829946cba0e50bcf2f/manifest.json) records the original member candidate and its qualification limits. |

At diagnosis, every first-release Epic except E9 was marked Completed. Master
then approved moving E9 qualification into E15; E9 is now Retired. Hands-on
use showed that Gul was not usable. This dossier records the
analysis behind that gap, the decisions Master approved, and a plan that later
sessions can carry out one task group at a time.

## 0. Session protocol

Every implementation session follows the same loop:

1. Read the canonical roadmap and this progress log. Select the next registered
   E15/E17/E16 Task using its predecessors and the single active-task rule. Section 6.1
   maps E15/E16 Tasks to the technical M checklists; E17 follows Section 0.2.
   An unchecked M item does not allocate a Task or override roadmap order.
2. Confirm the Task's preconditions, including any pending confirmation in
   Section 3.3 and the operation-specific approvals below.
3. Implement and verify the Task's owned outputs, milestone exit criteria and
   relevant Section 4 scenarios. Use the current Aquarium workflow through
   final E16 audit/closeout.
4. Record technical checklist progress and a log row. Synchronize the roadmap
   and source-of-truth evidence before claiming Task completion, and report
   the result and any skipped checks to Master.

Earlier rebuild checkpoints used three-reviewer `independent-review` in place
of Mulgae. Preserve their reports, findings and consumed budgets under those
historical identities. On 2026-11-07, Master selected Herdr/Claude for future
technical reviews and requested next-session Epic Squad execution. Section 0.3
separates that review route from Squad's TE/EE and independent TO assessments;
no historical report is relabelled and no budget is reset.

The previously approved E15 execution envelope delegates acceptance and one completion
commit per Task, plus one commit per verified owned correction group within
the workflow's remediation budget. These grants override the original
operation-time approval requirement for those commits only. Final Epic
acceptance remains Master's decision. The final transition exception moves to
the product closeout, without moving the final document-authority transition into E15. The 2026-10-12 plan approval reactivates bounded E15 execution. After
the final E16 closeout commit and verified
Podway terminal disposition, one additional documentation/tool-authority
transition commit is allowed for the exact preverified candidate accepted by
Master at final closeout. Current authorities remain until then.

Tags, app installation, Tailscale Serve changes, use of the real Dolgorae
gateway and the live-installation cutover each still need Master's explicit
approval at the time they happen. On 2026-11-08, Master approved the prepared
T3 accountless native Gate B and delegated its harness corrections and retries
to CO within the same isolation, effects and cleanup. CO records and checks each
attempt's concrete packet; unknown accepted operations are recovered, and
unsettled owned cleanup blocks another attempt. This bounded T3 delegation does
not authorize paid providers, personal live state, installation, trust/Tailscale
changes, account/VM creation, publication or H4 delivery. Live-data backup and restoration also
retain the approval boundary below.

Protect the live installation:

- Do not open, migrate or modify `~/Library/Application Support/Gul`,
  `~/.dolgorae` or a workspace's `.dolgorae/` without a fresh paired backup
  (Section 7) and Master's approval.
- Do not stop or signal the running Gul.app or its Dolgorae child unless Master
  approves.
- Use a separate data directory and port for development, never the production
  pair. Until the M0.5 guard exists, pass both explicitly.
- Only one real Dolgorae gateway runs per HOME. Test against the real gateway
  only in an approved window, or under an isolated HOME.

### 0.1 Joint-release alignment, 2026-10-10

The provider request uses Dolgorae baseline
`c1edeb17b9046a75bd8d31f67e9de934d89ed05a` and Gul committed-T4 baseline
`2db9c4f12f88d5ee36810377248efcaf9bf4110c`. Provider sources are
`docs/roadmap/README.md`, `docs/todo/TODO-DOLGORAE-V014-RELEASE-ALIGNMENT.md`,
its specifications/ADRs and checked `docs/protocol/` artifacts. The request
defines required work. TASK-068 publishes the implementation contract and
TASK-069 records agreement. A sibling worktree or this dossier cannot replace that pin.

ADR-0057 replaces the earlier partial-acknowledgement/concurrent-campaign
schedule with the five-phase sequence below. T1..T4 keep their completed scope;
E15-T21 corrects the foundation against checked fixtures. The product scopes
formerly T5..T20 now belong to E16-T1..T16. Draft CAS, conditional cleanup,
immutable replay, attachment references, stream fairness, bounded reads,
append-only migrations and all prior scenarios remain required. Documentation
approval starts no Task, managed session, runtime operation or release.

### 0.2 Whole-Epic sequence, acceptance and handoffs

| Phase | Execution and external entry | Acceptance and closeout |
| --- | --- | --- |
| 1 | Dolgorae EPIC-018 contains TASK-067/068; TASK-069 moves to EPIC-019 | Qualified immutable contract package and checked fixtures; provider contract Epic closes before Gul entry |
| 2 | Gul E15, after completed Phase 1 and E2; retained completed T1..T4 plus T21 | Exact pin/generation/fixtures, G4-1..7, foreground allocation/fairness, direct bounded queries and migration rules with scoped tests; scenario ownership and Phase 2 package; foundation audit, Master acceptance and Epic closeout; no TASK-069/runtime/campaign wait |
| 3 | Dolgorae EPIC-019 starts with TASK-069 consuming completed E15; then EPIC-020, EPIC-009, EPIC-021 | Gate A and fixed runnable v0.1.4 candidate with every required capability; all four Epics close before Gul product entry |
| 4 | Gul E16 after E15 closeout, Gate A and completed Phase 3 handoff | E16-T1..T16 implement and verify all product obligations; early native slice in E16-T3; final Gul-owned campaign/evidence in E16-T16; product audit, Master acceptance and closeout without TASK-088/089 or Gates C/D |
| 5 | Dolgorae EPIC-022 after completed E16 Phase 4 output | TASK-088 independently verifies exact-pair evidence; TASK-089 completes the core/provider, Aquarium, Podway and Gul release handoff; Gates C/D and separate publication workflows |

The normal schedule has four repository handoffs. Except for the separately
registered bounded correction exchange below, no Gul Task stays active while
Phase 3 executes; none stays active during Phase 5. E15 closeout retains this
shared dossier and all lifecycle authorities for E16. Only final E16
audit/acceptance/closeout may promote the prepared M7 document/tool transition;
retain permanent history and
handoff evidence for the later consumer. Existing E15 execution grants retain
their scope; E16 binds its workflow envelope when execution is separately
resumed. This amendment grants no member execution, commit or release authority.

#### H1 release-proof correction, approved 2026-10-16

Master approved E17-T1 execution on 2026-10-17 against Dolgorae
`0927cbf87b0a3ba37c8509016c99f14c3f9f3c29` and raw lock SHA-256
`5900393481ed200c6ef4eadab96b034d679f3e4cc6b0d42b764c4211c94a862a`.
Use three-reviewer Independent Review without Podway. Implementation, checks and
delta H2 preparation were authorized. After the required checks and three clean
independent reviews, Master accepted E17/E17-T1 and authorized completion and
Sorage delivery. On 2026-10-29, Master reported that Dolgorae accepted TASK-092;
the upstream acceptance artifact has not been independently checked in this
update. H3 remains pending and must identify the accepted selection at E16 entry.
Master confirms the producer make test passed; that is user-run
evidence, not an agent rerun. The planning notice below retains its original scope.

Master approved planning on 2026-10-16 for later Gul adoption and development.
That coordination notice supplied no replacement commit or checksum and changed
no pin or completed E15 evidence. The E17 execution selection above supersedes
that delivery wait; E16 stays Planned. The roadmap's Section 2.2 records this exception to
the normal four handoffs. Dolgorae owns its correction Epic/Task registration.

The required order is corrected H1 delivery, Gul package adoption and delta H2,
independent Dolgorae Gate A delta acceptance, resumed EPIC-020 and complete H3,
then Gul E16 development. These steps run sequentially; no Gul Task remains
active while waiting for Dolgorae.

Release remains an S lifecycle operation. Dolgorae supplies
`dolgorae.member-release-proof/v1` in the changed JSON
`disposition_proof.release_receipt` branch and owns its durable state, migration,
validation and public projection. Keep existing K receipts and eight digest
domains. This correction requires no Gul RPC, Protobuf or UI change. A schema
label alone cannot authorize a changed package.

Once corrected H1 arrives, Gul must:

- Before any repin, bind the exact producer commit and raw lock checksum to an
  owner-authorized execution envelope. Register the bounded Gul correction work
  unit in the canonical roadmap/identity registry, with its owning Epic/Task,
  checks, acceptance and commit attribution. Preserve completed E15 and Planned
  E16. Complete Gul-owned work before waiting for the producer's delta acceptance;
  delta H2 transmission uses explicitly authorized broker scope. No ID or active
  unit is created by this planning amendment.
- Compare the original and corrected lock inventories before replacing the
  mirror, retaining the original commit/checksum as the baseline. Classify every
  changed artifact and compare the local generated-lock/output inventory after
  generation. The JSON proof/schema/fixture/validator changes and corresponding
  package metadata are the expected correction. Confirm the public-v2 proto,
  descriptor and manifest digests against the original H2, agreement with
  `internal/provider/h1.go`'s `H1Descriptor`, unchanged wire/binding bytes where
  inputs are unchanged, the 14-method keyed set, both releases remaining S with
  no keyed lookup, all eight digest domains and their accepted vectors, and the
  existing outer Machine/facade generations. Source comments can change descriptor identity.
  Unexplained differences or changes outside this agreed correction stop adoption
  until their impact and revised execution scope are explicitly accepted; do not
  patch the admission constant merely to make the check pass.
- Update the H1 source mirror, pin, fixed identity checks and affected generated
  inventories through the existing pipeline. Include the delta H2 export path:
  the current `scripts/export-e15-h2.py` accepts only the original H1 identity.
- Add a Gul contract-only Python JSON Schema check to `make contract-check`,
  also reached by the existing `make test-int`/`make test` pipeline. Use the selected
  corrected H1's schemas and bounded positive/negative fixture inventory, with
  `jsonschema` and `referencing` versions locked in Gul's check dependencies from
  that package's qualified validation requirements. Use Gul's pinned Python
  prerequisite and an isolated dependency environment; no ad hoc unpinned install
  or mutable producer checkout is an acceptance input. Reuse applicable producer
  schema-validation logic; adapt only the fixture selection and local paths.
  Missing required cases, an invalid positive or an accepted negative fail the
  check. Checksum and digest-vector success alone cannot count as fixture execution.
- For both external and managed mappings, validate idle/null and settled released
  positives, plus released/null, idle/non-null, K-receipt substitution, malformed
  proof and schema-level scope/release-kind mismatch refusals. Retain unchanged
  K-receipt regressions. Dynamic subject/authority bindings, result-observation
  freshness, unsettled-work refusal, response loss/restart and recovery remain
  provider runtime qualification; static schema results cannot certify them.
  Run affected foundation regressions and the required serial `make test`.
- Return delta H2 bound to the selected H1 and validated Gul candidate, with
  the artifact-change classification, exact check commands, tool/dependency
  versions, schema/fixture identities, case results, limits and explicit disposition
  of the latest foundation changes. Distinguish locally executed contract checks
  from external provider evidence and unexercised runtime behavior.
  Preserve original H2/evidence and require independent Gate A delta acceptance
  before dependent implementation uses the corrected selection. H3 must bind
  that accepted contract selection.

Original Gate A names foundation `33a0910`; the current H2 names `a0a6ac5`.
Their exact identities and acceptance boundaries are recorded in
[E15-H2](../handoffs/E15-H2.md). The correction delta must explicitly account for
these later foundation changes.

#### Phase 2 package: completed contract/foundation acknowledgement

E15 closeout produces one durable handoff for TASK-069. It identifies:

- Completed E15/T21 and retained T1..T4 scope, source/closeout revisions and
  scoped review disposition; no partial-Task receipt substitutes for completion.
- Immutable TASK-068 revision and contract/descriptor/client/credential/policy/
  limit/error/effect/fixture digests, reproducible generated gRPC surfaces and
  retained version-qualified v1 authorities.
- G4 correction, foreground/fairness, bounded query and additive-migration test
  results, including fixture assumptions and unexercised runtime boundaries.
- Every consumer scenario and regression owner in Section 6.1, harness command/
  environment/output requirements, timing origin/clock correlation and watch
  cancellation/resume expectations for TASK-069 agreement.

Use the repository's reviewed tracked `aquarium.promoted-evidence/v1` package
under `evidence/aquarium/` when retaining downstream evidence, with a digest-bound
manifest and bounded redacted attachments. Runtime `.mulgae/`, `.gaori/runs/`
and `.podway/runtime/` paths are not durable handoff identities. The package is
planned output; this documentation amendment does not create or qualify it.
E15's fixture acceptance does not advertise unexercised provider capabilities.
TASK-069 consumes the finished package only after E15 closes.

#### Phase 4 package: tested product and inspectable campaign

Build the intended Gul v0.1.0 artifact before E16-T16 final qualification and
retain its exact tested bytes alongside the fixed Phase 3 Dolgorae candidate.
E16-T16 records and publishes its campaign evidence; E16 closeout adds audit and
disposition to the durable handoff. Member Tasks do not wait for their own Epic
closeout. The completed handoff identifies:

- Exact provider/Gul source revisions, binary/app/package checksums, contract
  lock/descriptor digests, Codex app-server runtime and harness revisions/pins.
- Scenario results, own final QA/checks, review/closeout evidence and execution
  conditions: hardware, OS/browser/device/network, workload/dataset, isolated
  roots, timing origin and authorization scope; no credentials/protected answers.
- Independently inspectable redacted provider observations linked to scenario
  actions, receipts/operation identities and result/digest checks, sufficient
  for TASK-088 verification without relying on an active Gul Task.
- Separate actual-runtime deterministic integration/fault and 24 h soak evidence,
  separately authorized bounded real-account flow, and required iPhone/iPad/
  desktop/Wails/headless, network/reconnect/recovery/performance evidence.

Retain the package through the final handoff under the same tracked evidence
policy. TASK-088 normally verifies the completed artifact and observations;
TASK-089 consumes its accepted results. Neither blocks E16 completion. Shared
Gate C stays pending until TASK-088 accepts the independently verified campaign;
Gate D/publication stay pending until final release handoff.

Dolgorae owns core/provider QA and coordinates release-scoped Aquarium and
Podway acceptance with their owners. Unresolved gates block Gate D even after
E16 is complete; they are not Phase 4 entry conditions. Gul gains no Aquarium
orchestration/judgment, Podway progression authority or Podway UI.

A provider candidate change requires explicit impact assessment and refreshed
affected integration evidence. A Gul implementation change requires recorded
corrective work, new candidate identity and requalification. Record acceptance
blockers and explicitly amend the corrective sequence; do not mark incomplete
work complete, keep completed Tasks active or silently interleave Epics. A
later independent QA reuse does not reopen the completed historical Task.

### 0.3 E16 Epic Squad execution brief, 2026-11-07

Master approved this documentation preparation and next-session Squad delivery.
Reuse E16 and E16-T1..T16; allocate no duplicate Epic or Task. All remain Planned,
with Active Task None. This preparation starts no agent, managed session or
product runtime and authorizes no staging, commit or publication.

#### Fixed provider and starting product

Gul's starting commit is `27ebc86b9e63f62db61d5e12576e4e231c735a6e`.
Preserve its v2 mission-control UI, local GetDraft/SaveDraft/UpdateSession RPCs
and checked outputs. They are preparation, not accepted E16 implementation.
E15 and E17 remain Completed; historical E15-T5..T20 remain Retired.

The inspected Dolgorae roadmap at
`3c7cc394b2d24711010090003a16daa266cf3042` records Phase 3 complete and
EPIC-022 Planned. Its TASK-092 Gate A addendum accepts Gul
`bf6f4e7657d3094a0d007ff34ea7a8fcecb928a7` and corrected H1 below.
The H3 handoff's older whole-Epic-pending state is historical; its fixed artifact
is unchanged by the later lifecycle closeout.

The following table records the original H3 selection, superseded for current
T3 execution by the TASK-093 selection below.

| Input | Original H3 selection |
| --- | --- |
| H3 handoff bytes | SHA-256 `a5e7f87e16b83aaa9277418064ef8726313d7073d431c934eb6632e3eca8d7ba` |
| Product source | Dolgorae `465ec4e40276334607f1c1b7489f3a426638b491` |
| Runnable artifact | v0.1.4, aarch64-apple-darwin, mode 0500; SHA-256 `29bf1d2ac6e8943ba3054fa84362b1278b65f8ec1bc101e07cb3e910747ad205` |
| Distribution archive | SHA-256 `e702a55bac12707c4baf1dbc11c757d95595cb17a99af85db4f204556937484f`; 83 members, same binary and admitted skill bytes |
| Skill inventory | 81 files; SHA-256 `802bbc4a0f03546d98b61e7cd1536d5bc78c02f3dfdb6dafdde75ccf8bb4b215` over compact UTF-8 JSON with sorted object keys and no final newline |
| H1 source | `0927cbf87b0a3ba37c8509016c99f14c3f9f3c29`, matching Gul's existing pin |
| H1 lock / archive | SHA-256 `5900393481ed200c6ef4eadab96b034d679f3e4cc6b0d42b764c4211c94a862a` / `9b8427b6958b6ef9323dfcea1a512ee3ba070a9e594076613abfc98849012e3c` |
| Codex runtime | 0.164.0; binary SHA-256 `d8990e3ee7acfbc26f91265b12a1a83f0fee40d0e0f8f1f40a37d4ec21f499cf`; companion `416721e33af8822041dc650793512b3e58d43e0be4f3a5c6187eb4dfaad3148a` |
| Claude runtime | 2.1.310; SHA-256 `ffb64331bc0ee1b69efb7c2c428bd3ab516bc31b75bf60886b356c97c1c25ffd` |
| Qualified Podway consumer | 0.2.15, contract generation 1; binary SHA-256 `dece7fecd90eaf6130b330e2cb70e98532f3e6b73950227cc2ff935a8be8e5ae`; archive `05e596335ce891192b181ed89dce4fa9ca5dbbe19f4cc5745ea324439e4d2598` |
| Aquarium consumer | source `db132845624c24bb4d0a889503b35a2a59b2571d`; archive SHA-256 `542a7836dee2d412b06f6c78e16712124cce8f89c14413d943c1bd3fab5454e9` |

Execution must obtain the retained handoff and referenced artifacts from Master,
then recheck their bytes and accessibility before starting E16-T1. Temporary
locators are supplied in the execution conversation, not durable evidence IDs.
The source commit is an external unchanged-build-input binding: the archive
retains its actual build-time tree, with no rebuild at the completion commit.
Do not rebuild H3, select a PATH substitute, repin H1 or treat the current
producer checkout as the selected artifact. Changed inputs require explicit
impact assessment and affected requalification.

#### Historical TASK-093 replacement

Master selected a corrected H3 on 2026-11-08 for continued E16-T3 execution.
This selection supersedes only the current H3 identity in the original
`squad-brief:whole` clause. The original clause, table, artifacts and failed
attempts remain historical evidence. The released provider pin and adopted H1
are unchanged.

| Input | Current selection |
| --- | --- |
| H3 delivery | Sorage Handoff `1252ccb8-6ffe-407e-a7a5-dda24c86602e`, Revision 2; body SHA-256 `0f31b685b9591140cad9d3c6743c9a2359ba09b9760eaca1d70f496c3e3e8535` |
| Product source | `9c9b9de96624c31b74f77f91d5843c2227c85da5`; final delivery `b7dd4c8e443086e26bb8d76dae6d8713cee30a03` changes roadmap prose only |
| Runnable artifact | v0.1.4, aarch64-apple-darwin, mode 0500; SHA-256 `e4a760cbb0bddd198a00ef8541b651a985b0b8c1c615c357c841847ce278c061` |
| Distribution archive | SHA-256 `7e01734fa9ee93fe501b0b96e8a544acbe82123e056f2321e12b17c15abb5e94`; 83 members |
| Package inventory | 82 content files; SHA-256 `794885d1cd2bda8b7e6436b103b209ee7c8cdf2fe33a44c04e2a84bc7dac0f69` over compact UTF-8 JSON with sorted object keys and no final newline; separate from the original skill inventory |
| Skill closure | Package admission record SHA-256 `20008885e4ac5b688d767a343139f9a1734f89ba81d83c4a92ceea5dc1a670e4`; exact skill contents are bound by package manifest SHA-256 `8402b66f135657343dffc1583ab80063e265d50c6dc167df54d8f028d45d79e8` |
| H1 | Unchanged source, delivered lock and archive from the original table; public-v2 descriptor SHA-256 `89610f4d3434bed95626ee7d495e0c3a8712f7354d3e385598e121a485e0e8f8` |
| Provider checked lock | `55bd409f67c37ea68f046ff1e0ffc04c893cb08ea95b7df9ca237f1d974d65f0`; a separate domain from the unchanged delivered H1 lock |
| Codex, Claude, Podway, Aquarium | Versions, source and binary/companion/archive pins unchanged from the original table |

The replacement advertises and registers both required public-v2 Observation
methods. Its frozen endpoint and captured-page checks satisfy the reported
producer availability gap. They do not establish actual Gul Gate B or producer
overall acceptance. The read-only provisioning capture helper is linked to the
replacement's exact qualified library; fresh private Profile and provisioning
inputs replaced the retired attempts' inputs. This selection and its failed
attempts remain historical; the TASK-094 table below owns the current selection.
Master's same-scope execution and correction delegation continues. Actual Gul
Gate B, affected result reconciliation and member acceptance remain due.

#### TASK-094 sequential-Turn replacement (historical selection)

On 2026-11-09, Master directed continued execution after verification of the
TASK-094 correction reply. This supersedes only the current H3 image selection;
the published provider pin, adopted H1 and pinned native executable pair remain
unchanged. The TASK-093 input and native failures retain their original identity.

| Input | Current selection |
| --- | --- |
| H3 delivery | Dolgorae recipient comment on Sorage Handoff `75c79481-498f-4f65-9418-33cf82e60c2f`, target Revision 1, observed Row Version 2 |
| Product source/tree | `c64e614906184f19681181c0fe3824030b008bee` / `8f3e9d0885fc7913c7b359e12d862f489bd01e5f` |
| Runnable artifact | v0.1.4, ordinary aarch64-apple-darwin; SHA-256 `2874da9c6e1125554742bbd16c84f42ae9c2e031e21dbca5959d4020c9e57044` |
| Distribution archive | SHA-256 `f117a15c79c9961f0621cd791dd2c804b121d53ddd13d67ef3cbebb145cbeb14` |
| Qualified handoff manifest | SHA-256 `fcfc1a4b6f14ad172230abc7d1637df52835cc40292145a8542da35b93653958` |
| H1 and native inputs | Delivered H1 source/lock/archive, public-v2 descriptor, Codex 0.164.0 and companion pins unchanged from the preceding selections |

CO compared 615 compiled inputs and 22 accepted files with the committed source,
and verified the image, archive, manifest and its 12 evidence references. The
producer's original native and consumer records cover sequential WRITE, typed
permission/MCP interaction, background refusal, schema-4 Close/Recover, writer
release, original identity and gateway replacement. They qualify the producer
scope; actual Gul Gate B remains a separate consumer obligation. Intermediate
producer records retain their original pending statements and are interpreted
with the final native and full-gate receipts.

CO adopts the replacement's retained-Close cleanup authority from
Dolgorae `docs/specs/dolgorae-v014-close-recovery.md` at source commit
`c64e614906184f19681181c0fe3824030b008bee`, file SHA-256
`906dca5da49262c39ed31c86c301e6812369c4aa6609e647ab9543cbf0376355`.
It supplements the unchanged H1 wire pin: a generation-3/4 Primary Close becomes
terminal only after exact owned-generation absence and original Profile
membership retirement are proved. A fresh authenticated original-close-correlated
terminal modern aggregate, Closed root, empty work counters, no recovery and released
Writer therefore proves settlement even when the live post-close background
census is UNVERIFIED. That value is preserved; it is never relabelled as verified
absence. ACTIVE, unspecified/unknown background, nonterminal aggregate, pending
work, recovery and retained Writer still block terminal confirmation.

This table retains the historical selection. Current pins are owned by
`internal/gateway/development_candidate.go`, `test/native/live.py` and
`test/native/README.md` under the TASK-094 PID-generation selection below. The read-only provisioning helper must bind the replacement
library and fresh private inputs. Master continued the same bounded correction,
execution and cleanup grant. No old fixture is reused and no old failure is
converted into a replacement pass.

#### Current TASK-094 PID-generation correction

Master resumed execution on 2026-11-11 after the separately delivered correction.
This replaces only the development H3 image; published admission, H1 and native
Codex/companion inputs remain unchanged. Earlier failures and source-bound
results retain their identities.

| Input | Current selection |
| --- | --- |
| H3 delivery | Separately delivered frozen TASK-094 correction |
| Product source/tree | `d40303b4df3a95acf3ba2758e54a46d6d2838e40` / `11c95871b3b9831649b6585238dd5f6a20841267` |
| Ordinary macOS arm64 binary | SHA-256 `e676dabc8b6ea2703cdf21003bddf572a5d18be48d53a923525df0bd3b1ead1d` |
| Distribution archive | SHA-256 `7e06a570edd726a57b9b114212b52e8de9ae316365b1554f89a726b830cdd0d3` |
| Handoff manifest | SHA-256 `58887c5c02f6ecb18ac3d6893126c8673da6b93b60cfda97e27e74ad3d21cea6` |
| Contract/native inputs | H1, public-v2 descriptor, Codex 0.164.0 and companion unchanged |

CO checked the artifact, archive, manifest and all 107 packaged file hashes.
Producer records bind caller/session, external Codex, external Claude and managed
successes to this exact image. They do not replace Gul's functional qualification.
The correction restricts inventory retirement by generation, owner-root and
recorded process identity. The original failed Gul and producer namespaces remain
preserved. The retained-Close authority above is unchanged.

The resumed consumer check targets Worker loss and permitted original-Run
recovery in fresh private roots. It runs no performance campaign. Unaffected
history/UI/source evidence remains reusable with its original image binding.
Selection does not grant a new-key replay, original native07 repair, installation,
publication or operation on producer-owned failed namespaces.

The scoped check now has direct evidence of exact-worker SIGTERM, five absence
samples, fresh public Close eligibility and consent, same-Run CLOSED/Writer-none,
and separate fixture cleanup with five final absence samples. A stale receipt
hash caused the driver to exit 1; that result remains unchanged. The current Go
validator accepts the retained actual receipt after replacing its old literal
with the gateway's selected H3 constant. EE and the independent technical reviewer
confirmed the bounded settlement evidence without requiring another fault run.
CO accepts that functional criterion. RecoverRun and whole-campaign passage are
not inferred. Focused build-handoff and mixed-workspace checks subsequently
completed, including their separate fixture cleanup. The independent T4 member
assessments and locally verified document/integrity corrections support CO's
delegated acceptance. E16-T4 is Completed. T5 subsequently completed its early
packaging and bounded recovery rehearsal; its separate evidence is in the
implementation memo. E16-T1..T16 are Completed.

#### Configuration and evidence applicability

H3 qualifies actual orchestration with accountless scripted loopback
`gpt-5.6-luna` / `claude-sonnet-4-6`; it does not qualify model cognition,
real-account behavior or actual Gul. Each run uses isolated HOME, configuration,
cache, workspace, Profile and Controller carriers with explicit native inputs,
original input/result/receipt comparisons and process/image observations.

The producer's setup authority is `docs/implementation-tips/README.md` at the
selected source. H3 names ordinary-host, managed, caller and Aquarium runners.
Use original launch arguments, minimal environment and independently pinned
read-only helpers when interpreting those results. Helpers are not production
fallbacks. Normal cases use no fault library; gap cases use the separately
selected non-shipped syscall fault library. Keep those configurations distinct.

Native g3/g4 positives used the older harness; the corrected g5 Claude gap run
and the explicit harness-applicability supplement qualify only their stated
scope. Preserve original negative cases. The provider's default gate is resumed
ordered-layer evidence, with the original whole `make test` exit 2 retained;
it is not one successful whole invocation. No hosted CI, Gul campaign, release,
global installation or dormant-backend activation follows from H3.

E16-T3 implements Gul's own opt-in `make test-live` against the agreed contract,
using actual Gul, fixed H3 and pinned actual Codex app-server with loopback
Responses. Isolate HOME, CODEX_HOME, workspace and Gul data; bind command,
environment, harness revision, artifacts and original public-interface outputs.
Do not rerun all producer consumer campaigns as a substitute for actual Gul.

#### Squad delivery and independent assessment

Use `aquarium:epic-squad`, not the earlier Handler delivery proposal.
Preserve the E16 Podway opt-out: no session discovery, start or mutation.
Do not create a Codex goal without a separate explicit request.

| Responsibility | Assignment |
| --- | --- |
| Coordinator | Own scope, product review, exact Writer transfers, decisions, delegated acceptance and authorized commit handoffs |
| Epic Evaluator | One continuous independent Epic context across Tasks, contribution assessments, integration and closeout |
| Task Evaluator | Separate Task-scoped instance assessing detailed plans and results |
| Task Operators | Task-scoped planning/implementation/check work and separate non-authoring independent assessments |
| Support | Optional bounded facts/checks only; cannot replace required evaluators or reviewers |
| Technical review | Master selected Herdr with a fresh Claude main reviewer and native children, including UI expertise when relevant; separate from TE/EE assessments |

Only one Writer may modify project files at a time. Retain the earlier single
Cursor writer / AGY evaluation preference as context, but it supplies no complete
Squad CLI/model profile. Resolve required profiles with Master at entry; never
guess model IDs or silently replace an explicit profile with a native default.
Omitted whole profiles otherwise follow the installed Squad native defaults.
CLI/model profiles select Herdr; technical-review selection does not configure
the Squad roles.

Keep one active Task, in T1..T16 dependency order from Section 6.1. For each
Task, satisfy both Task-plan and scoped Epic-plan assessments before Writer
delivery. Freeze the implementation, tests and affected documents after
self-verification. Obtain independent first views before sharing peer verdicts:
TE plus one non-authoring TO for standard risk, or TE plus two for elevated
risk; EE separately evaluates the Task's Epic contribution. Persistence,
authorization, concurrency, recovery and other high-consequence changes require
elevated coverage. Authors of the plan or implementation cannot supply its
independent result assessment.

Classify the complete issue set and retain original findings and priorities.
Use verified local closure for eligible fixes; seek affected independent judgment
when required. Do not recall the whole panel just because a hash changed.
Final integration requires EE and at least two fresh non-authoring TOs plus
Coordinator product review. Schedule review waves within actual concurrency
limits without reducing coverage. Retire Task participants only after their
results, configuration and pending effects are accounted for.

The next session must bind a fresh E16 execution envelope covering bounded
implementation/checks, selected reviews, eligible evidence promotion, scoped
staging, delegated exact member/correction acceptance, separate member and
correction commit grants, internal integration and a conditional closeout commit
after Master's actual overall acceptance. E15 grants and this documentation
approval do not authorize E16 commits. Use the actual `aquarium:epic-squad`
origin; never reinterpret old Handler or independent-review evidence.

#### Final campaign and H4 delivery

T1..T13 build the product and prepare operations/documentation; T14/T15 qualify
integration and security; T16 completes Section 8 and S1..S10 on retained intended
Gul v0.1.0 bytes. Required evidence includes actual-runtime deterministic faults,
24-hour three-client soak with sleep/wake and gateway kill, required
iPhone/iPad/desktop/Wails/headless flows, final-pair v12/v13 upgrade/restore,
foreground/background and accumulated-history query measurements, and the
separately authorized bounded real-account flow.

The network requirement is confirmed; actual gateway/native, account, device,
Serve, live backup/restore, installation and publication effects retain their
existing operation-specific authority. Preserve production data/processes.
Missing approval or required device/account evidence remains a completion gap.

T16 produces the tested product/campaign package in Section 0.2; closeout adds
the whole-Epic audit and disposition. Provide a durable H4 index identifying
exact sources, retained artifact checksums, contract/runtime/harness inputs,
reproduction commands, conditions, scenario results and redacted provider
observations correlated with original actions/operations and verified results.
Separate deterministic, account and device evidence. Promote only eligible
reviewed bounded projections under the existing tracked evidence policy; keep
required originals and tested artifacts available until the Phase 5 consumer
has read them. Record actual delivery and unavailable readback separately.

Master's final acceptance and E16 closeout precede H4 completion. TASK-088/089,
Gates C/D and publication remain Phase 5/release work, not E16 completion
prerequisites. Prepare the M7 authority transition at T13, retain current
authorities through final audit/closeout, then use its separately accepted exact
transition candidate. Do not mark current functionality accepted from this brief.

#### E16-T1 execution checkpoint

Master has authorized the Epic Squad execution envelope and supplied the Herdr
role profiles. E16-T1 is Completed under delegated member acceptance. Its
create/recover/submit, CAS draft,
immutable material and shared-attachment implementation is verified for the
T1 source and fixture scope.
Focused engine/API race, v2 Reader/artifact, isolated v12/v13 upgrade/backup/
Gul-only restore, frontend unit/type and offline browser checks have passed.
The exact test sources and commands are indexed in
[TESTING.md](../../TESTING.md#e16-t1-candidate-checks). Initial failed attempts
remain part of the execution evidence; no focused result is a full-gate pass.

The Coordinator retains the single Writer and final acceptance/commit decisions.
The first independent result panel, EE contribution and Coordinator review
required correction. Focused checks passed for the corrected retry/recovery,
accepted-creation identity, policy/holder presentation, page-token handling,
v2 transport/factory and browser intent paths. Original negatives remain
retained. The corrected full serial gate passed with command exit 0; its log
extraction was degraded. The subsequent lifecycle/evidence prose update is
checked separately. The affected assessment found a later legacy-review
regression: rejecting manual acknowledgement permanently blocked new work.
The bounded correction restores local, non-authoritative review and separately
admitted new work without replaying the old request. Its focused backend,
expanded browser and final full serial checks pass. TE, two non-author TOs and
the scoped EE confirmed the current product; the Coordinator resolved the
remaining procedural records and accepted the member. This completion commit
records T1; T2 is next. E16 and later qualification remain incomplete.
Parent M1.3..M1.5 checkboxes remain open for T2. These notes record only the
accepted T1 source and fixture scope; later Task ownership is unchanged and
live H3/Gul qualification remains unverified.

#### E16-T2 source/fixture completion

E16-T2 is Completed under the Coordinator's delegated member acceptance.
Together with T1 and the completed read foundation, it closes M1.3..M1.5 for
the source/fixture scope. The result adds typed public-v2 interactions, original-key answer
recovery without persisted values, tokenless interruption, one retained whole
Close and explicit named recovery. `gul.v2.OperatorService.Close` supplies the
original minimal CloseSession behavior. The shared Korean UI uses one
ConfirmSheet for Stop and every Close, with additional unchecked active-work
consent. Migration 16 adds only missing non-secret coordination/progress data.

Focused core and browser checks have passed for their recorded inputs. The
actual v12/v13/v15 upgrade/backup/Gul-only restore campaign preserves migration
SQL/digests, accepted and unresolved identities, attachments and carriers.
Original failures are retained. The corrected full serial gate and expanded
operator browser campaign passed. The first-result negatives led to separate
request identities for fresh work, independent history/control budgets, endpoint
guard alignment and complete outcome/local-cap fixtures. Further corrections
separate fixed-H3 answer acceptance from Turn finality, distinguish proven
pre-dispatch input errors from uncertainty, and acknowledge an accepted answer
before a delayed card refetch. TE, two non-author TOs and the scoped EE confirmed
the corrected contribution and current applicability. The Coordinator resolved
the remaining procedural records and exact composition with no mandatory gap.
This completion does not close E16 or Phase 4 or establish native H3
qualification; T3 owns the next fixture/native slice.

#### E16-T3 candidate history and completion

T3 is Completed under delegated member acceptance (see the 2026-11-09 native23/native24 completion record at the end of this section); the notes below retain its original candidate progression and failed attempts unchanged. Its explicit v2
fixture uses the actual protected host/core/SQLite and checked React bundle,
with controls confined to a separate private stdin channel. The separate UI
facade covers the two selected browser sizes and a real five-minute,
ten-session, three-authenticated-browser workload. Legacy v1 fixtures remain.

The real-engine saturated-pool regression exposed and corrected unstable
selection between actor refresh and stream acquisition. Bounded pending
reservations preserve admission without increasing the six-stream cap.
Repeated direct actor reads measure SQL queries and returned rows/values
with ten active and 500 closed sessions; physical disk I/O is not inferred.

The Close ConfirmSheet begins with the active-work / unverified-execution
interruption consent checkbox unchecked by default (per `REQ-PROMPT-004` and
`docs/operations.md`), requires explicit user consent before enabling final
confirmation, and dispatches only on final confirmation. It retains
cancellation/reset and changed-context invalidation. The first M1 Independent
Review requested harness corrections; subsequent native23/native24 runs and
serial verification completed T3 as recorded below.
Master approved current-account execution with private per-run state on
2026-11-08, superseding the Coordinator's earlier separate-account prerequisite.
Driver/Dolgorae HOME and CODEX_HOME stay private; fixed-H3 native account HOME
and platform TMPDIR are disclosed and must be captured at native execution.
Unsafe inputs fail before start. No bypass flag or native sandbox weakening is admitted. A VM remains
the fallback if state cannot remain bounded. Master subsequently approved the
prepared Gate B and delegated same-scope harness corrections and retries; every
attempt still has a concrete packet and mandatory owned settlement.

The early attempts reached Gul startup/authentication but no native session.
The consumer's initial v2 request context is corrected from protocol 0 to 2.
The selected fixed H3 still omits both public-v2 Observation methods required
by the current Gul slice. Direct non-allocating public-v2 calls to both returned
Unimplemented, and the independent EE confirmed the producer availability gap.
This blocked the original attempts; VM provisioning does not resolve that
protocol availability gap. Master subsequently selected the corrected TASK-093
H3 above. Its adoption resumes affected checks and actual Gul Gate B; the old
image's failure remains unchanged. The final local `make test` passed with exit 0
and degraded log extraction. Unchanged browser/load evidence is reused. Owned
older settled runtime roots were removed; older execution images were compressed
and digest-verified. Current failed cases and their evidence remain preserved. Borrowed inputs and shared platform temporary entries were
left untouched. Native Gate B and T3 acceptance remain due.

The replacement's actual attempt accepted a session but did not complete its
first WRITE. Gul now preserves admitted purpose labels and accepted provider
configuration, and both initial and later v2 capability requests carry protocol
2. The original session's cleanup remains unresolved: native Close returned
TRANSPORT_FAILURE with uncertain acceptance, followed by same-Run snapshot
conflicts. That abandoned isolated case no longer blocks fresh retries: Dolgorae
explicitly stopped its four processes and CO confirmed PID/group absence. The
original failed state and carrier remain preserved and are never reused. This
operator stop proves no normal Close or writer release.

Later native cases accepted a first WRITE and provider final but failed the
environment parser and then aggregate projection. Gul now stops env parsing at
the macOS envp terminator, retains its cached provider image across gateway stop,
and passes the single approved Policy into authenticated Session launch. The
strict fixture no longer manufactures an aggregate for a plain Caller Run.
The latest required `make test` passed with exit 0 in 104650 ms; extraction was
degraded. Unchanged browser/load evidence remains applicable.

The next native creation returned unknown `INTERNAL_ERROR` before any Responses
request. Public Run listing was empty and writer state was `none`; acceptance
absence is not inferred. Source review identifies a matching conflict between
caller-qualified and successor contracts on the same CODEX_HOME. The native
harness now isolates its disabled Policy observer into a second private Profile
and CODEX_HOME; focused offline checks pass. Its corrected execution is not yet
qualified. The selected CLI still rejects the Primary successor Profile key after public
Run Close. CO withdrew ordinary Profile retirement as an additional Gate B
prerequisite and selected explicit OS teardown of this isolated test
infrastructure under the existing delegated cleanup authority. All public Runs
must be closed and writer authority none before one SIGTERM to the exact
registered private Primary Profile server; fresh kernel identity, pinned image
and argv checks precede it, and bounded PID/group absence follows. This is
recorded separately from normal Profile stop, with durable state preserved and
unreused. No hidden lifecycle API or signal escalation is used. Native Gate B,
T3 member acceptance, completion commit and H4 remain due.

Native follow-up exposed a consumer cursor defect: fresh Run head 18 was compared
with consumed Watch cursor 13, rejecting Submit before persistence. The corrected
storage guard retains Run revision, active/closed, binding, draft and lock checks
while treating those cursor coordinates separately. Snapshot-only refreshes
preserve the consumed cursor atomically; storage/engine race checks and the
required serial `make test` pass with exit 0 (full-gate extraction degraded).
Fresh native execution passes first WRITE, final conversation, accepted Policy
and environment capture. Next Submit now reaches the fixed H3 provider, which
rejects it with `RUN_BUSY` / `FIX_REQUEST`. The preserved native diagnostic
locates the refusal at `loaded_root_after_status` / `process_quiescence`:
`dedicated_scope` proof rejects the pinned Codex code-mode companion's process
group. Frozen-source tracing also identifies schema-4 Primary Close routing
through a legacy-only adapter. An earlier admission refusal remains possible
because the original public detail omits its capability name. That negative is retained, with owned fixture PID/group absence checked five
times after explicit failed-case termination. A separate direct public-v2 CloseRun on the idle fixed-H3 Run returned definitive
`CAPABILITY_UNSUPPORTED` with no effect. That native product refusal remains
unresolved and is not replaced by fixture process termination.

The consumer correction retains explicit provider refresh but maps permanent
no-effect lifecycle refusals to the existing repair action, without raw provider
codes crossing the persistence allowlist. Original-key replay retains that
disposition and the mapped Gul-owned code. An additive v2 rejection field carries
that existing DomainError to the browser, which suppresses repeat lifecycle
requests for external repair. Close snapshot commits preserve the current Watch checkpoint and
history metadata. Confirmation follows the local snapshot commit; a newer actor
revision leaves the original request pending for a fresh observation, with no
additional mutation. The reviewed C14 base passes the required serial
`make test` (degraded extraction) and focused Chromium v2 acceptance. The final
bounded Interrupt refresh correction passes its actual-call/duplicate and API
race regressions; unchanged files retain the base evidence. Fixed-H3
qualification remains due.

The 2026-11-09 TASK-094 continuation corrects the consumer's mutation deadlines,
protected permission/MCP handling, private grant mapping, root-versus-spawn
approval scopes and metadata-only Interaction history. That production/fixture
candidate passed serial `make test` and `make test-ui`, including the five-minute
load. The latest
native attempt completed first WRITE, permission approval, protected MCP input,
explicit next send and final conversation reads. It stopped at a WRITER_BUSY
refusal that does not permit retry; the exact original public lookup remained
UNRESOLVED. Its cleanup Close also remains unresolved before a permitted named
recovery could be dispatched. The supported retry scenario and remaining native
qualification are open. All failed native attempts retain their original
outcomes; separate owned-process disposal supplies no logical Close success.
The later driver correction re-observes transient public operator-read failures
within the original 120-second Close bound and records their transport codes.
Fresh public permission remains required for named recovery; denied access
stops without a recovery call. Focused driver regressions pass, but this
correction reached first local Closed and the independent restart/draft/event
checks in native20, whose overall result remains failed. A second Close exposed
a read-order race; the driver now rechecks Closed before treating a no-action
view as persistent. A storage transaction guard also prevents a late nonclosed
authority batch from restoring closing/attention after closed_at is durable,
while preserving independent history and observed recovery confirmation.
Focused storage/engine/driver regressions pass. These final corrections still
need native qualification and the serial gate. Earlier full/UI evidence retains
only its unchanged scope.

On 2026-11-09, native23 completed the composed Gate B campaign against the fixed
TASK-094 H3 and pinned actual Codex with scripted loopback Responses/MCP. Normal
first-Session Close preceded fault arming. The separate Submit-loss case observed
actual complete original-key absence and fence, then explicit same-key replay
and one accepted identity. Restart, retained draft, event reconnect and both
authoritative Session closures passed. Three WRITE files each contained exactly
one `write-once`; protected canary checks passed. Driver and campaign exited 0,
with no protocol/cleanup errors or remaining owned processes. The idle Primary
fixture server was stopped only through the separately planned identity-checked
SIGTERM and five absence samples; ordinary Profile-stop qualification is not
claimed. Unattributed platform temporary additions were left untouched. Earlier
failed attempts remain negative. This is early native test-build evidence;
current serial checks, affected result assessments and technical review still
precede T3 acceptance and commit. Both Closes temporarily projected external
repair while Closing and settled without repair dispatch. The first returned
UNKNOWN at the ten-second CloseRun budget and the second PENDING; each had one
transient FAILED_PRECONDITION operator read. Those observations, including the
UI's temporary external-repair presentation, remain disclosed.
Native24 requalified migration 17 and the retained lifecycle-authority fence
against the same fixed H3/Codex inputs. Both public Sessions closed, all three
WRITE files were exact, and no owned process or unattributed temporary addition
remained. The separately planned idle fixture SIGTERM and five absence samples
retain their limited meaning. Later typed-admission and mounted-UI corrections
passed focused races, the real-HTTPS regression, browser checks and the required
serial gate; unchanged native/load coverage is reused only within its exercised
scope. Independent results, technical-review dispositions and CO product review
support delegated T3 acceptance. Migrations 1..16 and frozen public-v1 remain
unchanged. E16-T3 is Completed. The corrected H3 has completed the focused
functional qualification. E16-T4 and E16-T5 are Completed under their separate
member acceptances. E16-T1..T16 are Completed.
E16 remains In Progress. Native/account/device/final-pair/H4 boundaries remain.

#### Next-session request (historical preparation)

Supply the retained H3 handoff locator with this request:

```text
Use aquarium:epic-squad for Gul E16.
Repository: /Volumes/RootKernel/RootKernel/aquarium-tools/gul
Canonical roadmap: docs/roadmap.md
Mode: execute
Read docs/todo/GUL-REBUILD.md Section 0.3 and all original Task authorities.
Preserve the E16 Podway opt-out and the single-Writer rule.
Technical review: Herdr / Claude.
Resolve Squad role profiles from the recorded preferences with Master first.
Recheck the fixed H3 and current Git state; obtain the E16 execution envelope.
Execute E16-T1..T16 sequentially, then integration, final acceptance and H4.
Do not start implementation in the documentation-preparation session.
```

## 1. Summary of findings

The pre-rebuild diagnosis retains its original scope. T1..T4's accepted
changes have their own progress and evidence; Section 2.4 records current
correction findings. Provider behavior defects, adopted successor capabilities
and unmeasured cost hypotheses have separate owners. Safe operational activity
is a future TASK-079 producer, and warm performance targets require TASK-075
measurement under the scope agreed at TASK-067.

Despite its Completed statuses, Gul is still a prototype: its safety and
authority boundaries were verified against fakes, and nobody validated an
end-to-end workflow. Five structural causes explain why real use failed:

1. The specification describes a safety boundary and barely covers operating
   the product.
   - Of 195 active requirements, nine are UI requirements, and those nine are
     authority-display rules.
   - No requirement measures usability.
   - 80 of the 141 Current State rows are fake- or component-scoped.
2. Agent activity is invisible.
   - The checked event inventory includes command, workspace-change and usage
     variants, but real safe activity production belongs to TASK-079.
     REQ-OUT-004 and REQ-PROJ-011 previously discarded their presentation.
   - The conversation shows only prompts, final answers, approval markers and
     turn ends.
3. The session-state layer (about 8.8k lines) is a global fail-closed
   reconciliation engine. It blocks sessions permanently, lets one broken
   session stall every session, throttles itself, and puts the operator in a
   "refresh required" lock after every event.
4. The frontend is a debug console. Newest answers are unreachable, internal
   enums are shown to the operator, the composer is buried, and every event
   reloads the whole view.
5. Process overhead crowded out product work. Documentation runs to about
   7.5k lines, roughly five times the frontend code. The verification harnesses
   are larger than the UI they test. Acceptance measured whether Gul fails
   safely, never whether a person can use it.

## 2. Evidence

### 2.1 Hands-on run with the isolated fake provider

The real host and checked bundle were driven through the `test/acceptance`
driver with scratch data, a scratch workspace and an isolated headless browser,
at 1440×900 and 390×844.

| Flow | Observation |
| --- | --- |
| First run and login | The remote first-run screen is one unstyled line. The login `h1` inherits a hero style, so it renders huge, clipped and pinned to the top-left corner. Inputs are unstyled. "Sign out" floats outside the layout. |
| Session list and creation | Sessions are labelled only "Session", with no status, time or preview. There is no "new session" button. Creation hides inside a collapsed "Launch compatibility" disclosure with six selects and no defaults, one of which offers the raw value `BEST_EFFORT_PERSONAL_ALPHA`. In the fixture, creation failed with "Current provider state is unavailable. Refresh the snapshot.", and "Recover session creation" changed nothing. |
| Session view | The same raw state appears three times: the header, the sidebar and "Current activity" (for example "Writer UNVERIFIED · Policy USER_APPROVAL_REQUIRED"). A yellow "Action required" box shows when nothing is pending. The prompt textarea is 182×36 px and sits below image-path, effort-override and Read/Write fields. |
| Write trap | Prompt access defaults to Read. After one Read turn, a Write prompt is refused with "This session cannot change access. Its source remains unchanged.", so a session started with the default becomes permanently read-only. |
| Progress and liveness | Nothing indicates progress after sending. A published Specialist result appeared only after a manual "Refresh current state". The project's own acceptance script retries "Refresh current state" up to eight times to send or approve (`frontend/browser/verify-acceptance.py:50-108`). |
| Files | There is no changed-files list. "Compare HEAD and Working" shows two clipped full copies with no line diff. The "Modified" badge appears twice. `.git` is listed. |
| Close and outages | A close request was accepted with its confirmation box unchecked. After the provider confirmed closure, "settlement pending" and "previous outcome is unresolved" alerts remained until a page reload. On a provider disconnect, the loaded conversation disappeared behind five alerts. |
| Phone | The first viewport is all status panels. The prompt sits at y≈1290 on a 2462 px page. Prompt History shows raw UTC ISO timestamps. |

### 2.2 Live installation, read-only inspection on 2026-10-09

- App bundle. Master runs a hand-assembled temporary Gul.app bundle that
  lives outside the repository. The repository has no packaging script.
- Launch flags. The app is started with one `--workspace-root` and one
  `--policy`, and without `--tailnet-host`. The phone path has never run live.
- Database.
  - `gul.sqlite` is at schema version 12, although the documentation says 10.
  - It holds one workspace, two bound sessions and one permanent
    `outcome_unknown` submit attempt, the P0 failure below.
  - Four controller-carrier directories exist.
  - Nothing has been written since 2026-10-08.
- Tailscale.
  - Tailscale is 1.102.4, which matches the pin.
  - Another project serves `:443` with Funnel enabled. The current validator
    (`internal/deployment/serve.go`, `internal/host/tailscale.go:85`) rejects
    any node-wide `AllowFunnel`, so remote readiness cannot pass on this node.
  - Port 8448 is free for Serve.
- Inspection footprint. The inspection was read-only, and file
  modification times were unchanged afterwards.

### 2.3 Frontend (`frontend/src`, about 2.4k non-test lines)

- Conversation order. The conversation pages oldest-first, 50 entries at a
  time, and resets to page one on every event. After roughly 12 to 15 turns, the
  newest answer is unreachable (`internal/history/service.go:246`,
  `frontend/src/conversation-panel.tsx:56-67,135`).
- Answer rendering. Answers render as a 1 KiB preview in a `<p>`, which
  drops line breaks. The full text is an unformatted `<pre>` with no Markdown.
- Reload on every event.
  - `session-detail.tsx` holds about 35 `useState` hooks and reloads everything
    on every payload-free event, which costs 6+N RPCs (`:110-158`).
  - Approval cards unmount during these reloads, so typed answers are lost.
- Missing basics.
  - There is no routing or deep linking, no design tokens and no light theme.
  - The UI is English only, and the stylesheet is 126 lines.
  - Production never passes `writerActive` (`gul.tsx:37`), so the preview
    warning that E7-T1 claims never appears.

### 2.4 Backend (about 22.9k non-test lines; main items re-checked in code)

- P0: submit outcomes become permanently unknown.
  - Every Submit error other than `RUN_STATE_CONFLICT` becomes unknown
    (`internal/mutation/submit.go:159-165`).
  - Reconciliation always returns unknown
    (`internal/mutation/contractprovider/submit.go:110-112`).
  - The session's submit and close then stay blocked forever
    (`internal/storage/action.go:89-115`).
  - Dolgorae, however, supports same-key, same-request replay of SubmitTurn
    (Dolgorae `docs/specs/README.md`, the mutation-policy section). The
    permanent block is Gul's own choice.
- P0: one session stalls all. `internal/composition/runtime.go:245-301`
  runs `Recover(all)` whenever any session is not ready. That resets every gate
  (`internal/reconnect/reconnect.go:180-200`) and flips pending attempts to
  unknown (`internal/storage/reconnect.go:39`).
- P0: self-inflicted throttling.
  - Browser product requests share one global window of 120 per minute
    (`internal/delivery/api/auth.go:193`).
  - Every product RPC first calls `GetCapabilities`
    (`internal/app/core.go:200`), behind a 250 ms per-key floor
    (`internal/gateway/client.go:98,275-309`).
  - A one-second background sync re-reads every session ever bound, including
    closed ones.
- P0: supervision does not recover.
  - A failed initial provider start is never retried
    (`internal/gateway/gateway.go:150-162`).
  - A failed first handshake never assembles the runtime
    (`internal/host/gateway.go:55`).
  - A deleted workspace root breaks launch.
- P1: refresh lock and stream churn.
  - Actions require the timeline cache to equal the run head
    (`internal/storage/action.go:85-88`), so any event disables send, approve
    and interrupt.
  - Heartbeat head mismatches restart the event stream
    (`internal/observation/bridge.go:236`).
  - Concurrent remote requests get 503 while a Serve inspection runs
    (`internal/host/remote.go:42`).
- P1: no observability. The backend has a single `slog` call, and provider
  stderr is discarded.
- P2: time bombs.
  - The self-signed certificate is valid for one year, with no rotation, and
    the host refuses to start after it expires
    (`internal/host/private.go:115,141`).
  - The journal, attempt and session tables are never pruned.
  - Image staging directories leak toward their cap.
- Configuration.
  - Workspace roots and policies come only from CLI flags and are not
    persisted.
  - The native folder picker is unwired.
  - Unlisted policies are refused (`internal/launch/launch.go:111`), although
    Dolgorae itself validates policies.
- Permission/MCP. Existing resolved `unsupported_request` history can fail
  baseline decoding; it is not safely display-only in every path. TASK-079
  adds supported typed decisions and readable historical records.
- Dedicated write trap. The earlier blanket refusal is Gul's eligibility
  rule; provider same-thread transition depends on qualified support. Fixed
  read-only pooling never gains write authority.

Committed-T4 revalidation found the following bounded correction work. These
findings allocate E15-T21; they do not reopen or rewrite T4's completion history.

| Finding | Current code and required correction |
| --- | --- |
| G4-1 | `internal/engine/engine.go` reconnects when heartbeat head exceeds the event cursor, and its test requires that reconnect. Use advisory liveness only; retain real gap/end/resume checks. |
| G4-2 | `internal/provider/reader.go` derives Mode from Thread/writer observations; `internal/storage/engine.go` overwrites session_modes on snapshot commit. Persist creation choice separately from observed access. |
| G4-3 | Classify has no method/attempt context or RecoveryNeeded case; recognized recovery errors can fall through to Rejected. INTERNAL_ERROR, missing details and unknown codes already take conservative paths; preserve those protections and add checked effect/context tests before E16-T1 uses the classifier. |
| G4-4 | Timeline error exits resync before fresh snapshot/cards/aggregate commit. Degrade history independently while authoritative reads/actions remain available. |
| G4-5 | Decode reduces refresh masks to a bool and Watch resyncs all reads. Intermediate pages commit only at 1000 items/8 MiB under one five-second budget. Preserve masks and commit every page under separate bounded history work. |
| G4-6 | Transport receives 8 MiB while history validation permits up to 65 MiB; align checked encoded pages/receive bounds. SETTLING alone counts as active and can retain a stream without progress. Add attention and slow bounded observation; qualify six streams on the real provider. |
| G4-7 | Decode currently stores `[redacted]`, not raw command arguments. Safe command/status/timing display is still missing; replace the placeholder only with the checked projection and producer/consumer canaries. |

### 2.5 Specification and process

- Volume. Documentation is 7,497 lines, and 55 of 139 commits are `[INT]`.
- No usability channel. Usability problems had no way in before E9; for
  example, E8-FB-005 waits for "confusion" during device acceptance.
- Real-use fixes. Five fixes landed right after real use on 2026-10-09:
  - native HTTPS navigation;
  - refused shared read-only submissions;
  - a refusal that blocked every later submission;
  - the missing workspace-registration UI;
  - routine turn-completion notices flooding the conversation.

## 3. Decisions

### 3.1 Approved by Master

| Topic | Decision |
| --- | --- |
| Scope | Rewrite the frontend presentation layer and add the backend APIs the screens need. |
| State layer | Redesign the session-state, sync and retry layer. Keep gateway, controller (carriers), auth, files, host, workspace, deployment, desktop, launch (with changes), the delivery boundary and the storage core. |
| Process | Lightweight rebaseline: safety invariants plus user scenarios, with usability scenarios as acceptance criteria. |
| Dolgorae | ADR-0056 retains the v0.1.4 public-v2 target; ADR-0057 uses five whole-Epic phases with contract/foundation closeout, a fixed provider candidate, Gul product campaign/closeout and subsequent independent provider verification before either release. Assistant token streaming remains a separate future capability. |
| Devices | Phone (iPhone) first; tablet and desktop are adaptive expansions. |
| Language | Korean UI by default, with all copy in one message catalog. |
| Notifications | PWA Web Push for "approval needed" and "turn finished or failed", with a minimal encrypted payload. |

### 3.2 Design adjustments approved with the plan

- Server-side drafts.
  - Drafts live in a per-session `drafts` table, so a draft survives iOS
    evicting the backgrounded PWA.
  - Saving uses a draft revision and compare-and-set. Submit binds the consumed
    version and freezes separate replay material before dispatch; dispatch and
    replay never reread the editable draft. Acceptance clears only that version
    if it is still current. Newer drafts and their attachments survive.
  - Logs redact draft and replay content.
  - Browser storage stays forbidden.
- No "send when idle" or "interrupt then send".
  - The retained consumer rule, carried into the agreed successor, forbids
    automatic sending or interrupting on state change, so invariant 47 stays.
  - Instead, the composer is always editable, Send enables the moment it is
    allowed, and a push notification marks turn completion.
- `config.json`. The configuration file uses the Go standard library, so it
  adds no dependency.
- Development instance. Non-release builds use
  `~/Library/Application Support/Gul-dev` on port 17424 and refuse the
  production directory. Rehearsals use a separate data copy on port 17425.
- M3 packages/rehearses and checks use in isolated test mode. Later Tasks
  retain that environment. Production cutover follows E16-T16, Epic closeout
  and Gate D under separate approval; no feature depends on an early live switch.
- Vertical slices. The new engine and a minimal UI grow together in small
  end-to-end steps. M1 delivers create, send, approve and the next
  instruction before any area is broadened, so direction errors show up early.
- Unknown creation/submit outcomes use authoritative original-key operation
  lookup before file-dependent exact replay. Named recovery addresses provider
  execution uncertainty; text matching never resolves an attempt (Section 5.1).
- Storage classes. The conversation cache and drafts may be stored; protected
  interaction answers, credentials and reasoning never are (Section 5.1).
- Minimal bridge first. M0.1 links the current source-of-truth documents to
  this rebuild. The documentation consolidation waits until M7, so reducing
  line counts never delays product work (Section 5.4).
- Rollback restores only Gul-owned data. It never restores Dolgorae's own
  state, and the new app never modifies carriers that existed before the
  cutover (Section 7).

### 3.3 Network confirmation and approved admission target

Master confirmed this network requirement on 2026-11-07 (M2.0). E16-T4 owns
implementation and verification; actual Serve configuration changes still need
operation-time approval. Gul's own Serve endpoint must refuse Funnel and return 403 for
`Tailscale-Funnel-Request`; other projects may use Funnel on other ports.
Require Tailscale at least 1.102.4 with matching CLI/daemon versions.

ADR-0056 withdraws the earlier [0.1.3, 0.2.0) provider-version proposal and
adopts exact released version/contract admission. Check executable ownership
and permissions, protocol/credential/policy identities, runtime features,
bounds and the agreed required method subset by server instance. Extra optional
methods do not invalidate that subset; descriptor presence is not runtime support.
Retain strict executable-hash mode. E16-T10 implements production admission.

E16-T3's native harness uses a separate isolated RC profile tied to exact candidate
checksums and the agreed contract. It does not alter production admission.
The exact v2 method inventory and identities come from TASK-068, with no v1
placeholder digest. Real-gateway, native Codex, account, device, Serve,
installation and publication operations retain their separate approvals.

## 4. Target scenarios (acceptance criteria)

Measure each scenario on a real iPhone (393×852 class) and a desktop
(1440×900).

| ID | Scenario | Criterion |
| --- | --- | --- |
| S1 | First run. The Mac wizard sets the password, detects the exact provider, picks a native folder, provisions/selects modern Markdown Role/policy and compatible Profile defaults, then shows phone connection guidance. | No CLI flags; under 5 minutes |
| S2 | New session. Home, New session, workspace (last used preselected), can-edit/default mode, prompt and start with modern access/lane choices. Advanced options are collapsed with defaults filled in. Preserve creation mode and recover lost creation acknowledgement through the original key. | 3 taps plus typing |
| S3 | Watch progress. Newest answer at the bottom; checked safe command/start/completion/status/timing and workspace-change activity from TASK-079, with explicit source availability. | Foreground answer/approval updates within 1 s; command start/completion within 2 s (M4); Section 5.1 defines the measurement window; no refresh button |
| S4 | Approve. Minimal encrypted push, tap and a current typed command/file/permission/MCP/protected card. Preserve decision-specific choices and keep protected answers out of storage/replay/push. | 2 taps from the notification; median round trip 3 s |
| S5 | Next instruction. A draft can be written while a turn runs. Send enables as soon as the turn ends, and nothing is sent automatically. | 1 tap after completion |
| S6 | Review changes. Changes, file list, colored unified diff. | 2 taps; a 500-line diff paints in 1 s |
| S7 | Stop and close. Consent sheet and menu Close; observe one aggregate-close operation and follow named recovery after lost responses, killed worker, orphaned admission or restart. Interrupt acknowledgement is not terminal proof. | 2 taps; no status text contradicts the state |
| S8 | Outages. Keep conversation/draft and an unresolved attempt; Check again looks up the original operation before permitted exact replay, including path loss/conflict and definitive refusal across restart. | No permanent blocks; no lost data or new-key duplicates |
| S9 | Many sessions. Ten sessions and three clients for five minutes; one session's failure does not affect the others. | No 429 responses; lists in 1.5 s p95 |
| S10 | Long conversations. A 30+ turn/500-item session opens on its newest answer with Markdown/code highlighting; checked latest/forward opaque paging, byte bounds and complete oversized artifacts continue during history-only degradation. | Cold open in 2 s |

## 5. Design

### 5.1 Backend: replace the session engine, keep the safety core

#### New packages

- `internal/provider` is the sole typed adapter over `contract/port`.
  - Decode the checked v2 inventory, including safe activity and supported
    typed decisions. Unsupported variants remain visibly rejected; historical
    resolved unsupported records remain readable.
  - Classification uses the checked per-method error/effect table and attempt
    context: `Rejected`, `RetrySameKey`, `Unknown`, `RecoveryNeeded`. Transport
    loss, deadlines and cancellation cannot prove non-acceptance.
- `internal/engine` runs one actor per viewed, active or attention-needing session.
  - Gateway loss is global (`OFFLINE`); other failures stay scoped to the
    affected action/session. History degradation does not disable actions
    supported by fresh authoritative state.
  - Commit snapshot, cards and aggregate independently of timeline failure.
    History has its own bounded ingestion budget/backoff; commit every page
    before continuing, so an expired snapshot budget cannot erase progress.
  - Use checked latest/forward retrieval for first paint and catch-up. Cursors
    are opaque; never subtract from the captured head to obtain a cursor.
  - Heartbeat `durable_head_cursor` is advisory. Update liveness without
    advancing checkpoints, inventing a gap or reconnecting because it is ahead.
  - Preserve event refresh masks: lifecycle/writer changes refresh Run state,
    interactions refresh cards/relevant state, final answers refresh conversation;
    usage alone does not cause a full resync. Aggregate reads have their own cadence.
  - Publish deltas after commit; event coalescing may use the existing 100 ms
    batch. Mutations remain fenced by provider revisions/idempotency.

#### New tables

- `activity_events`
  - Holds checked safe commands (never raw argv, with exit status/timing), changed paths
    (relative, excluding `.dolgorae/**`), usage and errors.
  - Reasoning is kept as a count only.
  - The key is (session, cursor). Retention is 30 turns per session.
- `conversation_items` is ingested forward and served newest-first. Text up to
  256 KiB is stored inline. The submit path never reads it.

#### Storage classes

| Data | Allowed at rest | Never stored in |
| --- | --- | --- |
| Accepted prompts and final answers | `conversation_items` in the SQLite file inside the 0700 data directory | logs, push payloads, attempt tables, browser persistent storage |
| Editable drafts and staged attachments | one current draft per session with a non-reused revision and attachment references; private staging directory | logs, push payloads, browser persistent storage |
| Immutable submit replay material | separate private storage under the 0700 data directory, bound to the attempt and retained through unresolved effects | attempt metadata tables, logs, push payloads, browser persistent storage |
| Submit attempts | key, request digest, consumed draft revision, pre-dispatch head, provider revision and state | prompt text |
| Protected interaction answers | nowhere; they exist only in the single `ResolveInteraction` request body | SQLite, logs, caches, journals, browser storage |
| Controller credentials | carrier files only | SQLite fields, logs, browser, argv, environment |
| Carrier and socket absolute paths | memory only; SQLite keeps logical references | logs, browser |
| Password and session tokens | Argon2id hash and token hash | plaintext anywhere |
| Reasoning text | nowhere | everywhere |
| Push payload content | kind and opaque session ID only | any prompt, command, path or answer |

Retention: closed-session conversation items use the existing configurable
30-day retention and can be fetched while the provider retains the source.
A missing result/source has explicit availability; it is not empty content.
Editable drafts may be discarded or expire after 30 idle days. Acceptance
clears the current draft only when its revision still equals the attempt's
consumed revision. Resolving an unknown attempt never overwrites or deletes a
newer draft. Immutable material referenced by an open attempt is exempt from
TTL, close and ordinary discard cleanup. Retain staged bytes and their stable
replay path while either an unresolved attempt or the current draft references
them; resolving an attempt releases only that attempt's ownership. Cleanup
checks both references transactionally. Protected answers and credentials must
pass absence canaries.

#### Draft version contract (E16-T1)

- `GetDraft` returns the current content, attachment references and revision,
  including an empty-draft revision. `SaveDraft(expected_revision, ...)` commits
  only if that revision is current. Each save or clear advances to a non-reused
  revision, preventing a delayed save from matching a deleted/recreated draft.
- A conflict has no write effect and returns an explicit draft-conflict outcome
  with the current revision. The browser retains unsaved edits, fetches the
  current draft and asks the operator to reconcile; it never silently overwrites
  or automatically retries against the newer revision.
- Submit identifies the saved draft revision it consumes. In one transaction,
  verify that version and its content/attachment binding, record the attempt's
  consumed revision and digest, and freeze immutable replay material. A stale
  submission conflicts before provider dispatch. Provider requests use the
  frozen material, including after restart; editable draft changes are separate.
- Accepted receipt handling, including acceptance discovered by original-key
  lookup after restart, resolves the attempt and conditionally clears only its
  consumed current version. A newer current draft remains intact. Draft editing
  cannot resolve provider uncertainty or authorize a new-key resend.

E16-T1 owns storage, generated browser API and conflict UX, plus regressions for
submit A/save B/late acceptance, the same sequence across Gul restart, two
clients saving from the same base revision, acceptance discovered through
operation lookup, and attachments still referenced by B after A resolves.
E16-T3 covers the browser flows, E16-T8 retains these attachment rules in its expanded
UI, and E16-T14 repeats the loss/restart cases through the assembled integration.

#### Submit

1. Before effects, store creation/submit intent with its original idempotency
   identity, requested/resolved configuration and checked payload digest.
   Keep attempt metadata separate from prompt-bearing drafts/replay material.
   Bind the consumed draft revision using the transaction above; later edits
   do not change the frozen request or acceptance-cleanup ownership.
   Each session has at most one open submission attempt; the composer stays
   editable, but cannot dispatch another operation until resolution.
2. Derive write intent from the user's creation mode, never cached effective
   access. Freeze model/effort and attachments for that attempt. A later prompt
   with identical text is a distinct request only after the earlier attempt resolves.
3. Classify the method, effect and attempt context using TASK-068's table.
   `Rejected` proves this call had no effect; retain the editable draft without
   overwriting a newer version. A rejection on replay does not resolve an earlier
   ambiguous call.
   `RetrySameKey` follows the checked lookup/retry rule; `Unknown` preserves
   intent; `RecoveryNeeded` follows the named action and refreshes authority.
   Unknown codes, missing details, internal/post-effect projection failures and
   RPC deadline/cancellation cannot default to definitive rejection.

#### Unknown outcomes

- Check again uses authorized operation lookup in the checked operation and
  Controller scope. It reads accepted identity/receipt, definitive refusal,
  unresolved effect or authoritative absence without reconstructing a request
  from history or rereading current attachment paths.
- An accepted replay returns the original acceptance receipt. Observe completion
  through supported Run/timeline/event/result surfaces; a receipt is not a final answer.
- Explicit replay, when permitted, retains the original key and immutable request
  digest/material. Changed defaults, edited drafts, expired/missing paths or a
  changed Controller never retire an unknown attempt or justify a new key.
  `IDEMPOTENCY_CONFLICT` describes the current identity conflict; inspect the
  authoritative original-operation linkage rather than inferring failure.
- A durable definitive refusal can permit an original-key retry to admit once,
  including across worker/gateway restarts, under the checked provider rule.
  No automatic sending or prompt-text matching is allowed.
- Modern user annotations cannot replace authoritative resolution. Legacy
  schema-v12 attempts without a supported lookup identity keep explicitly
  non-authoritative manual review; it does not prove provider acceptance or
  authorize replay of uncertain work. Preserve unresolved identities.
- Unknown outcome blocks only the affected submission. Close is offered only
  when the provider's owned-outcome/recovery and consent rules permit it.

#### Close and interrupt

- Close the owned aggregate with one retained operation identity and explicit
  interrupt consent for active work. Never repeat `CloseRun` to drive settlement.
- Observe aggregate/operation after pending or lost responses. SETTLING denotes
  an advancing live owner; a stopped/blocked owner exposes durable cause and
  named Recover/Reconcile action. Gateway replacement resumes the same operation.
- Recover/Reconcile address orphaned Primary admission, process or unknown
  outcome before settlement continues. `ReconcileRun` is not arbitrary submit-key lookup.
- Unchanged settlement progress gets attention after the existing 10-minute
  threshold and slower bounded observation; it never creates terminal proof
  or an indefinitely held stream slot merely from SETTLING.
- Interrupt acknowledgement is not terminal proof. Refresh authoritative state
  after an ambiguous response and retain its uncertainty without blind replay.
- Build replacement expects a typed busy blocker and a safe authorized idle
  handoff. Ordinary mutation requires exact build identity; same version text
  does not grant control over an old worker.

#### Write mode chosen at creation (`session_modes`)

The per-prompt Read/Write choice goes away. `session_modes` retains the user's
creation choice; requested/effective access, verification, writer state,
instruction identity and aggregate binding are separate provider observations.
A dedicated threadless snapshot must not overwrite can-edit with unknown/read-only.

| Mode | Behavior |
| --- | --- |
| Can edit | Modern creation selects a dedicated lane and requested write access under the checked configuration; send derives WRITE from creation intent. A typed WRITER_BUSY carries the safe holder identity; refresh through supported writer status when needed. |
| Read-only | Requested read access on a dedicated lane by default. Fixed read-only pooling cannot acquire write authority. A dedicated read-only Run transitions only through qualified same-thread support and explicit user action. |

Retain supported accepted v1 records in mixed-manifest workspaces. TASK-068
specifies old/new listing and projections; existing mode migration remains
version-qualified and cannot infer effective authority from creation intent.

#### Host and gateway

- Supervisor.
  - Retries with jittered backoff from 1 to 30 s, including the initial start. A
    missing executable is retried every 60 s.
  - Exhausting the restart budget starts a 5-minute cooldown, after which
    restarts resume.
  - The engine is assembled regardless of the first handshake.
  - `internal/recovery` is deleted.
- Orphaned gateways. Gul verifies a leftover gateway through `owner.json`,
  then sends SIGTERM and, if needed, SIGKILL. It never unlinks the socket.
- `internal/logging`.
  - Writes `~/Library/Logs/Gul/gul.log` (mode 0600, 10 MiB × 5 rotation).
  - Captures provider stderr line by line.
  - Redacts tokens, carrier and socket paths, and prompt or answer text.
- Certificate. The certificate is reissued at startup when fewer than 30
  days remain, valid for 825 days.
- `internal/config` (`config.json`).
  - Mode 0600, atomic writes, revisioned.
  - Flags override it, and the current flags are imported on first run.
  - Workspace roots and the Dolgorae path are editable only from the desktop
    origin.
- Tailscale and Dolgorae admission. These follow Section 3.3. Serve is
  inspected in the background every 30 s, and the last good result is kept for
  2 minutes.

#### Budgets

- Browser to Gul, per auth session.
  - Reads: 30/s with a burst of 90. Mutations: 2/s.
  - Streams: 3 per session, 12 in total.
  - Login: 5/min, counting failures only.
- Gul to Dolgorae.
  - The per-key floor, the 16/s window and the per-request capability probe
    are removed. Single-flight for identical reads stays.
  - Concurrency ceilings: 8 reads, 4 mutations, at most 6 streams. Six-stream
    operation requires provider performance qualification; legacy cost controls
    remain version-qualified test measures, not v2 semantics.
    E15 verifies allocation against checked fixtures; actual-runtime cap/timing
    qualification belongs to Phase 3 provider work and Phase 4 Gul verification.
  - Use a normal 4 MiB encoded timeline-page budget with compatible receive
    limits and checked one-large-item/artifact-backed behavior. Preserve complete
    content and page-by-page progress.
  - Negotiate by server instance and use warm configuration/profile caches.
    Avoid hot ListRuns, full resync on usage and repeated idle Git/ledger work.
    TASK-067 freezes measurement scope; warm GetRun/Profile p95 is at most
    50 ms and aggregate p95 at most 100 ms, with fresh proof at mutations.
- Provider stream allocation (E15-T21 implementation; E16-T3 regression gate).
  - Visible clients' viewed sessions have first priority. A focus change
    cancels and releases enough background watches before assigning their
    slots; the six-stream limit also holds during handoff. Do not wait for a
    background Turn to finish. Focus admission and events arriving immediately
    after it are included in foreground latency checks.
  - The remaining order is approval-needing sessions, active work, then other
    unresolved/manual-resolution background sessions. Fully idle unseen sessions
    use scheduled polling.
    Keep foreground slots while their leases remain valid and they fit the cap.
    Among waiting peers of equal priority, allocate to the least recently
    observed session, with stable session-ID tie breaking; background leases
    rotate within 10 s when equal-priority peers wait. Lower-priority sessions
    retain the polling deadline even under sustained foreground use.
  - If more than six distinct viewed sessions compete, rotate foreground slots
    fairly and retain bounded overflow polling. The one-second acceptance scope
    is the supported three-client/ten-session workload with at most six distinct
    viewed sessions; excess foreground demand is explicitly capacity-degraded,
    with visible freshness. Raising the cap requires measurements and renewed
    provider agreement, not a silent limit change.
- Polling.
  - Sessions outside the stream allocation that are viewed or have work in
    progress (an active turn, pending interaction, or active/unsettled aggregate
    members) complete an observation attempt at least every 10 s (REQ-PROJ-013).
    Slow/failing reads must not reset that deadline or block another session.
  - Fully idle sessions are polled every 10 minutes.
  - Closed sessions have no background provider polling.

Foreground latency is measured for ten minutes after warm-up on the declared
hardware/network/runtime: from an event becoming observable at the provider's
checked public interface to its visible browser paint. Record provider, Gul
commit/delivery and browser timing separately. Answers and approval cards must
appear within 1 s, including immediately after focus changes; command start and
completion cards use M4's 2 s bound. Connection loss, unsupported source events
and more-than-six foreground demand are labelled separately and cannot be used
to pass the healthy supported workload. TASK-069 must agree an observable event
origin/clock correlation and TASK-075/079 must qualify the provider timing and
watch cancellation/resume behavior; no unpublished wire timestamp is assumed.

E16-T3 checks six long-running background sessions plus a seventh foreground,
three clients viewing different sessions with a full pool, focus changes
followed by answer/approval events, and background progress observed within the
polling bound throughout sustained foreground use. E16-T4 measures the native
slice; E16-T14/E16-T16 repeat the applicable faults and exact final-pair workload.

Local storage work is measured separately from provider calls. E15-T21 replaces
`EngineRepository.Get`'s subject-wide `List` with a subject-scoped direct
per-session query and bounds preview content at the query boundary while
preserving Unicode and presentation order. E15-T21 tests subject isolation and
bounded projections; E16-T3 owns repeated actor-read fixtures with ten active
sessions plus accumulated closed history. E16-T4/E16-T16 record dataset sizes, query
counts, rows/bytes read and latency alongside the foreground measurements.
Closed-session provider silence alone cannot prove bounded local query cost.
The current all-session read pattern is observed; no latency failure has been
measured yet.

#### Package plan

| Action | Packages |
| --- | --- |
| Keep | auth, controller, files (plus changed files), workspace (live roots), deployment, desktop (picker bridge), app, delivery/web, domain, contract/port |
| Modify | gateway (+700 lines), host (+300), launch (+120), delivery/api (boundary kept; v2 handlers about 2k; limits), storage (+1.1k/−1.8k), cmd/gul |
| Add | provider, engine, push (about 600), config (about 350), logging (about 300) |
| Delete in M7.3 (isolated delivery switch before production cutover) | composition, reconnect, observation, action, mutation, replay, sessionclose, session (types move to controller), history, interaction (card parsing moves to provider), interrupt, recovery, submit, operation, presentation. About 8.9k source and 9k test lines; retain any adapter/validator needed for supported provider-v1 records. |

### 5.2 API: new `gul.v2` package (`api/proto/gul/v2/`)

Provider `dolgorae.public.v2` and browser `gul.v2` are separate contracts.
The bundle/server ship together; E16-T12 rehearses removal of browser v1 and replaced
packages on isolated data. Production receives that tested bundle only at the
post-Gate-D cutover. Retain provider-v1 artifacts needed for supported accepted
records. `AuthService` keeps its cookie, CSRF and Origin boundary.

| Service | RPCs and required behavior |
| --- | --- |
| Session | `ListSessions`, `GetSession`, `CreateSession`, `RecoverCreation`, `Submit`, `ResolveUnknownSubmit`, `Interrupt`, `CloseSession`, `Reconcile`/`Recover`, `ReleaseWriter`, `UpdateSession`, `SaveDraft`/`GetDraft`. Draft reads/saves carry revisions and `expected_revision` CAS with explicit conflict; Submit binds its consumed draft revision and acceptance cleanup is conditional (Section 5.1). Expose stable creation mode separately from requested/effective access, safe holder, typed required action and history degradation. Creation/unknown recovery uses operation lookup before exact-key replay. UpdateSession is Gul-local. |
| Conversation | `ListConversation` uses newest-first browser paging, at most 100 items, backed by checked opaque provider latest/forward pages; `ListActivity`, `ListResults`, `ReadOriginal`/`ReadResultChunk` verify complete length/SHA-256 with the existing 64 MiB cache. Result projection includes media type, availability, source identities, conflicts, coverage and gaps. |
| Interaction | `GetInteraction`/`ResolveInteraction` render only current supported command/file/permission/MCP/protected decision schemas, checked against Controller/Run/Turn/generation. Protected answers are never stored or replayed. |
| Events | `Watch(stream_id, after_seq)` emits typed deltas after commit; `Focus` retains viewed-session suppression. The existing in-memory 1k ring replaces SQLite polling. |
| Workspace | List/browse/register and `RegisterFromNativePicker`; no native absolute path reaches the browser. |
| Settings, Health | `Get`, `Update(patch, revision)`, `ListProfiles`, `GetHealth`, `RetryProvider`; compatible cached defaults, coded health and desktop-only provider/root edits. |
| Files | Existing calls plus `ListChangedFiles`/contained diff; `StageAttachment`/`DiscardAttachment` retain the 4 MiB staging cap/SHA-256 and protect both current-draft and open-attempt references from cleanup. `SubmitImage` uses a contained workspace path or staging attachment ID. |
| Push | `GetVapidKey`, `Subscribe`, `Unsubscribe`, `SendTest`; minimal encrypted payload and newly qualified interaction triggers, without prompt/command/path/answer content. |

Exact browser types are owned by their implementation Tasks; exact upstream
RPCs/fields come only from TASK-068. The Gul draft revision is local bookkeeping
and adds no provider wire field. This amendment changes planned browser contracts
without editing generated outputs.

#### Create-session defaults

| Setting | Default |
| --- | --- |
| Profile | Saved compatible profile, else the only compatible profile |
| Model | Saved setting, else provider-advertised default |
| Effort | Saved setting, else medium when compatible |
| Role/policy | Saved modern Markdown Role and policy selection provisioned through the documented host path |
| Access/lane | Can edit selects dedicated requested write; read-only selects the compatible read lane |

Capture requested/resolved choices in the creation attempt. Modern setup may
use approved Gul UX or documented host prerequisites without lowering S1's
no-launch-flags/under-five-minute criterion. No private registry reads, CLI
mutation fallback, legacy JSON Role rewriting or low-level Run creation after
Session-start failure is allowed. Typed creation effects use the checked table
and original-key lookup; a replay conflict cannot resolve prior uncertainty.

#### Push

- Keys and encryption: a VAPID P-256 key, with RFC 8291/8292 implemented on
  the standard library.
- Endpoints: Apple, FCM and Mozilla only.
- Payload: `{"v":1,"k":"approval|done|failed","s":id}`, never prompt, command
  or path text.
- No push is sent while the user is viewing that session. Subscriptions that
  return 410 are pruned.

### 5.3 Frontend: full rewrite

#### Technology

- Keep React 19, TypeScript, the Bun build and the embedded checked bundle.
- Development server: `frontend/scripts/dev.mjs`, serving HTTPS with HMR and
  proxying to the Go host.
- Routing: a small typed router of about 150 lines.
- Server state: TanStack Query v5, with mutations set to `retry: 0`.
- Styling: plain CSS with custom-property tokens and `@layer`.
- Markdown: the `marked` lexer with our own allowlisted React renderer. Raw
  HTML stays text.
- Code highlighting: `lowlight`, which produces a tree and is CSP-compatible.
- Diffs: our own unified-diff view.
- Copy: a typed Korean catalog in `frontend/src/i18n/ko.ts`, where every enum
  is mapped with `satisfies Record<Enum, string>`, so a missing value fails
  type checking.
- Budget: JS at most 200 KB gzip, CSS at most 20 KB gzip, no web fonts
  (because of the CSP).

#### Repository constraints to change (with the first UI in M1)

- Package validators. Add the new packages and the `dev` script to the
  dependency allowlist and the tsconfig validators. M7 replaces those
  validators with exact pins and a frozen lockfile.
- Banned browser APIs. Keep the scan in
  `scripts/test-foundation-boundaries.mjs` until M7.3 moves it to
  `internal/archtest`.
  - Keep banning `fetch(`, `WebSocket`, `localStorage`, `indexedDB` and
    `import(`.
  - Add `sessionStorage`, `innerHTML` and `dangerouslySetInnerHTML`.
  - Allow push registration only under `frontend/src/platform/`, in M6.
- Asset delivery (`internal/delivery/web/bundle.go`). Keep the CSP. Serve
  assets with `no-cache` instead of `no-store`, a manifest-SHA ETag and
  precomputed gzip, so each launch stops re-downloading 416 KB.
- Service worker (`frontend/service-worker.js`). Still no CacheStorage.
  M6 adds `push` and `notificationclick` handlers and a synthesized offline
  page.

#### Screens and routes (phone-first, autonomous-execution mission control)

| Route | Content |
| --- | --- |
| `/` Inbox (Live Mission Control) | Live KPI summary strip (autonomous running count, attention/exception count, total connected sessions); priority triage section ("Needs you" items with inline allow/deny, failures, unknown outcomes with original-key lookup, and unseen completions); live session overview cards showing creation-mode vs observed-access chips, relative time, and a mini chronological execution feed of recent commands/file edits |
| `/sessions` | Filters, search, grouping by workspace, favorites and archive |
| `/s/:id` | App bar (name, immutable creation-mode chip, observed access/writer badge, state, menu) and tabs (conversation, changes, files). Chronological live execution stream and bottom-anchored timeline: user prompt, vertical step-by-step execution rail (`CommandStarted` / `CommandCompleted` with exit status, elapsed duration and timestamp; `WorkspaceChanges` with inline unified diff drawer; Specialist verification status) that streams live during an active turn and collapses cleanly into an expandable summary group once the turn ends (reopening as unconfirmed if terminal evidence is missing or pruned, matching M4.1 and `docs/operations.md`), exception/protected-input approval cards, Markdown answer, and turn completion summary. "New messages" and "approval waiting" pills. Sticky composer with attachment, auto-growing textarea and send/stop; photos, camera and paste are resized to a 2048 px JPEG on the client and previewed via CSP-safe base64 data URLs. |
| `/new` | Workspace, mode cards (`CAN_EDIT` / full-permission autonomous mode preselected by default), first prompt, collapsed advanced settings with plain labels and server defaults |
| `/s/:id/changes`, `/s/:id/files`, `/w/:wid/files` | Changed files with +/−, diffs, browser; `.git` hidden; one status badge |
| `/s/:id/history`, `/s/:id/results/:rid` | Sent prompts; Specialist results |
| `/settings/*` | Health in plain Korean, workspaces (Finder picker on the Mac), defaults (Enter-to-send, theme), notifications, sign out |
| Login, setup | A centered card; setup is a Mac-only wizard |

Layouts: the phone uses bottom tabs (inbox, sessions, settings); a tablet uses
a rail, list and detail; the desktop (1024 px and up, including the Wails
window) uses a 280 px sidebar, a center chronological execution and conversation
column of at most 760 px and a 360–400 px live context inspector (changed files,
runtime authority provenance, and chronological execution summary). URLs are the
same at every size.

#### Interaction rules

- Full-permission autonomous operation by default.
  - Sessions created in `CAN_EDIT` mode request autonomous full-permission
    operation (`CREATION_MODE_WRITABLE` with `workspaceWrite` and delegated policy
    under the checked host configuration). When the provider confirms writable
    effective access under that policy, routine commands and workspace edits
    stream into the chronological execution rail in real time without stopping
    the turn for manual permission prompts; creation mode and observed effective
    access remain separate displayed facts so read-only or unverified runtime
    states never claim active write authority.
  - Interactive PTY/Web Terminal emulation remains out of scope (`REQ-OUT-004`);
    instead, chronological execution steps (`CommandStarted`, `CommandCompleted`,
    `WorkspaceChanges`) and Gul-local file diffs provide real-time step-by-step
    operational visibility without any extra `gul`–`dolgorae` wire fields.
- Errors. Show one inline error per region, with a retry or "check on the
  Mac". Never stack alerts or remove content already shown. Every typed error
  and blocker maps to Korean catalog copy.
- Unknown outcomes.
  - Never show "sent", "closed" or "stopped" for an unconfirmed result.
  - Show amber "needs checking" with original-key lookup, permitted exact
    replay and provider-named recovery. Draft editing cannot resolve or retire
    the attempt. Legacy records without lookup identity may record a clearly
    non-authoritative manual annotation; no uncertain work is resent as new.
- Stop and close.
  - Both use a single ConfirmSheet. Closing during a running or unverified turn
    requires an unchecked-by-default "stop running work and close" consent
    checkbox (per `REQ-PROMPT-004` and `docs/operations.md`).
  - Status text is tied to the state version, so no stale alerts survive.
  - Show safe holder/current access in details and blockers, using plain Korean.
    Keep the creation-mode chip separate from provider-owned writer authority.
- Approval cards (exception-only under full permission).
  - Render only the current checked decision schema: bounded allowed command/
    file projection, permission/MCP choices or protected input when a turn
    encounters an out-of-policy boundary or explicitly protected prompt. Validate
    current Controller/Run/Turn/generation; preserve explicit decline and stale
    rejection.
  - Cards are keyed by ID, so updates never remount them or lose typed answers.
- iOS notifications. Explain Add to Home Screen, request permission inside
  the tap handler, then offer a test notification. This is hidden in Wails.
- Offline. Keep cached content under "disconnected · info from 3 minutes
  ago". Reconnect with a 1/2/5/10/30 s backoff, and immediately when the app
  becomes visible.
- IME. Reuse `ime-submit.ts`.
  - On touch keyboards, Enter inserts a newline.
  - On hardware keyboards, Enter sends, Shift+Enter inserts a newline, and
    Cmd+Enter always sends.
  - Never send during composition.

#### Design system

- Tokens:
  - light and dark themes;
  - 4 pt spacing;
  - radii of 6, 10, 14 and 20;
  - motion durations of 120, 200 and 320 ms, respecting reduced motion;
  - touch targets of at least 44 px.
- Fonts: `-apple-system, "Apple SD Gothic Neo", "Pretendard", system-ui`, with
  `word-break: keep-all`.
- iOS: `viewport-fit=cover`, inputs of at least 16 px, `100dvh`, safe-area
  insets, and a `visualViewport` keyboard inset.
- Accessibility: `lang="ko"`, ARIA tabs, and one polite plus one assertive live
  region.
- Components: AppShell, Button, Tabs, Sheet, ConfirmSheet, StatusPill, Banner,
  InlineError, EmptyState, Skeleton, Toast, Markdown, CodeBlock, DiffView,
  Composer, ChronoExecutionRail, ActivityGroup, ContextInspector, InteractionCard,
  UnknownOutcomeCard, JumpPill, ConnectionBanner and NotificationOnboarding.

#### Data layer

- Stream. One StreamController owns the multiplexed stream.
  - Per-delta pure reducers apply a delta only when its entity version is
    newer, coalesced per frame.
  - A gap invalidates only the affected queries and keeps the data on screen.
  - A 45 s heartbeat watchdog detects dead connections.
- Paging. Load newest first and fetch older pages with `before`.
  - `?entry=` opens a detached view around one entry, with a jump to latest.
  - Safari needs manual scroll anchoring.
- Sending. An optimistic "sending" bubble stays until the server confirms
  the same `attempt_id`.

#### Reuse

- Keep as is: `auth-client.ts`, `operator-clients.ts`, `ime-submit.ts`,
  `paged-provider-list.ts`, `native-bootstrap.ts`.
- Generalize `prompt-original.ts` into a verified artifact reader.
- Extract only these parts:
  - the classification logic in `domain-errors.ts`;
  - `imageDataURL` from `safe-markdown.tsx`;
  - the launch helpers from `launch-selection.tsx`;
  - `collectAnswers` and `sendInteractionResponse` from
    `interaction-card.tsx`;
  - `validSetupPassword` from `first-run-setup.tsx`.

#### Delete

- Components: `session-detail`, `conversation-panel`, `operator-app`,
  `writer-*`, `provider-*`, `runtime-choices`, `workspace-registration`,
  `prompt-history`, `specialist-results`, `file-pane` and `file-preview`.
- App files: `app.tsx`, `auth-app.tsx` and `styles.css`.
- Tests: the static-markup tests.
- Harnesses: `frontend/browser/`, once scenario tests replace it.

### 5.4 Documentation and process rebaseline

The documentation work happens in two steps. M0.1 adds only a minimal bridge,
so that the current source-of-truth documents name this rebuild as the next
work. The consolidation in the rest of this section happens in M7, after the
product works, so reducing line counts never delays product work.

#### Minimal bridge (M0.1, registered)

- Required Specifications Section 1.1 and ADR-0055 adopt the invariant changes
  and requirement amendments below for E15/E16 work. Master confirmed the
  Section 3.3 network amendment on 2026-11-07; E16-T4 implementation remains
  due. Unchanged requirements remain authoritative. The old tables preserve accepted scope;
  E9 qualification owners alone move to E16-T14/E16-T15/E16-T16.
- The original roadmap registered E15-T1..T20, appended their permanent identities
  and retired E9-T1..T3 without completing them. That registration remains historical.
  ADR-0056 added E15-T21. ADR-0057 keeps it in E15, retires the unstarted
  product allocations and appends E16-T1..T16; Active Task remains None.
- Architecture, implementation memo and AGENTS distinguish the approved
  rebuild target from the implemented legacy application.
- The SOT checker accepts E15/E16's shared rebuild dossier while retaining the existing
  shared-dossier policy for other pending Epics, ID/owner/order checks and
  negative fixtures.
- Current lifecycle authorities, checks and Podway Procedures stay in place
  until final E16 audit, Master acceptance and closeout. M7.4 prepares the
  replacement system; removal happens only after those gates.
- `bash scripts/check-sot.sh` and `node scripts/test-sot.mjs` verify registration.

#### New document set (M7, about 1.3k lines, down from 7.5k)

| Document | Size | Content |
| --- | --- | --- |
| `PRODUCT.md` | ~250 lines | Scenarios with tap and time budgets, and e2e IDs |
| `INVARIANTS.md` | ~180 lines | Invariants, Dolgorae constraints, a security table with a guard-test column |
| `ARCHITECTURE.md` | ~300 lines | |
| `DECISIONS.md` | ~200 lines | About 27 retained ADRs at four to eight lines each, plus the new decisions |
| `ROADMAP.md` | ~120 lines | |
| `docs/OPERATIONS.md` | ~110 lines | |
| `TESTING.md` | ~60 lines | |
| `AGENTS.md` | ~45 lines | |

#### Archive and removal (after final E16 audit/closeout)

- E16-T13 prepares the replacement files and checks. Complete the final audit,
  Master acceptance and lifecycle closeout under the current authorities first.
  Promote retained evidence, Task dispositions and feedback into the new set
  before removing their previous owners. The ~1.3k-line budget applies to the
  new active document set, excluding historical archives.
- Tag `legacy/sot-2026-10` only with separate approval.
- Move `required-specs.md`, the ADRs and `architecture.md` to `docs/archive/`
  as non-authoritative rationale.
- Delete `roadmap.md`, `implementation-memo.md`, `docs/todo/` (including this
  dossier, once its remaining checklist and log move into `ROADMAP.md`),
  `task-identities.json` and `deferred-feedback.md`.
- Carry E8-FB-006, E8-FB-010, E8-FB-021 and E14-FB-014 into `ROADMAP.md`.

#### Invariants in `required-specs.md` Section 4 (49 in total)

- Keep (30): 1, 2, 5..8, 10, 12, 15, 16, 18, 19, 21..26, 28, 30..32, 35,
  38..41, 45, 47, 48.
- Rewrite (6):
  - 9: show access exactly as Dolgorae reports it, and derive write intent from
    the mode chosen explicitly at creation.
  - 17 and 44: persist the key and the request digest before dispatch;
    attempt records never hold prompt text; nothing is resent
    automatically, and a same-key resend is user-initiated and
    digest-checked.
  - 27: fail closed per action and session, never globally.
  - 29: a foreground pending approval becomes visible within 1 s under the
    Section 5.1 supported workload; overflow background observation stays bounded
    at 10 s. Disconnected/capacity-degraded visibility is explicit.
  - 33: the slow-consumer clause moves to the architecture.
- Drop (13):
  - 3 and 4: duplicates.
  - 11 and 20: scope statements.
  - 13, 14 and 49: deferred Gorae and Podway work.
  - 34: becomes a contract constraint.
  - 36 and 37: move to the architecture and tests.
  - 42 and 43: stamp convergence is removed.
  - 46: an implementation detail.

#### Requirement amendments (text checked against `required-specs.md`)

| Requirement | Amendment |
| --- | --- |
| REQ-OUT-004 | Show `safe_command`, exit status, changed paths and FileService diffs. Reasoning stays out. |
| REQ-PROJ-011 | Use the checked v2 OPERATIONAL inventory produced by TASK-079; MINIMAL has its own qualified inventory and explicit availability. |
| REQ-UI-001..004, 009, 010 | Replace with scenarios. Keep 006..008 as scenarios. |
| REQ-DIRECT-009 | Use remembered defaults; details go under "advanced". |
| REQ-PROMPT-001 | Becomes a filter inside the conversation. REQ-PROMPT-004 stays. |
| REQ-NET-004 | Confirmed 2026-11-07: scope Funnel refusal to Gul's endpoint, return 403 for Tailscale-Funnel-Request, and require matching Tailscale CLI/daemon versions at least 1.102.4; E16-T4 implementation remains due. |
| REQ-AUTH-004 and ADR-0013 | Per-session buckets instead of global windows; the login limiter counts failures only. |
| REQ-PROJ-012, 018, 019; REQ-REC-005, 006, 009; REQ-RUNTIME-015 | Replace global gates and stamp convergence with per-session isolation; blocking stays scoped to the affected session. |
| REQ-PROJ-013 | Six provider streams with foreground preemption, priority/fairness and bounded overflow observation; Section 5.1 defines supported foreground latency, background progress and local storage measurements. |
| REQ-REC-007 | Modern uncertainty resolves through authoritative original-key lookup/checked replay or named recovery, never text matching, edited material or a user annotation. Unsupported legacy lookup identities retain non-authoritative manual review without new-key resend authority. |
| REQ-REC-011 | Persist immutable creation/submit intent before effects; keep attempts prompt-free and capture requested/resolved configuration. Look up stored operation facts before file-dependent replay; replay is explicit and uses the original key/digest. |
| REQ-DATA-004 | Keep storage classes and configurable 30-day draft/conversation retention. CAS saves use non-reused revisions; attempts bind consumed versions, immutable replay material is separate, and acceptance only clears that current version. Attachment cleanup preserves both current-draft and open-attempt references. Open-attempt material/stable paths are exempt from TTL/close/discard cleanup until authoritative resolution. Legacy StartRun replay expiry stays version-qualified and cannot resolve modern uncertainty. |
| REQ-DATA-002 | Applied migration statements/digests remain immutable, including migration 13. Features append additive migrations; final destructive cleanup is numbered after them. Verify v12/v13 upgrades, backups, accepted identities, unresolved attempts and carriers. |
| REQ-PROJ-005 | Gul SQLite may also own drafts, session modes, the activity and conversation caches, push subscriptions and the VAPID key. |
| REQ-PROJ-009 | Resume cursors stay in one checkpoint store; cached activity and conversation rows may carry their cursor as identity. |
| REQ-DIRECT-004 | The browser's Submit carries no intent. Gul derives the explicit `write_intent` it sends to Dolgorae from the mode chosen at creation. |
| REQ-DIRECT-006 | Eligibility is computed per session from the latest snapshot and is advisory. Advertised capability is still required, and the provider's revision fencing rejects stale actions. |
| REQ-DIRECT-011 | An image reference is either a workspace path or a Gul staging attachment ID. |
| REQ-WRITER-001, 002, 008 | Writer details move to the session details view. The mode chip shows the creation-time mode, the access state is shown exactly as Dolgorae reports it, and the engine's per-session eligibility replaces the closed evaluator. |
| REQ-RUNTIME-018 | Initial start failures are retried too. Budget exhaustion starts a 5-minute cooldown; protocol incompatibility still stops restarts. |
| REQ-API-009, 010, 011 | Replaced by the `gul.v2` Session and Conversation services (Section 5.2). |
| REQ-QA-003, 006 | Browser coverage comes from the scenario suite (Section 4). Release acceptance is redefined in M7. |
| REQ-RUNTIME-003, 008; REQ-CONSUMER-003 | Exact production release/version/contract admission with strict-hash mode retained; separate isolated checksum-bound RC profile. Descriptor declaration is not runtime support; extra optional methods do not invalidate the required subset. |

The ADR-0056 bridge also assigns successor contract inventory/pin generation
and checks (REQ-CONSUMER-001/002, REQ-RUNTIME-001/014/021/022) to E15-T21,
modern creation/operation lookup (REQ-DIRECT-020) to E16-T1, typed interactions and
retained close (REQ-SESSION-002) to E16-T2, and complete result provenance/gaps
(REQ-SESSION-004) to E16-T8. Keep their historical Current State rows intact.
Generate successors from published authorities through `make generate-contract`
and verify reproducibility through `make contract-check`; never edit generated
outputs or reinterpret frozen v1 fields. Consumer and provider canaries and
real runtime qualification keep their separate owners.

#### `AGENTS.md` (replacement prepared at E16-T13, promoted after closeout)

- Keep:
  - Korean polite speech and the "Master" address;
  - the core behavior rules;
  - the commit header tags;
  - the contract and API regeneration rules (`make generate-contract` and
    `contract-check`, `make generate-api` and `api-check`);
  - generated gRPC only in production.
- Remove:
  - the source-of-truth precedence;
  - the single active-task slot;
  - the task registry;
  - the required `Aquarium-*` trailers;
  - the mandatory Podway and Aquarium handlers.

#### Tooling (M7 preparation and final closeout)

- After final audit/closeout, delete:
  - `scripts/check-sot.*`, `scripts/test-sot.mjs`, `scripts/validate-*.mjs`,
    `scripts/test-validate-*.mjs`, `scripts/test-toolchain-check.sh` and
    `scripts/test-contract-command.sh`;
  - `docs/task-identities.json`;
  - `.podway/procedures/` and `.podway/config.yaml` (regenerable through
    `aquarium:dev-setup`);
  - `frontend/browser/verify-*.py`, once e2e replaces them.
- Replace `scripts/test-foundation-boundaries.mjs`, which hardcodes about 30
  `internal/*` directories and fails once packages are deleted, with
  `internal/archtest`, which uses `go list -deps`. Do this in the same change
  that deletes the replaced packages (M7.3).
- Added earlier, when first needed. The current Makefile validator must
  accept the new targets until M7 removes it.
  - `scripts/backup-gul.sh` (M0.3).
  - `e2e/`, Playwright over the fixture's stdin protocol, run by a new
    `make test-ui` target (M1.6).
  - `scripts/check-scenarios.mjs`, which requires every scenario ID to appear
    in a test title (M1.6).
  - `scripts/package-app.sh` and `make app` (M3.1).
- Mulgae and Gaori stay as optional tools.

## 6. Milestones and task checklists

The order follows vertical slices:

1. Preserve the legacy installation and isolate development.
2. Build one thin end-to-end loop, with the new engine and a minimal UI
   growing together.
3. Check that loop on the iPhone and against the real provider.
4. Package, rehearse and use the isolated test-mode slice.
5. Expand, qualify the complete pair, then seek separate production cutover approval.

Each milestone ends with a demonstration to Master on a device.

### 6.1 Registered Task and scenario ownership

The [canonical roadmap](../roadmap.md#e15-adopt-the-contract-and-correct-the-rebuild-foundation)
owns lifecycle and dependencies. E15 and its retained T1..T4 and T21 are
Completed. E16-T1..T16 are Completed. Original E15-T5..T20
rows stay Historical/Retired with unchanged registry presence. The scope mapping below
retains their previous allocations. Post-release labels refer to v0.1.3 and do
not require v0.1.4 publication before candidate qualification.

TASK-068's completed Phase 1 package is E15's external entry. E15-T21 and
foundation closeout provide the completed [Phase 2 acknowledgement](../handoffs/E15-H2.md);
TASK-069 consumes it in Phase 3. E16 waits for E15 closeout, Gate A and the
complete fixed provider candidate, including TASK-087. Provider references below identify scenario/
capability authorities already supplied by that handoff, not routine future
waits. Gate B is internal early validation; Gates C/D never gate E16 completion.

| Roadmap Task | Technical checklist ownership | Package/candidate authority |
| --- | --- | --- |
| E15-T1 | M0.2..M0.4; preservation, backup and scratch data restore | Historical accepted scope |
| E15-T2 | M0.5; development isolation and logging | Historical accepted scope |
| E15-T3 | M1.1; reliability, assembly and rate limits | Historical accepted scope |
| E15-T4 | M1.2/M1.7; read portions of M1.4/M1.5 | Historical accepted scope |
| E15-T21 | Checked v2 package pin/agreement evidence, G4-1..7 corrections, foreground stream allocator and bounded local queries before E16-T1; additive migrations as needed | Completed Phase 1 TASK-068; scoped fixture proof; actual-runtime proof belongs to E16 |
| E16-T1 | M1.3..M1.5 modern creation/submit, revision/CAS draft API and conflict UX, conditional cleanup, immutable attempts/material and lookup; five draft regressions | TASK-068/070/076/078 |
| E16-T2 | M1.3..M1.5 typed interaction, interrupt, retained close and recovery | TASK-071/079 |
| E16-T3 | M1.6/M1 exits, v2 fake/UI, draft and foreground/background regressions, accumulated-history actor reads and actual-Gul native harness; Gate B | TASK-069/070/071/078/079 |
| E16-T4 | M2 devices/network confirmation, candidate faults and performance | TASK-075/079 and exact RC |
| E16-T5 | M3.1/M3.2 early packaging and isolated migration/recovery rehearsal; final-pair requalification belongs to E16-T16 | Fixed Phase 3 candidate; final Gul-pair requalification at E16-T16 |
| E16-T6 | M3.3/M3.4 isolated test-mode deployment/use retained for later Tasks | Gate B slice; production handoff separately needs TASK-088/089 |
| E16-T7 | M4.1..M4.3 safe activity, timing, changes/files/diff | TASK-079 |
| E16-T8 | M4.4/M4.5 individual/group/merged results and attachments | TASK-084/085 |
| E16-T9 | M5.1..M5.3/M5.5 modern setup/defaults/first run | TASK-075/076/078 |
| E16-T10 | M5.4/M5.6 exact production admission, adoption/local UpdateSession/ReleaseWriter | TASK-068/078/087 |
| E16-T11 | M6 encrypted minimal push and qualified decision kinds | TASK-079 |
| E16-T12 | M7.1..M7.3 v2 operations and final destructive migration after additive migrations, isolated v12/v13 upgrade/restore and legacy Gul cleanup | Agreed package and relevant implemented Tasks |
| E16-T13 | M7.4 documentation/test preparation; authorities remain through closeout | Agreed package and retained ownership |
| E16-T14 | M7.5 integration/fault checks; inherited E9-T1 | Relevant provider Tasks through TASK-087 |
| E16-T15 | M7.5 security/canaries; inherited E9-T2 | Relevant implemented Tasks and exact candidate |
| E16-T16 | M7.5 complete Gul-owned campaign, own final QA/devices/faults/soak, final-pair rehearsal and bounded real-account flow; Phase 4 package; inherited E9-T3 scope | Fixed Phase 3 provider candidate; later TASK-088/089 consume the completed output and are not entry/completion gates |

#### Superseded product allocations

These rows preserve the original required scope and predecessor allocation;
current dependencies and owners are the E16 rows above and the roadmap. Every
original registry entry remains unchanged; no original ID was renamed or reused.

| Retained Historical/Retired ID | Newly allocated owner | Original predecessors | Original required scope |
| --- | --- | --- | --- |
| E15-T5 | E16-T1 | E15-T21; A: Contract agreed | Modern create/recover/submit; revision/CAS drafts and conflict UX, consumed-version binding, conditional cleanup and separate immutable material with shared attachment protection; five late-acceptance/restart/CAS/lookup/attachment regressions; original-key lookup/explicit replay cannot retire unknown identity (M1.3..M1.5); TASK-070/076/078 |
| E15-T6 | E16-T2 | E15-T5 | Typed permission/MCP/command/file/protected cards; ambiguous interrupt refresh; one retained close operation with named recovery and non-progress attention (M1.3..M1.5); runtime dependencies TASK-071/079 |
| E15-T7 | E16-T3 | E15-T6; TASK-079 runnable for native acceptance | Checked v2 fixture/make test-ui; S2/S3 conversation/S4 approval/S5/S7..S10 plus draft-version, saturated-pool focus/background fairness and accumulated-history actor-read regressions; opt-in make test-live actual-Gul harness with checksum-bound RC admission and agreed command/environment/output/native smoke (M1.6); TASK-070/071/078/079 |
| E15-T8 | E16-T4 | E15-T7 | Confirm network amendment; approved Serve/iPhone IME/layout and isolated unpublished-RC M2.3; worker/admission/build replacement, mixed workspace and large history; measure saturated-pool foreground latency/background progress and local actor reads with accumulated closed history; slice corrections; TASK-075/079 and exact candidate |
| E15-T9 | E16-T5 | E15-T8 | Early packaging and isolated candidate-pair/contract migration/recovery rehearsal; verify versions/checksums and Gul-owned backup/restore without provider downgrade promises (M3.1/M3.2); no TASK-087 entry dependency; T20 requalifies the final pair after TASK-087 |
| E15-T10 | E16-T6 | E15-T9 | Isolated deployment and approved iPhone use against test-mode candidates; retain rehearsal for later Tasks (M3.3/M3.4); production cutover is a separate release handoff after T20, Epic closeout and Gate D |
| E15-T11 | E16-T7 | E15-T10 | Checked TASK-079 activity/safe-command events, status/timing and availability; changes/diff/read-only files with S3/S6 and path/reasoning canaries (M4.1..M4.3) |
| E15-T12 | E16-T8 | E15-T11 | Individual/group/merged artifacts with full length/SHA-256, source identities/conflicts/coverage/gaps; immutable unresolved attachments with resize/paste/camera/discard rules (M4.4/M4.5); TASK-084/085 |
| E15-T13 | E16-T9 | E15-T12 | Modern policy/Markdown Role setup, compatible cached Profile/default discovery, path/version checks, settings/workspaces/native-picker S1 and phone workspace-add (M5.1..M5.3/M5.5); TASK-075/076/078 |
| E15-T14 | E16-T10 | E15-T13 | Exact release/contract admission with strict-hash mode and required-subset negotiation; safe writer holder/current access separate from stable creation mode; host-only adoption, Gul-local UpdateSession and guarded ReleaseWriter (M5.4/M5.6); TASK-068/078/087 |
| E15-T15 | E16-T11 | E15-T14 | Minimal encrypted PWA/Push for TASK-079-qualified interaction kinds, viewed-session suppression, protected-payload absence, onboarding/mobile and full S4/offline budgets (M6) |
| E15-T16 | E16-T12 | E15-T15 | V2 operations/rotation/diagnostics/Serve; final destructive migration numbered after feature additions, immutable applied digests and isolated v12/v13 upgrade/restore checks preserving backups/identities/unresolved attempts/carriers; legacy Gul API cleanup and supported provider-v1 data; archtest (M7.1..M7.3) |
| E15-T17 | E16-T13 | E15-T16 | Prepare v2 consolidated documents/test facade with retained history/feedback; preserve current lifecycle authorities and Procedures through audit/closeout (M7.4) |
| E15-T18 | E16-T14 | E15-T17 | Inherit E9-T1 on agreed v2/implemented provider Tasks: actual-Gul loss/deadline/lookup/recovery, newer-draft/shared-attachment preservation across restart, stream priority/fairness/history/results, build changes and candidate provenance (M7.5 integration) |
| E15-T19 | E16-T15 | E15-T18 | Inherit E9-T2 on v2: credential/path/secret/diagnostic/multi-client checks; safe activity, protected answers, Push/storage/carrier canaries and exact candidate admission (M7.5 security) |
| E15-T20 | E16-T16 | E15-T19; TASK-087 complete and exact candidate available for joint acceptance | Inherit E9-T3: S1..S10/devices/Wails/headless; deterministic native 24-hour three-client fault/soak, final-pair v12/v13 recovery rehearsal, foreground/local-query measurements and separately authorized bounded real-account create/work/approval/result/follow-up/close; joint qualification with TASK-088, inputs to TASK-089/Gate D; TASK-089 completion is not an entry prerequisite (M7.5) |

Tick a split M item only when every owning Task's portion is verified. M0.1 is
registration work outside the product Task list; it completes no E15 member.

| Scenario | Initial coverage and completion owner | Final qualification |
| --- | --- | --- |
| S1 | E16-T9; first run and phone workspace addition | E16-T16 |
| S2 | E16-T3; new-session fixture, real-binary check at E16-T4 | E16-T14/E16-T16 |
| S3 | E16-T3 conversation only; E16-T7 completes activity and timing | E16-T14/E16-T16 |
| S4 | E16-T3 approval only; E16-T11 completes Push and notification budgets | E16-T15/E16-T16 |
| S5 | E16-T3; busy draft and explicit next send | E16-T14/E16-T16 |
| S6 | E16-T7; bounded changes/diff timing | E16-T14/E16-T16 |
| S7 | E16-T3; consented interrupt/close and authoritative pending settlement | E16-T14/E16-T16 |
| S8 | E16-T3; outage/unknown UI, real-binary same-key recovery at E16-T4 | E16-T14/E16-T16 |
| S9 | E16-T3; ten sessions, three clients, five minutes with no 429 | E16-T14/E16-T16 |
| S10 | E16-T3; newest-first 30+ turns and cold-open budget | E16-T14/E16-T16 |

E16-T15 qualifies security across all applicable scenarios. E16-T16 includes
actual iPhone, iPad, desktop, Wails and headless checks, a 24-hour three-client
soak with sleep/wake and gateway kill, plus rollback. A device demonstration
does not complete the Epic or authorize publication. Production cutover follows
E16-T16, Epic closeout and Gate D under separate release/installation authority.

### M0: Preserve, isolate and bridge

- [x] M0.1 Add the minimal source-of-truth bridge (Section 5.4): the note in
  `required-specs.md`, the ADR and the roadmap changes. `bash
  scripts/check-sot.sh` and `node scripts/test-sot.mjs` pass.
- [x] M0.2 Preserve the legacy app.
  - Tag `legacy/pre-rebuild`.
  - Copy the running bundle to `~/Applications/Gul-legacy.app`.
  - Record its sha256 and launch flags.
  - At preservation no original process was running. The observed installed
    bundle was copied; launch inputs were reconstructed from saved metadata,
    with that provenance recorded rather than claimed as an observed argv.
- [x] M0.3 Add `scripts/backup-gul.sh` with the carrier manifest (Section 7)
  and take the first backup.
- [x] M0.4 Run a restore drill on a scratch copy with the legacy build and the
  provider disabled. Both sessions must be listed and the carrier manifest
  must match. This drill proves data restoration only.
- [x] M0.5 Add the development guard (`Gul-dev`, port 17424, production
  directory refused) and `internal/logging`.

Exit criteria:

- The roadmap names the rebuild as the next work, and the source-of-truth
  checks pass.
- The restore drill passes.
- The legacy app still builds and runs unchanged.

### M1: Thin vertical slice on the fixture

Goal: in Phase 4, create a modern session, send a prompt, resolve a typed approval
and send the next instruction through actual Gul. Use the agreed v2 fixture and
the opt-in native harness against the complete Phase 3 candidate. Gate B is
early validation after these mutations exist, without a repository switch.

- [x] M1 alignment (E15-T21): validate/pin TASK-068 artifacts, prepare exact
  acknowledgement evidence for E15 closeout and later TASK-069, and correct G4-1..7 with focused
  regressions, including advisory heartbeat, separate mode/access, error/effect
  contexts, independent history/page progress, refresh masks and byte limits.
  Keep historical-defect fixtures version-qualified; the target fake models
  v2 acceptance/replay/refusal/lookup/recovery, typed decisions, safe activity,
  slow-consumer resume and result gaps. Current [redacted] storage is not raw argv.
  Consumer canaries use checked fixtures; actual producer qualification follows
  at Gate B/E16-T7. E15-T21 completion requires its correction scope, not provider release.
  Add foreground preemption/fairness and direct per-session/bounded preview
  queries with focused regressions. Append migrations for new persisted fields;
  preserve migration 13's statements and digests.

- [x] M1.1 Make the reliability fixes the slice depends on:
  - gateway supervisor retry, including the initial start;
  - runtime assembly regardless of the first handshake;
  - removal of the per-request capability probe and the 250 ms per-key floor;
  - per-session rate limits;
  - a missing workspace root no longer blocking startup;
  - orphaned gateway handling.
- [x] M1.2 Add `internal/provider` and the engine core:
  - actors and resync;
  - event ingestion (`OPERATIONAL`, with `MINIMAL` as fallback);
  - the newest-first conversation cache;
  - the storage classes.
- [x] M1.3 Add the loop's mutations:
  - create with defaults and session modes;
  - modern creation/submit with immutable attempts, original-key lookup,
    permitted exact replay, named recovery and version-qualified legacy review;
  - interaction resolution;
  - interrupt;
  - close, including consent, the in-progress and lost-response cases, and
    SETTLING;
  - revisioned server drafts with CAS conflict UX, consumed-version binding,
    separate immutable replay material and conditional draft/attachment cleanup.
- [x] M1.4 Add the minimal `gul.v2` surface and its generated TypeScript
  client (`make generate-api`, `make api-check`):
  - `ListSessions`, `GetSession`, `ListConversation`, `Watch`;
  - `CreateSession`, `RecoverCreation`, `Submit`, `ResolveUnknownSubmit`;
  - `ResolveInteraction`, `Interrupt`, `CloseSession`;
  - `ReadOriginal`, `SaveDraft`, `GetDraft`.
- [x] M1.5 Build the minimal UI:
  - tokens, app shell, router, query layer, and the Korean catalog for the
    slice;
  - the inbox and the sessions list;
  - the session view: bottom-anchored timeline, Markdown answers, approval
    card, composer with the IME rules, unknown-outcome card, and the Stop
    and Close ConfirmSheet;
  - new session.

E15-T4 completes the M1.4 read services, Watch, Focus and ReadOriginal, and the
M1.5 read shell, inbox, sessions and anchored Markdown timeline. T1 and T2
complete the remaining mutations and minimal UI for the source/fixture scope.
T3 completes M1.6 and the early native M1 exit within the declared fixture and
accountless fixed-H3 smoke scope. Final device/account/soak qualification stays
with its later owners.

- [x] M1.6 Extend the fixture with scripted turns that produce final answers,
  approvals and lost submit responses, and with at least ten sessions. Add e2e
  at 390×844 and 1440×900 for S2, S3 without activity cards, S4 without push,
  S5, S7, S8, S9 with three clients, and S10.
  Include all five draft-version cases in Section 5.1 and the full-pool focus/
  fairness cases, plus repeated actor reads with accumulated closed history.
- [x] M1.7 Add migration 13: additive, with an automatic `VACUUM INTO` backup
  and a v12 golden test. Legacy unknown attempts become manual-resolution
  items.

Exit criteria:

- The slice's scenarios pass on the fixture.
- Close shows pending until the aggregate confirms it, and no stale status
  text remains afterwards (S7).
- Ten sessions and three clients run for five minutes with no 429, and one
  broken session leaves the others usable (S9).
- Lost creation/submit responses resolve by original-key lookup/permitted
  exact replay with exactly one accepted operation/Turn. Definitive refusal
  permits the checked original-key retry once; changed payload cannot retire
  earlier uncertainty. Acceptance receipts remain distinct from completion.
- Saving B after submitting A survives A's delayed acceptance and lookup, across
  restart; stale CAS saves have no effect. Attachment cleanup preserves B's
  references and cannot mutate A's frozen material.
- Foreground and background timing meet Section 5.1 under stream saturation;
  six background sessions cannot force a newly viewed seventh into 10 s polling.
- Prompt and answer canaries appear only in their Section 5.1 content stores;
  attempt metadata stays prompt-free. Protected-answer and credential canaries
  appear nowhere.

### M2: Devices and the real provider

Master's 2026-11-11 [current development directive](../required-specs.md#current-development-directive-amended-2026-11-11)
supersedes this checkpoint's earlier performance and physical-device scope.
Use this machine's browser for current functional UI verification. Do not run
latency, throughput, actor-read benchmarks or timed load campaigns, and do not
block development on their prior results. Retain historical evidence. iPhone
and Serve operations require a later explicit request; functional lifecycle,
recovery, paging and session-isolation checks remain due.

- [x] M2.0 Master confirmed the Section 3.3 network requirement on 2026-11-07.
  Implementation remains due; obtain separate approval before actual Serve changes.
- [x] M2.1 Implement the Funnel scope, the Tailscale minimum-version check and
  the background Serve inspection.
- [x] M2.2 Check the slice in a browser on this machine against the fixture
  host. Verify the actual create, draft, Submit, approval, history and Close UI.
  Physical iPhone/Serve verification is outside the current checkpoint.
- [x] M2.3 Run the slice against the real Dolgorae binary under an isolated
  HOME, with the pinned actual Codex app-server backed by scripted loopback
  Responses:
  - the first WRITE;
  - an approval;
  - a gateway kill mid-submit, then original-key lookup/permitted replay;
  - killed worker/orphaned admission, build replacement and mixed legacy/modern
    workspace; large timeline/partial degradation and bounded stream ownership.
  Check functional foreground focus handoffs, background convergence and
  session isolation. Do not add performance measurements to these checks.
  Use unpublished checksum-bound candidates, with TASK-075/079 support.
- [x] M2.4 Fix what M2.2 and M2.3 reveal before expanding.
  The implementation memo distinguishes retained original failures, separately
  accepted functional criteria and fixture teardown. The completed functional
  checks, required assessments and verified record corrections support delegated
  T4 member acceptance. Original failed aggregates remain unchanged.

Exit criteria:

- The local-browser functional check passes.
- The real-binary recovery test passes.

### M3: Packaging and isolated deployment/use

Master directs independent Gul work to continue while Dolgorae resolves its
reported failure. The sequencing exception allowed E16-T5 to implement M3.1
and offline M3.2 while E16-T4's external qualification was Blocked. The corrected
H3 is now selected, and T4 is Completed with its accepted functional evidence.
T5 is Completed with packaging and the bounded recovery rehearsal verified.
The implementation memo records the v12 online restore and actual v13 native
upgrade/offline restore composition, the retained aggregate failure and its
applicability limits. CO accepted the exact T5 member composition under Master's
delegation after TE, two independent TOs and EE assessments. T6 also completed
the same-instance native/browser rehearsal under delegated member acceptance;
T7..T16 are Completed (including T16 remediation `fcf6e5f`, Profile 2 audit fixes, and Phase 4 H4 qualification); E16 is Completed and closes to Phase 5 (Dolgorae EPIC-022). Original failed attempts and all qualification limits remain.

- [x] M3.1 Add `scripts/package-app.sh` and `make app`. The local app bundle,
  release-tag selection and source/file manifest are verified; installation and
  provider-pair qualification remain separate.
- [x] M3.2 Rehearse migration and Gul-owned recovery early with the exact
  compatible isolated candidate pair/contract (Section 7); verify intended
  versions/hashes against the complete Phase 3 candidate. E16-T16 repeats
  qualification on the final Gul artifact paired with that provider candidate.
- [x] M3.3 Deploy only the isolated test-mode instance. Preserve production
  processes/data/carriers and retain the rehearsal for subsequent Tasks.
- [x] M3.4 Check this machine's actual browser against that instance with
  existing-session reads, new modern creation/lookup and smoke scenarios, under
  Master's 2026-11-11 directive. Physical iPhone use remains a separate operation.

Exit criteria:

- Packaging and isolated rehearsal/use pass; Gul-owned restore stays available.
- Final TASK-087/provider/Gul packaging changes invalidate affected evidence;
  repeat on the final pair at E16-T16/Gates C/D as needed.
- Production cutover is outside E16-T6 and requires E16-T16, Epic closeout, Gate D
  and separate approval. It cannot be a prerequisite of feature development.

### M4: Activity and changes

- [x] M4.1 Activity group cards: commands with exit status, changed files,
  usage and errors, collapsed when the turn ends.
- [x] M4.2 Changes tab: changed files with +/−, a unified diff with word
  highlights, and side by side at 1024 px and wider.
- [x] M4.3 Files browser: `.git` hidden, one status badge, and highlighted,
  Markdown and image previews.
- [x] M4.4 Individual/group/merged Specialist result reader with complete
  length/SHA-256, media type/availability, source identities, conflicts,
  coverage and failed/expired/unknown-source gaps. Gul displays provider results;
  deterministic merge/synthesis remains a provider/Primary operation.
- [x] M4.5 Attachments: `StageAttachment` and `DiscardAttachment`,
  client-side resize, paste and camera.

E16-T8 completes the source/fixture member scope: full-byte and source checks,
known-reference group/merged reads, Korean outcome/coverage labels, draft CAS
and immutable unresolved attachments. This Mac's browser verifies resize,
paste/capture input, discard, uncertain-attachment Submit fencing and the
8-image boundary. The implementation memo records original assessments, the
serial-gate basis and verified local corrections. These checks do not establish
fresh H3-native result display or physical-camera use; final-pair qualification
remains with T14/T16 under the current development directive.

Exit criteria:

- S3 and S6 pass.
- A command's start and finish are visible within 2 s of public availability,
  using Section 5.1's measurement window. Foreground answers and approvals keep
  their separate 1 s bound; provider execution duration is not display latency.
- No `.dolgorae/**` path or reasoning text is shown.

### M5: Settings, workspaces and first run

T9 completes M5.1/M5.3/M5.5 and the Settings portion of M5.2 at source/fixture
member scope under delegated acceptance. The implementation memo records
configuration, native authority, modern setup, recovery and browser evidence,
including original rework/failures, finite corrections and current applicability.
M5.2 remains open for its T10 session actions. The actual final-pair S1 repetition
belongs to T16. T10 completes M5.4/M5.6 and the Gul-local UpdateSession and
guarded writer-release portions of M5.2 at source/fixture member scope under
delegated acceptance. Its original rework, finite corrections, current check
applicability and independent confirmations remain in the implementation memo.
Native adoption preserves original uncertainty and requires a durable full
dependent refresh.
Production v2 still requires a matching released identity. A different v2 image
fails the unchanged historical executable hash first; missing identity is also
refused at capability admission. Positive policy inputs are fixtures.

- [x] M5.1 Add `internal/config` (`config.json`). Import the current flags.
  Workspace roots and the Dolgorae path stay desktop-only.
- [x] M5.2 Settings: defaults, workspaces (browse allowed roots, native picker
  on the Mac, rename, hide, remove), health in plain Korean, and sign out.
  Session management covers Gul-local renaming (`UpdateSession`) and guarded
  writer release (`ReleaseWriter`); creation choice and observed access remain distinct.
- [x] M5.3 First-run wizard on the Mac:
  - password;
  - Dolgorae path detection;
  - folder pick;
  - compatible cached default Profile and modern Markdown Role/policy host setup;
  - phone connection guidance with the tailnet address and a QR code.
- [x] M5.4 Implement the approved exact production version/contract admission,
  strict-hash mode and instance-scoped required-subset negotiation. Candidate
  admission remains isolated in the E16-T3 harness.
- [x] M5.5 E2E for S1 and for adding a workspace from the phone in 4 taps.
- [x] M5.6 Controller adoption on the Mac (REQ-CTRL-009): host-controlled
  selection, local validation, a side-effect-free `VerifyController`, then
  binding.

Exit criteria:

- S1 passes.
- Original-key creation recovery admits one creation, even if lookup or checked
  same-key RPC replay is needed after a lost acknowledgement.
- Carrier files are mode 0600 and their directories 0700.

### M6: PWA and push

T11 completes M6 at source/fixture member scope under delegated acceptance.
C0's canonical serial and full UI gates passed. Original independent rework
remains retained; C1 corrects supported-kind qualification, UI recovery, input
preservation and missing negative evidence. The original Task Evaluator and both
independent Task Operators confirmed the finite changes; the same technical main
and four original child contexts completed their correction reports. Current
affected checks, final narrow/wide recovery, local copy/assertion corrections and
record checks pass. The browser campaign uses
the actual Go host, checked bundle and service worker, with explicit substitutes
for browser notification/subscription/badge APIs, trusted window creation/focus
and vendor transport. Narrow/wide checks cover S4 navigation and explicit approval, viewed
suppression, 410 recovery, permission/onboarding guidance and offline reconnect
without automatic Submit. Real OS/vendor delivery and physical installation
remain unverified. Master's current development directive suspends the timing
and physical-device exit gates below; their original targets remain recorded.
The installation-plus-permission three-tap criterion is unverified: the current
browser flow uses separate permission and subscription gestures and makes no
three-tap installation claim. Actual installed-app qualification remains separate.

- [x] M6.1 Push backend:
  - VAPID keys;
  - RFC 8291/8292 encryption;
  - allowlisted endpoints;
  - TASK-079-qualified interaction-open/completion triggers, suppressed while
    the session is being viewed; protected answers never enter replay/history/push;
  - pruning on 410.
- [x] M6.2 Service worker `push` and `notificationclick` handlers and the
  offline page. The manifest gets `lang: "ko"`, an `id`, a new-session
  shortcut, and 180 px and maskable icons.
- [x] M6.3 iOS onboarding implementation at source/fixture scope: Add to Home Screen guidance, the permission request
  from the tap handler, a test push, and the badge.
- [x] M6.4 A narrow/wide polish pass in this machine's actual browser under
  Master's current development directive. Physical-device use remains unverified.

Exit criteria:

- S4 passes, including push.
- Installation plus permission takes 3 taps.
- A test push arrives within 5 s.
- The payload canary passes.
- Toggling airplane mode shows a banner within 3 s and reconnects within 5 s,
  with no duplicate send.

### M7: Operations, cleanup and final qualification

- [x] M7.1 Log rotation and a redacted diagnostics copy. Certificate rotation
  keeps sessions alive.
- [x] M7.2 Serve readiness on Master's node, coexisting with another project's
  Funnel. The misroute and socket-target fixtures still block.
- [x] M7.3 Assign and rehearse the final destructive migration after all
  feature-owned additive migrations. Preserve migration 13 and every applied
  migration's statements/digests. Verify isolated upgrades from v12 and v13,
  backups, accepted identities, unresolved attempts and carrier invariants.
  Preserve supported accepted provider-v1 records/compatibility. Delete
  `gul.v1` and the replaced packages, and replace
  `scripts/test-foundation-boundaries.mjs` with `internal/archtest`.
E16-T12 member acceptance covers M7.1..M7.3 at the approved source/fixture scope.
Master-node Serve changes and external readiness remain unexecuted; the checked
readiness refusals preserve that boundary under the current directive.
Operations use the existing protected logger,
bounded v2 diagnostic view/copy, cached Serve facts and startup leaf renewal.
Migration 20 removes the eleven retired global tables after immutable migrations
1..19. The browser-v1 contract and fifteen replaced service packages are removed;
accepted legacy data retains v2 reads/result/recovery/close with no modern write
authority. The C3 serial gate passed; later corrections have focused checks and
record-integrity verification. The v2 and Push UI campaigns passed after correction;
other unchanged UI campaigns retain their original applicability. Original failures
and the distinction from a fresh complete final gate remain recorded. The original
TE, two independent TOs and EE assessments, finite original-owner corrections,
complete selected technical reports and current checks compose CO's delegated
member acceptance. That T12 acceptance did not settle T13..T16 or whole-Epic acceptance.

- [x] M7.4 Prepare the consolidated documentation and tooling (E16-T13;
  Section 5.4). Keep the current lifecycle authorities and this dossier through
  final audit/closeout, then promote the prepared set and retained records.

T13 prepared docs/prepared-v2 with all 49 invariant, 57 ADR and
53 feedback dispositions. It changes no current authority or active AGENTS.
The functional check/unit/e2e facade retains existing safety checks and uses the
five existing browser campaigns once; aliases add no duplicate execution.
Bounded file/diff, session-isolation, DOM IME and local accessibility cases extend
the checked-v2 fixture. Registration remains separate from behavioral proof.
CO accepts the source/fixture member composition after original first assessments,
same-owner finite confirmations, fresh affected Push and the selected technical
review's bounded corrections. The separate load preload is source-checked only;
no suspended campaign is claimed. Original failures and negative verdicts remain.
T14..T16, final audit, Master acceptance and authority promotion remain separate.
- [x] M7.5 Run the final checks:
  - the full flow with the real Dolgorae on the iPhone, the iPad and the
    desktop;
  - injected-time boundary regressions and a 30-minute actual-runtime,
    three-client functional campaign with transport disconnection, owned gateway
    termination and restart/recovery, as approved on 2026-11-17; record logical
    and real elapsed time separately, with no actual 24-hour or OS-sleep claim;
  - a separately authorized bounded real-account flow on the exact final
    artifacts/contract: create, actual work with an approval, result display,
    follow-up instruction and normal closure; retain evidence for subsequent
    TASK-088 verification and TASK-089 handoff;
  - final-pair v12/v13 upgrade and Gul-owned rollback drills against the fixed
    Phase 3 provider candidate;
  - a canary scan;
  - an `lsof` check that Gul listens only on loopback;
  - Gul complete gates/final QA and completed campaign, using
    final artifact/contract/runtime/harness provenance for TASK-089/Gate D.
    TASK-088/089 completion and Gates C/D are not prerequisites for E16-T16
    qualification or product Epic closeout.

  Current M7.5 status: Completed on 2026-11-23 under Master's 2026-11-11 and
  2026-11-17 amendments, requalified on 2026-11-23 for effort-override H3
  (`8fb6a357...` / `b9d1750e...`, preserved historically) and on 2026-11-25 for
  intermediate EPIC-024 H3 (`819dd50c...` / `bfac15c3...`, preserved
  historically), and finally requalified on 2026-11-26 for final Dolgorae
  `EPIC-024` / `TASK-098` H3 (`3d3355e8...`, commit `4d69005f...`, archive
  `025e4756...`) and Codex `0.172.0` (`>=0.172.0` creation floor). Serial `make
  test` (exit 0 under `umask 0022`), immutable H4 packaging (`Gul.app`
  `9175b40a...` and `Gul Candidate.app` `03d62d5d...`, committed pin
  `3e8b7ef3...`, 8-member archive `f9cfa01a...`, zero rebuilds), both-channel
  loopback HTTPS smoke, accountless native `release-lifecycle` and
  `release-history` (250 turns, both `native_pass: true`), U1/U2 in-place
  upgrade checks (`8fb6a357...` → `3d3355e8...`, 0 post-migration turns), U3
  unclassified `config.toml` digest-only isolation (`0` raw leaks), and
  Master-authorized bounded isolated real-account interactive approval
  verification (`effort="low"` overriding `config.toml` default `high`, 1
  `CAN_EDIT` Session, 2 Turns, UI `ACCEPT_ONCE` HTTP 200 at revision 19, 5 B
  file `f2c82dec...`, `Gul Candidate.app` restart/reconnect, follow-up, normal
  UI Close, `writer=none`, 40-record `audit.jsonl` `bf1b5cb5...`, 0 remaining
  processes) passed against unchanged H3 (`3d3355e8...`) and Codex `0.172.0`.
  Inherited `8904e66c` 30-min 3-client soak and v12/v13 restore evidence and
  suspended physical-device/performance boundaries remain explicitly
  distinguished in the promoted H4 evidence package (`9175b40a.../manifest.json`,
  `sha256:a3e96ad7...`). E16 remains closed to Dolgorae `EPIC-024` Gate C/D.

Exit criteria:

- The median approval round trip is 3 s.
- Restorable connection/projection outages recover within 60 s. A durable
  provider blocker remains explicit with its named action; Gul cannot invent readiness.
- No duplicates and no 429.
- No canary appears outside its allowed storage class.
- The new active document set totals at most 1.3k lines after final authority
  promotion; retained archives and the temporary parallel set are excluded.

## 7. Live installation: migration and rollback

### Backup (M0.3)

`scripts/backup-gul.sh` runs with `umask 077` and writes to
`~/Backups/gul/<timestamp>/`. It captures:

- Gul's database, taken with native `sqlite3 ".backup"` from a private raw
  copy of the DB and WAL. SQLite opens only that copy, so it cannot create
  sidecars in the live source. It never goes through Gul's `Open`, which
  rewrites attempt states. All paired sources must remain idle throughout
  copying; any detected content or identity change rejects the package.
- The rest of the data directory, without `core.json` and `core.lock`.
- Gul's carrier directory, `~/.dolgorae/controller-carriers/gul/`.
- A carrier manifest listing each carrier's ID, SHA-256, mode and owner.
- Each workspace's `.dolgorae/`.
- A copy of all `~/.dolgorae` data, kept for disaster recovery only. SQLite
  files are consolidated logical snapshots; sockets and their SQLite sidecars
  are omitted, as in the Gul data snapshot.
- A SHA-256 manifest of the backup.

### Carrier rule

The new app never rewrites, moves or deletes a carrier that existed before the
cutover. It only creates carriers for new sessions. The current store already
creates carriers exclusively (`O_CREAT|O_EXCL` in
`internal/controller/store.go`), and its removal helper has no production
caller. The rebuild keeps both properties and tests them.

### Development

- Development builds refuse the production directory.
- The real gateway is limited to one per HOME
  (`~/.dolgorae/rpc/gateway.lock`), so real-provider runs need one of:
  - an isolated HOME;
  - an approved window in which the legacy app is stopped.

### Schema

- Every migration first takes an automatic no-overwrite `VACUUM INTO` backup.
- Migration 13 (M1.7) is already implemented. Applied migration statements and
  digests are append-only: `internal/storage/sqlite.go` checks prior digests and
  actual schema. Never change migration 13 to add revisions, immutable material
  or other new fields. E15-T21/E16-T1 and later feature owners append additive migrations
  with upgrade checks for their persisted changes.
- E16-T12/M7.3 assigns the final destructive migration's version after those
  additions; version 14 is not reserved for cleanup. Rehearse replaced-table
  removal on isolated data before production cutover. Preserve backups, accepted
  identities, unresolved attempts, supported provider-v1 data and carriers.
- A legacy binary refuses a newer database, so a rollback restores the backup.
- Gul refuses a fresh database while carrier directories exist.
- Golden upgrade tests cover both legacy v12 and already-created v13 data,
  including stored migration digests and actual schemas. Every later upgrade
  and restore must retain the required identities and unresolved intent.

### Rehearsal (M3.2)

A provider-disabled Gul data copy proves migration/login/read preservation only.
The native rehearsal uses the exact isolated candidate pair and agreed contract
with the pinned Codex app-server backed by scripted loopback Responses.

1. Preserve accepted legacy records and carrier manifests in a mixed workspace.
   Do not rewrite frozen v1 identities. Verify the checked old/new listing,
   controller and writer-holder behavior.
2. Upgrade isolated v12 and v13 Gul copies and create modern sessions. Drop creation/submit
   acknowledgements, retain key/configuration/attachments and recover by stored
   lookup before permitted replay. Exercise path loss/conflict, definitive
   refusal, close/restart and typed recovery without duplicate work. Submit A,
   save B, then discover A's acceptance after restart/lookup; retain B and shared
   attachment references. Preserve every previously applied migration digest.
3. Restore only Gul-owned data from backup in scratch, initially with provider
   disabled. Verify original session IDs and carrier digests/owner/permissions.
   Online recovery must pass the package's compatibility matrix for the retained
   provider state; do not assume v0.1.3 reads successor state or downgrade provider.

E16-T5 runs the early rehearsal against the complete Phase 3 provider candidate.
E16-T16 requalifies it on the exact final Gul artifacts paired with that provider,
retaining evidence for later TASK-088 verification and TASK-089. Neither provider
Task nor Gate C/D is a completion prerequisite. An earlier candidate pass cannot
cover a different checksum.

### Production cutover (release handoff after Gate D, with approval)

E16-T6 does not own production cutover. The release owner performs it only after
E16-T16, E16 audit/Master acceptance/closeout and joint Gate D, using the verified
compatible provider/Gul pair and their separate publication/install authorities.

1. Confirm supported idle/recovery state, compatible retained records and exact
   final artifact/contract identities; record the protected carrier manifest.
2. With approval, stop only the owned legacy app/gateway and take a fresh paired
   backup before modifying production data or installing tested artifacts.
3. Install the approved exact pair and migrate Gul data through the rehearsed
   path. Provider upgrade/recovery follows its owner; Gul never restores its state.
4. Preserve legacy unresolved attempts for supported lookup or explicitly
   non-authoritative review. A conversation inspection cannot authorize a
   new-key retry of an uncertain operation.
5. Perform approved login/existing-session/new-modern-session smoke and iPhone
   use. Retain backup and tested Gul recovery, with typed blockers visible.

### Gul-owned recovery

1. Record unresolved/accepted operations and modern Run IDs before changing
   installation. Close only when supported recovery/consent permits it.
2. Stop only the owned Gul/gateway under approval; compare preserved carrier
   digests/owner/permissions. If they differ unexpectedly, stop and report.
3. Restore Gul-owned data from the paired backup and remove stale Gul WAL/SHM.
   Leave provider state and new carriers in place; preserve their identifiers
   for supported provider recovery.
4. Verify restored data with provider disabled first. Online reuse requires an
   explicitly qualified compatible adapter/provider pair. The legacy Gul bundle
   may inspect backed-up data offline; no provider downgrade or old-binary
   successor-state readability is promised.

Keep the legacy app/tag until 14 days after the M7 soak and until the separately
approved recovery/installation handoff no longer needs them.

## 8. Verification

Until M7, `make test` keeps its current form and `make test-ui` runs the
scenario suite. M7 consolidates the checks into the targets below.

- `make check`
  - toolchain;
  - gofmt and vet;
  - tsc;
  - contract, api and frontend drift;
  - `go mod tidy -diff`;
  - `git diff --check`;
  - the scenario-ID map.
- `make test-unit` runs `go test -race` on both modules and `bun test`.
  - Backend tests:
    - checked per-method error/effect tables for first attempts, replay-after-
      unknown and RecoveryNeeded, including internal/missing/unknown details;
    - checked v2 event/decision decoding, unsupported variants and old history;
    - session isolation;
    - a restart that does not flip attempts;
    - advisory filtered heartbeat heads without reconnect/cursor advance,
      real gaps/slow-consumer ends/resume and deadline/unknown handling;
    - immutable creation/submit faults before/after acceptance, lookup and
      exact-key refusal retry/replay without duplicate dispatch;
    - later identical text, payload conflicts and user annotations never
      resolving an earlier unknown attempt;
    - the five draft-version regressions in Section 5.1: delayed acceptance,
      restart, two-client CAS conflict, operation lookup and shared attachments;
    - mode-derived intent;
    - retained close/interrupt/recovery variants and non-progress attention;
    - independent snapshot/card/aggregate commits, per-page history progress,
      refresh masks, latest/forward byte bounds and large-result provenance/gaps;
    - storage-class canaries: content only in the Section 5.1 allowed content
      stores, with prompt-free attempt metadata; protected-answer and credential
      canaries nowhere in SQLite, logs, browser storage or push payloads;
    - the carrier rule: pre-cutover carriers unchanged after every flow;
    - per-method call counters, with zero calls for closed sessions;
    - v12/v13 migration golden tests, immutable prior digests, backups and restore;
    - direct subject-scoped Get, query-bounded previews and repeated actor reads
      with ten active sessions and accumulated closed historical sessions;
    - foreground reclamation with six background watches, three-client focus
      changes and bounded background observation under sustained foreground use;
    - stream resume and revocation;
    - the RFC 8291 vector;
    - redaction, orphan handling and the Funnel deny.
  - Frontend tests:
    - reducers and the paging merge;
    - shell quoting and the diff parser;
    - a Markdown XSS corpus;
    - catalog completeness;
    - the send-enable matrix.
- `make test-e2e` runs Playwright against the `test/acceptance` fixture
  host.
  - Viewports: WebKit at 390×844 and 820×1180, Chromium at 1440×900.
  - Coverage: scenarios S2..S10, IME and axe.
  - Common assertions:
    - no CSP violations;
    - no external requests;
    - empty web storage and CacheStorage;
    - no absolute paths or raw enums in the DOM;
    - no horizontal overflow;
    - the composer is visible in the first viewport;
    - touch targets of at least 44 px;
    - inputs of at least 16 px.
- E16-T3 implements opt-in `make test-live`, outside normal `make test`, as the
  actual-Gul/Dolgorae native harness with the pinned Codex app-server backed by
  scripted loopback Responses. Isolate HOME, CODEX_HOME, workspace and Gul data;
  bind exact artifacts/contract/harness/runtime inputs and public-interface outputs.
  Account-backed runs retain separate approval and credentials.
- The cutover and rollback rehearsal (M3.2) runs under an isolated HOME with
  the real Dolgorae binary before the live cutover.
- Approved device checks at M2, isolated M3, M6 and M7; M7 also retains iPad,
  Wails/headless and 24-hour three-client sleep/wake/gateway-kill obligations.
- Independent Review at the M1, M3, M6 and M7 exits, and for diffs touching
  auth, controller, files, gateway, host, deployment or push.

### 8.1 Gates and sequential candidate verification

| Gate | Required evidence and owner |
| --- | --- |
| A | Phase 1 TASK-067/068 completes qualified checked shapes; Phase 2 E15 closes with exact pin, corrections, fixtures and scenario ownership; Phase 3 TASK-069 accepts the completed acknowledgement before provider implementation. E15 never waits for A. |
| B | E16-T3 early actual-Gul create/send/approve/close smoke against the complete Phase 3 candidate: first WRITE, typed decisions, definitive refusal/original-key lookup/retry, consented close, gateway restart and event reconnect with pinned actual Codex app-server/scripted loopback Responses. No repository switch or final-release claim. |
| C | Phase 4 E16-T16 completes the full Gul-owned campaign and E16 closes; Phase 5 TASK-088 independently verifies the exact completed pair and inspectable evidence. C remains pending through E16 closeout and cannot block it. |
| D | TASK-089 and separate release owners bind retained tested artifacts, exact revisions/checksums/contract/runtime/harness, both final QA and Dolgorae core/provider, release-scoped Aquarium/Podway, pair/account/device/soak results. Unresolved release gates block publication, not the completed Gul campaign. |

For the fixed TASK-094 candidate, CO separates Gate B's refusal and permitted
replay cases. A competing StartRun proves typed definitive refusal with no
original-key retry; it is never reclassified. A separate Submit uses a macOS
native_gate_b test build to induce one pre-forward transport loss. Actual H3
must then prove complete original-key absence before Gul explicitly replays the
same immutable operation and observes one native Turn/WRITE. The normal and
release images contain no fault. This composition preserves the provider-aware
replay rule and the fixture's refusal/replay cases; it proves neither a lost
accepted acknowledgement nor a native retryable provider refusal. Native23
completed this composed campaign and native24 requalified the persistence
correction, including logical/physical cleanup, on 2026-11-09. Section 0.3 and
the implementation memo record the accepted T3 scope and later qualification
obligations.

Section 0.2 defines the exact Phase 2/4 packages. E15 nominates the adopted pin,
consumer ownership and harness interface requirements; TASK-069 freezes agreement
in Phase 3. E16-T3 implements the opt-in `make test-live` command/environment,
isolated HOME/CODEX_HOME/workspace/data, artifact inputs, scenario selection and
output schema against that agreement. Completed T3 adds the separate
Makefile target and read-only preflight/native execution path. The approved
private-state native23/native24 campaigns completed the early Gate B slice; it is not final
runtime/account/device qualification. Normal `make test` stays deterministic with offline v2 fixtures; candidate
checks use isolated roots and separate native/account/device authorization.
Scripted Responses do not make the actual Codex app-server a fake app-server.

E16-T16 runs separately authorized bounded real-account acceptance on the exact
final pair: create, actual work with approval, result display, follow-up and
normal closure. Record approval, artifact/contract/runtime identities and redacted
outcomes separately from deterministic faults/24 h soak and device usability.
No paid-model 24 h run is required. TASK-088 subsequently checks this evidence
and provider observations; TASK-089 consumes the verified output. Neither requires
an active Gul Task during Phase 5.

Timing origin/clock correlation, watch cancellation/resume and limits must be
specified by the qualified Phase 1 package, acknowledged at Phase 2 and agreed by
TASK-069 in Phase 3; TASK-075/079 supplies runtime qualification before Phase 4.
Draft revisions, queries and additive Gul migrations add no provider wire fields.
Missing qualified contracts/candidates block their respective entry gates; the
provider owner must adopt the corresponding TASK-069 membership and sequential
verification amendment. Do not fabricate its completion from this Gul plan.

Both owners retain publication/install authority. A changed source/config/contract/
artifact invalidates affected evidence; assess impact and explicitly amend the
corrective sequence before requalification. Normal Phase 5 reuses the tested
Gul bytes and does not reopen its historical final Task. Partial publication
follows owner recovery without silently substituting a candidate.

| Joint case | Acceptance | Initial consumer/provider owners |
| --- | --- | --- |
| Fresh setup/create; mixed workspace | Modern Role/policy/Profile, stable mode versus requested/effective access, original-key creation recovery; readable legacy records and modern writer holder | E16-T1/E16-T9/E16-T10; TASK-067/068/070/076/078 |
| Submit/refusal/unknown; attachments | First WRITE, accepted receipt/exact replay, complete original history; original-key refusal retry once across restart, lookup/named recovery without new-key duplicates; revision/CAS conflicts, submit A/save B/late lookup acceptance across restart and shared-attachment preservation; stable unresolved bytes/path and changed-payload conflict | E16-T1/E16-T3/E16-T8/E16-T14; TASK-068/070 |
| Interactions | Command/file, permission/MCP, protected input, old unsupported history and ownerless delegated termination; current generation/decision and absent protected payloads | E16-T2/E16-T11/E16-T15; TASK-079 |
| Close/restart/build replacement | Idle thread-bearing and active consented close, killed worker/orphaned admission, gateway replacement resumes one operation; busy build blocker, safe idle handoff and retained receipts/results | E16-T2/E16-T4/E16-T14; TASK-070/071 |
| Timeline | 500 items/30+ turns, latest/forward opaque paging, large content/artifacts, checked byte limits and partial history degradation with page progress | E15-T21/E16-T4/E16-T14; TASK-068/075 |
| Streams/performance | Section 5.1's ten-minute saturated-pool foreground handoffs, three-client focus, answer/approval <=1 s and command <=2 s, fair background observation and six-stream cap; filtered head/end/resume; warm GetRun/Profile p95 <=50 ms, aggregate <=100 ms, completion wake <=1 s; direct actor queries and query-bounded previews measured with ten active plus accumulated closed sessions, declared hardware/runtime/dataset/counters | E15-T21/E16-T3/E16-T4/E16-T14/E16-T16; TASK-067/069/075/079 |
| Specialists/findings/results | Provider queue/reuse/activation, internal lateral/wait safety and redelivery; complete individual/group/merge/synthesis identities, conflicts/coverage/gaps and verified chunks through actual Gul reads | E16-T8/E16-T14/E16-T16; TASK-076/077/080..087 |
| Admission/privacy/devices | Exact candidate version/contract/capability admission; no credential/protected/raw-private payload leakage; Gul gates/final QA and device/24-hour soak obligations; later provider/release gates remain separate | E16-T10/E16-T15/E16-T16 execute; TASK-088/089 subsequently verify/consume |
| Final real-account use | Separately authorized exact-final-pair creation, bounded actual work and approval, result, follow-up and normal closure; account, deterministic fault/soak and device evidence remain separate | E16-T16 executes; TASK-088 independently verifies in Phase 5; TASK-089 consumes |

E16-T14 owns fault/integration, E16-T15 owns security/privacy and E16-T16 owns the
final Gul campaign/device/soak evidence across every applicable case. Phase 5
independently verifies the completed output; shared release readiness remains pending.
Specialist execution, merge and synthesis are provider/Primary responsibilities;
Gul reads supported result listings/chunks and presents accepted facts. Aquarium
Primary/Judge retains semantic acceptance; Podway retains structural receipts.
A group is not automatically a Podway Action and this work adds no Podway UI.

## 9. Risks and deferrals

| Risk | Mitigation |
| --- | --- |
| Contract not published or drift after agreement | TASK-068 checked package and TASK-069 exact acknowledgement; republish/re-agree changed semantics, fields, effects or limits |
| Safe activity not produced/qualified | TASK-079 and E16-T7 producer/consumer canaries; explicit source availability and no raw argv |
| Unknown effect confused with definitive refusal | Per-method/attempt error/effect table, original-key lookup and typed recovery; retain uncertain intent |
| Changed model/effort/payload or Controller on replay | Capture immutable requested/resolved identity; conflict cannot retire the earlier unknown operation |
| Staged image path loss or TTL | Keep unresolved bytes/stable paths; stored lookup before file-dependent replay |
| Timeline cost/partial failure | Opaque latest/forward bounded pages, per-page commit and separate history degradation |
| Slow consumer or stream capacity | Foreground preemption/fairness, measured focus handoffs, bounded background observation and checked end/resume; cap stays six pending qualification |
| Delayed acceptance or stale draft save | CAS revision, attempt-owned immutable material, conditional current-version cleanup and shared attachment references |
| Local cost grows with closed history | Direct per-session reads, query-bounded previews and accumulated-history actor measurements |
| Close owner stopped/blocked or provider build replaced | Durable cause/named recovery, retained operation, typed busy blocker and safe quiescent handoff |
| Result source absent/incomplete/unknown | Preserve media type/availability, provenance, coverage/gaps and complete length/SHA-256 |
| Candidate checksum changed after QA | Invalidate affected evidence and test the replacement pair; no silent substitution |
| Gul recovery against successor provider state | Fresh paired backup, Gul-only restore and checked compatibility; no downgrade promise |
| iOS push prerequisites | Home Screen install, user gesture and outbound Apple access; minimal encrypted payload and viewed-session suppression |
| Safety lost during rewrite | Guard tests per retained invariant; fault/privacy/device/soak checks and Independent Review |

Deferred:

- Assistant token streaming.
- Podway UI/visualization and Gorae.
- Write continuation and Delete (REQ-DIRECT-010/017, REQ-CTRL-013).
- Atomic writer handoff, passkeys and an English locale.
- Automatic human prompt queues, including send-when-idle.
- Parallel writable agents, code merging and a Claude executor.

## 10. Progress log

| Date | Session | Completed | Verification | Next |
| --- | --- | --- | --- | --- |
| 2026-10-09 | Analysis and planning | Spec, frontend and backend audits; isolated hands-on run; backend, frontend and process designs; this dossier | Documentation only. No code, configuration or live-data changes; read-only inspection of the live installation; source-of-truth checks pass. | M0.1 |
| 2026-10-09 | Review revision | Applied the external review: same-key replay instead of text correlation; storage classes; a minimal source-of-truth bridge, with consolidation moved to M7; rollback limited to Gul-owned data with a carrier manifest; vertical-slice milestone order | Facts checked in Dolgorae `src/turn.rs`, `scripts/check-sot.mjs` and `internal/controller/store.go`; source-of-truth checks pass | M0.1 |
| 2026-10-09 | Review revision 2 | Extended the M0.1 bridge to the invariant changes and to every conflicting requirement (REQ-REC-007, 011; REQ-DATA-004; REQ-PROJ-005, 009; REQ-DIRECT-004, 006, 011; REQ-WRITER-001, 002, 008; REQ-RUNTIME-018; REQ-API-009..011; REQ-QA-003, 006; pending REQ-RUNTIME-003, 008 and REQ-CONSUMER-003). Moved Close, S7 and S9 into M1; scheduled Controller adoption (M5.6); fixed the deletion timing, migration and draft-retention contradictions; aligned idle polling with REQ-PROJ-013 | Active requirements swept from `required-specs.md`; the schema refusal checked in `internal/storage/sqlite.go`; source-of-truth checks pass | M0.1 |
| 2026-10-09 | E15 registration (M0.1) | Registered E15-T1..T20 and their permanent IDs; retired E9 and moved its qualification owners to T18/T19/T20; added ADR-0055 and the five-document bridge; mapped M0..M7 and S1..S10; retained workflow authorities through final audit/closeout | SOT structure and immutable identity checks pass; validator Git/first-adoption/source-export fixtures and 48 negative cases pass. Registration only; no product or live-data changes. | E15-T1 |
| 2026-10-09 | E15-T1 preparation (M0.2..M0.4) | Started approved Epic execution; added paired backup, private carrier/file manifests and Gul-only scratch restoration; recorded delegated Task/correction commits and the final transition exception | Ten isolated behavioral checks and serial `make test` pass. Live preservation, first backup, original-session restore drill and Mulgae review remain pending; no completion commit. | E15-T1 remains In Progress |
| 2026-10-09 | E15-T1 preservation and drill (M0.2..M0.4) | Master separately approved the live operations; preserved the exact legacy bundle and tagged the source baseline; took a paired backup and restored only Gul data into scratch with provider disabled | Eleven isolated checks pass. Native legacy screenshot and accessibility tree show both original sessions. Four carrier records match; all original source signatures remain unchanged. Legacy source build passes. Review and completion commit remain pending. | E15-T1 In Review |
| 2026-10-09 | E15-T1 completion (M0.2..M0.4) | Corrected backup failure paths and synchronized the approved review-route amendment; accepted the exact Task candidate under the Epic delegation | 27 isolated behavioral checks and mandatory serial `make test` pass. Three-reviewer remediation confirmation resolves the frozen findings; all scoped criteria met. Current-helper data restoration preserves both original IDs and schema 12; preceding native presentation proof is retained for the unchanged successful copy path. No real provider Turn or cutover qualification. | E15-T1 Completed; next E15-T2 |
| 2026-10-09 | E15-T2 implementation (M0.5) | Added compile-time release selection, non-release data/port guards and private bounded event logging with linewise provider-stderr redaction | Focused race checks cover guard refusal before a fixture production owner is touched, private modes, process stderr, concurrency, five-file rotation, failure cleanup and lock release. Full serial gate and Independent Review remain pending. No actual provider or installation operation. | E15-T2 In Progress |
| 2026-10-09 | E15-T2 verification (M0.5) | Added release-selection coverage to the mandatory serial facade with a deletion-mutation guard; synchronized current behavior and operations | Focused race checks and full `make test` pass, including both build selections. The fixture production owner remains running through rejected commands; stderr canaries and rotation/cleanup checks pass. Actual-provider logging and deployment qualification remain later Tasks. | E15-T2 In Review; Independent Review and commit pending |
| 2026-10-09 | E15-T2 review corrections (M0.5) | Restored build-selected plist rendering with a separate development agent label; record startup failure even when cleanup fails while retaining unsettled ownership | Both regression fixtures fail on the preceding implementation and pass after correction. Focused race checks and both command selections pass. The first refreshed full gate hit an existing offline-host login timeout; two isolated repeats and the complete serial rerun pass, with the earlier failure retained and its cause unestablished. No actual provider, installation or Serve operation. | E15-T2 In Review; second Independent Review and commit pending |
| 2026-10-09 | E15-T2 completion (M0.5) | Accepted the exact corrected Task candidate and lifecycle records under the Epic delegation | Both regressions and focused race checks pass; mandatory serial gate passes for development and release selections. Three fresh static reviewers confirm all four criteria and no findings; matching endpoint target checks preserve the static-review limit. The earlier offline-host timeout remains recorded with cause unestablished. Actual-provider/device/deployment qualification remains later work. | E15-T2 Completed; next E15-T3 |
| 2026-10-09 | E15-T3 activation (M1.1) | Selected the next dependency-ready Task after verified T2 completion and session handoff | Approved scope covers fixture-qualified initial retry/cooldown, assembly after handshake recovery, bounded probes and per-session limits, missing roots and orphan safety. Implementation and required verification remain pending; no real gateway window is approved. | E15-T3 In Progress |

| 2026-10-09 | E15-T3 review readiness (M1.1) | Completed the reliability implementation against the approved detailed budgets and ownership boundary | Focused race checks cover gateway, host, composition, workspace, auth budgets and native orphan fixtures; domain acceptance requests are paced within mutation limits. The required serial gate passes with child exit 0 and degraded extraction. Three fresh static reviewers are pending; no live gateway or orphan-repair operation is approved. | E15-T3 In Review |

| 2026-10-09 | E15-T3 completion (M1.1) | Accepted the exact corrected Task candidate and lifecycle records under the Epic delegation | Concurrent-login, early owned-child exit and actual Gateway.Stop recovery regressions pass red-to-green; focused race suites and the mandatory serial gate pass, with degraded extraction. Three fresh static reviewers confirm all five criteria, all prior corrections and no findings. Matching endpoints preserve the static-review limit. No real gateway, live orphan repair or device qualification is claimed. | E15-T3 Completed; next E15-T4 |

| 2026-10-09 | E15-T4 candidate (M1.2/M1.7; reads of M1.4/M1.5) | Added isolated actors, typed reads/events, additive backup-backed schema 13 and the Korean read UI | Focused race checks, synthetic v12 migration/old-reader refusal, isolated TLS proxy and offline phone/desktop browser checks pass. The refreshed mandatory serial gate passes with child exit 0 and degraded extraction. Live installation, actual provider and devices remain unqualified. | E15-T4 In Review; Independent Review and delegated acceptance pending |
| 2026-10-09 | E15-T4 first review corrections | Corrected nine independently reviewed defects and the directly reproduced v2 host-dispatch defect; retained the original review and execution failures | Host and first-Receive gRPC regressions, idle stream release, polling deadlines, large-event commits, sole background ownership and explicit expired closed-content reads pass. Phone/desktop browser fixtures preserve history and its visible anchor through concurrent page reads and stream updates. The corrected mandatory serial gate passes with child exit 0 and degraded extraction. No live qualification is claimed. | E15-T4 In Review; second whole-unit Independent Review pending |
| 2026-10-09 | E15-T4 second review corrections | Connected retained v1 readiness and transactional events, applied polling deadlines to resync failures, and distinguished original source failures from caller bounds | Three static reports established three current defects. Composed v1 startup/new-binding/recovery, closed zero-background-read, delayed-error polling and authenticated original error regressions pass. The refreshed mandatory serial gate passes with child exit 0 and degraded extraction; the earlier compile failure is retained. | E15-T4 In Review; third whole-unit Independent Review pending |
| 2026-10-09 | E15-T4 third review and frozen correction | Confirmed preceding fixes and connected retained v1 watched/accepted operations to sole-engine eligibility and wake | One static report established the idle-to-active observation gap; two clean reports do not erase it. The correction is limited to that finding, affected C2/C4/C6 and direct lifecycle/auth regressions. No v2 mutation or legacy background observer is added. | E15-T4 In Review; restricted fourth confirmation pending |

| 2026-10-09 | E15-T4 restricted confirmation correction | Master authorized one correction and fifth confirmation for the remaining v1 wake-loss boundary, then T4 commit and stop | All three static reviewers identified the same frozen-scope defect. Controlled lease removal and expiry regressions fail before correction and pass afterward; focused race checks and the refreshed mandatory serial gate pass. | E15-T4 In Review; fifth confirmation pending; T5 remains Planned |

| 2026-10-09 | E15-T4 completion | Accepted the exact corrected read-engine, additive schema 13 and minimal read-UI candidate with lifecycle records under the Epic delegation | The mandatory serial gate and focused regressions pass. Three final static reports confirm the frozen wake-loss correction and all applicable criteria, carrying unchanged criteria from the third whole-unit assessment. No findings remain. Live provider and actual devices remain unqualified. | E15-T4 Completed; execution stopped by Master; T5..T20 remain Planned |

| 2026-10-10 | Joint-release alignment adoption (documentation only) | Master approved ADR-0056, Dolgorae v0.1.4 / Gul v0.1.0 gates, modern v2 requirements and committed-T4 G4 ownership. Registered Planned T21 before T5; T7 owns the absent native harness; T10 retains isolated use while production cutover moves after T20/Epic closeout/Gate D. | SOT/identity/DAG checks, Git/first-adoption/source-export fixtures and 48 negative cases pass; whitespace and completed-history preservation checks pass. Humanizer prose validation preserves identifiers, numbers and links. No contract/generated/runtime changes or joint/native/device proof; TASK-068/069 package/agreement remain pending. T1..T4 evidence is preserved. | Active Task None; execution stopped; T21 and T5..T20 Planned |

| 2026-10-10 | Planning corrections (documentation only) | Master approved revision/CAS draft ownership and five regressions, foreground stream allocation and latency windows, corrected T9/T20 rendezvous, append-only migrations, local query checks and bounded final real-account acceptance; synchronized owners and ADR-0056. | SOT/identity/DAG checks and validator fixtures pass; completed history, Current State and registry preservation verified. Final humanizer prose pass retains facts and protected literals. No source/generated changes or account execution; provider timing/watch/evidence agreement remains pending. | Active Task None; execution stopped; T21 and T5..T20 Planned |

| 2026-10-10 | Five-phase whole-Epic split (planning only) | Master approved ADR-0057: E15 retains completed T1..T4 and T21/foundation closeout; original T5..T20 remain Historical/Retired with scope mapping, new E16-T1..T16 own unchanged product acceptance. Four handoffs replace partial acknowledgements and concurrent campaigns; Phase 2/4 packages, independent Phase 5 verification, three-consumer release gates and final-product authority transition are defined. | SOT/identity/DAG checks and validator Git/first-adoption/source-export fixtures pass with 53 negative cases. Completed/history/registry preservation and final prose checks retain prior evidence. No product/runtime/generated changes, native/account/device run, commit or release; provider membership/package/candidate handoffs remain pending. | Active Task None; execution stopped; E15-T21 and E16-T1..T16 Planned |
| 2026-10-12..17 | E15-T21 & E17-T1 completion | Adopted H1 and corrected H1 contract packages, completed foundation corrections (migration 14, six-stream allocator, direct subject-scoped reads), and delivered Phase 2 (`E15-H2`) and delta H2 (`E17-H2`) handoffs. | Contract/schema/foundation race checks, serial `make test` and Independent Reviews passed; E15 and E17 closed. | E16 entry after H3 handoff |
| 2026-11-08..12 | E16-T1..T13 completion | Implemented modern v2 create/Submit/recovery, typed interactions/Close, checked-v2 fixture and early native Gate B (`native23`/`native24`), confirmed network rules, isolated packaging/rehearsal, safe activity/files/diffs, complete results/attachments, Settings/first-run/admission/adoption/ReleaseWriter, minimal encrypted Push/PWA, operations/diagnostics/destructive migration 20/legacy retirement, and prepared v2 docs plus unified functional check facade. | Member serial `make test`, local browser campaigns, isolated native/upgrade rehearsals and Independent Reviews passed at each member's recorded scope (with Master's 2026-11-11 directive suspending performance/device checkpoints). | E16-T14 |
| 2026-11-13..16 | E16-T14 & E16-T15 completion | Qualified actual-Gul native lifecycle/faults, result reads, and staged lifecycle read-error classification (T14); added structured JSON diagnostic references (`runtime_reference`, `correlation_id`), production `conversation_retention_days` enforcement and security/privacy canaries (T15). | Focused Go race suites, native fault/result/diagnostics harnesses, canary scans and member acceptances passed at recorded scopes. | E16-T16 |
| 2026-11-17..22 | E16-T16 completion & remediation (`fcf6e5f`) | Implemented 2026-11-17 amendments: `APP_CHANNEL=candidate` (`Gul Candidate.app`), Codex `>=0.169.0` `Compatible`/`Unverified` creation policy, local no-Tailnet Mac setup completion, optional `ReconcileStartOperation` (`RECONCILE_START`), `GetCreationOptions`/`expected_profile`, schema v21 `pruned_workspace_usage`, approval-card path redaction, `GUL_UI_BROWSER_MATRIX=1`, `recovery_live.py`, injected-time tests, 30-min 3-client campaign and bounded real-account flow; remediated first whole-product audit findings in `fcf6e5f`. | Member and remediation `make test`, three-viewport browser matrix and isolated v12/v13-to-v21 restoration checks passed; original audit findings and partial-scope limits retained. | Profile 2 audit fixes and final H3/H4 validation |
| 2026-11-23 | Profile 2 audit fixes, final H4 qualification & E16 closeout | Completed Profile 2 audit fixes (`FileService.ListChangedFiles`, `SettingsDefaults.theme`, server-side Prompt History, `retained_while_unavailable`, closed-session opaque paging, 75 s `StartRun`/`CloseRun` timeouts, transient Submit lookup retry, 10-min idle polling, 30-day draft pruning, `EventProjectionVersion=1` + 64/65-method admission, approval-card sanitization, CSP-safe base64 previews, dotted-route SPA fallback, VAPID `sub`), synced `contract/current-v2/` (`acd95a6f...`) and `docs/prepared-v2/` (967 active lines <= 1,300), built immutable H4 packages (`Gul.app` `b6f459ae...`, `Gul Candidate.app` `7e7c0c8f...`), and closed E16 with promoted Phase 4 H4 evidence. | Independent review (`R-G`) PASS, serial `make test` exit 0, isolated candidate `lsof` smoke PASS, accountless native `release-lifecycle` (11 responses, 2 closed runs) and `release-history` (250 turns) `native_pass: true`, and bounded real-account check (`gpt-6.2-sol`/`high`, UI command approval + exact 1-line write + Gul restart/reconnect + Turn 2 read-only follow-up + UI normal Close + `writer=none` + 0 processes) passed on unchanged H3 (`8d529950...`) + Codex `0.169.0`. Inherited 30-min 3-client soak/v12-v13 restore and suspended device/performance boundaries remain explicit; `Codex 0.169.0` effort-override `thread/settings/updated` limitation documented. | E16 Completed (H4); Phase 5 Dolgorae EPIC-022 Gate C/D |
| 2026-11-23 | H3/H4 effort-override requalification | Re-pinned Gul H3 candidate selector to Dolgorae `dolgorae-gul-e16-h3-8fb6a3578ae3` (`8fb6a357...`, removing the Codex `0.169.0` `config.toml` effort-matching restriction), rebuilt immutable H4 packages (`Gul.app` `b9d1750e...`, `Gul Candidate.app` `6cd9901a...`), and published updated promoted Phase 4 H4 evidence (`manifest.json` `adc0963f...`). | Independent review (`R-G` `GUL_REPIN_AUDIT_PASS`), serial `make test` exit 0, accountless native `release-lifecycle` and 250-turn `release-history` (`native_pass: true`), and bounded isolated real-account check with `effort="low"` differing from `config.toml` default `high` (`gpt-6.2-sol`/`low`, UI `ACCEPT_ONCE` writing 40B `465824fa...`, Gul restart/reconnect, Turn 2 follow-up, normal UI Close -> `RUN_LIFECYCLE_CLOSED`, Dolgorae `closed`/`writer=none`/`audit.jsonl` `355e6019...`, 0 processes) all passed on immutable H3 (`8fb6a357...`) + H4 (`b9d1750e...` / `6cd9901a...`) + Codex `0.169.0`. | E16 Completed (H4 requalified); Phase 5 Dolgorae EPIC-022 Gate C/D |
| 2026-11-25 | Intermediate EPIC-024 / TASK-098 H3/H4 requalification (superseded historically) | Raised Codex new-creation floor to `>=0.172.0` (dropping lower versions), re-pinned default H3 selector to `dolgorae-gul-e16-h3-819dd50c9e78` (`819dd50c...`, commit `2cbe5950...`, archive `5b7a076b...`, retaining `8fb6a357...`), built immutable `dirty: false` H4 bundles (`Gul.app` `bfac15c3...`, `Gul Candidate.app` `4e0b739c...` from Stage 1 commit `08bd4f16...`), and published promoted Phase 4 H4 evidence (`manifest.json` `607a5d83...`, preserving `b9d1750e...` untouched). | Serial `make test` exit 0, `make contract-check` exit 0, isolated candidate `lsof`/HTTP2/CSP smoke PASS, accountless native `release-lifecycle` (11 Responses, 1 MCP, 2 closed runs) and 250-turn `release-history` (`native_pass: true`, 0 remaining processes), U1 idle automatic rollover (`rc=0`, old PID gone, post-rollover Session/Turn/Close PASS), U2 live-member refusal (`PROFILE_SERVER_BUSY`) + operator `migrate` (`migrated: true`, `01a210f2...`) + post-migration Session/Turn/Close PASS, U3 unclassified `compact_prompt` digest-only check (`CODEX_CONFIGURATION_UNCLASSIFIED`, `server_key` change, 0 canary leaks), and bounded isolated real-account Chrome UI verification (`gpt-6.2-sol`/`low` overriding `config.toml` `high`, real unclassified key `daybreak` admitted via `TASK-095`, 1 `CAN_EDIT` Session writing 37B `79f637db...`, `Gul Candidate.app` restart/reconnect, Turn 2 read-only follow-up, normal UI Close -> `RUN_LIFECYCLE_CLOSED`, Dolgorae `closed`/`writer=none`/`audit.jsonl` `cc8a0397...`, 0 host path leaks, 0 processes) all passed on H3 (`819dd50c...`) + H4 (`bfac15c3...` / `4e0b739c...`) + Codex `0.172.0`. | Historical superseded intermediate H4 (`bfac15c3`) |
| 2026-11-26 | Final EPIC-024 / TASK-098 H3/H4 requalification | Committed 3-path H3 pin update (`3e8b7ef3...`, diff `af3895ac...` vs `08bd4f16...`) pointing to final Dolgorae `EPIC-024` / `TASK-098` H3 `dolgorae-gul-e16-h3-3d3355e8481e` (`3d3355e8...`, commit `4d69005f...`, archive `025e4756...`), retained immutable H4 bundles (`Gul.app` `9175b40a...`, `Gul Candidate.app` `03d62d5d...`, 8-member archive `f9cfa01a...`, zero rebuilds), recorded `E16-FB-001` in `docs/deferred-feedback.md`, and published promoted Phase 4 H4 evidence (`9175b40a.../manifest.json` `a3e96ad7...`, preserving `bfac15c3...`/`b9d1750e...`/`8904e66c...` untouched). | Full serial `make test` exit 0 (`umask 0022`), `make contract-check` and focused `internal/gateway`/`cmd/gul` tests PASS, both-channel loopback HTTPS smoke PASS, accountless `release-lifecycle` (`ffae08a0...`, 11 Responses, 1 MCP, 2 writes, 2 closures) and 250-turn `release-history` (`9a1f17d1...`, 500 items, 276,066 B original `ec45a77f...`, 1 closure), U1/U2 in-place upgrades (`8fb6a357...` → `3d3355e8...`, 0 post-migration turns), U3 digest-only config (`3f89773e...`, 0 leaks), Master-authorized bounded isolated real-account UI `ACCEPT_ONCE` approval pass (`gpt-6.2-sol`/`low` vs `high`, rev 19 HTTP 200, 5 B `f2c82dec...`, restart/reconnect, follow-up, normal UI Close -> `RUN_LIFECYCLE_CLOSED`, 40-record `audit.jsonl` `bf1b5cb5...`, 0 processes), and independent `R-G` (`6/6 MET`) PASS. | E16 Completed (final EPIC-024 H4 qualified); Dolgorae Gate D back-reference |

E15-T21 implementation handoff: [E15-H2](../handoffs/E15-H2.md) binds the exact
H1 commit/lock and correction boundaries. Migration 14 is now allocated to the
additive foundation table and query indexes; migration 13 is preserved. Runtime
scenario ownership, pending TASK-069 timing/cancellation agreement and E16 final
qualification remain as specified above. Retain this shared dossier through E16.

### E16-T16 successor creation policy, approved 2026-11-17

The approved `dolgorae-codex169-28b7f743` qualification selection adds producer
checkpoint `28b7f74377c31b0655468e08d238eeffb9d6dfee` without replacing formal
H3 or transferring older evidence to new images. For fresh S1/S2 creation,
the selected public Profile must be Compatible or Unverified, Codex >=0.169.0,
blocker-free and dedicated-lane capable. Preserve Unverified in the UI, resolve
model/effort from the current catalog and require exact captured input validation
before allocation/persistence. The minimum is a new-creation rule, with no upper
version ceiling; original accepted operations and sessions retain their bindings.

Fresh managed browser create/first input/follow-up/Close must use the intended
Gul artifact and exact successor runtime tuple. Seeded existing-session checks,
fixture catalog choices and producer native success do not satisfy that proof.
Retain all original22 obligations, negative campaigns and completed member states.
Account/deterministic24h, remaining final-pair campaign, Phase4, Epic acceptance,
H4 and publication keep their existing owners and authority boundaries.
