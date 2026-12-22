import {create} from "@bufbuild/protobuf";
import {Code, ConnectError} from "@connectrpc/connect";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {ListToolsResponseSchema, SettingsValidationErrorSchema, ToolRowSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "./read-clients";
import {settingsKey} from "./settings";
import {runInProcessScenario} from "./test-support/dom-harness";
import {toolsKey, useToolHealth} from "./tool-health";
import {newToolRegistration, parseToolEnvironment, ToolRegistry, toolSaveErrorMessage, ToolSummary} from "./tool-registry";

function RegistryFixture({providerDisabled = false}: {providerDisabled?: boolean}) {
  const clients = {} as ReadClients;
  const tools = useToolHealth(clients);
  return <ToolRegistry clients={clients} tools={tools} providerDisabled={providerDisabled} workspaces={[]} disabled={false} settingsKey={settingsKey} />;
}

test("remote browser registry hides editing and omits disabled Dolgorae", () => {
  const query = new QueryClient();
  query.setQueryData(toolsKey, create(ListToolsResponseSchema, {
    desktop: false,
    revision: 2n,
    tools: [
      {toolId: "dolgorae", builtIn: true, health: "stopped"},
      {toolId: "haeryong", health: "absent"},
      {toolId: "podway", health: "registered", registration: newToolRegistration("podway")},
    ],
  }));
  const html = renderToStaticMarkup(
    <QueryClientProvider client={query}>
      <RegistryFixture providerDisabled />
    </QueryClientProvider>,
  );
  expect(html).toContain("도구 등록은 Mac의 Gul 앱에서 할 수 있습니다.");
  expect(html).not.toContain("편집");
  expect(html).not.toContain("Dolgorae");
  expect(html).toContain("Haeryong</strong> · 설치 경로 없음");
  expect(html).toContain("Podway</strong> · 등록됨 · 호환성 확인 전");
});

test("tool status error renders ErrorCard alert without leaking private details", () => {
  const row = create(ToolRowSchema, {toolId: "podway", health: "registered", registration: {locator: {path: "/private/fixture/bin"}}});
  const html = renderToStaticMarkup(<ToolSummary row={row} />);
  expect(html).not.toContain("/private/fixture");
  expect(parseToolEnvironment("BAD-NAME=1")).toBeUndefined();
  const wsErr = new ConnectError("invalid tool", Code.InvalidArgument, undefined, [
    {desc: SettingsValidationErrorSchema, value: create(SettingsValidationErrorSchema, {field: "workspace_ids", code: "workspace_not_attached"})},
  ]);
  expect(toolSaveErrorMessage(wsErr)).toContain("선택한 Workspace를 찾을 수 없습니다.");
});

test("desktop ToolRegistry handles CAS conflict, preserves draft, and saves Podway, Sorage, and Gaori", () => {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {create} from "@bufbuild/protobuf";
    import {Code, ConnectError} from "@connectrpc/connect";
    import {ListToolsResponseSchema, ToolRowSchema} from "./api/generated/ts/gul/v2/gul_pb";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    mock.module("react", () => ({...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useId() { const i = cursor++; return frame[i] ??= "hook-" + frames.size + "-" + i; },
      useMemo(fn, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: fn(), deps: d}; return frame[i].value; },
      useState(init) {
        const s = frame, i = cursor++;
        if (!(i in s)) s[i] = typeof init === "function" ? init() : init;
        return [s[i], next => { s[i] = typeof next === "function" ? next(s[i]) : next; }];
      },
      useEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
    }));
    let storedTools = create(ListToolsResponseSchema, {
      desktop: true,
      revision: 1n,
      tools: [
        create(ToolRowSchema, {toolId: "dolgorae", builtIn: true, health: "stopped"}),
        create(ToolRowSchema, {toolId: "podway", health: "unregistered"}),
        create(ToolRowSchema, {toolId: "sorage", health: "unregistered"}),
        create(ToolRowSchema, {toolId: "gaori", health: "unregistered"}),
      ],
    });
    let failConflict = true;
    let writes = 0;
    const toolsFailRef = {value: false};
    const queryMod = await import("@tanstack/react-query");
    mock.module("@tanstack/react-query", () => ({...queryMod,
      useQueryClient: () => ({
        cancelQueries: async () => {},
        setQueryData: (_key, value) => { storedTools = value; },
        invalidateQueries: async () => {},
      }),
    }));
    const {ToolRegistry} = await import("./frontend/src/tool-registry");
    const clients = {
      settings: {
        async saveTool({expectedRevision, registration}) {
          if (failConflict) {
            failConflict = false;
            throw new ConnectError("stale revision", Code.Aborted);
          }
          assert.equal(expectedRevision, storedTools.revision);
          writes++;
          const nextRows = storedTools.tools.map(row =>
            row.toolId === registration.toolId
              ? create(ToolRowSchema, {toolId: row.toolId, health: "compatible", registration})
              : row,
          );
          storedTools = create(ListToolsResponseSchema, {desktop: true, revision: storedTools.revision + 1n, tools: nextRows});
          return storedTools;
        },
      },
    };
    const toolsHandle = () => ({
      data: toolsFailRef.value ? undefined : storedTools,
      isPending: false,
      isFetching: false,
      isError: toolsFailRef.value,
      error: toolsFailRef.value ? new ConnectError("unavailable", Code.Unavailable) : undefined,
      async refetch() {
        if (toolsFailRef.value) return {isSuccess: false, data: undefined};
        storedTools = create(ListToolsResponseSchema, {...storedTools, revision: storedTools.revision + 1n});
        return {isSuccess: true, data: storedTools};
      },
    });
    const nodes = value => Array.isArray(value)
      ? value.flatMap(nodes)
      : react.isValidElement(value)
        ? [value, ...nodes(value.props?.children)]
        : [];
    const textOf = value => {
      if (value == null || typeof value === "boolean") return "";
      if (typeof value === "string" || typeof value === "number") return String(value);
      if (Array.isArray(value)) return value.map(textOf).join("");
      if (react.isValidElement(value)) return textOf(value.props?.children);
      return "";
    };
    function renderTree(node, keyPath) {
      if (Array.isArray(node)) return node.map((c, i) => renderTree(c, keyPath + "/" + i));
      if (!react.isValidElement(node)) return node;
      if (typeof node.type === "function") {
        const key = keyPath + "/" + node.type.name + ":" + String(node.key ?? "");
        if (!frames.has(key)) frames.set(key, []);
        seen.add(key); frame = frames.get(key); cursor = 0;
        return renderTree(node.type(node.props), key);
      }
      return react.cloneElement(node, {}, renderTree(node.props.children, keyPath + "/" + String(node.type)));
    }
    const draw = () => {
      let tree;
      for (let pass = 0; pass < 3; pass++) {
        seen = new Set(); effects = [];
        tree = renderTree(react.createElement(ToolRegistry, {
          clients,
          tools: toolsHandle(),
          workspaces: [],
          disabled: false,
          settingsKey: ["settings"],
        }), "root");
        for (const [k, store] of frames) if (!seen.has(k)) { for (const r of store) r?.cleanup?.(); frames.delete(k); }
        for (const e of effects) e();
      }
      return nodes(tree);
    };
    const button = (tree, label) => tree.find(n => n.type === "button" && textOf(n).trim() === label);
    const flush = async () => { for (let i = 0; i < 8; i++) await Promise.resolve(); };
    const inputByLabel = (tree, labelText) => {
      const lbl = tree.find(n => n.type === "label" && textOf(n).includes(labelText));
      assert.ok(lbl, "missing label: " + labelText);
      return nodes(lbl).find(n => n.type === "input" || n.type === "textarea");
    };

    // Tools fetch failure renders alert ErrorCard.
    toolsFailRef.value = true;
    let tree = draw();
    assert.ok(tree.some(n => textOf(n).includes("도구 상태를 불러오지 못했습니다.")));
    toolsFailRef.value = false;

    // Podway edit + CAS conflict keeps draft input until reviewLatest.
    tree = draw();
    button(tree, "Podway 편집").props.onClick();
    tree = draw();
    inputByLabel(tree, "절대 경로").props.onChange({target: {value: "/fixture/bin/podway"}});
    inputByLabel(tree, "고정 값").props.onChange({target: {value: "sha256:" + "a".repeat(64)}});
    tree = draw();
    await tree.find(n => n.type === "form").props.onSubmit({preventDefault() {}});
    tree = draw();
    assert.equal(writes, 0);
    assert.equal(inputByLabel(tree, "절대 경로").props.value, "/fixture/bin/podway");
    assert.ok(button(tree, "최신 도구 설정 확인"));
    button(tree, "최신 도구 설정 확인").props.onClick();
    await flush();
    tree = draw();
    await tree.find(n => n.type === "form").props.onSubmit({preventDefault() {}});
    await flush();
    tree = draw();
    assert.equal(writes, 1);
    assert.equal(storedTools.tools.find(t => t.toolId === "podway").registration.locator.path, "/fixture/bin/podway");

    // Sorage (root) and Gaori (binary + handshake argv) save cleanly.
    for (const [label, id, pinLabel, pin, kind] of [
      ["Sorage 편집", "sorage", "고정 값", "sha256:" + "b".repeat(64), "root"],
      ["Gaori 편집", "gaori", "최솟값 (포함)", "1", "binary"],
    ]) {
      button(tree, label).props.onClick();
      tree = draw();
      inputByLabel(tree, "절대 경로").props.onChange({target: {value: "/fixture/tools/" + id}});
      inputByLabel(tree, pinLabel).props.onChange({target: {value: pin}});
      if (id === "gaori") {
        inputByLabel(tree, "Handshake 인자").props.onChange({target: {value: "version\\n--contract\\n--json"}});
      }
      tree = draw();
      await tree.find(n => n.type === "form").props.onSubmit({preventDefault() {}});
      tree = draw();
      const saved = storedTools.tools.find(t => t.toolId === id).registration;
      assert.equal(saved.locator.kind, kind);
      assert.equal(saved.locator.path, "/fixture/tools/" + id);
      if (id === "gaori") {
        assert.deepEqual(saved.cli.handshakeArgv, ["version", "--contract", "--json"]);
      }
    }
    assert.equal(writes, 3);
  `;
  return runInProcessScenario(script);
});

test("DF-057 observed Podway digest adoption cancels cleanly, refuses stale writes, and updates only pin.value", () => {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {create} from "@bufbuild/protobuf";
    import {Code, ConnectError} from "@connectrpc/connect";
    import {ListToolsResponseSchema, ToolRowSchema} from "./api/generated/ts/gul/v2/gul_pb";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    mock.module("react", () => ({...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useId() { const i = cursor++; return frame[i] ??= "hook-" + frames.size + "-" + i; },
      useMemo(fn, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: fn(), deps: d}; return frame[i].value; },
      useState(init) {
        const s = frame, i = cursor++;
        if (!(i in s)) s[i] = typeof init === "function" ? init() : init;
        return [s[i], next => { s[i] = typeof next === "function" ? next(s[i]) : next; }];
      },
      useEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
    }));
    const {newToolRegistration, ToolRegistry} = await import("./frontend/src/tool-registry");
    const initialReg = newToolRegistration("podway");
    initialReg.locator.path = "/fixture/bin/podway";
    initialReg.workspaceIds = ["ws-1"];
    initialReg.pin.value = "sha256:" + "a".repeat(64);
    const beforeJSON = JSON.stringify(initialReg);
    let storedTools = create(ListToolsResponseSchema, {
      desktop: true,
      revision: 3n,
      tools: [create(ToolRowSchema, {
        toolId: "podway",
        health: "incompatible",
        registration: initialReg,
        observedContractManifestDigest: "sha256:" + "b".repeat(64),
      })],
    });
    let failConflict = true;
    let writes = 0;
    const queryMod = await import("@tanstack/react-query");
    mock.module("@tanstack/react-query", () => ({...queryMod,
      useQueryClient: () => ({
        cancelQueries: async () => {},
        setQueryData: (_key, value) => { storedTools = value; },
        invalidateQueries: async () => {},
      }),
    }));
    const clients = {
      settings: {
        async saveTool({expectedRevision, registration}) {
          if (failConflict) {
            failConflict = false;
            throw new ConnectError("stale digest", Code.Aborted);
          }
          assert.equal(expectedRevision, storedTools.revision);
          writes++;
          storedTools = create(ListToolsResponseSchema, {
            desktop: true,
            revision: storedTools.revision + 1n,
            tools: [create(ToolRowSchema, {toolId: "podway", health: "compatible", registration})],
          });
          return storedTools;
        },
      },
    };
    const toolsHandle = () => ({
      data: storedTools,
      isPending: false,
      isFetching: false,
      isError: false,
      async refetch() {
        storedTools = create(ListToolsResponseSchema, {
          desktop: true,
          revision: 4n,
          tools: [create(ToolRowSchema, {
            toolId: "podway",
            health: "incompatible",
            registration: storedTools.tools[0].registration,
            observedContractManifestDigest: "sha256:" + "c".repeat(64),
          })],
        });
        return {isSuccess: true, data: storedTools};
      },
    });
    const nodes = value => Array.isArray(value)
      ? value.flatMap(nodes)
      : react.isValidElement(value)
        ? [value, ...nodes(value.props?.children)]
        : [];
    const textOf = value => {
      if (value == null || typeof value === "boolean") return "";
      if (typeof value === "string" || typeof value === "number") return String(value);
      if (Array.isArray(value)) return value.map(textOf).join("");
      if (react.isValidElement(value)) return textOf(value.props?.children);
      return "";
    };
    function renderTree(node, keyPath) {
      if (Array.isArray(node)) return node.map((c, i) => renderTree(c, keyPath + "/" + i));
      if (!react.isValidElement(node)) return node;
      if (typeof node.type === "function") {
        const key = keyPath + "/" + node.type.name + ":" + String(node.key ?? "");
        if (!frames.has(key)) frames.set(key, []);
        seen.add(key); frame = frames.get(key); cursor = 0;
        return renderTree(node.type(node.props), key);
      }
      return react.cloneElement(node, {}, renderTree(node.props.children, keyPath + "/" + String(node.type)));
    }
    const draw = () => {
      let tree;
      for (let pass = 0; pass < 3; pass++) {
        seen = new Set(); effects = [];
        tree = renderTree(react.createElement(ToolRegistry, {
          clients,
          tools: toolsHandle(),
          workspaces: [],
          disabled: false,
          settingsKey: ["settings"],
        }), "root");
        for (const [k, store] of frames) if (!seen.has(k)) { for (const r of store) r?.cleanup?.(); frames.delete(k); }
        for (const e of effects) e();
      }
      return nodes(tree);
    };
    const button = (tree, label) => tree.find(n => n.type === "button" && textOf(n).trim() === label);
    const flush = async () => { for (let i = 0; i < 8; i++) await Promise.resolve(); };

    // Cancel performs zero writes.
    let tree = draw();
    button(tree, "관측된 다이제스트 채택").props.onClick();
    tree = draw();
    button(tree, "채택 취소").props.onClick();
    tree = draw();
    assert.equal(writes, 0);

    // Stale conflict performs zero writes and shows conflict copy.
    button(tree, "관측된 다이제스트 채택").props.onClick();
    tree = draw();
    button(tree, "다이제스트 채택 확인").props.onClick();
    await flush();
    tree = draw();
    assert.equal(writes, 0);
    assert.ok(tree.some(n => textOf(n).includes("도구 설정이 변경되었습니다. 최신 다이제스트를 확인해 주세요.")));

    // Refresh observed digest and confirm -> updates ONLY pin.value.
    button(tree, "최신 도구 설정 확인").props.onClick();
    await flush();
    tree = draw();
    button(tree, "관측된 다이제스트 채택").props.onClick();
    tree = draw();
    button(tree, "다이제스트 채택 확인").props.onClick();
    await flush();
    assert.equal(writes, 1);
    const expected = JSON.parse(beforeJSON);
    expected.pin.value = "sha256:" + "c".repeat(64);
    assert.equal(JSON.stringify(storedTools.tools[0].registration), JSON.stringify(expected));
  `;
  return runInProcessScenario(script);
});
