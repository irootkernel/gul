import type {MouseEvent, ReactNode} from "react";
import {ObservedAt, Timestamp} from "./cockpit-observation";
import {CorrelationLinks} from "./components/correlation-links";
import {ErrorCard} from "./components/error-card";
import {ContextRefList} from "./context-refs";
import type {CorrelationClient} from "./correlation-client";
import {resourcesCopy, reviewsCopy as copy} from "./i18n/ko";
import type {ContentSelector} from "./reviews-client";
import {ReviewsContent} from "./reviews-content";
import {
  headLabel, headStateLabel, hideTokens, hideValue, reviewsAttr, runKind, runStateLabel,
  type Attempt, type Finding, type Inspection, type Reason, type RunRow, type RunStatus,
} from "./reviews-model";
import type {ContentPanel, Notice, RunPanel} from "./reviews-watch";
import {UntrustedText} from "./untrusted-text";
import {isRepoRef, mapRepoRef, type WorkspaceRefs} from "./workspace-refs";

const short = (id: string) => id.length > 12 ? id.slice(0, 12) + "…" : id;

/** A number from tool data renders only when it is a safe integer. */
export function Count({value}: {value: number | null}) {
  return <>{value !== null && Number.isSafeInteger(value) ? String(value) : "—"}</>;
}

/** A single-valued tool string: a Mulgae locator hides the whole value. */
export function Value({value}: {value: string | null}) {
  return value === null || value === "" ? <>—</> : <UntrustedText text={hideValue(value)} />;
}

/** Free tool text: each Mulgae locator token is hidden. */
export function Free({value}: {value: string | null}) {
  return value === null || value === "" ? <>—</> : <UntrustedText text={hideTokens(value)} />;
}

export function Field({label, children}: {label: string; children: ReactNode}) {
  return <><dt>{label}</dt><dd>{children}</dd></>;
}

export function RunState({state}: {state: string | null}) {
  const label = runStateLabel(state);
  return label === null ? <Value value={state} /> : <>{label}</>;
}

/** CI and content decisions are advisory: neutral text, never approval styling. */
export function Advisory({label, value}: {label: string; value: string | null}) {
  if (value === null) return null;
  return <p className="reviews-advisory">{label}: <Value value={value} /></p>;
}

/** Project names for repository refs (D12), or an unmapped short ref. */
export function Projects({refs, mapping}: {refs: readonly string[]; mapping: WorkspaceRefs | undefined}) {
  const repos = refs.filter(isRepoRef);
  if (repos.length === 0) return null;
  return <div className="reviews-project">
    {repos.map((ref, index) => {
      const label = mapRepoRef(mapping, ref);
      return <p key={`${index}:${ref}`}>
        {resourcesCopy.attribution.project}: {label.kind === "mapped"
          ? label.names.map((name, i) => <span key={`${i}:${name}`}>{i > 0 && ", "}<UntrustedText text={name} /></span>)
          : <>{label.kind === "unregistered" ? resourcesCopy.attribution.unregisteredProject : resourcesCopy.attribution.unresolvedProject}{" "}
            <code className="reviews-ref"><UntrustedText text={label.short} /></code></>}
      </p>;
    })}
  </div>;
}

function References({refs}: {refs: readonly string[]}) {
  if (refs.length === 0) return null;
  return <details className="reviews-refs"><summary>{resourcesCopy.attribution.refs}</summary><ContextRefList refs={refs.map(hideValue)} /></details>;
}

/** Reasons: message text only under Mac-local ingress (§1.10.2). */
export function Reasons({reasons, local}: {reasons: readonly Reason[]; local: boolean}) {
  if (reasons.length === 0) return null;
  return <ul className="reviews-reasons">{reasons.map((reason, index) => <li key={`${index}:${reason.code ?? ""}`}>
    <dl className="reviews-fields">
      <Field label={copy.labels.code}><Value value={reason.code} /></Field>
      {reason.category !== null && <Field label={copy.labels.category}><Value value={reason.category} /></Field>}
      {reason.retryable === true && <Field label={copy.labels.retryable}>✓</Field>}
      {local && reason.message !== null && <Field label={copy.labels.message}><Free value={reason.message} /></Field>}
    </dl>
  </li>)}</ul>;
}

