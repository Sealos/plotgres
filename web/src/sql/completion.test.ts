import { describe, expect, it } from "vitest";

import { hugeCatalog, shop } from "../test/catalog";
import { growth, linear } from "../test/growth";
import type { Catalog } from "./catalog";
import { suggest, type SuggestionKind } from "./completion";

/** Suggestions where the text has a "|". */
const inCatalog =
  (catalog: Catalog) =>
  (text: string, ...kinds: SuggestionKind[]): string[] | undefined => {
    const position = text.indexOf("|");
    const found = suggest(text.replace("|", ""), position, catalog, ["since", "status"]);
    return found?.items
      .filter(({ kind }) => kinds.length === 0 || kinds.includes(kind))
      .map(({ prefix = "", label }) => prefix + label);
  };
const at = inCatalog(shop);

/** The text after accepting a suggestion where it has a "|". */
function accept(text: string, label: string, catalog = shop): string | undefined {
  const position = text.indexOf("|");
  const sql = text.replace("|", "");
  const found = suggest(sql, position, catalog);
  const item = found?.items.find((each) => each.label === label);
  return found === undefined || item === undefined
    ? undefined
    : sql.slice(0, found.from) + (item.prefix ?? "") + label + sql.slice(found.to);
}

describe("tables", () => {
  it.each([
    "select * from |",
    "select * from or|",
    "select * from customers, |",
    "select * from customers c join |",
    "select * from customers c join orders o on o.customer_id = c.id, |",
    "select 1; select * from |",
    "select * from customers where id in (select customer_id from |)",
    "update |",
    "insert into |",
    "delete from |",
    "with x as (select * from |) select 1",
  ])("are suggested in %j", (text) => {
    expect(at(text, "table")).toEqual([
      "customers",
      "orders",
      "order_lines",
      "daily_orders",
      '"Stock".bins',
      '"Stock".moves',
    ]);
  });

  it.each([
    "select * from orders where total is distinct from |",
    "select * from orders |",
    "select * from orders for update |",
  ])("are not suggested in %j", (text) => {
    expect(at(text, "table") ?? []).not.toContain("customers");
  });

  it("of a schema follow its name, with the quotes it needs", () => {
    expect(at('select * from "Stock".|')).toEqual(["bins", "moves"]);
    expect(at("select * from public.cus|", "table")).toContain("customers");
  });

  it("connected by a foreign key come with their condition", () => {
    expect(at("select * from orders o join |", "join")).toEqual([
      "customers on customers.id = o.customer_id",
      "order_lines on order_lines.order_id = o.id",
    ]);
  });
});

describe("tables whose name another schema has", () => {
  const archive = { name: "archive", tables: shop.schemas[0]?.tables.filter(({ name }) => name === "orders") ?? [] };
  const both = inCatalog({ ...shop, schemas: [...shop.schemas, archive] });

  it("keep their schema", () => {
    expect(both("select * from |", "table")).toEqual([
      "customers",
      "public.orders",
      "order_lines",
      "daily_orders",
      '"Stock".bins',
      '"Stock".moves',
      "archive.orders",
    ]);
  });

  it.each([
    ["is cut", { ...shop, truncated: true }],
    ["has it twice", { ...shop, schemas: [...shop.schemas, archive] }],
  ])("are found by their name alone when the catalog %s", (_, catalog) => {
    const found = suggest("select * from o", 15, catalog)?.items.find(
      ({ kind, label }) => kind === "table" && label === "orders",
    );
    expect(found).toMatchObject({ prefix: "public.", detail: "public, table" });
    expect(accept("select * from o|", "orders", catalog)).toBe("select * from public.orders");
    expect(accept('select * from "ord|', '"orders"', catalog)).toBe('select * from "public"."orders"');
    expect(accept('select * from "ord|"', '"orders"', catalog)).toBe('select * from "public"."orders"');
  });

  it("in a schema that needs quotes are found by their name as well", () => {
    expect(accept("select * from b|", "bins")).toBe('select * from "Stock".bins');
    expect(accept('select * from "b|', '"bins"')).toBe('select * from "Stock"."bins"');
  });

  it("keep it in a join as well", () => {
    expect(both("select * from customers c join |", "join")).toEqual([
      "public.orders on orders.customer_id = c.id",
      "archive.orders on orders.customer_id = c.id",
    ]);
  });
});

