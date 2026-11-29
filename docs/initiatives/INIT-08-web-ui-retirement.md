# INIT-08: Web UI retirement

| Field | Value |
| --- | --- |
| Order | 8 of 8 |
| Status | Planned |
| Package | Gul E32 (preparation, ending with the Gul release) → Haeryong EPIC-015; Sorage EPIC-027 → Gul E33 (integration and verification) |
| Acceptance Task | Gul E33-T1 |
| Index | [Initiatives](README.md) |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md), Section 4.9 |

## 1. Capability

1. Sorage and Haeryong are used only through Gul, local and remote.
2. Sorage's Web UI, Haeryong's trusted web UI with Browser Connect pairing,
   and the Haeryong Companion are removed by their owners, and no journey
   needs them.
3. Gul's Library includes Haeryong's EPIC-012 wiki-manager surfaces.
4. Upgrading Sorage to v0.2.0 and Haeryong to its retired-UI build keeps every
   Gul journey working.

## 2. Members

| Repository | Epic | Phase | Role | Registered by |
| --- | --- | --- | --- | --- |
| Gul | E32 Prepare the web UI retirement and the Gul release: E32-T1 Haeryong screen package refresh with the EPIC-012 surfaces, and the R2-05/R3-05 answer; E32-T2 parity preflights for Haeryong and Sorage; E32-T3 the Gul release through `$aquarium:release-handler` | Preparation | Consumer | Gul plan registration (amended for D40–D46) |
| Haeryong | EPIC-015 retirement: TASK-015-05 assembled cockpit profile with a real Gul shell (its first Task, run against the E32 release); TASK-015-01 browser-driven verification moved off the trusted UI; TASK-015-02 trusted UI serving, Browser Connect pairing and browser-only configuration removed; TASK-015-03 Companion retired and screens handed to Gul; TASK-015-04 headless release qualified through a real Gul release | Tool | Producer | haeryong `c55db15` |
| Sorage | EPIC-027 Web UI retirement (intended v0.2.0): TASK-184 parity evidence, ADR-0043 and client obligations; TASK-185 `sorage web` removed; TASK-186 source and build removed; TASK-187 journeys re-homed; TASK-188 v0.2.0 qualification and upgrade drill | Tool | Producer | sorage `491fffc` |
| Gul | E33 Accept Gul-only use: E33-T1 INIT-08 acceptance | Integration and verification | Consumer, acceptance | Gul plan registration (amended for D40–D46) |

## 3. Order and gates

1. [Non-member predecessor] Haeryong EPIC-012, the provider-neutral wiki
   manager through Dolgorae. It depends on EPIC-014 (INIT-02), so Haeryong may
   run it during INIT-03..INIT-07, where Haeryong has no member Epic (D44).
   Haeryong's order is EPIC-013, EPIC-014, EPIC-012, EPIC-015 (D21).
2. Gul E32. Entry: INIT-07 Completed and gate K8: Haeryong EPIC-012
   complete. E32 ends with the Gul release (E32-T3).
3. Tool Epics, which may overlap if Master chooses: Haeryong EPIC-015, whose
   own preflight and TASK-015-05 renderer gate run against the E32 release;
   Sorage EPIC-027, whose gate is EPIC-026 complete and Master's record that
   Gul ships Handoff and Memo parity (E29-T3, E32-T2).
4. Gul E33. Gate K9: Haeryong EPIC-015 and Sorage EPIC-027 complete.

Decisions: D15, D18, D21, D39, D45, D46. External members: none.

## 4. Entry criteria

- INIT-07 is Completed.
- Master authorizes INIT-08, and separately authorizes the Gul release of
  E32-T3 through its release workflow.
- Haeryong EPIC-012 is Completed, with a consumable screen build that
  includes its surfaces.

## 5. Acceptance

### 5.1 E32 exit: refresh, preflights and the release

- E32-T1 mounts the delivered Haeryong screen build that includes the EPIC-012
  surfaces, pinned by version and digest, and records Master's answer to
  R2-05/R3-05 (specification item 11): whether a Gul Task receives
  Haeryong's screen source at TASK-015-03, or it stays a deferred obligation.
- E32-T2 runs the parity preflight Haeryong's EPIC-015 defines against the
  release candidate: Library, search and Reader; Review and Notes; import and
  download; Drafts and Maintenance; the EPIC-012 wiki-manager surfaces;
  Settings; Lifecycle. Each is Pass, Fail or Indeterminate, with evidence. It
  repeats the INIT-06 Handoff and Memo journeys for Sorage. The records go to
  both tools; a Fail or Indeterminate keeps Haeryong's TASK-015-01 from
  starting under Haeryong's own rule.
