import { expect, it } from "vitest";

import type { TableColumn } from "../api/types";
import { changeFormula, columnNames, fromSent, newColumn } from "../builder/definition";
import { followTable, listed, plainColumn, toSave } from "./tableColumns";
import { followColumns } from "./visualization";

const named = (column: string, changes: Partial<TableColumn> = {}): TableColumn => ({
  ...plainColumn(column),
  ...changes,
});
const names = ["a", "b", "c"];
const saved = (columns: readonly TableColumn[], gone: readonly TableColumn[] = []) =>
  toSave(names, { columns, shared: [], gone }).map(({ column }) => column);

it("saves only columns with settings, and all of them once one was moved", () => {
  expect(saved([named("a"), named("b"), named("c")])).toEqual([]);
  expect(saved([named("a"), named("b", { label: "B" }), named("c")])).toEqual(["b"]);
  expect(saved([named("b"), named("a"), named("c")])).toEqual(["b", "a", "c"]);
  // What the query lost can come back.
  expect(saved([named("a"), named("b"), named("c")], [named("old", { hidden: true })])).toEqual(["old"]);
});

it("lists what has a name of its own, and what is gone", () => {
  const { columns, shared, gone } = listed(["a", "x", "x", ""], [named("x", { hidden: true }), named("old")]);
  expect(columns.map(({ column }) => column)).toEqual(["a"]);
  expect(shared).toEqual([named("x", { hidden: true })]);
  expect(gone.map(({ column }) => column)).toEqual(["old"]);
});

it("saves a name that several columns have only if it is hidden", () => {
  const all = listed(["id", "a", "id"], []);
  expect(all.shared).toEqual([named("id")]);
  expect(toSave(["id", "a", "id"], all)).toEqual([]);
  expect(toSave(["id", "a", "id"], { ...all, shared: [named("id", { hidden: true })] })).toEqual([
    named("id", { hidden: true }),
  ]);
});

it("follows the names of a built question, also in links", () => {
  const column = (name: string) => newColumn({ alias: "orders", column: name });
  const [city, id] = [column("city"), column("id")];
  const url = {
    kind: "url" as const,
    url: "https://example.org/{{id}}/{{other}}",
    dashboard_id: null,
    dashboard_name: null,
    filters: [{ filter_id: "f", column: "id" }],
  };
  const settings = [named("city", { link: url }), named("id", { hidden: true })];
  const next = followTable(settings, [city, id], [city, { ...id, label: "Order" }]);
  expect(next.map((each) => each.column)).toEqual(["city", "Order"]);
  expect(next[0]?.link).toMatchObject({
    url: "https://example.org/{{Order}}/{{other}}",
    filters: [{ column: "Order" }],
  });
  expect(followTable(settings, [city, id], [city, id, column("total")])).toBe(settings);
});

it("keeps the settings of all columns that use a formula when it gets another name", () => {
  const before = fromSent({
    source: { alias: "orders", schema: "public", table: "orders" },
    formulas: [
      {
        name: "gross",
        operands: [
          { alias: "orders", column: "price" },
          { operator: "times", number: "2" },
        ],
      },
      { name: "net", operands: [{ alias: "orders", column: "price" }] },
    ],
    columns: [
      { alias: "orders", column: "city" },
      { formula: "gross", aggregate: "sum" },
      { formula: "gross", aggregate: "average" },
      { formula: "net", aggregate: "sum" },
    ],
  });
  const names = columnNames(before.columns);
  const settings = names.map((name, index) => named(name, { label: `Label ${String(index)}`, width: 100 + index }));
  const { columns } = changeFormula(before, 0, { name: "total" });
  const renamed = columnNames(columns);
  expect(renamed[1]).not.toBe(names[1]);
  expect(followTable(settings, before.columns, columns)).toEqual(
    settings.map((each, index) => ({ ...each, column: renamed[index] })),
  );
  const chart = {
    type: "line" as const,
    x: names[0] ?? "",
    series: [
      { column: names[1] ?? "", label: "All" },
      { column: names[2] ?? "", color: 3 as const },
    ],
  };
  const other = { ...chart, type: "pie" as const, series: chart.series.slice(0, 1), formerly: { chart } };
  const next = {
    ...chart,
    series: [
      { column: renamed[1], label: "All" },
      { column: renamed[2], color: 3 },
    ],
  };
  expect(followColumns(other, before.columns, columns)).toEqual({
    ...other,
    series: next.series.slice(0, 1),
    formerly: { chart: next },
  });
  // Several formulas are other columns, whose settings nobody knows.
  const replaced = before.columns.map((column, index) =>
    column.formula === "gross" ? { ...column, formula: `other_${String(index)}` } : column,
  );
  expect(followTable(settings.slice(1, 3), before.columns, replaced)).toEqual(settings.slice(1, 3));
});
