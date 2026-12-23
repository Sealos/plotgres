import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";

import { dependentsInOrder, type LoadList, sourceFor, stillOffered } from "../sql/choices";
import { isChosen, type ParameterDeclaration, type ParameterInput, problemWith } from "../sql/parameters";
import { readList, writeList } from "../sql/several";

interface Dependents {
  parameters: readonly ParameterDeclaration[];
  values: ParameterInput;
  onChange: (values: ParameterInput) => void;
  /** Gets the values once one of them counts, and once the lists that depend on it were asked. */
  onCount?: ((values: ParameterInput) => void) | undefined;
  onSubmit: (values: ParameterInput) => void;
  loadList: LoadList | undefined;
  /** Another number means that the values were put back from outside, also if they look the same. */
  round?: number | undefined;
}

type Notes = Readonly<Record<string, string>>;

/** How long a list may take until the values count without it, in milliseconds. */
const patience = 10_000;
/** When a note says that somebody has to wait. */
const noticeable = 500;

const without = (all: Notes, names: readonly string[]): Notes => Object.fromEntries(Object.entries(all).filter(([name]) => !names.includes(name)));

const listed = (values: readonly string[]) => values.slice(0, 3).join(", ") + (values.length > 3 ? ` and ${String(values.length - 3)} more` : "");

const sameInput = (a: ParameterInput, b: ParameterInput) =>
  [...new Set([...Object.keys(a), ...Object.keys(b)])].every((name) => (a[name] ?? "") === (b[name] ?? ""));

/**
 * Lets a value count once it is chosen, or typed and then left or submitted: half a word is none. The lists
 * that depend on it are asked first, and what they do not have any more is taken away, because a city of
 * another country would find nothing. A note says so. Then everything counts together, once.
 */
