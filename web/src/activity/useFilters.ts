import { useSearchParams } from "react-router";

import type { SelectOption } from "../ui";

/** Filters in the address of the page, so that they survive a reload and can be sent to someone. */
export function useFilters() {
  const [params, setParams] = useSearchParams();
  return {
    get: (name: string) => params.get(name) ?? "",
    set: (name: string, value: string) => {
      setParams(
        (current) => {
          const next = new URLSearchParams(current);
          if (value === "") {
            next.delete(name);
          } else {
            next.set(name, value);
          }
          return next;
        },
        { replace: true, preventScrollReset: true },
      );
    },
  };
}

/** An address of the API with those parameters that have a value. */
export function withQuery(path: string, values: Record<string, string | undefined>): string {
  const query = new URLSearchParams(
    Object.entries(values).filter((pair): pair is [string, string] => pair[1] !== undefined && pair[1] !== ""),
  );
  return query.size === 0 ? path : `${path}?${query.toString()}`;
}

/** The options, with one more if the chosen one is not loaded yet or is gone. Otherwise it would look like another. */
export function withChosen(
  options: readonly SelectOption[] = [],
  chosen: string,
  label: string,
): readonly SelectOption[] {
  return chosen === "" || options.some(({ value }) => value === chosen)
    ? options
    : [...options, { value: chosen, label }];
}
