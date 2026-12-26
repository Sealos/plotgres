import { type KeyboardEvent, type ReactNode, useId, useRef } from "react";

import { cx } from "./cx";
import styles from "./Tabs.module.css";

export interface Tab<Id extends string> {
  id: Id;
  label: string;
  content: ReactNode;
}

interface TabsProps<Id extends string> {
  label: string;
  tabs: readonly Tab<Id>[];
  selected: Id;
  onSelect: (id: Id) => void;
  /** Takes the height of the container, for a panel that scrolls by itself. */
  fill?: boolean;
  /** Shown in the line of the tabs, at its end. */
  aside?: ReactNode;
  /** Shown before it, or in a line of its own where there is little room. */
  note?: ReactNode;
}

/** Arrow keys, Home and End move between tabs. Only the selected panel is mounted. */
export function Tabs<Id extends string>({ label, tabs, selected, onSelect, fill = false, aside, note }: TabsProps<Id>) {
  const prefix = useId();
  const list = useRef<HTMLDivElement>(null);

  function onKeyDown(event: KeyboardEvent) {
    const current = tabs.findIndex((tab) => tab.id === selected);
    const next = {
      ArrowRight: tabs[(current + 1) % tabs.length],
      ArrowLeft: tabs.at(current - 1),
      Home: tabs[0],
      End: tabs.at(-1),
    }[event.key];
    if (next !== undefined) {
      event.preventDefault();
      onSelect(next.id);
      list.current?.querySelector<HTMLElement>(`[data-tab="${CSS.escape(next.id)}"]`)?.focus();
    }
  }

  return (
    <div className={cx(fill && styles.fill)}>
      <div className={styles.bar}>
        <div ref={list} role="tablist" aria-label={label} className={styles.tabs} onKeyDown={onKeyDown}>
          {tabs.map((tab) => (
            <button
              key={tab.id}
              type="button"
              role="tab"
              id={`${prefix}-tab-${tab.id}`}
              data-tab={tab.id}
              aria-selected={tab.id === selected}
              aria-controls={tab.id === selected ? `${prefix}-panel-${tab.id}` : undefined}
              tabIndex={tab.id === selected ? 0 : -1}
              className={styles.tab}
              onClick={() => {
                onSelect(tab.id);
              }}
            >
              {tab.label}
            </button>
          ))}
        </div>
        {note !== undefined && <div className={styles.note}>{note}</div>}
        {aside !== undefined && <div className={styles.aside}>{aside}</div>}
      </div>
      {tabs.map(
        (tab) =>
          tab.id === selected && (
            <div
              key={tab.id}
              role="tabpanel"
              id={`${prefix}-panel-${tab.id}`}
              aria-labelledby={`${prefix}-tab-${tab.id}`}
              tabIndex={0}
              className={styles.panel}
            >
              {tab.content}
            </div>
          ),
      )}
    </div>
  );
}
