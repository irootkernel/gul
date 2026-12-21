import {expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {AnchorCorrelationTrigger, CorrelationLinks} from "./components/correlation-links";
import {ContextRefList} from "./context-refs";
import {
  canonicalCorrelationKey,
  createCorrelationClient,
  isAnchorContextRef,
  isPrivateHandleRef,
  isStrictPublicContextRef,
  isWirePublicContextRef,
  normalizeCorrelationRequest,
  type CorrelationLink,
} from "./correlation-client";
import {correlationTargetHref} from "./correlation-navigation";
import {DocsSyncObservation} from "./docs-sync-view";
import {parseHandoff} from "./handoffs-model";
import {correlationCopy} from "./i18n/ko";
import {parseMemoDetail, parseMemoSummary} from "./memos-model";
import {formatRoute, libraryConsoleRoute, libraryConsoleSection, readRoute} from "./read-router";
import {parseLock, parseResource, parseJob} from "./resources-model";
import {ResourcesObservation} from "./resources-view";
import {initialResources, type ResourcesState, type Section} from "./resources-watch";
import {ReviewsRunPanel} from "./reviews-run-panel";
import {parseInspection, parseStatus} from "./reviews-model";
import {inspectionB, observed_at, RunB, statusB} from "../browser/reviews-fixture";
import {jobDoc, lockDoc, resourceDoc} from "../browser/resources-fixture";

const validCommit40 = "a".repeat(40);
const validCommit64 = "b".repeat(64);
const validRepo64 = "c".repeat(64);
const docUuid = "10000000-0000-0000-0000-000000000001";
const verUuid = "10000000-0000-0000-0000-000000000002";
const jobUuid = "10000000-0000-0000-0000-000000000003";
const draftUuid = "10000000-0000-0000-0000-000000000004";
const longGaoriRunId = "scoped:" + "g".repeat(320);

test("B1 & Amendment 7: §7.2 exact 5 anchor forms, strict vs wire validation, and private-handle blocklist", () => {
  expect(isStrictPublicContextRef(`aq:git:commit:${validCommit40}`)).toBe(true);
  expect(isStrictPublicContextRef(`aq:git:commit:${validCommit64}`)).toBe(true);
  expect(isStrictPublicContextRef(`aq:git:repo:${validRepo64}`)).toBe(true);
  expect(isStrictPublicContextRef(`aq:git:worktree:${validRepo64}`)).toBe(true);
  expect(isStrictPublicContextRef("aq:podway:session:sess-1")).toBe(true);

  // Exact 5 §7.2 anchor forms matching Go correlation.IsAnchorRef:
  expect(isAnchorContextRef(`aq:git:commit:${validCommit40}`)).toBe(true);
  expect(isAnchorContextRef(`aq:git:repo:${validRepo64}`)).toBe(true);
  expect(isAnchorContextRef(`aq:git:worktree:${validRepo64}`)).toBe(true);
  expect(isAnchorContextRef("aq:aquarium:epic:E30")).toBe(true);
  expect(isAnchorContextRef("aq:aquarium:task:E30-T3")).toBe(true);
  // Non-anchor refs must return false:
  expect(isAnchorContextRef("aq:sorage:project:proj-1")).toBe(false);
  expect(isAnchorContextRef("aq:podway:session:sess-1")).toBe(false);

  // Short SHA & uppercase hex: rejected fail-closed by strict validator,
  // allowed on wire validator so GetCorrelationLinks can return HTTP 200 unresolved badge.
  expect(isStrictPublicContextRef("aq:git:commit:abc1234")).toBe(false);
  expect(isWirePublicContextRef("aq:git:commit:abc1234")).toBe(true);
  expect(isStrictPublicContextRef(`aq:git:commit:${"A".repeat(40)}`)).toBe(false);
  expect(isWirePublicContextRef(`aq:git:commit:${"A".repeat(40)}`)).toBe(true);
  expect(isStrictPublicContextRef("aq:git:repo:deadbeef")).toBe(false);
  expect(isStrictPublicContextRef("aq:git:worktree:deadbeef")).toBe(false);

  // Private handles, bare grant, double-percent-encoded handles, credentials, host paths blocked everywhere.
  const forbidden = [
    "aq:haepari:lock-request:req-1",
    "aq:haepari:lock_request:req-1",
    "aq:haepari:request-key:rk-1",
    "aq:haepari:grant:gr-1",
    "aq:haepari:grant-id:gr-2",
    "aq:sorage:mutation-key:mk-1",
    "aq:haeryong:plan-token:pt-1",
    "aq:haeryong:page-token:pg-1",
    "aq:gul:credential:cred-1",
    "aq:gul:token:tok-1",
    "aq:gul:local-path:p-1",
    "aq%3Ahaepari%3Alock-request%3Areq-1",
    "aq%253Ahaepari%253Agrant%253Agr-1",
    "Bearer sk-proj-abcdefghijklmnop",
    "ghp_1234567890abcdef",
    "https://user:pass@example.com/path",
    "/Users/draccoon/.dolgorae/state.db",
    "~/Library/Application Support/Gul",
    "file:///tmp/secret",
    "C:\\Users\\secret",
  ];
  for (const sample of forbidden) {
    expect(isPrivateHandleRef(sample)).toBe(true);
    expect(isWirePublicContextRef(sample)).toBe(false);
    expect(isStrictPublicContextRef(sample)).toBe(false);
  }
});

test("B4 & Amendment 6: >256B Gaori R1-27 record_id/?run= allowed up to 4096B while workspace/worktree/target_ref stay <=256B and worktree_ref omits when workspace empty", () => {
  const withoutWs = normalizeCorrelationRequest({
    target_ref: `aq:git:commit:${validCommit40}`,
    worktree_ref: "wt-1",
    is_anchor: true,
  });
  expect(withoutWs).toEqual({target_ref: `aq:git:commit:${validCommit40}`, is_anchor: true});
  expect("worktree_ref" in withoutWs!).toBe(false);

  const withWs = normalizeCorrelationRequest({
    target_ref: `aq:git:commit:${validCommit40}`,
    workspace_id: "ws-1",
    worktree_ref: "wt-1",
    is_anchor: true,
  });
  expect(withWs).toEqual({
    workspace_id: "ws-1",
    worktree_ref: "wt-1",
    target_ref: `aq:git:commit:${validCommit40}`,
    is_anchor: true,
  });

  // B4: >256B Gaori scoped run ID passes normalization, navigation, and router parsing up to 4096B.
  const longReq = normalizeCorrelationRequest({
    tool: "gaori",
    kind: "run",
    record_id: longGaoriRunId,
    workspace_id: "ws-1",
    worktree_ref: `aq:git:worktree:${validRepo64}`,
  });
  expect(longReq?.record_id).toBe(longGaoriRunId);
  const href = correlationTargetHref({
    direction: "outgoing",
    status: "resolved",
    tool: "gaori",
    kind: "run",
    record_id: longGaoriRunId,
    workspace_id: "ws-1",
    worktree_ref: `aq:git:worktree:${validRepo64}`,
  });
  expect(href).toBe(`/cockpit/checks?workspace=ws-1&worktree=${encodeURIComponent(`aq:git:worktree:${validRepo64}`)}&run=${encodeURIComponent(longGaoriRunId)}`);
  const parsed = readRoute(new URL(href!, "https://gul.test"));
  expect(parsed).toEqual({
    kind: "cockpit",
    area: "checks",
    workspaceId: "ws-1",
    target: {worktree: `aq:git:worktree:${validRepo64}`, run: longGaoriRunId},
  });

  // >4096B record_id and >256B workspace_id are rejected.
  expect(normalizeCorrelationRequest({tool: "gaori", kind: "run", record_id: "x".repeat(4097)})).toBeUndefined();
  expect(normalizeCorrelationRequest({tool: "gaori", kind: "run", record_id: "ok", workspace_id: "w".repeat(257)})).toBeUndefined();
  expect(readRoute({pathname: "/cockpit/checks", search: `?workspace=ws-1&run=${"x".repeat(4097)}`})).toEqual({
    kind: "cockpit",
    area: "checks",
    workspaceId: "ws-1",
  });

  expect(normalizeCorrelationRequest({tool: "gaebokchi", kind: "usage", record_id: "u1"})).toBeUndefined();
  expect(normalizeCorrelationRequest({tool: "haepari", kind: "lock-request", record_id: "lr1"})).toBeUndefined();
  expect(normalizeCorrelationRequest({tool: "haepari", kind: "lock_request", record_id: "lr1"})).toBeUndefined();
  expect(normalizeCorrelationRequest({target_ref: "aq:haepari:lock-request:req-1"})).toBeUndefined();
});

test("B2 & Amendment 1b: selection-scoped memo (0 extra calls during active refreshes, 1 fresh call on deselect -> re-select, 403 recovery, refcounted abort)", async () => {
  let calls = 0;
  let abortedSignals = 0;
  let dynamicReady = false;
  let denyEnabled = true;
  let releaseSlow!: (res: Response) => void;

  const client = createCorrelationClient(async (_op, rawInput, signal) => {
    const input = rawInput as {record_id?: string};
    calls++;
    signal.addEventListener("abort", () => { abortedSignals++; }, {once: true});
    if (input.record_id === "denied-run") {
      if (denyEnabled) return new Response("forbidden", {status: 403});
      return Response.json({links: [], truncated: false, observed_at: "2026-12-21T00:00:09Z"});
    }
    if (input.record_id === "slow-run") {
      return await new Promise<Response>((resolve, reject) => {
        releaseSlow = resolve;
        signal.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), {once: true});
      });
    }
    return Response.json({
      subject_ref: "aq:podway:session:s1",
      links: [
        {direction: "outgoing", status: "resolved", tool: "mulgae", kind: "run", record_id: "r1", workspace_id: "ws1", title: "Review 1"},
        ...(dynamicReady ? [{direction: "incoming", status: "resolved", tool: "gaori", kind: "run", record_id: longGaoriRunId, workspace_id: "ws1", title: "New Gaori Run"}] : []),
        // Private / excluded links must be stripped by client sanitization
        {direction: "outgoing", status: "resolved", tool: "gaebokchi", kind: "usage", record_id: "u1"},
        {direction: "outgoing", status: "resolved", tool: "haepari", kind: "lock_request", record_id: "lr1"},
        {direction: "outgoing", status: "unresolved", ref: "aq:haepari:lock-request:req-1", reason: "not_indexed"},
      ],
      truncated: false,
      observed_at: "2026-12-21T00:00:00Z",
    });
  });

  const req = {tool: "podway", kind: "podway_session", record_id: "s1", workspace_id: "ws1", worktree_ref: `aq:git:worktree:${validRepo64}`, active_tool: "podway"};
  const releaseSel1 = client.retain(req);
  const first = await client.load(req, new AbortController().signal);
  expect(first.kind).toBe("ok");
  if (first.kind === "ok") {
    expect(first.data.links).toHaveLength(1);
    expect(first.data.links[0]?.record_id).toBe("r1");
  }
  // (a) Simulate 5 active-view refreshes & same-commit remount while selected: 0 extra HTTP calls.
  for (let i = 0; i < 5; i++) {
    const hit = await client.load(req, new AbortController().signal);
    expect(hit.kind).toBe("ok");
  }
  // Same-commit remount (release + synchronous retain before microtask): still 0 extra calls!
  releaseSel1();
  const releaseSel1Remount = client.retain(req);
  await Promise.resolve();
  expect(client.peek(req)?.kind).toBe("ok");
  await client.load(req, new AbortController().signal);
  expect(calls).toBe(1);

  // (b) True deselect -> microtask eviction -> re-select: exactly 1 fresh call returning newly added >256B Gaori link!
  releaseSel1Remount();
  await Promise.resolve();
  expect(client.peek(req)).toBeUndefined();
  dynamicReady = true;
  const releaseSel2 = client.retain(req);
  const second = await client.load(req, new AbortController().signal);
  expect(calls).toBe(2);
  expect(second.kind).toBe("ok");
  if (second.kind === "ok") {
    expect(second.data.links).toHaveLength(2);
    expect(second.data.links[1]?.record_id).toBe(longGaoriRunId);
  }
  releaseSel2();
  await Promise.resolve();

  // Refcounted in-flight deduplication: aborting subscriber 1 does NOT abort shared fetch.
  const slowReq = {tool: "gaori", kind: "run", record_id: "slow-run", workspace_id: "ws1", worktree_ref: `aq:git:worktree:${validRepo64}`};
  const ac1 = new AbortController();
  const ac2 = new AbortController();
  const p1 = client.load(slowReq, ac1.signal);
  const p2 = client.load(slowReq, ac2.signal);
  expect(calls).toBe(3);
  ac1.abort();
  expect(await p1).toEqual({kind: "aborted"});
  expect(abortedSignals).toBe(0);
  releaseSlow(Response.json({links: [], truncated: false, observed_at: "2026-12-21T00:00:01Z"}));
  expect((await p2).kind).toBe("ok");

  // Last subscriber abort cancels underlying request cleanly without throwing.
  const slowReq2 = {tool: "gaori", kind: "run", record_id: "slow-run", workspace_id: "ws2", worktree_ref: `aq:git:worktree:${validRepo64}`};
  const ac3 = new AbortController();
  const p3 = client.load(slowReq2, ac3.signal);
  ac3.abort();
  expect(await p3).toEqual({kind: "aborted"});
  expect(abortedSignals).toBe(1);

  // HTTP 403 is memoized quietly while selected (0 retries), then evicted on deselect so re-select recovers!
  const deniedReq = {tool: "mulgae", kind: "run", record_id: "denied-run", workspace_id: "ws1"};
  const releaseDenied = client.retain(deniedReq);
  expect(await client.load(deniedReq, new AbortController().signal)).toEqual({kind: "denied"});
  expect(await client.load(deniedReq, new AbortController().signal)).toEqual({kind: "denied"});
  expect(calls).toBe(5);
  releaseDenied();
  await Promise.resolve();
  denyEnabled = false;
  const releaseRecovered = client.retain(deniedReq);
  const recovered = await client.load(deniedReq, new AbortController().signal);
  expect(recovered.kind).toBe("ok");
  expect(calls).toBe(6);
  releaseRecovered();
  expect(canonicalCorrelationKey(deniedReq)).not.toBe("");
});

