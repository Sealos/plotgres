import { areSent, type ParameterDeclaration, type ParameterInput } from "../sql/parameters";
import type { Execution } from "../workspace/execution";

/** What was asked. Every answer carries it, because the screen can change before and after it arrives. */
export interface Asked {
  connectionId: string;
  /** All the SQL on the screen, also if only a part ran. The version for those who run a saved question. */
  query: string | number;
  values: Readonly<Record<string, string | null>>;
}

/** The last run and what it is about. */
export interface Answer {
  execution: Execution;
  /** Absent before the first run. */
  about?: Asked | undefined;
}

/** What the screen would ask now. */
export interface Asking {
  connectionId: string;
  query: string | number;
  declarations?: readonly ParameterDeclaration[];
  values?: ParameterInput;
}

/** What an answer belongs to, if it is not what is on the screen: other values, another query or another connection. */
export type Outdated = "values" | "query" | "connection";

/** The only place that decides whether an answer is about what is on the screen. */
export function outdatedBy(about: Asked, now: Asking): Outdated | undefined {
  if (about.connectionId !== now.connectionId) {
    return "connection";
  }
  if (about.query !== now.query) {
    return "query";
  }
  // Only those that were sent: a part of the SQL does not have all.
  const sent = (now.declarations ?? []).filter(({ name }) => Object.hasOwn(about.values, name));
  return areSent(sent, now.values ?? {}, about.values) ? undefined : "values";
}

/** The answer as a question can show it: old rows are marked, and those of another connection are gone. */
export function answerFor({ execution, about }: Answer, now: Asking): { execution: Execution; outdated: Outdated | undefined } {
  const outdated = about && outdatedBy(about, now);
  if (outdated !== "connection" || !("result" in execution)) {
    return { execution, outdated };
  }
  return {
    execution: execution.state === "running" ? { state: "running", startedAt: execution.startedAt } : { state: "idle" },
    outdated,
  };
}
