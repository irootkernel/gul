# INIT-05: Resources and Reviews

| Field | Value |
| --- | --- |
| Order | 5 of 8 |
| Status | Completed |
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
| Gul | E26 Prepare Resources and Reviews: E26-T1 Haepari observer adapter and `Cockpit/Watch` admission on non-normative `EPIC-011` fixtures (`test/acceptance/resources/`), isolated `haepari v0.1.1` `unavailable` and test-harness decoder/projection checks, and `REQ-HAEPARI-*`; E26-T2 Mulgae I4 adapter and `Cockpit/Watch` admission on non-normative `EPIC-021` fixtures (`test/acceptance/reviews/`), isolated Mulgae `027e31a` (`v0.1.28-16-g027e31a`, Makefile `RELEASE_VERSION` `v0.1.29`, unreleased) fail-closed checks, and `REQ-MULGAE-*`; E26-T3 Resources views (`aq:git:repo` Workspace mapping, Scenario 6 interim holder join); E26-T4 Reviews views, D50/R2-25 isolation and assembled E26 qualification | Preparation | Consumer | Gul plan registration (amended for D40–D46, D51, D52; refined 2026-12-09) |
| Haepari | EPIC-011 Cockpit observer contract (v0.1.2): TASK-046 contract and attribution decisions through TASK-052 consumer handoff, with TASK-051 qualification including the real-VM loop (D22) | Tool | Producer | haepari `a8d1b3a` (`v0.1.1` `cc50d76`, `v0.1.2` cycle `16e5bfc`) |
| Mulgae | EPIC-021 Cockpit observation reads and correlation context: TASK-110 decision record through TASK-116 verification, including `--project-root`, `runs list`, `--output aquarium-json` and context refs (at most 14) | Tool | Producer | mulgae `027e31a` (`main`, `v0.1.28-16-g027e31a`, Makefile `RELEASE_VERSION` `v0.1.29`, unreleased; re-audited against post-`v0.1.28` `EPIC-020` `f44da08` with `RA-1`..`RA-3`) |
| Mulgae | EPIC-022 Haepari lock attribution: TASK-117 ADR and specification; TASK-118 attribution at admission; TASK-119 qualification with and without the capability | Tool | Producer | mulgae `027e31a` (`main`) |
| Gul | E27 Integrate the Haepari and Mulgae observation contracts: E27-T1 Haepari observer contract pin cutover, `REQ-HAEPARI-*` update and operator Settings registration documentation (`docs/operations.md`); E27-T2 Mulgae observation contract pin cutover and `REQ-MULGAE-*` update; E27-T3 Haepari qualification; E27-T4 Mulgae qualification; E27-T5 INIT-05 acceptance | Integration and verification | Consumer, acceptance | Gul plan registration (amended for D40–D46, D51, D52; refined 2026-12-09) |

## 3. Order and gates

1. Gul E26. Entry: INIT-04 Completed. E26 builds the final `EPIC-011` Haepari
   observer adapter and `EPIC-021` Mulgae I4 adapter against reusable
   non-normative contract fixtures (`test/acceptance/resources/`,
   `test/acceptance/reviews/`), matching E22's Gaori fixture preparation
   approach. Real-binary checks are gated by env and SHA-256 against:
   - an isolated clean `haepari v0.1.1` (`cc50d76`) build: `serviceclient.Connect`
     fails closed as `unavailable` (`ErrUnavailable`) on missing
     `/aquarium/v1/describe`, and a test-only native capture harness calls
     `/v1/*` on an isolated `HAEPARI_HOME` (with CLI-created jobs and locks)
     to verify Gul's decoder, handle stripping and NDJSON projection against
     real `v0.1.1` wire bytes; and
   - an isolated clean build of Mulgae commit `027e31a` (`v0.1.28-16-g027e31a`,
     Makefile `RELEASE_VERSION` `v0.1.29`, unreleased, emits `v27`):
     fail-closed `incompatible` handshake and rejection of any
     `mulgae-command-result.*` output per interface set §2.3.
   No tool Epic is needed.
