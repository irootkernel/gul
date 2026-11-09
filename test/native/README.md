# Actual Gul native Gate B

This opt-in harness is separate from `make test` and `make test-ui`.
Its Python preflight reads inputs and prints a concrete effect packet. It starts
no gateway, native app-server or child process. Earlier failed attempts include
provider admission, environment capture and aggregate-launch failures. Their
original inputs and failures remain retained.

Current qualification is incomplete. The separated observer configuration has
passed offline checks only. Primary successor Profile stop is unavailable through
the selected CLI. CO selected explicit OS termination of this isolated test
infrastructure under the delegated cleanup authority. Public Session Close and
writer release remain required product evidence. Infrastructure termination is
recorded separately from normal Profile stop; it does not repair producer state.
The harness uses no hidden lifecycle API or signal escalation.

Master approved current-account execution with private per-run state on
2026-11-08. Use a fresh physical 0700 directory directly under `/private/tmp`,
with distinct private children for driver HOME, workspace, Gul data, Primary
CODEX_HOME, observer CODEX_HOME and driver temporary files. Unsafe, overlapping or aliased roots and inherited
credential, proxy or shell instrumentation variables fail before process start.
The harness creates no OS account or VM and changes no host configuration.

Fixed H3 obtains native HOME, USER, LOGNAME, SHELL and TMPDIR from the actual OS
account. This disclosed exception differs from the private driver/Dolgorae HOME.
The driver captures those five fields and private CODEX_HOME from macOS
NUL-delimited process arguments/environment, stopping at the empty environment
terminator before any trailing Apple launch metadata, after checking the exact pinned
executable and Profile argv0. Processes present before Gul starts are excluded
before reading their environment. New candidates with another CODEX_HOME are
discarded without logging their environment. Missing, malformed, duplicate or mismatched fields
fail the gate. Forbidden environment names fail without retaining their values.
This capture does not prove the absence of every personal-HOME read or OS log.

The private configuration disables plugins and shell snapshots.
Scripted WRITE explicitly uses `/bin/sh` with `login: false`, under the unchanged
native sandbox. An outer sandbox and native escalation are not used. If observed
state escapes the private roots and recorded platform temporary additions, stop
and preserve the failure; Master has offered a VM as the fallback. There is no
bypass flag.

## Prepared inputs

The opt-in native path needs an existing Python 3.11 or newer for TOML parsing.
It does not install Python or change the default facade's Python minimum.

Use only the fixed H3 image and pinned Codex 0.164.0 image and companion.
Reuse the existing private paths and verify their exact bytes; do not rebuild H3 or replace
Gul's published provider lock. The request records every actual image path and
SHA256, including the development Gul executable and this driver's executable.
Build those two Gul-owned images from the candidate source:

```sh
GOTOOLCHAIN=local go build -tags native_gate_b -o /absolute/private/runner/images/gul ./cmd/gul
GOTOOLCHAIN=local go build -o /absolute/private/runner/images/gate-b-driver ./test/native/driver
```

This native campaign requires the macOS `native_gate_b` image without `release`;
normal and release images intentionally keep the replay fault inactive.
The paths are examples. They must be real, owned, non-writable-by-others
executables under physical `/private/tmp`, with owned parents that are not writable
by other users. Record the build source and
exact bytes; a declared Git revision alone does not prove build provenance.
Use a private empty Gul data directory, a distinct initialized disposable
workspace, private CODEX_HOME, and a private driver TMPDIR. Declare the actual native platform TMPDIR separately.

Provision the workspace and two Profiles with ordinary H3 CLI bootstrap:
`gul-native-gate-b` for the Primary and `gul-native-observer` for the disabled
Policy Role. Each Profile must have exactly the pinned Codex executable as argv,
its own declared CODEX_HOME, native subagents enabled, and only PATH
`/usr/bin:/bin:/usr/sbin:/sbin`, LANG `C` and LC_ALL `C` overrides.
Ordinary `profile show` is checked again after execution approval; it does not
launch the Profile. No Machine CLI Run lifecycle or private producer campaign
helper is functional Gul evidence.

