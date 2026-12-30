import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { type Period, type ResultColumn, resultFromColumns, type ResultSet, type Value } from "../results/resultSet";
import { momentOf } from "../results/timeline";
import { suggestChart } from "../questions/visualization";
import { Bars } from "./Bars";
import { Chart } from "./Chart";
import {
  type ChartSpec,
  averagedNote,
  averagedSeries,
  describeChart,
  goingOnNote,
  latestOf,
  prepareChart,
  type SeriesChart,
} from "./model";
import { shortNames } from "./names";
import { type ChartColors, seriesOption } from "./options";
import { periodOf } from "./periods";

const month: ResultColumn = {
  name: "ordered_at_month",
  type: "timestamp with time zone",
  title: "Month of ordered at",
  period: "month",
};
const count: ResultColumn = { name: "count", type: "bigint", title: "Number of rows" };
const country: ResultColumn = { name: "country", type: "text" };
const line: ChartSpec = { type: "line", x: "ordered_at_month", series: [{ column: "count" }] };
const isGoingOn = (text: Value, period: Period, time: Pick<ResultSet, "timeZone" | "askedAt">) =>
  momentOf(time).isGoingOn(text, period);
const at = (text: string) => Date.parse(text);

const resultOf = (
  columns: readonly ResultColumn[],
  rows: readonly (readonly Value[])[],
  changes: Partial<ResultSet> = {},
): ResultSet => ({
  ...resultFromColumns(
    columns,
    columns.map((_, index) => rows.map((row) => row[index] ?? null)),
  ),
  ...changes,
});
const months = [
  ["2026-10-01 00:00:00+02", "851"],
  ["2026-11-01 00:00:00+01", "812"],
  ["2026-12-01 00:00:00+01", "593"],
];

function prepared(result: ResultSet, spec: ChartSpec) {
  const ready = prepareChart(result, spec);
  if (
    ready.state !== "ready" ||
    (ready.chart.type !== "line" && ready.chart.type !== "bar" && ready.chart.type !== "area")
  ) {
    throw new Error(ready.state);
  }
  return { ...ready, chart: ready.chart };
}

const colors: ChartColors = {
  series: { 1: "a", 2: "b", 3: "c", 4: "d", 5: "e", 6: "f", 7: "g", 8: "h", other: "o" },
  surface: "s",
  text: "t",
  muted: "m",
  line: "l",
  axis: "x",
  font: "f",
};

