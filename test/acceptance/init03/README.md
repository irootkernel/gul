# E23-T4 INIT-03 acceptance

Run from the Gul root on interactive macOS arm64 with the pinned toolchain,
Python 3.11 or newer, Chrome 158, and `playwright-cli`. The runner uses the
five Gate K3 executables in `/tmp/init03-isolated-bins`. It checks the
executable hashes before invoking any of them. Give the terminal running
Python macOS Accessibility access for the packaged desktop round trip.
If AX fails, the runner uses the test-only `gul_test_probe` WKWebView
fallback and records its executable digest and the unverified AX surface.

```sh
bash scripts/with-test-go.sh python3 -B test/acceptance/init03/run.py --preflight
```

The live run builds one release-tagged `Gul Candidate.app`, attaches its
native window to its isolated server, and opens the same server through
the actual Serve validation path in Chrome at 390 × 844. The Serve status,
Dolgorae, and Haeryong are fixtures. Podway and Gaori use real pinned
executables. The physical handset is recorded as `unverified`.

```sh
receipt_dir=$(mktemp -d /tmp/gul-init03-receipt.XXXXXX)
bash scripts/with-test-go.sh python3 -B test/acceptance/init03/run.py \
  --bins-dir /tmp/init03-isolated-bins \
  --receipt "$receipt_dir/receipt.json" \
  --allow-dirty \
  --expected-head 4be26955e03853aeb933de1ab77d7103d02dfda5 \
  --promote-dir "$PWD/evidence/aquarium/E23-T4"
```

Use `--allow-dirty` for a pre-commit candidate. For a clean rebuild, omit it
and pass the full build HEAD to both the runner and verifier. The source
inventory binds the build to that HEAD and its tracked and untracked bytes.
Build and repository checks run outside the live campaign's 180-second
target and 600-second limit.

On success, `--promote-dir` writes the six-file package under
`external-handoff/<candidate-sha256>/` and links its manifest from
[Initiatives §10.3](../../../docs/initiatives/README.md#103-init-03-workflows-and-checks).
Omit the option for a scratch receipt without repository writes. The receipt
records the first failed step on failure. The runner closes its owned
process groups and removes campaign scratch before promotion.

```sh
python3 -B test/acceptance/init03/run.py \
  --verify "evidence/aquarium/E23-T4/external-handoff/$candidate_sha256" \
  --expected-head 4be26955e03853aeb933de1ab77d7103d02dfda5
```

Set `candidate_sha256` to the receipt's executable digest without the
`sha256:` prefix. Verification reads the package and its initiative link
without starting the application.
