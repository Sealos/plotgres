import type { ParameterDeclaration, ParameterInput } from "./parameters";
import { readList, type SentValue, toSentValue } from "./several";

/** A value to choose, with what people read instead of it. */
export interface Choice {
  value: string;
  label: string;
}

/** Where the values of a parameter can be chosen from, in the form of the API. */
export interface Choices {
  /** Empty if this person may not know it. */
  from: "values" | "column" | "question" | "";
  /** Whether every other value is refused. */
  only?: boolean;
  values?: readonly Choice[];
  /** The database of a column, for a filter. */
  connection_id?: string;
  schema?: string;
  table?: string;
  question_id?: string;
  value_column?: string;
  label_column?: string;
  /** The parameters or filters whose values narrow the list. `target` is the column or the parameter that has the value. */
  depends_on?: readonly { on: string; target?: string }[];
  hidden?: boolean;
  has_labels?: boolean;
}

export interface FoundChoices {
  choices: readonly Choice[];
  /** Those of the asked values that are in the list, with their labels. */
  selected: readonly Choice[];
  /** Whether there are more than these. */
  more: boolean;
}

export interface ListSearch {
  search: string;
  selected: readonly string[];
  /** Reads the list again, also if the server has it from a moment ago. */
  refresh: boolean;
}

/** Asks the server for the list of a parameter. `values` has those that the list depends on. */
export type LoadList = (name: string, search: ListSearch & { values: Readonly<Record<string, SentValue>> }, signal: AbortSignal) => Promise<FoundChoices>;

/** Where a field gets the values from which people choose. */
export interface ChoiceSource {
  /** Changes when the list becomes another one. */
  key: string;
  /** Whether labels can differ from values, so that chosen ones have to be looked up. */
  hasLabels: boolean;
  /** Whether nothing else can be entered. */
  only: boolean;
  load: (search: ListSearch, signal: AbortSignal) => Promise<FoundChoices>;
}

/** A list that is known here answers at once. */
function findIn(all: readonly Choice[], { search, selected }: ListSearch): FoundChoices {
  const named = all.map(({ value, label }) => ({ value, label: label === "" ? value : label }));
  const wanted = search.toLowerCase();
  return {
    choices: named.filter(({ value, label }) => value.toLowerCase().includes(wanted) || label.toLowerCase().includes(wanted)),
    selected: named.filter(({ value }) => selected.includes(value)),
    more: false,
  };
}

/** The source of the list of a parameter, with the values that the others have now. */
export function sourceFor(
  { name, choices }: ParameterDeclaration,
  all: readonly ParameterDeclaration[],
  values: ParameterInput,
  load: LoadList | undefined,
): ChoiceSource | undefined {
  if (choices === undefined) {
    return undefined;
  }
  const { from, only = false, values: known, depends_on: dependsOn = [] } = choices;
  if (from === "values" && known !== undefined) {
    return {
      key: JSON.stringify(known),
      hasLabels: known.some(({ value, label }) => label !== "" && label !== value),
      only,
      load: (search) => Promise.resolve(findIn(known, search)),
    };
  }
  if (load === undefined) {
    return undefined;
  }
  // One that is empty has its default, which the server knows.
  const others = Object.fromEntries(dependsOn.flatMap(({ on }) => {
    const text = Object.hasOwn(values, on) ? (values[on] ?? "") : "";
    return text === "" ? [] : [[on, toSentValue(text, all.find((other) => other.name === on)?.multiple)]];
  }));
  return {
    key: JSON.stringify([choices, others]),
    hasLabels: choices.has_labels === true || from === "question" || (choices.label_column ?? "") !== "",
    only,
    load: (search, signal) => load(name, { ...search, values: others }, signal),
  };
}

/** The parameters that have a value and whose lists depend on another one. */
export const dependentsOf = (name: string, all: readonly ParameterDeclaration[], values: ParameterInput): readonly ParameterDeclaration[] =>
  all.filter((other) => other.choices?.depends_on?.some(({ on }) => on === name) === true && Object.hasOwn(values, other.name) && values[other.name] !== "");

/** What is left of the values of a parameter in its list, and what is not in it any more. */
export async function stillOffered(source: ChoiceSource, text: string, multiple: boolean, signal: AbortSignal): Promise<{ kept: readonly string[]; gone: readonly string[] }> {
  const chosen = multiple ? readList(text) : [text];
  const { selected } = await source.load({ search: "", selected: chosen, refresh: false }, signal);
  const isThere = (value: string) => selected.some((choice) => choice.value === value);
  return { kept: chosen.filter(isThere), gone: chosen.filter((value) => !isThere(value)) };
}
