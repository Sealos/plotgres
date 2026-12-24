import type { Asked } from "../runs/answer";
import { labelOf, type ParameterDeclaration, type ParameterInput } from "../sql/parameters";
import { describeValue } from "../sql/values";

/** What the filters are set to, with their defaults, in one line. */
export const summaryOf = (filters: readonly ParameterDeclaration[], values: ParameterInput): string =>
  filters.flatMap((filter) => {
    const entered = Object.hasOwn(values, filter.name) ? (values[filter.name] ?? "") : "";
    const value = entered === "" ? (filter.defaultValue ?? "") : entered;
    return value === "" ? [] : [`${labelOf(filter)}: ${describeValue(filter, value)}`];
  }).join(" · ");

/** Whether two cards get the same values from the filters. */
export const sameValues = (a: Asked["values"] = {}, b: Asked["values"] = {}): boolean => {
  const names = Object.keys(a);
  return names.length === Object.keys(b).length && names.every((name) => Object.hasOwn(b, name) && a[name] === b[name]);
};