2. Tool Epics: Haepari EPIC-011 and Mulgae EPIC-021 may overlap if Master
   chooses; non-member predecessor Mulgae EPIC-020 (`f44da08`, post-`v0.1.28`,
   unreleased) is already Completed. Under D46's whole-Epic rule, Mulgae
   EPIC-022 enters at the Initiative level only after both Haepari EPIC-011
   and Mulgae EPIC-021 are Completed. Note the producer release boundary
   (§7, §8): Haepari `EPIC-011` closes before `v0.1.2` publication (separate
   Master authorization), whereas Mulgae's `EPIC-022` dossier states it is
   blocked until Haepari releases its lock attribution capability; the Phase 2
   Handoff confirms whether Haepari `TASK-052`'s pinned candidate identity
   suffices or whether a separate Master-authorized Haepari `v0.1.2`
   publication precedes `Mulgae EPIC-022`.
3. Gul E27. Gate K5: Haepari EPIC-011, Mulgae EPIC-021 and Mulgae EPIC-022
   complete. Haepari Q7 was resolved by decision D52 on 2026-12-09 (production
   `Gul.app` registers the system-installed Haepari read-only in Settings
   under D14; every `E26` and `E27` run uses isolated temporary installations
   exclusively; upgrading or restarting the system Haepari controller stays
   outside both Haepari `EPIC-011` and Gul (D33) under separate Master
   authorization).

Decisions: D14, D16, D22, D33, D37, D46, D49, D50, D51, D52. External members: none.

## 4. Entry criteria

- INIT-04 is Completed.
- Master authorizes INIT-05.
- Every `E26` and `E27` run (including real Mulgae runs in `E27-T4` and
  `E27-T5`, which must set `HAEPARI_HOME` explicitly to the isolated temporary
  root) uses an isolated temporary Haepari installation with an explicit state
  root and pinned `installation_id` and never connects to, queries, or mutates
  the shared system Haepari installation (D52, specification item 1; read-only
  metadata snapshots for protected-tree checks remain permitted).

## 5. Acceptance (E27-T5)

### 5.1 Environment

- Gul: the packaged `Gul Candidate.app` E27 candidate (pinned by SHA-256) with
  an isolated data directory and port. E26 has already qualified the views and
  adapters on contract fixtures plus env- and SHA-256-gated checks against
  isolated `haepari v0.1.1` (`cc50d76`) and Mulgae `027e31a` (post-`v0.1.28`,
  unreleased).
- Haepari: the delivered EPIC-011 build (v0.1.2 or the delivered identity),
  always in an isolated temporary installation with an explicit state root
  whose canonical `<realpath(root)>/control.sock` fits macOS's 103-byte Unix
  socket path limit and a pinned `installation_id`. Never connect to, query,
  or mutate the shared system Haepari installation. The real-VM loop stays in
  Haepari's TASK-051; E27-T5 uses resources the isolated installation can
  grant without a real VM unless Master authorizes one.
- Mulgae: the delivered EPIC-021 and EPIC-022 build, pinned by commit and
  SHA-256 with `read_schemas` (`target: "project"`), plus a pinned
  `EPIC-021`-only Mulgae build (commit and SHA-256, without the `EPIC-022`
  Haepari attribution capability) for Scenario 6, with two isolated projects A
  and B and scripted review providers. Real Mulgae invocations set
  `HAEPARI_HOME` explicitly to the isolated temporary Haepari root.
- Surfaces (aligned with E25-T2's multi-surface campaign and E23-T4's packaged
  candidate conventions): an isolated remote-mode phone-viewport Chrome
  (`390x844`, `desktop_authority: false`), desktop Chrome (`1440x900`), and
  native `Gul Candidate.app` AX verification, with honest `unverified`
  disclosure for any unexercised physical handset and for live production
  registration against the shared system Haepari controller.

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
  Mac server side and never reach either local or remote browsers; Haepari
  event payloads appear only through the display allowlist, and recovery
  events never show `mutation_key`.
- Finding detail, role reports, excerpts and `reasons[].message` stay
  Mac-local and inert; URIs under `.mulgae/` are hidden on both local and
  remote views; `read-finding` and `read-report` never run for a remote view.
- Blocking and active-probe Haepari operations are never polled; Mulgae
  `status` runs no more often than every 10 seconds and `runs list` no more
  often than every 30 seconds, including across rapid reconnects.
- No Gul route starts or cancels a review or mutates Haepari.

### 5.4 Absence, busy, isolation and incompatibility states

1. **Single-tool absence (R2-25 isolation):** stop Haepari while Mulgae stays
   registered and verify only Resources becomes `unavailable` while Reviews
   continues working; restart Haepari, then remove or disable Mulgae and
   verify only Reviews becomes `absent`/`unavailable` while Resources keeps
   working.
