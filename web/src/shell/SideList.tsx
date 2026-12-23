import { type CSSProperties, type KeyboardEvent, type ReactNode, useEffect, useRef, useState } from "react";
import { Link, type LinkProps, useNavigate } from "react-router";

import type { Folder } from "../api/types";
import { isWithin, nameOfFolder, personalFolder, topFolder, treeOf } from "../app/folders";
import { type Facets, iconOf, isQuestion, type LibraryItem as Item, type LibraryKind, visualizationIcons, visualizationNames, withFacet } from "../app/library";
import { matches } from "../app/search";
import { useFound } from "../app/useFound";
import { useDropTarget } from "../app/useDropTarget";
import { viewsFor } from "../app/views";
import { Button, Icon, type IconName, Kbd, Skeleton } from "../ui";
import type { Role } from "./navigation";
import styles from "./SideList.module.css";

const words = {
  library: { title: "Library", search: "", all: "Everything" },
  dashboards: { title: "Dashboards", search: "Search dashboards", all: "All" },
  questions: { title: "Questions", search: "Search questions", all: "All" },
} as const;

interface SideListProps {
  kind: LibraryKind;
  /** undefined while they load. */
  items: readonly Item[] | undefined;
  folders: readonly Folder[];
  /** Why there are none, and how to ask again. */
  failure?: { message: string; onRetry: () => void } | undefined;
  current: string | undefined;
  /** Left out where tabs above it name it. */
  heading?: boolean;
  /** What was searched, if it has to last longer than the list. */
  search?: readonly [text: string, onChange: (text: string) => void];
  /** Beside the title, such as a button to create one. */
  action?: ReactNode;
}

