import type { ApiClient } from "../api/client";
import { toApiError } from "../api/failures";
import type { Card, Dashboard, DashboardFilter, Filed, Filter, FilterMapping, Parameter, Question } from "../api/types";
import { personalFolder } from "../app/folders";
import type { ParameterDeclaration, ParameterInput } from "../sql/parameters";
import type { Choices } from "../sql/choices";
import type { PeriodDays } from "../sql/periods";
import { fromSeveral, readList, type SentValue, toSentValue, toSeveral, writeList } from "../sql/several";
import type { EditedCard } from "./cards";
import { nameOf } from "./CardFrame";
import { clickOf, noClick, withFilterNamed } from "./clicks";
import type { FilteredCard } from "./reach";

type Mapped = Pick<Card, "status" | "question" | "mappings">;

/** What people know a filter by. */
export const titleOfFilter = ({ label, name }: Pick<Filter, "label" | "name">): string =>
  label.trim() === "" ? name : label;

/** Whether every value of a filter is one of the parameter. */
export const feedsInto = (
  filter: Pick<Filter, "type" | "multiple">,
  parameter: Pick<Parameter, "type" | "multiple">,
): boolean => filter.type === parameter.type && (filter.multiple !== true || parameter.multiple === true);

/** The parameter that a mapping is about, unless the question does not have it any more or its type changed. */
const parameterOf = (
  { parameter, filter }: FilterMapping,
  question: Card["question"],
  filters: readonly Filter[],
): Parameter | undefined =>
  question?.parameters.find((other) => {
    const from = filters.find(({ name }) => name === filter);
    return other.name === parameter && from !== undefined && feedsInto(from, other);
  });

/** The filters that do something for this person, as fields. */
export function toFields(filters: readonly Filter[], cards: readonly Mapped[]): readonly ParameterDeclaration[] {
  return filters.flatMap(({ name, label, type, choices, ...rest }) => {
    const { defaultValue, ...several } = toSeveral(rest);
    const fed = cards.flatMap(({ question, mappings = [] }) =>
      mappings.filter(({ filter }) => filter === name).map((mapping) => parameterOf(mapping, question, filters)),
    );
    // The server says it too, for each card.
    const required =
      defaultValue === null &&
      fed.some((parameter) => parameter?.required === true && toSeveral(parameter).defaultValue === null);
    return fed.length === 0
      ? []
      : [{ name, label, type, defaultValue, required, ...several, ...(choices === undefined ? {} : { choices }) }];
  });
}

/** So many names fit below a field. */
const mostNamed = 4;

/** The names of cards, a few of them if there are many. */
export const namesOfCards = (names: readonly string[]): string =>
  names.length > mostNamed + 1
    ? `${names.slice(0, mostNamed).join(", ")} and ${String(names.length - mostNamed)} others`
    : names.join(", ");

/** The cards that a person can see and that have a question. The others have no rows to filter. */
export const filteredCards = (
  filters: readonly Filter[],
  cards: readonly (Pick<Card, "id"> & Mapped & Parameters<typeof nameOf>[0])[],
): readonly FilteredCard[] =>
  cards
    .filter(({ status, question }) => status === "ready" && question !== undefined)
    .map((card) => ({
      key: card.id,
      name: nameOf(card),
      // The card refuses the value of a filter as soon as one of its mappings does not fit.
      filters: filters
        .map(({ name }) => name)
        .filter((name) => {
          const fed = (card.mappings ?? []).filter(({ filter }) => filter === name);
          return fed.length > 0 && fed.every((mapping) => parameterOf(mapping, card.question, filters) !== undefined);
        }),
    }));

type Addressed = Pick<Filter, "name" | "multiple">;

/** The values in an address. Several values of one filter are there one after the other: ?country=IT&country=DE. */
export function valuesIn(address: URLSearchParams, filters: readonly Addressed[]): ParameterInput {
  return Object.fromEntries(
    filters
      .map(({ name, multiple }): [string, string] => [
        name,
        multiple === true ? writeList(address.getAll(name).filter((value) => value !== "")) : (address.get(name) ?? ""),
      ])
      .filter(([, value]) => value !== ""),
  );
}

