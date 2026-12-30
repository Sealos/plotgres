import {
  type CSSProperties,
  type KeyboardEvent,
  lazy,
  type ReactNode,
  Suspense,
  useEffect,
  useRef,
  useState,
} from "react";
import { Link, type LinkProps, useNavigate } from "react-router";

import type { Facet, Folder, LibraryFacets } from "../api/types";
import { isWithin, nameOfFolder, personalFolder, topFolder, treeOf } from "../app/folders";
import {
  type Facets,
  iconOf,
  type LibraryItem as Item,
  type LibraryKind,
  offeredFacets,
  withFacet,
} from "../app/library";
import { useFirst, usePages } from "../app/pages";
import { useListAddress } from "../app/listAddress";
import { matches } from "../app/search";
import { useFound } from "../app/useFound";
import { useDropTarget } from "../app/useDropTarget";
import { viewsFor } from "../app/views";
import { Button, Icon, type IconName, Kbd, Skeleton } from "../ui";
import type { Role } from "./navigation";
import styles from "./SideList.module.css";

// Few installations have so much.
const LongList = lazy(async () => ({ default: (await import("../ui/LongList")).LongList }));

const words = {
  library: { title: "Library", search: "", all: "Everything" },
  dashboards: { title: "Dashboards", search: "Search dashboards", all: "All" },
  questions: { title: "Questions", search: "Search questions", all: "All" },
} as const;

interface SideListProps {
  kind: LibraryKind;
  folders: readonly Folder[];
  current: string | undefined;
  /** Left out where tabs above it name it. */
  heading?: boolean;
  /** What was searched, if it has to last longer than the list. */
  search?: readonly [text: string, onChange: (text: string) => void];
  /** Beside the title, such as a button to create one. */
  action?: ReactNode;
}