export function useDependents(props: Dependents) {
  const { values, round } = props;
  const [notes, setNotes] = useState<Notes>({});
  /** The fields in which somebody types, with the values that count until they are done. */
  const [typing, setTyping] = useState<ParameterInput>({});
  const latest = useRef({ ...props, typing });
  useLayoutEffect(() => { latest.current = { ...props, typing }; });
  const check = useRef<{ controller: AbortController; changed: readonly string[]; chosen: ParameterInput; submits: boolean }>(undefined);

  const stop = useCallback(() => {
    check.current?.controller.abort();
    check.current = undefined;
  }, []);
  useEffect(() => stop, [stop]);

  // Values that this did not set come from outside, such as from the Back button. They stay as they are.
  const own = useRef(values);
  const knownRound = useRef(round);
  useLayoutEffect(() => {
    if (sameInput(own.current, values) && knownRound.current === round) {
      return;
    }
    own.current = values;
    knownRound.current = round;
    stop();
    latest.current.typing = {};
    setTyping({});
    setNotes({});
  }, [values, round, stop]);

  const tell = (next: ParameterInput) => {
    own.current = next;
    latest.current.values = next;
    latest.current.onChange(next);
  };
  const type = (next: ParameterInput) => {
    latest.current.typing = next;
    setTyping(next);
  };
  const counted = (): ParameterInput => ({ ...latest.current.values, ...latest.current.typing });
  const finish = (submits: boolean) => {
    check.current = undefined;
    (submits ? latest.current.onSubmit : latest.current.onCount)?.(counted());
  };

  /** `chosen` has the value that one had before somebody chose another one. */
  const count = (names: readonly string[], submits: boolean, chosen: ParameterInput = {}) => {
    const { parameters, loadList } = latest.current;
    const before = check.current;
    stop();
    type(without(latest.current.typing, names));
    // What cannot be used is not asked about. The answer to it is a message at its field.
    const usable = names.filter((name) => {
      const parameter = parameters.find((other) => other.name === name);
      return parameter !== undefined && problemWith(parameter, latest.current.values[name] ?? "") === undefined;
    });
    const changed = [...new Set([...(before?.changed ?? []), ...usable])];
    const willSubmit = submits || before?.submits === true;
    // Who chooses a city after the country knows what they do, also if the list did not answer yet.
    const later = dependentsInOrder(usable, parameters).map(({ name }) => name);
    // So only what they had before is checked.
    const chosenSince = { ...chosen, ...without(before?.chosen ?? {}, later) };
    const dependents = dependentsInOrder(changed, parameters);
    const valueOf = (all: ParameterInput, { name }: ParameterDeclaration) => (Object.hasOwn(all, name) ? (all[name] ?? "") : "");
    if (loadList === undefined || !dependents.some((each) => valueOf(counted(), each) !== "" || each.defaultValue !== null)) {
      finish(willSubmit);
      return;
    }

    const controller = new AbortController();
    const { signal } = controller;
    check.current = { controller, changed, chosen: chosenSince, submits: willSubmit };
    const settle = async () => {
      let next = counted();
      const gone: Record<string, string> = {};
      const said: Record<string, string> = {};
      const moved = new Set(changed);
      for (const dependent of dependents) {
        const { name, multiple = false, defaultValue } = dependent;
        const source = sourceFor(dependent, parameters, next, loadList);
        const text = valueOf(next, dependent);
        const read = (value: string | null) => (value === null || value === "" ? [] : multiple ? readList(value) : [value]);
        const [chosen, usual] = [read(text), read(defaultValue)];
        const old = Object.hasOwn(chosenSince, name) ? chosen.filter((value) => read(chosenSince[name] ?? "").includes(value)) : chosen;
        const asked = [...new Set([...old, ...usual])];
        if (source === undefined || asked.length === 0 || dependent.choices?.depends_on?.some(({ on }) => moved.has(on)) !== true) {
          continue;
        }
        const waiting = setTimeout(() => { setNotes((all) => ({ ...all, [name]: "Checking whether the list still has it." })); }, noticeable);
        const slow = new AbortController();
        const limit = setTimeout(() => { slow.abort(); }, patience);
        try {
          const found = await stillOffered(source, asked, AbortSignal.any([signal, slow.signal]));
          if (signal.aborted) {
            return;
          }
          const missing = old.filter((value) => found.gone.includes(value));
          const unknown = old.filter((value) => found.unchecked.includes(value));
          const kept = chosen.filter((value) => !missing.includes(value));
          // Without a value of its own, it has its default.
          const lost = kept.length === 0 ? usual.filter((value) => found.gone.includes(value)) : [];
          const parts = [
            missing.length === 0 ? "" : `Taken away, because the list does not have it any more: ${listed(missing)}.`,
            // The answer can be about much more than before.
            missing.length === 0 || kept.length > 0 ? "" : defaultValue === null ? "It has no value now." : "It has its default now.",
            lost.length === 0 ? "" : `The list does not have the default for this choice: ${listed(lost)}.`,
            unknown.length === 0 ? "" : `The list is too long to check whether it still has ${listed(unknown)}.`,
          ].filter((part) => part !== "");
          if (parts.length > 0) {
            said[name] = parts.join(" ");
          }
          if (missing.length > 0) {
            gone[name] = kept.length === 0 ? "" : multiple ? writeList(kept) : (kept[0] ?? "");
            next = { ...next, [name]: gone[name] };
            moved.add(name);
          }
        } catch {
          if (signal.aborted) {
            return;
          }
          if (old.length > 0) {
            said[name] = `It could not be checked whether the list still has ${listed(old)}.`;
          }
        } finally {
          clearTimeout(waiting);
          clearTimeout(limit);
        }
      }
      // Now, so that whoever runs with these values has them.
      flushSync(() => {
        setNotes((all) => ({ ...without(all, dependents.map(({ name }) => name)), ...said }));
        if (Object.keys(gone).length > 0) {
          tell({ ...latest.current.values, ...gone });
        }
      });
      finish(willSubmit);
    };
    void settle();
  };

  /** Ends the typing. A field that has its old text again did not change. */
  const typed = () => {
    const { typing: before, values: now } = latest.current;
    const names = Object.keys(before).filter((name) => before[name] !== (now[name] ?? ""));
    type(Object.fromEntries(names.map((name) => [name, before[name] ?? ""])));
    return names;
  };

  return {
    notes,
    /** The values that count, for the lists that depend on them. */
    counting: { ...values, ...typing },
    change: (parameter: ParameterDeclaration, value: string) => {
      const { name } = parameter;
      const before = latest.current.values[name] ?? "";
      setNotes((all) => without(all, [name]));
      tell({ ...latest.current.values, [name]: value });
      if (isChosen(parameter)) {
        count([name], false, { [name]: before });
      } else if (!Object.hasOwn(latest.current.typing, name)) {
        type({ ...latest.current.typing, [name]: before });
      }
    },
    /** Somebody left a field. */
    leave: () => {
      const names = typed();
      if (names.length > 0) {
        count(names, false);
      }
    },
    submit: () => { count(typed(), true); },
  };
}
