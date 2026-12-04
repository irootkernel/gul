# INIT-02: Library

| Field | Value |
| --- | --- |
| Order | 2 of 8 |
| Status | Completed |
| Package | Gul E20 (preparation) → Haeryong EPIC-014 → Gul E21 (integration and verification) |
| Acceptance Task | Gul E21-T5 |
| Index | [Initiatives](README.md) |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md), Section 4.3 |

## 1. Capability

1. In Gul.app and from a remote phone browser, the user reads the Haeryong
   Library through Haeryong's own Korean screens mounted in Gul: reads,
   search, references, Review, Revisit, Notes, reading positions and job
   cancel.
2. Opening a document starts a render session only on an explicit action.
   The rendered content runs on a Haeryong renderer origin framed by Gul's
   shell, never on a Gul origin.
3. Remote reading works through per-version mapped origins with Gul's shell
   as the parent; an unmapped version falls back to an attachment download.
4. Lifecycle changes show Haeryong's own plan impact before commit, and
   trash, purge and note delete need step-up. Configuration stays Mac-local.
5. In Gul.app, the user imports a local directory and downloads files through
   native dialogs.
6. When Haeryong is absent, stopped or incompatible, only the Library area
   is unavailable.
7. Desktop initial setup, Workspace browsing and registration, `/workspaces`
   views and the entire Haeryong Library keep working whether Dolgorae is
   disabled, stopped or absent; Gul spawns no `dolgorae serve` when
   `dolgorae_enabled=false`, `dolgorae_auto_start=false`, or the executable is
   absent, while preserving D32 default auto-start when both flags remain
   enabled (D50).

## 2. Members

| Repository | Epic | Phase | Role | Registered by |
| --- | --- | --- | --- | --- |
| Gul | E20 Prepare the Library shell: E20-T0 Dolgorae-optional cockpit, Workspace and setup decoupling (D50); E20-T1 streaming proxy; E20-T2 untrusted-content shell and host side of the viewer protocol against a fixture renderer; E20-T3 Library frame on fixtures, with the interim owner-pairing transport for read-only operations | Preparation | Consumer | Gul plan registration (amended for D40–D46, D50) |
| Haeryong | EPIC-014 cockpit service profile: TASK-014-01 contracts, ADRs and operation manifest; TASK-014-02 socket listener, cockpit principal and client-context audit; TASK-014-03 renderer shell-origin registry and principal-ended close; TASK-014-04 third client transport and consumable screen build; TASK-014-05 correlation context refs and the Epic gate and producer delivery records | Tool | Producer | haeryong `c55db15` |
| Gul | E21 Integrate the Haeryong service profile: E21-T1 adapter and cockpit principal; E21-T2 published screens; E21-T3 remote reading; E21-T4 lifecycle and intake; E21-T5 INIT-02 acceptance | Integration and verification | Consumer, acceptance | Gul plan registration (amended for D40–D46) |

## 3. Order and gates

1. Gul E20. Entry: INIT-01 Completed. No tool Epic is needed.
2. [Non-member predecessor] Haeryong EPIC-013 (Planned, v0.1.1).
3. Haeryong EPIC-014. It closes on its own deliverables and makes no Gul
   observation (D39). E20's fixture renderer and acceptance harness are
   available to Haeryong while it runs.
4. Gul E21. Gate K2: Haeryong EPIC-014 complete, supplying the Haeryong
   revision, the machine contract digest, the manifest and error table, and
   the version and digest of the consumable screen and viewer build.

Decisions: D15, D16, D21, D33, D39, D45, D46, D50. External members: none.
Haeryong's real-Gul-shell renderer gate, TASK-015-05, is not part of INIT-02.
It runs inside Haeryong EPIC-015 in INIT-08, against the Gul release that E32
produces (D45).

## 4. Entry criteria

- INIT-01 is Completed.
- Master authorizes INIT-02.
- Haeryong EPIC-013 is Completed in Haeryong's roadmap before EPIC-014
  starts; it does not hold E20.

