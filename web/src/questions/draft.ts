import type { Parameter, Question, QuestionInput, QuestionKind, TableColumn, Visualization } from "../api/types";
import {
  type Definition,
  fromSent,
  isDefinition,
  nameOfBoxes,
  namesBesides,
  parametersOf,
} from "../builder/definition";
import { newQuestionNames } from "../connections/access";
import { declarationsFor, type ParameterDeclaration } from "../sql/parameters";
import { fromSeveral } from "../sql/several";
import { toDeclaration } from "./declaration";
import { followTable, toSent } from "./tableColumns";
import {
  boxesOf,
  cohortChart,
  followColumns,
  histogramChart,
  type NamedChartSpec,
  tableVisualization,
  toChartSpec,
  toVisualization,
} from "./visualization";

interface DraftOfAnyKind {
  connectionId: string;
  name: string;
  description: string;
  tags: readonly string[];
  /** The saved ones from which this person began. */
  knownTags?: readonly string[] | undefined;
  /** Where it goes when it is saved as a new question. */
  folderId?: string | undefined;
  /** All that were ever declared, also for parameters that are not in use now. */
  declarations: readonly ParameterDeclaration[];
  /** How dashboards and the page of the question show it. */
  showAs: "table" | "chart";
  /** The settings of the chart, once somebody chose them. */
  chart?: NamedChartSpec | undefined;
  /** The settings of the table. */
  columns: readonly TableColumn[];
  /** The version that was changed. */
  version?: number | undefined;
  /** It was made on another connection, and nobody asked this one yet. */
  isMoved?: boolean | undefined;
  /** It was made for the page that opens now, so nothing comes back. */
  isJustMade?: boolean | undefined;
  /** The saved question from whose answer somebody went on. The names of lists mean the same as there. */
  startsFrom?: string | undefined;
  /** The folder from whose charts somebody went on. Its events stay until this one is saved in a folder of its own. */
  eventsFrom?: string | undefined;
}

/** The folder whose events are on the chart of a draft. */
export const eventsFolderOf = (draft: Draft, saved: Question | undefined) =>
  saved?.folder_id ?? draft.folderId ?? draft.eventsFrom;

export interface SqlDraft extends DraftOfAnyKind {
  kind: "sql";
  sql: string;
}

export interface BuilderDraft extends DraftOfAnyKind {
  kind: "builder";
  /** Undefined until a table is chosen. */
  definition?: Definition | undefined;
}

/** What a person is writing or building: a new question, or changes to a saved one. */
export type Draft = SqlDraft | BuilderDraft;

/**
 * Under which the drafts of new questions are kept, which is also the end of their address.
 * Others have the id of their question.
 */
export const newDraftName = newQuestionNames.sql;

/** A draft with another definition. Its chart and its table name columns, so they change in the same moment. */
export function redefine(
  draft: BuilderDraft,
  definition: Definition,
): Pick<BuilderDraft, "definition" | "chart" | "columns" | "showAs"> {
  if ((draft.definition?.cohort === undefined) !== (definition.cohort === undefined)) {
    // The result has nothing in common with the one before.
    return definition.cohort === undefined
      ? { definition, chart: undefined, columns: [], showAs: "table" }
      : { definition, chart: cohortChart, columns: [], showAs: "chart" };
  }
  if ((draft.definition?.histogram === undefined) !== (definition.histogram === undefined)) {
    return definition.histogram === undefined
      ? { definition, chart: undefined, columns: [], showAs: "table" }
      : { definition, chart: histogramChart, columns: [], showAs: "chart" };
  }
  if ((draft.definition?.box === undefined) !== (definition.box === undefined)) {
    return definition.box === undefined
      ? { definition, chart: undefined, columns: [], showAs: "table" }
      : { definition, chart: boxesOf(nameOfBoxes(definition)), columns: [], showAs: "chart" };
  }
  const before = draft.definition?.columns ?? [];
  const chart = followColumns(draft.chart, before, definition.columns, namesBesides(definition));
  return {
    definition,
    // The only group can come, go or change, and with it what the boxes are of.
    chart:
      definition.box !== undefined && chart?.type === "boxplot"
        ? { ...chart, x: nameOfBoxes(definition) ?? "" }
        : chart,
    columns: followTable(draft.columns, before, definition.columns, namesBesides(definition)),
    showAs: draft.showAs,
  };
}

const converted = "sql-of-";
const continued = "next-of-";

/** Under which the SQL is kept that a built question was continued as. `name` is that of the question. */
export const convertedDraftName = (name: string) => converted + name;

/** The same for a question that goes on from a part of the result of another one. Each has its own. */
export const nextDraftName = () => `${continued}${crypto.randomUUID()}`;

export const isNewDraft = (name: string) =>
  Object.values(newQuestionNames).includes(name) || name.startsWith(converted) || name.startsWith(continued);

/** The kind of the new question at an address, or undefined if it is that of a saved one. */
export const newKindOf = (id: string): QuestionKind | undefined =>
  (Object.keys(newQuestionNames) as QuestionKind[]).find((kind) => newQuestionNames[kind] === id);

const empty: DraftOfAnyKind = {
  connectionId: "",
  name: "",
  description: "",
  tags: [],
  declarations: [],
  showAs: "table",
  columns: [],
};
export const emptyDraft: SqlDraft = { ...empty, kind: "sql", sql: "" };
export const emptyBuilderDraft: BuilderDraft = { ...empty, kind: "builder" };

