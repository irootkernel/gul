# Library shell fixture

Run `bash scripts/with-test-go.sh make test-library-shell` from Gul's root
on interactive macOS with Chrome and `playwright-cli`. Generate or check the
frontend bundle first. The target uses private scratch under `/tmp` and
allocates loopback ports for the fixture. The native product default is
`http://127.0.0.1:17425`. Tailnet uses the configured Serve HTTPS origin.
The fixture uses a private hostname mapping and pins its TLS certificates.

Haeryong EPIC-014 can reuse these paths in Gul.

| Path | Use |
| --- | --- |
| [`test/acceptance/library/fixture-renderer/`](fixture-renderer/) | Renderer HTML, page loader and verified fixture service. |
| [`test/acceptance/library/cmd/fixture-host/main.go`](cmd/fixture-host/main.go) | Starts the real Gul host and checked bundle with the fixture service on a private Unix socket. Its stdin commands rotate published origins and inject invalidations or stream loss. |
| [`frontend/browser/verify-library-shell.py`](../../../frontend/browser/verify-library-shell.py) | Runs headless Chrome (set `GUL_TEST_HEADED=1` for a visible window) against the HTTP Library and Tailnet HTTPS shells. |
| [`internal/desktop/native_wails_test.go`](../../../internal/desktop/native_wails_test.go) | Exercises native main-frame grant delivery, reload, revocation and child-frame isolation with `GUL_RUN_NATIVE_WAILS_TEST=1`. |

The browser fixture authorizes the HTTP main-frame navigation and injects the
grant using the same two positions as the WKWebView. It checks form POST,
message binding, author forms, in-frame history, new tabs, top-level
redirects, and an explicit Open after document reload or invalidation.
The authenticated fixture stream carries trash, purge, policy and resync
events. A dropped stream tests renewal against an already invalidated
session. The temporary fixture context endpoint seals bytes and verifies the
active render and page binding before returning a ref or accepting its echo.
Production context upload and adoption use their own Haeryong workflows.

The renderer fixture records whether Chromium sent a Gul cookie in the
request headers on the shared Tailnet hostname. It records a boolean and
discards the cookie value. Master accepted this residual risk on 2026-12-03
under R1-01. Frame document data, URLs, storage and messages are checked
separately for credential exposure.

## K2 console fixture

The same host serves the checked Korean console under its authenticated app
origin and the dedicated renderer shell on its grant-protected listener.
The stateful fixture supplies UUID catalog rows, Note revisions, Review and
Revisit CAS, logical positions, and synchronous and accepted cancellation.
Use the [Library shell command](../../../TESTING.md#e21-t2-k2-library-console)
for browser coverage. The fixture uses a private temporary root and
synthetic data. The profile-only pinned binary smoke runs separately.

## E21-T3 Reader and downloads

The fixture offers a local renderer, a mapped Tailnet renderer and an
unmapped version with a regular file. The browser uses the checked bundle
against an isolated Gul HTTPS server with fixture Serve evidence. The test
waits for the worker to control the viewer and observes top-level downloads,
including a 17 MiB file. A second tab tests a guessed or mismatched transfer,
expiry and replay. The harness compares filename and bytes, checks the
producer's file dispatch count and exercises the worker-blocked Blob path.
Run the native and live-profile
gates from [TESTING.md](../../../TESTING.md#e21-t3-library-reader-and-attachments).

## INIT-02 live campaign

Use the [INIT-02 acceptance command](../../../TESTING.md#e21-t5-init-02-acceptance)
on interactive macOS. Supply the two-binary K2 delivery and the approved
Dolgorae v2 executable as command inputs. The untagged K2 profile serves
non-render checks through a same-user relay that denies render Opens before
dispatch. The tagged K2 profile keeps the renderer ledger in the campaign's
private directory. Both tracks bind TCP listeners to IPv4 loopback.

The WKWebView probe attaches to the running Gul owner. It uses the release-tagged
Candidate.app owner for the search, reference and reading-position check, and
the companion owner for the injected pickers and local K2 renderer. Human
AppKit picker interactions and a physical handset require separate observations.
The test executable uses the `gul_test_probe` build tag. The campaign
checks the release application for probe markers before starting either track.
