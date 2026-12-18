import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {cockpitObservedAt, object, rows, text, type CockpitRequest} from "./platform/library-transport";

export type UsageSnapshot = {rows: Record<string, unknown>[]; observed_at: string};
export type UsageResult = {state: "empty"} | {state: "ready"; snapshot: UsageSnapshot} |
  {state: "timeout" | "cancelled"; snapshot?: UsageSnapshot};

export class UsageError extends Error {
  constructor(readonly status: number, readonly code = "", readonly action = "", readonly fetchedAt: string | null = null, readonly metadata?: ObservedErrorMetadata) {
    super("Gaebokchi read unavailable");
  }
}

export function createUsageClient(request: CockpitRequest) {
  async function invoke(operation: "snapshot" | "", signal: AbortSignal): Promise<UsageResult> {
    signal.throwIfAborted();
    const response = await request("Invoke", {tool: "gaebokchi", operation}, signal);
    const value = object(await response.json().catch(() => null));
    signal.throwIfAborted();
    if (!response.ok) throw new UsageError(response.status, text(value?.code), text(value?.class),
      response.status === 429 ? response.headers.get("X-Gul-Usage-Fetched-At") : null,
      extractResponseErrorMetadata(response, `gaebokchi.${operation || "refresh"}`, value));

    if (!value) throw new UsageError(0);
    const state = value.state;
    if (state === "empty") return {state};
    if (state !== "ready" && state !== "timeout" && state !== "cancelled") throw new UsageError(0);
    if (state !== "ready" && !Object.hasOwn(value, "data") && !Object.hasOwn(value, "observed_at")) return {state};
    const results = object(value.data)?.results;
    const entries = rows(results);
    if (!Array.isArray(results) || entries.length !== results.length || !cockpitObservedAt(value.observed_at) ||
        entries.some(row => !text(row.target_id) || !text(row.provider) || !text(row.status))) throw new UsageError(0);
    return {state, snapshot: {rows: entries, observed_at: value.observed_at}};
  }
  return {
    snapshot: (signal: AbortSignal) => invoke("snapshot", signal),
    refresh: (signal: AbortSignal) => invoke("", signal),
  };
}

export type UsageClient = ReturnType<typeof createUsageClient>;
