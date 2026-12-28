# Gul: Cockpit Initiatives

| Field | Value |
| --- | --- |
| Role | Index, model, rules and registry of the cockpit Initiatives (D40) |
| Status | Registered on 2026-11-29 under D40–D46; amended on 2026-12-18 under D53–D55 to register standalone Gul Epic `E34` (`E34-T1`..`E34-T5`, Gate K10) between INIT-06 and INIT-07 outside Initiatives and amend INIT-08 for Gul Single-UI Ownership; amended on 2026-12-22 under D45 to register standalone Gul Epic `E35` (`E35-T1`..`E35-T5`, [Test Optimization](../todo/GUL-TEST-OPTIMIZATION.md)) outside Initiatives between Completed INIT-07 and Planned INIT-08; amended on 2026-12-28 under D45 to register standalone Gul Epic `E36` (`E36-T1`, [Sorage v0.2.0 Re-Pin](../todo/GUL-SORAGE-V020-REPIN.md)) as `Completed` outside Initiatives after Completed INIT-08 ahead of official `Gul v0.1.1`. All eight cockpit Initiatives (`INIT-01`..`INIT-08`) and standalone Gul Epics `E34`, `E35`, and `E36` are Completed: INIT-01 on 2026-12-02 (`2e5235a3`, [E19-T2 evidence](../../evidence/aquarium/E19-T2/external-handoff/c4752d5b85675c5732dfdb5b2a173a47c3e31e6f3ee1e02721d102a04b810cc2/manifest.json)); INIT-02 on 2026-12-04 (`4504bfa9`, [E21-T5 evidence](../../evidence/aquarium/E21-T5/external-handoff/9c3a9ebcf6bd3d1cf182fd03f357f0357e7a7035b9d1308d6d4b28d308c37613/manifest.json)); INIT-03 on 2026-12-08 (`5ebdd13`, [E23-T4 evidence](../../evidence/aquarium/E23-T4/external-handoff/7661e9ef29a444f0e6ff929d51a7785bca70507eb91c809cbdf747f91e0e6d23/manifest.json)); INIT-04 on 2026-12-08 (`bce39ef`, [E25-T2 evidence](../../evidence/aquarium/E25-T2/external-handoff/2a9930ff7394ee0a2f9c122b1823ddac5c1ef0afa97d5da313b62afdd7dee069/manifest.json)); INIT-05 on 2026-12-16 (`8f63bef`, [E27-T5 evidence](../../evidence/aquarium/E27-T5/external-handoff/89a160a5a352c8726fd3416dac9b1049808ac0e8640b148d0c0d8eb4059f9ee6/manifest.json)); INIT-06 on 2026-12-17 (`394c175`, [E29-T3 evidence](../../evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/manifest.json)); standalone Gul Epic `E34` on 2026-12-21 ([E34-T5 evidence](../../evidence/aquarium/E34-T5/manifest.json), `c4a3de20` / `5e61321`); INIT-07 on 2026-12-22 (`e0de99b` / `e6ca5bc` / `5013cb2`, [E31-T2 evidence](../../evidence/aquarium/E31-T2/manifest.json)); standalone Gul Epic `E35` on 2026-12-23 (`6acad8a..be603b4`); and INIT-08 on 2026-12-26 after E33-T1 acceptance on Gate K9 (`ae704801` / `001d2ba7`, [E33-T1 evidence](../../evidence/aquarium/E33-T1/manifest.json), local Option B boundaries); and standalone Gul Epic `E36` on 2026-12-28 (`f9d94cd`, `make test` `511.1s`, `make test-deploy` `192.3s`, live UDS `3.90s`, Master accepted) |
| Authority | This directory owns Initiative membership, order, entry and completion criteria, acceptance scenarios and coordination. Each repository's roadmap owns its Epic and Task identity, status and lifecycle; Gul's [roadmap](../roadmap.md) owns the Gul Epics and their acceptance Tasks |
| Interfaces | [Aquarium interface set v1](../aquarium-interfaces/README.md) (Rev 1.7.0, I6 v2, D53–D56); decisions in its Appendix A |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md); [Overhaul](../todo/GUL-OVERHAUL.md) (standalone `E34`); [Test Optimization](../todo/GUL-TEST-OPTIMIZATION.md) (standalone `E35`); [Sorage v0.2.0 Re-Pin](../todo/GUL-SORAGE-V020-REPIN.md) (standalone `E36`) |
| Active Initiative | None (all 8 cockpit Initiatives `INIT-01`..`INIT-08` Completed; `INIT-08` archived in §10.8 on 2026-12-26 under Option B local boundaries) |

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

