import {create} from "@bufbuild/protobuf";
import {Code, ConnectError, type Transport} from "@connectrpc/connect";
import {createRoot} from "react-dom/client";
import {
  GetDraftResponseSchema,
  GetOperatorStateResponseSchema,
  GetSessionResponseSchema,
  Health,
  ListConversationResponseSchema,
  ListInteractionsResponseSchema,
  ListSessionsResponseSchema,
  ListToolsResponseSchema,
  ListWorkspacesResponseSchema,
  OperatorAction,
  SessionMode,
  SessionState,
  SessionSummarySchema,
  SettingsHealthCode,
  SettingsSnapshotSchema,
  FocusResponseSchema,
} from "../../api/generated/ts/gul/v2/gul_pb";
import type {CockpitInputs, CockpitRequest, LibraryRequest} from "../src/platform/library-transport";
import {ReadApp} from "../src/read-app";
import {createReadClients} from "../src/read-clients";
import {readFilesFixture} from "./read-files-fixture";
import {jobDoc, lockDoc, resourceDoc} from "./resources-fixture";
import {inspectionB, rowB, RunB, runsPage, statusB} from "./reviews-fixture";
import "../src/styles.css";

const WORKSPACE_A = "ws-alpha";
const WORKSPACE_B = "ws-beta";
const WORKTREE_MAIN = `aq:git:worktree:${"f".repeat(64)}`;
const WORKTREE_ALT = `aq:git:worktree:${"e".repeat(64)}`;
const COMMIT_SHA = "a".repeat(40);
const LOG_ENTRY_COMMIT = "b".repeat(40);
const TASK_ANCHOR_REF = "aq:aquarium:task:E30-T3";
const EPIC_ANCHOR_REF = "aq:aquarium:epic:E30";
const FOREIGN_TASK_ANCHOR_REF = "aq:aquarium:task:FOREIGN-T1";
const DOC_UUID = "10000000-0000-0000-0000-000000000001";
const VER_UUID = "10000000-0000-0000-0000-000000000002";
const JOB_UUID = "10000000-0000-0000-0000-000000000003";
const DRAFT_UUID = "10000000-0000-0000-0000-000000000004";
const PODWAY_SESSION_ID = "pw-sess-1";
const PODWAY_ARCHIVED_ID = "pw-arch-9";
const GAORI_RUN_ID = "gaori-run-1";
const MULGAE_RUN_ID = RunB;
const HAEPARI_JOB_ID = "haepari-job-1";
const HAEPARI_LOCK_ID = "haepari-lock-1";
const SORAGE_HANDOFF_ID = "sorage-ho-1";
const SORAGE_MEMO_ID = "sorage-memo-1";
const SORAGE_CHANNEL_ID = "sorage-chan-1";
const OBSERVED_AT = "2026-12-21T00:00:05Z";

const params = new URLSearchParams(location.search);
let currentTheme = params.get("theme") === "dark" ? "dark" : "light";

const telemetry = {
  correlationCalls: [] as Array<{input: CockpitInputs["GetCorrelationLinks"]; detailLoadedBeforeCall: boolean}>,
  libraryConsoleCalls: [] as Array<{method: string; path: string}>,
  sessionDetailLoaded: false,
  checksDetailLoaded: false,
  reviewsDetailLoaded: false,
  handoffDetailLoaded: false,
  memoDetailLoaded: false,
  workflowRefreshTicks: 0,
  workflowDynamicLinkAdded: false,
  addWorkflowDynamicLink: () => { telemetry.workflowDynamicLinkAdded = true; },
  pushWorkflowTick: () => {},
  setTheme: (next: "light" | "dark") => {
    currentTheme = next;
    document.documentElement.dataset.theme = next;
  },
};
Object.assign(window, {correlationFixture: telemetry});

function jsonLineStream(lines: unknown[], onOpen?: (push: (obj: unknown) => void) => void): Response {
  const enc = new TextEncoder();
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      for (const obj of lines) {
        controller.enqueue(enc.encode(JSON.stringify(obj) + "\n"));
      }
      onOpen?.(obj => {
        try { controller.enqueue(enc.encode(JSON.stringify(obj) + "\n")); } catch {}
      });
    },
  });
  return new Response(body, {status: 200, headers: {"Content-Type": "application/x-ndjson"}});
}

