import { useMemo } from "react";

import type { LoadValues } from "../editor/SqlEditor";
import { useSession } from "../session/session";
import type { Catalog } from "../sql/catalog";

/** As long as the server keeps them. */
const lasts = 5 * 60_000;
/** Nothing can also mean that it did not work just now. */
const nothingLasts = 30_000;

/**
 * Asks the server for the values of columns, for suggestions. The answers last for a while, or until the
 * schema is read again. If a request fails there are no suggestions: nobody asked for them.
 */
export function useColumnValues(connectionId: string | undefined, catalog: Catalog | undefined): LoadValues | undefined {
  const { api } = useSession();
  return useMemo(() => {
    if (connectionId === undefined || catalog === undefined) {
      return undefined;
    }
    const known = new Map<string, { values: Promise<readonly string[]>; until: number }>();
    return (column) => {
      const key = JSON.stringify([column.schema, column.table, column.column]);
      const last = known.get(key);
      if (last !== undefined && Date.now() < last.until) {
        return last.values;
      }
      const values = api
        .request<{ values: readonly string[] }>(`/api/connections/${connectionId}/column-values`, { method: "POST", body: column })
        .then((answer) => answer.values, () => []);
      const asked = { values, until: Date.now() + lasts };
      known.set(key, asked);
      void values.then(({ length }) => {
        if (length === 0) {
          asked.until = Date.now() + nothingLasts;
        }
      });
      return values;
    };
  }, [api, connectionId, catalog]);
}
