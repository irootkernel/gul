# Gul architecture

Status: INACTIVE PREPARATION until final E16 audit, Master acceptance and closeout permit promotion.
Base: df6a160bd2ef6caa50739f4ce8cd432a33dfdc47.
Sources: docs/architecture.md; docs/required-specs.md; docs/todo/GUL-REBUILD.md Sections 5.1..5.3 and 7..8; api/proto/gul/v2/gul.proto; docs/implementation-memo.md.
The current canonical documents remain authorities. This document separates the implemented T12 source boundary from required behavior and later qualification.

## Components and authority

| Owner | Responsibility |
| --- | --- |
| internal/app | Shared core and ordered lifecycle, independent of Wails |
| internal/host | Authenticated HTTPS host, assembly, singleton/attach, certificate and runtime coordination |
| internal/gateway | Qualified executable admission, supervised local gRPC child/channel and socket-parent ownership |
| internal/provider | Sole typed adapter over contract/port; checked decoding, effects, safe activity, interactions and results |
| internal/engine | Per-session actors, durable operation identity, drafts, observation, eligibility and recovery |
| internal/storage | Gul-owned SQLite state, checkpoints, caches, migration integrity and reference transactions |
| internal/controller | Protected Controller files, validation, selection and logical references |
| internal/auth and internal/delivery/api | Account/session guards and generated browser-v2 handlers |
| internal/files and internal/workspace | Contained host reads, fixed Git comparisons, watcher and registered roots |
| internal/config, internal/launch and internal/settings | Revisioned local settings and qualified launch/provisioning choices |
| internal/push | Minimal encrypted dispatch, endpoint controls and subscription lifecycle |
| internal/logging and internal/deployment | Redacted local logs and read-only deployment validation/rendering |
| frontend and internal/delivery/web | One checked React bundle, typed browser transport and safe assets/service worker |
| internal/desktop | Wails delivery, native selection and verified attachment to the shared core |
| contract | Pinned provider authorities, generated clients/maps and explicit scenario fixtures |

Dolgorae owns runtime execution and all decision-critical runtime authority. Gul is neither a Codex client nor an Aquarium coordinator/evaluator. Provider-owned Specialists are observed only through supported results and aggregate projections.

## Browser and provider contracts

Browser gul.v2 and provider dolgorae.public.v2 are separate generated contracts. Provider messages stop at the adapter; no raw event or credential enters the browser.
The checked frontend and Go handlers ship together. T12 removed browser gul.v1; frozen provider-v1 compatibility is a distinct retained boundary.

Current browser service ownership follows api/proto/gul/v2/gul.proto:
- SessionService owns session list/get, drafts, local updates, creation/recovery, Submit and unknown-Submit resolution.
- OperatorService owns current interaction reads/resolution/recovery, operator state, Interrupt, Close, RecoverRun, ReconcileRun and ReleaseWriter.
- ConversationService owns conversation/original reads and individual/group/merged result discovery and verified chunks.
- FileService owns attachment staging/discard and contained inspection, listing, preview, refresh, fixed Git comparison and file-change streams.
- EventsService owns Watch and Focus; SettingsService owns revisioned settings, qualified discovery, setup and host-controlled adoption.
- WorkspaceService owns allowed-root browsing and registration, including native-picker registration; PushService owns registration and generic test dispatch.
- DiagnosticsService.GetSummary returns only the bounded safe summary. Authentication retains its generated v2 guards.

SaveDraft carries expected_revision, content and attachment references. Submit carries session_id, consumed_draft_revision, client_attempt_id and effort; it does not accept browser write intent.
CreateSession captures workspace, name, mode, model, effort, first prompt and client attempt identity. Recovery refers to that original identity.
Exact fields and enums are generated authorities, not prose-maintained wire definitions. Change authorities and regenerate; never edit generated outputs.

## Draft, dispatch and recovery transactions

1. Save one editable draft using expected_revision CAS. Return a visible conflict without losing local edits. Every successful save/clear advances a non-reused revision.
2. Before creation/Submit effects, retain original key, requested/resolved configuration and canonical digest. Transactionally bind the consumed draft version/content.
3. Freeze prompt-bearing material separately in private storage. Attempt metadata contains identity/digest and logical references only. Dispatch never rereads the editable draft.
4. At most one unresolved submission occupies a session. Uncertainty blocks only the affected submission; editing and independent eligible actions remain possible. Close follows the checked provider owned-outcome/recovery eligibility and explicit consent rules and preserves unresolved identity/material until authoritative resolution.
5. Classify first-call and replay results using checked method/effect rules. Transport loss, deadline, cancellation, missing details and post-effect failures preserve uncertainty.
6. Check the original operation in its Controller scope before replay. Accepted identity/receipt, definitive refusal, unresolved effect and authoritative absence are distinct facts.
7. Explicit permitted replay uses the original key and exact digest/material. Changed paths, payloads, defaults or credentials do not authorize a replacement key.
8. Acceptance clears only the consumed draft when still current. It releases only that attempt's attachment ownership. Newer drafts and shared attachments survive delayed acceptance and restart.