const sessionSummary = create(SessionSummarySchema, {
  sessionId: "sess-alpha",
  workspaceId: WORKSPACE_A,
  name: "E30 Correlation Session",
  driver: "codex-app",
  mode: SessionMode.CAN_EDIT,
  state: SessionState.ACTIVE,
  health: Health.READY,
  effectiveAccess: "workspace_write",
  freshness: "streaming",
  contextRefs: [`aq:podway:session:${PODWAY_SESSION_ID}`, `aq:git:commit:${COMMIT_SHA}`],
});

const correlationGraph = (input: CockpitInputs["GetCorrelationLinks"]) => {
  const {tool, kind, record_id, target_ref, is_anchor} = input;
  if (is_anchor && target_ref === `aq:git:commit:${COMMIT_SHA}`) {
    return {
      subject_ref: target_ref,
      links: [
        {direction: "incoming", status: "resolved", tool: "dolgorae", kind: "session", record_id: "sess-alpha", workspace_id: WORKSPACE_A, title: "E30 Correlation Session"},
        {direction: "incoming", status: "resolved", tool: "sanho", kind: "sanho_log_entry", record_id: LOG_ENTRY_COMMIT, workspace_id: WORKSPACE_A, worktree_ref: WORKTREE_MAIN, title: "Docs sync entry"},
        {direction: "incoming", status: "resolved", tool: "mulgae", kind: "run", record_id: MULGAE_RUN_ID, workspace_id: WORKSPACE_A, title: "Mulgae Review 1"},
      ],
      truncated: false,
      observed_at: OBSERVED_AT,
    };
  }
  if (is_anchor && (target_ref === TASK_ANCHOR_REF || target_ref === EPIC_ANCHOR_REF)) {
    return {
      subject_ref: target_ref,
      links: [
        {direction: "incoming", status: "resolved", tool: "podway", kind: "podway_session", record_id: PODWAY_SESSION_ID, workspace_id: WORKSPACE_A, worktree_ref: WORKTREE_MAIN, title: "Podway Active"},
        {direction: "incoming", status: "resolved", tool: "gaori", kind: "run", record_id: GAORI_RUN_ID, workspace_id: WORKSPACE_A, worktree_ref: WORKTREE_MAIN, title: "Gaori Run 1"},
        {direction: "incoming", status: "resolved", tool: "mulgae", kind: "run", record_id: MULGAE_RUN_ID, workspace_id: WORKSPACE_A, title: "Mulgae Run 1"},
      ],
      truncated: false,
      observed_at: OBSERVED_AT,
    };
  }
  if (tool === "dolgorae" && kind === "session" && record_id === "sess-alpha") {
    return {
      subject_ref: "aq:dolgorae:session:sess-alpha",
      links: [
        {direction: "outgoing", status: "resolved", tool: "podway", kind: "podway_session", record_id: PODWAY_SESSION_ID, workspace_id: WORKSPACE_A, worktree_ref: WORKTREE_MAIN, title: "Podway Active"},
        {direction: "outgoing", status: "resolved", tool: "podway", kind: "podway_session", record_id: PODWAY_ARCHIVED_ID, workspace_id: WORKSPACE_A, worktree_ref: WORKTREE_MAIN, title: "Podway Archived"},
        {direction: "outgoing", status: "resolved", tool: "gaori", kind: "run", record_id: GAORI_RUN_ID, workspace_id: WORKSPACE_A, worktree_ref: WORKTREE_MAIN, title: "Gaori Run 1"},
        {direction: "outgoing", status: "resolved", tool: "mulgae", kind: "run", record_id: MULGAE_RUN_ID, workspace_id: WORKSPACE_A, title: "Mulgae Run 1"},
        {direction: "outgoing", status: "resolved", tool: "haepari", kind: "job", record_id: HAEPARI_JOB_ID, title: "Haepari Job 1"},
        {direction: "outgoing", status: "resolved", tool: "haepari", kind: "lock", record_id: HAEPARI_LOCK_ID, title: "Haepari Lock Group"},
        {direction: "outgoing", status: "resolved", tool: "haeryong", kind: "version", record_id: VER_UUID, title: "Published Spec v1"},
        {direction: "outgoing", status: "resolved", tool: "haeryong", kind: "draft", record_id: DRAFT_UUID, title: "Pending Draft", target_only: true},
        {direction: "outgoing", status: "resolved", tool: "sorage", kind: "handoff", record_id: SORAGE_HANDOFF_ID, title: "Handoff 1"},
        {direction: "outgoing", status: "resolved", tool: "sorage", kind: "memo", record_id: SORAGE_MEMO_ID, title: "Memo 1"},
        {direction: "outgoing", status: "resolved", tool: "sorage", kind: "channel", record_id: SORAGE_CHANNEL_ID, title: "Squad Channel", target_only: true},
        {direction: "outgoing", status: "unresolved", ref: "aq:dolgorae:session:foreign-inst-99", reason: "foreign_scope"},
        {direction: "outgoing", status: "unresolved", ref: "aq:git:commit:abc1234", reason: "not_indexed"},
        {direction: "anchor", status: "resolved", ref: `aq:git:commit:${COMMIT_SHA}`, workspace_id: WORKSPACE_A, worktree_ref: WORKTREE_MAIN},
        {direction: "anchor", status: "resolved", ref: TASK_ANCHOR_REF, workspace_id: WORKSPACE_A, worktree_ref: WORKTREE_MAIN},
        {direction: "anchor", status: "resolved", ref: EPIC_ANCHOR_REF, workspace_id: WORKSPACE_A, worktree_ref: WORKTREE_MAIN},
        {direction: "anchor", status: "unresolved", ref: FOREIGN_TASK_ANCHOR_REF, reason: "foreign_scope"},
      ],
      truncated: false,
      observed_at: OBSERVED_AT,
    };
  }
  if (tool === "podway" && kind === "podway_session") {
    return {
      subject_ref: `aq:podway:session:${record_id}`,
      links: [
        {direction: "incoming", status: "resolved", tool: "dolgorae", kind: "session", record_id: "sess-alpha", workspace_id: WORKSPACE_A, title: "E30 Correlation Session"},
        ...(telemetry.workflowDynamicLinkAdded ? [{direction: "incoming", status: "resolved", tool: "gaori", kind: "run", record_id: GAORI_RUN_ID, workspace_id: WORKSPACE_A, worktree_ref: WORKTREE_MAIN, title: "Fresh Gaori Run"}] : []),
      ],
      truncated: false,
      observed_at: OBSERVED_AT,
    };
  }
  if (tool === "gaori" && kind === "run") {
    return {
      subject_ref: `aq:gaori:run:${record_id}`,
      links: [
        {direction: "incoming", status: "resolved", tool: "dolgorae", kind: "session", record_id: "sess-alpha", workspace_id: WORKSPACE_A, title: "E30 Correlation Session"},
      ],
      truncated: false,
      observed_at: OBSERVED_AT,
    };
  }
  if (tool === "mulgae" && kind === "run") {
    return {
      subject_ref: `aq:mulgae:run:${record_id}`,
      links: [
        {direction: "incoming", status: "resolved", tool: "dolgorae", kind: "session", record_id: "sess-alpha", workspace_id: WORKSPACE_A, title: "E30 Correlation Session"},
      ],
      truncated: false,
      observed_at: OBSERVED_AT,
    };
  }
  if (tool === "haepari" && (kind === "job" || kind === "lock")) {
    return {
      links: [
        {direction: "incoming", status: "resolved", tool: "dolgorae", kind: "session", record_id: "sess-alpha", workspace_id: WORKSPACE_A, title: "E30 Correlation Session"},
      ],
      truncated: false,
      observed_at: OBSERVED_AT,
    };
  }
  if (tool === "haeryong" && kind === "draft") {
    return {
      links: [
        {direction: "incoming", status: "resolved", tool: "haeryong", kind: "job", record_id: JOB_UUID, title: "Draft Import Job"},
        {direction: "outgoing", status: "resolved", tool: "haeryong", kind: "version", record_id: VER_UUID, title: "Published Spec v1"},
      ],
      truncated: false,
      observed_at: OBSERVED_AT,
    };
  }
  if (tool === "haeryong" && (kind === "version" || kind === "document" || kind === "job")) {
    return {
      links: [
        {direction: "incoming", status: "resolved", tool: "dolgorae", kind: "session", record_id: "sess-alpha", workspace_id: WORKSPACE_A, title: "E30 Correlation Session"},
        ...(kind !== "document" ? [{direction: "outgoing", status: "resolved", tool: "haeryong", kind: "document", record_id: DOC_UUID, title: "Architecture Plan"}] : []),
      ],
      truncated: false,
      observed_at: OBSERVED_AT,
    };
  }
  if (tool === "sorage" && (kind === "handoff" || kind === "memo")) {
    return {
      links: [
        {direction: "incoming", status: "resolved", tool: "dolgorae", kind: "session", record_id: "sess-alpha", workspace_id: WORKSPACE_A, title: "E30 Correlation Session"},
        {direction: "outgoing", status: "resolved", tool: "sorage", kind: "channel", record_id: SORAGE_CHANNEL_ID, title: "Squad Channel", target_only: true},
      ],
      truncated: false,
      observed_at: OBSERVED_AT,
    };
  }
  return {links: [], truncated: false, observed_at: OBSERVED_AT};
};