2. **Bidirectional D50 cross-isolation:** (a) run with `dolgorae_enabled=false`
   (or Dolgorae absent) and verify Resources and Reviews keep working while
   Dolgorae stays unavailable; (b) stop/disable both Haepari and Mulgae and
   verify Dolgorae sessions and local Workspace views keep working.
3. **Incompatibility and identity mismatch:** register a Mulgae build without
   required `read_schemas` (isolated `027e31a`) and verify Reviews reports
   `incompatible`; register the isolated Haepari root with a mismatched
   `installation_id` (or against pre-`EPIC-011` `v0.1.1`) and verify Resources
   reports `unavailable` (distinct from `incompatible`, `busy` and `empty` per
   `REQ-COCKPIT-010`, and distinct from `absent` tool health in Settings per
   `REQ-COCKPIT-002`).
4. **Busy and `STORAGE_UNAVAILABLE` (R1-40, D52):** verify transient
   busy/queued state renders without mutating state. For Haepari observer-read
   `STORAGE_UNAVAILABLE`, exercise the delivered Haepari build's real fault
   mode if provided; if no real fault injection exists on the delivered build,
   disclose that real-tool fault path honestly as `unverified` in `E27-T5`
   under D42 (retaining fault-double verification in `E26-T1` and `E27-T3`
   only).

### 5.5 Evidence

A promoted `aquarium.promoted-evidence/v1` package under
`evidence/aquarium/E27-T5/external-handoff/89a160a5a352c8726fd3416dac9b1049808ac0e8640b148d0c0d8eb4059f9ee6/`
binds the release-tagged `Gul Candidate.app`
(`sha256:89a160a5a352c8726fd3416dac9b1049808ac0e8640b148d0c0d8eb4059f9ee6`) to
`git_head` `163ae103c35420143d8c892b9ad39a3de71cd669` (zero production diffs
through `E27-T5` `8f63bef` and this record-only closeout). The package pins all
five Gate K5 binaries (`haepari v0.1.2` `cfd557f6…`, `haepari v0.1.1`
`c63794df…`, `mulgae EPIC-022` `b753b681…`, `mulgae EPIC-021` `56f63b4a…`,
`mulgae 027e31a` `fe52c9af…`), all eight live scenario groups (§5.2 scenarios
1–6, §5.3 security/privacy/G-19 allowlist/10s+30s cadence floors, and §5.4
R2-25/bidirectional D50/incompatibility/real K5-4 `STORAGE_UNAVAILABLE` SQLite
fault), native `Candidate.app AX` and Chrome `159.0.8154.107` (`1440x900`
desktop and `390x844` remote) captures including sanitized §5.5 response
samples and `E26-FB-005` open-panel screenshots, read-only metadata
protected-tree comparisons (with `~/.haepari-release` isolation enforced via
explicit isolated `HAEPARI_HOME`, Gul Seatbelt write-deny, zero traced system
Haepari references across 546 scanned artifacts, and separate bounded stat-field
diff disclosure), `0/0/0` process-lineage cleanup, redacted logs, and honest
`unverified` disclosures for `physical_handset` and
`shared_system_haepari_registration`.

[Promoted E27-T5 evidence](../../evidence/aquarium/E27-T5/external-handoff/89a160a5a352c8726fd3416dac9b1049808ac0e8640b148d0c0d8eb4059f9ee6/manifest.json)

## 6. Completion criteria

INIT-05 completes when Gul E26, Haepari EPIC-011, Mulgae EPIC-021 and
EPIC-022, and Gul E27 are Completed and E27-T5 has passed (D44).

## 7. Open decisions and risks

- Specification item 1 and Haepari Q7 (resolved by D52 on 2026-12-09):
  production `Gul.app` binds the system-installed Haepari that local
  development uses through Settings (`state root` and `installation_id`,
  read-only, D14). Every `E26` and `E27` run (including real Mulgae runs
  setting `HAEPARI_HOME` explicitly to the isolated root) uses an isolated
  temporary Haepari installation and never connects to, queries, or mutates
  the shared system installation (read-only metadata snapshots for
  protected-tree comparisons remain permitted). Residual production risk: a
  pre-`EPIC-011` system Haepari controller appears `unavailable` in Gul until
  upgraded; upgrading or restarting the system Haepari controller stays
  outside both Haepari `EPIC-011` and Gul (D33) under separate Master
  authorization. `E27-T1` documents the operator registration and `installation_id` lookup
  procedure in `docs/operations.md`; live registration against the shared
  system controller stays `unverified` in automated acceptance until the
  operator exercises it after a separate Master-authorized host upgrade.
