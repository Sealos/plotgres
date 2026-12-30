import { type ReactNode, useEffect, useMemo, useState } from "react";
import { createPortal } from "react-dom";
import { NavLink, useLocation, useNavigate } from "react-router";

import { demoPeople, inDemo } from "../demo";
import { setTheme, themeChoices, useThemeChoice } from "../theme/theme";
import { cx, Icon, IconButton, Menu, MenuChoice, MenuGroup, MenuItem, Tooltip, useWide, useWidest } from "../ui";
import styles from "./AppShell.module.css";
import { useRailWords } from "./railWords";
import { type Frame, FrameContext, useFrame } from "./frame";
import { Logo } from "./Logo";
import { type NavigationItem, letterOf, navigationFor, roleNames, type User } from "./navigation";
import { isTyping, useShortcuts } from "./shortcuts";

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
   * "screen" shows nothing but the page.
   */
  layout?: "page" | "workspace" | "screen";
  /** The line above the page, with what is open. Pages put their buttons at its end. */
  strip?: (places: Pick<Frame, "title"> & { startRef: (element: HTMLElement | null) => void }) => ReactNode;
  /** The column beside the page. Not on phones. */
  side?: ReactNode;
  /** Opens the search for everything. */
  onGoTo?: () => void;
  onShowShortcuts?: () => void;
  onOpenAccount: () => void;
  /** Where people choose their colours. */
  onOpenThemes?: (() => void) | undefined;
  onSignOut: () => void;
  /** Lets a visitor of the demo look as somebody else. */
  onSeeAs?: ((email: string) => void) | undefined;
  children: ReactNode;
}

/** How long G waits for the letter of a page. */
const patience = 2000;

