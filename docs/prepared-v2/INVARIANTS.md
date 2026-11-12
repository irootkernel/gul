# Gul invariants and contract constraints

Status: INACTIVE PREPARATION until final E16 audit, Master acceptance and closeout permit promotion.
Base: df6a160bd2ef6caa50739f4ce8cd432a33dfdc47.
Sources: docs/required-specs.md Sections 1.1 and 4; docs/todo/GUL-REBUILD.md Sections 5.1, 5.4 and 8; docs/architecture-decision-records.md.
Current canonical authorities remain in force. A guard reference identifies a verification owner, not a new execution result.

## Retained and amended rules

Original invariant numbers remain traceable. ROADMAP.md contains the complete 49-ID keep/rewrite/drop disposition map, including relocations and historical supersession.

| Original ID | Required rule |
| --- | --- |
| 1 | Gul contains and invokes no LLM. |
| 2 | Gul neither starts nor connects directly to Codex App Server. |
| 5 | Dolgorae owns Run, thread, Turn, interaction, writer, policy, assurance and recovery authority. |
| 6 | Gul SQLite is authoritative only for explicitly Gul-owned state. |
| 7 | Cached presentation never overrides a provider snapshot. |
| 8 | Controller capability bytes stay out of browsers, prompts, workspaces, logs, events, diagnostics, URLs, cookies, ordinary SQLite, argv, environment and stdin. |
| 9, rewritten | Display access exactly as the provider reports it, separately from creation mode and writer status. Derive write intent only from the user's explicit creation choice; a writable mode chip is not authority. |
| 10 | shared_readonly cannot be promoted in place. |
| 12 | Gul never takes writer authority from another Controller. |
| 15 | Reasoning and hidden chain-of-thought are neither displayed nor persisted. |
| 16 | Browsers receive no unrestricted local paths or runtime capabilities. |
| 17, rewritten | Reconnect never duplicates a mutation. Persist operation key and digest before effects; resend is explicit, same-key and digest-checked after authoritative lookup. |
| 18 | File browsing is independent of LLM execution. |
| 19 | Provider failure never causes Gul to invent success or release writer authority. |
| 21 | Every file, listing, preview, Git, Markdown asset and Submit image surface denies the resolved provider-private .dolgorae subtree. |
| 22 | Controller credential storage is outside every Workspace and FileService-resolvable path. |
| 23 | Gul never creates, reads, stores, presents or uses an Operator capability or invokes an operator-gated operation. |
| 24 | Runtime workspace addressing uses the verified canonical path; returned workspace IDs/digests verify identity rather than replace path validation. |
| 25 | Each Gul Direct Session/Run pair gets a distinct Controller credential. This is Gul policy, not a universal Dolgorae invariant. |
| 26 | An in-place access change requires qualified provider transition support and explicit user action. |
| 27, rewritten | Unknown decision-critical enums, codes or details fail closed for the affected action/session. They do not create a global product lock. |
| 28 | Protected answers are never journaled, cached, logged, returned to a browser or stored outside their single provider hand-off. |
| 29, rewritten | A required user action is never withheld because a Run is outside the live subscription window. Preserve foreground priority, explicit degraded availability and bounded overflow observation; the one-second foreground/ten-second background targets retain their declared scope. |
| 30 | Remote workspace registration cannot resolve or reveal paths outside the host-configured allowlist. |
| 31 | Production uses generated negotiated local gRPC over Gul's user-private Unix socket. CLI failure or incompatibility never triggers a production fallback. |
| 32 | Browsers receive no provider socket/carrier path, private worker identity, raw upstream event or App Server transport detail. |
| 33, rewritten | Stream connectivity grants no mutation authority. Slow-consumer isolation remains required in ARCHITECTURE.md. |
| 35 | Provider timeline is authoritative for conversation and mandatory user-only Prompt History. Gul caches are presentation-only. |
| 38 | Gul creates its own protected Controller carriers; Dolgorae verifies and binds them. |
| 39 | Dolgorae owns socket bind, mode, stale cleanup and unlink. Gul never unlinks the socket node. |
| 40 | No decision-critical provider state is inferred from human-readable or weakly typed strings. |
| 41 | Protected input is sent only in one bounded ResolveInteraction body and never becomes a carrier file. |
| 44, rewritten | Creation/Submit intent and immutable digest-bound material precede dispatch. Attempts stay prompt-free; protected answers are never replay material. Explicit modern replay preserves original identity. |
| 45 | Replayable allocations retain role-tagged logical credential references and expected public Controller IDs, never absolute carrier paths or capability bytes. StartRun does not invent an existing destination binding. |
| 47 | Ordinary prompts are never queued, auto-sent, auto-interrupted or injected into an active Primary Turn. Drafts wait for explicit eligible send; current Interaction answers remain usable. |
| 48 | Close targets the whole owned aggregate through its root and Broker. No child-mutation loop or final-closure claim while effects remain unknown. |

