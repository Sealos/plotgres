import { labelOf, type ParameterDeclaration, type ParameterInput } from "../sql/parameters";

/**
 * What stands in the field of a filter without a value. Not "All": the question then does what it does without the filter, which
 * can be its own default.
 */
export const noFilter = "No filter";

/** A card that asks the database, and the names of the filters that act on it. */
export interface FilteredCard {
  key: string;
  name: string;
  filters: readonly string[];
}

/** The names of the cards that a filter changes, and of those that stay as they are. */
export interface Reach {
  filtered: readonly string[];
  others: readonly string[];
}

/** What each filter reaches of the cards on the screen, by its name. One that reaches all of them is left out, because then nobody has to know. */
export function reachOf(names: readonly string[], cards: readonly FilteredCard[]): Readonly<Record<string, Reach>> {
  return Object.fromEntries(names.flatMap((name) => {
    const [filtered, others] = [true, false].map((acts) => cards.filter(({ filters }) => filters.includes(name) === acts).map((card) => card.name)) as [string[], string[]];
    return others.length === 0 ? [] : [[name, { filtered, others }]];
  }));
}

/**
 * What to say on the cards that do not follow a filter while it has a value, by their keys. Also about one that acts only on
 * another tab, because paper and the full screen have its value at the top.
 */
export function describeUnfiltered(fields: readonly ParameterDeclaration[], values: ParameterInput, cards: readonly FilteredCard[]): ReadonlyMap<string, string> {
  const hasValue = ({ name, defaultValue }: ParameterDeclaration) => defaultValue !== null || (Object.hasOwn(values, name) && values[name] !== "");
  const active = fields.filter(hasValue);
  // Two can have the same label. Then the name in the address says which one is meant.
  const titleOf = (field: ParameterDeclaration) =>
    (fields.some((other) => other.name !== field.name && labelOf(other) === labelOf(field)) ? `${labelOf(field)} (${field.name})` : labelOf(field));
  return new Map(cards.flatMap(({ key, filters }) => {
    const missing = active.filter(({ name }) => !filters.includes(name)).map(titleOf);
    return missing.length === 0 ? [] : [[key, `Not filtered by ${missing.join(", ")}`] as const];
  }));
}
