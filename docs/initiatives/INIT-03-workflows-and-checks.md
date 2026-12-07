# INIT-03: Workflows and Checks

| Field | Value |
| --- | --- |
| Order | 3 of 8 |
| Status | Completed |
| Package | Gul E22 (preparation) → Podway PANEL; Gaori LIVEM → Gaori OBSRV; `irootkernel/aquarium` four-host Gaori dual-read update → Gul E23 (integration and verification) |
| Acceptance Task | Gul E23-T4 |
| Index | [Initiatives](README.md) |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md), Sections 4.1 and 4.4 |

## 1. Capability

1. From desktop or remote browser views, the user sees every worktree of a
   registered Workspace with its Podway state: no session, active session,
   retained sessions, or a store written by another Podway release.
2. For a Podway session, the user sees the graph with the single live cursor
   overlaid, the trace, decisions, rework, goal, blockers, item metadata and
   retained sessions, updated within Podway's polling limits.
3. From desktop or remote browser views, the user sees Gaori check runs per
   worktree, including a run in progress labelled with its liveness and the
   time Gul observed it, and opens a run's evidence summary and failure
   excerpt on request.
4. Gul never edits a Podway FSM, never starts or cancels a Gaori run, and
   never opens a raw log.
5. Gul reads Podway through its `PANEL` handshake (using a two-step
   `--identity` probe that retains exact-pin fallback only for a recognized
   pre-`PANEL` `v0.2.19` identity) and Gaori through its I4 envelope and
   `read_schemas` handshake.

## 2. Members

| Repository | Epic | Phase | Role | Registered by |
| --- | --- | --- | --- | --- |
| Gul | E22 Prepare Workflows and Checks: E22-T1 Podway adapter on Output v4 against an isolated `podway v0.2.19` (`669c6f86`) build with exact digest pin (D23), Interface Set Rev 1.5.0 handshake parsing (`target`, `route`, `variants`, D51), required-read fail-closed checks, `--contract-generation 2` across all Podway reads, `cleanCLIRead` path redaction and `v0.2.19` schema reconciliation; E22-T2 server-side linked-worktree inventory (`anchors`/`host`/`router`/`fanin`) and per-worktree `clirunner` rejection/health isolation plus change-marker polling; E22-T3 Workflow views; E22-T4 Podway qualification and D50 cross-isolation; E22-T5 final I4 `OBSRV`+`LIVEM` Gaori adapter (retiring E18 `FlatSchemas` and failing closed on missing required reads), non-normative contract fixture binary and acceptance harness (`test/acceptance/checks/`), plus fail-closed handshake checks against an isolated `gaori v0.1.20` (`671b08e`) build and unit R1-07 flat-output checks; E22-T6 complete Checks views on the I4 contract fixtures | Preparation | Consumer | Gul plan registration (amended for D40–D46, D49–D51 and Rev 1.5.0) |
| Podway | PANEL Cockpit Read Profile (registered baseline `PANEL-001`..`PANEL-005` at `podway 6de01cc4`; Handoff requests Rev 1.5.0 `read_schemas[]` `target`, `route` and `variants` alignment in `PANEL-001` alongside keyset-paged archive list, `podway version --json --read-schemas` handshake, observer consumer contract and closeout) | Tool | Producer | podway `6de01cc4` |
| Gaori | LIVEM Live running marker and attempt-bound publication: LIVEM-001..LIVEM-003 | Tool | Producer | gaori `1624abf` |
| Gaori | OBSRV CLI observation profile (registered baseline `OBSRV-001`..`OBSRV-007` at `gaori 1624abf`; Handoff requests Rev 1.5.0 alignment in `OBSRV-001`, envelope, `read_schemas`, `runs show`, run-addressed `excerpt`, listing, dual-read paired skills in `OBSRV-005`, `OBSRV-006` cutover gated on the four-host `irootkernel/aquarium` dual-read update and a prior dual-read paired-skills Gaori release, and closure) | Tool | Producer | gaori `1624abf` |
| `irootkernel/aquarium` | `EPIC-055` (`TASK-265`..`TASK-267`, Completed at `368bf071b0e92a323700f53edd1604530a1c0d99`): Four-host Aquarium plugin Gaori dual-read update covering **AGY, Claude Code, Codex and ZCode** (widening `supported_gaori_version` to `v0.1.20+`–`v0.2.x`, repository-wide Gaori reference audit, R1-07 exact-schema-value dual-read compatibility harness verified `10/10` against `v0.1.20`, `v0.1.21`, and `v0.2.0`, and four-host manifest/budget verification); supersedes deprecated `aquarium-for-claude` (`EPIC-052`/`EPIC-053`) | External | Producer | `irootkernel/aquarium` `e85bcc9` → Completed `368bf07` |
| Gul | E23 Integrate `PANEL` and the Gaori observation profile: E23-T1 two-step `PANEL` handshake switch (registry, runner, contracts and Settings UI including observed-digest adoption), `(route, command)` read-ID mapping and keyset-paged archive list; E23-T2 live `LIVEM`+`OBSRV` binary cutover and adapter/view contract reconciliation; E23-T3 Gaori qualification on real delivered artifacts; E23-T4 INIT-03 acceptance | Integration and verification | Consumer, acceptance | Gul plan registration (amended for D40–D46, D49–D51 and Rev 1.5.0) |