it.each([
  "select * from orders o cross join |",
  "select * from orders o natural join |",
  "select * from orders o natural left outer join |",
])("offers no condition in %j, which cannot have one", (text) => {
  expect(at(text, "join")).toEqual([]);
  expect(at(text, "table")).toContain("customers");
});

describe("columns", () => {
  const orders = ["id", "customer_id", "total", '"Order Date"'];

  it.each([
    "select | from orders",
    "select tot| from orders o",
    "select * from orders where |",
    "select * from orders where total > 5 and |",
    "select count(|) from orders",
    "select * from orders order by |",
    "select total, | from only public.orders as o",
    "update orders set |",
    "insert into orders (|",
    "insert into orders as o (|",
    "insert into orders as o (id, |",
    "insert into orders as o (total, id) values (1, 2) returning |",
    "select (select | from orders)",
    "select * from customers union all select | from orders",
    "select extract(year from |) from orders",
    "insert into customers (id) select | from orders",
    "insert into orders (id) values (1) returning |",
    "select /* from customers */ | from orders -- , customers",
  ])("are suggested in %j", (text) => {
    expect(at(text, "column")).toEqual(orders);
  });

  it.each([
    "select o.| from orders o",
    "select o.to| from orders as o",
    "select O.| from orders o",
    'select "O x".| from orders "O x"',
    "select orders.| from orders",
    "select * from customers c join orders o on o.|",
    "select * from customers c where exists (select 1 from orders o where o.|)",
    "select * from orders o where exists (select 1 from customers c where c.id = o.|)",
    "select * from orders o, lateral (select o.|) x",
    "select public.orders.| from orders",
    "select extract(epoch from o.|) from orders o",
    "insert into orders select * from customers on conflict (id) do update set total = excluded.|",
    "select * from (customers c join orders o on o.|)",
  ])("follow an alias in %j", (text) => {
    expect(at(text)).toEqual(orders);
  });

  it("get the name of their table only where they would be ambiguous", () => {
    expect(at("select | from orders o join customers c on true", "column")).toEqual([
      "o.id",
      "customer_id",
      "total",
      '"Order Date"',
      "c.id",
      "name",
      "country",
    ]);
  });

  it("of an outer query get it where an inner table has the same column", () => {
    expect(at("select * from customers c where exists (select 1 from orders o where |)", "column")).toEqual([
      "id",
      "customer_id",
      "total",
      '"Order Date"',
      "c.id",
      "name",
      "country",
    ]);
    // The nearest query has the name, however many are around it.
    expect(
      at(
        "select * from customers c where exists (select 1 from orders o where exists (select 1 from order_lines l where |))",
        "column",
      ),
    ).toEqual([
      "order_id",
      "line",
      "product_id",
      "quantity",
      "c.id",
      "name",
      "country",
      "o.id",
      "customer_id",
      "total",
      '"Order Date"',
    ]);
  });

  it("of an outer query always get it where the inner columns are unknown", () => {
    expect(at("select * from customers c where exists (select 1 from elsewhere where |)", "column")).toEqual([
      "c.id",
      "c.name",
      "c.country",
    ]);
  });

  it("of an outer query are left out where an inner table has the name of theirs", () => {
    const text = "select * from orders where exists (select 1 from customers orders where |)";
    expect(at(text, "column")).toEqual(["id", "name", "country"]);
    expect(at(text, "source")).toEqual(["orders"]);
  });

  it.each([
    ["select * from orders o join customers c on | join order_lines l on true", ["o", "c"]],
    ["select * from orders o join customers c on (o.id = |) join order_lines l on true", ["o", "c"]],
    ["select * from orders o join customers c on exists (select |) join order_lines l on true", ["o", "c"]],
    ["select * from order_lines l, orders o join customers c on |", ["o", "c"]],
    ["select * from order_lines l join (orders o join customers c on |) on true", ["o", "c"]],
    ["update order_lines l set line = 1 from orders o join customers c on |", ["o", "c"]],
    ["delete from order_lines l using orders o join customers c on |", ["o", "c"]],
    ["select * from orders o, lateral (select |) x, customers c", ["o"]],
    ["select * from orders o join customers c on true where |", ["o", "c"]],
    ["select distinct on (|) * from orders o", ["o"]],
  ])("come only from tables that %j can use there", (text, sources) => {
    expect(at(text, "source")).toEqual(sources);
  });

  it("of a table that is joined later do not follow its alias yet", () => {
    expect(at("select * from orders o join customers c on l.| join order_lines l on true")).toBeUndefined();
  });

  it.each([
    "update orders o set |",
    "update orders o set total = 1, |",
    "update orders o set tot|al = 1 from customers c",
    "update orders set (id, |) = (1, 2)",
    "insert into orders (id) values (1) on conflict (|) do nothing",
    "insert into orders (id) values (1) on conflict (id, |) do nothing",
    "insert into orders (id) values (1) on conflict (id) do update set |",
    "insert into orders (id) values (1) on conflict (id) do update set total = excluded.total, |",
  ])("are plain and all there is at the target of %j", (text) => {
    expect(at(text)).toEqual(orders);
  });

  it.each([
    "update orders o set total = array[1, |",
    "update orders o set total = array[[1, 2], [3, |]]",
    "insert into orders (id) values (1) on conflict (id) do update set total = array['a', |",
  ])("are not all there is in the array of %j", (text) => {
    expect(at(text, "function")).toContain("coalesce");
  });

  it.each([
    "select * from orders o join customers c on o.id = any (array[1, |]) join order_lines l on true",
    "select * from orders o join customers c on array[o.id, |] = array[1] join order_lines l on true",
    "select * from orders o join customers c on array[1, 2] = array[o.id] and | join order_lines l on true",
  ])("are not cut off by the comma of an array in %j", (text) => {
    expect(at(text, "source")).toEqual(["o", "c"]);
    expect(at(text, "table")).toEqual([]);
  });

  it("follow the comma behind an array", () => {
    expect(at("update orders o set total = array[1, 2], |")).toEqual(orders);
  });

  it("do not follow a table at the target of an assignment", () => {
    expect(at("update orders o set o.|")).toBeUndefined();
  });

  it("come from every table in an assigned value", () => {
    expect(at("update orders o set total = | from customers c", "source")).toEqual(["o", "c"]);
    expect(at("insert into orders (id) values (1) on conflict (id) do update set total = |", "source")).toEqual([
      "orders",
      "excluded",
    ]);
  });

  it("are completed inside of quotes", () => {
    const text = 'select "Ord" from orders';
    const found = suggest(text, text.indexOf('" from'), shop);
    expect(found).toMatchObject({ from: 7, to: 12 });
    expect(found?.items.map(({ label }) => label)).toContain('"Order Date"');
  });

  it("come from WITH", () => {
    const query =
      "with recent as (select o.id, total * 2 as twice, max(total), c.name::varchar from orders o, customers c)";
    expect(at(`${query} select r.| from recent r`)).toEqual(["id", "twice", "max", "name"]);
    expect(at(`${query} select * from |`, "source")).toEqual(["recent"]);
    expect(
      at("with a (x, y) as (select id, total from orders), b as (select * from a) select | from b", "column"),
    ).toEqual(["x", "y"]);
    expect(at("with recursive t as (select id from orders union all select t.| from t) select 1")).toEqual(["id"]);
  });

  it("have the names that PostgreSQL gives them", () => {
    const names = (item: string) => at(`with x as (select ${item} from order_lines) select x.| from x`);
    expect(names("count(*) over (), count(*) filter (where true), sum(line) over w total")).toEqual([
      "count",
      "count",
      "total",
    ]);
    expect(names("line * quantity, line is null, line, 1 + abs(line), quantity::text, line + 1 next")).toEqual([
      "line",
      "quantity",
      "next",
    ]);
  });

  it("come from a subquery", () => {
    expect(at("select s.| from (select o.*, 1 as one from orders o) s")).toEqual([...orders, "one"]);
    expect(at("select v.| from (values (1, 2)) as v (a)")).toEqual(["a", "column2"]);
  });

  it("of a query in FROM do not include its neighbours", () => {
    expect(at("select * from customers c, (select | from orders) o", "column")).toEqual(orders);
  });

  it("are completed inside of quotes also if their name has a dot", () => {
    expect(at('with x as (select 1 as "a.b", 2 as c) select "|" from x', "column")).toEqual(['"a.b"', '"c"']);
    // Only what is qualified cannot follow a quote.
    expect(at('select "|" from orders o join customers c on true', "column")).not.toContain("o.id");
  });

  it("that both tables have are suggested in USING", () => {
    expect(at("select * from orders join customers using (|)", "column")).toEqual(["id"]);
  });
});

