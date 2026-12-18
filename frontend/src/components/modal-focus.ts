import {useEffect, useRef, type RefObject} from "react";

const FOCUSABLE_SELECTOR = [
  "a[href]",
  "button:not(:disabled)",
  "input:not(:disabled)",
  "select:not(:disabled)",
  "textarea:not(:disabled)",
  '[tabindex]:not([tabindex="-1"])',
].join(", ");

function isFocusableCandidate(element: HTMLElement): boolean {
  if (element.hasAttribute?.("hidden") || element.hasAttribute?.("disabled")) return false;
  if (typeof element.closest === "function" && element.closest('[hidden], [aria-hidden="true"], [inert]')) {
    return false;
  }
  if (typeof getComputedStyle === "function") {
    try {
      const style = getComputedStyle(element);
      if (style.display === "none" || style.visibility === "hidden") return false;
    } catch {
      // Ignore synthetic/non-DOM nodes in test stubs.
    }
  }
  return true;
}

/**
 * Checks whether an element is still connected and visibly focusable across
 * responsive layout changes (falling back cleanly if its container became display:none).
 */
export function isVisibleFocusableElement(el: HTMLElement | null | undefined): el is HTMLElement {
  if (!el || typeof el.focus !== "function") return false;
  if ("isConnected" in el && !el.isConnected) return false;
  if (el.hasAttribute?.("hidden") || el.hasAttribute?.("disabled")) return false;
  if (typeof el.closest === "function" && el.closest('[hidden], [aria-hidden="true"], [inert]')) return false;
  if (typeof getComputedStyle === "function") {
    try {
      for (let cur: HTMLElement | null = el; cur; cur = cur.parentElement ?? null) {
        const style = getComputedStyle(cur);
        if (style.display === "none" || style.visibility === "hidden") return false;
      }
    } catch {
      // Ignore synthetic/non-DOM nodes in test stubs.
    }
  }
  if (typeof el.getClientRects === "function" && el.getClientRects().length === 0) return false;
  return true;
}

export function resolveVisibleFocusFallback(
  ...candidates: readonly (HTMLElement | null | undefined)[]
): HTMLElement | null {
  for (const candidate of candidates) {
    if (isVisibleFocusableElement(candidate)) return candidate;
  }
  return null;
}

export function listFocusableElements(container: HTMLElement | null): HTMLElement[] {
  if (!container || typeof container.querySelectorAll !== "function") return [];
  return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter(isFocusableCandidate);
}

/**
 * Wraps Tab / Shift+Tab within a modal container so keyboard focus cannot escape
 * into the background page while an overlay is open.
 */
export function trapModalTabKey(
  container: HTMLElement | null,
  event: Pick<KeyboardEvent, "key" | "shiftKey" | "preventDefault">,
): boolean {
  if (event.key !== "Tab" || !container) return false;
  const focusable = listFocusableElements(container);
  if (focusable.length === 0) {
    event.preventDefault();
    container.focus?.();
    return true;
  }
  const first = focusable[0]!;
  const last = focusable[focusable.length - 1]!;
  const active = typeof document !== "undefined" ? (document.activeElement as HTMLElement | null) : null;
  const inside = Boolean(
    active && (typeof container.contains === "function" ? container.contains(active) : focusable.includes(active)),
  );
  if (!inside) {
    event.preventDefault();
    (event.shiftKey ? last : first).focus?.();
    return true;
  }
  if (event.shiftKey && active === first) {
    event.preventDefault();
    last.focus?.();
    return true;
  }
  if (!event.shiftKey && active === last) {
    event.preventDefault();
    first.focus?.();
    return true;
  }
  return false;
}

/**
 * Shared accessible modal hook: moves initial focus inside the dialog on open,
 * traps Tab/Shift+Tab within the dialog, and handles Escape dismissal.
 */
export function useModalDialog({
  open,
  containerRef,
  initialFocusRef,
  onEscape,
}: {
  open: boolean;
  containerRef: RefObject<HTMLElement | null>;
  initialFocusRef?: RefObject<HTMLElement | null> | undefined;
  onEscape: () => void;
}) {
  const onEscapeRef = useRef(onEscape);
  onEscapeRef.current = onEscape;

  useEffect(() => {
    if (!open) return;
    const container = containerRef.current;
    const target = initialFocusRef?.current ?? listFocusableElements(container)[0] ?? container;
    target?.focus?.();
  }, [open, containerRef, initialFocusRef]);

  useEffect(() => {
    if (!open || typeof document === "undefined") return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        onEscapeRef.current();
        return;
      }
      if (event.key === "Tab") {
        trapModalTabKey(containerRef.current, event);
      }
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [open, containerRef]);
}