## 5. Acceptance (E21-T5)

### 5.1 Environment

- Gul: the E21 candidate with isolated data directory and port. E20 has
  already passed scenarios 2–4 and 10 against the fixture renderer.
- Haeryong: the delivered EPIC-014 binaries and their pinned machine contract
  and screen build. Master approved the release `haeryong` binary (`9e9e9227`)
  for Track A and the `haeryong-test-state` twin (`ccc83147`) for Track B.
  Both use an isolated profile and the same fixture Library. Track A denies
  version and draft render Opens before dispatch.
- The cockpit principal on the K2 Unix socket. Scenario 9 uses the E20
  record for prior behavior and a legacy-config canary for the cutover.
- An owner registers `http://127.0.0.1:17425` for Gul.app,
  `http://127.0.0.1:17426` for Gul-dev and the installation's Tailnet HTTPS
  origin. The release binary uses `cmd/haeryong/state_prod.go` and resolves
  `origin-state` from the account returned by `getpwuid`. For this campaign
  the twin uses `cmd/haeryong/state_test_state.go` and points
  `HAERYONG_TEST_STATE_DIR` to the isolated Track B directory. Both tracks
  bind to loopback and compare the protected directory trees before and after.

### 5.2 Scenarios

1. **Local read.** In Gul.app, open the Library, search, follow a reference,
   and move a reading position. Expected: Haeryong's screens render through
   Gul's client transport; values match Haeryong's own reads.
2. **Render session.** Open a document. Expected: no render session before
   the click; after it, the content runs on a renderer origin in a frame
   whose `frame-src` and `form-action` list only that session's content
   origins.
3. **Remote mapped read.** Repeat scenario 2 from the phone for the mapped
   version. Expected: the per-version mapped origin renders with Gul's shell
   as the parent.
4. **Remote unmapped read.** Open the unmapped version from the phone.
   Expected: the attachment fallback, with attachment headers; nothing
   rendered inline.
5. **Review, Revisit and Notes.** Record a review, a revisit and a note from
   the phone. Expected: Haeryong owns and returns the new state; Gul keeps no
   copy beyond memory.
6. **Lifecycle.** Trash and then purge a document, and delete a note.
   Expected: a two-step plan showing Haeryong's impact, then commit; each
   destructive commit asks for step-up remotely.
7. **Configuration.** Try a configuration commit from the phone, then in
   Gul.app with step-up and confirmation. Expected: refused remotely;
   carried out by Haeryong locally (D33).
8. **Local intake.** In Gul.app, import a fixture directory and download a
   file through native dialogs. Expected: Haeryong ingests the directory;
   the download streams with `Range` and `ETag` passed through. The campaign
   verifies import and save with WKWebView injected pickers and verifies
   `Range` and `ETag` through the remote download API. AppKit dialog clicks
   and physical handset checks remain unverified.
9. **Interim transport retired.** Before the cutover (as E20-T3 recorded),
   the owner-pairing bearer served reads and Gul refused writes. After E21-T1,
   the bearer is no longer used and no fallback to it occurs, even when the
   socket fails (R2-12, R3-15).
10. **Principal end.** Log the phone's Gul session out while a render session
    is open. Expected: Haeryong closes the render session; the frame stops
    loading content.
11. **AI and cost.** With and without `features.ai` in the fixture manifest.
    Expected: AI areas hidden without it; a cost-marked operation never runs
    without the user's explicit action.
