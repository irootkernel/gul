# Gul host operations

## Development isolation and logs

Current source builds without the `release` tag use
`~/Library/Application Support/Gul-dev` and loopback port 17424. They refuse the
production Gul directory, its aliases and descendants, and port 17423 before
opening state for desktop, serve, diagnose or plist rendering. Port 0 and invalid
ports are refused too. Explicit scratch directories and isolated ports remain
available. These guards apply to newly built binaries; the preserved legacy app
is unchanged. `go build -tags release ./cmd/gul` selects the production defaults;
building it grants no installation, provider or cutover authority.

The core owner opens `gul.log` under `~/Library/Logs/Gul-dev` for the default
development directory or `~/Library/Logs/Gul` for the default release directory.
An explicit alternate data directory uses its own `logs` subdirectory. The log
directory is 0700; files and the stable writer lock are 0600. Five log files,
including the active file, each stay within 10 MiB. Unsafe symlinks, hardlinks,
permissions and oversized existing logs are refused without replacing them.
Only the core owner opens the writer; an attached desktop leaves its log owner
in place. A startup failure records its fixed failure event even if runtime
cleanup fails. The core and log locks remain held until that runtime settles;
successful cleanup and shutdown release the writer lock.

`launchd-plist` renders the build-selected default Application Support directory
and its protected stdout/stderr paths. A development agent uses the separate
`xyz.rootkernel.gul.serve.dev` label and an isolated port; release rendering keeps
the production label. Prepare the selected 0700 log directory and both 0600 log
files before rendering. Arbitrary scratch data roots are supported by desktop,
serve and diagnose, but the plist renderer accepts only the selected default
directory. Rendering creates no owner data and does not load an agent.

Logs contain timestamped fixed lifecycle events and one redacted marker per
provider stderr line, including a final partial line. Free-form provider text is
discarded without buffering it, so tokens, carrier/socket paths, prompts and
answers cannot enter the log. This conservative policy omits the provider's
message wording. Diagnostic-copy and certificate-rotation work belongs to E16-T12;
live-provider logging qualification belongs to E16-T14/T15. Real gateway use still
requires the rebuild dossier's operation-specific approval.

E8-T3 provides a deployment validator and a launchd plist renderer in
`internal/deployment`. They have no installation or Tailscale mutation side
effects. The shared host assembles the authenticated HTTPS listener and checks
its protected local certificate before applying the remote readiness gate.

## Remote readiness

The host first reads `tailscale version --daemon --json`. Remote admission is
limited to CLI 1.102.4 at source revision
`3caf7d9e7dcaba589cfc58beda596929733e4fea`, with an identical daemon version.
Unknown versions block remote access until their snapshot contract is checked.
The host reads `tailscale status --json` and passes those bytes to
`InspectTailscaleStatus`, with the expected node DNS name. It separately reads
`tailscale serve status --json` and passes that snapshot to
`ValidateServeStatus`. The expected endpoint is the node's exact `*.ts.net:port`
HTTPS address. The accepted root handler is a proxy to
`https+insecure://127.0.0.1:<Gul HTTPS port>` and requires the verified local
certificate. Other schemes, addresses, paths, Unix sockets, extra mounts, HTTP
ingress, and Funnel block remote readiness. The validator also rejects
foreground or Service configurations it cannot qualify and rejects another
endpoint targeting Gul's loopback port.

`ServeExpectation.Authenticated` and `LocalCertificateVerified` are host proofs,
not conclusions from Tailscale. For the installed Tailscale 1.102.4,
`serve status --json` marshals the complete `ServeConfig`, including `Services`;
the host sets `NoServiceRoutesVerified` only after the CLI/daemon version gate
and both read-only status commands succeed. A `funnel` entry in
`tailscale status --json` `.Self.CapMap` describes capability and cannot be used
to decide whether Funnel is enabled. Use Serve's `AllowFunnel` for that check.

