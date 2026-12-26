# INIT-08: Web UI retirement

| Field | Value |
| --- | --- |
| Order | 8 of 8 |
| Status | Active |
| Package | Gul E32 (preparation, ending with the Gul release) → Haeryong EPIC-015; Sorage EPIC-027 → Gul E33 (integration and verification) |
| Acceptance Task | Gul E33-T1 |
| Index | [Initiatives](README.md) |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md), Section 4.9 (consumable screen-package refresh and `R2-05`/`R3-05` handover clauses superseded by D53 and this file) |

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
| Gul | E32 Prepare the web UI retirement and the Gul release: E32-T1 Gul-native `EPIC-012` Wiki Manager UI wired into the `E34-T5` reserved slot over Haeryong's backend API/CLI/schema/manifest (no consumable screen build; R2-05/R3-05 closed by D53); E32-T2 parity preflights for Haeryong and Sorage (and non-contiguous `Release scope:` validator support); E32-T3 the Gul release through `$aquarium:release-handler` | Preparation | Consumer | Gul plan registration (amended for D40–D46, D53) |
| Haeryong | EPIC-015 retirement: TASK-015-05 assembled cockpit profile with a real Gul shell (its first Task, run against the E32 release); TASK-015-01 browser-driven verification moved off the trusted UI; TASK-015-02 trusted UI serving, Browser Connect pairing and browser-only configuration removed; TASK-015-03 Companion retired (screen-source handover retired under D53); TASK-015-04 headless release qualified through a real Gul release | Tool | Producer | haeryong `c55db15` (amended for D53) |
| Sorage | EPIC-027 Web UI retirement (intended v0.2.0): TASK-184 parity evidence, ADR-0043 and client obligations; TASK-185 `sorage web` removed; TASK-186 source and build removed; TASK-187 journeys re-homed; TASK-188 v0.2.0 qualification and upgrade drill | Tool | Producer | sorage `491fffc` |
| Gul | E33 Accept Gul-only use: E33-T1 INIT-08 acceptance | Integration and verification | Consumer, acceptance | Gul plan registration (amended for D40–D46) |

## 3. Order and gates

1. [Non-member predecessor] Haeryong EPIC-012, the provider-neutral wiki
   manager through Dolgorae (backend API, CLI, configuration, schema, and
   `operation-manifest.json` surfaces under D53; executes against a pinned local
   `dolgorae` revision binary with `minimum_version` floors and expanded
   standing Agy gate approvals under Haeryong's 2026-12-24 owner amendment,
   requiring no interim Dolgorae or Aquarium release prior to INIT-08). It
   depends on EPIC-014 (INIT-02), so Haeryong may run it during INIT-03..INIT-07,
   where Haeryong has no member Epic (D44). Haeryong's order is EPIC-013,
   EPIC-014, EPIC-016, EPIC-017, EPIC-018, EPIC-019, EPIC-012, EPIC-015 (D21
   and subsequent Haeryong owner amendments).
2. Gul E32. Entry: INIT-07 Completed, standalone Gul Epic `E35` ([Test Optimization](../todo/GUL-TEST-OPTIMIZATION.md), outside Initiatives under D45) Completed, and gate K8: Haeryong EPIC-012
   complete. E32 ends with the Gul release (E32-T3).
3. Tool Epics, which may overlap if Master chooses: Haeryong EPIC-015, whose
   own preflight and TASK-015-05 renderer gate run against the E32 release;
   Sorage EPIC-027, whose gate is EPIC-026 complete and Master's record that
   Gul ships Handoff and Memo parity (E29-T3, E32-T2).
4. Gul E33. Gate K9: Haeryong EPIC-015 and Sorage EPIC-027 complete.

Decisions: D15, D18, D21, D39, D45, D46. External members: none.

## 4. Entry criteria

- INIT-07 is Completed and standalone Gul Epic `E35` (`E35-T1`..`E35-T5`, outside Initiatives under D45) is Completed in Gul's [roadmap](../roadmap.md).
- Master authorizes INIT-08, and separately authorizes the Gul release of
  E32-T3 through its release workflow.
