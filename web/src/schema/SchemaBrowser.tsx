import { defaultRangeExtractor, useVirtualizer } from "@tanstack/react-virtual";
import { type KeyboardEvent, type ReactNode, useDeferredValue, useId, useMemo, useRef, useState } from "react";

import { type Catalog, type CatalogTable, estimate, foreignSource, indexCatalog, kindNames, type TableKind } from "../sql/catalog";
import { quoteName, quoteTable } from "../sql/quoting";
import { Button, cx, EmptyState, ErrorState, Icon, IconButton, type IconName, LoadingState } from "../ui";
import { MaterializedViewDetails } from "./MaterializedView";
import styles from "./SchemaBrowser.module.css";
import { isPrimaryKey, isUnique, levels, referencesOf, type SchemaRow, visibleRows } from "./tree";

export interface SchemaBrowserProps {
  /** With it, more is asked about a materialized view when it is chosen. */
  connectionId?: string | undefined;
  /** Absent until it is loaded for the first time. */
  catalog: Catalog | undefined;
  /** While it is loaded again, the previous one stays. */
  loading?: boolean;
  /** Why the last attempt to load it failed. */
  error?: string | undefined;
  onRefresh: () => void;
  /** Receives a name with the quotes it needs. Without it nothing can be inserted. */
  onInsert?: ((name: string) => void) | undefined;
  /** Shows the first rows of a table. */
  onPreview?: ((schema: string, table: CatalogTable) => void) | undefined;
  /** Buttons at the end of the search line. */
  actions?: ReactNode;
}

const tableIcons: Record<TableKind, IconName> = {
  table: "table",
  partitioned_table: "table",
  foreign_table: "connections",
  view: "eye",
  materialized_view: "materialized-view",
};

const rowHeight = 26;
const touchRowHeight = 40;

function nameToInsert(row: SchemaRow, catalog: Catalog): string {
  return row.kind === "table" ? quoteTable(row.schema, row.name, indexCatalog(catalog)) : quoteName(row.name);
}

/**
 * The schemas of a connection as a tree. Only the rows in view are in the page. The
 * tree itself keeps the focus and names its active row, so that scrolling cannot
 * lose it. It fills the height of its container.
 */
export function SchemaBrowser({ connectionId, catalog, loading = false, error, onRefresh, onInsert, onPreview, actions }: SchemaBrowserProps) {
  const [query, setQuery] = useState("");
  const search = useDeferredValue(query);

  let content;
  if (catalog !== undefined) {
    // A search has its own open rows, and leaves those from before as they were.
    content = <Tree connectionId={connectionId} catalog={catalog} query={search} onInsert={onInsert} onPreview={onPreview} />;
  } else if (error === undefined) {
    content = <LoadingState>Reading the schema</LoadingState>;
  }

  return (
    <section aria-label="Schema" className={styles.browser}>
      <div className={styles.bar}>
        <label className={styles.search}>
          <Icon name="search" />
          <span className="visually-hidden">Search tables and columns</span>
          <input
            type="search"
            placeholder="Search tables"
            autoComplete="off"
            spellCheck={false}
            value={query}
            onChange={(event) => { setQuery(event.target.value); }}
          />
        </label>
        <IconButton icon="refresh" label="Read the schema again" pending={loading} onClick={onRefresh} />
        {actions}
      </div>
      {error !== undefined && (
        <ErrorState title="The schema could not be read" action={<Button onClick={onRefresh} pending={loading}>Try again</Button>}>
          {error}
        </ErrorState>
      )}
      {catalog?.truncated === true && (
        <p className={styles.notice}>
          <Icon name="warning" size={14} />
          This schema is too large to show all of it.
        </p>
      )}
      {content}
    </section>
  );
}

