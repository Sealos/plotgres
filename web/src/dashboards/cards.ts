import type { Card, CardInput, Dashboard, DashboardInput, Place, Question } from "../api/types";
import type { CardContent } from "./CardFrame";
import type { DashboardDetails } from "./DashboardDialog";

/** A card while the dashboard is edited. New ones have no id yet. */
export interface EditedCard extends CardContent {
  /** Stays the same while editing. The id of a saved card. */
  key: string;
  id?: string | undefined;
  place: Place;
}

export const toEdited = (card: Card): EditedCard => {
  const { id, kind, status, title, body, question, x, y, width, height } = card;
  return {
    key: id,
    id,
    kind,
    status,
    ...(title === undefined ? {} : { title }),
    ...(body === undefined ? {} : { body }),
    ...(question === undefined ? {} : { question }),
    place: { x, y, width, height },
  };
};

export const newQuestionCard = (key: string, question: Question, place: Place): EditedCard => ({
  key,
  kind: "question",
  status: "ready",
  title: "",
  question,
  place,
});

/** undefined for a new card that shows nothing, which cannot be saved. */
function toCardInput({ id, kind, status, title = "", body = "", question, place }: EditedCard): CardInput | undefined {
  if (id !== undefined) {
    // What this person cannot see stays as it is.
    return { ...place, id, ...(status === "ready" ? { title, ...(kind === "text" ? { body } : {}) } : {}) };
  }
  if (kind === "text") {
    return { ...place, kind, body, title };
  }
  return question && { ...place, kind, question_id: question.id, title };
}

export function toDashboardInput(details: DashboardDetails, cards: readonly EditedCard[], version: number): DashboardInput {
  return { ...details, version, cards: cards.map(toCardInput).filter((card) => card !== undefined) };
}

/**
 * The cards to save over a newer version of the dashboard. Those that someone else
 * removed are added again, except the ones whose content this person cannot see.
 */
export function rebase(cards: readonly EditedCard[], newest: Pick<Dashboard, "cards">): readonly EditedCard[] {
  const known = new Set(newest.cards.map(({ id }) => id));
  return cards.flatMap((card) => {
    if (card.id === undefined || known.has(card.id)) {
      return [card];
    }
    return card.status === "ready" ? [{ ...card, id: undefined }] : [];
  });
}
