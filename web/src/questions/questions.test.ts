import { describe, expect, it } from "vitest";

import { type Column, newColumn } from "../builder/definition";
import { resultFromColumns } from "../results/resultSet";
import { testQuestion } from "../test/api";
import { isChanged, parseDraft, toBuilderDraft, toQuestionInput, toSqlDraft } from "./draft";
import { explainSql, readExplain, withoutExplain } from "./explain";
import { followColumns, type NamedChartSpec, suggestChart, tableVisualization, toChartSpec, toVisualization } from "./visualization";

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

describe("a chart whose columns change", () => {
  const month = newColumn({ alias: "orders", column: "at", time_bucket: "month" });
  const count = newColumn({ aggregate: "count" });
  const sum = newColumn({ alias: "orders", column: "total", aggregate: "sum" });
  const chart = (x: string, ...series: string[]): NamedChartSpec => ({ type: "line", x, series: series.map((column) => ({ column })) });
  /** What is typed as the heading of a column, one letter after the other. */
  const typed = (columns: readonly Column[], at: number, text: string) =>
    Array.from({ length: text.length + 1 }, (_, length) => columns.with(at, { ...(columns[at] ?? count), label: text.slice(0, length) }));
  const follow = (spec: NamedChartSpec, ...steps: (readonly Column[])[]) =>
    steps.slice(1).reduce((now, columns, index) => followColumns(now, steps[index] ?? [], columns), spec);

  it("follows what a column became, and those that moved", () => {
    const spec = chart("at_month", "count");
    expect(follow(spec, [month, count], [{ ...month, time_bucket: "year" }, count])).toEqual(chart("at_year", "count"));
    expect(follow(spec, [month, count], [count, month])).toBe(spec);
    expect(follow(spec, [month, count], [month, newColumn({ alias: "orders", column: "state" }), count])).toBe(spec);
    // The numbers of those without a heading depend on the others.
    expect(follow(chart("at_month", "count_2"), [month, { ...count, label: "count" }, count], [month, count])).toEqual(chart("at_month", "count"));
  });

  it("does not mix up columns while a heading is typed that begins like another", () => {
    const steps = typed([month, count, sum], 2, "counted");
    expect(follow(chart("at_month", "count", "sum_total"), ...steps)).toEqual(chart("at_month", "count", "counted"));
    // Two headings can be the same for a moment.
    const named = [month, { ...count, label: "Sales" }, sum];
    expect(follow(chart("at_month", "Sales", "sum_total"), ...typed(named, 2, "Sales in euros"))).toEqual(chart("at_month", "Sales", "Sales in euros"));
  });

  it("takes columns that replaced all others for new ones", () => {
    const rows = ["id", "total"].map((column) => newColumn({ alias: "orders", column }));
    expect(follow(chart("id", "total"), rows, [month, count])).toEqual(chart("id", "total"));
  });

  it("draws nothing twice after a column is gone", () => {
    // The one that stays keeps what belongs to it.
    const refunds = { ...sum, alias: "refunds" };
    const spec = { ...chart("at_month"), series: [{ column: "sum_total", label: "Revenue" }, { column: "sum_total_2", label: "Refunds" }] };
    expect(follow(spec, [month, sum, refunds], [month, refunds]).series).toEqual([{ column: "sum_total", label: "Refunds" }]);
    // Nothing of a chart goes over to another column that gets the name of one that is gone.
    expect(follow(chart("at_month", "sum_total"), [month, sum, refunds], [month, refunds])).toEqual(chart("at_month"));
    expect(follow(chart("at_month", "sum_total"), [month, sum], [month], [month, refunds])).toEqual(chart("at_month"));
    const [id, other] = ["orders", "customers"].map((alias) => newColumn({ alias, column: "id" })) as [Column, Column];
    const axis = follow(chart("id", "id_2"), [id, other], [other]);
    expect(axis).toEqual(chart("", "id"));
    expect(follow(chart("id", "count"), [id, count, sum], [count, sum], ...typed([count, sum], 1, "id"))).toEqual(chart("", "count"));
    // The server says what is missing.
    expect(toVisualization(axis, tableVisualization).x_column).toBeNull();
    // Otherwise the name stays, so that people see what is missing.
    expect(follow(chart("at_month", "sum_total"), [month, count, sum], [month, count])).toEqual(chart("at_month", "sum_total"));
    expect(follow(chart("at_month", "count", "count_2"), [month, count, count], [month, count]).series).toHaveLength(2);
    const [first, second] = [{ ...count, label: "count" }, count];
    expect(follow(chart("at_month", "count", "count_2"), [month, first, second], [month, second])).toEqual(chart("at_month", "count"));
  });
});

describe("a draft that is built", () => {
  const question = testQuestion({
    kind: "builder",
    definition: {
      source: { alias: "orders", schema: "public", table: "orders" },
      columns: [{ aggregate: "count" }],
      filters: [{ alias: "orders", column: "day", operator: "equals", parameter: "day" }],
    },
    parameters: [{ name: "day", label: "Day", type: "date", default_value: null, required: false }],
  });
  const draft = toBuilderDraft(question);

  it("is sent without SQL, and only with the parameters that filters use", () => {
    expect(isChanged(draft, question)).toBe(false);
    const input = toQuestionInput(draft);
    expect("sql" in input).toBe(false);
    expect(input).toMatchObject({ kind: "builder", parameters: [{ name: "day" }] });
    const without = { ...draft, definition: draft.definition && { ...draft.definition, filters: [] } };
    expect(toQuestionInput(without).parameters).toEqual([]);
    expect(isChanged(without, question)).toBe(true);
  });

  it("is read from the storage only if it is whole", () => {
    expect(parseDraft(JSON.parse(JSON.stringify(draft)))).toEqual(draft);
    expect(parseDraft({ ...draft, definition: { source: {} } })).toBeUndefined();
    expect(parseDraft({ ...draft, definition: { ...draft.definition, columns: [null] } })).toBeUndefined();
    const older = { ...draft.definition, columns: [{ aggregate: "count" }] };
    expect(parseDraft({ ...draft, definition: older })).toEqual(draft);
    expect(parseDraft({ sql: "select 1" })?.kind).toBe("sql");
  });
});
