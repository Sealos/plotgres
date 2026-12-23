import type { DashboardFilter, FilterMapping } from "../api/types";
import { inputWords } from "./question";
import type { DashboardContent, VersionCard } from "./types";
import { about, compare, compareItems, longText, quote, setting, tagWords, type Words } from "./words";

/** What a card is called at the beginning of a sentence. */
export function nameOfCard({ kind, status, title, body, question }: VersionCard): string {
  switch (status) {
    case "no_access":
      return "A card that you cannot see";
    case "question_deleted":
      return "A card whose question was deleted";
    case "question_archived":
      return "A card whose question is in the archive";
    case "ready":
      return title !== undefined && title.trim() !== "" ? `Card ${quote(title)}` : kind === "text" ? `Text ${quote((body ?? "").slice(0, 40))}` : `Card ${quote(question?.name ?? "")}`;
  }
}

const silent = () => [];

/** The mappings name filters by their identifiers here, because a filter that got another name is still the same. */
const cardWords = (nameOf: (filterId: string) => string): Words<VersionCard> => ({
  id: silent,
  kind: silent, // It never changes.
  status: silent, // It is how it is now, in both.
  title: setting("Title"),
  body: longText("Text"),
  question: () => ["Shows another question"],
  mappings: (before = [], after = []) => compareItems<FilterMapping>(before, after, {
    keyOf: ({ parameter, filter }) => `${parameter} ${filter}`,
    nameOf: ({ parameter, filter }) => `Filter ${nameOf(filter)} for ${parameter}`,
    differences: silent,
  }),
  x: silent,
  y: silent,
  width: silent,
  height: silent,
});

function cardDifferences(before: VersionCard, after: VersionCard, nameOf: (filterId: string) => string): readonly string[] {
  const moved = before.x !== after.x || before.y !== after.y;
  const resized = before.width !== after.width || before.height !== after.height;
  const name = nameOfCard(before); // It can have another title now.
  const place = moved || resized ? [`${name} ${moved && resized ? "moved and resized" : moved ? "moved" : "resized"}`] : [];
  // Of a card that this person cannot see, there is only the place.
  const isKnown = before.status === "ready" && after.status === "ready";
  return isKnown ? [...about(name, compare(cardWords(nameOf), before, after)), ...place] : place;
}

const filterWords: Words<DashboardFilter> = {
  ...inputWords,
  id: silent,
  name: setting("Name in the address"),
  locked: silent, // It is about this person.
};

const nameOfFilter = ({ label, name }: DashboardFilter) => `Filter ${label.trim() === "" ? name : label}`;

const byFilterId = ({ cards, filters }: DashboardContent): readonly VersionCard[] =>
  cards.map((card) => (card.mappings === undefined ? card : {
    ...card,
    mappings: card.mappings.map(({ parameter, filter }) => ({ parameter, filter: filters.find(({ name }) => name === filter)?.id ?? filter })),
  }));

const dashboardWords: Words<DashboardContent> = {
  name: setting("Name"),
  description: longText("Description"),
  refresh_seconds: setting("Automatic refresh", (seconds: number) => `every ${String(seconds)} seconds`),
  tags: tagWords,
  filters: (before, after) => compareItems(before, after, {
    keyOf: ({ id, name }) => id ?? name,
    nameOf: nameOfFilter,
    differences: (old, next) => about(nameOfFilter(next), compare(filterWords, old, next)),
    order: "Order of the filters changed",
  }),
  cards: (_, __, { before, after }) => {
    const nameOf = (id: string) => [...after.filters, ...before.filters].find((filter) => filter.id === id)?.name ?? id;
    return compareItems(byFilterId(before), byFilterId(after), { keyOf: ({ id }) => id, nameOf: nameOfCard, differences: (old, next) => cardDifferences(old, next, nameOf) });
  },
};

export const compareDashboards = (before: DashboardContent, after: DashboardContent) => compare(dashboardWords, before, after);

/** The cards that do not come back with an earlier version, because of what became of their questions. */
export const lostCards = (then: DashboardContent, now: DashboardContent) =>
  then.cards.filter(({ id, status }) => status !== "ready" && !now.cards.some((card) => card.id === id)).map(nameOfCard);