/** All dashboards or questions beside the one that is open. The arrow keys go from the search through the list. */
export function SideList({ kind, folders, current, heading = true, search, action }: SideListProps) {
  const navigate = useNavigate();
  const own = useState("");
  const [text, setText] = search ?? own;
  const { items, total, isComplete, resource } = useFirst(kind);
  const byServer = useFound(isComplete ? text : "");
  // A long one comes in pages, in the same order.
  const pages = usePages(
    isComplete || items === undefined
      ? undefined
      : { kind: kind === "dashboards" ? "dashboard" : "question", order: "folder", search: text },
  );
  const { error, reload } = isComplete || items === undefined ? resource : pages;
  const side = useRef<HTMLDivElement>(null);
  const scroller = useRef<HTMLElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const found: readonly Item[] | undefined = !isComplete
    ? pages.items
    : items?.filter(
        (item) =>
          matches(text, item.name, item.description, nameOfFolder(folders, item.folder_id), ...item.tags) ||
          byServer.has(item.id),
      );
  // In the order of the folders. What is at the top needs no heading.
  const groups =
    found &&
    [...treeOf(folders).map(({ folder: { id } }) => id), personalFolder].map((id) => ({
      id,
      items: found.filter(({ folder_id }) => folder_id === id),
    }));
  const placed =
    groups === undefined || found === undefined || folders.length === 0
      ? [{ id: topFolder, items: found ?? [] }]
      : groups;
  const first = placed.find((group) => group.items.length > 0)?.items[0];
  const isLoaded = items !== undefined;
  useEffect(() => {
    side.current?.querySelector('[aria-current="page"]')?.scrollIntoView({ block: "nearest" });
  }, [current, isLoaded]);

  function onKeyDown(event: KeyboardEvent) {
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    const stops = [...(side.current?.querySelectorAll<HTMLElement>("input, li a") ?? [])];
    const at = stops.indexOf(event.target as HTMLElement);
    if (step !== undefined && at >= 0) {
      event.preventDefault();
      stops[at + step]?.focus();
    } else if (at === 0 && event.key === "Enter" && first !== undefined) {
      void navigate(`/${kind}/${first.id}`);
    } else if (at === 0 && event.key === "Escape") {
      setText("");
    }
  }

  type Line = { id: string; heading: string } | { id: string; item: Item };
  const lines = placed
    .filter((group) => group.items.length > 0)
    .flatMap((group): readonly Line[] => [
      ...(group.id === topFolder ? [] : [{ id: `folder ${group.id}`, heading: nameOfFolder(folders, group.id) }]),
      ...group.items.map((item) => ({ id: item.id, item })),
    ]);
  const itemLink = (item: Item) => (
    <Link to={`/${kind}/${item.id}`} title={item.name} aria-current={item.id === current ? "page" : undefined}>
      <Icon name={iconOf(item)} size={14} />
      <span className={styles.name}>{item.name}</span>
    </Link>
  );

  return (
    <div ref={side} className={styles.side} onKeyDown={onKeyDown}>
      {heading && (
        <div className={styles.head}>
          <h2>
            {words[kind].title}
            <span className={styles.count}>{items === undefined ? "" : total.toLocaleString("en")}</span>
          </h2>
          {action}
        </div>
      )}
      <label className={styles.search}>
        <Icon name="search" size={14} />
        <input
          type="text"
          aria-label={words[kind].search}
          placeholder={words[kind].search}
          autoComplete="off"
          spellCheck={false}
          data-search
          value={text}
          onChange={(event) => {
            setText(event.target.value);
          }}
        />
        <Kbd keys="/" />
      </label>
      <nav ref={scroller} aria-label={words[kind].title} className={styles.scroller}>
        {found === undefined && error !== undefined ? (
          <div role="alert" className={styles.failure}>
            <p>
              The {kind} could not be loaded. {error.message}
            </p>
            <Button onClick={reload}>Try again</Button>
          </div>
        ) : found === undefined ? (
          <Skeleton shape="rows" />
        ) : !isComplete ? (
          // Only what can be seen is drawn, so the lines of all folders are in one list.
          <Suspense fallback={<Skeleton shape="rows" />}>
            <div ref={list}>
              <LongList
                count={lines.length}
                size={lineHeight}
                list={list}
                scroller={scroller}
                reveal={{ line: lines.findIndex(({ id }) => id === current), key: current }}
                onEnd={pages.onEnd}
              >
                {({ first: from, last: to, before, after, measure }) => (
                  <ul style={{ paddingTop: before, paddingBottom: after }}>
                    {lines.slice(from, to + 1).map((line, at) => (
                      <li
                        key={line.id}
                        ref={measure}
                        data-index={from + at}
                        aria-setsize={lines.length}
                        aria-posinset={from + at + 1}
                      >
                        {"heading" in line ? <h3>{line.heading}</h3> : itemLink(line.item)}
                      </li>
                    ))}
                  </ul>
                )}
              </LongList>
            </div>
            {error !== undefined && (
              <div role="alert" className={styles.failure}>
                <p>
                  Not all {kind} could be loaded. {error.message}
                </p>
                <Button pending={pages.loading} onClick={pages.onMore ?? reload}>
                  Try again
                </Button>
              </div>
            )}
          </Suspense>
        ) : (
          placed
            .filter((group) => group.items.length > 0)
            .map((group) => (
              <section key={group.id}>
                {group.id !== topFolder && <h3>{nameOfFolder(folders, group.id)}</h3>}
                <ul>
                  {group.items.map((item) => (
                    <li key={item.id}>{itemLink(item)}</li>
                  ))}
                </ul>
              </section>
            ))
        )}
        {found?.length === 0 && <p className={styles.none}>{text === "" ? "None yet." : "Nothing found."}</p>}
      </nav>
    </div>
  );
}

/** The height of a line of the list in pixels, with a mouse. */
const lineHeight = 30;

/** The ways to look at the library that are not folders. */
export function LibraryViews({ role, current }: { role: Role; current: string | null }) {
  return viewsFor(role).map(({ id, name, icon }) => (
    <li key={id}>
      <Link to={`/library?view=${id}`} aria-current={current === id ? "true" : undefined}>
        <Icon name={icon} size={14} />
        <span className={styles.name}>{name}</span>
      </Link>
    </li>
  ));
}

