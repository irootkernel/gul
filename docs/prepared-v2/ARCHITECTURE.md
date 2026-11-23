# Gul architecture

Status: INACTIVE PREPARATION until final E16 audit, Master acceptance and closeout permit promotion.
Base: fcf6e5fd6f061ee1222a2280ca8e27e22a4ac894 (E16-T16 remediation plus Profile 2 audit fixes).
Sources: docs/architecture.md; docs/required-specs.md; docs/todo/GUL-REBUILD.md Sections 5.1..5.3 and 7..8; api/proto/gul/v2/gul.proto; docs/implementation-memo.md.
The current canonical documents remain authorities. This document reflects the implemented E16-T1..T16 source boundary (including T16 remediation and Profile 2 audit fixes) separately from pending final H3/H4 qualification.

## Components and authority

| Owner | Responsibility |
| --- | --- |
| internal/app | Shared core and ordered lifecycle, independent of Wails |
| internal/host | Authenticated HTTPS host, assembly, singleton/attach, certificate and runtime coordination |
| internal/gateway | Qualified executable admission, supervised local gRPC child/channel and socket-parent ownership |
| internal/provider | Sole typed adapter over contract/port; checked decoding, effects, safe activity, interactions and results |
| internal/engine | Per-session actors, durable operation identity, drafts, observation, eligibility, pruning and recovery |
| internal/storage | Gul-owned SQLite state (schema v21), checkpoints, caches, migration integrity and reference transactions |
| internal/controller | Protected Controller files, validation, selection and logical references |
| internal/auth and internal/delivery/api | Account/session guards and generated browser-v2 handlers |
| internal/files and internal/workspace | Contained host reads, fixed Git comparisons, changed-file listing, watcher and registered roots |
| internal/config, internal/launch and internal/settings | Revisioned local settings (including theme and conversation_retention_days) and qualified launch/provisioning choices |
| internal/push | Minimal encrypted dispatch, VAPID sub configuration, endpoint controls and subscription lifecycle |
| internal/logging and internal/deployment | Redacted structured JSON logs with safe local/correlation references and read-only deployment validation/rendering |
| frontend and internal/delivery/web | One checked React bundle, typed browser transport, SPA fallback routing and safe assets/service worker |
| internal/desktop | Wails delivery, native selection and verified attachment to the shared core |
| contract | Pinned provider authorities (64-method H1 and 65-method Start-reconciliation), generated clients/maps and explicit scenario fixtures |

Dolgorae owns runtime execution and all decision-critical runtime authority. Gul is neither a Codex client nor an Aquarium coordinator/evaluator. Provider-owned Specialists are observed only through supported results and aggregate projections.

## Browser and provider contracts

Browser gul.v2 and provider dolgorae.public.v2 are separate generated contracts. Provider messages stop at the adapter; no raw event or credential enters the browser.
The checked frontend and Go handlers ship together. E16-T12 removed browser gul.v1; frozen provider-v1 compatibility is a distinct retained boundary.

Current browser service ownership follows api/proto/gul/v2/gul.proto:
- SessionService owns session list/get (including last_used_workspace_id / unavailability), drafts, local updates, GetCreationOptions (catalog∩capture combinations), CreateSession (with expected_profile verification), RecoverCreation (CHECK_STATUS, RETRY_SAME_KEY, DISCARD_REFUSED and RECONCILE_START), Submit and ResolveUnknownSubmit.
- OperatorService owns current interaction reads/resolution/recovery, operator state, Interrupt, Close, RecoverRun, ReconcileRun and ReleaseWriter.
- ConversationService owns ListConversation (before, after, limit, filter_kind for server-side Prompt History, around for jump-to-turn windows; returning ConversationItem.prompt_ordinal and ListConversationResponse.retained_while_unavailable), ReadOriginal, and individual/group/merged result discovery and verified chunks.
- FileService owns attachment staging/discard and contained inspection, listing, preview, refresh, fixed Git comparison, ListChangedFiles (Git-backed staged/unstaged status and line counts) and file-change streams.
- EventsService owns Watch and Focus; SettingsService owns revisioned settings (including SettingsDefaults.theme: system/light/dark), qualified discovery (CompatibleProfile.runtime_unverified), setup (local no-Tailnet completion) and host-controlled adoption.
- WorkspaceService owns allowed-root browsing and registration, including native-picker registration; PushService owns registration and generic test dispatch.
- DiagnosticsService.GetSummary returns only the bounded safe summary. Authentication retains its generated v2 guards.

