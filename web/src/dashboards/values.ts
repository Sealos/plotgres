import type { Asked } from "../runs/answer";

/** Whether two cards get the same values from the filters. */
export const sameValues = (a: Asked["values"] = {}, b: Asked["values"] = {}): boolean => {
  const names = Object.keys(a);
  return names.length === Object.keys(b).length && names.every((name) => Object.hasOwn(b, name) && a[name] === b[name]);
};
