# Checks contract fixture

These are **non-normative consumer expectations** for E22-T5 and E22-T6.
Gaori's `LIVEM` and `OBSRV` specifications own the producer contract.
E23-T2 compares the fixture assumptions with the delivered Gaori build.

The standalone `cmd/gaori-fixture` program reads a JSON configuration
from `<binary>.json` and appends each call's arguments and working directory
to `<binary>.calls`. Put the binary and its files in disposable scratch.
The program serves scripted I4 documents and never needs a real Gaori
configuration, history directory or producer process.

Use `checks.Build` to compile the binary into a test directory,
`checks.Handshake(nil)` for the current Gul schema names, and
`checks.Registration` to register it with an isolated home. Pass schema
overrides keyed by the five logical read IDs to `checks.Handshake` when
checking the Gaori handoff. The binary uses the declared schema for each
response. Gul's supported envelope schemas and DTOs are paired in
[`gaoriReadSet`](../../../internal/cockpit/contracts/gaori.go).

Set `Config.Targets` keys to physical checkout paths. Use the empty key
for commands declared `target: "none"`. Supply a `Checkout` per target
with a revision and command response payloads. Set `Cursor` and
`NextPage` for pagination, `Empty` for an unconfigured target, or
`ProbeOnly` to remove configuration between the marker and the snapshot.
`checks.Write` publishes each fixture change atomically.
`checks.Calls` exposes the CLI traffic for assertions.

The fixture models `source.revision` as a marker for the full query,
including changes outside the first page and liveness changes with the
same start time. Change the configured revision when making either kind
of change. Scripted `running` and `abandoned` states exercise Gul's
display contract for a producer lock transition.

[The host acceptance](../../../internal/host/cockpit_gaori_acceptance_test.go)
shows how to drive ListWorktrees, Invoke, Watch and Focus through Gul's
authenticated HTTP boundary. That test uses the
[Checks wire contract](../../../docs/architecture.md#1521-checks-http-contract).
Run it outside the sandbox with the commands in
[TESTING.md](../../../TESTING.md#e22-t5-gaori-checks-contract).
