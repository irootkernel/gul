import {isPrivateHandleRef} from "./correlation-client";
import {object} from "./platform/library-transport";
import type {ToolHealthState} from "./tool-health";

export class HandoffShapeError extends Error {
  constructor(field: string) {
    super(`invalid handoff payload: ${field}`);
  }
}

export const MAX_INLINE_ARTIFACT_BYTES = 2 * 1024 * 1024;

export type SorageProject = {
  id: string;
  slug: string;
  displayName: string | null;
  description: string | null;
  status: string | null;
  archived: boolean;
  createdAt: string | null;
  updatedAt: string | null;
};

export type SorageProjectRow = {
  project: SorageProject;
  bindingCount: number | null;
  unbound: boolean;
};

export type HandoffArtifact = {
  id: string | null;
  mimeType: string | null;
  sizeBytes: number | null;
  sha256: string | null;
  originalName: string | null;
  materialized: boolean | null;
};

export type HandoffNextActors = {
  reviewNextActor: string | null;
  administrativeNextActor: string | null;
};

export type HandoffReadEvidence = {
  revision: number | null;
  status: string | null;
  readAt: string | null;
};

export type HandoffProcessingEvidence = {
  revision: number | null;
  status: string | null;
  startedAt: string | null;
  completedAt: string | null;
};

export type HandoffComment = {
  handoffId: string | null;
  authorKind: string | null;
  authorProjectId: string | null;
  targetRevision: number | null;
  purpose: string | null;
  active: boolean | null;
  createdAt: string | null;
  updatedAt: string | null;
};

export type Handoff = {
  id: string;
  dispatchGroupId: string | null;
  supersedesHandoffId: string | null;
  title: string;
  senderKind: string | null;
  senderProjectId: string | null;
  senderProjectSlug: string | null;
  recipientProjectId: string | null;
  recipientProjectSlug: string | null;
  revision: number;
  rowVersion: number;
  reviewState: string;
  firstFetchedAt: string | null;
  reviewEngagedAt: string | null;
  pinned: boolean;
  archivedAt: string | null;
  deletedAt: string | null;
  createdAt: string | null;
  updatedAt: string | null;
  pendingDeletionRequest: boolean;
  hasReviewNote: boolean;
  consecutiveNoChangeResolutions: number | null;
  nextActors: HandoffNextActors | null;
  read: HandoffReadEvidence | null;
  processing: HandoffProcessingEvidence | null;
  comment: HandoffComment | null;
  currentArtifact: HandoffArtifact | null;
  contextRefs: string[];
};

export type HandoffListPage = {
  handoffs: Handoff[];
  nextCursor: string | null;
};

export type HandoffReviewNote = {
  id: string | null;
  handoffId: string | null;
  authorKind: string | null;
  authorProjectId: string | null;
  targetRevision: number | null;
  body: string;
  createdAt: string | null;
  updatedAt: string | null;
};

export type HandoffEvent = {
  id: string;
  eventType: string;
  actorKind: string | null;
  actorId: string | null;
  rowVersion: number | null;
  createdAt: string | null;
};

export type HandoffMutationOutcome = {
  handoffId: string | null;
  reviewState: string | null;
  revision: number | null;
  rowVersion: number | null;
  acceptedRevision: number | null;
  pinned: boolean | null;
  archived: boolean | null;
  deleted: boolean | null;
  replayed: boolean | null;
  warning: string | null;
};

export const HANDOFF_REVIEW_STATES = [
  "awaiting_recipient",
  "changes_requested",
  "accepted",
  "declined",
  "withdrawn",
] as const;

export type HandoffReviewState = (typeof HANDOFF_REVIEW_STATES)[number];

export type HandoffFilters = {
  state: string;
  sender: string;
  recipient: string;
  includeArchived: boolean;
  includeDeleted: boolean;
};

export const defaultHandoffFilters: HandoffFilters = {
  state: "",
  sender: "",
  recipient: "",
  includeArchived: false,
  includeDeleted: false,
};

export function isDefaultHandoffFilters(filters: HandoffFilters): boolean {
  return filters.state === "" &&
    filters.sender === "" &&
    filters.recipient === "" &&
    !filters.includeArchived &&
    !filters.includeDeleted;
}

export type HandoffsConnection =
  | "idle"
  | "connecting"
  | "live"
  | "outage"
  | "waiting"
  | "incompatibleOpen"
  | "incompatibleClosed"
  | "busy";

