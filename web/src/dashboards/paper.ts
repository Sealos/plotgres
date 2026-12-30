import type { Card } from "../api/types";
import type { ShownMemory } from "../charts/shown";
import { noAnswerYet, type PaperCard } from "../print/Sheet";
import { toChartSpec } from "../questions/chartSpec";
import { titleOf, withAnswer } from "./CardFrame";
import { type CardRun, runFor } from "./useCardRuns";

const note = (text: string): PaperCard["content"] => ({ kind: "note", text });

function contentOf(card: Card, last: CardRun | undefined): PaperCard["content"] {
  const { status, kind, question, body = "", format } = card;
  if (status === "no_access") {
    return note("You do not have access to the data of this card.");
  }
  if (status !== "ready") {
    return note(
      status === "question_deleted"
        ? "The question of this card was deleted."
        : "The question of this card is in the archive.",
    );
  }
  if (kind === "text" || question === undefined) {
    return { kind: "text", text: body, isFormatted: format === "markdown" };
  }
  const run = runFor(last, question);
  // Rows for other values of the filters would contradict what stands above them.
  if (
    run === undefined ||
    run.outdated === true ||
    run.execution.state === "running" ||
    run.execution.state === "idle"
  ) {
    return note(noAnswerYet);
  }
  const { execution } = run;
  if (execution.state === "cancelled") {
    return note("This card has no result, because its query was cancelled.");
  }
  if (execution.state === "failed") {
    return note(`This card has no result. ${execution.error.message}`);
  }
  return {
    kind: "rows",
    result: execution.result,
    spec: toChartSpec(question.visualization),
    columns: question.visualization.columns,
  };
}

/** The cards of a dashboard for a sheet of paper, with the answers that the screen has. `failed` are those that keep earlier ones. */
export function paperCards(
  cards: readonly Card[],
  runs: ReadonlyMap<string, CardRun>,
  shown: (key: string) => ShownMemory,
  failed?: ReadonlyMap<string, unknown>,
  unfiltered?: ReadonlyMap<string, string>,
): PaperCard[] {
  return cards.map((saved) => {
    const run = runs.get(saved.id);
    const card = withAnswer(saved, run);
    const { id, x, y, width, height, status, question } = card;
    const content = contentOf(card, run);
    return {
      key: id,
      title: titleOf(card),
      description: status === "ready" ? question?.description : undefined,
      at:
        content.kind !== "rows"
          ? undefined
          : run?.stored === undefined
            ? content.result.askedAt
            : Date.parse(run.stored.at),
      warning:
        content.kind === "rows" && failed?.has(id) === true ? "The last refresh of this card failed." : undefined,
      unfiltered: unfiltered?.get(id),
      place: { x, y, width, height },
      shown: shown(id),
      content,
    };
  });
}