## 3. Order and gates

1. Gul E22. Entry: INIT-02 Completed. Automated development, testing and
   acceptance in E22 never rely on host-installed binaries: E22 builds and
   pins an isolated clean `podway v0.2.19` (`669c6f86`) binary by exact
   `contract_manifest_digest` (D23) for Workflows, and builds the final I4
   `OBSRV`+`LIVEM` Gaori adapter, complete Checks UI and reusable
   non-normative contract fixture harness (`test/acceptance/checks/`)
   alongside fail-closed handshake checks against an isolated clean `gaori
   v0.1.20` (`671b08e`) binary and unit R1-07 flat-output checks. No tool
   Epic is needed for E22.
2. Tool Epics, which may overlap if Master chooses: Podway `PANEL`;
   Gaori `LIVEM` then `OBSRV`; and the external four-host
   `irootkernel/aquarium` Gaori dual-read Epic. Inside this phase,
   `irootkernel/aquarium` needs the exact `gaori.<document>/v1` schema names
   locked by `OBSRV-001` (`ADR-0025`) to finalize exact-schema-value
   dual-read branching (D3, R1-07). Gaori's `OBSRV-006` cutover then waits
   inside `OBSRV` for both the `irootkernel/aquarium` four-host dual-read
   release and an earlier Gaori release carrying `OBSRV-005`'s dual-read
   `use-gaori`/`use-gaori-status` paired skills, with sequencing against
   legacy `aquarium-for-{claude,glm,grok}` retirement (`EPIC-053`/`TASK-257`)
   settled in the `irootkernel/aquarium` and Gaori Handoffs; `OBSRV`
   completes only after those internal gates pass (D3).
3. Gul E23. Gate K3: Podway `PANEL`, Gaori `LIVEM` and Gaori `OBSRV`
   complete, with pinned isolated clean builds and contract digests recorded
   in Section 9.

Decisions: D1–D5, D16, D23, D38, D46, D49, D50, D51; Interface Set v1 Rev 1.5.0.
Non-member predecessors: none.

## 4. Entry criteria

- INIT-02 is Completed.
- Master authorizes INIT-03 and assigns the `irootkernel/aquarium` four-host
  external member.

## 5. Acceptance (E23-T4)

### 5.1 Environment

- Gul: the E23 candidate (`Candidate.app` bound by SHA-256) with isolated data
  directory and port. E22 has already passed scenarios 2–4 on the isolated
  `podway v0.2.19` build and the Checks views on the E22 Gaori I4 contract
  fixture harness.
