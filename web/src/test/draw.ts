import { BarChart, LineChart, ScatterChart } from "echarts/charts";
import { GridComponent, MarkLineComponent, TooltipComponent } from "echarts/components";
import { init, setPlatformAPI, use as register } from "echarts/core";
import { LabelLayout } from "echarts/features";
import { SVGRenderer } from "echarts/renderers";

import { type ChartSpec, prepareChart, type SeriesChart } from "../charts/model";
import { type ChartColors, seriesOption } from "../charts/options";
import { type ResultSet, resultFromColumns, type Value } from "../results/resultSet";

register([
  LineChart,
  BarChart,
  ScatterChart,
  GridComponent,
  MarkLineComponent,
  TooltipComponent,
  LabelLayout,
  SVGRenderer,
]);
// jsdom has no canvas. ECharts then takes the width of letters from a table.
setPlatformAPI({ createCanvas: () => ({ getContext: () => null }) as unknown as HTMLCanvasElement });

export const testColors: ChartColors = {
  series: {
    1: "#111111",
    2: "#222222",
    3: "#333333",
    4: "#444444",
    5: "#555555",
    6: "#666666",
    7: "#777777",
    8: "#888888",
    other: "#999999",
  },
  surface: "#ffffff",
  text: "#000001",
  muted: "#000002",
  line: "#000003",
  axis: "#000004",
  font: "sans-serif",
};

/** A result from its rows, such as `rowsOf({ day: "date", n: "integer" }, ["2026-01-01", "5"])`. */
export const rowsOf = (columns: Record<string, string>, ...rows: readonly (readonly Value[])[]): ResultSet =>
  resultFromColumns(
    Object.entries(columns).map(([name, type]) => ({ name, type })),
    Object.keys(columns).map((_, column) => rows.map((row) => row[column] ?? null)),
  );

interface Text {
  text: string;
  x: number;
  y: number;
}

/**
 * Draws a chart with ECharts as SVG, without a browser, and reads the texts back. This finds
 * what the model and the options do not show: which ticks there are, and what they say.
 */
export function draw(result: ResultSet, spec: ChartSpec, { width = 700, hidden = [] as readonly string[] } = {}) {
  const prepared = prepareChart(result, spec);
  if (prepared.state !== "ready") {
    throw new Error(prepared.state === "incompatible" ? prepared.reason : prepared.state);
  }
  const chart = prepared.chart as SeriesChart;
  const instance = init(null, null, { renderer: "svg", ssr: true, width, height: 400 });
  instance.setOption(seriesOption(chart, new Set(hidden), testColors, width, false));
  const page = new DOMParser().parseFromString(instance.renderToSVGString(), "image/svg+xml");
  instance.dispose();
  const texts = [...page.querySelectorAll("text")].map(
    (element): Text & { color: string | null; anchor: string | null } => {
      const [x = 0, y = 0] = (/translate\(([^)]*)\)/.exec(element.getAttribute("transform") ?? "")?.[1] ?? "")
        .split(/[ ,]+/)
        .map(Number);
      return {
        text: element.textContent,
        x,
        y,
        color: element.getAttribute("fill"),
        anchor: element.getAttribute("text-anchor"),
      };
    },
  );
  const ofAxes = texts.filter(({ color }) => color === testColors.muted);
  const upwards = (side: string) => ofAxes.filter(({ anchor }) => anchor === side).sort((a, b) => b.y - a.y);
  return {
    chart,
    notes: prepared.notes,
    /** How many areas are filled. */
    areas: [...page.querySelectorAll("path")].filter((path) => path.getAttribute("fill-opacity") === "0.45").length,
    /** From the bottom to the top. */
    vertical: upwards("end"),
    /** The same of the axis on the right. */
    right: upwards("start"),
    /** From left to right. */
    horizontal: ofAxes.filter(({ anchor }) => anchor === "middle").sort((a, b) => a.x - b.x),
    /** The values beside or inside their marks. */
    labels: texts.filter(({ color, x }) => color !== testColors.muted && x >= 0),
  };
}

/**
 * How far a tick is from where its own text says that it is, in pixels, at most. The first and the
 * last one decide the scale, so a wrong text anywhere shows. `read` turns a text into its number.
 */
export function largestError(ticks: readonly Text[], read: (text: string) => number): number {
  const [first, last] = [ticks[0], ticks.at(-1)];
  if (first === undefined || last === undefined || first === last) {
    throw new Error("There are not enough ticks");
  }
  const [low, high] = [read(first.text), read(last.text)];
  return Math.max(
    ...ticks.map(({ text, y }) => Math.abs(first.y + ((read(text) - low) / (high - low)) * (last.y - first.y) - y)),
  );
}
