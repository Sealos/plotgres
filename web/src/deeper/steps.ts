import type { Parameter, Question, TableColumn } from "../api/types";
import {
  columnNames,
  type Definition,
  type Field,
  fromSent,
  nameOfBoxes,
  newColumn,
  type SentDefinition,
} from "../builder/definition";
import type { ChartPart } from "../charts/part";
import { emptyBuilderDraft, type BuilderDraft, redefine, withoutLists } from "../questions/draft";
import { toDeclaration } from "../questions/declaration";
import { boxesOf, type NamedChartSpec, toChartSpec } from "../questions/visualization";
import { isDate, type PeriodDays } from "../sql/periods";
import { fromSentValue, type SentValue } from "../sql/several";
import type { Period } from "../results/resultSet";
import { valueText } from "../charts/partValues";

/** A question made without SQL whose result is on the screen, with the values that it was asked with. */
export interface AskedQuestion {
  /** The saved question that it is, or from which it started. Its lists are those of the team, if it is one of the team. */
  startsFrom?: string | undefined;
  connectionId: string;
  definition: Definition;
  parameters: readonly Parameter[];
  values: Readonly<Record<string, SentValue>>;
  /** The days that its periods meant, so that a new day changes nothing. */
  periods?: Readonly<Record<string, PeriodDays>> | undefined;
  /** When its query ran, if the result was stored. The rows behind it are those of now. */
  storedAt?: string | undefined;
  /** The folder whose events its chart shows. */
  eventsFrom?: string | undefined;
  chart: NamedChartSpec | undefined;
  columns: readonly TableColumn[];
}

/** A question as the server has it, with the values of its answer. Undefined if this person may not know how it was built. */
export const askedQuestion = (
  question: Question,
  values: AskedQuestion["values"],
  { periods, storedAt, eventsFrom }: Pick<AskedQuestion, "periods" | "storedAt" | "eventsFrom"> = {},
): AskedQuestion | undefined =>
  question.definition === undefined
    ? undefined
    : {
        startsFrom: question.id,
        connectionId: question.connection.id,
        definition: fromSent(question.definition),
        parameters: question.parameters,
        values,
        periods,
        storedAt,
        eventsFrom,
        chart: toChartSpec(question.visualization),
        columns: question.visualization.columns,
      };

/** What a request says about where it starts. */
export const originOf = (startsFrom: string | undefined) =>
  startsFrom === undefined ? {} : { starts_from: startsFrom };

/** What the server offers, see internal/builder/steps.go. */
export interface NextStep {
  kind: "finer" | "split" | "only";
  time_bucket?: Period;
  split_by?: string;
  /** The group that is fixed. */
  column: number;
  definition: SentDefinition;
}

/** How a part can be compared with another period, see internal/builder/compare.go. */
export interface Comparable {
  /** Positions in the columns. */
  period: number;
  measure: number;
  /** The start of the period right before. */
  with: string;
  /** The first `tried` ones probably have few values. */
  columns: readonly { field: Partial<Field>; title: string }[];
  tried: number;
  /** The measure for each period. Missing if ordinary filters cannot say the same. */
  over_time?: SentDefinition;
  /** The day in the time zone of the connection. */
  today: string;
}

/** The columns of a definition that form its groups, or all if it lists rows. */
export const groupColumns = ({ columns, histogram }: Definition): readonly number[] =>
  histogram !== undefined ? [0, 1] : [...columns.keys()].filter((index) => columns[index]?.aggregate === "");

export const isSummarized = ({ columns, box, histogram }: Definition) =>
  box !== undefined || histogram !== undefined || columns.some(({ aggregate }) => aggregate !== "");

/** Undefined for a period without an end. */
const dayBefore = (date: string) =>
  isDate(date) ? new Date(Date.parse(date) - 86_400_000).toISOString().slice(0, 10) : undefined;

