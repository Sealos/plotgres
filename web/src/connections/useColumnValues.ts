import { useMemo } from "react";

import type { LoadValues } from "../editor/SqlEditor";
import { useSession } from "../session/session";
import type { Catalog } from "../sql/catalog";

/** How long a column without values is not asked for again, also while its value is typed. */
const nothingLasts = 30_000;

/**
 * Asks the server for the values of columns, for suggestions. It keeps none: the server has them in memory,
 * and knows whether they may still be shown. If a request fails there are no suggestions: nobody asked for them.
 */
export function useColumnValues(
  connectionId: string | undefined,
  catalog: Catalog | undefined,
): LoadValues | undefined {
  const { api } = useSession();
  return useMemo(() => {
    if (connectionId === undefined || catalog === undefined) {
      return undefined;
    }
    /** What is being asked now, and columns that had no values. */
    const known = new Map<string, { values: Promise<readonly string[]>; until: number }>();
    return (column) => {
      const key = JSON.stringify([column.schema, column.table, column.column]);
      const last = known.get(key);
      if (last !== undefined && Date.now() < last.until) {
        return last.values;
      }
      const values = api
        .request<{ values: readonly string[] }>(`/api/connections/${connectionId}/column-values`, {
          method: "POST",
          body: column,
        })
        .then(
          (answer) => answer.values,
          () => [],
        );
      const asked = { values, until: Infinity };
      known.set(key, asked);
      void values.then(({ length }) => {
        asked.until = length === 0 ? Date.now() + nothingLasts : 0;
      });
      return values;
    };
  }, [api, connectionId, catalog]);
}
