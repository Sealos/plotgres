import {
  createContext,
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
  use,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";

import { cx } from "./cx";
import { Icon, type IconName } from "./Icon";
import styles from "./Menu.module.css";
import { fit, placeBeside, setCorner } from "./placeBeside";

const CloseMenu = createContext<() => void>(() => undefined);

export interface MenuTriggerProps {
  popoverTarget: string;
  "aria-haspopup": "menu";
  "aria-expanded": boolean;
  style: CSSProperties;
  onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => void;
}

const itemsOf = (menu: HTMLElement | null) => [...(menu?.querySelectorAll<HTMLElement>('[role^="menuitem"]') ?? [])];

/** What the keys do in every menu. */
function moveInMenu(event: KeyboardEvent, menu: HTMLElement | null, close: () => void) {
  const all = itemsOf(menu);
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
  const move = (event: KeyboardEvent) => {
    moveInMenu(event, menu(), close);
  };
  useLayoutEffect(() => {
    const element = document.getElementById(id);
    const button = document.querySelector(`[popovertarget="${id}"]`);
    return open && element !== null && button !== null ? placeBeside(button, element, "below") : undefined;
  }, [open, id]);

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
            itemsOf(menu())[0]?.focus();
          }
        }}
      >
        <CloseMenu value={close}>{children}</CloseMenu>
      </div>
    </>
  );
}

interface MenuAtProps {
  label: string;
  /** Where somebody pressed, in the window. On a phone, the menu is at the lower edge. */
  at: { x: number; y: number };
  onClose: () => void;
  children: ReactNode;
}

/** A menu without a button, for what was pressed on a drawing. It opens at once, and the browser returns the focus. */
export function MenuAt({ label, at, onClose, children }: MenuAtProps) {
  const menu = useRef<HTMLDivElement>(null);
  const close = () => {
    menu.current?.togglePopover(false);
  };
  useEffect(() => {
    const element = menu.current;
    if (element === null) {
      return;
    }
    element.togglePopover(true);
    const place = () => {
      setCorner(element, {
        x: fit(at.x, element.offsetWidth, window.innerWidth),
        y: fit(at.y + 4, element.offsetHeight, window.innerHeight),
      });
    };
    place();
    // Its items can come later.
    const observer = new ResizeObserver(place);
    observer.observe(element);
    element.focus();
    return () => {
      observer.disconnect();
    };
  }, [at]);
  // Until there is an item, the menu itself has the focus.
  useEffect(() => {
    if (menu.current !== null && document.activeElement === menu.current) {
      itemsOf(menu.current)[0]?.focus();
    }
  });
  return (
    <div
      ref={menu}
      role="menu"
      aria-label={label}
      popover="auto"
      tabIndex={-1}
      className={cx(styles.menu, styles.at)}
      onKeyDown={(event) => {
        moveInMenu(event, menu.current, close);
      }}
      onToggle={(event) => {
        if (event.newState === "closed") {
          onClose();
        }
      }}
    >
      <CloseMenu value={close}>{children}</CloseMenu>
    </div>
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
