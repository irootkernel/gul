# INIT-05: Resources and Reviews

| Field | Value |
| --- | --- |
| Order | 5 of 8 |
| Status | Planned |
| Package | Gul E26 (preparation) → Haepari EPIC-011; Mulgae EPIC-021 → Mulgae EPIC-022 → Gul E27 (integration and verification) |
| Acceptance Task | Gul E27-T5 |
| Index | [Initiatives](README.md) |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md), Sections 4.5 and 4.6 |

## 1. Capability

1. From the phone, the user sees Haepari's resources, jobs, queue, lock
   holders and waiters, read-only.
2. For a shared VM or the `mulgae-review` lock, the user sees which project
   holds it and which projects wait, without any grant id, lock request id or
   other handle.
3. The user sees each project's Mulgae review runs, their status and finding
   summaries, with the review decision labelled advisory, never an approval.
4. Gul never starts or cancels a review and never changes Haepari state.

## 2. Members

| Repository | Epic | Phase | Role | Registered by |
| --- | --- | --- | --- | --- |
| Gul | E26 Prepare Resources and Reviews: E26-T1 Haepari adapter on today's socket API; E26-T2 Mulgae adapter on the v27 CLI; E26-T3 Resources views; E26-T4 Reviews views | Preparation | Consumer | Gul plan registration (amended for D40–D46) |
| Haepari | EPIC-011 Cockpit observer contract (v0.1.2): TASK-046 contract and attribution decisions through TASK-052 consumer handoff, with TASK-051 qualification including the real-VM loop (D22) | Tool | Producer | haepari `4ba7eac` |
| Mulgae | EPIC-021 Cockpit observation reads and correlation context: TASK-110 decision record through TASK-116 verification, including `--project-root`, `runs list`, `--output aquarium-json` and context refs (at most 14) | Tool | Producer | mulgae `59f8d81` (branch `plan/gul-cockpit`) |
| Mulgae | EPIC-022 Haepari lock attribution: TASK-117 ADR and specification; TASK-118 attribution at admission; TASK-119 qualification with and without the capability | Tool | Producer | mulgae `59f8d81` |
| Gul | E27 Integrate the Haepari and Mulgae observation contracts: E27-T1 Haepari observer contract; E27-T2 Mulgae observation contract; E27-T3 Haepari qualification; E27-T4 Mulgae qualification; E27-T5 INIT-05 acceptance | Integration and verification | Consumer, acceptance | Gul plan registration (amended for D40–D46) |

## 3. Order and gates

1. Gul E26. Entry: INIT-04 Completed. It uses an isolated installation of
   today's Haepari and the installed Mulgae v27 CLI. No tool Epic is needed.
2. Tool Epics: Haepari EPIC-011 and Mulgae EPIC-021 may overlap if Master
   chooses; [non-member predecessor Mulgae EPIC-020, now accepted] precedes
   EPIC-021; Mulgae EPIC-022 follows Haepari EPIC-011, and Mulgae's plan lets
   it start without waiting for the rest of EPIC-021.
3. Gul E27. Gate K5: Haepari EPIC-011, Mulgae EPIC-021 and Mulgae EPIC-022
   complete, and Master's Haepari installation decision.

Decisions: D14, D16, D22, D37, D46. External members: none.

## 4. Entry criteria

- INIT-04 is Completed.
- Master authorizes INIT-05.
- E26 needs no installation decision: it uses an isolated installation.
  Master's answer on which installation Gul binds (specification item 1;
  Haepari Q7) is part of K5, so E27 stays Planned until it is given.

## 5. Acceptance (E27-T5)

### 5.1 Environment

- Gul: the E27 candidate with isolated data directory and port. E26 has
  already passed the views on today's interfaces.
- Haepari: the delivered EPIC-011 build (v0.1.2 or the delivered identity),
  in an isolated installation with an explicit state root and pinned
  `installation_id`; never the shared installation unless Master's decision
  names it and authorizes the run. The real-VM loop stays in Haepari's
  TASK-051; E23-T4 uses resources the isolated installation can grant
  without a real VM unless Master authorizes one.