function Tree({ connectionId, catalog, query, onInsert, onPreview }: Pick<SchemaBrowserProps, "connectionId" | "onInsert" | "onPreview"> & { catalog: Catalog; query: string }) {
  const id = useId();
  const scroller = useRef<HTMLDivElement>(null);
  const [opened, setOpened] = useState<ReadonlyMap<string, boolean>>(new Map());
  const [openedInSearch, setOpenedInSearch] = useState<{ query: string; rows: ReadonlyMap<string, boolean> }>({ query: "", rows: new Map() });
  const [activeKey, setActiveKey] = useState<string>();

  const toggled = useMemo(
    () => (query.trim() === "" ? opened : openedInSearch.query === query ? openedInSearch.rows : new Map<string, boolean>()),
    [query, opened, openedInSearch],
  );
  const rows = useMemo(() => visibleRows(catalog, query, toggled), [catalog, query, toggled]);
  const found = rows.findIndex(({ key }) => key === activeKey);
  const activeIndex = Math.max(found, 0);
  const active = rows[activeIndex];

  const [height] = useState(() => (window.matchMedia("(pointer: coarse)").matches ? touchRowHeight : rowHeight));
  // The React Compiler, which this rule prepares for, is not in use.
  // eslint-disable-next-line react-hooks/incompatible-library
  const virtual = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scroller.current,
    estimateSize: () => height,
    overscan: 10,
    // The active row is always in the page, because the tree refers to it.
    rangeExtractor: (range) => [...new Set([...defaultRangeExtractor(range), activeIndex])].filter((index) => index < range.count).sort((a, b) => a - b),
  });

  function toggle(row: SchemaRow, expanded: boolean) {
    const next = new Map(toggled).set(row.key, expanded);
    if (query.trim() === "") {
      setOpened(next);
    } else {
      setOpenedInSearch({ query, rows: next });
    }
  }

  function moveTo(index: number) {
    const row = rows[Math.min(Math.max(index, 0), rows.length - 1)];
    if (row !== undefined) {
      setActiveKey(row.key);
      virtual.scrollToIndex(rows.indexOf(row));
    }
  }

  function onKeyDown(event: KeyboardEvent) {
    if (active === undefined || event.ctrlKey || event.metaKey || event.altKey) {
      return;
    }
    const expanded = active.kind !== "column" && active.expanded;
    const page = Math.max(Math.floor((scroller.current?.clientHeight ?? 0) / height) - 1, 1);
    switch (event.key) {
      case "ArrowDown":
        moveTo(activeIndex + 1);
        break;
      case "ArrowUp":
        moveTo(activeIndex - 1);
        break;
      case "PageDown":
        moveTo(activeIndex + page);
        break;
      case "PageUp":
        moveTo(activeIndex - page);
        break;
      case "Home":
        moveTo(0);
        break;
      case "End":
        moveTo(rows.length - 1);
        break;
      case "ArrowRight":
        if (expanded) {
          const next = rows[activeIndex + 1];
          if (next !== undefined && levels[next.kind] > levels[active.kind]) {
            moveTo(activeIndex + 1);
          }
        } else if (active.kind !== "column") {
          toggle(active, true);
        }
        break;
      case "ArrowLeft":
        if (expanded) {
          toggle(active, false);
        } else {
          const parent = rows.slice(0, activeIndex).findLastIndex(({ kind }) => levels[kind] < levels[active.kind]);
          if (parent >= 0) {
            moveTo(parent);
          }
        }
        break;
      case " ":
        if (active.kind !== "column") {
          toggle(active, !expanded);
        }
        break;
      case "Enter":
        onInsert?.(nameToInsert(active, catalog));
        break;
      default: {
        if (!/^\S$/.test(event.key)) {
          return;
        }
        const letter = event.key.toLowerCase();
        const next = [...rows.slice(activeIndex + 1), ...rows.slice(0, activeIndex + 1)].find(({ name }) =>
          name.toLowerCase().startsWith(letter),
        );
        if (next !== undefined) {
          moveTo(rows.indexOf(next));
        }
      }
    }
    event.preventDefault();
  }

  if (active === undefined) {
    return query.trim() === "" ? (
      <EmptyState title="No tables">The role of this connection cannot read any table.</EmptyState>
    ) : (
      <EmptyState title="Nothing found">No table or column has “{query.trim()}” in its name.</EmptyState>
    );
  }

  const rowId = (key: string) => `${id}-${encodeURIComponent(key)}`;
  return (
    <>
      <div
        ref={scroller}
        role="tree"
        aria-label="Tables and columns"
        aria-describedby={`${id}-help`}
        aria-activedescendant={rowId(active.key)}
        tabIndex={0}
        className={styles.tree}
        onKeyDown={onKeyDown}
      >
        <div role="presentation" style={{ height: virtual.getTotalSize() }}>
          {virtual.getVirtualItems().map(({ index, start }) => {
            const row = rows[index];
            return (
              row && (
                <Row
                  key={row.key}
                  id={rowId(row.key)}
                  row={row}
                  top={start}
                  height={height}
                  active={row === active}
                  onPress={() => {
                    setActiveKey(row.key);
                    if (row.kind !== "column") {
                      toggle(row, !row.expanded);
                    }
                  }}
                  onInsert={onInsert && (() => {
                    setActiveKey(row.key);
                    onInsert(nameToInsert(row, catalog));
                  })}
                />
              )
            );
          })}
        </div>
      </div>
      <p id={`${id}-help`} hidden>
        The right and left arrow keys open and close.{onInsert !== undefined && " Enter puts the name into the query."}
      </p>
      {found >= 0 && (
        <Details row={active} connectionId={connectionId} loadedAt={catalog.loaded_at} servers={catalog.foreign_servers}>
          {onPreview !== undefined && active.kind === "table" && (
            <Button icon="table" variant="quiet" onClick={() => { onPreview(active.schema, active.table); }}>
              Preview
            </Button>
          )}
          {onInsert !== undefined && (
            <Button icon="insert" variant="quiet" onClick={() => { onInsert(nameToInsert(active, catalog)); }}>
              Insert
            </Button>
          )}
        </Details>
      )}
    </>
  );
}

