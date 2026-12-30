import { describe, expect, it } from "vitest";

import type { Catalog } from "../sql/catalog";
import {
  addColumn,
  addGroup,
  addJoin,
  addSummary,
  changeSource,
  type Column,
  columnNames,
  comparableColumns,
  cutName,
  type Definition,
  emptyField,
  findTable,
  firstRows,
  rowKindOf,
  freeAlias,
  guessPair,
  fromSent,
  type SentDefinition,
  isDefinition,
  moveColumn,
  newColumn,
  isUnfinished,
  newFilter,
  parameterName,
  removeColumns,
  removeJoin,
  setAllColumns,
  startWith,
  tablesOf,
  withLists,
  withPeriods,
  type Filter,
  waitsAgain,
  withWindow,
} from "./definition";
import cases from "./column-names.json";
import { fieldKey, fieldOf, insideKey, insideOf } from "./fields";
import { describeDefinition, filterName, matchWords, windowHelp } from "./words";

const columns = (...names: string[]) =>
  names.map((name, index) => ({ name, position: index + 1, type: "text", type_oid: 25 }));
const table = (name: string, ...names: string[]) => ({ name, kind: "table" as const, columns: columns(...names) });
const orders = table("orders", "id", "customer_id", "status", "total");
const customers = table("customers", "id", "name", "status");
const catalog: Catalog = {
  loaded_at: "",
  schemas: [
    {
      name: "public",
      tables: [orders, customers, table("orders_new", "id", "customer_id", "status", "amount"), table("events", "at")],
    },
  ],
  types: { 25: { category: "text" } },
};
const toCustomers = {
  alias: "customers",
  schema: "public",
  table: "customers",
  type: "left" as const,
  left_alias: "orders",
  left_columns: ["customer_id"],
  right_columns: ["id"],
};
const start = startWith("public", orders);
const tables = (definition: Definition) => tablesOf(catalog, definition);
const count = newColumn({ aggregate: "count" });
const status = newColumn({ alias: "orders", column: "status" });
/** The columns and what they are sorted by, in few words. */
const shape = ({ columns: all, sorts }: Definition) => ({
  columns: all.map(({ column, aggregate, label }) =>
    [aggregate, column, label].filter((text) => text !== "").join(" "),
  ),
  sorts: sorts.map(({ column, descending }) => `${String(column)} ${descending ? "down" : "up"}`),
});

it("knows the values that the schema allows, the narrowest ones first", () => {
  const typed = (name: string, type_oid: number, allowed?: string[]) => ({
    name,
    position: 1,
    type: "text",
    type_oid,
    ...(allowed && { allowed }),
  });
  const known: Catalog = {
    loaded_at: "",
    schemas: [
      {
        name: "public",
        tables: [
          {
            name: "t",
            kind: "table",
            columns: [
              typed("checked", 1, ["new", "paid"]),
              typed("free", 1),
              typed("domain", 2),
              typed("both", 2, ["ch"]),
              typed("mood", 3),
              typed("good_mood", 4),
              typed("moods", 5),
              typed("countries", 6),
              typed("body", 7, ["{}"]),
            ],
          },
        ],
      },
    ],
    types: {
      1: { category: "text" },
      2: { category: "text", allowed: ["ch", "de"] },
      3: { category: "enum", values: ["sad", "ok"] },
      4: { category: "enum", values: ["sad", "ok"], allowed: ["ok"] },
      5: { category: "array", element: "enum", values: ["sad", "ok"] },
      6: { category: "array", element: "text", allowed: ["ch", "de"] },
      7: { category: "jsonb" },
    },
  };
  const { values } = tablesOf(known, {
    source: { alias: "t", schema: "public", table: "t", question_id: "" },
    joins: [],
  });
  const of = (column: string, changes = {}) => values({ ...emptyField, alias: "t", column, ...changes });
  expect(
    ["checked", "free", "domain", "both", "mood", "good_mood", "moods", "countries", "gone"].map((name) => of(name)),
  ).toEqual([["new", "paid"], [], ["ch", "de"], ["ch"], ["sad", "ok"], ["ok"], ["sad", "ok"], ["ch", "de"], []]);
  expect(of("body", { json_path: ["a"], json_type: "text" })).toEqual([]);
});

