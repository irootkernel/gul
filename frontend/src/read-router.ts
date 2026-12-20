export const libraryViewPath = "/cockpit/library/view";
export const libraryLogicalPrefix = "/cockpit/library/route/";
const libraryResumeHash = "#gul-resume=1";

export function libraryId(value: unknown): value is string {
  return typeof value === "string" && /^[A-Za-z0-9_-]{1,128}$/.test(value);
}

export function libraryPage(value: unknown): value is string {
  return typeof value === "string" && value.length <= 4096 && !/[\x00-\x1f\x7f\\]/.test(value) &&
    value.split("/").every(segment => segment && segment !== "." && segment !== "..");
}

export type LibraryLocation = {page: string; query: string; fragment: string; region?: string};
export type LibrarySelection = LibraryLocation & {document: string; version: string; workspace: string; resume?: true};
export type LibraryDraftSelection = LibraryLocation & {draftId: string; workspace: string};

export function librarySelectionHash(selection?: Pick<LibrarySelection, "region" | "resume">) {
  if (selection?.resume) return libraryResumeHash;
  return selection?.region ? "#region=" + selection.region : "";
}

export function librarySelection(search: string, hash = ""): LibrarySelection | undefined {
  const p = new URLSearchParams(search);
  for (const key of ["document_id", "version_id", "page", "page_query", "page_fragment", "workspace"]) {
    if (p.getAll(key).length > 1) return undefined;
  }
  const document = p.get("document_id"), version = p.get("version_id"), page = p.get("page");
  const resume = hash === libraryResumeHash;
  const region = consoleRegion(hash);
  const query = p.get("page_query") ?? "", fragment = p.get("page_fragment") ?? (region || resume ? "" : hash.slice(1)), workspace = p.get("workspace") ?? "";
  if ([...p.keys()].some(key => !["document_id","version_id","page","page_query","page_fragment","workspace"].includes(key)) ||
      !libraryId(document) || !libraryId(version) || page !== null && !consolePage(page) || !consolePageQuery(query) || !consoleFragment(fragment) ||
      workspace !== "" && (!libraryId(workspace) || !k2Id(document) || !k2Id(version))) return undefined;
  return {document, version, page: page ?? "", query, fragment, workspace, ...(region ? {region} : {}), ...(resume ? {resume: true} : {})};
}

export function libraryDraftSelection(search: string, hash = ""): LibraryDraftSelection | undefined {
  const p = new URLSearchParams(search);
  for (const key of ["draft_id", "page", "page_query", "page_fragment", "workspace"]) {
    if (p.getAll(key).length > 1) return undefined;
  }
  const draftId = p.get("draft_id"), page = p.get("page");
  const region = consoleRegion(hash);
  const query = p.get("page_query") ?? "", fragment = p.get("page_fragment") ?? (region ? "" : hash.slice(1)), workspace = p.get("workspace") ?? "";
  if ([...p.keys()].some(key => !["draft_id","page","page_query","page_fragment","workspace"].includes(key)) ||
      !k2Id(draftId) || page !== null && !consolePage(page) || !consolePageQuery(query) || !consoleFragment(fragment) ||
      workspace !== "" && !libraryId(workspace)) return undefined;
  return {draftId, page: page ?? "", query, fragment, workspace, ...(region ? {region} : {})};
}

export function libraryViewURL(selection: LibrarySelection | LibraryDraftSelection) {
  const p = "draftId" in selection
    ? new URLSearchParams({draft_id: selection.draftId})
    : new URLSearchParams({document_id: selection.document, version_id: selection.version});
  if (selection.page) p.set("page", selection.page);
  if (selection.workspace || typeof location !== "undefined" && location.protocol === "https:") p.set("workspace", selection.workspace);
  if (selection.query) p.set("page_query", selection.query);
  if (selection.fragment) p.set("page_fragment", selection.fragment);
  return libraryViewPath + "?" + p.toString() + ("resume" in selection ? librarySelectionHash(selection) : librarySelectionHash(selection.region ? {region: selection.region} : undefined));
}