1. **Home and lifecycle retirement (D40, amended by D56).** Initiatives live
   here: this index (`README.md`) and one standalone plan file
   `INIT-<nn>-<slug>.md` for each `Planned` or `Active` Initiative. Once an
   Initiative is `Completed` and accepted, its acceptance pins, promoted
   evidence manifest links, Handoff IDs, and settled decisions are archived
   in [Section 10](#10-completed-initiative-archive) (alongside
   [roadmap](../roadmap.md) gates K1–K10 and [Cockpit](../todo/GUL-COCKPIT.md)
   Sections 9–10), and its standalone `INIT-<nn>-<slug>.md` file is retired.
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
6. **Order (D43, amended by D53, `E35`, and `E36` registrations).** Gul's
   Initiative-owned cockpit Epics E18..E33 retain their permanent IDs and
   eight-Initiative order (`INIT-01`..`INIT-08`). Standalone Gul Epic `E34`
   (outside Initiatives, rule 8) executed between `INIT-06` (`E29`) and
   `INIT-07` (`E30`), standalone Gul Epic `E35` (outside Initiatives, rule 8)
   executed between `INIT-07` (`E31`) and `INIT-08` (`E32`), and standalone Gul
   Epic `E36` (outside Initiatives, rule 8) executed after Completed `INIT-08`
   (`E33`), so roadmap execution order is
   `E18 → … → E29 → E34 → E30 → E31 → E35 → E32 → E33 → E36`.
7. **Linear Initiatives (D44).**
   - One Initiative is active at a time, and Initiatives run in registry
     order.
   - An Initiative completes only when every member Epic is complete and its
     acceptance Task has passed. There is no partial "capability accepted"
     state.
   - While an Initiative's tool Epics run, Gul has no active cockpit Epic.
   - A repository with no member Epic in the active Initiative may do other,
     unrelated work at Master's direction.
8. **Outside every Initiative (D45, amended by D53, `E35`, and `E36` registrations).**
   Sorage TASK-176 (the revise JSON-`path` API-004 correction) may be scheduled
   by Master at any time; it must be complete before Sorage EPIC-026 enters.
   Dolgorae EPIC-037 (optional) belongs to no Initiative. Haeryong `EPIC-017`
   (`ff385c1`) and `EPIC-018` (`431e5bab`), Gul standalone Epic **`E34`**
   (`E34-T1`..`E34-T5`, [Overhaul](../todo/GUL-OVERHAUL.md), Completed between
   `INIT-06` and `INIT-07`), Gul standalone Epic **`E35`**
   (`E35-T1`..`E35-T5`, [Test Optimization](../todo/GUL-TEST-OPTIMIZATION.md),
   Completed between `INIT-07` and `INIT-08` with zero external tool gate), and
   Gul standalone Epic **`E36`** (`E36-T1`,
   [Sorage v0.2.0 Re-Pin](../todo/GUL-SORAGE-V020-REPIN.md), Completed after
   `INIT-08` against released `sorage v0.2.0` ahead of official
   `Gul v0.1.1`) belong to no Initiative: each executes while
   `Active Initiative: None`, creating no D44 conflict and leaving
   `INIT-01`..`INIT-08` intact.
9. **Safety.** No Initiative step mutates the real `~/.dolgorae`,
   `~/Library/Application Support/Gul`, `~/.sorage`, `~/.haepari`, a
   Haeryong profile, or any worktree's `.podway/runtime`, `.gaori/` or
   `.mulgae/` state. Installation, release, publication, live-account runs,
   Handoff sends, staging, commits and pushes each keep their own
   authorization; an active Initiative grants none of them.

## 3. Registry

