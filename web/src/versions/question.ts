import type { Parameter, Visualization } from "../api/types";
import { visualizationNames } from "../app/library";
import { type Column, type Definition, type Field, type Filter, fromSent, type Join, type Source } from "../builder/definition";
import { columnName, fieldName, filterValue, operatorName } from "../builder/words";
import { colorNames, type ColorSlot } from "../charts/colors";
import type { Combine } from "../charts/decimal";
import type { DateStyle, NumberStyle } from "../charts/format";
import { describePeriod } from "../sql/periods";
import { compareLines } from "./lines";
import type { QuestionContent } from "./types";
import { about, compare, compareItems, isSame, longText, quote, setting, tagWords, toggle, typeName, type Words } from "./words";

const count = (n: number, one: string) => `${String(n)} ${one}${n === 1 ? "" : "s"}`;

function sqlWords(before = "", after = ""): readonly string[] {
  const lines = compareLines(before, after);
  const [added, removed] = (["added", "removed"] as const).map((kind) => lines.filter((line) => line.kind === kind).length);
  // Only the ends of the lines can be different then.
  return [`SQL changed${added === 0 && removed === 0 ? "" : `: ${count(added ?? 0, "line")} added, ${String(removed ?? 0)} removed`}`];
}

const names = (all: readonly string[]) => all.map(quote).join(", ");

/** The default of a parameter or a filter. */
const defaultOf = (type: string) => (value: string) => (type === "period" ? describePeriod(value) : quote(value));

/** What a parameter has in common with a filter of a dashboard. */
export const inputWords = {
  label: setting("Label"),
  type: setting("Type", typeName),
  default_value: (before: string | null, after: string | null, { after: { type } }: { after: { type: string } }) => setting("Default value", defaultOf(type))(before, after),
  multiple: (_: unknown, after: unknown) => [after === true ? "Several values at once allowed" : "Only one value at once allowed"],
  default_values: setting("Default values", names),
  choices: longText("List of values"),
} as const;

const parameterWords: Words<Parameter> = {
  ...inputWords,
  name: () => [], // It is what tells them apart.
  required: (_, after) => [after ? "Now needs a value" : "Needs no value any more"],
};

const combinations: Record<Combine, string> = { none: "not combined", sum: "added up", average: "average", min: "smallest", max: "largest" };
const numberStyles: Record<NumberStyle, string> = { auto: "automatic", plain: "digits only", compact: "short", percent: "percent" };
const dateStyles: Record<DateStyle, string> = { auto: "automatic", iso: "2026-01-31", short: "short", long: "long", month: "month", year: "year" };

const visualizationWords: Words<Visualization> = {
  type: (before, after) => [`Shown as ${visualizationNames[after]} instead of ${visualizationNames[before]}`],
  x_column: setting("Horizontal axis"),
  group_column: setting("Group of the chart"),
  compare_column: setting("Comparison of the KPI card"),
  combine: setting("Rows for the same place", (value: Combine) => combinations[value]),
  stacked: toggle("Stacking"),
  show_legend: toggle("Legend"),
  show_labels: toggle("Values in the chart"),
  show_totals: toggle("Totals"),
  x_title: setting("Horizontal title"),
  y_title: setting("Vertical title"),
  y_min: setting("Lowest value of the axis", String),
  y_max: setting("Highest value of the axis", String),
  number_style: setting("Style of numbers", (value: NumberStyle) => numberStyles[value]),
  decimals: setting("Decimals", String),
  number_prefix: setting("Text before numbers"),
  number_suffix: setting("Text after numbers"),
  date_style: setting("Style of dates", (value: DateStyle) => dateStyles[value]),
  series: (before, after) => compareItems(before, after, {
    keyOf: ({ column }) => column,
    nameOf: ({ column }) => `Values of ${quote(column)}`,
    differences: (old, next) => about(`Values of ${quote(next.column)}`, compare(seriesWords, old, next)),
    order: "Order of the values changed",
  }),
};

const seriesWords: Words<Visualization["series"][number]> = {
  column: () => [],
  label: setting("Name"),
  color: setting("Colour", (color: ColorSlot) => colorNames[color].toLowerCase()),
};

/** The parts of a definition have no names of their own, so those about the same value belong together. */
function pair<Part extends Field>(before: readonly Part[], after: readonly Part[]) {
  const [old, next] = [[...before], [...after]];
  const pairs: { old: Part; next: Part }[] = [];
  const take = (isPair: (a: Part, b: Part) => boolean) => {
    for (const part of [...next]) {
      const at = old.findIndex((other) => isPair(other, part));
      const [found] = at < 0 ? [] : old.splice(at, 1);
      if (found !== undefined) {
        next.splice(next.indexOf(part), 1);
        pairs.push({ old: found, next: part });
      }
    }
  };
  take(isSame);
  take((a, b) => a.alias === b.alias && a.column === b.column && isSame(a.json_path, b.json_path));
  return { added: next, removed: old, changed: pairs.filter(({ old: a, next: b }) => !isSame(a, b)) };
}

