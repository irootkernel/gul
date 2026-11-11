# Actual Gul native Gate B

This opt-in harness is separate from `make test` and `make test-ui`.
Its Python preflight reads inputs and prints a concrete effect packet. It starts
no gateway, native app-server or child process. Earlier failed attempts include
provider admission, environment capture and aggregate-launch failures. Their
original inputs and failures remain retained.

E16-T3 completed its bounded scripted native campaign; its canonical results
and limits are recorded in the implementation memo. E16-T4's expanded M2 campaign
is still unqualified. Primary successor Profile stop is unavailable through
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
GOTOOLCHAIN=local go build -tags native_gate_b -o /absolute/private/runner/images/gate-b-driver ./test/native/driver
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
- `h3_commit`: `d40303b4df3a95acf3ba2758e54a46d6d2838e40`
- `cases`, in order: `create-first-write`, `typed-decision`,
  `protected-input`, `final-next`, `refusal-lookup-retry`,
  `consented-close`, `gateway-restart`, `event-reconnect`

The supplied images must match H3 SHA256
`e676dabc8b6ea2703cdf21003bddf572a5d18be48d53a923525df0bd3b1ead1d`,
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
were verified. Master selected the d40303b PID-generation correction on 2026-11-11 after
receiving the separate H3 handoff and resumed the same bounded execution.
The same T3 execution envelope continues. Earlier H3 images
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

## E16-T4 M2 campaign

`make test-live-m2` reads `GUL_M2_LIVE_REQUEST` and prints the
`gul.native-m2-effect-packet/v1` preflight packet. Execution needs
`GUL_LIVE_EXECUTE=1` and `GUL_LIVE_APPROVAL_SHA256` matching that
packet after operation-time approval. Build both Gul-owned executables with
`native_gate_b`, without `release`.

The closed `gul.native-m2-request/v1` request adds the following inputs to
the original Gate B boundaries:

- `secondary_handoff` binds TASK-093 source
  `9c9b9de96624c31b74f77f91d5843c2227c85da5` and binary SHA256
  `e4a760cbb0bddd198a00ef8541b651a985b0b8c1c615c357c841847ce278c061`
  to separate private roots. Gul's production admission remains fixed to H3.
- `legacy_seed` binds the published v0.1.3 source
  `07dc31331d03aae9ed7c0c862a0cbe8a5184024e`, executable SHA256
  `8154564ffaa3014bef235aed6a8cc0da017cdc1501267fa9c85aa927227bc824`,
  prepared-input manifest and seed recipe. Authorized seeding produces the
  actual Run/controller IDs and an output receipt. Preflight requires no
  preaccepted Run IDs. The optional release archive has its own pinned digest.
- `pool_workspaces` supplies ten distinct private directories under
  `run_root`. Authorized preparation initializes primary and pool roots,
  captures the primary Profile once and binds each actual Workspace ID.
  Provisioning contains exactly thirteen writable entries: primary, ten pool,
  secondary and legacy. Secondary initialization uses TASK-093's image and
  its own HOME. Legacy capture preserves the v0.1.3 ledger until Case 5.
  Execution checks those IDs and HOME-specific Profile bindings before launch.
- `isolated_profile_server_keys` binds primary and observer caller-qualified
  Profile keys for each secondary/legacy HOME, captured with the same qualified
  helper as the primary HOME. Policy validation needs its observer server
  running under that qualified key; the ordinary status key selects a different
  launch contract. Existing compiled policies are reused only when the policy,
  role captures and snapshot digest match the approved validation result.
  Observer cleanup uses the confirmed qualified key. Primary successor cleanup
  uses public Run closure and the identity-checked fixture termination above,
  with the exact direct gateway image for secondary/legacy drainers.
- `browser_runtime` binds Python, Node, Playwright CLI and Chrome by canonical
  physical path, version and SHA256. Missing identities or digest drift fail
  preflight. Browser authentication uses three actual sessions and private
  storage-state files; credentials never enter CLI arguments.
- `workload` fixes ten active sessions, three authenticated browser contexts,
  six provider streams, warmup followed by at least 600 measured seconds, and
  500 synthetic CLOSED Gul-cache rows in the same SQLite database. Those rows
  create no provider Runs. Warm GetRun/Profile p95 is at most 50 ms and aggregate
  p95 at most 100 ms. The Profile figure comes from a separate direct
  public-RPC probe with 20 warmup calls and 200 measured calls over about
  400 seconds. Its receipt identifies that source separately from Gul's
  in-process GetRun/aggregate telemetry.

