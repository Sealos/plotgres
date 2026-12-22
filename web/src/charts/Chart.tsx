import { lazy, Suspense, useMemo, useState } from "react";

import type { ResultSet } from "../results/resultSet";
import { Badge, cx, EmptyState, ErrorBoundary, IconButton, LoadingState } from "../ui";
import styles from "./Chart.module.css";
import { type ChartSpec, type ColorSlot, isBlank, percentage, prepareChart } from "./model";

const ChartCanvas = lazy(() => import("./ChartCanvas"));
const ResultsTable = lazy(async () => ({ default: (await import("../results/ResultsTable")).ResultsTable }));

interface Entry {
  key: string;
  label: string;
  color: ColorSlot | "other";
}
const noEntries: readonly Entry[] = [];

interface ChartProps {
  result: ResultSet;
  spec: ChartSpec;
  /** Names the chart for screen readers, for example the name of the question. */
  label: string;
}

/**
 * Draws a result, or shows it as a table on request. It fills the height of its
 * container. Memoise `spec`: a new object redraws the chart.
 */
export function Chart({ result, spec, label }: ChartProps) {
  const [asTable, setAsTable] = useState(false);
  const [switchedOff, setSwitchedOff] = useState<ReadonlySet<string>>(new Set());
  const prepared = useMemo(() => prepareChart(result, spec), [result, spec]);

  const entries: readonly Entry[] =
    asTable || prepared.state !== "ready"
      ? noEntries
      : prepared.chart.type === "pie"
        ? prepared.chart.slices
        : prepared.chart.series;
  // Another result may have only what was switched off. Then everything shows.
  const hidden = useMemo(
    () => (entries.every(({ key }) => switchedOff.has(key)) ? new Set<string>() : switchedOff),
    [entries, switchedOff],
  );

  const pie = !asTable && prepared.state === "ready" && prepared.chart.type === "pie" ? prepared.chart : undefined;
  const total = pie?.slices.reduce((sum, { key, value }) => (hidden.has(key) ? sum : sum + value), 0) ?? 0;
  const shareOf = (key: string) => {
    const slice = hidden.has(key) ? undefined : pie?.slices.find((other) => other.key === key);
    return slice && percentage(slice.value, total, 1);
  };

  let content;
  if (asTable) {
    content = <ResultsTable result={result} label={label} />;
  } else if (prepared.state === "empty") {
    content = (
      <EmptyState title="No rows to draw">
        The query ran and returned nothing. Its filters may be too narrow.
      </EmptyState>
    );
  } else if (prepared.state === "incompatible") {
    content = <EmptyState title="This chart does not fit the result">{prepared.reason}</EmptyState>;
  } else {
    content = <ChartCanvas chart={prepared.chart} result={result} hidden={hidden} />;
  }

  const visible = entries.filter(({ key }) => !hidden.has(key)).length;

  return (
    <figure className={styles.chart} data-pie={pie !== undefined || undefined} aria-label={label}>
      {/* A single series is named by the title of the question. */}
      {(pie !== undefined || entries.length > 1) && (
        <ul className={styles.legend} aria-label="Series">
          {entries.map(({ key, label: name, color }, index) => (
            <li key={index}>
              <button
                type="button"
                aria-pressed={!hidden.has(key)}
                // Hiding the last one would leave an empty chart.
                aria-disabled={visible === 1 && !hidden.has(key)}
                title={name}
                onClick={() => {
                  const next = new Set(hidden);
                  if (!next.delete(key) && visible > 1) {
                    next.add(key);
                  }
                  setSwitchedOff(next);
                }}
              >
                <span className={styles.key} data-line={spec.type === "line" || undefined} style={{ background: `var(--chart-${String(color)})` }} />
                <span className={styles.entry}>{name}</span>
                {pie !== undefined && <span className={styles.share}>{shareOf(key)}</span>}
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className={styles.plot}>
        <Suspense fallback={<LoadingState shape={asTable ? "rows" : "bars"}>{asTable ? "Loading the table" : "Drawing the chart"}</LoadingState>}>
          <ErrorBoundary
            key={asTable ? "table" : "chart"}
            title={asTable ? "The table cannot be shown" : "The chart cannot be shown"}
            resetKey={prepared}
          >
            {content}
          </ErrorBoundary>
        </Suspense>
      </div>
      <figcaption className={styles.caption}>
        {!asTable && result.truncated && (
          <Badge tone="warning">Drawn from the first {result.rowCount.toLocaleString("en")} rows, more exist</Badge>
        )}
        {!asTable && prepared.state === "ready" && isBlank(prepared.chart, hidden) && (
          <p>Every visible slice is zero, so there is nothing to draw.</p>
        )}
        {!asTable && prepared.state === "ready" && prepared.notes.map((note) => <p key={note}>{note}</p>)}
      </figcaption>
      <IconButton
        icon={asTable ? "chart" : "table"}
        label={asTable ? "Show as chart" : "Show as table"}
        className={cx(styles.toggle)}
        onClick={() => { setAsTable(!asTable); }}
      />
    </figure>
  );
}