describe("lookup tables", () => {
  const list = {
    name: "vip",
    table: {
      name: "vip",
      kind: "view" as const,
      columns: [
        { name: "kunde", position: 1, type: "bigint", type_oid: 20 },
        { name: "note", position: 2, type: "text", type_oid: 25 },
      ],
    },
    types: { 20: { category: "number" as const }, 25: { category: "text" as const } },
  };
  const joined = fromSent({
    source: { alias: "orders", schema: "public", table: "orders" },
    columns: [{ alias: "orders", column: "id" }],
    joins: [
      {
        alias: "vip",
        schema: "",
        table: "",
        list: "vip",
        type: "left",
        left_alias: "orders",
        left_columns: ["status"],
        right_columns: ["note"],
      },
    ],
    filters: [{ alias: "orders", column: "status", operator: "in", list: "vip", list_column: "note" }],
  });

  it("are found beside the tables, whose types stay", () => {
    const found = tablesOf(withLists(catalog, [list]), joined);
    expect(found.table("vip")).toBe(list.table);
    expect(found.category({ ...emptyField, alias: "vip", column: "kunde" })).toBe("number");
    expect(found.category({ ...emptyField, alias: "orders", column: "status" })).toBe("text");
    expect(tablesOf(catalog, joined).table("vip")).toBeUndefined();
    expect(comparableColumns(list, "text")).toEqual(["note"]);
  });

  it("are in what is sent and in words, and a filter needs no value", () => {
    expect(joined.joins[0]).toMatchObject({ list: "vip", table: "" });
    const [filter] = joined.filters;
    expect(filter && isUnfinished(filter)).toBe(false);
    expect(filter && isUnfinished({ ...filter, list_column: "" })).toBe(true);
    expect(describeDefinition(joined)).toContain("status is in the list vip (note)");
    expect(describeDefinition(joined)).toContain("Table: orders, the list vip");
  });
});

