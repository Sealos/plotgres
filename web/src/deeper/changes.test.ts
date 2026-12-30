import { describe, expect, it } from "vitest";

import { emptyBuilderDraft } from "../questions/draft";
import { resultFromColumns, type Value } from "../results/resultSet";
import { startWith } from "../builder/definition";
import { amountFormat, extentOf, isCutByFilter, percentOf, readChanged, signed, whereIsIt } from "./changes";
import type { AskedQuestion } from "./steps";

type Row = readonly [value: Value, now: Value, before: Value, groups?: number];
const columns = [
  { name: "value", type: "text" },
  { name: "is_rest", type: "boolean" },
  { name: "now", type: "numeric" },
  { name: "before", type: "numeric" },
  { name: "groups", type: "bigint" },
];
const resultOf = (rows: readonly Row[], truncated = false) =>
  resultFromColumns(
    columns,
    [
      rows.map(([value]) => value),
      rows.map(([, , , groups]) => (groups === undefined ? "f" : "t")),
      rows.map(([, now]) => now),
      rows.map(([, , before]) => before),
      rows.map(([, , , groups = 1]) => String(groups)),
    ],
    truncated,
  );
const changed = (...rows: Row[]) => {
  const found = readChanged(resultOf(rows));
  if (found === undefined) {
    throw new Error("cannot be added up");
  }
  return found;
};
const format = amountFormat();

describe("the parts of a change", () => {
  it("add up to the last digit", () => {
    const found = changed(
      ["IT", "0.3", "0.1"],
      [null, "12345678901234567890.01", "12345678901234567890.02"],
      ["", null, "5"],
      [null, "3", "2", 14],
    );
    expect(found.lines.map(({ change }) => change)).toEqual(["0.2", "-0.01", "-5", "1"]);
    expect([found.now, found.before, found.change]).toEqual([
      "12345678901234567893.31",
      "12345678901234567897.12",
      "-3.81",
    ]);
  });

  it("are nothing if one is no number, or if rows are missing", () => {
    expect(readChanged(resultOf([["IT", "NaN", "1"]]))).toBeUndefined();
    expect(readChanged(resultOf([["IT", "Infinity", "1"]]))).toBeUndefined();
    expect(readChanged(resultOf([["IT", "2", "1"]], true))).toBeUndefined();
  });

  it("are told in a sentence, which never says why", () => {
    const say = (...rows: Row[]) => whereIsIt(changed(...rows), "country", format);
    expect(say(["IT", "640", "1020"], ["ES", "49", "100"], [null, "30", "11", 7])).toBe(
      "The largest part is IT: −380.",
    );
    expect(say(["IT", "1500", "1000"], ["ES", "20", "500"])).toBe(
      "Two parts go against each other: IT: +500 and ES: −480.",
    );
    expect(say(["IT", "10", "0"], ["ES", "0", "4"], ["FR", "0", "3"], ["DE", "0", "3"])).toBe(
      "The largest part is IT: +10. The others make up for it.",
    );
    expect(say(["561", null, "4"], ["52", null, "3"], [null, "656", "1004", 1129])).toBe(
      "The change is spread over many values. The largest single part is 561: −4.",
    );
    expect(say(["IT", "5", "5"], ["ES", "2", "2"])).toBe("No country changed.");
    expect(say([null, "5", "9"])).toBe("All rows have the same country: no country. So this column says nothing more.");
    expect(say(["", "5", "9"], ["ES", "2", "2"])).toBe("The largest part is empty country: −4.");
    expect(say()).toBe("Neither period has any rows.");
  });

  it("are written with a sign and the units of the chart", () => {
    const euros = amountFormat({ prefix: "€", numbers: "compact", decimals: 0 });
    expect(["-1234.50", "19", "0", "0.00"].map((text) => signed(text, euros))).toEqual([
      "−€1,234.50",
      "+€19",
      "€0",
      "€0.00",
    ]);
    expect(percentOf({ change: "-412", before: "1520" })).toBe("−27%");
    expect(percentOf({ change: "5", before: "1000" })).toBe("+0.5%");
    expect(percentOf({ change: "10", before: "-20" })).toBe("+50%");
    expect(percentOf({ change: "10", before: "0" })).toBeUndefined();
  });

  it("say more by a column where a few values have the change", () => {
    const score = (...rows: Row[]) => changed(...rows).score;
    const concentrated = score(["IT", "620", "1000"], ["ES", "1000", "1000"], ["FR", "980", "1000"]);
    const even = score(["web", "1300", "1500"], ["shop", "1300", "1500"]);
    const only = score(["paid", "2600", "3000"]);
    const against = score(["new", "3000", "1500"], ["old", "-400", "1500"]);
    expect(even).toBe(0);
    expect(only).toBe(0);
    expect(concentrated).toBeGreaterThan(100);
    expect(against).toBeGreaterThan(concentrated);
    // Without anything before, those that are not alike say more.
    expect(score(["a", "10", null], ["b", "10", null])).toBe(0);
    expect(score(["a", "20", null], ["b", "0", null])).toBeGreaterThan(0);
    // Below zero, sizes count.
    expect(score(["a", "-10", "10"], ["b", "10", "-10"])).toBe(40);
  });
});

