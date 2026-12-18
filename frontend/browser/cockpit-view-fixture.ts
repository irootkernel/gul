import {expect} from "bun:test";
import {fileURLToPath} from "node:url";

// Keep hook stubs in a subprocess so other tests keep React's dispatcher.
export function runCockpitView(scenario: string) {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {docsSyncCopy as docs, usageCopy as usage, manualToolCopy, toolRegistryCopy, workflowsCopy as worktrees} from "./frontend/src/i18n/ko";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (previous, deps) => !previous || previous.deps.length !== deps.length || deps.some((value, i) => !Object.is(value, previous.deps[i]));
    const exports = {...react};
    const hooks = {...exports,
      useCallback(value, deps) {
        const index = cursor++;
        if (changed(frame[index], deps)) frame[index] = {value, deps};
        return frame[index].value;
      },
      useRef(value) {return frame[cursor++] ??= {current: value};},
      useId() {
        const index = cursor++;
        return frame[index] ??= "hook-id-" + frames.size + "-" + index;
      },
      useMemo(fn, deps) {
        const index = cursor++;
        if (changed(frame[index], deps)) frame[index] = {value: fn(), deps};
        return frame[index].value;
      },
      useState(value) {
        const store = frame, index = cursor++;
        if (!(index in store)) store[index] = value;
        return [store[index], next => {store[index] = typeof next === "function" ? next(store[index]) : next;}];
      },
      useEffect(effect, deps) {
        const store = frame, index = cursor++, prior = store[index];
        if (!changed(prior, deps)) return;
        effects.push(() => {
          prior?.cleanup?.();
          let cleanup = effect();
          if (!prior) { cleanup?.(); cleanup = effect(); }
          store[index] = {cleanup, deps};
        });
      },
      useSyncExternalStore(_subscribe, getSnapshot) {return getSnapshot();},
    };
    mock.module("react", () => hooks);
    globalThis.window = new EventTarget();
    globalThis.document = Object.assign(new EventTarget(), {visibilityState: "visible"});
    const query = {...await import("@tanstack/react-query")};
    const healthQueries = new Map();
    const workspaces = [{workspaceId: "work", displayName: "Work <b>\\u202e"}, {workspaceId: "other", displayName: "Other"},
      {workspaceId: "hidden", hidden: true}];
    mock.module("@tanstack/react-query", () => ({...query, useQuery(options) {
      if (options.queryKey[0] === "workspaces") return {isSuccess: true, data: {workspaces}};
      assert.equal(options.queryKey[0], "manual-settings-tools");
      assert.equal(options.refetchInterval, false);
      assert.equal(options.refetchOnWindowFocus, false);
      assert.equal(options.refetchOnReconnect, false);
      assert.notEqual(options.enabled, false);
      assert.equal(options.refetchOnMount, "always");
      assert.equal(options.staleTime, 0);
      assert.equal(options.retry, false);
      const key = JSON.stringify(options.queryKey);
      let state = healthQueries.get(key);
      if (!state) {
        state = {isPending: true, isFetching: false, completions: 0, async refetch() {
          state.isFetching = true;
          try {state.data = await options.queryFn({signal: new AbortController().signal}); state.isError = false; state.error = undefined;}
          catch (error) {state.isError = true; state.error = error;}
          finally {state.isFetching = false; state.isPending = false; state.completions++;}
        }};
        healthQueries.set(key, state);
      }
      const initialCompletions = hooks.useRef(state.completions).current;
      hooks.useEffect(() => {
        let retired = false;
        queueMicrotask(() => {if (!retired) void state.refetch();});
        return () => {retired = true;};
      }, [state]);
      return {...state, isFetchedAfterMount: state.completions > initialCompletions};
    }}));

    const controls = new Map();
    const labelTargets = new Map();
    function walk(node, path) {
      if (Array.isArray(node)) return node.map((child, i) => walk(child, path + "/" + i)).join("");
      if (typeof node === "string" || typeof node === "number") return String(node);
      if (!react.isValidElement(node)) return "";
      if (typeof node.type === "function") {
        const key = path + "/" + node.type.name + ":" + node.key;
        if (!frames.has(key)) frames.set(key, []);
        seen.add(key);
        frame = frames.get(key);
        cursor = 0;
        return walk(node.type(node.props), key);
      }
      const label = walk(node.props.children, path + "/" + String(node.type));
      if (node.type === "button") controls.set(label, node.props);
      if (node.type === "label") {
        const children = react.Children.toArray(node.props.children);
        const select = children.find(child => child?.type === "select");
        if (select) controls.set(children.filter(child => typeof child === "string").join("").trim(), select.props);
        if (node.props.htmlFor) labelTargets.set(node.props.htmlFor, label.trim());
      }
      if (node.type === "select" && node.props.id && labelTargets.has(node.props.id)) {
        controls.set(labelTargets.get(node.props.id), node.props);
      }
      return label;
    }
    async function draw(app) {
      let page;
      for (let i = 0; i < 4; i++) {
        controls.clear();
        labelTargets.clear();
        seen = new Set();
        effects = [];
        page = walk(app, "root");
        for (const [key, store] of frames) if (!seen.has(key)) {
          for (const record of store) record?.cleanup?.();
          frames.delete(key);
        }
        for (const effect of effects) effect();
        await new Promise(resolve => setImmediate(resolve));
      }
      return page;
    }
    function click(label) {
      const button = controls.get(label);
      assert.ok(button && !button.disabled, label);
      button.onClick();
    }
    function select(label, value) {controls.get(label).onChange({target: {value}});}
    const ref = b => "aq:git:worktree:" + b.repeat(64);
    const observed = second => "2026-12-08T01:02:" + second + "Z";
    const observedUtc = second => "2026-12-08 01:02:" + second + " UTC";
    const usageReply = (state, account, second = "00") => Response.json({state, ...(account === undefined ? {} : {
      observed_at: observed(second), data: {results: [{target_id: "t1", provider: "codex", account, status: "ok", used_percent: 0}]},
    })});
    const pulse = () => {
      window.dispatchEvent(new Event("focus"));
      document.visibilityState = "hidden";
      document.dispatchEvent(new Event("visibilitychange"));
      document.visibilityState = "visible";
      document.dispatchEvent(new Event("visibilitychange"));
      window.dispatchEvent(new Event("online"));
    };
    ${scenario}`;
  const child = Bun.spawnSync({cmd: [process.execPath, "--eval", script], cwd: fileURLToPath(new URL("../../", import.meta.url)),
    timeout: 10000, stdout: "pipe", stderr: "pipe"});
  expect({exit: child.exitCode, error: child.stderr.toString()}).toEqual({exit: 0, error: ""});
}
