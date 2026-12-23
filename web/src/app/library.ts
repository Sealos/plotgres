import { createContext, use } from "react";

import type { DashboardSummary, QuestionSummary, VisualizationType } from "../api/types";
import { type Resource, useResource } from "../api/useResource";
import type { IconName } from "../ui";

export type LibraryKind = "dashboards" | "questions";

export interface Library {
  dashboards: Resource<{ dashboards: readonly DashboardSummary[] }>;
  questions: Resource<{ questions: readonly QuestionSummary[] }>;
}

/** The lists of dashboards and questions, which the shell shows beside every page. */
export const LibraryContext = createContext<Library | undefined>(undefined);

export const useLibrary = () => use(LibraryContext);

/** The list of the shell, or one of its own for a page that is shown without it. */
export function useDashboards() {
  const library = useLibrary();
  const own = useResource<{ dashboards: readonly DashboardSummary[] }>(library === undefined ? "/api/dashboards" : undefined);
  return library?.dashboards ?? own;
}

export function useQuestions() {
  const library = useLibrary();
  const own = useResource<{ questions: readonly QuestionSummary[] }>(library === undefined ? "/api/questions" : undefined);
  return library?.questions ?? own;
}

/** Takes a deleted question off the list at once, so that nothing asks for it before the list is loaded again. */
export function withoutQuestion(questions: Library["questions"] | undefined, id: string) {
  if (questions?.data !== undefined) {
    questions.replace({ questions: questions.data.questions.filter((question) => question.id !== id) });
  }
}

export const visualizationNames: Record<VisualizationType, string> = {
  table: "Table",
  line: "Line chart",
  area: "Area chart",
  bar: "Bar chart",
  pie: "Pie chart",
  scatter: "Scatter chart",
  kpi: "KPI card",
  pivot: "Pivot table",
};

export const visualizationIcons: Record<VisualizationType, IconName> = {
  table: "table",
  line: "chart-line",
  area: "chart-area",
  bar: "chart-bar",
  pie: "chart-pie",
  scatter: "chart-scatter",
  kpi: "figure",
  pivot: "pivot",
};

/** What the lists can be narrowed to, in the address: { type: "bar" }. */
export const facetNames = ["author", "connection", "type"] as const;
export type Facets = Partial<Record<(typeof facetNames)[number], string>>;

export function readFacets(search: URLSearchParams): Facets {
  return Object.fromEntries(facetNames.flatMap((name) => (search.has(name) ? [[name, search.get(name)]] : [])));
}

/** Whether something can be chosen: what is the same for all items narrows nothing. */
export const hasChoice = (items: readonly (DashboardSummary | QuestionSummary)[]) =>
  [
    items.map(({ created_by }) => created_by.id),
    items.map((item) => ("connection" in item ? item.connection.id : "")),
    items.map((item) => ("visualization_type" in item ? item.visualization_type : "")),
  ].some((values) => new Set(values).size > 1);

export const fits = (item: DashboardSummary | QuestionSummary, { author, connection, type }: Facets) =>
  (author === undefined || item.created_by.id === author) &&
  (connection === undefined || ("connection" in item && item.connection.id === connection)) &&
  (type === undefined || ("visualization_type" in item && item.visualization_type === type));
