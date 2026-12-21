# Gul: Cockpit Initiatives

| Field | Value |
| --- | --- |
| Role | Index, model, rules and registry of the cockpit Initiatives (D40) |
| Status | Registered on 2026-11-29 under D40–D46; amended on 2026-12-18 under D53–D55 to register standalone Gul Epic `E34` (`E34-T1`..`E34-T5`, Gate K10) between INIT-06 and INIT-07 outside Initiatives and amend INIT-08 for Gul Single-UI Ownership. INIT-01 Completed on 2026-12-02 after E19-T2 acceptance on K1 (`2e5235a3`, [E19-T2 evidence](../../evidence/aquarium/E19-T2/external-handoff/c4752d5b85675c5732dfdb5b2a173a47c3e31e6f3ee1e02721d102a04b810cc2/manifest.json)); INIT-02 Completed on 2026-12-04 after E21-T5 acceptance on K2 (`4504bfa9`, [E21-T5 evidence](../../evidence/aquarium/E21-T5/external-handoff/9c3a9ebcf6bd3d1cf182fd03f357f0357e7a7035b9d1308d6d4b28d308c37613/manifest.json)); INIT-03 Completed on 2026-12-08 after E23-T4 acceptance on K3 (`5ebdd13`, [E23-T4 evidence](../../evidence/aquarium/E23-T4/external-handoff/7661e9ef29a444f0e6ff929d51a7785bca70507eb91c809cbdf747f91e0e6d23/manifest.json)); INIT-04 Completed on 2026-12-08 after E25-T2 acceptance on K4 (`bce39ef`, [E25-T2 evidence](../../evidence/aquarium/E25-T2/external-handoff/2a9930ff7394ee0a2f9c122b1823ddac5c1ef0afa97d5da313b62afdd7dee069/manifest.json)); INIT-05 Completed on 2026-12-16 after E27-T5 acceptance on K5 (`8f63bef`, [E27-T5 evidence](../../evidence/aquarium/E27-T5/external-handoff/89a160a5a352c8726fd3416dac9b1049808ac0e8640b148d0c0d8eb4059f9ee6/manifest.json)); INIT-06 Completed on 2026-12-17 after E29-T3 acceptance on K6 (`394c175`, [E29-T3 evidence](../../evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/manifest.json)); standalone Gul Epic `E34` Completed on 2026-12-21 after E34-T5 acceptance on Gate K10 ([E34-T5 evidence](../../evidence/aquarium/E34-T5/manifest.json)), Whole-Epic Validation (`c4a3de20`), unified `make test` (`5e61321`), and Master Tailscale acceptance |
| Authority | This directory owns Initiative membership, order, entry and completion criteria, acceptance scenarios and coordination. Each repository's roadmap owns its Epic and Task identity, status and lifecycle; Gul's [roadmap](../roadmap.md) owns the Gul Epics and their acceptance Tasks |
| Interfaces | [Aquarium interface set v1](../aquarium-interfaces/README.md) (Rev 1.6.0, I6 v2, D53–D55); decisions in its Appendix A |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md); [Overhaul](../todo/GUL-OVERHAUL.md) (standalone `E34`) |
| Active Initiative | None (INIT-06 Completed on 2026-12-17 and standalone Gul Epic `E34` Completed on 2026-12-21 under D53; ready for INIT-07 activation) |

An Initiative is the level above Epics. It groups whole Epics, in Gul and in
the tool repositories, that together deliver one user-visible capability of
the Aquarium cockpit, and it defines how that capability is verified. Gul
manages every Initiative. Tool repositories record nothing about Initiatives;
they keep their own Epics, Tasks and gates (D41).

## 1. Model

