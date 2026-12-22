import {afterEach} from "bun:test";
import assert from "node:assert/strict";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {mock} from "bun:test";
import * as realReactModule from "react";
import * as realReactQueryModule from "@tanstack/react-query";
import * as realReactDomClientModule from "react-dom/client";
import * as realAuthClientModule from "../auth-client";
import * as realNativeBootstrapModule from "../native-bootstrap";
import * as realToolHealthModule from "../tool-health";

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../..");

type ModuleRecord = Record<string, unknown>;
type ModuleFactory = () => unknown;

const originalModules = new Map<string, ModuleRecord>([
  ["react", {...(realReactModule as unknown as ModuleRecord)}],
  ["@tanstack/react-query", {...(realReactQueryModule as unknown as ModuleRecord)}],
  ["react-dom/client", {...(realReactDomClientModule as unknown as ModuleRecord)}],
  [path.join(repoRoot, "frontend/src/auth-client.ts"), {...(realAuthClientModule as unknown as ModuleRecord)}],
  [path.join(repoRoot, "frontend/src/native-bootstrap.ts"), {...(realNativeBootstrapModule as unknown as ModuleRecord)}],
  [path.join(repoRoot, "frontend/src/tool-health.ts"), {...(realToolHealthModule as unknown as ModuleRecord)}],
]);

const activeOverrides = new Map<string, ModuleRecord>();
const cleanupCallbacks: Array<() => void> = [];

function normalizeSpecifier(specifier: string): string {
  if (specifier.startsWith("./frontend/") || specifier.startsWith("./api/")) {
    return path.resolve(repoRoot, specifier);
  }
  return specifier;
}

const wrappedExportsByKey = new Map<string, readonly string[]>([
  ["react", [
    "useState", "useEffect", "useLayoutEffect", "useRef", "useMemo",
    "useCallback", "useContext", "useId", "useReducer", "useSyncExternalStore",
    "useTransition", "useDeferredValue", "useImperativeHandle", "useDebugValue",
  ]],
  ["@tanstack/react-query", [
    "useQuery", "useQueryClient", "useMutation", "useInfiniteQuery", "useSuspenseQuery",
  ]],
  ["react-dom/client", ["createRoot", "hydrateRoot"]],
  [path.join(repoRoot, "frontend/src/auth-client.ts"), ["createBrowserAuth", "createLibraryAuth"]],
  [path.join(repoRoot, "frontend/src/native-bootstrap.ts"), [
    "consumeNativeBootstrap", "consumeNativeDesktopCredential", "consumeLibraryGrant",
  ]],
  [path.join(repoRoot, "frontend/src/tool-health.ts"), [
    "useToolHealth", "useUnavailableToolRecovery", "toolHealthState",
  ]],
]);

function makeDelegatingModule(key: string): ModuleRecord {
  const original = originalModules.get(key)!;
  const wrapped: ModuleRecord = {...original};
  const names = wrappedExportsByKey.get(key) ?? [];
  for (const name of names) {
    if (typeof original[name] !== "function") continue;
    wrapped[name] = function (this: unknown, ...args: unknown[]) {
      const override = activeOverrides.get(key);
      const fn = override && name in override ? override[name] : original[name];
      if (typeof fn !== "function") {
        throw new Error(`dom-harness: override ${key}.${name} is not a function`);
      }
      return (fn as (...a: unknown[]) => unknown).apply(this, args);
    };
  }
  return wrapped;
}

// Install plain-object delegating wrappers exactly once per Bun test worker
// (Bun snapshots module keys at mock.module time, so Proxy getters are not
// re-read on ESM named imports). Whenever activeOverrides has no entry for a
// module, every wrapper delegates straight to the captured original export.
for (const key of originalModules.keys()) {
  const wrapped = makeDelegatingModule(key);
  mock.module(key, () => wrapped);
}

const savedGlobalKeys = [
  "window",
  "document",
  "location",
  "history",
  "navigator",
  "sessionStorage",
  "fetch",
  "URL",
] as const;

type GlobalSnapshot = Map<(typeof savedGlobalKeys)[number], PropertyDescriptor | undefined>;

function captureGlobals(): GlobalSnapshot {
  const snapshot: GlobalSnapshot = new Map();
  for (const key of savedGlobalKeys) {
    snapshot.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
  }
  return snapshot;
}

function restoreGlobals(snapshot: GlobalSnapshot): void {
  for (const key of savedGlobalKeys) {
    const desc = snapshot.get(key);
    if (desc) {
      Object.defineProperty(globalThis, key, desc);
    } else {
      Reflect.deleteProperty(globalThis, key);
    }
  }
}

export function registerDomCleanup(fn: () => void): void {
  cleanupCallbacks.push(fn);
}

