# E29-T3 INIT-06 Sorage Parity Gate & Acceptance

Run from the Gul root on interactive macOS arm64 with the pinned toolchain,
Python 3.11 or newer, Chrome, and `playwright-cli`. The runner verifies all
five pinned Gate K6 artifacts in `../.producer-packets/init06-bins/`
(`sorage-epic026/sorage`, `openapi-v1.json`, `aquarium-operations.json`,
`aquarium-describe.json`, and pre-EPIC-026 `sorage-v0.1.6/sorage`) by exact
SHA-256 before executing anything.

Give the terminal running Python macOS Accessibility access for the packaged
`Gul Candidate.app` AX round trip (`Settings`, `Handoffs`, `Memos`, `Channels`).
When `AXIsProcessTrusted` is `true`, any native AX failure fails the run (no
silent fallback); the test-only `gul_test_probe` WKWebView fallback is allowed
only when macOS Accessibility permission is unavailable (`AXIsProcessTrusted ==
false`), in which case its executable digest and `candidate_ax: "unverified"`
are recorded honestly. `physical_handset: "unverified"` is always disclosed
honestly.

```sh
bash scripts/with-test-go.sh python3 -B test/acceptance/init06/run.py --preflight
```

The live run builds one release-tagged `Gul Candidate.app`, binds its exact
binary SHA-256, and exercises it across:

1. Remote phone-viewport Chrome (`390x844`, `desktop_authority: false`)
2. Desktop Chrome (`1440x900`, `local_ingress: true`)
3. Packaged native `Gul Candidate.app` (`Settings`, `Handoffs`, `Memos`, `Channels`)
4. Sorage's live retiring Web UI (`http://127.0.0.1:<port>/`) on the same
   isolated `sorage-epic026` daemon for the Scenario 1 journey comparison

Every isolated Sorage daemon runs in a short `/private/tmp/e29s*` (or
`/private/tmp/e29v*`) `SORAGE_HOME` so `<realpath(SORAGE_HOME)>/run/daemon.sock
<= 103` bytes (`0700`/`0600`), with `state/api-token` locked to `chmod 0000`
throughout Gul's UDS lifecycle (`R2-12`). `sandbox-exec` enforces Seatbelt
write-denial on `~/.dolgorae`, `~/Library/Application Support/Gul`, `~/.sorage`,
`~/.haepari`, `~/.haepari-release`, and `<repo>/.mulgae` (verified during
preflight via a dedicated write-denial canary probe and logical+resolved path
inspection).

```sh
receipt_dir=$(mktemp -d /tmp/gul-init06-receipt.XXXXXX)
bash scripts/with-test-go.sh python3 -B test/acceptance/init06/run.py \
  --bins-dir "$PWD/../.producer-packets/init06-bins" \
  --receipt "$receipt_dir/receipt.json" \
  --allow-dirty \
  --expected-head "$(git rev-parse HEAD)" \
  --promote-dir "$PWD/evidence/aquarium/E29-T3"
```

On success, `--promote-dir` writes the eight-file `aquarium.promoted-evidence/v1`
package (including `parity-record.json` and `parity-record.md`) under
`evidence/aquarium/E29-T3/external-handoff/<candidate-sha256>/`, verifies
strict `0/0/0` cleanup (zero surviving owned processes, zero open sockets, zero
scratch directories), and verifies protected-tree snapshots before promotion.

```sh
python3 -B test/acceptance/init06/run.py \
  --verify "evidence/aquarium/E29-T3/external-handoff/$candidate_sha256/manifest.json"
```

Pass `--require-link` after Epic completion closeout to also assert the
[Initiatives §10.6](../../../docs/initiatives/README.md#106-init-06-handoffs-and-memos)
manifest link. Note that `--verify` checks structural, digest,
pin, redaction, and scenario-contract integrity against the committed runner
and git history (it is not a cryptographic attestation against deliberate
self-consistent tampering).