- Haeryong EPIC-012 is Completed, delivering its backend API, CLI,
  configuration, schema, and `operation-manifest.json` surfaces (zero Haeryong
  web UI screens required under D53).

## 5. Acceptance

### 5.1 E32 exit: refresh, preflights and the release

- E32-T1 implements Gul's native `EPIC-012` Wiki Manager UI (provider status,
  gate outcomes/evidence, owner approvals, persona/note management, and manager
  proposals) into the navigation/view slots reserved by `E34-T5`,
  pinned to Haeryong `EPIC-012`'s delivered schema/manifest digests. Remote
  exposure is bounded strictly to operations admitted into Interface Set §10 by
  Master decision upon `EPIC-012` delivery, marked `remote: true` in Haeryong's
  manifest, and permitted by the tool registration's remote toggle; `providers`
  and non-admitted actions remain Mac-local only (`remote: false`).
  Specification item 11 (`R2-05`/`R3-05`, screen-source handover) is closed as
  retired by D53.
- E32-T2 runs the parity preflight Haeryong's EPIC-015 defines against the
  release candidate: Library, search and Reader; Review, Revisit and Notes;
  import and download; Drafts and Maintenance; the EPIC-012 wiki-manager
  surfaces; Settings; Lifecycle. Each is Pass, Fail or Indeterminate, with
  evidence. It repeats the INIT-06 Handoff and Memo journeys for Sorage. It
  also extends `scripts/check-sot.mjs` and `scripts/test-sot.mjs` so Roadmap §8
  `Release scope:` can express non-contiguous completed Epic sets (e.g.,
  `E0..E31, E34, E35`) before `E32-T3` cuts the release. The records go to both
  tools; a Fail or Indeterminate keeps Haeryong's TASK-015-01 from starting
  under Haeryong's own rule.
- E32-T3 produces the Gul release through `$aquarium:release-handler`, with
  local directory import and file download covered (TASK-015-03 waits for
  them), and records its identity for both tools.

### 5.2 E33-T1 environment

- Gul: the E32 release, or an E33 candidate from the same release line, with
  isolated data directory and port.
- Sorage v0.2.0 (the delivered EPIC-027 build), pinned, with an isolated home
  migrated from a v0.1.7 home.
- Haeryong's delivered EPIC-015 build without its web UI or Companion,
  pinned, with an isolated profile migrated from the Gate K10 (`EPIC-018`)
  profile baseline (preserving historical K2 `EPIC-014` schema rev 31
  continuity).
- A remote phone browser and Gul.app. No real `~/.sorage` or Haeryong
  profile.

### 5.3 E33-T1 scenarios

1. **Upgrades.** Upgrade the isolated Sorage home from v0.1.7 to v0.2.0 and
   the Haeryong profile from the Gate K10 (`EPIC-018`) build to the EPIC-015
   build. Expected: Gul re-reads identities, shows both compatible, and every
   INIT-06, non-superseded INIT-02, and `E34-T5` ([Overhaul](../todo/GUL-OVERHAUL.md)
   §3) journey still passes.
2. **Sorage only through Gul.** Run every INIT-06 scenario. Expected: pass,
   with the former Web UI routes absent (`sorage web` gone).
3. **Haeryong only through Gul.** Run all non-superseded INIT-02 Library
   journeys (search, references, Review, Revisit, Notes, reading position,
   Lifecycle, local intake, Dolgorae-optional), the `E34-T5` ([Overhaul](../todo/GUL-OVERHAUL.md)
   §3.2) single-gateway opaque-sandbox rendering and Local/Remote Draft Reader
   journeys (superseding INIT-02 S2–S4 per-version mapping and separate-origin
   checks under D54/D55), and the `EPIC-012` Wiki Manager journeys: locally for
   all supported surfaces and remotely strictly for operations admitted under
   §10, marked `remote: true` in Haeryong's manifest, and enabled by Gul's
   remote toggle (with non-admitted operations such as `providers` failing
   closed `403` remotely). Expected: pass, with the trusted UI routes, Browser
   Connect pairing, and Companion absent.
