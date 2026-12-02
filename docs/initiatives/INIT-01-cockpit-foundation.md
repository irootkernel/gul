# INIT-01: Cockpit foundation

| Field | Value |
| --- | --- |
| Order | 1 of 8 |
| Status | Completed |
| Package | Gul E18 (preparation) → Dolgorae EPIC-036 → Gul E19 (integration and verification) |
| Acceptance Task | Gul E19-T2 |
| Index | [Initiatives](README.md) |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md), Sections 2.2 and 3 |

## 1. Capability

1. The Mac user registers each tool in Gul's desktop shell, one instance per
   tool, and sees its health in Settings: registered, compatible,
   incompatible, stopped or absent.
2. A missing, stopped or incompatible tool makes only its own area
   unavailable. Chat, approval, close and history keep working.
3. From a remote phone browser, Gul routes only manifest-allowlisted
   operations inside the first-release remote scope, and asks for step-up
   before a destructive one.
4. Gul shows one event stream over every registered tool and forwards each
   tool's resync instead of hiding it.
5. Gul derives project and worktree refs for every registered Workspace by
   the exact rule of interface §7.3.
6. The cockpit shell shows a Korean navigation frame with an honest
   unavailable, incompatible, busy or empty state for every area that has no
   delivered tool yet.
7. Dolgorae records and exports correlation context, and every existing
   Dolgorae flow in Gul works unchanged (D32).

## 2. Members

| Repository | Epic | Phase | Role | Registered by |
| --- | --- | --- | --- | --- |
| Gul | E18 Prepare the cockpit platform: E18-T1 rebaseline and adoption record; E18-T2 registry; E18-T3 adapters; E18-T4 service client; E18-T5 CLI runner; E18-T6 step-up and device audit; E18-T7 router; E18-T8 event fan-in; E18-T9 Workspace anchors and ref parsing; E18-T10 cockpit shell and fake-tool check | Preparation | Consumer | Gul plan registration (amended for D40–D46) |
| Dolgorae | EPIC-036 Aquarium Correlation Context: TASK-137 specification and ADR-003; TASK-138 `context_refs`, capability report, `workspace` and `context_ref` filters; TASK-139 `AQUARIUM_CONTEXT` exported to provider processes and injected MCP entries; TASK-140 verification | Tool | Producer | dolgorae `f8a330b` |
| Gul | E19 Integrate Dolgorae correlation context: E19-T1 context consumed; E19-T2 INIT-01 acceptance | Integration and verification | Consumer, acceptance | Gul plan registration (amended for D40–D46) |

## 3. Order and gates

1. Gul E18 is Completed (accepted by Master after assembled validation at
   `d379807`). K0 is satisfied. The Master-approved Execution Envelope records
   the Phase 0 pass at `a53dd0f` immediately before E18 launch:
   `bash scripts/check-sot.sh`, `node scripts/test-sot.mjs` and serial
   `make test` all exited 0.
2. Dolgorae EPIC-036 is COMPLETED at
   `2e5235a3b9d2d51cb463bee6bbe2ca145b219622`.
3. K1 is satisfied by the isolated release build of Dolgorae v0.2.0 at the
   EPIC-036 commit above. E19-T1 and E19-T2 use the binary with SHA-256
   `92ec5a5aaf5d6a097ffdfc767faebcb3c42011bc7679d8a127d0a4bd57b0b066`,
   recorded in §9 under Initiative index §7, step 4.

Decisions: D24 (E18-T1 rebaselines first), D32 (Dolgorae exception), D33
(no process management), D35 (EPIC-036 is part of the INIT-07 chain).
External members and non-member predecessors: none.

## 4. Entry criteria

- Master authorizes INIT-01 and E18 execution.
- The interface set v1 is accepted (K0) and Gul's main branch carries this
  registration.
- No other Initiative is Active.
- Gul's v0.1.0 product state is the baseline: the shipped Dolgorae v2
  integration passes the serial `make test`.

## 5. Acceptance (E19-T2)

E18-T10 checks scenarios 1–9 against fake tools. E19-T2 repeats them with the pinned Dolgorae build beside the fakes and adds scenarios 10 and 11.

### 5.1 Environment

- Gul built from the E19 candidate commit, run with an isolated data
  directory and port (the E15-T2 guard), never the live
  `~/Library/Application Support/Gul`.
- Dolgorae: the delivered EPIC-036 build, pinned by commit and binary digest,
  with an isolated Dolgorae home. The provider is the pinned Codex app-server
  with scripted loopback Responses, as in E16; a live account run needs its
  own authorization.
- Other tools: Gul-owned fake tools for one service-profile tool and one CLI
  tool, each with a compatible and an incompatible variant. Fake results
  prove Gul's platform only, never a real tool's behavior.
- Browsers: a Mac-local browser and Gul.app, and a remote phone browser
  through the isolated Tailnet path or its loopback-Serve equivalent.

### 5.2 Scenarios