SaveDraft carries expected_revision, content and attachment references. Submit carries session_id, consumed_draft_revision, client_attempt_id and effort; it does not accept browser write intent.
CreateSession captures workspace, name, mode, model, effort, first prompt, client attempt identity and expected_profile. Recovery refers to that original identity; RECONCILE_START invokes optional provider ReconcileStartOperation and validates the returned closure receipt digest and watermark before ending replay eligibility.
Exact fields and enums are generated authorities, not prose-maintained wire definitions. Change authorities and regenerate; never edit generated outputs.

## Draft, dispatch and recovery transactions

1. Save one editable draft using expected_revision CAS. Return a visible conflict without losing local edits. Every successful save/clear advances a non-reused revision.
2. Before creation/Submit effects, retain original key, requested/resolved configuration and canonical digest. Transactionally bind the consumed draft version/content.
3. Freeze prompt-bearing material separately in private storage. Attempt metadata contains identity/digest and logical references only. Dispatch never rereads the editable draft.
4. At most one unresolved submission occupies a session. Uncertainty blocks only the affected submission; editing and independent eligible actions remain possible. Close follows the checked provider owned-outcome/recovery eligibility and explicit consent rules and preserves unresolved identity/material until authoritative resolution.
5. Classify first-call and replay results using checked method/effect rules. Transport loss, deadline, cancellation, missing details and post-effect failures preserve uncertainty. StartRun and CloseRun use 75-second RPC timeouts aligned with Dolgorae's 70-second budget; post-acceptance Submit LookupOperation retries bounded transient transport failures (100 ms, 200 ms) before preserving uncertainty.
6. Check the original operation in its Controller scope before replay. Accepted identity/receipt, definitive refusal, unresolved effect and authoritative absence are distinct facts.
7. Explicit permitted replay uses the original key and exact digest/material. Changed paths, payloads, defaults or credentials do not authorize a replacement key.
8. Acceptance clears only the consumed draft when still current. It releases only that attempt's attachment ownership. Newer drafts and shared attachments survive delayed acceptance and restart.

A later identical prompt is independent only after the earlier attempt resolves. Timeline text matching and user annotations never establish modern acceptance.
A retained receipt proves acceptance; completion comes from supported runtime/timeline/result observations.
Lookup errors are not absence. Persistence/cancellation failure must not allocate or dispatch new work.
Legacy attempts without a supported lookup identity remain unresolved with non-authoritative manual review. Accepted legacy records retain reads, supported recovery/results and close; they receive no modern Submit authority.

## Actors, history and delivery

Actors are scoped to viewed, active or attention-needing sessions. Gateway loss may make the provider offline globally; other action, history or workspace faults remain session-scoped.
Commit snapshot, cards and aggregate independently of history. A bounded history worker commits each page before continuing; an expired snapshot budget cannot erase page progress. Run snapshot refreshes preserve a known history outage until the history worker reports recovery.
Use checked latest/forward opaque provider cursors. Never derive a page token by arithmetic on a captured head. Closed-session reloads follow opaque provider page tokens (walkClosedTimeline with bounded page count and strictly increasing numeric cursors), return bounded previews for oversized inline originals, and serve complete verified bytes via ReadOriginal; when history is unavailable, retained SQLite rows report retained_while_unavailable=true.
Server-side Prompt History uses ListConversationRequest.filter_kind=USER and around windowing. ConversationItem.prompt_ordinal is populated as a one-based position among accepted Primary user prompts only when verified prefix coverage reaches that item; it stays 0 while earlier prefix backfill is incomplete and never derives ordinals from a partial suffix or text deduplication.
Heartbeat heads are advisory liveness. They do not advance checkpoints, prove a gap, require reconnect or grant mutation eligibility.
Preserve event refresh masks: lifecycle/writer changes refresh appropriate state; interactions refresh current cards/state; final answers refresh conversation. Usage alone does not force a complete resync.
Publish typed Gul deltas only after commit. Upstream cursors remain in one checkpoint owner; Gul client sequences and the bounded in-memory resume ring are separate identities.
A slow browser consumer cannot block unary mutations or another actor. Real gaps, stream ends, revocation and SLOW_CONSUMER follow distinct typed recovery; connection success grants no write authority.
The replaced SQLite delivery journal and global ProjectionStamp convergence are not restored. Current provider revisions and per-session fences remain mandatory.

## Observation allocation and bounds

Use at most six provider streams, including during cancellation/reassignment. Viewed sessions have first priority and reclaim background slots immediately on focus change.
Then prioritize approval-needing sessions, active work and other unresolved background work. Equal-priority peers use least-recent observation with stable session-ID tie breaking.
Retain valid foreground leases while they fit the cap. Waiting background peers rotate within the declared ten-second bound; lower-priority work retains bounded polling under sustained foreground use.
More than six distinct viewed sessions receive fair rotation and explicit capacity-degraded freshness. Missing source support and disconnection are visible.
Outside the stream allocation, viewed/working/unsettled sessions retain the ten-second observation-attempt target; idle unseen sessions use ten-minute polling. Closed sessions make no background provider calls. Explicit authorized degraded/cache-miss content reads remain separate.
The retained provider concurrency ceilings are eight reads and four mutations. Identical reads may single-flight; legacy global per-key/window probes do not define modern v2 behavior.

