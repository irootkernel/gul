# Gul: Sorage `v0.2.0` Contract Re-Pin & `TIDE` Cross-Reference Dossier (`E36`)

| Field | Value |
| --- | --- |
| Role | Implementation and acceptance dossier for standalone Gul Epic `E36` (`E36-T1`) |
| Initiative | Outside Initiatives under D45 (executes after Completed `INIT-08` [`E33`] while `Active Initiative: None`; preserves archived `INIT-01`..`INIT-08` and requires no new cockpit Initiative) |
| Roadmap | [Roadmap](../roadmap.md) (`E33` → `E36` [`E36-T1`] → official `Gul v0.1.1` release prep) |
| Authorities | [Roadmap](../roadmap.md), [Task Identities](../task-identities.json), [Cockpit Initiatives](../initiatives/README.md), [Cockpit Dossier](GUL-COCKPIT.md), [Aquarium interface set v1](../aquarium-interfaces/README.md), [Architecture](../architecture.md), [Required Specifications](../required-specs.md), [Operations](../operations.md), [Implementation Memo](../implementation-memo.md), [Deferred Feedback](../deferred-feedback.md), [TESTING.md](../../TESTING.md), `AGENTS.md` |
| Upstream producer | Released `sorage v0.2.0` (annotated tag `ef9897530caee98312f1b5f5093024e0a14c4840` → commit `070db9e40acc5546cb3871f2e20d577dd578fee1` `[REL] Release v0.2.0`, consolidating Sorage `EPIC-027`..`EPIC-030` / M12–M15) |
| Hard invariants | **Strict Stage 1 (`M-04` Step 3) boundary** (minimal `SVC-007` Sorage `v0.2.0` contract/manifest digest re-pin + 1-line `TIDE` cross-reference only; zero Stage 3 `TIDE-1` SemVer range migration, rate-cap changes, SQLite schema flattening, or `airlock` docking); **exact byte-for-byte `SVC-007` fail-closed integrity** (`openapi-v1.json` `sha256:ffa79fec...` and `aquarium-operations.json` `sha256:38292a68...`, `71` ops, `39` `remote: true`, `74` static error codes); **hermetic `unit` and `int` tiers** (`make test` and `make test-deploy` pass with zero external `.producer-packets`, live daemons, or user home access); **zero mutation of live user state** (`~/.sorage`, `~/.dolgorae`, `~/Library/Application Support/Gul`) |

This dossier is the single detailed execution authority for standalone Gul Epic
`E36` (`E36-T1`), registered on `2026-12-28` (promoting First Impact `UDT-002`)
so `agy` can implement and verify the `sorage v0.2.0` contract re-pin ahead of
the official `Gul v0.1.1` release.

## 1. Scope and Stage Boundary

1. **Why `E36` (`E36-T1`) exists:** `E33-T1` (`INIT-08` Web UI retirement
   acceptance) re-pinned Gul's Sorage `SVC-007` contract against the Gate K9
   producer packet `sorage-epic027` (`62c7f270`). Sorage subsequently completed
   `EPIC-029` and `EPIC-030` (7-cap abolition and `16 KiB` inline routing) and
   published official `sorage v0.2.0` (`070db9e40acc5546cb3871f2e20d577dd578fee1`).
   Because `EPIC-030` updated `openapi-v1.json` and retired two size-cap error
   codes from `aquarium-operations.json`, a Gul binary pinned to `EPIC-027`
   fails closed (`409` / `ToolIncompatible`) against released `sorage v0.2.0`.
2. **In-scope for `E36-T1` (Stage 1 / `M-04` Step 3):**
   - Re-pin Gul's embedded Sorage OpenAPI 3.1 schema and 71-operation /
     74-error manifest to official `sorage v0.2.0` across Go contracts,
     frontend tool-registry defaults, generated web bundle assets, tests, and
     Current-State documentation.
   - Retain the 1-line `TIDE` cross-reference in
     [Aquarium interface set v1](../aquarium-interfaces/README.md) §6 (`I4 — CLI observation profile`),
     already added at `E36` registration.
   - Preserve historical Gate K9 `EPIC-027` digests as explicit historical
     test constants in `E33` acceptance tests so pre-`v0.2.0` `sorage-epic027`
     is verified to fail closed (`ToolIncompatible` / HTTP `409`), while
     verifying live `sorage v0.2.0` UDS compatibility in an opt-in isolated
     test.
