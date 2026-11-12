import {useMemo, useState} from "react";
import {
 FileChangeKind, FileGitState, FilePreviewKind, type CompareFixedRevisionsResponse,
 type GetGitStatusResponse, type ReadPreviewResponse,
} from "../../api/generated/ts/gul/v2/gul_pb";
import {FilePreview} from "./file-preview";
import {fileCopy} from "./i18n/ko";
import {textDiff, pairRows, type DiffRow} from "./file-diff";

const changeLabels: Partial<Record<FileChangeKind, [string, string]>> = {
 [FileChangeKind.CLEAN]: ["✓", "Clean"],
 [FileChangeKind.MODIFIED]: ["●", "Modified"],
 [FileChangeKind.ADDED]: ["+", "Added"],
 [FileChangeKind.UNTRACKED]: ["?", "Untracked"],
 [FileChangeKind.DELETED]: ["−", "Deleted"],
 [FileChangeKind.RENAMED]: ["↪", "Renamed"],
 [FileChangeKind.CONFLICTED]: ["!", "Conflicted"],
 [FileChangeKind.MIXED]: ["◆", "Mixed changes"],
};

const gitStateReasons: Partial<Record<FileGitState, string>> = {
 [FileGitState.NOT_REPOSITORY]: "This workspace is not a Git repository.",
 [FileGitState.UNBORN_HEAD]: "This repository has no HEAD commit yet.",
 [FileGitState.UNAVAILABLE]: "Git review is unavailable.",
 [FileGitState.LIMIT_EXCEEDED]: "Git review exceeded the file limit.",
};

