import type {
  Named,
  Parameter,
  RuleOperator,
  TableColumn,
  TableLink,
  TableRule,
  Visualization,
  VisualizationGoal,
  VisualizationRange,
} from "../api/types";
import { visualizationNames } from "../app/library";
import {
  type Column,
  type Definition,
  type Field,
  type Filter,
  fromSent,
  filterUnits,
  type Formula,
  type Join,
  type Source,
  type TableUse,
} from "../builder/definition";
import { fieldKey } from "../builder/fields";
import {
  cohortWords,
  histogramWords,
  columnName,
  fieldName,
  filterValue,
  formulaWords,
  operatorName,
} from "../builder/words";
import { colorNames, type ColorSlot } from "../charts/colors";
import type { Combine } from "../charts/decimal";
import type { DateStyle, NumberStyle } from "../charts/format";
import { describePeriod } from "../sql/periods";
import { compareLines } from "./lines";
import type { QuestionContent } from "./types";
import {
  about,
  compare,
  compareItems,
  isSame,
  longText,
  quote,
  setting,
  tagWords,
  toggle,
  typeName,
  type Words,
} from "./words";

const count = (n: number, one: string) => `${String(n)} ${one}${n === 1 ? "" : "s"}`;

function sqlWords(before = "", after = ""): readonly string[] {
  const lines = compareLines(before, after);
  const [added, removed] = (["added", "removed"] as const).map(
    (kind) => lines.filter((line) => line.kind === kind).length,
  );
  // Only the ends of the lines can be different then.
  return [
    `SQL changed${added === 0 && removed === 0 ? "" : `: ${count(added ?? 0, "line")} added, ${String(removed ?? 0)} removed`}`,
  ];
}

const names = (all: readonly string[]) => all.map(quote).join(", ");

/** The default of a parameter or a filter. */
const defaultOf = (type: string) => (value: string) => (type === "period" ? describePeriod(value) : quote(value));

/** What a parameter has in common with a filter of a dashboard. */
export const inputWords = {
  label: setting("Label"),
  type: setting("Type", typeName),
  default_value: (before: string | null, after: string | null, { after: { type } }: { after: { type: string } }) =>
    setting("Default value", defaultOf(type))(before, after),
  multiple: (_: unknown, after: unknown) => [
    after === true ? "Several values at once allowed" : "Only one value at once allowed",
  ],
  default_values: setting("Default values", names),
  choices: longText("List of values"),
} as const;

const parameterWords: Words<Parameter> = {
  ...inputWords,
  name: () => [], // It is what tells them apart.
  required: (_, after) => [after ? "Now needs a value" : "Needs no value any more"],
};

const combinations: Record<Combine, string> = {
  none: "not combined",
  sum: "added up",
  average: "average",
  min: "smallest",
  max: "largest",
};
const numberStyles: Record<NumberStyle, string> = {
  auto: "automatic",
  plain: "digits only",
  compact: "short",
  percent: "percent",
};
const dateStyles: Record<DateStyle, string> = {
  auto: "automatic",
  iso: "2026-01-31",
  short: "short",
  long: "long",
  month: "month",
  year: "year",
};

const ruleOperators: Record<RuleOperator, string> = {
  equals: "is",
  not_equals: "is not",
  less: "less than",
  less_or_equal: "at most",
  greater: "more than",
  greater_or_equal: "at least",
  contains: "contains",
  is_empty: "is empty",
};
const rules = (all: readonly TableRule[]) =>
  all.map(({ operator, value, color }) => `${color} if ${`${ruleOperators[operator]} ${value}`.trim()}`).join(", ");

/** The names of a dashboard and its filters are those of now, or missing if nobody who sees the question can open it. */
const describeLink = ({ kind, url, dashboard_id, dashboard_name, filters }: TableLink) => {
  if (kind === "url") {
    return url === "" ? "the address in the value" : quote(url);
  }
  const target =
    dashboard_id === null
      ? "a dashboard that is gone"
      : dashboard_name === null
        ? "a dashboard that cannot be opened"
        : `the dashboard ${quote(dashboard_name)}`;
  const sets = filters.map(
    ({ name, filter_id, column }) =>
      `${name ?? (filter_id === null ? "a filter that is gone" : "a filter")} from ${quote(column)}`,
  );
  return `${target}${sets.length === 0 ? "" : `, which sets ${sets.join(", ")}`}`;
};

