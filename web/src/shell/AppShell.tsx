import type { ReactNode } from "react";
import { NavLink } from "react-router";

import { inDemo } from "../demo";
import { setTheme, type ThemeChoice, useThemeChoice } from "../theme/theme";
import { Button, cx, Icon, Menu, MenuChoice, MenuGroup, MenuItem } from "../ui";
import styles from "./AppShell.module.css";
import { Logo } from "./Logo";
import { navigationFor, roleNames, type User } from "./navigation";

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
  onOpenAccount: () => void;
  onSignOut: () => void;
  children: ReactNode;
}

/**
 * The frame of every signed-in screen. Its navigation is drawn as a chart axis:
 * vertical beside the content, horizontal at the bottom of phones. The current
 * screen has the accent and a long tick, which does not depend on colour.
 */
export function AppShell({
  user,
  create,
  layout = "page",
  onOpenAccount,
  onSignOut,
  children,
}: AppShellProps) {
  return (
    <div className={styles.shell} data-layout={layout}>
      <a href="#content" className={styles.skip}>
        Skip to content
      </a>
      <header className={styles.header}>
        <NavLink to="/" className={cx(styles.home)}>
          <Logo />
        </NavLink>
      </header>
      {create.length > 0 && (
        <div className={styles.create}>
          <Menu
            label="Create"
            trigger={(props) => (
              <Button {...props} variant="primary" icon="plus">
                Create
              </Button>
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
      <nav aria-label="Main" className={styles.navigation}>
        <ul>
          {navigationFor(user.role).map(({ label, path, icon }) => (
            <li key={path}>
              <NavLink to={path} className={cx(styles.item)}>
                <Icon name={icon} size={18} />
                <span>{label}</span>
              </NavLink>
            </li>
          ))}
        </ul>
      </nav>
      <div className={styles.user}>
        <UserMenu user={user} onOpenAccount={onOpenAccount} onSignOut={onSignOut} />
      </div>
      <main id="content" tabIndex={-1} className={styles.content}>
        {children}
      </main>
    </div>
  );
}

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
          <Icon name="user" size={18} />
          <span className={styles.name}>
            <span className="visually-hidden">Account: </span>
            {user.name}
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
      {!inDemo && <MenuItem onSelect={onSignOut}>Sign out</MenuItem>}
    </Menu>
  );
}

interface PageHeaderProps {
  title: string;
  description?: string;
  /** Buttons for the page as a whole. */
  actions?: ReactNode;
}

export function PageHeader({ title, description, actions }: PageHeaderProps) {
  return (
    <header className={styles.pageHeader}>
      <div>
        <h1>{title}</h1>
        {description !== undefined && <p>{description}</p>}
      </div>
      {actions !== undefined && <div className={styles.pageActions}>{actions}</div>}
    </header>
  );
}
