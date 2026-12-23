import type { Visualization, VisualizationType } from "../api/types";
import { type Column, columnNames, newPlaces } from "../builder/definition";
import { type ColorSlot, colorSlots } from "../charts/colors";
import { combineOf, defaultCombine } from "../charts/decimal";
import { canCombine, type ChartSpec, hasOneSeries } from "../charts/model";
import { isNumeric, isTemporal, type ResultColumn, type ResultSet, type Value } from "../results/resultSet";

/** A chart that can be saved: its columns are names, never positions. */
export interface NamedChartSpec extends ChartSpec {
  /** Empty if none was chosen, because the chart has no use for it. */
  x: string;
  group?: string;
  compare?: string;
  series: readonly { column: string; label?: string; color?: ColorSlot }[];
}

export const visualizationNames: Record<VisualizationType, string> = {
  table: "Table",
  line: "Line chart",
  area: "Area chart",
  bar: "Bar chart",
  pie: "Pie chart",
  scatter: "Scatter chart",
  kpi: "KPI card",
  pivot: "Pivot table",
};

export const tableVisualization: Visualization = {
  type: "table",
  x_column: null,
  group_column: null,
  compare_column: null,
  combine: "none",
  stacked: false,
  show_legend: true,
  show_labels: false,
  show_totals: false,
  x_title: "",
  y_title: "",
  y_min: null,
  y_max: null,
  number_style: "auto",
  decimals: null,
  number_prefix: "",
  number_suffix: "",
  date_style: "auto",
  series: [],
};

/** How a saved question is drawn, or undefined if it is a table. */
export function toChartSpec(saved: Visualization): NamedChartSpec | undefined {
  const { type, x_column, group_column, compare_column, combine, series } = saved;
  if (type === "table") {
    return undefined;
  }
  const format: ChartSpec["format"] = {
    numbers: saved.number_style,
    ...(saved.decimals === null ? {} : { decimals: saved.decimals }),
    prefix: saved.number_prefix,
    suffix: saved.number_suffix,
    dates: saved.date_style,
  };
  return {
    type,
    x: x_column ?? "",
    ...(group_column === null ? {} : { group: group_column }),
    ...(compare_column === null ? {} : { compare: compare_column }),
    // The default differs, so without a decision it follows the type.
    ...(combine === defaultCombine(type) ? {} : { combine }),
    stacked: saved.stacked,
    ...(type === "pivot" ? { totals: saved.show_totals } : {}),
    legend: saved.show_legend,
    labels: saved.show_labels,
    xTitle: saved.x_title,
    yTitle: saved.y_title,
    ...(saved.y_min === null ? {} : { yMin: saved.y_min }),
    ...(saved.y_max === null ? {} : { yMax: saved.y_max }),
    format,
    series: series.map(({ column, label, color }) => ({
      column,
      ...(label === "" ? {} : { label }),
      ...(color === null ? {} : { color: color as ColorSlot }),
    })),
  };
}

type Type = ChartSpec["type"];
export const canStack = (type: Type) => type === "area" || type === "bar";
export const hasAxes = (type: Type) => type === "line" || type === "scatter" || canStack(type);
export const canGroup = (type: Type) => type === "pivot" || hasAxes(type);

/** The chart without the values that it does not show. Nobody would know why they matter if the query loses them. */
export function withoutHidden(spec: NamedChartSpec): NamedChartSpec {
  const series = hasOneSeries(spec) ? spec.series.slice(0, 1) : spec.series;
  const { compare, ...others } = spec;
  // Compared with itself, a number never changes.
  return { ...others, ...(compare === undefined || compare === series[0]?.column ? {} : { compare }), series };
}

/** The opposite. Leaves out what a chart of this type has no use for. */
export function toVisualization(spec: NamedChartSpec | undefined, before: Visualization): Visualization {
  if (spec === undefined) {
    const { show_legend, show_labels } = before;
    return { ...tableVisualization, show_legend, show_labels };
  }
  const { type, x, format = {} } = spec;
  const { series, compare } = withoutHidden(spec);
  const axes = hasAxes(type);
  return {
    type,
    x_column: type === "kpi" || x === "" ? null : x,
    group_column: canGroup(type) ? (spec.group ?? null) : null,
    compare_column: type === "kpi" ? (compare ?? null) : null,
    combine: canCombine(spec) ? combineOf(spec) : defaultCombine(type),
    stacked: spec.stacked === true && canStack(type),
    show_legend: spec.legend !== false,
    show_labels: spec.labels === true,
    show_totals: type === "pivot" && spec.totals !== false,
    x_title: axes ? (spec.xTitle ?? "") : "",
    y_title: axes ? (spec.yTitle ?? "") : "",
    y_min: axes ? (spec.yMin ?? null) : null,
    y_max: axes ? (spec.yMax ?? null) : null,
    number_style: format.numbers ?? "auto",
    decimals: format.decimals ?? null,
    number_prefix: format.prefix ?? "",
    number_suffix: format.suffix ?? "",
    date_style: format.dates ?? "auto",
    series: series.map(({ column, label = "", color = null }) => ({ column, label, color })),
  };
}