/** The address with these values. What else it has stays. */
export function withValuesIn(
  address: URLSearchParams,
  filters: readonly Addressed[],
  values: ParameterInput,
): URLSearchParams {
  const next = new URLSearchParams(address);
  for (const { name, multiple } of filters) {
    const value = Object.hasOwn(values, name) ? (values[name] ?? "") : "";
    const all = multiple === true ? readList(value) : value === "" ? [] : [value];
    if (all.length === 1 && all[0] !== undefined) {
      next.set(name, all[0]); // It keeps its place.
      continue;
    }
    next.delete(name);
    for (const each of all) {
      next.append(name, each);
    }
  }
  return next;
}

/** The values of the filters for the page of the question of a card, as `valuesIn` reads them there by the names of its parameters. */
export function addressOfQuestion(
  { question, mappings = [] }: Mapped,
  values: ParameterInput,
  filters: readonly Filter[],
): string {
  const address = new URLSearchParams();
  for (const mapping of question === undefined ? [] : mappings) {
    const from = filters.find(({ name }) => name === mapping.filter);
    if (from === undefined || parameterOf(mapping, question, filters) === undefined) {
      continue;
    }
    const value =
      (Object.hasOwn(values, from.name) ? values[from.name] : undefined) ?? toSeveral(from).defaultValue ?? "";
    for (const each of from.multiple === true ? readList(value) : value === "" ? [] : [value]) {
      address.append(mapping.parameter, each);
    }
  }
  const search = address.toString();
  return `/questions/${question?.id ?? ""}${search === "" ? "" : `?${search}`}`;
}

/** The values that a card needs. The server refuses the others. */
export const valuesFor = (
  mappings: readonly FilterMapping[] = [],
  values: ParameterInput,
  filters: readonly Addressed[],
): Readonly<Record<string, SentValue>> =>
  Object.fromEntries(
    mappings.flatMap(({ filter }) =>
      Object.hasOwn(values, filter)
        ? [[filter, toSentValue(values[filter] ?? "", filters.find(({ name }) => name === filter)?.multiple)]]
        : [],
    ),
  );

/** What the parameters of a card get, with the defaults of the filters. It says whether two answers are about the same. */
export const givenTo = (
  mappings: readonly FilterMapping[] = [],
  values: ParameterInput,
  filters: readonly Filter[],
): Readonly<Record<string, string>> =>
  Object.fromEntries(
    mappings.flatMap(({ parameter, filter }) => {
      const entered = Object.hasOwn(values, filter) ? values[filter] : undefined;
      const from = filters.find(({ name }) => name === filter);
      const value = entered ?? (from && toSeveral(from).defaultValue) ?? "";
      return value === "" ? [] : [[parameter, value]];
    }),
  );

/** The days that the periods of filters mean on the cards. If they differ, because the connections have other time zones, there are none. */
export function periodsOf(
  cards: readonly Mapped[],
  periodsOn: (card: number) => Readonly<Record<string, PeriodDays>> | undefined,
): Readonly<Record<string, PeriodDays>> {
  const found = new Map<string, PeriodDays | undefined>();
  for (const [index, { mappings = [] }] of cards.entries()) {
    const periods = periodsOn(index) ?? {};
    for (const { parameter, filter } of mappings) {
      const days = Object.hasOwn(periods, parameter) ? periods[parameter] : undefined;
      if (days !== undefined) {
        const other = found.get(filter);
        found.set(
          filter,
          !found.has(filter) || (other?.start === days.start && other.end === days.end) ? days : undefined,
        );
      }
    }
  }
  return Object.fromEntries([...found].flatMap(([filter, days]) => (days === undefined ? [] : [[filter, days]])));
}

function withFitting(card: EditedCard, filters: readonly Filter[]): EditedCard {
  const { mappings, question } = card;
  return mappings === undefined
    ? card
    : { ...card, mappings: mappings.filter((mapping) => parameterOf(mapping, question, filters) !== undefined) };
}

/** A new card without the mappings that do not fit its question as it is now, which can be newer than what this page knows. */
async function fitted(api: ApiClient, card: EditedCard, filters: readonly Filter[]): Promise<EditedCard> {
  if (card.question === undefined || (card.mappings ?? []).length === 0) {
    return card;
  }
  return withFitting({ ...card, question: await api.request<Question>(`/api/questions/${card.question.id}`) }, filters);
}

/**
 * A new card without its click, if that leads to something that is gone, private to somebody else than `owner`, or without what
 * the click sets. The server would refuse the whole dashboard for it.
 */
