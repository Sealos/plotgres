import type { LastRun, QuestionSchedule } from "../api/types";
import type { StoredInfo } from "../runs/run";
import { Badge, Button } from "../ui";
import styles from "./schedules.module.css";
import { describeAge, describeNextRun, describeSchedule, describeTime, withinSentence } from "./words";

/** When a schedule ran last, and how that went. */
export function describeLastRun({ status, failures, scheduled_for }: LastRun): string {
  const when = describeTime(scheduled_for);
  switch (status) {
    case "succeeded":
      return `Last run: ${when}`;
    case "failed":
      return `The run of ${when} failed`;
    case "canceled":
      return `The run of ${when} was stopped`;
    case "replaced":
      return `The run of ${when} did not end before the next one`;
    case "waiting":
      return failures === 0 ? "It runs again soon" : `The run of ${when} failed and is tried again soon`;
    case "running":
      return "Running now";
  }
}

/** How old a stored result is, for a question or a card. `continues` a sentence, such as "51 rows, from 07:00 today". */
export function StoredAge({
  stored: { at, old, problem },
  continues = false,
}: {
  stored: StoredInfo;
  continues?: boolean;
}) {
  return (
    <span title={problem}>
      {continues ? withinSentence(describeAge(at)) : describeAge(at)}
      {old && (
        <>
          {" "}
          <Badge tone="warning">Old</Badge>
        </>
      )}
    </span>
  );
}

/** What a scheduled question shows above its answer: how old it is, and when it runs. */
export function ScheduleStrip({
  schedule,
  stored,
  onChange,
}: {
  /** Absent until it is loaded. */
  schedule: QuestionSchedule | undefined;
  /** Of the answer on the screen. Absent if it is not a stored one. */
  stored: StoredInfo | undefined;
  /** Absent for people who may not change it. */
  onChange?: (() => void) | undefined;
}) {
  const lastRun = schedule?.last_run ?? undefined;
  const problem = stored?.problem ?? lastRun?.error ?? undefined;
  return (
    <div className={styles.strip} role="group" aria-label="Schedule">
      {stored !== undefined && (
        <strong>
          <StoredAge stored={stored} />
        </strong>
      )}
      {schedule?.schedule != null && <span>{describeSchedule(schedule.schedule)}</span>}
      {schedule?.paused != null ? (
        <span>{`Paused. ${schedule.paused.reason}`}</span>
      ) : schedule?.owner?.active === false ? (
        <span>Paused, because its owner was deactivated.</span>
      ) : (
        schedule?.schedule != null &&
        schedule.next_run_at !== null && <span>{describeNextRun(schedule.next_run_at, schedule.schedule)}</span>
      )}
      {lastRun !== undefined && <span>{describeLastRun(lastRun)}</span>}
      {onChange !== undefined && (
        <Button variant="quiet" onClick={onChange}>
          Change schedule
        </Button>
      )}
      {problem !== undefined && <p className={styles.problem}>{problem}</p>}
    </div>
  );
}
