import { type ReactNode, type Ref, useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Link, useLocation, useNavigate } from "react-router";

import { isQuestion, useLibrary, visualizationIcons } from "../app/library";
import { useNamed } from "../app/pages";
import { recentKey } from "../app/recent";
import { cx, Icon, IconButton, type IconName, Menu, MenuGroup, MenuItem, useWide } from "../ui";
import { closing, isSame, type OpenTab, pathOf, tabOf, useOpenTabs } from "./openTabs";
import { useShortcuts } from "./shortcuts";
import styles from "./Strip.module.css";

/** The names of the pages that are not a saved dashboard or question. */
const pages: readonly [RegExp, string, IconName][] = [
  [/^\/dashboards$/, "Dashboards", "dashboards"],
  [/^\/questions$/, "Questions", "questions"],
  [/^\/questions\/(new|build)/, "New question", "plus"],
  [/^\/library/, "Library", "folder"],
  [/^\/connections/, "Connections", "connections"],
  [/^\/users/, "Users", "users"],
  [/^\/alerts/, "Alerts", "bell"],
  [/^\/reports/, "Reports", "mail"],
  [/^\/lists/, "Lookup tables", "list"],
  [/^\/activity/, "Activity", "history"],
  [/^\/events\/addresses/, "Events from programs", "event"],
  [/^\/events/, "Event markers", "event"],
  [/^\/import/, "Import", "download"],
  [/^\/settings/, "Settings", "administration"],
  [/^\/account/, "Your account", "user"],
];

/** For a tab whose own name is not known. */
const kindNames = { dashboards: "Dashboard", questions: "Question" } as const;

/** The least width of a tab, in pixels. The same as in the styles. */
const narrowest = 112;

interface StripProps {
  userId: string;
  /** Before the tabs, where a page can add something. */
  start?: ReactNode;
  startRef?: Ref<HTMLDivElement>;
  /** What the open page calls itself. */
  title?: string | undefined;
}

