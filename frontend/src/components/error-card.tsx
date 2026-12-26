import {Code, ConnectError} from "@connectrpc/connect";
import type {ReactNode} from "react";
import {DomainErrorSchema, ErrorCode, SettingsValidationErrorSchema} from "../../../api/generated/ts/gul/v2/gul_pb";

export type ObservedErrorSource = "api" | "iframe" | "client";

export type ObservedErrorMetadata = {
  operation?: string | undefined;
  status?: number | undefined;
  code?: string | undefined;
  reason?: string | undefined;
  request_id?: string | undefined;
  source?: ObservedErrorSource | undefined;
};

const SAFE_OPERATION_RE = /^[A-Za-z0-9_./ :-]{1,96}$/;
const SAFE_CODE_RE = /^[A-Za-z0-9_.-]{1,64}$/;
const SAFE_REASON_RE = /^[a-z0-9_.-]{1,64}$/;
const SAFE_REQUEST_ID_RE = /^[A-Za-z0-9-]{8,64}$/;

export function sanitizeOperation(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  const trimmed = value.trim();
  if (!SAFE_OPERATION_RE.test(trimmed) || trimmed.includes("..")) return undefined;
  return trimmed;
}

export function sanitizeStatus(value: unknown): number | undefined {
  return typeof value === "number" && Number.isInteger(value) && value >= 100 && value <= 599 ? value : undefined;
}

export function sanitizeCode(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  const trimmed = value.trim();
  return SAFE_CODE_RE.test(trimmed) ? trimmed : undefined;
}

export function sanitizeReason(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  const trimmed = value.trim();
  return SAFE_REASON_RE.test(trimmed) ? trimmed : undefined;
}

export function sanitizeRequestId(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  const trimmed = value.trim();
  return SAFE_REQUEST_ID_RE.test(trimmed) ? trimmed : undefined;
}

export function sanitizeErrorMetadata(meta?: ObservedErrorMetadata): ObservedErrorMetadata | undefined {
  if (!meta) return undefined;
  const operation = sanitizeOperation(meta.operation);
  const status = sanitizeStatus(meta.status);
  const code = sanitizeCode(meta.code);
  const reason = sanitizeReason(meta.reason);
  const request_id = sanitizeRequestId(meta.request_id);
  const source = meta.source === "api" || meta.source === "iframe" || meta.source === "client" ? meta.source : undefined;
  if (!operation && status === undefined && !code && !reason && !request_id && !source) return undefined;
  return {
    ...(operation ? {operation} : {}),
    ...(status !== undefined ? {status} : {}),
    ...(code ? {code} : {}),
    ...(reason ? {reason} : {}),
    ...(request_id ? {request_id} : {}),
    ...(source ? {source} : {}),
  };
}

const ACTION_CLASS_TO_REASON: Record<string, string> = {
  empty: "empty",
  retry: "retry_required",
  refresh: "refresh_required",
  reconcile: "reconcile_required",
  fix_request: "fix_request",
  denied: "permission_denied",
  unavailable: "unavailable",
  target_missing: "target_missing",
  target_incompatible: "target_incompatible",
  incompatible: "incompatible",
  operator_repair: "operator_repair",
};

function safeObject(value: unknown): Record<string, unknown> | undefined {
  return value && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
}

function safeHeader(headers: {get(name: string): string | null} | undefined, name: string): string | undefined {
  try {
    return headers?.get(name) ?? undefined;
  } catch {
    return undefined;
  }
}

export function extractResponseErrorMetadata(response: Response, operation: string, body?: unknown): ObservedErrorMetadata {
  const root = safeObject(body);
  const nestedError = safeObject(root?.error);
  const actionClass = typeof root?.class === "string"
    ? root.class
    : typeof nestedError?.class === "string"
      ? nestedError.class
      : undefined;
  const headerReason = safeHeader(response.headers, "X-Gul-Error-Reason");
  const headerCode = safeHeader(response.headers, "X-Gul-Error-Code");
  const headerReqId = safeHeader(response.headers, "X-Gul-Request-Id");
  const rawCode = typeof root?.code === "string"
    ? root.code
    : typeof nestedError?.code === "string"
      ? nestedError.code
      : headerCode;
  const rawReqId = headerReqId ?? (typeof root?.request_id === "string" ? root.request_id : undefined);
  const rawReason = headerReason ?? (actionClass ? ACTION_CLASS_TO_REASON[actionClass] : undefined);
  return sanitizeErrorMetadata({
    operation,
    status: response.status,
    code: rawCode,
    reason: rawReason,
    request_id: rawReqId,
    source: "api",
  }) ?? {source: "api"};
}

