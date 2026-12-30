import { createContext, use } from "react";

import type { DashboardSummary, Facet, Folder, LibraryFacets, QuestionSummary, Rest } from "../api/types";
import { type Resource, useResource } from "../api/useResource";
import { type Kind, kindOf, type VisualizationType, visualizationTypes } from "../charts/kinds";
import type { IconName } from "../ui";
import { isWithin } from "./folders";

export type LibraryKind = "dashboards" | "questions";

export type DashboardList = { dashboards: readonly DashboardSummary[] } & Rest;
export type QuestionList = { questions: readonly QuestionSummary[] } & Rest;

/**
 * What the shell has loaded. A library with up to 200 questions and 200 dashboards is complete with it, and is searched and
 * filtered here. Of a larger one it has the first ones, and pages.ts asks for the others.
 */
export interface Library {
  dashboards: Resource<DashboardList>;
  questions: Resource<QuestionList>;
  folders: Resource<{ folders: readonly Folder[] }>;
  /** Counts the changes that were made here, after which everything that was loaded in pages is loaded again. */
  changes: number;
}

export type LibraryItem = DashboardSummary | QuestionSummary;

export const isQuestion = (item: LibraryItem): item is QuestionSummary => "visualization_type" in item;

export const iconOf = (item: LibraryItem): IconName =>
  isQuestion(item) ? visualizationIcons[item.visualization_type] : "dashboards";

export const pathOfItem = (item: LibraryItem) => `/${isQuestion(item) ? "questions" : "dashboards"}/${item.id}`;

const none: readonly Folder[] = [];

/** The lists of dashboards and questions, which the shell shows beside every page. */
export const LibraryContext = createContext<Library | undefined>(undefined);

export const useLibrary = () => use(LibraryContext);

/** By what the list on the page can be narrowed, which the shell shows beside it. undefined while it is loaded. */
export const FacetsContext = createContext<LibraryFacets | undefined>(undefined);

/** The list of the shell, or one of its own for a page that is shown without it. */
export function useDashboards() {
  const library = useLibrary();
  const own = useResource<DashboardList>(library === undefined ? "/api/dashboards" : undefined);
  return library?.dashboards ?? own;
}

export function useQuestions() {
  const library = useLibrary();
  const own = useResource<QuestionList>(library === undefined ? "/api/questions" : undefined);
  return library?.questions ?? own;
}

/** All folders, or none while they load: everything then counts as being at the top. */
export function useFolders() {
  const library = useLibrary();
  const own = useResource<{ folders: readonly Folder[] }>(library === undefined ? "/api/folders" : undefined);
  const { data, error, reload } = library?.folders ?? own;
  return { folders: data?.folders ?? none, isLoaded: data !== undefined, error, reload };
}

/** Takes a deleted question off the list at once, so that nothing asks for it before the list is loaded again. */
export function withoutQuestion(questions: Library["questions"] | undefined, id: string) {
  if (questions?.data !== undefined) {
    questions.replace({
      ...questions.data,
      questions: questions.data.questions.filter((question) => question.id !== id),
    });
  }
}

const ofKinds = <K extends "name" | "icon">(key: K) =>
  Object.fromEntries(visualizationTypes.map((type) => [type, kindOf(type)[key]])) as Record<VisualizationType, Kind[K]>;
export const visualizationNames = ofKinds("name");
export const visualizationIcons = ofKinds("icon");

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

/** A filter with one value at a time, and what can be chosen. */
export interface OfferedFacet {
  name: "type" | "connection" | "author";
  title: string;
  icon: IconName;
  values: readonly (Facet & { icon?: IconName })[];
}

/** The filters beside folders and tags, in the order in which they are shown. */
export const offeredFacets = ({ types, connections, authors }: LibraryFacets): readonly OfferedFacet[] => [
  {
    name: "type",
    title: "Shown as",
    icon: "chart",
    values: types.map((type) => ({
      ...type,
      name: visualizationNames[type.id as VisualizationType],
      icon: visualizationIcons[type.id as VisualizationType],
    })),
  },
  { name: "connection", title: "Connection", icon: "connections", values: connections },
  { name: "author", title: "Author", icon: "user", values: authors },
];

/** The address with one choice more or less. The one of useListAddress has what was typed into the search. */
export function withFacet(
  search: URLSearchParams,
  name: (typeof facetNames)[number] | "tag",
  value: string | undefined,
  chosen = false,
): string {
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

/** How often each value occurs, the most frequent first. */
function count(values: readonly { id: string; name: string }[]): readonly Facet[] {
  const found = new Map<string, Facet>();
  for (const { id, name } of values) {
    found.set(id, { id, name, count: (found.get(id)?.count ?? 0) + 1 });
  }
  return [...found.values()].sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
}

/** What the server says about a library that is not loaded completely. */
export function facetsOf(items: readonly LibraryItem[]): LibraryFacets {
  const questions = items.filter(isQuestion);
  return {
    total: items.length,
    folders: count(items.map(({ folder_id }) => ({ id: folder_id, name: "" }))),
    tags: count(items.flatMap(({ tags }) => tags.map((tag) => ({ id: tag, name: tag })))),
    types: count(questions.map(({ visualization_type }) => ({ id: visualization_type, name: "" }))),
    connections: count(questions.map(({ connection }) => connection)),
    authors: count(items.map(({ created_by }) => created_by)),
  };
}

/** Whether something can be chosen: what is the same for all items narrows nothing. */
export const hasChoice = ({ total, folders, tags, types, connections, authors }: LibraryFacets) =>
  [folders, types, connections, authors].some((values) => values.length > 1) ||
  tags.some(({ count: times }) => times < total);

export const fits = (
  item: LibraryItem,
  { author, connection, type, folder, tags = [] }: Facets,
  folders: readonly Folder[],
) =>
  (author === undefined || item.created_by.id === author) &&
  (connection === undefined || ("connection" in item && item.connection.id === connection)) &&
  (type === undefined || ("visualization_type" in item && item.visualization_type === type)) &&
  (folder === undefined || isWithin(folders, folder, item.folder_id)) &&
  tags.every((tag) => item.tags.includes(tag));
