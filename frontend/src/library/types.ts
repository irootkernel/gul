export interface HostIdentity {
  principal_id: string;
  library_id: string;
  scope: {
    kind: string;
    actions?: string[];
    project_ids?: string[];
  };
  journalScopeId: string;
  local_ingress?: boolean;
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

export type ManagerProviderStatus = {
  provider_id: string;
  driver_id?: string;
  transport_id?: string;
  minimum_version?: string;
  enabled: boolean;
  state: string;
  reason?: string;
  version?: string;
  authentication_mode?: string;
  approvals: string[];
  standing_agy_applied?: boolean;
  web_search_present?: boolean;
  workspace_file_deletion?: boolean;
};

export type ManagerProvidersView = {
  ai_enabled: boolean;
  config_revision: number | string;
  dolgorae_configured: boolean;
  dolgorae_ready: boolean;
  defaults: Record<string, string>;
  items: ManagerProviderStatus[];
};

export type ManagerPersona = {
  name: string;
  instructions: string;
  driver?: string;
  model?: string;
  effort?: string;
  web_search?: boolean;
};

export type ManagerProjectPersonas = {
  persona_ids: string[];
  default_persona_id: string | null;
};

export type ManagerRoleContract = {
  session_kind: string;
  sha256: string;
  byte_size: number | string;
};

export type ManagerPersonasView = {
  config_revision: number | string;
  default_persona_id: string | null;
  items: Record<string, ManagerPersona>;
  projects: Record<string, ManagerProjectPersonas>;
  role_contracts: ManagerRoleContract[];
};

export type ManagerRunSummary = {
  job_id: string;
  scope_kind: string;
  project_ids: string[];
  persona_id?: string;
  provider_id?: string;
  web_search: boolean;
  origin?: string;
  state: string;
  stage?: string;
  attempt_ids: string[];
  gates_passed?: boolean;
  refusal_reason?: string;
  created_at: string;
  updated_at: string;
};

export type ManagerRunListPage = ConsolePage<ManagerRunSummary>;

export type ManagerRunJobResult = {
  job_id: string;
  scope_kind: string;
  project_id?: string;
  project_ids: string[];
  persona_id?: string;
  provider_id?: string;
  web_search: boolean;
  state: string;
  coalesced: boolean;
  scope_hash?: string;
};

export type ManagerRunAdmitResult = {
  origin?: string;
  config_revision?: number | string;
  jobs?: ManagerRunJobResult[];
  operation_id?: string;
  state?: string;
};

export type ManagerGateOutcome = {
  gate: string;
  outcome: string;
  value?: unknown;
  evidence?: string;
  reason?: string;
};

export type ManagerAttemptAudit = {
  attempt_id: string;
  job_id: string;
  provider_id?: string;
  persona_id?: string;
  web_search: boolean;
  state: string;
  reason?: string;
  provider_request_id?: string;
  provider_session_id?: string;
  active_approvals: string[];
  attempt_facts?: {
    attempt_id?: string;
    web_search_recorded?: boolean;
    ended_without_output?: boolean;
    has_final_output?: boolean;
  };
  dolgorae?: {
    transport_id?: string;
    driver_id?: string;
    session_kind?: string;
    caller_ref?: string;
    daemon_binary?: {sha256?: string; version?: string; qualified: boolean};
    driver_binary?: {sha256?: string; version?: string; qualified: boolean};
    instruction_name?: string;
    instruction_sha256?: string;
    effective_settings?: Record<string, {value: unknown; evidence?: string}>;
    gates?: ManagerGateOutcome[];
    gates_passed: boolean;
    refusal_reason?: string;
    delivered_mailbox_message_ids?: string[];
    collected_note_ids?: string[];
    web_search_present?: boolean;
    web_search_activity?: {used: boolean; queries?: string[]; urls?: string[]; note?: string};
    changed_paths?: string[];
    removed_paths?: string[];
    draft_id?: string;
    workspace_capture_error?: string;
    denial_follow_up?: boolean;
    denial_no_output?: boolean;
    follow_up_turn_id?: string;
    native_error_code?: string;
    exit_proof?: {
      leader_exit: boolean;
      leader_exit_kind?: string;
      pgid_empty?: string;
      workspace_capture_allowed: boolean;
      reason?: string;
    };
    purge?: {
      attempted: boolean;
      confirmed: boolean;
      purged_at?: string;
      error?: string;
    };
  };
};

export type ManagerProposalView = {
  finding_id: string;
  job_id: string;
  kind: string;
  status: string;
  approval_required: boolean;
  reason?: string;
  held_reason?: string;
  rationale: string;
  uncertainty?: string;
  project_id: string;
  document_id: string | null;
  version_id: string | null;
  page_path?: string;
  attempt_id?: string;
  web_search_recorded?: boolean;
  ended_without_output?: boolean;
  correction?: {
    page_path: string;
    before_text: string;
    after_text: string;
    target_version_id: string;
    base_is_current: boolean;
  };
  lifecycle?: {
    operation: string;
    reason_class: string;
    replacing_document_id?: string;
    current_lifecycle: string;
    expected_revision: number | string;
    impact_digest: string;
    impact: Record<string, number | string>;
    affected_references: number | string;
  };
  decided_by?: string;
  decided_at?: string;
  revision: number | string;
  etag: string;
  created_at: string;
  updated_at: string;
};

export type ManagerProposalPage = ConsolePage<ManagerProposalView>;

export type ManagerProposalApprovalResult = {
  kind?: "text_correction" | "lifecycle";
  finding_id?: string;
  draft_id?: string;
  base_version_id?: string;
  proposed_version_id?: string;
  page_path?: string;
  status?: string;
  operation_id?: string;
  state?: string;
  result?: {
    plan_id?: string;
    document_id?: string;
    lifecycle?: string;
    previous_lifecycle?: string;
    revision?: number | string;
    changed?: boolean;
    job_id?: string;
  };
};

export type ManagerNoteSummary = {
  note_id: string;
  scope_kind: string;
  scope_targets: string[];
  kind: string;
  body_bytes: number | string;
  origin_attempt_id: string;
  created_at: string;
  expires_at: string | null;
  expired: boolean;
};

export type ManagerNoteSummaryPage = ConsolePage<ManagerNoteSummary>;

export type ManagerNoteDetail = {
  note_id: string;
  scope_kind: string;
  scope_targets: string[];
  kind: string;
  body: string;
  origin_attempt_id: string;
  created_at: string;
  expires_at: string | null;
  deleted_at?: string;
};

export type ManagerNoteDeleteResult = {
  note_id: string;
  deleted: boolean;
};

export type ManagerOperationOutcome = {
  operation_id: string;
  state: "accepted" | "pending" | "reconciling" | "completed" | "failed";
  original_status?: number | string;
  result?: unknown;
};