- Podway: an isolated clean build of the delivered `PANEL` commit, pinned by
  version, binary SHA-256 and contract manifest digest, plus an isolated
  clean `podway v0.2.19` (`669c6f86`) build for the pre-`PANEL` fallback
  check. Isolated fixture repository with three linked worktrees and a
  Podway session driven through its own CLI, never through Gul.
- Gaori: an isolated clean build of the delivered `OBSRV-006` cutover
  commit, pinned by version, binary SHA-256 and `read_schemas`, in an
  isolated repository with configured commands, plus one repository without
  configuration.
- Isolated remote-mode browser and `Gul.app` (under Master's 2026-11-11
  directive; physical handset checks remain honestly recorded as `unverified`
  unless Master separately authorizes a live device run). Protected user
  directories are compared before and after the campaign.

### 5.2 Scenarios

1. **Handshake switch.** Register the `PANEL` build. Expected: Gul runs the
   two-step probe (`podway version --json --identity`, then `podway version
   --json --read-schemas` after confirming it is not the legacy `v0.2.19`
   pin, verifying digest parity across `--identity`, `--read-schemas` and
   the pin), parses Rev 1.5.0 `target`, `(route, command)` and `variants`
   with `declared ∩ registered` schema intersection, verifies all required
   Workflows reads are present, and drops the registered interim read set.
   Register the pre-`PANEL` `v0.2.19` build: `--identity` matches the
   recognized exact pin and selects the interim read set without invoking
   `--read-schemas`. Register a binary whose handshake is malformed or omits
   required reads: `incompatible` (Podway R5-06).
2. **Worktree inventory.** Expected per worktree: one with an active session,
   one idle, one whose retained store was written by another Podway release
   and shows "written by another Podway release" for that worktree only.
3. **Live cursor.** Advance the Podway session through two nodes from the
   CLI. Expected: the remote view shows the cursor move after the `status
   --compact` marker moves, within Podway's polling limits; the graph comes
   from the joined, digest-checked `history dag` pages.
4. **History views.** Open trace, decisions, rework, goal, blockers, item
   metadata and retained sessions, and page the archive list. Expected:
   Podway's values unchanged, counters never derived; the archive pages by
   keyset with no truncation notice.
5. **Gaori live run.** Start a long check through Gaori's own CLI. Expected:
   the run list shows it as running, labelled non-authoritative with the
   observation time; after it ends, the terminal status replaces the label.
6. **Abandoned marker.** Kill the Gaori process holding the marker.
   Expected: the classification Gaori returns at read time, never a
   staleness guess from the start time.
7. **Evidence.** Open a failed run and expand its excerpt. Expected: the
   excerpt appears only after the explicit action, escaped, verified against
   `excerpt_sha256` for the selected `attempt_id`, and flagged when
   `redaction_configured` is false.
8. **No configuration.** Open the unconfigured repository. Expected: "no
   configured commands".

### 5.3 Negative, security and privacy checks at the remote boundary

- No Gul API or control mutates a Podway FSM or starts or cancels a Gaori
  run; guidance fields, `mutation_templates`, `allowed_actions` and recovery
  recipes are never rendered as controls.
- `history item` output and Gaori reads that `read_schemas` marks
  `remote: false` never reach a remote browser; absolute paths, including
  Podway `workspace.root` and Gaori `failure.file`, stay on the Mac
  (R4-19, R1-32).
- Gul never opens a `*.raw.log`, never passes `--summary <path>`, and never
  shows `--output-dir` runs (D4).
- Gul selects the Gaori envelope by its exact registered schema value and
  fails closed as `incompatible` on an un-enveloped pre-`OBSRV` `gaori
  v0.1.20` binary, an unknown schema major, or any intermediate pre-cutover
  Gaori release whose `read_schemas` omits required Checks reads such as
  `runs list` (never presenting an empty Checks screen indistinguishable from
  "no runs"; D3, R1-07, D51).

### 5.4 Absence, busy and incompatibility states

