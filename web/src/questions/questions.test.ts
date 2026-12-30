import { describe, expect, it } from "vitest";

import type { Visualization } from "../api/types";
import { type Column, newColumn } from "../builder/definition";
import { resultFromColumns } from "../results/resultSet";
import { testQuestion } from "../test/api";
import { isChanged, parseDraft, toBuilderDraft, toQuestionInput, toSqlDraft } from "./draft";
import { explainSql, readExplain, withoutExplain } from "./explain";
import {
  followColumns,
  type NamedChartSpec,
  rowKindOfSql,
  suggestAny,
  suggestChart,
  tableVisualization,
  toChartSpec,
  toVisualization,
} from "./visualization";

const columns = (...all: [string, string][]) => all.map(([name, type]) => ({ name, type }));

describe("the suggested chart", () => {
  it.each([
    [
      "lines over time",
      [
        ["region", "text"],
        ["day", "date"],
        ["orders", "bigint"],
      ],
      { type: "line", x: "day", group: "region", combine: "sum", series: [{ column: "orders" }] },
    ],
    [
      "one line if another number says that rows are not for a pair",
      [
        ["region", "text"],
        ["day", "date"],
        ["orders", "bigint"],
        ["costs", "numeric"],
      ],
      { type: "line", x: "day", series: [{ column: "orders" }, { column: "costs" }] },
    ],
    ["a card for a number alone", [["count", "bigint"]], { type: "kpi", x: "", series: [{ column: "count" }] }],
    [
      "bars over names",
      [
        ["region", "text"],
        ["revenue", "numeric"],
        ["costs", "numeric"],
      ],
      { type: "bar", x: "region", series: [{ column: "revenue" }, { column: "costs" }] },
    ],
    [
      "amounts rather than identifiers",
      [
        ["name", "text"],
        ["customer_id", "integer"],
        ["total", "numeric"],
      ],
      { type: "bar", x: "name", series: [{ column: "total" }] },
    ],
    [
      "numbers over numbers",
      [
        ["year", "integer"],
        ["orders", "bigint"],
      ],
      { type: "bar", x: "year", series: [{ column: "orders" }] },
    ],
    [
      "flows from a source to a target",
      [
        ["target", "text"],
        ["source_page", "text"],
        ["visits", "bigint"],
      ],
      { type: "sankey", x: "source_page", group: "target", series: [{ column: "visits" }] },
    ],
    [
      "no flows between two dates",
      [
        ["from", "date"],
        ["to", "date"],
        ["visits", "bigint"],
      ],
      { type: "line", x: "from", series: [{ column: "visits" }] },
    ],
    [
      "nothing without numbers",
      [
        ["a", "text"],
        ["b", "text"],
      ],
      undefined,
    ],
    [
      "nothing for columns that cannot be named",
      [
        ["n", "integer"],
        ["n", "integer"],
      ],
      undefined,
    ],
  ] as [string, [string, string][], unknown][])("has %s", (_, names, expected) => {
    // Two rows for the same place, one for each name.
    const values = names.map(([, type], index) =>
      type === "text" ? ["a", "b"] : type === "date" ? ["2026-01-01", "2026-01-01"] : [String(index), String(index)],
    );
    expect(suggestChart(resultFromColumns(columns(...names), values))).toEqual(expected);
  });

  const of = (values: Record<string, [type: string, ...values: string[]]>) =>
    resultFromColumns(
      columns(...Object.entries(values).map(([name, [type]]): [string, string] => [name, type])),
      Object.values(values).map(([, ...rows]) => rows),
    );

  it("draws no identifiers of raw rows", () => {
    const customers = of({
      id: ["integer", "1", "2"],
      name: ["text", "Ada", "Bo"],
      joined_at: ["date", "2026-01-01", "2026-01-02"],
    });
    const lines = of({
      order_id: ["integer", "1", "1"],
      product_id: ["integer", "3", "4"],
      quantity: ["integer", "1", "2"],
      unit_price: ["numeric", "5", "6"],
    });
    for (const rows of ["listed", undefined] as const) {
      expect(suggestChart(customers, rows)).toBeUndefined();
      expect(suggestChart(lines, rows)).toBeUndefined();
      expect(suggestChart(of({ id: ["integer", "1", "2"], total: ["numeric", "5", "6"] }), rows)).toBeUndefined();
      expect(suggestChart(of({ id: ["uuid", "a", "b"], total: ["numeric", "5", "6"] }), rows)).toBeUndefined();
      expect(suggestChart(of({ orderId: ["integer", "1", "2"] }), rows)).toBeUndefined();
      expect(
        suggestChart(
          of({
            id: ["uuid", "a", "b"],
            name: ["text", "Tea", "Mug"],
            supplierId: ["integer", "1", "1"],
            price: ["numeric", "5", "6"],
          }),
          rows,
        ),
      ).toEqual({ type: "bar", x: "name", series: [{ column: "price" }] });
      expect(
        suggestChart(
          of({ id: ["integer", "1", "2"], at: ["date", "2026-01-01", "2026-01-01"], total: ["numeric", "5", "6"] }),
          rows,
        ),
      ).toEqual({ type: "line", x: "at", series: [{ column: "total" }] });
    }
  });

  it("draws no bars on top of each other, nor one of many numbers, for rows that are listed", () => {
    const prices = of({ category: ["text", "Tea", "Tea"], price: ["numeric", "5", "6"] });
    expect(suggestChart(prices, "listed")).toBeUndefined();
    expect(suggestChart(prices)).toMatchObject({ type: "bar", x: "category" });
    expect(suggestChart(of({ price: ["numeric", "5", "6"] }), "listed")).toBeUndefined();
    expect(suggestChart(of({ price: ["numeric", "5"] }), "listed")).toMatchObject({ type: "kpi" });
  });

  it("shows one number alone, whatever its name is", () => {
    for (const rows of ["listed", "summarized", undefined] as const) {
      expect(suggestChart(of({ max_id: ["integer", "5"] }), rows)).toEqual({
        type: "kpi",
        x: "",
        series: [{ column: "max_id" }],
      });
    }
  });

  it("draws what was worked out for each identifier", () => {
    const perCustomer = of({ customer_id: ["integer", "1", "2"], count: ["bigint", "5", "6"] });
    const expected = { type: "bar", x: "customer_id", series: [{ column: "count" }] };
    expect(suggestChart(perCustomer, "summarized")).toEqual(expected);
    expect(suggestChart(perCustomer)).toEqual(expected); // SQL that counts looks like this.
    expect(suggestChart(perCustomer, "listed")).toBeUndefined();
    expect(rowKindOfSql("select id, count(*) from t\nGROUP  BY id")).toBe("summarized");
    expect(rowKindOfSql("select id, total from t")).toBeUndefined();
    expect(suggestChart(of({ id: ["integer", "1", "2"], count: ["bigint", "5", "6"] }), "summarized")).toMatchObject({
      x: "id",
    });
    // An identifier is no amount in groups either, and how many of them there are is one.
    const people = of({ region: ["text", "North", "South"], user_id: ["integer", "5", "6"] });
    expect(suggestChart(people, "summarized")).toBeUndefined();
    expect(suggestAny(people)).toMatchObject({ type: "bar", x: "region", series: [{ column: "user_id" }] });
    expect(
      suggestChart(
        of({ region: ["text", "North", "South"], count_distinct_customer_id: ["bigint", "5", "6"] }),
        "summarized",
      ),
    ).toMatchObject({ series: [{ column: "count_distinct_customer_id" }] });
  });

  it("does not group what would hide rows, or has a name for each row", () => {
    const people = (count: number, first: (index: number) => string) =>
      suggestChart(
        resultFromColumns(columns(["first_name", "text"], ["last_name", "text"], ["total", "numeric"]), [
          Array.from({ length: count }, (_, index) => first(index)),
          Array.from({ length: count }, (_, index) => `last ${String(index)}`),
          Array.from({ length: count }, () => "1"),
        ]),
      );
    expect(people(9, () => "Anna")).toEqual({ type: "bar", x: "first_name", series: [{ column: "total" }] });
    expect(people(5, String)).not.toHaveProperty("group");
    expect(people(8, () => "Anna")).toMatchObject({ group: "last_name" });
  });
});

