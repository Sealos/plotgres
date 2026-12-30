/*
 * What is different between two versions, in words. Each kind of content has a table with an entry for each of its
 * settings, so the types refuse a new setting without words. One that the types do not know either is named as the
 * API names it: nothing changes without a trace.
 */

type Say<T, K extends keyof T> = (before: T[K], after: T[K], contents: { before: T; after: T }) => readonly string[];
export type Words<T> = { readonly [K in keyof Required<T>]: Say<T, K> };

/** What is left out in an answer of the API means the same as a value that is empty. */
const plain = (value: unknown): unknown =>
  value === undefined || value === "" || value === false || (Array.isArray(value) && value.length === 0) ? null : value;

/** As text, in which the order of the keys does not matter. */
const textOf = (value: unknown): string =>
  JSON.stringify(plain(value), (_, part: unknown) =>
    typeof part === "object" && part !== null && !Array.isArray(part)
      ? Object.fromEntries(
          Object.entries(part)
            .filter(([, each]) => plain(each) !== null)
            .sort(([a], [b]) => (a < b ? -1 : 1)),
        )
      : part,
  );

export const isSame = (a: unknown, b: unknown) => textOf(a) === textOf(b);

export function compare<T extends object>(words: Words<T>, before: T, after: T): readonly string[] {
  const keys = [...new Set([...Object.keys(words), ...Object.keys(before), ...Object.keys(after)])] as (keyof T &
    string)[];
  return keys.flatMap((key) => {
    if (isSame(before[key], after[key])) {
      return [];
    }
    const say = (words as Partial<Words<T>>)[key];
    return say === undefined
      ? [`Setting “${key.replaceAll("_", " ")}” changed`]
      : say(before[key], after[key], { before, after });
  });
}

const longest = 80;
export const quote = (text: string) => {
  const line = text.replace(/\s+/g, " ").trim();
  return `“${line.length > longest ? `${line.slice(0, longest)}…` : line}”`;
};

/** For a setting with a value that people read. `show` writes it, and an empty value is none. */
export const setting =
  (name: string, show: (value: never) => string = quote) =>
  (before: unknown, after: unknown): readonly string[] => {
    const [old, next] = [before, after].map((value) => (plain(value) === null ? undefined : show(value as never)));
    return [
      old === undefined
        ? `${name} set to ${next ?? "nothing"}`
        : next === undefined
          ? `${name} removed, which was ${old}`
          : `${name} changed from ${old} to ${next}`,
    ];
  };

/** For a text that is too long to repeat. */
export const longText =
  (name: string) =>
  (before: unknown, after: unknown): readonly string[] => [
    `${name} ${plain(before) === null ? "added" : plain(after) === null ? "removed" : "changed"}`,
  ];

/** For what is on or off. */
export const toggle =
  (name: string) =>
  (_: unknown, after: unknown): readonly string[] => [`${name} turned ${after === true ? "on" : "off"}`];

/** Lowers the first letter, for within a sentence. */
const within = (text: string) => text.charAt(0).toLowerCase() + text.slice(1);
export const about = (what: string, changes: readonly string[]) =>
  changes.map((change) => `${what}: ${within(change)}`);

/** For a list whose items have a key: what came, what went, what is different, and whether the order is another one. */
export function compareItems<Item>(
  before: readonly Item[],
  after: readonly Item[],
  {
    keyOf,
    nameOf,
    differences,
    order,
  }: {
    keyOf: (item: Item) => string;
    /** Begins a sentence. */
    nameOf: (item: Item, contents: "before" | "after") => string;
    differences: (before: Item, after: Item) => readonly string[];
    /** What to say if only the order changed, or undefined if it does not matter. */
    order?: string;
  },
): readonly string[] {
  const [old, next] = [before, after].map((items) => new Map(items.map((item) => [keyOf(item), item])));
  const said = [
    ...after.flatMap((item) => {
      const known = old?.get(keyOf(item));
      return known === undefined
        ? [`${nameOf(item, "after")} added`]
        : isSame(known, item)
          ? []
          : differences(known, item);
    }),
    ...before.filter((item) => next?.has(keyOf(item)) !== true).map((item) => `${nameOf(item, "before")} removed`),
  ];
  const stayed = (items: readonly Item[], others: ReadonlyMap<string, Item> | undefined) =>
    items.map(keyOf).filter((key) => others?.has(key) === true);
  return order !== undefined && !isSame(stayed(before, next), stayed(after, old)) ? [...said, order] : said;
}

export const tagWords = (before: readonly string[] = [], after: readonly string[] = []): readonly string[] =>
  compareItems(before, after, { keyOf: (tag) => tag, nameOf: (tag) => `Tag ${quote(tag)}`, differences: () => [] });

const typeNames: Record<string, string> = {
  text: "text",
  integer: "whole number",
  number: "number",
  boolean: "true or false",
  date: "date",
  timestamp: "date and time",
  uuid: "UUID",
  period: "period",
};
export const typeName = (type: string) => typeNames[type] ?? type;
