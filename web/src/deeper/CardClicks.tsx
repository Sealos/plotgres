import { type ReactNode, useCallback, useMemo, useState } from "react";

import type { Card, Question } from "../api/types";
import { usePageNavigate } from "../app/late";
import { type ChartPart, PartContext, type PartHandler, type ScreenPoint } from "../charts/part";
import { saidOfFilter, useFollowingFocus } from "../charts/useFollowingFocus";
import { canEdit } from "../connections/access";
import type { CardRun } from "../dashboards/useCardRuns";
import { useSession } from "../session/session";
import { toSentValue } from "../sql/several";
import { useToast } from "../ui";
import { type Chosen, NextSteps } from "./NextSteps";
import { askedQuestion } from "./steps";
import { addressWith, clickedValues, labelOfPart } from "../charts/partValues";

/** The values that filters get, by their names. An empty list takes a filter out. */
export type FilterChange = Readonly<Record<string, readonly string[]>>;

interface CardClicksProps {
  /** With the question of its answer. */
  card: Card;
  run: CardRun | undefined;
  /** That of the dashboard, whose events are on the card. */
  folderId: string;
  /** Sets filters of the dashboard, or takes them out if they have these values already. Returns what it did. */
  onFilter: (values: FilterChange) => "set" | "removed";
  children: ReactNode;
}

/** Makes the parts of a card do what an editor chose, or offers next steps. */
export function CardClicks({ card: { question, click }, run, folderId, onFilter, children }: CardClicksProps) {
  const { api, user } = useSession();
  const toast = useToast();
  const navigate = usePageNavigate();
  const [chosen, setChosen] = useState<Chosen & { key: number }>();
  const [said, setSaid] = useState("");
  const { beside, follow } = useFollowingFocus(run?.execution, run?.refreshing === true);
  const kind = click?.kind ?? "steps";
  // Only a courtesy: the server decides who may see the rows of a table.
  const canExplore = user.look === undefined && question?.kind === "builder" && canEdit("builder", question.access);
  // Also while a newer answer is on its way: the values belong to the one on the screen, and whoever uses the keyboard keeps their place.
  const isThere =
    question !== undefined &&
    (kind === "steps" || kind === "rows" ? canExplore : kind !== "none" && click?.works === true);

  const choose = useCallback(
    (part: ChartPart, at: ScreenPoint) => {
      if (question === undefined) {
        return;
      }
      if (kind === "steps" || kind === "rows") {
        const load = async (signal: AbortSignal) => {
          // A dashboard comes without the definitions of its questions.
          const whole = await api.request<Question>(`/api/questions/${question.id}`, { signal });
          const values = Object.fromEntries(
            Object.entries(run?.about.values ?? {}).map(([name, value]) => [
              name,
              typeof value === "string"
                ? toSentValue(value, whole.parameters.find((each) => each.name === name)?.multiple)
                : value,
            ]),
          );
          return whole.version === question.version
            ? askedQuestion(whole, values, { periods: run?.periods, storedAt: run?.stored?.at, eventsFrom: folderId })
            : undefined;
        };
        setChosen((before) => ({ part, at, load, rowsOnly: kind === "rows", key: (before?.key ?? 0) + 1 }));
        return;
      }
      const found = clickedValues(part, click?.values ?? []);
      if ("problem" in found) {
        toast("error", found.problem, { passes: true });
        return;
      }
      const { values: given } = found;
      if (kind === "filter") {
        const label = labelOfPart(part, []);
        // Whoever sees the page sees the filter change.
        follow();
        setSaid(saidOfFilter(onFilter(given), label));
        return;
      }
      void navigate(
        addressWith(
          kind === "dashboard" ? `/dashboards/${click?.dashboard_id ?? ""}` : `/questions/${click?.question_id ?? ""}`,
          given,
        ),
      );
    },
    [api, question, run, folderId, kind, click, toast, navigate, onFilter, follow],
  );

  const target = click?.target_name;
  const handler = useMemo<PartHandler | undefined>(
    () =>
      isThere
        ? {
            choose,
            isChosen: kind !== "steps",
            action:
              kind === "steps"
                ? "Drill down"
                : kind === "rows"
                  ? "Show the rows"
                  : kind === "filter"
                    ? "Filter by this"
                    : `Open ${target ?? ""}`,
          }
        : undefined,
    [isThere, choose, kind, target],
  );
  return (
    <PartContext value={handler}>
      {children}
      <span ref={beside} className="visually-hidden" role="status">
        {said}
      </span>
      {chosen !== undefined && (
        <NextSteps
          key={chosen.key}
          chosen={chosen}
          onClose={() => {
            setChosen(undefined);
          }}
        />
      )}
    </PartContext>
  );
}
