# Gul Cockpit: Plan

| Field | Value |
| --- | --- |
| Role | Shared implementation dossier for roadmap Epics E18..E33 |
| Status | Adopted in E18-T1. `INIT-01`..`INIT-08` (`E18`..`E33`, archived in `docs/initiatives/README.md` §10) and standalone Gul Epics `E34` ([Overhaul](GUL-OVERHAUL.md), D53), `E35` ([Test Optimization](GUL-TEST-OPTIMIZATION.md), D45), and `E36` ([Sorage v0.2.0 Re-Pin](GUL-SORAGE-V020-REPIN.md), D45) are Completed ahead of official `Gul v0.1.1` |
| Authority | Planning and acceptance reference. The [roadmap](../roadmap.md) owns IDs, order, status and activation. The five source-of-truth documents govern implementation |
| Interfaces | [Aquarium interface set v1](../aquarium-interfaces/README.md) (Rev 1.7.0, I6 v2), accepted by Master on 2026-11-29 and updated through 2026-12-21. Its Appendix A records D1–D56 |
| Initiatives | [Cockpit Initiatives](../initiatives/README.md) INIT-01..INIT-08 (D40–D46): the packages of whole Epics that set the Epic order, the acceptance Tasks and the Handoffs at each tool Epic start |
| Active task | None |

Master is making Gul the single Aquarium cockpit: the only frontend, the only
user login, a function router and a read-only aggregator over Dolgorae,
Sorage, Haeryong, Podway, Gaori, Mulgae, Haepari, Sanho and Gaebokchi. Tools
keep their data and rules. This dossier records Gul's share of that work.

## 0. Session protocol

1. Read the roadmap, the [Initiative index](../initiatives/README.md), the
   active Initiative's file and this dossier. Select the next registered Task
   by its predecessors, the whole-Epic order that follows the Initiative
   order (D43) and the single active-task rule.
2. Confirm the Epic's external gate against the owning tool's delivered
   contract, not against a plan or a sibling checkout.
3. Read the Epic's entries in Section 10. The Epic's first Task settles each
   of them, or records why it stays open.
4. Implement and verify the Task's owned result. Record progress in Section 9.

Protect live state. Development and automated tests never mutate the real
`~/.dolgorae`, `~/Library/Application Support/Gul`, `~/.sorage`, `~/.haepari`,
a Haeryong profile, or any worktree's `.podway/runtime`, `.gaori/` or
`.mulgae/` state. Use isolated homes, fixtures and fake tools. Gul never
terminates `dolgorae serve` and never manages another tool's processes
(D33). Starting `dolgorae serve` when it is absent is the one recorded
exception (D32).

## 1. Direction

ADR-0058 and Required Specifications §5 record these cockpit principles.

1. Ownership stays with the tool. Gul holds no domain logic and caches tool
   data in memory only.
2. Gul is the one user-facing authentication point and the remote boundary.
   Tools never see Gul passwords, cookies or session secrets.
3. Gul reaches tools as a same-user local peer. No Gul-signed tokens.
4. No daemon is added for Gul's sake. CLI-only tools are read through public
   CLI JSON. Gul never reads a tool's database or private runtime files.
5. Gul consumes versioned public contracts only and never parses human
   output.
6. Read-only by default. A write is routed only when the owning tool declares
   it remote-eligible. Destructive operations need step-up.
7. Absence never blocks. A missing, stopped or incompatible tool makes only
   its own areas unavailable. Unknown is never shown as zero or complete.
8. Untrusted content never runs on Gul's origin.
9. Gul does not manage another tool's processes. It reports health only.
   It may forward a user-confirmed, stepped-up, Mac-local `admin_config`
   request that the tool carries out itself (D33). Its existing Dolgorae
   integration is the one exception (D32).
10. Gul contains and invokes no LLM. AI features belong to the owning tool.
11. No central ID authority. Cross-tool links use typed refs.

Not built: a central ID service or shared database; a generic pass-through
proxy from the browser to tool APIs; Gul-side domain rules such as computing
Podway counts or Sorage review states; any Podway FSM edit, jump, skip,
force-complete, rerun or count reset; remote start or cancel of Gaori runs or
Mulgae reviews.

## 2. Epic split

Gul executes one whole Epic at a time. The cockpit Epics are numbered in
execution order and grouped by the [cockpit Initiatives](../initiatives/README.md)
(D43, D46). Each Initiative is one package of whole Epics: an optional Gul
preparation Epic that builds what Gul can before the tool delivers, the tool
Epics, and a Gul integration and verification Epic that connects to the
delivered contracts and ends with the Initiative acceptance (D42). Gates name
whole tool Epics only. Every cockpit Initiative has a preparation Epic,
because each has real work Gul can do on today's tools or fixtures; the
Initiative index records that evaluation.

| Epic | Initiative and phase | Result | Gate | Tasks |
| --- | --- | --- | --- | --- |
| E18 | INIT-01 preparation | Adoption record and platform foundation: registry, adapters, service client, CLI runner, step-up and device audit, router, event fan-in, Workspace anchors, cockpit shell, on fake tools | K0 | 10 |
| E19 | INIT-01 integration | Dolgorae correlation context consumed; INIT-01 acceptance | K1: Dolgorae EPIC-036 | 2 |
| E20 | INIT-02 preparation | Dolgorae-optional cockpit decoupling (D50), untrusted-content shell, host side of the viewer protocol, streaming proxy and Library frame on fixtures | None | 4 |
| E21 | INIT-02 integration | Haeryong adapter and cockpit principal, published screens, remote reading, lifecycle and intake; INIT-02 acceptance | K2: Haeryong EPIC-014 | 5 |
| E22 | INIT-03 preparation | Podway observation on the exact contract pin (D23) with linked-worktree inventory and Rev 1.5.0 handshakes; Gaori Checks on final I4 contract fixtures | None | 6 |
| E23 | INIT-03 integration | `PANEL` handshake, Gaori envelope and running marker; INIT-03 acceptance | K3: Podway PANEL, Gaori LIVEM and OBSRV | 4 |
| E24 | INIT-04 preparation | Sanho on v0.2.10 with on-request reads (D27, D34) and Gaebokchi on current `--json` (D28); views | None | 4 |
| E25 | INIT-04 integration | Both handshakes, Sanho polling after TASK-015, period and reset; INIT-04 acceptance | K4: Sanho EPIC-004, Gaebokchi EPIC-016 | 2 |
| E26 | INIT-05 preparation | Haepari observer and Mulgae I4 adapters and views on reusable non-normative contract fixtures (`test/acceptance/{resources,reviews}/`), paired with env- and SHA-256-gated checks against isolated `haepari v0.1.1` (`cc50d76`) and Mulgae `027e31a` (post-`v0.1.28`, unreleased) | None | 4 |
| E27 | INIT-05 integration | Haepari observer and Mulgae observation contracts with attribution and operator system-Haepari registration docs (D52); INIT-05 acceptance on isolated temporary installations | K5: Haepari EPIC-011, Mulgae EPIC-021 and EPIC-022 (Q7 resolved by D52) | 5 |
| E28 | INIT-06 preparation | Handoff and Memo views and recovery on the current `/api/v1` | None | 3 |
| E29 | INIT-06 integration | Sorage service profile and Channel reads; parity gate and INIT-06 acceptance | K6: Sorage EPIC-026 | 3 |
| E30 | INIT-07 preparation | Isolated packets, 1-hop correlation graph with bounded selection-time reverse lookup, and unified-design-system cross-link views over 5 delivered ref producers (Dolgorae `v0.2.0`, Podway `v0.2.20` `XREFS`, Mulgae `EPIC-022`, Haeryong K10, Haepari `v0.1.2`), Sanho commit joins, and Gaori/Sorage fixtures (D56) | None (`E34` Completed) | 4 |
| E31 | INIT-07 integration | Delivered Gaori `CTXRF` and Sorage `EPIC-028` (conditional `SVC-007` re-pin) integrated across participating areas; assembled and INIT-07 acceptance | K7: Gaori CTXRF, Sorage EPIC-028 (joining Completed Podway XREFS `v0.2.20` and the D35 chain) | 2 |
| E32 | INIT-08 preparation | Gul-native `EPIC-012` Wiki Manager UI (D53), parity preflights, the Gul release | K8: Haeryong EPIC-012 backend/schema/manifest (`E35` Completed) | 3 |
| E33 | INIT-08 integration | Gul-only acceptance after the web UIs retire | K9: Haeryong EPIC-015, Sorage EPIC-027 | 1 |

Tool Epic names are those proposed in the Phase 1 replies. Each owning
roadmap is the authority for its IDs and status. Podway keeps one dossier per
Epic for `PANEL` and `XREFS` (D38). An Epic never starts while another is
unfinished, and while an Initiative's tool Epics run Gul has no active
cockpit Epic.

### 2.1 Read-only Podway observation

E18-T1 moved REQ-PODWAY-001..004 to E22-T1..T4 and removed their deferred
owner. Gul reads Podway directly through public CLI JSON pinned to an exact
contract. The live cursor tracks one active attempt and at most one selected group
execution. Podway alone supplies observation state and counts.

### 2.2 E18-T1 adoption

Under D24, E18-T1 first records the shipped v2 baseline, including the two
off-roadmap deliveries in Roadmap §6. It then adopts the cockpit through
ADR-0058, amends ADR-0051 for direct Podway observations, and applies the
Roadmap §8 release-scope rule to the SOT gate.

D49 assigns the shared bridge, detailed E18/E19 requirements and the four
Podway transfers to E18-T1. The first Task of each E20–E33 Epic owns that
Epic's detailed area requirements and contract changes under D17.

## 3. E18 and E19: platform foundation and Dolgorae context

E18 is INIT-01's preparation Epic. Every member is verified against
Gul-owned fake tools that implement the interface set, and against Dolgorae
v2 as shipped. No tool Epic is needed to finish E18. E19 then consumes the
delivered Dolgorae EPIC-036 (Section 4.8) and runs the INIT-01 acceptance.

| Task | Objective | Required | Prohibited |
| --- | --- | --- | --- |
| E18-T1 | Rebaseline to the v2 state, then adopt the direction in Gul's own authorities | The Section 2.2 adoption in D24 order and the requirement ownership in D49 | Product code; adopting the cockpit over an unreconciled v0.1 baseline; claims of Current State without evidence |
| E18-T2 | Tool registry (I7) and Settings health | Configuration set only in the desktop shell; one instance per tool by explicit socket, root or binary path; identity pinned exactly or by range, open-ended lower bounds included; remote-exposure toggle; workspace scope; for CLI tools the target mode, handshake argv and declared environment | Discovering an installation, except Dolgorae's executable as today (D32); managing another tool's processes (D33); registering a second Dolgorae instance |
| E18-T3 | Interface documents and native-envelope adapters | Describe, manifest and handshake readers; registered mappings; static error tables and the `action_class` vocabulary; digest pinning; tool-wide and per-target incompatibility; tolerance of additive fields | Forwarding `message`, `details` or `recovery` across the remote boundary; partial render of an unknown schema |
| E18-T4 | Service client | Generalize the `internal/dolgoraev2` transport: UDS with peer-UID check, `Host: localhost`, tool protocol headers, a separately registered `loopback-credential` endpoint, `sse`, `ndjson`, `poll` and `wait`, resource-scoped streams, streaming bodies with backpressure and header allowlists. Dolgorae v2 keeps its behavior, including executable discovery, starting `dolgorae serve` when it is absent, and the built-in client's current operations (D32) | Terminating `dolgorae serve`; starting, signalling or supervising any other tool's service; body size caps on content |
| E18-T5 | CLI runner | No shell; fixed argv allowlists from handshakes or registered read sets; scrubbed environment plus each tool's declared variables; target by explicit flag or by the exact worktree root as working directory; timeouts ending with SIGTERM and at least 3 seconds of grace before SIGKILL; concurrency and output caps; single-flight for `read_with_effect` reads; retry of `retryable` codes only | Passing an artifact path; reading a raw log; inheriting the user's whole environment; polling a read with effect |
| E18-T6 | Step-up and device audit | Step-up re-authentication with a five-minute validity window and test-injectable clock (D47) on the existing single-user account; per-device session audit; principal refs; the principal-ended signal | A second account model; tool-visible Gul secrets |
| E18-T7 | Function router | Same-origin endpoints for manifest-allowlisted operations, with the first-release remote scope as a ceiling; Dolgorae's current operations through the built-in client without a manifest (D32); tool-performed `admin_config` forwarded only from the Mac-local origin, stepped-up and confirmed (D33); I2 header injection; class, origin and step-up enforcement, including D48 before dispatch of a remote protected answer; idempotency modes; named preconditions; actor; per-shape entries; effects, blocking, requires and cost markers; two-step plan and commit; download proxy with attachment headers | Path pass-through; automatic `read_with_effect`, blocking or cost-marked calls; a generic proxy; an operation made remote by a manifest alone; a restart or reconfiguration sent on Gul's own initiative |
| E18-T8 | Event fan-in | One browser stream merging tool streams and polled sources, with origin, remote-exposure and handle filtering before snapshot, live and replay serialization; visibility-gated polling with backoff and change markers; per-tool resync forwarded and that tool's cached state discarded; one in-flight `wait` per declared stream | Hiding a resync; polling a tool that offers `wait` or a stream for the same data |
| E18-T9 | Workspace anchors and ref parsing | Git worktree discovery for registered Workspaces; `aq:git:repo` and `aq:git:worktree` by the exact rule, with the conformance cases the specification names; parsing of the shared ref grammar. The in-memory graph keyed by tool scope is E30-T1 | A persistent copy of tool data; a path sent as a ref |
| E18-T10 | Cockpit shell and assembled platform check | Korean navigation frame for every area; unavailable, incompatible, busy and empty states; escaped untrusted-text primitives; assembled check against fake tools on both transports; existing Dolgorae flows unchanged in the serial `make test` | Placeholder success for an unbuilt area |
| E19-T1 | Dolgorae correlation context consumed | Explicit refs sent at creation under D13, stored `context_refs`, workspace and ref filters, default instance only, the exported `AQUARIUM_CONTEXT` as Dolgorae delivers it, the new snapshot fields tolerated | Resolving refs to another Dolgorae instance |
| E19-T2 | INIT-01 acceptance | The INIT-01 scenarios against the pinned delivered EPIC-036 build in isolated homes (D42) | Real `~/.dolgorae` or Gul data |

## 4. Area Epics

### 4.1 E22 and E23: Workflows (Podway)

- E22-T1 binds the isolated Podway `v0.2.19` binary from `669c6f86` to its
  manifest digest `sha256:5adf1b330eadafaf6f5e72f3741d0289c76a6d1753fb39a88ee0fd3ccae0c5ea`.
  The binary SHA-256 is
  `03d8817bec6969c53c739acfefe36978d2334478b268d67897357c08c428eab4`.
  `version --json --identity` must report that exact version and digest to
  select the interim generation-2 mapping (R5-07). For other identities,
  REQ-PODWAY-005 requires `version --json --read-schemas` in the same probe
  context. Both envelopes must agree on product, version, manifest schema
  and digest. The observed digest must match the configured pin.
  Admission checks the required reads, closed policy keys and generation
  variants (R1-34, R5-06). Invoke and SSE share exact-schema projections
  for eleven remote reads (R1-32).
  Under DF-057 the Mac desktop registry offers a digest only after validating
  the profile or recognizing the exact interim identity. The operator reviews
  both values and confirms before the revision-checked save.
- E22-T2 adds a server-side linked-worktree inventory across `anchors`,
  `host`, `router`, `fanin` and `clirunner`, exposing opaque `worktree_ref`
  (`aq:git:worktree:<sha256>`) and safe branch/head metadata while keeping
  physical worktree paths on the Mac (reused by Gaori in E22-T5), and keys
  `clirunner` per-worktree `target_incompatible` rejection and `Health` by
  `(WorkspaceID, rootID)` (or `worktree_ref`) so sibling worktrees never
  clear each other's incompatibility state.
- Read set, always with `--json --contract-generation 2 --worktree <absolute path>`:
  `status --compact` as the change marker; `observe`;
  `history dag`, `history attempts|blockers|goal-revisions`;
  `group list|show|prior-work`; `archive list|show`.
- `history item` returns full recorded item values and locations. It is
  `remote: false`: Gul runs it only for a Mac-local view, and its output
  never reaches a remote browser.
- `HISTORY_PAGE_TOKEN_STALE` is class `refresh`: Gul discards the partial
  pages and restarts once from the first page within the same deadline.
  The verified PANEL table or the interim digest-bound table determines retry
  behavior after matching the subprocess, body and table exit codes (R5-01).
- Before `PANEL`, `archive list` returns up to 256 sessions. Gul forwards the
  producer's count and truncation flag. E22-T3 owns the truncation notice
  (R2-22). PANEL uses keyset-paged `podway.session-archive-list-result/v3`.
  Workflows shows the producer's total and uses a scoped Gul cursor to continue.
  A failed continuation offers “처음부터”.
- `history dag` returns Unicode scalar pages. Gul verifies the session,
  location, scope, definition, revision and page framing. It checks the
  projection digest of the joined UTF-8 bytes before parsing the graph.
  E22-T3 overlays the observed state.
- A Store is readable only by the exact Podway release that wrote it. Gul
  pins the exact contract manifest digest. For the affected worktree,
  `WORKSPACE_CONTRACT_MISMATCH` reports that another Podway release wrote the
  Store. `WORKSPACE_STATE_UNREADABLE` reports that the worktree state could
  not be read.
- Views carried over from Podway's retired console candidate: worktree
  inventory, session and graph detail, trace, decisions, rework, goal,
  blockers, item metadata, retained sessions, and honest missing, busy,
  legacy and incompatible states. Its mutation controls are dropped.
- Gul displays Podway's counters and never derives, sums or resets them. It
  never runs or renders `mutation_templates`, `allowed_actions` or recovery
  recipes.
- Acceptance: the rewritten REQ-PODWAY requirements on isolated `v0.2.19`
  fixtures; an architecture test that no Gul API can mutate an FSM; D50
  cross-isolation proving Podway absence never blocks chat, approval, close,
  history, Library or Workspaces, and Workflows keeps working with Dolgorae
  disabled or absent.

### 4.2 E28 and E29: Handoffs and Memos (Sorage)

- Client obligations that Sorage's retiring UI requirements leave to the
  client: an actor on every call; optimistic revisions and `If-Match`; the
  Memo replay-only recovery gate with the unresolved-attempt gate; draft
  preservation; conflict handling; text-only Markdown.
- The Handoff body is `read_with_effect`. It records a read for the User and
  blocks sender withdraw, so Gul fetches it only on an explicit action.
- Attachments go through Gul's download proxy. Gul never renders Sorage HTML
  inline.
- A stopped daemon shows Sorage as unavailable. Gul never starts it and has
  no CLI fallback.
- Runtime reload and restart and the configuration changes are `admin_config`.
  Gul forwards them only from the Mac-local origin, after step-up and the
  user's confirmation, and Sorage carries them out (D33). Gul never sends one
  to bring a stopped daemon back.
- The first-release remote set is a ceiling. A Sorage manifest that marks a
  further operation remote does not make Gul route it.
- E28 builds the views and recovery logic against Sorage's current
  `/api/v1`; E29-T1 switches to the delivered Gate K6 UDS socket, bearer-free
  client context, live `/aquarium/v1/describe` + 74-op manifest (later re-pinned
  in E33-T1 to Gate K9 `Sorage EPIC-027`'s 71-op manifest after retiring
  `session.exchange`, `handoff.upload`, and `handoff.revise.upload` under
  Sorage ADR-0043), and
  `runtime.changes` Watch polling, and E29-T2 admits strictly read-only Channel
  reads (`channel.list`, `channel.get`, `channel.messages` under
  `REQ-SORAGE-008`) gated on `channels.read` with a shared `sorage.changes`
  Watch stream and zero write/wait/ack controls.
- E29-T3 is the parity gate that Sorage's Web UI retirement waits on. It
  qualifies Handoff and Memo parity against the retiring UI's journeys and
  hands Sorage a parity record.

### 4.3 E20 and E21: Library and untrusted-content shell (Haeryong)

