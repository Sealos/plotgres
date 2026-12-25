import { BarChart, LineChart, PieChart as PieSeries, ScatterChart } from "echarts/charts";
import { GridComponent, MarkLineComponent, TooltipComponent } from "echarts/components";
import { type EChartsType, init, use as register } from "echarts/core";
import { LabelLayout } from "echarts/features";
import { CanvasRenderer } from "echarts/renderers";
import { useEffect, useRef, useState } from "react";

import { useColors } from "../theme/theme";
import styles from "./Chart.module.css";
import { describeChart, type Drawing } from "./model";
import { pieOption, seriesOption } from "./options";
import { readColors } from "./readColors";

register([LineChart, BarChart, PieSeries, ScatterChart, GridComponent, MarkLineComponent, TooltipComponent, LabelLayout, CanvasRenderer]);

interface ChartCanvasProps {
  chart: Drawing;
  hidden: ReadonlySet<string>;
  /** The lines that show averages, see averagedSeries. */
  averaged: ReadonlySet<string>;
}

/** The part of a chart that needs ECharts. Only Chart.tsx imports it, lazily. */
export default function ChartCanvas({ chart, hidden, averaged }: ChartCanvasProps) {
  const container = useRef<HTMLDivElement>(null);
  const instance = useRef<EChartsType>(undefined);
  const drawn = useRef<Drawing>(undefined);
  const [{ width, height }, setSize] = useState({ width: 0, height: 0 });
  const theme = useColors();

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
        : seriesOption(chart, hidden, colors, width, animate, height, averaged);
    instance.current?.setOption(option, { notMerge: true });
    drawn.current = chart;
  }, [chart, hidden, averaged, theme, width, height]);

  return <div ref={container} role="img" aria-label={describeChart(chart, hidden)} className={styles.canvas} />;
}
