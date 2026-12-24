import { expect, it } from "vitest";

import type { TableColumn } from "../api/types";
import { newColumn } from "../builder/definition";
import { followTable, listed, plainColumn, toSave } from "./tableColumns";

const named = (column: string, changes: Partial<TableColumn> = {}): TableColumn => ({ ...plainColumn(column), ...changes });
const names = ["a", "b", "c"];
const saved = (columns: readonly TableColumn[], gone: readonly TableColumn[] = []) => toSave(names, { columns, shared: [], gone }).map(({ column }) => column);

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
  expect(toSave(["id", "a", "id"], { ...all, shared: [named("id", { hidden: true })] })).toEqual([named("id", { hidden: true })]);
});

it("follows the names of a built question, also in links", () => {
  const column = (name: string) => newColumn({ alias: "orders", column: name });
  const [city, id] = [column("city"), column("id")];
  const url = { kind: "url" as const, url: "https://example.org/{{id}}/{{other}}", dashboard_id: null, dashboard_name: null, filters: [{ filter_id: "f", column: "id" }] };
  const settings = [named("city", { link: url }), named("id", { hidden: true })];
  const next = followTable(settings, [city, id], [city, { ...id, label: "Order" }]);
  expect(next.map((each) => each.column)).toEqual(["city", "Order"]);
  expect(next[0]?.link).toMatchObject({ url: "https://example.org/{{Order}}/{{other}}", filters: [{ column: "Order" }] });
  expect(followTable(settings, [city, id], [city, id, column("total")])).toBe(settings);
});
