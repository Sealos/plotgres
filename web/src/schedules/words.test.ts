import { describe, expect, it } from "vitest";

import type { ScheduleTimes } from "../api/types";
import { describeAge, describeNextRun, describeSchedule, describeTime } from "./words";

const at = { time: "07:00", time_zone: "Europe/Rome" };

describe("a schedule in words", () => {
  it.each<[ScheduleTimes, string]>([
    [{ frequency: "interval", interval_minutes: 5 }, "Every 5 minutes"],
    [{ frequency: "interval", interval_minutes: 90 }, "Every 90 minutes"],
    [{ frequency: "interval", interval_minutes: 60 }, "Every hour"],
    [{ frequency: "interval", interval_minutes: 720 }, "Every 12 hours"],
    [{ frequency: "daily", ...at }, "Every day at 07:00, Europe/Rome"],
    [{ frequency: "weekly", weekdays: [1, 2, 3, 4, 5], ...at }, "Every weekday at 07:00, Europe/Rome"],
    [{ frequency: "weekly", weekdays: [1, 2, 3, 4, 5, 6, 7], ...at }, "Every day at 07:00, Europe/Rome"],
    [{ frequency: "weekly", weekdays: [1, 3, 5], ...at }, "Every Monday, Wednesday, and Friday at 07:00, Europe/Rome"],
    [{ frequency: "weekly", weekdays: [7], ...at }, "Every Sunday at 07:00, Europe/Rome"],
    [{ frequency: "monthly", month_day: 1, ...at }, "On day 1 of every month at 07:00, Europe/Rome"],
    [{ frequency: "monthly", month_day: 31, ...at }, "On the last day of every month at 07:00, Europe/Rome"],
  ])("%o", (schedule, words) => {
    expect(describeSchedule(schedule)).toBe(words);
  });

  it("says when, where the reader is", () => {
    const now = new Date(2026, 2, 10, 9, 30).getTime();
    const time = (...parts: [number, number, number, number, number]) => new Date(...parts).toISOString();
    expect(describeAge(time(2026, 2, 10, 7, 0), now)).toBe("From 07:00 today");
    expect(describeAge(time(2026, 2, 9, 23, 5), now)).toBe("From 23:05 yesterday");
    expect(describeAge(time(2026, 1, 3, 7, 0), now)).toBe("From 07:00 on Feb 3");
    expect(describeAge(time(2025, 11, 31, 7, 0), now)).toBe("From 07:00 on Dec 31, 2025");
    expect(describeTime(time(2026, 2, 11, 7, 0), now)).toBe("tomorrow at 07:00");
    expect(describeTime(time(2026, 2, 12, 7, 0), now)).toBe("Mar 12 at 07:00");
    expect(describeNextRun(time(2026, 2, 11, 7, 0), { time: "07:00" }, now)).toBe("Next run: tomorrow at 07:00");
    expect(describeNextRun(time(2026, 2, 11, 7, 0), { time: "13:00" }, now)).toBe(
      "Next run: tomorrow at 07:00, your time",
    );
    expect(describeNextRun(time(2026, 2, 10, 9, 35), {}, now)).toBe("Next run: today at 09:35");
  });
});