- Remove Podway and then Gaori. Expected: only Workflows or Checks becomes
  unavailable; Dolgorae chat/approval/close/history, Library and Workspaces
  keep working. A busy CLI read shows busy without a second in-flight
  process.
- Cross-isolation (D50): with `dolgorae_enabled=false` or `dolgorae` absent,
  and separately with Haeryong stopped or absent, Workflows (Podway) and
  Checks (Gaori) continue working normally.

### 5.5 Evidence

A promoted evidence package under `evidence/aquarium/E23-T4/...` following
the `E21-T5` convention binds `Gul Candidate.app`
(`7661e9ef29a444f0e6ff929d51a7785bca70507eb91c809cbdf747f91e0e6d23`) to the
E23-T4 working inventory over `git_head`
`4be26955e03853aeb933de1ab77d7103d02dfda5` (`E23-T3`) with zero production
files modified through committed `E23-T4` (`5ebdd13`) and this record-only
closeout. The package pins the five Gate K3 Podway (`PANEL` and pre-`PANEL`
`v0.2.19`) and Gaori (`OBSRV-006`, `OBSRV-005`, `v0.1.20`) binaries and
contract identities, protected-directory before/after comparisons, all 20
scenario results, remote Chrome 158 (`390x844`) and desktop `gul_test_probe`
WKWebView fallback captures, redacted logs, and honest `unverified` disclosure
for the physical handset and native AX surfaces.

[Promoted E23-T4 evidence](../../evidence/aquarium/E23-T4/external-handoff/7661e9ef29a444f0e6ff929d51a7785bca70507eb91c809cbdf747f91e0e6d23/manifest.json)

## 6. Completion criteria

INIT-03 completes when Gul E22, Podway `PANEL`, Gaori `LIVEM` and `OBSRV`,
the external four-host `irootkernel/aquarium` dual-read Epic and Gul E23 are
Completed and E23-T4 has passed (D44).

## 7. Open decisions and risks

- Interface Set Rev 1.5.0 synchronization (D51): Podway `6de01cc4` and Gaori
  `1624abf` currently cite Gul Interface Set commit `a53dd0f35e` (Rev
  1.0.0). Both Handoffs must direct `PANEL-001` and `OBSRV-001` to Rev 1.5.0
  (including R1-19, R1-32, R1-34, R1-36, R1-26, D47–D51, and the additive
  closed `read_schemas[]` fields `target`, `route` and `variants` with
  `(route, command)` uniqueness, normalized `string | integer | null`
  `selector_value`, fixed neutral `cwd` for `target: "none"`, and
  required-read fail-closed checks). `INIT-04`/`INIT-05` Handoffs carry Rev
  1.5.0 forward while Gul retains pre-Rev-1.5.0 target-omission fallbacks
  for Sanho and Gaebokchi.
- R5-01 settled in Interface Set §2.4 and Podway `6de01cc4`: for Podway,
  Gul ignores the native `retryable` bit and follows the static table alone.
  Podway `PANEL-001` (`ADR-0045`) settles how the published table represents
  the fifteen codes outside class `retry` without changing released Error v2
  values; no open Master question remains.
- Dossier items: R1-21, R5-06, R2-21, R5-07, R2-22, R5-01 (Podway, E22
  and E23) and R1-16, R1-27, R4-19, R2-24, R4-22, R1-39 (Gaori, E22 and
  E23).
- E18 baseline code gaps addressed in E22: E18 hardcoded outdated chimeric
  Podway schemas (`compact-status-result/v5`, `observation-result/v6`,
  `session-archive-show-result/v3`) that match neither `v0.2.17` nor
  `v0.2.19`, silently skipped missing required reads in `registeredReads`,
  and dropped entire free-text strings containing paths in `cleanCLIRead`
  (`E22-T1` reconciles schemas, enforces required-read completeness, passes
  `--contract-generation 2` across all Podway reads, and redacts path
  substrings after DTO allowlisting); E18 `anchors`/`host`/`router`/`fanin`
  address only one `CanonicalRoot` per Workspace and `clirunner` keys
  `target_incompatible` rejection by `WorkspaceID` alone (`E22-T2` adds
  server-side linked-worktree inventory and per-worktree `clirunner`
  rejection/health isolation); and E18 kept an unused Gaori `FlatSchemas`
  branch (`E22-T5` retires it under the cutover-only design).
