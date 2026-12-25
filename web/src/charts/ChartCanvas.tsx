import { BarChart, LineChart, PieChart as PieSeries, ScatterChart } from "echarts/charts";
import { GridComponent, MarkLineComponent, TooltipComponent } from "echarts/components";
import { type EChartsType, init, use as register } from "echarts/core";
import { LabelLayout } from "echarts/features";
import { CanvasRenderer } from "echarts/renderers";
import { useEffect, useMemo, useRef, useState } from "react";

import { useTheme } from "../theme/theme";
import styles from "./Chart.module.css";
import { type ChartEvent, type EventGroup, groupEvents, type PlacedEvent, placeEvents } from "./events";
import { EventLines, markSize, type PlotArea } from "./EventLines";
import { describeChart, type Drawing } from "./model";
import { pieOption, seriesOption } from "./options";
import { readColors } from "./readColors";

register([LineChart, BarChart, PieSeries, ScatterChart, GridComponent, MarkLineComponent, TooltipComponent, LabelLayout, CanvasRenderer]);

interface ChartCanvasProps {
  chart: Drawing;
  hidden: ReadonlySet<string>;
  /** The lines that show averages, see averagedSeries. */
  averaged: ReadonlySet<string>;
  /** What happened, for a chart over time. */
  events: readonly ChartEvent[];
}

/** The part of a chart that needs ECharts. Only Chart.tsx imports it, lazily. */
export default function ChartCanvas({ chart, hidden, averaged, events }: ChartCanvasProps) {
  const container = useRef<HTMLDivElement>(null);
  const instance = useRef<EChartsType>(undefined);
  const drawn = useRef<Drawing>(undefined);
  const [{ width, height }, setSize] = useState({ width: 0, height: 0 });
  const theme = useTheme();
  const placed = useMemo(() => placeEvents(chart, events), [chart, events]);
  const [lines, setLines] = useState<{ groups: readonly EventGroup[]; area: PlotArea }>();

  useEffect(() => {
    const element = container.current;
    if (element === null) {
      return;
    }
    const created = init(element);
    instance.current = created;
    const observer = new ResizeObserver(() => {
      created.resize();
      setSize({ width: element.clientWidth, height: element.clientHeight });
    });
    observer.observe(element);
    return () => {
      observer.disconnect();
      created.dispose();
    };
  }, []);

  useEffect(() => {
    const element = container.current;
    if (element === null || width === 0) {
      return;
    }
    const colors = readColors(element);
    // Only new data moves, not a change of size or theme.
    const animate = drawn.current !== chart && !window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    const option =
      chart.type === "pie"
        ? pieOption(chart, hidden, colors, animate)
        : seriesOption(chart, hidden, colors, width, animate, height, averaged, placed.length > 0);
    instance.current?.setOption(option, { notMerge: true });
    drawn.current = chart;
    // Only ECharts knows where its axes are, and it knows once it has drawn them.
    setLines(instance.current === undefined || placed.length === 0 ? undefined : linesOf(instance.current, placed, width, height));
  }, [chart, hidden, averaged, theme, width, height, placed]);

  return (
    <div className={styles.drawing}>
      <div ref={container} role="img" aria-label={describeChart(chart, hidden)} className={styles.canvas} />
      {lines !== undefined && lines.groups.length > 0 && <EventLines {...lines} />}
    </div>
  );
}

/** Where the lines of events go on the canvas. */
function linesOf(created: EChartsType, placed: readonly PlacedEvent[], width: number, height: number): { groups: readonly EventGroup[]; area: PlotArea } {
  const leftOf = (at: number) => created.convertToPixel({ xAxisIndex: 0 }, at);
  const found = placed.flatMap((each) => {
    // Between two categories, ECharts knows no place.
    const left = (leftOf(Math.floor(each.at)) + leftOf(Math.ceil(each.at))) / 2;
    return Number.isFinite(left) ? [{ left, placed: each }] : [];
  });
  return { groups: groupEvents(found, markSize), area: areaOf(created, found[0]?.left ?? width / 2, height) };
}

/** The top and the bottom of the axes. The middle of the canvas is always between them. */
function areaOf(created: EChartsType, x: number, height: number): PlotArea {
  const isInside = (y: number) => created.containPixel("grid", [x, y]);
  const edge = (outside: number) => {
    let [inner, outer] = [height / 2, outside];
    while (Math.abs(inner - outer) > 0.5) {
      const middle = (inner + outer) / 2;
      [inner, outer] = isInside(middle) ? [middle, outer] : [inner, middle];
    }
    return inner;
  };
  return { top: edge(0), bottom: edge(height) };
}
