/*
 * Several values of one parameter. While somebody edits them, they are one text like every other
 * value, so that forms, drafts and comparisons need to know nothing about them. Addresses and the
 * API have them as a list.
 */

/** What the API takes for a parameter. */
export type SentValue = string | readonly string[] | null;

/** The text of a list. That of an empty one is empty, as for every parameter without a value. */
export const writeList = (values: readonly string[]): string =>
  values.length === 0 ? "" : JSON.stringify([...new Set(values)]);

/** The values in a text. One that is no list is a single value, for example from an older draft. */
export function readList(text: string): readonly string[] {
  if (text === "") {
    return [];
  }
  if (text.startsWith("[")) {
    try {
      const values: unknown = JSON.parse(text);
      if (Array.isArray(values) && values.every((value) => typeof value === "string")) {
        return values;
      }
    } catch {
      // It only looks like a list.
    }
  }
  return [text];
}

/** What the API sent, as text. */
export const fromSentValue = (value: SentValue, multiple: boolean | undefined): string =>
  value === null
    ? ""
    : multiple === true
      ? writeList(typeof value === "string" ? [value] : value)
      : typeof value === "string"
        ? value
        : (value[0] ?? "");

/** The same the other way round. An empty text is no value. */
export const toSentValue = (text: string, multiple: boolean | undefined): SentValue =>
  text === "" ? null : multiple === true ? readList(text) : text;

export const sameSentValue = (a: SentValue | undefined, b: SentValue | undefined): boolean =>
  JSON.stringify(a) === JSON.stringify(b);

interface SentDefault {
  default_value: string | null;
  multiple?: boolean;
  default_values?: readonly string[];
}

interface KnownDefault {
  defaultValue: string | null;
  multiple?: boolean;
}

/** The default of a parameter or a filter, and whether it can have several values, from the form of the API. */
export const toSeveral = ({ default_value, multiple, default_values = [] }: SentDefault): KnownDefault =>
  multiple === true
    ? { defaultValue: default_values.length === 0 ? null : writeList(default_values), multiple }
    : { defaultValue: default_value };

export const fromSeveral = ({ defaultValue, multiple }: KnownDefault): SentDefault =>
  multiple !== true
    ? { default_value: defaultValue }
    : {
        default_value: null,
        multiple,
        ...(defaultValue === null || defaultValue === "" ? {} : { default_values: readList(defaultValue) }),
      };
