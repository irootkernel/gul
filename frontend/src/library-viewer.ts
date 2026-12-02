import {connectLibraryFrame, sendLibraryFrameEvent, type LibraryRequest} from "./platform/library-transport";
import {libraryPage, pagePart, type LibraryLocation} from "./read-router";

export const librarySandbox = "allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox allow-same-origin allow-top-navigation-by-user-activation";

export type RenderBinding = { document_id: string; version_id: string; page_path: string; render_instance_id: string };
type Payload = Record<string, unknown>;
type Contexts = {
  transfer(type: string, payload: Payload): Promise<{type: string; payload: Payload}>;
  verifies(ref: string): Promise<boolean>;
};

const object = (value: unknown): value is Payload => !!value && typeof value === "object" && Object.getPrototypeOf(value) === Object.prototype;
const uuid = (value: unknown): value is string => typeof value === "string" && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(value);
const sha256 = (value: unknown): value is string => typeof value === "string" && /^[0-9a-f]{64}$/.test(value);

export function viewerLocation(value: unknown): LibraryLocation | undefined {
  if (!object(value) || !libraryPage(value.page_path) || !pagePart(value.page_query) || !pagePart(value.page_fragment)) return undefined;
  return {page: value.page_path, query: value.page_query, fragment: value.page_fragment};
}

function plainJSON(value: unknown): boolean {
  const ancestors = new Set<object>();
  const stack = [{value, exit: false}];
  while (stack.length) {
    const {value, exit} = stack.pop()!;
    if (value === null || typeof value === "string" || typeof value === "boolean" || typeof value === "number" && Number.isFinite(value)) continue;
    if (!Array.isArray(value) && !object(value)) return false;
    if (exit) { ancestors.delete(value); continue; }
    if (ancestors.has(value)) return false;
    ancestors.add(value);
    stack.push({value, exit: true});
    for (const field of Object.values(value)) stack.push({value: field, exit: false});
  }
  return true;
}

type ChannelHost = {
  frame: Window;
  origin: string;
  document: string;
  version: string;
  firstPage: string;
  logicalRoute: string;
  contexts(binding: RenderBinding, signal: AbortSignal): Contexts;
  location(location: LibraryLocation): void;
  ready(ready: boolean): void;
  display(type: string, payload: Payload): void;
};