- Podway DF-057: no read-compatibility class exists yet, so an observer
  pinning a new binary sees `WORKSPACE_CONTRACT_MISMATCH` on retained
  sessions until Podway resolves it. While automated dev/test/acceptance
  uses isolated clean builds, production registration must match the user's
  Podway release, so `E23-T1` adds an operator-confirmed "adopt observed
  digest" flow in Settings UI.
- External member (`irootkernel/aquarium`): the four-host dual-read Epic is
  not yet registered in `irootkernel/aquarium` (`EPIC-053` and `EPIC-054`
  are `Planned`; `EPIC-053` `TASK-257` retires legacy
  `aquarium-for-{claude,glm,grok}` and depends on `EPIC-054`). Gul does not
  hardcode an `irootkernel/aquarium` release version; the
  `irootkernel/aquarium` and Gaori Handoffs settle which release carries
  Gaori dual-read and how `OBSRV-006` sequences against legacy
  `aquarium-for-{claude,glm,grok}` retirement or equivalent migration. Note
  that `inspect_tools.py` currently restricts `supported_gaori_version` to
  `v?0\.1\.(\d+)` (`>= 20`), so if Gaori's `OBSRV` cutover bumps to
  `v0.2.0`, `irootkernel/aquarium` must widen that version check across all
  four hosts.
- Gaori `OBSRV-001` unsettled wire details: E22 completes before `OBSRV-001`
  (`ADR-0025`) locks `attempt_id` input/output shape, `duration_ms` null vs
  omitted, legacy without `excerpt_sha256` and `git_revision`. E22 marks its
  fixtures as non-normative consumer expectations with parameterized schema
  names, and `E23-T2` may refine E22-T5 adapters and affected E22-T6 views
  to match the delivered `OBSRV` contract.
- Gaori release cadence: Gaori's D3 cutover needs at least two Gaori
  releases (`read_schemas` + dual-read `use-gaori`/`use-gaori-status`
  before the `OBSRV-006` envelope cutover release); neither Podway nor Gaori
  has assigned a release tag yet.
- OBSRV internal gate: the four-host `irootkernel/aquarium` update needs
  `OBSRV-001`'s locked `gaori.<document>/v1` schema names and then gates
  `OBSRV-006`. At Initiative level only `OBSRV` complete is a gate; the
  coordinator tracks `irootkernel/aquarium` beside `OBSRV`.
- Alternation was considered (index Section 4) and not adopted.

## 8. Coordination

- At Podway `PANEL` start, after E22 is complete: a Sorage Handoff to
  Podway with INIT-03, scenarios 1–4, the current Gul Interface Set Rev
  1.5.0 commit (highlighting D51, R1-34, `(route, command)` uniqueness,
  normalized `string | integer | null` `selector_value` in `variants`, and
  `target` so `PANEL-001` aligns `podway.read-profile-result/v1` without
  conflict), Gul's reliance on `PANEL-004`'s polling limits and sensitivity
  table, E22's harness on the isolated `podway v0.2.19` build,
  R5-01/R5-06/R5-08, and the request for the delivered version, binary
  SHA-256 and manifest digest.
