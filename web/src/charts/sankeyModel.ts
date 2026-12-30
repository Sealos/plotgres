import { isNumeric, type ResultSet, type Value } from "../results/resultSet";
import { assignColors, type ColorSlot, colorSlots } from "./colors";
import { canonical, combineValues, compareNumbers } from "./decimal";
import { flowsBack } from "./flowLayout";
import { categoryLabels, type Format } from "./format";
import { writeShare } from "./funnelModel";
import type { Located, PreparedChart } from "./model";
import type { ChartPart } from "./part";
import { nameOf } from "./table";

/** How much goes from where to where. reports/sankey.go is the same for emails. */
export interface SankeyChart {
  type: "sankey";
  /** What is counted, and the names of the two columns. */
  label: string;
  fromLabel: string;
  toLabel: string;
  nodes: readonly SankeyNode[];
  /** The largest first. */
  flows: readonly SankeyFlow[];
  format: Format;
}

export interface SankeyNode {
  label: string;
  /** What flows in or what flows out, whichever is more. PostgreSQL's text, or an exact sum of it. */
  text: string;
  color: ColorSlot | "other";
  /** Undefined if no filter gives exactly the rows of its flows. */
  part: ChartPart | undefined;
}

export interface SankeyFlow {
  from: number;
  to: number;
  text: string;
  /** Approximate, for its width. */
  value: number;
  /** Of what its start has, in percent, as people read it. */
  share: string | undefined;
  /** Whether it goes back and closes a circle. */
  isBack: boolean;
  part: ChartPart;
}

/** More names than this cannot be read, and more flows cannot be told apart. */
export const mostNodes = 60;
export const mostFlows = 200;
/** Larger numbers have no width, as elsewhere. Sums of them would be infinite for JavaScript. */
const largestValue = 1e300;

/** A flow between two names, before it is decided what is drawn. */
interface Found {
  from: string;
  to: string;
  rows: number[];
  text: string;
  value: number;
  /** The flows that it stands for, if there are several. */
  parts: readonly Found[];
}

/** Why a row is not shown, for one row and for several. In the order in which they are said. */
const reasons = {
  zero: ["row with the value zero", "rows with the value zero"],
  nothing: ["row without a value", "rows without a value"],
  negative: ["row with a negative value", "rows with a negative value"],
  endless: ["row with a value that is not a finite number", "rows with values that are not finite numbers"],
  same: ["row that starts and ends at the same name", "rows that start and end at the same name"],
} as const;
type Reason = keyof typeof reasons;

const counted = (count: number, [one, many]: readonly [string, string]) => (count === 1 ? `1 ${one}` : `${count.toLocaleString("en")} ${many}`);
const listed = (parts: readonly string[]) => (parts.length < 2 ? parts.join("") : `${parts.slice(0, -1).join(", ")} and ${parts.at(-1) ?? ""}`);

function reasonOf(value: Value, isSame: boolean): Reason | undefined {
  const number = value === null ? Number.NaN : Number(value);
  return isSame ? "same" : value === null ? "nothing" : !(Math.abs(number) <= largestValue) ? "endless" : number === 0 ? "zero" : number < 0 ? "negative" : undefined;
}

const bySize = (a: { value: number; text: string }, b: { value: number; text: string }) => b.value - a.value || compareNumbers(b.text, a.text);

const otherFrom = "other from";
const otherTo = "other to";

/** One flow for all those between the same two names. */
function merged(flows: readonly Found[], endsOf: (flow: Found) => readonly [from: string, to: string]): Found[] {
  const pairs = new Map<string, { from: string; to: string; parts: Found[] }>();
  for (const flow of flows) {
    const [from, to] = endsOf(flow);
    const pair = pairs.get(`${from}\0${to}`) ?? { from, to, parts: [] }; // No text of PostgreSQL has this character.
    pairs.set(`${from}\0${to}`, pair);
    pair.parts.push(flow);
  }
  return [...pairs.values()].map(({ from, to, parts }): Found => {
    const [first] = parts;
    if (parts.length === 1 && first !== undefined) {
      return { ...first, from, to, parts };
    }
    const text = combineValues(parts.map((part) => part.text), "sum") ?? "0";
    return { from, to, rows: parts.flatMap(({ rows }) => rows), text, value: Number(text), parts };
  }).sort(bySize);
}

/** What flows in or out of each name, whichever is more. The names are in the order of the flows. */
function totalsOf(flows: readonly Found[]): Map<string, string> {
  const sides = new Map<string, { in: string[]; out: string[] }>();
  const sideOf = (name: string) => {
    const side = sides.get(name) ?? { in: [], out: [] };
    sides.set(name, side);
    return side;
  };
  for (const { from, to, text } of flows) {
    sideOf(from).out.push(text);
    sideOf(to).in.push(text);
  }
  return new Map([...sides].map(([name, side]) => {
    const [incoming, outgoing] = [combineValues(side.in, "sum") ?? "0", combineValues(side.out, "sum") ?? "0"];
    return [name, compareNumbers(outgoing, incoming) >= 0 ? outgoing : incoming];
  }));
}

