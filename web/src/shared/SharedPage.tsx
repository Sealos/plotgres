import {
  type CSSProperties,
  type ReactNode,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";

import { type ApiError, isAborted } from "../api/errors";
import { toApiError } from "../api/failures";
import { loadAhead } from "../charts/code";
import { EventsContext } from "../charts/events";
import { askOnce, MapBackgroundContext } from "../charts/mapBackground";
import { MapMemoryContext } from "../charts/mapMemory";
import { type ChartPart, PartContext, type PartHandler } from "../charts/part";
import { clickedValues, labelOfPart } from "../charts/partValues";
import { rememberShown, ShownContext, type ShownMemory } from "../charts/shown";
import { saidOfFilter, useFollowingFocus } from "../charts/useFollowingFocus";
import { CardResult } from "../dashboards/CardResult";
import cardStyles from "../dashboards/CardFrame.module.css";
import viewStyles from "../dashboards/DashboardView.module.css";
import { withClicked } from "../dashboards/clicks";
import { DashboardTabs } from "../dashboards/DashboardTabs";
import { FilterBar } from "../dashboards/FilterBar";
import { gap, gridColumns, lowest, rowHeight } from "../dashboards/grid";
import { describeUnfiltered, noFilter, reachOf } from "../dashboards/reach";
import { tabFor, tabParameter } from "../dashboards/tabs";
import { useRepeat } from "../app/useRepeat";
import { summaryOf } from "../dashboards/values";
import { DashboardSheet, noAnswerYet, type PaperCard } from "../print/Sheet";
import { usePrinting } from "../print/usePrinting";
import { toChartSpec } from "../questions/chartSpec";
import { FormattedText } from "../richtext/FormattedText";
import { describeAge } from "../schedules/words";
import type { LoadList } from "../sql/choices";
import { labelOf, type ParameterDeclaration, type ParameterInput } from "../sql/parameters";
import { readList, toSeveral, writeList } from "../sql/several";
import { describeValue } from "../sql/values";
import { Button, cx, EmptyState, ErrorBoundary, ErrorState, LoadingState } from "../ui";
import { readAddress, type SharedAddress, writeAddress } from "./address";
import type { Door } from "./door";
import {
  isExpired,
  isGone,
  listShared,
  loadShared,
  loadSharedTiles,
  type SharedCard,
  type SharedDashboard,
  type SharedFilter,
} from "./api";
import { useReportedHeight } from "./height";
import styles from "./shared.module.css";
import { useDoor } from "./useDoor";
import { type CardState, useSharedCards } from "./useSharedCards";

/**
 * The page for people with a public link. `embedded` is whether another site shows it in a frame, and `signed` whether that site
 * signs what each visitor sees.
 */
export function SharedPage({ embedded, signed = false }: { embedded: boolean; signed?: boolean }) {
  const [hash, setHash] = useState(() => window.location.hash);
  useEffect(() => {
    const follow = () => {
      setHash(window.location.hash);
    };
    window.addEventListener("hashchange", follow);
    window.addEventListener("popstate", follow);
    return () => {
      window.removeEventListener("hashchange", follow);
      window.removeEventListener("popstate", follow);
    };
  }, []);
  const { token, values } = useMemo(() => readAddress(hash), [hash]);
  const sites = useRef<readonly string[]>(undefined);
  const { door, key, current } = useDoor(
    token,
    signed,
    sites,
    useCallback((next: string) => {
      // Otherwise the address would bring back somebody else, with what they chose.
      if (readAddress(window.location.hash).token !== next) {
        const address = writeAddress({ token: next, values: {} });
        window.history.replaceState(null, "", address);
        setHash(address);
      }
    }, []),
  );
  const change = useCallback(
    (next: SharedAddress["values"], quietly = false) => {
      const address = writeAddress({ token: current(), values: next });
      // Back leads to the values before. In a frame it would surprise: it belongs to the page around it.
      window.history[embedded || quietly ? "replaceState" : "pushState"](null, "", address);
      setHash(address);
    },
    [current, embedded],
  );
  const learnSites = useCallback((known: readonly string[]) => {
    sites.current = known;
  }, []);
  return (
    <Shared
      key={key}
      door={door}
      values={values}
      embedded={embedded}
      signed={signed}
      onChange={change}
      onSites={learnSites}
    />
  );
}

interface SharedProps {
  door: Door;
  values: SharedAddress["values"];
  embedded: boolean;
  signed: boolean;
  /** `quietly` changes the address without a step for the Back button. */
  onChange: (values: SharedAddress["values"], quietly?: boolean) => void;
  /** The sites that may show the page. */
  onSites: (sites: readonly string[]) => void;
}

function Shared({ door, values, embedded, signed, onChange, onSites }: SharedProps) {
  const [dashboard, setDashboard] = useState<SharedDashboard>();
  const [error, setError] = useState<ApiError>();
  const [round, setRound] = useState(0);
  const [loading, setLoading] = useState(true);
  const content = useRef<HTMLDivElement>(null);
  const reload = useCallback(() => {
    setLoading(true);
    setRound((count) => count + 1);
  }, []);
  const outdatedAt = useRef(-Infinity);
  /** Several cards notice it at once, and if loading again does not help, doing so at once does not either. */
  const reloadOutdated = useCallback(() => {
    if (performance.now() - outdatedAt.current > 5000) {
      outdatedAt.current = performance.now();
      reload();
    }
  }, [reload]);
  useEffect(() => {
    const controller = new AbortController();
    loadShared(door, controller.signal).then(
      (data) => {
        onSites(data.embed_origins);
        setDashboard(data);
        setError(undefined);
        setLoading(false);
      },
      (failure: unknown) => {
        if (isAborted(failure, controller.signal)) {
          return;
        }
        setError(toApiError(failure));
        setLoading(false);
        if (isGone(failure) || isExpired(failure)) {
          setDashboard(undefined); // Nothing of it may stay on the screen.
        }
      },
    );
    return () => {
      controller.abort();
    };
  }, [door, round, onSites]);
  useRepeat({ seconds: dashboard?.refresh_seconds ?? null, busy: loading, refresh: reload });
  useReportedHeight(content, embedded ? dashboard?.embed_origins : undefined);
  const title =
    dashboard === undefined ? "Dashboard" : dashboard.name === "" ? (dashboard.cards[0]?.title ?? "") : dashboard.name;
  /** Another site has a heading of its own, and may not want this name. It is not on the screen there, so it is not on paper either. */
  const shownTitle = embedded && dashboard?.name !== "" ? "" : title;
  useEffect(() => {
    document.title = shownTitle === "" ? "Dashboard" : shownTitle;
  }, [shownTitle]);

  return (
    <div ref={content} className={styles.page} data-embedded={embedded || undefined}>
      {dashboard !== undefined ? (
        <main>
          <header className={embedded || dashboard.name === "" ? "visually-hidden" : styles.header}>
            <h1>{title}</h1>
            {dashboard.description !== "" && <p>{dashboard.description}</p>}
          </header>
          <Cards
            door={door}
            title={shownTitle}
            embedded={embedded}
            dashboard={dashboard}
            values={values}
            onChange={onChange}
            onOutdated={reloadOutdated}
          />
        </main>
      ) : error !== undefined ? (
        <main>
          {isExpired(error) ? (
            <EmptyState title="This has been open for too long">Load the page again to see it.</EmptyState>
          ) : isGone(error) && signed ? (
            <EmptyState title="This dashboard is not available">
              If this continues, contact the people who run this site.
            </EmptyState>
          ) : isGone(error) ? (
            <EmptyState title="This link does not work">{error.message}</EmptyState>
          ) : (
            <ErrorState title="This could not be loaded" action={<Button onClick={reload}>Try again</Button>}>
              {error.message}
            </ErrorState>
          )}
        </main>
      ) : (
        <LoadingState>Loading the dashboard</LoadingState>
      )}
    </div>
  );
}

const gridStyle = {
  "--columns": gridColumns,
  "--row": `${String(rowHeight)}px`,
  "--gap": `${String(gap)}px`,
} as CSSProperties;

const toDeclaration = ({ name, label, type, required, choices, ...rest }: SharedFilter): ParameterDeclaration => ({
  name,
  label,
  type,
  required,
  ...toSeveral(rest),
  ...(choices === undefined ? {} : { choices }),
});

function Cards({
  door,
  title,
  embedded,
  dashboard,
  values,
  onChange,
  onOutdated,
}: Pick<SharedProps, "door" | "values" | "onChange"> & {
  /** Empty if the page does not show the name. */
  title: string;
  embedded: boolean;
  dashboard: SharedDashboard;
  onOutdated: () => void;
}) {
  // The values of fixed ones are left out, also those in the address: the server would refuse them.
  const filters = useMemo(
    () => dashboard.filters.filter(({ fixed }) => fixed !== true).map(toDeclaration),
    [dashboard],
  );
  const fixed = useMemo(
    () => dashboard.filters.filter((filter) => filter.fixed === true).map(toDeclaration),
    [dashboard],
  );
  const known = useMemo(
    () =>
      Object.fromEntries(
        filters.flatMap(({ name, multiple }): [string, string][] =>
          Object.hasOwn(values, name)
            ? [[name, multiple === true ? writeList(values[name] ?? []) : (values[name]?.[0] ?? "")]]
            : [],
        ),
      ),
    [values, filters],
  );
  const { tabs = [] } = dashboard;
  const chosen = values[tabParameter];
  const tab = tabFor(tabs, chosen?.[0])?.key;
  const onTab = useMemo(
    () => (tab === undefined ? dashboard.cards : dashboard.cards.filter((card) => card.tab === tab)),
    [dashboard, tab],
  );
  const filtered = useMemo(
    () =>
      onTab
        .filter(({ kind }) => kind === "question")
        .map(({ key, title: name, filters: names, outdated_filters: outdated = [] }) => ({
          key,
          name,
          filters: names.filter((each) => !outdated.includes(each)),
        })),
    [onTab],
  );
  const unfiltered = useMemo(
    () => describeUnfiltered([...filters, ...fixed], known, filtered),
    [filters, fixed, known, filtered],
  );
  const apply = (next: ParameterInput) => {
    onChange(
      Object.fromEntries([
        ...(chosen === undefined ? [] : [[tabParameter, chosen] as const]),
        ...Object.entries(next).map(
          ([name, value]) =>
            [
              name,
              filters.find((filter) => filter.name === name)?.multiple === true ? readList(value) : [value],
            ] as const,
        ),
      ]),
    );
  };
  const loadList = useCallback<LoadList>(
    (name, { values: others, ...search }, signal) => listShared(door, name, { ...search, filters: others }, signal),
    [door],
  );
  const loadBackground = useMemo(() => askOnce(() => loadSharedTiles(door)), [door]);
  const states = useSharedCards({ door, dashboard, cards: onTab, values: known, onOutdated });
  useEffect(() => {
    loadAhead(onTab.map(({ visualization }) => visualization?.type ?? "table"));
  }, [onTab]);
  const [shown] = useState(() => rememberShown());
  const printing = usePrinting({
    pending: () => onTab.filter(({ kind, key }) => kind === "question" && states.get(key)?.loading !== false).length,
    hidesAddress: true,
    sheet:
      dashboard.cards.length === 0
        ? undefined
        : () => (
            <MapBackgroundContext value={loadBackground}>
              <DashboardSheet
                title={title}
                description={embedded || dashboard.name === "" ? "" : dashboard.description}
                tab={tabs.find(({ key }) => key === tab)?.name}
                filters={summaryOf([...filters, ...fixed], known)}
                cards={onTab.map((card) =>
                  toPaper(
                    card,
                    states.get(card.key),
                    dashboard.name === "" ? "" : card.title,
                    shown(card.key),
                    unfiltered.get(card.key),
                  ),
                )}
              />
            </MapBackgroundContext>
          ),
  });
  const view = (
    <div className={viewStyles.grid} style={gridStyle}>
      {[...onTab]
        .sort((a, b) => a.y - b.y || a.x - b.x)
        .map((card) => (
          <div
            key={card.key}
            className={viewStyles.place}
            data-kind={card.kind}
            data-card={card.key}
            style={
              { "--x": card.x + 1, "--y": card.y + 1, "--width": card.width, "--height": card.height } as CSSProperties
            }
          >
            <Clickable card={card} state={states.get(card.key)} filters={filters} values={known} onApply={apply}>
              <ShownContext value={shown(card.key)}>
                <MapMemoryContext value={shown(card.key).map}>
                  <Card card={card} state={states.get(card.key)} unfiltered={unfiltered.get(card.key)} />
                </MapMemoryContext>
              </ShownContext>
            </Clickable>
          </div>
        ))}
    </div>
  );
  return (
    <MapBackgroundContext value={loadBackground}>
      {filters.length > 0 && (
        // The queries run in the database of somebody else, and what visitors may ask for is limited.
        <FilterBar
          filters={filters}
          values={known}
          expensive
          loadList={loadList}
          reach={reachOf(
            filters.map(({ name }) => name),
            filtered,
          )}
          onApply={apply}
        />
      )}
      {fixed.length > 0 && (
        <section className={styles.fixed} aria-label="Fixed filters">
          <p>This link does not let you change {fixed.length === 1 ? "this filter" : "these filters"}:</p>
          <dl>
            {fixed.map((filter) => (
              <div key={filter.name}>
                <dt>{labelOf(filter)}</dt>
                <dd>{filter.defaultValue === null ? noFilter : describeValue(filter, filter.defaultValue)}</dd>
              </div>
            ))}
          </dl>
        </section>
      )}
      {dashboard.cards.length === 0 ? (
        <EmptyState title="There is nothing here yet" />
      ) : tab === undefined ? (
        view
      ) : (
        <DashboardTabs
          tabs={tabs}
          selected={tab}
          onSelect={(key) => {
            onChange({ ...values, [tabParameter]: [key] }, true);
          }}
        >
          {view}
        </DashboardTabs>
      )}
      {printing.print !== undefined && (
        <p className={styles.print}>
          <Button variant="quiet" onClick={printing.print}>
            Print or save as PDF
          </Button>
        </p>
      )}
      {printing.element}
    </MapBackgroundContext>
  );
}

/** A card for a sheet of paper: what the visitor sees of it, and nothing else. */
function toPaper(
  { key, kind, body = "", format, visualization, events, x, y, width, height }: SharedCard,
  state: CardState | undefined,
  title: string,
  shown: ShownMemory,
  unfiltered: string | undefined,
): PaperCard {
  const { answer, error, loading = true } = state ?? {};
  return {
    key,
    title,
    at: loading ? undefined : answer?.result.askedAt,
    place: { x, y, width, height },
    shown,
    unfiltered,
    content:
      kind === "text"
        ? { kind: "text", text: body, isFormatted: format === "markdown" }
        : // An answer that is loaded again can be for other values of the filters.
          loading || (answer === undefined && error === undefined)
          ? { kind: "note", text: noAnswerYet }
          : answer === undefined
            ? { kind: "note", text: `This card has no result. ${error ?? ""}` }
            : {
                kind: "rows",
                result: answer.result,
                spec: visualization === undefined ? undefined : toChartSpec(visualization),
                columns: visualization?.columns,
                events: { events: events ?? [], ask: () => undefined },
              },
  };
}

/** Lets a click set filters that are on the page. The server sends no other kind to visitors, and checks each value as always. */
function Clickable({
  card: { click },
  state,
  filters,
  values,
  onApply,
  children,
}: {
  card: SharedCard;
  state: CardState | undefined;
  filters: readonly ParameterDeclaration[];
  values: ParameterInput;
  onApply: (values: ParameterInput) => void;
  children: ReactNode;
}) {
  const [note, setNote] = useState("");
  const [said, setSaid] = useState("");
  const { beside, follow } = useFollowingFocus(state?.answer, state?.loading === true);
  const named = click?.values.map(({ column, filter: name, period }) => {
    const filter = filters.find((each) => each.name === name);
    return filter === undefined
      ? undefined
      : {
          column,
          name,
          type: filter.type,
          ...(filter.multiple === true ? { multiple: true } : {}),
          ...(period === undefined ? {} : { period }),
        };
  });
  const isKnown = named !== undefined && named.length > 0 && !named.includes(undefined);
  const choose = (part: ChartPart) => {
    const found = clickedValues(
      part,
      (named ?? []).flatMap((value) => value ?? []),
    );
    if ("problem" in found) {
      setNote(found.problem);
      return;
    }
    setNote("");
    follow();
    const { values: next, did } = withClicked(filters, values, found.values);
    // Only what they pressed themselves.
    setSaid(saidOfFilter(did, labelOfPart(part, [])));
    onApply(next);
  };
  const latest = useRef(choose);
  useLayoutEffect(() => {
    latest.current = choose;
  });
  const handler = useMemo<PartHandler>(
    () => ({
      choose: (part) => {
        latest.current(part);
      },
      action: "Filter by this",
      isChosen: true,
    }),
    [],
  );
  return (
    <PartContext value={isKnown ? handler : undefined}>
      {children}
      <span ref={beside} className="visually-hidden" role="status">
        {said}
      </span>
      {note !== "" && (
        <p role="status" className={styles.note}>
          {note}
        </p>
      )}
    </PartContext>
  );
}

function Card({
  card: { kind, title, height, body = "", format, visualization, events },
  state,
  unfiltered,
}: {
  card: SharedCard;
  state: CardState | undefined;
  unfiltered: string | undefined;
}) {
  const spec = useMemo(() => (visualization === undefined ? undefined : toChartSpec(visualization)), [visualization]);
  const chartEvents = useMemo(() => (events === undefined ? undefined : { events, ask: () => undefined }), [events]);
  const answer = state?.answer;
  const isLow = height <= lowest;
  return (
    <section
      className={cardStyles.card}
      data-kind={kind}
      data-low={isLow || undefined}
      aria-label={title === "" ? "Text" : title}
      aria-busy={state?.loading === true}
    >
      {title !== "" && (
        <header className={cardStyles.header}>
          <h2 title={title}>{title}</h2>
          {isLow && unfiltered !== undefined && (
            <span title={unfiltered} className={cx(cardStyles.age, cardStyles.beside)}>
              {unfiltered}
            </span>
          )}
          {answer?.storedAt !== undefined && <span className={cardStyles.age}>{describeAge(answer.storedAt)}</span>}
        </header>
      )}
      <div
        className={cardStyles.content}
        data-outdated={(answer !== undefined && state?.loading === true) || undefined}
      >
        {kind === "text" ? (
          format === "markdown" ? (
            <div className={cardStyles.formatted}>
              <FormattedText text={body} titled={title !== ""} />
            </div>
          ) : (
            <p className={cardStyles.text}>{body}</p>
          )
        ) : (
          <ErrorBoundary title="This card cannot be shown" resetKey={answer}>
            {answer !== undefined ? (
              <EventsContext value={chartEvents}>
                <CardResult result={answer.result} spec={spec} columns={visualization?.columns} title={title} />
              </EventsContext>
            ) : state?.error !== undefined ? (
              <p role="alert" className={cardStyles.note}>
                {state.error}
              </p>
            ) : (
              <LoadingState shape={spec === undefined ? "rows" : "bars"}>Loading</LoadingState>
            )}
          </ErrorBoundary>
        )}
      </div>
      {!isLow && unfiltered !== undefined && (
        <p title={unfiltered} className={cardStyles.unfiltered}>
          {unfiltered}
        </p>
      )}
    </section>
  );
}
