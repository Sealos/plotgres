import { describe, expect, it } from "vitest";

import { daily } from "../gallery/data";
import { type ResultSet, resultFromColumns } from "../results/resultSet";
import { createFormat, type FormatSpec } from "./format";
import { type ChartSpec, type Drawing, latestOf, prepareChart, type SeriesChart } from "./model";
import { type ChartColors, furthestFromMean, numberAxis, pieOption, seriesOption } from "./options";

const colors: ChartColors = {
  series: {
    1: "rgb(1, 1, 1)",
    2: "blue",
    3: "green",
    4: "four",
    5: "five",
    6: "six",
    7: "seven",
    8: "eight",
    other: "gray",
  },
  surface: "white",
  text: "black",
  muted: "gray",
  line: "gray",
  axis: "gray",
  font: "sans-serif",
};

function optionFor(result: ResultSet, spec: ChartSpec, hidden = new Set<string>()) {
  const prepared = prepareChart(result, spec);
  if (prepared.state !== "ready") {
    throw new Error(`The chart is ${prepared.state}`);
  }
  const chart = prepared.chart as Drawing;
  return chart.type === "pie"
    ? pieOption(chart, hidden, colors, false)
    : seriesOption(chart, hidden, colors, 400, false);
}

function tooltipOf(option: ReturnType<typeof optionFor>, parameters: unknown): HTMLElement {
  const { tooltip } = option;
  const formatter = tooltip !== undefined && !Array.isArray(tooltip) ? tooltip.formatter : undefined;
  if (typeof formatter !== "function") {
    throw new Error("The tooltip has no formatter");
  }
  return (formatter as (parameters: unknown) => HTMLElement)(parameters);
}

describe("tooltips", () => {
  const attack = '<img src=x onerror="alert(1)">';
  const result = resultFromColumns(
    [
      { name: "name", type: "text" },
      { name: attack, type: "numeric" },
      { name: "other", type: "numeric" },
    ],
    [[attack], ["12345678901234567890.10"], [null]],
  );

  it.each(["bar", "pie"] as const)("of a %s show names from the database as text", (type) => {
    const option = optionFor(result, { type, x: "name", series: [{ column: attack }] });
    const tooltip = tooltipOf(option, type === "bar" ? [{ dataIndex: 0 }] : { dataIndex: 0 });
    expect(tooltip.querySelector("img")).toBeNull();
    expect(tooltip.textContent).toContain(attack);
    expect(tooltip.textContent).toContain("12,345,678,901,234,567,890.10");
  });

  it("list every visible series, with NULL as a word", () => {
    const spec: ChartSpec = { type: "bar", x: "name", series: [{ column: attack }, { column: "other" }] };
    const tooltip = tooltipOf(optionFor(result, spec, new Set([`${attack} 1`])), [{ dataIndex: 0 }]);
    expect([...tooltip.querySelectorAll("strong")].map((value) => value.textContent)).toEqual(["NULL"]);
  });
});

function seriesOf(option: ReturnType<typeof optionFor>) {
  return Array.isArray(option.series) ? option.series : [];
}

describe("lines", () => {
  const spec: ChartSpec = { type: "line", x: "day", series: [{ column: "Online" }] };

  it("mark a point that no line reaches, such as a single row", () => {
    expect(seriesOf(optionFor(daily(1), spec))).toMatchObject([
      { type: "line" },
      { type: "scatter", data: [{ length: 2 }] },
    ]);
    expect(seriesOf(optionFor(daily(5), spec))).toHaveLength(1);
  });

  it("keep their peaks and ignore gaps when many points share a pixel", () => {
    expect(furthestFromMean([5, Number.NaN, 6, 90, 5])).toBe(90);
    expect(furthestFromMean([5, -90, 6])).toBe(-90);
    expect(furthestFromMean([Number.NaN, Number.NaN])).toBeNaN();
  });
});

it("survives a series without values when the others are hidden", () => {
  const result = resultFromColumns(
    [
      { name: "x", type: "integer" },
      { name: "some", type: "integer" },
      { name: "none", type: "integer" },
    ],
    [["1"], ["5"], [null]],
  );
  const spec: ChartSpec = { type: "line", x: "x", series: [{ column: "some" }, { column: "none" }] };
  expect(seriesOf(optionFor(result, spec, new Set(["some 1"])))).toMatchObject([{ name: "none" }]);
});

it("labels ticks below a second so that neighbours differ", () => {
  const { xAxis } = optionFor(
    resultFromColumns(
      [
        { name: "at", type: "timestamp without time zone" },
        { name: "n", type: "integer" },
      ],
      [
        ["2026-01-01 10:00:00.1", "2026-01-01 10:00:00.2"],
        ["1", "2"],
      ],
    ),
    { type: "line", x: "at", series: [{ column: "n" }] },
  );
  const { formatter } = (xAxis as { axisLabel: { formatter: (value: number) => string } }).axisLabel;
  expect([formatter(100), formatter(200)]).toEqual(["12:00:00.100 AM", "12:00:00.200 AM"]);
});