test("Amendments 3 & 5: correlationTargetHref builds verified static templates only and never leaks foreign workspace or untrusted text", () => {
  const cases: Array<[CorrelationLink, string, {currentLibraryWorkspace?: string} | undefined]> = [
    [{direction: "incoming", status: "resolved", tool: "dolgorae", kind: "session", record_id: "sess-1", title: "javascript:alert(1)"}, "/s/sess-1", undefined],
    [{direction: "outgoing", status: "resolved", tool: "haeryong", kind: "document", record_id: docUuid}, `/cockpit/library/documents/${docUuid}/versions`, undefined],
    [{direction: "outgoing", status: "resolved", tool: "haeryong", kind: "version", record_id: verUuid, workspace_id: "ws-lib"}, `/cockpit/library/w/ws-lib/versions/${verUuid}`, undefined],
    [{direction: "outgoing", status: "resolved", tool: "haeryong", kind: "job", record_id: jobUuid}, `/cockpit/library/w/cur-lib/maintenance/jobs/${jobUuid}`, {currentLibraryWorkspace: "cur-lib"}],
    [{direction: "outgoing", status: "resolved", tool: "haeryong", kind: "draft", record_id: draftUuid, target_only: true}, `/cockpit/library/drafts/${draftUuid}`, undefined],
    [{direction: "outgoing", status: "resolved", tool: "podway", kind: "podway_session", record_id: "pw-1", workspace_id: "ws1", worktree_ref: "wt1"}, "/cockpit/workflows?workspace=ws1&worktree=wt1&session=pw-1", undefined],
    [{direction: "outgoing", status: "resolved", tool: "gaori", kind: "run", record_id: "run-1", workspace_id: "ws1", worktree_ref: "wt1"}, "/cockpit/checks?workspace=ws1&worktree=wt1&run=run-1", undefined],
    [{direction: "outgoing", status: "resolved", tool: "mulgae", kind: "run", record_id: "mr-1", workspace_id: "ws1", title: "https://evil.example/x"}, "/cockpit/reviews?workspace=ws1&run=mr-1", undefined],
    [{direction: "outgoing", status: "resolved", tool: "haepari", kind: "job", record_id: "hj-1"}, "/cockpit/resources?job=hj-1", undefined],
    [{direction: "outgoing", status: "resolved", tool: "haepari", kind: "lock", record_id: "lock-1"}, "/cockpit/resources?lock=lock-1", undefined],
    [{direction: "outgoing", status: "resolved", tool: "sorage", kind: "handoff", record_id: "ho-1"}, "/cockpit/handoffs-memos?subview=handoffs&handoff=ho-1", undefined],
    [{direction: "outgoing", status: "resolved", tool: "sorage", kind: "memo", record_id: "mm-1"}, "/cockpit/handoffs-memos?subview=memos&memo=mm-1", undefined],
    [{direction: "outgoing", status: "resolved", tool: "sorage", kind: "channel", record_id: "ch-1", target_only: true}, "/cockpit/handoffs-memos?subview=channels&channel=ch-1", undefined],
    [{direction: "outgoing", status: "resolved", tool: "sanho", kind: "sanho_log_entry", record_id: validCommit40, workspace_id: "ws1", worktree_ref: "wt1"}, `/cockpit/docs-sync?workspace=ws1&worktree=wt1&view=log&entry=${validCommit40}`, undefined],
  ];
  for (const [link, expected, opts] of cases) {
    const href = correlationTargetHref(link, opts);
    expect(href).toBe(expected);
    expect(href).not.toContain("javascript:");
    expect(href).not.toContain("evil.example");
  }
  expect(correlationTargetHref({direction: "outgoing", status: "resolved", tool: "gaebokchi", kind: "usage", record_id: "u1"})).toBeUndefined();
  expect(correlationTargetHref({direction: "outgoing", status: "resolved", tool: "haepari", kind: "lock-request", record_id: "lr1"})).toBeUndefined();
  expect(correlationTargetHref({direction: "outgoing", status: "resolved", tool: "haeryong", kind: "document", record_id: "not-a-uuid"})).toBeUndefined();
});

