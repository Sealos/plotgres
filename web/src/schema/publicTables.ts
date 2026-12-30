import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { onChange } from "../api/changes";
import { describeError } from "../api/failures";
import type { Named } from "../api/types";
import { useResource } from "../api/useResource";
import { useRepeat } from "../app/useRepeat";

/** Why Plotgres cannot tell all tables that a question reads. Empty if it can. */
export type Doubt =
  | ""
  | "function"
  | "statistics"
  | "failed"
  | "unavailable"
  | "too_many"
  | "parts"
  | "connection"
  | "stored";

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

/**
 * What is known about one table. "embedded" means that no public link reads it, but another site shows some of it, and
 * "embedded-maybe" that a public link can read it besides, without a trace. "maybe" means only that, "maybe-embedded" the same of
 * another site, and "unknown" that the answer is on its way.
 */
export type PublicStatus = "yes" | "embedded-maybe" | "embedded" | "maybe" | "maybe-embedded" | "unknown" | "no";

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
  /** Those with public links that work now, and can read more than what is known. */
  doubtful: readonly PublicPlace[];
  /** The same for other sites. */
  doubtfulEmbeds: readonly PublicPlace[];
  /** Whether other sites show something of the connection. */
  isEmbedded: boolean;
}

const keyOf = (schema: string, name: string) => `${schema}\0${name}`;

/** With `isOld`, the answer is from before something that can have changed it, and the new one is on its way. */
export function toPublicTables(
  answer: PublicTablesAnswer | undefined,
  error: string | undefined,
  retry: () => void,
  isOld = false,
): PublicTables {
  const known = new Map(
    (answer?.tables ?? []).map(({ schema, name, places }) => [
      keyOf(schema, name),
      places.flatMap((index) => answer?.places[index] ?? []),
    ]),
  );
  const inDoubt = (answer?.places ?? []).filter(({ doubt, paused }) => doubt !== "" && !paused);
  const doubtful = inDoubt.filter(({ embedded }) => embedded !== true);
  const doubtfulEmbeds = inDoubt.filter(({ embedded }) => embedded === true);
  const placesOf = (schema: string, name: string) => known.get(keyOf(schema, name)) ?? [];
  // An answer from before does not say how it is now.
  const state = error !== undefined ? "failed" : answer === undefined || isOld ? "loading" : "known";
  return {
    state,
    error,
    retry,
    statusOf: (schema, name) => {
      const working = placesOf(schema, name).filter(({ paused }) => !paused);
      const maybe = state === "failed" || doubtful.length > 0;
      if (working.length > 0) {
        // That another site shows it says nothing about public links.
        return working.some(({ embedded }) => embedded !== true) ? "yes" : maybe ? "embedded-maybe" : "embedded";
      }
      return maybe ? "maybe" : doubtfulEmbeds.length > 0 ? "maybe-embedded" : state === "loading" ? "unknown" : "no";
    },
    placesOf,
    doubtful,
    doubtfulEmbeds,
    isEmbedded: (answer?.places ?? []).some(({ embedded, paused }) => embedded === true && !paused),
  };
}

/** After this time, a page that comes back to the front asks again. */
const outdatedAfter = 10_000;
/** A page that stays in front asks this often, as the server asks the database. */
const repeatedAfter = 300;

/** What can make a table public, or end that. */
const changing =
  /^\/api\/(?:questions|dashboards|library|share-links|sharing|embedding|connections|schedules|users|groups|people-groups|group-settings)(?:\/|$)/;
/** What only reads, although it is no GET. */
const reading = /\/(?:run|export|choices|preview|json-keys|refresh|test|check|sql|cancel)$/;

/** Asks which tables are public, and again when something was saved here, when the schema was read anew, when somebody comes back to the page, and every few minutes. */
export function usePublicTables(connectionId: string | undefined, loadedAt: string | undefined): PublicTables {
  const isReady = connectionId !== undefined && loadedAt !== undefined;
  const { data, error, loading, reload } = useResource<PublicTablesAnswer>(
    isReady ? `/api/connections/${connectionId}/public-tables` : undefined,
  );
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
  useEffect(() => {
    latest.current = askAnew;
  }, [askAnew]);
  useEffect(
    () =>
      isReady
        ? onChange((path) => {
            if (changing.test(path) && !reading.test(path)) {
              latest.current();
            }
          })
        : undefined,
    [isReady],
  );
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
    case "connection":
      return "runs on another connection. An SSH tunnel leads to one of the two, so Plotgres cannot tell whether both are the same database";
    case "stored":
      return "shows a stored result, and Plotgres does not know all tables of that until the next run";
  }
}

/** Whether people without an account are known to see something of a table. */
export const isShown = (status: PublicStatus | undefined) =>
  status === "yes" || status === "embedded" || status === "embedded-maybe";

/** What a schema that is closed says for its tables. The doubt of one stays beside what is known of another one. */
export function statusOfAll(all: readonly PublicStatus[]): PublicStatus {
  if (all.includes("yes")) {
    return "yes";
  }
  const maybe = all.includes("maybe") || all.includes("embedded-maybe");
  if (all.some(isShown)) {
    return maybe ? "embedded-maybe" : "embedded";
  }
  return maybe ? "maybe" : all.includes("maybe-embedded") ? "maybe-embedded" : "no";
}

type Marked = Exclude<PublicStatus, "unknown" | "no">;

export const statusWords: Record<Marked, string> = {
  yes: "used by a public link",
  "embedded-maybe": "used in a dashboard of another site, and may be used by a public link",
  embedded: "used in a dashboard of another site",
  maybe: "may be used by a public link",
  "maybe-embedded": "may be used in a dashboard of another site",
};

export const schemaWords: Record<Marked, string> = {
  yes: "has tables used by public links",
  "embedded-maybe": "has tables used in dashboards of another site, and tables that may be used by public links",
  embedded: "has tables used in dashboards of another site",
  maybe: "has tables that may be used by public links",
  "maybe-embedded": "has tables that may be used in dashboards of another site",
};
