import type { ResultSet, Value } from "../results/resultSet";
import { assignColors, type ColorSlot, colorSlots } from "./colors";
import { combineValues, compareNumbers, decimalsOf, shareOf } from "./decimal";
import { type Format, shortDateNotes } from "./format";
import { writeShare } from "./funnelModel";
import type { Located, PreparedChart } from "./model";
import type { ChartPart } from "./part";
import { type Heading, headingsOf, nameOf } from "./table";

/** A part of a whole, which can have parts itself. */
export interface TreePart {
  /** Stays the same when the result is refreshed, and is different from those of its siblings. */
  key: string;
  label: string;
  /** From 0 on, for the first level. */
  level: number;
  /** The exact sum of its rows. */
  text: string;
  /** From 0 to 1, of the whole. */
  size: number;
  /** In percent, as people read it. */
  ofWhole: string;
  /** The same of the part that it is in. Undefined on the first level. */
  ofParent: string | undefined;
  /** That of its part on the first level. */
  color: ColorSlot | "other";
  children: readonly TreePart[];
  part: ChartPart;
}

/** Parts of a whole as areas, on one level or several. */
export interface TreeChart {
  type: "treemap" | "sunburst";
  /** What the areas mean. */
  label: string;
  /** What each level is called. */
  levels: readonly string[];
  total: string;
  /** Those of the first level, the largest first. */
  parts: readonly TreePart[];
  format: Format;
}

/** How many siblings there are at most, for each level, and how small they can be. What goes beyond that becomes "Other". */
interface Limits {
  most: readonly number[];
  /** A share of the whole. */
  least: number;
  /** This many of the largest siblings stay, however small they are. Otherwise 600 parts of the same size would be nothing but "Other". */
  always: number;
}

/** With one level, names tell the parts apart. With two, colours have to, and there are eight. internal/reports/tree.go has the same limits. */
const limitsOf = (type: TreeChart["type"], levels: number): Limits =>
  type === "sunburst"
    ? { most: [colorSlots.length, 12, 12, 12], least: 0.005, always: 7 }
    : { most: levels === 1 ? [30] : [colorSlots.length, 20], least: 0.002, always: 7 };

const plural = (n: number, one: string, many: string) => `${n.toLocaleString("en")} ${n === 1 ? one : many}`;

/** Why a value has no area. */
const reasons = [
  { is: (value: Value) => value === null, one: "has no value", many: "have no value" },
  {
    is: (value: Value) => value !== null && decimalsOf(value) === undefined,
    one: "is not a usable number",
    many: "are not usable numbers",
  },
  { is: (value: Value) => value !== null && compareNumbers(value, "0") === 0, one: "is zero", many: "are zero" },
  { is: (value: Value) => value !== null && compareNumbers(value, "0") < 0, one: "is negative", many: "are negative" },
];

/** "2 have no value, 1 is zero and 3 are negative" */
function whyNot(values: readonly Value[]): string {
  const counts = reasons.map(() => 0);
  for (const value of values) {
    const at = reasons.findIndex(({ is }) => is(value));
    counts[at] = (counts[at] ?? 0) + 1;
  }
  const said = reasons.flatMap(({ one, many }, at) =>
    (counts[at] ?? 0) === 0 ? [] : [plural(counts[at] ?? 0, one, many)],
  );
  return said.length < 2 ? said.join("") : `${said.slice(0, -1).join(", ")} and ${said.at(-1) ?? ""}`;
}

function skippedNote(values: readonly Value[]): string {
  const rows = `${plural(values.length, "row is", "rows are")} not shown`;
  const [first, ...others] = reasons.filter(({ is }) => values.some(is));
  return others.length > 0 || first === undefined
    ? `${rows}: ${whyNot(values)}.`
    : `${rows} because ${values.length === 1 ? `it ${first.one}` : `they ${first.many}`}.`;
}

/** Those with the largest numbers first. Close numbers can be the same in JavaScript, and only then does it need all of their digits. */
const bySize = (a: { text: string; number: number }, b: { text: string; number: number }) =>
  b.number - a.number || compareNumbers(b.text, a.text);