test("Amendments 3 & 7: router parses cockpit deep-links, Library version-resolve, maintenance jobId, and strict ?context_ref=", () => {
  expect(readRoute({pathname: "/cockpit/workflows", search: "?workspace=w1"})).toEqual({kind: "cockpit", area: "workflows", workspaceId: "w1"});

  const wf = readRoute({pathname: "/cockpit/workflows", search: "?workspace=w1&worktree=wt-a&session=pw-1"});
  expect(wf).toEqual({kind: "cockpit", area: "workflows", workspaceId: "w1", target: {worktree: "wt-a", session: "pw-1"}});
  expect(formatRoute(wf)).toBe("/cockpit/workflows?workspace=w1&worktree=wt-a&session=pw-1");

  const ch = readRoute({pathname: "/cockpit/handoffs-memos", search: "?subview=channels&channel=ch-1"});
  expect(ch).toEqual({kind: "cockpit", area: "handoffs-memos", target: {subview: "channels", channel: "ch-1"}});

  const ds = readRoute({pathname: "/cockpit/docs-sync", search: `?workspace=w1&worktree=wt-a&view=log&entry=${validCommit40}`});
  expect(ds).toEqual({kind: "cockpit", area: "docs-sync", workspaceId: "w1", target: {worktree: "wt-a", view: "log", entry: validCommit40}});

  const vr = libraryConsoleRoute({pathname: `/cockpit/library/versions/${verUuid}`, search: ""});
  expect(vr?.versionResolve).toEqual({workspace: "", versionId: verUuid});
  expect(libraryConsoleSection(vr!, "/cockpit/library")).toBe("version-resolve");

  const validRef = `aq:git:commit:${validCommit40}`;
  const jobRoute = libraryConsoleRoute({pathname: `/cockpit/library/maintenance/jobs/${jobUuid}`, search: `?context_ref=${encodeURIComponent(validRef)}`});
  expect(jobRoute?.job).toEqual({workspace: "", jobId: jobUuid});
  expect(jobRoute?.url).toContain(`context_ref=${encodeURIComponent(validRef)}`);

  const badCatalog = libraryConsoleRoute({pathname: "/cockpit/library", search: "?context_ref=aq:git:commit:abc1234"});
  expect(badCatalog?.url).toBe("/cockpit/library");
  const badMaint = libraryConsoleRoute({pathname: "/cockpit/library/maintenance", search: "?context_ref=aq:haepari:lock-request:req-1"});
  expect(badMaint?.url).toBe("/cockpit/library/maintenance");
});