| Order | Initiative | Gul preparation | Tool Epics | Gul integration and verification | Acceptance | Status |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | [INIT-01 Cockpit foundation](#101-init-01-cockpit-foundation) | E18 | Dolgorae EPIC-036 | E19 | E19-T2 | Completed |
| 2 | [INIT-02 Library](#102-init-02-library) | E20 | Haeryong EPIC-014 | E21 | E21-T5 | Completed |
| 3 | [INIT-03 Workflows and Checks](#103-init-03-workflows-and-checks) | E22 | Podway PANEL; Gaori LIVEM → Gaori OBSRV; `irootkernel/aquarium` four-host Gaori dual-read update (external, AGY/Claude/Codex/ZCode), which Gaori's OBSRV cutover waits on | E23 | E23-T4 | Completed |
| 4 | [INIT-04 Docs sync and Usage](#104-init-04-docs-sync-and-usage) | E24 | Sanho EPIC-004; Gaebokchi EPIC-016 | E25 | E25-T2 | Completed |
| 5 | [INIT-05 Resources and Reviews](#105-init-05-resources-and-reviews) | E26 | Haepari EPIC-011; Mulgae EPIC-021 → Mulgae EPIC-022 | E27 | E27-T5 | Completed |
| 6 | [INIT-06 Handoffs and Memos](#106-init-06-handoffs-and-memos) | E28 | Sorage EPIC-026 | E29 | E29-T3 | Completed |
| 7 | [INIT-07 Cross-tool correlation](#107-init-07-cross-tool-correlation) | E30 | Podway XREFS (Completed `v0.2.20`); Gaori CTXRF; Sorage EPIC-028 | E31 | E31-T2 | Completed |
| 8 | [INIT-08 Web UI retirement](#108-init-08-web-ui-retirement) | E32 (ends with the Gul release) | Haeryong EPIC-015; Sorage EPIC-027 | E33 | E33-T1 | Completed |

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
| INIT-07 | E30 (`E30-T1`..`E30-T4`) prepares isolated packets, builds the correlation graph with bounded selection-time reverse by-ref resolution, and delivers unified-design-system cross-links (`E34`) over real delivered refs from five tools (Dolgorae `v0.2.0`, Podway `v0.2.20` `XREFS`, Mulgae `EPIC-022`, Haeryong Gate K10, Haepari `v0.1.2`), Sanho `application_commit` joins, and reusable fixtures for `Gaori CTXRF` and `Sorage EPIC-028` (D56) | E31 integrates delivered Gaori `CTXRF` and Sorage `EPIC-028` (conditional `SVC-007` re-pin) and verifies the full cockpit correlation chain | Not needed |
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
8. INIT-07: Podway XREFS (member Completed in `v0.2.20` ahead of `E30`, accepted as a Rule 2 and Rule 7 exception under D56) → Gul E30 (`E30-T1`..`E30-T4`) → Gaori CTXRF; Sorage EPIC-028 → Gul E31.
9. [Outside Initiatives (D45)] Gul standalone Epic `E35` (`E35-T1`..`E35-T5`, [Test Optimization](../todo/GUL-TEST-OPTIMIZATION.md), zero external tool gate).
10. INIT-08: [Haeryong EPIC-012, backend API/CLI/schema/manifest only (D53)] →
   Gul E32 → Haeryong EPIC-015; Sorage EPIC-027 → Gul E33.
11. [Outside Initiatives (D45)] Gul standalone Epic `E36` (`E36-T1`, [Sorage v0.2.0 Re-Pin](../todo/GUL-SORAGE-V020-REPIN.md), against released `sorage v0.2.0` ahead of official `Gul v0.1.1`).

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
6. **Complete and archive (D40, D56).** When every member Epic is complete
   and the acceptance Task passed, set the registry status to `Completed`,
   archive the acceptance candidate, promoted evidence manifest link,
   Handoff IDs, and settled Section 7 decisions in
   [Section 10](#10-completed-initiative-archive), retire the standalone
   `INIT-<nn>-<slug>.md` plan file, and move to the next Initiative.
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
| E26-T2 | E30-T2..T4 (intake, views and E30 qualification under D56); E31-T1 (delivered refs) |
| E26-T3 | E31-T2 |
| E27-T1 | E32-T1 (native Wiki Manager UI under D53); E32-T2 (parity preflights) |
| E27-T2 | E33-T1 |
| None | E30-T1 (graph core & packets, from E18-T9); E32-T3 (Gul release) |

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

## 10. Completed Initiative archive

Completed Initiatives (`INIT-01`..`INIT-07`) retired their standalone plan
files under D56 after archiving their acceptance records, promoted evidence
manifests, producer registration/Handoff coordinates, and settled Section 7
decisions below (full per-Task logs live in [Cockpit Section 9](../todo/GUL-COCKPIT.md#9-progress-log),
gate pins live in [roadmap Section 2.3](../roadmap.md#23-cockpit-gates-registered-2026-11-29),
and full pre-retirement Initiative texts — including the Section 5 acceptance
scenario definitions, Section 8 Handoff bodies, and Section 9 logs — are
preserved in Git history at commit `3de32c2` for `INIT-01`..`INIT-06` and at
commit `5013cb2` for `INIT-07`, e.g.
`git show 5013cb2:docs/initiatives/INIT-07-cross-tool-correlation.md`).

### 10.1 INIT-01: Cockpit foundation

- **Members & registration:** Gul `E18` → Dolgorae `EPIC-036` (`Completed` at
  Gate K1 `2e5235a3b9d2d51cb463bee6bbe2ca145b219622`, `Dolgorae v0.2.0` release
  binary SHA-256 `92ec5a5aaf5d6a097ffdfc767faebcb3c42011bc7679d8a127d0a4bd57b0b066`;
  start Handoff skipped under Master's Q4 decision because `EPIC-036` was
  already completed) → Gul `E19` (`E19-T2` acceptance).
- **Settled decisions:** D47 (5-minute injectable step-up window), D48
  (specification item 12 / `R2-06` remote `protected` answer step-up), D49
  (specification item 15 / `R2-26` requirement ownership), specification item
  17 (`R3-17` / `R1-15`: MCP tool results shown to a model count as forwarding
  under D11, so Dolgorae ADR-003 §4 omits `context_refs` from model-facing MCP
  session snapshots), and `R2-02` (8 MiB unpaged `GET /v2/sessions` cap;
  optional `Dolgorae EPIC-037` paging outside Initiatives).
- **Acceptance & promoted evidence (`2026-12-02`):** Phase 4 capture on base
  `42fa0fab9642ec44b7f3f2cace07e6747940e5b6` and assembled `E19` validation on
  `c4827025dc2c51b216d536b7333317ca407bc838` (clean-tree `Gul Candidate.app`
  executable SHA-256
  `7a4c7e07126bec3eb12cfe05e76ab4ec27a1f19edc54efe5b84250ef0c7902a6`,
  `package-manifest.json` SHA-256
  `ec919b238d1f1930107c2d281503e927b720f39cd594a7f75b41ae5eb55bfc06`).
  Promoted manifest:
  [E19-T2 evidence manifest](../../evidence/aquarium/E19-T2/external-handoff/c4752d5b85675c5732dfdb5b2a173a47c3e31e6f3ee1e02721d102a04b810cc2/manifest.json).

### 10.2 INIT-02: Library

- **Members & registration:** Gul `E20` (`E20-T0` D50 Dolgorae runtime opt-out
  `6c33308` + `E20-T1`..`T3`) → [Haeryong `EPIC-013`] → Haeryong `EPIC-014`
  (Sorage Handoff `2b4ad696-36f0-40b7-bf72-d6d0ccc786a0`, Gate K2
  `93391dff79d65f6f696c8c6758d0d7abbe864d09`, closeout `1f612e7d`, binary
  SHA-256 `9e9e92272a10fef2dfcb1c363b7c1a4f3c83687ab5fc18202dc9b51c5804f98d`)
  → Gul `E21` (`E21-T5` acceptance).
- **Settled decisions:** D50 (Dolgorae optional at runtime), specification item
  10 (`R1-01` v1 shared-Tailnet-hostname cookie-scope defense via strict
  `Origin`/`Sec-Fetch-*` checks, subsequently superseded by I6 v2 single-gateway
  opaque-sandbox reverse proxy in standalone `E34` under D53–D55), and
  specification item 13 (`R2-07`: Haeryong manifest marks AI-spending ops with
  `cost: "provider"` and `requires: features.ai`; Gul gates remote AI spending
  via a Mac-local Settings toggle defaulting to `false` under D16).
- **Acceptance & promoted evidence (`2026-12-04`):** Candidate `Gul
  Candidate.app` (`9c3a9ebcf6bd3d1cf182fd03f357f0357e7a7035b9d1308d6d4b28d308c37613`)
  bound to `7e9119ea9eac08f37ed1d3b622fdc3cbee46541c` with assembled validation
  remediation `4504bfa96d62ff2178460262c60f1901c14b5e6c` (zero product/harness
  byte changes). Promoted manifest:
  [E21-T5 live acceptance evidence](../../evidence/aquarium/E21-T5/external-handoff/9c3a9ebcf6bd3d1cf182fd03f357f0357e7a7035b9d1308d6d4b28d308c37613/manifest.json).

### 10.3 INIT-03: Workflows and Checks

- **Members & registration:** Gul `E22` → Podway `PANEL` (registered at podway
  `6de01cc4`, Sorage Handoff `dd5b75a7-822e-41ce-b5c8-014dfea2ae6f`, Completed
  at Gate K3 `761538118a08d7425f807f037f5bd0d38d823f88`, binary SHA-256
  `0526c49568071d3b82412b8e7a28937fdc6b485e765cd3cbbeb6e4d5b63bc727`); Gaori
  `LIVEM` (Sorage Handoff `0d1d6f1b-0d2f-4861-b1a3-1d0f21903a58`, Completed
  `d40634e6`) → Gaori `OBSRV` (registered at gaori `1624abf`, Sorage Handoff
  `ffbbeb9a-e5e3-4103-bd7a-15ec3f46b7fa`, Completed at Gate K3
  `5e0c36b583be151cafc02960c1df9eb833562425`, binary SHA-256
  `1212df7a28bcbf949410691d062966044e6c3192514945c6b1233f1380a85de1`);
  `irootkernel/aquarium` `EPIC-055` four-host Gaori dual-read (Sorage Handoff
  `5d1ada31-f051-4cf7-b7af-2f9daaf6a99f`, Completed `368bf071`) → Gul `E23`
  (`E23-T4` acceptance).
- **Settled decisions:** D51 (Interface Set Rev 1.5.0 `target`, `route`,
  `variants`, post-`PANEL` operator-adopted digest pinning under DF-057, and
  two-area preparation ownership), `R5-01` (static error table precedence over
  Podway native `retryable`), `R2-22` (keyset archive paging), and `R4-19`
  (browser path/failure.file stripping).
- **Acceptance & promoted evidence (`2026-12-08`):** `Gul Candidate.app`
  (`7661e9ef29a444f0e6ff929d51a7785bca70507eb91c809cbdf747f91e0e6d23`) bound to
  `4be26955e03853aeb933de1ab77d7103d02dfda5` with zero production changes
  through `5ebdd13`. Promoted manifest:
  [Promoted E23-T4 evidence](../../evidence/aquarium/E23-T4/external-handoff/7661e9ef29a444f0e6ff929d51a7785bca70507eb91c809cbdf747f91e0e6d23/manifest.json).

### 10.4 INIT-04: Docs sync and Usage

- **Members & registration:** Gul `E24` → Sanho `EPIC-004` (Completed at Gate
  K4 `d3dca29881ed547c9a4a81403863d613aa2582e2`, Sorage Handoff
  `bd5ff87b-51cf-4660-af85-f50d1566ef2b` `completed`, binary SHA-256
  `06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c`);
  [Gaebokchi `EPIC-015` `2e065c0`] → Gaebokchi `EPIC-016` (Completed at Gate K4
  `5b81368c7124c7cdc8535f3e2eec914df79c3de1`, Sorage Handoff
  `cbff6ce4-f12d-435d-9474-f155c458565a` `completed`, binary SHA-256
  `017ae27b30cfc5b9aaa2b2e9ddd8b84665408706b9001f4c66a75c79a2eb80e1`) → Gul
  `E25` (`E25-T2` acceptance).
- **Settled decisions:** `R1-23`/`R5-13`/`R5-14` (`observation_reads_hardened:
  true` gating background Sanho polling with `GIT_OPTIONAL_LOCKS=0`), `R5-17`
  (four `siblings_status` wire shapes and lock-timeout backoff), `R2-23`/`R5-22`
  (60 s Gaebokchi deadline and SIGTERM grace snapshot drainage), and `R5-20`
  (Gaebokchi strips `AQUARIUM_CONTEXT` and `DOLGORAE_ACTOR_TOKEN`).
- **Acceptance & promoted evidence (`2026-12-08`):** `Gul Candidate.app`
  (`2a9930ff7394ee0a2f9c122b1823ddac5c1ef0afa97d5da313b62afdd7dee069`) bound to
  `ecb1abfaddf6f2d397ec07040909b8d704721800` with zero production changes
  through `bce39ef`. Promoted manifest:
  [Promoted E25-T2 evidence](../../evidence/aquarium/E25-T2/external-handoff/2a9930ff7394ee0a2f9c122b1823ddac5c1ef0afa97d5da313b62afdd7dee069/manifest.json).

### 10.5 INIT-05: Resources and Reviews

- **Members & registration:** Gul `E26` → Haepari `EPIC-011` (Sorage Handoff
  `b8d2923b-92e6-44cb-ba2b-2e6c23811c8f` `completed`, released as `Haepari
  v0.1.2` `ddea3fcc4b15371af27aa311af45973462beb067`, binary SHA-256
  `cfd557f6182adcc11bba7e1f132b934aa22363c0c3b37f81937d323a68db4cc5`);
  [Mulgae `EPIC-020` `f44da08`] → Mulgae `EPIC-021` (`e29db950`, Sorage Handoff
  `23640119-ec1b-4dcf-aa6a-365d98ab9a1b` `completed`) → Mulgae `EPIC-022`
  (entered after `Haepari v0.1.2` under D46; Completed at Gate K5
  `f7032f490c7ca34f9421efde1ad66be18ef5f466`, Sorage Handoff
  `39c47b98-b3a3-4a53-abf3-f9f0c2d15578` `completed`, binary SHA-256
  `b753b681a2b0cb384d55f96877836285ebc919efef08d629211eee9702d956d0`) → Gul
  `E27` (`E27-T5` acceptance).
- **Settled decisions:** D52 (Interface Set Rev 1.5.1, closing specification
  item 1 / Haepari Q7 two-environment boundary: operator registers system
  Haepari in production Settings while all automated tests and acceptance runs
  use isolated temporary `HAEPARI_HOME` roots; §2.3 `R1-40` `action_class:
  "unavailable"` mapping; §9 Mulgae `PATH`), `R1-36` (`haepari.envelope/v1`
  `changes.wait`), `R1-26`/`R1-28` (Haepari `TASK-046`/`047` carrier bounds),
  and `R4-01`/`R4-09`/`R4-14`/`R1-37` (`attribution=1`, `active=1`, 54-kind
  event allowlist, and `aq:haepari:lock-request:*` stripping).
- **Acceptance & promoted evidence (`2026-12-16`):** `Gul Candidate.app`
  (`89a160a5a352c8726fd3416dac9b1049808ac0e8640b148d0c0d8eb4059f9ee6`) bound to
  `163ae103c35420143d8c892b9ad39a3de71cd669` with zero production changes
  through `8f63bef`. Promoted manifest:
  [Promoted E27-T5 evidence](../../evidence/aquarium/E27-T5/external-handoff/89a160a5a352c8726fd3416dac9b1049808ac0e8640b148d0c0d8eb4059f9ee6/manifest.json).

### 10.6 INIT-06: Handoffs and Memos

- **Members & registration:** Gul `E28` → [Sorage `EPIC-025` `a514eb4` /
  `v0.1.6` and standalone `TASK-176` `1e76730`] → Sorage `EPIC-026` (registered
  at sorage `a053dfd`, Completed at Gate K6 `e6e8c312eab0a6a1e2418de982a38deeb0e0cb0e`,
  Sorage Handoff `cc390dc3-a0a5-4910-81be-fff863a47d94` `completed`, isolated
  `sorage-epic026` binary SHA-256
  `1ee60019e3ecc781985eec30134c861ffb74d916eeed920fba0f1888dc86c2e1`) → Gul
  `E29` (`E29-T3` parity gate and acceptance).
- **Settled decisions:** Specification item 14 (`R2-10`, `R3-03`) Option A
  (`2026-12-16`: Handoff compose/upload `WEB-007`, `WEB-008`, `WEB-019` retire
  with Sorage's Web UI under CLI/MCP/agent `sorage send` / `handoff_send`,
  keeping D16 unchanged), `R2-12` (Gate K6 bearer-free UDS `<SORAGE_HOME>/run/daemon.sock`
  with `0700`/`0600` + Darwin `LOCAL_PEERCRED`), `R2-20` (`REQ-SORAGE-007`
  `sessionStorage` replay-only Memo recovery), and `REQ-SORAGE-008` (read-only
  Channels).
- **Acceptance & promoted evidence (`2026-12-17` / `2026-12-18`):** `Gul
  Candidate.app`
  (`adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da`) bound to
  `bdddc71cc99ce936cb0f79aa33656a5f62333bbb` with zero production changes
  through `394c17510fb75274dfd251e3eca98647781946fe`. Promoted artifacts:
  [E29-T3 manifest](../../evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/manifest.json),
  [Parity Record JSON](../../evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/parity-record.json),
  and [Parity Record Markdown](../../evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/parity-record.md)
  (dispatched to Sorage via Parity Record Handoff
  `734c36bd-3f6f-4125-b548-d7def2b1d5ef`).

### 10.7 INIT-07: Cross-tool correlation

- **Members & registration:** [Podway `XREFS` already Completed in `v0.2.20`
  `d323777460080b2a31f52cf3cbf589067d5f7b78` (`cba95690`), accepted as a Rule
  2/7 exception under D56, isolated packet SHA-256
  `3e4eed85e364b810c5eaefa50cf10fec0ed4919c7637ec2908309735a4451ad5`,
  `contract_manifest_digest` `sha256:313a71b0...`] → Gul `E30` (`E30-T1`..`T4`,
  commits `fff9ed6`, `9a4c90a`, `14400bb`, `7cd172a`, Closeout `3396ad0`,
  [E30-T4 evidence](../../evidence/aquarium/E30-T4/manifest.json)) → Gaori
  `CTXRF` (registered at `1624abf`, Sorage Handoff
  `e1be8b7a-cbf9-4919-8770-189a4c3d8f1c` `completed`, Completed at Gate K7
  `1f81b5d91a3baaa92924f14236fc60f7ca05575f`, clean-archive release binary
  `gaori-ctxrf/gaori` SHA-256
  `45a8ab7770d0b371ef14d4831b273ab0d67d836cd4cdc606fba999f7a5099d63`,
  `capabilities: ["context_refs"]`); Sorage `EPIC-028` (registered at
  `a053dfd`, Sorage Handoff `c23a5110-9da4-4294-8348-8311e0d40cbe` `completed`,
  Completed at Gate K7 `e7be1108e4bf4db96a87cc35f1584646a2562099`, signed
  clean-archive `make package` binary `sorage-epic028/sorage` SHA-256
  `285f951cc7518d8f1f98a668c5658d78b8e061ec739c0353ea8cc6ef7e1b87d4`,
  `SVC-007` OpenAPI 3.1 re-pin
  `sha256:5db6253e93072bdc52ac40e9aabd0b8311b8a02a40d36a52bb792a1670ef940c` with
  unchanged `/aquarium/v1/operations`
  `sha256:81cd77c5fb7f7ee951e402bdc811617f009991447720c54148b55df979e84922`,
  follow-up test-suite stabilization `3fcf9d2`) → Gul `E31` (`E31-T1`
  `aa3ab96`, `E31-T2` `e0de99b`, Closeout `e6ca5bc`, post-acceptance UI polish
  `5013cb2`). Coordinated over Sorage Channel `init-07-co`
  (`534f5339-940a-4961-b3ad-fbc717bcda93`, closed with 9/9 acked,
  `unhandledCount: 0`).
- **Additional clean-archive producer packets:** Dolgorae `2e5235a3`
  (`dolgorae-2e5235a3/dolgorae`, SHA-256
  `5a6e7c780923a2cb0e7f13132ce08f526f38b9cf9d6ba0d8b7f55c2e306880d0`, reporting
  `v0.2.0`), Sanho `v0.2.11` `d3dca298` (`sanho-v0.2.11/sanho`, SHA-256
  `06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c`,
  `observation_reads_hardened: true`), reusing K5/K10 packets for Haepari
  `v0.1.2` (`cfd557f6...`), Mulgae `EPIC-022` (`b753b681...`), and Haeryong
  Gate K10 (`e4033111...`).
- **Settled decisions (D56, Interface Set Rev 1.7.0):** Memory-only 1-hop
  correlation graph with bounded selection-time reverse resolution (`<= 1` read
  per non-Podway inactive tool, `<= 4` uncached Podway `context show` calls per
  selection over active + first-page archived sessions, `0` timer-driven
  inactive domain polls, `0` §6.8 cadence violations); single Gul
  `PublicContextRefs` boundary stripping `aq:haepari:lock-request:*` from all
  local and remote browsers (`R2-09`, `R5-05`, `R3-09`, §11); Gaori `ADR-0026`
  storing `context_refs` in `status.json` outside `status_hash` inputs and in
  `.running.json` with byte-for-byte invariant `summary_sha256` (`R4-21`) and
  >187-byte scoped-id self-ref omission (`R1-27`/`R4-18`); Sorage `ADR-0044`
  persisting explicit JSON/multipart `context_refs` with audit-only
  `Aquarium-Context` (`R1-28`/`SVC-009`), list+detail DTO return, and
  target-only passive `aq:sorage:channel:<uuid>` resolution; Haeryong Gate K10
  Documents/Jobs `?context_ref=` filtering and 0-ref Draft read DTOs joining
  via originating job or published version; Sanho `application_commit` commit
  joins and Usage exclusion; specification item 16 (`R5-11`) closed with
  producer paired `skills/use-*` updates while workflow-level `$aquarium:*`
  propagation stays owned by `irootkernel/aquarium` outside `INIT-07`.
- **Acceptance & promoted evidence (`2026-12-22`):** `Gul Candidate.app`
  (`sha256:da7dc761c9179ba021af32ae78576d48e4e267f3381abf06eb204811ef56cfb6`)
  bound to `aa3ab96f446d73e587f0ea3371fae72723ced18e` (`E31-T2` `e0de99b`,
  Closeout `e6ca5bc`, 8-producer `TestCockpitE31LiveAcceptance` 8/8 PASS 0
  skips across 4 headless viewports `1440x900`/`1280x900`/`834x1194`/`390x844`,
  full serial `make test` PASS 15m 36s, `E30-FB-001`..`003` resolved, honest
  `physical_handset: "unverified"`), followed by live 8-producer interactive
  manual E2E + visual QA across all 9 cockpit areas and post-acceptance UI
  polish (`5013cb2`, 552/552 Bun tests + `make frontend-check` + Go `web`/
  `archtest` PASS). Promoted manifest:
  [E31-T2 evidence manifest](../../evidence/aquarium/E31-T2/manifest.json).

### 10.8 INIT-08: Web UI retirement

- **Members & registration:** [Non-member predecessor: Haeryong `EPIC-012`
  Completed (`0b7a39f`, remediation `090b78e686329cbbeddf3a43e8ac0a5f5dc546ec`;
  Gate K8 isolated clean-archive binary
  `init08-bins/haeryong-epic012/haeryong` `0.1.1-epic012`, SQLite rev `35`,
  SHA-256
  `58cac8de865d04c8fbdd7d115b81adf2d0b80e5384e86c7872aa37a8e9e17c05`,
  `schema.json` `sha256:7ed7e3a1...`, `operation-manifest.json`
  `sha256:5d165efd...` [`223` ops = `+20` `EPIC-012` ops all `remote: false`],
  `response-sensitivity.json` `sha256:0925edb7...`)] → Gul `E32` (`E32-T1`
  `efee198e`, `E32-T2` `6ec333cc` [E32-T2 preflight
  manifest](../../evidence/aquarium/E32-T2/manifest.json), `E32-T3` Option B
  local `v0.1.1` release `4294d861`, Closeout `6126ea19`, post-E32 real
  Haeryong `/rd/` `DraftChannel` handshake fix `5624be70`, pinned
  `init08-bins/gul-e32-release/Gul.app` exe SHA-256 `c32a0c7a...`,
  `package-manifest.json` SHA-256 `45458495...`, `source.dirty: false`) →
  Sorage `EPIC-027` (`TASK-184` `4e83398a` .. `TASK-188` `62c7f270`, Closeout
  `b5da769ab465322d44456c3324269f368de57907`, Sorage Handoff
  `4c6e6b41-661e-4110-bcf5-a6a108458bab` `completed`; isolated signed binary
  `init08-bins/sorage-epic027/sorage` `62c7f270` SHA-256 `5fed19c5...`,
  `codesign --verify --strict` OK, `sorage web`/static/`POST /api/v1/session`/upload
  routes removed, `315/315` test files / `3,363/3,363` tests PASS, updated
  `openapi-v1.json` `sha256:1ff2e45e...` & `/aquarium/v1/operations`
  `sha256:5644910b...` [`71` ops, `39` `remote: true`, `76` `errors[]`]);
  Haeryong `EPIC-015` (`TASK-015-05` `777ff850` on `5624be70`, `TASK-015-01`
  `894529a1`, `TASK-015-02` `30c3f669`, `TASK-015-03` `2ccda545`,
  `TASK-015-04` `07772043`, Closeout
  `c70eec6d1e716e7ada4a202eb64f091534a5dc3b`, Sorage Handoff
  `45b59a17-7bb3-4593-bbde-10813d1d7f03` `completed`; isolated clean-archive
  headless binary `init08-bins/haeryong-epic015/haeryong` `0.2.0-epic015` /
  `07772043`, SQLite rev `36`, `ZERO_WAILS_DESKTOP_DEPS`, SHA-256
  `d3fa9887...`, trusted UI/Browser Connect pairing/Companion `desktop/`/web
  screens retired under D53 with `haeryong-loader-v3` `d310fd58...` retained
  and Option A frozen contracts byte-identical to K8, full Node-free
  `make test` `17m56s` + `make test-deploy` `52m29s` `0 DATA RACE` PASS) →
  Gul `E33` (Gate K9 pin `259a78ea`, `E33-T1` `ae704801`, Closeout `001d2ba7`).
  Coordinated over Sorage Channel `init-08-co`
  (`40214ef3-25f7-4a9e-8f12-2566739fed11`, closed with `27/27` acked,
  `unhandledCount: 0`).
- **Settled decisions & Option B boundaries (`2026-12-25` / `2026-12-26`):**
  Master authorized Option B local settlement across all three repositories
  (local commits and isolated packaged artifacts only; `git push`, Git tags,
  hosted GitHub Releases, and global `/Applications/Gul.app` or tool binary
  installations deferred to separate post-`INIT-08` Master authorization);
  `EPIC-012` Wiki Manager implemented Mac-local only (`remote: false` on all
  20 ops, remote calls fail closed `403`, future Tailscale remote access
  tracked as `E32-FB-001` in [deferred feedback](../deferred-feedback.md));
  Master's 2026-12-26 Owner Disposition retained 6 D16/CLI/MCP-only Haeryong
  sub-items (plus 3 closeout-confirmed CLI/API-only surfaces) outside Gul and
  accepted Haeryong `EPIC-012` exit gate `d480e563` for live LLM runs;
  `E33` closeout recorded `E33-FB-001` (pre-existing Branch B desktop Library
  viewer header contrast) and accepted `DISP-01` (`physical_handset:
  unverified`), `DISP-02` (`appkit_modal_click: unverified`), and `DISP-03`.
- **Acceptance & promoted evidence (`2026-12-26`):** `E33-T1`
  (`ae704801a67a18258a1ddff9e40beb65789ab6ec`, `tree c35d3aee...`) re-pinned
  Gul's Sorage contract to `EPIC-027` (`71` ops), fixed a real macOS 27.0
  WebKit `Referrer-Policy: no-referrer` same-origin `Origin` stripping bug in
  `frontend/src/platform/library-transport.ts`, and passed the isolated
  cross-component `INIT-08` acceptance campaign
  (`TestCockpitE33INIT08Acceptance` `7/7` `-race` `48.2s`, incl. real Gul React
  UI macOS Wails WKWebView `TestInit08WKWebViewLiveHaeryongEPIC015` `15.2s`
  against upgraded headless `haeryong-epic015` without Companion), full
  `make test` (`486.5s`, exit 0), full `make test-deploy` (`183.5s`, exit 0),
  clean-tree post-commit `Gul Candidate.app` (`source.dirty: false`, exe
  SHA-256 `ebf6fbcb...`, `verify-cli-smoke --verify-release` PASS), and
  Whole-Epic Validation (`ee-e33` `11/11`, 0 open findings). Promoted manifest:
  [E33-T1 evidence manifest](../../evidence/aquarium/E33-T1/manifest.json)
  (`sha256:e7fb7d3f9b3c9a53f05fc98b5d686217015f0d3e63befe063ccd30d7b86155df`).
