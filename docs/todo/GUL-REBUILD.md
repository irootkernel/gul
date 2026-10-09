# Gul Rebuild: Findings and Plan

| Field | Value |
| --- | --- |
| Role | Implementation dossier for registered roadmap Epic E15 |
| Status | Approved by Master on 2026-10-09; Epic execution authorized. E15-T1 is Completed after M0.2..M0.4 verification and corrected-target Independent Review. E15-T2 is Completed after correcting and verifying the first M0.5 findings and the second Independent Review. E15-T3 is Completed after M1.1 verification, all three review corrections and the third Independent Review. E15-T4 is Completed after read-engine, migration and UI verification, all corrections and the final restricted Independent Review. Master stopped execution after the T4 completion commit. |
| Authority | Design and acceptance reference under ADR-0055 and the Required Specifications bridge. The roadmap owns IDs, order, status and activation. Current lifecycle authorities remain through final E15 audit/closeout. |
| Active task | None; E15-T5 remains Planned, as recorded in [the roadmap](../roadmap.md#e15-rebuild-gul-for-everyday-remote-use) |

At diagnosis, every first-release Epic except E9 was marked Completed. Master
then approved moving E9 qualification into E15; E9 is now Retired. Hands-on
use showed that Gul was not usable. This dossier records the
analysis behind that gap, the decisions Master approved, and a plan that later
sessions can carry out one task group at a time.

## 0. Session protocol

Every implementation session follows the same loop:

1. Read the canonical roadmap and this progress log. Select the next registered
   E15 Task using its predecessors and the single active-task rule. Section 6.1
   maps each Task to the technical M checklists; an unchecked M item does not
   allocate a new Task or override roadmap order.
2. Confirm the Task's preconditions, including any pending confirmation in
   Section 3.3 and the operation-specific approvals below.
3. Implement and verify the Task's owned outputs, milestone exit criteria and
   relevant Section 4 scenarios. Use the current Aquarium workflow through
   final E15 audit/closeout.
4. Record technical checklist progress and a log row. Synchronize the roadmap
   and source-of-truth evidence before claiming Task completion, and report
   the result and any skipped checks to Master.

Master selected three-reviewer `independent-review` in place of Mulgae for the
remaining E15 checkpoints. Preserve existing assessments, findings and budgets;
the route change grants no waiver and does not reset an assessment ordinal.

The approved Epic execution envelope delegates acceptance and one completion
commit per Task, plus one commit per verified owned correction group within
the workflow's remediation budget. These grants override the original
operation-time approval requirement for those commits only. Final Epic
acceptance remains Master's decision. After the closeout commit and verified
Podway terminal disposition, one additional documentation/tool-authority
transition commit is allowed for the exact preverified candidate accepted by
Master at final closeout. Current authorities remain until then.

Tags, app installation, Tailscale Serve changes, use of the real Dolgorae
gateway and the live-installation cutover each still need Master's explicit
approval at the time they happen. Live-data backup and restoration also
retain the approval boundary below.

Protect the live installation:

- Do not open, migrate or modify `~/Library/Application Support/Gul`,
  `~/.dolgorae` or a workspace's `.dolgorae/` without a fresh paired backup
  (Section 7) and Master's approval.
- Do not stop or signal the running Gul.app or its Dolgorae child unless Master
  approves.
- Use a separate data directory and port for development, never the production
  pair. Until the M0.5 guard exists, pass both explicitly.
- Only one real Dolgorae gateway runs per HOME. Test against the real gateway
  only in an approved window, or under an isolated HOME.

## 1. Summary of findings

Despite its Completed statuses, Gul is still a prototype: its safety and
authority boundaries were verified against fakes, and nobody validated an
end-to-end workflow. Five structural causes explain why real use failed:

1. The specification describes a safety boundary and barely covers operating
   the product.
   - Of 195 active requirements, nine are UI requirements, and those nine are
     authority-display rules.
   - No requirement measures usability.
   - 80 of the 141 Current State rows are fake- or component-scoped.
2. Agent activity is invisible.
   - Dolgorae emits command, workspace-change and usage events, but
     REQ-OUT-004 and REQ-PROJ-011 discard them by design.
   - The conversation shows only prompts, final answers, approval markers and
     turn ends.
3. The session-state layer (about 8.8k lines) is a global fail-closed
   reconciliation engine. It blocks sessions permanently, lets one broken
   session stall every session, throttles itself, and puts the operator in a
   "refresh required" lock after every event.
4. The frontend is a debug console. Newest answers are unreachable, internal
   enums are shown to the operator, the composer is buried, and every event
   reloads the whole view.
5. Process overhead crowded out product work. Documentation runs to about
   7.5k lines, roughly five times the frontend code. The verification harnesses
   are larger than the UI they test. Acceptance measured whether Gul fails
   safely, never whether a person can use it.

## 2. Evidence

### 2.1 Hands-on run with the isolated fake provider

The real host and checked bundle were driven through the `test/acceptance`
driver with scratch data, a scratch workspace and an isolated headless browser,
at 1440×900 and 390×844.

| Flow | Observation |
| --- | --- |
| First run and login | The remote first-run screen is one unstyled line. The login `h1` inherits a hero style, so it renders huge, clipped and pinned to the top-left corner. Inputs are unstyled. "Sign out" floats outside the layout. |
| Session list and creation | Sessions are labelled only "Session", with no status, time or preview. There is no "new session" button. Creation hides inside a collapsed "Launch compatibility" disclosure with six selects and no defaults, one of which offers the raw value `BEST_EFFORT_PERSONAL_ALPHA`. In the fixture, creation failed with "Current provider state is unavailable. Refresh the snapshot.", and "Recover session creation" changed nothing. |
| Session view | The same raw state appears three times: the header, the sidebar and "Current activity" (for example "Writer UNVERIFIED · Policy USER_APPROVAL_REQUIRED"). A yellow "Action required" box shows when nothing is pending. The prompt textarea is 182×36 px and sits below image-path, effort-override and Read/Write fields. |
| Write trap | Prompt access defaults to Read. After one Read turn, a Write prompt is refused with "This session cannot change access. Its source remains unchanged.", so a session started with the default becomes permanently read-only. |
| Progress and liveness | Nothing indicates progress after sending. A published Specialist result appeared only after a manual "Refresh current state". The project's own acceptance script retries "Refresh current state" up to eight times to send or approve (`frontend/browser/verify-acceptance.py:50-108`). |
| Files | There is no changed-files list. "Compare HEAD and Working" shows two clipped full copies with no line diff. The "Modified" badge appears twice. `.git` is listed. |
| Close and outages | A close request was accepted with its confirmation box unchecked. After the provider confirmed closure, "settlement pending" and "previous outcome is unresolved" alerts remained until a page reload. On a provider disconnect, the loaded conversation disappeared behind five alerts. |
| Phone | The first viewport is all status panels. The prompt sits at y≈1290 on a 2462 px page. Prompt History shows raw UTC ISO timestamps. |

### 2.2 Live installation, read-only inspection on 2026-10-09

- App bundle. Master runs a hand-assembled temporary Gul.app bundle that
  lives outside the repository. The repository has no packaging script.
- Launch flags. The app is started with one `--workspace-root` and one
  `--policy`, and without `--tailnet-host`. The phone path has never run live.
- Database.
  - `gul.sqlite` is at schema version 12, although the documentation says 10.
  - It holds one workspace, two bound sessions and one permanent
    `outcome_unknown` submit attempt, the P0 failure below.
  - Four controller-carrier directories exist.
  - Nothing has been written since 2026-10-08.
- Tailscale.
  - Tailscale is 1.102.4, which matches the pin.
  - Another project serves `:443` with Funnel enabled. The current validator
    (`internal/deployment/serve.go`, `internal/host/tailscale.go:85`) rejects
    any node-wide `AllowFunnel`, so remote readiness cannot pass on this node.
  - Port 8448 is free for Serve.
- Inspection footprint. The inspection was read-only, and file
  modification times were unchanged afterwards.

### 2.3 Frontend (`frontend/src`, about 2.4k non-test lines)

- Conversation order. The conversation pages oldest-first, 50 entries at a
  time, and resets to page one on every event. After roughly 12 to 15 turns, the
  newest answer is unreachable (`internal/history/service.go:246`,
  `frontend/src/conversation-panel.tsx:56-67,135`).
- Answer rendering. Answers render as a 1 KiB preview in a `<p>`, which
  drops line breaks. The full text is an unformatted `<pre>` with no Markdown.
- Reload on every event.
  - `session-detail.tsx` holds about 35 `useState` hooks and reloads everything
    on every payload-free event, which costs 6+N RPCs (`:110-158`).
  - Approval cards unmount during these reloads, so typed answers are lost.
- Missing basics.
  - There is no routing or deep linking, no design tokens and no light theme.
  - The UI is English only, and the stylesheet is 126 lines.
  - Production never passes `writerActive` (`gul.tsx:37`), so the preview
    warning that E7-T1 claims never appears.

### 2.4 Backend (about 22.9k non-test lines; main items re-checked in code)

- P0: submit outcomes become permanently unknown.
  - Every Submit error other than `RUN_STATE_CONFLICT` becomes unknown
    (`internal/mutation/submit.go:159-165`).
  - Reconciliation always returns unknown
    (`internal/mutation/contractprovider/submit.go:110-112`).
  - The session's submit and close then stay blocked forever
    (`internal/storage/action.go:89-115`).
  - Dolgorae, however, supports same-key, same-request replay of SubmitTurn
    (Dolgorae `docs/specs/README.md`, the mutation-policy section). The
    permanent block is Gul's own choice.
- P0: one session stalls all. `internal/composition/runtime.go:245-301`
  runs `Recover(all)` whenever any session is not ready. That resets every gate
  (`internal/reconnect/reconnect.go:180-200`) and flips pending attempts to
  unknown (`internal/storage/reconnect.go:39`).
- P0: self-inflicted throttling.
  - Browser product requests share one global window of 120 per minute
    (`internal/delivery/api/auth.go:193`).
  - Every product RPC first calls `GetCapabilities`
    (`internal/app/core.go:200`), behind a 250 ms per-key floor
    (`internal/gateway/client.go:98,275-309`).
  - A one-second background sync re-reads every session ever bound, including
    closed ones.
- P0: supervision does not recover.
  - A failed initial provider start is never retried
    (`internal/gateway/gateway.go:150-162`).
  - A failed first handshake never assembles the runtime
    (`internal/host/gateway.go:55`).
  - A deleted workspace root breaks launch.
- P1: refresh lock and stream churn.
  - Actions require the timeline cache to equal the run head
    (`internal/storage/action.go:85-88`), so any event disables send, approve
    and interrupt.
  - Heartbeat head mismatches restart the event stream
    (`internal/observation/bridge.go:236`).
  - Concurrent remote requests get 503 while a Serve inspection runs
    (`internal/host/remote.go:42`).
- P1: no observability. The backend has a single `slog` call, and provider
  stderr is discarded.
- P2: time bombs.
  - The self-signed certificate is valid for one year, with no rotation, and
    the host refuses to start after it expires
    (`internal/host/private.go:115,141`).
  - The journal, attempt and session tables are never pruned.
  - Image staging directories leak toward their cap.
- Configuration.
  - Workspace roots and policies come only from CLI flags and are not
    persisted.
  - The native folder picker is unwired.
  - Unlisted policies are refused (`internal/launch/launch.go:111`), although
    Dolgorae itself validates policies.
- Not a blocker. Dolgorae resolves permission and MCP requests itself as
  `unsupported_request`, so they are display-only.

### 2.5 Specification and process

- Volume. Documentation is 7,497 lines, and 55 of 139 commits are `[INT]`.
- No usability channel. Usability problems had no way in before E9; for
  example, E8-FB-005 waits for "confusion" during device acceptance.
- Real-use fixes. Five fixes landed right after real use on 2026-10-09:
  - native HTTPS navigation;
  - refused shared read-only submissions;
  - a refusal that blocked every later submission;
  - the missing workspace-registration UI;
  - routine turn-completion notices flooding the conversation.

## 3. Decisions

### 3.1 Approved by Master

| Topic | Decision |
| --- | --- |
| Scope | Rewrite the frontend presentation layer and add the backend APIs the screens need. |
| State layer | Redesign the session-state, sync and retry layer. Keep gateway, controller (carriers), auth, files, host, workspace, deployment, desktop, launch (with changes), the delivery boundary and the storage core. |
| Process | Lightweight rebaseline: safety invariants plus user scenarios, with usability scenarios as acceptance criteria. |
| Dolgorae | Keep v0.1.3 unchanged for phase 1. Build the activity view from events it already emits; token-level text streaming is a later Dolgorae follow-up. |
| Devices | Phone (iPhone) first; tablet and desktop are adaptive expansions. |
| Language | Korean UI by default, with all copy in one message catalog. |
| Notifications | PWA Web Push for "approval needed" and "turn finished or failed", with a minimal encrypted payload. |

### 3.2 Design adjustments approved with the plan

- Server-side drafts.
  - Drafts live in a per-session `drafts` table, so a draft survives iOS
    evicting the backgrounded PWA.
  - The submit path never reads this table. An accepted send deletes the draft,
    and logs redact it.
  - Browser storage stays forbidden.
- No "send when idle" or "interrupt then send".
  - The Dolgorae consumer contract (Section 4 of `gul-consumer-v1.md`) forbids
    automatic sending or interrupting on state change, so invariant 47 stays.
  - Instead, the composer is always editable, Send enables the moment it is
    allowed, and a push notification marks turn completion.
- `config.json`. The configuration file uses the Go standard library, so it
  adds no dependency.
- Development instance. Non-release builds use
  `~/Library/Application Support/Gul-dev` on port 17424 and refuse the
  production directory. Rehearsals use a separate data copy on port 17425.
- Live cutover in M3. It follows a thin end-to-end slice (M1), a device and
  real-provider check (M2), and a cutover rehearsal under an isolated HOME
  with the real Dolgorae binary. Real use then shapes M4 onward. Final
  qualification is M7.
- Vertical slices. The new engine and a minimal UI grow together in small
  end-to-end steps. M1 delivers create, send, approve and the next
  instruction before any area is broadened, so direction errors show up early.
- Unknown submit outcomes resolve through the provider. Same-key replay is the
  central path; text matching never resolves an attempt (Section 5.1).
- Storage classes. The conversation cache and drafts may be stored; protected
  interaction answers, credentials and reasoning never are (Section 5.1).
- Minimal bridge first. M0.1 links the current source-of-truth documents to
  this rebuild. The documentation consolidation waits until M7, so reducing
  line counts never delays product work (Section 5.4).
- Rollback restores only Gul-owned data. It never restores Dolgorae's own
  state, and the new app never modifies carriers that existed before the
  cutover (Section 7).

### 3.3 Pending confirmations

These two relaxations are security-relevant. Master confirms each before
implementation. Item 1 is needed before the first iPhone check over Serve
(M2.0); item 2 is needed before Gul admits a Dolgorae binary other than the
pinned one (M5.4).

1. Narrow the Funnel ban to Gul's own endpoint.
   - Gul stays non-public: its own Serve port must not allow Funnel, and any
     request carrying `Tailscale-Funnel-Request` gets 403.
   - Other projects may keep Funnel on other ports.
   - Tailscale must be at least 1.102.4, with matching CLI and daemon versions,
     instead of an exact build pin.
2. Replace the exact Dolgorae binary hash pin and the 14 MB per-start copy.
   - The new admission checks are:
     - ownership and permission checks on the executable and its parent
       directories;
     - a version in [0.1.3, 0.2.0);
     - a descriptor SHA from the contract-lock set;
     - protocol 1;
     - the credential-schema digest;
     - the 27-method profile.
   - A strict-hash mode remains as a desktop-only option.
   - Rationale: the hash pin only stops a same-user attacker who could alter
     Gul as easily, and it blocks Dolgorae bug-fix releases.

## 4. Target scenarios (acceptance criteria)

Measure each scenario on a real iPhone (393×852 class) and a desktop
(1440×900).

| ID | Scenario | Criterion |
| --- | --- | --- |
| S1 | First run. On the Mac, a wizard sets the password, detects the Dolgorae path, picks a folder with the native picker, chooses the default Profile and Policy, and shows how to connect a phone (address and QR). | No CLI flags; under 5 minutes |
| S2 | New session. Home, then New session, then workspace (last used preselected), then mode (can edit files by default), then prompt, then start. Advanced options are collapsed with defaults filled in. | 3 taps plus typing |
| S3 | Watch progress. The newest message shows at the bottom. An activity card ("running `go test ./...` · 3 files changed") updates live. | Updates within 1 s; no refresh button |
| S4 | Approve. Push "approval needed", tap, card, "allow once". | 2 taps from the notification; median round trip 3 s |
| S5 | Next instruction. A draft can be written while a turn runs. Send enables as soon as the turn ends, and nothing is sent automatically. | 1 tap after completion |
| S6 | Review changes. Changes, file list, colored unified diff. | 2 taps; a 500-line diff paints in 1 s |
| S7 | Stop and close. Stop uses one confirmation sheet; Close lives in the menu. | 2 taps; no status text contradicts the state |
| S8 | Outages. The conversation stays visible under a banner. An unknown outcome offers "check again", which re-sends with the same key and cannot duplicate. | No permanent blocks; no lost data |
| S9 | Many sessions. Ten sessions and three clients for five minutes; one session's failure does not affect the others. | No 429 responses; lists in 1.5 s p95 |
| S10 | Long conversations. A session with 30+ turns opens on its newest answer, with Markdown and code highlighting. | Cold open in 2 s |

## 5. Design

### 5.1 Backend: replace the session engine, keep the safety core

#### New packages

- `internal/provider` (about 1.5k lines) is the only typed adapter over
  `contract/port`.
  - It decodes all 15 event variants, and unknown enums fail closed.
  - `Classify(err)` returns `Rejected`, `Unknown`, `RetrySameKey` or
    `Transport`, driven by
    `contract/upstream/dolgorae-grpc-error-mapping-v1.json`.
- `internal/engine` (about 3.2k lines) runs one actor per viewed, active or
  attention-needing session.
  - There is no global gate. Only gateway loss is global (`OFFLINE`); any other
    failure marks just that session `UNAVAILABLE`.
  - Resync order: `GetRun`, timeline from the stored cursor, cards, aggregate,
    then `WatchRunEvents(after, OPERATIONAL)`. `MINIMAL` is the fallback.
  - Commits are batched every 100 ms, and deltas are published only after
    commit.
  - The stamp-equality gate is removed. Every mutation is fenced by the
    provider's `expected_state_revision` or an idempotency key.

#### New tables

- `activity_events`
  - Holds commands (bounded, redacted argv plus exit status), changed paths
    (relative, excluding `.dolgorae/**`), usage and errors.
  - Reasoning is kept as a count only.
  - The key is (session, cursor). Retention is 30 turns per session.
- `conversation_items` is ingested forward and served newest-first. Text up to
  256 KiB is stored inline. The submit path never reads it.

#### Storage classes

| Data | Allowed at rest | Never stored in |
| --- | --- | --- |
| Accepted prompts and final answers | `conversation_items` in the SQLite file inside the 0700 data directory | logs, push payloads, attempt tables, browser persistent storage |
| Drafts and staged attachments | the `drafts` table and the private staging directory, until the prompt is accepted or the user discards it | logs, push payloads, browser persistent storage |
| Submit attempts | key, request digest, pre-dispatch head, revision and state | prompt text |
| Protected interaction answers | nowhere; they exist only in the single `ResolveInteraction` request body | SQLite, logs, caches, journals, browser storage |
| Controller credentials | carrier files only | SQLite fields, logs, browser, argv, environment |
| Carrier and socket absolute paths | memory only; SQLite keeps logical references | logs, browser |
| Password and session tokens | Argon2id hash and token hash | plaintext anywhere |
| Reasoning text | nowhere | everywhere |
| Push payload content | kind and opaque session ID only | any prompt, command, path or answer |

Retention: conversation items of a closed session are pruned after 30 days and
can be read again from Dolgorae while the Run exists. A draft is deleted when
its prompt is accepted (directly, by same-key replay, or by the user's manual
"it was accepted"), when the user discards it, when the session closes, or
after 30 idle days. A rejection or a manual "it was not sent" returns the
draft to the composer. Both retention periods are configurable. Tests use
canaries per class: prompt and answer canaries
may appear only in the allowed tables, while protected-answer and credential
canaries must appear nowhere.

#### Submit

1. The browser sends an `attempt_id`, and the idempotency key is
   `sha256(subject‖attempt)`.
2. Before dispatch, Gul records a `pending` attempt: the key, the pre-dispatch
   head and revision, and a digest of the identity Dolgorae uses for
   SubmitTurn replay. That identity is the canonical form of `message`,
   `write`, `images`, `model` and the resolved `effort` (`request_digest` in
   Dolgorae `src/turn.rs`). The attempt table holds no prompt text. Each
   session has at most one open attempt, and its composer stays blocked until
   the attempt resolves.
3. The result is classified:
   - a typed rejection is recorded as rejected, and the draft is kept;
   - `RUN_STATE_CONFLICT` is rejected as `STATE_CHANGED` with fresh state, the
     draft is kept and nothing is resent;
   - a provider `OUTCOME_UNKNOWN`, a timeout or a transport loss is unknown.

#### Unknown outcomes

Dolgorae journals every accepted SubmitTurn idempotency record and restores
the records after a restart; accepted records are never pruned
(`IdempotencyRecord` and `restore_turn_receipt_maps` in Dolgorae
`src/turn.rs`). Replaying the same key with the same request returns the
original receipt, or the terminal result when the turn has finished. A key
that was never accepted admits the request once. Resolution therefore goes
through the provider.

- Check again. The user starts a same-key replay with one tap; it never
  happens automatically. Gul rebuilds the request from the retained draft and
  staged attachments, recomputes the digest, and refuses the replay when it
  differs, for example after a draft edit or an expired image. The draft and
  the staged attachments are kept until the attempt resolves. Only an accepted
  outcome deletes them; any other outcome returns the draft to the composer.
- Provider still unsure. If Dolgorae reports `OUTCOME_UNKNOWN` for the key
  itself, Gul says that Dolgorae is still resolving it, and offers
  `ReconcileRun` only when the provider names it as the required action.
- Manual resolution. Without a usable request (the draft is gone or an image
  expired), the user decides after reviewing the conversation: "it was
  accepted" or "it was not sent".
- Retired keys. A dismissed or manually resolved attempt retires its key. Gul
  never reuses that key and never attributes a later conversation item to the
  retired attempt, so a later identical prompt cannot be taken as proof that
  the earlier one succeeded.
- No text matching. Gul never resolves an attempt by comparing conversation
  text.
- Scope. An unknown outcome blocks only that session's composer; closing stays
  available with consent.
- Legacy attempts. Unknown attempts migrated from schema v12 have no digest
  and no retained text, so they resolve manually.

#### Close and interrupt

- Consent. Active work requires interrupt consent.
- In progress. On `SESSION_CLOSE_IN_PROGRESS`, Gul polls the aggregate
  every 5 s while the session is viewed and every 2 minutes otherwise, and
  never resubmits.
- Lost response. Gul reads `close_intent`.
- Stuck in SETTLING. If the session stays SETTLING for more than 10 minutes
  with required action NONE (E2-FB-013), Gul shows "needs attention" and may
  hide it locally. It never claims closure.
- Interrupt. Interrupt is tokenless and revision-fenced.

#### Write mode chosen at creation (`session_modes`)

The per-prompt Read/Write choice goes away. This rests on these v0.1.3 facts:
`first_write_via_submit_turn=true`, `threadless_acquire_write=false`, access
transition unverified, and no writer on the shared lane.

| Mode | Behavior |
| --- | --- |
| Can edit | Dedicated lane. The first turn is a threadless `SubmitTurn(WRITE)`, and later turns stay WRITE. `WRITER_BUSY` is a definitive rejection that names the session holding the writer. |
| Read-only | READ, on a dedicated lane by default. The shared lane is an advanced option. |

Migration of existing sessions: shared or reader sessions become read-only; an
active writer becomes can-edit; a threadless session asks once, on first send.

#### Host and gateway

- Supervisor.
  - Retries with jittered backoff from 1 to 30 s, including the initial start. A
    missing executable is retried every 60 s.
  - Exhausting the restart budget starts a 5-minute cooldown, after which
    restarts resume.
  - The engine is assembled regardless of the first handshake.
  - `internal/recovery` is deleted.
- Orphaned gateways. Gul verifies a leftover gateway through `owner.json`,
  then sends SIGTERM and, if needed, SIGKILL. It never unlinks the socket.
- `internal/logging`.
  - Writes `~/Library/Logs/Gul/gul.log` (mode 0600, 10 MiB × 5 rotation).
  - Captures provider stderr line by line.
  - Redacts tokens, carrier and socket paths, and prompt or answer text.
- Certificate. The certificate is reissued at startup when fewer than 30
  days remain, valid for 825 days.
- `internal/config` (`config.json`).
  - Mode 0600, atomic writes, revisioned.
  - Flags override it, and the current flags are imported on first run.
  - Workspace roots and the Dolgorae path are editable only from the desktop
    origin.
- Tailscale and Dolgorae admission. These follow Section 3.3. Serve is
  inspected in the background every 30 s, and the last good result is kept for
  2 minutes.

#### Budgets

- Browser to Gul, per auth session.
  - Reads: 30/s with a burst of 90. Mutations: 2/s.
  - Streams: 3 per session, 12 in total.
  - Login: 5/min, counting failures only.
- Gul to Dolgorae.
  - The per-key floor, the 16/s window and the per-request capability probe
    are removed. Single-flight for identical reads stays.
  - Concurrency: 8 reads, 4 mutations, at most 6 streams.
- Polling.
  - Viewed sessions and sessions with work in progress (an active turn, a
    pending interaction, or active or unsettled aggregate members) are
    event-driven. Beyond the stream cap they are polled at least every 10 s
    (REQ-PROJ-013).
  - Fully idle sessions are polled every 10 minutes.
  - Closed sessions are never polled.

#### Package plan

| Action | Packages |
| --- | --- |
| Keep | auth, controller, files (plus changed files), workspace (live roots), deployment, desktop (picker bridge), app, delivery/web, domain, contract/port |
| Modify | gateway (+700 lines), host (+300), launch (+120), delivery/api (boundary kept; v2 handlers about 2k; limits), storage (+1.1k/−1.8k), cmd/gul |
| Add | provider, engine, push (about 600), config (about 350), logging (about 300) |
| Delete in M7.3 (unmounted at the cutover) | composition, reconnect, observation, action, mutation, replay, sessionclose, session (types move to controller), history, interaction (card parsing moves to provider), interrupt, recovery, submit, operation, presentation. About 8.9k source and 9k test lines. |

### 5.2 API: new `gul.v2` package (`api/proto/gul/v2/`)

Most RPCs change meaning, and the bundle and server ship together with no
outside clients, so the cutover (M3) stops serving v1 and M7.3 deletes it.
`AuthService` is copied
unchanged, which keeps the cookie, CSRF and Origin boundary intact.

| Service | RPCs |
| --- | --- |
| Session | `ListSessions` (state, attention reasons, last activity, pending approvals, preview of at most 200 characters, mode, unread); `GetSession` (send eligibility and blocker, cards, actions, close-consent need, writer holder); `CreateSession` (workspace, mode, `attempt_id`, optional first prompt, overrides); `RecoverCreation`; `Submit`; `ResolveUnknownSubmit`; `Interrupt`; `CloseSession`; `Reconcile`/`Recover`; `ReleaseWriter`; `UpdateSession`; `SaveDraft`/`GetDraft` |
| Conversation | `ListConversation` (before/after cursors, newest-first, at most 100); `ListActivity`; `ListResults`; `ReadOriginal`/`ReadResultChunk` (length- and SHA-verified, 64 MiB cache) |
| Interaction | `GetInteraction`; `ResolveInteraction` (protected answers are never stored or replayed) |
| Events | `Watch(stream_id, after_seq)` streams typed deltas: summary, state, conversation, activity, interaction, attempt, health, resync and heartbeat. `Focus` reports the viewed sessions and their visibility. An in-memory hub with a 1k ring buffer replaces 50 ms SQLite polling. |
| Workspace | list, browse, register; `RegisterFromNativePicker` (NSOpenPanel; no path reaches the browser) |
| Settings, Health | `Get`, `Update(patch, revision)`, `ListProfiles`; `GetHealth` (codes only; copy lives in the frontend catalog); `RetryProvider` |
| Files | existing calls plus `ListChangedFiles` (Git status plus the session's workspace changes), bounded diff, `.git` excluded; `StageAttachment`/`DiscardAttachment` (at most 4 MiB, sha256, TTL); `SubmitImage` is a workspace path or an attachment ID |
| Push | `GetVapidKey`, `Subscribe`, `Unsubscribe`, `SendTest` |

#### Create-session defaults

| Setting | Default |
| --- | --- |
| Profile | the saved setting, else the only compatible profile |
| Model | the saved setting, else `is_default` |
| Effort | the saved setting, else medium |
| Policy | the saved setting |

- The unlisted-policy check at `internal/launch/launch.go:111` is removed,
  because Dolgorae validates the policy at StartRun.
- Typed StartRun rejections are reported as rejections. Only ambiguous results
  become unknown.

#### Push

- Keys and encryption: a VAPID P-256 key, with RFC 8291/8292 implemented on
  the standard library.
- Endpoints: Apple, FCM and Mozilla only.
- Payload: `{"v":1,"k":"approval|done|failed","s":id}`, never prompt, command
  or path text.
- No push is sent while the user is viewing that session. Subscriptions that
  return 410 are pruned.

### 5.3 Frontend: full rewrite

#### Technology

- Keep React 19, TypeScript, the Bun build and the embedded checked bundle.
- Development server: `frontend/scripts/dev.mjs`, serving HTTPS with HMR and
  proxying to the Go host.
- Routing: a small typed router of about 150 lines.
- Server state: TanStack Query v5, with mutations set to `retry: 0`.
- Styling: plain CSS with custom-property tokens and `@layer`.
- Markdown: the `marked` lexer with our own allowlisted React renderer. Raw
  HTML stays text.
- Code highlighting: `lowlight`, which produces a tree and is CSP-compatible.
- Diffs: our own unified-diff view.
- Copy: a typed Korean catalog in `frontend/src/i18n/ko.ts`, where every enum
  is mapped with `satisfies Record<Enum, string>`, so a missing value fails
  type checking.
- Budget: JS at most 200 KB gzip, CSS at most 20 KB gzip, no web fonts
  (because of the CSP).

#### Repository constraints to change (with the first UI in M1)

- Package validators. Add the new packages and the `dev` script to the
  dependency allowlist and the tsconfig validators. M7 replaces those
  validators with exact pins and a frozen lockfile.
- Banned browser APIs. Keep the scan in
  `scripts/test-foundation-boundaries.mjs` until M7.3 moves it to
  `internal/archtest`.
  - Keep banning `fetch(`, `WebSocket`, `localStorage`, `indexedDB` and
    `import(`.
  - Add `sessionStorage`, `innerHTML` and `dangerouslySetInnerHTML`.
  - Allow push registration only under `frontend/src/platform/`, in M6.
- Asset delivery (`internal/delivery/web/bundle.go`). Keep the CSP. Serve
  assets with `no-cache` instead of `no-store`, a manifest-SHA ETag and
  precomputed gzip, so each launch stops re-downloading 416 KB.
- Service worker (`frontend/service-worker.js`). Still no CacheStorage.
  M6 adds `push` and `notificationclick` handlers and a synthesized offline
  page.

#### Screens and routes (phone-first)

| Route | Content |
| --- | --- |
| `/` Inbox | "Needs you" items with inline allow and deny, failures, unknown outcomes and unseen completions; recent sessions with a state pill, relative time and two-line preview |
| `/sessions` | Filters, search, grouping by workspace, favorites and archive |
| `/s/:id` | App bar (name, mode chip, state, menu) and tabs (conversation, changes, files). Bottom-anchored timeline: prompt, activity group (collapsed after the turn), inline approval cards, Markdown answer, then a footer such as "done · 2 min · 3 files". "New messages" and "approval waiting" pills. Sticky composer with attachment, auto-growing textarea and send/stop; photos, camera and paste are resized to a 2048 px JPEG on the client. |
| `/new` | Workspace, mode cards, first prompt, collapsed advanced settings with plain labels and server defaults |
| `/s/:id/changes`, `/s/:id/files`, `/w/:wid/files` | Changed files with +/−, diffs, browser; `.git` hidden; one status badge |
| `/s/:id/history`, `/s/:id/results/:rid` | Sent prompts; Specialist results |
| `/settings/*` | Health in plain Korean, workspaces (Finder picker on the Mac), defaults (Enter-to-send, theme), notifications, sign out |
| Login, setup | A centered card; setup is a Mac-only wizard |

Layouts: the phone uses bottom tabs (inbox, sessions, settings); a tablet uses
a rail, list and detail; the desktop (1024 px and up, including the Wails
window) uses a 280 px sidebar, a timeline of at most 760 px and a 400 px
inspector. URLs are the same at every size.

#### Interaction rules

- Errors. Show one inline error per region, with a retry or "check on the
  Mac". Never stack alerts or remove content already shown. Every typed error
  and blocker maps to Korean catalog copy.
- Unknown outcomes.
  - Never show "sent", "closed" or "stopped" for an unconfirmed result.
  - Show an amber "needs checking" state with three actions: check again
    (the same request with the same key), resolve manually after reviewing
    the conversation, and restore to draft. Nothing is resent automatically.
- Stop and close.
  - Both use a single ConfirmSheet. Closing during a running turn requires a
    "stop running work and close" switch.
  - Status text is tied to the state version, so no stale alerts survive.
  - The writer concept is never shown.
- Approval cards.
  - Show the command as a quoted shell string (`$ git push origin main`), the
    location, an expiry countdown and a colored diff.
  - Cards are keyed by ID, so updates never remount them or lose typed answers.
- iOS notifications. Explain Add to Home Screen, request permission inside
  the tap handler, then offer a test notification. This is hidden in Wails.
- Offline. Keep cached content under "disconnected · info from 3 minutes
  ago". Reconnect with a 1/2/5/10/30 s backoff, and immediately when the app
  becomes visible.
- IME. Reuse `ime-submit.ts`.
  - On touch keyboards, Enter inserts a newline.
  - On hardware keyboards, Enter sends, Shift+Enter inserts a newline, and
    Cmd+Enter always sends.
  - Never send during composition.

#### Design system

- Tokens:
  - light and dark themes;
  - 4 pt spacing;
  - radii of 6, 10, 14 and 20;
  - motion durations of 120, 200 and 320 ms, respecting reduced motion;
  - touch targets of at least 44 px.
- Fonts: `-apple-system, "Apple SD Gothic Neo", "Pretendard", system-ui`, with
  `word-break: keep-all`.
- iOS: `viewport-fit=cover`, inputs of at least 16 px, `100dvh`, safe-area
  insets, and a `visualViewport` keyboard inset.
- Accessibility: `lang="ko"`, ARIA tabs, and one polite plus one assertive live
  region.
- Components: AppShell, Button, Tabs, Sheet, ConfirmSheet, StatusPill, Banner,
  InlineError, EmptyState, Skeleton, Toast, Markdown, CodeBlock, DiffView,
  Composer, ActivityGroup, InteractionCard, UnknownOutcomeCard, JumpPill,
  ConnectionBanner and NotificationOnboarding.

#### Data layer

- Stream. One StreamController owns the multiplexed stream.
  - Per-delta pure reducers apply a delta only when its entity version is
    newer, coalesced per frame.
  - A gap invalidates only the affected queries and keeps the data on screen.
  - A 45 s heartbeat watchdog detects dead connections.
- Paging. Load newest first and fetch older pages with `before`.
  - `?entry=` opens a detached view around one entry, with a jump to latest.
  - Safari needs manual scroll anchoring.
- Sending. An optimistic "sending" bubble stays until the server confirms
  the same `attempt_id`.

#### Reuse

- Keep as is: `auth-client.ts`, `operator-clients.ts`, `ime-submit.ts`,
  `paged-provider-list.ts`, `native-bootstrap.ts`.
- Generalize `prompt-original.ts` into a verified artifact reader.
- Extract only these parts:
  - the classification logic in `domain-errors.ts`;
  - `imageDataURL` from `safe-markdown.tsx`;
  - the launch helpers from `launch-selection.tsx`;
  - `collectAnswers` and `sendInteractionResponse` from
    `interaction-card.tsx`;
  - `validSetupPassword` from `first-run-setup.tsx`.

#### Delete

- Components: `session-detail`, `conversation-panel`, `operator-app`,
  `writer-*`, `provider-*`, `runtime-choices`, `workspace-registration`,
  `prompt-history`, `specialist-results`, `file-pane` and `file-preview`.
- App files: `app.tsx`, `auth-app.tsx` and `styles.css`.
- Tests: the static-markup tests.
- Harnesses: `frontend/browser/`, once scenario tests replace it.

### 5.4 Documentation and process rebaseline

The documentation work happens in two steps. M0.1 adds only a minimal bridge,
so that the current source-of-truth documents name this rebuild as the next
work. The consolidation in the rest of this section happens in M7, after the
product works, so reducing line counts never delays product work.

#### Minimal bridge (M0.1, registered)

- Required Specifications Section 1.1 and ADR-0055 adopt the invariant changes
  and requirement amendments below for E15 work. Pending amendments take
  effect only after the corresponding Section 3.3 confirmation. Unchanged
  requirements remain authoritative. The old tables preserve accepted scope;
  E9 qualification owners alone move to E15-T18/T19/T20.
- The roadmap registers E15-T1..T20, appends their permanent identities and
  retires E9-T1..T3 without completing them. Next is E15-T1; Active Task is None.
- Architecture, implementation memo and AGENTS distinguish the approved
  rebuild target from the implemented legacy application.
- The SOT checker accepts E15's rebuild dossier while retaining the existing
  shared-dossier policy for other pending Epics, ID/owner/order checks and
  negative fixtures.
- Current lifecycle authorities, checks and Podway Procedures stay in place
  until final E15 audit, Master acceptance and closeout. M7.4 prepares the
  replacement system; removal happens only after those gates.
- `bash scripts/check-sot.sh` and `node scripts/test-sot.mjs` verify registration.

#### New document set (M7, about 1.3k lines, down from 7.5k)

| Document | Size | Content |
| --- | --- | --- |
| `PRODUCT.md` | ~250 lines | Scenarios with tap and time budgets, and e2e IDs |
| `INVARIANTS.md` | ~180 lines | Invariants, Dolgorae constraints, a security table with a guard-test column |
| `ARCHITECTURE.md` | ~300 lines | |
| `DECISIONS.md` | ~200 lines | About 27 retained ADRs at four to eight lines each, plus the new decisions |
| `ROADMAP.md` | ~120 lines | |
| `docs/OPERATIONS.md` | ~110 lines | |
| `TESTING.md` | ~60 lines | |
| `AGENTS.md` | ~45 lines | |

#### Archive and removal (after final E15 audit/closeout)

- E15-T17 prepares the replacement files and checks. Complete the final audit,
  Master acceptance and lifecycle closeout under the current authorities first.
  Promote retained evidence, Task dispositions and feedback into the new set
  before removing their previous owners. The ~1.3k-line budget applies to the
  new active document set, excluding historical archives.
- Tag `legacy/sot-2026-10` only with separate approval.
- Move `required-specs.md`, the ADRs and `architecture.md` to `docs/archive/`
  as non-authoritative rationale.
- Delete `roadmap.md`, `implementation-memo.md`, `docs/todo/` (including this
  dossier, once its remaining checklist and log move into `ROADMAP.md`),
  `task-identities.json` and `deferred-feedback.md`.
- Carry E8-FB-006, E8-FB-010, E8-FB-021 and E14-FB-014 into `ROADMAP.md`.

#### Invariants in `required-specs.md` Section 4 (49 in total)

- Keep (30): 1, 2, 5..8, 10, 12, 15, 16, 18, 19, 21..26, 28, 30..32, 35,
  38..41, 45, 47, 48.
- Rewrite (6):
  - 9: show access exactly as Dolgorae reports it, and derive write intent from
    the mode chosen explicitly at creation.
  - 17 and 44: persist the key and the request digest before dispatch;
    attempt records never hold prompt text; nothing is resent
    automatically, and a same-key resend is user-initiated and
    digest-checked.
  - 27: fail closed per action and session, never globally.
  - 29: a pending approval becomes visible within 10 s.
  - 33: the slow-consumer clause moves to the architecture.
- Drop (13):
  - 3 and 4: duplicates.
  - 11 and 20: scope statements.
  - 13, 14 and 49: deferred Gorae and Podway work.
  - 34: becomes a contract constraint.
  - 36 and 37: move to the architecture and tests.
  - 42 and 43: stamp convergence is removed.
  - 46: an implementation detail.

#### Requirement amendments (text checked against `required-specs.md`)

| Requirement | Amendment |
| --- | --- |
| REQ-OUT-004 | Show `safe_command`, exit status, changed paths and FileService diffs. Reasoning stays out. |
| REQ-PROJ-011 | Use the `OPERATIONAL` projection when v0.1.3 provides it (checked against the real binary in M2.3). |
| REQ-UI-001..004, 009, 010 | Replace with scenarios. Keep 006..008 as scenarios. |
| REQ-DIRECT-009 | Use remembered defaults; details go under "advanced". |
| REQ-PROMPT-001 | Becomes a filter inside the conversation. REQ-PROMPT-004 stays. |
| REQ-NET-004 | Pending Section 3.3 item 1: scope the Funnel check to Gul's endpoint and require a minimum Tailscale version. |
| REQ-AUTH-004 and ADR-0013 | Per-session buckets instead of global windows; the login limiter counts failures only. |
| REQ-PROJ-012, 018, 019; REQ-REC-005, 006, 009; REQ-RUNTIME-015 | Replace global gates and stamp convergence with per-session isolation; blocking stays scoped to the affected session. |
| REQ-REC-007 | An outcome stays unresolved until the provider resolves it (same-key replay or a snapshot) or the user records a manual resolution. The UI labels a manual resolution as the user's decision, never as provider confirmation. |
| REQ-REC-011 | StartRun keeps its bounded replay store. For SubmitTurn the attempt keeps only the key and the request digest. The server-side draft is user content; a same-key resend after a restart is user-initiated and digest-checked, and nothing is replayed automatically. |
| REQ-DATA-004 | Follow the storage classes (Section 5.1). The conversation cache and drafts get configurable retention, 30 days by default. The replay-store limits (owner-only, 72 hours, purge at startup and every six hours) keep applying to StartRun replay material. |
| REQ-PROJ-005 | Gul SQLite may also own drafts, session modes, the activity and conversation caches, push subscriptions and the VAPID key. |
| REQ-PROJ-009 | Resume cursors stay in one checkpoint store; cached activity and conversation rows may carry their cursor as identity. |
| REQ-DIRECT-004 | The browser's Submit carries no intent. Gul derives the explicit `write_intent` it sends to Dolgorae from the mode chosen at creation. |
| REQ-DIRECT-006 | Eligibility is computed per session from the latest snapshot and is advisory. Advertised capability is still required, and the provider's revision fencing rejects stale actions. |
| REQ-DIRECT-011 | An image reference is either a workspace path or a Gul staging attachment ID. |
| REQ-WRITER-001, 002, 008 | Writer details move to the session details view. The mode chip shows the creation-time mode, the access state is shown exactly as Dolgorae reports it, and the engine's per-session eligibility replaces the closed evaluator. |
| REQ-RUNTIME-018 | Initial start failures are retried too. Budget exhaustion starts a 5-minute cooldown; protocol incompatibility still stops restarts. |
| REQ-API-009, 010, 011 | Replaced by the `gul.v2` Session and Conversation services (Section 5.2). |
| REQ-QA-003, 006 | Browser coverage comes from the scenario suite (Section 4). Release acceptance is redefined in M7. |
| REQ-RUNTIME-003, 008; REQ-CONSUMER-003 | Pending Section 3.3 item 2: admit the binary by ownership, version range, descriptor SHA and contract checks instead of the exact artifact. |

#### `AGENTS.md` (replacement prepared at T17, promoted after closeout)

- Keep:
  - Korean polite speech and the "Master" address;
  - the core behavior rules;
  - the commit header tags;
  - the contract and API regeneration rules (`make generate-contract` and
    `contract-check`, `make generate-api` and `api-check`);
  - generated gRPC only in production.
- Remove:
  - the source-of-truth precedence;
  - the single active-task slot;
  - the task registry;
  - the required `Aquarium-*` trailers;
  - the mandatory Podway and Aquarium handlers.

#### Tooling (M7 preparation and final closeout)

- After final audit/closeout, delete:
  - `scripts/check-sot.*`, `scripts/test-sot.mjs`, `scripts/validate-*.mjs`,
    `scripts/test-validate-*.mjs`, `scripts/test-toolchain-check.sh` and
    `scripts/test-contract-command.sh`;
  - `docs/task-identities.json`;
  - `.podway/procedures/` and `.podway/config.yaml` (regenerable through
    `aquarium:dev-setup`);
  - `frontend/browser/verify-*.py`, once e2e replaces them.
- Replace `scripts/test-foundation-boundaries.mjs`, which hardcodes about 30
  `internal/*` directories and fails once packages are deleted, with
  `internal/archtest`, which uses `go list -deps`. Do this in the same change
  that deletes the replaced packages (M7.3).
- Added earlier, when first needed. The current Makefile validator must
  accept the new targets until M7 removes it.
  - `scripts/backup-gul.sh` (M0.3).
  - `e2e/`, Playwright over the fixture's stdin protocol, run by a new
    `make test-ui` target (M1.6).
  - `scripts/check-scenarios.mjs`, which requires every scenario ID to appear
    in a test title (M1.6).
  - `scripts/package-app.sh` and `make app` (M3.1).
- Mulgae and Gaori stay as optional tools.

## 6. Milestones and task checklists

The order follows vertical slices:

1. Preserve the legacy installation and isolate development.
2. Build one thin end-to-end loop, with the new engine and a minimal UI
   growing together.
3. Check that loop on the iPhone and against the real provider.
4. Cut over.
5. Expand.

Each milestone ends with a demonstration to Master on a device.

### 6.1 Registered Task and scenario ownership

The [canonical E15 table](../roadmap.md#e15-rebuild-gul-for-everyday-remote-use)
owns lifecycle and dependencies. All Tasks are Post-release Planned at
registration, in T1..T20 order; each depends on its predecessor and T1 depends
on completed E2-T3. Post-release phase grants no real-provider authorization.

| Roadmap Task | Technical checklist ownership |
| --- | --- |
| E15-T1 | M0.2..M0.4; preservation, backup and scratch data restore |
| E15-T2 | M0.5; development isolation and logging |
| E15-T3 | M1.1; reliability, assembly and rate limits |
| E15-T4 | M1.2/M1.7; read portions of M1.4/M1.5, including Watch and ReadOriginal |
| E15-T5 | Create/recover/submit/drafts/unknown portions of M1.3..M1.5 |
| E15-T6 | Interaction/interrupt/close portions of M1.3..M1.5 |
| E15-T7 | M1.6 and all M1 exit criteria |
| E15-T8 | M2.0..M2.4, including Section 3.3 item 1 confirmation |
| E15-T9 | M3.1/M3.2; app packaging and isolated real-binary rollback rehearsal |
| E15-T10 | M3.3/M3.4; approved live cutover and iPhone use |
| E15-T11 | M4.1..M4.3; activity, changes and files |
| E15-T12 | M4.4/M4.5; results and attachments |
| E15-T13 | M5.1..M5.3/M5.5, excluding UpdateSession/ReleaseWriter |
| E15-T14 | M5.4/M5.6 and M5.2 session mutations; Section 3.3 item 2 confirmation |
| E15-T15 | M6.1..M6.4 and M6 exits |
| E15-T16 | M7.1..M7.3; operations, migration 14 and legacy code removal |
| E15-T17 | M7.4 preparation; current authorities remain until final closeout |
| E15-T18 | M7.5 integration/fault checks and inherited E9-T1 requirements |
| E15-T19 | M7.5 security/canary checks and inherited E9-T2 requirements |
| E15-T20 | M7.5 device/soak/rollback/release readiness and inherited E9-T3 requirements |

Tick a split M item only when every owning Task's portion is verified. M0.1 is
registration work outside the product Task list; it completes no E15 member.

| Scenario | Initial coverage and completion owner | Final qualification |
| --- | --- | --- |
| S1 | E15-T13; first run and phone workspace addition | E15-T20 |
| S2 | E15-T7; new-session fixture, real-binary check at T8 | E15-T18/T20 |
| S3 | E15-T7 conversation only; E15-T11 completes activity and timing | E15-T18/T20 |
| S4 | E15-T7 approval only; E15-T15 completes Push and notification budgets | E15-T19/T20 |
| S5 | E15-T7; busy draft and explicit next send | E15-T18/T20 |
| S6 | E15-T11; bounded changes/diff timing | E15-T18/T20 |
| S7 | E15-T7; consented interrupt/close and authoritative pending settlement | E15-T18/T20 |
| S8 | E15-T7; outage/unknown UI, real-binary same-key recovery at T8 | E15-T18/T20 |
| S9 | E15-T7; ten sessions, three clients, five minutes with no 429 | E15-T18/T20 |
| S10 | E15-T7; newest-first 30+ turns and cold-open budget | E15-T18/T20 |

E15-T19 qualifies security across all applicable scenarios. E15-T20 includes
actual iPhone, iPad, desktop, Wails and headless checks, a 24-hour three-client
soak with sleep/wake and gateway kill, plus rollback. A device demonstration
or early cutover does not complete the Epic or authorize publication.

### M0: Preserve, isolate and bridge

- [x] M0.1 Add the minimal source-of-truth bridge (Section 5.4): the note in
  `required-specs.md`, the ADR and the roadmap changes. `bash
  scripts/check-sot.sh` and `node scripts/test-sot.mjs` pass.
- [x] M0.2 Preserve the legacy app.
  - Tag `legacy/pre-rebuild`.
  - Copy the running bundle to `~/Applications/Gul-legacy.app`.
  - Record its sha256 and launch flags.
  - At preservation no original process was running. The observed installed
    bundle was copied; launch inputs were reconstructed from saved metadata,
    with that provenance recorded rather than claimed as an observed argv.
- [x] M0.3 Add `scripts/backup-gul.sh` with the carrier manifest (Section 7)
  and take the first backup.
- [x] M0.4 Run a restore drill on a scratch copy with the legacy build and the
  provider disabled. Both sessions must be listed and the carrier manifest
  must match. This drill proves data restoration only.
- [x] M0.5 Add the development guard (`Gul-dev`, port 17424, production
  directory refused) and `internal/logging`.

Exit criteria:

- The roadmap names the rebuild as the next work, and the source-of-truth
  checks pass.
- The restore drill passes.
- The legacy app still builds and runs unchanged.

### M1: Thin vertical slice on the fixture

Goal: create a session, send a prompt, approve a request and send the next
instruction, end to end, with the new engine and a minimal UI against the
fixture host.

- [x] M1.1 Make the reliability fixes the slice depends on:
  - gateway supervisor retry, including the initial start;
  - runtime assembly regardless of the first handshake;
  - removal of the per-request capability probe and the 250 ms per-key floor;
  - per-session rate limits;
  - a missing workspace root no longer blocking startup;
  - orphaned gateway handling.
- [x] M1.2 Add `internal/provider` and the engine core:
  - actors and resync;
  - event ingestion (`OPERATIONAL`, with `MINIMAL` as fallback);
  - the newest-first conversation cache;
  - the storage classes.
- [ ] M1.3 Add the loop's mutations:
  - create with defaults and session modes;
  - submit with attempts, same-key replay and manual resolution;
  - interaction resolution;
  - interrupt;
  - close, including consent, the in-progress and lost-response cases, and
    SETTLING;
  - server drafts.
- [ ] M1.4 Add the minimal `gul.v2` surface and its generated TypeScript
  client (`make generate-api`, `make api-check`):
  - `ListSessions`, `GetSession`, `ListConversation`, `Watch`;
  - `CreateSession`, `RecoverCreation`, `Submit`, `ResolveUnknownSubmit`;
  - `ResolveInteraction`, `Interrupt`, `CloseSession`;
  - `ReadOriginal`, `SaveDraft`, `GetDraft`.
- [ ] M1.5 Build the minimal UI:
  - tokens, app shell, router, query layer, and the Korean catalog for the
    slice;
  - the inbox and the sessions list;
  - the session view: bottom-anchored timeline, Markdown answers, approval
    card, composer with the IME rules, unknown-outcome card, and the Stop
    and Close ConfirmSheet;
  - new session.

E15-T4 completes the M1.4 read services, Watch, Focus and ReadOriginal, and the
M1.5 read shell, inbox, sessions and anchored Markdown timeline. M1.4 and M1.5
remain unchecked until their mutation and remaining UI owners complete.

- [ ] M1.6 Extend the fixture with scripted turns that produce final answers,
  approvals and lost submit responses, and with at least ten sessions. Add e2e
  at 390×844 and 1440×900 for S2, S3 without activity cards, S4 without push,
  S5, S7, S8, S9 with three clients, and S10.
- [x] M1.7 Add migration 13: additive, with an automatic `VACUUM INTO` backup
  and a v12 golden test. Legacy unknown attempts become manual-resolution
  items.

Exit criteria:

- The slice's scenarios pass on the fixture.
- Close shows pending until the aggregate confirms it, and no stale status
  text remains afterwards (S7).
- Ten sessions and three clients run for five minutes with no 429, and one
  broken session leaves the others usable (S9).
- A dropped submit response, recovered by same-key replay, yields exactly one
  Turn.
- Prompt and answer canaries appear only in `conversation_items` and
  `drafts`. Protected-answer and credential canaries appear nowhere.

### M2: Devices and the real provider

- [ ] M2.0 Get Master's confirmation of Section 3.3 item 1.
- [ ] M2.1 Implement the Funnel scope, the Tailscale minimum-version check and
  the background Serve inspection.
- [ ] M2.2 Check the slice on the iPhone against the fixture host, through
  Serve on a free port such as 8448. The Serve change needs Master's approval.
  Cover layout, Korean IME, touch targets and the keyboard inset.
- [ ] M2.3 Run the slice against the real Dolgorae binary under an isolated
  HOME, with the native fake app server:
  - the first WRITE;
  - an approval;
  - a gateway kill mid-submit, then recovery by same-key replay.
- [ ] M2.4 Fix what M2.2 and M2.3 reveal before expanding.

Exit criteria:

- The iPhone check passes.
- The real-binary recovery test passes.

### M3: Cutover

- [ ] M3.1 Add `scripts/package-app.sh` and `make app`.
- [ ] M3.2 Rehearse the cutover and the rollback under an isolated HOME with
  the real Dolgorae binary (Section 7).
- [ ] M3.3 Cut over the live installation with Master's approval
  (Section 7).
- [ ] M3.4 Use the live installation from the iPhone.

Exit criteria:

- The rehearsal passes, including the rollback.
- The live smoke test passes.
- The rollback remains available.

### M4: Activity and changes

- [ ] M4.1 Activity group cards: commands with exit status, changed files,
  usage and errors, collapsed when the turn ends.
- [ ] M4.2 Changes tab: changed files with +/−, a unified diff with word
  highlights, and side by side at 1024 px and wider.
- [ ] M4.3 Files browser: `.git` hidden, one status badge, and highlighted,
  Markdown and image previews.
- [ ] M4.4 Specialist results reader with verified reads.
- [ ] M4.5 Attachments: `StageAttachment` and `DiscardAttachment`,
  client-side resize, paste and camera.

Exit criteria:

- S3 and S6 pass.
- A command's start and finish are visible within 2 s.
- No `.dolgorae/**` path or reasoning text is shown.

### M5: Settings, workspaces and first run

- [ ] M5.1 Add `internal/config` (`config.json`). Import the current flags.
  Workspace roots and the Dolgorae path stay desktop-only.
- [ ] M5.2 Settings: defaults, workspaces (browse allowed roots, native picker
  on the Mac, rename, hide, remove), health in plain Korean, and sign out.
  Session management covers renaming (`UpdateSession`) and becoming read-only
  (`ReleaseWriter`).
- [ ] M5.3 First-run wizard on the Mac:
  - password;
  - Dolgorae path detection;
  - folder pick;
  - default Profile and Policy;
  - phone connection guidance with the tailnet address and a QR code.
- [ ] M5.4 Get Master's confirmation of Section 3.3 item 2, then implement the
  Dolgorae admission change.
- [ ] M5.5 E2E for S1 and for adding a workspace from the phone in 4 taps.
- [ ] M5.6 Controller adoption on the Mac (REQ-CTRL-009): host-controlled
  selection, local validation, a side-effect-free `VerifyController`, then
  binding.

Exit criteria:

- S1 passes.
- StartRun is called exactly once.
- Carrier files are mode 0600 and their directories 0700.

### M6: PWA and push

- [ ] M6.1 Push backend:
  - VAPID keys;
  - RFC 8291/8292 encryption;
  - allowlisted endpoints;
  - triggers, suppressed while the session is being viewed;
  - pruning on 410.
- [ ] M6.2 Service worker `push` and `notificationclick` handlers and the
  offline page. The manifest gets `lang: "ko"`, an `id`, a new-session
  shortcut, and 180 px and maskable icons.
- [ ] M6.3 iOS onboarding: Add to Home Screen guidance, the permission request
  from the tap handler, a test push, and the badge.
- [ ] M6.4 A mobile polish pass on the device.

Exit criteria:

- S4 passes, including push.
- Installation plus permission takes 3 taps.
- A test push arrives within 5 s.
- The payload canary passes.
- Toggling airplane mode shows a banner within 3 s and reconnects within 5 s,
  with no duplicate send.

### M7: Operations, cleanup and final qualification

- [ ] M7.1 Log rotation and a redacted diagnostics copy. Certificate rotation
  keeps sessions alive.
- [ ] M7.2 Serve readiness on Master's node, coexisting with another project's
  Funnel. The misroute and socket-target fixtures still block.
- [ ] M7.3 Migration 14 drops the old tables. In the same change, delete
  `gul.v1` and the replaced packages, and replace
  `scripts/test-foundation-boundaries.mjs` with `internal/archtest`.
- [ ] M7.4 Prepare the consolidated documentation and tooling (E15-T17;
  Section 5.4). Keep the current lifecycle authorities and this dossier through
  final audit/closeout, then promote the prepared set and retained records.
- [ ] M7.5 Run the final checks:
  - the full flow with the real Dolgorae on the iPhone, the iPad and the
    desktop;
  - a 24 h soak with three clients, one sleep and wake, and one gateway kill;
  - a rollback drill;
  - a canary scan;
  - an `lsof` check that Gul listens only on loopback.

Exit criteria:

- The median approval round trip is 3 s.
- No session stays stuck; each is ready within 60 s.
- No duplicates and no 429.
- No canary appears outside its allowed storage class.
- The new active document set totals at most 1.3k lines after final authority
  promotion; retained archives and the temporary parallel set are excluded.

## 7. Live installation: migration and rollback

### Backup (M0.3)

`scripts/backup-gul.sh` runs with `umask 077` and writes to
`~/Backups/gul/<timestamp>/`. It captures:

- Gul's database, taken with native `sqlite3 ".backup"` from a private raw
  copy of the DB and WAL. SQLite opens only that copy, so it cannot create
  sidecars in the live source. It never goes through Gul's `Open`, which
  rewrites attempt states. All paired sources must remain idle throughout
  copying; any detected content or identity change rejects the package.
- The rest of the data directory, without `core.json` and `core.lock`.
- Gul's carrier directory, `~/.dolgorae/controller-carriers/gul/`.
- A carrier manifest listing each carrier's ID, SHA-256, mode and owner.
- Each workspace's `.dolgorae/`.
- A copy of all `~/.dolgorae` data, kept for disaster recovery only. SQLite
  files are consolidated logical snapshots; sockets and their SQLite sidecars
  are omitted, as in the Gul data snapshot.
- A SHA-256 manifest of the backup.

### Carrier rule

The new app never rewrites, moves or deletes a carrier that existed before the
cutover. It only creates carriers for new sessions. The current store already
creates carriers exclusively (`O_CREAT|O_EXCL` in
`internal/controller/store.go`), and its removal helper has no production
caller. The rebuild keeps both properties and tests them.

### Development

- Development builds refuse the production directory.
- The real gateway is limited to one per HOME
  (`~/.dolgorae/rpc/gateway.lock`), so real-provider runs need one of:
  - an isolated HOME;
  - an approved window in which the legacy app is stopped.

### Schema

- Every migration first takes an automatic `VACUUM INTO` backup.
- Migration 13 (M1.7) is additive. Migration 14 (M7.3) is the only
  destructive one: it drops the legacy tables after the cutover.
- A legacy binary refuses a newer database, so a rollback restores the backup.
- Gul refuses a fresh database while carrier directories exist.
- A golden test runs against a v12 fixture.

### Rehearsal (M3.2)

A provider-disabled data copy proves only migration and login. It cannot prove
that an unknown submit recovers. The rehearsal therefore runs the real Dolgorae
binary under an isolated HOME, with the native fake app server:

1. The legacy build creates two sessions. A gateway kill mid-submit leaves one
   submit unknown.
2. The new build migrates the data and creates a third session. Because legacy
   attempts carry no digest, the rehearsal also leaves one new-build submit
   unknown by a second gateway kill, and recovers it by same-key replay.
3. The rollback below runs. The legacy build then opens the first two sessions,
   with their controllers verified.

### Cutover (M3.3, with approval)

1. Confirm that the sessions are idle, and record the carrier manifest.
2. Send SIGTERM to the legacy app and wait for its gateway to exit.
3. Take a fresh backup.
4. Install the build from `make app` and start it with the same flags.
5. Resolve the legacy unknown attempt manually after checking the
   conversation.
6. Smoke test: log in, open both sessions, and send one prompt in an existing
   session.

### Rollback (rehearsed in M3.2)

1. In the new app, close the sessions created after the cutover, or record
   their run IDs so they can be handled through Dolgorae.
2. Quit the new app and confirm that its gateway has exited.
3. Compare the carrier manifest. Every pre-cutover carrier must be unchanged.
   If one differs, stop and report.
4. Restore Gul's data directory from the pre-cutover backup, removing stale
   `-wal` and `-shm` files.
5. Leave `~/.dolgorae` in place.
   - A rollback never restores Dolgorae's own state.
   - Carriers created after the cutover remain as unregistered files.
6. Launch `Gul-legacy.app` with the recorded flags. Confirm that both original
   sessions open, with their controllers verified.

Keep the legacy app and the tag until 14 days after the M7 soak.

## 8. Verification

Until M7, `make test` keeps its current form and `make test-ui` runs the
scenario suite. M7 consolidates the checks into the targets below.

- `make check`
  - toolchain;
  - gofmt and vet;
  - tsc;
  - contract, api and frontend drift;
  - `go mod tidy -diff`;
  - `git diff --check`;
  - the scenario-ID map.
- `make test-unit` runs `go test -race` on both modules and `bun test`.
  - Backend tests:
    - the error classification table;
    - decoding of all 15 events, plus unknown enums;
    - session isolation;
    - a restart that does not flip attempts;
    - heartbeat gaps and slow consumers;
    - submit faults before and after commit, recovered by same-key replay;
    - a later identical prompt never resolving a retired attempt;
    - mode-derived intent;
    - every close variant;
    - storage-class canaries: prompt and answer canaries only in
      `conversation_items` and `drafts`; protected-answer and credential
      canaries nowhere in SQLite, logs, browser storage or push payloads;
    - the carrier rule: pre-cutover carriers unchanged after every flow;
    - per-method call counters, with zero calls for closed sessions;
    - the v12 migration golden test;
    - stream resume and revocation;
    - the RFC 8291 vector;
    - redaction, orphan handling and the Funnel deny.
  - Frontend tests:
    - reducers and the paging merge;
    - shell quoting and the diff parser;
    - a Markdown XSS corpus;
    - catalog completeness;
    - the send-enable matrix.
- `make test-e2e` runs Playwright against the `test/acceptance` fixture
  host.
  - Viewports: WebKit at 390×844 and 820×1180, Chromium at 1440×900.
  - Coverage: scenarios S2..S10, IME and axe.
  - Common assertions:
    - no CSP violations;
    - no external requests;
    - empty web storage and CacheStorage;
    - no absolute paths or raw enums in the DOM;
    - no horizontal overflow;
    - the composer is visible in the first viewport;
    - touch targets of at least 44 px;
    - inputs of at least 16 px.
- `make test-live` is gated by environment variables and not part of
  `make test`.
  - It uses an isolated HOME, workspace and data directory with the native
    fake app server.
  - It covers the first WRITE, activity, approval, a gateway kill mid-submit
    followed by same-key replay recovery, and a consented close.
  - A live Codex run needs Master's approval for each run.
- The cutover and rollback rehearsal (M3.2) runs under an isolated HOME with
  the real Dolgorae binary before the live cutover.
- Device checks on Master's iPhone and desktop at M2, M3, M6 and M7.
- Independent Review at the M1, M3, M6 and M7 exits, and for diffs touching
  auth, controller, files, gateway, host, deployment or push.

## 9. Risks and deferrals

| Risk | Mitigation |
| --- | --- |
| Volume and content of `OPERATIONAL` events on the real v0.1.3 | The M2.3 real-binary check; fall back to `MINIMAL` plus summary polling |
| A later identical prompt mistaken for an earlier unknown one | No text-based resolution; resolved and dismissed attempts retire their keys |
| Replay identity includes `model` and the resolved `effort` | If a default changes before the replay, Dolgorae reports an identity conflict; resolve manually |
| Staged images expire before an attempt resolves | Keep staged attachments until resolution; otherwise resolve manually |
| Stream cap | Sessions beyond the cap catch up by polling |
| SQLite write load | 100 ms batches and 30-turn retention |
| iOS push prerequisites | Needs Home Screen install, a user gesture and outbound access to Apple |
| Relaxed version pins | The contract gates stay; strict-hash mode stays available |
| Provider stuck in SETTLING (E2-FB-013) | Show the state honestly |
| One-way engine switch per data directory | Backup, the isolated real-provider rehearsal, and a rollback that restores only Gul-owned data |
| Safety lost during the rewrite | Every kept invariant names a guard test; Independent Review covers security in M1 |

Deferred:

- Dolgorae text streaming, which needs a contract extension.
- Podway visualization.
- Gorae.
- Write continuation and Delete (REQ-DIRECT-010/017, REQ-CTRL-013).
- Atomic writer handoff.
- Passkeys.
- An English locale.
- A server-side prompt queue, including "send when idle", which the contract
  forbids.

## 10. Progress log

| Date | Session | Completed | Verification | Next |
| --- | --- | --- | --- | --- |
| 2026-10-09 | Analysis and planning | Spec, frontend and backend audits; isolated hands-on run; backend, frontend and process designs; this dossier | Documentation only. No code, configuration or live-data changes; read-only inspection of the live installation; source-of-truth checks pass. | M0.1 |
| 2026-10-09 | Review revision | Applied the external review: same-key replay instead of text correlation; storage classes; a minimal source-of-truth bridge, with consolidation moved to M7; rollback limited to Gul-owned data with a carrier manifest; vertical-slice milestone order | Facts checked in Dolgorae `src/turn.rs`, `scripts/check-sot.mjs` and `internal/controller/store.go`; source-of-truth checks pass | M0.1 |
| 2026-10-09 | Review revision 2 | Extended the M0.1 bridge to the invariant changes and to every conflicting requirement (REQ-REC-007, 011; REQ-DATA-004; REQ-PROJ-005, 009; REQ-DIRECT-004, 006, 011; REQ-WRITER-001, 002, 008; REQ-RUNTIME-018; REQ-API-009..011; REQ-QA-003, 006; pending REQ-RUNTIME-003, 008 and REQ-CONSUMER-003). Moved Close, S7 and S9 into M1; scheduled Controller adoption (M5.6); fixed the deletion timing, migration and draft-retention contradictions; aligned idle polling with REQ-PROJ-013 | Active requirements swept from `required-specs.md`; the schema refusal checked in `internal/storage/sqlite.go`; source-of-truth checks pass | M0.1 |
| 2026-10-09 | E15 registration (M0.1) | Registered E15-T1..T20 and their permanent IDs; retired E9 and moved its qualification owners to T18/T19/T20; added ADR-0055 and the five-document bridge; mapped M0..M7 and S1..S10; retained workflow authorities through final audit/closeout | SOT structure and immutable identity checks pass; validator Git/first-adoption/source-export fixtures and 48 negative cases pass. Registration only; no product or live-data changes. | E15-T1 |
| 2026-10-09 | E15-T1 preparation (M0.2..M0.4) | Started approved Epic execution; added paired backup, private carrier/file manifests and Gul-only scratch restoration; recorded delegated Task/correction commits and the final transition exception | Ten isolated behavioral checks and serial `make test` pass. Live preservation, first backup, original-session restore drill and Mulgae review remain pending; no completion commit. | E15-T1 remains In Progress |
| 2026-10-09 | E15-T1 preservation and drill (M0.2..M0.4) | Master separately approved the live operations; preserved the exact legacy bundle and tagged the source baseline; took a paired backup and restored only Gul data into scratch with provider disabled | Eleven isolated checks pass. Native legacy screenshot and accessibility tree show both original sessions. Four carrier records match; all original source signatures remain unchanged. Legacy source build passes. Review and completion commit remain pending. | E15-T1 In Review |
| 2026-10-09 | E15-T1 completion (M0.2..M0.4) | Corrected backup failure paths and synchronized the approved review-route amendment; accepted the exact Task candidate under the Epic delegation | 27 isolated behavioral checks and mandatory serial `make test` pass. Three-reviewer remediation confirmation resolves the frozen findings; all scoped criteria met. Current-helper data restoration preserves both original IDs and schema 12; preceding native presentation proof is retained for the unchanged successful copy path. No real provider Turn or cutover qualification. | E15-T1 Completed; next E15-T2 |
| 2026-10-09 | E15-T2 implementation (M0.5) | Added compile-time release selection, non-release data/port guards and private bounded event logging with linewise provider-stderr redaction | Focused race checks cover guard refusal before a fixture production owner is touched, private modes, process stderr, concurrency, five-file rotation, failure cleanup and lock release. Full serial gate and Independent Review remain pending. No actual provider or installation operation. | E15-T2 In Progress |
| 2026-10-09 | E15-T2 verification (M0.5) | Added release-selection coverage to the mandatory serial facade with a deletion-mutation guard; synchronized current behavior and operations | Focused race checks and full `make test` pass, including both build selections. The fixture production owner remains running through rejected commands; stderr canaries and rotation/cleanup checks pass. Actual-provider logging and deployment qualification remain later Tasks. | E15-T2 In Review; Independent Review and commit pending |
| 2026-10-09 | E15-T2 review corrections (M0.5) | Restored build-selected plist rendering with a separate development agent label; record startup failure even when cleanup fails while retaining unsettled ownership | Both regression fixtures fail on the preceding implementation and pass after correction. Focused race checks and both command selections pass. The first refreshed full gate hit an existing offline-host login timeout; two isolated repeats and the complete serial rerun pass, with the earlier failure retained and its cause unestablished. No actual provider, installation or Serve operation. | E15-T2 In Review; second Independent Review and commit pending |
| 2026-10-09 | E15-T2 completion (M0.5) | Accepted the exact corrected Task candidate and lifecycle records under the Epic delegation | Both regressions and focused race checks pass; mandatory serial gate passes for development and release selections. Three fresh static reviewers confirm all four criteria and no findings; matching endpoint target checks preserve the static-review limit. The earlier offline-host timeout remains recorded with cause unestablished. Actual-provider/device/deployment qualification remains later work. | E15-T2 Completed; next E15-T3 |
| 2026-10-09 | E15-T3 activation (M1.1) | Selected the next dependency-ready Task after verified T2 completion and session handoff | Approved scope covers fixture-qualified initial retry/cooldown, assembly after handshake recovery, bounded probes and per-session limits, missing roots and orphan safety. Implementation and required verification remain pending; no real gateway window is approved. | E15-T3 In Progress |

| 2026-10-09 | E15-T3 review readiness (M1.1) | Completed the reliability implementation against the approved detailed budgets and ownership boundary | Focused race checks cover gateway, host, composition, workspace, auth budgets and native orphan fixtures; domain acceptance requests are paced within mutation limits. The required serial gate passes with child exit 0 and degraded extraction. Three fresh static reviewers are pending; no live gateway or orphan-repair operation is approved. | E15-T3 In Review |

| 2026-10-09 | E15-T3 completion (M1.1) | Accepted the exact corrected Task candidate and lifecycle records under the Epic delegation | Concurrent-login, early owned-child exit and actual Gateway.Stop recovery regressions pass red-to-green; focused race suites and the mandatory serial gate pass, with degraded extraction. Three fresh static reviewers confirm all five criteria, all prior corrections and no findings. Matching endpoints preserve the static-review limit. No real gateway, live orphan repair or device qualification is claimed. | E15-T3 Completed; next E15-T4 |

| 2026-10-09 | E15-T4 candidate (M1.2/M1.7; reads of M1.4/M1.5) | Added isolated actors, typed reads/events, additive backup-backed schema 13 and the Korean read UI | Focused race checks, synthetic v12 migration/old-reader refusal, isolated TLS proxy and offline phone/desktop browser checks pass. The refreshed mandatory serial gate passes with child exit 0 and degraded extraction. Live installation, actual provider and devices remain unqualified. | E15-T4 In Review; Independent Review and delegated acceptance pending |
| 2026-10-09 | E15-T4 first review corrections | Corrected nine independently reviewed defects and the directly reproduced v2 host-dispatch defect; retained the original review and execution failures | Host and first-Receive gRPC regressions, idle stream release, polling deadlines, large-event commits, sole background ownership and explicit expired closed-content reads pass. Phone/desktop browser fixtures preserve history and its visible anchor through concurrent page reads and stream updates. The corrected mandatory serial gate passes with child exit 0 and degraded extraction. No live qualification is claimed. | E15-T4 In Review; second whole-unit Independent Review pending |
| 2026-10-09 | E15-T4 second review corrections | Connected retained v1 readiness and transactional events, applied polling deadlines to resync failures, and distinguished original source failures from caller bounds | Three static reports established three current defects. Composed v1 startup/new-binding/recovery, closed zero-background-read, delayed-error polling and authenticated original error regressions pass. The refreshed mandatory serial gate passes with child exit 0 and degraded extraction; the earlier compile failure is retained. | E15-T4 In Review; third whole-unit Independent Review pending |
| 2026-10-09 | E15-T4 third review and frozen correction | Confirmed preceding fixes and connected retained v1 watched/accepted operations to sole-engine eligibility and wake | One static report established the idle-to-active observation gap; two clean reports do not erase it. The correction is limited to that finding, affected C2/C4/C6 and direct lifecycle/auth regressions. No v2 mutation or legacy background observer is added. | E15-T4 In Review; restricted fourth confirmation pending |

| 2026-10-09 | E15-T4 restricted confirmation correction | Master authorized one correction and fifth confirmation for the remaining v1 wake-loss boundary, then T4 commit and stop | All three static reviewers identified the same frozen-scope defect. Controlled lease removal and expiry regressions fail before correction and pass afterward; focused race checks and the refreshed mandatory serial gate pass. | E15-T4 In Review; fifth confirmation pending; T5 remains Planned |

| 2026-10-09 | E15-T4 completion | Accepted the exact corrected read-engine, additive schema 13 and minimal read-UI candidate with lifecycle records under the Epic delegation | The mandatory serial gate and focused regressions pass. Three final static reports confirm the frozen wake-loss correction and all applicable criteria, carrying unchanged criteria from the third whole-unit assessment. No findings remain. Live provider and actual devices remain unqualified. | E15-T4 Completed; execution stopped by Master; T5..T20 remain Planned |
