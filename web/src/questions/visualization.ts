import type { Visualization } from "../api/types";
import { type Column, columnNames, newPlaces, type RowKind } from "../builder/definition";
import { isWholeGoal, placeSeries } from "../charts/axes";
import { colorSlots } from "../charts/colors";
import { groupOfBoxes, hasBoxes } from "../charts/boxModel";
import { hasBins } from "../charts/histogramModel";
import { hasCohorts } from "../charts/cohorts";
import { combineOf, defaultCombine } from "../charts/decimal";
import { kindOf, moreLevels, mostGoals } from "../charts/kinds";
import { readPlace } from "../charts/geometry";
import { canCombine, type ChartSpec, hasOneSeries, mostGroups } from "../charts/model";
import { isPlaceType } from "../results/places";
import {
  isIdentifier,
  isNumeric,
  isTemporal,
  type ResultColumn,
  type ResultSet,
  type Value,
} from "../results/resultSet";
import type { Axis } from "../results/timeline";
import type { NamedChartSpec } from "./chartSpec";

export { type NamedChartSpec, type NamedGoalSpec, toChartSpec } from "./chartSpec";

/** What a question draws, as the rules for time series need it. */
export const toAxis = ({ type, x_column: x, goals }: Pick<Visualization, "type" | "x_column" | "goals">): Axis => ({
  type,
  x,
  limits: goals.flatMap(({ label, value }) =>
    value === null ? [] : [{ label: label === "" ? "Goal" : label, value: String(value) }],
  ),
});

export const tableVisualization: Visualization = {
  type: "table",
  x_column: null,
  group_column: null,
  level_columns: [],
  compare_column: null,
  latitude_column: null,
  longitude_column: null,
  size_column: null,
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
  ranges: [],
  right_title: "",
  right_number_style: "auto",
  right_decimals: null,
  right_number_prefix: "",
  right_number_suffix: "",
  show_shading: false,
  hide_events: false,
  columns: [],
};

type Type = ChartSpec["type"];
export const canStack = (type: Type) => kindOf(type).stacks;
export const hasAxes = (type: Type) => kindOf(type).axes;
export const canGroup = (type: Type) => kindOf(type).groups !== undefined;
const hasPlaces = (type: Type) => kindOf(type).places !== undefined;

/** The chart without the values that it does not show. Nobody would know why they matter if the query loses them. */
export function withoutHidden(spec: NamedChartSpec): NamedChartSpec {
  const shown = hasOneSeries(spec) ? spec.series.slice(0, 1) : kindOf(spec.type).series === 0 ? [] : spec.series;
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
  const { located } = kindOf(type);
  const isPair = located && spec.latitude !== undefined && spec.longitude !== undefined;
  const axes = hasAxes(type);
  const ranged = kindOf(type).ranges || type === "boxplot";
  const right = series.some(({ rightAxis }) => rightAxis === true) ? (spec.right ?? {}) : undefined;
  return {
    type,
    x_column: !hasPlaces(type) || isPair || x === "" ? null : x,
    group_column: canGroup(type) ? (spec.group ?? null) : null,
    level_columns: spec.group === undefined ? [] : (spec.levels ?? []).slice(0, moreLevels(type)),
    compare_column: kindOf(type).compares ? (compare ?? null) : null,
    latitude_column: isPair ? (spec.latitude ?? null) : null,
    longitude_column: isPair ? (spec.longitude ?? null) : null,
    size_column: located ? (spec.size ?? null) : null,
    combine: canCombine(spec) ? combineOf(spec) : defaultCombine(type),
    stacked: spec.stacked === true && canStack(type),
    show_legend: spec.legend !== false,
    show_labels: spec.labels === true,
    show_totals: kindOf(type).totals && spec.totals !== false,
    x_title: axes ? (spec.xTitle ?? "") : "",
    y_title: axes ? (spec.yTitle ?? "") : "",
    y_min: axes || ranged ? (spec.yMin ?? null) : null,
    y_max: axes || ranged ? (spec.yMax ?? null) : null,
    number_style: format.numbers ?? "auto",
    decimals: format.decimals ?? null,
    number_prefix: format.prefix ?? "",
    number_suffix: format.suffix ?? "",
    date_style: format.dates ?? "auto",
    series: series.map(({ column, label = "", color = null, asLine = false, rightAxis = false }) => ({
      column,
      label,
      color,
      as_line: asLine,
      right_axis: rightAxis,
    })),
    goals: (spec.goals ?? [])
      .filter(isWholeGoal)
      .slice(0, mostGoals(type))
      .map(({ label = "", value = null, column = null, rightAxis = false }) => ({
        label,
        value,
        column,
        right_axis: rightAxis && right !== undefined,
      })),
    ranges: (kindOf(type).ranges ? (spec.ranges ?? []) : []).map(({ from, label = "", color }) => ({
      from,
      label,
      color,
    })),
    right_title: right?.title ?? "",
    right_number_style: right?.format?.numbers ?? "auto",
    right_decimals: right?.format?.decimals ?? null,
    right_number_prefix: right?.format?.prefix ?? "",
    right_number_suffix: right?.format?.suffix ?? "",
    show_shading: kindOf(type).shades && spec.shading === true,
    hide_events: axes && spec.events === false,
    columns: before.columns,
  };
}

