import {useEffect, useId, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent} from "react";
import {
  isAnchorContextRef,
  isStrictGitCommitSha,
  useCorrelationLinks,
  type CorrelationClient,
  type CorrelationLink,
  type CorrelationRequest,
} from "../correlation-client";
import {correlationTargetHref} from "../correlation-navigation";
import {correlationCopy as copy} from "../i18n/ko";
import {UntrustedText} from "../untrusted-text";

function toolLabel(tool?: string): string {
  if (!tool) return "";
  return Object.hasOwn(copy.tools, tool) ? copy.tools[tool]! : tool;
}

function kindLabel(kind?: string): string {
  if (!kind) return "";
  return Object.hasOwn(copy.kinds, kind) ? copy.kinds[kind]! : kind;
}

function reasonLabel(reason?: string): string {
  if (reason && Object.hasOwn(copy.reasons, reason)) return copy.reasons[reason]!;
  return copy.reasons.not_indexed!;
}

function directionLabel(direction: CorrelationLink["direction"]): string {
  return Object.hasOwn(copy.directions, direction) ? copy.directions[direction]! : direction;
}

function AnchorDisclosure({
  client,
  anchorRef,
  workspaceId,
  worktreeRef,
  activeTool,
  navigate,
  currentLibraryWorkspace,
  buttonLabel,
  directionTag,
  onOpenChange,
}: {
  client: CorrelationClient;
  anchorRef: string;
  workspaceId?: string | undefined;
  worktreeRef?: string | undefined;
  activeTool?: string | undefined;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  currentLibraryWorkspace?: string | undefined;
  buttonLabel?: string | undefined;
  directionTag?: string | undefined;
  onOpenChange?: ((open: boolean) => void) | undefined;
}) {
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const panelId = useId();
  // Amendment 6: pair worktree_ref strictly with non-empty workspace_id.
  const effectiveWorkspace = workspaceId?.trim() || "";
  const effectiveWorktree = effectiveWorkspace ? (worktreeRef?.trim() || "") : "";

  function setExpanded(next: boolean) {
    setOpen(next);
    onOpenChange?.(next);
  }

  function closeAndReturnFocus() {
    setExpanded(false);
    triggerRef.current?.focus();
  }

  function onPanelKeyDown(event: ReactKeyboardEvent<HTMLDivElement>) {
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      closeAndReturnFocus();
    }
  }

  function onTriggerKeyDown(event: ReactKeyboardEvent<HTMLButtonElement>) {
    if (open && event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      closeAndReturnFocus();
    }
  }

  return <>
    <button
      ref={triggerRef}
      type="button"
      className="gul-corr-anchor-btn"
      aria-expanded={open}
      aria-controls={panelId}
      data-correlation-status="anchor"
      data-correlation-anchor={anchorRef}
      onClick={() => setExpanded(!open)}
      onKeyDown={onTriggerKeyDown}
    >
      {directionTag && <span className="gul-corr-tag">{directionTag}</span>}
      {buttonLabel && <span className="gul-corr-label">{buttonLabel}</span>}
      <span className="gul-corr-mono"><UntrustedText text={anchorRef} /></span>
    </button>
    {open && <div id={panelId} className="gul-corr-disclosure" onKeyDown={onPanelKeyDown}>
      <div className="gul-corr-disclosure-head">
        <span className="gul-corr-mono"><UntrustedText text={anchorRef} /></span>
        <button type="button" onClick={closeAndReturnFocus}>{copy.closeAnchor}</button>
      </div>
      <CorrelationLinks
        client={client}
        request={{
          target_ref: anchorRef,
          is_anchor: true,
          ...(effectiveWorkspace ? {workspace_id: effectiveWorkspace} : {}),
          ...(effectiveWorktree ? {worktree_ref: effectiveWorktree} : {}),
          ...(activeTool ? {active_tool: activeTool} : {}),
        }}
        enabled={true}
        navigate={navigate}
        currentLibraryWorkspace={currentLibraryWorkspace}
        compact
        emptyBehavior="show"
        allowAnchorDisclosure={false}
      />
    </div>}
  </>;
}

export function AnchorCorrelationTrigger({
  client,
  commitSha,
  workspaceId,
  worktreeRef,
  activeTool = "sanho",
  navigate,
  currentLibraryWorkspace,
}: {
  client?: CorrelationClient | undefined;
  commitSha: unknown;
  workspaceId?: string | undefined;
  worktreeRef?: string | undefined;
  activeTool?: string | undefined;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  currentLibraryWorkspace?: string | undefined;
}) {
  if (!client || !isStrictGitCommitSha(commitSha)) return null;
  const anchorRef = `aq:git:commit:${commitSha}`;
  return <div className="gul-corr-item" data-correlation-commit-join={commitSha}>
    <AnchorDisclosure
      client={client}
      anchorRef={anchorRef}
      workspaceId={workspaceId}
      worktreeRef={worktreeRef}
      activeTool={activeTool}
      navigate={navigate}
      currentLibraryWorkspace={currentLibraryWorkspace}
      buttonLabel={copy.commitLookup}
    />
  </div>;
}