12. **Dolgorae disabled and absent (D50).** Verify three cases in an isolated
    home: (a) with `dolgorae` on `PATH` and `dolgorae_enabled=false` (and
    separately with `dolgorae_auto_start=false` and no running daemon), start
    Gul, register a Workspace (or an enabled non-Dolgorae cockpit tool such as
    Haeryong), complete desktop initial setup, open `/workspaces`, and run
    local and remote Haeryong Library reads and rendering; expected: Gul never
    spawns `dolgorae serve`, registration, initial setup, `/workspaces` and the
    Library all pass, and Dolgorae-only areas show an explicit disabled or
    stopped state without failing other areas; (b) with default config (omitted
    `dolgorae_enabled`/`dolgorae_auto_start`, preserving D32 defaults) and no
    `dolgorae` binary or daemon installed, confirm the same registration,
    initial setup, `/workspaces` and Library checks pass; (c) with an external
    `dolgorae serve` already running and connected, toggle
    `dolgorae_enabled=false` live in Mac desktop Settings without restarting
    Gul; expected: Dolgorae session RPCs fail closed immediately, `Settings`
    responds without probing Dolgorae, the external `dolgorae serve` keeps
    running, and `/workspaces` and the Library continue working.

### 5.3 Negative, security and privacy checks at the remote boundary

- No renderer origin equals a Gul origin; no credential, cookie value or
  session secret enters a frame, a URL or a `postMessage` payload.
- Gul's session cookie scope against renderer ports follows Master's answer
  to specification item 10 (R1-01); without an answer, the scenario records
  the residual exposure instead of passing it.
- Host paths in Haeryong's configuration view and other reads do not reach a
  remote response (R3-09). Both remote `library-annotations` reads,
  `Cockpit.Invoke` and `Library.Console`, suppress all six path canaries
  confirmed in K2 while preserving clean Note text and page locations.
- Untrusted text in the Library is rendered escaped in Gul's own frame.

### 5.4 Absence, busy and incompatibility states

Stop Haeryong, then register an incompatible contract digest. Expected: only
the Library area is unavailable or incompatible; chat and other areas keep
working. A job in progress shows busy and can be cancelled.

### 5.5 Evidence

The pre-commit package binds Candidate.app (`9c3a9ebcf6bd3d1cf182fd03f357f0357e7a7035b9d1308d6d4b28d308c37613`) to the E21-T5 working inventory through `git_head` (`7e9119ea9eac08f37ed1d3b622fdc3cbee46541c`) and the per-path SHA-256 values in `tracked_files` and `untracked_files`. Committed assembled validation remediation `4504bfa96d62ff2178460262c60f1901c14b5e6c` preserves all five built product and harness files byte-for-byte relative to that `Candidate.app` build, changing only the five documentation files and the placed six-file promoted evidence package post-build. The package also records the companion and tagged WKWebView test digests, producer pins, scenario results, frame policies and redacted observations.

[E21-T5 live acceptance evidence](../../evidence/aquarium/E21-T5/external-handoff/9c3a9ebcf6bd3d1cf182fd03f357f0357e7a7035b9d1308d6d4b28d308c37613/manifest.json)

## 6. Completion criteria

INIT-02 completes when Gul E20, Haeryong EPIC-014 and Gul E21 are Completed
and E21-T5 has passed (D44).

## 7. Open decisions and risks

- Specification item 5: the fixed loopback port of Gul.app and the Tailnet
  shell origin are chosen in E20-T2.
- Specification item 10 (R1-01): renderer cookie scope (E20-T2 with Haeryong
  TASK-014-03). Decided by Master on 2026-12-03: accept the v1 shared-Tailnet-hostname
  residual cookie-scope risk, defended with strict `Origin` and `Sec-Fetch-*`
  checks in Gul plus zero credential/secret exposure in frames, URLs or
  `postMessage` payloads.
- Specification item 13 (R2-07): where remote AI spending permission is
  recorded (E21-T1 with Haeryong TASK-014-01). Decided by Master on 2026-12-03:
  Haeryong's manifest marks AI-spending operations with `cost: "provider"` and
  `requires: features.ai`, while Gul enforces remote AI-spending permission via
  a Mac-local Settings toggle (default `false`) under the D16 ceiling.
- Dossier Section 10 items for E20 and E21: R2-04, R3-15, R1-17, R2-08,
  R1-18/R2-18; R2-05/R3-05 now sits in INIT-08.
