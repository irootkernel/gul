export interface HostIdentity {
  principal_id: string;
  library_id: string;
  scope: {
    kind: string;
    actions?: string[];
    project_ids?: string[];
  };
  journalScopeId: string;
}

export interface HostRequest {
  method: string;
  path: string;
  headers: Headers;
  body?: string | Uint8Array;
  passive: boolean;
  signal: AbortSignal;
}

export interface HostTransport {
  request(request: HostRequest): Promise<Response>;
  events(options: {cursor: string | null; signal: AbortSignal}): Promise<Response>;
  identity(options: {passive: boolean}): Promise<HostIdentity | null>;
}

export type LibraryFeatures = Partial<Record<"search" | "annotations" | "drafts" | "review" | "revisit" | "lifecycle" | "purge" | "ai" | "context_refs", boolean>>;

export type ConsolePage<T> = {items: T[]; next_cursor: string | null};
export type ConsolePosition = {page_path: string | null; page_query: string; page_fragment: string; opened: boolean};
export type ConsoleCAS<T> = {value: T} & (
  {exists: true; etag: string; revision: number | string} |
  {exists: false; etag: null; revision: null; required_precondition: "if_none_match_star"}
);
export type ConsoleJob = {job_id: string; kind: string; state: string; cancel_requested?: boolean; created_at?: string; updated_at?: string; context_refs?: string[]};
export type ConsoleNote = {
  annotation_id: string; document_id: string; body: string | null; selected_text: string | null;
  anchor?: {version_id: string};
  editability: "editable" | "protected"; revision: number; etag: string;
};

export type LibraryProject = {
  project_id: string;
  name: string;
  lifecycle: string;
  revision: number;
  updated_at?: string;
  etag?: string;
};

export type LibraryDocument = {
  document_id: string;
  project_id: string;
  title: string;
  lifecycle: string;
  latest_version_id: string | null;
  revision: number;
  updated_at: string;
  document_purpose?: string;
  project_name_snapshot?: string;
  review_state?: "unreviewed" | "reviewing" | "reviewed" | null;
  reviewed_at?: string | null;
  last_reviewed_version_id?: string | null;
  updated_since_review?: boolean | null;
  continue_review_version_id?: string | null;
  revisit?: boolean | null;
  context_refs?: string[];
  etag: string;
};

export type LibraryVersion = {
  version_id: string;
  document_id: string;
  sequence: number;
  base_version_id?: string | null;
  title_snapshot?: string;
  default_page: string | null;
  document_purpose?: string;
  project_name_snapshot?: string;
  context_refs?: string[];
  etag: string;
};

export type LibraryDraftState = "preparing" | "ready" | "published" | "rejected" | "failed";

export type LibraryDraft = {
  draft_id: string;
  project_id: string;
  document_id: string | null;
  base_version_id: string | null;
  published_version_id?: string | null;
  state: LibraryDraftState;
  revision: number;
  etag: string;
  created_at: string;
  updated_at: string;
  candidate_origin?: string;
  document_purpose?: string;
  project_name_snapshot?: string;
  title?: string | null;
  default_page?: string | null;
};

export type LibraryDraftHistoryItem = {
  draft_id: string;
  revision: number;
  state: string;
  created_at: string;
  candidate_origin?: string;
  title?: string | null;
  default_page?: string | null;
};

export type LibraryFile = {
  path: string;
  kind: string;
  byte_size?: number | string;
  media_type?: string;
  etag?: string;
};

export type LibraryReferenceItem = {
  id?: string;
  reference_id?: string;
  edge_id?: string;
  label?: string | null;
  resolution?: string;
  reader_url?: string | null;
};

export type LibraryReviewValue = {
  state: "unreviewed" | "reviewing" | "reviewed";
  reviewed_at: string | null;
};

export type LibraryRevisitValue = {
  flag: boolean;
};