export function CorrelationLinks({
  client,
  request,
  enabled = true,
  navigate,
  currentLibraryWorkspace,
  heading = copy.heading,
  compact = false,
  emptyBehavior = "hide",
  allowAnchorDisclosure = true,
}: {
  client?: CorrelationClient | undefined;
  request: CorrelationRequest | undefined;
  enabled?: boolean;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  currentLibraryWorkspace?: string | undefined;
  heading?: string;
  compact?: boolean;
  emptyBehavior?: "hide" | "show";
  allowAnchorDisclosure?: boolean;
}) {
  const state = useCorrelationLinks(client, request, enabled);
  const [expandedAnchor, setExpandedAnchor] = useState("");
  const reqKey = request ? `${request.tool ?? ""}|${request.kind ?? ""}|${request.record_id ?? ""}|${request.target_ref ?? ""}` : "";
  useEffect(() => { setExpandedAnchor(""); }, [reqKey]);

  if (!client || !request || !enabled || state.status === "idle") return null;

  if (state.status === "loading") {
    return <section className={`gul-corr-section${compact ? " gul-corr-section--compact" : ""}`} aria-label={heading} data-correlation-state="loading">
      <p className="gul-corr-note" role="status">{copy.loading}</p>
    </section>;
  }

  if (state.status === "denied") {
    return <section className={`gul-corr-section${compact ? " gul-corr-section--compact" : ""}`} aria-label={heading} data-correlation-state="denied">
      <p className="gul-corr-note" role="status">{copy.denied}</p>
    </section>;
  }

  if (state.status === "error") {
    return <section className={`gul-corr-section${compact ? " gul-corr-section--compact" : ""}`} aria-label={heading} data-correlation-state="error">
      <div className="gul-corr-error-row" role="status">
        <span>{copy.failed}</span>
        <button type="button" onClick={state.retry}>{copy.retry}</button>
      </div>
    </section>;
  }

  const {links, truncated} = state.data;
  if (links.length === 0) {
    if (emptyBehavior === "hide") return null;
    return <section className={`gul-corr-section${compact ? " gul-corr-section--compact" : ""}`} aria-label={heading} data-correlation-state="empty">
      <p className="gul-corr-note" role="status">{copy.empty}</p>
    </section>;
  }

  return <section className={`gul-corr-section${compact ? " gul-corr-section--compact" : ""}`} aria-label={heading} data-correlation-state="ready">
    {!compact && <div className="gul-corr-head">
      <h4 className="gul-corr-title">{heading}</h4>
      {truncated && <span className="gul-corr-note">{copy.truncated}</span>}
    </div>}
    {compact && truncated && <p className="gul-corr-note">{copy.truncated}</p>}
    <ul className="gul-corr-list">
      {links.map((link, index) => {
        const key = `${link.direction}:${link.status}:${link.tool ?? ""}:${link.kind ?? ""}:${link.record_id ?? ""}:${link.ref ?? ""}:${index}`;
        if (allowAnchorDisclosure && link.direction === "anchor" && link.status === "resolved" && link.ref && isAnchorContextRef(link.ref)) {
          // Amendment 6: prefer anchor's workspace_id/worktree_ref, fallback to current view,
          // and omit worktree_ref whenever effective workspace_id is empty.
          const anchorWs = link.workspace_id || request.workspace_id;
          const anchorWt = link.workspace_id ? link.worktree_ref : (link.worktree_ref || request.worktree_ref);
          return <li key={key} className={`gul-corr-item${expandedAnchor === key ? " gul-corr-item--expanded" : ""}`}>
            <AnchorDisclosure
              client={client}
              anchorRef={link.ref}
              workspaceId={anchorWs}
              worktreeRef={anchorWt}
              activeTool={request.active_tool}
              navigate={navigate}
              currentLibraryWorkspace={currentLibraryWorkspace}
              directionTag={directionLabel("anchor")}
              onOpenChange={isOpen => setExpandedAnchor(prev => isOpen ? key : (prev === key ? "" : prev))}
            />
          </li>;
        }

        const href = link.status === "resolved"
          ? correlationTargetHref(link, {currentLibraryWorkspace})
          : undefined;
        if (href) {
          const primary = link.title || link.record_id || link.ref || "";
          const badge = [toolLabel(link.tool), kindLabel(link.kind)].filter(Boolean).join(" · ");
          return <li key={key} className="gul-corr-item">
            <a
              className="gul-corr-link"
              href={href}
              onClick={navigate}
              data-correlation-status="resolved"
              data-correlation-direction={link.direction}
              data-correlation-tool={link.tool}
              data-correlation-kind={link.kind}
            >
              <span className="gul-corr-tag gul-corr-tag--accent">{directionLabel(link.direction)}</span>
              {badge && <span className="gul-corr-tag">{badge}</span>}
              <span className="gul-corr-label"><UntrustedText text={primary} /></span>
              {link.target_only && <span className="gul-corr-tag">{copy.targetOnly}</span>}
            </a>
          </li>;
        }

        const reason = link.status === "resolved" ? "unsupported_surface" : (link.reason ?? "not_indexed");
        const displayRef = link.ref || link.record_id || "";
        return <li key={key} className="gul-corr-item">
          <span
            className="gul-corr-badge gul-corr-badge--unresolved"
            data-correlation-status="unresolved"
            data-correlation-reason={reason}
          >
            <span className="gul-corr-tag">{directionLabel(link.direction)}</span>
            <span className="gul-corr-mono"><UntrustedText text={displayRef} /></span>
            <span className="gul-corr-tag">{reasonLabel(reason)}</span>
          </span>
        </li>;
      })}
    </ul>
  </section>;
}
