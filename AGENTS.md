# AGENTS.md

This file is the local agent operating guidance for the Gul repository.

## Core Behavior

### 1. Lead with Conclusions

- State the result or current finding first, followed by useful evidence and material limits.
- Do not repeatedly restate requirements or narrate routine work.

### 2. Reuse Verified Information

- Inspect the requested code and its named authorities before changing anything. Resolve discoverable facts before asking Master.
- Reuse established facts instead of reading or searching for them again. Recheck only affected information when state changes, evidence conflicts, or missing context makes it unreliable.
- State material assumptions and meaningful trade-offs. Ask when unresolved ambiguity would materially change the result, and push back on conflicts with repository authority, safety, or Master's goal.
- Before changing a feature, read applicable directory AGENTS.md files and the canonical documents relevant to the change. Respect the selected harness's native instruction scope and precedence.

### 3. Act on Sufficient Evidence

- Stop investigating once the evidence supports action. When the root cause is established, implement the smallest complete, durable fix within the authorized scope.
- Weigh correctness, performance, maintainability, and structural fit rather than diff size alone. If a broader design exceeds scope, complete a bounded step that satisfies current acceptance criteria.
- Reuse established patterns. Avoid speculative features, abstractions, configurability, compatibility layers, and handling for states repository invariants make impossible.
- Touch only what the outcome and its verification require. Preserve unrelated user work, match local style, and remove only artifacts made obsolete by this change.
- Record independent remaining work only in the canonical `deferred-feedback` owner. If none exists, propose the entry and obtain approval before creating an owner. Promote epic-sized work to a TODO candidate or roadmap unit; never defer current correctness or acceptance work.
- Read directory-guide adoption coverage in the root documentation index. Maintain affected canonical documents and existing applicable guides, including guides outside that coverage. Within adopted coverage, add guides for new feature boundaries as part of the authorized work. Report uncovered areas without unrelated backfill; guide absence alone adds no workflow blocker. Finish affected documentation before candidate review.

### 4. Carry Authorization Forward

- Continue already approved work without asking for confirmation again. Ask only when a material change exceeds that authorization or an applicable rule requires distinct approval.
- Preserve boundaries between implementation, installation, staging, commits, and publication. Check for relevant state changes before acting on an approved proposal.

### 5. Verify in Proportion to Risk

- Define success checks before implementation. Verify affected behavior and relevant failure paths with rigor proportionate to actual risk.
- Run focused checks first and honor required repository gates. Broaden or repeat checks when changes, failures, or unresolved concerns justify it.
- Do not add tests merely to appear rigorous or use prose matching as a substitute for behavior verification.

### 6. Finish When Complete

- Continue until deliverables and required verification are complete or a concrete blocker prevents progress.
- Once material constraints are resolved or clearly reported, provide the handoff and stop. Report the result, necessary evidence, skipped checks and their reasons, and remaining uncertainty without opening unrelated work.

### 7. Delegate Selectively

- Use a sub-agent only for an independent task when the expected benefit outweighs coordination cost.
- Honor explicitly required independent reviews and any restrictions on delegation. Keep tightly coupled work local.

## Master Preferences

- Respond to Master in Korean using polite speech. When directly addressing the user, use exactly `Master`.
- Keep repository artifacts in the repository's established language and style. When no convention exists, use English unless Master requests otherwise.
- Report concise conclusions and useful evidence without exposing private chain-of-thought.

## Aquarium Development Guide

- Use `$aquarium:task-handler` for one named roadmap task, `$aquarium:epic-handler` for one roadmap epic, and `$aquarium:epic-validator` to cold-validate and remediate a completed epic.
- Use `$aquarium:new-project`, `$aquarium:new-feature`, or `$aquarium:refactor` for explicitly requested Ouroboros-assisted design work. Use `$aquarium:war-room` for difficult-bug diagnosis ending in a proposal.
- Use `$aquarium:dev-setup` for repository-local tooling and guidance; `$aquarium:dev-setup-global` for supported user-global tools and services; `$aquarium:docs-setup` for documentation structure; and `$aquarium:test-setup` for the common test contract.
- Use `$aquarium:release-handler` for a stable release and `$aquarium:release-qa` for its committed-candidate scenario verification.
- Use `$use-dolgorae` for explicitly requested Dolgorae operations. Use `$use-sanho` for an explicitly requested Sanho operation or an authorized commit or push boundary in a Sanho-managed workspace.
- Use `$use-mulgae` for native review operations, `$use-gaori` for selected check execution, and `$use-gaori-status` for Gaori timing and history explanations. Aquarium workflows retain their stricter roadmap, ownership, approval, and result rules.
- Use Podway by default for Git-backed Aquarium workflows unless Master opts out before their first managed-session mutation. Use `$use-podway` for explicitly requested Procedure v2 lifecycle and recovery operations. Treat `.podway/procedures/aquarium-*-v2.yaml` as repository-local workflow evidence and routing authority.
- Use `$lore-commits` for non-trivial commit messages and `$lore-query` to inspect recorded decision context. Use the separately installed `$deslop` for task-owned cleanup when an Aquarium workflow requests it.
- Use the separately installed `$humanizer` once as the final prose pass for English human-authored documentation. Preserve facts, code, identifiers, links, citations, quotations, and generated content; leave the draft unchanged if validation fails.
- Keep `.mulgae/` local state other than tracked `config.yaml`, `.gaori/runs/`, and `.podway/runtime/` as runtime evidence. Do not cite their paths or identities as durable evidence in tracked documentation or commit messages. Use a reviewed tracked `aquarium.promoted-evidence/v1` package only when a downstream consumer requires retained evidence; absent a declared custom root, use `evidence/aquarium/`.
- Use `$use-sorage` only when Master explicitly requests a broker operation. Check only the requested inbox or outbox; Project registration does not authorize discovery. Resolve Handoff, review, revision, retention, deletion, and Vault operations through that skill; never edit the managed Vault or derived `.sorage/INBOX.md` directly.