describe("a question", () => {
  it("starts with the first rows of a table", () => {
    expect(shape(start)).toEqual({ columns: ["id", "customer_id", "status", "total"], sorts: [] });
    expect(start.row_limit).toBe(firstRows);
    const wide = startWith("public", table("wide", ...Array.from({ length: 80 }, (_, index) => `c${String(index)}`)));
    expect(wide.columns).toHaveLength(50);
  });

  it("counts for each group, the most first, without another click", () => {
    const next = addGroup(start, status);
    expect(shape(next)).toEqual({ columns: ["status", "count"], sorts: ["1 down"] });
    expect(next.row_limit).toBe(0);
  });

  it("puts time in its order, and later groups before the calculations", () => {
    const monthly = addGroup(
      addSummary(start, count),
      newColumn({ alias: "orders", column: "at", time_bucket: "month" }),
    );
    expect(shape(monthly)).toEqual({ columns: ["at", "count"], sorts: ["0 up"] });
    expect(shape(addGroup(monthly, status))).toEqual({ columns: ["at", "status", "count"], sorts: ["0 up"] });
  });

  it("lists rows again after the last calculation is gone", () => {
    const next = removeColumns(addGroup(start, status), ({ aggregate }) => aggregate !== "", tables(start));
    expect(next).toEqual(start);
  });

  it("keeps the sorts at their columns", () => {
    const sorted = {
      ...start,
      sorts: [
        { column: 3, descending: true },
        { column: 1, descending: false },
      ],
    };
    expect(shape(removeColumns(sorted, (_, index) => index === 1, tables(sorted)))).toEqual({
      columns: ["id", "status", "total"],
      sorts: ["2 down"],
    });
    expect(shape(moveColumn(sorted, 3, -1))).toEqual({
      columns: ["id", "customer_id", "total", "status"],
      sorts: ["2 down", "1 up"],
    });
    expect(shape(addColumn(sorted, status)).sorts).toEqual(["3 down", "1 up"]);
    // Groups stay before calculations.
    const grouped = addGroup(start, status);
    expect(moveColumn(grouped, 0, 1)).toBe(grouped);
    expect(moveColumn(grouped, 0, -1)).toBe(grouped);
  });

  it("lists all columns or none of a table without touching the others", () => {
    const some = {
      ...start,
      columns: [newColumn({ alias: "orders", column: "total", label: "Total" })],
      sorts: [{ column: 0, descending: true }],
    };
    const all = setAllColumns(some, "orders", tables(some), true);
    expect(shape(all)).toEqual({ columns: ["total Total", "id", "customer_id", "status"], sorts: ["0 down"] });
    const joined = addJoin(all, toCustomers, customers);
    expect(shape(setAllColumns(joined, "customers", tables(joined), false))).toEqual(shape(all));
  });

  it("gets the columns of a joined table, and tells apart those with the same name", () => {
    const joined = addJoin(start, toCustomers, customers);
    expect(shape(joined).columns).toEqual(["id", "customer_id", "status", "total", "name", "status customers status"]);
    expect(freeAlias(joined, "customers")).toBe("customers_2");
    const chained = {
      ...addJoin(joined, { ...toCustomers, alias: "customers_2", left_alias: "customers" }, customers),
      filters: [
        newFilter({ alias: "customers_2", column: "name", operator: "is_empty" }),
        newFilter({ alias: "orders", column: "id", operator: "is_empty" }),
      ],
    };
    // The second one belongs to the first, so it goes with it.
    const removed = removeJoin(chained, 0, tables(chained));
    expect(removed.joins).toEqual([]);
    expect(removed.filters.map(({ alias }) => alias)).toEqual(["orders"]);
    expect(shape(removed)).toEqual(shape(start));
  });

  it("is repaired with a similar table, and starts again with another one", () => {
    const other = (name: string) => findTable(catalog, { schema: "public", table: name }) ?? orders;
    const old = { ...start, source: { ...start.source, table: "orders_old" } };
    expect(changeSource(old, "public", other("orders_new"), tables(old))).toEqual({
      ...start,
      source: { alias: "orders_new", schema: "public", table: "orders_new", question_id: "" },
      columns: start.columns.map((column) => ({ ...column, alias: "orders_new" })),
    });
    expect(changeSource(old, "public", other("events"), tables(old)).columns).toHaveLength(1);
    expect(changeSource(start, "public", customers, tables(start))).toEqual(startWith("public", customers));
    const counted = addSummary(start, count);
    expect(changeSource(counted, "public", customers, tables(counted))).toEqual({
      ...counted,
      source: { alias: "customers", schema: "public", table: "customers", question_id: "" },
    });
  });

  it("takes the name of the table it is about, wherever it is used", () => {
    // A question that works with both tables.
    const joined = {
      ...addJoin(addGroup(start, status), { ...toCustomers, alias: "customers", left_columns: ["id"] }, customers),
      filters: [
        newFilter({ alias: "orders", column: "status", operator: "is_empty" }),
        newFilter({ alias: "customers", column: "name", operator: "is_empty" }),
      ],
    };
    const next = changeSource(joined, "public", customers, tables(joined));
    expect(next.source).toEqual({ alias: "customers_2", schema: "public", table: "customers", question_id: "" });
    expect(next.joins).toEqual([{ ...joined.joins[0], left_alias: "customers_2" }]);
    expect(next.columns.map(({ alias }) => alias)).toEqual(["customers_2", ""]);
    expect(next.filters.map(({ alias }) => alias)).toEqual(["customers_2", "customers"]);
  });

  it("is the same text however it arrives", () => {
    const filter = newFilter({ operator: "equals", operands: ["paid"], column: "status", alias: "orders" });
    const definition = { ...addGroup(addJoin(start, toCustomers, customers), status), filters: [filter] };
    const sent = {
      row_limit: 0,
      sorts: [{ descending: true, column: 1 }],
      filters: [{ operator: "equals", column: "status", operands: ["paid"], alias: "orders" }],
      columns: [{ column: "status", alias: "orders" }, { aggregate: "count" }],
      joins: [
        {
          right_columns: ["id"],
          left_columns: ["customer_id"],
          left_alias: "orders",
          type: "left",
          table: "customers",
          schema: "public",
          alias: "customers",
        },
      ],
      source: { table: "orders", schema: "public", alias: "orders" },
    } as const;
    expect(JSON.stringify(fromSent(sent))).toBe(JSON.stringify(definition));
    expect(JSON.stringify(fromSent(definition))).toBe(JSON.stringify(definition));
    expect([isDefinition(definition), isDefinition({ ...definition, sorts: undefined }), isDefinition(null)]).toEqual([
      true,
      false,
      false,
    ]);
  });
});

