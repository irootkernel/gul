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

export function useToolHealth(clients: ReadClients, toolId?: string, workspaceId?: string) {
  const isVisible = useSyncExternalStore(subscribeVisibility, visible, () => false);
  const query = useQuery({
    queryKey: toolId === undefined && workspaceId === undefined ? toolsKey : [...toolsKey, toolId, workspaceId],
    queryFn: ({signal}) => clients.settings.listTools({toolId, workspaceId}, {signal}),
    retry: false,
    refetchOnWindowFocus: false,
    refetchInterval: isVisible ? 5000 : false,
  });
  const {refetch} = query;
  useEffect(() => {
    const refresh = () => {
      if (visible()) void refetch({cancelRefetch: false});
    };
    document.addEventListener("visibilitychange", refresh);
    window.addEventListener("focus", refresh);
    return () => {
      document.removeEventListener("visibilitychange", refresh);
      window.removeEventListener("focus", refresh);
    };
  }, [refetch]);
  return query;
}