it("suggests in optional parts and after them as in the rest of the query", () => {
  const columns = at("select * from orders where id = 1 and |", "column");
  expect(columns?.length).toBeGreaterThan(0);
  for (const text of ["[[ and |", "[[ and | = {{x}} ]]", "[[ and id = {{x}} ]] and |"]) {
    expect(at(`select * from orders where id = 1 ${text}`, "column")).toEqual(columns);
  }
});

describe("join conditions", () => {
  it("follow the foreign keys in both directions", () => {
    expect(at("select * from orders o join customers c on |", "join")).toEqual(["c.id = o.customer_id"]);
    expect(at("select * from customers join orders o on |", "join")).toEqual(["o.customer_id = customers.id"]);
  });

  it("have every column of the key", () => {
    expect(at('select * from "Stock".moves m join "Stock".bins b on |', "join")).toEqual([
      "b.warehouse = m.warehouse and b.bin = m.bin",
    ]);
  });

  it("use the names that an alias list gives to the columns", () => {
    expect(at("select * from orders o (order_id, buyer) join customers c (number) on |", "join")).toEqual([
      "c.number = o.buyer",
    ]);
    expect(at("select * from orders o (order_id, buyer) join |", "join")).toEqual([
      "customers on customers.id = o.buyer",
      "order_lines on order_lines.order_id = o.order_id",
    ]);
  });

  it("belong to the join around the cursor", () => {
    expect(at("select * from orders o join customers c on | join order_lines l on true", "join")).toEqual([
      "c.id = o.customer_id",
    ]);
  });
});

