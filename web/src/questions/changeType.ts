import { drawsCohorts, hasCohorts } from "../charts/cohorts";
import { type ChartType, kindOf, moreLevels } from "../charts/kinds";
import { hasOneSeries } from "../charts/model";
import { isNumeric, type ResultSet } from "../results/resultSet";
import type { NamedChartSpec } from "./chartSpec";
import { withOptional } from "./optional";
import {
  canStack,
  cohortChart,
  cohortsAs,
  endsOfFlows,
  hasColumnsOf,
  isWhole,
  namedColumns,
  suggestMap,
  suggestSeries,
  withoutHidden,
} from "./visualization";

/** What a chart and a map have in common, so that it stays as it is now. */
const look = ({ format = {}, legend = true }: NamedChartSpec) => ({ format, legend });

/** A chart to start from after a map that was none before. Where the places are is no amount. */
function withoutPlaces(result: ResultSet, { latitude, longitude }: NamedChartSpec): Omit<NamedChartSpec, "type"> {
  const start = suggestSeries(result) ?? { x: "", series: [] };
  const amounts = start.series.filter(({ column }) => column !== latitude && column !== longitude);
  return amounts.length === 0 ? start : { ...start, series: amounts };
}

/** Whether a chart from before can come back. The question can have other columns by now. */
const fits = (result: ResultSet, spec: NamedChartSpec | undefined): spec is NamedChartSpec =>
  spec !== undefined && isWhole(spec) && hasColumnsOf(result, spec);

/** The chart, together with what its type hides of the one before. What a person can choose now is as they chose it. */
function whole(result: ResultSet, spec: NamedChartSpec, before: NamedChartSpec | undefined): NamedChartSpec {
  if (before === undefined) {
    return spec;
  }
  const { lines, secondAxis } = kindOf(spec.type);
  const hides = hasOneSeries(spec) || kindOf(spec.type).series === 0;
  const [now, then] = [spec, before].map(({ series }) => new Map(series.map((each) => [each.column, each])));
  const present = new Set(
    namedColumns(result.columns)
      .filter(({ type }) => isNumeric(type))
      .map(({ name }) => name),
  );
  // With another value in its place, the earlier ones are not wanted any more.
  const from =
    hides && spec.series.every(({ column }) => then?.has(column))
      ? before.series.filter(({ column }) => now?.has(column) === true || present.has(column))
      : spec.series;
  const series = from.map((each) => {
    const own = now?.get(each.column) ?? each;
    const earlier = then?.get(each.column) ?? own;
    return withOptional(
      withOptional(own, "asLine", (lines && !hides ? own : earlier).asLine),
      "rightAxis",
      (secondAxis && !hides ? own : earlier).rightAxis,
    );
  });
  return { ...spec, series, stacked: (canStack(spec.type) ? spec : before).stacked === true };
}

const isCountryName = (name: string) =>
  /(^|[_ ])(country|countries|land|nation|iso2|iso3|iso_a[23]|country_code)($|[_ ])/i.test(name);

/** The second ring of a sunburst if nobody chose one: another column with names. */
const secondRing = (result: ResultSet, x: string) =>
  namedColumns(result.columns).find((column) => column.name !== x && !isNumeric(column.type))?.name;

/** Where flows start and end: what the names of the columns say, or else what was chosen and the next column with names. */
function flowsFrom(result: ResultSet, { x, group }: NamedChartSpec): { x: string; group?: string } {
  const [from, to] = endsOfFlows(result) ?? [];
  if (from !== undefined && to !== undefined && (group === undefined || group === x)) {
    return { x: from, group: to };
  }
  const names = namedColumns(result.columns)
    .filter((column) => !isNumeric(column.type))
    .map(({ name }) => name);
  const start = x === "" ? (names[0] ?? "") : x;
  const end = group ?? names.find((name) => name !== start);
  return { x: start, ...(end === undefined ? {} : { group: end }) };
}

/** The chart without the columns that a sunburst or a Sankey diagram got only because it needs them, unless a person chose others since. */
function withoutAdded(result: ResultSet, spec: NamedChartSpec, before: NamedChartSpec | undefined): NamedChartSpec {
  if (before !== undefined && moreLevels(spec.type) > 0) {
    return before.group === undefined && spec.group === secondRing(result, spec.x)
      ? withOptional(spec, "group", undefined)
      : spec;
  }
  if (before === undefined || !kindOf(spec.type).flows || kindOf(before.type).flows) {
    return spec;
  }
  const ends = flowsFrom(result, before);
  return ends.x === spec.x && ends.group === spec.group
    ? withOptional({ ...spec, x: before.x }, "group", before.group)
    : spec;
}

