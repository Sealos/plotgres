import type { Asked } from "../runs/answer";
import { labelOf, type ParameterDeclaration, type ParameterInput } from "../sql/parameters";
import { fromSentValue, type SentValue } from "../sql/several";
import { describeValue } from "../sql/values";

/** What a filter is called among others. Two can have the same label: then the name in the address says which one is meant. */
export const nameAmong = (filters: readonly ParameterDeclaration[], filter: ParameterDeclaration): string =>
  filters.some((other) => other.name !== filter.name && labelOf(other) === labelOf(filter))
    ? `${labelOf(filter)} (${filter.name})`
    : labelOf(filter);

/** What the filters are set to, with their defaults, in one line. */
export const summaryOf = (filters: readonly ParameterDeclaration[], values: ParameterInput): string =>
  filters
    .flatMap((filter) => {
      const entered = Object.hasOwn(values, filter.name) ? (values[filter.name] ?? "") : "";
      const value = entered === "" ? (filter.defaultValue ?? "") : entered;
      return value === "" ? [] : [`${nameAmong(filters, filter)}: ${describeValue(filter, value)}`];
    })
    .join(" · ");

/** What the parameters of an answer were, in one line. */
export const summaryOfSent = (
  declarations: readonly ParameterDeclaration[],
  values: Readonly<Record<string, SentValue>> = {},
): string =>
  summaryOf(
    declarations.map((each) => ({ ...each, defaultValue: null })),
    Object.fromEntries(
      declarations.flatMap(({ name, multiple }) =>
        Object.hasOwn(values, name) ? [[name, fromSentValue(values[name] ?? null, multiple)]] : [],
      ),
    ),
  );

/** Whether two cards get the same values from the filters. */
export const sameValues = (a: Asked["values"] = {}, b: Asked["values"] = {}): boolean => {
  const names = Object.keys(a);
  return names.length === Object.keys(b).length && names.every((name) => Object.hasOwn(b, name) && a[name] === b[name]);
};
