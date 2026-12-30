import type { ParameterDeclaration, ParameterInput } from "./parameters";
import { describeDays, describePeriod, type PeriodDays } from "./periods";
import { readList } from "./several";

/** A value as people read it. */
export function describeValue(
  { type, multiple }: Pick<ParameterDeclaration, "type" | "multiple">,
  value: string,
): string {
  if (multiple === true) {
    return readList(value).join(", ");
  }
  switch (type) {
    case "period":
      return describePeriod(value);
    case "boolean":
      return value === "true" ? "True" : value === "false" ? "False" : value;
    case "timestamp":
      return value.replace("T", " ");
    default:
      return value;
  }
}

/** Says below each period which days its word meant for the answer on the screen. */
export function hintsFor(
  declarations: readonly Pick<ParameterDeclaration, "name" | "defaultValue">[],
  values: ParameterInput,
  periods: Readonly<Record<string, PeriodDays>> = {},
): Readonly<Record<string, string>> {
  return Object.fromEntries(
    declarations.flatMap(({ name, defaultValue }) => {
      const entered = Object.hasOwn(values, name) ? (values[name] ?? "") : "";
      const value = entered === "" ? (defaultValue ?? "") : entered;
      const days = Object.hasOwn(periods, name) ? describeDays(value, periods[name]) : undefined;
      return days === undefined ? [] : [[name, days]];
    }),
  );
}