/** changeType between two kinds that are no map. */
function changeChart(result: ResultSet, spec: NamedChartSpec, type: ChartType): NamedChartSpec {
  const { formerly, ...now } = spec;
  const full = whole(result, type === spec.type ? now : withoutAdded(result, now, formerly?.chart), formerly?.chart);
  const start = suggestSeries(result);
  // A card has no axis, so what comes after it needs one.
  // Countries most likely have a column of that name.
  const country =
    type === "regions" && !isCountryName(full.x)
      ? namedColumns(result.columns).find((column) => !isNumeric(column.type) && isCountryName(column.name))?.name
      : undefined;
  const ends = kindOf(type).flows ? flowsFrom(result, full) : undefined;
  const x = country ?? ends?.x ?? (kindOf(type).places !== undefined && full.x === "" ? (start?.x ?? "") : full.x);
  // Where both show one value, it stays the one that was chosen last.
  const shown = hasOneSeries(now) && hasOneSeries({ ...full, type }) ? now.series : full.series;
  // What is on the right among bars has to be a line.
  const series = kindOf(type).lines
    ? shown.map((item) => (item.rightAxis === true ? { ...item, asLine: true } : item))
    : shown;
  // A sunburst needs a second ring.
  const group =
    ends !== undefined ? ends.group : (full.group ?? (moreLevels(type) === 0 ? undefined : secondRing(result, x)));
  const next = withoutHidden({
    ...withOptional(full, "group", group),
    type,
    x,
    series,
    stacked: full.stacked === true && canStack(type),
  });
  // A box plot and a histogram read columns that few results have, and a Sankey diagram and a sunburst need one more. People try them all the same. Nothing of the chart before may be lost.
  if (
    type !== "boxplot" &&
    type !== "histogram" &&
    !kindOf(type).flows &&
    moreLevels(type) === 0 &&
    start !== undefined &&
    start.x !== "" &&
    fits(result, now) &&
    !fits(result, next)
  ) {
    return { ...start, ...look(now), type }; // What comes to light belongs to columns that are gone.
  }
  const isLess =
    (kindOf(type).flows && (next.x !== full.x || next.group !== full.group)) ||
    (moreLevels(type) > 0 && group !== undefined && full.group === undefined) ||
    next.stacked !== (full.stacked === true) ||
    full.series.some(
      ({ asLine, rightAxis }, index) =>
        next.series[index] === undefined ||
        next.series[index].asLine !== asLine ||
        next.series[index].rightAxis !== rightAxis,
    );
  return isLess ? { ...next, formerly: { chart: full } } : next;
}

/** The chart as another type. What the new type cannot show comes back with one that can, see NamedChartSpec.formerly. */
export function changeType(result: ResultSet, spec: NamedChartSpec, type: ChartType): NamedChartSpec {
  const { formerly = {}, ...now } = spec;
  if (type !== spec.type && (type === "cohort" || (hasCohorts(result) && drawsCohorts(type)))) {
    // Its columns have fixed roles, so only what is shown was chosen.
    const next = type === "cohort" ? cohortChart : cohortsAs(type);
    return { ...next, ...look(now), series: now.series[0]?.column === "people" ? [{ column: "people" }] : next.series };
  }
  const [wasMap, isMap] = [kindOf(spec.type).located, kindOf(type).located];
  if (isMap) {
    if (wasMap) {
      return { ...spec, type };
    }
    // Its columns have other roles, so nothing of them stays.
    const start = fits(result, formerly.map)
      ? formerly.map
      : (suggestMap(result) ?? {
          x: "",
          series: namedColumns(result.columns)
            .slice(0, 8)
            .map(({ name }) => ({ column: name })),
        });
    // The chart keeps what its own type hides.
    const chart: NamedChartSpec = formerly.chart === undefined ? now : { ...now, formerly: { chart: formerly.chart } };
    return { ...start, ...look(now), type, formerly: { chart } };
  }
  const start = !wasMap
    ? spec
    : { ...(fits(result, formerly.chart) ? formerly.chart : { ...withoutPlaces(result, now), type }), ...look(now) };
  const next = changeChart(result, start, type);
  const map = wasMap ? now : formerly.map;
  return map === undefined ? next : { ...next, formerly: { ...next.formerly, map } };
}
