import {ConversationKind, DeltaKind, Health, SessionMode, SessionState, type SessionSummary} from "../../../api/generated/ts/gul/v2/gul_pb";

export type DiagnosticHealthToken = "unknown" | "ready" | "unavailable" | "blocked" | "incompatible" | "stored" | "not_present";
export const diagnosticHealthCopy = {
  unknown: "확인되지 않음", ready: "정상", unavailable: "연결할 수 없음",
  blocked: "확인 필요", incompatible: "호환되지 않음", stored: "기록 있음", not_present: "기록 없음",
} satisfies Record<DiagnosticHealthToken, string>;
export const diagnosticCapabilityCopy = {
  persistentRuns: "세션 보존", eventReplay: "이벤트 이어받기", controllerBinding: "제어 권한 연결",
  artifactRetrieval: "산출물 조회", readerWriterAccess: "읽기·쓰기 권한", dedicatedWriterSupport: "전용 쓰기 담당",
  durableWriterAuthority: "쓰기 권한 보존", firstWriteViaSubmitTurn: "첫 지시로 작업 시작",
};
export const diagnosticErrorCopy: Record<string, string> = {
  PROVIDER_UNAVAILABLE: "실행 환경에 연결할 수 없습니다", PROVIDER_INCOMPATIBLE: "실행 환경 버전이 호환되지 않습니다",
  SOCKET_CLEANUP_BLOCKED: "연결 정리를 확인해 주세요", CONTROLLER_BINDING_UNVERIFIED: "제어 권한 연결을 확인해 주세요",
};
export function diagnosticVersionCopy(value: string | number) {return value === "unknown" ? "확인되지 않음" : value;}

export const modeCopy = {
  [SessionMode.UNSPECIFIED]: "모드 확인 필요",
  [SessionMode.ASK_ON_FIRST_SEND]: "첫 메시지에서 선택",
  [SessionMode.READ_ONLY]: "읽기 전용",
  [SessionMode.CAN_EDIT]: "파일 수정 가능",
  [SessionMode.UNKNOWN]: "모드 확인 필요",
} satisfies Record<SessionMode, string>;
export const stateCopy = {
  [SessionState.UNSPECIFIED]: "상태 확인 필요",
  [SessionState.IDLE]: "준비됨",
  [SessionState.ACTIVE]: "작업 중",
  [SessionState.NEEDS_ATTENTION]: "확인 필요",
  [SessionState.CLOSED]: "닫힘",
} satisfies Record<SessionState, string>;
export const healthCopy = {
  [Health.UNSPECIFIED]: "연결 확인 필요",
  [Health.READY]: "연결됨",
  [Health.OFFLINE]: "연결 끊김",
  [Health.UNAVAILABLE]: "이 세션에 연결할 수 없습니다",
} satisfies Record<Health, string>;
export const conversationCopy = {
  [ConversationKind.UNSPECIFIED]: "메시지",
  [ConversationKind.USER]: "내 메시지",
  [ConversationKind.ASSISTANT]: "답변",
} satisfies Record<ConversationKind, string>;
export const deltaCopy = {
  [DeltaKind.UNSPECIFIED]: "업데이트 확인 필요", [DeltaKind.SUMMARY]: "목록 업데이트",
  [DeltaKind.STATE]: "상태 업데이트", [DeltaKind.CONVERSATION]: "대화 업데이트",
  [DeltaKind.ACTIVITY]: "활동 업데이트", [DeltaKind.INTERACTION]: "승인 업데이트",
  [DeltaKind.ATTEMPT]: "요청 업데이트", [DeltaKind.HEALTH]: "연결 업데이트",
  [DeltaKind.RESYNC]: "정보를 다시 확인합니다", [DeltaKind.HEARTBEAT]: "연결됨",
} satisfies Record<DeltaKind, string>;

export function isWritableAccess(access: string): boolean {
  return access === "writer_verified" || access === "write" || access === "workspace_write";
}
export function hasVerifiedAutonomousAccess(s: Pick<SessionSummary, "mode" | "effectiveAccess" | "pendingApprovals"> & Partial<Pick<SessionSummary, "health" | "freshness" | "approvalPolicy">>): boolean {
  const writable = s.effectiveAccess === "write" || (s.effectiveAccess === "workspace_write" && s.approvalPolicy === "auto_approve_scoped");
  return s.mode === SessionMode.CAN_EDIT && writable && s.pendingApprovals === 0 && s.health === Health.READY && (s.freshness === "streaming" || s.freshness === "polling");
}
export function formatObservedAccess(access: string, freshness?: string): string {
  if (freshness !== undefined && freshness !== "streaming" && freshness !== "polling") return "실효 권한: 현재 상태 미확인";
  if (access === "write") return "실효 권한: 쓰기 확인됨";
  if (access === "workspace_write") return "실효 권한: 작업 공간 쓰기";
  if (access === "writer_verified") return "실효 권한: 쓰기 권한 활성 (정책 미확인)";
  if (access === "writer_read_only") return "실효 정책: 읽기 전용 (정책 검증됨, 쓰기 담당 활성)";
  if (access === "write_policy_verified") return "실효 정책: 쓰기 허용 (정책 검증됨, 점유 비활성)";
  if (access === "write_policy_unverified") return "실효 정책: 쓰기 허용 (정책 미확인, 점유 비활성)";
  if (access === "read_only_unverified") return "실효 정책: 읽기 전용 (정책 미확인)";
  if (access === "can_edit") return "실효 권한: 쓰기 요청됨 (미확인)";
  if (access === "read_only" || access === "read") return "실효 권한: 읽기 전용";
  if (!access || access === "unknown" || access === "unverified") return "실효 권한: 미확인";
  return `실효 권한: ${access}`;
}

