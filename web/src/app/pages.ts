import { useCallback, useEffect, useEffectEvent, useMemo, useRef, useState } from "react";

import type { ApiClient } from "../api/client";
import { type ApiError, isAborted } from "../api/errors";
import { toApiError } from "../api/failures";
import type { DashboardSummary, Folder, LibraryFacets, QuestionSummary } from "../api/types";
import { type Resource, useResource } from "../api/useResource";
import { useSession } from "../session/session";
import { useLatest } from "./late";
import {
  type Facets,
  facetsOf,
  fits,
  isQuestion,
  type LibraryItem,
  type LibraryKind,
  useDashboards,
  useLibrary,
  useQuestions,
} from "./library";
import type { ItemReference } from "./moving";
import { groupByRecent, type Recent, recentKey } from "./recent";
import { matches } from "./search";
import { longest, useFound, useSettled } from "./useFound";

/*
 * What the lists show of a library that is too large to load all of it. The server then does what the browser does
 * with a small one: it searches, filters and sorts, and answers page by page.
 */

/** What a list has. What is left out narrows nothing. */
export interface ItemQuery extends Pick<Facets, "author" | "connection" | "type" | "folder" | "tags"> {
  kind?: ItemReference["kind"] | undefined;
  /** How a question was made. */
  question_kind?: QuestionSummary["kind"];
  /** Whether what is in the folders inside counts too. */
  inside?: boolean;
  own?: boolean;
  favourite?: boolean;
  search?: string;
  /** By "fit", the names that fit the search best come first. */
  order?: "name" | "folder" | "fit";
  /** Only these. */
  items?: readonly ItemReference[];
  /** How many a page has. */
  limit?: number;
}

interface Page {
  items: readonly LibraryItem[];
  next_after: string | null;
}

/** The first page of a list. */
export function addressOf({
  kind,
  items,
  tags = [],
  search = "",
  inside,
  own,
  favourite,
  limit,
  ...rest
}: ItemQuery): string {
  const query = new URLSearchParams();
  const given = { kind, ...rest, inside, own, favourite, limit, q: search.trim().slice(0, longest) };
  for (const [name, value] of Object.entries(given)) {
    if (value !== undefined && value !== "" && value !== false) {
      query.set(name, String(value));
    }
  }
  tags.forEach((tag) => {
    query.append("tag", tag);
  });
  items?.forEach((item) => {
    query.append("item", `${item.kind}/${item.id}`);
  });
  return `/api/library/items?${query.toString()}`;
}

/** So many lists are kept for going back to them. */
const mostKept = 20;

/** The pages that each person has seen, by their address. They are shown at once, and asked for again. */
const seen = new WeakMap<ApiClient, Map<string, readonly Page[]>>();

function keep(api: ApiClient, key: string, pages: readonly Page[]) {
  const known = seen.get(api) ?? new Map<string, readonly Page[]>();
  seen.set(api, known);
  known.delete(key);
  known.set(key, pages);
  for (const old of [...known.keys()].slice(0, -mostKept)) {
    known.delete(old);
  }
}

/** What each list has. */
interface Kinds {
  dashboards: DashboardSummary;
  questions: QuestionSummary;
}

export interface Pages<Item = LibraryItem> {
  /** undefined until the first page is there. While somebody types, those of the last search stay. */
  items: readonly Item[] | undefined;
  /** Loads the next page. Absent on the last one, and after what is there could not be loaded again: only all of it helps then. */
  onMore?: (() => void) | undefined;
  /** The same for when somebody comes close to the end. Absent after a failure too, or it would be tried again and again. */
  onEnd?: (() => void) | undefined;
  loading: boolean;
  error: ApiError | undefined;
  reload: () => void;
}

