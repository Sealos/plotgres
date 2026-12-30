import { useEffect, useRef, useState } from "react";

import { type Format, parseTime } from "../charts/format";
import { type ChartPart, PartContext } from "../charts/part";
import { type PartGroup, valueText } from "../charts/partValues";
import { newColumn, plainField } from "../builder/definition";
import { withoutLists } from "../questions/draft";
import { writePeriod } from "../results/readable";
import { headingOf } from "../results/resultSet";
import type { RunRequest } from "../runs/run";
import { describeAge, withinSentence } from "../schedules/words";
import { Button, cx, Dialog, Icon, Select, Tabs } from "../ui";
import { runningText } from "../workspace/execution";
import { Answer } from "../workspace/Answer";
import {
  amountFormat,
  type Changed,
  type ChangedLine,
  direction,
  type Extent,
  extentOf,
  isCutByFilter,
  nameOf,
  percentOf,
  readChanged,
  signed,
  whereIsIt,
} from "./changes";
import { RowsBehind } from "./RowsBehind";
import { type AskedQuestion, type Comparable, type NextStep, originOf, splitOverTime, valuesThen } from "./steps";
import { useChanges } from "./useChanges";
import styles from "./WhatChanged.module.css";

interface WhatChangedProps {
  part: ChartPart;
  asked: AskedQuestion;
  groups: readonly PartGroup[];
  compare: Comparable;
  /** Opens the question over time, split by a column. */
  onSplit: (step: NextStep) => void;
  onClose: () => void;
}

type Side = "now" | "before";
/** Those of the pressed period and of the other one. */
type Names = readonly [now: string, before: string];

interface Rows {
  /** Kept with them, because the columns can change their order below the dialog. */
  column: number;
  label: string;
  value: string | null;
  start: string;
}

/** More periods than this are hard to choose from. */
const mostPeriods = 200;

/** In the place of a column: the two numbers alone, where no column is likely to say more. */
const totalsAlone = -1;

/** The periods that can be compared: those of the chart, the newest first, with the one right before. */
function otherPeriods(
  { result }: ChartPart,
  column: number,
  pressed: string,
  before: string,
  isHour: boolean,
): { all: readonly string[]; first: string } {
  const there = new Set<string>();
  for (let row = 0; row < result.rowCount; row++) {
    const start = result.value(row, column);
    if (start !== null && start !== pressed && parseTime(start) !== null) {
      there.add(start);
    }
  }
  // An hour can be written with another distance from UTC after the clocks changed.
  const at = (start: string) => parseTime(start)?.instant ?? 0;
  // Without rows in it, it is not in the chart. The chart also writes the time of a midnight.
  const first =
    [...there].find((start) => (isHour ? at(start) === at(before) : start.slice(0, 10) === before)) ?? before;
  there.add(first);
  const all = [...there].sort((a, b) => at(b) - at(a));
  const near = Math.max(0, all.indexOf(first) - mostPeriods / 2);
  return { first, all: all.slice(near, near + mostPeriods) };
}

function totalText({ now, before, change, ...rest }: Changed, [nowName, beforeName]: Names, format: Format): string {
  const way = direction(change);
  if (way === "same") {
    return `No change in all: ${format.number(now)} in both ${beforeName} and ${nowName}`;
  }
  const percent = percentOf({ change, before, ...rest });
  return `${way === "down" ? "Down" : "Up"} by ${format.number(change.replace(/^-/, ""))}, from ${format.number(before)} in ${beforeName} to ${format.number(now)} in ${nowName}${percent === undefined ? "" : ` (${percent})`}`;
}

/** What the numbers count of a group. The small ones share a series, and only those that the period has are compared. */
function aboutGroup(part: ChartPart, { column, values = [], empty = false }: PartGroup): string {
  const all = [...values, ...(empty ? [null] : [])];
  const [only = null] = all;
  return all.length === 1
    ? valueText(part, column, only)
    : `${all.length.toLocaleString("en")} ${column === part.places[1] ? "smaller groups" : `values of ${headingOf(part.result.columns[column] ?? { name: "" })}`}`;
}