interface RowProps {
  id: string;
  row: SchemaRow;
  top: number;
  height: number;
  active: boolean;
  onPress: () => void;
  onInsert: (() => void) | undefined;
}

function Row({ id, row, top, height, active, onPress, onInsert }: RowProps) {
  const { kind, name, position, siblings } = row;
  return (
    <div
      id={id}
      role="treeitem"
      aria-level={levels[kind]}
      aria-posinset={position}
      aria-setsize={siblings}
      aria-expanded={kind === "column" ? undefined : row.expanded}
      aria-selected={active}
      className={cx(styles.row, styles[kind])}
      style={{ top, height }}
      onClick={onPress}
    >
      {kind !== "column" && (
        <span className={styles.arrow}>
          <Icon name={row.expanded ? "chevron-down" : "chevron-right"} size={12} />
        </span>
      )}
      {kind === "schema" && <Icon name="schema" size={14} />}
      {kind === "table" && <Icon name={tableIcons[row.table.kind]} size={14} />}
      <span className={styles.name} title={name}>{name}</span>
      {kind === "table" && (
        <>
          {row.table.kind !== "table" && <span className="visually-hidden">, {kindNames[row.table.kind]}</span>}
          {row.table.estimated_rows !== undefined && (
            <span className={styles.note} title="Estimated rows">
              <span className="visually-hidden">, estimated rows: </span>
              {estimate(row.table.estimated_rows)}
            </span>
          )}
        </>
      )}
      {kind === "column" && (
        <>
          {isPrimaryKey(row.table, name) && (
            <span className={styles.mark} title="Primary key">
              <Icon name="key" size={13} />
              <span className="visually-hidden">, primary key</span>
            </span>
          )}
          {referencesOf(row.table, name).length > 0 && (
            <span className={styles.mark} title={`Refers to ${referencesOf(row.table, name).join(", ")}`}>
              <Icon name="link" size={13} />
              <span className="visually-hidden">, foreign key</span>
            </span>
          )}
          <span className={styles.note} title={row.column.type}>
            <span className="visually-hidden">, </span>
            {row.column.type}
          </span>
        </>
      )}
      {onInsert !== undefined && (
        // A tree cannot hold other controls. Enter does the same, and so does the button below.
        <span
          aria-hidden="true"
          title="Insert the name"
          className={styles.insert}
          onClick={(event) => {
            event.stopPropagation();
            onInsert();
          }}
        >
          <Icon name="insert" size={14} />
        </span>
      )}
    </div>
  );
}

/** What does not fit into the line of the active row. */
function Details({ row, connectionId, loadedAt, servers, children }: {
  row: SchemaRow;
  connectionId: string | undefined;
  loadedAt: string;
  servers: Catalog["foreign_servers"];
  children: ReactNode;
}) {
  const facts: string[] = [];
  let comment: string | undefined;
  if (row.kind === "table") {
    const { kind, estimated_rows: count, has_children: hasChildren, columns } = row.table;
    comment = row.table.comment;
    facts.push(
      `${kindNames[kind]}, ${String(columns.length)} columns`,
      count === undefined ? "Number of rows unknown until it is analyzed" : `About ${count.toLocaleString("en")} rows, an estimate`,
    );
    facts.push(...foreignSource(row.table, servers));
    if (hasChildren === true) {
      facts.push("Includes the rows of the tables that inherit from it");
    }
  } else if (row.kind === "column") {
    comment = row.column.comment;
    facts.push(`${row.column.type}${row.column.nullable === true ? ", can be null" : ", never null"}`);
    if (isPrimaryKey(row.table, row.name)) {
      facts.push(row.table.primary_key?.length === 1 ? "Primary key" : `Part of the primary key (${row.table.primary_key?.join(", ") ?? ""})`);
    }
    if (isUnique(row.table, row.name)) {
      facts.push("Unique");
    }
    facts.push(...referencesOf(row.table, row.name).map((target) => `Refers to ${target}`));
  } else {
    facts.push("Schema");
  }
  return (
    <aside aria-label="Details" className={styles.details}>
      <div className={styles.detailsHeader}>
        <strong>{row.name}</strong>
        {children}
      </div>
      {facts.map((fact) => <p key={fact}>{fact}</p>)}
      {row.kind === "table" && row.table.kind === "materialized_view" && connectionId !== undefined && (
        <MaterializedViewDetails key={loadedAt} connectionId={connectionId} schema={row.schema} name={row.name} />
      )}
      {comment !== undefined && <p className={styles.comment}>{comment}</p>}
    </aside>
  );
}
