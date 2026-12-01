# Gul product

Status: INACTIVE PREPARATION until Phase 5 independent verification, release-gate closeout and separate authority promotion permit activation.
Base: fcf6e5fd6f061ee1222a2280ca8e27e22a4ac894 (E16-T16 remediation, Profile 2 audit fixes and Phase 4 H4 qualification).
Sources: docs/required-specs.md; docs/todo/GUL-REBUILD.md Sections 3..5; docs/roadmap.md; docs/implementation-memo.md.
The canonical documents govern the shipped v0.1.0 baseline. The E16 scenarios below retain their original qualification scope.

## Purpose and ownership

Gul ships a Korean, phone-first operator for Dolgorae. ADR-0058 defines the Aquarium cockpit target with one Gul login, permitted operation routing and read-only observations over public tool contracts. Tools own their state and rules. It contains and invokes no LLM. Dolgorae owns execution, session and turn state, writer authority, policy and recovery. Gul connects to its independent v2 daemon over the verified local Unix socket.
The browser and Wails shell share one checked React bundle and the same Go core. Gul owns authentication, local settings (including theme and retention), workspace registration, drafts, presentation, contained files and supported provider observations, with Gul-owned data in SQLite v23.
Dolgorae owns provider connections and Specialist orchestration. Direct Podway observation through public CLI JSON is E22 Required State. Its read-only design leaves workflow change requests to ordinary prompts under Podway rules.

E16 (including T1..T16, remediation fcf6e5f, Profile 2 audit fixes and Phase 4 H4 qualification against immutable H3/H4) is Completed and closes to Phase 5 (Dolgorae EPIC-022). Phase 5 independent verification, Gates C/D, authority promotion and suspended performance/physical-device checks remain separate.

## Scenarios

These are the E16 qualification scenarios for the prepared consumer. The shipped v2 wire map and current topology are in Architecture §§3, 6.4 and 19.4.

The scenario IDs are permanent acceptance references. Executable registration maps checks to them; registration alone proves no behavior.

| ID | Required flow | Retained acceptance target | Functional facade connection |
| --- | --- | --- | --- |
| S1 | First run sets the password on the Mac, detects the exact provider, selects a native folder, provisions/selects modern Markdown Role/policy and compatible Profile defaults (Codex ≥0.169.0, Compatible or Unverified). Local Mac setup completes without requiring a Tailnet URL; phone connection URL/QR remains available when Tailnet is configured. | No CLI flags (`APP_CHANNEL=candidate` for isolated candidate app); under five minutes. | Settings/setup campaign, local no-Tailnet completion checks and candidate desktop checks. |
| S2 | Home → New session → most recently used Workspace preselected (surviving closed-session pruning via schema v21), remembered mode/defaults, catalog∩capture options (`GetCreationOptions`, `expected_profile`), first prompt and Start. Advanced settings begin collapsed. Recover lost creation acknowledgement through original key or optional `RECONCILE_START`. | Three taps plus typing. | Checked-v2 creation, options, recency and recovery cases. |
| S3 | Watch the newest answer at the bottom and chronological safe command start/completion, exit status, timing and workspace-change activity. Activity groups collapse cleanly into an expandable summary when a Turn ends (reopening if terminal evidence is missing/pruned). State unavailable sources explicitly. | Answers/approvals within one second of checked public availability; commands within two seconds; no refresh button. | Checked-v2 conversation/activity cases and focused provider/engine tests. |
| S4 | Receive minimal encrypted Push, open it and answer the current typed command/file/permission/MCP/protected card with its actual decision choices. | Two taps from notification; median round trip three seconds. | Operator and Push campaigns; vendor/OS/device delivery remains separate. |
| S5 | Edit a draft while a Turn runs; enable Send after terminal evidence and fresh eligibility; send only on explicit action. | One tap after completion. | Busy-draft, send-enable, typed interaction and IME cases. |
| S6 | Open Changes (`FileService.ListChangedFiles` plus activity changes), choose a file and inspect a colored unified/split diff or contained file content. | Two taps; a 500-line diff paints within one second. | Bounded file/diff/changed-file browser cases plus FileService and parser checks. |
| S7 | Confirm Stop or whole-session Close (with unchecked-by-default interrupt consent for active/unverified work); observe one retained close operation (75 s RPC budget) and named recovery after response loss, worker loss, orphaned admission or restart. | Two taps; status never contradicts authoritative state. | Operator and checked-v2 close/refusal/recovery cases. |
| S8 | Preserve conversation, draft and unresolved attempt through disconnection. Check the original operation before any permitted exact replay, including missing paths, conflicts and refusal across restart. | No lost data, permanent blocks, new-key duplicates or fabricated resolution. | Checked-v2 restart/lookup/newer-draft and offline Push cases. |
| S9 | Keep sessions and clients independent, reclaim observation slots on focus and contain one session's failure. | Original workload: ten sessions, three clients, five minutes; no 429 and list p95 ≤1.5 seconds. | Finite functional isolation/focus plus 30-minute actual-runtime three-client fault campaign and injected-time tests (replacing 24 h soak). |
| S10 | Open a 30+ Turn/500-item conversation at its newest answer, with Markdown/highlighting, opaque latest/forward paging (including closed-session opaque paging), server-side Prompt History (`filter_kind`, `around`, `prompt_ordinal`), `retained_while_unavailable` notice and complete oversized originals/results. History degradation preserves other fresh state. | Cold open within two seconds. | Checked-v2 long-history/degradation, prompt-history, closed-session and complete-content checks. |

