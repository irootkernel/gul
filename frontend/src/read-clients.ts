import {createClient, type Client, type Transport} from "@connectrpc/connect";
import {ConversationKind, PushService, ConversationService, EventsService, SessionService, OperatorService, FileService as AttachmentService, SettingsService, WorkspaceService, type ListConversationResponse, type SessionSummary} from "../../api/generated/ts/gul/v2/gul_pb";
import {conversationCopy, healthCopy, modeCopy, stateCopy} from "./i18n/ko";
import {DiagnosticsService, FileService} from "../../api/generated/ts/gul/v2/gul_pb";
import type {FileClient} from "./file-pane";
import type {AuthClient} from "./auth-client";
import type {CockpitRequest} from "./platform/library-transport";
import {createWorkflowsClient, type WorkflowsClient} from "./workflows-client";
import {createChecksClient, type ChecksClient} from "./checks-client";
import {createDocsSyncClient, type DocsSyncClient} from "./docs-sync-client";
import {createUsageClient, type UsageClient} from "./usage-client";
import {createCockpitInvokeQueue, type CockpitInvokeQueue} from "./cockpit-invoke-queue";
import {createResourcesClient, type ResourcesClient} from "./resources-client";
import {createReviewsClient, type ReviewsClient} from "./reviews-client";
import {createHandoffsClient, type HandoffsClient} from "./handoffs-client";
import {createMemosClient, type MemosClient} from "./memos-client";
import {createChannelsClient, type ChannelsClient} from "./channels-client";
import {createWorkspaceRefsClient, type WorkspaceRefsClient} from "./workspace-refs";
import {createCorrelationClient, type CorrelationClient} from "./correlation-client";

export interface ReadClients {diagnostics: Client<typeof DiagnosticsService>;push: Client<typeof PushService>;settings: Client<typeof SettingsService>;workspaces: Client<typeof WorkspaceService>;attachments: Pick<Client<typeof AttachmentService>, "stageAttachment" | "discardAttachment">;files: FileClient;operator: Client<typeof OperatorService>;sessions: Client<typeof SessionService>;conversation: Client<typeof ConversationService>;events: Client<typeof EventsService>;stepUp?: AuthClient["stepUp"];workflows?: WorkflowsClient;checks?: ChecksClient;docsSync?: DocsSyncClient;usage?: UsageClient;cockpitQueue?: CockpitInvokeQueue;resources?: ResourcesClient;reviews?: ReviewsClient;handoffs?: HandoffsClient;memos?: MemosClient;channels?: ChannelsClient;workspaceRefs?: WorkspaceRefsClient;correlation?: CorrelationClient}
export function createReadClients(transport: Transport, stepUp?: AuthClient["stepUp"], cockpit?: CockpitRequest): ReadClients {
  const files = createClient(FileService, transport);
  return {diagnostics: createClient(DiagnosticsService, transport),push: createClient(PushService, transport),settings: createClient(SettingsService, transport), workspaces: createClient(WorkspaceService, transport), attachments: createClient(AttachmentService, transport), files: {
    listDirectory: request => files.listDirectory({...request, relativePath: request.relativePath || "."}),
    readPreview: request => files.readPreview(request),
    getGitStatus: request => files.getGitStatus({...request, relativePath: request.relativePath || "."}),
    compareFixedRevisions: request => files.compareFixedRevisions({...request, relativePath: request.relativePath || "."}),
    refreshFiles: request => files.refreshFiles(request),
    listChangedFiles: request => files.listChangedFiles(request),
  }, operator: createClient(OperatorService, transport), sessions: createClient(SessionService, transport), conversation: createClient(ConversationService, transport), events: createClient(EventsService, transport), ...(stepUp ? {stepUp} : {}),
    ...(cockpit ? cockpitClients(cockpit) : {})};
}
function cockpitClients(cockpit: CockpitRequest) {
  // One Invoke queue per call, so one per tab (architecture §15.2.3).
  const cockpitQueue = createCockpitInvokeQueue(cockpit);
  return {workflows: createWorkflowsClient(cockpit), checks: createChecksClient(cockpit), docsSync: createDocsSyncClient(cockpit),
    usage: createUsageClient(cockpit), cockpitQueue, resources: createResourcesClient(cockpitQueue, cockpit), reviews: createReviewsClient(cockpitQueue, cockpit),
    handoffs: createHandoffsClient(cockpitQueue, cockpit), memos: createMemosClient(cockpitQueue, cockpit), channels: createChannelsClient(cockpitQueue), workspaceRefs: createWorkspaceRefsClient(cockpit), correlation: createCorrelationClient(cockpit)};
}
export function validateSummary(s: SessionSummary): SessionSummary {
  if (!s.sessionId || s.sessionId.length > 256 || !s.workspaceId || !s.name || s.name.length > 256 ||
      !(s.mode in modeCopy) || !(s.state in stateCopy) || !(s.health in healthCopy) ||
      s.mode === 0 || s.state === 0 || s.health === 0 || Array.from(s.preview).length > 200 || s.pendingApprovals > 256) throw new Error("invalid session summary");
  return s;
}
export function validateConversation(page: ListConversationResponse): ListConversationResponse {
  if (page.items.length > 100 || page.before && !/^\d{1,20}$/.test(page.before) || page.after && !/^\d{1,20}$/.test(page.after)) throw new Error("invalid conversation page");
  let previous: bigint | undefined;
  let previousUserOrdinal: bigint | undefined;
  for (const item of page.items) {
    if (!/^\d{1,20}$/.test(item.cursor) || !(item.kind in conversationCopy) || item.kind === 0 || !item.occurredAt ||
        new TextEncoder().encode(item.text).length > 256 * 1024 || item.hasOriginal && (!/^[a-f0-9]{64}$/.test(item.originalSha256) || item.originalLength > 64n * 1024n * 1024n) ||
        previous !== undefined && BigInt(item.cursor) >= previous) throw new Error("invalid conversation item");
    if (item.kind !== ConversationKind.USER && item.promptOrdinal !== 0n) throw new Error("invalid prompt ordinal");
    if (item.kind === ConversationKind.USER) {
      if (item.promptOrdinal < 0n) throw new Error("invalid prompt ordinal");
      if (item.promptOrdinal > 0n) {
        if (previousUserOrdinal !== undefined && item.promptOrdinal >= previousUserOrdinal) throw new Error("invalid prompt ordinal");
        previousUserOrdinal = item.promptOrdinal;
      }
    }
    previous = BigInt(item.cursor);
  }
  return page;
}
export async function verifiedOriginal(clients: ReadClients, sessionId: string, cursor: string, expected?: {originalLength: bigint; originalSha256: string}): Promise<string> {
  const v = await clients.conversation.readOriginal({sessionId, cursor});
  if (v.byteLength !== BigInt(v.data.length) || v.byteLength > 64n * 1024n * 1024n || !/^[a-f0-9]{64}$/.test(v.sha256)) throw new Error("invalid original length");
  if (expected && (v.byteLength !== expected.originalLength || v.sha256 !== expected.originalSha256)) throw new Error("original reference changed");
  const sum = new Uint8Array(await crypto.subtle.digest("SHA-256", new Uint8Array(v.data)));
  if (Array.from(sum, byte => byte.toString(16).padStart(2, "0")).join("") !== v.sha256) throw new Error("invalid original digest");
  return new TextDecoder("utf-8", {fatal: true, ignoreBOM: true}).decode(v.data);
}
