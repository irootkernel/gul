# Gul: Single-Gateway, Diagnostics & Unified UI Overhaul Dossier (`E34`)

| Field | Value |
| --- | --- |
| Role | Implementation and acceptance dossier for standalone Gul Epic `E34` (`E34-T1`..`E34-T5`) |
| Initiative | Outside Initiatives under D45 and D53 (runs between Completed `INIT-06` and Planned `INIT-07`; preserves `INIT-01`..`INIT-08`) |
| Roadmap | [Roadmap](../roadmap.md) (`E29` → `E34` [`E34-T1`..`E34-T5`, Gate K10 at `E34-T4`] → `E30`) |
| Interface contract | [Aquarium interface set v1](../aquarium-interfaces/README.md) (Rev 1.6.0, I6 v2, decisions D53–D55) |
| Source handoff | Haeryong → Gul Sorage Handoff `652e225f-5435-4638-a50d-e89d403bdc34` Rev 2 (accepted 2026-12-18) & Gate K10 delivery `294e9f91-a636-4bb2-b2a2-51b74622cb67` Rev 1 (`Satisfied` 2026-12-18) |

This dossier is the single detailed SOT for standalone Gul Epic `E34`
(`E34-T1`..`E34-T5`), holding both its per-Task implementation specifications
and its `E34-T5` acceptance contract. Under D17 and D49 (extended to `E34` by
D53), `E34-T1` owns recording the initial `E34` requirements/ADR/architecture
updates, `E34-T2` owns the unified design-system requirements/ADRs, and
`E34-T4` owns the Gate K10 I6 v2 contract requirements and `REQ-COCKPIT-014`/
`REQ-COCKPIT-015` updates.

---

## 1. Strategic Architecture & Execution Boundary (D53–D55)

1. **Single UI Owner = Gul (D53):** Gul owns one unified design system and all
   nine Aquarium tool UIs natively (Dolgorae, Haeryong Library/Published
   Reader/Draft Reader/future `EPIC-012` Wiki Manager, Podway Workflows, Gaori
   Checks, Sanho Docs Sync, Gaebokchi Usage, Haepari Resources, Mulgae Reviews,
   Sorage Handoffs & Memos, plus Settings & Diagnostics). The prior
   `vendor/haeryong-k2` / `frontend/consumable` mount and `EPIC-015`
   screen-source handover (`R2-05`/`R3-05`) are retired.
2. **Single External Gateway = Gul ONLY (D53, D54):** All Aquarium tools run
   Mac-local only (`network.remote_enabled: false` for Haeryong). **Only Gul
   exposes an external Tailscale Serve HTTPS port.** Untrusted rendered content
   is served through Gul's I6 v2 HTTPS reverse proxy (`/r/{token}/...`,
   `/rd/{token}/...`, `/__haeryong/loader.js`) over Haeryong's local UDS with
   dual opaque-sandbox isolation (`origin === "null"`).
