import { useState } from "react";

import { describeError, toFormErrors } from "../api/failures";
import type { Frequency, QuestionSchedule, ScheduleTimes } from "../api/types";
import { useResource } from "../api/useResource";
import { useLatest } from "../app/late";
import { ResourceView } from "../app/ResourceView";
import { useSession } from "../session/session";
import { Button, Checkbox, Dialog, Form, type FormErrors, FormFields, Select, TextField, useToast } from "../ui";
import { describeLastRun } from "./ScheduleStrip";
import styles from "./schedules.module.css";
import { dayNames, describeNextRun, describeSchedule, ownTimeZone } from "./words";

export const schedulePath = (questionId: string) => `/api/questions/${questionId}/schedule`;

interface ScheduleDialogProps {
  open: boolean;
  questionId: string;
  onClose: () => void;
  /** With the schedule as it is now. Its `schedule` is null if it was removed. */
  onChanged: (schedule: QuestionSchedule) => void;
}

/** When a question runs. Without a schedule, its results are not stored. */
export function ScheduleDialog({ open, onClose, ...props }: ScheduleDialogProps) {
  return (
    <Dialog open={open} title="Schedule" onClose={onClose}>
      {open && <Loaded {...props} onClose={onClose} />}
    </Dialog>
  );
}

function Loaded({ questionId, ...props }: Omit<ScheduleDialogProps, "open">) {
  const schedule = useResource<QuestionSchedule>(schedulePath(questionId));
  return (
    <ResourceView resource={schedule} loading="Loading the schedule" failed="The schedule could not be loaded">
      {(data) => <ScheduleForm {...props} questionId={questionId} current={data} />}
    </ResourceView>
  );
}

/** The choices of the form. An hour is an interval for the server. */
type Choice = Frequency | "hourly";
const choices: readonly { value: Choice; label: string }[] = [
  { value: "interval", label: "Every few minutes" },
  { value: "hourly", label: "Every hour" },
  { value: "daily", label: "Every day" },
  { value: "weekly", label: "On chosen days" },
  { value: "monthly", label: "Every month" },
];
const minutes = [5, 10, 15, 30];

const choiceOf = ({ frequency, interval_minutes }: ScheduleTimes): Choice => (interval_minutes === 60 ? "hourly" : frequency);

/** What the server gets, only with the fields of its frequency. */
function toTimes(choice: Choice, { interval_minutes, time, weekdays, month_day, time_zone }: Required<Omit<ScheduleTimes, "frequency">>): ScheduleTimes {
  switch (choice) {
    case "interval":
      return { frequency: "interval", interval_minutes };
    case "hourly":
      return { frequency: "interval", interval_minutes: 60 };
    case "daily":
      return { frequency: "daily", time, time_zone };
    case "weekly":
      return { frequency: "weekly", time, time_zone, weekdays };
    case "monthly":
      return { frequency: "monthly", time, time_zone, month_day };
  }
}

