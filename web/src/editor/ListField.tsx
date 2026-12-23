import { type ClipboardEvent, type KeyboardEvent, useCallback, useEffect, useId, useRef, useState } from "react";

import { isAborted } from "../api/errors";
import { describeError } from "../api/failures";
import { type ParameterType, problemWithValue } from "../sql/parameters";
import { fromSentValue, readList } from "../sql/several";
import { Button, cx, Icon } from "../ui";
import { Field } from "../ui/fields";
import styles from "./ListField.module.css";
import popoverStyles from "./PeriodField.module.css";

/** A value to choose, with what people read instead of it. */
export interface Choice {
  value: string;
  label: string;
}

export interface FoundChoices {
  choices: readonly Choice[];
  /** Those of the asked values that are in the list, with their labels. */
  selected: readonly Choice[];
  /** Whether there are more than these. */
  more: boolean;
}

/** Where the values to choose from come from. */
export interface ChoiceSource {
  /** Changes when the list becomes another one. */
  key: string;
  /** Whether labels can differ from values, so that chosen ones have to be looked up. */
  hasLabels: boolean;
  /** Whether nothing else can be entered. */
  only: boolean;
  load: (request: { search: string; selected: readonly string[]; refresh: boolean }, signal: AbortSignal) => Promise<FoundChoices>;
}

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
  hint?: string | undefined;
  onChange: (value: string) => void;
}

const valuesIn = (text: string, multiple: boolean) => (multiple ? readList(text) : text === "" ? [] : [text]);

/** How long somebody has to pause before the server is asked, in milliseconds. */
const pause = 200;

/**
 * One value or several, chosen from a list or typed. It shows what is chosen, and opens a search
 * with a list. Several values count when that closes, so that each one does not start a query.
 */
export function ListField({ name, label, type, value, multiple, source, fallback = null, optional = false, error, hint, onChange }: ListFieldProps) {
  const id = useId();
  const [open, setOpen] = useState(false);
  const popover = useRef<HTMLDivElement>(null);
  const draft = useRef<string>(undefined);
  const labels = useLabels(source, valuesIn(value === "" ? (fallback ?? "") : value, multiple));
  const shown = valuesIn(value === "" ? (fallback ?? "") : value, multiple).map((each) => labels.get(each) ?? each);
  const text = shown.length === 0 ? "Any" : shown.length > 3 ? `${shown.slice(0, 2).join(", ")} +${String(shown.length - 2)}` : shown.join(", ");
  const close = () => { popover.current?.togglePopover(false); };
  return (
    <Field name={name} label={label} optional={optional} error={error} hint={hint}>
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
            onToggle={(event) => {
              const isOpen = event.newState === "open";
              setOpen(isOpen);
              const next = draft.current;
              draft.current = undefined;
              if (!isOpen && next !== undefined && next !== value) {
                onChange(next);
              }
            }}
          >
            {/* It starts anew each time. */}
            {open && (
              <Panel
                key={source?.key}
                label={label}
                type={type}
                chosen={valuesIn(value === "" ? (fallback ?? "") : value, multiple)}
                multiple={multiple}
                source={source}
                labels={labels}
                clear={value === "" ? undefined : fallback === null ? "Any" : "Use the default"}
                onChange={(next, done) => {
                  draft.current = next === undefined ? "" : fromSentValue(next, multiple);
                  if (done) {
                    close();
                  }
                }}
                onClose={close}
              />
            )}
          </div>
        </>
      )}
    </Field>
  );
}

/** The labels of the chosen values, as far as they are known. */
function useLabels(source: ChoiceSource | undefined, values: readonly string[]): ReadonlyMap<string, string> {
  const [labels, setLabels] = useState<{ key: string; known: ReadonlyMap<string, string> }>({ key: "", known: new Map() });
  const wanted = source?.hasLabels === true ? JSON.stringify(values) : "[]";
  const current = useRef(source);
  useEffect(() => { current.current = source; });
  const key = source?.key ?? "";
  useEffect(() => {
    if (wanted === "[]") {
      return;
    }
    const controller = new AbortController();
    current.current?.load({ search: "", selected: readList(wanted), refresh: false }, controller.signal).then(({ selected }) => {
      setLabels({ key, known: new Map(selected.map((choice) => [choice.value, choice.label])) });
    }, () => {
      // Then the values are shown themselves.
    });
    return () => { controller.abort(); };
  }, [key, wanted]);
  return labels.key === key ? labels.known : new Map();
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
  onClose: () => void;
}

/** What pasted text has several of. A comma can be a part of a text, but not of a number or a date. */
const separators = (type: ParameterType) => (type === "text" ? /[\n\r\t]+/ : /[\n\r\t,;]+/);

