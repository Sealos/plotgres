import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { onChange } from "../api/changes";
import { describeError } from "../api/failures";
import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import { useRepeat } from "../dashboards/useRepeat";

/** Why Plotgres cannot tell all tables that a question reads. Empty if it can. */
export type Doubt = "" | "function" | "statistics" | "failed" | "unavailable" | "too_many" | "parts" | "stored";

/** A question on a dashboard with public links, or the list of one of its filters. The names are null for someone who may not see them. */
export interface PublicPlace {
  dashboard: Named | null;
  /** Of a list, the question that gives it. */
  question: Named | null;
  list?: { filter: string | null; from: "column" | "question" };
  links: number;
  /** It is no public link: another site shows the dashboard, and signs whose rows each visitor sees. */
  embedded?: boolean;
  /** Nobody can open these links now, and that can change without a new one. */
  paused: boolean;
  doubt: Doubt;
  /** Behind the doubt "function", for people who may write SQL. */
  functions?: readonly string[];
}

export interface PublicTablesAnswer {
  tables: readonly { schema: string; name: string; places: readonly number[] }[];
  places: readonly PublicPlace[];
}

/** What is known about one table. "embedded" means that no public link reads it, but another site shows some of it. "maybe" means that some question can read it without a trace, and "unknown" that the answer is on its way. */
export type PublicStatus = "yes" | "embedded" | "maybe" | "unknown" | "no";

/** Which tables of a connection public links read. */
export interface PublicTables {
  /** While it is not "known", nothing says that a table is private. */
  state: "loading" | "failed" | "known";
  /** Why it failed. */
  error?: string | undefined;
  retry: () => void;
  statusOf: (schema: string, name: string) => PublicStatus;
  /** The places that are known to read a table, also those that are paused. */
  placesOf: (schema: string, name: string) => readonly PublicPlace[];
  /** Those that work now and can read more than what is known. */
  doubtful: readonly PublicPlace[];
  /** Whether other sites show something of the connection. */
  isEmbedded: boolean;
}

const keyOf = (schema: string, name: string) => `${schema}\0${name}`;

/** With `isOld`, the answer is from before something that can have changed it, and the new one is on its way. */
export function toPublicTables(answer: PublicTablesAnswer | undefined, error: string | undefined, retry: () => void, isOld = false): PublicTables {
  const known = new Map((answer?.tables ?? []).map(({ schema, name, places }) => [
    keyOf(schema, name), places.flatMap((index) => answer?.places[index] ?? []),
  ]));
  const doubtful = (answer?.places ?? []).filter(({ doubt, paused }) => doubt !== "" && !paused);
  const placesOf = (schema: string, name: string) => known.get(keyOf(schema, name)) ?? [];
  // An answer from before does not say how it is now.
  const state = error !== undefined ? "failed" : answer === undefined || isOld ? "loading" : "known";
  return {
    state,
    error,
    retry,
    statusOf: (schema, name) => {
      const working = placesOf(schema, name).filter(({ paused }) => !paused);
      if (working.length > 0) {
        return working.every(({ embedded }) => embedded === true) ? "embedded" : "yes";
      }
      return state === "failed" || doubtful.length > 0 ? "maybe" : state === "loading" ? "unknown" : "no";
    },
    placesOf,
    doubtful,
    isEmbedded: (answer?.places ?? []).some(({ embedded, paused }) => embedded === true && !paused),
  };
}

/** After this time, a page that comes back to the front asks again. */
const outdatedAfter = 10_000;
/** A page that stays in front asks this often, as the server asks the database. */
const repeatedAfter = 300;

/** What can make a table public, or end that. */
const changing = /^\/api\/(?:questions|dashboards|library|share-links|sharing|embedding|connections|schedules|users|groups|group-settings)(?:\/|$)/;
/** What only reads, although it is no GET. */
const reading = /\/(?:run|export|choices|preview|json-keys|refresh|test|check|sql|cancel)$/;

/** Asks which tables are public, and again when something was saved here, when the schema was read anew, when somebody comes back to the page, and every few minutes. */
export function usePublicTables(connectionId: string | undefined, loadedAt: string | undefined): PublicTables {
  const isReady = connectionId !== undefined && loadedAt !== undefined;
  const { data, error, loading, reload } = useResource<PublicTablesAnswer>(isReady ? `/api/connections/${connectionId}/public-tables` : undefined);
  /** The answer that does not count any more, so that no table looks private because of it. */
  const [outdated, setOutdated] = useState<PublicTablesAnswer>();
  const askAnew = useCallback(() => {
    setOutdated(data);
    reload();
  }, [data, reload]);
  if (error !== undefined && outdated !== data) {
    setOutdated(data); // Until another attempt succeeds, also while that runs.
  }
  const latest = useRef(askAnew);
  useEffect(() => { latest.current = askAnew; }, [askAnew]);
  useEffect(() => (isReady ? onChange((path) => {
    if (changing.test(path) && !reading.test(path)) {
      latest.current();
    }
  }) : undefined), [isReady]);
  useRepeat({ seconds: isReady ? repeatedAfter : null, busy: loading, refresh: reload });
  const asked = useRef({ connectionId, loadedAt, at: 0 });
  useEffect(() => {
    if (loadedAt === undefined) {
      return;
    }
    const before = asked.current;
    asked.current = { connectionId, loadedAt, at: Date.now() };
    if (before.connectionId === connectionId && before.loadedAt !== undefined && before.loadedAt !== loadedAt) {
      latest.current();
    }
  }, [connectionId, loadedAt]);
  useEffect(() => {
    const onReturn = () => {
      if (document.visibilityState === "visible" && Date.now() - asked.current.at > outdatedAfter) {
        asked.current.at = Date.now();
        reload();
      }
    };
    document.addEventListener("visibilitychange", onReturn);
    window.addEventListener("focus", onReturn);
    return () => {
      document.removeEventListener("visibilitychange", onReturn);
      window.removeEventListener("focus", onReturn);
    };
  }, [reload]);
  const failure = error === undefined || loading ? undefined : describeError(error);
  const isOld = data !== undefined && data === outdated;
  return useMemo(() => toPublicTables(data, failure, askAnew, isOld), [data, failure, askAnew, isOld]);
}

const list = new Intl.ListFormat("en", { type: "conjunction" });

/** Why nobody can say what a question reads, as the end of a sentence that begins with its name. */
export function explainDoubt(doubt: Doubt, functions: readonly string[] = []): string {
  switch (doubt) {
    case "":
      return "";
    case "function":
      return functions.length === 0
        ? "calls a function of the database, which can read any table"
        : `calls ${list.format(functions)}, and a function of the database can read any table`;
    case "statistics":
      return "reads the statistics of PostgreSQL, which have values of all tables";
    case "failed":
      return "does not work now, so PostgreSQL does not say what it reads";
    case "unavailable":
      return "could not be looked at, because the database did not answer";
    case "too_many":
      return "reads more tables than can be listed";
    case "parts":
      return "has optional parts in its SQL that Plotgres could not look at";
    case "stored":
      return "shows a stored result, and Plotgres does not know all tables of that until the next run";
  }
}

/** Whether people without an account are known to see something of a table. */
export const isShown = (status: PublicStatus | undefined) => status === "yes" || status === "embedded";

export const statusWords: Record<"yes" | "embedded" | "maybe", string> = {
  yes: "used by a public link",
  embedded: "used in a dashboard of another site",
  maybe: "may be used by a public link",
};
