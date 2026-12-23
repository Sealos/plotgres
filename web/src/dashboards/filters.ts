import type { ApiClient } from "../api/client";
import type { Card, DashboardFilter, Filter, FilterMapping, Parameter, Question } from "../api/types";
import type { ParameterDeclaration, ParameterInput } from "../sql/parameters";
import type { PeriodDays } from "../sql/periods";
import type { EditedCard } from "./cards";
import { nameOf } from "./CardFrame";

type Mapped = Pick<Card, "status" | "question" | "mappings">;

/** What people know a filter by. */
export const titleOfFilter = ({ label, name }: Pick<Filter, "label" | "name">): string => (label.trim() === "" ? name : label);

/** The parameter that a mapping is about, unless the question does not have it any more or its type changed. */
const parameterOf = ({ parameter, filter }: FilterMapping, question: Card["question"], filters: readonly Filter[]): Parameter | undefined =>
  question?.parameters.find(({ name, type }) => name === parameter && type === filters.find((other) => other.name === filter)?.type);

/** The filters that do something for this person, as fields. */
export function toFields(filters: readonly Filter[], cards: readonly Mapped[]): readonly ParameterDeclaration[] {
  return filters.flatMap(({ name, label, type, default_value: defaultValue }) => {
    const fed = cards.flatMap(({ question, mappings = [] }) =>
      mappings.filter(({ filter }) => filter === name).map((mapping) => parameterOf(mapping, question, filters)));
    // The server says it too, for each card.
    const required = defaultValue === null && fed.some((parameter) => parameter?.required === true && parameter.default_value === null);
    return fed.length === 0 ? [] : [{ name, label, type, defaultValue, required }];
  });
}

/** The values in an address. */
export function valuesIn(address: URLSearchParams, filters: readonly Pick<Filter, "name">[]): ParameterInput {
  return Object.fromEntries(filters.map(({ name }): [string, string] => [name, address.get(name) ?? ""]).filter(([, value]) => value !== ""));
}

/** The address with these values. What else it has stays. */
export function withValuesIn(address: URLSearchParams, filters: readonly Pick<Filter, "name">[], values: ParameterInput): URLSearchParams {
  const next = new URLSearchParams(address);
  for (const { name } of filters) {
    const value = Object.hasOwn(values, name) ? (values[name] ?? "") : "";
    if (value === "") {
      next.delete(name);
    } else {
      next.set(name, value);
    }
  }
  return next;
}

/** The values that a card needs. The server refuses the others. */
export const valuesFor = (mappings: readonly FilterMapping[] = [], values: ParameterInput): Readonly<Record<string, string>> =>
  Object.fromEntries(mappings.flatMap(({ filter }) => (Object.hasOwn(values, filter) ? [[filter, values[filter] ?? ""]] : [])));

/** What the parameters of a card get, with the defaults of the filters. It says whether two answers are about the same. */
export const givenTo = (
  mappings: readonly FilterMapping[] = [], values: ParameterInput, filters: readonly Filter[],
): Readonly<Record<string, string>> =>
  Object.fromEntries(mappings.flatMap(({ parameter, filter }) => {
    const entered = Object.hasOwn(values, filter) ? values[filter] : undefined;
    const value = entered ?? filters.find(({ name }) => name === filter)?.default_value ?? "";
    return value === "" ? [] : [[parameter, value]];
  }));

/** The days that the periods of filters mean on the cards. If they differ, because the connections have other time zones, there are none. */
export function periodsOf(cards: readonly Mapped[], periodsOn: (card: number) => Readonly<Record<string, PeriodDays>> | undefined): Readonly<Record<string, PeriodDays>> {
  const found = new Map<string, PeriodDays | undefined>();
  for (const [index, { mappings = [] }] of cards.entries()) {
    const periods = periodsOn(index) ?? {};
    for (const { parameter, filter } of mappings) {
      const days = Object.hasOwn(periods, parameter) ? periods[parameter] : undefined;
      if (days !== undefined) {
        const other = found.get(filter);
        found.set(filter, !found.has(filter) || (other?.start === days.start && other.end === days.end) ? days : undefined);
      }
    }
  }
  return Object.fromEntries([...found].flatMap(([filter, days]) => (days === undefined ? [] : [[filter, days]])));
}

