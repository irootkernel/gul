# Prepared Gul v2 documentation

Status: INACTIVE PREPARATION. These documents do not become authorities until final E16 audit, Master acceptance and lifecycle closeout permit their promotion.
Base: fcf6e5fd6f061ee1222a2280ca8e27e22a4ac894 (E16-T16 remediation plus Profile 2 audit fixes).
Owner: Prepared by E16-T13 and refreshed through E16-T14..T16 and Profile 2 audit fixes.

## Authority and sources

The current authorities remain, in precedence order:
1. docs/required-specs.md.
2. docs/architecture-decision-records.md.
3. docs/architecture.md.
4. docs/roadmap.md.
5. docs/implementation-memo.md.

The adopted amendments are in docs/todo/GUL-REBUILD.md, especially Sections 0.2, 4, 5.1..5.4 and 8, through the Required Specifications bridge and ADR-0055..0057. The 2026-11-11 development directive and the 2026-11-17 usable-product and creation-policy amendments in docs/required-specs.md override conflicting performance, soak, Tailnet and device-checkpoint wording.
Current AGENTS.md, docs/task-identities.json, docs/deferred-feedback.md, the shared dossier, lifecycle checks and tracked Podway configuration and Procedures remain in force.
Current TESTING.md and docs/operations.md retain their command guidance and historical evidence. This directory does not replace them.

The prepared set carries all 49 original invariant dispositions, all 57 ADR dispositions and all 53 canonical feedback IDs. Compression does not lower requirements or convert targets into Current State.
This refresh reflects completed E16-T1..T16 member work (including T16 remediation fcf6e5f and Profile 2 audit fixes) without fabricating pending final H3/H4 verification, real-account results or Epic closeout.

## Promotion map

| Prepared file | Future active destination |
| --- | --- |
| PRODUCT.md | PRODUCT.md |
| INVARIANTS.md | INVARIANTS.md |
| ARCHITECTURE.md | ARCHITECTURE.md |
| DECISIONS.md | DECISIONS.md |
| ROADMAP.md | ROADMAP.md |
| OPERATIONS.md | docs/OPERATIONS.md |
| TESTING.md | TESTING.md |
| AGENTS.next.md | AGENTS.md |

AGENTS.next.md is deliberately not named AGENTS.md. It changes no instruction scope.
All references to prepared documents in this directory name siblings. Source references are repository-relative paths. Adjust prepared references to their final destinations only during the authorized promotion.

## Retention and future transition

1. Complete final successor whole-Epic validation (H3/H4 and bounded real-account verification on the combined source), obtain Master acceptance and record E16 closeout using the current lifecycle authorities. Member completion and draft refresh alone satisfy none of those gates.
2. Reconcile the final candidate, remaining requirements, feedback, permanent identities, original negative outcomes and evidence applicability before promotion. Update these drafts from that accepted record; do not freeze pending states as future completion.
3. Preserve complete historical copies under docs/archive/e16-closeout/: required-specs.md, architecture-decision-records.md, architecture.md, roadmap.md, implementation-memo.md, task-identities.json and deferred-feedback.md. Preserve the shared dossier and other retained TODO records under docs/archive/e16-closeout/todo/ with their relative paths. Preserve the replaced operations and testing documents as operations.md and TESTING.md, and the old agent guidance as AGENTS.previous.md.
4. Retain all permanent Task/Epic identities, dispositions and source-linked evidence in that archive. A compact ROADMAP.md summary never substitutes for the complete registry or historical ledger. Preserve Phase 2 evidence and the final Phase 4 package for Phase 5 consumers; retain exact revisions, checksums, contract/runtime/harness identities, conditions and observations.
5. Promote the eight prepared documents only after their content and references agree with the accepted closeout. Carry the feedback table and its re-entry conditions into active ROADMAP.md before retiring docs/deferred-feedback.md as an owner.
6. Remove former active owners only after their content, evidence and unresolved responsibilities have valid retained destinations. Archive copies are non-authoritative historical records. Retiring an active owner deletes its old authority role after preserving the complete history and permanent identities; it does not destroy that retained evidence. Preserve original failures and superseded selections unchanged.
7. Retire lifecycle validators and tracked Podway setup only after they have finished governing closeout. Retire browser verify scripts only after replacement e2e coverage preserves their assertions. Keep generation, drift, security and functional checks. Mulgae and Gaori remain optional tools.
8. Creating legacy/sot-2026-10, committing, publishing, installation and production cutover require their own authority. Promotion grants none of those effects.

The approximate 1.3k-line active-set budget excludes historical archives and this temporary parallel set. Required semantics and evidence retention take priority over that budget.