3. **Explicitly out of scope (deferred to Stage 3 `Gul v0.2.0`):**
   - Replacing exact 64-hex `pins.go` / `SVC-007` SHA-256 pins with `TIDE-1`
     (`version --contract --json`) SemVer range checks (`M-11` Stage A).
   - Exempting `desktopIngress` / `localIngress` from local mutation/read/stream
     rate caps, flattening `legacy_schema.go` (`v1..v21`), or migrating tool
     homes to `~/.root-kernel/<tool>` (`M-11` Stage A).
   - Docking `airlock v0.1.0` Cockpit Terminal routes (`M-12A`).
   - Tagging or publishing `Gul v0.1.1` (handled separately after `E36`
     completes via `$aquarium:release-handler`).

## 2. Verified `sorage v0.2.0` Contract Diff vs. Gate K9 (`EPIC-027`)

All figures below were verified directly against clean git tag `v0.2.0` in
`/Volumes/RootKernel/RootKernel/aquarium-tools/sorage` (tag object
`ef9897530caee98312f1b5f5093024e0a14c4840` → commit
`070db9e40acc5546cb3871f2e20d577dd578fee1`).

### 2.1 Artifact Pin Summary

| Artifact | Source Path in `sorage` (`v0.2.0`) | Gate K9 `EPIC-027` (`E33-T1`) | Official `sorage v0.2.0` (`E36-T1` Target) |
| --- | --- | --- | --- |
| OpenAPI 3.1 (`openapi-v1.json`) | `docs/specs/schemas/openapi-v1.json` | `241,470` bytes, `sha256:1ff2e45ea03e3cd4fd45b25ff4851ca971905fad74c7dc6d1bd56f8a7ff88b3a` | `242,018` bytes, `sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a` |
| Operation manifest (`aquarium-operations.json`) | `apps/daemon/test/contract/golden/aquarium-operations.json` | `32,731` bytes, `sha256:5644910baa010837319ebb32a2a210182fa54da79a061eba766bc9e99dbe7d27` (`71` ops, `39` `remote: true`, `76` `errors[]`) | `32,462` bytes, `sha256:38292a68da635cafb1afef1d2f94f41726ad598b9e4962012638ac7abc59dae4` (`71` ops, `39` `remote: true`, `74` `errors[]`) |
| Golden `/aquarium/v1/describe` | `apps/daemon/test/contract/golden/aquarium-describe.json` | `api[0].digest` = `sha256:1ff2e45e...`, `capabilities` = `["handoffs", "memos", "channels.read", "context_refs"]` | `api[0].digest` = `sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a`, `capabilities` unchanged |

### 2.2 Exact OpenAPI 3.1 Schema Changes (`EPIC-030` / `ff3077e`)

1. **`ConfigurationObject.properties.artifact`:** `"maxBytes"` removed from
   `required` (now `["externalSourcePolicy", "verifyChecksumOnFetch"]`), and
   `properties.artifact.properties.maxBytes` marked `"deprecated": true` with
   `"minimum": 1`.
2. **Raised `limit` maximum on list endpoints:** `GET /channels`,
   `GET /channels/{channel}/messages`, and `GET /memos` raised query parameter
   `limit.schema.maximum` from `200` to `9007199254740991`.
3. **Optional `limit` on `GET /handoffs/{id}/events` (`handoff.events`):**
   Added optional query parameter `limit` (`integer`, `minimum: 1`,
   `maximum: 9007199254740991`, default `50`) and removed `maxItems: 50` from
   `x-aquarium-list-continuation` and
   `x-aquarium-contract.listContinuation.handoff.events`.
