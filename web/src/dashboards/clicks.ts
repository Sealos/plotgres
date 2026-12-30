import type { CardClick, ClickValue, Filter } from "../api/types";
import type { ParameterInput } from "../sql/parameters";
import { readList, writeList } from "../sql/several";
import type { EditedCard } from "./cards";

/** What every card does to begin with. */
export const noClick: CardClick = { kind: "steps" };

/** What a click does while the dashboard is edited: what was chosen, or what is saved. */
export const clickOf = ({ newClick, click }: Pick<EditedCard, "newClick" | "click">): CardClick =>
  newClick ?? click ?? noClick;

/** As the server takes it, without what is only for reading. */
export function toSentClick({ kind, dashboard_id, question_id, values = [] }: CardClick): CardClick {
  return {
    kind,
    ...(dashboard_id === undefined ? {} : { dashboard_id }),
    ...(question_id === undefined ? {} : { question_id }),
    values: values.map(({ column, filter, filter_id, parameter, period }): ClickValue => ({
      column,
      ...(kind === "filter"
        ? { filter: filter ?? "" }
        : kind === "dashboard"
          ? { filter_id: filter_id ?? "" }
          : { parameter: parameter ?? "" }),
      ...(period === undefined ? {} : { period }),
    })),
  };
}

/** A card whose click sets a filter of the dashboard that gets another name, or goes if there is none. */
export function withFilterNamed(card: EditedCard, name: string, next: string | undefined): EditedCard {
  const click = clickOf(card);
  if (click.kind !== "filter" || name === next || click.values?.some(({ filter }) => filter === name) !== true) {
    return card;
  }
  const values = click.values.flatMap((value) =>
    value.filter !== name ? [value] : next === undefined ? [] : [{ ...value, filter: next }],
  );
  if (card.newClick === undefined && (next !== undefined || values.some(({ filter }) => filter === undefined))) {
    // The server knows a saved one by the identifier of its filter. It also keeps what this person cannot see, which could not be sent.
    return { ...card, click: { ...click, values } };
  }
  return { ...card, newClick: values.length === 0 ? noClick : { ...click, values } };
}

/**
 * The filters after a click: with its values, or without them if they had exactly these already. So the same click again
 * takes them out.
 */
export function withClicked(
  filters: readonly Pick<Filter, "name" | "multiple">[],
  values: ParameterInput,
  clicked: Readonly<Record<string, readonly string[]>>,
): { values: ParameterInput; did: "set" | "removed" } {
  const textOf = (name: string, all: readonly string[]) =>
    filters.find((filter) => filter.name === name)?.multiple === true ? writeList(all) : (all[0] ?? "");
  const sorted = (name: string, text: string) =>
    filters.find((filter) => filter.name === name)?.multiple === true ? [...readList(text)].sort().join("\n") : text;
  const next = Object.entries(clicked).map(([name, all]) => [name, textOf(name, all)] as const);
  const isSame = next.every(
    ([name, text]) => Object.hasOwn(values, name) && sorted(name, values[name] ?? "") === sorted(name, text),
  );
  return {
    values: { ...values, ...Object.fromEntries(next.map(([name, text]) => [name, isSame ? "" : text])) },
    did: isSame ? "removed" : "set",
  };
}
