import {useRef, type KeyboardEvent} from "react";

export type SubTabItem<T extends string = string> = {
  id: T;
  label: string;
  count?: number | undefined;
  badge?: string | undefined;
  controls?: string | undefined;
  disabled?: boolean | undefined;
  tabId?: string | undefined;
};

export function nextSubTabIndex<T extends string>(
  items: readonly SubTabItem<T>[],
  currentIndex: number,
  key: string,
): number | undefined {
  const enabledIndices = items.map((item, idx) => (item.disabled ? -1 : idx)).filter(idx => idx >= 0);
  if (enabledIndices.length === 0) return undefined;
  if (key === "Home") return enabledIndices[0];
  if (key === "End") return enabledIndices[enabledIndices.length - 1];
  if (key !== "ArrowRight" && key !== "ArrowLeft") return undefined;

  const pos = enabledIndices.indexOf(currentIndex);
  if (pos < 0) return key === "ArrowRight" ? enabledIndices[0] : enabledIndices[enabledIndices.length - 1];
  const delta = key === "ArrowRight" ? 1 : -1;
  return enabledIndices[(pos + delta + enabledIndices.length) % enabledIndices.length];
}

/**
 * Accessible WAI-ARIA tablist with roving tabindex and ArrowLeft/ArrowRight/Home/End
 * keyboard navigation.
 */
export function SubTabs<T extends string>({
  items,
  activeId,
  onChange,
  label,
  className,
}: {
  items: readonly SubTabItem<T>[];
  activeId: T;
  onChange: (id: T) => void;
  label: string;
  className?: string | undefined;
}) {
  const refs = useRef<Record<string, HTMLButtonElement | null>>({});

  const firstEnabled = items.find(item => !item.disabled);
  const activeEnabled = items.find(item => item.id === activeId && !item.disabled);
  const focusableId = activeEnabled?.id ?? firstEnabled?.id;

  function handleKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const currentIndex = items.findIndex(item => item.id === activeId);
    const focusIndex = items.findIndex(item => item.id === focusableId);
    const baseIndex = currentIndex >= 0 ? currentIndex : focusIndex;
    const nextIndex = nextSubTabIndex(items, baseIndex, event.key);
    if (nextIndex === undefined) return;
    const target = items[nextIndex];
    if (!target) return;
    event.preventDefault();
    onChange(target.id);
    refs.current[target.id]?.focus();
  }

  const classes = ["gul-subtabs", "cockpit-subtabs", className].filter(Boolean).join(" ");
  return <div role="tablist" aria-label={label} className={classes} onKeyDown={handleKeyDown}>
    {items.map(item => {
      const selected = item.id === activeId;
      return <button
        key={item.id}
        ref={el => {refs.current[item.id] = el;}}
        id={item.tabId}
        type="button"
        role="tab"
        tabIndex={item.id === focusableId ? 0 : -1}
        aria-selected={selected}
        aria-controls={item.controls}
        disabled={item.disabled}
        onClick={() => onChange(item.id)}
      >
        <span>{item.label}</span>
        {item.count !== undefined && <span className="gul-subtabs__count tabular-nums"> ({item.count})</span>}
        {item.badge && <span className="gul-subtabs__badge">{item.badge}</span>}
      </button>;
    })}
  </div>;
}