it("keeps the colour of a series when another one is hidden", () => {
  const spec: ChartSpec = { type: "line", x: "day", series: [{ column: "Online" }, { column: "Partners" }] };
  const before = seriesOf(optionFor(daily(5), spec)).map(({ itemStyle }) => itemStyle?.color);
  const option = optionFor(daily(5), spec, new Set(["Online 1"]));
  expect(seriesOf(option)).toMatchObject([{ name: "Partners", itemStyle: { color: before[1] } }]);
});

it("starts lengths at zero, but not positions", () => {
  const scale = (type: SeriesChart["type"]) => {
    const { yAxis } = optionFor(daily(5), { type, x: "day", series: [{ column: "Online" }] });
    return yAxis !== undefined && !Array.isArray(yAxis) && "scale" in yAxis && yAxis.scale;
  };
  expect([scale("bar"), scale("area"), scale("line")]).toEqual([false, false, true]);
});

it("labels ticks so that neighbours differ", () => {
  const labels = (numbers: number[], ticks: number[], spec?: FormatSpec) =>
    ticks.map(numberAxis(numbers, false, createFormat(spec, "en")).label);
  expect(labels([0, 100_000], [0, 50_000])).toEqual(["0", "50K"]);
  expect(labels([1_234_100, 1_234_450], [1_234_100, 1_234_200])).toEqual(["1,234,100", "1,234,200"]);
  expect(labels([1000.001, 1000.004], [1000.001, 1000.002])).toEqual(["1000.001", "1000.002"]);
  expect(labels([2020, 2022], [2020, 2021])).toEqual(["2020", "2021"]);
  // Also if the settings ask for something shorter.
  expect(labels([0.011, 0.014], [0.011, 0.012], { numbers: "percent", decimals: 0 })).toEqual(["1.1%", "1.2%"]);
  expect(labels([1_234_100, 1_234_450], [1_234_100, 1_234_200], { numbers: "compact", decimals: 0 })).toEqual([
    "1.2341M",
    "1.2342M",
  ]);
  expect(labels([0, 100_000], [50_000], { numbers: "plain", suffix: " kg" })).toEqual(["50000 kg"]);
});

it("labels the ticks between fixed ends by what is between them", () => {
  const result = resultFromColumns(
    [
      { name: "x", type: "integer" },
      { name: "n", type: "numeric" },
    ],
    [
      ["1", "2", "3"],
      ["12000", "12050", "900000"],
    ],
  );
  const { yAxis } = optionFor(result, { type: "line", x: "x", series: [{ column: "n" }], yMin: 12_000, yMax: 12_100 });
  const { formatter } = (yAxis as { axisLabel: { formatter: (value: number) => string } }).axisLabel;
  expect([formatter(12_020), formatter(12_040)]).toEqual(["12.02K", "12.04K"]);
});

it("draws an empty ring, not a full circle, when only slices of zero are visible", () => {
  const result = resultFromColumns(
    [
      { name: "name", type: "text" },
      { name: "n", type: "integer" },
    ],
    [
      ["some", "none"],
      ["5", "0"],
    ],
  );
  const spec: ChartSpec = { type: "pie", x: "name", series: [{ column: "n" }] };
  expect(seriesOf(optionFor(result, spec))).toMatchObject([{ data: [{ value: 5 }, { value: 0 }] }]);
  expect(seriesOf(optionFor(result, spec, new Set(["text some 1"])))).toMatchObject([
    { data: [], emptyCircleStyle: { color: "transparent" } },
  ]);
});

it("leaves out dates that would be cut, but shortens names", () => {
  const labelsOf = (names: readonly string[]) => {
    const result = resultFromColumns(
      [
        { name: "name", type: "text" },
        { name: "n", type: "integer" },
      ],
      [names, names.map(() => "1")],
    );
    const { xAxis } = optionFor(result, { type: "bar", x: "name", series: [{ column: "n" }] });
    return (xAxis as { axisLabel: { interval?: number } }).axisLabel;
  };
  expect(
    labelsOf(["2026-01-01", "2026-02-01", "2026-03-01", "2026-04-01", "2026-05-01", "2026-06-01"]).interval,
  ).toBeUndefined();
  expect(labelsOf(["Kitchen", "Storage", "Garden", "Furniture", "Lighting", "Office"]).interval).toBe(0);
});