/** All dashboards or questions beside the one that is open. The arrow keys go from the search through the list. */
export function SideList({ kind, items, folders, failure, current, heading = true, search, action }: SideListProps) {
  const navigate = useNavigate();
  const own = useState("");
  const [text, setText] = search ?? own;
  const byServer = useFound(text);
  const side = useRef<HTMLDivElement>(null);
  const found = items?.filter((item) => matches(text, item.name, item.description, nameOfFolder(folders, item.folder_id), ...item.tags) || byServer.has(item.id));
  // In the order of the folders. What is at the top needs no heading.
  const groups = found && [...treeOf(folders).map(({ folder: { id } }) => id), personalFolder].map((id) => ({ id, items: found.filter(({ folder_id }) => folder_id === id) }));
  const placed = groups === undefined || found === undefined || folders.length === 0 ? [{ id: topFolder, items: found ?? [] }] : groups;
  const first = placed.find((group) => group.items.length > 0)?.items[0];
  const isLoaded = items !== undefined;
  useEffect(() => { side.current?.querySelector('[aria-current="page"]')?.scrollIntoView({ block: "nearest" }); }, [current, isLoaded]);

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

  return (
    <div ref={side} className={styles.side} onKeyDown={onKeyDown}>
      {heading && (
        <div className={styles.head}>
          <h2>{words[kind].title}<span className={styles.count}>{items?.length}</span></h2>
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
          onChange={(event) => { setText(event.target.value); }}
        />
        <Kbd keys="/" />
      </label>
      <nav aria-label={words[kind].title} className={styles.scroller}>
        {found === undefined && failure !== undefined ? (
          <div role="alert" className={styles.failure}>
            <p>The {kind} could not be loaded. {failure.message}</p>
            <Button onClick={failure.onRetry}>Try again</Button>
          </div>
        ) : found === undefined ? (
          <Skeleton shape="rows" />
        ) : (
          placed.filter((group) => group.items.length > 0).map((group) => (
          <section key={group.id}>
          {group.id !== topFolder && <h3>{nameOfFolder(folders, group.id)}</h3>}
          <ul>
            {group.items.map((item) => (
              <li key={item.id}>
                <Link to={`/${kind}/${item.id}`} title={item.name} aria-current={item.id === current ? "page" : undefined}>
                  <Icon name={iconOf(item)} size={14} />
                  <span className={styles.name}>{item.name}</span>
                </Link>
              </li>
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

/** How often each value occurs, the most frequent first. */
function count<Value extends { id: string; name: string }>(values: readonly Value[]) {
  const found = new Map<string, { value: Value; times: number }>();
  for (const value of values) {
    const known = found.get(value.id);
    found.set(value.id, { value, times: (known?.times ?? 0) + 1 });
  }
  return [...found.values()].sort((a, b) => b.times - a.times || a.value.name.localeCompare(b.value.name));
}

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
export function SideFilters({ kind, items, folders, facets, address, canDrop, more }: Pick<SideListProps, "items" | "folders"> & { kind: LibraryKind | "library"; canDrop: boolean; more?: ReactNode; facets: Facets; address: URLSearchParams }) {
  const questions = items?.filter(isQuestion) ?? [];
  type Name = Parameters<typeof withFacet>[1];
  const groups: readonly { name: Name; title: string; icon: IconName; chosen: readonly string[]; values: ReturnType<typeof count<{ id: string; name: string; icon?: IconName }>> }[] = [
    { name: "tag", title: "Tags", icon: "tag", chosen: facets.tags ?? [], values: count((items ?? []).flatMap(({ tags }) => tags.map((tag) => ({ id: tag, name: tag })))) },
    {
      name: "type",
      title: "Shown as",
      icon: "chart",
      chosen: [facets.type ?? []].flat(),
      values: count(questions.map(({ visualization_type: type }) => ({ id: type, name: visualizationNames[type], icon: visualizationIcons[type] }))),
    },
    { name: "connection", title: "Connection", icon: "connections", chosen: [facets.connection ?? []].flat(), values: count(questions.map(({ connection }) => connection)) },
    { name: "author", title: "Author", icon: "user", chosen: [facets.author ?? []].flat(), values: count((items ?? []).map(({ created_by }) => created_by)) },
  ];
  const isFiltered = Object.keys(facets).length > 0 || address.has("view");
  const hasPersonal = canDrop && (kind === "library" || facets.folder === personalFolder || (items ?? []).some(({ folder_id }) => folder_id === personalFolder));
  const tree = [
    ...(hasPersonal ? [{ folder: { id: personalFolder, name: "Personal" }, level: 1 }] : []),
    ...treeOf(folders).filter(({ level }) => level > 0),
  ];
  const link = (name: Name, value: string | undefined, isChosen: boolean) => ({ to: { pathname: `/${kind}`, search: withFacet(address, name, value, isChosen) }, replace: true, "aria-current": isChosen ? ("true" as const) : undefined });
  return (
    <div className={styles.side}>
      <div className={styles.head}>
        <h2>{words[kind].title}</h2>
      </div>
      <nav aria-label="Filters" className={styles.scroller}>
        {items === undefined ? (
          <Skeleton shape="rows" />
        ) : (
          <>
            <ul>
              <li>
                <Link to={`/${kind}`} aria-current={isFiltered ? undefined : "true"}>
                  <Icon name={kind === "library" ? "folder" : kind} size={14} />
                  <span className={styles.name}>{words[kind].all}</span>
                  <span className={styles.count}>{items.length}</span>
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
                        <span className={styles.count}>{items.filter(({ folder_id }) => isWithin(folders, id, folder_id)).length}</span>
                      </FolderLink>
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {/* One author of everything is nothing to choose, but one tag is. */}
            {groups.filter(({ name, chosen, values }) => values.length > (name === "tag" ? 0 : 1) || (chosen.length > 0 && values.length > 0)).map(({ name, title, icon, chosen, values }) => (
              <section key={name}>
                <h3>{title}</h3>
                <ul>
                  {values.map(({ value, times }) => (
                    <li key={value.id}>
                      {/* Pressing it again shows all of them. */}
                      <Link {...link(name, value.id, chosen.includes(value.id))}>
                        <Icon name={value.icon ?? icon} size={14} />
                        <span className={styles.name}>{value.name}</span>
                        <span className={styles.count}>{times}</span>
                      </Link>
                    </li>
                  ))}
                </ul>
              </section>
            ))}
          </>
        )}
      </nav>
    </div>
  );
}
