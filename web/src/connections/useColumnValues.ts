import { useMemo } from "react";

import type { LoadValues } from "../editor/SqlEditor";
import { useSession } from "../session/session";
import type { Catalog } from "../sql/catalog";

/**
 * Asks the server for the values of columns, for suggestions. Each column once, until the schema is
 * read again. If that fails there are no suggestions: nobody asked for them.
 */
export function useColumnValues(connectionId: string | undefined, catalog: Catalog | undefined): LoadValues | undefined {
  const { api } = useSession();
  return useMemo(() => {
    if (connectionId === undefined || catalog === undefined) {
      return undefined;
    }
    const known = new Map<string, Promise<readonly string[]>>();
    return (column) => {
      const key = JSON.stringify([column.schema, column.table, column.column]);
      const values = known.get(key) ?? api
        .request<{ values: readonly string[] }>(`/api/connections/${connectionId}/column-values`, { method: "POST", body: column })
        .then((answer) => answer.values, () => []);
      known.set(key, values);
      return values;
    };
  }, [api, connectionId, catalog]);
}
