# E25-T2 INIT-04 acceptance

Run from the Gul root on interactive macOS arm64 with the pinned toolchain,
Python 3.11 or newer, Chrome 158, and `playwright-cli`. The runner uses the
five Gate K4 executables in `/tmp/init04-isolated-bins`. It verifies every
executable SHA-256 before executing it, then validates each binary's handshake
contract JSON. Give
the terminal running Python macOS Accessibility access for the packaged
desktop round trip. If AX fails, the runner uses the test-only
`gul_test_probe` WKWebView fallback and records its executable digest and
the unverified AX surface.

```sh
bash scripts/with-test-go.sh python3 -B test/acceptance/init04/run.py --preflight
```

The live run builds one release-tagged `Gul Candidate.app`, attaches its
native window to its isolated server, and opens the same server through the
actual Serve validation path in headed Chrome 158 at both `390 x 844`
(remote phone viewport, `desktop_authority: false`) and `1440 x 900`
(desktop browser viewport). Serve status, Dolgorae, and provider programs
(`codex`, `grok`) are isolated fixtures (no credentials, Keychain access, or
external provider network access by construction under isolated `HOME`, strict
declared environment, and local fake providers; `sandbox-exec` enforces
write-denial on the five protected host user directories). Sanho and Gaebokchi
use the real pinned Gate K4 executables, with three narrow synthetic/stub
boundary cases explicitly scoped in the harness (`sanho-malformed` stub in S1,
`absent_period_synthetic` in S5, and `nodoc_sigterm_synthetic` in S7). In S3,
the harness uses CDP `Emulation.setFocusEmulationEnabled` for focused UI Watch
observations, switches to a second Chrome tab (`tab-new`/`tab-select`) to
unselect DocsSync, and records `epic004_hidden_trigger`
(`native_visibilitychange` if Chromium transitions `visibilityState` natively,
or `tab_switch_visibility_dispatch` when Playwright's Chromium driver keeps
background tabs `visible` and the harness overrides `document.visibilityState`
to `'hidden'` and dispatches `visibilitychange` on the unselected DocsSync tab).
It confirms DocsSync sends `POST /gul.v2.Cockpit/Focus` (`focus: "hidden"`,
HTTP `204`), holds hidden past `>= 63s` from the initial unfocused `behind`
read (exceeding both the 15s focused and 60s visible-unfocused cadences) with
zero Sanho reads, and then switches back, restores `document.visibilityState`
(dispatching `visibilitychange` if overridden), and confirms polling resumes.
The physical handset is recorded as `unverified`.

```sh
receipt_dir=$(mktemp -d /tmp/gul-init04-receipt.XXXXXX)
bash scripts/with-test-go.sh python3 -B test/acceptance/init04/run.py \
  --bins-dir /tmp/init04-isolated-bins \
  --receipt "$receipt_dir/receipt.json" \
  --allow-dirty \
  --expected-head ecb1abfaddf6f2d397ec07040909b8d704721800 \
  --promote-dir "$PWD/evidence/aquarium/E25-T2"
```

Use `--allow-dirty` for a pre-commit candidate. For a clean rebuild, omit it
and pass the full build HEAD to both the runner and verifier. The source
inventory binds the build to that HEAD and proves zero production file changes
under `cmd/`, `internal/`, `api/`, and `frontend/`. Build and repository
checks run outside the live campaign's 600-second limit.

On success, `--promote-dir` writes the six-file `aquarium.promoted-evidence/v1`
package under `external-handoff/<candidate-sha256>/`. When `--promote-dir`
targets `evidence/aquarium/E25-T2`, it also links `manifest.json` from
[Initiatives §10.4](../../../docs/initiatives/README.md#104-init-04-docs-sync-and-usage).
Passing a temporary `/tmp/...` directory writes the portable package for
verification without modifying tracked files. The runner closes all owned
process groups, verifies zero open sockets/files, removes campaign scratch,
and verifies all five protected user directories before promotion.

```sh
python3 -B test/acceptance/init04/run.py \
  --verify "evidence/aquarium/E25-T2/external-handoff/$candidate_sha256" \
  --expected-head ecb1abfaddf6f2d397ec07040909b8d704721800
```

Set `candidate_sha256` to the receipt's executable digest without the
`sha256:` prefix. Verification reads the package and its initiative link
without starting the application.