async function withoutLostClick(api: ApiClient, card: EditedCard, owner: string | undefined): Promise<EditedCard> {
  const { kind, dashboard_id: dashboard, question_id: question, values = [] } = clickOf(card);
  const id = kind === "dashboard" ? dashboard : kind === "question" ? question : undefined;
  if (id === undefined) {
    // One that was gone or hidden already is not sent either.
    return kind === "dashboard" || kind === "question" ? { ...card, newClick: noClick } : card;
  }
  try {
    const target = await api.request<
      Partial<Pick<Dashboard, "filters">> & Partial<Pick<Question, "parameters">> & Filed
    >(`/api/${kind}s/${encodeURIComponent(id)}`);
    const isThere = target.folder_id !== personalFolder || owner === undefined || target.owner.id === owner;
    const has = values.every(
      ({ filter_id: filter, parameter }) =>
        (kind === "dashboard"
          ? target.filters?.some((each) => each.id === filter)
          : target.parameters?.some(({ name }) => name === parameter)) === true,
    );
    return isThere && has ? card : { ...card, newClick: noClick };
  } catch (error) {
    if (toApiError(error).status === 404) {
      return { ...card, newClick: noClick };
    }
    throw error;
  }
}

/**
 * The new ones among these cards as `fitted` makes them. The note says which filters do not act on them any more, so that
 * nobody takes their rows for filtered ones.
 */
export async function fitAll(
  api: ApiClient,
  cards: readonly EditedCard[],
  filters: readonly Filter[],
  owner?: string,
): Promise<{ cards: readonly EditedCard[]; note: string }> {
  const fitting = await Promise.all(
    cards.map(async (card) =>
      card.id === undefined ? await withoutLostClick(api, await fitted(api, card, filters), owner) : card,
    ),
  );
  const still = fitting
    .filter((card, index) => card.newClick === noClick && cards[index]?.newClick !== noClick)
    .map(nameOf);
  const lost = fitting.flatMap((card, index) =>
    (cards[index]?.mappings ?? [])
      .filter((mapping) => card.mappings?.includes(mapping) !== true)
      .map(({ filter }) => {
        const from = filters.find(({ name }) => name === filter);
        return `${from === undefined ? filter : titleOfFilter(from)} on ${nameOf(card)}`;
      }),
  );
  const notes = [
    ...(lost.length === 0
      ? []
      : [` Some filters do nothing on a card any more, because its question changed: ${lost.join(", ")}.`]),
    ...(still.length === 0
      ? []
      : [
          ` A click does what every click does to begin with, because it led to something that is gone or not yours to see: ${still.join(", ")}.`,
        ]),
  ];
  return { cards: fitting, note: notes.join("") };
}

/** A parameter of a card on the dashboard. */
export interface Target {
  key: string;
  card: EditedCard;
  parameter: Parameter;
  /** The filter that gives it a value now. */
  filter: string | undefined;
}

const targetKey = (card: string, parameter: string) => `${card} ${parameter}`;

/** Every parameter that a filter can give a value, in reading order. */
export const targetsOn = (cards: readonly EditedCard[]): readonly Target[] =>
  [...cards]
    .sort((a, b) => a.place.y - b.place.y || a.place.x - b.place.x)
    .flatMap((card) =>
      card.status !== "ready"
        ? []
        : (card.question?.parameters ?? []).map((parameter) => ({
            key: targetKey(card.key, parameter.name),
            card,
            parameter,
            filter: card.mappings?.find((mapping) => mapping.parameter === parameter.name)?.filter,
          })),
    );

/** The names of the cards that a filter does not fit any more, because their questions changed. */
export const outdatedCards = (filter: Filter, cards: readonly EditedCard[]): readonly string[] =>
  cards
    .filter(
      ({ status, question, mappings = [] }) =>
        status === "ready" &&
        mappings.some(
          (mapping) => mapping.filter === filter.name && parameterOf(mapping, question, [filter]) === undefined,
        ),
    )
    .map(nameOf);