export type HandoffsAreaState =
  | "loading"
  | "disabled"
  | "unregistered"
  | "absent"
  | "remoteHidden"
  | "unavailable"
  | "denied"
  | "incompatible"
  | "busy"
  | "ready";

export type ArtifactPreviewMode = "markdown" | "plain" | "download-only";

function reqString(value: unknown, field: string): string {
  if (typeof value !== "string" || value.length === 0) throw new HandoffShapeError(field);
  return value;
}

function optString(value: unknown, field: string): string | null {
  if (value === undefined || value === null) return null;
  if (typeof value !== "string") throw new HandoffShapeError(field);
  return value;
}

function optBool(value: unknown, field: string): boolean | null {
  if (value === undefined || value === null) return null;
  if (typeof value !== "boolean") throw new HandoffShapeError(field);
  return value;
}

function optInt(value: unknown, field: string): number | null {
  if (value === undefined || value === null) return null;
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < 0) throw new HandoffShapeError(field);
  return value;
}

function reqInt(value: unknown, field: string): number {
  const parsed = optInt(value, field);
  if (parsed === null) throw new HandoffShapeError(field);
  return parsed;
}

export function parseProjectList(raw: unknown): SorageProjectRow[] {
  if (!Array.isArray(raw)) throw new HandoffShapeError("projects");
  return raw.map((item, idx) => {
    const doc = object(item);
    if (!doc) throw new HandoffShapeError(`projects[${idx}]`);
    const proj = object(doc.project);
    if (!proj) throw new HandoffShapeError(`projects[${idx}].project`);
    return {
      project: {
        id: reqString(proj.id, `projects[${idx}].project.id`),
        slug: reqString(proj.slug, `projects[${idx}].project.slug`),
        displayName: optString(proj.displayName, `projects[${idx}].project.displayName`),
        description: optString(proj.description, `projects[${idx}].project.description`),
        status: optString(proj.status, `projects[${idx}].project.status`),
        archived: optBool(proj.archived, `projects[${idx}].project.archived`) ?? false,
        createdAt: optString(proj.createdAt, `projects[${idx}].project.createdAt`),
        updatedAt: optString(proj.updatedAt, `projects[${idx}].project.updatedAt`),
      },
      bindingCount: optInt(doc.bindingCount, `projects[${idx}].bindingCount`),
      unbound: optBool(doc.unbound, `projects[${idx}].unbound`) ?? false,
    };
  });
}

export function parseArtifactSummary(raw: unknown, field = "artifact"): HandoffArtifact | null {
  if (raw === undefined || raw === null) return null;
  const doc = object(raw);
  if (!doc) throw new HandoffShapeError(field);
  return {
    id: optString(doc.id, `${field}.id`),
    mimeType: optString(doc.mimeType, `${field}.mimeType`),
    sizeBytes: optInt(doc.sizeBytes, `${field}.sizeBytes`),
    sha256: optString(doc.sha256, `${field}.sha256`),
    originalName: optString(doc.originalName, `${field}.originalName`),
    materialized: optBool(doc.materialized, `${field}.materialized`),
  };
}

export function parseArtifactEnvelope(raw: unknown): HandoffArtifact | null {
  const doc = object(raw);
  if (!doc) throw new HandoffShapeError("artifactEnvelope");
  return parseArtifactSummary(doc.artifact, "artifact");
}