3. **Remote Draft Policy Promotion (D55):** Remote Gul admits Draft reads
   (list/detail/files/history/linked jobs via §11 allowlist DTOs), Draft
   candidate file attachment downloads (`get-drafts-id-file`,
   `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, zero
   inline HTML), Draft preview (`/rd/{token}/...` open/renew/close),
   `POST /api/v1/drafts/{id}/publish`, and dedicated
   `POST /api/v1/drafts/{id}/reject` (`If-Match` + `Idempotency-Key`, closed
   `{}` body). Candidate replace (`PATCH /api/v1/drafts/{id}`), `uploads*`,
   `imports`, all `admin_config`, `providers`, and `session revoke` stay
   strictly Mac-local (`remote: false`).
4. **Standalone Execution Outside Initiatives (D45, D53):** `E34` runs between
   Completed `INIT-06` (`E29`) and Planned `INIT-07` (`E30`) while
   `Active Initiative: None`, so it creates zero D44 conflict with Haeryong's
   independent offline `EPIC-018`. Within `E34`, `K10`-independent Tasks
   `E34-T1`..`E34-T3` may run immediately; `E34-T4` requires whole-Epic Gate
   K10 (`Haeryong EPIC-017` Completed `ff385c1` + `EPIC-018` Completed with
   final `schema.json`/`operation-manifest.json`/`response-sensitivity.json`
   SHA-256 digests, `use-haeryong` `1.4.1`, and pinned isolated binaries)
   before entry, and no other Gul Epic may interleave while `E34` is open.

---

## 2. Epic `E34` Task Specifications (`E34-T1`..`E34-T5`)

### `E34-T1`: External Access (Port/Tailscale ON-OFF), `gul diagnose --json`, `http.rejected` Logs & `<ErrorCard>`
- **Port editing, Tailscale ON/OFF, structured validation & `gul diagnose --json`:**
  - `internal/settings/settings.go`, `internal/delivery/api/settings.go`,
    `internal/host/diagnostics.go`: Replace bare `"invalid settings"` for
    `config.ErrInvalid` with structured field-level validation errors (field
    name + safe reason code), preserve clean `tailnetHost: ""` disablement, and
    explicitly distinguish **saved**, **effective (running)**, and **live
    Tailscale Serve observed** states (including pending-restart and
    LaunchAgent flag-override precedence so saving OFF never misreports a
    running remote listener or active Serve as already disabled).
  - `frontend/src/settings.tsx` & `frontend/src/diagnostic-copy.tsx`: Add Port
    numeric input (with restart guidance), Tailscale ON/OFF toggle (remove
    `disabled={busy || !tailnet.trim()}` restriction so remote access can be
    cleanly disabled), unify live `serveHealth` beside saved & effective state,
    and surface `tailscale serve --bg` persistent-vs-foreground and LaunchAgent
    flag-override guidance.
  - `cmd/gul/main_darwin.go` & `internal/host/tailscale.go`: Add
    `gul diagnose --json` separating `configured`, `bound`, `local_delivery`,
    `remote_verified`, and `not_tested`, and update `TailscaleInspector` so
    even when `tailnet_host` is empty (`""`) it still inspects active Tailscale
    Serve mappings targeting Gul's port to catch stale Serve / wrong upstream
    exposure when remote access is OFF.
  - `internal/cockpit/serviceclient/haeryong.go`,
    `internal/cockpit/serviceclient/transport.go`,
    `internal/delivery/api/settings.go`, `frontend/src/tool-registry.tsx`:
    Absorb `E29-FB-001` from [deferred-feedback.md](../deferred-feedback.md) by
    preserving existing sentinel error identifiers (`ErrSocketPathLength`,
    `ErrHaepariSocketPathLength`, `ErrSorageSocketPathLength`), generalizing
    generic `bindSocket` wording without breaking tool-specific identification,
    and mapping them to structured validation error codes in `settings.go` /
    `tool-registry.tsx` so Korean per-tool socket-length guidance does not
    regress.
- **Outermost HTTP `request_id` & scrubbed `http.rejected` host logging:**
  - `internal/logging/logging.go`: Add `HTTPRejected Event = "http.rejected"` to
    the allowlisted event set with strictly scrubbed non-sensitive metadata
    (`status`, `code`, `reason`, `request_id`, `route_pattern`,
    `ingress_class`). Enforce zero persistence of tokens, cookies, capability
    secrets, or raw Host/path/query strings.
  - `internal/host/host.go`, `internal/host/remote.go`,
    `internal/host/library.go`, `internal/delivery/api/auth.go`, `routes.go`,
    `cockpit.go`, `library.go`, `library_console.go`: Mint one outermost HTTP
    `request_id` and rejection instrumentation ahead of **each active
    listener's actual ingress** (`protectIngress` on the main HTTPS listener
    and `libraryHandler` on the separate HTTP `17425` listener while that
    listener exists), reuse that `request_id` in `library_console.go`
    (replacing its local standalone UUID), propagate it across ingress, auth,
    ConnectRPC, and Library routes, return it to the caller, and record
    `http.rejected` on `401/403/404/409/410/429/503` rejections.
- **Shared `<ErrorCard>` & full-app error unmasking:**
  - New `frontend/src/components/error-card.tsx`: Render observed
    `(operation, status, code, reason, request_id)` directly on desktop,
    tablet, and mobile screens with consistent `role="alert"`. Never fabricate
    unobserved values; keep iframe load/handshake errors explicitly distinct
    from server-confirmed API errors; preserve §2.4/§11 remote error discipline
    (remote tool-error DTO stays `{code, class, retryable}`, and `reason` uses
    only Gul-defined safe reason identifiers, never forwarding raw upstream
    `message`/`details`/`recovery`).
  - `frontend/src/auth-client.ts` & `frontend/src/auth-app.tsx`: Before
    aborting/transitioning to sign-in on `401`, capture safe correlation
    metadata (`operation`, `status`, `code`, `request_id`) and display it
    transiently on the sign-in screen so mobile `401` rejections retain 1:1
    correlation with `http.rejected` host logs.
  - Roll out `<ErrorCard>` across all views (`settings.tsx`,
    `tool-registry.tsx`, `library-viewer-shell.tsx`, `library/panels.tsx`,
    `library/client.ts`, `docs-sync-view.tsx`, `usage-view.tsx`,
    `resources-view.tsx`, `reviews-view.tsx`, `workflows-view.tsx`,
    `checks-view.tsx`, `workspaces-view.tsx`, `roles-view.tsx`,
    `handoffs-view.tsx`, `memos-view.tsx`, `channels-view.tsx`) with 1:1
    `request_id` correlation tests covering `401/403/404/409/410/429/503`.
- Record initial `E34` requirements and ADR/architecture updates (D49, D53).

### `E34-T2`: Master-Approved Visual Prototype, Single-App Navigation, `@layer` CSS & Shared Primitives
- **Mandatory Master Approval Gate:** Before refactoring application views,
  deliver an interactive desktop (`1440x900`, `1280x900`), tablet (`834x1194`
  inside `768–1023px`), and mobile (`390x844`) light/dark visual prototype
  covering Gul as one cohesive product (single-app navigation, Settings
  sub-tabs, Library/Published Reader/Draft Reader/Wiki Manager slot, and
  representative screens across all 9 tools) and obtain Master's explicit
  visual approval.
- **Implementation:**
  - Replace the Dolgorae-only 2-row 124px mobile bottom bar + separate `"도구"`
    popover and 96px squeezed tablet rail (`768–1023px`) with a single-app
    navigation shell (1-row mobile bottom tabs + unified tool switcher sheet,
    properly sized desktop/tablet sidebar groups, unified global
    connection/tool-health indicator, keyboard navigation & focus-return
    management for sheets/drawers/sub-tabs/modals).
  - Consolidate all tool stylesheets into `@layer` with one canonical
    breakpoint set (retiring the 4 styling generations and 5 inconsistent
    breakpoints `720/760/768/900/1024px`).
  - Build shared primitives: `<PageHeader>`, `<SplitPane>`,
    `<WorkspacePicker>`, `<WorktreePicker>`, `<SubTabs>`, `<EmptyCard>`,
    `<Timestamp>`, `useWideLayout`, `useDocumentFocus` (alongside `<ErrorCard>`
    from `E34-T1`).
  - Record design-system requirements/ADR updates (D49, D53).

### `E34-T3`: Full 8 Non-Haeryong Tool Areas UI Migration & Visual QA
- **Settings & Dolgorae:** Reorganize Settings' 8 stacked sections into clean
  sub-tabs (General, External Access / Port / Tailscale, Workspaces, Tool
  Registry, Notifications, Diagnostics) and streamline `ToolRegistry`
  readability; align Dolgorae areas (Inbox, Sessions, Roles, Workspaces) using
  Generation-A structure as baseline onto the unified shell, global workspace
  context, and `<ErrorCard>`.
- **Workflows (Podway), Checks (Gaori), Docs Sync (Sanho) & Usage (Gaebokchi):**
  Migrate all four areas off legacy `.read-form-card`, unstyled `<select>`, raw
  `<ul>`, `outline: 2px solid currentColor`, and raw ISO timestamps onto the
  unified card/split/subtab/timestamp/error primitives.
- **Resources (Haepari), Reviews (Mulgae) & Handoffs & Memos (Sorage):**
  Deduplicate `focus`/`wide` hooks and consolidate CSS layers/breakpoints in
  Resources and Reviews; align Sorage Handoffs, Memos, and Channels views to
  unified primitives and absorb `E29-FB-002` from
  [deferred-feedback.md](../deferred-feedback.md) (localize raw English tokens
  `read`/`not_started`/`user` in Korean metadata, refine 390x844 Memo search
  placeholder truncation, UUID wrapping, bottom-nav scroll clearance for
  focused Step-Up inputs, and evaluate automatic Sorage health recovery after
  daemon restart).
- **Visual & Accessibility QA:** Verify desktop (`1440x900`, `1280x900`),
  tablet (`834x1194`), and mobile (`390x844`) light/dark with 0px horizontal
  overflow plus keyboard-navigation & focus-return checks across all 8 areas.

### `E34-T4`: Gate K10 Cutover, `WKWebView` Branch A/B Spike, Single-Gateway Proxy, Remote Draft Routing & `ViewerChannel` v3
- **Entry prerequisite:** `E34-T3` Completed AND whole-Epic **Gate K10**
  (**Satisfied 2026-12-18** via Handoff `294e9f91-a636-4bb2-b2a2-51b74622cb67`:
  `Haeryong EPIC-017` `ff385c13` + `EPIC-018` `330c696c`/`431e5bab`, isolated
  packet `../.producer-packets/k10-haeryong-epic018/haeryong` `0.1.1-epic018`
  SHA-256 `e4033111ca409d13f8b9d29336ba590a24a3dc4e7393ac1b105b4d1175111209`,
  `schema.json` `sha256:ad0b1d76...`, `operation-manifest.json` (`203` ops,
  `40` errors) `sha256:55afde5a...`, `response-sensitivity.json`
  `sha256:0925edb7...`, `use-haeryong` `1.4.1` `sha256:25370d64...`).
- **Sorage Handoff `652e225f` follow-up items — verified at Gate K10 (`431e5bab`) intake:**
  1. **`POST /api/v1/drafts/{id}/reject` contract (`Resolved`):** Verified in
     pinned `operation-manifest.json` (`post-drafts-id-reject`, `class: "action"`,
     `remote: true`, `actor: "either"`, `requires: "features.drafts"`,
     `idempotency: "key-required"`, `outcome_lookup: "operation-outcome"`,
     `If-Match` header, closed `{}` JSON body → `200 OK` projected `DraftView`
     + `ETag` header) and `response-sensitivity.json` (`action_projections`
     12-field allowlist matching `get-drafts-id`, including `title` and
     `default_page`; `40` static error codes in manifest). Note also that under
     `Aquarium-Origin: remote`, `GET /api/v1/operations/{id}` for local-only
     receipts returns `403 FORBIDDEN`.
  2. **`shell_origins` & `Aquarium-Shell-Origin` loopback HTTPS (`Resolved — Branch B required on K10`):**
     Verified in `431e5bab` (`CanonicalShellOrigin` in
     `internal/application/configuration/shell_origins.go` and
     `internal/adapters/http/v1/cockpit_render.go`): `scope: "local"` accepts
     strictly `http://127.0.0.1:<port>` and `scope: "remote"` rejects loopback
     (`https://127.0.0.1:<port>` fails with `400 INVALID_REQUEST`). Therefore,
     against the pinned Gate K10 binary, `E34-T4` executes **Branch B**
     (same-origin local-only `http://127.0.0.1:17425` proxy + grant-stripped
     subframes + updated `library_darwin.m` policy, verified in real
     `WKWebView`); Branch A (`https://127.0.0.1:<port>` retirement of `17425`)
     is deferred unless Haeryong separately amends `CanonicalShellOrigin`.
  3. **`wip/draft-ux-reference-for-epic-018` preservation (`Confirmed`):**
     Preserved at `stash@{0}` in `../haeryong` (not dropped during `EPIC-018`).
- **Gate K10 contract pins & legacy removal:**
  - Pin Haeryong `EPIC-018` final digests in
    `internal/cockpit/contracts/haeryong_k2.go` (removing hardcoded `202`/`40`
    counts and admitting `DraftView.title`/`default_page`, Draft reads,
    `get-drafts-id-file`, `POST /api/v1/drafts/{id}/reject`, and `remote: true`
    Draft endpoints).
  - Remove legacy I6 v1 `renderer_mappings`, `origin_bindings.remote`,
    `renderer_tailnet_first_required`, `renderer_remote_unmapped`,
    `renderer_bind_conflict`, and `/__haeryong/handoff` paths across
    `internal/cockpit/contracts/library_policy.go`, `library.go`,
    `internal/cockpit/router/library.go`, and `library_panel_confirmation.go`.
  - Update `REQ-COCKPIT-014` (admitting `get-drafts-id-file` attachment-only
    stream alongside `library-file` under D55) and supersede `REQ-COCKPIT-015`
    (consumable build verification retired under D53), recording I6 v2
    requirements/ADR updates (D49, D53).
- **macOS `WKWebView` Branch A/B spike (D54):** Verify real `WKWebView`
  handshake (`origin === "null"`) and `N1` nested relative iframe hydration and
  settle into one explicit branch:
  - **Branch A (Primary — Unified HTTPS shell):** Parent and proxied renderer
    share `https://127.0.0.1:<port>` (`frame-ancestors 'self'`, parent CSP
    `frame-src 'self'`); retire `libraryPort` (`17425`), `DesktopLibrary`
    ingress, `X-Gul-Library-Grant`, and `internal/desktop/library_darwin.m`
    separate-window bounce logic.
  - **Branch B (Fallback — Local-only `17425` retained if WebKit restricts
    self-signed HTTPS opaque-sandbox framing):** Mount `/r/`, `/rd/`, and
    `/__haeryong/loader.js` proxy routes on `http://127.0.0.1:17425`
    (`internal/host/library.go`, `internal/delivery/web/bundle.go`) so parent
    and renderer share the `17425` origin (`frame-ancestors 'self'`, parent CSP
    `frame-src 'self'`), strip `X-Gul-Library-Grant` from proxied subframes and
    upstream requests, and update `internal/desktop/library_darwin.m` subframe
    navigation policy to allow only `/r/`·`/rd/`·`/__haeryong/loader.js`
    subframes while blocking non-renderer Gul shell subframes.
- **Single-gateway streaming reverse proxy & header/response hygiene:**
  - Implement `internal/delivery/api/library_proxy.go` for `/r/{token}/...`,
    `/rd/{token}/...`, and `/__haeryong/loader.js` over Haeryong's UDS: verify
    live UDS peer UID and current Haeryong registration binding on every
    request; strip all inbound `Cookie`, `Authorization`, `Aquarium-*`,
    `X-Gul-*`, and `X-Forwarded-*` headers; reconstruct trusted server-owned
    `Aquarium-Shell-Origin`; emit `Aquarium-Origin` (`local` or `remote`)
    **exactly once**; enforce a strict response-header allowlist
    (`Content-Type`, `Content-Length`, `ETag`, `Last-Modified`,
    `Accept-Ranges`, `Content-Range`, `Vary`), block `Set-Cookie`, `Location`,
    `Refresh`, `Clear-Site-Data`, `Link`, `Alt-Svc`, `Access-Control-*`, and
    `Content-Security-Policy-Report-Only`, disable automatic upstream redirect
    following (never forwarding upstream `3xx` `Location` on Gul's origin), set
    `Content-Security-Policy: sandbox allow-scripts allow-forms allow-popups;
    frame-ancestors 'self'`, `Cache-Control: no-store`, and
    `X-Content-Type-Options: nosniff`; deflect direct top-level document
    navigations (`Sec-Fetch-Dest: document`).
  - Add regression tests confirming both `serviceclient` UDS routes and the
    reverse proxy emit a single `Aquarium-Origin`, block disallowed upstream
    response headers/redirects, and send
    `POST /api/v1/render-delivery/principal-end` without
    `Aquarium-Origin: remote`.
- **Remote Draft routing & `ViewerChannel` v3:**
  - Add closed router allowlist entries (`internal/cockpit/router/library_console.go`),
    §11 server-side field-allowlist DTO projections
    (`internal/cockpit/contracts/haeryong_projection.go`, stripping host paths
    and private fields), and remote stream admission
    (`internal/cockpit/router/router.go`) for all Draft reads (`list`,
    `detail`, `files`, `history`, linked jobs), attachment-only Draft candidate
    file download (`get-drafts-id-file`, `Content-Disposition: attachment`,
    `X-Content-Type-Options: nosniff`), Draft render sessions
    (`/api/v1/drafts/{id}/render-sessions*`),
    `POST /api/v1/drafts/{id}/publish`, and `POST /api/v1/drafts/{id}/reject`
    on both local and remote origins (D55), while enforcing Mac-local-only
    denial on `PATCH /api/v1/drafts/{id}`, `uploads*`, `imports`,
    `admin_config`, `providers`, and `session revoke`.
  - Upgrade `frontend/src/library-viewer.ts` (`LibraryViewerChannel` v3):
    `librarySandbox = "allow-scripts allow-forms allow-popups"`,
    `event.origin === "null" && event.source === frameWindow`,
    `data-haeryong-session` + SHA-256 `session_proof` + one-time nonce +
    generation binding, `N1` nested relative iframe hydration, trusted-parent
    logical new-tab opening with capability tokens stripped, and all 5
    `RenderSessionLease` recovery cases explicitly enumerated against Gate K10:
    (a) when `session_id` is recoverable via producer outcome lookup
    (`GET /api/v1/operations/{operation_id}`) or Gul's local principal journal,
    close/delete that exact `session_id` and reopen with a fresh key; (b) when
    `session_id` is permanently unrecoverable, never synthesize a sessionless
    Close and instead follow the Gate K10 producer contract (safe fresh-key
    reopen or bounded lease-expiry / principal-scoped reconciliation).

### `E34-T5`: Retire `vendor/haeryong-k2`, Gul-Native Library/Published/Draft Readers, `EPIC-012` Slot & `E34` Acceptance
- **`vendor/haeryong-k2` retirement & build/test cleanup:**
  - Delete `frontend/vendor/haeryong-k2/`, migrate shared transport types in
    `frontend/src/platform/library-transport.ts` to Gul-owned types under
    `frontend/src/library/`, remove `verifyHaeryongConsumable()` from
    `frontend/scripts/build.mjs`, delete
    `frontend/scripts/check-haeryong-consumable.mjs`, delete or replace
    `frontend/scripts/check-haeryong-consumable.test.mjs` (mandatory `make test`
    Bun path) with retirement assertions, replace
    `internal/cockpit/contracts/haeryong_consumable_test.go` with Go retirement
    guards asserting `vendor/haeryong-k2/` is absent, remove `styles.css:1`
    `@import` of `screens.css`, and retire `<div ref={host} />` dual-chrome
    panels and the 2-step `"문서 열기"` flow in `library-frame.tsx` /
    `library-viewer-shell.tsx`.
- **Gul-native Unified Library, Published Reader & `EPIC-012` slot:**
  - **Unified Library (`/cockpit/library`):** Explicit `상태` column
    (`발행됨`/`미발행`), 3-mode segmented filter (`발행됨` default /
    `미발행` / `전체`, synced with `?status=unpublished|all`), dual-cursor
    merge/dedup/multi-revision handling, consuming `DraftView.title` /
    `default_page`, `Revisit` filter/indicator parity, and responsive mobile
    cards.
  - **Published Reader:** Instant `/r/{token}/...` rendering on open,
    integrated Files/Context/Review/**Revisit** (read + toggle/update)/Notes/
    Lifecycle drawers, and passive `"개정 초안 보기"` banner when active
    (`ready`/`preparing`) revision drafts exist for the `document_id`.
  - **`EPIC-012` Wiki Manager slot:** Reserve clean navigation and view slots
    in Gul's unified shell for Gul-native `EPIC-012` Wiki Manager UI
    (implemented in `INIT-08` `E32-T1`).
- **Gul-native Full-Page Draft Reader (`/cockpit/library/drafts/{draft_id}` — Local & Remote):**
  - Instant `/rd/{token}/...` preview over both local and remote Gul with zero
    manual "check files" click; explicit screens for `preparing`, `rejected`,
    `failed`, `published`, and no-HTML states.
  - Multi-page sync (`?page=`, file list, Back/Forward) without lease teardown;
    stale-candidate isolation on replace or authority loss.
  - Top-bar **발행(Publish)** (`POST /api/v1/drafts/{id}/publish`, resolving
    exact `(document_id, version_id)` via `versionDetail(published_version_id)`
    when `draft.document_id` is `null`; separating post-Publish lookup retry
    from direct resolved Reader link; `409`/`412`/lost-response/restart guards
    with zero auto-republish/rebase) + **거부(Reject)** confirmation calling
    `POST /api/v1/drafts/{id}/reject` (`If-Match` + `Idempotency-Key`, closed
    `{}` body) + collapsible `초안 정보·작업` drawer (metadata,
    attachment-only candidate file download via `get-drafts-id-file` on both
    local and remote Gul, linked job, revision history; candidate Replace
    `PATCH /api/v1/drafts/{id}` and uploads/imports strictly gated to Mac-local
    Gul only).
- **Acceptance campaign & promoted evidence:** Execute §3 below and promote
  evidence to `evidence/aquarium/E34-T5/`.

---

## 3. Acceptance Contract (`E34-T5`)

### 3.1 Environment
- **Gul:** `E34` candidate with isolated data directory and port; zero mutation
  of real `~/.dolgorae`, `~/Library/Application Support/Gul`, or real tool
  homes/profiles.
- **Haeryong:** Pinned isolated Gate K10 (`EPIC-018`) release/test binaries
  with `network.remote_enabled: false` (UDS local-only, zero external Haeryong
  ports).
- **Sibling 8 tools:** Reused pinned isolated real builds already qualified by
  prior Gates (`K1` Dolgorae, `K3` Podway & Gaori, `K4` Sanho & Gaebokchi,
  `K5` Haepari & Mulgae, `K6` Sorage) bound in isolated homes/worktrees so all
  9 tool areas are exercised on real tool builds.
- **Viewports:** Desktop (`1440x900`, `1280x900`, light/dark), representative
  tablet (`834x1194` inside `768–1023px`, light/dark), and separate-device
  Tailscale mobile (`390x844`, light/dark) over **Gul's single exposed
  Tailscale Serve HTTPS port**.

### 3.2 Scenarios
1. **Port & Tailscale ON/OFF + `gul diagnose --json`:** Edit Port in Settings,
   toggle Tailscale ON and cleanly OFF (`tailnetHost: ""`), confirm saved vs
   effective (running) vs live Serve observed state separation (including
   pending-restart and LaunchAgent flag-override precedence), confirm
   structured field-level validation errors (including tool-neutral
   socket-path length errors preserving Korean guidance), and verify
   `gul diagnose --json` 5-state separation plus stale-Serve / wrong-upstream
   detection when `tailnet_host` is empty (`""`).
2. **Host HTTP rejections & `<ErrorCard>` 1:1 correlation (Branch-aware):**
   Trigger `401/403/404/409/410/429/503` rejections across:
   - **Branch A:** main HTTPS `protectIngress`, auth/session-expiry `401`
     redirect, ConnectRPC, and Library Console/API routes.
   - **Branch B:** main HTTPS `protectIngress` + downstream API routes **and**
     the separate HTTP `17425` `libraryHandler` early-rejection path.
   Verify mobile `<ErrorCard>` (and transient sign-in correlation banner on
   `401` expiry) displays observed `(operation, status, code, reason,
   request_id)` with `role="alert"`, preserves §2.4/§11 remote error discipline
   (Gul-defined safe reasons only, never raw upstream `message`/`details`/
   `recovery`), and matches scrubbed `http.rejected` records in `gul.log` 1:1
   with zero leaked tokens, cookies, capability secrets, or raw
   Host/path/query strings.
3. **Unified 9-tool design system, navigation & keyboard accessibility:** Walk
   all nine tool areas (Dolgorae, Library, Workflows, Checks, Docs Sync, Usage,
   Resources, Reviews, Handoffs & Memos, plus Settings sub-tabs) across desktop
   (`1440x900`, `1280x900`), tablet (`834x1194`), and mobile (`390x844`)
   light/dark with 0px horizontal overflow, single-row mobile nav + tool
   switcher sheet, keyboard navigation & focus-return verification (tool
   switcher, Settings sub-tabs, Reader/Draft drawers, confirmation modals), and
   `E29-FB-002` UX fixes verified.
4. **Published Reader & Local/Remote Draft Reader over single Tailscale port:**
   - Unified Library (`발행됨`/`미발행`/`전체`, `?status=unpublished|all`,
     dual-cursor merge, `DraftView.title`/`default_page`, §11 Draft DTOs).
   - Instant Published Reader (`/r/{token}/...`) with `origin === "null"`,
     `session_proof`, `N1` nested relative iframe hydration, logical new-tab
     opening with stripped capability tokens, 5-case lease recovery (both
     recoverable and permanently unrecoverable `session_id` paths), passive
     `"개정 초안 보기"` banner, and Files/Context/Review/**Revisit**/Notes/
     Lifecycle drawers (local & remote Revisit read/toggle regression parity).
   - Local AND Remote Full-Page Draft Reader (`/cockpit/library/drafts/{draft_id}`):
     instant `/rd/{token}/...` preview, explicit state screens, multi-page sync
     without lease teardown, stale-candidate isolation, top-bar Publish
     (`versionDetail` resolution + `409`/`412`/lost-response/restart guards)
     and Reject (`POST /api/v1/drafts/{id}/reject`), and collapsible
     `초안 정보·작업` drawer with local & remote `get-drafts-id-file`
     attachment download and Mac-local-only `PATCH` Replace / uploads / imports.
5. **Legacy retirement & `WKWebView` branch proof:** Confirm `vendor/haeryong-k2`,
   `screens.css`, `check-haeryong-consumable.mjs`, legacy
   `check-haeryong-consumable.test.mjs` vendor dependency, `renderer_mappings`,
   `origin_bindings.remote`, and `/__haeryong/handoff` are absent, and verify
   real `WKWebView` handshake and `N1` nested hydration on the resolved Branch
   A or Branch B desktop path.

### 3.3 Negative, Security & Privacy Checks at the Remote Boundary
- Proxied `/r/`, `/rd/`, and `/__haeryong/loader.js` requests verify live UDS
  peer UID and registration binding, strip `Cookie`, `Authorization`,
  `Aquarium-*`, `X-Gul-*`, and `X-Forwarded-*`, reconstruct trusted
  `Aquarium-Shell-Origin`, emit `Aquarium-Origin` exactly once, enforce a
  strict response-header allowlist blocking `Set-Cookie`/`Location`/`Refresh`/
  `Clear-Site-Data`/`Link`/`Alt-Svc`/`Access-Control-*`/redirect following plus
  `CSP: sandbox allow-scripts allow-forms allow-popups; frame-ancestors 'self'`,
  `Cache-Control: no-store`, and `X-Content-Type-Options: nosniff`, and deflect
  `Sec-Fetch-Dest: document` top-level navigations.
- `POST /api/v1/render-delivery/principal-end` is sent without
  `Aquarium-Origin: remote`.
- Draft reads return only §11 allowlisted DTO fields (zero host paths or
  private fields); `get-drafts-id-file` streams strictly with
  `Content-Disposition: attachment` and `X-Content-Type-Options: nosniff` (zero
  inline HTML).
- Remote requests to `PATCH /api/v1/drafts/{id}`, `uploads*`, `imports`,
  `admin_config`, `providers`, and `session revoke` fail closed (`403`).
- No capability token, cookie, or credential appears in logical URLs, saved
  positions, `postMessage` payloads, or `gul.log`.

### 3.4 Promoted Evidence
Promoted `E34-T5` acceptance package under `evidence/aquarium/E34-T5/` binding
all 9 pinned real tool build identities (Gate K10 Haeryong `EPIC-018` plus
reused Gate K1/K3/K4/K5/K6 pins) and isolated environments, `make test` and
`make test-library-shell` logs, desktop/tablet/mobile light & dark screenshots,
keyboard-focus checks, `gul diagnose --json` snapshots, and scrubbed
`http.rejected` correlation logs.
