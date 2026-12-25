import { expect, it } from "vitest";

import type { Visualization } from "../api/types";
import { tableVisualization, toChartSpec } from "../questions/visualization";
import { type ResultColumn, resultFromColumns, type Value } from "../results/resultSet";
import { prepareChart, type PreparedChart } from "./model";
import saved from "./pictureCases.json";

// The pictures of charts in an email are drawn by internal/reports. Its tests have the same cases, so that a picture never
// shows another chart than the app. Dates are in one style, because the languages differ.
interface Case {
  name: string;
  visualization: Pick<Visualization, "type" | "x_column"> & {
    series: readonly (string | { column: string; label?: string; color?: number; as_line?: boolean; right_axis?: boolean })[];
    goals?: readonly { label?: string; value?: number; column?: string }[];
  };
  columns: readonly ResultColumn[];
  rows: readonly (readonly Value[])[];
  /** null if there is nothing to draw. */
  drawn: unknown;
}
const cases = saved as unknown as readonly Case[];

/** What decides a picture. */
function seen(prepared: PreparedChart): unknown {
  if (prepared.state !== "ready") {
    return null;
  }
  const { chart } = prepared;
  if (chart.type === "pie") {
    return { slices: chart.slices.map(({ label, value, text, color }) => ({ label, value, text, color: color === "other" ? 0 : color })) };
  }
  if (chart.type !== "line" && chart.type !== "area" && chart.type !== "bar") {
    throw new Error(chart.type);
  }
  return {
    form: chart.type,
    at: chart.xAxis === "category" ? null : chart.x,
    names: chart.x.map((_, index) => chart.xText(index)),
    series: chart.series.map(({ label, color, numbers, valueAt, overBars, right, stacks }) => ({
      label, color: color === "other" ? 0 : color, numbers, texts: numbers.map((_, index) => valueAt(index) ?? null), line: overBars, right, stacks,
    })),
    goals: chart.goals.map(({ label, numbers, constant }) => ({ label, numbers, constant: constant ?? null })),
  };
}

it.each(cases)("knows what a picture shows: $name", ({ visualization: { series, goals = [], ...chosen }, columns, rows, drawn }) => {
  const spec = toChartSpec({
    ...tableVisualization, show_totals: true, date_style: "iso", ...chosen,
    series: series.map((item) => ({ label: "", color: null, as_line: false, right_axis: false, ...(typeof item === "string" ? { column: item } : item) })),
    goals: goals.map((goal) => ({ label: "", value: null, column: null, right_axis: false, ...goal })),
  });
  if (spec === undefined) {
    throw new Error("A table is not a chart");
  }
  expect(seen(prepareChart(resultFromColumns(columns, columns.map((_, column) => rows.map((row) => row[column] ?? null))), spec))).toEqual(drawn);
});