const columnWords: Words<TableColumn> = {
  column: () => [], // It is what tells them apart.
  label: setting("Name"),
  hidden: (_, after) => [after ? "Hidden" : "Shown again"],
  width: setting("Width", (width: number) => `${String(width)} pixels`),
  number_style: setting("Style of numbers", (value: NumberStyle) => numberStyles[value]),
  decimals: setting("Decimals", String),
  number_prefix: setting("Text before numbers"),
  number_suffix: setting("Text after numbers"),
  date_style: setting("Style of dates", (value: DateStyle) => dateStyles[value]),
  link: (before, after) => {
    const said = setting("Link", describeLink)(before, after);
    // Two that nobody can open have the same words.
    return before !== null && after !== null && describeLink(before) === describeLink(after) ? ["Link changed"] : said;
  },
  colors: setting("Colours", rules),
};

const nameOfColumn = ({ column }: TableColumn) => `Column ${quote(column)} of the table`;

const describeGoal = ({ label, value, column, right_axis }: VisualizationGoal) =>
  `${label === "" ? "" : `${quote(label)} at `}${column === null ? String(value) : `the column ${quote(column)}`}${right_axis ? " on the right axis" : ""}`;

const visualizationWords: Words<Visualization> = {
  type: (before, after) => [`Shown as ${visualizationNames[after]} instead of ${visualizationNames[before]}`],
  x_column: setting("Horizontal axis"),
  group_column: setting("Group of the chart"),
  level_columns: setting("Outer rings", (columns: readonly string[]) => columns.map(quote).join(", ")),
  latitude_column: setting("Latitude"),
  longitude_column: setting("Longitude"),
  size_column: setting("Size of the points"),
  compare_column: setting("Comparison of the KPI card"),
  combine: setting("How rows are combined", (value: Combine) => combinations[value]),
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
  series: (before, after) =>
    compareItems(before, after, {
      keyOf: ({ column }) => column,
      nameOf: ({ column }) => `Values of ${quote(column)}`,
      differences: (old, next) => about(`Values of ${quote(next.column)}`, compare(seriesWords, old, next)),
      order: "Order of the values changed",
    }),
  goals: setting("Goals", (goals: readonly VisualizationGoal[]) => goals.map(describeGoal).join(", ")),
  ranges: setting("Ranges", (ranges: readonly VisualizationRange[]) =>
    ranges
      .map(({ from, label, color }) => `${label === "" ? "" : `${quote(label)} `}from ${String(from)} in ${color}`)
      .join(", "),
  ),
  right_title: setting("Title of the right axis"),
  right_number_style: setting("Style of numbers on the right axis", (value: NumberStyle) => numberStyles[value]),
  right_decimals: setting("Decimals on the right axis", String),
  right_number_prefix: setting("Text before numbers on the right axis"),
  right_number_suffix: setting("Text after numbers on the right axis"),
  show_shading: toggle("Shading of the cells"),
  hide_events: (_, after) => [after ? "Events hidden" : "Events shown again"],
  columns: (before, after) => {
    // One without settings looks like one that is not there.
    const all = (columns: readonly TableColumn[], others: readonly TableColumn[]) => [
      ...columns,
      ...others
        .filter(({ column }) => !columns.some((each) => each.column === column))
        .map(({ column }) => ({ ...plainColumn, column })),
    ];
    const said = compareItems(all(before, after), all(after, before), {
      keyOf: ({ column }) => column,
      nameOf: nameOfColumn,
      differences: (old, next) => about(nameOfColumn(next), compare(columnWords, old, next)),
    });
    const stayed = (columns: readonly TableColumn[], others: readonly TableColumn[]) =>
      columns.map(({ column }) => column).filter((name) => others.some(({ column }) => column === name));
    return said.length > 0 && isSame(stayed(before, after), stayed(after, before))
      ? said
      : [...said, "Order of the columns in the table changed"];
  },
};

const plainColumn: Omit<TableColumn, "column"> = {
  label: "",
  hidden: false,
  width: null,
  number_style: "auto",
  decimals: null,
  number_prefix: "",
  number_suffix: "",
  date_style: "auto",
  link: null,
  colors: [],
};