function withFitting(card: EditedCard, filters: readonly Filter[]): EditedCard {
  const { mappings, question } = card;
  return mappings === undefined ? card : { ...card, mappings: mappings.filter((mapping) => parameterOf(mapping, question, filters) !== undefined) };
}

/** A new card without the mappings that do not fit its question as it is now, which can be newer than what this page knows. */
export async function fitted(api: ApiClient, card: EditedCard, filters: readonly Filter[]): Promise<EditedCard> {
  if (card.question === undefined || (card.mappings ?? []).length === 0) {
    return card;
  }
  return withFitting({ ...card, question: await api.request<Question>(`/api/questions/${card.question.id}`) }, filters);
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
      card.status !== "ready" ? [] : (card.question?.parameters ?? []).map((parameter) => ({
        key: targetKey(card.key, parameter.name),
        card,
        parameter,
        filter: card.mappings?.find((mapping) => mapping.parameter === parameter.name)?.filter,
      })));

/** The names of the cards that a filter does not fit any more, because their questions changed. */
export const outdatedCards = (filter: Filter, cards: readonly EditedCard[]): readonly string[] =>
  cards
    .filter(({ status, question, mappings = [] }) =>
      status === "ready" && mappings.some((mapping) => mapping.filter === filter.name && parameterOf(mapping, question, [filter]) === undefined))
    .map(nameOf);

/** A new filter for the first parameter that has none, and for all others that are alike. */
export function suggestFilter(filters: readonly Filter[], cards: readonly EditedCard[]): { filter: Filter; chosen: readonly string[] } {
  const free = targetsOn(cards).filter(({ filter }) => filter === undefined);
  const first = free.find(({ parameter }) => !filters.some(({ name }) => name === parameter.name))?.parameter;
  if (first === undefined) {
    return { filter: { name: "", label: "", type: free[0]?.parameter.type ?? "text", default_value: null }, chosen: [] };
  }
  const { name, label, type, default_value } = first;
  const alike = free.filter(({ parameter }) => parameter.name === name && parameter.type === type);
  return { filter: { name, label, type, default_value }, chosen: alike.map(({ key }) => key) };
}

export interface FilterState {
  filters: readonly DashboardFilter[];
  cards: readonly EditedCard[];
}

/** Changes the cards whose mappings change. */
const remap = (cards: readonly EditedCard[], next: (card: EditedCard, mappings: readonly FilterMapping[]) => readonly FilterMapping[]) =>
  cards.map((card) => {
    const mappings = card.mappings ?? [];
    const changed = card.status === "ready" && card.question !== undefined ? next(card, mappings) : mappings;
    return changed.length === mappings.length && changed.every((mapping, index) => mapping === mappings[index]) ? card : { ...card, mappings: changed };
  });

/** Adds a filter, or replaces the one named `before`. It then acts on the chosen parameters only. */
export function putFilter({ filters, cards }: FilterState, filter: Filter, chosen: ReadonlySet<string>, before?: string): FilterState {
  const id = filters.find(({ name }) => name === before)?.id;
  const next = { ...filter, ...(id === undefined ? {} : { id }), locked: false };
  return {
    filters: before === undefined ? [...filters, next] : filters.map((other) => (other.name === before ? next : other)),
    cards: remap(cards, (card, mappings) => {
      const isChosen = (parameter: string) => chosen.has(targetKey(card.key, parameter));
      const names = (card.question?.parameters ?? []).map(({ name }) => name);
      const kept = mappings.filter((mapping) => mapping.filter !== before && !isChosen(mapping.parameter));
      return [...kept, ...names.filter(isChosen).map((parameter) => ({ parameter, filter: filter.name }))]
        // As the server sorts them, so that no change is no change.
        .sort((a, b) => (a.parameter < b.parameter ? -1 : 1));
    }),
  };
}

export const removeFilter = ({ filters, cards }: FilterState, name: string): FilterState => ({
  filters: filters.filter((filter) => filter.name !== name),
  cards: remap(cards, (_, mappings) => mappings.filter(({ filter }) => filter !== name)),
});
