import {consoleFragment, consolePage, consolePageQuery, type LibraryLocation, type LibrarySelection} from "../read-router";
import type {LibraryRequest} from "../platform/library-transport";
import type {ConsoleCAS, ConsolePosition, LibraryFeatures} from "./types";
import {scrollPosition, type LibraryViewerChannel, type ScrollPosition} from "../library-viewer";

export type ReaderBootstrap = {
  page: string; policy_key: string; next_cursor?: string;
  other_host?: boolean;
  state: "ready" | "files" | "renderer_remote_unmapped" | "renderer_tailnet_first_required";
  files: {path: string; size_bytes?: number}[];
};

export async function readLibraryBootstrap(request: LibraryRequest, pick: LibrarySelection, signal: AbortSignal, cursor?: string) {
  const response = await request("ReadBootstrap", {workspace: pick.workspace, document_id: pick.document,
    version_id: pick.version, ...(pick.page ? {page: pick.page} : {}), ...(cursor ? {cursor} : {})}, {signal});
  if (!response.ok) {
    const body = await response.json().catch(() => undefined);
    const code = body?.code ?? "";
    throw new LibraryReadError(response.status === 429 ? "busy" :
      code === "renderer_policy_invalid" || code === "incompatible" ? "incompatible" : "unavailable", code, response.status);
  }
  return await response.json() as ReaderBootstrap;
}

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

type ScrollRecord = {exists: boolean; etag?: string; value: {
  page_query: string; page_fragment: string; position?: ScrollPosition;
}};
type ScrollTarget = {workspace: string; document_id: string; version_id: string; session_id: string; page: string};

export function resumeLibrarySelection(selection: Pick<LibrarySelection, "document" | "version" | "workspace">,
  saved: ConsolePosition): LibrarySelection | undefined {
  if (!saved.opened || !consolePage(saved.page_path) || !consolePageQuery(saved.page_query) || !consoleFragment(saved.page_fragment)) return undefined;
  const {document, version, workspace} = selection;
  return {document, version, workspace, page: saved.page_path, query: saved.page_query, fragment: saved.page_fragment, resume: true};
}

export async function trackLibraryScroll(request: LibraryRequest, channel: Pick<LibraryViewerChannel, "apply" | "snapshot">, target: ScrollTarget,
  location: () => LibraryLocation, signal: AbortSignal,
  notice: (state: "saved" | "conflict" | "uncertain", retry?: () => void) => void, resume = false) {
  const read = async () => {
    const response = await request("ReadPagePosition", target, {signal});
    if (!response.ok) throw Error("page position unavailable");
    return await response.json() as ScrollRecord;
  };
  const same = (left: ScrollPosition, right: ScrollPosition) => left.scroll_x === right.scroll_x && left.scroll_y === right.scroll_y;
  const wait = () => new Promise<void>(resolve => {
    const timer = setTimeout(finish, 1500);
    function finish() {
      clearTimeout(timer);
      signal.removeEventListener("abort", finish);
      resolve();
    }
    signal.addEventListener("abort", finish, {once: true});
  });
  const explicitRetry = (state: "conflict" | "uncertain") => new Promise<boolean>(resolve => {
    if (signal.aborted) {resolve(false); return;}
    const abort = () => resolve(false);
    signal.addEventListener("abort", abort, {once: true});
    notice(state, () => {
      signal.removeEventListener("abort", abort);
      resolve(!signal.aborted);
    });
  });
  try {
    let before = await read();
    if (signal.aborted) return;
    const selected = location();
    if (before.exists && selected.page === target.page && (resume || !selected.fragment && !selected.region) &&
        before.value.page_query === selected.query && scrollPosition(before.value.position)) {
      await channel.apply(before.value.position);
    }
    if (signal.aborted) return;
    // The first snapshot reflects load, fragment focus and any restore.
    let baseline = await channel.snapshot();
    let intentionalSave = false;
    while (!signal.aborted) {
      await wait();
      if (signal.aborted || location().page !== target.page) return;
      const next = await channel.snapshot();
      if (!next || signal.aborted) continue;
      if (!intentionalSave && (!baseline || same(baseline, next))) {baseline = next; continue;}
      intentionalSave = false;
      const current = location();
      const input = {...target, page_query: current.query, page_fragment: current.fragment,
        position: {scroll_x: next.scroll_x, scroll_y: next.scroll_y}, key: crypto.randomUUID(),
        ...(before.exists ? {if_match: before.etag} : {if_none_match: "*"})};
      const put = () => request("SavePagePosition", input, {signal: AbortSignal.any([signal, AbortSignal.timeout(6000)])});
      let response = await put().catch(() => undefined);
      if (signal.aborted) return;
      if (response?.status === 429) await wait();
      if (signal.aborted) return;
      if (!response || response.status === 429 || response.status >= 500) response = await put().catch(() => undefined);
      if (signal.aborted) return;
      while (!response?.ok) {
        const confirmed = await read().catch(() => undefined);
        if (signal.aborted) return;
        if (response?.status === 412) {
          if (!confirmed) {notice("uncertain"); return;}
          before = confirmed;
          if (!await explicitRetry("conflict")) return;
          intentionalSave = true;
          break;
        }
        if (confirmed && scrollPosition(confirmed.value.position) &&
            same(confirmed.value.position, next) && confirmed.value.page_query === input.page_query &&
            confirmed.value.page_fragment === input.page_fragment) {
          before = confirmed;
          baseline = next;
          notice("saved");
          break;
        }
        if (!await explicitRetry("uncertain")) return;
        response = await put().catch(() => undefined);
        if (signal.aborted) return;
      }
      if (response?.ok) {
        before = await response.json() as ScrollRecord;
        baseline = next;
        notice("saved");
      }
    }
  } catch {
    if (!signal.aborted) notice("uncertain");
  }
}
