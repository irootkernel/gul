import {useId} from "react";
import {workflowsCopy} from "../i18n/ko";
import {UntrustedText} from "../untrusted-text";

export type WorkspacePickerItem = {
  workspaceId: string;
  displayName?: string | undefined;
  hidden?: boolean | undefined;
};

export function WorkspacePicker({
  workspaces,
  value,
  onChange,
  label = workflowsCopy.workspace,
  placeholder = workflowsCopy.chooseWorkspace,
  allOptionLabel,
  disabled = false,
  id: explicitId,
  compact = false,
  className,
}: {
  workspaces: readonly WorkspacePickerItem[];
  value: string;
  onChange: (workspaceId: string) => void;
  label?: string | undefined;
  placeholder?: string | undefined;
  allOptionLabel?: string | undefined;
  disabled?: boolean | undefined;
  id?: string | undefined;
  compact?: boolean | undefined;
  className?: string | undefined;
}) {
  const generatedId = useId();
  const selectId = explicitId ?? generatedId;
  const visible = workspaces.filter(ws => !ws.hidden);
  const classes = ["gul-workspace-picker", compact ? "gul-workspace-picker--compact" : "", className].filter(Boolean).join(" ");
  return <div className={classes}>
    <label className="gul-picker-label" htmlFor={selectId}>{label}</label>
    <select
      id={selectId}
      className="gul-picker-select"
      value={value}
      disabled={disabled || visible.length === 0 && !allOptionLabel}
      onChange={event => onChange(event.target.value)}
    >
      {allOptionLabel !== undefined
        ? <option value="">{allOptionLabel}</option>
        : <option value="" disabled>{placeholder}</option>}
      {visible.map(ws => <option key={ws.workspaceId} value={ws.workspaceId}>
        <UntrustedText plain text={ws.displayName || ws.workspaceId} />
      </option>)}
    </select>
  </div>;
}
