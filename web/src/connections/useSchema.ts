import { useEffect, useState } from "react";

import { isAborted } from "../api/errors";
import { describeError, toApiError } from "../api/failures";
import { useResource } from "../api/useResource";
import { useLatest } from "../app/late";
import { usePublicTables } from "../schema/publicTables";
import { useSession } from "../session/session";
import type { Catalog } from "../sql/catalog";

/** The schema of a connection, in the shape that the schema browser takes. */
export function useSchema(connectionId: string | undefined) {
  const { api } = useSession();
  const path = connectionId === undefined ? undefined : `/api/connections/${connectionId}/schema`;
  const { data, error, loading, reload, replace, fail } = useResource<Catalog>(path);
  const [refresh, setRefresh] = useState<{ path: string | undefined }>();
  const publicTables = usePublicTables(connectionId, data?.loaded_at);
  const latest = useLatest();
  useEffect(() => latest.stop, [latest, path]);

  async function readAgain() {
    if (data === undefined || path === undefined) {
      reload(); // There is nothing yet, so the server reads it anyway.
      return;
    }
    const signal = latest.begin();
    const mine = { path };
    setRefresh(mine);
    try {
      const catalog = await api.request<Catalog>(`${path}/refresh`, { method: "POST", signal });
      if (!signal.aborted) {
        replace(catalog);
      }
    } catch (failure) {
      if (!isAborted(failure, signal)) {
        fail(toApiError(failure));
      }
    }
    setRefresh((current) => (current === mine ? undefined : current));
  }

  const refreshing = refresh !== undefined && refresh.path === path;
  return {
    connectionId,
    catalog: data,
    publicTables,
    loading: loading || refreshing,
    error: refreshing || error === undefined ? undefined : describeError(error),
    onRefresh: () => {
      void readAgain();
    },
  };
}
