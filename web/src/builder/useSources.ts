import { useMemo, useState } from "react";

import { useFirst, useNamed, useSearched } from "../app/pages";
import { recentKey } from "../app/recent";
import { matches } from "../app/search";
import type { PublicTables } from "../schema/publicTables";
import type { Catalog } from "../sql/catalog";
import { questionGroups, tableGroups } from "./fields";
import type { PickerGroup } from "./Picker";

/** What a list of them needs, see OptionList. */
export interface Sources {
  groups: readonly PickerGroup[];
  empty: string;
  onSearch?: (text: string) => void;
  hasMore?: boolean;
}

/** The tables and the questions that a question can read. In a large library, the server searches the questions. */
export function useSources(catalog: Catalog | undefined, publicTables: PublicTables | undefined, connectionId: string, questionId: string | undefined): Sources {
  const [text, setText] = useState("");
  const { items, isComplete } = useFirst("questions");
  const isLarge = items !== undefined && !isComplete;
  const search = isLarge ? text : "";
  const facets = useMemo(() => ({ connection: connectionId }), [connectionId]);
  const { items: found, onMore } = useSearched("questions", search, facets);
  const tables = useMemo(() => tableGroups(catalog, publicTables), [catalog, publicTables]);
  const groups = useMemo(() => [
    ...(search.trim() === "" ? tables : tables.map((group) => ({
      ...group,
      options: group.options.filter(({ label, detail = "", description = "" }) => matches(search, label, detail, description, group.label)),
    }))),
    ...questionGroups(found ?? [], connectionId, questionId),
  ], [tables, found, search, connectionId, questionId]);
  return {
    groups,
    empty: search.trim() === "" ? "The connection cannot read any table." : "No table and no question has these words.",
    ...(isLarge && { onSearch: setText, hasMore: onMore !== undefined }),
  };
}

/** The name of a question that is read, also if the first page of a large library does not have it. */
export function useNameOf(questionId: string | undefined): string | undefined {
  const key = recentKey("questions", questionId ?? "");
  return useNamed(questionId === undefined || questionId === "" ? [] : [key])(key)?.name;
}
