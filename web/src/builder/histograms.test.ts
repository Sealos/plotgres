import { expect, it } from "vitest";

import { groupColumns, isSummarized } from "../deeper/steps";
import { emptyBuilderDraft, redefine } from "../questions/draft";
import { histogramChart } from "../questions/visualization";
import type { Catalog } from "../sql/catalog";
import {
  addFormula,
  changeSource,
  type Definition,
  emptyField,
  fromSent,
  guessBox,
  removeFormula,
  resultNames,
  startHistogram,
  startWith,
  stopHistogram,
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
          columns: [column("id", "integer", 23), column("total", "numeric", 23)],
          primary_key: ["id"],
        },
        { name: "purchases", kind: "table", columns: [column("total", "numeric", 23)] },
      ],
    },
  ],
  types: { 23: { category: "number" } },
} as unknown as Catalog;
const [orders, purchases] = catalog.schemas[0]?.tables ?? [];
if (orders === undefined || purchases === undefined) {
  throw new Error("The tables are above");
}
const tables = (definition: Definition): Tables => tablesOf(catalog, definition);
const list = startWith("shop", orders);
const asked = startHistogram(list, { ...emptyField, alias: "orders", column: "total" });

it("has the columns of its groups, and the rows come back after it", () => {
  expect(resultNames(asked)).toEqual(["bin_from", "bin_to", "value_count"]);
  expect(groupColumns(asked)).toEqual([0, 1]);
  expect(isSummarized(asked)).toBe(true);
  expect(fromSent(JSON.parse(JSON.stringify(asked)) as Definition)).toEqual(asked);
  expect(stopHistogram(asked, tables(asked))).toEqual(list);
});

it("is told in words", () => {
  const says = (changes: object) =>
    stepsOf({
      ...asked,
      histogram: { ...emptyField, alias: "orders", column: "total", groups: 0, width: 0, ...changes },
    }).at(-1);
  expect(says({})).toEqual({ step: "Distribution (histogram)", does: "total" });
  expect(says({ groups: 30 })?.does).toBe("total, about 30 groups");
  expect(says({ width: 0.5 })?.does).toBe("total, groups of 0.5");
});

it("changes the chart together with the definition", () => {
  const started = redefine({ ...emptyBuilderDraft, definition: list }, asked);
  expect(started).toMatchObject({ chart: histogramChart, showAs: "chart" });
  expect(redefine({ ...emptyBuilderDraft, ...started }, list)).toMatchObject({ chart: undefined, showAs: "table" });
});

it("follows another table, and goes with the formula that it is of", () => {
  expect(changeSource(asked, "shop", purchases, tables(asked)).histogram).toMatchObject({
    alias: "purchases",
    column: "total",
  });
  const { definition } = addFormula(list, tables(list));
  const name = definition.formulas[0]?.name ?? "";
  const ofFormula = startHistogram(definition, { ...emptyField, formula: name });
  expect(removeFormula(ofFormula, 0, tables(ofFormula)).histogram).toBeUndefined();
});

it("starts with a formula if no table has an amount", () => {
  const { definition } = addFormula(list, tables(list));
  const known = { ...tables(definition), category: () => "text" as const };
  const guess = guessBox(definition, known, ({ formula }) => ({
    aggregates: formula === "" ? [] : [{ aggregate: "sum" }],
  }));
  expect(guess?.box).toEqual({ ...emptyField, formula: definition.formulas[0]?.name });
});
