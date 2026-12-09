# Reviews observation fixture

Status: a **non-normative EPIC-021 draft**, built from the Mulgae TASK-110..116
inputs. Mulgae's delivered EPIC-021 and EPIC-022 contracts replace it in
E27-T2. Until then this package is the reference Gul consumer tests use for
the Mulgae observation contract described in
[architecture §15.2.4](../../../docs/architecture.md#1524-reviews-mulgae-observation-contract).

`cmd/mulgae-fixture` is a standalone fake `mulgae` executable. It reads its
state from `<binary>.json` beside the executable and appends one JSON call
record per invocation to `<binary>.calls`: the argv, the working directory and
the sorted environment variable names (never their values). It:

- answers `version --json` with the configured handshake;
- requires `--output aquarium-json` and a `--project-root` that is a key of
  `Config.Projects`, in the `EvalSymlinks` form Gul sends, and answers
  anything else with a `mulgae.error/v1` `usage` document and exit 2;
- answers a read by its canonical argv, `clirunner.MulgaeKeyArgs` of the same
  request (the argv without `--output` and `--project-root`), and an unknown
  argv with `run_not_found`;
- never writes into the project.

## Use

In tests, `reviews.Build(t, dir)` compiles the executable into `dir` and
`reviews.Write(t, binary, config)` installs a state. `reviews.Registration(binary,
env)` returns a saveable row: schema range 1..2, `--project-root`, the default
`version --json` handshake and a declared `PATH` merged with `env`.

Outside `go test`, for example for an isolated Gul Candidate:

```sh
go build -o /path/to/bin/mulgae ./test/acceptance/reviews/cmd/mulgae-fixture
```

Then call `reviews.WriteConfig(binary, reviews.Config{Handshake:
reviews.Handshake(), Projects: map[string]reviews.Project{root:
reviews.Scenario(root)}})` from a small Go program, with `root` the physical
Workspace root. `WriteConfig` replaces the file atomically, so a scenario
transition such as a run completing is one rewrite; synchronize on the call
records when the order matters.

| Helper | Use |
| --- | --- |
| `Handshake()`, `HandshakeJSON` | The draft handshake from [`testdata/handshake.json`](testdata/handshake.json). |
| `Scenario(root)` | The scenario set for one project. `project_ref` is the D12 `aq:git:repo` ref from `anchors.Discover` when `root` is a Git repository, and null otherwise. |
| `StatusA(state)` | Run (a) `running`, or `completed` with `ReceiptA` as its revision. |
| `Negative(kind)` | A `runs list` reply Gul must reject: `path-cursor`, `private-cursor`, `number-cursor`, `encoded-text-cursor` (the encoded form with a non-JSON payload), `missing-omitted`, `command-result`, `empty-usage`. |
| `Key(id, params)` | The canonical argv a response is keyed by. |
| `Envelope`, `ErrorDoc`, `ErrorResponse`, `CommandResultV27` | Success, error and native v27 document builders. |
| `LockWaitingHolder()` | `mulgae:<s_…>:<r_…>` for row (c); it parses with `domain.MulgaeHolder`. |
| `Calls(t, binary)`, `Reads(t, binary)` | Recorded invocations, with and without the handshake. |
| `Canaries`, `LocalOnlyCanary` | Values that must never reach a browser; the second may reach only local and desktop. |

The scenarios ([`fixture.go`](fixture.go)) hold a canary in every sensitive
field:

1. A runs page with `omitted_count: 2` and three rows: (a) a running ordinary
   review; (b) a committed live composite with `head_oid`, `scope`,
   `composite_attempts`, parent fields and 18 `context_refs` ending in two
   private refs; (c) a lock-waiting diagnostic row matching
   `LockWaitingHolder()`. A second page sits behind an encoded
   `<base64url>.<hex>` cursor.
2. Run (a) status with a path-free reason message (local only), a message
   with a path (dropped everywhere), private locators, a native
   `publication_receipt` that must not appear, and a private-ref `provider`.
3. `inspect` and `findings` for run (b), and for run (a) once it completes,
   with `.mulgae/` and `mulgae://` locators, a requirement `content_path`, an
   `<img>` title, locator titles that must be dropped and a second findings
   page.
4. `read-finding` and `read-report` content with paths, locators, a
   private ref and a two-token bearer credential in prose, plus an offset
   continuation pair.
5. `run_not_found`, `security_rejected` and a persistent
   `artifact_unavailable` on `status`, and receipt and binding mismatches on
   `inspect`.

## Phase 2 coordinates

These are the E26-T2 coordinates handed to Mulgae Phase 2 at the start of
EPIC-021 (INIT-05 §8).

- **Fixture and harness.** This package, and the fail-closed harness for the
  isolated `027e31a` build: `reviews.IsolatedEnvironment` in
  [`real.go`](real.go), run as described in
  [TESTING.md](../../../TESTING.md#e26-t2-mulgae-observation-contract).
- **Consumer requirements.** Gul admits Mulgae only when the build:
  - answers `version --json` with `read_schemas[]` for exactly `runs list`,
    `status`, `inspect`, `findings`, `read-finding` and `read-report`, each
    with `class: "read"`, `target: "project"`, one exact schema, `remote: true`
    on the four summaries and `remote: false` on the two content reads;
  - declares `local_effects` only from `cache` and `lock`;
  - declares a non-empty static `errors[]` classified by code (codes may share
    an exit code);
  - runs with a declared `PATH` and no carrier;
  - accepts the flags Gul sends, in a fixed order and with explicit defaults
    (`runs list --limit 20`, `inspect --severity low --limit 100`,
    `findings --limit 100` with a required `--severity`), always with
    `--expected-publication-receipt` on `inspect`, `findings`,
    `read-finding` and `read-report`, then `--output aquarium-json
    --project-root <physical root>`;
  - returns the required members of each document and an opaque
    `source.revision`, which for a terminal published run is the publication
    receipt;
  - returns cursors as bounded tokens with no path and no private ref; a
    `<base64url>.<hex>` cursor must carry a strict base64url JSON payload
    whose text and strings pass the same check, or Gul rejects it.
- **Cadence.** Interface Set
  [§6.8](../../../docs/aquarium-interfaces/README.md#68-consumer-cadence):
  `status` no more than once per 10 s and `runs list` once per 30 s per
  project; receipt-addressed reads once per receipt.
- **Review items** ([GUL-COCKPIT §10](../../../docs/todo/GUL-COCKPIT.md#10-review-items-for-first-tasks)):
  field sensitivity allowlists (R1-32), private-ref exclusion (R4-03),
  `source.revision` as an equality-compared marker (R4-16), strict
  `mulgae-command-result.*` versus `--output aquarium-json` separation
  (R4-23), the RA-1 tests, `composite_attempts` (RA-3), the TASK-112
  lock-waiting row with a stable `mulgae:<session-id>:<run-id>` holder for
  Scenario 6, `head_oid` as HEAD at admission (R1-39) and the 16-ref bound
  (D37).
- **R4-02 and RA-2.** Gul's proposal is the R4-02/RA-2 row of
  [GUL-COCKPIT §10](../../../docs/todo/GUL-COCKPIT.md#10-review-items-for-first-tasks),
  with background in
  [§4.5](../../../docs/todo/GUL-COCKPIT.md#45-e26-and-e27-reviews-mulgae). The
  Initiative coordinator owns its disposition (INIT-05 §9, 2026-12-10).
- **Requests.** Gul asks Mulgae for the delivered EPIC-021 and EPIC-022
  version (commit, tag and binary digest to pin). Under D46, EPIC-022 enters
  only after Haepari EPIC-011 and Mulgae EPIC-021 are Completed, and the
  Haepari `v0.1.2` release boundary precedes EPIC-022 (see
  [INIT-05 §3](../../../docs/initiatives/INIT-05-resources-and-reviews.md#3-order-and-gates)).

### E27-T2 cutover

1. Replace `testdata/handshake.json`, the schema names, the documents,
   `errors[]` and `mulgaeReadSet` in `internal/cockpit/contracts/mulgae.go`
   with the delivered bytes.
2. Settle the content DTO names (TASK-113), the required members, the listing
   `source.revision` inputs (R4-16), `context` and its filters, and lock
   attribution in the contract, the projection and this fixture.
3. Re-check the delivered `runs list` cursor; if it carries a handle or fails
   the payload check, switch to Gul page tokens with a valid binding.
4. Update `REQ-MULGAE-*` in `docs/required-specs.md`, architecture §15.2.4 and
   `TESTING.md`.
5. Pin the delivered build beside `Mulgae027e31a`, and retire that pin or keep
   it as a historical incompatible check.

### Limitations

The isolated `027e31a` build rejects `--output aquarium-json` (exit 2, empty
stdout) and has no `runs list`, so its real bytes cover only the fail-closed
handshake and the rejected v27 documents. Everything else is
fixture-only until E27-T4 re-runs the canary, cadence, single-flight and state
tests against the delivered build.
