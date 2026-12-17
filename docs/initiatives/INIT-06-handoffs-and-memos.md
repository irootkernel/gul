# INIT-06: Handoffs and Memos

| Field | Value |
| --- | --- |
| Order | 6 of 8 |
| Status | Completed |
| Package | Gul E28 (preparation) → Sorage EPIC-026 → Gul E29 (integration and verification) |
| Acceptance Task | Gul E29-T3 |
| Index | [Initiatives](README.md) |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md), Section 4.2 |

## 1. Capability

1. In Gul, the user lists and reads Handoffs, and takes the first-release
   remote actions on them with observed-version preconditions; the Handoff
   body is fetched only on an explicit action.
2. The user lists, reads and changes Memos with the five mutations, keyed
   replay-only recovery, the unresolved-attempt gate, draft preservation and
   conflict handling.
3. The user reads Channels, read-only.
4. Attachments download through Gul's proxy; Sorage HTML never renders
   inline.
5. Every journey of Sorage's retiring Web UI that INIT-06 covers works in Gul,
   and Gul hands Sorage the parity record.

## 2. Members

| Repository | Epic | Phase | Role | Registered by |
| --- | --- | --- | --- | --- |
| Gul | E28 Prepare Handoffs and Memos: E28-T1 Sorage adapter on the current `/api/v1`; E28-T2 Handoff views and actions; E28-T3 Memos with recovery | Preparation | Consumer | Gul plan registration (amended for D40–D46) |
| Sorage | EPIC-026 Aquarium service profile and Gul client contract (intended v0.1.7): TASK-177 transport probes and ADR-0042 through TASK-183 qualification with a Gul-shaped client fixture | Tool | Producer | sorage `491fffc` |
| Gul | E29 Integrate the Sorage service profile: E29-T1 socket, client context and manifest; E29-T2 Channel reads; E29-T3 parity gate and INIT-06 acceptance | Integration and verification | Consumer, acceptance | Gul plan registration (amended for D40–D46) |

## 3. Order and gates

1. Gul E28. Entry: INIT-05 Completed. It works against Sorage's current
   `/api/v1` on an isolated Sorage home. No tool Epic is needed.
2. [Non-member predecessor] Sorage EPIC-025. Sorage's own roadmap also makes
   EPIC-026 wait for its standalone TASK-176. That is a dependency inside
   Sorage's repository; the Initiative orders and gates only whole Epics and
   does not gate on TASK-176 (D45, D46).
3. Sorage EPIC-026.
4. Gul E29. Gate K6: Sorage EPIC-026 complete.

Decisions: D15, D16, D18, D33, D46. External members: none.

## 4. Entry criteria

- INIT-05 is Completed.
- Master authorizes INIT-06.
- Sorage EPIC-025 is Completed. Sorage's own roadmap admits EPIC-026 only after
  its standalone TASK-176, and Master schedules that Task outside every
  Initiative. Neither holds E28.

## 5. Acceptance (E29-T3)

### 5.1 Environment

- Gul: the E29 candidate with isolated data directory and port. E28 has
  already passed scenarios 2–4 and 6 on the current `/api/v1`.
- Sorage: the delivered EPIC-026 build (v0.1.7 or the delivered identity),
  pinned by version and manifest digest, with an isolated Sorage home and a
  fixture Project holding Handoffs in each state, Memos and a Channel.
- The retiring Web UI of the same build, for the journey comparison.
- A remote phone browser and Gul.app; actors as Sorage requires.

### 5.2 Scenarios

1. **Journey inventory.** List the Web UI's Handoff and Memo journeys.
   Expected: each journey maps to a Gul journey or to a recorded disposition
   (Handoff compose and upload: specification item 14).
2. **Handoff read.** Open a Handoff list and detail, then the body.
   Expected: the body is fetched only on the click, which records the read
   for the User and blocks sender withdraw, as in Sorage.
