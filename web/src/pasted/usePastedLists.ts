import { useMemo } from "react";

import { useResource } from "../api/useResource";
import type { Catalog } from "../sql/catalog";
import { type PastedList, typeNames } from "./types";

/** The lists that this person may use. */
export const usePastedLists = (wanted = true) =>
  useResource<{ lists: readonly PastedList[] }>(wanted ? "/api/lists" : undefined);

/** The schema of a connection for the editor, with the lists there. Without them it works too, so an error is not shown. */
export function useCatalogWithLists(
  catalog: Catalog | undefined,
  connectionId: string | undefined,
): Catalog | undefined {
  const { data } = usePastedLists(connectionId !== undefined);
  return useMemo(() => {
    const lists = data?.lists.filter(({ connection }) => connection.id === connectionId) ?? [];
    return catalog === undefined || lists.length === 0
      ? catalog
      : {
          ...catalog,
          lists: lists.map(({ name, columns }) => ({
            name,
            columns: columns.map((column) => ({ name: column.name, type: typeNames[column.type].toLowerCase() })),
          })),
        };
  }, [catalog, data, connectionId]);
}