describe("a saved chart", () => {
  const saved: Visualization = {
    ...tableVisualization,
    type: "bar",
    x_column: "month",
    group_column: "channel",
    compare_column: null,
    latitude_column: null,
    longitude_column: null,
    size_column: null,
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
    series: [{ column: "orders", label: "Orders", color: 3, as_line: false, right_axis: false }],
    goals: [
      { label: "", value: null, column: "target", right_axis: false },
      { label: "Limit", value: 80.5, column: null, right_axis: false },
    ],
    columns: [],
  };
  const onTwoAxes = {
    group_column: null,
    combine: "none",
    series: [
      { column: "orders", label: "", color: null, as_line: false, right_axis: false },
      { column: "rate", label: "", color: null, as_line: true, right_axis: true },
    ],
  } as const;

  it.each<Partial<Visualization>>([
    {},
    {
      type: "kpi",
      x_column: null,
      group_column: null,
      compare_column: "before",
      combine: "none",
      stacked: false,
      x_title: "",
      y_title: "",
      y_max: null,
      goals: [],
    },
    {
      type: "pivot",
      combine: "none",
      show_totals: true,
      show_shading: true,
      stacked: false,
      x_title: "",
      y_title: "",
      y_max: null,
      goals: [],
    },
    {
      ...onTwoAxes,
      goals: [{ label: "Least", value: 0.5, column: null, right_axis: true }],
      right_title: "Rate",
      right_number_style: "percent",
      right_decimals: 1,
      right_number_prefix: "~",
      right_number_suffix: "!",
    },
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
    expect(toVisualization({ ...spec, type: "line" }, saved)).toMatchObject({
      stacked: false,
      group_column: "channel",
      y_max: 100,
    });
    expect(toVisualization({ ...spec, type: "pie" }, saved)).toMatchObject({
      group_column: null,
      combine: "none",
      y_max: null,
      x_title: "",
    });
    expect(toVisualization({ ...spec, type: "kpi" }, saved)).toMatchObject({ x_column: null, group_column: null });
    const two = [{ column: "orders" }, { column: "costs" }];
    for (const type of ["kpi", "pie", "bar"] as const) {
      expect(toVisualization({ ...spec, type, compare: "orders", series: two }, saved)).toMatchObject({
        compare_column: null,
        series: [{ column: "orders" }],
      });
    }
    expect(toVisualization({ ...spec, type: "pivot", series: two }, saved).series).toHaveLength(2);
    // A line among bars and the axis on the right.
    const mixed = toChartSpec({
      ...saved,
      ...onTwoAxes,
      goals: [{ label: "", value: 1, column: null, right_axis: true }],
      right_title: "Rate",
    });
    if (mixed === undefined) {
      throw new Error("There is no chart");
    }
    expect(toVisualization({ ...mixed, type: "line" }, saved).series).toMatchObject([
      { right_axis: false },
      { as_line: false, right_axis: true },
    ]);
    const [left, right] = mixed.series;
    expect(toVisualization({ ...mixed, series: right === undefined ? [] : [right] }, saved)).toMatchObject({
      series: [{ as_line: false, right_axis: false }],
      goals: [{ right_axis: false }],
      right_title: "",
    });
    expect(toVisualization({ ...mixed, group: "channel" }, saved)).toMatchObject({
      series: [{ column: left?.column, as_line: false, right_axis: false }],
      right_title: "",
    });
    expect(toVisualization({ ...mixed, goals: [{ label: "Not yet" }] }, saved).goals).toEqual([]);
    expect(toVisualization({ type: "pivot", x: "a", series: [] }, saved)).toMatchObject({
      combine: "sum",
      show_totals: true,
    });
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
    const failure = (position: number) => readExplain({ state: "failed", error: { message: "no", position } }, false);
    const prefix = explainSql("", false).length;
    expect(failure(prefix + 5)).toEqual({ failure: { state: "failed", error: { message: "no", position: 5 } } });
    expect(failure(3)).toEqual({ failure: { state: "failed", error: { message: "no" } } });
  });
});

