import { describeTime } from "../schedules/words";
import { describeRecipient } from "../settings/deliveries";
import type { Alert, Check, CheckWithMessages, Condition, ConditionKind, Outcome, Repetition } from "./types";

export const conditionNames: Record<ConditionKind, string> = {
  above: "A number is above a limit",
  below: "A number is below a limit",
  outside: "A number is outside of a range",
  rows: "The question returns rows",
  no_rows: "The question returns no rows",
  failure: "The question fails",
};

export const comparesNumber = (kind: ConditionKind) => kind === "above" || kind === "below" || kind === "outside";

export function describeCondition({ kind, column = "", lower = "", upper = "" }: Condition): string {
  switch (kind) {
    case "above":
      return `${column} is above ${upper}`;
    case "below":
      return `${column} is below ${lower}`;
    case "outside":
      return `${column} is below ${lower} or above ${upper}`;
    default:
      return conditionNames[kind];
  }
}

export const stateNames: Record<Check["state"], string> = { normal: "Normal", triggered: "Triggered", failed: "No answer", cancelled: "Cancelled" };
export const stateTones: Record<Check["state"], "success" | "danger" | "warning" | "neutral"> = { normal: "success", triggered: "danger", failed: "warning", cancelled: "neutral" };

/** "pieces: 12" or "Rows: 3", or an empty text without a value. */
export const describeValue = ({ kind, column = "" }: Condition, value: string | null) =>
  value === null ? "" : `${comparesNumber(kind) ? column : "Rows"}: ${value}`;

/** What a try found, as a sentence. */
export function describeFinding(condition: Condition, { state, value, problem }: Outcome): string {
  const met = { normal: "The condition is not met now.", triggered: "The condition is met now.", failed: "Plotgres cannot tell whether the condition is met." }[state];
  return [met, value === null ? "" : `${describeValue(condition, value)}.`, problem ?? ""].filter((part) => part !== "").join(" ");
}

const pauses = [60, 240, 1440, 10080];

function describeMinutes(minutes: number): string {
  for (const [size, one] of [[1440, "day"], [60, "hour"]] as const) {
    if (minutes % size === 0) {
      return minutes === size ? `1 ${one}` : `${String(minutes / size)} ${one}s`;
    }
  }
  return `${String(minutes)} minutes`;
}

export const pauseOptions = (chosen: number) =>
  [...new Set([...pauses, chosen])].sort((a, b) => a - b).map((minutes) => ({ value: String(minutes), label: describeMinutes(minutes) }));

export const repeatNames: Record<Repetition["kind"], string> = {
  once: "Once, until it is normal again",
  every_check: "At every check",
  after_pause: "Again after a pause",
};

/** Says which messages the limit of a day left out, or is an empty text. */
const describeDropped = (dropped: number) =>
  dropped === 0 ? "" : `${dropped === 1 ? "1 message was" : `${String(dropped)} messages were`} not sent, because all alerts of a person together send at most 200 a day`;

/** What stands beside the state: since when, why not, or that it is quiet. */
export function describeState({ condition, state_since: since, last_check: last, muted_until: muted }: Alert): string {
  return [
    since === null ? "" : `Since ${describeTime(since)}`,
    last === null ? "" : describeValue(condition, last.value),
    last?.problem ?? "",
    describeDropped(last?.dropped ?? 0),
    muted === null ? "" : `Muted until ${describeTime(muted)}`,
  ].filter((part) => part !== "").map((part) => part.replace(/\.$/, "")).join(". ");
}

const messageStates: Record<CheckWithMessages["messages"][number]["status"], string> = { waiting: "waiting", sent: "sent", failed: "not sent", cancelled: "cancelled" };

/** What became of the messages about a check, one text for each. */
export function describeMessages({ notified, dropped, messages }: CheckWithMessages): readonly string[] {
  const made = messages.length === 0
    ? [notified ? "Messages were made" : "Nobody was told"]
    : messages.map(({ status, error, ...to }) => `${describeRecipient(to)}: ${messageStates[status]}${error === undefined ? "" : `. ${error}`}`);
  return dropped === 0 ? made : [...made, describeDropped(dropped)];
}

/** The addresses in a text, separated by lines, commas, semicolons or spaces. */
export const addressesIn = (text: string) => [...new Set(text.split(/[\s,;]+/).filter((address) => address !== ""))];
