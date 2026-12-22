import type { Parameter, Question, QuestionInput, Visualization } from "../api/types";
import { declarationsFor, type ParameterDeclaration } from "../sql/parameters";
import { type NamedChartSpec, tableVisualization, toChartSpec, toVisualization } from "./visualization";

/** What a person is writing: a new question, or changes to a saved one. */
export interface Draft {
  connectionId: string;
  name: string;
  description: string;
  sql: string;
  /** All that were ever declared, also for parameters that are not in the SQL now. */
  declarations: readonly ParameterDeclaration[];
  /** How dashboards and the page of the question show it. */
  showAs: "table" | "chart";
  /** The settings of the chart, once somebody chose them. */
  chart?: NamedChartSpec | undefined;
  /** The version that was changed. */
  version?: number | undefined;
}

/** Under which the draft of a new question is kept. Others have the id of their question. */
export const newDraftName = "new";

export const emptyDraft: Draft = {
  connectionId: "",
  name: "",
  description: "",
  sql: "",
  declarations: [],
  showAs: "table",
};

export const toDeclaration = ({ name, label, type, default_value, required }: Parameter): ParameterDeclaration => ({
  name,
  label,
  type,
  defaultValue: default_value,
  required,
});

/** The declarations that some SQL needs, as the API takes them. */
export function toParameters(sql: string, declarations: readonly ParameterDeclaration[]): Parameter[] {
  return declarationsFor(sql, declarations).map(({ name, label, type, defaultValue, required }) => ({
    name,
    label,
    type,
    default_value: defaultValue,
    required,
  }));
}

export function toDraft(question: Question): Draft {
  const chart = toChartSpec(question.visualization);
  return {
    connectionId: question.connection.id,
    name: question.name,
    description: question.description,
    sql: question.sql ?? "",
    declarations: question.parameters.map(toDeclaration),
    showAs: chart === undefined ? "table" : "chart",
    chart,
    version: question.version,
  };
}

/** `before` is the saved visualization, whose other settings stay. */
export function toQuestionInput(draft: Draft, before: Visualization = tableVisualization): QuestionInput {
  return {
    connection_id: draft.connectionId,
    name: draft.name,
    description: draft.description,
    kind: "sql",
    sql: draft.sql,
    parameters: toParameters(draft.sql, draft.declarations),
    visualization: toVisualization(draft.showAs === "chart" ? draft.chart : undefined, before),
    ...(draft.version === undefined ? {} : { version: draft.version }),
  };
}

/** Whether saving would change something. */
export function isChanged(draft: Draft, saved: Question | undefined): boolean {
  if (saved === undefined) {
    return draft.sql.trim() !== "";
  }
  // The version is not something that a person changes.
  const content = (of: Draft) => JSON.stringify(toQuestionInput({ ...of, version: undefined }, saved.visualization));
  return content(draft) !== content(toDraft(saved));
}

/** Reads what drafts.ts kept. It may come from an older version of this app. */
export function parseDraft(stored: unknown): Draft | undefined {
  if (typeof stored !== "object" || stored === null) {
    return undefined;
  }
  const draft = { ...emptyDraft, ...stored };
  const texts = [draft.connectionId, draft.name, draft.description, draft.sql];
  return texts.every((text) => typeof text === "string") && Array.isArray(draft.declarations) ? draft : undefined;
}
