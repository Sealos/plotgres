import { lazy, Suspense, useEffect, useRef, useState } from "react";

import { isAborted } from "../api/errors";
import { describeError } from "../api/failures";
import { usePageNavigate } from "../app/late";
import { resultNames } from "../builder/definition";
import type { ChartPart, ScreenPoint } from "../charts/part";
import { newQuestionPath } from "../connections/access";
import { nextDraftName, withoutLists } from "../questions/draft";
import { writeDraft } from "../session/drafts";
import { useSession } from "../session/session";
import { MenuAt, MenuItem, useToast } from "../ui";
import { MapMemoryContext } from "../charts/mapMemory";
import { ShownContext } from "../charts/shown";
import styles from "./NextSteps.module.css";
import {
  type AskedQuestion,
  type Comparable,
  draftOf,
  groupColumns,
  isSummarized,
  nameOfStep,
  type NextStep,
  originOf,
  valuesThen,
} from "./steps";
import { groupsOf, labelOfPart, type PartGroup } from "../charts/partValues";

const WhatChanged = lazy(async () => ({ default: (await import("./WhatChanged")).WhatChanged }));
const RowsBehind = lazy(async () => ({ default: (await import("./RowsBehind")).RowsBehind }));

/** A part that somebody pressed, and how to learn what question it belongs to. */
export interface Chosen {
  part: ChartPart;
  at: ScreenPoint;
  /** Undefined if the question changed, or this person may not know how it was built. */
  load: (signal: AbortSignal) => Promise<AskedQuestion | undefined>;
  /** Shows the rows behind it at once, without the menu. */
  rowsOnly?: boolean;
}

/** Says why nothing can be offered. */
class Unclear extends Error {}

interface Ready {
  asked: AskedQuestion;
  groups: readonly PartGroup[];
  label: string;
}

/** What somebody can do with a part of the answer of a question that was made without SQL. Give each choice a key of its own. */
function Steps({ chosen: { part, at, load, rowsOnly = false }, onClose }: { chosen: Chosen; onClose: () => void }) {
  const { api, user } = useSession();
  const toast = useToast();
  const navigate = usePageNavigate();
  const [ready, setReady] = useState<Ready>();
  const [steps, setSteps] = useState<readonly NextStep[]>();
  /** A sentence in place of what cannot be offered. */
  const [problem, setProblem] = useState<string>();
  const [compare, setCompare] = useState<Comparable>();
  const [shown, setShown] = useState<"menu" | "rows" | "change">("menu");
  /** Whether the menu closes because something comes in its place. */
  const goesOn = useRef(false);

  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    const find = async () => {
      const asked = await load(signal);
      if (asked?.definition.cohort !== undefined) {
        throw new Unclear("This question shows retention (cohorts). There is no drill-down for that yet.");
      }
      if (asked === undefined || resultNames(asked.definition).length !== part.result.columns.length) {
        throw new Unclear("The question changed since this result. Refresh it and try again.");
      }
      const isSummary = isSummarized(asked.definition);
      const columns = isSummary ? groupColumns(asked.definition) : part.column === undefined ? [] : [part.column];
      const groups = groupsOf(part, columns);
      const label = labelOfPart(part, isSummary ? columns : []);
      if ("problem" in groups) {
        throw new Unclear(groups.problem);
      }
      setReady({ asked, groups, label });
      if (rowsOnly) {
        setShown("rows");
        return;
      }
      const body = {
        definition: asked.definition,
        parameters: withoutLists(asked.parameters),
        values: valuesThen(asked),
        behind: { groups },
        ...originOf(asked.startsFrom),
        ...(part.column === undefined ? {} : { measure: part.column }),
      };
      const answer = await api.request<{ steps: readonly NextStep[]; compare?: Comparable }>(
        `/api/connections/${asked.connectionId}/builder/steps`,
        { method: "POST", body, signal },
      );
      setSteps(answer.steps);
      setCompare(answer.compare);
    };
    find().catch((error: unknown) => {
      if (isAborted(error, signal)) {
        return;
      }
      const message = error instanceof Unclear ? error.message : describeError(error);
      if (rowsOnly) {
        toast("error", message);
        onClose();
      } else {
        setProblem(message);
      }
    });
    return () => {
      controller.abort();
    };
    // Whoever chooses another part gets another one of these.
    // oxlint-disable-next-line react/exhaustive-deps
  }, []);

  const go = (step: NextStep) => {
    if (ready === undefined) {
      return;
    }
    const name = nextDraftName();
    writeDraft(user.id, name, draftOf(step, ready.asked, part.column));
    void navigate(`${newQuestionPath("builder", ready.asked.connectionId)}&draft=${encodeURIComponent(name)}`);
  };

  if (shown === "change" && ready !== undefined && compare !== undefined) {
    return (
      <Suspense>
        <WhatChanged
          part={part}
          asked={ready.asked}
          groups={ready.groups}
          compare={compare}
          onSplit={go}
          onClose={onClose}
        />
      </Suspense>
    );
  }
  if (shown === "rows" && ready !== undefined) {
    return (
      <Suspense>
        <RowsBehind
          label={ready.label}
          asked={ready.asked}
          values={valuesThen(ready.asked)}
          groups={ready.groups}
          onClose={onClose}
        />
      </Suspense>
    );
  }
  if (rowsOnly) {
    return null;
  }
  // What was pressed in the menu counts first, whether the browser tells of the end before or after it.
  const closed = () => {
    queueMicrotask(() => {
      if (!goesOn.current) {
        onClose();
      }
    });
  };
  const label = ready?.label ?? part.label ?? "";
  const isWaiting = steps === undefined && problem === undefined;
  return (
    <MenuAt label={label === "" ? "Drill down" : `Drill down into ${label}`} at={at} onClose={closed}>
      {label !== "" && (
        <div className={styles.heading} aria-hidden="true">
          {label}
        </div>
      )}
      {ready !== undefined && isSummarized(ready.asked.definition) && (
        <MenuItem
          icon="table"
          onSelect={() => {
            goesOn.current = true;
            setShown("rows");
          }}
        >
          Show the rows behind it
        </MenuItem>
      )}
      {compare !== undefined && (
        <MenuItem
          icon="chart"
          onSelect={() => {
            goesOn.current = true;
            setShown("change");
          }}
        >
          What changed?
        </MenuItem>
      )}
      {ready !== undefined &&
        steps?.map((step, index) => (
          <MenuItem
            key={index}
            onSelect={() => {
              go(step);
            }}
          >
            {nameOfStep(step, part, ready.asked)}
          </MenuItem>
        ))}
      {(isWaiting || problem !== undefined) && (
        <p className={styles.note} role="status">
          {problem ?? "Looking for ways to drill down"}
        </p>
      )}
      {steps?.length === 0 && ready !== undefined && !isSummarized(ready.asked.definition) && (
        <p className={styles.note} role="status">
          This question lists rows, and there is nothing to go on with for this one.
        </p>
      )}
    </MenuAt>
  );
}

/** The next steps, whose tables and charts are not those of the page: what somebody chooses in them does not count for its paper. */
export function NextSteps(props: { chosen: Chosen; onClose: () => void }) {
  return (
    <ShownContext value={undefined}>
      <MapMemoryContext value={undefined}>
        <Steps {...props} />
      </MapMemoryContext>
    </ShownContext>
  );
}