- Mulgae: the delivered EPIC-021 and EPIC-022 build, pinned by version and
  `read_schemas`, with two isolated projects A and B and scripted review
  providers.
- A remote phone browser and Gul.app.

### 5.2 Scenarios

1. **Lock contention.** Start a review in project A, then in project B, both
   needing `mulgae-review`. Expected: Resources shows project A's ref as
   holder and project B's as waiter, from Mulgae's lock attribution; no
   handle in the response.
2. **Resource contention.** Admit a job in each project against one Haepari
   resource. Expected: holder and waiter projects shown, the queue order as
   Haepari returns it.
3. **Hand-over.** Let A's review finish. Expected: after the change marker
   moves, B becomes holder; Gul re-reads everything on an epoch change.
4. **Reviews.** Open both projects' runs. Expected: status, inspection and
   finding summaries from `--output aquarium-json` with each project root
   supplied by Gul; `omitted_count` shown as unreadable runs; `ci_decision`
   labelled advisory.
5. **Receipts.** Reload after the terminal transition. Expected: verified
   content served from the receipt-keyed cache, not re-polled.
6. **Without capability.** Register a Mulgae build without the Haepari
   capability. Expected: the holder appears as the bare lock holder joined
   to a run row where Mulgae's interim rule allows, otherwise as an
   unattributed holder.

### 5.3 Negative, security and privacy checks at the remote boundary

- Grant ids, lock request ids, request keys and other handles stay on the
  Mac; Haepari event payloads appear only through the display allowlist, and
  recovery events never show `mutation_key`.
- Finding detail, role reports, excerpts and `reasons[].message` stay
  Mac-local and inert; URIs under `.mulgae/` are hidden; `read-finding` and
  `read-report` never run for a remote view.
- Blocking and active-probe Haepari operations are never polled; Mulgae
  `status` no more often than every 10 seconds and `runs list` than every 30.
- No Gul route starts or cancels a review or mutates Haepari.

### 5.4 Absence, busy and incompatibility states

Stop Haepari, then remove Mulgae. Expected: only Resources or Reviews becomes
unavailable. A Haepari `STORAGE_UNAVAILABLE` on an observer read is shown as
unavailable, not as a recovery to reconcile (R1-40).

### 5.5 Evidence

Pinned Haepari and Mulgae identities, the Gul candidate commit, per-scenario
results, response captures showing the absence of handles, and redacted
logs, kept in Gul.

## 6. Completion criteria

INIT-05 completes when Gul E26, Haepari EPIC-011, Mulgae EPIC-021 and
EPIC-022, and Gul E27 are Completed and E27-T5 has passed (D44).

## 7. Open decisions and risks

- Specification item 1 and Haepari Q7: which installation Gul binds. It is
  part of gate K5 for E27.
- Mulgae R4-02: how attribution treats a run whose ambient refs exceed 14
  (open Master question in Mulgae's EPIC-022 dossier).
- Dossier items R1-30, R4-13, R1-40 (E26-T1, E27-T1), R1-36 (E27-T1) and
  R1-39 (E26-T2); Haepari R4-01 (legacy row shape for older Mulgae
  borrowers).
- Mulgae's plan is on branch `plan/gul-cockpit` at `59f8d81`, not on main.
  Main has since closed EPIC-020 (`f44da08`), which revision 2 treats as
  accepted; Mulgae's own merge of the plan is outside Gul.

## 8. Coordination

- At Haepari EPIC-011 start, after E26 is complete: a Handoff to Haepari with
  INIT-05, scenarios 1–3, Master's installation answer if given, E26's
  harness on today's socket API, and the request for the delivered version
  and `installation_id` rules.
- At Mulgae EPIC-021 start, and again at EPIC-022 start: a Handoff to Mulgae
  with INIT-05, scenarios 1 and 4–6, the cadence Gul obeys, E26's harness on
  the v27 CLI, and the request for the delivered version.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Registered under D40–D46 |