const fromDeclaration = ({ name, label, type, required, choices, ...rest }: ParameterDeclaration): Parameter => ({
  name,
  label,
  type,
  ...fromSeveral(rest),
  required,
  ...(choices === undefined ? {} : { choices }),
});

/** The declarations that some SQL needs, as the API takes them. */
export const toParameters = (sql: string, declarations: readonly ParameterDeclaration[]): Parameter[] =>
  declarationsFor(sql, declarations).map(fromDeclaration);

/** The declarations that a question uses, in the order in which people see them. */
export function declarationsOf(draft: Draft): readonly ParameterDeclaration[] {
  if (draft.kind === "sql") {
    return declarationsFor(draft.sql, draft.declarations);
  }
  const used = draft.definition === undefined ? new Set() : parametersOf(draft.definition);
  return draft.declarations.filter(({ name }) => used.has(name));
}

/** The declarations for SQL of the history. A built question leaves out a filter without a value, and SQL cannot. */
export const declarationsForPast = (sql: string, kind: QuestionKind | null, known: readonly ParameterDeclaration[]) =>
  declarationsFor(sql, known).map((declaration) =>
    kind === "builder" ? { ...declaration, required: true } : declaration,
  );

/** For a run, which needs no lists. One that is not complete yet must not keep the query from running. */
export const withoutLists = (parameters: readonly Parameter[]): Parameter[] =>
  parameters.map((parameter) => ({ ...parameter, choices: undefined }));

export const parametersToSend = (draft: Draft): Parameter[] => declarationsOf(draft).map(fromDeclaration);

function sharedOf(question: Question): DraftOfAnyKind {
  const chart = toChartSpec(question.visualization);
  return {
    connectionId: question.connection.id,
    name: question.name,
    description: question.description,
    tags: question.tags,
    knownTags: question.tags,
    declarations: question.parameters.map(toDeclaration),
    showAs: chart === undefined ? "table" : "chart",
    chart,
    columns: question.visualization.columns,
    version: question.version,
  };
}

export const toSqlDraft = (question: Question): SqlDraft => ({
  ...sharedOf(question),
  kind: "sql",
  sql: question.sql ?? "",
});

export const toBuilderDraft = (question: Question): BuilderDraft => ({
  ...sharedOf(question),
  kind: "builder",
  definition: question.definition && fromSent(question.definition),
});

export const toDraft = (question: Question): Draft =>
  question.kind === "sql" ? toSqlDraft(question) : toBuilderDraft(question);

/** `before` is the saved visualization, whose other settings stay. */
export function toQuestionInput(draft: Draft, before: Visualization = tableVisualization): QuestionInput {
  return {
    connection_id: draft.connectionId,
    name: draft.name,
    description: draft.description,
    kind: draft.kind,
    ...(draft.kind === "sql"
      ? { sql: draft.sql }
      : draft.definition === undefined
        ? {}
        : { definition: fromSent(draft.definition) }),
    parameters: parametersToSend(draft),
    visualization: {
      ...toVisualization(draft.showAs === "chart" ? draft.chart : undefined, before),
      columns: toSent(draft.columns),
    },
    tags: draft.tags,
    ...(draft.knownTags === undefined ? {} : { known_tags: draft.knownTags }),
    ...(draft.version === undefined ? {} : { version: draft.version }),
    ...(draft.folderId === undefined ? {} : { folder_id: draft.folderId }),
  };
}

export const isEmptyDraft = (draft: Draft) =>
  draft.kind === "sql" ? draft.sql.trim() === "" : draft.definition === undefined;

/** Whether saving would change something. */
export function isChanged(draft: Draft, saved: Question | undefined): boolean {
  if (saved === undefined) {
    return !isEmptyDraft(draft);
  }
  // The version is not something that a person changes, and nor is a tag that got another name.
  const tags = draft.tags.join("\n") === draft.knownTags?.join("\n") ? saved.tags : draft.tags;
  const content = (of: Draft) =>
    JSON.stringify(toQuestionInput({ ...of, version: undefined, knownTags: undefined }, saved.visualization));
  return content({ ...draft, tags }) !== content(toDraft(saved));
}

/** Reads what drafts.ts kept. It may come from an older version of this app, which had only SQL. */
export function parseDraft(stored: unknown): Draft | undefined {
  if (typeof stored !== "object" || stored === null) {
    return undefined;
  }
  const isBuilder = (stored as Partial<Draft>).kind === "builder";
  const draft: Draft = isBuilder ? { ...emptyBuilderDraft, ...stored } : { ...emptyDraft, ...stored };
  const texts = [draft.connectionId, draft.name, draft.description, draft.kind === "sql" ? draft.sql : ""];
  const valid = draft.kind === "sql" || draft.definition === undefined || isDefinition(draft.definition);
  if (
    !valid ||
    !texts.every((text) => typeof text === "string") ||
    !Array.isArray(draft.declarations) ||
    !Array.isArray(draft.tags) ||
    !Array.isArray(draft.columns)
  ) {
    return undefined;
  }
  // An older version may not have had every part.
  return draft.kind === "builder" && draft.definition !== undefined
    ? { ...draft, definition: fromSent(draft.definition) }
    : draft;
}
