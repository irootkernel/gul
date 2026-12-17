# INIT-06 Sorage Parity Record (Gul E29-T3)

## 1. Pinned Identities

| Field | Value |
| --- | --- |
| Schema | `gul.sorage-parity-record/v1` |
| Work Unit | `E29-T3` (`INIT-06`) |
| Gul Candidate Commit | `bdddc71cc99ce936cb0f79aa33656a5f62333bbb` |
| Gul Candidate Executable | `sha256:adb93230a8fefcc6d8a47cdb7726b616efd9d841f39d8e88c976efff00d6b6da` |
| Sorage Binary (`sorage-epic026`) | `sha256:1ee60019e3ecc781985eec30134c861ffb74d916eeed920fba0f1888dc86c2e1` (runtime `v0.1.6`, candidate `0b618df81d582d7a250f0e0065b1252dd816d101`, closeout `e6e8c312eab0a6a1e2418de982a38deeb0e0cb0e`) |
| Sorage OpenAPI 3.1 | `sha256:3e2aa9ae68f786d6859cb24ce8ea0a64914e5029e5bb82b0696ce6f8f7ff5c3e` |
| Sorage Operation Manifest | `sha256:81cd77c5fb7f7ee951e402bdc811617f009991447720c54148b55df979e84922` (`74` ops, `39` remote, `76` static errors) |
| Sorage Describe Golden | `sha256:6bdbf818ab2cbab7e89a4da9ff87e4b90d65522a7ee90aed686185cf343cafc6` |
| Pre-EPIC-026 Negative Pin (`sorage-v0.1.6`) | `sha256:31e2a3ec197b03ce4c3f99779cd271c7482d78e1e0da3169d3ffc074b595b228` |
| Master Item 14 Disposition | Option A (Master resolved 2026-12-16): Handoff compose & upload (WEB-007, WEB-008, WEB-019) retire CLI/MCP/agent-only via sorage send / MCP handoff_send; D16 unchanged. |

## 2. Retiring Web UI & Additive Channel Journey Parity Matrix

| Journey | Retiring Web UI Route | Sorage Requirements | Verdict | Gul Target / Disposition |
| --- | --- | --- | --- | --- |
| `J-01` Handoff dashboard, inbox/outbox, and filterable listings | `#/dashboard, #/inbox, #/outbox` | `WEB-002`, `WEB-003` | `PASS` | Gul Handoffs sub-view (handoff.list filters, pagination nextCursor, live sorage.changes Watch) |
| `J-02` Handoff detail metadata, Review Note, timeline, unregistered sender badge, and HPR-014 status/comment | `#/handoff/<id>` | `WEB-004`, `WEB-010`, `HPR-014` | `PASS` | Gul Handoff detail pane (handoff.get, handoff.artifact, handoff.review_note.get, handoff.events; unregistered sender badge with host paths stripped) |
| `J-03` Explicit click-only Markdown/text preview with read receipt and withdraw block | `#/handoff/<id>` | `WEB-005`, `WEB-017`, `VLT-010` | `PASS` | Gul click-only body fetch (zero fetch on detail open; explicit click calls handoff.content, records firstFetchedAt, blocks sender withdraw; no embedded editor) |
| `J-04` Unsupported binary and HTML attachment safe download proxy | `#/handoff/<id>` | `WEB-006`, `VLT-010` | `PASS` | Gul /gul.v2.Cockpit/Download proxy (?disposition=attachment upstream, Content-Disposition: attachment, nosniff, no-store, sandbox CSP, Range 206/416, zero inline HTML) |
| `J-05` First-release remote Handoff User-admin actions with version preconditions and destructive step-up | `#/handoff/<id>, #/deletion-requests` | `WEB-011` | `PASS` | Gul Handoff actions (accept, decline, pin, unpin, archive, unarchive, deletion_request, deletion_approve incl. confirmPinned, deletion_reject, review_note.remove; 409 on stale version; step-up + confirmation on destructive ops) |
| `J-06` Handoff compose, file upload, and multi-recipient fan-out | `#/compose` | `WEB-007`, `WEB-008`, `WEB-019` | `DISPOSITION_CLI_MCP_AGENT` | Master Item 14 Option A (2026-12-16): retired CLI/MCP/agent-only via sorage send / MCP handoff_send and sorage revise / MCP handoff_revise; D16 unchanged; unbound in Gul router (HTTP 403, 0 upstream calls) |
| `J-07` Memo project/all-project list, state/search filters, detail, and safe Markdown preview | `#/memos, #/memo/<id>` | `MEM-014` | `PASS` | Gul Memos sub-view (memo.list, memo.get, nextCursor pagination, text-only Markdown preview) |
| `J-08` Memo five lifecycle mutations with expectedRowVersion and closed read-only enforcement | `#/memos, #/memo/<id>` | `MEM-014` | `PASS` | Gul Memo actions (memo.add, memo.update, memo.done, memo.dismiss, memo.reopen with strictly closed schemas and expectedRowVersion) |
| `J-09` Memo lost-connection replay-only recovery, unresolved-attempt gate, draft preservation, and conflict handling | `#/memos, #/memo/<id>` | `MEM-014` | `PASS` | Gul R2-20 per-tab sessionStorage boundary (Idempotency-Mode: replay-only with same key, unresolved write gate across reload, sparse edit draft preserved across reload, concurrent conflict reconciliation, zero domain list persistence) |
| `J-10` Read-only Channels list, roster, and message timeline continuation | `additive (not in retiring Web UI)` | `HPR-014` | `PASS` | Gul Channels sub-view (channel.list nextCursor, channel.get roster, channel.messages all=false/all=true/after continuation, untrusted text escaped, zero bodyPath, zero write/wait/ack controls) |
| `J-11` Project registration and host directory bindings | `#/projects` | `WEB-009` | `DISPOSITION_CLI_LOCAL` | Gul reads project.list/project.get with host paths stripped (R3-09); project.create/bind/unbind stay CLI-owned (sorage project add|bind|unbind) and unbound in Gul (HTTP 403) |
| `J-12` Sorage settings, canonical YAML view, Vault relocation, Backup health/admin, and runtime reload | `#/settings, #/backup` | `WEB-012`, `WEB-013`, `WEB-014`, `WEB-015`, `WEB-016`, `BKP-018` | `DISPOSITION_ADMIN_CONFIG_AND_CLI` | Mac-local stepped-up+confirmed admin_config in Gul (runtime.reload, config.update with If-Match + expectedRevision, backup.* under D33; remote 403) paired with CLI sorage config|backup|vault for canonical YAML and Vault move |
| `J-13` Active installation diagnostics probe | `#/diagnostics` | `WEB-001` | `DISPOSITION_CLI_LOCAL` | diagnostics.get stays local_only/unbound (R3-11, 0 calls audited); active installation checks stay CLI-owned via sorage doctor |
| `J-14` Retiring local Web UI shell, one-time session exchange, and bearer session auth | `#/dashboard (sorage web)` | `WEB-001`, `WEB-018`, `GEN-006`, `RUN-012`, `SEC-003`, `SEC-019` | `SUPERSEDED_BY_GUL_UDS_SERVICE_PROFILE` | Superseded by Gul desktop/web cockpit over bearer-free same-UID UDS daemon.sock (0700/0600, Aquarium-Actor: user, zero Authorization header, state/api-token chmod 0000 proven) |

