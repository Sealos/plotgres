import { useCallback, useEffect, useState } from "react";

import { useSession } from "../session/session";
import { isAborted, type ApiError } from "./errors";
import { toApiError } from "./failures";

export interface Resource<T> {
  /** Stays while it is loaded again, and if that fails. */
  data: T | undefined;
  /** Why the last attempt failed. */
  error: ApiError | undefined;
  loading: boolean;
  reload: () => void;
  /** Shows what the server answered to a change, without asking again. */
  replace: (data: T) => void;
}

interface Answer<T> {
  path: string;
  attempt: string;
  data?: T | undefined;
  error?: ApiError;
}

/** Loads what is at an address of the API. Without an address it waits. */
export function useResource<T>(path: string | undefined): Resource<T> {
  const { api, renewals } = useSession();
  const [reloads, setReloads] = useState(0);
  const [answer, setAnswer] = useState<Answer<T>>();
  const attempt = `${String(renewals)} ${String(reloads)}`;

  useEffect(() => {
    if (path === undefined) {
      return;
    }
    const controller = new AbortController();
    api.request<T>(path, { signal: controller.signal }).then(
      (data) => { setAnswer({ path, attempt, data }); },
      (error: unknown) => {
        if (!isAborted(error, controller.signal)) {
          setAnswer((before) => ({
            path,
            attempt,
            error: toApiError(error),
            data: before?.path === path ? before.data : undefined,
          }));
        }
      },
    );
    return () => { controller.abort(); };
  }, [api, path, attempt]);

  // An answer about another address is not shown while this one loads.
  const current = answer !== undefined && answer.path === path ? answer : undefined;
  return {
    data: current?.data,
    error: current?.attempt === attempt ? current.error : undefined,
    loading: path !== undefined && current?.attempt !== attempt,
    reload: useCallback(() => { setReloads((count) => count + 1); }, []),
    replace: useCallback((data: T) => {
      if (path !== undefined) {
        setAnswer({ path, attempt, data });
      }
    }, [path, attempt]),
  };
}