/** What makes the comparison less than it seems. */
function Notes({
  asked,
  compare,
  extent: { open, hasNotBegun, firstDays, withToday, longer },
  isCut,
  write,
}: {
  asked: AskedQuestion;
  compare: Comparable;
  extent: Extent;
  isCut: boolean;
  write: (start: string) => string;
}) {
  const notes: string[] = [];
  if (open !== undefined) {
    notes.push(
      `${write(open)} ${hasNotBegun === true ? "has not begun" : "is not over"} yet. ${
        firstDays > 0
          ? `This compares the ${firstDays === 1 ? "first day" : `first ${String(firstDays)} days`} of both${withToday === true ? ", and today is not over either" : ""}.`
          : "Its numbers can still change."
      }`,
    );
  }
  if (longer !== undefined) {
    notes.push(
      `${write(longer.start)} has ${String(longer.days)} ${longer.days === 1 ? "day" : "days"} more than ${write(longer.than)}.`,
    );
  }
  if (isCutByFilter(asked, compare)) {
    notes.push(
      "The question has a filter on these dates. It counts for both periods, so one of them can be there only in part.",
    );
  }
  if (isCut) {
    notes.push("The chart was cut at a limit. This compares everything, so the numbers can differ.");
  }
  if (asked.storedAt !== undefined) {
    notes.push(
      `The chart is ${withinSentence(describeAge(asked.storedAt))}. This compares the rows of now, so the numbers can differ.`,
    );
  }
  return notes.length === 0 ? null : (
    <div className={styles.notes}>
      {notes.map((note) => (
        <p key={note}>
          <Icon name="warning" size={14} />
          {note}
        </p>
      ))}
    </div>
  );
}

interface PanelProps {
  changed: Changed;
  title: string;
  names: Names;
  format: Format;
  onRows: (line: ChangedLine, side: Side) => void;
}

/** The parts of the change by one column, the largest first, and what they are together. */
function Parts({ changed, title, names, format, onRows }: PanelProps) {
  const { lines, type } = changed;
  const longest = Math.max(...lines.map(({ change }) => Math.abs(Number(change))), 0);
  return (
    <>
      <p className={styles.where}>{whereIsIt(changed, title, format)}</p>
      <p className={styles.note}>This shows where the numbers changed, not why.</p>
      {lines.length > 0 && (
        <table className={styles.parts}>
          <caption className="visually-hidden">{`Change by ${title}`}</caption>
          <thead>
            <tr>
              <th scope="col">{title.charAt(0).toUpperCase() + title.slice(1)}</th>
              <th scope="col">{names[1]}</th>
              <th scope="col">{names[0]}</th>
              <th scope="col">Change</th>
              <td aria-hidden="true" className={styles.track} />
            </tr>
          </thead>
          <tbody>
            {lines.map((line, index) => {
              const name = nameOf(line, title, type);
              const amount = (side: Side) => {
                const value = line[side];
                const period = names[side === "now" ? 0 : 1];
                if (value === null) {
                  return <span className={styles.nothing}>nothing</span>;
                }
                const text = format.number(value);
                // Nobody can ask for the rows of the others at once: which ones they are changes with each answer.
                return line.isRest ? (
                  text
                ) : (
                  <button
                    type="button"
                    aria-label={`${text}: show the rows of ${name}, ${period}`}
                    onClick={() => {
                      onRows(line, side);
                    }}
                  >
                    {text}
                  </button>
                );
              };
              return (
                <tr key={index}>
                  <th
                    scope="row"
                    className={cx((line.isRest || line.value === null || line.value === "") && styles.nothing)}
                  >
                    {name}
                  </th>
                  <td>{amount("before")}</td>
                  <td>{amount("now")}</td>
                  <td>
                    <Difference change={line.change} format={format} />
                  </td>
                  <td aria-hidden="true" className={styles.track}>
                    <Bar change={line.change} longest={longest} />
                  </td>
                </tr>
              );
            })}
          </tbody>
          <tfoot>
            <tr>
              <th scope="row">Total</th>
              <td>{format.number(changed.before)}</td>
              <td>{format.number(changed.now)}</td>
              <td>
                <Difference change={changed.change} format={format} />
              </td>
              <td aria-hidden="true" className={styles.track} />
            </tr>
          </tfoot>
        </table>
      )}
      {lines.length > 0 && (
        <p className={styles.note}>The parts add up to the whole change. Press a number to see its rows.</p>
      )}
    </>
  );
}