it("guesses how tables belong together only from names that say so", () => {
  const visits = table("visits", "id", "customer_id");
  expect(guessPair(visits, customers)).toEqual(["customer_id", "id"]);
  expect(guessPair(customers, visits)).toEqual(["id", "customer_id"]);
  expect(guessPair(visits, table("letters", "id", "customer_id"))).toEqual(["customer_id", "customer_id"]);
  expect(guessPair(customers, table("events", "id", "name"))).toEqual(["", ""]);
});

it.each(cases)("names $name as the server does", ({ columns: sent, names }) => {
  expect(columnNames(sent.map((column) => newColumn(column as Partial<Column>)))).toEqual(names);
});

it("gives every column of a joined table a heading of its own, also if its name is long", () => {
  const name = "t".repeat(63);
  const long = table(name, "id", "name", "status");
  const once = startWith("public", long);
  const joined = addJoin(
    once,
    { ...toCustomers, alias: freeAlias(once, name), table: name, left_alias: name, left_columns: ["id"] },
    long,
  );
  const headings = joined.columns.map(({ label }) => label).filter((label) => label !== "");
  expect(new Set(headings).size).toBe(2);
  expect(headings.every((label) => label.length <= 63)).toBe(true);
});

it("cuts names only between characters, where PostgreSQL would cut them", () => {
  expect(cutName("ä".repeat(40))).toBe("ä".repeat(31));
  expect(cutName("short")).toBe("short");
  // An alias must fit too, with the number that tells it from others.
  for (const name of ["t".repeat(63), "ä".repeat(31)]) {
    const long = startWith("public", table(name, "id"));
    const second = freeAlias(long, name);
    expect(second).toMatch(/^(t{61}|ä{30})_2$/);
    const third = freeAlias({ ...long, joins: [{ ...toCustomers, alias: second }] }, name);
    expect(third).toMatch(/^(t{61}|ä{30})_3$/);
  }
});

it("names parameters after their column", () => {
  expect(parameterName("Größe (cm)", new Set())).toBe("gro_e_cm");
  expect(parameterName("2025", new Set())).toBe("_2025");
  expect(parameterName("希望日", new Set(["value"]))).toBe("value_2");
});

it("says in words what a question asks", () => {
  const between = newFilter({
    alias: "orders",
    column: "at",
    operator: "between",
    operands: ["2026-01-01", "2026-01-31T10:00"],
  });
  expect(filterName(between, start, "timestamp")).toBe("at is between 2026-01-01 and 2026-01-31 10:00");
  expect(
    filterName(
      newFilter({ alias: "orders", column: "at", operator: "greater_or_equal", parameter: "since" }),
      start,
      "date",
      () => "Since",
    ),
  ).toBe("at is on or after (asks for Since)");
  expect(describeDefinition({ ...addGroup(start, status), filters: [between], row_limit: 1000 })).toBe(
    "Table: orders\nSummarize: Number of rows\nFor each: status\nFilter: at is between 2026-01-01 and 2026-01-31 10:00\nSort: Number of rows, descending\nLimit: 1,000 rows",
  );
});

it("says how the rows are sorted", () => {
  const grouped = addGroup(start, status);
  const column = grouped.columns.findIndex((other) => other.column === "status");
  expect(describeDefinition({ ...grouped, sorts: [{ column, descending: true }] })).toContain(
    "\nSort: status, descending",
  );
});