These checks inspect configuration snapshots. They do not establish live
reachability, authenticated browser behavior, certificate pinning, or actual
provider compatibility. Local shell access may continue when remote readiness
is blocked.

## User launchd agent

`RenderLaunchdPlist` accepts the current user's verified home, an absolute Gul
binary path, and the exact data directory
`~/Library/Application Support/Gul`. It renders `gul serve --data-directory`
with that path and any selected `--port`, `--tailnet-host`,
`--dolgorae-executable`, repeated `--workspace-root` and repeated `--policy`,
using the `xyz.rootkernel.gul.serve` label. The agent starts at
login, restarts after exit with a 30-second throttle, and uses a `077` umask.
The shared host owns the singleton lock, reports port collisions, and drains on
SIGINT/SIGTERM. After wake or reconnect, refresh the browser to read current
authentication and navigation. Verify the replacement binary before loading the
agent; E16-T14..T16 own live provider wake/recovery qualification. Verify that the agent
can resolve the qualified `tailscale` executable in its own environment. Select
the qualified Dolgorae executable with an absolute `--dolgorae-executable` path,
or verify its lookup in the agent environment; launchd does not inherit an
interactive shell PATH.

Before rendering, create `~/Library/Logs/Gul` as the current user with mode
`0700`. Create `stdout.log` and `stderr.log` inside it as regular, single-link,
current-user-owned files with mode `0600`. The renderer checks those paths and
their parent directories, then returns plist bytes. Installation, loading,
unloading, upgrades, and log rotation belong to the host operation that uses
those bytes; the renderer performs none of them. For an upgrade, unload the
agent so `KeepAlive` cannot restart the old binary, wait for the owner to shut
down gracefully, replace and verify the binary, then load the agent again.

## Gul commands

`gul` with no subcommand opens the native desktop, starting the shared core if
needed or attaching to its verified headless owner. Host flags configure only a
new owned core; attaching leaves the existing owner's port and tailnet
configuration in effect. Initial HTTPS loading is
bounded to 30 seconds; a failed load exits with an actionable error. Trusted
`--dolgorae-executable <qualified absolute path>`, repeated
`--workspace-root <approved absolute root>` and repeated `--policy <name>`
select the released provider and its allowed launch inputs for a newly owned
core. These flags also apply to `serve` and `launchd-plist`; they do not
reconfigure an attached owner.

`gul serve --data-directory <protected absolute directory> --port 17423` starts
only the shared HTTPS host. With no `--tailnet-host`, remote origins are absent;
local Gul.app use remains available. Add `--tailnet-host <node.ts.net:443>` only
after preparing the matching Serve configuration. Startup takes a read-only
snapshot; remote requests refresh it with a bounded one-second admission cache.
A concurrent request during inspection can receive a temporary 503 and retry.
Unknown Hosts are refused. Requests bearing proxy forwarding headers cannot use
the local-only Host, even if their Host and Origin claim loopback. Those headers
only restrict routing and never grant identity. A failed or unverified snapshot blocks remote access
without stopping local HTTPS. Forwarded identity is never used for authorization.

If the provider fails its initial start, Gul keeps local presentation and files
available with runtime actions blocked. Transient transport failure uses the same bounded supervisor as a later crash;
a missing executable is retried every 60 seconds. After five starts within one
minute, a five-minute cooldown precedes another backoff attempt.
An accepted handshake later assembles runtime services without restarting Gul.
Missing Workspace roots remain unavailable selections and do not block startup.

Identity, protocol, socket and ownership rejection stop automatic retry. Check
the qualified executable, protected runtime directories and approved roots before
restarting the verified Gul owner. Closing an attached desktop window does not
stop a headless owner. An installed launchd agent must be unloaded before
stopping its owner, then loaded again after repair. A reported collision or stale
socket requires ownership inspection. Gul scans only its protected gateway
directories and verifies their `owner.json`, former host generation, child UID
and start generation, pinned image digest and exact serve arguments. It sends
SIGTERM and then SIGKILL only to a verified orphan; an active owner or unverifiable
identity remains untouched. Leftover sockets are reported without unlinking them.