export function resetDomHarness(): void {
  activeOverrides.clear();
  let firstError: unknown;
  while (cleanupCallbacks.length > 0) {
    const fn = cleanupCallbacks.pop()!;
    try {
      fn();
    } catch (err) {
      firstError ??= err;
    }
  }
  if (firstError !== undefined) throw firstError;
}

afterEach(() => {
  resetDomHarness();
});

/**
 * Resolves a repository-relative or package module specifier inside in-process
 * scenarios, returning the delegating proxy for mocked modules.
 */
async function loadScenarioModule(specifier: string): Promise<unknown> {
  if (specifier === "bun:test") {
    return {mock: scopedMock};
  }
  if (specifier === "node:assert") {
    return {strict: assert};
  }
  const resolved = normalizeSpecifier(specifier);
  if (originalModules.has(resolved)) {
    return {...originalModules.get(resolved)};
  }
  return import(resolved);
}

function setModuleOverride(specifier: string, factory: ModuleFactory): void {
  const key = normalizeSpecifier(specifier);
  if (!originalModules.has(key)) {
    throw new Error(`dom-harness: unregistered mock module specifier "${specifier}" (resolved: "${key}")`);
  }
  const value = factory();
  if (!value || typeof value !== "object") {
    throw new Error(`dom-harness: mock factory for "${specifier}" must return an object`);
  }
  activeOverrides.set(key, value as ModuleRecord);
}

const scopedMock = {
  ...mock,
  module(specifier: string, factory: ModuleFactory) {
    setModuleOverride(specifier, factory);
  },
};

function rewriteScenarioImports(script: string): string {
  // Convert top-level static `import ... from "...";` lines inside existing
  // scenario strings into awaited `__load(...)` calls so they run in-process
  // inside AsyncFunction with zero child VM spawns.
  const rewritten = script.replace(
    /^[ \t]*import\s+(.+?)\s+from\s+["']([^"']+)["'];?[ \t]*$/gm,
    (_full, clause: string, specifier: string) => {
      const trimmed = clause.trim();
      const nsMatch = trimmed.match(/^\*\s+as\s+([A-Za-z_$][\w$]*)$/);
      if (nsMatch) {
        return `const ${nsMatch[1]} = await __load(${JSON.stringify(specifier)});`;
      }
      const namedMatch = trimmed.match(/^\{([\s\S]+)\}$/);
      if (namedMatch) {
        const bindings = namedMatch[1]!
          .split(",")
          .map(part => part.trim())
          .filter(Boolean)
          .map(part => part.replace(/\s+as\s+/g, ": "))
          .join(", ");
        return `const {${bindings}} = await __load(${JSON.stringify(specifier)});`;
      }
      throw new Error(`dom-harness: unsupported import clause: ${clause}`);
    },
  );
  return rewritten.replace(/\bimport\s*\(/g, "__load(");
}

const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor as new (
  ...args: string[]
) => (...values: unknown[]) => Promise<unknown>;

export interface ScenarioOptions {
  allowConsoleError?: boolean;
  allowConsoleWarn?: boolean;
}

/**
 * Executes an isolated interactive React scenario directly inside the current
 * Bun test worker with deterministic global/module/cleanup restoration and
 * fail-on-unexpected console.error / console.warn capture.
 */
export async function runInProcessScenario(script: string, options: ScenarioOptions = {}): Promise<void> {
  const snapshot = captureGlobals();
  const origConsoleError = console.error;
  const origConsoleWarn = console.warn;
  const consoleErrors: unknown[][] = [];
  const consoleWarnings: unknown[][] = [];
  console.error = (...args: unknown[]) => {
    consoleErrors.push(args);
  };
  console.warn = (...args: unknown[]) => {
    consoleWarnings.push(args);
  };
  const body = rewriteScenarioImports(script);
  const runner = new AsyncFunction("__load", body);
  let scenarioErr: unknown;
  let failed = false;
  try {
    await runner(loadScenarioModule);
  } catch (err) {
    failed = true;
    scenarioErr = err;
  } finally {
    console.error = origConsoleError;
    console.warn = origConsoleWarn;
    try {
      resetDomHarness();
    } catch (cleanupErr) {
      if (!failed) {
        failed = true;
        scenarioErr = cleanupErr;
      }
    } finally {
      restoreGlobals(snapshot);
    }
  }
  if (failed) throw scenarioErr;
  const unexpected: string[] = [];
  if (!options.allowConsoleError && consoleErrors.length > 0) {
    unexpected.push(`console.error (${consoleErrors.length}): ${consoleErrors.map(a => a.map(String).join(" ")).join(" | ")}`);
  }
  if (!options.allowConsoleWarn && consoleWarnings.length > 0) {
    unexpected.push(`console.warn (${consoleWarnings.length}): ${consoleWarnings.map(a => a.map(String).join(" ")).join(" | ")}`);
  }
  if (unexpected.length > 0) {
    throw new Error(`dom-harness: unexpected console output in scenario: ${unexpected.join("; ")}`);
  }
}