export function preservedHistoryState(): Record<string, unknown> | null {
  if (typeof history === "undefined") return null;
  try {
    const state = history.state;
    if (state && typeof state === "object" && "gulLibraryDraftPending" in state) {
      return {gulLibraryDraftPending: (state as {gulLibraryDraftPending?: unknown}).gulLibraryDraftPending};
    }
  } catch {}
  return null;
}

export function k2Id(value: unknown): value is string {
  return typeof value === "string" && /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(value);
}

function locationToken(value: string, limit: number) {
  return value.length <= limit && /^[A-Za-z0-9._-]+$/.test(value) && value !== "." && value !== "..";
}

export function consolePage(value: unknown): value is string {
  if (!libraryPage(value) || /[:%?#~\p{Cc}]/u.test(value) || new TextEncoder().encode(value).length > 4096) return false;
  try { encodeURIComponent(value); return true; } catch { return false; }
}

export function consolePageQuery(value: unknown): value is string {
  if (value === "") return true;
  if (typeof value !== "string" || value.length > 1024) return false;
  const entries = value.split("&"), seen = new Set<string>();
  return entries.length <= 16 && entries.every(entry => {
    const [key, val, extra] = entry.split("=");
    if (!key || !["answer","chapter","from","mode","part"].includes(key) || !val || extra !== undefined ||
        !locationToken(val, 128) || seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

export function consoleFragment(value: unknown): value is string {
  return typeof value === "string" && (value === "" || locationToken(value, 128));
}

function consoleRegion(hash: string) {
  const token = hash.slice(8);
  return hash.startsWith("#region=") && locationToken(token,128) ? token : undefined;
}

export const libraryConsoleBase = (workspace = "") => "/cockpit/library" + (workspace ? "/w/" + workspace : "");
export const libraryLogicalRoute = (pick: LibrarySelection) => libraryLogicalPrefix +
  (pick.workspace ? "w/" + pick.workspace + "/" : "") + pick.document + "/" + pick.version;

type ConsoleDraftRoute = {workspace: string; draftId: string; page?: string};
type ConsoleRoute = {scope: string; url: string; reader?: Omit<LibrarySelection,"page"> & {page?: string}; draft?: ConsoleDraftRoute};
export function libraryConsoleRoute(input: {pathname: string; search: string; hash?: string}): ConsoleRoute | undefined {
  const match = /^\/cockpit\/library(?:\/w\/([a-zA-Z0-9_-]{1,128}))?(\/.*)?$/.exec(input.pathname);
  if (!match || match[2] === "/view" || match[2]?.startsWith("/route/")) return undefined;
  if (!match[1] && match[2]?.startsWith("/w/")) return undefined;
  const raw = new URLSearchParams(input.search);
  const initial = raw.get("workspace");
  if (!match[1] && initial !== null && (!libraryId(initial) || raw.getAll("workspace").length !== 1)) return undefined;
  const legacy = !match[1] && !match[2] && raw.getAll("workspace").length === 1 && libraryId(initial) ? initial : "";
  const scope = match[1] ?? legacy;
  const base = libraryConsoleBase(scope);
  const path = match[2] === "/" ? "" : match[2] ?? "";
  const root = {scope, url: base};
  const get = (key: string) => raw.getAll(key).length === 1 ? raw.get(key) : null;
  const parts = path.split("/");
  if (parts.length === 3 && parts[1] === "drafts" && k2Id(parts[2])) {
    const draftId = parts[2];
    const page = get("page");
    if (page !== null && !consolePage(page)) return root;
    const p = new URLSearchParams();
    if (page) p.set("page", page);
    const qs = p.size ? "?" + p.toString() : "";
    return {scope, url: base + "/drafts/" + draftId + qs, draft: {workspace: scope, draftId, ...(page ? {page} : {})}};
  }
  if (path === "/reader" || parts.length === 5 && parts[1] === "documents" && parts[3] === "versions") {
    const document = path === "/reader" ? get("document_id") : parts[2];
    const version = path === "/reader" ? get("version_id") : parts[4];
    if (!k2Id(document) || !k2Id(version)) return root;
    const page = get("page"), query = get("page_query") ?? "", fragment = get("page_fragment") ?? "";
    const region = consoleRegion(input.hash ?? "");
    const resume = input.hash === libraryResumeHash;
    if (page !== null && !consolePage(page) || !consolePageQuery(query) || !consoleFragment(fragment)) return root;
    const p = new URLSearchParams({document_id: document, version_id: version});
    if (page) p.set("page",page);
    if (query) p.set("page_query",query);
    if (fragment) p.set("page_fragment",fragment);
    const reader: NonNullable<ConsoleRoute["reader"]> = {workspace:scope,document,version,query,fragment,
      ...(page ? {page} : {}), ...(region ? {region} : {}), ...(resume ? {resume: true} : {})};
    return {scope,url:base+"/reader?"+p+librarySelectionHash(reader),reader};
  }
  const versions = parts.length === 4 && parts[1] === "documents" && k2Id(parts[2]) && parts[3] === "versions";
  if (versions || path === "/library" || path === "") {
    const query = new URLSearchParams();
    if (versions) {
      for (const key of ["from_version","to_version"]) {
        const value = get(key);
        if (k2Id(value)) query.set(key,value);
      }
    } else {
      const status = get("status");
      if (status === "unpublished" || status === "all") query.set("status", status);
      const project = get("project_id");
      if (k2Id(project)) query.set("project_id",project);
      for (const [key, allowed] of Object.entries({
        lifecycle: ["active","archived","all"], review:["unreviewed","reviewing","reviewed"], revisit:["true","false"],
        document_purpose:["plan","result_report","decision_request","investigation","explanation","unclassified"],
      })) {
        const value = get(key);
        if (value && allowed.includes(value)) query.set(key,value);
      }
    }
    return {scope,url:base+path+(query.size?"?"+query:"")};
  }
  if (["/projects", "/settings", "/maintenance", "/trash", "/wiki"].includes(path) ||
      parts[1] === "projects" && k2Id(parts[2]) && (parts.length === 3 || parts.length === 4 && parts[3] === "sources") ||
      parts.length === 4 && parts[1] === "maintenance" && parts[2] === "jobs" && k2Id(parts[3]) ||
      /^\/settings\/(general|connection|projects|ai|maintenance|storage|retention|backup|about)$/.test(path)) return {scope,url:base+path};
  return root;
}

export type LibraryCatalogStatus = "published" | "unpublished" | "all";
export type LibraryConsoleSection = "catalog" | "projects" | "maintenance" | "trash" | "wiki" | "reader" | "draft" | "versions" | "settings";

export function libraryConsoleSection(route: ConsoleRoute, base: string): LibraryConsoleSection {
  if (route.draft) return "draft";
  if (route.reader) return "reader";
  const path = (route.url.split("?")[0] ?? "").slice(base.length);
  if (path.startsWith("/projects")) return "projects";
  if (path.startsWith("/maintenance")) return "maintenance";
  if (path.startsWith("/trash")) return "trash";
  if (path.startsWith("/wiki")) return "wiki";
  if (path.startsWith("/settings")) return "settings";
  if (/^\/documents\/[^/]+\/versions$/.test(path)) return "versions";
  return "catalog";
}

export type SessionRouteTab = "conversation" | "changes" | "files" | "history" | "results";
export type WorkspaceRouteTab = "changes" | "files";
export const cockpitAreas = ["workflows", "checks", "reviews", "resources", "library", "handoffs-memos", "docs-sync", "usage"] as const;
export type CockpitArea = typeof cockpitAreas[number];

export type ReadRoute =
  | {kind: "inbox"}
  | {kind: "sessions"}
  | {kind: "roles"; workspaceId?: string; roleName?: string}
  | {kind: "workspaces"; workspaceId?: string; tab?: WorkspaceRouteTab; filePath?: string}
  | {kind: "new"; workspaceId?: string; roleName?: string}
  | {kind: "settings"; section?: string}
  | {kind: "cockpit"; area: CockpitArea; workspaceId?: string}
  | {kind: "session"; id: string; entry: string; tab?: SessionRouteTab; filePath?: string; resultId?: string}
  | {kind: "workspace-files"; workspaceId: string; filePath?: string};

function validId(raw: string): string | undefined {
  try {
    const id = decodeURIComponent(raw);
    if (!id || id.length > 256 || /[\x00-\x1f/]/.test(id)) return undefined;
    return id;
  } catch {
    return undefined;
  }
}

function validSection(raw: string): string | undefined {
  try {
    const section = decodeURIComponent(raw);
    if (!/^[a-z0-9-]{1,64}$/.test(section)) return undefined;
    return section;
  } catch {
    return undefined;
  }
}

function validRelativePath(rawSegments: string[]): string | undefined {
  if (!rawSegments.length) return "";
  const decoded: string[] = [];
  for (const segment of rawSegments) {
    if (!segment) return undefined;
    try {
      const value = decodeURIComponent(segment);
      if (!value || value === "." || value === ".." || /[\x00-\x1f/\\]/.test(value)) return undefined;
      decoded.push(value);
    } catch {
      return undefined;
    }
  }
  const joined = decoded.join("/");
  return joined.length <= 4096 ? joined : undefined;
}

function validRoleName(raw: string | null): string | undefined {
  if (!raw || !/^[a-z0-9][a-z0-9_-]{0,63}$/.test(raw)) return undefined;
  return raw;
}

export function readRoute(location: Pick<Location, "pathname" | "search">): ReadRoute {
  const pathname = location.pathname || "/";
  if (pathname === "/sessions") return {kind: "sessions"};
  if (pathname === "/roles") {
    const params = new URLSearchParams(location.search);
    const rawWs = params.get("workspace");
    const workspaceId = rawWs ? validId(rawWs) : undefined;
    const roleName = validRoleName(params.get("role"));
    return {kind: "roles", ...(workspaceId ? {workspaceId} : {}), ...(roleName ? {roleName} : {})};
  }
  if (pathname === "/workspaces") {
    const params = new URLSearchParams(location.search);
    const rawWs = params.get("workspace");
    const workspaceId = rawWs ? validId(rawWs) : undefined;
    const rawTab = params.get("tab");
    const tab: WorkspaceRouteTab | undefined = rawTab === "files" || rawTab === "changes" ? rawTab : undefined;
    return {kind: "workspaces", ...(workspaceId ? {workspaceId} : {}), ...(tab ? {tab} : {})};
  }
  if (pathname === "/new") {
    const params = new URLSearchParams(location.search);
    const rawWs = params.get("workspace");
    const workspaceId = rawWs ? validId(rawWs) : undefined;
    const roleName = validRoleName(params.get("role"));
    return {kind: "new", ...(workspaceId ? {workspaceId} : {}), ...(roleName ? {roleName} : {})};
  }
  if (pathname === "/settings") return {kind: "settings"};

  const console = libraryConsoleRoute(location);
  if (console) return {kind:"cockpit",area:"library",...(console.scope ? {workspaceId:console.scope} : {})};

  const area = cockpitAreas.find(value => value !== "library" && pathname === `/cockpit/${value}`);
  if (area) {
    const workspaceId = new URLSearchParams(location.search).get("workspace");
    if (workspaceId === null) return {kind: "cockpit", area};
    if (!workspaceId || workspaceId.length > 256 || /[\x00-\x1f/]/.test(workspaceId)) return {kind: "inbox"};
    return {kind: "cockpit", area, workspaceId};
  }

  const settingsMatch = /^\/settings\/([^/]+)$/.exec(pathname);
  if (settingsMatch?.[1]) {
    const section = validSection(settingsMatch[1]);
    return section ? {kind: "settings", section} : {kind: "inbox"};
  }

  const workspaceChangesMatch = /^\/w\/([^/]+)\/changes$/.exec(pathname);
  if (workspaceChangesMatch?.[1]) {
    const workspaceId = validId(workspaceChangesMatch[1]);
    return workspaceId ? {kind: "workspaces", workspaceId, tab: "changes"} : {kind: "inbox"};
  }

  const workspaceMatch = /^\/w\/([^/]+)\/files(?:\/(.*))?$/.exec(pathname);
  if (workspaceMatch?.[1]) {
    const workspaceId = validId(workspaceMatch[1]);
    if (!workspaceId) return {kind: "inbox"};
    const rest = workspaceMatch[2];
    if (rest === undefined || rest === "") return {kind: "workspace-files", workspaceId};
    const filePath = validRelativePath(rest.split("/"));
    return filePath !== undefined ? {kind: "workspace-files", workspaceId, ...(filePath ? {filePath} : {})} : {kind: "inbox"};
  }

  const sessionMatch = /^\/s\/([^/]+)(?:\/(.*))?$/.exec(pathname);
  if (sessionMatch?.[1]) {
    const id = validId(sessionMatch[1]);
    if (!id) return {kind: "inbox"};
    const rest = sessionMatch[2];
    if (rest === undefined || rest === "") {
      const entry = new URLSearchParams(location.search).get("entry") ?? "";
      return {kind: "session", id, entry: /^\d{1,20}$/.test(entry) ? entry : ""};
    }
    if (rest === "changes") return {kind: "session", id, entry: "", tab: "changes"};
    if (rest === "history") return {kind: "session", id, entry: "", tab: "history"};
    if (rest === "files") return {kind: "session", id, entry: "", tab: "files"};
    if (rest.startsWith("files/")) {
      const filePath = validRelativePath(rest.slice("files/".length).split("/"));
      return filePath !== undefined ? {kind: "session", id, entry: "", tab: "files", ...(filePath ? {filePath} : {})} : {kind: "inbox"};
    }
    if (rest === "results") return {kind: "session", id, entry: "", tab: "results"};
    if (rest.startsWith("results/")) {
      const restId = rest.slice("results/".length);
      if (restId.includes("/")) return {kind: "inbox"};
      const resultId = validId(restId);
      return resultId ? {kind: "session", id, entry: "", tab: "results", resultId} : {kind: "inbox"};
    }
    return {kind: "inbox"};
  }
  return {kind: "inbox"};
}

function encodePathSegments(filePath: string): string {
  return filePath.split("/").filter(Boolean).map(encodeURIComponent).join("/");
}

export function formatRoute(route: ReadRoute): string {
  switch (route.kind) {
    case "inbox": return "/";
    case "sessions": return "/sessions";
    case "roles": {
      const params = new URLSearchParams();
      if (route.workspaceId) params.set("workspace", route.workspaceId);
      if (route.roleName) params.set("role", route.roleName);
      const q = params.toString();
      return q ? `/roles?${q}` : "/roles";
    }
    case "workspaces": {
      if (route.workspaceId) {
        if (route.tab === "files") {
          const base = `/w/${encodeURIComponent(route.workspaceId)}/files`;
          return route.filePath ? `${base}/${encodePathSegments(route.filePath)}` : base;
        }
        return `/w/${encodeURIComponent(route.workspaceId)}/changes`;
      }
      return "/workspaces";
    }
    case "new": {
      const params = new URLSearchParams();
      if (route.workspaceId) params.set("workspace", route.workspaceId);
      if (route.roleName) params.set("role", route.roleName);
      const q = params.toString();
      return q ? `/new?${q}` : "/new";
    }
    case "settings": return route.section ? `/settings/${encodeURIComponent(route.section)}` : "/settings";
    case "cockpit": {
      if (route.area === "library") return libraryConsoleBase(route.workspaceId);
      const base = `/cockpit/${route.area}`;
      return route.workspaceId ? `${base}?workspace=${encodeURIComponent(route.workspaceId)}` : base;
    }
    case "workspace-files": {
      const base = `/w/${encodeURIComponent(route.workspaceId)}/files`;
      return route.filePath ? `${base}/${encodePathSegments(route.filePath)}` : base;
    }
    case "session": {
      const base = `/s/${encodeURIComponent(route.id)}`;
      if (route.tab === "changes") return `${base}/changes`;
      if (route.tab === "history") return `${base}/history`;
      if (route.tab === "files") return route.filePath ? `${base}/files/${encodePathSegments(route.filePath)}` : `${base}/files`;
      if (route.tab === "results") return route.resultId ? `${base}/results/${encodeURIComponent(route.resultId)}` : `${base}/results`;
      return route.entry ? `${base}?entry=${encodeURIComponent(route.entry)}` : base;
    }
  }
}