describe("words", () => {
  it("follow the case of the query", () => {
    expect(at("SELECT * FROM orders WHERE total IS |", "keyword")).toContain("NOT");
    expect(at("select * from orders where total is |", "keyword")).toContain("not");
    expect(at("SEL|")).toContain("SELECT");
  });

  it("do not get in the way of a new alias", () => {
    expect(at("select * from orders o|")).toBeUndefined();
    expect(at("select total as t| from orders")).toBeUndefined();
    expect(at("select * from orders wh|")).toContain("where");
  });
});

it.each(["select '|'", "select 'ord|", "-- fr|", "select $$ | $$", "select /* | */ 1", "select 12|", 'select "id"|'])(
  "suggests nothing in %j",
  (text) => {
    expect(at(text)).toBeUndefined();
  },
);

describe("in the middle of a name", () => {
  it.each([
    ["select cust|omer_i from orders", "customer_id", "select customer_id from orders"],
    ["select o.cust|omer_id from orders o", "customer_id", "select o.customer_id from orders o"],
    ["select * from cust|omers c", "customers", "select * from customers c"],
    ['select "Ord|er Date" from orders', '"Order Date"', 'select "Order Date" from orders'],
    ['select "Ord|er by" from orders', '"Order Date"', 'select "Order Date" from orders'],
    ["select coal|(1)", "coalesce", "select coalesce(1)"],
  ])("replaces its end in %j", (text, label, result) => {
    expect(accept(text, label)).toBe(result);
  });

  it("keeps what follows a quote that is not closed", () => {
    expect(accept('select "Ord| from orders', '"Order Date"')).toBeUndefined();
    expect(accept('select * from "Sto| where a = "b"', '"Stock"')).toBe('select * from "Stock" where a = "b"');
  });

  it.each([
    ["on the next line", '\nwhere "a" = 1 -- 5" wide'],
    ["on the same line", ' where "a" = 1 -- 5" wide'],
    ["with a second open quote", ' where "a" = 1 and "b'],
    ["in the same list", ',"b" -- 5" wide'],
  ])("keeps the SQL that follows an open quote %s", (_, rest) => {
    expect(accept(`select * from "Sto|${rest}`, '"Stock"')).toBe(`select * from "Stock"${rest}`);
  });

  it("suggests nothing where a quote of another line is open", () => {
    expect(at('select "Order\nfrom ord|" -- 5" wide')).toBeUndefined();
  });
});

