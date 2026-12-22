import { useEffect, useRef, useState } from "react";

import { isAborted } from "../api/errors";
import { describeError } from "../api/failures";
import { useResource } from "../api/useResource";
import { useSession } from "../session/session";
import type { Catalog } from "../sql/catalog";

/** The schema of a connection, in the shape that the schema browser takes. */
export function useSchema(connectionId: string | undefined) {
  const { api } = useSession();
  const path = connectionId === undefined ? undefined : `/api/connections/${connectionId}/schema`;
  const { data, error, loading, reload, replace } = useResource<Catalog>(path);
  const [refresh, setRefresh] = useState<{ path: string | undefined; pending: boolean; error?: string }>();
  const running = useRef<AbortController>(undefined);
  useEffect(() => () => { running.current?.abort(); }, [path]);

  async function readAgain() {
    if (data === undefined || path === undefined) {
      reload(); // There is nothing yet, so the server reads it anyway.
      return;
    }
    running.current?.abort();
    const controller = new AbortController();
    running.current = controller;
    setRefresh({ path, pending: true });
    try {
      replace(await api.request<Catalog>(`${path}/refresh`, { method: "POST", signal: controller.signal }));
      setRefresh(undefined);
    } catch (failure) {
      if (!isAborted(failure, controller.signal)) {
        setRefresh({ path, pending: false, error: describeError(failure) });
      } else if (running.current === controller) {
        setRefresh(undefined); // Another connection was chosen, and nothing replaced this.
      }
    }
  }

  const current = refresh?.path === path ? refresh : undefined;
  return {
    catalog: data,
    loading: loading || current?.pending === true,
    error: current?.error ?? (error && describeError(error)),
    onRefresh: () => { void readAgain(); },
  };
}
