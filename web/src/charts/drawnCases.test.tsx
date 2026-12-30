import { expect, it } from "vitest";

import type { Visualization } from "../api/types";
import { tableVisualization, toChartSpec } from "../questions/visualization";
import { resultFromColumns, type ResultSet, type Value } from "../results/resultSet";
import saved from "./drawnCases.json";
import { readCountries } from "./countries";
import shapes from "./countries.json";
import { prepareChart, type PreparedChart } from "./model";
import type { TreePart } from "./treeModel";

// Visitors with a public link get only what a chart draws. The server decides that with
// questions.Visualization.Drawn, whose test has the same cases: a chart needs all of it, and nothing else.
interface Case {
  name: string;
  visualization: Pick<Visualization, "type"> &
    Partial<
      Pick<
        Visualization,
        | "x_column"
        | "group_column"
        | "level_columns"
        | "compare_column"
        | "latitude_column"
        | "longitude_column"
        | "size_column"
      >
    > & { series: readonly string[]; goals?: readonly string[] };
  /** null if the chart cannot be drawn. */
  columns: readonly string[] | null;
  rows?: number;
}
const countries = readCountries(shapes);
const cases = saved as unknown as readonly Case[];

/** The result has these columns, with whole numbers in those that have no type here. */
const whole = [
  "secret",
  "day",
  "city",
  "orders",
  "returns",
  "target",
  "m1",
  "m2",
  "m3",
  "m4",
  "m5",
  "m6",
  "m7",
  "m8",
  "m9",
  "twice",
  "twice",
  "place",
  "north",
  "east",
  "land",
  "cohort",
  "people_in_cohort",
  "periods_later",
  "people",
  "percent",
  "is_over",
  "low",
  "q1",
  "median",
  "q3",
  "high",
  "outliers",
  "outlier_count",
  "value_count",
  "bin_from",
  "bin_to",
];
const types: Record<string, string> = {
  land: "text",
  secret: "text",
  day: "date",
  city: "text",
  place: "geometry",
  cohort: "date",
  is_over: "boolean",
  outliers: "double precision[]",
};
const texts: Record<string, readonly Value[]> = {
  land: ["DE", "FRA", "Italy", "724"],
  target: ["7", "7", "8", "8"],
  secret: ["a", "b", "c", "d"],
  day: ["2026-01-01", "2026-01-01", "2026-01-02", "2026-01-02"],
  city: ["Rome", "Bern", "Rome", "Bern"],
  place: [1, 2, 3, 4].map((n) => `{"type":"Point","coordinates":[${String(n)},50]}`),
  north: ["51", "52", "53", "54"],
  east: ["1", "2", "3", "4"],
  cohort: ["2026-01-01", "2026-01-01", "2026-02-01", "2026-02-01"],
  periods_later: ["0", "1", "0", "1"],
  is_over: ["t", "t", "t", "f"],
  bin_from: ["10", "20", "30", "50"],
  bin_to: ["20", "30", "40", "60"],
  low: ["1", "2", "3", "4"],
  q1: ["11", "12", "13", "14"],
  median: ["21", "22", "23", "24"],
  q3: ["31", "32", "33", "34"],
  high: ["41", "42", "43", "44"],
  outliers: ["{}", "{90}", "{}", "{-5,-6}"],
  outlier_count: ["0", "1", "0", "2"],
};

function resultOf(names: readonly string[], rows: number): ResultSet {
  return resultFromColumns(
    names.map((name) => ({ name, type: types[name] ?? "integer" })),
    names.map((name) =>
      (texts[name] ?? [1, 2, 3, 4].map((row) => String(row * 100 + whole.indexOf(name)))).slice(0, rows),
    ),
  );
}

const treeOf = (parts: readonly TreePart[]): unknown[] =>
  parts.map(({ label, text, ofWhole, ofParent, color, children }) => [
    label,
    text,
    ofWhole,
    ofParent,
    color,
    treeOf(children),
  ]);

/** What a person sees of a chart. */
function seen(prepared: PreparedChart): unknown {
  if (prepared.state !== "ready") {
    return prepared.state;
  }
  const { chart } = prepared;
  switch (chart.type) {
    case "kpi":
      return [chart.label, chart.value, chart.compare];
    case "pie":
      return chart.slices.map(({ label, value, text, color }) => [label, value, text, color]);
    case "pivot":
      return chart.rows.map((row) =>
        chart.columns.map((column) =>
          chart.values.map((name, value) => [row.label, column.label, name, chart.cell(row, column, value)]),
        ),
      );
    case "funnel":
      return chart.steps.map(({ label, value, ofFirst, ofBefore }) => [label, value, ofFirst, ofBefore]);
    case "sunburst":
    case "treemap":
      return [chart.levels, chart.total, treeOf(chart.parts)];
    case "gauge":
      return [chart.label, chart.value, chart.goal, chart.low, chart.high];
    case "boxplot":
      return chart.boxes.map(({ part, ...box }) => [box, part.rows]);
    case "sankey":
      return [
        chart.nodes.map(({ label, text }) => [label, text]),
        chart.flows.map(({ from, to, text, share, isBack }) => [from, to, text, share, isBack]),
      ];
    case "map":
      return chart.places.map((place) => [place.shapes, place.group.label, place.size, chart.describe(place)]);
    default:
      return [...chart.series, ...chart.goals].map(({ label, valueAt }) => [
        label,
        chart.x.map((_, index) => [chart.xText(index), valueAt(index)]),
      ]);
  }
}

it.each(cases)(
  "knows what is drawn of $name",
  ({ visualization: { series, goals = [], ...chosen }, columns, rows = 0 }) => {
    const spec = toChartSpec({
      ...tableVisualization,
      x_column: null,
      group_column: null,
      level_columns: [],
      compare_column: null,
      combine: "sum",
      stacked: false,
      show_legend: true,
      show_labels: false,
      show_totals: true,
      x_title: "",
      y_title: "",
      y_min: null,
      y_max: null,
      number_style: "plain",
      decimals: null,
      number_prefix: "",
      number_suffix: "",
      date_style: "iso",
      columns: [],
      ...chosen,
      series: series.map((column) => ({ column, label: "", color: null })),
      goals: goals.map((column) => ({ label: "", value: null, column, right_axis: false })),
    });
    if (spec === undefined) {
      throw new Error("A table is not a chart");
    }
    // Other kinds draw no result that has all columns of cohorts, see fitsCohorts.
    const all = prepareChart(
      resultOf(spec.type === "cohort" ? whole : whole.filter((name) => name !== "is_over"), 4),
      spec,
      undefined,
      countries,
    );
    if (columns === null) {
      expect(all.state).toBe("incompatible");
      return;
    }
    expect(all.state).toBe("ready");
    expect(seen(prepareChart(resultOf(columns, rows), spec, undefined, countries))).toEqual(seen(all));
    for (const left of columns) {
      expect(
        prepareChart(
          resultOf(
            columns.filter((name) => name !== left),
            rows,
          ),
          spec,
          undefined,
          countries,
        ).state,
      ).toBe("incompatible");
    }
    expect(seen(prepareChart(resultOf(columns, rows - 1), spec, undefined, countries))).not.toEqual(seen(all));
  },
);