4. **Gul router & projection impact (`0` functional edits required):**
   `internal/cockpit/router/sorage.go` (`SoragePolicies()`) enforces field-name
   allowlists without hardcoding a `200` numeric cap, and
   `frontend/src/platform/library-transport.ts` keeps `handoff.events` closed to
   `params: { id }` (relying on Sorage's server default `50`). Do not widen
   remote parameter surfaces or change `internal/cockpit/router/sorage.go` or
   `internal/cockpit/contracts/sorage_projection.go`.

### 2.3 Exact Operation Manifest Changes (`aquarium-operations.json`)

1. **Operations (`71` total, `39` `remote: true`):** `0` added, `0` removed,
   `0` modified. Every `id`, `method`, `path`, `remote`, `destructive`,
   `idempotency`, and sensitivity classification is identical to `EPIC-027`.
2. **Static Error Catalog (`76` → `74` entries in `errors[]`):** Exactly two
   error codes were retired in `sorage v0.2.0`:
   - `ARTIFACT_TOO_LARGE` (retired)
   - `CHN_TOO_LARGE` (retired)

   **Critical implementation trap:** `internal/cockpit/contracts/sorage.go`
   currently rejects any manifest where `len(manifest.Errors) != 76` inside
   `loadSorageContract` (`sorage.go:187`)! Updating only the SHA-256 constants
   without updating the `len(manifest.Errors)` guard from `76` to `74` will fail
   `loadSorageContract` at runtime and in unit tests.

## 3. Implementation Checklist for `agy` (`E36-T1`)

### 3.1 Roadmap Activation Before Code Edits

When starting `E36-T1`, transition `E36` and `E36-T1` from `Planned` to
`In Progress`, set `| Active Task | E36-T1 |` and `| Next | None |` in
[Roadmap](../roadmap.md), and keep `bash scripts/check-sot.sh` green.

### 3.2 Embedded Contracts and Go Verification (`internal/cockpit/contracts/`)

1. **`internal/cockpit/contracts/sorage/openapi-v1.json`:**
   Export exact bytes from `sorage` tag `v0.2.0`:
   ```bash
   git -C /Volumes/RootKernel/RootKernel/aquarium-tools/sorage show v0.2.0:docs/specs/schemas/openapi-v1.json \
     > internal/cockpit/contracts/sorage/openapi-v1.json
   ```
   Verify byte length `242018` and SHA-256
   `ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a`.
2. **`internal/cockpit/contracts/sorage/aquarium-operations.json`:**
   Export exact bytes from `sorage` tag `v0.2.0`:
   ```bash
   git -C /Volumes/RootKernel/RootKernel/aquarium-tools/sorage show v0.2.0:apps/daemon/test/contract/golden/aquarium-operations.json \
     > internal/cockpit/contracts/sorage/aquarium-operations.json
   ```
   Verify byte length `32462` and SHA-256
   `38292a68da635cafb1afef1d2f94f41726ad598b9e4962012638ac7abc59dae4`.
3. **`internal/cockpit/contracts/sorage.go`:**
   - Update `SorageContractPin` to
     `"sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a"`.
   - Update `SorageManifestPin` to
     `"sha256:38292a68da635cafb1afef1d2f94f41726ad598b9e4962012638ac7abc59dae4"`.
   - Update the error-catalog cardinality guard (`len(manifest.Errors) != 76`)
     to `len(manifest.Errors) != 74` (and update its error message accordingly).
   - Update the package/constant doc comment (`lines 14–17`) to cite official
     `sorage v0.2.0` (`070db9e4`, `71` operations, `39` `remote: true`, `74`
     static error codes with `ARTIFACT_TOO_LARGE` and `CHN_TOO_LARGE` retired).
4. **`internal/cockpit/contracts/sorage_test.go`:**
   - Update `len(manifest.Errors) != 76` → `!= 74` (`want 71 and 74`).
   - Add an explicit unit assertion verifying that retired codes
     `ARTIFACT_TOO_LARGE` and `CHN_TOO_LARGE` are absent from `manifest.Errors`.

### 3.3 Frontend Tool Registry & Reproducible Bundle (`frontend/` & `internal/delivery/web/dist/`)

1. **`frontend/src/tool-registry.tsx`:**
   - Update `sorageContractPin` (around line 25) to
     `"sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a"`.
2. **`frontend/src/settings.test.tsx`:**
   - Update the expected `sorageDefault.pin?.value` assertion (around line 80)
     to `"sha256:ffa79fec279c332984ed80ca3f408ecabccfe9f0bee5067725ec970b1c4a5a6a"`.
3. **Regenerate embedded web assets:**
   - Run `make generate-frontend` so `internal/delivery/web/dist/assets/gul.js`,
     `internal/delivery/web/dist/assets/gul.js.gz`, and
     `internal/delivery/web/dist/bundle-manifest.json` reflect the updated pin
     deterministically (required by reproducible-bundle checks in `make test`).

### 3.4 Historical `E33` Acceptance Constants & Opt-In Live `sorage v0.2.0` Verification

1. **Preserve historical `EPIC-027` constants in `internal/host/cockpit_e33_acceptance_test.go` (and `cockpit_e33_acceptance_helpers_test.go` if referenced):**
   - Follows the exact precedent established in
     `internal/host/cockpit_e31_live_test.go` when `E33-T1` superseded `E31-T1`'s
     `EPIC-028` pin: decouple historical `EPIC-027` packet expectations from
     live `contracts.SorageContractPin` / `contracts.SorageManifestPin` by
     defining explicit historical constants:
     - `e33SorageEPIC027OpenAPIDigest = "sha256:1ff2e45ea03e3cd4fd45b25ff4851ca971905fad74c7dc6d1bd56f8a7ff88b3a"`
     - `e33SorageEPIC027ManifestDigest = "sha256:5644910baa010837319ebb32a2a210182fa54da79a061eba766bc9e99dbe7d27"`
   - Ensure any check against the historical `sorage-epic027` binary
     (`5fed19c5...`) verifies that Gul now fails closed (`ToolIncompatible` /
     HTTP `409`) on the superseded `EPIC-027` contract digest rather than
     expecting `sorage-epic027` to match `contracts.SorageContractPin`.
2. **Inspect `test/acceptance/handoffs/fixture.go` before any change:**
   - `test/acceptance/handoffs/fixture.go` dynamically serves
     `contracts.SorageContractPin` and `contracts.SorageManifestBytes()`, so it
     inherits the `v0.2.0` digests and 74-error catalog automatically.
   - Before touching any `limit > 200` validation inside `fixture.go`, run
     `git grep -n "201"` across `internal/` and `test/` to confirm whether any
     existing hermetic router/fixture test sends `limit=201` expecting a `400`;
     keep existing hermetic fixture behavior intact unless a test explicitly
     targets the `v0.2.0` `limit` ceiling.
3. **Add hermetic + opt-in live `sorage v0.2.0` UDS compatibility tests:**
   - Hermetic test (`unit` or `int`): verify `SVC-007` admits `sorage v0.2.0`
     `/aquarium/v1/describe` + `/aquarium/v1/operations` payloads and fails
     closed (`ToolIncompatible` / HTTP `409`) against both Gate K7 `EPIC-028`
     (`5db6253e...` / `81cd77c5...`) and Gate K9 `EPIC-027`
     (`1ff2e45e...` / `5644910b...`).
   - Opt-in live test (e.g., `GUL_E36_SORAGE_BIN` in `internal/host/`): when
     `GUL_E36_SORAGE_BIN` points to a clean `sorage v0.2.0` binary (built from
     tag `v0.2.0` into an isolated temp path without dirtying the `sorage`
     worktree), start `sorage daemon` in an isolated temp `SORAGE_HOME` and
     verify Gul's live UDS handshake (`describe`, `operations`, `changes`, and
     read/write Handoff/Memo/Channel smoke) succeeds with `0` `Authorization`
     headers and `0` touches to `~/.sorage`. Confirm
     `scripts/run-hermetic-go-test.sh` continues to scrub `GUL_E*_*` so
     `make test` and `make test-deploy` remain 100% self-contained.

