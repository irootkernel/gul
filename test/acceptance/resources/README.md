# Resources observer fixture

Status: a **non-normative EPIC-011 draft**. Haepari's delivered EPIC-011
contract replaces it in E27-T1. Until then this package is the reference Gul
consumer tests use for the Haepari observer contract described in
[architecture §15.2.3](../../../docs/architecture.md#1523-resources-haepari-observer-contract).

`resources.Serve(resources.Options{})` serves the draft on
`<physical /tmp/e26f.*>/control.sock`, an in-process HTTP/1.1 server, and
returns `(*Fixture, error)` without a test. It is the entry point for a
process outside `go test`, such as an E26-T3 browser campaign host;
`Fixture.Close()` stops it and removes its directory, and
`resources.LoadDefaultState()` returns the seeded state for `Options.State`.
In tests, `resources.Start(t, opts)` wraps `Serve` and closes the fixture on
cleanup. `Fixture.Registration(installationID)` returns the matching Haepari
tool registration. The fixture:

- answers 400 `PROTOCOL_UNSUPPORTED` when `X-Haepari-Protocol-Min`/`-Max` are
  missing or exclude protocol 1, and when `X-Haepari-Protocol:
  managed-execution/v1` is missing on any path other than `/v1/hello`, as
  `v0.1.1` does;
- serves Describe from [the template](testdata/describe.template.json) with the
  installation and draft contract digest filled in, and the manifest from the
  embedded draft;
- serves the six reads with paging (`limit`, base64 list cursors that embed the
  installation and operation) and the active filters, the bare
  `changes/wait` marker (`after=none` answers at once), and `events` pages and
  `follow=1` streams with `page`, `heartbeat`, `resync`, `end` and `error`
  records (`HeartbeatInterval` defaults to 50 ms; `v0.1.1` uses 15 s);
- answers routes Gul must never call (logs, artifacts, the job and lock waits,
  doctor, operator projection, submit, cancel) with `ForbiddenCanary`, so a
  test can assert they are absent from `Calls()`.

[`testdata/state.json`](testdata/state.json) keeps `v0.1.1` native field names.
Every handle field holds a canary listed in `resources.Canaries`: grant and
request ids and keys, the mutation key, plan and page tokens, digests, private
refs in plain and percent-encoded form, and `/tmp/canary/abs`. Lock holders
include `mulgae:s1:r1` without attribution (Scenario 6) and the untrusted text
`<b>x</b>`. Jobs and locks carry caller-computed `aq:git:repo:<64 hex>` refs
for two projects, a list mixing handle refs and paths, and a list of 20 refs.
`suite` appears beside `receipt` and, for one job, inside it.

## Controls

| Control | Effect |
| --- | --- |
| `Set(State)`, `Update(func(*State))`, `Advance()` | Replace or edit the state and advance the generation. |
| `RotateEpoch()` | Change the wait epoch, as a controller restart does. |
| `Purge(job, floor)` | Serve a `resync` batch for `after <= floor`. |
| `Fail(op, code)` | Answer `op` with the code's envelope (503 `reconcile` for `STORAGE_UNAVAILABLE`); for `events` it also ends an open stream with an `error` record. `""` clears it. |
| `FailOpen(job, code)` | Answer the next `follow=1` open for the job with the envelope, before any record. |
| `DropStream(job)` | End open follow streams for the job without a record. |
| `SetInstallation(id)`, `DropDescribe()`, `DescribeStatus(status, code)` | Change or break discovery. |
| `Stop()`, `Serve()`, `Restart()` | Stop serving, serve again with a new socket inode, or both; each returns an error. |
| `Options.AuditAdvances`, `SetAuditAdvances(bool)` | Negative control for R4-14: reads carrying `Aquarium-Origin` or `Aquarium-Principal-Ref` advance the generation. The default never advances. |
| `Calls()`, `RequestCount(op)` | Every request with its method, path, query and headers. |
| `Waiting()`, `ResetMaxWaits()`, `MaxWaits()` | In-flight `changes/wait` requests; read the maximum only after a quiescence point. |
| `Replay(t, installationID, captures)`, `SetCaptures` | Serve the draft Describe, the manifest, the live wait marker and recorded real `/v1` responses with their recorded status. |

## Phase 2 coordinates

These are the E26-T1 coordinates handed to Haepari Phase 2 at the start of
EPIC-011 (INIT-05 §8).

- **Contract files.**
  [`operation-manifest.json`](../../../internal/cockpit/contracts/haepariobserver/operation-manifest.json)
  and [`contract.json`](../../../internal/cockpit/contracts/haepariobserver/contract.json),
  pinned in `internal/cockpit/contracts/haepari_observer.go`. They reuse the
  `v0.1.1` operation ids.
- **Provisional proposals.** Each is a seam E27-T1 settles against the
  delivered build:
  - `protocol_version` sits at the top level of Describe (R1-30), framed
    with the R1-19 pin rules: Gul's half-open `PinProtocolRange` is sent as
    the inclusive `X-Haepari-Protocol-Min`/`-Max`;
  - the active-filter names `active=1` on `jobs.list` and `state` on
    `locks.list`;
  - attribution (`suite`, `context_refs`) beside `receipt` on job items and on
    lock rows (R4-01, R1-37);
  - the bare wait marker `{"epoch", "generation"}` with
    `after=<epoch>:<generation>` or `after=none` and a `timeout` duration
    (R1-36);
  - the error table: `INVALID_REQUEST` 400 `fix_request`,
    `PROTOCOL_UNSUPPORTED` 400 `incompatible`, `NOT_FOUND` 404
    `target_missing`, `RESULT_UNAVAILABLE` 400 `empty`, `STORAGE_UNAVAILABLE`
    503 `unavailable` with `retry: "reconcile"` (R4-12, D52);
  - mutations, `lock.wait`, logs, artifacts, doctor and the operator
    projection declared `local_only`, and the job `wait` kept as a blocking
    read that Gul never binds (R4-09);
  - audit headers never advance the change marker (R4-14).
- **Test data.** [`testdata/`](testdata/): the Describe template, the canary
  state and [`follow.ndjson`](testdata/follow.ndjson), the records a purged and
  then finished job streams (`resync`, `page`, `end`).
- **Scenarios.** [The host fixture tests](../../../internal/host/cockpit_haepari_acceptance_test.go)
  cover Invoke on three ingresses with the canary sweep and page tokens, one
  wait feeding three ingresses, the audited re-read storm check and its
  negative control, epoch resync, fast and late controller restart, the job
  stream lifecycle on three ingresses, explicit Watch failures, and the stream
  record glue: a purge at and past the follower's cursor, an `error` record,
  and reconnects failed with `FailOpen` (`NOT_FOUND`, `RESULT_UNAVAILABLE`,
  `INVALID_REQUEST`).
  [The fanin tests](../../../internal/cockpit/fanin/haepari_test.go) cover the
  stream bound, `busy`, terminal states, reconnect failures, purge
  replacement, job-local contract failures, Watch rebuilds, and in-place wait
  retry including a wait-only fault.
- **Isolated `v0.1.1` harness.** `resources.StartIsolated` and `Isolated.Seed`
  in [`real.go`](real.go), run as described in
  [TESTING.md](../../../TESTING.md#e26-t1-haepari-observer-contract).
- **Requests.** Gul asks Haepari for the delivered EPIC-011 version (commit,
  tag and binary digest to pin), and for the `installation_id` rules: where a
  client reads it without `/v1/hello`, and when it stays stable or changes
  (restart, state-root move, reinstall).

### E27-T1 cutover

1. Replace `haepariobserver/*.json` and their pins with the delivered EPIC-011
   bytes, and the Describe template with a delivered Describe.
2. Settle each provisional proposal above in the contract, the projection and
   this fixture; keep the Gul DTO placement of `suite` and `context_refs`.
3. Update `REQ-HAEPARI-*` in `docs/required-specs.md` and architecture
   §15.2.3, and document Settings in `docs/operations.md`.
4. Add a pin for the delivered build beside `HaepariV011` and capture its real
   bytes through `Replay`, including a real per-job `resync` (E27-T3).
5. E27-T3: against the delivered build, re-run the R4-14 no-storm check
   (audited Invoke re-reads cause no invalidation) together with its
   `AuditAdvances` negative control. The producer half of R4-14 stays open
   until then.

### Limitations

A real per-job `resync` cannot be produced through the `v0.1.1` public
surface. The ledger serves a `resync` batch only for `after` at or below a
purged floor, and only `Ledger.PurgeEventsThrough` writes that floor, which
has callers only in tests. The public `purge` command instead writes a
tombstone receipt with `result_status: "unavailable"`
(`cc50d76` `internal/managed/retention.go:212`), after which the events page
and the `follow=1` open both answer 400 `RESULT_UNAVAILABLE`
(`internal/managed/ledger.go:128-129`). The real-binary tests therefore cover
the purged job as `empty`, and `resync` coverage stays fixture-only (`Purge`)
until E27-T3 captures it from the delivered build.