## Storage classes

| Data | Allowed storage | Excluded storage |
| --- | --- | --- |
| Accepted prompts/final answers | conversation_items in SQLite under the private 0700 data directory | Attempts, logs, Push and browser persistence |
| Editable draft | One current non-reused revision per session with attachment references | Logs, Push and browser persistence |
| Staged attachment | Private staging with digest/size checks and draft/open-attempt references | Browser persistence and publicly resolvable roots |
| Immutable Submit material | Separate private store bound to original attempt/digest | Attempt metadata, logs, Push and browser persistence |
| Attempt facts | Key, digest, consumed revision, pre-dispatch head, provider revision, typed state and logical references | Prompt text, secret bytes and absolute carrier/socket paths |
| Protected answers | No retained storage; one bounded request hand-off | SQLite, replay, caches, journals, logs, files, Push and browser stores |
| Controller credentials | Validated protected carrier files only | Ordinary SQLite, browser, logs, argv, environment and stdin |
| Absolute carrier/socket paths | Backend memory; authorized typed carrier body where required | SQLite, browser, logs and gRPC metadata |
| Password/session secret | Canonical Argon2id password hash and session-token hash | Plaintext at rest |
| Reasoning text | Nowhere; safe counts may be projected | All content stores and presentation |
| Push content | Version, closed kind and opaque session ID only | Prompt, command, path, answer or capability content |

Closed conversation and idle drafts retain the configurable 30-day policy. A missing provider source is explicit availability, not empty content.
Acceptance clears a draft only if its revision still matches the consumed version. Saves and clears never reuse revisions.
Open-attempt material and stable attachment paths are exempt from TTL, close and ordinary discard until authoritative resolution.
Cleanup checks both the current-draft and unresolved-attempt references transactionally. One resolved owner cannot delete another owner's attachment.
The five regressions remain required: delayed acceptance after a newer save; the same across restart; two-client CAS conflict; acceptance found by operation lookup; and shared-attachment retention after the older attempt resolves.
Legacy StartRun expiry remains version-qualified historical policy. It cannot delete modern unresolved material or settle modern uncertainty.

## Security guards

These references name current guard sources and required properties. Execution scope and outcomes remain with docs/implementation-memo.md and the owning Task.

