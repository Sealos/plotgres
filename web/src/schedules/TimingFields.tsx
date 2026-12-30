import { Checkbox, Select, TextField } from "../ui";
import { DueWorkHint } from "./DueWork";
import styles from "./schedules.module.css";
import type { Choice, Timing } from "./timing";
import { TimeZoneField } from "./TimeZoneField";
import { dayNames, describeSchedule } from "./words";

const choices: readonly { value: Choice; label: string }[] = [
  { value: "interval", label: "Every few minutes" },
  { value: "hourly", label: "Every hour" },
  { value: "daily", label: "Every day" },
  { value: "weekly", label: "On chosen days" },
  { value: "monthly", label: "Every month" },
];
const minutes = [5, 10, 15, 30];

/** Those that the server accepts, with the chosen one, which can come from the API. */
const intervalsFrom = (least: number, chosen: number) =>
  [...new Set([...minutes, chosen])].filter((value) => value >= least).sort((a, b) => a - b);

export function TimingFields({
  timing: { choice, setChoice, fields, set, isTimed },
  label = "Run it",
  autoFocus = false,
  leastMinutes = 5,
}: {
  timing: Timing;
  label?: string;
  autoFocus?: boolean;
  /** The shortest interval that the server accepts for this kind of job. */
  leastMinutes?: number;
}) {
  const intervals = intervalsFrom(leastMinutes, fields.interval_minutes);
  return (
    <>
      <Select
        name="frequency"
        label={label}
        data-autofocus={autoFocus || undefined}
        options={choices.flatMap((option) =>
          option.value !== "interval" || leastMinutes < 60
            ? [option]
            : intervals.length === 0
              ? []
              : [{ ...option, label: "At another interval" }],
        )}
        value={choice}
        onChange={(event) => {
          setChoice(event.target.value as Choice);
        }}
      />
      {choice === "interval" && (
        <Select
          name="minutes"
          label="Minutes between two runs"
          value={String(fields.interval_minutes)}
          onChange={(event) => {
            set({ interval_minutes: Number(event.target.value) });
          }}
          options={intervals.map((value) => ({ value: String(value), label: String(value) }))}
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
          onChange={(event) => {
            set({ month_day: Number(event.target.value) });
          }}
          options={Array.from({ length: 31 }, (_, index) => ({
            value: String(index + 1),
            label: index === 30 ? "Last day" : String(index + 1),
          }))}
          {...(fields.month_day > 28 && fields.month_day < 31
            ? { hint: "In a shorter month, it runs on the last day." }
            : {})}
        />
      )}
      {isTimed && (
        <>
          <TextField
            name="time"
            label="Time"
            type="time"
            value={fields.time}
            onChange={(event) => {
              set({ time: event.target.value.slice(0, 5) });
            }}
          />
          <TimeZoneField
            value={fields.time_zone}
            onChange={(zone) => {
              set({ time_zone: zone });
            }}
          />
        </>
      )}
      <DueWorkHint />
    </>
  );
}

/** What the fields mean together, once nothing is missing. An interval already says it in its field. */
export const TimingWords = ({ timing }: { timing: Timing }) =>
  timing.isTimed &&
  Object.keys(timing.problems()).length === 0 && (
    <p role="status">
      <strong>{describeSchedule(timing.times)}</strong>
    </p>
  );