function Attempts({attempts}: {attempts: readonly Attempt[]}) {
  if (attempts.length === 0) return null;
  return <>
    <h4>{copy.labels.compositeAttempts}</h4>
    <ul className="reviews-list">{attempts.map((attempt, index) => <li key={`${index}:${attempt.attempt_id ?? ""}`} className="reviews-row">
      <dl className="reviews-fields">
        <Field label={copy.labels.attempt}><Value value={attempt.attempt_id} /></Field>
        <Field label={copy.labels.role}><Value value={attempt.role} /></Field>
        <Field label={copy.labels.availability}><Value value={attempt.availability} /></Field>
        {attempt.reused === true && <Field label={copy.labels.reused}>✓</Field>}
        {attempt.run_id !== null && <Field label={copy.labels.runId}><code><UntrustedText text={short(hideValue(attempt.run_id))} /></code></Field>}
      </dl>
    </li>)}</ul>
  </>;
}

function HeadState({state}: {state: string | null}) {
  const label = headStateLabel(state);
  return label === null ? <Value value={state} /> : <>{label}</>;
}

function Lineage({row}: {row: Pick<RunRow, "scope" | "head_oid" | "head_state" | "base_oid" | "parent_run_ref" | "parent_run_id">}) {
  return <>
    {row.head_oid !== null && <Field label={headLabel(row.scope)}><code className="reviews-oid"><Value value={row.head_oid} /></code></Field>}
    {row.head_state !== null && <Field label={copy.labels.headState}><HeadState state={row.head_state} /></Field>}
    {row.base_oid !== null && <Field label={copy.labels.baseOid}><code className="reviews-oid"><Value value={row.base_oid} /></code></Field>}
    {(row.parent_run_id !== null || row.parent_run_ref !== null) && <Field label={copy.labels.parent}>
      {row.parent_run_id !== null && <code className="reviews-oid"><Value value={row.parent_run_id} /></code>}
      {row.parent_run_ref !== null && <> <code className="reviews-oid"><Value value={row.parent_run_ref} /></code></>}
    </Field>}
  </>;
}

function RolePath({row}: {row: RunRow}) {
  if (row.role_path_total === null && row.role_path_completed === null) return null;
  return <Field label={copy.labels.rolePath}>
    <Count value={row.role_path_completed} />{copy.labels.of}<Count value={row.role_path_total} />
    {row.role_path_failed !== null && row.role_path_failed > 0 && <> ({copy.labels.failed} <Count value={row.role_path_failed} />)</>}
  </Field>;
}

/** One run row: a button, never a link; rows keep the returned order. */
export function RunRowView({row, mapping, selected, onSelect, children}: {
  row: RunRow; mapping: WorkspaceRefs | undefined; selected: boolean; onSelect: (run: string | undefined) => void; children?: ReactNode;
}) {
  return <li className="reviews-row" data-reviews-run-kind={reviewsAttr("runKind", runKind(row.run_state))}>
    <button type="button" className="reviews-run" aria-expanded={selected} onClick={() => onSelect(selected ? undefined : row.run_id)}>
      <span className="reviews-run-state"><RunState state={row.run_state} /></span>
      {" "}<code className="reviews-run-id"><UntrustedText text={short(hideValue(row.run_id))} /></code>
    </button>
    <dl className="reviews-fields">
      {row.run_type !== null && <Field label={copy.labels.runType}><Value value={row.run_type} /></Field>}
      {row.kind !== null && <Field label={copy.labels.kind}><Value value={row.kind} /></Field>}
      <RolePath row={row} />
      {row.started_at !== null ? <Field label={copy.labels.started}><Timestamp value={row.started_at} /></Field>
        : row.updated_at !== null && <Field label={copy.labels.updated}><Timestamp value={row.updated_at} /></Field>}
    </dl>
    {row.diagnostic_only === true && <p className="reviews-chip">{copy.labels.diagnosticOnly}</p>}
    <Advisory label={copy.labels.ciDecision} value={row.ci_decision} />
    <Projects refs={row.context_refs} mapping={mapping} />
    {children}
  </li>;
}