- E32-T3 produces the Gul release through `$aquarium:release-handler`, with
  local directory import and file download covered (TASK-015-03 waits for
  them), and records its identity for both tools.

### 5.2 E33-T1 environment

- Gul: the E32 release, or an E33 candidate from the same release line, with
  isolated data directory and port.
- Sorage v0.2.0 (the delivered EPIC-027 build), pinned, with an isolated home
  migrated from a v0.1.7 home.
- Haeryong's delivered EPIC-015 build without its web UI or Companion,
  pinned, with an isolated profile migrated from the EPIC-014 build.
- A remote phone browser and Gul.app. No real `~/.sorage` or Haeryong
  profile.

### 5.3 E33-T1 scenarios

1. **Upgrades.** Upgrade the isolated Sorage home from v0.1.7 to v0.2.0 and
   the Haeryong profile from the EPIC-014 build to the EPIC-015 build.
   Expected: Gul re-reads identities, shows both compatible, and every
   INIT-06 and INIT-02 journey still passes.
2. **Sorage only through Gul.** Run every INIT-06 scenario. Expected: pass,
   with the former Web UI routes absent (`sorage web` gone).
3. **Haeryong only through Gul.** Run every INIT-02 scenario and the
   EPIC-012 wiki-manager journeys, local and remote. Expected: pass, with the
   trusted UI routes, Browser Connect pairing and the Companion absent.
4. **Local intake without the Companion.** Import a directory and download a
   file in Gul.app. Expected: pass through Gul's native dialogs.
5. **Removed surfaces stay removed.** Request each removed web route and the
   pairing endpoint directly. Expected: absent, and no Gul journey calls them.

### 5.4 Negative, security and privacy checks at the remote boundary

All INIT-02 and INIT-06 remote-boundary checks repeat on the upgraded builds.
No interim owner bearer remains usable after pairing is removed.

### 5.5 Absence, busy and incompatibility states

Stop each daemon and register a pre-upgrade identity against the upgraded
home. Expected: unavailable or incompatible, only in that tool's area.

### 5.6 Evidence

All pinned identities, the Gul release identity, the parity preflight
records, upgrade logs, per-scenario results and redacted logs, kept in Gul.

## 6. Completion criteria

INIT-08 completes when Gul E32, Haeryong EPIC-015, Sorage EPIC-027 and Gul
E33 are Completed and E33-T1 has passed (D44). With it, the cockpit
Initiatives are complete.

## 7. Open decisions and risks

- **R2-05/R3-05, specification item 11 (deferred Master question).** Who
  receives Haeryong's screen source at TASK-015-03: a Gul Task after E21, or a
  deferred obligation. Recorded here by D45; E32-T1 records the answer.
- **Release authority.** E32-T3 needs Master's release authorization, and
  E18-T1's release-scope rule (D24) must say which Tasks that release counts.
- **Coordination note: Haeryong's plan.** It still records TASK-015-05 as
  paired with the earlier Gul E21-T6 against an E21 build (D39). Under D45
  the gate runs inside EPIC-015 against the E32 release. Gul does not change
  it (D41); the coordinator has Haeryong correct it in its own amend.
- **Refreshed screen build.** Haeryong publishes no screen build after
  TASK-015-03. Whether EPIC-012 delivers a consumable screen build with its
  surfaces is not established in Haeryong's plan; K8 needs one.
- **Handoff compose (specification item 14)** decides whether Sorage's
  retirement removes or re-homes those journeys (Sorage TASK-184, TASK-187).

## 8. Coordination

- At E32 start: a notice to Haeryong that K8 is satisfied and which screen
  build Gul mounts, at Master's direction.
- At Haeryong EPIC-015 start, after E32 is complete: a Handoff to Haeryong
  with INIT-08, D45's rule that TASK-015-05 runs inside EPIC-015 against the
  E32 release, the release identity, the E32-T2 preflight record, and
  Master's answer to item 11 if given.
- At Sorage EPIC-027 start: a Handoff to Sorage with INIT-08, the INIT-06
  parity record and the E32-T2 Sorage preflight, the release identity,
  scenarios 2 and 1, and the request for the delivered v0.2.0 identity.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Registered under D40–D46 |