/** A new filter for the first parameter that has none, and for all others that are alike. */
export function suggestFilter(
  filters: readonly Filter[],
  cards: readonly EditedCard[],
): { filter: Filter; chosen: readonly string[] } {
  const free = targetsOn(cards).filter(({ filter }) => filter === undefined);
  const first = free.find(({ parameter }) => !filters.some(({ name }) => name === parameter.name))?.parameter;
  if (first === undefined) {
    return {
      filter: { name: "", label: "", type: free[0]?.parameter.type ?? "text", default_value: null },
      chosen: [],
    };
  }
  const { name, label, type, multiple } = first;
  const alike = free.filter(
    ({ parameter }) => parameter.name === name && parameter.type === type && parameter.multiple === multiple,
  );
  return { filter: { name, label, type, ...fromSeveral(toSeveral(first)) }, chosen: alike.map(({ key }) => key) };
}

/**
 * The list of a parameter, for a filter that gives it its value. The question is one that was loaded by itself, because a
 * dashboard comes without the lists. What it depends on is known by the filters of the same card.
 */
export function listFrom(
  question: Question,
  parameter: string,
  mappings: readonly FilterMapping[] = [],
): Choices | undefined {
  const choices = question.parameters.find(({ name }) => name === parameter)?.choices;
  if (choices === undefined || choices.hidden === true) {
    return undefined; // Whoever may not know where it comes from cannot offer it anew.
  }
  const dependsOn = (choices.depends_on ?? []).flatMap(({ on, target = "" }) => {
    const filter = mappings.find((mapping) => mapping.parameter === on)?.filter;
    return filter === undefined ? [] : [{ on: filter, target }];
  });
  return {
    ...choices,
    depends_on: dependsOn,
    ...(choices.from === "column" ? { connection_id: question.connection.id } : {}),
  };
}

export interface FilterState {
  filters: readonly DashboardFilter[];
  cards: readonly EditedCard[];
}

/** Changes the cards whose mappings change. */
const remap = (
  cards: readonly EditedCard[],
  next: (card: EditedCard, mappings: readonly FilterMapping[]) => readonly FilterMapping[],
) =>
  cards.map((card) => {
    const mappings = card.mappings ?? [];
    const changed = card.status === "ready" && card.question !== undefined ? next(card, mappings) : mappings;
    return changed.length === mappings.length && changed.every((mapping, index) => mapping === mappings[index])
      ? card
      : { ...card, mappings: changed };
  });

/** A filter whose list follows another one that gets a new name, or is removed. */
function dependingOn(filter: DashboardFilter, name: string, next: string | undefined): DashboardFilter {
  const { choices } = filter;
  if (name === next || choices?.depends_on?.some(({ on }) => on === name) !== true) {
    return filter;
  }
  return {
    ...filter,
    choices: {
      ...choices,
      depends_on: choices.depends_on.flatMap((each) =>
        each.on !== name ? [each] : next === undefined ? [] : [{ ...each, on: next }],
      ),
    },
  };
}

/** Adds a filter, or replaces the one named `before`. It then acts on the chosen parameters only. */
export function putFilter(
  { filters, cards }: FilterState,
  filter: Filter,
  chosen: ReadonlySet<string>,
  before?: string,
): FilterState {
  const id = filters.find(({ name }) => name === before)?.id;
  const next = { ...filter, ...(id === undefined ? {} : { id }), locked: false };
  return {
    filters:
      before === undefined
        ? [...filters, next]
        : filters.map((other) => (other.name === before ? next : dependingOn(other, before, filter.name))),
    cards: remap(cards, (card, mappings) => {
      const isChosen = (parameter: string) => chosen.has(targetKey(card.key, parameter));
      const names = (card.question?.parameters ?? []).map(({ name }) => name);
      const kept = mappings.filter((mapping) => mapping.filter !== before && !isChosen(mapping.parameter));
      return (
        [...kept, ...names.filter(isChosen).map((parameter) => ({ parameter, filter: filter.name }))]
          // As the server sorts them, so that no change is no change.
          .sort((a, b) => (a.parameter < b.parameter ? -1 : 1))
      );
    }).map((card) => (before === undefined ? card : withFilterNamed(card, before, filter.name))),
  };
}

export const removeFilter = ({ filters, cards }: FilterState, name: string): FilterState => ({
  filters: filters.filter((filter) => filter.name !== name).map((filter) => dependingOn(filter, name, undefined)),
  cards: remap(cards, (_, mappings) => mappings.filter(({ filter }) => filter !== name)).map((card) =>
    withFilterNamed(card, name, undefined),
  ),
});
