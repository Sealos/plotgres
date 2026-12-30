import { createContext } from "react";

import { startOf } from "../results/readable";
import { isTemporal, type Period, type ResultSet, type Value } from "../results/resultSet";
import { clockIn } from "../results/timeline";
import { areDays, browserLanguage, parseTime } from "./format";
import type { Drawing, SeriesChart } from "./model";

/** Something that happened, as a chart over time shows it. It has one of the three times. */
export interface ChartEvent {
  name: string;
  description: string;
  /** A whole day, "2026-03-12", which is the same day in every time zone. */
  day?: string;
  /** A moment, "2026-03-12T08:30:00Z". */
  at?: string;
  /** What a clock showed, "2026-03-12T09:30:00", where nobody says in which time zone. */
  local?: string;
  /** The question that it comes from, if nobody wrote it. */
  from?: string;
}

/** The events of a page, for all of its charts. */
export interface ChartEvents {
  events: readonly ChartEvent[];
  /** Called by a chart that can show them, so that nothing is loaded for a page without one. */
  ask: () => void;
  /** Whether some are still on their way. */
  loading?: boolean;
  /** What could not be shown of them. */
  notes?: readonly string[];
}

/** What paper and pictures say about events that they do not have. */
export const missingEvents = ({ loading = false, notes = [] }: Partial<ChartEvents> = {}): readonly string[] => [
  ...notes,
  ...(loading ? ["Some events were still loading, so they are missing here."] : []),
];

export const EventsContext = createContext<ChartEvents | undefined>(undefined);

/** What a chart knows of the dates on its axis, in the order of its positions. */
export interface AxisDates {
  texts: readonly Value[];
  /** What the dates were cut to, so that each position stands for all of it. */
  period: Period | undefined;
  /** Whether the texts have the offset from UTC. */
  hasOffset: boolean;
  timeZone: string | undefined;
}

export function axisDates(
  result: ResultSet,
  type: string,
  texts: readonly Value[],
  period: Period | undefined,
): AxisDates | undefined {
  return isTemporal(type)
    ? {
        texts,
        period: period ?? (areDays(texts, type) ? "day" : undefined),
        hasOffset: type === "timestamp with time zone",
        timeZone: result.timeZone,
      }
    : undefined;
}

export interface PlacedEvent {
  event: ChartEvent;
  /** On an axis with times a position, and among categories a place, which is a half between two of them. */
  at: number;
  /** When it happened, in words. */
  when: string;
}

const day = 86_400_000;

/** The time of an event as the clocks of the chart show it, or undefined if nobody knows. */
function timeOf(event: ChartEvent, timeZone: string | undefined): { clock: number; instant?: number } | undefined {
  if (event.at !== undefined) {
    const instant = Date.parse(event.at);
    const clock = timeZone === undefined ? undefined : clockIn(timeZone, instant);
    return clock === undefined ? undefined : { clock, instant };
  }
  const clock = Date.parse(`${event.local ?? `${event.day ?? ""}T00:00:00`}Z`);
  return Number.isNaN(clock) ? undefined : { clock };
}

/** Writes a clock time. */
function writeTime(clock: number, withTime: boolean): string {
  const date: Intl.DateTimeFormatOptions = { year: "numeric", month: "short", day: "numeric", timeZone: "UTC" };
  return new Intl.DateTimeFormat(
    browserLanguage(),
    withTime ? { ...date, hour: "2-digit", minute: "2-digit" } : date,
  ).format(clock);
}

/** The first place whose key is larger, in an ascending list. */
function after(keys: readonly number[], key: number): number {
  let [low, high] = [0, keys.length];
  while (low < high) {
    const middle = (low + high) >> 1;
    if ((keys[middle] ?? Infinity) <= key) {
      low = middle + 1;
    } else {
      high = middle;
    }
  }
  return low;
}

const isAscending = (keys: readonly number[]) =>
  keys.every((key, index) => index === 0 || key >= (keys[index - 1] ?? key));

/**
 * Where a chart shows events, the earliest first. A position of a chart with periods stands for all of its period, also a
 * point at the first of a month: its value has what happened until the end. So an event goes to the position of
 * its period, and not between two of them, where it would seem to come after it. Without periods, it goes to its time. What
 * is before the first position or after the last one is left out.
 */
