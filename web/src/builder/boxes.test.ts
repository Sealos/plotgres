import { expect, it } from "vitest";

import { draftOf, isSummarized } from "../deeper/steps";
import { emptyBuilderDraft, redefine } from "../questions/draft";
import { plainColumn } from "../questions/tableColumns";
import { boxesOf, type NamedChartSpec } from "../questions/visualization";
import type { Catalog } from "../sql/catalog";
import { compareQuestions } from "../versions/question";
import {
  addFormula,
  changeSource,
  type Definition,
  emptyField,
  fromSent,
  guessBox,
  newColumn,
  removeFormula,
  resultNames,
  startBox,
  startWith,
  stopBox,
  type Tables,
  tablesOf,
} from "./definition";
import { stepsOf } from "./words";

const column = (name: string, type: string, oid: number) => ({ name, type, type_oid: oid, nullable: false });
const catalog = {
  schemas: [
    {
      name: "shop",
      tables: [
        {
          name: "orders",
          kind: "table",
          columns: [
            column("id", "integer", 23),
            column("customer_id", "integer", 23),
            column("total", "numeric", 23),
            column("country", "text", 25),
          ],
          primary_key: ["id"],
        },
        { name: "purchases", kind: "table", columns: [column("total", "numeric", 23), column("country", "text", 25)] },
        { name: "countries", kind: "table", columns: [column("name", "text", 25)] },
      ],
    },
  ],
  types: { 23: { category: "number" }, 25: { category: "text" } },
} as unknown as Catalog;
const [orders, purchases, countries] = catalog.schemas[0]?.tables ?? [];
if (orders === undefined || purchases === undefined || countries === undefined) {
  throw new Error("The tables are above");
}
const tables = (definition: Definition): Tables => tablesOf(catalog, definition);
const guess = (definition: Definition) =>
  guessBox(definition, tables(definition), (field) => ({
    sortable: true,
    aggregates: tables(definition).category(field) === "number" ? [{ aggregate: "sum" }] : [],
  }));
const list = startWith("shop", orders);
const box = { ...emptyField, alias: "orders", column: "total" };
const by = newColumn({ alias: "orders", column: "country" });
const asked = startBox(list, box, by);

it("starts with an amount and not with a key, and with the group that is there", () => {
  expect(guess(list)).toEqual({ box, by: undefined });
  expect(guess(startWith("shop", countries))).toBeUndefined();
  expect(guess({ ...list, columns: [by, newColumn({ aggregate: "count" })] })?.by).toEqual(by);
});

it("has the columns of its group and of the box, and the rows come back after it", () => {
  expect(resultNames(asked)).toEqual([
    "country",
    "low",
    "q1",
    "median",
    "q3",
    "high",
    "outliers",
    "outlier_count",
    "value_count",
  ]);
  expect(fromSent(JSON.parse(JSON.stringify(asked)) as Definition)).toEqual(asked);
  expect(isSummarized(asked)).toBe(true);
  expect(stopBox(asked, tables(asked))).toEqual(list);
  expect(stepsOf(asked)).toEqual([
    { step: "Table", does: "orders" },
    { step: "Distribution (box plot)", does: "total" },
    { step: "For each", does: "country" },
  ]);
});

it("gives a column that is called as one of a box another name, in the chart too", () => {
  const { definition: base } = addFormula(list, tables(list));
  const median: Definition = startBox(
    { ...base, formulas: [{ name: "median", operands: [] }] },
    box,
    newColumn({ formula: "median" }),
  );
  expect(resultNames(median).slice(0, 2)).toEqual(["median_2", "low"]);
  const started = redefine({ ...emptyBuilderDraft, definition: list }, median);
  expect(started.chart).toEqual(boxesOf("median_2"));
  expect(redefine({ ...emptyBuilderDraft, ...started }, { ...median, columns: [by] }).chart).toEqual(
    boxesOf("country"),
  );
});