| Term | Meaning |
| --- | --- |
| Initiative | `INIT-<nn>`: a capability, an ordered list of whole member Epics, an acceptance Task, entry and completion criteria |
| Gul preparation Epic | An optional Gul Epic at the start of an Initiative. Gul builds what it can before the tool delivers: adapters against today's installed tool versions or fixtures, the area's views on current or fixture data, contract fixtures and the acceptance harness the tool can test against |
| Tool Epic | An Epic in a tool repository that implements the new or changed tool features. Its Tasks and their order are the tool's business |
| Gul integration and verification Epic | A Gul Epic that connects to delivered tool features, switches from fixtures or legacy surfaces to the delivered contract, and verifies them in Gul. It may cover several tools' Epics. Every Initiative ends with one, and its last Task is the Initiative acceptance |
| External member | A whole Epic outside the nine Aquarium tool repositories, assigned by Master (INIT-03's four-host `irootkernel/aquarium` plugin update) |
| Non-member predecessor | A tool Epic that must complete before a member starts, but delivers nothing the Initiative verifies, such as Haeryong EPIC-013 or Mulgae EPIC-020 |
| Complete | An Epic is Completed in its owning roadmap at an identified commit, and the build Gul pins (exact version, commit or digest) is available to install in an isolated home. A plan, a sibling checkout or an unreleased branch is not a delivery |

## 2. Rules (D40–D46)

1. **Home (D40).** Initiatives live here: this index and one file per
   Initiative, `INIT-<nn>-<slug>.md`.
2. **Gul only (D41).** Only Gul records Initiatives. Initiative files cite
   tool Epic and Task IDs at the commit that registered them. When a tool
   Epic starts, the Gul coordinator sends that repository a Sorage Handoff
   with the Initiative context (each file's Section 8).
3. **Whole Epics only (D46).** An Initiative orders whole Epics and never
   interleaves Tasks of different Epics or repositories. Every gate between
   members names a whole Epic being complete, never a Task: "Haeryong
   EPIC-014 complete", not one of its Tasks. Task-level dependencies inside
   one repository's own Epics stay that repository's business.
4. **Package shape (D46).**
   - An Initiative may start with a Gul preparation Epic. It is omitted where
     Gul has nothing meaningful to prepare, and the Initiative then starts
     with its tool Epic.
   - Tool Epics follow. Tool Epics in different repositories that do not
     depend on each other may overlap if Master chooses.
   - One Gul integration and verification Epic may integrate and verify
     several tools' Epics together.
   - An alternating sequence such as tool, Gul, tool, Gul is allowed inside
     one Initiative when it catches problems earlier.
   - Every Initiative ends with a Gul integration and verification Epic.
   - D23, D27 and D28 early starts are Gul preparation work.
5. **Acceptance (D42).** Each Initiative's acceptance is the last Task of its
   closing Gul integration and verification Epic. It runs a cross-project
   scenario against pinned real tool builds in isolated homes, repositories,
   worktrees and profiles, never on real user state, and its evidence stays
   in Gul. Fakes and fixtures support preparation work; they never satisfy
   an acceptance Task.
6. **Order (D43, amended by D53).** Gul's Initiative-owned cockpit Epics
   E18..E33 retain their permanent IDs and eight-Initiative order (`INIT-01`..
   `INIT-08`). Under D53, standalone Gul Epic `E34` (outside Initiatives, rule
   8) executes between Completed `INIT-06` (`E29`) and Planned `INIT-07`
   (`E30`), so roadmap execution order is
   `E18 → … → E29 → E34 → E30 → E31 → E32 → E33`.
7. **Linear Initiatives (D44).**
   - One Initiative is active at a time, and Initiatives run in registry
     order.
   - An Initiative completes only when every member Epic is complete and its
     acceptance Task has passed. There is no partial "capability accepted"
     state.
   - While an Initiative's tool Epics run, Gul has no active cockpit Epic.
   - A repository with no member Epic in the active Initiative may do other,
     unrelated work at Master's direction.
8. **Outside every Initiative (D45, amended by D53).** Sorage TASK-176 (the
   revise JSON-`path` API-004 correction) may be scheduled by Master at any
   time; it must be complete before Sorage EPIC-026 enters. Dolgorae EPIC-037
   (optional) belongs to no Initiative. Haeryong `EPIC-017` (Completed
   `ff385c1`) and `EPIC-018` (running independently offline in Haeryong) and
   Gul standalone Epic **`E34`** (`E34-T1`..`E34-T5`, [Overhaul](../todo/GUL-OVERHAUL.md),
   consuming Haeryong `EPIC-017`/`EPIC-018` at Gate K10 inside `E34-T4`) belong
   to no Initiative: `E34` executes between Completed `INIT-06` and Planned
   `INIT-07` while no Initiative is active, so it creates no D44 conflict and
   leaves `INIT-01`..`INIT-08` intact.
9. **Safety.** No Initiative step mutates the real `~/.dolgorae`,
   `~/Library/Application Support/Gul`, `~/.sorage`, `~/.haepari`, a
   Haeryong profile, or any worktree's `.podway/runtime`, `.gaori/` or
   `.mulgae/` state. Installation, release, publication, live-account runs,
   Handoff sends, staging, commits and pushes each keep their own
   authorization; an active Initiative grants none of them.

## 3. Registry

| Order | Initiative | Gul preparation | Tool Epics | Gul integration and verification | Acceptance | Status |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | [INIT-01 Cockpit foundation](INIT-01-cockpit-foundation.md) | E18 | Dolgorae EPIC-036 | E19 | E19-T2 | Completed |
| 2 | [INIT-02 Library](INIT-02-library.md) | E20 | Haeryong EPIC-014 | E21 | E21-T5 | Completed |
| 3 | [INIT-03 Workflows and Checks](INIT-03-workflows-and-checks.md) | E22 | Podway PANEL; Gaori LIVEM → Gaori OBSRV; `irootkernel/aquarium` four-host Gaori dual-read update (external, AGY/Claude/Codex/ZCode), which Gaori's OBSRV cutover waits on | E23 | E23-T4 | Completed |
| 4 | [INIT-04 Docs sync and Usage](INIT-04-docs-sync-and-usage.md) | E24 | Sanho EPIC-004; Gaebokchi EPIC-016 | E25 | E25-T2 | Completed |
| 5 | [INIT-05 Resources and Reviews](INIT-05-resources-and-reviews.md) | E26 | Haepari EPIC-011; Mulgae EPIC-021 → Mulgae EPIC-022 | E27 | E27-T5 | Completed |
| 6 | [INIT-06 Handoffs and Memos](INIT-06-handoffs-and-memos.md) | E28 | Sorage EPIC-026 | E29 | E29-T3 | Completed |
| 7 | [INIT-07 Cross-tool correlation](INIT-07-cross-tool-correlation.md) | E30 | Podway XREFS; Gaori CTXRF; Sorage EPIC-028 | E31 | E31-T2 | Planned |
| 8 | [INIT-08 Web UI retirement](INIT-08-web-ui-retirement.md) | E32 (ends with the Gul release) | Haeryong EPIC-015; Sorage EPIC-027 | E33 | E33-T1 | Planned |

A semicolon separates tool Epics that may overlap if Master chooses; an
arrow is a whole-Epic dependency. Initiative status values are `Planned`,
`Active` and `Completed`. Status is bookkeeping derived from the member
roadmaps and the acceptance Task; it never overrides a roadmap.

## 4. Package evaluation

Each Initiative was evaluated against the D46 package rule. No preparation
Epic was dropped: each has work that does not depend on the tool delivery
and that would otherwise surface late. No Initiative needs an alternating
sequence yet.

| Initiative | Preparation Epic kept because | Integration | Alternation |
| --- | --- | --- | --- |
| INIT-01 | E18 is the whole platform, verified on fake tools with Dolgorae unchanged (D32) | E19: one tool | Not needed |
| INIT-02 | E20 decouples the cockpit from mandatory Dolgorae (E20-T0, D50) and builds the shell, viewer-protocol host side and streaming proxy against a fixture renderer before EPIC-014 lands | E21: one tool | Not needed |
| INIT-03 | E22 carries D23 Podway observation against an isolated `podway v0.2.19` build, shared linked-worktree inventory, and the final I4 Gaori adapter and Checks views against reusable contract fixtures (plus `v0.1.20` fail-closed checks) | E23 integrates Podway and Gaori together | Considered: integrating `PANEL` before Gaori's long OBSRV chain would surface Podway issues earlier. Not adopted, because `PANEL` overlaps LIVEM and OBSRV and an extra Gul Epic would only wait; Master may amend |
| INIT-04 | E24 carries D27, D28 and D34 on the installed tools | E25 integrates Sanho and Gaebokchi together | Not needed |
| INIT-05 | E26 builds the final Haepari observer and Mulgae I4 adapters and views on reusable non-normative contract fixtures (`test/acceptance/resources/`, `test/acceptance/reviews/`), paired with env- and SHA-256-gated checks against isolated `haepari v0.1.1` (`cc50d76`, `unavailable` plus test-harness decoder/projection checks) and Mulgae `027e31a` (`v0.1.28-16-g027e31a`, Makefile `RELEASE_VERSION` `v0.1.29`, unreleased; fail-closed `incompatible` checks) | E27 integrates Haepari and both Mulgae Epics together | Not needed: under D46, Mulgae EPIC-022 enters after Haepari EPIC-011 and Mulgae EPIC-021 complete |
| INIT-06 | E28 builds the Handoff and Memo views and the recovery logic on the current `/api/v1` | E29: one tool | Not needed |
| INIT-07 | E30 builds the correlation graph and cross-links directly on top of the unified design system delivered by standalone Gul Epic `E34` (preventing UI rework) | E31 integrates three tools together | Not needed |
| INIT-08 | E32 builds the Gul-native `EPIC-012` Wiki Manager UI (no consumable screen package, D53), runs parity preflights, and cuts the Gul release the tool Epics run against | E33 verifies both retirements together | Not needed |

## 5. Cross-repository linear timeline

Each step runs to completion before the next starts, apart from the overlaps
Master chooses (rule 4). Non-member predecessors are in brackets.

1. INIT-01: Gul E18 → Dolgorae EPIC-036 → Gul E19.
2. INIT-02: Gul E20 → [Haeryong EPIC-013] → Haeryong EPIC-014 → Gul E21.
3. INIT-03: Gul E22 → Podway PANEL; Gaori LIVEM → Gaori OBSRV;
   `irootkernel/aquarium` four-host Gaori dual-read update → Gul E23. The
   four-host plugin update uses the schema names locked by `OBSRV-001`, and
   Gaori's own `OBSRV-006` waits inside `OBSRV` for both that plugin release
   and a prior Gaori release carrying `OBSRV-005`'s dual-read paired skills,
   so `OBSRV` completes only after both; that wait is Gaori's internal gate.
4. INIT-04: Gul E24 → Sanho EPIC-004; [Gaebokchi EPIC-015] → Gaebokchi
   EPIC-016 → Gul E25.
5. INIT-05: Gul E26 → Haepari EPIC-011; [Mulgae EPIC-020, accepted] → Mulgae
   EPIC-021 → Mulgae EPIC-022 (after Haepari EPIC-011) → Gul E27.
6. INIT-06: Gul E28 → [Sorage EPIC-025] → Sorage EPIC-026 → Gul E29.
   Sorage's own roadmap also holds EPIC-026 for its standalone TASK-176; that
   is Sorage's internal dependency, not an Initiative gate.
7. [Outside Initiatives (D45, D53)] Gul standalone Epic `E34`
   (`E34-T1`..`E34-T5`, with `E34-T4` gated on K10: Haeryong `EPIC-017`
   Completed `ff385c1` + `EPIC-018` Completed).
8. INIT-07: Gul E30 → Podway XREFS; Gaori CTXRF; Sorage EPIC-028 → Gul E31.
9. INIT-08: [Haeryong EPIC-012, backend API/CLI/schema/manifest only (D53)] →
   Gul E32 → Haeryong EPIC-015; Sorage EPIC-027 → Gul E33.

## 6. Relationship to repository roadmaps

- Each repository's roadmap owns its Epic and Task identity, status,
  predecessors, release target and lifecycle. An Initiative file cites them
  and never sets them.
- Gul's roadmap registers every Gul Epic and acceptance Task and orders them
  by Initiative. Gul's whole-Epic rule still applies: an Epic never starts
  while another Gul Epic is unfinished.
- A cockpit gate (K0–K10, Gul roadmap Section 2.3) names whole tool Epics and
  is satisfied by their delivered contracts and builds.
- When a tool roadmap and an Initiative file disagree, the tool roadmap wins
  for that tool's lifecycle; the coordinator records the disagreement in the
  Initiative's Section 7 and raises it in the next Handoff. Haeryong's plan,
  registered before D45, still pairs its TASK-015-05 with the earlier Gul
  E21-T6; the coordinator has Haeryong correct it in Haeryong's own amend.
- Amending membership, order, acceptance or criteria needs Master's decision
  and a Gul change to this directory and to Gul's roadmap together.

## 7. How an Initiative-handling skill uses these files

A future skill, in the manner of `$aquarium:epic-handler`, drives one
Initiative at a time. It reads this index and the active Initiative's file
and follows these steps. Each step's authority stays with its owner.

1. **Select.** The active Initiative is the first registry row that is not
   Completed. If another row is Active, stop.
2. **Check entry.** Confirm the file's Section 4 against the member roadmaps
   at their current commits, and record the result in the file's progress
   log. Set the registry status to Active only after Master authorizes the
   Initiative.
3. **Walk the members in order, one whole Epic at a time.**
   - Gul Epic: run it through `$aquarium:epic-handler` in Gul's roadmap
     order. A Gul Epic enters only when the members listed before it are
     complete.
   - Tool Epic: confirm its own predecessors in its roadmap, then send the
     Handoff of Section 8 through `$use-sorage`, with Master's authorization
     for the send. The tool repository runs the Epic under its own workflow.
     The skill observes completion only from that roadmap and the delivered
     build identity.
   - Overlap only tool Epics that the registry marks with a semicolon, and
     only when Master chooses.
4. **Pin.** When a tool Epic is complete, record its exact version, commit or
   digest in the progress log. The integration Epic and its acceptance Task
   use those pins.
5. **Accept.** The closing integration Epic's last Task runs the file's
   Section 5 scenarios.
6. **Complete.** When every member Epic is complete and the acceptance Task
   passed, set the registry status to Completed, record the evidence
   location, and move to the next Initiative.
7. **Report gaps.** A gap found on the way becomes an open item in the file's
   Section 7. It never becomes invented work in a tool repository.

## 8. Earlier Task IDs

The first draft of this registration, never published, used Gul cockpit IDs
E18..E27 in area order. Revision 2 (D43, D46) renumbers them in execution
order. Content, acceptance and review items carried over by phase.

| Earlier ID | New ID |
| --- | --- |
| E18-T1..T8 | E18-T1..T8 |
| E18-T9 | E18-T9 (Workspace anchors, ref parsing); its correlation graph is E30-T1 |
| E18-T10 | E18-T10 (shell and fake-tool check); its INIT-01 acceptance is E19-T2 |
| E19-T1..T4 | E22-T1..T4 |
| E20-T1 | E28-T1 (current API); E29-T1 (service profile switch) |
| E20-T2, E20-T3 | E28-T2, E28-T3 |
| E20-T4, E20-T5 | E29-T2, E29-T3 |
| E21-T1 | E20-T1 (streaming proxy); E21-T1 (adapter and cockpit principal) |
| E21-T2 | E20-T3 (Library frame on fixtures); E21-T2 (published screens) |
| E21-T3 | E20-T2 |
| E21-T4, E21-T5, E21-T6 | E21-T3, E21-T4, E21-T5 |
| E22-T1 | E22-T5 (I4 contract fixtures); E23-T2 (live cutover) |
| E22-T2 | E22-T6 (views); E23-T2 (liveness) |
| E22-T3 | E23-T3 |
| E22-T4 | E23-T1 (`PANEL` switch); E23-T4 (acceptance) |
| E23-T1 | E26-T2 (I4 fixtures; originally v27 CLI); E27-T2 (observation contract) |
| E23-T2, E23-T3, E23-T4 | E26-T4, E27-T4, E27-T5 |
| E24-T1 | E26-T1 (observer fixtures; originally today's socket API); E27-T1 (observer contract) |
| E24-T2, E24-T3 | E26-T3, E27-T3 |
| E25-T1 | E24-T1 (Sanho); E24-T2 (Gaebokchi) |
| E25-T2, E25-T3 | E24-T3, E24-T4 |
| E25-T4 | E25-T1 (handshakes); E25-T2 (acceptance) |
| E26-T1 | E19-T1 |
| E26-T2 | E30-T2 (views); E31-T1 (delivered refs) |
| E26-T3 | E31-T2 |
| E27-T1 | E32-T1 (screen refresh); E32-T2 (parity preflights) |
| E27-T2 | E33-T1 |
| None | E30-T1 (graph, from E18-T9); E32-T3 (Gul release) |

## 9. Open items for the index

1. **Skill bookkeeping.** Where the skill records Initiative status changes,
   and which `Aquarium-Workflow` value its Gul commits carry, are settled when
   Master builds the skill.
2. **Haeryong's plan.** Its TASK-015-05 still pairs with the earlier Gul
   E21-T6 against an E21 build; under D45 it runs inside EPIC-015 against the
   Gul release E32-T3 produces. Haeryong corrects it in its own amend.
3. **Gaori cutover inside OBSRV.** The four-host `irootkernel/aquarium`
   plugin update (AGY, Claude Code, Codex, ZCode) consumes `OBSRV-001`'s
   locked schema names and gates `OBSRV-006` inside Gaori's `OBSRV`. At
   Initiative level only "OBSRV complete" is a gate; the coordinator tracks
   the `irootkernel/aquarium` Epic beside `OBSRV` so `OBSRV` is not left
   waiting unseen.
4. **Mulgae's plan location (resolved).** Mulgae placed its re-audited
   `EPIC-021` and `EPIC-022` dossiers on `main` at `027e31a`
   (`v0.1.28-16-g027e31a`, Makefile `RELEASE_VERSION` `v0.1.29`, unreleased)
   after closing post-`v0.1.28` `EPIC-020` (`f44da08`), and retired branch
   `plan/gul-cockpit`.