export function parseHandoff(raw: unknown, field = "handoff"): Handoff {
  const doc = object(raw);
  if (!doc) throw new HandoffShapeError(field);
  const nextRaw = doc.nextActors === undefined || doc.nextActors === null ? null : object(doc.nextActors);
  if (doc.nextActors !== undefined && doc.nextActors !== null && !nextRaw) throw new HandoffShapeError(`${field}.nextActors`);
  const readRaw = doc.read === undefined || doc.read === null ? null : object(doc.read);
  if (doc.read !== undefined && doc.read !== null && !readRaw) throw new HandoffShapeError(`${field}.read`);
  const procRaw = doc.processing === undefined || doc.processing === null ? null : object(doc.processing);
  if (doc.processing !== undefined && doc.processing !== null && !procRaw) throw new HandoffShapeError(`${field}.processing`);
  const commentRaw = doc.comment === undefined || doc.comment === null ? null : object(doc.comment);
  if (doc.comment !== undefined && doc.comment !== null && !commentRaw) throw new HandoffShapeError(`${field}.comment`);
  return {
    id: reqString(doc.id, `${field}.id`),
    dispatchGroupId: optString(doc.dispatchGroupId, `${field}.dispatchGroupId`),
    supersedesHandoffId: optString(doc.supersedesHandoffId, `${field}.supersedesHandoffId`),
    title: optString(doc.title, `${field}.title`) ?? "",
    senderKind: optString(doc.senderKind, `${field}.senderKind`),
    senderProjectId: optString(doc.senderProjectId, `${field}.senderProjectId`),
    senderProjectSlug: optString(doc.senderProjectSlug, `${field}.senderProjectSlug`),
    recipientProjectId: optString(doc.recipientProjectId, `${field}.recipientProjectId`),
    recipientProjectSlug: optString(doc.recipientProjectSlug, `${field}.recipientProjectSlug`),
    revision: reqInt(doc.revision, `${field}.revision`),
    rowVersion: reqInt(doc.rowVersion, `${field}.rowVersion`),
    reviewState: optString(doc.reviewState, `${field}.reviewState`) ?? "awaiting_recipient",
    firstFetchedAt: optString(doc.firstFetchedAt, `${field}.firstFetchedAt`),
    reviewEngagedAt: optString(doc.reviewEngagedAt, `${field}.reviewEngagedAt`),
    pinned: optBool(doc.pinned, `${field}.pinned`) ?? false,
    archivedAt: optString(doc.archivedAt, `${field}.archivedAt`),
    deletedAt: optString(doc.deletedAt, `${field}.deletedAt`),
    createdAt: optString(doc.createdAt, `${field}.createdAt`),
    updatedAt: optString(doc.updatedAt, `${field}.updatedAt`),
    pendingDeletionRequest: optBool(doc.pendingDeletionRequest, `${field}.pendingDeletionRequest`) ?? false,
    hasReviewNote: optBool(doc.hasReviewNote, `${field}.hasReviewNote`) ?? false,
    consecutiveNoChangeResolutions: optInt(doc.consecutiveNoChangeResolutions, `${field}.consecutiveNoChangeResolutions`),
    nextActors: nextRaw ? {
      reviewNextActor: optString(nextRaw.reviewNextActor, `${field}.nextActors.reviewNextActor`),
      administrativeNextActor: optString(nextRaw.administrativeNextActor, `${field}.nextActors.administrativeNextActor`),
    } : null,
    read: readRaw ? {
      revision: optInt(readRaw.revision, `${field}.read.revision`),
      status: optString(readRaw.status, `${field}.read.status`),
      readAt: optString(readRaw.readAt, `${field}.read.readAt`),
    } : null,
    processing: procRaw ? {
      revision: optInt(procRaw.revision, `${field}.processing.revision`),
      status: optString(procRaw.status, `${field}.processing.status`),
      startedAt: optString(procRaw.startedAt, `${field}.processing.startedAt`),
      completedAt: optString(procRaw.completedAt, `${field}.processing.completedAt`),
    } : null,
    comment: commentRaw ? {
      handoffId: optString(commentRaw.handoffId, `${field}.comment.handoffId`),
      authorKind: optString(commentRaw.authorKind, `${field}.comment.authorKind`),
      authorProjectId: optString(commentRaw.authorProjectId, `${field}.comment.authorProjectId`),
      targetRevision: optInt(commentRaw.targetRevision, `${field}.comment.targetRevision`),
      purpose: optString(commentRaw.purpose, `${field}.comment.purpose`),
      active: optBool(commentRaw.active, `${field}.comment.active`),
      createdAt: optString(commentRaw.createdAt, `${field}.comment.createdAt`),
      updatedAt: optString(commentRaw.updatedAt, `${field}.comment.updatedAt`),
    } : null,
    currentArtifact: parseArtifactSummary(doc.currentArtifact, `${field}.currentArtifact`),
    contextRefs: Array.isArray(doc.context_refs)
      ? doc.context_refs.filter((ref): ref is string => typeof ref === "string" && !isPrivateHandleRef(ref))
      : [],
  };
}

export function parseHandoffList(raw: unknown, pageNext?: string | null): HandoffListPage {
  const doc = object(raw);
  if (!doc) throw new HandoffShapeError("handoffList");
  const listRaw = doc.handoffs;
  if (!Array.isArray(listRaw)) throw new HandoffShapeError("handoffList.handoffs");
  const handoffs = listRaw.map((item, idx) => parseHandoff(item, `handoffList.handoffs[${idx}]`));
  const dataCursor = optString(doc.nextCursor, "handoffList.nextCursor");
  const resolved = pageNext !== undefined ? pageNext : dataCursor;
  return {handoffs, nextCursor: resolved && resolved.length > 0 ? resolved : null};
}

