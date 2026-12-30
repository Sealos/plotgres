import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { resultFromColumns, type ResultSet, type Value } from "../results/resultSet";
import { FigureNotice } from "./FigureNotice";
import type { NamedChartSpec } from "./visualization";

const now = { timeZone: "UTC", askedAt: Date.parse("2026-12-23T12:00:00Z") };
const resultOf = (names: Record<string, string>, ...rows: Value[][]): ResultSet => ({
  ...resultFromColumns(
    Object.entries(names).map(([name, type]) => ({
      name,
      type,
      ...(type === "date" ? { period: "month" as const } : {}),
    })),
    Object.keys(names).map((_, column) => rows.map((row) => row[column] ?? null)),
  ),
  ...now,
});
const monthly = (...months: string[]) =>
  resultOf({ month: "date", count: "bigint" }, ...months.map((month, index) => [month, String(index)]));
const kpi: NamedChartSpec = { type: "kpi", x: "", series: [{ column: "count" }], format: { prefix: "€" } };

function show(result: ResultSet, props: Partial<Parameters<typeof FigureNotice>[0]> = {}) {
  const [onChange, onNewestFirst] = [vi.fn(), vi.fn()];
  const { container, unmount } = render(
    <FigureNotice result={result} chart={kpi} onChange={onChange} onNewestFirst={onNewestFirst} {...props} />,
  );
  return { container, unmount, onChange, onNewestFirst };
}
const buttons = () => screen.queryAllByRole("button").map(({ textContent }) => textContent);

it("offers the latest row and a line for the oldest month, and does neither by itself", () => {
  const { container, onChange, onNewestFirst } = show(monthly("2026-10-01", "2026-11-01", "2026-12-01"));
  expect(container.textContent).toContain("The KPI card shows one number: Oct 2026, the oldest of 3 months.");
  expect([onChange.mock.calls, onNewestFirst.mock.calls]).toEqual([[], []]);
  fireEvent.click(screen.getByRole("button", { name: "Show the latest" }));
  expect(onNewestFirst).toHaveBeenCalledWith(expect.objectContaining({ name: "month" }));
  fireEvent.click(screen.getByRole("button", { name: "Show as a line" }));
  expect(onChange).toHaveBeenCalledWith(
    expect.objectContaining({ type: "line", x: "month", series: [{ column: "count" }], format: { prefix: "€" } }),
  );
});

it("says how to sort SQL, whose author does it", () => {
  const { container } = show(monthly("2026-10-01", "2026-11-01"), { isSql: true, onNewestFirst: undefined });
  expect(container.textContent).toContain("To show the latest, sort it with ORDER BY month DESC.");
  expect(buttons()).toEqual(["Show as a line"]);
});

it("does not promise the latest row where sorting would not give it", () => {
  show(monthly("2026-11-01", "2026-12-01", "2027-01-01"));
  expect(buttons()).toEqual(["Show as a line"]);
});

it("does not promise it either where a limit can have left out later months, also after today", () => {
  for (const cut of [{ limited: true }, { truncated: true }]) {
    const result = { ...monthly("2026-10-01", "2026-11-01"), ...cut };
    const { container, unmount } = show(result);
    expect(buttons()).toEqual(["Show as a line"]);
    unmount();
    const sql = show(result, { isSql: true, onNewestFirst: undefined });
    expect([container.textContent, sql.container.textContent].join(" ")).not.toContain("latest");
    sql.unmount();
  }
});

it("draws the line over the dates of which it speaks", () => {
  // The first column has dates too, but the builder cut the second one to months.
  const result: ResultSet = {
    ...resultFromColumns(
      [
        { name: "imported", type: "date" },
        { name: "month", type: "date", period: "month" },
        { name: "count", type: "bigint" },
      ],
      [
        ["2026-12-02", "2026-12-01"],
        ["2026-10-01", "2026-11-01"],
        ["1", "2"],
      ],
    ),
    ...now,
  };
  const { container, onChange } = show(result);
  expect(container.textContent).toContain("Oct 2026, the oldest of 2 months");
  fireEvent.click(screen.getByRole("button", { name: "Show as a line" }));
  expect(onChange).toHaveBeenCalledWith(
    expect.objectContaining({ type: "line", x: "month", series: [{ column: "count" }] }),
  );
});

it("draws no number over itself", () => {
  show(resultOf({ count: "bigint", people: "bigint" }, ["5", "1"], ["6", "2"]));
  expect(buttons()).toEqual([]);
});

it("quotes a name that SQL would read as something else", () => {
  for (const [name, written] of [
    ["when", '"when"'],
    ["order", '"order"'],
    ["Month", '"Month"'],
    ["day", "day"],
  ] as const) {
    const { container, unmount } = show(
      resultOf({ [name]: "date", count: "bigint" }, ["2026-10-01", "1"], ["2026-11-01", "2"]),
      { isSql: true, onNewestFirst: undefined },
    );
    expect(container.textContent).toContain(`ORDER BY ${written} DESC.`);
    unmount();
  }
});

it("keeps the groups apart, and draws names as bars", () => {
  const { onChange } = show(
    resultOf(
      { month: "date", city: "text", count: "bigint" },
      ["2026-11-01", "Oslo", "1"],
      ["2026-11-01", "Rome", "2"],
      ["2026-12-01", "Oslo", "3"],
    ),
  );
  expect(buttons()).toEqual(["Show as a line"]);
  fireEvent.click(screen.getByRole("button"));
  expect(onChange).toHaveBeenCalledWith(
    expect.objectContaining({ type: "line", x: "month", group: "city", combine: "sum" }),
  );
});

it("is about every result with several rows, but not about the latest one, a single one or another chart", () => {
  const { container } = show(resultOf({ city: "text", count: "bigint" }, ["Oslo", "1"], ["Rome", "2"]));
  expect(container.textContent).toBe("The KPI card shows one number: the first of 2 rows. Show as bars");
  for (const [result, props] of [
    [monthly("2026-12-01", "2026-11-01"), {}],
    [monthly("2026-10-01"), {}],
    [monthly("2026-10-01", "2026-11-01"), { chart: { ...kpi, type: "line", x: "month" } }],
  ] as const) {
    expect(show(result, props).container.textContent).toBe("");
  }
});