/** Adds up the rows of a result by one column or several, each of which divides the parts of the one before. */
export function prepareTree(
  result: ResultSet,
  { spec, x, group, levels: deeper, series: [{ column, label }], format, known }: Located,
): PreparedChart {
  const type = spec.type === "sunburst" ? "sunburst" : "treemap";
  const located = [x, ...(group === undefined ? [] : [group, ...deeper])];
  const limits = limitsOf(type, located.length);
  const all = Array.from({ length: result.rowCount }, (_, row) => row);
  const values = all.map((row) => result.value(row, column));
  const isCounted = values.map(
    (value) => value !== null && decimalsOf(value) !== undefined && compareNumbers(value, "0") > 0,
  );
  const skipped = values.filter((_, row) => isCounted[row] !== true);
  if (skipped.length === values.length) {
    return {
      state: "incompatible",
      reason: `There is nothing to draw, because no row has a value above zero: ${whyNot(skipped)}.`,
    };
  }
  const levels = located.map((each) => headingsOf(result, each.column, format));
  const sumOf = (rows: readonly number[]) =>
    combineValues(
      rows.filter((row) => isCounted[row]).map((row) => values[row] ?? null),
      "sum",
    ) ?? "0";
  const total = sumOf(all);
  const partOf = (rows: readonly number[], level: number, name: string): ChartPart => ({
    result,
    rows,
    places: located.slice(0, level + 1).map((each) => each.column),
    column,
    label: name,
  });

  const divide = (rows: readonly number[], level: number, parent: TreePart | undefined): TreePart[] => {
    const siblings = new Map<Heading, number[]>();
    for (const row of rows) {
      const heading = levels[level]?.byRow[row];
      if (heading !== undefined) {
        const own = siblings.get(heading) ?? [];
        siblings.set(heading, own);
        own.push(row);
      }
    }
    // A part has all of its rows, also those without an area: whoever looks behind it wants to see them.
    const sized = [...siblings]
      .filter(([, own]) => own.some((row) => isCounted[row]))
      .map(([heading, own]) => {
        const text = sumOf(own);
        return { heading, rows: own, text, number: Number(text), size: Number(shareOf(text, total) ?? 0) };
      })
      .sort(bySize);
    const most = limits.most[level] ?? 0;
    const small = sized.findIndex(({ size }) => size < limits.least);
    const large = small < 0 ? sized.length : Math.max(small, limits.always);
    // "Other (1)" would say less than the name.
    const shown = Math.min(
      sized.length > most ? most - 1 : sized.length,
      large >= sized.length - 1 ? sized.length : large,
    );
    const rest = sized.slice(shown);
    const colored = sized.slice(
      0,
      Math.min(shown, sized.length > colorSlots.length ? colorSlots.length - 1 : colorSlots.length),
    );
    const colors =
      parent === undefined
        ? assignColors(
            colored.map(({ heading }) => nameOf(heading.value)),
            known,
          )
        : [];
    const make = (
      key: string,
      name: string,
      own: readonly number[],
      text: string,
      size: number,
      color: TreePart["color"],
      isOther: boolean,
    ): TreePart => {
      const path = parent === undefined ? name : `${parent.part.label ?? ""}, ${name}`;
      const made: TreePart = {
        key,
        label: name,
        level,
        text,
        size,
        color,
        ofWhole: writeShare(text, total) ?? "",
        ofParent: parent && writeShare(text, parent.text),
        children: [],
        part: partOf(own, level, path),
      };
      return isOther || level + 1 === levels.length ? made : { ...made, children: divide(own, level + 1, made) };
    };
    return [
      ...sized
        .slice(0, shown)
        .map(({ heading, rows: own, text, size }, index) =>
          make(heading.key, heading.label, own, text, size, parent?.color ?? colors[index] ?? "other", false),
        ),
      ...(rest.length === 0
        ? []
        : [
            make(
              "other",
              `Other (${rest.length.toLocaleString("en")})`,
              rest.flatMap((each) => each.rows),
              combineValues(
                rest.map(({ text }) => text),
                "sum",
              ) ?? "0",
              rest.reduce((sum, { size }) => sum + size, 0),
              parent?.color ?? "other",
              true,
            ),
          ]),
    ];
  };

  const places = new Map<Heading | undefined, unknown>();
  let shared = 0;
  for (const row of all.filter((each) => isCounted[each])) {
    let at = places;
    for (const { byRow } of levels.slice(0, -1)) {
      const next = (at.get(byRow[row]) ?? new Map()) as typeof places;
      at.set(byRow[row], next);
      at = next;
    }
    const last = levels.at(-1)?.byRow[row];
    const count = ((at.get(last) ?? 0) as number) + 1;
    at.set(last, count);
    shared += count === 2 ? 1 : 0;
  }
  const hints = [
    ...new Set(
      levels.flatMap(({ all: headings }, level) =>
        shortDateNotes(
          headings.map(({ value }) => value),
          located[level]?.type ?? "",
          format.forPeriod(located[level]?.period),
        ),
      ),
    ),
  ];
  return {
    state: "ready",
    notes: [
      ...(spec.series.length > 1 ? [`Only one column can set the size. This is "${label}".`] : []),
      ...(skipped.length === 0 ? [] : [skippedNote(skipped)]),
      ...(shared === 0 ? [] : [plural(shared, "part adds up several rows.", "parts add up several rows.")]),
      ...(result.truncated ? ["Rows are missing, so the sums and shares are incomplete."] : []),
    ],
    ...(hints.length === 0 ? {} : { hints }),
    chart: { type, label, levels: located.map(({ name }) => name), total, parts: divide(all, 0, undefined), format },
  };
}