test("B1: CorrelationLinks SSR renders resolved Task/Epic/Commit anchor buttons, inert unresolved foreign_scope anchor badges (0 ErrorCard), quiet 403, and strips private ContextRefList items", async () => {
  const client = createCorrelationClient(async (_op, rawInput) => {
    const input = rawInput as {record_id?: string};
    if (input.record_id === "denied") return new Response("", {status: 403});
    return Response.json({
      subject_ref: "aq:dolgorae:session:s1",
      links: [
        {direction: "outgoing", status: "resolved", tool: "sorage", kind: "channel", record_id: "ch-1", title: "Squad", target_only: true},
        {direction: "outgoing", status: "unresolved", ref: "aq:dolgorae:session:foreign-1", reason: "foreign_scope"},
        {direction: "anchor", status: "resolved", ref: `aq:git:commit:${validCommit40}`},
        {direction: "anchor", status: "resolved", ref: "aq:aquarium:task:E30-T3"},
        {direction: "anchor", status: "resolved", ref: "aq:aquarium:epic:E30"},
        // Unresolved roadmap anchor MUST render as inert unresolved badge, NEVER as a clickable anchor button!
        {direction: "anchor", status: "unresolved", ref: "aq:aquarium:task:FOREIGN-T1", reason: "foreign_scope"},
      ],
      truncated: true,
      observed_at: "2026-12-21T00:00:00Z",
    });
  });

  expect(renderToStaticMarkup(<CorrelationLinks client={undefined} request={{tool: "dolgorae", kind: "session", record_id: "s1"}} enabled={true} />)).toBe("");
  expect(renderToStaticMarkup(<CorrelationLinks client={client} request={{tool: "dolgorae", kind: "session", record_id: "s1"}} enabled={false} />)).toBe("");

  const req = {tool: "dolgorae", kind: "session", record_id: "s1", workspace_id: "ws1", active_tool: "dolgorae"};
  const releaseReq = client.retain(req);
  await client.load(req, new AbortController().signal);
  const html = renderToStaticMarkup(<CorrelationLinks client={client} request={req} enabled={true} />);
  releaseReq();
  expect(html).toContain('href="/cockpit/handoffs-memos?subview=channels&amp;channel=ch-1"');
  expect(html).toContain(correlationCopy.targetOnly);
  expect(html).toContain('data-correlation-status="unresolved"');
  expect(html).toContain('data-correlation-reason="foreign_scope"');
  expect(html).toContain(correlationCopy.reasons.foreign_scope!);
  expect(html).toContain(`data-correlation-anchor="aq:git:commit:${validCommit40}"`);
  expect(html).toContain('data-correlation-anchor="aq:aquarium:task:E30-T3"');
  expect(html).toContain('data-correlation-anchor="aq:aquarium:epic:E30"');
  // Unresolved roadmap anchor must NOT be a clickable anchor button or degraded to unsupported_surface:
  expect(html).not.toContain('data-correlation-anchor="aq:aquarium:task:FOREIGN-T1"');
  expect(html).not.toContain('data-correlation-reason="unsupported_surface"');
  expect(html).toContain("aq:aquarium:task:FOREIGN-T1");
  expect(html).toContain(correlationCopy.truncated);
  expect(html).not.toContain('role="alert"');

  const deniedReq = {tool: "mulgae", kind: "run", record_id: "denied", workspace_id: "ws1"};
  const releaseDenied = client.retain(deniedReq);
  await client.load(deniedReq, new AbortController().signal);
  const deniedHtml = renderToStaticMarkup(<CorrelationLinks client={client} request={deniedReq} enabled={true} />);
  releaseDenied();
  expect(deniedHtml).toContain('data-correlation-state="denied"');
  expect(deniedHtml).toContain(correlationCopy.denied);
  expect(deniedHtml).not.toContain("<button");

  const refsHtml = renderToStaticMarkup(<ContextRefList refs={[
    "aq:podway:session:ok-1",
    "aq:haepari:lock-request:req-secret",
    "aq:haepari:grant:gr-secret",
  ]} />);
  expect(refsHtml).toContain("aq:podway:session:ok-1");
  expect(refsHtml).not.toContain("lock-request");
  expect(refsHtml).not.toContain("gr-secret");
});

