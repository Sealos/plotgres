import { lazy, Suspense, useLayoutEffect, useMemo, useRef, useState } from "react";

import type { ResultSet } from "../results/resultSet";
import { Badge, Button, EmptyState, ErrorBoundary, LoadingState } from "../ui";
import styles from "./Chart.module.css";
import type { ColorSlot } from "./colors";
import { Kpi } from "./Kpi";
import { type ChartSpec, type Drawing, isBlank, outsideNotes, percentage, prepareChart } from "./model";
import { labelledRadius } from "./pieLabels";
import { Pivot } from "./Pivot";

const ChartCanvas = lazy(() => import("./ChartCanvas"));
const ResultsTable = lazy(async () => ({ default: (await import("../results/ResultsTable")).ResultsTable }));

interface Entry {
  key: string;
  label: string;
  color: ColorSlot | "other";
}
const noEntries: readonly Entry[] = [];

const wayBack: Partial<Record<ChartSpec["type"], string>> = { kpi: "KPI card", pivot: "pivot table" };

/** The buttons below a chart without a legend, with the gap above them. */
const captionHeight = 40;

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
  // What a filter leaves keeps its colour.
  const [colors] = useState(() => new Map<string, ColorSlot>());
  const prepared = useMemo(() => prepareChart(result, spec, colors), [result, spec, colors]);
  const chart = prepared.state === "ready" ? prepared.chart : undefined;
  /** What is on the canvas now. */
  const drawing: Drawing | undefined = asTable || chart?.type === "kpi" || chart?.type === "pivot" ? undefined : chart;

  const entries: readonly Entry[] =
    drawing === undefined || spec.legend === false ? noEntries : drawing.type === "pie" ? drawing.slices : drawing.series;
  // Another result may have only what was switched off. Then everything shows.
  const hidden = useMemo(
    () => (entries.every(({ key }) => switchedOff.has(key)) ? new Set<string>() : switchedOff),
    [entries, switchedOff],
  );

  // Measured with everything around the drawing. Otherwise the legend, which takes a part of
  // the height, would decide about itself.
  const figure = useRef<HTMLElement>(null);
  const [size, setSize] = useState({ width: 0, height: 0 });
  useLayoutEffect(() => {
    const element = figure.current;
    if (element === null) {
      return;
    }
    const observer = new ResizeObserver(() => { setSize({ width: element.clientWidth, height: element.clientHeight }); });
    observer.observe(element);
    return () => { observer.disconnect(); };
  }, []);
  const pie = drawing?.type === "pie" ? drawing : undefined;
  // The names stand beside the pie, or in the legend, which also brings back hidden slices.
  const radius = pie && hidden.size === 0 ? labelledRadius(pie, size.width, size.height - captionHeight) : undefined;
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
  } else if (prepared.state === "waiting") {
    content = <LoadingState>Waiting for all rows</LoadingState>;
  } else if (prepared.state === "incompatible") {
    content = <EmptyState title="This chart does not fit the result">{prepared.reason}</EmptyState>;
  } else if (prepared.chart.type === "kpi") {
    content = <Kpi chart={prepared.chart} />;
  } else if (prepared.chart.type === "pivot") {
    content = <Pivot chart={prepared.chart} label={label} />;
  } else {
    content = <ChartCanvas chart={prepared.chart} hidden={hidden} radius={radius} />;
  }

  const visible = entries.filter(({ key }) => !hidden.has(key)).length;

  return (
    <figure ref={figure} className={styles.chart} aria-label={label}>
      <div className={styles.plot}>
        <Suspense fallback={<LoadingState>{asTable ? "Loading the table" : "Drawing the chart"}</LoadingState>}>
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
        {/* A single series is named by the title of the question. */}
        {(pie === undefined ? entries.length > 1 : radius === undefined) && (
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
                  <span className={styles.key} style={{ background: `var(--chart-${String(color)})` }} />
                  <span className={styles.entry}>{name}</span>
                  {pie !== undefined && <span className={styles.share}>{shareOf(key)}</span>}
                </button>
              </li>
            ))}
          </ul>
        )}
        {!asTable && result.truncated && spec.type !== "kpi" && (
          <Badge tone="warning">Drawn from the first {result.rowCount.toLocaleString("en")} rows, more exist</Badge>
        )}
        {drawing !== undefined && isBlank(drawing, hidden) && (
          <p>Every visible slice is zero, so there is nothing to draw.</p>
        )}
        {!asTable && prepared.state === "ready" && [...prepared.notes, ...(drawing === undefined ? [] : outsideNotes(drawing, hidden))].map((note) => <p key={note}>{note}</p>)}
        <Button
          variant="quiet"
          icon={asTable ? "chart" : "table"}
          className={styles.toggle}
          onClick={() => {
            setAsTable(!asTable);
          }}
        >
          {asTable ? `Show as ${wayBack[spec.type] ?? "chart"}` : "Show as table"}
        </Button>
      </figcaption>
    </figure>
  );
}
