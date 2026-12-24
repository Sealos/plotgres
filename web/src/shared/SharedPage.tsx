import { type CSSProperties, useCallback, useEffect, useMemo, useRef, useState } from "react";

import { type ApiError, isAborted } from "../api/errors";
import { toApiError } from "../api/failures";
import { CardResult } from "../dashboards/CardResult";
import cardStyles from "../dashboards/CardFrame.module.css";
import viewStyles from "../dashboards/DashboardView.module.css";
import { FilterBar } from "../dashboards/FilterBar";
import { gap, gridColumns, rowHeight } from "../dashboards/grid";
import { useRepeat } from "../dashboards/useRepeat";
import { toChartSpec } from "../questions/chartSpec";
import { describeAge } from "../schedules/words";
import type { LoadList } from "../sql/choices";
import { labelOf, type ParameterDeclaration, type ParameterInput } from "../sql/parameters";
import { readList, toSeveral, writeList } from "../sql/several";
import { describeValue } from "../sql/values";
import { Button, EmptyState, ErrorBoundary, ErrorState, LoadingState } from "../ui";
import { readAddress, type SharedAddress, writeAddress } from "./address";
import { isGone, listShared, loadShared, type SharedCard, type SharedDashboard, type SharedFilter } from "./api";
import { useReportedHeight } from "./height";
import styles from "./shared.module.css";
import { type CardState, useSharedCards } from "./useSharedCards";

/** The page for people with a public link. `embedded` is whether another site shows it in a frame. */
export function SharedPage({ embedded }: { embedded: boolean }) {
  const [hash, setHash] = useState(() => window.location.hash);
  useEffect(() => {
    const follow = () => { setHash(window.location.hash); };
    window.addEventListener("hashchange", follow);
    window.addEventListener("popstate", follow);
    return () => {
      window.removeEventListener("hashchange", follow);
      window.removeEventListener("popstate", follow);
    };
  }, []);
  const { token, values } = useMemo(() => readAddress(hash), [hash]);
  const change = useCallback((next: SharedAddress["values"]) => {
    const address = writeAddress({ token, values: next });
    // Back leads to the values before. In a frame it would surprise: it belongs to the page around it.
    window.history[embedded ? "replaceState" : "pushState"](null, "", address);
    setHash(address);
  }, [token, embedded]);
  return <Shared key={token} token={token} values={values} embedded={embedded} onChange={change} />;
}

interface SharedProps {
  token: string;
  values: SharedAddress["values"];
  embedded: boolean;
  onChange: (values: SharedAddress["values"]) => void;
}

function Shared({ token, values, embedded, onChange }: SharedProps) {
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
    loadShared(token, controller.signal).then((data) => {
      setDashboard(data);
      setError(undefined);
      setLoading(false);
    }, (failure: unknown) => {
      if (isAborted(failure, controller.signal)) {
        return;
      }
      setError(toApiError(failure));
      setLoading(false);
      if (isGone(failure)) {
        setDashboard(undefined); // Nothing of it may stay on the screen.
      }
    });
    return () => { controller.abort(); };
  }, [token, round]);
  useRepeat({ seconds: dashboard?.refresh_seconds ?? null, busy: loading, refresh: reload });
  useReportedHeight(content, embedded ? dashboard?.embed_origins : undefined);
  const title = dashboard === undefined ? "Dashboard" : dashboard.name === "" ? (dashboard.cards[0]?.title ?? "") : dashboard.name;
  useEffect(() => { document.title = title; }, [title]);

  return (
    <div ref={content} className={styles.page} data-embedded={embedded || undefined}>
      {dashboard !== undefined ? (
        <main>
          <header className={embedded || dashboard.name === "" ? "visually-hidden" : styles.header}>
            <h1>{title}</h1>
            {dashboard.description !== "" && <p>{dashboard.description}</p>}
          </header>
          <Cards token={token} dashboard={dashboard} values={values} onChange={onChange} onOutdated={reloadOutdated} />
        </main>
      ) : error !== undefined ? (
        <main>
          {isGone(error) ? <EmptyState title="This link does not work">{error.message}</EmptyState> : (
            <ErrorState title="This could not be loaded" action={<Button onClick={reload}>Try again</Button>}>{error.message}</ErrorState>
          )}
        </main>
      ) : <LoadingState>Loading the dashboard</LoadingState>}
    </div>
  );
}

