import {ConversationKind, DeltaKind, Health, SessionMode, SessionState} from "../../../api/generated/ts/gul/v2/gul_pb";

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
export const ko = {
  inbox: "받은함", sessions: "세션", settings: "설정", needsYou: "확인해 주세요", recent: "최근 세션",
  empty: "아직 세션이 없습니다", search: "세션 검색", all: "전체", favorites: "즐겨찾기", archived: "보관됨",
  conversation: "대화", loading: "불러오는 중…", retry: "다시 확인", readError: "정보를 불러오지 못했습니다. 연결을 확인하고 다시 시도해 주세요.",
  older: "이전 메시지", latest: "최신 메시지로", newMessages: "새 메시지", original: "원문 보기", back: "세션 목록",
  noConversation: "아직 대화가 없습니다", approval: "승인 대기", protected: "보호된 입력이 필요합니다",
  manual: "이전 요청의 결과를 대화에서 확인해 주세요", offline: "연결이 끊겼습니다. 마지막으로 확인한 정보를 표시합니다.",
  historyDegraded: "대화 기록을 갱신하지 못했습니다. 최신 세션 상태와 승인 요청은 계속 표시됩니다.",
  capacityDegraded: "동시에 보는 세션이 많아 갱신이 늦어질 수 있습니다.", settling: "세션 정리를 확인하고 있습니다.",
  commandCompleted: "명령 완료", commandStarted: "명령 시작", exitStatus: "종료 상태",
  connecting: "다시 연결하는 중…", connected: "연결됨", authLoading: "로그인을 확인하는 중…", logout: "로그아웃",
  authError: "로그인을 확인할 수 없습니다", login: "Gul에 로그인", password: "비밀번호", signingIn: "로그인하는 중…",
  badPassword: "비밀번호를 확인해 주세요", rateLimit: "로그인 시도가 많습니다. 1분 후 다시 시도해 주세요.",
} as const;
