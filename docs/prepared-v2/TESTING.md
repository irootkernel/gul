# Gul testing contract

Status: INACTIVE PREPARATION until final E16 audit, Master acceptance and closeout permit promotion.
Base: df6a160bd2ef6caa50739f4ce8cd432a33dfdc47.
Sources: current TESTING.md; Makefile; scripts/contract-command.sh; contract/check.sh; docs/todo/GUL-REBUILD.md Section 8; approved T13 plan and C1 clarification.
Current TESTING.md and canonical authorities remain in force. This describes the approved facade and verification ownership, without asserting implementation completion or a new execution result.

## Serial facade

| Command | Prepared command contract |
| --- | --- |
| make toolchain-check | Validate exact Go and declared compatible host minimums/project manifests. |
| make generate-contract | Regenerate pinned provider outputs from their authorities; this writes checked output. |
| make contract-check | Preserve full no-argument contract checking: temporary regeneration/diff, H1 schema, contract Go race tests, types and contract validation. |
| make generate-api | Regenerate browser API/error outputs from owned authorities; this writes checked output. |
| make api-check | Detect browser API/error output drift without rewriting checked files. |
| make generate-frontend | Build/write the checked frontend from exact dependencies. |
| make frontend-check | Rebuild privately and compare the checked bundle without changing checked output. |
| make test-prepare | Prepare/check pinned manifests, shell syntax, validators, archtest and locked dependencies/schema tooling. |
| make check | Toolchain, two-module Go formatting/vet/tidy checks, TypeScript, contract/API/frontend drift, current SOT checks, scenario registration and git diff --check. |
| make test-unit | Existing offline Go race/Bun/Python/shell/build-tag/security/migration and tooling checks, including the former toolchain-checker e2e test. |
| make test-e2e | Existing five browser campaigns through e2e/run.py, once each, using the checked-v2 fixture and local headed Chrome. |
| make test-ui | Compatibility alias of test-e2e. |
| make test-int | Compatibility alias of check. |
| make test | Run prepare → check → unit → e2e serially, without an additional alias/UI replay. |
| make test-live; make test-live-m2 | Explicit opt-in actual-Gul/native campaigns outside the ordinary functional facade. |
| make app | Build an isolated identified release-tagged app package; no installation or pair qualification. |

The old test-e2e only exercised the toolchain checker. Its safety coverage moves into unit; browser scenarios take the e2e name without deleting the old assertions.
check uses scripts/contract-command.sh check-drift, forwarding to contract/check.sh --drift-only. That mode retains generated-output comparison, H1 schema, contract types and contract validation while omitting its embedded Go race run.
No-argument contract/check.sh and make contract-check retain full behavior. Unknown modes/flags fail before effects. Focused dispatch/counter fixtures distinguish full and drift-only routing.
The root and contract ordinary race suites each remain in test-unit; full contract-check is not additionally called from the default aggregate to duplicate contract race coverage.
Generation commands and dependency preparation can write temporary/build/dependency state. A command named check means checked outputs are not rewritten, not that execution has no filesystem effects.

## Unit and integration properties retained

Keep ordinary Go race suites in both modules, Bun frontend/API tests and the existing package-owned frontend command.
Keep release command selection, native_gate_b and release/native_gate_b replay-isolation fixtures, native M2/timeline/storage/driver offline variants and the contract breaking check.
The tagged/offline native-source tests do not execute actual native/provider qualification. Real Wails/native, installed-PWA, provider/account and timed campaign opt-ins remain excluded from the default functional process tree.
Keep backup, packaging, H1 schema, H2 export, native preflight/cleanup/provisioning/browser helper tests, release policy, manifest/package/Make/frontend validators and contract-command checker coverage.
Keep current SOT registration, permanent-ID, lifecycle/order, shared-dossier and negative checks until true closeout.

Backend behavior coverage remains:
- First-call, replay-after-unknown and RecoveryNeeded method/effect classification, including internal/missing/unknown details.
- Checked event/interaction decoding, unsupported variants and readable old history.
- Session isolation and restart without changing attempt identity/outcome by inference.
- Advisory heartbeat heads, real gaps, slow-consumer ends, resume, deadlines and revocation.
- Pre/post-acceptance creation/Submit faults, original-key lookup/refusal retry and explicit exact replay without duplicate dispatch.
- Identical later text, conflicts and annotations never settling an earlier unknown.
- The five draft-version/CAS/lookup/shared-attachment regressions and mode-derived intent.
- Retained Close/Interrupt/named recovery, meaningful progress and non-progress attention.
- Independent snapshot/card/aggregate commits, per-page history progress, opaque byte-bounded paging and complete result provenance/gaps.
- Allowed storage-class canaries; prompt-free attempts; protected answers/credentials absent from SQLite, logs, browser stores and Push.
- Carrier preservation, per-method call counts and no background calls for closed sessions.
- v12/v13 and all historical migration upgrades, immutable applied digests, pre-destructive backups, refusal/rollback and Gul-only restore.
- Direct subject-scoped actor reads/query-bounded previews with accumulated history, foreground reclamation, six-stream handoff and functional fairness.
- RFC 8291 fixed vector, redaction, verified-orphan safety and endpoint-scoped Funnel denial.

