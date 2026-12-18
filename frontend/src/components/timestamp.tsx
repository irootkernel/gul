import {formatRelativeTime} from "../i18n/ko";
import {UntrustedText} from "../untrusted-text";

export type TimestampInput =
  | string
  | number
  | Date
  | {seconds: bigint | number; nanos?: number | undefined}
  | null
  | undefined;

export type TimestampMode = "auto" | "relative" | "local" | "utc";

const pad = (value: number) => String(value).padStart(2, "0");

export function resolveTimestampDate(value: TimestampInput): Date | undefined {
  if (value === null || value === undefined || value === "") return undefined;
  let ms = Number.NaN;
  if (value instanceof Date) {
    ms = value.getTime();
  } else if (typeof value === "number") {
    ms = value;
  } else if (typeof value === "string") {
    ms = Date.parse(value);
  } else if (typeof value === "object" && "seconds" in value) {
    const seconds = Number(value.seconds);
    const nanos = value.nanos ? value.nanos / 1e6 : 0;
    ms = seconds * 1000 + nanos;
  }
  if (!Number.isFinite(ms)) return undefined;
  const date = new Date(ms);
  return Number.isFinite(date.getTime()) ? date : undefined;
}

export function formatUtcTimestamp(date: Date): string {
  return `${date.getUTCFullYear()}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())} ` +
    `${pad(date.getUTCHours())}:${pad(date.getUTCMinutes())}:${pad(date.getUTCSeconds())} UTC`;
}

export function formatLocalTimestamp(date: Date): string {
  const year = date.getFullYear();
  const month = pad(date.getMonth() + 1);
  const day = pad(date.getDate());
  const hours = pad(date.getHours());
  const minutes = pad(date.getMinutes());
  return `${year}-${month}-${day} ${hours}:${minutes}`;
}

export function formatTimestampDisplay(date: Date, mode: TimestampMode, now: number): string {
  if (mode === "utc") return formatUtcTimestamp(date);
  if (mode === "local") return formatLocalTimestamp(date);
  if (mode === "relative") return formatRelativeTime(date, now) || formatLocalTimestamp(date);
  const ageMs = Math.max(0, now - date.getTime());
  if (ageMs < 7 * 24 * 3600_000) return formatRelativeTime(date, now) || formatLocalTimestamp(date);
  return formatLocalTimestamp(date);
}

/**
 * Shared accessible <time dateTime={iso}> primitive avoiding raw ISO string dumps
 * and applying tabular-nums alignment.
 */
export function Timestamp({
  value,
  mode = "auto",
  now,
  fallback = "—",
  className,
}: {
  value: TimestampInput;
  mode?: TimestampMode | undefined;
  now?: number | undefined;
  fallback?: string | undefined;
  className?: string | undefined;
}) {
  const date = resolveTimestampDate(value);
  const classes = ["gul-timestamp", "tabular-nums", className].filter(Boolean).join(" ");
  if (!date) return <span className={classes}><UntrustedText plain text={fallback} /></span>;
  const currentNow = now ?? Date.now();
  const iso = date.toISOString();
  const title = mode === "utc" ? formatUtcTimestamp(date) : date.toLocaleString("ko-KR");
  const text = formatTimestampDisplay(date, mode, currentNow);
  return <time className={classes} dateTime={iso} title={title}>{text}</time>;
}
