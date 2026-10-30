import {ConversationKind, DeltaKind, Health, SessionMode, SessionState, type SessionSummary} from "../../../api/generated/ts/gul/v2/gul_pb";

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
  return access === "writer_verified" || access === "write";
}
export function hasVerifiedAutonomousAccess(s: Pick<SessionSummary, "mode" | "effectiveAccess" | "pendingApprovals">): boolean {
  return s.mode === SessionMode.CAN_EDIT && isWritableAccess(s.effectiveAccess) && s.pendingApprovals === 0;
}
export function formatObservedAccess(access: string): string {
  if (access === "write") return "실효 권한: 쓰기 확인됨";
  if (access === "writer_verified") return "실효 권한: 쓰기 권한 활성 (정책 미확인)";
  if (access === "can_edit") return "실효 권한: 쓰기 요청됨 (미확인)";
  if (access === "read_only" || access === "read") return "실효 권한: 읽기 전용";
  if (!access || access === "unknown" || access === "unverified") return "실효 권한: 미확인";
  return `실효 권한: ${access}`;
}

export const ko = {
  inbox: "받은함", sessions: "세션", settings: "설정", needsYou: "확인해 주세요", unreadSection: "읽지 않은 업데이트", recent: "최근 세션",
  empty: "아직 세션이 없습니다", emptySearch: "검색어와 일치하는 세션이 없습니다",
  emptyFavorites: "즐겨찾기한 세션이 없습니다", emptyArchived: "보관된 세션이 없습니다",
  search: "세션 검색", all: "전체", favorites: "즐겨찾기", archived: "보관됨",
  conversation: "대화", loading: "불러오는 중…", retry: "다시 확인", readError: "정보를 불러오지 못했습니다. 연결을 확인하고 다시 시도해 주세요.",
  older: "이전 메시지", latest: "최신 메시지로", newMessages: "새 메시지", original: "원문 보기", back: "세션 목록",
  noConversation: "아직 대화가 없습니다", approval: "승인 대기", protected: "보호된 입력이 필요합니다",
  manual: "이전 요청의 결과를 대화에서 확인해 주세요", offline: "연결이 끊겼습니다. 마지막으로 확인한 정보를 표시합니다.",
  historyDegraded: "대화 기록을 갱신하지 못했습니다. 최신 세션 상태와 승인 요청은 계속 표시됩니다.",
  capacityDegraded: "동시에 보는 세션이 많아 갱신이 늦어질 수 있습니다.", settling: "세션 정리를 확인하고 있습니다.",
  commandCompleted: "명령 완료", commandStarted: "명령 시작", exitStatus: "종료 상태",
  workspaceChanged: "파일 변경", runtimeError: "런타임 오류",
  viewDiff: "+ 변경 경로 상세 보기", hideDiff: "− 변경 경로 상세 닫기",
  diffPathNote: "최근 활동에서 변경이 관측된 경로입니다 (상세 내용 비교는 파일 비교 기능이 연결된 후 제공됩니다).",
  tabFiles: "변경된 파일", tabStream: "실행 스트림",
  recentFilesScope: "최근 활동(최대 100건) 관측 경로",
  noChangedFiles: "최근 활동(최대 100건)에서 관측된 파일 변경이 없습니다 (이전 활동이나 전체 작업 공간 비교는 포함되지 않습니다).",
  missionSubtitle: "실시간 세션 실행 현황 및 예외 트리아지",
  kpiAutonomous: "작업 중 (표시된 목록)", kpiAttention: "확인 필요 (표시된 목록)", kpiTotal: "표시된 세션",
  unreadBadge: "새 업데이트",
  fullPermission: "자율 실행 (Full Permission)", requestedAutonomy: "자율 실행 프리셋 (요청됨)", observedAccess: "실효 권한",
  chronoStream: "시간순 실행 파이프라인", chronoStep: "STEP", chronoEmpty: "최근 활동(최대 100건)에서 기록된 명령 실행 단계가 없습니다",
  turnActivityTitle: "턴 실행 단계", unmatchedActivityTitle: "최근 세션 활동 (대화 턴 미연결)",
  inspectorTitle: "런타임 컨텍스트 & 권한", creationModeLabel: "생성 시 선택 모드",
  effectiveAccessLabel: "관측된 실효 권한", stateRevisionLabel: "상태 리비전",
  policyTitle: "자율 위임 정책 (Autonomous)",
  policyDesc: "자율 실행(Full Permission) 프리셋이 요청된 세션입니다. 현재 파운데이션에서는 관측된 쓰기 권한 슬롯 활성 여부를 표시하며, 호스트 위임 정책의 런타임 검증은 프로바이더 통합 단계(E16)에서 연결됩니다.",
  policyPendingDesc: "현재 세션의 쓰기 권한이 아직 확인되지 않았거나 승인 대기 중입니다.",
  newSession: "새 세션", newSessionDesc: "권한 모드와 첫 지시사항을 구성합니다. 런타임 실행기 연결 후 실제 세션이 생성됩니다.",
  workspaceLabel: "작업 폴더", workspacePendingNotice: "작업 폴더 목록은 런타임 실행기가 연결된 후 불러옵니다 (현재 연결 대기 중).",
  sessionNameLabel: "세션 이름", modeSelectLabel: "생성 시 요청할 권한 모드",
  modeCanEditDesc: "권장 — 호스트 위임 정책이 확인되면 일반 명령 실행과 파일 수정을 자율 수행하고 시간순 스트림에 기록합니다.",
  modeReadOnlyDesc: "파일을 수정하지 않고 코드 탐색과 분석만 요청합니다.",
  modeAskDesc: "첫 메시지를 보낼 때 권한 모드를 결정합니다.",
  initialPromptLabel: "첫 지시사항", initialPromptPlaceholder: "첫 지시사항을 입력하세요.", advancedSettings: "고급 설정 및 위임 안내", startSession: "설정 미리보기 확인",
  newPreviewTitle: "새 세션 설정 미리보기 (런타임 연결 대기 중)",
  newRuntimeUnavailable: "런타임 실행기가 아직 연결되지 않아 세션을 즉시 시작할 수 없습니다. 입력하신 설정은 아래에 유지됩니다.",
  composerLabel: "지시사항 초안",
  composerPlaceholder: "지시사항 초안을 입력하세요 (Enter로 초안 저장, Shift+Enter 줄바꿈)…",
  composerPlaceholderButtonOnly: "지시사항 초안을 입력하세요 (초안 저장 버튼으로 저장)…",
  saveDraftAction: "초안 저장", draftSaving: "초안 저장 중…", draftUnsaved: "저장되지 않은 변경사항 있음",
  draftSaved: "초안 저장됨", draftSaveError: "초안을 저장하지 못했습니다. 다시 시도해 주세요.",
  draftConflict: "다른 화면에서 수정된 초안이 있습니다.",
  loadServerDraft: "최신 초안 불러오기", keepLocalDraft: "내 내용 유지",
  favoriteToggle: "즐겨찾기", archiveToggle: "보관",
  metaUpdateError: "세션 표시 설정을 변경하지 못했습니다. 다시 시도해 주세요.",
  settingsDesc: "런타임 연결, 권한 표시 기준 및 입력 옵션을 관리합니다.",
  enterToSendLabel: "Enter 키로 초안 즉시 저장 (한글 IME 조합 중 자동 보호)",
  enterToSendScopeNote: "이 입력 설정은 현재 열려 있는 화면에서 즉시 적용됩니다.",
  connecting: "다시 연결하는 중…", connected: "연결됨", authLoading: "로그인을 확인하는 중…", logout: "로그아웃",
  authError: "로그인을 확인할 수 없습니다", login: "Gul에 로그인", password: "비밀번호", signingIn: "로그인하는 중…",
  badPassword: "비밀번호를 확인해 주세요", rateLimit: "로그인 시도가 많습니다. 1분 후 다시 시도해 주세요.",
} as const;