const cockpit: CockpitRequest = async (operation, input) => {
  if (operation === "GetCorrelationLinks") {
    const req = input as CockpitInputs["GetCorrelationLinks"];
    const detailLoadedBeforeCall = req.tool === "dolgorae" ? telemetry.sessionDetailLoaded
      : req.tool === "gaori" ? telemetry.checksDetailLoaded
      : req.tool === "mulgae" ? telemetry.reviewsDetailLoaded
      : req.tool === "sorage" && req.kind === "handoff" ? telemetry.handoffDetailLoaded
      : req.tool === "sorage" && req.kind === "memo" ? telemetry.memoDetailLoaded
      : true;
    telemetry.correlationCalls.push({input: req, detailLoadedBeforeCall});
    return Response.json(correlationGraph(req));
  }
  if (operation === "ListWorktrees") {
    const req = input as {workspace: string};
    return Response.json({
      workspace: req.workspace,
      repo_ref: `aq:git:repo:${"c".repeat(64)}`,
      current_worktree_ref: WORKTREE_MAIN,
      local_ingress: true,
      worktrees: [
        {worktree_ref: WORKTREE_MAIN, name: "main", branch: "main", head_oid: COMMIT_SHA, detached: false, primary: true},
        {worktree_ref: WORKTREE_ALT, name: "alt", branch: "feature-alt", head_oid: LOG_ENTRY_COMMIT, detached: false, primary: false},
      ],
    });
  }
  if (operation === "ListWorkspaceRefs") {
    return Response.json({rows: [{workspace: WORKSPACE_A, display_name: "Alpha", repo_ref: `aq:git:repo:${"c".repeat(64)}`}], unresolved: 0, observed_at: OBSERVED_AT});
  }
  if (operation === "Focus") {
    return new Response(null, {status: 204});
  }
  if (operation === "Watch") {
    const req = input as {tool: string; workspace?: string};
    if (req.tool === "podway") {
      const makeSnapshot = (rev: number) => ({
        type: "snapshot",
        tool: "podway",
        worktree_ref: WORKTREE_MAIN,
        state: "current",
        cursor: `pw-cur-${rev}`,
        observed_at: OBSERVED_AT,
        data: {lifecycle: "active", workspace_sequence: rev},
        observe: {
          lifecycle: "active",
          workspace: WORKSPACE_A,
          title: "Podway Active Session",
          cursor: {session: PODWAY_SESSION_ID, session_revision: rev, goal_revision: 1},
          base: {digest: "d".repeat(64)},
          trace_length: rev,
        },
      });
      return jsonLineStream([
        {type: "ready", subscription: "sub-pw"},
        makeSnapshot(1),
      ], push => {
        telemetry.pushWorkflowTick = () => {
          telemetry.workflowRefreshTicks++;
          push(makeSnapshot(1 + telemetry.workflowRefreshTicks));
        };
      });
    }
    if (req.tool === "gaori") {
      return jsonLineStream([
        {type: "ready", subscription: "sub-gaori"},
        {
          type: "snapshot", tool: "gaori", source: "gaori.runs", worktree_ref: WORKTREE_MAIN, state: "current", cursor: "g-1", observed_at: OBSERVED_AT,
          data: {runs: [{native_id: GAORI_RUN_ID, attempt_id: "att-1", command_id: "test", status: "passed"}], skipped_runs: 0},
        },
      ]);
    }
    if (req.tool === "mulgae") {
      const review = (req as {review?: string}).review;
      return jsonLineStream([
        {type: "ready", subscription: "sub-mulgae"},
        {type: "snapshot", tool: "mulgae", source: "mulgae.runs", state: "current", observed_at: OBSERVED_AT, local_ingress: true, data: runsPage([rowB], 0)},
        ...(review ? [{type: "snapshot", tool: "mulgae", source: "mulgae.status", state: "current", observed_at: OBSERVED_AT, local_ingress: true, data: statusB}] : []),
      ]);
    }
    if (req.tool === "haepari") {
      return jsonLineStream([
        {type: "ready", subscription: "sub-haepari"},
        {type: "snapshot", tool: "haepari", source: "haepari.changes", state: "current", observed_at: OBSERVED_AT, data: {}},
      ]);
    }
    if (req.tool === "sorage") {
      return jsonLineStream([
        {type: "ready", subscription: "sub-sorage"},
        {type: "snapshot", tool: "sorage", source: "sorage.changes", state: "current", observed_at: OBSERVED_AT, data: {epoch: "e1", marker: "m1", domains: {handoffs: "h1", memos: "m1", channels: "c1"}}},
      ]);
    }
  }
  if (operation === "Invoke") {
    const req = input as Record<string, unknown>;
    if (req.tool === "podway") {
      if (req.operation === "archive list") {
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {
            schema: "podway.session-archive-list-result/v3",
            total: 1,
            truncated: false,
            sessions: [{session_id: PODWAY_ARCHIVED_ID, task_title: "Archived Task", lifecycle: "completed", session_revision: 3}],
          },
        });
      }
      if (req.operation === "archive show") {
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {
            archive: {session_id: PODWAY_ARCHIVED_ID, lifecycle: "completed", session_revision: 3},
            observation: {
              workspace: WORKSPACE_A,
              title: "Archived Task",
              cursor: {session: PODWAY_ARCHIVED_ID, session_revision: 3, goal_revision: 1},
              base: {digest: "e".repeat(64)},
            },
          },
        });
      }
      return Response.json({state: "current", observed_at: OBSERVED_AT, data: {rows: []}});
    }
    if (req.tool === "gaori") {
      if (req.operation === "runs show") {
        telemetry.checksDetailLoaded = true;
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {native_id: GAORI_RUN_ID, attempt_id: "att-1", status: "passed", duration_ms: 420, failures: []},
        });
      }
      return Response.json({state: "current", observed_at: OBSERVED_AT, data: {runs: []}});
    }
    if (req.tool === "mulgae") {
      if (req.operation === "runs list") {
        return Response.json({state: "current", observed_at: OBSERVED_AT, local_ingress: true, data: runsPage([rowB], 0)});
      }
      if (req.operation === "status") {
        telemetry.reviewsDetailLoaded = true;
        return Response.json({state: "current", observed_at: OBSERVED_AT, local_ingress: true, data: statusB});
      }
      if (req.operation === "inspect") {
        telemetry.reviewsDetailLoaded = true;
        return Response.json({state: "current", observed_at: OBSERVED_AT, local_ingress: true, data: inspectionB});
      }
      return Response.json({state: "current", observed_at: OBSERVED_AT, local_ingress: true, data: {}});
    }
    if (req.tool === "haepari") {
      if (req.operation === "resources.list") {
        return Response.json({state: "current", observed_at: OBSERVED_AT, data: {resources: [resourceDoc], more: false}});
      }
      if (req.operation === "locks.list") {
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {
            requests: [
              lockDoc(1, "granted", {lock_id: HAEPARI_LOCK_ID, holder: "holder-1", context_refs: ["aq:haepari:lock-request:req-secret-1", `aq:git:repo:${"c".repeat(64)}`]}),
              lockDoc(2, "queued", {lock_id: null, holder: "holder-2", context_refs: []}),
            ],
            more: false,
          },
        });
      }
      if (req.operation === "jobs.list") {
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {jobs: [jobDoc(HAEPARI_JOB_ID, "running")], more: false},
        });
      }
      if (req.operation === "inspect") {
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: jobDoc(HAEPARI_JOB_ID, "running"),
        });
      }
      if (req.operation === "events") {
        return Response.json({state: "current", observed_at: OBSERVED_AT, data: {events: [], more: false}});
      }
    }
    if (req.tool === "sorage") {
      if (req.operation === "runtime.identity") {
        return Response.json({state: "current", observed_at: OBSERVED_AT, data: {installationId: "inst-1", version: "0.2.0"}});
      }
      if (req.operation === "project.list") {
        return Response.json({state: "current", observed_at: OBSERVED_AT, data: [{project: {id: "proj-1", slug: "gul", displayName: "Gul", archived: false}, bindingCount: 1, unbound: false}]});
      }
      if (req.operation === "handoff.list") {
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {handoffs: [{id: SORAGE_HANDOFF_ID, title: "Handoff 1", revision: 1, rowVersion: 1, reviewState: "awaiting_recipient", senderProjectId: "proj-1", senderProjectSlug: "gul", recipientProjectId: "proj-1", recipientProjectSlug: "gul", updatedAt: OBSERVED_AT}]},
        });
      }
      if (req.operation === "handoff.get") {
        telemetry.handoffDetailLoaded = true;
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {id: SORAGE_HANDOFF_ID, title: "Handoff 1", revision: 1, rowVersion: 1, reviewState: "awaiting_recipient", senderProjectId: "proj-1", senderProjectSlug: "gul", recipientProjectId: "proj-1", recipientProjectSlug: "gul", updatedAt: OBSERVED_AT, context_refs: [`aq:dolgorae:session:sess-alpha`]},
        });
      }
      if (req.operation === "handoff.artifact") return Response.json({state: "current", observed_at: OBSERVED_AT, data: {artifact: null}});
      if (req.operation === "handoff.review_note.get") return Response.json({state: "current", observed_at: OBSERVED_AT, data: null});
      if (req.operation === "handoff.events") return Response.json({state: "current", observed_at: OBSERVED_AT, data: []});
      if (req.operation === "memo.list") {
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {items: [{id: SORAGE_MEMO_ID, projectId: "proj-1", title: "Memo 1", state: "open", rowVersion: 1, bodyPreview: "Memo body"}]},
        });
      }
      if (req.operation === "memo.get") {
        telemetry.memoDetailLoaded = true;
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {id: SORAGE_MEMO_ID, projectId: "proj-1", title: "Memo 1", body: "Memo full body", state: "open", rowVersion: 1, context_refs: [`aq:dolgorae:session:sess-alpha`]},
        });
      }
      if (req.operation === "channel.list") {
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {items: [{id: SORAGE_CHANNEL_ID, name: "init07-e30-squad", title: "E30 Squad", state: "open", main: "co-e30", createdAt: OBSERVED_AT}]},
        });
      }
      if (req.operation === "channel.get") {
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {channel: {id: SORAGE_CHANNEL_ID, name: "init07-e30-squad", title: "E30 Squad", state: "open", main: "co-e30", createdAt: OBSERVED_AT, participantCount: 1, messageCount: 1, unhandledCount: 0, participants: [{handle: "co-e30", role: "main", addedAt: OBSERVED_AT, removedAt: null}]}},
        });
      }
      if (req.operation === "channel.messages") {
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {items: [{seq: 1, from: "co-e30", kind: "report", body: "Channel read-only message", bodyPending: false, handled: true, createdAt: OBSERVED_AT}]},
        });
      }
    }
    if (req.tool === "sanho") {
      if (req.operation === "log") {
        return Response.json({
          state: "current", observed_at: OBSERVED_AT,
          data: {entries: [{commit: LOG_ENTRY_COMMIT, subject: "Docs sync for E30", source: {application_commit: COMMIT_SHA}}]},
        });
      }
      return Response.json({state: "current", observed_at: OBSERVED_AT, data: {base: {commit: COMMIT_SHA}, canonical: {empty: false, head: COMMIT_SHA}}});
    }
    if (req.tool === "gaebokchi") {
      return Response.json({
        state: "current", observed_at: OBSERVED_AT,
        data: {fetched_at: OBSERVED_AT, providers: [{provider: "codex", status: "ok", period: "daily", usage: "12%"}]},
      });
    }
  }
  return Response.json({error: {code: "UNIMPLEMENTED"}}, {status: 404});
};

