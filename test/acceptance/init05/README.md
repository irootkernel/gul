# E27-T5 INIT-05 acceptance

Run from the Gul root on interactive macOS arm64 with the pinned toolchain,
Python 3.11 or newer, `/usr/bin/sqlite3`, Chrome, and `playwright-cli`. The
runner uses the five pinned Gate K5 executables in
`../.producer-packets/init05-bins/` (`haepari-v0.1.2`, `haepari-v0.1.1`,
`mulgae-epic022`, `mulgae-epic021`, `mulgae-027e31a`). It verifies every
executable SHA-256 before executing it and validates each binary's handshake /
version contract JSON.

Give the terminal running Python macOS Accessibility access for the packaged
`Gul Candidate.app` AX round trip. When `AXIsProcessTrusted` is `true`, any
native AX failure fails the run (no silent fallback); the test-only
`gul_test_probe` WKWebView fallback is allowed only when macOS Accessibility
permission is unavailable (`AXIsProcessTrusted == false`), in which case its
executable digest and `candidate_ax: "unverified"` are recorded.

```sh
bash scripts/with-test-go.sh python3 -B test/acceptance/init05/run.py --preflight
```

The live run builds one release-tagged `Gul Candidate.app`, attaches its native
window to its isolated server, and opens the same server in headed Chrome at
both `390 x 844` (remote phone viewport over `gul-init05.fixture.ts.net`,
`desktop_authority: false`) and `1440 x 900` (Mac-local browser viewport over
`127.0.0.1`, `local_ingress: true`). Serve status, Dolgorae, and offline review
providers (`fake-hc`, `fake-grok`) are isolated fixtures with zero live LLM API
calls; `sandbox-exec` enforces write-denial on all protected host directories
(`~/.dolgorae`, `~/Library/Application Support/Gul`, `~/.sorage`, `~/.haepari*`,
and non-test project `.mulgae/` directories).

Every Haepari daemon runs in a short canonical `/private/tmp/e27h*` root
(`<realpath(root)>/control.sock <= 103` bytes), and every real Mulgae write run
sets `HAEPARI_HOME` explicitly to that isolated root with the isolated Haepari
binary directory first on `PATH` (D52; real `mulgae review` runs without an
outer Seatbelt wrapper because Mulgae uses macOS `sandbox-exec` internally).
Gul and isolated Haepari daemons run under Seatbelt write-denial for protected
host roots; the runner audits all recorded Gul configs, command traces, and
Mulgae trace artifacts to verify zero traced references to `~/.haepari-release`
or `~/.local/bin/haepari`, while recording read-only metadata snapshots for the
shared system Haepari (`~/.haepari-release`, pid 861) and live host Sorage
(`~/.sorage`) separately.

Honest `unverified` disclosures are limited to:
- `physical_handset`
- `shared_system_haepari_registration`

The real K5-4 SQLite `STORAGE_UNAVAILABLE` fault path is **verified** on a
separate disposable isolated `haepari-v0.1.2` root using `/usr/bin/sqlite3`.

```sh
receipt_dir=$(mktemp -d /tmp/gul-init05-receipt.XXXXXX)
bash scripts/with-test-go.sh python3 -B test/acceptance/init05/run.py \
  --bins-dir "$PWD/../.producer-packets/init05-bins" \
  --receipt "$receipt_dir/receipt.json" \
  --allow-dirty \
  --expected-head 163ae103c35420143d8c892b9ad39a3de71cd669 \
  --promote-dir "$PWD/evidence/aquarium/E27-T5"
```

On success, `--promote-dir` writes the eight-file `aquarium.promoted-evidence/v1`
package (including the two bounded `E26-FB-005` Reviews layout screenshots)
under `external-handoff/<candidate-sha256>/` (leaving
[Initiatives §10.5](../../../docs/initiatives/README.md#105-init-05-resources-and-reviews)
untouched for the Epic completion closeout), closes all owned process groups
(suppressing and recording any `killpg` `PermissionError` per `E26-FB-004` so
the runner always completes its own `0/0/0` post-run census), verifies zero open
sockets/files, removes all scratch roots, and verifies all protected-tree
snapshots before promotion.

```sh
python3 -B test/acceptance/init05/run.py \
  --verify "evidence/aquarium/E27-T5/external-handoff/$candidate_sha256/manifest.json"
```

Verification accepts either the package directory or its `manifest.json` path
and reads the package without starting the application (pass `--require-link`
after Epic completion to also assert the
[Initiatives §10.5](../../../docs/initiatives/README.md#105-init-05-resources-and-reviews)
manifest link).