3. **Handoff actions.** Take each first-release remote action with a stale
   and a current observed version. Expected: the stale one fails its
   precondition; the current one succeeds; deletion approval, rejection and
   review-note removal ask for step-up.
4. **Memo mutations.** Run the five mutations; cut the connection after
   sending one. Expected: recovery is replay-only with the same key; the
   unresolved-attempt gate blocks a different mutation; the draft survives
   a reload; a concurrent change shows a conflict.
5. **Channels.** Open a Channel. Expected: read-only, with Sorage's
   continuation.
6. **Attachments.** Download an attachment. Expected: Gul's proxy with
   attachment disposition; nothing inline.
7. **Parity record.** Expected: a record of each journey's result handed to
   Sorage, which supports Master's record that opens Sorage EPIC-027.

### 5.3 Negative, security and privacy checks at the remote boundary

- An actor accompanies every call; no Sorage CLI token is accepted as a
  fallback credential (R2-12).
- Host paths in Project bindings and the Vault path do not reach a remote
  response (R3-09).
- The diagnostics read is never polled (R3-11).
- A manifest that marks a further operation remote does not make Gul route
  it.
- Runtime reload, restart and configuration are `admin_config`: Mac-local,
  stepped-up and confirmed, carried out by Sorage (D33).

### 5.4 Absence, busy and incompatibility states

Stop the daemon. Expected: Sorage shows unavailable; Gul does not start it
and has no CLI fallback.

### 5.5 Evidence

The pinned Sorage identity, the Gul candidate commit, the journey inventory
and parity record, and redacted logs, kept in Gul:

- Promoted `E29-T3` acceptance package: [E29-T3 manifest](../../evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/manifest.json) (`sha256:f47973639be6370dcacf8eb43c0e7b079bc37907cec8581a8fd25f757f8eef54`), binding `Gul Candidate.app` (`sha256:adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da`) to `bdddc71cc99ce936cb0f79aa33656a5f62333bbb` with zero production-code diffs through `394c17510fb75274dfd251e3eca98647781946fe` and this docs-only closeout.
- Structured Sorage Parity Record (`14/14` journeys covering `13` retiring Web UI journeys + additive read-only Channel `J-10`, with Master Item 14 Option A for `WEB-007`/`WEB-008`/`WEB-019` under `D16`): [parity-record.json](../../evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/parity-record.json) (`sha256:b1dd036343020cd9bcf7810ce8d379148fa007042517bfe6a30ef088ffcf5768`) and [parity-record.md](../../evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/parity-record.md) (`sha256:056917d728f9eeed630affe7134ede5bdc0ae71a234ec2b9a20fc32596b7f26a`), dispatched to `sorage` via Sorage Handoff `734c36bd-3f6f-4125-b548-d7def2b1d5ef`.
- Honest disclosures and validation notes: `physical_handset: "unverified"` (`candidate_ax: "verified"` on packaged `Gul Candidate.app`); `rev-e29-val` `NB-1` notes that intermediate commits `3002930`/`bdddc71` failed 3 `internal/host` tests under default macOS `TMPDIR` until test-only fixture roots were shortened in `394c1751` (assembled `HEAD` passes full serial `make test`); `NB-2` notes 2 external `mtime_ns`/`ctime_ns`-only changes on `~/.haepari-release` outside Gul while preflight Seatbelt canary write-denial and `zero_haepari_integration: true` were verified.

## 6. Completion criteria

INIT-06 completes when Gul E28, Sorage EPIC-026 and Gul E29 are Completed and
E29-T3 has passed (D44).

## 7. Open decisions and risks

- Specification item 14 (R2-10, R3-03), **resolved 2026-12-16**: Master decided
  Option A — Handoff compose and upload (`WEB-007`, `WEB-008`, `WEB-019`) do not
  move to Gul and retire with Sorage's Web UI under an explicit CLI/MCP/agent
  disposition (`sorage send` / MCP `handoff_send`); D16's first-release remote
  set stays unchanged. E28-T1, Sorage TASK-177 and E29-T3's parity record cite
  this disposition.
