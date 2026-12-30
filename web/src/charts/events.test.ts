import { describe, expect, it } from "vitest";

import { resultFromColumns, type ResultColumn } from "../results/resultSet";
import { missingEvents, canShowEvents, type ChartEvent, groupEvents, placeEvents } from "./events";
import { prepareChart, type SeriesChart } from "./model";

function chartOf(
  type: "line" | "bar",
  column: Omit<ResultColumn, "name">,
  days: readonly (string | null)[],
  timeZone = "Europe/Stockholm",
): SeriesChart {
  const result = resultFromColumns(
    [
      { name: "x", ...column },
      { name: "n", type: "integer" },
    ],
    [days, days.map((_, index) => String(index))],
  );
  const prepared = prepareChart({ ...result, timeZone }, { type, x: "x", series: [{ column: "n" }] });
  if (prepared.state !== "ready" || prepared.chart.type !== type) {
    throw new Error(prepared.state);
  }
  return prepared.chart;
}

const on = (day: string): ChartEvent => ({ name: day, description: "", day });
const at = (time: string): ChartEvent => ({ name: time, description: "", at: time });
const clock = (text: string) => Date.parse(`${text}Z`);
const places = (chart: SeriesChart, ...events: ChartEvent[]) => placeEvents(chart, events).map((placed) => placed.at);

describe("a chart with periods", () => {
  const months = ["2026-01-01", "2026-02-01", "2026-03-01"];

  it("shows an event at the period that it is in, also in the last one", () => {
    const events = [on("2026-01-31"), on("2026-02-01"), on("2026-03-31"), on("2026-04-01"), on("2025-12-31")];
    expect(places(chartOf("line", { type: "date", period: "month" }, months), ...events)).toEqual([
      clock("2026-01-01T00:00"),
      clock("2026-02-01T00:00"),
      clock("2026-03-01T00:00"),
    ]);
    expect(places(chartOf("bar", { type: "date", period: "month" }, months), ...events)).toEqual([0, 1, 2]);
  });

  it("knows the periods that only the dates of SQL tell", () => {
    expect(places(chartOf("bar", { type: "date" }, months), on("2026-02-15"))).toEqual([1]);
  });

  it("begins a week on Monday", () => {
    expect(
      places(
        chartOf("bar", { type: "date", period: "week" }, ["2026-03-02", "2026-03-09"]),
        on("2026-03-08"),
        on("2026-03-09"),
        on("2026-03-15"),
        on("2026-03-16"),
      ),
    ).toEqual([0, 1, 1]);
  });

  it("shows an event of a period without a row between its neighbours", () => {
    expect(
      places(chartOf("bar", { type: "date", period: "month" }, ["2026-01-01", "2026-03-01"]), on("2026-02-15")),
    ).toEqual([0.5]);
    expect(
      places(chartOf("line", { type: "date", period: "month" }, ["2026-01-01", "2026-03-01"]), on("2026-02-15")),
    ).toEqual([clock("2026-02-01T00:00")]);
  });

  it("also has bars with the newest first", () => {
    expect(
      places(
        chartOf("bar", { type: "date", period: "month" }, [...months].reverse()),
        on("2026-01-20"),
        on("2026-03-20"),
      ),
    ).toEqual([2, 0]);
  });

  it("puts a moment on the day that it was in the time zone of the connection", () => {
    const days = ["2026-03-11", "2026-03-12", "2026-03-13"];
    // Half past eleven in the evening in London is the next day in Stockholm.
    expect(places(chartOf("bar", { type: "date" }, days), at("2026-03-11T23:30:00Z"))).toEqual([1]);
    expect(places(chartOf("bar", { type: "date" }, days, "Europe/London"), at("2026-03-11T23:30:00Z"))).toEqual([0]);
    expect(
      places(
        chartOf("bar", { type: "date" }, days, "America/New_York"),
        at("2026-03-12T03:59:00Z"),
        at("2026-03-12T04:00:00Z"),
      ),
    ).toEqual([0, 1]);
  });
});

describe("where the clocks change", () => {
  it("keeps the days apart when one has 23 hours", () => {
    const chart = chartOf("bar", { type: "timestamp with time zone", period: "day" }, [
      "2026-03-28 00:00:00+01",
      "2026-03-29 00:00:00+01",
      "2026-03-30 00:00:00+02",
    ]);
    expect(places(chart, on("2026-03-28"), on("2026-03-29"), on("2026-03-30"))).toEqual([0, 1, 2]);
    expect(
      places(
        chart,
        at("2026-03-28T22:59:00Z"),
        at("2026-03-28T23:00:00Z"),
        at("2026-03-29T21:59:00Z"),
        at("2026-03-29T22:00:00Z"),
      ),
    ).toEqual([0, 1, 1, 2]);
  });

  it("keeps the days apart when one has 25 hours", () => {
    const chart = chartOf("line", { type: "timestamp with time zone", period: "day" }, [
      "2026-10-24 00:00:00+02",
      "2026-10-25 00:00:00+02",
      "2026-10-26 00:00:00+01",
    ]);
    expect(places(chart, on("2026-10-25"), at("2026-10-25T22:59:00Z"), at("2026-10-25T23:00:00Z"))).toEqual([
      clock("2026-10-25T00:00"),
      clock("2026-10-25T00:00"),
      clock("2026-10-26T00:00"),
    ]);
  });

  it("tells the hour that comes twice apart", () => {
    const hours = [
      "2026-10-25 01:00:00+02",
      "2026-10-25 02:00:00+02",
      "2026-10-25 02:00:00+01",
      "2026-10-25 03:00:00+01",
    ];
    expect(
      places(
        chartOf("bar", { type: "timestamp with time zone", period: "hour" }, hours),
        at("2026-10-25T00:30:00Z"),
        at("2026-10-25T01:30:00Z"),
        at("2026-10-25T02:30:00Z"),
      ),
    ).toEqual([1, 2, 3]);
  });

  it("finds a day without a midnight", () => {
    // In Beirut, the clocks go from midnight to one.
    const chart = chartOf(
      "bar",
      { type: "timestamp with time zone", period: "day" },
      ["2026-03-28 00:00:00+02", "2026-03-29 01:00:00+03", "2026-03-30 00:00:00+03"],
      "Asia/Beirut",
    );
    expect(places(chart, on("2026-03-28"), on("2026-03-29"), at("2026-03-28T22:00:00Z"), on("2026-03-30"))).toEqual([
      0, 1, 1, 2,
    ]);
  });
});