/** After G, the next key leads to a page. Returns whether it waits for one. */
function useGoing(items: readonly NavigationItem[]): boolean {
  const navigate = useNavigate();
  const [going, setGoing] = useState(false);
  useShortcuts({
    g: () => {
      setGoing(true);
    },
  });
  useEffect(() => {
    if (!going) {
      return;
    }
    const stop = () => {
      setGoing(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (isTyping(event)) {
        stop();
        return;
      }
      const item = items.find((other) => letterOf(other) === event.key.toUpperCase());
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
  onOpenThemes,
  onSignOut,
  onSeeAs,
  children,
}: AppShellProps) {
  const isLooking = user.look !== undefined;
  const items = useMemo(() => navigationFor(user.role, isLooking), [user.role, isLooking]);
  const going = useGoing(items);
  const wide = useWide();
  const widest = useWidest();
  const [hasWords, setWords] = useRailWords(user.id ?? "", widest);
  const [start, setStart] = useState<HTMLElement | null>(null);
  const [end, setEnd] = useState<HTMLElement | null>(null);
  const [column, setColumn] = useState<HTMLElement | null>(null);
  const [title, setTitle] = useState<string>();
  const frame = useMemo(() => ({ start, end, side: column, title, setTitle }), [start, end, column, title]);
  const hasBar = strip !== undefined;
  const createItems = create.map(({ label, onSelect }) => (
    <MenuItem key={label} onSelect={onSelect}>
      {label}
    </MenuItem>
  ));
  return (
    <FrameContext value={hasBar ? frame : undefined}>
      <div className={styles.shell} data-layout={layout} data-words={hasWords || undefined}>
        <a href="#content" className={styles.skip}>
          Skip to content
        </a>
        {wide ? (
          <div className={styles.rail} data-hints-beside>
            <header className={styles.header}>
              <NavLink to="/" className={cx(styles.home)}>
                <Logo />
              </NavLink>
            </header>
            {onGoTo !== undefined && (
              <IconButton
                icon="search"
                label="Go to"
                keys="Mod+K"
                side="right"
                className={cx(styles.tool)}
                onClick={onGoTo}
              />
            )}
            {create.length > 0 && (
              <Menu
                label="Create"
                trigger={(props) => (
                  <IconButton
                    {...props}
                    data-create
                    icon="plus"
                    label="Create"
                    keys="C"
                    side="right"
                    className={cx(styles.tool)}
                  />
                )}
              >
                {createItems}
              </Menu>
            )}
            <nav aria-label="Main" className={styles.navigation} data-going={going || undefined}>
              <ul>
                {items.map((item) => (
                  <li key={item.path}>
                    <Tooltip text={item.label} keys={`G ${letterOf(item)}`} side="right" repeatsLabel>
                      {() => (
                        <NavLink to={item.path} className={cx(styles.item)}>
                          <Icon name={item.icon} size={18} />
                          <span className={hasWords ? styles.word : "visually-hidden"}>{item.label}</span>
                          <span data-letter={letterOf(item)} className={styles.letter} />
                        </NavLink>
                      )}
                    </Tooltip>
                  </li>
                ))}
              </ul>
            </nav>
            <IconButton
              icon="panel"
              label={hasWords ? "Collapse sidebar" : "Expand sidebar"}
              side="right"
              className={cx(styles.tool)}
              onClick={() => {
                setWords(!hasWords);
              }}
            />
            {onShowShortcuts !== undefined && (
              <IconButton
                icon="keyboard"
                label="Keyboard"
                keys="?"
                side="right"
                className={cx(styles.tool)}
                onClick={onShowShortcuts}
              />
            )}
            <Menu
              label="Account"
              trigger={(props) => (
                <button {...props} type="button" className={styles.account}>
                  <span aria-hidden="true" className={styles.initials}>
                    {initialsOf(user.name)}
                  </span>
                  <span className="visually-hidden">Account: {user.name}</span>
                  {hasWords && (
                    <span aria-hidden="true" className={styles.word}>
                      {user.name}
                    </span>
                  )}
                </button>
              )}
            >
              <AccountItems
                user={user}
                onOpenAccount={onOpenAccount}
                onOpenThemes={onOpenThemes}
                onSignOut={onSignOut}
                onSeeAs={onSeeAs}
              />
            </Menu>
          </div>
        ) : (
          <PhoneBar items={items} onGoTo={onGoTo} create={createItems}>
            {onShowShortcuts !== undefined && (
              <MenuItem icon="keyboard" onSelect={onShowShortcuts}>
                Keyboard
              </MenuItem>
            )}
            <AccountItems
              user={user}
              onOpenAccount={onOpenAccount}
              onOpenThemes={onOpenThemes}
              onSignOut={onSignOut}
              onSeeAs={onSeeAs}
            />
          </PhoneBar>
        )}
        {side !== undefined && (
          <aside aria-label="List" className={styles.side}>
            {side}
          </aside>
        )}
        {side === undefined && layout === "workspace" && hasBar && (
          <div ref={setColumn} className={styles.side} data-slot />
        )}
        {/* The line above the page is a part of it: it has its title and its buttons. */}
        <main className={styles.main}>
          {hasBar && (
            <div className={styles.bar}>
              {strip({ title, startRef: setStart })}
              <div ref={setEnd} id="content" tabIndex={-1} className={styles.end} />
            </div>
          )}
          <div {...(hasBar ? {} : { id: "content", tabIndex: -1 })} className={styles.content}>
            {children}
          </div>
        </main>
      </div>
    </FrameContext>
  );
}

/** What fits the bar of a phone. The other pages are behind its last button. */
const inPhoneBar = 2;

/** The navigation of phones, below the page, where a thumb reaches it. */
function PhoneBar({
  items,
  create,
  onGoTo,
  children,
}: {
  items: readonly NavigationItem[];
  create: readonly ReactNode[];
  onGoTo: AppShellProps["onGoTo"];
  /** About the account, at the end of the last menu. */
  children: ReactNode;
}) {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const [shown, others] = [items.slice(0, inPhoneBar), items.slice(inPhoneBar)];
  const isElsewhere = !shown.some(({ path }) => pathname.startsWith(path));
  return (
    <nav aria-label="Main" className={styles.phone}>
      {shown.map(({ label, path, icon }) => (
        <NavLink key={path} to={path} className={cx(styles.place)}>
          <Icon name={icon} size={20} />
          {label}
        </NavLink>
      ))}
      {create.length > 0 && (
        <Menu
          label="Create"
          trigger={(props) => (
            <button {...props} type="button" data-create className={styles.place}>
              <Icon name="plus" size={20} />
              Create
            </button>
          )}
        >
          {create}
        </Menu>
      )}
      {onGoTo !== undefined && (
        <button type="button" className={styles.place} onClick={onGoTo}>
          <Icon name="search" size={20} />
          Go to
        </button>
      )}
      <Menu
        label="More"
        trigger={(props) => (
          <button {...props} type="button" data-current={isElsewhere || undefined} className={styles.place}>
            <Icon name="more" size={20} />
            More
          </button>
        )}
      >
        {others.map(({ label, path, icon }) => (
          <MenuItem
            key={path}
            icon={icon}
            onSelect={() => {
              void navigate(path);
            }}
          >
            {label}
          </MenuItem>
        ))}
        {children}
      </Menu>
    </nav>
  );
}

const initialsOf = (name: string) =>
  name
    .split(/\s+/)
    .slice(0, 2)
    .map((word) => Array.from(word)[0]?.toUpperCase())
    .join("");

/** Who is signed in, and what they can change about that. */
function AccountItems({
  user,
  onOpenAccount,
  onOpenThemes,
  onSignOut,
  onSeeAs,
}: Pick<AppShellProps, "user" | "onOpenAccount" | "onOpenThemes" | "onSignOut" | "onSeeAs">) {
  const choice = useThemeChoice();
  return (
    <>
      <div className={styles.identity}>
        <strong>{user.name}</strong>
        <span>{user.email}</span>
        <span>{roleNames[user.look?.role ?? user.role]}</span>
      </div>
      <MenuGroup label="Theme">
        {themeChoices.map(({ value, label }) => (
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
      {onSeeAs !== undefined &&
        user.look === undefined &&
        demoPeople.map(({ name, email }) => (
          <MenuItem
            key={email}
            onSelect={() => {
              onSeeAs(email);
            }}
          >
            See as {name}
          </MenuItem>
        ))}
      {onOpenThemes !== undefined && user.look === undefined && (
        <MenuItem onSelect={onOpenThemes}>Colour themes</MenuItem>
      )}
      {user.look === undefined && <MenuItem onSelect={onOpenAccount}>Your account</MenuItem>}
      {!inDemo && <MenuItem onSelect={onSignOut}>Sign out</MenuItem>}
    </>
  );
}

interface PageHeaderProps {
  title: string;
  description?: string;
  /** Such as when the page was updated. */
  status?: ReactNode;
  /** Before the buttons, such as a search. */
  children?: ReactNode;
  /** Buttons for the page as a whole. */
  actions?: ReactNode;
  /** Whether the buttons are small enough to stand beside the title on a phone. */
  compact?: boolean;
}

/**
 * The title and the buttons of a page. In the shell they are in the line of tabs, where the tab is
 * the title, and only the description is on the page.
 */
export function PageHeader({ title, description, status, children, actions, compact = false }: PageHeaderProps) {
  const frame = useFrame(title);
  const wide = useWide();
  if (frame === undefined) {
    return (
      <header className={styles.pageHeader}>
        <div className={styles.pageTitle}>
          <h1>{title}</h1>
          {description !== undefined && <p title={description}>{description}</p>}
        </div>
        {status}
        {children}
        {actions !== undefined && <div className={styles.pageActions}>{actions}</div>}
      </header>
    );
  }
  const inBar = wide || compact;
  return (
    <>
      {frame.end !== null &&
        createPortal(
          <>
            <div className={styles.barTitle}>
              <h1>{title}</h1>
              {status}
            </div>
            {inBar && children}
            {inBar && actions !== undefined && <div className={styles.pageActions}>{actions}</div>}
          </>,
          frame.end,
        )}
      {description !== undefined && <p className={styles.intro}>{description}</p>}
      {!inBar && (children !== undefined || actions !== undefined) && (
        <div className={styles.phoneTools}>
          {children}
          {actions}
        </div>
      )}
    </>
  );
}
