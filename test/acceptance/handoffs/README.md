# Handoffs & Memos Sorage Fixture

Status: **Non-normative Sorage `v0.1.6` `/api/v1` contract fixture** for Gul
INIT-06 Phase 1 (`E28-T1`), matching the interim contract and manifest pinned
in `internal/cockpit/contracts/sorage/` and described in
[architecture §15.2.5](../../../docs/architecture.md#1525-handoffs-and-memos-sorage-apiv1-contract).

`handoffs.Serve(handoffs.Options{})` starts an in-process HTTP/1.1 loopback
server on `127.0.0.1:0`, writes `<Root>/run/daemon.json` (`pid`, `host`, `port`,
`startedAt`, `version`, `installationId`), creates a Gul-owned mode `0600`
session credential file at `Fixture.CredPath` outside `<Root>/state/`, and also
writes `<Root>/state/api-token` (`Fixture.StateTokenPath`) with a canary secret
so `R2-12` credential-guard tests can prove Gul never opens or reads Sorage's
CLI root token. `handoffs.Start(t, opts)` wraps `Serve` and registers cleanup.

## Wire fidelity & canaries

The fixture mirrors real `sorage v0.1.6` `/api/v1` semantics:

- Enforces the loopback `Host` allowlist (`127.0.0.1:<port>`,
  `localhost:<port>`, `[::1]:<port>`) before auth and requires
  `Authorization: Bearer <token>` on every route except `/api/v1/health`.
- Serves array payloads on `GET /api/v1/projects` and
  `GET /api/v1/handoffs/{id}/events`, nullable `data: null` on
  `GET /api/v1/handoffs/{id}/review-note`, and camelCase `data.nextCursor`
  (`string | null`) on `GET /api/v1/handoffs` and `GET /api/v1/memos`.
- Rejects invalid `updatedSince` values (including `"null"` or opaque digests)
  with `422 HANDOFF_INVALID_INPUT`, catching polling cursor regressions.
- Serves `GET /api/v1/handoffs/{id}/artifact/content` with `ETag`,
  `Accept-Ranges: bytes`, `206 Partial Content`, empty-body `416` +
  `Content-Range: bytes */<size>`, and records `FirstFetchedAt`.
- Enforces `asUser: true` on Handoff mutations and backup admin mutations,
  optimistic concurrency (`expectedRevision`, `expectedRowVersion`), and
  pinned-delete confirmation (`confirmPinned: "<handoff-id>"`).
- Enforces strictly closed Memo query/body schemas (rejecting `asUser` or any
  unknown key with `422 MEMO_INVALID_INPUT`), 512 KiB JSON body limit
  (`413 MEMO_TOO_LARGE`), and `Idempotency-Key` + `Idempotency-Mode:
  replay-only` (`409 MEMO_REPLAY_UNAVAILABLE` / `409 IDEMPOTENCY_CONFLICT`).
- Embeds host-path, internal-handle, and native-error canaries
  (`handoffs.Canaries`) in Project `bindings[].directory`,
  `bindings[].installationId`, unregistered `sender.workspacePath` /
  `senderPathSnapshot`, `senderWorkspaceKey`, `currentArtifact.storageKey`,
  `vaultPath`, backup `localRepoPath`, and error `message`/`details`/`recovery`
  so `R3-09` sweeps prove closed server-side DTOs strip every byte.
- Answers `local_only` / excluded routes (`/api/v1/diagnostics`,
  `/api/v1/handoffs/upload`, `/api/v1/handoffs/import-path`,
  `/api/v1/handoffs/{id}/revise`, `/api/v1/handoffs/{id}/artifact/reveal`,
  `/api/v1/vault/move`, `/api/v1/token/rotate`, `POST /api/v1/projects`,
  `POST /api/v1/projects/{id}/bind`) with `403` + `ForbiddenCanary` and records
  every call for zero-call assertions.

## Controls

| Control | Effect |
| --- | --- |
| `Stop()` | Stops the HTTP server and removes `<Root>/run/daemon.json` (like `sorage daemon stop`). |
| `StopKeepStaleDaemonJSON()` | Stops the HTTP server while leaving a stale `daemon.json` on disk (tests connection refusal -> `unavailable`). |
| `Restart()` | Starts a new listener on a fresh loopback port and atomically replaces `daemon.json`. |
| `Fail(op, status, code)` | Returns a Sorage error envelope (carrying `CanaryNativeErrText`) for `op`; `code == ""` clears the fault. |
| `AddHandoff(HandoffRecord)` / `UpdateHandoff(id, fn)` | Mutates seeded Handoffs to drive `Watch` poll updates and conflict scenarios. |
| `SetInstallation(id)` | Changes the `installationId` returned by `/api/v1/health` (for identity mismatch checks). |
| `EnablePhase2Preview(bool)` | Enables optional `/aquarium/v1/describe` and `/aquarium/v1/operations` preview responses. |
| `Calls()` / `ResetCalls()` | Inspects or resets recorded upstream HTTP requests (method, path, query, headers, body). |
| `FirstFetchedAt(id)` | Reports whether `GET /api/v1/handoffs/{id}/artifact/content` triggered the first-fetch side effect. |

## Phase 2 coordinates (Sorage `EPIC-026` / Gul `E29-T1`)

E28-T1 ships the interim Sorage `v0.1.6` `/api/v1` adapter with embedded
contract/manifest pins and manual/session Gul-owned mode `0600` credentials.
Phase 2 (`Sorage EPIC-026` -> Gul `E29-T1`) settles these exact seams:

1. **Contract & Manifest files**:
   - [`internal/cockpit/contracts/sorage/contract.json`](../../../internal/cockpit/contracts/sorage/contract.json) (`SorageV016ContractPin`)
   - [`internal/cockpit/contracts/sorage/operation-manifest.json`](../../../internal/cockpit/contracts/sorage/operation-manifest.json) (`SorageV016ManifestPin`)
   - In Phase 2, Sorage serves live `/aquarium/v1/describe` and
     `/aquarium/v1/operations` (previewed by `Options.Phase2Preview`), and
     Gul's `sorageService` switches from `serviceclient.ConnectSorageV1` to
     live `serviceclient.Connect` discovery.
2. **Dedicated Gul-client credential issuance (`R2-12`)**:
   - E28-T1 validates and reads a Gul-owned mode `0600` (`O_NOFOLLOW`)
     credential outside `<SORAGE_HOME>/state/` and unconditionally refuses any
     path inside `<SORAGE_HOME>/state/` (including symlink aliases to
     `state/api-token`).
   - Transport selection (UDS or a dedicated loopback credential if required by
     the probe under Sorage `TASK-177`/`TASK-178`) arrives with `Sorage EPIC-026`
     and is wired in Gul `E29-T1`.
3. **Sorage Channels & polling/change markers**:
   - E28-T1 uses visibility-gated `Watch` polling on `handoff.list` (never
     polling `handoff.content` or `/api/v1/diagnostics`).
   - Phase 2 (`Sorage TASK-179`/`TASK-181`/`TASK-182`) adds read-only Sorage
     Channels (without wait) and per-domain change markers/polling under the
     Aquarium Interface Set v1 envelope, consumed by Gul `E29-T1`/`E29-T2`.
4. **Handoff `revise` per-shape manifest entries**:
   - `handoff.revise.upload` (`multipart/form-data`) and `handoff.revise.path`
     (`application/json`, variant `path`) are already declared as distinct
     `local_only` manifest entries sharing `POST /api/v1/handoffs/{id}/revise`
     so per-shape manifest validation is exercised end-to-end before Phase 2.
