import type {
  Card,
  CardClick,
  CardInput,
  Dashboard,
  DashboardFilter,
  DashboardInput,
  FilterMapping,
  Place,
  Question,
} from "../api/types";
import { fromSeveral, toSeveral } from "../sql/several";
import type { CardContent } from "./CardFrame";
import { toSentClick } from "./clicks";
import type { DashboardDetails } from "./DashboardDialog";
import { arrange, withPlaces } from "./layout";
import { type EditedTab, tabFor } from "./tabs";

/** A card while the dashboard is edited. New ones have no id yet. */
export interface EditedCard extends CardContent {
  /** Stays the same while editing. The id of a saved card. */
  key: string;
  id?: string | undefined;
  place: Place;
  /** The key of its tab. */
  tab?: string | undefined;
  /** The filters of the parameters. What is absent stays as it is saved. */
  mappings?: readonly FilterMapping[];
  /** What a click does, as it is saved. */
  click?: CardClick;
  /** What somebody chose instead. Only this is sent, because the saved one can have what this person cannot see. */
  newClick?: CardClick;
}

/** What is edited besides the cards. */
export interface EditedDetails extends DashboardDetails {
  /** Absent in a draft from before there were filters. */
  filters?: readonly DashboardFilter[];
  /** Absent in a draft from before there were tabs. */
  tabs?: readonly EditedTab[];
  /** The ids of the saved filters that this person saw. A save removes no others. */
  known?: readonly string[];
}

