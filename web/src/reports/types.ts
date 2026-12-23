import type { Named, ScheduleOwner, SchedulePause, ScheduleTimes } from "../api/types";
import type { SentValue } from "../sql/several";
import type { Destination, SentMessage } from "../recipients/recipients";

/** What somebody chooses for a report. */
export interface ReportInput {
  name: string;
  schedule: ScheduleTimes;
  /** The values by the names of the filters. The others have their defaults. */
  filters: Readonly<Record<string, SentValue>>;
  include_files: boolean;
  destinations: readonly Destination[];
}

/** One time that a report ran. */
export interface ReportRun {
  id: string;
  ran_at: string;
  /** Why nothing was sent. */
  problem: string | null;
  /** How many cards could not be included. */
  missing: number;
  /** Whether the next time came before it was done. `ran_at` is then when it should have run. */
  missed: boolean;
  /** How many messages were left out, because the owner had as many as allowed. */
  dropped: number;
}

export interface Omission {
  /** null if the person may not know it. */
  title: string | null;
  reason: string;
}

export interface ReportRunDetails extends ReportRun {
  omitted: readonly Omission[];
  messages: readonly SentMessage[];
}

/** As the lists of all reports have it, without its filters. */
export interface Report extends Omit<ReportInput, "filters"> {
  id: string;
  /** null if the person may not see it any more, or if it is in the archive. */
  dashboard: Named | null;
  owner: ScheduleOwner;
  paused: SchedulePause | null;
  next_run_at: string;
  last_run: ReportRun | null;
}

export interface ReportOnDashboard extends Report, Pick<ReportInput, "filters"> {
  /** How many more filters it has that the person cannot see on the dashboard. */
  lost_filters?: number;
}

export interface DashboardReports {
  reports: readonly ReportOnDashboard[];
  /** Why there cannot be one. */
  refusal: string | null;
  channels: readonly string[];
  /** Whether the person can get a test by email. */
  may_test: boolean;
}

/** What recipients would get. */
export interface ReportPreview {
  title: string;
  html: string;
  text: string;
  files: readonly { name: string; bytes: number }[];
  omitted: readonly Omission[];
}
