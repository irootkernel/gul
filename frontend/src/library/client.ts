import type {LibraryCockpitRequest} from "../platform/library-transport";
import {libraryId, libraryPage} from "../read-router";
import type {
  AnnotationView, Capabilities, DocumentView, EventStreamResync, EventSubscription, FileEntryView,
  HaeryongClient, LibraryAvailability, ListPage, PackageStream, ProjectView, RevisitView, ReviewView, SearchPage, VersionView,
} from "./types";

export class LibraryReadError extends Error {
  constructor(readonly state: "unavailable" | "incompatible" | "busy") { super(state); }
}

type CapabilityReply = {data: Capabilities; library: LibraryAvailability};
type Query = Record<string, string | number | undefined>;

async function check(response: Response) {
  if (response.ok) return;
  const body = await response.json().catch(() => undefined);
  if (response.status === 409 || body?.class === "incompatible") throw new LibraryReadError("incompatible");
  if (response.status === 429 || body?.code === "BUSY") throw new LibraryReadError("busy");
  throw new LibraryReadError("unavailable");
}

export function libraryAllows(availability: LibraryAvailability | undefined, operation: string) {
  return availability?.operations[operation]?.cost === false;
}

export function createHaeryongClient(request: LibraryCockpitRequest, workspace?: string, signal?: AbortSignal, after?: string):
  HaeryongClient & {libraryCapabilities(): Promise<CapabilityReply>; fileStream(versionId: string, path: string): Promise<PackageStream>} {
  function message(operation: string, id?: string, query: Query = {}) {
    if (id !== undefined && !libraryId(id)) throw new LibraryReadError("unavailable");
    return {tool: "haeryong", operation, workspace, arguments: {
      params: id === undefined ? undefined : {id},
      query: Object.fromEntries(Object.entries(query).filter(([, value]) => value !== undefined).map(([key, value]) => [key, String(value)])),
    }};
  }

  async function invoke<T>(operation: string, id?: string, query?: Query) {
    const response = await request("Invoke", message(operation, id, query), signal ? {signal} : undefined);
    await check(response);
    const reply = await response.json();
    if (!reply?.data || typeof reply.data !== "object") throw new LibraryReadError("incompatible");
    return reply as {data: T; library?: LibraryAvailability};
  }

  async function libraryCapabilities() {
    const reply = await invoke<Capabilities>("library-capabilities");
    if (!reply.data.features || !reply.library?.operations) throw new LibraryReadError("incompatible");
    return {data: reply.data, library: reply.library};
  }

  async function read<T>(operation: string, id?: string, query?: Query) {
    return (await invoke<T>(operation, id, query)).data;
  }

  return {
    libraryCapabilities,
    serviceStatus: () => read("library-status"),
    capabilities: async () => (await libraryCapabilities()).data,
    listProjects: cursor => read<ListPage<ProjectView>>("library-projects", undefined, {cursor}),
    listDocuments: ({projectId, documentPurpose, ...filter}) =>
      read<ListPage<DocumentView>>("library-documents", undefined, {...filter, project_id: projectId, document_purpose: documentPurpose}),
    documentDetail: id => read<DocumentView>("library-document", id),
    documentVersions: (id, cursor) => read<ListPage<VersionView>>("library-versions", id, {cursor}),
    versionDetail: id => read<VersionView>("library-version", id),
    versionFiles: (id, cursor) => read<ListPage<FileEntryView>>("library-files", id, {cursor}),
    search: query => read<SearchPage>("library-search", undefined, {...query}),
    annotationList: (id, cursor) => read<ListPage<AnnotationView>>("library-annotations", id, {cursor}),
    reviewGet: id => read<ReviewView>("library-review", id),
    revisitGet: id => read<RevisitView>("library-revisit", id),
    async fileStream(id, path) {
      if (!libraryPage(path)) throw new LibraryReadError("unavailable");
      const controller = new AbortController();
      const downloadSignal = signal ? AbortSignal.any([signal, controller.signal]) : controller.signal;
      const response = await request("Download", message("library-file", id, {path}), {signal: downloadSignal});
      await check(response);
      if (!response.body || response.headers.get("Content-Type") !== "application/octet-stream") {
        await response.body?.cancel();
        throw new LibraryReadError("incompatible");
      }
      const size = Number(response.headers.get("Content-Length"));
      const match = /^"sha256-([0-9a-f]{64})"$/.exec(response.headers.get("ETag") ?? "");
      return {
        body: response.body, cancel: () => controller.abort(),
        ...(match?.[1] && response.headers.has("Content-Length") && Number.isSafeInteger(size) && size >= 0 ?
          {validator: {sha256: match[1], byte_size: size}} : {}),
      };
    },
    subscribeEvents: () => subscribe(request, workspace, after, signal),
  };
}

function subscribe(request: LibraryCockpitRequest, workspace?: string, after?: string, signal?: AbortSignal): EventSubscription {
  const controller = new AbortController();
  const streamSignal = signal ? AbortSignal.any([signal, controller.signal]) : controller.signal;
  const invalidations = new Set<() => unknown>();
  const resyncs = new Set<(event: EventStreamResync) => unknown>();
  const cursors = new Set<(cursor: string) => void>();
  const listen = <T,>(listeners: Set<T>, listener: T) => {
    listeners.add(listener);
    return () => { listeners.delete(listener); };
  };
  const closed = (async () => {
    const response = await request("Watch", {tool: "haeryong", workspace, after}, {signal: streamSignal});
    await check(response);
    if (!response.body || !response.headers.get("Content-Type")?.startsWith("application/x-ndjson")) {
      await response.body?.cancel();
      throw new LibraryReadError("incompatible");
    }
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    let pending = "";
    try {
      while (!streamSignal.aborted) {
        const {done, value} = await reader.read();
        if (done) break;
        pending += value;
        let newline: number;
        while ((newline = pending.indexOf("\n")) >= 0) {
          const line = pending.slice(0, newline);
          pending = pending.slice(newline + 1);
          if (line.length > 65536) throw new LibraryReadError("incompatible");
          const frame = JSON.parse(line);
          if (frame.type === "ready" || frame.tool !== "haeryong" || frame.source !== "library") continue;
          if (frame.type === "resync") {
            for (const listener of resyncs) listener({reason: "gul_resync", stream_epoch: "", head: "", resume_cursor: ""});
          } else if (frame.type === "event" || frame.type === "snapshot" || frame.type === "incompatible") {
            for (const listener of invalidations) listener();
          }
          if (typeof frame.cursor === "string" && /^[A-Za-z0-9_-]+\.\d+$/.test(frame.cursor)) {
            for (const listener of cursors) listener(frame.cursor);
          }
        }
        if (pending.length > 65536) throw new LibraryReadError("incompatible");
      }
    } finally {
      await reader.cancel().catch(() => {});
      reader.releaseLock();
    }
  })().catch(error => { if (!streamSignal.aborted) throw error; });
  return {closed, close: () => controller.abort(),
    onInvalidation: listener => listen(invalidations, listener),
    onResync: listener => listen(resyncs, listener),
    onCursor: listener => listen(cursors, listener),
  };
}