/** What is open. The current tab is the title of the page below it. */
export function Strip({ userId, start, startRef, title }: StripProps) {
  const location = useLocation();
  const { pathname } = location;
  // A phone does not show the tabs, so no key acts on them.
  const wide = useWide();
  const navigate = useNavigate();
  const { tabs, addressOf, close: forget, keepOnly } = useOpenTabs(userId, location);
  const current = tabOf(pathname);
  const list = useRef<HTMLUListElement>(null);
  const strip = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(Infinity);
  const library = useLibrary();
  const find = useNamed(tabs.map(({ kind, id }) => recentKey(kind, id)));

  const shown = tabs.flatMap((tab) => {
    const item = find(recentKey(tab.kind, tab.id));
    // One that was deleted or taken away leaves with it.
    if (item === null && !isSame(tab, current)) {
      return [];
    }
    const failed = library?.[tab.kind].error !== undefined;
    const icon: IconName = item != null && isQuestion(item) ? visualizationIcons[item.visualization_type] : tab.kind;
    return [
      {
        tab,
        icon,
        name:
          (isSame(tab, current) ? title : undefined) ??
          item?.name ??
          (item === undefined ? (failed ? kindNames[tab.kind] : "") : title !== undefined ? "" : "Not found"),
      },
    ];
  });
  const page =
    current !== undefined
      ? undefined
      : (pages.find(([pattern]) => pattern.test(pathname)) ??
        (title === undefined ? undefined : ([/./, title, "administration"] as const)));

  const count = shown.length + (page === undefined ? 0 : 1);
  /** Whether some of them are out of sight. */
  const overflows = count > 1 && width < count * narrowest;
  /** Too narrow for more than the current one, of which only pieces would be left. */
  const showsOne = overflows && width < 3 * narrowest;

  const at = shown.findIndex(({ tab }) => isSame(tab, current));
  const go = (index: number) => {
    const next = shown[index];
    if (next !== undefined && index !== at) {
      void navigate(addressOf(next.tab));
    }
  };
  const close = (tab: OpenTab) => {
    const index = shown.findIndex((other) => isSame(other.tab, tab));
    const next = shown[index + 1] ?? shown[index - 1];
    if (index === at) {
      void navigate(next === undefined ? `/${tab.kind}` : addressOf(next.tab), { state: closing(tab) });
      return;
    }
    const hadFocus = list.current?.children[index]?.contains(document.activeElement) === true;
    flushSync(() => {
      forget(tab);
    });
    if (hadFocus) {
      // The button that had it is gone.
      list.current?.children[Math.min(index, list.current.children.length - 1)]?.querySelector("a")?.focus();
    }
  };
  useShortcuts(
    !wide
      ? {}
      : {
          ...Object.fromEntries(
            shown.slice(0, 9).map((_, index) => [
              String(index + 1),
              () => {
                go(index);
              },
            ]),
          ),
          "[": () => {
            go(at <= 0 ? shown.length - 1 : at - 1);
          },
          "]": () => {
            go((at + 1) % shown.length);
          },
          w: () => {
            if (current !== undefined) {
              close(current);
            }
          },
        },
  );

  // Also when the buttons of the page take a part of the width.
  useEffect(() => {
    const element = list.current;
    if (element === null) {
      return undefined;
    }
    const reveal = () => {
      element.querySelector('[data-current="true"]')?.scrollIntoView({ block: "nearest", inline: "nearest" });
    };
    reveal();
    const observer = new ResizeObserver(() => {
      setWidth(strip.current?.clientWidth ?? Infinity);
      reveal();
    });
    observer.observe(element);
    // The list alone does not say when there is more room.
    if (strip.current !== null) {
      observer.observe(strip.current);
    }
    return () => {
      observer.disconnect();
    };
  }, [pathname, shown.length]);

  return (
    <div ref={strip} className={styles.strip} data-one={showsOne || undefined}>
      <div ref={startRef} className={styles.start}>
        {start}
      </div>
      <nav aria-label="Open" style={{ display: "contents" }}>
        <ul ref={list} className={styles.tabs}>
          {shown.map(({ tab, icon, name }, index) => (
            <li
              key={pathOf(tab)}
              className={styles.tab}
              data-current={index === at}
              onAuxClick={(event) => {
                if (event.button === 1) {
                  event.preventDefault();
                  close(tab);
                }
              }}
            >
              <Link to={addressOf(tab)} title={name} aria-current={index === at ? "page" : undefined}>
                <Icon name={icon} size={14} />
                <span className={styles.name}>{name}</span>
              </Link>
              <span className={styles.end}>
                {index < 9 && (
                  <span aria-hidden="true" className={styles.number}>
                    {index + 1}
                  </span>
                )}
                <button
                  type="button"
                  aria-label={`Close ${name === "" ? kindNames[tab.kind].toLowerCase() : name}`}
                  className={styles.close}
                  onClick={() => {
                    close(tab);
                  }}
                >
                  <Icon name="close" size={12} />
                </button>
              </span>
            </li>
          ))}
          {page !== undefined && (
            <li className={cx(styles.tab)} data-current="true">
              <Link to={pathname} aria-current="page">
                <Icon name={page[2]} size={14} />
                <span className={styles.name}>{title ?? page[1]}</span>
              </Link>
            </li>
          )}
        </ul>
        {overflows && (
          <span className={styles.all}>
            <Menu
              label="Open tabs"
              trigger={(props) => <IconButton {...props} icon="chevron-down" label="All open tabs" />}
            >
              {shown.map(({ tab, icon, name }) => (
                <MenuItem
                  key={pathOf(tab)}
                  icon={icon}
                  onSelect={() => {
                    void navigate(addressOf(tab));
                  }}
                >
                  {name}
                </MenuItem>
              ))}
              {current !== undefined && shown.length > 1 && (
                <MenuGroup label="This tab">
                  <MenuItem
                    icon="close"
                    onSelect={() => {
                      keepOnly(current);
                    }}
                  >
                    Close the others
                  </MenuItem>
                </MenuGroup>
              )}
            </Menu>
          </span>
        )}
      </nav>
    </div>
  );
}
