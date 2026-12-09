import {observationCopy as copy} from "./i18n/ko";

const pad = (value: number) => String(value).padStart(2, "0");

/** A checked timestamp rendered as UTC; anything unparsable renders "—". */
export function utcTime(value: string | null | undefined) {
  const time = typeof value === "string" ? Date.parse(value) : Number.NaN;
  if (!Number.isFinite(time)) return undefined;
  const date = new Date(time);
  return {
    iso: date.toISOString(),
    text: `${date.getUTCFullYear()}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())} ` +
      `${pad(date.getUTCHours())}:${pad(date.getUTCMinutes())}:${pad(date.getUTCSeconds())}`,
    clock: `${pad(date.getUTCHours())}:${pad(date.getUTCMinutes())}:${pad(date.getUTCSeconds())}`,
  };
}

export function Timestamp({value}: {value: string | null | undefined}) {
  const time = utcTime(value);
  return time ? <time dateTime={time.iso}>{time.text}</time> : <>—</>;
}

/** Gul's observation time for a section, with the stale badge. */
export function ObservedAt({value, stale}: {value: string | undefined; stale: boolean}) {
  const time = utcTime(value);
  if (!time && !stale) return null;
  return <p className="cockpit-observed" data-stale={stale ? "true" : "false"}>
    {stale && <span className="cockpit-observed-stale">{copy.stale}</span>}
    {time && <> {copy.observedAt} <time dateTime={time.iso}>{time.text}</time> {copy.utc}</>}
  </p>;
}

/** The tool-resync banner, then the "재동기화됨" badge until the next re-read. */
export function ResyncNotice({resyncing, resyncedAt}: {resyncing: boolean; resyncedAt: string | undefined}) {
  if (resyncing) return <p className="cockpit-resync" data-resync="resyncing">{copy.resyncing}</p>;
  const time = utcTime(resyncedAt);
  return time ? <p className="cockpit-resync" data-resync="resynced">{copy.resynced} <time dateTime={time.iso}>{time.clock}</time></p> : null;
}
