export const libraryViewPath = "/cockpit/library/view";
export const libraryLogicalPrefix = "/cockpit/library/route/";

export function libraryId(value: unknown): value is string {
  return typeof value === "string" && /^[A-Za-z0-9_-]{1,128}$/.test(value);
}

export function libraryPage(value: unknown): value is string {
  return typeof value === "string" && value.length <= 4096 && !/[\x00-\x1f\x7f\\]/.test(value) &&
    value.split("/").every(segment => segment && segment !== "." && segment !== "..");
}

export type LibraryLocation = {page: string; query: string; fragment: string};
export type LibrarySelection = LibraryLocation & {document: string; version: string; workspace: string};
export function librarySelection(search: string, hash = ""): LibrarySelection | undefined {
  const p = new URLSearchParams(search);
  for (const key of ["document_id", "version_id", "page", "page_query", "page_fragment", "workspace"]) {
    if (p.getAll(key).length > 1) return undefined;
  }
  const document = p.get("document_id"), version = p.get("version_id"), page = p.get("page");
  const query = p.get("page_query") ?? "", fragment = p.get("page_fragment") ?? hash.slice(1), workspace = p.get("workspace") ?? "";
  if (!libraryId(document) || !libraryId(version) || !libraryPage(page) || !pagePart(query) || !pagePart(fragment)) return undefined;
  return {document, version, page, query, fragment, workspace};
}

export function pagePart(value: unknown): value is string {
  return typeof value === "string" && value.length <= 4096 && !/[\x00-\x1f\x7f]/.test(value);
}

export function libraryViewURL(selection: LibrarySelection) {
  const p = new URLSearchParams({document_id: selection.document, version_id: selection.version, page: selection.page});
  if (selection.workspace) p.set("workspace", selection.workspace);
  if (selection.query) p.set("page_query", selection.query);
  if (selection.fragment) p.set("page_fragment", selection.fragment);
  return libraryViewPath + "?" + p.toString();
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

  const area = cockpitAreas.find(value => pathname === `/cockpit/${value}`);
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
