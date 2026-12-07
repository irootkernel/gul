import {create} from "@bufbuild/protobuf";
import {Code, ConnectError} from "@connectrpc/connect";
import {SettingsSnapshotSchema, SettingsHealthSchema, SettingsHealthCode, ListProfilesResponseSchema, ListWorkspacesResponseSchema, ListWorkspaceRootsResponseSchema, BrowseWorkspaceResponseSchema, WorkspaceResponseSchema, RemoveWorkspaceResponseSchema, HostFileKind, AdoptControllerResponseSchema, ListToolsResponseSchema, ToolRegistrationSchema, type ToolRegistration, type WorkspaceDetails} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "../src/read-clients";

// Constructed browser evidence only. Server-side credential/CAS/private-file
// authorization is verified separately through the real authenticated Go routes.
export function createSettingsFixture({desktop = false, firstRun = false, optionalSetup}: {desktop?: boolean; firstRun?: boolean; optionalSetup?: string | null} = {}) {
  const state = {dolgoraeEnabled: !optionalSetup, dolgoraeAutoStart: true, toolsOffline: false, toolsFail: false, failNextGet: false, toolWrites: 0, registeredTools: {} as Record<string, ToolRegistration>, revision: 1n, desktop, nativeFilePicker: desktop, setupComplete: !firstRun, provisioning: true, tailnetSaved: firstRun ? "" : "gul-mac.example.ts.net:443", tailnetEffective: firstRun ? "" : "gul-mac.example.ts.net:443", captureMatches: true, conflictNext: false, stale: false, busyWorkspace: false, adoption: "success", calls: {save: 0, native: 0, import: 0, complete: 0, register: 0, remove: 0, adopt: 0, get: 0}, defaults: {profile: "codex-app", model: "gpt-5", effort: "medium", role: firstRun ? "" : "general", policy: firstRun ? "" : "interactive", enterToSend: true, theme: "system"}, workspaces: firstRun ? [] as WorkspaceDetails[] : [createWorkspace("workspace", "검증 작업 폴더")]};
  function createWorkspace(id: string, name: string) {return create(WorkspaceResponseSchema, {workspace: {workspaceId: id, displayName: name}}).workspace!;}
  if (optionalSetup === "hidden") {
    state.workspaces.push({...createWorkspace("hidden-workspace", "숨긴 검증 폴더"), hidden: true});
  }
  if (optionalSetup === "disabled-tool" || optionalSetup === "tool") {
    state.registeredTools.haeryong = create(ToolRegistrationSchema, {
      toolId: "haeryong", enabled: optionalSetup === "tool",
    });
  }
  const restartRequired = () => state.tailnetSaved !== state.tailnetEffective;
  const health = () => create(SettingsHealthSchema, {
    code: !state.dolgoraeEnabled ? SettingsHealthCode.DISABLED
      : restartRequired() ? SettingsHealthCode.RESTART_REQUIRED
      : state.toolsOffline ? SettingsHealthCode.OFFLINE
      : state.workspaces.length ? SettingsHealthCode.READY : SettingsHealthCode.SETUP_REQUIRED,
    providerVersion: state.dolgoraeEnabled ? "0.2.0" : "", profilesStale: state.stale, connectionConfigured: Boolean(state.tailnetEffective),
  });
  const host = (tailnetHost: string) => ({
    port: 17424, tailnetHost, dolgoraeExecutable: "/fixture/bin/dolgorae",
    dolgoraeEnabled: state.dolgoraeEnabled, dolgoraeAutoStart: state.dolgoraeAutoStart,
  });
  const snapshot = () => create(SettingsSnapshotSchema, {
    revision: state.revision, defaults: state.defaults, resolvedDefaults: state.defaults, desktop: state.desktop,
    nativeFilePickerAvailable: state.nativeFilePicker, controllerAdoptionAvailable: state.desktop && state.nativeFilePicker,
    setupComplete: state.setupComplete, provisioningAvailable: state.provisioning, restartRequired: restartRequired(), health: health(),
    connectionUrl: state.tailnetEffective ? new URL("https://" + state.tailnetEffective + "/").href : "",
    ...(state.desktop ? {savedHost: host(state.tailnetSaved), effectiveHost: host(state.tailnetEffective)} : {}),
  });
  function cas(revision: bigint | undefined) {
    if (state.conflictNext) {state.conflictNext = false;state.revision++;throw new ConnectError("changed", Code.Aborted);}
    if (revision !== state.revision) throw new ConnectError("changed", Code.Aborted);
  }
  function native() {if (!state.desktop) throw new ConnectError("native required", Code.PermissionDenied);}
  const observedTools: Record<string, string> = {};
  const toolSelections: {toolId: string | undefined; workspaceId: string | undefined}[] = [];
  const digest = {podway: ""};
  Object.assign(state, {observedTools, toolSelections, digest});
  const toolsSnapshot = (tool?: string, workspace?: string) => create(ListToolsResponseSchema, {
    desktop: state.desktop, revision: state.desktop ? state.revision : 0n,
    tools: [
      ...(state.desktop || state.dolgoraeEnabled ? [{toolId: "dolgorae", health: !state.dolgoraeEnabled ? "unavailable" : state.toolsOffline ? "stopped" : "compatible", builtIn: state.desktop}] : []),
      ...["podway", "haeryong", "sorage", "gaori"].filter(id => state.desktop || state.registeredTools[id]?.remote || id === "haeryong").map(toolId => {
        const registration = state.registeredTools[toolId];
        const observed = toolId === "podway" && digest.podway && registration?.pin?.value !== digest.podway ? digest.podway : "";
        return {toolId, health: observed ? "incompatible" : toolId === "podway" && digest.podway ? "compatible" :
          observedTools[`${toolId}:${workspace ?? ""}`] ?? observedTools[toolId] ??
            (registration ? "registered" : toolId === "haeryong" ? "absent" : "unregistered"),
          observedContractManifestDigest: state.desktop ? observed : "",
          ...(registration && state.desktop ? {registration} : {})};
      }),
    ].filter(row => !tool || row.toolId === tool),
  });
  const settings: ReadClients["settings"] = {
    async listTools({toolId, workspaceId}) {
      toolSelections.push({toolId, workspaceId});
      if (state.toolsFail) throw new ConnectError("fixture tool list failure", Code.Unavailable);
      return toolsSnapshot(toolId, workspaceId);
    },
    async saveTool(req) {
      native();
      cas(req.expectedRevision);
      if (!req.registration?.toolId) throw new ConnectError("invalid tool", Code.InvalidArgument);
      state.registeredTools[req.registration.toolId] = req.registration as ToolRegistration;
      if (["sorage", "gaori"].includes(req.registration.toolId)) observedTools[req.registration.toolId] = "compatible";
      state.toolWrites++;
      state.revision++;
      return toolsSnapshot();
    },
    async adoptController(req) {native();if (!req.confirmed || !req.sessionId) throw new ConnectError("invalid", Code.InvalidArgument);state.calls.adopt++;if(state.adoption==="cancel")throw new ConnectError("cancelled",Code.Canceled);if(state.adoption==="failure")throw new ConnectError("fixture verification refused",Code.FailedPrecondition);return create(AdoptControllerResponseSchema);},
    async get() {
      state.calls.get++;
      if (state.failNextGet) {
        state.failNextGet = false;
        throw new ConnectError("fixture Settings read failed", Code.Unavailable);
      }
      return snapshot();
    },
    async getHealth() {return health();},
    async retryProvider() {return health();},
    async listProfiles() {if (!state.dolgoraeEnabled) return create(ListProfilesResponseSchema);return create(ListProfilesResponseSchema, {stale: state.stale, profiles: [{name: "codex-app", runtimeVersion: "0.172.0", models: [{modelId: "gpt-5", isDefault: true, efforts: ["low", "medium", "high"]}]}]});},
    async update(req) {
      if (req.tailnetHost !== undefined || req.port !== undefined || req.dolgoraeEnabled !== undefined || req.dolgoraeAutoStart !== undefined) native();
      cas(req.expectedRevision);state.calls.save++;
      if (req.dolgoraeEnabled !== undefined) state.dolgoraeEnabled = req.dolgoraeEnabled;
      if (req.dolgoraeAutoStart !== undefined) state.dolgoraeAutoStart = req.dolgoraeAutoStart;
      for (const key of ["profile", "model", "effort", "role", "policy", "enterToSend", "theme"] as const) if (req[key] !== undefined) Object.assign(state.defaults, {[key]: req[key]});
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