export function formatRelativeTime(date: Date, now = Date.now()): string {
  const time = date.getTime();
  if (!Number.isFinite(time)) return "";
  const diffSec = Math.max(0, Math.floor((now - time) / 1000));
  if (diffSec < 60) return "방금 전";
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}분 전`;
  const diffHour = Math.floor(diffMin / 60);
  if (diffHour < 24) return `${diffHour}시간 전`;
  const diffDay = Math.floor(diffHour / 24);
  if (diffDay < 30) return `${diffDay}일 전`;
  return date.toLocaleDateString("ko-KR");
}

export function formatOfflineFreshness(date: Date | undefined, now = Date.now()): string {
  if (!date || !Number.isFinite(date.getTime())) return "";
  return `연결 끊김 · ${formatRelativeTime(date, now)} 정보`;
}

export const driverCopy: Record<string, string> = {
  "codex-app": "Codex (codex-app)",
  "claude-wire": "Claude Code (claude-wire)",
  "agy-acp": "Antigravity (agy-acp)",
};
export const approvalPolicyCopy: Record<string, string> = {
  interactive: "승인 요청 (Interactive)",
  auto_approve_scoped: "범위 내 자동 승인 (Auto Approve Scoped)",
  auto_deny: "자동 거절 (Auto Deny)",
};
export function formatDriverName(driver: string): string {
  return driverCopy[driver] ?? driver;
}
export function formatApprovalPolicy(policy: string): string {
  return approvalPolicyCopy[policy] ?? (policy || "승인 요청 (Interactive)");
}

export const ko = {
  usage: "사용량", activity: "활동", turnState: "Turn 상태", turnActivity: "Turn 활동",
  turnRunning: "진행 중", turnWaiting: "입력 대기", turnInterrupting: "중단 요청 중", turnAccepted: "수락됨", turnReserved: "예약됨", turnOutcomeUnknown: "결과 미확인",
  turnCompleted: "완료", turnFailed: "실패", turnInterrupted: "중단", turnUnknown: "종료 상태 미확인",
  inputTokens: "입력", outputTokens: "출력", tokens: "토큰", partialPaths: "경로 일부만 표시합니다",
  changes: "변경 사항", changeScope: "최근 활동의 일부 경로입니다. 파일을 선택하면 현재 HEAD와 작업 파일을 비교합니다.",
  noChangePaths: "관측된 변경 경로가 없습니다. 파일 탭에서 현재 작업 폴더를 살펴볼 수 있습니다.",
  changesLoading: "변경 내용을 읽고 있습니다…", changesError: "변경 내용을 읽을 수 없습니다.", readAgain: "다시 읽기",
  activityBounds: "활동은 최근 30개 Turn 중 최대 100개 기록입니다. 누락되거나 정리된 활동이 있을 수 있습니다.",
  observation: "관측", streaming: "업데이트 수신 중", polling: "주기적 관측", freshnessUnknown: "관측 상태 확인 필요",
  activityOperational: "마지막 관측 출처: 상세 활동 스트림. 현재 연결 상태와 기록의 완전성을 보장하지 않습니다.",
  activityMinimal: "마지막 관측 출처: 기본 스트림. 명령·사용량 세부는 제공되지 않습니다. 이전에 보존된 활동은 남아 있을 수 있습니다.",
  activityUnknown: "활동 출처 미확인. 아직 이 프로세스에서 출처를 관측하지 못했으며, 활동이 없다는 뜻은 아닙니다.",
  activityEmpty: "관측된 활동 기록이 없습니다. 실제 활동이 없었다는 뜻은 아닙니다.",
  diffCounts: "변경 줄 수", diffNoTextChange: "제공된 텍스트에서 다른 줄이 없습니다. 원본 바이트의 동일성을 뜻하지 않습니다.",
  diffCoarse: "큰 변경 구간은 블록 단위로 비교했습니다. 줄 수는 최소 편집 수와 다를 수 있습니다.",
  diffIncomplete: "완전한 텍스트를 읽을 수 없어 diff와 줄 수를 표시하지 않습니다.",
  diffNoNewline: "줄 끝 개행 없음", diffAdded: "추가", diffRemoved: "삭제",
  diffMore: "다음 줄 보기", diffRows: "줄 표시", rawRevisions: "리비전 원문 미리보기",
  originalScopeUnavailable: "이전 Controller에 묶인 미확정 요청입니다. 현재 Controller로 확인하거나 재전송할 수 없습니다. 이 Mac의 외부 관리 절차에서 원래 권한과 요청 상태를 확인해 주세요. 기록은 그대로 보존합니다.",
  operatorStop: "작업 중단", operatorClose: "세션 닫기", operatorConfirm: "확인 후 요청",
  operatorStopAndClose: "작업을 중단하고 세션 닫기",
  operatorCloseConsentHint: "켜면 종료 확인창이 열립니다. 확인 후 요청을 눌러야 작업을 중단하고 세션을 닫습니다.",
  operatorClosing: "전체 세션의 종료 진행을 확인하고 있습니다.",
  operatorStalled: "종료 진행이 오래 바뀌지 않았습니다. 현재 상태와 필요한 조치를 확인해 주세요.",
  operatorExternal: "이 기기에서는 복구할 수 없습니다. 로컬 런타임에서 제공자 연결과 Controller 설정을 확인·복구해 주세요.",
  operatorContinuation: "새 쓰기 세션으로의 이어하기는 아직 지원하지 않습니다. 로컬 런타임에서 작업을 확인해 주세요.",
  inbox: "받은함", sessions: "세션", settings: "설정", needsYou: "확인해 주세요", unreadSection: "읽지 않은 업데이트", recent: "최근 세션",
  empty: "아직 세션이 없습니다", emptySearch: "검색어와 일치하는 세션이 없습니다",
  emptyFavorites: "즐겨찾기한 세션이 없습니다", emptyArchived: "보관된 세션이 없습니다",
  search: "세션 검색", all: "전체", favorites: "즐겨찾기", archived: "보관됨",
  conversation: "대화", loading: "불러오는 중…", retry: "다시 확인", readError: "정보를 불러오지 못했습니다. 연결을 확인하고 다시 시도해 주세요.",
  older: "이전 메시지", latest: "최신 메시지로", newMessages: "새 메시지", original: "원문 보기", back: "세션 목록",
  noConversation: "아직 대화가 없습니다", approval: "승인 대기", protected: "보호된 입력이 필요합니다",
  manual: "이전 요청의 결과는 확인되지 않았습니다. 대화에서 직접 확인한 뒤 수동 확인을 기록할 수 있습니다. 이전 요청을 다시 보내는 동작이 아닙니다.", recordManual: "수동 확인 기록", offline: "연결이 끊겼습니다. 마지막으로 확인한 정보를 표시합니다.",
  historyDegraded: "대화 기록을 갱신하지 못했습니다. 최신 세션 상태와 승인 요청은 계속 표시됩니다.",
  capacityDegraded: "동시에 보는 세션이 많아 갱신이 늦어질 수 있습니다.", settling: "세션 정리를 확인하고 있습니다.",
  commandCompleted: "명령 완료", commandStarted: "명령 시작", exitStatus: "종료 상태",
  workspaceChanged: "파일 변경", runtimeError: "런타임 오류",
  viewDiff: "변경 내용 보기", hideDiff: "변경 내용 닫기",
  tabFiles: "파일", tabStream: "실행 스트림",
  recentFilesScope: "최근 활동(최대 100건) 관측 경로",
  noChangedFiles: "최근 활동(최대 100건)에서 관측된 파일 변경이 없습니다 (이전 활동이나 전체 작업 공간 비교는 포함되지 않습니다).",
  missionSubtitle: "실시간 승인 큐 및 멀티 에이전트 실행 현황",
  kpiAutonomous: "활성 에이전트", kpiAttention: "대기 중 승인", kpiSubActors: "하위 에이전트", kpiTotal: "표시된 세션",
  navCockpit: "받은함", navSessionTree: "세션 트리", navRoles: "Role", navWorkspaces: "파일 · Diff",
  approvalQueueTitle: "실시간 승인 큐",
  approvalQueueEmpty: "현재 대기 중인 승인 요청이 없습니다.",
  approvalQueueClearBadge: "모두 처리됨",
  approvalQueueSynced: "대기 중인 승인 카드가 처리됐거나 세션에서 확인해야 합니다.",
  approvalQueueOverflowPrefix: "이 외에 승인 대기 세션",
  approvalQueueOverflowSuffix: "개가 더 있습니다. 세션 트리에서 확인해 주세요.",
  sessionsPendingUnit: "개 세션 대기",
  openSession: "세션 열기",
  driverHealthTitle: "Dolgorae v2 프로바이더 상태",
  dolgoraeDisabled: "Dolgorae가 비활성화되어 있습니다.",
  dolgoraeStatusFailed: "Dolgorae 상태를 확인할 수 없습니다.",
  driverHealthUnavailable: "프로바이더 상태를 불러오지 못했습니다.",
  driverReady: "사용 가능",
  driverUnavailable: "사용 불가",
  activeActorsShort: "활성",
  sessionsTreeTitle: "세션 트리",
  sessionsTreeSubtitle: "작업 폴더별 상위·하위 멀티 에이전트 계층과 승인 현황을 확인합니다.",
  treeSearchPlaceholder: "세션 이름, Role, 드라이버로 검색…",
  statusFilterLabel: "세션 상태 필터",
  driverFilterLabel: "프로바이더 필터",
  allDrivers: "모든 프로바이더",
  emptyDriverFilter: "선택한 프로바이더의 세션이 없습니다",
  contextRefs: "연관 참조",
  contextRefsPerLine: "연관 참조 (줄당 하나)",
  contextAnchorTask: "Task ID (선택)",
  contextAnchorEpic: "Epic ID (선택)",
  contextFilterWorkspace: "작업 폴더 필터",
  contextFilterAllWorkspaces: "모든 작업 폴더",
  contextFilterRef: "연관 참조 필터",
  contextFilterApply: "필터 적용",
  contextFilterReset: "필터 초기화",
  contextFilterInvalid: "연관 참조 형식을 확인해 주세요.",
  contextFilterEmpty: "이 필터에 해당하는 세션이 없습니다.",
  protocolIncompatible: "연결된 Dolgorae 버전은 연관 참조 기능을 지원하지 않습니다.",
  consumerOpenAPICommit: "소비자 계약 커밋",
  treeExpand: "하위 세션 펼치기",
  treeCollapse: "하위 세션 접기",
  treeCollapsedHint: "접힘",
  subActorsLabel: "하위",
  rolesTitle: "Role 탐색기 & 편집기",
  rolesSubtitle: "워크스페이스 및 사용자 Role 정의를 살펴보고 바로 세션을 시작하거나 새 Role을 작성합니다.",
  rolesListLabel: "Role 목록",
  workspaceRolesGroup: "워크스페이스 Role (.dolgorae/roles/)",
  userRolesGroup: "사용자 Role (~/.dolgorae/roles/)",
  noWorkspaceRoles: "등록된 워크스페이스 Role이 없습니다.",
  noUserRoles: "등록된 사용자 Role이 없습니다.",
  workspaceRoleBadge: "워크스페이스 Role",
  userRoleBadge: "사용자 Role",
  newWorkspaceRole: "새 Role 만들기",
  roleEditorTitle: "워크스페이스 Role 작성",
  roleEditorPathHint: "선택한 작업 폴더의 .dolgorae/roles/<이름>.md 파일로 안전하게 저장됩니다.",
  roleNameLabel: "Role 이름 (소문자 영숫자, -, _)",
  roleDriverDefault: "세션 기본 프로바이더 사용",
  roleModelLabel: "기본 모델 (선택)",
  roleEffortLabel: "추론 수준 (선택)",
  roleAccessLabel: "파일 접근 권한",
  roleInstructionsLabel: "Role 지침 (Markdown)",
  saveWorkspaceRole: "Role 저장",
  cancelAction: "취소",
  editRole: "이 Role 편집",
  cloneToWorkspaceRole: "워크스페이스 Role로 복제",
  startSessionWithRole: "이 Role로 새 세션 시작",
  roleSavedNotice: "워크스페이스 Role을 저장했습니다.",
  roleAlreadyExists: "같은 이름의 워크스페이스 Role이 이미 존재합니다. 기존 Role을 선택해 편집하거나 다른 이름을 입력해 주세요.",
  roleOutputSchemaProtected: "이 Role에는 output_schema 계약이 포함되어 있어 웹 편집기에서 수정할 수 없습니다. 파일에서 직접 편집해 주세요.",
  rolePolicyDowngradedNotice: "원격 브라우저에서는 auto_approve_scoped 정책을 저장할 수 없어 승인 요청(interactive)으로 조정했습니다.",
  roleShadowedBadge: "워크스페이스 우선",
  roleInvalidName: "Role 이름은 영문 소문자·숫자로 시작하며 소문자, 숫자, '-', '_'만 64자 이내로 사용할 수 있습니다.",
  roleEmptyInstructions: "Role 지침(Markdown)을 입력해 주세요.",
  roleTooLarge: "Role 지침은 64 KiB 이내로 작성해 주세요.",
  selectRoleHint: "왼쪽 목록에서 Role을 선택하거나 새 워크스페이스 Role을 만들어 주세요.",
  workspacesCockpitTitle: "워크스페이스 파일 & Diff",
  workspacesCockpitSubtitle: "작업 폴더별 Git 변경 사항과 파일 내용을 탐색합니다.",
  tabWorkspaceDiff: "변경 사항 (Diff)",
  tabWorkspaceFiles: "파일 탐색",
  writerActiveBadge: "에이전트 쓰기 활성",
  unreadBadge: "새 업데이트",
  fullPermission: "자율 실행 (Full Permission)", requestedAutonomy: "자율 실행 프리셋 (요청됨)", observedAccess: "실효 권한",
  chronoStream: "시간순 실행 파이프라인", chronoStep: "STEP", chronoEmpty: "최근 활동(최대 100건)에서 기록된 명령 실행 단계가 없습니다",
  turnActivityTitle: "턴 실행 단계", unmatchedActivityTitle: "최근 세션 활동 (대화 턴 미연결)",
  inspectorTitle: "런타임 컨텍스트 & 권한", creationModeLabel: "생성 시 선택 모드",
  effectiveAccessLabel: "관측된 실효 권한", stateRevisionLabel: "상태 리비전",
  policyTitle: "자율 위임 정책 (Autonomous)",
  policyDesc: "자율 실행(Full Permission)이 요청된 세션입니다. 호스트 위임 정책과 쓰기 권한 점유가 검증된 상태에서만 파일 수정과 명령 실행이 자율 수행됩니다.",
  policyPendingDesc: "현재 세션의 쓰기 권한이 아직 확인되지 않았거나 승인 대기 중입니다.",
  pendingApprovalJump: "승인 대기 중",
  themeLabel: "테마", themeSystem: "시스템 설정", themeLight: "라이트", themeDark: "다크",
  newSession: "새 세션", newSessionDesc: "작업 폴더, 프로바이더, Role 및 권한 모드를 선택해 세션을 시작합니다.",
  workspaceLabel: "작업 폴더",
  driverLabel: "프로바이더 (드라이버)",
  roleLabel: "Role (선택)",
  roleInspectorLabel: "역할 (Role)",
  roleNone: "Role 없이 시작",
  approvalPolicyLabel: "승인 정책",
  allowDelegationLabel: "하위 에이전트 위임 허용",
  delegationInspectorLabel: "하위 위임",
  delegationHint: "이 세션이 작업 범위 안에서 전문 하위 에이전트를 위임할 수 있습니다.",
  specialistTreeTitle: "하위 에이전트 (Specialist Tree)",
  mailboxTitle: "메일함 (Mailbox)",
  internalActorLabel: "내부 에이전트",
  parentSessionLabel: "상위 세션으로",
  resumeSession: "세션 재개",
  resumedNotice: "세션을 재개했습니다.",
  sessionNameLabel: "세션 이름", modeSelectLabel: "생성 시 요청할 권한 모드",
  modeCanEditDesc: "권장 — 호스트 위임 정책이 확인되면 일반 명령 실행과 파일 수정을 자율 수행하고 시간순 스트림에 기록합니다.",
  modeReadOnlyDesc: "파일을 수정하지 않고 코드 탐색과 분석만 요청합니다.",
  initialPromptLabel: "첫 지시사항", initialPromptPlaceholder: "첫 지시사항을 입력하세요.", startSession: "세션 시작",
  creationInvalidName: "세션 이름은 제어 문자 없이 120자 이내로 입력해 주세요.",
  creationBlankPrompt: "첫 지시사항을 입력하거나 비워 둬 주세요.",
  creationLongPrompt: "첫 지시사항을 256 KiB 이내로 줄여 주세요.",
  composerLabel: "지시사항 초안",
  composerPlaceholder: "지시사항을 입력하세요 (Enter로 전송, Shift+Enter 줄바꿈)…",
  composerPlaceholderButtonOnly: "지시사항을 입력하고 전송 버튼을 눌러 주세요…",
  saveDraftAction: "초안 저장", draftSaving: "초안 저장 중…", draftUnsaved: "저장되지 않은 변경사항 있음",
  draftSaved: "초안 저장됨", draftSaveError: "초안을 저장하지 못했습니다. 다시 시도해 주세요.",
  draftConflict: "저장된 초안과 이 화면의 편집 내용이 다릅니다.",
  loadServerDraft: "내 편집을 버리고 저장된 초안 불러오기", keepLocalDraft: "내 내용 유지",
  favoriteToggle: "즐겨찾기", archiveToggle: "보관",
  metaUpdateError: "세션 표시 설정을 변경하지 못했습니다. 다시 시도해 주세요.",
  settingsDesc: "런타임 연결, 권한 표시 기준 및 입력 옵션을 관리합니다.",
  enterToSendLabel: "Enter 키로 전송 (한글 IME 조합 중 자동 보호)",
  enterToSendScopeNote: "이 입력 설정은 현재 열려 있는 화면에서 즉시 적용됩니다.",
  reconcileOperation: "호스트에서 원래 작업의 상태 조정이 필요합니다.", reconcileRun: "호스트에서 세션의 상태 조정이 필요합니다.",
  recoverRun: "호스트에서 세션 복구가 필요합니다.", restoreState: "호스트에서 저장 상태 복원이 필요합니다.", resumeMaintenance: "호스트에서 중단된 유지보수를 계속해야 합니다.",
  writerHolder: "요청 당시 쓰기 점유자", initialInputUnavailable: "세션 생성은 확인됐지만 보존된 첫 지시사항을 불러올 수 없습니다. 필요한 내용을 새 초안에 직접 입력해 주세요.",
  sendAction: "전송", sending: "요청을 보내는 중…", requestAccepted: "요청이 수락됐습니다. 실행 결과는 대화에서 확인해 주세요.",
  requestRejected: "요청이 거부됐습니다. 초안은 유지됩니다.", outcomeUnknown: "요청 결과를 아직 확인하지 못했습니다. 기존 요청의 결과를 확인해 주세요.",
  recoveryNeeded: "런타임 복구가 필요합니다. 호스트에서 복구한 뒤 기존 요청의 결과를 확인해 주세요.",
  requestDismissed: "요청 확인 기록을 정리했습니다. 실제 처리 결과는 바뀌지 않습니다.", checkOutcome: "결과 확인", retryOriginal: "동일 요청 다시 확인", dismissRefused: "거부된 요청 정리",
  discardCreation: "초안으로 가져오기", retainedPrompt: "보존된 첫 지시사항", noWorkspace: "등록된 작업 폴더가 없습니다",
  reconcileCreation: "미확인 생성 요청 복구",
  reconcileCreationDetail: "이미 생성된 세션은 복구하고, 수락되지 않은 요청은 영구 종료합니다.",
  creationClosedWithoutAcceptance: "원래 요청은 수락 없이 종료됐습니다. 초안으로 가져와 새 세션을 만들 수 있습니다.",
  setupRequired: "이 생성 모드의 호스트 설정이 필요합니다. 호스트 설정을 확인한 뒤 다시 시도해 주세요.",
  writeConflict: "초안이나 세션 상태가 변경됐습니다. 최신 상태를 확인해 주세요.", writeInvalid: "요청을 처리하지 못했습니다. 입력과 최신 상태를 확인해 주세요.",
  providerBlocked: "런타임 설정을 확인해야 합니다. 호스트에서 확인한 뒤 결과를 다시 확인해 주세요.",
  writeUnknown: "응답을 확인하지 못했습니다. 새 요청을 보내기 전에 동일 요청의 결과를 확인해 주세요.",
  writerBusy: "요청 당시 다른 세션이 쓰기 권한을 사용 중이어서 거부됐습니다.", retainedAttachments: "초안에 보존된 첨부", draftLoadingError: "초안을 불러오지 못했습니다. 전송 전에 다시 확인해 주세요.",
  connecting: "다시 연결하는 중…", connected: "연결됨", authLoading: "로그인을 확인하는 중…", logout: "로그아웃",
  authError: "로그인을 확인할 수 없습니다", login: "Gul에 로그인", password: "비밀번호", signingIn: "로그인하는 중…",
  badPassword: "비밀번호를 확인해 주세요", rateLimit: "로그인 시도가 많습니다. 1분 후 다시 시도해 주세요.",
  stepUpPrompt: "응답을 보내려면 Gul 비밀번호를 다시 입력해 주세요.",
  stepUpConfirm: "비밀번호 확인", stepUpPending: "비밀번호 확인 중…",
  stepUpRetry: "비밀번호를 확인했습니다. 보호 입력이 필요하면 다시 입력한 뒤 응답을 보내 주세요.",
  stepUpError: "비밀번호를 확인하지 못했습니다. 다시 시도해 주세요.",
} as const;

// File components are also retained by the earlier English operator shell.
const fileKo: Record<string, string> = {
  "Revision preview unavailable.": "이 리비전의 미리보기를 읽을 수 없습니다.",
  "Removed": ko.diffRemoved, "No newline at end": ko.diffNoNewline, "Line ending": "줄 끝 형식",
  "Changed line counts": ko.diffCounts,
  "Large changed blocks use coarse comparison; counts may exceed a minimal edit.": ko.diffCoarse,
  "No different lines in the supplied text. This does not establish identical original bytes.": ko.diffNoTextChange,
  " lines shown": ko.diffRows, "Show more lines": ko.diffMore, "Original revision previews": ko.rawRevisions,
  "Complete text is unavailable; diff and line counts are omitted.": ko.diffIncomplete,
  "Clean": "변경 없음", "Modified": "수정", "Added": "추가", "Untracked": "미추적", "Deleted": "삭제", "Renamed": "이름 변경", "Conflicted": "충돌", "Mixed changes": "혼합 변경",
  "Status unavailable": "상태 미확인", "Contained changes": "포함된 변경", "File status": "파일 상태",
  "This workspace is not a Git repository.": "이 작업 폴더는 Git 저장소가 아닙니다.", "This repository has no HEAD commit yet.": "아직 HEAD 커밋이 없습니다.",
  "Git review is unavailable.": "Git 비교를 사용할 수 없습니다.", "Git review exceeded the file limit.": "Git 비교 파일 한도를 초과했습니다.",
  "Git status is unavailable.": "Git 상태를 읽을 수 없습니다.", "Current file browsing remains available.": "현재 파일은 계속 탐색할 수 있습니다.",
  "Staged": "스테이징됨", "Unstaged": "스테이징되지 않음", "revision": "리비전", "File missing in this revision.": "이 리비전에 파일이 없습니다.",
  "File comparison": "파일 비교", "Working files may change while a writer is active.": "작업 중에는 작업 파일의 내용이 바뀔 수 있습니다.", "Renamed from": "이전 경로",
  "HEAD revision": "HEAD 리비전", "Working revision": "작업 파일 리비전", "HEAD": "HEAD", "Working": "작업 파일", "Revision": "리비전",
  "Unified diff": "통합 비교", "Side by side diff": "나란히 비교", "Git comparison is unavailable.": "Git 비교를 사용할 수 없습니다.", "Current file preview remains available.": "현재 파일 미리보기는 계속 사용할 수 있습니다.",
  "Preview truncated at the file read limit.": "파일 읽기 한도에서 미리보기가 잘렸습니다.", "File preview": "파일 미리보기", "Workspace image preview": "작업 폴더 이미지 미리보기",
  "Image preview unavailable.": "이미지를 미리 볼 수 없습니다.", "Preview unavailable for this file type or encoding.": "이 파일 형식이나 인코딩은 미리 볼 수 없습니다.",
  "Directory is unavailable. Refresh to try again.": "폴더를 읽을 수 없습니다. 새로고침해 주세요.", "File preview is unavailable. Refresh to try again.": "파일 미리보기를 읽을 수 없습니다. 새로고침해 주세요.",
  "Git status is unavailable. File browsing remains available.": "Git 상태를 읽을 수 없습니다. 파일은 계속 탐색할 수 있습니다.", "More files are unavailable. Try again.": "추가 파일을 읽을 수 없습니다. 다시 시도해 주세요.",
  "Git review is unavailable. The current preview remains available.": "Git 비교를 사용할 수 없습니다. 현재 미리보기는 유지됩니다.", "File refresh is unavailable. Try again.": "파일을 새로 읽을 수 없습니다. 다시 시도해 주세요.",
  "Workspace files": "작업 폴더 파일", "Files": "파일", "Refresh files": "파일 새로고침", "A writer is active. Previews may show intermediate file state.": "작업 중입니다. 미리보기에 변경 중인 파일이 표시될 수 있습니다.",
  "Back to explorer": "파일 목록으로", "Loading preview…": "미리보기를 읽고 있습니다…", "Compare HEAD and Working": "HEAD와 작업 파일 비교", "File path": "파일 경로", "Parent directory": "상위 폴더", "Workspace root": "작업 폴더 루트",
  "Loading files…": "파일을 읽고 있습니다…", "provider managed, unavailable": "제공자 관리 항목, 접근 불가", "Provider managed": "제공자 관리 항목", "Load more files": "파일 더 보기",
};
export function fileCopy(locale?: "ko"): (text: string) => string {
  return locale === "ko" ? text => fileKo[text] ?? text : text => text;
}

export const toolRegistryCopy = {
  heading: "도구 등록 및 상태",
  desktopGuide: "도구 등록은 Mac의 Gul 앱에서 할 수 있습니다.",
  loading: "도구 상태를 불러오는 중입니다.",
  loadFailed: "도구 상태를 불러오지 못했습니다.",
  retry: "도구 상태 다시 확인",
  saved: "도구 등록을 저장했습니다.",
  saveFailed: "도구 등록을 저장하지 못했습니다. 입력값을 확인해 주세요.",
  conflict: "도구 설정이 변경되었습니다. 입력은 유지됩니다. 저장된 설정을 확인하고 다시 저장해 주세요.",
  reviewLatest: "최신 도구 설정 확인",
  latest: "현재 저장된 등록",
  edit: "편집",
  save: "도구 등록 저장",
  close: "편집 닫기",
  enabled: "사용",
  remote: "원격에 상태 표시",
  scope: "Workspace 범위",
  global: "전역",
  globalHint: "선택하지 않으면 전체 Workspace에 적용됩니다.",
  locator: "경로 유형",
  path: "절대 경로",
  profile: "Haeryong 프로필",
  pin: "호환성 기준",
  identity: "고정 값",
  min: "최솟값 (포함)",
  max: "최댓값 (미포함, 비워 두면 제한 없음)",
  installation: "설치 ID",
  target: "CLI 대상 모드",
  handshake: "Handshake 인자 (한 줄에 하나)",
  environment: "환경 변수 (한 줄에 이름 또는 이름=값)",
  deadline: "실행 시간 제한 (밀리초)",
  consumerPin: "소비자 OpenAPI 계약 SHA-256",
  savedDigest: "저장된 다이제스트",
  observedDigest: "관측된 다이제스트",
  adoptDigest: "관측된 다이제스트 채택",
  confirmDigest: "다이제스트 채택 확인",
  cancelDigest: "채택 취소",
  digestConflict: "도구 설정이 변경되었습니다. 최신 다이제스트를 확인해 주세요.",
  builtIn: "기본 인스턴스",
  health: {
    unregistered: "미등록",
    registered: "등록됨 · 호환성 확인 전",
    compatible: "호환",
    incompatible: "호환되지 않음",
    target_incompatible: "이 Workspace와 호환되지 않음",
    busy: "처리 중",
    absent: "설치 경로 없음",
    stopped: "중지됨",
    unavailable: "사용할 수 없음",
  } as Record<string, string>,
  locatorKinds: {root: "디렉터리", socket: "소켓", binary: "실행 파일"} as Record<string, string>,
  pins: {
    digest: "계약 다이제스트", "version-range": "버전 범위",
    "schema-range": "스키마 메이저 범위", "protocol-range": "프로토콜 범위",
    "exact-version": "정확한 버전",
  } as Record<string, string>,
};

export const cockpitCopy = {
  navigation: "콕핏 메뉴",
  areas: {
    workflows: {label: "워크플로", toolId: "podway"},
    checks: {label: "점검", toolId: "gaori"},
    reviews: {label: "리뷰", toolId: "mulgae"},
    resources: {label: "리소스", toolId: "haepari"},
    library: {label: "라이브러리", toolId: "haeryong"},
    "handoffs-memos": {label: "핸드오프·메모", toolId: "sorage"},
    "docs-sync": {label: "문서 동기화", toolId: "sanho"},
    usage: {label: "사용량", toolId: "gaebokchi"},
  },
  state: {
    unavailable: "도구를 사용할 수 없습니다",
    incompatible: "도구가 호환되지 않습니다",
    busy: "도구가 처리 중입니다",
    empty: "표시할 항목이 없습니다",
  },
  unbuilt: "도구는 연결되었지만 이 영역 화면은 아직 제공되지 않습니다",
};

export const libraryCopy = {
  title: "라이브러리",
  unregistered: "Haeryong이 등록되지 않았습니다.",
  loading: "라이브러리를 불러오는 중입니다.",
  unavailable: "라이브러리를 사용할 수 없습니다.",
  incompatible: "라이브러리가 호환되지 않습니다.",
  busy: "라이브러리가 처리 중입니다.",
  retry: "라이브러리 다시 읽기",
  desktopUnavailable: "Gul 앱에서 뷰어를 열 수 없습니다.",
  viewerEntry: "뷰어에서 열기",
  remoteFirst: "이 버전은 Tailnet에서 먼저 열어야 합니다. Tailnet에서 한 번 연 뒤 Gul 앱에서 다시 열어 주세요.",
  remoteUnmapped: "이 버전은 원격 렌더러가 연결되어 있지 않아 Tailnet에서 바로 읽을 수 없습니다. 파일을 내려받아 열어 주세요.",
  rendererOtherHost: "이 버전의 렌더러는 현재 Tailnet 주소에서 사용할 수 없습니다. 파일을 내려받아 열어 주세요.",
  rendererConflict: "렌더러 포트 예약이 충돌했습니다. 운영자에게 버전 매핑 확인을 요청해 주세요.",
  download: "파일 다운로드",
  downloadFailed: "파일을 다운로드할 수 없습니다.",
  downloadLimit: "16 MiB를 넘는 파일은 스트리밍 저장을 지원하는 브라우저에서 다운로드해 주세요.",
};

export const libraryConsoleCopy = {
  search:"라이브러리 검색", searchTerm:"검색어", versions:"버전", latestVersions:"최신 버전", allVersions:"모든 버전",
  searchFailed:"검색 결과를 불러오지 못했습니다.", matches:"검색 결과", untitled:"제목 없음", more:"더 보기",
  indexState: {ready:"검색 가능", complete:"색인 완료", partial:"일부 색인", incomplete:"색인 중", unavailable:"검색 색인 없음", unknown:"색인 상태 확인 중"} as Record<string,string>,
  notes:"메모", newNote:"새 메모", editNote:"메모 수정", saveNote:"메모 저장", noteHistory:"메모 기록",
  noteProtected:"보호된 메모입니다.", notesFailed:"메모를 불러오거나 저장할 수 없습니다.", cancel:"취소",
  jobs:"작업", refreshJobs:"작업 새로 고침", cancelJob:"작업 취소", awaitingCancel:"취소 결과 확인 중", cancelFailed:"작업을 취소하지 못했습니다.", jobsFailed:"작업 상태를 불러오지 못했습니다.",
  jobState: {queued:"대기 중", running:"실행 중", paused:"일시 정지", interrupted:"중단됨", reconciling:"확인 중", cancelling:"취소 중", completed:"완료", failed:"실패", cancelled:"취소됨"} as Record<string,string>,
  purgeProtected: "문서가 휴지통에서 제거되었습니다. 보호 기간이 끝나면 남은 파일 데이터를 정리합니다.",
  writeUncertain:"처리 결과를 아직 확인할 수 없습니다. 현재 상태를 확인해 주세요.",
  savePosition:"읽는 위치 저장", saved:"읽는 위치를 저장했습니다.", conflict:"읽는 위치가 바뀌었습니다. 현재 위치로 저장하려면 다시 눌러 주세요.",
  uncertain:"읽는 위치의 저장 결과를 확인할 수 없습니다.", resume:"저장한 위치에서 계속 읽기", openViewer:"Gul 뷰어에서 열기",
  scope:"이 콘솔에서는 라이브러리 읽기와 검토, 메모, 위치 저장 및 작업 취소를 사용할 수 있습니다.",
};

export const workflowsCopy = {
  workspace: "워크스페이스", chooseWorkspace: "워크스페이스 선택", worktrees: "워크트리",
  primary: "기본 워크트리", detached: "분리된 HEAD", unnamed: "이름 없는 워크트리",
  previousPage: "이전 워크트리", nextPage: "다음 워크트리", retry: "다시 읽기",
  loading: "불러오는 중", reattach: "워크스페이스 재연결 필요", unavailable: "Podway 데이터를 읽을 수 없음",
  changed: "관측 리비전이 바뀌었습니다. 새 관측을 확인해 주세요.",
  unregistered: "Podway 미등록", absent: "Podway 미설치", incompatible: "Podway 바이너리 비호환",
  graph: "실행 그래프", trace: "시도·결정 이력", goals: "목표·리비전 이력", blockers: "블로커", groups: "그룹 실행",
  archive: "보관 세션", current: "현재 세션", showRecord: "항목 상세", priorWork: "이전 작업 근거",
  none: "표시할 기록이 없습니다", unobserved: "미관측", untitled: "제목 없는 세션",
  archiveTruncated: "최근 256개만 표시됩니다", archiveCap: "보관 목록 상한(256개)에 도달했습니다",
  archiveNext: "다음 보관 세션", archiveRestart: "처음부터",
  state: {
    current: "관측됨", empty: "세션 없음", unknown: "관측 대기", stale: "이전 관측",
    target_missing: "워크트리 없음", target_incompatible: "워크트리 비호환", resync: "재동기화 중",
  } as Record<string, string>,
  errors: {
    WORKSPACE_STATE_UNREADABLE: "워크트리 상태를 읽을 수 없음",
    WORKSPACE_SCHEMA_UNSUPPORTED: "워크트리 비호환",
    WORKSPACE_CONTRACT_MISMATCH: "다른 Podway 릴리스에서 기록된 워크트리",
    LEGACY_RUNTIME_STATE_UNSUPPORTED: "레거시",
    WORKSPACE_BUSY: "사용 중", WORKSPACE_MAINTENANCE: "유지보수 중",
  } as Record<string, string>,
  labels: {
    session_id: "세션", lifecycle: "상태", validity: "유효성", session_revision: "세션 리비전",
    workspace_sequence: "워크스페이스 순번", trace_length: "시도 이력 길이", retained_group_count: "보존 그룹 수",
    decision_entry: "결정 순번", next_decision_entry: "다음 결정 순번", remaining_activations: "남은 활성화",
    remaining_attempts: "남은 시도", scope: "스코프", node: "노드", attempt: "시도", attempt_count: "시도 횟수",
    goal_revision: "목표 리비전", selected_group: "선택된 그룹 실행", execution: "실행", definition_digest: "정의 다이제스트",
    outcome: "결과", terminal_attempt: "종료 시도", id: "ID", statement: "내용", revision: "리비전", status: "상태",
    option: "선택지", reason: "사유", trace_sequence: "이력 순번", blocker_count: "블로커 수",
    opened_at: "시작 시각", closed_at: "종료 시각", predecessor: "선행 기록", cause: "종료 사유",
    text: "피드백", blocker_id: "블로커", attempt_id: "시도", state: "상태", created_at: "기록 시각",
    resolved_at: "해결 시각", item: "항목", item_type: "유형", item_revision: "항목 리비전", recorded: "기록됨",
    activation_sequence: "활성화 순번", design_attempt: "설계 시도", closure_cause: "종료 사유",
    decision_entries_total: "전체 결정 수", entry_ordinal: "결정 순번", choice: "선택", rationale: "근거",
    value_digest: "값 다이제스트", archive_slot: "보관 순번", archived_at_ms: "보관 시각(ms)",
    archived_workspace_revision: "보관 워크스페이스 리비전", kind: "종류", summary: "요약",
    recorded_at: "기록 시각", successor_session_id: "후속 세션", count: "전체 세션 수", total: "전체 기록 수",
    truncated: "일부만 표시됨", use: "실행 유형", type: "유형", entry: "진입", terminal: "종료",
    manual_rework_target: "수동 재작업 대상", manual_rework_before_first_activation: "첫 활성화 전 수동 재작업",
    anchor: "그룹 진입", success_return: "그룹 성공 시 복귀", location: "기록 위치",
  },
};

export const checksCopy = {
  runs: "실행 목록", stats: "통계", list: "실행 조회", liveList: "관측 목록", nextRuns: "다음 실행 페이지",
  scope: "실행 범위", all: "전체", standalone: "독립 실행", scoped: "범위 지정 실행", runId: "Run ID",
  observedAt: "Gul 관측 시각", liveness: "실행 관측(참고용)", unnamedRun: "ID 없는 실행",
  noRuns: "표시할 실행이 없습니다", noWorkspaces: "선택할 워크스페이스가 없습니다",
  skippedRuns: "건너뛴 실행 수", firstRuns: "첫 페이지 다시 읽기",
  detail: "실행 상세", closeDetail: "상세 닫기", excerpt: "발췌 보기", refreshDetail: "상세 다시 읽기",
  evidenceChanged: "선택한 실행 시도나 발췌 근거가 바뀌었습니다. 상세를 다시 읽어 주세요.",
  duration: "실행 시간(ms)", durationUnknown: "기록 없음",
  redaction: "Gaori 문서에 마스킹이 설정되어 있지 않습니다.",
  unverified: "발췌 본문을 검증할 수 없습니다.",
  workspaceStats: "워크스페이스 통계", attachedStats: "저장소 대상 조회는 연결된 체크아웃 기준",
  command: "명령 ID", readStats: "통계 조회", estimate: "예상 시간 조회", elapsed: "경과 시간(ms)",
  availability: "조회 상태", samples: "종료 실행 수", failureRuns: "실패가 발생한 실행 수",
  successSamples: "성공 표본 수", medianRemaining: "중앙값 기준 남은 시간(ms)",
  targetReached: "목표 시간 도달",
  state: {
    loading: "불러오는 중", current: "관측됨", empty: "설정된 명령이 없습니다", unknown: "관측 대기",
    config_not_found: "설정된 명령이 없습니다", stale: "이전 관측", target_missing: "워크트리 없음",
    target_incompatible: "워크트리 비호환", resync: "재동기화 중", reattach: "워크스페이스 재연결 필요",
    unavailable: "Gaori 데이터를 읽을 수 없습니다", incompatible: "Gaori 바이너리 비호환",
    missing: "Gaori를 찾을 수 없습니다", disabled: "Gaori가 비활성화되어 있습니다", busy: "Gaori 사용 중",
    publish_in_progress: "Gaori가 실행 결과를 저장 중입니다", retry: "잠시 후 다시 시도해 주세요",
    config_invalid: "Mac에서 Gaori 설정을 확인해 주세요",
    cursor_invalid: "실행 목록이 바뀌었습니다. 첫 페이지를 다시 읽어 주세요.",
    run_not_found: "실행을 찾을 수 없습니다", failure_not_found: "실패 기록을 찾을 수 없습니다",
    invalid_request: "조회 조건을 확인해 주세요",
  } as Record<string, string>,
};

export const docsSyncCopy = {
  reads: {status: "상태 조회", log: "로그 조회", preview: "미리보기", "sync --inspect": "동기화 점검"},
  refresh: "현재 결과 새로고침", refreshWorktrees: "워크트리 새로고침",
  worktreesFailed: "워크트리 목록을 읽지 못했습니다.", noWorktrees: "선택할 워크트리가 없습니다.",
  workspacesFailed: "워크스페이스 목록을 읽지 못했습니다.", noWorkspaces: "선택할 워크스페이스가 없습니다.",
  empty: "Sanho가 관리하는 워크트리가 아니거나 Git 루트의 하위 디렉터리입니다.",
  noneReported: "보고된 항목 없음", noBase: "기준 커밋 없음", observedAt: "Gul 관측 시각 (UTC)",
  base: "기준 커밋", canonicalHead: "표준 문서 HEAD", age: "마지막 가져오기 후 경과(초)",
  behind: "뒤처진 커밋", ahead: "앞선 커밋", publication: "게시 대기", syncPreview: "동기화 미리보기",
  workingCopy: "작업본 문서", clean: "변경 없음", changed: "변경 있음", pending: "대기 중", noPending: "대기 없음",
  noConflicts: "충돌 없음", hasConflicts: "충돌 있음",
  siblings: "다른 워크트리", siblingBase: "다른 워크트리 기준 커밋", siblingMine: "이 워크트리와 비교",
  siblingHead: "표준 문서 HEAD와 비교", siblingUpdated: "마지막 업데이트", blocked: "차단됨", verdict: "판정",
  siblingsUnavailable: "다른 워크트리 상태를 확인할 수 없습니다.",
  siblingsNotice: "다른 워크트리 상태 참고",
  siblingsReasons: {
    registry_backup: "백업 레지스트리에서 읽었습니다.",
    registry_unreadable: "레지스트리를 읽을 수 없습니다.",
    registry_lock_timeout: "레지스트리 잠금 대기 시간이 초과되었습니다.",
  } as Record<string, string>,
  pollStates: {
    resync: "문서 상태를 다시 동기화하는 중입니다.",
    stale: "최근 폴링에 실패해 이전 상태를 표시하고 있습니다.",
    target_missing: "선택한 워크트리를 찾을 수 없습니다. 워크트리 새로고침을 눌러 주세요.",
    target_incompatible: "이 워크트리는 이전 Sanho 형식을 사용합니다.",
    unavailable: "Sanho 백그라운드 폴링을 사용할 수 없습니다.",
    incompatible: "Sanho 계약이 호환되지 않습니다.",
  } as Record<string, string>,
  conflicts: "충돌 경로", commit: "문서 커밋", applicationCommit: "애플리케이션 커밋", tip: "애플리케이션 브랜치 끝 커밋",
  logCap: (limit: number) => `로그 조회 상한 ${limit}개에 도달했습니다.`,
  inspect: {
    state: "점검 상태", head: "애플리케이션 HEAD", note: "동기화 기록", checks: "점검 항목",
    entryHead: "동기화 시작 시 애플리케이션 HEAD", entryTree: "동기화 시작 시 문서 트리", mergedTree: "병합 문서 트리",
    previousBase: "이전 기준 커밋", previousBaseTree: "이전 기준 트리", target: "대상 문서 커밋", targetTree: "대상 문서 트리",
    reason: "사유", paths: "경로", comparison: "문서 트리 비교", expectedTree: "예상 트리", actualTree: "실제 트리",
    allowedChanges: "허용된 변경", unexpectedChanges: "예상 밖의 변경", continuation: "동기화 재개 상태",
    ready: "재개 가능", notReady: "재개할 수 없음", recoveryId: "복구 ID",
  },
  errors: {
    invalid: "워크트리 참조를 확인할 수 없습니다. 워크트리 새로고침을 눌러 주세요.",
    denied: "이 워크트리의 문서 상태를 조회할 권한이 없습니다.",
    incompatible: "Sanho 또는 선택한 워크트리가 호환되지 않습니다.",
    v1Workspace: "이 워크트리는 이전 Sanho 형식을 사용합니다.",
    registryLock: "Sanho 레지스트리가 사용 중입니다. 잠시 후 다시 조회해 주세요.",
    overflow: "Sanho 응답이 크기 한도를 초과했습니다.",
    upstream: "Sanho에서 문서 상태를 읽지 못했습니다.",
    unavailable: "Sanho를 사용할 수 없습니다.", failed: "문서 상태를 불러오지 못했습니다.",
  },
};

export const usageCopy = {
  refresh: "사용량 새로고침", loading: "저장된 사용량을 읽는 중입니다.", refreshing: "사용량을 조회하는 중입니다.",
  empty: "저장된 사용량이 없습니다. 사용량 새로고침을 눌러 주세요.", noResults: "보고된 사용량 항목이 없습니다.",
  fetchedAt: "사용량 조회 시각 (UTC)", lastFetchedAt: "마지막 사용량 조회 시각 (UTC)",
  period: "집계 기간", periodUnreported: "집계 기간 미보고", resetAt: "초기화 시각",
  measurement: "사용량", measurementMissing: "측정값 미보고",
  timeout: "사용량 조회 시간이 초과되었습니다.", cancelled: "사용량 조회가 취소되었습니다.",
  busy: "다른 사용량 조회가 진행 중입니다.", cooldown: "원격 사용량은 5분에 한 번 조회할 수 있습니다.",
  errors: {
    denied: "사용량을 조회할 권한이 없습니다.", incompatible: "Gaebokchi가 호환되지 않습니다.",
    unavailable: "Gaebokchi를 사용할 수 없습니다.", queryFailed: "Gaebokchi 사용량 조회에 실패했습니다.",
    overflow: "Gaebokchi 응답이 크기 한도를 초과했습니다.", failed: "사용량을 불러오지 못했습니다.",
  },
  status: {
    ok: "측정됨", not_measured: "측정값 아님", unknown_status: "인식할 수 없는 상태", cancelled: "취소됨",
    "not_applicable/monthly": "월간 요금제에는 적용되지 않음", "not_applicable/api_key": "API 키 계정에는 적용되지 않음",
    "unavailable/no_weekly": "주간 사용량을 제공하지 않음", "unavailable/period": "집계 기간의 사용량을 확인할 수 없음",
    "unavailable/no_data": "사용량 데이터 없음", auth_required: "인증 필요", unsupported: "지원하지 않음",
    cli_not_found: "제공자 CLI를 찾을 수 없음", home_not_found: "계정 홈을 찾을 수 없음", home_error: "계정 홈 오류",
    timeout: "시간 초과", protocol_error: "프로토콜 오류", provider_error: "제공자 오류", cleanup_failed: "정리 실패",
  },
};

export const manualToolCopy = {
  loading: toolRegistryCopy.loading, disabled: "도구가 비활성화되어 있습니다.", missing: "도구를 찾을 수 없습니다.",
  busy: cockpitCopy.state.busy, incompatible: cockpitCopy.state.incompatible, unavailable: cockpitCopy.state.unavailable,
  target_incompatible: "연결된 워크트리가 호환되지 않습니다.",
};

export const observationCopy = {
  observedAt: "관측 시각", utc: "UTC", stale: "이전 관측",
  resyncing: "도구 상태가 바뀌어 다시 동기화하는 중입니다", resynced: "재동기화됨",
};

export const resourcesCopy = {
  title: "리소스", refresh: "다시 읽기", allJobs: "전체 작업", activeJobs: "진행 중 작업만", more: "더 보기", close: "닫기",
  sections: {resources: "리소스", locks: "잠금", jobs: "작업"},
  connection: {
    idle: "연결 안 됨", connecting: "연결 중", live: "실시간", outage: "연결 장애", waiting: "다시 연결 대기",
    incompatibleOpen: "호환되지 않음", incompatibleClosed: "호환되지 않음", busy: "잠시 대기",
  } as Record<string, string>,
  state: {
    loading: "불러오는 중",
    disabled: "Haepari 등록이 꺼져 있습니다. Mac의 Gul 설정에서 켜 주세요",
    unregistered: "Haepari가 등록되지 않았습니다. Mac의 Gul 설정에서 등록해 주세요",
    absent: "Haepari 상태 루트를 찾을 수 없습니다. Mac에서 Haepari가 실행 중인지 확인하세요",
    remoteHidden: "이 연결에서는 Haepari를 볼 수 없습니다. Mac에서 등록과 원격 노출을 확인하세요",
    unavailable: "Haepari에 연결할 수 없습니다. Mac의 Gul 설정에서 Haepari 상태 루트와 installation_id를 확인하세요",
    denied: "이 연결에서는 Haepari 조회가 허용되지 않습니다",
    incompatible: "호환되지 않는 Haepari입니다",
    busy: "잠시 후 다시 시도합니다",
    ready: "관측 중",
  } as Record<string, string>,
  empty: {resources: "리소스가 없습니다", jobs: "작업이 없습니다", locks: "잠금 요청이 없습니다"},
  job: {
    loading: "작업을 불러오는 중", resultGone: "결과를 더 이상 볼 수 없습니다", targetMissing: "작업을 찾을 수 없습니다",
    incompatible: "호환되지 않는 작업 응답입니다", streamQueued: "작업 스트림 대기 중", streamEnded: "스트림 종료",
    events: "이벤트", noEvents: "표시할 이벤트가 없습니다", revision: "작업 리비전", slot: "슬롯", admission: "접수 순번",
    admittedAt: "접수 시각", verdict: "판정", result: "결과 상태", cleanup: "정리 결과", reason: "사유", from: "이전 상태",
  },
  notices: {
    resyncing: "도구 상태가 바뀌어 다시 동기화하는 중입니다",
    resynced: "재동기화됨",
    cursorReset: "목록이 바뀌어 첫 페이지를 다시 읽었습니다",
    cursorUnavailable: "다음 페이지를 지금 불러올 수 없습니다",
    pagesClosed: "목록이 갱신되어 추가로 불러온 페이지를 닫았습니다",
    pageLimit: "표시 한도에 도달했습니다",
    eventGap: "이벤트 일부를 불러오지 못했습니다",
    eventsOmitted: "이전 이벤트 생략",
    eventsResynced: "작업 이벤트가 재동기화되었습니다",
    jobUnavailable: "작업을 열 수 없음",
    offList: "목록에 없는 작업",
  },
  resource: {
    availability: "가용성", reason: "사유", occupancy: "사용 중/용량", grants: "권고 할당", queued: "권고 대기", idleSince: "유휴 시작",
  },
  lock: {held: "보유", waiting: "대기", ended: "최근 종료", sequence: "순번", queuedAt: "대기 시작", queueDeadline: "대기 기한",
    grantedAt: "보유 시작", liveness: "생존 기한", maxHold: "최대 보유 기한", seconds: "초", endedAt: "종료 시각", reason: "사유",
    forced: "강제 종료", generation: "세대"},
  jobs: {running: "실행 중", queued: "대기", other: "기타 상태", position: "대기 순서", noResource: "리소스 미지정", suite: "스위트",
    state: "상태", select: "작업 상세 열기"},
  attribution: {
    project: "프로젝트", holderId: "보유자 ID", unregisteredProject: "미등록 프로젝트", unresolvedProject: "확인하지 못한 프로젝트",
    interimJoin: "잠정: Mulgae 실행 기록 기준", unattributed: "출처 미확인", refs: "참조",
  },
};