export function FileChangeBadge({kind, aggregate = false, locale}: {kind: FileChangeKind; aggregate?: boolean; locale?: "ko" | undefined}) {
 const t = fileCopy(locale);
 const [symbol, label] = changeLabels[kind] ?? ["?", "Status unavailable"];
 return <span className={`file-change file-change--${FileChangeKind[kind]?.toLowerCase() ?? "unknown"}`} aria-label={`${t(aggregate ? "Contained changes" : "File status")}: ${t(label)}`}>
  <span aria-hidden="true">{symbol}</span> {t(label)}
 </span>;
}
export function FileStatus({status, locale}: {status: GetGitStatusResponse; locale?: "ko" | undefined}) {
 const t = fileCopy(locale);
 if (status.state !== FileGitState.AVAILABLE) return <p role="status">{t(gitStateReasons[status.state] ?? "Git status is unavailable.")} {t("Current file browsing remains available.")}</p>;
 const direct = status.direct !== FileChangeKind.CLEAN && status.direct !== FileChangeKind.UNSPECIFIED;
 return <div className="file-status">
  <FileChangeBadge kind={direct ? status.direct : status.aggregate} aggregate={!direct} locale={locale} />
  {status.staged && <span>{t("Staged")}</span>}{status.unstaged && <span>{t("Unstaged")}</span>}
 </div>;
}
function Revision({name, preview, missing, locale}: {name: string; preview: ReadPreviewResponse | undefined; missing: boolean; locale?: "ko" | undefined}) {
 const t = fileCopy(locale);
 return <section aria-label={`${t(name)} ${t("revision")}`}><h3>{t(name)}</h3>{missing ? <p>{t("File missing in this revision.")}</p> : !preview ? <p>{t("Revision preview unavailable.")}</p> : <FilePreview preview={preview} locale={locale} />}</section>;
}
function completeText(preview: ReadPreviewResponse | undefined, missing: boolean): string | undefined {
 if (missing) return "";
 if (!preview || preview.truncated || ![FilePreviewKind.TEXT, FilePreviewKind.MARKDOWN, FilePreviewKind.SVG_SOURCE].includes(preview.kind)) return undefined;
 return preview.text;
}
function DiffText({row, locale}: {row: DiffRow; locale?: "ko" | undefined}) {
 const t = fileCopy(locale);
 const endingChanged = row.words?.some(word => word.kind !== "equal" && /\r?\n$/.test(word.text) && !word.text.replace(/\r?\n$/, ""));
 return <code>{row.words ? row.words.map((word, index) => word.kind === "equal" ? word.text.replace(/\r?\n$/, "") : <mark key={index}>{word.text.replace(/\r?\n$/, "")}</mark>) : row.text.replace(/\r?\n$/, "")}{!row.text.endsWith("\n") && <span className="file-diff__no-newline"> ⏎ {t("No newline at end")}</span>}{endingChanged && <span className="file-diff__no-newline"> [{t("Line ending")}: {row.text.endsWith("\r\n") ? "CRLF" : "LF"}]</span>}</code>;
}
function Line({row, split, side, locale}: {row?: DiffRow | undefined; split?: boolean; side?: number; locale?: "ko" | undefined}) {
 const t = fileCopy(locale);
 return <span className={`file-diff__line file-diff__line--${row?.kind ?? "empty"}`}>{row && <>
  <span className="file-diff__number" aria-hidden="true">{split ? side ? row.newLine : row.oldLine : `${row.oldLine ?? ""} ${row.newLine ?? ""}`}</span>
  {row.kind !== "equal" && <span className="read-sr-only">{row.kind === "add" ? t("Added") : t("Removed")}: </span>}
  <span aria-hidden="true">{row.kind === "add" ? "+" : row.kind === "remove" ? "−" : " "}</span><DiffText row={row} locale={locale} />
 </>}</span>;
}
export function FileComparison({comparison, locale}: {comparison: CompareFixedRevisionsResponse; locale?: "ko" | undefined}) {
 const t = fileCopy(locale);
 const [selected, setSelected] = useState<"HEAD" | "Working">("Working");
 const [visible, setVisible] = useState(2000);
 const before = completeText(comparison.head, comparison.headMissing);
 const after = completeText(comparison.working, comparison.workingMissing);
 const available = comparison.state === FileGitState.AVAILABLE;
 const rows = useMemo(() => available && before !== undefined && after !== undefined ? textDiff(before, after) : undefined, [available, before, after]);
 const counts = useMemo(() => rows ? {added: rows.filter(row => row.kind === "add").length, removed: rows.filter(row => row.kind === "remove").length} : undefined, [rows]);
 const pairs = useMemo(() => pairRows(rows?.slice(0, visible) ?? []), [rows, visible]);
 const revisions = <>
  <div className="file-comparison__wide"><Revision name="HEAD" preview={comparison.head} missing={comparison.headMissing} locale={locale} /><Revision name="Working" preview={comparison.working} missing={comparison.workingMissing} locale={locale} /></div>
  <div className="file-comparison__narrow"><div role="group" aria-label={t("Revision")}>{(["HEAD", "Working"] as const).map(name => <button key={name} type="button" aria-pressed={selected === name} onClick={() => setSelected(name)}>{t(name)}</button>)}</div><Revision name={selected} preview={selected === "HEAD" ? comparison.head : comparison.working} missing={selected === "HEAD" ? comparison.headMissing : comparison.workingMissing} locale={locale} /></div>
 </>;
 return <section aria-label={t("File comparison")} className="file-comparison">
  <p>{t("Working files may change while a writer is active.")}</p>
  {comparison.previousRelativePath && <p>{t("Renamed from")} {comparison.previousRelativePath}</p>}
  {comparison.headMissing && <p>HEAD: {t("File missing in this revision.")}</p>}
  {comparison.workingMissing && <p>{t("Working")}: {t("File missing in this revision.")}</p>}
  {rows && counts ? <>
   <p className="file-diff__counts"><span><span className="read-sr-only">{t("Added")}: </span>+{counts.added}</span> <span><span className="read-sr-only">{t("Removed")}: </span>−{counts.removed}</span></p>
   {rows.some(row => row.coarse) && <p>{t("Large changed blocks use coarse comparison; counts may exceed a minimal edit.")}</p>}
   {!counts.added && !counts.removed && <p>{t("No different lines in the supplied text. This does not establish identical original bytes.")}</p>}
   <div className="file-diff__unified" role="region" tabIndex={0} aria-label={t("Unified diff")}><pre>{rows.slice(0, visible).map((row, index) => <Line key={index} row={row} locale={locale} />)}</pre></div>
   <div className="file-diff__split" role="group" aria-label={t("Side by side diff")}>{(["HEAD revision", "Working revision"] as const).map((name, side) => <section key={name}><h3>{t(name)}</h3><pre tabIndex={0} role="region" aria-label={t(name)}>{pairs.map((pair, index) => <Line key={index} row={side ? pair.after : pair.before} split side={side} locale={locale} />)}</pre></section>)}</div>
   {rows.length > visible && <p role="status">{visible}/{rows.length}{t(" lines shown")} <button type="button" onClick={() => setVisible(value => value + 2000)}>{t("Show more lines")}</button></p>}
   <details><summary>{t("Original revision previews")}</summary>{revisions}</details>
  </> : <>
   <p role="status">{!available ? t(gitStateReasons[comparison.state] ?? "Git comparison is unavailable.") : t("Complete text is unavailable; diff and line counts are omitted.")} {t("Current file preview remains available.")}</p>
   {revisions}
  </>}
 </section>;
}