describe("the change since the point before", () => {
  const changesOf = (days: readonly string[], numbers: readonly (string | null)[], type: "line" | "bar" = "line") => {
    const result = resultFromColumns(
      [
        { name: "day", type: "date" },
        { name: "n", type: "integer" },
      ],
      [days, numbers],
    );
    const option = optionFor(result, { type, x: "day", series: [{ column: "n" }] });
    return days.map((_, dataIndex) => tooltipOf(option, [{ dataIndex }]).textContent.replaceAll("\u00a0", " "));
  };

  it("is in the box of a line over time, unless it says nothing", () => {
    const texts = changesOf(
      ["2026-01-01", "2026-01-02", "2026-01-03", "2026-01-04", "2026-01-05"],
      ["100", "105", "0", "7", null],
    );
    expect(texts[0]).toBe("Jan 1, 2026n100");
    expect(texts[1]).toBe("Jan 2, 2026n105+5%Change since Jan 1, 2026");
    expect(texts[2]).toContain("-100%");
    expect(texts[3]).toBe("Jan 4, 2026n7");
    expect(texts[4]).toBe("Jan 5, 2026nNULL");
  });

  it("is not in that of bars that go back in time", () => {
    expect(changesOf(["2026-01-01", "2026-01-02"], ["100", "105"], "bar")[1]).toContain("+5%");
    expect(changesOf(["2026-01-02", "2026-01-01"], ["105", "100"], "bar").join()).not.toContain("%");
  });
});

it("says the last value of a single line over time", () => {
  const chartOf = (spec: Partial<ChartSpec>, numbers: readonly (string | null)[]) => {
    const result = resultFromColumns(
      [
        { name: "day", type: "date" },
        { name: "n", type: "integer" },
      ],
      [["2026-01-02", "2026-01-01"], numbers],
    );
    const prepared = prepareChart(result, { type: "line", x: "day", series: [{ column: "n" }], ...spec });
    return prepared.state === "ready" ? latestOf(prepared.chart as Drawing) : undefined;
  };
  expect(chartOf({}, ["12345", "1"])).toEqual({ value: "12,345", at: "Jan 2, 2026" });
  expect(chartOf({ type: "bar" }, ["12345", "1"])).toBeUndefined();
  expect(chartOf({}, [null, "1"])).toBeUndefined();
});

it("does not compare rows of the same day, or call one of them the latest", () => {
  const result = resultFromColumns(
    [
      { name: "day", type: "date" },
      { name: "n", type: "integer" },
    ],
    [
      ["2026-01-01", "2026-01-02", "2026-01-02"],
      ["100", "105", "7"],
    ],
  );
  const spec: ChartSpec = { type: "line", x: "day", series: [{ column: "n" }] };
  const prepared = prepareChart(result, spec);
  expect(prepared.state === "ready" && latestOf(prepared.chart as Drawing)).toBeUndefined();
  expect(tooltipOf(optionFor(result, spec), [{ dataIndex: 2 }]).textContent).not.toContain("%");
});

it("starts a line at zero if that leaves it at least half of the height", () => {
  const startsAtZero = (numbers: readonly string[], changes: Partial<ChartSpec> = {}) => {
    const result = resultFromColumns(
      [
        { name: "x", type: "integer" },
        { name: "n", type: "integer" },
      ],
      [numbers.map((_, index) => String(index)), numbers],
    );
    const { yAxis } = optionFor(result, { type: "line", x: "x", series: [{ column: "n" }], ...changes });
    return !(yAxis as { scale: boolean }).scale;
  };
  expect(startsAtZero(["50", "100"])).toBe(true);
  expect(startsAtZero(["-50", "-100"])).toBe(true);
  expect(startsAtZero(["51", "100"])).toBe(false);
  expect(startsAtZero(["-5", "100"])).toBe(false);
  expect(startsAtZero(["50", "100"], { yMin: 20 })).toBe(false);
  expect(startsAtZero(["50", "100"], { type: "scatter" })).toBe(false);
});

it("writes the months that SQL made without their first day", () => {
  const months = resultFromColumns(
    [
      { name: "month", type: "date" },
      { name: "n", type: "integer" },
    ],
    [
      ["2025-01-01", "2025-02-01", "2025-03-01"],
      ["1", "2", "3"],
    ],
  );
  const option = optionFor(months, { type: "line", x: "month", series: [{ column: "n" }] });
  const { formatter } = (option.xAxis as { axisLabel: { formatter: (value: number, index: number) => string } })
    .axisLabel;
  expect([formatter(Date.UTC(2025, 0), 0), formatter(Date.UTC(2025, 1), 1)]).toEqual(["Jan 2025", "Feb 2025"]);
  expect(tooltipOf(option, [{ dataIndex: 1 }]).textContent).toContain("Feb 2025");
});
