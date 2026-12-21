# Handoffs & Memos Sorage Fixture

Status: **Non-normative Sorage Gate K6 (`EPIC-026`) UDS contract fixture** for
Gul INIT-06 Phase 2 (`E29-T1`/`E29-T2`), matching the OpenAPI 3.1 contract and
74-op manifest pinned in `internal/cockpit/contracts/sorage/` and described in
[architecture §15.2.5](../../../docs/architecture.md#1525-handoffs-and-memos-sorage-gate-k6-uds-contract).

`handoffs.Serve(handoffs.Options{})` starts an in-process HTTP/1.1 Unix domain
socket server at `<Root>/run/daemon.sock` (directory mode `0700`, socket mode
`0600`), writes `<Root>/run/daemon.json` (`pid`, `host`, `port`, `socketPath`,
`startedAt`, `version`, `installationId`), and also writes
`<Root>/state/api-token` (`Fixture.StateTokenPath`) with a canary secret;
acceptance and real-binary tests `chmod 0000` `state/api-token` (via
`ForbidStateTokenRead` in the fixture suite and directly in the real-binary
suite) and inspect every recorded upstream request (discovery, Watch, Invoke,
and Download) to prove Gul never reads Sorage's CLI root token, sends zero
`Authorization` headers, and sends `Aquarium-Actor: user` over UDS.
`handoffs.Start(t, opts)` wraps `Serve` and registers cleanup.

## Wire fidelity & canaries

The fixture mirrors real `sorage-epic026` Gate K6 UDS `/aquarium/v1/*` and
`/api/v1/*` semantics:

- Serves live `/aquarium/v1/describe` (`aquarium.describe/v1`,
  `peer_check: "path-permissions"`, OpenAPI 3.1 digest
  `contracts.SorageContractPin`) and `/aquarium/v1/operations` (74 operations,
  digest `contracts.SorageManifestPin`) without requiring any `Authorization`
  header.
- Enforces portless `Host: localhost` on UDS requests (matching I1 §3.1),
  returning `421 HOST_NOT_ALLOWED` with `meta.requestId` on any other `Host`
  value.
- Serves `GET /api/v1/changes` (`runtime.changes`, zero query parameters,
  `Aquarium-Passive-Read: 1` permitted) returning `{epoch, marker, domains:
  {handoffs, memos, channels}}` and bumping domain markers on mutations.
- Serves array payloads on `GET /api/v1/projects` and
  `GET /api/v1/handoffs/{id}/events`, nullable `data: null` on
  `GET /api/v1/handoffs/{id}/review-note`, camelCase `data.nextCursor`
  (`string | null`) on `GET /api/v1/handoffs`, `GET /api/v1/memos`, and
  `GET /api/v1/channels`, and read-only Channel detail/messages on
  `GET /api/v1/channels/{channel}` and
  `GET /api/v1/channels/{channel}/messages` (`all`, `after`, `from`, `kind`,
  `limit`, with `bodyPending: true`, `body: null`, and `CanaryBodyPath` on
  `bodyPath`).
- Serves `GET /api/v1/handoffs/{id}/artifact/content` with `?disposition=attachment`,
  `ETag`, `Accept-Ranges: bytes`, `206 Partial Content`, empty-body `416` +
  `Content-Range: bytes */<size>`, and records `FirstFetchedAt`.
- Enforces `asUser: true` on Handoff mutations and backup admin mutations,
  mandatory `expectedRowVersion` across Handoff review/state/pin/archive/deletion
  mutations, terminal-review + `pendingDeletionRequest` deletion lifecycle
  (`E28-FB-001`), pinned-delete confirmation (`confirmPinned: "<handoff-id>"`),
  and `If-Match` + `expectedRevision` on `PUT /api/v1/config`.
- Enforces strictly closed Memo query/body schemas (rejecting `asUser` or any
  unknown key with `422 MEMO_INVALID_INPUT`), 512 KiB JSON body limit
  (`413 MEMO_TOO_LARGE`), and `Idempotency-Key` + `Idempotency-Mode:
  replay-only` (`409 MEMO_REPLAY_UNAVAILABLE` / `409 IDEMPOTENCY_CONFLICT`).
- Embeds host-path, internal-handle, and native-error canaries
  (`handoffs.Canaries`) in Project `bindings[].directory`,
  `bindings[].installationId`, unregistered `sender.workspacePath` /
  `senderPathSnapshot`, `senderWorkspaceKey`, `currentArtifact.storageKey`,
  Channel message `bodyPath` (`CanaryBodyPath`), `vaultPath`, backup
  `localRepoPath`, and error `message`/`details`/`recovery` so `R3-09` sweeps
  prove closed server-side DTOs strip every byte.
- Answers `local_only` / excluded routes (`/api/v1/diagnostics`,
  `/api/v1/handoffs/upload`, `/api/v1/handoffs/import-path`,
  `/api/v1/handoffs/{id}/revise`, `/api/v1/handoffs/{id}/artifact/reveal`,
  `/api/v1/vault/move`, `/api/v1/token/rotate`, `POST /api/v1/projects`,
  `POST /api/v1/projects/{id}/bind`, and non-`GET` `/api/v1/channels*`) with
  `403` + `ForbiddenCanary` and records every call for zero-call assertions.

## Controls

| Control | Effect |
| --- | --- |
| `Stop()` | Stops the UDS HTTP server and removes `<Root>/run/daemon.json` and `<Root>/run/daemon.sock` (like `sorage daemon stop`). |
| `StopKeepStaleDaemonJSON()` | Stops the UDS HTTP server while leaving a stale `daemon.json` (and closed socket path) on disk (tests connection refusal -> `unavailable`). |
| `Restart()` | Rebinds `<Root>/run/daemon.sock` (`0600`) and atomically replaces `daemon.json`. |
| `Fail(op, status, code)` | Returns a Sorage error envelope (carrying `CanaryNativeErrText`) for `op`; `code == ""` clears the fault. |
| `AddHandoff(HandoffRecord)` / `UpdateHandoff(id, fn)` | Mutates seeded Handoffs and bumps `domains.handoffs` to drive `sorage.changes` Watch updates and conflict scenarios. |
| `AddChannelMessage(channel, ChannelMessageRecord)` | Appends a message to a seeded Channel and bumps `domains.channels` in `runtime.changes`. |
| `SetCapabilities(caps)` | Overrides `/aquarium/v1/describe` `capabilities` (e.g. omitting `"channels.read"` to verify fail-closed capability gating). |
| `RotateEpoch(epoch)` | Rotates `runtime.changes` `epoch` to trigger `fanin.ErrResync` and Watch `resync` frames. |
| `SetInstallation(id)` | Changes the `installationId` returned by `/aquarium/v1/describe` and `/api/v1/health` (for identity mismatch checks). |
| `ConfigETag()` | Returns the current `ETag` for `PUT /api/v1/config` `If-Match` preconditions. |
| `Calls()` / `ResetCalls()` | Inspects or resets recorded upstream HTTP requests (method, path, query, headers, body). |
| `FirstFetchedAt(id)` | Reports whether `GET /api/v1/handoffs/{id}/artifact/content` triggered the first-fetch side effect. |

## E30-T2 Phase 2 `Sorage EPIC-028` Opt-In Mode

Prepared during Gul `E30-T2` (`Options{EnableEPIC028: true}`, `epic028.go`, `epic028_test.go`) for Phase 2 handoff without altering default `EPIC-026` behavior (`EnableEPIC028: false`):

- Handoff and Memo list + detail DTOs emit `context_refs` verbatim (`R3-09`); Gul strips private handle canaries through its single `contracts.PublicContextRefs` guard (`internal/cockpit/contracts/sorage_projection.go`).
- Explicit JSON and multipart `context_refs` request fields persist on Handoffs/Memos (`<=16` valid `aq:` refs; malformed fails closed with `422`), whereas the `Aquarium-Context` HTTP header is audit-only and never persisted (`R1-28`/`SVC-009`).
- `memo.add` idempotency hashing excludes `context_refs` so replay keys remain invariant under D11.
- Gul's `router.SoragePolicies()["memo.add"]` remains strictly 3-field (D56; Gul does not send `context_refs` on `memo.add` until Phase 2).
- `aq:sorage:channel:<uuid>` resolves target-only via passive indexing without cold `channel.get` calls (`docs/architecture.md` §15.3).

When the live `Sorage EPIC-028` binary arrives in Phase 2 (`E31-T1`), verify live UDS list+detail `context_refs` DTOs and D11 idempotency against `internal/cockpit/contracts/sorage_projection.go` and `internal/host/cockpit_correlation.go`, add an opt-in isolated live-binary test (stripped from default `Makefile` `test-unit`/`test-serial`), and retain these deterministic `EPIC-026` and `EPIC-028` fixture tests for CI regression coverage.