/** Whether it has all that it needs to be drawn. */
export const isWhole = ({ type, x, group, latitude, longitude, series }: NamedChartSpec) =>
  kindOf(type).located
    ? x !== "" || ((latitude ?? "") !== "" && (longitude ?? "") !== "")
    : (x !== "" || !hasPlaces(type) || kindOf(type).whole) &&
      (!(kindOf(type).flows || moreLevels(type) > 0) || (group ?? "") !== "") &&
      (series.length > 0 || kindOf(type).reads !== undefined);

/**
 * The chart after its columns changed. Its axis, its series and the columns that group and
 * compare them belong to columns and not to names, so they get the names that these have then. The name of a column that is gone
 * stays, so that people see what is missing, unless another column has it now. Then nothing
 * is chosen in its place, and the axis is "". `taken` are names that the result has besides.
 */
export function followColumns<S extends NamedChartSpec | undefined>(
  spec: S,
  before: readonly Column[],
  after: readonly Column[],
  taken: readonly string[] = [],
): S {
  if (spec === undefined || before === after) {
    return spec;
  }
  const names = columnNames(after, taken);
  const places = newPlaces(before, after);
  const renamed = new Map(columnNames(before, taken).map((name, index) => [name, names[places[index] ?? -1]]));
  const nameOf = (name: string) => renamed.get(name) ?? (names.includes(name) ? undefined : name);
  const { group, levels, compare, latitude, longitude, size, goals, formerly, ...others }: NamedChartSpec = spec;
  const [chart, map] = [
    followColumns(formerly?.chart, before, after, taken),
    followColumns(formerly?.map, before, after, taken),
  ];
  const named = { group, compare, latitude, longitude, size };
  const ofGoals = goals?.flatMap(({ column }) => (column === undefined ? [] : [column])) ?? [];
  const optional = Object.values(named).filter((name) => name !== undefined);
  if (
    chart === formerly?.chart &&
    map === formerly?.map &&
    [spec.x, ...optional, ...(levels ?? []), ...ofGoals, ...spec.series.map(({ column }) => column)].every(
      (name) => nameOf(name) === name,
    )
  ) {
    return spec;
  }
  const series = spec.series.flatMap((each) => {
    const column = nameOf(each.column);
    return column === undefined ? [] : [{ ...each, column }];
  });
  const next: NamedChartSpec = {
    ...others,
    x: nameOf(spec.x) ?? "",
    ...Object.fromEntries(
      Object.entries(named).flatMap(([key, name]) => {
        const nextName = name === undefined ? undefined : nameOf(name);
        return nextName === undefined ? [] : [[key, nextName]];
      }),
    ),
    ...(levels === undefined ? {} : { levels: levels.flatMap((name) => nameOf(name) ?? []) }),
    ...(goals === undefined
      ? {}
      : {
          goals: goals.flatMap((goal) => {
            const column = goal.column === undefined ? undefined : nameOf(goal.column);
            return goal.column === undefined ? [goal] : column === undefined ? [] : [{ ...goal, column }];
          }),
        }),
    ...(formerly === undefined
      ? {}
      : { formerly: { ...(chart === undefined ? {} : { chart }), ...(map === undefined ? {} : { map }) } }),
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
  const { type, x, group, levels = [], compare, latitude, longitude, size, series, goals = [] } = spec;
  const { located } = kindOf(type);
  const isPair = located && latitude !== undefined && longitude !== undefined;
  const named = namedColumns(result.columns);
  const has = (name: string | undefined, isRight: (type: string) => boolean = () => true) =>
    name === undefined || named.some((column) => column.name === name && isRight(column.type));
  if (type === "cohort") {
    return hasCohorts(result);
  }
  if (type === "histogram") {
    return hasBins(result);
  }
  if (type === "boxplot") {
    return hasBoxes(result) && has(x === "" ? undefined : x);
  }
  return (
    (!hasPlaces(type) || isPair || has(x)) &&
    (!isPair || (has(latitude, isNumeric) && has(longitude, isNumeric))) &&
    (!located || has(size, isNumeric)) &&
    (!canGroup(type) || has(group)) &&
    (!(kindOf(type).flows || moreLevels(type) > 0) || (group ?? "") !== "") &&
    levels.slice(0, moreLevels(type)).every((name) => has(name)) &&
    (!kindOf(type).compares || has(compare, isNumeric)) &&
    goals.slice(0, mostGoals(type)).every(({ column }) => has(column, isNumeric)) &&
    (hasOneSeries(spec) ? series.slice(0, 1) : series).every(({ column }) =>
      has(column, located ? undefined : isNumeric),
    )
  );
}

/** How cohorts are shown at first. */
export const cohortChart: NamedChartSpec = { type: "cohort", x: "", series: [{ column: "percent" }] };

/** The groups that PostgreSQL counted, whose columns have fixed places. */
export const histogramChart: NamedChartSpec = { type: "histogram", x: "", series: [] };

/** Boxes for each value of a column, or a single one. */
export const boxesOf = (x = ""): NamedChartSpec => ({ type: "boxplot", x, series: [] });

/** The same as another chart: a line for each cohort, for example. */
export const cohortsAs = (type: Type): NamedChartSpec =>
  type === "pivot"
    ? { type, x: "cohort", group: "periods_later", combine: "sum", totals: false, series: [{ column: "percent" }] } // The sum of shares says nothing.
    : { type, x: "periods_later", group: "cohort", combine: "sum", series: [{ column: "percent" }] };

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

const latitudeName = /^(lat|latitude)$|[_ ](lat|latitude)$/i;
const longitudeName = /^(lng|lon|long|longitude)$|[_ ](lng|lon|long|longitude)$/i;
const geoJson = /^\s*\{[^]*"(coordinates|geometries|geometry)"\s*:/;

/** Many texts could be an encoded polyline, so the name has to say it too. */
const lineName = /polyline|route|path|track|shape/i;

/** A map to start from, or undefined if no column obviously has places. */
export function suggestMap(result: ResultSet): NamedChartSpec | undefined {
  const named = namedColumns(result.columns);
  const first = (column: ResultColumn) => {
    const index = result.columns.indexOf(column);
    return (
      Array.from({ length: Math.min(result.rowCount, 20) }, (_, row) => result.value(row, index)).find(
        (value) => value !== null,
      ) ?? ""
    );
  };
  const place =
    named.find(({ type }) => isPlaceType(type)) ??
    named.find(
      (column) =>
        (column.type === "json" || column.type === "jsonb" || column.type === "text") &&
        geoJson.test(first(column).slice(0, 1000)),
    ) ??
    named.find(
      (column) =>
        column.type === "text" &&
        lineName.test(column.name) &&
        first(column).length > 9 &&
        readPlace(first(column)).state === "place",
    );
  const [latitude, longitude] = [latitudeName, longitudeName].map((name) =>
    named.find((column) => isNumeric(column.type) && name.test(column.name)),
  );
  if (place === undefined && (latitude === undefined || longitude === undefined)) {
    return undefined;
  }
  const used = place === undefined ? [latitude, longitude] : [place];
  const others = named.filter((column) => !used.includes(column) && !isPlaceType(column.type));
  const group = others.find(
    (column) => !isNumeric(column.type) && !isTemporal(column.type) && isFewNames(result, column),
  );
  return {
    type: "map",
    x: place?.name ?? "",
    ...(place === undefined && latitude !== undefined && longitude !== undefined
      ? { latitude: latitude.name, longitude: longitude.name }
      : {}),
    ...(group === undefined ? {} : { group: group.name }),
    series: others.slice(0, 8).map(({ name }) => ({ column: name })),
  };
}

/** Whether every name can have a colour, and several rows share one, or there are only a few rows. */
function isFewNames(result: ResultSet, column: ResultColumn): boolean {
  const index = result.columns.indexOf(column);
  const names = new Set<Value>();
  for (let row = 0; row < result.rowCount && names.size <= colorSlots.length; row++) {
    names.add(result.value(row, index));
  }
  return names.size > 1 && names.size <= colorSlots.length;
}

/**
 * A chart to start from: numbers over time as lines, over anything else as bars, and a number
 * alone as a card. Undefined if nothing in the result is worth drawing without being asked. `rows` is what the question says about them.
 */
export function suggestChart(result: ResultSet, rows?: RowKind): NamedChartSpec | undefined {
  if (hasCohorts(result)) {
    return cohortChart;
  }
  if (hasBins(result)) {
    return histogramChart;
  }
  if (hasBoxes(result)) {
    return boxesOf(groupOfBoxes(result));
  }
  const flows = suggestFlows(result);
  if (flows !== undefined) {
    return flows;
  }
  const map = suggestMap(result);
  const start =
    map === undefined
      ? suggestSeries(result, (column) => rows === "summarized" || !isUnclear(result, column, rows))
      : undefined;
  return map ?? (start !== undefined && isClear(result, start, rows) ? start : undefined);
}

const startName = /^(from|source|origin)([_ ]|$)/i;
const endName = /^(to|target|destination)([_ ]|$)/i;

/** The two columns that say from where to where, by their names. Periods and numbers can have such names too, and are none. */
export function endsOfFlows(result: ResultSet): readonly [from: string, to: string] | undefined {
  const names = namedColumns(result.columns)
    .filter(({ type }) => !isNumeric(type) && !isTemporal(type))
    .map(({ name }) => name);
  const [from, to] = [names.find((name) => startName.test(name)), names.find((name) => endName.test(name))];
  return from === undefined || to === undefined ? undefined : [from, to];
}

/** A Sankey diagram for a result that is nothing else: from where, to where, and how much. */
function suggestFlows(result: ResultSet): NamedChartSpec | undefined {
  const ends = endsOfFlows(result);
  const value = namedColumns(result.columns).find((column) => isNumeric(column.type) && !isIdentifier(column));
  return ends === undefined || value === undefined || result.columns.length !== 3
    ? undefined
    : { type: "sankey", x: ends[0], group: ends[1], series: [{ column: value.name }] };
}

/** The same as rowKindOf for SQL, which nobody here understands: only that it groups. If that is in a comment, the suggestion is less strict. */
export const rowKindOfSql = (sql: string | undefined): RowKind | undefined =>
  /\bgroup\s+by\b/i.test(sql ?? "") ? "summarized" : undefined;

/** The same for people who cannot change the question: whatever can be drawn, because nobody there can summarize the rows. */
export const suggestAny = (result: ResultSet): NamedChartSpec | undefined =>
  hasCohorts(result) || hasBoxes(result) || hasBins(result)
    ? suggestChart(result)
    : (suggestFlows(result) ?? suggestMap(result) ?? suggestSeries(result));

function hasRepeats(result: ResultSet, column: ResultColumn): boolean {
  const index = result.columns.indexOf(column);
  const values = new Set<Value>();
  for (let row = 0; row < result.rowCount; row++) {
    values.add(result.value(row, index));
    if (values.size <= row) {
      return true;
    }
  }
  return false;
}

/**
 * Whether an axis of these values would have a place for each row and say nothing. SQL can count something for each customer_id. Then
 * each one is there once, and it is no key of the rows.
 */
const isUnclear = (result: ResultSet, column: ResultColumn, rows: RowKind | undefined) =>
  isIdentifier(column) && (rows === "listed" || /^(id|uuid|guid)$/i.test(column.name) || hasRepeats(result, column));

/** Whether a chart shows amounts, and not only what the rows are called. */
function isClear(result: ResultSet, { type, x, series }: NamedChartSpec, rows: RowKind | undefined): boolean {
  if (type === "kpi" && result.rowCount <= 1) {
    return true; // One number alone was asked for, whatever its name is.
  }
  const columnOf = (name: string) => result.columns.find((column) => column.name === name);
  if (
    series.some(({ column }) => {
      const value = columnOf(column);
      return value === undefined || isIdentifier(value);
    })
  ) {
    return false;
  }
  if (rows === "summarized") {
    return true;
  }
  if (type === "kpi") {
    return rows !== "listed";
  }
  const axis = columnOf(x);
  // Over time, rows can meet and still show something. Several bars for one name show nothing.
  return (
    axis !== undefined &&
    !isUnclear(result, axis, rows) &&
    (rows !== "listed" || isTemporal(axis.type) || !hasRepeats(result, axis))
  );
}

/** The same without maps, for whatever can be drawn, also if it is not worth it. `isAxis` is which columns are good for the axis, if there is a choice. */
export function suggestSeries(
  result: ResultSet,
  isAxis: (column: ResultColumn) => boolean = () => true,
): NamedChartSpec | undefined {
  const { columns } = result;
  const named = namedColumns(columns);
  const numeric = named.filter(({ type }) => isNumeric(type));
  const x =
    named.find(({ type }) => isTemporal(type)) ??
    named.find((column) => !isNumeric(column.type) && isAxis(column)) ??
    numeric[0];
  const others = numeric.filter((column) => column !== x);
  // Identifiers are numbers, but not amounts.
  const amounts = others.filter((column) => !isIdentifier(column));
  const series = (amounts.length > 0 ? amounts : others).slice(0, 8);
  if (x !== undefined && series.length === 0 && columns.length === 1 && x === numeric[0]) {
    return { type: "kpi", x: "", series: [{ column: x.name }] };
  }
  if (x === undefined || series.length === 0) {
    return undefined;
  }
  // One number for two things is most likely one for each pair of them, as GROUP BY makes it.
  const [group, ...more] = named.filter((column) => column !== x && !isNumeric(column.type));
  const isGrouped =
    group !== undefined &&
    more.length === 0 &&
    columns.length === 3 &&
    !isTemporal(group.type) &&
    areGroups(result, x, group);
  return {
    type: isTemporal(x.type) ? "line" : "bar",
    x: x.name,
    // Raw rows can meet. The chart says so if it adds them up.
    ...(isGrouped ? { group: group.name, combine: "sum" as const } : {}),
    series: series.map(({ name }) => ({ column: name })),
  };
}
