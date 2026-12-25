import {expect, test} from "bun:test";
import {runInProcessScenario} from "../test-support/dom-harness";
import {createHaeryongClient, createLibraryManagerClient} from "./client";
import type {LibraryRequest} from "../platform/library-transport";

function runWikiScenario(scenario: string) {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {renderToStaticMarkup} from "react-dom/server";

    const frames = new Map();
    let frame, cursor, seen, effects, idCounter = 0;
    const changed = (previous, deps) =>
      !previous || previous.deps.length !== deps.length || deps.some((v, i) => !Object.is(v, previous.deps[i]));
    const exports = {...react};
    const hooks = {
      ...exports,
      useId() {
        const index = cursor++;
        if (!(index in frame)) frame[index] = "wid-" + (++idCounter);
        return frame[index];
      },
      useMemo(factory, deps) {
        const index = cursor++;
        if (changed(frame[index], deps)) frame[index] = {value: factory(), deps};
        return frame[index].value;
      },
      useCallback(value, deps) {
        const index = cursor++;
        if (changed(frame[index], deps)) frame[index] = {value, deps};
        return frame[index].value;
      },
      useRef(value) { return frame[cursor++] ??= {current: value}; },
      useState(value) {
        const store = frame, index = cursor++;
        if (!(index in store)) store[index] = typeof value === "function" ? value() : value;
        return [store[index], next => { store[index] = typeof next === "function" ? next(store[index]) : next; }];
      },
      useLayoutEffect(effect, deps) {
        const store = frame, index = cursor++, prior = store[index];
        if (!changed(prior, deps)) return;
        effects.push(() => {
          prior?.cleanup?.();
          const cleanup = effect();
          store[index] = {cleanup, deps};
        });
      },
      useEffect(effect, deps) {
        const store = frame, index = cursor++, prior = store[index];
        if (!changed(prior, deps)) return;
        effects.push(() => {
          prior?.cleanup?.();
          const cleanup = effect();
          store[index] = {cleanup, deps};
        });
      },
      useSyncExternalStore(_sub, getSnapshot) { return getSnapshot(); },
    };
    mock.module("react", () => hooks);

    const resolve = (node, path = "0") => {
      if (node === null || node === undefined || typeof node === "boolean" || typeof node === "string" || typeof node === "number") return node;
      if (Array.isArray(node)) return node.map((child, idx) => resolve(child, path + "." + idx));
      if (typeof node.type === "function") {
        const key = path + ":" + (node.type.name || "anon") + ":" + (node.key ?? "");
        seen.add(key);
        frame = frames.get(key) ?? [];
        frames.set(key, frame);
        cursor = 0;
        const out = node.type(node.props);
        return resolve(out, key);
      }
      if (node.props && "children" in node.props) {
        const nextChildren = resolve(node.props.children, path);
        return Array.isArray(nextChildren)
          ? react.cloneElement(node, undefined, ...nextChildren)
          : react.cloneElement(node, undefined, nextChildren);
      }
      return node;
    };

    const renderTree = (element) => {
      seen = new Set();
      effects = [];
      const tree = resolve(element);
      for (const [key, store] of [...frames.entries()]) {
        if (!seen.has(key)) {
          store.forEach(entry => entry?.cleanup?.());
          frames.delete(key);
        }
      }
      const pending = effects;
      effects = [];
      pending.forEach(fn => fn());
      return tree;
    };

    const flatten = value =>
      Array.isArray(value) ? value.flatMap(flatten)
      : value && typeof value === "object" && "props" in value ? [value, ...flatten(value.props.children)]
      : [];
    const textOf = value =>
      typeof value === "string" || typeof value === "number" ? String(value)
      : Array.isArray(value) ? value.map(textOf).join("")
      : value && typeof value === "object" && "props" in value ? textOf(value.props.children)
      : "";
    const ticks = async (n = 8) => { for (let i = 0; i < n; i++) await new Promise(r => setImmediate(r)); };

    try {
      ${scenario}
    } finally {
      for (const store of frames.values()) {
        store.forEach(entry => entry?.cleanup?.());
      }
      frames.clear();
    }
  `;
  return runInProcessScenario(script);
}

test("createLibraryManagerClient routes Manager* operations and wraps failures into LibraryReadError", async () => {
  const seen: string[] = [];
  const request: LibraryRequest = async (op, input) => {
    seen.push(op);
    if (op === "ManagerGetProviders") {
      expect(input).toEqual({workspace: "ws1"});
      return Response.json({
        ai_enabled: false,
        config_revision: 1,
        dolgorae_configured: false,
        dolgorae_ready: false,
        defaults: {manager: "codex"},
        items: [],
      });
    }
    return Response.json({code: "DENIED", class: "denied", retryable: false}, {status: 403});
  };
  const mgr = createLibraryManagerClient(request, "ws1", new AbortController().signal);
  const prov = await mgr.call("GetProviders", {});
  expect(prov.data.ai_enabled).toBe(false);
  await expect(mgr.call("ListRuns", {})).rejects.toMatchObject({code: "DENIED", status: 403});
  expect(seen).toEqual(["ManagerGetProviders", "ManagerListRuns"]);

  const consoleClient = createHaeryongClient(async (op) => {
    expect(op).toBe("ConsoleIdentity");
    return Response.json({
      data: {principal_id: "p", library_id: "l", scope: {kind: "owner"}, journalScopeId: "j", local_ingress: true},
    });
  }, "ws1");
  expect((await consoleClient.identity()).local_ingress).toBe(true);
});

test("WikiManagerView remote ingress shows Mac-local-only notice with zero Manager calls; identity failure shows retryable error", () => {
  return runWikiScenario(`
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");
    const {WikiManagerView} = await import("./frontend/src/library/wiki-manager.tsx");
    const calls = [];
    let failIdentity = true;
    const request = async (op) => {
      calls.push(op);
      if (op === "ConsoleIdentity") {
        if (failIdentity) {
          return Response.json({error: {code: "UNAVAILABLE", class: "unavailable", retryable: true}}, {status: 503});
        }
        return Response.json({data: {principal_id: "p", library_id: "l", scope: {kind: "owner"}, journalScopeId: "j", local_ingress: false}});
      }
      throw new Error("unexpected remote call: " + op);
    };
    const client = createHaeryongClient(request, "ws1");
    const el = react.createElement(WikiManagerView, {
      request, client, workspace: "ws1", desktop: false, onOpenPath() {},
    });

    // 1. Transient ConsoleIdentity 503 must show retryable access error, NOT false "Mac-local only".
    renderTree(el);
    await ticks();
    let tree = renderTree(el);
    let html = renderToStaticMarkup(tree);
    assert.ok(html.includes('data-wiki-manager-state="access-error"'), html);
    assert.ok(!html.includes("Mac 로컬에서만 사용할 수 있습니다"), html);

    // 2. Retry succeeds with local_ingress=false -> shows Mac-local-only notice with 0 Manager calls.
    failIdentity = false;
    const retryBtn = flatten(tree).find(n => n.type === "button" && textOf(n).includes("다시 시도"));
    retryBtn.props.onClick();
    renderTree(el);
    await ticks();
    tree = renderTree(el);
    html = renderToStaticMarkup(tree);
    assert.ok(html.includes('data-wiki-manager-state="remote-blocked"'), html);
    assert.ok(html.includes("Mac 로컬에서만 사용할 수 있습니다"), html);
    assert.ok(html.includes("E32-FB-001"), html);
    assert.ok(!calls.some(c => c.startsWith("Manager")), "must make 0 Manager* calls remotely: " + JSON.stringify(calls));
  `);
});

test("WikiManagerView Mac-local loopback covers real 202 run admission, 5xx outcome recovery, stale-base/blocked/412 proposals, multiline notes, and Step-Up", () => {
  return runWikiScenario(`
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");
    const {WikiManagerView} = await import("./frontend/src/library/wiki-manager.tsx");
    const projId = "10000000-0000-0000-0000-000000000001";
    const jobId = "10000000-0000-0000-0000-000000000002";
    const propId = "10000000-0000-0000-0000-000000000003";
    const propStaleId = "10000000-0000-0000-0000-000000000007";
    const noteId = "10000000-0000-0000-0000-000000000004";
    const draftId = "10000000-0000-0000-0000-000000000005";
    const docId = "10000000-0000-0000-0000-000000000006";
    const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

    let aiEnabled = false;
    let steppedUp = false;
    let admitFailMode = "none"; // "feature_not_ready" | "503_unavailable" | "429_after_uncertain" | "none"
    let approveFailMode = "412"; // "412" | "409_outcome_unknown" | "none"
    let deleteFail503Once = true;
    let noteListCalls = 0;
    let propEtag = '"prop-1"';
    const stepUpCalls = [];
    const managerCalls = [];
    const openedPaths = [];
    const admitKeys = [];
    const approveKeys = [];
    let deferredStepUpResolve = null;

    const request = async (op, input) => {
      if (op === "ConsoleIdentity") {
        return Response.json({data: {principal_id: "p", library_id: "l", scope: {kind: "owner"}, journalScopeId: "j", local_ingress: true}});
      }
      if (op === "Console" && input.path === "/api/v1/projects") {
        return Response.json({data: {items: [{project_id: projId, name: "Alpha Wiki", lifecycle: "active", revision: 1}], next_cursor: null}});
      }
      managerCalls.push([op, input]);
      if (op === "ManagerGetProviders") {
        return Response.json({
          ai_enabled: aiEnabled,
          config_revision: 3,
          dolgorae_configured: true,
          dolgorae_ready: aiEnabled,
          defaults: {judgment: "codex", manager: "codex", workspace_writing: "agy"},
          items: [{
            provider_id: "claude", driver_id: "claude-code", transport_id: "dolgorae", minimum_version: "2.0.0",
            version: "2.1.356 (Claude Code)", enabled: true, state: aiEnabled ? "ready" : "ai_disabled",
            reason: aiEnabled ? "" : "ai_disabled", authentication_mode: "oauth",
            approvals: ["read_scope", "web_search_present"], standing_agy_applied: true,
            web_search_present: true, workspace_file_deletion: false,
          }],
        });
      }
      if (op === "ManagerGetPersonas") {
        return Response.json({
          config_revision: 3,
          default_persona_id: "archivist",
          items: {archivist: {name: "Archivist", instructions: "Line 1\\nLine 2", driver: "codex"}},
          projects: {[projId]: {persona_ids: ["archivist"], default_persona_id: "archivist"}},
          role_contracts: [{session_kind: "manager", sha256: sha, byte_size: 420}],
        });
      }
      if (op === "ManagerListRuns") {
        return Response.json({
          items: [{
            job_id: jobId, scope_kind: "project", project_ids: [projId], provider_id: "codex",
            web_search: false, state: "completed", attempt_ids: ["att-42"], gates_passed: true,
            created_at: "2026-12-25T10:00:00Z", updated_at: "2026-12-25T10:05:00Z",
          }],
          next_cursor: null,
        });
      }
      if (op === "ManagerGetAttemptAudit") {
        return Response.json({
          attempt_id: "att-42", job_id: jobId, provider_id: "codex", web_search: false,
          state: "completed", active_approvals: ["read_scope"],
          dolgorae: {
            transport_id: "dolgorae", driver_id: "codex-app", session_kind: "manager",
            caller_ref: "aq:haeryong:attempt:att-42",
            daemon_binary: {version: "dolgorae v0.2.0", qualified: true},
            gates_passed: true,
            gates: [{gate: "read_scope", outcome: "approved_unverified", evidence: "unverified"}],
            exit_proof: {leader_exit: true, pgid_empty: "empty", workspace_capture_allowed: true},
            purge: {attempted: true, confirmed: true},
          },
        });
      }
      if (op === "ManagerAdmitRun") {
        assert.equal(input.confirmed, true);
        admitKeys.push(input.key);
        if (admitFailMode === "feature_not_ready") {
          admitFailMode = "none";
          return Response.json({code: "FEATURE_NOT_READY", class: "unavailable", retryable: false}, {status: 503});
        }
        if (admitFailMode === "503_unavailable") {
          admitFailMode = "429_after_uncertain";
          return Response.json({code: "UNAVAILABLE", class: "unavailable", retryable: true}, {status: 503});
        }
        if (admitFailMode === "429_after_uncertain") {
          admitFailMode = "none";
          return Response.json({code: "BUSY", class: "retry", retryable: true}, {status: 429});
        }
        // Real Haeryong 090b78e 202 shape: {origin, config_revision, jobs}
        return Response.json({
          origin: "manual",
          config_revision: 3,
          jobs: [{job_id: jobId, scope_kind: "library", project_ids: [], web_search: false, state: "queued", coalesced: false}],
        }, {status: 202});
      }
      if (op === "ManagerGetOperationOutcome") {
        return Response.json({operation_id: input.operation_id, state: "completed", original_status: 202});
      }
      if (op === "ManagerListProposals") {
        return Response.json({
          items: [
            {
              finding_id: propId, job_id: jobId, kind: "new_version_proposal", status: "blocked",
              reason: "attempt_no_final_output", approval_required: true, rationale: "Fix typo in intro",
              project_id: projId, document_id: docId, version_id: jobId, revision: 1, etag: propEtag,
              created_at: "2026-12-25T10:00:00Z", updated_at: "2026-12-25T10:00:00Z",
            },
            {
              finding_id: propStaleId, job_id: jobId, kind: "new_version_proposal", status: "proposed",
              approval_required: true, rationale: "Stale correction", project_id: projId,
              document_id: docId, version_id: jobId, revision: 1, etag: '"prop-stale"',
              created_at: "2026-12-25T10:00:00Z", updated_at: "2026-12-25T10:00:00Z",
            },
          ],
          next_cursor: null,
        });
      }
      if (op === "ManagerGetProposal") {
        if (input.proposal_id === propStaleId) {
          return Response.json({
            finding_id: propStaleId, job_id: jobId, kind: "new_version_proposal", status: "proposed",
            approval_required: true, rationale: "Stale correction", project_id: projId,
            document_id: docId, version_id: jobId, revision: 1, etag: '"prop-stale"',
            correction: {page_path: "index.html", before_text: "old", after_text: "new", target_version_id: jobId, base_is_current: false},
            created_at: "2026-12-25T10:00:00Z", updated_at: "2026-12-25T10:00:00Z",
          });
        }
        return Response.json({
          finding_id: propId, job_id: jobId, kind: "new_version_proposal", status: "blocked",
          reason: "attempt_no_final_output", approval_required: true, rationale: "Fix typo in intro",
          project_id: projId, document_id: docId, version_id: jobId, revision: 1, etag: propEtag,
          correction: {page_path: "index.html", before_text: "line A\\nline B", after_text: "line A\\nline B fixed", target_version_id: jobId, base_is_current: true},
          created_at: "2026-12-25T10:00:00Z", updated_at: "2026-12-25T10:00:00Z",
        });
      }
      if (op === "ManagerApproveProposal") {
        approveKeys.push(input.key);
        if (approveFailMode === "412") {
          approveFailMode = "409_outcome_unknown";
          propEtag = '"prop-2"';
          return Response.json({code: "PRECONDITION_FAILED", class: "refresh", retryable: false}, {status: 412});
        }
        if (approveFailMode === "409_outcome_unknown") {
          approveFailMode = "none";
          return Response.json({code: "OUTCOME_UNKNOWN", class: "reconcile", retryable: false}, {status: 409});
        }
        if (!steppedUp) {
          return Response.json({code: "STEP_UP_REQUIRED", class: "denied", retryable: false}, {status: 403});
        }
        assert.equal(input.if_match, '"prop-2"');
        assert.equal(input.confirmed, true);
        return Response.json({kind: "text_correction", finding_id: propId, draft_id: draftId, base_version_id: jobId, page_path: "index.html"});
      }
      if (op === "ManagerListNotes") {
        noteListCalls++;
        return Response.json({
          items: [{
            note_id: noteId, scope_kind: "library", scope_targets: [], kind: "위키 인수인계 메모",
            body_bytes: 42, origin_attempt_id: "att-42",
            created_at: "2026-12-25T10:00:00Z", expires_at: null, expired: false,
          }],
          next_cursor: null,
        });
      }
      if (op === "ManagerGetNote") {
        return Response.json({
          note_id: noteId, scope_kind: "library", scope_targets: [], kind: "위키 인수인계 메모",
          body: "Line 1 <script>alert(1)</script>\\nLine 2 \\u202Ebidi", origin_attempt_id: "att-42",
          created_at: "2026-12-25T10:00:00Z", expires_at: null,
        });
      }
      if (op === "ManagerDeleteNote") {
        if (deleteFail503Once) {
          deleteFail503Once = false;
          return Response.json({code: "UNAVAILABLE", class: "unavailable", retryable: true}, {status: 503});
        }
        if (!steppedUp) {
          return Response.json({code: "STEP_UP_REQUIRED", class: "denied", retryable: false}, {status: 403});
        }
        assert.equal(input.confirmed, true);
        return Response.json({note_id: noteId, deleted: true});
      }
      throw new Error("unexpected op: " + op);
    };

    const client = createHaeryongClient(request, "ws1");
    const stepUp = async (pw) => {
      stepUpCalls.push(pw);
      if (pw === "stale-in-flight") {
        await new Promise(resolve => { deferredStepUpResolve = resolve; });
      }
      steppedUp = true;
    };
    const el = react.createElement(WikiManagerView, {
      request, client, workspace: "ws1", desktop: false, stepUp,
      onOpenPath: p => openedPaths.push(p),
    });

    // 1. Providers tab renders real CLI version string with spaces/parens.
    renderTree(el);
    await ticks();
    renderTree(el);
    await ticks();
    renderTree(el);
    await ticks();
    let tree = renderTree(el);
    let html = renderToStaticMarkup(tree);
    assert.ok(html.includes('data-wiki-manager-state="local"'), html);
    assert.ok(html.includes("2.1.356 (Claude Code)"), html);

    const clickButton = (t, label, idx = 0) => {
      const btns = flatten(t).filter(n => n.type === "button" && textOf(n).includes(label));
      assert.ok(btns[idx], "button not found: " + label);
      btns[idx].props.onClick?.();
    };

    // 2. Runs tab: AI-disabled blocks admission; audit renders caller_ref + daemon version + mobile cards.
    clickButton(tree, "실행 및 게이트 감사");
    tree = renderTree(el);
    await ticks();
    tree = renderTree(el);
    const submitDisabled = flatten(tree).find(n => n.type === "button" && n.props.type === "submit");
    assert.equal(submitDisabled.props.disabled, true);
    clickButton(tree, "att-42");
    await ticks();
    tree = renderTree(el);
    html = renderToStaticMarkup(tree);
    assert.ok(html.includes("aq:haeryong:attempt:att-42") && html.includes("dolgorae v0.2.0") && html.includes("wiki-manager__audit-cards"), html);

    // Enable AI: submit button stays disabled until explicit provider-cost confirmation checkbox is checked.
    aiEnabled = true;
    clickButton(tree, "새로 고침");
    await ticks();
    tree = renderTree(el);
    const libCheckbox = flatten(tree).find(n => n.type === "input" && n.props.type === "checkbox");
    libCheckbox.props.onChange({target: {checked: true}});
    tree = renderTree(el);
    assert.equal(flatten(tree).find(n => n.type === "button" && n.props.type === "submit").props.disabled, true, "AdmitRun submit must require explicit provider-cost confirmation");
    const confirmCostBox = flatten(tree).find(n => n.type === "input" && n.props["data-wiki-admit-confirm"] === "true");
    confirmCostBox.props.onChange({target: {checked: true}});
    tree = renderTree(el);

    // Deterministic 503 FEATURE_NOT_READY must NOT show uncertain outcome lookup button.
    admitFailMode = "feature_not_ready";
    flatten(tree).find(n => n.type === "form" && n.props["aria-label"] === "새 매니저 실행 시작").props.onSubmit({preventDefault() {}});
    await ticks();
    tree = renderTree(el);
    assert.ok(!renderToStaticMarkup(tree).includes("처리 결과 확인"), "503 FEATURE_NOT_READY is deterministic and must not show outcome lookup");

    // Transient 503 UNAVAILABLE retains key; subsequent 429 retry STILL preserves uncertain key & outcome lookup;
    // then checking completed outcome resets admitConfirmed to false!
    admitFailMode = "503_unavailable";
    flatten(tree).find(n => n.type === "form" && n.props["aria-label"] === "새 매니저 실행 시작").props.onSubmit({preventDefault() {}});
    await ticks();
    tree = renderTree(el);
    assert.ok(renderToStaticMarkup(tree).includes("처리 결과 확인"), "503 UNAVAILABLE must retain key and show outcome lookup button");
    // Retry hits 429 -> must reuse exact same key AND keep outcome lookup button visible!
    flatten(tree).find(n => n.type === "form" && n.props["aria-label"] === "새 매니저 실행 시작").props.onSubmit({preventDefault() {}});
    await ticks();
    tree = renderTree(el);
    assert.equal(admitKeys[1], admitKeys[2], "retrying uncertain AdmitRun must reuse the same idempotency_key");
    assert.ok(renderToStaticMarkup(tree).includes("처리 결과 확인"), "429 after uncertain attempt must preserve pending key and outcome lookup");
    // Resolve via GetOperationOutcome -> completes and resets admitConfirmed checkbox!
    clickButton(tree, "처리 결과 확인");
    await ticks();
    tree = renderTree(el);
    assert.equal(flatten(tree).find(n => n.type === "input" && n.props["data-wiki-admit-confirm"] === "true").props.checked, false,
      "completed outcome lookup must reset admitConfirmed");
    // Re-confirm and submit fresh AdmitRun -> receives real 202 {origin, config_revision, jobs}.
    flatten(tree).find(n => n.type === "input" && n.props["data-wiki-admit-confirm"] === "true").props.onChange({target: {checked: true}});
    tree = renderTree(el);
    flatten(tree).find(n => n.type === "form" && n.props["aria-label"] === "새 매니저 실행 시작").props.onSubmit({preventDefault() {}});
    await ticks();
    tree = renderTree(el);
    assert.ok(renderToStaticMarkup(tree).includes("매니저 실행이 접수되었습니다. (1)"), renderToStaticMarkup(tree));

    // 3. Proposals tab:
    // (a) Stale base_is_current=false shows warning and disables approve button.
    clickButton(tree, "제안 및 승인");
    tree = renderTree(el);
    await ticks();
    tree = renderTree(el);
    clickButton(tree, "상세 보기", 1); // stale proposal
    await ticks();
    tree = renderTree(el);
    html = renderToStaticMarkup(tree);
    assert.ok(html.includes('data-wiki-stale-base="true"'), html);
    const staleApproveBtn = flatten(tree).find(n => n.type === "button" && textOf(n).includes("승인 준비"));
    assert.equal(staleApproveBtn.props.disabled, true, "stale base_is_current=false must disable approve button");

    // (b) Blocked attempt_no_final_output IS approvable; confirm panel itself displays target document_id & project_id;
    //     412 auto-refreshes ETag to "prop-2"; 409 OUTCOME_UNKNOWN shows outcome lookup & reuses same idempotency_key on retry;
    //     closing detail panel clears Step-Up state cleanly!
    clickButton(tree, "상세 보기", 0);
    await ticks();
    tree = renderTree(el);
    html = renderToStaticMarkup(tree);
    assert.ok(html.includes('data-wiki-blocked-override="true"'), html);
    assert.ok(html.includes("line A\\nline B"), "multiline before_text must preserve newline");
    clickButton(tree, "승인 준비");
    tree = renderTree(el);
    const confirmRegion = flatten(tree).find(n => n.type === "div" && n.props["aria-label"] === "제안 승인 확정");
    assert.ok(confirmRegion && textOf(confirmRegion).includes(docId) && textOf(confirmRegion).includes(projId),
      "approval confirmation panel must display target document_id and project_id directly");

    // Attempt 1: hits 412 -> refreshes ETag to "prop-2"
    clickButton(tree, "제안 승인 확정");
    await ticks();
    tree = renderTree(el);
    assert.ok(textOf(tree).includes('"prop-2"'), "412 must auto-refresh fresh ETag");

    // Attempt 2: hits 409 OUTCOME_UNKNOWN -> MUST be classified as uncertain (NOT conflict), showing outcome lookup button!
    clickButton(tree, "승인 준비");
    tree = renderTree(el);
    clickButton(tree, "제안 승인 확정");
    await ticks();
    tree = renderTree(el);
    assert.ok(renderToStaticMarkup(tree).includes("처리 결과 확인"), "409 OUTCOME_UNKNOWN must show outcome lookup button");

    // Attempt 3 (retry of uncertain approval): MUST reuse exact same idempotency_key from Attempt 2, then hits 403 STEP_UP_REQUIRED!
    clickButton(tree, "제안 승인 확정");
    await ticks();
    tree = renderTree(el);
    assert.equal(approveKeys[1], approveKeys[2], "retrying uncertain ApproveProposal must reuse the same idempotency_key");
    let stepUpForm = flatten(tree).find(n => n.type === "form" && n.props["aria-label"] === "비밀번호 확인");
    assert.ok(stepUpForm);

    // Closing proposal detail WHILE Step-Up is in flight must cancel stale onVerified callback (no ghost approval)!
    const stalePwInput = flatten(stepUpForm).find(n => n.type === "input" && n.props.type === "password");
    stalePwInput.props.ref.current = {value: "stale-in-flight"};
    const inFlightStepUp = stepUpForm.props.onSubmit({preventDefault() {}});
    const approveCountBeforeClose = approveKeys.length;
    clickButton(tree, "닫기");
    tree = renderTree(el);
    assert.ok(!flatten(tree).find(n => n.type === "form" && n.props["aria-label"] === "비밀번호 확인"), "closing proposal must clear Step-Up form");
    deferredStepUpResolve?.();
    await inFlightStepUp;
    await ticks();
    assert.equal(approveKeys.length, approveCountBeforeClose, "stale in-flight Step-Up onVerified after close must be a NO-OP");

    // Reopen and complete Step-Up approval cleanly (reset steppedUp=false so we verify fresh Step-Up).
    steppedUp = false;
    clickButton(tree, "상세 보기", 0);
    await ticks();
    tree = renderTree(el);
    clickButton(tree, "승인 준비");
    tree = renderTree(el);
    clickButton(tree, "제안 승인 확정");
    await ticks();
    tree = renderTree(el);
    stepUpForm = flatten(tree).find(n => n.type === "form" && n.props["aria-label"] === "비밀번호 확인");
    assert.ok(stepUpForm);
    const pwInput = flatten(stepUpForm).find(n => n.type === "input" && n.props.type === "password");
    pwInput.props.ref.current = {value: "correct-password"};
    await stepUpForm.props.onSubmit({preventDefault() {}});
    await ticks();
    tree = renderTree(el);
    clickButton(tree, "생성된 초안 열기");
    assert.deepEqual(openedPaths, ["/drafts/" + draftId]);

    // 4. Personas tab copy honesty check.
    clickButton(tree, "페르소나");
    tree = renderTree(el);
    await ticks();
    tree = renderTree(el);
    html = renderToStaticMarkup(tree);
    assert.ok(html.includes("읽기 전용") && !html.includes("라이브러리 설정 패널에서"), html);

    // 5. Manager Notes tab: Korean spaced kind, multiline body preserves \\n while escaping <script> and bidi,
    //    closing note clears Step-Up state, then Step-Up delete works.
    steppedUp = false;
    clickButton(tree, "매니저 노트");
    tree = renderTree(el);
    await ticks();
    tree = renderTree(el);
    clickButton(tree, "본문 보기");
    await ticks();
    tree = renderTree(el);
    html = renderToStaticMarkup(tree);
    assert.ok(html.includes("위키 인수인계 메모"), html);
    assert.ok(html.includes("&lt;script&gt;alert(1)&lt;/script&gt;\\nLine 2 \\\\u{202E}bidi"), "must preserve newline while escaping HTML and bidi: " + html);
    assert.ok(!html.includes("<script>"));
    // First DeleteNote hits 503 -> displays uncertain-outcome notice and refreshes notes list!
    const notesBeforeUncertain = noteListCalls;
    clickButton(tree, "노트 삭제");
    tree = renderTree(el);
    clickButton(tree, "노트 삭제 확정");
    await ticks();
    tree = renderTree(el);
    assert.ok(renderToStaticMarkup(tree).includes("삭제 결과를 확인할 수 없습니다"), "503 DeleteNote must show uncertain notice");
    assert.ok(noteListCalls > notesBeforeUncertain, "503 DeleteNote must trigger notes list refresh");

    // Second DeleteNote hits 403 STEP_UP_REQUIRED -> close clears Step-Up -> reopen & complete Step-Up delete.
    clickButton(tree, "노트 삭제");
    tree = renderTree(el);
    clickButton(tree, "노트 삭제 확정");
    await ticks();
    tree = renderTree(el);
    let noteStepUp = flatten(tree).find(n => n.type === "form" && n.props["aria-label"] === "비밀번호 확인");
    assert.ok(noteStepUp);
    // Closing note panel clears Step-Up state.
    clickButton(tree, "닫기");
    tree = renderTree(el);
    assert.ok(!flatten(tree).find(n => n.type === "form" && n.props["aria-label"] === "비밀번호 확인"), "closing note must clear Step-Up form");
    // Reopen and delete with Step-Up.
    clickButton(tree, "본문 보기");
    await ticks();
    tree = renderTree(el);
    clickButton(tree, "노트 삭제");
    tree = renderTree(el);
    clickButton(tree, "노트 삭제 확정");
    await ticks();
    tree = renderTree(el);
    noteStepUp = flatten(tree).find(n => n.type === "form" && n.props["aria-label"] === "비밀번호 확인");
    assert.ok(noteStepUp);
    const notePwInput = flatten(noteStepUp).find(n => n.type === "input" && n.props.type === "password");
    notePwInput.props.ref.current = {value: "note-password"};
    await noteStepUp.props.onSubmit({preventDefault() {}});
    await ticks();
    assert.deepEqual(stepUpCalls, ["stale-in-flight", "correct-password", "note-password"]);
  `);
});