/** The pages of a list, one after the other. Without a query it waits. */
export function usePages(query: ItemQuery | undefined): Pages {
  const {
    api,
    renewals,
    user: { role },
  } = useSession();
  const library = useLibrary();
  // After a change, everything is asked for again: one that was made here, or that the first page tells of.
  const changes = library?.changes;
  const [dashboards, questions] = [library?.dashboards.data, library?.questions.data];
  const text = query?.search;
  const search = useSettled(text) ?? "";
  const address = query && addressOf({ ...query, search });
  // A lower role can see less, so it never gets what a higher one has seen.
  const key = `${role} ${address ?? ""}`;
  /** The same for each search in it. */
  const place = query && `${role} ${addressOf({ ...query, search: "" })}`;
  const [state, setState] = useState<{
    key: string;
    place: string | undefined;
    pages?: readonly Page[];
    error?: ApiError;
    isOld?: boolean;
  }>();
  const [reloads, setReloads] = useState(0);
  const [busy, setBusy] = useState(false);
  const loads = useLatest();

  useEffect(() => {
    if (address === undefined) {
      return;
    }
    const signal = loads.begin();
    const refresh = async () => {
      const known = seen.get(api)?.get(key) ?? [];
      const pages: Page[] = [];
      setBusy(true);
      try {
        let after: string | null = "";
        for (let index = 0; after !== null && index < Math.max(1, known.length); index++) {
          const page: Page = await api.request<Page>(
            after === "" ? address : `${address}&after=${encodeURIComponent(after)}`,
            { signal, known: known[index] },
          );
          pages.push(page);
          after = page.next_after;
        }
        if (!signal.aborted) {
          keep(api, key, pages);
          setState({ key, place, pages });
          setBusy(false);
        }
      } catch (error) {
        if (!isAborted(error, signal)) {
          const failure = toApiError(error);
          // What was taken away must not stay. Other failures say nothing about it.
          const stays = known.length > 0 && failure.status !== 403 && failure.status !== 404;
          if (!stays) {
            seen.get(api)?.delete(key);
          }
          setState({ key, place, error: failure, ...(stays && { pages: known, isOld: true }) });
          setBusy(false);
        }
      }
    };
    void refresh();
    return loads.stop;
  }, [api, loads, address, place, key, renewals, changes, dashboards, questions, reloads]);

  const current = state?.key === key ? state : undefined;
  const pages =
    current?.pages ??
    (current?.error !== undefined || address === undefined
      ? undefined
      : (seen.get(api)?.get(key) ?? (state?.place === place ? state?.pages : undefined)));
  const next = current?.pages?.at(-1)?.next_after ?? null;
  const onMore = useCallback(() => {
    if (busy || current?.pages === undefined || next === null || address === undefined) {
      return;
    }
    const before = current.pages;
    const signal = loads.begin();
    setBusy(true);
    api.request<Page>(`${address}&after=${encodeURIComponent(next)}`, { signal }).then(
      (page) => {
        if (!signal.aborted) {
          const all = [...before, page];
          keep(api, key, all);
          setState({ key, place, pages: all });
          setBusy(false);
        }
      },
      (error: unknown) => {
        if (!isAborted(error, signal)) {
          setState({ key, place, pages: before, error: toApiError(error) });
          setBusy(false);
        }
      },
    );
  }, [api, loads, busy, current, next, address, key, place]);

  /** Whether the pages answer what is asked now. Until then, only what fits it counts, or Enter would open something else. */
  const isAnswer = current?.pages !== undefined && search === (text ?? "");
  return {
    items: useMemo(() => {
      const items = pages?.flatMap((page) => page.items);
      const fitting = isAnswer
        ? items
        : items?.filter((item) =>
            matches(
              text ?? "",
              item.name,
              item.description,
              "connection" in item ? item.connection.name : "",
              ...item.tags,
            ),
          );
      return !isAnswer && fitting?.length === 0 ? undefined : fitting;
    }, [pages, isAnswer, text]),
    onMore: next === null || current?.isOld === true ? undefined : onMore,
    onEnd: next === null || current?.error !== undefined ? undefined : onMore,
    loading: address !== undefined && (busy || current === undefined || search !== (text ?? "")),
    error: current?.error,
    reload: useCallback(() => {
      setReloads((count) => count + 1);
    }, []),
  };
}

