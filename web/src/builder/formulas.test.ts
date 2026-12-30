import { describe, expect, it } from "vitest";

import type { Catalog } from "../sql/catalog";
import {
  addColumn,
  addFilter,
  addFormula,
  addSummary,
  asAsked,
  changeFormula,
  changeSource,
  type Definition,
  filterUnits,
  filtersAlike,
  fromSent,
  joinFilter,
  newColumn,
  newFilter,
  newOperand,
  removeFilter,
  removeFormula,
  removeJoin,
  startWith,
  tablesOf,
} from "./definition";
import { describeDefinition, formulaWords } from "./words";

const column = (name: string, oid: number) => ({ name, position: 1, type: "", type_oid: oid });
const lines = {
  name: "lines",
  kind: "table" as const,
  primary_key: ["line"],
  columns: [column("line", 1), column("product_id", 1), column("name", 2), column("price", 1), column("quantity", 1)],
};
const products = { name: "products", kind: "table" as const, columns: [column("id", 1), column("weight", 1)] };
const catalog: Catalog = {
  loaded_at: "",
  schemas: [{ name: "public", tables: [lines, products, { ...lines, name: "old_lines" }] }],
  types: { 1: { category: "number" }, 2: { category: "text" } },
};
const start = startWith("public", lines);
const tables = (definition: Definition) => tablesOf(catalog, definition);
const names = ({ formulas }: Definition) => formulas.map(({ name }) => name);

describe("formulas", () => {
  it("begin with the first two numbers that are no keys, and are named after them", () => {
    const { definition, name } = addFormula(start, tables(start));
    expect(name).toBe("price_times_quantity");
    expect(definition.formulas[0]?.operands.map(({ column: of, operator }) => [operator, of])).toEqual([
      ["", "price"],
      ["times", "quantity"],
    ]);
    expect(names(addFormula(definition, tables(start)).definition)).toEqual([
      "price_times_quantity",
      "price_times_quantity_2",
    ]);
  });

  it("take a new name along to where they are used, until a person chose one", () => {
    const { definition, name } = addFormula(start, tables(start));
    const used = addColumn(
      { ...definition, filters: [newFilter({ formula: name, operator: "greater", operands: ["1"] })] },
      newColumn({ formula: name }),
    );
    const operands = [...(used.formulas[0]?.operands ?? []), newOperand({ operator: "divide", number: "1.19" })];
    const followed = changeFormula(used, 0, { operands });
    expect([names(followed), followed.columns.at(-1)?.formula, followed.filters[0]?.formula]).toEqual([
      ["price_times_quantity_by_1_19"],
      "price_times_quantity_by_1_19",
      "price_times_quantity_by_1_19",
    ]);
    const chosen = changeFormula(changeFormula(followed, 0, { name: "net" }), 0, { operands: operands.slice(0, 2) });
    expect([names(chosen), chosen.columns.at(-1)?.formula]).toEqual([["net"], "net"]);
  });

  it("go away with all that needs them", () => {
    const { definition, name } = addFormula(start, tables(start));
    const chain = {
      ...definition,
      formulas: [
        ...definition.formulas,
        { name: "more", operands: [newOperand({ formula: name }), newOperand({ operator: "plus", number: "1" })] },
      ],
    };
    const summed = addSummary(
      { ...chain, filters: [newFilter({ formula: "more", operator: "is_not_empty" })] },
      newColumn({ formula: "more", aggregate: "sum" }),
    );
    const left = removeFormula(summed, 0, tables(summed));
    expect([left.formulas, left.filters]).toEqual([[], []]);
    expect(left.columns.map((each) => each.column)).toEqual(["line", "product_id", "name", "price", "quantity"]);
    expect(names(removeFormula(summed, 1, tables(summed)))).toEqual([name]);
  });

  it("follow their tables", () => {
    const join = {
      alias: "products",
      schema: "public",
      table: "products",
      type: "left" as const,
      left_alias: "lines",
      left_columns: ["product_id"],
      right_columns: ["id"],
    };
    const both = {
      ...start,
      joins: [join],
      formulas: [
        {
          name: "kilos",
          operands: [
            newOperand({ alias: "lines", column: "quantity" }),
            newOperand({ operator: "times", alias: "products", column: "weight" }),
          ],
        },
      ],
    };
    expect(names(removeJoin(both, 0, tables(both)))).toEqual([]);
    const other = catalog.schemas[0]?.tables[2];
    expect(other && changeSource(both, "public", other, tables(both)).formulas[0]?.operands[0]?.alias).toBe(
      "old_lines",
    );
  });

  it("are read with parentheses where the order is another one than people expect", () => {
    const words = (...operators: ("plus" | "minus" | "times" | "divide")[]) =>
      formulaWords(
        {
          name: "",
          operands: ["a", "b", "c"].map((name, index) =>
            newOperand({ alias: "t", column: name, operator: index === 0 ? "" : (operators[index - 1] ?? "") }),
          ),
        },
        { joins: [] },
      );
    expect([words("plus", "times"), words("times", "plus"), words("minus", "minus"), words("divide", "times")]).toEqual(
      ["(a + b) × c", "a × b + c", "a − b − c", "a ÷ b × c"],
    );
  });
});

