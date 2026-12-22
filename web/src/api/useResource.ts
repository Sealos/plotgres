import { useCallback, useEffect, useState } from "react";

import { useSession } from "../session/session";
import { isLowerRole, type Role } from "../shell/navigation";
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
  /** Of the user when it was asked for. */
  role: Role;
  data?: T | undefined;
  error?: ApiError;
}

/** While something loads, an earlier answer about it stays, but not one that a higher role got. */
const isShown = <T>(answer: Answer<T> | undefined, path: string | undefined, role: Role): answer is Answer<T> =>
  answer !== undefined && answer.path === path && !isLowerRole(role, answer.role);

/**
 * Loads what is at an address of the API. Without an address it waits. It loads again when
 * the role of the user changes. After a change to a lower one, it forgets what it had.
 */
export function useResource<T>(path: string | undefined): Resource<T> {
  const { api, renewals, user: { role } } = useSession();
  const [reloads, setReloads] = useState(0);
  const [answer, setAnswer] = useState<Answer<T>>();
  const attempt = `${role} ${String(renewals)} ${String(reloads)}`;

  useEffect(() => {
    if (path === undefined) {
      return;
    }
    const controller = new AbortController();
    api.request<T>(path, { signal: controller.signal }).then(
      (data) => { setAnswer({ path, attempt, role, data }); },
      (error: unknown) => {
        if (!isAborted(error, controller.signal)) {
          setAnswer((before) => ({
            path,
            attempt,
            role,
            error: toApiError(error),
            data: isShown(before, path, role) ? before.data : undefined,
          }));
        }
      },
    );
    return () => { controller.abort(); };
  }, [api, path, attempt, role]);

  const current = isShown(answer, path, role) ? answer : undefined;
  return {
    data: current?.data,
    error: current?.attempt === attempt ? current.error : undefined,
    loading: path !== undefined && current?.attempt !== attempt,
    reload: useCallback(() => { setReloads((count) => count + 1); }, []),
    replace: useCallback((data: T) => {
      if (path !== undefined) {
        setAnswer({ path, attempt, role, data });
      }
    }, [path, attempt, role]),
  };
}
