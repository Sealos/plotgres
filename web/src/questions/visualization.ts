import type { Visualization, VisualizationType } from "../api/types";
import { type Column, columnNames, newPlaces } from "../builder/definition";
import type { ChartSpec, ColorSlot } from "../charts/model";
import { isNumeric, isTemporal, type ResultColumn } from "../results/resultSet";

/** A chart that can be saved: its columns are names, never positions. */
export interface NamedChartSpec extends ChartSpec {
  x: string;
  series: readonly { column: string; label?: string; color?: ColorSlot }[];
}

export const visualizationNames: Record<VisualizationType, string> = {
  table: "Table",
  line: "Line chart",
  area: "Area chart",
  bar: "Bar chart",
  pie: "Pie chart",
  scatter: "Scatter chart",
};

export const tableVisualization: Visualization = {
  type: "table",
  x_column: null,
  group_column: null,
  stacked: false,
  show_legend: true,
  show_labels: false,
  series: [],
};

/** How a saved question is drawn, or undefined if it is a table. */
export function toChartSpec({ type, x_column, stacked, series }: Visualization): NamedChartSpec | undefined {
  if (type === "table" || x_column === null) {
    return undefined;
  }
  return {
    type,
    x: x_column,
    stacked,
    series: series.map(({ column, label, color }) => ({
      column,
      ...(label === "" ? {} : { label }),
      ...(color === null ? {} : { color: color as ColorSlot }),
    })),
  };
}

export const canStack = (type: ChartSpec["type"]) => type === "area" || type === "bar";

/** The opposite. What the interface does not offer yet stays as it was in `before`. */
export function toVisualization(spec: NamedChartSpec | undefined, before: Visualization): Visualization {
  const { show_legend, show_labels } = before;
  if (spec === undefined) {
    return { ...tableVisualization, show_legend, show_labels };
  }
  return {
    type: spec.type,
    x_column: spec.x === "" ? null : spec.x,
    group_column: before.type === "table" ? null : before.group_column,
    stacked: spec.stacked === true && canStack(spec.type),
    show_legend,
    show_labels,
    series: spec.series.map(({ column, label = "", color = null }) => ({ column, label, color })),
  };
}

/** Whether it has all that it needs to be drawn. */
export const isWhole = ({ x, series }: NamedChartSpec) => x !== "" && series.length > 0;

/**
 * The chart after its columns changed. Its axis and its series belong to columns and not to
 * names, so they get the names that these have then. The name of a column that is gone
 * stays, so that people see what is missing, unless another column has it now. Then nothing
 * is chosen in its place, and the axis is "".
 */
export function followColumns<S extends NamedChartSpec | undefined>(spec: S, before: readonly Column[], after: readonly Column[]): S {
  if (spec === undefined || before === after) {
    return spec;
  }
  const names = columnNames(after);
  const places = newPlaces(before, after);
  const renamed = new Map(columnNames(before).map((name, index) => [name, names[places[index] ?? -1]]));
  const nameOf = (name: string) => renamed.get(name) ?? (names.includes(name) ? undefined : name);
  if ([spec.x, ...spec.series.map(({ column }) => column)].every((name) => nameOf(name) === name)) {
    return spec;
  }
  const series = spec.series.flatMap((each) => {
    const column = nameOf(each.column);
    return column === undefined ? [] : [{ ...each, column }];
  });
  return { ...spec, x: nameOf(spec.x) ?? "", series };
}

/** The columns that a chart can name. Those with the same name cannot be told apart. */
export function namedColumns(columns: readonly ResultColumn[]): readonly ResultColumn[] {
  return columns.filter(({ name }) => name !== "" && columns.filter((other) => other.name === name).length === 1);
}

const isIdentifier = (name: string) => /(^|_)id$/i.test(name);

/**
 * A chart to start from: numbers over time as lines, and over anything else as bars.
 * Undefined if the result has no numbers to draw.
 */
export function suggestChart(columns: readonly ResultColumn[]): NamedChartSpec | undefined {
  const named = namedColumns(columns);
  const numeric = named.filter(({ type }) => isNumeric(type));
  const x = named.find(({ type }) => isTemporal(type)) ?? named.find(({ type }) => !isNumeric(type)) ?? numeric[0];
  const others = numeric.filter((column) => column !== x);
  // Identifiers are numbers, but not amounts.
  const amounts = others.filter(({ name }) => !isIdentifier(name));
  const series = (amounts.length > 0 ? amounts : others).slice(0, 8);
  if (x === undefined || series.length === 0) {
    return undefined;
  }
  return {
    type: isTemporal(x.type) ? "line" : "bar",
    x: x.name,
    series: series.map(({ name }) => ({ column: name })),
  };
}