it("keeps the settings of the columns of a box when its group has the name of one, in a table and in another chart", () => {
  const { definition: base } = addFormula(list, tables(list));
  const median: Definition = startBox(
    { ...base, formulas: [{ name: "median", operands: [] }] },
    box,
    newColumn({ formula: "median" }),
  );
  const bars: NamedChartSpec = { type: "bar", x: "median_2", series: [{ column: "median" }] };
  const columns = [
    { ...plainColumn("median_2"), label: "Group" },
    { ...plainColumn("median"), label: "Middle" },
  ];
  for (const chart of [undefined, bars]) {
    const next = redefine(
      { ...emptyBuilderDraft, definition: median, chart, columns },
      { ...median, columns: [{ ...newColumn({ formula: "median" }), label: "City" }] },
    );
    expect(next.columns.map(({ column, label }) => [column, label])).toEqual([
      ["City", "Group"],
      ["median", "Middle"],
    ]);
    expect(next.chart).toEqual(chart && { ...bars, x: "City" });
  }
});

it("changes the chart together with the definition", () => {
  const before = { ...emptyBuilderDraft, definition: list, showAs: "table" as const };
  const started = redefine(before, asked);
  expect(started).toMatchObject({ chart: boxesOf("country"), showAs: "chart" });
  const alone = redefine({ ...before, ...started }, { ...asked, columns: [] });
  expect(alone.chart).toEqual(boxesOf());
  expect(redefine({ ...before, ...alone }, asked).chart).toEqual(boxesOf("country"));
  expect(redefine({ ...before, ...started }, list)).toMatchObject({ chart: undefined, showAs: "table" });
});

it("follows another table, and ends with the formula that it was about", () => {
  expect(changeSource(asked, "shop", purchases, tables(asked))).toMatchObject({
    source: { alias: "purchases" },
    box: { alias: "purchases", column: "total" },
  });
  const { definition: withFormula, name } = addFormula(list, tables(list));
  const ofFormula = startBox(withFormula, { ...emptyField, formula: name }, undefined);
  expect(removeFormula(ofFormula, 0, tables(ofFormula)).box).toBeUndefined();
});

it("goes on with boxes, and says in the versions what changed", () => {
  const draft = draftOf(
    {
      kind: "split",
      split_by: "customer_id",
      column: -1,
      definition: { ...asked, columns: [newColumn({ alias: "orders", column: "customer_id" })] },
    },
    {
      startsFrom: undefined,
      connectionId: "c",
      definition: asked,
      parameters: [],
      values: {},
      chart: boxesOf("country"),
      columns: [],
    },
    3,
  );
  expect(draft.chart).toEqual(boxesOf("customer_id"));
  const content = (definition: Definition) =>
    ({ definition, parameters: [] }) as unknown as Parameters<typeof compareQuestions>[0];
  expect(
    compareQuestions(content({ ...list, columns: [by] }), content({ ...asked, row_limit: list.row_limit })),
  ).toEqual(["Shows a distribution (box plot) now"]);
});

it("keeps the settings of the table for the group when its period or its formula gets another name", () => {
  const setting = (name: string) => ({ ...plainColumn(name), label: "When" });
  const of = (definition: Definition, name: string) => ({
    ...emptyBuilderDraft,
    definition,
    chart: boxesOf(name),
    columns: [setting(name), setting("median")],
  });
  const monthly = startBox(list, box, newColumn({ alias: "orders", column: "country", time_bucket: "month" }));
  const weekly = { ...monthly, columns: [newColumn({ alias: "orders", column: "country", time_bucket: "week" })] };
  expect(redefine(of(monthly, "country_month"), weekly)).toMatchObject({
    chart: boxesOf("country_week"),
    columns: [setting("country_week"), setting("median")],
  });

  // Also if a box has a column of that name.
  const formulas = (name: string): Definition => ({
    ...startBox(list, box, newColumn({ formula: name })),
    formulas: [{ name, operands: [] }],
  });
  expect(redefine(of(formulas("gross"), "gross"), formulas("net")).columns).toEqual([
    setting("net"),
    setting("median"),
  ]);
  expect(redefine(of(formulas("gross"), "gross"), formulas("median")).columns).toEqual([
    setting("median_2"),
    setting("median"),
  ]);
  expect(redefine(of(formulas("median"), "median_2"), formulas("gross")).columns).toEqual([
    setting("gross"),
    setting("median"),
  ]);
});
