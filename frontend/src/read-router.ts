export type ReadRoute = {kind: "inbox"} | {kind: "sessions"} | {kind: "new"} | {kind: "settings"} | {kind: "session"; id: string; entry: string};
export function readRoute(location: Pick<Location, "pathname" | "search">): ReadRoute {
  if (location.pathname === "/sessions") return {kind: "sessions"};
  if (location.pathname === "/new") return {kind: "new"};
  if (location.pathname === "/settings") return {kind: "settings"};
  const match = /^\/s\/([^/]+)$/.exec(location.pathname);
  if (match?.[1]) {
    try {
      const id = decodeURIComponent(match[1]);
      if (!id || id.length > 256 || /[\x00-\x1f/]/.test(id)) return {kind: "inbox"};
      const entry = new URLSearchParams(location.search).get("entry") ?? "";
      return {kind: "session", id, entry: /^\d{1,20}$/.test(entry) ? entry : ""};
    } catch { return {kind: "inbox"}; }
  }
  return {kind: "inbox"};
}