- Haeryong lists as not established whether Gul's desktop shell can frame
  local renderer origins without a fixed loopback origin, and the release
  that carries each Epic.
- Coordination note: Haeryong's plan still pairs TASK-015-05 with the earlier
  Gul E21-T6 against an E21 build (D39). Gul does not change it (D41); the
  coordinator has Haeryong correct it in its own amend.
- Coordination note (Haeryong EPIC-012 / TASK-012-05, registered by haeryong
  `e026768`): Haeryong keeps AI off by default (`ai.enabled: false`), where no
  Haeryong-owned Dolgorae process or socket exists. Confirm during
  `TASK-012-05` that even when `ai.enabled: true`, a missing or failed Dolgorae
  binary degrades AI to unavailable instead of preventing Haeryong daemon
  startup or Library viewing.

## 8. Coordination

- At Haeryong EPIC-014 start, after E20 is complete: a Sorage Handoff to
  Haeryong with INIT-02 and its capability; the K2 deliverables Gul pins;
  the E21-T5 scenarios; E20's fixture renderer and harness, which Haeryong may
  test against; the open items Haeryong co-owns (items 10 and 13, R3-09,
  R1-17); D45, under which TASK-015-05 runs inside EPIC-015 against the
  Gul release E32 produces and no longer pairs with a Gul Task; and the
  `TASK-012-05` degraded-Dolgorae viewer-survival check for Haeryong's later
  EPIC-012 work.