const libraryRequest: LibraryRequest = async (operation, rawInput) => {
  const input = rawInput as {method?: string; path?: string};
  if (operation === "Console") {
    const method = input.method ?? "GET";
    const path = input.path ?? "";
    telemetry.libraryConsoleCalls.push({method, path});
    if (path === "/api/v1/capabilities") {
      return Response.json({data: {library_id: "lib-1", runtime_generation: "1", features: {drafts: true, review: true, revisit: true, context_refs: true}}});
    }
    if (path === "/api/v1/status") {
      return Response.json({data: {state: "ready", control_ready: true, storage: {ready: true, state: "ready"}}});
    }
    if (path.startsWith("/api/v1/projects")) {
      return Response.json({data: {items: [{project_id: "p1", name: "Gul Docs", lifecycle: "active", revision: 1}], next_cursor: null}});
    }
    if (path.startsWith("/api/v1/documents/" + DOC_UUID + "/versions")) {
      return Response.json({data: {items: [{version_id: VER_UUID, document_id: DOC_UUID, sequence: 1, title_snapshot: "Architecture Plan v1", default_page: "index.html", etag: "v1"}], next_cursor: null}});
    }
    if (path === "/api/v1/documents/" + DOC_UUID) {
      return Response.json({data: {document_id: DOC_UUID, project_id: "p1", title: "Architecture Plan", lifecycle: "active", latest_version_id: VER_UUID, revision: 1, updated_at: OBSERVED_AT, etag: "d1"}});
    }
    if (path.startsWith("/api/v1/documents")) {
      const qs = new URLSearchParams(path.split("?")[1] ?? "");
      const ref = qs.get("context_ref") ?? "";
      const items = !ref || ref === `aq:git:commit:${COMMIT_SHA}`
        ? [{document_id: DOC_UUID, project_id: "p1", title: "Architecture Plan", lifecycle: "active", latest_version_id: VER_UUID, revision: 1, updated_at: OBSERVED_AT, etag: "d1"}]
        : [];
      return Response.json({data: {items, next_cursor: null}});
    }
    if (path === "/api/v1/versions/" + VER_UUID) {
      return Response.json({data: {version_id: VER_UUID, document_id: DOC_UUID, sequence: 1, title_snapshot: "Architecture Plan v1", default_page: "index.html", etag: "v1"}});
    }
    if (path.startsWith("/api/v1/versions/" + VER_UUID + "/files")) return Response.json({data: {items: [], next_cursor: null}});
    if (path.startsWith("/api/v1/versions/" + VER_UUID + "/references")) return Response.json({data: {items: [], next_cursor: null}});
    if (path.startsWith("/api/v1/versions/" + VER_UUID + "/backlinks")) return Response.json({data: {items: [], next_cursor: null}});
    if (path.startsWith("/api/v1/versions/" + VER_UUID + "/review")) return Response.json({data: {exists: false, etag: null, revision: null, required_precondition: "if_none_match_star", value: {state: "unreviewed", reviewed_at: null}}});
    if (path.startsWith("/api/v1/documents/" + DOC_UUID + "/revisit")) return Response.json({data: {exists: false, etag: null, revision: null, required_precondition: "if_none_match_star", value: {flag: false}}});
    if (path === "/api/v1/drafts/" + DRAFT_UUID) {
      // Strictly ZERO context_refs on Draft DTO!
      return Response.json({data: {draft_id: DRAFT_UUID, project_id: "p1", document_id: DOC_UUID, base_version_id: null, published_version_id: VER_UUID, state: "ready", revision: 1, etag: "dr1", created_at: OBSERVED_AT, updated_at: OBSERVED_AT, title: "Pending Draft", default_page: "index.html"}});
    }
    if (path.startsWith("/api/v1/drafts/" + DRAFT_UUID + "/files")) return Response.json({data: {items: [], next_cursor: null}});
    if (path.startsWith("/api/v1/drafts/" + DRAFT_UUID + "/history")) return Response.json({data: {items: [], next_cursor: null}});
    if (path.startsWith("/api/v1/drafts")) return Response.json({data: {items: [], next_cursor: null}});
    if (path === "/api/v1/jobs/" + JOB_UUID) {
      return Response.json({data: {job_id: JOB_UUID, kind: "import", state: "completed", created_at: OBSERVED_AT, updated_at: OBSERVED_AT}});
    }
    if (path.startsWith("/api/v1/jobs")) {
      return Response.json({data: {items: [{job_id: JOB_UUID, kind: "import", state: "completed", created_at: OBSERVED_AT, updated_at: OBSERVED_AT}], next_cursor: null}});
    }
  }
  if (operation === "ConsoleEvents") {
    return new Response(new ReadableStream({start() {}}), {status: 200, headers: {"Content-Type": "text/event-stream"}});
  }
  if (operation === "ReadBootstrap") {
    return Response.json({page: "index.html", policy_key: "p", state: "files", files: []});
  }
  if (operation === "PanelGetBootstrap") {
    return Response.json({lifecycle: false, purge: false, note_delete: false, admin_config: false, native_import: false, native_save: false, native_picker_available: false});
  }
  return Response.json({error: {code: "NOT_FOUND"}}, {status: 404});
};