/**
 * The largest names and flows. A small name that only has flows in one direction becomes a part of "Other", which changes no other
 * number. One in the middle cannot: "Other" would connect names that have nothing to do with each other. So its flows are left out.
 */
function largest(all: readonly Found[]): { flows: readonly Found[]; leftOut: readonly Found[] } {
  let flows: readonly Found[] = merged(all, ({ from, to }) => [from, to]);
  const leftOut: Found[] = [];
  const totals = [...totalsOf(flows)];
  if (totals.length > mostNodes) {
    const size = ([, text]: readonly [string, string]) => ({ text, value: Number(text) });
    const kept = new Set(totals.sort((a, b) => bySize(size(a), size(b))).slice(0, mostNodes - 2).map(([name]) => name));
    const [starts, ends] = [new Set(flows.map(({ from }) => from)), new Set(flows.map(({ to }) => to))];
    const fits = ({ from, to }: Found) => (kept.has(from) || !ends.has(from)) && (kept.has(to) || !starts.has(to));
    leftOut.push(...flows.filter((flow) => !fits(flow)));
    flows = merged(flows.filter(fits), ({ from, to }) => [kept.has(from) ? from : otherFrom, kept.has(to) ? to : otherTo]);
  }
  leftOut.push(...flows.slice(mostFlows).flatMap(({ parts }) => parts));
  return { flows: flows.slice(0, mostFlows), leftOut };
}

/** Adds up the rows between the same two names, and decides which of them are drawn. */
export function prepareSankey(result: ResultSet, { spec, known, x, group, series: [{ column, label }], format }: Located): PreparedChart {
  if (group === undefined) {
    return { state: "incompatible", reason: "Choose the column that says where each row ends." };
  }
  const keyOf = (value: Value, type: string) => (value === null ? "null" : `value ${isNumeric(type) ? canonical(value) : value}`);
  const ends = Array.from({ length: result.rowCount }, (_, row) => [keyOf(result.value(row, x.column), x.type), keyOf(result.value(row, group.column), group.type)] as const);
  const skipped: Partial<Record<Reason, number>> = {};
  const rows: Found[] = [];
  for (const [row, [from, to]] of ends.entries()) {
    const text = result.value(row, column);
    const reason = reasonOf(text, from === to);
    if (reason !== undefined || text === null) {
      skipped[reason ?? "nothing"] = (skipped[reason ?? "nothing"] ?? 0) + 1;
    } else {
      rows.push({ from, to, rows: [row], text, value: Number(text), parts: [] });
    }
  }
  const all = merged(rows, ({ from, to }) => [from, to]);
  if (all.length === 0) {
    return { state: "incompatible", reason: "No row has a value above zero that goes from one name to another." };
  }
  const { flows, leftOut } = largest(all);
  const totals = totalsOf(flows);
  const keys = [...totals.keys()];
  const indexes = new Map(keys.map((key, index) => [key, index]));
  const placed = flows.map(({ from, to, value }) => ({ from: indexes.get(from) ?? 0, to: indexes.get(to) ?? 0, value }));
  const back = flowsBack(keys.length, placed);

  // The names behind each node, which are several for "Other".
  const members = new Map(keys.map((key) => [key, new Set(key === otherFrom || key === otherTo ? [] : [key])]));
  for (const { from, to, parts } of flows) {
    for (const part of parts) {
      members.get(from)?.add(part.from);
      members.get(to)?.add(part.to);
    }
  }
  const small = [otherFrom, otherTo].reduce((sum, key) => sum + (members.get(key)?.size ?? 0), 0);
  const { labels, names } = namesOf(result, ends, x, group, format);
  const labelOf = (key: string) => (key === otherFrom || key === otherTo ? `Other (${(members.get(key)?.size ?? 0).toLocaleString("en")})` : (labels.get(key) ?? ""));

  // With more names than colours, the largest ones with a flow that leaves them get one, because it has the same.
  const starts = new Set(flows.map(({ from }) => from));
  const own = keys.filter((key) => key !== otherFrom && key !== otherTo);
  const colored = (own.length <= colorSlots.length ? own : own.filter((key) => starts.has(key)).sort((a, b) => bySize({ text: totals.get(a) ?? "0", value: Number(totals.get(a)) }, { text: totals.get(b) ?? "0", value: Number(totals.get(b)) }))).slice(0, colorSlots.length);
  const slots = assignColors(colored.map((key) => names.get(key) ?? ""), known);
  const colors = new Map(colored.map((key, index) => [key, slots[index] ?? 1]));

  const partOf = partsOfNodes(result, ends, flows, members, x.column, group.column);
  const several = flows.filter(({ parts }) => parts.some((part) => part.rows.length > 1)).length;
  const lines = Object.entries(reasons).flatMap(([reason, words]) => { const count = skipped[reason as Reason]; return count === undefined ? [] : [counted(count, words)]; });
  return {
    state: "ready",
    notes: [
      ...(spec.series.length > 1 ? [`A Sankey diagram shows one number. This one is "${label}".`] : []),
      ...(several > 0 ? [`${counted(several, ["flow adds", "flows add"])} up several rows.`] : []),
      ...(result.truncated ? ["Rows are missing, so values can be incomplete."] : []),
      ...(lines.length > 0 ? [`Not shown: ${listed(lines)}.`] : []),
      ...(back.size > 0 ? [back.size === 1 ? "1 flow goes back to an earlier name, so it is dashed." : `${String(back.size)} flows go back to an earlier name, so they are dashed.`] : []),
      ...(small > 0 ? [`${counted(small, ["small name is", "small names are"])} grouped as "Other".`] : []),
      ...(leftOut.length > 0 ? [`${counted(leftOut.length, ["small flow is", "small flows are"])} left out, ${format.number(combineValues(leftOut.map(({ text }) => text), "sum") ?? "0")} in total. The numbers next to the names do not include ${leftOut.length === 1 ? "it" : "them"}.`] : []),
    ],
    chart: {
      type: "sankey",
      label,
      fromLabel: x.name,
      toLabel: group.name,
      nodes: keys.map((key) => ({ label: labelOf(key), text: totals.get(key) ?? "0", color: colors.get(key) ?? "other", part: partOf(key, labelOf(key), column) })),
      flows: flows.map(({ from, to, rows: own, text, value }, index) => ({
        from: indexes.get(from) ?? 0,
        to: indexes.get(to) ?? 0,
        text,
        value,
        share: writeShare(text, totals.get(from)),
        isBack: back.has(index),
        part: { result, rows: own, places: [x.column, group.column], column, label: `${labelOf(from)} to ${labelOf(to)}` },
      })),
      format,
    },
  };
}

