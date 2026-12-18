import {describe, expect, test} from "bun:test";
import {execFileSync} from "node:child_process";
import {fileURLToPath} from "node:url";
import {renderToStaticMarkup} from "react-dom/server";
import {AppShell, buildShellNavGroups, summarizeToolHealth} from "./app-shell";
import {CommandPalette, filterCommandItems, stepCommandIndex, type CommandPaletteItem} from "./command-palette";
import {resolveVisibleFocusFallback, trapModalTabKey} from "./modal-focus";
import type {ToolHealthQuery} from "../tool-health";

describe("AppShell & CommandPalette", () => {
  test("renders Gul v0.2 brand, direct tool names, grouped nav, WorkspacePicker, and unified health summary", () => {
    const tools: ToolHealthQuery = {
      isPending: false,
      isError: false,
      data: {
        tools: [
          {toolId: "podway", health: "compatible", registration: {enabled: true}},
          {toolId: "gaori", health: "compatible", registration: {enabled: true}},
          {toolId: "mulgae", health: "unavailable", registration: {enabled: true}},
        ],
      },
    };
    const html = renderToStaticMarkup(
      <AppShell
        route={{kind: "cockpit", area: "workflows", workspaceId: "ws-1"}}
        showSessionLinks={true}
        browserOnline={true}
        connected={true}
        workspaces={[
          {workspaceId: "ws-1", displayName: "Gul Main"},
          {workspaceId: "ws-hidden", displayName: "Secret", hidden: true},
        ]}
        selectedWorkspaceId="ws-1"
        onWorkspaceChange={() => {}}
        tools={tools}
        navigate={() => {}}
        onSelectRoute={() => {}}
      >
        <p>본문 영역</p>
      </AppShell>,
    );

    expect(html).toContain("Gul");
    expect(html).toContain("v0.2");
    expect(html).not.toContain("Gul Cockpit");
    expect(html).not.toContain("v2.0");

    // Direct tool names and grouped nav sections
    expect(html).toContain("세션·실행");
    expect(html).toContain("품질·관측");
    expect(html).toContain("지식·협업");
    expect(html).toContain("시스템");
    expect(html).toContain(">Podway<");
    expect(html).toContain(">Gaori<");
    expect(html).toContain(">Mulgae<");
    expect(html).not.toContain(">워크플로<");
    expect(html).not.toContain(">점검<");
    expect(html).not.toContain(">리뷰<");

    // Desktop sidebar, Tablet rail, Mobile 1-row bottom bar
    expect(html).toContain("gul-sidebar");
    expect(html).toContain("gul-tablet-rail");
    expect(html).toContain("gul-bottom-bar");
    expect(html).toContain("더보기");
    expect(html).toContain("⌘K");
    expect(html).toContain("Gul Main");
    expect(html).not.toContain("ws-hidden");

    // Unified connection & tool health summary linking to /settings/tools
    expect(html).toContain("연결됨");
    expect(html).toContain("도구 2/3 정상");
    expect(html).toContain('href="/settings/tools"');
    expect(html).toContain('href="/cockpit/workflows?workspace=ws-1" class="gul-nav-link" aria-current="page"');
  });

  test("hides Dolgorae session routes when showSessionLinks is false (D50)", () => {
    const groups = buildShellNavGroups({showSessionLinks: false, route: {kind: "workspaces"}});
    const ids = groups.flatMap(g => g.items.map(i => i.id));
    expect(ids).not.toContain("inbox");
    expect(ids).not.toContain("sessions");
    expect(ids).not.toContain("roles");
    expect(ids).not.toContain("new");
    expect(ids).toContain("workspaces");
    expect(ids).toContain("workflows");
    expect(ids).toContain("checks");
    expect(ids).toContain("reviews");

    const html = renderToStaticMarkup(
      <AppShell
        route={{kind: "workspaces"}}
        showSessionLinks={false}
        browserOnline={true}
        connected={false}
        dolgoraeDisabled={true}
        navigate={() => {}}
        onSelectRoute={() => {}}
      >
        <p>워크스페이스</p>
      </AppShell>,
    );
    expect(html).toContain("Dolgorae 비활성");
    expect(html).not.toContain("세션 트리");
    expect(html).not.toContain("새 세션");
  });

  test("summarizeToolHealth handles checking, error, ok, and degraded states", () => {
    expect(summarizeToolHealth(undefined).tone).toBe("checking");
    expect(summarizeToolHealth({isPending: true, isError: false}).tone).toBe("checking");
    expect(summarizeToolHealth({isPending: false, isError: true}).tone).toBe("error");
    expect(summarizeToolHealth({
      isPending: false,
      isError: false,
      data: {tools: [{toolId: "podway", health: "compatible"}]},
    })).toEqual({ready: 1, total: 1, tone: "ok", label: "도구 1/1 정상"});
    expect(summarizeToolHealth({
      isPending: false,
      isError: false,
      data: {tools: [{toolId: "podway", health: "compatible"}, {toolId: "gaori", health: "absent"}]},
    })).toEqual({ready: 1, total: 2, tone: "degraded", label: "도구 1/2 정상"});
  });

  test("CommandPalette renders accessible dialog/combobox/listbox and filters & steps cleanly", () => {
    const items: CommandPaletteItem[] = [
      {id: "nav:workflows", label: "Podway", group: "품질·관측", keywords: "podway workflows", onSelect: () => {}},
      {id: "nav:checks", label: "Gaori", group: "품질·관측", keywords: "gaori checks", onSelect: () => {}},
      {id: "ws:gul", label: "Gul Repo", group: "전역 워크스페이스", onSelect: () => {}},
    ];

    expect(filterCommandItems(items, "")).toHaveLength(3);
    expect(filterCommandItems(items, "gaori").map(i => i.id)).toEqual(["nav:checks"]);
    expect(filterCommandItems(items, "워크스페이스").map(i => i.id)).toEqual(["ws:gul"]);
    expect(filterCommandItems(items, "nonexistent")).toHaveLength(0);

    expect(stepCommandIndex(3, 0, "ArrowDown")).toBe(1);
    expect(stepCommandIndex(3, 2, "ArrowDown")).toBe(0);
    expect(stepCommandIndex(3, 0, "ArrowUp")).toBe(2);
    expect(stepCommandIndex(3, 1, "Home")).toBe(0);
    expect(stepCommandIndex(3, 1, "End")).toBe(2);
    expect(stepCommandIndex(0, 0, "ArrowDown")).toBeUndefined();

    expect(renderToStaticMarkup(<CommandPalette open={false} items={items} onClose={() => {}} />)).toBe("");

    const openHtml = renderToStaticMarkup(<CommandPalette open={true} items={items} onClose={() => {}} />);
    expect(openHtml).toContain('role="dialog"');
    expect(openHtml).toContain('aria-modal="true"');
    expect(openHtml).toContain('role="combobox"');
    expect(openHtml).toContain('role="listbox"');
    expect(openHtml).toContain('role="option"');
    expect(openHtml).toContain("Podway");
    expect(openHtml).toContain("Gaori");
    expect(openHtml).toContain("Gul Repo");
  });

  test("Cmd+K -> Cmd+K toggles CommandPalette closed without overwriting opener and restores focus", () => {
    const repoRoot = fileURLToPath(new URL("../../..", import.meta.url));
    const script = `
      import {mock} from "bun:test";
      import {strict as assert} from "node:assert";
      import * as react from "react";

      const store = [];
      let cursor = 0;
      const pendingEffects = [];
      const changed = (prev, deps) => !prev || prev.deps.length !== deps.length || deps.some((v, i) => !Object.is(v, prev.deps[i]));
      const hooks = {
        ...react,
        useId() { const i = cursor++; return store[i] ??= "id-" + i; },
        useRef(val) { return store[cursor++] ??= {current: val}; },
        useState(init) {
          const i = cursor++;
          if (!(i in store)) store[i] = typeof init === "function" ? init() : init;
          return [store[i], next => { store[i] = typeof next === "function" ? next(store[i]) : next; }];
        },
        useMemo(fn, deps) {
          const i = cursor++;
          if (changed(store[i], deps)) store[i] = {val: fn(), deps};
          return store[i].val;
        },
        useEffect(fn, deps) {
          const i = cursor++;
          if (changed(store[i], deps)) pendingEffects.push(() => { store[i]?.cleanup?.(); store[i] = {cleanup: fn(), deps}; });
        },
      };
      mock.module("react", () => hooks);

      let focusCalls = [];
      const openerButton = {tag: "opener", focus() { focusCalls.push("opener"); }};
      const paletteInput = {tag: "input", focus() { focusCalls.push("input"); }};
      let activeEl = openerButton;
      const doc = Object.assign(new EventTarget(), {
        get activeElement() { return activeEl; },
      });
      globalThis.document = doc;
      delete globalThis.requestAnimationFrame;

      const {AppShell} = await import("./frontend/src/components/app-shell.tsx");
      const {CommandPalette} = await import("./frontend/src/components/command-palette.tsx");

      function render() {
        cursor = 0;
        const tree = AppShell({
          route: {kind: "inbox"},
          showSessionLinks: true,
          browserOnline: true,
          connected: true,
          navigate() {},
          onSelectRoute() {},
          children: null,
        });
        while (pendingEffects.length) pendingEffects.shift()();
        return tree;
      }

      const findCommandPalette = node => {
        if (!node || typeof node !== "object") return undefined;
        if (Array.isArray(node)) { for (const c of node) { const r = findCommandPalette(c); if (r) return r; } return undefined; }
        if (node.type === CommandPalette) return node;
        return findCommandPalette(node.props?.children);
      };

      // 1. Initial render: closed
      let tree = render();
      assert.equal(findCommandPalette(tree)?.props?.open, false);

      // 2. First Cmd+K while openerButton is active: opens palette
      const evt1 = Object.assign(new Event("keydown"), {key: "k", metaKey: true, ctrlKey: false, altKey: false});
      doc.dispatchEvent(evt1);
      tree = render();
      assert.equal(findCommandPalette(tree)?.props?.open, true);

      // 3. Simulate focus inside the open CommandPalette search <input>, then second Cmd+K
      activeEl = paletteInput;
      const evt2 = Object.assign(new Event("keydown"), {key: "k", metaKey: true, ctrlKey: false, altKey: false});
      doc.dispatchEvent(evt2);
      tree = render();
      assert.equal(findCommandPalette(tree)?.props?.open, false);
      assert.deepEqual(focusCalls, ["opener"]);
    `;
    const result = execFileSync(process.execPath, ["-e", script], {cwd: repoRoot, encoding: "utf8"});
    expect(result).toBe("");
  });

  test("trapModalTabKey wraps Tab/Shift+Tab and brings outside focus back inside dialog", () => {
    const focused: string[] = [];
    const makeBtn = (id: string) => ({
      id,
      hasAttribute: () => false,
      closest: () => null,
      focus: () => focused.push(id),
    });
    const first = makeBtn("first");
    const middle = makeBtn("middle");
    const last = makeBtn("last");
    const container = {
      querySelectorAll: () => [first, middle, last],
      contains: (el: unknown) => el === first || el === middle || el === last,
      focus: () => focused.push("container"),
    } as unknown as HTMLElement;

    const origDoc = globalThis.document;
    let active: unknown = last;
    (globalThis as unknown as {document: {activeElement: unknown}}).document = {
      get activeElement() {
        return active;
      },
    };
    try {
      let prevented = 0;
      expect(trapModalTabKey(container, {key: "Tab", shiftKey: false, preventDefault: () => { prevented++; }})).toBe(true);
      expect(prevented).toBe(1);
      expect(focused.at(-1)).toBe("first");

      active = first;
      expect(trapModalTabKey(container, {key: "Tab", shiftKey: true, preventDefault: () => { prevented++; }})).toBe(true);
      expect(prevented).toBe(2);
      expect(focused.at(-1)).toBe("last");

      active = middle;
      expect(trapModalTabKey(container, {key: "Tab", shiftKey: false, preventDefault: () => { prevented++; }})).toBe(false);
      expect(prevented).toBe(2);

      active = null;
      expect(trapModalTabKey(container, {key: "Tab", shiftKey: false, preventDefault: () => { prevented++; }})).toBe(true);
      expect(focused.at(-1)).toBe("first");
    } finally {
      (globalThis as unknown as {document: typeof origDoc}).document = origDoc;
    }
  });

  test("Sheet/Drawer overlays trap Tab, mark background inert, and restore persistent opener from inner Cmd+K", () => {
    const repoRoot = fileURLToPath(new URL("../../..", import.meta.url));
    const script = `
      import {mock} from "bun:test";
      import {strict as assert} from "node:assert";
      import * as react from "react";

      const store = [];
      let cursor = 0;
      const pendingEffects = [];
      const changed = (prev, deps) => !prev || prev.deps.length !== deps.length || deps.some((v, i) => !Object.is(v, prev.deps[i]));
      const hooks = {
        ...react,
        useId() { const i = cursor++; return store[i] ??= "id-" + i; },
        useRef(val) { return store[cursor++] ??= {current: val}; },
        useCallback(fn) { return fn; },
        useState(init) {
          const i = cursor++;
          if (!(i in store)) store[i] = typeof init === "function" ? init() : init;
          return [store[i], next => { store[i] = typeof next === "function" ? next(store[i]) : next; }];
        },
        useMemo(fn, deps) {
          const i = cursor++;
          if (changed(store[i], deps)) store[i] = {val: fn(), deps};
          return store[i].val;
        },
        useEffect(fn, deps) {
          const i = cursor++;
          if (changed(store[i], deps)) pendingEffects.push(() => { store[i]?.cleanup?.(); store[i] = {cleanup: fn(), deps}; });
        },
      };
      mock.module("react", () => hooks);

      const focusLog = [];
      let activeEl = null;
      const doc = Object.assign(new EventTarget(), {
        get activeElement() { return activeEl; },
      });
      globalThis.document = doc;
      delete globalThis.requestAnimationFrame;

      const {AppShell} = await import("./frontend/src/components/app-shell.tsx");
      const {CommandPalette} = await import("./frontend/src/components/command-palette.tsx");

      const findNode = (node, pred) => {
        if (!node || typeof node !== "object") return undefined;
        if (Array.isArray(node)) { for (const c of node) { const r = findNode(c, pred); if (r) return r; } return undefined; }
        if (pred(node)) return node;
        return findNode(node.props?.children, pred);
      };

      const makeFakeRefTarget = name => ({
        tag: name,
        hasAttribute: () => false,
        closest: () => null,
        focus() { focusLog.push(name); activeEl = this; },
      });
      const sheetTriggerEl = makeFakeRefTarget("sheetTrigger");
      const sheetCloseEl = makeFakeRefTarget("sheetClose");
      const innerCmdkTrigger = makeFakeRefTarget("innerCmdkTrigger");
      const sheetDialogEl = {
        querySelectorAll: () => [sheetCloseEl, innerCmdkTrigger],
        contains: el => el === sheetCloseEl || el === innerCmdkTrigger,
        focus() { focusLog.push("sheetDialog"); activeEl = this; },
      };

      function attachRefs(tree) {
        const sheetTrigger = findNode(tree, n => n.props?.className?.includes("gul-bottom-bar__more"));
        if (sheetTrigger?.ref) sheetTrigger.ref.current = sheetTriggerEl;
        const sheetDialog = findNode(tree, n => n.props?.className === "gul-sheet");
        if (sheetDialog?.ref) sheetDialog.ref.current = sheetDialogEl;
        const sheetClose = findNode(tree, n => n.props?.className === "gul-sheet__close");
        if (sheetClose?.ref) sheetClose.ref.current = sheetCloseEl;
      }

      function render() {
        cursor = 0;
        const tree = AppShell({
          route: {kind: "inbox"},
          showSessionLinks: true,
          browserOnline: true,
          connected: true,
          navigate() {},
          onSelectRoute() {},
          children: null,
        });
        attachRefs(tree);
        while (pendingEffects.length) pendingEffects.shift()();
        return tree;
      }

      let tree = render();
      const moreBtn = findNode(tree, n => n.props?.className?.includes("gul-bottom-bar__more"));
      moreBtn.props.onClick();
      tree = render();

      // Background containers become inert while Mobile Sheet is open & initial focus moves to close button.
      assert.equal(findNode(tree, n => n.props?.className === "read-main gul-main")?.props?.inert, true);
      assert.equal(focusLog.at(-1), "sheetClose");

      // Tab from last focusable item inside Sheet wraps back to sheetClose.
      activeEl = innerCmdkTrigger;
      let tabPrevented = false;
      doc.dispatchEvent(Object.assign(new Event("keydown"), {
        key: "Tab", shiftKey: false, preventDefault() { tabPrevented = true; },
      }));
      assert.equal(tabPrevented, true);
      assert.equal(focusLog.at(-1), "sheetClose");

      // Clicking CommandPalette button INSIDE Sheet records persistent sheetTriggerEl (NOT innerCmdkTrigger).
      const sheetControls = findNode(tree, n => n.props?.className === "gul-sheet__controls");
      const paletteBtnInsideSheet = findNode(sheetControls, n => n.props?.className === "gul-cmdk-trigger");
      paletteBtnInsideSheet.props.onClick({currentTarget: innerCmdkTrigger});
      tree = render();
      const palette = findNode(tree, n => n.type === CommandPalette);
      assert.equal(palette?.props?.open, true);
      assert.equal(palette?.props?.openerRef?.current, sheetTriggerEl);

      // Closing CommandPalette restores focus to persistent sheetTriggerEl.
      palette.props.onClose(true);
      tree = render();
      assert.equal(focusLog.at(-1), "sheetTrigger");
    `;
    const result = execFileSync(process.execPath, ["-e", script], {cwd: repoRoot, encoding: "utf8"});
    expect(result).toBe("");
  });

  test("CommandPalette ArrowDown/End calls scrollIntoView({block: 'nearest'}) on newly active option", () => {
    const repoRoot = fileURLToPath(new URL("../../..", import.meta.url));
    const script = `
      import {mock} from "bun:test";
      import {strict as assert} from "node:assert";
      import * as react from "react";

      const store = [];
      let cursor = 0;
      const pendingEffects = [];
      const changed = (prev, deps) => !prev || prev.deps.length !== deps.length || deps.some((v, i) => !Object.is(v, prev.deps[i]));
      const hooks = {
        ...react,
        useId() { const i = cursor++; return store[i] ??= "id-" + i; },
        useRef(val) { return store[cursor++] ??= {current: val}; },
        useCallback(fn) { return fn; },
        useState(init) {
          const i = cursor++;
          if (!(i in store)) store[i] = typeof init === "function" ? init() : init;
          return [store[i], next => { store[i] = typeof next === "function" ? next(store[i]) : next; }];
        },
        useMemo(fn, deps) {
          const i = cursor++;
          if (changed(store[i], deps)) store[i] = {val: fn(), deps};
          return store[i].val;
        },
        useEffect(fn, deps) {
          const i = cursor++;
          if (changed(store[i], deps)) pendingEffects.push(() => { store[i]?.cleanup?.(); store[i] = {cleanup: fn(), deps}; });
        },
      };
      mock.module("react", () => hooks);

      globalThis.document = Object.assign(new EventTarget(), {activeElement: null});
      delete globalThis.requestAnimationFrame;

      const {CommandPalette} = await import("./frontend/src/components/command-palette.tsx");
      const items = [
        {id: "a", label: "First", group: "G", onSelect() {}},
        {id: "b", label: "Second", group: "G", onSelect() {}},
        {id: "c", label: "Third", group: "G", onSelect() {}},
      ];
      const scrollCalls = [];

      const findNode = (node, pred) => {
        if (!node || typeof node !== "object") return undefined;
        if (Array.isArray(node)) { for (const c of node) { const r = findNode(c, pred); if (r) return r; } return undefined; }
        if (pred(node)) return node;
        return findNode(node.props?.children, pred);
      };

      function collectOptions(node, out = []) {
        if (!node || typeof node !== "object") return out;
        if (Array.isArray(node)) { for (const c of node) collectOptions(c, out); return out; }
        if (node.props?.role === "option") out.push(node);
        return collectOptions(node.props?.children, out);
      }

      function render() {
        cursor = 0;
        const tree = CommandPalette({open: true, items, onClose() {}});
        for (const opt of collectOptions(tree)) {
          if (typeof opt.ref === "function") {
            const id = opt.props.id;
            opt.ref({scrollIntoView(arg) { scrollCalls.push({id, arg}); }});
          }
        }
        while (pendingEffects.length) pendingEffects.shift()();
        return tree;
      }

      let tree = render();
      const input = findNode(tree, n => n.type === "input");
      input.props.onKeyDown({
        key: "End",
        nativeEvent: {isComposing: false},
        keyCode: 35,
        preventDefault() {},
        stopPropagation() {},
      });
      tree = render();
      assert.equal(scrollCalls.length, 1);
      assert.ok(scrollCalls[0].id.endsWith("-c"));
      assert.deepEqual(scrollCalls[0].arg, {block: "nearest"});

      // M4: typing filter text resets active item to index 0 and scrolls it back into view
      const listNode = findNode(tree, n => n.props?.role === "listbox");
      const fakeList = {scrollTop: 420};
      listNode?.ref && (listNode.ref.current = fakeList);
      const nextInput = findNode(tree, n => n.type === "input");
      nextInput.props.onChange({target: {value: "First"}});
      tree = render();
      assert.equal(fakeList.scrollTop, 0);
      assert.equal(scrollCalls.length, 2);
      assert.ok(scrollCalls[1].id.endsWith("-a"));
      assert.deepEqual(scrollCalls[1].arg, {block: "nearest"});
    `;
    const result = execFileSync(process.execPath, ["-e", script], {cwd: repoRoot, encoding: "utf8"});
    expect(result).toBe("");
  });

  test("H1 & M2 AppShell propagates active workspace to /roles and /new links and never leaks removed/hidden raw URL workspace", () => {
    const groups = buildShellNavGroups({showSessionLinks: true, workspaceId: "ws-b", route: {kind: "inbox"}});
    const items = groups.flatMap(g => g.items);
    expect(items.find(i => i.id === "roles")?.href).toBe("/roles?workspace=ws-b");
    expect(items.find(i => i.id === "new")?.href).toBe("/new?workspace=ws-b");

    const hiddenHtml = renderToStaticMarkup(
      <AppShell
        route={{kind: "cockpit", area: "workflows", workspaceId: "ws-removed"}}
        showSessionLinks={true}
        browserOnline={true}
        connected={true}
        workspaces={[{workspaceId: "ws-1", displayName: "Visible One"}]}
        selectedWorkspaceId=""
        onWorkspaceChange={() => {}}
        navigate={() => {}}
        onSelectRoute={() => {}}
      >
        <p>content</p>
      </AppShell>,
    );
    expect(hiddenHtml).not.toContain("ws-removed");
  });

  test("M3 resolveVisibleFocusFallback skips disconnected or display:none openers and picks first visible target", () => {
    const hiddenByRect = {
      isConnected: true,
      hasAttribute: () => false,
      closest: () => null,
      getClientRects: () => [],
      focus: () => {},
    } as unknown as HTMLElement;
    const disconnected = {
      isConnected: false,
      hasAttribute: () => false,
      closest: () => null,
      getClientRects: () => [{width: 44, height: 44}],
      focus: () => {},
    } as unknown as HTMLElement;
    const visibleDrawerToggle = {
      isConnected: true,
      hasAttribute: () => false,
      closest: () => null,
      getClientRects: () => [{width: 44, height: 44}],
      focus: () => {},
    } as unknown as HTMLElement;
    expect(resolveVisibleFocusFallback(hiddenByRect, disconnected, visibleDrawerToggle)).toBe(visibleDrawerToggle);
  });
});
