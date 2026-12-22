# INIT-07: Cross-tool correlation

| Field | Value |
| --- | --- |
| Order | 7 of 8 (enters after standalone Gul Epic `E34` under D53; revised pre-execution under D56, Interface Set Rev 1.7.0) |
| Status | Active |
| Package | [Podway XREFS already Completed in `v0.2.20` under D56] → Gul E30 (`E30-T1`..`E30-T4` preparation over delivered Dolgorae, Podway `v0.2.20`, Mulgae `EPIC-022`, Haeryong K10 and Haepari `v0.1.2` refs, Sanho commit joins, and Gaori/Sorage fixtures) → Gaori CTXRF; Sorage EPIC-028 → Gul E31 (integration and verification) |
| Acceptance Task | Gul E31-T2 |
| Index | [Initiatives](README.md) |
| Dossier | [Cockpit](../todo/GUL-COCKPIT.md), Section 4.8 |

## 1. Capability

1. From desktop (`Gul.app` / local browser) or phone (Tailscale Serve remote
   browser), the user follows one piece of work across tools: from a Dolgorae
   session to its Task, its Podway workflow, its Gaori check and its Mulgae
   review, and back.
2. All nine completed cockpit areas have an explicit correlation contract, with
   graph links representing direct 1-hop stored `context_refs` edges in both
   directions across primary-record nodes (such as `aq:podway:session:<uuid>`)
   and §7.2 anchor nodes (`aq:git:commit:<sha>`, `aq:git:repo:<sha256>`,
   `aq:git:worktree:<sha256>`, `aq:aquarium:epic:<id>`,
   `aq:aquarium:task:<id>`) (D56):
   - **Bidirectional `context_refs` graph and clickable cross-links (7 areas):**
     **Sessions** (Dolgorae `EPIC-036`), **Library** (Haeryong Gate K10
     `EPIC-017`/`EPIC-018`: persistent `context_refs` are stored on import
     intents, versions and jobs and returned on document, version and job reads,
     with `?context_ref=` filtering on Documents and Jobs lists; Drafts retain
     internal refs for publish inheritance while Draft read DTOs expose no
     `context_refs`, so Drafts join correlation through their originating job or
     published version and `aq:haeryong:draft:<uuid>` resolves target-only when
     referenced), **Workflows** (Podway `XREFS` `v0.2.20` via I4
     `route: "session.context"` / `podway context show`), **Checks** (Gaori
     `CTXRF`), **Reviews** (Mulgae `EPIC-021`/`EPIC-022`), **Resources**
     (Haepari `v0.1.2` `EPIC-011` public `context_refs` on `jobs.list`,
     `inspect`, and `locks.list` with `attribution=1`, upgrading
     `ContextRefList` badges in `resources-view.tsx` while
     `aq:haepari:lock-request:<request-id>` handle refs are never sent to any
     local or remote browser under §11 `publicContextRefs` and are used only
     inside Gul's Go core for graph joining), and **Handoffs & Memos** (Sorage
     `EPIC-028`, returning `context_refs` on both list and detail DTOs).
   - **Channels** (Sorage read-only `E29-T2`): target-only resolution for
     `aq:sorage:channel:<uuid>` when referenced by another record; persistent
     `context_refs` in Sorage live on Handoffs and Memos only
     (`aq:sorage:exchange:<uuid>` has no HTTP or Gul surface).
   - **Docs Sync** (Sanho `EPIC-004`): records no `context_refs`; joins
     `aq:git:commit:<sha>` nodes in the correlation graph via `sanho log --json`
     `entries[].source.application_commit` (§7.8).
   - **Usage** (Gaebokchi `EPIC-016`): global provider-usage aggregate with no
     primary records or workspace scope; excluded from the correlation graph (§7.8).
3. **Bounded selection-time reverse resolution & §6.8 cadence compliance (D56):**
   Because later records point at earlier ones (§7.7), Gul combines passive
   indexing from active-view reads and Watch invalidations with bounded
   on-demand reverse lookup when the user selects a record (or clicks a §7.2
   anchor badge, which counts as one selection under the same bounds):
   - **Non-Podway inactive participating tools:** within the selected record's
     Workspace or worktree scope, Gul issues **at most 1 read per tool per
     selection** — using server-side `context_ref` filters where supported
     (Dolgorae `?context_ref=`, Haeryong Documents and Jobs `?context_ref=`,
     Gaori `runs list --context-ref`), or reusing cached / §6.8-admitted
     first-page list reads where no ref filter exists (Mulgae `runs list`,
     Haepari `attribution=1` lists, Sorage Handoff/Memo lists).
   - **Podway (`route: "session.context"`):** within the selected worktree, Gul
     reuses cached or §6.8-admitted active `status` plus the first page of
     archived sessions (`archive list`), and issues **at most 4 uncached
     `podway context show` calls per selection** across the current active
     session and newest first-page archived sessions (obeying §6.8's 1-per-worktree
     and 4-overall Podway process concurrency limits; cached
     `(workspace.uuid, session)` entries incur 0 calls because session refs are
     immutable after `start`).
   - **Pagination boundary & cadence:** uncached archived Podway sessions beyond
     that 4-call selection budget — and records beyond the fetched first page of
     filterless list tools (Mulgae, Haepari, Sorage) — are not chased in the
     background; their reverse links join the graph when the user opens that
     area or paginates. Gul performs **0 timer-driven background domain data,
     list, or reverse-lookup calls on inactive areas** (excluding
     `settings.listTools` registration health checks, cached/initial handshakes,
     and UDS socket liveness dials) and **0 calls violating §6.8 consumer
     cadence floors** (including the 10 s `status` and 30 s `runs list` §6.8
     floors for Mulgae).
4. A missing or unresolvable ref is no link, never an error; a ref to another
   Dolgorae instance, an unknown worktree, or an uninstalled tool stays
   unresolved as a normal UI state.

## 2. Members

