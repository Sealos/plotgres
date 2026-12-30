import { expect, it } from "vitest";

import type { Visualization } from "../api/types";
import { tableVisualization, toChartSpec } from "../questions/visualization";
import { type ResultColumn, resultFromColumns, type Value } from "../results/resultSet";
import { allCountries } from "./countries";
import { placeFlows } from "./flowLayout";
import { prepareChart, type PreparedChart } from "./model";
import type { TreePart } from "./treeModel";
import saved from "./pictureCases.json";

// The pictures of charts in an email are drawn by internal/reports. Its tests have the same cases, so that a picture never
// shows another chart than the app. Dates are in one style, because the languages differ.
interface Case {
  name: string;
  visualization: Pick<Visualization, "type" | "x_column"> &
    Partial<Pick<Visualization, "show_totals">> & {
      series: readonly (
        | string
        | { column: string; label?: string; color?: number; as_line?: boolean; right_axis?: boolean }
      )[];
      goals?: readonly { label?: string; value?: number; column?: string }[];
      ranges?: Visualization["ranges"];
    };
  columns: readonly ResultColumn[];
  rows: readonly (readonly Value[])[];
  /** null if there is nothing to draw. */
  drawn: unknown;
}
const cases = saved as unknown as readonly Case[];
const countries = allCountries();

const stepOf = (color: unknown) =>
  typeof color === "string" && color.startsWith("step-") ? Number(color.slice(5)) : 0;

/** The rows of a part are those that somebody sees who presses it. */
const treeOf = (parts: readonly TreePart[]): unknown[] =>
  parts.map(({ label, text, size, ofWhole, ofParent = "", color, children, part }) => ({
    label,
    text,
    size,
    ofWhole,
    ofParent,
    color: color === "other" ? 0 : color,
    rows: [...part.rows].sort((a, b) => a - b),
    parts: treeOf(children),
  }));

/** What decides a picture. */
function seen(prepared: PreparedChart): unknown {
  if (prepared.state !== "ready") {
    return null;
  }
  const { chart, notes, unplaced = [] } = prepared;
  // The texts below these are the same too. Those of the others say in an email what is in the picture, and not in the table.
  switch (chart.type) {
    case "funnel":
      return {
        notes,
        steps: chart.steps.map(({ label, value, size, ofFirst = "", ofBefore = "" }) => ({
          label,
          value,
          size,
          ofFirst,
          ofBefore,
        })),
      };
    case "sunburst":
    case "treemap":
      return { notes, tree: { total: chart.total, parts: treeOf(chart.parts) } };
    case "gauge": {
      const { value, low, high, ranges, current = -1, goal } = chart;
      return {
        notes,
        gauge: { value, low, high, ranges, current, goal: goal?.text ?? null, goalName: goal?.label ?? "" },
      };
    }
    case "boxplot":
      return {
        notes,
        ticks: chart.ticks,
        boxes: chart.boxes.map(({ label, low, q1, median, q3, high, outliers, outlierCount, valueCount }) => ({
          label,
          marks: [low, q1, median, q3, high],
          outliers,
          outlierCount,
          valueCount,
        })),
      };
    case "sankey": {
      // Also where everything is, for a drawing that is 300 high.
      const layout = placeFlows(
        chart.nodes.length,
        chart.flows,
        new Set(chart.flows.flatMap(({ isBack }, index) => (isBack ? [index] : []))),
        300,
        4,
      );
      const rounded = (number = 0) => Math.round(number * 1e6) / 1e6 + 0;
      return {
        notes,
        sankey: {
          nodes: chart.nodes.map(({ label, text, color }, index) => [
            label,
            text,
            color === "other" ? 0 : color,
            layout.nodes[index]?.layer,
            rounded(layout.nodes[index]?.top),
            rounded(layout.nodes[index]?.height),
          ]),
          flows: chart.flows.map(({ from, to, text, share = "", isBack }, index) => [
            from,
            to,
            text,
            share,
            isBack,
            rounded(layout.flows[index]?.fromTop),
            rounded(layout.flows[index]?.toTop),
          ]),
        },
      };
    }
    case "map":
      return {
        notes,
        unplaced,
        words: chart.words,
        shades: chart.series.map(({ label, color }) => [stepOf(color), label]),
        // Each with its shade, and whether it has a point because nobody would see its shape.
        regions: chart.places.map((place) => [
          chart.describe(place).findLast(({ label }) => label === "Country" || label === "place")?.value,
          stepOf(place.group.color),
          place.shapes.points.length > 0,
        ]),
      };
    default:
  }
  if (chart.type === "pie") {
    return {
      slices: chart.slices.map(({ label, value, text, color }) => ({
        label,
        value,
        text,
        color: color === "other" ? 0 : color,
      })),
    };
  }
  if (chart.type === "bar" && chart.waterfall !== undefined) {
    return {
      notes,
      waterfall: chart.waterfall.map(({ way = "", from, to, change = "", after }, index) => ({
        name: chart.xText(index),
        way,
        from,
        to,
        change,
        after,
      })),
    };
  }
  if ("joined" in chart) {
    const {
      joined: { from, to },
      series: [counts],
    } = chart;
    return { notes, histogram: { names: chart.x, counts: counts?.numbers, from, to } };
  }
  if (chart.type !== "line" && chart.type !== "area" && chart.type !== "bar") {
    throw new Error(chart.type);
  }
  return {
    form: chart.type,
    at: chart.xAxis === "category" ? null : chart.x,
    names: chart.x.map((_, index) => chart.xText(index)),
    series: chart.series.map(({ label, color, numbers, valueAt, overBars, right, stacks }) => ({
      label,
      color: color === "other" ? 0 : color,
      numbers,
      texts: numbers.map((_, index) => valueAt(index) ?? null),
      line: overBars,
      right,
      stacks,
    })),
    goals: chart.goals.map(({ label, numbers, constant }) => ({ label, numbers, constant: constant ?? null })),
  };
}

it.each(cases)(
  "knows what a picture shows: $name",
  ({ visualization: { series, goals = [], ...chosen }, columns, rows, drawn }) => {
    const spec = toChartSpec({
      ...tableVisualization,
      show_totals: true,
      date_style: "iso",
      ...chosen,
      series: series.map((item) => ({
        label: "",
        color: null,
        as_line: false,
        right_axis: false,
        ...(typeof item === "string" ? { column: item } : item),
      })),
      goals: goals.map((goal) => ({ label: "", value: null, column: null, right_axis: false, ...goal })),
    });
    if (spec === undefined) {
      throw new Error("A table is not a chart");
    }
    expect(
      seen(
        prepareChart(
          resultFromColumns(
            columns,
            columns.map((_, column) => rows.map((row) => row[column] ?? null)),
          ),
          spec,
          undefined,
          countries,
        ),
      ),
    ).toEqual(drawn);
  },
);
