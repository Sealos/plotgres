import { createContext, use } from "react";

import type { DashboardSummary, Folder, QuestionSummary, VisualizationType } from "../api/types";
import { type Resource, useResource } from "../api/useResource";
import type { IconName } from "../ui";
import { isWithin } from "./folders";

export type LibraryKind = "dashboards" | "questions";

export interface Library {
  dashboards: Resource<{ dashboards: readonly DashboardSummary[] }>;
  questions: Resource<{ questions: readonly QuestionSummary[] }>;
  folders: Resource<{ folders: readonly Folder[] }>;
}

export type LibraryItem = DashboardSummary | QuestionSummary;

export const isQuestion = (item: LibraryItem): item is QuestionSummary => "visualization_type" in item;

export const iconOf = (item: LibraryItem): IconName => (isQuestion(item) ? visualizationIcons[item.visualization_type] : "dashboards");

export const pathOfItem = (item: LibraryItem) => `/${isQuestion(item) ? "questions" : "dashboards"}/${item.id}`;

const none: readonly Folder[] = [];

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

/** All folders, or none while they load: everything then counts as being at the top. */
export function useFolders() {
  const library = useLibrary();
  const own = useResource<{ folders: readonly Folder[] }>(library === undefined ? "/api/folders" : undefined);
  const { data, error, reload } = library?.folders ?? own;
  return { folders: data?.folders ?? none, isLoaded: data !== undefined, error, reload };
}

/** The tags of what this person may see, for suggestions. */
export function useKnownTags(): readonly string[] {
  const library = useLibrary();
  const items = [...(library?.dashboards.data?.dashboards ?? []), ...(library?.questions.data?.questions ?? [])];
  return [...new Set(items.flatMap(({ tags }) => tags))].sort();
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
  map: "Map",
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
  map: "map",
};

/** What the lists can be narrowed to, in the address: { type: "bar" }. */
export const facetNames = ["author", "connection", "type", "folder"] as const;
export type Facets = Partial<Record<(typeof facetNames)[number], string>> & {
  /** Something has to have all of them. */
  tags?: readonly string[];
};

export function readFacets(search: URLSearchParams): Facets {
  const tags = search.getAll("tag");
  return {
    ...Object.fromEntries(facetNames.flatMap((name) => (search.has(name) ? [[name, search.get(name)]] : []))),
    ...(tags.length === 0 ? {} : { tags }),
  };
}

/** The address with one choice more or less. What was typed into the search stays. */
export function withFacet(search: URLSearchParams, name: (typeof facetNames)[number] | "tag", value: string | undefined, chosen = false): string {
  const next = new URLSearchParams(search);
  if (name === "folder" || ["archive", "others"].includes(next.get("view") ?? "")) {
    next.delete("view"); // That is another way to choose what to see, or a list without filters.
  }
  if (name === "tag" && value !== undefined) {
    next.delete(name, value);
    if (!chosen) {
      next.append(name, value);
    }
  } else if (value === undefined || chosen) {
    next.delete(name);
  } else {
    next.set(name, value);
  }
  return next.toString();
}

/** Whether something can be chosen: what is the same for all items narrows nothing. */
export const hasChoice = (items: readonly LibraryItem[]) =>
  [
    items.map(({ folder_id }) => folder_id),
    items.map(({ tags }) => tags.join("\n")),
    items.map(({ created_by }) => created_by.id),
    items.map((item) => ("connection" in item ? item.connection.id : "")),
    items.map((item) => ("visualization_type" in item ? item.visualization_type : "")),
  ].some((values) => new Set(values).size > 1);

export const fits = (item: LibraryItem, { author, connection, type, folder, tags = [] }: Facets, folders: readonly Folder[]) =>
  (author === undefined || item.created_by.id === author) &&
  (connection === undefined || ("connection" in item && item.connection.id === connection)) &&
  (type === undefined || ("visualization_type" in item && item.visualization_type === type)) &&
  (folder === undefined || isWithin(folders, folder, item.folder_id)) &&
  tags.every((tag) => item.tags.includes(tag));
