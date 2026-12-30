import { optionsOf } from "./choices";
import { useBuilding } from "./context";
import type { Field } from "./definition";
import { columnGroups, fieldKey } from "./fields";
import { fieldName } from "./words";

/** The columns and formulas that a question about how values spread can be of, as options of a list. */
export function useFieldOptions() {
  const { definition, tables, choices } = useBuilding();
  const hasJoins = definition.joins.length > 0;
  const has = (field: Field) => optionsOf(choices, tables, field);
  const optionsFor = (chosen: Field | undefined, accepts: (field: Field) => boolean) => {
    const found = columnGroups(definition, tables, accepts).flatMap(({ label, options }) =>
      options.map((option) => ({
        value: option.key,
        label: hasJoins && label !== "Formulas" ? `${label}.${option.label}` : option.label,
      })),
    );
    // One that is gone, or a value inside of JSON, stays visible, so that it can be replaced.
    return chosen === undefined ||
      (chosen.json_path.length === 0 && found.some(({ value }) => value === fieldKey(chosen)))
      ? found
      : [{ value: "present", label: fieldName(chosen, definition) }, ...found];
  };
  return {
    has,
    optionsFor,
    /** Those with amounts. */
    numbers: (chosen: Field) =>
      optionsFor(
        chosen,
        (field) =>
          (field.formula !== "" || tables.category(field) === "number") &&
          has(field)?.aggregates.some(({ aggregate }) => aggregate === "sum") === true,
      ),
    keyIn: (chosen: Field, options: readonly { value: string }[]) =>
      options[0]?.value === "present" ? "present" : fieldKey(chosen),
  };
}