Frontend coverage remains reducers/paging merge, shell quoting, diff parsing, inert Markdown/XSS, complete Korean catalogs, send eligibility, typed error/recovery and composition-safe input.
internal/archtest uses go list -deps and source/build-tag/browser inspection. Preserve recursive/new-package, transitive storage, retired package/browser-v1, listener/assembly/wire/files/deployment and unsafe browser/HTML negative fixtures.
T12's 286 path-qualified old-test dispositions remain in original evidence. A renamed test or grouped property summary is not proof of identical assertions or a fresh all-test pass.

## Browser campaign

The finite runner invokes these existing scripts once each, in order:
1. frontend/browser/verify-settings.py.
2. frontend/browser/verify-operator.py.
3. frontend/browser/verify-session-management.py.
4. frontend/browser/verify-v2-acceptance.py.
5. frontend/browser/verify-push.py.

Use explicit headed local Chrome at 390×844 and 1440×900, including the operator launcher. All state belongs to private task-owned temporary roots.
Clear or reject inherited installed-PWA/native/load and published-provider executable/archive/source opt-ins before default child execution. In particular, GUL_RUN_INSTALLED_PWA_TEST must not redirect the v2 campaign to its installed route.
Do not execute the five-minute three-client load campaign, actor performance meter, latency thresholds or a native/live/install path from this facade. Preserve explicit opt-in commands separately.
No new provider/runtime framework replaces test/acceptance/v2, its generated-v2 provider fixture or its private stdin control channel.

The functional additions use that existing host/bundle: S6 file/diff navigation, S9 independent-session/focus behavior without timed load, browser DOM composition/commit-Enter event orders and local pinned axe checks. No browser-side external fetch supplies accessibility code.
Existing operator/creation/recovery/close/history/Push assertions remain. Push and the separately retained verify-v2-load.py consume the shared common checks, so each browser context must preload local axe. Push requires fresh affected execution evidence when these checks change. The load runner's matching preload is source-checked only while its campaign remains suspended; this supplies no load result. Pin the local axe dev dependency/lock/validator consistently; it does not enter the product runtime bundle.
The fixture stdin channel never becomes a browser/product HTTP control API.

Common assertions retain no CSP violations/external requests, empty local/session storage and CacheStorage, no absolute private paths/raw enums, no horizontal overflow, visible composer on the conversation tab, ≥44 px touch targets and ≥16 px inputs.
Preserve actual host diagnostics view/copy and identical selection fallback without changing the OS clipboard. Schema 20 and the safe field allowlist remain checked.
The Push campaign uses actual local Go encryption and an independent receiver plus actual service-worker routing; Notification, PushManager, badges, activation/focus and vendor transport remain explicit substitutes.
That evidence does not establish a real subscription, vendor acceptance, OS display, installed app, device or performance result.

## Scenario registration and behavioral evidence

scripts/check-scenarios.mjs checks finite executable registration/title references for S1..S10. Reject missing registrations, duplicates, excluded campaign selection and implicit native admission with meaningful negative fixtures.
An ID in a title/map proves registration only. It cannot mark its scenario behavior or acceptance budget passed.
PRODUCT.md owns retained scenario meaning/budgets. Link each execution result to the actual case, host/bundle inputs, viewport, outcomes and cleanup conditions.
S1's full first-run target is not established by Settings components alone. S9's finite functional isolation is not its historical five-minute load result.
WebKit 390×844/820×1180, physical iPhone/iPad and Wails/headless remain distinct later qualification. Chrome viewport emulation does not supply those outcomes.

## Evidence reuse and current directive

Reuse T12's recorded serial and focused receipts only for unchanged bytes/behavior within their applicability. Preserve the earlier failures, degraded extraction and narrower campaign limits.
For changed facade/wrapper/scenario registration, use focused negative/dispatch checks, then the selected authoritative serial gate or an equivalent complete composition. Run changed browser flows against the current fixture host and checked bundle once; do not replay an unchanged campaign merely through both aliases.
Current source/fixture results do not establish actual runtime, installed data, native trust, account, vendor, Serve or device behavior.
Master currently suspends performance benchmarks, latency campaigns, profiling, quantitative performance exit gates, timed load/soak and device campaigns. Preserve their original targets and prior outcomes as not newly passed.
T13 records no such execution. The current Task/Epic can use local browser functional verification without pretending it completed later external scopes.

## Later qualification ownership

T14 owns actual-Gul integration/fault/recovery and results/history/stream/build provenance. T15 owns security/privacy and canaries. T16 owns the exact final Gul campaign and Phase 4 evidence.
Final retained requirements include actual-Gul/actual-Dolgorae/pinned-actual-Codex scripted-loopback faults and 24-hour three-client sleep/wake/gateway-kill soak, final-pair v12/v13 recovery, separately authorized bounded real-account create/work/approval/result/follow-up/close, native/device/network and loopback-listener checks. Current suspension is not fulfillment.
No paid-model 24-hour run is required. Account, deterministic native and device results stay separate.
Build intended Gul v0.1.0 first and retain tested artifact bytes and exact contract/runtime/harness pins. Changes require owned correction, a new candidate and refreshed affected evidence.
E16-T16 and whole-Epic closeout do not wait for TASK-088/089 or Gates C/D. Phase 5 subsequently verifies/consumes the completed package; later release gates still govern publication.
Independent review obligations at the relevant milestone/security boundaries remain with current authorities. This document is authored content, not an independent assessment.