/** How each name is written, and what decides its colour. Dates of one type are written together, so that no two look the same. */
function namesOf(result: ResultSet, ends: readonly (readonly [string, string])[], x: Located["x"], group: Located["x"], format: Format) {
  const seen = new Map<string, { value: Value; isEnd: boolean }>();
  for (const [row, [from, to]] of ends.entries()) {
    if (!seen.has(from)) {
      seen.set(from, { value: result.value(row, x.column), isEnd: false });
    }
    if (!seen.has(to)) {
      seen.set(to, { value: result.value(row, group.column), isEnd: x.type !== group.type });
    }
  }
  const labels = new Map<string, string>();
  for (const [column, isEnd] of [[x, false], [group, true]] as const) {
    const own = [...seen].filter(([, name]) => name.isEnd === isEnd);
    const written = categoryLabels(own.map(([, { value }]) => value), column.type, format.forPeriod(column.period));
    for (const [index, [key]] of own.entries()) {
      labels.set(key, written[index] ?? "");
    }
  }
  return { labels, names: new Map([...seen].map(([key, { value }]) => [key, nameOf(value)])) };
}

/**
 * The rows of a node, if a filter on one column gives exactly these: all its flows go in the same direction, and no other row of the
 * result has its name.
 */
function partsOfNodes(result: ResultSet, ends: readonly (readonly [string, string])[], flows: readonly Found[], members: ReadonlyMap<string, ReadonlySet<string>>, x: number, group: number) {
  const withName = new Map<string, number>();
  for (const [from, to] of ends) {
    for (const name of new Set([from, to])) {
      withName.set(name, (withName.get(name) ?? 0) + 1);
    }
  }
  const sides = new Map<string, { out: number[]; in: number[] }>([...members.keys()].map((key) => [key, { out: [], in: [] }]));
  for (const { from, to, rows } of flows) {
    sides.get(from)?.out.push(...rows);
    sides.get(to)?.in.push(...rows);
  }
  return (key: string, label: string, column: number): ChartPart | undefined => {
    const side = sides.get(key);
    const all = [...(members.get(key) ?? [])].reduce((sum, name) => sum + (withName.get(name) ?? 0), 0);
    if (side === undefined || (side.out.length > 0 && side.in.length > 0) || side.out.length + side.in.length !== all) {
      return undefined;
    }
    const isStart = side.out.length > 0;
    return { result, rows: [...(isStart ? side.out : side.in)].sort((a, b) => a - b), places: [isStart ? x : group], column, label };
  };
}
