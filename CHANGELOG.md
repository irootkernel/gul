# Changelog

## v0.1.2 - Unreleased

## v0.1.1 - 2026-12-28

### Added

- Expand Gul into the Aquarium cockpit platform with desktop Tool Registry and Settings health, verified local/remote ingress and 5-minute step-up re-authentication, device session audit, merged visibility-gated Watch/Focus event fan-in, Workspace Git repo/worktree anchors, Dolgorae v2 correlation context and workspace/ref session filters, and optional Dolgorae runtime controls (enabling or disabling Dolgorae auto-start without blocking other cockpit tools or local Workspace registration).
- Inspect read-only Podway Workflows per linked worktree (`PANEL` two-step handshake with operator-confirmed digest adoption, DAG, attempts, blockers, goals, groups, and keyset-paged archives) and Gaori Checks (`LIVEM`/`OBSRV` live running markers, verified redacted log excerpts, and explicit conditional duration estimates).
- Inspect Sanho Docs sync per worktree with `-C` contract handshakes, live visibility-gated polling and sibling registry notices on hardened builds (`v0.2.10` stays explicit-only), and inspect Gaebokchi Usage snapshots with reported usage periods and reset times.
- Follow Haepari (`v0.1.2`) resources, jobs and lock queues by project, and Mulgae (`EPIC-021`/`EPIC-022`) review runs, status, inspections and finding summaries, in read-only Resources and Reviews areas on desktop and phone, while review decisions stay advisory and finding and report text opens only on the Mac.
- Review and act on Sorage Handoffs, manage Memos with replay-only lost-connection recovery and draft preservation, and inspect read-only Channels on desktop and phone over official `sorage v0.2.0` (`71` operations, `74` static error codes, same-UID Unix domain socket service profile, click-only `handoff.content`, safe proxied attachment downloads with zero inline HTML, and CLI/MCP/agent-owned Handoff compose/upload under Item 14 Option A).
- Edit the local HTTPS port and toggle Tailscale remote access cleanly ON/OFF in desktop Settings with separated saved, running, LaunchAgent flag-override, and live Serve health (`serveHealth`/`serveReason`) visibility, run `gul diagnose --json` for machine-readable 5-state diagnostics including stale-Serve checks when remote access is disabled, and inspect scrubbed `http.rejected` request IDs directly on shared `<ErrorCard>` displays across all views and sign-in transitions.
- Unify Gul into a single-app responsive navigation shell (`248px` desktop sidebar, `68px` tablet icon rail + drawer, 1-row `56px` mobile bottom bar + accessible modal sheet, `Cmd+K`/`Ctrl+K` Command Palette with deterministic focus return, direct `Podway`/`Gaori`/`Mulgae` navigation labels, unified connection & tool-health summary), `@layer` CSS with canonical `<768px` / `768–1023px` / `>=1024px` breakpoints, and shared UI primitives/hooks (`<PageHeader>`, `<SplitPane>`, `<WorkspacePicker>`, `<WorktreePicker>`, `<SubTabs>`, `<EmptyCard>`, `<Timestamp>`, `useWideLayout`, `useDocumentFocus`) across Settings, Dolgorae, and all cockpit tool areas.
- Serve Haeryong over Gate K10 (I6 v2, Branch B) single-gateway `/r/`, `/rd/`, and `/__haeryong/loader.js` streaming proxies across the main HTTPS gateway and `http://127.0.0.1:17425`, with hardened `WKWebView` child-frame isolation, `LibraryViewerChannel` v3 (`origin === "null"`, SHA-256 `session_proof`, nested iframe hydration, token-free `reader.open_tab`, and lease recovery), and Gul-native Unified Library (`발행됨`/`미발행`/`전체` dual-cursor view, private search, inline plain-text Notes, Review/Revisit, reading-position save, lifecycle plan/commit and job cancellation, Mac-local native directory import and file download), instant Published Reader (with `Revisit` drawer and passive `"개정 초안 보기"` banner), and Full-Page Local & Remote Draft Reader (`/cockpit/library/drafts/{draft_id}` with `/rd/` preview, attachment-only file download, publish, and reject under §11 DTO projections).
- Follow one piece of work across all Aquarium cockpit tools with memory-only 1-hop cross-tool correlation (`INIT-07`): bidirectional clickable links and §7.2 anchor disclosures (`Task`, `Epic`, `Commit`, `Repo`, `Worktree`) across Sessions (Dolgorae), Workflows (Podway `v0.2.20` `session.context`), Checks (Gaori `CTXRF` + live `ContextRef` filter), Reviews (Mulgae `EPIC-022`), Resources (Haepari `v0.1.2` Go-core lock-request joins with browser-wide handle stripping), Handoffs & Memos (Sorage `v0.2.0` + target-only read-only Channels navigation), Library (Haeryong documents/versions/jobs + `?context_ref=` filter + 0-ref Draft joins), and Docs Sync (Sanho `application_commit` joins), with bounded selection-time reverse lookups, zero inactive background polling, and Usage cleanly excluded.
- Manage Haeryong `EPIC-012` Wiki Manager natively on the Mac (`Desktop` and loopback `Local` ingresses) inside the Library `/wiki` tab over Gate K8 (`haeryong-epic012`), covering Providers & Dolgorae readiness, Runs & Gate Audit (with AI-disabled admission gating and explicit run submission), Proposals & Owner Approvals (with Gul Step-Up, confirmation, `If-Match` CAS, and draft handoff), Personas & immutable role contracts, and Manager Notes (with escaped body rendering and Step-Up deletion), while failing closed (`403`) with an explicit Mac-local-only notice on remote Tailscale sessions (`E32-FB-001`).

