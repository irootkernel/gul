import {useId, type ReactNode} from "react";
import {workflowsCopy} from "../i18n/ko";
import {UntrustedText} from "../untrusted-text";

export type WorktreePickerItem = {
  ref: string;
  branch?: string | undefined;
  head?: string | undefined;
  primary?: boolean | undefined;
  detached?: boolean | undefined;
};

export function worktreeDisplayName(row: WorktreePickerItem): string {
  return row.branch || (row.head ? row.head.slice(0, 12) : "") || workflowsCopy.unnamed;
}

export function WorktreePicker({
  worktrees,
  selected,
  onSelect,
  label = workflowsCopy.worktrees,
  mode = "list",
  disabled = false,
  renderStatus,
  hasPrevious = false,
  hasNext = false,
  onPrevious,
  onNext,
  className,
}: {
  worktrees: readonly WorktreePickerItem[];
  selected: string;
  onSelect: (ref: string) => void;
  label?: string | undefined;
  mode?: "list" | "select" | undefined;
  disabled?: boolean | undefined;
  renderStatus?: ((row: WorktreePickerItem) => ReactNode) | undefined;
  hasPrevious?: boolean | undefined;
  hasNext?: boolean | undefined;
  onPrevious?: (() => void) | undefined;
  onNext?: (() => void) | undefined;
  className?: string | undefined;
}) {
  const selectId = useId();
  const classes = ["gul-worktree-picker", className].filter(Boolean).join(" ");

  if (mode === "select") {
    return <div className={classes}>
      <label className="gul-picker-label" htmlFor={selectId}>{label}</label>
      <select
        id={selectId}
        className="gul-picker-select"
        value={selected}
        disabled={disabled || worktrees.length === 0}
        onChange={event => onSelect(event.target.value)}
      >
        {worktrees.length === 0 && <option value="" disabled>{workflowsCopy.none}</option>}
        {worktrees.map(row => <option key={row.ref} value={row.ref}>
          <UntrustedText plain text={worktreeDisplayName(row)} />
          {row.primary ? ` (${workflowsCopy.primary})` : ""}
          {row.detached ? ` (${workflowsCopy.detached})` : ""}
        </option>)}
      </select>
    </div>;
  }

  return <section className={classes} aria-label={label}>
    <ul className="gul-worktree-picker__list" aria-label={label}>
      {worktrees.map(row => {
        const isSelected = row.ref === selected;
        return <li key={row.ref} className="gul-worktree-picker__item">
          <button
            type="button"
            className="gul-worktree-picker__btn"
            aria-pressed={isSelected}
            disabled={disabled}
            onClick={() => onSelect(row.ref)}
          >
            <strong className="gul-worktree-picker__name">
              <UntrustedText text={worktreeDisplayName(row)} />
            </strong>
            <span className="gul-worktree-picker__badges">
              {row.primary && <span className="gul-badge">{workflowsCopy.primary}</span>}
              {row.detached && <span className="gul-badge">{workflowsCopy.detached}</span>}
            </span>
          </button>
          {renderStatus && <div className="gul-worktree-picker__status">{renderStatus(row)}</div>}
        </li>;
      })}
    </ul>
    {(hasPrevious || hasNext) && <div className="gul-worktree-picker__pager">
      <button type="button" disabled={disabled || !hasPrevious} onClick={onPrevious}>{workflowsCopy.previousPage}</button>
      <button type="button" disabled={disabled || !hasNext} onClick={onNext}>{workflowsCopy.nextPage}</button>
    </div>}
  </section>;
}