- EPIC-013 needs no Handoff; it is not a member.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Registered under D40–D46 |
| 2026-12-02 | Amended under D50: added `E20-T0` (Dolgorae-optional cockpit decoupling), acceptance scenario 12 (`Dolgorae disabled and absent`), and the Haeryong `TASK-012-05` degraded-Dolgorae viewer-survival note |
| 2026-12-03 | Master authorized INIT-02 (`Active`), confirmed Haeryong non-member predecessor `EPIC-013` Completed (`fd7823b`), settled Spec item 10 (R1-01: accept shared-Tailnet-hostname residual cookie risk with strict `Origin`/`Sec-Fetch-*` checks) and Spec item 13 (R2-07: Haeryong manifest `cost: "provider"` + `requires: features.ai` paired with Gul Mac-local remote-AI toggle defaulting `false`), authorized Sorage Handoff after E20 and isolated Haeryong `fd7823b` build for E20-T3, and opened Phase 1 (`Gul E20`). |
| 2026-12-03 | Completed Phase 1 (`Gul E20`): member Tasks `E20-T0` (`430eea61`), `E20-T1` (`b825331d`), `E20-T2` (`4b1a31f6`), `E20-T3` (`4212ac22`), and assembled integration validation remediation (`9c44dbb8`), verified with full `make test`, `make test-library-shell` (scenarios 2–4 and 10, R1-01 shared Tailnet cookie header observed with zero frame/URL/postMessage credential leaks), and isolated live D18 read-only verification against Haeryong `fd7823b` (`internal/host/haeryong_owner_pairing_live_test.go`). Confirmed E20-T2 shell origins for Haeryong `EPIC-014`: desktop `Gul.app` fixed loopback HTTP `http://127.0.0.1:17425` (`Gul-dev` `17426`) and installation-configured Tailnet Serve HTTPS origin; Spec item 13 (R2-07) §5.2 wire notation recorded as `cost: "provider"` with `requires: features.ai`. Reusable fixture renderer and acceptance harness coordinates for `EPIC-014`: `test/acceptance/library/README.md`, `test/acceptance/library/fixture-renderer/`, `test/acceptance/library/cmd/fixture-host/main.go`, `frontend/browser/verify-library-shell.py`, `make test-library-shell`, and opt-in native Wails probe `internal/desktop/native_wails_test.go` (`GUL_RUN_NATIVE_WAILS_TEST=1`). Ready for Phase 2 (`Haeryong EPIC-014`) handoff. |
| 2026-12-03 | Completed Phase 2 (`Haeryong EPIC-014`) and satisfied Gate K2: sent Gul → Haeryong Sorage Handoff (`2b4ad696-36f0-40b7-bf72-d6d0ccc786a0`, rev 1); Haeryong completed all five member Tasks (`TASK-014-01` `7491800`, `TASK-014-02` `ec4b233`, `TASK-014-03` `6d302d2`, `TASK-014-04` `4bab904`, `TASK-014-05` `93391df`) and assembled offline validation (`docs/testing/epic-014-cockpit-gate.md`, docs-only closeout `1f612e7da5cbdeea94d9fe9283815ca9e07501f1`). Pinned immutable K2 deliverables verified from clean archive `93391dff79d65f6f696c8c6758d0d7abbe864d09`: (1) isolated release-mode `haeryong` binary (`0.1.1-epic014`, `darwin/arm64`, `CGO_ENABLED=0`, SQLite schema rev 31, skill `1.4.0`) SHA-256 `9e9e92272a10fef2dfcb1c363b7c1a4f3c83687ab5fc18202dc9b51c5804f98d`; (2) R1-19 machine contract (`tests/contracts/schema.json`) `sha256:d1123e440f7d380ed75114e5de1ed77ecc53314c0887bd4706f9498f900af03f`; (3) operation manifest & static error table (`tests/contracts/operation-manifest.json`) `sha256:cc9dfc8a3bbbeb0c784b2165828277b5689ad09e49fe97183bebbb92c9ba996c`; (4) consumable screen & viewer build `frontend/consumable/` (`haeryong-consumable/v1` `1.0.0`, `build_sha256` `sha256:c299906fed2f448ed40a9fbd5bdfc72de2d1f58e35a22b815caf55327fca5a03`, `interface_sha256` `sha256:3290fd084e869ff19dfd7843b3ddbd830de1a249957c45783c6bab9ad676a736`, `inputs_digest` `b6ee80c0d489325b7eec8df63028f6754bda903023d4117202d8403dc35b9998`). Gate K2 satisfied; opening Phase 3 (`Gul E21` and `E21-T5` INIT-02 acceptance). |
| 2026-12-04 | E21-T1 completed the K2 socket cutover from D18. E21-T2 completed the Library console, E21-T3 the mapped renderer and attachment path, and E21-T4 the lifecycle, configuration and local intake panels. See the [implementation memo](../implementation-memo.md#e21-t1-haeryong-k2-adapter). |
| 2026-12-04 | E21-T5 passed S1–S12 and §5.3–§5.4 in one live campaign against both K2 pins. The [promoted evidence](../../evidence/aquarium/E21-T5/external-handoff/9c3a9ebcf6bd3d1cf182fd03f357f0357e7a7035b9d1308d6d4b28d308c37613/manifest.json) records the build-time file inventory, zero Track A version and draft Opens, and both protected-tree comparisons. |
| 2026-12-04 | Completed Phase 3 (`Gul E21`) and `INIT-02`: member Tasks `E21-T1` (`28815d32`), `E21-T2` (`e9a4dbba`), `E21-T3` (`4d63b08a`), `E21-T4` (`574f509b`), `E21-T5` (`7e9119ea`), and assembled integration validation remediation (`4504bfa9`, unifying R3-09 `library-annotations` filtering across `Cockpit.Invoke` and `Library.Console` and refreshing [E21-T5 live acceptance evidence](../../evidence/aquarium/E21-T5/external-handoff/9c3a9ebcf6bd3d1cf182fd03f357f0357e7a7035b9d1308d6d4b28d308c37613/manifest.json)). All 12 scenarios, §5.3, §5.4, and post-placement verification gates passed; physical handset and manual AppKit `NSOpenPanel`/`NSSavePanel` dialog clicks remain honestly recorded as `unverified`. |
