export type SessionRouteTab = "conversation" | "changes" | "files" | "history" | "results";

export type ReadRoute =
  | {kind: "inbox"}
  | {kind: "sessions"}
  | {kind: "new"}
  | {kind: "settings"; section?: string}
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

export function readRoute(location: Pick<Location, "pathname" | "search">): ReadRoute {
  const pathname = location.pathname || "/";
  if (pathname === "/sessions") return {kind: "sessions"};
  if (pathname === "/new") return {kind: "new"};
  if (pathname === "/settings") return {kind: "settings"};

  const settingsMatch = /^\/settings\/([^/]+)$/.exec(pathname);
  if (settingsMatch?.[1]) {
    const section = validSection(settingsMatch[1]);
    return section ? {kind: "settings", section} : {kind: "inbox"};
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
    case "new": return "/new";
    case "settings": return route.section ? `/settings/${encodeURIComponent(route.section)}` : "/settings";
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
