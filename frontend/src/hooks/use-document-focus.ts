import {useEffect, useRef, useSyncExternalStore} from "react";
import type {CockpitFocus} from "../platform/library-transport";

export function readDocumentFocus(): CockpitFocus {
  if (typeof document === "undefined") return "visible";
  if (document.visibilityState !== "visible") return "hidden";
  return typeof document.hasFocus !== "function" || document.hasFocus() ? "focused" : "visible";
}

export function subscribeDocumentFocus(onStoreChange: () => void): () => void {
  if (typeof document !== "undefined" && typeof document.addEventListener === "function") {
    document.addEventListener("visibilitychange", onStoreChange);
  }
  if (typeof window !== "undefined" && typeof window.addEventListener === "function") {
    window.addEventListener("focus", onStoreChange);
    window.addEventListener("blur", onStoreChange);
  }
  return () => {
    if (typeof document !== "undefined" && typeof document.removeEventListener === "function") {
      document.removeEventListener("visibilitychange", onStoreChange);
    }
    if (typeof window !== "undefined" && typeof window.removeEventListener === "function") {
      window.removeEventListener("focus", onStoreChange);
      window.removeEventListener("blur", onStoreChange);
    }
  };
}

/**
 * Shared document visibility and window focus tracker replacing duplicated
 * visibilitychange / focus / blur listener setup across views.
 */
export function useDocumentFocus(onChange?: (focus: CockpitFocus) => void): CockpitFocus {
  const focus = useSyncExternalStore<CockpitFocus>(subscribeDocumentFocus, readDocumentFocus, () => "visible");
  const prev = useRef<CockpitFocus | undefined>(undefined);
  useEffect(() => {
    if (prev.current !== undefined && prev.current !== focus) {
      onChange?.(focus);
    }
    prev.current = focus;
  }, [focus, onChange]);
  return focus;
}