Original reference viewports are an iPhone 393×852 class and desktop 1440×900. The default local browser check uses headed Mac Chrome at 390×844 and 1440×900; `GUL_UI_BROWSER_MATRIX=1` exercises WebKit at 390×844 and 820×1180 plus Chrome at 1440×900 against the checked-v2 fixture. Fixture browser checks do not qualify a physical iPhone/iPad, Wails or an installed PWA.

Master's 2026-11-11 directive suspends performance benchmarks, quantitative latency acceptance, profiling, load and physical-device campaigns unless separately requested. Master's 2026-11-17 amendment replaces the 24-hour/OS-sleep soak with injected-time boundary tests plus a 30-minute actual-runtime three-client campaign, permits local no-Tailnet Mac setup completion, and defines a bounded real-account check (two Sessions, six user Turns, 45 minutes). Retain every timing target and prior measurement as reference; do not count suspended targets as passes.

## Presentation and navigation

Home presents connected sessions, running work and attention first: current approvals, failures, unknown operations and unseen completions.
Session lists support workspace organization, remembered navigation and revisioned theme selection (`SettingsDefaults.theme`: `system`, `light` or `dark`). The session view separates conversation, changes (`FileService.ListChangedFiles` and activity changes) and files, with a sticky composer and an inspectable chronological execution rail that collapses into an expandable group once a Turn ends.
Command output is checked safe activity, not a PTY or Web Terminal. Gul displays no reasoning or hidden chain-of-thought.
Sent Prompt History is a mandatory server-side user-only view (`ListConversation` with `filter_kind=USER` and `around` jump-to-turn windows) over the safe provider timeline. Preserve accepted text, identity, prefix-covered `prompt_ordinal`, ordering, expandable originals (retaining verified inline originals across history outages and flagging `retained_while_unavailable`) and Turn navigation across paging, restart and close. Identical text submitted separately remains distinct; pending/rejected/unknown attempts are not accepted history.
Results expose supported individual, group and merged documents with source identities, length, digest, coverage, conflicts and gaps. Absence or incomplete provenance is visible rather than represented as an empty successful result.

Desktop layouts add navigation and a context inspector. Routes (including dotted `/s/...` and `/w/...` paths) and semantic actions remain consistent across screen sizes. Files remain readable independently of LLM execution and provider availability, subject to local containment and authentication.

## Creation mode, access and configuration

Can edit requests the checked dedicated writable configuration. Read-only requests the compatible read configuration, using a dedicated lane by default where supported.
Creation mode is durable user intent. Requested access, effective access, policy verification, writer status and holder are separate provider facts. A threadless snapshot must not overwrite the creation choice or claim current write authority.
The browser Submit carries no write-intent field. Gul derives provider write intent from the explicit creation mode and checks current per-session eligibility and provider fencing.
A shared-readonly Run cannot be promoted in place. Unsupported transitions produce a typed blocker. Continuation, Delete and atomic writer handoff remain deferred; a fresh session is not lineage continuation.

