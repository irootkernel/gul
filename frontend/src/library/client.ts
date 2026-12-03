import type {LibraryLocation} from "../read-router";
import type {LibraryRequest} from "../platform/library-transport";
import type {ConsoleCAS, ConsolePosition, LibraryFeatures} from "./types";

export class LibraryReadError extends Error {
  constructor(readonly state: "unavailable" | "incompatible" | "busy",
    readonly code: string = "", readonly status: number = 0) { super(state); }
}

async function payload<T>(response: Response) {
  const body = await response.json().catch(() => undefined);
  if (!response.ok) {
    const code = body?.error?.code ?? "";
    const state = response.status === 429 ? "busy" : body?.error?.class === "incompatible" ? "incompatible" : "unavailable";
    throw new LibraryReadError(state, code, response.status);
  }
  if (!body?.data || typeof body.data !== "object") throw new LibraryReadError("incompatible");
  return {data: body.data as T, status: response.status};
}

export function createHaeryongClient(request: LibraryRequest, workspace = "", signal?: AbortSignal) {
  const init = signal ? {signal} : undefined;
  const console = <T,>(method: string, path: string, fields: object = {}) => request("Console",
    {workspace, method, path: "/api/v1" + path, passive: method === "GET", ...fields}, init).then(payload<T>);
  const read = async <T,>(path: string) => (await console<T>("GET", path)).data;
  const mutate = <T,>(method: "POST" | "PATCH", path: string, body: object, key: string, etag?: string) =>
    console<T>(method, path, {body, headers: {"Content-Type": "application/json", "Idempotency-Key": key,
      ...(etag ? {"If-Match":etag} : {})}});
  return {
    read, mutate,
    capabilities: () => read<{library_id: string; runtime_generation?: string; features: LibraryFeatures}>("/capabilities"),
    async search<T>(q: string, filters: Record<string,string>, cursor: string | null) {
      return (await console<T>("GET","/search",{search:{q,filters,cursor}})).data;
    },
    position: (version: string) => read<ConsoleCAS<ConsolePosition>>("/versions/" + version + "/reading-position"),
    savePosition(version: string, loc: LibraryLocation, before: ConsoleCAS<ConsolePosition>) {
      return request("SaveReadingPosition", {workspace, version_id: version,
        page_path: loc.page, page_query: loc.query, page_fragment: loc.fragment,
        key: crypto.randomUUID(), ...(before.exists ? {if_match: before.etag} : {if_none_match: "*"}),
      }, init).then(payload<ConsoleCAS<ConsolePosition>>);
    },
  };
}

export type ConsoleClient = ReturnType<typeof createHaeryongClient>;

export function samePosition(position: ConsolePosition, loc: LibraryLocation) {
  return position.opened && position.page_path === loc.page && position.page_query === loc.query && position.page_fragment === loc.fragment;
}

export function createPositionSaver(client: ConsoleClient, version: string, notice: (state: "saved" | "conflict" | "uncertain") => void) {
  let before: ConsoleCAS<ConsolePosition> | undefined;
  let pending: LibraryLocation | undefined;
  let active: Promise<void> | undefined;
  let conflict = false;
  return (loc: LibraryLocation, explicit = false) => {
    if (conflict && !explicit) return;
    if (explicit) conflict = false;
    pending = loc;
    active ??= (async () => {
      while (pending) {
        const next = pending;
        pending = undefined;
        try {
          before ??= await client.position(version);
          if (samePosition(before.value, next)) { if (explicit) notice("saved"); continue; }
          const updated = await client.savePosition(version, next, before);
          if (updated.status !== 202) { before = updated.data; notice("saved"); continue; }
          before = await client.position(version);
          if (samePosition(before.value,next)) { notice("saved"); continue; }
          conflict = true;
          pending = undefined;
          notice("uncertain");
        } catch (error) {
          const stale = error instanceof LibraryReadError && error.status === 412;
          before = await client.position(version).catch(() => undefined);
          if (!stale && before && samePosition(before.value, next)) { notice("saved"); continue; }
          conflict = true;
          pending = undefined;
          notice(stale ? "conflict" : "uncertain");
        }
      }
    })().finally(() => {active = undefined;});
    return active;
  };
}