4. **Local intake without the Companion.** Import a directory and download a
   file in Gul.app. Expected: pass through Gul's native dialogs.
5. **Removed surfaces stay removed.** Request each removed web route and the
   pairing endpoint directly. Expected: absent, and no Gul journey calls them.

### 5.4 Negative, security and privacy checks at the remote boundary

All INIT-06 remote-boundary checks, all non-superseded INIT-02 remote-boundary
checks (host-path suppression, escaped untrusted text, zero credential/secret
leakage), and all `E34-T5` ([Overhaul](../todo/GUL-OVERHAUL.md) §3.3) I6 v2
single-gateway opaque-sandbox proxy and remote Draft/Wiki-Manager boundary
checks (superseding INIT-02 §5.3 separate-renderer-origin and
shared-Tailnet-port cookie checks under D54) repeat on the upgraded builds.
Remote calls to Mac-local `EPIC-012` operations (including `providers`) and
Draft `PATCH`/uploads/imports/`admin_config` fail closed (`403`). No interim
owner bearer remains usable after pairing is removed.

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

- **R2-05/R3-05, specification item 11 (closed by D53).** Retired on
  2026-12-18: Gul owns all Aquarium tool UIs natively (standalone Gul Epic
  `E34`, `E34-T5` retires `vendor/haeryong-k2` / `frontend/consumable`), so no
  screen source handover occurs at `TASK-015-03`.
- **Release authority.** E32-T3 needs Master's release authorization, and
  E18-T1's release-scope rule (D24) must say which Tasks that release counts.
- **Coordination note: Haeryong's plan.** It still records TASK-015-05 as
  paired with the earlier Gul E21-T6 against an E21 build (D39). Under D45
  the gate runs inside EPIC-015 against the E32 release. Gul does not change
  it (D41); the coordinator has Haeryong correct it in its own amend.
- **EPIC-012 API-only delivery (settled by D53).** Haeryong `EPIC-012` delivers
  backend API, CLI, configuration, schema, and `operation-manifest.json`
  surfaces only (no consumable screen build); Gul `E32-T1` owns the native
  Wiki Manager UI.
- **Handoff compose (specification item 14)** decides whether Sorage's
  retirement removes or re-homes those journeys (Sorage TASK-184, TASK-187).

## 8. Coordination

- At E32 start: a notice to Haeryong that K8 is satisfied and which
  `EPIC-012` schema/manifest digests Gul's native Wiki Manager UI pins, at
  Master's direction.
- At Haeryong EPIC-015 start, after E32 is complete: a Handoff to Haeryong
  with INIT-08, D45's rule that TASK-015-05 runs inside EPIC-015 against the
  E32 release, the release identity, the E32-T2 preflight record, and D53's
  closure of item 11 (`R2-05`/`R3-05`, zero screen-source handover).
- At Sorage EPIC-027 start: a Handoff to Sorage with INIT-08, the INIT-06
  parity record and the E32-T2 Sorage preflight, the release identity,
  scenarios 2 and 1, and the request for the delivered v0.2.0 identity.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Registered under D40–D46 |