/** The item with a key of recent.ts. */
const referenceOf = (key: string): ItemReference => ({
  kind: key.startsWith("dashboards/") ? "dashboard" : "question",
  id: key.replace(/^\w+\//, ""),
});

/** The server refuses anything else, with all that is asked for beside it. An address can have it by mistake, and a draft has other names. */
const canExist = (key: string) => /^\w+\/[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}$/i.test(key);

export const referencesOf = (keys: readonly string[]) => keys.filter(canExist).map(referenceOf);

const keyOf = (item: LibraryItem) => recentKey(isQuestion(item) ? "questions" : "dashboards", item.id);

const kindOfList = { dashboards: "dashboard", questions: "question" } as const;

interface First<Item> {
  items: readonly Item[] | undefined;
  total: number;
  /** Whether these are all. */
  isComplete: boolean;
}

function firstOf<Item>(
  data: { total?: number; more?: boolean } | undefined,
  items: readonly Item[] | undefined,
): First<Item> {
  return { items, total: data?.total ?? items?.length ?? 0, isComplete: data !== undefined && data.more !== true };
}

/** The first items of one kind. */
export function useFirst<Kind extends LibraryKind>(
  kind: Kind,
): First<Kinds[Kind]> & { resource: Omit<Resource<unknown>, "replace"> } {
  const dashboards = useDashboards();
  const questions = useQuestions();
  const items = (kind === "dashboards" ? dashboards.data?.dashboards : questions.data?.questions) as
    | readonly Kinds[Kind][]
    | undefined;
  const resource = kind === "dashboards" ? dashboards : questions;
  return { ...firstOf(resource.data, items), resource };
}

/** What the shell has of both kinds, or nothing for a page that is shown without it. */
function useShelf() {
  const library = useLibrary();
  const [dashboards, questions] = [library?.dashboards.data, library?.questions.data];
  return {
    dashboards: firstOf(dashboards, dashboards?.dashboards),
    questions: firstOf(questions, questions?.questions),
    changes: library?.changes,
  };
}

/** By what a list can be narrowed: those of one kind, or both. undefined while it is loaded. */
export function useFacets(kind: LibraryKind | "library" | undefined): LibraryFacets | undefined {
  const { dashboards, questions, changes } = useShelf();
  const lists: First<LibraryItem>[] = [
    ...(kind === "questions" ? [] : [dashboards]),
    ...(kind === "dashboards" ? [] : [questions]),
  ];
  const isLoaded = kind !== undefined && lists.every(({ items }) => items !== undefined);
  const isComplete = lists.every((list) => list.isComplete);
  const { data, reload } = useResource<LibraryFacets>(
    !isLoaded || isComplete ? undefined : `/api/library/facets${kind === "library" ? "" : `?kind=${kindOfList[kind]}`}`,
  );
  // What was changed here, or by somebody else.
  const [first, second] = [
    kind === "questions" ? undefined : dashboards.items,
    kind === "dashboards" ? undefined : questions.items,
  ];
  const last = useRef({ first, second, changes });
  useEffect(() => {
    const before = last.current;
    last.current = { first, second, changes };
    if (before.first !== first || before.second !== second || before.changes !== changes) {
      reload();
    }
  }, [first, second, changes, reload]);
  const own = useMemo(
    () => (isLoaded && isComplete ? facetsOf([...(first ?? []), ...(second ?? [])]) : undefined),
    [isLoaded, isComplete, first, second],
  );
  return isComplete ? own : data;
}

/** The tags of what this person may see, for suggestions. */
export function useKnownTags(): readonly string[] {
  const facets = useFacets("library");
  return useMemo(() => (facets?.tags.map(({ name }) => name) ?? []).sort(), [facets]);
}

interface Filtered<Item> extends Pages<Item> {
  /** What was opened last, before the others. undefined if there is nothing to split. */
  groups: readonly { title: string; items: readonly Item[] }[] | undefined;
}

/** What the list of one kind shows for a search and filters, once its first items are there. */
export function useFiltered<Kind extends LibraryKind>(
  kind: Kind,
  facets: Facets,
  folders: readonly Folder[],
  search: string,
  recent: Recent,
): Filtered<Kinds[Kind]> {
  const {
    items,
    isComplete,
    resource: { reload },
  } = useFirst(kind);
  const byServer = useFound(isComplete ? search : "");
  const query: ItemQuery | undefined =
    isComplete || items === undefined
      ? undefined
      : { ...facets, kind: kindOfList[kind], inside: facets.folder !== undefined, search };
  const pages = usePages(query);
  const last = referencesOf(recent.filter((key) => key.startsWith(`${kind}/`)));
  const opened = usePages(query === undefined || last.length === 0 ? undefined : { ...query, items: last });
  if (!isComplete) {
    const listed = pages.items as readonly Kinds[Kind][] | undefined; // The query names the kind.
    return {
      ...pages,
      items: listed,
      groups: listed && groupByRecent(listed, kind, recent, (opened.items ?? []) as readonly Kinds[Kind][]),
    };
  }
  const found = items?.filter(
    (item) =>
      fits(item, facets, folders) &&
      (matches(search, item.name, item.description, ...item.tags, "connection" in item ? item.connection.name : "") ||
        byServer.has(item.id)),
  );
  return {
    items: found,
    loading: false,
    error: undefined,
    reload,
    groups: found && groupByRecent(found, kind, recent),
  };
}

/** Asks once for the questions as they are now, for a dialog in which somebody chooses from them. Another tab can have saved one. */
export function useFreshQuestions() {
  const { reload } = useQuestions();
  const ask = useEffectEvent(reload);
  useEffect(() => {
    ask();
  }, []);
}

/** What a search finds among those of one kind, for choosing from it. */
export function useSearched<Kind extends LibraryKind>(kind: Kind, search: string): Pages<Kinds[Kind]> {
  return useFiltered(kind, nothing, noFolders, search, noRecent);
}

const nothing: Facets = {};
const noFolders: readonly Folder[] = [];
const noRecent: Recent = [];

/**
 * Finds things by their identifiers, such as those that are open. `find` returns null for what does not exist or may not be seen,
 * and undefined for what is not known yet.
 */
export function useNamed(keys: readonly string[]): (key: string) => LibraryItem | null | undefined {
  const {
    api,
    user: { role },
  } = useSession();
  const { changes, ...lists } = useShelf();
  const [found, setFound] = useState<{ of: string; items: ReadonlyMap<string, LibraryItem | null> }>();
  const loads = useLatest();
  const first = useMemo(
    () =>
      new Map([...(lists.dashboards.items ?? []), ...(lists.questions.items ?? [])].map((item) => [keyOf(item), item])),
    [lists.dashboards.items, lists.questions.items],
  );
  const missing = keys.filter((key) => {
    const list = lists[key.startsWith("dashboards/") ? "dashboards" : "questions"];
    return list.items !== undefined && !list.isComplete && !first.has(key) && canExist(key);
  });
  const wanted = missing.join(" ");
  // After a change, also what is known can be another one. What a higher role saw does not count.
  const of = `${role} ${String(changes)}`;
  useEffect(() => {
    if (wanted === "") {
      return;
    }
    const signal = loads.begin();
    const asked = wanted.split(" ");
    api.request<Page>(addressOf({ items: referencesOf(asked), limit: 200 }), { signal }).then(
      (page) => {
        if (!signal.aborted) {
          const answers = new Map(page.items.map((item) => [keyOf(item), item]));
          setFound({ of, items: new Map(asked.map((key) => [key, answers.get(key) ?? null])) });
        }
      },
      () => undefined,
    ); // They stay without a name, and the next change asks again.
    return loads.stop;
  }, [api, loads, wanted, of, first]);
  return (key) => {
    const list = lists[key.startsWith("dashboards/") ? "dashboards" : "questions"];
    const known = first.get(key);
    if (known !== undefined || list.isComplete || (list.items !== undefined && !canExist(key))) {
      return known ?? null;
    }
    // While they are asked for again, the last names stay.
    return found?.of.split(" ")[0] === role ? found.items.get(key) : undefined;
  };
}