describe("how much of two periods is compared", () => {
  it.each([
    [["2026-08-01", "2026-07-01"], "month", "2026-09-01", { firstDays: 0 }],
    [
      ["2026-06-01 00:00:00+02", "2026-05-01"],
      "month",
      "2026-06-17",
      { open: "2026-06-01 00:00:00+02", firstDays: 17, withToday: true },
    ],
    [["2026-05-01", "2026-06-01"], "month", "2026-06-17", { open: "2026-06-01", firstDays: 17, withToday: true }],
    // The last day of a period, compared with one that is longer, shorter or as long.
    [["2026-06-01", "2026-05-01"], "month", "2026-06-30", { open: "2026-06-01", firstDays: 30, withToday: true }],
    [["2026-03-01", "2026-02-01"], "month", "2026-03-31", { open: "2026-03-01", firstDays: 28, withToday: false }],
    [["2026-08-01", "2026-07-01"], "month", "2026-08-31", { open: "2026-08-01", firstDays: 0 }],
    [["2026-01-01", "2025-10-01"], "quarter", "2026-03-31", { open: "2026-01-01", firstDays: 90, withToday: true }],
    [["2026-04-01", "2026-01-01"], "quarter", "2026-06-30", { open: "2026-04-01", firstDays: 90, withToday: false }],
    [["2024-01-01", "2023-01-01"], "year", "2024-12-31", { open: "2024-01-01", firstDays: 365, withToday: false }],
    [["2025-01-01", "2024-01-01"], "year", "2025-12-31", { open: "2025-01-01", firstDays: 365, withToday: true }],
    [["2026-01-01", "2025-01-01"], "year", "2026-12-31", { open: "2026-01-01", firstDays: 0 }],
    [["2026-06-01", "2026-05-25"], "week", "2026-06-07", { open: "2026-06-01", firstDays: 0 }],
    [
      ["2026-06-17 09:00:00", "2026-06-17 08:00:00"],
      "hour",
      "2026-06-17",
      { open: "2026-06-17 09:00:00", firstDays: 0 },
    ],
    // The first day.
    [["2026-03-01", "2026-02-01"], "month", "2026-03-01", { open: "2026-03-01", firstDays: 1, withToday: true }],
    [["2026-04-01", "2026-01-01"], "quarter", "2026-04-01", { open: "2026-04-01", firstDays: 1, withToday: true }],
    [["2024-01-01", "2023-01-01"], "year", "2024-01-01", { open: "2024-01-01", firstDays: 1, withToday: true }],
    // Both are over, and one is longer.
    [
      ["2026-03-01", "2026-02-01"],
      "month",
      "2026-04-01",
      { firstDays: 0, longer: { start: "2026-03-01", than: "2026-02-01", days: 3 } },
    ],
    [
      ["2026-02-01 00:00:00+01", "2026-01-01"],
      "month",
      "2026-04-01",
      { firstDays: 0, longer: { start: "2026-01-01", than: "2026-02-01 00:00:00+01", days: 3 } },
    ],
    [
      ["2025-01-01", "2024-01-01"],
      "year",
      "2026-04-01",
      { firstDays: 0, longer: { start: "2024-01-01", than: "2025-01-01", days: 1 } },
    ],
    [["2026-06-01", "2025-06-01"], "month", "2026-05-20", { open: "2026-06-01", hasNotBegun: true, firstDays: 0 }],
    // The other month is shorter, and the count is that of both.
    [["2026-03-01", "2026-02-01"], "month", "2026-03-30", { open: "2026-03-01", firstDays: 28, withToday: false }],
    [["2026-03-01", "2026-02-01"], "month", "2026-03-28", { open: "2026-03-01", firstDays: 28, withToday: true }],
    [["2026-06-01", "2026-07-01"], "month", "2026-06-17", { open: "2026-07-01", hasNotBegun: true, firstDays: 0 }],
    [["2026-06-01", "2026-05-25"], "week", "2026-06-01", { open: "2026-06-01", firstDays: 1, withToday: true }],
    [["2026-06-17", "2026-06-16"], "day", "2026-06-17", { open: "2026-06-17", firstDays: 0 }],
    [["2026-06-17 09:00:00", "2026-06-17 08:00:00"], "hour", "2026-06-18", { firstDays: 0 }],
    [["2024-01-01", "2023-01-01"], "year", "2024-12-30", { open: "2024-01-01", firstDays: 365, withToday: true }],
  ] as const)("%j by %s on %s", (starts, period, today, want) => {
    expect(extentOf(starts, period, today)).toEqual(want);
  });

  it("depends on a filter on the same dates, if it has a value", () => {
    const start = startWith("public", { name: "orders", kind: "table", columns: [] } as never);
    const field = {
      alias: "orders",
      column: "at",
      json_path: [],
      json_type: "" as const,
      json_lenient: false,
      formula: "",
    };
    const asked = (parameter: string, values: AskedQuestion["values"], column = "at"): AskedQuestion => ({
      ...emptyBuilderDraft,
      connectionId: "c1",
      values,
      chart: undefined,
      columns: [],
      parameters: [{ name: "days", label: "", type: "period", default_value: null, required: false }],
      definition: {
        ...start,
        columns: [
          { ...field, time_bucket: "month", aggregate: "", window_function: "", label: "", each_element: false },
        ],
        filters: [
          { ...field, column, operator: "in_period", operands: [], parameter, group: 0, list: "", list_column: "" },
        ],
      },
    });
    expect(isCutByFilter(asked("", {}), { period: 0 })).toBe(true);
    expect(isCutByFilter(asked("days", { days: "last-7-days" }), { period: 0 })).toBe(true);
    expect(isCutByFilter(asked("days", { days: null }), { period: 0 })).toBe(false);
    expect(isCutByFilter(asked("days", {}), { period: 0 })).toBe(false);
    expect(isCutByFilter(asked("", {}, "paid_at"), { period: 0 })).toBe(false);
  });
});