describe("a period that is not over yet", () => {
  const during = { timeZone: "Europe/Rome", askedAt: at("2026-12-23T12:00:00Z") };

  it("is named, and the latest value has the one before beside it", () => {
    const { chart } = prepared(resultOf([month, count], months, during), line);
    expect(chart.goingOn).toBe(2);
    expect(latestOf(chart)).toEqual({ value: "593", at: "Dec 2026", before: { value: "812", at: "Nov 2026" } });
    expect(goingOnNote(chart)).toBe("Dec 2026 is not over yet, so its values can still change.");
    expect(describeChart(chart, new Set())).toContain(
      "Line chart of Number of rows by Month of ordered at, with 3 points. Dec 2026 is not over yet",
    );
  });

  it("is named as a period also in SQL, where the dates tell it", () => {
    const { chart } = prepared(
      resultOf(
        [{ name: "month", type: "date" }, count],
        [
          ["2026-10-01", "1"],
          ["2026-11-01", "2"],
          ["2026-12-01", "3"],
        ],
        during,
      ),
      { ...line, x: "month" },
    );
    expect(goingOnNote(chart)).toMatch(/^Dec 2026 is not over yet/);
    expect(latestOf(chart)?.before?.at).toBe("Nov 2026");
    const weeks = prepared(
      resultOf(
        [{ name: "week", type: "date" }, count],
        [
          ["2026-12-07", "1"],
          ["2026-12-14", "2"],
          ["2026-12-21", "3"],
        ],
        during,
      ),
      { ...line, x: "week" },
    ).chart;
    expect(goingOnNote(weeks)).toMatch(/^The week of .*21.* is not over yet/);
  });

  it("is over when the next one began, and unknown in a result that was cut", () => {
    const after = prepared(
      resultOf([month, count], months, { ...during, askedAt: at("2027-01-01T00:00:00Z") }),
      line,
    ).chart;
    expect(after.goingOn).toBeUndefined();
    expect(latestOf(after)).toEqual({ value: "593", at: "Dec 2026" });
    expect(
      prepared(resultOf([month, count], months, { ...during, truncated: true }), line).chart.goingOn,
    ).toBeUndefined();
    expect(prepared(resultOf([month, count], months), line).chart.goingOn).toBeUndefined();
  });

  it("begins and ends in the time zone of the connection, not of the browser", () => {
    const newYear = { askedAt: at("2026-12-31T23:30:00Z") }; // 00:30 in Rome.
    expect(isGoingOn("2026-12-01", "month", { ...newYear, timeZone: "Europe/Rome" })).toBe(false);
    expect(isGoingOn("2027-01-01", "month", { ...newYear, timeZone: "Europe/Rome" })).toBe(true);
    expect(isGoingOn("2026-12-01", "month", { ...newYear, timeZone: "America/New_York" })).toBe(true);
    // Without one, or with one that the browser does not know, the offset of the text counts.
    expect(isGoingOn("2027-01-01 00:00:00+01", "month", newYear)).toBe(true);
    expect(isGoingOn("2026-12-01 00:00:00+00", "month", { ...newYear, timeZone: "Nowhere/Else" })).toBe(true);
    // Without an offset either, only what is certain everywhere.
    expect(isGoingOn("2026-12-01", "month", newYear)).toBe(false);
    expect(isGoingOn("2027-01-01", "month", newYear)).toBe(false);
    expect(isGoingOn("2026-12-01", "month", { askedAt: at("2026-12-23T12:00:00Z") })).toBe(true);
    // Weeks begin on Monday.
    expect(isGoingOn("2026-12-28", "week", { ...newYear, timeZone: "UTC" })).toBe(true);
    expect(isGoingOn("2026-12-21", "week", { ...newYear, timeZone: "UTC" })).toBe(false);
  });

  const later: Value[][] = [...months, ["2027-01-01 00:00:00+01", "700"], ["2027-02-01 00:00:00+01", "720"]];

  it("is the latest one, and not what is after now", async () => {
    const result = resultOf([month, count], later, during);
    expect(latestOf(prepared(result, line).chart)).toEqual({
      value: "593",
      at: "Dec 2026",
      before: { value: "812", at: "Nov 2026" },
      hasLater: true,
    });
    const days = resultOf(
      [{ name: "day", type: "date" }, count],
      [
        ["2026-12-20", "1"],
        ["2026-12-22", "2"],
        ["2026-12-30", "3"],
      ],
      during,
    );
    const height = vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(400);
    render(<Chart result={days} spec={{ ...line, x: "day" }} label="Orders" />);
    height.mockRestore();
    expect((await screen.findByText(/^Latest up to now, /)).textContent).toContain("Dec 22, 2026");
    // Nobody knows which one it is if some mean "still valid", or if the limit of the question can hide it.
    const other = (rows: Value[][], changes: Partial<ResultSet> = {}) =>
      latestOf(
        prepared(resultOf([{ name: "day", type: "date" }, count], rows, { ...during, ...changes }), {
          ...line,
          x: "day",
        }).chart,
      );
    expect(
      other([
        ["2026-12-20", "1"],
        ["2026-12-22", "2"],
        ["infinity", "3"],
      ]),
    ).toBeUndefined();
    expect(
      other(
        [
          ["2026-12-20", "1"],
          ["2026-12-22", "2"],
        ],
        { limited: true },
      ),
    ).toBeUndefined();
  });

  it("asks once for the time zone, however many points there are", () => {
    const hours = Array.from({ length: 100_000 }, (_, index) => [
      `${new Date(index * 3_600_000).toISOString().slice(0, 19).replace("T", " ")}+00`,
      String(index),
    ]);
    const result = resultOf([{ name: "hour", type: "timestamp with time zone", period: "hour" }, count], hours, during);
    const clocks = vi.spyOn(Intl, "DateTimeFormat");
    prepared(result, { ...line, x: "hour" });
    expect(clocks.mock.calls.length).toBeLessThan(20);
    clocks.mockRestore();
  });

  it("is named beside a key figure, which says from which row it is wherever it is shown", () => {
    const kpi: ChartSpec = { ...line, type: "kpi" };
    render(<Chart result={resultOf([month, count], months, during)} spec={kpi} label="Orders" />);
    const row = screen.getByText("Oct 2026, the oldest of 3 months");
    expect(row.dataset.warning).toBe("true");
    // Beside the number, and not among the notes below the chart.
    expect(row.closest("figcaption")).toBeNull();
    render(<Chart result={resultOf([month, count], months.toReversed(), during)} spec={kpi} label="Orders" />);
    expect(screen.getByText("Dec 2026, the latest of 3 months").dataset.warning).toBeUndefined();
    expect(
      screen.getByText("Dec 2026 is not over yet, so its values can still change.").closest("figcaption"),
    ).not.toBeNull();
  });

  it("says nothing of other rows before all are there", () => {
    const { container } = render(
      <Chart
        result={resultOf([count], [["20000"]], { partial: true })}
        spec={{ ...line, type: "kpi" }}
        label="Orders"
      />,
    );
    expect(container.textContent).toContain("20,000");
    expect(container.textContent).not.toMatch(/first|more than/);
  });

  it("tells visitors only that there are other values", () => {
    const row = (firstRow: ResultSet["firstRow"]) => {
      const ready = prepareChart(resultOf([count], [["851"]], { firstRow }), { ...line, type: "kpi" });
      return ready.state === "ready" && ready.chart.type === "kpi" ? [ready.chart.row, ready.notes] : undefined;
    };
    expect(row({ place: "oldest" })).toEqual([
      { text: "The oldest of several values", short: ["Oldest of several", "Oldest"], isOldest: true },
      [],
    ]);
    expect(row({})).toEqual([
      { text: "The first of several values", short: ["First of several"], isOldest: false },
      [],
    ]);
    expect(row(undefined)).toEqual([undefined, []]);
  });

  it("says that nothing marks months without rows, and tells how a chart is drawn only while it is made", () => {
    const notes = (type: ChartSpec["type"], ...dates: string[]) =>
      prepared(
        resultOf(
          [month, count],
          dates.map((date) => [date, "1"]),
        ),
        { ...line, type },
      ).notes;
    expect(notes("line", "2026-01-01", "2026-02-01", "2026-05-01")).toEqual([
      "2 months have no rows, and the line goes straight across them.",
    ]);
    expect(notes("bar", "2026-03-01", "2026-01-01")).toEqual(["1 month has no rows and is left out."]);
    expect(notes("line", "2025-12-01", "2026-01-01", "2026-02-01")).toEqual([]);
    const hour: ResultColumn = { name: "ordered_at_month", type: "timestamp with time zone", period: "hour" };
    expect(
      prepared(
        resultOf(
          [hour, count],
          [
            ["2026-03-29 01:00:00+01", "1"],
            ["2026-03-29 03:00:00+02", "2"],
          ],
        ),
        line,
      ).notes,
    ).toEqual([]);

    const groups = resultOf(
      [month, country, count],
      [
        ["2026-01-01", "IT", "1"],
        ["2026-02-01", "IT", "1"],
        ["2026-02-01", "ES", "1"],
      ],
    );
    const chart = (isEdited: boolean) =>
      render(<Chart isEdited={isEdited} result={groups} spec={{ ...line, group: "country" }} label="Orders" />);
    const { unmount } = chart(false);
    expect(screen.queryByText(/no row in the result/)).toBeNull();
    unmount();
    chart(true);
    expect(screen.getByText("1 point has no row in the result, so the line is interrupted there.")).toBeDefined();
  });

  it("is found in SQL if the dates are the starts of periods that follow each other", () => {
    const date: ResultColumn = { name: "d", type: "date" };
    expect(periodOf(date, ["2026-01-01", "2026-02-01", "2026-05-01"])).toBe("month");
    expect(periodOf(date, ["2024-01-01", "2025-01-01", "2026-01-01"])).toBe("year");
    expect(periodOf(date, ["2026-12-07", "2026-12-14", null, "2026-12-21"])).toBe("week");
    expect(periodOf(date, ["2026-12-07", "2026-12-08", "2026-12-21"])).toBe("day");
    expect(
      periodOf({ name: "d", type: "timestamp without time zone" }, [
        "2026-12-07 09:00:00",
        "2026-12-07 10:00:00",
        "2026-12-08 00:00:00",
      ]),
    ).toBe("hour");
    for (const texts of [
      ["2026-01-01", "2026-02-01"],
      ["2026-01-03", "2026-02-09", "2026-05-01"],
      ["2026-12-07 09:12:01", "2026-12-07 10:00:00", "2026-12-08 00:00:00"],
    ]) {
      expect(periodOf({ name: "d", type: "timestamp without time zone" }, texts)).toBeUndefined();
    }
    expect(periodOf({ name: "d", type: "text" }, ["2026-01-01", "2026-02-01", "2026-03-01"])).toBeUndefined();
  });

  const drawn = (spec: ChartSpec, changes: Partial<ResultSet> = during) =>
    seriesOption(prepared(resultOf([month, count], months, changes), spec).chart, new Set(), colors, 600, false)
      .series as unknown as { id: string; data: unknown[]; lineStyle?: { type?: string; width?: number } }[];

  it("is dashed, with the same places in both parts of the line", () => {
    const [whole, rest] = drawn(line);
    const x = months.map(([text = ""]) => at(`${text.slice(0, 10)}T00:00:00Z`));
    expect(whole?.data).toEqual([
      [x[0], 851],
      [x[1], 812],
      [x[2], null],
    ]);
    expect(rest?.data).toEqual([
      [x[0], null],
      [x[1], 812],
      [x[2], 593],
    ]);
    expect(rest?.lineStyle?.type).toBe("dashed");
    expect(drawn(line, {})).toHaveLength(1);
    // It is also if it is not the last point.
    const ahead = seriesOption(
      prepared(resultOf([month, count], later, during), line).chart,
      new Set(),
      colors,
      600,
      false,
    ).series as unknown as { data: [number, number | null][] }[];
    expect(ahead.map(({ data }) => data.map(([, value]) => value))).toEqual([
      [851, 812, null, 700, 720],
      [null, 812, 593, 700, null],
    ]);
    const [bars] = drawn({ ...line, type: "bar" });
    expect(bars?.data[2]).toMatchObject({ value: 593, itemStyle: { borderType: "dashed" } });
    expect(bars?.data[1]).not.toMatchObject({ itemStyle: { borderType: "dashed" } });
  });
});