/** The part at a path: its place on the first level, then that in the part before, and so on. */
export function partAtPath({ parts }: Pick<TreeChart, "parts">, path: readonly number[]): TreePart | undefined {
  let siblings = parts;
  let found: TreePart | undefined;
  for (const at of path) {
    found = siblings[at];
    siblings = found?.children ?? [];
  }
  return path.length === 0 ? undefined : found;
}

/** Where a key leads: left and right to a sibling, down into a part, and up to the one that it is in. */
export function nextPath(
  chart: Pick<TreeChart, "parts">,
  path: readonly number[] | undefined,
  key: string,
): readonly number[] {
  if (path === undefined || path.length === 0) {
    return key === "End" || key === "ArrowLeft" ? [chart.parts.length - 1] : [0];
  }
  const above = path.slice(0, -1);
  const at = path.at(-1) ?? 0;
  const siblings = above.length === 0 ? chart.parts : (partAtPath(chart, above)?.children ?? []);
  switch (key) {
    case "ArrowRight":
      return [...above, Math.min(at + 1, siblings.length - 1)];
    case "ArrowLeft":
      return [...above, Math.max(at - 1, 0)];
    case "Home":
      return [...above, 0];
    case "End":
      return [...above, siblings.length - 1];
    case "ArrowUp":
      return above.length === 0 ? path : above;
    case "ArrowDown":
      return (siblings[at]?.children.length ?? 0) > 0 ? [...path, 0] : path;
    default:
      return path;
  }
}

/** What the share of a part is of, in words. The parent is the last one but one of the levels that the path names. */
export function sharesOf({ ofWhole, ofParent }: TreePart, parent: TreePart | undefined): readonly string[] {
  return [
    `${ofWhole} of the total`,
    ...(ofParent === undefined || parent === undefined ? [] : [`${ofParent} of ${parent.label}`]),
  ];
}

/** A part for a screen reader, with its value and shares. */
export const describePart = (chart: TreeChart, path: readonly number[]): string => {
  const found = partAtPath(chart, path);
  return found === undefined
    ? ""
    : [
        `${found.part.label ?? found.label}: ${chart.format.number(found.text)}`,
        ...sharesOf(found, partAtPath(chart, path.slice(0, -1))),
      ].join(", ");
};

/** All of it in a sentence, with the largest parts. */
export function describeTree({ type, label, levels, parts, total, format }: TreeChart): string {
  const said = parts.slice(0, 10).map((part) => `${part.label} ${format.number(part.text)} (${part.ofWhole})`);
  const more = parts.length > said.length ? `, and ${String(parts.length - said.length)} more` : "";
  return `${type === "sunburst" ? "Sunburst" : "Treemap"} of ${label} by ${[levels.slice(0, -1).join(", "), levels.at(-1) ?? ""].filter((name) => name !== "").join(" and ")}, ${format.number(total)} in total: ${said.join(", ")}${more}.`;
}
