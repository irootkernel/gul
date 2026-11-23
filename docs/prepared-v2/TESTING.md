# Gul testing contract

Status: INACTIVE PREPARATION until final E16 audit, Master acceptance and closeout permit promotion.
Base: fcf6e5fd6f061ee1222a2280ca8e27e22a4ac894 (E16-T16 remediation plus Profile 2 audit fixes).
Sources: current TESTING.md; Makefile; scripts/contract-command.sh; contract/check.sh; docs/todo/GUL-REBUILD.md Section 8; E16-T13..T16 verification records.
Current TESTING.md and canonical authorities remain in force. This describes the implemented facade and verification ownership without fabricating pending final H3/H4 execution results.

## Serial facade

| Command | Command contract |
| --- | --- |
| make toolchain-check | Validate exact Go (1.27.1) and declared compatible host minimums/project manifests. |
| make generate-contract | Regenerate pinned provider outputs from their authorities; this writes checked output. |
| make contract-check | Preserve full no-argument contract checking: temporary regeneration/diff, H1 schema, contract Go race tests, types and contract validation. |
| make generate-api | Regenerate browser API/error outputs from owned authorities; this writes checked output. |
| make api-check | Detect browser API/error output drift without rewriting checked files. |
| make generate-frontend | Build/write the checked frontend from exact dependencies. |
| make frontend-check | Rebuild privately and compare the checked bundle without changing checked output. |
| make test-prepare | Prepare/check pinned manifests, shell syntax, validators, archtest and locked dependencies/schema tooling. |
| make check | Toolchain, two-module Go formatting/vet/tidy checks, TypeScript, contract/API/frontend drift, current SOT checks, scenario registration and git diff --check. |
| make test-unit | Offline Go race/Bun/Python/shell/build-tag/security/migration (through schema v21) and tooling checks, including the former toolchain-checker e2e test. |
| make test-e2e | Five browser campaigns through e2e/run.py, once each, using the checked-v2 fixture and local headed Chrome. |
| make test-ui | Compatibility alias of test-e2e. |
| make test-int | Compatibility alias of check. |
| make test | Run prepare → check → unit → e2e serially, without an additional alias/UI replay. |
| make test-live; make test-live-m2 | Explicit opt-in actual-Gul/native campaigns outside the ordinary functional facade. |
| make app; make app APP_CHANNEL=candidate | Build an isolated identified release-tagged Gul.app or isolated no-flags Gul Candidate.app package; no installation or pair qualification. |