function StatusSection({status, local, mapping}: {status: RunStatus; local: boolean; mapping: WorkspaceRefs | undefined}) {
  return <>
    <dl className="reviews-fields">
      <Field label={copy.sections.status}><RunState state={status.run_state} /></Field>
      {status.run_type !== null && <Field label={copy.labels.runType}><Value value={status.run_type} /></Field>}
      {status.scope !== null && <Field label={copy.labels.scope}><Value value={status.scope} /></Field>}
      {status.publication_status !== null && <Field label={copy.labels.publication}><Value value={status.publication_status} /></Field>}
      {status.coverage_status !== null && <Field label={copy.labels.coverage}><Value value={status.coverage_status} /></Field>}
      {status.terminal_cause !== null && <Field label={copy.labels.terminalCause}><Value value={status.terminal_cause} /></Field>}
      {status.terminal_phase !== null && <Field label={copy.labels.terminalPhase}><Value value={status.terminal_phase} /></Field>}
      <RolePath row={status} />
      {status.selected_roles.length > 0 && <Field label={copy.labels.selectedRoles}>
        {status.selected_roles.map((role, i) => <span key={`${i}:${role}`}>{i > 0 && ", "}<Value value={role} /></span>)}
      </Field>}
      {status.run_ref !== null && <Field label={copy.labels.runRef}><code className="reviews-oid"><Value value={status.run_ref} /></code></Field>}
      {status.started_at !== null && <Field label={copy.labels.started}><Timestamp value={status.started_at} /></Field>}
      {status.completed_at !== null && <Field label={copy.labels.completed}><Timestamp value={status.completed_at} /></Field>}
      <Lineage row={status} />
    </dl>
    {status.diagnostic_only === true && <p className="reviews-chip">{copy.labels.diagnosticOnly}</p>}
    <Advisory label={copy.labels.contentVerdict} value={status.content_verdict} />
    <Advisory label={copy.labels.ciDecision} value={status.ci_decision} />
    <Projects refs={status.context_refs} mapping={mapping} />
    <References refs={status.context_refs} />
    <Attempts attempts={status.composite_attempts} />
    {status.reasons.length > 0 && <>
      <h4>{copy.sections.reasons}</h4>
      <Reasons reasons={status.reasons} local={local} />
    </>}
  </>;
}