The workload explicitly authors the supported v0.1.4 operator pool configuration
in the initialized private HOME before admission. Its dedicated-generation cap
is ten; the default is eight. The effect packet binds the configuration and an
existing differing operator choice is refused without overwrite. Read-only K
remains one, the sixth-generation warning remains six, and the default native
subagent policy remains disabled; explicit qualified Run policy is unchanged.

The cases exercise first-write approval, accepted-response loss and same-key
lookup, worker loss and permitted recovery, busy/idle build handoff, retained
v0.1.3 reads beside modern creation, and at least 250 actual turns with 500
conversation items before a partial-history fault. Each completed Turn projects
one user and one final assistant item; model output fragments do not add rows.
The fault is armed before a new Turn so provider reads cannot be bypassed by a
cached conversation page. The final case measures the active pool,
browser paint and bounded actor reads. The busy-build check requires a typed
`RECOVERY_REQUIRED` for the original Run observed busy, followed by successful
quiescent `RecoverRun` and retained receipts. Public error details omit the
private refusal reason; the error alone does not prove that reason.

The response-loss seam records the actual outgoing request before forwarding.
After native Responses handoff, the harness terminates the identity-verified
owned H3 gateway. If its accepted response arrived first, a test-only shim
withholds that response until termination. Qualification requires Gul Unknown
followed by an accepted authoritative lookup for the original Run, key and
Turn. An Absent lookup followed by replay does not satisfy this case.

The browser receives persisted Gul-to-provider Run bindings. Paint samples use
double requestAnimationFrame observations and measured monotonic clock brackets
for the same event; missing or inconclusive stages block passage. Approval
samples require a new Interaction ID mapped between the public reference and
provider ID, the accepted raw Turn in the committed snapshot, and a mapped paint
lower bound after that commit. The DOM token binds the approval to its emitted
stage. Clock brackets use the anonymous CLI context\'s Node request client and
browser performance clock inside one command, under the unchanged product CSP. Browser teardown
closes contexts and the CLI, then checks five physical-absence samples without
sending signals. Query and
returned-value counters do not measure physical disk I/O. Desktop emulation
does not qualify the physical iPhone path.

Write fixtures request an explicit bounded workspace permission before the
once-only shell command. The permission reason carries the event token.
Its emission owns the approval timestamp; the subsequent command does not
replace that timestamp. Worker faults target the cached pinned Dolgorae
`__worker` process. A missing worker receipt stops later workspace mutations.
The build-handoff hold uses a read Turn and waits for IDLE with no active Turn
or Writer before named recovery.

Direct provider Close uses one dispatch, a separate 90-second client over the
same checked transport, and a 120-second overall bound. A lost acknowledgement
leads only to GetRun observations. Passage requires the same Run to be CLOSED
with no active Turn and no Writer.

The explicit `-worker-recovery` mode reuses Case 3 alone with the closed base
request, `M2Transport` and an identity-bound process registry. Build the driver
with `-tags native_gate_b`; the mode refuses an untagged driver before runtime
effects. Its effect packet must select Case 3, bind the exact driver/request,
include the owned-worker SIGTERM and permitted original-Run settlement, and
carry the same approval hash to the transport and driver. Start the qualified
observer through its checked key before policy setup. Use the base single-root
process census for final absence checks; the full M2 census requires secondary
and legacy roots. This mode reports functional settlement and cleanup separately
and never reports full M2 passage.

The `-build-handoff` mode runs existing Case 4 alone with a `native_gate_b`
driver. It verifies the selected old/current images and uses fresh secondary
HOME/workspace bindings prepared by the public CLI. Its scoped packet binds
busy refusal, safe-idle named recovery, retained original operation receipts,
consented Close and separate owned-process cleanup. It starts neither Gul nor
the history or pool campaigns. A failed handoff remains evidence-needed and
keeps its original namespace for supported settlement.

The `-legacy-mixed` mode selects existing Case 5 with fresh main and legacy
roots. Prepare genuine published-v0.1.3 seed records through the existing seed
helper before current-image capture; retain their original carriers. The scoped
packet binds the selected Gul/H3/driver images and separate per-HOME observers
and Operators. Provider compatibility/listing proof is recorded before later
Close or Gul checks. The driver then exercises actual Gul create, final response,
listing and consented Close. Close seeded legacy Runs with the original carrier
before guarded fixture teardown and separate five-sample physical cleanup.