### Changed

- Require official `sorage v0.2.0` (`71` operations, `74` static error codes, retiring `ARTIFACT_TOO_LARGE` and `CHN_TOO_LARGE`), so existing pre-`v0.2.0` Gate K6/K7/K9 Sorage registrations report `incompatible` until updated to the `sorage v0.2.0` digest in Mac Settings.
- Complete Gul-only operation against headless Haeryong and Sorage without their retired web UIs or Companion, retiring `session.exchange`, `handoff.upload`, and `handoff.revise.upload` from the Sorage contract profile.

### Fixed

- Bind Draft preview `LibraryViewerChannel` handshakes to `opened.version_id` and `opened.draft_id` so new and revision Haeryong `/rd/` drafts complete loading instead of timing out.
- Switch relative same-origin Library and Cockpit fetch requests to `mode: "cors"` so macOS WebKit preserves `Origin` headers under `Referrer-Policy: no-referrer` instead of triggering `403` rejections.
- Restore high-contrast readability in the desktop Branch B Library viewer, polish Library/Wiki Manager controls and mobile filter layout, and show actionable Korean guidance on `library_ingress_denied` errors.

## v0.1.0 - 2026-11-28

### Added

- Operate Dolgorae sessions from the macOS 14+ Apple Silicon app or an authenticated browser after local password setup.
- Connect the Gul host to Dolgorae v2 over a verified local Unix socket.
- Start and resume sessions with available Dolgorae drivers, models, and Roles.
- Follow delegated work in the session tree and inspect Specialist mailboxes.
- Review and resolve pending approvals from a shared queue.
- Save prompt drafts with attachments and revisit conversation history.
- Inspect Workspace files and Git diffs in read-only views.
- Browse Roles and create, clone, or edit Workspace Roles.
- Opt in to encrypted session notifications in supported HTTPS browsers.
- Keep active Dolgorae work running when Gul restarts.
- Host Gul headlessly via `serve`, `launchd-plist`, and `diagnose` with fail-closed Tailscale Serve access that blocks Funnel.
- Back up, verify, and restore Gul data offline using the paired backup script.