## 3. Client Obligations & Security Boundary Verification

| Obligation | Verified | Summary |
| --- | --- | --- |
| `D16_policy_ceiling` | `true` | Unbound/local_only/retired ops return HTTP 403 with 0 upstream calls; widened manifest fails closed as incompatible. |
| `D33_admin_config_local_only` | `true` | runtime.reload and config.update (If-Match + expectedRevision) return 403 on remote or unstepped/unconfirmed local and 200 on stepped-up confirmed Mac-local. |
| `D50_bidirectional_isolation` | `true` | Dolgorae disabled -> Sorage works with 0 Dolgorae UDS requests; Sorage stopped -> Dolgorae and Workspaces unaffected; Gul never restarts Sorage. |
| `HPR-014_safe_text_and_status` | `true` | Handoff and Channel untrusted text escaped with zero script injection; terminal/review-note state rules enforced. |
| `MEM-014_replay_only_and_gate` | `true` | Lost-response memo.add locks writes across reload, recovers via replay-only with same key and zero duplicates, preserves sparse edit draft across reload, and reconciles concurrent edits. |
| `R1-14_replay_only_header` | `true` | Wire audit confirmed Idempotency-Mode: replay-only with identical Idempotency-Key on recovery. |
| `R1-41_nextCursor_pagination` | `true` | Verified camelCase nextCursor pagination on handoff.list, memo.list, and channel.list. |
| `R2-12_uds_actor_zero_token` | `true` | 100% of audited UDS calls carried Aquarium-Actor: user, Aquarium-Actor-Via: gul, Aquarium-Client, zero Authorization headers, with state/api-token chmod 0000. |
| `R2-20_sessionStorage_boundary` | `true` | Verified sessionStorage holds only recovery/draft metadata (zero domain memo lists, zero localStorage entries). |
| `R3-09_zero_host_paths` | `true` | Zero host paths, binding directories, vaultPath, storageKey, or bodyPath leaked across remote responses and DOM. |
| `R3-11_zero_diagnostics_poll` | `true` | Wire audit confirmed 0 calls to GET /api/v1/diagnostics across the entire campaign. |

## 4. Client Surfaces & Honest Unverified Disclosures

- **Desktop Chrome (`1440x900`, `local_ingress: true`)**: `passed (Chrome 1440x900, local_ingress: true)`
- **Remote Phone-Viewport Chrome (`390x844`, `desktop_authority: false`)**: `passed (Chrome 390x844, desktop_authority: false)`
- **Packaged `Gul Candidate.app`**: `passed (Candidate.app AX)`
- **Retiring Sorage Web UI Live Probe (`sorage-epic026`)**: `passed (10 live routes verified on sorage-epic026)`
- **Physical Handset**: `unverified`
- **Native AX Disclosure**: `verified`

## 5. Sorage EPIC-027 Readiness Statement

All INIT-06 Handoff, Memo, Attachment, and additive read-only Channel journeys passed against the pinned Gate K6 sorage-epic026 UDS service profile, with every remaining retiring Web UI requirement explicitly mapped to a Master-approved CLI/MCP/agent or Mac-local admin_config disposition (including Item 14 Option A). This record supplies the Gul-side parity evidence for Initiative CO handoff to Sorage to support Master's parity record opening Sorage EPIC-027.