- At Gaori `LIVEM` start, and again at `OBSRV` start: a Sorage Handoff to
  Gaori with INIT-03, scenarios 5–8, the current Gul Interface Set Rev
  1.5.0 commit (highlighting D51, R1-32, R1-34, `"target": "none"` with
  neutral `cwd`, and required-read fail-closed validation), Gul's
  exact-schema-value envelope selection rule (R1-07), E22's reusable Gaori
  I4 contract fixture binary and acceptance harness
  (`test/acceptance/checks/`, explicitly marked as non-normative consumer
  expectations), Gul's wire-detail requests for `OBSRV-001` (`attempt_id`
  input vs output, `duration_ms` null vs omitted, legacy without
  `excerpt_sha256`, `git_revision`), the request to publish `OBSRV-001`'s
  locked `gaori.<document>/v1` schema names and planned release version
  (`v0.1.x` vs `v0.2.0`) for `irootkernel/aquarium`, requests to update
  `TODO-OBSRV.md`'s retired `aquarium-for-claude` plugin name/paths to
  `irootkernel/aquarium`, confirm that Gul is intentionally not a D3 named
  consumer (so `OBSRV-006` does not wait on Gul), align `OBSRV-006`
  sequencing with legacy `aquarium-for-{claude,glm,grok}` retirement, note
  that `skills/use-gaori/` and `skills/use-gaori-status/` serve all four
  hosts, open review items R1-16/R1-27/R4-19/R2-24/R4-22/R1-39, and the
  request for the delivered versions and binary SHA-256s.
- External member (`irootkernel/aquarium`): Master assigns and authorizes
  the Handoff once `OBSRV-001` locks the exact `gaori.<document>/v1` schema
  names, covering all four hosts (AGY, Claude Code, Codex, ZCode). The
  `irootkernel/aquarium` Epic owns the repository-wide Gaori reference audit
  (including `plugins/aquarium/references/tool-catalog.md`,
  `plugins/aquarium/references/gaori-integration.md`,
  `plugins/aquarium/skills/test-setup/SKILL.md` and
  `references/profiles.md`,
  `plugins/aquarium/skills/dev-setup/scripts/inspect_tools.py` across all
  four `--host` modes including `supported_gaori_version`,
  `inspect_versions.py`, `inspect_testing.py`, `inspect_global_tools.py`,
  `hosts/claude/adapter.md`, `host-companions.md`,
  `tests/verify_gaori_compatibility.py`, test fixtures and four-host
  manifest/budget verification) and settles with Gaori how its dual-read
  release sequences with legacy `aquarium-for-{claude,glm,grok}` retirement.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Registered under D40–D46 |