/** The values for a request, in which periods are the days that they meant. */
export const valuesThen = ({ values, periods = {}, parameters }: AskedQuestion): Readonly<Record<string, SentValue>> =>
  Object.fromEntries(
    Object.entries({ ...Object.fromEntries(Object.keys(periods).map((name) => [name, null])), ...values })
      .filter(([name]) => parameters.some((each) => each.name === name))
      .map(([name, value]) => {
        const days = Object.hasOwn(periods, name) ? periods[name] : undefined;
        const last = days && dayBefore(days.end);
        return [
          name,
          days === undefined || last === undefined || !isDate(days.start) ? value : `${days.start}..${last}`,
        ];
      }),
  );

/** The question of a step, as unsaved work: with what the values were as its defaults, and a chart that fits it. */
export function draftOf(step: NextStep, asked: AskedQuestion, measure: number | undefined): BuilderDraft {
  const definition = fromSent(step.definition);
  const used = new Set(definition.filters.map(({ parameter }) => parameter));
  const start: BuilderDraft = {
    ...emptyBuilderDraft,
    connectionId: asked.connectionId,
    declarations: withoutLists(asked.parameters)
      .filter(({ name }) => used.has(name))
      .map(toDeclaration)
      .map((each) =>
        Object.hasOwn(asked.values, each.name)
          ? { ...each, defaultValue: fromSentValue(asked.values[each.name] ?? null, each.multiple) || null }
          : each,
      ),
    definition: asked.definition,
    chart: asked.chart,
    columns: asked.columns,
    showAs: asked.chart === undefined ? "table" : "chart",
    isJustMade: true,
    startsFrom: asked.startsFrom,
    eventsFrom: asked.eventsFrom,
  };
  if (step.kind === "only") {
    return { ...start, ...redefine(start, definition) };
  }
  const names = columnNames(definition.columns);
  if (definition.box !== undefined) {
    return { ...start, definition, chart: boxesOf(nameOfBoxes(definition)), columns: [], showAs: "chart" };
  }
  const own = measure === undefined ? undefined : asked.definition.columns[measure];
  const isOwn = ({ aggregate, column, formula }: Definition["columns"][number]) =>
    aggregate !== "" && aggregate === own?.aggregate && column === own.column && formula === own.formula;
  const drawn = Math.max(
    definition.columns.findIndex(isOwn),
    definition.columns.findIndex(({ aggregate }) => aggregate !== ""),
  );
  const group = definition.columns.findIndex(({ aggregate }, index) => index > 0 && aggregate === "");
  const chart: NamedChartSpec = {
    type: "bar",
    x: names[0] ?? "",
    series: [{ column: names[drawn] ?? "" }],
    ...(group < 0 ? {} : { group: names[group] ?? "", combine: "sum" as const, stacked: true }),
  };
  return { ...start, definition, chart, columns: [], showAs: "chart" };
}

/** The question over time, split by another column. */
export function splitOverTime(overTime: SentDefinition, by: Partial<Field>, title: string): NextStep {
  const { columns = [], ...rest } = overTime;
  const [period, ...others] = columns;
  return {
    kind: "split",
    split_by: title,
    column: -1,
    definition: { ...rest, columns: [...(period === undefined ? [] : [period]), newColumn(by), ...others] },
  };
}

const readable = (name: string) => name.replaceAll("_", " ");

/** What a step is called in the menu. */
export function nameOfStep(step: NextStep, part: ChartPart, { definition }: AskedQuestion): string {
  switch (step.kind) {
    case "finer":
      return `Show by ${step.time_bucket ?? "period"}`;
    case "split":
      return `Split by ${readable(step.split_by ?? "")}`;
    case "only": {
      const texts = [
        ...new Set(part.rows.map((row) => valueText(part, step.column, part.result.value(row, step.column)))),
      ];
      const what = texts.length > 2 ? `these ${String(texts.length)} values` : texts.join(" and ");
      return isSummarized(definition) ? `Only ${what}` : `Only rows with ${what}`;
    }
  }
}