A later identical prompt is independent only after the earlier attempt resolves. Timeline text matching and user annotations never establish modern acceptance.
A retained receipt proves acceptance; completion comes from supported runtime/timeline/result observations.
Lookup errors are not absence. Persistence/cancellation failure must not allocate or dispatch new work.
Legacy attempts without a supported lookup identity remain unresolved with non-authoritative manual review. Accepted legacy records retain reads, supported recovery/results and close; they receive no modern Submit authority.

## Actors, history and delivery

Actors are scoped to viewed, active or attention-needing sessions. Gateway loss may make the provider offline globally; other action, history or workspace faults remain session-scoped.
Commit snapshot, cards and aggregate independently of history. A bounded history worker commits each page before continuing; an expired snapshot budget cannot erase page progress.
Use checked latest/forward opaque provider cursors. Never derive a page token by arithmetic on a captured head.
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
Conversation text up to 256 KiB may be inline. Artifacts preserve complete content, with effective limits bounded by both provider and Gul, the existing 64 MiB cap/cache and preferred 256 KiB chunks.
Results verify complete length/SHA-256, immutable source identity, group assignment, coverage, conflicts and gaps. Missing or inaccessible sources are explicit.
Safe activity is allowlisted command/status/timing/change data. Raw argv, private paths and reasoning text are excluded; safe counts do not authorize content disclosure.

The original workload measures three clients/ten sessions after warm-up for ten minutes, at most six viewed sessions: one-second answer/approval and two-second command paint targets. Local query cost has separate dataset/count/row/byte/latency evidence; provider silence alone cannot prove it.
Current performance measurement and timed load are suspended by Master's directive. These requirements remain reference targets and are not claimed passed here.

## Interactions, writer and close

Per-session eligibility is advisory and uses fresh typed authority. The provider's capability checks and revision fencing remain decisive.
Creation mode never becomes effective-access proof. Show safe writer holder/current access separately; an unknown or unverified provider fact remains unknown.
Host-controlled Controller adoption validates local selection, verifies with the provider, replaces the binding atomically and refreshes dependent observations. Browser-selected carrier paths are invalid.
Gul-local UpdateSession changes presentation only. Tokenless ReleaseWriter is not blindly replayed after response loss; read current authority in the captured scope.

Resolve only the current supported interaction generation. Ordinary answers may use the bounded in-memory retry context under checked lookup rules; protected answers are never retained for retry.
Close records one aggregate operation and explicit interrupt consent when required. SETTLING is progress, not terminal proof. Read that operation/aggregate instead of repeating Close.
Named Recover/Reconcile address the provider's actual admission/process/unknown blocker; ReconcileRun is not arbitrary Submit-key lookup.
Ten minutes without meaningful phase/counter/owner-action progress raises attention and releases the live slot; finite observation continues. Heartbeats alone do not reset that progress threshold.
Interrupt acknowledgement is not terminal evidence. Fresh state settles the captured request/Turn; a later Turn requires a distinct explicit intent.
Build changes require exact candidate identity, typed busy refusal and an authorized safe idle handoff. Matching version text cannot grant control over an older worker.

## Private files and persistence

The Gul data directory and replay/staging roots are private. Neither replay nor image roots may overlap any allowed Workspace in either direction.
Resolve symlinks, case/inode aliases and existing ancestors of future directories before comparing. Apply the same rule when saving workspace roots and constructing runtime assembly.
Controller files are locally created, exclusive 0600 entries in owner-only non-symlink parents under the advertised Dolgorae carrier root. SQLite stores logical keys and public metadata only.
Revalidate owner/type/mode/schema/identity immediately before every carrier-bearing call. Dolgorae owns the socket node; Gul owns only its validated private parent and chosen path.
Every contained file request revalidates the Workspace and resolved target, including reserved subtree denial. Fixed Git reads invoke Git directly without a shell or arbitrary refs.
SVG is escaped source text, never active same-origin rendering. Provider non-UTF8 paths are not converted lossily or disclosed as raw bytes.

