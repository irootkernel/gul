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