### 3.5 Implementation-Time Current-State Documentation Updates

Because Gul separates Required/Target State from Current State, `agy` must
promote the Target-State notes registered today into Current State when
`E36-T1` completes:

1. **[Operations](../operations.md) (`Register Sorage for Handoffs and Memos`):**
   Update the pinned Sorage contract description from `EPIC-027` (`1ff2e45e...` /
   `5644910b...`, `76` error codes) to official `sorage v0.2.0` (`070db9e4`,
   `ffa79fec...` / `38292a68...`, `71` ops, `39` `remote: true`, `74` static
   error codes), and add saved Gate K9 (`EPIC-027`, `sha256:1ff2e45e...`)
   registrations alongside Gate K6 (`3e2aa9ae...`) and Gate K7 (`5db6253e...`) in
   the `incompatible`-until-re-registered operator guidance (`lines 90–99`).
2. **[Required Specifications](../required-specs.md) (§5.17) & [Architecture](../architecture.md) (§15.2.5):**
   Promote the `E36-T1` Sorage `v0.2.0` re-pin note from Planned Target State to
   delivered Current State (`Gate K6/K7/K9 + E36-T1 sorage v0.2.0`), and update
   the `REQ-SORAGE-002`, `REQ-SORAGE-003`, and `REQ-SORAGE-008` `Acceptance`
   cells (`lines 830, 831, 836`) so they cite the new `E36-T1` `sorage v0.2.0`
   live/hermetic UDS acceptance test as current live evidence rather than
   `TestCockpitE33INIT08Acceptance` (which becomes a historical Gate K9
   `EPIC-027` fail-closed check).
