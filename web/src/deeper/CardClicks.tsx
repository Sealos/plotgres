import { type ReactNode, useCallback, useMemo, useState } from "react";

import type { Card, Question } from "../api/types";
import { usePageNavigate } from "../app/late";
import { type ChartPart, PartContext, type PartHandler, type ScreenPoint } from "../charts/part";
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
  /** Sets filters of the dashboard, or takes them out if they have these values already. Returns what it did. */
  onFilter: (values: FilterChange) => "set" | "removed";
  children: ReactNode;
}

/** Makes the parts of a card do what an editor chose, or offers next steps. */
export function CardClicks({ card: { question, click }, run, onFilter, children }: CardClicksProps) {
  const { api } = useSession();
  const toast = useToast();
  const navigate = usePageNavigate();
  const [chosen, setChosen] = useState<Chosen & { key: number }>();
  const [said, setSaid] = useState("");
  const kind = click?.kind ?? "steps";
  // Only a courtesy: the server decides who may see the rows of a table.
  const canExplore = question?.kind === "builder" && canEdit("builder", question.access);
  const isThere = question !== undefined && run?.outdated !== true && (kind === "steps" || kind === "rows" ? canExplore : kind !== "none" && click?.works === true);

  const choose = useCallback((part: ChartPart, at: ScreenPoint) => {
    if (question === undefined) {
      return;
    }
    if (kind === "steps" || kind === "rows") {
      const load = async (signal: AbortSignal) => {
        // A dashboard comes without the definitions of its questions.
        const whole = await api.request<Question>(`/api/questions/${question.id}`, { signal });
        const values = Object.fromEntries(Object.entries(run?.about.values ?? {}).map(([name, value]) =>
          [name, typeof value === "string" ? toSentValue(value, whole.parameters.find((each) => each.name === name)?.multiple) : value]));
        return whole.version === question.version ? askedQuestion(whole, values, { periods: run?.periods, storedAt: run?.stored?.at }) : undefined;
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
      setSaid(onFilter(given) === "set" ? `Filtered by ${label}. The same again takes the filter out.` : "The filter is out again.");
      return;
    }
    void navigate(addressWith(kind === "dashboard" ? `/dashboards/${click?.dashboard_id ?? ""}` : `/questions/${click?.question_id ?? ""}`, given));
  }, [api, question, run, kind, click, toast, navigate, onFilter]);

  const target = click?.target_name;
  const handler = useMemo<PartHandler | undefined>(() => (isThere ? {
    choose,
    isChosen: kind !== "steps",
    action: kind === "steps" ? "Go deeper" : kind === "rows" ? "Show the rows" : kind === "filter" ? "Filter by this" : `Open ${target ?? ""}`,
  } : undefined), [isThere, choose, kind, target]);
  return (
    <PartContext value={handler}>
      {children}
      <span className="visually-hidden" role="status">{said}</span>
      {chosen !== undefined && <NextSteps key={chosen.key} chosen={chosen} onClose={() => { setChosen(undefined); }} />}
    </PartContext>
  );
}
