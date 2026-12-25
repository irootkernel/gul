# Changelog

## v0.1.1 - Unreleased

### Added

- Open Haeryong's Korean Library screens in Gul. Search privately, edit inline plain-text Notes, review and revisit documents, save a reading location, and request job cancellation.
- Inspect Sanho Docs sync per worktree with `-C` contract handshakes, live visibility-gated polling and sibling registry notices on hardened builds (`v0.2.10` stays explicit-only), and inspect Gaebokchi Usage snapshots with reported usage periods and reset times.
- Follow Haepari (`v0.1.2`) resources, jobs and lock queues by project, and Mulgae (`EPIC-021`/`EPIC-022`) review runs, status, inspections and finding summaries, in read-only Resources and Reviews areas on desktop and phone. Review decisions stay advisory, and finding and report text opens only on the Mac.
- Review and act on Sorage Handoffs, manage Memos with replay-only lost-connection recovery and draft preservation, and inspect read-only Channels on desktop and phone over Sorage's Gate K6 (`EPIC-026`) same-UID Unix domain socket service profile (`handoff.content` stays click-only, attachments download safely via Gul's proxy with zero inline HTML, and Handoff compose/upload remains CLI/MCP/agent-owned under Item 14 Option A).
- Edit the local HTTPS port and toggle Tailscale remote access cleanly ON/OFF in desktop Settings with separated saved, running, LaunchAgent flag-override, and live Serve health (`serveHealth`/`serveReason`) visibility, run `gul diagnose --json` for machine-readable 5-state diagnostics including stale-Serve checks when remote access is disabled, and inspect scrubbed `http.rejected` request IDs directly on shared `<ErrorCard>` displays across all views and sign-in transitions.
- Unify Gul (`v0.2`) into a single-app responsive navigation shell (`248px` desktop sidebar, `68px` tablet icon rail + drawer, 1-row `56px` mobile bottom bar + accessible modal sheet, `Cmd+K`/`Ctrl+K` Command Palette with deterministic focus return, direct `Podway`/`Gaori`/`Mulgae` navigation labels, unified connection & tool-health summary), `@layer` CSS with canonical `<768px` / `768–1023px` / `>=1024px` breakpoints, and shared UI primitives/hooks (`<PageHeader>`, `<SplitPane>`, `<WorkspacePicker>`, `<WorktreePicker>`, `<SubTabs>`, `<EmptyCard>`, `<Timestamp>`, `useWideLayout`, `useDocumentFocus`).
- Migrate Settings (`6` `<SubTabs>`, streamlined `ToolRegistry` status pills & metadata), Dolgorae (`Inbox`, `SessionTree`, `Roles`, `Workspaces`, `NewSession`), and all non-Haeryong tool areas (`Podway`, `Gaori`, `Sanho`, `Gaebokchi`, `Haepari`, `Mulgae`, `Sorage`) onto the Gul `v0.2` shared primitives and deduplicated hooks, resolving `E29-FB-002` (localized Korean Handoff status/actor labels, mobile Memo search placeholder/width, non-wrapping-per-char monospace IDs, mobile Step-Up bottom-bar clearance, and automatic Sorage health recovery after daemon restart).
- Cut Haeryong transport over to Gate K10 (I6 v2, Branch B): replace legacy per-version renderer origins and `/__haeryong/handoff` with Gul's single-gateway `/r/`, `/rd/`, and `/__haeryong/loader.js` streaming proxy across both the main HTTPS gateway and `http://127.0.0.1:17425`, harden `WKWebView` child frame isolation with grant stripping, enable remote Draft reads, `/rd/` preview, attachment-only `get-drafts-id-file` download, publish, and `POST .../reject` under §11 DTO projections, and upgrade `LibraryViewerChannel` to v3 (`origin === "null"`, SHA-256 `session_proof`, `N1` nested iframe hydration, token-free `reader.open_tab`, and 5-case lease recovery).
- Deliver Gul-native Unified Library (`발행됨`/`미발행`/`전체` filter with dual-cursor merge, `DraftView` title/default-page, `Revisit` parity, mobile cards), instant Published Reader (`Revisit` drawer + passive `"개정 초안 보기"` banner), reserved `EPIC-012` Wiki Manager slot, and Full-Page Local & Remote Draft Reader (`/cockpit/library/drafts/{draft_id}`), retiring `frontend/vendor/haeryong-k2`, `check-haeryong-consumable.mjs`, and `screens.css` dual chrome; make browser and native WKWebView automated test harnesses headless-by-default (`GUL_TEST_HEADED=1` opt-in for visible inspection) and complete consolidated 9-tool §3 acceptance (`gul diagnose --json` 5 states, `<ErrorCard>`/`http.rejected` 1:1 correlation, 4-viewport light/dark UI checks, K10 Haeryong UDS + remote security guards).
- Follow one piece of work across all Aquarium cockpit tools with memory-only 1-hop cross-tool correlation (`INIT-07`): bidirectional clickable links and §7.2 anchor disclosures (`Task`, `Epic`, `Commit`, `Repo`, `Worktree`) across Sessions (Dolgorae), Workflows (Podway `v0.2.20` `session.context`), Checks (Gaori `CTXRF` + live `ContextRef` filter), Reviews (Mulgae `EPIC-022`), Resources (Haepari `v0.1.2` Go-core lock-request joins with browser-wide handle stripping), Handoffs & Memos (Sorage `EPIC-028` + target-only read-only Channels navigation), Library (Haeryong Gate K10 documents/versions/jobs + `?context_ref=` filter + 0-ref Draft joins), and Docs Sync (Sanho `application_commit` joins), with bounded selection-time reverse lookups, zero inactive background polling, and Usage cleanly excluded.
- Manage Haeryong `EPIC-012` Wiki Manager natively on the Mac (`Desktop` and loopback `Local` ingresses) inside the Library `/wiki` tab over Gate K8 (`haeryong-epic012`), covering Providers & Dolgorae readiness, Runs & Gate Audit (with AI-disabled admission gating and explicit run submission), Proposals & Owner Approvals (with Gul Step-Up, confirmation, `If-Match` CAS, and draft handoff), Personas & immutable role contracts, and Manager Notes (with escaped body rendering and Step-Up deletion), while failing closed (`403`) with an explicit Mac-local-only notice on remote Tailscale sessions (`E32-FB-001`).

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
