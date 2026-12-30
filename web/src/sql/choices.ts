import type { ParameterDeclaration, ParameterInput } from "./parameters";
import { type SentValue, toSentValue } from "./several";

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
  /** Those of which nobody knows, because the list is too long. */
  unchecked?: readonly string[];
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
export type LoadList = (
  name: string,
  search: ListSearch & { values: Readonly<Record<string, SentValue>> },
  signal: AbortSignal,
) => Promise<FoundChoices>;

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
    choices: named
      .filter(({ value, label }) => value.toLowerCase().includes(wanted) || label.toLowerCase().includes(wanted))
      .sort((a, b) => (search === "" ? 0 : distance(a, search) - distance(b, search))),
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
  const others = Object.fromEntries(
    dependsOn.flatMap(({ on }) => {
      const text = Object.hasOwn(values, on) ? (values[on] ?? "") : "";
      return text === "" ? [] : [[on, toSentValue(text, all.find((other) => other.name === on)?.multiple)]];
    }),
  );
  return {
    key: JSON.stringify([choices, others]),
    hasLabels: choices.has_labels === true || from === "question" || (choices.label_column ?? "") !== "",
    only,
    load: (search, signal) => load(name, { ...search, values: others }, signal),
  };
}

/** The parameters whose lists depend on these, directly or through others. Each one comes after those that it depends on. */
export function dependentsInOrder(
  names: readonly string[],
  all: readonly ParameterDeclaration[],
): readonly ParameterDeclaration[] {
  const found: ParameterDeclaration[] = [];
  const seen = new Set<ParameterDeclaration>();
  const visit = (name: string) => {
    for (const other of all) {
      if (!seen.has(other) && other.choices?.depends_on?.some(({ on }) => on === name) === true) {
        seen.add(other);
        visit(other.name);
        found.unshift(other);
      }
    }
  };
  // From the last one, because each of them puts what it finds before the rest.
  [...names].reverse().forEach(visit);
  return found;
}

/** Which of these values a list has, which it does not have, and of which that cannot be known. */
export async function stillOffered(source: ChoiceSource, values: readonly string[], signal: AbortSignal) {
  const { selected, unchecked = [] } = await source.load({ search: "", selected: values, refresh: false }, signal);
  const isThere = (value: string) => selected.some((choice) => choice.value === value);
  return { gone: values.filter((value) => !isThere(value) && !unchecked.includes(value)), unchecked };
}

/**
 * How far a choice is from what somebody typed: 0 for the value itself, 1 for its label, 2 for either of them in
 * another case, and otherwise 3. The server sorts in the same way, see internal/runs/choices.go.
 */
export function distance({ value, label }: Choice, typed: string): number {
  if (value === typed) {
    return 0;
  }
  if (label === typed) {
    return 1;
  }
  const wanted = typed.toLowerCase();
  return value.toLowerCase() === wanted || label.toLowerCase() === wanted ? 2 : 3;
}
