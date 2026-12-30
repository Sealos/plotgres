import {
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
  useEffect,
  useEffectEvent,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";

import { matches } from "../app/search";
import { PublicLookup, PublicMark } from "../schema/PublicMark";
import type { PublicStatus } from "../schema/publicTables";
import { cx, Icon, type IconName } from "../ui";
import styles from "./Picker.module.css";

export interface PickerOption {
  key: string;
  label: string;
  /** At the end of the line, such as the type. */
  detail?: string | undefined;
  /** On a line of its own. */
  description?: string | undefined;
  icon?: IconName;
  /** Whether public links use it, if it is a table. */
  publicStatus?: PublicStatus | undefined;
  /** It opens something else, so the list closes also where several can be chosen. */
  leadsOn?: boolean;
}

export interface PickerGroup {
  label: string;
  options: readonly PickerOption[];
}

interface OptionListProps {
  /** Names the search and the list, such as "Search tables". */
  label: string;
  groups: readonly PickerGroup[];
  onChoose: (key: string) => void;
  /** With it, several can be chosen, and choosing one again takes it away. */
  selected?: ReadonlySet<string> | undefined;
  /** What to say if there is nothing to choose from, also while it is loaded. */
  empty: string;
  /** Moves the focus to the search when it appears. */
  autoFocus?: boolean;
  /** For options that are not all here: whoever gives them searches, and changes `groups` to what was found. */
  onSearch?: ((text: string) => void) | undefined;
  /** Whether there are others that a search can find. */
  hasMore?: boolean;
}

/** More would be slow to draw, and nobody reads them. */
const mostShown = 200;

/** A name that begins with the search is more likely meant than a description that has it somewhere. */
function rank({ label }: PickerOption, query: string): number {
  const [name, wanted] = [label.toLowerCase(), query.trim().toLowerCase()];
  return name.startsWith(wanted) ? 0 : name.includes(wanted) ? 1 : 2;
}

/** What has every word of the search, the best of each group first, as much of it as can be shown. */
function search(groups: readonly PickerGroup[], query: string, isDone: boolean) {
  const found = groups.flatMap((group) =>
    group.options
      .filter(
        (option) => isDone || matches(query, option.label, option.detail ?? "", option.description ?? "", group.label),
      )
      .map((option) => ({ group, option, rank: rank(option, query) }))
      .sort((a, b) => a.rank - b.rank),
  );
  const options = found.slice(0, mostShown);
  const shown = groups
    .map((group) => ({
      label: group.label,
      options: options.filter((each) => each.group === group).map(({ option }) => option),
    }))
    .filter((group) => group.options.length > 0);
  const best = options.reduce((first, each, index) => (each.rank < (options[first]?.rank ?? 0) ? index : first), 0);
  return { shown, options: options.map(({ option }) => option), best, more: found.length - options.length };
}

/** A list to search and choose from. The focus stays in the search, which names the active option. */
export function OptionList({
  label,
  groups,
  onChoose,
  selected,
  empty,
  autoFocus = false,
  onSearch,
  hasMore = false,
}: OptionListProps) {
  const id = useId();
  const [query, setQuery] = useState("");
  const [activeKey, setActiveKey] = useState<string>();
  const field = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (autoFocus) {
      field.current?.focus();
    }
  }, [autoFocus]);

  // The field is empty when it appears, whatever was searched before.
  useEffect(() => {
    onSearch?.("");
  }, [onSearch]);
  const { shown, options, best, more } = useMemo(
    () => search(groups, query, onSearch !== undefined),
    [groups, query, onSearch],
  );
  const moved = options.findIndex(({ key }) => key === activeKey);
  const activeIndex = moved < 0 ? best : moved;
  const active = options[activeIndex];
  const isEmpty = groups.every((group) => group.options.length === 0);
  const isLookingForPublic = useMemo(
    () => groups.some((group) => group.options.some(({ publicStatus }) => publicStatus === "unknown")),
    [groups],
  );
  /** Whether Enter was pressed on a search before there was anything to search. */
  const waits = useRef(false);
  const chooseActive = useEffectEvent(() => {
    if (active !== undefined) {
      onChoose(active.key);
    }
  });
  useEffect(() => {
    if (waits.current && !isEmpty) {
      waits.current = false;
      chooseActive();
    }
  }, [isEmpty]);
  const optionId = (key: string) => `${id}-${encodeURIComponent(key)}`;

  // The best one can be further down, in another group.
  const bestKey = moved < 0 ? active?.key : undefined;
  useEffect(() => {
    if (bestKey !== undefined && query !== "") {
      document.getElementById(`${id}-${encodeURIComponent(bestKey)}`)?.scrollIntoView({ block: "nearest" });
    }
  }, [id, bestKey, query]);

  const moveTo = (index: number) => {
    const next = options[(index + options.length) % options.length];
    if (next !== undefined) {
      setActiveKey(next.key);
      document.getElementById(optionId(next.key))?.scrollIntoView({ block: "nearest" });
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
    } else if (event.key === "Enter" && !event.ctrlKey && !event.metaKey) {
      if (active !== undefined) {
        onChoose(active.key);
      }
      waits.current = isEmpty && query.trim() !== "";
    } else {
      return;
    }
    event.preventDefault();
  };

  return (
    <div className={styles.options}>
      <label className={styles.search}>
        <Icon name="search" />
        <span className="visually-hidden">{label}</span>
        <input
          ref={field}
          type="search"
          role="combobox"
          aria-expanded="true"
          aria-controls={`${id}-list`}
          aria-autocomplete="list"
          aria-activedescendant={active && optionId(active.key)}
          placeholder={label}
          autoComplete="off"
          spellCheck={false}
          value={query}
          onChange={(event) => {
            setQuery(event.target.value);
            onSearch?.(event.target.value);
            setActiveKey(undefined);
            waits.current = false;
            list.current?.scrollTo({ top: 0 });
          }}
          onKeyDown={onKeyDown}
        />
      </label>
      {isLookingForPublic && <PublicLookup />}
      {options.length === 0 && (
        <p role="status" className={styles.note}>
          {isEmpty || query.trim() === "" ? empty : `Nothing has “${query.trim()}” in its name.`}
        </p>
      )}
      <div
        ref={list}
        id={`${id}-list`}
        role="listbox"
        aria-label={label}
        aria-multiselectable={selected !== undefined || undefined}
        className={styles.list}
        // The focus stays in the search.
        onMouseDown={(event) => {
          event.preventDefault();
        }}
      >
        {shown.map((group) => (
          <div key={group.label} role="group" aria-label={group.label}>
            <div className={styles.heading} aria-hidden="true">
              {group.label}
            </div>
            {group.options.map(({ key, label: name, detail, description, icon, publicStatus }) => {
              const isSelected = selected?.has(key) === true;
              return (
                <div
                  key={key}
                  id={optionId(key)}
                  role="option"
                  aria-selected={selected === undefined ? key === active?.key : isSelected}
                  className={cx(styles.option, key === active?.key && styles.active)}
                  onClick={() => {
                    setActiveKey(key);
                    onChoose(key);
                  }}
                >
                  {selected !== undefined && <span className={styles.slot}>{isSelected && <Icon name="check" />}</span>}
                  {icon !== undefined && <Icon name={icon} size={14} />}
                  <span className={styles.name} title={name}>
                    {name}
                  </span>
                  {publicStatus !== undefined && <PublicMark status={publicStatus} />}
                  {detail !== undefined && <span className={styles.detail}>{detail}</span>}
                  {description !== undefined && <span className={styles.description}>{description}</span>}
                </div>
              );
            })}
          </div>
        ))}
        {more > 0 && <p className={styles.note}>{`${more.toLocaleString("en")} more. Search to find them.`}</p>}
        {more === 0 && hasMore && <p className={styles.note}>There are more. Search to find them.</p>}
      </div>
    </div>
  );
}