3. **`test/acceptance/handoffs/README.md` & [TESTING.md](../../TESTING.md):**
   Record the `E36-T1` `sorage v0.2.0` contract pin and the opt-in
   `GUL_E36_SORAGE_BIN` verification procedure.
4. **[Implementation Memo](../implementation-memo.md):**
   Record `E36` (`E36-T1`) implementation, verification evidence, and test
   results.
5. **[Roadmap](../roadmap.md), [Cockpit Dossier](GUL-COCKPIT.md), and this dossier:**
   Mark `E36` and `E36-T1` `Completed`, set `Active Task: None` and
   `Next: None`, and log completion in `GUL-COCKPIT.md` §9.
   - **Boundary on Roadmap §8 (`Release scope`) and `--release-readiness`:**
     Leave `Release scope: E0..E31, E34, E35` untouched during `E36-T1` and do
     not run `node scripts/check-sot.mjs . --release-readiness` as an `E36-T1`
     gate (`--release-readiness` checks whole-release `v0.1` requirement
     disposition rows noted in `GUL-COCKPIT.md` §9). Promoting `Release scope:`
     to `E0..E36` and settling release dispositions belong strictly to the
     subsequent `Gul v0.1.1` `$aquarium:release-handler` workflow.

## 4. Verification Gates

`E36-T1` is complete only when all of the following pass cleanly:

1. **Zero stale `EPIC-027` active pin or live-evidence references:**
   - `git grep -n "1ff2e45ea03e3cd4fd45b25ff4851ca971905fad74c7dc6d1bd56f8a7ff88b3a\|5644910baa010837319ebb32a2a210182fa54da79a061eba766bc9e99dbe7d27"`
     returns only historical docs/evidence records and explicit historical
     fail-closed test constants (`e33SorageEPIC027*`).
   - `git grep -n "TestCockpitE33INIT08Acceptance" docs/required-specs.md`
     confirms `REQ-SORAGE-002`, `REQ-SORAGE-003`, and `REQ-SORAGE-008` cite the
     `E36-T1` `sorage v0.2.0` test as active live evidence (mentioning
     `TestCockpitE33INIT08Acceptance` only as superseded historical Gate K9
     context if retained).
