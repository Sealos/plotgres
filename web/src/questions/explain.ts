import type { QueryError } from "../workspace/execution";
import { type Outcome } from "../runs/run";

const prefixes = {
  estimate: "EXPLAIN (FORMAT JSON, VERBOSE) ",
  // It really runs the query, in the same read-only transaction as every other one.
  measure: "EXPLAIN (FORMAT JSON, VERBOSE, ANALYZE) ",
};

/** The statement that asks for the plan of a query. VERBOSE names the schema of each table. */
export const explainSql = (sql: string, analyze: boolean) => (analyze ? prefixes.measure : prefixes.estimate) + sql;

/** The query without what explainSql added, for the history. */
export function withoutExplain(sql: string): { sql: string; explained: boolean } {
  const prefix = Object.values(prefixes).find((each) => sql.startsWith(each));
  return prefix === undefined ? { sql, explained: false } : { sql: sql.slice(prefix.length), explained: true };
}

/** Reads the plan. An error gets its position in the query without the added words. */
export function readExplain(outcome: Outcome, analyze: boolean): { plan: unknown } | { failure: Outcome } {
  if (outcome.state === "succeeded") {
    try {
      return { plan: JSON.parse(outcome.result.value(0, 0) ?? "") as unknown };
    } catch {
      return {
        failure: { state: "failed", error: { message: "PostgreSQL did not answer with a plan that can be read." } },
      };
    }
  }
  if (outcome.state === "failed" && outcome.error.position !== undefined) {
    const { position, ...error } = outcome.error;
    const inQuery = position - (analyze ? prefixes.measure : prefixes.estimate).length;
    const moved: QueryError = inQuery > 0 ? { ...error, position: inQuery } : error;
    return { failure: { ...outcome, error: moved } };
  }
  return { failure: outcome };
}