function InspectionSection({inspection, local, mapping, onRead}: {
  inspection: Inspection; local: boolean; mapping: WorkspaceRefs | undefined; onRead: (selector: ContentSelector) => void;
}) {
  const requirements = inspection.requirements;
  return <>
    <dl className="reviews-fields">
      {inspection.review_id !== null && <Field label={copy.labels.reviewId}><code className="reviews-oid"><Value value={inspection.review_id} /></code></Field>}
      {inspection.publication_state !== null && <Field label={copy.labels.publicationState}><Value value={inspection.publication_state} /></Field>}
      {inspection.publication_state === null && inspection.publication_status !== null &&
        <Field label={copy.labels.publication}><Value value={inspection.publication_status} /></Field>}
      {inspection.structured_extraction_status !== null &&
        <Field label={copy.labels.extraction}><Value value={inspection.structured_extraction_status} /></Field>}
      {inspection.coverage_status !== null && <Field label={copy.labels.coverage}><Value value={inspection.coverage_status} /></Field>}
      {inspection.terminal_cause !== null && <Field label={copy.labels.terminalCause}><Value value={inspection.terminal_cause} /></Field>}
      {inspection.terminal_phase !== null && <Field label={copy.labels.terminalPhase}><Value value={inspection.terminal_phase} /></Field>}
      <Lineage row={inspection} />
    </dl>
    {inspection.diagnostic_only === true && <p className="reviews-chip">{copy.labels.diagnosticOnly}</p>}
    <Advisory label={copy.labels.contentVerdict} value={inspection.content_verdict} />
    <Advisory label={copy.labels.ciDecision} value={inspection.ci_decision} />
    <Projects refs={inspection.context_refs} mapping={mapping} />
    <References refs={inspection.context_refs} />
    <Attempts attempts={inspection.composite_attempts} />
    {inspection.role_reports.length > 0 && <>
      <h4>{copy.labels.roleReports}</h4>
      <ul className="reviews-list">{inspection.role_reports.map((report, index) => <li key={`${index}:${report.role ?? ""}`} className="reviews-row">
        <dl className="reviews-fields">
          <Field label={copy.labels.role}><Value value={report.role} /></Field>
          <Field label={copy.labels.bytes}><Count value={report.byte_length} /></Field>
        </dl>
        {local && report.role !== null && <button type="button" onClick={() => onRead({kind: "role", role: report.role!})}>{copy.content.readReport}</button>}
      </li>)}</ul>
    </>}
    {requirements && <>
      <h4>{copy.labels.requirements}</h4>
      <dl className="reviews-fields">
        <Field label={copy.labels.availability}><Value value={requirements.availability} /></Field>
        <Field label={copy.labels.evaluated}><Count value={requirements.evaluated_count} />{copy.labels.of}<Count value={requirements.selected_count} /></Field>
      </dl>
      {requirements.partial && <p className="reviews-notice">{copy.notices.requirementsPartial}</p>}
      <ul className="reviews-list">{requirements.items.map((item, index) => <li key={`${index}:${item.requirement_id ?? ""}`} className="reviews-row">
        <dl className="reviews-fields">
          <Field label={copy.labels.requirements}><Value value={item.requirement_id} /></Field>
          <Field label={copy.labels.owner}><Value value={item.owner_role} /></Field>
          <Field label={copy.labels.verdict}><Value value={item.verdict} /></Field>
          <Field label={copy.labels.origin}><Value value={item.origin} /></Field>
          {item.reason !== null && <Field label={copy.labels.reason}><Free value={item.reason} /></Field>}
        </dl>
        {local && item.requirement_id !== null &&
          <button type="button" onClick={() => onRead({kind: "requirement", requirement: item.requirement_id!})}>{copy.content.readRequirement}</button>}
      </li>)}</ul>
    </>}
    {inspection.reasons.length > 0 && <>
      <h4>{copy.sections.reasons}</h4>
      <Reasons reasons={inspection.reasons} local={local} />
    </>}
  </>;
}

function FindingRows({findings, local, onRead}: {findings: readonly Finding[]; local: boolean; onRead: (selector: ContentSelector) => void}) {
  return <ol className="reviews-list">{findings.map((finding, index) => <li key={`${index}:${finding.id}`} className="reviews-row">
    <p className="reviews-finding-title"><Free value={finding.title} /></p>
    <dl className="reviews-fields">
      <Field label={copy.labels.severity}><Value value={finding.severity} /></Field>
      <Field label={copy.labels.confidence}><Value value={finding.confidence} /></Field>
      <Field label={copy.labels.lifecycle}><Value value={finding.lifecycle} /></Field>
      <Field label={copy.labels.role}><Value value={finding.role} /></Field>
      <Field label={copy.labels.provider}><Value value={finding.provider} /></Field>
      <Field label={copy.labels.findingId}><code><Value value={finding.id} /></code></Field>
    </dl>
    {local && <button type="button" onClick={() => onRead({kind: "finding", finding: finding.id})}>{copy.content.readFinding}</button>}
  </li>)}</ol>;
}

export type RunPanelProps = {
  panel: RunPanel; content: ContentPanel | undefined; local: boolean; mapping: WorkspaceRefs | undefined; cadence: boolean;
  workspace?: string | undefined; correlationClient?: CorrelationClient | undefined;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  onClose: () => void; onMoreFindings: () => void; onRead: (selector: ContentSelector) => void; onContinue: () => void;
  onCloseContent: () => void;
};

const findingsNotice = (notice: Notice | undefined) => notice === "pageUnavailable" || notice === "listChanged" || notice === "pageLimit";