Both CODEX_HOME/config.toml files are mode 0600, byte-identical and use this
closed accountless loopback configuration,
with the request's actual numeric ports:

```toml
model = "gpt-5.6-luna"
model_reasoning_effort = "low"
model_provider = "gul_native_fixture"
cli_auth_credentials_store = "file"

[model_providers.gul_native_fixture]
name = "Gul bounded native fixture"
base_url = "http://127.0.0.1:RESPONSES_PORT/v1"
wire_api = "responses"
requires_openai_auth = false
supports_websockets = false
request_max_retries = 0
stream_max_retries = 0

[mcp_servers.fixture]
url = "http://127.0.0.1:MCP_PORT/mcp"
default_tools_approval_mode = "approve"

[features]
plugins = false
shell_snapshot = false
request_permissions_tool = true
tool_search_always_defer_mcp_tools = false
```

Prepare a 0600 `policy_file` directly under the run root with the exact bounded
Markdown Policy returned by `live.native_policy()`: one disabled read-only Role,
no Primary hire permission and user approval required. Its source digest is part
of the effect packet. After execution approval, the harness starts the private
observer caller-qualified Profile with its explicit confirmed key and validates/registers
this named Policy through ordinary CLI calls;
compilation observes that live Profile and cannot run during no-process preflight.
The Primary successor launch retains its own exclusive CODEX_HOME. Holding a
caller-qualified server on the Primary home prevents that successor launch.
Only the disabled Role selects the observer Profile; the Policy name stays
`gul-native-gate-b`. Observer processes remain owned for the cleanup census.
Public bootstrap receipts and the normalized policy capture remain in private
HOME. Gul starts with the explicit `--policy gul-native-gate-b`; missing or
ambiguous approved host policy selection blocks v2 credential allocation.

Supply an owner-only, captured `gul.v2.provisioning-inputs/v1` file outside Gul
data. Its inputs must contain the exact public-v2 workspace, Profile binding,
common/Markdown Role captures, instruction identities and admitted interactive
configuration for the prepared runtime. The production loader and actual
Dolgorae ValidateProvisioning validate those captures unchanged. A fixture's
placeholder digests are not native inputs. The Coordinator prepares these exact inputs before runtime approval.
Create a private Operator carrier at `<run_root>/operator` through the ordinary
CLI for cleanup; retain it without displaying its bytes.

The closed request contains exactly these fields:

- `schema`: `gul.native-gate-b-request/v4`
- `run_root`, private driver `home`, `tmpdir`, `workspace`, `data`,
  `codex_home`, `observer_codex_home`, `operator_file`, `provisioning_file`, and `policy_file`
- `qualified_profile_server_key`: the observer Profile caller-qualified launch
  key, derived from its frozen snapshot and rechecked by ordinary CLI on start
  and stop; the Primary successor Run Profile key is a separate identity
- `account_environment`: exactly the OS account HOME, USER, LOGNAME, SHELL and
  platform TMPDIR observed by preflight; this is the native environment exception
- `images`: `gul`, `h3`, `codex`, `companion` and `driver`, each with only
  `path` and `sha256`
- `ports`: distinct numeric `gul`, `responses` and `mcp` loopback ports
- `gul_revision`: full declared build-source commit
- `h3_commit`: `c64e614906184f19681181c0fe3824030b008bee`
- `cases`, in order: `create-first-write`, `typed-decision`,
  `protected-input`, `final-next`, `refusal-lookup-retry`,
  `consented-close`, `gateway-restart`, `event-reconnect`

The supplied images must match H3 SHA256
`2874da9c6e1125554742bbd16c84f42ae9c2e031e21dbca5959d4020c9e57044`,
Codex SHA256
`d8990e3ee7acfbc26f91265b12a1a83f0fee40d0e0f8f1f40a37d4ec21f499cf`
and companion SHA256
`416721e33af8822041dc650793512b3e58d43e0be4f3a5c6187eb4dfaad3148a`.
The adopted H1 source/lock and harness source files are included in the packet.
Inherited provider credentials, proxy inputs and loader instrumentation are refused.

