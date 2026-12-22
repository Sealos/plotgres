import type { Card, CardInput, Dashboard, DashboardFilter, DashboardInput, FilterMapping, Place, Question } from "../api/types";
import type { CardContent } from "./CardFrame";
import type { DashboardDetails } from "./DashboardDialog";

/** A card while the dashboard is edited. New ones have no id yet. */
export interface EditedCard extends CardContent {
  /** Stays the same while editing. The id of a saved card. */
  key: string;
  id?: string | undefined;
  place: Place;
  /** The filters of the parameters. What is absent stays as it is saved. */
  mappings?: readonly FilterMapping[];
}

/** What is edited besides the cards. */
export interface EditedDetails extends DashboardDetails {
  /** Absent in a draft from before there were filters. */
  filters?: readonly DashboardFilter[];
}

export const toEdited = (card: Card): EditedCard => {
  const { id, kind, status, title, body, question, mappings, x, y, width, height } = card;
  return {
    key: id,
    id,
    kind,
    status,
    ...(title === undefined ? {} : { title }),
    ...(body === undefined ? {} : { body }),
    ...(question === undefined ? {} : { question }),
    ...(mappings === undefined ? {} : { mappings }),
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
function toCardInput({ id, kind, status, title = "", body = "", question, mappings, place }: EditedCard): CardInput | undefined {
  const filters = mappings === undefined ? {} : { mappings };
  if (id !== undefined) {
    // What this person cannot see stays as it is.
    return { ...place, id, ...(status === "ready" ? { title, ...(kind === "text" ? { body } : filters) } : {}) };
  }
  if (kind === "text") {
    return { ...place, kind, body, title };
  }
  return question && { ...place, kind, question_id: question.id, title, ...filters };
}

export function toDashboardInput(
  { filters, ...details }: EditedDetails,
  cards: readonly EditedCard[],
  version: number,
): DashboardInput {
  const sent = filters?.map(({ name, label, type, default_value }) => ({ name, label, type, default_value }));
  return { ...details, ...(sent === undefined ? {} : { filters: sent }), version, cards: cards.map(toCardInput).filter((card) => card !== undefined) };
}

/**
 * The cards to save over a newer version of the dashboard. Those that someone else
 * removed are added again, except the ones whose content this person cannot see.
 */
export function rebase(
  cards: readonly EditedCard[],
  newest: Pick<Dashboard, "cards"> & Partial<Pick<Dashboard, "filters">>,
): readonly EditedCard[] {
  const saved = new Map(newest.cards.map((card) => [card.id, card]));
  // This person cannot change which parameters these act on.
  const locked = new Set(newest.filters?.filter((filter) => filter.locked).map(({ name }) => name));
  return cards.flatMap((card) => {
    const theirs = card.id === undefined ? undefined : saved.get(card.id);
    if (card.id !== undefined && theirs === undefined && card.status !== "ready") {
      return [];
    }
    const next = theirs === undefined ? { ...card, id: undefined } : card;
    if (card.mappings === undefined || locked.size === 0) {
      return [next];
    }
    const kept = (theirs?.mappings ?? []).filter(({ filter }) => locked.has(filter));
    const mine = card.mappings.filter(({ filter, parameter }) => !locked.has(filter) && !kept.some((other) => other.parameter === parameter));
    return [{ ...next, mappings: [...kept, ...mine] }];
  });
}

/** The filters to save over a newer version. Those that this person cannot change are as they are there. */
export function rebaseFilters(filters: readonly DashboardFilter[] = [], newest: Pick<Dashboard, "filters">): readonly DashboardFilter[] {
  const locked = newest.filters.filter((filter) => filter.locked);
  const mine = filters.map((filter) => locked.find(({ name }) => name === filter.name) ?? filter);
  return [...mine, ...locked.filter((filter) => !mine.includes(filter))];
}
