import { describeTime } from "../schedules/words";
import { describeMessage } from "../settings/deliveries";
import type {
  Alert,
  AlertInput,
  Check,
  CheckWithMessages,
  Condition,
  ConditionKind,
  Outcome,
  Repetition,
} from "./types";

export const conditionNames: Record<ConditionKind, string> = {
  above: "A number is above a limit",
  below: "A number is below a limit",
  outside: "A number is outside a range",
  rows: "The question returns rows",
  no_rows: "The question returns no rows",
  failure: "The question fails",
};

export const comparesNumber = (kind: ConditionKind) => kind === "above" || kind === "below" || kind === "outside";

/** What people read in place of the names of columns. */
export type Titles = Readonly<Record<string, string>>;

export function describeCondition(
  { kind, column: name = "", latest_by: by, lower = "", upper = "" }: Condition,
  titles: Titles = {},
): string {
  const column = titles[name] ?? name;
  const row = by === undefined ? "" : ` in the latest row by ${titles[by] ?? by}`;
  switch (kind) {
    case "above":
      return `${column} is above ${upper}${row}`;
    case "below":
      return `${column} is below ${lower}${row}`;
    case "outside":
      return `${column} is below ${lower} or above ${upper}${row}`;
    default:
      return conditionNames[kind];
  }
}

/** What to send so that an alert reads the latest row by a column, and everything else stays. */
export const checkLatest = (
  { name, condition, schedule, repeat, include, destinations }: AlertInput,
  by: string,
): AlertInput => ({ name, condition: { ...condition, latest_by: by }, schedule, repeat, include, destinations });

/** The same to go on with the first row, and not be asked about it again. */
export const keepFirst = ({ name, condition, schedule, repeat, include, destinations }: AlertInput): AlertInput => ({
  name,
  condition,
  schedule,
  repeat,
  include,
  destinations,
  first_row_meant: true,
});

export const stateNames: Record<Check["state"], string> = {
  normal: "Normal",
  triggered: "Triggered",
  failed: "Check failed",
  cancelled: "Cancelled",
};
export const stateTones: Record<Check["state"], "success" | "danger" | "warning" | "neutral"> = {
  normal: "success",
  triggered: "danger",
  failed: "warning",
  cancelled: "neutral",
};

/** "593 on Dec 2026", or an empty text without a value. */
export const describeRead = ({ value, date = null }: Pick<Outcome, "value" | "date">) =>
  value === null ? "" : date === null ? value : `${value} on ${date}`;

/** "pieces: 12 in the first row", "pieces: 593 on Dec 2026" or "Rows: 3", or an empty text without a value. */
export function describeValue(
  { kind, column = "", latest_by: by }: Condition,
  read: Pick<Outcome, "value" | "date">,
  titles: Titles = {},
): string {
  if (read.value === null || !comparesNumber(kind)) {
    return read.value === null ? "" : `Rows: ${read.value}`;
  }
  const row = by !== undefined ? "" : typeof read.date === "string" ? ", the first row" : " in the first row";
  return `${titles[column] ?? column}: ${describeRead(read)}${row}`;
}

/** What a try found, as a sentence. */
export function describeFinding(
  condition: Condition,
  { state, problem, ...read }: Outcome,
  titles: Titles = {},
): string {
  const met = {
    normal: "The condition is not met now.",
    triggered: "The condition is met now.",
    failed: "Plotgres cannot tell whether the condition is met.",
  }[state];
  return [met, read.value === null ? "" : `${describeValue(condition, read, titles)}.`, problem ?? ""]
    .filter((part) => part !== "")
    .join(" ");
}

const pauses = [60, 240, 1440, 10080];

function describeMinutes(minutes: number): string {
  for (const [size, one] of [
    [1440, "day"],
    [60, "hour"],
  ] as const) {
    if (minutes % size === 0) {
      return minutes === size ? `1 ${one}` : `${String(minutes / size)} ${one}s`;
    }
  }
  return `${String(minutes)} minutes`;
}

export const pauseOptions = (chosen: number) =>
  [...new Set([...pauses, chosen])]
    .sort((a, b) => a - b)
    .map((minutes) => ({ value: String(minutes), label: describeMinutes(minutes) }));

export const repeatNames: Record<Repetition["kind"], string> = {
  once: "Once, until it is normal again",
  every_check: "At every check",
  after_pause: "Again after a pause",
};

/** Says which messages the limit of a day left out, or is an empty text. */
const describeDropped = (dropped: number) =>
  dropped === 0
    ? ""
    : `${dropped === 1 ? "1 message was" : `${String(dropped)} messages were`} not sent, because all alerts of a person together send at most 200 a day`;

/** What stands beside the state: since when, why not, or that it is quiet. */
export function describeState({
  condition,
  titles,
  state_since: since,
  last_check: last,
  muted_until: muted,
}: Alert): string {
  return [
    since === null ? "" : `Since ${describeTime(since)}`,
    last === null ? "" : describeValue(condition, last, titles),
    last?.problem ?? "",
    describeDropped(last?.dropped ?? 0),
    muted === null ? "" : `Muted until ${describeTime(muted)}`,
  ]
    .filter((part) => part !== "")
    .map((part) => part.replace(/\.$/, ""))
    .join(". ");
}

/** What became of the messages about a check, one text for each. */
export function describeMessages({ notified, dropped, messages }: CheckWithMessages): readonly string[] {
  const made =
    messages.length === 0
      ? [notified ? "Notifications created" : "No notifications sent"]
      : messages.map(describeMessage);
  return dropped === 0 ? made : [...made, describeDropped(dropped)];
}
