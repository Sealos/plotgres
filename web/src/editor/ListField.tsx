import { type ClipboardEvent, type KeyboardEvent, useCallback, useEffect, useEffectEvent, useId, useRef, useState } from "react";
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
  const { labels, unchecked } = useLabels(source, valuesIn(value === "" ? (fallback ?? "") : value, multiple));
  const shown = valuesIn(value === "" ? (fallback ?? "") : value, multiple).map((each) => labels.get(each) ?? each);
  const text = shown.length === 0 ? "No value" : shown.length > 3 ? `${shown.slice(0, 2).join(", ")} +${String(shown.length - 2)}` : shown.join(", ");
  /** Tells what was chosen, once. */
  const commit = () => {
    const next = draft.current;
    draft.current = undefined;
    if (next !== undefined && next !== value) {
      onChange(next);
    }
  };
  const close = () => { popover.current?.togglePopover(false); };
  return (
    <Field name={name} label={label} optional={optional} error={error} hint={hint ?? (unchecked.length === 0 ? undefined : `It could not be checked whether the list has ${unchecked.slice(0, 3).join(", ")}${unchecked.length > 3 ? " and others" : ""}.`)}>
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
              if (!isOpen) {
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
                chosen={valuesIn(value === "" ? (fallback ?? "") : value, multiple)}
                multiple={multiple}
                source={source}
                labels={labels}
                clear={value === "" ? undefined : fallback === null ? "Take the value away" : "Use the default"}
                onChange={(next, done) => {
                  draft.current = next === undefined ? "" : fromSentValue(next, multiple);
                  if (done) {
                    commit(); // Not only when the browser says that it is closed, which it does later.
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

/** The labels of the chosen values, as far as they are known, and those that a list which allows no others may not have. */
function useLabels(source: ChoiceSource | undefined, values: readonly string[]): { labels: ReadonlyMap<string, string>; unchecked: readonly string[] } {
  const [found, setFound] = useState<{ about: string; labels: ReadonlyMap<string, string>; unchecked: readonly string[] }>();
  const wanted = source !== undefined && (source.hasLabels || source.only) ? JSON.stringify(values) : "[]";
  const current = useRef(source);
  useEffect(() => { current.current = source; });
  const key = source?.key ?? "";
  useEffect(() => {
    if (wanted === "[]") {
      return;
    }
    const controller = new AbortController();
    current.current?.load({ search: "", selected: readList(wanted), refresh: false }, controller.signal).then(({ selected, unchecked = [] }) => {
      setFound({ about: key, labels: new Map(selected.map((choice) => [choice.value, choice.label])), unchecked });
    }, () => {
      // Then the values are shown themselves.
      if (!controller.signal.aborted) {
        setFound({ about: key, labels: new Map(), unchecked: readList(wanted) });
      }
    });
    return () => { controller.abort(); };
  }, [key, wanted]);
  const known = found?.about === key ? found : undefined;
  return { labels: known?.labels ?? new Map(), unchecked: (known?.unchecked ?? []).filter((value) => source?.only === true && values.includes(value)) };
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
  const typed = query.trim();
  const isValue = typed !== "" && problemWithValue(type, typed) === undefined;
  const { found, loading, problem, refresh } = useFound(source, typed, isValue);
  useEffect(() => { field.current?.focus(); }, []);

  const wrong = typed === "" || source?.only === true ? undefined : problemWithValue(type, typed);
  // What was typed is looked up too, because a long list shows only its beginning. It comes first, so that Enter takes 5 and not 15.
  const choices = typed === "" ? (found?.choices ?? [])
    : [...(found?.selected ?? []).filter(({ value }) => value === typed && found?.choices.some((choice) => choice.value === value) !== true), ...(found?.choices ?? [])]
      .sort((a, b) => distance(a, typed) - distance(b, typed));
  /** Whether what was typed is a value, although the list does not show it. */
  const isOther = isValue && !choices.some(({ value }) => value === typed) && (source?.only !== true || found?.unchecked?.includes(typed) === true);
  const nameOf = (value: string) => choices.find((choice) => choice.value === value)?.label ?? labels.get(value) ?? value;
  const isInFound = (value: string) => choices.some((choice) => choice.value === value);
  // Also those that the shown part of the list does not have, so that each of them can be taken away.
  const kept = typed === "" && multiple ? [...new Set([...first, ...chosen.filter((value) => !isInFound(value))])] : [];
  const other = isOther && !loading ? [{ value: typed, label: typed, isNew: true }] : [];
  const options: (Choice & { isNew?: boolean })[] = [
    // A whole number or a date is complete, and hardly the beginning of another one.
    ...(type === "text" ? [] : other),
    ...kept.map((value) => ({ value, label: nameOf(value) })),
    ...choices.filter(({ value }) => !kept.includes(value)),
    ...(type === "text" ? other : []),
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
      setActiveKey(next.value);
      document.getElementById(optionId(options.indexOf(next)))?.scrollIntoView({ block: "nearest" });
    }
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if ((event.ctrlKey || event.metaKey) && (event.key === "Enter" || event.key === "s")) {
      // The keys run or save what is on the screen, also what is only typed so far.
      const named = choices.find((choice) => distance(choice, typed) <= 1)?.value;
      const next = typed === "" ? undefined : (named ?? (isValue && source?.only !== true ? typed : undefined));
      const isNew = next !== undefined && !chosen.includes(next);
      flushSync(() => { onChange(isNew ? (multiple ? [...chosen, next] : [next]) : chosen.length === 0 ? undefined : chosen, true); });
      return;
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
    const values = event.clipboardData.getData("text").split(separators(type)).map((each) => each.trim()).filter((each) => each !== "");
    if (multiple && source?.only !== true && values.length > 1 && values.every((each) => problemWithValue(type, each) === undefined)) {
      event.preventDefault();
      change([...new Set([...chosen, ...values])]);
    }
  };

  const prompt = source === undefined ? "Type a value" : source.only ? "Search" : "Search or type a value";
  const note = problem ?? wrong ?? (loading ? "Loading" : found?.more === true && choices.length > 0 ? `The first ${String(choices.length)} values. Search to find others.`
    : source !== undefined && choices.length === 0 ? (typed === "" ? "The list is empty." : found?.more === true ? "The list is too long to search all of it." : "Nothing in the list has this.")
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
          onChange={(event) => { setQuery(event.target.value); setActiveKey(undefined); waits.current = false; }}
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
function useFound(source: ChoiceSource | undefined, search: string, isValue: boolean) {
  const [state, setState] = useState<{ found?: FoundChoices; problem?: string; about?: string }>({});
  const [round, setRound] = useState(0);
  const current = useRef(source);
  useEffect(() => { current.current = source; });
  const asked = useRef(0);
  const about = JSON.stringify([search, round]);
  useEffect(() => {
    if (current.current === undefined) {
      return;
    }
    const controller = new AbortController();
    const refresh = asked.current !== round;
    const timer = setTimeout(() => {
      asked.current = round;
      setState(({ found }) => (found === undefined ? {} : { found }));
      current.current?.load({ search, selected: isValue && current.current.only ? [search] : [], refresh }, controller.signal).then(
        (found) => { setState({ found, about }); },
        (error: unknown) => {
          if (!isAborted(error, controller.signal)) {
            setState({ problem: describeError(error), about });
          }
        },
      );
    }, search === "" || refresh ? 0 : pause);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [search, isValue, round, about]);
  const refresh = useCallback(() => { setRound((before) => before + 1); }, []);
  // From the first letter on, and not only once the server is asked.
  return { found: state.found, problem: state.about === about ? state.problem : undefined, loading: source !== undefined && state.about !== about, refresh };
}