2. **SOT validators (`make test-sot`):**
   - `bash scripts/check-sot.sh`
   - `node scripts/test-sot.mjs`
3. **Full hermetic test suites:**
   - `make test`
   - `make test-deploy` (required for `E36` Whole-Epic closeout)
4. **Opt-in live `sorage v0.2.0` UDS smoke:**
   - Run the opt-in live `GUL_E36_SORAGE_BIN` test against a clean `sorage v0.2.0`
     binary in an isolated temp `SORAGE_HOME`, confirming `200` admission on
     `sorage v0.2.0`, `409` / `ToolIncompatible` fail-closed rejection on
     pre-`v0.2.0` digests, `0/0/0` scratch cleanup, and untouched `~/.sorage`,
     `~/.dolgorae`, and `~/Library/Application Support/Gul`.

## 5. Progress Log

| Date | Entry |
| --- | --- |
| 2026-12-28 | Registered standalone Gul Epic `E36` (`E36-T1`) as `Planned` outside Initiatives under D45 (promoting First Impact `UDT-002` after official `sorage v0.2.0` release `070db9e40acc5546cb3871f2e20d577dd578fee1`), added the 1-line `TIDE` cross-reference in [Aquarium interface set v1](../aquarium-interfaces/README.md) §6, recorded Target-State re-pin notes in [Required Specifications](../required-specs.md) §5.17 and [Architecture](../architecture.md) §15.2.5, and authored this implementation dossier for `agy` |
| 2026-12-28 | Implemented `E36-T1`: exported official `sorage v0.2.0` `openapi-v1.json` (`242,018`B, `sha256:ffa79fec...`) and `aquarium-operations.json` (`32,462`B, `sha256:38292a68...`, `71` ops / `39` `remote: true` / `74` errors retiring `ARTIFACT_TOO_LARGE` and `CHN_TOO_LARGE`), updated `internal/cockpit/contracts/sorage{,_test}.go`, `frontend/src/tool-registry.tsx`, `frontend/src/settings.test.tsx`, and regenerated `internal/delivery/web/dist/`; decoupled historical `EPIC-027` constants in `cockpit_e33_acceptance{,_helpers}_test.go`; added `internal/host/cockpit_e36_sorage_v020_test.go` (hermetic admission/fail-closed + opt-in `GUL_E36_SORAGE_BIN` live UDS test) and explicit scrub entries in `scripts/{,test-}run-hermetic-go-test.sh`; updated Current-State docs (`docs/roadmap.md` `E36` `In Progress` / `E36-T1` `Completed`, `docs/operations.md`, `docs/required-specs.md` §5.17, `docs/architecture.md` §15.2.5, `test/acceptance/handoffs/README.md`, `TESTING.md`, `docs/implementation-memo.md`). All focused `E36-T1` checks, `make test-sot`, `make test` (`511.1s`, `0` failures), and opt-in live `TestCockpitE36SorageV020LiveUDS` (`3.90s`, `0/0/0` scratch cleanup) passed |
| 2026-12-28 | Whole-Epic Validation and closeout completed for `E36` (`E36-T1` `f9d94cd`, `tree a32502475b82a9a699f7023dae2fb405cc10c5fd`): `make test-deploy` (`192.3s`, `0` failures), exact-tree `make test` (`511.1s`, `0` failures), `TestCockpitE36SorageV020LiveUDS` (`3.90s`, `0/0/0` scratch cleanup), `TestCockpitE36SorageV020ContractAdmissionAndPreV020FailClosed` (`5/5`), and `make test-sot` all passed; independent Whole-Epic static review approved with `0` findings. Master accepted `E36` as `Completed` (retained dossier; §8 `Release scope:` untouched ahead of separate `Gul v0.1.1` release prep) |
