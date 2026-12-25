# INIT-08 Sorage EPIC-027 Parity Preflight Record (Gul E32-T2)

## 1. Pinned Identities

| Field | Value |
| --- | --- |
| Schema | `gul.sorage-parity-preflight/v1` |
| Work Unit | `E32-T2` (`INIT-08`) |
| Handoff Status | `pending_e32_t3_release` |
| Gul Subject Commit | `efee198e930e53de6d231f6d8e9fe51c82f00064` (`working_tree_dirty: true`, `staged_changes_present: false`) |
| Sorage Binary (`sorage-epic028`) | `sha256:285f951cc7518d8f1f98a668c5658d78b8e061ec739c0353ea8cc6ef7e1b87d4` (commit `e7be1108e4bf4db96a87cc35f1584646a2562099`, runtime `0.1.6`) |
| Sorage OpenAPI 3.1 (`openapi-v1.json`) | `sha256:5db6253e93072bdc52ac40e9aabd0b8311b8a02a40d36a52bb792a1670ef940c` |
| Sorage Operation Manifest (`aquarium-operations.json`) | `sha256:81cd77c5fb7f7ee951e402bdc811617f009991447720c54148b55df979e84922` (`74` ops, `76` errors) |
| Master Item 14 Disposition | Option A (Master resolved 2026-12-16): Handoff compose & upload (WEB-007, WEB-008, WEB-019) retire CLI/MCP/agent-only via sorage send / MCP handoff_send; D16 unchanged. |
| Computed Verdict Summary | `5` Pass / `0` Fail / `0` Indeterminate |

## 2. INIT-06 Sorage Journey Parity Matrix (5/5 Pass)

| Journey ID | Surface | Verdict | Sub-Item Evidence |
| --- | --- | --- | --- |
| `uds_discovery_handshake` | UDS Discovery, Bearer-Free Handshake & Never-Auto-Start | `Pass` | uds_discovery=Pass: daemon.json UDS discovery (<SORAGE_HOME>/run/daemon.sock <= 103B, 0700/0600) verified with state/api-token chmod 0000; describe_operations_pin=Pass: live /aquarium/v1/describe + /aquarium/v1/operations handshake verified ToolCompatible against SorageContractPin (5db6253e...) and manifest (81cd77c5..., 74 ops); never_auto_start=Pass: stopped daemon reported ToolUnavailable / HTTP 502 with zero daemon restart by Gul (D33) |
| `handoffs_lifecycle` | Handoffs Lifecycle, Click-Only Content, Safe Attachments & Item 14 Boundary | `Pass` | list_detail_click_only=Pass: handoff.list nextCursor pagination + handoff.get/artifact/events/review_note.get verified with 0 automatic handoff.content calls; attachment_download_safe=Pass: explicit click-only handoff.content (200/206/416) and HTML attachment download verified with Content-Disposition: attachment, nosniff, no-store, sandbox CSP (zero inline HTML); lifecycle_actions_and_step_up=Pass: Handoff stale-version 409, pin/unpin/accept, archive/unarchive, and stepped-up+confirmed deletion_request/deletion_approve verified; item14_cli_mcp_boundary=Pass: Item 14 Option A CLI/MCP-owned compose/upload/revise, project.create, and diagnostics.get failed closed HTTP 403 with 0 upstream UDS calls |
| `memos_recovery` | Memos CRUD & Lost-Connection Replay-Only Recovery (REQ-SORAGE-007) | `Pass` | memo_crud_and_pagination=Pass: memo.list nextCursor pagination + memo.get + all 5 mutations (add/update/done/reopen/dismiss) with expectedRowVersion & stale-version 409 verified; replay_only_recovery=Pass: REQ-SORAGE-007 lost-connection replay-only recovery verified on wire (Idempotency-Mode: replay-only + identical Idempotency-Key -> replayed=true, 0 duplicates) |
| `channels_readonly` | Read-Only Channels List/Show/Messages (REQ-SORAGE-008) | `Pass` | channels_read_surface=Pass: REQ-SORAGE-008 read-only channel.list, channel.get (roster), and channel.messages (all=true, after=1 continuation) verified with bodyPath stripped; channels_write_wait_blocked=Pass: channel.post, channel.create, channel.ack (403) and wait=true (400) blocked with 0 upstream UDS calls |
| `remote_security_boundary` | Remote Scrubbing, Step-Up, Admin-Config & Header/Diagnostics Audit | `Pass` | remote_scrubbing=Pass: swept 60 remote Sorage payloads: 0 host-path, storageKey, vaultPath, or bodyPath leaks; admin_config_local_only=Pass: remote admin_config (runtime.reload, config.update) blocked HTTP 403 with 0 upstream calls; stepped-up confirmed Desktop runtime.reload succeeded 200; uds_actor_and_zero_diagnostics_audit=Pass: audited 52 UDS calls (50 /api/v1/ calls): 100% Aquarium-Actor: user / Aquarium-Actor-Via: gul / Aquarium-Client, 0 Authorization headers, 0 /api/v1/diagnostics calls |

## 3. Security Boundary & Host-Isolation Audit

| Check | Observed |
| --- | --- |
| Total Audited UDS Calls | `52` (`50` `/api/v1/` actor-verified) |
| `Authorization` Headers Sent | `0` (`state/api-token` mode `0000`) |
| `/api/v1/diagnostics` Calls | `0` |
| Unbound Item-14 / CLI Ops Upstream Calls | `0` (HTTP `403`) |
| Channel Write/Wait Upstream Calls | `0` |
| Remote `admin_config` Upstream Calls | `0` (HTTP `403`) |
| Remote Payloads Swept / Host-Path Leaks | `60` swept / `0` leaks |
| `Idempotency-Mode: replay-only` Proven on Wire | `true` |
| Protected Host Trees Untouched | `true` |
| Measured Scratch Cleanup Residue | `0/0/0` (processes/sockets/temp-dirs) |

## 4. Honest Unverified Disclosures

- `physical_handset`: `unverified`

## 5. Readiness Statement

All 5 INIT-06 Sorage parity journeys passed (5/5 Pass, 0 Fail, 0 Indeterminate) against isolated sorage-epic028 over same-UID bearer-free UDS through Gul's real Host/BrowserBoundary/Router stack with zero real user-state mutation and measured 0/0/0 cleanup residue. Handoff to Sorage EPIC-027 occurs at Epic start after E32-T3 per INIT-08 §8 (handoff_status: pending_e32_t3_release).