export function httpStatusForConnectCode(code: Code): number | undefined {
  switch (code) {
    case Code.InvalidArgument:
    case Code.FailedPrecondition: return 400;
    case Code.Unauthenticated: return 401;
    case Code.PermissionDenied: return 403;
    case Code.NotFound: return 404;
    case Code.AlreadyExists:
    case Code.Aborted: return 409;
    case Code.ResourceExhausted: return 429;
    case Code.Unimplemented: return 501;
    case Code.Unavailable: return 503;
    case Code.DeadlineExceeded: return 504;
    default: return undefined;
  }
}

export function extractConnectErrorMetadata(error: unknown, operation: string): ObservedErrorMetadata {
  const ce = ConnectError.from(error);
  const headerReqId = safeHeader(ce.metadata, "x-gul-request-id");
  const headerCode = safeHeader(ce.metadata, "x-gul-error-code");
  const headerReason = safeHeader(ce.metadata, "x-gul-error-reason");
  const validation = ce.findDetails(SettingsValidationErrorSchema)[0];
  const domainDetail = ce.findDetails(DomainErrorSchema)[0];
  const domainCode = domainDetail && domainDetail.code !== ErrorCode.UNSPECIFIED
    ? ErrorCode[domainDetail.code]?.toLowerCase()
    : undefined;
  const observedHttpRejection = Boolean(headerCode || headerReason);
  const status = observedHttpRejection ? httpStatusForConnectCode(ce.code) : undefined;
  const fallbackCode = ce.code !== Code.Unknown ? Code[ce.code]?.toLowerCase() : undefined;
  const code = headerCode ?? domainCode ?? fallbackCode;
  const reason = headerReason ?? (validation?.code ? sanitizeReason(validation.code) : undefined);
  const fromServer = Boolean(headerReqId || headerCode || headerReason || validation || domainDetail);
  return sanitizeErrorMetadata({
    operation,
    status,
    code,
    reason,
    request_id: headerReqId,
    source: fromServer ? "api" : "client",
  }) ?? {source: fromServer ? "api" : "client"};
}

export function extractSettingsValidationDetail(error: unknown): {field: string; code: string} | undefined {
  const ce = ConnectError.from(error);
  const detail = ce.findDetails(SettingsValidationErrorSchema)[0];
  if (!detail) return undefined;
  const field = sanitizeOperation(detail.field) ?? "";
  const code = sanitizeReason(detail.code) ?? "";
  return code ? {field, code} : undefined;
}

export function clientErrorMetadata(operation: string, code?: string, reason?: string): ObservedErrorMetadata {
  return sanitizeErrorMetadata({
    operation,
    code,
    reason,
    source: "client",
  }) ?? {source: "client"};
}

export function ErrorCard({
  message,
  error,
  className,
  children,
}: {
  message?: string | undefined;
  error?: ObservedErrorMetadata | undefined;
  className?: string | undefined;
  children?: ReactNode | undefined;
}) {
  const safe = sanitizeErrorMetadata(error);
  const hasFields = Boolean(safe && (safe.operation || safe.status !== undefined || safe.code || safe.reason || safe.request_id));
  const classes = ["gul-error-card", "read-error", className].filter(Boolean).join(" ");
  return <div
    role="alert"
    className={classes}
    {...(safe?.source ? {"data-error-source": safe.source} : {})}
    {...(safe?.request_id ? {"data-request-id": safe.request_id} : {})}
    {...(safe?.status !== undefined ? {"data-http-status": String(safe.status)} : {})}
  >
    <p className="gul-error-card__message">{message ?? ""}</p>
    {safe?.source === "iframe" && <p className="gul-error-card__source">뷰어 프레임/핸드셰이크 오류 (서버 API 오류가 아닙니다)</p>}
    {safe?.reason === "library_ingress_denied" && <p className="gul-error-card__source">로컬 브라우저 직접 접속에서는 라이브러리 뷰어가 차단됩니다. Mac의 Gul 데스크톱 앱(Gul.app) 또는 Tailscale 원격 주소에서 열어 주세요.</p>}
    {hasFields && safe && <dl className="gul-error-card__meta">
      {safe.operation && <><dt>작업</dt><dd><code>{safe.operation}</code></dd></>}
      {safe.status !== undefined && <><dt>상태</dt><dd><code>{safe.status}</code></dd></>}
      {safe.code && <><dt>코드</dt><dd><code>{safe.code}</code></dd></>}
      {safe.reason && <><dt>사유</dt><dd><code>{safe.reason}</code></dd></>}
      {safe.request_id && <><dt>요청 ID</dt><dd><code>{safe.request_id}</code></dd></>}
    </dl>}
    {children && <div className="gul-error-card__actions">{children}</div>}
  </div>;
}
