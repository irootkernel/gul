# INIT-07: Cross-tool correlation

| Field | Value |
| --- | --- |
| Order | 7 of 8 (enters after standalone Gul Epic `E34` under D53) |
| Status | Planned |
| Package | Gul E30 (preparation) → Podway XREFS; Gaori CTXRF; Sorage EPIC-028 → Gul E31 (integration and verification) |
| Acceptance Task | Gul E31-T2 |
| Index | [Initiatives](README.md) |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md), Section 4.8 |

## 1. Capability

1. From the phone, the user follows one piece of work across tools: from a
   Dolgorae session to its Task, its Podway workflow, its Gaori check and its
   Mulgae review, and back.
2. Records that carry refs link in both directions in every completed area,
   keyed by tool scope. Sorage and Haeryong records join where their refs
   exist.
3. A missing or unresolvable ref is no link, never an error; a ref to
   another Dolgorae instance stays unresolved.

## 2. Members

| Repository | Epic | Phase | Role | Registered by |
| --- | --- | --- | --- | --- |
| Gul | E30 Prepare cross-tool correlation: E30-T1 correlation graph over the delivered Dolgorae, Mulgae and Haeryong refs and fixtures of the other native forms; E30-T2 cross-link views | Preparation | Consumer | Gul plan registration (amended for D40–D46) |
| Podway | XREFS Session Correlation Refs: XREFS-001 ADR-0046 through XREFS-006 qualification, including Store generation 17 and refs on `start` | Tool | Producer | podway `723b3312` |
| Gaori | CTXRF Correlation context refs: CTXRF-001 refs intake; CTXRF-002 `runs list --context-ref` and refs in reads, closing the Epic | Tool | Producer | gaori `73202c0` |
| Sorage | EPIC-028 Aquarium correlation references: TASK-189 ADR-0044 through TASK-193 qualification drills | Tool | Producer | sorage `491fffc` |
| Gul | E31 Integrate delivered refs: E31-T1 delivered refs in every area; E31-T2 assembled and INIT-07 acceptance | Integration and verification | Consumer, acceptance | Gul plan registration (amended for D40–D46) |

Already complete from earlier Initiatives and used here: Dolgorae EPIC-036
(INIT-01), Mulgae EPIC-021 (INIT-05), and Haeryong correlation-ref recording
(originally introduced in EPIC-014 / INIT-02 and executed in E31 against the
pinned Gate K10 EPIC-017/EPIC-018 Haeryong build after standalone Gul Epic E34
replaces the K2 schema pin).

## 3. Order and gates

1. Gul E30. Entry: INIT-06 Completed and standalone Gul Epic `E34` (`E34-T5`)
   Completed, so cross-link views build directly on Gul's unified design system
   (D53). No new tool Epic is needed: it uses refs already delivered and
   fixtures.
2. Tool Epics, which may overlap if Master chooses: Podway XREFS (after
   Podway PANEL, INIT-03); Gaori CTXRF (after LIVEM and OBSRV, INIT-03);
   Sorage EPIC-028 (after EPIC-026, INIT-06; independent of EPIC-027).
3. Gul E31. Gate K7: Podway XREFS, Gaori CTXRF and Sorage EPIC-028 complete,
   with Dolgorae EPIC-036 and Mulgae EPIC-021, the D35 minimum chain, already
   complete.

Decisions: D10–D13, D25, D35, D37, D46. External members: none.

## 4. Entry criteria

- INIT-06 is Completed and standalone Gul Epic `E34` (`E34-T5`) is Completed (D53).
- Master authorizes INIT-07.

## 5. Acceptance (E31-T2)

### 5.1 Environment

- Gul: the E31 candidate with isolated data directory and port. E30 has
  already passed scenarios 4–5 and the Dolgorae–Mulgae part of scenarios 1–2.
- Pinned delivered builds, each in an isolated home, repository or worktree:
  Dolgorae (EPIC-036), Podway (XREFS), Gaori (CTXRF), Mulgae (EPIC-021),
  Sorage (EPIC-028), and Haeryong (Gate K10 `EPIC-017`/`EPIC-018` build pinned
  by `E34`, preserving `EPIC-014` correlation-ref recording).
- One fixture repository with one worktree in which a Dolgorae session runs a
  Task through a Podway workflow, a Gaori check and a Mulgae review, each
  started by its own tool with the refs it receives. Providers are scripted;
  live accounts need separate authorization.
- A remote phone browser and Gul.app.

### 5.2 Scenarios

1. **Forward chain.** Open the Dolgorae session. Expected: links to its Task,
   the Podway session, the Gaori run and the Mulgae review, each resolved
   through the owning tool's ref read.
2. **Backward chain.** Start from the Mulgae review. Expected: links back to
   the Gaori run, the Podway session and the Dolgorae session.
3. **Joining tools.** Create a Sorage Handoff and a Haeryong record that carry
   the session's refs. Expected: both link from and to the session.
4. **Missing ref.** Run a Gaori check without refs. Expected: no link, no
   error, and the rest of the chain intact.
5. **Other instance.** Use a ref that names a second Dolgorae instance.
   Expected: unresolved, shown as a normal state.
6. **Filters.** Filter Dolgorae sessions by Workspace and by a Podway ref.
   Expected: the session appears; others do not.
7. **Bounds.** Start work with 14 explicit refs plus ambient refs. Expected:
   each tool keeps its own bound (Dolgorae's two own refs and at most 14
   others; Mulgae's 14 explicit refs) and drops overflow with one diagnostic.

### 5.3 Negative, security and privacy checks at the remote boundary

- Refs that contain handles stay on the Mac side; foreign refs carrying
  handles are withheld from the remote projection (Podway R5-05).
- No ref enters an idempotency key, a digest or a model prompt (D11); raw
  paths are never refs (D12).
- Lineage appears only as the owning tool returns it.

### 5.4 Absence, busy and incompatibility states

Remove each tool in turn. Expected: its links disappear and its area is
unavailable; the remaining links still resolve.

### 5.5 Evidence

All pinned identities, the Gul candidate commit, per-scenario link captures
and redacted logs, kept in Gul.

## 6. Completion criteria

INIT-07 completes when Gul E30, Podway XREFS, Gaori CTXRF, Sorage EPIC-028 and
Gul E31 are Completed and E31-T2 has passed (D44).

## 7. Open decisions and risks

- Specification item 16 (R5-11): who owns the skills that pass explicit refs
  (E30-T1).
- Specification item 17: whether a tool result shown to a model counts as
  forwarded (Dolgorae TASK-137, settled in INIT-01). R1-28 and R1-15 sit with
  E19-T1 in INIT-01.
- Gaori R4-21: whether attribution may change the bytes `summary_sha256`
  covers (Master question in Gaori's CTXRF dossier).
- Podway R5-09 and R5-10; Gaori R1-27/R4-18
  (the 187-character native-id limit, which needs agreement with Gul).
- No release is assigned for XREFS, CTXRF or EPIC-028.

## 8. Coordination

- At Podway XREFS start, Gaori CTXRF start and Sorage EPIC-028 start, after
  E30 is complete: a Handoff to each with INIT-07, scenarios 1–7, the bounds
  and handle rules Gul applies, E30's fixtures of that tool's native ref
  forms, and the request for the delivered version.
- Dolgorae, Mulgae and Haeryong deliveries are already pinned; no Handoff.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Registered under D40–D46 |
| 2026-12-18 | Amended under D53: retains Order 7 of 8, enters after standalone Gul Epic `E34` (`E34-T5`) so `E30` cross-link views build on the unified design system and `E31-T2` uses the Gate K10 Haeryong build pinned by `E34` |
