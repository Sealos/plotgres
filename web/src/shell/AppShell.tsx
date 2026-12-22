import { type ReactNode, useEffect, useState } from "react";
import { NavLink, useNavigate } from "react-router";

import { setTheme, type ThemeChoice, useThemeChoice } from "../theme/theme";
import { cx, Icon, IconButton, Menu, MenuChoice, MenuGroup, MenuItem, Tooltip } from "../ui";
import styles from "./AppShell.module.css";
import { Logo } from "./Logo";
import { type NavigationItem, navigationFor, roleNames, type User } from "./navigation";
import { useShortcuts } from "./shortcuts";

export interface CreateAction {
  label: string;
  onSelect: () => void;
}

interface AppShellProps {
  user: User;
  /** What the user may create. The button is absent if this is empty. */
  create: readonly CreateAction[];
  /**
   * "workspace" gives a screen all of the width and exactly the height of the window,
   * without margins, for panes that scroll by themselves. The navigation stays narrow.
   */
  layout?: "page" | "workspace";
  /** The line above everything, with what is open. Not on phones. */
  strip?: ReactNode;
  /** The column beside the page. Not on phones. */
  side?: ReactNode;
  /** Opens the search for everything, which phones have in their header. */
  onGoTo?: () => void;
  onShowShortcuts?: () => void;
  onOpenAccount: () => void;
  onSignOut: () => void;
  children: ReactNode;
}

/** How long G waits for the letter of a page. */
const patience = 2000;

/** After G, the next key leads to a page. Returns whether it waits for one. */
function useGoing(items: readonly NavigationItem[]): boolean {
  const navigate = useNavigate();
  const [going, setGoing] = useState(false);
  useShortcuts({ g: () => { setGoing(true); } });
  useEffect(() => {
    if (!going) {
      return;
    }
    const stop = () => { setGoing(false); };
    const onKeyDown = (event: KeyboardEvent) => {
      const item = items.find(({ letter }) => letter === event.key.toUpperCase());
      stop();
      if (item !== undefined && !event.metaKey && !event.ctrlKey) {
        // The letter means something else to the page.
        event.preventDefault();
        event.stopImmediatePropagation();
        void navigate(item.path);
      }
    };
    const timer = window.setTimeout(stop, patience);
    document.addEventListener("keydown", onKeyDown, { capture: true });
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("keydown", onKeyDown, { capture: true });
    };
  }, [going, items, navigate]);
  return going;
}

/**
 * The frame of every signed-in screen: a rail of icons at the side, what is open above, and
 * a column with everything of the same kind. Phones have the navigation at the bottom.
 */
export function AppShell({
  user,
  create,
  layout = "page",
  strip,
  side,
  onGoTo,
  onShowShortcuts,
  onOpenAccount,
  onSignOut,
  children,
}: AppShellProps) {
  const [items, setItems] = useState(() => navigationFor(user.role));
  const [role, setRole] = useState(user.role);
  if (role !== user.role) {
    setRole(user.role);
    setItems(navigationFor(user.role));
  }
  const going = useGoing(items);
  return (
    <div className={styles.shell} data-layout={layout} data-side={side !== undefined || undefined}>
      <a href="#content" className={styles.skip}>
        Skip to content
      </a>
      <div className={styles.rail}>
        <header className={styles.header}>
          <NavLink to="/" className={cx(styles.home)}>
            <Logo />
          </NavLink>
        </header>
        {create.length > 0 && (
          <div className={cx(styles.tools, styles.create)}>
            <Menu
              label="Create"
              trigger={(props) => (
                <IconButton {...props} data-create icon="plus" label="Create" keys="C" />
              )}
            >
              {create.map(({ label, onSelect }) => (
                <MenuItem key={label} onSelect={onSelect}>
                  {label}
                </MenuItem>
              ))}
            </Menu>
          </div>
        )}
        <nav aria-label="Main" className={styles.navigation} data-going={going || undefined}>
          <ul>
            {items.map(({ label, path, icon, letter }) => (
              <li key={path}>
                <Tooltip text={label} keys={`G ${letter}`} side="right" repeatsLabel>
                  {() => (
                    <NavLink to={path} className={cx(styles.item)}>
                      <Icon name={icon} size={18} />
                      <span className={styles.label}>{label}</span>
                      <kbd aria-hidden="true" className={styles.letter}>{letter}</kbd>
                    </NavLink>
                  )}
                </Tooltip>
              </li>
            ))}
          </ul>
        </nav>
        <div className={styles.tools}>
          {onGoTo !== undefined && <IconButton icon="search" label="Go to" className={cx(styles.phoneOnly)} onClick={onGoTo} />}
          {onShowShortcuts !== undefined && (
            <IconButton icon="keyboard" label="Keyboard" keys="?" className={cx(styles.wideOnly)} onClick={onShowShortcuts} />
          )}
          <UserMenu user={user} onOpenAccount={onOpenAccount} onSignOut={onSignOut} />
        </div>
      </div>
      {strip !== undefined && <div className={styles.strip}>{strip}</div>}
      {side !== undefined && <aside className={styles.side}>{side}</aside>}
      <main id="content" tabIndex={-1} className={styles.content}>
        {children}
      </main>
    </div>
  );
}

const initialsOf = (name: string) => name.split(/\s+/).slice(0, 2).map((word) => Array.from(word)[0]?.toUpperCase()).join("");

const themes: readonly { value: ThemeChoice; label: string }[] = [
  { value: "system", label: "Same as system" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
];

function UserMenu({ user, onOpenAccount, onSignOut }: Pick<AppShellProps, "user" | "onOpenAccount" | "onSignOut">) {
  const choice = useThemeChoice();
  return (
    <Menu
      label="Account"
      trigger={(props) => (
        <button {...props} type="button" className={styles.account}>
          <span aria-hidden="true" className={styles.initials}>{initialsOf(user.name)}</span>
          <span className="visually-hidden">
            Account: {user.name}
          </span>
        </button>
      )}
    >
      <div className={styles.identity}>
        <strong>{user.name}</strong>
        <span>{user.email}</span>
        <span>{roleNames[user.role]}</span>
      </div>
      <MenuGroup label="Theme">
        {themes.map(({ value, label }) => (
          <MenuChoice
            key={value}
            checked={choice === value}
            onSelect={() => {
              setTheme(value);
            }}
          >
            {label}
          </MenuChoice>
        ))}
      </MenuGroup>
      <MenuItem onSelect={onOpenAccount}>Your account</MenuItem>
      <MenuItem onSelect={onSignOut}>Sign out</MenuItem>
    </Menu>
  );
}

interface PageHeaderProps {
  title: string;
  description?: string;
  /** Between the title and the buttons, such as a search. */
  children?: ReactNode;
  /** Buttons for the page as a whole. */
  actions?: ReactNode;
}

/** The bar of a page, which stays while the page scrolls. */
export function PageHeader({ title, description, children, actions }: PageHeaderProps) {
  return (
    <header className={styles.pageHeader}>
      <div className={styles.pageTitle}>
        <h1>{title}</h1>
        {description !== undefined && <p title={description}>{description}</p>}
      </div>
      {children}
      {actions !== undefined && <div className={styles.pageActions}>{actions}</div>}
    </header>
  );
}