export const toEdited = (card: Card): EditedCard => {
  const { id, kind, status, title, body, format, tab_id: tab, question, mappings, click, x, y, width, height } = card;
  return {
    key: id,
    id,
    kind,
    status,
    ...(title === undefined ? {} : { title }),
    ...(body === undefined ? {} : { body }),
    ...(format === undefined ? {} : { format }),
    ...(tab == null ? {} : { tab }),
    ...(question === undefined ? {} : { question }),
    ...(mappings === undefined ? {} : { mappings }),
    ...(click === undefined ? {} : { click }),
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
function toCardInput(
  {
    id,
    kind,
    status,
    title = "",
    body = "",
    format = "plain",
    question,
    mappings,
    place: at,
    tab,
    click,
    newClick,
  }: EditedCard,
  tabs: readonly EditedTab[] = [],
): CardInput | undefined {
  // One that somebody else removed is added again, with the click that this person knows.
  const chosen = newClick ?? (id === undefined && click?.works === true ? click : undefined);
  const filters = {
    ...(mappings === undefined ? {} : { mappings }),
    ...(chosen === undefined ? {} : { click: toSentClick(chosen) }),
  };
  const name = tabFor(tabs, tab)?.name;
  const place = { ...at, ...(name === undefined ? {} : { tab: name }) };
  if (id !== undefined) {
    // What this person cannot see stays as it is.
    return {
      ...place,
      id,
      ...(status === "ready" ? { title, ...(kind === "text" ? { body, format } : filters) } : {}),
    };
  }
  if (kind === "text") {
    return { ...place, kind, body, format, title };
  }
  return question && { ...place, kind, question_id: question.id, title, ...filters };
}

export const idsOf = (filters: readonly DashboardFilter[]): readonly string[] =>
  filters.flatMap(({ id }) => (id === undefined ? [] : [id]));

export function toDashboardInput(
  { filters, known = [], knownTags, tabs, ...details }: EditedDetails,
  cards: readonly EditedCard[],
  version: number,
): DashboardInput {
  const sent = filters?.map(({ id, name, label, type, choices, ...rest }) => ({
    ...(id === undefined ? {} : { id }),
    name,
    label,
    type,
    ...fromSeveral(toSeveral(rest)),
    ...(choices === undefined ? {} : { choices }),
  }));
  return {
    ...details,
    ...(knownTags === undefined ? {} : { known_tags: knownTags }),
    ...(sent === undefined ? {} : { filters: sent, known_filters: known }),
    ...(tabs === undefined
      ? {}
      : { tabs: tabs.map(({ id, name }) => ({ ...(id === undefined ? {} : { id }), name })) }),
    version,
    cards: cards.map((card) => toCardInput(card, tabs)).filter((card) => card !== undefined),
  };
}

/**
 * The cards to save over a newer version of the dashboard. Those that someone else
 * removed are added again, except the ones whose content this person cannot see. The
 * mappings name the filters of rebaseFilters.
 */
export function rebase(
  cards: readonly EditedCard[],
  newest: Pick<Dashboard, "cards"> & Partial<Pick<Dashboard, "filters">>,
  { filters = [], known = [] }: Pick<EditedDetails, "filters" | "known"> = {},
): readonly EditedCard[] {
  const saved = new Map(newest.cards.map((card) => [card.id, card]));
  const namesOf = (some: readonly DashboardFilter[]) => new Set(some.map(({ name }) => name));
  // This person cannot change which parameters these act on.
  const locked = newest.filters?.filter((filter) => filter.locked) ?? [];
  const lockedNames = namesOf(locked);
  // They can have had other names here.
  const mineLocked = namesOf(filters.filter(({ id }) => id !== undefined && locked.some((filter) => filter.id === id)));
  const addedNames = namesOf(newest.filters?.filter((filter) => isAdded(filter, known)) ?? []);
  return cards.flatMap((card) => {
    const theirs = card.id === undefined ? undefined : saved.get(card.id);
    if (card.id !== undefined && theirs === undefined && card.status !== "ready") {
      return [];
    }
    const next = theirs === undefined ? { ...card, id: undefined } : card;
    if (card.mappings === undefined) {
      return [next];
    }
    const without = (mappings: readonly FilterMapping[], others: readonly FilterMapping[]) =>
      mappings.filter(({ parameter }) => !others.some((other) => other.parameter === parameter));
    const kept = (theirs?.mappings ?? []).filter(({ filter }) => lockedNames.has(filter));
    const mine = without(
      card.mappings.filter(({ filter }) => !mineLocked.has(filter)),
      kept,
    );
    const added = without(
      (theirs?.mappings ?? []).filter(({ filter }) => addedNames.has(filter)),
      [...kept, ...mine],
    );
    return [{ ...next, mappings: [...kept, ...mine, ...added] }];
  });
}

/** Whether this person had not loaded the filter when they began. */
const isAdded = ({ id, locked }: DashboardFilter, known: readonly string[]) =>
  !locked && id !== undefined && !known.includes(id);

/**
 * The filters to save over a newer version: mine, those that others added meanwhile, and
 * those that this person cannot change, as they are there. One that is not there keeps its
 * id: only the server knows whether it was removed, and is made again, or is hidden.
 */
export function rebaseFilters(
  { filters = [], known = [] }: Pick<EditedDetails, "filters" | "known">,
  newest: Pick<Dashboard, "filters">,
): readonly DashboardFilter[] {
  const mine = filters.map((filter) => newest.filters.find(({ id, locked }) => locked && id === filter.id) ?? filter);
  return [
    ...mine,
    ...newest.filters.filter(
      (filter) => (filter.locked || isAdded(filter, known)) && !mine.some(({ id }) => id === filter.id),
    ),
  ];
}

/** Moves the cards of each tab up as far as they go. Only those on the same tab can be in the way of each other. */
export function arrangeCards(cards: readonly EditedCard[]): readonly EditedCard[] {
  const places = new Map(
    [...new Set(cards.map(({ tab }) => tab))].flatMap((tab) =>
      arrange(cards.filter((card) => card.tab === tab)).map(({ key, place }) => [key, place] as const),
    ),
  );
  return withPlaces(cards, ({ key }) => places.get(key));
}

/** A name that two filters have. */
export const sharedName = (filters: readonly DashboardFilter[]): string | undefined =>
  filters.find(({ name }, index) => filters.findIndex((other) => other.name === name) !== index)?.name;