New session creation requires Codex ≥0.169.0 (no upper ceiling), a blocker-free dedicated-lane Profile in `Compatible` or `Unverified` status (showing `Unverified` explicitly in Settings and New Session), and exact catalog∩capture matches (`GetCreationOptions` and `CreateSessionRequest.expected_profile`). Capture requested and resolved configuration before creation effects.
Modern Markdown Role and policy use supported provisioning and host-approved policies. No private registry access, legacy JSON Role rewriting, CLI mutation fallback or low-level allocation fallback follows a failed Session start.
Provider executable and workspace-root editing are host-controlled. Remote workspace registration browses only host-configured roots and never accepts an arbitrary absolute path.

## Drafts and attachments

Each session has one revisioned editable draft. Saves compare expected_revision; a conflict preserves edits and requires explicit reconciliation. Idle editable drafts without open attempts expire after 30 days.
Submit binds the consumed revision/content and freezes separate immutable replay material before dispatch. A new save never changes the request already sent.
Acceptance clears only the consumed version when it is still current. Newer drafts survive delayed acknowledgement, lookup and restart.
Photos, camera input and paste are resized to a 2048 px JPEG on the client and previewed via CSP-safe base64 `data:image/...` URLs (never `blob:` URLs). Staging applies the existing size/digest rules and returns an opaque attachment ID.
An image reference is a contained workspace path or Gul staging ID. Both the current draft and unresolved attempts retain attachment ownership; resolving one attempt releases only its reference.
Discard, close and TTL cannot delete bytes or stable replay paths still referenced by unresolved work. Browser storage never persists content.

## Decisions and uncertainty

Cards preserve the current checked command/file/permission/MCP/protected decision schema, sanitized workspace-relative paths (`[workspace]`, refusing `.dolgorae` and out-of-workspace/host-root paths including diff bodies and quoted shell wrappers) and explicit decline choices. Validate Controller, Run, Turn, generation and provider revision before dispatch.
Unsupported or stale cards remain explicit. Do not infer a decision from receipt text or a previously mounted card.
Protected answers exist only for one bounded provider hand-off. They are excluded from storage, replay, logs, Push and browser persistence.
An answer receipt establishes acceptance, separately from its decision or Turn completion. A Stop acknowledgement establishes a request, not terminal proof.
Unknown submission outcomes offer original-key lookup, permitted digest-checked replay or a named provider recovery action; unknown creations also offer optional `RECONCILE_START` when advertised. Edits, changed defaults, identical later text and user annotations cannot resolve them.
Legacy records without supported lookup identity allow clearly non-authoritative manual review; that supplies no resend authority.

All Close intents require confirmation. Active or unverified background work additionally requires unchecked-by-default interruption consent. Observe one aggregate-close operation (75 s RPC budget); do not poll by sending Close again or loop over children.
Unknown effects, missing owned-work proof and recovery blockers remain visible. Browser close/hide is a local presentation action.

## Notifications, offline use and accessibility

Push carries only a version, a closed update kind and an opaque Gul session ID, encrypted under RFC 8291 with VAPID (`sub` configured from HTTPS tailnet URL or default `https://gul.local`). It contains no prompt, command, answer or path.
Viewed-session leases suppress notifications. A 410 response prunes registration. A queued notification proves neither vendor delivery nor completion.
Only qualified command/file/permission/user-input/MCP interactions trigger approval Push. Connector approval and unsupported variants do not acquire support through a descriptor or fixture label.
iOS guidance explains Add to Home Screen and requests permission from an explicit tap. Wails hides notification setup.

A mounted disconnected page retains its current display/input with freshness guidance. A cold offline page is fixed and script-free. Reconnect performs fresh reads and never resends Submit.
Unsaved input survives only in the open page; save a draft before reload. Service workers store no user content and use no CacheStorage.
Korean copy maps closed variants completely. Preserve composition-safe submission, keyboard focus and accessible labels.
Browser checks retain no CSP violations, external requests, absolute private paths/raw enums, horizontal overflow or content stores; the composer remains visible, targets are at least 44 px and inputs at least 16 px. Local axe checks supplement these assertions.

## Evidence boundary

Source tests, explicit provider fixtures, the actual Go fixture host, local Chrome/WebKit browser matrices and actual-runtime native/account runs are distinct evidence classes. None substitutes for another.
Phase 4 H4 deterministic accountless native and bounded isolated real-account verification are recorded under their exact H3/H4 scopes in docs/implementation-memo.md; Phase 5 independent verification (EPIC-022), Gates C/D and suspended performance/physical-device checkpoints remain separate.