1. **Registration.** In Gul.app, register Dolgorae through its existing
   executable discovery, the fake service tool by socket and the fake CLI
   tool by binary path with its handshake argv. Expected: Settings shows each
   tool compatible with its pinned identity. A remote browser cannot open or
   change registration (refused, no state change).
2. **Absence.** Stop the fake service tool, then remove the fake CLI binary.
   Expected: only their areas show unavailable; a Dolgorae session can still
   be created, answered, approved, closed and read back.
3. **Incompatibility.** Swap each fake for its incompatible variant.
   Expected: the tool shows incompatible, per target where the tool declares
   targets; no partial render of an unknown schema.
4. **Routing.** From the remote browser, run an allowlisted read and an
   allowlisted write of the fake service tool, then an operation that the
   fake manifest marks remote but the first-release scope excludes.
   Expected: the first two succeed with the client-context headers recorded;
   the third is refused by Gul, never forwarded.
5. **Step-up.** Use an injected clock to check a remote destructive
   operation without step-up, just before the five-minute grant expires, and
   at exact expiry (D47). Expected: refused, allowed, refused. Check the same
   boundary for a Dolgorae `protected` interaction answer from `remote` (D48).
   The Gul server must block missing and expired step-up before dispatch.
   Confirm the Mac-local answer path follows existing policy.
6. **Tool-performed administration.** Send an `admin_config` request from
   the remote origin, then from the Mac-local origin with step-up and
   confirmation. Expected: refused remotely; forwarded locally and carried
   out by the fake tool; Gul never sends one on its own initiative.
7. **CLI runner.** Make the fake CLI tool exceed its timeout, exceed the
   output cap with a complete unpaged document, and return a retryable and a
   non-retryable code. Expected: SIGTERM, then SIGKILL no sooner than 3
   seconds later; the oversized document reported distinctly with the
   previous snapshot kept (R5-26); only the retryable code retried.
8. **Event fan-in.** Make the fake service tool emit a resync and the fake
   CLI tool's change marker move. Expected: the browser stream shows the
   resync, the tool's cached state is discarded and re-read, and polling
   stops while the view is hidden.
9. **Workspace anchors.** Register a Workspace with two linked worktrees, on
   a case-insensitive volume and through a symlinked parent. Expected: one
   `aq:git:repo` ref and one `aq:git:worktree` ref per worktree, matching the
   §7.3 conformance cases.
10. **Dolgorae unchanged.** Run the existing create, send, approve, close and
    history flows and the serial `make test` against the EPIC-036 build.
    Expected: identical results to the v0.1.0 baseline; the new
    `context_refs` field and capability report are tolerated; Gul never
    terminates `dolgorae serve` across a Gul restart.
11. **Dolgorae refs exported.** Create a session through Gul with explicit
    refs and start a Turn on the pinned EPIC-036 build. Read the returned
    `context_refs` and find the session with separate `workspace` and
    `context_ref` filters. Expected: the scripted provider process environment
    contains Dolgorae's `AQUARIUM_CONTEXT` with the session and root-session
    refs and the bounded explicit refs (D13).

### 5.3 Negative, security and privacy checks at the remote boundary

- No native `message`, `details` or `recovery` text reaches a remote
  response; only static error-table entries do.
- No credential, cookie, session secret, socket path or carrier path reaches
  a tool, a URL, a log line or a remote response.
- A request that arrives over Tailscale Serve on loopback is classified as
  remote (R1-13, R2-11).
- Reserved headers are stripped and a redirect off the registered endpoint
  is refused (R1-12).
- The merged event stream is filtered by origin, remote-exposure toggle and
  handle before serialization, for snapshots, live events and replay
  (R2-09).

### 5.4 Absence, busy and incompatibility states

Every unbuilt area shows its unavailable state, never placeholder success.
A busy CLI tool shows busy without a duplicate in-flight read.

### 5.5 Evidence

The pinned Dolgorae commit and binary digest, the Gul candidate commit, the
`make test` result, a per-scenario pass or fail record, and redacted logs,
kept in Gul under the repository's evidence rules.

The [E19-T2 evidence manifest](../../evidence/aquarium/E19-T2/external-handoff/c4752d5b85675c5732dfdb5b2a173a47c3e31e6f3ee1e02721d102a04b810cc2/manifest.json)
identifies the candidate app executable and hashes the four evidence payloads.
Phase 4 captured the candidate before commit with `source_dirty: true` on
base `42fa0fab9642ec44b7f3f2cace07e6747940e5b6`. The E19-T2 completion
candidate includes the tested code and tests along with the documentation and
evidence added after the capture, committed at
`c4827025dc2c51b216d536b7333317ca407bc838`. Assembled E19 validation verified
the clean-tree `Gul Candidate.app` build (`source.dirty: false`,
`-tags=release`, executable SHA-256
`7a4c7e07126bec3eb12cfe05e76ab4ec27a1f19edc54efe5b84250ef0c7902a6`,
`package-manifest.json` SHA-256
`ec919b238d1f1930107c2d281503e927b720f39cd594a7f75b41ae5eb55bfc06`) together
with a fresh full serial `make test` and SOT gate pass on `c482702` against
pinned K1 Dolgorae `v0.2.0` (`2e5235a3b9d2d51cb463bee6bbe2ca145b219622`,
SHA-256 `92ec5a5aaf5d6a097ffdfc767faebcb3c42011bc7679d8a127d0a4bd57b0b066`).