it("tells joins of the same table apart by the column that refers to the other", () => {
  const games = { left_alias: "teams", left_columns: ["id"], right_columns: ["home_team_id"] };
  expect(matchWords(games, true, false)).toBe("can be several for each row of teams, by home_team_id");
  expect(matchWords({ ...games, right_columns: ["guest_team_id"] }, true, false)).toBe(
    "can be several for each row of teams, by guest_team_id",
  );
  // A key that is also unique.
  expect(matchWords(games, false, false)).toBe("at most one for each row of teams, by home_team_id");
  expect(matchWords({ left_alias: "games", left_columns: ["home_team_id"], right_columns: ["id"] }, false, true)).toBe(
    "at most one for each row of games, by home_team_id",
  );
});

it("tells a filter that waits for a value from one that asks for an empty text", () => {
  const waits = (operator: Parameters<typeof newFilter>[0]["operator"], ...operands: string[]) =>
    isUnfinished(newFilter({ operator, operands }));
  expect([waits("equals"), waits("in"), waits("between", "1", ""), waits("between", "1")]).toEqual([
    true,
    true,
    true,
    true,
  ]);
  expect([waits("equals", ""), waits("is_empty"), waits("between", "1", "2")]).toEqual([false, false, false]);
  expect(isUnfinished(newFilter({ operator: "equals", parameter: "city" }))).toBe(false);
});

it("shows the periods without rows for the first change, and leaves what somebody chose since", () => {
  const month = newColumn({ alias: "orders", column: "at", time_bucket: "month" });
  const summary = { ...addGroup(addSummary(start, count), month), fill_periods: false };
  const changed = withWindow(summary, 1, "change");
  expect(changed.fill_periods).toBe(true);
  expect(withWindow({ ...changed, fill_periods: false }, 1, "change_percent")).toMatchObject({
    fill_periods: false,
    columns: [{}, { window_function: "change_percent" }],
  });
  expect(withWindow(summary, 1, "running_total").fill_periods).toBe(false);
});

it("holds the rows only if a filter that they had lost its value", () => {
  const city = (...operands: string[]) => newFilter({ alias: "orders", column: "city", operator: "equals", operands });
  const id = (...operands: string[]) => newFilter({ alias: "orders", column: "id", operator: "equals", operands });
  const holds = (now: readonly Filter[], shown: readonly Filter[]) => waitsAgain({ filters: now }, { filters: shown });
  expect(holds([city()], [city("Rome")])).toBe(true);
  expect(holds([city(), id("1")], [city("Rome")])).toBe(true); // Another one came meanwhile.
  expect(holds([id()], [city("Rome")])).toBe(true); // It got another column.
  expect(holds([city()], [])).toBe(false);
  expect(holds([city("Rome"), id()], [city("Rome")])).toBe(false);
  expect(holds([city("Oslo"), id()], [city("Rome")])).toBe(false);
  expect(holds([], [city("Rome")])).toBe(false);
  // One that waited already has nothing to do with one that is removed.
  expect(holds([id()], [city("Rome"), id()])).toBe(false);
  expect(holds([city()], [city("Rome"), city()])).toBe(false);
  expect(holds([city(), id()], [city("Rome"), id()])).toBe(true);
});

it("says what a percentage of the period needs after its group is gone", () => {
  const month = newColumn({ alias: "orders", column: "at", time_bucket: "month" });
  const share = newColumn({ aggregate: "count", window_function: "percent_of_period" });
  const grouped = addGroup(addGroup(addSummary(start, share), month), status);
  expect(windowHelp(share, grouped)).toBe("The share of the total of its month.");
  const without = (name: string) => removeColumns(grouped, ({ column }) => column === name, tables(grouped));
  expect(windowHelp(share, without("status"))).toBe(
    "This needs another group besides the month, because each month would be 100 percent.",
  );
  expect(windowHelp(share, without("at"))).toBe("This needs a date in For each, such as by month.");
});

