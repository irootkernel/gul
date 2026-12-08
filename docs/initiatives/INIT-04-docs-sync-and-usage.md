# INIT-04: Docs sync and Usage

| Field | Value |
| --- | --- |
| Order | 4 of 8 |
| Status | Completed |
| Package | Gul E24 (preparation) → Sanho EPIC-004; Gaebokchi EPIC-016 → Gul E25 (integration and verification) |
| Acceptance Task | Gul E25-T2 |
| Index | [Initiatives](README.md) |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md), Sections 4.7 and 4.7a |

## 1. Capability

1. From the phone, the user sees each worktree's Sanho docs-sync state: base,
   sync relation, preview verdict and recent log, with every number shown only
   when Sanho's validity flag says it is known.
2. Before a Sanho build that carries TASK-015, docs-sync reads run only on the
   user's explicit request; on such a build, Gul polls them in the background
   at Sanho's cadence (D34).
3. The user sees one global usage view across providers with each row's
   status, its `period` and, when reported, its `reset_at`, refreshed only on
   an explicit action.
4. A Grok row with `ok` and 0% reads "not a measurement" (D36).
5. Gul reads Sanho through `sanho version --contract --json` and Gaebokchi
   through the `read_schemas` and `errors` of `version --json`.

## 2. Members

| Repository | Epic | Phase | Role | Registered by |
| --- | --- | --- | --- | --- |
| Gul | E24 Prepare Docs sync and Usage: E24-T1 Sanho adapter on v0.2.10 with on-request reads (D27, D34); E24-T2 Gaebokchi adapter on current `--json` (D28); E24-T3 views; E24-T4 qualification | Preparation | Consumer | Gul plan registration (amended for D40–D46) |
| Sanho | EPIC-004 Aquarium cockpit observation: TASK-012 contract; TASK-013 `-C <path>` target; TASK-014 `sanho version --contract --json`; TASK-015 poll-safe reads with the sibling signal; TASK-016 end-to-end verification | Tool | Producer | sanho `a2d6fd7` |
| Gaebokchi | EPIC-016 Aquarium cockpit observation: TASK-046 contract and version handshake; TASK-047 `period` and `reset_at`, ambient context dropped for provider children; TASK-048 acceptance | Tool | Producer | gaebokchi `29a605d` |
| Gul | E25 Integrate both handshakes: E25-T1 handshake switch, Sanho polling, period and reset; E25-T2 INIT-04 acceptance | Integration and verification | Consumer, acceptance | Gul plan registration (amended for D40–D46) |

## 3. Order and gates

1. Gul E24. Entry: INIT-03 Completed. It reads the installed tools as D27,
   D28 and D34 allow. No tool Epic is needed.
2. Tool Epics, which may overlap if Master chooses: Sanho EPIC-004;
   [non-member predecessor Gaebokchi EPIC-015, In Progress at `29a605d`]
   then Gaebokchi EPIC-016.
3. Gul E25. Gate K4: Sanho EPIC-004 and Gaebokchi EPIC-016 complete.

Decisions: D27, D28, D29, D34, D36, D46. External members: none.

## 4. Entry criteria

- INIT-03 is Completed.
- Master authorizes INIT-04.

## 5. Acceptance (E25-T2)

### 5.1 Environment

