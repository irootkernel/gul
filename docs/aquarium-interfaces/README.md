# Aquarium interface set v1

| Field | Value |
| --- | --- |
| Name | Aquarium interface set v1 |
| Document revision | 1.7.0 |
| Status | v1 baseline accepted by Master on 2026-11-29. Revision 1.5.0 (decision D51) adds closed I4 `read_schemas[]` fields `target`, `route` and `variants`. Revision 1.5.1 (decision D52) resolves Haepari Q7's two-environment boundary (amending D14, D18 and D45), clarifies the §2.3 Haepari observer-read `action_class: "unavailable"` mapping for R1-40, and records `PATH` in §9 for Mulgae. Revision 1.6.0 (decisions D53–D55, 2026-12-18) establishes Gul Single-UI Ownership and Single External Gateway (standalone Gul Epic `E34`, `E34-T1`..`E34-T5`, outside Initiatives under D45/D53, amending D43/D45/D49 and closing R2-05/R3-05), introduces **I6 v2** under §1.3 (Master decision D54, breaking K2 I6 v1 and gated on K10 cutover in `E34-T4`) for Gul's single-gateway Opaque-Sandbox reverse proxy (`/r/`, `/rd/`, `/__haeryong/loader.js`) with strict `Aquarium-Origin` and response-header hygiene while preserving I1–I5 and I7 at v1 for all other tools, and promotes Haeryong Draft reads, attachment downloads, `/rd/` preview, publish, and dedicated `POST /api/v1/drafts/{id}/reject` into the §10 remote scope. Revision 1.7.0 (decision D56, 2026-12-21; minor bump under §1.3 for additive correlation-cadence and reverse-lookup rules) adds §6.8 Podway `context show` (`route: "session.context"`) on-demand immutable-cache cadence, specifies §7.7 scoped selection-time reverse by-ref resolution and 1-hop graph edges, clarifies §7.4–§7.5 I1 explicit request-field carriers versus body-first header-merging services (`R1-28`), records Gaori's `status.json` (outside `status_hash` inputs) and `.running.json` ref storage (`R4-21`) plus §7.1's 187-byte native-id ref bound (`R1-27`/`R4-18`), clarifies Haeryong, Sorage and Haepari correlation participation in §7.7–§7.8, closes §12 item 16 (`R5-11`), and amends D40 so completed Initiatives archive into `docs/initiatives/README.md` §10 and retire their standalone plan files (`INIT-01`..`INIT-06` retired) |
| Home | Gul repository (`irootkernel/gul`), `docs/aquarium-interfaces/README.md` (decision D6) |
| Scope | Interfaces I1–I7 between Gul and Dolgorae, Sorage, Haeryong, Haepari, Podway, Gaori, Mulgae, Sanho and Gaebokchi |
| Citation | Gul repository (`irootkernel/gul`), `docs/aquarium-interfaces/README.md`, "Aquarium interface set v1", plus the Gul commit the citing tool read |

This is the normative specification of the interfaces that make Gul the
Aquarium cockpit. Gul is the only frontend and the only user login. It routes
user actions to the tool that owns them and aggregates read-only observations.
Each tool keeps its data, rules, jobs and domain authorization. Gul holds no
domain logic and no persistent copy of tool data.