`check` uses `scripts/contract-command.sh check-drift`, forwarding to `contract/check.sh --drift-only` (omitting the embedded Go race run so `test-unit` runs both modules' race suites once). No-argument `contract/check.sh` and `make contract-check` retain full behavior. Unknown modes/flags fail before effects.
Generation commands and dependency preparation can write temporary/build/dependency state. A command named `check` means checked outputs are not rewritten, not that execution has no filesystem effects.

## Unit, integration and security properties retained

Keep ordinary Go race suites in both modules, Bun frontend/API tests and the existing package-owned frontend command.
Keep release command selection, `APP_CHANNEL=candidate` isolation, `native_gate_b` and `release,native_gate_b` replay-isolation fixtures, native M2/timeline/storage/driver offline variants and the contract breaking check.
Keep backup, packaging, H1 schema, H2 export, native preflight/cleanup/provisioning/browser helper tests, release policy, manifest/package/Make/frontend validators, `scripts/check-sot.mjs` (plus `--release-readiness` synthetic fixtures) and contract-command checker coverage.

Backend behavior coverage remains:
- First-call, replay-after-unknown, bounded transient post-acceptance Submit `LookupOperation` retries and `RecoveryNeeded` method/effect classification, including internal/missing/unknown details and T14 lifecycle read-error stage classification.
- Checked event/interaction decoding, approval-card path-redaction/diff-body/shell-quote sanitization, unsupported variants and readable old history.
- Session isolation and restart without changing attempt identity/outcome by inference.
- Advisory heartbeat heads, real gaps, slow-consumer ends, resume, deadlines (75 s `StartRun`/`CloseRun`) and revocation.
- Pre/post-acceptance creation/Submit faults, original-key lookup/refusal retry, optional `ReconcileStartOperation` closure digest/watermark validation and explicit exact replay without duplicate dispatch.
- Codex ≥0.169.0 `Compatible`/`Unverified` creation policy, `GetCreationOptions` catalog∩capture match and `expected_profile` verification.
- Identical later text, conflicts and annotations never settling an earlier unknown.
- The five draft-version/CAS/lookup/shared-attachment regressions, mode-derived intent and 30-day idle editable draft pruning (`PruneMaintenance`).
- Retained Close/Interrupt/named recovery, meaningful progress and non-progress attention.
- Independent snapshot/card/aggregate commits, per-page history progress, snapshot preservation of history outages, server-side Prompt History (`filter_kind`, `around`, prefix-covered `prompt_ordinal`), `retained_while_unavailable`, closed-session opaque paging/retained inline originals and complete result provenance/gaps.
- T15 security/retention/diagnostic coverage: `conversation_retention_days` through production assembly, structured JSON log `runtime_reference`/`correlation_id` and raw/digest/base64 canaries, prompt-free attempts, protected answers/credentials absent from SQLite/logs/browser/Push and bounded `diagnostics` checks.
- Carrier preservation, per-method call counts, 10-minute idle polling and zero background calls for closed sessions.
- v12/v13 and all historical migration upgrades through **schema v21** (`pruned_workspace_usage`), immutable applied digests 1..20, destructive retirement at 20, pre-upgrade backups, refusal/rollback and Gul-only restore.
- Production public-v2 admission checking `EventProjectionVersion = 1` and both the 64-method H1 and 65-method Start-reconciliation descriptors.
- Direct subject-scoped actor reads/query-bounded previews with accumulated history, foreground reclamation, six-stream handoff, injected-time boundary tests (focus expiry, polling, stream-lease rotation, retention cutoff) and functional fairness.
- RFC 8291 fixed vector, VAPID `sub` (configured HTTPS tailnet URL or default `https://gul.local`), redaction, verified-orphan safety, endpoint-scoped Funnel denial, 30 s background Serve proof and Git `ListChangedFiles` / `SettingsDefaults.theme`.

Frontend coverage remains reducers/paging merge, shell quoting, diff parsing, inert Markdown/XSS, CSP-safe base64 image previews, SPA fallback bounds, complete Korean catalogs, send eligibility, typed error/recovery and composition-safe input.
`internal/archtest` uses `go list -deps` and source/build-tag/browser inspection. Preserve recursive/new-package, transitive storage, retired package/browser-v1, listener/assembly/wire/files/deployment and unsafe browser/HTML negative fixtures.
T12's 286 path-qualified old-test dispositions remain in original evidence.

## Browser campaigns and matrix

The finite `make test-e2e` runner (`e2e/run.py`) invokes these scripts once each, in order:
1. `frontend/browser/verify-settings.py` (including local no-Tailnet Mac setup completion and unapplied host-change restart refusal).
2. `frontend/browser/verify-operator.py`.
3. `frontend/browser/verify-session-management.py`.
4. `frontend/browser/verify-v2-acceptance.py`.
5. `frontend/browser/verify-push.py`.

Default `make test-e2e` uses explicit headed local Chrome at 390×844 and 1440×900 in private task-owned temporary roots, clearing inherited installed-PWA/native/load/provider opt-ins.
For multi-engine qualification (requiring Playwright WebKit), run:

    GUL_UI_BROWSER_MATRIX=1 python3 -B frontend/browser/verify-v2-acceptance.py

That matrix exercises WebKit at 390×844 and 820×1180 plus Chrome at 1440×900 against the real local Go HTTPS fixture host, checking recent-workspace selection, per-session Profile overrides and rejection of private command approval paths at the authenticated application boundary.
Common assertions retain no CSP violations/external requests, empty local/session storage and CacheStorage, no absolute private paths/raw enums, no horizontal overflow, visible composer on the conversation tab, ≥44 px touch targets, ≥16 px inputs and preloaded local pinned axe-core WCAG 2/2.1 A/AA checks. Diagnostics view/copy and identical selection fallback verify schema 21 and the safe field allowlist without altering the OS clipboard.
`scripts/check-scenarios.mjs` checks finite executable registration/title references for S1..S10; registration proves mapping only, not behavior.

## Native recovery, replacement soak and bounded real-account scope

`test/native/recovery_live.py` is the explicit intended-release legacy restore entrypoint: it admits only a private v12 or v13 seed, exact backup script/Python identities and the approved candidate tuple, performs paired backup/verify and Gul-only restore, verifies migration to schema v21, checks original bindings/drafts/migration-images/carriers, and executes a follow-up Turn and original Close.
Under Master's 2026-11-11 directive and 2026-11-17 amendment:
- Performance benchmarks, latency campaigns, profiling, timed load and physical-device campaigns remain suspended; their original targets and outcomes stay recorded without becoming passes.
- The former 24-hour/OS-sleep soak is replaced by injected-time boundary tests plus a 30-minute actual-runtime three-client fault campaign through actual Gul, actual Dolgorae and pinned native Codex with scripted loopback Responses (transport disconnection, owned gateway termination, restart/recovery). Record logical time and real elapsed time separately; claim neither 24-hour operation nor OS sleep/wake.
- Bounded real-account verification on the exact final artifacts/contract uses at most two owned test Sessions, six user Turns and 45 real minutes (create, actual work with approval, result, follow-up, normal Close) with normal Codex auth and no agent reads/copies of credentials.
- Intended Gul v0.1.0 bytes are built before final QA and retained with exact contract/runtime/harness pins. Any code/candidate change invalidates affected evidence and requires requalification.
- Final successor whole-Epic validation (H3/H4) and Master acceptance precede E16 closeout; Phase 5 (`TASK-088`/`TASK-089`) and Gates C/D remain later independent boundaries.