| Boundary | Required protection | Guard-test source |
| --- | --- | --- |
| Authentication | One account, bounded canonical password decoding, token hashes, fixed expiry, durable revocation, exact Origin/Host and CSRF | internal/auth/password_test.go; internal/auth/session_test.go; internal/delivery/api/auth_test.go |
| Request budgets | Failed-only login counting, bounded bodies/calls/streams, no mutation retry on denial | internal/delivery/api/budget_test.go; internal/delivery/api/v2_body_bound_test.go |
| Private material roots | Replay and images cannot overlap allowed Workspaces in either direction, including symlink/case aliases and future-directory ancestors; guard saved roots and runtime construction | internal/host/runtime_private_roots_test.go; internal/host/runtime_v2_controller_policy_test.go |
| Carriers | Exclusive owner-only files, safe parents, type/mode/owner/schema/identity and immediate per-call validation | internal/controller/store_test.go; internal/controller/selection_test.go; internal/storage/credential_path_test.go |
| Protected input | No answer persistence/replay/Push; current typed decision and explicit recovery | internal/provider/v2_interaction_test.go; internal/engine/v2_interaction_test.go; internal/delivery/api/v2_operator_test.go |
| Mutation identity | Durable original identity, no dispatch on lookup/storage failure, immutable digest-bound replay | internal/engine/v2_lookup_failure_test.go; internal/engine/v2_replay_private_test.go; internal/engine/v2_recovery_edges_test.go |
| Draft and attachment ownership | CAS conflict, consumed revision, conditional cleanup and both reference classes | internal/engine/v2_write_test.go; internal/engine/attachments_test.go; internal/storage/attachments_test.go |
| Contained reads | Canonical roots, reserved subtree denial, bounded files/Git/images and no lossy provider paths | internal/files/service_test.go; internal/files/git_test.go; internal/files/submission_test.go; internal/delivery/api/file_test.go |
| Diagnostics/logging | Fixed safe errors and held/local fields; no provider probe or private content on storage failure | internal/delivery/api/diagnostics_test.go; internal/host/diagnostics_test.go; internal/logging/logging_test.go |
| Network | Authenticated loopback only; Gul-endpoint Funnel refusal; verified Serve target and version | internal/deployment/serve_self_route_test.go; internal/deployment/serve_isolation_test.go; internal/host/tailscale_version_test.go |
| Push | RFC 8291 vector, VAPID, endpoint/DNS controls, ownership/deduplication and minimal payload | internal/push/crypto_test.go; internal/provider/push_test.go; internal/storage/push_test.go; internal/delivery/api/push_test.go |
| Browser rendering | Inert Markdown/SVG, no content stores or active HTML, contained assets and safe diffs | frontend/src/safe-markdown.test.tsx; frontend/src/file-preview.test.tsx; frontend/src/activity-files.test.tsx; internal/archtest/boundaries_test.go |
| Schema retirement | Immutable applied statements/transforms/digests, backup refusal and rollback, v12/v13 retention | internal/storage/retirement_test.go; internal/storage/v2_upgrade_test.go; scripts/test-backup-gul.py |
| Legacy access | Supported accepted records remain readable/recoverable/closable without modern fresh-Submit authority | internal/engine/v2_legacy_submit_test.go; internal/storage/legacy_submit_scope_test.go; test/acceptance/v2fixture/legacy_test.go |
| Generated boundary | No browser-v1/replaced package return, no forbidden transitive imports or browser APIs | internal/archtest/boundaries_test.go; internal/delivery/api/retirement_test.go |

## Contract constraints

Production admission requires the exact released version and contract; retain strict executable-hash mode. Isolated RC admission binds candidate checksums separately.
The required method/capability subset must be implemented; descriptor presence alone is insufficient. Additional optional methods do not invalidate the required subset and do not silently add Gul features.
Frozen public-v1 uses protocol-zero bootstrap under its preserved contract. Modern public-v2 uses protocol 2 and minimum/maximum 2 from the first capability query.
Validate descriptor, credential schema, method inventory, projection version, typed interactions, bounds and per-method effects before semantic use. Generated decoding alone proves none of these.
Unknown required enums, invalid identities, missing typed details and internal/post-effect errors cannot default to no-effect rejection. Use method plus attempt context: Rejected, RetrySameKey, Unknown or RecoveryNeeded.
A rejected replay does not erase an earlier unknown effect. IDENTITY/IDEMPOTENCY conflicts require authoritative original-operation linkage, not a new key.
Lookup precedes file-dependent replay and must remain possible when current paths disappear. An unavailable census is no settlement proof.
Threadless first-write activation follows the checked provider contract; when threadless_acquire_write is false, a separate Acquire is invalid.
Artifact references are opaque. Verify identity, complete byte length and SHA-256; do not infer local paths from their shape or expose raw non-UTF8 path bytes.
Per-session advisory eligibility does not replace advertised capability, provider revision fencing or current Controller authority.
No supported modern lookup means no invented resolution. Legacy manual annotations remain non-authoritative and confer no modern write/replay authority.
Gorae integration, continuation and Podway observation remain future scope; their safety constraints are retained without claiming a current feature.