| 2026-12-18 | Amended under D53–D55: retains Order 8 of 8; retired consumable screen package mount and `R2-05/R3-05` screen-source handover; updated Gate K8, `E32-T1`–`E32-T2`, and `E33-T1` to Gul-native `EPIC-012` Wiki Manager UI over Haeryong backend API/CLI/schema/manifest and `E34-T5` I6 v2 single-gateway acceptance checks |
| 2026-12-22 | Recorded standalone Gul Epic `E35` ([Test Optimization](../todo/GUL-TEST-OPTIMIZATION.md), outside Initiatives under D45) executing between Completed `INIT-07` (`E31`) and `E32` entry, and updated `E32-T2`'s non-contiguous `Release scope:` example to `E0..E31, E34, E35` |
| 2026-12-25 | Master authorized `INIT-08` (`Status: Active`, Sorage Channel `init-08-co` `40214ef3-25f7-4a9e-8f12-2566739fed11`) with Option B (`E32-T3` cuts and qualifies the local packaged `Gul.app` release artifact while deferring push/tag/hosted Release until post-`INIT-08`) and Mac-local-only `EPIC-012` Wiki Manager UI in `E32-T1` (all 20 new `EPIC-012` manifest ops `remote: false`; future remote access tracked in `deferred-feedback`). Gate K8 satisfied by Haeryong `EPIC-012` Completed (`0b7a39f`, post-closeout remediation `090b78e686329cbbeddf3a43e8ac0a5f5dc546ec`): isolated clean-archive binary `../.producer-packets/init08-bins/haeryong-epic012/haeryong` (`0.1.1-epic012`, `darwin/arm64`, `CGO_ENABLED=0`, `-trimpath`, SQLite rev `35`, SHA-256 `58cac8de865d04c8fbdd7d115b81adf2d0b80e5384e86c7872aa37a8e9e17c05`), `schema.json` `sha256:7ed7e3a166e51951c48f0f2fc1baad0cf1d136a6343cb3525cfdf14df13cd573`, `operation-manifest.json` (`223` ops, `40` errors) `sha256:5d165efd4e0d42688557bfbacdb6a25afd4443282b87c16e44978f2ff91c9c90`, `response-sensitivity.json` unchanged `sha256:0925edb704cc6ae680b008ddf93ba22c900173c50bfd1976194215d173abe288` |
| 2026-12-26 | Gul `E32` Completed (`6126ea19`, Option B local `v0.1.1` release `4294d861` -> rebuilt `5624be70` after fixing real Haeryong `/rd/` draft preview `DraftChannel` handshake caught in `TASK-015-05`; pinned `../.producer-packets/init08-bins/gul-e32-release/Gul.app` SHA-256 `c32a0c7a23b9386f3629fb960082cdc106345b2da7aaf02dacaef7a54ba3d610`, `package-manifest.json` SHA-256 `4545849511a5d1f39b6e27642d6fb713d8c4d0c78eb341f0c9de1b7a6d9f0092`, `source.dirty: false`). Sorage `EPIC-027` Completed (`b5da769ab465322d44456c3324269f368de57907`, Handoff `4c6e6b41-661e-4110-bcf5-a6a108458bab` `completed`, pinned `../.producer-packets/init08-bins/sorage-epic027/sorage` `62c7f270` signed SHA-256 `5fed19c57521981c99f76af827336b91c1b01647ed4445dc51512804378e711e`, `openapi-v1.json` `sha256:1ff2e45ea03e3cd4fd45b25ff4851ca971905fad74c7dc6d1bd56f8a7ff88b3a`, `/aquarium/v1/operations` `sha256:5644910baa010837319ebb32a2a210182fa54da79a061eba766bc9e99dbe7d27`, `71` ops). Haeryong `EPIC-015` started via Handoff `45b59a17-7bb3-4593-bbde-10813d1d7f03`; `TASK-015-05` Completed (`777ff850` on `5624be70`); Master's 2026-12-26 Owner Disposition adopted `5624be70` and approved `TASK-015-01..04` entry with the 6 D16/CLI/MCP-retained sub-items remaining outside Gul and `EPIC-012` exit gate `d480e563` covering live LLM manager runs |
| 2026-12-26 | `E32-T3` Option B local `v0.1.1` release qualification prepared: Roadmap §8 `Release scope: E0..E31, E34, E35`, `scripts/package-app.sh` `VERSION = "0.1.1"`, and `CHANGELOG.md` settled as `## v0.1.1 - 2026-12-26` (historical `docs/required-specs.md` §7 `REQ-QA-006` disposition rows remain pending, matching `v0.1.0` / `2c87e39`, so this local artifact makes no `--release-readiness` disposition claim); final clean-tree local packaged `Gul.app` target `../.producer-packets/init08-bins/gul-e32-release/` (built post-commit on clean `HEAD`). Push, Git tag, hosted GitHub Release, and global `/Applications/Gul.app` installation remain explicitly deferred until post-`INIT-08` per Master's 2026-12-25 decision |
| 2026-12-26 | **Gate K9 satisfied**: Haeryong `EPIC-015` Completed (`TASK-015-05` `777ff850`, `TASK-015-01` `894529a1`, `TASK-015-02` `30c3f669`, `TASK-015-03` `2ccda545`, `TASK-015-04` `07772043`, docs-only closeout `c70eec6d1e716e7ada4a202eb64f091534a5dc3b`; Handoff `45b59a17-7bb3-4593-bbde-10813d1d7f03` `completed`; full uninterrupted Node-free `make test` `17m56s` + `make test-deploy` `52m29s` `0 DATA RACE` PASS; isolated clean-archive headless binary `../.producer-packets/init08-bins/haeryong-epic015/haeryong` `0.2.0-epic015` / `07772043`, SQLite rev `36`, SHA-256 `d3fa9887ba419d8ba49bfc9bb07d060e7526e65c6a3f21a80bb2dc5902ad0adf`; Option A frozen contracts `schema.json` `sha256:7ed7e3a1...`, `operation-manifest.json` `sha256:5d165efd...`, `response-sensitivity.json` `sha256:0925edb7...` byte-identical to K8; `haeryong-loader-v3` `d310fd58...`; closeout dispositions recorded: 3 non-`E32-T2` surfaces remain Haeryong CLI/API-only and `Gul.app` desktop directory import & file download without Companion is verified in Gul `E33-T1` Scenario 4 via real Gul React UI in macOS Wails WKWebView with injected picker + packaged `-tags release` `WailsLibraryPicker` bootstrap, with OS-level AppKit modal clicks disclosed `unverified`). Alongside Sorage `EPIC-027` (`b5da769a`, `../.producer-packets/init08-bins/sorage-epic027/sorage` `5fed19c5...`, updated `openapi-v1.json` `1ff2e45e...` & `/aquarium/v1/operations` `5644910b...` `71` ops), Gate K9 is satisfied and Gul `E33` (`E33-T1`) is ready for execution |
| 2026-12-26 | **Gul `E33-T1` Completed (`E33` In Progress pending Whole-Epic Validation & closeout; `INIT-08` remains `Active`)**: re-pinned Gul's Sorage contract and manifest to Gate K9 `Sorage EPIC-027` (`openapi-v1.json` `sha256:1ff2e45ea03e3cd4fd45b25ff4851ca971905fad74c7dc6d1bd56f8a7ff88b3a`, `aquarium-operations.json` `sha256:5644910baa010837319ebb32a2a210182fa54da79a061eba766bc9e99dbe7d27`, `71` ops [`39` `remote: true`, `76` static error codes]; `session.exchange`, `handoff.upload`, `handoff.revise.upload` retired under Sorage ADR-0043 / Item 14 Option A), fixed WebKit `Referrer-Policy: no-referrer` same-origin `Origin` stripping in `frontend/src/platform/library-transport.ts` (`mode: "cors"` on relative same-origin Cockpit & Library POSTs), and passed the isolated `INIT-08` acceptance suite (`TestCockpitE33INIT08Acceptance`, `7/7` subtests `-race` PASS, plus real macOS Wails WKWebView real-React-UI `TestInit08WKWebViewLiveHaeryongEPIC015` PASS) covering Scenarios 1–5 (live upgrades `sorage-epic028 -> sorage-epic027` & `k10-haeryong-epic018` rev 31 -> `haeryong-epic015` rev 36 surviving into all downstream scenarios; `INIT-06` Sorage checks incl. live `handoff`/`memo`/`channel` paging, `review_note.remove`, `deletion_reject`, Memo `409`/`reopen`/`dismiss`, `replay-only`, `runtime.reload`, disconnect/reconnect, `Aquarium-Actor: user`/`Aquarium-Actor-Via: gul`, local `1440x900` + simulated `390x844` remote Chrome, with mid-stream TCP/UDS drop disclosed covered by `E29-T3`; non-superseded `INIT-02` Library incl. S10 logout `principal-end` invalidation, S11 AI-disabled `503 FEATURE_NOT_READY` vs non-AI Library [AI-enabled live runs covered by Haeryong `EPIC-012` exit gate `d480e563`], S12 D50 Dolgorae-disabled [uninstalled/live-toggle disclosed unexercised in E33], `get-drafts-id-file` attachment download + Overhaul §3.2 S1 [3 `diagnose` samples]/S2/S4/S5 [S3 completed in `E34-T3`/`E34-T5`] incl. Desktop Library Published Reader `1440x900` & Remote Published/Draft Readers `390x844` with exact `loader.js` SHA-256 `d310fd58...` + 20-op Mac-local `EPIC-012` Wiki Manager; packaged `-tags release` `Gul Candidate.app` desktop `WailsLibraryPicker` bootstrap + `gul diagnose --json` + real macOS Wails WKWebView real Gul React UI full-page `/cockpit/library` load, `NativeImport`/`NativeSave` with injected picker & Branch B `/r/`·`/rd/` without Companion; removed Sorage TCP+UDS+multipart-revise [`422 CONFIG_INVALID` JSON, 0 HTML] and Haeryong web/pairing/Companion routes absent with `0` Gul calls over UDS), §5.4 Overhaul §3.3 render-proxy header-stripping & upstream-`Access-Control-*` hygiene audit (`/r/`, `/rd/`, `loader.js`) & active K10 legacy owner bearer rejection (`401`/`404`), §5.5 absence/incompatibility/pre-upgrade-pin/pre-upgrade-binary (`sorage-v0.1.6` `502` `unavailable`, `sorage-epic028` & `k10-haeryong-epic018` `409` `incompatible`)/busy-429/D50 isolation, symmetric protected-tree audit, pre-teardown socket & real-PID `0/0/0` cleanup, and honest disclosures (`physical_handset: unverified`, `appkit_modal_click: unverified`, pending Master closeout disposition). Promoted redacted evidence: [evidence/aquarium/E33-T1/manifest.json](../../evidence/aquarium/E33-T1/manifest.json) |
| 2026-12-26 | **Gul `E33` Completed (`INIT-08` remains `Active` pending Initiative CO archival)**: Whole-Epic Validation passed (`ee-e33` `11/11`, 0 open findings) on committed `E33-T1` `ae704801a67a18258a1ddff9e40beb65789ab6ec` (`tree c35d3aee1aefb11f9f53b88a14d0da39a3538146`, promoted [evidence/aquarium/E33-T1/manifest.json](../../evidence/aquarium/E33-T1/manifest.json) `sha256:e7fb7d3f9b3c9a53f05fc98b5d686217015f0d3e63befe063ccd30d7b86155df`), reusing exact-tree `make test` (`486.5s`, exit 0), `make test-deploy` (`183.5s`, exit 0), `TestCockpitE33INIT08Acceptance` (`7/7` `-race`, `48.2s`, incl. real Gul React UI macOS Wails WKWebView `15.2s`), and `make test-sot` PASS, plus clean-tree post-commit `Gul Candidate.app` packaging (`source.dirty: false`, executable `sha256:ebf6fbcbc181b8a387310e9a7081b5c76e02ce806f3cf171a83177b8e653e619`, `package-manifest.json` `sha256:53eebff3af168dc93eebe48df9f535afd775bf12d35f2c8497df0ae47435c005d`, `verify-cli-smoke --verify-release` PASS). Initiative CO approved `E33` closeout (`init-08-co` seq 26) and dispositions `DISP-01` (`physical_handset: unverified`), `DISP-02` (`appkit_modal_click: unverified`), `DISP-03` (`init06_mid_stream_tcp_uds_drop` & `init02_s12_dolgorae_uninstalled_and_live_toggle`), and `DISP-04` (`E33-FB-001` recorded in [deferred-feedback.md](../deferred-feedback.md)). Option B local boundaries preserved (zero push/tag/GitHub Release/global install; `INIT-08` archival owned by Initiative CO) |