test("Amendments 5 & 8: ReviewsRunPanel single mount, Resources lock-group correlation (null lock_id omitted), Docs Sync commit-join, and Sorage context_refs parsing", async () => {
  const client = createCorrelationClient(async () => Response.json({
    links: [{direction: "incoming", status: "resolved", tool: "dolgorae", kind: "session", record_id: "sess-9", title: "Session 9"}],
    truncated: false,
    observed_at: "2026-12-21T00:00:00Z",
  }));

  const mulgaeReq = {tool: "mulgae", kind: "run", record_id: RunB, workspace_id: "ws1", active_tool: "mulgae"};
  const releaseMulgae = client.retain(mulgaeReq);
  await client.load(mulgaeReq, new AbortController().signal);
  const panel = {
    run: RunB, state: "live" as const, stale: false, status: parseStatus(statusB), statusAt: observed_at,
    inspection: parseInspection(inspectionB), inspectionAt: observed_at, inspecting: false, findings: [], findingsNext: null, findingsPages: 0, findingsLimit: false,
  };
  const withCorr = renderToStaticMarkup(<ReviewsRunPanel panel={panel} content={undefined} local={false} mapping={undefined} cadence={false}
    workspace="ws1" correlationClient={client} onClose={() => {}} onMoreFindings={() => {}} onRead={() => {}} onContinue={() => {}} onCloseContent={() => {}} />);
  releaseMulgae();
  expect(withCorr.match(/data-correlation-state="ready"/g)?.length).toBe(1);
  expect(withCorr).toContain('href="/s/sess-9"');

  const withoutCorr = renderToStaticMarkup(<ReviewsRunPanel panel={panel} content={undefined} local={false} mapping={undefined} cadence={false}
    onClose={() => {}} onMoreFindings={() => {}} onRead={() => {}} onContinue={() => {}} onCloseContent={() => {}} />);
  expect(withoutCorr).not.toContain("data-correlation-state");

  const sec = <T,>(rows: T[]): Section<T> => ({status: rows.length ? "ready" : "empty", rows, observedAt: observed_at, stale: false, pages: 0, limit: false});
  const lockWithId = parseLock({...lockDoc(1, "granted", {context_refs: ["aq:haepari:lock-request:req-1"]}), lock_id: "lock-alpha"});
  const lockNullId = parseLock({...lockDoc(2, "queued", {context_refs: []}), lock_id: null});
  const state: ResourcesState = {
    ...initialResources,
    connection: "live",
    sawFrame: true,
    sections: {
      resources: sec([parseResource(resourceDoc)]),
      jobs: sec([parseJob(jobDoc("job-1", "running"))]),
      locks: sec([lockWithId, lockNullId]),
    },
  };
  const resHtml = renderToStaticMarkup(<ResourcesObservation area="ready" state={state} mapping={undefined}
    attribution={() => ({kind: "unattributed"})} correlationClient={client} wide={false}
    onRefresh={() => {}} onSelect={() => {}} onMore={() => {}} onToggleAll={() => {}} />);
  expect(resHtml.match(/data-resources-lock-correlation=/g)?.length).toBe(1);
  expect(resHtml).toContain('data-resources-lock-correlation="lock-alpha"');
  expect(resHtml).not.toContain("lock-request");

  const logHtml = renderToStaticMarkup(<DocsSyncObservation
    read={{operation: "log", cli: {Limit: 20}}}
    result={{state: "current", observed_at, data: {entries: [{commit: validCommit64, subject: "sync", source: {application_commit: validCommit40}}]}}}
    workspace="ws1"
    worktreeRef="wt1"
    targetEntry={validCommit64}
    correlationClient={client}
  />);
  expect(logHtml).toContain(`data-correlation-commit-join="${validCommit40}"`);
  expect(logHtml).toContain(`data-docs-sync-entry="${validCommit64}"`);
  expect(logHtml).toContain("gul-corr-highlight");

  const previewHtml = renderToStaticMarkup(<DocsSyncObservation
    read={{operation: "preview"}}
    result={{state: "current", observed_at, data: {tip: validCommit40, verdict: "clean"}}}
    workspace="ws1"
    worktreeRef="wt1"
    correlationClient={client}
  />);
  expect(previewHtml).not.toContain("data-correlation-commit-join");

  expect(renderToStaticMarkup(<AnchorCorrelationTrigger client={client} commitSha="abc1234" workspaceId="ws1" worktreeRef="wt1" />)).toBe("");

  const handoff = parseHandoff({
    id: "ho-1", title: "H1", revision: 1, rowVersion: 1, reviewState: "awaiting_recipient",
    context_refs: ["aq:podway:session:s1", "aq:haepari:lock-request:bad"],
  });
  expect(handoff.contextRefs).toEqual(["aq:podway:session:s1"]);

  const memoSummary = parseMemoSummary({
    id: "mm-1", projectId: "p1", title: "M1", state: "open", rowVersion: 1,
    context_refs: ["aq:mulgae:run:r1", "aq:gul:token:secret"],
  });
  expect(memoSummary.contextRefs).toEqual(["aq:mulgae:run:r1"]);

  const memoDetail = parseMemoDetail({
    id: "mm-1", projectId: "p1", title: "M1", body: "body", state: "open", rowVersion: 1,
    context_refs: [`aq:git:commit:${validCommit40}`, "aq:haepari:grant:bad"],
  });
  expect(memoDetail.contextRefs).toEqual([`aq:git:commit:${validCommit40}`]);
});