For Case 4, prepare the secondary configuration as READ_ONLY and load it in that
mode. The configuration digest must include H1's canonical `read_only` value;
primary/pool/legacy writable configurations retain `canonical_workspace_write`.
The driver rejects a writable secondary before StartRun. After a cross-build
handoff, choose each idle fixture's verified original executable for teardown;
its drainer may still belong to the old build even though the Run recovered.

The explicit driver mode `-m2-independent` runs only Cases 6 and 7;
`-m2-independent-history` selects Case 6 and `-m2-independent-pool` selects
Case 7. `-m2-independent-history-fault` runs only the partial-history fault
and live-progress checks in a new short Session. It calls the same fault checks
as full Case 6 and does not establish large-history or same-Session S10 proof.
Previously verified paging evidence may be reused only with its original image
identity and an assessment of changed code paths. These modes use
an empty Gul database and the approved secondary HOME after public closure,
Writer release and physical cleanup have been verified for that HOME. Retain
its prior directory by rename before recreating the same path; preserve the
original primary HOME, database, failed Run and preexisting processes. Rebuild
qualified captures and pool provisioning, and verify shared portable Workspace
files remain unchanged. The parent request digest binds the unchanged provider
images, Workspace allowlist and workload. Corrected Gul and driver images may
be bound by their actual digests; a changed Gul image must reside in an
`images-*` directory directly under the approved run root. Foreground measurement
inputs are retained before clock analysis so analysis can be repeated without
rerunning the workload. Clock samples retain the three original timestamps;
derived calibration fields are not passed back into the strict raw validator.
The causal join may corroborate an earlier pending-RPC Interaction identity
with a later exact Run/Interaction watch identity. Ambiguous Turn bindings are
rejected. The RPC keeps its own response-completion timestamp; a recorded exact
watch receive remains valid. Original telemetry and failed receipts are retained
when correcting an analysis. The subset result never establishes
a whole M2 pass or settlement of the original failure. Cleanup owns only the
subset's new processes and preserves the baseline. Pool permission fixtures bind
their write scope to the selected pool index. Browser preparation approves only
the current fixture card's requested permissions and preserves its revision,
Turn and generation fences. Actual answer and approval UI checks run before
the long measurement window; they do not count as measured paint samples.
Foreground checks bring the target tab forward. Approval observation includes
the button's `disabled` attribute so activation after card insertion is seen.
The production UI uses binary Connect responses. The harness reads new Turns
and same-card attempt outcomes through the protected JSON read APIs instead
of decoding those UI responses as JSON. It excludes prior Turn and attempt IDs;
Unknown outcomes use only status checks against the original operation, without
replaying Submit or protected permission answers. API fixture sends refresh
eligibility after saving the Draft and stop without Submit if the refresh bound
expires. After a lost Submit response, the harness finds the one persisted
attempt matching its original client key and Session, then checks that operation's
status without replay. An error without such a retained identity remains a failure.

The bounded `-m2-resume-history` mode retains an interrupted independent
history database and Session. It verifies the parent request, recovery-driver
digest and original event digest, requires a contiguous accepted Turn sequence
ending in one Unknown Submit, and checks that original operation without replay.
It continues the remaining Turns and unchanged pagination/fault checks in a new
exclusive event file. Unknown Submit responses during subsequent scripted Turns
also use bounded status checks against the original identity before continuing.
A different operation identity or an unresolved outcome stops the campaign.

The explicit driver mode `-m2-settle` checks the original retained request,
approval and input images. CO records the recovery driver's exact identity
within the approved operation window before invocation. It logs in to the
existing isolated Gul account, checks the original Unknown Submit, skips
already-closed Sessions and observes or follows permitted recovery for an
existing Close. It creates no Session or Turn and never replays Submit.
Its receipt reports settlement; the campaign retains its original failure.
A blocked provider snapshot leaves logical closure unproven and keeps the
primary fixture termination guard in force.

Fault signals recheck UID, PID, PGID, birth, full argv and executable SHA256.
Cleanup records logical settlement, owned infrastructure teardown and five
consecutive physical-absence samples separately. Private JSON receipts publish
by replacement after encoding completes. The original failed native attempts
and their narrower outcomes remain historical evidence.
