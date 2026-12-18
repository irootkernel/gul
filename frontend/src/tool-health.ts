import {useQuery} from "@tanstack/react-query";
import {useEffect, useRef, useSyncExternalStore} from "react";
import type {ReadClients} from "./read-clients";

export const toolsKey = ["settings-tools"];

function visible() {
  return typeof document !== "undefined" && document.visibilityState === "visible";
}

function subscribeVisibility(update: () => void) {
  document.addEventListener("visibilitychange", update);
  return () => document.removeEventListener("visibilitychange", update);
}

export function useToolHealth(clients: ReadClients, toolId?: string, workspaceId?: string, {manual = false}: {manual?: boolean} = {}) {
  const isVisible = useSyncExternalStore(subscribeVisibility, visible, () => false);
  // Keep mount-only health checks outside Settings-wide invalidation.
  const key = manual ? ["manual-settings-tools"] : toolsKey;
  const query = useQuery({
    queryKey: toolId === undefined && workspaceId === undefined ? key : [...key, toolId, workspaceId],
    queryFn: ({signal}) => clients.settings.listTools({toolId, workspaceId}, {signal}),
    retry: false,
    refetchOnWindowFocus: false,
    refetchInterval: !manual && isVisible ? 5000 : false,
    ...(manual ? {networkMode: "always" as const, refetchOnMount: "always" as const, staleTime: 0, refetchOnReconnect: false} : {}),
  });
  const {refetch} = query;
  useEffect(() => {
    if (manual) return;
    const refresh = () => {
      if (visible()) void refetch({cancelRefetch: false});
    };
    document.addEventListener("visibilitychange", refresh);
    window.addEventListener("focus", refresh);
    return () => {
      document.removeEventListener("visibilitychange", refresh);
      window.removeEventListener("focus", refresh);
    };
  }, [refetch, manual, toolId, workspaceId]);
  return query;
}

export function readToolState(tools: ReturnType<typeof useToolHealth>, toolId: string) {
  if (tools.isPending) return "loading";
  const row = tools.isError ? undefined : tools.data?.tools.find(tool => tool.toolId === toolId);
  if (row?.registration?.enabled === false) return "disabled";
  switch (row?.health) {
    case "registered": case "compatible": return undefined;
    case "target_incompatible": return "target_incompatible";
    case "incompatible": return "incompatible";
    case "absent": case "unregistered": return "missing";
    case "busy": return "busy";
    default: return "unavailable";
  }
}

/**
 * The raw health of one tool (architecture §15.2.3). A missing row means a
 * remote origin where the tool is unregistered or not remote-exposed: local
 * and desktop listings always carry every tool. Only desktop listings carry
 * registration, so a disabled tool reads as unavailable in a browser.
 */
export type ToolHealthState = "loading" | "unavailable" | "remoteHidden" | "disabled" | "unregistered" | "absent" | "busy" | "incompatible" | "usable";
export const stopHealthStates: readonly ToolHealthState[] = ["unregistered", "disabled", "absent", "incompatible", "remoteHidden"];
export const transientHealthStates: readonly ToolHealthState[] = ["unavailable", "busy"];

export type ToolHealthQuery = {
  isPending: boolean; isError: boolean;
  data?: {tools: readonly {toolId: string; health: string; registration?: {enabled: boolean} | undefined}[]} | undefined;
};

const RECOVERY_BACKOFF_MS = [2000, 4000, 8000] as const;

/**
 * Bounded visibility-gated recovery loop for explicit daemon services (e.g. Sorage):
 * polls ONLY while `unavailable && visible`, backs off smoothly, and stops cleanly on recovery
 * or any terminal stop state.
 */
export function useUnavailableToolRecovery({
  unavailable,
  visible: isVisible = true,
  recover,
  backoffMs = RECOVERY_BACKOFF_MS,
}: {
  unavailable: boolean;
  visible?: boolean;
  recover: () => void | Promise<unknown>;
  backoffMs?: readonly number[];
}) {
  const recoverRef = useRef(recover);
  recoverRef.current = recover;
  const wasUnavailableVisibleRef = useRef(false);

  useEffect(() => {
    if (!unavailable || !isVisible) {
      if (!unavailable) wasUnavailableVisibleRef.current = false;
      return;
    }
    let cancelled = false;
    let attempt = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;

    const schedule = () => {
      if (cancelled) return;
      const delay = backoffMs[Math.min(attempt, backoffMs.length - 1)] ?? 8000;
      timer = setTimeout(() => {
        if (cancelled) return;
        attempt++;
        void recoverRef.current();
        schedule();
      }, delay);
    };

    if (wasUnavailableVisibleRef.current) {
      // Visibility returned while still unavailable: probe immediately, then schedule next backoff.
      void recoverRef.current();
    }
    wasUnavailableVisibleRef.current = true;
    schedule();
    return () => {
      cancelled = true;
      if (timer !== undefined) clearTimeout(timer);
    };
  }, [unavailable, isVisible, backoffMs]);
}

export function toolHealthState(tools: ToolHealthQuery, toolId: string): ToolHealthState {
  if (tools.isPending) return "loading";
  if (tools.isError) return "unavailable";
  const row = tools.data?.tools.find(tool => tool.toolId === toolId);
  if (!row) return "remoteHidden";
  if (row.registration?.enabled === false) return "disabled";
  switch (row.health) {
    case "registered": case "compatible": return "usable";
    case "unregistered": return "unregistered";
    case "absent": return "absent";
    case "busy": return "busy";
    case "incompatible": case "target_incompatible": return "incompatible";
    default: return "unavailable";
  }
}
