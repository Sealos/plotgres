import { describe, expect, it } from "vitest";

import { resultFromColumns } from "../results/resultSet";
import { testQuestion } from "../test/api";
import { isChanged, parseDraft, toQuestionInput, toSqlDraft } from "./draft";
import { explainSql, readExplain, withoutExplain } from "./explain";
import { suggestChart, tableVisualization, toChartSpec, toVisualization } from "./visualization";

const columns = (...all: [string, string][]) => all.map(([name, type]) => ({ name, type }));

describe("the suggested chart", () => {
  it.each([
    ["lines over time", [["region", "text"], ["day", "date"], ["orders", "bigint"]], { type: "line", x: "day", series: [{ column: "orders" }] }],
    ["bars over names", [["region", "text"], ["revenue", "numeric"], ["costs", "numeric"]], { type: "bar", x: "region", series: [{ column: "revenue" }, { column: "costs" }] }],
    ["amounts rather than identifiers", [["name", "text"], ["customer_id", "integer"], ["total", "numeric"]], { type: "bar", x: "name", series: [{ column: "total" }] }],
    ["numbers over numbers", [["year", "integer"], ["orders", "bigint"]], { type: "bar", x: "year", series: [{ column: "orders" }] }],
    ["nothing without numbers", [["a", "text"], ["b", "text"]], undefined],
    ["nothing for columns that cannot be named", [["n", "integer"], ["n", "integer"]], undefined],
  ] as [string, [string, string][], unknown][])("has %s", (_, names, expected) => {
    expect(suggestChart(columns(...names))).toEqual(expected);
  });
});

it("keeps what cannot be edited yet when a chart is saved again", () => {
  const saved = {
    type: "bar",
    x_column: "month",
    group_column: "channel",
    stacked: true,
    show_legend: false,
    show_labels: true,
    series: [{ column: "orders", label: "Orders", color: 3 }],
  } as const;
  expect(toVisualization(toChartSpec(saved), saved)).toEqual(saved);
  expect(toVisualization({ type: "line", x: "month", stacked: true, series: [{ column: "n" }] }, tableVisualization)).toMatchObject({
    type: "line",
    // Lines cannot be stacked, and the server refuses it.
    stacked: false,
    group_column: null,
    series: [{ column: "n", label: "", color: null }],
  });
});

describe("a draft", () => {
  const question = testQuestion({
    sql: "select {{n}}",
    parameters: [{ name: "n", label: "N", type: "integer", default_value: "1", required: true }],
  });

  it("is unchanged until something that is saved differs", () => {
    const draft = toSqlDraft(question);
    expect(isChanged(draft, question)).toBe(false);
    // Settings of a chart do not matter while it is shown as a table.
    expect(isChanged({ ...draft, chart: { type: "bar", x: "a", series: [{ column: "b" }] } }, question)).toBe(false);
    expect(isChanged({ ...draft, version: 9 }, question)).toBe(false);
    expect(isChanged({ ...draft, sql: "select {{n}} + 1" }, question)).toBe(true);
    expect(isChanged({ ...draft, declarations: [] }, question)).toBe(true);
    expect(isChanged({ ...draft, connectionId: "c2" }, question)).toBe(true);
  });

  it("survives storage, and nonsense does not", () => {
    const draft = toSqlDraft(question);
    const stored = JSON.parse(JSON.stringify(draft)) as unknown;
    expect(toQuestionInput(parseDraft(stored) ?? draft)).toEqual(toQuestionInput(draft));
    for (const nonsense of [null, 7, "text", { sql: 7 }, { declarations: {} }]) {
      expect(parseDraft(nonsense)).toBeUndefined();
    }
  });

  it("declares only the parameters in its SQL", () => {
    expect(toQuestionInput({ ...toSqlDraft(question), sql: "select {{other}}" }).parameters).toEqual([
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
