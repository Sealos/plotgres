import { BarChart, LineChart, PieChart as PieSeries, ScatterChart } from "echarts/charts";
import { GridComponent, MarkLineComponent, TooltipComponent } from "echarts/components";
import { type EChartsType, init, use as register } from "echarts/core";
import { LabelLayout } from "echarts/features";
import { CanvasRenderer, SVGRenderer } from "echarts/renderers";
import { type KeyboardEvent, use, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import { useColors } from "../theme/theme";
import styles from "./Chart.module.css";
import { linesOf } from "./eventArea";
import { type ChartEvent, type EventGroup, placeEvents } from "./events";
import { EventLines, type PlotArea } from "./EventLines";
import { describeChart, type Drawing, type PieChart } from "./model";
import { layoutOf, pieOption, seriesOption } from "./options";
import { PaperCanvas } from "./PaperCanvas";
import { PaperContext } from "./paper";
import { PartContext, type ScreenPoint } from "./part";
import {
  describePlace,
  isVisible,
  nearestIndex,
  nearestSeries,
  nextPlace,
  partOfPlace,
  type PartPlace,
  seriesOfId,
} from "./pressed";
import { readColors } from "./readColors";
import { type Size, sizeOf, watchSize } from "./watchSize";

register([
  LineChart,
  BarChart,
  PieSeries,
  ScatterChart,
  GridComponent,
  MarkLineComponent,
  TooltipComponent,
  LabelLayout,
  CanvasRenderer,
  SVGRenderer,
]);

export interface ChartCanvasProps {
  chart: Drawing;
  hidden: ReadonlySet<string>;
  /** The lines that show averages, see averagedSeries. */
  averaged: ReadonlySet<string>;
  /** What happened, for a chart over time. */
  events: readonly ChartEvent[];
}

/** The part of a chart that needs ECharts. Only Chart.tsx imports it, lazily. */
export default function ChartCanvas(props: ChartCanvasProps) {
  return use(PaperContext) === undefined ? <ScreenCanvas {...props} /> : <PaperCanvas {...props} />;
}

function ScreenCanvas({ chart, hidden, averaged, events }: ChartCanvasProps) {
  const container = useRef<HTMLDivElement>(null);
  const instance = useRef<EChartsType>(undefined);
  /** What is on the canvas. Until there is something, ECharts can neither find places nor show a tooltip. */
  const drawn = useRef<Drawing>(undefined);
  const [size, setSize] = useState<Size>({ width: 0, height: 0 });
  const { width, height } = size;
  const theme = useColors();
  const placed = useMemo(() => placeEvents(chart, events), [chart, events]);
  const [lines, setLines] = useState<{ groups: readonly EventGroup[]; area: PlotArea }>();

  useEffect(() => {
    const element = container.current;
    if (element === null) {
      return;
    }
    const created = init(element);
    instance.current = created;
    const stop = watchSize(element, () => {
      created.resize();
      setSize((before) => sizeOf(element, before));
    });
    return () => {
      stop();
      created.dispose();
    };
  }, []);

  /** ECharts stretches a chart by itself. It is made again only for a size that changes what is in it, such as the number of dates. */
  const layout = width === 0 ? undefined : layoutOf(chart, width, height, hidden);
  const latestSize = useRef(size);
  useLayoutEffect(() => {
    latestSize.current = size;
  });
  /** The colours of the theme. To ask the browser for them takes longer than everything else here. */
  const read = useRef<{ theme: string; colors: ReturnType<typeof readColors> }>(undefined);
  useEffect(() => {
    const element = container.current;
    if (element === null || layout === undefined) {
      return;
    }
    const { width, height } = latestSize.current;
    if (read.current?.theme !== theme) {
      read.current = { theme, colors: readColors(element) };
    }
    const { colors } = read.current;
    // Only new data moves, not a change of size or theme.
    const animate = drawn.current !== chart && !window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    const option =
      chart.type === "pie"
        ? pieOption(chart, hidden, colors, animate)
        : seriesOption(chart, hidden, colors, width, animate, height, averaged, placed.length > 0);
    instance.current?.setOption(option, { notMerge: true });
    drawn.current = chart;
  }, [chart, hidden, averaged, theme, layout, placed]);
  // After the effect above, and also when only the size changed: only ECharts knows where its axes are, and it knows once it has drawn them.
  useEffect(() => {
    if (drawn.current !== undefined) {
      setLines(
        instance.current === undefined || placed.length === 0
          ? undefined
          : linesOf(instance.current, placed, width, height),
      );
    }
  }, [chart, hidden, averaged, theme, width, height, placed]);

  const handler = use(PartContext);
  /** Where the keyboard is, in the chart that it was in. */
  const [reached, setReached] = useState<{ chart: Drawing; place: PartPlace }>();
  const current = reached?.chart === chart && isVisible(chart, hidden, reached.place) ? reached.place : undefined;
  const latest = useRef<(place: PartPlace | undefined, at: ScreenPoint, pressed?: Partial<Pressed>) => void>(undefined);
  useLayoutEffect(() => {
    latest.current = (place, at, pressed) => {
      const part = place && partOfPlace(chart, place);
      if (part !== undefined) {
        endTouch(pressed);
        instance.current?.dispatchAction({ type: "hideTip" });
        handler?.choose(part, at);
      }
    };
  });
  const isActive = handler !== undefined;
  useEffect(() => {
    const [created, element] = [instance.current, container.current];
    if (created === undefined || element === null || !isActive) {
      return;
    }
    /** The press that a mark has answered. ECharts tells of it before the canvas does. Lines and areas have no mark there. */
    let answered: unknown;
    const press = (event: Pressed) => {
      const { offsetX, offsetY } = event;
      const { left, top } = element.getBoundingClientRect();
      if (drawn.current !== undefined && chart.type !== "pie" && chart.type !== "scatter" && answered !== event) {
        latest.current?.(
          placeBeside(created, chart, hidden, offsetX, offsetY),
          { x: left + offsetX, y: top + offsetY },
          event,
        );
      }
    };
    const pressMark = ({
      componentType,
      dataIndex,
      seriesId,
      event,
    }: {
      componentType?: string;
      dataIndex?: number;
      seriesId?: string;
      event?: Partial<Pressed>;
    }) => {
      // Of a line, the place decides, and not the mark that happens to be near.
      if (componentType !== "series" || dataIndex === undefined || chart.type === "line" || chart.type === "area") {
        return;
      }
      answered = event;
      const { left, top } = element.getBoundingClientRect();
      const [x, y] = [event?.offsetX ?? 0, event?.offsetY ?? 0];
      const place =
        chart.type === "pie"
          ? { index: shownSlices(chart, hidden)[dataIndex] ?? -1, series: 0 }
          : { index: dataIndex, series: seriesOfId(chart, seriesId) };
      latest.current?.(place, { x: left + x, y: top + y }, event);
    };
    /** A line is too thin to say by itself that it can be pressed. */
    const point = ({ offsetX, offsetY }: { offsetX: number; offsetY: number }) => {
      const place =
        drawn.current === undefined || chart.type === "pie" || chart.type === "scatter"
          ? undefined
          : placeBeside(created, chart, hidden, offsetX, offsetY);
      if (place !== undefined && partOfPlace(chart, place) !== undefined) {
        canvas.setCursorStyle("pointer");
      }
    };
    const canvas = created.getZr();
    canvas.on("mousemove", point);
    canvas.on("click", press);
    created.on("click", pressMark);
    return () => {
      canvas.off("mousemove", point);
      canvas.off("click", press);
      created.off("click", pressMark);
    };
  }, [chart, hidden, isActive]);

  const canvas = <div ref={container} role="img" aria-label={describeChart(chart, hidden)} className={styles.canvas} />;
  /** Shows the tooltip of a part, as pointing at it does. */
  const show = (place: PartPlace | undefined) => {
    const created = instance.current;
    if (created === undefined || created.isDisposed() || drawn.current === undefined) {
      return;
    }
    const dataIndex =
      place === undefined ? -1 : chart.type === "pie" ? shownSlices(chart, hidden).indexOf(place.index) : place.index;
    created.dispatchAction(
      place === undefined
        ? { type: "hideTip" }
        : {
            type: "showTip",
            seriesIndex: chart.type === "pie" ? 0 : drawnIndex(created, chart, place.series),
            dataIndex,
          },
    );
  };
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.altKey || event.ctrlKey || event.metaKey) {
      return;
    }
    if (["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End"].includes(event.key)) {
      event.preventDefault();
      const next = nextPlace(chart, hidden, current, event.key);
      setReached(next && { chart, place: next });
      show(next);
    } else if ((event.key === "Enter" || event.key === " ") && isActive && current !== undefined) {
      event.preventDefault();
      const { left, top } = event.currentTarget.getBoundingClientRect();
      show(undefined);
      latest.current?.(current, {
        x: left + placeOnScreen(drawn.current === undefined ? undefined : instance.current, chart, current),
        y: top + Math.min(height / 3, 80),
      });
    }
  };
  const hasEvents = lines !== undefined && lines.groups.length > 0;
  // Everybody can read the values with the keyboard, also where a part leads nowhere.
  return (
    <div className={styles.drawing}>
      <div
        className={styles.canvas}
        data-parts
        role="application"
        aria-roledescription="parts of a chart"
        aria-label={`Parts of the chart. The arrow keys go through them${isActive ? `, and Enter does this: ${handler.action}` : ""}.${hasEvents ? " The events are the next stop of the Tab key." : ""}`}
        tabIndex={0}
        onKeyDown={onKeyDown}
        onBlur={() => {
          show(undefined);
        }}
      >
        {canvas}
        <span className="visually-hidden" role="status">
          {current === undefined ? "" : describePlace(chart, current)}
        </span>
      </div>
      {/* Beside the parts and not among them: the arrow keys go through one or the other, and a press on a mark is no press on a bar. */}
      {hasEvents && <EventLines {...lines} />}
    </div>
  );
}