const transport = {
  unary: async () => { throw new ConnectError("unexpected RPC", Code.Unimplemented); },
  stream: async () => { throw new ConnectError("unexpected stream", Code.Unimplemented); },
} as Transport;

const clients = createReadClients(transport, undefined, cockpit);
clients.files = readFilesFixture;
clients.settings.get = async () => create(SettingsSnapshotSchema, {
  desktop: false,
  setupComplete: true,
  defaults: {theme: currentTheme, enterToSend: false},
  health: {code: SettingsHealthCode.READY},
});
clients.settings.listTools = async () => create(ListToolsResponseSchema, {
  tools: [
    {toolId: "haeryong", health: "compatible", registration: {enabled: true}},
    {toolId: "podway", health: "compatible", registration: {enabled: true}},
    {toolId: "gaori", health: "compatible", registration: {enabled: true}},
    {toolId: "mulgae", health: "compatible", registration: {enabled: true}},
    {toolId: "haepari", health: "compatible", registration: {enabled: true}},
    {toolId: "sorage", health: "compatible", registration: {enabled: true}},
    {toolId: "sanho", health: "compatible", pollingEnabled: false, registration: {enabled: true}},
    {toolId: "gaebokchi", health: "compatible", registration: {enabled: true}},
  ],
});
clients.workspaces.list = async () => create(ListWorkspacesResponseSchema, {
  workspaces: [
    {workspaceId: WORKSPACE_A, displayName: "Alpha Workspace", hidden: false},
    {workspaceId: WORKSPACE_B, displayName: "Beta Workspace", hidden: false},
  ],
});
clients.sessions.listSessions = async () => create(ListSessionsResponseSchema, {
  sessions: [sessionSummary],
  workspaces: [
    {workspaceId: WORKSPACE_A, displayName: "Alpha Workspace"},
    {workspaceId: WORKSPACE_B, displayName: "Beta Workspace"},
  ],
  contextRefsSupported: true,
});
clients.sessions.getSession = async () => {
  telemetry.sessionDetailLoaded = true;
  return create(GetSessionResponseSchema, {session: sessionSummary, sendEligible: false});
};
clients.sessions.getDraft = async () => create(GetDraftResponseSchema, {content: "", revision: 0n, attachments: []});
clients.conversation.listConversation = async () => create(ListConversationResponseSchema, {items: []});
clients.events.focus = async () => create(FocusResponseSchema, {});
clients.events.watch = (async function* () {
  await new Promise(() => {});
}) as typeof clients.events.watch;
clients.operator.listInteractions = async () => create(ListInteractionsResponseSchema, {cards: [], attempts: []});
clients.operator.getOperatorState = async () => create(GetOperatorStateResponseSchema, {action: OperatorAction.NONE, canInterrupt: false, turnRef: ""});

createRoot(document.getElementById("root")!).render(
  <ReadApp clients={clients} libraryRequest={libraryRequest} />,
);
