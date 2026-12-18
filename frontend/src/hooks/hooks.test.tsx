import {afterEach, describe, expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {
  BREAKPOINT_DESKTOP,
  BREAKPOINT_TABLET,
  WIDE_LAYOUT_QUERY,
  isWideLayoutSnapshot,
  subscribeWideLayout,
  useWideLayout,
} from "./use-wide-layout";
import {readDocumentFocus, subscribeDocumentFocus, useDocumentFocus} from "./use-document-focus";

const originalWindow = globalThis.window;
const originalDocument = globalThis.document;

afterEach(() => {
  if (originalWindow === undefined) delete (globalThis as Record<string, unknown>).window;
  else globalThis.window = originalWindow;
  if (originalDocument === undefined) delete (globalThis as Record<string, unknown>).document;
  else globalThis.document = originalDocument;
});

function setupDomGlobals() {
  const mediaListeners = new Map<string, Set<() => void>>();
  let matches = false;
  let queryUsed = "";
  let visibilityState: DocumentVisibilityState = "visible";
  let focused = true;

  const target = new EventTarget();
  const win = Object.assign(target, {
    matchMedia(query: string) {
      queryUsed = query;
      return {
        get matches() {return matches;},
        media: query,
        addEventListener(type: string, cb: () => void) {
          let set = mediaListeners.get(type);
          if (!set) {set = new Set(); mediaListeners.set(type, set);}
          set.add(cb);
        },
        removeEventListener(type: string, cb: () => void) {
          mediaListeners.get(type)?.delete(cb);
        },
      };
    },
  });

  const doc = Object.assign(new EventTarget(), {
    hasFocus: () => focused,
  }) as Document;
  Object.defineProperty(doc, "visibilityState", {
    configurable: true,
    get: () => visibilityState,
  });

  (globalThis as Record<string, unknown>).window = win;
  (globalThis as Record<string, unknown>).document = doc;

  return {
    get queryUsed() {return queryUsed;},
    get listenerCount() {return mediaListeners.get("change")?.size ?? 0;},
    setWide(next: boolean) {
      matches = next;
      for (const cb of mediaListeners.get("change") ?? []) cb();
    },
    setFocus(nextVis: DocumentVisibilityState, nextFocused: boolean) {
      visibilityState = nextVis;
      focused = nextFocused;
      doc.dispatchEvent(new Event("visibilitychange"));
      win.dispatchEvent(new Event(nextFocused ? "focus" : "blur"));
    },
  };
}

describe("useWideLayout", () => {
  test("defines canonical breakpoints and defaults to false without window", () => {
    expect(BREAKPOINT_TABLET).toBe(768);
    expect(BREAKPOINT_DESKTOP).toBe(1024);
    expect(WIDE_LAYOUT_QUERY).toBe("(min-width: 1024px)");
    delete (globalThis as Record<string, unknown>).window;
    expect(isWideLayoutSnapshot()).toBe(false);
    function Probe() {return <span>{useWideLayout() ? "wide" : "narrow"}</span>;}
    expect(renderToStaticMarkup(<Probe />)).toBe("<span>narrow</span>");
  });

  test("subscribes to >=1024px matchMedia, notifies on change, and cleans up", () => {
    const env = setupDomGlobals();
    let calls = 0;
    const unsub = subscribeWideLayout(() => {calls++;});
    expect(env.queryUsed).toBe("(min-width: 1024px)");
    expect(env.listenerCount).toBe(1);
    expect(isWideLayoutSnapshot()).toBe(false);

    env.setWide(true);
    expect(calls).toBe(1);
    expect(isWideLayoutSnapshot()).toBe(true);

    unsub();
    expect(env.listenerCount).toBe(0);
    env.setWide(false);
    expect(calls).toBe(1);
  });
});

describe("useDocumentFocus", () => {
  test("reads hidden / visible / focused states cleanly with SSR fallback", () => {
    delete (globalThis as Record<string, unknown>).document;
    expect(readDocumentFocus()).toBe("visible");

    const env = setupDomGlobals();
    expect(readDocumentFocus()).toBe("focused");
    env.setFocus("visible", false);
    expect(readDocumentFocus()).toBe("visible");
    env.setFocus("hidden", false);
    expect(readDocumentFocus()).toBe("hidden");
  });

  test("subscribes to visibilitychange, focus, and blur and removes all listeners cleanly", () => {
    const env = setupDomGlobals();
    let changes = 0;
    const unsub = subscribeDocumentFocus(() => {changes++;});
    env.setFocus("visible", false);
    expect(changes).toBe(2);
    expect(readDocumentFocus()).toBe("visible");

    env.setFocus("hidden", false);
    expect(readDocumentFocus()).toBe("hidden");

    unsub();
    const beforeUnsub = changes;
    env.setFocus("visible", true);
    expect(changes).toBe(beforeUnsub);

    expect(readDocumentFocus()).toBe("focused");
    function Probe() {
      const focus = useDocumentFocus();
      return <span>{focus}</span>;
    }
    expect(renderToStaticMarkup(<Probe />)).toBe("<span>visible</span>");
  });
});