/** What the canvas tells of a press. */
interface Pressed {
  offsetX: number;
  offsetY: number;
  event?: unknown;
}

/**
 * ECharts answers a touch as soon as it ends. The browser then sends the events of a mouse as well, and they would close the
 * menu that just opened, as any press beside it does.
 */
function endTouch(pressed: Partial<Pressed> | undefined) {
  if (pressed?.event instanceof Event && pressed.event.type === "touchend" && pressed.event.cancelable) {
    pressed.event.preventDefault();
    // Those events would also have taken the focus from a field, and the keyboard of a phone off the screen.
    if (document.activeElement instanceof HTMLElement) {
      document.activeElement.blur();
    }
  }
}

/** The places of the slices that are drawn. */
const shownSlices = ({ slices }: PieChart, hidden: ReadonlySet<string>) =>
  [...slices.keys()].filter((index) => !hidden.has(slices[index]?.key ?? ""));

/** The place of a series among those that are drawn. */
function drawnIndex(created: EChartsType, chart: Extract<Drawing, { series: unknown }>, at: number): number {
  const drawn = (created.getOption() as { series?: readonly { id?: string }[] }).series ?? [];
  return Math.max(
    drawn.findIndex(({ id }) => seriesOfId(chart, id) === at),
    0,
  );
}