/** The selected run: 상태, 검사, 발견 사항, 내용 (local only), 근거. */
export function ReviewsRunPanel({panel, content, local, mapping, cadence, workspace, correlationClient, navigate, onClose, onMoreFindings, onRead, onContinue, onCloseContent}: RunPanelProps) {
  const {status, inspection} = panel;
  return <section className="reviews-panel" data-reviews-run-state={reviewsAttr("run", panel.state)} aria-label={copy.labels.selected}>
    <header className="reviews-panel-head">
      <h2><code className="reviews-oid"><UntrustedText text={hideValue(panel.run)} /></code></h2>
      <button type="button" onClick={onClose}>{copy.close}</button>
    </header>
    {/* Correlation hrefs come strictly from verified static route templates in correlation-navigation.ts, never from Mulgae prose. */}
    <CorrelationLinks
      client={correlationClient}
      request={{
        tool: "mulgae",
        kind: "run",
        record_id: panel.run,
        ...(workspace ? {workspace_id: workspace} : {}),
        active_tool: "mulgae",
      }}
      enabled={Boolean(correlationClient && (status || inspection))}
      navigate={navigate}
    />
    {panel.state !== "live" && (panel.state === "loading"
      ? <p className="read-banner" role="status" data-reviews-run-banner={reviewsAttr("run", panel.state)}>{copy.run[panel.state]}</p>
      : <div data-reviews-run-banner={reviewsAttr("run", panel.state)}>
          <ErrorCard message={copy.run[panel.state]} error={panel.error} className="read-banner">
            {(panel.code !== undefined || panel.hint !== undefined) && <p>
              {panel.code !== undefined && <> ({copy.run.code}: <Value value={panel.code} />)</>}
              {panel.hint === "mac" && <> {copy.run.macHint}</>}
              {panel.hint === "reattach" && <> {copy.run.reattachHint}</>}
            </p>}
          </ErrorCard>
        </div>)}
    <section className="reviews-section" data-reviews-section-state={reviewsAttr("section", status ? panel.stale ? "stale" : "live" : "empty")}
      aria-label={copy.sections.status}>
      <h3>{copy.sections.status}</h3>
      {status && <StatusSection status={status} local={local} mapping={mapping} />}
      <ObservedAt value={panel.statusAt} stale={panel.stale} />
    </section>
    {(inspection || panel.inspecting) && <section className="reviews-section"
      data-reviews-section-state={reviewsAttr("section", inspection ? "live" : "empty")} aria-label={copy.sections.inspection}>
      <h3>{copy.sections.inspection}</h3>
      {panel.inspecting && <p role="status">{copy.run.loading}</p>}
      {inspection && <InspectionSection inspection={inspection} local={local} mapping={mapping} onRead={onRead} />}
      <ObservedAt value={panel.inspectionAt} stale={false} />
    </section>}
    {inspection && inspection.has_findings && <section className="reviews-section" data-reviews-section-state={reviewsAttr("section", panel.findings.length > 0 ? "live" : "empty")}
      aria-label={copy.sections.findings}>
      <h3>{copy.sections.findings}</h3>
      <p className="reviews-notice">{copy.labels.findingsCount} <Count value={inspection.returned_count} />{copy.labels.of}<Count value={inspection.finding_count} /></p>
      <FindingRows findings={panel.findings} local={local} onRead={onRead} />
      {panel.findingsNext !== null && <button type="button" disabled={cadence} onClick={onMoreFindings}>{copy.more}</button>}
      {findingsNotice(panel.findingsNotice) && <p className="reviews-notice" data-reviews-notice={reviewsAttr("notice", panel.findingsNotice!)}>
        {copy.notices[panel.findingsNotice!]}
      </p>}
    </section>}
    {inspection && inspection.has_findings && <section className="reviews-section" aria-label={copy.sections.content}>
      <h3>{copy.sections.content}</h3>
      {local ? content && <ReviewsContent content={content} onContinue={onContinue} onClose={onCloseContent} />
        : <p className="reviews-notice" data-reviews-local={reviewsAttr("local", "false")}>{copy.content.remoteHint}</p>}
    </section>}
  </section>;
}