describe("a chart whose columns change", () => {
  const month = newColumn({ alias: "orders", column: "at", time_bucket: "month" });
  const count = newColumn({ aggregate: "count" });
  const sum = newColumn({ alias: "orders", column: "total", aggregate: "sum" });
  const chart = (x: string, ...series: string[]): NamedChartSpec => ({
    type: "line",
    x,
    series: series.map((column) => ({ column })),
  });
  /** What is typed as the heading of a column, one letter after the other. */
  const typed = (columns: readonly Column[], at: number, text: string) =>
    Array.from({ length: text.length + 1 }, (_, length) =>
      columns.with(at, { ...(columns[at] ?? count), label: text.slice(0, length) }),
    );
  const follow = (spec: NamedChartSpec, ...steps: (readonly Column[])[]) =>
    steps.slice(1).reduce((now, columns, index) => followColumns(now, steps[index] ?? [], columns), spec);

  it("follows what a column became, and those that moved", () => {
    const spec = chart("at_month", "count");
    expect(follow(spec, [month, count], [{ ...month, time_bucket: "year" }, count])).toEqual(chart("at_year", "count"));
    expect(follow(spec, [month, count], [count, month])).toBe(spec);
    expect(follow(spec, [month, count], [month, newColumn({ alias: "orders", column: "state" }), count])).toBe(spec);
    // The numbers of those without a heading depend on the others.
    expect(follow(chart("at_month", "count_2"), [month, { ...count, label: "count" }, count], [month, count])).toEqual(
      chart("at_month", "count"),
    );
  });

  it("also groups and compares by a column and not by its name", () => {
    const state = newColumn({ alias: "orders", column: "state" });
    const grouped = { ...chart("at_month", "count"), group: "state" };
    const named = { ...state, label: "Status" };
    expect(follow(grouped, [month, state, count], [month, named, count])).toEqual({ ...grouped, group: "Status" });
    expect(follow(grouped, [month, state, count], [state, month, count])).toBe(grouped);
    // The name of a column that is gone stays, unless another one has it now.
    expect(follow(grouped, [month, state, count], [month, count])).toEqual(grouped);
    expect(follow(grouped, [month, state, count], [month, count], [month, { ...count, label: "state" }])).toEqual(
      chart("at_month", "state"),
    );

    const kind = newColumn({ alias: "orders", column: "kind" });
    const rings: NamedChartSpec = { ...grouped, type: "sunburst", levels: ["kind"] };
    expect(follow(rings, [month, state, kind, count], [month, state, { ...kind, label: "Kind" }, count])).toEqual({
      ...rings,
      levels: ["Kind"],
    });
    expect(follow(rings, [month, state, kind, count], [kind, month, state, count])).toBe(rings);

    const card: NamedChartSpec = { type: "kpi", x: "", series: [{ column: "count" }], compare: "sum_total" };
    expect(follow(card, [count, sum], [count, { ...sum, label: "Revenue" }])).toEqual({ ...card, compare: "Revenue" });
    expect(follow(card, [count, sum], [count])).toEqual(card);
    const alone: NamedChartSpec = { type: "kpi", x: "", series: card.series };
    expect(follow(card, [count, sum, { ...sum, alias: "refunds" }], [count, { ...sum, alias: "refunds" }])).toEqual(
      alone,
    );
  });

  it("does not mix up columns while a heading is typed that begins like another", () => {
    const steps = typed([month, count, sum], 2, "counted");
    expect(follow(chart("at_month", "count", "sum_total"), ...steps)).toEqual(chart("at_month", "count", "counted"));
    // Two headings can be the same for a moment.
    const named = [month, { ...count, label: "Sales" }, sum];
    expect(follow(chart("at_month", "Sales", "sum_total"), ...typed(named, 2, "Sales in euros"))).toEqual(
      chart("at_month", "Sales", "Sales in euros"),
    );
  });

  it("takes columns that replaced all others for new ones", () => {
    const rows = ["id", "total"].map((column) => newColumn({ alias: "orders", column }));
    expect(follow(chart("id", "total"), rows, [month, count])).toEqual(chart("id", "total"));
  });

  it("draws nothing twice after a column is gone", () => {
    // The one that stays keeps what belongs to it.
    const refunds = { ...sum, alias: "refunds" };
    const spec = {
      ...chart("at_month"),
      series: [
        { column: "sum_total", label: "Revenue" },
        { column: "sum_total_2", label: "Refunds" },
      ],
    };
    expect(follow(spec, [month, sum, refunds], [month, refunds]).series).toEqual([
      { column: "sum_total", label: "Refunds" },
    ]);
    // Nothing of a chart goes over to another column that gets the name of one that is gone.
    expect(follow(chart("at_month", "sum_total"), [month, sum, refunds], [month, refunds])).toEqual(chart("at_month"));
    expect(follow(chart("at_month", "sum_total"), [month, sum], [month], [month, refunds])).toEqual(chart("at_month"));
    const [id, other] = ["orders", "customers"].map((alias) => newColumn({ alias, column: "id" })) as [Column, Column];
    const axis = follow(chart("id", "id_2"), [id, other], [other]);
    expect(axis).toEqual(chart("", "id"));
    expect(follow(chart("id", "count"), [id, count, sum], [count, sum], ...typed([count, sum], 1, "id"))).toEqual(
      chart("", "count"),
    );
    // The server says what is missing.
    expect(toVisualization(axis, tableVisualization).x_column).toBeNull();
    // Otherwise the name stays, so that people see what is missing.
    expect(follow(chart("at_month", "sum_total"), [month, count, sum], [month, count])).toEqual(
      chart("at_month", "sum_total"),
    );
    expect(follow(chart("at_month", "count", "count_2"), [month, count, count], [month, count]).series).toHaveLength(2);
    const [first, second] = [{ ...count, label: "count" }, count];
    expect(follow(chart("at_month", "count", "count_2"), [month, first, second], [month, second])).toEqual(
      chart("at_month", "count"),
    );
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
