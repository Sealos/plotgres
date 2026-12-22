import {
  createContext,
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
  use,
  useId,
  useState,
} from "react";

import { cx } from "./cx";
import { Icon, type IconName } from "./Icon";
import styles from "./Menu.module.css";

const CloseMenu = createContext<() => void>(() => undefined);

export interface MenuTriggerProps {
  popoverTarget: string;
  "aria-haspopup": "menu";
  "aria-expanded": boolean;
  style: CSSProperties;
  onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => void;
}

interface MenuProps {
  label: string;
  /** Renders the button. Spread the props on it. */
  trigger: (props: MenuTriggerProps) => ReactNode;
  children: ReactNode;
}

/**
 * A menu of actions. The browser closes it on Escape and on a press outside, and
 * then returns the focus to the button.
 */
export function Menu({ label, trigger, children }: MenuProps) {
  const id = useId();
  const [open, setOpen] = useState(false);

  const menu = () => document.getElementById(id);
  const close = () => {
    menu()?.togglePopover(false);
  };
  const items = () => [...(menu()?.querySelectorAll<HTMLElement>('[role^="menuitem"]') ?? [])];

  function move(event: KeyboardEvent) {
    const all = items();
    const current = all.indexOf(document.activeElement as HTMLElement);
    let next: HTMLElement | undefined;
    if (event.key === "ArrowDown") {
      next = all[(current + 1) % all.length];
    } else if (event.key === "ArrowUp") {
      next = all.at(current <= 0 ? -1 : current - 1);
    } else if (event.key === "Home") {
      next = all[0];
    } else if (event.key === "End") {
      next = all.at(-1);
    } else if (event.key === "Tab") {
      close();
      return;
    } else if (/^\S$/.test(event.key) && !event.ctrlKey && !event.metaKey && !event.altKey) {
      const letter = event.key.toLowerCase();
      next = [...all.slice(current + 1), ...all.slice(0, current + 1)].find((item) =>
        item.textContent.trim().toLowerCase().startsWith(letter),
      );
    } else {
      return;
    }
    event.preventDefault();
    next?.focus();
  }

  return (
    <>
      {trigger({
        popoverTarget: id,
        "aria-haspopup": "menu",
        "aria-expanded": open,
        style: { anchorName: `--menu-${id}` },
        onKeyDown: (event) => {
          if (event.key === "ArrowDown" || event.key === "ArrowUp") {
            event.preventDefault();
            menu()?.togglePopover(true);
          }
        },
      })}
      <div
        id={id}
        role="menu"
        aria-label={label}
        popover="auto"
        className={styles.menu}
        style={{ positionAnchor: `--menu-${id}` }}
        onKeyDown={move}
        onToggle={(event) => {
          const isOpen = event.newState === "open";
          setOpen(isOpen);
          if (isOpen) {
            items()[0]?.focus();
          }
        }}
      >
        <CloseMenu value={close}>{children}</CloseMenu>
      </div>
    </>
  );
}

interface MenuItemProps {
  icon?: IconName;
  danger?: boolean;
  onSelect: () => void;
  children: ReactNode;
}

export function MenuItem({ icon, danger = false, onSelect, children }: MenuItemProps) {
  const close = use(CloseMenu);
  return (
    <button
      type="button"
      role="menuitem"
      tabIndex={-1}
      className={cx(styles.item, danger && styles.danger)}
      onClick={() => {
        close();
        onSelect();
      }}
    >
      {icon !== undefined && <Icon name={icon} />}
      {children}
    </button>
  );
}

/** One choice of several. The menu stays open, so that the effect can be compared. */
export function MenuChoice({
  checked,
  onSelect,
  children,
}: {
  checked: boolean;
  onSelect: () => void;
  children: ReactNode;
}) {
  return (
    <button
      type="button"
      role="menuitemradio"
      aria-checked={checked}
      tabIndex={-1}
      className={styles.item}
      onClick={onSelect}
    >
      <span className={styles.slot}>{checked && <Icon name="check" />}</span>
      {children}
    </button>
  );
}

export function MenuGroup({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={label} className={styles.group}>
      <div className={styles.heading} aria-hidden="true">
        {label}
      </div>
      {children}
    </div>
  );
}
