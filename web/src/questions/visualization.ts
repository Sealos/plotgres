import type { Visualization } from "../api/types";
import { type Column, columnNames, newPlaces } from "../builder/definition";
import { isWholeGoal, placeSeries } from "../charts/axes";
import { colorSlots } from "../charts/colors";
import { combineOf, defaultCombine } from "../charts/decimal";
import { kindOf } from "../charts/kinds";
import { canCombine, type ChartSpec, hasOneSeries, mostGroups } from "../charts/model";
import { isNumeric, isTemporal, type ResultColumn, type ResultSet, type Value } from "../results/resultSet";
import type { Axis } from "../results/timeline";
import type { NamedChartSpec } from "./chartSpec";

export { type NamedChartSpec, type NamedGoalSpec, toChartSpec } from "./chartSpec";

/** What a question draws, as the rules for time series need it. */
export const toAxis = ({ type, x_column: x, goals }: Pick<Visualization, "type" | "x_column" | "goals">): Axis => ({
  type,
  x,
  limits: goals.flatMap(({ label, value }) => (value === null ? [] : [{ label: label === "" ? "Goal" : label, value: String(value) }])),
});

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
  goals: [],
  right_title: "",
  right_number_style: "auto",
  right_decimals: null,
  right_number_prefix: "",
  right_number_suffix: "",
  show_shading: false,
  columns: [],
};

type Type = ChartSpec["type"];
export const canStack = (type: Type) => kindOf(type).stacks;
export const hasAxes = (type: Type) => kindOf(type).axes;
export const canGroup = (type: Type) => kindOf(type).groups !== undefined;
const hasPlaces = (type: Type) => kindOf(type).places !== undefined;

/** The chart without the values that it does not show. Nobody would know why they matter if the query loses them. */
export function withoutHidden(spec: NamedChartSpec): NamedChartSpec {
  const shown = hasOneSeries(spec) ? spec.series.slice(0, 1) : spec.series;
  const places = placeSeries(spec, shown);
  const series = shown.map(({ column, label, color }, index) => ({
    column,
    ...(label === undefined ? {} : { label }),
    ...(color === undefined ? {} : { color }),
    ...(places[index]?.asLine === true ? { asLine: true } : {}),
    ...(places[index]?.right === true ? { rightAxis: true } : {}),
  }));
  const { compare, ...others } = spec;
  // Compared with itself, a number never changes.
  return { ...others, ...(compare === undefined || compare === series[0]?.column ? {} : { compare }), series };
}

/** The opposite. Leaves out what a chart of this type has no use for. */
export function toVisualization(spec: NamedChartSpec | undefined, before: Visualization): Visualization {
  if (spec === undefined) {
    const { show_legend, show_labels, columns } = before;
    return { ...tableVisualization, show_legend, show_labels, columns };
  }
  const { type, x, format = {} } = spec;
  const { series, compare } = withoutHidden(spec);
  const axes = hasAxes(type);
  const right = series.some(({ rightAxis }) => rightAxis === true) ? (spec.right ?? {}) : undefined;
  return {
    type,
    x_column: !hasPlaces(type) || x === "" ? null : x,
    group_column: canGroup(type) ? (spec.group ?? null) : null,
    compare_column: kindOf(type).compares ? (compare ?? null) : null,
    combine: canCombine(spec) ? combineOf(spec) : defaultCombine(type),
    stacked: spec.stacked === true && canStack(type),
    show_legend: spec.legend !== false,
    show_labels: spec.labels === true,
    show_totals: kindOf(type).totals && spec.totals !== false,
    x_title: axes ? (spec.xTitle ?? "") : "",
    y_title: axes ? (spec.yTitle ?? "") : "",
    y_min: axes ? (spec.yMin ?? null) : null,
    y_max: axes ? (spec.yMax ?? null) : null,
    number_style: format.numbers ?? "auto",
    decimals: format.decimals ?? null,
    number_prefix: format.prefix ?? "",
    number_suffix: format.suffix ?? "",
    date_style: format.dates ?? "auto",
    series: series.map(({ column, label = "", color = null, asLine = false, rightAxis = false }) => ({ column, label, color, as_line: asLine, right_axis: rightAxis })),
    goals: (axes ? (spec.goals ?? []) : []).filter(isWholeGoal).map(({ label = "", value = null, column = null, rightAxis = false }) => ({ label, value, column, right_axis: rightAxis && right !== undefined })),
    right_title: right?.title ?? "",
    right_number_style: right?.format?.numbers ?? "auto",
    right_decimals: right?.format?.decimals ?? null,
    right_number_prefix: right?.format?.prefix ?? "",
    right_number_suffix: right?.format?.suffix ?? "",
    show_shading: kindOf(type).shades && spec.shading === true,
    columns: before.columns,
  };
}

/** Whether it has all that it needs to be drawn. */
export const isWhole = ({ type, x, series }: NamedChartSpec) => (x !== "" || !hasPlaces(type)) && series.length > 0;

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
  const { group, compare, goals, ...others }: NamedChartSpec = spec;
  const ofGoals = goals?.flatMap(({ column }) => (column === undefined ? [] : [column])) ?? [];
  const optional = [group, compare].filter((name) => name !== undefined);
  if ([spec.x, ...optional, ...ofGoals, ...spec.series.map(({ column }) => column)].every((name) => nameOf(name) === name)) {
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
    ...(goals === undefined ? {} : { goals: goals.flatMap((goal) => {
      const column = goal.column === undefined ? undefined : nameOf(goal.column);
      return goal.column === undefined ? [goal] : column === undefined ? [] : [{ ...goal, column }];
    }) }),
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
  const { type, x, group, compare, series, goals = [] } = spec;
  const named = namedColumns(result.columns);
  const has = (name: string | undefined, isRight: (type: string) => boolean = () => true) =>
    name === undefined || named.some((column) => column.name === name && isRight(column.type));
  return (
    (!hasPlaces(type) || has(x)) &&
    (!canGroup(type) || has(group)) &&
    (!kindOf(type).compares || has(compare, isNumeric)) &&
    (!hasAxes(type) || goals.every(({ column }) => has(column, isNumeric))) &&
    (hasOneSeries(spec) ? series.slice(0, 1) : series).every(({ column }) => has(column, isNumeric))
  );
}

const isIdentifier = (name: string) => /(^|_)id$/i.test(name);

/**
 * Whether rows share a place on the axis that `group` tells apart. More groups than colours would
 * hide the small ones. Over time that is still better than one line through all of them, and
 * the chart says so. A name for each row is no group.
 */
function areGroups(result: ResultSet, x: ResultColumn, group: ResultColumn): boolean {
  const [xColumn, groupColumn] = [result.columns.indexOf(x), result.columns.indexOf(group)];
  const most = isTemporal(x.type) ? mostGroups : colorSlots.length;
  const places = new Set<Value>();
  const groups = new Set<Value>();
  for (let row = 0; row < result.rowCount && groups.size <= most; row++) {
    places.add(result.value(row, xColumn));
    groups.add(result.value(row, groupColumn));
  }
  return groups.size <= most && places.size < result.rowCount;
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