it("suggests the other parameters of the text, but not the one that is being written", () => {
  const names = (text: string, ...declared: string[]) =>
    suggest(text.replace("|", ""), text.indexOf("|"), undefined, declared)?.items.map(({ label }) => label);
  expect(names("select {{status}}, {{st|}}")).toEqual(["status}}"]);
  expect(names("select {{st|}}")).toBeUndefined();
  expect(names("select {{st|}}, {{st}}")).toEqual(["st}}"]);
  expect(names("select {{st|}}, {{status}}", "status", "since")).toEqual(["status}}", "since}}"]);
});

it("suggests the declared parameters between braces", () => {
  expect(at("select {{|")).toEqual(["since}}", "status}}"]);
  expect(at("select {{ st|}}")).toEqual(["since}}", "status}}"]);
  expect(suggest("select {{ na|me }}, 1".replace("|", ""), 12, undefined, ["name"])).toMatchObject({
    from: 10,
    to: 17,
  });
});

it("suggests both sides of a period", () => {
  const labels = (text: string, ...parameters: string[]) =>
    suggest(text.replace("|", ""), text.indexOf("|"), undefined, parameters)?.items.map(({ label }) => label);
  expect(labels("select {{day.|}}", "day.start", "day.end")).toEqual(["day.start}}", "day.end}}"]);
  expect(labels("select {{|}}, {{day.start}}")).toEqual(["day.start}}"]);
});

describe("lookup tables", () => {
  const withList: Catalog = {
    ...shop,
    lists: [
      {
        name: "vip",
        columns: [
          { name: "Kunde", type: "whole number" },
          { name: "goal", type: "number" },
        ],
      },
    ],
  };
  const there = inCatalog(withList);
  const parameters = (text: string) => {
    const [before = "", after = ""] = text.split("|");
    return suggest(before + after, before.length, withList, ["since"])?.items.map(({ label }) => label);
  };

  it("are suggested like tables, and between braces", () => {
    expect(there("select * from |", "list")).toEqual(["{{list:vip}}"]);
    expect(there("select * from orders o join vi|", "list")).toEqual(["{{list:vip}}"]);
    expect(there("select |", "list")).toEqual(["{{list:vip}}"]);
    expect(parameters("select * from {{|")).toEqual(["since}}", "list:vip}}"]);
    expect(parameters("select * from {{list:|}}")).toEqual(["vip}}"]);
    expect(accept("select * from {{list:v|x}} a", "vip}}", withList)).toBe("select * from {{list:vip}} a");
    expect(at("select * from {{list:|}}")).toBeUndefined();
  });

  it("give their columns, by an alias or their own name", () => {
    expect(there("select l.| from {{list:vip}} l")).toEqual(['"Kunde"', "goal"]);
    expect(there("select vip.| from {{list:vip}}")).toEqual(['"Kunde"', "goal"]);
    expect(there("select | from {{list:vip}} as l", "column")).toEqual(['"Kunde"', "goal"]);
    expect(there("select * from orders o join {{list:vip}} v on v.|")).toEqual(['"Kunde"', "goal"]);
    expect(there("select x.| from {{list:vip}} as x (a, b)")).toEqual(["a", "b"]);
    expect(there("select l.| from {{list:other}} l")).toBeUndefined();
  });
});

it("works without a catalog", () => {
  expect(suggest("sel", 3)?.items.map(({ label }) => label)).toContain("select");
});

it("suggests from 1,000 tables and 20,000 columns in a time that grows with their number", () => {
  const where = "select * from table_1 a join table_2 b on a.column_1 = b.column_1 where ";
  expect(suggest(where, where.length, hugeCatalog())?.items.length).toBeLessThan(400);
  expect(suggest("select * from ", 14, hugeCatalog())?.items.length).toBeGreaterThan(1000);
  expect(
    growth(
      (tables) => {
        const catalog = hugeCatalog(tables);
        return () => {
          // Often, because one is too fast to be measured.
          for (let run = 0; run < 20; run++) {
            suggest(where, where.length, catalog);
            suggest("select * from ", 14, catalog);
          }
        };
      },
      100,
      400,
    ),
  ).toBeLessThan(linear);
});
