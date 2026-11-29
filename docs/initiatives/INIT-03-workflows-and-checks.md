# INIT-03: Workflows and Checks

| Field | Value |
| --- | --- |
| Order | 3 of 8 |
| Status | Planned |
| Package | Gul E22 (preparation) → Podway PANEL; Gaori LIVEM → Gaori OBSRV; Aquarium plugin dual-read update → Gul E23 (integration and verification) |
| Acceptance Task | Gul E23-T4 |
| Index | [Initiatives](README.md) |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md), Sections 4.1 and 4.4 |

## 1. Capability

1. From the phone, the user sees every worktree of a registered Workspace
   with its Podway state: no session, active session, retained sessions, or
   a store written by another Podway release.
2. For a Podway session, the user sees the graph with the single live cursor
   overlaid, the trace, decisions, rework, goal, blockers, item metadata and
   retained sessions, updated within Podway's polling limits.
3. From the phone, the user sees Gaori check runs per worktree, including a
   run in progress labelled with its liveness and the time Gul observed it,
   and opens a run's evidence summary and failure excerpt on request.
4. Gul never edits a Podway FSM, never starts or cancels a Gaori run, and
   never opens a raw log.
5. Gul reads Podway through its `PANEL` handshake and Gaori through its I4
   envelope.

## 2. Members

| Repository | Epic | Phase | Role | Registered by |
| --- | --- | --- | --- | --- |
| Gul | E22 Prepare Workflows and Checks: E22-T1 Podway adapter on Output v4 with the exact pin (D23); E22-T2 inventory and change marker; E22-T3 Workflow views; E22-T4 Podway qualification; E22-T5 Gaori adapter on today's flat JSON; E22-T6 Checks views on current data | Preparation | Consumer | Gul plan registration (amended for D40–D46) |
| Podway | PANEL Cockpit Read Profile: PANEL-001 ADR-0045 and contracts; PANEL-002 keyset-paged archive list; PANEL-003 read-profile handshake `podway version --json --read-schemas`; PANEL-004 observer consumer contract; PANEL-005 qualification and closeout | Tool | Producer | podway `723b3312` |
| Gaori | LIVEM Live running marker and attempt-bound publication: LIVEM-001..LIVEM-003 | Tool | Producer | gaori `73202c0` |
| Gaori | OBSRV CLI observation profile: OBSRV-001..OBSRV-005 contracts, envelope, `read_schemas`, `runs show`, run-addressed `excerpt`, listing and dual-read source skills; OBSRV-006 cutover of the read commands onto the envelope (Blocked on the plugin update); OBSRV-007 closure | Tool | Producer | gaori `73202c0` |
| aquarium-for-claude | Aquarium plugin dual-read update Epic of its Gaori consumers, assigned by Master; Gaori names it "the Aquarium plugin" and audits `references/tool-catalog.md` and `skills/test-setup/references/profiles.md` | External | Producer | Not registered; Master assigns |
| Gul | E23 Integrate `PANEL` and the Gaori observation profile: E23-T1 `PANEL` switch; E23-T2 Gaori envelope and running marker; E23-T3 Gaori qualification; E23-T4 INIT-03 acceptance | Integration and verification | Consumer, acceptance | Gul plan registration (amended for D40–D46) |

## 3. Order and gates

1. Gul E22. Entry: INIT-02 Completed. It reads the installed Podway with an
   exact contract manifest pin (D23) and the installed Gaori's flat JSON. No
   tool Epic is needed.
2. Tool Epics, which may overlap if Master chooses: Podway PANEL; Gaori LIVEM
   then OBSRV; the external plugin update. Gaori's OBSRV-006 cutover waits
   inside OBSRV for the plugin update and an earlier Gaori release with the
   dual-read source skills, so OBSRV completes after the plugin Epic; that
   is Gaori's internal gate (D3).
3. Gul E23. Gate K3: Podway PANEL, Gaori LIVEM and Gaori OBSRV complete.

Decisions: D1–D5, D16, D23, D38, D46. Non-member predecessors: none.

## 4. Entry criteria