export function placeEvents(chart: Drawing, events: readonly ChartEvent[]): readonly PlacedEvent[] {
  if (chart.type === "pie" || chart.dates === undefined || events.length === 0) {
    return [];
  }
  const { period, hasOffset, timeZone } = chart.dates;
  const points = chart.dates.texts.flatMap((text, index) => {
    const time = parseTime(text);
    return time === null ? [] : [{ ...time, index }];
  });
  // Bars are in the order of the question, which can also be the newest first.
  const isDescending = !isAscending(points.map(({ instant }) => instant));
  if (isDescending) {
    points.reverse();
  }
  const instants = points.map(({ instant }) => instant);
  // Where the clocks are set back, they show an hour twice.
  const clocks = points.map(({ clock }) => clock);
  if (points.length === 0 || !isAscending(instants)) {
    return [];
  }
  const placed = events.flatMap((event): (PlacedEvent & { clock: number })[] => {
    const time = timeOf(event, timeZone);
    if (time === undefined) {
      return [];
    }
    const at = placeOf(
      chart,
      points,
      instants,
      clocks,
      period,
      hasOffset ? time : { clock: time.clock },
      event.day !== undefined,
    );
    return at === undefined
      ? []
      : [{ event, at, clock: time.clock, when: writeTime(time.clock, event.day === undefined) }];
  });
  return placed.sort((a, b) => a.clock - b.clock);
}

interface Point {
  clock: number;
  instant: number;
  index: number;
}

function placeOf(
  { xAxis, x }: SeriesChart,
  points: readonly Point[],
  instants: readonly number[],
  clocks: readonly number[],
  period: Period | undefined,
  { clock, instant }: { clock: number; instant?: number },
  isDay: boolean,
): number | undefined {
  const isCategory = xAxis === "category";
  const positionOf = ({ index }: Point) => (isCategory ? index : Number(x[index]));
  const [first, last] = [points[0], points.at(-1)];
  if (first === undefined || last === undefined) {
    return undefined;
  }
  /** How many points are not later. */
  const until = instant === undefined ? after(clocks, clock) : after(instants, instant);
  if (period !== undefined) {
    const start = startOf(clock, period);
    // Around it, because an hour comes twice, or a day begins at one o'clock, where the clocks change.
    const own = [until - 1, until, until - 2]
      .map((index) => points[index])
      .find((point) => point !== undefined && startOf(point.clock, period) === start);
    if (own !== undefined) {
      return positionOf(own);
    }
  }
  if (until === 0) {
    // The day of an event can have begun before the first point.
    return isDay && first.clock < clock + day ? positionOf(first) : undefined;
  }
  const [before, next] = [points[until - 1], points[until]];
  if (before === undefined || (next === undefined && before.clock !== clock)) {
    return undefined;
  }
  if (next === undefined || before.clock === clock) {
    return positionOf(before);
  }
  if (isCategory) {
    return (before.index + next.index) / 2;
  }
  // Between its neighbours, also where the axis stands still because the clocks were set back.
  return Math.min(
    Math.max(period === undefined ? clock : startOf(clock, period), positionOf(before)),
    positionOf(next),
  );
}

/** Events at nearly the same place of the screen, which share a line. */
export interface EventGroup {
  /** In pixels from the left, that of the first one. */
  left: number;
  events: readonly PlacedEvent[];
}

/** Joins events whose marks would lie on each other. */
export function groupEvents(
  events: readonly { left: number; placed: PlacedEvent }[],
  width: number,
): readonly EventGroup[] {
  const groups: { left: number; events: PlacedEvent[] }[] = [];
  for (const { left, placed } of [...events].sort((a, b) => a.left - b.left)) {
    const last = groups.at(-1);
    if (last !== undefined && left - last.left < width) {
      last.events.push(placed);
    } else {
      groups.push({ left, events: [placed] });
    }
  }
  return groups;
}

/** Whether a chart has a place for events at all, before any is known. */
export const canShowEvents = (chart: Drawing | undefined) =>
  chart !== undefined && chart.type !== "pie" && chart.dates !== undefined;
