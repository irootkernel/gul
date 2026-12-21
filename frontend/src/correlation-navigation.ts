import {isPrivateHandleRef, type CorrelationLink} from "./correlation-client";
import {k2Id, libraryConsoleBase, libraryId} from "./read-router";

const utf8Encoder = new TextEncoder();

function safePathSegment(value: unknown): value is string {
  return typeof value === "string" && value.length >= 1 && value.length <= 128 &&
    value !== "." && value !== ".." && /^[A-Za-z0-9._-]+$/.test(value) && !isPrivateHandleRef(value);
}

// Matches Go validateCorrelationInput (4096 bytes for >187B Gaori R1-27 scoped runs).
function safeRecordId(value: unknown): value is string {
  return typeof value === "string" && value.length >= 1 && utf8Encoder.encode(value).length <= 4096 &&
    value !== "." && value !== ".." && !/[\x00-\x1f\x7f\\]/.test(value) && !isPrivateHandleRef(value);
}

function safeWorkspaceId(value: unknown): value is string {
  return typeof value === "string" && value.length >= 1 && value.length <= 256 &&
    !/[\x00-\x1f\x7f/\\]/.test(value) && !isPrivateHandleRef(value);
}

// Constructs cockpit destination URLs strictly from verified static route templates
// and validated public identifiers. Never interpolates untrusted tool prose (e.g.
// Mulgae finding/report text or link.title) into href values.
export function correlationTargetHref(
  link: CorrelationLink,
  options?: {currentLibraryWorkspace?: string | undefined},
): string | undefined {
  if (link.status !== "resolved") return undefined;
  const tool = link.tool ?? "";
  const kind = link.kind ?? "";
  const recordId = link.record_id ?? "";
  if (!tool || !kind || !recordId || tool === "gaebokchi") return undefined;
  if (kind === "lock_request" || kind === "lock-request") return undefined;

  switch (tool) {
    case "dolgorae": {
      if (kind !== "session" || !safePathSegment(recordId)) return undefined;
      return `/s/${encodeURIComponent(recordId)}`;
    }
    case "haeryong": {
      if (!k2Id(recordId)) return undefined;
      // Never inject another area's workspace_id into global Library links; use only
      // the link's own workspace_id, the active Library workspace scope, or unscoped base.
      const libWs = libraryId(link.workspace_id) ? link.workspace_id
        : libraryId(options?.currentLibraryWorkspace) ? options.currentLibraryWorkspace
        : "";
      const base = libraryConsoleBase(libWs);
      if (kind === "document") return `${base}/documents/${recordId}/versions`;
      if (kind === "version") return `${base}/versions/${recordId}`;
      if (kind === "job") return `${base}/maintenance/jobs/${recordId}`;
      if (kind === "draft") return `${base}/drafts/${recordId}`;
      return undefined;
    }
    case "podway": {
      if (kind !== "podway_session" || !safeRecordId(recordId)) return undefined;
      const params = new URLSearchParams();
      if (safeWorkspaceId(link.workspace_id)) {
        params.set("workspace", link.workspace_id);
        if (safeRecordId(link.worktree_ref)) params.set("worktree", link.worktree_ref);
      }
      params.set("session", recordId);
      return `/cockpit/workflows?${params.toString()}`;
    }
    case "gaori": {
      if (kind !== "run" || !safeRecordId(recordId)) return undefined;
      const params = new URLSearchParams();
      if (safeWorkspaceId(link.workspace_id)) {
        params.set("workspace", link.workspace_id);
        if (safeRecordId(link.worktree_ref)) params.set("worktree", link.worktree_ref);
      }
      params.set("run", recordId);
      return `/cockpit/checks?${params.toString()}`;
    }
    case "mulgae": {
      if (kind !== "run" || !safeRecordId(recordId)) return undefined;
      const params = new URLSearchParams();
      if (safeWorkspaceId(link.workspace_id)) params.set("workspace", link.workspace_id);
      params.set("run", recordId);
      return `/cockpit/reviews?${params.toString()}`;
    }
    case "haepari": {
      if (!safeRecordId(recordId)) return undefined;
      const params = new URLSearchParams();
      if (kind === "job") {
        params.set("job", recordId);
        return `/cockpit/resources?${params.toString()}`;
      }
      if (kind === "lock") {
        params.set("lock", recordId);
        return `/cockpit/resources?${params.toString()}`;
      }
      return undefined;
    }
    case "sorage": {
      if (!safeRecordId(recordId)) return undefined;
      const params = new URLSearchParams();
      if (kind === "handoff") {
        params.set("subview", "handoffs");
        params.set("handoff", recordId);
        return `/cockpit/handoffs-memos?${params.toString()}`;
      }
      if (kind === "memo") {
        params.set("subview", "memos");
        params.set("memo", recordId);
        return `/cockpit/handoffs-memos?${params.toString()}`;
      }
      if (kind === "channel") {
        params.set("subview", "channels");
        params.set("channel", recordId);
        return `/cockpit/handoffs-memos?${params.toString()}`;
      }
      return undefined;
    }
    case "sanho": {
      if (kind !== "sanho_log_entry" || !safeRecordId(recordId)) return undefined;
      const params = new URLSearchParams();
      if (safeWorkspaceId(link.workspace_id)) {
        params.set("workspace", link.workspace_id);
        if (safeRecordId(link.worktree_ref)) params.set("worktree", link.worktree_ref);
      }
      params.set("view", "log");
      params.set("entry", recordId);
      return `/cockpit/docs-sync?${params.toString()}`;
    }
    default:
      return undefined;
  }
}