describe("a chart of moments", () => {
  const times = ["2026-03-12 08:00:00+01", "2026-03-12 08:07:00+01", "2026-03-12 20:13:00+01"];

  it("shows an event at its time, and a day from the first moment on", () => {
    const chart = chartOf("line", { type: "timestamp with time zone" }, times);
    expect(places(chart, at("2026-03-12T09:30:00Z"))).toEqual([clock("2026-03-12T10:30")]);
    expect(
      places(
        chart,
        on("2026-03-12"),
        on("2026-03-11"),
        on("2026-03-13"),
        at("2026-03-12T06:59:00Z"),
        at("2026-03-12T19:14:00Z"),
      ),
    ).toEqual([clock("2026-03-12T08:00")]);
  });

  it("takes a time without a time zone as the clock of the chart", () => {
    const chart = chartOf(
      "line",
      { type: "timestamp without time zone" },
      times.map((time) => time.slice(0, 19)),
    );
    expect(
      places(chart, { name: "A", description: "", local: "2026-03-12T10:30:00" }, at("2026-03-12T09:45:00Z")),
    ).toEqual([clock("2026-03-12T10:30"), clock("2026-03-12T10:45")]);
  });
});

it("shows no events where the axis has no times, or nobody knows the time zone", () => {
  expect(places(chartOf("bar", { type: "text" }, ["2026-03-11", "2026-03-12"]), on("2026-03-12"))).toEqual([]);
  expect(
    places(chartOf("bar", { type: "date" }, ["2026-03-12", "2026-03-10", "2026-03-11"]), on("2026-03-12")),
  ).toEqual([]);
  expect(
    places(
      chartOf("bar", { type: "date" }, ["2026-03-12"], "Mars/Olympus"),
      at("2026-03-12T10:00:00Z"),
      on("2026-03-12"),
    ),
  ).toEqual([0]);
  expect(
    places(
      chartOf("bar", { type: "date" }, ["2026-03-12"]),
      { name: "A", description: "", at: "nonsense" },
      on("nonsense"),
    ),
  ).toEqual([]);
});

it("shows no events on cohorts, whose axis counts periods, also when they are lines", () => {
  const columns = [
    ["cohort", "date"],
    ["people_in_cohort", "bigint"],
    ["periods_later", "integer"],
    ["people", "bigint"],
    ["percent", "numeric"],
    ["is_over", "boolean"],
  ].map(([name = "", type = ""]) => ({ name, type }));
  const result = resultFromColumns(columns, [
    ["2026-01-01", "2026-01-01", "2026-02-01"],
    ["4", "4", "2"],
    ["0", "1", "0"],
    ["4", "2", "2"],
    ["100", "50", "100"],
    ["t", "t", "t"],
  ]);
  for (const type of ["line", "bar"] as const) {
    const prepared = prepareChart(
      { ...result, timeZone: "UTC" },
      { type, x: "periods_later", group: "cohort", combine: "sum", series: [{ column: "percent" }] },
    );
    expect(prepared.state).toBe("ready");
    expect(prepared.state === "ready" && canShowEvents(prepared.chart as SeriesChart)).toBe(false);
    expect(prepared.state === "ready" && placeEvents(prepared.chart as SeriesChart, [on("2026-01-15")])).toEqual([]);
  }
});

it("joins events that are close to each other, and names all of them", () => {
  const placed = placeEvents(chartOf("bar", { type: "date" }, ["2026-03-10", "2026-03-11", "2026-03-12"]), [
    on("2026-03-12"),
    on("2026-03-10"),
    on("2026-03-11"),
  ]);
  const groups = groupEvents(
    placed.map((each) => ({ left: each.at * 20, placed: each })),
    24,
  );
  expect(groups.map(({ left, events }) => [left, events.map(({ event }) => event.name)])).toEqual([
    [0, ["2026-03-10", "2026-03-11"]],
    [40, ["2026-03-12"]],
  ]);
});

it("says on paper which events are missing", () => {
  expect(missingEvents()).toEqual([]);
  expect(missingEvents({ notes: ["Only the latest 2 events are shown."], loading: true })).toEqual([
    "Only the latest 2 events are shown.",
    "Some events were still loading, so they are missing here.",
  ]);
});