- Specification item 4: the Sorage transport depends on TASK-177's probe.
- Dossier items R1-14, R1-41, R3-09, R3-11, R2-20.
- TASK-176 (outside every Initiative) is already Completed on Sorage `main` at
  `1e76730` (`[FIX] Gate JSON path revise imports to the Installation API
  token`), so Sorage EPIC-026 (`Next eligible Task: TASK-177`) is unblocked once
  E28 closes.
- How E28 authenticates to the current `/api/v1` before the socket exists is
  not fixed in either plan; R2-12 requires that no Sorage CLI token serve as
  Gul's credential. E28-T1 settles it from Sorage's current authentication
  rules (reusable non-normative contract fixture plus env/SHA-256-gated
  isolated `sorage v0.1.6` wire checks using an isolated test-harness session
  token, never the Installation API token) or records why it stays open.

## 8. Coordination

- At Sorage EPIC-026 start, after E28 is complete: a Handoff to Sorage with
  INIT-06, the E29-T3 scenarios, the client obligations Gul implements, E28's
  harness on the current API, the open items Sorage co-owns (item 14, R1-14,
  R1-41, R3-09, R3-11), and the request for the delivered version and
  manifest digest.
- At E29-T3's end: the parity record to Sorage, sent with Master's
  authorization.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Registered under D40–D46 |
