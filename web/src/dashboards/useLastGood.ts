import { useState } from "react";

import { type CardRun, newestQuestion, runFor } from "./useCardRuns";
import { sameValues } from "./values";

/** A card whose last run failed. */
export interface FailedCard {
  /** From when the rows are that it still shows, if there are any. */
  from?: number | undefined;
}

interface Good {
  run: CardRun;
  at: number | undefined;
}

/** What was deleted or taken away must not stay on the screen. Other failures say nothing about it, as in useResource. */
const isTakenAway = ({ execution }: CardRun) =>
  execution.state === "failed" && (execution.error.refusal === "not_found" || execution.error.refusal === "forbidden");

/**
 * For a screen that nobody watches over: a card whose run failed keeps the rows that it had for the same values, unless its
 * question changed since: a card shows no answer to an earlier version. `finishedAt` is when the last run ended.
 */
export function useLastGood(
  runs: ReadonlyMap<string, CardRun>,
  finishedAt: number | undefined,
): { runs: ReadonlyMap<string, CardRun>; failed: ReadonlyMap<string, FailedCard> } {
  const [known, setKnown] = useState<{ of: ReadonlyMap<string, CardRun> | undefined; good: ReadonlyMap<string, Good> }>(
    { of: undefined, good: new Map() },
  );
  let { good } = known;
  if (known.of !== runs) {
    good = new Map(
      [...runs].flatMap(([key, run]): [string, Good][] => {
        const last = known.good.get(key);
        if (run.execution.state === "succeeded") {
          return [[key, last?.run.execution === run.execution ? { ...last, run } : { run, at: finishedAt }]];
        }
        return last === undefined || isTakenAway(run) ? [] : [[key, last]];
      }),
    );
    setKnown({ of: runs, good });
  }
  const failed = new Map<string, FailedCard>();
  const shown = new Map(
    [...runs].map(([key, run]): [string, CardRun] => {
      if (run.execution.state !== "failed") {
        return [key, run];
      }
      const last = good.get(key);
      const fits =
        last !== undefined &&
        runFor(last.run, newestQuestion(run.question, last.run)) !== undefined &&
        sameValues(last.run.about.values, run.about.values);
      failed.set(key, { from: fits ? last.at : undefined });
      return [key, fits ? { ...last.run, refreshing: run.refreshing } : run];
    }),
  );
  return { runs: shown, failed };
}