| 2026-12-05 | Revised pre-execution against current E18–E21 code, sibling repositories and D49–D51 (hardened via Herdr Opus 5.5 review): adopted Interface Set v1 Rev 1.5.0 (`read_schemas[]` `target` with neutral `cwd`, `(route, command)` uniqueness, `variants` with normalized string, integer or `null` `selector_value` and `declared ∩ registered` intersection, required-read fail-closed checks); switched E22 to isolated `podway v0.2.19` (`669c6f86`) with `--contract-generation 2` across all reads, per-worktree `clirunner` rejection/health isolation, `cleanCLIRead` path redaction and two-step `PANEL` probing in E23-T1, plus non-normative final I4 `OBSRV`+`LIVEM` Gaori contract fixtures (`test/acceptance/checks/`, retiring E18 `FlatSchemas`, with isolated `gaori v0.1.20` handshake fail-closed and unit R1-07 checks); replaced deprecated `aquarium-for-claude` with four-host `irootkernel/aquarium` (AGY, Claude Code, Codex, ZCode) owning the repo-wide Gaori audit; updated registration pins to `podway 6de01cc4` and `gaori 1624abf` |
| 2026-12-05 | Master authorized INIT-03 (`Active`) with linear `main`-branch development across all four repositories (`gul`, `podway`, `gaori`, `irootkernel/aquarium`), isolated development/candidate binary verification, and an explicit Hard Stop right before modifying `irootkernel/aquarium` (after `Gul E22` → `Podway PANEL` → `Gaori LIVEM` → `Gaori OBSRV-001..005`) while `aquarium` `EPIC-054` finishes. Opening Phase 1 (`Gul E22`). |
| 2026-12-05 | Completed Phase 1 (`Gul E22`): member Tasks `E22-T1` (`a3bab56`), `E22-T2` (`ae2028c`), `E22-T3` (`0bbb1f2`), `E22-T4` (`f94b632`), `E22-T5` (`301b964`), `E22-T6` (`ea9f8b5`), and assembled integration validation remediation (`cf3c072`), verified with full serial `make test` (all Go `-race` packages, 248 Bun tests, reproducible checked bundle, and browser E2E campaigns), `bash scripts/check-sot.sh && node scripts/test-sot.mjs`, and `git --no-pager diff --check` against isolated clean builds of `podway v0.2.19` (`669c6f86`, binary SHA-256 `03d8817bec6969c53c739acfefe36978d2334478b268d67897357c08c428eab4`, `contract_manifest_digest` `sha256:5adf1b330eadafaf6f5e72f3741d0289c76a6d1753fb39a88ee0fd3ccae0c5ea`, `build_identity` `sha256:4faa324d9f48e4966c3d5974f258deb7157c27c54a4bdd7c4fbbfe4bf20e34b7`; `TestPodwayV0219Contract`, `TestCockpitPodwayV0219Qualification`, and all six `TestCockpitPodwayD50` subtests) and `gaori v0.1.20` (`671b08e`, binary SHA-256 `67a25e38cae89e8558bc468904f8042734f78fc1981c66ae0d194067973df2b8`; fail-closed `TestCockpitGaoriV0120Incompatible` and R1-07 flat-output decoding). Reusable non-normative Checks contract fixture and qualification harness coordinates for Phase 2 (`Podway PANEL` and `Gaori LIVEM`/`OBSRV`) handoff: `test/acceptance/checks/README.md`, `test/acceptance/checks/fixture.go`, `test/acceptance/checks/cmd/gaori-fixture/main.go`, `internal/host/cockpit_gaori_acceptance_test.go`, `test/acceptance/podwayfixture/v0219.go`, `internal/host/cockpit_podway_qualification_test.go`, and `internal/archtest/tool_read_only_test.go`. Ready for Phase 2 (`Podway PANEL` and `Gaori LIVEM`/`OBSRV`) handoff. |
| 2026-12-07 | Completed Phase 2 (`Podway PANEL`, `Gaori LIVEM`, `irootkernel/aquarium EPIC-055`, and `Gaori OBSRV`) and satisfied Gate K3 on linear `main` (separate release publication remains separately authorized): (1) **Podway `PANEL`** Completed (`761538118a08d7425f807f037f5bd0d38d823f88`, `PANEL-001`..`PANEL-005` + remediation `4286e79b`, `ADR-0045` Accepted, Sorage Handoff `dd5b75a7-822e-41ce-b5c8-014dfea2ae6f` `completed`), isolated clean release build `v0.2.19` (`aarch64-apple-darwin`) binary SHA-256 `0526c49568071d3b82412b8e7a28937fdc6b485e765cd3cbbeb6e4d5b63bc727`, `build_identity` `sha256:eeeb756fdab4b95e5f4205863fca261b943ddd03501987b2de2c954e913f647f`, `contract_manifest_digest` `sha256:59ac63a58840bf78726d8c4b5e33318344a06b2ed09bdea00e275e797a8a90af` (matching `contracts/contract-manifest-v2.json`, `--identity`, and `--read-schemas`), alongside pre-`PANEL` `podway v0.2.19` (`669c6f86866df4141af54970b24a59c0f1ea3f55`, binary SHA-256 `03d8817bec6969c53c739acfefe36978d2334478b268d67897357c08c428eab4`, `contract_manifest_digest` `sha256:5adf1b330eadafaf6f5e72f3741d0289c76a6d1753fb39a88ee0fd3ccae0c5ea`); (2) **Gaori `LIVEM`** Completed (`d40634e626e1915006259527508b0535d0fa8645`, `ADR-0024` Accepted, Sorage Handoff `0d1d6f1b-0d2f-4861-b1a3-1d0f21903a58` `completed`); (3) **`irootkernel/aquarium` `EPIC-055`** four-host (`agy`, `claude`, `codex`, `zcode`) Gaori dual-read Completed (`368bf071b0e92a323700f53edd1604530a1c0d99`, `TASK-265` `5e8f1b1` / `TASK-266` `847f190` / `TASK-267` `170b946`, Sorage Handoff `5d1ada31-f051-4cf7-b7af-2f9daaf6a99f` `completed`, cross-verified `10/10 PASS` against real isolated `gaori v0.1.20`, `v0.1.21`, and `v0.2.0`); (4) **Gaori `OBSRV`** Completed (`5e0c36b583be151cafc02960c1df9eb833562425`, `ADR-0025` Accepted `ded736c`, Stage 1 `bc7370b`, `OBSRV-006` cutover `dae3131`, `OBSRV-007` `88a2050`, validation remediation `9b54b9d`, Sorage Handoff `ffbbeb9a-e5e3-4103-bd7a-15ec3f46b7fa` `completed`), isolated clean `gaori` `v0.2.0` binary SHA-256 `1212df7a28bcbf949410691d062966044e6c3192514945c6b1233f1380a85de1`, advertising all 9 locked `gaori.<document>/v1` `read_schemas[]` (`config check`, `excerpt`, `parsers catalog`, `parsers detect`, `parsers list`, `runs estimate`, `runs list`, `runs show`, `runs stats`) and 14-code static `errors[]` table (`publish_in_progress` sole `retryable: true`), plus isolated pre-cutover `gaori v0.1.20` (`671b08e`, binary SHA-256 `6f9b60e12d8903b971e9e75ea9ab6a8aea695dae955c35bd2801080e82023360`) and Stage 1 `gaori v0.1.21` (`bc7370b`, binary SHA-256 `4583d287b8892aa68ed2482cace76d13d036f711933d7d90dd2767c45b5e6392`) for fail-closed negative checks. Gate K3 satisfied; opening Phase 3 (`Gul E23` and `E23-T4` INIT-03 acceptance). |
| 2026-12-08 | Completed Phase 3 (`Gul E23` and `INIT-03 Workflows and Checks`): delivered member Tasks `E23-T1` (`d86fe08`, Podway `PANEL` two-step handshake, DF-057 desktop observed-digest adoption, and v3 keyset archive paging), `E23-T2` (`f2541a0`, Gaori `OBSRV-006`/`LIVEM` cutover, single-call Watch + internal `config check`, verified excerpt digest chain, and R4-19 stripping), `E23-T3` (`4be2695`, six real `gaori-obsrv006` qualification scenarios and reusable `ready-release.py` gate passing `18/18` under `-race -count=3`), and `E23-T4` (`5ebdd13`, isolated live acceptance harness `test/acceptance/init03/` with zero production changes, `20/20` cases passed in `579.239s` against packaged `Gul Candidate.app` `7661e9ef29a444f0e6ff929d51a7785bca70507eb91c809cbdf747f91e0e6d23` and all five K3 binaries, cleanup `0/0/0`, and all five protected user directories unchanged). Assembled Epic integration validation over `fc374d4..5ebdd13` passed full serial `make test`, `bash scripts/check-sot.sh`, `node scripts/test-sot.mjs`, `git --no-pager diff --check`, read-only `--verify` on [promoted E23-T4 evidence](../../evidence/aquarium/E23-T4/external-handoff/7661e9ef29a444f0e6ff929d51a7785bca70507eb91c809cbdf747f91e0e6d23/manifest.json), and continuous Epic Evaluator audit (`PASS`, zero remediation commits needed). Physical handset and native macOS AX automation (`AXFrontmost` / `windows=0` on idle display; desktop DF-057 and areas exercised via `gul_test_probe` WKWebView fallback against packaged `Candidate.app` `serve` owner) remain honestly recorded as `unverified`. `INIT-04` awaits separate Master authorization. |