Direct subject-scoped session queries and query-bounded previews avoid subject-wide List work. Preserve Unicode, presentation order and subject isolation with accumulated closed history.
Use the normal 4 MiB encoded provider timeline-page budget with checked large-item/artifact behavior. Browser conversation pages remain bounded to 100 items.
Conversation text up to 256 KiB may be inline; oversized provider-inline text is retained with its authorized conversation row under the same retention policy so explicit ReadOriginal can verify and return it during outages. Artifacts preserve complete content, bounded by both provider and Gul, the 64 MiB cap/cache and preferred 256 KiB chunks.
Results verify complete length/SHA-256, immutable source identity, group assignment, coverage, conflicts and gaps. Missing or inaccessible sources are explicit.
Safe activity is allowlisted command/status/timing/change data. Raw argv, private paths and reasoning text are excluded; safe counts do not authorize content disclosure.

The original workload measures three clients/ten sessions after warm-up for ten minutes, at most six viewed sessions: one-second answer/approval and two-second command paint targets. Local query cost has separate dataset/count/row/byte/latency evidence; provider silence alone cannot prove it.
Current performance measurement and timed load are suspended by Master's 2026-11-11 directive and 2026-11-17 amendment. These requirements remain reference targets and are not claimed passed here.

## Interactions, writer and close

Per-session eligibility is advisory and uses fresh typed authority. The provider's capability checks and revision fencing remain decisive.
Creation mode never becomes effective-access proof. Show safe writer holder/current access separately; an unknown or unverified provider fact remains unknown.
Host-controlled Controller adoption validates local selection, verifies with the provider, replaces the binding atomically and refreshes dependent observations. Browser-selected carrier paths are invalid.
Gul-local UpdateSession changes presentation only. Tokenless ReleaseWriter is not blindly replayed after response loss; read current authority in the captured scope.

Resolve only the current supported interaction generation. Approval-card decoding sanitizes command, file-change, permission, input and MCP projections: workspace roots rewrite to `[workspace]`, private `.dolgorae` and out-of-workspace/host-root/parent-root paths fail closed (including inside unified diff headers/bodies and quoted shell wrappers), and shell quoting cannot smuggle private segments.
Ordinary answers may use the bounded in-memory retry context under checked lookup rules; protected answers are never retained for retry.
Close records one aggregate operation (75-second RPC budget) and explicit unchecked-by-default interrupt consent when required. SETTLING is progress, not terminal proof. Read that operation/aggregate instead of repeating Close.
Named Recover/Reconcile address the provider's actual admission/process/unknown blocker; ReconcileRun is not arbitrary Submit-key lookup. Lifecycle read preflight preserves closed stage labels and recognized public-v2 error codes without raw provider text.
Ten minutes without meaningful phase/counter/owner-action progress raises attention and releases the live slot; finite observation continues. Heartbeats alone do not reset that progress threshold.
Interrupt acknowledgement is not terminal evidence. Fresh state settles the captured request/Turn; a later Turn requires a distinct explicit intent.
Build changes require exact candidate identity, typed busy refusal and an authorized safe idle handoff. Matching version text cannot grant control over an older worker.

## Private files and persistence

The Gul data directory and replay/staging roots are private. Neither replay nor image roots may overlap any allowed Workspace in either direction.
Resolve symlinks, case/inode aliases and existing ancestors of future directories before comparing. Apply the same rule when saving workspace roots and constructing runtime assembly.
Controller files are locally created, exclusive 0600 entries in owner-only non-symlink parents under the advertised Dolgorae carrier root. SQLite stores logical keys and public metadata only.
Revalidate owner/type/mode/schema/identity immediately before every carrier-bearing call. Dolgorae owns the socket node; Gul owns only its validated private parent and chosen path.
Every contained file request revalidates the Workspace and resolved target, including reserved subtree denial. Fixed Git reads and ListChangedFiles invoke Git directly without a shell or arbitrary refs.
SVG is escaped source text, never active same-origin rendering. Provider non-UTF8 paths are not converted lossily or disclosed as raw bytes.