const describeSorts = ({ sorts, ...definition }: Definition) =>
  sorts.flatMap(({ column, descending }) => {
    const by = definition.columns[column];
    return by === undefined ? [] : [`${quote(columnName(by, definition, "other"))}${descending ? ", descending" : ""}`];
  }).join("; ");

const tableOf = ({ schema, table }: Source) => (schema === "public" ? table : `${schema}.${table}`);

const definitionWords = (labelOf: (parameter: string) => string): Words<Definition> => ({
  source: setting("Table", (source: Source) => quote(tableOf(source))),
  joins: (before, after) => compareItems<Join>(before, after, {
    keyOf: ({ alias }) => alias,
    nameOf: (join) => `Table ${quote(tableOf(join))}`,
    differences: (_, next) => [`How the table ${quote(tableOf(next))} is joined changed`],
    order: "Order of the tables changed",
  }),
  columns: (before, after, contents) => {
    const { added, removed, changed } = pair<Column>(before, after);
    const [oldName, newName] = [contents.before, contents.after].map((definition) => (column: Column) => columnName(column, definition, "other"));
    const said = [
      ...added.map((column) => `Column ${quote(newName?.(column) ?? "")} added`),
      ...removed.map((column) => `Column ${quote(oldName?.(column) ?? "")} removed`),
      ...changed.flatMap(({ old, next }) => {
        const [was, is] = [oldName?.(old) ?? "", newName?.(next) ?? ""];
        return [
          ...(was === is ? [] : [`Column ${quote(was)} changed to ${quote(is)}`]),
          ...(old.label === next.label ? [] : about(`Column ${quote(is)}`, setting("Name")(old.label, next.label))),
          ...(was === is && old.label === next.label ? [`Column ${quote(is)} changed`] : []),
        ];
      }),
    ];
    return said.length > 0 ? said : ["Order of the columns changed"];
  },
  filters: (before, after, contents) => {
    const { added, removed, changed } = pair<Filter>(before, after);
    const condition = (filter: Filter) => `${operatorName(filter.operator, "other")} ${filterValue(filter, labelOf)}`.trim();
    const [oldName, newName] = [contents.before, contents.after].map((definition) => (filter: Filter) => fieldName(filter, definition));
    const said = [
      ...added.map((filter) => `Filter on ${newName?.(filter) ?? ""} added: ${condition(filter)}`),
      ...removed.map((filter) => `Filter on ${oldName?.(filter) ?? ""} removed: ${condition(filter)}`),
      ...changed.map(({ old, next }) =>
        `Filter on ${newName?.(next) ?? ""} changed${condition(old) === condition(next) ? "" : ` from ${quote(condition(old))} to ${quote(condition(next))}`}`),
    ];
    return said.length > 0 ? said : ["Order of the filters changed"];
  },
  sorts: (_, __, { before, after }) => {
    const [old, next] = [describeSorts(before), describeSorts(after)];
    // The number of a column changes if another one comes before it.
    return old === next ? [] : [next === "" ? "Sort removed" : `Sorted by ${next}`];
  },
  row_limit: (before, after) => [after === 0 ? "Limit of rows removed" : before === 0 ? `Limited to ${after.toLocaleString("en")} rows` : `Limit of rows changed from ${before.toLocaleString("en")} to ${after.toLocaleString("en")}`],
  fill_periods: (_, after) => [after ? "Periods without rows are shown" : "Periods without rows are not shown any more"],
});

const questionWords: Words<QuestionContent> = {
  name: setting("Name"),
  description: longText("Description"),
  connection: (before, after) => [`Connection changed from ${quote(before.name)} to ${quote(after.name)}`],
  connection_id: () => [], // It is that of the connection.
  kind: () => [], // It never changes.
  sql: sqlWords,
  definition: (before, after, { after: { parameters } }) => {
    if (before === undefined || after === undefined) {
      return ["What it asks changed"];
    }
    const labelOf = (name: string) => {
      const label = parameters.find((parameter) => parameter.name === name)?.label.trim() ?? "";
      return label === "" ? name : label;
    };
    return compare(definitionWords(labelOf), fromSent(before), fromSent(after));
  },
  parameters: (before, after) => compareItems(before, after, {
    keyOf: ({ name }) => name,
    nameOf: ({ name }) => `Parameter ${name}`,
    differences: (old, next) => about(`Parameter ${next.name}`, compare(parameterWords, old, next)),
    order: "Order of the parameters changed",
  }),
  visualization: (before, after) => compare(visualizationWords, before, after),
  tags: tagWords,
};

export const compareQuestions = (before: QuestionContent, after: QuestionContent) => compare(questionWords, before, after);