export function parseReviewNote(raw: unknown): HandoffReviewNote | null {
  if (raw === undefined || raw === null) return null;
  const doc = object(raw);
  if (!doc) throw new HandoffShapeError("reviewNote");
  return {
    id: optString(doc.id, "reviewNote.id"),
    handoffId: optString(doc.handoffId, "reviewNote.handoffId"),
    authorKind: optString(doc.authorKind, "reviewNote.authorKind"),
    authorProjectId: optString(doc.authorProjectId, "reviewNote.authorProjectId"),
    targetRevision: optInt(doc.targetRevision, "reviewNote.targetRevision"),
    body: optString(doc.body, "reviewNote.body") ?? "",
    createdAt: optString(doc.createdAt, "reviewNote.createdAt"),
    updatedAt: optString(doc.updatedAt, "reviewNote.updatedAt"),
  };
}

export function parseHandoffEvents(raw: unknown): HandoffEvent[] {
  if (!Array.isArray(raw)) throw new HandoffShapeError("handoffEvents");
  return raw.map((item, idx) => {
    const doc = object(item);
    if (!doc) throw new HandoffShapeError(`handoffEvents[${idx}]`);
    return {
      id: reqString(doc.id, `handoffEvents[${idx}].id`),
      eventType: reqString(doc.eventType, `handoffEvents[${idx}].eventType`),
      actorKind: optString(doc.actorKind, `handoffEvents[${idx}].actorKind`),
      actorId: optString(doc.actorId, `handoffEvents[${idx}].actorId`),
      rowVersion: optInt(doc.rowVersion, `handoffEvents[${idx}].rowVersion`),
      createdAt: optString(doc.createdAt, `handoffEvents[${idx}].createdAt`),
    };
  });
}

export function parseMutationOutcome(raw: unknown): HandoffMutationOutcome {
  const doc = object(raw);
  if (!doc) throw new HandoffShapeError("mutationOutcome");
  const nested = doc.handoff !== undefined ? object(doc.handoff) : undefined;
  if (doc.handoff !== undefined && !nested) throw new HandoffShapeError("mutationOutcome.handoff");
  const src = nested ?? doc;
  return {
    handoffId: optString(nested ? src.id : doc.handoffId, "mutationOutcome.handoffId"),
    reviewState: optString(src.reviewState, "mutationOutcome.reviewState"),
    revision: optInt(src.revision, "mutationOutcome.revision"),
    rowVersion: optInt(src.rowVersion, "mutationOutcome.rowVersion"),
    acceptedRevision: optInt(doc.acceptedRevision, "mutationOutcome.acceptedRevision"),
    pinned: optBool(doc.pinned, "mutationOutcome.pinned"),
    archived: optBool(doc.archived, "mutationOutcome.archived"),
    deleted: optBool(doc.deleted, "mutationOutcome.deleted"),
    replayed: optBool(doc.replayed, "mutationOutcome.replayed"),
    warning: optString(doc.warning, "mutationOutcome.warning"),
  };
}

const forbiddenInlineMimes = new Set([
  "text/html",
  "application/xhtml+xml",
  "image/svg+xml",
  "text/xml",
  "application/xml",
  "text/javascript",
  "application/javascript",
]);

const forbiddenInlineExtensions = new Set([
  ".html",
  ".htm",
  ".xhtml",
  ".svg",
  ".xml",
  ".js",
  ".mjs",
  ".cjs",
]);

function fileExtension(name: string | null | undefined): string {
  if (!name) return "";
  const base = name.split(/[/\\]/).pop() ?? "";
  const dot = base.lastIndexOf(".");
  if (dot <= 0) return "";
  return base.slice(dot).toLowerCase();
}

/**
 * Returns true when two artifact summaries both report an identity (id or sha256)
 * and disagree on either value, indicating a revision change between metadata reads.
 */
export function artifactsDisagree(
  currentArtifact: HandoffArtifact | null | undefined,
  separateArtifact: HandoffArtifact | null | undefined,
): boolean {
  if (!currentArtifact || !separateArtifact) return false;
  const currId = currentArtifact.id?.trim() ?? "";
  const sepId = separateArtifact.id?.trim() ?? "";
  if (currId && sepId && currId !== sepId) return true;
  const currSha = currentArtifact.sha256?.trim().toLowerCase() ?? "";
  const sepSha = separateArtifact.sha256?.trim().toLowerCase() ?? "";
  if (currSha && sepSha && currSha !== sepSha) return true;
  return false;
}

