import {useQuery} from "@tanstack/react-query";
import {useEffect, useSyncExternalStore} from "react";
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