describe("several rows for one point", () => {
  const rows = months.flatMap(([text = null]) =>
    ["Italy", "France"].map((name, index) => [text, name, String(100 + index)]),
  );

  it("says so, and groups by the column that tells them apart", async () => {
    const result = resultOf([month, country, count], rows);
    const onGroup = vi.fn();
    render(<Chart result={result} spec={line} label="Orders" onGroup={onGroup} />);
    expect(
      await screen.findByText(/^Several rows have the same Month of ordered at: 2 rows for Oct 2026\./),
    ).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Group by country" }));
    expect(onGroup).toHaveBeenCalledWith("country");
    expect(prepared(result, { ...line, group: "country", combine: "sum" }).advice).toBeUndefined();
  });

  it("proposes nothing that does not tell them apart, and changes nothing where it cannot", async () => {
    const result = resultOf(
      [month, country, count],
      rows.map(([text = null, , number = null]) => [text, "Italy", number]),
    );
    render(<Chart result={result} spec={line} label="Orders" />);
    expect(
      await screen.findByText(/Summarize them in the question, so that there is one row for each\./),
    ).toBeDefined();
    expect(screen.queryByRole("button", { name: /Group by/ })).toBeNull();
    expect(prepared(resultOf([month, count], months), line).advice).toBeUndefined();
  });

  it("does not propose groups where these would hide another series", () => {
    const amount: ResultColumn = { name: "amount", type: "numeric" };
    const result = resultOf(
      [month, country, count, amount],
      rows.map((row) => [...row, "5"]),
    );
    expect(prepared(result, { ...line, series: [{ column: "count" }, { column: "amount" }] }).advice).toMatchObject({
      groups: [],
    });
  });

  it("starts with groups, also if there are more than colours", () => {
    const names = Array.from({ length: 12 }, (_, index) => `Country ${String(index)}`);
    const result = resultOf(
      [month, country, count],
      months.flatMap(([text = null]) => names.map((name) => [text, name, "1"])),
    );
    expect(suggestChart(result)).toMatchObject({
      type: "line",
      x: "ordered_at_month",
      group: "country",
      combine: "sum",
    });
  });
});