| Repository | Epic | Phase | Role | Registered by |
| --- | --- | --- | --- | --- |
| Gul | E30 Prepare cross-tool correlation (`E30-T1`..`E30-T4`): `E30-T1` requirements/ADR, correlation graph core, bounded reverse-lookup coordinator & commit-pinned release-mode `../.producer-packets/` builds; `E30-T2` 5-producer intake (Dolgorae, Podway `v0.2.20` `session.context`, Mulgae, Haeryong K10 projections & Documents/Jobs filter queries, Haepari core joins), Sanho commit joins & Gaori/Sorage fixtures; `E30-T3` unified cross-link & Library filter views; `E30-T4` isolated live `E30` qualification | Preparation | Consumer | Gul plan registration (amended for D40–D46, D53, D56) |
| Podway | XREFS Session Correlation Refs: XREFS-001 ADR-0046 through XREFS-006 qualification (`Completed` at `cba95690` ahead of `INIT-07` under Master's `2026-12-07` delegated envelope, released in `Podway v0.2.20` `d3237774` at Store generation 18 post-`DIRWS` `83a52a01`, adding refs at `start` and 36th I4 read row `route: "session.context"` / `podway context show --json`) | Tool (already Completed) | Producer | podway `6de01cc4` (`Completed` `cba95690` / `v0.2.20` `d3237774`) |
| Gaori | CTXRF Correlation context refs: CTXRF-001 `ADR-0026` (citing D56's pre-decided `R4-21` and `R1-27`/`R4-18` outcomes) and refs intake stored in `status.json` outside the `status_hash` inputs and in `.running.json` (`summary_sha256` invariant); CTXRF-002 `runs list --context-ref`, refs in reads, >187-byte scoped-id ref omission, and paired `skills/use-gaori` update, closing the Epic | Tool | Producer | gaori `1624abf` |
| Sorage | EPIC-028 Aquarium correlation references: TASK-189 ADR-0044 through TASK-193 qualification drills (schema 18, persistent `context_refs` on Handoffs and Memos via CLI `--context-ref`, MCP `context_refs`, and explicit UDS JSON/multipart request fields under `R1-28`/`SVC-009`, list + detail DTO `context_refs`, `R3-09` verbatim producer return with Gul `publicContextRefs` single handle filter, and `skills/use-sorage` guidance) | Tool | Producer | sorage `a053dfd` |
| Gul | E31 Integrate delivered refs: E31-T1 wire delivered Gaori `CTXRF` and Sorage `EPIC-028` (re-pinning Sorage contract digests under `SVC-007` if contract bytes changed) alongside live Dolgorae, Podway, Mulgae, Haeryong, Haepari and Sanho joins; E31-T2 assembled and INIT-07 acceptance | Integration and verification | Consumer, acceptance | Gul plan registration (amended for D40–D46, D53, D56) |

Already complete from earlier Initiatives / standalone Epics (plus `Podway XREFS`) and consumed live starting in `E30`:
- **Dolgorae `EPIC-036`** (`INIT-01`, Gate K1 `ConsumerOpenAPICommit` `2e5235a3b9d2d51cb463bee6bbe2ca145b219622` — built from exact commit `2e5235a3` in release mode reporting `version: "v0.2.0"`, never from earlier tag `v0.2.0` `3857702eb0` which predates `context_refs`): session `context_refs`, `?workspace=` and `?context_ref=` filters, body-first `Aquarium-Context` merge within 16, and `AQUARIUM_CONTEXT` export.
- **Podway `XREFS`** (member completed ahead of `E30` at `cba95690`, accepted under D56 as an exception to Initiative Rules 2 and 7, and shipped in **`Podway v0.2.20`** tag commit `d323777460080b2a31f52cf3cbf589067d5f7b78` after `DIRWS` `83a52a01` Store generation `18`, tag `contract_manifest_digest` `sha256:313a71b0c85195731a364ec61b7ebc2477d6a6568a439cc8391633e979d22804`): `start --context-ref`, ambient `AQUARIUM_CONTEXT`, and 36th I4 read row `route: "session.context"` (`podway context show [--session <UUID> [--archived]] --json` -> `podway.session-context-result/v1` inside `podway.output/v4`). `E30-T2` adopts the `v0.2.20` tag manifest digest pin and verifies Store `<= 16` `LEGACY_RUNTIME_STATE_UNSUPPORTED` refusal and unchanged code-only error mapping (Git-backed Gul Workspaces continue using `podway.workspace/v1`–`v3`; standalone non-Git `podway.workspace/v4` directories remain outside Gul Workspace scope).
- **Mulgae `EPIC-021` & `EPIC-022`** (`INIT-05`, Gate K5 `e29db950` / `f7032f49`, paired `skills/use-mulgae` delivered): review `context_refs` on `runs list` and detail reads (`<= 14` explicit refs; Haepari lock attribution adds project and run refs, truncating ambient overflow with one diagnostic under D37).
- **Haepari `EPIC-011`** (`INIT-05`, Gate K5 `Haepari v0.1.2` `ddea3fcc`): public `context_refs` on `jobs.list`, `inspect`, and `locks.list` (`attribution=1`), while `aq:haepari:lock-request:*` handle refs are stripped from all local and remote browser DTOs (`publicContextRefs`, §11) and used only inside Gul's Go core.
- **Haeryong `EPIC-014` & `EPIC-017`/`EPIC-018`** (`INIT-02` / standalone `E34`, Gate K10 `431e5bab`, `skills/use-haeryong` `v1.4.1`): `context_refs` stored on import intents, versions and jobs, returned on document, version and job reads, and filterable via `?context_ref=` on Documents and Jobs lists (`E30-T2`/`E30-T3` complete `haeryong_projection.go` document/version/capability projections and wire Documents/Jobs `context_ref` filtering into `E34-T5`'s Gul-native Library UI; Draft read DTOs expose no `context_refs`).
- **Sanho `EPIC-004`** (`INIT-04`, Gate K4 exact commit `d3dca29881ed547c9a4a81403863d613aa2582e2`, built in K4 release mode reporting `version: "v0.2.11"` rather than default `-dev` `v0.2.11-dev.d3dca29` which Gul rejects with HTTP 409 `incompatible`): `sanho log --json` `entries[].source.application_commit` commit join to `aq:git:commit:<sha>`.

## 3. Order and gates

1. **Gul `E30` (`E30-T1`..`E30-T4`).** Entry: `INIT-06` Completed and standalone
   Gul Epic `E34` (`E34-T5`) Completed (D53), so cross-link views build directly
   on Gul's unified single-app shell and design system. `E30-T1` builds isolated
   clean-archive release-mode packets under `../.producer-packets/` from exact
   commits — Dolgorae commit `2e5235a3` (clean-archive release build target
   verifying handshake/capabilities `version: "v0.2.0"`, `api_version: "v2"`,
   and `context_refs` support), Podway tag commit `d3237774`
   (`CARGO_INCREMENTAL=0 PODWAY_SOURCE_COMMIT=d323777460080b2a31f52cf3cbf589067d5f7b78 cargo build --release --locked -p podway-cli --bin podway`
   with the pinned Rust toolchain, verifying `version: "v0.2.20"` and manifest
   digest `sha256:313a71b0...`), and Sanho commit `d3dca298` (pinned Go `1.27.4`
   `GOWORK=off GOFLAGS= GOTOOLCHAIN=local go build -trimpath -ldflags "-X main.version=v0.2.11" ./cmd/sanho`,
   verifying `sanho version --contract --json` reports
   `version: "v0.2.11"` and `observation_reads_hardened: true`, non-`-dev`) —
   and records the newly produced packet
   binary SHA-256 digests in `roadmap.md` K7 and Section 9 below (alongside
   existing K5/K10 packets), integrates the five delivered ref producers + Sanho
   commit joins, and validates reusable non-normative contract fixtures for
   `Gaori CTXRF` and `Sorage EPIC-028`.
2. **Remaining Phase 2 producer Epics**, which may overlap if Master chooses:
   `Gaori CTXRF` (after Completed `LIVEM` and `OBSRV`, `INIT-03`) and `Sorage
   EPIC-028` (after Completed `TASK-176` and `EPIC-026`, `INIT-06`; scheduled
   ahead of `EPIC-027`). `Podway XREFS` is already Completed in `Podway v0.2.20`.
3. **Gul `E31` (`E31-T1`..`E31-T2`).** Gate K7: `Gaori CTXRF` and `Sorage
   EPIC-028` Completed, joining already-Completed `Podway XREFS` (`v0.2.20`),
   `Dolgorae EPIC-036`, and `Mulgae EPIC-021`/`EPIC-022` (the D35 minimum chain)
   plus `Haeryong` Gate K10 and `Haepari v0.1.2`.

Decisions: D10–D13, D25, D35, D37, D46, D53, D56. External members: none
(workflow-level `$aquarium:*` cross-tool ref propagation is owned by
`irootkernel/aquarium`, not yet registered in Aquarium's roadmap or Initiatives,
and is neither a member nor a gate of `INIT-07`; D56).

## 4. Entry criteria

- `INIT-06` is Completed and standalone Gul Epic `E34` (`E34-T5`) is Completed (D53).
- Master authorizes `INIT-07`.

## 5. Acceptance (E31-T2)

### 5.1 Environment

- **Gul candidate:** packaged `Gul Candidate.app` / server candidate built from
  the `E31` commit with an isolated data directory, port, and temporary
  `HAEPARI_HOME` (D52; zero contact with `~/.haepari-release`, `~/.sorage`, or
  other protected host directories).
- **Prior `E30-T4` baseline split:** `E30-T4` has already verified **live**
  against isolated packets: Scenario 5 in full, live unreferenced Dolgorae
  `2e5235a3` and Podway `v0.2.20` sessions, Scenario 6's Dolgorae `?context_ref=`
  and Haeryong Documents/Jobs `?context_ref=` filters plus §6.8 cadence and
  bounded per-selection read counts, and the
  Dolgorae–Podway–Mulgae–Haeryong–Haepari–Sanho segments of Scenarios 1–3; and
  has verified on **reusable fixtures**: Scenario 4's unreferenced check run
  and >187-byte Gaori scoped-id run, Scenario 6's Gaori `runs list
  --context-ref` filter, and Scenario 3's Sorage Handoff/Memo/Channel refs.
  `E31-T2` re-verifies all seven scenarios end-to-end on live isolated binaries.
- **Pinned isolated producer binaries** (built from clean archives under
  `../.producer-packets/`, never sibling checkouts, pinned by the packet binary
  SHA-256 digests recorded in `E30-T1` and Gate K7):
  - Dolgorae: commit `2e5235a3b9d2d51cb463bee6bbe2ca145b219622` (not tag
    `v0.2.0`), clean-archive release-mode build reporting `version: "v0.2.0"`,
    `api_version: "v2"`, and `context_refs` support.
  - Podway: release tag commit `d323777460080b2a31f52cf3cbf589067d5f7b78`
    (`v0.2.20` `XREFS`), clean-archive release build (`CARGO_INCREMENTAL=0
    cargo build --release --locked -p podway-cli --bin podway`) reporting
    `version: "v0.2.20"` and `contract_manifest_digest` `sha256:313a71b0...`.
  - Gaori: `CTXRF` clean-archive release build on `v0.2.0` Stage 2 base.
  - Mulgae: `EPIC-022` `f7032f490c7ca34f9421efde1ad66be18ef5f466` (K5 packet).
  - Haepari: `v0.1.2` `ddea3fcc4b15371af27aa311af45973462beb067` (`EPIC-011` K5
    packet).
  - Sorage: `EPIC-028` clean-archive `make package` build (with `SVC-007`
    OpenAPI 3.1 & `/aquarium/v1/operations` digests re-pinned if changed).
  - Haeryong: Gate K10 `431e5bab2dcb943211206125bd043f21ddce2bcd`
    (`EPIC-017`/`EPIC-018` packet pinned by `E34`).
  - Sanho: commit `d3dca29881ed547c9a4a81403863d613aa2582e2`, clean-archive
    release build (pinned Go `1.27.4` `GOWORK=off GOFLAGS= GOTOOLCHAIN=local go build -trimpath -ldflags "-X main.version=v0.2.11" ./cmd/sanho`) reporting
    `version: "v0.2.11"` and `observation_reads_hardened: true` (non-`-dev`).
- **Fixture workspace:** one isolated Git repository with a linked worktree and
  application commit `<sha>` in which a Dolgorae session runs a Task through a
  Podway workflow (`podway start --context-ref ...`), a Gaori check (`gaori run
  --context-ref ...`), and a Mulgae review started with explicit `--context-ref`
  values including the Podway session/attempt and `aq:gaori:run:<id>` (acquiring
  a Haepari lock), invoking the isolated producer binaries directly with
  explicit `--context-ref` / request-body `context_refs` and ambient
  `AQUARIUM_CONTEXT` (D56). Providers are scripted; live model accounts need
  separate authorization.
- **Clients & viewports (post-`E34` unified shell conventions):**
  - Automated browser & native `Gul Candidate.app` (`WKWebView` / AX) harnesses
    run **headless-by-default** (`GUL_TEST_HEADED=1` opt-in only) across all
    four unified-shell viewports: **`1440x900`** and **`1280x900`** (local
    ingress, `desktop_authority` verified on `Candidate.app` + local Chrome)
    and **`834x1194`** and **`390x844`** (remote ingress, `desktop_authority:
    false`).
  - Honest `physical_handset: "unverified"` disclosure in the evidence manifest
    unless Master performs a live Tailscale handset check.

### 5.2 Scenarios

1. **Forward chain (cold reverse resolution from Sessions).** On a fresh client
   session before visiting Workflows, Checks, Reviews, or Resources, open the
   Dolgorae session. Expected (within the fetched first-page and per-selection
   lookup budget of §1.3): bounded selection-time reverse resolution populates
   clickable 1-hop links to its Task/commit anchors, the Podway workflow session
   (via cached `session.context`), the Gaori check run, the Mulgae review run,
   and the attributed Haepari job/lock activity, each opening the target record
   in its owning area.
2. **Backward chain.** Start from the Mulgae review (and from Resources).
   Expected: direct 1-hop links traverse back to the referenced Gaori run, the
   Podway workflow session, and the originating Dolgorae session across
   worktree, project, and daemon scopes (and clicking a shared §7.2 anchor badge
   navigates to sibling records within the same single-selection lookup budget).
3. **Joining tools (Sorage, Haeryong, Channels, Sanho).** Using the isolated
   `sorage` CLI (`--context-ref`, Sorage `TASK-191`), create both a Sorage
   Handoff and a Sorage Memo carrying the session's refs (and referencing an
   `aq:sorage:channel:<uuid>`; Gul itself attaches explicit `context_refs` only
   when creating Dolgorae sessions), import/publish a Haeryong document/version
   via a job carrying the session's refs (plus an associated Draft), and record
   a Sanho publication log entry whose `entries[].source.application_commit`
   matches `aq:git:commit:<sha>`. Expected: Handoff, Memo, and Haeryong
   document/version/job link bidirectionally with the session from both list and
   detail views; Draft surfaces correlation through its originating job or
   published version (with zero `context_refs` on Draft read DTOs); clicking
   `aq:sorage:channel:<uuid>` navigates target-only into the read-only Channels
   sub-view; Docs Sync joins on `aq:git:commit:<sha>`; Usage remains unaffected
   and unlinked.
4. **Missing ref & >187-byte Gaori scoped id.** Run a Gaori check without refs
   and a scoped Gaori run whose `scoped.<run-id>.<command-id>` exceeds §7.1's
   187-byte bound (`R1-27`/`R4-18`). Expected: the unreferenced run shows no
   link and no error; the >187-byte scoped run remains observable in Checks with
   its caller `context_refs` intact while emitting no self `aq:gaori:run` ref;
   the rest of the chain remains intact.
5. **Other instance / unresolved scope.** Use refs naming a second unregistered
   Dolgorae instance and an unregistered Git worktree. Expected: both render as
   normal unresolved ref badges without `<ErrorCard>` faults or repeated
   upstream retries.
6. **Filters & §6.8 cadence/call bounds.** Filter Dolgorae sessions by Workspace
   and `?context_ref=aq:podway:session:<uuid>`, Gaori runs by `runs list
   --context-ref`, and Haeryong Documents and Jobs lists by `?context_ref=`.
   Verify across record selections, §7.2 anchor clicks, tab switches, and
   reloads that: (a) inactive areas incur `0` timer-driven background domain
   data, list, or reverse-lookup calls (excluding `settings.listTools`
   registration health checks, cached/initial handshakes, and UDS socket
   liveness dials); (b)
   each selection incurs `<= 1` read per non-Podway inactive participating tool;
   (c) Podway incurs at most worktree active/first-page-archive list reuse plus
   `<= 4` uncached `context show` calls per selection (`0` once cached); and (d)
   `0` calls violate §6.8 consumer cadence floors or concurrency caps (including
   the 10 s `status` and 30 s `runs list` §6.8 floors for Mulgae).
7. **Bounds & identity invariance (§7.5, D10, D11, D25, D37).** Exercise >16
   explicit refs (including duplicate explicit refs on CLI/I1 creation), 14
   explicit refs plus ambient overflow into Mulgae and Dolgorae, and idempotent
   replays with altered refs. Expected: >16 explicit refs fail closed before any
   domain record effect (§7.5); Dolgorae exports its two own refs plus at most
   14 others; Mulgae accepts at most 14 explicit review refs and, when ambient
   refs fill 16 stored slots, its Haepari lock attribution preserves the project
   and run refs while truncating trailing overflow with one diagnostic (D37);
   and Gaori `summary_sha256` (`R4-21`), Haeryong version digests, and replay
   identity remain 100% invariant (D11).

### 5.3 Negative, security and privacy checks at the remote boundary

- Handle-bearing refs (including `aq:haepari:lock-request:<request-id>`) are
  withheld from **every** browser DTO and Watch frame — both Mac-local and
  remote — by Gul's single `publicContextRefs` projection filter (`R2-09`,
  Podway `R5-05`, Sorage `R3-09`, §11), and are used only inside Gul's Go core.
- No ref enters an idempotency key, `summary_sha256`, `status_hash` input,
  content digest, or model prompt / model-facing MCP snapshot (D11, `R1-15`,
  `R4-21`); raw filesystem paths are never refs (D12).
- Lineage appears only as the owning tool returns it.
- Producer I1 creation routes validate explicit request-field refs fail-closed
  before any domain record effect (cockpit audit-row logging prior to rejection
  in Haeryong is permitted): Dolgorae and Haeryong K10 enforce the 16-ref
  pre-dedup cap across body + `Aquarium-Context`, while Sorage `EPIC-028`
  persists explicit JSON/multipart request fields only and treats
  `Aquarium-Context` as audit-only (`SVC-009`, `R1-28`).

### 5.4 Absence, busy and incompatibility states

Remove or break each participating tool in turn (and exercise bidirectional D50
with Dolgorae disabled). Expected: the removed or incompatible tool's area
surfaces Gul's unified `<ErrorCard>` / `Settings` health state and `gul
diagnose --json` diagnostics without raw upstream `message`/`details` leakage
(D8), its target links degrade cleanly to unresolved badges, and all remaining
tools' cross-links continue resolving normally.

### 5.5 Evidence

Promoted bundle under `evidence/aquarium/E31-T2/` containing all pinned packet
binary and contract SHA-256 identities (including commit-built `Dolgorae`
`2e5235a3`, `Podway v0.2.20` `d3237774`, release-mode `Sanho` `d3dca298`, `Gaori
CTXRF`, and `Sorage EPIC-028` with any `SVC-007` re-pinned OpenAPI/manifest
digests), the Gul candidate commit, 4-viewport headless link captures, per-tool
call-count / §6.8 cadence / handle-omission audits, `gul diagnose --json`
samples, `0/0/0` runner process/mount/temp cleanup proof, pre/post immutable
protected-tree snapshot comparisons (`~/.haepari-release`, `~/.sorage`, and
sibling repositories untouched), and honest `physical_handset` disclosure.

## 6. Completion criteria

`INIT-07` completes when Gul `E30` (`E30-T1`..`E30-T4`), Podway `XREFS` (already
Completed in `v0.2.20`), Gaori `CTXRF`, Sorage `EPIC-028` and Gul `E31`
(`E31-T1`..`E31-T2`) are Completed and `E31-T2` has passed (D44).

## 7. Settled decisions, Phase 2 Handoff rules, and remaining operational tracking

- **Settled ahead of `E30` (closed):**
  - **Specification item 16 (`R5-11`, closed by D56):** Producer paired
    `skills/use-*` own tool-level capability-gated `--context-ref` /
    `context_refs` guidance inside their producer Epics (`use-podway` delivered
    in `XREFS-005` / `v0.2.20`; `use-mulgae` delivered in `Mulgae
    EPIC-021`/`022`; `use-haeryong` `v1.4.1` delivered in Gate K10; `use-gaori`
    in `CTXRF-002`; `use-sorage` in `TASK-193`). Workflow-level `$aquarium:*`
    cross-tool ref propagation belongs to `irootkernel/aquarium` (not yet
    registered in Aquarium's roadmap or Initiatives; Master registers it
    separately outside `INIT-07`).
  - **Specification item 17 (`R3-17` / `R1-15`) & Dolgorae/Haepari/Haeryong
    `R1-26` / `R1-28`:** Settled in `INIT-01` (`Dolgorae EPIC-036`), `INIT-05`
    (`Haepari v0.1.2` `EPIC-011`), and Gate K10 (`Haeryong EPIC-018`).
  - **Podway `XREFS` (`R5-05`, `R5-09`, `R5-10`):** Settled in `ADR-0046`
    (`cba95690`) and shipped in **`Podway v0.2.20`** (`d3237774`, Store
    generation `18` post-`DIRWS` `83a52a01`), accepted under D56 as a Rule 2/7
    pre-completion exception.
- **Locked by D56 for Phase 2 Handoffs (`Gaori CTXRF` & `Sorage EPIC-028`):**
  - **Gaori `ADR-0026`, `R4-21`, and `R1-27`/`R4-18`:** D56 pre-decides the
    `R4-21` storage outcome and the `R1-27`/`R4-18` rule that `ADR-0026`
    records; Gaori still writes `ADR-0026` in `CTXRF-001` and records Master's
    acceptance citing D56. Specifically, Gaori stores `context_refs` in
    `status.json` outside the `status_hash` inputs and in `.running.json`
    (`ListRuns` already reads `status.json`/`.running.json`, and `summary.json`
    / `summary_sha256` remain byte-for-byte invariant under D11, closing
    `R4-21`); any `scoped.<run-id>.<command-id>` native id exceeding §7.1's
    187-byte bound omits emitting a self `aq:gaori:run` ref while preserving
    native `runs list`/`runs show` observation and caller `context_refs`.
  - **Sorage `R1-28`, list DTOs, `R3-09`, `skills/use-sorage`, and conditional
    `SVC-007` re-pin:** On Sorage UDS/HTTP creation routes (`TASK-189`/`192`),
    explicit request fields (JSON `context_refs` or multipart form fields) are
    the sole persisted carrier while `Aquarium-Context` stays audit-only
    (`SVC-009`, `R1-28`); Handoff and Memo **list** and detail DTOs both return
    `context_refs` (with optional `?context_ref=` filter if Sorage elects to add
    it); for `R3-09` (`TASK-189`), Sorage returns its stored grammar-valid
    `context_refs` verbatim without maintaining a cross-tool handle prefix list,
    and Gul's `publicContextRefs` (§11) is the single boundary that filters
    handle-bearing refs (`aq:haepari:lock-request:*`) from all browser DTOs;
    `TASK-193` targets `skills/use-sorage`; and if `EPIC-028` modifies
    `openapi-v1.json` or `/aquarium/v1/operations` bytes, `Gul E31-T1` re-pins
    their SHA-256 digests under `SVC-007`. Both Handoffs also update `Gaori
    CTXRF-001` and `Sorage TASK-189` from their registration-era Gul Interface
    Set commit citation (`a53dd0f3`) to the current Rev 1.7.0 commit.
- **Remaining operational tracking:**
  - Because MCP daemons ignore ambient `AQUARIUM_CONTEXT` (§7.4, D13, and
    `skills/use-mulgae` rules), MCP-started checks and reviews in day-to-day
    Aquarium workflows will carry cross-tool refs only after Master registers
    and ships the separate `irootkernel/aquarium` workflow-skill update; this
    does not gate `INIT-07` (`E31-T2` invokes isolated producer binaries
    directly).
  - Official release tags for `Gaori CTXRF` (building on unreleased `Gaori
    v0.2.0` Stage 2 `main`) and `Sorage EPIC-028` remain owned by their
    repositories; Gate K7 pins isolated clean-archive builds under
    `../.producer-packets/` by commit and binary SHA-256.

## 8. Coordination

- **No Handoff needed (already delivered):** Dolgorae (commit `2e5235a3`),
  Podway (`XREFS` `v0.2.20` `d3237774`, Rule 2 exception under D56), Mulgae
  (`EPIC-021`/`EPIC-022` `f7032f49`), Haepari (`v0.1.2` `ddea3fcc`), Haeryong
  (Gate K10 `431e5bab`), and Sanho (`EPIC-004` commit `d3dca298`).
- **Phase 2 Handoffs after `E30-T4` completes (`Gaori CTXRF` & `Sorage
  EPIC-028`):** Send one Handoff each to `Gaori CTXRF` and `Sorage EPIC-028`
  carrying `INIT-07` Scenarios 1–7, the current Interface Set `Rev 1.7.0` (`D56`)
  commit citation (replacing `a53dd0f3`), `E30`'s reusable non-normative
  fixtures, the tool-specific D56 dispositions (§7 above), and the isolated
  clean-checkout `../.producer-packets/` delivery request for `E31-T1`.

## 9. Progress log

| Date | Entry |
| --- | --- |
| 2026-11-29 | Registered under D40–D46 |
| 2026-12-18 | Amended under D53: retains Order 7 of 8, enters after standalone Gul Epic `E34` (`E34-T5`) so `E30` cross-link views build on the unified design system and `E31-T2` uses the Gate K10 Haeryong build pinned by `E34` |
| 2026-12-21 | Revised pre-execution under D56 (Interface Set Rev 1.7.0): accepted `Podway v0.2.20` (`XREFS` `cba95690` / `v0.2.20` `d3237774`, Store generation 18 post-`DIRWS` `83a52a01`, 36th I4 read row `route: "session.context"`) into `E30` alongside commit-built release-mode packets for Dolgorae (`2e5235a3`, reporting `v0.2.0`) and Sanho (`d3dca298`, reporting `v0.2.11`) plus Mulgae `EPIC-022` (`f7032f49`), Haeryong Gate K10 (`431e5bab` document/version/capability `context_refs` projections & Documents/Jobs `?context_ref=` filter), and Haepari `v0.1.2` (`ddea3fcc` clickable public refs with browser-wide omission of `lock-request` handles); split `E30` into `E30-T1`..`E30-T4`; defined bounded selection-time reverse lookup (`<= 1` read per non-Podway inactive tool, `<= 4` uncached Podway `context show` calls over active + first-page archived sessions, anchor click = 1 selection, 0 inactive timer polls, 0 §6.8 violations) and Dolgorae-only Gul ref-attaching writes; updated `Registered by` commits to `6de01cc4`, `1624abf`, `a053dfd`; closed §12 item 16 (`R5-11`, noting unregistered `irootkernel/aquarium` workflow propagation separately); and locked Phase 2 Handoff rules for `Gaori CTXRF` (`ADR-0026` pre-decided `R4-21` and `R1-27`/`R4-18` outcomes) and `Sorage EPIC-028` (`R1-28` JSON/multipart fields, list+detail DTO `context_refs`, `R3-09` single Gul `publicContextRefs` handle filter, `skills/use-sorage`, conditional `SVC-007` re-pin) |
| 2026-12-21 | Activated `INIT-07` after Master authorization: confirmed entry criteria (`INIT-06` Completed, standalone `E34` Completed, `Podway v0.2.20` `d3237774` Completed, `Gaori LIVEM`/`OBSRV` Done on `3081a4d`, `Sorage EPIC-026` Completed on `ccba168`, `Gul` clean on `148b86b` with `Active Task: None` and `Next: E30-T1`); opened Sorage coordination Channel `init-07-co` (`534f5339-940a-4961-b3ad-fbc717bcda93`) for sequential execution `Gul E30` → `Gaori CTXRF` → `Sorage EPIC-028` → `Gul E31` |
| 2026-12-21 | `E30-T1` authored `REQ-COCKPIT-019`..`021`, `ADR-0062`, and `architecture.md` §15.3 9-area correlation matrix; implemented pure memory-only `internal/cockpit/correlation/` (`Graph` with `JoinRefs`/`ContextRefs` separation, `sync.Mutex` LRU, Dolgorae `root-session` ↔ `session` reciprocal lookup, Podway `workspace.uuid` reset auto-eviction, `R1-27` >187B Gaori run support; zero-timer `Coordinator` delegating §6.8 concurrency & Mulgae floors to `clirunner.Runner` and `host.mulgaeReads` with waiter-safe singleflight and epoch fencing); unified browser handle-ref blocking on `contracts.PublicContextRefs`/`PublicWireContextRefs` with AST + runtime canary `archtest` guards; and built clean-archive isolated release packets under `../.producer-packets/init07-bins/` (zero sibling repo mutations, 0 temp leftovers): Dolgorae `2e5235a3` (`dolgorae-2e5235a3/dolgorae`, SHA-256 `5a6e7c780923a2cb0e7f13132ce08f526f38b9cf9d6ba0d8b7f55c2e306880d0`, `version --json`: `v0.2.0`, isolated `/v2/health`: `0.2.0`/`v2`, `/v2/capabilities`: `v2`/`context_refs.supported=true`), Podway `v0.2.20` `d3237774` (`podway-v0.2.20/podway`, `PODWAY_SOURCE_COMMIT=d3237774...`, SHA-256 `3e4eed85e364b810c5eaefa50cf10fec0ed4919c7637ec2908309735a4451ad5`, `build_identity`: `sha256:caf5526b...`, `contract_manifest_digest`: `sha256:313a71b0...`, 36 `read_schemas` incl. `route: "session.context"`), and Sanho `v0.2.11` `d3dca298` (`sanho-v0.2.11/sanho`, pinned `go1.27.4`, SHA-256 `06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c`, `observation_reads_hardened: true`, non-`-dev`), confirming K5/K10 reuse for Haepari `v0.1.2` (`cfd557f6...`), Mulgae `EPIC-022` (`b753b681...`), and Haeryong K10 (`e4033111...`). |
| 2026-12-21 | `E30-T4` passed assembled live qualification (`TestCockpitE30LiveQualification`, `-race`, 324.97s, 0 skips) across all 6 isolated producer packets (Dolgorae `2e5235a3`, Podway `v0.2.20` `d3237774`, Sanho `v0.2.11` `d3dca298`, Mulgae `EPIC-022` `f7032f49`, Haepari `v0.1.2` `ddea3fcc`, Haeryong K10 `431e5bab`), the 2 reusable Phase 1 fixtures (`Gaori CTXRF` & `Sorage EPIC-028`), and real headless `HeadlessChrome/159.0.0.0` on Mac-local (`local_ingress: true`, 186 RPC responses) and simulated Tailnet remote ingress (`fixtureServe` `ServeInspector` + loopback `--host-resolver-rules` MAP exercising `router.Remote` / `local_ingress: false` / `desktop_authority: false`, 184 RPC responses; `physical_handset: unverified`), plus full serial `make test` (exit 0, 557 Bun tests, all Go `-race` packages, 5/5 E2E campaigns). Verified Scenarios 1–6 (cold reverse links `<= 1` read per non-Podway inactive tool, exact Podway 6-session oracle `4/2/0` + resync `0/1/1`, Go-core `JoinRefs` Haepari lock resolution with `0` handle leaks across live DOM + HTTP JSON responses (186 local + 184 remote RPC responses + Go HTTP sweep), complemented by `internal/archtest` `TestBrowserContextRefsHandleCanarySweep` covering `PublicContextRefs`, `PublicWireContextRefs`, `BrowserLinkSet`, `ProjectCLIRead` (Podway `session.context` & Gaori `runs list`), and `ProjectRemote` (Haeryong document & Sorage `handoff.get`), plus `internal/cockpit/fanin` `TestPathWithoutRemoteDTOAndLocalHaepariProjection` covering Haepari Watch/event frames (Podway Watch frames have no dedicated handle canary test yet), live Sanho `application_commit` with invariant `SANHO_HOME`, live unreferenced Dolgorae/Podway sessions plus explicitly disclosed Phase 1 `Gaori CTXRF` fixture unreferenced & 200-byte `R1-27` checks pending `E31-T1`/`E31-T2` live Gaori cutover, Scenario 5 normal unresolved badges `not_indexed`/`foreign_scope`/`tool_unavailable` with 0 `<ErrorCard>` and 0 retry loops, Scenario 6 live Dolgorae & Haeryong K10 Documents/Jobs `?context_ref=` filters + live observed interval concurrency across 2 registered worktrees Podway `1/1 <= 4/1` & Sanho `2/1 <= 2/1` with overall `4`/`2` cap queuing under `>4`/`>2` distinct roots covered by hermetic `internal/cockpit/clirunner` tests + Mulgae 10s/30s cadence floor queuing exercised live at `2` reads -> `1` spawn each + 62s idle window with `6` active Podway Watch reads and `0` inactive domain polls across all 7 inactive tools), D50 (`0` Dolgorae UDS requests while disabled), R2-25, D33 Dolgorae survival, 13 immutable protected trees + 8 sibling repos clean, and `0/0/0` cleanup across 11 tracked roots. Fixed `internal/cockpit/correlation/graph.go` and aligned `architecture.md` §15.3, `REQ-COCKPIT-019`, and `ADR-0062` on the two-direction roadmap-anchor rule (outgoing `LinksForRecord` strictly requires `rec.RepoRef != ""` / `ReasonForeignScope` when empty; reverse `LinksForRef` admits global records `rec.RepoRef == ""` carrying an explicit matching strict 64-hex `aq:git:repo:<sha256>` in `ContextRefs`). Bounded evidence promoted under [evidence/aquarium/E30-T4/manifest.json](../../evidence/aquarium/E30-T4/manifest.json); `E30` is ready for Whole-Epic Validation and Phase 2 Handoffs to `Gaori CTXRF` and `Sorage EPIC-028`. |
| 2026-12-21 | `E30` Whole-Epic Validation passed unanimously (`3/3 PASS`: continuous `ee-e30`, fresh non-authoring `to-e30-val1`, fresh non-authoring `to-e30-val2`, plus CO audit) across assembled commits `bc0b703..7cd172a` (`E30-T1` `fff9ed6`, `E30-T2` `9a4c90a`, `E30-T3` `14400bb`, `E30-T4` `7cd172a`) with zero code changes, reusing `7cd172a`'s exact-tree-SHA full serial `make test` (exit 0, 28m 34s) and 6-binary 0-skip live qualification ([evidence/aquarium/E30-T4/manifest.json](../../evidence/aquarium/E30-T4/manifest.json)). Non-blocking follow-ups recorded as `E30-FB-001`..`003` in [deferred feedback](../deferred-feedback.md). `E30` is now `Completed`; Phase 2 Handoffs to `Gaori CTXRF` and `Sorage EPIC-028` may proceed under Gate K7. |
| 2026-12-21 | Phase 2 Completed & Gate K7 Satisfied: dispatched Sorage Handoffs `e1be8b7a-cbf9-4919-8770-189a4c3d8f1c` (`gul` → `gaori`) and `c23a5110-9da4-4294-8348-8311e0d40cbe` (`gul` → `sorage`). **Gaori `CTXRF`** Completed at `1f81b5d91a3baaa92924f14236fc60f7ca05575f` (`37a74ed`, `3b2bd07`, `9e01850`, `1f81b5d`, full 4-stage `make test` PASS on `9e01850`, Handoff `e1be8b7a` `completed`; clean-archive release binary `../.producer-packets/init07-bins/gaori-ctxrf/gaori` SHA-256 `45a8ab7770d0b371ef14d4831b273ab0d67d836cd4cdc606fba999f7a5099d63`, `capabilities: ["context_refs"]`). **Sorage `EPIC-028`** Completed at `e7be1108e4bf4db96a87cc35f1584646a2562099` (`7f1bf6cb`..`565fbb36`, `e7be1108`, full `make test` 3,462/3,462 PASS + 3/3 unanimous validation + authentic pre-M14 upgrade/restore/rollback drills, Handoff `c23a5110` `completed`; signed clean-archive `make package` binary `../.producer-packets/init07-bins/sorage-epic028/sorage` SHA-256 `285f951cc7518d8f1f98a668c5658d78b8e061ec739c0353ea8cc6ef7e1b87d4`, `codesign --verify --strict` OK; `openapi-v1.json` **CHANGED** to `sha256:5db6253e93072bdc52ac40e9aabd0b8311b8a02a40d36a52bb792a1670ef940c` requiring `SVC-007` re-pin in `E31-T1`, `GET /aquarium/v1/operations` **UNCHANGED** `sha256:81cd77c5fb7f7ee951e402bdc811617f009991447720c54148b55df979e84922`, `describe.capabilities` added `"context_refs"`). Gate K7 is now satisfied; `Gul E31` (`E31-T1`..`E31-T2`) is unblocked. |
| 2026-12-21 | `E31-T1` (`aa3ab96`) integrated live `Gaori CTXRF` (`1f81b5d9`, `runs list --context-ref`, Checks `ContextRef` filter UI with pre-CTXRF fail-closed handling, `R4-21` `summary_sha256`/10-input `status_hash` invariance, `R1-27`/`R4-18` `>187B` scoped-id omission) and live `Sorage EPIC-028` (`e7be1108`, `SVC-007` OpenAPI re-pin `sha256:5db6253e...` with unchanged operations manifest `sha256:81cd77c5...`, `R1-28`/`SVC-009` explicit JSON/multipart request fields + audit-only `Aquarium-Context`, `R3-09` verbatim return filtered solely by Gul `PublicContextRefs`, target-only `aq:sorage:channel:<uuid>`), passing live 0-skip integration suites (`TestCockpitE31GaoriCTXRF`, `TestCockpitE31SorageEPIC028`, `TestCockpitE31CrossToolLiveLinks`, and pre-`EPIC-028`/pre-service-profile fail-closed checks). |
| 2026-12-21 | `E31-T2` completed the assembled 8-producer headless-by-default `INIT-07` acceptance harness (`TestCockpitE31LiveAcceptance` + `frontend/browser/verify-e31-live.py`, opt-in via `GUL_E31_LIVE_ACCEPTANCE=1` stripped across all 5 Makefile/validator sites) against all 8 pinned clean-archive binaries (Dolgorae `2e5235a3`, Podway `v0.2.20` `d3237774`, Gaori `CTXRF` `1f81b5d9`, Sorage `EPIC-028` `e7be1108`, Sanho `v0.2.11` `d3dca298`, Mulgae `EPIC-022` `f7032f49`, Haepari `v0.1.2` `ddea3fcc`, Haeryong K10 `431e5bab`; zero Phase 1 fixtures), packaged `Gul Candidate.app` (`gul serve` + desktop `Attach` + real `gul diagnose --json` samples), and headless Chrome across all 4 viewports (`1440x900`, `1280x900` local; `834x1194`, `390x844` simulated Tailnet remote; `0px` overflow; `physical_handset: "unverified"`). Verified Scenarios 1–7, §5.3 I1 creation & handle omission (DOM + HTTP JSON + Watch/SSE streaming chunks + `ProjectPodwayWatch` canary closing `E30-FB-001`), §5.4 all-8-tool removal/incompatibility & bidirectional D50 + D33 survival, hardened telemetry & `36s` browser-open / `62s` Go idle windows (`E30-FB-002`), live 5-worktree Podway `4/1` & Sanho `2/1` concurrency caps (`E30-FB-003`), `0/0/0` cleanup, and untouched protected host trees (`evidence/aquarium/E31-T2/manifest.json`); `E31` is ready for Whole-Epic Validation and Master closeout. |
| 2026-12-22 | `E31` Whole-Epic Validation passed (`ee-e31` `PASS` 6/6 criteria, `0` findings) over assembled commits `7ea41ae2..e0de99ba` (`E31-T1` `aa3ab96f`, `E31-T2` `e0de99ba`) with zero code changes, reusing exact-production-code-tree full serial `make test` (`exit 0`, `15m 36s`) and the freshly promoted 8-producer live acceptance bundle ([evidence/aquarium/E31-T2/manifest.json](../../evidence/aquarium/E31-T2/manifest.json) `sha256:2cabc779...`, `Gul Candidate.app` `sha256:da7dc761...`, `8/8` subtests PASS, `0` skips, `0/0/0` cleanup, `13` protected host trees + `8` sibling repos `0` violations with Option 1 external concurrent notes for `gaori`/`podway`, honest `physical_handset: "unverified"`). `Gul E31` is now `Completed` (`Active Task: None`, `Next: E32-T1`); `INIT-07` §10 archival and plan-file retirement remain with Initiative CO after Master's final acceptance. |
