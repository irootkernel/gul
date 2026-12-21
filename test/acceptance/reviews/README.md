# Reviews observation fixture

Status: cut over in E27-T2 to the delivered Mulgae `EPIC-021` / `EPIC-022`
observation contract (`v0.1.29-0.20261216012435-f7032f490c7c`, 7
`read_schemas`, 14 static `errors[]`). This package is the reference Gul
consumer fixture for the Mulgae observation contract described in
[architecture §15.2.4](../../../docs/architecture.md#1524-reviews-mulgae-observation-contract).

`cmd/mulgae-fixture` is a standalone fake `mulgae` executable. It reads its
state from `<binary>.json` beside the executable and appends one JSON call
record per invocation to `<binary>.calls`: the argv, the working directory and
the sorted environment variable names (never their values). It:

- answers `version --json` with the configured handshake;
- requires `--output aquarium-json` and a `--project-root` that is a key of
  `Config.Projects`, in the `EvalSymlinks` form Gul sends, and answers
  anything else with a `mulgae.error/v1` `invalid_command_usage` document and
  exit 2;
- answers a read by its canonical argv, `clirunner.MulgaeKeyArgs` of the same
  request (the argv without `--output` and `--project-root`), and an unknown
  argv with `artifact_unavailable` (exit 7);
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
| `Handshake()`, `HandshakeJSON` | The delivered `EPIC-021`/`EPIC-022` handshake from [`testdata/handshake.json`](testdata/handshake.json) (7 `read_schemas`, 14 `errors[]`). |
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

1. A runs page with `omitted_count: 2`, document-level `reasons[]` (local-only
   message plus `.mulgae/` `artifact_uri` stripped on both ingresses), and
   three rows: (a) a running workspace review (`head_oid: null`, `head_state:
   "not_applicable"`); (b) a committed live composite stage review with
   `head_oid`, `head_state: "resolved"`, `composite_attempts`, parent fields
   and 18 `context_refs` ending in two private refs; (c) a pending diagnostic
   row matching `LockWaitingHolder()`. A second page sits behind an encoded
   `<base64url>.<hex>` cursor.
2. Run (a) status with a path-free reason message (local only), a message
   with a path (dropped everywhere), `reasons[].artifact_uri` and private
   locators, a native `publication_receipt` that must not appear, and a
   private-ref `provider` (committed `status_read` omits `diagnostic_only`).
3. `inspect` and `findings` for run (b), and for run (a) once it completes,
   with document-level `reasons[]`, `.mulgae/` and `mulgae://` locators, a
   requirement `content_path`, an `<img>` title, locator titles that must be
   dropped and a second findings page.
4. `read-finding` and `read-report` content with delivered `total_bytes`,
   `returned_bytes`, `requirement_id`, `media_type`, `encoding`, `next_offset`,
   `reasons[]`, paths, locators, a private ref and a two-token bearer
   credential in prose, plus an offset continuation pair.
5. `configuration_rejected` (`fix_request`), `security_rejected`
   (`operator_repair`) and a persistent `artifact_unavailable` on `status`,
   and receipt and binding mismatches on `inspect`.

## E26-T4 campaign host

[`cmd/reviews-fixture`](cmd/reviews-fixture/main.go) drives a built
`mulgae-fixture` outside `go test` for the isolated Gul Candidate campaign in
[TESTING.md](../../../TESTING.md#e26-t4-reviews-views-and-assembled-e26-qualification).
It is test-only, writes only `<binary>.json` and reads only `<binary>.calls`.

- `--binary` names the built fixture, `--project-a` and `--project-b` name
  two Git roots (resolved with `EvalSymlinks`, as Gul sends them), and
  `--scenario t4` installs `Scenario(root)` for both with two additions: run
  (b) carries `ci_decision: "pass"` and `content_verdict: "pass"`, and
  `read-report` answers requirement `REQ-1`.
- The host prints one JSON line, `{binary, projects: {a, b}, runs: {a, b, c},
  receipts: {a, b}, holder}`, then reads one command per stdin line and
  answers each with `{"ok": true}`, a result or `{"error": "…"}`:
  `running-a`, `complete-a`, `fail <a|b> runs list <code>`, `fail <a|b>
  status <run> <code>`, `empty <a|b>`, `negative <a|b> <kind>`, `restore`,
  `handshake draft|legacy`, `calls`, `commands` and `quit`. Each change is
  one atomic `WriteConfig`. `calls` counts the record per project, command,
  read and receipt; `commands` lists the distinct commands.
- [`testdata/watch-frames.json`](testdata/watch-frames.json) is the golden set
  of normalized Reviews Watch frame sequences that
  `TestCockpitReviewsWatchFrames` records through the host and that
  `frontend/src/reviews-watch.test.ts` replays. Regenerate it with
  `-update-reviews-frames` and review the diff.
- [`testdata/view-requests.json`](testdata/view-requests.json) holds the
  Invoke bodies the Reviews builders send. The Bun builder tests assert byte
  equality with it, and `TestCockpitReviewsViewSeams` replays it.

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
- **Reviews view (E26-T4).** `frontend/src/reviews-*.ts(x)` reads only
  `mulgae` through Watch and Invoke; the request bodies are
  [`testdata/view-requests.json`](testdata/view-requests.json). CI and
  content decisions render as advisory labels, and `head_oid` is labelled as
  the admission-time HEAD only for scope `workspace` or `stage`. The
  consolidated table for both producers is in
  [TESTING.md](../../../TESTING.md#phase-2-coordinates).
- **Requests.** Gul asks Mulgae for the delivered EPIC-021 and EPIC-022
  version (commit, tag and binary digest to pin). Under D46, EPIC-022 enters
  only after Haepari EPIC-011 and Mulgae EPIC-021 are Completed, and the
  Haepari `v0.1.2` release boundary precedes EPIC-022 (see
  [Initiatives §10.5](../../../docs/initiatives/README.md#105-init-05-resources-and-reviews)).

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
6. Update the Reviews builders and closed DTO types
   (`frontend/src/reviews-client.ts`, `frontend/src/reviews-model.ts`, and
   `MulgaeReads` and `MulgaeInvoke` in
   `frontend/src/platform/library-transport.ts`), then regenerate
   `testdata/view-requests.json` from the builders.
7. Regenerate `testdata/watch-frames.json` with `-update-reviews-frames`
   and review the diff.
8. Settle what `head_oid` means for each target kind (TASK-113), and keep
   the admission-HEAD label only for the kinds where it records HEAD at
   admission.
9. Decide whether Reviews pages requirements and offers severity filters;
   today it sends neither `--requirements-cursor` nor a severity other than
   `low`.
10. Move the Cf/NFKC normalization that the browser applies before hiding
    `.mulgae/` and `mulgae://` locators into the server projection, if the
    delivered fields still carry such locators.

### Limitations

The isolated `027e31a` build rejects `--output aquarium-json` (exit 2, empty
stdout) and has no `runs list`, so its real bytes cover only the fail-closed
handshake and the rejected v27 documents. Everything else is
fixture-only until E27-T4 re-runs the canary, cadence, single-flight and state
tests against the delivered build.
