# INIT-08 Haeryong EPIC-015 Parity Preflight Record (Gul E32-T2)

## 1. Pinned Identities

| Field | Value |
| --- | --- |
| Schema | `gul.haeryong-parity-preflight/v1` |
| Work Unit | `E32-T2` (`INIT-08`) |
| Handoff Status | `pending_e32_t3_release` |
| Gul Subject Commit | `efee198e930e53de6d231f6d8e9fe51c82f00064` (`working_tree_dirty: true`, `staged_changes_present: false`) |
| Haeryong Gate K8 Binary (`haeryong-epic012`) | `sha256:58cac8de865d04c8fbdd7d115b81adf2d0b80e5384e86c7872aa37a8e9e17c05` (commit `090b78e`, SQLite rev `35`) |
| Haeryong Schema (`schema.json`) | `sha256:7ed7e3a166e51951c48f0f2fc1baad0cf1d136a6343cb3525cfdf14df13cd573` |
| Haeryong Operation Manifest (`operation-manifest.json`) | `sha256:5d165efd4e0d42688557bfbacdb6a25afd4443282b87c16e44978f2ff91c9c90` (`223` ops, `40` errors) |
| Haeryong Response Sensitivity (`response-sensitivity.json`) | `sha256:0925edb704cc6ae680b008ddf93ba22c900173c50bfd1976194215d173abe288` |
| Computed Verdict Summary | `1` Pass / `5` Fail / `1` Indeterminate |

## 2. EPIC-015 Category Parity Matrix (Computed from Sub-Items)

