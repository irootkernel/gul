# Gul: Implementation Memo

| Field | Value |
|---|---|
| Role | Non-normative implementation observations, dependencies, risks, and handoff |
| Product | Gul |
| Version | 0.1-dolgorae-consumer-v1 |
| Last updated | 2026-11-26 |

## E16 Phase 4 final EPIC-024 / TASK-098 H3/H4 requalification, 2026-11-26

Following Dolgorae's final committed `EPIC-024` / `TASK-098` H3 candidate (`4d69005fee698e96d2f5a879189d8f359ed24f2f`, raising Dolgorae's fresh admission floor to Codex `>=0.172.0` and registering `0.172.0` as Profile `COMPATIBLE`), Gul re-pinned its three H3 selector paths (`contract/current-v2/pin.json`, `internal/gateway/development_candidate.go`, `test/native/live.py`) in commit `3e8b7ef3f3840b82b9e63260a2940d75806ccd20` (exact 3-path diff `af3895ac...` against `08bd4f16...`, leaving all contract, storage, UI, and frontend sources unchanged) to `dolgorae-gul-e16-h3-3d3355e8481e` (binary SHA-256 `3d3355e8481e08c014409b7369d0e730f885a1ee75abd96efa7e0f7e1fefd017`, archive `025e4756...`, unchanged public-v2 descriptor `c34b1da6...` and generated contract lock `acd95a6f...`), retaining `dolgorae-gul-e16-h3-8fb6a3578ae3` as `PreviousH3ReleaseCandidate`:

- **Production `Gul.app`**: executable SHA-256 `9175b40a00971e34c6743de341ed7cda09d2913504ddd91c3f5986c8feaff582`, `Info.plist` `c99a136b...`, `package-manifest.json` `f9a15b36...` (embedded source `08bd4f16` + `af3895ac`, equivalent to committed pin `3e8b7ef3` on all code/pin/test paths; isolated loopback HTTPS smoke PASS).
- **Candidate `Gul Candidate.app`**: executable SHA-256 `03d62d5dd1581719ebc54aa8ebe44220c6e7c5e28809adff202e417b3b2ea074`, `Info.plist` `23960846...`, `package-manifest.json` `a4064ff3...`, 8-member archive `f9cfa01a...` (zero unqualified rebuilds; isolated loopback HTTPS smoke PASS).
- **Codex `0.172.0` runtime**: `codex` `f30a9971...`, companion `codex-code-mode-host` `0694f0e5...`, verified local `codex-exec-server` `5add3be98ac625b1a6a2b3062...` (superseding intermediate `bfac15c3` metadata's `...b4062...` divergence without inheriting it).
- **Full repository gate & accountless native campaigns**: serial `make test` exit 0 (`umask 0022`, `08bd4f16` + `af3895ac`), `make contract-check` and focused `internal/gateway`/`cmd/gul` tests PASS on `3e8b7ef3`; `release-lifecycle` (`native_pass: true`, `approval_sha256` `144d03be...`, `driver.stdout` `ffae08a0...`, 11 Responses, 1 MCP decision, 2 writes, 2 closed runs, 0 remaining processes) and 250-turn `release-history` (`native_pass: true`, `approval_sha256` `d448f348...`, `driver.stdout` `9a1f17d1...`, 500 items, 50 forward items, 276,066 B original `ec45a77f...`, 1 closed run, 0 remaining processes).
- **In-place upgrade & digest-only config checks (`8fb6a357...` -> `3d3355e8...`, Codex `0.172.0`)**: U1 quiescent rollover (`migration_phase: committed`, old runtime absent, production H4 ready on `0.172.0`; 0 post-migration turns; attempts 1–2 `ListProfiles` unavailable cause unestablished before attempt 3 passed unmodified); U2 live Gul `READ_ONLY` member refused both automatic rollover and non-interrupting Operator migrate (`PROFILE_SERVER_BUSY`, `rc=4`), original owner closed, Operator migration committed, and production H4 reopened original Gul data ready (0 post-migration turns); U3 digest-only `compact_prompt` (`sha256:3f89773e...`, 0 raw hits across 20 producer and 75 configured outputs).
- **Master-authorized bounded isolated real-account interactive approval verification (`Gul Candidate.app` `03d62d5d...` + H3 `3d3355e8...` + Codex `0.172.0`, `gpt-6.2-sol`, `effort: "low"` vs `config.toml` `high`)**: Turn 1 emitted `item/commandExecution/requestApproval` displaying relative cwd `.`; waiting for `OperatorCardView` `GetInteraction` refetch to settle at revision 19 (tracked in `E16-FB-001`) then sending single UI `ACCEPT_ONCE` returned HTTP 200, persisted 1 resolved approved Gul attempt matching Dolgorae audit receipt (`{decision: accept_once, outcome: approval}`), created exact 5-byte file (`sha256:f2c82dec...`), restarted and reattached `Gul Candidate.app` with zero host-path exposure, completed Turn 2 read-only follow-up with unchanged hash, and settled via normal UI Close to `RUN_LIFECYCLE_CLOSED` / Dolgorae `closed` / `writer: none` / `lane: absent` / 40-record `audit.jsonl` (`sha256:bf1b5cb5...`) / 0 surviving processes.
- **Promoted Phase 4 H4 evidence**: `evidence/aquarium/E16-T16/external-handoff/9175b40a00971e34c6743de341ed7cda09d2913504ddd91c3f5986c8feaff582/manifest.json` (`sha256:a3e96ad798e1a0c792d3aed07c4cb2c1281ab5ded773ff67e1a0cbfabf1095fd`, preserving prior `bfac15c3...`, `b9d1750e...`, `b6f459ae...`, and `8904e66c...` packages byte-identical). Independent `R-G` verdict: `ready_for_gate_c_d_consolidation` (6/6 Gul rows `MET`).

## E16 Phase 4 intermediate EPIC-024 / TASK-098 H3/H4 requalification, 2026-11-25 (superseded historically)

Following Dolgorae's `EPIC-024` / `TASK-098` H3 candidate (`TASK-095` digest-only
unclassified `CODEX_HOME/config.toml` isolation and `TASK-096` quiescent
automatic Profile Server rollover and live-member operator migration), Gul
raised its new-creation floor from Codex `0.169.0` to `0.172.0` (dropping lower
versions for new creation while preserving existing accepted bindings' recovery
and Close authority), re-pinned its default H3 candidate selector to
`dolgorae-gul-e16-h3-819dd50c9e78` (commit
`2cbe59500b88fc298ae2911e0e6fa275c4377c7c`, archive SHA-256
`5b7a076b78ba66fe22b890f983ddeedeadb6645d7a5159af43adc6cd1e0f0fea`, binary
SHA-256 `819dd50c9e7837a367c6803b944c0855e7a64c74c646c3da5189970b30d7c819`,
unchanged public-v2 descriptor `c34b1da6...` and generated contract lock
`acd95a6f...`), retained `dolgorae-gul-e16-h3-8fb6a3578ae3` as
`PreviousH3ReleaseCandidate`, committed Stage 1 (`08bd4f161a50ef9fdc25ea475abe3c30fc0ff8c1`),
and rebuilt immutable `dirty: false` H4 bundles:

- **Production `Gul.app`**: executable SHA-256 `bfac15c363bdd94917e8d40a3bd54fa3b517620c404386e6a6572b762937bc89`, `Info.plist` `c99a136b...`, `package-manifest.json` `ee4ba812...`.
- **Candidate `Gul Candidate.app`**: executable SHA-256 `4e0b739c38cf7d8c394dfaf552d6afdf52014f2e60d07396914996b704eacda5`, `Info.plist` `23960846...`, `package-manifest.json` `44ac4673...`, isolated loopback-only `lsof`/HTTP2/CSP smoke PASS.
- **Codex `0.172.0` runtime**: `codex` `f30a9971...`, companion `codex-code-mode-host` `0694f0e5...`, `codex-exec-server` `5add3be9...`.
- **Accountless native campaigns**: `release-lifecycle` (`native_pass: true`, `approval_sha256` `c891baae...`, `driver.stdout` `e658dd93...`, 11 Responses, 1 MCP decision, 2 closed runs, 5 absence samples, 0 remaining processes) and `release-history` (`native_pass: true`, `approval_sha256` `cad2cbac...`, 250 consecutive turns, `driver.stdout` `06a5845e...`, 1 closed run, 5 absence samples, 0 remaining processes).
- **EPIC-024 upgrade & config checks (`8fb6a357...` → `819dd50c...`, Codex `0.172.0`)**:
  - **U1 (idle automatic rollover)**: previous H3 idle server (`2f6989df...`, 0 members) automatically rolled over to new H3 (`8be6a55a...`, `rc=0`, `started=true`, old PID absent); pre-rollover Gul safely blocked creation (`creation_preflight_rejected: true`, `ACTION_CLASS_OPERATOR_REPAIR`), and post-rollover Gul Session/Turn/Close passed with 0 remaining processes.
  - **U2 (live member operator migration)**: with 1 live Gul Run on previous H3 (`79bdb93d...`), new H3 refused both automatic rollover (`PROFILE_SERVER_BUSY`, `rc=4`) and non-interrupting `profile server migrate` (`PROFILE_SERVER_BUSY`, `rc=4`) without disturbing the live incumbent, while new H4 Gul reported blocked preflight/controller health; after closing the live member, `dolgorae profile server migrate` succeeded (`migrated: true`, `migration_id: 01a210f2-ffe7-7582-be62-795ab0913206`, `server_epoch: 1`, old PID absent), followed by post-migration Gul Session/Turn/Close with 0 remaining processes.
  - **U3 (unclassified `config.toml` digest-only isolation)**: real Codex `0.172.0` unclassified key `compact_prompt` emitted `CODEX_CONFIGURATION_UNCLASSIFIED` naming only `compact_prompt`, changed `server_key` (`6c25020b...` → `9fe1ecfa...`) when its value mutated, passed Gul Profile eligibility (`0.172.0`, `runtimeUnverified: true`) and Session/Turn/Close, with 0 canary leaks across CLI/API/logs/state and 0 remaining processes.
- **Bounded isolated real-account verification (`Gul Candidate.app` `4e0b739c...` + H3 `819dd50c...` + Codex `0.172.0`, existing login used normally without reading/copying auth files)**: local setup completed to `READY` without Tailnet; `lsof` confirmed `127.0.0.1` loopback-only before and after restart; real `~/.codex/config.toml` unclassified key `daybreak` admitted via `TASK-095` `CODEX_CONFIGURATION_UNCLASSIFIED` digest-only isolation with `model_reasoning_effort: "high"` default; 1 `CAN_EDIT` Session (`gpt-6.2-sol`, `effort: "low"` overriding `config.toml` `high` without `CorrelationMismatch`), 2 user Turns — Turn 1 created via Chrome UI (`/new` displayed `Codex 0.172.0` + `미검증 버전`), wrote exact 1-line / 37-byte `e16-epic024-approved.txt` (`sha256:79f637db...`) in `CAN_EDIT` workspace-write mode (no escalated approval prompt emitted; interactive approval card redaction/UI handling verified in `make test` Chrome suites and `release-lifecycle`) + `TURN1_DONE`; `Gul Candidate.app` restart and Chrome UI live reconnect (`reattached: true`, 0 host path leaks); Turn 2 read-only follow-up returning `TURN2_FOLLOWUP_OK` with file SHA-256 unchanged (`79f637db...`); normal Chrome UI Close (`세션 닫기` → `확인 후 요청`) settling to Gul SQLite `RUN_LIFECYCLE_CLOSED`, Dolgorae `state: "closed"`, `writer: "none"`, `server_lane: "absent"`, `event_cursor: "32"`, `audit.jsonl` (32 records) `sha256:cc8a0397...`, port clear, 0 surviving processes.
- **Promoted Phase 4 H4 evidence**: `evidence/aquarium/E16-T16/external-handoff/bfac15c363bdd94917e8d40a3bd54fa3b517620c404386e6a6572b762937bc89/manifest.json` (`sha256:607a5d83af19797df6c9aea5da31190adc5776373a74183c6cfdf67fec60c392`, preserving predecessor `b9d1750e...` untouched).

## E16 Phase 4 H3/H4 effort-override requalification, 2026-11-23

Following Dolgorae's `turn/start` effort-override fix (admitting at most one
policy-verified effort-only `thread/settings/updated` notification during active
`Running` turns on Codex `>=0.169.0`), Gul re-pinned its H3 candidate selector to
`dolgorae-gul-e16-h3-8fb6a3578ae3` (binary SHA-256
`8fb6a3578ae3719cf69acbb218d4ae2b1caff8fee60353846233aff79fbd532c`, base
`4e7f7d12c4fe93f51bd342c17b8e30b2612a5c44`, source patch
`0aa0bf22fae79f2ddae9ae62c93727065e65a7e782652bb3287da0092d5d4974`, unchanged
public-v2 descriptor `c34b1da6...` and generated contract lock `acd95a6f...`),
re-ran full serial `make test` (exit 0), and rebuilt immutable H4 bundles:

- **Production `Gul.app`**: executable SHA-256 `b9d1750e9ec564f73fc11c92dd8be30d25c84818e6b333c837c7eeb1a70b2506`, `Info.plist` `c99a136b...`, `package-manifest.json` `64e5fe87...`.
- **Candidate `Gul Candidate.app`**: executable SHA-256 `6cd9901ae3fefc17a5dbc01823277bade5f0a8bfa32d7313290b343ffcf541d2`, `Info.plist` `23960846...`, `package-manifest.json` `c2745bd9...`.
- **Accountless native campaigns (Codex `0.169.0`)**: `release-lifecycle` (`native_pass: true`, `driver.stdout` `43469f81...`, 2 closed runs, 0 remaining processes) and `release-history` (`native_pass: true`, 250 consecutive turns, `driver.stdout` `3e0bd332...`, 1 closed run, 0 remaining processes).
- **Bounded isolated real-account verification (`effort="low"` ≠ `config.toml` default `high`)**: 1 `CAN_EDIT` Session (`gpt-6.2-sol`, `effort: "low"`), 2 user Turns — Turn 1 UI `ACCEPT_ONCE` command approval writing exact 40-byte `e16-final-approved.txt` (`sha256:465824fa...`) + `TURN1_DONE`; `Gul Candidate.app` restart and live reconnect; Turn 2 read-only follow-up; normal UI Close settling to Gul SQLite `RUN_LIFECYCLE_CLOSED`, Dolgorae `state: "closed"`, `writer: "none"`, `server_lane: "absent"`, `event_cursor: "36"`, `audit.jsonl` (36 records) `sha256:355e6019...`, port clear, 0 surviving processes.
- **Promoted Phase 4 H4 evidence**: `evidence/aquarium/E16-T16/external-handoff/b9d1750e9ec564f73fc11c92dd8be30d25c84818e6b333c837c7eeb1a70b2506/manifest.json` (`sha256:adc0963f7ce8130162caed32bb62572a68a1d8e9e541f85ed18a6abaf2aed5f6`, superseding `b6f459ae...`).

## E16 Profile 2 remediation and final H3 candidate binding, 2026-11-23

Gul adopted the final immutable Dolgorae EPIC-021 H3 release candidate
(`dolgorae-gul-e16-h3-8d529950e597`, base commit
`a6d1ce0d54d6336f2cff0f2725f71f576103ea45`, source patch SHA-256
`27013582d220e627ca1e46846cf25faea8eeffb467ec62d213d4157d6af39212`, binary
SHA-256 `8d529950e59770d29e11c691e7079145861f35c250974d376881d304fc01d168`)
and synced its updated Go client bindings (`RUNTIME_PATH_INVALID` and
`OPERATOR_REPAIR` recovery classification) into `contract/current-v2/`. The
current generated contract lock SHA-256 is
`acd95a6f7aa236bd6425ed68afad5f6942dfbac51e7f5b60680e7cabcc047360` (preserving
immutable H1 `0927cbf87b0a3ba37c8509016c99f14c3f9f3c29` and historical lock
`8ce492948a40bfd67f1ebcaf3a34b9e8ad768fff823d8650084c53cbdb4c5ae6`).

Profile 2 remediation completed all Tier 1, Tier 2A, and Tier 2B plan-vs-code
fixes across Go backend (`api/proto/gul/v2/gul.proto`, `internal/files`,
`internal/provider`, `internal/gateway`, `internal/delivery/api`,
`internal/push`, `internal/config`, `internal/session`, `internal/engine`,
`internal/host`, `cmd/gul`), React frontend (`frontend/src/*`, rebuilt checked
bundle in `internal/delivery/web/dist/`), and `docs/prepared-v2/` (all nine
documents refreshed to schema v21 and 1,017 total / 967 active lines within the
1,300-line budget). Key fixes include:

- **Provider lifecycle & production admission**: aligned `StartRun` and
  `CloseRun` deadlines to 75s (matching Dolgorae's 70s budget for cold Codex
  0.169.0 starts), added bounded 3-attempt transient lookup retries in
  `v2_write.go`, corrected `productionAdmissionV2` (`EventProjectionVersion == 1`,
  65-method negotiated descriptor support alongside H1, `RUNTIME_PATH_INVALID`),
  and hardened `v2_interaction.go` (quoted unified-diff headers, literal
  `[workspace]/../` containment, delimiter parity for `` ` `` / `:` / `|` /
  `file://`, and `@@ ` hunk state tracking).
- **Files, Changes & Results**: added `FileService.ListChangedFiles`
  (authoritative Git status + unborn-HEAD / clean-repo / non-Git degradation),
  syntax highlighting (`frontend/src/code-highlight.tsx`), `data:` image
  chunked base64 encoding without spread-stack overflow, unified/side-by-side
  diff views, and safe enum-scoped masking + defensive JSON parsing in
  `result-reader.tsx`.
- **UI, Theme & Navigation**: wired `SettingsDefaults.theme` (`system`/`light`/`dark`)
  with live document application, conversation `filter_kind`/`around` search and
  jump navigation with Browser Back detached-state clearing, mobile approval
  bar, session search/pinned sorting, draft conflict preserve/overwrite dialog,
  and explicit Korean copy across empty/error/recovery states.
- **Candidate isolation**: isolated the final candidate app channel
  (`Gul Candidate.app`, bundle identifier `xyz.rootkernel.gul.candidate.h3`,
  data root `Gul-candidate-h3`, port `17431`, private provider HOME
  `~/.gul-candidate-h3`), preserving all earlier candidate roots including
  `Gul-candidate-quiescence` and `.gul-candidate-q`.

### E16 Phase 4 final H4 qualification and closeout, 2026-11-23

Independent read-only review (`R-G`) passed with zero unresolved Medium+
findings across Go backend, frontend bundle, contract sync, canonical SOT docs,
and `docs/prepared-v2/*`. The full serial `make test` gate passed with exit 0
(`test-prepare`, `check`, `test-unit` with `-race` across root/release/native/contract,
Bun 138/138 + `api/contracts.test.mjs`, and all 5 Playwright Chrome suites
S1..S10 + offline + push with zero CSP or WCAG AA violations).

Immutable Phase 4 H4 application bundles were built from this verified source
(base commit `fcf6e5fd6f061ee1222a2280ca8e27e22a4ac894`, embedded frontend
manifest SHA-256 `b5cc0b862adb9aa35364270dde1d1e8e58085839ece8c90b36a9195be8f43132`):

- **Production `Gul.app`**: executable SHA-256
  `b6f459aef6a1f3c224d1dbd5b16e44e6376ba7dfee72595b9e1008215c156088`,
  `Info.plist` SHA-256
  `c99a136b69400ad91e46357a2f23508ff887543794d8803aa282ef320cb5225d`,
  package manifest SHA-256
  `d1403e09e387b00e85d5b1235d3c32e5552e1fe841fdebc5f671ad4c53b564d2`.
- **Candidate `Gul Candidate.app`**: executable SHA-256
  `7e7c0c8f71c30b8bb474dbb7ddf946c1009b88cf3a184d77a857d2b7991d904d`,
  `Info.plist` SHA-256
  `23960846f73663b54ba4be47a9a189f005c17008c8bec4bddbe3acf08be3e268`,
  package manifest SHA-256
  `b6a5a5bd6c423bb8b26ecd0b74748e8acb71d22afebfea755379df0c13a1c777`.

Final verification on the exact unchanged H4 + H3 (`8d529950...`) + pinned
Codex `0.169.0` (`739cda86...`, companion `10feae2a...`) tuple:

- **Isolated package smoke & `lsof`**: `Gul Candidate.app` bound strictly to
  `127.0.0.1`, served HTTP/2 200 with full CSP, and exited cleanly on `SIGTERM`
  with clear port.
- **Accountless native `release-lifecycle`**: `native_pass: true`,
  `driver_exit: 0`, `responses_requests: 11`, `mcp_decisions: 1`,
  `protocol_failures: []`, `public_runs_closed: 2`, `cleanup_errors: []`,
  `physical_owned_processes_remaining: 0` (5 absence samples; approval SHA-256
  `f555d0972e63be94a4f19759710c3714b2b6f96da4a6f2ccb137c063c6c379bc`).
- **Accountless native `release-history`**: `native_pass: true`,
  `driver_exit: 0`, `responses_requests: 250` (250 consecutive turns with zero
  `SubmitTurn Unknown` regressions, bounded 500-item paging, and oversized
  original digest checks), `public_runs_closed: 1`, `cleanup_errors: []`,
  `physical_owned_processes_remaining: 0` (5 absence samples; approval SHA-256
  `50dcb52c7c0a66262dad0c32c4723652472b5cc1cf7f0b626083f5288c98166f`).
- **Authorized bounded isolated real-account check**: 1 owned `CAN_EDIT`
  Session (`gpt-6.2-sol`, effort `high`, existing Codex login used normally
  without agent reading/copying auth files), local setup completed to `READY`
  without Tailnet, `lsof` loopback-only verified, `CreateSession` succeeded on
  first attempt, Turn 1 command approval card verified path-safe (`작업 경로: .`,
  zero host path leaks) and approved once in Chrome UI (`이번만 승인`) creating
  an exact 1-line/29-byte file (SHA-256
  `3c37b85cd7f25271b36036c8544f2e7c5dc9464dae2ec6c062feafb6688cc02b`), Gul
  restarted and reconnected cleanly to the live Run, Turn 2 read-only follow-up
  verified the file without mutation, and UI normal Close confirmed Gul
  `RUN_LIFECYCLE_CLOSED`, Dolgorae `state=closed`, `writer_authority=none`,
  `server_lane=absent`, `event_cursor=36` (`audit.jsonl` SHA-256
  `680aa67be87426b685308785ecaddaf80adbffdea8501ecd331fff5b9309533f`), and 0
  surviving owned processes.
- **Observed Codex 0.169.0 runtime limitation**: submitting a turn whose
  reasoning effort differs from the Profile `CODEX_HOME/config.toml` default
  causes Codex `0.169.0` to emit a second `thread/settings/updated` notification
  before `turn/start` replies, which Dolgorae's fail-closed CallerWorkspace
  guard classifies as `CorrelationMismatch` / `outcome_unknown`. Using matching
  effort completes cleanly; non-policy effort-only notification handling is
  recorded as a post-v0.1.4 follow-up.
- **Promoted Phase 4 H4 evidence**:
  [H4 manifest](../evidence/aquarium/E16-T16/external-handoff/b6f459aef6a1f3c224d1dbd5b16e44e6376ba7dfee72595b9e1008215c156088/manifest.json).
  Inherited 30-minute 3-client fault/reconnect and v12/v13 restore evidence
  from predecessor `8904e66c...` remains explicitly distinguished under Master's
  2026-11-11 and 2026-11-17 amendments. Phase 5 independent cross-verification
  (Gate C / Gate D) remains owned by Dolgorae `EPIC-022` (`TASK-088`/`TASK-089`).

## E16 whole-product audit corrections, 2026-11-22

Conversation now has a filter for accepted Primary user prompts. It reuses the
conversation pages, identifies submissions by their timeline cursor, and shows
one-based accepted prompt ordinals and provider time. It opens the complete
original and matching conversation entry. For reference-only prompts, opening
the item verifies the original and displays its preview. The list and its
pagination leave unselected originals unread.
A separate submission with the same text keeps its own entry. When an explicitly
selected Workspace disappears, New Session retains the draft and requires an
available selection. It refreshes that choice before the first creation request.

Command, file-change and permission approval cards reject reserved paths in
their public command, working directory or path fields. Closed history follows
the provider's opaque continuation tokens and derives a bounded preview from
oversized provider-inline originals. Retained originals can be read without a
timeline fetch after restart. A temporary timeline outage after closure leaves
the authorized cached page visible with a retry control, including when the
provider supplies a matching Run in its error detail. Snapshot refreshes keep
a known history outage visible until the history worker reports recovery.
Older inline rows that retain only a reference use the provider until their
bytes have been observed and retained. The release-readiness test uses
synthetic lifecycle failures so a completed roadmap can pass ordinary
validation.

## E16-T16 integration corrections, 2026-11-20

The first E16 integration audit reopened T16. A synthetic path reached Gul's
command approval projection when it followed a shell redirection operator.
Gul now checks command operands at shell word boundaries. It displays contained
paths relative to `[workspace]` and rejects unrestricted paths before they reach
the public approval card. The check covers the title, message and reason,
including absolute paths inside option values and search expressions. It
preserves valid quoted paths with spaces and rejects home shorthand. The
working-directory field requires a contained path. The browser quotes
arguments whose spaces or punctuation could obscure their boundaries.

New Session preselects an attached, visible Workspace based on the most recent
accepted creation or user prompt for the signed-in subject. If there is no such
activity, the form uses a favorite or the first available Workspace. The form
reports a recency read failure and waits for a manual selection or a successful
retry before offering a default. The session list remains available. The form
opens with the model and effort from Settings. Its collapsed advanced controls
offer only the selected Profile's model and effort pairs with an exact capture
for the Workspace and mode. A change of model clears an incompatible effort.
The first create request checks the expected Profile before allocation.
An explicit preflight refusal unlocks the form and refreshes the available
choices. Uncertain results keep the first submitted choice and original key.
Recovering another attempt leaves that intent intact. Conversation pruning
retains a Workspace use timestamp in schema v21 and deletes the expired content.

On a host with a prepared capture and no managed selection, Gul checks each
option against the Profile named by that capture. A canonical Workspace root
may contain punctuation. Gul recognizes the full root in a typed argument and
still checks path containment and the public display suffix.

The SOT validator fixtures now include promoted Aquarium evidence so they can
check links from the copied documents. The prior Phase 4 package retains its
original candidate identity.

The corrected release build completed 250 scripted Turns in one Session through
actual Dolgorae and Codex 0.169.0. The Gul API returned 500 ordered conversation
items across latest and older pages. The forward read matched the latest page,
and the first Turn's 276,066-byte assistant original matched the expected bytes
and SHA-256. Of 249 follow-up Submits, 132 initially reported Unknown. Status
checks resolved all 132 to Accepted under their original attempt IDs without
resubmission. The evidence does not identify why the initial response was
Unknown. Public Close and owned process cleanup succeeded.

The first instrumented Watch case opened six native streams for seven
Sessions. Its observation deadline expired before it saw an idle heartbeat for
the first Session it checked. The producer schedules that heartbeat after
30 seconds on the stream, and the harness started its 30-second wait before
the stream opened. All seven Sessions closed and owned process cleanup
succeeded. The harness now allows 50 seconds to observe a foreground
projection.

The instrumented rerun observed Dolgorae projections for all seven Sessions.
Native Watch ownership transferred at the six-stream cap. The unfocused
Session finished a Turn without opening another Watch, and clearing focus
released all six streams. A timeline read then failed at the injected boundary
while the Session revision advanced. The read-permission tool continued without
a pending Interaction in Gul, so the case stopped before proving recovery from
the fault. All seven Sessions closed and owned process cleanup succeeded. The
separate READ_ONLY attempt then reached a completed Turn while history remained
degraded. Dolgorae's fixed read-only policy declines both permission and MCP
input requests, so neither attempt established a pending card. The confirmed
Watch evidence remains tied to the instrumented run.

The instrumented `history-read-fault` case passed with one isolated CAN_EDIT
Session. While timeline reads failed, Gul showed the pending protected MCP
input and accepted the synthetic answer. The Session revision advanced from
16 to 23 during the fault and to 27 after settlement. History returned to
`ready` after fault removal. The run completed two WRITE-intent Turns with
no file commands. Public Close reported the Run closed with no Writer, and
five process checks found no owned survivors.

The isolated release rehearsal upgraded v12 and v13 Gul data to schema v21,
then restored only Gul data. Each round preserved the stopped database, all
automatic migration backups, the original Session binding and its public draft.
Each restored Session accepted a follow-up Turn and reached authoritative Closed
after fresh user consent. The scripted runs used no real account or write
effects. Process checks found no owned survivors after the separate fixture
stop. The original seeds and provider carriers were unchanged.

The earlier attempts stopped because the test driver queried a retired table
in the v20 backup. The driver now checks the tables expected at each backup's
recorded schema version and verifies the retained rows and migration digests.
Both corrected runs passed before the subsequent creation-options and approval
projection changes. Those changes affect the option read and approval display
paths. The restoration path creates directly from its exact provisioning input
and exercises neither read.

The final correction candidate passed serial `make test` with Go 1.27.1.
The HTTPS fixture passed 26 checks on each of WebKit phone, WebKit tablet and
Chromium desktop. The original Task and Epic evaluators and both Task Operators
confirmed the scope of their retained evidence. The Coordinator accepted the
correction after the final confirmation of the two remaining source findings.
The previous whole-product audit result and the original member evidence keep
their recorded scope. Successor whole-product validation remains due.

## E16-T16 usable-product completion amendment, approved 2026-11-17

Master approved completing local use on the existing Mac with the existing
Codex login. The remaining deterministic 24-hour/OS-sleep checkpoint is replaced
by injected-time boundary tests and a 30-minute actual-runtime, three-client
functional campaign with transport disconnection, owned gateway termination,
and restart/recovery. Record real elapsed time separately from logical time;
claim neither actual 24-hour operation nor OS sleep/wake. Performance benchmarks,
physical-device checks and Tailscale Serve changes remain outside this checkpoint.

The retained release-tagged candidate app must start without qualification CLI
flags, use the approved 28b7f743/Codex0.169 pair, and complete local setup and
actual-account create/work/approval/result/follow-up/Close. Its app identity,
data and port remain separate from production. Published-provider admission is
unchanged. Local readiness must not require a Tailnet address; remote readiness
retains its existing authorization, TLS and Serve checks. Existing validated
host captures remain the provisioning authority. Actual-account work is bounded
to two owned test Sessions, six user Turns and 45 minutes; authentication files
are used normally by Codex, never read or copied by the agent.

At approval, all other original E16 criteria remained due. Preserve historical
failures and completed members. The canonical roadmap tracks the Task and Epic
lifecycle. Broker sends, push, release and production cutover require separate
authorization.

## E16-T16 Start reconciliation integration, 2026-11-18

Gul imports the optional Start reconciliation contract from the producer
candidate pinned in `contract/current-v2/pin.json` (retired with the v0.1
contract packages and preserved on `legacy/v0.1-h4`). The current
generated contract lock SHA-256 is
`8ce492948a40bfd67f1ebcaf3a34b9e8ad768fff823d8650084c53cbdb4c5ae6`.
Creation recovery uses the original Controller and operation. Gul retains both
the first typed failure and the validated namespace closure proof. A closure
blocks any replay of the original attempt and retains the prompt for explicit
restoration. The original real-account attempts and exact-pair qualification
are still open.

The contract gate, additive wire comparison against H1, API and frontend
reproducibility checks, and focused Go packages passed. The Unix-socket fixture
verified that the optional method stays unavailable on H1 and carries the
original Controller scope on the current contract. The engine tests covered
accepted Run recovery, a lost closure response, mismatched scope, repeated
recovery and durable replay refusal. The browser fixture passed at both
390x844 and 1440x900, including explicit restoration of the first prompt and
creation under a new key. These are isolated consumer results.

The isolated candidate app now defaults to the pinned Dolgorae Start recovery
image. The original Gul settings and provisioning were retained on the
candidate channel at its existing data root and port. The app launched through
LaunchServices without arguments and negotiated the new public-v2 descriptor.
The authorized diagnostic Start was closed without acceptance under its
original Controller and Workspace. The public lookup returned an identical
closure receipt after the candidate restart. The Gul UI attempt and fresh
real-account work remain pending because the Mac session was locked.

After the Mac was unlocked, Gul closed the original UI attempt without
acceptance and retained its first prompt. A fresh capture of the existing
Codex 0.169.0 Profile passed native import. The next writable Start allocated
a Run and recorded a transition to Idle, then reported
`control_socket_recovery_failed` with no Thread or Turn. The verified original
Controller's public RecoverRun and ReconcileRun both returned
`TRANSPORT_FAILURE` with retry forbidden. The Run remains outcome-unknown.
The metadata observer stopped. The Primary Profile refused Stop with
`PROFILE_MEMBERSHIP_INCOMPLETE` and one orphan member. The attempt used one
new session request and zero model Turns. Actual-account qualification stays open.

### Startup census successor check, 2026-11-18

An explicitly selected isolated package ran Dolgorae candidate `c87bb616bdd4`
with a fresh Gul data directory, Dolgorae HOME and Workspace. The public v2
contract and startup reconciliation capability matched the current Gul pin.
The independent native host attachment completed local setup with the exact
validated `gpt-6.1-sol/high` capture. The capture import exercised Gul's
settings service using a fixed file selection in the test driver because
the desktop window was unavailable to automation.

One new writable Start allocated a v4 Run, then reported
`control_socket_recovery_failed` with no public Thread or Turn. The original
Start lookup forbade retry. One RecoverRun bound to the verified original
Controller and current revision returned `TRANSPORT_FAILURE` with unresolved
effect and retry forbidden. Public readback still reported outcome unknown and
blocked writer authority. The matching Primary Profile and its Run were
preserved. The metadata observer stopped, and no model Turns were submitted.
This reproduces the public startup failure on the successor. The exact failing
startup predicate and the affected v4 Profile Stop remain unverified.

The same Gul and Dolgorae executables reproduced the public failure with the
display on and the Mac unlocked. Native window inspection succeeded in that
condition, and console samples bracketed the Start and recovery-required
event. The check used fresh state and a distinct Profile name because the
earlier Profile still owned its fixed per-user socket. One Start allocated a
new v4 Run and stopped before any model Turn. One identity-bound RecoverRun
again returned unresolved `TRANSPORT_FAILURE` with retry forbidden. Writer
authority stayed blocked. The new Primary generation was preserved and the
metadata observer stopped. This establishes that the public failure can occur
while unlocked. The exact startup predicate remains unconfirmed.

### Startup ownership correction, 2026-11-18

Dolgorae's follow-up confirmed `startup_child_ancestry` in both successor
failures. Its instrumented replay identified macOS setuid `/bin/ps` from the
Ouroboros MCP watchdog and separately found persistent tool children affecting
startup quiescence. The predecessor failure still has incomplete ancestry
evidence. Dolgorae's corrected binary distinguishes verified Profile tool
connections from workload and retains startup ownership for cleanup. Its
isolated provider runs proved Start and Close without model Turns.

Gul admitted the producer's local binary by SHA-256 and checked the same v2
descriptor in a newly packaged candidate with explicit isolated launch flags.
Checked setup, one writable real-account creation and two retained Turn
responses passed with Codex 0.169.0. Gul sent one Close. Its 10-second provider
deadline led to an 11.35-second Gul response reporting recovery required. Read
only observation reached Closed in both Gul and Dolgorae 26.84 seconds after
dispatch, with Writer authority NONE. Both owned Profiles then stopped. The
three retained failed Runs and their Writer protection were preserved. Native
picker and approval interactions, no-flag startup of this pair and the remaining
E16 qualification checks are still due.

### Ordinary candidate launch and first tool-backed Turn, 2026-11-18

The startup-ownership candidate now has separate bundle, data, provider HOME
and loopback-port defaults. LaunchServices opened it without arguments. Native
first password and login, executable selection, relaunch, Workspace selection,
host capture import and CompleteSetup passed. The configured pair used the same
provider binary as the successful text-only account check.

The native New Session form created a writable real-account Run. Its initial
Turn started and displayed command activity, followed by the producer's
`turn_outcome_unknown` event. Public readback kept the Run outcome unknown and
Writer ACTIVE. No pending Interaction or expected fixture write was observed.
One state reconciliation through Gul left the public Run unresolved. The
original Run and its Primary Profile remain available for diagnosis. The
metadata observer stopped. The file work, approval, follow-up and Close on
this ordinary-launch candidate remain open.

An accountless scripted Responses comparison used the same Gul and Dolgorae
executables with a separate Profile. The actual Codex app-server produced a
typed read-permission Interaction. Gul resolved it once, then a follow-up Turn
wrote the expected fixture exactly once. One Close reached Closed in both
projections after 25.06 seconds, with Writer authority NONE. This qualifies
the scoped loopback path. The cause of the different real-account result is
still unconfirmed.

### Native command approval correction, 2026-11-19

Dolgorae reported that Codex 0.169 sends `command` as a string in
`item/commandExecution/requestApproval`. The previous decoder expected an array
and lost the Turn outcome before opening an Interaction. The producer's debug
build `fe82adf28a16f87f8b0ab1e5b46dca1d28d090bdd5c91f87922edcc8a131e3d8`
returns that string as one command entry under the existing v2 descriptor.
Its producer-side isolated check completed one command approval and one write.

A Gul loopback run against that build received the pending Interaction but
returned source unavailable for its detail. The bound public Controller read
returned the same summary and stamps, with `/bin/zsh -lc` at the head of the
single command entry. Gul had rejected the executable as an absolute path.
The command card now admits the known system shell forms while checking the
script for private paths. A regression check covers the native form, Workspace
path redaction, private operands, and unrecognized shells.

In a fresh accountless run, Gul showed the command approval while the Writer was
active and the target file was absent. The one-time approval produced exactly
one expected line. The follow-up Turn retained its response and made its own
single fixture write. The first Close response was `UNKNOWN` at 13.15 seconds.
Readback confirmed Closed in Gul and Dolgorae with Writer authority NONE at
28.67 seconds. Both Profiles stopped. The original real-account Run remained
outcome unknown with an active Writer when checked. The real-account retry and
final-pair qualification remain due.

### Real-account approval retry, 2026-11-19

The first retry package opened normally, then rejected its owned gateway
socket after bind and before Dolgorae changed the mode from `0755` to `0600`.
Both Profiles stopped before any Run or Turn. Gul now waits for the private
mode within the existing startup deadline and fails immediately for a different
owner or node type. The next isolated app opened without arguments, negotiated
the pinned v2 descriptor, and listened only on loopback.

The real-account check used the producer's command-approval debug build with
Codex 0.169.0 and `gpt-6.1-sol/high`. In the writable Run, the native command
card appeared before the target file existed. One approval produced the exact
one-line fixture and a completed Turn. The follow-up read back the line. The
non-Git Workspace emitted no file-change projection for that shell write. The
file bytes and scratch diff confirmed the change.

The read-only Run reported a refused write. The effective policy showed read
access, with no Writer, and the target stayed absent. The public event stream
did not include a command receipt for the attempted write. Each Run received
one Close. Both Close dialogs asked for interruption consent because the
producer reported unverified background activity before dispatch. The public
reads showed idle Runs and no pending Interactions. The writable Close briefly
reported `generation_release_pending`, then both Runs reached Closed with
Writer authority NONE. Three user Turns ran across the two new Sessions.
The original real-account failure remains preserved. This check used a scratch
candidate and leaves the no-consent Close case and final-pair campaign open.

### Phase 4 target preparation, 2026-11-19

The native target exporter verifies a Gul release bundle against its package
manifest and the candidate identities in the existing native preflight. It
exports hashes for the images, harness, fixtures, and effect packet. Retained
v12 and v13 recovery receipts and target manifests were verified for Gul
`9f234b612d73398c8f662067e4995e26430341cf2d5c380ac44ef6bfa6511839`
and Dolgorae
`416e579b5ecbcaf51573a45a87b8a52d854ee1de47990f097356c1a3c3a20f6b`.
Those receipts apply to that pair.

The current Gul release app built successfully. The current recovery preflight
refused the command-approval debug image because the provider digest differs
from its fixed release tuple. Final native execution awaits an identified
Dolgorae release build containing the approval correction. In the real-account
retry, both idle Runs needed interruption consent because the producer's
dedicated-lane census reported `UNVERIFIED`. The observed Close results justify
terminal closure with consent. The failed census predicate remains unverified.

### Final producer candidate, legacy restore and runtime checks, 2026-11-19

Dolgorae supplied release image
`ce76fa928e29ed801305b9e8bd2ffc4396d57949f95362199daf5610d152f706`,
with source base `28b7f74377c31b0655468e08d238eeffb9d6dfee` and patch
`be172e77f6893f3df2c0cd0e20ca191af3dbbb712905a31ab5c2c35802d16469`.
Gul binds that image to the checked v2 descriptor and admits it only through
explicit isolated qualification and the separate candidate package. The
candidate app opened without arguments, saved and reloaded the exact producer
selection, negotiated v2, and registered a fresh Workspace through the native
picker. Its connection and data stayed separate from earlier candidates.

The intended release Gul binary
`86c515db0ac3ac91f84d93ace5ed600981a3e380cc39150c02ad67679b59d06c`
passed both legacy restore runs with that producer. The v12 and v13 runs each
verified prior rows and digests, restored the Gul data and original binding,
retained the public draft and live Controller carrier, completed both scripted
Responses, and confirmed the original Close with owned cleanup.

Dolgorae's isolated proof exercised `CloseRun(interrupt=false)` on an idle
writable Run whose background observation was `UNVERIFIED`. Gul's current
REQ-DIRECT-006 and REQ-WRITER-008 require explicit interrupt consent for that
observation. The producer could not attribute the earlier real-account reads
to a specific census predicate.

With the same release pair, the isolated writable Session accepted one
command approval, made the expected single file write, and completed a
follow-up Turn. Its one Close first returned `UNKNOWN`. Gul and Dolgorae
confirmed the original Run `CLOSED` with writer authority `NONE` 29.17 seconds
after dispatch. The fixture Profiles stopped successfully.

The three-client accountless run lasted 1800.006 monotonic seconds. Each
independently authenticated HTTPS client read the original read-only Session
121 times. At minute 10, one client disconnected its Watch stream and resumed
from its original cursor after a Turn. At minute 20, the driver sent
`SIGTERM` to the identity-checked gateway child. A new gateway served the same
Gul host and original Session, and the follow-up Turn completed. All five
scripted Responses completed. The original Close was confirmed, Gul observed
the Session closed, and five empty process observations verified owned cleanup.
The serial `make test` passed through the browser checks.

The final no-flags package still needs its bounded actual-account work cycle.
The owned external Controller reset and verified native adoption, independent
review, and whole-Epic audit remain open.

### Controller replacement and final real-account startup, 2026-11-19

The release-tagged no-flags Gul candidate
`4e25d45a0257e01acdaf8bd89dc689bbfddb558ebf38a77348a7f7898c738c4f`
completed native local setup with the final Dolgorae image. The existing
Codex account used 0.169.0 with `gpt-6.1-sol/high`. Two creation requests
ran in separate scratch Workspaces. Dolgorae allocated both Runs and left them
in `starting` with `dedicated_unstarted` and `startup_ownership_incomplete`.
Gul reported an unknown creation and required host action for the original
requests. Public event history showed one starting event per Run and no Turn
identity. Neither target file was created. The writable Writer remained
`blocked_unknown` and the read-only Writer remained `none`. The two original
Runs and the primary Profile were retained for diagnosis. The accountless
observer Profile stopped successfully.

An independent accountless drill used the same candidate images with a fresh
private desktop and one read-only Run. With its original carrier absent, Gul
returned `PROVIDER_BLOCKED` for operator state and `UNAVAILABLE` for Submit.
The producer event cursor stayed at the pre-attempt value. One external
reset returned a generation-2 Controller. Machine CLI `run status` still
showed generation 1 after the reset. Gul's native picker accepted the new
carrier and refreshed the original Session. A public v2 `GetRun` then verified
generation 2 for the same Run, subject, and installation.

The original draft and conversation survived adoption. A follow-up Turn
completed and the original Close returned `CONFIRMED`. Gul and Dolgorae
observed the Run closed with Writer authority `NONE`. Both fixture Profiles
stopped and five process observations found no remaining owned processes.
Final actual-account write, approval, read-only refusal, and Close coverage
remain blocked at startup. Independent review and whole-Epic audit are pending.

### Startup quiescence candidate, 2026-11-19

Dolgorae identified `runtime_quiescence / startup_quiescence_timeout` on
both retained real-account Runs. Its delayed-Git reproduction matched the
failure on the previous candidate. The historical logs did not identify the
retained child executable. The successor image
`cb10d05f4e1b1e075c13dd5e7d0ea123eba6e982e1ff4480162b281c33bea1d0`
uses the same public v2 descriptor. The successor package uses a separate
bundle, data directory, loopback port and Dolgorae HOME. The ordinary app
process opened without arguments and bound loopback port 17430. Its window was
unavailable to automation.

Gul release image
`8904e66c1fb8178022d9970b0527b0e31f39b4eddffc2f829946cba0e50bcf2f`
passed an isolated accountless writable Start and two Turns with this
producer. One explicit command approval produced the exact scratch write.
The original Close first reported `RECOVERY_REQUIRED`. The two public
projections confirmed Closed with Writer `NONE` 22.44 seconds after dispatch.
Both fixture Profiles and Gul stopped. The previous real-account Runs remain
preserved. This successor's actual-account work cycle is still due.

### Real-account work cycle on the startup quiescence candidate, 2026-11-19

The no-argument Gul candidate
`bc8dd9475230bf2600e83ebe345bf72fe678e6a18c9393a8411c5897fce71e2c`
ran with Dolgorae `cb10d05f4e1b1e075c13dd5e7d0ea123eba6e982e1ff4480162b281c33bea1d0`,
Codex 0.169.0, and the existing account at `gpt-6.1-sol/high`. The local
synthetic password was set through FirstRunSetup. Login, executable selection,
Workspace selection, capture import, and completion used the native UI.

Both isolated Start requests passed their initial response deadline. Gul's
Check result action recovered the original creation in each Workspace after
Dolgorae reached Idle. Each initial prompt was still in its original draft and
was sent once after the original Session became ready.

The first writable prompt asked for a command with an extra shell wrapper. The
producer exposed a pending command but Gul's approval-card path guard refused
the nested absolute shell path. The target file was absent. One Gul Interrupt
settled that Turn, and the plain command on the same Run opened a valid approval
card. One approval wrote the expected single line. The next Turn read the line
back verbatim. The read-only Run reported the requested refusal, had effective
read access and no Writer, and left the target absent. Its public events
contained no command execution receipt.

The two original Close requests settled Closed in both Gul and Dolgorae with
Writer `NONE`. Gul and both owned Profiles stopped. The final census found no
remaining owned process. This used two Sessions and four accepted Turns within
the approved 45-minute window. The earlier blocked Runs were preserved.
At that checkpoint, independent review and whole-Epic audit were still due.

### Final-pair recovery and historical Run disposition, 2026-11-20

The retained release-channel Gul image
`8904e66c1fb8178022d9970b0527b0e31f39b4eddffc2f829946cba0e50bcf2f`
passed both Gul-only restoration rehearsals with Dolgorae
`cb10d05f4e1b1e075c13dd5e7d0ea123eba6e982e1ff4480162b281c33bea1d0`
and Codex 0.169.0. Migrations from v12 and v13 reached schema v20. Both
rehearsals preserved legacy rows, the original Run binding, Controller carrier,
and saved draft. The original Close settled in both cases and the owned
process census was empty.

The same pair ran for 1800.005 monotonic seconds. Each of three independently
authenticated HTTPS clients read the original Session 121 times. At minute 10,
one client resumed its event stream from the original cursor. At minute 20,
a new gateway recovered the same Session after a signal to the verified fixture
gateway. The follow-up and final Turns completed, the original Close settled,
and the owned process census was empty. The default serial `make test` also
passed.

Dolgorae reported Operator abandonment and removal of the three historical
real-account test Runs from their original Workspaces. Its readback returned
`RUN_NOT_FOUND` for each Run and Writer `none` for each Workspace. The
session records are `aborted` and the original Start or Turn outcome remains
unresolved. One deletion left no process registrations for the Run. For the
two runs with incomplete startup ownership, the recorded Worker and Dedicated
Server were absent. Dolgorae retained their runtime locators for deferred
cleanup. Full descendant absence remains unverified for those two Runs.

The [Phase 4 member evidence](../evidence/aquarium/E16-T16/external-handoff/8904e66c1fb8178022d9970b0527b0e31f39b4eddffc2f829946cba0e50bcf2f/manifest.json)
records final candidate identities, campaign outcomes, reused coverage and
its applicability limits. E16-T16 completed under delegated member acceptance.
The whole-product audit and final acceptance remain due.

## E16-T16 local setup and isolated package channel, 2026-11-17

The candidate package now stamps its channel at build time and uses a separate
bundle identifier, default data/log name, port and private provider HOME. Provider
state stays outside Gul data so Gul backups cannot include producer-owned files.
The default provider HOME is `~/.gul-candidate`; the longer Application Support
sibling exceeded the existing gateway Unix socket limit before any child launch.
The short private root preserves that limit and the existing gateway lifecycle.
Both command guards run before ownership effects; the offline wizard can open
before executable selection. Saved candidate executable selection survives a
normal restart. Explicit diagnostic candidate flags retain their existing guards,
and ordinary packages retain published-provider admission.

CompleteSetup no longer requires Tailnet. Native authority, revision checks,
Workspace revalidation, writable capture selection and unchanged current-provider
validation remain required. The UI follows that local readiness rule and presents
remote connection preparation as optional. Unapplied host changes still block
completion. Engine observation, focus, lease and history calculations now share
the existing injectable logical clock; default wall-clock timers are unchanged.
Boundary tests do not establish actual 24-hour operation or OS sleep/wake.
Full current-account and duration qualification remain required for T16 closure.

The retained candidate `f2cb03eb056d7c8a083ab2dd050cc8333f8b98171378dc6b250587a7c9697527`
completed password/login and local setup through its native UI, including exact
provider selection, Workspace registration, capture import and `gpt-6.1-sol/high`
defaults. The first actual-account creation then remained unresolved. Its original
public outcome check required operation reconciliation; two public Run listings
returned no Runs. No duplicate creation or model Turn was submitted. At that checkpoint the
startup cause was unestablished; an empty Run listing did not prove absence of
original effects. The later approved ten-minute diagnosis sent one fresh public
StartRun request with the same real-account Profile and no SubmitTurn. Dolgorae
returned INTERNAL_ERROR/UNKNOWN/UNRESOLVED with retry forbidden. Its original
operation lookup returned unresolved with no known subjects. Exact Profile Stops
and the final public process census confirmed cleanup.

The startup blocker is Dolgorae commit `28b7f743`'s numeric losslessness guard in
`src/run.rs`. The observed Profile includes valid floating-point timeout values
`3601.0`, `30.0` and `7501.0`. JCS emits their integer forms; the guard compares
serde_json Values and rejects the changed numeric representation. In
`caller_start_digest`, this produces INTERNAL_ERROR before the startup reservation
is persisted. An isolated harness copied the production guard and JCS module
verbatim, used the actual public Profile snapshot and matching dependency
versions, and reproduced rejection. Canonical numeric representations and an
integer control passed; the float and integer controls have identical JCS bytes.
Gul's UNKNOWN failure branch separately discards the typed original error code,
and absent startup records remain unresolved in the producer's public lookup.
No production fix or real model work cycle is established by this diagnosis.
This remains a blocking qualification result, not acceptance or release.

## E16-T16 new-creation runtime display readiness, 2026-11-17

New Session previously allowed fresh creation after defaults loaded even when
the separate Profile query was pending or failed. The Codex version and
Unverified label could therefore be absent before creation. Fresh creation now
waits for the selected Profile's runtime display. Pending reads show their state;
failed or missing reads offer an explicit retry. Existing frozen requests and
original-key recovery retain their own guards and do not require a fresh runtime
selection. This changes no server eligibility or compatibility policy and adds
no consent checkbox.

The mounted Chrome regression reproduces the enabled button before the fix.
Afterward, delayed and failed Profile reads block fresh creation, original-key
recovery still works, and a successful retry shows Codex 0.169.0 as Unverified
before creation. The first test attempt used an incorrect button label and
remains a test failure, separate from the actual reproduction. Type checks,
frontend/API tests, checked-bundle generation and the release package build pass.

The refreshed intended release app also passes a fresh headed-browser campaign:
the version and Unverified label appear before creation, two requests complete,
a saved draft and both results survive reload, and the original UI Close reaches
Closed. Its public cleanup receipts and five empty owned-process observations
confirm cleanup. A transient attention state and one console error were observed
during Close; this campaign does not establish a clean console. The tested Gul
image is `926cf6d93b5928521921b48c29155f30a2d54d56d0d1188d4d4fb485a33da9c7`.
The retained app is not installed or published.

An earlier attempt created a Session with a name different from the harness's
owned intent and failed identity validation after its first result. Its later
public cleanup uses the original verified Controller and is separate from Gul
UI Close qualification. That failure and the intervening failed cleanup helpers
remain unchanged. Earlier release and diagnostic proofs retain their own image
identities and applicability. The selected technical review predates this local
correction; its remaining mandatory findings and whole Task/Epic gaps stay open.

## E16-T16 successor core diagnostic correction, 2026-11-17

The first current-tuple `core` invocation fails before proving unknown Submit
replay. The harness admits the exact Codex169 successor, but the diagnostic
Gul hook omits that selector and forwards the armed Submit normally. The public
attempt is Accepted. This is a local diagnostic capability mismatch, not a
producer defect or a failed release fault injection. The original driver and
supervisor remain failed. Custody recovery retains the same Session, Controller
and Close key; public Runs subsequently reach Closed with no Writer or active
Turn. Exact Profile Stop and five empty owned-process observations establish
separate physical cleanup. An intermediate recovery helper also fails and is
retained separately.

The diagnostic-only selector now admits the exact successor digest for the
existing presend fault and original-key lookup recorder. All existing material,
private-root and one-shot guards remain. The regression fails before the fix;
focused native checks pass afterward, as do ordinary and release/native-tag
inertness checks. This change enables no release hook or other fault campaign.
A fresh actual core invocation then passes on the corrected diagnostic image:
original-key unknown lookup/replay, three WRITE effects, typed decisions,
restart/reconnect and logical closure of both original Sessions. It uses 13
accountless local Responses requests and one MCP decision, with no protocol or
cleanup error. The identity-checked Primary fixture receives its planned SIGTERM;
five empty owned-process observations establish physical absence. This is
scoped diagnostic evidence, not a release fault-hook result or whole-Task pass.
An intervening preparation attempt used the wrong observer confirmation key and
was refused before driver startup, model calls or Session creation; its original
failure remains separate.

A separate fresh run of the retained release app also completes native picker
reselection of the original Controller, then a second scripted Turn and original
whole-session Close. Both public Controller identities remain unchanged, the
window exits successfully, and the corrected supervisor passes with exact public
Profile Stops and five empty owned-process observations. This proves reselection
of the original authority, not external reset or replacement-Controller adoption.
The earlier desktop and cleanup failures remain failed.

## E16-T16 desktop prerequisite diagnosis and recovery, 2026-11-17

The private desktop import refusal described below came from an omitted test
prerequisite. Preparation kept the Policy's qualified observer Profile running;
the desktop supervisor started only the Primary. In a fresh accountless fixture,
both unchanged provisioning inputs pass with the observer running, fail after
its exact public Stop, and pass after its exact public Start. The public Policy
diagnostic identifies the missing observer with `COMPATIBILITY_REJECTED`,
`profile_observation` and `profile_server_unavailable`. This diagnosis requires
no producer repair or further broker inquiry.

With the observer started before Gul, the same retained release app accepts the
capture through its native picker. Actual Wails setup/login, native Workspace
registration and one read-only Session succeed. Two ordered local scripted
Turns complete, the second draft is saved, and the original whole-session Close
reaches Closed in both the UI and the public Run inventory. The catalog's
advertised default remains gpt-6.1-sol; gpt-5.6-luna/low is the explicit fixture
selection. These observations supplement the original failed case, which remains
failed.

The owning window exits with code 0. The supervisor then refuses its Primary-only
cleanup because both Profile pairs remain in the census. It sends no signal.
Separate exact public Stops for the observer and Primary succeed, followed by
five empty owned-process observations. The failed supervisor result and cleanup
recovery remain separate. The corrected procedure starts the observer before
Gul and stops it before Primary cleanup. CompleteSetup remains disabled without
a safe connection URL. Ordinary no-flag S1, live external reset/adoption, the
whole functional matrix and Phase 4 delivery remain unqualified; the original
account, soak, review and acceptance boundaries remain.

## E16-T16 private desktop qualification extension, 2026-11-17

Master approved current-Mac private desktop qualification for the pinned
Codex169 successor after reviewing the serve-only limit. Both affected Task
and Epic plan scopes pass; the original whole Task/Epic result remains negative.
The command guard now permits only that selector to own a desktop, with both
settings-pass identity/HOME/data/port/tailnet checks intact. H3 and supplemental
desktop selection, diagnose and launchd remain refused. The desktop invocation
has no subcommand. Source tests and fresh runtime evidence are recorded below
when observed; the extension itself establishes no native result.

CompleteSetup still requires a safe connection URL. The bounded envelope permits
no Tailnet/Serve changes or fabricated readiness. Record reachable setup/login,
native selection and session behavior separately, and preserve full S1 and
ordinary no-flag launch as unqualified. Account24h, full matrix/docs/Phase4,
selected review and Task/Epic acceptance retain their existing boundaries.

The new regression first fails because the successor desktop is refused, then
passes after the bounded guard change. Default and release command/gateway
checks pass, as does the release/native_gate_b candidate matrix. They include
saved-tailnet refusal through the actual default desktop syntax, with unchanged
configuration and no owner/provider effects. The intended release package uses
Gul SHA-256 `545f2f44787e6a768f49248feb5b5dfd54d6e5c067c0ec7c4219e00932780ff4`
and package-manifest SHA-256
`7e13d0c450ea474dd672e673a246d419862356c4f51587b2f4450f4b2eb20039`.

That app owns a fresh Wails desktop and core on the sealed private loopback
port. Actual synthetic password setup/login and native folder registration
pass. The actual catalog retains Codex 0.169.0 Unverified; selecting the fixture's
gpt-5.6-luna/low, general Role and prepared policy saves the defaults. Native file
selection returns the exact prepared modern capture, but its import is refused.
The unchanged file passes Gul's loader with two inputs. Read-only public-v2
calls to the actual running private server accept GetProfile and its context,
but reject ValidateProvisioning for both inputs with COMPATIBILITY_REJECTED and
REQUIRED_CLIENT_ACTION_FIX_REQUEST. Earlier bootstrap validation had accepted
both inputs through its own server. These observations establish a current
integration blocker, not its root cause or a producer defect.

One original read-only UI creation then refuses with host setup required and
offers the same-request check. No retry, alternate key or accepted Run follows.
The fixture records zero Responses, zero MCP decisions and a public empty Run
inventory. Controller selection/adoption remains unverified. CompleteSetup
remains disabled without a connection URL; no readiness or network guard is
bypassed. The native case remains failed for its blocked capture/create path.
Closing the exact test window exits its owning process with code 0, removes the
listener and completes exact provider cleanup with five empty owned-process
observations and no cleanup errors.

A first packet draft retained stale ports and was refused before app/model
execution; the corrected packet uses the actual fresh bootstrap ports with
unchanged guards. UI lookup by bundle/name was ambiguous across Gul copies and
briefly observed another loopback window without input. Only the subsequently
verified physical-path test window received actions; the unrelated process was
not closed or signaled. A separate diagnostic server start was refused as
already running; subsequent public diagnostics attached to the existing socket
without replacing its owner. These are retained execution limits, not clean
uninterrupted startup or whole-campaign passage.

## E16-T16 successor creation-policy continuation, 2026-11-17

T16 and E16 remain In Progress. Master approved the Dolgorae checkpoint
`28b7f74377c31b0655468e08d238eeffb9d6dfee` and the bounded Gul creation-policy
correction. The received packet's manifest and all 23 files were checked.
Its unchanged public-v2 proto matches the existing contract pin; no upstream
contract regeneration or installed-tool change is needed. Producer success
remains producer evidence, not a Gul result or formal H3 replacement.

The successor source adds the explicit `dolgorae-codex169-28b7f743` isolated serve
selector and a shared new-creation predicate: Compatible or Unverified,
Codex >=0.169.0, no blockers and the dedicated lane. Both managed defaults and
direct host-prepared creation check the current Profile name/server/catalog
before Controller allocation and persistence, then require unchanged captured
input from the same server. Existing attempt lookup remains ahead of that gate;
existing Controller refresh permits Unverified without applying the floor.
An additive generated Gul `runtime_unverified` field exposes version/status
in Settings and New Session. Product defaults still use the advertised catalog.

Independent Task and Epic plan scopes cover all original22 parts. Their scoped
plan results pass while the original global product gaps remain negative.
CO retains sole writing authority. The original staged18 candidate is preserved
separately; no checkpoint commit or Task/Epic acceptance is claimed.

Focused provider/settings/engine/host/API/gateway/command tests pass. They cover
version parsing/floor and future Unverified admission, unavailable authority,
no allocation/persistence/StartRun after refusal, original-attempt lookup and
below-floor accepted Controller adoption. The first added test used a wrong
field name and failed compilation; its corrected run passes. API/frontend
generation and the integration consistency check pass. These checks are not
new-pair native or browser qualification.

The new browser fixture prepares managed settings and a Workspace but seeds no
Session or Turn. It seals the exact prepared Primary key, starts that generation
after baseline capture, and admits only the fresh UI create/two-Turn/Close case.
The earlier fixture compile error from a wrong Settings method name is retained;
the corrected focused driver and Python browser checks pass. The complete
test-unit gate exits 0 with degraded extraction; the integration check and
test-e2e exit 0. The later first-Turn observer assignment correction passes the
affected race fixture suite. The subsequent supervisor classification change is
limited to reporting shared OS temporary additions.

The intended release package's executable SHA-256 is
`33e9fdd6360f160d4bef7523d0a4a9e186c6fc28a61af679c0d3e4bc3cbe7fd1`.
The actual 28b7f743/0.169.0 headed Chrome run creates a fresh read-only Session,
displays the first response, saves/reloads the second draft and displays its
distinct accepted Turn and retained response. New Session and Settings both
show Unverified; Settings retains the actual advertised default separately from
the fixture's selected tuple. One UI-confirmed Close eventually reaches Closed
without a replacement Close or Recover. During closure, the UI briefly shows
stale/recovery attention and one GetOperatorState 400; an uninterrupted
clean-console path is not claimed. Authentication and host prerequisites were
prepared through fixture APIs, so full first-run UI/login remains unqualified.

The original supervisor result remains failed: it classified 11 unattributed
shared OS temporary additions as cleanup errors. The driver exits 0 with
functional completion, logical closure and owned Gul Stop. Two scripted model
requests match the two UI inputs, with no protocol failures. Own Chrome socket
cleanup, exact observer Stop, closed-Run/Writer-none Primary teardown and five
whole-owned physical-absence samples pass. The added names are shared
observations, not proof of this fixture's writes. None is deleted by name.
The source now records those unknown additions for the fresh case, as the
existing publication case does; owned identity/absence guards are unchanged.
This disposition preserves the original failed campaign. A separate fresh
headed run after the reporting correction passes with the same exact release
Gul and driver bytes: UI creation, two distinct accepted Turns, draft revision3
across reload, original Close and independent owned cleanup. Six shared OS
temporary additions remain unattributed and untouched. This is bounded
read-only flow evidence; prepared setup/login and the other original duties
retain their limits.

The first independent result assessments retain the original22 current gaps;
none accepts the whole member. They also identify a misleading capacity banner
after Closed. Stream allocation intentionally excludes Closed and
Closing-with-attention, while the former freshness calculation treated any
viewed actor without a lease as capacity-degraded. Freshness now uses the actual
stored Summary: Closed reports polling and Closing-with-attention reports stale.
The stream scheduler, ownership, Close and recovery rules are unchanged.
The regression fails in four lifecycle/retiring-lease cases before the fix and
passes afterward, together with affected Close/operator-state race checks.
An initial test setup failed on an uninitialized test-only map; its corrected
baseline exposes the actual behavior defect. This product change invalidates
the earlier package's applicability to the corrected banner. A new intended
release package has executable SHA-256
`9f234b612d73398c8f662067e4995e26430341cf2d5c380ac44ef6bfa6511839`.
Its actual successor lifecycle run passes, including a visible Closed Session
reporting polling. Transient Close attention
and the operator-state 400 are retained separately; their complete cause and
general frequency are not established by the banner correction.

The new `release-lifecycle` harness case requires the exact successor tuple and
a release Gul image without compiled native fault seams. It covers two isolated
WRITE effects, ordinary/protected answers, follow-up, writer refusal and
original-key lookup, retained draft/event reconnect across restart and original
Close. The existing `core` still requires its injected original-key replay and
three WRITE effects. The release run exits 0 with 11 scripted Responses requests,
one protected-input decision, two WRITE effects, retained draft/event convergence
and two original Sessions observed Closed. Logical closure, owned Gul Stop,
exact observer Stop and identity-bound Primary teardown all pass, followed by
five empty owned-process observations. Two shared OS temporary additions remain
unattributed and untouched. The two Closures retain transient attention and
operator-state read failures; this result does not establish an uninterrupted
clean-console path.

The separate intended-release recovery harness uses canonical v12 and synthetic
v13 seeds, the documented paired backup/verify and Gul-only restore commands,
and the same intended release image. It compares full stopped-database schema
and rows, preserved legacy rows and migration digests, automatic pre-upgrade
images, the original binding and creation key, retained public draft and a
distinct follow-up Turn. Provider state is never restored. Its first actual v12
run fails after the first Turn/draft because the harness incorrectly requires
byte-identical restored migration images. All eight images retain equal schema
and rows: the documented command consistently snapshots SQLite files, which
does not promise byte identity. The corrected oracle compares logical contents
and retains both file hashes. That failed run remains failed; neither its
preparation nor offline checks establish a successful recovery campaign.

Separate fresh v12 and v13 executions then pass on that same release executable.
Each uses exactly two scripted Responses with no tool decision or WRITE effect.
The documented backup/verify/restore commands run six times per case; actual
Gul migrates to schema20, retains the legacy rows and digests and reopens the
final restored copy with the original binding/creation key and public draft.
All eight v12 and seven v13 automatic migration images preserve schema and rows;
the live carrier bytes and permissions stay unchanged. Each accepts a distinct
follow-up Turn, observes the original Session Closed and independently completes
owned physical cleanup. The first failed v12 run also receives a separate
generated-public-API original Close and identity-bound teardown after diagnosis;
its original result is not reclassified. The v13 seed is synthesized from the
immutable migration13 authorities, not produced by a historical Gul binary.

The same exact release app also passes an actual Wails/WebKit attachment check.
Its initial password-setup screen loads from the sealed loopback owner. Only the
original headless and attached desktop processes exist; closing the window
leaves the original headless owner verifiable. No password, account, Session,
Turn or model request is submitted. Owned host/profile cleanup and five empty
process observations pass. An initial app-path observation reports no window
while it loads; a bundle-ID observation then reads the exact sealed port.
This covers native delivery and attachment, not full S1. At that checkpoint the
approved candidate was serve-only. An attached window cannot give its headless owner a native
folder or Controller picker, so full S1 and the external-reset/native-adoption
drill remain unqualified under this envelope.

Operations now states the hard-link prohibition/residual boundary and the
fail-closed database/Controller-loss procedure. Its external credential/reset
command shape is checked against the exact successor source and advertised
Machine CLI, without performing a live reset. The implementation retains the
same public-gRPC production path; terminal reset remains an external operator
operation. This documentation work is not a successful installed-data or
native-adoption drill.

The affected TO2 assessment identifies a fixture concurrency defect: the release
budget check and counter increment were separate, and recovery input ordering
was checked before reserving its ordinal. Two concurrent handlers could both
pass. Deterministic interleavings reproduce both defects before correction.
The shared response path now reserves its ordinal under the transport lock;
the release budget and recovery order checks share that reservation. The
release case uses only its bounded Gate-B response path. The two regressions
pass after correction. This changes Python fixture admission, not Gul or
Dolgorae. Earlier actual 11/two-response counts and their original source
bindings stay valid within their recorded scopes; no overrun was observed.

Technical review, final campaign reconciliation and the remaining original
obligations remain due.

All earlier failures, original H3 evidence and their image limits remain.
Account/deterministic24h authority, the remaining original campaign and Phase4
package, whole-Epic acceptance, H4 and publication remain separate. Performance
and current physical-device checkpoints stay suspended under Master's directive.

## E16-T16 packaged-H3 qualification checkpoint, 2026-11-16

T16 is In Progress. Its independent Task/Epic plan scopes are ready. CO admitted
a bounded correction after affected TE/TO plan review: the release-tagged app
can explicitly select fixed H3 for isolated serve qualification. The default
published admission and supplemental release refusals remain. Pre/post-settings
guards also protect the real OS account's production data when HOME is private.
Focused command/gateway races and full release and release/native-gate checks
pass. The first focused attempt failed because a new test used an invalid
tailnet hostname; its corrected fixture passes, with the original failure kept.

The intended v0.1.0 app was built before native qualification, without installation
or publication. The manifest records dirty source based on `d5c6bcc`, release
build tags, Go 1.27.1, bundle metadata and checked frontend inputs. Its executable
SHA-256 is
`f0b1f3dab8551ac3f8af3e54a993dd296a51af91c731f80b6dc419546e34258f`.
A byte-identical private copy passes the existing actual-H3 build-replacement
case: previous Gul creates the Session; the current app preserves its identity,
history, draft and backup through upgrade, accepts a new follow-up Turn and
observes final authoritative Closed after one retained consented Close. The
Close passes through RECOVERY_REQUIRED/RECOVER, a failed_precondition read and
closing/attention/EXTERNAL_REPAIR before convergence; it is not an uninterrupted
happy path. The fixed producer is source
`d40303b4df3a95acf3ba2758e54a46d6d2838e40`, executable SHA-256
`e676dabc8b6ea2703cdf21003bddf572a5d18be48d53a923525df0bd3b1ead1d`,
with pinned Codex 0.164.0 and scripted loopback Responses. There are three model
requests, no MCP decisions, no protocol/cleanup errors and no owned process left.
Primary fixture cleanup uses an identity-rechecked SIGTERM, separately from
product Close; normal_Profile_stop is false and five absence samples pass.
This case does not prove fresh creation by the current image or managed UI setup.
The driver has native_gate_b tags; the tested Gul has release tags. The original
harness result's generic build label is retained and corrected by the exact
package/copy receipts, without rewriting its verdict.

Actual headed local Chrome then reads the same closed Session from the original
packaged executable. Inbox, both user/final-response history pairs, the result
tab and diagnostic view are readable; Submit stays disabled for the closed
Session. Authentication uses a real synthetic-fixture API Login with a private
cookie handoff, not a claim of headed password entry. Aside was unavailable;
Chrome uses a task-owned temporary profile and a private TLS SPKI pin. The UI
continuation makes no model, Run, Turn or Submit request. Browser/Gul/provider
processes settle with no remaining owner process; the private cookie file and
browser profile are removed. Independent review identifies missing Gul version
in this package's diagnostic view. Packaging now stamps the numeric product
version from the same authority as Info.plist and the manifest; unstamped builds
retain module-version/unknown behavior. Rebuilt release executable SHA-256
`d964107716561dd39e5867f920bec918f4838700710632ca66ebb5e082a77dcd`
passes an actual authenticated HTTPS GetSummary: Gul is 0.1.0. The provider path
is deliberately absent, so this read starts no provider or model work. The first
probe omitted the required CSRF header and was refused with 403; the corrected
probe uses Login's actual token. Both owned hosts exit cleanly. This version-only
correction reuses the earlier functional contribution with its original image
identity and source applicability, without claiming a fresh native lifecycle.

New Session remains blocked: the actual H3 catalog has no compatible Profile
defaults, even after local name/instruction input. Earlier fixed-H3/0.164 and
withdrawn 0.166 qualified-start refusals remain original evidence. No compatibility
classification, candidate pin or required creation path was relaxed. The
packaging correction resolves artifact admission, not this integration gap.
There is no new producer-code defect verdict or outbound request.

The optional SOT release-readiness mode now rejects missing explicit whole-v0.1
promotion/evidence, undispositioned Recommended items and incomplete required
Tasks/Epics. Existing Current State and Recommended tables remain the owners;
no dispositions are populated. The normal development gate remains separate.
Synthetic positives and 23 negative release cases pass. Affected review adds
required-row/fallback validation and excludes fenced examples from evidence
headings, including duplicate-slug collisions. An initial fixture
incorrectly removed historical prose needed by another SOT invariant; the fixture
now preserves that prose. No real requirement or lifecycle was promoted. The serial `make check test-unit`
passes with exit 0 and no extracted failures; its degraded extractor status does
not replace the command result. This includes the changed native Python metadata
checks. Only the affected SOT fixtures rerun after the final guard correction;
unchanged Go/frontend/native contributions retain their applicable results.

The actual package contribution does not establish Wails, fresh S1/S2 creation,
all S1..S10 final-pair flows, final-pair v12/v13 restoration, documentation dry
runs, independently authorized real-account work or the original deterministic
24-hour three-client obligation. Master's current directive suspends performance
measurements and physical-device/Serve checkpoints; it does not silently waive
other original criteria. T16 completion, the retained Phase 4 evidence package,
whole-Epic acceptance and H4 remain open. Private runtime state is retained only
for evidence consumers, with no active process; runtime paths are not durable
publication evidence.

## E16-T15 security qualification accepted, 2026-11-16

T15 starts from accepted T14 commit `7026620`. Independent Task-plan and scoped
Epic-plan assessments cover all 27 current criterion parts. They approve the
qualification approach, not the product result. Result review found two existing
Gul defects: missing structured diagnostic references and a fixed conversation
retention period. Neither establishes a secret leak or a producer defect.

The logger now emits fixed JSON fields for Gul, the sole provider, the local Gul
process and a per-owner correlation. It accepts no caller metadata. Real host
start/stop records retain the same correlation and exclude the host's actual
authorization identities, their digests and encodings. Existing child-stderr,
oversized-line, rotation and ownership protections remain. The focused logging/host races and serial
`make check test-unit` pass. The unaffected five local browser campaigns retain
the accepted T14 serial result. C1 received three positive assessments, but CO
retains the two opposing assessments and does not accept that candidate. Their
configurable-retention finding is corrected in C2 through the existing trusted
host configuration and retained production read engine. Default and shorter
cutoffs, the exact boundary, active rows, drafts and invalid settings pass focused
checks. The other remaining item is evidence: actual authenticated GetSummary
from the admitted H3. The narrow `diagnostics` case adds that read without a Run,
Turn or model request; existing canary and authority-loss tests retain their
separate scope. The fresh actual diagnostic read passes: H3 0.1.4/public-v2 is
ready, schema 20 is observed, capabilities are bounded, and a new database has
no checkpoint or Controller binding. Unauthenticated access is refused. The
source-built Gul and absent Tailscale binary truthfully report `unknown` versions;
this is not release-identity evidence. The receipt records zero Responses/MCP
requests, no protocol/cleanup errors and no owned processes remaining. Affected
assessments confirm all 27 current due parts. Original TO1 closes its retention
and diagnostic findings; TO2 closes retention and retains its earlier logging
closure. TE and EE confirm the affected result. The Codex technical operation
approves the correction with no new findings; current focused races, serial
`make check test-unit` and final SOT/diff gates pass. CO accepts this member
result under Master's standing delegation. T15 is Completed and T16 is In Progress;
exact commit verification remains a separate boundary.

### Current security evidence map

The table identifies behavior and original evidence to reconcile before
acceptance. Existing test execution is reusable only with its affected inputs;
the T14 serial gate is not a fresh T15 native execution. The changed logger
requires its own current checks. Passing raw logs are not reopened.

| Current obligation | Behavior and evidence sources | Applicability and limits |
| --- | --- | --- |
| REQ-HOST-006 and exact admission | Gateway production/development-candidate and per-method admission tests; accepted T14 actual core and replacement contributions | Missing, changed or incompatible executable/contract/schema/method/security/instance cannot open mutation authority. Constructed production positives do not prove a released v2 package. Formal H3 and supplemental native inputs remain separate. |
| REQ-CTRL-004 and Controller carriers | Controller exclusive-schema/durability, replacement/race and protected-root tests; engine attempt canaries; API staged read-error privacy; process-stderr tests | Credentials travel only through validated backend carrier references. Raw values, digests and applicable encodings are excluded from ordinary metadata, logs and browser surfaces. Accepted native protected-input scans retain their original scope. |
| REQ-CTRL-007 and Operator absence | Product port/method, assembly, process, API, storage and diagnostic inventories; actual T14 Controller-only product calls | Gul's OperatorService/OperatorView are UI/application names, not Dolgorae Operator capability access. Producer fixture provisioning and cleanup remain external to Gul product DI. No Operator carrier or gated operation is added. |
| REQ-DATA-004 and amended replay ownership | Private replay exclusive/mode/digest/path tests; engine restart/CAS/shared-attachment regressions; storage ownership and terminal-release tests; accepted T14 loss/restart | Modern immutable content may occupy its approved private content store, never attempt/log/Push/browser metadata. Open-attempt and current-draft references independently retain attachments. Historical legacy StartRun expiry keeps its original version; no global 72-hour purge is applied to modern uncertainty. |
| REQ-OUT-003 and safe activity | Provider v2 event/activity allowlists and reasoning canaries; storage safe-activity and subject-isolation tests; current browser activity projection | Hidden reasoning, thinking and summaries are not result content or diagnostic metadata. Safe command/activity fields remain the checked, explicit presentation class. |
| REQ-OUT-005 | Provider ReadFailure, API closed read-error and engine secret-bearing mutation-failure tests | Private causes remain available internally without rendering their messages, paths or payloads. Typed status/stage/action tokens are bounded; a failed read grants no mutation or result access. |
| REQ-OBS-001 | Structured-record lifecycle/stderr test, actual host ownership/start/stop test, subprocess stderr, oversized input and rotation tests | Generated log references identify the local Gul process and log owner, not a provider Run or authorization handle. Raw and derived secrets cannot become reference fields. Existing historical text logs retain their old format until rotation. |
| REQ-OBS-002/003 | API, host and storage diagnostic tests; accepted T12/current browser summary/view/copy/fallback checks | Held local facts provide closed versions, capabilities, compatibility, reachability, checkpoint, safe errors and binding health. No raw error, carrier/socket path, Operator operation or App Server ownership is exposed. Browser clipboard and provider substitutes retain fixture scope. |
| REQ-QA-009 file escape and Controller loss | Controller/picker/private-root, FileService browse/preview/Markdown/Git/image/watcher and adoption tests; accepted native carrier and T14 recovery evidence | Direct private paths, traversal, aliases, root replacement and overlap fail closed. Existing hard-link deployment prohibition/residual remains; no universal hard-link exclusion is invented. Lost Controller authority blocks mutation until host-controlled verified adoption; reset remains external. |
| Protected answers, Push and multi-client behavior | Interaction rejection/lost-response/restart and SQLite/WAL/backup canaries; authenticated API/CSRF and Hub isolation; Push rollback/private-source tests; accepted mounted-browser Push/current-card checks | Protected bytes stay in transient user input and the one authorized request body, never server responses, retry material or persistent browser stores. Notifications carry only version/kind/opaque session identity and cannot approve. Foreign subjects and stale cards fail; same-subject clients follow provider receipts and fresh reads. Vendor/OS/device delivery remains unqualified. |

The retained T14 core evidence uses formal H3 source
`d40303b4df3a95acf3ba2758e54a46d6d2838e40`, executable SHA-256
`e676dabc8b6ea2703cdf21003bddf572a5d18be48d53a923525df0bd3b1ead1d`,
and pinned Codex 0.164.0 with scripted loopback Responses. Its native functional
result passes with original cleanup/protocol outcomes retained; it explicitly
does not claim full M2 or whole-Task success. The separate d1 Specialist tuple
and Codex 0.167.2 evidence do not replace it.

No new producer request, account or device operation follows from this map.
The bounded T15 native diagnostic read retains the existing private fixture
bootstrap and cleanup; it does not repeat the full lifecycle campaign. T16 retains intended final bytes/pair, final flows and the
remaining authorized campaign. Original failed campaigns, ABORTED continuations
and suspended measurements remain unchanged. T16 and the Epic are not complete.

## E16-T14 integration and fault result accepted, 2026-11-16

CO accepts T14's scoped integration result under Master's delegated member
authority. Independent Task and Epic-contribution assessments reconcile every
original due part, and the separate static technical review identifies no
actionable defect. The mandatory serial gate passes. This member closeout
advances security qualification to T15; T16, whole-Epic acceptance and H4 remain
open.

The accepted composition combines actual lifecycle loss/replay/restart and
worker recovery, preserved drafts and shared attachments, historical Gul build
replacement, native Specialist queue/reuse/collaboration and complete
individual/published/Group/merge/synthesis reads through Gul. Earlier stream
and large-history fixtures retain their own source and executable bindings.
The evidence map below records those distinctions.

Original failed campaigns, ABORTED outcomes and separately successful
continuations remain unchanged. Current consent guards have offline coverage;
full native Case 6, standalone native retryable-refusal and latest-pair handoff
are not newly qualified. Final S1 creation/defaults, full security and final
artifact/pair qualification retain their later owners. Earlier in-progress
entries describe their original checkpoints, not the current member status.

## E16-T14 completion evidence map, 2026-11-16

This map reconciles the T14 row, REQ-QA-001/007/008/010 and the joint
qualification matrix with the accepted contributions below. The mandatory serial
`make test` passes on the corrected candidate. Independent technical and member
assessments support CO's delegated acceptance of the T14 due scope. Historical
evidence retains its original source and executable binding; current source
checks establish affected compatibility.

The first final gate failed an adoption-drain test that still expected the old
collapsed provider error. Its assertion now requires the exact verification read
stage and original injected cause, while retaining worker drain, fresh mutation
guards and observation resumption checks. The focused race regression passes.
An intervening full run reached its execution limit during the browser facade;
it remains timed out. The subsequent complete serial gate passes, including
all five registered local browser fixture campaigns. Those fixture results do
not extend actual-native or device qualification. Original failures are retained.

| Due integration obligation | Implementation and reusable evidence | Applicability and limits |
| --- | --- | --- |
| Credential schema/ownership, Workspace bootstrap and socket ownership | Generated public-v2 transport and isolated native preflight; accepted T3/T4 and T14 core creation, public provisioning validation and environment capture | Actual executable smoke plus deterministic rejection fixtures. No private API or production Machine CLI fallback. S1 wizard/default presentation belongs to T9 and final T16 qualification. |
| Typed projections, protected-input recovery, events and error additions | Provider v2 projection/event tests; engine Interaction/recovery tests; T14 corrected core native WRITE, permission/protected input and reconnect | Current read-stage/classifier regressions cover terminal and joined errors before mutation. The original failed observations remain negative evidence. |
| Loss, deadline, lookup and replay | T14 core/loss/local-deadline cases; engine exact-replay, post-Absent refusal and lookup/recovery tests | Accepted-response loss, authoritative complete-Absent replay and accepted duplicates are separate outcomes. The deadline marker proves local context expiry after acceptance, not an upstream timeout. Definitive-refusal branches retain deterministic fixture evidence. |
| Newer draft/shared attachment and restart | T14 accepted-loss case and T3 original draft/restart evidence; current engine/storage replay regressions | Preserve immutable attempt A and newer draft B separately. No latest-pair native claim follows from historical evidence reuse. |
| Whole-session Close, worker loss and recovery | T3/T4 worker-loss and named recovery evidence; T14 core/worker cases; Group UI Close and C1 same-session consented Close | C1 reached ABORTED/Root CLOSED/Writer NONE through shared core; its original pre-Close failure remains. Background Unverified requires consent. Post-Close C1 HTTP and unconsented Complete are unqualified. |
| Build changes and candidate provenance | T4 busy refusal followed by safe-idle named cross-build recovery; T14 historical Gul-to-current replacement with schema17-to20 migration | Retains original Run, creation, history, draft, backup and follow-up. Distinct provider-build and Gul-build contributions keep their exact tuples; neither establishes final-pair deployment. |
| Stream priority, fairness, six-cap, focus release and Session isolation | T3/T4 accepted real-engine HTTPS/SQLite pool fixture; `pool_test.go`, `foundation_test.go`, `allocation_pending_test.go` and `engine_test.go`; native reconnect smoke | Functional allocator evidence is reusable. It is not a current native six-stream load result. Performance/time/load/soak/device/Serve checks are suspended by Master's current direction. |
| 30+ Turns/500 items, latest/forward paging and partial history degradation | Accepted T3/T4 browser S10 fixture: 260 synthetic Turns/521 items; `TestPublicHistoryPagingOversizedOriginalAndIsolatedHistoryFailure`, provider paging and engine latest-history tests | Actual protected HTTPS/core/SQLite/UI with a fake public-v2 provider verifies bounded pages, a complete 98,000-byte original and isolated history failure. Native smoke is short; full native Case 6 is unverified and not reported passed. Final-pair S10 remains T16 work. |
| Queue, reuse and activation | Actual T14 individual/disabled/active-queue contributions and C1 two distinct Ready peers | Sequential reuse, active A/B queue order and initial activation are distinct evidence. No separate passivation/on-mail requirement is added. |
| Internal collaboration, wait safety and redelivery | Actual C1 consultation, reverse WAIT_CYCLE refusal, complete 24-byte result and acknowledged recollection of the same exchange/artifact | One source Task/two Specialist Turns. The original queued submit receipt is not delivery acknowledgment. Current consent guard has offline coverage only. |
| Individual, published, Group, merge and synthesis results | Actual individual inline/large chunks, Group coverage/gap/conflict/synthesis/restart, publication Closed HTTP/Chrome full-original read; current provider/engine/API/UI regression tests | Exact identities, owners, lengths and full digests remain required. Published artifacts and successor CompleteResult use different checked read paths. Failed original campaigns remain failed. |
| Contract completeness and reproducibility | Accepted H1 lock/descriptor mappings, positive/refusal fixtures, generated contract/API/frontend checks and default serial gate | Fixture conformance and actual smoke are separate evidence classes. Supplemental d1 specialist admission does not replace the formal fixed H3 qualification. |

The stream and large-history tests retain their accepted T3/T4 execution evidence;
the final serial gate checks their current implementation. The native M2 large
timeline case is not claimed complete. The dossier's final-pair S1..S10 campaign,
security/privacy work and release acceptance remain with T15/T16 and later
authorized acceptance. Neither this mapping nor the scoped native contributions
accepts the Task, Epic or H4.

## E16-T14 native peer collaboration contribution accepted, 2026-11-16

The next bounded functional selection prepares two distinct native read-only
peers with a fresh max2/reuse-never Policy and collaboration source/target
permission. Existing d1 source supports the ordinary request/Task and native
consultation paths. The fixture checks A-to-B blocking consultation, an actual
B-to-A wait-cycle refusal, full result bytes and acknowledged recovery on a new
collect call without another target Turn. The original queued submit receipt
does not establish completion or delivery.

The first independent review found that a pre-dispatch failure could reach
generic cleanup. The actual defer now uses a tested C1 settlement policy:
preserve custody before dispatch and observe only the same original Close after
dispatch. Other functional cases keep their existing cleanup behavior. The
finding was corrected and its affected independent confirmation passed.

The actual native attempt completed the original operation/member/Task chain,
A-to-B consultation, B-to-A WAIT_CYCLE refusal, full 24-byte UTF-8 result and
acknowledged recollection of the same artifact. It used 14 native calls,
17 Responses and two Specialist Turns. Authenticated Gul HTTP listed and read
the source Task's complete 26-byte publication before Close.

The original fixture then failed before Close dispatch. Its no-interrupt-consent
assumption was incompatible with the current native Root's Unverified background
execution. The Root was Idle with no active Turn, unfinished/unknown Task or
Writer; current Gul correctly requires interrupt consent. This is a fixture
precondition correction, with no producer API or product guard change.

The separate HTTP continuation failed attachment after the original host exited
and issued no request. CO authorized an owned shared-Gul-core continuation on
the same existing Session through the checked public provider client. One
consented Close progressed to confirmed under the same local attempt/key.
Actual terminal state was ABORTED, Root CLOSED, member retirement complete and
workspace Writer NONE. The same complete source publication remained readable
through Gul's core. No new native Run, Task, Turn or model request was made.
Exact observer ordinary Stop, strict Root-only teardown and five empty
whole-owned absence samples completed.

The current fixture selects required consent from fresh settled Session/operator
eligibility once and binds terminal intent to it. Before/after-dispatch custody
guards remain. The original failed verdict and ABORTED outcome are preserved;
post-Close HTTP and unconsented Complete are not qualified. Current guard
source/offline checks and bounded contribution assessment remain separate from
the original executed driver. Existing publication, Group, queue and core
evidence keeps its original applicability. T14/Epic/H4 remain unmet.

All four independent result assessments pass within this scope. CO accepts the
native collaboration and composed retention/closure/cleanup contribution; the
original failed campaign and current source-only guard limits remain. Private
fixture state was disposed after those readbacks.

The unit facade now includes browser, Group, publication and collaboration helper
suites previously selected as separate focused checks.

## E16-T14 published-result reader correction, 2026-11-16

Source review found a Gul integration defect: ListResults returns published
orchestration artifacts, but list selection called the successor Broker reader.
Those results use different stores. The approved bounded correction reads the
listed Root-owned final artifact through the existing public listing and artifact
services. It preserves the original page cursor/limit, current authority and
instance checks, full length/hash verification and the separate successor/Group
paths. It creates no CompleteResult identity or producer API.

The focused provider/engine/API race checks, frontend byte-reader tests and
type checks pass. API generation completed with the installed pinned Go 1.27.1;
earlier attempts stopped at toolchain preflight and changed no generated output.
The cache now rejects a hit whose length differs from the current reference.
The first independent implementation assessment found two boundary conditions:
empty publication reads skipped the server, and Controller revocation during
listing could precede a warm-cache hit. Empty publications now make a checked
chunk request; publication reads re-resolve the current binding and Controller
after listing before cache access. Affected frontend/API and engine admission
regressions pass. The original assessments and broad failure remain retained.

The first native attempt failed before any Run or model request because startup
reported SOCKET_CLEANUP_BLOCKED. A fresh-root attempt completed one actual
legacy read-only Task and published its final artifact. Its driver then failed
before browser readiness: it required legacy Profile/key fields from a child
Run's caller-safe projection. The original campaign remains failed. Failure
cleanup closed the original Root with ABORT intent; this is not a normal UI
Complete-Close result.

An independent public-gRPC observation confirmed that same aggregate ABORTED,
Root CLOSED, workspace Writer NONE, no unfinished or unknown work and retirement
of the legacy member. Gul's core listed the actual Task/member publication and
read its complete original. A separate read-only continuation started the same
Gul image on the retained data, used normal fixture Login and read the original
Closed Session through authenticated HTTP. Headed Chrome opened the listed
publication and displayed its complete UTF-8 original with verified length and
SHA-256: 28 bytes, ca06954c04b2e94379d4ae408de516a2755edf0e85d227f0467b99e995ff7aaf.
No new Run, Task, Turn or Close was dispatched during that continuation.

Gul and Chrome stopped normally; the exact observer received ordinary public
Profile Stop. The existing strict Root-only fixture helper stopped the retained
idle pair after current Root/member inventory and the typed terminal proof were
checked. Five whole-owned absence samples were empty. Original failure and
ABORTED outcomes remain separate from the successful publication reads.

The fixture now correlates the actual native operation/member/Task with the
safe child identity. Terminal admission uses fresh typed aggregate, Root and
workspace Writer observations, with aggregate retirement distinct from directly
observed child lifecycle. It retains unknown-work and exact process guards.
Affected offline checks pass after an initial compile error in the new test
helper was corrected. All four independent assessments pass within this scope;
CO accepts the reader correction and actual Closed-publication HTTP/Chrome
contribution. Private fixture state was disposed after the readbacks.
The original before-restart/normal-UI-Close campaign was not completed, and the
corrected fixture has not been rerun merely to replace its failed verdict.

The adopted E16 bridge replaces REQ-API-009..011 with v2 services; the old
DirectSessionService token design is not reinstated. Checked provider cursors
remain scoped by the producer and current Controller authority is still required.
The bounded native and read-only browser effects above used CO's delegated
authority. No producer request is needed for this correction. T14, the remaining
Tasks, Epic acceptance and H4 remain unmet.

## E16-T14 Group contribution accepted, 2026-11-16

CO accepts the bounded Group I2 contribution against the existing supplemental
d1de667/0.167.2 tuple. No producer change or new public API is
required. The native-only non-release gateway captures an ordinary successful
READ_ONLY Root's opaque Controller reference in memory, validates nested
admission immediately before dispatch, and joins the client lifetime.
Normal/release builds keep the hook inert.

The fixture covers two actual accepted entries, bounded B hold, predicates,
partial unknown-gap merge, completed conflict merge, exact replay and explicit
synthesis. Full Group coverage is distinct from page coverage. Actual Broker
task/member/Run identities bind result verification and native release.
The driver reads through Gul before and after one Gul restart and prepares the
existing headed Group/merged readers. Cleanup requires current approval,
complete Closed/WriterNone inventory and original native releases, followed by
the retained observer's ordinary Profile Stop and separate strict Root cleanup.

The initial Python native suite, native gateway/driver race checks, ordinary
build checks and release-inertness checks passed. Three affected independent
static reviews passed after the initial findings were corrected. The first
actual attempt then failed before AssignGroup: the local fresh-Session guard
expected member count zero, but the public count includes the Root Primary.
The guard now requires the actual Root-only count one, retains the original
public Session response and derives the managed scope from that response.
A correlated pre-assignment failure is detected promptly; automatic Root Close
also requires actual fresh Root-only evidence. Unknown members or assignment
outcomes retain custody.

The original failed result is preserved. It used five scripted Responses and
four native preparation calls, with no Group Task. After driver exit, ordinary
same-image host restart was blocked by SOCKET_CLEANUP_BLOCKED. Existing Gul
Engine/controller validation over one fresh owned public-gRPC gateway closed
the same original Session and Run without private producer storage repair.
The observer received ordinary public Stop; strict Root cleanup and five owned
absence samples then completed. This separate cleanup does not change the
failed verdict or qualify crash restart.

The second attempt completed both Group entries, predicate observations,
M0/M1 merges and exact replay, then accepted and completed explicit synthesis.
Its immediate nonterminal Broker collection returned INTERNAL before the
fixture's result-publication observation. Failure handling collected the known
terminal Task through Gul, released the actual member once, closed the Session,
stopped Gul and the exact observer, completed strict Root cleanup and recorded
five empty owned-absence samples with no platform additions. The original
campaign remains failed; no headed Group reader ran.

The selected producer's nonterminal disposition uses "active", while its Broker
projection accepts "busy". This source mismatch can produce INTERNAL during
active collection; the original failure did not retain the specific detail field.
The local flow now waits on the original accepted synthesis OperationRef through
the already supported OperationService.LookupOperation, verifies its receipt,
input and subject identities, and collects only after COMPLETED. Pending/running
wait; unknown, failed and conflicting identities fail without reassignment or
blanket INTERNAL retry. The wire lookup omits inline result payloads, so the
following collection retains the complete result identity and bytes.
Unsupported Broker Await/Release operations are not used.

The third actual run completed Group predicates, both entries, M0/M1 merges,
assignment/merge replay, operation-lookup publication wait, explicit synthesis
and exact native member release. Gul verified all full component bytes and
digests before restart, after one normal Gul restart and after the original UI
Close. Actual headed Chrome opened the Group's two finals, displayed the
partial unknown gap and completed conflict variants, expanded both merged
structures and consent-closed the Session once. Transient repair/throttle
presentation converged to Closed without replacement Close or recovery.
The individual-publication list remained empty; synthesis remained API evidence.

The driver exited zero with functional/logical cleanup complete. The ordinary
observer Stop occurred once, strict Root cleanup completed, owned Chrome socket
cleanup completed and five whole-owned process samples were empty. The original
supervisor verdict is failed solely because two unattributed shared TMP names
appeared. Existing native README policy says their presence alone establishes
neither this run's write nor failed owned cleanup. The classification correction
records them without removing or attributing them; a separate result composition
preserves the original failed verdict and all actual receipts. It does not claim
absence of OS logging or personal-HOME reads. No native/browser re-execution
is needed for this classification-only correction. EE, TE and TO2 passed the
bounded contribution; TO1's sole required finding concerned retention of actual
UI snapshot YAML. All 17 original snapshots were retained with their original CLI
links and hashes, and TO1 passed that artifact-only delta. The original rework
and all three original failed campaign receipts remain unchanged.

After complete result readbacks and five fresh empty owned-process samples for
each of the three attempts, CO removed 28 exact task-owned private paths,
including temporary authentication, browser and runtime state. Public inputs,
result receipts, snapshots, original assessments and the separate composition
remain retained. No native/browser rerun, producer request, private-store repair
or removal of unrelated shared temporary files occurred. This scoped acceptance
does not complete T14 or authorize a Task commit.

Existing accepted individual/queue/browser evidence is reused within its
original scope. T14 remains In Progress; T15/T16 and H4 remain unmet.
Nonempty publication discovery, lateral collaboration, F8, NotAccepted,
UI New Session/defaults, crash-restart socket cleanup and final technical
review remain separate work.

## E16-T14 existing-Session browser contribution, 2026-11-15

The separate browser admission and driver exercise one API-prepared READ_ONLY
Session with the unchanged Gul image and supplemental d1de667/0.167.2 tuple.
On this Mac, headed Chrome saved the second draft at revision 3, retained it
after reload, sent it once, displayed both distinct native Turns and finals,
retained their history after another reload, and consent-closed the Session.
The original Close briefly showed stale/external-repair and observation-throttle
warnings, then converged to Closed without another Close or recovery request.
The driver observed public Closed; complete provider inventory showed Run
Closed and WriterNone before exact fixture teardown. Two scripted loopback
Responses were used, with no tools or workspace writes.

The first fresh-root attempt failed before Session creation with
SOCKET_CLEANUP_BLOCKED: zero Runs, Turns or Responses and verified owned-process
absence. The second attempt used the same inputs and source and reached the UI.
This does not establish the first startup failure's cause or a producer defect.
Its original failed result is retained.

The second attempt's driver and UI checks passed, but the original supervisor
result failed cleanup because Chrome left one OS temporary singleton directory.
Its creation metadata and socket/cookie links bound it to this fixture's private
Chrome profile. After fresh browser absence verification, the exact two entries
and directory were removed. A separate cleanup receipt preserves that correction
and five empty owned-process samples; the original failed supervisor report is
unchanged. The cleanup helper now checks that binding and has focused refusal
tests. No native or browser campaign was rerun for this cleanup correction.

TE, two independent Task Operators and EE passed this scoped contribution.
CO completed direct product review, verified the exact retained artifacts and
accepted the composition. Both current attempts’ private roots, fixture credentials
and browser state were removed after all four result readbacks and fresh absence
checks. No owned process or unresolved cleanup remains. T14 remains In Progress. This contribution does not establish UI New Session, compatible
managed defaults, S1/S2, WRITE/approval, the whole F1 scenario or Epic/H4 acceptance.
Existing individual, disabled, active-queue and earlier core evidence retain their
original scope. No broker message, staging, commit or publication occurred.

## E16-T14 functional integration in progress, 2026-11-14

T14 remains In Progress. The restored d40303b4df3a H3 executable matches the
fixed e676dabc8b6ea2703cdf21003bddf572a5d18be48d53a923525df0bd3b1ead1d
SHA-256. Its package closure and the fixed Codex 0.164.0 executable and companion
were verified. Reconstruction restores inputs; it supplies no new producer or
Gul qualification.

The M1 candidate selects one functional case per fresh private root: core
lifecycle, accepted-response loss with a newer draft, accepted local deadline,
or worker recovery. It reuses the existing fault boundaries and owned cleanup.
Focused C2 driver/gateway races, Python guards and facade checks passed before
the subsequent admission correction. Normal and release images retain inert
fault controls. The local deadline marker records the existing Submit context's
DeadlineExceeded cause after actual acceptance; it does not measure performance
or establish an upstream H3 timeout.

Public CLI initialization, Profile definitions and actual server snapshots now
supply fresh provisioning facts without the unavailable capture helper.
Source-derived successor configuration remains a candidate until actual public
ValidateProvisioning independently accepts it. Metadata capture made no model
generation request, and its Profile servers were stopped. The current host
also requires an approved Policy name. H3 requires that name and the actual
compiled snapshot digest together. Functional preparation now captures the
existing disabled Policy through public CLI and validates the complete inputs
before freezing the execution packet; runtime revalidates the same capture.

The first core native invocation failed before Run creation or Responses
requests. Gul required the entire T8 method union during shared negotiation,
while the fixed H3 does not advertise or register
BrokerService.CollectSpecialistTask. A separate actual Gateway capability probe
reproduced that missing-method failure. Both fixtures completed owned-process
cleanup; this does not pass the failed functional case.

The bounded Gul correction separates the T2 connection baseline from each
result operation's additional requirements. It preserves the T8 union and strict
published-production admission. Selected-method absence returns a local typed
source-unavailable repair error. Request-local instance fences protect dispatch,
cache access and successful return across replacement; stale fenced capability
outcomes cannot change the replacement's health. Its implementation and
affected verification remain in progress. Gateway, provider and API race suites
passed. The engine suite reported one new fixture using the wrong final-content
selector; the corrected focused cases pass. The original aggregate remains failed.

A later native core invocation exercised real WRITE, permission and protected
input, terminal writer refusal and original-key lookup, authoritative Absent and
exact Submit replay, Gul/gateway restart, retained draft and event reconnect.
Its aggregate failed when a named recovery API error interrupted Close
observation. Both Sessions subsequently reached authoritative Closed under their
original operations; three isolated WRITE files each contain exactly one effect.
A separate read-only check found none of the protected-answer plain, digest or
base64 canaries in Gul persistence. Owned logical and physical cleanup passed.

The recovery error's internal cause and frequency remain unknown. The driver
correction latches observation-only after strictly classified errors, preserving
the original Close deadline and recovery identity across cleanup. It sends no
further Close, Recover or Reconcile request in that state. Terminal authorization
and read errors remain failures. This proves no accepted recovery receipt.
Focused driver races pass. Fresh native core, accepted-response loss,
accepted local deadline and worker-recovery cases then passed against the same
Gul and H3 images with Codex 0.164.0. Each case used a distinct fresh root and
completed logical cleanup and separate physical absence checks. The actual
deadline marker records a forwarded accepted Turn and the local context cause;
it is not an upstream timeout claim. The passing core run did not encounter the
previous recovery observation error, whose negative evidence remains retained.

A subsequent Gul source correction preserves binding and OperatorView failure
stages and original causes. The API distinguishes strictly admitted read
conflicts and transport failures from authority, integrity, protocol and unknown
failures. Invalid or contradictory supplied details never fall through to
status-only transient handling. No new attempt or mutation precedes successful
preflight; duplicate handling, original deadlines and post-dispatch uncertainty
are retained. Focused race checks passed. The broader provider and API race
suites passed; the engine suite failed one existing private-replay test because
the host TMPDIR used a symlinked macOS path. The private directory validator and
that fixture were unchanged. A rerun with a fresh physical TMPDIR passed that
test and all new read/preflight regressions. The original aggregate remains
failed; the scoped rerun composes with its unaffected package results.
The first independent result assessment required two corrections: terminal
local or multiple RPC causes must not become transient through a joined error,
and shared Interaction paths must retain staged preflight failures. Both are
implemented, including the Interaction browser translator. Affected race checks
pass, covering joined-cause precedence and both ordinary and protected Interaction
recovery without extra attempts or dispatch. TE, both TO reviewers and EE pass
the finite correction reassessment. CO accepts this correction within T14;
whole-Task verification and acceptance remain open. A fresh core campaign then
passed on the corrected Gul and driver against the same fixed H3 and Codex
0.164.0 pair. It covered WRITE, typed/protected input, original-key lookup and
replay, restart and event reconnect. Both Sessions reached authoritative Closed;
owned fixture retirement and five physical-absence samples passed separately.
This establishes the selected core case only. The other three native passes
retain their earlier image scope; browser and full-Task acceptance remain open.

A bounded consumer build-replacement case passed using a fresh
build of historical Gul c1cd750 with the same fixed H3, then opens its retained
idle Session through current Gul and the actual schema17-to20 migration. A
case-only historical bootstrap/workspace bridge handles the source-confirmed
interface difference without weakening current attachment or provider admission.
The case requires original creation/Run/history/draft preservation, a new valid
schema17 backup, a subsequent Turn and public Close. Focused Python and Go race
checks pass. The first preparation used an overlong private HOME and failed the
fixed gateway's Unix socket limit; the following command was refused before a
request/driver/Run existed. Both failures remain retained. A shorter fresh
namespace passed public provisioning and the actual replacement case: the same
Run, accepted creation, completed history and draft revision survived migration,
the new schema17 backup matched, the follow-up Turn completed, and public Close
plus separate five-sample physical cleanup passed. A preflight path-budget guard
now rejects that input before gateway execution. Close initially reported
recovery-required with read-failure/external-repair observations, then the same
operation reached authoritative Closed. No accepted recovery receipt is inferred.
TE, both TO reviewers and EE pass the bounded R1–R6 contribution; CO accepts
this slice within T14. Optional history-oracle hardening is E16-FB-002. Whole-Task
acceptance remains open. This supplies no different-provider-build or UI result.

The bounded F7 individual-result continuation adds a separate development-only
d1de667599c7e81832b28ad0e5e8d8edc9a1d724 input, binary SHA-256
`e901cf6b5bc0b6cb59dd92fd68adfb0223a982db10b16ce6329684e9edb9ea29`.
The committed producer input supplies public Primary native-owner initialization
and managed preparation; its source and producer tests do not establish Gul
qualification. The new harness cases exercise enabled individual results and a
separate unchanged disabled Policy, using only returned public authority.
Runtime admission is separate from the original two candidates' replay seams.
Gul result documents and complete chunks must bind the actual Task/member and
accepted digest; large UTF-8 content is read after explicit member release.
Listing remains a separate observation.

The fresh disabled case passed through actual Gul: native-only status returned
no eligible roles, and preparation returned SPECIALIST_POLICY_DENIED with
Rejected/none/fix_request. No member or Task was created. The corrected positive
case passed with one real observer member and two distinct completed Tasks.
Authenticated Gul GetResult and ReadResultChunk verified all 24 inline bytes and
all 1200027 UTF-8 artifact bytes, including native member/Task/accepted identity
and full SHA-256. Both reads followed explicit native member release; the large
body required 19 chunks. ListResults remained available with no published items.
This establishes individual direct reads, while listing/discovery, UI and
grouped/merged/synthesis qualification remain open.

A source-only continuation found that this automatically prepared Primary has
no authenticated caller scope. Its native guard permits the individual flow but
rejects group operations before dispatch; group assignment also requires that
scope. Advertised group, merge and synthesis tool schemas therefore do not prove
a callable path from this Primary. The ordinary Controller-based group service
is a separate path. No native probe or producer request was made for this
known limitation. The accepted two-Task run establishes sequential idle reuse, not active queueing.

The separate active-queue plan passed the Task and scoped Epic assessments after
its driver failure boundary was corrected: observation failure must not reach
ordinary Close before the known Tasks drain and release. The new closed case
uses the exact d1de667/0.167.2 tuple and the existing enabled read-only Policy.
It holds A while admitting B, checks both original timeout0 observations and
native entry/release order, then consumes two small results after release.
Focused driver race checks and all offline Python native checks pass. The first
aggregate Python check failed because the new direct cleanup test referenced a
mock created only by another helper; the corrected aggregate passes. That test
failure and its bounded diagnostic remain retained. Existing compiled Gul and
production build inputs are unchanged.

The fresh actual queue case passed with one READ_ONLY Primary Session, one
observer member and two completed native Tasks. A was running while B remained
queued; both original timeout0 observations returned wait_timed_out. Native
request entry and gate release had the expected four-event order. Environment
observation succeeded, and the Primary released the member before Gul verified
both 14-byte results, identities and full digests. The finite flow used 19
Responses requests and 16 tool calls. Gul reached authoritative Closed with
Writer none; both public Runs were Closed. Ordinary observer Stop and the exact
Primary fixture stop completed, with five physical-absence observations and no
owned survivors. TE, both independent TO reviewers and EE pass Q1..Q5, and
CO accepts this bounded contribution. After all result readbacks, the six owned
private directories and Operator file were removed; five fresh owned-process
absence samples passed. Public source, raw returns, reports and exact images
remain for T14/H4. This establishes the active-queue case only; its results list was again empty.
Whole T14, its full technical review and the other functional gaps remain open.

The first positive invocation failed because the driver expected the identity
field name final_response as a content selector; the public selector is final.
Its completed native inline Task is retained without a Gul full-bytes pass.
Gul Close and observer Stop also failed while the member remained registered.
Public same-principal Controller resets and member Run Close succeeded, but
Root Close returned SUCCESSOR_MEMBER_UNRELEASED. Root reset made its retained
native owner stale. CO rejected a proposed cleanup Turn on that source evidence.
The isolated failed fixture was then retired administratively: exact original
Root worker identity was rechecked before SIGTERM, its dedicated server exited,
then the exact Primary Profile server was stopped after full census checks.
Pair and whole-owned absence each passed five observations. Root logical Close
and semantic release remain unproved for that invocation; disposal adds no
qualification credit. The original failures and review reworks are preserved.

The corrected driver completes native release before either consumer assertion.
Its fresh positive invocation reached authoritative Gul Closed with Writer none;
the complete public Root/member inventory was Closed. Observer Stop and the
separate exact Primary fixture stop completed with five absence samples and no
owned survivors. Focused native/default/release Go race checks and Python native
checks passed; affected selector/identity checks passed after correction.
The original reused validator rejected the new image before Run creation; the
rebuilt d1-specific helper accepted both captured provisioning inputs. Metadata
preparation made no model requests. First result reviews required the missing
bounded raw-return copies and a guard that rejects scoped orphan/unverifiable
census entries before any signal or absence claim. The raw copies and existing
check receipts are now bound; the corrected guard passed focused negative tests
and selected the same pair when replayed over both original normal censuses.
No native rerun was needed for that correction. TE, both independent TO reviewers
and EE pass the bounded contribution and its affected corrections. CO accepts
this individual-result and disabled-control slice. After all readbacks, the 18
current private directories, three Operator files and two cleanup credentials
were removed; five fresh owned-process absence samples passed. Public evidence
and exact images remain for T14/H4. Whole T14, its required full review and Epic
acceptance remain open.

The producer's de8a7fe0aa17967d5c7e3d0c94c02e60a856efea correction is now
committed. It selects Codex 0.167.2 for qualified caller use and connects public
individual collection. The earlier review package predates the final two
closure-borrow edits and remains a separate candidate snapshot. A subsequent
source-bound ordinary image has SHA-256
`b1df47bd6332586e9c78ed6e29abaec2b13a0e9bc0d2c5c572abc21b9dde8e6d`.
Gul's explicit `dolgorae-de8a7fe` development selection admits that image with
the exact Codex 0.167.2 executable and companion for the functional core case
and the separate specialist-bootstrap diagnostic.
The original fixed H3 and released-provider pin remain separate. This input
is not an official replacement H3. Generic tested registration and actual
managed-browser qualification remain unresolved.

The new selection uses the core presend fault and original-key lookup recorder;
its recorder cannot consume M2 pending receipts. Other native fault campaigns
retain their old selection. Development startup verifies actual source identity
before lifecycle, cache or orphan effects, then retains the existing runtime-copy
checks. Focused default, native and release race checks and offline Python native
checks pass. The first native check failed to compile after a local variable
name collided with the existing request digest; the renamed binding passed.
The original failed check is retained.

Fresh new-pair preparation captured both qualified Profiles and the disabled
Policy. Actual public ValidateProvisioning accepted the writable and read-only
inputs with equal captures and no blockers. Metadata preparation made no model
requests and completed public Profile stops plus five physical-absence samples.
The first preparation expected the wrong code for a fresh uninitialized global
home. The next completed capture but referenced a retired validation helper.
Both failed preparations are retained; only the missing public validation and
final preflight were resumed. Neither failure created a Gul Run.

The fresh new-pair core campaign passed through actual Gul: WRITE, typed and
protected input, terminal creation refusal, original-key lookup, authoritative
Absent and exact Submit replay, retained draft, restart and event reconnect.
Three WRITE files each contain one effect; protected-answer canary checks pass.
Both Sessions reached authoritative Closed. Close included a named recovery
failure and an OperatorState read failure; the existing observation-only path
retained the original operation and eventually observed Closed. No accepted
Recover receipt is inferred. The separate Primary fixture received one
identity-checked SIGTERM after public closure, followed by five physical-absence
samples. Ordinary Profile-stop qualification is not claimed. This establishes
the new-pair core case; UI, F7, different-provider F8 and native retry-permitted
NotAccepted remain open. TE, both independent TO reviewers and EE pass this
bounded N1–N6 result, and CO accepts the milestone within T14. Current private
HOME, data, workspace, CODEX_HOME roots and Operator carrier were removed after
all result readbacks. Exact images and public evidence remain for the named
T14/H4 consumers; Task completion and its commit remain pending.

The F8 provider-build plan stopped before implementation or native effects.
The two admitted images avoid another binary resupply, but a healthy old worker's
build difference does not produce a typed RECOVER_RUN instruction in the current
public projections. Gul requires that instruction before dispatch. Provider-direct
handoff support therefore does not establish an eligible Gul recovery path. CO
retains this integration limitation without forcing recovery or claiming a
producer handoff defect.

The separate specialist-bootstrap diagnostic created a READ_ONLY Session and
accepted its initial Turn through actual Gul on the new pair. Native ALL_TOOLS
advertised dolgorae_orchestration, dolgorae_specialists_native and
dolgorae_specialist_consumer. One exact public status/context request returned
dolgorae.consumer-control-response/v1 with ok=false and the typed error
unauthorized / authority / not_called / fix_request. No specialist was activated,
assigned or accepted. This establishes the current public refusal, without
identifying which managed-owner condition caused it.

Both native invocations remain failed. The first parser assumed an external MCP
result wrapper and failed without retaining the status payload. The correction
then assumed the worker callback's success/contentItems envelope; actual Codex
code mode returns the public JSON as a string. The second invocation preserved
that original correlated string before classification. CO reused it to verify
the corrected strict string parser offline; no third native invocation or fresh
native pass is claimed. Final Python native checks and affected Go race checks
pass, and the changed driver was rebuilt. Both invocations reached public Closed
with Writer none, public observer Stop and separate identity-checked Primary
fixture retirement, followed by five physical-absence samples. Their original
failures, callback-format assumptions and later evidence interpretation remain
distinct. Independent result review found a conflicting success/error envelope
that the parser could accept. Closed envelope and request-identity guards plus
focused negative regressions resolve it; Python native checks pass again. The
original TO2 rework remains alongside the TE/TO2 correction assessments. CO
accepts the diagnostic milestone from those assessments and the initial TE,
TO1 and EE contributions. All fourteen current private roots and Operator files
were removed after result readback; public evidence and images remain for T14/H4.
T14 completion and its commit remain pending.

Actual headed Chrome reached the authenticated Gul screens and registered an
allowlisted Workspace, but could not create a Session. The fixed 0.164.0 Profile
is UNVERIFIED, so the compatible-defaults filter returns an empty list and New
Session stays disabled. A separate official 0.166.0/companion pair passed exact
download and generic runtime/schema checks, then failed qualified startup with
PROFILE_MISMATCH before Gul or any Run started. Its generic Profile had already
stopped; a subsequent five-sample census confirmed physical absence despite the
refused qualified-stop attempt. Both campaigns remain failed.

The fixed H3 source registers 0.158.0 and 0.166.0 as tested generic runtimes,
while new caller-workspace qualification accepts only the exact 0.164.0 image.
Independent source reviews found no supported intersection with Gul's current
compatible-defaults policy. The two producer classifications are distinct;
this evidence establishes a consumer integration gap, not a chosen producer
code fix. Generic startup, another Profile name or retained recovery binding
cannot authorize new qualified creation. An unused functional 0.166.0 input
alternative was removed, restoring the exact prior harness bytes. No classifier,
registry, qualification or production pin was weakened. UI creation remains
blocked pending an accepted supported path or correction.

The 2026-11-15 UI continuation checked the committed d1de667/0.167.2 input
against that same boundary. Its existing public snapshots report both Profiles
as unverified; its generic schema registry still lists only 0.158.0 and 0.166.0.
The successful native API cases use the explicit host-prepared provisioning
path. They do not establish compatible managed defaults for the UI. Source
review found no supported intersection among the three admitted input pairs.
CO therefore stopped the proposed positive browser campaign before source
changes or runtime effects and retained the independent plan rework. The earlier
blocked-browser evidence remains applicable to this gate; repeating it would not
establish Session creation. No compatibility filter or input pin was relaxed,
and no new browser result, producer request or full-Task acceptance is claimed.

Original plan rework, native failure and full-Task/Epic negative judgments remain
retained. The accepted individual, disabled, active-queue and Gul-build-replacement
slices recorded above do not complete T14. Headed-browser creation, the remaining
listing/group/lateral/merge/synthesis and internal-safety coverage,
different-provider-build handoff and actual retry-permitted NotAccepted remain
open. The original native07 state is untouched. T15, T16, final pair/H4 and
whole-Epic acceptance remain separate.

### Fixed-contract audit, 2026-11-15

Master required one complete dependency review rather than further piecemeal
producer requests. CO withdrew the two-item outreach draft before transmission
and compared the remaining T14, T15 and T16 obligations with the agreed H1/H2
and fixed H3, retaining the supplemental inputs' separate qualification scopes.

The proposed native Primary group-interface request was a CO classification
error. Original d403 H3 already advertises, registers and implements the public
GroupService operations. Its ordinary admission uses Controller operation
identity and rejects a supplied trusted native invocation. Gul's contract
requires result consumption; it does not require group creation through the
particular native tool path selected by the current fixture. That path's guard
and the fixture's one-member/collaboration-disabled policy do not establish a
missing producer interface. The remaining fixture must obtain a protected
opaque Controller reference through normal trusted allocation and use the
existing public group operations. It must not extract capabilities, read
private stores or add orchestration to the Gul product.

The Profile compatibility/qualified-runtime intersection is an already recorded
UI creation gap. It is a joint contract/setup integration mismatch, not proof of
an explicit promise to mark the supplied runtime generically COMPATIBLE.
Neither a filter relaxation nor another identical blocked-browser invocation
resolves it. Source review also shows that existing Session draft, Submit and
Close controls do not depend on New Session's compatible-default guard.
Those UI paths can be planned independently using public API fixture setup;
this is not evidence that UI creation or any new browser campaign passed.

APP_SERVER_REJECTED versus the adopted refusal-code catalogue remains a
conditional source mismatch without an established native trigger. F8's missing
RECOVER_RUN action in the selected healthy-worker baseline is a test-precondition
gap, not a proven need for a new recovery API. These observations belong in the
same conformance inventory; they do not justify immediate new producer features.

Most remaining security, result, history, stream, final-artifact and H4 work is
Gul-owned qualification. Phase 5 TASK-088/089 and release gates do not precede
E16 completion. Master's functional-only directive still excludes performance
and timed-load campaigns and the current physical-device/Serve checkpoint.
No elapsed-soak or device pass is inferred. Any remaining final scope or
operation-specific authorization is kept separate from producer conformance.
No new runtime, check campaign, Sorage transmission, contract repin or Task
completion followed from this source audit.

## E16-T13 documentation and functional-facade completion, 2026-11-12

CO accepts the exact current source/fixture member composition. T13 is Completed
and T14 is In Progress; E16 remains In Progress. Whole-Epic acceptance belongs
to Master after the remaining work and audit. No authority promotion occurs here.

CO remains the sole tracked Writer after actual Task and scoped Epic plan
compositions passed. The plan author also drafted the inactive documents and
cannot supply an independent result judgment. The fresh Task Evaluator,
independent Task Operator and continuous Epic Evaluator remain separate.
The complete original reports retain their global/future negative states.
The optional feedback count is corrected to the actual 53 IDs; all 14 original
source criteria were assessed, including the missing top-level metadata entry.

The candidate prepares eight replacement documents and a transition guide under
docs/prepared-v2. Their maps contain every original invariant, ADR and feedback
ID, with original owners, dispositions and re-entry conditions. AGENTS.next.md
is inactive. Existing authorities, registry, history, feedback, dossier and
Procedures remain in place; no archive, promotion, installation or tag occurred.

The functional facade separates check, unit and actual browser e2e. Legacy
test-int/test-ui names are aliases. Full contract-check remains intact; its
explicit drift-only delegate avoids repeating contract race tests in check.
The default child process tree excludes inherited native/installed/timed and
published-provider executable/archive/source opt-ins. A bounded environment
probe uses a harmless child instead of executing any provider.
Scenario registration and dispatch/failure tests pass, without substituting
map coverage for behavior. The changed Go fixture race suite passes.

The first check found existing Go formatting drift in a generated bounds file
and a test import. The generator now formats its own output and regeneration/
drift/unit checks pass; the test import is formatted. The next check found two
protobuf request value copies containing internal locks. Both fallback requests
now use protobuf cloning, preserving their fields and projection choice without
copying message state. Current provider race tests and the corrected check pass.

The first e2e invocation completed settings, operator and session-management
campaigns, then failed at a new inspect-tab assertion: that tab correctly hides
the composer. The helper now checks visibility/occlusion only where the composer
is required, preserving conversation checks. The following run reached IME:
mixing synthetic composition with real Enter injected default newlines. The
case now dispatches both DOM composition/commit-Enter orders and still requires
unchanged draft content and no provider Submit before explicit send.
The next run reached the new session-isolation case but the second writable
session correctly met the fixture's existing WRITER_BUSY refusal. The second
session is now explicitly read-only; writer authority is not weakened.
The narrow campaign then passed completely. The wide retry found a locator
selecting the hidden unified diff instead of the visible split diff. Visibility
qualification corrects that test assumption; the current full wide campaign
passes. CO viewed the actual narrow file and wide colored-diff screenshots.
Original failed aggregates remain failed. The three completed unchanged
campaigns and narrow result compose with the current wide result. The initial
Push reuse assessment missed its imported COMMON block, which now requires
local axe. The selected technical review found that current harness defect;
the old applicability claim is withdrawn and retained as historical evidence.
Push now preloads the same local axe before reload. Its fresh affected campaign
passes at both local headed Chrome viewports, including the shared accessibility
checks. No complete aggregate pass is inferred.

The original TE and independent TO passed the 14 due result criteria, retaining
their global negatives. EE requested exclusion of inherited published-provider
opt-ins and restoration of affected-submission-only uncertainty and S8 liveness.
Those bounded corrections are implemented. The prepared privacy invariant again
covers every browser return path. The runner reports campaign completion and
registered IDs, not per-scenario PASS from a manifest. Original independent
verdicts and failures remain retained. The same TE, TO and continuous EE confirm
the finite corrections and all 14 scoped rows; whole-Epic negatives remain.
The selected technical main and its four original child contexts also confirm
the original fixes. Their C2 verdict remains REQUEST CHANGES for one new minor:
the separate load harness also consumes COMMON. Its per-client local axe preload
is now source-checked without running the suspended campaign. All COMMON callers
are accounted for; no load or performance result follows from that correction.

No performance/latency/load/soak/device, actual provider/account/native07,
Serve/trust/installation, broker, publication or release operation occurred.
Current browser/race evidence remains source/fixture-scoped. Original Task and
Epic plan/result judgments, same-owner affected confirmations, qualified current
checks and the selected main/four-child reports support delegated acceptance.
The technical C1 and C2 REQUEST CHANGES verdicts remain unchanged; N1 is closed
by its permitted source-only correction and direct verification. No fresh native
technical PASS or complete aggregate is invented. The exact member commit is a
separate authorized boundary. T14 integration, T15 security, T16 final artifacts
and pair evidence, H4 and whole-Epic audit/acceptance remain separate.

## E16-T12 operations and retirement completion, 2026-11-12

CO accepts T12 at its approved source/fixture member scope. The original TE,
two independent TOs and continuous EE reports remain retained with their original
negative judgments. C5 owner confirmations and the finite C6 TE/two-TO confirmation
settle the actual architecture, document, inventory and private-child findings.
The selected technical main and four original child contexts confirm the finite
C6 corrections; optional advice adds no current obligation. CO's current product
review and exact result composition have no remaining mandatory gaps.

The C3 serial gate, current affected races, explicit headed Mac 390/1440 campaign,
source checks and record-integrity checks retain their actual execution scope.
The Push campaign predates later corrections: Push crypto/storage/API/worker
behavior is unchanged, and later changes touch diagnostic-only styling/labels or
unused v1 CSS. Its original substitutes and limits remain; no new Push pass is
inferred. No actual Serve, trust, installation, provider/account, original native07,
device or performance operation was performed. T12 is Completed; T13 is In Progress;
T14..T16, final-pair/H4 evidence and whole-Epic acceptance remain separate.

The following history preserves the delivery candidates, original failures and
pending states as they stood before current acceptance.

CO remains the sole Writer under the approved elevated-risk plan. Both detailed
Task and scoped Epic plan compositions were ready before implementation. The
original conditional Task plan and negative Operator assessment remain retained;
the finite corrected plan does not replace those originals. Master approved a
fresh Codex Task Evaluator after the Claude provider failed. The separately
selected Claude technical review remains due.

The candidate adds held/local v2 diagnostics and explicit Settings copy, startup
certificate renewal, final migration 20 and physical retirement of browser v1
and fifteen replaced service packages. Required retained types and frozen-v1
validators moved to their actual owners; no old service facade remains. The
all-v2 auth inventory retains Origin/CSRF/cookie, body, stream and revocation
guards. Modern unknown Submit refuses fresh dispatch and replay after a record
becomes accepted legacy, preserving original identity, bytes and newer drafts.

Focused checks pass for intact expiry/threshold renewal and atomic failure,
auth survival and exact new-leaf pinning, safe diagnostic projections, original
adoption/reader assertions moved to host, public-v2 legacy reads/result/recovery/
close without Submit, immutable migrations, empty and 1..19 upgrades, migration
rollback/backup refusal, auth/Push retention and deep v12/v13/v15 Gul-only restore.
The v1 namespace refusal, production build, ordinary package test compilation
and native-harness source compilation pass. The first legacy public test reproduced a real fresh-Submit authority bug;
the modern-compatibility guard corrects it. Original failed checks remain failed.

The first full storage regression found three outdated fixture assumptions:
a modern Release substituted for a retained legacy Acquire attempt, a reverse
migration starting from the already-retired schema, and failure injection into
the removed journal. The fixtures now retain legacy attempt facts, start from
the exact historical schema and inject into the current projection transaction.
The corrected focused checks pass. One intervening v5 fixture failed because
the current binding repository requires later controller metadata; direct
historical rows corrected that setup.

The first serial gate passed the engine/storage suites but failed two modern
fixtures that omitted RecordCompatibility. Explicit modern facts corrected both;
the original failures remain retained. Local 390/1440 px browser checks pass for
the actual host/bundle, diagnostic copy and identical selection fallback. The
first copy fallback used a default 13 px textarea; the existing field style fixes
it. A later harness-only navigation selector was corrected. Push passes with its
existing explicit substitutes; earlier unchanged UI campaigns remain applicable.

A read-only authoring audit proposed additional direct test combinations. CO
separates those suggestions from current requirements and retains their actual
limits. One concrete finding was reproduced: creation/Submit attempt lookup
errors fell through as absence and allowed new dispatch. Only ErrNotFound may
now admit new work. The four-case persistence/cancellation regression passes,
with no new allocation/transmission and the current draft unchanged.

The corrected canonical serial gate passes with child exit 0 and degraded
extraction. The ordinary package suites, release/native-tag fixture checks,
contract checks, generators and SOT facade retain that actual result. The current
v2 browser and Push campaigns pass with the stated substitutes; unchanged
settings/operator/session-management checks remain applicable.

The retained private-root invariant exposed a second concrete omission:
modern assembly accepted replay/image directories overlapping an allowed
Workspace. Construction now refuses overlap before material use. Its original
two-row failure, corrected host/adoption/offline checks and a direct V2 replay
collision/mode/digest/symlink/original-byte test are retained. The current v2
escaped-draft/wire-bound test passes at the existing 256 KiB draft limit; its
first fixture incorrectly used the retired API's 1 MiB limit. No product limit
was increased.

CO preserves the original 242-test proposal and adds individual dispositions for
43 further removed/renamed Go tests found by the first result panel (285 total),
with source hashes, actual current assertions or explicit retired-context reasons.
The two authoring reports and every unexecuted branch limitation remain intact.
The proposals reuse current shared guards and tests, retire removed-API context,
and directly verify reproduced defects. Additional test combinations are not
silently promoted to current obligations or execution results. Independent
result assessments and delegated acceptance remain pending. Native/installed-PWA
harness changes are source-only; no native, account, Serve, vendor, device,
performance, publication or original native07 operation occurred.

The first result panel and technical review returned rework. The direct private
root guard missed symlink/case aliases; the regression reproduced that bypass.
The shared ancestry/inode comparison now protects both private roots and saved
Workspace allowlists. Focused host/API regressions pass. Archtest now restores
retired package/browser-v1 refusal, protected transitive storage boundaries and
the original files/deployment policies, with finite source/build-tag fixtures.
Their current regression passes. File inspection/discard retains 256 KiB request
limits while upload alone retains 6 MiB. A closed diagnostic store returns only
fixed Unavailable text and performs no provider probe.

The same review found a tool truncation marker and missing suffix in TESTING.md.
The original suffix is restored, with only current-owner command substitutions.
Evidence wording, historical architecture and triggered feedback entries are
reconciled. Korean diagnostic view labels preserve the copied JSON tokens; dead
v1 CSS is removed. The installed-PWA opt-in caller is restored behind its existing
explicit guard and remains unexecuted. Its syntax and refusal before opt-in pass.
The earlier v2 UI success does not by itself prove headed execution; the current
campaign explicitly selects headed Chrome and passes at both widths, including
actual diagnostic view/copy/fallback and the unchanged core operator scenarios.
Original failures and first reviewer judgments remain retained; focused
confirmation and acceptance are still pending.

The affected check found a remaining private-child symlink case after the first
alias correction. Both replay and image cases reproduced acceptance by the
saved-root callback and runtime constructor. Actual-path resolution, including
the existing ancestor of a future directory, now precedes the shared comparison.
The corrected private/picker/saved-root and attachment transport checks pass.
The original High finding and all partial C5 judgments remain retained.

The opt-in caller also restores its original global Playwright/NODE_PATH setup;
module resolution, syntax and refusal are checked without running installation.
Historical command lists are restored as records rather than rewritten as past
passes. Other feedback tied to retired v1 owners is retired or scoped to its
current owner; the native probe uses the shared v2 fixture password. The test
inventory narrows its canary wording: the old raw SQLite scan was not moved into
the renamed repository test; modern attempt/log canaries are separate evidence.
The separately recorded same-name local-access adaptation keeps four failure
classes and no-provider-probe assertions while replacing retired handlers with
current owners. It brings the path-qualified inventory to 286; it is not an
unchanged-byte move. Its current test and desktop source compilation are checked
without opening a native window.

## E16-T11 PWA/Push completion, 2026-11-12

T11 completes M6's minimal encrypted notifications and offline presentation
at source/fixture member scope under CO's delegated acceptance. The original
Task Evaluator, two independent Task Operators and scoped Epic Evaluator reports
remain retained with their original negatives. Finite original-owner C1
confirmations, complete same-main technical correction reports, current checks
and verified local corrections compose the accepted result. T12..T16 and
whole-Epic acceptance remain separate.
The approved plan separates vendor acceptance from device display, requires
exact request/header evidence and confines browser Push/permission/badge calls
to the platform directory. The first plan assessment required those two
guarantees; the finite clarification also fixes SendTest's owned-session context
and the offline page's response security. The plan author is separate from the
Task Evaluator and both independent Task Operators. CO is the sole Writer.
Both Task and scoped Epic plan compositions were ready before implementation.

Schema 19 appends private VAPID/subscription data, separate Watch and timeline
baselines, hashed source identities and durable delivery outcomes. The source
transaction deduplicates qualified events before enqueueing. One host-owned
worker consumes each claim before HTTP, rechecks auth/binding/refresh/version,
suppresses visible Focus leases and never automatically resends an unknown
claim. A 410 removes only its exact registration. No actor or SQLite writer lock
spans HTTP. Applied migrations and existing provider authority remain unchanged.

The generated PushService shares existing cookie, Origin, CSRF and bounded
request guards. Its public status returns no endpoint or secret. Subscribe,
unsubscribe and test are bound to the current login. Tests explicitly select an
owned session and never claim that a queued update completed provider work.
Standard-library P-256/HKDF/AES-GCM and ES256 use separate encryption/signing
keys. The sender allows only exact HTTPS vendor hosts with public-address DNS
validation, pinned dialing, normal TLS host checks and no proxy/redirect.

The shared browser adds direct permission/subscription gestures, Korean Home
Screen guidance, denied/unsupported states, status recovery and unsubscribe.
Wails hides onboarding. Generic worker notifications contain only v/k/s and open
the same-origin session for fresh reads and an explicit decision. Manifest and
icon checks cover language, stable identity, shortcut, 180 px delivery and the
existing opaque 512 px image's maskable safe zone. No image generation or extra
dependency was needed. Browser content stores and service-worker caches remain
empty. A cold offline navigation gets fixed script-free, no-store HTML with
strict CSP; existing API/authorization responses are preserved.

Focused checks pass for the RFC 8291 fixed vector, independent decryption and
VAPID/header verification, exact hosts/private DNS, protected Push routes and
ownership/revocation, rollback/deduplication and independent cursor namespaces,
claimed-unknown restart behavior, viewed suppression and writer availability
during blocked HTTP. Type checks, platform-boundary positives/negatives, worker
handler tests and delivered PWA assets pass. The v18-to-v19 upgrade preserves
applied digests, binding and auth identity, and VAPID survives reopen. The first
new test used a non-comparable struct and incorrectly expected a future wire
enum to decode; the corrected fixture compares full values and requires typed
rejection. The C0 canonical serial make test and full make test-ui gates passed.
The first serial attempt failed because its strict Makefile validator omitted the
new Push campaign; the expected recipe and its removal-negative fixture were
updated before the passing run. That original failure remains failed.

Local headed Chrome passed at 390 and 1440 px with the actual Go host, checked
bundle and service worker. The in-memory vendor substitute independently
decrypts actual encrypted requests; Notification, PushManager, badge and trusted
click focus are explicit fixtures. C1 also substitutes trusted window creation
with actual navigation in a dedicated read-only test window. Actual WindowClient navigation reads the
current approval card and one explicit answer. The campaign observes a durable
suppressed outcome, version-prunes a 410 registration, recovers browser state and
checks mounted/cold offline recovery without another Submit. Permission denied,
Home Screen and unsupported guidance pass. Screenshots were visually inspected.
This supplies no actual vendor/OS display, installed app, physical-device or
latency result.

Original failures are preserved. The first aggregate race run passed Push,
provider and engine but failed two obsolete storage fixture schema expectations;
the corrected focused storage run passed. API generation first used an unpinned
Go binary, then failed Buf request naming; the pinned corrected generation passed.
Frontend checks found a response-field mismatch and missing typed fixture client;
both were corrected. A new API test omitted its required Workspace display name.
Browser harness fixes distinguish Node/browser contexts, explicitly save drafts
and fixture activation-gated focus for synthetic notification clicks.
The actual test exposed a missing select accessible name and an offline auth
read failure that incorrectly unmounted the current page. Both product defects
were fixed; confirmed revocation and expiry still clear access. A later 410
probe collided with the preserved old document's expiring Focus lease after
cold reload, so the independent 410 case now runs before that navigation.
No product suppression, assertion or wait bound was weakened.

The first independent result reports retain their original evidence-needed and
rework states. One Task Operator found connector approval incorrectly counted
as supported. The technical review also identified weak intermediate baseline
assertions, missing engine-path negatives and misleading unsupported-service
recovery. C1 excludes connector and unsupported/future cards while preserving
five supported kinds. Direct engine checks and an actual host/SQLite/sender
campaign verify qualification, no enqueue after a committed unsupported
projection and stable pending-source deduplication after host restart.

C1 tests distinguish timeline sequence 600 from Watch baseline 1000, assert
no source or job before a baseline, and retain both claimed-unknown and unclaimed
queued work across reopen. The sender rejects special/translated private
destinations and mixed public/private DNS answers while retaining public NAT64.
The stored VAPID key is compared with the signed JWT key. The heartbeat,
interrupted/unknown terminal, malformed optional terminal metadata and SW
no-mutation checks are explicit. Oversized optional terminal identifiers are
ignored for Push without rejecting their otherwise valid history page.

The UI now distinguishes an unsupported notification service, rereads browser
and server state together, and reports failed worker activation after a bounded
wait. Authentication readback retains presentation only on transport-class
failure; definitive server rejection clears it. Notification clicks request the
checked target through openWindow and never navigate existing WindowClients.
Worker tests preserve editing windows and assert no fetch or approval. The
worker uses generic renotification, omits the opaque notification badge image
and removes misleading cold-offline input copy.

The approved VAPID contact policy remains: optional sub is omitted without a
supplied valid contact. Vendor policy, particularly Apple's acceptance of that
omission, is unverified. Deduplication remains exact-binding scoped; a still-
pending card may notify again after fresh adoption. These are explicit operating
limits. No invented contact setting, new schema key or provider change was added.
Protected route fixtures simulate TLS attributes; the actual browser campaign
covers the TLS handshake. A vacuous API canary assertion was removed rather than
reported as payload proof; independent receivers verify the exact payload.

Affected Go races, the assembled pending/restart campaign, frontend/API units,
types, platform boundary and generated-output checks pass. C0's complete serial
and UI gates remain applicable outside the finite correction; no fresh whole C1
gate is claimed. C1's actual browser recovery campaign passed at both widths,
including stored/subscribed VAPID-key identity, page attention/clear, unsupported
service guidance and live browser/server readback. The original Task Evaluator
and both independent Task Operators confirmed the finite correction. The same
technical main and all four original child contexts completed their delta
reports. Their remaining local items were settled without a new whole review:
accurate registration-recovery copy, recorded navigation-call negatives, stale
lifecycle text and a direct Go web-package race check. The final narrow/wide
Push campaign passes on the corrected bundle. Its first attempt could not start
because the separate evidence directory was absent; the original failure is
retained and the retry used the prepared directory. Synthetic click tests first required an explicit window-creation
substitute, then exposed that the API fixture recreates its subscription on
reload; the harness now recovers that stale state through the actual UI. Original
failed runs remain unchanged, including one retry started before its intended
harness edit applied. No wait bound or behavior assertion was weakened.

CO accepts exactly the five currently supported kinds, restoring the original
unsupported-exclusion requirement and superseding the plan's mistaken six-kind
prose. The technical review's extra history-to-delivery test and deprecated
address-range suggestions were explicitly optional and were not added; current
required behavior has direct applicable evidence. Final documentation and
lifecycle checks pass. T11 is Completed; T12 is In Progress. The final runtime
pair, provider/OS notification qualification and whole Epic remain open.
The original native07 namespace is untouched. No provider-side correction,
Sorage operation, installation, Serve change, paid account, performance campaign
or publication was performed for this Task.

## E16-T10 session authority completion, 2026-11-12

T10 completes M5.4/M5.6 and the session-management portion of M5.2 at
source/fixture member scope. CO accepts the composed result under Master's
standing delegation after the original independent rework and affected
Task Evaluator, two Task Operators and scoped Epic Evaluator confirmations.
T11..T16 and whole-Epic integration remain separate. The accepted plan preserves
the historical v0.1.3 release ledger, isolated H3 and original native07 boundary.

Production public-v2 admission now requires a matching published v0.1.4 release,
descriptor/manifest identity, strict executable hash, required method subset and
compatible protocol, credential, feature and bounds declarations. Admission is
scoped to the current server instance. The current ledger lacks that released-v2
identity. A different v2 image fails the strict v1 executable hash first; if
capability admission is reached, the missing released-v2 identity produces
release_identity_missing. Positive
policy tests use constructed inputs and establish no publication or installed
provider qualification.

The shared session view adds Gul-local renaming, current safe writer ownership
and guarded release. Creation mode stays stable; unverified or stale effective
policy cannot claim verified autonomous access. Release persists one local
attempt before its tokenless RPC, retains every post-send ambiguity and never
uses keyed lookup, retry or replay. Fresh exact-binding observations can settle
current release when Run authority is NONE and the Writer revision is newer.
A generation increase is unnecessary. Foreign ACTIVE ownership is distinct from
same-Run reacquisition and unresolved cleanup/reconciliation. A finished unknown
release dispatch blocks another release while independent actions retain their
own fresh provider and revision guards.

The native host selects an existing file in this installation's private carrier
root. Trusted account, UID, type, mode, schema, installation and file identity
checks precede side-effect-free VerifyController. Atomic replacement retains old
metadata and unresolved effect references, invalidates old projections and
persists a refresh obligation in schema 18. The engine drains old observation
workers, serializes affected mutations and rejects old-binding commits.
Replacement writes stay blocked through failed Profile, Interaction-detail or
timeline reads and database reopen. Complete fresh dependent reads release only
that replacement's refresh fence. A refusal before the CAS resumes the unchanged
binding after both old workers stop. Original unknown effects remain unresolved;
typed original-scope guidance suppresses checks and replay that the replacement
Controller cannot authorize.

Focused race tests cover concurrent duplicate release, response loss, unchanged
generation after release, foreign ownership, same-Run reacquisition, blocked/
releasing states, dispatch guards and crash reservation. Composition tests close
and reopen real SQLite for each dependent-read failure, preserve original
release references across adoption and reject stale read commits. Native-route
tests separately cover signed-in session/CSRF and desktop credential authority.
The local Chrome campaign passed at narrow and wide widths for rename, native
selection presentation, one lost-response release, read-only outcome checking,
foreign ownership, stable mode, stale policy and remote native-action exclusion.
The native picker/provider are typed browser fixtures; actual OS dialogs, Wails
bootstrap, final-pair execution and physical devices are not qualified here.

Original failures remain retained: the first schema change violated the closed
schema verifier and became append-only tables; migration downgrade/inventory
fixtures and the old credential-deletion assertion were corrected. An initial
test used the wrong generated Profile type, and another omitted required history
status. Browser checks first used an incorrect confirmation label, then exposed
a real brief release-button re-enable window after response loss; the local
unknown state now disables it immediately. A later check raced automatic
ownership refresh and was corrected to await the observed holder. These records
do not claim an aggregate pass for failed runs. Required serial and current UI
gates, independent assessments and exact acceptance follow this candidate.

C1 restores the approved boundaries after the first independent rework. A started
engine test holds both an active watch and history read until cancellation,
checks that replacement waits for both, and verifies that observation resumes
after pre-CAS refusal. A competing Submit then uses fresh guards. Real SQLite
tests preserve an unknown Submit's original replay bytes, key, credential and
newer draft through adoption; old Submit and Interaction recovery expose typed
original-scope-unavailable results without new-authority dispatch. Same-file
retry completes the existing refresh binding; file replacement during
VerifyController and an untrusted native account are refused.

Focused race tests also cover distinct release request IDs, non-newer revisions,
concurrent settlement and fresh guarded Submit, Interaction and Close while
release remains unknown. An actual Engine.Start recovers a crash reservation
without dispatching either its original or a new request key. Authenticated API
tests cover the positive release route and opaque holder reference. Constructed
admission accepts the non-admission reader/writer flag being false, while the
durable authority, selected method and lane guards remain required.

The C1 full web campaign passed with functional and gesture assertions only.
The session-controls campaign separately passed neutral picker cancellation,
rename focus/Escape restoration, old-scope writer guidance and a positive fresh
access control before stale/unverified checks. Original failed runs remain
failed, including incomplete new test fixtures corrected before their passing
runs.

The C1 canonical serial gate passed. A subsequent static review found that the
new whole pending-list stamp comparison also blocked Stop when output advanced
between sequential reads. The failure was reproduced before correction. C2
retains exact pending-stamp checks only for quiescent writer release and restores
the existing revision-guarded general operator behavior. Its positive mixed-head
Stop and negative stale-release cases pass. Six additional engine/storage cases
confirm that unfinished-v2 and legacy release records still block Submit,
Interaction and Close before provider dispatch. A Go adoption test confirms
typed old-release scope; repeated settlement preserves its original receipt.

C2 also preserves read-only checking for a separate current request while an
old-scope release remains unknown, clarifies the old-Submit message and links
the empty-name hint. Current affected Go races/API/native checks, frontend
unit/types/drift checks and the mounted narrow/wide session-controls campaign
passed. The canonical C1 make test and full make test-ui results are reused for
unaffected obligations; no fresh whole C2 gate is claimed. The original stamp
reviewer and the same technical main/code child confirmed C2. Both original
technical rework reports and every failed run remain unchanged. Explicit optional
advice adds no outstanding assigned work.

Completion includes synchronized lifecycle/M5 records and delegated exact
member acceptance. T11 is next; the whole Epic, final runtime pair, actual
Wails/dialog/provider qualification and later release gates remain pending.

## E16-T9 settings and first-run completion, 2026-11-12

T9 completes M5.1/M5.3/M5.5 and the Settings portion of M5.2 in source/fixture
member scope. CO's delegated acceptance follows the original independent
rework and the Task Evaluator, two non-authoring Task Operators and scoped Epic
Evaluator's affected confirmation. E16 remains In Progress; T10 is next.
Final assembled qualification remains pending. T10 retains exact
production admission, Controller adoption, Gul-local UpdateSession and guarded
writer release.

Settings persist in a strict, revisioned `gul.config/v1` record. Owner-only
directories/files, bounded reads, duplicate-key and symlink rejection, atomic
replacement and cross-process CAS protect configuration. Initial host flags are
imported once; explicit flags retain effective precedence. The UI shows saved
and effective values separately and identifies changes requiring restart.
Diagnose and plist inspection do not create configuration.

The shared React product entry now mounts Korean settings and the first-run
wizard. Defaults use compatible public-v2 Profiles, their advertised default
model and medium effort when compatible. Ambiguous choices require selection.
Instance/config-scoped catalog caching reports stale state after refresh failure.
New creation captures defaults once; an existing uncertain creation retains its
original inputs and key after settings change.

Native host controls require a separate random credential delivered through the
pinned, challenge-bound Wails bootstrap. A local Origin and a remote login cookie
alone cannot authorize native selection. Remote responses omit native paths and
reject local-field updates. The credential remains in memory and never appears
in a URL, QR code, configuration file or public RPC response. Headless attachment
does not manufacture native file dialogs.

Modern host setup imports a prepared, private provisioning capture and checks
the exact unchanged public-v2 inputs. It neither authors private provider state
nor fabricates bindings or instruction digests. A missing host prerequisite
remains setup-required. Failed or conflicting imports remove only an unreferenced
copy created by that operation. Existing captures and uncertain config outcomes
are preserved.

Workspace management uses approved roots, relative browsing and native Mac
selection. Rename, hide, favorite and removal affect Gul presentation only.
Removal refuses live bindings and unresolved creation, submit or controller
operations, including an unknown interaction after a closed projection. It
preserves recovery identity and never deletes provider directories.

Functional evidence includes config restart/flag/CAS/privacy checks, native versus
remote route guards, Profile/cache/default tests, exact provisioning refusal,
import cleanup, original-key lost-acknowledgement recovery and unsafe-removal
regressions. The mounted product was exercised in Chrome on this Mac at narrow
and wide widths: first setup, four-tap remote Workspace registration, conflict
draft retention/reload, changed creation defaults, Workspace management and
Settings sign-out. A local QR image decoded to the configured HTTPS root.
The browser fixture injects authenticated native bootstrap, picker, provider and
auth responses; it does not qualify an OS dialog, actual Wails bootstrap,
Dolgorae setup or a physical phone. Independent Go route tests cover the changed
authority boundary.

Original failed generation, compilation, frontend and aggregate race checks are
retained. The first candidate passed the required serial `make test` gate.
Independent first result assessments then found the wizard access regression;
the technical review also found address, prerequisite and precedence defects.
Their original negative verdicts remain evidence. The finite corrections keep
completed first-run history, preserve navigation during incomplete setup, route
sign-out through the existing retry owner, normalize addresses through the shared
host parser, preserve the explicit prepared-file prerequisite before managed
selection, and distinguish explicit flag overrides from pending restart.
Native root CAS approval now precedes attachment persistence. Unique private
capture copies avoid interrupted-file retry poisoning. Effective policy approval
is required before setup completes. Focused current race/API checks and the
repeatable mounted Settings campaign cover these corrections. The original
owners confirmed their corrected obligations; all original negative reports and
future whole-Epic states remain retained. A final isolated correction applies
saved model/effort to omitted fresh inputs on the preserved fixed-file path,
with a direct race-checked regression. Managed selection still disables that
fallback. CO accepts the verified member composition; no fresh whole-gate or
technical-review pass is implied for later hashes. Prior
T8 evidence remains applicable only to unchanged prerequisite behavior.
The frontend build no longer enforces the old compressed-size performance
budget, following Master's current directive. Compression, reproducible generation
and manifest/hash verification remain intact. No performance campaign,
personal-state/native07 action, Serve/trust change, installation, publication or
broker operation was performed.

## E16-T4 current handoff, 2026-11-11

The selected development H3 is source
`d40303b4df3a95acf3ba2758e54a46d6d2838e40`, binary SHA-256
`e676dabc8b6ea2703cdf21003bddf572a5d18be48d53a923525df0bd3b1ead1d`.
The rebuild dossier owns that input selection. Published provider admission,
H1 and the pinned Codex/companion inputs remain unchanged. Older checkpoint
sections below retain their original scope and do not supersede this selection.

Remote admission now scopes Funnel and self-Serve refusal to Gul's endpoint,
requires matching supported CLI/daemon versions and bounds background evidence
by output size and expiry. It preserves unrelated routes. The local browser
check covers create, retained drafts, explicit Submit, current approval, live
responses, Close and reload. Watch action notifications now publish STATE;
the fixture provides the aggregate-close identity and terminal intent.

Focused native checks cover worker loss followed by permitted same-Run Close,
busy refusal and safe-idle named cross-build recovery with retained operation
receipts, and genuine v0.1.3 legacy/modern coexistence. The latter also exercises
actual Gul create, final response, listing and consented Close. Logical closure,
Writer release and physical fixture teardown are separate assertions.
Cross-build teardown must use each actor's verified original executable.

The handoff fixture now requests READ_ONLY before StartRun and hashes that mode
using H1's canonical `read_only` configuration value. Writable configurations
retain `canonical_workspace_write`. The driver refuses a wrongly prepared mode.
Focused driver modes preserve failures and do not claim whole-M2 passage.
Applicable browser, first-WRITE, original-key recovery, history and stream
evidence retain their original image bindings. Final-artifact qualification
remains with the later integration and final-pair work.

Master's current directive suspends performance measurements and performance
exit gates, and selects this machine's browser instead of phone/Serve work.
Original failed campaigns remain failed. Preserved native incidents, including
an incorrectly writable handoff fixture, remain under CO retention pending a
supported disposition; their logical settlement is unproven. Keep incident
identities, commands and reports in runtime evidence rather than repository
authority. Locked H1 source must remain free of tool-hook state.

CO accepts T4's exact member result after independent assessments and verified
local document/integrity corrections. T4 is Completed. T5's independent
packaging/offline work is preserved outside this member candidate; its online
rehearsal remains due. This handoff grants no original-incident repair,
installation, publication, whole-Epic acceptance or H4 completion.

## E16-T5 packaging and early recovery rehearsal, 2026-11-11

M3.1 provides `make app` and `scripts/package-app.sh` for a local macOS arm64
release-tagged bundle. Its manifest records the source commit, working diff,
untracked file digests, toolchain/frontend identities and packaged file hashes.
The plist declares `xyz.rootkernel.gul`, version `0.1.0` and minimum macOS
`14.0.0`. Packaging refuses existing outputs and removes only its own failed
output. The actual bundle and embedded build tags were inspected; the three
failure-path checks and Makefile contract fixtures passed. Packaging grants no
installation, signing, publication or provider inclusion.

The rehearsal exposed a Gul admission defect in migrated legacy data. Migration
13 already maps an old unknown SubmitTurn to its owning Session's manual
attempt, but generic guards also treated the original empty Controller-reference
list as a subject-wide fence. A separate modern Session could be created while
its initial Submit and Close were blocked before dispatch. The correction uses
only that exact existing migration mapping: the owning Session remains blocked
until local manual review, unrelated Sessions can proceed, and a retired local
row never changes the original provider outcome. Unmapped, pending, non-Submit
and modern unknown effects retain their conservative fences. Submit,
Interaction, action evaluation, Writer and Close guards share this rule.
No migration statement, digest or provider record is rewritten.

The same regression fails against the preceding committed source and passes
after the correction. The eight-case storage matrix, engine manual-review
regression and affected storage/engine/API race tests passed. The final serial
`make test` command completed with exit zero. Its extractor was degraded; the
child exit and stage output are the verification authority.

M3.2 combines these bounded results against the selected H3
`d40303b4df3a95acf3ba2758e54a46d6d2838e40`:

- Actual isolated v12 and v13 copies upgraded to schema 17, retained original
  rows and migration digests, matched current schema SQL, and completed modern
  creation, Submit, final response, draft B and authoritative Close.
- The v12 copy completed actual paired idle backup, Gul-only offline restore
  and online reopen against the same provider state. Session/Run identity,
  CLOSED state, draft B, exact carrier inventory and source data were retained.
- The v13 copy completed actual stopped-data backup, verification and Gul-only
  offline restore. All restored rows, original legacy identities and drafts,
  schema/digests, carrier SHA/mode/owner and sidecar exclusion matched. It was
  not reopened online: the common online path uses the v12 result with the same
  current schema and exact Gul/H3 images.
- Both v12 and v13 Closes first returned RecoveryRequired and reached CLOSED
  through retained Close progress. The v12 operator read returned failed
  precondition; the v13 recovery call also returned failed precondition. Neither
  case is direct-Close evidence. The original driver/aggregate failure remains
  failed. Its early return
  omitted the planned v13 online restore; canonical Section 7 does not require
  online restore once per historical source version.
- Both Runs were publicly CLOSED with Writer NONE before the exact owned
  Primary fixture termination. Five physical-absence samples passed. This was
  explicit fixture termination, not ordinary Primary Profile stop; the disposed
  namespace is retained and never reopened.

Section 7's mixed legacy/modern listing and holder behavior reuses T4's accepted
Case 5. Original-key lookup, definitive refusal, delayed acceptance, newer draft
and shared attachments reuse the applicable source regressions and retained
native evidence. The guard correction changes the Gul image, so earlier native
cases establish only their original image's execution; the current full gate
and actual migration rehearsal support the affected-source applicability.
The original native07 incident is untouched. No full native campaign,
performance or physical-device pass is claimed. E16-T16 requalifies the final
Gul/provider artifacts. TE, two independent TOs, EE and CO product review support
the exact T5 member acceptance under Master's delegation. TE's original record
REWORK is retained with the verified local clarification that both Closes used
recovery. E16-T5 and E16-T6 are Completed; E16-T7 is In Progress; the Epic remains In Progress.

## E16-T8 result and attachment completion, 2026-11-12

The mounted interface reads public-v2 individual/group results and existing
root-authorized merged artifacts. The gateway negotiates the three added read
methods. Dolgorae and the pinned H1 are unchanged. Group and merged IDs come
from existing references; the public read surface does not enumerate them.
Primary inline-only merge responses cannot be recovered through artifact lookup.

Result reads validate source, task, role and configuration links, typed
availability, component manifests and complete byte length/SHA-256. Artifact
chunks honor both the provider maximum and Gul's 256 KiB bound. The existing
64 MiB memory cache validates the owner before lookup and separates owner Runs.
The browser verifies complete content before display, refuses changed paging
snapshots and retains explicit failed, expired, unknown and missing sources.
The checked body is `dolgorae.merged-findings-output/v1`; its semantic merged
identity and group linkage remain unverified. Opened reference IDs and Korean
outcome labels accompany coverage and conflicting claims.

Stage and Discard share the draft CAS transaction. Private JPEG files are
validated before metadata and references are linked atomically. Known CAS,
invalid-input and missing-session rejection remove only the newly staged file.
Unclassified storage errors conservatively retain it for existing orphan
reconciliation. Discard removes only a current-draft reference; unresolved
attempt references continue to protect their stable bytes and paths.
Empty-text SaveDraft preserves attachments unless replacement is explicit.

The draft machine preserves text entered during upload, drains an explicitly
queued save, and blocks text saves and new Submit while attachment state is
busy or uncertain. A synchronous form-level fence also covers image decoding
and JPEG conversion before the draft CAS begins. Existing-attempt recovery
retains its original identity.
A current authoritative read can reconcile attachment revisions while keeping
newer local text when the stored text matches the operation's baseline.
Different stored text remains an explicit conflict; replacing local edits is
labelled as discarding them. Background or older read tokens cannot clear
uncertainty. No attachment mutation is automatically replayed.

After reboot, HEAD and all 34 paused WIP files matched the checkpoint.
The original evidence was restored. The first TE result retained two Low
findings and pending evidence; TO1 passed, TO2 identified the clean-draft Submit
bypass, and EE identified the real protobuf coverage-enum display mismatch.
The separate technical review completed with a fresh main and four native
code, requirements, verification and UI reviewers. CO adjudicated the complete
issue set and applied bounded fixes and direct regressions. Existing stale-view
warnings and non-conflicting browser evidence were retained; speculative future
states and an automated-unit-only test requirement were not added as gates.

The technical main ran a prohibited git write-tree command, which changed index
cache metadata. CO verified that the existing binary patch and all 40 reviewed
blobs still matched the original candidate. Prohibited command results were
excluded from the verdict; the deviation and all four original reports remain
retained. No review retry or metadata restoration was used.

The required serial make test passed before these finite corrections. Its first
two attempts failed at the environment boundary: the default Go was 1.27.4
instead of 1.27.1, and the local validation environment referenced a removed
Python executable. The cached Go 1.27.1 and an installed Python 3.14 interpreter
restored the existing project-local checks without a host installation.
The failed attempts remain failed. Applicable full-gate evidence is reused
with current focused races, frontend tests, typechecking and generation/SOT
checks; no new whole-gate result is inferred from focused checks.

Focused regressions cover owner-bound caching, full bytes and chunk limits,
nonempty merged conflicts and schema rejection, draft CAS/current-reference
discard, unresolved attachment retention, text/reconciliation fencing and
queued saves. Authenticated HTTP checks distinguish missing credentials and
CSRF denial from input validation, accept a complete 4 MiB image and reject
larger input, and refuse result bytes when expected length/hash changes.
Initial compile, fixture, JSX, test-stub and lifecycle-header check failures
remain in the retained history, followed by their actual corrected checks.

This Mac's headed Chrome supplied the functional evidence with constructed
typed clients. The original resize/file/capture/paste/discard and paging-fault
observations remain applicable to unchanged paths. The controlled Submit
regression produced one call before the fix, zero while uncertain after it,
and one explicit call after reconciliation. A later focused assessment found
the pre-CAS conversion interval still open; a held-decode browser regression
reproduced one call before that correction and zero after it, followed by one
explicit call after staging. Current production-shaped group
states rendered Korean labels without raw TaskOutcome enums in the result DOM.
Eight attachments disabled a ninth input while the composer remained visible
at 390 px. Opened IDs, merged conflicts and claims were checked at narrow width.
Owned QA browsers and servers were closed. These are source/fixture checks,
not fresh H3-native, physical-camera or final-pair qualification.

The first and affected assessments retain their original verdicts and scoped
applicability. The finite concurrency correction received focused non-authoring
confirmation. Roles and requested settings were preserved; the Epic Evaluator
continued through a disclosed conversation fork after the original was locked.
No omitted role was silently substituted.

CO's delegated member acceptance completes E16-T8 and opens E16-T9.
E16 remains In Progress. Final native/account/security/pair/soak obligations
remain with their later owners. Performance and physical-device checkpoints
remain suspended under Master's current directive.

## E16-T7 activity and changes completion, 2026-11-11

The candidate connects the mounted v2 interface to usage and typed Turn-state
activity, real HEAD/Working diffs and the retained read-only Files explorer.
It adds no migration, provider contract change or production mutation.
Gul's local v2 adapter retains typed Turn states in the existing activity JSON.
The first plan assumed that Snapshot.TurnID was persisted; source inspection
disproved that assumption before implementation. Automatic collapse instead
requires an exact known terminal event, preserving unknown and pruned history.
The original plan and negative plan assessments remain retained.

Focused frontend checks cover exact revision reconstruction, 500-line content,
word highlights, additions/deletions, Unicode and final-newline differences,
truncated/binary fallback, terminal allowlisting and full uint64 usage.
Provider fixtures use the pinned generated operational-v2 wire types and the
production decoder; they are constructed conformance evidence. Go race checks
cover those fixtures, authenticated v2-Session/local-FileService Workspace
identity, projection, path/private-alias refusal and bounded directory pages.
The initial test-type compile failure remains retained; the corrected focused
Go run passed. No new performance campaign was run.

The retained T6 public responses contain actual H3 command start/completion and
exit zero. That older API did not project usage; the capture establishes no
producer absence or fresh T7 native display qualification.

This Mac's browser exercised the mounted ReadApp with typed fixture clients:
activity start/completion, usage, exact terminal collapse/expand, two-click
Changes selection, 390 px unified and 1024 px side-by-side diffs, source and
Markdown previews, one status badge and hidden `.git`. The saved Korean draft
survived inspection-tab navigation. Screenshots exposed a cramped initial
layout; inspection tabs now use the available center width and hide the composer
while retaining its state. Unsafe Markdown links remained inert.
The fixture's missing heartbeat/rejoin behavior was corrected. Both retained
first-candidate screenshots still show reconnecting and unknown freshness; they
do not establish continuous live delivery. QA issued no Create or
Submit. Its own tab and loopback server were closed; user tabs and native state
were preserved.

Independent first-result REWORK reports identified the empty Files root,
terminal-evidence loss and comparison-selection identity defects. Their original
verdicts remain retained. Corrections normalize root to `.`, reopen groups when
terminal evidence is lost and bind comparison results to Workspace/path.
Fixed-revision previews and the narrow revision switch remain available alongside
the diff. The mounted v2 view uses Korean catalog copy, accessible add/remove
labels, theme-aware status text and one horizontal scroller per split revision.
Coarse-diff counts and projected-text/byte-identity limits are explicit.

A small actor-memory observation now exposes the last validated stream projection
through Gul's own v2 response. Typed v2 refusal triggers MINIMAL fallback; invalid
or mismatched projection frames cannot update the source. Heartbeat-only changes
notify the existing Hub without advancing the durable checkpoint. Missing actors
and fresh processes report unknown; no provider calls or durable storage were
added. Focused races cover fallback, source notification, isolation and restart;
the actual generated frontend transport test covers root normalization. Unknown
future enums remain fail-closed under the preexisting pinned validator.

The first serial gate failed because a reviewer hook created ignored runtime
files inside the generated contract tree. The two owned hook files were retained
and removed; no generated source was changed by that cleanup. The failed gate
remains a failure. The subsequent serial `make test` passed. Its log extraction
was degraded; command exit zero is the aggregate result, not complete warning
extraction.

Affected independent assessments and CO local verification settle the original
current findings without changing their reported priorities or REWORK history.
The v2 fallback now validates exactly one typed version-2 refusal; it no longer
consults the v1 error mapper. A later focused race regression rejects
OPERATIONAL-only events in MINIMAL and accepts its qualified state/heartbeat
inventory. This literal contract guard adds no new provider policy.

Post-review corrections distinguish unavailable revision previews from confirmed
missing files, constrain long-line scrolling to the diff, label typed active and
unknown outcomes separately, and preserve locale and visible line-ending changes.
A 1200-character line at 390 px kept the 343 px panel bounded while the diff
scrolled independently, including by keyboard. A controlled CSS experiment
removed and restored only the two new width rules: the panel overflowed without
them and remained bounded with them. All three source labels were observed in
the mounted fixture. The authenticated API test also checks explicit unknown
source before observation. The final frontend selection passed 20 tests;
typecheck, affected provider/API races and frontend reproducibility passed.
The full gate's unaffected stages are reused with these exact local corrections;
a second full campaign was unnecessary.

TE, two independent replacement TOs, EE and CO product review supply the current
member composition. Two technical review operations retain their original
reports and limits; the last operation predates the enumerated local fixes.
Extra unit-only campaigns and aesthetic changes were not adopted as acceptance
gates where deterministic browser evidence and the original criteria suffice.
Current T7 functionality is accepted under Master's delegated member authority.
M4.4/M4.5 and all later Epic obligations remain due. E16-T7 is Completed,
E16-T8 is In Progress, and E16 remains In Progress.

## E16-T6 isolated native browser rehearsal, 2026-11-11

The first reuse-only plan was corrected: T4's headed browser used a fixture,
whereas T5's actual H3 work used an API driver. M3.4 requires a browser against
the same isolated instance. TE, two independent TOs and EE assessed the bounded
correction before execution. It added one fresh namespace, not another historical
migration or full native campaign.

The successful rehearsal used Gul source `54b3a3a1ce94faad046ccd3009ddbe98d4729d8f`,
the selected fixed H3 and pinned Codex with accountless scripted loopback.
A dedicated headed Chrome profile used the actual authenticated loopback HTTPS
service. Browser observations cover existing modern history; mode selection;
Writer-busy refusal with retained input; original-result lookup and explicit
draft import; new modern creation; saved draft/reload without automatic Submit;
explicit next Submit; current permission approval limited to the private
Workspace; final response; same-Session reload; and Close with Send disabled.
Both Closes passed through recovery/attention before CLOSED. Reconnect/capacity
hints were observed; their appearance is not a performance qualification.
Desktop views at 1280 and 1024 were inspected without horizontal overflow.

The initial private driver omitted the provisioning copy and failed before
Session creation. Its failed result and successful cleanup remain retained.
The corrected driver copies the captured file to the canonical private data
path. A browser-control timeout also closed the first owned Chrome process;
the same native fixture retained its Close progress, and browser reconnection
observed CLOSED without another Close dispatch.

The final driver and campaign exited zero. Independent public reads confirmed
both owned Runs CLOSED with Writer NONE before exact owned fixture termination;
five physical-absence samples passed. The browser logged out, cleared its own
cookies and closed. Its temporary profile was removed after separate absence
checks. Aside's certificate refusal happened before login; its own QA tab was
closed without changing user trust settings. Other browser tabs and the original
native07 namespace were untouched.

Executable, frontend, API, host and gateway sources are unchanged from T5.
Its full serial gate is reused; only current record/integrity checks are due.
The retained handoff binds images, configuration, provisioning, effect packet,
UI observations and cleanup for later work. Disposed roots remain closed.
No phone, Serve, performance, installation, publication or whole-Epic pass is
claimed. TE, two independent TOs and EE confirmed the current T6 obligations;
CO accepted the exact member composition under Master's delegated authority.
One quota-unavailable Argon TO was replaced by a distinct Codex GPT-6.1-Sol/high
session under Master's explicit approval; the original reports remain retained.
E16-T6 is Completed, E16-T7 is In Progress, and E16 remains In Progress.

## 1. Boundary

This memo records current investigation and execution context. It does not override Required Specifications, accepted ADRs, Architecture, or Roadmap. An observation here is not Current State and does not freeze an external protocol.

## Current provider handoff

H3 has been received and its selected corrected H1 matches Gul's pin. The
producer roadmap at `3c7cc394b2d24711010090003a16daa266cf3042` confirms the
Phase 3 Epics complete and EPIC-022 Planned. TASK-092's Gate A addendum accepts
Gul `bf6f4e7657d3094a0d007ff34ea7a8fcecb928a7` with that corrected selection.
The fixed binary, package and runtime inputs are recorded in
[dossier Section 0.3](todo/GUL-REBUILD.md#03-e16-epic-squad-execution-brief-2026-11-07).
H3's own Task-time state predates whole-Epic acceptance; the later roadmap
establishes lifecycle completion without changing the artifact identity.

The initial documentation-only preparation is historical. Master subsequently
authorized E16 Epic Squad execution with delegated member acceptance and scoped
commits, retaining the explicit Podway opt-out. E16-T1 was the sole active
Task during its implementation. Its completion commit recorded T1 as Completed
under delegated member acceptance. T1..T3 are Completed under that delegation.
The roadmap owns T4's current review state and its successor ordering.
No installation or publication is included.

Gul starts from `27ebc86b9e63f62db61d5e12576e4e231c735a6e`. Its v2 UI and local
draft RPC preparation is committed context, not E16 completion. Preserve it and
assess the remaining Task outputs against original requirements. Master also
confirmed the network target and selected Herdr/Claude technical review.
The current Squad uses the supplied Herdr profiles and the approved execution
envelope; the earlier preparation did not itself authorize implementation.

## E16-T3 source/fixture and early native completion, 2026-11-09

CO accepted T3 under the delegated member authority. The checked generated-v2
fixture, protected HTTPS/core/SQLite integration and browser scenarios cover
M1.6 at both declared viewports. The five-minute ten-session/three-client load
campaign and accumulated-history actor-read checks retain their scoped evidence.

The required serial gate passed after the final code corrections. Focused races,
the real-HTTPS retained-repair regression, mounted/remount browser recovery and
generated bundle checks passed. Technical review resolved its original eleven
findings; three finite local corrections then passed their direct checks with
independent Evaluator confirmation. They preserve supported legacy closure,
return a typed no-effect rejection when retained repair denies admission, and
let an open panel follow fresh authoritative eligibility. The original reviews,
severities, failed attempts and narrower verification limits remain retained.

Migration 17 adds a non-secret authority-digest sidecar without changing
migrations 1..16. Identical-context permanent rejection survives core reopen,
client remount and new keys; the serialized admission guard creates no attempt
and dispatches no provider call. Original duplicates retain their receipt.
Capture-only metadata cannot clear the fence. Genuine checked authority
progress permits reevaluation; unresolved operations are never cleared by UI
refresh.

The current-backend early native campaign passed against fixed TASK-094 H3
source `c64e614906184f19681181c0fe3824030b008bee` and pinned actual Codex with
scripted loopback Responses/MCP. The uninjected first Session closed before
the separate pre-forward Submit-loss case. Actual complete original-key absence
and fence, explicit immutable replay, duplicate accepted identity, restart,
retained draft, event reconnect and both authoritative closures passed. Three
WRITE files each contained one `write-once`; protected canaries were absent.
Driver and campaign exited 0 with no protocol/cleanup errors, no owned physical
remainder and no unattributed platform temporary addition. Planned exact idle
Primary fixture SIGTERM was identity-checked and followed by five absence
samples; ordinary Profile-stop qualification remains unclaimed.

Later finite admission-result/UI corrections reuse that native result only for
its unchanged exercised paths, with fresh focused races, real-HTTPS and browser
evidence for affected behavior. This is early `native_gate_b` test-build evidence,
not loss of an accepted acknowledgement, native retryable provider refusal,
real-account, device, soak, final-pair or release qualification. The temporary
external-repair presentation while native Close was still Closing remains an
observed limitation. E16 stays In Progress; T4..T16 remain Planned and H4 is not
delivered.

### Historical T3 implementation checkpoints, 2026-11-08–09

The following checkpoints preserve their original candidate and pending-state
observations; the completion decision above records their current disposition.

T3 is an unaccepted implementation candidate. It adds an explicit server-owned
generated-public-v2 fixture behind the actual protected HTTPS host, core, SQLite
and checked React bundle. Controls use private stdin, outside product routes.
The legacy v1 fixture remains separate.

Focused real-HTTP checks cover first WRITE, shared draft CAS, five typed cards,
protected reply loss/original-key lookup, consented close, bounded history and
full original reads. Browser checks run the checked bundle at 390x844 and
1440x900. The separate five-minute campaign uses three independent authenticated
browser contexts and ten active sessions; results are fixture evidence, not
native/device qualification.

The saturated real-engine fixture exposed allocation livelock when a selected
waiting actor refreshed its observation before acquiring a stream. Bounded
pending reservations preserve that choice for up to nine seconds, while higher
priority foreground work can still preempt. The corrected race-enabled fixture
checks the seventh foreground handoff, strict six-stream peak, degraded peer
rotation and background observation within ten seconds. Direct SQLite actor
reads use ten active and 500 closed sessions, measuring actual queries and
returned rows/values rather than inferring physical disk I/O.

The active Close entry is an initially-off, explicitly labelled stop-and-close
switch. Switch-on opens confirmation; only the second explicit confirmation
dispatches. Cancellation and changed Turn/consent context reset consent.
The assembled browser also found and corrected small logout/summary targets and
an unstable composer label after a saved draft was loaded. Long-history checks
also exposed a jump button over Send and missing authenticated-header space;
the corrected layout reserves that space, keeps the jump control in flow,
and scrolls conversation/status content separately from the composer.

Development builds admit only the compiled fixed H3 checksum under explicit
isolated CLI selection. Released-provider admission remains unchanged; release
builds refuse the option. A private disposable-account attestation is needed
when the candidate provider HOME is the actual OS account HOME. The native
harness uses private per-run roots on the current account, as Master approved
on 2026-11-08. It captures native account HOME/platform TMPDIR and private
CODEX_HOME independently, and runs scripted WRITE with non-login `/bin/sh`.
The earlier separate-account prerequisite was a Coordinator choice and is
superseded; its original assessments and failures remain retained.
Preflight and driver builds are offline checks. Master approved the prepared
Gate B and delegated same-scope harness corrections and retries on 2026-11-08;
each attempt retains its exact packet and mandatory owned cleanup.
The actual attempts reached Gul startup and authentication but stopped before
native session creation. They exposed and corrected a consumer handshake error:
v2 capability requests must carry protocol 2, including the initial query.
The transport regression now rejects protocol 0.

The selected fixed H3 still omits `ObservationService.WatchRunEvents` and
`ObservationService.ListRunTimelineItems` from its public-v2 supported methods.
Both are in Gul's current required subset. Direct non-allocating calls to both
public-v2 endpoints returned Unimplemented; the fixed producer registers only
the v1 Observation service. The independent EE confirmed this availability gap.
Admission to that original image remains closed; no fallback or reduced subset
is adopted. Master selected the corrected TASK-093 H3 on 2026-11-08: software
source `9c9b9de96624c31b74f77f91d5843c2227c85da5`, image SHA-256
`e4a760cbb0bddd198a00ef8541b651a985b0b8c1c615c357c841847ce278c061`.
At that checkpoint the isolated development and native request pins selected
only that image.
The producer's endpoint/current-validator evidence applies to the unchanged Gul
consumer source; actual Gul Gate B and affected result assessment remain due.
Original H3 failures and producer acceptance limits remain separate.

On 2026-11-09, Master selected the TASK-094 correction after CO verified the
Dolgorae reply, immutable artifact and source binding. The current H3 source is
`c64e614906184f19681181c0fe3824030b008bee`, image SHA-256
`2874da9c6e1125554742bbd16c84f42ae9c2e031e21dbca5959d4020c9e57044`.
The development and native request pins select that image while the released
provider, H1 and Codex/companion inputs remain unchanged. The producer supplied
native sequential-Turn and schema-4 lifecycle evidence; Gul requalifies its own
fresh private execution. Old TASK-093 failures below retain their original scope.

The first attempt on the replacement passed provider admission but exposed a
consumer startup mismatch: Gul copied the display name into the immutable
admitted purpose label. Creation now preserves the captured label, including
its absence, while retaining the independent session name. The focused
regression failed before the correction for both absent and present labels.
The replacement admitted a real session, but first-WRITE qualification did not
complete. Recovery exposed a second capability path still sending protocol 0;
all v2 requests now use protocol 2, with a failing-before and passing-after
post-handshake regression. Accepted local configuration also now comes from the
provider projection rather than display-name or requested-value defaults.

The original session's public Gul Close remained blocked after that transport
correction. A cleanup-only Close through the exact H3 and original Controller
returned nonretryable TRANSPORT_FAILURE with uncertain acceptance; subsequent
same-Run status reads returned RUN_STATE_CONFLICT during snapshot capture.
These errors do not establish a producer root cause or completed cleanup.
The original Run, carrier and private runtime state remain retained under
Coordinator custody. At that checkpoint, CO required both logical and physical
cleanup before another attempt. That overbroad retry prerequisite was later
withdrawn for the abandoned isolated case, as recorded below. Generic Profile status for another server key does not
settle the qualified Run. Gateway cleanup had also unlinked its copied
executable while persistent Run/Profile workers could still reference it.
The process observation showed those H3 paths while their cache directory no
longer existed. This is a Gul defect; its causal relationship to the native
Close correlation failure is not established.

The candidate now separates a stable per-digest executable image from each
gateway's socket/cwd/TMPDIR directory. Every start validates the selected source
and strict private cache attributes and reuses the complete image's path and
inode. New images use a verified, synced temporary copy and Darwin atomic
no-replace publication. Stop retains the image; a stale socket also retains its
owner record and reports unsafe cleanup before any new launch. This includes a
reaped child under a still-live host and a settled orphan with a retained socket.
The 128-entry runtime-root cap remains fail-closed. Provider temporary entries
and interrupted copy directories have no implicit collection policy. Owned
native runtime state still requires complete cleanup after its consumers settle.

Dolgorae's reply identifies same-Run recovery for a pending writer release.
Review of the selected source narrows its applicability here: public orphan
cleanup skips `owned` candidates, and the original transaction is still
`prepared`. Advancing that phase requires the original worker and dedicated
server identity matches before capturing a retirement scope. The missing
recorded executable prevents that worker proof. Orphan inventory ownership is
not a substitute, and process absence alone cannot supply the missing prepared
scope. No cleanup or recover mutation was dispatched on this proposed route.
That same-Run recovery limitation remains historical. Dolgorae subsequently
reported an explicit operator stop of the four original test processes. CO
confirmed their PID/group absence, preserved the failed private state and
withdrew the overly broad requirement to logically repair a discarded isolated
test before a fresh retry. This is physical termination, not normal Close or
writer release. The image fix is prospective and cannot
restore the already unlinked inode. Fresh isolated retries retain that history.
No native pass or T3 completion follows from the old-case disposition.

The next native retry accepted a first WRITE and produced its provider final
response. Its environment check misread trailing Apple launch metadata as envp.
The parser now stops at the empty environment terminator before checking private
CODEX_HOME and forbidden real environment variables. Focused race regressions
cover trailer spoofing and preserve rejection of real credential/instrumentation
variables. The following retry passed environment capture but timed out waiting
for Gul's final projection. Both cases were closed through the public provider
and their known processes were stopped; all targeted PID/groups were confirmed
absent. These remain failed cases, including their nonstandard Profile cleanup.

Source inspection found the integration defect: v2 credential allocation passed
an empty policy, producing a plain Caller Run without a Session aggregate.
Required aggregate reads therefore failed and prevented observation commits.
The adapter now passes the one explicit approved host policy into the existing
Controller launch schema and rejects missing or ambiguous selection before
allocation. The fake acceptance fixture validates that launch intent instead of
manufacturing an aggregate for an unqualified carrier. Focused composition,
fixture and driver race checks pass. The corrected native harness declares its
bounded Markdown Policy source and performs compilation only inside approved
execution after private Profile startup. A separate read-only native oracle
checks the real accepted aggregate Policy and Primary binding. Required aggregate
checks are preserved; this work does not turn a plain Run into a Gul session.

After the policy correction, the required serial `make test` passed with exit 0
in 104650 ms; extraction was degraded. Qualified Profile start and Markdown
Policy validate/add/show also passed in a native attempt, but StartRun returned
`INTERNAL_ERROR` with an unknown outcome before any Responses request. Public
Run listing was empty and writer state was `none`; these observations do not
prove acceptance absence. Original operation identity and private state remain
preserved. A subsequent read-only Policy preparation succeeded and its diagnostic
Profile was stopped through the ordinary confirmed-key/operator CLI.

Source review identifies a matching pre-allocation collision: the harness held
a caller-qualified Profile on the Primary CODEX_HOME, while provisioning starts
a different successor launch contract on that same home. The producer rejects
such coexistence; its public-v2 error map omits `PROFILE_LAUNCH_CONFLICT`, which
can surface as `INTERNAL_ERROR`. The original private error is unavailable, so
this is a source-supported cause candidate rather than a proven original code.
The harness now separates the disabled Policy observer into its own private
Profile and CODEX_HOME, binds both configurations, rejects overlap and observer
credentials, and includes both roots in owned-process cleanup. This correction
has offline checks only; no new native attempt establishes its outcome.

The selected public CLI cannot stop the accepted Primary successor Profile;
prior public Run Close released the writer but left that server. CO initially
made ordinary Profile retirement a prerequisite for further native tests. That
condition exceeded Gate B, which requires product Session Close and permits
separate fixture teardown. Under the existing delegated test-cleanup authority,
CO selected explicit OS termination of the isolated idle Primary Profile after
all public Runs are closed and writer authority is none. Public registration,
private root/Profile key, kernel UID/PID/group/birth and exact pinned argv/image
are checked before one SIGTERM; bounded PID/group absence is checked separately.
The receipt records normal Profile stop as false and preserves unreused durable
state. No hidden lifecycle API, signal escalation or substitute for product
Close is used. Offline cleanup regressions pass; actual Gate B remains due.

A later native run confirmed first WRITE, its Gul final conversation and the
accepted Session Policy. The next instruction was rejected locally before any
Submit attempt was stored. Public GetRun reported idle revision 18 and captured
head 18, while Gul had consumed Watch cursor 13. BeginSubmitAttempt incorrectly
required those independent positions to match. The regression reproduces that
failure. It now keeps the fresh captured head in the immutable attempt, retains
revision/active/closed and all binding/draft/lock guards, and leaves the consumed
cursor unchanged. Snapshot-only refreshes preserve the stored cursor within the
writer transaction, so concurrent actor progress cannot be skipped or rewound.
The storage and engine race suites pass after the correction. The required
serial `make test` also passes with exit 0; its extractor is degraded. A fresh
native execution confirms that Submit now passes the local persistence guard
and reaches the fixed H3 provider. First WRITE, final conversation, accepted
Session Policy and native environment capture pass. The next Submit is instead
rejected by the provider with `RUN_BUSY` / `FIX_REQUEST`, despite the current
public Session projection being idle and ready. No additional model request is
made. The preserved native diagnostic identifies `loaded_root_after_status`,
`process_quiescence` and a failed `dedicated_scope` process proof, mapped from
`TurnBusy` to `RUN_BUSY`. The observed process is the pinned Codex code-mode
companion created after the first Turn, in a separate process group within the
same session. Source correlation gives high confidence in the next-Submit
refusal site, although the single diagnostic has no operation ID or timestamp
binding it to that invocation. It does not prove the cause of the separate
CloseRun refusal. The public v2 refusal also discards
the internal retryability and process-proof detail, so Gul does not retry it.
The failure remains preserved, and the exact owned fixture processes were explicitly stopped
with five PID/group absence observations. This does not establish public Close,
writer release or native Gate B acceptance.

The same failed case produced a separate direct public-v2 CloseRun refusal:
`CAPABILITY_UNSUPPORTED`, `FAILURE_CLASSIFICATION_REJECTED`, `EFFECT_STATE_NONE`.
Its current fixed-H3 Run was idle with no active Turn or pending Interaction and
no recovery requirement. That refusal is distinct from fixture process teardown
and remains a native product gap. Frozen-source tracing subsequently found that
Orchestrated Primary Close routes schema 4 through the legacy-only control
adapter, whose manifest gate accepts only schemas 1 and 2. Recovery takes the
same unsupported branch. A schema-4 Primary therefore cannot finish public
Close through that route. The original public refusal omits the capability
name, so an earlier admission error cannot be excluded from that record alone.
Old failed cases retain their negative results and unreused state.

The consumer also mapped every definitive no-effect lifecycle rejection to
refresh. It now preserves explicit snapshot refresh and supported lifecycle
actions while mapping permanent or unsupported-for-lifecycle actions to the
existing external-repair disposition. The stable Gul-owned error code remains
within the persistence allowlist; provider text and raw diagnostics are not
stored there. The existing error-code mapping supplies the stable Gul code.
An additive rejection field in the v2 RunActionResponse carries the existing
DomainError only for a rejected result, with one shared action mapping.
Duplicate requests retain their recorded code and action across reopen. The
operator view renders the typed rejection and suppresses repeated lifecycle
requests when the response requires external repair.

Close observation now preserves the consumed Watch checkpoint atomically and
leaves history metadata to its own worker. A terminal proof remains pending
until the matching local snapshot commits; only then is the attempt confirmed.
A newer actor revision leaves the original request pending for fresh observation
without another CloseRun call, rather than persisting confirmation without the
local Closed marker. These consumer corrections do not repair the fixed H3
routing or native process-proof failures.

The 2026-11-09 TASK-094 continuation found that the public-v2 transport
had shortened the canonical mutation deadlines. StartRun now uses 30 seconds,
SubmitTurn and ResolveInteraction 20, Interrupt/Close 10, and Recover/Reconcile
60. Engine wrappers preserve those dispatch budgets; interaction recovery keeps
its bounded preflight separate. Transport and engine regressions inspect actual
callee deadlines and retain one-dispatch behavior on lost responses. The native
driver gives compound mutation requests a 90-second HTTP budget and checks an
UNKNOWN creation using its original identity, allowing one exact-key retry only
when the public result permits it.

The first TASK-094 attempt timed out during startup and remained recovery-needed
after a same-root public status check; its Writer reservation and the producer's
replay/snapshot limitation remain negative evidence. Exact failed-fixture OS
disposition verified absence without editing runtime state. The next attempt
completed first WRITE and next Submit, but its permission request named a path
outside the accepted workspace and was declined before an Interaction existed.
Public schema-4 Close and owned physical cleanup succeeded. The fixture now
requests only workspace read permission, matching the producer's native case;
a framing regression checks that scope. Neither failed attempt is a Gate B pass.
The required serial gate on the deadline-corrected base passed with exit 0 and
degraded extraction; the later harness-only correction requires its own checks.

The subsequent native attempt reached a real pending permission Interaction but
Gul rejected its protected classification and native filesystem grant key.
Permission cards now preserve the provider's protection flag and expose only
workspace-relative grant labels. Answer construction resolves selected labels
through a fresh private map to the exact native keys, checks the native response
size, and clears the map before returning. Protected grants use the existing
no-retention and explicit reentry policy. MCP cards also preserve stricter
provider protection when their questions are not marked secret. Decoder and
engine regressions cover contained and rejected paths, exact grant dispatch,
lost-response/duplicate handling, private-map cleanup and protected MCP forms.
The failed native attempt and its explicit owned-process disposition remain
negative evidence; fresh qualification is required.

Native17 displayed the protected permission card, then exposed an unrelated
consumer observation error: the root Run had one pending tool Interaction while
the orchestrated aggregate had zero pending spawn approvals. Those counters
describe separate scopes. Operator reads now compare root cards only with the
root Run's pending Interaction count; aggregate spawn counters retain their
independent action and terminal guards. The no-spawn interaction fixture now
reports zero aggregate approvals, so answer and lost-response regressions cover
that real combination. Native17 remains failed, with its original public reads
and exact failed-fixture process disposition retained.

Native18 completed the actual permission decision, but history stalled at the
preceding Turn. The producer's page contained valid content-less Interaction
opened/resolved records before the later final response. The timeline validator
now admits those bounded metadata records and outcome-unknown terminals while
continuing to reject missing user/final bodies and malformed Interaction
metadata. Forward/latest regressions and the acceptance fixture use the producer
shapes; the fixture also supplies protected workspace permission and MCP cards.

Its cleanup Close returned UNKNOWN after the canonical 10-second call; public
reads retained ABORTING/SETTLING with a named Recover action. The native driver
now follows only the public permitted Recover/Reconcile action with stable IDs
derived from that original Close, preserving consent and stopping on repair,
rejection or a bounded unresolved outcome. A recovery receipt alone cannot pass
closure: the driver still requires public local Closed, and the existing
teardown checks require terminal aggregate, released writer and process absence.
Native18 and its original unresolved Close remain failed evidence. Its final
owned Profile processes were explicitly disposed after recording the state.

The latest TASK-094 native attempt completed first WRITE, the permission
decision, protected MCP input, explicit next send and all corresponding final
conversation reads. It stopped at the fixture's second-creation assumption:
the actual WRITER_BUSY response is terminal REJECTED/FIX_REQUEST with retry
disabled, and a separate public lookup of that exact original operation is
UNRESOLVED. No original-key retry was dispatched. This candidate therefore has
no Gate B pass; a supported native retryable-refusal scenario is still unestablished.
Its cleanup Close also remained unresolved before a named recovery action could
be dispatched. Original public observations and explicit owned-process
disposition are retained separately. The production/fixture candidate passed
serial make test and test-ui, including the five-minute load; those results do
not establish native qualification, Task completion or H4 delivery.

The driver had also abandoned Close recovery after one failed public operator
read. It now re-observes transient unavailable, deadline, precondition and rate
limit responses within the original 120-second Close bound, without dispatching
recovery until a fresh public view permits it. Authentication and authorization
failures still stop immediately. Failed reads and cleanup failures retain their
transport codes without raw error prose. Focused driver regressions pass for a
transient read followed by permitted recovery and for denied access with no
recovery. This later driver correction ran in native20: first Close reached local Closed, and a distinct
Session completed its WRITE, Gul/gateway restart, retained draft and event
reconnect. Native20 remains failed: permitted original-key retry is unmet, and
the second Close hit a read-order race before teardown found a retiring worker.
Its original failure and separate identity-checked process disposition remain.

The driver now re-reads GetSession after a non-closing no-action operator view
and requires two persistent no-action rounds before failing. This handles local
Closed being committed between the two public reads without dispatching another
mutation. The transient-read, closed-between-reads and persistent-no-action
regressions pass.

A late preterminal authority batch could preserve closed_at while overwriting
closing and attention after closure, even at the same Run revision. The storage
writer transaction now rejects that batch; independent history writes remain
allowed. A distinct terminal-conflict marker lets an already-observed Confirmed
Recover/Reconcile retain its result after local Closed without replacing the
terminal snapshot. Ordinary revision conflicts still leave confirmation pending.
Storage rollback/reopen and ordered Close/Recover regressions pass. These later
storage/driver corrections passed their focused regressions and a serial gate;
earlier UI evidence retains only its unchanged scope.

Native21 establishes the test-build pre-forward Submit loss, actual H3 complete
absence and fence, explicit original-key replay acceptance, duplicate accepted
identity, native WRITE and final response. It still fails whole Gate B: first
Close projects external repair, while physical fixture cleanup completes with
no remaining owned process. The retained public diagnostic shows a Closed root,
Writer NONE, profile_membership_cleanup_required and an ABORTING/SETTLING
aggregate. This does not yet establish whether normal uninjected Close settles.

The assembled retained-reader wrapper hid ConfirmedClosure and the actor's
concrete-adapter test skipped pending Close observation. The wrapper now preserves
that optional capability, including with latest-page support, while legacy
capabilities remain unchanged. The actor uses its attached checked v2 port for
wrapped pending-close reads. Regressions reject raw Run Closed while the aggregate
settles, then confirm the original Close after terminal proof, without another
mutation. The next native case closes the uninjected first Session before the
replay case. Known external repair while Closing is only observed within the
same retained 120-second deadline; no repair mutation is inferred. A persistent
repair remains a failed result, and a non-closing repair stops immediately.

Native22 closes the first Session before the fault spec is created. Its live
public originals show Closed root, ABORTED aggregate and close progress, original
close identity, no recovery or pending work, released Writer and retired Profile
membership. The unchanged background census is UNVERIFIED after runtime
teardown. The attempt timed out because Gul required a new live census even
after independently confirmed terminal settlement. CO clarified the adopted
TASK-094 cleanup authority in the dossier and architecture. Terminal evaluation
now accepts that qualified post-close combination while preserving the raw
UNVERIFIED value; ACTIVE/unknown background and every other pending, scope,
recovery, Writer and terminal-identity guard remain blocking. Direct negative
cases and the wrapped actor regression cover this distinction. Native22 remains
failed, with its physical cleanup and unrelated platform additions retained as
separate observations. Fresh native qualification remained due at that checkpoint.

Native23 completed the composed Gate B campaign on 2026-11-09 with the fixed
TASK-094 H3, pinned actual Codex and scripted loopback Responses/MCP. The first
uninjected Session closed before the replay fault was armed. The second Session
proved actual H3 complete original-key absence and fence, explicit immutable
Submit replay, duplicate accepted identity, restart with retained draft and
provider event reconnect. Both Sessions reached authoritative local Closed;
three isolated WRITE files each contained exactly one `write-once`. Protected
canary checks passed. Driver and campaign exited 0 with no protocol or cleanup
errors and no remaining owned process. The idle Primary fixture server required
the separately planned identity-checked SIGTERM, followed by five PID/group
absence samples; this is not ordinary Profile-stop qualification. Unattributed
platform temporary additions were reported and left untouched.

The native result applies to the macOS `native_gate_b` test image and its exact
approved inputs. Normal and release builds keep the fault inert. It proves
neither loss of an accepted acknowledgement nor a native retryable provider
refusal, real-account behavior, device qualification or whole-Epic completion.
Native14..22 remain failed historical evidence. Current serial verification,
affected independent result judgments and technical review remain due before
T3 acceptance and its separately authorized commit. Both Closes temporarily
reported external repair while still Closing, then cleared without a repair
mutation. The first Close returned UNKNOWN at its canonical ten-second RPC
budget; the second returned PENDING. Each Close had one transient
FAILED_PRECONDITION operator read, re-observed within the original bound.
The UI's temporary external-repair presentation remains an observed limitation.

The later technical correction retains permanent lifecycle rejection across
browser reload, another client and core reopen. Migration 17 adds one non-secret
authority-digest sidecar without changing migrations 1..16 or assigning authority
to legacy rows. New-key admission checks that digest inside the serialized writer
transaction. Capture-only aggregate revisions do not clear the block; genuine
Run, writer, Interaction or close-action progress permits fresh evaluation.
Original-key duplicates retain the original rejection. Independent Interaction
responses remain governed by their own checked permission. Focused core/storage/
gateway/fixture races and the v16 preservation drill pass. The browser rejection
copy no longer gives conflicting refresh advice or repeats the repair message.
Offline cleanup and native/release replay variant tests now belong to test-unit.
Current browser/native requalification and the final required gate remain due.

The C14 core/API race checks, component regressions, generated API/frontend
checks and focused Chromium v2 acceptance pass. The required serial
`make test` passes with exit 0 and degraded extraction on the reviewed C14 base.
The final three-file Interrupt correction retains the prior refresh disposition
with a safe generic code; its actual Interrupt/duplicate and API race regressions
also pass. All files outside that bounded delta retain the checked base bytes.
The unchanged load campaign is reused; no new native pass is claimed.

The image-lifetime correction passed its focused race regressions and the
required serial `make test` gate, both with exit 0. The focused extractor returned
`no_match`; full-gate extraction was degraded. The opt-in published-artifact
qualification was not selected, and native Gate B remains blocked. Unchanged
browser/load evidence is reused. The owned
older settled runtime roots were removed, and older execution images were
compressed and verified against their original digests. Current failed-case roots
and their evidence remain preserved. Shared platform temporary entries
and borrowed producer inputs were left untouched. No native pass, Task acceptance,
installation, publication or H4 delivery is recorded here.

The first independent change review requested harness corrections. The corrected
source measures approval clicks/round trips and explicit next-send behavior,
checks waiting peers against their current stream baseline, and rejects replayed
or unrelated reconnect events. Offline regressions also cover copied gateway
process detection, approval-environment filtering, and NUL-delimited native HOME
capture. Actual native observations and result assessments remain pending.

`make test-ui` is separate from the existing default serial facade.
`make test-live` defaults to read-only preflight and remains outside both.
The native harness guide owns its inputs, effect packet and cleanup contract.

## E16-T2 source/fixture completion, 2026-11-08

T2 plan readiness was established in the Task and Epic scopes after the first
independent corrections. The original negatives remain retained. CO resumed
source ownership after settling the prior Writer and its native commands.
The Coordinator accepted the corrected source/fixture result under Master's
member delegation. This completion commit records T2; T3 is next. E16 remains
In Progress.

The candidate connects the checked public-v2 operator methods, typed full cards,
memory-only answers, original-key lookup, tokenless Stop/Close and named recovery
through the existing authenticated host and shared UI. Migration 16 is additive.
No migration 1..15 SQL is rewritten. Close progress tracks phase/counters/action,
separately from observation revision and heartbeat, and keeps closing eligibility
blocked even before attention becomes necessary.

The changed core/transport/storage/API race campaign passed. Focused answer loss,
restart, duplicate admission and backup canaries passed. Actual v12/v13/v15
schema upgrade, Gul-only restore, immutable table/digest comparisons and
VACUUM INTO backup/restore preservation passed. The offline shared-UI campaign
passed at 390x844 and 1440x900. Its initial failures remain retained: one
five-second polling assertion raced the cadence, and the fixture returned shared
mutable protobuf objects instead of independent wire snapshots. The fixture
now clones each response; the product assertion was preserved.

The browser read/write regressions and the added boundary/concurrency/progress
cases passed. The first full serial facade failed in a historical pending-record
capacity fixture after admission began refusing a second unknown recovery of
the same kind. Its capacity assertion is unchanged; setup now inserts historical
rows directly. The focused correction passed, including a valid empty JSON
scope that must still block new Submit. Task-owned cleanup and the English prose
pass are complete. The first corrected full serial facade passed with degraded
log extraction. The first TE/EE result assessments required changes to request
identity and history/control budget isolation, plus missing outcome and local-cap
verification. Original findings and both TO reports remain retained; unsupported
TO metadata and invented source identifiers are excluded from verified evidence.

The correction keeps original tokenless identities while allowing a distinct
Stop for a fresh Turn and a new intent after a definitive refusal. Operator
reads and Close persistence no longer download history or artifacts. Fresh
closing/recovery guards cover the answer endpoint and explicit original-key
reentry. Receipt subjects must match the captured Turn. New checks exercise
all UI outcomes, both local byte caps with larger provider advertisements,
independent deadline-exhausting history and repeated same-kind operator intents.
A first correction run failed on incomplete receipt/Run-stamp fixtures; the
fixtures now carry their actual required Turn/head fields. The corrected focused
race run, expanded two-viewport operator browser campaign and corrected full
serial facade passed. Whole-gate extraction remains degraded. Subsequent
record-only documentation edits use SOT/integration checks; product inputs and
coverage remain unchanged. Original failures remain retained. Independent correction confirmation and exact result
composition precede acceptance. CO retains exact
member acceptance and commit discretion. Whole-Epic acceptance, live H3/provider,
native harness, accounts, devices, deployment, final soak and H4 remain separate.

A later CO source observation and same-TE confirmation found T2-R7: accepted
original-key receipts were labelled as another screen's resolution, including
nonterminal outcomes. Both the preceding C2b pass and the subsequent rework
remain retained. Its initial correction incorrectly held acceptance uncertainty
until the receipt outcome became terminal. Exact fixed-H3 source inspection
showed that this outcome stays unknown until the enclosing Turn ends. A failing
same-Turn regression and independent TE/EE judgments rejected that correction.
The current correction confirms answer acceptance from matching original receipt
subjects, shows neutral acknowledgement, and permits later Interactions after
fresh authority checks. It stores no response decision and never replays known
acceptance. Defensive failed/expired/cancelled outcomes remain distinct.
A separate TE finding identified input validation that left the UI permanently
uncertain without an attempt. Only explicitly marked pre-dispatch answer
validation now permits correction; storage errors cannot use that classification.
Backend/API and shared-UI regressions cover both boundaries. TE, two distinct
non-author TOs and the scoped EE confirmed the corrected contribution. A later
P3 UI observation found that a cached pending card stayed actionable until its
accepted receipt was refreshed. The client now acknowledges and disables that
card immediately; definitive refusals remain editable and other Interactions
stay available. A held-refetch browser regression and component/reproducer
checks pass. All four original producers confirmed preserved applicability.

The final full serial facade and two-viewport operator campaign pass. Full-gate
log extraction remains degraded, separately from command exit 0. Unchanged
read/write browser coverage is reused only for its operator-empty fixture.
Original H3-boundary, UI, fixture and interrupted-run negatives remain retained.
Unsupported TO metadata, counts and stale anchors were explicitly withdrawn;
the original producer confirmed its valid canonical coverage and current source
delta. The Coordinator resolved the remaining procedural records and exact
composition with no mandatory gap. Task-owned cleanup and the English prose
pass are complete. Release notes are not enrolled. No native H3 execution,
installed-host, account, device, deployment, final soak or whole-Epic acceptance
is implied.

## E16-T1 completion, 2026-11-08

The Coordinator accepted the exact T1 source and fixture result under Master's
Epic delegation. Create/recover/submit, revision/CAS drafts, immutable replay,
conditional cleanup and shared attachment ownership are implemented. The v2
transport, minimum Reader and unchanged host provisioning inputs are connected
through the production composition; checked outputs are regenerated.

Original plan and first-result rework assessments remain retained. The affected
TE, two independent non-author TOs and scoped EE confirmations support the
corrected product. The Coordinator verified the remaining panel, classification
and review-route records. Both independent plan bases and the result composition
have zero unresolved due obligations. Whole-Epic acceptance remains pending.

The final full serial `make test` and both offline browser campaigns passed.
Gaori log extraction was degraded for the full gate; command exit 0 is recorded
separately. Earlier compile, fixture and browser failures are retained. The last
browser failure exposed missing post-review feedback; the product was corrected
without weakening the assertion. Completion-only document edits receive separate
SOT/integration checks, with unchanged product evidence reused.

The legacy-review correction preserves the original identity and unknown
provider outcome, sends nothing on acknowledgement and admits only a separate
explicit new task. Modern unknown work still requires authoritative resolution.
The verified READ-policy label is distinct from write authority. Optional older
inline-original scan optimization remains E16-FB-001 in the canonical feedback
owner. T2 retains interactions/interrupt/close, and T3 retains actual-Gul native
smoke. Live H3/provider, account/device, deployment, final soak and Phase 4/H4
qualification remain with their later owners.

## E16-T1 implementation checkpoint, 2026-11-07

This dated checkpoint is historical; completion is recorded above.

The backend and browser candidate implements create/recover/submit, saved-draft
CAS, conditional cleanup and original-key lookup/replay. Pending requests become
unknown after restart; no startup recovery sends automatically. Dedicated
writable/read-only provisioning uses unchanged host snapshots. Independent
creations in one workspace keep separate identities; an unresolved creation
does not impose a Gul-wide workspace lock.

Focused engine/API race checks passed after the compile and fixture failures
were repaired; the original failed results remain retained. Additional checks
cover actual restart and attachment bytes,
revision exhaustion before RPC, missing initial-draft preservation, unchanged
provisioning responses, opaque v2 tokens, latest-first paint and independent
forward progress, complete artifact reads, and actual v12/v13 backup/restore
fixtures. Frontend type/unit and offline browser checks passed for the new
surfaces; existing read/scroll/Markdown checks passed too. The commands and
coverage are listed in [TESTING.md](../TESTING.md#e16-t1-candidate-checks).
These results do not replace the final serial gates or independent result panel.

The original plan's negative assessments remain retained. The source inventory
and Task scope map were first declared during implementation, not retroactively
registered. Current source-qualified judgments supplied the previously missing
coverage. TE's additional P2 verification-naming finding was addressed in the
bounded plan clarification; its required behavior checks remain due at result
assessment. No scoped plan pass establishes product acceptance.

The first elevated TE/two-independent-TO result panel, EE contribution and
Coordinator product review required correction. The candidate now guards
provider retry permission, preserves initial admission metadata during replay,
validates accepted creation identities, binds accepted Runs when initial input
is unavailable, preserves safe writer-holder information, and separates verified
policy from active writer authority. Inline originals follow checked provider
page tokens; no cursor arithmetic constructs a request. Browser recovery retains
the original creation intent and releases a settled submit intent explicitly.
Focused race checks cover failure classification, lookup/refusal branches,
retry exhaustion, the send-eligibility matrix, metadata/log canaries, late runtime
cleanup, actual v2 Unix-socket transport and the production workspace factory.
The expanded offline browser campaign passed after a harness button label was
corrected. Original negative assessments and failed checks remain retained.

Changed API/frontend outputs were regenerated, and the corrected full serial
`make test` passed with exit 0. Gaori log extraction was degraded; the command
result remains authoritative. Existing read-browser checks also passed. The
subsequent In Review lifecycle/evidence prose delta receives separate SOT checks;
product inputs were unchanged for that composition. The C2 affected assessment
then found that the legacy-manual fence correction removed permitted review and
permanently blocked new work. The bounded correction restores explicit local
review without provider calls or acceptance claims, retains the original row/key,
and requires a separate explicit Submit for new work. It also distinguishes an
active writer under a verified read-only policy. Focused backend tests pass; the
expanded browser test first exposed missing post-review feedback, which was
corrected. Final affected checks, independent confirmation and Coordinator
product acceptance remain due before T1 completion. The older-inline-original
scan optimization is retained as E16-FB-001 in the canonical feedback owner. T2 retains interactions/interrupt/close; T3 retains actual-Gul
native smoke. Full provider-pair, device, account, soak and Phase 4/H4 evidence
remain with their original later owners. The current work has started no real
provider/account/device or deployment operation.

## E17-T1 corrected H1 adoption, 2026-10-17

Master authorized the bounded correction against source
`0927cbf87b0a3ba37c8509016c99f14c3f9f3c29` with three-reviewer Independent
Review and no Podway. After the required checks and three clean independent
reviews, Master accepted the tests, documentation and implementation and
authorized the E17/E17-T1 completion commit and Sorage delivery. The roadmap
marks E17 and E17-T1 Completed; E15 remains Completed and E16 remains Planned.
The [delta handoff](handoffs/E17-H2.md) is for Dolgorae TASK-092 and must be
paired with the native export from the actual accepted Gul commit.

The mirror/pin now selects raw lock SHA-256
`5900393481ed200c6ef4eadab96b034d679f3e4cc6b0d42b764c4211c94a862a`.
The original 154-artifact inventory becomes 271 entries: 117 added, 17 changed,
none removed and 137 unchanged. Frozen v1, external pins and native feasibility
inputs are unchanged. The public wire, descriptor, keyed set, digest vectors and
local wire/client outputs retain their identities. Generated changes are limited
to H1 source-policy metadata and the combined lock. Dependency-lock SHA-256 is
`223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a`;
combined generated-lock SHA-256 is
`bcba384b932488c4bac6b59ba090d06d2606b319c42b15596956bc7b036cb625`.

Preparation installs the selected validator requirements in an ignored isolated
environment. Contract-check verifies those versions and executes 112 fixed
release schema cases with local-only resource resolution. Five Gul integration
tests exercise valid selected inputs and refusal of rebound missing cases,
invalid positives, accepted negatives and unbound bytes. Four exporter tests
cover corrected/historical committed selection, mutable-worktree independence
and changed native-target refusal. These checks passed before the full gate.
The focused nine-package foundation race check and serial make test passed.
The contract gate passed after synchronizing the combined generated-lock hash
in its four canonical owners. Gaori's full-gate extraction was degraded, while
the child command exited 0. Master confirms Dolgorae's make test success; Gul's
own verification remains separate. Dynamic release settlement, actual hosts/accounts/devices and H3 are
outside this contract-only correction.

## H1 release-proof correction planning, 2026-10-16

Master approved a documentation amendment following Dolgorae's coordination
notice. Current H1 requires a keyed operation receipt for released disposition,
while both successor release methods are S operations without a key. The
approved direction uses Dolgorae's settled member-release proof and preserves
existing K receipts and public-v2/Gul RPC and UI shapes.

The plan now waits for corrected H1, then schedules Gul package selection,
affected contract/foundation checks and delta H2. Dolgorae independently accepts
the Gate A delta before resuming EPIC-020 and completing H3; Gul then develops
E16 against the delivered provider. The dossier lists mirror/pin/validator,
generation and delta-export work for that later delivery. No corrected package
identity is available at this checkpoint.

Master approved three review follow-ups to the plan: register the later Gul
correction work unit and execution envelope before repinning; add an executable,
contract-only Python JSON Schema fixture check with locked dependencies to the
future adoption pipeline; and compare original/corrected package and generated
inventories, including the hard-coded descriptor admission identity, before
accepting the correction. The dossier specifies positive/refusal cases and delta
H2 evidence. Product/runtime proof readers and dynamic settled-release validation
remain outside the Gul contract check. No validator or dependency is installed
or implemented by this documentation update.

Dolgorae's Gate A authority at source `923142a2799989e7dafb409d79d6c6e94ba18912`
accepts Gul foundation `33a0910` and closeout `ce50468`. Gul's current H2 selects
later foundation `a0a6ac5`; its acceptance must be recorded explicitly and
accounted for by the correction delta. The H2 document retains the exact
identities. Existing H1/H2 and promoted evidence keep their original scope.

This amendment changes documents only. The current pin and code are unchanged,
E15 remains Completed, E16 remains Planned and no Task is active. It performs
no broker, provider runtime, installation, commit or publication operation.

Verification for the three planning follow-ups: `bash scripts/check-sot.sh`
passes with zero active Tasks and 101 permanent Task IDs;
`node scripts/test-sot.mjs` passes Git-baseline, first-adoption, source-export and
53 negative fixtures. `git diff --check` and the existing H1 integrity check
(`bun contract/scripts/h1.mjs`, 154 H1 and 23 frozen-v1 artifacts) pass. Code,
contract inputs/generated outputs and the identity registry are unchanged.
Product/runtime checks were not run for this documentation-only change; the
new JSON fixture runner and corrected-package qualification remain future work.

## E15 registration and development handoff, 2026-10-09

Master approved registering the rebuild as E15 with twenty sequential Tasks
and integrating the former E9 qualification scope. The roadmap and permanent
registry now contain E15-T1..T20, all Post-release Planned, with Active Task
None and Next E15-T1. E9 and E9-T1/T2/T3 are Retired without completion; their IDs and
original scope remain recorded. Required qualification owners moved to
E15-T18/T19/T20. Earlier dated entries retain their historical ownership.

ADR-0055 and Required Specifications Section 1.1 accept the design and scoped
amendments in [GUL-REBUILD.md](todo/GUL-REBUILD.md); its Section 6.1 maps Tasks
to the M checklist and S scenarios. M0.1 is registration work only. No rebuild
engine, UI, migration, backup or runtime isolation guard has been implemented.
Legacy evidence retains its accepted scope.

E15-T1 starts with legacy preservation, the backup script and a scratch restore
drill (M0.2..M0.4). Its external preconditions are:

- Observe the current live bundle path, launch flags and data identity before
  preservation; do not infer them from previous inspection.
- Obtain the dossier's approval at the time of tags, commits, installation,
  live data access/backup, real-gateway use or process control. Draft scripts
  and isolated fixtures may proceed within an authorized Task beforehand.
- Use explicit isolated data directory and port until T2 installs its guard.
  Restore only Gul-owned data for rollback; never rewind provider state.
- Admit the applicable repository-local Aquarium/Podway workflow and verify
  its tool/service readiness when execution is requested. Registration does
  not start a managed session or establish runtime readiness.

Section 3.3 item 1 remains pending for T8, and item 2 for T14. T17 prepares the
new document/test system while current lifecycle authorities and Procedures
remain through final audit, Master acceptance and closeout. The final authority
transition must retain evidence, feedback and the completed Task dispositions.
Commit, installation, live use and release are separate from this registration.

Registration verification: `bash scripts/check-sot.sh` passes with 55 required
Tasks, one Deferred Task, no active Task, 195 active requirements, 55 ADRs and
84 permanent Task IDs. `node scripts/test-sot.mjs` passes Git-baseline,
first-adoption and source-export fixtures plus 48 negative cases, including
incorrect E15/legacy dossier, retired qualification owner and retired dependency
rejection. These checks establish planning structure only. Product/runtime/device
checks are reserved for the owning E15 Tasks; no live readiness is claimed.

## 1.1 Approved consumer rebaseline, 2026-09-20

This amendment adopts ADR-0050/0051 and producer-owned `dolgorae.gul-consumer/v1`
requirements. It does not regenerate artifacts, implement a component, complete
E12, or establish live compatibility. The revised roadmap separates pre-release
fake-based work from post-release adapter/integration work. No Task is active.

| New boundary | Current authority or remaining owner |
| --- | --- |
| Immutable producer lock | **Available:** Dolgorae TASK-053 completed at `21aefe5b2a8dc6fb18a58338090348b23d2f0a4a` with 27 required methods, complete timeline, two additive aggregate reads, exact hashes and bounded fixtures |
| New Gul consumer pin | **Accepted by E12-T1:** immutable TASK-053 inputs and regenerated consumer outputs |
| Consumer-realistic fakes | E13-T1, replacing retired E12-T2: independently tested history/session/result/admission/failure scenarios |
| Pre-release readiness | E14-T1, replacing retired E12-T3: assembled authenticated core/browser with fakes and explicit remaining live edges |
| Released-provider integration | E2/E9: exact released v0.1.3 artifact, actual UDS/carriers/RPC and browser evidence |
| Future FSM display | Deferred-Podway: inspect the source contract before implementation IDs; read-only end to end |

Provider status at this planning snapshot: TASK-025 is Completed at `57e6be8`,
and TASK-053 is Completed at immutable commit
`21aefe5b2a8dc6fb18a58338090348b23d2f0a4a`. The contract-ready gate is therefore
satisfied. The remaining producer order is 047, 048, 049, 050, 051, 054, 055,
052, 056, 026. TASK-054 owns complete timeline, TASK-055 owns aggregate/result
reads, TASK-052 owns whole-session close, TASK-056 owns old-client compatibility,
and TASK-026 owns final acceptance. This proves the checked producer contract,
not Gul adoption, runtime implementation, or released-provider compatibility.

The product uses drafts and explicit send after an active Turn, with no queue,
steering, auto-send or auto-interrupt; approval answers remain available. Session
close covers the whole owned aggregate through the root and Broker. Gul neither
controls children nor infers closed success while effects remain unknown.
Accepted original prompts and safe results remain readable after closure.

The older assumption/risk/evidence tables below describe their original E0
baseline unless retained by ADR-0050. Old Gate A/B hashes, the 34-method inventory,
mandatory first-release continuation, and the child-navigation prohibition are
not new consumer authority. E0 remains completed history; E12 owns the new pin.
Retained security, replay, convergence, FileService and transport principles
remain applicable. A plan or fake never advertises actual runtime support.

## 1.2 Review refinements, 2026-09-21

The producer TASK-053 lock is available at immutable commit
`21aefe5b2a8dc6fb18a58338090348b23d2f0a4a`; E12-T1 subsequently accepted its
Gul consumer pin. This revision declares browser
ListPromptHistory/GetPromptHistoryItem/GetExecutionState/ListSpecialistResults
contracts, bounded Gul tokens and references, and CloseOutcome distinctions.
Provider cursors and close operation IDs remain backend correlations.
E1-T3 owns browser contract fixtures, E3-T3 passive execution-state reads, E4-T5
history/result reads, E4-T3 the shared evaluator and E5-T1 the complete close
coordinator. Real evidence remains in E2/E9; no earlier Task provides a temporary
unsafe close route. REQ-RUNTIME-022 retains its historical typed-state scope;
REQ-CONSUMER-001/E12-T1 alone own the new pin.

The documentation checker must match the Active Task header to active rows and
preserve permanent retired/reserved IDs through the canonical registry and
historical baseline, without a fixed total count. Negative tests cover pointer
mismatch and identity loss alongside existing DAG/phase/owner/link checks.
These checks prove document structure, not runtime or generated-contract readiness.
The host currently has Buf 1.69.0, which satisfies the current
`>=1.66.1` minimum and reproduces the checked descriptor. Buf is resolved
from the system `PATH` for lint, descriptor construction, and additive checks;
different descriptor bytes fail closed. Language-client tools remain exactly pinned. No tool installation
is implied, and tool availability is not wire or semantic acceptance.

Architecture Section 6.4 now carries one checked E12 operation map. Contract
generation rejects RPCs absent from the descriptor and derives the required and
unavailable sets from the pinned consumer profile rather than treating descriptor
presence as runtime support.

## 1.3 Whole-Epic execution reorganization, 2026-09-21

ADR-0052 responds to Master's request to drive development through one complete
Aquarium `epic-handler` invocation at a time. The earlier Task DAG was valid,
but E12's pin preceded E1 while its fake and final-readiness Tasks required E1
and later feature Epics. That prevented whole-Epic execution. E8 also appeared
in separate early and late passes.

The roadmap now groups each required Epic's Tasks contiguously and displays the
Epics in execution order. E12 retains only contract pinning. E13-T1 replaces
unstarted E12-T2 for stateful provider scenarios; E14-T1 replaces E12-T3 for
assembled pre-release acceptance. Both old IDs remain Retired with unchanged
registry entries. E8 delivers authentication and packaging together after UI.
No existing E0 completion or product feature is changed. The contract-ready gate
is recorded as satisfied by TASK-053; the released-provider gate remains pending.
No Task is activated and no provider checkout is modified.

Completion boundaries now distinguish E1's isolated foundation tests, E13's
provider scenario tests, each feature Epic's behavior, E8 authentication and
packaging, and E14 assembly. Required Specifications move full authenticated
host/bundle/API acceptance to E14, shell attachment and PWA qualification to E8,
actual headless provider assembly to E2, and browser mutation retry behavior to
E5. REQ-CONSUMER-004 names assembled fake-application acceptance separately from
the provider fake harness. Early production access remains denied, rather than
using a temporary authentication bypass to finish an Epic.

## 1.4 E12-T1 contract pin completion, 2026-09-22

E12-T1 imports immutable TASK-053 commit
`21aefe5b2a8dc6fb18a58338090348b23d2f0a4a` and records dependency-lock SHA-256
`8f52ae66e126f37013d7842b2113fc509d21af4e4fc465cecdbeef7e21619f01` plus
generated-lock SHA-256
`6284064e720e2220d6960c42faef6a4c13292ce1327f44e00388dc52b2e17d4a`.
The pre-release Go 1.27.1 toolchain rebaseline retained this historical completion digest;
its generated-lock SHA-256 was
`96da1b0a5caeffac1bc9d387c4c4e4ee4159daf47e3877ed748d291be9bb5bc0`
after regenerating the Go header with host protoc 36.2.
The generator reproduces the 8-service, 36-method descriptor with Buf 1.69,
checks additive compatibility against the pre-TASK-053 descriptor, and emits
typed Go/TypeScript clients, an all-method transport fake, 31 semantic operations,
and explicit 27-required/9-unavailable policy maps. Validation covers global
Profile requests without `WorkspaceRef`, the fixed carrier root, no Operator or
production CLI fallback, CloseRun operation correlation and forbidden retry,
field sourceability, producer-lock correlation, and exact generated hashes.
This promotes REQ-CONSUMER-001 as contract/tooling Current State only. No Gul
product runtime, stateful scenario fake, released executable, or live provider
compatibility is claimed.

The current E4 scope excludes Deferred E4-T4. Required release completion also
excludes Retired IDs, and the old generic successor E2E wording now names the
first-release unsupported-continuation check instead. Each consumer Epic has a
separate link to the shared dossier so its closeout cannot delete another Epic's
remaining acceptance context. The final consumer owns dossier deletion.

Verification for E12-T1 includes contract regeneration and drift comparison,
Go and TypeScript compilation, all-method fake transport tests, descriptor
breaking fixtures, contract/schema/policy validation, SOT checks and their
negative fixtures, toolchain fixtures, whitespace checks, and the serial
`make test` facade. These checks certify the generated contract boundary only.
Product implementation and live integration remain absent. TASK-053 completion
is immutable producer evidence, not an inference from Gul's local tests.

## 1.5 E12 Epic closeout, 2026-09-22

E12 is Completed. Its sole first-release member, E12-T1, pins immutable TASK-053
commit `21aefe5b2a8dc6fb18a58338090348b23d2f0a4a` and reproduces the checked
descriptor, generated clients, 36-RPC inventory, 27-required/9-unavailable
consumer partition, operation and field-source maps, policy registries, and
contract fixtures. Retired E12-T2/T3 remain historical identities and are not
unfinished members.

The completion audit corrected the E0-T8 Bun floor in commit `bcfb543` to the
verified system minimum `>=1.4.2`. On that committed candidate, `make test-e2e`
and `make test` passed with frozen dependency materialization, contract
generation and drift checks, Go and TypeScript checks, SOT validation, breaking
fixtures, and toolchain boundary fixtures. A fresh six-role whole-Epic review
completed with full coverage, passing CI, and no Low-or-higher findings. No
completion criterion remains unmet or unverified.

This closeout establishes only the immutable consumer contract and checked
contract tooling. It does not claim a Gul product runtime, released-provider
compatibility, live credentials, or actual-provider acceptance. E1-T1 is the
next eligible Task but is not activated by this record. The shared consumer
rebaseline dossier remains because later Epics still reference it.

## 1.6 E1-T1 core foundation, 2026-09-23

E1-T1 adds the root Go product module and a delivery-independent core under
`internal/app`. The core owns a small lifecycle state machine and explicit
lifecycle, provider-readiness, persistence-readiness and authorization ports.
Missing dependencies receive fail-closed defaults: headless bootstrap performs
no external provider startup, product access is denied, and provider or storage
availability is never inferred.

Tests inject task-local ports to verify startup/shutdown, authorization-before-
availability ordering, typed unavailable results, failed startup, and rejection
before startup. This is foundation evidence only. It does not claim a listener,
Wails host, browser API, database repository, typed provider capability adapter,
production authentication, or real-provider behavior.

When a lifecycle port reports a successful start, a later caller-context
cancellation does not discard ownership of the running lifecycle; a subsequent
stop still cleans it up.

Epic validation added a repeated race-enabled fixture for a stop deadline while
product access is in flight. It verifies that failed drain restores the running
state, releases transition waiters, and permits a later clean stop.

## 1.7 E1-T2 shared frontend bundle, 2026-09-23

E1-T2 adds one root Bun package with exact React `19.2.7`, React DOM `19.2.7`,
React/React DOM types `19.3.0`, Bun types `1.4.2`, and TypeScript `7.0.2` pins. A Bun build produces one checked React bundle under
`internal/delivery/web/dist`; its manifest records the exact file sizes and
SHA-256 digests. The drift check rebuilds into a temporary directory and
compares the sorted output inventory and bytes. Generation builds into staging
and preserves the prior checked bundle if compilation fails.

`internal/delivery/web` embeds that bundle once; the Wails shell and browser
delivery both use its static handler. Tests compare the
bytes returned through both paths and verify SPA fallback, missing-asset 404s,
non-read method rejection, response headers, manifest and embedded-tree integrity,
exact package pins, type safety, and fail-closed delivered content. Browser source
typechecking excludes Bun globals. This task does not add a Wails host, listener,
ConnectRPC browser API, authentication bypass, product feature flow, or live
runtime assembly.
Epic validation added a double-rename failure fixture: if replacement and
restoration both fail, the error retains both causes and names the preserved
previous bundle. It also removed the unused `ShellAssets` export; tests compare
the embedded assets directly with bytes delivered through the shared handler.

## 1.8 E1-T3 typed browser and provider contracts, 2026-09-23

E1-T3 declares Gul-owned DirectSession history, original-item, execution-state,
specialist-result, and close-outcome messages plus bounded ArtifactPresentation
references in `api/proto`. The pinned Go and TypeScript generators produce
checked clients; `make api-check` compares regenerated inventory and bytes.
These declarations are not registered routes. E3-T3, E4-T5, and E5-T1 retain
their respective read and closure implementation responsibilities.

The consumer-side `contract/port` interface lists exactly the 27 required
public RPC methods without optional-method or generic-action exposure. Its
generated accepted-error catalog is derived from the pinned Dolgorae error
policy, and typed status/detail translation blocks unknown codes, malformed
details, unknown actions, and first-release WriteContinuation. Accepted
runtime and socket path errors use `RUNTIME_PATH_UNAVAILABLE` with
their typed actions; `UNSUPPORTED_PATH_ENCODING` is reserved for Gul's own
path-encoding validation. Gul page tokens
are random server-side handles binding account, session, query, projection and
captured snapshot while keeping provider cursor/head private. The store caps
live handles and expires unused mappings. The root module imports the checked
local contract module through a single exact replacement, and generated Gul
enums receive typed provider dispositions at the domain boundary. Shared
`api/proto/bounds.json` generates Go and TypeScript limits for pages, inline
originals, chunks, and close metadata. Contract fixtures
cover duplicate same-text history, exact Unicode originals, empty continuation,
page bounds, result/state classifications, source unavailability, close
classifications and errors.
This is schema/port evidence only; no provider adapter, authentication, live
history reads, close coordinator, or actual-provider acceptance is claimed.

E1-T3 completed with a committed six-role review covering the staged contract
and port implementation. All ten reported Low findings were resolved in a
bounded post-review correction and verified with focused fixtures, generated
drift checks, typechecking, and the full `make test` gate. The review predates
those corrections; they are not represented as provider-reviewed bytes. No
Medium-or-higher finding, deferred finding, enabled route, or live-provider
claim remains in this task scope.
Epic validation added an invalid-scope issue fixture covering empty account,
session, and snapshot IDs plus unsupported query and projection versions.

## 1.9 E1-T4 Gul-owned SQLite foundation, completed

The pinned `modernc.org/sqlite` `1.57.0` driver now backs an isolated storage
package requiring an owner-only directory and database file, with one writer,
up to four read-only connections, connection-local
foreign keys, `synchronous=FULL`, a five-second busy timeout, and WAL. Its first
transactional migration creates Gul-owned auth, presentation, cache, checkpoint,
delivery, and non-secret attempt records and rejects schema drift. Auth sessions
store only bearer-token digests; Controller bindings retain logical credential
keys, never carrier paths or capability bytes. A path helper checks ownership,
type, mode, and symlinks for each key component; the future provider adapter
must invoke it immediately before each authorized RPC. Caches become stale on restart.
The cache stores separate complete Run, Writer, and Interaction stamps; observation
checkpoints distinguish validated and projection-committed provider cursors. Attempt
records retain replay availability and role-tagged logical Controller references,
while canonical replay material remains outside SQLite.
Delivery sequence allocation uses `UPDATE ... RETURNING` in the same immediate
transaction as its journal insert. Backup checkpoints WAL and publishes an
owner-only `VACUUM INTO` image. Focused fixtures exercise these boundaries;
the package is not yet wired into production startup.
Epic validation added a held-WAL-reader fixture showing that a busy checkpoint
publishes no backup and succeeds after the reader releases its snapshot.

## 1.10 E1-T5 Wails shell foundation, completed

`internal/desktop` owns a small Wails v3 host and an injected lifecycle boundary
around the shared `internal/app` core. The desktop window uses the same checked
bundle handler as browser delivery and registers no separate Wails product
service. Isolated tests exercise start/stop ordering, failure cleanup, and
byte-identical shell assets, canceled-caller cleanup, concurrent shutdown, and
the macOS last-window termination setting. Window shutdown gives the shared
core a five-second stop budget independent of the window caller's context.
The Wails Go module is pinned
independently of the host CLI minimum. The serial `make test` facade, focused
desktop race test, SOT and boundary negative fixtures, and full native review
passed after correction; the final review-predating Low-only test delta passed
the serial facade again. The local SDK emitted a deployment-target linker
warning, so minimum-macOS live WebView behavior is not qualified here.
Authenticated singleton and verified attach remain E8-T3 work; no
provider-ready desktop behavior is claimed.

## 1.11 E1 epic closeout, 2026-09-23

E1-T1 through E1-T5 meet the roadmap's foundation completion criteria. The
core, checked bundle, typed contracts, isolated SQLite repositories, and Wails
shell passed the serial `make test` gate with Go race detection. All six review
roles covered the epic. The current Low findings were corrected and checked
locally; no current Medium-or-higher, completion, or unresolved Low gap remains.
E1 closes only the foundation. Later tasks still own live provider integration,
authenticated attach, enabled browser routes, and production storage wiring.
The shared consumer dossier remains for E13 and the other open epics.

## 1.12 E13-T1 stateful scenario provider, 2026-09-25

`contract/scenario` implements the pinned 27-method `port.PublicContractPort` as
a deterministic test provider. Drivers control the clock and reset, register a
Controller, inject faults before or after acceptance, fail individual streams,
append typed events, publish results, and advance aggregate close through
unknown-outcome recovery. Run operations produce accepted-input and terminal
timeline items. Tests call every required method through the frozen port and
cover replay, distinct same-text submissions, captured-head pagination, original
Unicode content, pending interactions, wrong Controller, durable event variants,
cursor resume, stream isolation, and close recovery. Drivers can advertise known
later methods without creating first-release Gul actions. The provider contains
no Gul UI or coordinator behavior and has no production wiring.
REQ-CONSUMER-002 is accepted only for this independently tested fake boundary;
E14 owns assembled Gul acceptance and E2/E9 own released-provider evidence.

`GOTOOLCHAIN=local go test -race ./scenario` passed in `contract/`; the serial
`make test` gate passed with SOT negative fixtures and contract drift checks.

Whole-Epic validation reopened E13-T1 to correct four fake-scoped findings:
stream-receive fault injection now has a one-shot assertion, malformed replay
bodies fail before identity hashing, limits above the pinned maximum return a
typed invalid request, and a plain Run is rejected as a non-session target.
The stable test-command guide and verified-behavior summary now name the
scenario suite. The correction does not change production wiring or the frozen
contract. E13-T1 returned to Completed after focused race and serial facade
verification; E13 closeout remains separate.

The next whole-Epic review found that `CloseRun` exposed its retained operation
ID pointer in a terminal replay response. `CloseRun` now copies that optional
value into its response and pending-error detail. The close test mutates both
returned values and confirms that the provider's retained ID does not change.

The third whole-Epic review found that colon-joined idempotency map keys could
alias distinct Controller/key or Interaction/key pairs. The scenario provider
now uses structured tuple keys, and tests prove both pairs create independent
operations while exact retries replay the corresponding result. The contract
module's `contract-check` and `test-unit` paths now run Go tests with the race
detector, including concurrent scenario streams. Four E13-T1 document headers
were brought current. These corrections remain fake-scoped; E13 closeout is
separate.

E4 prerequisite inspection reopened E13-T1 on 2026-09-27. Normal events now
capture their complete Run stamp after the event cursor and state revision
advance, so delayed reads and replay retain the original observation. Each
subscriber receives its requested supported projection; omitted settings use
`minimal` version 1 only as a documented fixture default. Acquire/release update
the workspace writer stamp from its state revision. Fresh Run, Interaction and
timeline snapshots read that same writer revision, including when another Run
changed the writer. Writer generation remains a separate field.
The initial correction left the workspace Writer stamp without Run components.
The ledger correction below supersedes that incomplete owner-scope assumption.
Regression tests cover all durable variants, delayed Interaction events,
projection selection and rejection, replay, returned-message isolation, repeated
writer acquisition/release, and reads across two Runs. The focused scenario race
suite and serial `make test` passed. Production wiring and the pinned contract
remain unchanged. E13-T1 returned to Completed after this verification.

A second E4 prerequisite check on 2026-09-27 found that the fixture's cursor
and revision meanings differed from SPEC-006 and the Projection revision
authority in the pinned producer revision. E13-T1 was reopened for this bounded
correction. Run snapshots now report the captured ledger head; events retain
their historical commit head. Event, accepted-Turn and timeline cursors share
canonical decimal Run-ledger sequences. Exclusive reads accept zero and
filtered gaps and reject malformed or beyond-head positions. Timeline pages
capture their own current head rather than implying one immutable multi-page
snapshot. Session-result token semantics remain separate and unchanged.
Interaction revisions record the ledger sequence of the view change, including
lifecycle transitions after the first Interaction. The fixture compares the
current lifecycle with the last committed lifecycle at each ledger update, so
pause, resume and Turn-driven transitions follow the same revision rule. Writer
reads use the current owner Run's stamp and policy, or the required ownerless
empty/zero Run stamp, unknown access, unverified policy and absent lane/assurance.
Heartbeat and stream-end metadata use the captured head without ledger writes.
Public-port tests cover these boundaries, historical replay, returned-message
isolation, newly appended timeline items, fresh owner reads and lifecycle
transitions before and after an Interaction exists. The earlier
ownerless-only Writer assertion and fixed-head timeline expectation were
replaced with the pinned semantics. The focused scenario race suite and serial
`make test` passed; E13-T1 returned to Completed. E4 implementation and production
wiring remain separate.

## 1.13 E13 epic closeout, 2026-09-25

E13-T1 meets the roadmap's independent provider-scenario acceptance over the
frozen 27-method port. The serial `make test` gate passed with race-enabled
contract tests, contract drift checks, and SOT fixtures. Six independent review
roles covered the Epic and confirmed the final correction set. The remaining
Reset replay assertion was added and checked locally after that review. No
current Medium-or-higher finding or unresolved Low disposition remains.
REQ-CONSUMER-002 is complete for the fake provider only; E14 owns assembled
application acceptance, and E2/E9 own released-provider evidence. The shared
consumer dossier remains for the other open Epics.

## 1.14 E3-T1 Workspace attachment, 2026-09-25

`internal/workspace` registers a selected host directory or an allowlist-relative
directory by invoking the pinned `InspectWorkspace` port with no expected ID.
The returned canonical root must identify the same open directory and remain
inside the configured allowlist when browsing supplied the selection. SQLite
migration 2 stores the canonical root, provider ID, and filesystem identity
beside the subject-scoped presentation in one transaction. Revalidation sends
the stored root and expected ID, refuses moved or replaced directories, and
preserves typed provisioning and Profile Server blockers. A new explicit
registration re-inspects and atomically replaces the stale attachment while
retaining its Gul presentation identity and metadata. The pinned contract
adapter is isolated in `internal/workspace/contractprovider`. Local Workspace
presentation updates require an existing attachment, so they cannot create an
unattached entry. The browser-facing Workspace handler exposes only Gul IDs and
display metadata behind the injected trusted principal and core access gate;
it is not mounted as a production route. Host allowlist and picker failures use
an operator-directed unavailable error, while invalid browser paths retain one
selection error. The macOS directory picker is an isolated host adapter;
dismissing it returns an empty success result, while request cancellation remains
a cancellation error. Neither path initializes
a provider workspace, provisions a Profile or Policy, or creates a Git worktree.

Focused Go tests cover the scenario provider, picker aliases, relative browsing,
outside and private path denial, duplicate attachment, typed blockers, provider
identity changes, missing roots, reattachment, and migration from the prior schema.
Registration and revalidation fixtures also verify that workspace contents,
Git metadata, and the surrounding directory remain unchanged. `make test` and the
generated API drift check passed. This is fake-scoped evidence for REQ-WS-001,
REQ-WS-006/007, and REQ-WS-009..012; E6 still owns FileService use of the
verified root, E3-T4 owns launch Policy selection, E8 owns authenticated route
assembly, and E2/E9 own released-provider compatibility.

## 1.15 E3-T2 local presentation, 2026-09-26

`internal/presentation` exposes local Workspace and Direct Session changes over
the subject-scoped SQLite repository. Migration 3 stores favorites separately
from the earlier tables, preserving migration digests. Attached Workspace
rename, favorite and hide actions do not change canonical roots or provider
IDs. Direct Session rename, favorite and archive actions leave provider state
untouched. Repeated Direct Session discovery preserves existing local metadata.
Navigation accepts only visible attached Workspaces and sessions in the selected
Workspace. Hiding a Workspace clears its selection; archiving a session clears
the selected session. The local core access gate checks authorization and
persistence without requiring provider readiness. The generated browser
declarations and unmounted handlers expose these operations with typed request
errors; no production route is enabled.

SQLite reopen, separate subject, invalid name, hidden navigation and offline
provider fixtures passed with `make test`. This promotes REQ-WS-003 and
REQ-DIRECT-007 for local presentation only. E3-T3 owns provider-backed session
discovery, E8 owns authenticated route assembly, and E2/E9 retain live-provider
acceptance.

## 1.16 E3-T3 passive session reads, 2026-09-26

`internal/session` binds a Gul Direct Session to one accepted provider Primary
Run only after Workspace revalidation, trusted Controller-carrier resolution,
GetRun validation and authorized GetOrchestratedSession validation. Migration 4
persists the subject-scoped one-to-one binding and a non-authoritative copy of
Run configuration. Duplicate bind preserves the Gul ID and local presentation;
it refreshes configuration from GetRun. There is no local draft before an
accepted provider session and no draft cleanup path. Removing a Workspace Entry
atomically removes its Gul presentation, navigation and bindings without a
provider call.

The read path coalesces concurrent requests for one session, bounds the
authoritative refresh, and returns explicit fresh, stale or unavailable state.
Aggregate status, policy, revision, counts and recovery come only from
GetOrchestratedSession. Optional Specialist status uses public parent links as
an observation, with no child Controller or action. Member observations and
stale snapshots are capped separately at 256. Gul-owned state versions
are opaque and separate from provider revisions. The browser contract exposes
local session IDs and typed state, not provider Run IDs, carrier paths or raw
close operation IDs. Provider-declared unavailable or recovery-required
aggregates yield stale state only when this process has a prior fresh read;
otherwise the state is unavailable. The handler remains unmounted; E5-T1 owns
closure.
The adapter classifies transport and deadline failures as unavailable and
rejects semantic provider errors as invalid projections.
Session reads with missing local identifiers return `INVALID_REQUEST` with
`FIX_REQUEST` through the browser error contract.

Scenario-backed tests cover three Primary Runs across two Workspaces, wrong
Controller and non-session rejection, provider configuration changes, restart
readback, observer-only Specialists, unavailable counts, local removal and
subject isolation. This promotes fake-scoped REQ-WS-004/008,
REQ-DIRECT-001/015/019 and REQ-SESSION-003. E2/E9 retain released-provider
qualification and E8 owns authenticated route assembly.

The E3 review correction starts the five-second refresh deadline before the
local binding read, so a blocked context-aware repository read cannot hold a
session's refresh flight indefinitely. Focused tests check the five-second
binding deadline and that a timed-out read releases the refresh flight. Browser
tests also pin the observed-member lifecycle
and brokered composition mappings. The architecture's schema inventory now
includes migration 4's `primary_session_bindings` table.

## 1.17 E3-T4 Profile and launch selection, 2026-09-26

`internal/launch` reads the user-global ListProfiles and GetProfile projections
through the pinned provider port. It checks an explicit Profile, model, effort,
lane and assurance against the current selected Profile. It checks the Policy
name against trusted local preprovisioning; Dolgorae confirms it at StartRun.
Compatible projections require a runtime version and known capability
fields; malformed and transport responses fail closed. The result is a
prospective Direct Interactive configuration with an explicit orchestration
intent. It does not create a provider Run or credential carrier.
Accepted semantic errors from GetProfile retain `FIX_REQUEST` or
`USE_SUPPORTED_PROFILE`. Other semantic errors require operator repair.

The unmounted RuntimeService handler and React selector expose the catalog and
configuration check without enabling a route. The selector displays Profile
compatibility, runtime version, models, lanes, maximum assurance and capability
summary. Shared read-only needs an explicit lane choice, visible permanent-use
warning and acknowledgement in both the UI and API. Scenario and browser tests
cover the catalog's compatibility and capability fields, typed Profile errors,
unsupported choices and consent, promoting fake-scoped
REQ-DIRECT-003/009. E2-T3 owns fresh launch revalidation and StartRun; E8 owns
authenticated route assembly, and E9 retains released-provider acceptance.

## 1.18 E3 epic closeout, 2026-09-26

E3-T1 through E3-T4 satisfy their local and fake-provider acceptance criteria.
Workspace attachment, local presentation, passive Primary session reads and
prospective global Profile selection are implemented. The final cross-task audit
checked requirement ownership, persistence, provider and browser boundaries,
subject isolation, refresh concurrency and documentation against the completed
tasks. The six-role review and its correction assessment are complete.

The unmounted feature handlers return `UNAUTHORIZED` with `ABORT` for
authentication and authorization rejections. They preserve the ConnectRPC
status and expose only local error messages. Handler tests verify the typed
detail for missing composition, missing principals, resolver failures and
access denial.

Review corrections bound the entire refresh, including its local binding read,
to five seconds, pinned browser lifecycle and composition mappings, and completed
the schema inventory. The final Low findings added timeout recovery coverage and
reconciled the Current State promotion summary. Those last test and documentation
changes postdate the review and passed local verification. No confirmed
Medium-or-higher finding, pending Low disposition or unmet acceptance criterion
remains. The full `make test` gate, focused session/API race tests and SOT checks
passed on the corrected implementation; focused SOT checks also cover closeout.

E4-T3 is next. E5 owns session close, E8 owns authenticated route assembly, and
E2/E9 retain released-provider qualification. E3 does not establish mounted-route,
assembled-product or released-provider acceptance. The shared consumer dossier
remains for its other roadmap consumers; E3 now links to its canonical outcomes.

### E4-T1 event bridge

`internal/observation` adds separate Cursor and Sequence types, exhaustive
payload-free event mapping, per-Run checkpoint tracking, 64-entry queues and
50 ms notification coalescing. The required refresh port receives every
mandatory aggregate invalidation. A local slow consumer refreshes only its Run;
mutations use separate provider ports. The manager limits one shared provider
to eight streams with deterministic priority and 30-second ordinary demotion
hysteresis. The current components are unmounted; E5 retains reconnect and
aggregate convergence ownership.

SQLite migration 5 adds pending refresh metadata and Gul-only notification
references. Projection invalidations, committed cursor and delivery allocation
share a transaction; validated cursors are recorded separately. Fault tests
abort after projection writes and prove rollback, retained replay position and
no delivery. Reopen and independent local-delivery tests preserve the cursor
boundary. Migration tests cover every retained schema version.

Descriptor-driven generated-wire tests exercise all 15 durable variants,
malformed identities, unknown fields/enums, stamp drift and oversize envelopes.
Scenario-provider tests consume the default minimal stream. Bridge tests cover
coalescing, duplicate replay, finite-stream end/EOF ordering, startup failures,
metadata retention across demotion, stamp regression after reopen, binding
deletion during writer contention, crash uncertainty, queue
saturation, browser coalescing and actual stream-cap enforcement. Focused
race-enabled checks and serial `make test` pass. Completion review confirms the full T1 requirements and all
corrected behavior. The SOT negative
fixtures isolate their selected lifecycle state, so an active task or a changed
Next task does not invalidate the checker tests.

REQ-API-003 adds the unmounted generated ConnectRPC client-event stream,
subject/session-scoped replay, and a snapshot-required boundary after 256
retained notifications. HTTP streaming tests cover replay, subsequent delivery,
initial/overflow snapshot requests and unauthorized callers. REQ-WRITER-002
adds the shared fresh-policy/active-owner WRITE rule, explicit submission flag,
and an unmounted writer-status component. These requirements remain T1-owned;
T3 will consume the rule in its broader action evaluator. No live-provider or
assembled browser evidence is claimed.

### E4-T2 interaction cards and response handling

`internal/interaction` now separates observer pending summaries from fresh
Controller-authorized cards. The checked adapter classifies every advertised
kind and all four payload variants. It rejects unknown fields/enums, mismatched
IDs or stamps, missing decision context, unsafe paths and incompatible payloads.
The selected payload submessage uses the smaller provider limit and the exact
8 MiB local cap. File-change artifacts require matching metadata, ordered bounded
chunks, exact length and SHA-256 before the card exposes their diff.

The service normalizes approval, denial, cancellation and user answers in memory.
It checks raw response size before parsing, applies the smaller provider limit
and 64 KiB cap again before forwarding, and invokes ResolveInteraction once.
Neither bodies nor content-derived hashes are retained. Every attempt refreshes
authorized state: resolved finishes locally, pending requires explicit re-entry,
stale stays non-actionable, and an unreadable outcome remains unknown. Transport
assembly must preserve the pinned no-retry/no-hedging policy.

Non-live sessions receive independent observer-only Run and pending reads every
five seconds under a five-second deadline. The live manager and polling service
are connected by an observer component. The existing delivery transaction emits
only session/correlation invalidations; polling never advances event checkpoints.
The unmounted generated API exposes typed cards and a bounded response body. The
React form clears its fields before sending, clears its byte buffer afterward,
and performs no automatic replay or browser-storage writes.

Verification covers the full kind/variant matrix, actual 8 MiB payload and
64 KiB response boundaries alongside smaller provider limits,
Controller loss, stamp drift, path rejection, artifact corruption, response loss,
competing ConnectRPC clients, complete-question validation, internal revision
consistency, slow-Run polling and regression invalidation, rollback and cursor
independence. Canary tests check cleared response buffers, safe errors/results
and SQLite/WAL absence. Question IDs remain JSON keys but use separate DOM field
names. An isolated Chrome fixture verifies that `__proto__` and `reset` answers
reach one response callback, input fields and buffers are cleared, and browser
storage stays empty. These are fake-provider and isolated component checks.
The E13 scenario harness
is not used as evidence for fresh Controller detail stamps; typed wire fixtures
supply those complete projections. E5 retains recovery/convergence and E8 retains
authenticated product assembly; no live-provider acceptance is claimed.

E4-T2 is complete. Independent review confirmed the original acceptance criteria
and the corrections, including polling recovery at an unchanged stamp. The full
`make test` gate, focused race checks, component/type checks and isolated Chrome
verification passed. No unresolved finding or unmet criterion remains. E4-T3 is
next; the shared action evaluator and distinct interaction outcome presentation
remain in that task's scope.

### E4-T3 shared action eligibility and writer delegation

`internal/action` defines the closed 19-flag result and independently typed
provider and local inputs. The checked adapter validates field presence, enums,
identities, negotiated capabilities and compatible observations before
classification. It preserves the pinned producer's ownerless workspace-status Writer stamp and
other-owner revision domains. The authorized aggregate has an independent
revision and required action; stale aggregate observations disable every action.
OutcomeUnknown keeps ordinary mutations blocked while preserving an explicitly
advertised, fresh Reconcile/Recover instruction with required interruption consent.
That consent covers Primary and background work, member Runs, Spawns, approvals
and unfinished accepted tasks. Any matching pending local call blocks recovery,
including when another attempt has an unknown outcome.

The service resolves subject/session ownership, workspace identity and the
Controller carrier, then reads provider state and local invalidation/operation
metadata. Acquire and Release re-evaluate the same rule used for presentation
and invoke one provider RPC with the fresh Run revision. They return its accepted
Writer projection with actions disabled until another full read. Typed writer
conflict and unsupported-transition errors stay distinct; ambiguous results
remain unknown. No local writer authority, reservation or transfer queue is
stored. A threadless Run without direct-acquire support can activate first write
only through eligible SubmitTurn(WRITE) from its Unknown/Unverified initial policy.
E2-T3 corrects the fixture interpretation of Release: published v0.1.3 returns
the neutral ownerless workspace Writer projection, without Run policy facts.
This task supplies the Submit admission port,
while E2 owns Submit execution.

The Interaction service also requires the shared response flag. Components show
six distinct outcomes, clear response input/buffers, and block another response
on the same card after confirmation or an unknown outcome. The prompt composer
retains drafts during active Turns and sends only on an explicit action after
fresh eligibility. Interruption consent starts unchecked. Close, lifecycle and
adoption results are classifications for their owning coordinators, with no
placeholder mutation routes.

Focused race tests cover state/capability matrices, stamp domains, independent
aggregate actions, close confirmation, guarded API calls, SQLite operation
metadata, accepted provider projections, typed failures and single invocation.
`frontend/browser/verify-actions.py` exercises actual Chrome against explicit
component fakes: all six Interaction outcomes, reserved answer IDs, clearing,
empty browser storage, post-response admission, the unowned release window,
writer conflict, typed WRITE-submit rejection versus ambiguity, retained drafts
and explicit consent/submission. The fixture
is excluded from the product bundle. Generated-wire fixtures model the pinned
producer; they do not qualify a live provider or assembled product. E5 retains
mutation convergence and close coordination; E8 retains authenticated assembly.

E4-T3 completion: the original eleven requirements passed the third independent
completion assessment after the recovery consent and mixed-operation guards were
corrected. Focused race checks, serial `make test` and the actual Chrome fixture
passed. No unresolved finding or unmet criterion remains. E4-T5 is next; the
runtime and product-assembly boundaries above remain in force.

### E4-T5 bounded history, originals, results and artifacts

`internal/history` reconstructs the complete allowlisted timeline and a separate
accepted-human history. It validates chronology and the prefix before assigning
ordinals. Identical text in separate submissions retains separate IDs; repeated
reads and reconstructed caches retain each accepted item's ID. A changed original
or publication cannot overwrite an existing identity mapping. Page tokens bind
the subject, session, source binding, query and fixed snapshot. History reads at
most four provider pages per request, including empty continuable pages. Public
result reads preserve the provider publication head, source revision and capture
time and keep the Primary as artifact owner.

Originals are reread under current Controller authority and preserve exact UTF-8
and line endings. Previews stop at a complete UTF-8 prefix of at most 1 KiB.
Bodies above the 256 KiB browser threshold become Gul artifact references even
when the provider delivered them inline. Artifact retrieval respects both
negotiated bounds and the 64 MiB/256 KiB local size/chunk limits, validates every
chunk and verifies total length and SHA-256 before exposing bytes. References
are opaque; no artifact read resolves a filesystem path. The bounded cache keeps
metadata only, with explicit unavailable state after eviction until a fresh
traversal reconstructs the same IDs. Old page tokens expire on restart. The existing approval-diff adapter also
requires Artifact capabilities and applies negotiated total and chunk limits;
its 8 MiB card bound remains stricter than the general artifact limit. Missing
capabilities, smaller provider limits and cancellation are checked on that path.

The existing three history/result API methods and ArtifactPresentation handlers
are implemented with subject/session guards. `ListConversation` and
`GetConversationEntry` expose the complete timeline using Gul-only DTOs and closed
kind/status enums. All handlers remain unmounted. The renderer permits only
paragraphs, headings and fenced code; script, HTML, image and link syntax stays
inert text. Product assembly remains with E7/E8 and reconnect scheduling with E5.

Tests cover fixed traversal scope under appends, empty continuations, source/query
substitution, exact replay versus identical submissions, concurrent reconstruction,
SQLite reopen, closed/failed/interrupted history, public result paging, large
Unicode originals, negotiated limits, corrupt/truncated chunks, cancellation and
authorization. The scenario-backed test supplies the pinned 1 MiB inline-response
capability explicitly because the generic E13 capability fixture omits that field;
it does not claim that fixture is a complete negotiation response. Checked wire
fixtures cover all five timeline kinds and protocol corruption. The isolated
Chrome fixture checks inert artifact rendering without external resource loads.

E4-T5 completion: all seven owned requirements passed independent completion
review. Reconstruction now rejects changes to an existing timeline item's
Interaction reference, metadata or original source; typed Interaction events
must carry their permitted status and a nonempty safe title. Authorization
failures use the established `UNAUTHORIZED`/`ABORT` contract. Focused race checks,
serial `make test` and the isolated Chrome fixture passed. No unresolved finding
or unmet criterion remains. E4-wide validation precedes E5-T1.

### E4 epic closeout (2026-09-27)

E4-T1, E4-T2, E4-T3 and E4-T5 are complete. The final audit traced all 41 owned
requirements through implementation, behavior tests and canonical documentation.
Independent whole-epic review covered event-to-storage delivery, observer-to-card
refresh, shared action guards, protected response handling and both artifact
read paths. No unresolved finding or unmet completion criterion remains.

Serial `make test`, focused race checks and isolated Chrome Interaction/action/
artifact scenarios passed. These checks cover the pinned provider fakes and
reusable components. They do not qualify a live provider, authenticated product
route or real provider process restart. E4-T4 remains Deferred outside this epic.

The Current State ledger now includes the previously documented T1/T2 outcomes
as well as T3/T5. E4 links to these canonical outcomes; the shared consumer
dossier remains for the other epics. E5-T1 is next and owns whole-session close
coordination. E5 also owns reconnect convergence, E7 the integrated UI, E8 the
protected route assembly, and E2/E9 live-provider qualification.

### E5-T1 safe close and explicit recovery (2026-09-28)

`internal/sessionclose` coordinates whole-session Close through the Primary's
checked Controller binding. It reuses the action evaluator, persists a
non-secret attempt before transmission, and invokes the root once with the
fresh Run revision. Active owned work requires explicit interrupt consent.
The checked adapter applies the 10-second Close and 60-second Recover/Reconcile
limits. It accepts only complete typed responses and recognized pre-acceptance
rejections; transport loss remains unresolved.

SQLite retains request digests and Gul-owned attempt/operation references across
reopen. Concurrent copies of one request share one dispatch, and a changed
request with the same key fails. The provider operation ID stays in the backend.
An accepted or pending response cannot establish closure. Fresh aggregate, Run,
Writer, Interaction and timeline observations must agree, all owned work must
settle, and required artifact reads must succeed. Browser state reads reconcile
stored attempts without resending Close or starting recovery. History and
unrelated execution remain provider-owned.

Recovery consumes the immediate Run separately from the follow-up projections.
Each affected cache remains stale until its own authoritative read succeeds.
Missing credentials and uncertain policy block mutations without inventing
writer release or changing retained owner/generation. Provider status preserves
disconnected, incompatible, busy and degraded distinctions independently from
the retained execution snapshot.

`internal/recovery.Supervisor` applies jittered exponential restart delays,
the rolling five-start budget, a five-minute stable reset and terminal
incompatibility/exhaustion blockers through an injected gateway lifecycle.
It never changes durable Run state. Actual process ownership belongs to E2;
reconnect and startup convergence belong to E5-T2, and the general replay store
and operation policy belong to E5-T3. This includes a dispatcher that exits,
or cannot persist its result, between `Begin` and `Save`: its retained pending
blocker stays closed to conflicting mutations. E5-T2/T3 must identify that
orphan and make it available to authoritative observation without resending
the tokenless operation before product startup is enabled.

The checked scenario test connects the coordinator, SQLite, action/session
adapters and concrete refresher. The scenario now supplies explicit policy
support and reconciliation values and the correct threadless Run variant.
Negotiation fixtures provide the artifact and Interaction limits omitted by
its generic catalog.

Focused Go race checks and serial `make test` pass, including both Go modules,
frontend/API contracts, generation drift, migration, SOT and toolchain failure
fixtures. The final of three six-role completion reviews assessed all nine
requirements as met at this boundary. Review corrections preserve binding-query error classes,
concurrent WAIT receipts and bounded provider identities. The final local Low
pass moved the unchanged Gul identity predicate to the session owner and added
capability, browser health and post-transmission storage-failure checks; it
changed no product behavior. No blocking or undispositioned finding remains.
This evidence covers explicit fakes, reusable components and unmounted handlers. E7 owns the assembled session
UI; no live provider or authenticated product route is enabled. Release notes:
`not-enrolled`.

| Requirement | Accepted implementation and verification |
| --- | --- |
| REQ-RUNTIME-009 | Typed provider status in session/API and `ProviderStatus`; stale-retention, error mapping, schema and component tests |
| REQ-RUNTIME-012 | Checked capability and evaluator admission for explicit Recover/Reconcile; unsupported and missing-instruction tests |
| REQ-RUNTIME-018 | Injected gateway restart supervisor; fake-clock jitter, rolling budget, reset, cancellation and terminal-blocker tests |
| REQ-CTRL-008 | Backend credential resolution before admission; missing credential and foreign-subject tests never dispatch |
| REQ-WRITER-006 | Recovery invalidates freshness without fabricating owner/generation; ownerless/external Writer stamp and failure tests |
| REQ-REC-005 | Shared typed eligibility and checked identities, revisions, policy and compatibility; fail-closed adapter/service tests |
| REQ-REC-007 | Retained unknown attempts, independent outcome observation and distinct typed browser statuses; loss/cancellation/reopen tests |
| REQ-REC-010 | Concrete per-aggregate refresher and bounded artifact verification; independent failures, rollback and invalidation-race tests |
| REQ-SESSION-002 | Root-only Close, stable opaque correlation, explicit interrupt consent and whole-aggregate confirmation; checked scenario and API tests |

### E5-T2 provider and browser reconnection completion (2026-09-28)

Release notes: intentional no-note; this pre-release fake/component result is
unmounted and has no user-facing release surface.

The reconnect coordinator closes each subject/session gate before probing the
provider. It reads each bound Run, refreshes dependent snapshots, reads the Run
again, converges the aggregate stamps, and resumes observation. The second
read prevents convergence against a snapshot older than the refresh. A failed
probe, read, refresh, convergence check, or observation admission leaves a
visible blocker. The action service requires this gate and checks it again
before a writer mutation. Browser reconnect reads Gul presentation and current
execution state before replaying bounded delivery records. An initial or stale
read requests a full snapshot. These reads do not dispatch provider mutations.

SQLite marks Run, Writer, and Interaction caches stale on reopen. A provider
disconnect also invalidates their refresh state, records the subject's pending
operations as unresolved, and emits a Gul invalidation. The bound Run and its
committed upstream cursor remain intact. Action reads retain complete
per-aggregate stamps; the convergence transaction refuses an older stamp, an
outstanding event floor, or a snapshot head ahead of the artifact-verified
timeline head. A short timeline metadata read cannot clear pending full-timeline work.
The existing `internal/sessionclose.AggregateRefresher` must finish that work before action
eligibility returns. Its independent Writer and Interaction reads retain their
native stamps, including an ownerless Writer.

Live Runs require a successful Watch before their startup gate opens. A failed
Watch or checkpoint read leaves only that Run stale; healthy siblings can become ready. Runs outside
the eight-stream live window start the existing bounded unary Interaction
poller and report `polling`; their fresh snapshot and convergence still gate
actions. Terminal Runs allow final-state reads after convergence. Action
eligibility continues to deny terminal mutations. After observation admission,
provider recovery emits a second bounded Gul invalidation so a browser tail
that stayed connected during an outage can refresh quiet Runs. Failure to persist that
notification leaves the startup gate closed.

The stream manager can replace a finished subscription on the next supervised
update. A terminal marker performs final refresh and does not reconnect; a Run
that becomes terminal during admission receives a second checked final read. A
shutdown marker retains restarting status; the next subscription refreshes
authoritative aggregates before watching from the committed cursor. Typed
slow-consumer and other transport failures keep their existing per-Run
handling. The contract probe lives in the checked
`reconnect/contractprovider` adapter, shares the pinned descriptor with the
scenario fixture and checks protocol versions and required reconnect methods.
The new core and adapter join the existing action boundary in the foundation
check. These components remain unmounted. E7/E8 own authenticated browser and host
assembly, while E2/E9 own released-provider evidence.

Focused component, persistence and race tests cover restart staleness, an
invalidation racing a read, convergence input rejection and rollback, gateway
loss, terminal streams, live and polling admission, transient recovery, browser
replay order and startup blockers. The first six-role review completed after
exact recovery of one rate-limited role. The second complete review found
terminal-gate, sibling-isolation, shared-poller, and test-coverage gaps. This
correction candidate addresses them. The third complete six-role review found
one missing service-level convergence denial test and low-severity gaps in
timeline progress, final-state admission, checkpoint isolation, persistence
errors, and failure-path tests. This candidate corrects those paths and keeps
the action gate closed until a verified timeline head matches the fresh Run.
The final six-role correction confirmation found no remaining Medium-or-higher
issue. Local settlement then classified `LocalState` persistence failures,
asserted that checkpoint-failed Runs never enter unary polling, preserved a
terminal marker during demotion, and synchronized the current-state handoff.
Focused Go tests and the serial `make test` gate pass on the settled candidate.
The E5-wide audit found that a concurrent disconnect could revoke the gate
while recovery was still waiting on observation, then let that older recovery
publish readiness. A generation guard now rejects the older result and holds
new recovery until disconnect invalidation finishes. A race test pauses
observation across the disconnect and verifies the superseded recovery fails
closed. The correction remains within the unmounted fake/component scope.

| Requirement | Candidate implementation and focused evidence |
| --- | --- |
| REQ-RUNTIME-019 | Compatibility probe, durable invalidation, authoritative refresh and committed-cursor stream resumption; storage and stream tests preserve Run identity and unresolved attempts |
| REQ-PROJ-001 | Reopen and disconnect mark provider caches stale; fresh independent reads replace cached stamps without treating an event as authority |
| REQ-PROJ-004 | Browser state precedes replay; monotonic Gul delivery and bounded snapshot fallback remain separate from provider cursors and mutations |
| REQ-PROJ-014 | Terminal, shutdown, typed slow-consumer, transport and heartbeat paths retain distinct stream states and refresh rules |
| REQ-PROJ-019 | Per-aggregate stamps, event floors and timeline head survive persistence; stale, advancing and fault cases keep action eligibility closed |
| REQ-REC-002 | Browser reconnection returns local presentation, current provider state and replay or snapshot fallback without a mutation port |
| REQ-REC-003 | Provider loss and browser-only interruption follow separate recovery paths; transient, stale and terminal fixtures preserve Gul state |
| REQ-REC-006 | Fail-closed action gate opens only after probe, full refresh, convergence and observation admission; failures expose blockers |

### E5-T3 mutation attempts and replay policy (2026-09-28)

Release notes: intentional no-note. The mutation services and checked adapters
remain unmounted and change no shipped product route.

Migration 7 stores target, deadline, reconciliation route and resolved provider
reference beside each non-secret attempt. Begin serializes overlapping pending
and unknown Controller effects before provider I/O. Database reopen changes
unfinished attempts to `outcome_unknown`; an unfinished Close also becomes
eligible for the existing read-only pending-observation path. Writer
Acquire/Release and protected Interaction Resolve now record an attempt before
the single provider call. Writer errors with uncertain transport retain an
unknown blocker. Interaction response bytes and their digest never enter the
attempt record; a later authorized resolved or stale card can settle an unknown
attempt for the same Controller binding and Interaction ID.

The StartRun coordinator writes a bounded canonical request to an exclusive
owner-only file before it records the attempt. The file contains semantic
request fields and a destination credential-store key, not carrier paths or
capability bytes. The checked adapter reconstructs paths through trusted
resolvers, uses the original idempotency key, and validates the returned Run.
Browser retries read the stored attempt without another call. Recovery repeats
the exact request while material remains available. Expiry deletes the file,
keeps the attempt unknown, and permits only a unique Controller-matched
ListRuns result to resolve it. The component supplies startup and six-hourly
purge; product startup must call it when E8 assembles the runtime.

SubmitTurn retains its normalized request only in memory. Recovery reads the
Run and timeline before any same-process exact-key replay. The checked public
projections do not expose the key that would identify an accepted Turn after
restart, so an absent page, stale cursor, event gap, or matching prompt text
cannot authorize a new submit. A fresh process leaves the attempt unknown
unless an exact provider result proves its outcome. Compatibility gates block
StartRun and SubmitTurn dispatch and recovery during version drift.

Focused persistence, adapter, browser retry, response-loss, process-exit,
retention, overlap, and history-gap tests pass, as does the serial `make test`
gate. Independent review is recorded with task closeout. This is fake/component
evidence only; no authenticated StartRun or SubmitTurn route, product
maintenance loop, or live Dolgorae proof is enabled.

| Requirement | Candidate implementation and focused evidence |
| --- | --- |
| REQ-DIRECT-018 | Architecture Section 6.3 records the mutation policy inventory; checked adapters disable transport retries and fault tests retain unknown attempts and authoritative final projections |
| REQ-DIRECT-020 | StartRun persists canonical request and non-secret attempt before dispatch, reuses an exact orphan file after pre-attempt crash, and replays the same key, Controller and carrier before Controller-matched ListRuns |
| REQ-REC-008 | Fault tests preserve one effect or an unresolved attempt across response loss, restart, browser retry, event gap and compatibility drift |
| REQ-REC-009 | Atomic attempt Begin and migration 7 retain non-secret identity, conflict state, target and reconciliation route before dispatch |
| REQ-REC-011 | Owner-only StartRun replay file, original-key reconstruction, expiry and secondary reconciliation; SubmitTurn memory-only and protected/tokenless no-replay policies |
| REQ-API-002 | Unary Writer browser retries cannot retransmit after a lost response; typed unknown state remains visible through the action boundary |
| REQ-PROMPT-005 | Run/timeline reads and unrelated history items never treat a missing page or matching text as proof that SubmitTurn was unaccepted |

The whole-Epic review found that storage rejected provider-advertised
Recover/Reconcile after an unrelated SubmitTurn or Writer attempt became
`outcome_unknown`. Explicit recovery now passes the overlap check only for an
exact Controller binding and ID. Pending attempts, unscoped records, ordinary
Close, and a second simultaneous recovery remain blocked. Reopen and
pending/unknown tests exercise the boundary without clearing the older
uncertainty. The public Run/timeline projections cannot settle an unknown
SubmitTurn after process exit; Close stays blocked until authoritative evidence
exists. The review also identified missing fault coverage for result
persistence; focused tests now verify that Writer and Interaction failures
after dispatch return typed uncertainty or unavailability without another
provider call. The SubmitTurn adapter rejects unknown protobuf fields before
dispatch, and execution-state reads fail closed if the opaque operation
reference cannot be persisted. The architecture inventory now names migration
7, and the Current State ledger distinguishes completed E5 coordination from
unmounted product assembly.

The independent whole-Epic review found two E5-T3 traceability omissions and
three bounded implementation gaps. The ledger and task evidence now include
REQ-DIRECT-018 and REQ-DIRECT-020. StartRun checks resolved Workspace/replay
containment and rejects a symlink anywhere in the replay root path. If a crash
leaves a replay file before the attempt transaction, the same canonical request
can reuse that file and still records the attempt before provider dispatch.
SubmitTurn now clears in-memory exact requests after ten minutes or when a
four-entry cap evicts them; unresolved non-secret attempts remain. Replay purge
uses the earlier of canonical request time and file modification time, so an
orphan created from an old request cannot outlive the 72-hour semantic limit.
Focused path, orphan, retention, and memory tests cover these corrections. A
failed Close response save remains fail-closed while storage is unavailable.
The same service retains the finished dispatch in memory and persists its
uncertainty before later observation, without sending the call again. Process
reopen converts an unfinished dispatch to an unknown attempt; elapsed time
alone cannot prove its call has ended.

A subsequent whole-Epic review identified a close-operation correlation gap:
terminal Close confirmation requires the provider operation reference returned
by that dispatch and a matching complete/abort intent. A foreign close after a
lost response leaves the original attempt unknown. Reconnect checks the full
pinned consumer method inventory and required Writer/artifact features before
opening the mutation gate. Writer Acquire/Release uses the declared 15-second
deadline; migration 8 records the pre-call Writer revision and generation with
the attempt and records when its dispatch ends. A later fresh, converged
Run/Writer read settles an unknown tokenless attempt only when the dispatch
has ended, the target owner's Writer revision and generation advance, and
the cached stamps remain current in the settlement transaction. Pre-v8
unknown Writer attempts have no baseline and stay unresolved. This records
the current authoritative Writer state without claiming that the original RPC
succeeded. Focused fault, migration, drift and projection tests cover these
boundaries.

### E5 epic closeout (2026-09-28)

E5-T1, E5-T2 and E5-T3 are complete. The final audit traced all 24 E5-owned
requirements through their fake/component implementations, tests and Current
State records. Independent whole-Epic review and correction confirmation found
no remaining blocker, medium-or-higher finding or unmet criterion on committed
candidate `32cf17f`.

Serial `make test`, focused Go race and contract checks, and source-of-truth
validation passed. These results cover checked adapters and isolated components;
the live Dolgorae provider, authenticated product assembly and production
startup remain with E2/E9, E8/E14 and their named later owners. The shared
consumer dossier remains for E6 and the other pending epics. E6-T1 is next.

### E5 replay retention correction (2026-09-29)

Cold validation found that an unrelated file in the owner-only replay directory
could stop the expiry pass before it reached old StartRun material. The replay
store now ignores names outside its canonical key format and uses the file's
modification time when malformed canonical material cannot be read. It still
deletes only expired canonical entries; an unrelated file remains untouched.
The replay regression test includes a Finder metadata file, an invalid key,
and malformed old canonical material alongside an expired request. This is a
fake/component correction to REQ-REC-011; production assembly remains outside
E5.

A further validation pass found two failure paths in E5-T3. After an accepted
`SubmitTurn` response, a failed outcome write now marks the attempt
`OutcomeUnknown`, allowing the same-process exact-key recovery path to run.
The `StartRun` maintenance loop reports a periodic purge error and retries
after one minute while retaining its six-hour regular cadence. A concurrent
deletion of an already resolved replay file no longer aborts the expiry scan.
Focused fault, maintenance-loop, and vanished-entry tests cover the corrected
paths. Concurrent same-key StartRun and SubmitTurn begins now have a storage
regression test across two connections, proving only one dispatch is admitted.
The host must provide the maintenance error reporter and handle an initial purge
error before admitting mutations when it assembles these components.

### E6-T1 verified-root FileService guard (2026-09-29)

The local FileService takes the subject from trusted delivery context and uses
the requested Workspace Entry ID to read its subject-scoped attachment. It
verifies the canonical root's stored filesystem identity on every access. It
resolves relative paths through root-anchored descriptors, permits contained
symlinks, and checks the opened node's current location before returning its
descriptor. Traversal, replacement, non-UTF8 input and resolved `.dolgorae/**`
aliases are denied before content reads. The unmounted ConnectRPC inspection
handler returns only node kind and size and uses the local access gate. The
provider is not queried for ordinary file access, so a disconnected runtime
does not prevent local root verification.

Isolated filesystem tests exercise private descendants, nested aliases,
in-root and escaping symlinks, root replacement, directory movement outside
the root or into `.dolgorae`, and subject isolation. API tests cover trusted
principal gating with an offline provider, indistinguishable unavailable-path
errors and the distinct non-UTF8 error. `REQ-FILE-001..003` are accepted at this
component boundary. The complete cross-surface `REQ-FILE-015` promotion awaits
E6-T2/T3 preview, Markdown, Git and watcher consumers; Submit-image integration
remains with its later owner. The shared accessor is the required entry point
for those consumers, and neither a live provider nor an authenticated product
route is claimed by this task.

### E6-T2 bounded file preview (2026-09-29)

The unmounted FileService API now lists live directories in pages of at most
100 entries through short-lived, bounded descriptor cursors. Each page reads
at most 101 raw names, including one lookahead. It reads bounded text, source,
Markdown and raster previews
through the T1 guarded descriptor. Invalid-byte entry names fail with the
typed unsupported-path error; private-root aliases never become browser
entries. Text has 256 KiB and 4,000-line limits with truncation indicated.
Raster bytes are capped at 4 MiB and checked for PNG, JPEG, GIF or WebP MIME
and dimensions before the browser receives an inert data image. Invalid,
binary or oversized content uses a controlled unavailable preview.

Markdown uses the established HTML-free renderer with a separate, explicit
raster-asset allowance for FileService content. Code-fence references are not
loaded. At most eight local images and
8 MiB aggregate asset bytes are read through the same root guard; external,
escaping and private references remain literal. Assets and Markdown are read
from the selected Working revision for this task. A writer can change Working
between reads, so this is not an atomic filesystem snapshot. E6-T3 adds fixed
`HEAD` comparison and refresh. ADR-0018 accepts escaped source-only SVG;
no SVG is rendered as an image or document.

Isolated filesystem and API tests cover large listing pages, private aliases,
invalid encodings, truncation, all four raster formats, oversize content and
offline provider independence. React tests check inert Markdown, source SVG
and source highlighting. The affected component requirements are
`REQ-FILE-004..008` and `REQ-FILE-012`; no assembled file pane or authenticated
route is claimed. The serial `make test` and generated API/frontend drift
checks verify this task candidate.

### E6-T3 refresh and fixed Git review (2026-09-29)

The unmounted FileService now exposes explicit refresh, bounded host file
watching, direct Git status, and fixed `HEAD` versus Working comparison.
Refresh invalidates retained directory cursors and increments a Workspace
revision without contacting Dolgorae. The watcher tracks at most 512 verified
nodes across at most eight subscriptions, scans at most 4,096 entries per
directory, coalesces changes every 100 ms, and holds one queued invalidation.
On macOS it registers only guarded descriptors with kqueue, avoiding implicit
child watches during directory registration. Resolved private paths do not
join the watch set or trigger updates. A watcher
failure is typed; explicit refresh remains available.

Git commands use bounded output and a five-second timeout under a repository
root contained within the verified Workspace. Status preserves direct and
ancestor changes, including staged and unstaged flags. The comparison pins one
`HEAD` commit for text, Markdown assets, and supported raster previews, then
reads Working through the existing guarded accessor. Added, deleted, renamed,
and missing sides remain explicit. Non-Git, unborn `HEAD`, and unavailable Git
return typed states with the current Working preview. The read-only UI
component shows side-by-side revisions on wide screens, a revision switch on
small screens, and status labels alongside color.

Filesystem, Git, API, and React fixtures cover private filtering, offline
refresh, watcher limits, combined status, revision assets, and degraded Git.
`REQ-FILE-009..011`, `REQ-FILE-013..014`, and `REQ-FILE-016` are accepted at
the unmounted component boundary. Complete cross-surface `REQ-FILE-015` and
assembled file-pane behavior remain with their designated integration owners.
E2-T3 owns the Submit-image handoff and final REQ-FILE-015 promotion; E6-T1
supplied its shared local guard.

### E6 epic closeout (2026-09-29)

E6-T1, E6-T2 and E6-T3 are complete. Final whole-epic audit and independent
review found no remaining task or seam defect on committed candidate
`85b75da`. Serial `make test`, focused Go race tests and source-of-truth checks
passed. The audit corrected REQ-FILE-015 ownership to E2-T3 because its full
acceptance includes Submit images; the shared E6 guard is complete, but that
cross-surface requirement remains Required State. E6's accepted Current State
covers the unmounted FileService component. E7/E8/E14 retain assembled product
and authentication work, E2 retains live provider integration, and the shared
consumer dossier remains available to those pending epics.

### E7-T1 responsive panes and file navigation (2026-09-29)

The checked React bundle contains an operator component with a desktop
workspace/session pane, conversation pane, and read-only file pane. Small
screens use Sessions, Chat, and Files controls. Workspace and session selection
use the existing navigation and Direct Session presentation methods. File
location is kept per Workspace while switching panes or Workspaces. The file
pane uses bounded ListDirectory pages, ReadPreview, GetGitStatus,
CompareFixedRevisions, and explicit RefreshFiles calls through injected typed
clients. A provider-managed denied node cannot be opened. Git status failure
does not suppress a Working preview. A writer-active warning marks previews as
potentially intermediate. The foundation entry remains fail-closed until E8
provides authenticated clients; E14 owns assembled application acceptance.

The Chrome fixture checks desktop and narrow layouts, session selection,
page continuation, retry, and retention after preview, stale-page rejection,
preview and fixed-revision comparison, denied-node behavior, Workspace return,
navigation-write serialization, filtered and empty presentation states, and error recovery.
A Safari screenshot on an iPhone 17 Pro simulator confirms
the small-screen layout and native controls render. The serial `make test`,
frontend bundle regeneration and reproducibility check passed. This evidence
does not establish iPhone Safari interaction behavior, authenticated delivery,
or released-provider compatibility. E7-T2 adds current activity, conversation,
Prompt History, and approval controls; E7-T3 adds browser-scoped keyboard and
Korean input checks on supported layouts.
`REQ-UI-001`, `REQ-UI-002`, and `REQ-UI-004` are accepted at this fake-client
browser boundary. The Chrome fixture supplies their behavior assertions;
`make test` supplies typechecking, bundle reproducibility, and existing
foundation coverage.

### E7-T2 activity, conversation and Prompt History (2026-09-29)

The injected-client operator view now reads GetExecutionState, GetActionState,
ListPending/GetCard, ListConversation/GetConversationEntry and
ListPromptHistory/GetPromptHistoryItem. The selected session's provider,
activity, writer, policy, assurance and request count appear in navigation and
the mobile header. Pending Interaction cards precede activity and conversation.
When eligibility alone is unavailable, navigation retains the provider,
activity, policy and pending count from successful reads and marks writer and
assurance unavailable. Loaded card details stay visible during a stale or
blocked state, with response controls disabled.
The separate Prompt History keeps provider item identity, ordinal and time,
opens the exact full original, and links to its conversation Turn. Inline and
artifact-backed originals render as inert text. Artifact reads accept Gul's
supported text media types, cap content at 64 MiB, and check
metadata, every chunk and the full SHA-256 digest before decoding. Conversation
refresh drops locally expanded content and rereads provider pages. The panels
bound page metadata and inline originals before rendering. Linked Turns outside
the loaded page are fetched by ID. Command streams appear in Interaction cards,
outside the normal conversation.

CloseRuntime uses a fresh typed eligibility snapshot and explicit interruption
consent. A returned pending status stays pending; a confirmed mutation receipt
does not claim whole-session closure without a fresh provider projection. An
ambiguous response or transport failure blocks another close request in the
current view. Typed external-action blockers name the provider-side step and
remove in-product retry controls. A definitive rejection with a typed external
blocker also holds the close control until the view is reopened. Interruption
consent refreshes eligibility without clearing pending cards or activity.
Writer changes retain the E4-T3 one-shot
component behavior. There is no declared SubmitTurn browser RPC, so the
operator view does not report or simulate prompt submission; E2 owns that
boundary and E7-T3 exercises the existing draft component's input behavior.

`python3 frontend/browser/verify-activity.py` passed in real Chrome against
explicit typed fakes. It covers mobile status and Interaction priority,
chronological conversation across refresh and pagination, linked Turns outside
the loaded page, Markdown artifact originals and digest failure, same-text
Prompt History items, close receipts and transport failure, and typed external
blockers. Focused unit tests check typed error mapping and artifact integrity,
including a multi-chunk original, rejected metadata and full-body digest drift.
Provider-page tests cover item, token, preview and serialized metadata limits.
The serial
`make test` and checked bundle verify compilation and existing gates; browser
behavior remains a separate selected check. This is fake-client presentation
evidence, not authenticated assembly, live provider, or supported-device
interaction qualification.

### E7-T3 Korean input and keyboard access (2026-09-30)

The prompt draft and user-input Interaction card now reject submission while
Korean composition is active and while the Enter that committed it remains
pressed. Their contents stay intact until a later explicit submission. The
guard handles both Enter-before-compositionend and compositionend-before-Enter
event orders. It expires when keyup is lost. Input blur releases a guard stranded
by a missing composition-end event, so a later pointer or keyboard button action
can submit. A deliberate Enter within 250 ms of a non-Enter composition commit
may be treated as its commit key and require a second Enter. The draft still
has no mounted SubmitTurn route in the operator view.

Selecting a session focuses the Chat heading. Prompt History links move focus
to the matching conversation Turn, including an entry fetched outside the
loaded page, or to its read error. Reopening the same Turn moves focus again;
refreshing the conversation leaves focus on Refresh; a linked Turn fetched while
the panel is hidden receives focus when the panel reopens. If the operator
focuses another control while a Turn read is pending, the result leaves that
control focused. File navigation focuses
the new path, preview Back control, or restored selected file and clears an old
comparison error on returning to the explorer. Repeated history,
response, and user-input controls have distinct accessible names, and keyboard
focus is visibly outlined.

`python3 frontend/browser/verify-accessibility.py` passed in real Chrome. Its
injected-client fixtures exercised both synthetic commit orders at desktop
size and the Chrome-order commit plus explicit Korean submission at desktop,
tablet, and phone sizes. They checked repeated Turn links and destination
focus at all three sizes; unloaded, failed, and hidden-during-fetch Turn links
at desktop size; and a delayed Turn read while an answer input retained focus.
They also checked submission after lost keyup or composition end, distinct
labels, and visible focus on the workspace recovery button. The existing E4
action and E7-T1/T2 browser checks passed after the change. A macOS Safari
accessibility inspection found the named prompt field and button; entering
Korean text into the field and activating
Send cleared the draft. Safari also focused Chat after session selection and
the linked Turn after the first history navigation. Its accessibility input
did not exercise native composition events. Native iPad and iPhone browser
behavior remains for E9's actual-device qualification. The serial `make test`
covers guard state cases, typecheck, the checked bundle, SOT, and foundation
tests; the selected real-browser check is separate.

### E7 validation corrections (2026-09-30)

The whole-Epic review confirmed a file-pane race: a comparison failure could
arrive after Back and show a preview-specific alert in the explorer. A late
RefreshFiles failure could also appear after navigation. Compare and refresh
now admit results only while the initiating location remains current, including
when the operator leaves and reopens the same preview. File continuation keeps
its existing directory scope. The file browser check delays both failures past
navigation and confirms the old alerts do not appear in the new context.

Successful reselection of the current session now preserves its navigation
activity summary. The failed-selection path already preserved that summary.
The selected-session browser check covers both cases. ListPending still reports
the complete provider request count, while GetCard fan-out is limited to the
first 100 summaries; an oversized list shows a partial-availability notice.
The activity browser check verifies the limit. The checked bundle's
`mountOperator` entry now accepts the writer-active signal and passes it to the
file pane, and the delivery test checks for the warning in that bundle.

Focused tests admit provider pages, linked Turn previews, and inline originals
at their exact size limits. An artifact at the 64 MiB metadata limit proceeds
to a chunk read; the test stops before reading the full body. The corrected
source passed `make test` and the real Chrome file, activity, accessibility,
and action checks. These corrections were checked locally after the static
whole-Epic review; the review covered the preceding committed three-task
range. Authenticated assembly, live providers, and native device composition
remain outside E7's acceptance scope.

### E7 epic closeout (2026-09-30)

E7-T1, E7-T2, and E7-T3 are complete. The whole-Epic audit and independent
review covered their committed range at the injected-client and browser
boundary. The audit found one Low file-pane race. Review findings identified
that race and five other Low corrections; the six issues were resolved in
commit `02a71fe`. The review preceded those corrected bytes. Local
verification of the correction passed `make test` and the real Chrome file,
activity, accessibility, and action checks. The accepted E7 requirements have
no remaining unmet criterion or open validation finding at this scope.

The checked bundle still mounts the fail-closed foundation until E8 provides
authenticated assembly. E2 owns released-provider integration, E9 owns native
device and live-provider qualification, and E14 owns assembled pre-release
acceptance. The shared consumer dossier remains linked from those pending
Epics. E8-T1 is the next queued Task.

### E8-T1 account and password completion (2026-09-30)

`internal/auth` accepts a host-issued, service-bound, one-use setup grant valid
for ten minutes. It rejects missing, forged, foreign, expired and reused grants.
The trusted local app is the approved setup surface. E8-T2/T3 must carry this
permission through the protected native bootstrap; loopback, Origin and a
browser boolean are insufficient authority.

Passwords use the exact policy in ADR-0013: at least 15 Unicode characters,
at most 1024 UTF-8 bytes, and no normalization or trimming. Argon2id uses
version 19, 19 MiB, two iterations, one lane, a random 16-byte salt and a
32-byte key. `api/proto/bounds.json` generates the password character and byte
limits for Go and TypeScript; error and form copy use those constants.
`golang.org/x/crypto` is pinned at `v0.57.0`; its dependency raises
`golang.org/x/sys` to `v0.48.0`. The strict decoder refuses malformed hashes
and different costs before invoking Argon2. Verification returns the durable
subject rather than accepting a browser identity. The service serializes hash
work and returns safe fixed errors for dependency failures.

SQLite migration 9 preserves prior migration bytes and adds `password_account`
with a singleton key and a unique account reference. First setup uses one
immediate transaction for subject and credential insertion. It retains the
sole pre-existing foundation subject, creates a UUID only when no subject
exists, and refuses multiple legacy subjects. `CreateAccount` also refuses a
second subject; subject-isolation fixtures deliberately seed adversarial rows
through test-only SQL. Password hashing does not hold the writer transaction.
Storage receives the encoded hash only.

The injected `FirstRunSetup` form has no username or second-account flow and
omits controls for remote views. It clears the uncontrolled password input
before calling the client, suppresses duplicate pending requests, sanitizes
errors, and uses the existing IME guard. The browser flag affects presentation
only; it cannot authorize the server. Closed local failure categories distinguish
unavailable account data and an already-configured account without displaying
an exception. E8-T2 must map the service's stable categories to these errors,
clear converted password buffers, and exclude passwords from every log.
A failed or cancelled setup call can race a durable commit; check saved account
state before offering another setup attempt. The form remains separate from the
checked fail-closed entry until E8-T2/T3 mount authenticated delivery.

Focused `go test -race ./internal/auth ./internal/storage` and the real Chrome
`python3 frontend/browser/verify-setup.py` passed. Tests cover independent salts,
strict hash decoding, password byte/character bounds, denied setup grants,
concurrent setup within and across services, atomic rollback, retained identity,
reopen and owner-only backup, damaged data refusal, input clearing and generic
errors. A fixed canonical Argon2id answer and an independently derived random-salt
answer pin the actual hash and verification costs. Regression tests also deny a
grant that expires during hashing and sanitize failures during grant issuance.
The browser check verifies both password bounds, closed error categories,
composition protection, failure focus recovery and no browser storage. The serial
`make test` passed after adapting Session and Workspace
fixtures to deny registration by an unregistered subject. It covers both Go
modules, frontend typechecks and unit tests, manifests, checked-output drift,
SOT and the public toolchain-checker fixture. That last fixture is tooling E2E,
not authenticated-product E2E. Six-role static completion review confirmed the
component criteria and the focus correction. Final comment and documentation
corrections passed SOT and whitespace checks.
E8-T1 is complete within this component scope; no authenticated route, native
HTTPS or deployment acceptance is claimed. Release notes are not enrolled.

### E8-T2 authentication implementation (2026-09-30)

The candidate adds AuthService FirstRunSetup, Login, Logout and GetSession to
the Gul-owned Protobuf contract and regenerates its Go/Connect and TypeScript
outputs. Password fields are bounded UTF-8 bytes, cleared on every handler exit.
The service returns only fixed errors and closed browser session state, never a
bearer, browser-selected subject or repository diagnostic.

`internal/auth/session.go` creates random 256-bit bearers, retains their SHA-256
digests and uses a fixed seven-day expiry. SQLite's existing web_sessions table
needs no new migration. Lookup requires the sole saved password subject and a
valid bounded hash. Reopen preserves sessions; a revoked or expired row denies
access. Context binding limits concurrent calls, bounds their lifetime, cancels
calls during local revocation, and checks durable state every 250 ms for idle
streams. Storage failures close streams too. Expiry never extends on reads.

`internal/delivery/api/auth.go` owns exact HTTPS Origin/Host agreement, the
custom browser header, CSRF, protected cookies and fixed process-local rate
windows recorded in ADR-0013. It ignores forwarded identity, denies missing or
duplicate cookies, and requires a separate native credential for setup on the
loopback-IP origin. The host-only grant API supersedes the prior transport
secret. No RPC can mint this permission. `routes.go` registers AuthService and
only supplied completed services behind this boundary; copied handlers share
the server resolver even when a caller supplied a foreign one. Core authorization
requires that same bound context. Missing components remain absent or deny access.

The checked frontend exports `mountAuthenticated` and `createBrowserAuth`.
Password fields are uncontrolled, clear before submission and never enter React
state or browser storage. The typed same-origin HTTPS transport keeps CSRF and
bootstrap authority in memory, clears converted UTF-8 buffers, and checks saved
setup state after a failed reply before offering setup again. Login errors use
fixed categories; the existing IME and failure-focus behavior apply. Expiry,
unauthenticated feature errors and logout remove product content and abort
active feature calls. Server cancellation or a denied feature call rechecks saved session state,
refreshing a rotated cookie/CSRF pair without replaying the failed action. Auth
RPCs have a ten-second deadline. Logout removes protected content and aborts
feature calls before awaiting revocation; an uncertain reply offers a retry and
retains only the CSRF needed to revoke the saved cookie.

Focused Go race tests cover cookie flags, fixed expiry, rotation, logout, reopen,
hash-only rows, ambiguous/damaged account refusal, every declared feature route's
anonymous/Origin/CSRF rejection, auth and feature body limits, shared setup/login
rate windows, local-only setup and
active event/file stream revocation. The first idle-file-stream test waited for
response headers before producing an event, which deadlocked this no-initial-item
stream; the fixture now starts the call concurrently and produces a bounded
invalidation before asserting idle revocation. Bun transport tests and
`python3 frontend/browser/verify-auth.py` cover exact Unicode, setup reconciliation,
CSRF forwarding and rotation recovery, real idle expiry, converted-buffer
clearing, bounded stalled logout, no early product render, pending duplicate
suppression, sanitized failures, focus, Korean IME, expiry and uncertain logout
retry. Chrome uses injected auth; Go uses isolated TLS RPC and SQLite fixtures.

The initial serial `make test` passed before review. Review remediation adds
CSRF rotation recovery, bounded auth deadlines, immediate logout clearing and
regression assertions for request limits, idle expiry and password buffers.
The corrected candidate passed serial `make test` and the Chrome auth check.
The second review confirmed those corrections and identified a setup-failure
readback that incorrectly switched an unconfigured account to sign-in, plus a
missing negative test for the native loopback-IP guard. The setup gate now
retains its form and failure focus after unconfigured readback; exhausted setup
attempts use a fixed wait message. Tests distinguish the IP guard from generic
URL rejection and check ignored forwarded headers and malformed native
authority. The Current topology now distinguishes isolated route registration
from production host mounting, including its SOT validation fixture. These
corrections passed focused Go race, Bun and Chrome checks, serial `make test`,
and the third corrected-target review. That review established three remaining
required evidence gaps: missing/duplicate CSRF and malformed cookie rejection
at the HTTP boundary, browser stream-error session readback, and damaged or
unavailable account state refusing setup. The correction adds tests on the
existing API and browser transport test surfaces. Focused Go race and Bun checks
pass; the frozen evidence correction passed restricted confirmation and serial
`make test`. A service inventory label and already-configured setup instruction received wording-only
corrections. The serial gate includes both Go
modules with race detection, Bun/type checks,
reproducible contract/API/frontend checks, SOT and the toolchain-checker fixture.
That fixture is tooling E2E. Updated review-state documentation also passed
SOT and whitespace checks. E8-T2 is complete within its authenticated
route/component scope. E8-T3 must create the shared HTTPS host,
validate loopback and Serve origins, deliver bootstrap authority without URL,
log or storage exposure, supply the same boundary to core authorization and all
routes, and mount the checked auth entry. The default entry remains fail-closed.
No authenticated host, Tailscale, native installation, real provider or assembled
product acceptance is claimed. E14 and E9 retain their acceptance boundaries.
Canonical follow-up entries E8-FB-001 through E8-FB-008 retain independent
availability, maintenance and optional UX risks.
No current correctness or required acceptance is deferred. Release notes are
not enrolled.

## 2. Current development snapshot

| Area | Shipped v0.1.0 baseline |
|---|---|
| Five Gul SOT documents | Required Specifications, Architecture Decision Records, Architecture, Roadmap, and this implementation memo, in the precedence order defined in Required Specifications §1 |
| Dolgorae transport | `internal/dolgoraev2` uses the daemon's verified local Unix domain socket over HTTP/1.1 with JSON, SSE for events, and binary artifact bodies. The legacy gRPC gateway and generated consumer packages are retired |
| Dolgorae lifecycle | The v2 manager discovers and probes the daemon and can start `dolgorae serve` detached. Gul stops its health poller on shutdown and leaves the daemon running |
| Gul application | The shared Go core and v2 engine project sessions, turns, Specialist Trees, Mailboxes, Roles and workspace changes. Gul serves the same checked React bundle to browsers and Wails |
| Gul delivery API | The shared authenticated HTTPS host serves Gul's generated ConnectRPC routes. Access to Dolgorae stays behind the host |
| Gul SQLite schema | Version 23 stores Gul-owned authentication, workspace attachments, push subscriptions, and v2 session and draft metadata |

Two off-roadmap Epics shipped in `v0.1.0` (`e50d36e`).

| Historical Epic | Commits included in the release |
|---|---|
| `EPIC-GUL-V2-001` | `747f3a5` added the v2 client and independent daemon manager. `0013abc` cut over the backend and retired the v0.1 contract. `fa52285` brought the frontend onto v2. `58be793` updated the offline checks and added opt-in v2 E2E |
| `EPIC-GUL-V2-002` | `f985aba` added workspace Role RPCs. `467ef42` added the four-tab UI. `3d54358` isolated Role writes and verified them. `af4d492` added SQLite v23, restored Web Push and Settings parity, and restored browser E2E coverage |

Earlier E0–E17 verification records retain the scope of the builds they tested.

## 3. Historical E0 assumption snapshot

This table records the earlier E0 design context, not current contract readiness.
Any Accepted, published, complete or Gate A/B wording in this historical table
refers only to that earlier scope. Sections 1.1 and 2 record the current state:
TASK-053 publication is complete at
`21aefe5b2a8dc6fb18a58338090348b23d2f0a4a`; E12-T1 has accepted that contract
boundary. Current product rules are in Required Specifications and ADR-0050/0051,
not these archived assumptions.

| ID | Historical assumption | Status at the recorded baseline |
|---|---|---|
| ASM-010 | Gul is a single-user, LLM-free remote operator interface. | Required Specifications; Accepted |
| ASM-011 | Dolgorae is the sole execution provider; the first-release product is its Orchestrated Session consumer profile. | ADR-0050; Approved Required State |
| ASM-012 | Dolgorae owns all Codex runtime, interaction, writer, policy, assurance, and recovery authority. | ADR-0023/0026; Accepted target |
| ASM-013 | Every Direct Session references one Dolgorae Run, not a Codex thread. | ADR-0024; Accepted target |
| ASM-014 | Gul owns UI, auth, FileService, presentation state, and client delivery. | Required Specifications; Accepted target |
| ASM-015 | Runtime Providers are trusted built-in out-of-process adapters. | ADR-0028; Accepted target |
| ASM-016 | Gorae is a future provider and is deferred from v0.1. | ADR-0030; Accepted target |
| ASM-017 | Local gRPC is the accepted production target, but an accepted pinned executable and Protobuf contract are required before provider implementation. | ADR-0043/E0-T7/E2-T0; contract published, executable unverified |
| ASM-018 | Gul never possesses an Operator capability; Controller reset is external and Gul performs only verified Controller adoption. | ADR-0027; Accepted target |
| ASM-019 | Runtime calls use a verified canonical workspace path; Runtime Workspace ID/digest only verifies identity. | ADR-0009; Accepted target |
| ASM-020 | Gul policy assigns one distinct Controller credential to each Direct Session/Run pair; this is not asserted as a universal Dolgorae invariant. | ADR-0035; Accepted target |
| ASM-021 | A threadless Run with `threadless_acquire_write=false` activates its first writer through SubmitTurn(WRITE); unsupported or unverified existing-thread transition uses CreateWriteContinuation. | ADR-0036/0044; Accepted target |
| ASM-022 | Observation reads (activity list, status, pending summaries, client-safe events and writer status) need no runtime capability, so state stays visible while a Controller binding is unhealthy. | Upstream contract observation; Unverified dependency |
| ASM-023 | One shared gRPC channel carries at most eight logical per-Run streams; all other Runs are polled within ten seconds. | ADR-0043, REQ-PROJ-012/013; Accepted target |
| ASM-024 | File freshness comes from a bounded host filesystem watcher, so no Gul feature requires the upstream operational event projection. | ADR-0038; Accepted target |
| ASM-025 | Gul locally creates exact-schema Controller carriers below Dolgorae's Gul carrier root, stores only logical keys, and revalidates the derived path before every authorized RPC; Dolgorae verifies/binds but does not create them. | ADR-0047; Accepted target |
| ASM-026 | Workspace registration works from a remote client through a host-configured root allowlist, so nothing except the shell itself depends on the desktop shell. | ADR-0039/0040; Accepted target |
| ASM-027 | Requirements carry a release tier, and release qualification requires every Task `Completed`; the single-active-task rule is retained. | ADR-0041; Accepted target |
| ASM-028 | A profile tool may use a trusted external broker for an independent subagent, but Gul receives only the parent-Turn result and owns no child activity, credential, lifecycle, or mutation surface. | REQ-DIRECT-015/ADR-0021; Accepted target |
| ASM-029 | Timeline and Artifact capabilities are required for v0.1; local history caches and artifact references are not runtime authority or filesystem paths. | ADR-0045; Accepted target |
| ASM-030 | `gul serve` and Gul.app share one user-wide core; Gul.app attaches to a verified existing headless core. | ADR-0046; Accepted target |
| ASM-031 | Machine CLI is explicit diagnostics/conformance only and is never a production fallback. | ADR-0043; Accepted target |
| ASM-032 | Gul owns socket-parent validation and path selection, while Dolgorae owns gateway singleton state, socket bind/chmod, stale proof/unlink, and cleanup. | ADR-0043; Accepted target |
| ASM-033 | The accepted public gRPC wire contract contains the complete semantic interface required by Gul; Gate A is closed at Dolgorae `85a8862f784cc57701751d81a9e03bf7c5722818`, and E0-T7's checked source pin, clients, maps, fixtures, and fake server close Gate B. | REQ-RUNTIME-022/Gates A-B; Gate B closed |
| ASM-034 | Dolgorae's event invalidation matrix is a mandatory minimum; Gul may add local invalidation but cannot omit a provider-required Run, Writer, Interaction, or timeline refresh. | ADR-0048/REQ-PROJ-018; Accepted target |
| ASM-035 | Mutation enablement requires fresh compatible Run, Writer, and Interaction ProjectionStamps plus a compatible timeline captured head. | ADR-0048/REQ-PROJ-019; Accepted target |
| ASM-036 | Crash-safe replay material is retained only for StartRun and CreateWriteContinuation; SubmitTurn prompts/images and protected Interaction input are never durably retained for replay. | ADR-0049/REQ-REC-011; Accepted target |
| ASM-037 | Unresolved `StartRun` and `CreateWriteContinuation` replay envelopes have a fixed 72-hour v0.1 maximum retention, configurable only downward; startup and at-least-six-hourly purge delete expired canonical material but preserve the non-secret attempt as `OutcomeUnknown`. | ADR-0049/REQ-REC-011; Accepted target |
| ASM-038 | Allocation replay stores role-tagged logical Controller references only: `StartRun` uses a destination credential-store key/Controller ID, while continuation uses separate source binding/Controller and destination credential-store/Controller references; absolute carrier paths and capabilities are never persisted. | ADR-0049/REQ-REC-011; Accepted target |

Superseded assumptions about one Gul-managed App Server, Session-to-thread mapping, local WriteLock, local App Server recovery and raw App Server request handling are retained only in Section 11 as historical context.

## 4. Historical external dependency observations

These observations are retained from the 2026-08-23 E0 inspection. They do not
describe today's producer checkout or satisfy the new consumer contract. In
particular, the earlier pre-implementation status and completeness claims below
must not be used to start E12 or certify v0.1.3 compatibility.

### 4.1 Dolgorae at the E0 snapshot

The source inspected for E0 was repository `git@github-irootkernel:irootkernel/dolgorae.git`, with clean accepted remote-main revision `85a8862f784cc57701751d81a9e03bf7c5722818` inspected on 2026-08-23. The local sibling `../dolgorae` is read-only context and its unrelated dirty/ahead state is not evidence. The accepted revision supplies the complete public RPC inventory, exact request/response types, typed Run/events, `RunConfigurationProjection`, typed Controller Interaction payload, Interaction byte limits, continuation required action, opaque-path handling, and normative event aggregate semantics required by Gul.

Architecture 6.4 records every semantic-to-RPC mapping including `RefreshRunSnapshot` → `RunService.GetRun`. Gate A is closed by the clean revision and deterministic checked-artifact evidence. The descriptor reproduces byte-for-byte with protoc 35.1 plus official Protobuf v32.1 commit `7fcfd66022455635fa29af92987cdc0967efd4f3`'s `google/protobuf/timestamp.proto` (SHA-256 `14052c6042c1dd2d0b50245f2812eaab6eaf82db0b6e8ce483eae527f73b6ee8`); Buf 1.66.1 lint passes. E0-T7/Gate B pins those sources and digests, generates Go/TypeScript clients, calls all 34 RPCs through a descriptor-derived fake server, and freezes 36-operation, 20-event, capability, identifier/enum, error/action, mutation, replay, convergence, limit, and unsupported-RPC policy evidence. E2-T0 separately pins a reproducible executable/release plus live evidence.

Upstream delivery status in the inspected snapshot remains pre-implementation: the tree contains documentation, protocol artifacts, and validator tooling but no product source. Gul's E2 vertical slice depends on the upstream runtime and the corrected public interface. Gate B fixtures are now checked locally, but provider implementation/live evidence still wait for an accepted compatible executable under E2-T0. This is concurrent development across two repositories, not a version-skew workaround.

The older CLI contract remains machine-checkable and supplies the exact closed-schema conformance baseline. It is not mechanically reinterpreted as gRPC. E0-T7 generates the gRPC inventory only from the revised accepted Protobuf artifacts, keeps a valid/invalid exact-schema CLI comparison fixture separate, and forbids production CLI fallback.

The later Dolgorae SOT revision standardizes a CLI-first brokered independent-
subagent composition while leaving MCP as a future thin adapter. Gul does not
consume that child CLI surface directly. Its only v0.1 obligation is to preserve
and render bounded tool/result material already present in the parent Run's safe
projection without creating child-owned domain or credential state.

The upstream project was comprehensively renamed from Gomchi to Dolgorae at commit `79950870963d5740ff08c59b8d92a8091a556488`. The current sibling checkout is `../dolgorae`; legacy checkout names are historical evidence only. This repository aligns its `gul` repository and checkout names with the authoritative Gul product identity. Directory names alone are still not identity evidence: scripts, bundle IDs, persistence directories, documentation scanners, and release artifacts must use explicit product and repository provenance.

### 4.2 Wails, ConnectRPC, Tailscale, and Git

The retained direction is Wails v3 with a Go core, generated ConnectRPC clients, one responsive frontend, Tailscale Serve to a loopback listener, and bounded read-only host Git operations. Versions and changed upstream behavior require E0-T8 verification before implementation.

## 5. Historical E0 dependency ledger

E12-T1 adopted the producer lock at Dolgorae TASK-053 completion commit
`21aefe5b2a8dc6fb18a58338090348b23d2f0a4a`. The live dependency and generated
lock paths now carry the E12 digests recorded in section 1.4. The E0 digests in
this historical table remain provenance records only and are not the contents
of those live paths.

Gate A's earlier source and checked-artifact digests are recorded below. E0-T7 records them in `contract/dependency-lock.json` (SHA-256 `c4f91aa3e2add1093880684e5c96fdbb6239aef6a85261a0adf6b585e2db8863`) and records every generated output in `contract/generated/generated-lock.json` (SHA-256 `8a6a614a3a08c585f9a62f74095a0237d47feefba802e2dfa3ce13be5fbe0bf6`).

| Historical dependency field | E0 recorded value, not the new consumer pin | Original evidence requirement | Original owner |
|---|---|---|---|
| Dolgorae SOT source | `git@github-irootkernel:irootkernel/dolgorae.git` remote `main` at `85a8862f784cc57701751d81a9e03bf7c5722818`; clean Gate A source | Pin with the Gul revision and reject source drift | E0-T7 |
| Dolgorae executable | Unset; E2-T0 waits for the exact released v0.1.3 artifact after TASK-026 and RC QA | Resolved absolute executable and provenance | E2-T0 |
| Dolgorae semantic version | Unset | Accepted release/version output | E2-T0 |
| Public gRPC proto/descriptor digest | Proto `bdb9916026f82725c1f0592a4d00a280dca43ef8fc968e3503cbf61059d09163`; descriptor `22e605dddc26c145ab6c682955fa4bfcf078b8356d38e94982e118b948965318` | Accepted protocol range, generated inventory, and pinned reproduction check | E0-T7/E2-T0 |
| Capability schema digest | `99393b430f014eec861cdba57258594f21cb65d2f3b1c9dfc23a3c0051e067e7` | Required capability/version/limit matrix | E0-T7 |
| Event projection/type digest | Typed event `oneof` is in the accepted descriptor; client policy `8f8563bd6265c2940805c107b756d198e3d168379f291e4a74202db557c4333e` | Exact invalidation map, cursor/replay/heartbeat/termination fixtures; Gul cap is eight streams | E0-T7/E2-T0 |
| Credential schema digest | `6e888023fa6f12964afbd2867832944307dc626cad3fe6c6bc517768ab98b84f` | Exact local-store fixtures | E0-T7/E2-T2 |
| Mutation registry digest | `d734044d2e1d8c814e36e803717d5f022e9497c87d2a8cf73285ee750d483a9b` | Mutation/idempotency/timeout/reconciliation matrix | E0-T7 |
| Error/action registry digest | `854a101e279950777b8989b0c314d745300fffa3ae499608a15ada236a62f256` | Exhaustive typed error and required-action mapping | E0-T7 |
| gRPC conformance digest | `c81e34927e37254f98400f2aa678aac912ec28e131c669829ab2ab2c50ac5cd6` | Generated fixture reproduction | E0-T7 |
| Verification index digest | `dca027e165b95010ab96b771ac6f957120a68316a7b7867dab71cbfb86123948` | Complete artifact membership check | E0-T7 |
| Machine CLI contract | Existing v1 JSON schemas only | Exact closed-schema diagnostic/conformance fixtures, never production fallback | E0-T7 |
| Binary digest/identity policy | Unset | ADR-backed identity/change handling | E2-T0 |
| Supported capability contract | Accepted artifacts include the complete method list and all required typed state, Run configuration, typed Interaction payload, Interaction limits, continuation action, timeline/artifact bounds, and opaque-path contract | Operations, IDs, typed projections, Interaction/action/limit contracts, exact event invalidation, replay policy, timeline/artifact bounds, and unsupported-RPC matrix | E0-T7/E2-T0 |
| Public transport | Accepted target: supervised local gRPC over private UDS | Pinned release/descriptor/lifecycle evidence; private, TCP, REST, and operator interfaces excluded | E0-T7/E2-T0 |
| Gul adapter version | Unset | Versioned adapter contract | E2-T1 |
| Last successful compatibility probe | None | Timestamp, environment, result, redacted evidence | E2-T1 |
| Go/Wails/Node/Bun/TypeScript/React | Host Go exactly `1.27.1`; Wails `>=3.0.0-beta.8` (`wails3`); Node `>=26.7.0`; Bun `>=1.4.2`; project TypeScript `7.0.2`; React/DOM `19.2.7` | `toolchain/versions.env`; exact Go and non-Go host minimum checks; exact project manifests; clean-host fixtures | E0-T8; ADR-0054 |
| Protobuf/Buf/ConnectRPC | Host Buf `>=1.66.1`; protoc `>=35.1`; project protoc-gen-go/protobuf-go `1.36.12`; connect-go/protoc-gen-connect-go `1.20.0`; Connect-ES/Web `2.1.2`; Protobuf-ES/protoc-gen-es `2.14.0`; historical protoc-gen-connect-es `1.7.0` | Host minimum checks; exact project manifests; Buf lint and generated-output drift checks | E0-T8; ADR-0054 |
| Host platform | macOS `>=14.0.0`, exact `arm64`; Git `>=2.39.0` | Minimum checks for macOS and Git; exact architecture check; no installation or mutation | E0-T8; ADR-0054 |
| SQLite driver/settings | modernc.org/sqlite `1.57.0`; WAL; foreign keys; `synchronous=FULL`; 5-second busy timeout; one writer and at most four read-only connections; immediate transactional sequence allocation; checkpoint plus `VACUUM INTO` backup | Accepted ADR-0017 and future E1-T4 fault/race/backup tests | E0-T8 |

## 6. Historical E0 decision register

This records decisions and questions at E0. It is not the current execution gate
list. The current contract-ready and released-provider gates are in the roadmap;
ADR-0050 resolves the new input/closure/scope decisions. Source-only SVG remains
the safe first-release default unless a later accepted ADR changes it.

| Decision | Status | Required action | Blocking scope |
|---|---|---|---|
| Dolgorae executable and live compatibility | Historical E0 contract evidence exists; the new immutable contract starts at TASK-053 and the exact release follows TASK-026 plus RC QA | Complete the pre-release Epic sequence through E14 before E2-T0 pins the released executable, lifecycle, version, binary identity, and smoke evidence. | E2-T0 release-gated; does not block pre-release work |
| Gorae release scope | Deferred by ADR-0030 | Explicit SOT/ADR approval required to enter v0.1. | Deferred epic |
| Local draft Direct Session behavior | Resolved by E3-T3 | No Gul draft before an accepted provider session; repeat binding reuses the Gul ID and preserves local presentation. | E3-T3 |
| SVG preview | ADR-0018 Accepted | Escaped source-only rendering is the first-release policy. | None |

No unresolved item is silently decided by this memo. Source-only SVG remains the safe fallback, and explicit refresh remains the Release-tier behavior beneath the Recommended-tier watcher.

Decisions closed in the historical E0 round: ADR-0017 selects modernc SQLite with bounded WAL concurrency, immediate transactional delivery-sequence allocation, and checkpointed `VACUUM INTO` backup. ADR-0043 assigns socket lifecycle ownership while retaining supervised local gRPC and diagnostic-only CLI; ADR-0044 requires the typed-state evaluator and threadless first-write flow; ADR-0045 requires timeline and Artifact capabilities; ADR-0046 selects one shared headless/desktop core; ADR-0047 assigns exact-schema credential creation/storage to Gul and verification/binding to Dolgorae. Gate A clean publication and reproduction are complete; E0-T7 supplies Gate B's checked consumer maps, replay/convergence fixtures, generated clients/fake server, and digest manifests, while executable/version evidence remains E2-T0 work.

## 7. Historical E0 risk register

The probabilities, producer status and mitigation owners below are historical,
not a fresh assessment. Current mitigation ownership follows E12/E13/E14/E2/E9
and the revised roadmap. Continuation-only scenarios are deferred with E4-T4; none of
these archived rows adds a first-release requirement.

| ID | Risk | Likelihood | Impact | Mitigation/owner |
|---|---|---:|---:|---|
| RISK-010 | Dolgorae public gRPC Protobuf or semantics change before Gul implementation. | High | High | Generate inventory/fake server, pin accepted descriptor/executable, enforce handshake and drift gates; E0-T7/E2-T0/E2-T1. |
| RISK-011 | Dolgorae is unavailable, busy, or incompatible. | Medium | High | Stale/disconnected projections, fail-closed mutations, recovery UX; E5. |
| RISK-012 | Controller capability leaks through storage, argv, environment, stdin, logs, events, Workspace paths, or browser contracts. | Medium | Critical | ADR-0047 exact-schema local store, logical keys, pre-invocation path revalidation, external reset plus verified adoption, canary scans; E2-T2/E9-T2. |
| RISK-013 | Supervised RPC server, socket, channel, or logical Run streams leak, collide, flap, or exceed host capacity. | Medium | High | Gul-parent/Dolgorae-socket ownership split, active-gateway refusal, five-per-minute restart rate, eight-stream cap, cancellation and 10-second polling; E2-T1/E4-T1. |
| RISK-015 | Upstream cursor and delivery sequence are conflated. | Medium | High | Distinct types and fields, replay/fault tests; E4/E5. |
| RISK-016 | Write continuation loses lineage, duplicates a destination, rotates credential identity after an ambiguous response, or mutates the source. | Medium | High | Persist key/credential identity, exact terminal Turn, source immutability, reconciliation tests; E4-T4/E5-T3. |
| RISK-017 | Provider state or stale UI is mistaken for Gul authorization and enables an invalid writer action. | Low | Critical | One exhaustive closed evaluator in every button and endpoint; no provider-authoritative allowed-actions list; E4-T3. |
| RISK-018 | Future Gorae scope contaminates Direct Session abstractions. | Medium | High | Typed RuntimeActivity variants and deferred epic; ADR-0030/0032. |
| RISK-019 | Wails v3 changes affect host delivery. | Medium | Medium | ADR-0039 keeps the core and loopback listener free of Wails and confines the shell to E1-T5, so churn no longer gates the graph; pin and smoke-test Wails; E0-T8/E1-T5. |
| RISK-020 | iOS PWA suspension loses event continuity. | High | Medium | Snapshot fallback, separate delivery replay, manual devices; E5/E7/E9. |
| RISK-021 | Verified filesystem root becomes stale or is replaced. | Medium | High | Revalidation, containment proof, fail closed; E3/E6. |
| RISK-022 | `.dolgorae` data leaks through symlink aliases, Markdown/images, or ancestor Git aggregation. | Medium | Critical | Fully resolved denial at every surface, negative tests, hard-link deployment prohibition; E6/E9. |
| RISK-023 | Dolgorae's retained `gomchi` checkout name, an upstream obsolete client name, or a mutable request in `prompt.md` is mistaken for current product identity or SOT. | Medium | High | ADR-0042 records identity history; promote accepted request changes into all five SOT documents; bind dependency evidence to URL/path/commit and check bundle, binary, persistence, docs, and release names; E0-T7/E0-T8/E9-T3. |
| RISK-024 | Dolgorae's implementation programme is unstarted, so Gul's sole provider does not exist as software and E2 through E5 cannot produce live evidence for an extended period. | High | High | Generate inventory and fakes from upstream checked artifacts, pin the commit pair, keep fake and live evidence classes distinct, and sequence work that does not need the executable; E0-T7/E2-T0. |
| RISK-025 | Gul offers Acquire before the first write on a threadless Run or mishandles unsupported transition. | Medium | High | ADR-0044 action matrix, explicit threadless Acquire rejection, first SubmitTurn(WRITE), and a typed unsupported-transition blocker; E4-T3. Future continuation remains with Deferred E4-T4. |
| RISK-026 | Wire decoding succeeds despite an unsupported API, missing capability, unknown required enum, or malformed typed error. | High | High | Handshake allowlist, generated-version decoders, required-capability matrix, typed blocker and drift checks; E0-T7/E2-T1/E9-T1. |
| RISK-027 | Protected interaction input supplied by the user leaks through the delivery journal, projection cache, logs, diagnostics, or browser storage. | Medium | Critical | Second-secret rules, one bounded ResolveInteraction body, no carrier/metadata/retry queue, state refresh after response loss, canary tests; E4-T2/E9-T2. |
| RISK-028 | Eight-stream saturation or a slow consumer hides a pending interaction or blocks mutations. | Medium | High | Deterministic priority/hysteresis, 10-second polling guarantee, bounded per-stream queues, unary isolation; E4-T1/E4-T2. |
| RISK-029 | Writer transfer through Release then Acquire loses the writer to a competing acquisition in the unowned window, and users read it as a Gul defect. | Medium | Medium | Present the unowned window explicitly, report the provider result, add no Gul-side queue or reservation; E4-T3. |
| RISK-030 | A Controller capability at rest on disk is read by another process, a backup, or a sync client because it is protected by file ownership and mode rather than the keychain. | Low | Critical | Dolgorae-owned Gul carrier subtree outside every Workspace/FileService path, owner-only modes, pre-invocation revalidation, documented backup guidance and exclusion from sync locations; accepted residual of ADR-0047; E2-T2/E9-T2/E9-T3. |
| RISK-031 | Allowlist-bounded registration browsing discloses host layout or resolves outside its roots through traversal, symlink, or case-alias probes. | Medium | High | Canonical resolution at load, containment proof per browse, one indistinguishable typed error for every outside-root outcome, provider-private denial, negative path fixtures; ADR-0040; E3-T1/E9-T2. |
| RISK-032 | Recommended-tier requirements silently become permanent omissions and v0.1 ships thinner than intended. | Medium | Medium | Tier changes require an accepted ADR and Roadmap change, the release gate demands a recorded disposition for every Recommended item, and each has a named Release-tier fallback; ADR-0041; E9-T3. |
| RISK-033 | Gul unlinks a stale, symlinked, foreign, or live socket, or the socket is remotely exposed. | Low | Critical | Gul never unlinks; Dolgorae owns stale proof/cleanup; Gul validates parent and resulting node, refuses active gateways, and prohibits TCP/Serve exposure; ADR-0043/E2-T1/E9-T2. |
| RISK-034 | A lost mutation response is retried without the exact original semantic request and creates a duplicate or conflicting operation. | Medium | Critical | Disable transparent retries; persist first-release crash-safe replay envelopes only for StartRun; keep SubmitTurn replay process-local; defer continuation replay to E4-T4; stable keys/credentials, semantic reconciliation, and outcome-unknown blocking; ADR-0049/E5-T3. |
| RISK-035 | Missing timeline or Artifact capability produces fabricated history or truncated success. | Medium | High | Required handshake capabilities, authoritative timeline merge, verified bounded artifact reads; E4-T5/E9-T1. |
| RISK-036 | Machine CLI silently becomes a divergent production fallback. | Medium | Critical | Separate adapter/DI graph, explicit diagnostic entrypoints, failure tests proving a gRPC blocker; ADR-0043/E9-T1. |
| RISK-037 | Gul implements against an unpinned revision or weakens a typed provider rule while adapting it. | High | Critical | Gate A/B require one clean regenerated checked set; exact typed field and event-invalidation inventory, fail-closed compatibility tests, and no diagnostic-string parsing; E0-T7/E4-T1/E4-T3. |
| RISK-038 | Workspace registration creates an ID bootstrap cycle or trusts a browser-supplied provider identity. | Medium | High | First InspectWorkspace has no expected ID; later calls use the stored returned ID; browser path/ID remains non-authoritative; E3-T1. |
| RISK-039 | Continuation response loss creates a second destination, loses canonical request material, or relies on a nonexistent lineage lookup. | Medium | Critical | Persist owner-only canonical replay envelope and same-principal credential first, exact-key replay, Controller-ID secondary lookup, delayed ReconcileRun, retention/cleanup tests; ADR-0049/E4-T4/E5-T3. |
| RISK-040 | Gul accepts the typed event variant but omits one of Dolgorae's required aggregate invalidations or combines incompatible projection revisions. | High | Critical | ADR-0048, exact generated event-invalidation map, per-aggregate ProjectionStamp storage, convergence gating, and descriptor/client-policy drift tests; E0-T7/E4-T1/E5-T2. |
| RISK-041 | Gul cannot reproduce an exact allocation request after restart, retains replay material indefinitely, or persists user prompts/secrets to make replay possible. | Medium | Critical | ADR-0049 first-release protected replay store for StartRun only, terminal-result deletion, fixed 72-hour maximum expiry, process-local SubmitTurn replay, no protected-response replay, deferred continuation replay in E4-T4, canary and crash tests; E1-T4/E5-T3. |

## 8. E0-T4 completion record

### E0-T4: Rebaseline the five Gul SOT documents

**Status:** `Completed`
**Started:** 2026-08-17

#### Objective

Replace the obsolete direct-Codex control-plane architecture with the Gul→Dolgorae Runtime Provider boundary while preserving historical traceability and Current State truth.

#### Required outputs

- Revised `required-specs.md`, `architecture.md`, `architecture-decision-records.md`, `roadmap.md`, and `implementation-memo.md`.
- Requirement, ADR, Roadmap, domain, persistence, and API disposition coverage.
- Revision summary and open-decision list inside the SOT set.
- Validation evidence for links, IDs, statuses, terminology, and credential boundaries.

#### Constraints

- Do not create production implementation.
- Do not promote any requirement to Current State.
- Do not modify files outside the five SOT documents for this Task.
- Preserve old IDs and meanings through explicit supersession rather than reuse.
- Treat the concrete RPC/type names in Architecture 6.4 as accepted contract input, but do not add generated code before E0-T7; do not claim live compatibility before E2-T0.

#### Current progress

The 2026-08-19 correction retains supervised local gRPC and the authenticated ConnectRPC browser boundary while aligning the SOT with the reviewed public interface. ADR-0047 replaces the old provider-created credential assumption; ADR-0043/0044 cover Dolgorae-owned socket cleanup and the corrected action set; ADR-0048/0049 now close aggregate convergence and operation-class replay persistence.

Required State now includes a caller-owned exact-schema credential store under the Dolgorae carrier root, bootstrap-safe InspectWorkspace and workspace-scoped `WorkspaceRef`, the complete concrete RPC/type map, provider-authoritative Run configuration, protected crash-safe StartRun/continuation replay envelopes, process-local-only SubmitTurn replay, receipt-based Interaction refresh, typed Controller Interaction mapping with an exact 8 MiB Gul safe-payload cap, one-shot protected input, exact upstream event invalidation plus per-aggregate ProjectionStamp convergence, distinct artifact wire/presentation bounds, protocol-zero handshake, explicit unsupported RPCs, and production `gul serve`. Machine CLI remains explicit diagnostics/conformance only.

Gate A is closed at clean upstream revision `85a8862f784cc57701751d81a9e03bf7c5722818`. All recorded artifact hashes match, Buf 1.66.1 lint and 96 JSON parses pass, and the descriptor reproduces byte-for-byte after pinning its previously implicit Protobuf v32.1 WKT source-info input. Gate B remains open for Gul consumer-map generation and pinning. E2-T0 owns the missing executable/live evidence, and no runtime requirement is promoted to Current State.

#### Exit sequence

1. Rerun the Section 9 and Section 9.1 gate pack against the local-gRPC documents; all earlier evidence predates this change.
2. Extend the gate pack to check ADR-0029/0034 supersession, 36-task DAG/owners, contiguous invariants, semantic/local-store/API agreement, socket ownership, exact event-invalidation parity, ProjectionStamp convergence, replay-envelope privacy/retention, lifecycle/stream/artifact bounds, forbidden production CLI fallback, and the canonical integration matrix.
3. Complete a fresh independent read-only review and move E0-T4 to `In Review` only when all blocking findings are closed.
4. Correct any blocking finding within the five SOT documents.
5. Complete only after review finds no blocking inconsistency.
6. Activate E0-T8 only in the reviewed completion transition; E0-T7 remains planned until E0-T8 completes.

## 9. Verification ledger

Rows dated before 2026-08-23 are historical. E0-T4 lifecycle evidence remains recorded; E0-T8 uses the 2026-08-23 command, fixture, SOT, and independent-review evidence below.

| Check | Command/approach | Result |
|---|---|---|
| Markdown links | Local Markdown-link scan; no unresolved local targets | Passed 2026-08-19 corrective rerun |
| Requirement ID definitions | 182 Required State definitions; 182 unique; 4 Deferred definitions; no Deferred ID also appears in the Required ledger | Passed 2026-08-19 final-alignment rerun |
| Requirement family monotonicity | Every added ID exceeds the highest number ever used in its family; vacated draft IDs remain unused | Passed, post-review rerun |
| Requirement supersession | Former staged baseline contains 107 IDs; all 107 are covered by the migration appendix | Passed 2026-08-17 |
| Requirement ownership | Every Required owner label resolves to one of 36 Roadmap DAG tasks; Deferred owners resolve to `Deferred-Gorae` or `Deferred-Handoff` | Passed 2026-08-19 corrective rerun |
| Requirement ownership coverage | Only E0-T4, the documentation Task, owns no requirement | Passed 2026-08-19 corrective rerun |
| Release tier assignment | Four Recommended-tier IDs are named in Section 5 with a Release-tier fallback each; every other requirement is Release tier by default | Passed, post-review rerun |
| Product invariants | Invariants number contiguously 1 through 46 | Passed 2026-08-19 corrective rerun |
| ADR index/body | 54 index IDs and 54 body IDs/statuses match; ADR-0018 accepts source-only SVG and ADR-0054 defines the host-version policy | E6-T2 source review |
| Roadmap active Task | 36 executable Tasks plus retired E0-T9: all three E0 Tasks `Completed`, E2-T0 `Blocked`, and zero Active Tasks | Passed 2026-08-23 completion transition |
| Bootstrap pins | One data-only manifest records the exact Go version, minimum versions for other host tools, and exact project dependency and generator versions; manifest validation rejects missing or malformed authority | Passed `make test` 2026-09-22 |
| Clean-host and drift behavior | Minimum-version fixtures accept newer hosts and reject old or missing Wails; project validation and generation still reject pin or output drift | Passed fixture and current-host check 2026-09-22 |
| Standard commands | Serial `make test` invokes checked generation/drift validation, Go fake-server tests, TypeScript checking, SOT checks, and toolchain fixtures without rewriting tracked output | Passed 2026-08-23 E0-T7 candidate |
| Independent E0-T8 review | Full logic/maintainability/documentation/testing review plus logic/documentation lifecycle delta; complete coverage; CI pass; publication committed | Runs `r_01a02b4a-038b-74c8-950d-ab766eda7036` and `r_01a02b52-2423-79f2-9c3a-da129769792c`; zero findings |
| ADR gates in the DAG | Only unresolved ADRs appear as predecessors; ADR-0034 is superseded and accepted ADR-0047 owns credential storage | Passed 2026-08-19 corrective rerun |
| Roadmap status vocabulary and DAG | Every detailed Task has an allowed status and one acyclic predecessor row with known dependencies | Passed 2026-08-19 corrective rerun |
| Concrete RPC/type map | All 36 semantic operation rows resolve to an exact pinned RPC request/response type, local credential-store owner, or Gul projection owner; all 34 public RPCs are inventoried | Passed generated validation 2026-08-23 |
| Gate B source and generation | Dependency lock pins the exact Dolgorae revision and every imported source hash; generated lock covers 16 outputs; fresh generation is byte-identical | Passed `contract/check.sh` 2026-08-23 |
| Generated clients and fake server | Exact Go and TypeScript generators match the E0-T8 authority; a descriptor-derived ConnectRPC fake implements and is called through all seven services and 34 RPCs | Passed Go tests and TypeScript check 2026-08-23 |
| Consumer policy fixtures | Capability, identifiers/enums, error/action, mutation/no-retry, replay, convergence, 20-row invalidation, limits, optional-field, stream-end, unsupported-RPC, and separate Machine CLI valid/invalid cases are checked | Passed contract validator 2026-08-23 |
| Independent E0-T7 review | Full review identified derivation/test gaps; the final correction review confirmed all prior accepted findings closed and found no medium-or-higher defect. Its two low follow-ups (facade wording and streaming/handshake coverage) were corrected and re-tested after the review; the two-review budget is exhausted. | Runs `r_01a02b6d-83e7-72f0-91a0-bfcc9e2a0226` and `r_01a02b79-f303-785a-8600-c67caa4007f3`; diagnostic-only failed delta `r_01a02b79-3a1c-70a4-8176-3bba9893347f` has no publication authority |
| Port and API agreement | Semantic provider port excludes credential creation and unsupported passthrough; local credential-store, ConnectRPC APIs, closed actions/errors, timeline/artifact, and diagnostic-only CLI boundary agree | Passed documentation gate 2026-08-19 |
| Product terminology | Historical product names remain only in ADR-0042 and explicit implementation-memo provenance/risk text; Gul identity fields are present in all five documents | Passed 2026-08-19 final-alignment rerun |
| Product identity provenance | ADR-0042 records accepted identity history and `prompt.md`'s non-authoritative status; the dependency ledger identifies the current `../dolgorae` checkout and exact origin | Passed 2026-08-19 final-alignment rerun |
| Direct App Server ownership | Active text contains only prohibitions/delegation; ownership appears only in superseded history | Passed 2026-08-17 |
| Local writer authority | No active WriteLock aggregate/table/state machine; writer mutations delegate upstream | Passed 2026-08-17 |
| Codex thread fields | Thread/turn field names appear only in prohibition and migration context | Passed 2026-08-17 |
| SQLite authority | Logical schema contains only logical credential keys, Gul-owned state, non-authoritative caches, and non-secret operation attempts; no absolute socket/carrier path is ordinary data | Passed documentation gate 2026-08-19 |
| Credential leakage | APIs/data/invocation/diagnostics prohibit browser, metadata, SQLite plaintext, argv, environment, stdin, log, metric, trace, event, URL, cookie, and Workspace-path exposure | Passed documentation gate 2026-08-19 |
| Corrective contract scan | No active provider credential-creation RPC, Gul socket unlink, protected-input carrier, separate successor action, lineage lookup, free-form state authorization, or CLI fallback remains | Passed 2026-08-19; superseded/rejected/negative-test mentions retained explicitly |
| Positive invariants | LLM-free, caller-owned credentials, Dolgorae-owned socket cleanup, typed-projection blocking, supervised gRPC, no CLI fallback, no Operator, threadless first write, timeline/artifact authority, headless mode, and distinct sequencing are present | Passed 2026-08-19 |
| Integration matrix | 42 canonical cases plus Section 9.6's 32 final-interface cases cover the retained and final-alignment scenarios without claiming execution | Passed documentation coverage 2026-08-19; execution remains future work |
| Upstream checked-artifact reproduction | Accepted revision and nine artifact hashes match; Buf 1.66.1 lint and 96 JSON parses pass; protoc 35.1 plus Protobuf v32.1 WKT reproduces descriptor SHA-256 `22e605dddc26c145ab6c682955fa4bfcf078b8356d38e94982e118b948965318` byte-for-byte | Passed 2026-08-23 Gate A rerun |
| Diff hygiene | `git diff --check -- docs` plus untracked-file whitespace scan | Passed 2026-08-23 rerun |

### 9.1 Boundary gate pack

The current boundary pack must verify unique permanent requirement IDs and valid active and deferred owners; the dynamic acyclic DAG with at most one active Task; ADR index/body equality; concrete RPC/type and provider/local-store/API/error/action agreement; caller-owned credential schema/root/principal rules; Dolgorae-owned socket bind/unlink; bootstrap plus global Profile reads; provider-authoritative configuration; exact StartRun replay; deferred continuation exclusion; protected Interaction recovery and byte limits; typed event invalidation; no browser secret/path fields; no CLI fallback; threadless first write; bounded streams and independent cursors; complete Prompt History; aggregate/result reads and whole-session close; artifact bounds; headless/Tailscale/FileService boundaries; release tiers; and the canonical first-release integration matrix.

### 9.2 Prompt completion criteria

| # | Evidence | Result |
|---:|---|---|
| 1 | All five titles and identity fields use Gul consistently, and historical names appear only inside ADR-0042 as history. Mutable `prompt.md` revisions are promoted into the five SOT documents before they can govern implementation. | Pass |
| 2 | Product definition and invariant 1 are LLM-free. | Pass |
| 3 | ADR-0023 and active architecture prohibit App Server ownership. | Pass |
| 4 | Codex thread fields are prohibited outside migration history. | Pass |
| 5 | DirectSession maps one-to-one to a Dolgorae Run. | Pass |
| 6 | Dolgorae owns writer authority; no local lock aggregate exists. | Pass |
| 7 | Dolgorae owns interaction lifecycle; Gul presents/forwards only. | Pass |
| 8 | SQLite owns only Gul state, one checkpoint store, and non-authoritative cache. | Pass |
| 9 | Dolgorae is the sole v0.1 Direct Runtime Provider. | Pass |
| 10 | Controller capabilities are backend-only with a protected file/FD carrier. | Pass |
| 11 | Direct Interactive defaults, profile selection, Submit, interaction, writer, and lifecycle are represented. | Pass |
| 12 | Shared-readonly continuation creates a threadless dedicated Run and activates writing through the first write Turn without Acquire. | Pass |
| 13 | Gorae is a deferred trusted built-in out-of-process provider. | Pass |
| 14 | ADR-0031 prohibits bypassing Gorae authority. | Pass |
| 15 | Observation checkpoints and client delivery sequences are distinct. | Pass |
| 16 | Guarded read-only FileService remains in scope. | Pass |
| 18 | The 107-row requirement appendix and ADR migration matrix explicitly supersede obsolete artifacts. | Pass |
| 19 | No Task occupies the Active Task slot. | Pass |
| 20 | E1 and E1-T1 through E1-T5 are `Completed`, while later implementation tasks retain their roadmap state. | Pass |
| 21 | Current State records the reviewed core task evidence without promoting incomplete assembled-product requirements. | Pass |
| 22 | Cross-document IDs, owners, decisions, DAG, authority, and security gates agree. | Pass |

These twenty-two criteria come from the originating brief. The local-gRPC revision is additionally governed by the following acceptance map.

### 9.3 Local-gRPC acceptance map

| # | Authoritative answer location |
|---:|---|
| 1 | Architecture 6.1 and ADR-0043 define RPC supervision. |
| 2 | Architecture 6.1/13 and REQ-RUNTIME-016 define socket validation. |
| 3 | Architecture 6.2 and REQ-RUNTIME-003/014 define version/capability negotiation. |
| 4 | Architecture 5/6.3/6.4 identifies unary commands/snapshots, local credential operations, timeline, and artifact-chunk calls. |
| 5 | Architecture 5/6.5 identifies `WatchRunEvents` as server streaming. |
| 6 | ADR-0043 and REQ-PROJ-012 cap live Run streams at eight. |
| 7 | Architecture 6.5 and REQ-PROJ-013 guarantee non-live polling within ten seconds. |
| 8 | Architecture 6.5/10.3 and REQ-PROJ-014/015 define per-Run resume and snapshot repair. |
| 9 | ADR-0019, Architecture 10, and REQ-PROJ-002/016 separate sequencing domains. |
| 10 | Architecture 6.3 and REQ-DIRECT-018 disable transparent mutation retries and define per-operation policies. |
| 11 | Architecture 6.3/15 and REQ-REC-007/009 define outcome-unknown reconciliation. |
| 12 | ADR-0044, Architecture 6.6/8.4, and REQ-DIRECT-016 define threadless first write. |
| 13 | Architecture 8.4 and REQ-WRITER-003/008 restrict Acquire to eligible existing-thread Runs. |
| 14 | Architecture 6.6 and REQ-DIRECT-010/017 define CreateWriteContinuation. |
| 15 | ADR-0047, Architecture 7.5/8.6, and REQ-CTRL-002..013 define credential create/store/verify/adopt. |
| 16 | ADR-0045, Architecture 8.7, and REQ-DIRECT-008 define timeline reconstruction. |
| 17 | Architecture 8.3 and REQ-INTERACT-009..011 define enrichment, nullable expiry, and redaction. |
| 18 | ADR-0045, Architecture 8.8, and REQ-OUT-008..010 define artifact download and verification. |
| 19 | Architecture 9 and REQ-RUNTIME-021/REQ-API-007 define error mapping. |
| 20 | ADR-0046, Architecture 17, and REQ-HOST-008..010/REQ-NET-004 define headless remote operation. |
| 21 | ADR-0043, Architecture 6.1/15, and REQ-RUNTIME-019 define RPC gateway restart behavior. |
| 22 | ADR-0043 and REQ-RUNTIME-020 prohibit silent Machine CLI fallback because it would split mutation, credential, ordering, timeout, error, and history semantics. |
| 23 | Required Specifications invariants 5/6/35 and Architecture 3/11 separate Dolgorae authority from Gul presentation, authentication, delivery, operation coordination, and FileService state. |

### 9.4 Required local-gRPC integration matrix

1. Start the supervised Dolgorae RPC server on a private Unix socket.
2. Reject unsafe, symlinked, foreign-owned, permissive, workspace-controlled, and colliding socket paths.
3. Complete the version and required-capability handshake before enabling mutations.
4. Start a Run through unary gRPC.
5. Reconcile an ambiguous StartRun response without duplicating the Run.
6. Submit a read Turn.
7. Submit the first write Turn to a threadless Run without Acquire.
8. Reject explicit AcquireWriter on a threadless Run when `threadless_acquire_write=false`.
9. Watch multiple Runs over one shared channel.
10. Reconnect one failed Run stream without affecting other streams or unary calls.
11. Resume from the last validated upstream cursor, using snapshot repair when it is ahead of projection commit.
12. Distinguish stream transport loss from Run failure.
13. Handle slow-consumer termination without blocking mutations.
14. Refresh an authoritative snapshot after cursor uncertainty.
15. Create a shared-readonly write continuation.
16. Create a dedicated-reader write continuation when transition is unavailable or unverified.
17. Replay/reconcile continuation with the exact same idempotency key, request identity, destination credential, and source terminal Turn; use destination Controller ID only as secondary confirmation.
18. Detect a wrong Controller.
19. Adopt a reset Controller after host-controlled selection and side-effect-free verification.
20. Receive and resolve every supported Interaction kind, including nullable expiry and the required typed boolean `user_escalation_required`; reject a missing or wrongly typed escalation requirement.
21. Prove protected-input secrecy across storage, logs, metrics, traces, delivery, and browser state.
22. Download and verify a large final-response Artifact by length and digest.
23. Restore prompt and response history from the provider timeline.
24. Reject unsupported protocol/API versions and missing required capabilities.
25. Reject unknown required enum values according to the compatibility policy.
26. Preserve Gul delivery sequencing independently from Dolgorae cursors.
27. Restart the Dolgorae RPC gateway while durable Runs remain available.
28. Restart Gul and reconstruct snapshots, timeline, operations, and subscriptions.
29. Run `gul serve` without Wails and attach Gul.app to the verified existing core.
30. Reconnect iPad/iPhone clients after network loss and host sleep/wake.
31. Prove no socket path, Controller carrier/secret, private worker ID, or App Server detail appears in browser payloads.
32. Prove `.dolgorae/**` remains inaccessible through every FileService, Git, image, Markdown, and watcher surface.
33. Break or remove gRPC and prove production reports a compatibility blocker without invoking Machine CLI fallback.
34. Locally create an exact schema-v1 Controller credential and verify UUIDv7, stable installation/account identities, 32-byte capability, and unpadded base64url.
35. Enforce exclusive `0600` creation beneath `0700` parents, file/parent fsync, logical-key storage, and rejection of symlinked, replaced, foreign, non-regular, or out-of-root carriers.
36. Create a distinct same-principal continuation credential that preserves source kind, subject ID, and stable Gul instance ID independently; reject a changed instance even when subject ID matches, and preserve the exact destination identity across a lost-response replay.
37. Bootstrap InspectWorkspace without an expected workspace ID, then revalidate with the stored returned ID while rejecting browser-authoritative path/ID input.
38. Map the complete typed evaluator input contract and independently reject absent, unknown, or string-only Run lifecycle, thread presence, active Turn, pending Interaction, control mode, lane, writer, policy, profile capability/compatibility, transition, background, assurance, recovery state/required action, lineage, Controller health, ownership, unresolved-operation, and provider compatibility state.
39. Validate the accepted typed-Protobuf event form exhaustively, including projection stamp, identity, binding, monotonicity, and variant-specific invalidation.
40. Prove Dolgorae, not Gul, binds/chmods/unlinks the socket and that an existing gateway yields `RpcServerAlreadyRunning` without attach or takeover.
41. Map `WriteContinuationControllerInvalid`, `RpcServerAlreadyRunning`, and every required action from typed details without parsing human text.
42. Exhaustively vary threadless/existing-thread, active/idle Turn, pending/no Interaction, every control mode, profile compatibility, required recovery action, and verified/missing lineage; acquire writer authority only for an eligible existing-thread dedicated Run and reject unsupported, unverified, conflicting, recovery-required, outcome-unknown, or lineage-uncertain variants through the same closed evaluator used by UI and endpoints.

### 9.5 2026-08-19 corrective acceptance map

| # | Required evidence and current disposition |
|---:|---|
| 1 | Architecture 6.4.1 records the checked E12 first-release operation set with exact RPC or Gul owner, prerequisites, retry, reconciliation, projection, capability, and verification fields. The generated map verifies 31 semantic operations against the accepted descriptor or explicit Gul ownership. |
| 2 | Runtime Provider no longer contains `CreateControllerCredential`; ADR-0047 assigns creation to Gul. |
| 3 | ADR-0047 and REQ-CTRL-002/012 define exact local credential creation under the Dolgorae carrier root. |
| 4 | REQ-CTRL-013 defines distinct same-principal continuation credentials and independently preserves source kind, subject ID, and stable Gul instance ID. |
| 5 | REQ-WS-007 removes the workspace-ID bootstrap cycle. |
| 6 | REQ-RUNTIME-022 and ADR-0044 prohibit free-form state parsing. |
| 7 | REQ-RUNTIME-022/REQ-WRITER-008 retain independent typed evaluator inputs and narrow Gate A to clean publication of the candidate Interaction/configuration/action/limit contract; Gate B performs Gul pinning. |
| 8 | REQ-DIRECT-016 retains `SubmitTurn(WRITE)` as threadless first-write activation. |
| 9 | REQ-DIRECT-017 requires exact same-key/request replay after continuation response loss. |
| 10 | Architecture 6.3 and REQ-DIRECT-017 contain no lineage lookup operation. |
| 11 | ADR-0043 and REQ-RUNTIME-016 assign bind/chmod/stale cleanup/unlink to Dolgorae. |
| 12 | REQ-INTERACT-010 uses one bounded RPC body with no carrier or automatic replay. |
| 13 | ADR-0037 and REQ-PROJ-016 pin typed Protobuf Run events plus exhaustive invalidation rules; checked JSON is not used for v1 events. |
| 14 | REQ-INTERACT-009 pins the candidate typed Controller Interaction oneof and per-kind allowlists. |
| 15 | ADR-0045 and REQ-DIRECT-008 retain provider-backed timeline reconstruction. |
| 16 | ADR-0045 and REQ-OUT-008..010 retain required Artifact access. |
| 17 | REQ-RUNTIME-021/REQ-API-006/007 require typed error/action mapping without diagnostic-text parsing. |
| 18 | The accepted Gate A revision contains every requested semantic addition and its checked artifact set has matching pinned digests and a byte-identical descriptor reproduction recipe. |
| 19 | E0-T7 supplies descriptor-generated clients, an all-RPC fake provider, and checked compatibility/policy fixtures without a production provider or CLI fallback. |
| 20 | REQ-RUNTIME-020 and matrix case 33 prove production refuses incompatible gRPC without CLI fallback. |

### 9.6 Final interface-alignment test map

These cases are normative future acceptance owned by the Roadmap tasks named in the requirements; their presence here is not implementation evidence.

| # | Required case |
|---:|---|
| 1 | Every Gul semantic operation resolves to one exact accepted RPC/type pair or local/Gul owner. |
| 2 | The accepted operation map contains no unresolved RPC placeholder. |
| 3 | Initial `InspectWorkspace` omits expected Workspace ID; revalidation supplies the stored path and ID. |
| 4 | `ListProfiles` and `GetProfile` carry no `WorkspaceRef` and read the user-global Profile registry. |
| 5 | StartRun/GetRun configuration replaces Direct Session presentation state. |
| 6 | Exact same-key StartRun replay returns the original Run and Controller binding. |
| 7 | StartRun recovery never requires `GetRun` before a Run ID is known. |
| 8 | Optional continuation RPC presence does not create a first-release Gul route. |
| 9 | Shared-readonly or unsupported-transition write failure exposes a typed unsupported blocker, not source write resubmission. |
| 10 | A threadless dedicated Run exposes first `SubmitTurn(WRITE)`, not Acquire. |
| 11 | Protected Interaction response bytes are absent from every durable and diagnostic surface. |
| 12 | Lost protected-response results reconcile without automatic secret replay. |
| 13 | Controller Interaction kind/payload mismatch and unknown variants fail closed. |
| 14 | Each typed Interaction variant exposes only its permitted card fields. |
| 15 | Provider and Gul Interaction request/payload bounds combine with `min`. |
| 16 | Provider inline wire bounds and Gul's 256 KiB browser threshold remain distinct. |
| 17 | `RUN_TERMINAL` completes final processing without endless reconnect. |
| 18 | `SERVER_SHUTDOWN` resumes each live Run from its committed upstream cursor. |
| 19 | Partial Writer events cannot enable mutation before the required Run refresh. |
| 20 | Upstream cursor and Gul delivery sequence remain independent across reconnect. |
| 21 | The nine consumer-profile methods unavailable until later tasks have no passthrough route. |
| 22 | Descriptor, registry, or required capability drift blocks production startup. |
| 23 | Production failure never falls back to Machine CLI. |
| 24 | Every Dolgorae durable event variant produces exactly the provider-required Run, Writer, Interaction, or timeline invalidation; Gul-local FileService/profile effects are additive only. |
| 25 | Run, Writer, and Interaction caches retain complete ProjectionStamps and timeline retains captured head; an event invalidation cannot be cleared by an older or incompatible snapshot. |
| 26 | A partial event can immediately disable an action but cannot enable it until every required aggregate stamp converges. |
| 27 | StartRun survives Gul process loss by reusing the same protected canonical replay envelope, key, Controller identity, and carrier. |
| 28 | CloseRun response loss is reconciled through `GetOrchestratedSession` with stable operation correlation and no automatic resubmission. |
| 29 | SubmitTurn exact replay is possible only while the original request remains in memory; after restart no prompt/image is persisted or automatically replayed and unresolved acceptance remains `OutcomeUnknown`. |
| 30 | ResolveInteraction response bytes are never retained, and a lost result is reconciled without secret replay. |
| 31 | Incoming Controller safe payloads enforce `min(provider limit, 8 MiB)` and outgoing protected responses enforce `min(provider limit, 64 KiB)`. |
| 32 | The clean Dolgorae revision reproduces all pinned proto, descriptor, capability, credential, mutation, error/action, client-policy, and conformance digests before Gate B closes. |

## 10. Standard command contract

The root Makefile defines a two-cadence, zero-duplication command facade aligned 1:1 with `.gaori/tester.yaml` (14 commands; parent `timeout_sec` ceilings >= sequential child sums). The frontend targets (`generate-frontend`, `frontend-check`) build or check the tracked bundle. The API targets (`generate-api`, `api-check`) regenerate or check the Gul API outputs. The check targets detect drift without rewriting checked outputs.

- **Routine gate (`make test`):** Runs `test-prepare` -> `test-unit` -> `test-int` -> `test-e2e` (`test-e2e-system` -> `test-e2e-ui`) on separate sequential recipe lines (safe under `make -j`). Every static check, package tier, and toolchain check executes at most once:
  - `test-prepare` runs a single full `toolchain-check.sh`, checks local `node_modules` presence (no unconditional network downloads), shell syntax, `check-go.sh`, structured manifest/build-contract/frontend-boundary validators, `check-sot.sh`, `test-sot.mjs`, `check-scenarios.mjs`, `git diff --check`, `api-command.mjs check`, `bun run typecheck`, `check-bundle.mjs`, and `./internal/archtest`.
  - `test-unit` runs routine script/runner unit tests (including `frontend/browser/test_harness_artifacts.py`), in-process `bun run test`, and the 18-package Go unit tier + `-tags release ./cmd/gul` through `scripts/run-hermetic-go-test.sh` (skipping `^TestDeploy(Unit|Int)_`).
  - `test-int` runs the 15-package Go integration tier through `scripts/run-hermetic-go-test.sh` (skipping `^TestDeploy(Unit|Int)_`).
  - `test-e2e` runs `test-e2e-system` (core native `WKWebView` + compiled `gul` CLI smoke) followed by `test-e2e-ui` (pre-built `GUL_E2E_BIN_DIR` real-host Chromium campaigns `e2e/run.py` [`S1..S10`] + `verify-library-shell.py --mode routine`).
- **Closeout / release gate (`make test-deploy`):** Self-contained with zero routine test-tier re-execution and zero external `.producer-packets` or live LLM accounts required. Runs `test-deploy-unit` -> `test-deploy-int` -> `test-deploy-e2e` (`test-deploy-e2e-system` -> `test-deploy-e2e-ui`) sequentially. (`make app` invokes `scripts/package-app.sh`, which runs `toolchain-check.sh --go-only` and `make frontend-check` as intentional pre-packaging release-bundle guards.)
- **Standalone aliases** (never invoked inside `make test` or `make test-deploy`): `check`, `test-sot`, `test-ui`, `test-library-shell`, `test-desktop-webview`, and `test-serial`.
- **Manual opt-in external-producer / live-account campaigns:** `GUL_E*_*`, `GUL_K*_*`, `GUL_HAERYONG_*`, `GUL_INIT0*_*`, and `GUL_LIVE_*` suites remain standalone explicit opt-in commands scrubbed by `scripts/run-hermetic-go-test.sh`.

The documentation gates are `bash scripts/check-sot.sh` and `node scripts/test-sot.mjs` (both executed inside `test-prepare`).

The current host check requires Go exactly `1.27.1`, requires architecture to
match `arm64` exactly, and reports Wails, Node, Bun, Buf, protoc, Git, and macOS
against minimum versions. It does not inspect PATH copies of project
generators. Project Go and Bun manifests provide the exact generator and library
pins, while contract generation proves that their output remains reproducible.
Missing-command and below-minimum fixtures prove fail-closed diagnostics. The
checker does not install or silently substitute tools.

### E0-T8 completion record

E0-T8 completed on 2026-08-23 after serial tests and independent review. It promotes REQ-HOST-005 for the bootstrap pin/reporting surface and accepts ADR-0017. ADR-0054 keeps Go exactly pinned, changes other host executable checks to minimum versions, and leaves exact project pins and generated-output validation intact. The accepted artifacts are `toolchain/versions.env`, the root Make facade, `TESTING.md`, and the read-only scripts under `scripts/`. This promotion proves the bootstrap contract only; no product runtime behavior is claimed.

### E0-T7 completion record

E0-T7 completed on 2026-08-23 with Dolgorae revision `85a8862f784cc57701751d81a9e03bf7c5722818`, dependency-lock SHA-256 `c4f91aa3e2add1093880684e5c96fdbb6239aef6a85261a0adf6b585e2db8863`, generated-lock SHA-256 `8a6a614a3a08c585f9a62f74095a0237d47feefba802e2dfa3ce13be5fbe0bf6`, generated clients, and a fake server covering the historical 34-RPC descriptor. E12-T1 later replaced the live lock and generated paths, so those paths are not evidence bytes for the E0 pin. The historical completion promotes REQ-RUNTIME-011 and REQ-RUNTIME-022 within its original contract/tooling scope only; E2-T0 still owns the compatible executable and live smoke boundary.

## 11. Superseded design note

The initial documentation assumed Gul would manage one Codex App Server, map Session to thread, store Turn/interaction state and a persistent workspace writer lock in SQLite, filter raw App Server events, manage background-process safety, and reconcile App Server state after failure. ADR-0004 through ADR-0008, ADR-0010, and ADR-0016 preserve that history as Superseded. None of those assumptions may guide production work.

## 12. Handoff

E12, E1, E13, E3, E4, E5, E6, E7 and E8 are complete. E8-T1/T2/T3
are accepted within their account/password, authenticated route and isolated
host/delivery scopes. E14-T1 assembled fake-provider acceptance is complete.
E14 is Completed; E2-T0 follows after the Provider released gate. The
TASK-053 consumer lock and generated contract tooling remain authoritative. E6 provides guarded local FileService
inspection, bounded preview, refresh and Git review over E3's saved Workspace
attachment. E2-T3 retains the Submit-image handoff and final REQ-FILE-015
acceptance. E2-T0 remains blocked on an accepted compatible Dolgorae executable
and live smoke evidence. No product route or live-provider behavior is activated
automatically.

### E8-T3 authenticated host implementation (2026-09-30)

`internal/host` owns one core, protected SQLite and certificate state, a stable
owner lock and the shared loopback HTTPS listener. The fixed port never falls
back after collision. The desktop verifies the held lock, private owner record,
TLS leaf and a fresh challenge before opening the Wails view; a second headless
invocation stops with an already-running result. Closing an attached desktop
window leaves the headless owner running. A failed owned lifecycle stop retains
the lock until retry succeeds. Restart preserves the certificate and durable
account/session state; it does not silently replace an expired certificate.

The local native exchange has separate private host authority. Ordinary local
or remote HTTP requests cannot mint setup grants. Wails pins the exact loopback
leaf and adds the setup permission at document start only in its verified main
frame. The frontend consumes and deletes that field. Password setup, login,
logout and feature calls use the existing shared authentication boundary.

The default checked entry now starts same-origin authentication and typed
operator clients. Missing runtime services remain unavailable. The production
host never chooses a scenario fake or the Machine CLI. Full feature assembly
and released-provider qualification remain E14 and E2/E9 responsibilities.

PWA metadata, icons and a network-only service worker are included in the checked
bundle. The worker stores no responses. Refresh restores only a presentation tab;
authentication and selected Workspace/Session are read again from the server.
The browser handler admits only same-origin Connect, worker, manifest and image
resources under CSP, with explicit manifest and PNG content types.

Focused host race fixtures exercise real TLS account setup/login, forged native
requests, owner-record and certificate mismatch, stale ownership, port collision,
unsafe permissions and symlinks, lifecycle-stop failure and restart. The opt-in
real Wails/WebKit race check passes for the certificate pin and native field
across two same-origin navigations using an isolated probe. Chrome checks of the
actual host and checked entry pass login, safe refresh with fresh auth/navigation,
network-only storage, offline refusal and reconnect, logout and forged setup
denial. Chrome and the isolated host close successfully. Serial `make test` passes.
The separately approved installed-PWA check also passes actual installation,
standalone launch, safe tab refresh with fresh authentication/navigation,
network-only storage, logout and uninstall in a temporary Chrome profile. It
sets Chrome's app display mode explicitly and leaves no Gul app shim. Completion
source review now accepts the isolated host/delivery scope. These fixtures do not qualify live Tailscale,
launchd loading, system sleep, real providers or supported devices.

Completion review identified certificate-startup and CLI lifecycle coverage gaps.
Focused tests now reject expired and damaged certificate bytes without replacing
them, preserve a headless owner after attached-window close, drain a desktop-owned
host, and check dispatch and headless cancellation. Diagnostics no longer create a
missing state directory. Host, Serve and launchd share one tailnet endpoint parser;
invalid endpoints fail at startup. The misroute and Unix-socket fixture files are
valid JSON and reach policy validation. Tailscale completeness now requires the
checked 1.102.4 source revision and matching CLI/daemon versions. Other listener
failures retain their underlying cause rather than reporting a port collision,
and clean stop followed by wait returns no error. These corrections have completed corrected-target source assessment.

The E7-FB-002 entry-point follow-up is covered by a bounded isolated Bun test: all
public mounts reuse one React root, reject a changed or missing root, and carry
writer activity through the operator mount. The feedback entry is removed.
Global single-account rate windows retain the approved brute-force bound; origin
splitting would weaken that bound. Sustained deployed availability remains the
E8-FB-001 re-entry condition. Host composition and startup visibility follow-ups
are retained in the canonical deferred-feedback owner.

Direct inspection also found that post-start failure cleanup discarded a failed
core-stop result. That path now retains the lock and store until explicit Stop
succeeds, including when no HTTP server remains. The fixture refuses publication
of unsafe owner metadata, fails the first stop, blocks another owner, then permits
a verified restart after cleanup succeeds. Contract validation now tracks the
roadmap host state instead of requiring the retired unauthenticated-shell claim.

Authenticated FileService mounting also activated E6-FB-003 and E7-FB-001.
Connect transport fixtures now cover watcher setup cancellation and unavailable
setup/stream errors: cancellation has no DomainError, while unavailable delivery
carries SOURCE_UNAVAILABLE. A canceled-context handler test uses the real file
service. The unavailable-watcher fixtures inject explicit errors; they do not
claim a live watcher outage or provider qualification. FilePane now merges pages
by name within the current Workspace/directory, preserving order and replacing
metadata from overlapping entries. The real Chrome fixture injects an overlapping
continuation after a failed page, verifies one row per name, and retains the
stale-response and context-switch checks. Both feedback entries are removed.
E6-FB-002 retains its watcher-driven refresh re-entry condition. E7-FB-003 is
settled by direct browser assertions for delayed Prompt History original success
and failure after another selection or refresh; superseded responses cannot
replace the current original or restore an obsolete error.

The second completion review identified desktop signal handling, initial-load
failure, forwarded local-Host routing and a stale Current State summary. The
native window now receives cancellation, bounds initial loading to 30 seconds,
and returns from the AppKit event loop so Go reports errors and drains an owned
core. Isolated real Wails checks cover SIGTERM, trust-install failure before any
HTTPS request, an incomplete HTTPS load, blocked popup loading and two pinned
navigations. Host restart checks preserve a session cookie and password verification.

Qualified Tailscale Serve overwrites forwarding headers while retaining inbound
Host. The outer host gate denies a proxy-marked request claiming the local-only
Host; those headers grant no authority. A real isolated TLS proxy fixture proves
forged loopback Host/Origin cannot reach assets, auth or native bootstrap, with or
without a selected remote endpoint, while direct local access remains available.
The architecture summary now describes the mounted authenticated host and its
Gul database without promoting live-provider acceptance.

Boundary checks cover host, deployment, auth and the isolated browser Go helper;
auth retains its generated password-bounds dependency. Additional checks cover
writer response presence, overlapping file metadata and order, writable log
parents, unexpected listener failure, verified-owner tailnet diagnostics, and the
unavailable-runtime documentation boundary. Diagnose distinguishes missing state,
invalid input and unsafe existing state without creating directories. Concurrent
inspection can return a temporary 503; observer lock contention remains bounded
and fail closed under E8-FB-011. Corrected-target source review accepts this scope.

### E8-T3 scoped completion (2026-10-01)

Completion source assessment accepts the shared authenticated host, isolated
launchd/Serve packaging and checked browser/PWA delivery. The final confirmation
also verifies that the Current architecture consistently describes the mounted
File, presentation, Direct Session, Runtime, ClientEvent, WriterAction,
Interaction and Artifact handlers, and host-opened persistence. It preserves
the separate full-application and live-provider acceptance boundaries.

Ownership is published before HTTP serving, so a failed owner-record write
cannot admit a handler against persistence being closed. Failed lifecycle stop
retains the stable lock and store until retry succeeds; a direct account read
now verifies store retention during that interval. A deterministic hosted active
HTTP-handler drain assertion remains future regression coverage under E8-FB-013,
before drain-order changes or deployed upgrade/restart qualification.

Serial `make test`, focused host race tests and SOT negative fixtures pass.
The unchanged production bytes retain the actual Wails/WebKit pin, SIGTERM,
trust-failure, initial-load deadline and popup results, and the actual installed
Chrome PWA refresh, fresh authentication/navigation, logout and uninstall results.
File continuation checks cover first-seen order and latest metadata; Prompt
History checks cover delayed success and failure after selection or refresh.

REQ-HOST-007/009/010, REQ-NET-001..004 and REQ-UI-007 are promoted only within
these approved isolated host and delivery scopes. No live provider, launchd
loading, login/upgrade/sleep/wake drill, live Tailscale exposure or supported-device
qualification is inferred. Existing ADRs remain applicable without a new decision.
Canonical E8 feedback retains explicit future re-entry conditions; no current
correctness or acceptance work is deferred.

### E8 Epic closeout (2026-10-01)

The committed E8-T1/T2/T3 outcomes pass the whole-Epic requirement and seam
audit and the six-role completion source assessment. Accepted scope covers
REQ-AUTH-001..004, REQ-HOST-007/009/010, REQ-NET-001..004 and REQ-UI-007:
one protected account, authenticated sessions and feature routes, the shared
loopback HTTPS core, verified native attachment, isolated deployment packaging
and checked browser/PWA delivery.

Serial `make test` passes on the committed candidate. Separate native and
browser evidence covers Wails/WebKit pinning, process cancellation, trust and
load failures, popup denial, installed standalone PWA refresh with fresh
authentication/navigation, logout and uninstall. File continuation and Prompt
History race evidence covers the fired E6/E7 integration follow-ups.

All current acceptance criteria are met and every admitted Low disposition is
complete. Canonical feedback retains future re-entry conditions without
deferring current correctness. No release, installation, launchd loading, live
Tailscale exposure, real-provider or supported-device qualification is implied.
Full fake application acceptance remains E14-owned; released-provider and live
deployment qualification remain E2/E9-owned.

E8 is Completed, no Task is active, and E14-T1 is next. The shared consumer
dossier remains for E14, E2 and E9; only E8's roadmap link is replaced by its
canonical outcomes.

### E14-T1 assembled acceptance (2026-10-01)

The checked adapters now run together through the real shared host, authenticated
Connect routes and SQLite. The native shell and Chrome use the same checked
bundle. The requirement mapping below records assembled fake-provider
acceptance for the four E14-T1-owned requirements.

| Requirement | Implemented E14-T1 scope and evidence |
| --- | --- |
| REQ-HOST-001 | The real shared TLS listener, account/session boundary and SQLite operate without Wails or a real provider; `internal/host` tests also cover the unavailable-runtime production configuration. |
| REQ-HOST-002 | Chrome and isolated Wails/WebKit use the same checked bundle, authenticated Connect routes and host persistence. The native assembled check covers login, session selection, exact original and local file reading. |
| REQ-API-001 | Generated Auth, Runtime, Workspace, Direct Session, Artifact, Interaction, Writer, File, ClientEvent and Diagnostics services share the protection boundary. Direct Session adds bounded text Submit; Diagnostics returns only provider/persistence availability. |
| REQ-CONSUMER-004 | Real assembled HTTP and Chrome checks cover sequential read/write admission, distinct duplicate prompts, busy draft/rejection, approval during a waiting Turn, verified originals/results, restart, disconnect/reconnect, root-only aggregate close and safe local files. Unknown Submit survives restart without replay. |

The fake uses a real-time clock for fresh projections while retaining the
existing deterministic constructor for contract scenarios. It preserves one
Thread across sequential Turns, exact original bytes and distinct accepted
identities. First dedicated write publishes typed writer authority and verified
write policy. Waiting Interaction projections carry current revision/stamp and
terminal Turn events include their identity.

The assembled host creates checked adapters before core startup. Reconnect
reads raw provider snapshots to avoid a circular admission dependency; it checks
workspace/carrier authority, refreshes aggregate floors and joins observation
before store shutdown. Repeated provider loss publishes one invalidation until
recovery; failed persistence invalidation remains retryable. Sync reads have a
20-second cycle deadline. Pending-close UI reads refresh the projection without
sending another mutation.

Focused Go race checks and real Chrome/native checks pass. Serial `make test` also passes, including API/frontend/contract drift, foundation isolation and SOT checks. Gaori reports command exit 0; its degraded extractor does not change the passing command status. The first six-role static assessment found missing direct assertions for offline
mutation refusal, the WRITE effect and actual no-replay calls, plus a duplicated
Submit bound and unqualified phase/API wording. Corrections add provider-call
counters, typed writer assertions, cancellable subject-scoped binding lookup,
generated bound use and explicit E2-T3 extension ownership. The updated browser
campaign checks unknown draft retention, size feedback and automatic event
reconnection, and holds close pending through a poll interval. The corrected
focused race suites, complete Chrome campaign and actual native race suite pass.
The serial `make test` facade also passes, with degraded Gaori extraction recorded
separately. The second six-role assessment confirmed those corrections and identified a snapshot-required content catch-up gap, pre-attempt persistence misclassification and missing direct fake-authority regression assertions. The candidate now refreshes all content panels on rejoin, distinguishes typed persistence failure from unknown effects and tests startup policy, stable thread identity, WRITE retention, lane refusal and cross-run writer conflict. Focused checks also cover production Submit refusal, ambiguous binding lookup and online Diagnostics. The Chrome campaign holds rejoin across an actual result publication and verifies all three content reads resume. Revised contract comments and host timing descriptions match the assembly. Unchanged historical handler comments remain explicitly owned by E8-FB-012. The corrected focused Go race checks and full real Chrome campaign pass. Chrome verifies neutral pending-eligibility status, all three content reads after rejoin, missed-publication visibility and full result integrity. The actual native race suite also passes. Latest serial `make test` passes with command exit 0 and degraded Gaori extraction recorded separately. The third assessment confirmed the earlier corrections and found a gate closure between durable admission and provider dispatch could retain a never-dispatched Submit as unknown. The correction resolves fresh pending attempts as rejected, preserves prior unknown attempts during blocked recovery, propagates rejection-persistence failure and prevents durable rejection retries from appearing accepted. Focused race checks prove restart releases the rejected attempt's mutation slot, exact retries never dispatch, unknown recovery retains its possible prior effect and storage failure remains fail closed. Assembled checks also cover offline-start cleanup and actual JSON transport limits. The fourth six-role assessment confirmed the runtime corrections. Its documentary command attribution was corrected and checked locally; remaining independent Low observations retain their canonical future-work owners. A lifecycle negative fixture depended on the repository task remaining incomplete. The fixture now explicitly sets E14-T1 to Planned within its isolated copy, preserving the same premature-promotion rejection assertion across actual lifecycle transitions.
E14-T1 is Completed for the assembled fake-provider scope. Its completion
projection passed the required SOT and serial gates and the bounded correction
confirmation. E14 is Completed after whole-Epic validation and closeout;
real-provider and live deployment qualification remain E2/E9-owned.

| Remaining qualification | Canonical owner |
| --- | --- |
| Exact released executable and runtime capabilities, install identity and immutable version pin | E2-T0 |
| Public local gRPC/UDS permissions, dial/reconnect, no Machine CLI fallback | E2-T1 |
| Real Controller/carrier issuance and fixed-home credential validation | E2-T2 |
| Actual-provider authenticated session creation, sequential read/write, guarded image handoff, retained history/results/artifacts and Gul host restart | E2-T3 |
| Provider/Worker restart and mutation-loss fault campaigns | E9-T1 |
| Supported browser/device layouts and touch, live diagnostics/security, deployed authentication and stream revocation | E9-T1/T2 |
| Installed launchd login/upgrade/sleep/wake and actual Tailscale Serve exposure/reachability | E2/E9 deployment qualification |

The real provider and live runtime are absent from E14. Fake approval, mutation
and result evidence does not qualify those remaining boundaries. The shared
consumer dossier remains for E2 and E9 until their respective closeouts. Existing ADRs apply; this task introduces no installation or release
operation.

### E14 Epic closeout (2026-10-01)

E14 is Completed for the assembled authenticated application against explicit
stateful fakes. REQ-HOST-001/002, REQ-API-001 and REQ-CONSUMER-004 cover the shared
core, protected generated APIs, one browser/native bundle and integrated
history, approval, results, close, files and recovery behavior. The committed
implementation and its actual scoped checks support the whole-Epic acceptance;
released-provider qualification remains E2/E9-owned. Independent regression
coverage and diagnostic wording follow-ups are owned by E14-FB-001 through
E14-FB-015 in `deferred-feedback.md`, with explicit re-entry conditions.

No Task is active. E2-T0 is next after the Provider released gate. The shared
consumer dossier remains for E2/E9; E14's roadmap link now points to its
canonical outcomes. Live transport, credentials, session creation, image/effort
handoff, supported devices and deployment remain unqualified by this fake
acceptance. No installation or upstream publication is implied.

### E2 integration plan amendment (2026-10-02)

The approved E2 plan retains E2-T0 through E2-T3, their predecessors and
Post-release phase. E2-T0 covers published-artifact qualification, release
contract drift and an operation-specific capability admission matrix. E2-T1
implements that matrix in the real generated gRPC adapter and ordinary host
startup. E2-T2 supplies actual protected credential creation and verification;
E2-T3 proves authenticated session creation, sequential read/write, approval,
history, artifacts and whole-session close through Gul.

Acceptance now explicitly compares the credential schema ID with the pinned
schema's `$id` and distinguishes `reader_writer_access` output from lane and
write-intent inputs. These checks must resolve provider support without changing
advertised values. Source-tag diagnostics cannot satisfy the published-artifact
gate, and a successful handshake/read cannot establish write acceptance.
E9 retains fault, security, supported-device and deployment qualification.
Existing architecture decisions apply. All E2 Tasks remain Planned, no Task is
active, and implemented Current State is unchanged. This amendment authorizes
planning only; it does not qualify a provider, install a binary or implement a
Task. The shared consumer dossier continues to link to the roadmap's acceptance
details.

### E2-T0 release qualification (2026-10-02)

E2-T0 release qualification (2026-10-02): the published v0.1.3 source is
`07dc31331d03aae9ed7c0c862a0cbe8a5184024e`. The current dependency-lock SHA-256
is `223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a` and generated-lock SHA-256 is
`912c2e1b530efe176fdc5f953217f55c1812a77cbe5425ccb25965fb1130fbd6`. The earlier E12 pin remains historical evidence.
Actual production assembly, credentials and session actions remain E2-T1/T2/T3.

The published archive `dolgorae-v0.1.3-aarch64-apple-darwin.tar.gz` has SHA-256
`91fff11625ec546730d7bc18c68c51f5b367a6623700b09661a2b9589ce35bd2`; its executable
has SHA-256 `8154564ffaa3014bef235aed6a8cc0da017cdc1501267fa9c85aa927227bc824`.
The published release is stable, identifies the exact source above, and records
TASK-026 acceptance plus separate release-candidate QA. The installed binary
and neighboring dirty producer tree were not used for qualification.

The exact tag was exported into a separate temporary tree. With isolated HOME,
Cargo home and build target, `rustup run 1.97.1 cargo build --locked --bin dolgorae`
passed. Its binary SHA-256 is
`0e7ae137ba699eb63d67c4319839939513ca9b7a7476e6714ddeeabe26431d03` and its Machine
capabilities equal the published binary's snapshot. This is supplemental source
provenance; the source-built executable does not satisfy the release gate.

The opt-in published-artifact test checks the archive digest, copies the binary
into its private directory and verifies that copy before execution. It uses a
minimal child environment and generated public gRPC clients over a private Unix
socket in an isolated HOME/workspace. It passes version negotiation
with a protocol-zero handshake and fresh request UUIDs, negotiated ListProfiles,
27 required methods, feature parity, exact credential schema ID/version/digest,
dedicated/shared lane writer support, and typed unsupported-protocol refusal.
No Profile, carrier, account or live Codex runtime is configured by this test.
The fixture initializes its own home/workspace using the public CLI; production
operations retain the public-gRPC-only boundary.

Release inputs change descriptor metadata, error/action mapping, producer lock
and verification index. The additional frozen TASK-053 descriptor baseline is
imported and locked. Wire proto/descriptor, credential schema, consumer profile,
client and mutation policy bytes are unchanged. Regeneration adds SubmitTurn's
`SESSION_CLOSE_IN_PROGRESS` action mapping and the release-admission map.
`admission-policy.json` owns the operation conditions. Transport admission keeps
all 27 methods separate from conditional Writer actions, preserves false broad
flags, admits dedicated first WRITE with fresh typed guards, and refuses
threadless Acquire, shared-readonly WRITE and continuation. Existing-reader
transition remains blocked until the selected Profile proves supported.

E2-T1 must implement the admission policy in the production probe and transport;
E2-T2 owns carrier creation and verification. E2-T3 supplies action and assembled
browser acceptance against this published executable. Handshake/read evidence
alone supplies no live write acceptance. E9 keeps fault/security/device and
deployment qualification. Release notes are not enrolled. The shared dossier
remains for E2/E9. `make contract-check`, admission-policy negatives and the
serial `make test` facade passed. Corrected-target completion source review
confirms the release-qualification scope. E2-T0 is Completed; E2-T1 is next.

### E2-T1 production gateway and host integration (2026-10-02)

`internal/gateway` implements the frozen 27-method port with the generated
public local-gRPC clients. All clients share one Unix HTTP/2 transport. The
handshake uses protocol zero and the supported range; subsequent requests use
the negotiated protocol and a fresh UUID without modifying caller messages.
The probe compares the exact schema `$id` and digests and consumes the generated
operation admission matrix. The accepted event projection inventory must include
`MINIMAL`, which the observation adapter requests. Dedicated writer support stays
independent from
`reader_writer_access=false`; the selected Profile supplies transition support.
Threadless Acquire remains unavailable. Existing-reader Acquire requires
supported Profile transition, while a verified held writer can submit READ and
Release without it. Typed Submit close errors pass through
the wire adapter to the existing safe domain mapper. Unknown optional bytes are
discarded before projection use, while unknown typed enums and stale response
contexts block the call.
Observer `GetArtifact` and `ReadArtifactChunk` calls may omit the Controller;
the provider still decides artifact visibility. A supplied Controller always
passes the local carrier guard before dispatch.

The host singleton precedes provider work. Gul verifies a private executable
copy against the embedded published digest, creates protected runtime parents
below the selected user's cache and chooses an unused socket outside configured
and saved Workspace roots, comparing directory identities to reject physical
aliases on case-insensitive filesystems. It launches only `serve`, without a
shell. The provider owns socket bind, chmod, stale proof and unlink. A bounded serve
readiness envelope supplies safe failure codes; socket ownership and the gRPC
handshake decide admission. Source selection is rechecked at every later start.
Startup, shutdown and restart limits follow §6.1. Transient restart readiness or
transport failure retries within the same backoff and rolling budget. Semantic,
identity, socket and collision rejection remains terminal. An earlier failed
startup must settle its owned child before the next attempt.
Before E15-T3, initial startup failure left no restart monitor and reported zero automatic
restart attempts. After checking the qualified executable and protected runtime
directories, the operator restarts the Gul host to retry. The diagnostic view
also gives this recovery step when the restart budget is exhausted.
Coalesced reads have four
workers, 16 starts per second and a 250ms per-key floor in the E2-T1 implementation; mutations and streams
have independent eight-slot bounds. The transport retains no read-result cache.

Ordinary headless/native host startup assembles the completed services without
`Config.Assemble`. Missing or incompatible providers keep local authentication,
Workspace presentation and FileService available. A provider loss disables
runtime actions and does not mark durable Runs failed. Construction uses the
accepted handshake contract without another network probe; provider loss at
that boundary preserves local host services while live runtime gates stay closed.
The diagnostic API and
operator view expose health, release identity, unsafe socket cleanup and
independent capability flags.
Trusted executable, root and policy flags also survive launchd rendering.
Production never invokes a Machine CLI operation to bootstrap or replace RPCs.
The opt-in tests initialize only their private provider HOME/workspace, using
a private executable copy checked against the published digest before `init`.

Published-artifact qualification checks live startup, protocol/schema/feature
refusal, active-gateway collision, owned-child shutdown, crash re-handshake and
replacement rejection. Ordinary authenticated host tests cover actual profile
and diagnostic reads followed by transport loss, preserved local navigation/
files and rejected Submit. Offline transport fixtures cover request context
isolation, single-flight, cancellation, typed errors and optional-data handling.
Regression checks cover held-writer READ/Release without transition support,
transient restart recovery and budget/cancellation boundaries, transport versus
semantic handshake rejection, and authenticated local routes after actual
published-provider loss between handshake and service construction. Missing or
OPERATIONAL-only projection inventories are rejected in both isolated and actual
released-capability tests.
Serial `make test` and the published provider/gateway/host race checks passed.
The exact Rust-tag build remains supplemental T0 evidence. Real carrier creation
and session actions remain E2-T2/T3-owned; E9 keeps device/fault/security and
deployment acceptance. No installation or upstream publication is implied.

E2-T1 is Completed for the production gateway and host integration scope.
Real protected carriers and actual session-action qualification remain
E2-T2/T3-owned. E2 remains In Progress, with E2-T2 next.


### E2-T2 protected Controller carriers (2026-10-02)

`internal/controller` creates exclusive schema-v1 files beneath the fixed Gul
client/installation subtree of the advertised Dolgorae home root. It validates
schema ID/digest, carrier rules, owner/mode/type, every path component and the
released 4096-byte bound.
Root and optional launch properties require their exact schema names; unknown,
duplicate and case-varied properties are refused before struct decoding.
Installation ID is persistent local UUIDv7 metadata; account subject comes from
the sole locally configured account. Each new
Controller has a UUIDv7 ID and 32 crypto-random bytes encoded as canonical
unpadded base64url. Optional orchestration launch intent names the selected
preprovisioned Policy. Creation syncs the file, closes it, syncs the parent,
revalidates identity and only then registers its logical binding.

SQLite migration 10 adds public installation and credential metadata. It stores
logical filenames, public Controller identity/generation, installation and file
identity, health, allocation workspace/key and removal state. Capability material and absolute
carrier/socket paths are excluded. A registered credential cannot be retargeted
by a legacy reference upsert. New Direct Session bindings reject credential
reuse; same-Run rediscovery preserves the existing binding. StartRun permits
replay only with the same allocation workspace and key. Durable pending or
unknown allocation attempts and StartRun dispatch protect credentials from
unused-file removal. Removal reserves metadata and checks the moved file's
identity before unlinking; a replacement is preserved and rejected.

The shared gateway invokes carrier validation after transport capacity is
acquired, immediately before each protected generated RPC. Candidate-file
validation is available only for side-effect-free public `VerifyController`;
other calls require the registered identity/generation and pinned file. Missing,
changed, malformed, shared-linked or workspace-visible files produce a typed
carrier blocker. Native/headless startup wires this store into the production
runtime without fixture injection.

The trusted host adoption hook derives the account subject locally from a session
ID and logical filename. It checks the fresh parentless interactive Run and
public Controller principal before invoking public `VerifyController`. It
revalidates the selected file before closing readiness and replacing the exact
prior binding in a short SQLite transaction. Dependent projections are invalidated
atomically. Fresh Run including configuration/recovery, Writer, pending/Controller
Interactions, timeline and artifacts are read before the normal reconnect loop
can restore readiness. Pending Controller Interaction Cards are checked in the
common aggregate refresher; a failed Card stays blocking across repeated
synchronization and runtime reassembly until a checked read succeeds.
No browser path, credential payload, Operator operation,
Controller reset or Specialist credential is added.

Published v0.1.3 qualification uses the pinned archive/executable and the exact
release-source native fake app-server. The fixture preinitializes only a private
HOME/workspace and preprovisions its Profile/Policy through public CLI bootstrap.
Installed Codex 0.158.0 performs version/schema inspection only; model protocol
traffic goes to the native fake. Real public gRPC creates and verifies a Run,
adopts a matching protected credential and rejects a foreign Controller,
incorrect capability and generation. Local checks cover mode, symlink and file
replacement refusal. Cleanup closes only the fixture-owned Run; native fake
processes stop when their private fixture disappears.

Focused race checks cover strict JSON/schema and trusted identity, bounded reads,
unsafe roots, Workspace directory aliases and file types, reopen persistence and
SQLite secret/path canaries,
per-call validation after transport capacity, atomic adoption rollback/stale
binding refusal, distinct-session policy and removal/allocation exclusion.
Unregistered candidate tests isolate schema parsing from registered file pins.
Assembled checked providers verify Card failure after binding replacement,
repeated reconnect refusal, runtime reassembly and successful recovery; the
observation acknowledgement is a fixture in that focused regression.
Wrong-owner checking uses a stat fixture because the test user cannot change file
ownership. Durability ordering is implemented explicitly and checked by source
review and reopen tests; no power-loss durability drill is claimed.
Published-provider and related-package race checks passed, including the
allocation replay/reuse and replacement-race cases. Serial `make test` passed
with its required toolchain, generation drift, unit, integration and browser/native
gates. Its extractor reported degraded evidence with linker warnings; the child
exit was successful. E2-T2 is complete for its carrier/adoption scope. Its
completion assessment confirms all required outputs and the corrected schema,
Card-refresh and Current Architecture boundaries. E2 remains In Progress, with
E2-T3 next. E2-T3 retains authenticated production-host
session/action acceptance; E9 retains fault/security/device/deployment
qualification. The supplemental exact-tag Rust build is separate T0 diagnostic
evidence. No installed runtime or neighboring working tree is changed.

### E2-T3 published-provider qualification (2026-10-03)

The initial E2-T3 candidate passed the published v0.1.3 Go suite, complete Chrome
campaign and serial `make test` facade. Its first independent native Codex review
requested changes: two completion items were unmet and one remained unverified.
Corrected-target qualification and the second full native review pass. The
completion candidate marks E2-T3 Completed and clears the active slot; exact
final Goal approval and its planned completion commit remain pending. E2 remains
In Progress for whole-Epic audit. The shared E2/E9 dossier remains linked to both
consumers; no whole-Epic audit has run.

Published v0.1.3 and its matching immutable source tag remain unchanged. The
earlier blocker misclassified declared UNKNOWN/UNVERIFIED policy as a provider
defect. Gul now separates explicit best-effort request admission from verified
access presentation. READ, threadless first WRITE through SubmitTurn without
Acquire, and subsequent same-Run ACTIVE Writer WRITE retain independent
authentication, freshness, authority, assurance, quiescence and recovery guards.
Existing-reader acquisition still requires verified transition support. Release
accepts the published neutral ownerless workspace Writer projection and refreshes
the Run separately. Gul preserves policy facts, owner and generation, displays
`Policy unverified`, and does not automatically release a Writer on READ or
promise a read-only sandbox. Missing, malformed, unrecognized, failed,
transitioning, unsupported or higher-assurance policy remains closed.

The ordinary authenticated host uses generated public gRPC and protected root
carriers. Creation supplies parentless orchestration launch and a preprovisioned
Profile/Policy, requires the public aggregate, and retains exact retry labels
for StartRun recovery without duplicate allocation. Submit uses guarded private
image snapshots and validates effort. Image checks cover resolved provider-private
paths and nested aliases, copied bytes, owner-only modes, known refusals and
cleanup after authoritative settlement, including restart. Producer image
ordinals are zero-based; malformed, duplicate or skipped image metadata remains
rejected. Prompt History ordinals remain one-based.

A typed unsupported-choice refusal returns the launch form to Create without
allocating a Controller or StartRun attempt. Uncertain creation retains its
retry label and recovery action. Workspace inspection or binding-persistence
unavailability returns retry guidance for History; identity mismatches and
unsafe carriers still deny reads. Assembled checks cover confirmed closure,
host restart, a Workspace-only inspection outage and recovery of the same
prompt identities, originals and Specialist result without mutation replay.

A protected public-gRPC diagnostic confirmed that one root CloseRun with explicit
interrupt consent settles a resident Specialist while Primary is IDLE and
background execution is UNVERIFIED. The following public aggregate reported
ABORTED closure and one remaining member. Gul's former blanket refusal blocked that
request before dispatch. The candidate requires consent for that state and
retains fresh aggregate, Controller, capability, outcome and recovery guards.
Ordinary Submit, Acquire and Release remain blocked by unverified background.
The assembled browser campaign independently confirms root Close and subsequent
whole-aggregate settlement; the diagnostic alone is not Gul acceptance.

The native protocol fixture is installed before the shared Profile server starts,
so Primary and Specialist use the same scenario. Its absent-Thread probe still
returns `thread not found`. The previous startup order produced an empty
Specialist response. The earlier fixture also invoked `release_specialist`,
which the published worker slice rejected with `ORCHESTRATION_NOT_AVAILABLE`.
That unsupported operation was removed. The browser closes with the Specialist
still resident and leaves settlement to the provider Broker. These fixture
failures do not establish a released-provider defect.

The published Go suite verifies protected creation/recovery, sequential
submission, guarded refusals, Release, competing/shared-readonly WRITE refusal,
root close and retained history after host restart. It preserves CRLF originals
and distinct accepted IDs for separate same-text requests. The initial full Chrome
campaign checked 53 accepted prompt ordinals across pages, Korean/multiline and
large originals, waiting Interaction, guarded image/effort, a public Specialist
result with a digest/length-verified artifact larger than 1 MiB, retained drafts
and no automatic replay after an accepted Submit receipt is lost. It also tests
exact creation recovery, lost Close receipt, aggregate-confirmed resident close,
unrelated-session retention and history after restart.

Chrome sets and replaces the 40,000-line draft through the native textarea value
setter and a bubbling input event after checking that it is enabled and editable.
Submission uses the ordinary UI Send control and verifies exact native input,
retention and no replay. This method does not qualify interactive typing
performance. The host restarts after confirmed closure; ordinary Submit after
restart while background remains UNVERIFIED is outside the demonstrated sequence
and remains blocked.

Verification uses the exact published executable/archive from the pinned release
lock with isolated HOME, Workspace, carriers, UDS and Chrome profile. Codex
0.158.0 supplies version/schema inspection only; protocol/model behavior uses the
matching permitted native fake. The supplemental exact-tag build passed
`rustup run 1.97.1 cargo build --locked --bin dolgorae` in separate isolated
HOME/source/Cargo/target directories. Its binary is diagnostic only.

The focused evaluator/close tests, published Go suite and full Chrome campaign
exit 0 with no extracted failure. Serial `make test` exits 0; Gaori extraction is
degraded by linker warnings and remains separate from command status. Focused
SOT checks cover documentation changes after that serial gate. These checks
qualify the initial candidate; they do not settle the later review findings.
No T3 commit, install, push, Operator/child capability or live/device/deployment
qualification is claimed. Accepted Current State promotion remains pending.

The first T3 review found that root Close could bypass a same-Run Writer recovery
blocker, that REQ-DIRECT-005's Primary Interrupt execution was absent, and that
the published campaign had not reread public results/artifacts after Close and
host restart. All three findings are valid in the original task scope. Gate
success did not establish completion. The review used a fresh native Codex
`gpt-6.1-sol` reviewer with `high` effort; no backend check or native capture
assurance was supplied. Its single isolated-index `write-tree` call is a method
exception. Coordinator/reviewer readbacks preserved the logical frozen target,
source blobs, HEAD and empty shared index; raw isolated-index byte identity was
not attested.

The correction independently blocks Close when this root owns a Writer recovery
blocker, without blocking an unrelated root due to another Run's Writer. Primary
Interrupt now connects the authenticated API, ordinary host and checked UI to
one revision-fenced public RPC after explicit consent. It retains the whole
session. SQLite schema 12 stores the captured Turn and observation floor,
dispatch completion and the non-secret attempt identity; no tokenless replay
payload is stored. A repeated request reads the receipt even after restart.
A lost provider receipt remains unknown until fully fresh matching projections
and that exact Turn's terminal timeline record establish current state. That
settlement is distinct from an accepted Interrupt receipt and never advances
Turn state locally.

Focused checks passed for Close's owned/foreign Writer recovery distinction,
Interrupt consent/freshness/Controller/recovery/capability refusal, durable
accepted/unknown/pending receipts, restart without replay and exact terminal
correlation. A schema inventory assertion was updated for the new migration.
The browser campaign now includes busy Primary interruption with a lost browser
receipt, retained draft and whole session, no automatic retransmission across
Gul restart, and post-close/restart public result identity and digest/length-
verified artifact rereads. The first corrected browser diagnostic confirmed
Primary interruption and receipt-loss handling, then stopped because its extra
mid-session restart produced typed UNVERIFIED background and correctly blocked
later Submit. The campaign now checks session retention immediately after
Interrupt and performs its existing restart after confirmed Close. It does not
relax the background guard or qualify Submit after an unverified restart.
Pending-attempt observation checks local metadata first and performs provider
snapshot/timeline reads only for a finished unknown Interrupt. A no-pending
regression and related-package race checks pass. Browser eligibility waits use
bounded explicit refreshes; they never repeat a mutation to make state converge.
The corrected candidate passes related-package race checks, serial `make test`,
the published Go provider suite and the complete published-provider Chrome
campaign. The full campaign accepts 54 Primary prompts and one Specialist native
input, preserves the 40,000-line prompt at ordinal 52 and crosses the history page
boundary. It confirms one native Primary interrupt, retained session and draft,
no automatic retransmission, and the same public result identity, original and
fresh digest/length-verified multi-chunk artifact after confirmed Close and host
restart. The published executable and archive remain unchanged, and all 72
non-prose qualification inputs match their pre-campaign hashes. The serial gate
exits 0 with degraded extraction from linker warnings; extraction status is not
the command result. The second full independent native review confirms all
three original findings corrected, with no new finding and 15 met, zero unmet,
zero unverified and one not-applicable review subitem. It verifies the complete
original task, rather than only the corrections, and uses strictly read-only
Git/source reads. Its backend check is not provided; no CI, publication or native
capture assurance is inferred. The first review's method exception remains part
of the historical evidence.

The completion projection accepts the nine T3-owned requirements, including
REQ-FILE-015's final cross-surface image handoff, within the published-provider/
permitted-native-fake scope. It marks T3 Completed, leaves no active Task and
keeps E2 In Progress pending the committed whole-Epic audit and closeout. The
projection changes no implementation or qualification input. The shared dossier
and E9 live/provider-Worker fault/device/deployment boundaries remain intact.
Release notes are not enrolled; no promoted evidence, Low settlement, hardening
deferral, installation or publication applies. Exact final Goal approval and the
covered ordinary T3 completion commit remain pending.


### E2-T1 lifecycle-boundary remediation (2026-10-04)

The first whole-E2 static completion review found one missing original
acceptance proof under REQ-RUNTIME-017 and no confirmed code defect.
E2-T1 was reopened In Progress, reviewed In Review and is now Completed
at this correction checkpoint. The first whole-Epic
assessment remains consumed and incomplete; earlier member completion
records retain their historical scope. E2 remains In Progress until the
correction is reviewed and committed, followed by the complete Epic re-audit.

`internal/gateway/boundary_test.go` holds a public gRPC readiness response,
checks that product mutation is withheld, and exercises the five-second
readiness and startup-handshake deadlines. A stopped child of the unchanged
published v0.1.3 executable exercises the startup deadline while mutation
remains unavailable. A SIGTERM-resistant test child exercises real Stop,
unary cancellation within five seconds, the ten-second shutdown bound and
owned-child SIGKILL after grace expiry; another test process remains alive
and receives no termination signal. Every child has a private fixture HOME.
These are deliberate boundary fixtures, separate from successful lifecycle
checks and the supplemental exact-tag Rust build.

The fresh published-host race check also found that `PendingCreations`
called live Workspace revalidation. Provider loss therefore blocked the
local Direct Session list. The correction checks the stored subject-scoped
attachment before reading local labels. Creation and recovery mutations
retain live revalidation. SQLite regression coverage checks nonempty pending
labels without provider calls and rejects foreign subjects and missing
Workspaces. Both published-host loss cases now pass. This second gap belongs
to E2-T1's original host-loss/local-presentation acceptance.

The corrected gateway/core/host/composition race suite, serial `make test`
and complete published-provider Go suite pass. The serial command exits 0;
its linker warnings degrade output extraction and do not change that result.
The prior complete published-provider Chrome campaign remains evidence for
unchanged creation, input, history, Interrupt, result/artifact and Close flows;
this correction changes one local-label read and requalifies it through
actual published-host loss checks and the provider Go suite. It does not
claim a new complete Chrome campaign. The published artifact, contract pin,
gateway and checked frontend remain unchanged.

Independent correction review accepts all ten original T1 requirement IDs
and 35 compound criteria. Both gaps are corrected, with zero new findings
and zero required evidence gaps. The advisory static review uses retained
caller verification and provides no backend CI or publication assurance.
Exact final candidate acceptance and separate one-commit authorization remain
pending; the correction commit must precede the complete Epic re-audit.
E9 acceptance, installation and upstream publication remain outside this
correction.


### E2 epic closeout (2026-10-04)

E2-T0, E2-T1, E2-T2 and E2-T3 have completion commits `88a162c`, `f23c278`,
`24ab371` and `58412bb`. The reopened E2-T1 correction is committed as `dc090a3`.
The complete audit covers all 29 E2-owned requirements, 50 compound acceptance
parts and eight production integration seams. The second independent native
Codex whole-Epic review confirms the original scope. All criteria are met;
there are no unresolved findings or required evidence gaps.
Its backend check is not provided; the static report does not attest CI,
native capture or publication.

The first whole-Epic review found missing deliberate lifecycle boundary proof.
The owning T1 correction adds delayed readiness with mutations withheld,
stalled startup of the published child, bounded unary drain and termination
grace expiry with unrelated process preservation. A fresh published-host check
also exposed a local-list dependency on live Workspace inspection. The correction
reads saved subject-scoped attachment metadata for pending labels while creation
and recovery retain live revalidation. Fresh owner review accepted all ten T1
requirements and 35 compound parts. Both gaps are closed on the committed target. The first incomplete Epic
assessment and dated member checkpoints retain their historical scope.

The corrected gateway/core/host/composition race suite, serial `make test` and
complete published-provider Go suite pass. The serial command exits 0 with
failure extraction degraded by linker warnings. The prior complete authenticated
Chrome campaign remains evidence for unchanged creation, input, history,
Interrupt, result/artifact and Close flows. Of its 72 relevant non-prose inputs,
71 are identical; the changed local-label lookup is requalified by actual
published-host loss checks, the complete provider Go suite and a SQLite regression.
No new complete Chrome campaign is claimed. Published archive, executable,
immutable source and consumer lock hashes match. Focused SOT, lifecycle-negative
and link checks pass for this documentation closeout.

Qualification uses unchanged published Dolgorae v0.1.3 with permitted native
protocol fakes and isolated HOME, workspace, UDS, carriers and browser profile.
The exact-tag `rustup run 1.97.1 cargo build --locked --bin dolgorae` is
supplemental diagnostic evidence. Live Codex execution, broader provider/Worker
faults, security, supported devices and deployment qualification remain E9-owned.
Ordinary Submit after restart under UNVERIFIED background remains outside the
qualified sequence. The neighboring Dolgorae working tree and release are
preserved.

E2 is Completed with no active Task; E9-T1 is next. Only E2's roadmap link to
the shared dossier is removed; the dossier remains for E9. Release notes are not
enrolled. No promoted evidence, Low settlement or hardening deferral applies.
This closeout changes documentation and lifecycle records only. Installation,
push, release and live execution require their own authority.

### E15-T1 preservation preparation (2026-10-09)

Master approved execution of the E15 Epic plan from baseline
`9478b4bcbf25ceebf710f0e62d9e4fcb398a31fc`. The envelope delegates acceptance
and one completion commit per Task, and one commit per verified owned
correction group within the workflow's remediation budget. Final Epic
acceptance remains with Master. One additional, preverified documentation/tool
transition commit follows the accepted closeout commit and verified Podway
terminal disposition. Tagging, live data, app installation, real gateway,
Serve and cutover retain their separate approval boundaries. The dossier
records these exceptions; no Task completion grant has been consumed.

E15-T1 is In Progress. `scripts/backup-gul.sh` provides paired backup,
manifest verification and Gul-only restoration into a new scratch directory.
The helper copies raw SQLite DB/WAL files before invoking native `.backup`
on the private copy. It never opens live data through Gul storage or SQLite.
The resulting standalone databases preserve pending attempts. Copies of the
provider HOME's `.dolgorae/` and each workspace's `.dolgorae/` subtrees are
disaster-recovery material; `restore-data`
does not restore them. Private modes, carrier ID/hash/mode/owner records,
exclusive destinations and an idle-window check protect the backup boundary.

Ten isolated behavioral fixtures pass, including open WAL, closed WAL and
WAL without SHM; source bytes remain unchanged. They also exercise corruption,
unsafe paths, sockets, source changes, cleanup of owned partial output and
the CLI with quoted paths and redacted failures.
Serial `make test` passes through Gaori with process exit 0; failure extraction
is degraded. Focused SOT checks, the 48 negative SOT cases, Makefile fixtures,
shell syntax and whitespace checks pass. These are synthetic backup checks,
not evidence that the installed app's original sessions have been restored.

At that preparation checkpoint, live preservation, the first paired backup
and the provider-disabled legacy restore drill awaited operation-specific
approval. No legacy tag,
preserved installation, live/provider operation, staging, review or commit
has been performed for T1. The task cannot complete before these outputs
and its planned Mulgae review pass. Subsequent E15 Tasks remain Planned.

### E15-T1 verified preservation and restore drill (2026-10-09)

Master separately approved the exact tag, legacy-app copy, paired live backup
and provider-disabled scratch drill. `legacy/pre-rebuild` points to source
baseline `9478b4bcbf25ceebf710f0e62d9e4fcb398a31fc`. The preserved
`~/Applications/Gul-legacy.app` matches the source bundle's files and modes.
Its executable SHA-256 is
`d0c8ea830c6f11e488ef12c6d23de54541aaf51bcb6d2fb061e4b54c727fc338`.
The binary advertises source revision `c62705d` with modified sources; its
exact reproducible source mapping is not claimed. The source baseline builds
successfully with Go 1.27.1, and the preserved binary runs unchanged.

No original Gul process was running at the preservation checkpoint. The
recorded launch configuration uses the saved `terminal-conf` workspace root,
saved creation policy `gul-trial` and last local owner origin
`https://127.0.0.1:17423`. These inputs came from persisted metadata, not an
observed running argv. The scratch invocation explicitly selected a new data
directory, port `17425` and a nonexistent absolute provider executable.

The first paired package under `~/Backups/gul/` verifies against manifest
SHA-256 `7d0960b4c4ac192d5b286e6ee38fe7cbf439241b5b633bdc2a082719fb03a072`.
It contains schema-12 Gul data, the provider HOME's `.dolgorae/` subtree and
the saved workspace's `.dolgorae/` state and four matching private carrier records. The backup preserves one
`outcome_unknown` and three resolved attempts. That unknown attempt remains
unchanged; T1 does not reconcile it. The helper accepts current-user-owned
`0755` provider/workspace sources while producing private output, and rejects
other-user-writable sources without changing their modes. Eleven isolated
behavioral checks cover this boundary and the earlier backup failure cases.
Serial `make test` passes again on the preservation candidate with process
exit 0 and degraded failure extraction. The final Python version guard passes
the focused backup suite; SOT and whitespace checks also pass.

The coordinator observed the restored native legacy window and accessibility
tree at port `17425`: both `Session` and `Chat (recovered)` were listed with
the expected session identities. Provider-dependent surfaces were unavailable.
No password or authentication credential was entered or changed. Only Gul
data was restored; provider state and carriers were not restored. The original
paired source signatures remain identical, and the backup still verifies.
The owned scratch window and host were stopped after observation.

This is firsthand coordinator evidence for data restoration and local legacy
presentation, not real-provider, Turn, device or cutover qualification.
E15-T1 is In Review; its completion review and commit remain pending.

The backup helper now keeps SQLite dot commands independent of source filenames.
It snapshots under a fixed private name, checks that SQLite produced a database,
then copies to the original leaf name. Control-character filenames preserve their
tables and values in both backup and restoration. Carrier permissions are checked
before copying. Python's minimum version is part of the toolchain authority,
and the Makefile drift guard requires the backup suite and its prerequisites.

Twenty-one isolated checks and serial `make test` pass on this correction, with
process exit 0 and degraded failure extraction. A fresh paired package verifies
against manifest SHA-256
`31a764d81f45f416c0dd63d6a78dfebb904a6c75df70657618c9bea4bc05ae68`.
Its Gul-only restoration retains schema 12, both exact original session IDs,
one `outcome_unknown` attempt and three resolved attempts. The four carrier
records, original source signatures and preserved executable remain unchanged.
The native window observation above predates this correction; the repeated
restoration was checked through its owned SQLite copy. Native UI tooling was
unavailable for a second window observation.

The first static Mulgae assessment completed, but its reviewers could not read
the private live artifacts and left preservation and installed-data restoration
unverified. At that checkpoint, corrected-target assessment and an authorized
resolution of that evidence limit were still required; tests alone did not
resolve it.

Master selected Independent Review for the remaining E15 checkpoints. Its first
three-reviewer assessment accepted the supplied coordinator evidence for the
scoped preservation, restoration and pre-closeout checks, and identified three
backup safety gaps. SQLite now runs with a private HOME/configuration and an empty
initialization file. Every regular source file, including SHM, has a content
signature. Restoration revalidates its package before reporting success.
All three failures were reproduced with isolated fixtures before correction;
the expanded 24-check suite passes afterward.

A fresh paired package verifies against manifest SHA-256
`109be6214bcdb2f008de6ebacf8b9b9d6bcc4b320dc8053b76acc7d263bb6532`.
The coordinator repeated the provider-disabled native drill on that package's
Gul-only restoration and observed both `Session` and `Chat (recovered)` in the
window and accessibility tree. No credentials were entered or changed. The owned
window and host were stopped. All source contents and identities, including SHM,
remained unchanged through this new backup/drill window, as did the preserved
binary and four carrier records. Corrected-target Independent Review remains
pending; T1 remains In Review with no completion commit.

The next three-reviewer assessment identified two additional gaps: a missing or
header-damaged `gul.sqlite` could bypass the snapshot check, and fixture setup
failed when a mounted volume had no `tmp` parent. The helper now requires the
Gul database in both its source and verified package. Fixture setup prepares the
selected mounted-volume parent and removes only its unique child directory.
Both failures were reproduced before correction; the 27-check suite passes
afterward, including sealed-package rejection and preservation of neighboring
scratch data. The last authorized assessment is restricted to confirming these
corrections and their affected criteria. T1 remains In Review.
The mandatory serial `make test` also passes with the corrections. The current
helper verifies the latest paired package and restores a new Gul-only scratch
copy with the same two original session IDs, schema 12 and attempt state counts.
Original content/identity signatures, including SHM, and the preserved executable
remain unchanged. Native presentation evidence is retained from the preceding
drill; these added validation checks leave successful snapshot copying unchanged.

The final authorized three-reviewer remediation confirmation resolves both
frozen findings, reports no actionable correction regression and assesses every
scoped criterion as met. The coordinator accepts the exact T1 candidate under
Master's Epic delegation. The roadmap marks E15-T1 Completed at its ordinary
completion commit and selects E15-T2 next. There is no deferred finding or
release-note enrollment. This checkpoint establishes preservation and data
restoration, not live-provider, device, cutover or whole-Epic acceptance.

## E15-T2: Development isolation and bounded logging

Non-release commands now default to `Gul-dev` and port 17424. A compile-time
`release` build tag selects the previous production defaults. Before any state
access, development commands refuse the production directory, case/symlink
aliases, descendants and port 17423, including the port-0 defaulting path.
Isolated fixtures verify that all four command modes refuse a production
directory while its existing owner and private record remain intact. Plist
rendering selects the corresponding default data root, protected log paths and
agent label; the development label is separate from the production agent.

`internal/logging` owns five private 10 MiB files with a stable exclusive writer
lock. The host opens it only after acquiring its core lock. An attached desktop
does not reopen it; successful shutdown and startup failure close it after the
owned runtime settles. Startup failure is recorded before cleanup; a failed
cleanup retains both owners until a successful stop. Provider children receive a
linewise stderr writer that stores only fixed redacted events and flushes a final partial line at exit.
It retains no provider text, even for an arbitrarily long line. Logs therefore
omit the provider's message wording as well as tokens, paths, prompts and answers.

Focused race checks pass for defaults and guard aliases/ports, protected modes,
subprocess stderr canaries, concurrent rotation, large partial lines, unsafe and
oversized preexisting files, failure cleanup and host/log owner release. The
existing command path-error classification is retained. Task refinement and the
final English prose pass retain the scoped code and draft. The mandatory serial
`make test` passes, including both development and release command selections;
its extraction is degraded, so child exit status establishes execution success.
The release check has a Makefile deletion-mutation guard. The first Independent
Review found two integration gaps: unreachable development plist rendering and
failure-event omission when startup cleanup fails. Both are corrected, with
regression fixtures that fail on the preceding implementation and pass on the
correction. The first refreshed serial gate hit a timeout in an existing offline-host
login fixture. Two isolated repeats and the complete serial rerun pass.
The timeout is retained as an earlier failed check; its cause is not established.
The refreshed gate includes both command selections and reports child exit 0
with degraded extraction. The second Independent Review completes with three
fresh static reports, no findings and all C1..C4 criteria met. The target matches
before and after review; these endpoint checks do not establish immutable capture.
The coordinator accepts the exact T2 candidate under Master's Epic delegation,
including the checked lifecycle-only record delta and unenrolled release-note
decision. The ordinary completion commit records T2 as Completed and selects T3
next. No Low-only delta, hardening deferral or promoted evidence applies. There
is no real provider, production process, installation or Serve mutation evidence.


## E15-T3: Supervised recovery and auth-session budgets

M1.1 supervises initial transient failure, retries a missing executable every
60 seconds, and waits through a five-minute cooldown after exhausting the
rolling five-start window. Identity, protocol, socket and active-owner failures
remain terminal. The host initializer assembles checked runtime services after
accepted capabilities become available and publishes authenticated handlers
through the same browser boundary. Startup failure explicitly settles the
production lifecycle even when Core has already moved to Stopped; failed
settlement retains the host lock, persistence and logger for another stop.

Product readiness and creation gates read cached provider health. Supervisor
probes run every three seconds with a one-second deadline; existing background
synchronization retains bounded checks. Provider reads retain single-flight and
256 pending keys, use eight workers, and have neither the 16/s window nor the
250 ms floor. Mutations have four slots and streams six. Authenticated feature
budgets use auth session identity: reads refill at 30/s with burst 90, mutations
at 2/s with burst two, and streams are capped at three per auth session/twelve
total. Up to 256 hashed budgets expire after a minute without activity, except
active stream reservations. Login counts failed credentials only; authentication,
Origin, CSRF, revocation and concurrent-call guards remain in place.

Missing configured roots are skipped without renumbering surviving root IDs;
private, malformed and unsafe roots still fail closed. Each launched gateway
has a 0600 `owner.json`. Orphan settlement verifies the former host generation,
child UID/PID/start generation, pinned private image and exact serve arguments
before SIGTERM and any post-grace SIGKILL. An active owner or unverifiable record
is not displaced, and no provider socket is unlinked. Native subprocess fixtures
exercise this path with a test-only image digest; production always requires the
published digest. They do not qualify a real provider or live orphan operation.

Focused checks cover retry/cooldown, cached readiness and creation gates,
authenticated absence-to-runtime recovery, provider concurrency and immediate
sequential reads, auth-session read/mutation budgets, stream limits, failed-only
login counting, missing roots and orphan ownership. Earlier checks exposed
superseded probe/root/budget assertions, a host foundation-import violation and
a permissive fixture directory; those checks are retained and the corrections
are verified. The earlier complete serial gate passes. A refreshed gate found domain
acceptance fixtures sending mutations faster than the approved 2/s budget; their
explicit requests are now paced within that budget without automatic replay.
The refreshed mandatory serial gate passes with child exit 0 and degraded
extraction. The first three-agent Independent Review found a concurrent-login
failure-budget bypass and an early owned-child exit classified as terminal.
Login now serializes cancellable admission, the current failure-budget check,
password verification and failure accounting. A queued-login regression fails
on the previous code (24 checks) and passes with only five failed checks. An
owner-capture ESRCH becomes transient only after the owned child is reaped and
its directory safely cleaned; unsafe cleanup remains terminal. Native fixtures
cover both cases without unlinking a provider node. An injected host fixture
also verifies failed Core.Start, failed production settlement, retained ownership
and successful subsequent Stop. Focused race checks and the refreshed mandatory
serial gate pass; the gate returns child exit 0 with degraded extraction. The
second whole-unit Independent Review confirms those corrections and finds one
further ownership defect: Gateway.Stop discarded its retry state when child
settlement failed. Stop now retains that state through failed reap or cleanup.
Subsequent stops recheck the owned child and any retained provider node; Gul
does not unlink it. Two native Gateway.Stop regressions fail before the fix
and pass afterwards, covering cancelled settlement and unsafe cleanup. Gateway
and host race suites pass. The refreshed mandatory serial gate returns child
exit 0 with degraded extraction. The third whole-unit Independent Review
completes with three fresh static reports: all five criteria met and no findings.
All three prior defects and the failure-path verification gap are confirmed
resolved. Matching endpoint checks bind the review to the staged candidate
without claiming immutable capture. The completed lifecycle and record projection
is accepted under the Epic delegation; release notes are not enrolled.
No real provider, installation, Serve or device qualification is claimed.


## E15-T4 candidate: engine reads, schema 13 and minimal UI

E15-T3's completion commit is the committed predecessor. E15-T4 is In Review
under the approved sequential Epic envelope and Independent Review route.

The candidate adds `internal/provider` and `internal/engine`, retaining the
checked timeline/artifact validators during additive delivery. The adapter
validates all fifteen event variants and unknown values before retaining
bounded redacted activity; reasoning is a count, and provider diagnostics and
commands do not carry text into storage. Typed errors distinguish definitive
rejection, unknown outcome, exact-key retry classification and transport loss
without parsing status text or retrying a mutation.

One actor owns each session's resync, provider stream or scheduled poll. Reads
follow GetRun, forward timeline, cards and aggregate before watch. The six-stream
limit has independent ten-second overflow polling; idle sessions wait ten
minutes and closed sessions make no provider calls. Browser delivery follows
SQLite commit and uses a subject-scoped 1,000-event memory ring. A gap requests
resync while keeping displayed content. The authenticated read engine mounts
before the handshake and receives qualified ports after recovery.

Schema 13 adds read checkpoints/modes, content and redacted activity, metadata-only
submit attempts and a separate draft table. Each version upgrade first publishes
its own private consistent SQLite backup. A synthetic v12 golden fixture
preserves the original logical session/controller bindings and converts legacy
unknown submits to manual-only records. Conversation pages use numeric cursor
order, max 100 items and before/after bounds; originals are verified by length
and digest with a 64 MiB process cache. Closed retention is separate from the
last thirty turns of activity. Production startup refuses a fresh database
beside retained Gul carrier directories.

Generated v2 session, conversation and event reads share the existing account,
Origin, CSRF, expiry, revocation and finite request/stream budgets; v1 stays
mounted. The Korean read UI adds typed navigation, query state with retry zero,
newest-first paging, manual scroll anchoring, detached entry views, inert raw
HTML and allowlisted Markdown rendering with tree-based code highlighting.
Legacy tab persistence is removed under the first-UI browser-storage ban.
Checked assets retain CSP and use manifest ETags/precomputed gzip within the
200 KiB JS and 20 KiB CSS budgets. No external fonts or browser content storage
are used.

Initial focused checks found an omitted host import and outdated schema-conflict
fixture expectations; both are corrected. The initial full serial gate passed
with child exit 0 and degraded extraction. The refreshed mandatory gate includes
the bounded-history, read-mark, original-integrity and asset failure paths and
passes with child exit 0 (97,007 ms); extraction remains degraded. Focused race
checks also pass. Large histories commit in bounded batches while retaining the
event checkpoint for replay; a heartbeat gap reconnects without skipping events.
The original reader verifies length, digest and UTF-8 before caching, denies a
foreign subject and clears retained bytes. Carrier-refusal fixtures leave their
marker unchanged; asset checks cover gzip refusal, representation-specific ETags,
conditional requests and HEAD.

The storage code from the committed schema-12 predecessor refuses the actual
synthetic upgraded schema-13 image and reopens the preserved v12 fixture with its
original binding. This does not launch or qualify the preserved legacy app.
An isolated HTTPS development proxy serves the UI, forwards an authorized
loopback request with verified upstream TLS and refuses a foreign Origin.
Real-browser fixture checks pass at phone and desktop sizes after correcting
the automation's socket-directory and role selectors. iPhone, live provider,
installation, Serve and cutover acceptance remain later work. Independent Review
and delegated Task acceptance are pending. Release notes are not enrolled.


### E15-T4 first Independent Review and corrections

All three fresh static reviewers completed the first work-unit assessment.
Deduplicated findings established nine current Task defects: shared-engine route
binding, first-Receive projection fallback, idle stream release, polling cadence,
activity projection size, legacy CSS precedence, history-window replacement,
duplicate legacy background reads and expired closed conversation reads. The
coordinator verified each against the original authority; C1 through C6 were
unmet despite the passing initial checks. No finding was deferred.

The actual host regression also exposed a direct integration defect: its root
dispatcher admitted only v1 RPCs. The v2 prefix correction exposed the original
unstarted-engine defect as a second failure. Shared-engine binding now precedes
route construction. The generated-gRPC fixture reproduces typed refusal at the
first Receive and verifies one MINIMAL fallback with the same committed cursor,
while status text causes none. These tests pass after correction.

An idle stream releases its slot after focus removal or expiry, and overflow
polls schedule from the previous start deadline, including read time. Both
regressions fail on the preceding implementation and pass after correction.
Safe changed-path metadata now has an aggregate JSON budget and a count; a large
admitted event commits its checkpoint instead of poisoning replay. The legacy
global synchronization loop is removed from background execution; retained v1
recovery consumes committed engine observations without opening another observer.
A composed closed-session fixture detects the old duplicate reads and passes
with the engine as the sole background owner. The second review found that the
retained v1 readiness path still needed a production connection; the correction
below supplies it.

Expired closed content is read explicitly from the verified provider authority,
using bounded forward paging, without background polling or reinserting it into
SQLite. Closed conversation/original paging and foreign-subject refusal pass.
Foundation heading CSS is scoped, and the browser fixture includes the production
base stylesheet. New conversation deltas merge entries after the displayed head;
existing pages remain in place. Older-page insertion uses a visible-entry anchor
and an atomic cache merge. Phone/desktop fixtures now preserve the oldest loaded
message and its position when a new event arrives, including an older-page read
that overlaps the update. The corrected mandatory serial gate passes with child
exit 0 (59,660 ms) and degraded extraction. The earlier broad race check caught
an idle heartbeat fixture that no longer qualified for a stream; the fixture now
marks the session active, and the mandatory gate includes that correction. Its
failed result remains part of the execution history. The second whole-unit
Independent Review and delegated acceptance are pending.

### E15-T4 second Independent Review and corrections

All three fresh static reviewers completed the second whole-unit assessment.
The coordinator confirmed three distinct defects: retained v1 readiness stayed
at startup, overflow resync failures added read time to their polling interval,
and valid original reads reported source corruption as invalid caller input.
C2, C4 and C6 remained unmet. The earlier F4 and F8 corrections covered only
part of their required behavior; none of these findings was deferred.

Retained v1 readiness now derives from committed engine health and the cached
gateway handshake. An explicit v1 action read refreshes its existing dependent
projections and reads them again before the unchanged admission checks. No
legacy provider observer or global background synchronization is restored.
Engine commits publish a payload-free retained v1 notification in their SQLite
transaction. The composed fixture covers sessions bound before and after
startup, checked v1 action eligibility, immediate provider-loss refusal,
readiness after recovery, event delivery and foreign-subject refusal. The
closed-session fixture still requires zero background carrier reads.

Overflow resync errors use the same iteration-start deadline as successful
polls. Its delayed-error regression fails on the preceding implementation and
passes after correction. Malformed provider projections and original
length/digest/UTF-8 failures now remain source failures, while request bounds
still report invalid input. An authenticated generated-client original-read
regression reproduces the wrong wire/domain classification and verifies the
corrected source error. Refused bytes remain uncached. Focused race checks pass,
and the refreshed mandatory serial gate passes with child exit 0 (99,272 ms)
and degraded extraction. The first notification integration failed to compile
because its helper requires an explicit SQLite connection; the engine now uses
the existing BEGIN IMMEDIATE pattern. That failed gate and the corrected fixture
setup attempts remain in the execution history. The third whole-unit Independent
Review and delegated acceptance are pending.

### E15-T4 third review and frozen correction

The third whole-unit Independent Review confirmed all preceding corrections.
One reviewer established a remaining retained-v1 observation defect: an idle
session watched or submitted through v1 could wait ten minutes because those
paths did not supply engine focus or wake. The coordinator confirmed the
original authority and kept C2, C4 and C6 unmet despite two clean reports.
Only this correction and its direct regression surface enter the fourth,
confirmation-only assessment; the whole-unit count remains three.

Each authenticated v1 event stream now owns a random process-only focus lease,
renews it every thirty seconds and releases it on stream exit or revocation.
An accepted or unknown v1 Submit wakes the same session actor. Wake schedules
observation and never repeats a mutation. Neither path creates a legacy
background provider reader. The composed fixture reproduces the idle-to-active
delay before correction, then verifies accepted Submit without v2 Focus,
v1-only observation of completion and approval, and continuing v1 notifications.
An accepted call with a lost response remains unknown and causes one provider
Submit call while the engine observes its progress. Authenticated stream
fixtures deny unauthenticated lease acquisition and release the same owner's
lease after revocation. Focused race checks pass, and the mandatory serial gate
passes with child exit 0 (37,352 ms) and degraded extraction. An earlier gate
failed to compile because the fixture Submit counter returned the wrong response
type; that failure is retained, and the corrected fixture passes. The restricted
fourth confirmation and delegated acceptance remain pending.


### E15-T4 restricted confirmation and authorized boundary correction

All three fresh reviewers completed the fourth, confirmation-only assessment.
They independently identified the same remaining Medium defect in the frozen
v1 observation correction: when the last viewed lease ended, an accepted or
unknown Submit wake could be consumed by the still-open provider Watch. Its
cached idle snapshot then selected a ten-minute wait without resync. The
coordinator confirmed the control flow; C2, C4 and C6 remained unmet. The
initial four-assessment budget was exhausted, and Master authorized one bounded
correction and fifth confirmation, followed by the T4 completion commit and a
stop before T5.

A wake now ends the current Watch with a refresh request, and the actor resyncs
immediately from its committed cursors. It neither marks that request as a
provider failure nor retries a mutation. Any events not yet committed remain
eligible for replay from the unchanged event checkpoint. A controlled fixture
holds the first idle Watch while the last lease is removed or expires, changes
the provider state and queues a wake before releasing the stream. Both cases
fail before the correction and pass afterward. Existing idle stream release,
closed zero-background-read, heartbeat checkpoint and retained v1 integration
race checks also pass. The refreshed mandatory serial gate passes with child
exit 0 (68,319 ms) and degraded extraction. All three fresh static reviewers
complete the restricted fifth confirmation with no findings: C2, C4 and C6 are
met on the corrected scope, and C1, C3 and C5 retain their unchanged third-review
basis. Matching before/after inspection binds the mutable staged target without
claiming immutable capture. The exact five-document completion projection is
accepted under the Epic delegation after SOT and whitespace checks. Release notes
are not enrolled, and no promoted evidence or hardening deferral applies. Master
stopped execution after the ordinary T4 completion commit; T5..T20 remain Planned.
Live provider, actual devices and production cutover remain unqualified.

## E15 joint-release alignment registration, 2026-10-10

Master approved the documentation amendment following Dolgorae's alignment
request prepared on 2026-10-10. Provider baseline:
`c1edeb17b9046a75bd8d31f67e9de934d89ed05a`; committed Gul T4 baseline:
`2db9c4f12f88d5ee36810377248efcaf9bf4110c`. ADR-0056 and the amended rebuild
bridge target Dolgorae v0.1.4 public v2 / Gul v0.1.0 with contract agreement,
independent implementation, early native smoke and the same final joint RC
campaign before either release. TASK-068 publication and TASK-069 agreement
remain pending; the current v1 lock/generated clients/runtime stay unchanged.

The roadmap/append-only registry add E15-T21 between completed T4 and planned
T5 for checked package adoption and G4-1..7 corrections. Revalidation identifies
heartbeat, mode, history, refresh, limits and recovery-classification work;
unknown/internal/missing-detail protections and `[redacted]` command storage
retain their existing protections; the correction scope distinguishes those
from missing recovery classification and safe-command presentation. T7 owns the
planned actual-Gul native harness; T14 owns production admission. T10 retains
isolated deployment/use, with production cutover after T20, Epic closeout and
Gate D under separate authority. Source-of-truth and dossier histories retain
T1..T4's original scope; all pending work stays Required State.

`bash scripts/check-sot.sh` passes with 56 required first-release Tasks, zero
active Tasks, 56 ADRs and 85 permanent Task IDs. `node scripts/test-sot.mjs`
passes Git-baseline, first-adoption, source-export and 48 negative fixtures;
`git diff --check` passes. Direct preservation checks confirm unchanged
Completed Task rows, original ADR-0055, prior progress/implementation evidence
and the append-only T21 entry. The final humanizer prose pass preserves facts,
identifiers, numbers, inline code and link targets. Runtime/full product gates
were not run for this documentation-only change.

No Task is active or resumed; T5..T21 remain Planned. This amendment supplies no candidate, native/account/device QA,
production operation, publication or installation evidence.

## E15 planning corrections, 2026-10-10

Master approved amendments after the independent planning feedback. ADR-0056,
the Required Specifications bridge, Architecture, Roadmap, rebuild dossier and
TESTING.md now distinguish the added Required State from completed T1..T4.
No source, generated API/provider client, contract lock or task identity changes
are part of this correction; execution remains stopped and no Task is active.

Observed implementation patterns support the requested scope: the drafts table
has content/timestamp but no revision; provider watches share a six-slot pool
without foreground reclamation; `EngineRepository.Get` calls subject-wide List,
which retrieves full preview content before truncation; and SQLite verifies
applied migration digests and actual schema through migration 13. The query
pattern has not established a measured latency failure. New draft API behavior
and foreground scheduling remain unimplemented targets.

T5 owns draft revision/CAS, explicit conflicts, consumed-version binding,
separate immutable material, conditional acceptance cleanup and attachment
ownership, with five delayed-acceptance/restart/concurrent-save/lookup/attachment
regressions. T21 owns foreground allocation and direct per-session/query-bounded
preview reads. T7 owns browser and saturation/accumulated-history fixtures;
T8 measures native behavior, T12 retains attachment ownership, and T18 repeats
assembled faults. The ten-minute warm measurement window uses three clients,
ten sessions and at most six viewed sessions: public availability to visible
answer/approval within 1 s, command start/completion within 2 s, plus bounded
background observation. Excess foreground demand has explicit degraded freshness.

Applied migrations remain append-only. Features append additive changes;
T16 assigns destructive cleanup after them instead of reserving version 14.
V12/v13 upgrades and Gul-only restore must preserve backups, accepted identities,
unresolved attempts and carriers. T9 runs early isolated rehearsal; T20 repeats
on the final pair after TASK-087, jointly with TASK-088, and provides inputs to
TASK-089. TASK-089 completion is not a T20 entry prerequisite.

T20 requires a separately authorized short real-account create/work/approval/
result/follow-up/normal-close flow on final artifacts/contract. Keep its evidence
separate from actual-device usability and deterministic fault/24 h soak through
actual Gul, actual Dolgorae and pinned native Codex with loopback Responses.
No 24 h paid-model run is required. TASK-069 timing origin/clock correlation and
watch cancellation/resume qualification, plus TASK-088/TASK-089 account-evidence
coordination, remain pending provider agreement. Gul-local draft revisions,
query changes and migrations add no provider wire fields. Planning approval
authorizes no native/account/device run, installation or publication.

`bash scripts/check-sot.sh` passes with 56 required first-release Tasks, zero
active Tasks, 56 ADRs and 85 permanent Task IDs. `node scripts/test-sot.mjs`
passes Git-baseline, first-adoption, source-export and 48 negative fixtures.
Runtime behavior checks remain assigned to the implementation owners; this
documentation amendment does not establish implemented v2 support.

## Five-phase whole-Epic planning amendment, 2026-10-10

Master approved the split after the Dolgorae handoff feedback. ADR-0057 and the
synchronized roadmap/specification/architecture/dossier/TESTING.md adopt five
sequential phases with four normal repository handoffs. E15 retains completed
T1..T4, Planned T21 and foundation closeout. Original E15-T5..T20 remain required
Historical/Retired records; the registry appends E16-T1..T16, with exact original
scope/predecessor mapping in dossier Section 6.1. The active Task remains None;
no product execution is resumed. E15's Epic status records its existing foundation
history, not a new active Task. E16 remains Planned.

Phase 1 closes Dolgorae EPIC-018 with TASK-067/068. Phase 2 completes E15's exact
package pin, generated gRPC surfaces/fixtures, G4 corrections, foreground stream
allocation/fairness, bounded direct queries, additive-migration rules, scenario
ownership and scoped foundation acceptance/closeout. Its Phase 2 package is a
completed-Epic acknowledgement for later TASK-069, with fixture/runtime limits
explicit; E15 does not wait for TASK-069 or provider implementation. Draft CAS/
consumed-version cleanup, immutable replay and both attachment reference classes
remain assigned to E16-T1/T3/T8/T14 without dropping any regression.

Phase 3 starts TASK-069 in EPIC-019, then closes EPIC-019, EPIC-020, EPIC-009
and EPIC-021 and supplies Gate A plus a fixed runnable v0.1.4 candidate with all
required capabilities. Only that complete handoff admits E16. E16-T3 performs
early native Gate B within the product phase; E16-T5 retains early packaging/
recovery rehearsal, followed by later features, integration/fault, security and
E16-T16 final qualification in the original order.

Phase 4 builds intended Gul v0.1.0 before final QA and retains tested bytes.
E16-T16 executes the full Gul campaign: actual Gul, actual Dolgorae and pinned
actual Codex app-server backed by scripted loopback Responses; deterministic
faults/24 h soak, separately authorized bounded real-account flow and separate
required device/network/reconnect/recovery/performance evidence. Scripted
Responses do not make the app-server fake; a paid-model 24 h run is unnecessary.
The Task publishes campaign evidence; Epic closeout adds audit/disposition and
provides the Phase 4 package with exact revisions/artifact checksums/contract/
runtime/harness pins, outcomes, conditions and inspectable provider observations.
Neither member completion nor E16 closeout waits for TASK-088/089 or Gates C/D.

Phase 5 EPIC-022 independently verifies the completed Gul artifact/evidence via
TASK-088, then TASK-089 performs final release handoff. Gate C remains pending
until that independent acceptance. Gate D additionally requires provider/core QA,
release-scoped Aquarium/Podway compatibility/acceptance and both products' final
QA/artifact checks; these later release conditions do not gate E16 acceptance.
No Aquarium judgment, Podway progression or Podway UI is added to Gul.
Candidate changes require explicit impact/corrective work and requalification;
acceptance blockers require an amended sequence, not silent Epic interleaving.

Dossier Section 0.2 defines the two durable promoted-evidence handoffs. E15
closeout retains the shared dossier/lifecycle authorities for E16; the prepared
M7 transition moves to final E16 audit/Master acceptance/closeout, preserving
history, feedback and both packages. AGENTS.md reflects the new ownership.
The SOT checker accepts both rebuild Epic links and protects retired original
product allocations; fixture coverage rejects missing/wrong dossier links,
superseded owners, retired dependencies and identity reactivation.

`bash scripts/check-sot.sh` passes: 56 required first-release Tasks, zero active,
57 ADRs and 101 permanent Task IDs. `node scripts/test-sot.mjs` passes Git-baseline,
first-adoption, source-export and 53 negative cases. Product/native/account/device
checks are not run for this planning/validator amendment. The matching Dolgorae
membership/sequential-verification amendment, qualified Phase 1 package and fixed
Phase 3 candidate remain external prerequisites; Gul does not claim their adoption
or execution. Historical implementation evidence remains unchanged and this
amendment establishes no implemented public-v2 support or release readiness.

### E15-T21: H1 contract and foundation corrections (2026-10-12)

The [H2 handoff](handoffs/E15-H2.md) binds Dolgorae source
`55ba623fce231192226d29ba718153e18b6644a3` and raw consumer lock SHA-256
`4af0ff5ee310d25564541004a4a45ffd600e4a1ca1c0bacfa986ba8cac80f049`.
`contract/h1/source/` retains exact committed inputs: all 154 H1 artifact entries,
23 frozen v1 entries, the entry point and lock. Generation verifies exhaustive
checksums, JCS digest vectors and source qualification before producing v2 Go,
gRPC, Connect and TypeScript clients and the producer's semantic fixture tests.
The v1 dependency-lock stays at SHA-256
`223d2a72d7bd281dba0abdc8b1e966d792492546c3be63a67e593c94eed0c05a`;
the combined generated-lock SHA-256 is
`69e6264aa8d2443a4714b22c934aaf1aa3fbe0c3334277b59226f1914f248ffd`.

G4-1..7 now preserve advisory heartbeat semantics, immutable creation mode
separate from observed access, method/original-operation/effect-aware mutation
classification, independent history degradation and page checkpoints, exact
refresh masks and bounded page work, SETTLING attention and checked safe command
projection/status/time. The allocator preempts background watches for viewed
sessions while cancellation/Close/receive join precede slot reuse; overflow
retains bounded polling and visible degraded freshness. Subject/session Get is
direct, and indexed SQL bounds Unicode previews to 200 code points.

Migration 14 appends the foundation table and query indexes. Migration 13 is
unchanged. Golden v12 and synthesized v13 upgrades retain identities and manual
unresolved attempts; derived old modes remain unknown. Rollback verifies a
Gul-only v13 backup and never restores provider state or carrier files.

Scoped race checks cover provider, engine, storage, history adapter, API,
controller, host, composition and web delivery. Contract tests cover 94 positive
wire fixtures, five negative cases, 28 new-method request/response/error triples,
semantic projections and original-key loss/lookup effects. The mandatory serial `make test` gate passes with exit 0, including generation
reproducibility, root/contract race tests, frontend/API drift and SOT/toolchain
fixtures. Gaori extraction is degraded by inherited macOS linker warnings; the
child exit status remains authoritative. Corrected-target Independent Review confirms the completed contract/foundation
scope under delegated task acceptance. The whole-Epic audit and Independent
Review cover retained T1..T4, T21 and their seams. E15 closes after Master
accepts that result and this closeout; E16 stays Planned. H1 contract availability does not
establish actual-runtime support, Gate A or production v2 admission.

The T21 correction preserves observation completion deadlines across variable
read durations and stream revocation, and quiet expired leases yield to waiting
equal-priority peers. Successful history invalidations do not incur retry
backoff. Closure marks history pending; an in-flight pre-close page cannot
certify final completeness, and an explicit read can recover the final response
from a partially populated cache without closed-session background polling.
The classifier refuses empty or method-incompatible original aggregate scopes
and unspecified credential kinds. Focused regressions cover these boundaries.

The classifier also derives exact-key replay permission from the pinned H1
method policy: class S mutations cannot gain keyed replay authority from an
inconsistent error detail. Observation and failure bookkeeping have separate
bounds; failure handling uses the original readiness error instead of calling
readiness again. Initial local reads share the five-second observation budget,
stream setup is bounded and failure records have a one-second budget. Blocking
readiness and failure-read regressions exercise completion deadlines. New UI
copy uses the existing Korean message catalog.
A watch that becomes settlement-only returns to bounded polling instead of
the fully idle ten-minute schedule, releasing its stream without declaring
terminal settlement. The regression covers this scheduling boundary.
The required launchd command fixture captures output in a temporary file,
avoiding a blocked synchronous pipe write when task-owned temporary paths
make the plist exceed the pipe buffer. This changes only verification capture.


## E21-T1 Haeryong K2 adapter

Gul vendors the K2 `schema.json` and `operation-manifest.json` byte for byte.
The producer binary remains an external opt-in test input. The adapter
tests the published operation index and error classification with the K2
artifacts. The socket and registry tests check the immutable pins and
observe behavior on isolated listeners.

`TestHaeryongK2UDSSmoke` passed with the pinned K2 binary and an isolated
profile. It checked discovery, configuration reads, text intake, document
and version reads, Range/ETag, producer SSE resync and replay, empty-principal
cleanup and stopped-tool health. The origin-state metadata matched before
and after the run.

The isolated UDS race tests exercised socket swap with zero stale business
requests or upstream cursors, a legacy config canary with zero TCP accepts
and zero credential reads, and off/on/off dispatch for all five provider-cost
rows. They also checked bodyless Context proof, cross-principal refusal
before resolution, shared SSE, replay filtering and principal-end retry
after external session revocation. A second principal's render session
survived. `make test-library-shell` passed against the checked browser bundle
with Mac-local Context proof, Tailnet refusal and attachment fallback.

E21-T1 reran the gates after the adapter corrections below and used those
results to check the final adapter changes.

The serial `make test` gate passed after the viewer callback type and the
inherited principal and replay fixtures were updated. The final registration
change persists the physical path used for the 103-byte check. Architecture,
Settings and Settings RPC checks passed for that change.

E21-T2 can use the operation IDs, DTO boundary, event source and verified
client directly for HostTransport. E21-T3 inherits the shell-origin and
attachment bindings for per-version remote rendering. E21-T4 owns the
remaining lifecycle, native intake and management actions. E21-T5 runs the
full INIT-02 campaign in a separate user account or VM because K2
`origins.ProdBase()` uses the home directory returned by `getpwuid`.
Owners handle any existing Haeryong pairing revocations through the
[operations procedure](operations.md#register-the-haeryong-k2-profile).

### E21-T1 adapter corrections

The Haeryong registry binds both cached and fresh clients to the saved tool
registration and its generation. The verified UDS transport checks the
binding before dispatch, at dial, and during reads and writes. The regression
changes the registration after resolution and observes zero business
requests on the old socket. Remote Library DTOs validate structured state,
identifiers and ETags while preserving title and prose fields. Malformed K2
error objects fail closed without retry advice.

K2 resync stores its verified resume cursor on the shared fan-in worker.
A reconnect must also complete its replacement snapshot before reading
live events. Tests cover subscriber departure during resync and a failed
first reconnect. Acknowledged render Close deletes that handle and its
staged Context receipts. Context staging and proof reject an expired
render lease. When Renew omits an absolute deadline, Gul keeps the last
verified expiry for Context access.

Config Load accepts case variants of the retired D18 key without writing.
Open removes the key under lock with one revision bump and preserves the
tool row. The canary uses the `db5d271` D18 pin and a complete pairing row.
It checks zero TCP accepts and zero credential reads during migration,
with the original pin, with the K2 pin and absent socket, and against
explicit attempts to inject the retired credential transports.

The Mac Library viewer sends a raw Blob built from validated renderer
chunks. The loopback upload carries bounded control metadata in a header
and streams its body to the fixture UDS while hashing it. Freshness proof
uses a separate small JSON request. The host regression sends 9 MiB to a
paused producer, observes the first byte before the remaining upload, and
checks that the sender waits for the producer to resume.

The frozen candidate runs architecture checks, opt-in pinned K2 UDS
smoke, isolated Library browser acceptance, serial `make test` with the K2
artifact variable unset, and the SOT scripts with `git diff --check`, in
that order. Pinned K2 smoke uses a disposable profile and checks
origin-state metadata before and after. Render Open, Renew, Close and
Context behavior run only against isolated fixtures.

## E21-T2 K2 Library console

The Gul base is `28815d32d1c1edb4d75af41f117357c294d97f66`. The K2
producer is `93391dff79d65f6f696c8c6758d0d7abbe864d09`. Gul copied the
five consumable files from the producer delivery. Normal builds and tests
read the checked vendor directory.

| Input | SHA-256 |
| --- | --- |
| Build digest | `c299906fed2f448ed40a9fbd5bdfc72de2d1f58e35a22b815caf55327fca5a03` |
| Interface and `index.d.ts` | `3290fd084e869ff19dfd7843b3ddbd830de1a249957c45783c6bab9ad676a736` |
| Producer `inputs_digest` | `b6ee80c0d489325b7eec8df63028f6754bda903023d4117202d8403dc35b9998` |
| `index.mjs` | `3dfbddb502964bcd8f0f706fb2d073b00cda522213fa66d0502945736c931ba0` |
| `screens.css` | `16caa5c1917673f81189eb8ae1c8caf7978e6f0420ad5520129985cfeaffdd8f` |
| `screens.json` | `35958aa974920790aedd98598262a24bd27c04527a90228083ca0fab626232bf` |
| Raw consumable `manifest.json` | `44fb005c74122a7a1534c641bf6aeb454fbf0bb58b6efb63f3a91c2114a4621a` |
| Machine schema | `d1123e440f7d380ed75114e5de1ed77ecc53314c0887bd4706f9498f900af03f` |
| Raw operation manifest | `cc9dfc8a3bbbeb0c784b2165828277b5689ad09e49fe97183bebbb92c9ba996c` |
| Profile smoke binary | `9e9e92272a10fef2dfcb1c363b7c1a4f3c83687ab5fc18202dc9b51c5804f98d` |

The Go and Bun checks compute the aggregate over the lexical filename, NUL,
raw file digest and newline for each of the four payloads. The interface
digest comes from the raw declarations. The verifier checks the producer's
input digest against the delivered pin.

CO scope decision N1 places private POST Search and plain-text Notes in Gul
panels alongside the immutable K2 screens. K2 `index.mjs:25924` writes
`?q=` into the URL, which conflicts with R3-09. The Note renderer at
`index.mjs:28358–28470` interprets Markdown and makes `https:` and `mailto:`
links active, which conflicts with I6 §8.1. The Gul panels use the same
authenticated `Console` endpoint. Note editability is separate from its
revision and ETag so E21-T4 can attach delete and remote step-up policy.

The isolated profile check exercised the console's identity, catalog,
metadata compatibility, references and backlinks, Note create/read/edit,
Review, Revisit, logical position and jobs on the pinned binary. The
disposable profile supplies no deterministic cancelable job. The focused
browser fixture reaches Reader from a scoped catalog, opens a viewer
through a workspace-bound grant, and checks the original session's Close
204 before returning in the same window. A forged workspace returns 404.
The Tailnet fixture checks legacy search Referrers, a Reader reload with
both an anchor and a region, and rejected absolute paths in projected
responses. A lost Note create response keeps the draft and key until
reconciliation confirms the current Note. The router tests cover Review
response loss and reject replay of an edit after its Note becomes protected.
The browser enters a readable busy Library, cancels jobs, and checks both
a failed cancel on a running job and replay from the exact acknowledged
cursor without another producer invalidation. See [the fixture and final
command order](../TESTING.md#e21-t2-k2-library-console).

E21-T3 owns per-version remote rendering, attachment fallback and any
scroll capture or restoration. E21-T4 owns lifecycle and step-up, admin
configuration and native intake. E21-T5 owns live renderer and principal-end
qualification in a separate account or VM.

### Embedded bundle

Bun still produces one checked bundle with `splitting: false`. The K2 JS
input is 1,250,452 bytes and carries its React runtime. The app loads the
embedded assets across routes and mounts the K2 React tree inside Library.

| Asset | Baseline bytes | Candidate bytes | Delta bytes | Candidate SHA-256 |
| --- | ---: | ---: | ---: | --- |
| `gul.js` | 813,787 | 1,768,742 | +954,955 | `fec6bb98ca1cefbd699d73115d66d91c16283963c9fe1295e3c5080a1855c7c1` |
| `gul.js.gz` | 250,081 | 520,908 | +270,827 | `537fb2d1ae734e7bf268aa1ce851af9ff6c53c0a5c454605ffc55d44fa0e4f94` |
| `gul.css` | 29,687 | 56,712 | +27,025 | `252cf5a74b313847de86b8cfb21b75903f310b1498203571e3aff24026132f7b` |
| `gul.css.gz` | 6,202 | 10,159 | +3,957 | `c9225b0aa32b86140dca44e394565a12c928cb0291eea468f4a12c6c8ead57cc` |

Checked `bundle-manifest.json` SHA-256 is `2d69f86417d695ab3f8e38d965d082de09a8a535e1ffd31be0dc26b41781ef29`.

The first E21-T2 follow-up added 1,618 raw bytes and 414 gzip bytes to
`gul.js`. The final follow-up added another 275 raw bytes and 130 gzip bytes.

## E21-T3 Library Reader and attachments

The task started from Gul `e9a4dbbaac5c8cee300ef60f6abc068869de1e25`.
The staged K2 producer is `93391dff79d65f6f696c8c6758d0d7abbe864d09`.
The live smoke verifies the binary digest
`9e9e92272a10fef2dfcb1c363b7c1a4f3c83687ab5fc18202dc9b51c5804f98d`
and the checked schema and operation-manifest pins before opening the
disposable profile.

Tailnet CSP uses the single exact mapped origin for the selected version.
Gul.app uses Describe's `local` set and asserts that the opened renderer
origin belongs to it. E21-T5 must confirm the local interpretation with
Master using the live renderer. Fresh mapped versions are Tailnet-first.
The controlled download uses a top-level navigation with a private, random
one-use ID. The worker verifies that the registering tab is alive and
checks the replacing client ID when the browser supplies it. The authenticated
file POST remains in the requesting tab. The separate Blob path caps memory
at 16 MiB.

The K2 profile smoke applies the owner mapping and checks a fresh typed
Describe. It fails on mapping plan or apply rejection, makes zero render
Open calls and compares real origin-state metadata excluding access time.
The WKWebView test uses an isolated grant to check entry, raw return, reload
and position RPC delivery.

The focused fixture streamed both attachments, including a 17 MiB file,
through the Gul worker in Chrome 158.0.8127.108. The second tab got 404 for a
guessed ID, an expired ID and replay of either consumed URL. K2 saw one read
per saved file. The worker-blocked context got a server 404, rejected the
17 MiB file before requesting it and saved the smaller file via Blob.

A file error after the worker claims the navigation returns bodyless 204,
leaving the current viewer in place. The Download API forwards the four
reviewed range and conditional headers only when filtering preserves them
and forwards only K2 SHA-256 file ETags. Gul uses K2's canonical selected
page for handoff and position requests. Explicit resume restores matching
saved coordinates without an anchor. Each render binding retains its 64
most recent position keys in insertion order.

This Chrome exposes no `FetchEvent.replacesClientId`. The unused navigation
ID stays private to the initiating tab and worker. If an unused ID is
disclosed, the worker cannot distinguish a second tab on an engine that omits
this field. Unit coverage verifies that a supplied mismatched client ID is
rejected and that an omitted ID still requires a live registering client and
atomic one-use consumption.

The Writer handoff records the candidate digest and command exits in the
[documented gate order](../TESTING.md#e21-t3-library-reader-and-attachments).
E21-T5 owns live render and phone qualification.

## E21-T4 Library lifecycle, settings, and native files

The verified Desktop shell and Tailnet use the Gul Library panels for
trash, purge, and inline Note deletion. The server binds a preview to its
Gul principal, Workspace, ingress, HTTPS origin, registration, socket
generation, target, and revisions. It retains the exact producer plan and
impact as JSON bytes. A final confirmation consumes that reference at
dispatch handoff after checking the live D47 grant again. An uncertain
dispatch uses the original operation outcome lookup.

The isolated wire diagnostic used the K2 producer revision
`93391dff79d65f6f696c8c6758d0d7abbe864d09` and binary SHA-256
`9e9e92272a10fef2dfcb1c363b7c1a4f3c83687ab5fc18202dc9b51c5804f98d`.

| Decision | K2 wire result | Gul binding |
|---|---|---|
| CO-K2-Q1 | `delete-annotations-id` declares JSON in the manifest. K2 returned `400 INVALID_REQUEST` with `invalid_body` for `{}`. The consumable's bodyless DELETE returned `200`, a deleted annotation view, and a new ETag. Outcome by the original key returned `200`. | The router sends a bodyless DELETE with one strong `If-Match` and the reference's idempotency key. The exception selects this operation alone. |
| CO-K2-Q2 | K2 returned `201` for a purge plan whose `items[].kind` included `annotation_value` and `annotation_revision`. The pinned enum omits those values. | The validator adds those two values to its private copy of that enum. The rest of the item schema remains closed. |

The embedded schema, manifest, and consumable retain their original bytes.
Trash plan, commit, and outcome returned 201, 200, and 200. A later trash
read returned the new revision. The wire diagnostic observed 200 for both
keyless configuration requests. Gul supplies a fresh idempotency key for
each configuration preview and uses the natural, keyless commit. Outcome by
the original plan ID returned 200 and the settings read returned the new
revision. Configuration and its outcome stay on the verified HTTPS Desktop
ingress. The Desktop projection validates the exposure impact's renderer
mapping origins, loopback upstreams and shell origins in their known fields.
Host filesystem paths remain private under R3-09.

The isolated K2 profile returned HTTP 202 for purge. Its operation outcome
reported `completed` with `original_status: 202`, and the background Job
continued separately. While the Job was running, K2 returned
`next_retry_at: ""` when it had no retry scheduled. Gul accepts that empty
timestamp in purge progress and validates nonempty values as RFC 3339.
During the blob GC grace window the Job reported `paused`, `stage: "gc"`,
`reason: "protected"`, and `metadata_removed: true`. The live smoke accepts
that combination or a completed Job and checks that a fresh Trash listing
omits the purged document. Gul refreshes Trash and tells the user that the
remaining file data will be cleaned up after the protection period. The Jobs
panel displays `paused` as `일시 정지`.

The intake diagnostic sealed a nested directory using the binary file-entry
shape and retrieved the nested bytes after import. It also observed a separate
upload abandon. Gul.app keeps picker paths local, reads one acknowledged
chunk at a time, and writes saves through an exclusive publication on the
selected directory descriptor. The browser receives a transfer reference,
public state, and progress counts.

Gate 5 exercises the authenticated WKWebView flow with injected picker
results. Real AppKit `NSOpenPanel` and `NSSavePanel` selection and
cancellation remain `unverified` pending Master's manual verification in
an isolated Gul.app. See the [Library panel checks](../TESTING.md#e21-t4-library-panels).

### E21-T5 INIT-02 live acceptance

The campaign uses the untagged K2 executable for non-render operations and
the `haeryong_test_state` twin for render operations. The twin comes from
the same producer archive and release flags. Its build tag changes how K2
chooses the renderer ledger directory. The campaign checks the embedded
schema, operation manifest and consumable against the delivered bytes.

The untagged-track relay checks the peer UID on both sides, admits a
closed set of non-render paths from the pinned manifest and counts Opens
before filtering. The local render CSP uses K2's declared local origin
set. The Tailnet CSP uses the selected version's mapped origin. The
loopback TLS relay preserves the renderer's Host, Fetch Metadata,
handoff body and individual Set-Cookie headers.

S12c uses the real Dolgorae v0.2.0 executable supplied at runtime (SHA-256
`b11095c2dc5e629448dff16e4d6a6696ed51f492320a8abd216f1215b0dd4912`).
The original v0.1.3 pin offered v1 machine CLI and local gRPC. Gul uses the
v2 HTTP interface over the local socket.
The campaign owns its scratch daemon and measures direct health
separately from Gul's provider traffic. Manual and absent mode omit the
socket override so the production manager resolves the default socket.
Disabled mode listens passively at that socket and records zero connection
attempts alongside the zero-spawn check.
The [acceptance command](../TESTING.md#e21-t5-init-02-acceptance) records
the exercised application digest and the producer pins.

The refreshed E21-T5 live campaign passed S1–S12, §5.3 and §5.4. In S1,
WKWebView in Candidate.app followed the reference, saved the target page with the current
CAS precondition, and read the same ETag and revision after a document
reload. The direct K2 readback matched. The release binary audit found
zero probe markers and the tagged WKWebView test supplied the positive
control. Track A recorded zero attempted and forwarded version and draft
Opens. The five protected directory trees matched before
and after both tracks. Physical handset and human AppKit picker checks
remain unverified. See the [promoted evidence manifest](../evidence/aquarium/E21-T5/external-handoff/9c3a9ebcf6bd3d1cf182fd03f357f0357e7a7035b9d1308d6d4b28d308c37613/manifest.json).

In §5.3, both remote `library-annotations` reads apply the same R3-09 filter.
The campaign found six path canaries in K2 and zero in the responses from
`Cockpit.Invoke` and `Library.Console`. Both returned clean Note text and
page locations. S8 exercised import and save through injected pickers in
WKWebView and checked `Range` and `ETag` through the remote download API.

S7 exercises the retention change with the renderer mapping active and
checks that it persists after the commit. The remote SSE check inspects a
real invalidation and audits the path canary and private path headers.
S10 verifies HTTP 200 for the renderer delivery cookie before logout,
then verifies refusal of that cookie after logout and of the Gul cookie
alone in the same request context. The runtime regression commands
and frozen-candidate gate order are in the
[testing guide](../TESTING.md#e21-t5-init-02-acceptance).

The original E21-T5 candidate completed the post-placement gates in order.

| Gate | Check | Exit code |
|---|---|---|
| 1 | `go test ./internal/archtest` | 0 |
| 2 | `make frontend-check` | 0 |
| 3 | `bun run typecheck && bun run test` | 0 |
| 4 | `TestNativeWailsHTTPS` | 0 |
| 5 | `make test-library-shell` | 0 |
| 6 | `env -u GUL_HAERYONG_K2_ROOT -u HAERYONG_TEST_STATE_DIR make test` | 0 |
| 7 | `bash scripts/check-sot.sh && node scripts/test-sot.mjs && git diff --check` | 0 |
| 8 | `run-init02.py --verify` | 0 |

### E35-T1 post-implementation observations (informational only)

Under ADR-0063, `E35-T1` added `internal/testutil`, `internal/testutil/hostseed`,
`frontend/browser/harness_artifacts.py`, fixture binary caching in
`test/acceptance/{checks,reviews}/fixture.go`, and the eight zero/nil-default
testability seams. Focused post-`T1` package timings below are recorded strictly
as informational observations (zero quantitative time gates):

| Package / Check | Mode | Elapsed |
|---|---|---|
| `./internal/testutil` | `-race -count=1` | `1.507s` |
| `./internal/testutil/hostseed` | `-race -count=1` | `3.007s` |
| `./internal/storage` | `-race -count=1` | `33.667s` |
| `./internal/auth` | `-race -count=1` | `6.232s` |
| `./internal/files` | `-race -count=1` | `15.309s` |
| `./internal/dolgoraev2` | `-race -count=1` | `2.143s` |
| `./internal/cockpit/anchors` | `-race -count=1` | `8.965s` |
| `./internal/cockpit/contracts` | `-race -count=1` | `2.621s` |
| `./cmd/gul` | `-race -count=1` | `6.489s` |
| `./test/acceptance/checks` | `-race -count=1` | `3.562s` |
| `./test/acceptance/reviews` | `-race -count=1` | `5.738s` |
| `./internal/delivery/api` (`TestLibraryPanelNativeTransferWithFixture\|TestLibraryNative`) | `-race -count=1` | `5.312s` |
| `./internal/host` (full package, proving `E26-FB-010` closure) | `-count=3` (no `-race`) | `275.806s` |
| `frontend/browser/test_harness_artifacts.py` | `python3 -B -m unittest` | `0.009s` |

### E35 closeout summary

Epic `E35` (`E35-T1`..`E35-T5`) completed the testability-seam rollout (ADR-0063),
prose/recipe/regex validator retirement, exclusive 35-package Go tier partition
(`33` baseline + `internal/testutil` + `internal/testutil/hostseed`) with
disjoint `TestDeploy{Unit,Int}_*` suites, in-process Bun DOM harness, E2E
`system`/`ui` and routine/deploy split with synthetic TSX browser harness
retirement, and zero-duplication `Makefile` / `.gaori/tester.yaml` finalization.

Observed post-`E35-T5` §5 closeout timings (strictly informational; zero
quantitative time gates):

| Command | Mode | Observed |
| --- | --- | --- |
| `./internal/host` (`TestLibraryHostContextStreamingBackpressureAndClose\|TestLibraryHostRenderLifecycle\|TestZeroPortSelectsFixedDefault`) | `-count=5` (no `-race`) | `5.893s` test (`14s` wall) |
| `./internal/host` (same `-run`) | `-race -count=5` | `33.728s` test (`47s` wall) |
| `./internal/files` (`TestWatch`) | `-race -count=5` | `16.513s` test (`18s` wall) |
| `make test` (full routine gate: `prepare -> unit -> int -> e2e`) | full clean run | `549s` wall (vs. `958s`–`971s` in `E35-T1`/`E35-T2`) |
| `make test-deploy` (disjoint closeout gate: `unit -> int -> e2e`) | full clean run | `226s` wall |

Post-run snapshot diff for `/private/tmp/gul-*`, `/private/tmp/gul-test-failures`,
`~/.dolgorae`, and `~/Library/Application Support/Gul`: `SNAPSHOT_IDENTICAL=YES`
(0 newly leaked temp dirs or failure artifacts, 0 mutations in those two
protected user dirs). A subsequent live check showed zero stray `gul`/`haeryong`/
`fixture-host` processes and zero `/private/tmp/*.sock` files; `~/.sorage`,
`~/.haepari`, and sibling repos were not pre-snapshotted during this run and
remain outside that automated snapshot diff.

### E33-T1 INIT-08 Web UI retirement acceptance summary (2026-12-26)

`E33-T1` adopted the Gate K9 `Sorage EPIC-027` (`b5da769a`, `sorage-epic027`
`5fed19c5...`) contract re-pin (`openapi-v1.json` `sha256:1ff2e45e...`,
`aquarium-operations.json` `sha256:5644910b...`, `71` ops [`39` `remote: true`,
`76` static error codes]; `session.exchange`, `handoff.upload`, and
`handoff.revise.upload` retired under Sorage ADR-0043 / Item 14 Option A) across
`internal/cockpit/contracts/sorage/`, `frontend/src/tool-registry.tsx`,
`internal/archtest/sorage_policy_test.go`, `internal/cockpit/router/router_test.go`,
`internal/host/cockpit_*_test.go`, and `scripts/run-hermetic-go-test.sh`, and
fixed a real macOS 27.0 WebKit defect in `frontend/src/platform/library-transport.ts`
(using `mode: "cors"` on relative same-origin Cockpit & Library POSTs so WebKit
retains `Origin` under `Referrer-Policy: no-referrer` on `/cockpit/library*`
full-page loads and the loopback Library origin, with rebuilt reproducible bundle).

The isolated `INIT-08` acceptance harness (`internal/host/cockpit_e33_acceptance_test.go`,
`internal/host/cockpit_e33_acceptance_helpers_test.go`, `frontend/browser/verify-e33-init08.py`,
and real macOS Wails WKWebView real-React-UI `internal/desktop/init08_wails_darwin_test.go`)
verified all 7 scenario groups against pinned Gate K9 `sorage-epic027`
(`5fed19c5...`) and headless `haeryong-epic015` (`d3fa9887...`, SQLite rev 36)
alongside pre-upgrade `sorage-epic028` (`285f951c...`), `sorage-v0.1.6`
(`31e2a3ec...`), and `k10-haeryong-epic018` (`e4033111...`, SQLite rev 31):
- Scenario 1: live upgrades (`sorage-epic028 -> sorage-epic027` & `k10-haeryong-epic018` rev 31 -> `haeryong-epic015` rev 36) preserving all seeded records and `shell_origins` into Scenarios 2–5.
- Scenario 2: `INIT-06` Sorage checks (live `handoff`/`memo`/`channel` paging, `review_note.remove`, `deletion_reject`, Memo `409`/`reopen`/`dismiss`, `replay-only`, `runtime.reload`, disconnect/reconnect, `Aquarium-Actor: user`/`Aquarium-Actor-Via: gul` on `/api/v1/` UDS calls, Mac-local `1440x900` + simulated `390x844` remote Chrome, `state/api-token` `0000`, `0` Authorization headers, `sorage web` exit 2; mid-stream TCP/UDS drop disclosed covered by `E29-T3`).
- Scenario 3: non-superseded `INIT-02` Library (incl. S10 logout `principal-end` invalidation, S11 AI-disabled `503 FEATURE_NOT_READY` vs non-AI Library [AI-enabled live runs covered by Haeryong `EPIC-012` exit gate `d480e563`], S12 D50 Dolgorae-disabled [uninstalled/live-toggle disclosed unexercised in E33], `get-drafts-id-file` attachment download) + Overhaul §3.2 S1 (3 `diagnose` samples)/S2/S4/S5 (S3 completed in `E34-T3`/`E34-T5`) (`<ErrorCard>` 1:1 `http.rejected`, lease recovery & multi-page sync, Desktop Library Published Reader `1440x900` & Remote Published/Draft Readers `390x844` with exact `/__haeryong/loader.js` SHA-256 `d310fd58...`) + 20-op Mac-local `EPIC-012` Wiki Manager (`remote: false` per `E32-FB-001`).
- Scenario 4: packaged `-tags release` `Gul Candidate.app` desktop `WailsLibraryPicker` bootstrap (`true/true/true` desktop vs `403` non-desktop local & `false/false/false` remote/serve) + real macOS Wails WKWebView real Gul React UI full-page `/cockpit/library` load, `NativeImport`/`NativeSave` (injected picker) & Branch B `/r/`·`/rd/` against live headless `haeryong-epic015` without Companion (`appkit_modal_click: unverified`).
- Scenario 5: removed Sorage TCP+UDS+multipart-revise (`422 CONFIG_INVALID` JSON, 0 HTML) and Haeryong web/pairing/Companion routes verified absent and `0` Gul UDS calls to removed routes.
- §5.4–§5.5: Overhaul §3.3 render-proxy header-stripping & upstream-`Access-Control-*` hygiene audit (`/r/`, `/rd/`, `loader.js`), active K10 legacy owner bearer rejection (`401`/`404`), stopped daemons, pre-upgrade pins on upgraded homes, pre-upgrade binaries (`sorage-v0.1.6` `502` `unavailable`, `sorage-epic028` & `k10-haeryong-epic018` `409` `incompatible`), busy `429` recovery, D50 isolation, symmetric protected-tree audit, pre-teardown socket & real-PID `0/0/0` cleanup, and `physical_handset: unverified` disclosure.

Bounded redacted evidence is promoted at [evidence/aquarium/E33-T1/manifest.json](../evidence/aquarium/E33-T1/manifest.json). `E33` remains `In Progress` pending Whole-Epic Validation & closeout.

### E33 Epic closeout (2026-12-26)

Whole-Epic Validation of `E33` (`E33-T1` `ae704801a67a18258a1ddff9e40beb65789ab6ec`,
`tree c35d3aee1aefb11f9f53b88a14d0da39a3538146`) passed (`ee-e33` `11/11` criteria,
0 open findings) with zero code changes, reusing exact-tree `make test` (`486.5s`,
exit 0), `make test-deploy` (`183.5s`, exit 0), `TestCockpitE33INIT08Acceptance`
(`7/7` `-race`, `48.2s`, incl. real Gul React UI macOS Wails WKWebView
`TestInit08WKWebViewLiveHaeryongEPIC015` `15.2s`), and `make test-sot` PASS,
plus post-commit clean-tree `Gul Candidate.app` verification (`source.dirty: false`,
executable `sha256:ebf6fbcbc181b8a387310e9a7081b5c76e02ce806f3cf171a83177b8e653e619`,
`package-manifest.json` `sha256:53eebff3af168dc93eebe48df9f535afd775bf12d35f2c8497df0ae47435c005d`,
`verify-cli-smoke --verify-release` PASS) and promoted
[evidence/aquarium/E33-T1/manifest.json](../evidence/aquarium/E33-T1/manifest.json)
(`sha256:e7fb7d3f9b3c9a53f05fc98b5d686217015f0d3e63befe063ccd30d7b86155df`).

Initiative CO approved `E33` closeout (`init-08-co` seq 26) along with
dispositions `DISP-01` (`physical_handset: unverified`), `DISP-02`
(`appkit_modal_click: unverified`), `DISP-03` (`init06_mid_stream_tcp_uds_drop`
& `init02_s12_dolgorae_uninstalled_and_live_toggle`), and `DISP-04` (recording
non-blocking `E33-FB-001` in [deferred-feedback.md](deferred-feedback.md)).
`E33` is marked `Completed` under Option B local boundaries (zero push, tag,
hosted Release, or global install); `docs/initiatives/INIT-08-web-ui-retirement.md`
remains `Status: Active` for Initiative CO final archival.

## E36-T1 Sorage v0.2.0 contract re-pin, 2026-12-28

`E36-T1` (Stage 1 `M-04` Step 3, standalone `E36` outside Initiatives under
D45) re-pinned Gul's embedded `SVC-007` Sorage contract to official
`sorage v0.2.0` (annotated tag `ef989753`, commit `070db9e4`):

- **Embedded contracts & pins:** exported exact `v0.2.0` bytes to
  `internal/cockpit/contracts/sorage/openapi-v1.json` (`242,018`B,
  `sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a`)
  and `internal/cockpit/contracts/sorage/aquarium-operations.json` (`32,462`B,
  `sha256:38292a68da635cafb1afef1d2f94f41726ad598b9e4962012638ac7abc59dae4`,
  `71` ops, `39` `remote: true`, `74` static error codes with
  `ARTIFACT_TOO_LARGE` and `CHN_TOO_LARGE` retired); updated
  `internal/cockpit/contracts/sorage.go` (`len(manifest.Errors) != 74`),
  `internal/cockpit/contracts/sorage_test.go` (retired-code absence +
  `UNKNOWN_TOOL_ERROR` / `ActionOperatorRepair` fail-closed checks),
  `frontend/src/tool-registry.tsx`, `frontend/src/settings.test.tsx`, and
  regenerated `internal/delivery/web/dist/{assets/gul.js,assets/gul.js.gz,bundle-manifest.json}`
  via `make generate-frontend`. `internal/cockpit/router/sorage.go`,
  `internal/cockpit/contracts/sorage_projection.go`,
  `frontend/src/platform/library-transport.ts`, and
  `test/acceptance/handoffs/fixture.go` required zero changes.
- **Historical decoupling & new `E36` tests:** added
  `e33SorageEPIC027OpenAPIDigest` / `e33SorageEPIC027ManifestDigest` in
  `internal/host/cockpit_e33_acceptance_helpers_test.go` and rebound
  `internal/host/cockpit_e33_acceptance_test.go` so superseded `sorage-epic027`
  fails closed (`ToolIncompatible` / HTTP `409`) and short-circuits cleanly
  before Scenarios 2–7; added `internal/host/cockpit_e36_sorage_v020_test.go`
  with hermetic `TestCockpitE36SorageV020ContractAdmissionAndPreV020FailClosed`
  and opt-in `TestCockpitE36SorageV020LiveUDS` (`GUL_E36_SORAGE_BIN`, scrubbed
  explicitly in `scripts/run-hermetic-go-test.sh` and
  `scripts/test-run-hermetic-go-test.sh`).
- **Docs:** updated `docs/roadmap.md` (`E36` `In Progress`, `E36-T1`
  `Completed`, `Active Task: None`, `Next: None`; §8 `Release scope:`
  untouched), `docs/operations.md`, `docs/required-specs.md` §5.17,
  `docs/architecture.md` §15.2.5, `test/acceptance/handoffs/README.md`,
  `TESTING.md`, and `docs/todo/GUL-SORAGE-V020-REPIN.md` §5.
- **Verification (all PASS):** `make test` (`511.1s`, `0` failures);
  opt-in live `TestCockpitE36SorageV020LiveUDS` (`3.90s`, `0/0/0` scratch
  cleanup, `0` protected-tree mutations); focused checks
  `go test -race -count=1 ./internal/cockpit/contracts` (`2.502s`),
  `./internal/cockpit/serviceclient` (`2.861s`),
  `./internal/cockpit/router` (`12.449s`), `./internal/archtest` (`44.754s`),
  `./test/acceptance/handoffs/...` (`1.660s`),
  `go test -race -count=1 ./internal/host -run 'TestCockpitE36|TestCockpitSorage'`
  (`13.784s`), `bun run typecheck && bun test frontend/src/settings.test.tsx && make frontend-check`
  (`16 pass, 0 fail`, bundle reproducible), and
  `bash scripts/test-run-hermetic-go-test.sh && make test-sot && git --no-pager diff --check`
  (all PASS).
- **Whole-Epic Validation & Closeout (`2026-12-28`):** committed `E36-T1`
  `f9d94cd` (`tree a32502475b82a9a699f7023dae2fb405cc10c5fd`) passed
  `make test` (`511.1s`, `0` failures), `make test-deploy` (`192.3s`, `0`
  failures), `TestCockpitE36SorageV020LiveUDS` (`3.90s`, `0/0/0` scratch
  cleanup), `TestCockpitE36SorageV020ContractAdmissionAndPreV020FailClosed`
  (`5/5`), and `make test-sot`; independent Whole-Epic static review approved
  with `0` findings. Master accepted standalone `E36` as `Completed` (§8
  `Release scope:` untouched ahead of separate `Gul v0.1.1` release prep).