/** Whether it has all that it needs to be drawn. */
export const isWhole = ({ type, x, series }: NamedChartSpec) => (x !== "" || type === "kpi") && series.length > 0;

/**
 * The chart after its columns changed. Its axis, its series and the columns that group and
 * compare them belong to columns and not to names, so they get the names that these have then. The name of a column that is gone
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
  const { group, compare, ...others }: NamedChartSpec = spec;
  const optional = [group, compare].filter((name) => name !== undefined);
  if ([spec.x, ...optional, ...spec.series.map(({ column }) => column)].every((name) => nameOf(name) === name)) {
    return spec;
  }
  const series = spec.series.flatMap((each) => {
    const column = nameOf(each.column);
    return column === undefined ? [] : [{ ...each, column }];
  });
  const [nextGroup, nextCompare] = [group, compare].map((name) => (name === undefined ? undefined : nameOf(name)));
  const next: NamedChartSpec = {
    ...others,
    x: nameOf(spec.x) ?? "",
    ...(nextGroup === undefined ? {} : { group: nextGroup }),
    ...(nextCompare === undefined ? {} : { compare: nextCompare }),
    series,
  };
  return next as S;
}

/** The columns that a chart can name. Those with the same name cannot be told apart. */
export function namedColumns(columns: readonly ResultColumn[]): readonly ResultColumn[] {
  return columns.filter(({ name }) => name !== "" && columns.filter((other) => other.name === name).length === 1);
}

/** Whether a result has every column that a chart shows, with the types that it needs. */
export function hasColumnsOf(result: ResultSet, spec: NamedChartSpec): boolean {
  const { type, x, group, compare, series } = spec;
  const named = namedColumns(result.columns);
  const has = (name: string | undefined, isRight: (type: string) => boolean = () => true) =>
    name === undefined || named.some((column) => column.name === name && isRight(column.type));
  return (
    (type === "kpi" || has(x)) &&
    (!canGroup(type) || has(group)) &&
    (type !== "kpi" || has(compare, isNumeric)) &&
    (hasOneSeries(spec) ? series.slice(0, 1) : series).every(({ column }) => has(column, isNumeric))
  );
}

const isIdentifier = (name: string) => /(^|_)id$/i.test(name);

/**
 * Whether rows share a place on the axis that `group` tells apart. More groups than colours would
 * hide the small ones, and a name for each row is no group.
 */
function areGroups(result: ResultSet, x: ResultColumn, group: ResultColumn): boolean {
  const [xColumn, groupColumn] = [result.columns.indexOf(x), result.columns.indexOf(group)];
  const places = new Set<Value>();
  const groups = new Set<Value>();
  for (let row = 0; row < result.rowCount && groups.size <= colorSlots.length; row++) {
    places.add(result.value(row, xColumn));
    groups.add(result.value(row, groupColumn));
  }
  return groups.size <= colorSlots.length && places.size < result.rowCount;
}

/**
 * A chart to start from: numbers over time as lines, over anything else as bars, and a number
 * alone as a card. Undefined if the result has no numbers to draw.
 */
export function suggestChart(result: ResultSet): NamedChartSpec | undefined {
  const { columns } = result;
  const named = namedColumns(columns);
  const numeric = named.filter(({ type }) => isNumeric(type));
  const x = named.find(({ type }) => isTemporal(type)) ?? named.find(({ type }) => !isNumeric(type)) ?? numeric[0];
  const others = numeric.filter((column) => column !== x);
  // Identifiers are numbers, but not amounts.
  const amounts = others.filter(({ name }) => !isIdentifier(name));
  const series = (amounts.length > 0 ? amounts : others).slice(0, 8);
  if (x !== undefined && series.length === 0 && columns.length === 1 && x === numeric[0]) {
    return { type: "kpi", x: "", series: [{ column: x.name }] };
  }
  if (x === undefined || series.length === 0) {
    return undefined;
  }
  // One number for two things is most likely one for each pair of them, as GROUP BY makes it.
  const [group, ...more] = named.filter((column) => column !== x && !isNumeric(column.type));
  const isGrouped = group !== undefined && more.length === 0 && columns.length === 3 && !isTemporal(group.type) && areGroups(result, x, group);
  return {
    type: isTemporal(x.type) ? "line" : "bar",
    x: x.name,
    // Raw rows can meet. The chart says so if it adds them up.
    ...(isGrouped ? { group: group.name, combine: "sum" as const } : {}),
    series: series.map(({ name }) => ({ column: name })),
  };
}
