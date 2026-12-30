import { lazy, Suspense, use, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import type { TableColumn } from "../api/types";
import { GivesFilesContext } from "../print/context";
import { gapsText, limitNote, type ResultSet } from "../results/resultSet";
import { Badge, Button, EmptyState, ErrorBoundary, IconButton, LoadingState } from "../ui";
import { isDotted, isMixed, withGoals } from "./axes";
import { areLying, Bars } from "./Bars";
import styles from "./Chart.module.css";
import { loadBoxes, loadCanvas, loadFunnel, loadGauge, loadMap, loadSankey, loadSunburst, loadTreemap } from "./code";
import type { ColorSlot } from "./colors";
import { canShowEvents, type ChartEvent, EventsContext, missingEvents } from "./events";
import { kindOf } from "./kinds";
import { MapMemoryContext } from "./mapMemory";
import { Kpi } from "./Kpi";
import type { MapColor } from "./mapModel";
import {
  type ChartSpec,
  type Drawing,
  goingOnNote,
  isBlank,
  isDrawing,
  averagedNote,
  averagedSeries,
  latestOf,
  outsideNotes,
  percentage,
  prepareChart,
  shareDecimals,
  type SeriesChart,
} from "./model";
import { leavesOutNames } from "./names";
import { PaperContext, waitingMark } from "./paper";
import { PaperTable } from "./PaperTable";
import { Pivot } from "./Pivot";
import { ShownContext, type ShownMemory } from "./shown";
import { Unplaced } from "./Unplaced";
import { useCountries } from "./useCountries";
import { areStriped, waterfallLegend } from "./waterfallModel";
import { type Size, sizeOf, watchSize } from "./watchSize";

const ChartCanvas = lazy(loadCanvas);
const MapCanvas = lazy(loadMap);
const Boxes = lazy(async () => ({ default: (await loadBoxes()).Boxes }));
const Funnel = lazy(async () => ({ default: (await loadFunnel()).Funnel }));
const Gauge = lazy(async () => ({ default: (await loadGauge()).Gauge }));
const Sankey = lazy(async () => ({ default: (await loadSankey()).Sankey }));
const Treemap = lazy(async () => ({ default: (await loadTreemap()).Treemap }));
const Sunburst = lazy(async () => ({ default: (await loadSunburst()).Sunburst }));
const ChartPicture = lazy(() => import("../print/ChartPicture"));
const ResultsTable = lazy(async () => ({ default: (await import("../results/ResultsTable")).ResultsTable }));

interface Entry {
  key: string;
  label: string;
  color: MapColor;
  /** Only in a chart whose series are drawn in different ways. */
  mark?: "bar" | "line" | "dotted";
  detail?: string;
}
const noEntries: readonly Entry[] = [];
const noEvents: readonly ChartEvent[] = [];
const noneHidden: ReadonlySet<string> = new Set();

/** Below this height, a chart needs all of it for its drawing. */
const enoughForLatest = 170;

/** With two axes or forms, the legend says without colours which series is which. */
function entriesOf(drawing: SeriesChart): readonly Entry[] {
  return !isMixed(drawing)
    ? drawing.series
    : drawing.series.map((item) => ({
        key: item.key,
        label: item.label,
        color: item.color,
        mark: item.form === "bar" ? "bar" : isDotted(drawing, item) ? "dotted" : "line",
        ...(item.right ? { detail: "right axis" } : {}),
      }));
}

interface ChartProps {
  result: ResultSet;
  spec: ChartSpec;
  /** Names the chart for screen readers, for example the name of the question. */
  label: string;
  /** The settings of the table behind the chart. What is hidden there stays so, also if the chart draws it. */
  columns?: readonly TableColumn[] | undefined;
  /** Groups the values by a column. Absent where the chart cannot be changed. */
  onGroup?: ((column: string) => void) | undefined;
  /** Whether it is being made, so that it also says how it is drawn. */
  isEdited?: boolean;
}

/**
 * Draws a result, or shows it as a table on request. It fills the height of its
 * container. Memoise `spec`: a new object redraws the chart.
 */
export function Chart({ result, spec, label, columns, onGroup, isEdited = false }: ChartProps) {
  const paper = use(PaperContext);
  const givesFiles = use(GivesFilesContext);
  const shown = use(ShownContext);
  /** Paper shows what the screen does. The screen itself begins anew. */
  const [before] = useState(() => (paper === undefined ? undefined : shown?.read()));
  const maps = use(MapMemoryContext);
  /** What a picture has to look like, while one is made. */
  const [picturing, setPicturing] = useState<ShownMemory>();
  const [pictureFailed, setPictureFailed] = useState(false);
  const [asTable, setAsTable] = useState(before?.asTable ?? false);
  const [switchedOff, setSwitchedOff] = useState<ReadonlySet<string>>(before?.switchedOff ?? new Set());
  // What a filter leaves keeps its colour.
  const [colors] = useState(() => before?.colors ?? new Map<string, ColorSlot>());
  useEffect(() => {
    if (paper === undefined) {
      shown?.keep({ asTable, switchedOff, colors });
    }
  }, [paper, shown, asTable, switchedOff, colors]);
  const { countries, failed: countriesFailed } = useCountries(spec.type === "regions");
  const prepared = useMemo(() => prepareChart(result, spec, colors, countries), [result, spec, colors, countries]);
  const chart = prepared.state === "ready" ? prepared.chart : undefined;
  /** What is on the canvas now. */
  const drawing: Drawing | undefined = !asTable && isDrawing(chart) ? chart : undefined;
  const pageEvents = use(EventsContext);
  const showsEvents = spec.events !== false && canShowEvents(drawing);
  const askForEvents = showsEvents ? pageEvents?.ask : undefined;
  useEffect(() => {
    askForEvents?.();
  }, [askForEvents]);
  const map = !asTable && chart?.type === "map" ? chart : undefined;

  const pie = drawing?.type === "pie" ? drawing : undefined;
  // Slices have no axis, so nothing else names them.
  const entries: readonly Entry[] =
    pie !== undefined
      ? pie.slices
      : map !== undefined && spec.legend !== false
        ? map.series
        : drawing === undefined || drawing.type === "pie" || spec.legend === false
          ? noEntries
          : entriesOf(drawing);
  // Another result may have only what was switched off. Then everything shows.
  const hidden = useMemo(
    () => (entries.every(({ key }) => switchedOff.has(key)) ? new Set<string>() : switchedOff),
    [entries, switchedOff],
  );

  // Measured with everything around the drawing. Otherwise the legend, which takes a part of
  // the height, would decide about itself.
  const figure = useRef<HTMLElement>(null);
  const [size, setSize] = useState<Size>();
  const paperHeight = paper?.height;
  useLayoutEffect(() => {
    const element = figure.current;
    if (element === null) {
      return;
    }
    // A sheet of paper keeps the size for which it was drawn.
    if (paperHeight !== undefined) {
      setSize({ width: element.clientWidth, height: paperHeight });
      return;
    }
    const measure = () => {
      setSize((before) => sizeOf(element, before));
    };
    measure();
    return watchSize(element, measure);
  }, [paperHeight]);
  const lying =
    drawing !== undefined && size !== undefined && areLying(drawing, size.width, size.height) ? drawing : undefined;
  const latest =
    drawing === undefined || result.truncated || result.partial === true || (size?.height ?? 0) < enoughForLatest
      ? undefined
      : latestOf(drawing);
  // Decided once, for the drawing and for what is said of it. Paper does not depend on the screen.
  const width = size?.width ?? 0;
  const pixels = width * (paper === undefined ? Math.max(window.devicePixelRatio || 1, 1) : 2);
  const isCrowded = drawing !== undefined && averagedSeries(drawing, noneHidden, pixels).size > 0;
  // The same set for every width with the same answer, because another one makes the drawing anew.
  const averaged = useMemo(
    () => (drawing === undefined || !isCrowded ? noneHidden : averagedSeries(drawing, hidden, 1)),
    [drawing, hidden, isCrowded],
  );
  const amounts = pie?.slices.flatMap(({ key, value }) => (hidden.has(key) ? [] : [value])) ?? [];
  const total = amounts.reduce((sum, value) => sum + value, 0);
  const decimals = shareDecimals(amounts, total);
  const shareOf = (key: string) => {
    const slice = hidden.has(key) ? undefined : pie?.slices.find((other) => other.key === key);
    return slice && percentage(slice.value, total, decimals);
  };

  const table = useMemo(() => (asTable ? withGoals(result, spec) : result), [asTable, result, spec]);
  let content;
  if (asTable) {
    content =
      paper === undefined ? (
        <ResultsTable result={table} label={label} settings={columns} />
      ) : (
        <PaperTable result={table} label={label} settings={columns} />
      );
  } else if (prepared.state === "empty") {
    content = (
      <EmptyState title="No rows to draw">
        The query ran and returned nothing. Its filters may be too narrow.
      </EmptyState>
    );
  } else if (prepared.state === "waiting") {
    content = <LoadingState>Waiting for all rows</LoadingState>;
  } else if (prepared.state === "loading") {
    content = countriesFailed ? (
      <EmptyState title="The countries could not be loaded">
        Check the connection to the server, and load the page again.
      </EmptyState>
    ) : paper === undefined ? (
      <LoadingState>Loading the countries</LoadingState>
    ) : (
      <p {...waitingMark} />
    );
  } else if (prepared.state === "incompatible") {
    content = <EmptyState title="This chart does not fit the result">{prepared.reason}</EmptyState>;
  } else if (prepared.chart.type === "kpi") {
    content = <Kpi chart={prepared.chart} />;
  } else if (prepared.chart.type === "pivot") {
    content = <Pivot chart={prepared.chart} label={label} />;
  } else if (prepared.chart.type === "map") {
    content = <MapCanvas chart={prepared.chart} hidden={hidden} label={label} />;
  } else if (prepared.chart.type === "funnel") {
    content = <Funnel chart={prepared.chart} />;
  } else if (prepared.chart.type === "gauge") {
    content = <Gauge chart={prepared.chart} />;
  } else if (prepared.chart.type === "sankey") {
    content = <Sankey chart={prepared.chart} />;
  } else if (prepared.chart.type === "treemap") {
    content = <Treemap chart={prepared.chart} />;
  } else if (prepared.chart.type === "sunburst") {
    content = <Sunburst chart={prepared.chart} />;
  } else if (prepared.chart.type === "boxplot") {
    content = <Boxes chart={prepared.chart} />;
  } else if (lying !== undefined) {
    content = <Bars chart={lying} width={size?.width ?? 0} />;
  } else if (size !== undefined && drawing !== undefined) {
    content = (
      <ChartCanvas
        chart={drawing}
        hidden={hidden}
        averaged={averaged}
        events={showsEvents ? (pageEvents?.events ?? noEvents) : noEvents}
      />
    );
  }

  /** What its colours stand for. It cannot be switched off: without a step, the running total would be wrong. */
  const ways =
    drawing === undefined || drawing.type === "pie" || !drawing.legend || drawing.waterfall === undefined
      ? []
      : waterfallLegend(drawing.waterfall);
  const visible = entries.filter(({ key }) => !hidden.has(key)).length;
  /** A pivot table and cohorts are tables. */
  const canPicture = givesFiles && !asTable && prepared.state === "ready" && prepared.chart.type !== "pivot";
  /** Only these need a height of their own. The others are as high as what is in them. */
  const hasHeight = !asTable && prepared.state === "ready" && prepared.chart.type === "kpi";

  const advice = asTable || prepared.state !== "ready" ? undefined : prepared.advice;
  /** A kind that shows only the first row has nothing to lose. */
  const limit =
    asTable || prepared.state !== "ready" || kindOf(spec.type).rows === 1 ? undefined : limitNote(result, "chart");
  const notes =
    asTable || prepared.state !== "ready"
      ? []
      : [
          ...(limit === undefined || limit.isWarning ? [] : [`${limit.text}.`]),
          ...prepared.notes,
          ...(isEdited ? (prepared.hints ?? []) : []),
          ...(drawing === undefined || averagedNote(drawing, hidden, averaged) === ""
            ? []
            : [averagedNote(drawing, hidden, averaged)]),
          // The page says it above its charts, but nothing is above a picture.
          ...(paper?.kind === "picture" && showsEvents ? missingEvents(pageEvents) : []),
          // The latest value says it already.
          ...(drawing === undefined || latest?.before !== undefined || goingOnNote(drawing) === ""
            ? []
            : [goingOnNote(drawing)]),
          ...(drawing === undefined ? [] : outsideNotes(drawing, hidden)),
          ...(drawing !== undefined &&
          drawing.type !== "pie" &&
          lying === undefined &&
          leavesOutNames(drawing, size?.width ?? 0)
            ? [
                `There is no room for every name.${paper === undefined ? " Point at the chart, or show it as a table." : ""}`,
              ]
            : []),
        ];

  return (
    <figure
      ref={figure}
      className={styles.chart}
      data-pie={pie !== undefined || undefined}
      data-paper={paper?.kind}
      data-narrow={(paper !== undefined && pie !== undefined && width > 0 && width < 224) || undefined}
      aria-label={label}
    >
      {latest !== undefined && (
        <p className={styles.latest}>
          <strong>{latest.value}</strong>{" "}
          {latest.before === undefined ? (
            <span>
              {latest.hasLater === true ? "Latest up to now" : "Latest"}, {latest.at}
            </span>
          ) : (
            <span>
              so far in {latest.at}, which is not over yet. {latest.before.at}: {latest.before.value}
            </span>
          )}
        </p>
      )}
      {/* A single series is named by the title of the question. */}
      {(pie !== undefined || entries.length > 1) && (
        <ul className={styles.legend} aria-label="Series">
          {map?.scale !== undefined && (
            <li className={styles.scale} title={map.scale}>
              {map.scale}
            </li>
          )}
          {entries.map(({ key, label: name, color, mark, detail }, index) =>
            paper !== undefined && hidden.has(key) ? null : (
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
                  <span className={styles.key} data-mark={mark} style={{ color: `var(--chart-${String(color)})` }} />
                  <span className={styles.entry}>{name}</span>
                  {detail !== undefined && (
                    <span className={styles.detail}>({width > 0 && width < 260 ? "right" : detail})</span>
                  )}
                  {pie?.labels === true && (
                    <span className={styles.amount}>{pie.format.number(pie.slices[index]?.text ?? "")}</span>
                  )}
                  {pie !== undefined && <span className={styles.share}>{shareOf(key)}</span>}
                </button>
              </li>
            ),
          )}
        </ul>
      )}
      {ways.length > 0 && (
        <ul className={styles.legend} aria-label="Colours">
          {ways.map(({ way, name, color }) => (
            <li key={way} className={styles.meaning}>
              <span
                className={styles.key}
                data-mark={
                  way === "down" &&
                  (width === 0 || areStriped(drawing?.type === "pie" ? [] : (drawing?.waterfall ?? []), width))
                    ? "striped"
                    : "bar"
                }
                style={{ color: `var(--chart-${String(color)})` }}
              />
              {name}
            </li>
          ))}
        </ul>
      )}
      <div
        className={styles.body}
        data-figure={
          (chart?.type === "kpi" || chart?.type === "gauge") && !asTable && paper === undefined ? "" : undefined
        }
      >
        <div
          className={styles.plot}
          style={hasHeight && paper !== undefined ? { minHeight: paper.height, display: "grid" } : undefined}
        >
          <Suspense
            fallback={
              paper !== undefined ? (
                <p {...waitingMark} />
              ) : (
                <LoadingState shape={asTable ? "rows" : "bars"}>
                  {asTable ? "Loading the table" : "Drawing the chart"}
                </LoadingState>
              )
            }
          >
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
          {!asTable && result.truncated && kindOf(spec.type).rows !== 1 && (
            <Badge tone="warning">Drawn from the first {result.rowCount.toLocaleString("en")} rows, more exist</Badge>
          )}
          {limit?.isWarning === true && <Badge tone="warning">{limit.text}</Badge>}
          {!asTable && result.hasGaps === true && <Badge tone="warning">{gapsText}</Badge>}
          {drawing !== undefined && isBlank(drawing, hidden) && (
            <p>Every visible slice is zero, so there is nothing to draw.</p>
          )}
          {advice !== undefined && (
            <div className={styles.advice} role="note">
              <p>{advice.text}</p>
              {onGroup !== undefined &&
                advice.groups.slice(0, 3).map(({ name, heading }) => (
                  <Button
                    key={name}
                    onClick={() => {
                      onGroup(name);
                    }}
                  >{`Group by ${heading}`}</Button>
                ))}
            </div>
          )}
          {notes.map((note) => (
            <p key={note}>{note}</p>
          ))}
          {!asTable && "unplaced" in prepared && <Unplaced names={prepared.unplaced ?? []} />}
          {pictureFailed && <p role="alert">The picture could not be made.</p>}
        </figcaption>
      </div>
      {paper === undefined && (
        <div className={styles.tools}>
          {canPicture && (
            <span className={styles.save}>
              <IconButton
                icon="picture"
                label="Save as a picture"
                pending={picturing !== undefined}
                onClick={() => {
                  const { tiles } = shown?.read() ?? {};
                  setPictureFailed(false);
                  setPicturing({
                    read: () => ({ switchedOff: hidden, colors, ...(tiles === undefined ? {} : { tiles }) }),
                    keep: () => undefined,
                    map: { read: () => maps?.read(), keep: () => undefined },
                  });
                }}
              />
            </span>
          )}
          <IconButton
            icon={asTable ? "chart" : "table"}
            label={asTable ? `Show as ${kindOf(spec.type).drawnAs}` : "Show as table"}
            onClick={() => {
              setAsTable(!asTable);
            }}
          />
        </div>
      )}
      {picturing !== undefined && (
        <Suspense>
          <ErrorBoundary title="The picture could not be made" resetKey={picturing}>
            <ChartPicture
              result={result}
              spec={spec}
              title={label}
              columns={columns}
              shown={picturing}
              onDone={(failed) => {
                setPicturing(undefined);
                setPictureFailed(failed);
              }}
            />
          </ErrorBoundary>
        </Suspense>
      )}
    </figure>
  );
}
