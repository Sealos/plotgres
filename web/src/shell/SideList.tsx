import { type KeyboardEvent, type ReactNode, useEffect, useRef, useState } from "react";
import { Link, useNavigate } from "react-router";

import type { DashboardSummary, QuestionSummary } from "../api/types";
import { type Facets, type LibraryKind, visualizationIcons, visualizationNames } from "../app/library";
import { matches } from "../app/search";
import { Button, Icon, type IconName, Kbd, Skeleton } from "../ui";
import styles from "./SideList.module.css";

type Item = DashboardSummary | QuestionSummary;

const words = {
  dashboards: { title: "Dashboards", search: "Search dashboards", all: "All" },
  questions: { title: "Questions", search: "Search questions", all: "All" },
} as const;

const iconOf = (item: Item): IconName => ("visualization_type" in item ? visualizationIcons[item.visualization_type] : "dashboards");

interface SideListProps {
  kind: LibraryKind;
  /** undefined while they load. */
  items: readonly Item[] | undefined;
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
export function SideList({ kind, items, failure, current, heading = true, search, action }: SideListProps) {
  const navigate = useNavigate();
  const own = useState("");
  const [text, setText] = search ?? own;
  const side = useRef<HTMLDivElement>(null);
  const found = items?.filter((item) => matches(text, item.name, item.description));
  const isLoaded = items !== undefined;
  useEffect(() => { side.current?.querySelector('[aria-current="page"]')?.scrollIntoView({ block: "nearest" }); }, [current, isLoaded]);

  function onKeyDown(event: KeyboardEvent) {
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    const stops = [...(side.current?.querySelectorAll<HTMLElement>("input, li a") ?? [])];
    const at = stops.indexOf(event.target as HTMLElement);
    if (step !== undefined && at >= 0) {
      event.preventDefault();
      stops[at + step]?.focus();
    } else if (at === 0 && event.key === "Enter" && found?.[0] !== undefined) {
      void navigate(`/${kind}/${found[0].id}`);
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
          <ul>
            {found.map((item) => (
              <li key={item.id}>
                <Link to={`/${kind}/${item.id}`} title={item.name} aria-current={item.id === current ? "page" : undefined}>
                  <Icon name={iconOf(item)} size={14} />
                  <span className={styles.name}>{item.name}</span>
                </Link>
              </li>
            ))}
          </ul>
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

/** Narrows the list of the page to an author, a connection or a kind of chart. */
export function SideFilters({ kind, items, facets }: Pick<SideListProps, "kind" | "items"> & { facets: Facets }) {
  const questions = items?.filter((item) => "visualization_type" in item) ?? [];
  const groups: readonly { name: keyof Facets; title: string; values: ReturnType<typeof count<{ id: string; name: string; icon?: IconName }>> }[] = [
    {
      name: "type",
      title: "Shown as",
      values: count(questions.map(({ visualization_type: type }) => ({ id: type, name: visualizationNames[type], icon: visualizationIcons[type] }))),
    },
    { name: "connection", title: "Connection", values: count(questions.map(({ connection }) => connection)) },
    { name: "author", title: "Author", values: count((items ?? []).map(({ created_by }) => created_by)) },
  ];
  const isFiltered = Object.keys(facets).length > 0;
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
                  <Icon name={kind} size={14} />
                  <span className={styles.name}>{words[kind].all}</span>
                  <span className={styles.count}>{items.length}</span>
                </Link>
              </li>
            </ul>
            {/* One author of everything is nothing to choose. */}
            {groups.filter(({ name, values }) => values.length > 1 || (facets[name] !== undefined && values.length > 0)).map(({ name, title, values }) => (
              <section key={name}>
                <h3>{title}</h3>
                <ul>
                  {values.map(({ value, times }) => {
                    const chosen = facets[name] === value.id;
                    const others = Object.entries(facets).filter(([other]) => other !== name);
                    return (
                      <li key={value.id}>
                        {/* Pressing it again shows all of them. */}
                        <Link
                          to={{ pathname: `/${kind}`, search: new URLSearchParams(chosen ? others : [...others, [name, value.id]]).toString() }}
                          replace
                          aria-current={chosen ? "true" : undefined}
                        >
                          <Icon name={value.icon ?? (name === "author" ? "user" : "connections")} size={14} />
                          <span className={styles.name}>{value.name}</span>
                          <span className={styles.count}>{times}</span>
                        </Link>
                      </li>
                    );
                  })}
                </ul>
              </section>
            ))}
          </>
        )}
      </nav>
    </div>
  );
}