SQLite uses the exact project-pinned modernc driver, WAL, foreign keys, synchronous FULL, a five-second busy timeout, one short-transaction writer and at most four readers. No provider call or filesystem operation occurs inside a held transaction.
Applied migration SQL, transforms and digests are immutable. Migration 13 is unchanged; feature additions 14..19 precede destructive migration 20 (which retires eleven old global tables and fifteen replaced service packages while preserving supported provider-v1 data, accepted identities, unresolved attempts, auth, Push, drafts, attachments and carriers); additive **schema v21** appends `pruned_workspace_usage` so closed-conversation pruning atomically preserves per-workspace recency timestamps in the same transaction.
Hourly engine maintenance applies `conversation_retention_days` (default 30 days) to closed conversations and `PruneMaintenance` (30-day idle editable draft expiration, advancing draft revisions, sweeping unreferenced attachments and purging expired legacy `provider_replay_material`, while exempting active/open-attempt drafts).
internal/archtest replaces the positional JavaScript directory scanner using go list -deps plus source/build-tag/browser guards.

## Host, authentication and delivery

One user/data-directory core owns the singleton, listener and supervised gateway. Gul.app attaches only to a verified owner; an occupied unverified port never causes silent port selection.
The core runs independently as gul serve. Wails supplies delivery/native affordances and does not change domain authority.
Retry initial transient provider failures as well as later loss using bounded backoff; missing executables retry every 60 seconds. Budget exhaustion starts a five-minute cooldown. Protocol/identity/socket/ownership incompatibility stops automatic restart.
Production public-v2 admission requires exact released v0.1.4 identity/hashes, `EventProjectionVersion = 1`, required methods/features/bounds, and either the 64-method H1 descriptor or the 65-method Start-reconciliation descriptor (`StartReconciliationDescriptorSHA256`).
Gul may terminate only its verified owned orphan. A leftover socket is reported, never unlinked by Gul. Failed stop retains ownership for retry.

Authentication is one local account with exact password bytes, minimum 15 Unicode characters and maximum 1024 UTF-8 bytes. Argon2id v19 uses 19 MiB, two iterations, one lane, a 16-byte salt and 32-byte key under a bounded canonical decoder.
Random 256-bit browser bearers are stored as SHA-256 hashes. Seven-day expiry does not slide. Login rotates and logout durably revokes before cookie removal.
Require exact configured HTTPS Origin/Host and the custom browser header; authenticated feature calls/logout additionally require session-bound CSRF. Forwarded identity grants no authority and no CORS bypass exists.
Retain setup/login failure guards, one hashing worker, per-auth-session reads 30/s with burst 90, mutations 2/s with burst two, three streams/session and twelve/host. Bound active calls to 128, auth bodies to 4 KiB and ordinary completed feature bodies to 256 KiB. Attachment upload has its separate 6 MiB wire bound; inspection/discard do not inherit it.

Gul binds authenticated loopback HTTPS. Remote Serve admission verifies the exact target and matching Tailscale CLI/daemon versions at least 1.102.4 using a 30-second background worker (request handlers read cached proof only; <2-minute transient last-good retention; immediate invalidation on known unsafe proof). Reject Tailscale-Funnel-Request with 403 for Gul's endpoint; other projects' Funnel ports are outside that prohibition.
The local certificate is pinned by the shell without installing system trust. Intact leaves renew at startup below 30 days remaining for 825 days; unsafe/damaged leaves fail closed and atomic failure preserves existing state.
Logs retain fixed structured JSON redacted events (`runtime_reference`, `correlation_id` independent of auth/Run IDs) under protected ownership with five 10 MiB files. Diagnostics use held/local safe facts and never probe provider/Serve or reveal paths, identities, capabilities or raw errors.

The shared bundle uses inert allowlisted Markdown and highlighting, Korean typed copy, composition-safe input and CSP-safe base64 `data:image/...` previews (never `blob:` URLs under strict `img-src 'self' data:`). SPA fallback routing admits dotted `/s/...` and `/w/...` routes while rejecting static-asset overrides and `..` traversal. CSP and architecture guards prohibit content storage and unsafe active rendering. Push registration belongs only to the platform boundary, with VAPID `sub` set from the configured HTTPS tailnet URL or default `https://gul.local`.
Assets retain checked manifest identity, bounded delivery and appropriate revalidation. Service workers store no content and provide only fixed cold-offline presentation plus minimal Push/click handling.

## Evidence and qualification boundary

E16-T1..T16 member implementations (including T14 native integration, T15 security/retention/diagnostic refs, T16 amended usable-product checks and remediation `fcf6e5f`, and Profile 2 audit fixes) are recorded in docs/implementation-memo.md under their exact exercised scopes.
Original failures, focused corrections and applicability limits remain preserved. E16 is Completed at Phase 4 H4 closeout against immutable H3/H4 (recorded in docs/implementation-memo.md and the promoted H4 evidence package); Phase 5 independent TASK-088 verification, authority promotion, Gates C/D and production publication remain separate boundaries.
