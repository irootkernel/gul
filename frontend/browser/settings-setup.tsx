import {create} from "@bufbuild/protobuf";
import {Code, ConnectError, type Transport} from "@connectrpc/connect";
import {createRoot} from "react-dom/client";
import {AuthenticatedApp} from "../src/auth-app";
import type {AuthClient} from "../src/auth-client";
import {validSetupPassword, LocalSetupFailure} from "../src/first-run-setup";
import {consumeNativeBootstrap, consumeNativeDesktopCredential} from "../src/native-bootstrap";
import {ReadApp} from "../src/read-app";
import {createReadClients} from "../src/read-clients";
import {BrowserSessionSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {ListSessionsResponseSchema, CreateSessionResponseSchema, GetCreationOptionsResponseSchema, GetSessionResponseSchema, ListConversationResponseSchema, SessionSummarySchema, SessionMode, SessionState, Health, AttemptStatus, FocusResponseSchema, WatchResponseSchema, DeltaKind, CreationAttemptSummarySchema, RecoverCreationResponseSchema, AttemptSubstate, type WatchResponse} from "../../api/generated/ts/gul/v2/gul_pb";
import {createSettingsFixture} from "./settings-fixture";
import {fileCalls, readFilesFixture} from "./read-files-fixture";
import "../src/styles.css";

const params = new URLSearchParams(location.search);
const remote = params.has("remote");
const firstRun = !remote && !params.has("configured");
const optionalSetup = params.get("optional-setup");
const liveOptOut = params.has("live-opt-out");
// Fixture-only issuer at the same native-bootstrap seam; no production credential.
if (!remote) window.__GUL_NATIVE_BOOTSTRAP__ = {setupCredential: "a".repeat(43), desktopCredential: "b".repeat(43)};
const setupCredential = consumeNativeBootstrap();
const desktopCredential = consumeNativeDesktopCredential();
const fixture = createSettingsFixture({desktop: Boolean(desktopCredential), firstRun, optionalSetup});
let configured = !firstRun || Boolean(optionalSetup);
let authenticated = configured;
let created: ReturnType<typeof create<typeof SessionSummarySchema>> | undefined;
const listeners = new Set<(value: boolean) => void>();
const profileCase = params.get("profiles");
const control = {settings: fixture.state, passwordSet: 0, login: 0, logout: 0, failNextLogout: false, create: 0, recover: 0, recoveredKey: "", unknownCreation: Boolean(profileCase), intent: undefined as unknown, profilesPending: profileCase === "pending", profilesFail: profileCase === "error", profilesCalls: 0, releaseProfiles: () => {}, sessionLists: 0, sessionReads: 0, conversationReads: 0, focuses: 0, fileCalls, setDolgoraeMode};
Object.assign(window, {fixtureSetup: control});
const session = () => create(BrowserSessionSchema, {accountConfigured: configured, authenticated, csrfToken: authenticated ? "c".repeat(43) : "", ...(authenticated ? {expiresAt: {seconds: BigInt(Math.floor(Date.now() / 1000) + 3600)}} : {})});
const auth: Omit<AuthClient, "stepUp"> = {
  localSetupAllowed: Boolean(setupCredential),
  async getSession() {return session();},
  async setup(password) {
    if (!setupCredential || configured || !validSetupPassword(password)) throw new LocalSetupFailure("denied");
    configured=true;control.passwordSet++;
  },
  async login(password) {
    if (!configured || !validSetupPassword(password)) throw new Error("fixture credentials");
    authenticated=true;control.login++;for(const listener of listeners)listener(true);
  },
  async logout() {authenticated=false;control.logout++;for(const listener of listeners)listener(false);if(control.failNextLogout){control.failNextLogout=false;throw new Error("fixture lost logout response");}},
  subscribe(listener) {listeners.add(listener);return()=>listeners.delete(listener);},
};
const transport = {unary: async () => {throw new ConnectError("unexpected fixture RPC",Code.Unimplemented);},stream: async () => {throw new ConnectError("unexpected fixture stream",Code.Unimplemented);}} as Transport;
const clients = createReadClients(transport);
clients.settings=fixture.settings;clients.workspaces=fixture.workspaces;
clients.files=readFilesFixture;
if (liveOptOut) {
  created = create(SessionSummarySchema, {
    sessionId: "d50-session", workspaceId: "workspace", name: "D50 session", driver: "codex-app",
    mode: SessionMode.CAN_EDIT, state: SessionState.ACTIVE, health: Health.READY,
  });
}
const listProfiles = clients.settings.listProfiles;
clients.settings.listProfiles = async (request, options) => {
  control.profilesCalls++;
  if (control.profilesPending) await new Promise<void>(resolve => {control.releaseProfiles = () => {control.profilesPending=false;resolve();};});
  if (control.profilesFail) throw new ConnectError("fixture profile read failed", Code.Unavailable);
  const result = await listProfiles(request, options);
  if (profileCase) {result.profiles[0]!.runtimeVersion="0.172.0";result.profiles[0]!.runtimeUnverified=true;}
  return result;
};
const retainedCreation = create(CreationAttemptSummarySchema, {clientAttemptId: "retained-original-key", workspaceId: "workspace-native", name: "복구할 기존 요청", mode: SessionMode.CAN_EDIT, status: AttemptStatus.UNKNOWN, substate: AttemptSubstate.NONE});
clients.sessions.recoverCreation = async req => {control.recover++;control.recoveredKey=req.clientAttemptId ?? "";return create(RecoverCreationResponseSchema, {creation: retainedCreation});};
clients.sessions.listSessions=async()=>{control.sessionLists++;return create(ListSessionsResponseSchema,{openCreations: control.unknownCreation ? [retainedCreation] : [], sessions:created?[created]:[],workspaces:fixture.state.workspaces.filter(w=>!w.hidden).map(w=>({workspaceId:w.workspaceId,displayName:w.displayName}))});};
const capturedOptions = [{profile: "codex-app", model: "gpt-5", effort: "medium"}];
const v2Drivers = [{driverId: "codex-app", cliVersion: "0.172.0", available: true, supportsEffort: true, supportsInteractiveApproval: true, models: [{modelId: "gpt-5", displayName: "GPT-5", isDefault: true, efforts: ["low", "medium", "high"]}]}];
clients.sessions.getCreationOptions = async req => {
  if (profileCase) {
    if (control.profilesPending) await new Promise<void>(resolve => {
      const prev = control.releaseProfiles;
      control.releaseProfiles = () => {prev(); control.profilesPending = false; resolve();};
    });
    if (control.profilesFail) throw new ConnectError("fixture driver options failed", Code.Unavailable);
  }
  const workspace = fixture.state.workspaces.find(w => w.workspaceId === req.workspaceId && !w.hidden);
  const supportedMode = req.mode === SessionMode.CAN_EDIT || req.mode === SessionMode.READ_ONLY;
  const prepared = workspace && supportedMode && fixture.state.provisioning && fixture.state.captureMatches;
  return create(GetCreationOptionsResponseSchema, {options: prepared ? capturedOptions : [], drivers: prepared ? v2Drivers : []});
};
clients.sessions.createSession=async req=>{
  if (!req.workspaceId || req.mode === undefined || !req.clientAttemptId)
    throw new ConnectError("invalid fixture creation", Code.InvalidArgument);
  const admitted = await clients.sessions.getCreationOptions({workspaceId: req.workspaceId, mode: req.mode});
  if (!admitted.drivers.some(d => d.driverId === (req.driver || req.expectedProfile) && d.available)) {
    throw new ConnectError("invalid fixture creation", Code.InvalidArgument);
  }
  control.create++;control.intent={...req};
  created=create(SessionSummarySchema,{sessionId:"created-session",workspaceId:req.workspaceId,name:req.name||"새 세션",driver:req.driver||"codex-app",mode:req.mode??SessionMode.CAN_EDIT,state:SessionState.IDLE,health:Health.READY,effectiveAccess:"workspace_write"});
  return create(CreateSessionResponseSchema,{session:created,creation:{clientAttemptId:req.clientAttemptId,status:AttemptStatus.ACCEPTED}});
};
clients.sessions.getSession=async()=>{control.sessionReads++;return create(GetSessionResponseSchema,{session:created,sendEligible:true});};
clients.conversation.listConversation=async()=>{control.conversationReads++;return create(ListConversationResponseSchema);};
clients.events.focus=async()=>{control.focuses++;return create(FocusResponseSchema,{});};

let sequence = 0n;
const frames: Array<WatchResponse | "reconnect"> = [];
let wake: (() => void) | undefined;
function setDolgoraeMode(enabled: boolean, event: "health" | "resync" | "reconnect") {
  fixture.state.dolgoraeEnabled = enabled;
  if (event === "reconnect") frames.push(event);
  else {
    sequence++;
    frames.push(create(WatchResponseSchema, {sequence, entityVersion: sequence, kind: event === "health" ? DeltaKind.HEALTH : DeltaKind.RESYNC}));
  }
  wake?.();
}
clients.events.watch=async function*(_,options){
  const signal = options?.signal;
  yield create(WatchResponseSchema,{kind:DeltaKind.HEARTBEAT});
  while (!signal?.aborted) {
    const next = frames.shift();
    if (next === "reconnect") return;
    if (next) yield next;
    else {
      await new Promise<void>(resolve => {
        wake = resolve;
        signal?.addEventListener("abort", wake, {once: true});
      });
      signal?.removeEventListener("abort", wake!);
      wake = undefined;
    }
  }
};
createRoot(document.getElementById("root")!).render(<AuthenticatedApp client={auth} locale="ko" logoutInContent>{signOut => <ReadApp clients={clients} onSignOut={signOut} />}</AuthenticatedApp>);