export interface PickerTriggerProps {
  popoverTarget: string;
  "aria-haspopup": "dialog";
  "aria-expanded": boolean;
  style: CSSProperties;
}

interface PickerProps extends Omit<OptionListProps, "autoFocus"> {
  /** Renders the button. Spread the props on it. */
  trigger: (props: PickerTriggerProps) => ReactNode;
}

/** An OptionList that a button opens. The browser closes it on Escape and on a press outside. */
export function Picker({ trigger, onChoose, ...props }: PickerProps) {
  const id = useId();
  const [open, setOpen] = useState(false);
  return (
    <>
      {trigger({
        popoverTarget: id,
        "aria-haspopup": "dialog",
        "aria-expanded": open,
        style: { anchorName: `--picker-${id}` },
      })}
      <div
        id={id}
        popover="auto"
        role="dialog"
        aria-label={props.label}
        className={styles.popover}
        style={{ positionAnchor: `--picker-${id}` }}
        onToggle={(event) => {
          setOpen(event.newState === "open");
        }}
      >
        {/* It starts anew each time. */}
        {open && (
          <OptionList
            {...props}
            autoFocus
            onChoose={(key) => {
              const chosen = props.groups.flatMap(({ options }) => options).find((option) => option.key === key);
              if (props.selected === undefined || chosen?.leadsOn === true) {
                document.getElementById(id)?.togglePopover(false);
              }
              onChoose(key);
            }}
          />
        )}
      </div>
    </>
  );
}