- Gul: the E25 candidate with isolated data directory and port.
  E24-T4 passed the Sanho v0.2.10 fallback identity in scenario 1, the
  status validity and conflict cases in scenario 2, and explicit-only reads
  in scenario 3. The Gaebokchi v0.1.1 checks passed single-flight and remote
  cooldown in scenario 5, the native zero convention in scenario 6, and
  interruption, deadline and snapshot retention in scenario 7. Mutual removal
  and disablement from §5.4 passed on the same Host.
  [Reproduce the E24-T4 checks](../../TESTING.md#e24-t4-sanho-and-gaebokchi-qualification).
  Sanho's poll-safe home digest and the delivered handshakes belong to E25-T2.
- Sanho: the delivered EPIC-004 build, pinned by version and handshake
  contract identity, plus v0.2.10 for the fallback check; an isolated
  `SANHO_HOME`, an isolated docs repository and application worktrees in
  each sync relation (in sync, behind, ahead, unknown, blocked preview).
- Gaebokchi: the delivered EPIC-016 build, pinned by version and
  `read_schemas`, run against fixture configuration and fake provider
  programs only: no credentials, no Keychain, no network to a provider.
- An isolated remote-mode browser at a phone viewport and Gul.app (as
  authorized by Master on 2026-12-08 in [§9](#9-progress-log) for headed
  Chrome remote/desktop execution); physical handset checks remain recorded
  as `unverified` unless Master separately authorizes a live device run.

### 5.2 Scenarios

1. **Sanho handshake.** Register the delivered build. Expected: Gul reads
   `sanho version --contract --json`, takes the read set and error table from
   it, and uses `-C` as the target. Register v0.2.10: the lower-bound pin and
   the registered read set at the worktree root apply. Register a `-dev`
   build: incompatible.
2. **Docs-sync view.** Open each fixture worktree. Expected: `behind` and
   `ahead` only when `relation.known`, `data_age_seconds` only when
   `fetched_ever`, `canonical.head` only when not `empty`; a blocked preview
   shows its `verdict`; siblings follow the sibling signal of TASK-015.
3. **Polling opens.** With the TASK-015 build, leave the view open. Expected:
   background reads at Sanho's cadence, visibility-gated; the change marker
   ignores the age field. With v0.2.10: no background read, and the view
   shows when it was last read.
4. **Poll-safe reads.** Point Sanho at a home with a missing directory, a
   wrong mode and a corrupt registry primary, and read. Expected with the
   TASK-015 build: the home is unchanged byte for byte.
5. **Usage view.** Refresh from the phone, then again within 5 minutes.
   Expected: one query, single-flight; the second refresh refused with the
   time of the last snapshot; rows show `period`, and `reset_at` only where
   non-null.
6. **Grok zero.** A fake Grok row with `ok` and 0%. Expected: "not a
   measurement".
7. **Interruption and deadline.** Stop a query with SIGTERM, and let another
   exceed the registered deadline. Expected: on exit 130 or 143 with a
   parsable document, resolved rows keep their status and unresolved rows read
   `cancelled`; without one, the previous snapshot stays; the deadline case
   follows Gul's recorded rule (R2-23).

### 5.3 Negative, security and privacy checks at the remote boundary

- Gul never passes Sanho `--refresh` and runs no mutating Sanho command.
- Sanho `actor_email`, absolute paths and remote URLs stay on the Mac; branch
  names, subjects, paths and conflict entries are escaped.
- Gaebokchi `account` labels are escaped; `version --json` is the only health
  probe; no usage query runs without a user action.
- Every Sanho read runs with `GIT_OPTIONAL_LOCKS=0`; Gaebokchi gets only its
  declared environment.

### 5.4 Absence, busy and incompatibility states

Remove Sanho, then Gaebokchi. Expected: the other view keeps working
(R2-25); a Sanho subdirectory target shows the empty state
`not_in_workspace`; a running usage query shows busy.

### 5.5 Evidence

A promoted evidence package under `evidence/aquarium/E25-T2/...` following the
`E23-T4` convention binds `Gul Candidate.app`
(`2a9930ff7394ee0a2f9c122b1823ddac5c1ef0afa97d5da313b62afdd7dee069`) to
`git_head` `ecb1abfaddf6f2d397ec07040909b8d704721800` (the E25 assembled
validation remediation commit over `E25-T1` `d9f1859` and `E25-T2` `a363b15`)
with zero production files modified through committed evidence re-binding
(`bce39ef`) and this record-only closeout. The package pins all five Gate K4
Sanho (`v0.2.11` EPIC-004, `v0.2.10`, `-dev`) and Gaebokchi (`v0.1.2` EPIC-016,
`v0.1.1`) binaries and contract identities, five protected-directory
before/after comparisons, all nine scenario groups (§5.2 scenarios 1–7, §5.3
security/privacy, and §5.4 absence/busy/incompatibility/D50 cross-isolation),
Scenario 4 `SANHO_HOME` byte-identical before/after SHA-256 digests, native
`Candidate.app AX` and headed Chrome 158 (`390x844` remote and `1440x900`
desktop) captures, redacted logs, cleanup `0/0/0`, and honest `unverified`
disclosure for the physical handset surface.

[Promoted E25-T2 evidence](../../evidence/aquarium/E25-T2/external-handoff/2a9930ff7394ee0a2f9c122b1823ddac5c1ef0afa97d5da313b62afdd7dee069/manifest.json)

## 6. Completion criteria

INIT-04 completes when Gul E24, Sanho EPIC-004, Gaebokchi EPIC-016 and Gul
E25 are Completed and E25-T2 has passed (D44).

## 7. Open decisions and risks

- R1-23, R5-13: resolved in Sanho EPIC-004 and Gul E25-T1 — `sanho version --contract --json` declares boolean `observation_reads_hardened`, and Gul opens background polling strictly when `observation_reads_hardened === true`.
- R5-14: E24-T1 restricts Sanho to authenticated explicit reads in registered
  worktrees and disables optional Git locks. Configured clean or process
  filters and fsmonitor can still run during Sanho v0.2.10 `status`. Hardened
  EPIC-004 builds (`observation_reads_hardened: true`) isolate observation reads.
- R5-17: resolved in Sanho TASK-015 and Gul E25-T1 — Gul surfaces all four
  `siblings_status` wire shapes end-to-end and backs off background polling on
  `registry_lock_timeout` and `siblings_status.known === false` (while retaining
  the `v0.2.10` explicit-only fallback).
- E24-T2 resolves R2-23 and R5-22. Mac Settings defaults the registered
  deadline to 60 seconds. A complete document drained during SIGTERM grace
  replaces the snapshot and fetch time. A deadline without a document returns
  `timeout` and retains any prior data and time. The [pinned fixture test](../../TESTING.md#e24-t2-gaebokchi-v011-contract)
  covers the current-output contract for [scenarios 5–7](#52-scenarios).
  E24-T3 owns R2-25 view behavior. The [E24-T4 HTTP test](../../TESTING.md#e24-t4-sanho-and-gaebokchi-qualification)
  checks both registration removal and disablement with the pinned binaries.
- Gaebokchi R5-20 (dropping `DOLGORAE_ACTOR_TOKEN`) and R5-23/R1-25 (error
  entries for exits 1, 130 and 143).
- Specification item 7: Sanho `--refresh` stays excluded.
- Neither Sanho nor Gaebokchi has assigned a release for its Epic; "delivered"
  needs an installable build that Gul can pin.
- Interface Set v1 Rev 1.5.0 synchronization (D51, `6c9ee96`): Sanho `EPIC-004`
  and Gaebokchi `EPIC-016` dossiers currently cite Rev 1.0.0 (`a53dd0f35e`).
  Phase 2 Handoffs carry Rev 1.5.0 forward (`read_schemas[]` optional `target`,
  `route`, `variants`, fixed neutral `cwd` for `target: "none"`, required-read
  fail-closed) while Gul retains pre-Rev-1.5.0 target-omission fallbacks until
  cutover.
- Non-member predecessor `Gaebokchi EPIC-015` has all member tasks (`TASK-043`..`045`)
  and dossier retirement `COMPLETE` (`16dd651`) but remains `IN PROGRESS` awaiting
  final assembled Epic validation and closeout; Phase 2 closes `EPIC-015` before
  entering `EPIC-016`.

## 8. Coordination

- At Sanho EPIC-004 start after E24 closes, send INIT-04 scenarios 1–4 and
  D34's explicit-read baseline. Reuse
  [`sanhofixture.Open(t)` and `Fixture.NewRepository(t, parent)`](../../test/acceptance/sanhofixture/fixture.go)
  with the v0.2.10 path, commit, SHA-256 and command in
  [TESTING.md](../../TESTING.md#e24-t4-sanho-and-gaebokchi-qualification). Request the delivered version and
  `sanho version --contract --json` handshake identity, including the TASK-015
  sibling signal and poll-safe read cadence.
- At Gaebokchi EPIC-016 start after EPIC-015 closes, send INIT-04 scenarios
  5–7 and Gul's D36 and R2-23 behavior. Reuse
  [`gaebokchifixture.New(t, scenario)`, `codexScript` and `grokScript`](../../test/acceptance/gaebokchifixture/fixture.go)
  with the v0.1.1 path, commit, SHA-256 and command in
  [TESTING.md](../../TESTING.md#e24-t4-sanho-and-gaebokchi-qualification). Request the delivered version and
  handshake `read_schemas` and `errors` with the period, reset and interruption
  contract.
- Send both Handoffs with [Interface Set v1 Rev 1.5.0](../aquarium-interfaces/README.md)
  (D51, `6c9ee96`) and the target and required-read rules recorded in §7.
- Gaebokchi EPIC-015 needs no Handoff; it is not a member.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Registered under D40–D46 |
| 2026-12-08 | Master authorized INIT-04 (`Active`) with sequential linear `main`-branch execution across `gul`, `sanho`, and `gaebokchi` (`Gul E24` → `Sanho EPIC-004` → `Gaebokchi EPIC-015` closeout → `Gaebokchi EPIC-016` → `Gul E25`), isolated clean binary pinning, Sorage Handoffs at Phase 2, and `E25-T2` multi-surface live acceptance (`gul serve` + `Gul Candidate.app` + headed Chrome remote/desktop + isolated pinned K4 binaries, zero live credentials/Keychain, no `git push`/release/install). Opening Phase 1 (`Gul E24`). |
| 2026-12-08 | Phase 1 (`Gul E24`) completed `E24-T1` (`db11bee`), `E24-T2` (`0eea5f3`), `E24-T3` (`8c6044e`), `E24-T4` (`ad3985d`), and assembled Epic validation (`aaaffd5`): full serial `make test`, all five pinned isolated real-binary qualification tests (`sanho-v0.2.10`, `gaebokchi-v0.1.1`, 0 skips), and SOT/diff gates passed. Reusable Phase 2 Handoff coordinates (`sanhofixture`, `gaebokchifixture`, `cockpit_docs_sync_usage_qualification_test.go`, `TESTING.md#e24-t4-sanho-and-gaebokchi-qualification`) are ready for `Sanho EPIC-004` and `Gaebokchi EPIC-016`. |
| 2026-12-08 | Completed Phase 2 (`Sanho EPIC-004`, `Gaebokchi EPIC-015` closeout, and `Gaebokchi EPIC-016`) and satisfied Gate K4 on linear `main` (separate release publication remains separately authorized): (1) **Sanho `EPIC-004`** Completed (`d3dca29881ed547c9a4a81403863d613aa2582e2`, `TASK-012`..`016` `0bb2934`..`36edeed` + validation remediation `597bce9`, full `make test` `gaori all` passed 374.1s / 0 failures, Sorage Handoff `bd5ff87b-51cf-4660-af85-f50d1566ef2b` `completed`), isolated clean release build `v0.2.11` (`/tmp/init04-isolated-bins/sanho-epic004`, SHA-256 `06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c`, `sanho version --contract --json` advertising `observation_reads_hardened: true`, 7 Rev 1.5.0 `sanho.<document>/v1` `read_schemas[]`, 18 static `errors[]`, `-C` target, `siblings_status`, and byte-identical `version --json` / `version --verbose --json`), alongside isolated `v0.2.10` (`510ac3fd`, SHA-256 `98d8a987b82a93e81b34fdc9eb25187d1fe1bf7857ef9e4fd664352280c58a27`) and `-dev` build `v0.2.11-dev.d3dca29` (`/tmp/init04-isolated-bins/sanho-dev`, SHA-256 `200616675c19e659b9da0e6dea7f285c99d868faab9ff4d2f83f0ddb28052405`); (2) **Gaebokchi `EPIC-015`** non-member predecessor Completed (`2e065c0`, full `make tools-check test` passed); (3) **Gaebokchi `EPIC-016`** Completed (`5b81368c7124c7cdc8535f3e2eec914df79c3de1`, `TASK-046`..`048` `f796690`..`c0af83d`, full `make tools-check test` 16 Ginkgo `--race` suites / 578 specs / 51/51 E2E passed, Sorage Handoff `cbff6ce4-f12d-435d-9474-f155c458565a` `completed`), isolated clean release build `v0.1.2` (`/tmp/init04-isolated-bins/gaebokchi-epic016`, SHA-256 `017ae27b30cfc5b9aaa2b2e9ddd8b84665408706b9001f4c66a75c79a2eb80e1`, `version --json` advertising `read_schemas[]` `gaebokchi.usage-snapshot/v1` with `target: "none"`, `class: "read_with_effect"`, `effects: ["provider-network"]`, 4 static `errors[]` for exits `1`/`2`/`130`/`143`, `period`/`reset_at` rows, and unconditional `AQUARIUM_CONTEXT` + `DOLGORAE_ACTOR_TOKEN` stripping per R5-20), alongside isolated `v0.1.1` (`8c06acf2`, SHA-256 `9fb792b52a1de7a5de87546811911546a805f05c900a870d9ca640bac62433ff`). Gate K4 satisfied; opening Phase 3 (`Gul E25` and `E25-T2` INIT-04 acceptance). |
| 2026-12-08 | Completed Phase 3 (`Gul E25` and `INIT-04` acceptance): delivered `E25-T1` (`d9f1859`), `E25-T2` (`a363b15`), whole-Epic validation remediation (`ecb1abf`, preserving Sanho Watch notices across consecutive/overlapping refreshes and restarting Watch on Docs sync Retry), and re-bound live acceptance evidence (`bce39ef`, 0 production diffs from `ecb1abf`). Authoritative multi-surface live acceptance (`494.526s`, `9/9` scenario groups passed, `cleanup 0/0/0`, `5/5` protected user directories unchanged, native `Candidate.app AX` + headed Chrome 158 `390x844` remote and `1440x900` desktop passed, `physical_handset: "unverified"`) promoted to [Promoted E25-T2 evidence](../../evidence/aquarium/E25-T2/external-handoff/2a9930ff7394ee0a2f9c122b1823ddac5c1ef0afa97d5da313b62afdd7dee069/manifest.json) (`sha256:733895af3bfcaae9e615e65d0eea19577f4d5a9f7623f32f77b3721002027c6a`). Final assembled Epic validation on `bce39ef` passed full serial `make test` (`13m46s`, 275 Bun tests across 49 files, all Go `-race` packages, reproducible checked bundle, API check, and browser E2E), pinned Gate K4 5-binary Go `-race` suite (`72` PASS, `0` skips), `bash scripts/check-sot.sh && node scripts/test-sot.mjs`, `git --no-pager diff --check`, `test/acceptance/init04/run.py --verify`, and Herdr `claude-opus-5-5 --effort high` whole-Epic review (`APPROVE`, `0` P0/P1/P2). Marking `E25` and `INIT-04` `Completed` (`Active Initiative: None`, `Next: E26-T1`). |