describe("groups of filters", () => {
  const filter = (name: string) => newFilter({ alias: "lines", column: name, operator: "equals", operands: ["1"] });
  const three = { ...start, filters: ["line", "price", "quantity"].map(filter) };
  const shape = ({ filters }: Definition) => filters.map(({ column: of, group }) => `${of} ${String(group)}`);

  it("begin beside a filter, and end when only one is left", () => {
    const { definition, at } = addFilter(three, filter("name"), 0);
    expect([at, shape(definition)]).toEqual([1, ["line 1", "name 1", "price 0", "quantity 0"]]);
    expect(filterUnits(definition.filters)).toEqual([[0, 1], [2], [3]]);
    expect(shape(removeFilter(definition, 0))).toEqual(["name 0", "price 0", "quantity 0"]);
  });

  it("take filters in and let them out", () => {
    const joined = joinFilter(three, 0, 2);
    expect([joined.at, shape(joined.definition)]).toEqual([2, ["price 0", "quantity 1", "line 1"]]);
    const more = joinFilter(joined.definition, 0, 1);
    expect([more.at, shape(more.definition)]).toEqual([2, ["quantity 1", "line 1", "price 1"]]);
    const out = joinFilter(more.definition, 0);
    expect([out.at, shape(out.definition)]).toEqual([2, ["line 1", "price 1", "quantity 0"]]);
  });

  it("are told in words, and count as another question", () => {
    const { definition } = addFilter(three, filter("name"), 0);
    expect(describeDefinition(definition)).toContain("Filter: line is 1 or name is 1\nFilter: price is 1\n");
    const any = { ...definition, match_any: true };
    expect(describeDefinition(any)).toContain("Filter: (line is 1 and name is 1) or price is 1 or quantity is 1\n");
    expect(filtersAlike(definition, any)).toBe(false);
  });

  it("stay when a filter waits for a value", () => {
    const { definition } = addFilter(three, newFilter({ alias: "lines", column: "name", operator: "equals" }), 0);
    expect(shape(asAsked(definition))).toEqual(["line 1", "price 0", "quantity 0"]);
  });
});

it("reads what the server left out", () => {
  const read = fromSent({
    source: { alias: "lines", schema: "public", table: "lines" },
    formulas: [{ name: "f", operands: [{ number: "1" }, { operator: "plus", formula: "g" }] }],
  });
  expect([read.formulas[0]?.operands[1], read.match_any]).toEqual([
    newOperand({ operator: "plus", formula: "g" }),
    false,
  ]);
});