const seriesWords: Words<Visualization["series"][number]> = {
  column: () => [],
  label: setting("Name"),
  color: setting("Colour", (color: ColorSlot) => colorNames[color].toLowerCase()),
  as_line: (_, after) => [after === true ? "Drawn as a line" : "Not drawn as a line any more"],
  right_axis: (_, after) => [after === true ? "Moved to the right axis" : "Moved to the left axis"],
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
  const places = pairs
    .sort((a, b) => after.indexOf(a.next) - after.indexOf(b.next))
    .map((each) => before.indexOf(each.old));
  const moved = places.some((at, index) => index > 0 && at < (places[index - 1] ?? 0));
  return { added: next, removed: old, changed: pairs.filter(({ old: a, next: b }) => !isSame(a, b)), moved };
}

const describeSorts = ({ sorts, ...definition }: Definition) =>
  sorts
    .flatMap(({ column, descending }) => {
      const by = definition.columns[column];
      return by === undefined
        ? []
        : [`${quote(columnName(by, definition, "other"))}${descending ? ", descending" : ""}`];
    })
    .join("; ");

const tableOf = ({ schema, table }: TableUse) => (schema === "public" ? table : `${schema}.${table}`);

/** What a built question starts from. The name of another question is that of now. */
const sourceName = (source: Source, question: Named | undefined) =>
  source.table !== ""
    ? `the table ${quote(tableOf(source))}`
    : question !== undefined
      ? `the question ${quote(question.name)}`
      : source.question_id === ""
        ? "a question that is gone"
        : "a question that you cannot see";

/** Which filters belong together, whatever the number of their group is: by their places, or by what they are about. */
const groupsOf = ({ filters }: Definition) => filterUnits(filters).map((unit) => unit.join(" "));
const groupsByField = ({ filters }: Definition) =>
  filterUnits(filters)
    .filter((unit) => unit.length > 1)
    .map((unit) => unit.map((at) => fieldKey(filters[at] ?? { alias: "", column: "" })).sort());

interface DefinitionNames {
  labelOf: (parameter: string) => string;
  sources: { before: Named | undefined; after: Named | undefined };
}