The text starts from §5 of the cockpit direction draft and applies Master's
decisions D1–D39 ([Appendix A](#appendix-a-decision-record)) and the Phase 1
replies of all nine tools ([Appendix B](#appendix-b-changes-from-the-direction-draft)).
D31–D39 and the corrections that Appendix B lists last come from an
independent review of the registration, cited by review ID (R1 to R5). Where
the draft and this document differ, this document wins.

Within Gul, this document is a cross-tool contract hosted here by decision D6.
It creates no Gul Current State. Gul adopts it into its own requirements and
architecture in roadmap Task E18-T1. The order in which Gul and the tools
deliver the work that uses these interfaces is set by the
[cockpit Initiatives](../initiatives/README.md) (D40–D46), not by this
document.

## 1. Conventions

### 1.1 Terms

- **MUST**, **MUST NOT**, **SHOULD** and **MAY** carry their usual
  requirement meanings.
- **Tool**: one of the nine products in scope. **Gul** is the only consumer
  this set defines.
- **Origin**: where a user request reaches Gul from. `local` is Gul.app's own
  shell or a browser on the Mac's loopback interface. `remote` is everything
  else, in practice a Tailnet browser.
- **Remote boundary**: crossed whenever Gul answers a `remote` request. A value
  that "never crosses the remote boundary" may still appear in a Mac-local
  view, rendered as escaped text.
- **Native envelope**: a tool's own released response and error shape.
- **Registered mapping**: the rule, recorded in this set, by which Gul reads a
  native envelope (§2.3).

### 1.2 Interfaces and implementers

| ID | Interface | Implemented by | Consumed by |
| --- | --- | --- | --- |
| I1 | Service profile | Dolgorae, Sorage, Haeryong, Haepari (observer subset) | Gul |
| I2 | Client context | Gul (sender); I1 tools (recorders) | I1 tools |
| I3 | Operation manifest | I1 tools | Gul router |
| I4 | CLI observation profile | Podway, Gaori, Mulgae, Sanho, Gaebokchi | Gul |
| I5 | Correlation context and refs | Dolgorae and skills (propagate); every tool except Sanho and Gaebokchi (record, §7.7) | Gul |
| I6 | Untrusted content delivery (`v1` for K2 / `v2` post-K10 under D54) | Haeryong renderer | Gul shell |
| I7 | Tool registration | Gul (Mac-local configuration) | Gul |

Dolgorae is reached only through its socket; its `--json` CLI is outside this
set. Sanho and Gaebokchi replied after the other seven tools; their rows
follow D27 and D28, and the I4 amendments they asked for are D29.

### 1.3 Versioning

- "v1" is the compatibility identity that tools cite. The document revision
  follows `major.minor.patch`. A clarification raises `patch`. An additive
  rule or field raises `minor`. A change that breaks a conforming v1
  implementation needs "v2" and Master's decision. Where a breaking change is
  confined to one interface with a dedicated producer-consumer pair (I6 under
  Master decision D54), that interface advances its own major version
  (**I6 v2**, gated on the K2→K10 cutover) while I1–I5 and I7 remain `v1` for
  all conforming tools; a K2 I6 v1 build is incompatible with I6 v2 and never
  negotiates silent fallback.
- A tool cites the set name and the Gul commit it read. Gul cites the tool's
  contract by digest, exact identity or version range (§9).
- Readers tolerate additive data fields and non-policy fields at the root of
  Describe and handshake documents. Unrecognized policy keys make the
  tool incompatible (R1-34). Reject them at
  the manifest root, in `api[]`, `events[]`, `read_schemas[]`, `errors[]` and
  `operations[]`, inside `read_schemas[].variants[]`, and inside operation
  `shape`, `preconditions[]` and `confirm` objects. Unknown values of a closed
  vocabulary follow the rule in the section that defines it.

## 2. Envelopes, errors and versions

These rules are shared by I1 and I4.

### 2.1 Declared native envelopes (D7)

A tool keeps its released closed envelope. It MUST declare it: in the describe
document for I1 (§3.2), in the handshake for I4 (§6.4), or through a
registered mapping when its handshake is closed. Gul maps each declared
envelope. No tool is asked to rewrap a released API.

The Aquarium envelope (§2.2) is an optional profile. A tool adopts it only by
its own decision:

- Gaori adopts it for its read-only `--json` outputs (D2).
- Mulgae adds an additive `--output aquarium-json` mode and leaves
  `--output json` unchanged.
- Podway keeps `podway.output/v4` and `podway.error/v2` under a registered
  mapping.
- Sorage, Haeryong, Dolgorae and Haepari keep their native HTTP envelopes.

### 2.2 The Aquarium envelope profile

The top-level `schema` key is a string of the form
`<tool>.<document>/v<major>`. It is shared by I1 and I4.

Service success and error:

```json
{"schema": "<tool>.<document>/v1", "data": {}, "next_cursor": null, "revision": "…", "request_id": "…"}
```

```json
{"schema": "<tool>.error/v1", "error": {"code": "…", "retryable": false, "message_key": "…"}, "request_id": "…"}
```

CLI success and error:

```json
{
  "schema": "gaori.runs-list/v1",
  "tool_version": "v0.1.21",
  "source": {"revision": "…"},
  "data": {},
  "page": {"next_cursor": null}
}
```

```json
{"schema": "gaori.error/v1", "tool_version": "v0.1.21", "error": {"code": "config_not_found", "retryable": false}}
```

Rules for the profile:

- `next_cursor`, `revision` and `page` appear only where they apply.
- `message_key` is optional and additive. When present it is fixed per code
  and never echoes input. `error.details`, when present, carries only typed,
  bounded values, never untrusted strings or paths. Human text and paths go to
  stderr (I4) or the tool's log (I1).
- A document schema identifier that existed before the envelope stays inside
  `data` unchanged, for example Gaori's `gaori-command-stats.v1`. The same
  holds for tool-specific `schema_version` fields.
- The letter case of `code` is the tool's choice and is part of its contract.

### 2.3 Registered mappings

A registered mapping tells Gul where a native envelope keeps the values this
set names. A mapping is added or changed only by a revision of this set. The
tool's published contract stays the authority for every field; a mapping never
adds meaning.

| Tool | Native envelope | Mapping |
| --- | --- | --- |
| Sorage | `sorage.envelope/v1`: `{ok, data, meta: {requestId}}`; errors `{ok: false, error: {code, message, details, recovery}, meta}` | `data` → data; `meta.requestId` → request id; `error.code` → code |
| Haeryong | v1: `{data, request_id}`; lists use `data.items` and a nullable `data.next_cursor`; errors `{error: {code, message, retryable, details}, request_id}` | As named. `revision` and `etag` are per resource. Contract kind `json-schema-2020-12` |
| Dolgorae | `native`: bare resources; errors `{error: {code, message, details}}` | The pinned OpenAPI document is the authority for each response shape. It carries no class, remote marking or error table, so it admits no operation by itself (§5.1, D32) |
| Haepari | `haepari.envelope/v1`: `{schema, operation, ok, data}` or `{…, error: {code, message, retry}}`; `changes.wait` returns the marker inside `data` (`#/$defs/changes_wait_response`, `{epoch: <32 lowercase hex>, generation: <uint64>}`); paging `more` and `next_cursor` inside `data`; streams are `haepari.observer/v1` NDJSON records | `retry: none` → not retryable; `retry_same_key` → retryable with the identical request; `reconcile` → class `reconcile` (§2.4), except that for observer read operations whose manifest error table declares `action_class: "unavailable"` (R1-40, D52), Gul maps native `retry: "reconcile"` to class `unavailable` (`retryable: false`) by action class rather than failing classification. Every request (Describe and operations included) sends `Host: localhost` plus three protocol headers derived from the registered `PinProtocolRange`: `X-Haepari-Protocol-Min` and `X-Haepari-Protocol-Max` (inclusive integers intersected with supported protocol `1`, e.g. `[1,2)` → `1` and `1`) and `X-Haepari-Protocol: managed-execution/v1`. Bootstrap order from registered values alone (no `/v1/hello` required): (1) dial `<realpath(root)>/control.sock` (≤ 103 bytes), (2) verify peer UID on darwin (`path-permissions` elsewhere), (3) `GET /aquarium/v1/describe` and verify `instance_id`, root `protocol_version`, and contract digest, (4) `GET /aquarium/v1/operations` and verify manifest digest, (5) `GET /v1/changes/wait?after=none&timeout=0s`, (6) take snapshot reads, (7) enter the wait loop (`timeout=25s`, or `1s` for the first post-fault recovery wait) |
| Podway | `podway.output/v4`, `podway.error/v2` | `schema` ← `result.schema`; `generated_at` ← same key; `source.revision` ← `<workspace.uuid>:<latest_workspace_sequence>`; `source.sequence` ← `workspace.latest_workspace_sequence`; `data` ← `result`; `page.next_cursor` ← `result.next_page_token`. Errors: `code`, `retryable`, `exit_code` and allowlisted typed detail fields only |
| Mulgae | `mulgae-command-result.v27` (`--output json`), unchanged for its agent consumers | Not consumed by Gul. Gul reads `--output aquarium-json`, which wraps the same result object as `data` with per-document schemas such as `mulgae.runs-list/v1` and `mulgae.run-status/v1`, and `mulgae.error/v1` on stdout for every failure, usage errors included |
| Gaori | Aquarium envelope | None needed |
| Sanho | Bare documents per Sanho's `docs/cli-json.md`, with no `schema` key; errors `{error: {code, message}}` on stdout, with `reason`, `paths` and `recovery_id` for sync-family errors; exits 0, 1 and 2 | A response is an error if and only if it has a top-level `error` object, whatever the exit code. `error.code` → code; `data` ← the whole document. No `source.revision`: Gul derives a marker by hashing `status --json` without `canonical.data_age_seconds`. No paging |
| Gaebokchi | `gaebokchi.usage-snapshot/v1`, declared in the handshake only: `{results: [{target_id, provider, account, status, used_percent, cleanup_failed, period, reset_at}]}`. The document has no `schema` key and no error form | `data` ← the whole document. A parsable document is a success document whatever the exit code: exit 0, exit 1, and the signal exits 130 and 143 when stdout was still writable. Exit 2 leaves stdout empty. No `source.revision`, change marker or paging. `target_id` is invocation-local, not a durable key. `period` and `reset_at` arrive with Gaebokchi's EPIC-016; a row without `period` has an unknown window. Known native exception (D36): for Grok, Gaebokchi reports `status: ok` with `used_percent: 0` when the provider omits the percentage. The document cannot tell that zero from a measured one, so Gul labels a Grok row with `ok` and 0 as "not a measurement" and never shows it as a measured 0% |

The envelope names for Sorage, Haepari, Podway and Mulgae are the tools' own.
Haeryong and Dolgorae declare theirs in their describe documents; until then
Gul's registration pins the contract digest. Dolgorae's describe document and
manifest belong to its optional EPIC-037. Until they exist, Gul's built-in v2
client is the registered adapter (D32).

### 2.4 Error tables (D8)

Error metadata is a static table that the tool publishes per code. It is not
carried in each error body.

```json
{"code": "WORKSPACE_BUSY", "exit_code": 4, "action_class": "retry", "retryable": true}
```

- I1 tools publish the table as `errors[]` in the operation manifest, with
  `http_status`.
- I4 tools publish it as `errors[]` in the handshake, with `exit_code`. A tool
  whose handshake document is closed publishes it in its own contract, and the
  registered mapping pins it to the contract identity.
- `retryable: true` means only this: the identical request is safe to send
  again after backoff and may then succeed with no other change. A conflict
  that must not be resent unchanged is never `retryable`, whatever exit class
  or status it shares with transient codes.
- Where an error body of the Aquarium profile also carries `retryable`, body
  and table MUST agree. On disagreement Gul does not retry.
- A native envelope may carry a bit of the same name with its own meaning.
  The registered mapping then says so, the table alone decides, and Gul
  resends an unchanged request only for class `retry`. Podway is the
  registered case, described with its table below.
- Gul decides from `code` and the table alone. Gul MUST NOT forward `message`,
  `details`, `recovery` or any other native error text across the remote
  boundary. It shows the code and its own Korean text for the class.

This set owns the `action_class` vocabulary. Each tool owns the assignment of
its codes to classes. Gul owns the rendering.

| `action_class` | Meaning | Gul behavior |
| --- | --- | --- |
| `empty` | A typed "nothing here" or "not configured" state | Empty state, not a failure |
| `retry` | Transient; requires `retryable: true` | Retry with backoff |
| `refresh` | The caller's view is stale: revision conflict, stale cursor or page token, rotated epoch | Re-read, then let the user decide; never resend unchanged |
| `reconcile` | The outcome of an earlier request is unknown | Look up the original outcome before anything else |
| `fix_request` | The request is invalid | Report; no retry |
| `denied` | Not permitted for this caller or class | Report; no retry |
| `unavailable` | The tool or a feature is not ready | Area or feature unavailable |
| `target_missing` | The addressed target no longer exists | Drop the target from the inventory |
| `target_incompatible` | One target is unreadable by this tool release | Mark only that target incompatible |
| `incompatible` | The tool or contract does not match the registration | Mark the tool's areas incompatible |
| `operator_repair` | Needs action on the Mac | Show the code; point to the CLI |

A code missing from the table, or an unknown class, is treated as
`operator_repair` with `retryable: false`. Gul shows a native code only when
it matches a table entry exactly. For any other value it shows its own fixed
fallback identifier, and the native value stays on the Mac.

A tool that has no error document keys its table by `exit_code` alone. Gul
first checks stdout for a parsable document (§2.3) and uses the exit-keyed
table only when there is none. Gaebokchi: exit 2, or exit 1 with no parsable
document, is `operator_repair`. Exits 130 and 143 mean the query was
interrupted. A snapshot comes with them only when stdout was still writable;
in it, rows that had already resolved keep their status and only the
unresolved rows are `cancelled`. Without a parsable document the query counts
as cancelled, and Gul keeps the previous snapshot. None is retryable.

The assignment below comes from Podway's Phase 1 reply. Gul uses it under the
exact contract pin (§6.4, D23) until Podway publishes its table, which is then
the authority:

| Codes (exit) | Class |
| --- | --- |
| `WORKSPACE_NOT_INITIALIZED` (5), `SESSION_NOT_FOUND` (1) | `empty` |
| `WORKSPACE_BUSY`, `WORKSPACE_MAINTENANCE` (4) | `retry` |
| `HISTORY_PAGE_TOKEN_STALE` (4) | `refresh`: restart paging from the first page (§6.2) |
| `WORKSPACE_CONTRACT_MISMATCH`, `LEGACY_RUNTIME_STATE_UNSUPPORTED`, `WORKSPACE_SCHEMA_UNSUPPORTED` (5) | `target_incompatible` |
| `NOT_A_GIT_WORKTREE`, `WORKTREE_GONE` (5) | `target_missing` |
| `WORKSPACE_STATE_UNREADABLE` (5) | `operator_repair` |

In this interim assignment only the `retry` row is retryable. Podway's native
`retryable` bit means that a new assessment may succeed, not that the
identical request may be sent again. Fifteen released codes carry it outside
class `retry`, `HISTORY_PAGE_TOKEN_STALE` among them. Gul therefore ignores
the native bit for Podway and follows the table. How Podway's published table
represents those codes is settled in Podway's PANEL-001.

Sanho's assignment for its read set comes from its reply. Gul uses it until
Sanho's handshake publishes the table. All codes exit 1 unless noted:

| Codes | Class |
| --- | --- |
| `not_in_workspace` | `empty` |
| `v1_workspace` | `target_incompatible` |
| `registry_lock_timeout` | `retry` |
| `canonical_unreachable`, `inspection_unavailable` | `unavailable`, not retryable |
| `invalid_arguments`, `unknown_target` | `fix_request` |
| `clone_missing`, `config_corrupt`, `base_corrupt`, `too_large`, `internal` (exit 2) | `operator_repair` |

### 2.5 Version strings

`tool_version` is an opaque string equal to the tool's handshake or describe
version. Tools MAY emit one leading `v` (Gaori and Podway do). A consumer that
compares versions for equality strips at most one leading `v` and otherwise
treats the string as opaque.

A registration that pins a tool by a version range (Sanho, D27) needs an
order, which is this one:

- After one leading `v` is stripped, a release version matches
  `^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$` exactly.
- Release versions compare by major, then minor, then patch, each as an
  integer. `v0.2.9` is below `v0.2.10`, and `v0.10.0` is above it.
- Any other string is outside every range and makes the tool `incompatible`:
  a prerelease or build suffix, a development form such as
  `v0.2.8-dev.<sha>`, or a malformed value.

## 3. I1 — Service profile

For tools with interactive or stateful features.

### 3.1 Transport

- **`uds` (preferred).** HTTP/1.1 over a Unix domain socket at a documented
  path. Only processes of the server's own UID may connect. The server
  enforces this in one of two ways and documents which:
  - `uid`: it reads the peer credential of each connection and requires the
    peer UID to equal its own.
  - `path-permissions`: where the runtime cannot read peer credentials, the
    socket is mode 0600 inside a directory that is mode 0700 and owned by the
    server's UID, checked at startup.
- Gul verifies that the peer UID of the socket equals its own UID before it
  sends a request.
- On a socket transport the `Host` header is the literal `localhost`. A server
  MUST NOT apply a port-bound `Host` allowlist to a socket listener.
- **`loopback-credential` (fallback).** HTTP/1.1 on `127.0.0.1` with a
  tool-issued, revocable client credential that Gul stores mode 0600 on the
  Mac and sends in `Authorization`. It never reaches a browser. A tool uses
  it when a socket listener is not feasible (Sorage, if its probe fails), and
  the credential is then a dedicated client credential, never the tool's CLI
  or administrative token.
- **Retired interim exception (D18, Gul E21-T1).** The K2 profile uses the
  Unix socket. The following rule describes the historical E20 transport.

  **Original D18 rule.** For the first read-only Library slice Gul may
  use a Haeryong owner-pairing bearer, which carries full owner authority.
  Gul uses it only for the registered read-only Library operations on the
  one registered loopback endpoint and routes no write, configuration change
  or other class through it. The cockpit principal on the socket replaces
  it.
- TCP loopback otherwise stays the tool's own business.
- A tool MAY require its own protocol headers on every request (Haepari's
  `X-Haepari-Protocol-*`). It lists them in the describe document. Headers
  needed to reach the describe route itself are recorded in the registered
  mapping.
- Gul never manages another tool's processes (D33). It never spawns,
  signals, kills or supervises a tool's service, and it installs no
  LaunchAgent for one. A stopped service shows as unavailable, and Gul does
  not repair it. The short-lived read commands that Gul's own runner starts
  and stops under I4 (§6.1) are not tool services.
- The one exception is Dolgorae (D32, D50). By default (`dolgorae_enabled: true`,
  `dolgorae_auto_start: true`), Gul keeps its existing integration: it finds
  the `dolgorae` executable and starts `dolgorae serve` when the daemon is
  absent. The Mac desktop shell can disable Dolgorae or disable auto-start
  without restarting Gul. When disabled, Gul performs no discovery, auto-start
  or polling. Gul never terminates `dolgorae serve`.
- Forwarding a request that a running tool carries out through its own API,
  a restart included, is routing and is bound by §5.4. It is not process
  management.

### 3.2 Discovery

```http
GET /aquarium/v1/describe
```

```json
{
  "schema": "aquarium.describe/v1",
  "tool": "sorage",
  "tool_version": "v0.1.7",
  "instance_id": "…",
  "peer_check": "path-permissions",
  "api": [
    {"base": "/api/v1", "contract": "openapi-3.1", "digest": "sha256:…", "envelope": "sorage.envelope/v1"}
  ],
  "manifest": "/aquarium/v1/operations",
  "events": [
    {"mode": "poll", "scope": "tool", "operation": "handoff.list", "marker": "updatedSince"}
  ],
  "required_headers": [],
  "capabilities": ["handoffs", "memos", "channels.read"],
  "content_origins": []
}
```

- `contract` names the kind of machine contract, for example `openapi-3.1` or
  `json-schema-2020-12`. The contract is versioned in the tool's repository,
  and Gul pins it by `digest`.
- `envelope` names the envelope of that API: a native identifier, `native`
  when the pinned contract is the only authority, or `aquarium` for §2.2.
- `instance_id` is optional. A tool that has an installation identity
  publishes it here (Haepari).
- `capabilities` are the tool's feature flags. Manifest entries refer to them
  through `requires` (§5.2).
- `content_origins` is a legacy I6 v1 (`INIT-02` K2) field retained in the
  `aquarium.describe/v1` schema as an empty array (`[]`) for v1 compatibility;
  I6 v2 (§8.3, D54) ignores dynamic renderer origin bindings and routes
  rendering exclusively through Gul's single-gateway reverse proxy.
- The profile is additive and inert. A tool that is never registered in Gul
  behaves exactly as before, and the routes take no decision for the tool.

Examples in this document show shape only. Paths, statuses and values in them
are not statements about any tool's contract.

### 3.3 Lists, bodies and concurrency

- JSON lists use opaque cursors and a bounded default and maximum page size.
  New lists are bounded from the start. An existing API whose current
  consumers rely on an unbounded list may keep that default, documented and
  deprecated, until its consumers page (Dolgorae's session list).
- "Bounded" applies to JSON lists only. Content bodies have no byte, count or
  depth cap set by this profile. Gul proxies uploads, downloads and other
  streams with backpressure and passes through exactly the headers the
  manifest allows (§5.2).
- Mutations state their preconditions and idempotency per operation in the
  manifest (§5.2). Neither is a profile-wide requirement.

### 3.4 Events

`events` lists every stream or change source. Each entry has a `mode`, a
`scope` (`tool` or `resource`) and either a `path` or an `operation` id.

| Mode | Contract |
| --- | --- |
| `sse` | `text/event-stream`, resumable with `Last-Event-ID`, with heartbeats and an explicit resync event that the entry names in `resync_event` |
| `ndjson` | One `application/x-ndjson` response of typed records, including the tool's page, heartbeat, resync, end and error records |
| `poll` | A `read` operation with a change marker, such as an `updatedSince` cursor or a revision. Gul polls it only while a view is visible, with backoff |
| `wait` | A blocking read that returns a change marker and no data: `{epoch, generation}`, addressed with `after` and `timeout` parameters. A changed `epoch` means "re-read everything" |

- A `resource`-scoped entry is a path template, for example one stream per
  Dolgorae session or per Haepari job. A tool need not have a tool-wide feed;
  Gul then discovers resources through a `poll` entry.
- A cursor is valid for one epoch. When a tool rotates its epoch, for example
  after a restore or restart, it signals resync. Gul's fan-in MUST forward a
  resync for that tool to the browser and discard what it cached for it. It
  never papers over the gap.
- Gul holds at most one in-flight `wait` call per tool, declared stream and
  normalized resource.
- A tool that offers `wait` or streams is not polled for the same data.

R1-36. Gul captures the baseline marker before reading the authoritative
snapshot, then starts `wait(after=baseline, timeout=T)`. The registration
specifies a marker read or a probe with `after=none` and zero or the native
minimum timeout. A marker is a JSON object with exactly one nonempty string
`epoch` and one uint64 `generation`. A normal wait uses `0 < T <=` the
registered cap, and a timeout returns the unchanged pair. An epoch change
in the wait or snapshot re-read triggers that tool's resync and a fresh
baseline. Gul marks malformed pairs and same-epoch regressions incompatible.

### 3.5 Content

- Downloads carry `Content-Disposition: attachment` and
  `X-Content-Type-Options: nosniff`. Gul proxies them on its own origin and
  sets both headers itself when the tool does not.
- Gul never renders tool-supplied HTML on its own origin. Sorage's non-text
  Artifacts are attachments only. Rendered content is I6.

## 4. I2 — Client context

Gul sends client-context headers on every I1 call. The full set is:

```http
Aquarium-Client: gul/0.2.0
Aquarium-Actor: user
Aquarium-Actor-Via: gul
Aquarium-Principal-Ref: gul-session:7f3c0d1e9a2b4c5d
Aquarium-Request-Id: 2b9e6f0c-5a41-4d7e-9c3a-0f1e2d3c4b5a
Aquarium-Origin: remote
Aquarium-Shell-Origin: https://gul.example.ts.net
Aquarium-Auth-Strength: step-up
Aquarium-Step-Up-At: 2026-11-28T09:12:03Z
Aquarium-Passive-Read: 1
Aquarium-Context: aq:dolgorae:session:sess-0193…, aq:podway:session:9f1c…
Idempotency-Key: 0c51b7e2-8d4f-4a6b-b1c9-7e2f3a4d5c6b
```

### 4.1 Advisory status (D9)

- Each value is an assertion from a trusted same-UID peer. The headers feed
  audit. They are not a security boundary against local processes.
- Tools record them. Absent headers mean a local host such as a CLI or MCP
  bridge, and such requests keep working unchanged.
- Gul alone enforces origin and step-up rules. A tool is not required to
  refuse by `Aquarium-Origin` or `Aquarium-Auth-Strength`, and tool-side
  enforcement is optional per tool. Under D54, Haeryong MAY reject repeated or
  malformed `Aquarium-Origin` headers on non-discovery cockpit routes with
  `400 INVALID_REQUEST` and generically deny every `op.Remote == false`
  operation when `Aquarium-Origin: remote` is present with `403 FORBIDDEN`.
- A tool MAY refuse a request whose headers are malformed or contradict the
  operation, with its own invalid-request error.
- Gul MUST strip any client-supplied `Aquarium-*` headers on inbound external
  requests across both UDS API routes and I6 reverse-proxy routes, and MUST
  emit `Aquarium-Origin` (`local` or `remote`) at most once (exactly once for
  forwarded user requests). Gul daemon-internal maintenance calls such as
  `POST /api/v1/render-delivery/principal-end` MUST be sent without
  `Aquarium-Origin: remote` (D54).
- Gul never exposes these headers to a browser.

### 4.2 Headers and bounds

Every header appears at most once and contains visible ASCII only.

| Header | Value and bound |
| --- | --- |
| `Aquarium-Client` | `<name>/<version>`: `^[a-z][a-z0-9-]{0,31}/[A-Za-z0-9][A-Za-z0-9.+-]{0,63}$`. Opaque to tools |
| `Aquarium-Actor` | `user`. It never replaces a tool's own actor parameter, such as Sorage's `as=` or `asUser=true`; a tool refuses a mismatch |
| `Aquarium-Actor-Via` | `^[a-z][a-z0-9-]{0,31}$`; `gul` |
| `Aquarium-Principal-Ref` | `^[a-z][a-z0-9-]{0,31}:[A-Za-z0-9_-]{16,128}$`. Opaque, audit only, never a credential. Stable for one Gul login session on one device |
| `Aquarium-Request-Id` | `^[A-Za-z0-9_-]{16,64}$`. Logged beside the tool's own request id, never substituted for it |
| `Aquarium-Origin` | `remote` or `local` (§1.1) |
| `Aquarium-Shell-Origin` | The exact browser-visible origin of Gul's shell for this request: `^https?://[A-Za-z0-9.-]{1,253}(:[0-9]{1,5})?$`, no path. A tool accepts only values on its own registered list (§8.4) |
| `Aquarium-Auth-Strength` | `session` or `step-up` |
| `Aquarium-Step-Up-At` | UTC timestamp `YYYY-MM-DDTHH:MM:SSZ`; sent only with `step-up` |
| `Aquarium-Passive-Read` | Exactly `1`. Valid on `GET` and `HEAD` only, and only for class `read`. A tool MAY refuse any other use, and Sorage refuses it on `read_with_effect` |
| `Aquarium-Context` | At most 16 I5 refs, comma-separated with optional single spaces, at most 4,096 bytes. Same grammar as §7.1 |
| `Idempotency-Key` | Sent only where the manifest declares a keyed mode (§5.3). Gul sends a lowercase canonical UUID |

### 4.3 Principal-ended rule

A Gul principal ends on logout, revocation or expiry of that device's Gul
session. A tool cannot see this, because one Gul client serves every device.

- A manifest marks an operation that opens a principal-bound resource with
  `principal_bound: true`. Haeryong render sessions are the first case.
- When a principal ends, Gul MUST end every principal-bound resource that the
  principal opened: it calls the operation that the manifest marks with
  `principal_end: true`, passing the principal ref, or, when the manifest has
  none, it closes each resource it opened.
- Gul completes this before it discards the principal's session record, and
  retries a failed call.
- A principal-bound resource MUST also expire on the tool's side through a
  renewable lease, so that a lost end signal, including a Gul crash, ends it
  without a call.

## 5. I3 — Operation manifest

### 5.1 Document

```http
GET /aquarium/v1/operations
```

```json
{
  "schema": "aquarium.operation-manifest/v1",
  "tool": "sorage",
  "api": "/api/v1",
  "operations": [
    {"id": "handoff.list", "method": "GET", "path": "/handoffs",
     "class": "read", "remote": true, "actor": "either"},
    {"id": "handoff.content", "method": "GET", "path": "/handoffs/{id}/artifact/content",
     "class": "read_with_effect", "effects": ["first-fetch", "read-receipt"], "remote": true,
     "actor": "either", "idempotency": "none", "response": "stream",
     "request_headers": ["Range", "If-Range"], "response_headers": ["ETag", "Content-Range"]},
    {"id": "handoff.accept", "method": "POST", "path": "/handoffs/{id}/accept",
     "class": "action", "remote": true, "actor": "either", "idempotency": "none",
     "preconditions": [{"in": "body", "name": "expectedRowVersion"}]},
    {"id": "handoff.revise.upload", "operation": "handoff.revise",
     "method": "POST", "path": "/handoffs/{id}/revise",
     "shape": {"content_type": "multipart/form-data", "variant": "ReviseUpload"},
     "class": "action", "remote": false, "idempotency": "key-required", "body": "stream"},
    {"id": "handoff.revise.path", "operation": "handoff.revise",
     "method": "POST", "path": "/handoffs/{id}/revise",
     "shape": {"content_type": "application/json", "variant": "ReviseByPath"},
     "class": "local_only", "remote": false},
    {"id": "backup.restore", "class": "local_only", "remote": false}
  ],
  "errors": [
    {"code": "ROW_VERSION_CONFLICT", "http_status": 409, "action_class": "refresh", "retryable": false}
  ]
}
```

- `id` is unique within the manifest. Where the contract is OpenAPI, an
  entry that is alone on its method and path uses the `operationId` as its
  `id`. Entries that share a method and path each have their own `id` and
  name the one shared `operationId` in `operation` (§5.2 `shape`).
- A tool MAY generate the manifest from `x-aquarium-<field>` extensions in its
  pinned contract so that the two documents cannot drift. Gul reads the
  manifest route either way.
- Gul routes an operation only when all of these hold: it is in the manifest;
  it belongs to a class Gul routes; and, for a remote origin, the manifest
  marks it `remote: true`, the first-release remote scope admits it (§10),
  and the tool's remote-exposure toggle is on (§9). A manifest narrows the
  approved remote scope and never widens it. Gul never passes an arbitrary
  path through.
- Dolgorae is the one recorded exception (D32). Until Dolgorae serves a
  manifest, Gul reaches it through its built-in v2 client and routes exactly
  the operations that client has today, under Gul's existing policy. Gul
  infers no operation, class or remote eligibility from Dolgorae's OpenAPI
  document.

### 5.2 Entry fields

| Field | Values | Rule |
| --- | --- | --- |
| `class` | See §5.4 | Required. Never inferred from the HTTP method: a `GET` can claim a grant, block, or run a probe |
| `remote` | boolean | Required. `false` keeps the operation on the Mac |
| `actor` | `user`, `project`, `either` | Who may be named as the actor. Gul acts as `user` only and does not route `project`-only operations |
| `shape` | `{content_type, variant}` | Distinguishes request shapes that share a method and path. If one entry for a method and path has a `shape`, all of them do, and each carries `operation`. `variant` names one request schema of that operation in the pinned contract. It is required when two entries share a `content_type`, and those schemas MUST tell the shapes apart without any other input. Gul builds exactly the named schema of a routed entry, and only that. Gul treats a manifest with overlapping or ambiguous shapes as `incompatible`, and a tool refuses a body that matches none of its declared shapes or more than one |
| `operation` | `operationId` | The contract operation that entries sharing a method and path belong to (§5.1) |
| `effects` | `first-fetch`, `read-receipt`, `active-probe`, `network`, `provider-network` | Required for `read_with_effect`. `network` opens a network connection; `provider-network` also uses the user's provider credentials. The list is closed; a new value needs a revision of this set |
| `blocking` | boolean | The call waits or follows. Gul never polls or prefetches it; only the event fan-in holds it (§3.4) |
| `requires` | capability flag | Gul hides the operation and its area when the flag is absent from `capabilities`, for example `features.ai` |
| `cost` | `provider` | The operation dispatches a model provider or spends a subscription. Gul never invokes it automatically |
| `idempotency` | See §5.3 | Required for `read_with_effect`, `action`, `destructive` and `admin_config` |
| `outcome_lookup` | operation id | The read that returns the outcome of an original key |
| `preconditions` | `[{in, name}]` | Exact wire names, for example `expectedRevision`, `expectedRowVersion`, `If-Match`. `in` is `body`, `header` or `query` |
| `confirm` | `{plan, impact_field}` | Two-step flow (§5.5) |
| `body`, `response` | `json`, `stream`, `none` | `stream` bodies are proxied with backpressure and no size cap |
| `request_headers`, `response_headers` | header names | The only tool headers the proxy passes in each direction, for example `Range`, `If-Range`, `ETag`, `Haeryong-Upload-*`, `Haeryong-Context-Binding` |
| `principal_bound`, `principal_end` | boolean | §4.3 |

### 5.3 Idempotency modes

| Mode | Meaning | After a lost response |
| --- | --- | --- |
| `none` | No key. Guarded by preconditions only | Re-read state. Never resend |
| `natural` | The request identity is natural to the operation | The identical request may be resent |
| `key-optional` | An `Idempotency-Key` is honoured when sent | Gul always sends one; resend with the same key |
| `key-required` | Refused without a key | Resend with the same key |
| `key-replay-only` | Keyed, with a replay-only recovery mode that returns the original outcome and never executes again | Recover only through that mode, then follow `outcome_lookup` if declared |

A tool honours `Idempotency-Key` only where its manifest says so. Its key
format is its own; a lowercase canonical UUID satisfies every tool in v1.

### 5.4 Classes

| Class | Gul behavior |
| --- | --- |
| `read` | May poll; sends `Aquarium-Passive-Read` on background reads |
| `read_with_effect` | Only on an explicit user action. Never prefetched, polled or sent with `Aquarium-Passive-Read` |
| `action` | Explicit user action, with the declared idempotency and preconditions |
| `destructive` | Step-up in Gul and a confirmation sheet |
| `admin_config` | Step-up in Gul; Mac-local origin unless the tool marks it `remote` and §10 admits that |
| `local_only` | Never routed. Gul may show the CLI instruction |

The class is a floor. A rule that depends on resource state, such as an
interaction that Dolgorae marks `protected`, cannot be expressed by a static
class. Gul keeps such rules in its own router policy, keyed by operation id.
They may tighten a class and never loosen it.

An `admin_config` operation may ask the tool to reload, restart or
reconfigure itself, as Sorage's runtime reload and restart and a Haeryong
configuration commit do. Gul forwards such a request only from the Mac-local
origin, after step-up and the user's confirmation, and the tool carries it
out through its own API (D33). Gul never performs the action itself and never
sends such a request on its own initiative, for example to bring back a
service that is unavailable.

### 5.5 Two-step plan and commit

Lifecycle and configuration changes in some tools are "create a plan, then
commit it with confirmation". The commit entry carries
`"confirm": {"plan": "<operation id>", "impact_field": "impact"}`. Gul's
confirmation sheet shows the impact that the tool's plan returned, not text of
Gul's own, and commits only the plan the user saw.

## 6. I4 — CLI observation profile

For snapshot readers without a service. Cross-reference: future cross-tool CLI
observation and `--contract` discovery standardization is tracked in `TIDE`
(`irootkernel/tide`, `candidates/first-impact/tide-agent-cli-protocol-concept.md`);
this v1 interface set retains exact I4 manifest pinning below until Gul's
post-`v0.1.1` `TIDE-1` migration.

### 6.1 Invocation

- `<tool> <read-command>` with `--json`, `--output json`, or a declared
  profile selector such as `--output aquarium-json`.
- The target is named in one of two registered modes (§9):
  - an explicit flag: `--repo`, `--worktree`, `-C` or `--project-root`. Read
    commands then do not depend on the working directory;
  - the working directory, for a native tool that has no target flag. The
    directory is the exact worktree root, never a subdirectory (Sanho, until
    its `-C` ships).

  A tool need not echo the target.
- Handshake and other target-less commands take no target. Podway rejects a
  target flag on `version`.
- A tool whose installation selector is an environment variable declares it in
  its registration; Gul's runner sets exactly that variable.
- Gul runs commands without a shell, with a fixed argument vector, a timeout,
  and concurrency and output caps.
- The environment is scrubbed, then given exactly what the tool's
  registration declares (§9). A tool that launches other programs declares
  what they need, for example `HOME`, `PATH`, `TMPDIR` and the proxy
  variables. Gul adds no variable a tool did not declare.
- Gul stops a timed-out command with SIGTERM and waits at least 3 seconds
  before SIGKILL, so that a tool can reap its children and print what it has.
- Gul keeps at most one in-flight invocation per tool for a
  `read_with_effect` read.

### 6.2 Streams and envelope

- stdout carries exactly one JSON document. stderr is for humans and
  diagnostics and is never forwarded across the remote boundary.
- Exit code 0 means success. In the Aquarium profile a non-zero exit comes
  with an error envelope on stdout, and the tool documents its exit-code
  mapping.
- A native-envelope tool follows its registered mapping. The mapping may
  accept a valid success document with a non-zero exit (Gaebokchi's exit 1
  with a full snapshot), or decide by the document instead of the exit code
  (Sanho's top-level `error` rule; `sanho preview` exits 0 when blocked).
- Envelope fields of the Aquarium profile (§2.2):
  - `schema` and `tool_version` are required on success and error documents
    alike.
  - `source.revision` is required on a success document. It is a cheap
    deterministic digest or a native immutable identity, such as a Mulgae
    `publication_receipt`. An error document has no `source` (§2.2): a tool
    can fail, on a usage error for example, before it reads any source.
  - `source.sequence` is optional. A tool without a native counter omits it
    and never reports `0`.
  - `generated_at`, `source.observed_at` and `source.stale` are optional. A
    deterministic snapshot reader omits the wall-clock fields.
  - `page` is present only on list commands.
- Paging is either `page.next_cursor` or in-document fields
  (`next_page_token`, `total`, `truncated`). A stale page token restarts
  paging from the first page.
- A paged value may be a string that the consumer joins across pages and
  verifies before parsing, as Podway's `history dag` requires.

### 6.3 Guarantees

- A read command changes no user-visible or authoritative state. A tool
  declares any cache or lock effect of a read in `local_effects` (§6.4).
- Sanho before its TASK-015 is a recorded exception (D34). `status`, `state`
  and any other read that opens Sanho's registry can create the Sanho home,
  change its mode, and restore a corrupt registry primary from the backup.
  None of these is a `cache` or `lock` effect. Gul therefore runs those reads
  only on an explicit user request and never in the background (§6.8).
- A read of class `read` makes no network call. A flag that causes one is
  declared in `network_flags`. A read that always uses the network or the
  user's credentials is class `read_with_effect`.
- In the Aquarium profile, output is bounded: list commands have a bounded
  default and maximum page size and a deterministic keyset cursor.
- A native tool's registered mapping or read set states where it differs.
  Sanho and Gaebokchi each return one unpaged document (§2.3), and Gul caps
  Sanho's `log` at 50 entries by argv. Before `PANEL`, Podway's `archive list`
  returns a truncated window of the latest 256 entries with no continuation.
  Gul shows a capped or truncated window as such and never as the complete
  history.
- Unknown values are `null` or `known: false`, never `0`. A native tool that
  reports a number beside a separate validity flag documents the flag, and
  Gul shows the number only when the flag says it is known (Sanho's
  `fetched_ever`, `empty` and `relation.known`). The one registered exception
  is Gaebokchi's Grok row (§2.3, D36).
- Where a tool has a cheap change marker, it lets Gul skip work:
  `source.revision`, `source.sequence`, or a native pair such as Podway's
  `(workspace.uuid, latest_workspace_sequence)`. Gaebokchi has none.
- Concurrent invocation is safe. Writers publish files atomically.
- Typed empty states, such as Gaori's `config_not_found`, are class `empty`.

### 6.4 Handshake

The handshake document carries `read_schemas` and `errors` (§2.4). By default
it is `<tool> version --json`, which keeps its existing keys. A tool whose
version document is closed publishes the handshake under another argv, which
the I7 registration names (Sanho: `sanho version --contract --json`).

```json
{"name": "gaori", "version": "v0.2.0",
 "read_schemas": [
   {"command": "runs list", "schema": "gaori.runs-list/v1", "remote": true, "local_flags": ["--config"]},
   {"command": "parsers detect", "schema": "gaori.parser-detect/v1", "remote": false}
 ],
 "errors": [
   {"code": "config_not_found", "exit_code": 2, "action_class": "empty", "retryable": false}
 ]}
```

- Each `read_schemas[]` entry declares **exactly one** of `schema` (one
  schema string), `schemas` (an array of schema strings) or `variants` (a
  non-empty closed array of `{"schema": "<id>", "selector_value": <string |
  integer | null>}` objects; empty `variants: []` makes the tool
  `incompatible`). `command` is the empty string for a tool whose read is its
  root command.
- `selector` (for example Podway's `"contract_generation"`) MAY appear
  alongside `variants` or `schemas`, and MUST NOT be paired with single
  `schema`. When `selector` is paired with `schemas` (without `variants`,
  preserved for Rev 1.0–1.4 compatibility), `selector` is informational with
  no per-value binding and decode-time admission applies the intersection of
  the entry's declared `schemas` and the consumer's registered schemas for
  that read ID. When `variants` is present,
  `selector` MUST be a non-empty string, each variant object MUST contain
  only `schema` and `selector_value` (R1-34), `selector_value` MUST be a
  string, integer or `null` (rejecting booleans, non-integer floats, arrays
  and objects; string and integer values are compared by canonical decimal
  representation), and `(schema, normalized selector_value)` pairs MUST be
  unique within the entry. The CLI flag form for `selector` is declared in
  §9 (for Podway, global `--contract-generation <n>` before the subcommand).
  When a consumer requires a specific selector value, at least one variant
  MUST match that normalized value or `null` (shared across selector values)
  at registration time, or the tool is `incompatible`; at decode time the
  consumer admits only the intersection of the matching handshake schemas and
  its own registered schemas for that read ID. Invoking a selector-bound
  command without the selector uses the producer's documented default
  (Podway defaults to deprecated generation `1`, so Gul passes
  `--contract-generation 2` across all Podway reads):

  ```json
  {"command": "observe", "route": "session.observe", "target": "worktree",
   "remote": true, "local_effects": ["lock"], "selector": "contract_generation",
   "variants": [
     {"schema": "podway.observation-result/v7", "selector_value": 1},
     {"schema": "podway.observation-result/v8", "selector_value": 2}
   ]}
  ```

- An entry MAY declare `target` from the closed vocabulary `"none"`,
  `"worktree"`, `"repo"` or `"project"`. When omitted (including in
  pre-Rev-1.5.0 handshakes), the entry inherits the tool's registered target
  kind and target mode (§9), and Gul retains registered per-tool fallback
  defaults for pre-Rev-1.5.0 target-less commands (such as Sanho `state
  --all` and `version`) until those tools adopt Rev 1.5.0. `"none"` marks a
  target-less command (for example Sanho `state --all` or `version`, or any
  read a tool's `read_schemas` declares target-less): the runner MUST NOT
  pass a target flag and MUST invoke the command with a fixed neutral
  non-repository working directory so tools that default to `cwd` cannot
  silently bind a checkout. Any non-`"none"` value MUST match the tool's
  registered target kind in §9 (`worktree` for Podway and Sanho, `repo` for
  Gaori — scoped per linked worktree by Gul — `project` for Mulgae;
  Gaebokchi has target kind `none`, so only `"none"` or omission is valid);
  a mismatch or unknown value makes the tool `incompatible`.
- An entry MAY declare `route`, a canonical catalog identifier matching
  `^[a-z][a-z0-9._-]{0,127}$` (such as Podway's dotted route name). Because
  one catalog route can expose distinct flag-selected command families (such
  as Podway `session.status` with `status` versus `status --compact`, or
  `session.archive_list` with unpaged versus paged flags), uniqueness within
  `read_schemas[]` applies to the `(route, command)` pair (and to `command`
  alone when `route` is omitted). When a consumer binds a read ID to an
  entry, it admits only the intersection of the entry's declared schemas and
  its own registered schemas for that read ID. `route` supports catalog
  parity, read-ID mapping and audit without widening routing policy.
- `target`, `route` and `variants` are additive under §1.3 (decision D51);
  v1 tools that omit them remain conforming.
- An entry MAY carry `class`, with the I3 meaning (§5.4). The default is
  `read`. A `read_with_effect` entry lists its `effects` (§5.2), and Gul runs
  it only on an explicit user action, never polled or prefetched:

  ```json
  {"command": "", "schema": "gaebokchi.usage-snapshot/v1", "remote": true,
   "class": "read_with_effect", "effects": ["provider-network"]}
  ```

- `network_flags` names the flags that make a `read` invocation use the
  network, for example `["--refresh"]`. An invocation that carries one is
  treated as `read_with_effect` with effect `network`.
- `local_effects` declares what a `read` may touch outside user-visible and
  authoritative state: `cache` (a tool-private cache or derived store) and
  `lock` (a bounded tool-private lock). The list is closed.
- `read_schemas` lists exactly the commands that emit a declared envelope in
  that binary. A new command may be born enveloped and listed before any
  cutover of older commands.
- A consumer validates that every required read for its registered area is
  present in `read_schemas` (or its recognized interim read set); a
  handshake omitting required reads (including `read_schemas: []` or an
  intermediate pre-cutover release missing required enveloped reads) makes
  the tool `incompatible` rather than silently skipping reads.
- A tool whose `version --json` output is a closed family adds these keys by
  its own versioning rule.
- `capabilities --json` is optional.
- Until a tool's handshake ships, a registered identity and read set stand in
  for it. When a tool's handshake ships, it becomes the primary registration
  path; where a recognized legacy identity keeps an exact-pin fallback (such
  as pre-`PANEL` Podway `v0.2.19`), Gul probes `--identity` first, uses the
  interim read set only on an exact recognized legacy digest match, and
  otherwise runs the handshake argv and verifies digest parity across
  identity, handshake and pin.

| Tool | Identity until the handshake | Registered read set |
| --- | --- | --- |
| Podway (D23) | The exact `contract_manifest_digest` that `podway version --json --identity` reports. Any other digest makes Podway `incompatible` | Each with `--json --contract-generation 2 --worktree <absolute path>`: `status --compact`; `observe`; `history dag`, `history attempts`, `history blockers`, `history goal-revisions`; `group list`, `group show`, `group prior-work`; `archive list`, `archive show`. `history item` is in the set as `remote: false` only: it returns full recorded item values and locations, so Gul runs it only for a Mac-local view and its output never crosses the remote boundary |
| Sanho (D27) | Version `>= v0.2.10` from `sanho version --json`, with no upper bound, compared by the order in §2.5 | With the worktree root as working directory: `status --json`; `log --json --max-count <n>` with `n` at most 50; `preview --json`; `sync --inspect --json`. Target-less: `version --json`, and `state --all --json` as a Mac-side inventory only (`remote: false`). Never `--refresh`, `--workspace`, `doctor`, `show`, `check`, `diff` or a mutating command. Until Sanho's TASK-015 ships, `status`, `state` and any other read that opens the registry run only on an explicit user request (D34) |
| Gaebokchi (D28) | Exact version from `gaebokchi version --json` | `gaebokchi --json`, class `read_with_effect` with effect `provider-network`; `version --json` as the only health probe |

### 6.5 Remote eligibility

- `remote: true` covers the command with its target flag and non-path
  selectors only. A flag that takes a filesystem path other than the target,
  or that reads a raw log, makes the invocation local-only even on a
  `remote: true` command. `local_flags` MAY name such flags.
- Commands that take another filesystem path, or that read raw logs, are
  `remote: false`.
- Gul's runner invokes only `remote: true` commands, or a registered read set
  (§6.4), through a fixed argv allowlist. It never passes an artifact path
  and never opens a raw log. The only filesystem path it passes is the
  registered target.
- A `remote: false` read is run only for a Mac-side purpose: a Mac-local
  view (§11), or an inventory that the registered read set names. Its output
  never crosses the remote boundary.
- Each field's sensitivity is documented by the tool (§11). Best-effort
  redacted text is labelled as such.

### 6.6 Compatibility and incompatibility

- Gul accepts the schemas within the identity registered for the tool (§9):
  an exact identity or a range, which may be an open-ended lower bound. A schema name or major version outside it makes the tool's
  areas `incompatible`, never a partial render.
- Incompatibility can be per target. One Podway worktree's Store can be
  unreadable by the installed release while another is fine. Codes of class
  `target_incompatible` mark only that target.
- A row that comes from a live or diagnostic source MUST carry a declared
  non-authoritative marker, such as Gaori's opt-in `liveness` or Mulgae's
  `diagnostic_only`. Gul labels such rows as non-authoritative and never
  treats their fields as authoritative. How a tool's own status field behaves
  is its native rule: Gaori keeps `status` terminal or `null`, while a Mulgae
  diagnostic row may carry `run_state: pending` or `running`.
- Gul judges the staleness of such a row by the tool's declared rule, not by
  one common clock. A Mulgae diagnostic row is judged by its own last-update
  timestamp. Gaori's `liveness` is a lock probe made at read time, with no
  heartbeat (D1). Gul shows the classification Gaori returned with the time
  Gul observed it, and never infers staleness or abandonment from the run's
  start time. Neither rule is a basis for inferring a terminal status.
- Row outcomes inside a success document are data, not errors. A row whose
  status Gul does not know renders as a failure row without a number, and no
  row status is retried automatically (Gaebokchi's closed `status` set).
- A count of rows a list could not read, such as Mulgae's `omitted_count`, is
  shown, never hidden.

### 6.7 Cutover rule (D3, D7)

- D3 applies only to a tool that migrates existing `--json` output onto the
  Aquarium envelope. It first ships `read_schemas` without changing existing
  keys. Named consumers update next. The cutover then lands in one release.
- A producer emits one format per release. Named consumers dual-read between
  their update and the cutover release. They branch on the value of the
  top-level `schema` key, not on its presence: Gaori's released flat
  `runs stats` and `runs estimate` documents already carry one
  (`gaori-command-stats.v1`, `gaori-command-estimate.v1`). A value that the
  handshake's `read_schemas` lists for that command, of the form
  `<tool>.<document>/v<major>`, is the enveloped form. An absent key or a
  pre-envelope identifier is the released flat form. A value of the
  enveloped form outside the accepted range is `incompatible` (§6.6).
- Installed skill copies deploy separately from the binary, so they
  dual-read as well.
- A consumer in another repository is a prerequisite owned by that
  repository.
- A tool with its own accepted versioning mechanism uses it instead. Podway
  keeps opt-in contract generations.

### 6.8 Consumer cadence

Gul polls only visible views, backs off, and fetches detail only when a
change marker moves. The numbers below are minimum intervals from the tools'
replies. A tool's accepted contract replaces them. Podway's, Sanho's and
Gaebokchi's limits bind Gul from its first delivery (D23, D27, D28).

| Tool | Limits |
| --- | --- |
| Podway | Focused worktree `status --compact` every 2 s or slower; other listed worktrees every 10 s or slower; `--timeout 250ms` on polls; `context show` (`route: "session.context"`, `local_effects: ["lock"]`) on demand only (never timer-polled), capped during reverse resolution at four uncached calls per selection across the worktree's active session and first-page archived sessions, fetched at most once per `(workspace.uuid, session)` and cached in memory because session refs are immutable after `start`; one in-flight process per worktree and at most four overall (including `context show`); exponential backoff to 30 s on `WORKSPACE_BUSY`; 30–60 s while `WORKSPACE_MAINTENANCE` |
| Mulgae | `status --run` for one visible running review every 10 s or slower; `runs list` every 30 s or slower; back off to 60 s. Never poll `inspect`, `findings`, `read-finding` or `read-report`: fetch once after the terminal transition and cache by `publication_receipt`. `read-finding` and `read-report` are local-only reads; Gul fetches them only for a Mac-local view. Pass `--limit` 100 or less to `findings` |
| Gaori | Lists on change markers; `runs estimate --elapsed-ms` on demand only |
| Sanho | Until a Sanho release carries TASK-015 (D34): no background polling. `status`, `state` and any other read that opens the registry run only on an explicit user request, never polled or prefetched; `log`, `preview` and `sync --inspect` run on demand. Once TASK-015 ships: `status` for one visible worktree every 15 s or slower; other worktrees every 60 s or slower; `log`, `preview` and `sync --inspect` only on demand or after the status marker moves. Always: one process per worktree and at most two overall; back off on `registry_lock_timeout`. Gul sets `GIT_OPTIONAL_LOCKS=0` and never passes `--refresh` in the first release |
| Gaebokchi | `gaebokchi --json` runs only on an explicit user action, never polled or prefetched, one in flight at a time. Gul keeps the last snapshot in memory and shows when it was fetched; Gaebokchi keeps no cache. A refresh from a remote origin is allowed at most once every 5 minutes. The runner timeout is a deadline in Gul's registration (§9). Gul cannot learn the target count: the handshake reads no configuration, Gul never reads `config.yaml`, and no offline target list exists (D28). Gaebokchi's `ceil(N/3) × (T + 2 s)`, for N targets and per-target budget T, is sizing guidance for choosing that deadline, not a value Gul computes. `version --json` is the only health probe |

## 7. I5 — Correlation context and refs

### 7.1 Grammar

A ref is `aq:<tool>:<kind>:<native-id>` and matches exactly:

```text
^aq:[a-z][a-z0-9]{0,31}:[a-z][a-z0-9-]{0,31}:[A-Za-z0-9][A-Za-z0-9._-]{0,186}$
```

- A ref is at most 256 bytes. The same grammar applies to `--context-ref`,
  MCP `context_refs`, `AQUARIUM_CONTEXT` and the `Aquarium-Context` header.
- Refs are identifiers. They are never redacted. A tool rejects a ref that
  its own redaction rules would alter, so that filtering by ref stays exact.
- Refs never contain secrets. A session identifier is not a secret.
- Refs are attribution hints, not authority. A tool checks a foreign ref
  against the grammar and bounds only. It never resolves or journals it and
  takes no decision from it.
- Gul assembles the graph in memory. No central registry or ID authority
  exists.

### 7.2 Anchors

| Ref | Native id |
| --- | --- |
| `aq:git:commit:<sha>` | Full object name in lowercase hex, 40 or 64 characters |
| `aq:git:repo:<sha256>` | The project ref (§7.3) |
| `aq:git:worktree:<sha256>` | Optional worktree ref (§7.3) |
| `aq:aquarium:epic:<id>` | A roadmap Epic id, for example `E15` or `EPIC-036` |
| `aq:aquarium:task:<id>` | A roadmap Task id, for example `E15-T3` or `PANEL-001` |

Epic and Task ids are unique only within one repository. Gul scopes them by
the project ref of the record that carries them.

### 7.3 Project ref (D12)

Raw paths are never refs. Every tool computes the project ref identically:

1. `P` is the absolute path of the Git common directory of the worktree, the
   directory that `git rev-parse --path-format=absolute --git-common-dir`
   reports. For the worktree ref, `P` is the worktree root that
   `git rev-parse --path-format=absolute --show-toplevel` reports.
2. `C` is `realpath(3)` of `P`: absolute, every symbolic link resolved, no `.`
   or `..` component, no trailing slash, and, on a case-insensitive volume,
   the spelling stored on disk.
3. `H` is the lowercase hexadecimal SHA-256 of the bytes of `C` exactly as
   the operating system returned them. The tool adds no trailing slash,
   newline or NUL and applies no Unicode normalization or case folding.
4. The ref is `aq:git:repo:` followed by `H`, or `aq:git:worktree:` followed
   by `H`.

Test vectors for step 3:

| `C` | Ref |
| --- | --- |
| `/Users/example/src/project/.git` | `aq:git:repo:def1d916fe498a7319bc673ab7ab69b8e31e6404cdaa56222bd5ea613a920ac4` |
| `/Users/example/src/project` | `aq:git:worktree:af0505fdc612ecfe26f0a012a3955d641b8851a8f20eec2173e04537937331b1` |

- All linked worktrees of one repository share the repository's project ref.
  A submodule is its own project.
- Step 2 means the C library function or an exact equivalent. Observed on
  macOS with a case-insensitive APFS volume on 2026-11-29: `realpath(3)` and
  Node's `fs.realpathSync.native` return the stored spelling, while Go's
  `filepath.EvalSymlinks`, Node's `fs.realpathSync` and Python's
  `os.path.realpath` keep the caller's spelling. An implementation built on
  one of the latter MUST correct this.
- The project ref is a machine-local identity. It changes when the repository
  moves or is reached through another mount, and it is never compared across
  machines.
- A directory that is not inside a Git worktree has no project ref. Gul shows
  the project as unknown, not as an error.
- Emitting the project ref is optional for a tool, unless its own scope
  records project attribution (Mulgae lock attribution). Any tool that
  computes it does so exactly as above. Haepari computes none: it stores the
  project ref that the caller of a job or lock request computed.
- A tool MAY return its own opaque project identity as well, such as Mulgae's
  `project_binding`. `workspace_root` is optional in tool output; Gul already
  knows the path it passed.

### 7.4 Ambient and explicit propagation (D13)

```sh
AQUARIUM_CONTEXT='{"v":1,"refs":["aq:dolgorae:session:sess-0193…","aq:dolgorae:root-session:sess-0193…"]}'
```

- `AQUARIUM_CONTEXT` is the only ambient variable. Tools never read
  tool-specific variables such as `DOLGORAE_SESSION_ID` for correlation, and
  `DOLGORAE_ACTOR_TOKEN` is never propagated.
- The value is a JSON object with `v: 1` and `refs`, an array of at most 16
  refs, in at most 4,096 bytes. Unknown keys are ignored.
- Only short-lived CLI invocations read it. MCP servers and daemons never
  read it, whoever started them.
- A long-lived process that starts children always sets or removes the
  variable and never passes an inherited value through. Dolgorae sets it for
  each provider process and removes any value its daemon inherited. A server
  that runs CLI children per request, such as Sorage's MCP adapter, removes
  it from the child environment.
- A short-lived CLI that runs a child command inside the same invocation may
  leave the variable in place, as `gaori run` does for its test command. A
  tool whose child environment is part of a sealed specification does not
  inject it; the caller's wrapper sets it (Haepari).
- A tool that records no refs never reads the variable and removes it from
  the provider programs it launches (Gaebokchi).
- Explicit refs travel per request: repeatable `--context-ref` on the CLI,
  `context_refs` on MCP start tools, and explicit request fields on I1
  record-creating calls (`context_refs` in JSON request bodies or the declared
  multipart form field on multipart creation routes; `R1-28`, D56). Dolgorae session creation is the only write to which Gul itself attaches
  explicit `context_refs` (caller-supplied explicit refs plus Workspace,
  commit, and roadmap anchors, sent in the JSON request body and never via
  `Aquarium-Context`); other Gul mutations send no `context_refs`. Direct I1 callers may also send
  `Aquarium-Context`: services that declare and document header intake
  (Dolgorae `POST /v2/sessions` and Haeryong K10's five ref-bearing creation
  operations) merge valid header refs after body refs within the 16-ref
  pre-deduplication cap, whereas services that forbid copying I2 headers into
  persistent records (Sorage under `SVC-009`, and Haepari observer) treat
  `Aquarium-Context` strictly as advisory audit metadata (§4.1). An I1
  record-creating endpoint that persists explicit refs validates them
  fail-closed before any domain record effect (recording a cockpit audit row
  prior to rejection, as Haeryong does, is permitted). Work started through MCP
  carries refs only when the skill passes `context_refs`.
- The short-lived `dolgorae session start` CLI reads the ambient variable and
  records it on the new session, which links a session to the one that
  launched it.

### 7.5 Merge and bounds (D10, D25)

- A record holds up to 16 refs of at most 256 bytes each. Merge explicit
  refs first in the order given, then ambient refs in the order given,
  keeping only the first occurrence of each ref.
- The `Aquarium-Context` header and `AQUARIUM_CONTEXT` JSON each have a
  4,096-byte limit on the received and serialized values. Count the raw
  bytes before parsing, including separators and whitespace. Where a service
  persists `Aquarium-Context` (§7.4), the record can keep all refs from a valid
  header within the 16-ref cap even when those refs would exceed 4,096 bytes if
  re-serialized as JSON.
- A malformed explicit ref, or more than 16 explicit refs, fails closed with
  the tool's usage error (exit 2 in Gaori and Haepari) before any domain record
  effect.
- A tool that adds refs of its own to what a caller supplies may accept
  fewer explicit refs, and documents that bound. Mulgae accepts at most 14
  explicit review refs and rejects more: its Haepari lock attribution adds
  the project ref and the run ref, and Haepari's limit of 16 refs is
  unchanged (D37).
- Ignore the entire ambient value if it exceeds 4,096 bytes or contains
  invalid UTF-8 or JSON. The top-level value must be an object with `v` set
  to the integer `1` and `refs` set to an array. A missing or null `refs`
  fails this check. Ignore unknown top-level keys.
- Within a valid ambient array, drop non-string elements, refs that fail
  the grammar or per-ref limit, and refs that the tool's redaction would
  alter. Drop each unique ambient ref that would exceed the sixteenth
  merged slot. If the tool ignores the ambient value or drops any entries,
  the command proceeds with one diagnostic on stderr or as a structured
  `warnings[]` entry in JSON mode.
- Reject explicit input if its encoded carrier would exceed the byte limit.
  When exporting a stored record, send the longest prefix that fits the
  destination carrier's limits. Keep omitted refs on the record and report
  one diagnostic for the truncated export.
- Refs are stored outside any evidence or summary budget, so they never
  displace evidence.

### 7.6 Identity exclusion (D11)

- Context refs never enter an idempotency key, a deduplication digest, a
  content or source identity digest, a lock payload digest, or a status hash.
- Refs are never forwarded to a model provider and never enter a prompt.
- On replay the first recorded value wins. A replay that carries different
  refs returns the original record with its original refs and is not a
  conflict.
- These rules hold for explicit and ambient refs alike. Podway accepted
  excluding explicit refs from its canonical request identity.
- A capability-gated request field for refs is sent only after the caller has
  seen the capability, because closed request bodies reject unknown fields.

### 7.7 Recording, direction and scope

- Each tool stores `context_refs[]` on its primary records and returns them
  in JSON. Primary records are Dolgorae sessions, Podway sessions (recorded at
  `start` only and read via `podway context show [--session <UUID> [--archived]] --json`,
  `route: "session.context"`, `podway.session-context-result/v1`), Gaori runs,
  Mulgae runs, Sorage handoffs and memos (on both list and detail DTOs),
  Haeryong import intents, versions and jobs (returned on document, version and
  job read DTOs), and Haepari jobs and lock requests.
- Sanho and Gaebokchi record no refs. Sanho's primary records are commits in
  a shared docs repository; a ref there would change the commit identity and
  publish a machine-local identifier. Gaebokchi has no primary records.
- A tool that stores refs on immutable or hash-sealed artifacts keeps them in
  service or status metadata outside any payload, summary, or status digest
  (Haeryong versions; Gaori refs stored in `status.json` outside the
  `status_hash` inputs, and in `.running.json`, leaving `summary.json` and
  `summary_sha256` byte-for-byte invariant under D11 and `R4-21`).
- Tools may filter by ref, for example `gaori runs list --context-ref`,
  Haeryong's `?context_ref=` on Documents and Jobs lists, or Dolgorae's
  `?context_ref=`. Gul indexes refs from active-view reads and Watch
  invalidations, and when the user selects a record (or clicks a §7.2 anchor
  badge, which counts as one selection) Gul performs bounded on-demand reverse
  resolution within that record's Workspace or worktree scope: at most one read
  per non-Podway inactive participating tool per selection (using server-side
  `context_ref` filters where supported, or reusing cached / §6.8-admitted
  first-page list reads where no ref filter exists), and for Podway reusing
  cached or §6.8-admitted worktree active status plus first-page `archive list`
  followed by at most four uncached `context show` calls per selection (cached
  immutably per `(workspace.uuid, session)` within §6.8 concurrency limits;
  older archived sessions or records beyond the first fetched page join when
  the user opens that area or paginates). Gul runs zero timer-driven background
  domain data, list, or reverse-lookup reads on inactive areas (excluding
  `settings.listTools` registration health checks, cached/initial handshakes,
  and UDS socket liveness dials) and zero calls violating §6.8 consumer cadence
  floors (including the 10 s `status` and 30 s `runs list` §6.8 floors for
  Mulgae). Graph links represent direct 1-hop stored `context_refs` edges in
  both directions across primary-record nodes (such as
  `aq:podway:session:<uuid>`) and §7.2 anchor nodes (such as
  `aq:git:commit:<sha>` and `aq:aquarium:task:<id>`).
- **Link direction.** Later records point at earlier ones. Gaori, Mulgae and
  Dolgorae records carry `aq:podway:session` and `aq:podway:attempt`. A Podway
  session carries the task, epic, root-session and commit anchors known at
  `start`. A commit is linked by the caller passing `aq:git:commit:<sha>`;
  Gul reads live HEAD itself.
- **One self per record.** A context that a tool exports names that tool's
  own record at most once per kind. Dolgorae exports exactly one
  `aq:dolgorae:session` and one `aq:dolgorae:root-session`, the session's
  own, and reserves two of the sixteen slots for them. The reservation
  applies to the exported context only: a session stores up to 16 refs
  (§7.5). Dolgorae refs supplied by a caller are stored on the session and
  not re-exported. The export carries the session's own two refs, then at
  most 14 refs of other tools in stored order. Overflow is dropped with one
  diagnostic (D10).
- **Relations.** `root-session` is a relation, not a record kind. It names a
  session and means tree membership. A root session carries both refs with
  the same id.
- **Lineage.** A tool that owns parent and child lineage returns the parent
  ref itself. Gul does not infer lineage.
- **Tool-scoped uniqueness.** A native id is unique only within its tool's
  scope, and Gul keys every ref by that scope (§7.8). A ref that Gul cannot
  resolve is a normal state, for example a session of a Dolgorae instance
  that Gul does not register.
- `git_commit` on a record may be a list and may be empty (Haeryong records
  revisions per source entry).
- Values that are not identifiers are not refs. Haeryong page paths and
  region ids are unbounded text and travel in a separate deep-link field.

### 7.8 Native ref forms

Each tool defines its `<native-id>` forms and keeps them stable. Ephemeral
handles, such as Gaori MCP run handles, are never refs.

| Tool | Ref forms | Scope and notes |
| --- | --- | --- |
| Dolgorae | `aq:dolgorae:session:sess-<uuidv7>`, `aq:dolgorae:root-session:sess-<uuidv7>` | One daemon instance. The ref does not name the instance. Immutable across resume |
| Podway | `aq:podway:session:<uuid>`, `aq:podway:attempt:<uuid>`, `aq:podway:group-execution:<uuid>` | Worktree-local. Gul keys them by `workspace.uuid`, which changes on reset, and reads stored session refs via I4 `route: "session.context"` (`podway context show [--session <UUID> [--archived]] --json`, `podway.session-context-result/v1`, delivered in `Podway v0.2.20` `XREFS`) |
| Gaori | `aq:gaori:run:<UTC-stamp>[-NNN]`, for example `aq:gaori:run:20261129T014755-001`; `aq:gaori:run:scoped.<run-id>.<command-id>` | Unique per worktree, not per repository: Gaori allocates run names and scoped slots under each checkout's own `.gaori/runs`, and linked worktrees share one project ref (§7.3). Gul keys them by worktree, through the worktree ref or the registered target root, and uses the project ref for grouping only. A Gaori ref whose worktree Gul cannot establish stays unresolved. A scoped ref names a rerunnable slot, and `attempt_id` in `data` tells attempts apart. `--output-dir` runs (D4) and any `scoped.<run-id>.<command-id>` whose `<native-id>` exceeds §7.1's 187-byte grammar bound (`R1-27`/`R4-18`, D56) emit no `aq:gaori:run` ref, while native `runs list`/`runs show` observation and caller-supplied `context_refs` on the run remain intact. The native id is the operand of `runs show` and run-addressed `excerpt` |
| Mulgae | `aq:mulgae:run:r_<uuidv7>` | Per project root (`Mulgae EPIC-021`/`EPIC-022`) |
| Sorage | `aq:sorage:handoff:<uuid>`, `aq:sorage:memo:<uuid>`, `aq:sorage:channel:<uuid>`, `aq:sorage:exchange:<uuid>` | One Sorage home. Persistent `context_refs` are stored on Handoffs and Memos only and returned on both list and detail DTOs (`Sorage EPIC-028`); `aq:sorage:channel:<uuid>` resolves target-only into Gul's read-only Channels view (`E29-T2`) when referenced by another record, and `aq:sorage:exchange:<uuid>` has no HTTP or Gul surface (D56) |
| Haeryong | `aq:haeryong:document:<uuid>`, `aq:haeryong:version:<uuid>`, `aq:haeryong:job:<uuid>`, `aq:haeryong:draft:<uuid>`, `aq:haeryong:question:<uuid>` | One Haeryong profile. Persistent `context_refs` are stored on import intents, versions, and jobs and returned on document, version, and job reads (`EPIC-014`/`EPIC-017`/`EPIC-018`; `?context_ref=` filters apply to Documents and Jobs lists). Drafts retain internal refs for publish inheritance, while Draft read DTOs expose no `context_refs`, so Drafts join correlation in Gul through their originating job or published version (`aq:haeryong:draft:<uuid>` resolves target-only when referenced) |
| Haepari | `aq:haepari:job:<job-id>`, `aq:haepari:lock-request:<request-id>`, `aq:haepari:resource:<id>` | One installation, named by `installation_id` (`Haepari v0.1.2` `EPIC-011`). Public `context_refs` on `jobs.list`, `inspect`, and `locks.list` (`attribution=1`) resolve bidirectionally in Resources; grant ids are never refs, and `aq:haepari:lock-request:<request-id>` contains a handle that is never sent to any browser (neither Mac-local nor remote, enforced by `publicContextRefs` under §11) and is used only inside Gul's Go core for graph joining |
| Sanho | None | Records join only through `log --json` `entries[].source.application_commit`, the one supported cross-tool join. Other object ids are not join keys, and each belongs to the repository its field names: `preview` `tip` is the application branch commit and `sync --inspect` `head` is the application HEAD, while canonical base and target ids belong to the docs repository named by `canonical.publication_url` and `publication_branch`. Gul labels an id by its field and never assumes the docs repository |
| Gaebokchi | None | No primary records and no workspace scope. Usage is global |

Before a tool records refs, the only shared join keys are the project and the
commit: Gaori `git_revision`, Mulgae `head_oid`, Haeryong `exact_revision`
and Sanho's `entries[].source.application_commit`. Podway exposes no commit.

## 8. I6 — Untrusted content delivery (`I6 v2`, D54)

Haeryong owns the untrusted document artifacts and render-session leases; Gul
owns the single external HTTPS gateway and trusted parent shell (D53, D54).
Under D53, all Aquarium tools run Mac-local only (`network.remote_enabled:
false` for Haeryong in steady-state Gul operation), and **only Gul exposes an
external port** (Tailscale Serve).

> **I6 v1 → I6 v2 cutover rule (D54, §1.3):** Interface Set revisions 1.0–1.5.1
> defined **I6 v1** (`INIT-02` K2 baseline): per-version multi-origin
> `content_origins` / `origin_bindings.remote`, one-use `/__haeryong/handoff`
> form-POST, and `allow-same-origin` iframes. Master decision D54 advances I6
> to **I6 v2** (breaking I6 v1; gated on the K2→K10 cutover in `E34-T4`) with
> single-gateway opaque-sandbox proxying aligned to Haeryong `EPIC-017`
> (`ADR-006`) and `EPIC-018` (Gate K10). I1–I5 and I7 remain `v1` unchanged for
> all other tools.

### 8.1 Invariants

- Rendered content executes exclusively inside a dual-isolated opaque (`null`)
  origin sandbox, never sharing DOM, cookies, storage or credentials with any
  Gul shell origin.
- Gul's streaming reverse proxy for `/r/{session_token}/...`,
  `/rd/{session_token}/...`, and `/__haeryong/loader.js` verifies the live UDS
  peer UID, current Haeryong registration binding, and durable session ownership
  over UDS on every request, strips all Gul cookies and authentication/control
  headers (`Cookie`, `Authorization`, `Aquarium-*`, `X-Gul-*`, `X-Forwarded-*`)
  before forwarding over loopback (`127.0.0.1`) to Haeryong's UDS-attested local
  content listener, reconstructs trusted server-owned `Aquarium-Shell-Origin`,
  and emits `Aquarium-Origin` (`local` or `remote`) exactly once (D54).
- Every proxied renderer response enforces a strict response-header allowlist
  (e.g., `Content-Type`, `Content-Length`, `ETag`, `Last-Modified`,
  `Accept-Ranges`, `Content-Range`, `Vary`), unconditionally strips/blocks
  browser-control and credential-setting headers (`Set-Cookie`, `Location`,
  `Refresh`, `Clear-Site-Data`, `Link`, `Alt-Svc`, `Access-Control-*`,
  `Content-Security-Policy-Report-Only`), disables upstream redirect following
  (never forwarding arbitrary upstream `3xx` `Location` redirects on Gul's
  origin), and sets dual HTTP isolation headers owned by Gul:
  `Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups;
  frame-ancestors 'self'`, `Cache-Control: no-store`, and
  `X-Content-Type-Options: nosniff`.
- Direct top-level document navigations to proxied renderer routes
  (`Sec-Fetch-Dest: document`) are deflected by Gul so rendered content never
  renders as a top-level Gul page.
- No owner credential or Gul credential enters a frame, a URL or a message.
  Capability tokens are stripped from all logical URLs, saved positions and
  diagnostic logs.
- Host controls stay outside the frame.
- No general-purpose message bridge exists. The only channel is the viewer
  protocol's per-page channel (§8.2).
- Text that other tools mark as untrusted (§11) is rendered as inert, escaped
  text. It is never rendered as HTML or Markdown on Gul's origin.

### 8.2 Viewer protocol

Gul's shell implements Haeryong's viewer protocol v3 (`ADR-006`); Haeryong's
`docs/contracts/viewer-protocol.md` is the authority. The shell provides:

- the opaque sandboxed frame `<iframe sandbox="allow-scripts allow-forms
  allow-popups">` (strictly omitting `allow-same-origin`,
  `allow-popups-to-escape-sandbox`, and `allow-top-navigation-by-user-activation`)
  loading published versions at `/r/{session_token}/...` and drafts at
  `/rd/{session_token}/...` through Gul's single-gateway HTTPS proxy, with
  `/__haeryong/loader.js` (`haeryong-loader-v3`);
- one sender-bound `MessageChannel` per rendered page where the parent enforces
  inbound `event.origin === "null" && event.source === iframe.contentWindow`,
  binds `data-haeryong-session` + SHA-256 `session_proof` + one-time nonce +
  generation, supports `N1` nested relative iframe hydration (`stack-diagram`),
  and handles trusted-parent logical new-tab opening (`target="_blank"` /
  `Ctrl/Cmd+Click`) with capability tokens stripped from logical URLs;
- `RenderSessionLease` renewal, close, and 5-case `Idempotency-Key` recovery
  (hash-only receipts never re-emit raw `session_token`): on an ambiguous/409
  open, (a) when `session_id` is recoverable via producer outcome lookup
  (`GET /api/v1/operations/{operation_id}`) or Gul's local principal journal,
  Gul closes/deletes that exact `session_id` and reopens with a fresh key; (b)
  when `session_id` remains permanently unrecoverable, Gul never synthesizes a
  sessionless Close and instead follows the Gate K10 producer contract
  (verified safe fresh-key reopen or bounded lease-expiry / principal-scoped
  reconciliation);
- invalidation on trash, purge, draft replace/authority loss, and policy events.

Opening a published or draft render session is class `action` and
`principal_bound`. Gul opens a render session only on an explicit user view
navigation, never in background prefetches.

### 8.3 Content origins and single-gateway proxy routes

- Legacy I6 v1 per-version `content_origins`, `origin_bindings.remote`,
  `renderer_mappings`, `renderer_tailnet_first_required`,
  `renderer_remote_unmapped`, `renderer_bind_conflict`, and `/__haeryong/handoff`
  form-POST are retired under D54.
- Published versions (`/r/{session_token}/...`), draft previews
  (`/rd/{session_token}/...`), and `/__haeryong/loader.js` are served through
  Gul's own HTTPS (or desktop `17425` Branch B) reverse proxy after verifying
  Haeryong's registration and lease ownership over UDS, forwarding strictly to
  Haeryong's UDS-attested `127.0.0.1` content listener with zero external
  Haeryong ports and zero per-version origin mappings.

### 8.4 Shell origins

- Gul sends `Aquarium-Shell-Origin` on calls that open or serve rendered
  content. Haeryong validates it against its registered shell-origin list.
- The owner registers Gul's shell origins inside Haeryong through a local
  configuration plan. Gul cannot register itself as a parent.
- Remote Tailnet viewing uses Gul's configured Tailscale Serve HTTPS origin
  (with the port included when it differs from 443).
- For macOS desktop (`Gul.app`), prior K2 builds used a separate loopback HTTP
  listener (`http://127.0.0.1:17425`, nonpersistent `WKWebView`, and
  `X-Gul-Library-Grant`) solely to avoid mixed-content restrictions against
  Haeryong's former plain-HTTP loopback renderers. Under D54, `E34-T4` runs a
  macOS `WKWebView` spike verifying self-signed loopback HTTPS
  (`https://127.0.0.1:<port>`) with `<iframe sandbox="allow-scripts allow-forms
  allow-popups">` (`origin === "null"`) and `N1` nested relative iframe
  hydration, resolving into one of two explicitly defined branches:
  - **Branch A (Primary — Unified HTTPS shell):** Parent and proxied renderer
    share `https://127.0.0.1:<port>` (`frame-ancestors 'self'`, parent CSP
    `frame-src 'self'`), and Gul retires `libraryPort` (`17425`),
    `DesktopLibrary` ingress, `X-Gul-Library-Grant`, and the separate-window
    `WKWebView` navigation bounce.
  - **Branch B (Fallback — Local-only `17425` listener retained if WebKit
    blocks self-signed HTTPS opaque sandbox):** Gul mounts the opaque-sandbox
    proxy routes (`/r/`, `/rd/`, `/__haeryong/loader.js`) on the
    `http://127.0.0.1:17425` listener itself so parent and proxied renderer
    share the `17425` origin (`frame-ancestors 'self'`, parent CSP
    `frame-src 'self'`), keeps `X-Gul-Library-Grant` strictly excluded from
    proxied subframes and upstream requests, and updates `library_darwin.m`
    subframe navigation policy to admit only `/r/`·`/rd/`·`/__haeryong/loader.js`
    subframes while continuing to block non-renderer Gul shell subframes.

### 8.5 Remote reading and Draft preview

- Under D54 and D55, every published version (`/r/{session_token}/...`) and
  eligible draft (`/rd/{session_token}/...`) renders both locally and remotely
  through Gul's single exposed Tailscale Serve HTTPS port, with zero per-version
  remote mapping prerequisites. Attachment download remains available as an
  explicit user action and fallback for non-HTML artifacts.

## 9. I7 — Tool registration

Registration is Mac-local configuration, set only in the desktop shell, like
today's Dolgorae executable selection.

- Gul registers one instance per tool in the first release, by an explicit
  root, socket or binary path and a pinned identity (D14). Gul never
  discovers an installation on its own, except Dolgorae's executable (D32).
- Common fields: enablement; locator; pinned identity; remote-exposure
  toggle; workspace scope; health, shown in Settings.
- A pinned identity is an exact identity or a range. A range may be an
  open-ended lower bound.
- A tool that Gul pins by a lower bound only (Sanho) keeps its declared read
  documents additive in every later release. A breaking change needs a new
  schema major, announced through its handshake and coordinated with Gul
  first.
- I4 fields: the target mode, target kind and flag name (§6.1, §6.4); any
  selector-to-argv mapping (for example Podway's global
  `--contract-generation <n>` before the subcommand); the handshake argv
  when it is not `version --json` (§6.4); the declared environment (§6.1);
  the runner deadline of a read whose duration Gul cannot derive (Gaebokchi,
  §6.8).
- An identity mismatch makes the tool unavailable. A tool that is
  unregistered, stopped or incompatible makes only its own areas unavailable.
  Unknown values are never shown as zero or complete.
- Gul never manages another tool's processes (§3.1, D33): it does not
  spawn, signal, kill or supervise a tool's service and uses no LaunchAgent
  for one. Dolgorae is the only exception (D32). Gul changes a tool's
  configuration only by forwarding an `admin_config` request that the tool
  carries out itself (§5.4).

| Tool | Locator | Pinned identity | Target kind | Scope and notes |
| --- | --- | --- | --- | --- |
| Dolgorae | Socket of the default instance. Recorded exception (D32, D50): when enabled and set to auto-start (the defaults), Gul keeps executable selection and discovery and starts `dolgorae serve` when the daemon is absent. The Mac desktop shell can toggle `dolgorae_enabled` and `dolgorae_auto_start` live | OpenAPI digest and `api_version` | — | Sessions of other instances, such as a Haeryong-owned daemon, are not shown and their refs stay unresolved. Gul never terminates `dolgorae serve`. When Dolgorae is disabled, stopped or absent, initial setup, Workspace browsing and registration, local Workspace views and all other registered tools keep working, and Dolgorae session RPCs fail closed when disabled. Describe and manifest are Dolgorae's optional EPIC-037; until then Gul's built-in v2 client routes its current operations (§5.1) |
| Sorage | Sorage home; the socket is found through `<home>/run/daemon.json`, which honours `SORAGE_HOME` | Contract digest from describe | — | `uds`, or `loopback-credential` with a dedicated 0600 client credential |
| Haeryong | Profile and its runtime directory | Contract digest from describe | — | Several profiles can exist; Gul registers one. Shell origins are registered inside Haeryong (§8.4) |
| Haepari | Absolute state root; the socket is `<root>/control.sock` | `installation_id` and protocol range | — | No workspace scope. A mismatched `installation_id` means unavailable. Gul never passes `HAEPARI_PARENT_CONTEXT` or `HAEPARI_LOCK_GRANT`. Under D52 (Q7 resolved 2026-12-09), in production use the operator registers the system-installed Haepari state root and `installation_id` read-only in Settings (D14); development, tests, qualification and acceptance always run against isolated temporary installations (§12) |
| Podway | Absolute binary path | Exact `contract_manifest_digest` from `version --json --identity`, not a version range. Once `PANEL` ships, Gul probes `--identity` first, keeps the exact-pin interim read set only for a recognized pre-`PANEL` `v0.2.19` digest, and otherwise runs `version --json --read-schemas` and verifies digest parity across identity, handshake and pin (D23, D51) | `worktree` | Targets are worktrees that Gul discovers with Git for each registered Workspace; target mode `flag` (`--worktree`); selector `contract_generation` maps to global flag `--contract-generation <n>` before the subcommand |
| Gaori | Binary path | Accepted schema range | `repo` | Target mode `flag` (`--repo`); Gul scopes invocations per linked worktree from its worktree inventory and uses a fixed neutral non-repo `cwd` for `target: "none"` reads |
| Mulgae | Binary path | Accepted schema range | `project` | Target mode `flag` (`--project-root`), the canonical absolute project root. Declared environment: `PATH` (D29, D52) for startup discovery and Git execution. Mulgae has no cross-project index; Gul supplies every root |
| Sanho | Binary path and the `SANHO_HOME` selector | Version `>= v0.2.10`, no upper bound (D27), by the order in §2.5. The version string names no build; the handshake `version --contract --json` adds the contract identity when it ships | `worktree` | Each worktree of a registered Workspace, found by the same Git discovery as Podway. Target mode: `cwd` at the exact worktree root, moving to `flag` (`-C`) when Sanho ships it (fixed neutral `cwd` for `target: "none"` reads). Declared environment: `PATH` with Git 2.38 or later, `HOME` or an absolute `SANHO_HOME`, and `GIT_OPTIONAL_LOCKS=0`. Git 2.38 is a floor, not a qualification of every worktree: some reads also need `--no-lazy-fetch` and `show-ref --exists`, and Sanho reports a typed failure where Git lacks them. No background polling of registry-opening reads before TASK-015 (D34) |
| Gaebokchi | Absolute binary path | Exact version now; the accepted schema range once its handshake ships | `none` | Global: target mode `none`, no workspace scope, invoked in a fixed neutral `cwd`. Declared environment: `HOME`, `PATH`, `TMPDIR`, the proxy variables and the login session the Keychain needs. A registered runner deadline (§6.8). Gul never reads or writes Gaebokchi's `config.yaml` |

### 9.1 Contract and manifest digest bytes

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

## 10. First-release remote scope (D16)

- Haepari, Mulgae, Gaori, Podway, Sanho and Gaebokchi are read-only in Gul.
  Every mutation of those tools is `local_only` or outside the profile. Gul exposes no Podway
  FSM edit, jump, skip, force-complete, rerun or count reset, and no start or
  cancel of a Gaori run or a Mulgae review.
- Gul never passes Sanho's `--refresh`. A Gaebokchi refresh is a
  `read_with_effect` read that a remote origin may request with the Gul
  session alone, single-flight and at most once every 5 minutes.
- Destructive operations need Gul step-up.
- Dolgorae keeps the operations Gul already routes, through Gul's built-in
  v2 client and without a manifest (D32). A remote `protected` interaction
  answer requires valid step-up checked by Gul before dispatch (D48).
- Sanho reads that open its registry run only on an explicit user request
  until Sanho's TASK-015 ships (D34).
- This section is a ceiling. A manifest or handshake can narrow it and never
  widens it (§5.1). An operation enters the remote scope only by Master's
  decision and a revision of this section.
- `admin_config` operations that make a tool reload, restart or reconfigure
  itself are forwarded only from the Mac-local origin, stepped-up and
  confirmed by the user (§5.4, D33).

Sorage:

| Class | Operations |
| --- | --- |
| `read` | All reads, including Channel reads |
| `read_with_effect` | Artifact content (the body) |
| `action` | Accept, decline, pin, unpin, archive, unarchive, deletion-request, and the five Memo mutations |
| `destructive` | Deletion approve and reject, review-note removal |
| `admin_config` | Config, backup toggles, runtime reload and restart |
| `local_only` | `import-path`, JSON-path revise, `artifact/reveal`, Vault move, token rotate, Project create and bind, restore |

Comment, processing and review writes are recipient-agent reports and are not
remote in the first release. No other Sorage operation is remote in the first
release, whatever its manifest marks.

Haeryong (amended by D55):

| Scope | Operations |
| --- | --- |
| Remote allowed | Reads (including Draft list/detail/files/history/linked-job reads projected through §11 field allowlists), Review, Revisit, Notes, reading positions, Published render sessions (`/r/`), Published file attachment downloads (`library-file`), Draft candidate file attachment downloads (`get-drafts-id-file`, `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, zero inline HTML), Draft render sessions (`/rd/`, open/renew/close), `POST /api/v1/drafts/{id}/publish`, `POST /api/v1/drafts/{id}/reject` (`If-Match` + `Idempotency-Key`, closed `{}` body), job cancel |
| Later | Finding decisions, and future remote admission of Haeryong `EPIC-012` Wiki Manager operations (currently Mac-local only in `E32-T1`, failing closed `403` remotely; deferred under `E32-FB-001`) |
| Conditional | AI-spending operations, only when `ai.enabled` is true and Master allows it (Mac-local remote-AI toggle defaulting `false`) |
| Step-up in Gul | Trash, purge, note delete, `EPIC-012` proposal approve (`approve-manager-proposal`), `EPIC-012` manager note delete (`delete-manager-notes-id`) |
| Mac-local only (`remote: false`) | Candidate replace (`PATCH /api/v1/drafts/{id}`), `uploads*`, `imports`, all `admin_config` (`configuration/plans`, `/commit`, `shell_origins`), `providers`, `session revoke`, and all 19 `/api/v1/manager/*` `EPIC-012` Wiki Manager operations (11 HTTP operations routed on `Desktop`/`Local` only, failing closed `403` remotely under `E32-T1` / `E32-FB-001`) |
| `local_only` | Everything under `/local/v1` (including `post-local-v1-manager-mcp-tool`, never routed on any ingress), and commands that take a host path |

## 11. Sensitivity

For R1-32, Gul rejects `remote: false` reads even when a remote DTO exists.
For other reads, it looks up the server-side allowlist by tool, read ID and
schema. It copies only the declared fields, including within nested objects
and arrays, before serializing. A missing DTO denies the read's remote
output. Display text is escaped and rendered as text. Remote errors carry
only `code`, `class` and `retryable`.

Each tool documents the sensitivity of its fields. These rules bind Gul:

- **Never read or opened:** Gaori raw logs; anything under
  `.mulgae/diagnostics/`; Haepari logs, artifact content, recovery plans,
  the full configuration view and `doctor --resource`, which is an active
  probe; any tool's database or private runtime file.
- **Kept on the Mac side, never sent to a browser:** Haepari `grant_id`, lock
  `request_id`, lock and job `request_key`, `mutation_key`, `plan_token` and
  `page_token`, including any ref that contains one; tool credentials;
  absolute paths such as Podway `workspace.root` and recovery argv.
- **Untrusted text, rendered escaped and inert:** Gaori summaries and
  excerpts, which pass only the project's configured redaction; Mulgae
  finding titles and all provider-authored content; Podway titles, item
  values, reasons and blocker text; Haepari `holder` and `reason`; Sorage
  and Haeryong user content outside I6.
- **Haepari event payloads, projected before display:** a payload is not
  displayable as a whole, because some kinds carry a handle. A
  `recovery_intent` or `evidence_recovery_*` event carries `mutation_key`.
  On the Mac, Gul projects each event kind it supports to an allowlist of
  display fields, drops the payload of every other kind, and escapes what
  remains. The same projection applies to pages, streams and resync
  snapshots, on local and remote views alike.
- **Mac-local view only in the first release:** Mulgae finding detail, role
  reports and excerpts; Mulgae `reasons[].message`; any native error text.
- **Never dereferenced:** project-relative URIs under `.mulgae/`.
- **Never interpreted or acted on:** Podway `mutation_templates`,
  `allowed_actions`, suggestions and `recovery` recipes; Podway counters,
  `decision_entry`, remaining counts and readiness, which Gul displays and
  never derives, sums or resets; numeric revisions as if interchangeable.
- **Private:** Sanho `actor_email`. Gaebokchi `account` is a display label,
  not a provider identity: usually a user-authored alias, and for agy one of
  Gaebokchi's own pool labels (`gemini`, `claude/gpt`). It is private and
  untrusted, shown on local and remote views as escaped text.
- **Sanho, Mac side only:** absolute paths in `workspace_id` (own, sibling
  and `log` `source.workspace_id`), `state.home`, `workspaces[].local_path`
  and `doctor.workspace`; the remote URLs `canonical.publication_url` and
  `projects[].docs_repo_url`, which Sanho does not redact.
- **Sanho, untrusted text:** `log` `subject` and `application_subjects`,
  `source.repository` and `source.branch`, and every `paths` and `conflicts`
  entry, which keep filenames losslessly, newlines included.
- **Gaebokchi:** stderr carries the configuration path and stays on the Mac.
- **Labels:** a Mulgae `ci_decision` of `pass` is advisory and is never shown
  as an approval. A run without configured redaction is flagged
  (`redaction_configured: false`).
- Gaori list views stay at `runs list` level. Failure text expands only on an
  explicit user action.

## 12. Open items

1. **Haepari installation, resolved (D52).** On 2026-12-09 Master settled the two-environment boundary (Haepari Q7, D52): in production `Gul.app`, the operator registers the system-installed Haepari used across local development (`state root` and pinned `installation_id`) in Settings for read-only observation (D14, no hardcoded path). Upgrading or restarting the system Haepari controller stays outside both Haepari `EPIC-011` and Gul (D33) under separate Master authorization. All development, automated testing, qualification and acceptance runs (every `E26` and `E27` run, including real Mulgae runs setting `HAEPARI_HOME` to the isolated root) use isolated temporary Haepari installations exclusively and never connect to, query, or mutate the shared system installation (read-only metadata snapshots for protected-tree verification remain permitted).
2. **Step-up.** D47 sets a five-minute validity window using a clock injectable by tests. Additional step-up requirements beyond §10 and D48 remain open.
3. **Version policy.** The compatibility window Gul promises per tool
   contract is not set.
4. **Sorage transport.** `uds` depends on Sorage's feasibility probe;
   otherwise `loopback-credential`.
5. **Shell origins.** Gul E20-T2 selected `http://127.0.0.1:17425` for Gul.app
   and the configured Tailscale Serve HTTPS origin for Tailnet (§8.4). Under
   D54, `E34-T4` evaluates unifying desktop rendering onto Gul's main HTTPS
   origin (`https://127.0.0.1:<port>`) via a `WKWebView` opaque-sandbox spike
   (Branch A vs Branch B, §8.4).
6. **Gul-published sandbox origins, superseded (D54).** Replaced by Gul's
   single-gateway opaque-sandbox reverse proxy (`/r/`, `/rd/`,
   `/__haeryong/loader.js`) on Gul's own HTTPS origin with dual `sandbox`
   isolation (`origin === "null"`), requiring no wildcard origins or extra
   ports.
7. **Sanho `--refresh`.** Excluded in the first release. A refresh from the
   Mac-local origin may be revisited once Gul can declare the SSH agent
   variable.
8. **Project ref conformance.** Each tool that computes the project ref
   verifies §7.3 in its first implementing Task, on a case-insensitive volume
   and through a symlinked parent. A tool that only stores caller-supplied
   refs, such as Podway, has nothing to verify.
9. **Server-level MCP refs.** A default set of refs for an MCP server is
   excluded in v1 and may be revisited once Dolgorae can inject servers and
   provider environment inheritance has been observed.

The independent review left these questions to Master. Each item records its
owner and any decision already made.

10. **Renderer cookie scope (review R1-01), superseded for post-K10 delivery (D54).**
    On 2026-12-03 Master accepted the K2 residual risk that a browser may send
    the host-only Gul session cookie to a separate renderer port on the same
    Tailnet hostname (defended in E20-T2 with strict `Origin` and `Sec-Fetch-*`
    checks). Under D54 (Gate K10, `E34-T4`), separate renderer ports are
    retired: Gul proxies `/r/`, `/rd/`, and `/__haeryong/loader.js` on its own
    HTTPS origin, strips `Cookie` and all auth/control headers upstream,
    enforces `CSP: sandbox allow-scripts allow-forms allow-popups;
    frame-ancestors 'self'`, and isolates the frame at opaque origin `"null"`.
11. **Haeryong screen source (R2-05, R3-05), closed (D53).** On 2026-12-18
    Master settled Single-UI Ownership in Gul (D53): Gul owns all Aquarium tool
    UIs natively and retires `vendor/haeryong-k2` / `frontend/consumable` in
    `E34-T5`. Haeryong `EPIC-015` screen-source handover (`TASK-015-03`) is no
    longer required, and `EPIC-012` delivers backend API/CLI/schema/manifest
    surfaces only while Gul `E32-T1` builds the native Wiki Manager UI.
12. **Protected interactions (R2-06).** Resolved by D48. Gul checks valid
    step-up before dispatching a Dolgorae `protected` interaction answer from
    `remote` and blocks dispatch if step-up is missing or expired. Mac-local
    answers follow existing policy. Implementation owner is Gul E18-T7.
13. **Remote AI spending (R2-07).** Master resolved this in
    [Initiatives §10.2](../initiatives/README.md#102-init-02-library).
    Haeryong's manifest marks AI-spending operations with `cost: "provider"` and
    `requires: features.ai`. Gul gates remote AI spending through a Mac-local
    Settings toggle that defaults to `false`. Implementation owners are Gul
    E21-T1 and Haeryong TASK-014-01.
14. **Handoff compose and upload (R2-10, R3-03), resolved.** On 2026-12-16
    Master decided Option A: Handoff compose and upload (`WEB-007`, `WEB-008`,
    `WEB-019`) do not move to Gul and retire with Sorage's Web UI under an
    explicit CLI/MCP/agent disposition (`sorage send` / MCP `handoff_send`).
    D16's first-release remote scope stays unchanged. Recorded in
    [Initiatives §10.6](../initiatives/README.md#106-init-06-handoffs-and-memos);
    Gul E28-T1, Sorage TASK-177 and Gul E29-T3's parity record carry the
    disposition.
15. **Requirement ownership (R2-26).** Resolved by D49. E18-T1 rebaselines
    shipped v2 first, then owns the shared bridge, E18/E19 details and the
    four Podway requirement transfers. Each E20–E33 Epic's first Task owns
    its detailed area requirements and contract changes.
16. **Skill-side explicit refs (R5-11), resolved (D56).** Tool-level
    capability-gated `--context-ref` and `context_refs` skill guidance is owned
    by each producer's paired `skills/use-*` inside its own producer Epic
    (`skills/use-podway` delivered in `Podway XREFS-005` / `v0.2.20`;
    `skills/use-mulgae` delivered in `Mulgae EPIC-021`/`EPIC-022`;
    `skills/use-haeryong` `v1.4.1` delivered in Gate K10; `skills/use-gaori` in
    `Gaori CTXRF-002`; `skills/use-sorage` in `Sorage TASK-193`). Workflow-level
    cross-tool ref propagation across `$aquarium:*` host skills is owned by
    `irootkernel/aquarium` (not yet registered in Aquarium's roadmap or
    Initiatives; Master registers it separately, and it is neither a member nor
    a gate of `Gul INIT-07`). `Gul E31-T2` verifies the full correlation chain
    directly against isolated producer binaries passing explicit `--context-ref`,
    explicit request-body `context_refs`, and ambient `AQUARIUM_CONTEXT`.
17. **MCP tool results (R3-17), resolved.** A tool result shown to a model
    counts as forwarding under D11 and §7.6. Dolgorae omits `context_refs`
    from model-facing MCP session snapshots. See Dolgorae ADR-003 §4 at
    the K1 commit pinned in [Initiatives §10.1](../initiatives/README.md#101-init-01-cockpit-foundation).

## Appendix A: Decision record

Master's decisions, recorded as made. They are final for v1. D31–D39 were
made after an independent review of the ten registration commits and are
applied in this text. D40–D46 organize the delivery of the work into
Initiatives. D47–D49 settle the step-up window, protected answers and requirement ownership. D50 adds Mac-local runtime opt-out controls for Dolgorae. D51 adds Interface Set v1 Rev 1.5.0 fields, amends D23 for post-`PANEL` operator-adopted digest pinning, and clarifies D49 for two-area preparation Epics. D52 resolves Haepari Q7's two-environment boundary (amending D14, D18 and D45), clarifies the §2.3 Haepari observer-read R1-40 mapping exception, and records `PATH` in §9 for Mulgae. D53–D55 (Revision 1.6.0, 2026-12-18) establish Gul Single-UI Ownership, Single External Gateway, standalone Gul Epic `E34` (`E34-T1`..`E34-T5`, outside Initiatives ahead of `INIT-07`), I6 v2 single-gateway Opaque-Sandbox delivery and `Aquarium-Origin` hygiene, and §10 remote Haeryong Draft reads/download/preview/publish/reject promotion. D56 (Revision 1.7.0, 2026-12-21) revises `INIT-07` pre-execution: accepts `Podway XREFS` (`v0.2.20`) pre-completion and consumes its `session.context` route in `E30` (`E30-T1`..`E30-T4`), adds §6.8 `context show` cadence and §7.7 scoped selection-time reverse by-ref resolution across the nine cockpit areas, closes §12 item 16 (`R5-11`), and locks Phase 2 Handoff rules for `Gaori CTXRF` (`R4-21`, `R1-27`/`R4-18`) and `Sorage EPIC-028` (`R1-28`, `R3-09`, list DTO `context_refs`, conditional `SVC-007` re-pin).

| ID | Date | Decision |
| --- | --- | --- |
| D1 | 2026-11-28 | A new Gaori ADR for live running state: terminal-only `status.json`, a separate `.running.json` marker with `flock` liveness; no ETA, daemon, heartbeat, ledger, recovery, reattach or marker cancel |
| D2 | 2026-11-28 | Gaori's read-only `--json` outputs move to the I4 envelope with errors on stdout and a `read_schemas` handshake; `gaori run --json` exit-code semantics stay |
| D3 | 2026-11-29 | I4 cutover is consumer-first: `read_schemas` first, then named consumers, then one cutover release with no dual-format producer release |
| D4 | 2026-11-29 | `--output-dir` Gaori runs are excluded from `aq:gaori:run` and from run-addressed reads; Gul does not show them |
| D5 | 2026-11-29 | Gaori's contract details enter I4 and I5: the shared `schema` key, non-echoing errors, a defined `retryable`, typed `config_not_found`, optional `source.sequence` and `page`, unknown-schema handling, local-only marking, opt-in `liveness`, `attempt_id`, `excerpt_sha256` verification, refs as non-redacted identifiers with a fixed cap, and one CLI-only `AQUARIUM_CONTEXT`. Its "explicit overrides ambient" is replaced by D10 |
| D6 | 2026-11-29 | The shared specification of I1–I7 lives in the Gul repository at `docs/aquarium-interfaces/`, versioned. Tools cite the interface version and the Gul commit |
| D7 | 2026-11-29 | Tools keep and declare their native closed envelopes; Gul maps each. The Aquarium envelope is an optional profile. D3 applies only to a tool that migrates existing output; a tool with its own versioning mechanism uses it |
| D8 | 2026-11-29 | Error metadata is a static per-code table in the manifest or handshake. Gul never forwards `message`, `details` or `recovery` across the remote boundary. `message_key` is optional and additive |
| D9 | 2026-11-29 | I2 headers are advisory: tools record them, absent headers mean a local host, and Gul alone enforces origin and step-up. Header values are bounded |
| D10 | 2026-11-29 | Ref merge: explicit refs first, then ambient refs, de-duplicated; ambient overflow and invalid ambient refs are dropped with one diagnostic. Made exact by D25 |
| D11 | 2026-11-29 | Context refs never enter an idempotency key, deduplication digest, content or source identity digest, or a model prompt. On replay the first recorded value wins |
| D12 | 2026-11-29 | The project ref is `aq:git:repo:<sha256>` over the canonical absolute path of the Git common directory, computed identically by every tool, with an optional `aq:git:worktree:<sha256>`. Raw paths are never refs |
| D13 | 2026-11-29 | Only short-lived CLI invocations read `AQUARIUM_CONTEXT`. MCP servers and daemons never do; a server that spawns CLI children strips it. Launchers always set or remove it. MCP-started work carries refs only through explicit `context_refs` |
| D14 | 2026-11-29 | Gul registers one instance per tool in the first release, by explicit root or socket and a pinned identity. The Haepari installation stays open |
| D15 | 2026-11-29 | Sorage and Haeryong ship an additive service-profile Epic first. Web UI retirement is a separate later Epic gated on Gul parity. The Haeryong Companion is frozen now and retired with Haeryong's UI |
| D16 | 2026-11-29 | First-release remote scope: Haepari, Mulgae, Gaori and Podway are read-only in Gul; Sorage and Haeryong expose the sets they proposed; destructive operations need Gul step-up |
| D17 | 2026-11-29 | Plan registration follows each repository's rules: Epics `Planned`, or `Blocked` naming the gate. ADR bodies, requirements and current-behavior documents belong to each Epic's first Task. One registration commit per project; a commit that registers several Epics uses `Aquarium-Epic: none`. No push |
| D18 | 2026-11-29 | Every tool's Phase 1 recommendations are approved as proposed. Among them: Sorage registers its revise JSON-`path` defect as a standalone correction Task, fixed under separate authorization, and allocates its service-profile Epic to v0.1.7 and its Web UI retirement to v0.2.0; Haeryong orders EPIC-013, its cockpit service profile, EPIC-012, then retirement; Dolgorae runs its correlation Epic before EPIC-028; Mulgae starts after EPIC-020 acceptance; Podway keeps exact-manifest Store refusal and retires its Web UI candidate. Haepari's installation question stays open |
| D19 | 2026-11-29 | Every plan-registration commit carries `Release-note: intentional no-note` |
| D20 | 2026-11-29 | No plan-registration commit carries a `Co-Authored-By` trailer, Gul's included |
| D21 | 2026-11-29 | Haeryong leaves its EPIC-012 files untouched in this round. The order EPIC-013, EPIC-014, EPIC-012, EPIC-015 lives in Haeryong's roadmap and reaches EPIC-012 when that branch is rebased onto EPIC-013 |
| D22 | 2026-11-29 | Haepari keeps real-VM qualification in its TASK-051 |
| D23 | 2026-11-29 | Gul's Podway observation may start before Podway's `PANEL`. Gul pins the exact contract manifest digest from `podway version --json --identity` and obeys Podway's proposed polling limits. `PANEL`'s handshake replaces the pin when it ships |
| D24 | 2026-11-29 | Gul's first cockpit Task first rebaselines Gul's canonical documents to the current Dolgorae v2 state, including the disposition of `EPIC-GUL-V2-001` and `EPIC-GUL-V2-002`, and then adopts the cockpit. The release-readiness scope rule belongs to the same Task |
| D25 | 2026-11-29 | Invalid ambient refs: an unparseable variable, or `v` other than 1, is ignored as a whole; each invalid ambient ref is dropped individually; one diagnostic. No whole-set alternative |
| D26 | 2026-11-29 | Sanho and Gaebokchi are being consulted. Their rows stay provisional until their replies are folded in. Closed by D27 and D28 |
| D27 | 2026-11-29 | Sanho registers EPIC-004 (TASK-012 to TASK-016) as Planned. Gul may start on Sanho v0.2.10 output. Sanho's handshake is a new selector, `sanho version --contract --json`. Gul never calls `--refresh` in the first release. Gul pins Sanho by a lower bound only, `>= v0.2.10`. Sanho records no context refs |
| D28 | 2026-11-29 | Gaebokchi's `version --json` gains `read_schemas` and `errors`, amending its REQ-051. Rows gain `period` and `reset_at`. Gaebokchi keeps no cache; Gul keeps the last snapshot in memory and refreshes only on an explicit user action. A remote refresh is allowed, single-flight and at least 5 minutes apart. The alias is shown escaped. No offline `targets --json` now. Gaebokchi registers EPIC-016 as NOT STARTED |
| D29 | 2026-11-29 | I4 amendments: the `read_with_effect` class and effects on `read_schemas` entries, with declared network flags; the side-effect rule narrowed to "no change to user-visible or authoritative state", with declared cache and lock effects; success documents with a non-zero exit where the mapping says so; declared environment passthrough; SIGTERM with at least 3 seconds of grace before SIGKILL, and single-flight for effect reads; a working-directory target mode at the exact worktree root; a handshake argv registrable in I7; identity pins that may be ranges, open-ended lower bounds included |
| D30 | 2026-11-29 | Sanho and Gaebokchi register their plans in the same round as the other tools |
| D31 | 2026-11-29 | The independent review is applied by amending every registration commit. A finding that shows the committed specification or plan to be wrong, self-contradictory, unsafe or against a decision is fixed in the amend. A real gap that an Epic's first contract Task settles is recorded in the owning dossier. Each project keeps one registration commit |
| D32 | 2026-11-29 | Dolgorae exception to I7 and §5.1: Gul keeps its existing Dolgorae integration, namely executable discovery, starting `dolgorae serve` when it is absent, and the built-in v2 client with its current operations. Dolgorae's describe and manifest Epic (EPIC-037) stays optional. Gul still never terminates `dolgorae serve` |
| D33 | 2026-11-29 | Tool-performed administration. D16 stands. The lifecycle rule narrows to "Gul never manages another tool's processes": it never spawns, signals, kills or supervises them and uses no LaunchAgents. Gul may forward a user-confirmed, stepped-up, Mac-local `admin_config` request that the tool carries out through its own API, such as Sorage runtime reload or restart, or a Haeryong configuration commit. D32 is the only exception to process management |
| D34 | 2026-11-29 | Sanho v0.2.10 reads: until Sanho TASK-015 makes reads poll-safe, Gul reads Sanho `status`, and any other read that touches the registry, only on an explicit user request and never polls those reads in the background. Background polling opens once TASK-015 ships |
| D35 | 2026-11-29 | K8 minimum chain: Gul E26 starts only after Dolgorae EPIC-036, Podway XREFS, Gaori CTXRF and Mulgae TASK-114 have all been delivered |
| D36 | 2026-11-29 | Grok conventional zero: the Gaebokchi mapping documents Grok's `ok` with 0% for an omitted percentage as a known native exception. Gul labels it "not a measurement" and does not show a measured 0%. Gaebokchi adds no provenance field, and its EPIC-016 is unchanged on this point |
| D37 | 2026-11-29 | Mulgae lock attribution bound: Mulgae accepts at most 14 explicit review refs, reserving two slots for the project ref and the run ref, and rejects more. Haepari's 16-ref limit is unchanged |
| D38 | 2026-11-29 | Podway splits its shared PANEL and XREFS dossier into one dossier per Epic, so that neither needs a release target now |
| D39 | 2026-11-29 | Haeryong's assembled gate run against a real Gul shell moves out of EPIC-014 and becomes the first step of Haeryong's EPIC-015, which is already gated on Gul parity. It runs against Gul's E21 build and pairs with Gul's E21-T6. EPIC-014 closes on Haeryong's own deliverables, and Gul's gate K3 opens when EPIC-014 is delivered. D45 later moves the gate to INIT-08 against the Gul release and ends the pairing with E21-T6 |
| D40 | 2026-11-29 | Initiatives live in Gul at `docs/initiatives/`: an index (`README.md`) with the model, rules and registry, plus one file per Initiative. An Initiative groups Epics of several repositories, defines the capability it delivers and how that capability is verified, and Gul manages every Initiative |
| D41 | 2026-11-29 | Only Gul records Initiatives. Tool repositories are not changed; Gul's Initiative files reference their Epic and Task IDs. When a member Epic starts in a tool repository, the Gul coordinator sends that repository a Sorage Handoff with the Initiative context |
| D42 | 2026-11-29 | Each Initiative's integration acceptance is a registered Gul Task, the last Task of the Initiative's closing Gul integration and verification Epic (D46). It runs a cross-project scenario against pinned real tool builds (exact versions or commits) in isolated homes, never on real user state, and its evidence stays in Gul |
| D43 | 2026-11-29 | Gul's Epic execution order follows Initiative order. The cockpit Epics are numbered in that order, E18 → E19 → … → E33, and each number is first allocated by this registration (revised by Master's correction of the same day: the earlier rule kept the area Epic IDs and reordered them) |
| D44 | 2026-11-29 | Linear execution (revised). One Initiative is active at a time, and Initiatives run in order. An Initiative completes only when all its member Epics are complete and its acceptance Task has passed; there is no partial "capability accepted" state. Within an Initiative, Epics run whole and in the listed order; tool Epics in different repositories that do not depend on each other may overlap if Master chooses. While an Initiative's tool Epics run, Gul has no active cockpit Epic. Repositories with no member Epic in the active Initiative may do other, unrelated work at Master's direction |
| D45 | 2026-11-29 | The Initiative set and order (revised to the D46 shape; each Gul integration Epic ends with the acceptance): INIT-01 Cockpit foundation (Gul E18; Dolgorae EPIC-036; Gul E19), INIT-02 Library (Gul E20; Haeryong EPIC-014; Gul E21), INIT-03 Workflows and Checks (Gul E22; Podway PANEL, Gaori LIVEM and OBSRV, and the Aquarium plugin dual-read update Epic that gates Gaori's cutover; Gul E23), INIT-04 Docs sync and Usage (Gul E24; Sanho EPIC-004, Gaebokchi EPIC-016; Gul E25), INIT-05 Resources and Reviews (Gul E26; Haepari EPIC-011, Mulgae EPIC-021, Mulgae EPIC-022; Gul E27, gated also on Master's Haepari installation decision), INIT-06 Handoffs and Memos (Gul E28; Sorage EPIC-026, entered after Sorage TASK-176; Gul E29), INIT-07 Cross-tool correlation (Gul E30; Podway XREFS, Gaori CTXRF, Sorage EPIC-028; Gul E31), INIT-08 Web UI retirement (Gul E32, which ends with the Gul release; Haeryong EPIC-015, whose TASK-015-05 renderer gate runs inside it against that release, and Sorage EPIC-027; Gul E33). Sorage TASK-176 and Dolgorae EPIC-037 belong to no Initiative. The deferred question R2-05/R3-05 is recorded in INIT-08 |
| D46 | 2026-11-29 | Initiatives order only whole Epics and gate only on whole-Epic completion. Each feature Initiative is a package: an optional Gul preparation Epic, then tool Epics, then a Gul integration and verification Epic whose last Task is the Initiative acceptance. A preparation Epic is omitted where Gul has nothing meaningful to prepare; one integration Epic may integrate and verify several tools' Epics together; an alternating sequence such as tool, Gul, tool, Gul is allowed inside one Initiative when it catches problems earlier. Every Initiative ends with a Gul integration and verification Epic. D23, D27 and D28 early starts are realized as Gul preparation work |
| D47 | 2026-12-02 | Step-up is valid for five minutes. Its clock is injectable by tests to check the expiry boundary |
| D48 | 2026-12-02 | Gul checks valid step-up before dispatching a remote Dolgorae `protected` interaction answer. It refuses missing or expired step-up. Mac-local answers follow existing policy |
| D49 | 2026-12-02 | After rebaselining shipped v2, E18-T1 owns the shared bridge, detailed E18/E19 requirements and transfer of the four existing Podway rows to E22-T1..T4. Each E20–E33 Epic's first Task owns its detailed area requirements and contract changes |
| D50 | 2026-12-02 | Dolgorae runtime opt-out: D32 remains the default when enabled (`dolgorae_enabled=true`, `dolgorae_auto_start=true`), and Gul still never terminates `dolgorae serve`. The Mac desktop shell exposes live-applied `dolgorae_enabled` and `dolgorae_auto_start` host controls. Disabling Dolgorae skips executable discovery, auto-start and health polling and fails closed on Dolgorae session RPCs; Dolgorae absence or disablement never blocks initial setup, Workspace browsing and registration, local Workspace views or any other registered cockpit tool |
| D51 | 2026-12-05 | Interface Set v1 Rev 1.5.0, D23 post-`PANEL` pin amendment and two-area preparation ownership: adds closed additive I4 `read_schemas[]` fields `target`, `route` and `variants` with `(route, command)` uniqueness, non-empty `variants` (preserving `schemas` + informational `selector` with `declared ∩ registered` intersection for Rev 1.0–1.4 compatibility while forbidding `selector` with single `schema`), normalized string, integer or `null` `selector_value` matching, `declared ∩ registered` schema intersection, fixed neutral non-repo `cwd` for `target: "none"`, and required-read completeness fail-closed checks. Amends D23's closing sentence: once `PANEL` ships, `podway version --json --read-schemas` replaces the hardcoded interim read set (retaining exact-pin interim fallback only for a recognized pre-`PANEL` `v0.2.19` identity via two-step `--identity` probing), while Gul continues to retain an operator-adopted `contract_manifest_digest` pin verified against both `--identity` and `--read-schemas` (updated via Settings UI's operator-confirmed digest-adoption flow under DF-057). Clarifies D49 for two-area preparation Epics such as E22: the first Task of each area owns that area's detailed requirements and contract adoption (`E22-T1` for Workflows/Podway and shared Rev 1.5.0 contracts; `E22-T5` for Checks/Gaori) |
| D52 | 2026-12-09 | Interface Set v1 Rev 1.5.1, Haepari Q7 two-environment resolution, §2.3 R1-40 observer-read mapping, and §9 Mulgae `PATH`: amends D14, D18 and D45 to close Haepari Q7 (specification item 1). In production `Gul.app`, the operator registers the system-installed Haepari used across local development (`state root` and pinned `installation_id`) in Settings for read-only observation (D14, no hardcoded path); upgrading or restarting the system Haepari controller stays outside both Haepari `EPIC-011` and Gul (D33) under separate Master authorization. All development, automated testing, qualification and acceptance runs (every `E26` and `E27` run, including real Mulgae runs setting `HAEPARI_HOME` to the isolated root) use isolated temporary Haepari installations exclusively and never connect to, query, or mutate the shared system installation (read-only metadata snapshots for protected-tree checks remain permitted). Clarifies §2.3 Haepari mapping for R1-40: when an observer read operation's manifest error table declares `action_class: "unavailable"`, Gul maps native `retry: "reconcile"` to class `unavailable` (`retryable: false`) by action class rather than rejecting classification. Records `PATH` in §9 for Mulgae under existing D29 declared environment passthrough |
| D53 | 2026-12-18 | Gul Single-UI Ownership, Single External Gateway, standalone Gul Epic `E34` (`E34-T1`..`E34-T5`), D45/D49 amendments, and `INIT-08` update: Gul owns its unified design system and all 9 Aquarium tool UIs natively (including Haeryong Library, Published Reader, Local/Remote Draft Reader, and upcoming `EPIC-012` Wiki Manager), retiring `vendor/haeryong-k2` / `frontend/consumable` and closing specification item 11 (`R2-05`/`R3-05`, zero `EPIC-015` screen-source handover). Only Gul exposes an external port (Tailscale Serve); Haeryong and all sibling tools run Mac-local only (`network.remote_enabled: false`). Amends D43 and D45 while preserving the eight-Initiative registry (`INIT-01`..`INIT-08`) and all existing permanent IDs (`E18`..`E33`): registers one standalone Gul Epic **`E34`** (`E34-T1`..`E34-T5`, outside every Initiative under D45) between Completed `INIT-06` (`E29`) and Planned `INIT-07` (`E30`), while Haeryong executes `EPIC-017` (Completed `ff385c1`) and `EPIC-018` independently offline outside Initiatives (zero D44 conflict because no Initiative is active). Within `E34`, `K10`-independent Tasks `E34-T1`..`E34-T3` may execute ahead of Gate K10; `E34-T4` requires whole-Epic Gate K10 (`Haeryong EPIC-017` + `EPIC-018` Completed) before entry, and no other Gul Epic may interleave while `E34` is open. Extends D49 requirement/ADR/architecture ownership to `E34` (`E34-T1` for external access/diagnostics/errors and `E34` baseline; `E34-T2` for design system; `E34-T4` for Gate K10 I6 v2 contract and `REQ-COCKPIT-014`/`015` updates). Amends `INIT-08` (`E32-T1` and Gate `K8`) so `EPIC-012` delivers backend API/CLI/schema/manifest only and `E32-T1` builds Gul's native Wiki Manager UI |
| D54 | 2026-12-18 | **I6 v2** (§1.3 breaking I6 cutover gated on K10, while I1–I5 and I7 stay `v1`): single-gateway Opaque-Sandbox rendering, `Aquarium-Origin` & proxy response hygiene, and `libraryPort` (`17425`) Branch A/B disposition. Replaces I6 v1 per-version multi-origin `content_origins` / `origin_bindings.remote` / `/__haeryong/handoff` form-POST with Gul's HTTPS streaming reverse proxy (`/r/{token}/...`, `/rd/{token}/...`, `/__haeryong/loader.js`), verifying live UDS peer UID and registration binding, stripping `Cookie`/`Authorization`/`Aquarium-*`/`X-Gul-*`/`X-Forwarded-*` upstream, reconstructing trusted `Aquarium-Shell-Origin`, emitting `Aquarium-Origin` once (`principal-end` omits `Aquarium-Origin: remote`), enforcing a strict response-header allowlist (blocking `Set-Cookie`/`Location`/`Refresh`/redirects) plus `CSP: sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self'`, `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `Sec-Fetch-Dest: document` top-level deflection, and `ViewerChannel` v3 (`event.origin === "null"`, `session_proof`, nonce/generation, `N1` nested relative iframes, trusted-parent logical new-tab with stripped capability tokens, 5-case lease recovery separating recoverable vs permanently unrecoverable `session_id`). Admits Haeryong's optional strict `Aquarium-Origin` validation (`400`) and generic `!op.Remote` refusal (`403`) under §4.1. Directs `E34-T4` to resolve the macOS `WKWebView` spike into Branch A (unified `https://127.0.0.1:<port>`, retiring `17425`/`X-Gul-Library-Grant`) or Branch B (mounting `/r/`, `/rd/`, `/__haeryong/loader.js` directly on `http://127.0.0.1:17425` with same-origin `frame-ancestors 'self'`, grant-stripped subframes, and updated `library_darwin.m` subframe policy) |
| D55 | 2026-12-18 | §10 Haeryong Remote Draft policy promotion: admits Draft reads (list/detail/files/history/linked jobs via §11 allowlist DTOs), Draft candidate file attachment downloads (`get-drafts-id-file`, `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, zero inline HTML), Draft render sessions (`/rd/{token}/...` open/renew/close), `POST /api/v1/drafts/{id}/publish`, and dedicated `POST /api/v1/drafts/{id}/reject` (`class: "action"`, `remote: true`, `If-Match` + `Idempotency-Key`, closed `{}` body) on `remote` origin under D16/§10. Keeps candidate replace (`PATCH /api/v1/drafts/{id}`), `uploads*`, `imports`, all `admin_config` (`configuration/plans`, `/commit`, `shell_origins`), `providers`, and `session revoke` strictly Mac-local (`remote: false`) |
| D56 | 2026-12-21 | Interface Set v1 Rev 1.7.0 and `INIT-07` pre-execution plan alignment: (1) **Delivered `Podway v0.2.20` intake & `E30` four-Task split (`E30-T1`..`E30-T4`):** accepts `Podway XREFS` (`ADR-0046`, closed `cba95690` under Master's `2026-12-07` delegated Podway envelope, released in `Podway v0.2.20` `d3237774` post-`DIRWS` `83a52a01` Store generation `18`, tag `contract_manifest_digest` `sha256:313a71b0c85195731a364ec61b7ebc2477d6a6568a439cc8391633e979d22804`) as an approved exception to Initiative Rules 2 and 7 (no start Handoff sent), splits `E30` into `E30-T1`..`E30-T4` (graph core & isolated packets; 5-producer intake + fixtures; cross-link & filter views; isolated live `E30` qualification), and consumes real delivered refs from Dolgorae (`v0.2.0` `2e5235a3`), Podway (`v0.2.20` 36th I4 read row `route: "session.context"` / `podway context show --json` -> `podway.session-context-result/v1` in `podway.output/v4`, Store `<= 16` refusal check; Git-backed Gul Workspaces stay on `podway.workspace/v1`–`v3` while standalone non-Git `v4` directories remain outside Gul Workspace scope), Mulgae (`EPIC-021`/`EPIC-022`), Haeryong (Gate K10 `EPIC-017`/`EPIC-018` document/version/capability `context_refs` projection and Documents/Jobs `?context_ref=` filter), and Haepari (`v0.1.2` `EPIC-011` `jobs.list`/`inspect`/`locks.list` `attribution=1`), plus Sanho (`d3dca298`) `application_commit` joins and reusable Gaori/Sorage fixtures, leaving only `Gaori CTXRF` and `Sorage EPIC-028` to close Gate K7 for `E31-T1`; (2) **Nine-area correlation scope, 1-hop edges & bounded selection-time reverse lookup:** bidirectional 1-hop `context_refs` links span seven areas — Sessions (Dolgorae), Library (Haeryong document, version, job reads; Draft read DTOs expose no `context_refs` so Drafts join via originating job or published version), Workflows (Podway), Checks (Gaori), Reviews (Mulgae), Resources (Haepari clickable public refs in `resources-view.tsx`, while `aq:haepari:lock-request:*` handle refs are withheld from all local and remote browsers by `publicContextRefs` under §11 and used only in Gul's Go core for graph joins), and Handoffs & Memos (Sorage list + detail DTOs) — while Channels (`E29-T2`) resolves `aq:sorage:channel:<uuid>` target-only (`aq:sorage:exchange:<uuid>` has no HTTP/Gul surface), Docs Sync (Sanho) joins `aq:git:commit:<sha>` via `log --json` `entries[].source.application_commit`, and Usage (Gaebokchi) is excluded; Gul runs zero timer-driven background collection on inactive areas and, on record selection (or §7.2 anchor click), performs at most one Workspace/worktree-scoped reverse read per non-Podway inactive participating tool (server `context_ref` filter where available, or cached / §6.8-admitted first-page list read otherwise) plus at most four uncached Podway `context show` calls over the worktree's active session and first-page archived sessions (cached immutably per `(workspace.uuid, session)` under §6.8 concurrency limits) with zero §6.8 cadence violations; (3) **§12 Item 16 (`R5-11`) closed:** producer paired `skills/use-*` own tool-level `--context-ref` / `context_refs` guidance (`use-podway` in `v0.2.20`, `use-mulgae` in `EPIC-021`/`022`, `use-haeryong` `v1.4.1` in K10, `use-gaori` in `CTXRF-002`, `use-sorage` in `TASK-193`), while workflow-level `$aquarium:*` cross-tool propagation is owned by `irootkernel/aquarium` (not yet registered in Aquarium; Master registers it separately outside `INIT-07`); (4) **Phase 2 Handoff rules for `Gaori CTXRF` & `Sorage EPIC-028`:** pre-decides the `R4-21` storage outcome (`context_refs` in `status.json` outside the `status_hash` inputs and in `.running.json`, keeping `summary.json`/`summary_sha256` invariant) and the `R1-27`/`R4-18` rule (omitting `aq:gaori:run` when a `scoped.<run-id>.<command-id>` native id exceeds §7.1's 187-byte bound) that Gaori's `ADR-0026` records in `CTXRF-001` citing D56; clarifies §7.4–§7.5 I1 carriers (`R1-28`: Dolgorae session creation is the only write to which Gul itself attaches explicit `context_refs`; Dolgorae and Haeryong K10 merge valid `Aquarium-Context` after body refs within 16, while Sorage `EPIC-028` persists explicit JSON/multipart request fields only under `SVC-009` and keeps `Aquarium-Context` audit-only), specifies Sorage list-DTO `context_refs`, `R3-09` verbatim producer return with Gul's `publicContextRefs` as the single browser handle filter, and `skills/use-sorage` guidance, conditionally re-pins Sorage contract digests under `SVC-007` in `E31-T1` if `EPIC-028` changes contract bytes; (5) **Completed Initiative plan retirement (amending D40):** archives completed `INIT-01`..`INIT-06` records and promoted evidence links in `docs/initiatives/README.md` §10 and retires their standalone `INIT-01`..`INIT-06` plan files (`INIT-07` and `INIT-08` follow the same retirement rule upon completion) |

D11 stands for explicit refs as well: Podway accepted excluding them from its
request identity. The area order of Gul's cockpit Epics (replaced by the
Initiative order under D43) and the names this set chose (the `action_class` values, the idempotency modes, the field names,
`Host: localhost` on sockets, and Haepari under I1) were accepted with these
decisions.

Gul cockpit IDs in D35 and D39 predate the D43 numbering. D35's "K8" and
"Gul E26" are now gate K7 and E31, which name the chain as whole Epics:
Mulgae TASK-114 is part of Mulgae EPIC-021. D39's pairing of Haeryong's
assembled gate with Gul's E21-T6 and its "E21 build" are superseded: the gate
runs inside Haeryong EPIC-015 against the Gul release that E32 produces
(D45), and E21-T5 is the INIT-02 acceptance. References to E27 in earlier
drafts of D45 now read E32 and E33. The [Initiative index](../initiatives/README.md#8-earlier-task-ids)
maps every earlier Task ID.

Two rulings applied with D31–D39 change no decision and carry no number:

- **Dolgorae export slots.** The two reserved slots apply to the exported
  context only (§7.7).
- **Proposed ADRs at registration.** A repository whose own precedent
  registers Proposed ADR text may do so, marked Proposed (D17).

### Revision 1.1.0 (E18-T3)

R1-19 specifies the bundle frame and public digest vector (§9.1). R1-32
requires a server-side field allowlist for each remote read (§11). R1-34
requires readers to reject unknown policy keys (§1.3). The idempotency rule
in §5.2–§5.3 lets `local_only` entries omit `idempotency`. The
`handoff.content` example declares `idempotency: none`.

### Revision 1.2.0 (E18-T8)

R1-36 specifies marker-first capture, the wait wire pair, timeout behavior
and per-tool resync (§3.4). E27-T1 and Haepari TASK-049 own producer
verification.

### Revision 1.3.0 (E18-T9)

R1-26 specifies the 16-ref record limit, the 4,096-byte carrier limits,
ambient diagnostics and prefix export (§7.5). These rules follow the
Dolgorae context contract (§15.3 and §15.4).

### Revision 1.4.0 (D50)

D50 amends the D32 Dolgorae exception in §3.1 and §9 with Mac desktop
`dolgorae_enabled` and `dolgorae_auto_start` controls (both default `true`,
applied live) and guarantees that Dolgorae absence or disablement never blocks
initial setup, Workspace management or other registered cockpit tools. Gul
still never terminates `dolgorae serve`.

### Revision 1.5.0 (D51, INIT-03)

Adds closed optional fields `target`, `route` and `variants` to I4
`read_schemas[]` (§1.3, §6.4, §9). `target` (`none`, `worktree`, `repo`,
`project`) declares per-command targetability, invokes `"none"` reads in a
fixed neutral non-repository `cwd`, fails closed on a mismatch with the
tool's registered §9 target kind, and retains registered target-omission
fallbacks for pre-Rev-1.5.0 tools. Non-empty `variants` binds each closed
result schema to a normalized `string | integer | null` `selector_value`,
fails closed at registration when a required selector value has no matching
variant, and admits `declared ∩ registered` schemas at decode time; Rev
1.0–1.4 `schemas` + `selector` remains conforming (with `selector` treated
as informational and `declared ∩ registered` applied at decode time), while
`selector` with single `schema` is rejected. `route` carries a canonical
catalog identifier unique on `(route, command)` for catalog parity, read-ID
mapping and audit without widening policy. Consumers also fail closed as
`incompatible` when a handshake omits required area reads. D51 amends D23's
closing sentence so `PANEL`'s handshake replaces the hardcoded interim read
set via two-step `--identity` probing (keeping exact-pin interim fallback
only for a recognized pre-`PANEL` `v0.2.19` digest) while retaining an
operator-adopted `contract_manifest_digest` pin verified against both
`--identity` and `--read-schemas`. All three new `read_schemas[]` fields
are strictly additive under §1.3 and keep R1-34 closed policy validation
intact across `read_schemas[]` and `read_schemas[].variants[]`.

### Revision 1.5.1 (D52, INIT-05)

Clarification revision (patch bump under §1.3 because it closes an existing
open item and clarifies existing mappings without adding new wire fields or
breaking conforming v1 implementations). Amends D14, D18 and D45 (§9, §12
item 1) to close Haepari Q7 with an explicit two-environment separation:
production `Gul.app` registers the system-installed Haepari read-only in
Settings (`state root` and pinned `installation_id`, no hardcoded path), while
all development, testing, qualification and acceptance runs (every `E26` and
`E27` run, including real Mulgae runs setting `HAEPARI_HOME` to the isolated
root) use isolated temporary Haepari installations exclusively and never
connect to, query, or mutate the shared system installation (read-only
metadata snapshots for protected-tree comparisons remain permitted; upgrading
or restarting the system controller stays outside Haepari `EPIC-011` and Gul
under D33, requiring separate Master authorization). Clarifies §2.3 Haepari
mapping for R1-40 so observer read operations declaring
`action_class: "unavailable"` in the manifest error table map native
`retry: "reconcile"` to `unavailable` (`retryable: false`) by action class.
Records `PATH` in §9 for Mulgae under D29.

### Revision 1.6.0 (D53–D55, standalone Gul Epic `E34`)

Master decisions D53–D55 (2026-12-18) align the interface set with Haeryong
`EPIC-017` (`ADR-006`) and `EPIC-018` (Gate K10) while keeping I1–I5 and I7
unchanged and v1-compatible for all eight other tools:

- **D53 (Single-UI Ownership, Single External Gateway & Standalone `E34`):**
  Gul owns its unified design system and all nine Aquarium tool UIs natively,
  retiring `vendor/haeryong-k2` / `frontend/consumable` and closing §12 item 11
  (`R2-05`/`R3-05`). Only Gul exposes an external Tailscale Serve port; all
  sibling tools run Mac-local only (`network.remote_enabled: false`). Registers
  standalone Gul Epic `E34` (`E34-T1`..`E34-T5`, outside Initiatives under D45)
  between Completed `INIT-06` and Planned `INIT-07`, preserving `INIT-01`..
  `INIT-08` intact and amending `INIT-08` (`E32-T1`, Gate K8) for Gul-native
  `EPIC-012` Wiki Manager UI.
- **D54 (I6 v2 Opaque-Sandbox Reverse Proxy & `Aquarium-Origin` Hygiene):**
  Advances I6 to **I6 v2** under §1.3 (breaking K2 I6 v1; gated on Gate K10 in
  `E34-T4`) with Gul's HTTPS streaming reverse proxy (`/r/{token}/...`,
  `/rd/{token}/...`, `/__haeryong/loader.js`), live UDS peer-UID/binding
  verification, upstream stripping of cookies/auth/`Aquarium-*` headers,
  trusted `Aquarium-Shell-Origin` reconstruction, single `Aquarium-Origin`
  emission (`principal-end` omitting `Aquarium-Origin: remote`), strict
  response-header allowlist blocking `Set-Cookie`/`Location`/`Refresh`/
  redirects, dual opaque-sandbox isolation (`origin === "null"`), top-level
  `Sec-Fetch-Dest: document` deflection, `ViewerChannel` v3 (`session_proof`,
  nonce/generation, `N1` nested relative iframes, logical new tabs, 5-case
  lease recovery), optional Haeryong `400`/`403` enforcement under §4.1, and
  the `E34-T4` `WKWebView` Branch A/B disposition for `libraryPort` (`17425`).
- **D55 (§10 Remote Draft Promotion):** Admits Draft reads (list/detail/files/
  history/linked jobs via §11 allowlist DTOs), Draft candidate file attachment
  downloads (`get-drafts-id-file`, `Content-Disposition: attachment`,
  `X-Content-Type-Options: nosniff`), Draft render sessions (`/rd/`),
  `POST /api/v1/drafts/{id}/publish`, and `POST /api/v1/drafts/{id}/reject`
  (`If-Match` + `Idempotency-Key`, closed `{}` body) on `remote` origin, while
  keeping `PATCH /api/v1/drafts/{id}`, `uploads*`, `imports`, `admin_config`,
  `providers`, and `session revoke` strictly Mac-local (`remote: false`).

### Revision 1.7.0 (D56, `INIT-07` pre-execution plan review)

Master decision D56 (2026-12-21; minor revision bump under §1.3 for additive
§6.8 and §7.7 rules) aligns `INIT-07` (`E30`/`E31`, Gate K7) and §6–§7/§12 with
the delivered post-`E34` codebase and sibling tool repositories while keeping
I1–I5 and I7 at v1 and I6 at v2:

- **Delivered `Podway v0.2.20` (`XREFS`), §6.8 `context show` cadence & 5-producer
  live `E30` (`E30-T1`..`E30-T4`):** Accepts `Podway XREFS` (`ADR-0046`,
  `cba95690`, released in `Podway v0.2.20` `d3237774` at Store generation `18`
  post-`DIRWS` `83a52a01`) as an exception to Initiative Rules 2 and 7, adds
  on-demand immutable-cache cadence for I4 `route: "session.context"` (`podway
  context show [--session <UUID> [--archived]] --json` ->
  `podway.session-context-result/v1`) in §6.8, and pairs it in `E30` with
  delivered Dolgorae `v0.2.0` (`2e5235a3`), Mulgae `EPIC-021`/`EPIC-022`,
  Haeryong Gate K10 `EPIC-017`/`EPIC-018`, Haepari `v0.1.2` `EPIC-011`, and
  Sanho `EPIC-004` (`d3dca298`), leaving only `Gaori CTXRF` and `Sorage
  EPIC-028` open in Gate K7.
- **Nine-area correlation rules, 1-hop edges & bounded selection-time reverse
  lookup (§7.7–§7.8):** Defines 1-hop bidirectional `context_refs` navigation
  across seven areas, Workspace/worktree-scoped on-demand reverse resolution
  (at most one read per non-Podway inactive participating tool per selection,
  at most four uncached Podway `context show` calls over active and first-page
  archived sessions, anchor click counted as one selection, zero timer-driven
  background collection on inactive areas, zero §6.8 cadence violations), browser-wide omission of `aq:haepari:lock-request:*` handles
  (used only in Gul's Go core), Haeryong Documents/Jobs `?context_ref=` filter
  scope and Draft read-DTO ref omission, Sorage list+detail Handoff/Memo refs
  and target-only `aq:sorage:channel:<uuid>` resolution, Sanho
  `entries[].source.application_commit` joins, and Gaebokchi exclusion.
- **§12 Item 16 (`R5-11`) closure & I1/Gaori/Sorage clarifications (`R1-28`,
  `R4-21`, `R1-27`/`R4-18`, `R3-09`, `SVC-007`):** Records paired
  `skills/use-*` ownership (`use-podway`, `use-mulgae`, `use-haeryong`,
  `use-gaori`, `use-sorage`) alongside separate unregistered `irootkernel/aquarium`
  workflow propagation ownership; distinguishes body-first header-merging I1
  services (Dolgorae, Haeryong K10) from explicit-field-only services (Sorage
  JSON/multipart under `SVC-009`, Haepari); keeps Gaori `summary.json` /
  `summary_sha256` invariant by storing refs in `status.json` outside the
  `status_hash` inputs and in `.running.json`; and documents Gaori's >187-byte
  scoped native-id omission under §7.1.
- **Completed Initiative plan-file retirement (amending D40):** Retires
  completed standalone plan files `docs/initiatives/INIT-01`..`INIT-06` after
  archiving their acceptance commits, promoted evidence links, Handoff IDs,
  and settled §7 decisions in `docs/initiatives/README.md` §10.

## Appendix B: Changes from the direction draft

Each row names a change folded into this document and where it landed.

| Source | Change | Section |
| --- | --- | --- |
| All tools, D7 | Native envelopes declared and mapped; Aquarium envelope optional | §2.1–§2.3 |
| Sorage, Haeryong, Dolgorae, Podway, D8 | Static per-code error tables; `action_class` out of the body; no native error text across the remote boundary; `message_key` optional | §2.4 |
| Sorage | Per-code `retryable`: conflicts are never retried unchanged | §2.4 |
| Haepari | Tri-state `retry` mapped; class `reconcile` | §2.3, §2.4 |
| Podway | Code case not fixed; optional untrusted `message` and `details`; stale page token restarts paging | §2.2, §2.4, §6.2 |
| Gaori A2 | `tool_version` is opaque and may carry one leading `v` | §2.5 |
| Gaori A3 | Pre-existing document schema identifiers stay inside `data` | §2.2 |
| Sorage, Haepari | Same-UID guarantee by path permissions where peer credentials are unavailable; `Host` on sockets | §3.1 |
| Sorage, Haeryong | `loopback-credential` fallback and interim transport | §3.1 |
| Haepari | Tool protocol headers; NDJSON streams; `wait` change marker; inert optional profile | §3.1, §3.2, §3.4 |
| Dolgorae | Resource-scoped streams; idempotency per operation; describe names the envelope | §3.2–§3.4 |
| Haeryong | Contract kind other than OpenAPI; bounds apply to JSON lists only; streaming proxy with header pass-through; cursors valid for one epoch | §3.2–§3.4 |
| Sorage | `poll` mode with a change marker | §3.4 |
| Dolgorae | Gul sets download headers on its own origin | §3.5 |
| Haeryong, Dolgorae, Haepari, D9 | I2 advisory; header bounds; absent headers mean a local host | §4.1, §4.2 |
| Haeryong | `Aquarium-Shell-Origin`; principal-ended rule; `Aquarium-Passive-Read` on `GET` and `HEAD` only | §4.2, §4.3 |
| Sorage | `Aquarium-Actor` never replaces the tool's actor; no passive read on `read_with_effect`; request id logged beside the tool's own | §4.2 |
| Dolgorae | `operationId` as the operation id; manifest derived from contract extensions; state-dependent step-up stays in Gul | §5.1, §5.4 |
| Sorage, Haeryong | Idempotency modes; outcome lookup | §5.3 |
| Sorage | Named preconditions; `actor`; per-shape entries; `first-fetch` and `read-receipt` | §5.2 |
| Haepari | Class never inferred from the method; `active-probe`; `blocking` | §5.2 |
| Haeryong | `requires`; cost marker; two-step plan and commit; body mode; header allowlists | §5.2, §5.5 |
| Podway | Target-less handshake; several schemas per command with a selector; contract manifest digest; in-document paging; per-target incompatibility | §6.1, §6.2, §6.4, §6.6 |
| Mulgae | `--project-root`; additive `--output aquarium-json`; `source.revision` as a native identity; optional `stale`; non-authoritative rows; `omitted_count` shown | §2.3, §6.1, §6.2, §6.6 |
| Gaori A4 | `generated_at` and `source.observed_at` optional | §6.2 |
| Gaori A5 | Remote eligibility per flag; fixed argv allowlist | §6.5 |
| Gaori A6, D3 | Consumer dual-read; one producer format per release | §6.7 |
| Gaori (Q2) | `read_schemas` lists exactly the enveloped commands of that binary | §6.4 |
| Gaori A1 | Tool-internal: Gaori's running-state ADR amends ADR-0012 and ADR-0020 only | Appendix A, D1 |
| Podway, Mulgae | Polling cadence limits | §6.8 |
| Podway, D23 | Exact contract pin and registered read set until the handshake ships | §2.4, §6.4, §6.5, §9 |
| Podway, Gaori A7 | Published ref regular expression; native-id charset `[A-Za-z0-9._-]` | §7.1 |
| Haepari, Mulgae, D12 | Project ref with an exact canonicalization rule; opaque project identity allowed | §7.3 |
| Dolgorae, Gaori, Mulgae, Sorage, D13 | Ambient rules: CLI only; launchers set or remove; servers strip | §7.4 |
| Gaori, Dolgorae, D10, D25 | Merge order; ambient validation per ref, which settles Gaori A8 | §7.5 |
| Podway | `warnings[]` as the ambient diagnostic | §7.5 |
| Haepari, Mulgae, Podway, D11 | Identity exclusion; first recorded value wins; never to a model provider | §7.6 |
| Podway | Link direction; refs only at `start`; commit by caller-passed anchor | §7.7 |
| Dolgorae | Sessions as primary records; one self per record; `root-session` as a relation; unresolvable refs are normal; nested launch | §7.4, §7.7 |
| Mulgae | Lineage returned by the owning tool | §7.7 |
| Haeryong | Refs outside the payload digest; `git_commit` as a list; deep links are not refs | §7.7 |
| All tools | Native ref forms | §7.8 |
| Haeryong | I6 v1 (K2, retired post-K10 by I6 v2 under D54): viewer protocol v1; `content_origins`; shell-origin registration; fixed loopback origin; render-session open is an action; per-version remote reading | §8 (v1 historical) |
| Haeryong, D53–D55 | I6 v2 (post-K10, Rev 1.6.0): single-gateway HTTPS opaque-sandbox reverse proxy (`/r/`, `/rd/`, `/__haeryong/loader.js`); strict request/response header allowlists and no upstream redirect following; `ViewerChannel` v3 (`origin === "null"`, `session_proof`, `N1` nested iframes, 5-case lease recovery); Branch A/B `17425` disposition; `Aquarium-Origin` hygiene; §10 remote Draft reads, attachment download, `/rd/`, publish, and `POST .../reject` | §1.3, §4.1, §8, §10, §12 |
| Sorage, Mulgae | No tool HTML on Gul's origin; provider text inert | §3.5, §8.1, §11 |
| Dolgorae, Haepari, Haeryong, Podway, Mulgae, Sorage, D14 | Per-tool registration fields; one instance per tool | §9 |
| Sanho, D27, D29 | Bare-document mapping and error table; working-directory target; handshake argv; `network_flags` and `local_effects`; narrowed side-effect rule; validity flags; cadence and `GIT_OPTIONAL_LOCKS=0`; lower-bound pin; no refs; application-commit join key | §2.3, §2.4, §6.1, §6.3, §6.4, §6.8, §7.7, §7.8, §9 |
| Gaebokchi, D28, D29 | Usage-snapshot mapping; exit-keyed table and success documents with a non-zero exit; `read_with_effect` reads with `provider-network`; declared environment; SIGTERM grace and single-flight; explicit refresh with an in-memory snapshot; `AQUARIUM_CONTEXT` removed for provider programs; alias wording | §2.3, §2.4, §5.2, §6.1, §6.2, §6.4, §6.6, §6.8, §7.4, §9–§11 |
| Sorage, Haeryong, D16 | First-release remote sets | §10 |
| Mulgae, Haepari, Podway, Gaori | Field sensitivity for remote display | §11 |
| Review, D32 | Dolgorae exception: discovery, start of `dolgorae serve`, and the built-in client without a manifest | §2.3, §3.1, §5.1, §9, §10 |
| Review, D33 | Lifecycle rule narrowed to process management; tool-performed `admin_config` forwarded from the Mac only | §3.1, §5.4, §9, §10 |
| Review, D34 | Sanho registry-opening reads on explicit request only until TASK-015 | §6.3, §6.4, §6.8, §9, §10 |
| Review, D36 | Grok conventional zero labelled "not a measurement" | §2.3, §6.3 |
| Review, D37 | Mulgae accepts at most 14 explicit review refs | §7.5 |
| Review, D39 | Haeryong's assembled gate moved to EPIC-015; Gul's gate on Haeryong (K3 at review, K2 after D43) opens on the completed EPIC-014 | Appendix A |
| Review (R1-03, R3-12) | Unique entry ids; `operation` names the shared `operationId`; `variant` bound to a request schema | §5.1, §5.2 |
| Review (R1-04) | The first-release remote scope is a ceiling that a manifest cannot widen | §5.1, §5.4, §10 |
| Review (R1-05, R5-04) | Podway `history item` kept `remote: false` in the interim read set | §6.4 |
| Review (R1-06, R5-01, R2-22) | Body and table agreement scoped to the Aquarium profile; Podway's native bit ignored; stale page token is `refresh` | §2.4 |
| Review (R1-07, R4-05) | Dual-read branches on the `schema` value, not its presence | §6.7 |
| Review (R1-08, R4-08) | Gaori refs keyed by worktree | §7.8 |
| Review (R1-10) | Dedicated client credential separated from the interim Haeryong owner bearer | §3.1 |
| Review (R1-20, R5-18) | Numeric order for version ranges | §2.5, §6.4, §9 |
| Review (R1-22) | Bounded-list guarantee scoped to the Aquarium profile; native windows shown as truncated | §6.3 |
| Review (R1-24) | Gaebokchi runner deadline registered, not computed | §6.8, §9 |
| Review (R1-25, R5-23) | Gaebokchi signal exits: document checked first; resolved rows keep their status | §2.3, §2.4 |
| Review (R1-29) | Staleness of non-authoritative rows by each tool's rule | §6.6 |
| Review (R1-38) | `source.revision` required on success documents only | §6.2 |
| Review (R1-02, R4-04) | Haepari event payloads projected to an allowlist before display | §11 |
| Review (R5-15) | Sanho object ids labelled by the repository their field names | §7.8 |
| Review (R3-16) | Dolgorae's two reserved slots apply to the export only | §7.7 |
| Review (R1-33, R1-35, R1-37, R1-42, R5-19, R5-25) | Unknown codes not shown verbatim; purpose of `remote: false` reads; Haepari stores caller-computed project refs; recorder list; Git capabilities for Sanho; Gaebokchi account labels | §1.2, §2.4, §6.5, §6.8, §7.3, §9, §11 |
| Review | Questions left to Master, with their owning first Tasks | §12 |
