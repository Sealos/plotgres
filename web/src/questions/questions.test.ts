import { describe, expect, it } from "vitest";

import type { Visualization } from "../api/types";
import { resultFromColumns } from "../results/resultSet";
import { testQuestion } from "../test/api";
import { isChanged, parseDraft, toDraft, toQuestionInput } from "./draft";
import { explainSql, readExplain, withoutExplain } from "./explain";
import { suggestChart, tableVisualization, toChartSpec, toVisualization } from "./visualization";

const columns = (...all: [string, string][]) => all.map(([name, type]) => ({ name, type }));

describe("the suggested chart", () => {
  it.each([
    ["lines over time", [["region", "text"], ["day", "date"], ["orders", "bigint"]], { type: "line", x: "day", group: "region", combine: "sum", series: [{ column: "orders" }] }],
    ["one line if another number says that rows are not for a pair", [["region", "text"], ["day", "date"], ["orders", "bigint"], ["costs", "numeric"]], { type: "line", x: "day", series: [{ column: "orders" }, { column: "costs" }] }],
    ["a card for a number alone", [["count", "bigint"]], { type: "kpi", x: "", series: [{ column: "count" }] }],
    ["bars over names", [["region", "text"], ["revenue", "numeric"], ["costs", "numeric"]], { type: "bar", x: "region", series: [{ column: "revenue" }, { column: "costs" }] }],
    ["amounts rather than identifiers", [["name", "text"], ["customer_id", "integer"], ["total", "numeric"]], { type: "bar", x: "name", series: [{ column: "total" }] }],
    ["numbers over numbers", [["year", "integer"], ["orders", "bigint"]], { type: "bar", x: "year", series: [{ column: "orders" }] }],
    ["nothing without numbers", [["a", "text"], ["b", "text"]], undefined],
    ["nothing for columns that cannot be named", [["n", "integer"], ["n", "integer"]], undefined],
  ] as [string, [string, string][], unknown][])("has %s", (_, names, expected) => {
    // Two rows for the same place, one for each name.
    const values = names.map(([, type], index) => (type === "text" ? ["a", "b"] : type === "date" ? ["2026-01-01", "2026-01-01"] : [String(index), String(index)]));
    expect(suggestChart(resultFromColumns(columns(...names), values))).toEqual(expected);
  });

  it("does not group what would hide rows, or has a name for each row", () => {
    const people = (count: number, first: (index: number) => string) =>
      suggestChart(resultFromColumns(columns(["first_name", "text"], ["last_name", "text"], ["total", "numeric"]), [
        Array.from({ length: count }, (_, index) => first(index)),
        Array.from({ length: count }, (_, index) => `last ${String(index)}`),
        Array.from({ length: count }, () => "1"),
      ]));
    expect(people(9, () => "Anna")).toEqual({ type: "bar", x: "first_name", series: [{ column: "total" }] });
    expect(people(5, String)).not.toHaveProperty("group");
    expect(people(8, () => "Anna")).toMatchObject({ group: "last_name" });
  });
});