export class LibraryViewerChannel {
  #active: {binding: RenderBinding; port: MessagePort; abort: AbortController; incoming: number; outgoing: number;
    contexts: Contexts; ready: boolean; displaySequence: number; focus: string | undefined} | undefined;
  #announcements = new Set<string>();
  #instances = new Set<string>();
  #disposed = false;

  constructor(private readonly host: ChannelHost) {}

  accept(event: Pick<MessageEvent, "source" | "origin" | "data">): boolean {
    const value: unknown = event.data;
    if (this.#disposed || event.source !== this.host.frame || event.origin !== this.host.origin || !object(value) ||
        value.type !== "viewer.loaded" || !uuid(value.announcement_id) || !uuid(value.render_instance_id) ||
        value.document_id !== this.host.document || value.version_id !== this.host.version ||
        !libraryPage(value.page_path) || this.#announcements.has(value.announcement_id) || this.#instances.has(value.render_instance_id)) return false;
    const location = viewerLocation(value.location);
    if (!location || location.page !== value.page_path || !this.#announcements.size && value.page_path !== this.host.firstPage) return false;
    this.#closePort();
    this.#announcements.add(value.announcement_id);
    this.#instances.add(value.render_instance_id);
    const binding = {document_id: this.host.document, version_id: this.host.version, page_path: value.page_path, render_instance_id: value.render_instance_id};
    const {port1, port2} = new MessageChannel();
    const abort = new AbortController();
    this.#active = {binding, port: port1, abort, incoming: 0, outgoing: 0, ready: false, displaySequence: 0, focus: undefined,
      contexts: this.host.contexts(binding, abort.signal)};
    port1.onmessage = ({data}) => {void this.#receive(port1, data).catch(() => {});};
    port1.onmessageerror = () => {if (this.#active?.port === port1) this.#closePort();};
    this.host.location(location);
    connectLibraryFrame(this.host.frame, this.host.origin, value.announcement_id, binding, port2);
    return true;
  }

  #send(type: string, payload: Payload) {
    const active = this.#active;
    if (active) sendLibraryFrameEvent(active.port, {protocol_version: "1.0", ...active.binding, sequence: ++active.outgoing, type, payload});
  }

  async #receive(port: MessagePort, message: unknown) {
    const active = this.#active;
    if (!active || active.port !== port || !object(message) || message.protocol_version !== "1.0" ||
        !Object.entries(active.binding).every(([key, value]) => message[key] === value) ||
        typeof message.sequence !== "number" || !Number.isSafeInteger(message.sequence) || message.sequence <= active.incoming ||
        typeof message.type !== "string" || !object(message.payload)) return;
    const {type, payload, sequence} = message;
    if (type !== "context.transfer.chunk" && !plainJSON(payload)) return;
    if (type === "viewer.ready" && !active.ready && payload.profile === "html_js_v1") {
      active.incoming = sequence;
      active.ready = true;
      this.#send("reader.logical_route", {template: this.host.logicalRoute});
      this.#send("reference.navigation", {enabled: false});
      this.host.ready(true);
      return;
    }
    if (!active.ready) return;
    switch (type) {
      case "viewer.location": {
        const loc = viewerLocation(payload);
        if (!loc || loc.page !== active.binding.page_path) return;
        active.incoming = sequence;
        this.host.location(loc);
        break;
      }
      case "region.selected":
      case "state.changed": {
        if (payload.region_id !== undefined && typeof payload.region_id !== "string" ||
            payload.selected_text !== undefined && typeof payload.selected_text !== "string" ||
            payload.context_ref !== undefined && typeof payload.context_ref !== "string") return;
        active.incoming = active.displaySequence = sequence;
        if (typeof payload.context_ref === "string" && !await active.contexts.verifies(payload.context_ref)) return;
        if (this.#active === active && active.displaySequence === sequence) this.host.display(type, payload);
        break;
      }
      case "viewer.error":
        if (typeof payload.code !== "string" || typeof payload.message !== "string") return;
        active.incoming = sequence;
        this.host.display(type, payload);
        break;
      case "region.focused":
        if (typeof payload.region_id !== "string" || payload.region_id !== active.focus ||
            typeof payload.found !== "boolean" || typeof payload.focused !== "boolean" || payload.focused && !payload.found) return;
        active.incoming = sequence;
        active.focus = undefined;
        this.host.display(type, payload);
        break;
      case "context.transfer.begin":
      case "context.transfer.chunk":
      case "context.transfer.end":
      case "context.transfer.abort": {
        if (!uuid(payload.transfer_id)) return;
        active.incoming = sequence;
        try {
          const reply = await active.contexts.transfer(type, payload);
          if (this.#active === active) this.#send(reply.type, reply.payload);
        } catch {
          if (this.#active === active) this.#send("context.transfer.error", {transfer_id: payload.transfer_id, code: "CONTEXT_BINDING_UNAVAILABLE", retryable: false});
        }
        break;
      }
      case "reference.requested":
        if (Object.keys(payload).length !== 1 || typeof payload.reference_id !== "string" || !payload.reference_id) return;
        // This shell advertises reference navigation as disabled until a
        // declaration resolver is available.
        active.incoming = sequence;
        break;
    }
  }

  focus(region: string) {
    if (!this.#active?.ready || !region) return;
    this.#active.focus = region;
    this.#send("region.focus", {region_id: region});
  }

  #closePort() {
    this.#active?.abort.abort();
    this.#active?.port.close();
    this.#active = undefined;
    this.host.ready(false);
  }

  dispose() {
    this.#disposed = true;
    this.#closePort();
    this.#announcements.clear();
    this.#instances.clear();
  }
}

const credit = 65536;
const fixtureContextLimit = 8 * 1024 * 1024;
async function digest(bytes: ArrayBuffer) {
  return Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256", bytes)), x => x.toString(16).padStart(2, "0")).join("");
}

// The fixture seals actual bytes against one active render and checks the
// binding again for every ready or echoed ref. Closing the port aborts work.
export function fixtureContexts(request: LibraryRequest, render: {session_id: string; workspace: string}, binding: RenderBinding, signal: AbortSignal): Contexts {
  type Transfer = {media: string; chunks: ArrayBuffer[]; accepted: Map<number, string>; offset: number; ref?: string; digest?: string};
  const records = new Map<string, Transfer>();
  const sealed = new Map<string, string>();
  let buffered = 0;
  let queue: Promise<unknown> = Promise.resolve();
  const scope = {...render, ...binding};
  signal.addEventListener("abort", () => {records.clear(); sealed.clear();}, {once: true});
  async function verifies(ref: string) {
    const hash = sealed.get(ref);
    if (!hash || signal.aborted) return false;
    const response = await request("Context", {...scope, context_ref: ref, bytes_sha256: hash}, {signal});
    return response.ok && !signal.aborted;
  }
  async function transfer(type: string, body: Payload) {
    if (signal.aborted) throw new Error("closed context");
    const id = body.transfer_id as string;
    const ack = (offset: number) => ({type: "context.transfer.ack", payload: {transfer_id: id, next_offset: offset, credit_bytes: credit}});
    let record = records.get(id);
    if (type === "context.transfer.begin") {
      if (body.media_type !== "application/json" && body.media_type !== "text/plain" || record && record.media !== body.media_type) throw new Error("context media mismatch");
      if (!record) {
        if (records.size >= 32) throw new Error("fixture transfer limit");
        record = {media: body.media_type, chunks: [], accepted: new Map(), offset: 0};
        records.set(id, record);
      }
      return ack(record.offset);
    }
    if (type === "context.transfer.abort") {
      if (record && !record.ref) buffered -= record.offset;
      records.delete(id);
      return ack(record?.offset ?? 0);
    }
    if (!record) throw new Error("context transfer missing");
    const hash = body.bytes_sha256;
    if (!sha256(hash)) throw new Error("invalid context digest");
    if (type === "context.transfer.chunk") {
      const {bytes, offset} = body;
      if (!(bytes instanceof ArrayBuffer) || !bytes.byteLength || bytes.byteLength > credit ||
          typeof offset !== "number" || !Number.isSafeInteger(offset) || offset < 0 || offset > record.offset ||
          await digest(bytes) !== hash || signal.aborted) throw new Error("invalid context chunk");
      if (offset < record.offset) {
        if (record.accepted.get(offset) !== hash) throw new Error("context replay mismatch");
        return ack(record.offset);
      }
      if (record.ref || buffered + bytes.byteLength > fixtureContextLimit) throw new Error("fixture context limit");
      record.accepted.set(offset, hash);
      record.chunks.push(bytes);
      record.offset += bytes.byteLength;
      buffered += bytes.byteLength;
      return ack(record.offset);
    }
    if (!record.ref) {
      const bytes = await new Blob(record.chunks).arrayBuffer();
      if (await digest(bytes) !== hash || signal.aborted) throw new Error("invalid final context digest");
      const data = new Uint8Array(bytes);
      let text = "";
      for (let offset = 0; offset < data.length; offset += 8192) text += String.fromCharCode(...data.subarray(offset, offset + 8192));
      const response = await request("Context", {...scope, bytes: btoa(text), bytes_sha256: hash, media_type: record.media}, {signal});
      if (!response.ok || signal.aborted) throw new Error("fixture sealing failed");
      const receipt: unknown = await response.json();
      if (!object(receipt) || typeof receipt.context_ref !== "string" || receipt.bytes_sha256 !== hash) throw new Error("fixture receipt mismatch");
      record.ref = receipt.context_ref;
      record.digest = hash;
      record.chunks = [];
      buffered -= record.offset;
      sealed.set(record.ref, hash);
    } else if (record.digest !== hash || !await verifies(record.ref)) {
      throw new Error("fixture proof changed");
    }
    return {type: "context.transfer.ready", payload: {transfer_id: id, context_ref: record.ref, bytes_sha256: hash}};
  }

  return {
    transfer(type, payload) {
      const task = queue.then(() => transfer(type, payload));
      queue = task.catch(() => {});
      return task;
    },
    verifies,
  };
}