- Mulgae R4-02 (open Master question in Mulgae `TASK-117`) and RA-2 (producer
  design decision in Mulgae `TASK-110`, Master question: None): Gul's Phase 2
  Handoff proposal (recorded 2026-12-09) proposes keeping `parent_run_id` /
  `parent_run_ref` as an optional separate run field outside the 16
  `context_refs` slots (confirming whether a parent ref is ever exported) and,
  when Mulgae exports Haepari lock attribution within both the 16-ref cap
  (D37) and the destination carrier limits fixed by Haepari `TASK-046`
  (§7.5), placing `[project_ref, run_ref]` first, appending deduplicated
  stored `context_refs` truncated to fit both bounds, preserving Mulgae's full
  stored record, and emitting one truncation diagnostic. Final disposition
  belongs to Mulgae `TASK-117`/`TASK-110` and Master.
- Interface Set Rev 1.5.1 (D51, D52) sync for producer Epics: Haepari's
  `TODO-COCKPIT-OBSERVER-CONTRACT.md` and Mulgae's `EPIC-021`/`EPIC-022`
  dossiers still cite Gul Interface Set commit `a53dd0f35e` (Rev 1.0.0). Phase
  2 Handoffs carry Rev 1.5.1 (D51, D52), including R1-19 digest framing, R1-32
  allowlists, R1-34 closed policy keys, R1-36 wait marker rules, R1-26
  carrier limits, D50 Dolgorae opt-out, D52 Q7/R1-40/`PATH` amendments, and
  `read_schemas[]` `target: "project"` with required-read fail-closed
  enforcement.
- Dossier and producer wire seams: dossier items R1-30, R4-13 (E26-T1,
  E27-T1), R1-40 (E26-T1, E27-T1, E27-T3), R1-36 (E18-T8 consumer, E27-T1 /
  Haepari TASK-046, TASK-049 producer) and R1-39 (E26-T2, E26-T4, E27-T2); Haepari
  TASK-046/047/048/049/050/052 seams (`/v1/changes/wait` bare vs envelope wire
  format, `/aquarium/v1/describe` `protocol_version` placement and R1-19,
  R1-40 `STORAGE_UNAVAILABLE` and R4-12 error-table scoping, R4-09
  `/v1/operator/projection` exclusion or safe view and event allowlist, R4-01
  opt-in legacy lock row shape, R1-26/R1-28/R4-02 carrier and ref bounds,
  R4-14 D9 client-header audit without advancing the change marker, R1-37
  caller-computed project ref); Mulgae TASK-110/112/113/114/115/117/118 seams
  (R1-32 field sensitivity, R4-03 private-ref exclusion, R4-16 opaque
  `source.revision`, R4-23 `mulgae-command-result.*`/Aquarium split, RA-1/RA-3
  `composite_attempts`, `TASK-112` lock-waiting diagnostic row needed by
  Scenario 6, holder label stability for Scenario 6, `PATH` environment
  requirement).
- Mulgae plan status, internal ordering and Haepari release boundary: Mulgae
  placed its re-audited `EPIC-021` and `EPIC-022` dossiers on `main` at
  `027e31a` (`v0.1.28-16-g027e31a`, Makefile `RELEASE_VERSION` `v0.1.29`,
  unreleased) after closing post-`v0.1.28` `EPIC-020` (`f44da08`), and retired
  branch `plan/gul-cockpit`. Mulgae's `EPIC-022` dossier (`027e31a`, lines
  19–27) notes that `EPIC-022` depends on `TASK-114` inside `EPIC-021`, does
  not wait for `EPIC-021` acceptance, and is blocked until Haepari releases
  its lock attribution capability, whereas Haepari `EPIC-011` closes before
  `v0.1.2` publication (separate Master authorization). At the Initiative
  level, D46 gates `EPIC-022` on both whole `Haepari EPIC-011` and whole
  `Mulgae EPIC-021` completing; the Phase 2 Handoff requests ordering
  alignment and asks Mulgae whether Haepari `TASK-052`'s pinned candidate
  identity suffices or whether a separate Master-authorized Haepari `v0.1.2`
  publication must precede `EPIC-022`.