## Preflight, approval and execution

Run `GUL_LIVE_REQUEST=/absolute/private/request.json make test-live` inside
the prepared private environment. Review the printed argv, environment, image,
contract, harness, effects and cleanup packet. Master must separately approve
that exact operation before execution. On 2026-11-08, Master approved the
prepared T3 accountless Gate B and delegated harness corrections and retries
within the same isolation, effects and cleanup. CO retains each fresh packet
under that bounded delegation. Unknown accepted operations are recovered by
identity within their original test case; live or unknown owned processes prevent
another attempt. A failed disposable case may instead be abandoned after its
processes are explicitly stopped and their absence is verified. Preserve that
case's state and failure evidence, record the operator stop separately from
normal Close, and use new private roots for any retry. A stale writer in the
preserved failed case is not authority to reuse that workspace or replay work. Replacement H3
selection and effects outside that scope retain their separate approval.
Master approved the TASK-093 replacement on 2026-11-08, then selected the
TASK-094 correction above on 2026-11-09 after its reply and immutable inputs
were verified. The same T3 execution envelope continues. Both earlier H3 images
and their failures remain historical; producer qualification does not pass
Gul Gate B.

After applicable approval, the Coordinator supplies the packet's approval_sha256 as
`GUL_LIVE_APPROVAL_SHA256` and sets `GUL_LIVE_EXECUTE=1` for the same request.
After approval, the driver reads an exclusive 0600 copy of the exact approved
request bytes and verifies their SHA256 before using paths or HOME. Driver-only
approval handshake variables are removed from the Gul child environment.
Changing an input requires a fresh packet and applicable approval. These
environment variables are an execution interlock, not independent authority.

The driver launches the actual development Gul command. Gul owns the H3
gateway and uses generated public local-gRPC; the driver uses generated Gul
HTTPS clients with real cookies, Origin and CSRF guards. The loopback servers
supply Responses/MCP framing to the actual pinned Codex app-server. They are
not a fake app-server and establish no model cognition or real-account claim.

After the first Gul creation, a separate read-only generated-public-v2
GetOrchestratedSession oracle checks the actual accepted Policy name and Primary
Run/workspace binding. It uses only the existing carrier and Gul-owned Unix
socket. This producer observation is recorded separately from functional Gul
HTTPS evidence; it performs no attach, binding, lease or generation operation.

The functional path creates a modern session and first WRITE, resolves a
native typed decision and protected MCP input, observes that Turn's final
answer before the explicit next instruction, and checks a second writer's
definitive refusal, original-key status and permitted exact retry. Writable
StartRun refuses a competing writer before allocating a second Session. The
harness retains that creation identity and retries it only when the public
original-key status permits replay. The current fixed H3 classifies this writer
refusal as terminal; CHECK_STATUS must preserve the original rejected identity
without retry. After observing the first Session Closed, the driver creates a
distinct Session for restart, draft and reconnect checks, with one initial send.

The permitted replay case uses a separate Submit operation. The Gul image is
built with native_gate_b on macOS without release. An admitted private spec binds
the exact H3 digest, workspace, approval packet and one fixed message digest.
After normal carrier validation, the first matching Submit fails before being
forwarded. The one-shot receipt retains only Run/key and normalized request hash;
RPC context and the contract-authorized fresh revision precondition are excluded.
A changed key or immutable material is refused. Normal and release images compile
a no-op instead. Actual H3 LookupOperation responses are retained privately; the
driver requires complete original-key Absent evidence with a fence and public
replay eligibility before explicitly replaying. Accepted replay must retain one
attempt/Turn and produce one WRITE effect. The duplicate public replay returns
that same accepted identity. No provider refusal or lookup proof is synthesized.

