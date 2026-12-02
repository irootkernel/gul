// Browser-safe projections of the Haeryong fd7823b read DTOs.
export interface ListPage<T> {
  items: T[];
  next_cursor: string | null;
}

export interface Capabilities {
  library_id: string;
  api_version: string;
  runtime_generation?: string;
  stream_epoch?: string;
  unfiled_project_id?: string;
  features: Record<string, boolean | undefined>;
}

export interface LibraryAvailability {
  operations: Record<string, {cost: boolean} | undefined>;
  events: boolean;
  viewer: boolean;
}

export interface ProjectView {
  project_id: string;
  name: string;
  lifecycle: string;
  revision: number;
  permissions_revision: number;
  updated_at: string;
  etag: string;
}

export type DocumentPurpose = "plan" | "result_report" | "decision_request" | "investigation" | "explanation";
export type PurposeFilter = DocumentPurpose | "unclassified";
export type ReviewFilter = "reviewing" | "updated_since_review";
export type ReviewState = "unreviewed" | "reviewing" | "reviewed";

export interface DocumentFilter {
  documentPurpose?: PurposeFilter;
  projectId?: string;
  lifecycle?: string;
  cursor?: string;
  revisit?: "true" | "false";
  review?: ReviewFilter;
}

export interface DocumentView {
  document_id: string;
  project_id: string;
  title: string;
  lifecycle: string;
  latest_version_id: string | null;
  revision: number;
  updated_at: string;
  etag: string;
  document_purpose?: DocumentPurpose;
  project_name_snapshot?: string;
  purpose_version_id?: string;
  review_state?: ReviewState | null;
  revisit?: boolean | null;
  reviewed_at?: string | null;
  last_reviewed_version_id?: string | null;
  updated_since_review?: boolean | null;
  continue_review_version_id?: string | null;
}

export interface VersionView {
  version_id: string;
  document_id: string;
  sequence: number;
  base_version_id: string | null;
  title_snapshot: string;
  default_page: string | null;
  viewer_profile: string;
  source_basis: string;
  payload_sha256: string;
  manifest_sha256: string;
  supplied_metadata_sha256: string | null;
  etag: string;
  document_purpose?: DocumentPurpose;
  project_name_snapshot?: string;
}

export interface FileEntryView {
  path: string;
  kind: "file" | "directory" | "symlink";
  byte_size: string;
  bytes_sha256?: string;
  media_type?: string;
  preview: string;
  etag: string;
}

export type SearchKind = "document" | "page" | "region" | "source" | "attachment";

export interface SearchRequest {
  document_purpose?: PurposeFilter;
  q: string;
  project_id?: string;
  lifecycle?: "active" | "archived" | "all";
  versions?: "latest" | "all";
  kind?: SearchKind;
  cursor?: string;
  limit?: number;
}

export interface SearchHit {
  kind: SearchKind;
  project_id: string;
  document_id: string;
  version_id: string;
  sequence: number;
  title: string;
  lifecycle: string;
  page_path: string | null;
  region_id: string | null;
  source_id: string | null;
  anchor_state: string;
  body_state: string;
  match_fields: string[];
  snippet: string | null;
  document_purpose?: DocumentPurpose;
  project_name_snapshot?: string;
}

export interface SearchPage extends ListPage<SearchHit> {
  query: {text: string; normalized: string; mode: string};
  filters: {document_purpose?: PurposeFilter | null; project_id: string | null; lifecycle: string; versions: string; kind: SearchKind | null};
  total_matches: string;
  index: {
    state: "empty" | "pending" | "partial" | "complete" | "failed";
    versions_total: string | null;
    versions_complete: string | null;
    files_total: string | null;
    files_discovered: string | null;
    html_total: string | null;
    html_complete: string | null;
    html_pending: string | null;
    html_failed: string | null;
    unsupported_bodies: string | null;
    discovery_complete: boolean;
    limitations: string[];
    reasons?: {code: string; version_count: string}[];
  };
}

export interface AnnotationAnchor {
  version_id: string;
  page_path: string | null;
  region_id: string | null;
  page_query: string;
  page_fragment: string;
}

export interface AnnotationView {
  annotation_id: string;
  document_id: string;
  original_anchor: AnnotationAnchor;
  anchor: AnnotationAnchor;
  body: string | null;
  has_body_ref?: boolean;
  selected_text: string | null;
  created_at: string;
  updated_at: string;
  deleted_at: string | null;
  revision: number;
  etag: string;
  resolution: {status: "resolved" | "unresolved"; reason: string | null};
  action: "create" | "edit" | "reattach" | "delete";
}

export interface ReviewView {
  version_id: string;
  exists: boolean;
  value: {state: ReviewState; reviewed_at: string | null};
  revision: number | null;
  etag: string | null;
  required_precondition?: "if_none_match_star";
}

export interface RevisitView {
  document_id: string;
  exists: boolean;
  value: {flag: boolean};
  revision: number | null;
  etag: string | null;
  required_precondition?: "if_none_match_star";
}

export interface PackageStream {
  body: ReadableStream<Uint8Array>;
  cancel(): void;
  validator?: {sha256: string; byte_size: number};
}

export interface EventStreamResync {
  reason: string;
  stream_epoch: string;
  head: string;
  resume_cursor: string;
}

export interface EventSubscription {
  onInvalidation?(listener: () => unknown): () => void;
  onResync?(listener: (resync: EventStreamResync) => unknown): () => void;
  onCursor?(listener: (cursor: string) => void): () => void;
  closed: Promise<void>;
  close(): void;
}

// The Library uses this read-only subset of the HaeryongClient signatures.
export interface HaeryongClient {
  serviceStatus(): Promise<unknown>;
  capabilities(): Promise<Capabilities>;
  listProjects(cursor?: string): Promise<ListPage<ProjectView>>;
  listDocuments(filter: DocumentFilter): Promise<ListPage<DocumentView>>;
  documentDetail(documentId: string): Promise<DocumentView>;
  documentVersions(documentId: string, cursor?: string): Promise<ListPage<VersionView>>;
  versionDetail(versionId: string): Promise<VersionView>;
  versionFiles(versionId: string, cursor?: string): Promise<ListPage<FileEntryView>>;
  search(request: SearchRequest): Promise<SearchPage>;
  annotationList(versionId: string, cursor?: string): Promise<ListPage<AnnotationView>>;
  reviewGet(versionId: string): Promise<ReviewView>;
  revisitGet(documentId: string): Promise<RevisitView>;
  fileStream?(versionId: string, path: string): Promise<PackageStream>;
  subscribeEvents(): EventSubscription;
}
