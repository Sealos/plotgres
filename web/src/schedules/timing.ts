import { useState } from "react";

import type { Frequency, ScheduleTimes } from "../api/types";
import { ownTimeZone } from "./words";

/** The choices of the form. An hour is an interval for the server. */
export type Choice = Frequency | "hourly";

const choiceOf = ({ frequency, interval_minutes }: ScheduleTimes): Choice =>
  interval_minutes === 60 ? "hourly" : frequency;

type Fields = Required<Omit<ScheduleTimes, "frequency">>;

/** What the server gets, only with the fields of its frequency. */
function toTimes(choice: Choice, { interval_minutes, time, weekdays, month_day, time_zone }: Fields): ScheduleTimes {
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

/** The fields to which the refusals of the server belong. */
export const timingRefusals = {
  invalid_time: "time",
  invalid_time_zone: "timeZone",
  invalid_weekdays: "weekdays",
  invalid_month_day: "monthDay",
};

export type Timing = ReturnType<typeof useTiming>;

/** When something runs, while it is edited. TimingFields shows it. */
export function useTiming(saved: ScheduleTimes | null, initial: Choice = "daily") {
  const [choice, setChoice] = useState<Choice>(saved === null ? initial : choiceOf(saved));
  const [fields, setFields] = useState<Fields>({
    // An hour has a choice of its own.
    interval_minutes:
      saved?.interval_minutes === undefined || saved.interval_minutes === 60 ? 15 : saved.interval_minutes,
    time: saved?.time ?? "07:00",
    weekdays: saved?.weekdays ?? [1, 2, 3, 4, 5],
    month_day: saved?.month_day ?? 1,
    time_zone: saved?.time_zone ?? ownTimeZone(),
  });
  const times = toTimes(choice, fields);
  const isTimed = times.frequency !== "interval";
  /** What is missing, by the name of its field. */
  const problems = (): Record<string, string> => ({
    ...(isTimed && fields.time === "" ? { time: "Enter a time, for example 07:00." } : {}),
    ...(choice === "weekly" && fields.weekdays.length === 0 ? { weekdays: "Choose at least one day." } : {}),
  });
  return {
    choice,
    setChoice,
    fields,
    set: (changes: Partial<Fields>) => {
      setFields((before) => ({ ...before, ...changes }));
    },
    times,
    isTimed,
    problems,
  };
}