SQLite uses the exact project-pinned modernc driver, WAL, foreign keys, synchronous FULL, a five-second busy timeout, one short-transaction writer and at most four readers. No provider call or filesystem operation occurs inside a held transaction.
Applied migration SQL, transforms and digests are immutable. Migration 13 is unchanged; feature additions precede destructive migration 20.
T12 migration 20 retires eleven old global tables. It removes fifteen replaced service packages and browser v1, while preserving supported provider-v1 data, accepted identities, unresolved attempts, authentication, Push, drafts, attachments and carriers.
The removed packages are composition, reconnect, observation, action, mutation, replay, sessionclose, session, history, interaction, interrupt, recovery, submit, operation and presentation. Required types/validators have current owners; no compatibility service facade is restored.
internal/archtest replaces the positional JavaScript directory scanner using go list -deps plus source/build-tag/browser guards.

## Host, authentication and delivery

One user/data-directory core owns the singleton, listener and supervised gateway. Gul.app attaches only to a verified owner; an occupied unverified port never causes silent port selection.
The core runs independently as gul serve. Wails supplies delivery/native affordances and does not change domain authority.
Retry initial transient provider failures as well as later loss using bounded backoff; missing executables retry every 60 seconds. Budget exhaustion starts a five-minute cooldown. Protocol/identity/socket/ownership incompatibility stops automatic restart.
Gul may terminate only its verified owned orphan. A leftover socket is reported, never unlinked by Gul. Failed stop retains ownership for retry.

Authentication is one local account with exact password bytes, minimum 15 Unicode characters and maximum 1024 UTF-8 bytes. Argon2id v19 uses 19 MiB, two iterations, one lane, a 16-byte salt and 32-byte key under a bounded canonical decoder.
Random 256-bit browser bearers are stored as SHA-256 hashes. Seven-day expiry does not slide. Login rotates and logout durably revokes before cookie removal.
Require exact configured HTTPS Origin/Host and the custom browser header; authenticated feature calls/logout additionally require session-bound CSRF. Forwarded identity grants no authority and no CORS bypass exists.
Retain setup/login failure guards, one hashing worker, per-auth-session reads 30/s with burst 90, mutations 2/s with burst two, three streams/session and twelve/host. Bound active calls to 128, auth bodies to 4 KiB and ordinary completed feature bodies to 256 KiB. Attachment upload has its separate 6 MiB wire bound; inspection/discard do not inherit it.

Gul binds authenticated loopback HTTPS. Remote Serve admission verifies the exact target and matching Tailscale CLI/daemon versions at least 1.102.4. Reject Tailscale-Funnel-Request with 403 for Gul's endpoint; other projects' Funnel ports are outside that prohibition.
The local certificate is pinned by the shell without installing system trust. Intact leaves renew at startup below 30 days remaining for 825 days; unsafe/damaged leaves fail closed and atomic failure preserves existing state.
Logs retain fixed redacted events under protected ownership with five 10 MiB files. Diagnostics use held/local safe facts and never probe provider/Serve or reveal paths, identities, capabilities or raw errors.

The shared bundle uses inert allowlisted Markdown and highlighting, Korean typed copy and composition-safe input. CSP and architecture guards prohibit content storage and unsafe active rendering. Push registration belongs only to the platform boundary.
Assets retain checked manifest identity, bounded delivery and appropriate revalidation. Service workers store no content and provide only fixed cold-offline presentation plus minimal Push/click handling.

## Evidence and future qualification

T12 member acceptance covers its recorded source/fixture scope, migration 20 and operations/retirement changes. Original serial failures and subsequent focused corrections remain recorded; a later focused result does not become a fresh complete aggregate.
The early native Gate B composition separates definitive StartRun refusal from explicit Submit replay after authoritative original-key absence. It does not prove a lost accepted acknowledgement or every retryable native refusal.
Local Chrome/Go-host fixtures do not establish actual provider, vendor/OS, installed-PWA, Wails, device, Serve or account qualification. T12's Push result applies only to its own recorded bytes and substitutes; T13's changed shared checks require their fresh affected Push evidence. Neither establishes vendor or installed delivery.
T14 owns assembled integration/faults, T15 security/privacy and T16 the exact final Gul campaign and Phase 4 package. E16 closes before Phase 5 independent TASK-088 verification; Gates C/D and production publication remain later boundaries.