/**
 * Classifies whether an artifact may be rendered inline (strictly text-only
 * Markdown or plain text <= 2 MiB) or must be download-only. HTML, XHTML, SVG,
 * XML, scripts, oversized files, and binaries are always download-only.
 */
export function classifyArtifactPreview(artifact: HandoffArtifact | null | undefined): ArtifactPreviewMode {
  if (!artifact) return "download-only";
  if (artifact.sizeBytes !== null && artifact.sizeBytes > MAX_INLINE_ARTIFACT_BYTES) return "download-only";
  const mime = (artifact.mimeType ?? "").split(";")[0]?.trim().toLowerCase() ?? "";
  const ext = fileExtension(artifact.originalName);
  if (forbiddenInlineMimes.has(mime) || forbiddenInlineExtensions.has(ext)) return "download-only";
  if (mime === "text/markdown" || mime === "text/x-markdown") return "markdown";
  if (mime === "text/plain") return ext === ".md" || ext === ".markdown" ? "markdown" : "plain";
  if (mime === "" || mime === "application/octet-stream") {
    if (ext === ".md" || ext === ".markdown") return "markdown";
    if (ext === ".txt") return "plain";
  }
  return "download-only";
}

/** Extracts a safe basename for `<a download>` from originalName or Content-Disposition. */
export function safeDownloadFilename(
  originalName?: string | null,
  contentDisposition?: string | null,
  fallback = "artifact",
): string {
  let candidate = originalName ?? "";
  if (!candidate && contentDisposition) {
    const utf8 = /filename\*\s*=\s*UTF-8''([^\r\n;]+)/i.exec(contentDisposition)?.[1];
    if (utf8) {
      try { candidate = decodeURIComponent(utf8); } catch { candidate = utf8; }
    } else {
      const quoted = /filename\s*=\s*"([^"\r\n]+)"/i.exec(contentDisposition)?.[1];
      const bare = /filename\s*=\s*([^;\r\n]+)/i.exec(contentDisposition)?.[1];
      candidate = (quoted ?? bare ?? "").trim();
    }
  }
  const base = candidate.split(/[/\\]/).pop() ?? "";
  const cleaned = base
    .replace(/[\p{Cc}\p{Bidi_Control}]/gu, "")
    .replace(/[<>:"|?*]/g, "_")
    .replace(/^\.+/, "")
    .trim()
    .slice(0, 120);
  return cleaned || fallback;
}

export function formatByteSize(bytes: number | null | undefined): string {
  if (bytes === null || bytes === undefined || !Number.isSafeInteger(bytes) || bytes < 0) return "—";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MiB`;
}

export function isHandoffDeleted(handoff: Pick<Handoff, "deletedAt" | "reviewState">): boolean {
  return Boolean(handoff.deletedAt) || handoff.reviewState === "deleted";
}

export function isHandoffDeletionPending(handoff: Pick<Handoff, "pendingDeletionRequest" | "reviewState">): boolean {
  return handoff.pendingDeletionRequest || handoff.reviewState === "deletion_requested";
}

export function isHandoffTerminalReview(handoff: Pick<Handoff, "reviewState">): boolean {
  return handoff.reviewState === "accepted" ||
    handoff.reviewState === "declined" ||
    handoff.reviewState === "withdrawn";
}

export function composeHandoffsArea(
  health: ToolHealthState,
  connection: HandoffsConnection,
  failure: "denied" | "unavailable" | "incompatible" | "busy" | undefined,
  listStatus: string,
): HandoffsAreaState {
  if (health === "loading") return "loading";
  if (health === "disabled" || health === "unregistered" || health === "absent" || health === "remoteHidden" || health === "incompatible") {
    return health;
  }
  if (health === "unavailable") return "unavailable";
  if (failure === "denied") return "denied";
  if (failure === "incompatible" || connection === "incompatibleOpen" || connection === "incompatibleClosed") return "incompatible";
  if (failure === "busy" || connection === "busy") return "busy";
  if (failure === "unavailable" || connection === "outage" || connection === "waiting") return "unavailable";
  if (health === "busy" && connection !== "live" && listStatus !== "ready" && listStatus !== "empty") return "busy";
  if (connection === "idle" && listStatus === "loading") return "loading";
  return "ready";
}