const gridStyle = { "--columns": gridColumns, "--row": `${String(rowHeight)}px`, "--gap": `${String(gap)}px` } as CSSProperties;

const toDeclaration = ({ name, label, type, required, choices, ...rest }: SharedFilter): ParameterDeclaration =>
  ({ name, label, type, required, ...toSeveral(rest), ...(choices === undefined ? {} : { choices }) });

function Cards({ token, dashboard, values, onChange, onOutdated }: Pick<SharedProps, "token" | "values" | "onChange"> & {
  dashboard: SharedDashboard;
  onOutdated: () => void;
}) {
  // The values of fixed ones are left out, also those in the address: the server would refuse them.
  const filters = useMemo(() => dashboard.filters.filter(({ fixed }) => fixed !== true).map(toDeclaration), [dashboard]);
  const fixed = useMemo(() => dashboard.filters.filter((filter) => filter.fixed === true).map(toDeclaration), [dashboard]);
  const known = useMemo(() => Object.fromEntries(filters.flatMap(({ name, multiple }): [string, string][] =>
    (Object.hasOwn(values, name) ? [[name, multiple === true ? writeList(values[name] ?? []) : (values[name]?.[0] ?? "")]] : []))), [values, filters]);
  const apply = (next: ParameterInput) => {
    onChange(Object.fromEntries(Object.entries(next).map(([name, value]) =>
      [name, filters.find((filter) => filter.name === name)?.multiple === true ? readList(value) : [value]])));
  };
  const loadList = useCallback<LoadList>((name, { values: others, ...search }, signal) => listShared(token, name, { ...search, filters: others }, signal), [token]);
  const states = useSharedCards({ token, dashboard, values: known, onOutdated });
  return (
    <>
      {filters.length > 0 && (
        // The queries run in the database of somebody else, and what visitors may ask for is limited.
        <FilterBar filters={filters} values={known} expensive loadList={loadList} onApply={apply} />
      )}
      {fixed.length > 0 && (
        <section className={styles.fixed} aria-label="Fixed filters">
          <p>This link does not let you change {fixed.length === 1 ? "this filter" : "these filters"}:</p>
          <dl>
            {fixed.map((filter) => (
              <div key={filter.name}>
                <dt>{labelOf(filter)}</dt>
                <dd>{filter.defaultValue === null ? "No value" : describeValue(filter, filter.defaultValue)}</dd>
              </div>
            ))}
          </dl>
        </section>
      )}
      {dashboard.cards.length === 0 ? <EmptyState title="There is nothing here yet" /> : (
        <div className={viewStyles.grid} style={gridStyle}>
          {[...dashboard.cards].sort((a, b) => a.y - b.y || a.x - b.x).map((card) => (
            <div
              key={card.key}
              className={viewStyles.place}
              data-kind={card.kind}
              style={{ "--x": card.x + 1, "--y": card.y + 1, "--width": card.width, "--height": card.height } as CSSProperties}
            >
              <Card card={card} state={states.get(card.key)} />
            </div>
          ))}
        </div>
      )}
    </>
  );
}

function Card({ card: { kind, title, body, visualization }, state }: { card: SharedCard; state: CardState | undefined }) {
  const spec = useMemo(() => (visualization === undefined ? undefined : toChartSpec(visualization)), [visualization]);
  const answer = state?.answer;
  return (
    <section className={cardStyles.card} data-kind={kind} aria-label={title === "" ? "Text" : title} aria-busy={state?.loading === true}>
      {title !== "" && (
        <header className={cardStyles.header}>
          <h2 title={title}>{title}</h2>
          {answer?.storedAt !== undefined && <span className={cardStyles.age}>{describeAge(answer.storedAt)}</span>}
        </header>
      )}
      <div className={cardStyles.content} data-outdated={(answer !== undefined && state?.loading === true) || undefined}>
        {kind === "text" ? <p className={cardStyles.text}>{body}</p> : (
          <ErrorBoundary title="This card cannot be shown" resetKey={answer}>
            {answer !== undefined ? <CardResult result={answer.result} spec={spec} title={title} />
              : state?.error !== undefined ? <p role="alert" className={cardStyles.note}>{state.error}</p>
              : <LoadingState shape={spec === undefined ? "rows" : "bars"}>Loading</LoadingState>}
          </ErrorBoundary>
        )}
      </div>
    </section>
  );
}
