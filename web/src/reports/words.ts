import { describeMessage } from "../settings/deliveries";
import type { Omission, ReportRun, ReportRunDetails } from "./types";

type Tone = "success" | "danger" | "warning";

/** What became of a run, in a word. */
export function outcomeOf({ problem, missing, missed, dropped }: Omit<ReportRun, "id" | "ran_at">): {
  name: string;
  tone: Tone;
} {
  if (missed) {
    return { name: "Missed", tone: "danger" };
  }
  if (problem !== null) {
    return { name: "Not sent", tone: "danger" };
  }
  return missing > 0 || dropped > 0 ? { name: "Incomplete", tone: "warning" } : { name: "Complete", tone: "success" };
}

const describeDropped = (dropped: number) =>
  dropped === 0
    ? ""
    : `${dropped === 1 ? "1 message was" : `${String(dropped)} messages were`} not sent, because all reports of a person together send at most 200 a day`;

/** What stands below that: why, and how much is missing. */
export const describeRun = ({ problem, missing, dropped }: Omit<ReportRun, "id" | "ran_at">): readonly string[] =>
  [
    problem ?? "",
    missing === 0 ? "" : missing === 1 ? "1 card is missing" : `${String(missing)} cards are missing`,
    problem === null ? describeDropped(dropped) : "",
  ].filter((text) => text !== "");

export const describeOmission = ({ title, reason }: Omission) => `${title ?? "A card that you cannot see"}: ${reason}`;

/** What became of the messages of a run, one text for each. */
export const describeMessages = ({ messages, problem }: ReportRunDetails): readonly string[] =>
  messages.length > 0 ? messages.map(describeMessage) : [problem === null ? "Notifications created" : "Sent to nobody"];

/** "1.5 MB" or "3 KB". */
export const describeSize = (bytes: number) =>
  bytes >= 1_000_000 ? `${(bytes / 1_000_000).toFixed(1)} MB` : `${String(Math.max(1, Math.round(bytes / 1000)))} KB`;