describe("very many points", () => {
  const day = 86_400_000;
  const dated = (values: (index: number) => number) =>
    resultOf(
      [
        { name: "at", type: "date" },
        { name: "n", type: "integer" },
      ],
      Array.from({ length: 5000 }, (_, index) => [
        new Date(index * day).toISOString().slice(0, 10),
        String(values(index)),
      ]),
    );
  const spec: ChartSpec = { type: "line", x: "at", series: [{ column: "n" }] };
  const nothing = new Set<string>();
  const samplingOf = (chart: SeriesChart, averaged: ReadonlySet<string>) =>
    (seriesOption(chart, nothing, colors, 600, false, 300, averaged).series as { sampling?: string }[]).map(
      ({ sampling }) => sampling,
    );

  it("are averages where the line would be a block, and the chart says what helps", () => {
    const { chart, notes } = prepared(
      dated((index) => (index * 7919) % 1000),
      spec,
    );
    expect(notes).toEqual([]);
    const averaged = averagedSeries(chart, nothing, 600);
    expect(averagedNote(chart, nothing, averaged)).toBe(
      "5,000 points are too many to be told apart, so the line shows averages of neighbours, without single peaks. Summarize them in the question, for example for each month.",
    );
    // Where each has a pixel, nothing is averaged, and nothing is said.
    const wide = averagedSeries(chart, nothing, 4000);
    expect(averagedNote(chart, nothing, wide)).toBe("");
    expect([averaged, wide].map((some) => samplingOf(chart, some))).toEqual([["average"], ["lttb"]]);
  });

  it("keep their peaks in a series that is no block, beside one that is", () => {
    const result = resultOf(
      [
        { name: "at", type: "date" },
        { name: "load", type: "integer" },
        { name: "errors", type: "integer" },
      ],
      Array.from({ length: 5000 }, (_, index) => [
        new Date(index * day).toISOString().slice(0, 10),
        String((index * 7919) % 1000),
        index === 2500 ? "9" : "0",
      ]),
    );
    const { chart } = prepared(result, { ...spec, series: [{ column: "load" }, { column: "errors" }] });
    const averaged = averagedSeries(chart, nothing, 600);
    expect(samplingOf(chart, averaged)).toEqual(["average", "lttb"]);
    expect(averagedNote(chart, nothing, averaged)).toContain("so load shows averages of neighbours");
    const [load = ""] = averaged;
    expect(averagedNote(chart, new Set([load]), averagedSeries(chart, new Set([load]), 600))).toBe("");
  });

  it("stay a line where it is smooth", () => {
    const { chart, notes } = prepared(
      dated((index) => index),
      spec,
    );
    expect(averagedSeries(chart, nothing, 600).size).toBe(0);
    expect(notes).toEqual([]);
    expect(
      prepared(
        dated((index) => index),
        { ...spec, type: "bar" },
      ).notes[0],
    ).toMatch(/^5,000 points are too many to be told apart\. Summarize/);
  });
});

