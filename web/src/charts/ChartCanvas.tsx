import { BarChart, LineChart, PieChart as PieSeries, ScatterChart } from "echarts/charts";
import { GridComponent, TooltipComponent } from "echarts/components";
import { type EChartsType, init, use as register } from "echarts/core";
import { CanvasRenderer } from "echarts/renderers";
import { useEffect, useRef, useState } from "react";

import type { ResultSet } from "../results/resultSet";
import { useTheme } from "../theme/theme";
import styles from "./Chart.module.css";
import { describeChart, type PieChart, type SeriesChart } from "./model";
import { type ChartColors, pieOption, seriesOption } from "./options";

register([LineChart, BarChart, PieSeries, ScatterChart, GridComponent, TooltipComponent, CanvasRenderer]);

/** Lets the browser turn the variables into colours for the theme of `parent`. */
function readColors(parent: HTMLElement): ChartColors {
  const probe = document.createElement("span");
  // With reduced motion, base.css gives every element a very short transition instead of
  // none. The colour would then still be the one before, for every variable.
  probe.style.setProperty("transition", "none", "important");
  parent.append(probe);
  const read = (variable: string) => {
    probe.style.color = `var(${variable})`;
    return getComputedStyle(probe).color;
  };
  const colors: ChartColors = {
    series: {
      1: read("--chart-1"),
      2: read("--chart-2"),
      3: read("--chart-3"),
      4: read("--chart-4"),
      5: read("--chart-5"),
      6: read("--chart-6"),
      7: read("--chart-7"),
      8: read("--chart-8"),
      other: read("--chart-other"),
    },
    surface: read("--color-surface"),
    text: read("--color-text"),
    muted: read("--color-text-muted"),
    line: read("--color-border"),
    axis: read("--color-control-border"),
    font: getComputedStyle(probe).fontFamily,
  };
  probe.remove();
  return colors;
}

interface ChartCanvasProps {
  chart: SeriesChart | PieChart;
  result: ResultSet;
  hidden: ReadonlySet<string>;
  /** Of a pie that has labels. */
  radius?: number | undefined;
}

/** The part of a chart that needs ECharts. Only Chart.tsx imports it, lazily. */
export default function ChartCanvas({ chart, result, hidden, radius }: ChartCanvasProps) {
  const container = useRef<HTMLDivElement>(null);
  const instance = useRef<EChartsType>(undefined);
  const drawn = useRef<SeriesChart | PieChart>(undefined);
  const [width, setWidth] = useState(0);
  const theme = useTheme();

  useEffect(() => {
    const element = container.current;
    if (element === null) {
      return;
    }
    const created = init(element);
    instance.current = created;
    const observer = new ResizeObserver(() => {
      created.resize();
      setWidth(element.clientWidth);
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
        ? pieOption(chart, hidden, colors, animate, radius)
        : seriesOption(chart, result, hidden, colors, width, animate);
    instance.current?.setOption(option, { notMerge: true });
    drawn.current = chart;
  }, [chart, result, hidden, radius, theme, width]);

  return <div ref={container} role="img" aria-label={describeChart(chart, hidden)} className={styles.canvas} />;
}
