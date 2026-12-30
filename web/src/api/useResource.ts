import { useCallback, useEffect, useRef, useState } from "react";

import { useLatest } from "../app/late";
import { useSession } from "../session/session";
import { isLowerRole, type Role } from "../shell/navigation";
import { isAborted, type ApiError } from "./errors";
import { toApiError } from "./failures";

export interface Resource<T> {
  /** Stays while it is loaded again, and if that fails, unless it is gone or not allowed any more. */
  data: T | undefined;
  /** Why the last attempt failed. */
  error: ApiError | undefined;
  loading: boolean;
  reload: () => void;
  /** Shows what the server answered to a change, without asking again. */
  replace: (data: T) => void;
  /** Shows that something else about it failed, such as reading it anew. */
  fail: (error: ApiError) => void;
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

/** What was deleted or taken away must not stay on the screen. Other failures say nothing about it. */
const isTakenAway = ({ status }: ApiError) => status === 403 || status === 404;

/**
 * Loads what is at an address of the API. Without an address it waits. It loads again when
 * the role of the user changes. After a change to a lower one, it forgets what it had. With POST, looking
 * is also remembered by the server.
 */
export function useResource<T>(path: string | undefined, method: "GET" | "POST" = "GET"): Resource<T> {
  const {
    api,
    renewals,
    user: { role },
  } = useSession();
  const [reloads, setReloads] = useState(0);
  const [answer, setAnswer] = useState<Answer<T>>();
  const attempt = `${role} ${String(renewals)} ${String(reloads)}`;
  const loads = useLatest();
  /** What the screen waits for now. An answer to a change can be older. */
  const wanted = useRef({ path, attempt, role });
  useEffect(() => {
    wanted.current = { path, attempt, role };
  }, [path, attempt, role]);
  /** Whether nobody else has to ask now: the address and the role are still the same. */
  const isWanted = useCallback(() => wanted.current.path === path && wanted.current.role === role, [path, role]);

  const fail = useCallback(
    (error: ApiError) => {
      if (path === undefined || !isWanted()) {
        return;
      }
      if (wanted.current.attempt === attempt) {
        if (isTakenAway(error)) {
          // A request that still runs was allowed before, and would bring it back.
          loads.stop();
        }
        setAnswer((before) => ({
          path,
          attempt,
          role,
          error,
          data: isShown(before, path, role) && !isTakenAway(error) ? before.data : undefined,
        }));
      } else if (isTakenAway(error)) {
        // Another attempt began since, and can have been allowed before. Only a new one tells how it is.
        setAnswer(undefined);
        setReloads((count) => count + 1);
      }
    },
    [loads, path, attempt, role, isWanted],
  );

  /** The last answer, so that the server need not send it again. */
  const last = useRef(answer);
  useEffect(() => {
    last.current = answer;
  }, [answer]);

  useEffect(() => {
    if (path === undefined) {
      return;
    }
    const signal = loads.begin();
    api
      .request<T>(path, { method, signal, known: isShown(last.current, path, role) ? last.current.data : undefined })
      .then(
        (data) => {
          if (!signal.aborted) {
            setAnswer({ path, attempt, role, data });
          }
        },
        (error: unknown) => {
          if (!isAborted(error, signal)) {
            fail(toApiError(error));
          }
        },
      );
    return loads.stop;
  }, [api, loads, path, method, attempt, role, fail]);

  const current = isShown(answer, path, role) ? answer : undefined;
  return {
    data: current?.data,
    error: current?.attempt === attempt ? current.error : undefined,
    loading: path !== undefined && current?.attempt !== attempt,
    reload: useCallback(() => {
      setReloads((count) => count + 1);
    }, []),
    replace: useCallback(
      (data: T) => {
        if (path !== undefined && !isWanted()) {
          // Another role may see less of it, so it has to ask for itself.
          setReloads((count) => count + 1);
        } else if (path !== undefined) {
          // A request that still runs was sent before the change, and can have the old state.
          loads.stop();
          setAnswer({ path, attempt: wanted.current.attempt, role, data });
        }
      },
      [loads, path, role, isWanted],
    ),
    fail,
  };
}