## 8. Coordination

- At Haepari EPIC-011 start, after E26 is complete: a Handoff to Haepari with
  INIT-05, Interface Set v1 Rev 1.5.1 (D51, D52), scenarios 1–3, Master's
  resolved Q7 boundary (D52: production registers the system Haepari read-only
  under D14; every `E26` and `E27` run uses isolated temporary installations;
  upgrading or restarting the system Haepari controller stays outside both
  Haepari `EPIC-011` and Gul (D33) under separate Master authorization),
  E26's non-normative `EPIC-011` fixture (`test/acceptance/resources/`) and
  isolated `v0.1.1` test harness, the producer wire seams (`wait` format,
  `Describe` protocol version and R1-19 across TASK-046/050/052, R1-40
  `STORAGE_UNAVAILABLE` and R4-12 error-table scoping, R4-09
  `operator/projection` and event allowlist in TASK-046/050, R4-01 opt-in
  legacy lock rows in TASK-046/048, R1-26 in TASK-046/047, R1-28 in TASK-046,
  Haepari R4-02 in TASK-046/052, R4-14 D9 header audit in TASK-046/050, R1-37
  project-ref contract in TASK-046), and the request for the delivered version
  and `installation_id` rules.
- At Mulgae EPIC-021 start, and again at EPIC-022 start: a Handoff to Mulgae
  with INIT-05, Interface Set v1 Rev 1.5.1 (D51, D52), scenarios 1 and 4–6,
  the cadence Gul obeys, E26's non-normative `EPIC-021` fixture
  (`test/acceptance/reviews/`) and isolated `027e31a` fail-closed harness, the
  producer wire seams (`read_schemas[]` `target: "project"` and static
  `errors[]`, R1-32/R4-03/R4-16/R4-23/RA-1/RA-3/`PATH`, `TASK-112`
  lock-waiting diagnostic row and `mulgae:<session-id>:<run-id>` holder
  stability for Scenario 6, R1-39 `head_oid`, Gul's `R4-02` + `RA-2`
  truncation proposal for TASK-110/TASK-117 and Master decision, D46
  whole-Epic ordering alignment for EPIC-022, and confirmation whether Haepari
  `TASK-052`'s candidate identity suffices or Haepari `v0.1.2` publication
  must precede `EPIC-022`), and the request for the delivered version.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Registered under D40–D46 |
