import {create} from "@bufbuild/protobuf";
import {Code, ConnectError} from "@connectrpc/connect";
import {SettingsSnapshotSchema, SettingsHealthSchema, SettingsHealthCode, ListProfilesResponseSchema, ListWorkspacesResponseSchema, ListWorkspaceRootsResponseSchema, BrowseWorkspaceResponseSchema, WorkspaceResponseSchema, RemoveWorkspaceResponseSchema, HostFileKind, AdoptControllerResponseSchema, type WorkspaceDetails} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "../src/read-clients";

// Constructed browser evidence only. Server-side credential/CAS/private-file
// authorization is verified separately through the real authenticated Go routes.
export function createSettingsFixture({desktop = false, firstRun = false}: {desktop?: boolean; firstRun?: boolean} = {}) {
  const state = {revision: 1n, desktop, nativeFilePicker: desktop, setupComplete: !firstRun, provisioning: !firstRun, tailnetSaved: firstRun ? "" : "gul-mac.example.ts.net:443", tailnetEffective: firstRun ? "" : "gul-mac.example.ts.net:443", captureMatches: true, conflictNext: false, stale: false, busyWorkspace: false, adoption: "success", calls: {save: 0, native: 0, import: 0, complete: 0, register: 0, remove: 0, adopt: 0}, defaults: {profile: "default", model: "gpt-5", effort: "medium", role: firstRun ? "" : "general", policy: firstRun ? "" : "default", enterToSend: true}, workspaces: firstRun ? [] as WorkspaceDetails[] : [createWorkspace("workspace", "검증 작업 폴더")]};
  function createWorkspace(id: string, name: string) {return create(WorkspaceResponseSchema, {workspace: {workspaceId: id, displayName: name}}).workspace!;}
  const health = () => create(SettingsHealthSchema, {code: state.tailnetSaved !== state.tailnetEffective ? SettingsHealthCode.RESTART_REQUIRED : state.provisioning && state.captureMatches && state.workspaces.length ? SettingsHealthCode.READY : SettingsHealthCode.SETUP_REQUIRED, providerVersion: "0.1.4", profilesStale: state.stale, connectionConfigured: Boolean(state.tailnetEffective)});
  const snapshot = () => create(SettingsSnapshotSchema, {revision: state.revision, defaults: state.defaults, resolvedDefaults: state.defaults, desktop: state.desktop, nativeFilePickerAvailable: state.nativeFilePicker, controllerAdoptionAvailable: state.desktop && state.nativeFilePicker, setupComplete: state.setupComplete, provisioningAvailable: state.provisioning, connectionUrl: state.tailnetEffective ? new URL("https://" + state.tailnetEffective + "/").href : "", restartRequired: state.tailnetSaved !== state.tailnetEffective, health: health(), ...(state.desktop ? {savedHost: {port: 17424, tailnetHost: state.tailnetSaved, dolgoraeExecutable: "/fixture/bin/dolgorae"}, effectiveHost: {port: 17424, tailnetHost: state.tailnetEffective, dolgoraeExecutable: "/fixture/bin/dolgorae"}} : {})});
  function cas(revision: bigint | undefined) {
    if (state.conflictNext) {state.conflictNext = false;state.revision++;throw new ConnectError("changed", Code.Aborted);}
    if (revision !== state.revision) throw new ConnectError("changed", Code.Aborted);
  }
  function native() {if (!state.desktop) throw new ConnectError("native required", Code.PermissionDenied);}
  const settings: ReadClients["settings"] = {
    async adoptController(req) {native();if (!req.confirmed || !req.sessionId) throw new ConnectError("invalid", Code.InvalidArgument);state.calls.adopt++;if(state.adoption==="cancel")throw new ConnectError("cancelled",Code.Canceled);if(state.adoption==="failure")throw new ConnectError("fixture verification refused",Code.FailedPrecondition);return create(AdoptControllerResponseSchema);},
    async get() {return snapshot();},
    async getHealth() {return health();},
    async retryProvider() {return health();},
    async listProfiles() {return create(ListProfilesResponseSchema, {stale: state.stale, profiles: [{name: "default", runtimeVersion: "fixture", models: [{modelId: "gpt-5", isDefault: true, efforts: ["low", "medium", "high"]}]}]});},
    async update(req) {
      cas(req.expectedRevision);state.calls.save++;
      if (!state.desktop && (req.role !== undefined || req.policy !== undefined || req.tailnetHost !== undefined || req.port !== undefined)) throw new ConnectError("native required", Code.PermissionDenied);
      for (const key of ["profile", "model", "effort", "role", "policy", "enterToSend"] as const) if (req[key] !== undefined) Object.assign(state.defaults, {[key]: req[key]});
      if (req.tailnetHost !== undefined) state.tailnetSaved = req.tailnetHost.includes(":") ? req.tailnetHost : req.tailnetHost + ":443";
      state.revision++;return snapshot();
    },
    async chooseHostFile(req) {
      native();cas(req.expectedRevision);
      if (req.kind === HostFileKind.PROVISIONING) {state.calls.import++;state.provisioning=true;state.defaults.role="general";state.defaults.policy="default";}
      state.revision++;return snapshot();
    },
    async completeSetup(req) {
      native();cas(req.expectedRevision);
      if (!state.tailnetEffective || state.tailnetSaved !== state.tailnetEffective || !state.provisioning || !state.captureMatches || !state.workspaces.length) throw new ConnectError("setup required", Code.FailedPrecondition);
      state.calls.complete++;state.setupComplete=true;state.revision++;return snapshot();
    },
  };
  const workspaces: ReadClients["workspaces"] = {
    async list() {return create(ListWorkspacesResponseSchema, {workspaces: state.workspaces, nativePickerAvailable: state.desktop});},
    async listRoots() {return create(ListWorkspaceRootsResponseSchema, {roots: [{rootId: "approved-root", label: "승인된 개발 폴더"}]});},
    async browse(req) {
      if (req.rootId !== "approved-root" || ![".", "project"].includes(req.relativePath ?? ".")) throw new ConnectError("denied", Code.InvalidArgument);
      return create(BrowseWorkspaceResponseSchema, {directories: req.relativePath === "project" ? [] : [{name: "project", relativePath: "project"}]});
    },
    async register(req) {
      if (req.rootId !== "approved-root" || ![".", "project"].includes(req.relativePath ?? ".")) throw new ConnectError("denied", Code.InvalidArgument);
      state.calls.register++;const w=createWorkspace("workspace-project", "project");if (!state.workspaces.some(v => v.workspaceId === w.workspaceId)) state.workspaces.push(w);return create(WorkspaceResponseSchema, {workspace: w});
    },
    async registerFromNativePicker(req) {
      native();cas(req.expectedRevision);state.calls.native++;const w=createWorkspace("workspace-native", "Mac에서 고른 폴더");if (!state.workspaces.some(v => v.workspaceId===w.workspaceId)) state.workspaces.push(w);state.revision++;return create(WorkspaceResponseSchema, {workspace: w});
    },
    async update(req) {
      const w=state.workspaces.find(w=>w.workspaceId===req.workspaceId);if (!w) throw new ConnectError("missing",Code.NotFound);
      if(req.displayName!==undefined)w.displayName=req.displayName;if(req.hidden!==undefined)w.hidden=req.hidden;if(req.favorite!==undefined)w.favorite=req.favorite;return create(WorkspaceResponseSchema,{workspace:w});
    },
    async remove(req) {
      if(state.busyWorkspace)throw new ConnectError("unresolved",Code.FailedPrecondition);
      state.calls.remove++;state.workspaces=state.workspaces.filter(w=>w.workspaceId!==req.workspaceId);return create(RemoveWorkspaceResponseSchema,{});
    },
  };
  return {settings,workspaces,state};
}