| 2026-12-16 | Master authorized `INIT-06` (`Active`) with entry criteria verified (`INIT-05` Completed `9988852`, `Sorage EPIC-025` Completed `a514eb4` / `v0.1.6`, `Sorage TASK-176` Completed `1e76730`, Sorage `Next eligible Task: TASK-177`, both repos clean `main` aligned to Aquarium v0.1.24). Master decided: (1) Specification item 14 (`R2-10`/`R3-03`) Option A — Handoff compose and upload retire with an explicit CLI/MCP/agent disposition (`D16` unchanged); (2) Gate K6 is satisfied by a pinned isolated clean-checkout `make package` build of completed `Sorage EPIC-026` under `../.producer-packets/init06-bins/` (official `sorage v0.1.7` release, tag, push and local install stay outside INIT-06 for Master to execute separately; host `sorage v0.1.6` and `~/.sorage` stay untouched); (3) linear local `main` execution (no `git push`) orchestrated via Herdr + Sorage Channel `init-06-co`: `Gul E28` (`/epic-handler` + AGY native `/swarm`) → Phase 2 Sorage Handoff → `Sorage EPIC-026` (`/epic-squad` + Mixed Herdr) → Gate K6 pin → `Gul E29` (`/epic-handler` + AGY native `/swarm`, `E29-T3` live cross-component acceptance) → Parity Record Handoff, with `E28`/`EPIC-026` closeout acceptance and §8 Handoff sends delegated to the Initiative coordinator |
| 2026-12-16 | **Phase 1 (`Gul E28`) Completed** (`08c5de1` `E28-T1`, `33ec688` `E28-T2`, `6c8ff66` `E28-T3`, validation commits `0bbd898`..`32c9142`, closeout `4ee0450`): full serial `make test` (`bun run test` 461/461, reproducible bundle, full Go `-race ./...`, all 5 browser E2E campaigns), isolated `sorage v0.1.6` real-wire `TestSorageV016RealWireAdapter` (0 skips, `R2-12` API-token guard verified), SOT/Makefile checks, continuous `ee` PASS and independent `herdr / codex / gpt-6.3-astra / high` `rev-e28-val` APPROVE all passed; `E28-FB-001`..`002` deferred. Initiative coordinator accepted `E28` under Master's delegated authority and dispatched Phase 2 Sorage Handoff `cc390dc3-a0a5-4910-81be-fff863a47d94` (`gul` → `sorage`) with `test/acceptance/handoffs/` reusable coordinates to open `Sorage EPIC-026` |
| 2026-12-17 | **Phase 2 (`Sorage EPIC-026`) Completed and Gate K6 satisfied:** executed under `/epic-squad` (`herdr / agy / neon / high` CO/TO, `herdr / codex / gpt-6.3-astra / high` EE/TE, `herdr / zcode / glm-5.4 / max` SO, Podway v3): `TASK-177` (`f6a7af4`, macOS/Bun 1.4.2 probes, `uds` selected, `ADR-0042`, Item 14 Option A), `TASK-178` (`ba48105`, `<SORAGE_HOME>/run/daemon.sock` `0700`/`0600` + `daemon.json` `socketPath` + `client` context), `TASK-179` (`121c2e4`, `/aquarium/v1/describe`, `/operations`, OpenAPI 3.1 + drift gate), `TASK-180` (`f3c3fa3`, 76-code static `errors[]` + 11 I2 headers & D9 contradictions), `TASK-181` (`3a79d1a`, zero-write Channel read routes), `TASK-182` (`8662177`, `?disposition=attachment` + zero-write `GET /api/v1/changes`), `TASK-183` (`0b618df8`, `AJ-38` qualification, `docs/ops/README.md`, `CHANGELOG.md` `v0.1.7 - Unreleased`, full `make test` 3,412/3,412 passed via Gaori, 0 failures), and docs-only closeout `e6e8c312` (unanimous 3-way Assembled Validation PASS; Handoff `cc390dc3-a0a5-4910-81be-fff863a47d94` `completed`; `crossUidConnectTested: false` disclosed; host `sorage v0.1.6` & `~/.sorage` untouched; official `v0.1.7` release left separate for Master). Gate K6 artifacts pinned under `../.producer-packets/init06-bins/`: `sorage-epic026/sorage` (`sha256:1ee60019…`, `codesign --verify --strict` OK), OpenAPI 3.1 (`sha256:3e2aa9ae…`), manifest (`sha256:81cd77c5…`), describe golden (`sha256:6bdbf818…`), and pre-`EPIC-026` `sorage-v0.1.6/sorage` (`sha256:31e2a3ec…`). Gate K6 pinned in [roadmap](../roadmap.md#23-cockpit-gates-registered-2026-11-29); `Gul E29` (`Next: E29-T1`) unblocked |
| 2026-12-17 | **Phase 3 (`Gul E29`) and `INIT-06` Completed:** `E29-T1` (`3002930c`, Gate K6 UDS service profile cutover, `E28-FB-001/002` settled), `E29-T2` (`bdddc71c`, read-only Channels `REQ-SORAGE-008`), and `E29-T3` (`394c1751`, live `test/acceptance/init06/` campaign 9/9 PASS in `409.225s`, `0/0/0` cleanup, `208` cumulative audited UDS calls, S3 10/10 stale `409` + 3/3 unstepped/unconfirmed `403`, Seatbelt canary write-denial proven, Desktop `1440x900` + Remote `390x844` + native `Candidate.app AX` PASS, `physical_handset: "unverified"`, `~/.sorage` 638 entries `0` changes / 439 artifacts `0` refs, zero production diffs vs `bdddc71c`, `E29-FB-001` recorded). Full serial `make test` PASS (`exit 0`, 16m32s), isolated real-binary `TestSorageEPIC026RealUDSAdapter` + `TestSorageV016RealFailClosed` PASS (`0` skips), `--verify --require-link` + SOT PASS, continuous `ee` PASS, and independent `herdr / claude / opus 5.5 / high` `rev-e29-val` APPROVE. Initiative CO accepted `E29` and `INIT-06` under Master's approved execution plan and dispatched the Parity Record to `sorage` via Sorage Handoff `734c36bd-3f6f-4125-b548-d7def2b1d5ef` to support Master's parity record opening Sorage `EPIC-027`; `git push` and official `sorage v0.1.7` release/install stay separate for Master |
