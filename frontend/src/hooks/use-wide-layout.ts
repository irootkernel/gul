import {useSyncExternalStore} from "react";

export const BREAKPOINT_TABLET = 768;
export const BREAKPOINT_DESKTOP = 1024;
export const WIDE_LAYOUT_QUERY = `(min-width: ${BREAKPOINT_DESKTOP}px)`;

function hasMatchMedia(): boolean {
  return typeof window !== "undefined" && typeof window.matchMedia === "function";
}

export function subscribeWideLayout(onChange: () => void, query = WIDE_LAYOUT_QUERY): () => void {
  if (!hasMatchMedia()) return () => {};
  const media = window.matchMedia(query);
  if (typeof media.addEventListener === "function") {
    media.addEventListener("change", onChange);
    return () => media.removeEventListener("change", onChange);
  }
  const legacy = media as MediaQueryList & {
    addListener?: (cb: () => void) => void;
    removeListener?: (cb: () => void) => void;
  };
  if (typeof legacy.addListener === "function") {
    legacy.addListener(onChange);
    return () => legacy.removeListener?.(onChange);
  }
  return () => {};
}

export function isWideLayoutSnapshot(query = WIDE_LAYOUT_QUERY): boolean {
  return hasMatchMedia() ? Boolean(window.matchMedia(query).matches) : false;
}

/**
 * Canonical responsive layout hook synchronized with Gul's >=1024px desktop
 * breakpoint (with SSR-safe fallback to false).
 */
export function useWideLayout(query = WIDE_LAYOUT_QUERY): boolean {
  return useSyncExternalStore(
    onStoreChange => subscribeWideLayout(onStoreChange, query),
    () => isWideLayoutSnapshot(query),
    () => false,
  );
}