| Category ID | Surface | Verdict | Sub-Item Evidence & Disposition Notes |
| --- | --- | --- | --- |
| `library_search_reader` | Library, Search, Published Reader & Reading Position | `Fail` | library=Pass: catalog GET /api/v1/projects and /api/v1/documents verified; search=Pass: library-search FTS returned imported document; reader=Pass: /r/ opaque-sandbox proxy + /__haeryong/loader.js + ReadBootstrap + Close verified on DesktopLibrary and Remote (top-level nav blocked 403); files=Pass: GET /api/v1/versions/{id}/files verified (including nested/note.txt from directory import); context=Indeterminate: DesktopLibrary Context/ContextStage routes were not exercised in this preflight; versions=Pass: GET /api/v1/documents/{id}/versions and GET /api/v1/versions/{id} verified; links=Pass: GET /api/v1/versions/{id}/references and /backlinks verified; source_evidence=Fail: source-evidence route is not exposed in Gul D16 allowlist; requires owner disposition prior to Haeryong TASK-015-01 |
| `review_revisit_notes` | Review CAS, Revisit CAS, Reading State & Inline Plain-Text Notes | `Pass` | review_cas=Pass: Review GET/PUT (If-None-Match: *), stale If-Match 412 conflict, fresh If-Match 200, and review/history verified; revisit_cas=Pass: Revisit GET/PUT (If-None-Match: *), stale If-Match 412 conflict, and fresh If-Match 200 verified; notes_inline_and_delete=Pass: Notes POST/GET/PATCH (If-Match), stale If-Match 412 conflict, fresh If-Match 200, history, and stepped-up NoteDeletePreview/DeleteNote/GetMutationOutcome verified; reading_state=Pass: SaveReadingPosition + GET reading-position (exists=true) and SavePagePosition + ReadPagePosition (exists=true) verified |
| `import_download` | Local Import/Upload & Safe Attachment Download | `Fail` | native_import=Pass: desktop LibraryPanel/NativeImport streamed to phase=imported over post-uploads/upload-entry-put/post-imports; remote NativeImport, post-uploads, and post-imports failed closed HTTP 403 with 0 upstream UDS calls; imported version files confirmed nested/note.txt; attachment_download=Pass: remote Cockpit/Download library-file returned 200 with Content-Disposition: attachment, nosniff, no-store, sandbox CSP, exact HTML bytes (zero inline HTML); native_save=Pass: desktop LibraryPanel/NativeSave streamed to phase=saved with byte-exact content; complete_directory_download=Fail: get-versions-id-package is not routed in Gul (Gul supports single-file attachment download per INIT-08 §5.1 while EPIC-015.md names complete result directory download); requires Master owner disposition prior to Haeryong TASK-015-01 |
| `drafts_maintenance` | Drafts Preview/Publish/Reject & Maintenance Jobs | `Fail` | drafts=Pass: Drafts list, detail, and files verified on Desktop and Remote; Draft preview /rd/ verified on DesktopLibrary and Remote with sandbox CSP and clean Close; remote PATCH /api/v1/drafts/{id} and NativeReplaceDraft failed closed HTTP 403 with 0 upstream UDS calls; Draft publish (state=published, published_version_id) and reject (state=rejected) verified; maintenance_jobs=Pass: Maintenance jobs GET /api/v1/jobs, GET /api/v1/jobs/{id}, and POST /api/v1/jobs/{id}/cancel wired (HTTP 200); question=Fail: question flow is not exposed in Gul D16 allowlist (CLI/MCP-retained); requires owner disposition prior to Haeryong TASK-015-01; generation=Fail: generation flow is not exposed in Gul D16 allowlist (CLI/MCP-retained); requires owner disposition prior to Haeryong TASK-015-01 |
| `epic012_wiki_manager` | EPIC-012 Wiki Manager (Mac-Local + Remote 403 + local_only) | `Indeterminate` | mac_local_endpoints=Pass: Mac-local (Local + Desktop) /gul.v2.LibraryManager/* GetProviders, GetPersonas, ListRuns, ListProposals, ListNotes, 3-field 404 NOT_FOUND, and 503 FEATURE_NOT_READY verified; remote_and_local_only_guards=Pass: Remote HTTP 403 fail-closed verified across all 12 /gul.v2.LibraryManager/* endpoints with 0 upstream UDS calls; post-local-v1-manager-mcp-tool (local_only) blocked on Local, Desktop, and Remote (Invoke 403 / Console 400) with 0 upstream UDS calls; live_ai_populated_records=Indeterminate: AI-populated run, attempt audit, proposal approve, and note records are unverified without a live Dolgorae LLM session; requires live-LLM or fixture disposition |
| `settings` | Library Settings & Retention Configuration (admin_config) | `Fail` | retention_config=Pass: Desktop GetConfiguration -> ConfigurationPlan -> ConfigurationCommit -> GetConfigurationOutcome advanced config_revision and retention.trash=7d; Remote admin_config endpoints failed closed HTTP 403 with 0 upstream UDS calls; sessions_sources_backup_ai_switch=Fail: sessions, sources, backup_status, and ai_switch settings are not exposed in Gul retention-only Settings panel; requires owner disposition prior to Haeryong TASK-015-01 |
| `lifecycle` | Trash Listing & Lifecycle Trash/Purge Plan/Commit | `Fail` | trash_and_purge=Pass: Desktop LifecyclePlan(trash) incl. live 3-part page_position item -> LifecycleCommit -> GetTrash -> LifecyclePlan(purge) -> LifecycleCommit -> GetMutationOutcome verified; Remote GetTrash 200, unstepped remote LifecyclePlan/LifecycleCommit 403 STEP_UP_REQUIRED and direct Invoke bypass 403 with 0 upstream calls; restore_and_archive=Fail: restore and archive lifecycle operations are not exposed in Gul library_panel_confirmation.go allowlist; requires owner disposition prior to Haeryong TASK-015-01 |

## 3. Security Boundary & Host-Isolation Audit

| Check | Observed |
| --- | --- |
| Total Audited UDS Calls | `186` |
| Live `page_position` 3-Part Lifecycle Item Proven | `true` |
| Remote Wiki Manager Upstream UDS Calls | `0` (all 12 endpoints HTTP `403`) |
| Remote Import/Upload Upstream UDS Calls | `0` (HTTP `403`) |
| Remote Settings (`admin_config`) Upstream UDS Calls | `0` (HTTP `403`) |
| Remote Unstepped/Bypass Lifecycle Upstream UDS Calls | `0` (HTTP `403`) |
| `post-local-v1-manager-mcp-tool` (`local_only`) Upstream Calls | `0` (HTTP `403` on all ingresses) |
| Protected Host Trees Untouched | `true` |
| Measured Scratch Cleanup Residue | `0/0/0` (processes/sockets/temp-dirs) |

## 4. Honest Unverified Disclosures

- `appkit_native_file_dialog_manual_click`: `unverified`
- `context_and_local_draft_replace`: `unexercised in this preflight (Context/ContextStage and NativeReplaceDraft)`
- `live_ai_populated_manager_records`: `unverified (isolated AI-disabled preflight without live Dolgorae LLM session)`
- `physical_handset`: `unverified`

## 5. Readiness & Owner-Disposition Statement

E32-T2 delivers this factual Haeryong EPIC-015 parity record against isolated Gate K8 haeryong-epic012 through Gul's real Host/BrowserBoundary/Router stack with zero real user-state mutation and measured 0/0/0 cleanup residue. Every exercised Gul surface passed live (unexercised: Context/ContextStage, local Draft replacement, live-LLM EPIC-012 runs; 1 Pass / 5 Fail / 1 Indeterminate across the 7 EPIC-015 categories). Per haeryong/docs/epics/EPIC-015.md, TASK-015-01 entry requires Master's explicit owner disposition on the listed D16/CLI-retained absent sub-items (source_evidence, complete_directory_download, question, generation, sessions/sources/backup_status/ai_switch, restore/archive) and unverified AI-populated Wiki Manager records before removing Haeryong's trusted UI. Handoff to Haeryong EPIC-015 occurs at Epic start after E32-T3 per INIT-08 §8 (handoff_status: pending_e32_t3_release).