`gul diagnose --data-directory <directory> --tailnet-host <node.ts.net:443>`
verifies the private local owner with a fresh nonce and certificate pin, then
refreshes node and Serve diagnostics. It mints no setup grant and makes no Serve
change. `gul launchd-plist` writes only the rendered XML to stdout after checking
the protected log paths; loading that file is a separate host operation.

SIGINT or SIGTERM closes the desktop and drains a core owned by that process,
or drains a headless host. A failed owned
lifecycle stop retains its lock for retry. After wake or connection loss, browser refresh performs fresh
session and navigation reads; production provider
wake/recovery qualification belongs to E16-T14..T16. An attached Gul.app window does not
stop the headless owner when it closes.

The [Tailscale 1.102.4 proxy source](https://github.com/tailscale/tailscale/blob/v1.102.4/ipn/ipnlocal/serve.go)
retains Host for TCP/HTTPS backends and overwrites `X-Forwarded-Host`,
`X-Forwarded-Proto`, and the source-address `X-Forwarded-For` headers. Its [status implementation](https://github.com/tailscale/tailscale/blob/v1.102.4/cmd/tailscale/cli/serve_legacy.go)
serializes ServeConfig, including the Service routes checked here. These source
checks explain the transport contract; they do not qualify a live deployment.

## Expired or damaged local certificate

The host refuses an expired or damaged `localhost.pem`; it does not replace that
file automatically. Stop Gul.app and the verified `gul serve` owner. If a user
agent is installed, unload it first so KeepAlive cannot restart the owner. Confirm
the owning process has exited before touching certificate state; a failed health
probe alone does not prove that the ownership lock has been released.

In the protected data directory, move `localhost.pem` to a unique private backup
name without replacing an existing backup. Keep the directory at `0700` and the
backup at `0600`. Start the verified Gul binary again: with no certificate file,
the sole owner creates a new private key and loopback leaf under its lock. Keep
`gul.sqlite`, `core.lock` and the owner record in place. Reopen the native shell
so it pins the new leaf; refresh browser connections and requalify any deployment
certificate configuration separately. This procedure does not install system
trust or alter Tailscale configuration.

## Paired backup and scratch data restoration

Obtain approval for the exact live sources and destination before running a
backup. Keep Gul and the provider idle for the whole copy. Create a private
`~/Backups/gul` directory with mode `0700`, then use explicit absolute paths:

```sh
scripts/backup-gul.sh backup \
  --data-directory "$HOME/Library/Application Support/Gul" \
  --provider-home "$HOME" \
  --workspace-root /absolute/path/to/workspace \
  --destination "$HOME/Backups/gul"
```

Repeat `--workspace-root` for every workspace represented by the installation.
The command prints its new timestamped package path. Provider and workspace
source directories must belong to the current user and must not be writable
by another user; `0755` sources are copied without changing their permissions.
The Gul source, backup parent and scratch parent require `0700`.
Every source carrier must belong to the current user with mode `0600`; the
helper rejects unsafe carriers before copying and never repairs their permissions.
The helper requires Python 3.10 or newer and native `/usr/bin/sqlite3`.
All output directories are `0700` and
files are `0600`. It copies SQLite files and WAL into private temporary files
before running `.backup`; the live databases never pass through Gul's `Open`
or a SQLite connection. SQLite subprocesses use a private HOME/configuration
environment and an empty initialization file, so user startup SQL cannot open
another database. An idle-window content/identity check spans all sources,
including the contents of every regular file and SQLite SHM files.
Changed sources, unsafe entries or failed integrity checks reject and remove
only the package created by that invocation. Sockets, SQLite sidecars and Gul's
`core.json`/`core.lock` are omitted from the finished package.
Every SQLite-format file in Gul, provider or workspace data becomes a standalone
logical snapshot. Its journal mode and byte layout can differ from the source.
The Gul source and a verified package must contain a regular `gul.sqlite` with
the SQLite header. A missing or damaged header fails backup, verification and
restoration; the required database always passes through the snapshot integrity
check during backup and restoration.
The snapshot uses a fixed private filename, then copies to the original leaf
name. It has no fixed time limit; interrupting it removes its owned partial output.

The package contains Gul data, the provider HOME's `.dolgorae/` subtree and each
workspace's `.dolgorae/` subtree, a carrier ID/hash/mode/owner manifest, a
regular-file manifest and its checksum. Empty directories are copied but their
membership is not sealed by the file manifest.
Provider copies are for disaster recovery only. Treat the entire package as
secret data. Its checksums detect accidental changes; they cannot authenticate
a package replaced by someone with access to it.
Keep package ownership and modes intact during transport, and verify it as the
original user. Cross-user or mode-stripping transfers are not supported by this
helper. Run the repository script directly; file-symlink invocation is refused.

```sh
scripts/backup-gul.sh verify --backup /absolute/path/to/package
scripts/backup-gul.sh restore-data \
  --backup /absolute/path/to/package \
  --destination /absolute/path/to/private-scratch/restored-gul
```

The scratch parent must exist with mode `0700`. Restoration creates a new
directory, refuses existing or overlapping destinations and restores only Gul
data. It revalidates the package after copying before reporting success; failure
removes only its newly created restoration directory. It never restores provider
HOME, workspace state or carriers. Run the
preserved legacy build with an explicit scratch data directory, separate port
and nonexistent absolute `--dolgorae-executable` path to disable the provider.
Verify both original sessions through that build and compare the carrier
manifest without launching the real gateway. Fixture checks alone do not
complete this installed-data drill.

## Isolated assembled verification

The E14 acceptance driver is a development fixture. Run the commands in
[TESTING.md](../TESTING.md#assembled-application-acceptance) to exercise the real
host and checked bundle with explicit stateful fakes. They allocate temporary
Gul data, Workspace and client state and remove only their own fixture state.
Production `gul` and `gul serve` assemble the configured released-provider
gateway and protected Controller store. Runtime gates remain unavailable until
the provider passes admission. E2 qualifies this assembly with the published
Dolgorae release and permitted native fakes. E14 does not install a provider,
create a live Controller, load launchd, expose Tailscale or qualify a supported
device. E16-T14..T16 own live, device, fault/security and deployment qualification.

## Rebuild read candidate and schema 13

E15-T4 adds authenticated v2 session/conversation reads and Watch/Focus beside
v1. The checked source bundle opens the Korean read screen; no installed app
or live provider state is changed by building it. Sending and session actions
are later slices.

Before every database version upgrade, Gul writes a private 0600 SQLite image
named `.gul-migration-v<previous-version>-<unique-value>.sqlite` beside the
0700 database. Existing images are never replaced. A failed backup prevents the
upgrade. Preserve these images for rollback; a legacy binary requires its
older database image. Gul restores its data only and leaves provider state and
carriers in place. A fresh production database is refused while Gul carrier
directories remain; restore the matching Gul backup before startup.

Closed-session conversation retention is 30 days; configurable settings are
owned by E16-T9. After pruning, an explicit conversation or original read can
read the retained Run through Dolgorae without repopulating the expired SQLite
cache. Closed sessions have no background provider reads. Reasoning text, protected answers and credentials are never added
to the new cache or activity tables. Large originals are verified by length and
SHA-256 before entering the bounded process-memory cache.

`bun run dev` serves the development UI on loopback HTTPS port 17425 with HMR
and proxies typed RPCs to Gul-dev at 17424. Supply explicit `GUL_DEV_CERT`,
`GUL_DEV_KEY` and `GUL_DEV_CA` files. The proxy verifies TLS; it starts no host
or provider and cannot target the production port.