/** What is nearest to a point of the canvas that has no mark, or undefined outside of the axes. */
function placeBeside(
  created: EChartsType,
  chart: Extract<Drawing, { series: unknown }>,
  hidden: ReadonlySet<string>,
  x: number,
  y: number,
): PartPlace | undefined {
  if (!created.containPixel("grid", [x, y])) {
    return undefined;
  }
  const [place] = [created.convertFromPixel({ xAxisIndex: 0 }, x)].flat();
  if (typeof place !== "number" || Number.isNaN(place)) {
    return undefined;
  }
  const index = chart.xAxis === "category" ? Math.round(place) : nearestIndex(chart.x, place);
  const shown = chart.series.filter(({ key }) => !hidden.has(key));
  // Bars side by side have to be hit. Above a single one, or a stack, there is no doubt which position is meant.
  if (chart.type === "bar" && shown.filter(({ overBars }) => !overBars).length > 1 && !chart.stacked) {
    return undefined;
  }
  const series = nearestSeries(chart, hidden, index, y, (value, right) =>
    created.convertToPixel({ yAxisIndex: right ? 1 : 0 }, value),
  );
  return series < 0 ? undefined : { index, series };
}

/** How far from the left a part is, for the menu that the keyboard opens. */
function placeOnScreen(created: EChartsType | undefined, chart: Drawing, { index }: PartPlace): number {
  if (created === undefined || chart.type === "pie") {
    return (created?.getWidth() ?? 0) / 2;
  }
  const at = created.convertToPixel(
    { xAxisIndex: 0 },
    chart.xAxis === "category" ? index : Number(chart.x[index] ?? 0),
  );
  return Number.isNaN(at) ? 0 : at;
}