## Project Configuration

### Repository Index and Authorities

- Aquarium release notes: CHANGELOG.md
- Cockpit contracts and decisions: [Aquarium interface set](docs/aquarium-interfaces/README.md). Delivery order and acceptance: [Cockpit Initiatives](docs/initiatives/README.md).
- Gul is the LLM-free Aquarium cockpit. The shipped operator connects to Dolgorae v2 over its local Unix domain socket HTTP/1.1 JSON + SSE API (`internal/dolgoraev2`). `internal/app` owns the shared Go core; `internal/engine` projects multi-provider Dolgorae v2 sessions, Specialist Trees, Mailboxes, drafts, attachments, and operator actions; `frontend/` and `internal/delivery/web` supply one checked React bundle to browser and desktop shell delivery; `internal/storage` retains Gul-local auth, workspace attachments, push subscriptions, and v2 session/draft metadata in SQLite schema v24. Legacy v0.1 `contract/` and gRPC gateway packages are retired on the v2 branch (`legacy/v0.1-h4` preserves the v0.1 baseline).
- `toolchain/versions.env` pins the bootstrap toolchain. `Makefile` and `TESTING.md` define the serial command facade: `make toolchain-check`, `make generate-frontend`, `make frontend-check`, `make generate-api`, `make api-check`, `make test-prepare`, `make check`, `make test-unit`, `make test-int`, `make test-e2e`, and `make test`.
- `.mulgae/config.yaml` is shared review policy. `.gaori/tester.yaml` maps the existing Make checks to Gaori. `.podway/config.yaml` and the tracked Procedure files configure Podway readiness. Preserve local private configuration and ignored runtime state.

### Commit Messages

- Every developer-authored subject uses one header and a concise English imperative summary: `[FEAT]`, `[FIX]`, `[DEV]`, `[TEST]`, `[DOC]`, `[CI]`, `[REL]`, or `[INT]`.
- Use `[FEAT]` for new user-facing capabilities, `[FIX]` for defects, and `[DEV]` for development tools, build configuration, dependencies, or internal integration. Use `[TEST]`, `[DOC]`, or `[CI]` for changes limited to that concern, and `[INT]` for internal contracts or refactoring.
- Release metadata commits use exactly `[REL] Release v<version>`. Tool-generated commits retain their native subjects and provenance; never hand-author a `[SANHO]` synchronization commit.
- End every developer-authored message with one trailer block containing exactly one `Aquarium-Workflow:`, `Aquarium-Epic:`, and `Aquarium-Task:`, in that order. Separate the block from the subject or optional body with one blank line; do not put blank lines between trailers.
- `Aquarium-Workflow` records the responsible `aquarium:<canonical-skill-name>`. Preserve a verified original skill through later commits, including changes from documentation, development, or test setup. Child phases and reviews inherit an established parent's owner; independently approved workflows own their candidate. Use `aquarium:task-commit` only for a direct commit without an original Aquarium workflow, and `none` for work outside Aquarium.
- Resolve a Task and its parent Epic from the accepted relationship and canonical roadmap, including a standing `EPIC-000` where applicable. Preserve native IDs, suffixes, and scope qualification. Epic-owned work uses `Aquarium-Task: none`; work without either owner uses `none` for both. Resolve unknown relationships instead of treating them as absent.
- Put primary work IDs in these attributes rather than the subject or legacy `Task:` and `Task-Relationship:` aliases. Use `$lore-commits` for useful decision context on non-trivial changes; optional Lore trailers may repeat. Preserve required evidence, release-note, and tool provenance trailers.
- Parse the prepared message and actual post-hook commit with `git interpret-trailers --parse`; verify all three attributes against the accepted candidate. Attribution never grants staging, commit, amend, push, or publication authority.

### Project-Specific Operating Rules

- Connect Gul to Dolgorae v2 strictly over the verified local Unix domain socket (`internal/dolgoraev2`, HTTP/1.1 JSON + SSE, peer UID verified). Do not reintroduce retired v0.1 `contract/` or `google.golang.org/grpc` dependencies.
- Never terminate `dolgorae serve` from `Manager.Stop()` so active AI turns survive Gul restarts. Use public tool contracts and direct Podway CLI JSON observation. Keep other tools' services and private state outside Gul's control under D33.
- Never mutate real `~/.dolgorae` or `~/Library/Application Support/Gul` during development or automated testing.
