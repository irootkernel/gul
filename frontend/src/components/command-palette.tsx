import {useCallback, useEffect, useId, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type RefObject} from "react";
import {shellCopy} from "../i18n/ko";
import {useModalDialog} from "./modal-focus";

export type CommandPaletteItem = {
  id: string;
  label: string;
  group: string;
  badge?: string | undefined;
  keywords?: string | undefined;
  active?: boolean | undefined;
  onSelect: () => void;
};

export function filterCommandItems(items: readonly CommandPaletteItem[], rawQuery: string): CommandPaletteItem[] {
  const query = rawQuery.trim().toLowerCase();
  if (!query) return [...items];
  return items.filter(item => {
    const haystack = `${item.label} ${item.group} ${item.badge ?? ""} ${item.keywords ?? ""}`.toLowerCase();
    return haystack.includes(query);
  });
}

export function stepCommandIndex(length: number, current: number, key: string): number | undefined {
  if (length <= 0) return undefined;
  if (key === "ArrowDown") return (current + 1) % length;
  if (key === "ArrowUp") return (current - 1 + length) % length;
  if (key === "Home") return 0;
  if (key === "End") return length - 1;
  return undefined;
}

export function CommandPalette({
  open,
  items,
  onClose,
  openerRef,
}: {
  open: boolean;
  items: readonly CommandPaletteItem[];
  onClose: (restoreFocus?: boolean) => void;
  openerRef?: RefObject<HTMLElement | null> | undefined;
}) {
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);
  const dialogRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const optionRefs = useRef(new Map<string, HTMLButtonElement | null>());
  const scrollIntoViewRef = useRef(false);
  const savedFocusRef = useRef<HTMLElement | null>(null);
  const restorePendingRef = useRef(false);
  const wasOpenRef = useRef(false);
  const titleId = useId();
  const listboxId = useId();

  const filtered = useMemo(() => filterCommandItems(items, query), [items, query]);

  useEffect(() => {
    if (open) {
      wasOpenRef.current = true;
      restorePendingRef.current = false;
      const active = typeof document !== "undefined" ? document.activeElement : null;
      savedFocusRef.current = openerRef?.current
        ?? (active && typeof (active as HTMLElement).focus === "function" ? active as HTMLElement : null);
      scrollIntoViewRef.current = false;
      setQuery("");
      setActiveIndex(0);
      return;
    }
    if (wasOpenRef.current) {
      wasOpenRef.current = false;
      if (restorePendingRef.current) {
        restorePendingRef.current = false;
        const target = openerRef?.current ?? savedFocusRef.current;
        target?.focus?.();
      }
    }
  }, [open, openerRef]);

  useEffect(() => {
    if (activeIndex >= filtered.length) {
      setActiveIndex(filtered.length > 0 ? filtered.length - 1 : 0);
    }
  }, [filtered.length, activeIndex]);

  useEffect(() => {
    if (!open) return;
    if (activeIndex === 0 && listRef.current) {
      listRef.current.scrollTop = 0;
    }
    if (!scrollIntoViewRef.current) return;
    scrollIntoViewRef.current = false;
    const current = filtered[activeIndex];
    if (!current) return;
    optionRefs.current.get(current.id)?.scrollIntoView?.({block: "nearest"});
  }, [open, activeIndex, query, filtered]);

  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  const closeWithFocusRestore = useCallback(() => {
    restorePendingRef.current = !openerRef;
    onCloseRef.current(true);
  }, [openerRef]);

  useModalDialog({
    open,
    containerRef: dialogRef,
    initialFocusRef: inputRef,
    onEscape: closeWithFocusRestore,
  });

  function selectItem(item: CommandPaletteItem) {
    onClose(false);
    item.onSelect();
  }

  function handleKeyDown(event: ReactKeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing || event.keyCode === 229) return;
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      closeWithFocusRestore();
      return;
    }
    const stepped = stepCommandIndex(filtered.length, activeIndex, event.key);
    if (stepped !== undefined) {
      event.preventDefault();
      scrollIntoViewRef.current = true;
      setActiveIndex(stepped);
      return;
    }
    if (event.key === "Enter") {
      const target = filtered[activeIndex];
      if (!target) return;
      event.preventDefault();
      selectItem(target);
    }
  }

  if (!open) return null;

  const activeItem = filtered[activeIndex];
  const activeOptionId = activeItem ? `${listboxId}-${activeItem.id}` : undefined;

  return <div
    className="gul-modal-backdrop"
    role="presentation"
    onClick={event => {
      if (event.target === event.currentTarget) closeWithFocusRestore();
    }}
  >
    <div
      ref={dialogRef}
      tabIndex={-1}
      className="gul-cmdk"
      role="dialog"
      aria-modal="true"
      aria-labelledby={titleId}
    >
      <div className="gul-cmdk__header">
        <h2 id={titleId} className="gul-cmdk__title">{shellCopy.commandTitle}</h2>
        <button type="button" className="gul-cmdk__close" onClick={closeWithFocusRestore}>
          {shellCopy.commandClose}
        </button>
      </div>
      <div className="gul-cmdk__search">
        <input
          ref={inputRef}
          type="search"
          role="combobox"
          aria-autocomplete="list"
          aria-expanded="true"
          aria-controls={listboxId}
          aria-activedescendant={activeOptionId}
          aria-label={shellCopy.commandTitle}
          placeholder={shellCopy.commandPlaceholder}
          value={query}
          onChange={event => {
            scrollIntoViewRef.current = true;
            if (listRef.current) listRef.current.scrollTop = 0;
            setQuery(event.target.value);
            setActiveIndex(0);
          }}
          onKeyDown={handleKeyDown}
        />
      </div>
      <div ref={listRef} id={listboxId} role="listbox" aria-label={shellCopy.commandResultsLabel} className="gul-cmdk__list">
        {filtered.length === 0 ? (
          <p className="gul-cmdk__empty" role="status">{shellCopy.commandEmpty}</p>
        ) : filtered.map((item, idx) => {
          const selected = idx === activeIndex;
          return <button
            key={item.id}
            ref={el => {
              if (el) optionRefs.current.set(item.id, el);
              else optionRefs.current.delete(item.id);
            }}
            id={`${listboxId}-${item.id}`}
            type="button"
            role="option"
            aria-selected={selected}
            className={`gul-cmdk__option ${selected ? "gul-cmdk__option--active" : ""}`}
            onMouseEnter={() => setActiveIndex(idx)}
            onClick={() => selectItem(item)}
          >
            <span className="gul-cmdk__option-main">
              <span className="gul-cmdk__option-label">{item.label}</span>
              {item.badge && <span className="gul-cmdk__option-badge">{item.badge}</span>}
            </span>
            <span className="gul-cmdk__option-group">{item.group}</span>
          </button>;
        })}
      </div>
    </div>
  </div>;
}
