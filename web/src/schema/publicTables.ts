import { useEffect, useMemo, useRef } from "react";

import { describeError } from "../api/failures";
import type { Named } from "../api/types";
import { useResource } from "../api/useResource";

/** Why Plotgres cannot tell all tables that a question reads. Empty if it can. */
export type Doubt = "" | "function" | "statistics" | "failed" | "unavailable" | "too_many";

/** A question on a dashboard with public links. The names are null for someone who may not see them. */
export interface PublicPlace {
  dashboard: Named | null;
  question: Named | null;
  links: number;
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

/** What is known about one table. "maybe" means that some question can read it without a trace. */
export type PublicStatus = "yes" | "maybe" | "no";

/** Which tables of a connection public links read. */
export interface PublicTables {
  /** While it is not "known", no table may look as if it were private. */
  state: "loading" | "failed" | "known";
  /** Why it failed. */
  error?: string | undefined;
  retry: () => void;
  statusOf: (schema: string, name: string) => PublicStatus;
  /** The places that are known to read a table, also those that are paused. */
  placesOf: (schema: string, name: string) => readonly PublicPlace[];
  /** Those that work now and can read more than what is known. */
  doubtful: readonly PublicPlace[];
}

const keyOf = (schema: string, name: string) => `${schema}\0${name}`;

export function toPublicTables(answer: PublicTablesAnswer | undefined, error: string | undefined, retry: () => void): PublicTables {
  const known = new Map((answer?.tables ?? []).map(({ schema, name, places }) => [
    keyOf(schema, name), places.flatMap((index) => answer?.places[index] ?? []),
  ]));
  const doubtful = (answer?.places ?? []).filter(({ doubt, paused }) => doubt !== "" && !paused);
  const placesOf = (schema: string, name: string) => known.get(keyOf(schema, name)) ?? [];
  // An answer from before does not say how it is now.
  const state = error !== undefined ? "failed" : answer === undefined ? "loading" : "known";
  return {
    state,
    error,
    retry,
    statusOf: (schema, name) => (placesOf(schema, name).some(({ paused }) => !paused) ? "yes" : state !== "known" || doubtful.length > 0 ? "maybe" : "no"),
    placesOf,
    doubtful,
  };
}

/** After this time, a page that comes back to the front asks again. */
const outdatedAfter = 30_000;

/** Asks which tables are public, and again when the schema was read anew or somebody comes back to the page. */
export function usePublicTables(connectionId: string | undefined, loadedAt: string | undefined): PublicTables {
  const isReady = connectionId !== undefined && loadedAt !== undefined;
  const { data, error, loading, reload } = useResource<PublicTablesAnswer>(isReady ? `/api/connections/${connectionId}/public-tables` : undefined);
  const asked = useRef({ connectionId, loadedAt, at: 0 });
  useEffect(() => {
    if (loadedAt === undefined) {
      return;
    }
    const before = asked.current;
    asked.current = { connectionId, loadedAt, at: Date.now() };
    if (before.connectionId === connectionId && before.loadedAt !== undefined && before.loadedAt !== loadedAt) {
      reload();
    }
  }, [connectionId, loadedAt, reload]);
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
  return useMemo(() => toPublicTables(data, failure, reload), [data, failure, reload]);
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
  }
}

export const statusWords: Record<Exclude<PublicStatus, "no">, string> = {
  yes: "used by a public link",
  maybe: "may be used by a public link",
};