function Panel({ label, type, chosen: chosenBefore, multiple, source, labels, clear, onChange, onClose }: PanelProps) {
  const id = useId();
  const field = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState("");
  const [chosen, setChosen] = useState(chosenBefore);
  const [activeKey, setActiveKey] = useState<string>();
  /** A new list sorts the chosen ones to its beginning. Those chosen since stay where they are. */
  const [first] = useState(chosenBefore);
  const { found, loading, problem, refresh } = useFound(source, query);
  useEffect(() => { field.current?.focus(); }, []);

  const typed = query.trim();
  const wrong = typed === "" || source?.only === true ? undefined : problemWithValue(type, typed);
  const choices = found?.choices ?? [];
  const nameOf = (value: string) => choices.find((choice) => choice.value === value)?.label ?? labels.get(value) ?? value;
  const kept = typed === "" && multiple ? [...new Set([...first, ...(source === undefined ? chosen : [])])] : [];
  const isListed = choices.some(({ value, label: name }) => value === typed || name === typed);
  const options: (Choice & { isNew?: boolean })[] = [
    ...kept.map((value) => ({ value, label: nameOf(value) })),
    ...choices.filter(({ value }) => !kept.includes(value)),
    ...(typed !== "" && wrong === undefined && source?.only !== true && !isListed && !loading ? [{ value: typed, label: typed, isNew: true }] : []),
  ];
  const moved = options.findIndex(({ value }) => value === activeKey);
  const activeIndex = moved < 0 ? 0 : moved;
  const active = options[activeIndex];
  const optionId = (index: number) => `${id}-${String(index)}`;

  const change = (next: readonly string[]) => {
    setChosen(next);
    onChange(next.length === 0 ? undefined : next, false);
  };
  const choose = (value: string) => {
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
  const moveTo = (index: number) => {
    const next = options[(index + options.length) % options.length];
    if (next !== undefined) {
      setActiveKey(next.value);
      document.getElementById(optionId(options.indexOf(next)))?.scrollIntoView({ block: "nearest" });
    }
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === "ArrowDown") {
      moveTo(activeIndex + 1);
    } else if (event.key === "ArrowUp") {
      moveTo(activeIndex - 1);
    } else if (event.key === "PageDown") {
      moveTo(Math.min(activeIndex + 8, options.length - 1));
    } else if (event.key === "PageUp") {
      moveTo(Math.max(activeIndex - 8, 0));
    } else if (event.key === "Enter") {
      // It would submit the form around it. While the answer is on its way, nobody knows what comes first.
      if (active !== undefined && !(loading && typed !== "")) {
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
    const values = event.clipboardData.getData("text").split(separators(type)).map((each) => each.trim()).filter((each) => each !== "");
    if (multiple && source?.only !== true && values.length > 1 && values.every((each) => problemWithValue(type, each) === undefined)) {
      event.preventDefault();
      change([...new Set([...chosen, ...values])]);
    }
  };

  const prompt = source === undefined ? "Type a value" : source.only ? "Search" : "Search or type a value";
  const note = problem ?? wrong ?? (loading ? "Loading" : found?.more === true ? `The first ${String(choices.length)} values. Search to find others.`
    : source !== undefined && choices.length === 0 ? (typed === "" ? "The list is empty." : "Nothing in the list has this.")
    : source === undefined && multiple && options.length === 0 ? "Enter adds a value. You can paste several, one on each line." : "");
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
          onChange={(event) => { setQuery(event.target.value); setActiveKey(undefined); }}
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
        onMouseDown={(event) => { event.preventDefault(); }}
      >
        {options.map(({ value, label: name, isNew }, index) => (
          <div
            key={`${String(isNew)} ${value}`}
            id={optionId(index)}
            role="option"
            aria-selected={chosen.includes(value)}
            className={cx(styles.option, index === activeIndex && styles.active)}
            onClick={() => { setActiveKey(value); choose(value); }}
          >
            <span className={styles.slot}>{chosen.includes(value) && <Icon name="check" />}</span>
            <span className={styles.name} title={name}>{isNew === true ? `${multiple ? "Add" : "Use"} “${name}”` : name === "" ? "(empty text)" : name}</span>
            {name !== value && <span className={styles.detail}>{value}</span>}
          </div>
        ))}
      </div>
      <p id={`${id}-note`} role="status" className={styles.note} data-problem={problem !== undefined || wrong !== undefined || undefined}>{note}</p>
      {(clear !== undefined || multiple || source !== undefined) && (
        <div className={styles.actions}>
          {clear !== undefined && <Button variant="quiet" onClick={() => { onChange(undefined, true); }}>{clear}</Button>}
          {source !== undefined && <Button variant="quiet" onClick={refresh}>Load again</Button>}
          {multiple && <Button onClick={onClose}>Done</Button>}
        </div>
      )}
    </>
  );
}

/** Asks the source for what fits a search. The last answer stays until the next one is there. */
function useFound(source: ChoiceSource | undefined, query: string) {
  const [state, setState] = useState<{ found?: FoundChoices; problem?: string; loading: boolean }>({ loading: source !== undefined });
  const [round, setRound] = useState(0);
  const current = useRef(source);
  useEffect(() => { current.current = source; });
  const asked = useRef(0);
  const search = query.trim();
  useEffect(() => {
    if (current.current === undefined) {
      return;
    }
    const controller = new AbortController();
    const refresh = asked.current !== round;
    const timer = setTimeout(() => {
      asked.current = round;
      setState(({ found }) => ({ loading: true, ...(found === undefined ? {} : { found }) }));
      current.current?.load({ search, selected: [], refresh }, controller.signal).then(
        (found) => { setState({ found, loading: false }); },
        (error: unknown) => {
          if (!isAborted(error, controller.signal)) {
            setState({ problem: describeError(error), loading: false });
          }
        },
      );
    }, search === "" || refresh ? 0 : pause);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [search, round]);
  const refresh = useCallback(() => { setRound((before) => before + 1); }, []);
  return { ...state, refresh };
}