## 6. Completion criteria

INIT-01 completes when Gul E18, Dolgorae EPIC-036 and Gul E19 are Completed
and E19-T2 has passed (D44).

## 7. Open decisions and risks

- D47 sets the five-minute window and injectable clock. Specification item 2
  remains open for additional step-up beyond §10 and D48.
- D48 resolves item 12 and R2-06. E18-T7 applies the remote check before
  dispatching a Dolgorae `protected` answer.
- D49 resolves item 15 and R2-26. E18-T1 records the shared bridge, E18/E19
  detail and the Podway transfers. Each E20–E33 Epic's first Task owns its
  detailed requirements and contract changes.
- Dossier Section 10 implementation items for E18 and E19: R2-09, R1-13,
  R2-11, R1-19, R1-32, R2-12, R2-02, R5-26, R1-18, R2-18, R1-12, R1-34,
  R1-36, R1-26 and R2-17.
- [R2-02](../todo/GUL-COCKPIT.md#10-review-items-for-first-tasks) records the
  native session-list receive limit. Revisit paging when the optional Dolgorae
  EPIC-037 is scheduled. It sits outside every Initiative.
- TASK-140's live observation per provider needs Master's authorization in
  Dolgorae. Specification item 17 is owned by Dolgorae TASK-137.
- Dossier item R2-17 (commit and Task anchors on a session that Gul creates)
  is owned by E18-T9 and E19-T1.

## 8. Coordination

- Under Master's Q4 decision, skip the EPIC-036 start Handoff because that
  Epic is already COMPLETED. Follow Initiative index §7, step 4 to record the
  delivered build's binary digest in §9 before E19 enters.
- At INIT-01 completion, Gul records the result here; a notice to Dolgorae
  needs Master's direction.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Registered under D40–D46 |
| 2026-12-02 | E18-T1 completed the v2 rebaseline and adopted the cockpit under D47–D49. The approved Execution Envelope records the Phase 0 structural, fixture and serial `make test` passes (all exit 0) on `a53dd0f` before E18 launch. Dolgorae EPIC-036 is COMPLETED at `2e5235a3b9d2d51cb463bee6bbe2ca145b219622`. K1 is pending. Record the delivered EPIC-036 build binary digest here under Initiative index §7, step 4 before E19 enters |
| 2026-12-02 | E18-T1 through E18-T10 delivered the Cockpit platform, the Korean shell for eight areas and `UntrustedText`. All 12 `TestCockpitPlatformAcceptance` subtests passed with a fake Sorage I1 service, a fake Gaori I4 CLI and the Dolgorae v2 mock. The suite covers §5.2 scenarios 1–9, the §5.3 negative remote checks and the §5.4 states. A fresh full serial `make test` run passed, as did the SOT validator and its fixtures. E19 awaits final E18 validation and acceptance and the K1 binary digest pin. |
| 2026-12-02 | E18 assembled validation remediated seams in `d379807`, passed a fresh full serial `make test` and SOT check on exact HEAD bytes, and cleared the four-reviewer independent validation panel unanimously. Master accepted E18 and the roadmap marks E18 `Completed`. INIT-01 stays `Active`; E19 awaits the K1 binary digest pin. |
| 2026-12-02 | K1 pinned Dolgorae v0.2.0, commit `2e5235a3b9d2d51cb463bee6bbe2ca145b219622`, built in release mode from an isolated clean checkout. Binary SHA-256 `92ec5a5aaf5d6a097ffdfc767faebcb3c42011bc7679d8a127d0a4bd57b0b066`. |
| 2026-12-02 | E19-T2 passed native Wails HTTPS, Go acceptance (15/15), Phase 4 across all four surfaces (14/14), the Master-authorized Q6 live-account smoke (7/7) and full serial `make test`. The Go and browser runs confirmed ordered context refs in the same session's provider environment. E19 remains In Progress and INIT-01 remains Active pending Checkpoint 2. |
| 2026-12-02 | Assembled E19 validation passed on `c4827025dc2c51b216d536b7333317ca407bc838` (clean-tree `Gul Candidate.app` SHA-256 `7a4c7e07126bec3eb12cfe05e76ab4ec27a1f19edc54efe5b84250ef0c7902a6`, fresh full serial `make test`, SOT gates, continuous EE PASS, and two-reviewer audit). Master accepted Checkpoint 2; Gul E19 and INIT-01 are now `Completed`. |
