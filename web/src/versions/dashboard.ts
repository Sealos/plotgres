import type { CardClick, DashboardFilter, FilterMapping, Named } from "../api/types";
import { inputWords } from "./question";
import type { DashboardContent, VersionCard } from "./types";
import { about, compare, compareItems, isSame, longText, quote, setting, tagWords, type Words } from "./words";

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
      return title !== undefined && title.trim() !== ""
        ? `Card ${quote(title)}`
        : kind === "text"
          ? `Text ${quote((body ?? "").slice(0, 40))}`
          : `Card ${quote(question?.name ?? "")}`;
  }
}

const silent = () => [];

interface Names {
  /** Of a filter, by its identifier. */
  nameOf: (filterId: string) => string;
  /** Of a tab. The one of a card that is on none has no name. */
  tabOf: (tabId: string) => string;
}

function clickWords(click: CardClick | undefined, nameOf: Names["nameOf"]): string {
  const { kind = "steps", target_name: target, hidden, values = [] } = click ?? {};
  const where =
    target === undefined ? (hidden === true ? " that you cannot see" : " that is not there") : ` ${quote(target)}`;
  const sets = values
    .map(
      ({ column, filter_id: filter, name, parameter, period }) =>
        `${kind === "filter" && filter !== undefined ? nameOf(filter) : (name ?? parameter ?? "something that is gone")} from ${column}${period === undefined ? "" : ` as a ${period}`}`,
    )
    .join(", ");
  switch (kind) {
    case "steps":
      return "does what every click does to begin with";
    case "none":
      return "does nothing";
    case "rows":
      return "does this: it shows the rows behind the value";
    case "filter":
      return `does this: it sets ${sets}`;
    case "dashboard":
    case "question":
      return `does this: it opens the ${kind}${where}${sets === "" ? "" : `, with ${sets}`}`;
  }
}

/** The mappings name filters by their identifiers here, because a filter that got another name is still the same. */
const cardWords = ({ nameOf, tabOf }: Names): Words<VersionCard> => ({
  id: silent,
  kind: silent, // It never changes.
  status: silent, // It is how it is now, in both.
  title: setting("Title"),
  body: longText("Text"),
  format: (_, after) => [after === "markdown" ? "Formatting turned on" : "Formatting turned off"],
  tab_id: (before, after) => [
    typeof after === "string"
      ? `Moved to the tab ${quote(tabOf(after))}`
      : typeof before === "string"
        ? `Taken off the tab ${quote(tabOf(before))}`
        : "Moved to another tab",
  ],
  question: () => ["Shows another question"],
  mappings: (before = [], after = []) =>
    compareItems<FilterMapping>(before, after, {
      keyOf: ({ parameter, filter }) => `${parameter} ${filter}`,
      nameOf: ({ parameter, filter }) => `Filter ${nameOf(filter)} for ${parameter}`,
      differences: silent,
    }),
  click: (before, after) => [
    `A click ${clickWords(after, nameOf)}, and before it ${clickWords(before, nameOf).replace(/^does/, "did")}`,
  ],
  x: silent,
  y: silent,
  width: silent,
  height: silent,
});

function cardDifferences(before: VersionCard, after: VersionCard, names: Names): readonly string[] {
  const moved = before.x !== after.x || before.y !== after.y;
  const resized = before.width !== after.width || before.height !== after.height;
  const name = nameOfCard(before); // It can have another title now.
  const place =
    moved || resized ? [`${name} ${moved && resized ? "moved and resized" : moved ? "moved" : "resized"}`] : [];
  const tab = isSame(before.tab_id, after.tab_id)
    ? []
    : about(name, cardWords(names).tab_id(before.tab_id, after.tab_id, { before, after }));
  // Of a card that this person cannot see, there is only the place, and the tab belongs to it.
  const isKnown = before.status === "ready" && after.status === "ready";
  return isKnown ? [...about(name, compare(cardWords(names), before, after)), ...place] : [...tab, ...place];
}

const filterWords: Words<DashboardFilter> = {
  ...inputWords,
  id: silent,
  name: setting("Name in the address"),
  locked: silent, // It is about this person.
};

const nameOfFilter = ({ label, name }: DashboardFilter) => `Filter ${label.trim() === "" ? name : label}`;

const byFilterId = ({ cards, filters }: DashboardContent): readonly VersionCard[] =>
  cards.map((card) =>
    card.mappings === undefined
      ? card
      : {
          ...card,
          mappings: card.mappings.map(({ parameter, filter }) => ({
            parameter,
            filter: filters.find(({ name }) => name === filter)?.id ?? filter,
          })),
        },
  );

const dashboardWords: Words<DashboardContent> = {
  name: setting("Name"),
  description: longText("Description"),
  refresh_seconds: setting("Automatic refresh", (seconds: number) => `every ${String(seconds)} seconds`),
  hide_events: (_, after) => [after === true ? "Events hidden" : "Events shown again"],
  tags: tagWords,
  filters: (before, after) =>
    compareItems(before, after, {
      keyOf: ({ id, name }) => id ?? name,
      nameOf: nameOfFilter,
      differences: (old, next) => about(nameOfFilter(next), compare(filterWords, old, next)),
      order: "Order of the filters changed",
    }),
  tabs: (before = [], after = []) =>
    compareItems<Named>(before, after, {
      keyOf: ({ id }) => id,
      nameOf: ({ name }) => `Tab ${quote(name)}`,
      differences: (old, next) => about(`Tab ${quote(old.name)}`, setting("Name")(old.name, next.name)),
      order: "Order of the tabs changed",
    }),
  cards: (_, __, { before, after }) => {
    const nameOf = (id: string) => [...after.filters, ...before.filters].find((filter) => filter.id === id)?.name ?? id;
    const tabOf = (id: string) =>
      [...(after.tabs ?? []), ...(before.tabs ?? [])].find((tab) => tab.id === id)?.name ?? "";
    return compareItems(byFilterId(before), byFilterId(after), {
      keyOf: ({ id }) => id,
      nameOf: nameOfCard,
      differences: (old, next) => cardDifferences(old, next, { nameOf, tabOf }),
    });
  },
};

export const compareDashboards = (before: DashboardContent, after: DashboardContent) =>
  compare(dashboardWords, before, after);
