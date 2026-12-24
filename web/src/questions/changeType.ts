import { type ChartType, kindOf } from "../charts/kinds";
import { hasOneSeries } from "../charts/model";
import type { ResultSet } from "../results/resultSet";
import type { NamedChartSpec } from "./chartSpec";
import { withOptional } from "./optional";
import { canStack, namedColumns, suggestMap, suggestSeries, withoutHidden } from "./visualization";

/** What a chart and a map have in common, so that it stays as it is now. */
const look = ({ format = {}, legend = true }: NamedChartSpec) => ({ format, legend });

/** A chart to start from after a map that was none before. Where the places are is no amount. */
function withoutPlaces(result: ResultSet, { latitude, longitude }: NamedChartSpec): Omit<NamedChartSpec, "type"> {
  const start = suggestSeries(result) ?? { x: "", series: [] };
  const amounts = start.series.filter(({ column }) => column !== latitude && column !== longitude);
  return amounts.length === 0 ? start : { ...start, series: amounts };
}

/** The chart, together with what its type hides of the one before. What a person can choose now is as they chose it. */
function whole(spec: NamedChartSpec, before: NamedChartSpec | undefined): NamedChartSpec {
  if (before === undefined) {
    return spec;
  }
  const { lines, secondAxis } = kindOf(spec.type);
  const hides = hasOneSeries(spec);
  const [now, then] = [spec, before].map(({ series }) => new Map(series.map((each) => [each.column, each])));
  // With another value in its place, the earlier ones are not wanted any more.
  const from = hides && spec.series.every(({ column }) => then?.has(column)) ? before.series : spec.series;
  const series = from.map((each) => {
    const own = now?.get(each.column) ?? each;
    const earlier = then?.get(each.column) ?? own;
    return withOptional(
      withOptional(own, "asLine", (lines && !hides ? own : earlier).asLine),
      "rightAxis", (secondAxis && !hides ? own : earlier).rightAxis,
    );
  });
  return { ...spec, series, stacked: (canStack(spec.type) ? spec : before).stacked === true };
}

/** The chart as another type. What the new type cannot show comes back with one that can, see NamedChartSpec.formerly. */
export function changeType(result: ResultSet, spec: NamedChartSpec, type: ChartType): NamedChartSpec {
  const { formerly = {}, ...now } = spec;
  const [wasMap, isMap] = [kindOf(spec.type).located, kindOf(type).located];
  if (isMap) {
    if (wasMap) {
      return { ...spec, type };
    }
    // Its columns have other roles, so nothing of them stays.
    const start = formerly.map ?? suggestMap(result) ?? { x: "", series: namedColumns(result.columns).slice(0, 8).map(({ name }) => ({ column: name })) };
    return { ...start, ...look(now), type, formerly: { chart: whole(now, formerly.chart) } };
  }
  const full: NamedChartSpec = wasMap ? { ...(formerly.chart ?? withoutPlaces(result, now)), ...look(now), type } : whole(now, formerly.chart);
  // A card has no axis, so what comes after it needs one.
  const x = kindOf(type).places !== undefined && full.x === "" ? (suggestSeries(result)?.x ?? "") : full.x;
  // What is on the right among bars has to be a line.
  const series = kindOf(type).lines ? full.series.map((item) => (item.rightAxis === true ? { ...item, asLine: true } : item)) : full.series;
  const next = withoutHidden({ ...full, type, x, series, stacked: full.stacked === true && canStack(type) });
  const isLess = next.stacked !== (full.stacked === true) ||
    series.some(({ asLine, rightAxis }, index) => next.series[index] === undefined || next.series[index].asLine !== asLine || next.series[index].rightAxis !== rightAxis);
  const map = wasMap ? now : formerly.map;
  return map === undefined && !isLess ? next : { ...next, formerly: { ...(isLess ? { chart: full } : {}), ...(map === undefined ? {} : { map }) } };
}
