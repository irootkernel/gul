# Checks contract fixture

The standalone `cmd/gaori-fixture` serves scripted OBSRV-006 responses
for Gul consumer tests. Gaori's LIVEM and OBSRV contracts define the
producer behavior. The default fixture uses the captured
[v0.2.0 handshake](testdata/obsrv006-version.json).

Use `checks.Build` to compile the fixture into a disposable directory,
`checks.Handshake()` for the published declarations, and
`checks.Registration` for a Gul registration with an isolated home.
The program reads `<binary>.json` and records each invocation and its
working directory in `<binary>.calls`. `checks.Write` replaces the
configuration atomically and `checks.Calls` returns the trace.

Key `Config.Targets` by physical checkout path. `Checkout.Responses`
supplies command payloads. Set `Cursor` and `NextPage` for keyset paging.
List revisions derive from the data and page. Editing liveness on a later
row changes the Watch revision even when the first row stays the same.
`Empty` and `InvalidConfig` affect the internal `config check` response
while the empty list keeps the same revision. An expected attempt that
differs from the scripted response returns `attempt_mismatch`.

The reusable real-binary helpers verify the pins with
`checks.OBSRV006.Require`, `checks.OBSRV005.Require` and
`checks.V0120.Require`. Use `checks.IsolatedEnvironment` for the physical
temporary home, XDG and TMPDIR roots, `checks.Command` to invoke the
binary with that environment, and `checks.WriteTester` to configure a
fixture-owned checkout. Declare the same environment on Gul's CLI
registration. The test owns each repository and Gaori store.

For E23-T4, reuse `checks.StartGatedRun` as shown in [the OBSRV-006 qualification test](../../../internal/host/cockpit_gaori_qualification_test.go).

See [the host fixture](../../../internal/host/cockpit_gaori_acceptance_test.go),
[the pinned OBSRV-006 test](../../../internal/host/cockpit_gaori_real_test.go),
and [the qualification commands](../../../TESTING.md#e23-t2-gaori-cutover).

## E30-T2 Phase 2 `Gaori CTXRF` Non-Normative Fixture

Prepared during Gul `E30-T2` (`ctxrf.go`, `ctxrf_test.go`, `cmd/gaori-fixture`) for Phase 2 handoff:

- **Capability gate:** `checks.CTXRFHandshake()` advertises `Capabilities: ["context_refs"]` (consumed exclusively by Gaori's `clirunner.Tool.SupportsContextRefFilter()`). Default `checks.Handshake()` (`OBSRV-006`) omits it so live `OBSRV` builds incur 0 `--context-ref` spawns.
- **Covered invariants:**
  - `status.json` carries `context_refs` outside `status_hash` inputs (`ComputeStatusHash`).
  - `.running.json` carries `context_refs` (`CTXRFRunningMarker`).
  - `summary.json` and `summary_sha256` remain byte-for-byte invariant (`R4-21`, `ComputeSummaryBytes`).
  - `runs list --context-ref <ref>` validates public refs (`invalid_arguments` exit 2 on malformed/private refs) and filters matching runs.
  - `>187B` `scoped.<run-id>.<command-id>` rows omit `run_ref` while preserving caller `context_refs` (`R1-27`/`R4-18`, `OversizedScopedNativeID`).
  - Private handle canaries in `context_refs` are stripped by Gul's single `contracts.PublicContextRefs` guard.

When the live `Gaori CTXRF` binary arrives in Phase 2 (`E31-T1`), verify its handshake capability and CLI flags against `internal/cockpit/contracts/documents.go` and `internal/cockpit/clirunner/policy.go`, add an opt-in isolated live-binary test (stripped from default `Makefile` `test-unit`/`test-serial`), and retain these fast deterministic fixture tests for CI regression coverage.