/** The sign and the word say the same, for whoever overlooks one of them. */
function Difference({ change, format }: { change: string; format: Format }) {
  return (
    <>
      {signed(change, format)} <span className={styles.word}>{direction(change)}</span>
    </>
  );
}

/** To the left for less and to the right for more, always in the same colour: less is not always worse. */
function Bar({ change, longest }: { change: string; longest: number }) {
  const width = longest === 0 ? 0 : (Math.abs(Number(change)) / longest) * 50;
  return (
    <span
      className={styles.bar}
      style={{ width: `${String(width)}%`, [direction(change) === "down" ? "right" : "left"]: "50%" }}
    />
  );
}

/** Which parts of a count or a sum changed between two periods, by a few columns. */
export function WhatChanged({ part, asked, groups, compare, onSplit, onClose }: WhatChangedProps) {
  const { period: at, columns, tried, today } = compare;
  const bucket = asked.definition.columns[at]?.time_bucket;
  const period = bucket === "" ? undefined : bucket;
  const pressed = groups.find(({ column }) => column === at)?.values?.[0] ?? "";
  const others = groups.filter(({ column }) => column !== at);
  const periods = otherPeriods(part, at, pressed, compare.with, period === "hour");
  const [from, setFrom] = useState(periods.first);
  /** What somebody chose. Until then, the first answer is there, and at the end the one that says the most. */
  const [picked, setPicked] = useState<number>();
  const [order, setOrder] = useState<readonly number[]>([]);
  const [rows, setRows] = useState<Rows>();
  const { outcomes, current, running, begin, add, stop } = useChanges(asked.connectionId);

  const write = (start: string) => writePeriod(start, period);
  const names: Names = [write(pressed), write(from)];
  const extentWith = (start: string): Extent =>
    period === undefined ? { firstDays: 0 } : extentOf([pressed, start], period, today);
  /** A group that the part fixes at one value. By it, a comparison is one line: both totals, for the least work. */
  const fixed = others.map(({ column }) => asked.definition.columns[column]).find((column) => column !== undefined);
  const measure = part.result.columns[compare.measure] ?? { name: "" };
  const format = amountFormat(asked.chart?.format);
  const extent = extentWith(from);

  const requestWith =
    (start: string) =>
    (column: number): RunRequest => {
      const { firstDays } = extentWith(start);
      return {
        path: `/api/connections/${asked.connectionId}/builder/run`,
        body: {
          definition: asked.definition,
          parameters: withoutLists(asked.parameters),
          values: valuesThen(asked),
          ...originOf(asked.startsFrom),
          compare: {
            part: { groups, ...(firstDays > 0 ? { first_days: firstDays } : {}) },
            with: start,
            measure: compare.measure,
            by: column === totalsAlone && fixed !== undefined ? plainField(fixed) : columns[column]?.field,
          },
        },
      };
    };
  // Without a column that surely has few values, the totals still have to be there. Without a fixed group, they need some column.
  const first = [...columns.keys()].slice(0, tried === 0 && fixed === undefined ? 1 : tried);
  const begun = first.length === 0 ? [totalsAlone] : first;
  useEffect(() => {
    begin(begun, requestWith(from));
    // Whoever chooses another period begins again.
    // oxlint-disable-next-line react/exhaustive-deps
  }, []);

  const found = new Map<number, Changed | undefined>();
  for (const [column, outcome] of outcomes) {
    if (outcome.state === "succeeded") {
      found.set(column, readChanged(outcome.result));
    }
  }
  const isDone = current === undefined && outcomes.size > 0;
  const byScore = [...first].sort((a, b) => (found.get(b)?.score ?? -1) - (found.get(a)?.score ?? -1));
  const shown = picked === undefined ? (isDone ? byScore : first) : order;
  const selected =
    picked ?? (isDone ? byScore[0] : [...outcomes.keys()].find((column) => column !== totalsAlone)) ?? shown[0];

  const parts = useRef<HTMLDivElement>(null);
  useEffect(() => {
    // On a phone, the columns can be wider than the screen.
    const tab = parts.current?.querySelector('[role="tab"][aria-selected="true"]');
    const list = tab?.parentElement;
    if (tab && list) {
      const [own, around] = [tab.getBoundingClientRect(), list.getBoundingClientRect()];
      list.scrollLeft += Math.max(0, own.right - around.right) - Math.max(0, around.left - own.left);
    }
  }, [selected]);

  const pick = (column: number) => {
    setOrder(shown.includes(column) ? shown : [...shown, column]);
    setPicked(column);
    if (!outcomes.has(column) && column !== current) {
      add(column, requestWith(from));
    }
  };
  const compareWith = (start: string) => {
    setFrom(start);
    begin(picked === undefined ? begun : [picked, ...shown.filter((column) => column !== picked)], requestWith(start));
  };

  const titleOf = (column: number | undefined) => (column === undefined ? "" : (columns[column]?.title ?? ""));
  const selectedChange = selected === undefined ? undefined : found.get(selected);
  /** They are the same by every column, so they are there as soon as one answer is. */
  const totals = selectedChange ?? [...found.values()].find((changed) => changed !== undefined);
  const about = others.map((group) => aboutGroup(part, group)).join(", ");
  const overTime = compare.over_time;
  const by = selected === undefined ? undefined : columns[selected];

  /** Keeps the column that somebody uses, and the order. Not every browser gives the focus to what is pressed. */
  const hold = (column: number | undefined) => {
    if (picked === undefined && column !== undefined) {
      setOrder(shown);
      setPicked(column);
    }
  };
  const showRows = (column: number, line: ChangedLine, start: string) => {
    hold(column);
    setRows({
      column,
      value: line.value,
      start,
      label: `${nameOf(line, titleOf(column), found.get(column)?.type ?? "")}, ${write(start)}`,
    });
  };
  const contentOf = (column: number) => {
    const changed = found.get(column);
    if (changed !== undefined) {
      return (
        <Parts
          changed={changed}
          title={titleOf(column)}
          names={names}
          format={format}
          onRows={(line, side) => {
            showRows(column, line, side === "now" ? pressed : from);
          }}
        />
      );
    }
    const outcome = outcomes.get(column);
    const again = (label: string) => (
      <Button
        onClick={() => {
          add(column, requestWith(from));
        }}
      >
        {label}
      </Button>
    );
    if (column === totalsAlone && outcome === undefined) {
      return null;
    }
    if (column !== current && (outcome === undefined || outcome.state === "cancelled")) {
      return isDone ? (
        again(column === totalsAlone ? "Compare the totals" : `Compare by ${titleOf(column)}`)
      ) : (
        <p className={styles.note}>This comes next.</p>
      );
    }
    return (
      <Answer
        execution={(column === current ? running : outcome) ?? { state: "idle" }}
        idle={null}
        errorAction={again("Try again")}
        draw={() =>
          column === current ? null : (
            <p className={styles.note}>
              These numbers cannot be added up: one of them is not a finite number, or the connection returns too few
              rows.
            </p>
          )
        }
      />
    );
  };
  return (
    <>
      <Dialog
        open
        wide
        loses={false}
        title={`What changed${about === "" ? "" : ` for ${about}`} in ${names[0]}?`}
        onClose={onClose}
        actions={
          <>
            {overTime !== undefined && by !== undefined && (
              <Button
                onClick={() => {
                  onSplit(splitOverTime(overTime, by.field, by.title));
                }}
              >
                Show all periods by {by.title}
              </Button>
            )}
            <Button variant="primary" onClick={onClose}>
              Close
            </Button>
          </>
        }
      >
        <div className={styles.fields}>
          <Select
            name="with"
            label="Compare with"
            value={from}
            onChange={({ target }) => {
              compareWith(target.value);
            }}
            options={periods.all.map((start) => ({
              value: start,
              label: start === periods.first ? `${write(start)}, right before` : write(start),
            }))}
          />
          <Select
            name="by"
            label="Compare by"
            value={selected === undefined ? "" : String(selected)}
            onChange={({ target }) => {
              if (target.value !== "") {
                pick(Number(target.value));
              }
            }}
            options={[
              ...(selected === undefined ? [{ value: "", label: "Choose a column" }] : []),
              ...[...columns.keys()].map((column) => ({ value: String(column), label: titleOf(column) })),
            ]}
          />
        </div>
        {totals !== undefined && (
          <div className={styles.headline}>
            <p className={styles.measure}>
              {headingOf(measure)}
              {about === "" ? "" : `, ${about}`}
            </p>
            <p className={styles.total}>{totalText(totals, names, format)}</p>
          </div>
        )}
        <Notes
          asked={asked}
          compare={compare}
          extent={extent}
          isCut={part.result.truncated || part.result.limited === true}
          write={write}
        />
        {/* Whoever is in here keeps the order of the columns, also when the last answer comes. */}
        <div
          ref={parts}
          onFocus={() => {
            hold(selected);
          }}
          onPointerDown={() => {
            hold(selected);
          }}
        >
          {selected === undefined ? (
            <>
              {totals === undefined && contentOf(totalsAlone)}
              <p className={styles.note}>
                To see where the change is, choose a column under “Compare by”, such as {titleOf(0)}.
              </p>
            </>
          ) : (
            <Tabs
              label="Columns"
              selected={String(selected)}
              onSelect={(id) => {
                pick(Number(id));
              }}
              tabs={shown.map((column) => ({
                id: String(column),
                label: `By ${titleOf(column)}`,
                content: contentOf(column),
              }))}
            />
          )}
        </div>
        {current !== undefined && (
          <div className={styles.progress}>
            <span>
              {running?.waiting === undefined
                ? current === totalsAlone
                  ? "Comparing the totals"
                  : `Comparing by ${titleOf(current)}`
                : runningText(running)}
            </span>
            <Button onClick={stop}>
              <Icon name="stop" size={14} />
              Stop
            </Button>
          </div>
        )}
        <p className="visually-hidden" role="status">
          {isDone && selectedChange !== undefined
            ? `Compared by ${titleOf(selected)}. ${whereIsIt(selectedChange, titleOf(selected), format)}`
            : ""}
        </p>
      </Dialog>
      {rows !== undefined && (
        <PartContext value={undefined}>
          <RowsBehind
            key={rows.label}
            label={rows.label}
            asked={{
              ...asked,
              storedAt: undefined,
              definition: {
                ...asked.definition,
                columns: [...asked.definition.columns, newColumn(columns[rows.column]?.field ?? {})],
              },
            }}
            values={valuesThen(asked)}
            groups={[
              ...others,
              { column: at, values: [rows.start] },
              {
                column: asked.definition.columns.length,
                ...(rows.value === null ? { empty: true } : { values: [rows.value] }),
              },
            ]}
            firstDays={extent.firstDays}
            onClose={() => {
              setRows(undefined);
            }}
          />
        </PartContext>
      )}
    </>
  );
}