- INIT-02 is Completed.
- Master authorizes INIT-03 and assigns the external member.

## 5. Acceptance (E23-T4)

### 5.1 Environment

- Gul: the E23 candidate with isolated data directory and port. E22 has
  already passed scenarios 2–4 on the installed Podway and the Checks views on
  current Gaori output.
- Podway: the delivered PANEL build, pinned by version and contract manifest
  digest, plus one pre-`PANEL` release for the fallback check. Isolated
  fixture repository with three linked worktrees and a Podway session driven
  through its own CLI, never through Gul.
- Gaori: the delivered OBSRV-006 cutover build, pinned by version and
  `read_schemas`, in an isolated repository with configured commands, plus
  one repository without configuration.
- A remote phone browser and Gul.app.

### 5.2 Scenarios

1. **Handshake switch.** Register the PANEL build. Expected: Gul reads
   `podway version --json --read-schemas`, maps each family to its
   qualified argv, and drops the registered interim read set. Register the
   pre-`PANEL` release: the identity pin applies. Register a binary whose
   handshake is malformed: incompatible (Podway R5-06).
2. **Worktree inventory.** Expected per worktree: one with an active session,
   one idle, one whose retained store was written by another Podway release
   and shows "written by another Podway release" for that worktree only.
3. **Live cursor.** Advance the Podway session through two nodes from the
   CLI. Expected: the phone shows the cursor move after the `status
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
  `remote: false` never reach the phone; absolute paths, including Gaori `failure.file`, stay on the Mac
  (R4-19).
- Gul never opens a `*.raw.log` and never shows `--output-dir` runs (D4).
- Gul selects the Gaori envelope by its exact registered schema value.

### 5.4 Absence, busy and incompatibility states

Remove Podway and then Gaori. Expected: only Workflows or Checks becomes
unavailable; chat, approval, close and history keep working. A busy CLI read
shows busy without a second in-flight process.

### 5.5 Evidence

Pinned Podway and Gaori identities, the Gul candidate commit, per-scenario
results, phone captures and redacted logs, kept in Gul.

## 6. Completion criteria

INIT-03 completes when Gul E22, Podway PANEL, Gaori LIVEM and OBSRV, the
external plugin Epic and Gul E23 are Completed and E23-T4 has passed (D44).

## 7. Open decisions and risks

- R5-01: fifteen Podway codes are natively `retryable: true` outside class
  `retry`; how Podway's published table represents them is not settled and
  was not put to Master (E22-T1, PANEL-001).
- Dossier items R1-21, R5-06, R2-21, R5-07, R2-22, R5-01 (Podway, E22 and
  E23) and R1-16, R1-27, R4-19, R2-24, R4-22, R1-39 (Gaori, E22 and E23).
- Podway DF-057: no read-compatibility class, so an observer that pins a new
  binary sees `WORKSPACE_CONTRACT_MISMATCH` on retained sessions until Podway
  resolves it.
- The external member is not registered in any repository Gul reads, and
  Gaori's plan names only "the Aquarium plugin". Its owner, delivery and
  Master's confirmation are outside Gul.
- Gaori's cutover needs at least two Gaori releases; neither Podway nor Gaori
  has assigned a release.
- The plugin update gates one Task inside Gaori's OBSRV. The Initiative gate
  is "OBSRV complete"; the coordinator tracks the plugin Epic beside it.
- Alternation was considered (index Section 4) and not adopted.

## 8. Coordination

- At Podway PANEL start, after E22 is complete: a Handoff to Podway with
  INIT-03, scenarios 1–4, Gul's reliance on PANEL-004's polling limits and
  sensitivity table, E22's harness on the pinned pre-`PANEL` release, and the
  request for the delivered version and manifest digest.
- At Gaori LIVEM start, and again at OBSRV start: a Handoff to Gaori with
  INIT-03, scenarios 5–8, Gul's envelope selection rule, E22's Checks views on
  the flat output, and the request for the delivered versions.
- External member: Master assigns it; a Handoff to its owner only at Master's
  direction.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Registered under D40–D46 |