it("tells a column from a value inside of it, whatever their names are", () => {
  const special = Array.from({ length: 127 }, (_, code) => String.fromCharCode(code + 1));
  const names = [
    "inside",
    "rows",
    "0",
    " ",
    "\\0",
    "\\0inside",
    "é",
    "名前",
    "\u2400",
    "\uffff",
    "👩‍💻",
    ...special,
    ...special.map((character) => `inside${character}`),
  ];
  const keys = new Set<string>();
  const aliases = names.slice(0, 10);
  for (const alias of aliases) {
    for (const column of names) {
      const key = fieldKey({ alias, column });
      expect(insideOf(key)).toBeUndefined();
      expect(insideOf(insideKey(key))).toEqual({ ...emptyField, alias, column });
      expect(fieldOf(key)).toEqual({ ...emptyField, alias, column });
      keys.add(key).add(insideKey(key));
    }
    expect(insideOf(fieldKey({ alias, column: "" }))).toBeUndefined(); // All columns of a table.
  }
  expect(keys.size).toBe(2 * aliases.length * new Set(names).size);
});

describe("periods without rows", () => {
  const month = newColumn({ alias: "orders", column: "at", time_bucket: "month" });
  const change = newColumn({ aggregate: "count", window_function: "change" });

  it("shows them if a change needs them, whichever comes first", () => {
    expect(addGroup(start, month).fill_periods).toBe(false);
    const counted = addSummary(start, change);
    expect(withPeriods(counted).fill_periods).toBe(false);
    expect(addGroup(counted, month).fill_periods).toBe(true);
    expect(withPeriods({ ...addGroup(start, month), columns: [month, change] }).fill_periods).toBe(true);
  });

  it("remembers them while the periods are gone or not the only ones", () => {
    const filled = addGroup(addSummary(start, change), month);
    const without = removeColumns(filled, ({ time_bucket }) => time_bucket !== "", tables(filled));
    // The server ignores the wish meanwhile, and so do the words.
    expect(without.fill_periods).toBe(true);
    expect(describeDefinition(without)).not.toContain("periods");
    expect(describeDefinition({ ...filled, columns: [month, { ...month, column: "paid_at" }, change] })).not.toContain(
      "periods",
    );
    expect(addGroup(without, month)).toEqual(filled);
    // A list of rows is another question.
    expect(removeColumns(filled, ({ aggregate }) => aggregate !== "", tables(filled)).fill_periods).toBe(false);
  });

  it("says what a comparison does with them", () => {
    const filled = addGroup(addSummary(start, change), month);
    expect(windowHelp(change, filled)).toBe("Compares with the month right before. A month without rows counts as 0.");
    expect(windowHelp({ ...change, aggregate: "average" }, filled)).toContain("has no value");
    expect(windowHelp(change, { ...filled, fill_periods: false })).toBe(
      "Compares with the month right before. It is empty if that month has no rows.",
    );
    expect(windowHelp({ ...change, window_function: "rank" }, addGroup(filled, status))).toBe(
      "1 is the largest in each month. Equal values share a rank.",
    );
    // With two groups of dates, the server ranks everything together.
    const twice = addGroup(addGroup(filled, status), { ...month, column: "paid_at", time_bucket: "day" });
    expect(windowHelp({ ...change, window_function: "rank" }, twice)).toBe(
      "1 is the largest. Equal values share a rank.",
    );
    expect(windowHelp(change, twice)).toBe("This needs only one date in For each.");
    expect(describeDefinition(filled)).toContain("For each: at by month, also periods without rows");
  });
});

it("knows whether its rows are listed or summarized, unless they come from another question", () => {
  const of = (changes: Partial<SentDefinition>) =>
    rowKindOf(
      fromSent({
        source: { alias: "orders", schema: "public", table: "orders" },
        columns: [{ alias: "orders", column: "id" }],
        ...changes,
      }),
    );
  expect(of({})).toBe("listed");
  expect(of({ columns: [{ aggregate: "count" }] })).toBe("summarized");
  expect(of({ source: { alias: "monthly", question_id: "q1" } })).toBeUndefined();
  expect(rowKindOf(undefined)).toBeUndefined();
});
