import type { Named, ScheduleOwner, SchedulePause, ScheduleTimes } from "../api/types";
import type { ResultColumn } from "../results/resultSet";
import type { Destination, SentMessage } from "../recipients/recipients";

export type ConditionKind = "above" | "below" | "outside" | "rows" | "no_rows" | "failure";
export type AlertState = "normal" | "triggered" | "failed";

/** When an alert is triggered. The numbers are texts, so that they stay exact. */
export interface Condition {
  kind: ConditionKind;
  column?: string;
  /** A column of dates. The row with the latest one up to now is compared, and without it the first row. */
  latest_by?: string;
  lower?: string;
  upper?: string;
}

export interface Repetition {
  kind: "once" | "every_check" | "after_pause";
  pause_minutes?: number;
}

/** What messages have besides the name of the alert. */
export interface Inclusion {
  question: boolean;
  condition: boolean;
  value: boolean;
}

/** What somebody chooses for an alert. */
export interface AlertInput {
  name: string;
  condition: Condition;
  schedule: ScheduleTimes;
  repeat: Repetition;
  include: Inclusion;
  destinations: readonly Destination[];
  /** The first row is meant, also if it is the oldest. Absent from older servers. */
  first_row_meant?: boolean;
}

export interface Outcome {
  state: AlertState;
  value: string | null;
  /** That of the row with the value, for people. */
  date?: string | null;
  /** Why there is no answer, or why the question failed. */
  problem: string | null;
}

/** What a try found, and the columns that the result has. */
export interface Finding extends Outcome {
  /** Absent from servers of version 0.2.0. */
  fields?: readonly ResultColumn[];
  /** A column by which the first row is the oldest, although the alert reads it. */
  oldest_by?: string | null;
  /** The column by which the result is a time series. A new alert then reads the latest row. */
  series_by?: string | null;
}

/** A cancelled one says nothing, and the alert keeps its state. */
export interface Check extends Omit<Outcome, "state"> {
  id: string;
  checked_at: string;
  state: AlertState | "cancelled";
  notified: boolean;
  /** How many messages were left out, because the owner had as many as allowed. */
  dropped: number;
}

export interface CheckWithMessages extends Check {
  messages: readonly SentMessage[];
}

export interface Alert extends AlertInput {
  id: string;
  /** null if its owner may not see it any more. */
  question: Named | null;
  owner: ScheduleOwner;
  /** What people read in place of the names of columns, if that differs. */
  titles?: Readonly<Record<string, string>>;
  /** As in a finding, from the last check. Older servers do not have these two. */
  oldest_by?: string | null;
  /** null before the first check. */
  state: AlertState | null;
  state_since: string | null;
  muted_until: string | null;
  paused: SchedulePause | null;
  next_run_at: string;
  last_check: Check | null;
}

export interface QuestionAlerts {
  alerts: readonly Alert[];
  /** Why there cannot be one. */
  refusal: string | null;
  channels: readonly string[];
  may_include_value: boolean;
}
