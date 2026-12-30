import {
  type ClipboardEvent,
  type KeyboardEvent,
  type ReactNode,
  use,
  useCallback,
  useEffect,
  useEffectEvent,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";

import { isAborted } from "../api/errors";
import { describeError } from "../api/failures";
import { type Choice, type ChoiceSource, distance, type FoundChoices } from "../sql/choices";
import { type ParameterType, problemWithValue } from "../sql/parameters";
import { fromSentValue, readList } from "../sql/several";
import { Button, cx, Icon } from "../ui";
import { Field } from "../ui/fields";
import styles from "./ListField.module.css";
import popoverStyles from "./PeriodField.module.css";
import { type Settled, SettlingContext } from "./settlingContext";

interface ListFieldProps {
  name: string;
  label: string;
  type: ParameterType;
  value: string;
  multiple: boolean;
  /** Without it, values are only typed. */
  source?: ChoiceSource | undefined;
  fallback?: string | null;
  optional?: boolean;
  error?: string | undefined;
  hint?: ReactNode;
  /** What stands there without a value. */
  empty?: string | undefined;
  onChange: (value: string) => void;
}

const valuesIn = (text: string, multiple: boolean) => (multiple ? readList(text) : text === "" ? [] : [text]);

/** How long somebody has to pause before the server is asked, in milliseconds. */
const pause = 200;

/**
 * One value or several, chosen from a list or typed. It shows what is chosen, and opens a search
 * with a list. Several values count when that closes, so that each one does not start a query.
 */
export function ListField({
  name,
  label,
  type,
  value,
  multiple,
  source,
  fallback = null,
  optional = false,
  error,
  hint,
  empty = "No value",
  onChange,
}: ListFieldProps) {
  const id = useId();
  const [open, setOpen] = useState(false);
  /** How often the list was opened. */
  const [round, setRound] = useState(0);
  const popover = useRef<HTMLDivElement>(null);
  const draft = useRef<string>(undefined);
  const usual = valuesIn(fallback ?? "", multiple);
  const chosen = value === "" ? usual : valuesIn(value, multiple);
  const { labels, unchecked } = useLabels(source, chosen, usual);
  const shown = chosen.map((each) => labels.get(each) ?? each);
  const text =
    shown.length === 0
      ? empty
      : shown.length > 3
        ? `${shown.slice(0, 2).join(", ")} +${String(shown.length - 2)}`
        : shown.join(", ");
  // What is typed can be taken over after the list was asked, and then something else can have changed.
  const about = `${String(round)} ${source?.key ?? ""}`;
  const latest = useRef({ value, onChange, about });
  useLayoutEffect(() => {
    latest.current = { value, onChange, about };
  });
  useEffect(
    () => () => {
      latest.current = { ...latest.current, about: "" };
    },
    [],
  ); // It is gone.
  /** Tells what was chosen, once. */
  const commit = () => {
    const next = draft.current;
    draft.current = undefined;
    if (next !== undefined && next !== latest.current.value) {
      latest.current.onChange(next);
    }
  };
  const close = () => {
    commit(); // Not only when the browser says that it is closed, which it does later.
    popover.current?.togglePopover(false);
  };
  return (
    <Field
      name={name}
      label={label}
      optional={optional}
      error={error}
      hint={
        unchecked.length === 0 ? (
          hint
        ) : (
          <>
            {`It could not be checked whether the list has ${unchecked.slice(0, 3).join(", ")}${unchecked.length > 3 ? " and others" : ""}. `}
            {hint}
          </>
        )
      }
    >
      {({ className, "aria-invalid": isInvalid, ...control }) => (
        <>
          <button
            {...control}
            type="button"
            // The label alone would hide the value from screen readers.
            aria-label={`${label}: ${text}`}
            title={shown.length > 1 ? shown.slice(0, 30).join(", ") : undefined}
            data-invalid={isInvalid}
            data-empty={value === "" || undefined}
            popoverTarget={id}
            aria-haspopup="dialog"
            aria-expanded={open}
            className={cx(className, popoverStyles.value)}
            style={{ anchorName: `--list-${id}` }}
          >
            <span>{text}</span>
            <Icon name="chevron-down" />
          </button>
          <div
            ref={popover}
            id={id}
            popover="auto"
            role="dialog"
            aria-label={label}
            className={cx(popoverStyles.popover, open && styles.panel)}
            style={{ positionAnchor: `--list-${id}` }}
            // Before a click outside does something, such as running with these values.
            onBeforeToggle={(event) => {
              if (event.newState === "closed") {
                commit();
              }
            }}
            onToggle={(event) => {
              const isOpen = event.newState === "open";
              setOpen(isOpen);
              if (isOpen) {
                setRound((before) => before + 1);
              } else {
                commit();
              }
            }}
          >
            {/* It starts anew each time. */}
            {open && (
              <Panel
                key={source?.key}
                label={label}
                type={type}
                chosen={chosen}
                multiple={multiple}
                source={source}
                labels={labels}
                clear={value === "" ? undefined : fallback === null ? "Clear the value" : "Use the default"}
                onChange={(next, done) => {
                  draft.current = next === undefined ? "" : fromSentValue(next, multiple);
                  if (done) {
                    close();
                  }
                }}
                isStill={() => latest.current.about === about}
                onClose={close}
              />
            )}
          </div>
        </>
      )}
    </Field>
  );
}

/**
 * The labels of the chosen values, as far as they are known, and those that a list which allows no others may not have.
 * The default always works, so it is not checked: somebody who may not see the list would read about it at each visit.
 */
function useLabels(
  source: ChoiceSource | undefined,
  values: readonly string[],
  usual: readonly string[],
): { labels: ReadonlyMap<string, string>; unchecked: readonly string[] } {
  const [found, setFound] = useState<{
    about: string;
    labels: ReadonlyMap<string, string>;
    unchecked: readonly string[];
  }>();
  const doubtful = source?.only === true ? values.filter((value) => !usual.includes(value)) : [];
  const wanted = JSON.stringify(source?.hasLabels === true ? values : doubtful);
  const current = useRef(source);
  useEffect(() => {
    current.current = source;
  });
  const key = source?.key ?? "";
  useEffect(() => {
    if (wanted === "[]") {
      return;
    }
    const controller = new AbortController();
    current.current?.load({ search: "", selected: readList(wanted), refresh: false }, controller.signal).then(
      ({ selected, unchecked = [] }) => {
        setFound({ about: key, labels: new Map(selected.map((choice) => [choice.value, choice.label])), unchecked });
      },
      () => {
        // Then the values are shown themselves.
        if (!controller.signal.aborted) {
          setFound({ about: key, labels: new Map(), unchecked: readList(wanted) });
        }
      },
    );
    return () => {
      controller.abort();
    };
  }, [key, wanted]);
  const known = found?.about === key ? found : undefined;
  return {
    labels: known?.labels ?? new Map(),
    unchecked: (known?.unchecked ?? []).filter((value) => doubtful.includes(value)),
  };
}

interface PanelProps {
  label: string;
  type: ParameterType;
  chosen: readonly string[];
  multiple: boolean;
  source: ChoiceSource | undefined;
  labels: ReadonlyMap<string, string>;
  /** What the button says that takes away the value. */
  clear: string | undefined;
  /** Gets undefined for no value. `done` is whether the choice is complete. */
  onChange: (values: readonly string[] | undefined, done: boolean) => void;
  /** Whether the field still is about the same, and its list was not opened again. */
  isStill: () => boolean;
  onClose: () => void;
}

/** What pasted text has several of. A comma can be a part of a text, but not of a number or a date. */
const separators = (type: ParameterType) => (type === "text" ? /[\n\r\t]+/ : /[\n\r\t,;]+/);

type Option = Choice & { isNew?: boolean };

/** What the list has of a search, with what is most like it first. A long list shows only its beginning, so the exact value is looked up besides. */
const matches = (found: FoundChoices | undefined, typed: string): readonly Choice[] =>
  [
    ...(found?.selected ?? []).filter(
      ({ value }) => value === typed && found?.choices.some((choice) => choice.value === value) !== true,
    ),
    ...(found?.choices ?? []),
  ].sort((a, b) => distance(a, typed) - distance(b, typed));

/** What can be chosen after somebody typed something. Enter, and the keys that run, take the first one. */
function optionsFor(
  typed: string,
  type: ParameterType,
  only: boolean,
  found: FoundChoices | undefined,
): readonly Option[] {
  const all = matches(found, typed);
  const isOther =
    problemWithValue(type, typed) === undefined &&
    !all.some(({ value }) => value === typed) &&
    (!only || found?.unchecked?.includes(typed) === true);
  if (!isOther) {
    return all;
  }
  const other = { value: typed, label: typed, isNew: true };
  const begins = (text: string) => text.toLowerCase().startsWith(typed.toLowerCase());
  // What only has it inside is something else: whoever types York does not mean New York. A whole number or a date is
  // complete, and hardly the beginning of another one, but it can be that of a name.
  const isMeant = ({ value, label }: Choice) =>
    (label !== value || type === "text") && (begins(label) || (type === "text" && begins(value)));
  return [...all.filter(isMeant), other, ...all.filter((choice) => !isMeant(choice))];
}

/** How long the keys that run wait for the list, in milliseconds. */
const patience = 10_000;

function Panel({
  label,
  type,
  chosen: chosenBefore,
  multiple,
  source,
  labels,
  clear,
  onChange,
  isStill,
  onClose,
}: PanelProps) {
  const id = useId();
  const field = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState("");
  const [chosen, setChosen] = useState(chosenBefore);
  const [activeKey, setActiveKey] = useState<string>();
  /** A new list sorts the chosen ones to its beginning. Those chosen since stay where they are. */
  const [first] = useState(chosenBefore);
  const typed = query.trim();
  const only = source?.only === true;
  const isValue = typed !== "" && problemWithValue(type, typed) === undefined;
  const { found, loading, problem, refresh } = useFound(source, typed, isValue);
  useEffect(() => {
    field.current?.focus();
  }, []);

  const wrong = typed === "" || only ? undefined : problemWithValue(type, typed);
  const choices = typed === "" ? (found?.choices ?? []) : matches(found, typed);
  const nameOf = (value: string) =>
    choices.find((choice) => choice.value === value)?.label ?? labels.get(value) ?? value;
  const isInFound = (value: string) => choices.some((choice) => choice.value === value);
  // Also those that the shown part of the list does not have, so that each of them can be taken away.
  const kept = typed === "" && multiple ? [...new Set([...first, ...chosen.filter((value) => !isInFound(value))])] : [];
  const options: readonly Option[] =
    typed === ""
      ? [
          ...kept.map((value) => ({ value, label: nameOf(value) })),
          ...choices.filter(({ value }) => !kept.includes(value)),
        ]
      : optionsFor(typed, type, only, found).filter(({ isNew }) => isNew !== true || !loading);
  const moved = options.findIndex(({ value }) => value === activeKey);
  const activeIndex = moved < 0 ? 0 : moved;
  const active = options[activeIndex];
  const optionId = (index: number) => `${id}-${String(index)}`;

  const change = (next: readonly string[]) => {
    setChosen(next);
    onChange(next.length === 0 ? undefined : next, false);
  };
  /** Whether the arrows moved to the active one, so that it is more than the first. */
  const isPointed = useRef(false);
  const choose = (value: string) => {
    isPointed.current = false;
    if (!multiple) {
      onChange([value], true);
      return;
    }
    change(chosen.includes(value) ? chosen.filter((other) => other !== value) : [...chosen, value]);
    if (typed !== "") {
      setQuery("");
      setActiveKey(value);
    }
  };
  /** Whether Enter was pressed before the answer was there. */
  const waits = useRef(false);
  const chooseActive = useEffectEvent(() => {
    if (active !== undefined) {
      choose(active.value);
    }
  });
  useEffect(() => {
    if (waits.current && !loading) {
      waits.current = false;
      chooseActive();
    }
  }, [loading]);
  const moveTo = (index: number) => {
    const next = options[(index + options.length) % options.length];
    if (next !== undefined) {
      isPointed.current = true;
      setActiveKey(next.value);
      document.getElementById(optionId(options.indexOf(next)))?.scrollIntoView({ block: "nearest" });
    }
  };
  /** The list that is asked for what was typed, before it is taken over. */
  const taking = useRef<{ controller: AbortController; done: Promise<Settled | undefined> }>(undefined);
  const chosenNow = useRef(chosen);
  useLayoutEffect(() => {
    chosenNow.current = chosen;
  });
  /**
   * Takes over what Enter would choose, and closes. What is chosen already stays, because whoever runs something wants
   * what is on the screen. This also works when the list was closed meanwhile, as by a press on Run.
   */
  const take = (): Settled | undefined | Promise<Settled | undefined> => {
    waits.current = false;
    const accept = (option: Option | undefined): Settled | undefined => {
      if (option === undefined) {
        return { problem: wrong === undefined ? `“${typed}” is not in the list of ${label}.` : `${label}: ${wrong}` };
      }
      const before = chosenNow.current;
      flushSync(() => {
        onChange(!multiple ? [option.value] : before.includes(option.value) ? before : [...before, option.value], true);
      });
      return undefined;
    };
    if (typed === "" && !isPointed.current) {
      flushSync(onClose);
      return undefined;
    }
    if (typed === "" || !loading || source === undefined) {
      return accept(active);
    }
    const [first] = choices; // Of the search before. Nothing can be more exact than the value itself.
    if (first?.value === typed) {
      return accept(first);
    }
    if (taking.current === undefined) {
      const controller = new AbortController();
      const done = source
        .load(
          { search: typed, selected: isValue && only ? [typed] : [], refresh: false },
          AbortSignal.any([controller.signal, AbortSignal.timeout(patience)]),
        )
        .then(
          (answer) =>
            controller.signal.aborted || !isStill()
              ? { isDropped: true }
              : accept(optionsFor(typed, type, only, answer)[0]),
          () => {
            if (controller.signal.aborted || !isStill()) {
              return { isDropped: true };
            }
            // Without its list, a field that takes other values has what was typed.
            const [other] = optionsFor(typed, type, only, undefined);
            return other === undefined
              ? { problem: `the list of ${label} could not be loaded, so “${typed}” was not taken over.` }
              : accept(other);
          },
        )
        .finally(() => {
          taking.current = undefined;
        });
      taking.current = { controller, done };
    }
    return taking.current.done;
  };
  const settling = use(SettlingContext);
  const latestTake = useRef(take);
  useLayoutEffect(() => {
    latestTake.current = take;
  });
  useEffect(() => settling?.addField(() => latestTake.current()), [settling]);

  const onKeyDown = (event: KeyboardEvent) => {
    if ((event.ctrlKey || event.metaKey) && (event.key === "Enter" || event.key === "s")) {
      void take(); // Then the key goes on to what it runs or saves.
      return;
    }
    if (event.key === "Escape") {
      taking.current?.controller.abort();
    }
    if (event.key === "ArrowDown") {
      moveTo(activeIndex + 1);
    } else if (event.key === "ArrowUp") {
      moveTo(activeIndex - 1);
    } else if (event.key === "PageDown") {
      moveTo(Math.min(activeIndex + 8, options.length - 1));
    } else if (event.key === "PageUp") {
      moveTo(Math.max(activeIndex - 8, 0));
    } else if (event.key === "Enter") {
      // It would submit the form around it.
      if (loading && typed !== "") {
        waits.current = true; // Until the answer is there, the list has what fits the search before.
      } else if (active !== undefined) {
        choose(active.value);
      }
    } else if (event.key === "Backspace" && query === "" && multiple && chosen.length > 0) {
      change(chosen.slice(0, -1));
    } else {
      return;
    }
    event.preventDefault();
  };
  const onPaste = (event: ClipboardEvent) => {
    const values = event.clipboardData
      .getData("text")
      .split(separators(type))
      .map((each) => each.trim())
      .filter((each) => each !== "");
    if (
      multiple &&
      source?.only !== true &&
      values.length > 1 &&
      values.every((each) => problemWithValue(type, each) === undefined)
    ) {
      event.preventDefault();
      change([...new Set([...chosen, ...values])]);
    }
  };

  const prompt = source === undefined ? "Type a value" : source.only ? "Search" : "Search or type a value";
  const note =
    problem ??
    wrong ??
    (loading
      ? "Loading"
      : found?.more === true && choices.length > 0
        ? `The first ${String(choices.length)} values. Search to find others.`
        : source !== undefined && choices.length === 0
          ? typed === ""
            ? "The list is empty."
            : found?.more === true
              ? "The list is too long to search all of it."
              : "Nothing in the list matches."
          : source === undefined && multiple && options.length === 0
            ? "Enter adds a value. You can paste several, one on each line."
            : "");
  return (
    <>
      <div className={styles.search}>
        <Icon name="search" />
        <input
          ref={field}
          type="text"
          role="combobox"
          aria-label={`${prompt} for ${label}`}
          aria-expanded={options.length > 0}
          aria-controls={`${id}-list`}
          aria-autocomplete="list"
          aria-activedescendant={active && optionId(activeIndex)}
          aria-describedby={`${id}-note`}
          placeholder={prompt}
          autoComplete="off"
          spellCheck={false}
          value={query}
          onChange={(event) => {
            setQuery(event.target.value);
            setActiveKey(undefined);
            waits.current = isPointed.current = false;
            taking.current?.controller.abort();
          }}
          onKeyDown={onKeyDown}
          onPaste={onPaste}
        />
      </div>
      <div
        id={`${id}-list`}
        role="listbox"
        aria-label={label}
        aria-multiselectable={multiple || undefined}
        aria-busy={loading}
        className={styles.list}
        // The focus stays in the search.
        onMouseDown={(event) => {
          event.preventDefault();
        }}
      >
        {options.map(({ value, label: name, isNew }, index) => (
          <div
            key={`${String(isNew)} ${value}`}
            id={optionId(index)}
            role="option"
            aria-selected={chosen.includes(value)}
            className={cx(styles.option, index === activeIndex && styles.active)}
            onClick={() => {
              setActiveKey(value);
              choose(value);
            }}
          >
            <span className={styles.slot}>{chosen.includes(value) && <Icon name="check" />}</span>
            <span className={styles.name} title={name}>
              {isNew === true ? `${multiple ? "Add" : "Use"} “${name}”` : name === "" ? "(empty text)" : name}
            </span>
            {name !== value && <span className={styles.detail}>{value}</span>}
          </div>
        ))}
      </div>
      <p
        id={`${id}-note`}
        role="status"
        className={styles.note}
        data-problem={problem !== undefined || wrong !== undefined || undefined}
      >
        {note}
      </p>
      {(clear !== undefined || multiple || source !== undefined) && (
        <div className={styles.actions}>
          {clear !== undefined && (
            <Button
              variant="quiet"
              onClick={() => {
                onChange(undefined, true);
              }}
            >
              {clear}
            </Button>
          )}
          {source !== undefined && (
            <Button variant="quiet" onClick={refresh}>
              Load again
            </Button>
          )}
          {multiple && <Button onClick={onClose}>Done</Button>}
        </div>
      )}
    </>
  );
}

/** Asks the source for what fits a search. The last answer stays until the next one is there. */
function useFound(source: ChoiceSource | undefined, search: string, isValue: boolean) {
  const [state, setState] = useState<{ found?: FoundChoices; problem?: string; about?: string }>({});
  const [round, setRound] = useState(0);
  const current = useRef(source);
  useEffect(() => {
    current.current = source;
  });
  const asked = useRef(0);
  const about = JSON.stringify([search, round]);
  useEffect(() => {
    if (current.current === undefined) {
      return;
    }
    const controller = new AbortController();
    const refresh = asked.current !== round;
    const timer = setTimeout(
      () => {
        asked.current = round;
        setState(({ found }) => (found === undefined ? {} : { found }));
        current.current
          ?.load({ search, selected: isValue && current.current.only ? [search] : [], refresh }, controller.signal)
          .then(
            (found) => {
              setState({ found, about });
            },
            (error: unknown) => {
              if (!isAborted(error, controller.signal)) {
                setState({ problem: describeError(error), about });
              }
            },
          );
      },
      search === "" || refresh ? 0 : pause,
    );
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [search, isValue, round, about]);
  const refresh = useCallback(() => {
    setRound((before) => before + 1);
  }, []);
  // From the first letter on, and not only once the server is asked.
  return {
    found: state.found,
    problem: state.about === about ? state.problem : undefined,
    loading: source !== undefined && state.about !== about,
    refresh,
  };
}