describe("a saved chart", () => {
  const saved: Visualization = {
    type: "bar",
    x_column: "month",
    group_column: "channel",
    compare_column: null,
    combine: "sum",
    stacked: true,
    show_legend: false,
    show_labels: true,
    show_totals: false,
    x_title: "Month",
    y_title: "Orders",
    y_min: null,
    y_max: 100,
    number_style: "compact",
    decimals: 1,
    number_prefix: "€",
    number_suffix: "",
    date_style: "month",
    series: [{ column: "orders", label: "Orders", color: 3 }],
  };

  it.each<Partial<Visualization>>([
    {},
    { type: "kpi", x_column: null, group_column: null, compare_column: "before", combine: "none", stacked: false, x_title: "", y_title: "", y_max: null },
    { type: "pivot", combine: "none", show_totals: true, stacked: false, x_title: "", y_title: "", y_max: null },
    { ...tableVisualization, show_labels: true },
  ])("is the same after it was opened, with %o", (changes) => {
    const visualization = { ...saved, ...changes };
    expect(toVisualization(toChartSpec(visualization), visualization)).toEqual(visualization);
  });

  it("leaves out what its type has no use for, because the server refuses it", () => {
    const spec = toChartSpec(saved);
    if (spec === undefined) {
      throw new Error("There is no chart");
    }
    expect(toVisualization({ ...spec, type: "line" }, saved)).toMatchObject({ stacked: false, group_column: "channel", y_max: 100 });
    expect(toVisualization({ ...spec, type: "pie" }, saved)).toMatchObject({ group_column: null, combine: "none", y_max: null, x_title: "" });
    expect(toVisualization({ ...spec, type: "kpi" }, saved)).toMatchObject({ x_column: null, group_column: null });
    const two = [{ column: "orders" }, { column: "costs" }];
    for (const type of ["kpi", "pie", "bar"] as const) {
      expect(toVisualization({ ...spec, type, compare: "orders", series: two }, saved)).toMatchObject({ compare_column: null, series: [{ column: "orders" }] });
    }
    expect(toVisualization({ ...spec, type: "pivot", series: two }, saved).series).toHaveLength(2);
    expect(toVisualization({ type: "pivot", x: "a", series: [] }, saved)).toMatchObject({ combine: "sum", show_totals: true });
  });
});

describe("a draft", () => {
  const question = testQuestion({
    sql: "select {{n}}",
    parameters: [{ name: "n", label: "N", type: "integer", default_value: "1", required: true }],
  });

  it("is unchanged until something that is saved differs", () => {
    const draft = toDraft(question);
    expect(isChanged(draft, question)).toBe(false);
    // Settings of a chart do not matter while it is shown as a table.
    expect(isChanged({ ...draft, chart: { type: "bar", x: "a", series: [{ column: "b" }] } }, question)).toBe(false);
    expect(isChanged({ ...draft, version: 9 }, question)).toBe(false);
    expect(isChanged({ ...draft, sql: "select {{n}} + 1" }, question)).toBe(true);
    expect(isChanged({ ...draft, declarations: [] }, question)).toBe(true);
    expect(isChanged({ ...draft, connectionId: "c2" }, question)).toBe(true);
  });

  it("survives storage, and nonsense does not", () => {
    const draft = toDraft(question);
    const stored = JSON.parse(JSON.stringify(draft)) as unknown;
    expect(toQuestionInput(parseDraft(stored) ?? draft)).toEqual(toQuestionInput(draft));
    for (const nonsense of [null, 7, "text", { sql: 7 }, { declarations: {} }]) {
      expect(parseDraft(nonsense)).toBeUndefined();
    }
  });

  it("declares only the parameters in its SQL", () => {
    expect(toQuestionInput({ ...toDraft(question), sql: "select {{other}}" }).parameters).toEqual([
      { name: "other", label: "", type: "text", default_value: null, required: false },
    ]);
  });
});

describe("the plan", () => {
  it.each([false, true])("asks with VERBOSE and can be undone (ANALYZE: %s)", (analyze) => {
    const sql = explainSql("select 1", analyze);
    expect(sql).toMatch(/VERBOSE/);
    expect(sql.includes("ANALYZE")).toBe(analyze);
    expect(withoutExplain(sql)).toEqual({ sql: "select 1", explained: true });
  });

  it("is read from the only value", () => {
    const result = resultFromColumns(columns(["QUERY PLAN", "json"]), [['[{"Plan": {}}]']]);
    expect(readExplain({ state: "succeeded", result, duration: 1 }, false)).toEqual({ plan: [{ Plan: {} }] });
  });

  it("places an error in the query of the person", () => {
    const failure = (position: number) =>
      readExplain({ state: "failed", error: { message: "no", position } }, false);
    const prefix = explainSql("", false).length;
    expect(failure(prefix + 5)).toEqual({ failure: { state: "failed", error: { message: "no", position: 5 } } });
    expect(failure(3)).toEqual({ failure: { state: "failed", error: { message: "no" } } });
  });
});