const definitionWords = ({ labelOf, sources }: DefinitionNames): Words<Definition> => ({
  source: (before, after) => {
    const [old, next] = [sourceName(before, sources.before), sourceName(after, sources.after)];
    const isOther = before.question_id !== after.question_id || tableOf(before) !== tableOf(after);
    return [
      !isOther
        ? "Name of the source within the question changed"
        : old === next
          ? "Starts from another question"
          : `Starts from ${next} instead of ${old}`,
    ];
  },
  formulas: (before, after, contents) => {
    const [old, next] = [contents.before, contents.after].map(
      (definition) => (formula: Formula) => quote(formulaWords(formula, definition)),
    );
    return compareItems<Formula>(before, after, {
      keyOf: ({ name }) => name,
      nameOf: ({ name }) => `Formula ${quote(name)}`,
      differences: (was, is) => [
        `Formula ${quote(is.name)} changed${old?.(was) === next?.(is) ? "" : ` from ${old?.(was) ?? ""} to ${next?.(is) ?? ""}`}`,
      ],
      order: "Order of the formulas changed",
    });
  },
  joins: (before, after) =>
    compareItems<Join>(before, after, {
      keyOf: ({ alias }) => alias,
      nameOf: (join) => `Table ${quote(tableOf(join))}`,
      differences: (_, next) => [`How the table ${quote(tableOf(next))} is joined changed`],
      order: "Order of the tables changed",
    }),
  columns: (before, after, contents) => {
    const { added, removed, changed, moved } = pair<Column>(before, after);
    const [oldName, newName] = [contents.before, contents.after].map(
      (definition) => (column: Column) => columnName(column, definition, "other"),
    );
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
    return moved || said.length === 0 ? [...said, "Order of the columns changed"] : said;
  },
  filters: (before, after, contents) => {
    // The number of a group says nothing on its own.
    const alone = (filters: readonly Filter[]) => filters.map((filter) => ({ ...filter, group: 0 }));
    const { added, removed, changed, moved } = pair<Filter>(alone(before), alone(after));
    const condition = (filter: Filter) =>
      `${operatorName(filter.operator, "other")} ${filterValue(filter, labelOf)}`.trim();
    const [oldName, newName] = [contents.before, contents.after].map(
      (definition) => (filter: Filter) => fieldName(filter, definition),
    );
    const said = [
      ...added.map((filter) => `Filter on ${newName?.(filter) ?? ""} added: ${condition(filter)}`),
      ...removed.map((filter) => `Filter on ${oldName?.(filter) ?? ""} removed: ${condition(filter)}`),
      ...changed.map(
        ({ old, next }) =>
          `Filter on ${newName?.(next) ?? ""} changed${condition(old) === condition(next) ? "" : ` from ${quote(condition(old))} to ${quote(condition(next))}`}`,
      ),
    ];
    if (moved) {
      said.push("Order of the filters changed");
    }
    if (!isSame(groupsByField(contents.before), groupsByField(contents.after))) {
      return [...said, "Groups of the filters changed"];
    }
    return said.length > 0
      ? said
      : isSame(groupsOf(contents.before), groupsOf(contents.after))
        ? []
        : ["Groups of the filters changed"];
  },
  match_any: (_, after) => [after ? "One of the filters is enough" : "All of the filters have to match"],
  sorts: (_, __, { before, after }) => {
    const [old, next] = [describeSorts(before), describeSorts(after)];
    // The number of a column changes if another one comes before it.
    return old === next ? [] : [next === "" ? "Sort removed" : `Sorted by ${next}`];
  },
  row_limit: (before, after) => [
    after === 0
      ? "Limit of rows removed"
      : before === 0
        ? `Limited to ${after.toLocaleString("en")} rows`
        : `Limit of rows changed from ${before.toLocaleString("en")} to ${after.toLocaleString("en")}`,
  ],
  fill_periods: (_, after) => [
    after ? "Periods without rows are shown" : "Periods without rows are not shown any more",
  ],
  cohort: (before, after, contents) => [
    before === undefined
      ? "Shows retention (cohorts) now"
      : after === undefined
        ? "Does not show retention (cohorts) any more"
        : `Retention (cohorts) changed from ${quote(cohortWords(before, contents.before))} to ${quote(cohortWords(after, contents.after))}`,
  ],
  histogram: (before, after, contents) => [
    before === undefined
      ? "Shows a distribution (histogram) now"
      : after === undefined
        ? "Does not show a distribution (histogram) any more"
        : `Distribution (histogram) changed from ${quote(histogramWords(before, contents.before))} to ${quote(histogramWords(after, contents.after))}`,
  ],
  box: (before, after, contents) => [
    before === undefined
      ? "Shows a distribution (box plot) now"
      : after === undefined
        ? "Does not show a distribution (box plot) any more"
        : `The values whose spread is shown changed from ${quote(fieldName(before, contents.before))} to ${quote(fieldName(after, contents.after))}`,
  ],
});

const questionWords: Words<QuestionContent> = {
  name: setting("Name"),
  description: longText("Description"),
  connection: (before, after) => [`Connection changed from ${quote(before.name)} to ${quote(after.name)}`],
  connection_id: () => [], // It is that of the connection.
  kind: () => [], // It never changes.
  sql: sqlWords,
  source_question: () => [], // It is that of the definition, or it only has another name.
  definition: (before, after, { before: old, after: next }) => {
    if (before === undefined || after === undefined) {
      return ["What it asks changed"];
    }
    const labelOf = (name: string) => {
      const label = next.parameters.find((parameter) => parameter.name === name)?.label.trim() ?? "";
      return label === "" ? name : label;
    };
    return compare(
      definitionWords({ labelOf, sources: { before: old.source_question, after: next.source_question } }),
      fromSent(before),
      fromSent(after),
    );
  },
  parameters: (before, after) =>
    compareItems(before, after, {
      keyOf: ({ name }) => name,
      nameOf: ({ name }) => `Parameter ${name}`,
      differences: (old, next) => about(`Parameter ${next.name}`, compare(parameterWords, old, next)),
      order: "Order of the parameters changed",
    }),
  visualization: (before, after) => compare(visualizationWords, before, after),
  tags: tagWords,
};

export const compareQuestions = (before: QuestionContent, after: QuestionContent) =>
  compare(questionWords, before, after);