CO scope decision N1 keeps [plain-text Notes and private POST Search](../implementation-memo.md#e21-t2-k2-library-console) in Gul panels alongside immutable K2 screens for I6 §8.1 and R3-09.

E21-T4 adds Gul-owned lifecycle and Note deletion confirmations to the
authenticated Library shell. The verified Desktop shell also exposes
retention settings and native file transfer. The panel keeps
[R2-07 provider-cost policy and R3-09 response filtering](../../TESTING.md#e21-t4-library-panels)
at the HTTPS boundary. The E21-T5 campaign verified the shared R3-09 filter
on remote `Cockpit.Invoke` and `Library.Console` `library-annotations` reads.
S8 checked import and save with WKWebView injected pickers and `Range` and
`ETag` through the remote download API. AppKit dialog clicks and physical
handset checks remain unverified.

E21-T3 applies a per-version Tailnet renderer policy and guards the first
Open on fresh mapped versions. Both Reader entry points use typed bootstrap.
Explicit Open supports verified regular files in the isolated renderer.
An unmapped Tailnet version offers an attachment download without an Open or
frame. The viewer saves per-page scroll with a session-bound CAS and waits
for exact Close confirmation before Gul-controlled navigation.

- E20 opens with E20-T0 (D50) so Dolgorae is optional at runtime before Gul
  mounts the first non-Dolgorae service tool. Under D49, E20-T0 adopts
  `REQ-COCKPIT-011` and the `ADR-0058` addendum and removes the remaining
  Dolgorae hard dependencies:
  - Local Workspace inspection and registration: switch `WorkspaceV2Handler`
    (`ListRoots`, `Browse`, `Register`, `RegisterFromNativePicker`) to
    `RequireLocalAccess` and inspect directories locally (`LocalInspector`)
    without calling Dolgorae health, preserving `Attachment.ProviderID` as
    `"ws-" + hex.EncodeToString(sha256(canonical)[:12])` (first 12 SHA-256
    bytes as 24 lowercase hex characters, distinct from the randomly assigned
    public `Attachment.ID`) alongside existing symlink and private-path guards.
  - Dolgorae-independent desktop setup: update the desktop setup wizard
    completion button (`frontend/src/settings.tsx`) so `CompleteSetup` is
    enabled whenever `!restartRequired` and at least one visible Workspace or
    one enabled non-Dolgorae cockpit tool is registered, without requiring
    Dolgorae `READY` (preserving existing `CompleteSetup` desktop authority).
  - Dolgorae runtime opt-out (D50): add backward-compatible pointer booleans
    `dolgorae_enabled` and `dolgorae_auto_start` (omitted fields default to
    `true`, preserving D32) plus Mac-desktop-only live-applied Settings switches
    and `SETTINGS_HEALTH_CODE_DISABLED`. Disabling Dolgorae skips `LookPath`,
    auto-start and polling, short-circuits `Manager.Probe` (returning a disabled
    error without binary or socket I/O) and the direct `Settings` paths (`Get`,
    `CompleteSetup`, `ListProfiles`, `RetryProvider`, including snapshot
    capability/profile lookup) with zero Dolgorae I/O — returning empty profiles
    from `ListProfiles` and surfacing `SETTINGS_HEALTH_CODE_DISABLED` on
    responses that return or embed `SettingsHealth` — hides Dolgorae remotely
    and fails closed on Dolgorae session RPCs inside `Engine`, while never
    terminating an external `dolgorae serve`.
  - Frontend decoupling: load `/workspaces` from `workspaces.list` instead
    of `listSessions`, guard optional session-writer badges on Dolgorae
    enablement, and render explicit disabled states on Dolgorae-only routes.
- Haeryong publishes its Korean screens as a package. Gul mounts them
  through its own implementation of the `HaeryongClient` interface.
- E20-T1 supplies the streaming proxy. E20-T2 serves the viewer from
  `http://127.0.0.1:17425` in Gul.app and the verified Tailnet HTTPS origin.
  The native main-frame grant binds to the original session. The viewer
  document gets a fresh, ingress-specific content CSP, and an explicit Open
  refreshes discovery again before dispatch. A changed origin set reloads
  the viewer and waits for a new Open.
- E20-T2 uses a Gul-owned renderer to exercise one-use POST handoff, the
  per-page MessageChannel, context proof, lease renewal and explicit Close.
  The PrincipalService journal retains the producer instance and the version
  and session IDs for cleanup. A render invalidation discards the active
  frame. Reconnect and resync revalidate the lease before reuse. E20-T3
  supplies the Library frame and the read-only owner-pairing transport.
  The [fixture harness](../../TESTING.md#e20-t2-library-shell) is available
  for Haeryong EPIC-014.
- K2 opens E21 when Haeryong EPIC-014 is complete: the contract and manifest, the
  socket and cockpit principal, the shell-origin registry, and the client
  transport with a consumable screen build. EPIC-014 closes on Haeryong's own
  deliverables and needs no Gul build (D39).
- The E20-T3 Library frame reads projects, documents, versions and search
  through Gul's authenticated cockpit endpoints. Capabilities and the
  ingress-specific operation list govern the notes, review, revisit and file
  sections. Document selection loads metadata. The viewer receives the
  document, version and page after an explicit handoff, and opens a render
  session on its own explicit Open.
- Haeryong K2 uses the current profile's verified `cockpit/api.sock`.
  Gul retains E20 registrations for I7 pin reporting and strips the old
  pairing field at startup. The [owner procedure](../operations.md#register-the-haeryong-k2-profile)
  covers revoking the retired Haeryong device session.
- The authenticated cockpit routes stream reviewed local upload chunks and
  file downloads with backpressure. Mac-local viewer Context staging and
  proof use the dedicated Library route. Remote file downloads use
  attachments and omit native path headers and link targets.
- Untrusted-content shell: one fixed loopback HTTP origin for Gul.app's
  Library area and one stable Tailnet shell origin, both registered inside
  Haeryong by the owner; scoped `frame-src` and `form-action` from
  `content_origins`; the viewer protocol; render-session open only on an
  explicit action; principal-ended close of render sessions.
- Remote reading uses per-version mapped origins with Gul's shell as the
  parent, and the attachment fallback for unmapped versions.
- Lifecycle and configuration changes show Haeryong's own plan impact on the
  confirmation sheet. All `admin_config` stays Mac-local, stepped-up and
  confirmed, and Haeryong carries out the commit itself (D33). AI areas are hidden
  unless `features.ai` is present, and cost-marked operations are never
  automatic.
- Gul.app covers local directory import and file download through native
  dialogs, which the frozen Companion does today.
- E21-T5 is the INIT-02 acceptance: Gul's shell against the delivered real
  Haeryong EPIC-014 build, local and remote (D45). It does not pair with
  Haeryong's assembled gate (TASK-015-05, the first Task of EPIC-015), which
  runs inside EPIC-015 in INIT-08 against the Gul release E32 produces. The
  retirement parity preflight is E32-T2 (Section 4.9). The renderer result
  and release parity are different claims (Section 10, R2-04).

### 4.4 E22 and E23: Checks (Gaori)

- E23-T2 uses the OBSRV-006 envelope and handshake. Gul requires the five
  public Checks reads and internal `config check` by exact schema within
  the registered range (R1-07, D51). The v0.1.21 and v0.1.20 builds fail
  registration. The fixture and binary pins are in [TESTING.md](../../TESTING.md#e23-t2-gaori-cutover).
- Gaori allocates runs per checkout. Gul uses E22-T2's linked-worktree
  inventory, keys run refs by worktree and uses the common project ref
  for grouping.
- Watch reads up to 50 rows per visible checkout, including liveness
  from the producer's lock probe. Gul retains the observation time while
  the page revision is unchanged. Liveness is advisory and applies to
  marker rows. Explicit Invoke pages carry the producer's keyset cursor.
- When Watch or an unfiltered first page has zero runs and zero skipped
  runs, Gul checks configuration server-side. Only `config_not_found`
  renders as "no configured commands". Invalid config supplies an empty
  `current` Watch snapshot.
- Excerpts require an explicit request and a selected `attempt_id`. Gul
  verifies the digest chain before redacting paths and rendering escaped
  text. The browser DTO omits `failure.file` and artifact paths (R4-19).
  Checks reads estimates on demand and distinguishes missing duration
  from a recorded zero.

### 4.5 E26 and E27: Reviews (Mulgae)

- E26 matches E22's Gaori fixture preparation approach: Gul never consumes
  `mulgae-command-result.*` (`--output json`, interface set §2.3) and builds
  no throwaway v27 fallback. E26-T2 and E26-T4 build the final `EPIC-021` I4
  adapter (`--output aquarium-json`, `--project-root`, Rev 1.5.1
  `read_schemas[]` with `target: "project"`, static `errors[]`, declared
  `PATH` per D52) and Reviews views against reusable non-normative contract
  fixtures (`test/acceptance/reviews/`), paired with env- and SHA-256-gated
  fail-closed `incompatible` and `mulgae-command-result.*`-rejection checks
  against an isolated clean build of Mulgae commit `027e31a`
  (`v0.1.28-16-g027e31a`, Makefile `RELEASE_VERSION` `v0.1.29`, unreleased,
  emits `v27`). E27-T2 cut over the contract validation, closed DTOs, Reviews
  UI, and fixture pins to the delivered `EPIC-021`/`EPIC-022` build
  (`v0.1.29-0.20261216012435-f7032f490c7c`, 7 `read_schemas` with
  `local_effects: ["lock"]` on the six Gul reads plus unused `context`,
  14 static `errors[]`), resolved `E26-FB-008` (structured Watch 409
  `reattach_required` -> Workspace `targetMissing`) and `E26-FB-009`
  (spawned-flight store-purge -> `ErrScopeChanged`), and verified Haepari
  lock attribution (`[project_ref, aq:mulgae:run:<run-id>, ...]`) with
  Scenario 6 interim join fallback when absent.
- Gul supplies every project root itself and rejects `worktree_ref` on Mulgae
  routes. The CLI flag policy enforces `--severity` on `findings` using
  Mulgae's closed inclusive-lower-bound set (`low`, `medium`, `high`,
  `critical`, `blocker`), `--expected-project-binding`, bounded paging and
  continuation flags on `runs list`, `inspect`, `read-finding` and
  `read-report` (at most one of `--role` or `--requirement`), and
  `--expected-publication-receipt` / `--expected-content-sha256` verification.
  `PurposeTerminal` excludes `read-finding` and `read-report`. Status exposes
  a verified `publication_receipt` from `source.revision` only when
  `publication_status == "committed"`, terminal `run_state`, and
  non-diagnostic.
- The run list shows `omitted_count` as unreadable runs and labels
  diagnostic-only rows. `ci_decision` is shown as advisory, never as an
  approval. `head_oid` is labelled as admission-time HEAD context for `stage`
  and target HEAD for `head`/`commit`/`diff`, with `head_state`
  (`resolved|unborn|not_applicable|unknown`) rendered alongside (delivered
  `workspace` runs emit `head_oid: null`, `head_state: "not_applicable"`,
  R1-39). `run_state` may be `null` on `runs list` rows, `status` and
  `inspect`, and exit-0 status-shaped `inspect` branches (`status_read`,
  `diagnostic_status_read`) render without `findings[]`. Status and
  inspection carry `composite_attempts` (RA-3) and `parent_run_id` /
  `parent_run_ref` outside `context_refs` and filter private refs out of
  `context_refs` (R4-03). All Mulgae text renders as plain text only (never
  through Markdown link rendering).
- Remote views show summaries only (`runs list`, `status`, `inspect`,
  `findings` server-side allowlist DTOs). Finding detail, role reports,
  excerpts and document-level `reasons[].message` (across all six reads, with
  no row-level `reasons` on `runs list`) are gated on verified Mac-local
  ingress (`ingress == local || ingress == desktop`, covering both loopback
  browser and native desktop via the existing `local_ingress` pattern) and
  rendered inert; content continuation uses `next_offset != null` over
  delivered `total_bytes`, `returned_bytes`, `requirement_id`, `media_type`
  and `encoding`. Project-relative URIs under `.mulgae/` (`final_artifact_uri`,
  `role_report_uris`, `detail_uri`, `evidence[].uri`,
  `requirement_content_uris`, `reasons[].artifact_uri`) are stripped on both
  local and remote browser ingresses (beyond §11's non-dereference rule).
- Verified content reads (`inspect`, `findings`) are fetched Mac-side once
  after the terminal transition and cached as native bytes in a bounded
  in-memory cache owned by `internal/host` (`cockpitRegistry`), keyed by
  `(WorkspaceID, registrationEpoch, generation, readID, canonicalParams,
  publication_receipt)` (capturing `internal/host/cockpit.go`
  `registrationEpoch` and `generation` before fetch) and projected per
  requesting ingress after checking Workspace `Authorize`. `read-finding` and
  `read-report` are local-only and run only on explicit verified Mac-local
  (`ingress == local || ingress == desktop`) requests. Mulgae binds Workspace
  `Authorize` on both polling and Invoke and enforces the 10-second (`status`)
  and 30-second (`runs list`) cadence floors across both Watch reconnects and
  explicit Invoke requests: Invoke cooldown is keyed per `(WorkspaceID,
  registrationEpoch, generation, readID, canonicalParams)` (where
  `canonicalParams` includes `runID`, `--cursor`, `--limit` and
  `--context-ref`) across all ingresses (`local`, `desktop`, `remote`) and
  backed by a separate bounded host-owned recent-snapshot store for `status`
  and `runs list` (running Workspace `Authorize` before hit, projecting per
  ingress, and invalidating on `registrationEpoch`/`generation` change). Within
  the floor, Invoke returns the authorized recent snapshot if cached, or
  `429 ActionUnavailable` otherwise, verified by both Watch reconnect and Invoke
  cadence tests.
- Mulgae accepts at most 14 explicit review refs because its Haepari lock
  attribution adds `[project_ref, aq:mulgae:run:<run-id>, ...]` within the
  16-ref cap (D37). Mulgae `EPIC-021`/`EPIC-022` settled `R4-02` and `RA-2`:
  `parent_run_id` / `parent_run_ref` stay outside the 16 `context_refs` slots,
  and Haepari lock attribution exports `[project_ref, run_ref]` first with
  deduplicated stored `context_refs` truncated to fit while preserving
  Mulgae's stored record. Resources maps `[project_ref, aq:mulgae:run:<run-id>]`
  directly to registered Workspace display names and retains Scenario 6's
  interim holder join fallback when `context_refs` are absent.

### 4.6 E26 and E27: Resources (Haepari)

- Gul binds one installation by explicit absolute state root (validated after
  `filepath.EvalSymlinks` against macOS's 103-byte `<root>/control.sock`
  limit at both registration and connection, dialing the resolved path) and
  pinned `installation_id`. Under decision D52 (Q7 resolved 2026-12-09),
  production `Gul.app` registers the system-installed Haepari read-only in
  Settings (D14, no hardcoded path; upgrading or restarting the system Haepari
  controller stays outside both Haepari `EPIC-011` and Gul (D33) under
  separate Master authorization), while every `E26` and `E27` run (including
  real Mulgae runs setting `HAEPARI_HOME` explicitly to the isolated root)
  uses an isolated temporary Haepari installation exclusively and never
  connects to, queries, or mutates the shared system installation (read-only
  metadata snapshots for protected-tree checks remain permitted).
- E26 built the `serviceclient` observer adapter
  (`/aquarium/v1/describe`, `/aquarium/v1/operations`, `changes/wait`,
  per-job `ndjson`, attribution, active filters) and Resources views on
  reusable non-normative `EPIC-011` fixtures (`test/acceptance/resources/`),
  with no throwaway `/v1/hello` bypass in `serviceclient`. Env- and
  SHA-256-gated real-binary checks against isolated `haepari v0.1.1`
  (`cc50d76`) verify both `serviceclient.Connect` failing closed as
  `unavailable` (`ErrUnavailable`) on missing `/aquarium/v1/describe` and,
  via a test-only native capture harness against CLI-created jobs and locks,
  Gul's decoder, handle stripping and NDJSON projection on real `v0.1.1` wire
  bytes. E27-T1 cut over the embedded contract, manifest, pins, and fixtures to
  the released Haepari `v0.1.2` (`EPIC-011`) bytes
  (`haepari-observer.schema.json` `sha256:7be9c08b…`, `operations.json`
  `sha256:de59765f…`), finalized enveloped `changes.wait`
  (`#/$defs/changes_wait_response`, 32-hex epoch, uint64 generation, short `1 s`
  post-fault recovery wait), server-side `observer-reads/v1` gating for
  `attribution=1` and `active=1` before page-token binding, the 54-kind event
  allowlist and `aq:haepari:lock-request:*` element rule, `doctor` naming,
  `RECOVERY_BLOCKED` 409 `operator_repair`, `E26-FB-003` teardown ordering,
  `E26-FB-007` page-store saturation (`more: true` with omitted `page`), and
  system-Haepari Settings registration documentation in `docs/operations.md`.
- Gul maps `haepari.envelope/v1`, validates `PinProtocolRange` (`min <=
  min(pinMax - 1, maxSupported)`) and translates it to Haepari's inclusive
  `X-Haepari-Protocol-Min`/`Max` headers plus `X-Haepari-Protocol:
  managed-execution/v1`, never sends `HAEPARI_PARENT_CONTEXT` or
  `HAEPARI_LOCK_GRANT`, classifies observer-read errors declaring
  `action_class: "unavailable"` with native `retry: "reconcile"` as
  `unavailable` (`retryable: false`, R1-40, D52), follows bounded per-job
  NDJSON streams and a single in-flight `changes/wait` invalidation covering
  resources, jobs and locks, and re-reads everything when the epoch changes.
- Grant ids, lock request ids, request keys, mutation keys, `plan_token`,
  `page_token` and other handles stay on the Mac server side. Both Invoke and
  Watch enforce closed server-side allowlist DTOs (`ProjectRemote` for remote
  origin and `projectReadData` for local/desktop origin, with private-ref and
  handle stripping applied in both paths) so handles never reach any browser.
  Blocking and active-probe operations are never polled, enforced by
  `archtest`. All Haepari text renders as plain text only.
- An event payload is never shown as a whole: recovery events carry
  `mutation_key`. Gul projects each supported event kind to an allowlist of
  display fields on the Mac for both local and remote views and drops the
  payload of every other kind.
- Resources maps `aq:git:repo:<sha256>` attribution refs through
  `internal/cockpit/anchors` to authenticated registered Workspace display
  names (showing unregistered refs safely without paths). When a lock row
  lacks attribution (Scenario 6, R4-01), Gul joins a
  `mulgae:<session-id>:<run-id>` holder against registered Workspaces'
  `mulgae runs list` rows where possible and otherwise renders the escaped
  holder as unattributed.

### 4.7 E24 and E25: Docs sync and Usage (Sanho, Gaebokchi)

E24, the INIT-04 preparation Epic, does not wait for Sanho's EPIC-004 or
Gaebokchi's EPIC-016 (D27, D28). It reads the installed tools under the read
sets registered in the interface set, and E25 replaces those read sets with
the delivered handshakes.

Sanho:

- Gul probes with `version --json` and admits numeric release versions
  `>= v0.2.10` without an upper bound. Prerelease, development and malformed
  versions are incompatible. The four browser reads are `status --json`,
  `log --max-count <n> --json`, `preview --json` and `sync --inspect --json`.
  The log limit is 1–50 and defaults to 50. Each read uses the verified
  physical worktree root as its working directory. The probe and the
  Mac-internal `version --json` and `state --all --json` reads use `/`.
- Base and sync state are per worktree. Authenticated callers use the shared
  Git inventory to select a `worktree_ref`. For an authorized attachment
  below the Git root, a request with no explicit worktree returns
  `{"state":"empty"}` before the probe. At a Git root without a Sanho
  workspace, Gul maps the native `not_in_workspace` error to the same response.
- Native reads return bare JSON. Gul uses `sanho.*` identifiers internally
  for decoder and DTO selection. A top-level `error` must be an object and
  its code is classified by the static table. Completed reads use the
  document without requiring exit 0. A blocked preview is a successful
  observation with `blocked: true` and its own `verdict`.
- Docs sync shows `data_age_seconds` only after `fetched_ever`,
  `canonical.head` only when `empty` is false, and `behind` and `ahead` only
  when `relation.known` is true. `publication`, `sync_preview` and
  `working_copy` each use their own `known` flag. The view reports an absent
  base when `base` is null and labels `siblings: []` "보고된 항목 없음" when
  sibling status is known (or absent on the `v0.2.10` fallback). On `v0.2.10`
  before Sanho TASK-015, `siblings: []` could mean either no siblings or an
  unreadable registry; on EPIC-004 (`v0.2.11+`), §4.7a surfaces `siblings_status`
  explicitly. Canonical docs staleness uses `fetched_ever` and `data_age_seconds`.
- Reads are not free of effects: they take a registry lock and may write
  derived objects. At v0.2.10, `status`, `state` and any other read that
  opens the registry can also create the Sanho home, change its mode, and
  restore a corrupt registry primary from the backup.
- On workspace selection or a worktree list refresh, Docs sync reads the
  Git inventory. Each of the four Sanho reads has a button. Refreshing the
  current result repeats that read. Failed reads keep the visible result
  and its UTC `observed_at`. HTTP 400 prompts the operator to refresh the
  worktree list. On the E24 `v0.2.10` fallback profile, D34 limits Sanho
  observations to explicit requests and Watch has no Sanho source; EPIC-004
  background polling is enabled in E25-T1 (§4.7a).
- Gul runs one process per physical worktree and two overall. The probe and
  reads share the resolved environment, including absolute declared home
  paths, absolute entries from `PATH` and `GIT_OPTIONAL_LOCKS=0`. Git 2.38
  or later is required. Optional locks are disabled to suppress optional
  index refreshes. On the `v0.2.10` fallback profile, Gul excludes `--refresh`,
  `-C`, `--workspace` and mutation commands (EPIC-004 uses `-C` per §4.7a).
- Gul hashes `status` without `canonical.data_age_seconds` and keeps the
  reported age in the result. A reported `registry_lock_timeout` receives
  one retry within the explicit request.
- Sanho records no context refs. Its only join to other tools is `log`
  `entries[].source.application_commit`. Other ids are not join keys:
  `preview` `tip` and `sync --inspect` `head` are application-repository
  commits, and canonical base and target ids belong to the docs repository.
- Both browser ingresses receive the same four field allowlists. Status
  retains validity flags, readiness and sibling summaries. Log retains
  entry subjects and the application join. Preview retains its verdict and
  conflicts. Sync inspection retains state, note, checks, comparison and
  continuation. `state --all` stays Mac-internal. The allowlists omit
  `workspace_id`, `actor_email`, URL fields and native diagnostic details.
  Path lists drop absolute paths and URLs while preserving relative filenames
  verbatim. Display text in subjects, log source names and inspection reasons
  has host paths redacted and is rendered as text.

Gaebokchi:

- `version --json` verifies the registered exact version. Gul runs that
  probe and the explicit `gaebokchi --json` refresh in `/` with the declared
  environment. The refresh contacts providers and runs one at a time across
  the Mac and remote browsers.
- On entry, Usage checks Gaebokchi health, then requests the global cache with
  `operation: "snapshot"`. A busy tool still permits the cache read. The server
  checks the executable and prior verification before returning `empty` or
  `ready` without a subprocess. An unavailable executable or failed verification
  returns 503 `unavailable`, and known incompatibility returns 409. A `ready`
  response includes the registration's in-memory `data.results` and UTC `observed_at`.
- The Usage refresh button supersedes any pending cache read and sends an
  Invoke with `operation: ""`. The request checks registration availability
  and browser exposure before reserving the refresh slot. An active refresh
  returns 429 `busy` to eligible callers. Otherwise, a remote refresh within
  five minutes of the last admitted remote refresh returns 429
  `usage_cooldown`. The interval includes
  failed and interrupted refreshes. The Mac does not advance it. The cooldown
  response includes `X-Gul-Usage-Fetched-At` when a current snapshot exists.
- A complete bare stdout document within the byte limit replaces the snapshot
  on exit 0, 1, 130 or 143. Resolved rows keep their status. Unresolved rows
  in an interrupt document are `cancelled`. Exit 1 without a document and
  exit 2 return 502 `USAGE_QUERY_FAILED`. Overflow returns 502 `output_overflow`.
  Failures preserve the last snapshot. An unrecognized row status becomes
  `unknown_status` without a number. Gul does not retry the query.
- A Grok row with `status: ok` and 0% may be Gaebokchi's convention for an
  omitted percentage. Gul labels it "not a measurement" and never shows a
  measured 0% (D36).
- Mac Settings supplies a registered deadline in milliseconds, initially
  60,000. See the [sizing guidance](../operations.md#register-gaebokchi-for-usage).
  Gul sends SIGTERM on expiration or cancellation and allows at least three
  seconds before SIGKILL. The refresh returns 200 `timeout` for the
  registered deadline or 200 `cancelled` for interruption. A complete grace
  document supplies new data and a new fetch time, and subsequent snapshot
  reads return them as `ready`. Gul can publish the document after a
  disconnect while the registration still matches. The view shows timeout
  and cancellation separately. It applies any returned rows and their fetch
  time together. When the response omits both, the prior display stays visible.
- Decision for the time before EPIC-016: Gul shows the rows without waiting.
  A row with no `period` is labelled as an unreported window and never
  assumed weekly, and no reset time is shown. Hardcoding which provider is
  5-hour would be domain logic in Gul. `period` and `reset_at` appear as soon
  as the installed Gaebokchi reports them.
- Declare `HOME`, `PATH` and `TMPDIR`. The Settings draft includes optional
  proxy declarations. Add any login-session variables the provider needs.
  Both browser ingresses receive the same allowlisted usage fields. Gul
  redacts absolute paths from `account` before escaping the display text.
  The view shows percentages for numeric `ok` measurements and reports
  `cleanup_failed` separately from the row's measurement status.
  Stderr is available only in Mac-side diagnostics. Automated tests use fixture
  configuration and fake providers.

Docs sync and Usage each check their own tool health on entry and on request.
Docs sync checks health again when the workspace changes. Each view remains
usable when the other tool fails or is missing (R2-25).

E24-T4 exercises the pinned fallback contracts at the authenticated Host
boundary. Sanho EPIC-004 can reuse `Open(t)` and
`Fixture.NewRepository(t, parent)` in `test/acceptance/sanhofixture/fixture.go`.
Gaebokchi EPIC-016 can reuse `New(t, scenario)`, `codexScript` and `grokScript`
in `test/acceptance/gaebokchifixture/fixture.go`. The executable paths,
producer commits, SHA-256 digests and single-line commands are in
[TESTING.md](../../TESTING.md#e24-t4-sanho-and-gaebokchi-qualification).
[Initiatives §10.4](../initiatives/README.md#104-init-04-docs-sync-and-usage)
identifies the delivered identities each producer must provide.

### 4.7a E25-T1: handshake switch

E25-T1 moves the Sanho adapter to `sanho version --contract --json` and `-C`
worktree targeting (retaining `version --json` + `cwd` explicit-only fallback
for `v0.2.10` when `--contract` returns `invalid_arguments`, and rejecting
`-dev`/prerelease/malformed builds), and switches the Gaebokchi adapter to
`read_schemas` and `errors` on `version --json` (rejecting pre-EPIC-016
`v0.1.1` as `incompatible`). Background `Watch` polling of Sanho `status`
opens only when the contract advertises `observation_reads_hardened: true`
(D34, resolving R1-23/R5-13), surfaces all four `siblings_status` wire shapes
end-to-end with backoff on `registry_lock_timeout` and
`siblings_status.known == false` (resolving R5-17), and exposes `ToolRow.polling_enabled`
so Docs sync starts `DocsSyncWatch` only on hardened builds without clobbering
explicit `log`/`preview`/`sync --inspect` views. Usage exposes reported
`period` and non-null `reset_at` independently while keeping the unreported
window label when `period` is absent and preserving D36 Grok `not_measured`.
E25-T2 is the INIT-04 acceptance.

### 4.8 E19, E30 and E31: Correlation and assembled acceptance

- Dolgorae sessions gain `context_refs`, a workspace filter and a
  `context_ref` filter, which E19-T1 consumes in INIT-01. Gul shows the
  registered default instance only; a ref to another instance stays unresolved,
  which is a normal state.
- Under D56 (Interface Set Rev 1.7.0), all nine completed cockpit areas have an
  explicit 1-hop correlation contract:
  - **Bidirectional `context_refs` graph and clickable cross-links (7 areas):**
    Sessions (Dolgorae `v0.2.0` `2e5235a3`), Library (Haeryong Gate K10
    `431e5bab`: persistent refs stored on import intents, versions and jobs and
    returned on document, version and job reads, with `?context_ref=` filtering
    on Documents and Jobs lists; Draft read DTOs expose no `context_refs`, so
    Drafts join through their originating job or published version and
    `aq:haeryong:draft:<uuid>` resolves target-only), Workflows (Podway
    `v0.2.20` `XREFS` via 36th I4 read row `route: "session.context"` /
    `podway context show`), Checks (Gaori `CTXRF`), Reviews (Mulgae
    `EPIC-021`/`EPIC-022`), Resources (Haepari `v0.1.2` `EPIC-011` public
    `context_refs` on `jobs.list`, `inspect`, and `locks.list` with
    `attribution=1`, upgrading `ContextRefList` in `resources-view.tsx` while
    `aq:haepari:lock-request:*` handle refs are withheld from every local and
    remote browser by `publicContextRefs` under §11 and used only inside Gul's
    Go core), and Handoffs & Memos (Sorage `EPIC-028` list and detail DTOs).
  - **Target-only & commit-join areas:** Sorage read-only Channels (`E29-T2`)
    resolves `aq:sorage:channel:<uuid>` target-only (`aq:sorage:exchange:<uuid>`
    has no HTTP/Gul surface); Sanho Docs Sync (`EPIC-004` `d3dca298`) records
    no `context_refs` and joins `aq:git:commit:<sha>` nodes via `sanho log
    --json` `entries[].source.application_commit`; Gaebokchi Usage (`EPIC-016`)
    is excluded as a global aggregate.
- Graph population combines active-view reads and Watch invalidations with
  bounded selection-time reverse by-ref lookup within the selected record's
  Workspace or worktree scope (clicking a §7.2 anchor badge also counts as one
  selection): 0 timer-driven background domain data, list, or reverse-lookup
  calls on inactive areas (excluding `settings.listTools` registration health
  checks, cached/initial handshakes, and UDS socket liveness dials), at most 1
  read per non-Podway inactive participating tool per selection (server
  `context_ref` filter where available, or cached / §6.8-admitted first-page
  list read otherwise), at most 4 uncached Podway `context show` calls per
  selection across the worktree's active session and first-page archived
  sessions (cached immutably per `(workspace.uuid, session)`), and 0 violations
  of §6.8 consumer cadence floors (including the 10 s `status` and 30 s `runs
  list` §6.8 floors for Mulgae). Lineage appears only as the owning tool returns
  it.
- `E30` (`E30-T1`..`E30-T4`) enters after standalone Gul Epic `E34` (`E34-T5`,
  D53), materializes commit-built release-mode `../.producer-packets/` binaries
  for Dolgorae (exact commit `2e5235a3`, not tag `v0.2.0`, clean-archive release
  build reporting `v0.2.0` and `api_version: "v2"`), Podway (`v0.2.20`
  `d3237774`, `CARGO_INCREMENTAL=0 cargo build --release --locked -p podway-cli --bin podway`
  reporting `v0.2.20`), and Sanho (exact commit `d3dca298`, pinned Go `1.27.4`
  `go build -trimpath -ldflags "-X main.version=v0.2.11" ./cmd/sanho` reporting
  `v0.2.11`, non-`-dev`) and records their newly produced SHA-256 digests, adopts
  the `Podway v0.2.20` tag `contract_manifest_digest` (`sha256:313a71b0...`)
  and Store `<= 16` refusal verification, completes `haeryong_projection.go`
  document/version/capability `context_refs` projections and Documents/Jobs
  `?context_ref=` filtering in the native Library UI, upgrades Resources links,
  wires Sanho `application_commit` joins, and validates reusable fixtures for
  `Gaori CTXRF` and `Sorage EPIC-028`.
- `E31` starts only after Gate K7 closes its two remaining producer Epics —
  `Gaori CTXRF` (refs stored in `status.json` outside the `status_hash` inputs
  and in `.running.json` keeping `summary_sha256` invariant under `R4-21`;
  >187-byte scoped-id omission under §7.1 and `R1-27`/`R4-18`) and `Sorage
  EPIC-028` (explicit JSON/multipart request-field authority under
  `R1-28`/`SVC-009`, list+detail DTO `context_refs`, `R3-09` verbatim return
  filtered solely by Gul `publicContextRefs`, and conditional `SVC-007` SHA-256
  re-pin in `E31-T1` if contract bytes change) — joining already-Completed
  `Podway XREFS` (`v0.2.20`), `Dolgorae EPIC-036`, and `Mulgae
  EPIC-021`/`EPIC-022` (D35).
- `E31-T2` verifies Scenarios 1–7 headlessly (`GUL_TEST_HEADED=1` opt-in)
  across all four unified-shell viewports (`1440x900`, `1280x900`, `834x1194`,
  `390x844`) and `Gul Candidate.app` against isolated `../.producer-packets/`
  binaries performing explicit `--context-ref` / request-body `context_refs`
  and ambient `AQUARIUM_CONTEXT` propagation (D56; both Sorage Handoff and Memo
  in Scenario 3 are created via isolated `sorage` CLI `--context-ref`, while
  Dolgorae session creation remains the only write to which Gul itself attaches
  explicit `context_refs`). A missing ref on one record is no
  link, never an error.
- A Dolgorae session stores up to 16 refs and exports its own two Dolgorae refs
  plus at most 14 others; Mulgae accepts at most 14 explicit review refs and,
  when ambient refs fill 16 stored slots, preserves project and run refs on
  Haepari lock attribution while truncating trailing overflow with one
  diagnostic (D37).

### 4.9 E32 and E33: Web UI retirement (Haeryong, Sorage)

- E32 is INIT-08's preparation Epic. Sorage EPIC-027 and Haeryong EPIC-015
  then remove the web UIs and the Companion; Gul builds no replacement
  authority and keeps every rule of Sections 4.2 and 4.3.
- Under D53 (`E34` retired `vendor/haeryong-k2` / `frontend/consumable` and
  closed `R2-05`/`R3-05`, specification item 11), `E32-T1` builds Gul's native
  `EPIC-012` Wiki Manager UI in the reserved Library slot against Haeryong's
  delivered Gate K8 (`EPIC-012`) backend API, schema, and `operation-manifest.json`
  surfaces before Haeryong `EPIC-015` starts.
- E32-T2 runs Gul's parity preflights: for Haeryong, the preflight its
  EPIC-015 requires before TASK-015-01 (Library, search and Reader, Review and
  Notes, import and download, Drafts and Maintenance, the EPIC-012
  wiki-manager surfaces, Settings and Lifecycle), each Pass, Fail or
  Indeterminate; for Sorage, the Handoff and Memo journeys.
- E32-T3 produces the Gul release that Haeryong EPIC-015, including its
  TASK-015-05 renderer gate, and Sorage EPIC-027 run against, through
  `$aquarium:release-handler` under its own authorization.
- E33-T1 is the INIT-08 acceptance: a Gul-only walkthrough on Sorage v0.2.0
  and Haeryong without its web UI, local and remote, including upgrades.

## 5. What other tools need from Gul

| Tool | Dependency on Gul named in its reply | Owner |
| --- | --- | --- |
| All | A citable home and final text for I1–I7 | Interface set v1 (done) |
| Sorage | Handoff and Memo parity before any removal; the client obligations; never start the daemon; discovery through `daemon.json` | E28-T1..T3, E29-T1..T3, E32-T2, E33-T1 |
| Haeryong | Stable local and Tailnet shell origins; streaming proxy; viewer protocol; a Gul release with a real shell for its assembled gate TASK-015-05, the first Task of EPIC-015 (D45); the retirement parity preflight; a rule for its own Dolgorae instance; local import and file download in Gul.app | E18-T2, E18-T4, E20-T1..T3, E21-T1..T5, E32-T1..T3, E33-T1 |
| Dolgorae | Accept the native envelope; own the `action_class` rendering; tolerate additive snapshot fields; set download headers on Gul's origin; one registered instance | E18-T2, E18-T3, E18-T7 |
| Podway | Envelope mapping; exact-manifest pinning; per-worktree state rendering; Git-side worktree enumeration | E18-T9, E22-T1..T3, E23-T1 |
| Mulgae | Per-project registration; inert rendering of provider text; the advisory label | E26-T2, E26-T4, E27-T2 |
| Sanho | Runner support for a working-directory target and the declared environment; worktree discovery; the final handshake field names and class vocabulary | E18-T5, E18-T9, E24-T1, E25-T1 |
| Gaebokchi | The committed interface set to cite; runner support for reads with effect, declared environment and graceful termination | E18-T5, E24-T2, E25-T1 |
| Haepari | Native-envelope adapter; protocol headers; NDJSON or change-wait handling; server-side handle retention | E26-T1, E27-T1 |
| Gaori | Gul's accepted schema range; Gaori refs keyed by worktree | E22-T5, E23-T2, E18-T9 |

## 6. Verification

- Structural gates for planning changes: `bash scripts/check-sot.sh`,
  `node scripts/test-sot.mjs` and `git diff --check`.
- Product Tasks use the serial facade in `TESTING.md` and end with
  `make test` (`test-prepare -> test-unit -> test-int -> test-e2e` from `E35`
  onward, where `unit` and `int` never touch external networks or external
  systems and `test-e2e` runs essential lightweight E2E); Epic closeout,
  Initiative closeout, and Version Release final verification additionally run
  disjoint `make test-deploy` (`test-deploy-unit -> test-deploy-int ->
  test-deploy-e2e`; see [Test Optimization](GUL-TEST-OPTIMIZATION.md) §3.5).
- Fake tools are test inputs. A pass against a fake establishes no behavior
  of the real tool. Each area's qualification Task runs against the real
  tool in an isolated home, repository or worktree.
- [E24-T4](../../TESTING.md#e24-t4-sanho-and-gaebokchi-qualification) covers the pinned fallback builds at
  Mac-local and verified remote HTTP ingress, including mutual removal and
  disablement under R2-25. Run the pinned and default opt-in commands there.
  Assembled E24 validation runs the full serial `make test` before closeout.
- Each Initiative's acceptance Task, the last Task of its integration Epic,
  runs its cross-project scenario against
  pinned real tool builds in isolated homes and keeps the evidence in Gul
  (D42). The scenarios are in the Initiative files.

## 7. Open questions for Master

1. **Additional step-up.** Step-up beyond interface §10 and D48 remains open.
   D47 sets five minutes and a test-injectable clock. D48 resolves the remote
   `protected` answer policy. D49 settles requirement ownership in §2.2.
2. **Haepari installation (resolved by D52 on 2026-12-09).** Production
   `Gul.app` registers the system-installed Haepari read-only in Settings
   (D14, no hardcoded path; upgrading or restarting the system Haepari
   controller stays outside both Haepari `EPIC-011` and Gul (D33) under
   separate Master authorization), while every `E26` and `E27` run uses an
   isolated temporary Haepari installation exclusively.
3. **Doksuri.** Haeryong's requirements name it as the owner of general
   knowledge organization. Whether it joins the cockpit is undecided.

Settled on 2026-11-29: Podway observation starts on an exact contract pin
(D23), now in preparation Epic E22; E18-T1 rebaselines before it adopts and
owns the release-scope rule (D24); Sanho and Gaebokchi are read as installed
and usage rows show before `period` exists (D27, D28), now in preparation
Epic E24. The earlier area order is replaced by the Initiative packages
(D43, D46). Settled on 2026-12-09: Haepari installation boundary, §2.3
R1-40 observer-read mapping and §9 Mulgae `PATH` (D52, Rev 1.5.1).

The interface specification keeps its own open-items list. Section 10 links the remaining questions to their review items and records the D48 and D49 resolutions.

## 8. Risks

- A tool contract changes after Gul pins it. Pins are exact; a mismatch shows
  the area as incompatible until Gul's registration is updated.
- A Podway upgrade makes every worktree with retained history unreadable to
  the new binary. Gul shows this per worktree and cannot repair it.
- The project ref depends on every tool resolving paths identically. The
  specification fixes the rule and names the runtime helpers that differ.
- Remote reading depends on per-version mappings that the owner configures.
  Unmapped versions fall back to downloads.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Interface set v1 accepted by Master. The cockpit Epics registered as Planned with 40 Tasks. Deferred-Podway promoted to read-only Podway observation (now E22) |
| 2026-11-29 | Decisions D19–D26 applied: Podway observation enters on an exact contract pin; E18-T1 rebaselines to the v2 state first |
| 2026-11-29 | Decisions D27–D30 applied after the Sanho and Gaebokchi replies: Docs sync and Usage enter on the installed tools; the runner gains the working-directory target, declared environment, graceful termination and single-flight |
| 2026-11-29 | Independent review applied under D31–D39. Fixed in the specification and the plan: the Dolgorae exception, the narrowed lifecycle rule, on-request Sanho reads, K3 on the delivered EPIC-014 with Haeryong's assembled gate moved to EPIC-015, the K8 minimum chain, and the other fix-now findings. Remaining review items recorded in Section 10 |
| 2026-11-29 | Decisions D40–D46 applied: eight cockpit Initiatives in `docs/initiatives/`, each a package of whole Epics with a closing Gul integration and verification Epic; Gul cockpit Epics renumbered E18..E33 in execution order with 59 Tasks; gates name whole Epics only. The Initiative index maps every earlier Task ID |
| 2026-12-02 | E18-T1 recorded the shipped v2 baseline and cockpit adoption. D47 sets step-up expiry, D48 resolves remote protected answers (R2-06), and D49 assigns requirement ownership (R2-26). REQ-COCKPIT-008 records the R2-09 event filters for E18-T8 |
| 2026-12-02 | E18-T8 added the merged Cockpit Watch and Focus routes, pre-serialization event filtering and per-tool resync. Gul now captures the wait marker before its first snapshot |
| 2026-12-02 | E18-T9 added canonical Git refs and worktree discovery for registered Workspaces, the I5 ref codecs and the live HEAD and roadmap refs for session creation. E19-T1 owns the engine integration |
| 2026-12-02 | E18-T10 added the Korean Cockpit menu and scoped tool health. The [INIT-01 progress log](../initiatives/README.md#101-init-01-cockpit-foundation) records the E18-T1 through E18-T10 platform check with the fake I1 and I4 tools. |
| 2026-12-02 | E18 assembled validation recorded Gul's E18-T4 resolution of R2-12 and the two remaining producer tasks. |
| 2026-12-02 | E18 assembled validation remediated integration seams at `d379807`, passed fresh full serial `make test` and SOT gates, and was accepted by Master. The roadmap marks E18 `Completed`; E19 awaits the K1 binary digest pin. |
| 2026-12-02 | E19-T1 adopted the K1 build and integrated Dolgorae context refs, capability discovery and Sessions tree filters. R1-28 and R1-15 are settled at the Gul and Dolgorae boundary. R2-17 is resolved. E19-T2 owns INIT-01 acceptance and provider environment observation. |
| 2026-12-02 | E19-T2 passed Go acceptance and the four-surface campaign on K1. S11 verified ordered refs, Workspace and ref filters, and the provider environment for the same session. S8 used an authenticated Focus request after a real Chrome tab switch and verified polling pause and resume through fixture counters. The [promoted evidence](../../evidence/aquarium/E19-T2/external-handoff/c4752d5b85675c5732dfdb5b2a173a47c3e31e6f3ee1e02721d102a04b810cc2/manifest.json) also records native Wails, the authorized Q6 smoke and serial `make test`. E19 remains In Progress pending Checkpoint 2. |
| 2026-12-02 | E19 assembled validation passed on `c482702` (clean-tree `Gul Candidate.app` executable SHA-256 `7a4c7e07126bec3eb12cfe05e76ab4ec27a1f19edc54efe5b84250ef0c7902a6`, fresh full serial `make test`, SOT gates, continuous EE PASS, and independent two-reviewer audit). Master accepted Checkpoint 2; `E19` and `INIT-01` are now `Completed`, and `INIT-02` awaits separate Master authorization. |
| 2026-12-02 | Master approved D50 (interface set revision 1.4.0) and registered `E20-T0` ahead of `E20-T1` so INIT-02 removes the four remaining Dolgorae hard dependencies (Workspace registration, desktop setup completion, live-applied `dolgorae_enabled`/`dolgorae_auto_start` opt-out controls, and `/workspaces` session decoupling) before mounting Haeryong. |
| 2026-12-03 | E20-T0 added local Workspace inspection and registration, Dolgorae-independent desktop setup, and live D50 controls. The implementation records REQ-COCKPIT-011 and the ADR-0058 addendum. Fixture coverage includes disabled Workspace reads and open-browser mode changes. E21-T5 owns live Haeryong Library reads and rendering in INIT-02 scenario 12. |
| 2026-12-05 | The Coordinator's unsandboxed Go race run passed across all eight E22-T1 packages (exit 0). The run included `TestPodwayV0219Contract` against isolated Podway v0.2.19 (`669c6f86`), all twelve pinned reads, and the router, serviceclient and host socket tests. It followed an earlier socket bind restriction in the sandbox. The SOT checks and `git diff --check` also passed (exit 0). E23-T1 owns PANEL adoption. |
| 2026-12-05 | E22-T2 added authorized linked-worktree inventory, per-worktree CLI validation and marker-driven Podway Watch with cached reconnect baselines. Before independent review, the unsandboxed Go race run passed (exit 0) for `./internal/cockpit/...`, `./internal/workspace`, `./internal/delivery/api` and the cockpit, Podway and worktree tests in `./internal/host`. The run used isolated Podway v0.2.19. The SOT checks and `git diff --check` also passed. |
| 2026-12-05 | E22-T3 added read-only Workflow views, worktree inventory revalidation on Watch resync and the pre-PANEL archive cap notice. Unsandboxed checks passed: `make frontend-check`, `bun run typecheck`, Bun frontend tests, `go test -race ./internal/delivery/api`, `TestBrowserAndHTML`, SOT checks and `git diff --check`. The seven `TestProductionBoundaries` failures for `router`/`fanin` importing `internal/cockpit/anchors` were already present at `ae2028c`. |
| 2026-12-05 | E22-T4 added isolated Podway v0.2.19 (`669c6f86`) host qualification, bidirectional D50 subtests, and `TestToolReadOnly`. `TestProductionBoundaries` allows `router` and `fanin` to import `anchors`. With `GUL_E22_PODWAY_BIN` unset, the full Go race run passed for `./internal/archtest`, `./internal/cockpit/...`, `./internal/host`, and `./test/acceptance/...`. With the variable set to the isolated v0.2.19 binary, the focused race run passed `TestPodwayV0219Contract`, `TestCockpitPodwayV0219Qualification`, and all six `TestCockpitPodwayD50` subtests. `make frontend-check`, the SOT checks, and `git diff --check` also passed. |
| 2026-12-05 | E22-T5 added the five-read Gaori I4 adapter, linked-worktree Watch, verified excerpt delivery, the reusable non-normative Checks fixture (`test/acceptance/checks/`), and the Gaori read-only architecture guard. Unsandboxed Go race runs passed for `./internal/archtest`, `./internal/domain`, `./internal/cockpit/...`, `./internal/workspace`, `./internal/settings`, `./internal/config`, `./internal/delivery/api`, and `./internal/host` (`TestCockpitGaoriChecks`, `TestCockpitGaoriHandshakePolicy`, `TestCockpitGaoriV0120Incompatible` against isolated `gaori v0.1.20`, `TestCockpitPlatformAcceptance`, and `TestCockpitPodwayD50`), along with SOT checks and `git diff --check`. |
| 2026-12-05 | E22-T6 added the read-only Checks view on the Gaori I4 fixture. Watch observes visible worktrees, list and detail reads use the selected checkout, excerpts bind to the selected attempt, and estimates require an explicit request. Unsandboxed checks passed: `bun run typecheck`, `bun test` (245 tests, 0 failures), `make frontend-check`, `env -u GUL_E22_GAORI_BIN bash scripts/with-test-go.sh go test -race -count=1 ./internal/archtest ./internal/host -run 'TestCockpitGaori|TestToolReadOnly|TestGaoriReadOnlyFixtures|TestProductionBoundaries'`, SOT checks, and `git diff --check`. |
| 2026-12-05 | Assembled E22 integration validation (`cf3c072`) remediated Gaori Watch `target_missing`/`target_incompatible`/stale-`BUSY` handling (preserving prior `observed_at`), valid-cursor Gaori reconnect baseline seeding across post-resync worktrees, whitespace/quote-delimited compiler-flag path redaction, non-blocking `target_incompatible` attached-checkout health, `BUSY`/`retry` copy, and the `/cockpit/checks` E2E absent-Gaori expectation. Full serial `make test` with isolated `podway v0.2.19` (`669c6f86`) and `gaori v0.1.20` (`671b08e`) passed across all Go `-race` packages, 248 Bun tests, checked bundle reproducibility, and all five browser E2E campaigns, along with `bash scripts/check-sot.sh`, `node scripts/test-sot.mjs`, and `git diff --check`. |
| 2026-12-07 | E23-T1 integrated Podway `PANEL` two-step probing (`--identity` -> recognized `v0.2.19` exact-pin fallback vs `--read-schemas` with 3-way digest parity and R5-06 fail-closed), published `PANEL` static error table with 3-way exit-code matching (R5-01), Mac-desktop operator-confirmed observed-digest adoption via existing `SaveTool` CAS (DF-057), and keyset-paged `archive list` v3 with host-only native tokens and `domain.PageTokens` cursors (R2-22). Unsandboxed Go `-race` runs against isolated `podway-panel` (`0526c495`) and `podway-v0.2.19` (`03d8817b`) passed across `domain`, `cockpit/...`, `settings`, `delivery/api`, `host` (`TestCockpitPodway*`, `TestCockpitGaori*`, `TestCockpitPlatformAcceptance`), and `archtest`; `bash scripts/with-test-go.sh make check`, 250 Bun tests, `python3 -B frontend/browser/verify-settings.py`, `bash scripts/check-sot.sh`, `node scripts/test-sot.mjs`, and `git diff --check` all passed. |
| 2026-12-07 | E23-T2 cut over Checks to delivered `gaori-obsrv006` (`v0.2.0`, `1212df7a`): reconciled `--attempt-id` operand ordering, `sha256:<64hex>` `excerpt_sha256` 3-way verification, `excerpt_unverified_legacy` no-body DTO isolation, `attempt_mismatch` HTTP 409 refresh, `conditional_remaining` estimates, single-call `--scope all --include-running --limit 50` Watch polling with server-only `config check` empty-vs-configured marker transitions, R4-19 `failure.file`/path stripping on both browser ingresses, and reusable real-binary helpers (`test/acceptance/checks/real.go`). Unsandboxed Go `-race` runs against isolated `gaori-obsrv006`, `gaori-obsrv005` (`4583d287`), `gaori-v0.1.20` (`6f9b60e1`), and `podway-panel` (`0526c495`) passed across `domain`, `cockpit/...`, `archtest`, and `host` (`TestCockpitGaori*`, `TestCockpitPlatformAcceptance`, `TestCockpitPodwayPanelArchive`, `TestCockpitGaoriPollKeepsWorktreeScope`); `bash scripts/with-test-go.sh make check`, 250 Bun tests, `bash scripts/check-sot.sh`, `node scripts/test-sot.mjs`, and `git diff --check` all passed. |
| 2026-12-08 | E23-T3 added six real `gaori-obsrv006` (`1212df7a`) qualification scenarios (`RunningToPassed`, `KilledToAbandoned`, `ExcerptIntegrity`, `ScopedRerunCollision`, `FailureFilePrivacy`, `UnconfiguredToConfiguredEmpty`) in `internal/host/cockpit_gaori_qualification_test.go` plus the reusable deterministic ready/release gate helper (`test/acceptance/checks/gate.go`, `testdata/ready-release.py`). Unsandboxed Go `-race -count=3` passed all 18/18 subtest runs (106.87s) with zero `/tmp/gul-gaori-*` leftovers and zero orphan processes; unset `GUL_E23_GAORI_BIN` skipped cleanly, and `TestToolReadOnly`, `bash scripts/with-test-go.sh make check`, `bash scripts/check-sot.sh`, `node scripts/test-sot.mjs`, and `git diff --check` all passed. |
| 2026-12-08 | E23-T4 passed all 20 isolated live INIT-03 cases (`test/acceptance/init03/`, 579.239s) against the packaged `Gul Candidate.app` (`7661e9ef`) and five pinned K3 binaries. The run covered S1–S8, §5.3 remote read-only and privacy checks and rejection of Gaori `v0.1.20`, `v0.1.21` and an unknown schema major, and §5.4 CLI removal, single-flight `busy` and D50 reverse isolation. Remote Chrome 158 ran at 390×844 without desktop authority. The desktop capture used the `gul_test_probe` WKWebView fallback against the packaged app's `serve` owner. Native AX and a physical handset remain `unverified`. Teardown left no open files, owned processes or scratch paths, and all five protected trees matched their pre-run snapshots. E23 remains In Progress pending assembled Epic validation and Master closeout. See [promoted evidence](../../evidence/aquarium/E23-T4/external-handoff/7661e9ef29a444f0e6ff929d51a7785bca70507eb91c809cbdf747f91e0e6d23/manifest.json). |
| 2026-12-08 | E24-T1 prepared the Sanho v0.2.10 explicit-request adapter and four browser DTOs. Authenticated Invoke and ListWorktrees share the Git inventory, and Watch opens no Sanho process. The pinned contract check and the R5-14/R5-17 dispositions are recorded in [TESTING.md](../../TESTING.md#e24-t1-sanho-v0210-contract) and §10. |
| 2026-12-08 | E24-T2 verified the Usage adapter with the isolated Gaebokchi v0.1.1 pin. The real-binary race test passed for exits 0, 1, 2 and a native 143 drained after the deadline. Host and authenticated API race tests passed for cache-only reads, revoked sessions, registration replacement, stream saturation and publication after disconnect. The 12 targeted Go packages passed after scoped reruns. Go formatting, vet and module checks passed, as did the Settings typecheck, 243 frontend tests and rebuilt bundle check. [Reproduction](../../TESTING.md#e24-t2-gaebokchi-v011-contract). |
| 2026-12-08 | E24-T3 (`8c6044e`) delivered the independent Docs sync and Usage views with manual tool-health probing, validity-flag gating, D34/D28/D36 rendering, R2-25 isolation and 260 passing frontend tests. E24-T4 (`ad3985d`) added reusable isolated fixtures (`test/acceptance/sanhofixture/`, `test/acceptance/gaebokchifixture/`), authenticated Host HTTP qualification against pinned `sanho-v0.2.10` and `gaebokchi-v0.1.1`, bidirectional R2-25 removal/disablement checks and Phase 2 Handoff coordinates. Assembled E24 validation remediated `internal/archtest` and §11/env/remote-policy seams at `aaaffd5`, then passed full serial `make test` (all Go `-race` packages, 260 Bun tests, reproducible bundle and browser E2E), all five pinned real-binary qualification tests (0 skips), and SOT/diff gates. E24 is ready for Master closeout acceptance; Phase 2 opens Sanho `EPIC-004` and Gaebokchi `EPIC-015` closeout/`EPIC-016`. |
| 2026-12-08 | E25-T1 switched Sanho to `version --contract --json` and `-C` worktree targeting with visibility-gated `Watch` polling gated on `observation_reads_hardened: true` (retaining `v0.2.10` explicit-only fallback and rejecting `-dev`), surfaced all four `siblings_status` shapes with polling backoff, and switched Gaebokchi to EPIC-016 `version --json` `read_schemas`/`errors` (rejecting pre-EPIC-016 `v0.1.1`) with `period` and non-null `reset_at` display. Verified against all five pinned K4 binaries with byte-for-byte unchanged `SANHO_HOME`, regenerated API/frontend artifacts, Go `-race` tests, and Bun frontend tests. [Reproduction](../../TESTING.md#e25-t1-sanho-epic-004-and-gaebokchi-epic-016-contract-switch). |
| 2026-12-08 | E25-T2 and assembled E25 validation (`ecb1abf`, remediating consecutive/overlapping Sanho Watch notice preservation and Retry Watch restart) passed all 9 isolated live INIT-04 scenario groups (`test/acceptance/init04/`, 494.526s) against the packaged `Gul Candidate.app` (`2a9930ff`, bound to `ecb1abf` with zero production file changes after `ecb1abf`) and five pinned K4 binaries (`sanho-epic004`, `sanho-v0.2.10`, `sanho-dev`, `gaebokchi-epic016`, `gaebokchi-v0.1.1`). The run verified S1–S7 — including positive Docs sync UI fields on `main`/`behind`/`ahead`, negative validity omissions on `unknown`/`never-fetched`, blocked preview/log rendering, live `DocsSync` UI Watch polling (`>= 13.5s` focused interval under CDP focus emulation, age-only suppression, live mutation render, second-tab switch with `document.visibilityState` hidden override + `visibilitychange` dispatch confirming `POST /gul.v2.Cockpit/Focus` `hidden` HTTP `204` and 0 Sanho reads held `>= 63s` past the initial `behind` read, then tab return + `visibilityState`/focus restoration confirming `Focus` `focused` HTTP `204` and resumed polling, zero unfocused poll during the 17.5s window; degraded `registry_unreadable` backoff pause and resumption measured on a direct Watch stream, and full 60s unfocused cadence + `registry_lock_timeout` backoff covered in Go unit tests), all five byte-for-byte `SANHO_HOME` digests and all four `siblings_status` shapes, D36 Grok `0%` -> `not_measured`, and last-call-verified external `SIGINT` 130 / external `SIGTERM` 143 / R2-23 deadline grace 143 plus `SIGSTOP` no-doc and synthetic no-doc 143 retention — plus §5.3 security/privacy and §5.4 absence/busy/R2-25/D50 isolation. Remote Chrome 158 (`390×844`, `desktop_authority: false`), desktop Chrome 158 (`1440×900`), and packaged `Candidate.app AX` native desktop area rendering (`Settings`, `DocsSync`, `Usage`) all passed; physical handset remains `unverified`. Teardown left 0/0/0 processes/sockets/scratch paths, and all five protected user directories matched their pre-run snapshots. E25 remains In Progress pending final assembled validation and Master closeout. See [promoted evidence](../../evidence/aquarium/E25-T2/external-handoff/2a9930ff7394ee0a2f9c122b1823ddac5c1ef0afa97d5da313b62afdd7dee069/manifest.json). |
| 2026-12-10 | E26-T1 added the Haepari observer adapter on the non-normative EPIC-011 draft: an explicit physical state root with the 103-byte `control.sock` limit and pinned `installation_id`, protocol-range headers on every request, D52/R1-40 `unavailable` mapping, closed allowlist DTOs and Haepari-only page tokens on every ingress, one in-flight `changes/wait` invalidation with in-place fault retry and live-loss frames, and per-job NDJSON streams behind the new `job` Watch selector (FIFO bound of four, `busy` and terminal states replayed to late viewers). Gul clears the parent-context and lock-grant carriers at startup and strips them from every child. The `archtest` read-only guard, the reusable fixture (`test/acceptance/resources/`) and the isolated `haepari v0.1.1` (`cc50d76`) checks are recorded in [TESTING.md](../../TESTING.md#e26-t1-haepari-observer-contract); the Phase 2 coordinates are in `test/acceptance/resources/README.md#phase-2-coordinates`. |
| 2026-12-10 | E26-T2 added the Mulgae observation adapter on the non-normative EPIC-021 draft: I4 admission with `target: "project"`, a declared `PATH` and the `version --json` probe (save-time and runtime, so a stored legacy row loads and only Reviews is `incompatible`), `--project-root` and `--output aquarium-json` with a canonical argv and explicit defaults, rejection of `mulgae-command-result.*`, closed local and remote DTOs with locator stripping and local-only redacted content, and one host store that holds the 10 s `status` and 30 s `runs list` floors across Invoke and Watch on every ingress (shared flights, `429 mulgae_cadence`, a publication-receipt cache, terminal `inspect`/`findings` prefetch and late-viewer delivery). Watch takes `{tool: "mulgae", workspace, review?}` with explicit states, a single-review `busy` gate and live-loss frames. The `archtest` read-only guard, the reusable fixture (`test/acceptance/reviews/`) and the isolated `027e31a` checks are recorded in [TESTING.md](../../TESTING.md#e26-t2-mulgae-observation-contract); the Phase 2 coordinates are in `test/acceptance/reviews/README.md#phase-2-coordinates`. |
| 2026-12-10 | E26-T3 added the Resources view: one global Haepari Watch per tab that only triggers re-reads (no polling, baseline versus tool resync, a 2 s guard between invalidation batches), the shared per-tab Invoke queue, closed DTOs with plain-text rendering, page tokens held in memory, job event backfill with gap rows, and the states matrix on both layouts. The tool-independent `ListWorkspaceRefs` route maps `aq:git:repo` refs to the caller's own Workspaces through bounded discovery flights, and the interim Scenario 6 join attributes Mulgae-held locks from the newest Mulgae runs. Admitted Haepari and Mulgae observer reads moved to the read bucket with an in-flight reservation, and both live-loss frames now carry `binding_lost`. Checks and the isolated Candidate campaign recipe are in [TESTING.md](../../TESTING.md#e26-t3-resources-views). |
| 2026-12-10 | E26-T4 added the Reviews view: a per-Workspace area with one Mulgae Watch per tab (no `after`, baseline versus tool resync, `binding_lost` as the only live-loss signal, a backoff with a sliding limit of 4 reopens per 60 s), Invoke only on a user action or a terminal receipt through the shared queue, run, inspection and findings panels with one `runPanelState` for Watch and Invoke, Mac-local finding and report content behind `local_ingress`, client-side hiding of `.mulgae/` locators, plain-text rendering enforced by a source guard, advisory CI and content labels, a scope-conditional admission-HEAD label and an `outOfScope` state. `TestCockpitE26D50` and `TestCockpitE26R225` qualify the assembled E26 isolation, and `cmd/reviews-fixture` hosts the campaign scenario. Checks, the campaign recipe and the consolidated Phase 2 coordinates are in [TESTING.md](../../TESTING.md#e26-t4-reviews-views-and-assembled-e26-qualification). |
| 2026-12-10 | Assembled E26 validation over `98d4d42` (E26-T1), `32c31d8` (E26-T2), `87452e8` (E26-T3) and `8732dee` (E26-T4), with documentation-only closeout corrections, passed the full serial `make test` on the closeout candidate, both pinned isolated real-binary commands (`haepari v0.1.1` `cc50d76`: `unavailable` and capture projection; Mulgae `027e31a`: `incompatible` and `mulgae-command-result.*` rejection; 0 skips), the assembled `TestCockpitE26D50` and `TestCockpitE26R225`, and the SOT and diff gates. Isolated Gul Candidate campaigns on `1440x900` and `390x844` passed: E26-T3 on its committed tree and E26-T4 (run 11) on the T4 candidate before its Reviews-client correction, which Bun tests cover. Results: bidirectional D50 and R2-25 isolation, 0 canary or `.mulgae/` hits over DOM, response bodies and Watch chunks, at most one in-flight Invoke per tab, `status` and `runs list` floors held across reconnects; the physical handset is unverified. Follow-ups are E26-FB-001..010 in [deferred feedback](../deferred-feedback.md). Phase 2 opens Haepari `EPIC-011` and Mulgae `EPIC-021` from [TESTING.md](../../TESTING.md#phase-2-coordinates) |
| 2026-12-16 | E27-T5 passed all 8 isolated live INIT-05 scenario groups (`test/acceptance/init05/`, 548.502s) against the packaged `Gul Candidate.app` (`89a160a5`, bound to `163ae103` with zero production diffs after `467a542`) and all five pinned Gate K5 binaries (`haepari-v0.1.2`, `haepari-v0.1.1`, `mulgae-epic022`, `mulgae-epic021`, `mulgae-027e31a`). The campaign verified S1–S6 (real `mulgae-epic022` lock contention & hand-over with `aq:git:repo:*` workspace mapping, Haepari epoch restart post-restart `resync -> current` slice and fresh Resources query, capacity-1 resource contention dynamically matching Haepari `jobs.list` order and exact `queue_position=1` with 54-kind scalar-checked G-19 event field allowlist verification, Reviews on projects A & B with `omitted_count >= 1`, `diagnostic_only`, advisory `ci_decision`, `E26-FB-005` open-panel layout with real findings page 2 and report content on `1440x900` plus inline panel with zero content buttons on `390x844`, S5 receipt-keyed cache pre-terminal `0/0` -> initial population -> `0` extra spawns across reload, and S6 pinned `mulgae-epic021` `e29db95` provisional holder join + unattributed fallback), §5.3 security/privacy/cadence floors (0 handles, 0 `.mulgae/` URIs, sanitized §5.5 response samples on both ingresses, remote `read-finding`/`read-report` HTTP 403 with 0 spawns, real 10s `status` & 30s `runs list` floors verified right before expiry at 9.212s/28.501s and refreshed after expiry, ambient canary stripping, 0 mutation controls), and §5.4 R2-25/`E26-FB-002` binary removal, bidirectional D50 (total Dolgorae UDS HTTP request delta `0`, `SETTINGS_HEALTH_CODE_DISABLED`, and `ListSessions` HTTP 400 `failed_precondition`/`ERROR_CODE_PROVIDER_BLOCKED` while disabled; delta `>= 1` after re-enable), `mulgae-027e31a` `incompatible`, wrong `installation_id` / `haepari-v0.1.1` `unavailable`, and real K5-4 `/usr/bin/sqlite3` `STORAGE_UNAVAILABLE` HTTP 503 (`verified`). Strict native packaged `Candidate.app AX` (`Settings`, `Resources`, `Reviews`), desktop Chrome 159 (`1440x900`, `local_ingress: true`), and remote Chrome 159 (`390x844`, `desktop_authority: false`) all passed; honest `unverified` disclosures are limited to `physical_handset` and `shared_system_haepari_registration` (`~/.haepari-release` isolation enforced via explicit isolated `HAEPARI_HOME`, Gul Seatbelt write-deny, and 0 traced references across 546 scanned artifacts; concurrent system metadata diff recorded 2 `mtime_ns`/`ctime_ns`-only entry changes with 0 added, removed, or non-mtime changes). Self-recorded cleanup was `0/0/0` (`E26-FB-004`, strict runner process lineage only), and all six immutable protected trees plus full `~/.sorage` matched pre-run metadata snapshots. E27 remains In Progress pending assembled validation and Master closeout. See [promoted evidence](../../evidence/aquarium/E27-T5/external-handoff/89a160a5a352c8726fd3416dac9b1049808ac0e8640b148d0c0d8eb4059f9ee6/manifest.json). |
| 2026-12-17 | E28-T1 added the interim Sorage `/api/v1` adapter (`internal/cockpit/contracts/sorage/`, `serviceclient/sorage.go`, `router/sorage.go`, `host/cockpit_sorage.go`), embedded contract/manifest/static error table, closed recursive per-shape projections with linear-time host-path redaction across Invoke and Watch, `R2-12` credential isolation (`0600`, `O_NOFOLLOW`, `Nlink == 1`, `F_GETPATH` APFS-alias & inode-pin checks outside `<SORAGE_HOME>/state/`, unauthenticated `/api/v1/health` `installationId` verification), `R1-41` `nextCursor` propagation, `R3-11` visibility-gated `handoff.list` polling with diagnostics/compose/upload excluded and enforced by `archtest`, trusted-only `Idempotency-Mode: replay-only`, reusable non-normative fixture (`test/acceptance/handoffs/`), and `GUL_E28_SORAGE_BIN`-gated real `sorage v0.1.6` (`31e2a3ec`) wire verification (`0` skips). Checks and Phase 2 coordinates are in [TESTING.md](../../TESTING.md#e28-t1-sorage-api-v1-adapter) and `test/acceptance/handoffs/README.md`. |
| 2026-12-17 | E28-T2 added the Handoffs view and first-release remote actions inside `"handoffs-memos"` (`frontend/src/handoffs-{model,client,watch,view}.ts(x)`), isolated from the upcoming E28-T3 Memos sub-view: real `sorage v0.1.6` 5-state filtering and `nextCursor` continuation, metadata-only detail opening with coherence and same-revision receipt preservation, explicit click-only `read_with_effect` `handoff.content` via `/gul.v2.Cockpit/Download` with SHA-256/`ETag` verification and download-only handling for HTML/SVG/binary attachments (zero inline HTML), all ten remote actions with observed-version preconditions, `confirmPinned` Handoff-ID string alignment, version-bound destructive confirmation and `clients.stepUp` flows, real broker/poll Sorage `BindingLost` propagation (`internal/cockpit/fanin/`), and reproducible frontend bundle verification (430 Bun tests, `make frontend-check`, Go `-race` across `fanin`/`router`/`archtest`/`delivery/web`/`test/acceptance/handoffs`/`host` Sorage tests). |
| 2026-12-17 | E28-T3 added the Memos sub-view and settled `R2-20` (`REQ-SORAGE-007`) inside `"handoffs-memos"` (`frontend/src/memos-{model,client,storage,recovery,view}.ts(x)`): project-scoped `open` default and explicit `allProjects`, literal case-sensitive search, `nextCursor` continuation, text-only `SafeMarkdown` detail with closed Memos read-only until reopen, all five `key-replay-only` mutations with exact closed `sorage v0.1.6` inputs, iterative redaction-aware receipt verification, sparse unsaved edit drafts with explicit conflict reconciliation, per-tab `sessionStorage`-only boundary isolated to `frontend/src/memos-storage.ts` (`<=1` `installationId`-bound fail-closed pending attempt with tab-wide gate across Handoffs↔Memos switches and reloads, `recover: true` replay-only recovery, `<=32` metadata-only abandoned notices without silent eviction), assembled `TestCockpitE28D50` and `TestCockpitE28R225` isolation tests, canonical docs, and reproducible frontend bundle (461 Bun tests, `make frontend-check`, unfiltered `internal/archtest`, `host` E28/Sorage `-race`, SOT gates). |
| 2026-12-17 | Assembled E28 validation over `08c5de1` (E28-T1), `33ec688` (E28-T2), and `6c8ff66` (E28-T3), with validation fixes `0bbd898` (`gofmt`), `52f1081` (scoping Sorage `binding_lost` Watch frames to explicit Sorage subscriptions for `EventPrivacy` and aligning Phase 2 `EPIC-026` notes), and `32c9142` (`verify-settings.py` `ToolArea` E2E scope alignment), passed full serial `make check`, `make test-unit` and `make test-int` (461 Bun tests, reproducible frontend bundle, all Go `-race ./...` packages including unfiltered `internal/archtest`, `TestCockpitE28D50`, `TestCockpitE28R225`, and `TestCockpitPlatformAcceptance/EventPrivacy`), all five `make test-e2e` browser campaigns, `GUL_E28_SORAGE_BIN` real `sorage v0.1.6` (`31e2a3ec`) `TestSorageV016RealWireAdapter` (`0` skips), `test-validate-product-makefile.mjs`, SOT/diff gates, continuous `ee` PASS, and independent whole-Epic `rev-e28-val` APPROVE. Non-blocking follow-ups are recorded as `E28-FB-001`..`002` in [deferred feedback](../deferred-feedback.md). Master-delegated Initiative CO accepted E28; the roadmap marks `E28` `Completed`, and Phase 2 opens `Sorage EPIC-026` from `test/acceptance/handoffs/README.md` and [TESTING.md](../../TESTING.md#e28-t1-sorage-api-v1-adapter). |
| 2026-12-17 | E29-T1 switched Gul's Sorage adapter to the delivered Gate K6 (`Sorage EPIC-026`) Unix domain socket service profile (`openapi-v1.json` `sha256:3e2aa9ae...`, `aquarium-operations.json` `sha256:81cd77c5...`, 74 operations, 76 static error codes): extended `contracts/manifest.go` with OpenAPI `not.required` / `not.anyOf` mutual-exclusion validation for `handoff.revise.*` disjoint shapes, added API-base path resolution in `serviceclient` (`client.go`/`events.go`), switched Sorage discovery to live UDS `/aquarium/v1/describe` + `/aquarium/v1/operations` (`peer_check: "path-permissions"` `0700`/`0600` + Darwin `LOCAL_PEERCRED` + `daemon.json` `installationId == describe.instance_id` + `<= 103B` `SorageSocketPath` save/connect validation + fresh UDS `health()` dial), retired E28 interim loopback/token-file code (`ConnectSorageV1`, `Config.SorageCredentialPath`, `sorageInodePins`), enforced K6 preconditions (`expectedRowVersion` on `pin`/`unpin`/`archive`/`unarchive`/`deletion_request`/`deletion_reject`, `If-Match` + `expectedRevision` on `config.update`), server-side `?disposition=attachment` injection on `handoff.content`, `Aquarium-Passive-Read: 1` on background reads, and D16 ceiling (keeping Item 14 retired ops and E29-T2 Channels unbound), switched Watch polling to `runtime.changes` (`sorage.changes`, zero query params, dotted `data.marker`, `data.epoch` rotation -> `resync`, domain-scoped `HandoffsWatch` refresh), settled `E28-FB-001` (fixture deletion lifecycle) and `E28-FB-002` (`handleStepUp` catch recheck), refreshed `test/acceptance/handoffs/` and opt-in real-binary tests (`GUL_E29_SORAGE_BIN` `sorage-epic026` `1ee60019` + `GUL_E29_SORAGE_V016_BIN` fail-closed `31e2a3ec`, `0` skips), synced all 5 Makefile/validator sites, and rebuilt the verified frontend bundle. See [TESTING.md](../../TESTING.md#e29-t1-sorage-gate-k6-uds-adapter-and-contract). |
| 2026-12-17 | E29-T2 added strictly read-only Sorage Channels (`REQ-SORAGE-008`): admitted `channel.list`, `channel.get`, and `channel.messages` onto the browser read budget with explicit `channels.read` capability gating (`Policy.Requires` in `router/router.go` & `router/sorage.go`), exact K6 OpenAPI query allowlists (`channel.list` `state`/`limit`/`cursor` with `Result.Page.NextCursor`; `channel.messages` `all`/`after`/`from`/`kind`/`limit` with integer `after` sequence continuation and `Page == nil`, refusing `wait`/`timeout`/`interval`/`asUser` and all Channel writes/acks with zero upstream calls), closed local+remote DTO projections (`sorage_projection.go`) stripping `bodyPath` (`mac_only`) unconditionally and redacting embedded host paths on all untrusted free-text fields while preserving `body: null` and `bodyPending: true`, static & policy `archtest` guards (`internal/archtest/sorage_policy_test.go`), the read-only **"채널"** (`channels`) sub-view inside `"handoffs-memos"` (`frontend/src/channels-{model,client,view}.ts(x)`) sharing one single `sorage.changes` Watch stream per tab across Handoffs and Channels (`domains.channels` invalidation + `resync`, non-clobbering `newUpdates`, roving 3-tab accessibility, mobile focus restore, zero write/wait/ack controls, zero browser storage, zero unsafe HTML), extended `test/acceptance/handoffs/` fixture + `TestCockpitSorageChannelsReadOnlyAndCapabilityGate` + live `sorage-epic026` Channel verification in `TestSorageEPIC026RealUDSAdapter` (`0` skips), canonical docs, and rebuilt verified frontend bundle. See [TESTING.md](../../TESTING.md#e29-t2-read-only-sorage-channels). |
| 2026-12-18 | E29-T3 passed all 9 isolated live INIT-06 scenario groups (`test/acceptance/init06/`, 409.225s) against the packaged `Gul Candidate.app` (`adb93230`, bound to `bdddc71c` with zero production diffs) and all five pinned Gate K6 artifacts (`sorage-epic026` `1ee60019`, `openapi-v1.json` `3e2aa9ae`, `aquarium-operations.json` `81cd77c5`, `aquarium-describe.json` `6bdbf818`, and pre-EPIC-026 `sorage-v0.1.6` `31e2a3ec`). The campaign verified S1 (all 10 live retiring Sorage Web UI routes probed on `sorage-epic026` and all 14 journeys — 13 retiring Web UI journeys plus 1 additive read-only Channel journey — mapped to verified Gul journeys or Master-approved dispositions incl. Item 14 Option A for `WEB-007`/`WEB-008`/`WEB-019`), S2 (zero `handoff.content` calls on detail open, explicit body click records `firstFetchedAt` and blocks sender `sorage withdraw` with exit `65` `HANDOFF_ALREADY_FETCHED`), S3 (all 10 remote Handoff actions individually probed with `409 ROW_VERSION_CONFLICT`/`REVISION_CONFLICT` on stale versions and zero state mutation, followed by current-version `200`, plus all 3 destructive operations individually probed for unstepped `403`, unconfirmed `403`, and stepped-up confirmed `200`, plus `confirmPinned` on pinned deletion), S4 (all 5 Memo mutations, live wire-dropped `POST /api/v1/memos` recovery via `Idempotency-Mode: replay-only` with identical key and zero duplicates, unresolved write gate persisting across reload, sparse edit draft preserved across reload, concurrent conflict handling, and zero domain lists in browser storage), S5 (read-only Channels `channel.list` `nextCursor`, `channel.get` roster, `channel.messages` `all=false`/`all=true`/`after`, escaped XSS canary, zero `bodyPath`, zero write/wait/ack controls), S6 (HTML & binary downloads via `/gul.v2.Cockpit/Download` with `?disposition=attachment`, `Content-Disposition: attachment`, `nosniff`, `no-store`, sandbox CSP, Range `206`/`416`, zero inline HTML), S7 (structured [Parity Record JSON](../../evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/parity-record.json) and [Parity Record Markdown](../../evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/parity-record.md) covering all Sorage `ADR-0043` Web UI retirement requirements plus `MEM-014`/`HPR-014` for Sorage `EPIC-027`), §5.3 security/privacy (208 cumulative campaign-wide UDS calls audited with 100% `Aquarium-Actor: user`, 0 `Authorization` headers, `state/api-token` `chmod 0000`, 0 `/api/v1/diagnostics` calls, 0 remote host-path leaks, D16 unbound ops incl. `handoff.revise.{upload,path,no_change}` HTTP `403` with 0 non-passive upstream calls, widened manifest fail-closed `incompatible`, D33 `admin_config` `runtime.reload`, `runtime.restart` remote/unstepped/unconfirmed `403`, and `config.update` with `If-Match` + `expectedRevision` local stepped-up confirmed `200`), and §5.4 absence/incompatibility/bidirectional D50 (Sorage stop -> `unavailable`/HTTP `502` with zero auto-restart while Dolgorae & Workspaces stay unaffected; Dolgorae disabled -> `SETTINGS_HEALTH_CODE_DISABLED`/HTTP `400` with `0` Dolgorae UDS requests while Sorage Handoffs/Memos/Channels work; pre-EPIC-026 `sorage-v0.1.6` fails closed `unavailable`/HTTP `502`). Strict native packaged `Candidate.app AX` (`Settings`, `Handoffs`, `Memos`, `Channels`), desktop Chrome 159 (`1440x900`, `local_ingress: true`), and remote Chrome 159 (`390x844`, `desktop_authority: false`) all passed; honest `unverified` disclosure is limited to `physical_handset`. Cleanup was `0/0/0`, Seatbelt write-denial booleans were derived from a live preflight write-denial canary probe and logical+resolved `.sb` inspection, and all immutable protected trees plus full `~/.sorage` (638 entries, 0 changes, 0 traced refs across 439 scanned artifacts) matched pre-run snapshots. See [promoted evidence](../../evidence/aquarium/E29-T3/external-handoff/adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da/manifest.json) and [TESTING.md](../../TESTING.md#e29-t3-init-06-sorage-parity-gate-and-acceptance-campaign). |
| 2026-12-21 | Following completion of standalone Gul Epic `E34` ([Overhaul](GUL-OVERHAUL.md), `c4a3de20` / `5e61321` / `3de32c23`), cross-audited `gul` and sibling repositories ahead of `INIT-07` activation and recorded Master decision D56 (Interface Set Rev 1.7.0): accepted already-Completed `Podway v0.2.20` (`XREFS` `cba95690` / `v0.2.20` `d3237774`, Store generation 18 post-`DIRWS` `83a52a01`, 36th I4 read row `route: "session.context"` / `podway context show`) as a Rule 2/7 pre-completion exception and moved it into `E30` (`E30-T1`..`E30-T4`) alongside isolated `../.producer-packets/` builds for Dolgorae `v0.2.0` (`2e5235a3`), Mulgae `EPIC-022` (`f7032f49`), Haeryong Gate K10 (`431e5bab` document/version/capability `context_refs` projections & Documents/Jobs `?context_ref=` filter), Haepari `v0.1.2` (`ddea3fcc` clickable public refs with browser-wide omission of `lock-request` handles), and Sanho `EPIC-004` (`d3dca298` `application_commit` joins); defined 1-hop correlation rules across all 9 areas, bounded selection-time reverse by-ref lookup, and §6.8 `context show` cadence; closed §12 item 16 (`R5-11`); and locked Phase 2 Handoff rules for `Gaori CTXRF` (`D56` pre-deciding `R4-21` and `R1-27`/`R4-18` for `ADR-0026` in `CTXRF-001`) and `Sorage EPIC-028` (`R1-28` JSON/multipart fields, list+detail DTO `context_refs`, `R3-09`, `skills/use-sorage`, conditional `SVC-007` re-pin in `E31-T1`), and archived/retired completed standalone plan files `INIT-01`..`INIT-06` into `docs/initiatives/README.md` §10. |
| 2026-12-21 | E30-T4 passed the assembled live E30 qualification suite (`TestCockpitE30LiveQualification`, `-race`, 324.97s, 0 skips) against all 6 isolated producer packets (Dolgorae `2e5235a3`, Podway `v0.2.20` `d3237774`, Sanho `v0.2.11` `d3dca298`, Mulgae `EPIC-022` `f7032f49`, Haepari `v0.1.2` `ddea3fcc`, Haeryong K10 `431e5bab`), the 2 reusable Phase 1 fixtures (`Gaori CTXRF` and `Sorage EPIC-028`, explicitly disclosed pending Phase 2 producer Epics and `E31-T1`/`E31-T2` live cutover), and real headless `HeadlessChrome/159.0.0.0` against the live assembled Gul HTTPS server on Mac-local (`local_ingress: true`, 186 RPC responses scanned) and simulated Tailnet remote ingress (`fixtureServe` `ServeInspector` + loopback `--host-resolver-rules` MAP exercising `router.Remote` / `local_ingress: false` / `desktop_authority: false`, 184 RPC responses scanned; `physical_handset: unverified`), plus full serial `make test` (exit 0, 557 Bun tests, all Go `-race` packages, reproducible bundle, and 5/5 browser E2E campaigns). During live qualification, fixed `internal/cockpit/correlation/graph.go` under a two-direction roadmap-anchor scoping rule aligned in `architecture.md` §15.3, `REQ-COCKPIT-019`, and `ADR-0062`: reverse lookup (`LinksForRef`) admits global-tool records (`rec.RepoRef == ""`) carrying an explicit matching strict 64-hex `aq:git:repo:<sha256>` in `ContextRefs` (while workspace-scoped records `rec.RepoRef != ""` match strictly on `rec.RepoRef == repoFilter`), whereas outgoing roadmap anchors (`LinksForRecord`) strictly require verified `rec.RepoRef != ""` (`StatusUnresolved` / `ReasonForeignScope` when empty, preventing cross-repo task conflation). Added a test-only `clirunner.SetSpawnObserver` seam (enforced by `archtest` `TestSpawnObserverTestOnly`, keeping `runProcess`'s 6-argument signature untouched) and zero-production-change UDS counting proxies verifying: exact Podway 6-session oracle (`sel1=4` + truncated, `sel2=2` + `4` hits, `sel3=0`, Watch resync `0` `context show` + `1` `status --compact` + `1` `archive list`), Go-core `JoinRefs` Haepari lock resolution with `0` leaked handles across live DOM + HTTP JSON responses (186 local + 184 remote RPC responses + Go HTTP sweep), complemented by `internal/archtest` `TestBrowserContextRefsHandleCanarySweep` covering `PublicContextRefs`, `PublicWireContextRefs`, `BrowserLinkSet`, `ProjectCLIRead` (Podway `session.context` & Gaori `runs list`), and `ProjectRemote` (Haeryong document & Sorage `handoff.get`), plus `internal/cockpit/fanin` `TestPathWithoutRemoteDTOAndLocalHaepariProjection` covering Haepari Watch/event frames (Podway Watch frames have no dedicated handle canary test yet), live Sanho `pre-push` `application_commit` with invariant `SANHO_HOME`, Scenario 4 live unreferenced Dolgorae/Podway sessions + Phase 1 `Gaori CTXRF` fixture unreferenced & 200-byte (`R1-27`) runs, Scenario 5 normal unresolved badges (`not_indexed`, `foreign_scope`, `tool_unavailable`) with `0` `<ErrorCard>` and `0` retry loops plus fail-closed `400`/`403`, Scenario 6 live Dolgorae/Haeryong `?context_ref=` filters + live observed interval concurrency across 2 registered worktrees (Podway `1/1 <= 4/1`, Sanho `2/1 <= 2/1`; overall `4`/`2` cap queuing under `>4`/`>2` distinct roots covered by hermetic `internal/cockpit/clirunner` tests; Mulgae 10s/30s cadence floor queuing exercised live at `2` reads -> `1` spawn each) + 62s idle window (`6` active Podway Watch reads, `0` inactive domain polls across all 7 inactive tools), D50 (`0` Dolgorae UDS requests while other areas keep working), R2-25, workspace detach `403`, D33 Dolgorae survival, 13 immutable protected host trees + 8 sibling repos clean (`0` violations), and `0/0/0` scratch cleanup across 11 tracked roots. See [promoted evidence](../../evidence/aquarium/E30-T4/manifest.json) and [TESTING.md](../../TESTING.md#e30-t4-assembled-live-e30-qualification). |
| 2026-12-21 | Whole-Epic Validation of `E30` (`bc0b703..7cd172a`: `E30-T1` `fff9ed6`, `E30-T2` `9a4c90a`, `E30-T3` `14400bb`, `E30-T4` `7cd172a`) passed unanimously (`3/3 PASS`: continuous `ee-e30`, fresh non-authoring `to-e30-val1`, fresh non-authoring `to-e30-val2`, plus CO audit) with zero code changes, reusing `7cd172a`'s exact-tree-SHA full serial `make test` and 6-binary live qualification ([promoted evidence](../../evidence/aquarium/E30-T4/manifest.json)). Non-blocking follow-ups are recorded as `E30-FB-001`..`003` in [deferred feedback](../deferred-feedback.md). `E30` is now `Completed`; Gate K7 opens Phase 2 Handoffs to `Gaori CTXRF` and `Sorage EPIC-028`. |
| 2026-12-21 | E31-T1 integrated delivered live `Gaori CTXRF` (`1f81b5d9`, `../.producer-packets/init07-bins/gaori-ctxrf/gaori`, SHA-256 `45a8ab77...`, reporting `version: "v0.1.20"` with `capabilities: ["context_refs"]`, 9 `read_schemas[]`, 14 `errors[]`) and `Sorage EPIC-028` (`e7be1108`, `../.producer-packets/init07-bins/sorage-epic028/sorage`, SHA-256 `285f951c...`): re-pinned `internal/cockpit/contracts/sorage/openapi-v1.json` and `contracts.SorageContractPin` / `frontend/src/tool-registry.tsx` under `SVC-007` to `sha256:5db6253e93072bdc52ac40e9aabd0b8311b8a02a40d36a52bb792a1670ef940c` while keeping `aquarium-operations.json` unchanged (`sha256:81cd77c5...`) and `router.SoragePolicies()["memo.add"]` closed without `context_refs` (D56); updated `test/acceptance/handoffs/fixture.go` so `describe.capabilities` includes `"context_refs"` when `EnableEPIC028` is active; converted `GUL_E29_SORAGE_BIN` (`sorage-epic026`, `1ee60019...`) to the pre-`EPIC-028` pin-mismatch fail-closed refusal check (`ToolIncompatible` / HTTP `409` / zero fallback) while retaining `GUL_E29_SORAGE_V016_BIN` (`unavailable` / HTTP `502`); added strict public `ContextRef` filtering to `ChecksRuns` (`frontend/src/checks-view.tsx`, `library-transport.ts`, `ko.ts`, `checks-view.test.tsx`) rejecting private handles and malformed refs client-side with zero upstream calls; added env- and SHA-256-gated live tests in `internal/host/cockpit_e31_live_test.go` (`GUL_E31_GAORI_BIN` and `GUL_E31_SORAGE_BIN`, unset across all 5 Makefile/validator sites) verifying live `R4-21` `summary.json` (zero `context_refs`, invariant modulo per-run execution metadata, `summary_sha256` matching raw bytes) + `status.json` (exact 10-input `status_hash` recomputation excluding `context_refs`) + `.running.json` storage, `runs list --context-ref` + cold reverse lookup, `>187`-byte scoped runs (`R1-27`/`R4-18`), unreferenced runs, `>16` explicit ref fail-closed, full live Sorage UDS compatibility + Channels + header audits, `R1-28`/`SVC-009` JSON/multipart request-field persistence on both Handoffs and Memos vs audit-only `Aquarium-Context`, D11 Memo `key-replay-only` invariance with altered refs (verifying preserved original `context_refs`), `R3-09` verbatim return filtered solely by Gul `PublicContextRefs` across local & remote browser DTOs, and live Gaori↔Sorage↔Channel cross-links across local and remote ingresses (`E31-T2` owns the assembled 8-producer campaign). See [TESTING.md](../../TESTING.md#e31-t1-live-gaori-ctxrf-and-sorage-epic-028-integration). |
| 2026-12-21 | `E31-T2` delivered and verified the assembled 8-producer headless-by-default `INIT-07` acceptance campaign (`TestCockpitE31LiveAcceptance` + `frontend/browser/verify-e31-live.py`, opt-in via `GUL_E31_LIVE_ACCEPTANCE=1` stripped across all 5 Makefile/validator sites) against all 8 pinned clean-archive binaries (Dolgorae `2e5235a3`, Podway `v0.2.20` `d3237774`, Gaori `CTXRF` `1f81b5d9`, Sorage `EPIC-028` `e7be1108`, Sanho `v0.2.11` `d3dca298`, Mulgae `EPIC-022` `f7032f49`, Haepari `v0.1.2` `ddea3fcc`, Haeryong K10 `431e5bab` — zero Phase 1 fixtures), packaged `Gul Candidate.app` (`gul serve` + desktop `Attach` `desktop: true` + real `gul diagnose --json` samples), and headless Chrome across all 4 viewports (`1440x900` & `1280x900` local; `834x1194` & `390x844` simulated Tailnet remote; `0px` overflow; `physical_handset: "unverified"`). Closed `E30-FB-001` (`TestProjectPodwayWatchHandleCanary`, `archtest` `ProjectPodwayWatch` sweep, and live browser Watch/SSE streaming chunk scanning on both ingresses with `0` handle leaks), `E30-FB-002` (fail-closed `trigger_diffs`, `36s` browser-open idle window + `62s` Go idle window with `0` inactive domain polls, producer-level `browser_tab_switch`/`browser_reload` telemetry, proto3 JSON `desktop` check, strict SQLite-only `~/.sorage` diff tolerance, harness-`TMPDIR` Playwright dirs, and self-emitted disclosure metadata & `manifest.json`), and `E30-FB-003` (5 distinct live Git worktrees verifying live Podway `4/1` and Sanho `2/1` concurrency caps through real `clirunner.Runner`), plus INIT-07 Scenarios 1–7 (`>16` pre-effect refusal on all 6 ref-accepting producers, D37 `14 explicit + ambient` overflow in Dolgorae & Mulgae, D11 Gaori `R4-21` / Haeryong digest / Sorage replay invariance), §5.3 I1 creation rules, §5.4 all-8-tool removal/incompatibility & bidirectional D50 + D33 survival, `0/0/0` cleanup, and untouched protected trees (`evidence/aquarium/E31-T2/manifest.json`; `E31` awaits Whole-Epic Validation). See [TESTING.md](../../TESTING.md#e31-t2-assembled-8-producer-init-07-acceptance). |
| 2026-12-22 | Whole-Epic Validation of `E31` (`7ea41ae2..e0de99ba`: `E31-T1` `aa3ab96f`, `E31-T2` `e0de99ba`) passed (`ee-e31` `PASS` 6/6 criteria, `0` findings; both tasks approved by independent `herdr / claude / opus / xhigh` completion reviews and fresh Task Evaluators) with zero code changes, reusing `E31-T2`'s exact-production-code-tree full serial `make test` (`exit 0`, `15m 36s`) and freshly verified 8-producer campaign (`TestCockpitE31LiveAcceptance`, `-race`, `528.80s`, `8/8` subtests PASS, `0` skips, packaged `Gul Candidate.app` `sha256:da7dc761c9179ba021af32ae78576d48e4e267f3381abf06eb204811ef56cfb6`, [promoted evidence](../../evidence/aquarium/E31-T2/manifest.json) `sha256:2cabc77928d3125e8c66dc1b1e3379ad077b3fdb57f845d4e9c6383086fc0081`). `E30-FB-001`..`003` are closed; non-blocking follow-ups `E31-FB-001`..`002` are recorded in [deferred feedback](../deferred-feedback.md). `E31` is now `Completed` (`Active Task: None`); `GUL-COCKPIT.md` is retained for Planned `E32`/`E33`, and `INIT-07` §10 archival/retirement remains with Initiative CO pending Master's final acceptance. |
| 2026-12-22 | Master accepted `INIT-07` (`E30`/`E31`, archived in [Initiatives §10.7](../initiatives/README.md#107-init-07-cross-tool-correlation)) and registered standalone Gul Epic `E35` (`E35-T1`..`E35-T5`, [Test Optimization](GUL-TEST-OPTIMIZATION.md)) outside Initiatives under D45 ahead of `INIT-08` (`E32`, `Next: E35-T1`). |
| 2026-12-25 | `E32-T2` extended `scripts/check-sot.mjs` (`readReleaseScope`) and `scripts/test-sot.mjs` for non-contiguous comma-separated `Release scope:` declarations (e.g., `E0..E31, E34, E35`) with strict fail-closed validation and `releaseFixture()` normalization; added opt-in isolated-home parity preflight `TestCockpitE32ParityPreflight` (`GUL_E32_PARITY_PREFLIGHT=1`) exercising real Gate K8 `haeryong-epic012` (`58cac8de...`) across all 7 `EPIC-015` categories with sub-item-computed verdicts (`1 Pass` / `5 Fail` for D16/CLI-retained absent sub-items pending Master owner disposition prior to Haeryong `TASK-015-01` / `1 Indeterminate` for unverified AI-populated Wiki Manager records) and real `sorage-epic028` (`285f951c...`) across all 5 `INIT-06` journeys (`5/5 Pass`, `0 Fail`, `0 Indeterminate`) through Gul's real `Host`/`BrowserBoundary`/`Router` stack with measured `0/0/0` cleanup and untouched protected host trees (`handoff_status: pending_e32_t3_release`); fixed real Haeryong lifecycle preview item-ID validation uncovered by the preflight in `internal/cockpit/router/library_panel_confirmation.go` (`validLifecycleItemID` validating `page_position` 3-part `<principal>/<version>/<LibraryPage>`, `incoming` `<uuid>/<ConsoleToken>`, `annotation_history` `<uuid>/<decimal>`, and `reading_position`/`review`/`revisit`/`reader_preference` `<principal>/<uuid>`); and promoted bounded redacted evidence to [evidence/aquarium/E32-T2/manifest.json](../../evidence/aquarium/E32-T2/manifest.json). See [TESTING.md](../../TESTING.md#e32-t2-non-contiguous-release-scope--isolated-home-haeryongsorage-parity-preflights). |
| 2026-12-26 | `E32-T3` prepared the Option B local `v0.1.1` release settlement: updated Roadmap §8 `Release scope:` to `E0..E31, E34, E35`, bumped `scripts/package-app.sh` `VERSION` to `0.1.1`, settled `CHANGELOG.md` as `## v0.1.1 - 2026-12-26` (preserving `v0.1.0` verbatim and reconciling superseded intermediate Library/shell wording), and verified `make test-prepare`, `scripts/test-package-app.py`, and production `make app APP_CHANNEL=production` dry-run + `verify-cli-smoke.py`. Historical `docs/required-specs.md` §7 `REQ-QA-006` disposition rows remain pending (matching `v0.1.0` / `2c87e39`), so this local Option B artifact does not claim `check-sot.mjs --release-readiness` disposition sign-off. The final clean-tree packaged `Gul.app` artifact is targeted at `../.producer-packets/init08-bins/gul-e32-release/` (built post-commit so `package-manifest.json` records `source.dirty: false` and the committed `HEAD` SHA); remote push, Git tag, hosted GitHub Release, and global `/Applications/Gul.app` installation remain explicitly deferred until post-`INIT-08` per Master's 2026-12-25 Option B decision. |
| 2026-12-26 | Whole-Epic Validation and closeout of `E32` (`a2fd6d3..4294d86`: `E32-T1` `efee198`, `E32-T2` `6ec333c`, `E32-T3` `4294d86`) passed (`ee` Whole-Epic Validation `PASS`, 0 Critical / 0 High; clean-candidate `make test` PASS `449s`; `make test-deploy` PASS `169s` including Gate K8 `TestBranchBWKWebViewLiveHaeryong` `5.03s` and `verify-correlation` 72/72; `0/0/0` cleanup; retained clean Option B local release package `../.producer-packets/init08-bins/gul-e32-release/` `Gul.app` `v0.1.1` bound to `4294d86`, `source.dirty: false`, executable SHA-256 `79f818bdfd1d6302e8894ccc3a896da31d2b28a81ed4a5e7966fd08650d56b41`, `package-manifest.json` SHA-256 `831f36baa467eefe7d5e5bb6b2abb4df0eb272f832754e8fa8db77e4f46d1362`, `verify-cli-smoke.py --verify-release` PASS; promoted parity evidence [evidence/aquarium/E32-T2/manifest.json](../../evidence/aquarium/E32-T2/manifest.json) `sha256:86006787...`). `E32` is now `Completed` under Initiative CO closeout approval (`init-08-co`, zero push/tag/hosted Release/global install; `GUL-COCKPIT.md` retained for Planned `E33`). |
| 2026-12-26 | Post-E32 real-integration fix (`5624be704d4825805fc2e13de70053041b1e7a0c`) resolved the real Haeryong `/rd/` draft preview `DraftChannel` handshake timeout caught by Haeryong `TASK-015-05` (`library-viewer-shell.tsx` + `library-viewer.ts`, 32/32 viewer/native tests + `make test-prepare` + `internal/delivery/web -race` PASS) and atomically repackaged `../.producer-packets/init08-bins/gul-e32-release/` `Gul.app` `v0.1.1` (`source.dirty: false`, executable SHA-256 `c32a0c7a23b9386f3629fb960082cdc106345b2da7aaf02dacaef7a54ba3d610`, `package-manifest.json` SHA-256 `4545849511a5d1f39b6e27642d6fb713d8c4d0c78eb341f0c9de1b7a6d9f0092`, `verify-cli-smoke.py --verify-release` PASS). Haeryong `TASK-015-05` (`777ff850`) passed 6/6 against `5624be70`, Sorage `EPIC-027` (`b5da769a`, Handoff `4c6e6b41`) completed with `sorage-epic027` SHA-256 `5fed19c5...`, and Master's 2026-12-26 Owner Disposition adopted `5624be70` (`c32a0c7a...`) as the official `EPIC-015` cutover `E32-T3` release baseline and approved `TASK-015-01..04` entry with the 6 D16/CLI/MCP-retained sub-items remaining outside Gul and `EPIC-012` exit gate `d480e563` covering live LLM manager runs. |
| 2026-12-26 | `E33-T1` completed the Gate K9 Sorage `EPIC-027` contract re-pin (`internal/cockpit/contracts/sorage/openapi-v1.json` `sha256:1ff2e45e...`, `aquarium-operations.json` `sha256:5644910b...`, `71` ops [`39` `remote: true`, `76` static error codes]; `session.exchange`, `handoff.upload`, and `handoff.revise.upload` retired under Sorage ADR-0043 / Item 14 Option A, reconciled in `contracts`, `archtest`, `router`, `frontend/src/tool-registry.tsx`, `host` tests, and `scripts/run-hermetic-go-test.sh`), fixed WebKit `Referrer-Policy: no-referrer` same-origin `Origin` stripping in `frontend/src/platform/library-transport.ts` (`mode: "cors"` on relative same-origin Cockpit & Library POSTs, + `make generate-frontend`), and passed the isolated `INIT-08` Web UI retirement acceptance suite (`TestCockpitE33INIT08Acceptance`, `7/7` subtests `-race` PASS, plus real macOS Wails WKWebView real-React-UI `TestInit08WKWebViewLiveHaeryongEPIC015` PASS) against pinned Gate K9 `sorage-epic027` (`5fed19c5...`) and headless `haeryong-epic015` (`d3fa9887...`, SQLite rev 36) plus pre-upgrade `sorage-epic028` (`285f951c...`), `sorage-v0.1.6` (`31e2a3ec...`), and `k10-haeryong-epic018` (`e4033111...`, rev 31): verified live upgrades surviving into all downstream scenarios, `INIT-06` Sorage checks (live `handoff`/`memo`/`channel` paging, `review_note.remove`, `deletion_reject`, Memo `409`/`reopen`/`dismiss`, `replay-only`, `runtime.reload`, disconnect/reconnect, `Aquarium-Actor: user`/`Aquarium-Actor-Via: gul`, Mac-local `1440x900` & simulated `390x844` remote Chrome, `0` Authorization headers, `state/api-token` `0000`, with mid-stream TCP/UDS drop disclosed covered by `E29-T3`), non-superseded `INIT-02` Library (incl. S10 logout `principal-end` invalidation, S11 AI-disabled `503 FEATURE_NOT_READY` vs non-AI Library [AI-enabled runs covered by Haeryong `EPIC-012` exit gate `d480e563`], S12 D50 Dolgorae-disabled [uninstalled/live-toggle disclosed unexercised in E33], `get-drafts-id-file` attachment download) + Overhaul §3.2 S1 [3 `diagnose` samples]/S2/S4/S5 [S3 completed in `E34-T3`/`E34-T5`] (`<ErrorCard>` 1:1 `http.rejected`, lease recovery & multi-page sync, Desktop Library Published Reader `1440x900` & Remote Published/Draft Readers `390x844` with exact `/__haeryong/loader.js` SHA-256 `d310fd58...`) + 20-op Mac-local `EPIC-012` Wiki Manager (`remote: false` per `E32-FB-001`), packaged `-tags release` `Gul Candidate.app` desktop `WailsLibraryPicker` bootstrap (`true/true/true` desktop vs `403` non-desktop local & `false/false/false` remote/serve) + real macOS Wails WKWebView real Gul React UI full-page `/cockpit/library` load, `NativeImport`/`NativeSave` (injected picker) & Branch B `/r/`·`/rd/` without Companion (`appkit_modal_click: unverified`), removed Sorage TCP+UDS+multipart-revise (`422 CONFIG_INVALID` JSON, 0 HTML) and Haeryong web/pairing/Companion routes absent with `0` Gul calls across audited UDS traffic, §5.4 Overhaul §3.3 render-proxy header-stripping & upstream-`Access-Control-*` hygiene audit (`/r/`, `/rd/`, `loader.js`) & active K10 legacy owner bearer rejection (`401`/`404`), §5.5 stopped daemons/pre-upgrade pins/pre-upgrade binaries (`sorage-v0.1.6` `502` `unavailable`, `sorage-epic028` & `k10-haeryong-epic018` `409` `incompatible`)/busy-429/D50 isolation, symmetric protected-tree audit, pre-teardown socket & real-PID `0/0/0` cleanup, and honest `physical_handset: unverified` disclosure. Promoted bounded redacted evidence: [evidence/aquarium/E33-T1/manifest.json](../../evidence/aquarium/E33-T1/manifest.json). `E33` remains `In Progress` pending Whole-Epic Validation & closeout. See [TESTING.md](../../TESTING.md#e33-t1-init-08-web-ui-retirement-acceptance--sorage-epic-027-re-pin). |
| 2026-12-26 | Whole-Epic Validation and closeout of `E33` (`E33-T1` `ae704801a67a18258a1ddff9e40beb65789ab6ec`, `tree c35d3aee1aefb11f9f53b88a14d0da39a3538146`) passed (`ee-e33` `11/11`, 0 open findings; exact-tree `make test` `486.5s` + `make test-deploy` `183.5s` + `TestCockpitE33INIT08Acceptance` `7/7` `48.2s` + `make test-sot` PASS; clean-tree post-commit `Gul Candidate.app` `source.dirty: false` `sha256:ebf6fbcb...`, `verify-cli-smoke --verify-release` PASS; promoted [evidence/aquarium/E33-T1/manifest.json](../../evidence/aquarium/E33-T1/manifest.json) `sha256:e7fb7d3f...`). Initiative CO approved `E33` closeout (`init-08-co` seq 26) and dispositions `DISP-01..04`, recording non-blocking `E33-FB-001` in [deferred feedback](../deferred-feedback.md). `E33` is now `Completed` under Option B local boundaries (zero push/tag/hosted Release/global install; `INIT-08` remains `Active` pending Initiative CO archival). |
| 2026-12-28 | Registered standalone Gul Epic `E36` (`E36-T1`, [Sorage v0.2.0 Re-Pin](GUL-SORAGE-V020-REPIN.md)) as `Planned` outside Initiatives under D45 (promoting First Impact `UDT-002` after official `sorage v0.2.0` release `070db9e4`) to re-pin `SVC-007` from Gate K9 `EPIC-027` (`1ff2e45e...` / `5644910b...`, `76` error codes) to `sorage v0.2.0` (`ffa79fec...` / `38292a68...`, `71` ops, `39` `remote: true`, `74` error codes retiring `ARTIFACT_TOO_LARGE` and `CHN_TOO_LARGE`) and added the 1-line `TIDE` cross-reference in [Aquarium interface set v1](../aquarium-interfaces/README.md) §6 ahead of official `Gul v0.1.1`. |
| 2026-12-28 | Whole-Epic Validation and closeout of standalone Gul Epic `E36` (`E36-T1` `f9d94cd`, `tree a32502475b82a9a699f7023dae2fb405cc10c5fd`) passed: `make test` (`511.1s`, `0` failures), `make test-deploy` (`192.3s`, `0` failures), `TestCockpitE36SorageV020LiveUDS` (`3.90s`, `0/0/0` scratch cleanup), `TestCockpitE36SorageV020ContractAdmissionAndPreV020FailClosed` (`5/5`), and `make test-sot` all passed; independent Whole-Epic static review approved with `0` findings. Master accepted `E36` as `Completed` ahead of separate `Gul v0.1.1` release prep (§8 `Release scope:` untouched; zero push, tag, or release). |

## 10. Review items for first Tasks

An independent review of the ten registration commits produced findings
R1-01 to R5-26. The ones that showed this plan or the interface
specification to be wrong were fixed at registration (D31). The ones below
are real gaps that a first Task settles. Each row gives the review ID, the
gap, its Gul Task and any related decision or open question. Question numbers refer to the specification's
[open items](../aquarium-interfaces/README.md#12-open-items). A producer Task
named beside a Gul Task owns the producer's half; these are review
ownership, not Initiative gates, which name whole Epics only (D46).

The owning Task resolves each item or records why it stays open. Appendix A of the interface set records the decisions.

### E18

| Review | Item | Owning Task | Master question |
| --- | --- | --- | --- |
| R2-26 | Resolved by D49. E18-T1 owns the shared bridge, E18/E19 requirements and the four Podway transfers. Each E20–E33 Epic’s first Task owns its detailed area requirements and contract changes | E18-T1 | Item 15 resolved |
| R2-09 | Resolved. Gul checks verified ingress, live exposure and handle ownership before serializing snapshots, live events and replay. All browser origins omit Mac-only handles | E18-T8, REQ-COCKPIT-008 | None |
| R1-13, R2-11 | E18-T2 binds desktop registration to verified ingress. The router derives `Aquarium-Origin` from that classification and `Aquarium-Shell-Origin` from the origin verified by `Protect`. It takes the principal and step-up fields from the current session and sends the user actor | E18-T2, E18-T7 | None |
| R1-19 | E18-T3 defines the contract bundle bytes and pins the original manifest bytes separately. Each describe Task supplies its declared contract and manifest | E18-T3, with each tool's describe Task | None |
| R1-32 | E18-T3 enforces a server-side allowlist per read and verifies the initial sensitivity fixtures. Each area adds its own DTOs | E18-T3, then each area's first Task | None |
| R2-12 | E21-T1 closes the Haeryong path with UDS-only transport and socket-generation checks. E18-T4 provided generic dedicated-client credential protection (mode `0600`, `O_NOFOLLOW` and verified binding), and E29-T1 settled the Sorage Gate K6 UDS path (`<SORAGE_HOME>/run/daemon.sock`, `0700`/`0600`, Darwin `LOCAL_PEERCRED`, bearer-free with zero `Authorization` headers or `state/api-token` reads; see E28/E29 table below). | E18-T4, E21-T1, E29-T1 (settled) | None |
| R2-02 | Gul sends one unpaged `GET /v2/sessions`. A response above the 8 MiB `MaxReceiveBytes` limit returns `ErrPayloadTooLarge`. [I1 §3.3](../aquarium-interfaces/README.md#33-lists-bodies-and-concurrency) deprecates the unpaged default. Dolgorae EPIC-037 is optional and unscheduled. Revisit paging when it is scheduled | E18-T4 | None |
| R5-26 | Resolved. Stdout above the byte cap returns `OutputOverflow` before exit-code handling and preserves the previous snapshot and fetch time | E18-T5 | None |
| R1-18 | E18-T6 commits local termination and push deletion, then cancels the session's bindings. The open barrier waits for local open calls and suppresses late handles. After a timeout or restart leaves an open unconfirmed, an early `principal_end` acknowledgement settles confirmed handles. The unconfirmed open remains pending until its recorded tool lease expires. `TestPrincipalEndAcknowledgementKeepsUnconfirmedLeaseAcrossRestart` checks the lease boundary. E20-T2 binds render Open to that barrier and exercises late and lost responses in `TestLibraryHostOpenRacingPrincipalEnd`. | E18-T6 (Gul lifecycle), E20-T2 (render-session open barrier) | None |
| R2-18 | E18-T6 retries transient cleanup failures against the original pinned instance and resumes pending work on restart. It records permanent tool rejections as terminal. If a tool lacks `principal_end`, Gul closes confirmed handles and waits for the lease on an unconfirmed open. The expiry sweeper runs at startup and while idle. `TestPrincipalCleanupClosesHandlesAndSettlesLostResponseByLease` and `TestIdleExpiryResumesInterruptedOpenAfterRestart` exercise the fallback and idle recovery. E20-T2 journals the version/session tuple and exercises bulk cleanup and two-parameter Close in `TestLibraryHostRenderLifecycle`. | E18-T6 (Gul lifecycle), E20-T2 (render-session tuple fallback) | None |
| R1-12 | The router strips reserved headers in both directions and rejects registrations that claim them as protocol headers. Every tool redirect ends at Gul. Downloads carry Gul's attachment and browser security headers | E18-T7 | None |
| R1-34 | E18-T3 retains unknown policy key paths for local diagnosis. E18-T7 reports the registration as `incompatible` and blocks dispatch to the tool | E18-T3, E18-T7 | None |
| R2-06 | D48 checks the current five-minute step-up grant before a protected Dolgorae answer and again before an OCC retry. Non-local requests with missing or expired grants receive `permission_denied`. Verified Mac-local and desktop requests follow the existing policy | E18-T7 | Item 12 resolved |
| R1-36 | Settled in E18-T8 (generic bare marker consumer), Haepari `v0.1.2` TASK-049, and Gul E27-T1 (live qualification in E27-T3): `/v1/changes/wait` uses the `haepari.envelope/v1` envelope (`#/$defs/changes_wait_response`, `{epoch: <32 lowercase hex>, generation: <uint64>}`), unwrapped on Gul's Haepari wait path while keeping `DecodeChangeMarker` strictly bare for non-Haepari callers, with `after`/`timeout`-only queries, 1 s post-fault recovery wait (`E26-FB-001`), and epoch-change resync across outages | E18-T8 (consumer), E27-T1 / Haepari TASK-046, TASK-049 (settled); E27-T3 (live) | None |
| R1-26 | Resolved across Gul, Dolgorae and Haepari. Gul resolved the carrier bounds, ambient diagnostics and prefix export in E18-T9; Dolgorae TASK-138 and TASK-139 settled in Gate K1; and Haepari `v0.1.2` (`EPIC-011`, TASK-046 and TASK-047) settled Haepari's CLI ambient carrier bounds in Gate K5 (see E26/E27 table below) | E18-T9, Dolgorae TASK-138 and TASK-139, Haepari TASK-046 and TASK-047 (settled) | None |
| R2-17 | Resolved. E18-T9 introduced Git and roadmap anchors. E19-T1 sends them at creation and consumes stored `context_refs`. Storage allows 16 refs. Dolgorae exports its two own refs and up to 14 external refs. If 10 or more explicit refs plus the five anchors yield more than 14 unique non-Dolgorae refs, the trailing overflow remains stored and is omitted from export. | E18-T9 (helper), E19-T1 (integration) | None |

#### E18-T5 output limit verification

`TestR526OutputLimitAndGaebokchiExitCodes` covers a complete document at
the limit and overflow with exits 0, 130, and 143. Within the limit, a full
Gaebokchi document with exit 1, 130, or 143 replaces the snapshot. An empty
or partial document with exit 130 or 143 keeps the previous data and fetch
time. `TestGaebokchiTerminationDrainsNativeExitAndPrioritizesOverflow` verifies
that this ordering also applies to output produced by a SIGTERM handler.

#### E18-T3 contract verification

For R1-19, Gul's trusted declaration specifies the format, logical root and
root-relative entrypoint. A single-file contract hashes the entrypoint's
original bytes. A bundle includes the entrypoint and each file transitively
referenced within the root, once per file. A fragment in the same file adds
no file. The contract reader must resolve non-JSON references before
supplying files. Reject missing or remote references, root escapes, duplicate
paths and noncanonical relative POSIX paths.

A bundle starts with five magic bytes `41 51 43 42 01`, then the
entrypoint's path length and UTF-8 path bytes, then the file count. Sort files
by their root-relative path's UTF-8 bytes. For each file, write the path
length, path bytes, body length and original body bytes. Encode every length
and the file count as unsigned 64-bit big-endian integers. A one-file bundle
uses this same frame. Hash the frame with SHA-256 and use `sha256:` followed
by lowercase hexadecimal. The manifest has a separate SHA-256 pin over its
original bytes, including whitespace.

The single-file vector is the two bytes `{}` with no newline. Its digest is
`sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a`.
The bundle vector uses entrypoint `a` with bytes `{"$ref":"b"}` and file
`b` with bytes `{}`, both without a newline. The hexadecimal frame is

```text
4151434201 0000000000000001 61 0000000000000002
0000000000000001 61 000000000000000c
7b2224726566223a2262227d
0000000000000001 62 0000000000000002 7b7d
```

The bundle digest is
`sha256:c66d071d7daa6365409cf185405b8fe39b8abe8e87ce904cd3e470ef543dd01e`.

For R1-32, Gul rejects `remote: false` reads even when a remote DTO exists.
For other reads, it looks up the server-side allowlist by tool, read ID and
schema. It copies only the declared fields, including within nested objects
and arrays, before serializing. A missing DTO denies the read's remote
output. Display text is escaped and rendered as text. Remote errors carry
only `code`, `class` and `retryable`.

The E18-T3 fixtures cover Sanho identity and location fields, the Gaebokchi
account label, Mulgae report content, Podway workspace roots and recovery
arguments, and Haepari event handles. Haepari pages, records and resync
snapshots use the same event allowlist for Mac-local and remote display.
They keep display metadata and discard payloads for unsupported event kinds.

### E22 and E23 (Podway)

| Review | Item | Owning Task | Master question |
| --- | --- | --- | --- |
| R1-21, R5-06, R2-21 | The Podway registration declares the identity argv. The runner selects the exact interim pin or probes the closed PANEL profile with fixed `version --json --read-schemas`. Failed framing, identity parity or required-read checks block dispatch. Sanho and Gaebokchi retain their separate integration owners. | E22-T1, E23-T1, E24-T1, E25-T1 | None |
| R5-07 | The E22-T1 identity probe binds the configured v0.2.19 manifest digest to Gul's twelve exact generation-2 read schemas and argv | E22-T1 | None |
| R1-34 (Rev 1.5.0, D51) | Gul validates target kinds and closed variants, rejects route and read-ID collisions, and requires declared schemas to intersect the registered policy for each required read. Target-less reads and probes use `/` | E22-T1, E23-T1, Podway PANEL-001, Gaori OBSRV-001 | None |
| R5-01 | The interim or published PANEL table supplies the error class and retry decision when the process, body and table exit codes agree. `WORKSPACE_BUSY` permits a retry and stale DAG tokens restart paging once. | E22-T1, E23-T1, Podway PANEL-001 | None |
| R1-32 | The server uses exact-schema projections for eleven remote Podway reads across Invoke and SSE, with the admitted PANEL profile defined by REQ-PODWAY-005. Native item history stays Mac-local and browser output omits mutation guidance. | E22-T1 | None |
| R2-22 | The v2 archive window shows count, truncation and the 256-entry cap. V3 shows the producer total and offers continuation with a scoped Gul cursor, including first-page recovery after errors. | E22-T3, E23-T1 | None |
| DF-057 | Authenticated Mac desktop Settings offers a verified mismatched Podway digest for explicit adoption through the existing revision-checked `SaveTool` request. | E23-T1 | None |

### E28 and E29 (Sorage)

| Review | Item | Owning Task | Master question |
| --- | --- | --- | --- |
| R2-10, R3-03 | Settled in E28-T1 and preserved in E29-T1 (Item 14 Option A): Handoff compose/upload/revise (`handoff.upload`, `handoff.import_path`, `handoff.revise.upload`, `handoff.revise.path`, `handoff.revise.no_change`) stay `local_only`/unbound under Gul's D16 ceiling with zero upstream calls and `archtest` enforcement (`sorage_policy_test.go`); Handoff creation remains CLI/MCP/agent-owned. | E28-T1, E29-T1 (settled); Sorage TASK-177 | Item 14 resolved (2026-12-16): retire compose/upload with CLI/MCP/agent disposition; D16 unchanged |
| R1-14 | Settled in E29-T1: Sorage Gate K6 manifest (`aquarium-operations.json`) declares `key-replay-only` recovery on all 5 Memo mutations; Gul reserves `Idempotency-Mode` in `serviceclient/headers.go` so browsers cannot supply it and emits `Idempotency-Mode: replay-only` exclusively when `Recover == true`, verified against real `sorage-epic026`. | E28-T1, E29-T1 (settled); Sorage TASK-179 | None |
| R1-41 | Settled in E28-T1 and reconciled against Gate K6 in E29-T1 (`contracts/envelope.go` + `router/dispatch.go`): `ProfileSorage` extracts camelCase `data.nextCursor` (string or explicit `null`, stripping unsafe cursors) into `Result.Page.NextCursor` for both Handoff (`data.handoffs`) and Memo (`data.items`) list reads, verified against fixture and real `sorage-epic026`. | E28-T1, E29-T1 (settled); Sorage TASK-179 | None |
| R3-09 | E21-T2 checks console projections and content-free events; E21-T3 projects regular-file rows and derives attachment filenames from validated logical paths (see [E21-T3 checks](../../TESTING.md#e21-t3-library-reader-and-attachments)). E28-T1 closed Sorage projections on every ingress (`sorage_projection.go`, flat `RemoteFields` excluded for `ToolSorage`), and E29-T1 reconciled Gate K6 additions including `runtime.changes` (`{epoch, marker, domains}`) while continuing to strip Project bindings paths/installation IDs, unregistered sender paths/keys, artifact storage keys, Vault/config/backup paths, and native error text. | E28-T1, E29-T1 (settled), E21-T1, E21-T3; Sorage TASK-177, Haeryong TASK-014-01 | None |
| R3-11 | Settled in E28-T1 and upgraded in E29-T1: `diagnostics.get` (`GET /api/v1/diagnostics`) stays `local_only`, unbound in `SoragePolicies`, excluded from `SorageEvents`, and blocked by `archtest` (`sorage_policy_test.go`); Watch polls strictly `runtime.changes` (`GET /api/v1/changes`, zero query params, `Aquarium-Passive-Read: 1`, `data.epoch` resync) and never polls `handoff.content` or diagnostics. | E28-T1, E29-T1 (settled); Sorage TASK-177 | None |
| R2-12 | Settled in E29-T1: Sorage Gate K6 delivers same-UID Unix domain socket transport (`<SORAGE_HOME>/run/daemon.sock`, `0700`/`0600`, `peer_check: "path-permissions"`, Darwin `LOCAL_PEERCRED`, `daemon.json` `installationId == describe.instance_id`, `<= 103B` save/connect validation) with bearer-free `client` context. Gul retires E28's interim loopback token-file machinery (`ConnectSorageV1`, `Config.SorageCredentialPath`, `sorageInodePins`), sends zero `Authorization` headers, never reads `<SORAGE_HOME>/state/api-token`, and fails closed against pre-EPIC-026 `sorage v0.1.6`. | E28-T1 (interim), E29-T1 (settled); Sorage EPIC-026 | None |
| R2-20 | Settled in E28-T3 (`REQ-SORAGE-007`, `architecture.md` §15.2.5): Sorage domain data (Memo lists, Memo details/bodies, Project lists) stays strictly memory-only (zero Gul SQLite, `localStorage`, `sessionStorage`, or `IndexedDB`). Per-tab browser `sessionStorage` (confined exclusively to `frontend/src/memos-storage.ts` under `archtest`) ONLY holds client-side unresolved recovery material (`<= 1` active pending-attempt record bound to Sorage `installationId` + UUID `key`, persisted fail-closed with readback verification after `runtime.identity` and BEFORE first `execute` mutation dispatch, gating Memo writes tab-wide across sub-view switches and reloads with `recover: true` `replay-only` recovery, installation-mismatch guard, redaction-aware receipt check, late-callback fencing, and fresh `memo.get` before re-enabling detail actions; real `sorage v0.1.6` returns `409 MEMO_REPLAY_UNAVAILABLE` for missing/expired replay keys so unknown outcomes stay locked until explicit user abandon, while only definitive first-dispatch refusals or a conditional forward-compat confirmed-miss code settle without execution), `<= 32` metadata-only abandoned notices (omitting full body/payload, NO silent eviction at capacity), and unsaved in-progress create drafts or sparse edit drafts (only modified field(s) + `baseRowVersion`, deleted when clean, explicit reconciliation on version divergence, cleared on confirmed commit). | E28-T3 (settled) | None |

### E20 and E21 (Haeryong)

| Review | Item | Owning Task | Master question |
| --- | --- | --- | --- |
| R2-04 | E32-T1 through E32-T3 own the package refresh, retirement preflight and Gul release containing the Haeryong EPIC-012 surface. E21-T5 supplies INIT-02 integration evidence. | E32-T1..T3 | None |
| R2-05, R3-05 | Haeryong's TASK-015-03 transfers its screen source to a receiving Gul revision. No Gul Task receives it. Recorded in INIT-08 (D45) | E32-T1, before Haeryong EPIC-015 starts | Item 11: a Gul Task after E21, or a deferred obligation |
| R2-07 | The five K2 operations with `cost: "provider"` and `requires: features.ai` are gated by the live Mac-local switch, default false, and Gul’s independent D16 policy. E21-T2 denies all five producer-cost rows in the production console on local and remote ingress with the switch off or on. | Gul E21-T1, Haeryong TASK-014-01 | Item 13 resolved in [INIT-02](../initiatives/README.md#102-init-02-library) |
| R3-15 | Gul removes the old owner-pairing key and uses the K2 socket exclusively. The owner follows Haeryong `cli.md` to authenticate, identifies the old Gul session with `GET /api/v1/sessions`, revokes that ID with `DELETE /api/v1/sessions/{id}` and rechecks the profile session list. | E21-T1 | [Owner procedure](../operations.md#register-the-haeryong-k2-profile) |
| R1-01 | Gul-side closure. Master accepted the shared Tailnet hostname cookie-header risk on 2026-12-03. Gul enforces exact Origin and Fetch Metadata for HTTPS POST. The browser fixture checks renderer credential isolation and records the shared-host Cookie header separately. | E20-T2 (Gul), Haeryong TASK-014-03 (renderer) | Item 10 resolved |
| R1-17 | E21-T3 binds the CSP key to the ingress, shell, version and producer generation. A stale Open reloads before K2 dispatch. E21-T5 observed the exact Tailnet mapping in Chrome and the K2 local origin set in Chrome and WKWebView. See the [live renderer evidence](../../evidence/aquarium/E21-T5/external-handoff/9c3a9ebcf6bd3d1cf182fd03f357f0357e7a7035b9d1308d6d4b28d308c37613/manifest.json). | E20-T2, E21-T3, E21-T5 (Gul), Haeryong TASK-014-03 (renderer) | Physical handset unverified |
| R2-08 | The listener binds its main-frame grant to the original session and workspace. The Console retains `get-versions-id-reading-position` and `put-versions-id-reading-position`. E21-T3 adds typed bootstrap and active-session `ReadPagePosition` and `SavePagePosition`. The native Wails probe covers the grant, reload, raw return and child-frame isolation. | E20-T2, E21-T3 | None |

### E22, E23, E26 and E27 (Gaori, Mulgae)

| Review | Item | Owning Task | Master question |
| --- | --- | --- | --- |
| R1-16 | Gul compares the selected detail digest and the verified excerpt digest with the SHA-256 of the decoded bytes. A missing digest or `excerpt_unverified_legacy` yields a bodyless `legacy_unverified` result. | E22-T5, E23-T2; Gaori OBSRV-001 | None |
| R1-27 | Gul issues an I5 run ref only when the native ID fits the 187-character limit and matches the I5 grammar. Oversize IDs remain usable as operands in the verified checkout, and `E30-T1`'s correlation graph indexes oversize Gaori scoped runs by `RecordID` with `SelfRef == ""` while retaining caller `ContextRefs` (`TestGraphR127OversizeGaoriScopedRun`). | E22-T5, E23-T2, E30-T1 (settled on Gul core); Gaori CTXRF-001 | None |
| R4-19 | Both browser ingresses omit `failure.file`, raw spans, stacks, artifact locators and host paths. Excerpt text is path-redacted and JSON-escaped after digest verification. | E22-T5, E23-T2; Gaori OBSRV-001 | None |
| R2-24, R4-22 | The selected checkout and native run ID bind list and detail. `runs show` sends and verifies the selected `AttemptID` when supplied. Excerpt binds both producer reads with `--attempt-id`. A producer `attempt_mismatch` or Gul evidence conflict yields HTTP 409 and allows an attempt-less detail refresh. | E22-T5, E23-T2, E23-T3; Gaori OBSRV-001 | None |
| R1-39 | Settled in Gaori `OBSRV-001`, Mulgae `EPIC-021` (`TASK-113`), and Gul E27-T2: Gul accepts only a full lowercase 40- or 64-character nonzero producer `git_revision` paired with boolean `git_dirty` for Gaori commit joins. Mulgae `head_oid` pairs with `head_state` (`resolved\|unborn\|not_applicable\|unknown`): `workspace` emits `head_oid: null`, `head_state: "not_applicable"`; `stage` emits admission-time HEAD context (`resolved` or `unborn`) labelled as admission HEAD; `head`/`commit`/`diff` emit target HEAD (`resolved`) labelled as target HEAD. | E22-T5, E23-T2, E26-T2, E26-T4, E27-T2; Gaori OBSRV-001, Mulgae TASK-113 | None |
| R4-02, RA-2 | Settled in Mulgae `EPIC-021`/`EPIC-022` (`TASK-110`, `TASK-117`, `TASK-118`) and Gul E27-T2: `parent_run_id` / `parent_run_ref` stay outside the 16 `context_refs` slots; Mulgae exports `[project_ref, aq:mulgae:run:<run-id>, ...]` within the 16-ref cap (D37) and Haepari carrier bounds; Gul's DTOs keep `parent_run_id`/`parent_run_ref` separate, bound public `context_refs` at 16, and Resources maps `[project_ref, aq:mulgae:run:<run-id>]` directly to Workspace display names with Scenario 6 interim holder join fallback when absent. | E26-T2, E27-T2; Mulgae TASK-110, TASK-117, TASK-118 | None |
| R1-32, R4-03, R4-16, R4-23, RA-1, RA-3 | Settled in Mulgae `EPIC-021`/`EPIC-022` and Gul E27-T2, qualified live in E27-T4 and E27-T5 ([promoted evidence](../../evidence/aquarium/E27-T5/external-handoff/89a160a5a352c8726fd3416dac9b1049808ac0e8640b148d0c0d8eb4059f9ee6/manifest.json)): closed per-read DTOs on every ingress with document-level `reasons[]` (`reasons[].message` local-only, `reasons[].artifact_uri` stripped on both ingresses) and content reads local-only using delivered `total_bytes`, `returned_bytes`, `requirement_id`, `media_type`, `encoding` and `next_offset != null` continuation (R1-32); private refs and paths dropped from scalars and `context_refs` (R4-03); `source.revision` compared for equality only, and status `publication_receipt` exposed strictly when `publication_status == "committed"`, terminal `run_state` and non-diagnostic (R4-16); `--output aquarium-json` on every read with `mulgae-command-result.*` rejected as `incompatible`, nullable `run_state` and status-shaped exit-0 `inspect` admitted, native failure kinds rejected on exit 0 (R4-23); `composite_attempts` (RA-3) and settled `parent_run_id`/`parent_run_ref` rendered in Reviews; `domain.MulgaeHolder` and Scenario 6 interim join retained alongside `EPIC-022` lock attribution; and declared `PATH` required at save and runtime (D52). | E26-T2, E26-T4, E27-T2, E27-T4, E27-T5; Mulgae TASK-110, TASK-112, TASK-113, TASK-114, TASK-115 | None |

### E26 and E27 (Haepari)

| Review | Item | Owning Task | Master question |
| --- | --- | --- | --- |
| R1-30, R4-13 | Resolved in Haepari `v0.1.2` (`EPIC-011`) and Gul E27-T1: Describe and operations require `X-Haepari-Protocol-Min`, `X-Haepari-Protocol-Max` (inclusive integers translated from Gul's half-open `PinProtocolRange`), `X-Haepari-Protocol: managed-execution/v1`, and `Host: localhost`; Describe places `protocol_version: 1` at the root, `content_origins: []`, and `peer_check` (`uid` on darwin, `path-permissions` elsewhere). Documented in Rev 1.5.1 §2.3 Haepari mapping and pinned in Gul E27-T1. | E26-T1, E27-T1; Haepari TASK-046, TASK-050, TASK-052 | None |
| R1-40, R4-12 | Resolved in Haepari `v0.1.2` (`EPIC-011`) and Gul E27-T1 (live real K5-4 SQLite fault qualification in E27-T3 and E27-T5): the 29-entry manifest carries the 6-entry error table (`INVALID_REQUEST`, `PROTOCOL_UNSUPPORTED`, `NOT_FOUND`, `RESULT_UNAVAILABLE`, `RECOVERY_BLOCKED` 409 `operator_repair`, `STORAGE_UNAVAILABLE` 503 `unavailable`; all `retryable: false`; unknown/removed codes fail closed to `operator_repair`). Observer reads map `STORAGE_UNAVAILABLE` with native `retry: "reconcile"` to `unavailable` (`retryable: false`) on Invoke, snapshot reads, `changes.wait`, and NDJSON `error` records; non-reads keep `UNKNOWN_TOOL_ERROR`. | E26-T1, E27-T1, E27-T3, E27-T5; Haepari TASK-046, TASK-050 | None |
| R1-26 (Haepari half), R1-28 (Haepari half), R4-02 (Haepari) | Settled in Haepari `v0.1.2` (`EPIC-011`): ambient `AQUARIUM_CONTEXT` 4,095/4,096/4,097-byte checks (`TASK-047`), JSON body `context_refs` as the stored attribution carrier with `Aquarium-Context` audit-only (`TASK-047`, G-18), and 16-ref limit (`TASK-047`, `TASK-052`). | Haepari TASK-046, TASK-047 (R1-26); TASK-046 (R1-28); TASK-046, TASK-052 (R4-02) | None |
| R4-01, R4-09, R4-14, R1-37 | Settled for Haepari `v0.1.2` (`EPIC-011`) and Gul E27-T1 (live no-storm re-run in E27-T3): Gul gates `attribution=1` (`jobs.list`, `inspect`, `locks.list`) and `active=1` (`jobs.list`, `locks.list`) server-side on `observer-reads/v1` before page-token binding (`G-02`, `G-03`, `G-26`), keeps E26-T3's provisional holder join for unattributed legacy lock rows (`R4-01`), excludes `operator.projection`, `doctor`, `wait`, `lock.wait`, `logs`, and `artifacts` via the request guard and `archtest` (`R4-09`), enforces the full 54-kind event payload allowlist and per-element `aq:haepari:lock-request:*` stripping (`G-19`), preserves enveloped `changes.wait` with uint64 generation and 32-hex epoch (`G-01`, `G-13..G-15`), and maps caller-computed `aq:git:repo:*` refs via `ListWorkspaceRefs` (`R1-37`). | E26-T1, E26-T3, E27-T1, E27-T3 (R4-14 no-storm re-run on the delivered build); Haepari TASK-046, TASK-048 (R4-01); TASK-046, TASK-050 (R4-09, R4-14); TASK-046 (R1-37) | None (Item 1 / Haepari Q7 resolved by D52 in [Initiatives §10.5](../initiatives/README.md#105-init-05-resources-and-reviews)) |

### E24 and E25 (Sanho, Gaebokchi)

| Review | Item | Owning Task | Master question |
| --- | --- | --- | --- |
| R1-23, R5-13 | Resolved in E25-T1 and Sanho EPIC-004: `sanho version --contract --json` explicitly declares boolean `observation_reads_hardened`. Gul enables `Watch` polling and `ToolRow.polling_enabled` strictly when `observation_reads_hardened === true`, keeping `v0.2.10` fallback and non-hardened builds explicit-only (D34). | E25-T1; Sanho TASK-012 | None |
| R5-14 | E24-T1 limits reads to authenticated explicit requests within registered worktrees. Sanho EPIC-004 hardens observation reads under `observation_reads_hardened: true` with `-C <worktree-root>` from neutral `/` and `GIT_OPTIONAL_LOCKS=0`; `v0.2.10` fallback stays explicit-only. | Sanho TASK-012 | None |
| R5-17 | Resolved in E25-T1 and Sanho TASK-015: Gul surfaces all four `siblings_status` wire shapes (`known` + `reason`, including `registry_backup`, `registry_unreadable`, and `registry_lock_timeout`) end-to-end, suppresses the "no siblings reported" empty copy when `known === false`, and backs off background polling on `registry_lock_timeout` and `siblings_status.known === false`. | Sanho TASK-015, E25-T1 | None |
| R2-23, R5-22 | Mac Settings defaults the Gaebokchi runner deadline to 60,000 ms. Usage displays `timeout` and `cancelled` separately and applies the returned snapshot with its fetch time. When neither is returned, the previous snapshot stays visible. | E24-T2, E24-T3 | None |
| R2-25 | E24-T3 gives the worktree-scoped Docs sync and global Usage views independent clients and health checks. [E24-T4](../../TESTING.md#e24-t4-sanho-and-gaebokchi-qualification) exercises removal and disablement of each real tool through the authenticated Host API while the other tool continues working. | E24-T3, E24-T4 | None |

### E19, E30 and E31 (correlation)

| Review | Item | Owning Task | Master question |
| --- | --- | --- | --- |
| R5-11 | Resolved by D56 (Interface Set Rev 1.7.0, §12 item 16 closed; recorded in `ADR-0062` in `E30-T1`). Producer paired `skills/use-*` own tool-level capability-gated `--context-ref` / `context_refs` guidance inside their producer Epics (`skills/use-podway` delivered in `Podway XREFS-005` / `v0.2.20`; `skills/use-mulgae` delivered in `Mulgae EPIC-021`/`022`; `skills/use-haeryong` `v1.4.1` delivered in Gate K10; `skills/use-gaori` in `Gaori CTXRF-002`; `skills/use-sorage` in `Sorage TASK-193`). Workflow-level `$aquarium:*` cross-tool ref propagation is owned by `irootkernel/aquarium` (not yet registered in Aquarium; Master registers it separately outside `INIT-07`), and `Gul E31-T2` Scenario 1 verified the full 8-producer chain live against isolated clean-archive binaries (`TestCockpitE31LiveAcceptance`) | E30-T1 (settled in `ADR-0062`), E31-T2 (verified live) | Item 16 resolved |
| R1-28 | Settled live in `E31-T1` across Gul, Dolgorae, Haeryong K10, Haepari (`v0.1.2` `EPIC-011` TASK-046/047), and Sorage `EPIC-028` (`e7be1108`, Interface Set Rev 1.7.0 §7.4–§7.5, D56). Gul sends explicit refs only in request fields. Dolgorae (`POST /v2/sessions`) and Haeryong K10 (`post-imports`, `post-generations`, `post-scans`, `post-versions-id-questions`, `post-drafts-id-retry`) merge valid `Aquarium-Context` header refs after body refs within the 16-ref pre-dedup cap, while Sorage `EPIC-028` (`SVC-009`, TASK-189/192) persists explicit JSON/multipart request fields only and keeps `Aquarium-Context` audit-only (verified live in `TestCockpitE31SorageEPIC028`). Dolgorae session creation remains the only write to which Gul itself attaches explicit `context_refs`. For `R3-09`, live Sorage `EPIC-028` returns stored grammar-valid refs verbatim on both list and detail DTOs and Gul's `PublicContextRefs` strips handle canaries across local and remote browsers; `E31-T1` re-pinned `openapi-v1.json` under `SVC-007` to `sha256:5db6253e...` (keeping `aquarium-operations.json` unchanged at `sha256:81cd77c5...`) and verified pre-`EPIC-028` `sorage-epic026` fails closed (`409` / `incompatible`). | E19-T1, Dolgorae TASK-137, Haepari TASK-046, Haeryong K10, Sorage EPIC-028, E31-T1 (settled live) | None |
| R1-15 | Resolved in Dolgorae ADR-003 §4. The local provider process receives `AQUARIUM_CONTEXT`. Refs are excluded from prompts, model API requests, model-facing MCP results, identity digests and idempotency keys. E19-T2 retains direct provider environment observation. | E19-T1, Dolgorae TASK-139 | Item 17 resolved |
| R5-05, R5-09, R5-10 | Settled on the producer side in `Podway XREFS` (`ADR-0046`, Completed `cba95690`, shipped in `Podway v0.2.20` `d3237774` at Store generation 18 post-`DIRWS` `83a52a01`): 36th I4 read row `route: "session.context"` (`podway context show [--session <UUID> [--archived]] --json` -> `podway.session-context-result/v1` in `podway.output/v4`) returns stored `session_ref` and `context_refs` without widening `status`, and handle-bearing refs are withheld from all local and remote browsers (`publicContextRefs`, `R2-09`, §11). `E30-T2` adopts the `v0.2.20` tag manifest digest pin (`sha256:313a71b0...`) and verifies Store `<= 16` refusal | Podway XREFS (settled `v0.2.20`), E30-T2 | None |
| R4-21, R1-27, R4-18 | Settled live in `Gaori CTXRF` (`1f81b5d9`, `ADR-0026` citing D56) and `E31-T1` (`TestCockpitE31GaoriCTXRF`): live `gaori-ctxrf` (`45a8ab77...`) stores `context_refs` in `status.json` outside the 10-input `status_hash` calculation and in `.running.json` while keeping `summary.json` free of `context_refs` (identical modulo per-run execution metadata, with `summary_sha256` matching exact raw `summary.json` bytes, `R4-21`), and any `scoped.<run-id>.<command-id>` whose `<native-id>` exceeds §7.1's 187-byte bound omits emitting a self `aq:gaori:run` ref while remaining observable in Checks (`runs list`/`runs show`) with caller-supplied `context_refs` intact and joining Gul's correlation graph cleanly (`R1-27`/`R4-18`) | Gaori CTXRF-001/CTXRF-002, E30-T2 (fixture), E31-T1 (settled live) | None |

Minor findings fixed at registration and not carried here: R1-33, R1-35,
R1-42, R2-19, R2-27, R5-19 and R5-25.
