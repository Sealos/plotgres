import { type ReactNode, useEffect, useRef } from "react";

import { Tabs } from "../ui";
import styles from "./DashboardTabs.module.css";

interface DashboardTabsProps {
  tabs: readonly { key: string; name: string }[];
  selected: string;
  onSelect: (key: string) => void;
  /** Beside the names, such as what can be done with a tab. */
  aside?: ReactNode;
  /** What is on the selected one. */
  children: ReactNode;
}

/** The tabs of a dashboard, also for people with a public link. */
export function DashboardTabs({ tabs, selected, onSelect, aside, children }: DashboardTabsProps) {
  const element = useRef<HTMLDivElement>(null);
  useEffect(() => {
    // On a phone it can be out of sight. Only the line of names moves, and not the page.
    const tab = element.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]');
    const list = tab?.parentElement;
    if (tab != null && list != null) {
      list.scrollLeft = Math.min(
        tab.offsetLeft - list.offsetLeft,
        Math.max(list.scrollLeft, tab.offsetLeft - list.offsetLeft + tab.offsetWidth - list.clientWidth),
      );
    }
  }, [selected]);
  return (
    <div ref={element} className={styles.tabs}>
      <Tabs
        label="Tabs of the dashboard"
        tabs={tabs.map(({ key, name }) => ({ id: key, label: name, content: children }))}
        selected={selected}
        onSelect={onSelect}
        aside={aside}
      />
    </div>
  );
}