function ScheduleForm({ questionId, current, onClose, onChanged }: Omit<ScheduleDialogProps, "open"> & { current: QuestionSchedule }) {
  const { api, user } = useSession();
  const toast = useToast();
  const requests = useLatest();
  const { schedule: saved, owner, refusal } = current;
  const [choice, setChoice] = useState<Choice>(saved === null ? "daily" : choiceOf(saved));
  const [fields, setFields] = useState({
    interval_minutes: saved?.interval_minutes ?? 15,
    time: saved?.time ?? "07:00",
    weekdays: saved?.weekdays ?? [1, 2, 3, 4, 5],
    month_day: saved?.month_day ?? 1,
    time_zone: saved?.time_zone ?? ownTimeZone(),
  });
  const set = (changes: Partial<typeof fields>) => { setFields((before) => ({ ...before, ...changes })); };
  const [pending, setPending] = useState<"save" | "remove">();
  const [errors, setErrors] = useState<FormErrors>();
  const times = toTimes(choice, fields);
  const isTimed = times.frequency !== "interval";
  const isWhole = !isTimed || (fields.time !== "" && (choice !== "weekly" || fields.weekdays.length > 0));

  async function send(action: "save" | "remove") {
    const signal = requests.begin();
    setPending(action);
    try {
      const next = action === "save"
        ? await api.request<QuestionSchedule>(schedulePath(questionId), { method: "PUT", body: times })
        : await api.request(schedulePath(questionId), { method: "DELETE" }).then((): QuestionSchedule => ({ ...current, schedule: null, result: null }));
      toast("success", action === "save" ? "The schedule was saved." : "The schedule and its stored result were removed.");
      onChanged(next);
      if (!signal.aborted) {
        onClose();
      }
    } catch (error) {
      if (signal.aborted) {
        toast("error", `The schedule was not changed. ${describeError(error)}`);
      } else {
        setErrors(toFormErrors(error, { invalid_time: "time", invalid_time_zone: "timeZone", invalid_weekdays: "weekdays", invalid_month_day: "monthDay" }));
      }
    }
    setPending(undefined);
  }

  const remove = saved !== null && (
    <Button variant="quiet" pending={pending === "remove"} onClick={() => { void send("remove"); }}>Remove schedule</Button>
  );
  if (refusal !== null) {
    return (
      <>
        <p>{refusal}</p>
        <div>{remove} <Button onClick={onClose}>Close</Button></div>
      </>
    );
  }
  return (
    <Form
      pending={pending !== undefined}
      errors={errors}
      validate={() => ({
        ...(isTimed && fields.time === "" ? { time: "Enter a time, for example 07:00." } : {}),
        ...(choice === "weekly" && fields.weekdays.length === 0 ? { weekdays: "Choose at least one day." } : {}),
      })}
      onSubmit={() => { void send("save"); }}
    >
      <p>
        The question runs with your access, and its result is stored, encrypted. Everyone who can open the question sees it at once, also on dashboards.
        {" "}Only the default values of its parameters are used.
      </p>
      {saved !== null && <ScheduleFacts schedule={current} />}
      <FormFields saving={pending !== undefined}>
        <Select
          name="frequency"
          label="Run it"
          data-autofocus
          options={choices}
          value={choice}
          onChange={(event) => { setChoice(event.target.value as Choice); }}
        />
        {choice === "interval" && (
          <Select
            name="minutes"
            label="Minutes between two runs"
            value={String(fields.interval_minutes)}
            onChange={(event) => { set({ interval_minutes: Number(event.target.value) }); }}
            options={[...new Set([...minutes, fields.interval_minutes])].sort((a, b) => a - b).map((value) => ({ value: String(value), label: String(value) }))}
          />
        )}
        {choice === "weekly" && (
          <div className={styles.days} role="group" aria-label="Days">
            {dayNames.map((name, index) => (
              <Checkbox
                key={name}
                // The first one has the error of all.
                name={index === 0 ? "weekdays" : name}
                label={name}
                checked={fields.weekdays.includes(index + 1)}
                onChange={(event) => {
                  const others = fields.weekdays.filter((day) => day !== index + 1);
                  set({ weekdays: event.target.checked ? [...others, index + 1].sort((a, b) => a - b) : others });
                }}
              />
            ))}
          </div>
        )}
        {choice === "monthly" && (
          <Select
            name="monthDay"
            label="Day of the month"
            value={String(fields.month_day)}
            onChange={(event) => { set({ month_day: Number(event.target.value) }); }}
            options={Array.from({ length: 31 }, (_, index) => ({ value: String(index + 1), label: index === 30 ? "Last day" : String(index + 1) }))}
            {...(fields.month_day > 28 && fields.month_day < 31 ? { hint: "In a shorter month, it runs on the last day." } : {})}
          />
        )}
        {isTimed && (
          <>
            <TextField name="time" label="Time" type="time" value={fields.time} onChange={(event) => { set({ time: event.target.value.slice(0, 5) }); }} />
            <Select
              name="timeZone"
              label="Time zone"
              value={fields.time_zone}
              onChange={(event) => { set({ time_zone: event.target.value }); }}
              options={timeZones(fields.time_zone).map((value) => ({ value, label: value.replaceAll("_", " ") }))}
            />
          </>
        )}
      </FormFields>
      {isWhole && <p role="status"><strong>{describeSchedule(times)}</strong></p>}
      {owner !== null && owner.id !== user.id && <p>{`${owner.name} owns this schedule. If you save it, it runs with your access and belongs to you.`}</p>}
      <div>
        <Button type="submit" variant="primary" pending={pending === "save"}>Save schedule</Button>{" "}
        {remove}{" "}
        <Button variant="quiet" onClick={onClose}>Cancel</Button>
      </div>
    </Form>
  );
}

/** Those that the browser knows, and the chosen one. */
const timeZones = (chosen: string) => [...new Set(["UTC", ...Intl.supportedValuesOf("timeZone"), chosen])].sort();

function ScheduleFacts({ schedule: { schedule, owner, next_run_at, paused, last_run } }: { schedule: QuestionSchedule }) {
  return (
    <ul className={styles.facts}>
      {owner !== null && <li>{`Runs with the access of ${owner.name}${owner.active ? "" : ", who was deactivated, so it stands still"}`}</li>}
      {paused !== null ? <li>{`Paused. ${paused.reason}`}</li> : schedule !== null && next_run_at !== null && <li>{describeNextRun(next_run_at, schedule)}</li>}
      {last_run !== null && <li>{describeLastRun(last_run)}{last_run.error !== null && `: ${last_run.error}`}</li>}
    </ul>
  );
}