| 2026-12-09 | Pre-execution design audit, D52 (Rev 1.5.1) adoption and Herdr Opus 5.5 review alignment: aligned E26 to non-normative `EPIC-011`/`EPIC-021` fixtures paired with env- and SHA-256-gated checks against isolated `haepari v0.1.1` (`cc50d76`) and Mulgae `027e31a` (`v0.1.28-16-g027e31a`, Makefile `RELEASE_VERSION` `v0.1.29`, unreleased); recorded D52 (Q7 two-environment separation across all E26/E27 runs including Mulgae `HAEPARI_HOME`, §2.3 R1-40 observer-read mapping, §9 Mulgae `PATH`), Gul's `R4-02` + `RA-2` Handoff proposal, D46 whole-Epic ordering and Haepari `v0.1.2` release boundary, Rev 1.5.1 handoff seams, and E25-T2/E23-T4-aligned E27-T5 acceptance criteria |
| 2026-12-10 | Master authorized INIT-05 (`Active`) with Herdr-orchestrated whole-Epic execution on linear `main` across `gul`, `haepari` and `mulgae`: `Gul E26` → `Haepari EPIC-011` overlapping `Mulgae EPIC-021` (Master's §3 item 2 overlap choice) → Master-authorized `Haepari v0.1.2` release (tag and push; the system Haepari controller is not upgraded, D33), which resolves the §7 release boundary before `Mulgae EPIC-022` → `Gul E27` (`E27-T5` acceptance). Each Epic ends with the repository's full `make test` on its closeout candidate. Master also authorized Haepari `TASK-051` to borrow the D22 real VM through a UTM usage grant from the system Haepari (lease acquire and release only, reached as `ssh UTM`; no controller upgrade, restart or configuration change), and delegated Epic final acceptance and the Mulgae `R4-02`/`RA-2` disposition (Gul's §7 proposal) to the Initiative coordinator; Sorage Handoffs per §8 are authorized. Every `E26`/`E27` run stays on isolated temporary installations (D52) |
| 2026-12-10 | Phase 1 (`Gul E26`) completed `E26-T1` (`98d4d42`), `E26-T2` (`32c31d8`), `E26-T3` (`87452e8`) and `E26-T4` (`8732dee`) with assembled Epic validation: the full serial `make test` on the closeout candidate, both pinned isolated real-binary qualification commands (`haepari v0.1.1` `cc50d76`, Mulgae `027e31a`, 0 skips) and the SOT and diff gates passed; isolated Gul Candidate campaigns qualified both views on `1440x900` and `390x844` with bidirectional D50 and R2-25 isolation (`physical_handset` unverified; native AX, delivered builds and the real `STORAGE_UNAVAILABLE` path remain `E27-T5`). The Initiative coordinator accepted E26 under Master's delegation. Reusable Phase 2 Handoff coordinates (`test/acceptance/resources/`, `test/acceptance/reviews/`, `internal/host/cockpit_e26_qualification_test.go`, [TESTING.md](../../TESTING.md#phase-2-coordinates)) are ready for `Haepari EPIC-011` and `Mulgae EPIC-021`; follow-ups are `E26-FB-001`..`E26-FB-010` in [deferred feedback](../deferred-feedback.md). Carryover records: `E26` ran without Podway (Master chose to record only); `E26-T3`'s ~30 s in-place recovery delay is tracked under `E26-FB-001` for `E27-T1`/`E27-T3`; `E26-T2` observed a pre-existing non-`-race` flake in `TestLibraryHostContextStreamingBackpressureAndClose`, recorded out of INIT-05 scope as `E26-FB-010` |
| 2026-12-15 | Phase 2 (`Haepari EPIC-011` and `Mulgae EPIC-021`) completed under overlapping execution: (a) **Haepari `EPIC-011`** (`TASK-046`..`TASK-052`, closeout `091bf21`, Sorage Handoff `b8d2923b-92e6-44cb-ba2b-2e6c23811c8f` `completed`, full `make test` exit 0 in `1879s`, EE pass, delegated acceptance) delivered `attribution/v1`, `observer-reads/v1`, `controller-observation/v1`, `observer-profile/v1`, schema 14, and consumer handoff `docs/handoffs/v0.1.2-observer-consumers.md` (`G-01..G-27`, `M-01..M-15`, real `STORAGE_UNAVAILABLE` SQLite fault recipe K5-4, `DF-014..DF-018`). For `TASK-051` real-VM loop (D22), Master initially deferred on 2026-12-11 (missing macOS Automation permission) and reversed on 2026-12-14; the coordinator interpreted the UTM grant as Method A (bounded drain-wait/pause/resume of system `macos-main` with trap restoration, zero controller upgrade/restart/config change), running two cycles on 2026-12-14 (cycle 1 `11:18:43Z–11:19:48Z` trap-restored; cycle 2 `11:39:29Z–11:41:48Z` L0–L8 complete) and confirming system Haepari unchanged afterward (`config_revision` 1, LaunchAgent pid 861, binary `e1a4c0a0…`). `INCIDENT-01`: macOS `/private/tmp` cleanup deleted 50 volatile `TASK-046`/`TASK-047` scratch assessment payloads (`LOST.json` in `.producer-packets/haepari-v0.1.2-epic-011/`; Podway digests and commits stand). (b) **Mulgae `EPIC-021`** (`TASK-110`..`TASK-116`, `TASK-120` `4cc4e9f` raising ZCode startup budget 20s→120s after A/B diagnosis, closeout `e29db95`, Sorage Handoff `23640119-ec1b-4dcf-aa6a-365d98ab9a1b` `completed`, `gaori run full` / `make test` exit 0 in `5319.7s` with docs-only `CHANGELOG.md` category fix r4 reused, EE pass, delegated acceptance, clean `-trimpath` `EPIC-021`-only binary SHA-256 `56f63b4a…` for E27-T5 Scenario 6, `DF-031..DF-037`). Coordinator decided `RA-2` under delegation (`parent_run_id`/`parent_run_ref` stays a separate lineage field outside the 16 `context_refs` slots) and waived post-`TASK-120` `make test-grok` rerun for `TASK-119`. Master paused INIT-05 on 2026-12-15 00:45 KST and handed remaining phases to the new AGY Initiative coordinator (`gul-init-05-handoff.md`) |
| 2026-12-16 | Phase 2 completed and **Gate K5 satisfied**: all three repos received Aquarium v0.1.24 `dev-setup-bundle` alignment (`gul` `79861eb`, `haepari` `a24d965`, `mulgae` `fcfd7d3`). (a) **Haepari `v0.1.2` officially released** (`release-handler` + `release-qa` with DF-015 full-mode `release_package.py` + `relocation_package.py` context-ref Job/Lock relocation and K5-4 real `STORAGE_UNAVAILABLE` check, full `make test` exit 0 in 35m8s, release commit `ddea3fcc4b15371af27aa311af45973462beb067`, tag `v0.1.2` + `main` pushed, GitHub Release published, archive SHA-256 `3fbaec570af75ebe572bcd4ee34e0b745aa539b1a52f634a5df1991c2ca04793`, binary SHA-256 `cfd557f6182adcc11bba7e1f132b934aa22363c0c3b37f81937d323a68db4cc5`, `haepari-observer.schema.json` `7be9c08b…`, `operations.json` `de59765f…`, next-cycle commit `b90788c` local unpushed; system Haepari v0.1.0 pid 861 untouched per D33; `DF-017`/`DF-018` deferred). (b) **Mulgae `EPIC-022`** completed (`epic-handler` with Podway v3 + Herdr Codex `gpt-6.2-astra`/`high` reviews + EE; 2nd Sorage Handoff `39c47b98-b3a3-4a53-abf3-f9f0c2d15578` `completed`; `TASK-117` `5237451`, `TASK-118` `e01d4db`, `TASK-119` `d0c44df`, closeout `f7032f490c7ca34f9421efde1ad66be18ef5f466`, clean `-trimpath` binary SHA-256 `b753b681a2b0cb384d55f96877836285ebc919efef08d629211eee9702d956d0`; `-tags haepari_evidence` real-controller qualification against isolated `v0.1.2`, `v0.1.1`, and `R4-01` `e29db95` borrower passed in 49.24s; `make test-grok` covering EPIC-021 waived rerun + EPIC-022 passed in 13m38s; single-pass `gaori run full` / `make test` run `20261215T235152` passed with exit 0 in `5517.8s`, live ZCode included; UTM guest leg skipped and disclosed; delegated acceptance recorded). Gate K5 pinned in [roadmap](../roadmap.md#23-cockpit-gates-registered-2026-11-29); Gul `E27` (`Next: E27-T1`) unblocked |
| 2026-12-16 | **Phase 3 (`Gul E27`) and `INIT-05` Completed:** executed under `epic-handler` with Podway v3 (`5363ec2c`), `herdr / codex / gpt-6.2-astra / high` reviews, and persistent Goal Evaluator (`EE`): Gate K5 pin (`15e3505`), `E27-T1` (`1d58ae4`, Haepari `v0.1.2` observer cutover + `E26-FB-001`/`003`/`007` + `docs/operations.md`), `E27-T2` (`5786860`, Mulgae `EPIC-021`/`EPIC-022` cutover + `E26-FB-008`/`009`), `E27-T3` (`e30274c`, isolated official Haepari `v0.1.2` qualification 67.89s, 0 skips, real K5-4 SQLite fault), `E27-T4` (`ca59899`, isolated Mulgae `EPIC-022` + Haepari `v0.1.2` qualification 154.16s, 0 skips), pre-campaign gate parity (`537e7cc`), live-discovered Mulgae `inspect --cursor` pagination fix (`467a542`) and separated `InspectCursor`/`FindingsCursor` fixture regression hardening (`163ae10`), and `E27-T5` (`8f63bef`, live acceptance campaign 548.502s across all 5 K5 binaries, native `Candidate.app AX` + Chrome `1440x900`/`390x844`, real K5-4 `STORAGE_UNAVAILABLE`, `E26-FB-002`/`004`/`005`/`006` closed while `E26-FB-010` stays deferred, promoted [manifest](../../evidence/aquarium/E27-T5/external-handoff/89a160a5a352c8726fd3416dac9b1049808ac0e8640b148d0c0d8eb4059f9ee6/manifest.json) `sha256:7091a95c…`, `0/0/0` cleanup, full serial `make test` exit 0 in 15m16s, `--verify --require-link` + SOT pass). Honest `unverified` bounds: `physical_handset` and `shared_system_haepari_registration` (`~/.haepari-release` pid 861 untouched per D33/D52). Initiative coordinator accepted `E27` and `INIT-05` under Master's delegated authority |