This evidence is Gul test-build induced pre-forward transport loss / fixed H3 /
actual Codex / scripted Responses. It proves neither a lost accepted
acknowledgement nor a native retryable provider refusal; those retain their
separate fixture and later fault-campaign coverage. Any failed mandatory case
keeps functional_complete false and the driver exit nonzero.
A typed local state-conflict refresh may resend the same immutable Submit
request at most twice; unknown transport results never authorize that resend.
Close retries require a definitive rejection, a fresh public consent context
and a new recorded consent ID; unknown Close results retain the original ID. It checks
one effect per WRITE, consented whole-session close, owned Gul/gateway restart,
draft retention and public event reconnect.

Every failure remains a failure. No native pass follows from build, preflight,
provider-owned receipts or the offline fixture. Native callbacks, refusal
conditions and actual process settlement remain unverified until this gate runs.

## Evidence and cleanup

Public protobuf responses go to a private JSONL file outside Gul data.
Protected answer values are not recorded in that file or reflected by MCP.
The driver checks protected-value, encoded-value and digest canaries in Gul
persistence after stopping it. Ordinary content and provider carrier credentials
have separate allowed stores; the provider home is not misclassified as Gul
attempt metadata.

Failure cleanup attempts consented public close of every created session.
The driver stops and waits for its own Gul child; the harness then uses the
ordinary CLI to stop only its private named observer caller-qualified Profile server,
using the same confirmed key that was approved for startup. It then requires
public Run listing to show every Run closed and writer authority none. Public
runtime inspection must identify exactly the idle Primary Profile server and
drainer under this private HOME and the accepted Profile key. An additional
exactly owned worker of a closed Run may settle naturally for at most 15 seconds,
without any signal. Unknown, foreign or preexisting extras fail immediately.
After settlement, public Run identities, closed states, writer release and the
Profile key are rechecked before fixture termination. Kernel UID, PID,
process group, birth and full pinned argv/image checks precede one SIGTERM to
the server. Five bounded PID/group absence samples must cover both processes;
there is no escalation. The private receipt records normal Profile stop as false,
explicit fixture termination and preserved durable state that will never be
reused. This infrastructure step cannot replace failed or unknown product Close.
Physical process absence is checked separately from logical session close; preexisting processes
using a borrowed image are excluded only while both their PID and recorded
start time match the pre-execution census. A reused PID remains a new candidate. Unknown processes
are reported and never killed by a broad pattern. Failed or incomplete cleanup
prevents a pass. Retain failed diagnostics until inspected. After verified settlement, the
Coordinator retains the required public receipts and hash inventory and removes
only this run's private runtime state. Borrowed images, personal data and
unrelated platform temporary entries are never removed. Shared temporary additions remain
unattributed observations; their presence alone proves neither a write by this
run nor failed cleanup of its owned processes. OS-managed logging and
unobserved temporary activity are not claimed to be absent.

The original replacement-image attempt stopped on uncertain Run Close and
snapshot conflicts. Its private state remains preserved as failed-case evidence. The candidate now retains a stable per-digest
executable image separately from each gateway's socket/cwd/TMPDIR directory,
validates source and cache on every start, and publishes only complete verified
images without replacing existing files. Stale sockets retain both owner and
image. Strict ownership, full-digest, single-link and PID-birth checks remain.
The runtime root's 128-entry cap includes retained image directories; interrupted
copies and provider temporary files have no automatic collection.

The current original release is still `prepared`. Public orphan cleanup skips
its `owned` processes; same-Run recovery requires the original live worker
identity and retirement-scope capture, which the missing executable prevents.
No mutation of that proposed recovery path was dispatched. The prospective
image fix cannot repair the old inode. Original05's four processes were subsequently stopped by an explicit operator
action. A fresh PID/group census confirmed their absence. Its failed state and
original writer record remain preserved; this is not a normal Close or logical
release. A retry uses a new private root and the verified image-lifetime fix. Once consumers
are settled, this gate still requires cleanup of its entire owned private
runtime root, including retained images.