describe("long names", () => {
  const names = [
    "Two ceramic mugs with a saucer, handmade, no. 34",
    "Two ceramic mugs with a saucer, handmade, no. 35",
    "Tea",
  ];

  it("keep what tells them apart", () => {
    const shorter = shortNames(names, 150);
    expect(new Set(shorter).size).toBe(3);
    expect(shorter[0]).toMatch(/^Two .*\.\.\..*34$/);
    expect(shorter[2]).toBe("Tea");
    expect(shortNames(["A long name that ends", "Tea"], 100)[0]).toMatch(/^A long.*\.\.\.$/);
  });

  it("are read with a press or the keyboard, and only those that were cut", () => {
    const { chart } = prepared(
      resultOf(
        [
          { name: "product", type: "text" },
          { name: "n", type: "integer" },
        ],
        names.map((name, index) => [name, String(index + 1)]),
      ),
      { type: "bar", x: "product", series: [{ column: "n" }] },
    );
    render(<Bars chart={chart} width={300} />);
    const buttons = screen.getAllByRole("button");
    expect(buttons.map((button) => button.getAttribute("aria-label"))).toEqual(names.slice(0, 2));
    expect(buttons[0]?.textContent).not.toBe(names[0]);
    expect(screen.getByText(names[0] ?? "", { selector: "[role=tooltip]" })).toBeDefined();
  });
});