/** A folder, on which questions and dashboards can be dropped. */
function FolderLink({ id, canDrop, ...props }: LinkProps & { id: string; canDrop: boolean }) {
  return <Link {...props} {...useDropTarget(id, canDrop)} />;
}

/** Narrows the list of the page to a folder, tags, an author, a connection or a kind of chart. */
export function SideFilters({
  kind,
  offered,
  folders,
  facets,
  canDrop,
  more,
}: Pick<SideListProps, "folders"> & {
  kind: LibraryKind | "library";
  offered: LibraryFacets;
  canDrop: boolean;
  more?: ReactNode;
  facets: Facets;
}) {
  const address = useListAddress();
  type Name = Parameters<typeof withFacet>[1];
  const groups: readonly {
    name: Name;
    title: string;
    icon: IconName;
    chosen: readonly string[];
    values: readonly (Facet & { icon?: IconName })[];
  }[] = [
    { name: "tag", title: "Tags", icon: "tag", chosen: facets.tags ?? [], values: offered.tags },
    ...offeredFacets(offered).map((facet) => ({ ...facet, chosen: [facets[facet.name] ?? []].flat() })),
  ];
  const isFiltered = Object.keys(facets).length > 0 || address.has("view");
  const hasPersonal =
    canDrop &&
    (kind === "library" || facets.folder === personalFolder || offered.folders.some(({ id }) => id === personalFolder));
  const tree = [
    ...(hasPersonal ? [{ folder: { id: personalFolder, name: "Personal" }, level: 1 }] : []),
    ...treeOf(folders).filter(({ level }) => level > 0),
  ];
  const link = (name: Name, value: string | undefined, isChosen: boolean) => ({
    to: { pathname: `/${kind}`, search: withFacet(address, name, value, isChosen) },
    replace: true,
    "aria-current": isChosen ? ("true" as const) : undefined,
  });
  return (
    <div className={styles.side}>
      <div className={styles.head}>
        <h2>{words[kind].title}</h2>
      </div>
      <nav aria-label="Filters" className={styles.scroller}>
        <ul>
          <li>
            <Link to={`/${kind}`} aria-current={isFiltered ? undefined : "true"}>
              <Icon name={kind === "library" ? "folder" : kind} size={14} />
              <span className={styles.name}>{words[kind].all}</span>
              <span className={styles.count}>{offered.total.toLocaleString("en")}</span>
            </Link>
          </li>
          {more}
        </ul>
        {tree.length > 0 && (
          <section>
            <h3>Folders</h3>
            <ul>
              {tree.map(({ folder: { id, name }, level }) => (
                <li key={id} style={{ "--level": level - 1 } as CSSProperties}>
                  <FolderLink {...link("folder", id, facets.folder === id)} id={id} canDrop={canDrop}>
                    <Icon name={id === personalFolder ? "lock" : "folder"} size={14} />
                    <span className={styles.name}>{name}</span>
                    <span className={styles.count}>
                      {offered.folders
                        .reduce((sum, inside) => sum + (isWithin(folders, id, inside.id) ? inside.count : 0), 0)
                        .toLocaleString("en")}
                    </span>
                  </FolderLink>
                </li>
              ))}
            </ul>
          </section>
        )}
        {/* One author of everything is nothing to choose, but one tag is. */}
        {groups
          .filter(
            ({ name, chosen, values }) =>
              values.length > (name === "tag" ? 0 : 1) || (chosen.length > 0 && values.length > 0),
          )
          .map(({ name, title, icon, chosen, values }) => (
            <section key={name}>
              <h3>{title}</h3>
              <ul>
                {values.map((value) => (
                  <li key={value.id}>
                    {/* Pressing it again shows all of them. */}
                    <Link {...link(name, value.id, chosen.includes(value.id))}>
                      <Icon name={value.icon ?? icon} size={14} />
                      <span className={styles.name}>{value.name}</span>
                      <span className={styles.count}>{value.count.toLocaleString("en")}</span>
                    </Link>
                  </li>
                ))}
              </ul>
            </section>
          ))}
      </nav>
    </div>
  );
}
